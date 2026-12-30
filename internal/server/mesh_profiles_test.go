package server

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func pairTestPeerOnServer(t *testing.T, srv *Server, deviceName, peerID string) MeshBootstrap {
	t.Helper()
	invRec := doJSON(t, hostTestHandler(srv), http.MethodPost, "/api/mesh/invites", map[string]any{
		"ttlSeconds": 300,
		"maxUses":    1,
	})
	if invRec.Code != http.StatusCreated {
		t.Fatalf("create invite for %s: status=%d body=%s", deviceName, invRec.Code, invRec.Body.String())
	}
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	if err := json.Unmarshal(invRec.Body.Bytes(), &invResp); err != nil {
		t.Fatalf("unmarshal invite: %v", err)
	}
	u, err := url.Parse(invResp.Invite.URI)
	if err != nil {
		t.Fatalf("parse invite uri: %v", err)
	}
	return completeApprovedJoin(t, srv, "192.168.1.50:50000", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      u.Query().Get("token"),
		"deviceName": deviceName,
		"os":         "ios",
		"arch":       "arm64",
		"peerId":     peerID,
	})
}

func TestMeshProfileBackupSwitchAndRestoreRoundTrip(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	srv := newMeshTestServer(t, dataDir, &now, []net.IP{net.ParseIP("192.168.1.42")})
	meshA := srv.currentMeshID()
	meshB := "mesh_work_studio_001"

	// 1. Populate Mesh A with 2 paired peers and a vault state file.
	bsA1 := pairTestPeerOnServer(t, srv, "Alice iPhone", "peer_alice_ios")
	bsA2 := pairTestPeerOnServer(t, srv, "Alice iPad", "peer_alice_ipad")
	if err := srv.FlushPeers(); err != nil {
		t.Fatalf("FlushPeers: %v", err)
	}
	vaultPath := filepath.Join(dataDir, "vault-store.json")
	vaultContentA := `{"version":1,"mesh":"A","items":[{"id":"v_a1"}]}`
	if err := os.WriteFile(vaultPath, []byte(vaultContentA), 0o600); err != nil {
		t.Fatalf("write vault A: %v", err)
	}

	// Verify peer token A1 works before switch.
	if !srv.meshPairing.validateSessionToken(bsA1.SessionToken) {
		t.Fatalf("expected Mesh A peer 1 token to be valid before switch")
	}

	// Non-host peer must receive 403 when attempting to switch mesh profiles.
	peerSwitchRec := doRemoteJSON(t, srv.Handler(), http.MethodPost, "/api/mesh/profiles/"+meshB+"/switch", "192.168.1.50:50000", bsA1.SessionToken, map[string]any{
		"meshName": "Work Studio",
	})
	if peerSwitchRec.Code != http.StatusForbidden {
		t.Fatalf("non-host switch status = %d, want 403, body = %s", peerSwitchRec.Code, peerSwitchRec.Body.String())
	}

	// 2. Switch to new Mesh B (does not exist yet -> starts clean, Mesh A backed up).
	now = now.Add(1 * time.Minute)
	switchToB := doJSON(t, hostTestHandler(srv), http.MethodPost, "/api/mesh/profiles/"+meshB+"/switch", map[string]any{
		"meshName": "Work Studio",
	})
	if switchToB.Code != http.StatusOK {
		t.Fatalf("switch to Mesh B status = %d, body = %s", switchToB.Code, switchToB.Body.String())
	}
	var swBResp struct {
		OK        bool                 `json:"ok"`
		MeshID    string               `json:"meshId"`
		MeshName  string               `json:"meshName"`
		Restored  bool                 `json:"restored"`
		PeerCount int                  `json:"peerCount"`
		Backup    *MeshProfileMetadata `json:"backup"`
	}
	if err := json.Unmarshal(switchToB.Body.Bytes(), &swBResp); err != nil {
		t.Fatalf("unmarshal switch B response: %v", err)
	}
	if !swBResp.OK || swBResp.MeshID != meshB || swBResp.Restored || swBResp.PeerCount != 0 {
		t.Fatalf("unexpected switch B response: %+v", swBResp)
	}
	if swBResp.Backup == nil || swBResp.Backup.MeshID != meshA || swBResp.Backup.PeerCount != 2 {
		t.Fatalf("expected Mesh A backup metadata with peerCount=2, got %+v", swBResp.Backup)
	}
	if srv.currentMeshID() != meshB {
		t.Fatalf("currentMeshID = %q, want %q", srv.currentMeshID(), meshB)
	}

	// Mesh A's peers & tokens must NOT be active in Mesh B.
	if srv.meshPairing.validateSessionToken(bsA1.SessionToken) || srv.meshPairing.validateSessionToken(bsA2.SessionToken) {
		t.Fatalf("Mesh A tokens must be invalid after switching to clean Mesh B")
	}
	if _, err := os.Stat(vaultPath); !os.IsNotExist(err) {
		t.Fatalf("expected vault-store.json to be cleared for clean Mesh B, stat err = %v", err)
	}

	// 3. Pair a new peer in Mesh B and write Mesh B's vault state.
	bsB1 := pairTestPeerOnServer(t, srv, "Work MacBook", "peer_work_mbp")
	if err := srv.FlushPeers(); err != nil {
		t.Fatalf("FlushPeers B: %v", err)
	}
	vaultContentB := `{"version":1,"mesh":"B","items":[{"id":"v_b1"}]}`
	if err := os.WriteFile(vaultPath, []byte(vaultContentB), 0o600); err != nil {
		t.Fatalf("write vault B: %v", err)
	}
	if !srv.meshPairing.validateSessionToken(bsB1.SessionToken) {
		t.Fatalf("expected Mesh B token to be valid")
	}

	// 4. Switch back to Mesh A -> restores ALL original Mesh A peers, tokens, and vault!
	now = now.Add(1 * time.Minute)
	switchToA := doJSON(t, hostTestHandler(srv), http.MethodPost, "/api/mesh/profiles/"+meshA+"/switch", nil)
	if switchToA.Code != http.StatusOK {
		t.Fatalf("switch back to Mesh A status = %d, body = %s", switchToA.Code, switchToA.Body.String())
	}
	var swAResp struct {
		OK        bool                 `json:"ok"`
		MeshID    string               `json:"meshId"`
		Restored  bool                 `json:"restored"`
		PeerCount int                  `json:"peerCount"`
		Backup    *MeshProfileMetadata `json:"backup"`
	}
	if err := json.Unmarshal(switchToA.Body.Bytes(), &swAResp); err != nil {
		t.Fatalf("unmarshal switch A response: %v", err)
	}
	if !swAResp.OK || swAResp.MeshID != meshA || !swAResp.Restored || swAResp.PeerCount != 2 {
		t.Fatalf("unexpected switch back to Mesh A response: %+v", swAResp)
	}
	if swAResp.Backup == nil || swAResp.Backup.MeshID != meshB || swAResp.Backup.PeerCount != 1 {
		t.Fatalf("expected Mesh B backup metadata with peerCount=1, got %+v", swAResp.Backup)
	}

	// Verify Mesh A's peers, tokens, and vault content are completely restored with zero loss.
	if !srv.meshPairing.validateSessionToken(bsA1.SessionToken) || !srv.meshPairing.validateSessionToken(bsA2.SessionToken) {
		t.Fatalf("expected both original Mesh A session tokens to be valid after restore")
	}
	if srv.meshPairing.validateSessionToken(bsB1.SessionToken) {
		t.Fatalf("Mesh B token must not be valid while on Mesh A")
	}
	restoredVault, err := os.ReadFile(vaultPath)
	if err != nil {
		t.Fatalf("read restored vault A: %v", err)
	}
	if string(restoredVault) != vaultContentA {
		t.Fatalf("restored vault = %q, want %q", string(restoredVault), vaultContentA)
	}

	// 5. Verify GET /api/mesh/profiles lists both backed-up profiles.
	listRec := doJSON(t, hostTestHandler(srv), http.MethodGet, "/api/mesh/profiles", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/mesh/profiles status = %d, body = %s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		CurrentMeshID string                `json:"currentMeshId"`
		Profiles      []MeshProfileMetadata `json:"profiles"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal profiles list: %v", err)
	}
	if listResp.CurrentMeshID != meshA {
		t.Fatalf("currentMeshId = %q, want %q", listResp.CurrentMeshID, meshA)
	}
	if len(listResp.Profiles) != 2 {
		t.Fatalf("expected 2 backed-up profiles, got %d: %+v", len(listResp.Profiles), listResp.Profiles)
	}
}

func TestMeshLeaveAutomaticBackupAndRestore(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Date(2026, 12, 18, 11, 0, 0, 0, time.UTC)
	srv := newMeshTestServer(t, dataDir, &now, []net.IP{net.ParseIP("192.168.1.42")})
	meshA := srv.currentMeshID()

	bs1 := pairTestPeerOnServer(t, srv, "Phone 1", "peer_leave_1")
	bs2 := pairTestPeerOnServer(t, srv, "Phone 2", "peer_leave_2")
	if err := srv.FlushPeers(); err != nil {
		t.Fatalf("FlushPeers: %v", err)
	}

	// Leave network -> must back up Mesh A BEFORE clearing peers!
	leaveRec := doJSON(t, hostTestHandler(srv), http.MethodPost, "/api/mesh/leave", map[string]any{
		"scope": "network",
	})
	if leaveRec.Code != http.StatusOK {
		t.Fatalf("leave status = %d, body = %s", leaveRec.Code, leaveRec.Body.String())
	}
	if srv.meshPairing.validateSessionToken(bs1.SessionToken) || srv.meshPairing.validateSessionToken(bs2.SessionToken) {
		t.Fatalf("tokens must be cleared immediately after network leave")
	}

	// Restore Mesh A from the automatic pre-leave backup.
	res, err := srv.switchMeshProfile(meshA, "")
	if err != nil {
		t.Fatalf("switchMeshProfile back to %s: %v", meshA, err)
	}
	if !res.Restored || res.PeerCount != 2 {
		t.Fatalf("expected restored=true peerCount=2 after leave backup, got %+v", res)
	}
	if !srv.meshPairing.validateSessionToken(bs1.SessionToken) || !srv.meshPairing.validateSessionToken(bs2.SessionToken) {
		t.Fatalf("expected both original tokens restored from pre-leave backup")
	}
}

func TestPullEnrollBacksUpOldProfileBeforeSwitching(t *testing.T) {
	dataDir1 := t.TempDir()
	dataDir2 := t.TempDir()

	srv1 := New(Config{
		Version:      "0.1.0",
		NodeID:       "node_pull_host1",
		Hostname:     "Mac Mini",
		DataDir:      dataDir1,
		PebbleClient: newMockPebbleLinkClient(t),
		OwnerAuthFn:  allowTestOwnerAuth,
	})
	defer srv1.Close()
	ts1 := httptest.NewServer(srv1.Handler())
	defer ts1.Close()
	srv1.listenAddr = strings.TrimPrefix(ts1.URL, "http://")

	srv2 := New(Config{
		Version:      "0.1.0",
		NodeID:       "node_pull_host2",
		Hostname:     "MacBook Pro",
		DataDir:      dataDir2,
		PebbleClient: newMockPebbleLinkClient(t),
		OwnerAuthFn:  allowTestOwnerAuth,
	})
	defer srv2.Close()
	ts2 := httptest.NewServer(srv2.Handler())
	defer ts2.Close()
	srv2.listenAddr = strings.TrimPrefix(ts2.URL, "http://")

	oldMeshID := srv2.currentMeshID()

	// Seed Host 2's old standalone mesh with an existing peer + vault file.
	oldPeerBS := pairTestPeerOnServer(t, srv2, "Old iPad", "peer_old_ipad")
	if err := srv2.FlushPeers(); err != nil {
		t.Fatalf("FlushPeers srv2: %v", err)
	}
	oldVaultPath := filepath.Join(dataDir2, "vault-store.json")
	oldVaultData := `{"mesh":"old_standalone"}`
	if err := os.WriteFile(oldVaultPath, []byte(oldVaultData), 0o600); err != nil {
		t.Fatalf("write old vault: %v", err)
	}

	// Host 2 issues unified QR invite; Host 1 mints single-use pullEnroll invite.
	inv2Rec := doJSON(t, hostTestHandler(srv2), http.MethodPost, "/api/mesh/invites", map[string]any{})
	var inv2Resp struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(inv2Rec.Body.Bytes(), &inv2Resp)
	u2, _ := url.Parse(inv2Resp.Invite.URI)

	inv1Rec := doJSON(t, hostTestHandler(srv1), http.MethodPost, "/api/mesh/invites", map[string]any{
		"pullEnroll": true,
	})
	var inv1Resp struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(inv1Rec.Body.Bytes(), &inv1Resp)
	u1, _ := url.Parse(inv1Resp.Invite.URI)
	q1 := u1.Query()
	q1.Set("host", ts1.URL)
	u1.RawQuery = q1.Encode()

	// Execute pull-enroll approval on Host 2 (explicitly confirming replacement of non-empty Mesh).
	bs := completeApprovedJoin(t, srv2, "192.168.1.99:5000", map[string]any{
		"inviteId":                 inv2Resp.Invite.ID,
		"token":                    u2.Query().Get("token"),
		"deviceName":               "Jarvis iPhone",
		"os":                       "ios",
		"arch":                     "arm64",
		"peerId":                   "ios_phone_pull_profile",
		"direction":                "pull",
		"targetMeshId":             inv1Resp.Invite.MeshID,
		"targetMeshName":           "Mac Mini Mesh",
		"targetHostUrl":            ts1.URL,
		"targetInviteUri":          u1.String(),
		"allowReplaceNonEmptyMesh": true,
	})
	if bs.MeshID != inv1Resp.Invite.MeshID {
		t.Fatalf("bootstrap meshId = %q, want %q", bs.MeshID, inv1Resp.Invite.MeshID)
	}
	if srv2.currentMeshID() != inv1Resp.Invite.MeshID {
		t.Fatalf("srv2 currentMeshID = %q, want %q", srv2.currentMeshID(), inv1Resp.Invite.MeshID)
	}

	// Old iPad token should NOT be active in the new pulled Mesh.
	if srv2.meshPairing.validateSessionToken(oldPeerBS.SessionToken) {
		t.Fatalf("old Mesh peer token must not remain active after pull-enroll switch")
	}

	// Switching Host 2 back to its old Mesh ID must restore Old iPad & old vault-store.json!
	res, err := srv2.switchMeshProfile(oldMeshID, "")
	if err != nil {
		t.Fatalf("switch back to oldMeshID: %v", err)
	}
	if !res.Restored || res.PeerCount != 1 {
		t.Fatalf("expected restored=true peerCount=1 for oldMeshID, got %+v", res)
	}
	if !srv2.meshPairing.validateSessionToken(oldPeerBS.SessionToken) {
		t.Fatalf("expected Old iPad token to be restored after switching back to oldMeshID")
	}
	gotVault, err := os.ReadFile(oldVaultPath)
	if err != nil {
		t.Fatalf("read restored old vault: %v", err)
	}
	if string(gotVault) != oldVaultData {
		t.Fatalf("restored old vault = %q, want %q", string(gotVault), oldVaultData)
	}
}

func TestMeshProfileConcurrentAccessRace(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	srv := newMeshTestServer(t, dataDir, &now, []net.IP{net.ParseIP("192.168.1.42")})
	meshA := srv.currentMeshID()
	meshB := "mesh_race_b"

	bsA := pairTestPeerOnServer(t, srv, "Race Peer A", "peer_race_a")
	_ = srv.FlushPeers()

	// Seed Mesh B profile once.
	if _, err := srv.switchMeshProfile(meshB, "Race B"); err != nil {
		t.Fatalf("seed switch B: %v", err)
	}
	bsB := pairTestPeerOnServer(t, srv, "Race Peer B", "peer_race_b")
	_ = srv.FlushPeers()

	var wg sync.WaitGroup
	// Concurrent switches between Mesh A and Mesh B.
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 6; j++ {
				target := meshA
				if (idx+j)%2 == 1 {
					target = meshB
				}
				_, _ = srv.switchMeshProfile(target, "")
			}
		}(i)
	}
	// Concurrent readers (list profiles, validate tokens, list peers).
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 15; j++ {
				_, _ = srv.listMeshProfiles()
				_ = srv.currentMeshID()
				_ = srv.meshPairing.validateSessionToken(bsA.SessionToken)
				_ = srv.meshPairing.validateSessionToken(bsB.SessionToken)
			}
		}()
	}
	wg.Wait()
}

func TestMeshProfileCacheInvalidationAndEmptySwitchFreshness(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Date(2026, 12, 18, 13, 0, 0, 0, time.UTC)
	srv := newMeshTestServer(t, dataDir, &now, []net.IP{net.ParseIP("192.168.1.42")})
	hostH := hostTestHandler(srv)

	// Warm /api/mesh/profiles cache (initially empty).
	rec1 := doJSON(t, hostH, http.MethodGet, "/api/mesh/profiles", nil)
	if rec1.Code != http.StatusOK {
		t.Fatalf("GET /api/mesh/profiles status=%d", rec1.Code)
	}

	// Pair a peer and warm /api/mesh/peers cache.
	pairTestPeerOnServer(t, srv, "Cached iPhone", "peer_cached_1")
	_ = srv.FlushPeers()
	peersRec1 := doJSON(t, hostH, http.MethodGet, "/api/mesh/peers", nil)
	if peersRec1.Code != http.StatusOK || !strings.Contains(peersRec1.Body.String(), "peer_cached_1") {
		t.Fatalf("expected peer_cached_1 in /api/mesh/peers, got status=%d body=%s", peersRec1.Code, peersRec1.Body.String())
	}

	// Switch to a brand-new empty Mesh -> BOTH /api/mesh/profiles cache AND /api/mesh/peers cache must reflect immediately!
	swRec := doJSON(t, hostH, http.MethodPost, "/api/mesh/profiles/mesh_clean_target/switch", map[string]any{"meshName": "Clean"})
	if swRec.Code != http.StatusOK {
		t.Fatalf("switch status=%d body=%s", swRec.Code, swRec.Body.String())
	}

	peersRec2 := doJSON(t, hostH, http.MethodGet, "/api/mesh/peers", nil)
	if strings.Contains(peersRec2.Body.String(), "peer_cached_1") {
		t.Fatalf("stale peer leaked in /api/mesh/peers after switching to empty mesh: %s", peersRec2.Body.String())
	}

	rec2 := doJSON(t, hostH, http.MethodGet, "/api/mesh/profiles", nil)
	var listResp struct {
		CurrentMeshID string                `json:"currentMeshId"`
		Profiles      []MeshProfileMetadata `json:"profiles"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal profiles: %v", err)
	}
	if listResp.CurrentMeshID != "mesh_clean_target" || len(listResp.Profiles) != 1 {
		t.Fatalf("expected currentMeshId=mesh_clean_target and 1 backed-up profile, got %+v", listResp)
	}
}

func TestBuildMeshPairURIWithMeshEncodingAndSASCode(t *testing.T) {
	uri := BuildMeshPairURIWithMesh(
		"http://192.168.1.42:7890",
		"tok+1/2=3",
		"node_abc",
		"Jarvis's Mac Mini",
		"inv_123",
		"mesh_xyz",
		3,
	)
	u, err := url.Parse(uri)
	if err != nil {
		t.Fatalf("parse uri %q: %v", uri, err)
	}
	if strings.Contains(uri, "+") {
		t.Fatalf("expected %%20 / percent-encoding without raw '+', got %q", uri)
	}
	q := u.Query()
	if q.Get("host") != "http://192.168.1.42:7890" || q.Get("token") != "tok+1/2=3" || q.Get("name") != "Jarvis's Mac Mini" || q.Get("mesh") != "mesh_xyz" || q.Get("size") != "3" {
		t.Fatalf("unexpected query params: %v", q)
	}
	for i := 0; i < 100; i++ {
		code, err := generateSASCode()
		if err != nil || len(code) != 6 {
			t.Fatalf("generateSASCode: err=%v code=%q", err, code)
		}
		for j := 0; j < 6; j++ {
			if code[j] < '0' || code[j] > '9' {
				t.Fatalf("non-digit in SAS code %q", code)
			}
		}
	}
}
