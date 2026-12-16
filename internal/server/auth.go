package server

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
)

func hashSessionToken(token string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	addr := strings.TrimSpace(remoteAddr)
	if addr == "" {
		return false
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = strings.Trim(addr, "[]")
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	return ip != nil && ip.IsLoopback()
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
		token := extractRequestToken(r)
		if !s.meshPairing.validateSessionToken(token) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next.ServeHTTP(w, r)
	})
}
