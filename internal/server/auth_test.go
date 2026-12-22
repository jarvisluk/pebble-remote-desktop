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
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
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
	req.Host = "127.0.0.1:7890"
	req.RemoteAddr = remoteAddr
	req.Header.Set("Content-Type", "application/json")
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestAuthMiddlewareLoopbackRequiresSessionTokenAndCookieBootstrap(t *testing.T) {
	uiFS := fstest.MapFS{
		"static/index.html": {Data: []byte("<html>ok</html>")},
	}
	srv := New(Config{
		Version:     "0.1.0",
		NodeID:      "node-auth",
		Hostname:    "mac-mini.local",
		DataDir:     t.TempDir(),
		UI:          uiFS,
		OwnerAuthFn: allowTestOwnerAuth,
	})
	h := srv.Handler()

	// CRIT-1: Unauthenticated loopback requests MUST be rejected with 401 (no unconditional bypass).
	for _, addr := range []string{"127.0.0.1:54321", "[::1]:54321"} {
		rec := doRemoteJSON(t, h, http.MethodGet, "/api/info", addr, "", nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated loopback %s GET /api/info status = %d, want 401", addr, rec.Code)
		}
	}

	// GET / from same-origin loopback mints HttpOnly; SameSite=Strict local session cookie.
	rootReq := httptest.NewRequest(http.MethodGet, "/", nil)
	rootReq.Host = "127.0.0.1:7890"
	rootReq.RemoteAddr = "127.0.0.1:54321"
	rootRec := httptest.NewRecorder()
	h.ServeHTTP(rootRec, rootReq)
	if rootRec.Code != http.StatusOK {
		t.Fatalf("loopback GET / status = %d, want 200", rootRec.Code)
	}
	var sessionCookie *http.Cookie
	for _, c := range rootRec.Result().Cookies() {
		if c.Name == localSessionCookieName {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil || len(sessionCookie.Value) != 64 {
		t.Fatalf("expected 64-char %s cookie, got %+v", localSessionCookieName, sessionCookie)
	}
	if !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie must be HttpOnly + SameSite=Strict, got %+v", sessionCookie)
	}

	// Authenticated loopback with the minted cookie succeeds.
	authedReq := httptest.NewRequest(http.MethodGet, "/api/info", nil)
	authedReq.Host = "127.0.0.1:7890"
	authedReq.RemoteAddr = "127.0.0.1:54321"
	authedReq.AddCookie(sessionCookie)
	authedRec := httptest.NewRecorder()
	h.ServeHTTP(authedRec, authedReq)
	if authedRec.Code != http.StatusOK {
		t.Fatalf("loopback cookie GET /api/info status = %d, want 200", authedRec.Code)
	}

	// Same cookie from non-loopback IP MUST be rejected (localSessionToken is loopback-only).
	remote := "192.168.1.88:41234"
	stolenCookieReq := httptest.NewRequest(http.MethodGet, "/api/info", nil)
	stolenCookieReq.Host = "192.168.1.42:7890"
	stolenCookieReq.RemoteAddr = remote
	stolenCookieReq.AddCookie(sessionCookie)
	stolenRec := httptest.NewRecorder()
	h.ServeHTTP(stolenRec, stolenCookieReq)
	if stolenRec.Code != http.StatusUnauthorized {
		t.Fatalf("remote with local cookie status = %d, want 401", stolenRec.Code)
	}

	// Non-loopback whitelisted endpoints succeed without token and do NOT receive local cookie.
	healthRec := doRemoteJSON(t, h, http.MethodGet, "/api/health", remote, "", nil)
	if healthRec.Code != http.StatusOK {
		t.Fatalf("remote GET /api/health status = %d, want 200", healthRec.Code)
	}

	staticRec := doRemoteJSON(t, h, http.MethodGet, "/", remote, "", nil)
	if staticRec.Code != http.StatusOK {
		t.Fatalf("remote GET / status = %d, want 200", staticRec.Code)
	}
	for _, c := range staticRec.Result().Cookies() {
		if c.Name == localSessionCookieName {
			t.Fatalf("remote GET / must NOT receive %s cookie", localSessionCookieName)
		}
	}

	// Protected API endpoints reject non-loopback (both LAN and public) requests without token with 401.
	for _, ep := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/info"},
		{http.MethodGet, "/api/settings"},
		{http.MethodGet, "/api/bootstrap"},
		{http.MethodGet, "/api/diagnostics"},
		{http.MethodGet, "/api/mesh/peers"},
		{http.MethodGet, "/api/mesh/join-requests"},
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

func TestLocalSessionTokenFilePersistenceAndSafeCleanup(t *testing.T) {
	dir := t.TempDir()
	srv1 := New(Config{
		Version:     "0.1.0",
		NodeID:      "node-token-1",
		Hostname:    "mac.local",
		DataDir:     dir,
		OwnerAuthFn: allowTestOwnerAuth,
	})
	tokenPath := filepath.Join(dir, localSessionTokenFileName)
	// Constructing a Server MUST NOT write local-session.token before the listener binds.
	if _, err := os.Stat(tokenPath); !os.IsNotExist(err) {
		t.Fatalf("expected %s to not exist before PublishLocalSessionToken, got err=%v", tokenPath, err)
	}
	if err := srv1.PublishLocalSessionToken(); err != nil {
		t.Fatalf("PublishLocalSessionToken: %v", err)
	}
	info, err := os.Stat(tokenPath)
	if err != nil {
		t.Fatalf("expected %s to exist after publish: %v", tokenPath, err)
	}
	if runtime.GOOS != "windows" {
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("token file mode = %o, want 0600", mode)
		}
	}
	raw, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatalf("read token file: %v", err)
	}
	fileToken := strings.TrimSpace(string(raw))
	if fileToken != srv1.LocalSessionToken() || len(fileToken) != 64 {
		t.Fatalf("token file mismatch: got %q, want %q", fileToken, srv1.LocalSessionToken())
	}

	// An unpublished secondary Server (e.g. a concurrent process that fails to bind :7890
	// or falls back to an ephemeral port) MUST NOT overwrite or remove the active daemon's token.
	srvUnpublished := New(Config{
		Version:     "0.1.0",
		NodeID:      "node-token-secondary",
		Hostname:    "mac.local",
		DataDir:     dir,
		OwnerAuthFn: allowTestOwnerAuth,
	})
	rawDuringSecondary, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatalf("read token file while secondary exists: %v", err)
	}
	if strings.TrimSpace(string(rawDuringSecondary)) != srv1.LocalSessionToken() {
		t.Fatalf("unpublished secondary overwrote token file: got %q, want %q", strings.TrimSpace(string(rawDuringSecondary)), srv1.LocalSessionToken())
	}
	srvUnpublished.Close()
	rawAfterSecondaryClose, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatalf("closing unpublished secondary removed active token file: %v", err)
	}
	if strings.TrimSpace(string(rawAfterSecondaryClose)) != srv1.LocalSessionToken() {
		t.Fatalf("token file changed after secondary close: got %q, want %q", strings.TrimSpace(string(rawAfterSecondaryClose)), srv1.LocalSessionToken())
	}

	// Loopback Bearer request with the persisted token succeeds.
	rec := doRemoteJSON(t, srv1.Handler(), http.MethodGet, "/api/info", "127.0.0.1:54321", fileToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("loopback bearer GET /api/info status = %d, want 200", rec.Code)
	}
	// Remote Bearer request with the local session token MUST still be rejected.
	remoteRec := doRemoteJSON(t, srv1.Handler(), http.MethodGet, "/api/info", "192.168.1.88:54321", fileToken, nil)
	if remoteRec.Code != http.StatusUnauthorized {
		t.Fatalf("remote bearer with local token status = %d, want 401", remoteRec.Code)
	}

	// A replacement server overwrites the token file upon publish; closing the older server MUST NOT delete the newer token.
	srv2 := New(Config{
		Version:     "0.1.0",
		NodeID:      "node-token-2",
		Hostname:    "mac.local",
		DataDir:     dir,
		OwnerAuthFn: allowTestOwnerAuth,
	})
	if err := srv2.PublishLocalSessionToken(); err != nil {
		t.Fatalf("srv2 PublishLocalSessionToken: %v", err)
	}
	srv1.Close()
	rawAfterOldClose, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatalf("closing old server should not remove newer token file: %v", err)
	}
	if strings.TrimSpace(string(rawAfterOldClose)) != srv2.LocalSessionToken() {
		t.Fatalf("token file after old close = %q, want %q", strings.TrimSpace(string(rawAfterOldClose)), srv2.LocalSessionToken())
	}

	// Closing the active server removes its own token file.
	srv2.Close()
	if _, err := os.Stat(tokenPath); !os.IsNotExist(err) {
		t.Fatalf("expected token file to be removed on active server close, got err=%v", err)
	}
}

func TestServerUpstreamPebble401NeverLeaksAsLocal401(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid agent-vault token"}`))
	}))
	defer upstream.Close()

	homeDir := t.TempDir()
	pebbleClient := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL: upstream.URL,
		HomeDir: homeDir,
		Token:   "stale-upstream-token",
	})

	srv := New(Config{
		Version:      "0.1.0",
		NodeID:       "node-upstream-401",
		Hostname:     "mac.local",
		DataDir:      t.TempDir(),
		OwnerAuthFn:  allowTestOwnerAuth,
		PebbleClient: pebbleClient,
	})
	defer srv.Close()

	hostH := hostTestHandler(srv)

	// 1. Remote desktop frame proxy: upstream 401 must map to 502/503, NEVER 401.
	frameRec := doRemoteJSON(t, hostH, http.MethodGet, "/api/desktop/frame?target=peer-remote-1", "127.0.0.1:54321", "", nil)
	if frameRec.Code == http.StatusUnauthorized {
		t.Fatalf("upstream 401 leaked as :7890 401 on /api/desktop/frame: body=%s", frameRec.Body.String())
	}
	if frameRec.Code != http.StatusBadGateway && frameRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("/api/desktop/frame status = %d, want 502/503 (body=%s)", frameRec.Code, frameRec.Body.String())
	}
	if !strings.Contains(frameRec.Body.String(), "upstream auth failed") {
		t.Fatalf("/api/desktop/frame body missing upstream auth failed: %s", frameRec.Body.String())
	}

	// 2. Desktop v2 files proxy: upstream 401 must map to 502 Bad Gateway, NEVER 401.
	filesRec := doRemoteJSON(t, hostH, http.MethodGet, "/api/desktop/v2/files?target=peer-remote-1", "127.0.0.1:54321", "", nil)
	if filesRec.Code == http.StatusUnauthorized {
		t.Fatalf("upstream 401 leaked as :7890 401 on /api/desktop/v2/files: body=%s", filesRec.Body.String())
	}
	if filesRec.Code != http.StatusBadGateway {
		t.Fatalf("/api/desktop/v2/files status = %d, want 502 (body=%s)", filesRec.Code, filesRec.Body.String())
	}

	// 3. Vault items: upstream 401 must NOT return 401 (should fall back locally).
	vaultRec := doRemoteJSON(t, hostH, http.MethodGet, "/api/vault/items", "127.0.0.1:54321", "", nil)
	if vaultRec.Code == http.StatusUnauthorized {
		t.Fatalf("upstream 401 leaked as :7890 401 on /api/vault/items: body=%s", vaultRec.Body.String())
	}
}

func TestAuthSessionTokenLifecyclePersistenceAndRevocation(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Date(2026, 12, 17, 6, 0, 0, 0, time.UTC)
	srv := newMeshTestServer(t, dataDir, &now, []net.IP{net.ParseIP("192.168.1.42")})
	h := srv.Handler()
	hostH := hostTestHandler(srv)

	// 1. Create invite from authenticated loopback host.
	invRec := doJSON(t, hostH, http.MethodPost, "/api/mesh/invites", nil)
	if invRec.Code != http.StatusCreated {
		t.Fatalf("create invite status = %d, body = %s", invRec.Code, invRec.Body.String())
	}
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)
	u, _ := url.Parse(invResp.Invite.URI)
	enrollToken := u.Query().Get("token")

	// 2. Join from non-loopback client -> 202 Accepted pending approval (NO sessionToken yet).
	remote := "192.168.1.99:55123"
	joinRec := doRemoteJSON(t, h, http.MethodPost, "/api/mesh/join", remote, "", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      enrollToken,
		"deviceName": "Jarvis iPhone",
		"os":         "ios",
		"arch":       "arm64",
		"peerId":     "ios_auth_01",
	})
	if joinRec.Code != http.StatusAccepted {
		t.Fatalf("remote join status = %d, want 202, body = %s", joinRec.Code, joinRec.Body.String())
	}
	if strings.Contains(joinRec.Body.String(), "sessionToken") {
		t.Fatalf("POST /api/mesh/join must not return sessionToken before host approval: %s", joinRec.Body.String())
	}
	var pendingResp struct {
		Status    string `json:"status"`
		RequestID string `json:"requestId"`
		SASCode   string `json:"sasCode"`
		PollNonce string `json:"pollNonce"`
	}
	if err := json.Unmarshal(joinRec.Body.Bytes(), &pendingResp); err != nil {
		t.Fatalf("unmarshal pending join: %v", err)
	}
	if pendingResp.Status != "pending" || pendingResp.RequestID == "" || len(pendingResp.SASCode) != 6 || len(pendingResp.PollNonce) != 64 {
		t.Fatalf("unexpected pending join response: %+v", pendingResp)
	}

	// 3. Host approves pending join request (with OS owner auth).
	approveRec := doJSON(t, hostH, http.MethodPost, "/api/mesh/join-requests/"+pendingResp.RequestID+"/approve", nil)
	if approveRec.Code != http.StatusOK {
		t.Fatalf("approve status = %d, body = %s", approveRec.Code, approveRec.Body.String())
	}

	// 4. Client polls with X-Pebble-Join-Nonce to receive bootstrap + sessionToken.
	pollReq := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/"+pendingResp.RequestID, nil)
	pollReq.RemoteAddr = remote
	pollReq.Header.Set(joinPollNonceHeader, pendingResp.PollNonce)
	pollRec := httptest.NewRecorder()
	h.ServeHTTP(pollRec, pollReq)
	if pollRec.Code != http.StatusOK {
		t.Fatalf("poll status = %d, body = %s", pollRec.Code, pollRec.Body.String())
	}
	if strings.Contains(pollRec.Body.String(), "sessionTokenHash") {
		t.Fatalf("poll leaked sessionTokenHash: %s", pollRec.Body.String())
	}
	var pollResp struct {
		Status    string        `json:"status"`
		Bootstrap MeshBootstrap `json:"bootstrap"`
	}
	if err := json.Unmarshal(pollRec.Body.Bytes(), &pollResp); err != nil {
		t.Fatalf("unmarshal poll: %v", err)
	}
	sessionToken := pollResp.Bootstrap.SessionToken
	if pollResp.Status != "approved" || len(sessionToken) != 64 {
		t.Fatalf("unexpected approved poll: %+v", pollResp)
	}
	peerID := pollResp.Bootstrap.Peers[0].ID

	// 5. Verify mesh-peers.json stores SHA-256 hash and NOT plaintext token.
	if err := srv.FlushPeers(); err != nil {
		t.Fatalf("FlushPeers: %v", err)
	}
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

	// 6. Verify non-loopback requests without token or with wrong token fail (401), valid Bearer succeeds (200).
	noTokRec := doRemoteJSON(t, h, http.MethodGet, "/api/info", remote, "", nil)
	if noTokRec.Code != http.StatusUnauthorized {
		t.Fatalf("remote without token status = %d, want 401", noTokRec.Code)
	}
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
	// but NOT on standard REST /api/info even when a spoofed `Upgrade: websocket` header is sent.
	wsQueryRec := doRemoteJSON(t, h, http.MethodGet, "/ws/desktop/v2?token="+sessionToken, remote, "", nil)
	if wsQueryRec.Code == http.StatusUnauthorized {
		t.Fatalf("WS with ?token= must pass auth middleware, got 401")
	}
	restQueryRec := doRemoteJSON(t, h, http.MethodGet, "/api/info?token="+sessionToken, remote, "", nil)
	if restQueryRec.Code != http.StatusUnauthorized {
		t.Fatalf("REST /api/info with ?token= must be rejected (401), got %d", restQueryRec.Code)
	}
	spoofUpgradeReq := httptest.NewRequest(http.MethodGet, "/api/info?token="+sessionToken, nil)
	spoofUpgradeReq.RemoteAddr = remote
	spoofUpgradeReq.Header.Set("Upgrade", "websocket")
	spoofUpgradeRec := httptest.NewRecorder()
	h.ServeHTTP(spoofUpgradeRec, spoofUpgradeReq)
	if spoofUpgradeRec.Code != http.StatusUnauthorized {
		t.Fatalf("REST /api/info with ?token= and spoofed Upgrade: websocket must be rejected (401), got %d", spoofUpgradeRec.Code)
	}

	// 7. Reload Server from same dataDir: persisted sessionTokenHash remains valid.
	srvReloaded := newMeshTestServer(t, dataDir, &now, []net.IP{net.ParseIP("192.168.1.42")})
	reloadedRec := doRemoteJSON(t, srvReloaded.Handler(), http.MethodGet, "/api/info", remote, sessionToken, nil)
	if reloadedRec.Code != http.StatusOK {
		t.Fatalf("reloaded server valid bearer status = %d, want 200", reloadedRec.Code)
	}

	// 8. Revoke peer via DELETE /api/mesh/peers/{id} -> token immediately rejected (401).
	delRec := doJSON(t, hostTestHandler(srvReloaded), http.MethodDelete, "/api/mesh/peers/"+peerID, nil)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE peer status = %d, body = %s", delRec.Code, delRec.Body.String())
	}
	afterRevokeRec := doRemoteJSON(t, srvReloaded.Handler(), http.MethodGet, "/api/info", remote, sessionToken, nil)
	if afterRevokeRec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token status = %d, want 401", afterRevokeRec.Code)
	}
}

func TestMeshLANJoinRequiresPrivateLANAndHostApproval(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Date(2026, 4, 17, 14, 0, 0, 0, time.UTC)
	srv := newMeshTestServer(t, dataDir, &now, []net.IP{net.ParseIP("192.168.1.42")})
	h := srv.Handler()
	hostH := hostTestHandler(srv)

	// 1. Public internet caller MUST be rejected with 403 lan_only.
	pubRec := doRemoteJSON(t, h, http.MethodPost, "/api/mesh/lan-join", "203.0.113.55:41234", "", map[string]any{
		"deviceName": "Public Attacker",
		"os":         "macos",
		"arch":       "arm64",
	})
	if pubRec.Code != http.StatusForbidden {
		t.Fatalf("public /api/mesh/lan-join status = %d, want 403, body = %s", pubRec.Code, pubRec.Body.String())
	}

	// 2. Private LAN caller gets 202 pending with 6-digit SAS code and pollNonce, NEVER a sessionToken before approval.
	lanRemote := "192.168.1.99:54321"
	lanRec := doRemoteJSON(t, h, http.MethodPost, "/api/mesh/lan-join", lanRemote, "", map[string]any{
		"deviceName": "MacBook Pro",
		"os":         "macos",
		"arch":       "arm64",
		"peerId":     "lan-peer-macbook",
	})
	if lanRec.Code != http.StatusAccepted {
		t.Fatalf("private LAN /api/mesh/lan-join status = %d, want 202, body = %s", lanRec.Code, lanRec.Body.String())
	}
	if strings.Contains(lanRec.Body.String(), "sessionToken") {
		t.Fatalf("POST /api/mesh/lan-join must not return sessionToken before host approval: %s", lanRec.Body.String())
	}
	var pendingResp struct {
		Status    string `json:"status"`
		RequestID string `json:"requestId"`
		SASCode   string `json:"sasCode"`
		PollNonce string `json:"pollNonce"`
	}
	if err := json.Unmarshal(lanRec.Body.Bytes(), &pendingResp); err != nil {
		t.Fatalf("decode lan-join pending response: %v", err)
	}
	if pendingResp.Status != "pending" || pendingResp.RequestID == "" || len(pendingResp.SASCode) != 6 || len(pendingResp.PollNonce) != 64 {
		t.Fatalf("unexpected lan-join pending response: %+v", pendingResp)
	}

	// 3. Host approves (triggers mandatory host OS owner auth hook).
	approveRec := doJSON(t, hostH, http.MethodPost, "/api/mesh/join-requests/"+pendingResp.RequestID+"/approve", nil)
	if approveRec.Code != http.StatusOK {
		t.Fatalf("approve lan-join status = %d, body = %s", approveRec.Code, approveRec.Body.String())
	}

	// 4. Client polls with X-Pebble-Join-Nonce and receives sessionToken.
	pollReq := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/"+pendingResp.RequestID, nil)
	pollReq.RemoteAddr = lanRemote
	pollReq.Header.Set("X-Pebble-Join-Nonce", pendingResp.PollNonce)
	pollRec := httptest.NewRecorder()
	h.ServeHTTP(pollRec, pollReq)
	if pollRec.Code != http.StatusOK {
		t.Fatalf("poll approved lan-join status = %d, body = %s", pollRec.Code, pollRec.Body.String())
	}
	var approvedResp struct {
		Status    string `json:"status"`
		Bootstrap struct {
			SessionToken string `json:"sessionToken"`
		} `json:"bootstrap"`
	}
	if err := json.Unmarshal(pollRec.Body.Bytes(), &approvedResp); err != nil {
		t.Fatalf("decode approved lan-join response: %v", err)
	}
	if approvedResp.Status != "approved" || approvedResp.Bootstrap.SessionToken == "" {
		t.Fatalf("expected approved bootstrap with sessionToken, got %+v", approvedResp)
	}

	// 5. Issued sessionToken authenticates /api/info.
	infoRec := doRemoteJSON(t, h, http.MethodGet, "/api/info", lanRemote, approvedResp.Bootstrap.SessionToken, nil)
	if infoRec.Code != http.StatusOK {
		t.Fatalf("GET /api/info with LAN-paired token status = %d, want 200", infoRec.Code)
	}
}
