package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"net/netip"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/jarvisluk/pebble-kit/compat"
)

const (
	localSessionCookieName    = "pebble_local_session"
	localTokenHeaderName      = "X-Pebble-Local-Token"
	localSessionTokenFileName = "local-session.token"
)

type verifiedTokenHashCtxKey struct{}

type authPrincipal struct {
	IsHost bool
	PeerID string
}

type authPrincipalContextKey struct{}
type mtlsPeerPrincipalCtxKey struct{}

var hostAuthPrincipalAny any = authPrincipal{IsHost: true}

func headerFirstFast(h http.Header, canonicalKey string) string {
	if len(h) == 0 {
		return ""
	}
	if vals := h[canonicalKey]; len(vals) > 0 {
		return vals[0]
	}
	return ""
}

func withAuthPrincipal(ctx context.Context, p authPrincipal) context.Context {
	if p.IsHost && p.PeerID == "" {
		return context.WithValue(ctx, authPrincipalContextKey{}, hostAuthPrincipalAny)
	}
	return context.WithValue(ctx, authPrincipalContextKey{}, p)
}

func authPrincipalFromContext(ctx context.Context) (authPrincipal, bool) {
	if ctx == nil {
		return authPrincipal{}, false
	}
	p, ok := ctx.Value(authPrincipalContextKey{}).(authPrincipal)
	return p, ok
}

var hostOnlyJSON = []byte("{\"code\":\"host_only\",\"error\":\"host session required\"}\n")

func isHostRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	p, ok := authPrincipalFromContext(r.Context())
	return ok && p.IsHost
}

func requireHostSession(w http.ResponseWriter, r *http.Request) bool {
	if !isHostRequest(r) {
		writePreEncodedJSON(w, http.StatusForbidden, hostOnlyJSON)
		return false
	}
	return true
}

func requestPeerID(r *http.Request) string {
	if r == nil {
		return ""
	}
	p, ok := authPrincipalFromContext(r.Context())
	if !ok || p.IsHost {
		return ""
	}
	return p.PeerID
}

func generateLocalSessionToken() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic("failed to generate local session token: " + err.Error())
	}
	return hex.EncodeToString(buf)
}

func writeLocalSessionTokenFile(dataDir, token string) error {
	dataDir = strings.TrimSpace(dataDir)
	token = strings.TrimSpace(token)
	if dataDir == "" || token == "" {
		return nil
	}
	dst := filepath.Join(dataDir, localSessionTokenFileName)
	return writeFileAtomic(dst, ".local-session.token.*", []byte(token+"\n"), false)
}

func removeLocalSessionTokenFile(dataDir, expectedToken string) {
	dataDir = strings.TrimSpace(dataDir)
	expectedToken = strings.TrimSpace(expectedToken)
	if dataDir == "" || expectedToken == "" {
		return
	}
	dst := filepath.Join(dataDir, localSessionTokenFileName)
	raw, err := os.ReadFile(dst)
	if err != nil {
		return
	}
	if strings.TrimSpace(string(raw)) == expectedToken {
		_ = os.Remove(dst)
	}
}

func hashSessionTokenBytes(token string) ([32]byte, bool) {
	token = trimASCIIWhitespace(token)
	if token == "" {
		return [32]byte{}, false
	}
	var stackBuf [128]byte
	if len(token) <= len(stackBuf) {
		n := copy(stackBuf[:], token)
		return sha256.Sum256(stackBuf[:n]), true
	}
	return sha256.Sum256([]byte(token)), true
}

func hashSessionToken(token string) string {
	sum, ok := hashSessionTokenBytes(token)
	if !ok {
		return ""
	}
	return hex.EncodeToString(sum[:])
}

func trimASCIIWhitespace(s string) string {
	start := 0
	end := len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t' || s[start] == '\r' || s[start] == '\n') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\r' || s[end-1] == '\n') {
		end--
	}
	return s[start:end]
}

func isValidPortDigits(s string) bool {
	if len(s) == 0 || len(s) > 5 {
		return false
	}
	v := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return false
		}
		v = v*10 + int(c-'0')
	}
	return v <= 65535
}

func isCanonicalIPv4(s string) bool {
	if len(s) < 7 || len(s) > 15 {
		return false
	}
	dots := 0
	partLen := 0
	val := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '.' {
			if partLen == 0 || dots == 3 {
				return false
			}
			dots++
			partLen = 0
			val = 0
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
		if partLen == 1 && val == 0 {
			return false // leading zero is non-canonical
		}
		partLen++
		if partLen > 3 {
			return false
		}
		val = val*10 + int(c-'0')
		if val > 255 {
			return false
		}
	}
	return dots == 3 && partLen > 0
}

func isFastLoopbackAddr(addr string) bool {
	if strings.HasPrefix(addr, "127.0.0.1:") {
		return isValidPortDigits(addr[len("127.0.0.1:"):])
	}
	if strings.HasPrefix(addr, "[::1]:") {
		return isValidPortDigits(addr[len("[::1]:"):])
	}
	return addr == "127.0.0.1" || addr == "::1" || addr == "[::1]"
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	addr := trimASCIIWhitespace(remoteAddr)
	if addr == "" {
		return false
	}
	if isFastLoopbackAddr(addr) {
		return true
	}
	if ap, err := netip.ParseAddrPort(addr); err == nil {
		return ap.Addr().Unmap().IsLoopback()
	}
	host := addr
	if len(host) >= 2 && host[0] == '[' && host[len(host)-1] == ']' {
		host = host[1 : len(host)-1]
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap().IsLoopback()
	}
	return false
}

func isPrivateOrLoopbackRemoteAddr(remoteAddr string) bool {
	addr := trimASCIIWhitespace(remoteAddr)
	if addr == "" {
		return false
	}
	if isFastLoopbackAddr(addr) {
		return true
	}
	var ip netip.Addr
	if ap, err := netip.ParseAddrPort(addr); err == nil {
		ip = ap.Addr().Unmap()
	} else {
		host := strings.Trim(addr, "[]")
		parsed, err := netip.ParseAddr(host)
		if err != nil {
			return false
		}
		ip = parsed.Unmap()
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	// Allow CGNAT 100.64.0.0/10 (Tailscale / Tailcat private mesh range).
	if ip.Is4() {
		b := ip.As4()
		if b[0] == 100 && b[1] >= 64 && b[1] <= 127 {
			return true
		}
	}
	return false
}

func remoteIPString(remoteAddr string) string {
	addr := trimASCIIWhitespace(remoteAddr)
	if addr == "" {
		return ""
	}
	// Zero-alloc fast path for canonical IPv4:port and [::1]:port.
	if addr == "::1" || addr == "[::1]" || (strings.HasPrefix(addr, "[::1]:") && isValidPortDigits(addr[len("[::1]:"):])) {
		return "::1"
	}
	if colon := strings.LastIndexByte(addr, ':'); colon > 0 {
		if isValidPortDigits(addr[colon+1:]) && isCanonicalIPv4(addr[:colon]) {
			return addr[:colon]
		}
	} else if isCanonicalIPv4(addr) {
		return addr
	}
	if ap, err := netip.ParseAddrPort(addr); err == nil {
		return ap.Addr().String()
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = strings.Trim(addr, "[]")
	}
	host = trimASCIIWhitespace(host)
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.String()
	}
	return host
}

func normalizeOriginHostPort(scheme, rawHost string) string {
	host := asciiLowerTrim(rawHost)
	if host == "" {
		return ""
	}
	defPort := "80"
	if scheme == "https" {
		defPort = "443"
	}
	h, port, ok := splitHostPortFast(host, defPort)
	if !ok {
		h, port = strings.Trim(host, "[]"), defPort
	}
	h, port = trimASCIIWhitespace(h), trimASCIIWhitespace(port)
	if strings.IndexByte(h, ':') >= 0 {
		return "[" + h + "]:" + port
	}
	return h + ":" + port
}

func splitHostPortFast(raw, defPort string) (host, port string, ok bool) {
	raw = trimASCIIWhitespace(raw)
	if raw == "" {
		return "", "", false
	}
	if raw[0] == '[' {
		end := strings.IndexByte(raw, ']')
		if end <= 1 {
			return "", "", false
		}
		host = raw[1:end]
		rest := raw[end+1:]
		if rest == "" {
			return host, defPort, true
		}
		if rest[0] == ':' && len(rest) > 1 {
			return host, rest[1:], true
		}
		return "", "", false
	}
	colon := strings.LastIndexByte(raw, ':')
	if colon < 0 {
		return raw, defPort, true
	}
	// If there is another colon, it's an unbracketed IPv6 literal without port.
	if strings.IndexByte(raw[:colon], ':') >= 0 {
		return raw, defPort, true
	}
	if colon == 0 || colon == len(raw)-1 {
		return "", "", false
	}
	return raw[:colon], raw[colon+1:], true
}

func requestScheme(r *http.Request) string {
	if r != nil && r.TLS != nil {
		return "https"
	}
	return "http"
}

func hasOriginSpecialByte(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '/', '?', '#', '@':
			return true
		}
	}
	return false
}

// isSameOrigin checks whether rawOrigin strictly matches the scheme and host:port of r.
func isSameOrigin(rawOrigin string, r *http.Request) bool {
	rawOrigin = trimASCIIWhitespace(rawOrigin)
	if rawOrigin == "" || r == nil {
		return false
	}
	reqHost := trimASCIIWhitespace(r.Host)
	if reqHost == "" {
		return false
	}

	var originAuthority string
	var defPort string
	if r.TLS != nil {
		if len(rawOrigin) <= len("https://") {
			return false
		}
		if rawOrigin[:len("https://")] != "https://" && !strings.EqualFold(rawOrigin[:len("https://")], "https://") {
			return false
		}
		originAuthority = rawOrigin[len("https://"):]
		defPort = "443"
	} else {
		if len(rawOrigin) <= len("http://") {
			return false
		}
		if rawOrigin[:len("http://")] != "http://" && !strings.EqualFold(rawOrigin[:len("http://")], "http://") {
			return false
		}
		originAuthority = rawOrigin[len("http://"):]
		defPort = "80"
	}

	// Fast path for standard Origin headers (no path, query, fragment, or userinfo).
	if !hasOriginSpecialByte(originAuthority) {
		if originAuthority == "" {
			return false
		}
		if originAuthority == reqHost || strings.EqualFold(originAuthority, reqHost) {
			return true
		}
		oh, op, ok1 := splitHostPortFast(originAuthority, defPort)
		rh, rp, ok2 := splitHostPortFast(reqHost, defPort)
		if ok1 && ok2 {
			return op == rp && (oh == rh || strings.EqualFold(oh, rh))
		}
	}

	// Fallback to full URL parsing for non-standard origin strings.
	u, err := url.Parse(rawOrigin)
	if err != nil {
		return false
	}
	originScheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if originScheme != "http" && originScheme != "https" {
		return false
	}
	if strings.TrimSpace(u.Host) == "" {
		return false
	}
	reqScheme := requestScheme(r)
	if originScheme != reqScheme {
		return false
	}
	return normalizeOriginHostPort(originScheme, u.Host) == normalizeOriginHostPort(reqScheme, reqHost)
}

// isSameOriginRequest allows native clients without an Origin header, and strictly
// enforces exact same-origin host matching whenever an Origin header is present.
func isSameOriginRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	origin := trimASCIIWhitespace(headerFirstFast(r.Header, "Origin"))
	if origin == "" {
		return true
	}
	return isSameOrigin(origin, r)
}

func isJoinRequestPollPath(method, path string) bool {
	if method != http.MethodGet {
		return false
	}
	const prefix = "/api/mesh/join-requests/"
	if !strings.HasPrefix(path, prefix) {
		return false
	}
	rest := strings.TrimPrefix(path, prefix)
	return rest != "" && !strings.Contains(rest, "/")
}

func isAuthWhitelistedRequest(r *http.Request) bool {
	path := r.URL.Path
	// Health probe is always public.
	if r.Method == http.MethodGet && (path == "/api/health" || path == "/healthz") {
		return true
	}
	// Mesh pairing join endpoints authenticate via invite enrollToken or private LAN SAS approval.
	if r.Method == http.MethodPost && (path == "/api/mesh/join" || path == "/api/mesh/lan-join") {
		return true
	}
	// Mesh join-request poll endpoint authenticates via X-Pebble-Join-Nonce.
	if isJoinRequestPollPath(r.Method, path) {
		return true
	}
	// Static web UI assets (non-/api/ and non-/ws/ paths) are allowed.
	if !strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/ws/") && path != "/api" && path != "/ws" {
		return true
	}
	return false
}

func allowsQueryToken(r *http.Request) bool {
	path := r.URL.Path
	if strings.HasPrefix(path, "/ws/") || path == "/api/events" {
		return true
	}
	if strings.HasPrefix(path, "/api/terminals/") && strings.HasSuffix(path, "/ws") {
		return true
	}
	switch path {
	case "/api/desktop/v2/video", "/api/desktop/v2/control", "/api/desktop/v2/audio":
		return true
	}
	return false
}

func extractRequestToken(r *http.Request) string {
	auth := trimASCIIWhitespace(headerFirstFast(r.Header, "Authorization"))
	if len(auth) > len("Bearer ") && (auth[:len("Bearer ")] == "Bearer " || strings.EqualFold(auth[:len("Bearer ")], "bearer ")) {
		if tok := trimASCIIWhitespace(auth[len("Bearer "):]); tok != "" {
			return tok
		}
	}
	if allowsQueryToken(r) && r.URL.RawQuery != "" {
		if tok := trimASCIIWhitespace(queryParamFast(r.URL.RawQuery, "token")); tok != "" {
			return tok
		}
	}
	return ""
}

func (s *Server) matchesLocalSessionToken(candidate string) bool {
	candidate = trimASCIIWhitespace(candidate)
	if candidate == "" || len(s.localSessionTokenBytes) == 0 {
		return false
	}
	var stackBuf [128]byte
	if len(candidate) <= len(stackBuf) {
		n := copy(stackBuf[:], candidate)
		return subtle.ConstantTimeCompare(stackBuf[:n], s.localSessionTokenBytes) == 1
	}
	return subtle.ConstantTimeCompare([]byte(candidate), s.localSessionTokenBytes) == 1
}

func cookieValueFast(h http.Header, name string) (string, bool) {
	if len(h) == 0 || name == "" {
		return "", false
	}
	for _, line := range h["Cookie"] {
		for len(line) > 0 {
			var part string
			if semi := strings.IndexByte(line, ';'); semi >= 0 {
				part = line[:semi]
				line = line[semi+1:]
			} else {
				part = line
				line = ""
			}
			part = trimASCIIWhitespace(part)
			if part == "" {
				continue
			}
			eq := strings.IndexByte(part, '=')
			if eq <= 0 {
				continue
			}
			k := trimASCIIWhitespace(part[:eq])
			if k != name {
				continue
			}
			v := trimASCIIWhitespace(part[eq+1:])
			if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
				v = v[1 : len(v)-1]
			}
			return v, true
		}
	}
	return "", false
}

func (s *Server) authenticateLocalSessionWithToken(r *http.Request) (ok bool, extractedToken string, hasExtracted bool) {
	if !isLoopbackRemoteAddr(r.RemoteAddr) {
		return false, "", false
	}
	if val, found := cookieValueFast(r.Header, localSessionCookieName); found && s.matchesLocalSessionToken(val) {
		return true, "", false
	}
	if tok := headerFirstFast(r.Header, localTokenHeaderName); tok != "" && s.matchesLocalSessionToken(tok) {
		return true, "", false
	}
	extractedToken = extractRequestToken(r)
	if extractedToken != "" && s.matchesLocalSessionToken(extractedToken) {
		return true, extractedToken, true
	}
	return false, extractedToken, true
}

func (s *Server) authenticateLocalSession(r *http.Request) bool {
	ok, _, _ := s.authenticateLocalSessionWithToken(r)
	return ok
}

func (s *Server) maybeSetLocalSessionCookie(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		return
	}
	if r.URL.Path != "/" && r.URL.Path != "/index.html" {
		return
	}
	if !isLoopbackRemoteAddr(r.RemoteAddr) || !isSameOriginRequest(r) {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     localSessionCookieName,
		Value:    s.localSessionToken,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

func isStrictAuthRequest(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/api/mesh/leave"
}

var unauthorizedJSON = []byte("{\"code\":\"unauthorized\",\"error\":\"unauthorized\"}\n")

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	protoHeaderKey := textproto.CanonicalMIMEHeaderKey(compat.HeaderProtocol)
	appHeaderKey := textproto.CanonicalMIMEHeaderKey(compat.HeaderApp)
	versionHeaderKey := textproto.CanonicalMIMEHeaderKey(compat.HeaderVersion)
	protoHeaderSlice := []string{strconv.Itoa(compat.CurrentProtocol)}
	appHeaderSlice := []string{compat.AppPebbleDesktop}
	var versionHeaderSlice []string
	if s.version != "" {
		versionHeaderSlice = []string{s.version}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h := w.Header()
			h[protoHeaderKey] = protoHeaderSlice
			h[appHeaderKey] = appHeaderSlice
			if versionHeaderSlice != nil {
				h[versionHeaderKey] = versionHeaderSlice
			}
		}
		if isAuthWhitelistedRequest(r) {
			s.maybeSetLocalSessionCookie(w, r)
			next.ServeHTTP(w, r)
			return
		}
		if p, ok := r.Context().Value(mtlsPeerPrincipalCtxKey{}).(authPrincipal); ok && p.PeerID != "" {
			if s.isTrustedPeerID(p.PeerID) {
				next.ServeHTTP(w, r.WithContext(withAuthPrincipal(r.Context(), p)))
				return
			}
			writePreEncodedJSON(w, http.StatusUnauthorized, unauthorizedJSON)
			return
		}
		localOK, token, hasToken := s.authenticateLocalSessionWithToken(r)
		if localOK {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), authPrincipalContextKey{}, hostAuthPrincipalAny)))
			return
		}
		if !hasToken {
			token = extractRequestToken(r)
		}
		if principalAny, ok := s.meshPairing.validateSessionTokenPrincipal(token); ok {
			ctx := context.WithValue(r.Context(), authPrincipalContextKey{}, principalAny)
			if isStrictAuthRequest(r) {
				ctx = context.WithValue(ctx, verifiedTokenHashCtxKey{}, hashSessionToken(token))
			}
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		if token != "" && s.graceTokens != nil {
			if diag := s.graceTokens.DiagnoseAuthFailure(token); diag.MatchedGrace {
				writeJSON(w, http.StatusUnauthorized, diag)
				return
			}
		}
		writePreEncodedJSON(w, http.StatusUnauthorized, unauthorizedJSON)
	})
}

// peerSessionTracker tracks active long-lived peer connections (WebSocket & SSE)
// keyed by peer ID so revoking a peer immediately terminates all live sessions.
type peerSessionTracker struct {
	mu     sync.Mutex
	nextID uint64
	conns  map[string]map[uint64]context.CancelFunc
}

func newPeerSessionTracker() *peerSessionTracker {
	return &peerSessionTracker{
		conns: make(map[string]map[uint64]context.CancelFunc),
	}
}

var noopCancelFunc = func() {}

func (t *peerSessionTracker) register(peerID string, cancel context.CancelFunc) func() {
	peerID = strings.TrimSpace(peerID)
	if t == nil || peerID == "" || cancel == nil {
		return noopCancelFunc
	}
	t.mu.Lock()
	t.nextID++
	id := t.nextID
	if t.conns[peerID] == nil {
		t.conns[peerID] = make(map[uint64]context.CancelFunc)
	}
	t.conns[peerID][id] = cancel
	t.mu.Unlock()

	return func() {
		t.mu.Lock()
		if m := t.conns[peerID]; m != nil {
			delete(m, id)
			if len(m) == 0 {
				delete(t.conns, peerID)
			}
		}
		t.mu.Unlock()
	}
}

func (t *peerSessionTracker) revoke(peerID string) int {
	peerID = strings.TrimSpace(peerID)
	if t == nil || peerID == "" {
		return 0
	}
	t.mu.Lock()
	m := t.conns[peerID]
	delete(t.conns, peerID)
	t.mu.Unlock()

	for _, cancel := range m {
		cancel()
	}
	return len(m)
}
