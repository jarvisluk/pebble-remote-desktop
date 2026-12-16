package server

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func doRemoteJSON(t *testing.T, handler http.Handler, method, path, remoteAddr, bearerToken string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = remoteAddr
	req.Header.Set("Content-Type", "application/json")
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestAuthMiddlewareLoopbackAndWhitelist(t *testing.T) {
	uiFS := fstest.MapFS{
		"static/index.html": {Data: []byte("<html>ok</html>")},
	}
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "node-auth",
		Hostname: "mac-mini.local",
		DataDir:  t.TempDir(),
		UI:       uiFS,
	})
	h := srv.Handler()

	// Loopback IPv4 & IPv6 bypass auth without any token.
	for _, addr := range []string{"127.0.0.1:54321", "[::1]:54321"} {
		rec := doRemoteJSON(t, h, http.MethodGet, "/api/info", addr, "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("loopback %s GET /api/info status = %d, want 200", addr, rec.Code)
		}
	}

	// Non-loopback whitelisted endpoints succeed without token.
	remote := "192.168.1.88:41234"
	healthRec := doRemoteJSON(t, h, http.MethodGet, "/api/health", remote, "", nil)
	if healthRec.Code != http.StatusOK {
		t.Fatalf("remote GET /api/health status = %d, want 200", healthRec.Code)
	}

	staticRec := doRemoteJSON(t, h, http.MethodGet, "/", remote, "", nil)
	if staticRec.Code != http.StatusOK {
		t.Fatalf("remote GET / status = %d, want 200", staticRec.Code)
	}

	// Protected API endpoints reject non-loopback requests without token with 401 {"error":"unauthorized"}.
	for _, ep := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/info"},
		{http.MethodGet, "/api/settings"},
		{http.MethodGet, "/api/bootstrap"},
		{http.MethodGet, "/api/diagnostics"},
		{http.MethodGet, "/api/mesh/peers"},
		{http.MethodGet, "/api/events"},
		{http.MethodGet, "/ws/desktop/v2"},
	} {
		rec := doRemoteJSON(t, h, ep.method, ep.path, remote, "", nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("remote unauthenticated %s %s status = %d, want 401", ep.method, ep.path, rec.Code)
		}
		var errBody map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil || errBody["error"] != "unauthorized" {
			t.Fatalf("unexpected 401 body for %s %s: %s", ep.method, ep.path, rec.Body.String())
		}
	}
}

func TestAuthSessionTokenLifecyclePersistenceAndRevocation(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Date(2026, 12, 17, 6, 0, 0, 0, time.UTC)
	srv := newMeshTestServer(t, dataDir, &now, []net.IP{net.ParseIP("192.168.1.42")})
	h := srv.Handler()

	// 1. Create invite from loopback.
	invRec := doJSON(t, h, http.MethodPost, "/api/mesh/invites", nil)
	if invRec.Code != http.StatusCreated {
		t.Fatalf("create invite status = %d, body = %s", invRec.Code, invRec.Body.String())
	}
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)
	u, _ := url.Parse(invResp.Invite.URI)
	enrollToken := u.Query().Get("token")

	// 2. Join from non-loopback client (whitelisted route).
	remote := "192.168.1.99:55123"
	joinRec := doRemoteJSON(t, h, http.MethodPost, "/api/mesh/join", remote, "", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      enrollToken,
		"deviceName": "Jarvis iPhone",
		"os":         "ios",
		"arch":       "arm64",
		"peerId":     "ios_auth_01",
	})
	if joinRec.Code != http.StatusOK {
		t.Fatalf("remote join status = %d, body = %s", joinRec.Code, joinRec.Body.String())
	}
	if strings.Contains(joinRec.Body.String(), "sessionTokenHash") {
		t.Fatalf("POST /api/mesh/join leaked sessionTokenHash: %s", joinRec.Body.String())
	}

	var joinResp struct {
		Bootstrap MeshBootstrap `json:"bootstrap"`
	}
	if err := json.Unmarshal(joinRec.Body.Bytes(), &joinResp); err != nil {
		t.Fatalf("unmarshal join: %v", err)
	}
	sessionToken := joinResp.Bootstrap.SessionToken
	if len(sessionToken) != 64 {
		t.Fatalf("unexpected sessionToken: %q", sessionToken)
	}
	peerID := joinResp.Bootstrap.Peers[0].ID

	// 3. Verify mesh-peers.json stores SHA-256 hash and NOT plaintext token.
	rawPeersFile, err := os.ReadFile(filepath.Join(dataDir, meshPeersFilename))
	if err != nil {
		t.Fatalf("read mesh-peers.json: %v", err)
	}
	if strings.Contains(string(rawPeersFile), sessionToken) {
		t.Fatalf("mesh-peers.json must not store plaintext sessionToken")
	}
	wantHash := hashSessionToken(sessionToken)
	if !strings.Contains(string(rawPeersFile), wantHash) {
		t.Fatalf("mesh-peers.json missing expected sessionTokenHash %s", wantHash)
	}

	// 4. Verify non-loopback requests with wrong token fail (401), valid Bearer succeeds (200).
	badRec := doRemoteJSON(t, h, http.MethodGet, "/api/info", remote, strings.Repeat("a", 64), nil)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong bearer status = %d, want 401", badRec.Code)
	}

	okRec := doRemoteJSON(t, h, http.MethodGet, "/api/info", remote, sessionToken, nil)
	if okRec.Code != http.StatusOK {
		t.Fatalf("valid bearer GET /api/info status = %d, body = %s", okRec.Code, okRec.Body.String())
	}

	// Verify list endpoints never leak sessionTokenHash.
	for _, ep := range []string{"/api/mesh/peers", "/api/mesh/invites", "/api/bootstrap"} {
		rec := doRemoteJSON(t, h, http.MethodGet, ep, remote, sessionToken, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, body = %s", ep, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "sessionTokenHash") || strings.Contains(rec.Body.String(), wantHash) {
			t.Fatalf("GET %s leaked sessionTokenHash: %s", ep, rec.Body.String())
		}
	}

	// Query token is accepted on /ws/* (passes auth middleware, reaches WS upgrade check instead of 401)
	// but NOT on standard REST /api/info.
	wsQueryRec := doRemoteJSON(t, h, http.MethodGet, "/ws/desktop/v2?token="+sessionToken, remote, "", nil)
	if wsQueryRec.Code == http.StatusUnauthorized {
		t.Fatalf("WS with ?token= must pass auth middleware, got 401")
	}
	restQueryRec := doRemoteJSON(t, h, http.MethodGet, "/api/info?token="+sessionToken, remote, "", nil)
	if restQueryRec.Code != http.StatusUnauthorized {
		t.Fatalf("REST /api/info with ?token= must be rejected (401), got %d", restQueryRec.Code)
	}

	// 5. Reload Server from same dataDir: persisted sessionTokenHash remains valid.
	srvReloaded := newMeshTestServer(t, dataDir, &now, []net.IP{net.ParseIP("192.168.1.42")})
	reloadedRec := doRemoteJSON(t, srvReloaded.Handler(), http.MethodGet, "/api/info", remote, sessionToken, nil)
	if reloadedRec.Code != http.StatusOK {
		t.Fatalf("reloaded server valid bearer status = %d, want 200", reloadedRec.Code)
	}

	// 6. Revoke peer via DELETE /api/mesh/peers/{id} -> token immediately rejected (401).
	delRec := doJSON(t, srvReloaded.Handler(), http.MethodDelete, "/api/mesh/peers/"+peerID, nil)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE peer status = %d, body = %s", delRec.Code, delRec.Body.String())
	}
	afterRevokeRec := doRemoteJSON(t, srvReloaded.Handler(), http.MethodGet, "/api/info", remote, sessionToken, nil)
	if afterRevokeRec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token status = %d, want 401", afterRevokeRec.Code)
	}
}
