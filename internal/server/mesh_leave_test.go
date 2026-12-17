package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func createInviteAndJoinPeer(t *testing.T, srv *Server, deviceName, peerID string) (inviteID, enrollToken, sessionToken string) {
	t.Helper()
	h := srv.Handler()
	hostH := hostTestHandler(srv)

	invReq := httptest.NewRequest(http.MethodPost, "/api/mesh/invites", bytes.NewBufferString(`{"ttlSeconds":600,"maxUses":5}`))
	invReq.RemoteAddr = "127.0.0.1:50001"
	invRec := httptest.NewRecorder()
	hostH.ServeHTTP(invRec, invReq)
	if invRec.Code != http.StatusCreated {
		t.Fatalf("create invite status=%d body=%s", invRec.Code, invRec.Body.String())
	}
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	if err := json.Unmarshal(invRec.Body.Bytes(), &invResp); err != nil {
		t.Fatalf("unmarshal invite: %v", err)
	}
	parsed, err := url.Parse(invResp.Invite.URI)
	if err != nil {
		t.Fatalf("parse invite uri: %v", err)
	}
	inviteID = invResp.Invite.ID
	enrollToken = parsed.Query().Get("token")

	joinBody, _ := json.Marshal(map[string]any{
		"inviteId":   inviteID,
		"token":      enrollToken,
		"deviceName": deviceName,
		"peerId":     peerID,
		"os":         "ios",
	})
	joinReq := httptest.NewRequest(http.MethodPost, "/api/mesh/join", bytes.NewReader(joinBody))
	joinReq.RemoteAddr = "192.168.1.50:50002"
	joinRec := httptest.NewRecorder()
	h.ServeHTTP(joinRec, joinReq)
	if joinRec.Code != http.StatusAccepted {
		t.Fatalf("join peer status=%d body=%s", joinRec.Code, joinRec.Body.String())
	}
	var pendingResp struct {
		RequestID string `json:"requestId"`
		PollNonce string `json:"pollNonce"`
	}
	if err := json.Unmarshal(joinRec.Body.Bytes(), &pendingResp); err != nil {
		t.Fatalf("unmarshal pending join: %v", err)
	}

	appReq := httptest.NewRequest(http.MethodPost, "/api/mesh/join-requests/"+pendingResp.RequestID+"/approve", nil)
	appReq.RemoteAddr = "127.0.0.1:50001"
	appRec := httptest.NewRecorder()
	hostH.ServeHTTP(appRec, appReq)
	if appRec.Code != http.StatusOK {
		t.Fatalf("approve peer status=%d body=%s", appRec.Code, appRec.Body.String())
	}

	pollReq := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/"+pendingResp.RequestID, nil)
	pollReq.RemoteAddr = "192.168.1.50:50002"
	pollReq.Header.Set(joinPollNonceHeader, pendingResp.PollNonce)
	pollRec := httptest.NewRecorder()
	h.ServeHTTP(pollRec, pollReq)
	if pollRec.Code != http.StatusOK {
		t.Fatalf("poll approved peer status=%d body=%s", pollRec.Code, pollRec.Body.String())
	}
	var joinResp struct {
		Bootstrap MeshBootstrap `json:"bootstrap"`
	}
	if err := json.Unmarshal(pollRec.Body.Bytes(), &joinResp); err != nil {
		t.Fatalf("unmarshal join: %v", err)
	}
	return inviteID, enrollToken, joinResp.Bootstrap.SessionToken
}

func TestMeshLeaveAuthBoundaries(t *testing.T) {
	dataDir := t.TempDir()
	srv := New(Config{
		Version:     "0.1.0-test",
		NodeID:      "node-leave-auth",
		Hostname:    "MacMini-Test",
		DataDir:     dataDir,
		OwnerAuthFn: allowTestOwnerAuth,
	})
	h := srv.Handler()
	hostH := hostTestHandler(srv)

	// 1. Even with 0 paired peers, unauthenticated private LAN caller MUST be rejected.
	lanReq := httptest.NewRequest(http.MethodPost, "/api/mesh/leave", bytes.NewBufferString(`{}`))
	lanReq.RemoteAddr = "192.168.1.22:41234"
	lanRec := httptest.NewRecorder()
	h.ServeHTTP(lanRec, lanReq)
	if lanRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated LAN leave (0 peers), got %d: %s", lanRec.Code, lanRec.Body.String())
	}

	// 2. Unauthenticated public caller MUST be rejected.
	pubReq := httptest.NewRequest(http.MethodPost, "/api/mesh/leave", bytes.NewBufferString(`{}`))
	pubReq.RemoteAddr = "203.0.113.10:41235"
	pubRec := httptest.NewRecorder()
	h.ServeHTTP(pubRec, pubReq)
	if pubRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated public leave, got %d: %s", pubRec.Code, pubRec.Body.String())
	}

	// Pair a peer and ensure invalid token is rejected without wiping state.
	_, _, validToken := createInviteAndJoinPeer(t, srv, "iPhone Test", "ios-peer-1")

	badTokReq := httptest.NewRequest(http.MethodPost, "/api/mesh/leave", bytes.NewBufferString(`{}`))
	badTokReq.RemoteAddr = "192.168.1.50:41236"
	badTokReq.Header.Set("Authorization", "Bearer not-a-valid-token")
	badTokRec := httptest.NewRecorder()
	h.ServeHTTP(badTokRec, badTokReq)
	if badTokRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid token leave, got %d: %s", badTokRec.Code, badTokRec.Body.String())
	}

	// Verify peer is still intact.
	peersReq := httptest.NewRequest(http.MethodGet, "/api/mesh/peers", nil)
	peersReq.RemoteAddr = "127.0.0.1:41237"
	peersRec := httptest.NewRecorder()
	hostH.ServeHTTP(peersRec, peersReq)
	var peersResp struct {
		Peers []MeshPeer `json:"peers"`
	}
	if err := json.Unmarshal(peersRec.Body.Bytes(), &peersResp); err != nil {
		t.Fatalf("unmarshal peers: %v", err)
	}
	if len(peersResp.Peers) != 1 {
		t.Fatalf("expected 1 peer still intact after unauthorized leave, got %d", len(peersResp.Peers))
	}

	// 3. Authenticated remote caller with valid Bearer token succeeds.
	authReq := httptest.NewRequest(http.MethodPost, "/api/mesh/leave", bytes.NewBufferString(`{}`))
	authReq.RemoteAddr = "192.168.1.50:41238"
	authReq.Header.Set("Authorization", "Bearer "+validToken)
	authRec := httptest.NewRecorder()
	h.ServeHTTP(authRec, authReq)
	if authRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for authenticated leave, got %d: %s", authRec.Code, authRec.Body.String())
	}

	// 4. Previously valid token is now revoked and rejected.
	retryReq := httptest.NewRequest(http.MethodPost, "/api/mesh/leave", bytes.NewBufferString(`{}`))
	retryReq.RemoteAddr = "192.168.1.50:41239"
	retryReq.Header.Set("Authorization", "Bearer "+validToken)
	retryRec := httptest.NewRecorder()
	h.ServeHTTP(retryRec, retryReq)
	if retryRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when reusing revoked token after leave, got %d: %s", retryRec.Code, retryRec.Body.String())
	}
}

func TestMeshLeaveFullTeardownAndPersistence(t *testing.T) {
	dataDir := t.TempDir()
	srv := New(Config{
		Version:     "0.1.0-test",
		NodeID:      "node-leave-full",
		Hostname:    "Studio-Mac",
		DataDir:     dataDir,
		OwnerAuthFn: allowTestOwnerAuth,
	})
	defer srv.Close()
	h := srv.Handler()
	hostH := hostTestHandler(srv)

	// Customize non-network local settings (non-default) to verify they are preserved across leave.
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/settings", bytes.NewBufferString(`{"defaultFps":30,"audioEnabled":false}`))
	patchReq.RemoteAddr = "127.0.0.1:51000"
	patchRec := httptest.NewRecorder()
	hostH.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch settings status=%d body=%s", patchRec.Code, patchRec.Body.String())
	}

	// Create 2 invites & pair 2 peers.
	inv1, tok1, _ := createInviteAndJoinPeer(t, srv, "iPhone 16", "peer-iphone")
	_, _, _ = createInviteAndJoinPeer(t, srv, "Pixel 9", "peer-pixel")

	// Register a simulated active desktop stream to verify cancellation.
	streamCtx, streamCancel := context.WithCancel(context.Background())
	streamID := srv.registerActiveStream(streamCancel)
	defer srv.unregisterActiveStream(streamID)

	// Start a live HTTP server for deterministic SSE stream verification.
	ts := httptest.NewServer(h)
	defer ts.Close()

	sseCtx, sseCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer sseCancel()
	sseReq, err := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("new sse request: %v", err)
	}
	sseReq.Header.Set(localTokenHeaderName, srv.LocalSessionToken())
	sseResp, err := ts.Client().Do(sseReq)
	if err != nil {
		t.Fatalf("connect sse: %v", err)
	}
	defer sseResp.Body.Close()

	sseConnected := make(chan struct{})
	sseLeftEvent := make(chan string, 1)
	sseClosed := make(chan struct{})
	go func() {
		defer close(sseClosed)
		scanner := bufio.NewScanner(sseResp.Body)
		signaledConn := false
		for scanner.Scan() {
			line := scanner.Text()
			if !signaledConn && strings.HasPrefix(line, ": connected") {
				signaledConn = true
				close(sseConnected)
			}
			if strings.HasPrefix(line, "event: ") {
				evName := strings.TrimSpace(strings.TrimPrefix(line, "event: "))
				if evName == "mesh_left" {
					select {
					case sseLeftEvent <- evName:
					default:
					}
				}
			}
		}
	}()

	select {
	case <-sseConnected:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for SSE connection")
	}

	// Execute POST /api/mesh/leave from loopback.
	leaveReq, err := http.NewRequest(http.MethodPost, ts.URL+"/api/mesh/leave", nil)
	if err != nil {
		t.Fatalf("new leave req: %v", err)
	}
	leaveReq.Header.Set(localTokenHeaderName, srv.LocalSessionToken())
	leaveResp, err := ts.Client().Do(leaveReq)
	if err != nil {
		t.Fatalf("post /api/mesh/leave: %v", err)
	}
	defer leaveResp.Body.Close()
	if leaveResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /api/mesh/leave, got %d", leaveResp.StatusCode)
	}

	var result struct {
		OK                  bool   `json:"ok"`
		Scope               string `json:"scope"`
		ClearedPeers        int    `json:"clearedPeers"`
		ClearedInvites      int    `json:"clearedInvites"`
		DisconnectedStreams int    `json:"disconnectedStreams"`
		LeftAt              string `json:"leftAt"`
	}
	if err := json.NewDecoder(leaveResp.Body).Decode(&result); err != nil {
		t.Fatalf("decode leave response: %v", err)
	}
	if !result.OK || result.Scope != "network" {
		t.Fatalf("unexpected leave response: %+v", result)
	}
	if result.ClearedPeers != 2 || result.ClearedInvites != 2 {
		t.Fatalf("expected clearedPeers=2 clearedInvites=2, got %+v", result)
	}
	if result.DisconnectedStreams < 2 {
		t.Fatalf("expected disconnectedStreams>=2 (1 desktop + 1 SSE), got %d", result.DisconnectedStreams)
	}
	if result.LeftAt == "" {
		t.Fatal("expected non-empty leftAt timestamp")
	}

	// Verify desktop stream context was cancelled.
	select {
	case <-streamCtx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("expected active desktop stream context to be cancelled on leave")
	}

	// Verify SSE received mesh_left and closed cleanly.
	select {
	case ev := <-sseLeftEvent:
		if ev != "mesh_left" {
			t.Fatalf("expected mesh_left SSE event, got %q", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for mesh_left SSE event")
	}
	select {
	case <-sseClosed:
	case <-time.After(3 * time.Second):
		t.Fatal("expected SSE stream to terminate after mesh_left")
	}

	// Verify old invite token can no longer join.
	rejoinBody, _ := json.Marshal(map[string]any{
		"inviteId":   inv1,
		"token":      tok1,
		"deviceName": "Late Joiner",
	})
	rejoinReq := httptest.NewRequest(http.MethodPost, "/api/mesh/join", bytes.NewReader(rejoinBody))
	rejoinReq.RemoteAddr = "192.168.1.99:51010"
	rejoinRec := httptest.NewRecorder()
	h.ServeHTTP(rejoinRec, rejoinReq)
	if rejoinRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected old invite to be rejected with 401 after leave, got %d", rejoinRec.Code)
	}

	// Verify diagnostics report 0 peers and 0 invites.
	diagReq := httptest.NewRequest(http.MethodGet, "/api/diagnostics", nil)
	diagReq.RemoteAddr = "127.0.0.1:51011"
	diagRec := httptest.NewRecorder()
	hostH.ServeHTTP(diagRec, diagReq)
	var diag DiagnosticsResponse
	if err := json.Unmarshal(diagRec.Body.Bytes(), &diag); err != nil {
		t.Fatalf("unmarshal diagnostics: %v", err)
	}
	if diag.PairedPeerCount != 0 || diag.ActiveInviteCount != 0 {
		t.Fatalf("expected 0 peers and 0 invites in diagnostics, got peers=%d invites=%d", diag.PairedPeerCount, diag.ActiveInviteCount)
	}

	// Verify persisted state on restart: 0 peers, non-network settings preserved.
	restarted := New(Config{
		Version:  "0.1.0-test",
		NodeID:   "node-leave-full",
		Hostname: "Studio-Mac",
		DataDir:  dataDir,
	})
	restartedPeers := restarted.meshPairing.snapshotPeersLocked()
	if len(restartedPeers) != 0 {
		t.Fatalf("expected 0 persisted peers after restart, got %d", len(restartedPeers))
	}
	restartedSettings := restarted.settings.Get()
	if restartedSettings.DefaultFPS != 30 || restartedSettings.AudioEnabled {
		t.Fatalf("expected non-network settings preserved across leave, got %+v", restartedSettings)
	}
}

func TestMeshLeaveSelfScope(t *testing.T) {
	srv := New(Config{
		Version:     "0.1.0-test",
		NodeID:      "node-leave-self",
		Hostname:    "MacBook-Pro",
		DataDir:     t.TempDir(),
		OwnerAuthFn: allowTestOwnerAuth,
	})
	h := srv.Handler()
	hostH := hostTestHandler(srv)

	_, _, tokenA := createInviteAndJoinPeer(t, srv, "iPhone A", "peer-a")
	_, _, tokenB := createInviteAndJoinPeer(t, srv, "iPad B", "peer-b")

	// Invalid scope returns 400.
	badScopeReq := httptest.NewRequest(http.MethodPost, "/api/mesh/leave", bytes.NewBufferString(`{"scope":"everything"}`))
	badScopeReq.RemoteAddr = "127.0.0.1:52000"
	badScopeRec := httptest.NewRecorder()
	hostH.ServeHTTP(badScopeRec, badScopeReq)
	if badScopeRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid scope, got %d", badScopeRec.Code)
	}

	// Peer A leaves with scope=self.
	leaveReq := httptest.NewRequest(http.MethodPost, "/api/mesh/leave", bytes.NewBufferString(`{"scope":"self"}`))
	leaveReq.RemoteAddr = "192.168.1.51:52001"
	leaveReq.Header.Set("Authorization", "Bearer "+tokenA)
	leaveRec := httptest.NewRecorder()
	h.ServeHTTP(leaveRec, leaveReq)
	if leaveRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for self leave, got %d: %s", leaveRec.Code, leaveRec.Body.String())
	}

	// Peer A's token is now rejected, while Peer B's token remains valid.
	checkA := httptest.NewRequest(http.MethodGet, "/api/mesh/peers", nil)
	checkA.RemoteAddr = "192.168.1.51:52002"
	checkA.Header.Set("Authorization", "Bearer "+tokenA)
	recA := httptest.NewRecorder()
	h.ServeHTTP(recA, checkA)
	if recA.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for Peer A after self leave, got %d", recA.Code)
	}

	checkB := httptest.NewRequest(http.MethodGet, "/api/mesh/peers", nil)
	checkB.RemoteAddr = "192.168.1.52:52003"
	checkB.Header.Set("Authorization", "Bearer "+tokenB)
	recB := httptest.NewRecorder()
	h.ServeHTTP(recB, checkB)
	if recB.Code != http.StatusOK {
		t.Fatalf("expected 200 for Peer B after Peer A self leave, got %d", recB.Code)
	}
	var peersResp struct {
		Peers []MeshPeer `json:"peers"`
	}
	if err := json.Unmarshal(recB.Body.Bytes(), &peersResp); err != nil {
		t.Fatalf("unmarshal peers: %v", err)
	}
	if len(peersResp.Peers) != 1 || peersResp.Peers[0].PeerID != "peer-b" {
		t.Fatalf("expected only peer-b remaining, got %+v", peersResp.Peers)
	}
}

func TestMeshLeaveConcurrentRace(t *testing.T) {
	srv := New(Config{
		Version:  "0.1.0-test",
		NodeID:   "node-leave-race",
		Hostname: "Race-Host",
		DataDir:  t.TempDir(),
	})
	h := srv.Handler()

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				if idx%3 == 0 {
					req := httptest.NewRequest(http.MethodPost, "/api/mesh/invites", bytes.NewBufferString(`{}`))
					req.RemoteAddr = "127.0.0.1:53001"
					rec := httptest.NewRecorder()
					h.ServeHTTP(rec, req)
				} else if idx%3 == 1 {
					req := httptest.NewRequest(http.MethodGet, "/api/mesh/peers", nil)
					req.RemoteAddr = "127.0.0.1:53002"
					rec := httptest.NewRecorder()
					h.ServeHTTP(rec, req)
				} else {
					req := httptest.NewRequest(http.MethodPost, "/api/mesh/leave", bytes.NewBufferString(`{}`))
					req.RemoteAddr = "127.0.0.1:53003"
					rec := httptest.NewRecorder()
					h.ServeHTTP(rec, req)
				}
			}
		}(i)
	}
	wg.Wait()
}
