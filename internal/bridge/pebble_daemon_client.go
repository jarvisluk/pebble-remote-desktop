package bridge

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jarvisluk/pebble-kit/desktop"
)

const (
	// DefaultPebbleDaemonURL is the default local Pebble host-daemon HTTP address.
	DefaultPebbleDaemonURL = "http://127.0.0.1:3789"

	// DefaultRemoteDesktopPort is the default port used when constructing
	// remote host URLs for Pebble Mesh peers.
	DefaultRemoteDesktopPort = "7890"

	// DesktopProxyHopHeader is set on proxied desktop requests to prevent infinite
	// bidirectional fallback loops between pebble-remote-desktop and Pebble host-daemon.
	DesktopProxyHopHeader = "X-Pebble-Desktop-Hop"

	defaultPebbleHTTPTimeout = 5 * time.Second
	maxVaultProxyBodyBytes   = 4 << 20  // 4 MiB
	maxDesktopFrameBodyBytes = 16 << 20 // 16 MiB
)

// ErrPebbleDaemonUnreachable indicates that the local Pebble host-daemon could
// not be reached (e.g. connection refused, DNS error, or timeout) and callers
// should gracefully fall back to the local store.
var ErrPebbleDaemonUnreachable = errors.New("bridge: pebble host-daemon unreachable")

// PebbleDaemonHTTPError is returned when the Pebble host-daemon responds with a
// non-2xx HTTP status code.
type PebbleDaemonHTTPError struct {
	StatusCode int
	Message    string
	Code       string
}

func (e *PebbleDaemonHTTPError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("bridge: pebble daemon returned status %d", e.StatusCode)
}

// PebbleDaemonConfig configures a PebbleDaemonClient.
type PebbleDaemonConfig struct {
	// BaseURL overrides the Pebble host-daemon URL.
	// If empty, PEBBLE_URL is checked before falling back to DefaultPebbleDaemonURL.
	BaseURL string

	// Token overrides the Bearer API token.
	// If empty, DiscoverPebbleAPIToken(HomeDir) is used.
	Token string

	// HomeDir optionally overrides os.UserHomeDir() for deterministic token discovery in tests.
	HomeDir string

	// HTTPClient optionally overrides the HTTP client used for daemon requests.
	HTTPClient *http.Client

	// RemoteDesktopPort optionally overrides the port used for remote Mesh host URLs (default "7890").
	RemoteDesktopPort string
}

// PebbleMeshPeer is a normalized host peer fetched from the local Pebble host-daemon.
type PebbleMeshPeer struct {
	ID               string
	PeerID           string
	DeviceName       string
	OS               string
	Arch             string
	Online           bool
	IsSelf           bool
	HostURL          string
	DesktopTarget    string
	AllowPeerView    bool
	AllowPeerControl bool
	LastSeenAt       string
	Source           string
}

// PebbleDaemonClient communicates with a linked local Pebble host-daemon over HTTP.
// Its API token is unexported and never logged or serialized.
type PebbleDaemonClient struct {
	baseURL           string
	token             string
	httpClient        *http.Client
	remoteDesktopPort string
}

// NewPebbleDaemonClient creates a new client for the local Pebble host-daemon.
func NewPebbleDaemonClient(cfg PebbleDaemonConfig) *PebbleDaemonClient {
	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		base = strings.TrimSpace(os.Getenv("PEBBLE_URL"))
	}
	if base == "" {
		base = DefaultPebbleDaemonURL
	}
	base = strings.TrimRight(base, "/")

	token := strings.TrimSpace(cfg.Token)
	if token == "" {
		token = DiscoverPebbleAPIToken(cfg.HomeDir)
	}

	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultPebbleHTTPTimeout}
	}

	port := strings.TrimSpace(cfg.RemoteDesktopPort)
	if port == "" {
		port = DefaultRemoteDesktopPort
	}

	return &PebbleDaemonClient{
		baseURL:           base,
		token:             token,
		httpClient:        httpClient,
		remoteDesktopPort: port,
	}
}

// BaseURL returns the configured Pebble host-daemon base URL.
func (c *PebbleDaemonClient) BaseURL() string {
	if c == nil {
		return ""
	}
	return c.baseURL
}

// HasToken reports whether a Bearer token was configured or discovered.
func (c *PebbleDaemonClient) HasToken() bool {
	return c != nil && c.token != ""
}

// DiscoverPebbleAPIToken resolves the local Pebble host-daemon Bearer token in order:
//  1. PEBBLE_API_TOKEN environment variable
//  2. ~/Library/Application Support/bot-hub/config/bots.json -> http.apiToken
//  3. $XDG_CONFIG_HOME/bot-hub/config/bots.json -> http.apiToken (when XDG_CONFIG_HOME is set)
//  4. ~/.config/bot-hub/config/bots.json -> http.apiToken
//  5. ~/.pebble/agent-vault.token
func DiscoverPebbleAPIToken(homeDir string) string {
	if envTok := strings.TrimSpace(os.Getenv("PEBBLE_API_TOKEN")); envTok != "" {
		return envTok
	}

	home := strings.TrimSpace(homeDir)
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = strings.TrimSpace(h)
		}
	}

	var configCandidates []string
	if home != "" {
		configCandidates = append(configCandidates,
			filepath.Join(home, "Library", "Application Support", "bot-hub", "config", "bots.json"),
		)
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		configCandidates = append(configCandidates,
			filepath.Join(xdg, "bot-hub", "config", "bots.json"),
		)
	}
	if home != "" {
		configCandidates = append(configCandidates,
			filepath.Join(home, ".config", "bot-hub", "config", "bots.json"),
		)
	}

	for _, path := range configCandidates {
		if tok := readBotHubAPIToken(path); tok != "" {
			return tok
		}
	}

	if home != "" {
		agentTokPath := filepath.Join(home, ".pebble", "agent-vault.token")
		if raw, err := os.ReadFile(agentTokPath); err == nil {
			if tok := strings.TrimSpace(string(raw)); tok != "" {
				return tok
			}
		}
	}

	return ""
}

func readBotHubAPIToken(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var cfg struct {
		HTTP struct {
			APIToken string `json:"apiToken"`
		} `json:"http"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return ""
	}
	return strings.TrimSpace(cfg.HTTP.APIToken)
}

type clusterStatusResponse struct {
	SelfHostID string               `json:"selfHostId"`
	Hosts      []clusterHostRecord  `json:"hosts"`
	Peers      []clusterPeerRecord  `json:"peers"`
	Mesh       *clusterMeshMetadata `json:"mesh"`
}

type clusterMeshMetadata struct {
	Enabled        bool     `json:"enabled"`
	PeerID         string   `json:"peerId"`
	ListenAddrs    []string `json:"listenAddrs"`
	ConnectedPeers []string `json:"connectedPeers"`
}

type clusterPeerRecord struct {
	ID               string `json:"id"`
	HostID           string `json:"hostId"`
	PeerID           string `json:"peerId"`
	MeshPeerID       string `json:"meshPeerId"`
	Name             string `json:"name"`
	OS               string `json:"os"`
	Arch             string `json:"arch"`
	Online           bool   `json:"online"`
	IsSelf           bool   `json:"isSelf"`
	IsClientDevice   bool   `json:"isClientDevice"`
	AllowPeerView    bool   `json:"allowPeerView"`
	AllowPeerControl bool   `json:"allowPeerControl"`
	DesktopTarget    string `json:"desktopTarget"`
	SourceKind       string `json:"sourceKind"`
	LastSyncAt       string `json:"lastSyncAt"`
	HostURL          string `json:"hostUrl"`
	LANIP            string `json:"lanIp"`
}

type clusterHostRecord struct {
	HostID           string `json:"hostId"`
	ID               string `json:"id"`
	PeerID           string `json:"peerId"`
	MeshPeerID       string `json:"meshPeerId"`
	Name             string `json:"name"`
	OS               string `json:"os"`
	Arch             string `json:"arch"`
	Online           bool   `json:"online"`
	IsSelf           bool   `json:"isSelf"`
	AllowPeerView    bool   `json:"allowPeerView"`
	AllowPeerControl bool   `json:"allowPeerControl"`
	DesktopTarget    string `json:"desktopTarget"`
	LastSyncAt       string `json:"lastSyncAt"`
	HostURL          string `json:"hostUrl"`
	LANIP            string `json:"lanIp"`
}

type bootstrapResponse struct {
	MeshEntryLinks []string `json:"meshEntryLinks"`
	DirectMeshLink string   `json:"directMeshLink"`
}

// FetchMeshPeers retrieves live Pebble Mesh host peers from GET /api/cluster/status
// and enriches remote peer LAN IPs from GET /api/bootstrap meshEntryLinks when available.
func (c *PebbleDaemonClient) FetchMeshPeers(ctx context.Context) ([]PebbleMeshPeer, error) {
	if c == nil || c.baseURL == "" {
		return nil, ErrPebbleDaemonUnreachable
	}

	var status clusterStatusResponse
	if err := c.getJSON(ctx, "/api/cluster/status", &status); err != nil {
		return nil, err
	}

	// Best-effort enrichment of peerId -> LAN IP from /api/bootstrap.
	peerIPs := make(map[string]string)
	var bs bootstrapResponse
	if err := c.getJSON(ctx, "/api/bootstrap", &bs); err == nil {
		for _, link := range bs.MeshEntryLinks {
			if pid, ip := parseMeshLinkPeerIP(link); pid != "" && ip != "" {
				if _, exists := peerIPs[pid]; !exists {
					peerIPs[pid] = ip
				}
			}
		}
		if pid, ip := parseMeshLinkPeerIP(bs.DirectMeshLink); pid != "" && ip != "" {
			if _, exists := peerIPs[pid]; !exists {
				peerIPs[pid] = ip
			}
		}
	}

	records := status.Peers
	if len(records) == 0 && len(status.Hosts) > 0 {
		records = make([]clusterPeerRecord, 0, len(status.Hosts))
		for _, h := range status.Hosts {
			id := strings.TrimSpace(h.HostID)
			if id == "" {
				id = strings.TrimSpace(h.ID)
			}
			dt := strings.TrimSpace(h.DesktopTarget)
			if dt == "" {
				if h.IsSelf || (status.SelfHostID != "" && id == status.SelfHostID) {
					dt = "local"
				} else if id != "" {
					dt = "host:" + id
				}
			}
			records = append(records, clusterPeerRecord{
				ID:               id,
				HostID:           h.HostID,
				PeerID:           h.PeerID,
				MeshPeerID:       h.MeshPeerID,
				Name:             h.Name,
				OS:               h.OS,
				Arch:             h.Arch,
				Online:           h.Online,
				IsSelf:           h.IsSelf || (status.SelfHostID != "" && id == status.SelfHostID),
				IsClientDevice:   false,
				AllowPeerView:    h.AllowPeerView,
				AllowPeerControl: h.AllowPeerControl,
				DesktopTarget:    dt,
				SourceKind:       "host",
				LastSyncAt:       h.LastSyncAt,
				HostURL:          h.HostURL,
				LANIP:            h.LANIP,
			})
		}
	}

	selfMeshPeerID := ""
	if status.Mesh != nil {
		selfMeshPeerID = strings.TrimSpace(status.Mesh.PeerID)
	}

	out := make([]PebbleMeshPeer, 0, len(records))
	for _, rec := range records {
		if rec.IsClientDevice {
			continue
		}
		sourceKind := strings.TrimSpace(rec.SourceKind)
		if sourceKind != "" && !strings.EqualFold(sourceKind, "host") {
			continue
		}

		id := strings.TrimSpace(rec.ID)
		if id == "" {
			id = strings.TrimSpace(rec.HostID)
		}
		if id == "" {
			continue
		}

		isSelf := rec.IsSelf || (status.SelfHostID != "" && id == status.SelfHostID)

		peerID := strings.TrimSpace(rec.PeerID)
		if peerID == "" {
			peerID = strings.TrimSpace(rec.MeshPeerID)
		}
		if peerID == "" && isSelf && selfMeshPeerID != "" {
			peerID = selfMeshPeerID
		}
		if peerID == "" {
			peerID = id
		}

		name := strings.TrimSpace(rec.Name)
		if name == "" {
			name = id
		}

		desktopTarget := strings.TrimSpace(rec.DesktopTarget)
		if desktopTarget == "" {
			if isSelf {
				desktopTarget = "local"
			} else {
				desktopTarget = "host:" + id
			}
		}

		hostURL := strings.TrimSpace(rec.HostURL)
		if isSelf {
			if hostURL == "" {
				hostURL = c.baseURL
			}
		} else if hostURL == "" {
			lanIP := strings.TrimSpace(rec.LANIP)
			if lanIP == "" {
				if ip, ok := peerIPs[peerID]; ok {
					lanIP = ip
				} else if ip, ok := peerIPs[id]; ok {
					lanIP = ip
				}
			}
			if lanIP != "" {
				hostURL = "http://" + net.JoinHostPort(lanIP, c.remoteDesktopPort)
			}
		}

		out = append(out, PebbleMeshPeer{
			ID:               id,
			PeerID:           peerID,
			DeviceName:       name,
			OS:               strings.TrimSpace(rec.OS),
			Arch:             strings.TrimSpace(rec.Arch),
			Online:           rec.Online,
			IsSelf:           isSelf,
			HostURL:          hostURL,
			DesktopTarget:    desktopTarget,
			AllowPeerView:    rec.AllowPeerView,
			AllowPeerControl: rec.AllowPeerControl,
			LastSeenAt:       strings.TrimSpace(rec.LastSyncAt),
			Source:           "pebble-mesh",
		})
	}

	return out, nil
}

// ProxyVaultRequest forwards an /api/vault/* HTTP request to the linked local
// Pebble host-daemon with Authorization: Bearer <token>, preserving query
// parameters, JSON body, HTTP method (translating PUT /api/vault/items/{id} to
// PATCH), and upstream status code.
//
// If the Pebble host-daemon is unreachable (connection refused, timeout, or
// transport failure), ProxyVaultRequest restores r.Body and returns an error
// wrapping ErrPebbleDaemonUnreachable without writing to w so the caller can
// seamlessly fall back to the local vault.Service store.
func (c *PebbleDaemonClient) ProxyVaultRequest(w http.ResponseWriter, r *http.Request) error {
	if c == nil || c.baseURL == "" {
		return ErrPebbleDaemonUnreachable
	}

	var bodyBytes []byte
	if r.Body != nil {
		var err error
		bodyBytes, err = io.ReadAll(io.LimitReader(r.Body, maxVaultProxyBodyBytes))
		_ = r.Body.Close()
		if err != nil {
			return fmt.Errorf("bridge: read vault request body: %w", err)
		}
		// Restore immediately in case caller inspects body after an error.
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	}

	method := r.Method
	if method == http.MethodPut && isSingleVaultItemPath(r.URL.Path) {
		method = http.MethodPatch
	}

	targetURL := c.baseURL + r.URL.Path
	if r.URL.RawQuery != "" {
		targetURL += "?" + r.URL.RawQuery
	}

	var reqBody io.Reader
	if len(bodyBytes) > 0 {
		reqBody = bytes.NewReader(bodyBytes)
	}

	upReq, err := http.NewRequestWithContext(r.Context(), method, targetURL, reqBody)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, err)
	}
	if ct := strings.TrimSpace(r.Header.Get("Content-Type")); ct != "" {
		upReq.Header.Set("Content-Type", ct)
	}
	if accept := strings.TrimSpace(r.Header.Get("Accept")); accept != "" {
		upReq.Header.Set("Accept", accept)
	}
	if c.token != "" {
		upReq.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.httpClient.Do(upReq)
	if err != nil {
		// Restore r.Body so local fallback can decode it cleanly.
		if bodyBytes != nil {
			r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		}
		return fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, err)
	}
	defer resp.Body.Close()

	for _, hdr := range []string{"Content-Type", "Content-Disposition", "Cache-Control"} {
		if val := resp.Header.Get(hdr); val != "" {
			w.Header().Set(hdr, val)
		}
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
	return nil
}

// ProxyDesktopRequest reverse-proxies a desktop HTTP or WebSocket upgrade
// request (e.g. V2 video/control/audio streams or POST /api/desktop/input)
// to upstreamPath on the linked local Pebble host-daemon.
//
// It preserves query parameters, sets Authorization: Bearer <token> when
// configured, rewrites Host and Origin to the local Pebble daemon URL so
// bot-hub's same-origin WebSocket check succeeds for LAN/mobile clients, and
// uses FlushInterval: -1 for zero-latency streaming.
func (c *PebbleDaemonClient) ProxyDesktopRequest(w http.ResponseWriter, r *http.Request, upstreamPath string) error {
	if c == nil || c.baseURL == "" {
		return ErrPebbleDaemonUnreachable
	}

	targetURL, err := url.Parse(c.baseURL)
	if err != nil || targetURL.Scheme == "" || targetURL.Host == "" {
		return fmt.Errorf("%w: invalid pebble daemon base URL %q", ErrPebbleDaemonUnreachable, c.baseURL)
	}

	path := strings.TrimSpace(upstreamPath)
	if path == "" {
		path = r.URL.Path
	} else if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	var proxyErr error
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = targetURL.Scheme
			pr.Out.URL.Host = targetURL.Host
			pr.Out.Host = targetURL.Host
			pr.Out.URL.Path = path
			pr.Out.URL.RawPath = ""
			pr.Out.URL.RawQuery = pr.In.URL.RawQuery

			if c.token != "" {
				pr.Out.Header.Set("Authorization", "Bearer "+c.token)
			}
			// Mark proxied hop to prevent bidirectional fallback loops.
			pr.Out.Header.Set(DesktopProxyHopHeader, "1")
			// Rewrite Origin to the local Pebble daemon base URL so bot-hub's
			// WebSocket origin check accepts LAN/mobile/web clients.
			pr.Out.Header.Set("Origin", c.baseURL)
		},
		FlushInterval: -1,
		ModifyResponse: func(resp *http.Response) error {
			// Avoid duplicating CORS headers when lanCORSMiddleware already set them.
			if w.Header().Get("Access-Control-Allow-Origin") != "" {
				resp.Header.Del("Access-Control-Allow-Origin")
				resp.Header.Del("Access-Control-Allow-Methods")
				resp.Header.Del("Access-Control-Allow-Headers")
				resp.Header.Del("Access-Control-Allow-Credentials")
			}
			return nil
		},
		ErrorHandler: func(rw http.ResponseWriter, _ *http.Request, err error) {
			proxyErr = err
			if errors.Is(err, context.Canceled) {
				return
			}
			http.Error(rw, fmt.Sprintf("pebble daemon proxy error: %v", err), http.StatusBadGateway)
		},
	}
	if c.httpClient != nil && c.httpClient.Transport != nil {
		proxy.Transport = c.httpClient.Transport
	}

	proxy.ServeHTTP(w, r)
	if proxyErr != nil {
		if errors.Is(proxyErr, context.Canceled) {
			return proxyErr
		}
		return fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, proxyErr)
	}
	return nil
}

// RevealVaultItem calls POST /api/vault/items/{id}/reveal on the linked Pebble daemon.
func (c *PebbleDaemonClient) RevealVaultItem(ctx context.Context, id string) (map[string]any, int, error) {
	if c == nil || c.baseURL == "" {
		return nil, 0, ErrPebbleDaemonUnreachable
	}
	targetURL := c.baseURL + "/api/vault/items/" + url.PathEscape(id) + "/reveal"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, err)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, err)
	}
	defer resp.Body.Close()

	var out map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxVaultProxyBodyBytes)).Decode(&out); err != nil {
		return nil, resp.StatusCode, err
	}
	return out, resp.StatusCode, nil
}

// FetchDesktopFrameJPEG fetches a single desktop preview JPEG frame for target
// (e.g. "local" or "host:predator-a0c1") from the linked Pebble host-daemon.
// It accepts either JSON {"jpegBase64":"..."} or raw image/jpeg responses.
func (c *PebbleDaemonClient) FetchDesktopFrameJPEG(ctx context.Context, target string, maxWidth, quality int) ([]byte, error) {
	if c == nil || c.baseURL == "" {
		return nil, ErrPebbleDaemonUnreachable
	}

	target = strings.TrimSpace(target)
	if target == "" {
		target = "local"
	}

	q := url.Values{}
	q.Set("target", target)
	if maxWidth > 0 {
		mw := strconv.Itoa(maxWidth)
		q.Set("maxWidth", mw)
		q.Set("maxDim", mw)
	}
	if quality > 0 {
		q.Set("quality", strconv.Itoa(quality))
	}

	reqURL := c.baseURL + "/api/desktop/frame?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, err)
	}
	req.Header.Set("Accept", "application/json, image/jpeg")
	req.Header.Set(DesktopProxyHopHeader, "1")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDesktopFrameBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("bridge: read desktop frame response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseDaemonHTTPError(resp.StatusCode, body)
	}

	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "image/jpeg") || strings.HasPrefix(ct, "image/jpg") {
		if len(body) == 0 {
			return nil, errors.New("bridge: pebble daemon returned empty jpeg frame")
		}
		return body, nil
	}

	var payload struct {
		JPEGBase64 string `json:"jpegBase64"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("bridge: decode desktop frame json: %w", err)
	}
	rawB64 := strings.TrimSpace(payload.JPEGBase64)
	if idx := strings.Index(rawB64, ","); idx > 0 && strings.HasPrefix(strings.ToLower(rawB64[:idx]), "data:") {
		rawB64 = strings.TrimSpace(rawB64[idx+1:])
	}
	if rawB64 == "" {
		return nil, errors.New("bridge: pebble daemon returned empty jpegBase64")
	}
	imgBytes, err := base64.StdEncoding.DecodeString(rawB64)
	if err != nil {
		imgBytes, err = base64.RawStdEncoding.DecodeString(rawB64)
		if err != nil {
			return nil, fmt.Errorf("bridge: decode desktop frame base64: %w", err)
		}
	}
	if len(imgBytes) == 0 {
		return nil, errors.New("bridge: pebble daemon returned empty decoded jpeg")
	}
	return imgBytes, nil
}

// FetchDesktopPermissions queries GET /api/desktop/permissions?target=<target>
// on the linked Pebble host-daemon.
func (c *PebbleDaemonClient) FetchDesktopPermissions(ctx context.Context, target string) (*desktop.PermissionsResponse, error) {
	if c == nil || c.baseURL == "" {
		return nil, ErrPebbleDaemonUnreachable
	}
	target = strings.TrimSpace(target)
	if target == "" {
		target = "local"
	}
	q := url.Values{}
	q.Set("target", target)
	reqURL := c.baseURL + "/api/desktop/permissions?" + q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, err)
	}
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxVaultProxyBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("bridge: read desktop permissions response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseDaemonHTTPError(resp.StatusCode, body)
	}
	var out desktop.PermissionsResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("bridge: decode desktop permissions response: %w", err)
	}
	if out.Target == "" {
		out.Target = target
	}
	if out.Items == nil {
		out.Items = []desktop.PermissionItem{}
	}
	return &out, nil
}

// RequestDesktopPermission calls POST /api/desktop/permissions/request on the
// linked Pebble host-daemon.
func (c *PebbleDaemonClient) RequestDesktopPermission(ctx context.Context, target, permission string, openSettings, reset bool) (*desktop.PermissionRequestResult, error) {
	if c == nil || c.baseURL == "" {
		return nil, ErrPebbleDaemonUnreachable
	}
	target = strings.TrimSpace(target)
	if target == "" {
		target = "local"
	}
	reqPayload := map[string]any{
		"target":       target,
		"permission":   strings.TrimSpace(permission),
		"openSettings": openSettings,
	}
	if reset {
		reqPayload["reset"] = true
	}
	rawReq, err := json.Marshal(reqPayload)
	if err != nil {
		return nil, err
	}

	reqURL := c.baseURL + "/api/desktop/permissions/request"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(rawReq))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxVaultProxyBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("bridge: read desktop permission request response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseDaemonHTTPError(resp.StatusCode, body)
	}
	var out desktop.PermissionRequestResult
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("bridge: decode desktop permission request response: %w", err)
	}
	if out.Items == nil {
		out.Items = []desktop.PermissionItem{}
	}
	return &out, nil
}

func parseDaemonHTTPError(statusCode int, body []byte) *PebbleDaemonHTTPError {
	var errResp struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	_ = json.Unmarshal(body, &errResp)
	msg := strings.TrimSpace(errResp.Error)
	if msg == "" {
		msg = strings.TrimSpace(string(body))
	}
	return &PebbleDaemonHTTPError{
		StatusCode: statusCode,
		Message:    msg,
		Code:       strings.TrimSpace(errResp.Code),
	}
}

func (c *PebbleDaemonClient) getJSON(ctx context.Context, path string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, err)
	}
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("bridge: pebble daemon %s returned status %d", path, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxVaultProxyBodyBytes)).Decode(dst); err != nil {
		return fmt.Errorf("bridge: decode %s response: %w", path, err)
	}
	return nil
}

func isSingleVaultItemPath(path string) bool {
	if !strings.HasPrefix(path, "/api/vault/items/") {
		return false
	}
	rest := strings.TrimPrefix(path, "/api/vault/items/")
	return rest != "" && !strings.Contains(rest, "/")
}

// parseMeshLinkPeerIP parses a mesh://<peerIdHex>@<host>:<port>?addr=... link
// and returns (peerID, ipv4LANIP).
func parseMeshLinkPeerIP(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "mesh") || u.User == nil {
		return "", ""
	}
	peerID := strings.TrimSpace(u.User.Username())
	if peerID == "" {
		return "", ""
	}

	// Prefer IPv4 non-loopback from primary host, then addr query parameters.
	candidates := []string{u.Host}
	candidates = append(candidates, u.Query()["addr"]...)
	for _, cand := range candidates {
		host := strings.TrimSpace(cand)
		if host == "" {
			continue
		}
		if h, _, splitErr := net.SplitHostPort(host); splitErr == nil {
			host = h
		}
		ip := net.ParseIP(strings.Trim(host, "[]"))
		if ip == nil {
			continue
		}
		if ip4 := ip.To4(); ip4 != nil && !ip4.IsLoopback() && !ip4.IsUnspecified() {
			return peerID, ip4.String()
		}
	}
	return peerID, ""
}
