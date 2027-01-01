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
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/paths"
	"github.com/jarvisluk/pebble-kit/sseclient"
)

const (
	// DefaultPebbleDaemonURL is the default local Pebble host-daemon HTTP address.
	DefaultPebbleDaemonURL = paths.DefaultLocalPebbleURL

	// DefaultRemoteDesktopPort is the default port used when constructing
	// remote host URLs for Pebble Mesh peers.
	DefaultRemoteDesktopPort = "7890"

	// DesktopProxyHopHeader is set on proxied desktop requests to prevent infinite
	// bidirectional fallback loops between pebble-remote-desktop and Pebble host-daemon.
	DesktopProxyHopHeader = "X-Pebble-Desktop-Hop"

	defaultPebbleHTTPTimeout = 5 * time.Second
	maxVaultProxyBodyBytes   = 4 << 20  // 4 MiB
	maxDesktopFrameBodyBytes = 16 << 20 // 16 MiB

	daemonPermsCacheTTL       = 2 * time.Second
	daemonPingCacheTTL        = 2 * time.Second
	daemonPingStaleTTL        = 10 * time.Second
	meshPeersCacheTTL         = 2 * time.Second
	meshPeersCacheStaleTTL    = 30 * time.Second
	vaultReadCacheTTL         = 2 * time.Second
	vaultStatusStaleTTL       = 10 * time.Second
	daemonFrameCacheTTL       = 80 * time.Millisecond
	daemonFrameStaleTTL       = 1200 * time.Millisecond
	daemonFrameFallbackMaxAge = 15 * time.Second
	daemonFrameBGRefreshLimit = 2 * time.Second
	maxDaemonFrameItems       = 64
	maxVaultCacheItems        = 64
)

// ErrPebbleDaemonUnreachable indicates that the local Pebble host-daemon could
// not be reached (e.g. connection refused, DNS error, or timeout) and callers
// should gracefully fall back to the local store.
var ErrPebbleDaemonUnreachable = errors.New("bridge: pebble host-daemon unreachable")

// ErrPebbleDaemonUnauthorized indicates that the linked local Pebble host-daemon
// rejected our Bearer API token (HTTP 401) even after reloading token files from disk.
// Callers MUST NOT forward this as a :7890 HTTP 401 to clients (which would falsely
// trigger client session expiration); instead fall back locally or return 502/503.
var ErrPebbleDaemonUnauthorized = errors.New("bridge: pebble host-daemon upstream auth failed")

const defaultTokenRefreshCooldown = 500 * time.Millisecond

var upstreamAuthFailedJSON = []byte("{\"code\":\"upstream_auth_failed\",\"error\":\"upstream pebble daemon authentication failed\"}\n")

type daemonAuthState struct {
	token           string
	authHeaderVal   string
	authHeaderSlice []string
}

func newDaemonAuthState(token string) *daemonAuthState {
	tok := strings.TrimSpace(token)
	if tok == "" {
		return &daemonAuthState{}
	}
	val := "Bearer " + tok
	return &daemonAuthState{
		token:           tok,
		authHeaderVal:   val,
		authHeaderSlice: []string{val},
	}
}

type daemonAuthTransport struct {
	client *PebbleDaemonClient
	base   http.RoundTripper
}

func (t *daemonAuthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	auth := t.client.currentAuthState()
	if len(auth.authHeaderSlice) > 0 {
		req.Header["Authorization"] = auth.authHeaderSlice
	} else {
		delete(req.Header, "Authorization")
	}

	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusUnauthorized {
		return resp, nil
	}

	nextAuth, changed := t.client.refreshTokenAfter401(auth.token)
	if changed && (req.Body == nil || req.Body == http.NoBody || req.GetBody != nil) {
		drainHTTPBody(resp.Body)
		_ = resp.Body.Close()

		retryReq := req.Clone(req.Context())
		if req.GetBody != nil {
			body, bodyErr := req.GetBody()
			if bodyErr != nil {
				return nil, ErrPebbleDaemonUnauthorized
			}
			retryReq.Body = body
		}
		if len(nextAuth.authHeaderSlice) > 0 {
			retryReq.Header["Authorization"] = nextAuth.authHeaderSlice
		} else {
			delete(retryReq.Header, "Authorization")
		}
		resp, err = t.base.RoundTrip(retryReq)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusUnauthorized {
			return resp, nil
		}
	}

	// Never pass upstream 127.0.0.1:3789 HTTP 401 through to :7890 clients.
	drainHTTPBody(resp.Body)
	_ = resp.Body.Close()
	return nil, ErrPebbleDaemonUnauthorized
}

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

type proxyBufferPool struct {
	pool sync.Pool
}

func newProxyBufferPool() *proxyBufferPool {
	return &proxyBufferPool{
		pool: sync.Pool{
			New: func() any {
				b := make([]byte, 32<<10)
				return &b
			},
		},
	}
}

func (p *proxyBufferPool) Get() []byte {
	return *(p.pool.Get().(*[]byte))
}

func (p *proxyBufferPool) Put(b []byte) {
	if cap(b) < 32<<10 {
		return
	}
	b = b[:cap(b)]
	p.pool.Put(&b)
}

var frameReadBufPool = sync.Pool{
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, 64<<10))
	},
}

func newTunedTransport() *http.Transport {
	baseDialer := &net.Dialer{
		Timeout:   3 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := baseDialer.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			if tc, ok := conn.(*net.TCPConn); ok {
				_ = tc.SetNoDelay(true)
			}
			return conn, nil
		},
		MaxIdleConns:          256,
		MaxIdleConnsPerHost:   128,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		DisableCompression:    true,
		WriteBufferSize:       64 << 10,
		ReadBufferSize:        64 << 10,
	}
}

type desktopProxyCtxKey struct{}

type desktopProxyCall struct {
	upstreamPath string
	hasCORS      bool
	err          error
}

type flightCall[V any] struct {
	done chan struct{}
	val  V
	err  error
}

type flightGroup[V any] struct {
	mu    sync.Mutex
	calls map[string]*flightCall[V]
}

func (g *flightGroup[V]) Do(key string, fn func() (V, error)) (V, error) {
	g.mu.Lock()
	if g.calls == nil {
		g.calls = make(map[string]*flightCall[V])
	}
	if c, ok := g.calls[key]; ok {
		g.mu.Unlock()
		<-c.done
		return c.val, c.err
	}
	c := &flightCall[V]{done: make(chan struct{})}
	g.calls[key] = c
	g.mu.Unlock()

	defer func() {
		g.mu.Lock()
		delete(g.calls, key)
		g.mu.Unlock()
		close(c.done)
	}()

	c.val, c.err = fn()
	return c.val, c.err
}

type cachedPermsEntry struct {
	resp      *desktop.PermissionsResponse
	expiresAt int64
}

type cachedPeersEntry struct {
	peers      []PebbleMeshPeer
	meshID     string
	expiresAt  int64
	staleUntil int64
	refreshing atomic.Bool
}

type cachedPingEntry struct {
	ok         bool
	expiresAt  int64
	staleUntil int64
	refreshing atomic.Bool
}

type cachedVaultStatusEntry struct {
	rawJSON    []byte
	statusOnce sync.Once
	status     map[string]any
	statusErr  error
	totalItems int
	expiresAt  int64
	staleUntil int64
	refreshing atomic.Bool
}

func (e *cachedVaultStatusEntry) parsedStatus() (map[string]any, error) {
	if e == nil || len(e.rawJSON) == 0 {
		return nil, nil
	}
	e.statusOnce.Do(func() {
		var out map[string]any
		if err := json.Unmarshal(e.rawJSON, &out); err != nil {
			e.statusErr = err
			return
		}
		e.status = out
	})
	return e.status, e.statusErr
}

type cachedVaultResponse struct {
	statusCode         int
	contentType        string
	contentDisposition string
	cacheControl       string
	contentTypeSlice   []string
	contentDispSlice   []string
	cacheControlSlice  []string
	contentLengthSlice []string
	body               []byte
	expiresAt          int64
}

type daemonFrameKey struct {
	target   string
	maxWidth int
	quality  int
}

type cachedDaemonFrame struct {
	jpeg       []byte
	storedAt   int64
	expiresAt  int64
	staleUntil int64
	refreshing *atomic.Bool
}

type lastDaemonFrameEntry struct {
	key   daemonFrameKey
	entry cachedDaemonFrame
}

type lastPermsEntry struct {
	target string
	entry  cachedPermsEntry
}

type lastVaultEntry struct {
	key   string
	entry cachedVaultResponse
}

var (
	defaultVaultContentTypeHeader = []string{"application/json; charset=utf-8"}
	jsonAcceptHeader              = []string{"application/json"}
	jsonContentTypeHeader         = []string{"application/json"}
	jpegAcceptHeader              = []string{"image/jpeg"}
	desktopProxyCallPool          = sync.Pool{
		New: func() any { return &desktopProxyCall{} },
	}
	jsonReadBufPool = sync.Pool{
		New: func() any {
			return bytes.NewBuffer(make([]byte, 0, 4096))
		},
	}
)

// PebbleDaemonClient communicates with a linked local Pebble host-daemon over HTTP.
// Its API token is unexported and never logged or serialized.
type PebbleDaemonClient struct {
	baseURL              string
	wsBaseURL            string
	parsedBaseURL        *url.URL
	desktopInputURL      *url.URL
	homeDir              string
	staticToken          bool
	authState            atomic.Pointer[daemonAuthState]
	tokenRefreshMu       sync.Mutex
	lastTokenRefreshNano atomic.Int64
	tokenRefreshCooldown time.Duration
	hopHeaderSlice       []string
	originHeaderSlice    []string
	httpClient           *http.Client
	wsHTTPClient         *http.Client
	proxyBufPool         *proxyBufferPool
	desktopProxy         *httputil.ReverseProxy
	remoteDesktopPort    string

	permsMu     sync.RWMutex
	permsCache  map[string]cachedPermsEntry
	lastPerms   atomic.Pointer[lastPermsEntry]
	permsFlight flightGroup[*desktop.PermissionsResponse]

	peersCache     atomic.Pointer[cachedPeersEntry]
	lastMeshID     atomic.Pointer[string]
	onMeshIDChange atomic.Pointer[func(string)]
	peersFlight    flightGroup[[]PebbleMeshPeer]

	vaultMu     sync.RWMutex
	vaultCache  map[string]cachedVaultResponse
	lastVault   atomic.Pointer[lastVaultEntry]
	vaultFlight flightGroup[cachedVaultResponse]

	vaultStatusCache  atomic.Pointer[cachedVaultStatusEntry]
	vaultStatusFlight flightGroup[*cachedVaultStatusEntry]

	pingCache  atomic.Pointer[cachedPingEntry]
	pingFlight flightGroup[bool]

	frameMu     sync.RWMutex
	frameCache  map[daemonFrameKey]cachedDaemonFrame
	lastFrame   atomic.Pointer[lastDaemonFrameEntry]
	frameFlight flightGroup[[]byte]

	sseMu     sync.Mutex
	sseClient *sseclient.Client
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

	staticToken := false
	token := strings.TrimSpace(cfg.Token)
	if token != "" {
		staticToken = true
	} else {
		token = DiscoverPebbleAPIToken(cfg.HomeDir)
	}

	var transport http.RoundTripper
	if cfg.HTTPClient != nil && cfg.HTTPClient.Transport != nil {
		transport = cfg.HTTPClient.Transport
	} else {
		transport = newTunedTransport()
	}

	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout:   defaultPebbleHTTPTimeout,
			Transport: transport,
		}
	}

	port := strings.TrimSpace(cfg.RemoteDesktopPort)
	if port == "" {
		port = DefaultRemoteDesktopPort
	}

	bufPool := newProxyBufferPool()

	c := &PebbleDaemonClient{
		baseURL:              base,
		homeDir:              strings.TrimSpace(cfg.HomeDir),
		staticToken:          staticToken,
		tokenRefreshCooldown: defaultTokenRefreshCooldown,
		hopHeaderSlice:       []string{"1"},
		originHeaderSlice:    []string{base},
		httpClient:           httpClient,
		wsHTTPClient:         &http.Client{Transport: transport},
		proxyBufPool:         bufPool,
		remoteDesktopPort:    port,
	}
	c.authState.Store(newDaemonAuthState(token))

	if u, err := url.Parse(base); err == nil && u.Scheme != "" && u.Host != "" {
		c.parsedBaseURL = u
		inputURL := *u
		inputURL.Path = "/api/desktop/input"
		inputURL.RawPath = ""
		inputURL.RawQuery = ""
		c.desktopInputURL = &inputURL
		wsScheme := "ws"
		if strings.EqualFold(u.Scheme, "https") || strings.EqualFold(u.Scheme, "wss") {
			wsScheme = "wss"
		}
		c.wsBaseURL = wsScheme + "://" + u.Host
		c.desktopProxy = &httputil.ReverseProxy{
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.Out.URL.Scheme = u.Scheme
				pr.Out.URL.Host = u.Host
				pr.Out.Host = u.Host
				if call, ok := pr.In.Context().Value(desktopProxyCtxKey{}).(*desktopProxyCall); ok && call != nil {
					pr.Out.URL.Path = call.upstreamPath
				} else {
					pr.Out.URL.Path = pr.In.URL.Path
				}
				pr.Out.URL.RawPath = ""
				pr.Out.URL.RawQuery = pr.In.URL.RawQuery

				if auth := c.currentAuthState(); len(auth.authHeaderSlice) > 0 {
					pr.Out.Header["Authorization"] = auth.authHeaderSlice
				} else {
					delete(pr.Out.Header, "Authorization")
				}
				// Mark proxied hop to prevent bidirectional fallback loops.
				pr.Out.Header[DesktopProxyHopHeader] = c.hopHeaderSlice
				// Rewrite Origin to the local Pebble daemon base URL so bot-hub's
				// WebSocket origin check accepts LAN/mobile/web clients.
				pr.Out.Header["Origin"] = c.originHeaderSlice
			},
			Transport:     &daemonAuthTransport{client: c, base: transport},
			BufferPool:    bufPool,
			FlushInterval: -1,
			ModifyResponse: func(resp *http.Response) error {
				if resp.Request != nil {
					if call, ok := resp.Request.Context().Value(desktopProxyCtxKey{}).(*desktopProxyCall); ok && call != nil && call.hasCORS {
						resp.Header.Del("Access-Control-Allow-Origin")
						resp.Header.Del("Access-Control-Allow-Methods")
						resp.Header.Del("Access-Control-Allow-Headers")
						resp.Header.Del("Access-Control-Allow-Credentials")
					}
				}
				return nil
			},
			ErrorHandler: func(rw http.ResponseWriter, req *http.Request, err error) {
				if req != nil {
					if call, ok := req.Context().Value(desktopProxyCtxKey{}).(*desktopProxyCall); ok && call != nil {
						call.err = err
					}
				}
				if errors.Is(err, context.Canceled) {
					return
				}
				if errors.Is(err, ErrPebbleDaemonUnauthorized) {
					rw.Header().Set("Content-Type", "application/json; charset=utf-8")
					rw.WriteHeader(http.StatusBadGateway)
					_, _ = rw.Write(upstreamAuthFailedJSON)
					return
				}
				http.Error(rw, fmt.Sprintf("pebble daemon proxy error: %v", err), http.StatusBadGateway)
			},
		}
	}

	return c
}

var emptyDaemonAuthState = &daemonAuthState{}

func (c *PebbleDaemonClient) currentAuthState() *daemonAuthState {
	if c == nil {
		return emptyDaemonAuthState
	}
	if st := c.authState.Load(); st != nil {
		return st
	}
	return emptyDaemonAuthState
}

func (c *PebbleDaemonClient) currentToken() string {
	return c.currentAuthState().token
}

func invalidateTokenFileCache() {
	tokenFileCacheMu.Lock()
	clear(tokenFileCache)
	tokenFileCacheMu.Unlock()
}

// refreshTokenAfter401 reloads the upstream Pebble host-daemon Bearer token from
// disk/env with single-flight locking and rate-limiting cooldown. Returns the
// updated auth state and true if a distinct non-empty token was loaded.
func (c *PebbleDaemonClient) refreshTokenAfter401(failedToken string) (*daemonAuthState, bool) {
	if c == nil || c.staticToken {
		return c.currentAuthState(), false
	}
	if cur := c.currentAuthState(); cur.token != "" && cur.token != failedToken {
		return cur, true
	}

	c.tokenRefreshMu.Lock()
	defer c.tokenRefreshMu.Unlock()

	cur := c.currentAuthState()
	if cur.token != "" && cur.token != failedToken {
		return cur, true
	}

	cooldown := c.tokenRefreshCooldown
	now := time.Now().UnixNano()
	if cooldown > 0 {
		if last := c.lastTokenRefreshNano.Load(); last != 0 && now-last < int64(cooldown) {
			return cur, false
		}
	}
	c.lastTokenRefreshNano.Store(now)

	invalidateTokenFileCache()
	fresh := strings.TrimSpace(DiscoverPebbleAPIToken(c.homeDir))
	if fresh == "" || fresh == failedToken {
		return cur, false
	}

	next := newDaemonAuthState(fresh)
	c.authState.Store(next)
	c.InvalidateAllCaches()
	return next, true
}

func (c *PebbleDaemonClient) doHTTPWithAuthRetry(buildReq func(auth *daemonAuthState) (*http.Request, error)) (*http.Response, error) {
	auth := c.currentAuthState()
	req, err := buildReq(auth)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		return resp, nil
	}

	nextAuth, changed := c.refreshTokenAfter401(auth.token)
	if !changed {
		return resp, nil
	}
	drainHTTPBody(resp.Body)
	_ = resp.Body.Close()

	retryReq, err := buildReq(nextAuth)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, err)
	}
	retryResp, err := c.httpClient.Do(retryReq)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, err)
	}
	return retryResp, nil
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
	return c != nil && c.currentToken() != ""
}

// InvalidateAllCaches clears all short-TTL daemon HTTP caches immediately.
func (c *PebbleDaemonClient) InvalidateAllCaches() {
	if c == nil {
		return
	}
	c.InvalidatePingCache()
	c.InvalidateMeshPeersCache()
	c.InvalidateVaultCache()
	c.InvalidateDesktopPermissionsCache("")
}

// StartEventSync subscribes to the linked Pebble host-daemon's /api/events SSE stream
// using pebble-kit/sseclient. Whenever the daemon emits peer, vault, status, or pairing
// events, cached HTTP state is invalidated immediately and onEvent is invoked so callers
// can broadcast a 0ms downstream SSE update.
func (c *PebbleDaemonClient) StartEventSync(ctx context.Context, onEvent func(event, id string, data []byte)) {
	if c == nil || c.baseURL == "" {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}

	c.sseMu.Lock()
	if c.sseClient != nil {
		c.sseMu.Unlock()
		return
	}

	var sawDisconnect atomic.Bool
	staticHeaders := make(http.Header, 1)
	staticHeaders.Set(DesktopProxyHopHeader, "1")

	client := sseclient.New(sseclient.Config{
		URL:            c.baseURL + "/api/events",
		HTTPClient:     c.wsHTTPClient,
		StaticHeaders:  staticHeaders,
		InitialBackoff: 100 * time.Millisecond,
		MaxBackoff:     5 * time.Second,
		AuthToken: func(context.Context) (string, error) {
			if sawDisconnect.Load() {
				_, _ = c.refreshTokenAfter401(c.currentToken())
			}
			return c.currentToken(), nil
		},
		OnConnect: func() {
			c.InvalidateAllCaches()
			if sawDisconnect.Swap(false) && onEvent != nil {
				onEvent("resync_required", "", []byte(`{"reason":"daemon_reconnected"}`))
			}
		},
		OnDisconnect: func(err error) {
			sawDisconnect.Store(true)
			c.InvalidatePingCache()
			if err != nil {
				msg := err.Error()
				if strings.Contains(msg, "401") || strings.Contains(msg, "403") {
					_, _ = c.refreshTokenAfter401(c.currentToken())
				}
			}
		},
		OnEvent: func(event, id string, data []byte) {
			c.invalidateCachesForDaemonEvent(event)
			if onEvent != nil {
				onEvent(event, id, data)
			}
		},
	})
	c.sseClient = client
	c.sseMu.Unlock()

	client.Start(ctx)
}

// StopEventSync stops the background /api/events SSE subscription if active.
func (c *PebbleDaemonClient) StopEventSync() {
	if c == nil {
		return
	}
	c.sseMu.Lock()
	client := c.sseClient
	c.sseClient = nil
	c.sseMu.Unlock()
	if client != nil {
		client.Stop()
	}
}

func asciiLowerTrimEvent(s string) string {
	s = strings.TrimSpace(s)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' || c >= 0x80 {
			return strings.ToLower(s)
		}
	}
	return s
}

func (c *PebbleDaemonClient) invalidateCachesForDaemonEvent(event string) {
	ev := asciiLowerTrimEvent(event)
	switch ev {
	case "", "resync_required", "message":
		c.InvalidateAllCaches()
		return
	case "ready":
		c.InvalidatePingCache()
		return
	case "vault_changed":
		c.InvalidateVaultCache()
		c.InvalidatePingCache()
		return
	case "peers_updated", "nodes_changed", "pairing_request", "pairing_request_resolved", "settings_changed":
		c.InvalidateMeshPeersCache()
		c.InvalidatePingCache()
		c.InvalidateDesktopPermissionsCache("")
		return
	case "desktop", "desktop_target", "takeover":
		c.InvalidateDesktopPermissionsCache("")
		c.InvalidatePingCache()
		return
	}
	switch {
	case strings.Contains(ev, "vault") || strings.Contains(ev, "autofill"):
		c.InvalidateVaultCache()
		c.InvalidatePingCache()
	case strings.Contains(ev, "node") || strings.Contains(ev, "peer") || strings.Contains(ev, "cluster") || strings.Contains(ev, "mesh") ||
		strings.Contains(ev, "host") || strings.Contains(ev, "pair") || strings.Contains(ev, "status") ||
		strings.Contains(ev, "device") || strings.Contains(ev, "setting") || strings.Contains(ev, "permission"):
		c.InvalidateMeshPeersCache()
		c.InvalidatePingCache()
		c.InvalidateDesktopPermissionsCache("")
	case strings.Contains(ev, "desktop") || strings.Contains(ev, "takeover"):
		c.InvalidateDesktopPermissionsCache("")
		c.InvalidatePingCache()
	default:
		c.InvalidatePingCache()
	}
}

// InvalidatePingCache clears the cached daemon health probe result.
func (c *PebbleDaemonClient) InvalidatePingCache() {
	if c == nil {
		return
	}
	c.pingCache.Store(nil)
}

// TryCachedPing checks the lock-free ping cache without blocking on network I/O.
// Returns (ok, true) when a fresh or stale-while-revalidate entry is available,
// triggering an async refresh when in the stale window.
func (c *PebbleDaemonClient) TryCachedPing() (bool, bool) {
	if c == nil || c.baseURL == "" {
		return false, true
	}
	now := time.Now().UnixNano()
	if snap := c.pingCache.Load(); snap != nil {
		if now < snap.expiresAt {
			return snap.ok, true
		}
		if now < snap.staleUntil {
			if snap.refreshing.CompareAndSwap(false, true) {
				go func(e *cachedPingEntry) {
					defer e.refreshing.Store(false)
					_, _ = c.refreshPing(context.Background())
				}(snap)
			}
			return snap.ok, true
		}
	}
	return false, false
}

// Ping checks whether the linked Pebble host-daemon is reachable via GET /api/health.
// Uses stale-while-revalidate caching (2s fresh, 10s stale) with singleflight coalescing.
func (c *PebbleDaemonClient) Ping(ctx context.Context) bool {
	if ok, hit := c.TryCachedPing(); hit {
		return ok
	}
	ok, _ := c.refreshPing(ctx)
	return ok
}

func (c *PebbleDaemonClient) refreshPing(ctx context.Context) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return c.pingFlight.Do("ping", func() (bool, error) {
		if snap := c.pingCache.Load(); snap != nil && time.Now().UnixNano() < snap.expiresAt {
			return snap.ok, nil
		}
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultPebbleHTTPTimeout)
		defer cancel()

		resp, err := c.doHTTPWithAuthRetry(func(auth *daemonAuthState) (*http.Request, error) {
			req, reqErr := c.newDaemonRequest(fetchCtx, http.MethodGet, "/api/health", "", nil)
			if reqErr != nil {
				return nil, reqErr
			}
			if len(auth.authHeaderSlice) > 0 {
				req.Header["Authorization"] = auth.authHeaderSlice
			}
			return req, nil
		})
		ok := false
		if err == nil {
			drainHTTPBody(resp.Body)
			_ = resp.Body.Close()
			ok = resp.StatusCode >= 200 && resp.StatusCode < 300
		}
		nowTime := time.Now()
		c.pingCache.Store(&cachedPingEntry{
			ok:         ok,
			expiresAt:  nowTime.Add(daemonPingCacheTTL).UnixNano(),
			staleUntil: nowTime.Add(daemonPingStaleTTL).UnixNano(),
		})
		return ok, nil
	})
}

// extractJSONIntFieldFast extracts a non-negative integer value for a known JSON key
// (e.g. `"totalItems"`) directly from raw JSON bytes without reflection json.Unmarshal.
func extractJSONIntFieldFast(body []byte, keyLiteral string) (int, bool) {
	idx := bytes.Index(body, unsafe.Slice(unsafe.StringData(keyLiteral), len(keyLiteral)))
	if idx < 0 {
		return 0, false
	}
	p := idx + len(keyLiteral)
	for p < len(body) && (body[p] == ' ' || body[p] == '\t' || body[p] == '\r' || body[p] == '\n') {
		p++
	}
	if p >= len(body) || body[p] != ':' {
		return 0, false
	}
	p++
	for p < len(body) && (body[p] == ' ' || body[p] == '\t' || body[p] == '\r' || body[p] == '\n') {
		p++
	}
	if p >= len(body) || body[p] < '0' || body[p] > '9' {
		return 0, false
	}
	val := 0
	for p < len(body) && body[p] >= '0' && body[p] <= '9' {
		val = val*10 + int(body[p]-'0')
		p++
	}
	if p < len(body) && (body[p] == '.' || body[p] == 'e' || body[p] == 'E') {
		return 0, false
	}
	return val, true
}

func extractVaultTotalItemsFast(rawJSON []byte) (int, bool) {
	return extractJSONIntFieldFast(rawJSON, `"totalItems"`)
}

func extractVaultTotalItems(statusMap map[string]any) int {
	if statusMap == nil {
		return 0
	}
	if raw, ok := statusMap["totalItems"]; ok {
		switch v := raw.(type) {
		case float64:
			return int(v)
		case int:
			return v
		case int64:
			return int(v)
		}
	}
	return 0
}

func cloneShallowMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (c *PebbleDaemonClient) tryCachedVaultStatus() *cachedVaultStatusEntry {
	now := time.Now().UnixNano()
	if snap := c.vaultStatusCache.Load(); snap != nil {
		if now < snap.expiresAt {
			return snap
		}
		if now < snap.staleUntil {
			if snap.refreshing.CompareAndSwap(false, true) {
				go func(e *cachedVaultStatusEntry) {
					defer e.refreshing.Store(false)
					_, _ = c.refreshVaultStatus(context.Background())
				}(snap)
			}
			return snap
		}
	}
	return nil
}

func (c *PebbleDaemonClient) fetchVaultStatusCached(ctx context.Context) (*cachedVaultStatusEntry, error) {
	if c == nil || c.baseURL == "" {
		return nil, ErrPebbleDaemonUnreachable
	}
	if snap := c.tryCachedVaultStatus(); snap != nil {
		return snap, nil
	}
	return c.refreshVaultStatus(ctx)
}

func (c *PebbleDaemonClient) refreshVaultStatus(ctx context.Context) (*cachedVaultStatusEntry, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return c.vaultStatusFlight.Do("vault_status", func() (*cachedVaultStatusEntry, error) {
		if snap := c.vaultStatusCache.Load(); snap != nil && time.Now().UnixNano() < snap.expiresAt {
			return snap, nil
		}
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultPebbleHTTPTimeout)
		defer cancel()

		raw, err := c.getRawJSON(fetchCtx, "/api/vault/status")
		if err != nil {
			return nil, err
		}
		trimmed := trimASCIIBytesBridge(raw)
		if len(trimmed) < 2 || trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' || !json.Valid(trimmed) {
			return nil, fmt.Errorf("bridge: decode /api/vault/status response: invalid JSON object")
		}

		totalItems, ok := extractVaultTotalItemsFast(trimmed)
		nowTime := time.Now()
		entry := &cachedVaultStatusEntry{
			rawJSON:    trimmed,
			totalItems: totalItems,
			expiresAt:  nowTime.Add(vaultReadCacheTTL).UnixNano(),
			staleUntil: nowTime.Add(vaultStatusStaleTTL).UnixNano(),
		}
		if !ok {
			if statusMap, parseErr := entry.parsedStatus(); parseErr == nil {
				entry.totalItems = extractVaultTotalItems(statusMap)
			}
		}
		c.vaultStatusCache.Store(entry)
		return entry, nil
	})
}

// FetchVaultStatusRawJSON returns the cached raw JSON object bytes from GET /api/vault/status
// without unmarshaling into a map[string]any or re-marshaling via reflection.
func (c *PebbleDaemonClient) FetchVaultStatusRawJSON(ctx context.Context) ([]byte, error) {
	entry, err := c.fetchVaultStatusCached(ctx)
	if err != nil {
		return nil, err
	}
	return entry.rawJSON, nil
}

// FetchVaultStatus queries GET /api/vault/status on the linked Pebble host-daemon.
// Uses stale-while-revalidate caching (2s fresh, 10s stale) with singleflight coalescing,
// invalidated immediately on any mutating Vault request.
func (c *PebbleDaemonClient) FetchVaultStatus(ctx context.Context) (map[string]any, error) {
	entry, err := c.fetchVaultStatusCached(ctx)
	if err != nil {
		return nil, err
	}
	statusMap, parseErr := entry.parsedStatus()
	if parseErr != nil {
		return nil, parseErr
	}
	return cloneShallowMap(statusMap), nil
}

// TryCachedVaultItemCount checks the lock-free vault status cache without blocking on network I/O.
// Returns (count, true, true) on a valid cache hit, (0, false, true) when the client is unconfigured,
// or (0, false, false) when a live daemon refresh is required.
func (c *PebbleDaemonClient) TryCachedVaultItemCount() (count int, valid bool, hit bool) {
	if c == nil || c.baseURL == "" {
		return 0, false, true
	}
	if snap := c.tryCachedVaultStatus(); snap != nil {
		return snap.totalItems, len(snap.rawJSON) > 0, true
	}
	return 0, false, false
}

// FetchVaultItemCount returns the cached totalItems count from GET /api/vault/status
// without allocating a cloned status map.
func (c *PebbleDaemonClient) FetchVaultItemCount(ctx context.Context) (int, bool) {
	if count, valid, hit := c.TryCachedVaultItemCount(); hit {
		return count, valid
	}
	entry, err := c.fetchVaultStatusCached(ctx)
	if err != nil || entry == nil || len(entry.rawJSON) == 0 {
		return 0, false
	}
	return entry.totalItems, true
}

// ProxyAutofillRequest forwards an /api/autofill/* HTTP request to the linked
// Pebble host-daemon with Authorization: Bearer <token> and DesktopProxyHopHeader.
// On transport failure, r.Body is restored and ErrPebbleDaemonUnreachable is returned
// without writing to w so callers may fall back locally when appropriate.
// newDaemonRequest constructs an *http.Request targeting the local Pebble host-daemon
// by cloning c.parsedBaseURL directly instead of concatenating baseURL + path + query
// and re-running url.Parse on every request.
func (c *PebbleDaemonClient) newDaemonRequest(ctx context.Context, method, path, rawQuery string, bodyBytes []byte) (*http.Request, error) {
	if c.parsedBaseURL != nil {
		u := *c.parsedBaseURL
		u.Path = path
		u.RawPath = ""
		u.RawQuery = rawQuery
		return newDaemonRequestForURL(ctx, method, &u, bodyBytes, 5), nil
	}
	targetURL := c.baseURL + path
	if rawQuery != "" {
		targetURL += "?" + rawQuery
	}
	var reqBody io.Reader
	if len(bodyBytes) > 0 {
		reqBody = bytes.NewReader(bodyBytes)
	}
	return http.NewRequestWithContext(ctx, method, targetURL, reqBody)
}

func newDaemonRequestForURL(ctx context.Context, method string, u *url.URL, bodyBytes []byte, headerCap int) *http.Request {
	req := (&http.Request{
		Method:     method,
		URL:        u,
		Proto:      "HTTP/1.1",
		ProtoMajor: 1,
		ProtoMinor: 1,
		Header:     make(http.Header, headerCap),
		Host:       u.Host,
	}).WithContext(ctx)
	if len(bodyBytes) > 0 {
		req.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		req.ContentLength = int64(len(bodyBytes))
		b := bodyBytes
		req.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(b)), nil
		}
	}
	return req
}

func acquireJSONReadBuf() *bytes.Buffer {
	buf := jsonReadBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func releaseJSONReadBuf(buf *bytes.Buffer) {
	if buf != nil && buf.Cap() <= 256*1024 {
		buf.Reset()
		jsonReadBufPool.Put(buf)
	}
}

const daemonDrainMaxBytes = 4096

var smallIOScratchPool = sync.Pool{
	New: func() any {
		return new([512]byte)
	},
}

// drainHTTPBody discards up to 4 KiB from r using a pooled 512B scratch buffer so
// HTTP keep-alive connections can be reused with zero heap allocations (no
// io.LimitedReader escape and no 32 KiB io.Copy buffer borrow).
func drainHTTPBody(r io.Reader) {
	if r == nil {
		return
	}
	scratch := smallIOScratchPool.Get().(*[512]byte)
	defer smallIOScratchPool.Put(scratch)
	rem := daemonDrainMaxBytes
	for rem > 0 {
		n := len(scratch)
		if n > rem {
			n = rem
		}
		nr, err := r.Read(scratch[:n])
		rem -= nr
		if err != nil {
			return
		}
	}
}

// readFromBounded reads up to limit bytes from r directly into buf without
// allocating an io.LimitedReader wrapper.
func readFromBounded(buf *bytes.Buffer, r io.Reader, limit int64) (int64, error) {
	if r == nil || limit <= 0 {
		return 0, nil
	}
	var total int64
	for total < limit {
		rem := limit - total
		if buf.Cap()-buf.Len() < 512 {
			grow := 512
			if rem < int64(grow) {
				grow = int(rem)
			}
			buf.Grow(grow)
		}
		avail := buf.AvailableBuffer()
		avail = avail[:cap(avail)]
		if int64(len(avail)) > rem {
			avail = avail[:int(rem)]
		}
		n, err := r.Read(avail)
		if n > 0 {
			buf.Write(avail[:n])
			total += int64(n)
		}
		if err != nil {
			if err == io.EOF {
				return total, nil
			}
			return total, err
		}
	}
	return total, nil
}

// copyBounded copies up to limit bytes from r to w using a pooled 512B buffer,
// avoiding io.LimitReader and scratch buffer heap allocations.
func copyBounded(w io.Writer, r io.Reader, limit int64) (int64, error) {
	if r == nil || w == nil || limit <= 0 {
		return 0, nil
	}
	scratch := smallIOScratchPool.Get().(*[512]byte)
	defer smallIOScratchPool.Put(scratch)
	var total int64
	for total < limit {
		rem := limit - total
		want := len(scratch)
		if int64(want) > rem {
			want = int(rem)
		}
		nr, rErr := r.Read(scratch[:want])
		if nr > 0 {
			nw, wErr := w.Write(scratch[:nr])
			total += int64(nw)
			if wErr != nil {
				return total, wErr
			}
			if nw != nr {
				return total, io.ErrShortWrite
			}
		}
		if rErr != nil {
			if rErr == io.EOF {
				return total, nil
			}
			return total, rErr
		}
	}
	return total, nil
}

func copyTrimmedHeader(dst, src http.Header, key string) {
	vals := src[key]
	if len(vals) == 0 {
		return
	}
	trimmed := trimASCIIWhitespaceBridge(vals[0])
	if trimmed == "" {
		return
	}
	if trimmed == vals[0] {
		dst[key] = vals[:1]
	} else {
		dst[key] = []string{trimmed}
	}
}

func (c *PebbleDaemonClient) doProxyRequest(r *http.Request, method string, addHop bool, errOp string) (*http.Response, error) {
	var bodyBytes []byte
	if r.Body != nil && r.Body != http.NoBody {
		var err error
		bodyBytes, err = readProxyRequestBody(r.Body, maxVaultProxyBodyBytes)
		_ = r.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("bridge: read %s request body: %w", errOp, err)
		}
		// Restore immediately in case caller inspects body after an error.
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	}

	resp, err := c.doHTTPWithAuthRetry(func(auth *daemonAuthState) (*http.Request, error) {
		upReq, reqErr := c.newDaemonRequest(r.Context(), method, r.URL.Path, r.URL.RawQuery, bodyBytes)
		if reqErr != nil {
			return nil, reqErr
		}
		copyTrimmedHeader(upReq.Header, r.Header, "Content-Type")
		copyTrimmedHeader(upReq.Header, r.Header, "Accept")
		if addHop {
			if len(c.hopHeaderSlice) > 0 {
				upReq.Header[DesktopProxyHopHeader] = c.hopHeaderSlice
			} else {
				upReq.Header.Set(DesktopProxyHopHeader, "1")
			}
		}
		if len(auth.authHeaderSlice) > 0 {
			upReq.Header["Authorization"] = auth.authHeaderSlice
		}
		return upReq, nil
	})
	if err != nil {
		if bodyBytes != nil {
			r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		}
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		drainHTTPBody(resp.Body)
		_ = resp.Body.Close()
		if bodyBytes != nil {
			r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		}
		return nil, ErrPebbleDaemonUnauthorized
	}
	return resp, nil
}

func (c *PebbleDaemonClient) writeProxyResponse(w http.ResponseWriter, resp *http.Response, includeDisposition bool) {
	wh := w.Header()
	if ctVals := resp.Header["Content-Type"]; len(ctVals) > 0 && ctVals[0] != "" {
		wh["Content-Type"] = ctVals
	} else if len(wh["Content-Type"]) == 0 {
		wh["Content-Type"] = defaultVaultContentTypeHeader
	}
	if includeDisposition {
		if cdVals := resp.Header["Content-Disposition"]; len(cdVals) > 0 && cdVals[0] != "" {
			wh["Content-Disposition"] = cdVals
		}
	}
	if ccVals := resp.Header["Cache-Control"]; len(ccVals) > 0 && ccVals[0] != "" {
		wh["Cache-Control"] = ccVals
	}
	w.WriteHeader(resp.StatusCode)
	if c.proxyBufPool != nil {
		copyBuf := c.proxyBufPool.Get()
		_, _ = io.CopyBuffer(w, resp.Body, copyBuf)
		c.proxyBufPool.Put(copyBuf)
	} else {
		_, _ = io.Copy(w, resp.Body)
	}
}

// ProxyAutofillRequest forwards an /api/autofill/* HTTP request to the linked
// Pebble host-daemon with Authorization: Bearer <token> and DesktopProxyHopHeader.
// On transport failure, r.Body is restored and ErrPebbleDaemonUnreachable is returned
// without writing to w so callers may fall back locally when appropriate.
func (c *PebbleDaemonClient) ProxyAutofillRequest(w http.ResponseWriter, r *http.Request) error {
	if c == nil || c.baseURL == "" {
		return ErrPebbleDaemonUnreachable
	}
	resp, err := c.doProxyRequest(r, r.Method, true, "autofill")
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	c.writeProxyResponse(w, resp, false)
	return nil
}

// DiscoverPebbleAPIToken resolves the local Pebble host-daemon Bearer token in order:
//  1. PEBBLE_API_TOKEN environment variable
//  2. ~/Library/Application Support/bot-hub/config/bots.json -> http.apiToken
//  3. $XDG_CONFIG_HOME/bot-hub/config/bots.json -> http.apiToken (when XDG_CONFIG_HOME is set)
//  4. ~/.config/bot-hub/config/bots.json -> http.apiToken
//  5. ~/.pebble/agent-vault.token
func pickFreshestConfigToken(pathsList []string) string {
	var (
		bestTok  string
		bestNano int64
		seen     [4]os.FileInfo
		seenN    int
	)
	for _, p := range pathsList {
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		dup := false
		for i := 0; i < seenN; i++ {
			if os.SameFile(seen[i], st) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		if seenN < len(seen) {
			seen[seenN] = st
			seenN++
		}
		mt := st.ModTime().UnixNano()
		if bestTok != "" && mt <= bestNano {
			continue
		}
		tok := readCachedTokenFileWithStat(p, st, true)
		if tok == "" {
			continue
		}
		bestTok = tok
		bestNano = mt
	}
	return bestTok
}

func tryBotHubConfigInBase(base string) string {
	paths := [3]string{
		filepath.Join(base, "Pebble", "config", "bots.json"),
		filepath.Join(base, "pebble", "config", "bots.json"),
		filepath.Join(base, "bot-hub", "config", "bots.json"),
	}
	return pickFreshestConfigToken(paths[:])
}

func DiscoverPebbleAPIToken(homeDir string) string {
	if envTok := strings.TrimSpace(os.Getenv("PEBBLE_API_TOKEN")); envTok != "" {
		return envTok
	}

	home := strings.TrimSpace(homeDir)
	useDefaultPaths := home == ""
	if useDefaultPaths {
		if h, err := os.UserHomeDir(); err == nil {
			home = strings.TrimSpace(h)
		}
	}

	if useDefaultPaths {
		if explicitDir := strings.TrimSpace(os.Getenv("PEBBLE_DATA_DIR")); explicitDir != "" {
			if tok := readCachedTokenFile(filepath.Join(explicitDir, "config", "bots.json"), true); tok != "" {
				return tok
			}
		}
		if explicitDir := strings.TrimSpace(os.Getenv("BOT_HUB_DATA_DIR")); explicitDir != "" {
			if tok := readCachedTokenFile(filepath.Join(explicitDir, "config", "bots.json"), true); tok != "" {
				return tok
			}
		}
		sibDirs := paths.CandidateSiblingDirs(paths.AppPebbleRemoteDesktop)
		cfgPaths := make([]string, 0, len(sibDirs))
		for _, dir := range sibDirs {
			cfgPaths = append(cfgPaths, filepath.Join(dir, "config", "bots.json"))
		}
		if tok := pickFreshestConfigToken(cfgPaths); tok != "" {
			return tok
		}
	} else if home != "" {
		if tok := tryBotHubConfigInBase(filepath.Join(home, "Library", "Application Support")); tok != "" {
			return tok
		}
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		if tok := tryBotHubConfigInBase(xdg); tok != "" {
			return tok
		}
	}
	if home != "" {
		if tok := tryBotHubConfigInBase(filepath.Join(home, ".config")); tok != "" {
			return tok
		}
	}

	var agentTokPath string
	if useDefaultPaths {
		agentTokPath = paths.AgentVaultTokenPath()
	} else if home != "" {
		agentTokPath = filepath.Join(home, ".pebble", "agent-vault.token")
	}
	if agentTokPath != "" {
		if tok := readCachedTokenFile(agentTokPath, false); tok != "" {
			return tok
		}
	}

	return ""
}

type cachedTokenFile struct {
	modTimeNano int64
	size        int64
	parseJSON   bool
	token       string
}

const maxTokenFileCacheEntries = 32

var (
	tokenFileCacheMu sync.RWMutex
	tokenFileCache   map[string]cachedTokenFile
)

func readCachedTokenFile(path string, parseJSON bool) string {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return ""
	}
	return readCachedTokenFileWithStat(path, st, parseJSON)
}

func readCachedTokenFileWithStat(path string, st os.FileInfo, parseJSON bool) string {
	modNano := st.ModTime().UnixNano()
	size := st.Size()

	tokenFileCacheMu.RLock()
	if entry, ok := tokenFileCache[path]; ok && entry.modTimeNano == modNano && entry.size == size && entry.parseJSON == parseJSON {
		tokenFileCacheMu.RUnlock()
		return expandTokenEnvRefs(entry.token, path)
	}
	tokenFileCacheMu.RUnlock()

	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var tok string
	if parseJSON {
		var cfg struct {
			APIToken string `json:"apiToken"`
			HTTP     struct {
				APIToken string `json:"apiToken"`
			} `json:"http"`
		}
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return ""
		}
		tok = strings.TrimSpace(cfg.HTTP.APIToken)
		if tok == "" {
			tok = strings.TrimSpace(cfg.APIToken)
		}
	} else {
		tok = strings.TrimSpace(string(raw))
	}

	tokenFileCacheMu.Lock()
	if tokenFileCache == nil {
		tokenFileCache = make(map[string]cachedTokenFile, 8)
	} else if len(tokenFileCache) >= maxTokenFileCacheEntries {
		clear(tokenFileCache)
	}
	tokenFileCache[path] = cachedTokenFile{
		modTimeNano: modNano,
		size:        size,
		parseJSON:   parseJSON,
		token:       tok,
	}
	tokenFileCacheMu.Unlock()
	return expandTokenEnvRefs(tok, path)
}

// expandTokenEnvRefs expands ${VAR} placeholders in a discovered token value
// against process environment variables first, then sibling .env files next to
// or one directory above tokenFilePath (e.g. config/.env or <app-dir>/.env).
// Returns "" if any ${VAR} placeholder cannot be resolved, so unexpanded literal
// placeholders like "${PEBBLE_API_TOKEN}" are never sent as Bearer tokens.
func expandTokenEnvRefs(rawToken, tokenFilePath string) string {
	tok := strings.TrimSpace(rawToken)
	if tok == "" || !strings.Contains(tok, "${") {
		return tok
	}

	var dotEnv map[string]string
	dotEnvLoaded := false
	lookupVar := func(name string) (string, bool) {
		name = strings.TrimSpace(name)
		if name == "" {
			return "", false
		}
		if val, ok := os.LookupEnv(name); ok && strings.TrimSpace(val) != "" {
			return strings.TrimSpace(val), true
		}
		if !dotEnvLoaded {
			dotEnvLoaded = true
			dotEnv = loadSiblingDotEnv(tokenFilePath)
		}
		if val, ok := dotEnv[name]; ok && strings.TrimSpace(val) != "" {
			return strings.TrimSpace(val), true
		}
		return "", false
	}

	var b strings.Builder
	b.Grow(len(tok))
	i := 0
	for i < len(tok) {
		start := strings.Index(tok[i:], "${")
		if start < 0 {
			b.WriteString(tok[i:])
			break
		}
		start += i
		end := strings.IndexByte(tok[start+2:], '}')
		if end < 0 {
			// Unterminated ${... -> treat as unresolved placeholder.
			return ""
		}
		end += start + 2
		b.WriteString(tok[i:start])
		varName := tok[start+2 : end]
		val, ok := lookupVar(varName)
		if !ok {
			return ""
		}
		b.WriteString(val)
		i = end + 1
	}
	return strings.TrimSpace(b.String())
}

func loadSiblingDotEnv(tokenFilePath string) map[string]string {
	dir := filepath.Dir(tokenFilePath)
	candidates := []string{
		filepath.Join(dir, ".env"),
	}
	parent := filepath.Dir(dir)
	if parent != "" && parent != dir {
		candidates = append(candidates, filepath.Join(parent, ".env"))
	}

	out := make(map[string]string)
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		parseDotEnvInto(raw, out)
	}
	return out
}

func parseDotEnvInto(raw []byte, dst map[string]string) {
	lines := strings.Split(string(raw), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		if key == "" {
			continue
		}
		if _, exists := dst[key]; exists {
			continue
		}
		val := strings.TrimSpace(line[eq+1:])
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		if val != "" {
			dst[key] = val
		}
	}
}

type clusterStatusResponse struct {
	SelfHostID string               `json:"selfHostId"`
	MeshID     string               `json:"meshId"`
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

// InvalidateMeshPeersCache clears the short-TTL cached mesh peers snapshot.
func (c *PebbleDaemonClient) InvalidateMeshPeersCache() {
	if c == nil {
		return
	}
	c.peersCache.Store(nil)
}

// CachedMeshPeerCount returns the number of cached Pebble Mesh peers without blocking.
func (c *PebbleDaemonClient) CachedMeshPeerCount() int {
	if c == nil {
		return 0
	}
	snap := c.peersCache.Load()
	if snap == nil {
		return 0
	}
	return len(snap.peers)
}

// SetOnMeshIDChange registers a callback invoked asynchronously whenever
// refreshMeshPeers observes the linked Pebble daemon's cluster meshId change
// to a different non-empty value (e.g., after legacy cluster mesh_id convergence).
func (c *PebbleDaemonClient) SetOnMeshIDChange(fn func(string)) {
	if c == nil {
		return
	}
	if fn == nil {
		c.onMeshIDChange.Store(nil)
		return
	}
	c.onMeshIDChange.Store(&fn)
}

// CachedMeshID returns the linked Pebble daemon's cluster meshId (preferring
// the live cluster/status meshId, then last known cluster meshId, and finally
// a deterministic peer-derived fallback for older daemons), or "" if unknown.
func (c *PebbleDaemonClient) CachedMeshID() string {
	if c == nil {
		return ""
	}
	snap := c.peersCache.Load()
	if snap != nil {
		if mid := strings.TrimSpace(snap.meshID); mid != "" {
			return mid
		}
	}
	if p := c.lastMeshID.Load(); p != nil {
		if mid := strings.TrimSpace(*p); mid != "" {
			return mid
		}
	}
	if snap != nil {
		for _, p := range snap.peers {
			if pid := strings.TrimSpace(p.PeerID); pid != "" {
				if mid := mesh.MeshIDFromSeed(pid); mid != "" {
					return mid
				}
			}
		}
	}
	return ""
}

// CachedMeshPeers returns a shallow copy of the cached Pebble Mesh peers without blocking.
func (c *PebbleDaemonClient) CachedMeshPeers() []PebbleMeshPeer {
	if c == nil {
		return nil
	}
	snap := c.peersCache.Load()
	if snap == nil || len(snap.peers) == 0 {
		return nil
	}
	return append([]PebbleMeshPeer(nil), snap.peers...)
}

// WarmMeshPeersCache asynchronously populates the mesh peers cache so the first
// client request to /api/mesh/peers returns in <1ms without waiting on daemon I/O.
func (c *PebbleDaemonClient) WarmMeshPeersCache(ctx context.Context) {
	if c == nil || c.baseURL == "" {
		return
	}
	go func() {
		_, _ = c.refreshMeshPeers(ctx)
	}()
}

// FetchMeshPeers retrieves live Pebble Mesh host peers from GET /api/cluster/status
// and enriches remote peer LAN IPs from GET /api/bootstrap meshEntryLinks when available.
// Uses lock-free stale-while-revalidate caching (2s fresh, 30s stale) with singleflight coalescing
// so request paths stay sub-millisecond without blocking on daemon HTTP round-trips.
func (c *PebbleDaemonClient) FetchMeshPeers(ctx context.Context) ([]PebbleMeshPeer, error) {
	if c == nil || c.baseURL == "" {
		return nil, ErrPebbleDaemonUnreachable
	}

	now := time.Now().UnixNano()
	if snap := c.peersCache.Load(); snap != nil {
		if now < snap.expiresAt {
			return append([]PebbleMeshPeer(nil), snap.peers...), nil
		}
		if now < snap.staleUntil {
			out := append([]PebbleMeshPeer(nil), snap.peers...)
			if snap.refreshing.CompareAndSwap(false, true) {
				go func(e *cachedPeersEntry) {
					defer e.refreshing.Store(false)
					_, _ = c.refreshMeshPeers(context.Background())
				}(snap)
			}
			return out, nil
		}
	}

	return c.refreshMeshPeersInternal(ctx, true)
}

func (c *PebbleDaemonClient) refreshMeshPeers(ctx context.Context) ([]PebbleMeshPeer, error) {
	return c.refreshMeshPeersInternal(ctx, false)
}

func (c *PebbleDaemonClient) refreshMeshPeersInternal(ctx context.Context, recheckCache bool) ([]PebbleMeshPeer, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	peers, err := c.peersFlight.Do("peers", func() ([]PebbleMeshPeer, error) {
		if recheckCache {
			if snap := c.peersCache.Load(); snap != nil && time.Now().UnixNano() < snap.expiresAt {
				return snap.peers, nil
			}
		}
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultPebbleHTTPTimeout)
		defer cancel()

		var (
			status    clusterStatusResponse
			statusErr error
			bs        bootstrapResponse
			bsErr     error
			wg        sync.WaitGroup
		)
		wg.Add(2)
		go func() {
			defer wg.Done()
			statusErr = c.getJSON(fetchCtx, "/api/cluster/status", &status)
		}()
		go func() {
			defer wg.Done()
			bsErr = c.getJSON(fetchCtx, "/api/bootstrap", &bs)
		}()
		wg.Wait()

		if statusErr != nil {
			return nil, statusErr
		}

		// Best-effort enrichment of peerId -> LAN IP from /api/bootstrap.
		peerIPs := make(map[string]string)
		if bsErr == nil {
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

		out := c.normalizeMeshPeers(&status, peerIPs)
		nowTime := time.Now()
		meshID := strings.TrimSpace(status.MeshID)
		var prevMeshID string
		if meshID != "" {
			if prev := c.lastMeshID.Swap(&meshID); prev != nil {
				prevMeshID = strings.TrimSpace(*prev)
			}
		}
		c.peersCache.Store(&cachedPeersEntry{
			peers:      out,
			meshID:     meshID,
			expiresAt:  nowTime.Add(meshPeersCacheTTL).UnixNano(),
			staleUntil: nowTime.Add(meshPeersCacheStaleTTL).UnixNano(),
		})
		if meshID != "" && meshID != prevMeshID {
			if cb := c.onMeshIDChange.Load(); cb != nil && *cb != nil {
				fn := *cb
				go fn(meshID)
			}
		}
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	return append([]PebbleMeshPeer(nil), peers...), nil
}

func (c *PebbleDaemonClient) normalizeMeshPeers(status *clusterStatusResponse, peerIPs map[string]string) []PebbleMeshPeer {
	records := status.Peers
	if len(records) == 0 && len(status.Hosts) > 0 {
		records = make([]clusterPeerRecord, 0, len(status.Hosts))
		for i := range status.Hosts {
			h := &status.Hosts[i]
			id := trimASCIIWhitespaceBridge(h.HostID)
			if id == "" {
				id = trimASCIIWhitespaceBridge(h.ID)
			}
			dt := trimASCIIWhitespaceBridge(h.DesktopTarget)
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
				IsSelf:           h.IsSelf,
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
		selfMeshPeerID = trimASCIIWhitespaceBridge(status.Mesh.PeerID)
	}

	out := make([]PebbleMeshPeer, 0, len(records))
	for i := range records {
		rec := &records[i]
		if rec.IsClientDevice {
			continue
		}
		sourceKind := trimASCIIWhitespaceBridge(rec.SourceKind)
		if sourceKind != "" && !strings.EqualFold(sourceKind, "host") {
			continue
		}

		id := trimASCIIWhitespaceBridge(rec.ID)
		if id == "" {
			id = trimASCIIWhitespaceBridge(rec.HostID)
		}
		if id == "" {
			continue
		}

		isSelf := rec.IsSelf || (status.SelfHostID != "" && id == status.SelfHostID)

		peerID := trimASCIIWhitespaceBridge(rec.PeerID)
		if peerID == "" {
			peerID = trimASCIIWhitespaceBridge(rec.MeshPeerID)
		}
		if peerID == "" && isSelf && selfMeshPeerID != "" {
			peerID = selfMeshPeerID
		}
		if peerID == "" {
			peerID = id
		}

		name := trimASCIIWhitespaceBridge(rec.Name)
		if name == "" {
			name = id
		}

		desktopTarget := trimASCIIWhitespaceBridge(rec.DesktopTarget)
		if desktopTarget == "" {
			if isSelf {
				desktopTarget = "local"
			} else {
				desktopTarget = "host:" + id
			}
		}

		hostURL := trimASCIIWhitespaceBridge(rec.HostURL)
		if isSelf {
			if hostURL == "" {
				hostURL = c.baseURL
			}
		} else if hostURL == "" {
			lanIP := trimASCIIWhitespaceBridge(rec.LANIP)
			if lanIP == "" {
				if ip, ok := peerIPs[peerID]; ok {
					lanIP = ip
				} else if ip, ok := peerIPs[id]; ok {
					lanIP = ip
				}
			}
			if lanIP != "" {
				if strings.IndexByte(lanIP, ':') >= 0 {
					hostURL = "http://" + net.JoinHostPort(lanIP, c.remoteDesktopPort)
				} else {
					hostURL = "http://" + lanIP + ":" + c.remoteDesktopPort
				}
			}
		}

		out = append(out, PebbleMeshPeer{
			ID:               id,
			PeerID:           peerID,
			DeviceName:       name,
			OS:               trimASCIIWhitespaceBridge(rec.OS),
			Arch:             trimASCIIWhitespaceBridge(rec.Arch),
			Online:           rec.Online,
			IsSelf:           isSelf,
			HostURL:          hostURL,
			DesktopTarget:    desktopTarget,
			AllowPeerView:    rec.AllowPeerView,
			AllowPeerControl: rec.AllowPeerControl,
			LastSeenAt:       trimASCIIWhitespaceBridge(rec.LastSyncAt),
			Source:           "pebble-mesh",
		})
	}

	return out
}

// InvalidateVaultCache clears the short-TTL cached vault read responses.
func (c *PebbleDaemonClient) InvalidateVaultCache() {
	if c == nil {
		return
	}
	c.vaultStatusCache.Store(nil)
	c.lastVault.Store(nil)
	c.vaultMu.Lock()
	c.vaultCache = nil
	c.vaultMu.Unlock()
}

func putBoundedTTLCache[K comparable, V any](m *map[K]V, initCap, maxItems int, key K, val V, expiresAt func(V) int64) {
	if *m == nil {
		*m = make(map[K]V, initCap)
	} else if len(*m) >= maxItems {
		nowNano := time.Now().UnixNano()
		for k, v := range *m {
			if nowNano >= expiresAt(v) {
				delete(*m, k)
			}
		}
		if len(*m) >= maxItems {
			clear(*m)
		}
	}
	(*m)[key] = val
}

func isCacheableVaultRead(r *http.Request) bool {
	if r == nil || r.Method != http.MethodGet {
		return false
	}
	return r.URL.Path == "/api/vault/items" || r.URL.Path == "/api/vault/status"
}

func writeCachedVaultResponse(w http.ResponseWriter, entry cachedVaultResponse) {
	h := w.Header()
	if len(entry.contentTypeSlice) > 0 {
		h["Content-Type"] = entry.contentTypeSlice
	} else if entry.contentType != "" {
		h["Content-Type"] = []string{entry.contentType}
	} else {
		h["Content-Type"] = defaultVaultContentTypeHeader
	}
	if len(entry.contentDispSlice) > 0 {
		h["Content-Disposition"] = entry.contentDispSlice
	} else if entry.contentDisposition != "" {
		h["Content-Disposition"] = []string{entry.contentDisposition}
	}
	if len(entry.cacheControlSlice) > 0 {
		h["Cache-Control"] = entry.cacheControlSlice
	} else if entry.cacheControl != "" {
		h["Cache-Control"] = []string{entry.cacheControl}
	}
	if len(entry.contentLengthSlice) > 0 {
		h["Content-Length"] = entry.contentLengthSlice
	} else {
		h["Content-Length"] = []string{strconv.Itoa(len(entry.body))}
	}
	w.WriteHeader(entry.statusCode)
	_, _ = w.Write(entry.body)
}

// ProxyVaultRequest forwards an /api/vault/* HTTP request to the linked local
// Pebble host-daemon with Authorization: Bearer <token>, preserving query
// parameters, JSON body, HTTP method (translating PUT /api/vault/items/{id} to
// PATCH), and upstream status code.
//
// Read-only list/status GET requests are cached briefly (2s TTL) with singleflight
// coalescing, and any mutating Vault request immediately invalidates the cache.
//
// If the Pebble host-daemon is unreachable (connection refused, timeout, or
// transport failure), ProxyVaultRequest restores r.Body and returns an error
// wrapping ErrPebbleDaemonUnreachable without writing to w so the caller can
// seamlessly fall back to the local vault.Service store.
func (c *PebbleDaemonClient) ProxyVaultRequest(w http.ResponseWriter, r *http.Request) error {
	if c == nil || c.baseURL == "" {
		return ErrPebbleDaemonUnreachable
	}

	// Fast path: cached GET /api/vault/items or GET /api/vault/status.
	if isCacheableVaultRead(r) {
		cacheKey := r.URL.Path
		if r.URL.RawQuery != "" {
			cacheKey += "?" + r.URL.RawQuery
		}
		now := time.Now().UnixNano()
		if last := c.lastVault.Load(); last != nil && last.key == cacheKey && now < last.entry.expiresAt {
			writeCachedVaultResponse(w, last.entry)
			return nil
		}
		c.vaultMu.RLock()
		if entry, ok := c.vaultCache[cacheKey]; ok && now < entry.expiresAt {
			c.vaultMu.RUnlock()
			c.lastVault.Store(&lastVaultEntry{key: cacheKey, entry: entry})
			writeCachedVaultResponse(w, entry)
			return nil
		}
		c.vaultMu.RUnlock()

		accept := trimASCIIWhitespaceBridge(headerFirstValueBridge(r.Header, "Accept"))
		entry, err := c.vaultFlight.Do(cacheKey, func() (cachedVaultResponse, error) {
			checkNow := time.Now().UnixNano()
			if last := c.lastVault.Load(); last != nil && last.key == cacheKey && checkNow < last.entry.expiresAt {
				return last.entry, nil
			}
			c.vaultMu.RLock()
			if cached, ok := c.vaultCache[cacheKey]; ok && checkNow < cached.expiresAt {
				c.vaultMu.RUnlock()
				return cached, nil
			}
			c.vaultMu.RUnlock()
			fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), defaultPebbleHTTPTimeout)
			defer cancel()

			resp, err := c.doHTTPWithAuthRetry(func(auth *daemonAuthState) (*http.Request, error) {
				upReq, reqErr := c.newDaemonRequest(fetchCtx, http.MethodGet, r.URL.Path, r.URL.RawQuery, nil)
				if reqErr != nil {
					return nil, reqErr
				}
				if accept == "application/json" {
					upReq.Header["Accept"] = jsonAcceptHeader
				} else if accept != "" {
					upReq.Header["Accept"] = []string{accept}
				}
				if len(auth.authHeaderSlice) > 0 {
					upReq.Header["Authorization"] = auth.authHeaderSlice
				}
				return upReq, nil
			})
			if err != nil {
				return cachedVaultResponse{}, err
			}
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusUnauthorized {
				drainHTTPBody(resp.Body)
				return cachedVaultResponse{}, ErrPebbleDaemonUnauthorized
			}

			bodyBuf := acquireJSONReadBuf()
			_, readErr := readFromBounded(bodyBuf, resp.Body, maxVaultProxyBodyBytes)
			if readErr != nil {
				releaseJSONReadBuf(bodyBuf)
				return cachedVaultResponse{}, fmt.Errorf("bridge: read vault response: %w", readErr)
			}
			body := make([]byte, bodyBuf.Len())
			copy(body, bodyBuf.Bytes())
			releaseJSONReadBuf(bodyBuf)
			ct := headerFirstValueBridge(resp.Header, "Content-Type")
			cd := headerFirstValueBridge(resp.Header, "Content-Disposition")
			cc := headerFirstValueBridge(resp.Header, "Cache-Control")
			var ctSlice, cdSlice, ccSlice []string
			switch ct {
			case "", "application/json; charset=utf-8":
				ctSlice = defaultVaultContentTypeHeader
			case "application/json":
				ctSlice = jsonContentTypeHeader
			default:
				ctSlice = []string{ct}
			}
			if cd != "" {
				cdSlice = []string{cd}
			}
			if cc != "" {
				ccSlice = []string{cc}
			}
			res := cachedVaultResponse{
				statusCode:         resp.StatusCode,
				contentType:        ct,
				contentDisposition: cd,
				cacheControl:       cc,
				contentTypeSlice:   ctSlice,
				contentDispSlice:   cdSlice,
				cacheControlSlice:  ccSlice,
				contentLengthSlice: []string{strconv.Itoa(len(body))},
				body:               body,
				expiresAt:          time.Now().Add(vaultReadCacheTTL).UnixNano(),
			}
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				c.vaultMu.Lock()
				putBoundedTTLCache(&c.vaultCache, 8, maxVaultCacheItems, cacheKey, res, func(v cachedVaultResponse) int64 { return v.expiresAt })
				c.vaultMu.Unlock()
				c.lastVault.Store(&lastVaultEntry{key: cacheKey, entry: res})
			}
			return res, nil
		})
		if err != nil {
			return err
		}
		writeCachedVaultResponse(w, entry)
		return nil
	}

	// Any non-GET Vault request (POST/PUT/PATCH/DELETE) invalidates cached reads.
	if r.Method != http.MethodGet {
		c.InvalidateVaultCache()
	}

	method := r.Method
	if method == http.MethodPut && isSingleVaultItemPath(r.URL.Path) {
		method = http.MethodPatch
	}

	resp, err := c.doProxyRequest(r, method, false, "vault")
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if r.Method != http.MethodGet {
		c.InvalidateVaultCache()
	}

	c.writeProxyResponse(w, resp, true)
	return nil
}

// ProxyDesktopRequest reverse-proxies a desktop HTTP or WebSocket upgrade
// request (e.g. V2 video/control/audio streams or POST /api/desktop/input)
// to upstreamPath on the linked local Pebble host-daemon.
//
// It reuses a pre-built httputil.ReverseProxy backed by a tuned keep-alive
// transport and pooled 32KB copy buffers, preserves query parameters, sets
// Authorization: Bearer <token> when configured, rewrites Host and Origin to
// the local Pebble daemon URL so bot-hub's same-origin WebSocket check succeeds
// for LAN/mobile clients, and uses FlushInterval: -1 for zero-latency streaming.
func (c *PebbleDaemonClient) ProxyDesktopRequest(w http.ResponseWriter, r *http.Request, upstreamPath string) error {
	if c == nil || c.baseURL == "" {
		if w != nil {
			http.Error(w, fmt.Sprintf("pebble daemon proxy error: %v", ErrPebbleDaemonUnreachable), http.StatusBadGateway)
		}
		return ErrPebbleDaemonUnreachable
	}
	if c.desktopProxy == nil {
		err := fmt.Errorf("%w: invalid pebble daemon base URL %q", ErrPebbleDaemonUnreachable, c.baseURL)
		if w != nil {
			http.Error(w, fmt.Sprintf("pebble daemon proxy error: %v", err), http.StatusBadGateway)
		}
		return err
	}

	path := strings.TrimSpace(upstreamPath)
	if path == "" {
		path = r.URL.Path
	} else if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	if isWebSocketUpgrade(r) {
		return c.proxyDesktopWebSocket(w, r, path)
	}

	call := desktopProxyCallPool.Get().(*desktopProxyCall)
	call.upstreamPath = path
	call.hasCORS = len(w.Header()["Access-Control-Allow-Origin"]) > 0
	call.err = nil

	req := r.WithContext(context.WithValue(r.Context(), desktopProxyCtxKey{}, call))
	c.desktopProxy.ServeHTTP(w, req)

	callErr := call.err
	call.upstreamPath = ""
	call.hasCORS = false
	call.err = nil
	desktopProxyCallPool.Put(call)

	if callErr != nil {
		if errors.Is(callErr, context.Canceled) || errors.Is(callErr, ErrPebbleDaemonUnauthorized) {
			return callErr
		}
		return fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, callErr)
	}
	return nil
}

var desktopInputOKLiteral = []byte(`{"ok":true}`)

// ProxyDesktopInput forwards POST /api/desktop/input directly to the linked Pebble
// host-daemon without httputil.ReverseProxy overhead. It reuses c.parsedBaseURL,
// populates req.GetBody for automatic 401 token-refresh retries, and avoids extra
// heap allocations on standard 200 OK {"ok":true} responses.
// Returns (statusCode, responseBody, contentType, err). When statusCode == 200 and
// responseBody == nil, the upstream returned the standard {"ok":true} payload.
func (c *PebbleDaemonClient) ProxyDesktopInput(ctx context.Context, rawQuery string, bodyBytes []byte) (int, []byte, string, error) {
	if c == nil || c.baseURL == "" {
		return 0, nil, "", ErrPebbleDaemonUnreachable
	}
	resp, err := c.doHTTPWithAuthRetry(func(auth *daemonAuthState) (*http.Request, error) {
		var req *http.Request
		var reqErr error
		if rawQuery == "" && c.desktopInputURL != nil {
			req = newDaemonRequestForURL(ctx, http.MethodPost, c.desktopInputURL, bodyBytes, 5)
		} else {
			req, reqErr = c.newDaemonRequest(ctx, http.MethodPost, "/api/desktop/input", rawQuery, bodyBytes)
			if reqErr != nil {
				return nil, reqErr
			}
		}
		req.Header["Content-Type"] = jsonContentTypeHeader
		req.Header["Accept"] = jsonAcceptHeader
		if len(c.hopHeaderSlice) > 0 {
			req.Header[DesktopProxyHopHeader] = c.hopHeaderSlice
		} else {
			req.Header.Set(DesktopProxyHopHeader, "1")
		}
		if len(c.originHeaderSlice) > 0 {
			req.Header["Origin"] = c.originHeaderSlice
		} else {
			req.Header.Set("Origin", c.baseURL)
		}
		if len(auth.authHeaderSlice) > 0 {
			req.Header["Authorization"] = auth.authHeaderSlice
		}
		return req, nil
	})
	if err != nil {
		return 0, nil, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		drainHTTPBody(resp.Body)
		return http.StatusUnauthorized, nil, "", ErrPebbleDaemonUnauthorized
	}

	if resp.StatusCode == http.StatusOK {
		var stack [256]byte
		n := 0
		var readErr error
		for n < len(stack) {
			nr, err := resp.Body.Read(stack[n:])
			n += nr
			if err != nil {
				readErr = err
				break
			}
		}
		if readErr == io.EOF {
			trimmed := trimASCIIBytesBridge(stack[:n])
			if len(trimmed) == 0 || bytes.Equal(trimmed, desktopInputOKLiteral) {
				return http.StatusOK, nil, "", nil
			}
			out := make([]byte, n)
			copy(out, stack[:n])
			return resp.StatusCode, out, headerFirstValueBridge(resp.Header, "Content-Type"), nil
		}
		if readErr != nil {
			return 0, nil, "", fmt.Errorf("bridge: read desktop input response: %w", readErr)
		}
		// Body >= 256 bytes (filled stack without EOF): when Content-Length is known
		// and within bounds, read directly into the caller-owned slice to avoid an
		// intermediate pooled buffer copy.
		if resp.ContentLength > int64(n) && resp.ContentLength <= 64*1024 {
			out := make([]byte, int(resp.ContentLength))
			copy(out, stack[:n])
			if _, err := io.ReadFull(resp.Body, out[n:]); err != nil {
				return 0, nil, "", fmt.Errorf("bridge: read desktop input response: %w", err)
			}
			return resp.StatusCode, out, headerFirstValueBridge(resp.Header, "Content-Type"), nil
		}
		buf := acquireJSONReadBuf()
		defer releaseJSONReadBuf(buf)
		_, _ = buf.Write(stack[:n])
		if _, err := readFromBounded(buf, resp.Body, 64*1024); err != nil {
			return 0, nil, "", fmt.Errorf("bridge: read desktop input response: %w", err)
		}
		out := make([]byte, buf.Len())
		copy(out, buf.Bytes())
		return resp.StatusCode, out, headerFirstValueBridge(resp.Header, "Content-Type"), nil
	}

	if resp.ContentLength > 0 && resp.ContentLength <= 64*1024 {
		out := make([]byte, int(resp.ContentLength))
		if _, err := io.ReadFull(resp.Body, out); err != nil {
			return 0, nil, "", fmt.Errorf("bridge: read desktop input response: %w", err)
		}
		return resp.StatusCode, out, headerFirstValueBridge(resp.Header, "Content-Type"), nil
	}
	buf := acquireJSONReadBuf()
	defer releaseJSONReadBuf(buf)
	if _, err := readFromBounded(buf, resp.Body, 64*1024); err != nil {
		return 0, nil, "", fmt.Errorf("bridge: read desktop input response: %w", err)
	}
	out := make([]byte, buf.Len())
	copy(out, buf.Bytes())
	return resp.StatusCode, out, headerFirstValueBridge(resp.Header, "Content-Type"), nil
}

type revealVaultItemTOTPResponse struct {
	Secret struct {
		TOTPSecret string `json:"totpSecret"`
	} `json:"secret"`
}

// RevealVaultItemTOTP calls POST /api/vault/items/{id}/reveal on the linked Pebble
// daemon and decodes only secret.totpSecret into a minimal typed struct, avoiding
// full map[string]any tree allocations on TOTP refreshes.
func (c *PebbleDaemonClient) RevealVaultItemTOTP(ctx context.Context, id string) (string, int, error) {
	if c == nil || c.baseURL == "" {
		return "", 0, ErrPebbleDaemonUnreachable
	}
	path := "/api/vault/items/" + url.PathEscape(id) + "/reveal"
	resp, err := c.doHTTPWithAuthRetry(func(auth *daemonAuthState) (*http.Request, error) {
		req, reqErr := c.newDaemonRequest(ctx, http.MethodPost, path, "", nil)
		if reqErr != nil {
			return nil, reqErr
		}
		if len(auth.authHeaderSlice) > 0 {
			req.Header["Authorization"] = auth.authHeaderSlice
		}
		return req, nil
	})
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		drainHTTPBody(resp.Body)
		return "", resp.StatusCode, ErrPebbleDaemonUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		drainHTTPBody(resp.Body)
		return "", resp.StatusCode, nil
	}

	buf := acquireJSONReadBuf()
	defer releaseJSONReadBuf(buf)
	if _, readErr := readFromBounded(buf, resp.Body, maxVaultProxyBodyBytes); readErr != nil {
		return "", resp.StatusCode, readErr
	}
	if secret, ok := extractTOTPSecretFast(buf.Bytes()); ok {
		return secret, resp.StatusCode, nil
	}
	var out revealVaultItemTOTPResponse
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		return "", resp.StatusCode, err
	}
	return out.Secret.TOTPSecret, resp.StatusCode, nil
}

// extractTOTPSecretFast extracts the unescaped string value of `"totpSecret"`
// from a RevealVaultItem response without reflection json.Unmarshal.
// Returns ("", false) if the key is absent or the value contains backslash escapes.
func extractTOTPSecretFast(body []byte) (string, bool) {
	val, ok := extractJSONStringFieldFast(body, `"totpSecret"`)
	return val, ok
}

func extractJSONBytesFieldFast(body []byte, keyLiteral string) ([]byte, bool) {
	idx := bytes.Index(body, unsafe.Slice(unsafe.StringData(keyLiteral), len(keyLiteral)))
	if idx < 0 {
		return nil, false
	}
	p := idx + len(keyLiteral)
	for p < len(body) && (body[p] == ' ' || body[p] == '\t' || body[p] == '\r' || body[p] == '\n') {
		p++
	}
	if p >= len(body) || body[p] != ':' {
		return nil, false
	}
	p++
	for p < len(body) && (body[p] == ' ' || body[p] == '\t' || body[p] == '\r' || body[p] == '\n') {
		p++
	}
	if p >= len(body) || body[p] != '"' {
		return nil, false
	}
	p++
	start := p
	for p < len(body) {
		c := body[p]
		if c == '"' {
			return body[start:p], true
		}
		if c == '\\' || c < 0x20 {
			return nil, false
		}
		p++
	}
	return nil, false
}

func extractJSONStringFieldFast(body []byte, keyLiteral string) (string, bool) {
	raw, ok := extractJSONBytesFieldFast(body, keyLiteral)
	if !ok {
		return "", false
	}
	return string(raw), true
}

func trimASCIIBytesBridge(b []byte) []byte {
	start := 0
	for start < len(b) && (b[start] == ' ' || b[start] == '\t' || b[start] == '\r' || b[start] == '\n') {
		start++
	}
	end := len(b)
	for end > start && (b[end-1] == ' ' || b[end-1] == '\t' || b[end-1] == '\r' || b[end-1] == '\n') {
		end--
	}
	return b[start:end]
}

// decodeDesktopFrameJSONFast extracts and base64-decodes the "jpegBase64" field
// directly from raw JSON response bytes without reflection json.Unmarshal or
// allocating an intermediate string copy of the base64 payload.
func decodeDesktopFrameJSONFast(body []byte) ([]byte, error) {
	var src []byte
	if rawB64Bytes, ok := extractJSONBytesFieldFast(body, `"jpegBase64"`); ok {
		src = trimASCIIBytesBridge(rawB64Bytes)
		// Check 5-byte "data:" prefix before scanning the whole base64 payload for ','.
		if len(src) >= 6 &&
			(src[0]|0x20) == 'd' && (src[1]|0x20) == 'a' && (src[2]|0x20) == 't' && (src[3]|0x20) == 'a' && src[4] == ':' {
			if idx := bytes.IndexByte(src[5:], ','); idx >= 0 {
				src = trimASCIIBytesBridge(src[5+idx+1:])
			}
		}
	} else {
		var payload struct {
			JPEGBase64 string `json:"jpegBase64"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, fmt.Errorf("bridge: decode desktop frame json: %w", err)
		}
		rawB64 := trimASCIIWhitespaceBridge(payload.JPEGBase64)
		if len(rawB64) >= 6 && strings.EqualFold(rawB64[:5], "data:") {
			if idx := strings.IndexByte(rawB64[5:], ','); idx >= 0 {
				rawB64 = trimASCIIWhitespaceBridge(rawB64[5+idx+1:])
			}
		}
		src = unsafe.Slice(unsafe.StringData(rawB64), len(rawB64))
	}
	if len(src) == 0 {
		return nil, errors.New("bridge: pebble daemon returned empty jpegBase64")
	}

	var (
		dst []byte
		n   int
		err error
	)
	if len(src)%4 == 0 {
		// Exact decoded length avoids over-allocating padding bytes (which can
		// bump a 64 KiB JPEG from the 64 KiB allocator class into 72 KiB).
		decodedLen := (len(src) / 4) * 3
		if src[len(src)-1] == '=' {
			decodedLen--
			if len(src) >= 2 && src[len(src)-2] == '=' {
				decodedLen--
			}
		}
		dst = make([]byte, decodedLen)
		n, err = base64.StdEncoding.Decode(dst, src)
		if err != nil {
			rawLen := base64.RawStdEncoding.DecodedLen(len(src))
			if rawLen > len(dst) {
				dst = make([]byte, rawLen)
			}
			n, err = base64.RawStdEncoding.Decode(dst, src)
		}
	} else {
		// Non-multiple of 4: decode as RawStdEncoding first with the right
		// buffer size (StdEncoding.DecodedLen under-allocates unpadded inputs).
		dst = make([]byte, base64.RawStdEncoding.DecodedLen(len(src)))
		n, err = base64.RawStdEncoding.Decode(dst, src)
		if err != nil {
			// Rare fallback for line-wrapped padded base64 containing CR/LF.
			stdLen := base64.StdEncoding.DecodedLen(len(src))
			if stdLen > len(dst) {
				dst = make([]byte, stdLen)
			}
			n, err = base64.StdEncoding.Decode(dst, src)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("bridge: decode desktop frame base64: %w", err)
	}
	imgBytes := dst[:n]
	if len(imgBytes) == 0 {
		return nil, errors.New("bridge: pebble daemon returned empty decoded jpeg")
	}
	return imgBytes, nil
}

type revealVaultItemSecret struct {
	Password     *string           `json:"password,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	PrivateKey   *string           `json:"privateKey,omitempty"`
	Passphrase   *string           `json:"passphrase,omitempty"`
	TOTPSecret   *string           `json:"totpSecret,omitempty"`
	CustomFields map[string]string `json:"customFields,omitempty"`
	Note         *string           `json:"note,omitempty"`
}

type revealVaultItemMeta struct {
	ID       *string  `json:"id,omitempty"`
	Kind     *string  `json:"kind,omitempty"`
	Subtype  *string  `json:"subtype,omitempty"`
	Title    *string  `json:"title,omitempty"`
	Username *string  `json:"username,omitempty"`
	URL      *string  `json:"url,omitempty"`
	Hosts    []string `json:"hosts,omitempty"`
	Tags     []string `json:"tags,omitempty"`
}

type revealVaultItemResponse struct {
	ID               *string                `json:"id,omitempty"`
	OK               *bool                  `json:"ok,omitempty"`
	Item             *revealVaultItemMeta   `json:"item,omitempty"`
	Secret           *revealVaultItemSecret `json:"secret,omitempty"`
	TOTPCode         *string                `json:"totpCode,omitempty"`
	TOTPRemainingSec *float64               `json:"totpRemainingSec,omitempty"`
	Error            *string                `json:"error,omitempty"`
	Code             *string                `json:"code,omitempty"`
	Message          *string                `json:"message,omitempty"`
}

func stringSliceToAny(in []string) []any {
	out := make([]any, len(in))
	for i, s := range in {
		out[i] = s
	}
	return out
}

func stringMapToAny(in map[string]string) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

var revealVaultItemReaderPool = sync.Pool{
	New: func() any {
		return &bytes.Reader{}
	},
}

func decodeRevealVaultItemTyped(raw []byte) (map[string]any, bool) {
	var typed revealVaultItemResponse
	r := revealVaultItemReaderPool.Get().(*bytes.Reader)
	r.Reset(raw)
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	err := dec.Decode(&typed)
	r.Reset(nil)
	revealVaultItemReaderPool.Put(r)
	if err != nil {
		return nil, false
	}
	out := make(map[string]any, 6)
	if typed.ID != nil {
		out["id"] = *typed.ID
	}
	if typed.OK != nil {
		out["ok"] = *typed.OK
	}
	if typed.Item != nil {
		m := make(map[string]any, 8)
		if typed.Item.ID != nil {
			m["id"] = *typed.Item.ID
		}
		if typed.Item.Kind != nil {
			m["kind"] = *typed.Item.Kind
		}
		if typed.Item.Subtype != nil {
			m["subtype"] = *typed.Item.Subtype
		}
		if typed.Item.Title != nil {
			m["title"] = *typed.Item.Title
		}
		if typed.Item.Username != nil {
			m["username"] = *typed.Item.Username
		}
		if typed.Item.URL != nil {
			m["url"] = *typed.Item.URL
		}
		if typed.Item.Hosts != nil {
			m["hosts"] = stringSliceToAny(typed.Item.Hosts)
		}
		if typed.Item.Tags != nil {
			m["tags"] = stringSliceToAny(typed.Item.Tags)
		}
		out["item"] = m
	}
	if typed.Secret != nil {
		s := make(map[string]any, 7)
		if typed.Secret.Password != nil {
			s["password"] = *typed.Secret.Password
		}
		if typed.Secret.Env != nil {
			s["env"] = stringMapToAny(typed.Secret.Env)
		}
		if typed.Secret.PrivateKey != nil {
			s["privateKey"] = *typed.Secret.PrivateKey
		}
		if typed.Secret.Passphrase != nil {
			s["passphrase"] = *typed.Secret.Passphrase
		}
		if typed.Secret.TOTPSecret != nil {
			s["totpSecret"] = *typed.Secret.TOTPSecret
		}
		if typed.Secret.CustomFields != nil {
			s["customFields"] = stringMapToAny(typed.Secret.CustomFields)
		}
		if typed.Secret.Note != nil {
			s["note"] = *typed.Secret.Note
		}
		out["secret"] = s
	}
	if typed.TOTPCode != nil {
		out["totpCode"] = *typed.TOTPCode
	}
	if typed.TOTPRemainingSec != nil {
		out["totpRemainingSec"] = *typed.TOTPRemainingSec
	}
	if typed.Error != nil {
		out["error"] = *typed.Error
	}
	if typed.Code != nil {
		out["code"] = *typed.Code
	}
	if typed.Message != nil {
		out["message"] = *typed.Message
	}
	return out, true
}

// RevealVaultItem calls POST /api/vault/items/{id}/reveal on the linked Pebble daemon.
func (c *PebbleDaemonClient) RevealVaultItem(ctx context.Context, id string) (map[string]any, int, error) {
	if c == nil || c.baseURL == "" {
		return nil, 0, ErrPebbleDaemonUnreachable
	}
	path := "/api/vault/items/" + url.PathEscape(id) + "/reveal"
	resp, err := c.doHTTPWithAuthRetry(func(auth *daemonAuthState) (*http.Request, error) {
		req, reqErr := c.newDaemonRequest(ctx, http.MethodPost, path, "", nil)
		if reqErr != nil {
			return nil, reqErr
		}
		if len(auth.authHeaderSlice) > 0 {
			req.Header["Authorization"] = auth.authHeaderSlice
		}
		return req, nil
	})
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		drainHTTPBody(resp.Body)
		return nil, resp.StatusCode, ErrPebbleDaemonUnauthorized
	}

	buf := acquireJSONReadBuf()
	defer releaseJSONReadBuf(buf)
	if _, readErr := readFromBounded(buf, resp.Body, maxVaultProxyBodyBytes); readErr != nil {
		return nil, resp.StatusCode, readErr
	}
	raw := buf.Bytes()
	if out, ok := decodeRevealVaultItemTyped(raw); ok {
		return out, resp.StatusCode, nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, resp.StatusCode, err
	}
	return out, resp.StatusCode, nil
}

// readProxyRequestBody reads up to limit bytes from r without allocating an
// io.LimitedReader or a 512B io.ReadAll growth slice for small JSON bodies.
// Payloads <=512B are read into a non-escaping stack array and copied into an
// exact-sized slice; larger payloads reuse jsonReadBufPool.
func readProxyRequestBody(r io.Reader, limit int64) ([]byte, error) {
	if r == nil || limit <= 0 {
		return nil, nil
	}
	var stackBuf [512]byte
	maxStack := len(stackBuf)
	if limit < int64(maxStack) {
		maxStack = int(limit)
	}
	n := 0
	for n < maxStack {
		readN, err := r.Read(stackBuf[n:maxStack])
		n += readN
		if err == io.EOF {
			if n == 0 {
				return nil, nil
			}
			out := make([]byte, n)
			copy(out, stackBuf[:n])
			return out, nil
		}
		if err != nil {
			return nil, err
		}
	}
	rem := limit - int64(n)
	if rem <= 0 {
		out := make([]byte, n)
		copy(out, stackBuf[:n])
		return out, nil
	}
	var probe [1]byte
	probeN, probeErr := r.Read(probe[:])
	if probeN == 0 && probeErr == io.EOF {
		out := make([]byte, n)
		copy(out, stackBuf[:n])
		return out, nil
	}
	if probeErr != nil && probeErr != io.EOF {
		return nil, probeErr
	}
	buf := acquireJSONReadBuf()
	defer releaseJSONReadBuf(buf)
	buf.Write(stackBuf[:n])
	if probeN > 0 {
		buf.Write(probe[:probeN])
		rem -= int64(probeN)
	}
	if probeErr == nil && rem > 0 {
		if _, err := readFromBounded(buf, r, rem); err != nil {
			return nil, err
		}
	}
	out := make([]byte, buf.Len())
	copy(out, buf.Bytes())
	return out, nil
}

func formatFrameFlightKey(target string, maxWidth, quality int) string {
	var stack [96]byte
	b := stack[:0]
	b = append(b, target...)
	b = append(b, '|')
	b = strconv.AppendInt(b, int64(maxWidth), 10)
	b = append(b, '|')
	b = strconv.AppendInt(b, int64(quality), 10)
	return string(b)
}

func isDaemonFrameNoFallbackError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrPebbleDaemonUnauthorized) {
		return true
	}
	if desktop.IsDisplayAsleepOrLockedError(err) {
		return true
	}
	var httpErr *PebbleDaemonHTTPError
	if errors.As(err, &httpErr) {
		return strings.EqualFold(httpErr.Code, "screen_recording_denied") ||
			strings.EqualFold(httpErr.Code, "display_asleep") ||
			strings.EqualFold(httpErr.Code, "screen_locked")
	}
	return false
}

func (c *PebbleDaemonClient) evictDaemonFrame(key daemonFrameKey) {
	c.frameMu.Lock()
	delete(c.frameCache, key)
	c.frameMu.Unlock()
	if last := c.lastFrame.Load(); last != nil && last.key == key {
		c.lastFrame.CompareAndSwap(last, nil)
	}
}

func (c *PebbleDaemonClient) storeDaemonFrame(key daemonFrameKey, imgBytes []byte) cachedDaemonFrame {
	now := time.Now()
	nowNano := now.UnixNano()
	entry := cachedDaemonFrame{
		jpeg:       imgBytes,
		storedAt:   nowNano,
		expiresAt:  now.Add(daemonFrameCacheTTL).UnixNano(),
		staleUntil: now.Add(daemonFrameStaleTTL).UnixNano(),
		refreshing: &atomic.Bool{},
	}
	c.frameMu.Lock()
	putBoundedTTLCache(&c.frameCache, 8, maxDaemonFrameItems, key, entry, func(v cachedDaemonFrame) int64 {
		if v.staleUntil > v.expiresAt {
			return v.staleUntil
		}
		return v.expiresAt
	})
	c.frameMu.Unlock()
	c.lastFrame.Store(&lastDaemonFrameEntry{key: key, entry: entry})
	return entry
}

func (c *PebbleDaemonClient) refreshDaemonFrameAsync(entry cachedDaemonFrame, key daemonFrameKey, flightKey, target string, maxWidth, quality int) {
	if entry.refreshing == nil || !entry.refreshing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer entry.refreshing.Store(false)
		_, _ = c.frameFlight.Do(flightKey, func() ([]byte, error) {
			now := time.Now().UnixNano()
			if last := c.lastFrame.Load(); last != nil && last.key == key && now < last.entry.expiresAt {
				return last.entry.jpeg, nil
			}
			fetchCtx, cancel := context.WithTimeout(context.Background(), daemonFrameBGRefreshLimit)
			defer cancel()
			imgBytes, err := c.fetchDesktopFrameJPEGUncached(fetchCtx, target, maxWidth, quality)
			if err != nil || len(imgBytes) == 0 {
				if isDaemonFrameNoFallbackError(err) {
					c.evictDaemonFrame(key)
				}
				return nil, err
			}
			c.storeDaemonFrame(key, imgBytes)
			return imgBytes, nil
		})
	}()
}

// FetchDesktopFrameJPEG fetches a single desktop preview JPEG frame for target
// (e.g. "local" or "host:predator-a0c1") from the linked Pebble host-daemon.
// It requests raw image/jpeg (raw=1) for zero-base64 fast-path when supported,
// gracefully falls back to JSON {"jpegBase64":"..."} responses, coalesces
// concurrent calls with an 80ms fresh / 1200ms SWR cache, and returns the last
// cached frame on transient upstream timeouts.
func (c *PebbleDaemonClient) FetchDesktopFrameJPEG(ctx context.Context, target string, maxWidth, quality int) ([]byte, error) {
	if c == nil || c.baseURL == "" {
		return nil, ErrPebbleDaemonUnreachable
	}

	target = strings.TrimSpace(target)
	if target == "" {
		target = "local"
	}

	key := daemonFrameKey{
		target:   target,
		maxWidth: maxWidth,
		quality:  quality,
	}
	now := time.Now().UnixNano()
	var cached cachedDaemonFrame
	var hasCached bool
	if last := c.lastFrame.Load(); last != nil && last.key == key {
		cached = last.entry
		hasCached = true
	} else {
		c.frameMu.RLock()
		cached, hasCached = c.frameCache[key]
		c.frameMu.RUnlock()
	}

	if hasCached && len(cached.jpeg) > 0 {
		if now < cached.expiresAt {
			return cached.jpeg, nil
		}
		if now < cached.staleUntil {
			c.refreshDaemonFrameAsync(cached, key, formatFrameFlightKey(target, maxWidth, quality), target, maxWidth, quality)
			return cached.jpeg, nil
		}
	}

	flightKey := formatFrameFlightKey(target, maxWidth, quality)
	imgBytes, err := c.frameFlight.Do(flightKey, func() ([]byte, error) {
		checkNow := time.Now().UnixNano()
		if last := c.lastFrame.Load(); last != nil && last.key == key && checkNow < last.entry.expiresAt {
			return last.entry.jpeg, nil
		}
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultPebbleHTTPTimeout)
		defer cancel()

		img, fetchErr := c.fetchDesktopFrameJPEGUncached(fetchCtx, target, maxWidth, quality)
		if fetchErr != nil {
			return nil, fetchErr
		}
		c.storeDaemonFrame(key, img)
		return img, nil
	})
	if err != nil {
		if isDaemonFrameNoFallbackError(err) {
			c.evictDaemonFrame(key)
			return nil, err
		}
		if hasCached && len(cached.jpeg) > 0 && cached.storedAt > 0 &&
			now-cached.storedAt <= daemonFrameFallbackMaxAge.Nanoseconds() {
			return cached.jpeg, nil
		}
		return nil, err
	}
	return imgBytes, nil
}

func isJPEGContentTypeHeader(h http.Header) bool {
	if len(h) == 0 {
		return false
	}
	raw := headerFirstValueBridge(h, "Content-Type")
	if raw == "" {
		return false
	}
	ct := trimASCIIWhitespaceBridge(raw)
	if semi := strings.IndexByte(ct, ';'); semi >= 0 {
		ct = trimASCIIWhitespaceBridge(ct[:semi])
	}
	return strings.EqualFold(ct, "image/jpeg") || strings.EqualFold(ct, "image/jpg")
}

func (c *PebbleDaemonClient) fetchDesktopFrameJPEGUncached(ctx context.Context, target string, maxWidth, quality int) ([]byte, error) {
	var queryBuf [128]byte
	qb := append(queryBuf[:0], "raw=1&target="...)
	qb = appendQueryEscapedFast(qb, target)
	if maxWidth > 0 {
		qb = append(qb, "&maxWidth="...)
		qb = strconv.AppendInt(qb, int64(maxWidth), 10)
		qb = append(qb, "&maxDim="...)
		qb = strconv.AppendInt(qb, int64(maxWidth), 10)
	}
	if quality > 0 {
		qb = append(qb, "&quality="...)
		qb = strconv.AppendInt(qb, int64(quality), 10)
	}

	rawQuery := string(qb)
	resp, err := c.doHTTPWithAuthRetry(func(auth *daemonAuthState) (*http.Request, error) {
		req, reqErr := c.newDaemonRequest(ctx, http.MethodGet, "/api/desktop/frame", rawQuery, nil)
		if reqErr != nil {
			return nil, reqErr
		}
		req.Header["Accept"] = jpegAcceptHeader
		if len(c.hopHeaderSlice) > 0 {
			req.Header[DesktopProxyHopHeader] = c.hopHeaderSlice
		} else {
			req.Header.Set(DesktopProxyHopHeader, "1")
		}
		if len(c.originHeaderSlice) > 0 {
			req.Header["Origin"] = c.originHeaderSlice
		} else {
			req.Header.Set("Origin", c.baseURL)
		}
		if len(auth.authHeaderSlice) > 0 {
			req.Header["Authorization"] = auth.authHeaderSlice
		}
		return req, nil
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		drainHTTPBody(resp.Body)
		return nil, ErrPebbleDaemonUnauthorized
	}

	isOK := resp.StatusCode >= 200 && resp.StatusCode < 300
	isJPEG := isOK && isJPEGContentTypeHeader(resp.Header)
	if isJPEG {
		// Zero-copy fast path: when Content-Length is known, read directly into the
		// exact output slice instead of buffering in frameReadBufPool and copying twice.
		if resp.ContentLength > 0 && resp.ContentLength <= maxDesktopFrameBodyBytes {
			out := make([]byte, int(resp.ContentLength))
			if _, err := io.ReadFull(resp.Body, out); err != nil {
				return nil, fmt.Errorf("bridge: read desktop frame response: %w", err)
			}
			return out, nil
		}
	}

	buf := frameReadBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		if buf.Cap() <= 2<<20 {
			buf.Reset()
			frameReadBufPool.Put(buf)
		}
	}()

	if _, err := readFromBounded(buf, resp.Body, maxDesktopFrameBodyBytes); err != nil {
		return nil, fmt.Errorf("bridge: read desktop frame response: %w", err)
	}
	body := buf.Bytes()
	if !isOK {
		return nil, parseDaemonHTTPError(resp.StatusCode, body)
	}

	if isJPEG {
		if len(body) == 0 {
			return nil, errors.New("bridge: pebble daemon returned empty jpeg frame")
		}
		out := make([]byte, len(body))
		copy(out, body)
		return out, nil
	}

	return decodeDesktopFrameJSONFast(body)
}

func clonePermissionsResponse(in *desktop.PermissionsResponse) *desktop.PermissionsResponse {
	if in == nil {
		return nil
	}
	cp := *in
	if in.Items != nil {
		cp.Items = make([]desktop.PermissionItem, len(in.Items))
		copy(cp.Items, in.Items)
	} else {
		cp.Items = []desktop.PermissionItem{}
	}
	return &cp
}

// InvalidateDesktopPermissionsCache clears cached desktop permissions snapshots.
// If target is empty, all cached targets are cleared.
func (c *PebbleDaemonClient) InvalidateDesktopPermissionsCache(target string) {
	if c == nil {
		return
	}
	target = strings.TrimSpace(target)
	c.lastPerms.Store(nil)
	c.permsMu.Lock()
	if target == "" {
		c.permsCache = nil
	} else if c.permsCache != nil {
		delete(c.permsCache, target)
	}
	c.permsMu.Unlock()
}

func (c *PebbleDaemonClient) doDaemonJSON(ctx context.Context, method, path, rawQuery string, reqBody []byte, dst any, op string) error {
	resp, err := c.doHTTPWithAuthRetry(func(auth *daemonAuthState) (*http.Request, error) {
		req, reqErr := c.newDaemonRequest(ctx, method, path, rawQuery, reqBody)
		if reqErr != nil {
			return nil, reqErr
		}
		if reqBody != nil {
			req.Header["Content-Type"] = jsonContentTypeHeader
		}
		req.Header["Accept"] = jsonAcceptHeader
		if len(auth.authHeaderSlice) > 0 {
			req.Header["Authorization"] = auth.authHeaderSlice
		}
		return req, nil
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		drainHTTPBody(resp.Body)
		return ErrPebbleDaemonUnauthorized
	}

	buf := acquireJSONReadBuf()
	defer releaseJSONReadBuf(buf)
	if _, err := readFromBounded(buf, resp.Body, maxVaultProxyBodyBytes); err != nil {
		return fmt.Errorf("bridge: read %s response: %w", op, err)
	}
	body := buf.Bytes()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseDaemonHTTPError(resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("bridge: decode %s response: %w", op, err)
	}
	return nil
}

// FetchDesktopPermissions queries GET /api/desktop/permissions?target=<target>
// on the linked Pebble host-daemon, cached per target (2s TTL) with singleflight dedup.
func (c *PebbleDaemonClient) FetchDesktopPermissions(ctx context.Context, target string) (*desktop.PermissionsResponse, error) {
	if c == nil || c.baseURL == "" {
		return nil, ErrPebbleDaemonUnreachable
	}
	target = strings.TrimSpace(target)
	if target == "" {
		target = "local"
	}

	now := time.Now().UnixNano()
	if last := c.lastPerms.Load(); last != nil && last.target == target && now < last.entry.expiresAt {
		return clonePermissionsResponse(last.entry.resp), nil
	}
	c.permsMu.RLock()
	if entry, ok := c.permsCache[target]; ok && now < entry.expiresAt {
		c.permsMu.RUnlock()
		c.lastPerms.Store(&lastPermsEntry{target: target, entry: entry})
		return clonePermissionsResponse(entry.resp), nil
	}
	c.permsMu.RUnlock()

	resp, err := c.permsFlight.Do(target, func() (*desktop.PermissionsResponse, error) {
		checkNow := time.Now().UnixNano()
		if last := c.lastPerms.Load(); last != nil && last.target == target && checkNow < last.entry.expiresAt {
			return last.entry.resp, nil
		}
		c.permsMu.RLock()
		if cached, ok := c.permsCache[target]; ok && checkNow < cached.expiresAt {
			c.permsMu.RUnlock()
			return cached.resp, nil
		}
		c.permsMu.RUnlock()
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultPebbleHTTPTimeout)
		defer cancel()

		var qBuf [96]byte
		q := append(qBuf[:0], "target="...)
		q = appendQueryEscapedFast(q, target)
		var out desktop.PermissionsResponse
		if err := c.doDaemonJSON(fetchCtx, http.MethodGet, "/api/desktop/permissions", string(q), nil, &out, "desktop permissions"); err != nil {
			return nil, err
		}
		if out.Target == "" {
			out.Target = target
		}
		if out.Items == nil {
			out.Items = []desktop.PermissionItem{}
		}

		entry := cachedPermsEntry{
			resp:      &out,
			expiresAt: time.Now().Add(daemonPermsCacheTTL).UnixNano(),
		}
		c.permsMu.Lock()
		if c.permsCache == nil {
			c.permsCache = make(map[string]cachedPermsEntry, 4)
		}
		c.permsCache[target] = entry
		c.permsMu.Unlock()
		c.lastPerms.Store(&lastPermsEntry{target: target, entry: entry})
		return &out, nil
	})
	if err != nil {
		return nil, err
	}
	return clonePermissionsResponse(resp), nil
}

// RequestDesktopPermission calls POST /api/desktop/permissions/request on the
// linked Pebble host-daemon and invalidates the cached permissions snapshot.
func (c *PebbleDaemonClient) RequestDesktopPermission(ctx context.Context, target, permission string, openSettings, reset bool) (*desktop.PermissionRequestResult, error) {
	if c == nil || c.baseURL == "" {
		return nil, ErrPebbleDaemonUnreachable
	}
	target = strings.TrimSpace(target)
	if target == "" {
		target = "local"
	}
	c.InvalidateDesktopPermissionsCache("")

	var reqBuf [128]byte
	rawReq := appendDesktopPermissionRequestJSON(reqBuf[:0], target, trimASCIIWhitespaceBridge(permission), openSettings, reset)

	var out desktop.PermissionRequestResult
	if err := c.doDaemonJSON(ctx, http.MethodPost, "/api/desktop/permissions/request", "", rawReq, &out, "desktop permission request"); err != nil {
		return nil, err
	}
	if out.Items == nil {
		out.Items = []desktop.PermissionItem{}
	}
	c.InvalidateDesktopPermissionsCache("")
	return &out, nil
}

const hexUpperDigits = "0123456789ABCDEF"

// appendQueryEscapedFast appends url.QueryEscape(s) directly into dst with zero
// heap allocations for standard ASCII targets (e.g. "local", "host:mac-mini").
func appendQueryEscapedFast(dst []byte, s string) []byte {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			dst = append(dst, c)
		} else if c == ' ' {
			dst = append(dst, '+')
		} else {
			dst = append(dst, '%', hexUpperDigits[c>>4], hexUpperDigits[c&0x0F])
		}
	}
	return dst
}

func appendBridgeJSONString(dst []byte, s string) []byte {
	start := len(dst)
	dst = append(dst, '"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c < 0x7f && c != '"' && c != '\\' && c != '<' && c != '>' && c != '&' {
			dst = append(dst, c)
			continue
		}
		if encoded, err := json.Marshal(s); err == nil {
			return append(dst[:start], encoded...)
		}
		dst = append(dst, c)
	}
	return append(dst, '"')
}

func appendDesktopPermissionRequestJSON(dst []byte, target, permission string, openSettings, reset bool) []byte {
	dst = append(dst, `{"target":`...)
	dst = appendBridgeJSONString(dst, target)
	dst = append(dst, `,"permission":`...)
	dst = appendBridgeJSONString(dst, permission)
	dst = append(dst, `,"openSettings":`...)
	dst = strconv.AppendBool(dst, openSettings)
	if reset {
		dst = append(dst, `,"reset":true`...)
	}
	dst = append(dst, '}')
	return dst
}

func parseDaemonHTTPError(statusCode int, body []byte) *PebbleDaemonHTTPError {
	if msg, ok := extractJSONStringFieldFast(body, `"error"`); ok {
		code, _ := extractJSONStringFieldFast(body, `"code"`)
		msg = trimASCIIWhitespaceBridge(msg)
		if msg == "" {
			msg = trimASCIIWhitespaceBridge(string(body))
		}
		return &PebbleDaemonHTTPError{
			StatusCode: statusCode,
			Message:    msg,
			Code:       trimASCIIWhitespaceBridge(code),
		}
	}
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

func (c *PebbleDaemonClient) getRawJSON(ctx context.Context, path string) ([]byte, error) {
	reqPath := path
	reqQuery := ""
	if qIdx := strings.IndexByte(path, '?'); qIdx >= 0 {
		reqPath = path[:qIdx]
		reqQuery = path[qIdx+1:]
	}
	resp, err := c.doHTTPWithAuthRetry(func(auth *daemonAuthState) (*http.Request, error) {
		req, reqErr := c.newDaemonRequest(ctx, http.MethodGet, reqPath, reqQuery, nil)
		if reqErr != nil {
			return nil, reqErr
		}
		req.Header["Accept"] = jsonAcceptHeader
		if len(auth.authHeaderSlice) > 0 {
			req.Header["Authorization"] = auth.authHeaderSlice
		}
		return req, nil
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		drainHTTPBody(resp.Body)
		return nil, ErrPebbleDaemonUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		drainHTTPBody(resp.Body)
		return nil, fmt.Errorf("bridge: pebble daemon %s returned status %d", path, resp.StatusCode)
	}
	buf := acquireJSONReadBuf()
	defer releaseJSONReadBuf(buf)
	if _, readErr := readFromBounded(buf, resp.Body, maxVaultProxyBodyBytes); readErr != nil {
		return nil, fmt.Errorf("bridge: read %s response: %w", path, readErr)
	}
	out := make([]byte, buf.Len())
	copy(out, buf.Bytes())
	return out, nil
}

func (c *PebbleDaemonClient) getJSON(ctx context.Context, path string, dst any) error {
	reqPath := path
	reqQuery := ""
	if qIdx := strings.IndexByte(path, '?'); qIdx >= 0 {
		reqPath = path[:qIdx]
		reqQuery = path[qIdx+1:]
	}
	resp, err := c.doHTTPWithAuthRetry(func(auth *daemonAuthState) (*http.Request, error) {
		req, reqErr := c.newDaemonRequest(ctx, http.MethodGet, reqPath, reqQuery, nil)
		if reqErr != nil {
			return nil, reqErr
		}
		req.Header["Accept"] = jsonAcceptHeader
		if len(auth.authHeaderSlice) > 0 {
			req.Header["Authorization"] = auth.authHeaderSlice
		}
		return req, nil
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		drainHTTPBody(resp.Body)
		return ErrPebbleDaemonUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		drainHTTPBody(resp.Body)
		return fmt.Errorf("bridge: pebble daemon %s returned status %d", path, resp.StatusCode)
	}
	buf := acquireJSONReadBuf()
	defer releaseJSONReadBuf(buf)
	if _, readErr := readFromBounded(buf, resp.Body, maxVaultProxyBodyBytes); readErr != nil {
		return fmt.Errorf("bridge: read %s response: %w", path, readErr)
	}
	if err := json.Unmarshal(buf.Bytes(), dst); err != nil {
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

// parseMeshLinkPeerIP parses a pebble://mesh/<peerIdHex>@<host>:<port>?addr=...
// (or legacy mesh://<peerIdHex>@<host>:<port>?addr=...) link and returns (peerID, ipv4LANIP).
func parseMeshLinkPeerIP(raw string) (string, string) {
	raw = trimASCIIWhitespaceBridge(raw)
	if len(raw) <= len("mesh://") {
		return "", ""
	}
	// Strip canonical "pebble://mesh/" or legacy "mesh://" prefix (case-insensitive)
	// for the zero-alloc fast path on standard <peerID>@<ipv4>:<port>[?...] links.
	const canonicalPrefix = "pebble://mesh/"
	const legacyPrefix = "mesh://"
	rest := ""
	normalizedForURLParse := raw
	if len(raw) > len(canonicalPrefix) && (raw[:len(canonicalPrefix)] == canonicalPrefix || strings.EqualFold(raw[:len(canonicalPrefix)], canonicalPrefix)) {
		rest = raw[len(canonicalPrefix):]
		normalizedForURLParse = legacyPrefix + rest
	} else if raw[:len(legacyPrefix)] == legacyPrefix || strings.EqualFold(raw[:len(legacyPrefix)], legacyPrefix) {
		rest = raw[len(legacyPrefix):]
	}
	if rest != "" {
		if at := strings.IndexByte(rest, '@'); at > 0 {
			userPart := rest[:at]
			if strings.IndexAny(userPart, ":/?#%") < 0 {
				afterAt := rest[at+1:]
				hostEnd := strings.IndexAny(afterAt, "/?#")
				hostPort := afterAt
				if hostEnd >= 0 {
					hostPort = afterAt[:hostEnd]
				}
				host := hostPort
				if colon := strings.LastIndexByte(hostPort, ':'); colon > 0 && strings.IndexByte(hostPort[:colon], ':') < 0 {
					host = hostPort[:colon]
				}
				if ip, err := netip.ParseAddr(host); err == nil && ip.Is4() && !ip.IsLoopback() && !ip.IsUnspecified() {
					return userPart, host
				}
			}
		}
	}

	u, err := url.Parse(normalizedForURLParse)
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

// PushVaultSecurity forwards shared Vault lock & security settings to the linked
// Pebble daemon via POST /api/sync/portable (settingsOnly: true).
func (c *PebbleDaemonClient) PushVaultSecurity(ctx context.Context, vaultSecurity any, sourceHost string) error {
	if c == nil || vaultSecurity == nil {
		return nil
	}
	body, err := json.Marshal(map[string]any{
		"version":       1,
		"settingsOnly":  true,
		"sourceHost":    strings.TrimSpace(sourceHost),
		"vaultSecurity": vaultSecurity,
	})
	if err != nil {
		return err
	}
	resp, err := c.doHTTPWithAuthRetry(func(auth *daemonAuthState) (*http.Request, error) {
		req, rErr := c.newDaemonRequest(ctx, http.MethodPost, "/api/sync/portable", "", body)
		if rErr != nil {
			return nil, rErr
		}
		req.Header["Content-Type"] = jsonContentTypeHeader
		if auth != nil && len(auth.authHeaderSlice) > 0 {
			req.Header["Authorization"] = auth.authHeaderSlice
		}
		return req, nil
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	drainHTTPBody(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("pebble daemon vaultSecurity sync status %d", resp.StatusCode)
	}
	return nil
}

// PruneExpiredCaches evicts expired cached JPEG frames and metadata entries
// from the daemon client so idle sidecar processes do not retain stale buffers.
func (c *PebbleDaemonClient) PruneExpiredCaches() int {
	return c.PruneExpiredCachesAt(time.Now().UnixNano())
}

// PruneExpiredCachesAt evicts entries expired as of nowNano and releases empty
// cache maps for GC reclamation.
func (c *PebbleDaemonClient) PruneExpiredCachesAt(nowNano int64) int {
	if c == nil {
		return 0
	}
	evicted := 0

	c.frameMu.Lock()
	if len(c.frameCache) > 0 {
		for k, v := range c.frameCache {
			exp := v.staleUntil
			if exp == 0 {
				exp = v.expiresAt
			}
			if nowNano >= exp {
				delete(c.frameCache, k)
				evicted++
			}
		}
		if len(c.frameCache) == 0 {
			c.frameCache = nil
		}
	}
	c.frameMu.Unlock()
	if last := c.lastFrame.Load(); last != nil {
		exp := last.entry.staleUntil
		if exp == 0 {
			exp = last.entry.expiresAt
		}
		if nowNano >= exp && c.lastFrame.CompareAndSwap(last, nil) {
			evicted++
		}
	}

	c.permsMu.Lock()
	if len(c.permsCache) > 0 {
		for k, v := range c.permsCache {
			if nowNano >= v.expiresAt {
				delete(c.permsCache, k)
				evicted++
			}
		}
		if len(c.permsCache) == 0 {
			c.permsCache = nil
		}
	}
	c.permsMu.Unlock()
	if last := c.lastPerms.Load(); last != nil && nowNano >= last.entry.expiresAt {
		if c.lastPerms.CompareAndSwap(last, nil) {
			evicted++
		}
	}

	c.vaultMu.Lock()
	if len(c.vaultCache) > 0 {
		for k, v := range c.vaultCache {
			if nowNano >= v.expiresAt {
				delete(c.vaultCache, k)
				evicted++
			}
		}
		if len(c.vaultCache) == 0 {
			c.vaultCache = nil
		}
	}
	c.vaultMu.Unlock()
	if last := c.lastVault.Load(); last != nil && nowNano >= last.entry.expiresAt {
		if c.lastVault.CompareAndSwap(last, nil) {
			evicted++
		}
	}

	if snap := c.peersCache.Load(); snap != nil {
		exp := snap.staleUntil
		if exp == 0 {
			exp = snap.expiresAt
		}
		if nowNano >= exp && c.peersCache.CompareAndSwap(snap, nil) {
			evicted++
		}
	}
	if snap := c.vaultStatusCache.Load(); snap != nil {
		exp := snap.staleUntil
		if exp == 0 {
			exp = snap.expiresAt
		}
		if nowNano >= exp && c.vaultStatusCache.CompareAndSwap(snap, nil) {
			evicted++
		}
	}
	if snap := c.pingCache.Load(); snap != nil {
		exp := snap.staleUntil
		if exp == 0 {
			exp = snap.expiresAt
		}
		if nowNano >= exp && c.pingCache.CompareAndSwap(snap, nil) {
			evicted++
		}
	}
	return evicted
}
