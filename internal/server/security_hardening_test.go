package server

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-kit/vault"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func TestWebSocketCSWSHCheckOrigin(t *testing.T) {
	srv := New(Config{
		Version:     "0.1.0",
		NodeID:      "node-cswsh",
		Hostname:    "mac-mini.local",
		DataDir:     t.TempDir(),
		OwnerAuthFn: allowTestOwnerAuth,
		PermissionsFn: func(context.Context) PermissionsSummary {
			return PermissionsSummary{ScreenRecording: true, Accessibility: true}
		},
		DisplaysFn: func(context.Context) []DisplayInfo {
			return []DisplayInfo{{ID: "main", Name: "Primary", Width: 1920, Height: 1080, Primary: true}}
		},
	})
	defer srv.Close()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/desktop/control"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Cross-origin WebSocket upgrade MUST be rejected even with a valid token.
	for _, badOrigin := range []string{
		"https://evil.example.com",
		"http://192.168.1.50:7890",
		"http://localhost:3000",
	} {
		hdr := http.Header{}
		hdr.Set("Authorization", "Bearer "+srv.LocalSessionToken())
		hdr.Set("Origin", badOrigin)
		conn, resp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: hdr})
		if err == nil {
			_ = conn.CloseNow()
			t.Fatalf("expected cross-origin WS dial with Origin=%q to fail", badOrigin)
		}
		if resp != nil && resp.StatusCode != http.StatusForbidden {
			t.Fatalf("cross-origin WS dial Origin=%q status = %d, want 403", badOrigin, resp.StatusCode)
		}
	}

	// Exact same-origin WebSocket upgrade succeeds.
	sameHdr := http.Header{}
	sameHdr.Set("Authorization", "Bearer "+srv.LocalSessionToken())
	sameHdr.Set("Origin", ts.URL)
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: sameHdr})
	if err != nil {
		t.Fatalf("same-origin WS dial failed: %v", err)
	}
	_ = conn.Close(websocket.StatusNormalClosure, "done")

	// Native client (empty Origin) WebSocket upgrade succeeds.
	nativeHdr := http.Header{}
	nativeHdr.Set("Authorization", "Bearer "+srv.LocalSessionToken())
	conn2, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: nativeHdr})
	if err != nil {
		t.Fatalf("native WS dial (empty origin) failed: %v", err)
	}
	_ = conn2.Close(websocket.StatusNormalClosure, "done")
}

func TestMeshJoinRateLimitHostApprovalOwnerAuthRejectAndExpiry(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	var ownerAuthErr atomic.Pointer[error]
	srv := newMeshTestServer(t, t.TempDir(), &now, []net.IP{net.ParseIP("192.168.1.42")})
	srv.ownerAuthFn = func(_ context.Context, _ string) error {
		if p := ownerAuthErr.Load(); p != nil {
			return *p
		}
		return nil
	}
	h := srv.Handler()
	hostH := hostTestHandler(srv)

	// 1. Per-IP rate limit: 10 attempts allowed, 11th returns 429 Too Many Requests.
	rateIP := "192.168.1.200:50000"
	for i := 0; i < joinRateLimitMaxAttempts; i++ {
		rec := doRemoteJSON(t, h, http.MethodPost, "/api/mesh/join", rateIP, "", map[string]any{
			"token": strings.Repeat("f", 64),
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401", i+1, rec.Code)
		}
	}
	rec429 := doRemoteJSON(t, h, http.MethodPost, "/api/mesh/join", rateIP, "", map[string]any{
		"token": strings.Repeat("f", 64),
	})
	if rec429.Code != http.StatusTooManyRequests {
		t.Fatalf("11th attempt status = %d, want 429, body = %s", rec429.Code, rec429.Body.String())
	}

	// Advance clock past window -> rate limit resets.
	now = now.Add(joinRateLimitWindow + time.Second)

	// 2. Create single-use invite, submit join -> 202 pending.
	invRec := doJSON(t, hostH, http.MethodPost, "/api/mesh/invites", map[string]any{"maxUses": 3, "ttlSeconds": 300})
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)
	u, _ := url.Parse(invResp.Invite.URI)
	enrollToken := u.Query().Get("token")

	joinRec := doRemoteJSON(t, h, http.MethodPost, "/api/mesh/join", "192.168.1.201:51000", "", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      enrollToken,
		"deviceName": "Pixel 9 Pro",
		"os":         "android",
		"arch":       "arm64",
		"peerId":     "android_pixel_01",
	})
	if joinRec.Code != http.StatusAccepted {
		t.Fatalf("join status = %d, want 202", joinRec.Code)
	}
	var p1 pendingJoinPayload
	_ = json.Unmarshal(joinRec.Body.Bytes(), &p1)

	// Poll without nonce -> 401; wrong nonce -> 401; valid nonce -> 200 pending.
	noNonceReq := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/"+p1.RequestID, nil)
	noNonceReq.RemoteAddr = "192.168.1.201:51000"
	noNonceRec := httptest.NewRecorder()
	h.ServeHTTP(noNonceRec, noNonceReq)
	if noNonceRec.Code != http.StatusUnauthorized {
		t.Fatalf("poll without nonce status = %d, want 401", noNonceRec.Code)
	}

	badNonceReq := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/"+p1.RequestID, nil)
	badNonceReq.RemoteAddr = "192.168.1.201:51000"
	badNonceReq.Header.Set(joinPollNonceHeader, strings.Repeat("b", 64))
	badNonceRec := httptest.NewRecorder()
	h.ServeHTTP(badNonceRec, badNonceReq)
	if badNonceRec.Code != http.StatusUnauthorized {
		t.Fatalf("poll with wrong nonce status = %d, want 401", badNonceRec.Code)
	}

	// Host lists pending join requests -> contains p1 without leaking pollNonce.
	listPendingRec := doJSON(t, hostH, http.MethodGet, "/api/mesh/join-requests", nil)
	if listPendingRec.Code != http.StatusOK || !strings.Contains(listPendingRec.Body.String(), p1.RequestID) {
		t.Fatalf("GET /api/mesh/join-requests failed: %d %s", listPendingRec.Code, listPendingRec.Body.String())
	}
	if strings.Contains(listPendingRec.Body.String(), p1.PollNonce) {
		t.Fatalf("GET /api/mesh/join-requests must not leak pollNonce")
	}

	// Approve fails with 403 when OS owner auth is cancelled, and leaves request pending.
	cancelErr := ErrOwnerAuthCancelled
	ownerAuthErr.Store(&cancelErr)
	failApprove := doJSON(t, hostH, http.MethodPost, "/api/mesh/join-requests/"+p1.RequestID+"/approve", nil)
	if failApprove.Code != http.StatusForbidden {
		t.Fatalf("approve with cancelled owner auth status = %d, want 403", failApprove.Code)
	}

	// Now owner auth succeeds -> approve returns 200.
	ownerAuthErr.Store(nil)
	okApprove := doJSON(t, hostH, http.MethodPost, "/api/mesh/join-requests/"+p1.RequestID+"/approve", nil)
	if okApprove.Code != http.StatusOK {
		t.Fatalf("approve status = %d, body = %s", okApprove.Code, okApprove.Body.String())
	}

	// First client poll returns approved + bootstrap; second poll returns 410 Gone (single-claim).
	pollReq := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/"+p1.RequestID, nil)
	pollReq.RemoteAddr = "192.168.1.201:51000"
	pollReq.Header.Set(joinPollNonceHeader, p1.PollNonce)
	pollRec := httptest.NewRecorder()
	h.ServeHTTP(pollRec, pollReq)
	if pollRec.Code != http.StatusOK {
		t.Fatalf("approved poll status = %d, body = %s", pollRec.Code, pollRec.Body.String())
	}
	var pollResp struct {
		Status    string        `json:"status"`
		Bootstrap MeshBootstrap `json:"bootstrap"`
	}
	_ = json.Unmarshal(pollRec.Body.Bytes(), &pollResp)
	peerToken := pollResp.Bootstrap.SessionToken

	pollRec2 := httptest.NewRecorder()
	h.ServeHTTP(pollRec2, pollReq.Clone(context.Background()))
	if pollRec2.Code != http.StatusGone {
		t.Fatalf("second poll after claim status = %d, want 410", pollRec2.Code)
	}

	// Paired peer MUST NOT access host-only GET /api/mesh/join-requests (403).
	peerListReq := doRemoteJSON(t, h, http.MethodGet, "/api/mesh/join-requests", "192.168.1.201:51000", peerToken, nil)
	if peerListReq.Code != http.StatusForbidden {
		t.Fatalf("paired peer GET /api/mesh/join-requests status = %d, want 403", peerListReq.Code)
	}

	// 3. Reject flow
	joinRec2 := doRemoteJSON(t, h, http.MethodPost, "/api/mesh/join", "192.168.1.202:51000", "", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      enrollToken,
		"deviceName": "Unknown Phone",
		"peerId":     "unknown_02",
	})
	var p2 pendingJoinPayload
	_ = json.Unmarshal(joinRec2.Body.Bytes(), &p2)

	rejRec := doJSON(t, hostH, http.MethodPost, "/api/mesh/join-requests/"+p2.RequestID+"/reject", nil)
	if rejRec.Code != http.StatusOK {
		t.Fatalf("reject status = %d, body = %s", rejRec.Code, rejRec.Body.String())
	}
	pollRejReq := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/"+p2.RequestID, nil)
	pollRejReq.RemoteAddr = "192.168.1.202:51000"
	pollRejReq.Header.Set(joinPollNonceHeader, p2.PollNonce)
	pollRejRec := httptest.NewRecorder()
	h.ServeHTTP(pollRejRec, pollRejReq)
	if pollRejRec.Code != http.StatusOK || !strings.Contains(pollRejRec.Body.String(), `"rejected"`) {
		t.Fatalf("poll rejected = %d %s", pollRejRec.Code, pollRejRec.Body.String())
	}

	// 4. Expiry flow (90s TTL)
	joinRec3 := doRemoteJSON(t, h, http.MethodPost, "/api/mesh/join", "192.168.1.203:51000", "", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      enrollToken,
		"deviceName": "Slow Phone",
		"peerId":     "slow_03",
	})
	var p3 pendingJoinPayload
	_ = json.Unmarshal(joinRec3.Body.Bytes(), &p3)

	now = now.Add(pendingJoinRequestTTL + time.Second)
	pollExpReq := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/"+p3.RequestID, nil)
	pollExpReq.RemoteAddr = "192.168.1.203:51000"
	pollExpReq.Header.Set(joinPollNonceHeader, p3.PollNonce)
	pollExpRec := httptest.NewRecorder()
	h.ServeHTTP(pollExpRec, pollExpReq)
	if pollExpRec.Code != http.StatusOK || !strings.Contains(pollExpRec.Body.String(), `"expired"`) {
		t.Fatalf("poll expired = %d %s", pollExpRec.Code, pollExpRec.Body.String())
	}

	// 5. LOW-2: Read-only GET /api/mesh/invites and GET /api/mesh/peers must NOT emit SSE events.
	ch, unsub := srv.events.subscribe()
	defer unsub()
	_ = doJSON(t, hostH, http.MethodGet, "/api/mesh/invites", nil)
	_ = doJSON(t, hostH, http.MethodGet, "/api/mesh/peers", nil)
	select {
	case ev := <-ch:
		t.Fatalf("read-only GET emitted unexpected SSE event %q: %s", ev.Event, string(ev.Data))
	default:
	}
}

func TestPeerPolicyEnforcementAllowViewAndControl(t *testing.T) {
	now := time.Date(2026, 12, 17, 11, 0, 0, 0, time.UTC)
	srv := newMeshTestServer(t, t.TempDir(), &now, []net.IP{net.ParseIP("192.168.1.42")})
	srv.frameFn = func(_ context.Context, _ string, _, _ int) (string, error) {
		return base64.StdEncoding.EncodeToString([]byte{0xFF, 0xD8, 0xFF, 0xD9}), nil
	}
	srv.sendInputFn = func(_ context.Context, _ desktop.UnifiedInput) error { return nil }
	h := srv.Handler()
	hostH := hostTestHandler(srv)

	// Pair a remote peer.
	invRec := doJSON(t, hostH, http.MethodPost, "/api/mesh/invites", nil)
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)
	u, _ := url.Parse(invResp.Invite.URI)
	bs := completeApprovedJoin(t, srv, "192.168.1.77:5555", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      u.Query().Get("token"),
		"deviceName": "Remote iPad",
		"peerId":     "ipad_policy_01",
	})
	peerToken := bs.SessionToken
	remote := "192.168.1.77:5555"

	// Disable AllowPeerView -> peer blocked with 403 on frame/displays/video/audio; host still allowed.
	patchView := doJSON(t, hostH, http.MethodPatch, "/api/settings", map[string]any{"allowPeerView": false})
	if patchView.Code != http.StatusOK {
		t.Fatalf("patch allowPeerView failed: %d", patchView.Code)
	}
	for _, path := range []string{"/api/desktop/frame", "/api/desktop/displays", "/ws/desktop/v2", "/ws/desktop/audio"} {
		rec := doRemoteJSON(t, h, http.MethodGet, path, remote, peerToken, nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("AllowPeerView=false peer GET %s status = %d, want 403", path, rec.Code)
		}
	}
	hostFrame := doJSON(t, hostH, http.MethodGet, "/api/desktop/frame", nil)
	if hostFrame.Code != http.StatusOK {
		t.Fatalf("host GET /api/desktop/frame status = %d, want 200", hostFrame.Code)
	}

	// Disable AllowPeerControl -> peer blocked with 403 on input/control/file-upload; host still allowed.
	patchCtrl := doJSON(t, hostH, http.MethodPatch, "/api/settings", map[string]any{"allowPeerControl": false})
	if patchCtrl.Code != http.StatusOK {
		t.Fatalf("patch allowPeerControl failed: %d", patchCtrl.Code)
	}
	inpRec := doRemoteJSON(t, h, http.MethodPost, "/api/desktop/input", remote, peerToken, map[string]any{"kind": "key_tap", "key": "a"})
	if inpRec.Code != http.StatusForbidden {
		t.Fatalf("AllowPeerControl=false peer POST /api/desktop/input status = %d, want 403", inpRec.Code)
	}
	ctrlWS := doRemoteJSON(t, h, http.MethodGet, "/ws/desktop/control", remote, peerToken, nil)
	if ctrlWS.Code != http.StatusForbidden {
		t.Fatalf("AllowPeerControl=false peer GET /ws/desktop/control status = %d, want 403", ctrlWS.Code)
	}
	fileUpload := doRemoteJSON(t, h, http.MethodPost, "/api/desktop/v2/files/upload", remote, peerToken, map[string]any{})
	if fileUpload.Code != http.StatusForbidden {
		t.Fatalf("AllowPeerControl=false peer POST /api/desktop/v2/files/upload status = %d, want 403", fileUpload.Code)
	}
	hostInp := doJSON(t, hostH, http.MethodPost, "/api/desktop/input", map[string]any{"kind": "key_tap", "key": "a"})
	if hostInp.Code != http.StatusOK {
		t.Fatalf("host POST /api/desktop/input status = %d, want 200", hostInp.Code)
	}
}

func TestAutofillPolicyEnforcementAndOwnerAuth(t *testing.T) {
	prober := &testProber{
		focuses: []autofill.FocusContext{{
			TargetNodeID:  "test-node",
			App:           "loginwindow",
			IsSecureField: true,
			ProbedAt:      time.Now().UTC(),
		}},
	}
	injector := &testInjector{}
	srv, cleanup := newTestServer(t, prober, injector)
	defer cleanup()

	var authErr atomic.Pointer[error]
	srv.ownerAuthFn = func(_ context.Context, _ string) error {
		if p := authErr.Load(); p != nil {
			return *p
		}
		return nil
	}
	hostH := hostTestHandler(srv)

	// HIGH-3: Client attempting requireSecureField=false MUST be rejected with 403.
	bypassRec := doJSON(t, hostH, http.MethodPost, "/api/autofill/execute", map[string]any{
		"challengeId":        "ch_1",
		"nonce":              "n_1",
		"itemId":             "item_1",
		"mode":               "password_only",
		"confirmedBy":        "user:jarvis",
		"requireSecureField": false,
	})
	if bypassRec.Code != http.StatusForbidden {
		t.Fatalf("requireSecureField=false status = %d, want 403, body = %s", bypassRec.Code, bypassRec.Body.String())
	}

	// HIGH-3: RequireBiometricAutofill=true enforces verifyHostOwnerAuth server-side.
	denied := errors.New("biometric denied")
	authErr.Store(&denied)
	bioRec := doJSON(t, hostH, http.MethodPost, "/api/autofill/execute", map[string]any{
		"challengeId": "ch_1",
		"nonce":       "n_1",
		"itemId":      "item_1",
		"mode":        "password_only",
		"confirmedBy": "user:jarvis",
	})
	if bioRec.Code != http.StatusForbidden {
		t.Fatalf("autofill with denied owner auth status = %d, want 403", bioRec.Code)
	}

	// POST /api/vault/export also enforces verifyHostOwnerAuth.
	expRec := doJSON(t, hostH, http.MethodPost, "/api/vault/export", map[string]any{"format": "pebble-vault"})
	if expRec.Code != http.StatusForbidden {
		t.Fatalf("vault export with denied owner auth status = %d, want 403", expRec.Code)
	}

	// P0-4: /reveal, /totp, /otp, and /passkey/assert enforce verifyHostOwnerAuth.
	revRec := doJSON(t, hostH, http.MethodPost, "/api/vault/items/item_1/reveal", nil)
	if revRec.Code != http.StatusForbidden {
		t.Fatalf("vault reveal with denied owner auth status = %d, want 403", revRec.Code)
	}
	totpRec := doJSON(t, hostH, http.MethodGet, "/api/vault/items/item_1/totp", nil)
	if totpRec.Code != http.StatusForbidden {
		t.Fatalf("vault totp with denied owner auth status = %d, want 403", totpRec.Code)
	}
	otpRec := doJSON(t, hostH, http.MethodPost, "/api/vault/otp", map[string]any{"itemId": "item_1"})
	if otpRec.Code != http.StatusForbidden {
		t.Fatalf("vault otp with denied owner auth status = %d, want 403", otpRec.Code)
	}
	pkRec := doJSON(t, hostH, http.MethodPost, "/api/vault/passkey/assert", map[string]any{"rpId": "example.com"})
	if pkRec.Code != http.StatusForbidden {
		t.Fatalf("vault passkey assert with denied owner auth status = %d, want 403", pkRec.Code)
	}
}

func TestAutofillExecuteEnforcesPolicyBeforeProxyAndOwnerAuthTokenReuse(t *testing.T) {
	var proxyCalled atomic.Int32
	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/events" {
			http.NotFound(w, r)
			return
		}
		proxyCalled.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"success": true}})
	}))
	defer mockDaemon.Close()

	var authCalls atomic.Int32
	var denyAuth atomic.Bool
	denyAuth.Store(true)

	pebbleClient := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL:    mockDaemon.URL,
		Token:      "test-token",
		HTTPClient: mockDaemon.Client(),
	})
	srv, cleanup := newVaultTestServerWithPebble(t, pebbleClient)
	defer cleanup()
	srv.ownerAuthFn = func(_ context.Context, _ string) error {
		authCalls.Add(1)
		if denyAuth.Load() {
			return ErrOwnerAuthFailed
		}
		return nil
	}
	hostH := hostTestHandler(srv)

	// P0-3: requireSecureField=false MUST be rejected BEFORE proxying to linked daemon.
	bypassRec := doJSON(t, hostH, http.MethodPost, "/api/autofill/execute", map[string]any{
		"challengeId":        "ch_1",
		"nonce":              "n_1",
		"itemId":             "item_1",
		"mode":               "password_only",
		"confirmedBy":        "user:jarvis",
		"requireSecureField": false,
	})
	if bypassRec.Code != http.StatusForbidden {
		t.Fatalf("requireSecureField=false with linked daemon status = %d, want 403", bypassRec.Code)
	}
	if proxyCalled.Load() != 0 {
		t.Fatalf("expected proxy NOT to be called when requireSecureField=false, got %d calls", proxyCalled.Load())
	}

	// P0-3: RequireBiometricAutofill=true MUST be enforced BEFORE proxying to linked daemon.
	bioRec := doJSON(t, hostH, http.MethodPost, "/api/autofill/execute", map[string]any{
		"challengeId": "ch_1",
		"nonce":       "n_1",
		"itemId":      "item_1",
		"mode":        "password_only",
		"confirmedBy": "user:jarvis",
	})
	if bioRec.Code != http.StatusForbidden {
		t.Fatalf("denied owner auth with linked daemon status = %d, want 403", bioRec.Code)
	}
	if proxyCalled.Load() != 0 {
		t.Fatalf("expected proxy NOT to be called when owner auth denied, got %d calls", proxyCalled.Load())
	}

	// When owner auth succeeds, request is proxied cleanly with intact JSON body.
	denyAuth.Store(false)
	okRec := doJSON(t, hostH, http.MethodPost, "/api/autofill/execute", map[string]any{
		"challengeId": "ch_1",
		"nonce":       "n_1",
		"itemId":      "item_1",
		"mode":        "password_only",
		"confirmedBy": "user:jarvis",
	})
	if okRec.Code != http.StatusOK || proxyCalled.Load() != 1 {
		t.Fatalf("expected proxied autofill execute 200 (proxyCalls=%d), got %d body=%s", proxyCalled.Load(), okRec.Code, okRec.Body.String())
	}

	// P0-4 & P1-8: Verify cached owner auth token avoids repeated Touch ID prompts on /reveal, /totp, /otp.
	srv.pebbleClient = nil
	authCalls.Store(0)
	pw := "secret-123"
	totp := "JBSWY3DPEHPK3PXP"
	created, err := srv.vault.UpsertItem(vault.UpsertInput{
		Kind:       vault.KindWebsiteLogin,
		Title:      "CachedAuthTest",
		URL:        "https://example.com",
		Username:   "alice",
		Password:   &pw,
		TOTPSecret: &totp,
	})
	if err != nil {
		t.Fatalf("UpsertItem: %v", err)
	}

	rec1 := doJSON(t, hostH, http.MethodPost, "/api/vault/items/"+created.ID+"/reveal", nil)
	if rec1.Code != http.StatusOK {
		t.Fatalf("reveal 1 status = %d, body = %s", rec1.Code, rec1.Body.String())
	}
	tok := rec1.Header().Get(ownerAuthTokenHeader)
	if tok == "" {
		t.Fatalf("expected %s header to be issued", ownerAuthTokenHeader)
	}
	if authCalls.Load() != 1 {
		t.Fatalf("expected 1 owner auth call, got %d", authCalls.Load())
	}

	req2 := httptest.NewRequest(http.MethodGet, "/api/vault/items/"+created.ID+"/totp", nil)
	req2.RemoteAddr = "127.0.0.1:12345"
	req2.Header.Set("Authorization", "Bearer "+srv.LocalSessionToken())
	req2.Header.Set(ownerAuthTokenHeader, tok)
	rec2 := httptest.NewRecorder()
	hostH.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("totp with cached token status = %d, body = %s", rec2.Code, rec2.Body.String())
	}
	if authCalls.Load() != 1 {
		t.Fatalf("expected cached token to skip re-prompting ownerAuthFn, got %d calls", authCalls.Load())
	}

	req3 := httptest.NewRequest(http.MethodPost, "/api/vault/otp", strings.NewReader(`{"itemId":"`+created.ID+`"}`))
	req3.RemoteAddr = "127.0.0.1:12345"
	req3.Header.Set("Authorization", "Bearer "+srv.LocalSessionToken())
	req3.Header.Set("Content-Type", "application/json")
	req3.Header.Set(ownerAuthTokenHeader, tok)
	rec3 := httptest.NewRecorder()
	hostH.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK || !strings.Contains(rec3.Body.String(), `"code"`) {
		t.Fatalf("POST /api/vault/otp status = %d, body = %s", rec3.Code, rec3.Body.String())
	}
}

func TestLiveSessionRevocationOnPeerDelete(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	srv := newMeshTestServer(t, t.TempDir(), &now, []net.IP{net.ParseIP("192.168.1.42")})
	srv.sseHeartbeatInterval = 10 * time.Second
	srv.permissionsFn = func(context.Context) PermissionsSummary {
		return PermissionsSummary{ScreenRecording: true, Accessibility: true}
	}
	srv.displaysFn = func(context.Context) []DisplayInfo {
		return []DisplayInfo{{ID: "main", Name: "Primary", Width: 1920, Height: 1080, Primary: true}}
	}

	defer srv.Close()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	hostH := hostTestHandler(srv)

	// Pair a peer.
	invRec := doJSON(t, hostH, http.MethodPost, "/api/mesh/invites", nil)
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)
	u, _ := url.Parse(invResp.Invite.URI)
	bs := completeApprovedJoin(t, srv, "192.168.1.88:5555", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      u.Query().Get("token"),
		"deviceName": "Revoke Test Phone",
		"peerId":     "revoke_peer_01",
	})
	peerToken := bs.SessionToken
	peerID := bs.Peers[0].ID

	// 1. Open live SSE stream as the paired peer.
	sseCtx, sseCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/api/events", nil)
	sseReq.Header.Set("Authorization", "Bearer "+peerToken)
	sseResp, err := ts.Client().Do(sseReq)
	if err != nil {
		t.Fatalf("SSE connect failed: %v", err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d, want 200", sseResp.StatusCode)
	}
	sseReader := bufio.NewReader(sseResp.Body)
	if _, err := sseReader.ReadString('\n'); err != nil {
		t.Fatalf("failed reading initial SSE comment: %v", err)
	}

	sseClosed := make(chan struct{})
	go func() {
		defer close(sseClosed)
		for {
			if _, readErr := sseReader.ReadString('\n'); readErr != nil {
				return
			}
		}
	}()

	// 2. Open live Control WebSocket as the paired peer.
	wsCtx, wsCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer wsCancel()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/desktop/control"
	wsHdr := http.Header{}
	wsHdr.Set("Authorization", "Bearer "+peerToken)
	wsConn, _, err := websocket.Dial(wsCtx, wsURL, &websocket.DialOptions{HTTPHeader: wsHdr})
	if err != nil {
		t.Fatalf("WS connect failed: %v", err)
	}
	defer wsConn.CloseNow()

	wsClosed := make(chan struct{})
	go func() {
		defer close(wsClosed)
		for {
			if _, _, readErr := wsConn.Read(wsCtx); readErr != nil {
				return
			}
		}
	}()

	// 3. Revoke peer with denied owner auth -> 403, sessions remain open.
	srv.ownerAuthFn = func(_ context.Context, _ string) error { return ErrOwnerAuthFailed }
	deniedDel := doJSON(t, hostH, http.MethodDelete, "/api/mesh/peers/"+peerID, nil)
	if deniedDel.Code != http.StatusForbidden {
		t.Fatalf("DELETE peer with denied owner auth status = %d, want 403", deniedDel.Code)
	}

	// 4. Revoke peer with approved owner auth -> 200, BOTH SSE and WS close immediately.
	srv.ownerAuthFn = allowTestOwnerAuth
	okDel := doJSON(t, hostH, http.MethodDelete, "/api/mesh/peers/"+peerID, nil)
	if okDel.Code != http.StatusOK {
		t.Fatalf("DELETE peer status = %d, body = %s", okDel.Code, okDel.Body.String())
	}

	select {
	case <-sseClosed:
	case <-time.After(2 * time.Second):
		t.Fatalf("expected live SSE stream to close immediately upon peer revocation")
	}

	select {
	case <-wsClosed:
	case <-time.After(2 * time.Second):
		t.Fatalf("expected live WebSocket to close immediately upon peer revocation")
	}
}
