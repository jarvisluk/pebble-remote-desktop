package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/pairing"
)

func TestPullEnrollBlocksStandaloneHostAndPreservesPeers(t *testing.T) {
	dataDir := t.TempDir()
	// Standalone host (PebbleClient == nil => pebbleLinked=false) with an existing paired peer.
	srv := New(Config{
		Version:     "0.1.0",
		NodeID:      "node_win_standalone",
		Hostname:    "LuzR9000P",
		DataDir:     dataDir,
		OwnerAuthFn: allowTestOwnerAuth,
	})
	defer srv.Close()

	existingBS := pairTestPeerOnServer(t, srv, "Mac Mini Client", "peer_mac_client")
	if err := srv.FlushPeers(); err != nil {
		t.Fatalf("FlushPeers: %v", err)
	}

	invRec := doJSON(t, hostTestHandler(srv), http.MethodPost, "/api/mesh/invites", map[string]any{})
	if invRec.Code != http.StatusCreated {
		t.Fatalf("create invite status=%d body=%s", invRec.Code, invRec.Body.String())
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
	if got := u.Query().Get("pl"); got != "0" {
		t.Fatalf("expected standalone invite URI pl=0, got %q (%s)", got, invResp.Invite.URI)
	}

	// Attempt direction=pull against standalone host -> must be hard-blocked with 409 standalone_pull_unsupported.
	joinRec := doRemoteJSON(t, srv.Handler(), http.MethodPost, "/api/mesh/join", "192.168.1.99:5000", "", map[string]any{
		"inviteId":        invResp.Invite.ID,
		"token":           u.Query().Get("token"),
		"deviceName":      "iPhone",
		"os":              "ios",
		"peerId":          "peer_ios_puller",
		"direction":       "pull",
		"targetMeshId":    "mesh_pebble_prod_001",
		"targetMeshName":  "Home Pebble Mesh",
		"targetHostUrl":   "http://192.168.1.10:7890",
		"targetInviteUri": "pebble://pair?host=http%3A%2F%2F192.168.1.10%3A7890&token=abc&mesh=mesh_pebble_prod_001&pl=1",
	})
	if joinRec.Code != http.StatusConflict {
		t.Fatalf("standalone pull status = %d, want 409, body = %s", joinRec.Code, joinRec.Body.String())
	}
	var errResp struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(joinRec.Body.Bytes(), &errResp)
	if errResp.Code != mesh.PairingErrCodeStandalonePullUnsupported {
		t.Fatalf("error code = %q, want %q", errResp.Code, mesh.PairingErrCodeStandalonePullUnsupported)
	}

	// Existing peer and mesh-peers.json must be completely untouched.
	if !srv.meshPairing.validateSessionToken(existingBS.SessionToken) {
		t.Fatalf("existing peer token was unexpectedly invalidated after rejected pull")
	}
	rawPeers, err := os.ReadFile(filepath.Join(dataDir, meshPeersFilename))
	if err != nil || !strings.Contains(string(rawPeers), "peer_mac_client") {
		t.Fatalf("mesh-peers.json damaged after rejected pull: err=%v content=%s", err, string(rawPeers))
	}
}

func TestPullEnrollBlocksNonEmptyMeshWithoutExplicitConfirmation(t *testing.T) {
	dataDir := t.TempDir()
	srv := New(Config{
		Version:      "0.1.0",
		NodeID:       "node_linked_nonempty",
		Hostname:     "Studio Mac",
		DataDir:      dataDir,
		PebbleClient: newMockPebbleLinkClient(t),
		OwnerAuthFn:  allowTestOwnerAuth,
	})
	defer srv.Close()

	existingBS := pairTestPeerOnServer(t, srv, "Existing iPad", "peer_existing_ipad")
	if err := srv.FlushPeers(); err != nil {
		t.Fatalf("FlushPeers: %v", err)
	}

	invRec := doJSON(t, hostTestHandler(srv), http.MethodPost, "/api/mesh/invites", map[string]any{})
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)
	u, _ := url.Parse(invResp.Invite.URI)
	if got := u.Query().Get("pl"); got != "1" {
		t.Fatalf("expected pebble-linked invite URI pl=1, got %q", got)
	}

	// Pull without allowReplaceNonEmptyMesh -> must return 409 non_empty_mesh_switch_blocked with requireConfirmation=true.
	joinRec := doRemoteJSON(t, srv.Handler(), http.MethodPost, "/api/mesh/join", "192.168.1.99:5000", "", map[string]any{
		"inviteId":        invResp.Invite.ID,
		"token":           u.Query().Get("token"),
		"deviceName":      "iPhone",
		"os":              "ios",
		"peerId":          "peer_ios_puller",
		"direction":       "pull",
		"targetMeshId":    "mesh_other_cluster_002",
		"targetMeshName":  "Other Mesh",
		"targetHostUrl":   "http://192.168.1.11:7890",
		"targetInviteUri": "pebble://pair?host=http%3A%2F%2F192.168.1.11%3A7890&token=abc&mesh=mesh_other_cluster_002&pl=1",
	})
	if joinRec.Code != http.StatusConflict {
		t.Fatalf("non-empty pull status = %d, want 409, body = %s", joinRec.Code, joinRec.Body.String())
	}
	var errResp struct {
		Code                string `json:"code"`
		RequireConfirmation bool   `json:"requireConfirmation"`
		TargetPeerCount     int    `json:"targetPeerCount"`
	}
	_ = json.Unmarshal(joinRec.Body.Bytes(), &errResp)
	if errResp.Code != mesh.PairingErrCodeNonEmptyMeshSwitchBlocked || !errResp.RequireConfirmation || errResp.TargetPeerCount != 1 {
		t.Fatalf("unexpected preflight error payload: %+v", errResp)
	}
	if !srv.meshPairing.validateSessionToken(existingBS.SessionToken) {
		t.Fatalf("existing peer token must remain valid after blocked non-empty pull")
	}
}

func TestSwitchWithOptionsRefusesWipeToEmptyAndPreservesTokenIndex(t *testing.T) {
	dataDir := t.TempDir()
	srv := New(Config{
		Version:     "0.1.0",
		NodeID:      "node_guard_wipe",
		Hostname:    "Guard Mac",
		DataDir:     dataDir,
		OwnerAuthFn: allowTestOwnerAuth,
	})
	defer srv.Close()

	bs := pairTestPeerOnServer(t, srv, "Trusted iPhone", "peer_trusted_ios")
	if err := srv.FlushPeers(); err != nil {
		t.Fatalf("FlushPeers: %v", err)
	}
	origMeshID := srv.currentMeshID()

	// SwitchWithOptions with default AllowCreateEmpty=false must refuse wiping non-empty profile.
	_, err := srv.switchMeshProfileWithOptions(context.Background(), "mesh_unknown_empty_999", "Unknown", mesh.SwitchOptions{
		ExpectedCurrentMeshID: origMeshID,
		AllowCreateEmpty:      false,
	})
	if !errors.Is(err, mesh.ErrRefuseWipeToEmptyProfile) {
		t.Fatalf("expected ErrRefuseWipeToEmptyProfile, got %v", err)
	}
	if srv.currentMeshID() != origMeshID {
		t.Fatalf("currentMeshID changed on refused switch: got %q want %q", srv.currentMeshID(), origMeshID)
	}
	if !srv.meshPairing.validateSessionToken(bs.SessionToken) {
		t.Fatalf("tokenIndex disrupted after refused switch")
	}

	// HTTP endpoint with allowCreateEmpty=false must return 409.
	rec := doJSON(t, hostTestHandler(srv), http.MethodPost, "/api/mesh/profiles/mesh_unknown_empty_999/switch", map[string]any{
		"allowCreateEmpty": false,
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("POST /api/mesh/profiles/.../switch allowCreateEmpty=false status = %d, want 409, body = %s", rec.Code, rec.Body.String())
	}
}

func TestPullEnrollReverseAuthFailureAbortsWithoutWipingLocalState(t *testing.T) {
	dataDir := t.TempDir()
	srv := New(Config{
		Version:      "0.1.0",
		NodeID:       "node_reverse_probe_target",
		Hostname:     "Target Mac",
		DataDir:      dataDir,
		PebbleClient: newMockPebbleLinkClient(t),
		OwnerAuthFn:  allowTestOwnerAuth,
	})
	defer srv.Close()

	origMeshID := srv.currentMeshID()
	existingBS := pairTestPeerOnServer(t, srv, "Existing Mac", "peer_existing_mac")
	if err := srv.FlushPeers(); err != nil {
		t.Fatalf("FlushPeers: %v", err)
	}

	// Fake remote inviter: returns 200 on POST /api/mesh/join, but fails reverse GET /api/info with 401.
	badRemote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/mesh/join":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "approved",
				"bootstrap": map[string]any{
					"meshId":       "mesh_bad_remote_001",
					"sessionToken": "tok_rejected_by_info",
					"peers": []map[string]any{
						{"id": "peer_1", "peerId": "node_reverse_probe_target", "deviceName": "Target Mac"},
					},
				},
			})
		case "/api/info":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"unauthorized","error":"unauthorized"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer badRemote.Close()

	invRec := doJSON(t, hostTestHandler(srv), http.MethodPost, "/api/mesh/invites", map[string]any{})
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)
	u, _ := url.Parse(invResp.Invite.URI)

	remoteInviteURI := "pebble://pair?host=" + url.QueryEscape(badRemote.URL) + "&token=pulltok&invite=inv_bad&mesh=mesh_bad_remote_001&pl=1"
	joinRec := doRemoteJSON(t, srv.Handler(), http.MethodPost, "/api/mesh/join", "192.168.1.99:5000", "", map[string]any{
		"inviteId":                 invResp.Invite.ID,
		"token":                    u.Query().Get("token"),
		"deviceName":               "Phone",
		"os":                       "ios",
		"peerId":                   "peer_phone_1",
		"direction":                "pull",
		"targetMeshId":             "mesh_bad_remote_001",
		"targetMeshName":           "Bad Remote",
		"targetHostUrl":            badRemote.URL,
		"targetInviteUri":          remoteInviteURI,
		"allowReplaceNonEmptyMesh": true,
	})
	if joinRec.Code != http.StatusAccepted {
		t.Fatalf("POST /api/mesh/join status=%d body=%s", joinRec.Code, joinRec.Body.String())
	}
	var pending struct {
		RequestID string `json:"requestId"`
	}
	_ = json.Unmarshal(joinRec.Body.Bytes(), &pending)

	// Approve must fail at Phase 1 VerifyBeforeCommit -> 502 pull_enroll_verify_failed.
	approveRec := doJSON(t, hostTestHandler(srv), http.MethodPost, "/api/mesh/join-requests/"+pending.RequestID+"/approve", nil)
	if approveRec.Code != http.StatusBadGateway {
		t.Fatalf("approve status = %d, want 502, body = %s", approveRec.Code, approveRec.Body.String())
	}
	var errResp struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(approveRec.Body.Bytes(), &errResp)
	if errResp.Code != "pull_enroll_verify_failed" {
		t.Fatalf("approve error code = %q, want pull_enroll_verify_failed", errResp.Code)
	}

	// Local profile, meshId, peers, and existing peer token must be 100% intact.
	if srv.currentMeshID() != origMeshID {
		t.Fatalf("currentMeshID mutated after failed reverse probe: got %q want %q", srv.currentMeshID(), origMeshID)
	}
	if !srv.meshPairing.validateSessionToken(existingBS.SessionToken) {
		t.Fatalf("existing peer token lost after failed reverse probe")
	}
}

func TestPullEnrollCommitHookFailureRollsBackProfileAndTokens(t *testing.T) {
	dataDir := t.TempDir()
	srv := New(Config{
		Version:      "0.1.0",
		NodeID:       "node_rollback_target",
		Hostname:     "Rollback Mac",
		DataDir:      dataDir,
		PebbleClient: newMockPebbleLinkClient(t),
		OwnerAuthFn:  allowTestOwnerAuth,
	})
	defer srv.Close()

	origMeshID := srv.currentMeshID()
	existingBS := pairTestPeerOnServer(t, srv, "Existing MacBook", "peer_existing_mbp")
	if err := srv.FlushPeers(); err != nil {
		t.Fatalf("FlushPeers: %v", err)
	}
	vaultPath := filepath.Join(dataDir, "vault-store.json")
	origVault := `{"mesh":"orig_before_rollback"}`
	if err := os.WriteFile(vaultPath, []byte(origVault), 0o600); err != nil {
		t.Fatalf("write vault: %v", err)
	}

	// Simulate CommitHook failing mid-transaction during SwitchWithOptions.
	injectedErr := errors.New("simulated approve conflict during commit")
	_, swErr := srv.switchMeshProfileWithOptions(context.Background(), "mesh_new_aborted_001", "Aborted Mesh", mesh.SwitchOptions{
		ExpectedCurrentMeshID: origMeshID,
		AllowCreateEmpty:      true,
		CommitHook: func(_ context.Context, _ *mesh.ProfileSwitchResult) error {
			return injectedErr
		},
	})
	if !errors.Is(swErr, injectedErr) {
		t.Fatalf("expected injected commit error, got %v", swErr)
	}

	// ProfileStore must have rolled back activeMeshID, mesh-peers.json, vault-store.json, and tokenIndex.
	if srv.currentMeshID() != origMeshID {
		t.Fatalf("currentMeshID after rollback = %q, want %q", srv.currentMeshID(), origMeshID)
	}
	if !srv.meshPairing.validateSessionToken(existingBS.SessionToken) {
		t.Fatalf("existing peer token must remain valid after rollback")
	}
	gotVault, err := os.ReadFile(vaultPath)
	if err != nil || string(gotVault) != origVault {
		t.Fatalf("vault not restored after rollback: err=%v got=%q", err, string(gotVault))
	}
}

func TestActiveProfilePersistsAcrossServerRestartAndGraceTokenReturnsDiagnostic401(t *testing.T) {
	dataDir := t.TempDir()
	srv1 := New(Config{
		Version:     "0.1.0",
		NodeID:      "node_restart_test",
		Hostname:    "Restart Mac",
		DataDir:     dataDir,
		OwnerAuthFn: allowTestOwnerAuth,
	})

	meshA := srv1.currentMeshID()
	meshB := "mesh_persisted_across_restart_001"
	bsA := pairTestPeerOnServer(t, srv1, "Old Mesh iPhone", "peer_old_ios")
	if err := srv1.FlushPeers(); err != nil {
		t.Fatalf("FlushPeers: %v", err)
	}

	// Switch from Mesh A -> Mesh B.
	if _, err := srv1.switchMeshProfile(meshB, "Studio Restart Mesh"); err != nil {
		t.Fatalf("switchMeshProfile: %v", err)
	}

	// Calling authenticated endpoint with old Mesh A token must return 401 with code=mesh_profile_switched.
	rec401 := doRemoteJSON(t, srv1.Handler(), http.MethodGet, "/api/mesh/peers", "192.168.1.50:50000", bsA.SessionToken, nil)
	if rec401.Code != http.StatusUnauthorized {
		t.Fatalf("old token status = %d, want 401, body = %s", rec401.Code, rec401.Body.String())
	}
	var diag pairing.AuthFailureDiagnostic
	if err := json.Unmarshal(rec401.Body.Bytes(), &diag); err != nil {
		t.Fatalf("unmarshal 401 diag: %v", err)
	}
	if diag.Code != pairing.AuthErrCodeMeshProfileSwitched || diag.PreviousMeshID != meshA || diag.CurrentMeshID != meshB || !diag.CanRestoreBackup {
		t.Fatalf("unexpected grace diagnostic 401: %+v (want prev=%s cur=%s canRestore=true)", diag, meshA, meshB)
	}

	// Unknown random token still returns standard unauthorized.
	recUnknown := doRemoteJSON(t, srv1.Handler(), http.MethodGet, "/api/mesh/peers", "192.168.1.50:50000", "totally_unknown_token", nil)
	if recUnknown.Code != http.StatusUnauthorized {
		t.Fatalf("unknown token status = %d, want 401", recUnknown.Code)
	}
	if !strings.Contains(recUnknown.Body.String(), `"unauthorized"`) {
		t.Fatalf("expected standard unauthorized for unknown token, got %s", recUnknown.Body.String())
	}

	srv1.Close()

	// Restart a fresh Server against the same dataDir -> active-profile.json must restore meshB!
	srv2 := New(Config{
		Version:     "0.1.0",
		NodeID:      "node_restart_test",
		Hostname:    "Restart Mac",
		DataDir:     dataDir,
		OwnerAuthFn: allowTestOwnerAuth,
	})
	defer srv2.Close()

	if srv2.currentMeshID() != meshB {
		t.Fatalf("restarted server currentMeshID = %q, want %q", srv2.currentMeshID(), meshB)
	}
	infoRec := doJSON(t, hostTestHandler(srv2), http.MethodGet, "/api/info", nil)
	if infoRec.Code != http.StatusOK {
		t.Fatalf("GET /api/info status=%d body=%s", infoRec.Code, infoRec.Body.String())
	}
	var infoDoc struct {
		MeshID   string `json:"meshId"`
		MeshName string `json:"meshName"`
	}
	if err := json.Unmarshal(infoRec.Body.Bytes(), &infoDoc); err != nil {
		t.Fatalf("unmarshal /api/info: %v", err)
	}
	if infoDoc.MeshID != meshB || infoDoc.MeshName != "Studio Restart Mesh" {
		t.Fatalf("restarted /api/info meshId/meshName = %+v, want %s / Studio Restart Mesh", infoDoc, meshB)
	}
}
