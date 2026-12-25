package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jarvisluk/pebble-kit/mesh"
)

var cgnatIPv4Prefix = netip.MustParsePrefix("100.64.0.0/10")

func isPrivateLANHostPort(rawAddr string) bool {
	s := strings.TrimSpace(rawAddr)
	if s == "" {
		return false
	}
	host, _, err := net.SplitHostPort(s)
	if err != nil {
		host = strings.Trim(s, "[]")
	}
	lower := strings.ToLower(strings.TrimSpace(host))
	if lower == "localhost" || strings.HasSuffix(lower, ".local") {
		return true
	}
	ip, perr := netip.ParseAddr(lower)
	if perr != nil {
		return false
	}
	ip = ip.Unmap()
	return ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLoopback() || cgnatIPv4Prefix.Contains(ip)
}

func filterCellularCandidateLink(cleanLink string) (string, bool) {
	u, err := url.Parse(cleanLink)
	if err != nil {
		return cleanLink, true
	}
	if !strings.EqualFold(u.Scheme, "pebble") && !strings.EqualFold(u.Scheme, "mesh") {
		return cleanLink, true
	}
	q := u.Query()
	hasRelay := strings.TrimSpace(q.Get("relay")) != ""
	hasTailcat := strings.TrimSpace(q.Get("tailcat")) != ""
	// Check host part for "@<addr>"
	rawTarget := u.Path
	if idx := strings.LastIndex(rawTarget, "@"); idx >= 0 {
		addr := rawTarget[idx+1:]
		if isPrivateLANHostPort(addr) {
			if hasRelay || hasTailcat {
				u.Path = rawTarget[:idx]
				return u.String(), true
			}
			return "", false
		}
	}
	return cleanLink, true
}

const defaultRemoteHost = "127.0.0.1:7890"

type tunnelResp struct {
	URL         string `json:"url,omitempty"`
	Token       string `json:"token,omitempty"`
	MatchedLink string `json:"matchedLink,omitempty"`
	Error       string `json:"error,omitempty"`
}

type tunnelRaceCandidate struct {
	Link  string `json:"link"`
	Token string `json:"token,omitempty"`
}

type tunnelRaceSpec struct {
	Candidates      []tunnelRaceCandidate `json:"candidates"`
	DirectTimeoutMs int                   `json:"directTimeoutMs,omitempty"`
	StaggerMs       int                   `json:"staggerMs,omitempty"`
	DirectOnly      bool                  `json:"directOnly,omitempty"`
	OnCellular      bool                  `json:"onCellular,omitempty"`
	ProbePath       string                `json:"probePath,omitempty"`
}

type dialerFunc func(context.Context) (net.Conn, error)

var (
	tunnelOpMu       sync.Mutex
	tunnelMu         sync.Mutex
	tunnelGen        uint64
	connecting       context.CancelFunc
	active           *tunnelInstance
	meshIdentityOnce sync.Once
	meshIdentityVal  *mesh.Identity
	meshConnectFn    = defaultMeshConnect
)

func sharedMeshIdentity() *mesh.Identity {
	meshIdentityOnce.Do(func() {
		if id, err := mesh.GenerateIdentity(); err == nil {
			meshIdentityVal = id
		}
	})
	return meshIdentityVal
}

type tunnelInstance struct {
	ctx             context.Context
	cancel          context.CancelFunc
	done            chan struct{}
	url, token      string
	peerID          string
	matchedLink     string
	preJoinReusable bool
	updateToken     func(string)
}

func defaultMeshConnect(ctx context.Context, rawLink string, directTimeout time.Duration) (dialerFunc, func() error, error) {
	id := sharedMeshIdentity()
	if id == nil {
		return nil, nil, errors.New("failed to initialize mesh identity")
	}
	node, err := mesh.NewNode(mesh.NodeConfig{
		Identity:          id,
		DirectDialTimeout: directTimeout,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("start mesh node: %w", err)
	}
	peer, err := node.DialTarget(ctx, rawLink)
	if err != nil {
		_ = node.Close()
		return nil, nil, err
	}
	dial := func(dctx context.Context) (net.Conn, error) {
		stream, serr := node.OpenStream(dctx, peer, mesh.StreamControlRPC)
		if serr != nil {
			return nil, serr
		}
		conn, ok := stream.(net.Conn)
		if !ok {
			_ = stream.Close()
			return nil, errors.New("mesh stream does not implement net.Conn")
		}
		return conn, nil
	}
	return dial, node.Close, nil
}

func isLoopbackHost(rawHost string) bool {
	host := strings.TrimSpace(rawHost)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func hasCallerAuth(r *http.Request, expectedToken string) bool {
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(auth, "Bearer ") {
		if provided := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer ")); provided != "" {
			if expectedToken == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(expectedToken)) == 1 {
				return true
			}
		}
	}
	if r.URL.Path == "/api/mesh/join" && r.Method == http.MethodPost {
		return true
	}
	if r.URL.Path == "/api/mesh/join-requests" && r.Method == http.MethodPost {
		return true
	}
	if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/mesh/join-requests/") {
		return true
	}
	return false
}

type proxyBufPool struct {
	pool sync.Pool
}

func (p *proxyBufPool) Get() []byte {
	if v := p.pool.Get(); v != nil {
		if b, ok := v.(*[]byte); ok && len(*b) > 0 {
			return *b
		}
	}
	return make([]byte, 128*1024)
}

func (p *proxyBufPool) Put(b []byte) {
	if cap(b) < 128*1024 {
		return
	}
	buf := b[:128*1024]
	p.pool.Put(&buf)
}

type lowLatencyLoopbackListener struct {
	net.Listener
}

func (l lowLatencyLoopbackListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
		_ = tc.SetReadBuffer(512 * 1024)
		_ = tc.SetWriteBuffer(512 * 1024)
	}
	return c, nil
}

func extractTokenFromLink(rawLink string) (string, string) {
	trimmed := strings.TrimSpace(rawLink)
	base, frag, found := strings.Cut(trimmed, "#")
	if !found {
		return trimmed, ""
	}
	frag = strings.TrimSpace(frag)
	if strings.HasPrefix(frag, "token=") {
		return strings.TrimSpace(base), strings.TrimSpace(strings.TrimPrefix(frag, "token="))
	}
	return strings.TrimSpace(base), frag
}

func extractMeshDirectTimeout(rawMeshLink string) (string, time.Duration) {
	u, err := url.Parse(rawMeshLink)
	if err != nil || u.RawQuery == "" {
		return rawMeshLink, 0
	}
	q := u.Query()
	rawMs := strings.TrimSpace(q.Get("directTimeoutMs"))
	if rawMs == "" {
		return rawMeshLink, 0
	}
	q.Del("directTimeoutMs")
	u.RawQuery = q.Encode()
	ms, perr := strconv.Atoi(rawMs)
	if perr != nil || ms <= 0 {
		return u.String(), 0
	}
	if ms < 300 {
		ms = 300
	}
	if ms > 15000 {
		ms = 15000
	}
	return u.String(), time.Duration(ms) * time.Millisecond
}

func parseTunnelRaceSpec(raw string) (tunnelRaceSpec, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") {
		return tunnelRaceSpec{}, false, nil
	}
	var spec tunnelRaceSpec
	if err := json.Unmarshal([]byte(trimmed), &spec); err != nil {
		return tunnelRaceSpec{}, true, fmt.Errorf("invalid tunnel race spec: %w", err)
	}
	if len(spec.Candidates) == 0 {
		return tunnelRaceSpec{}, true, errors.New("tunnel race spec has no candidates")
	}
	return spec, true, nil
}

func newTunnelProxyHandler(dial dialerFunc, expectedToken string) (http.Handler, *http.Transport, func(string)) {
	var tokenMu sync.RWMutex
	activeToken := strings.TrimSpace(expectedToken)
	setToken := func(tok string) {
		if trimmed := strings.TrimSpace(tok); trimmed != "" {
			tokenMu.Lock()
			activeToken = trimmed
			tokenMu.Unlock()
		}
	}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dial(ctx)
		},
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     40 * time.Second,
		DisableCompression:  false,
	}
	rp := &httputil.ReverseProxy{
		Transport:     tr,
		FlushInterval: -1,
		BufferPool:    &proxyBufPool{},
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = "http"
			pr.Out.URL.Host = defaultRemoteHost
			pr.Out.Host = defaultRemoteHost
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, proxyErr error) {
			if errors.Is(proxyErr, context.Canceled) || r.Context().Err() != nil {
				return
			}
			w.WriteHeader(http.StatusBadGateway)
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp == nil || resp.Request == nil || resp.StatusCode != http.StatusOK || resp.Request.Method != http.MethodPost {
				return nil
			}
			if resp.Request.URL.Path != "/api/mesh/join" {
				return nil
			}
			if strings.TrimSpace(resp.Header.Get("Content-Encoding")) != "" || resp.Body == nil {
				return nil
			}
			const maxInspect = 64 * 1024
			body, err := io.ReadAll(io.LimitReader(resp.Body, maxInspect+1))
			if err != nil {
				return err
			}
			if len(body) <= maxInspect {
				_ = resp.Body.Close()
				resp.Body = io.NopCloser(bytes.NewReader(body))
				var payload struct {
					SessionToken string `json:"sessionToken"`
					APIToken     string `json:"apiToken"`
					Bootstrap    *struct {
						SessionToken string `json:"sessionToken"`
						Token        string `json:"token"`
					} `json:"bootstrap"`
				}
				if json.Unmarshal(body, &payload) == nil {
					rotated := cmp.Or(strings.TrimSpace(payload.SessionToken), strings.TrimSpace(payload.APIToken))
					if rotated == "" && payload.Bootstrap != nil {
						rotated = cmp.Or(strings.TrimSpace(payload.Bootstrap.SessionToken), strings.TrimSpace(payload.Bootstrap.Token))
					}
					if rotated != "" {
						setToken(rotated)
					}
				}
			} else {
				orig := resp.Body
				resp.Body = struct {
					io.Reader
					io.Closer
				}{Reader: io.MultiReader(bytes.NewReader(body), orig), Closer: orig}
			}
			return nil
		},
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackHost(r.Host) {
			http.Error(w, `{"error":"forbidden host"}`, http.StatusForbidden)
			return
		}
		if strings.TrimSpace(r.Header.Get("Origin")) != "" {
			http.Error(w, `{"error":"cross-origin request rejected"}`, http.StatusForbidden)
			return
		}
		tokenMu.RLock()
		tok := activeToken
		tokenMu.RUnlock()
		if !hasCallerAuth(r, tok) {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		rp.ServeHTTP(w, r)
	})
	return handler, tr, setToken
}

func tryReusePreJoinMeshTunnel(targetPeerID, newToken string) (string, string, string, bool) {
	targetPeerID = strings.TrimSpace(targetPeerID)
	newToken = strings.TrimSpace(newToken)
	if targetPeerID == "" || newToken == "" {
		return "", "", "", false
	}
	tunnelMu.Lock()
	defer tunnelMu.Unlock()
	if active == nil || !active.preJoinReusable || active.peerID == "" || !strings.EqualFold(active.peerID, targetPeerID) {
		return "", "", "", false
	}
	if active.ctx != nil && active.ctx.Err() != nil {
		return "", "", "", false
	}
	select {
	case <-active.done:
		return "", "", "", false
	default:
	}
	if active.updateToken != nil {
		active.updateToken(newToken)
	}
	active.token = newToken
	active.preJoinReusable = false
	return active.url, newToken, active.matchedLink, true
}

func startTunnelJSON(rawLink, explicitToken string) string {
	if spec, isRace, perr := parseTunnelRaceSpec(rawLink); isRace {
		if perr != nil {
			b, _ := json.Marshal(tunnelResp{Error: perr.Error()})
			return string(b)
		}
		localURL, tok, matched, err := startTunnelRaceInternal(spec, explicitToken)
		if err != nil {
			b, _ := json.Marshal(tunnelResp{Error: err.Error()})
			return string(b)
		}
		b, _ := json.Marshal(tunnelResp{URL: localURL, Token: tok, MatchedLink: matched})
		return string(b)
	}
	localURL, tok, err := startTunnelInternal(rawLink, explicitToken)
	if err != nil {
		b, _ := json.Marshal(tunnelResp{Error: err.Error()})
		return string(b)
	}
	b, _ := json.Marshal(tunnelResp{URL: localURL, Token: tok, MatchedLink: strings.TrimSpace(rawLink)})
	return string(b)
}

func startTunnelRaceInternal(spec tunnelRaceSpec, defaultToken string) (string, string, string, error) {
	stagger := time.Duration(spec.StaggerMs) * time.Millisecond
	if stagger <= 0 {
		stagger = 150 * time.Millisecond
	}
	directTimeout := time.Duration(spec.DirectTimeoutMs) * time.Millisecond
	if directTimeout <= 0 {
		directTimeout = 5 * time.Second
	}

	type preparedCandidate struct {
		cleanLink string
		rawLink   string
		token     string
	}
	prepared := make([]preparedCandidate, 0, len(spec.Candidates))
	for _, cand := range spec.Candidates {
		cleanLink, fragTok := extractTokenFromLink(cand.Link)
		if cleanLink == "" {
			continue
		}
		if spec.DirectOnly && strings.Contains(strings.ToLower(cleanLink), "relay=") && !strings.Contains(cleanLink, "@") {
			continue
		}
		if spec.OnCellular && !spec.DirectOnly {
			filtered, keep := filterCellularCandidateLink(cleanLink)
			if !keep || filtered == "" {
				continue
			}
			cleanLink = filtered
		}
		tok := cmp.Or(strings.TrimSpace(cand.Token), fragTok, strings.TrimSpace(defaultToken))
		if directTimeout > 0 && !strings.Contains(cleanLink, "directTimeoutMs=") {
			sep := "?"
			if strings.Contains(cleanLink, "?") {
				sep = "&"
			}
			cleanLink = fmt.Sprintf("%s%sdirectTimeoutMs=%d", cleanLink, sep, directTimeout.Milliseconds())
		}
		prepared = append(prepared, preparedCandidate{
			cleanLink: cleanLink,
			rawLink:   cand.Link,
			token:     tok,
		})
	}
	if len(prepared) == 0 {
		return "", "", "", errors.New("no valid tunnel candidate succeeded")
	}

	type raceResult struct {
		url         string
		token       string
		matchedLink string
		dial        dialerFunc
		closeClient func() error
		peerID      string
		err         error
	}

	raceCtx, raceCancel := context.WithCancel(context.Background())
	defer raceCancel()

	resCh := make(chan raceResult, len(prepared))
	var launched int
	var raceErrs []mesh.RaceErrorEntry
	pending := 0

	launch := func(idx int) {
		cand := prepared[idx]
		pending++
		launched++
		go func() {
			dialCtx := raceCtx
			var dialCancel context.CancelFunc
			if directTimeout > 0 {
				dialCtx, dialCancel = context.WithTimeout(raceCtx, directTimeout)
			}
			cleanLink, _ := extractMeshDirectTimeout(cand.cleanLink)
			if mesh.IsLegacyMeshURL(cleanLink) && !mesh.IsMeshURL(cleanLink) {
				if canon := mesh.CanonicalizeMeshURL(cleanLink); canon != "" {
					cleanLink = canon
				}
			}
			if !mesh.IsMeshURL(cleanLink) {
				if dialCancel != nil {
					dialCancel()
				}
				resCh <- raceResult{matchedLink: cand.rawLink, err: fmt.Errorf("unsupported tunnel link scheme: %s", cleanLink)}
				return
			}
			pid, _, perr := mesh.ParsePeerTarget(cleanLink)
			if perr != nil {
				if dialCancel != nil {
					dialCancel()
				}
				resCh <- raceResult{matchedLink: cand.rawLink, err: perr}
				return
			}
			dial, closeClient, err := meshConnectFn(dialCtx, cleanLink, directTimeout)
			if dialCancel != nil {
				dialCancel()
			}
			if err != nil {
				if closeClient != nil {
					_ = closeClient()
				}
				resCh <- raceResult{matchedLink: cand.rawLink, err: err}
				return
			}
			if raceCtx.Err() != nil {
				if closeClient != nil {
					_ = closeClient()
				}
				resCh <- raceResult{matchedLink: cand.rawLink, err: raceCtx.Err()}
				return
			}
			targetPeerID := ""
			if pid != nil && !pid.IsZero() {
				targetPeerID = pid.String()
			}
			resCh <- raceResult{
				token:       cand.token,
				matchedLink: cand.rawLink,
				dial:        dial,
				closeClient: closeClient,
				peerID:      targetPeerID,
			}
		}()
	}

	launch(0)
	timer := time.NewTimer(stagger)
	defer timer.Stop()

	for pending > 0 {
		if launched < len(prepared) {
			select {
			case res := <-resCh:
				pending--
				if res.err == nil && res.dial != nil {
					raceCancel()
					tunnelMu.Lock()
					tunnelGen++
					myGen := tunnelGen
					tunnelMu.Unlock()
					ctx, cancel := context.WithCancel(context.Background())
					tunnelOpMu.Lock()
					localURL, tok, serr := startTunnelServerForGenLocked(myGen, ctx, cancel, res.dial, res.closeClient, res.token, res.peerID, res.matchedLink)
					tunnelOpMu.Unlock()
					if serr == nil && localURL != "" {
						return localURL, tok, res.matchedLink, nil
					}
					lastErrEntry := mesh.RaceErrorEntry{Source: res.matchedLink, Err: serr}
					raceErrs = append(raceErrs, lastErrEntry)
				} else if res.err != nil {
					raceErrs = append(raceErrs, mesh.RaceErrorEntry{Source: res.matchedLink, Err: res.err})
					if pending == 0 && launched < len(prepared) {
						launch(launched)
						if launched < len(prepared) {
							if !timer.Stop() {
								select {
								case <-timer.C:
								default:
								}
							}
							timer.Reset(stagger)
						}
					}
				}
			case <-timer.C:
				launch(launched)
				if launched < len(prepared) {
					timer.Reset(stagger)
				}
			}
		} else {
			res := <-resCh
			pending--
			if res.err == nil && res.dial != nil {
				raceCancel()
				tunnelMu.Lock()
				tunnelGen++
				myGen := tunnelGen
				tunnelMu.Unlock()
				ctx, cancel := context.WithCancel(context.Background())
				tunnelOpMu.Lock()
				localURL, tok, serr := startTunnelServerForGenLocked(myGen, ctx, cancel, res.dial, res.closeClient, res.token, res.peerID, res.matchedLink)
				tunnelOpMu.Unlock()
				if serr == nil && localURL != "" {
					return localURL, tok, res.matchedLink, nil
				}
				raceErrs = append(raceErrs, mesh.RaceErrorEntry{Source: res.matchedLink, Err: serr})
			} else if res.err != nil {
				raceErrs = append(raceErrs, mesh.RaceErrorEntry{Source: res.matchedLink, Err: res.err})
			}
		}
	}

	return "", "", "", mesh.AggregateRaceErrors(raceErrs, "no valid tunnel candidate succeeded")
}

func startTunnelInternal(rawLink, explicitToken string) (string, string, error) {
	cleanLink, fragTok := extractTokenFromLink(rawLink)
	cleanLink = strings.TrimRight(strings.TrimSpace(cleanLink), "/")
	if cleanLink == "" {
		return "", "", errors.New("empty tunnel link")
	}
	if mesh.IsLegacyMeshURL(cleanLink) && !mesh.IsMeshURL(cleanLink) {
		canon := mesh.CanonicalizeMeshURL(cleanLink)
		if canon != "" {
			cleanLink = canon
		}
	}
	if !mesh.IsMeshURL(cleanLink) {
		return "", "", fmt.Errorf("unsupported tunnel link scheme: %s (expected pebble://mesh/... or mesh://...)", cleanLink)
	}

	var meshDialTimeout time.Duration
	cleanLink, meshDialTimeout = extractMeshDirectTimeout(cleanLink)
	pid, _, err := mesh.ParsePeerTarget(cleanLink)
	if err != nil {
		return "", "", err
	}
	targetPeerID := ""
	if pid != nil && !pid.IsZero() {
		targetPeerID = pid.String()
	}

	tok := cmp.Or(strings.TrimSpace(explicitToken), fragTok)
	if targetPeerID != "" && tok != "" {
		if reusedURL, reusedTok, _, ok := tryReusePreJoinMeshTunnel(targetPeerID, tok); ok {
			return reusedURL, reusedTok, nil
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	tunnelMu.Lock()
	tunnelGen++
	myGen, prevConnect := tunnelGen, connecting
	connecting = cancel
	tunnelMu.Unlock()
	if prevConnect != nil {
		prevConnect()
	}

	tunnelOpMu.Lock()
	tunnelMu.Lock()
	stillCurrent := tunnelGen == myGen
	tunnelMu.Unlock()
	if stillCurrent {
		stopTunnelInternalLocked()
	}
	tunnelOpMu.Unlock()
	if !stillCurrent || ctx.Err() != nil {
		cancel()
		return "", "", context.Canceled
	}

	dialCtx := ctx
	var dialCancel context.CancelFunc
	if meshDialTimeout > 0 {
		dialCtx, dialCancel = context.WithTimeout(ctx, meshDialTimeout)
	}
	dial, closeClient, err := meshConnectFn(dialCtx, cleanLink, meshDialTimeout)
	if dialCancel != nil {
		dialCancel()
	}

	tunnelMu.Lock()
	if tunnelGen == myGen {
		connecting = nil
	}
	stale := tunnelGen != myGen
	tunnelMu.Unlock()
	if err != nil {
		cancel()
		if closeClient != nil {
			_ = closeClient()
		}
		return "", "", err
	}
	if stale || ctx.Err() != nil {
		cancel()
		if closeClient != nil {
			_ = closeClient()
		}
		return "", "", context.Canceled
	}

	tunnelOpMu.Lock()
	defer tunnelOpMu.Unlock()
	return startTunnelServerForGenLocked(myGen, ctx, cancel, dial, closeClient, tok, targetPeerID, cleanLink)
}

func startTunnelServerForGenLocked(expectedGen uint64, ctx context.Context, cancel context.CancelFunc, dial dialerFunc, closeClient func() error, tok, peerID, matchedLink string) (string, string, error) {
	if closeClient == nil {
		closeClient = func() error { return nil }
	}
	tunnelMu.Lock()
	stale := tunnelGen != expectedGen
	tunnelMu.Unlock()
	if stale || ctx.Err() != nil {
		cancel()
		_ = closeClient()
		return "", "", context.Canceled
	}
	stopTunnelInternalLocked()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		cancel()
		_ = closeClient()
		return "", "", err
	}
	localURL := "http://" + ln.Addr().String()
	handler, tr, setToken := newTunnelProxyHandler(dial, tok)
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	done := make(chan struct{})
	inst := &tunnelInstance{
		ctx:             ctx,
		cancel:          cancel,
		done:            done,
		url:             localURL,
		token:           tok,
		peerID:          strings.TrimSpace(peerID),
		matchedLink:     strings.TrimSpace(matchedLink),
		preJoinReusable: strings.TrimSpace(tok) == "" && strings.TrimSpace(peerID) != "",
		updateToken:     setToken,
	}
	tunnelMu.Lock()
	if tunnelGen != expectedGen {
		tunnelMu.Unlock()
		_ = ln.Close()
		cancel()
		tr.CloseIdleConnections()
		_ = closeClient()
		return "", "", context.Canceled
	}
	active = inst
	tunnelMu.Unlock()

	go func() {
		defer close(done)
		defer func() {
			tr.CloseIdleConnections()
			_ = closeClient()
		}()
		<-ctx.Done()
		sctx, scancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		err := srv.Shutdown(sctx)
		scancel()
		if err != nil {
			_ = srv.Close()
		}
	}()
	go func() {
		if err := srv.Serve(lowLatencyLoopbackListener{Listener: ln}); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("[libpebbletunnel] proxy serve: %v", err)
		}
	}()
	return localURL, tok, nil
}

func stopTunnelInternal() {
	tunnelMu.Lock()
	tunnelGen++
	cancelConnect := connecting
	connecting = nil
	tunnelMu.Unlock()
	if cancelConnect != nil {
		cancelConnect()
	}
	tunnelOpMu.Lock()
	defer tunnelOpMu.Unlock()
	stopTunnelInternalLocked()
}

func stopTunnelInternalLocked() {
	tunnelMu.Lock()
	inst := active
	active = nil
	tunnelMu.Unlock()
	if inst == nil {
		return
	}
	inst.cancel()
	select {
	case <-inst.done:
	case <-time.After(500 * time.Millisecond):
	}
}
