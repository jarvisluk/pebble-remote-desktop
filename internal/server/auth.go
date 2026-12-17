package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
)

type verifiedTokenHashCtxKey struct{}

func hashSessionToken(token string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func parseRemoteIP(remoteAddr string) net.IP {
	addr := strings.TrimSpace(remoteAddr)
	if addr == "" {
		return nil
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = strings.Trim(addr, "[]")
	}
	// Strip IPv6 zone identifier if present (e.g., fe80::1%en0).
	if idx := strings.IndexByte(host, '%'); idx >= 0 {
		host = host[:idx]
	}
	return net.ParseIP(strings.TrimSpace(host))
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	if strings.HasPrefix(remoteAddr, "127.0.0.1:") || strings.HasPrefix(remoteAddr, "[::1]:") || remoteAddr == "127.0.0.1" || remoteAddr == "::1" {
		return true
	}
	ip := parseRemoteIP(remoteAddr)
	return ip != nil && ip.IsLoopback()
}

func isPrivateLANRemoteAddr(remoteAddr string) bool {
	ip := parseRemoteIP(remoteAddr)
	if ip == nil {
		return false
	}
	// Covers RFC1918 (10/8, 172.16/12, 192.168/16), IPv6 ULA (fc00::/7),
	// and Link-Local unicast (169.254/16, fe80::/10).
	if ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		// RFC6598 Shared Address Space (100.64.0.0/10), e.g., CGNAT/Tailscale.
		return ip4[0] == 100 && ip4[1]&0xc0 == 64
	}
	return false
}

func isAuthWhitelistedRequest(r *http.Request) bool {
	path := r.URL.Path
	// Health probe is always public.
	if r.Method == http.MethodGet && path == "/api/health" {
		return true
	}
	// Mesh pairing join endpoint authenticates via invite enrollToken.
	if r.Method == http.MethodPost && path == "/api/mesh/join" {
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
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
		return true
	}
	switch path {
	case "/api/desktop/v2/video", "/api/desktop/v2/control", "/api/desktop/v2/audio":
		return true
	}
	return false
}

func extractRequestToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > len("bearer ") && strings.EqualFold(auth[:len("bearer ")], "bearer ") {
		if tok := strings.TrimSpace(auth[len("bearer "):]); tok != "" {
			return tok
		}
	}
	if allowsQueryToken(r) {
		if tok := strings.TrimSpace(r.URL.Query().Get("token")); tok != "" {
			return tok
		}
	}
	return ""
}

func isStrictAuthRequest(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/api/mesh/leave"
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isLoopbackRemoteAddr(r.RemoteAddr) {
			next.ServeHTTP(w, r)
			return
		}
		if isAuthWhitelistedRequest(r) {
			next.ServeHTTP(w, r)
			return
		}
		if !isStrictAuthRequest(r) && !s.meshPairing.hasEnforcedTokens() && isPrivateLANRemoteAddr(r.RemoteAddr) {
			next.ServeHTTP(w, r)
			return
		}
		token := extractRequestToken(r)
		tokenHash := hashSessionToken(token)
		if !s.meshPairing.validateSessionTokenHash(tokenHash) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if isStrictAuthRequest(r) {
			r = r.WithContext(context.WithValue(r.Context(), verifiedTokenHashCtxKey{}, tokenHash))
		}
		next.ServeHTTP(w, r)
	})
}
