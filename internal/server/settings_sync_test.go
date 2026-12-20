package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMeshSettingsSyncAuthRequired(t *testing.T) {
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "node-auth",
		Hostname: "mac-mini.local",
		DataDir:  t.TempDir(),
	})
	defer srv.Close()
	h := srv.Handler()

	// Remote unauthenticated requests must be rejected.
	for _, tc := range []struct {
		method string
		body   string
	}{
		{http.MethodGet, ""},
		{http.MethodPost, `{"version":1}`},
	} {
		req := httptest.NewRequest(tc.method, "/api/sync/settings", bytes.NewBufferString(tc.body))
		req.RemoteAddr = "198.51.100.10:50000"
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s /api/sync/settings unauthenticated status = %d, want 401", tc.method, rec.Code)
		}
	}
}

func TestMeshSettingsSyncLWWAndLocalExclusion(t *testing.T) {
	dataDir := t.TempDir()
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
		DataDir:  dataDir,
	})
	defer srv.Close()
	h := hostTestHandler(srv)

	// 1. GET /api/sync/settings excludes device-local fields and secrets.
	getRec := doJSON(t, h, http.MethodGet, "/api/sync/settings", nil)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/sync/settings status = %d, body = %s", getRec.Code, getRec.Body.String())
	}
	rawGet := getRec.Body.String()
	for _, forbidden := range []string{"localSessionToken", "hostPIN", "nodeId", "listenAddr", "dataDir", "windowSize", "displayId"} {
		if strings.Contains(rawGet, forbidden) {
			t.Fatalf("GET /api/sync/settings leaked device-local key %q: %s", forbidden, rawGet)
		}
	}

	var initial MeshSettingsEnvelope
	if err := json.Unmarshal(getRec.Body.Bytes(), &initial); err != nil {
		t.Fatalf("unmarshal initial envelope: %v", err)
	}
	if initial.Version != meshSettingsSchemaVersion ||
		initial.VaultSecurity.VaultAutoLockSeconds != defaultVaultAutoLockSeconds ||
		initial.VaultSecurity.ClipboardClearSeconds != 60 {
		t.Fatalf("unexpected initial envelope: %+v", initial)
	}

	// 2. Newer remote envelope applies and updates both shared desktop and Vault lock fields.
	lockOff := false
	bioOn := true
	t1 := "2026-12-20T10:00:00.000000000Z"
	t2 := "2026-12-20T10:05:00.000000000Z"
	newer := MeshSettingsEnvelope{
		Version:   1,
		UpdatedAt: t2,
		UpdatedBy: "macbook",
		Settings: SharedRemoteDesktopSettings{
			DefaultPreset:    "ultra",
			DefaultFPS:       120,
			AudioEnabled:     false,
			CurtainEnabled:   true,
			AllowPeerView:    true,
			AllowPeerControl: false,
		},
		VaultSecurity: VaultSecuritySyncPayload{
			VaultAutoLockSeconds:     300,
			VaultLockOnSleep:         &lockOff,
			ClipboardClearSeconds:    30,
			RequireBiometricAutofill: &bioOn,
			UpdatedAt:                t2,
			UpdatedBy:                "macbook",
		},
	}
	postRec := doJSON(t, h, http.MethodPost, "/api/sync/settings", newer)
	if postRec.Code != http.StatusOK {
		t.Fatalf("POST newer status = %d, body = %s", postRec.Code, postRec.Body.String())
	}
	var reply syncSettingsPostReply
	if err := json.Unmarshal(postRec.Body.Bytes(), &reply); err != nil {
		t.Fatalf("unmarshal reply: %v", err)
	}
	if !reply.OK || !reply.Applied {
		t.Fatalf("expected newer envelope to apply, got %+v", reply)
	}
	got := srv.settings.Get()
	if got.DefaultPreset != "ultra" || got.DefaultFPS != 120 || got.AudioEnabled || !got.CurtainEnabled || got.AllowPeerControl ||
		got.VaultAutoLockSeconds != 300 || got.VaultLockOnSleep || got.ClipboardClearSeconds != 30 {
		t.Fatalf("unexpected merged HostSettings: %+v", got)
	}

	// 3. Stale remote envelope is accepted with applied=false and does not mutate state.
	stale := newer
	stale.UpdatedAt = t1
	stale.UpdatedBy = "predator"
	stale.Settings.DefaultFPS = 15
	stale.VaultSecurity.VaultAutoLockSeconds = 1800
	staleRec := doJSON(t, h, http.MethodPost, "/api/sync/settings", stale)
	if staleRec.Code != http.StatusOK {
		t.Fatalf("POST stale status = %d, body = %s", staleRec.Code, staleRec.Body.String())
	}
	var staleReply syncSettingsPostReply
	_ = json.Unmarshal(staleRec.Body.Bytes(), &staleReply)
	if staleReply.Applied {
		t.Fatalf("expected stale envelope applied=false, got %+v", staleReply)
	}
	if srv.settings.Get().VaultAutoLockSeconds != 300 || srv.settings.Get().DefaultFPS != 120 {
		t.Fatalf("stale envelope mutated settings: %+v", srv.settings.Get())
	}

	// 4. Equal timestamp tie-breaks deterministically by updatedBy ("z-peer" > "macbook").
	tie := newer
	tie.UpdatedBy = "z-peer"
	tie.VaultSecurity.VaultAutoLockSeconds = 120
	tieRec := doJSON(t, h, http.MethodPost, "/api/sync/settings", tie)
	if tieRec.Code != http.StatusOK {
		t.Fatalf("POST tie status = %d, body = %s", tieRec.Code, tieRec.Body.String())
	}
	var tieReply syncSettingsPostReply
	_ = json.Unmarshal(tieRec.Body.Bytes(), &tieReply)
	if !tieReply.Applied || srv.settings.Get().VaultAutoLockSeconds != 120 {
		t.Fatalf("expected z-peer to win tie-break, reply=%+v settings=%+v", tieReply, srv.settings.Get())
	}

	// 5. Invalid schema version and out-of-range Vault timeout return 400.
	badVer := newer
	badVer.Version = 99
	if rec := doJSON(t, h, http.MethodPost, "/api/sync/settings", badVer); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad version status = %d, want 400", rec.Code)
	}
	badTimeout := newer
	badTimeout.VaultSecurity.VaultAutoLockSeconds = maxVaultAutoLockSeconds + 1
	if rec := doJSON(t, h, http.MethodPost, "/api/sync/settings", badTimeout); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad timeout status = %d, want 400", rec.Code)
	}

	// 6. Reloading Server preserves persisted sync metadata and prevents stale overwrite after restart.
	srvReload := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
		DataDir:  dataDir,
	})
	defer srvReload.Close()
	reloadedEnv := srvReload.settings.SyncEnvelope()
	if reloadedEnv.UpdatedAt != t2 || reloadedEnv.UpdatedBy != "z-peer" {
		t.Fatalf("sync meta not persisted across restart: %+v", reloadedEnv)
	}
}

func TestMeshSettingsPeerPropagation(t *testing.T) {
	var received atomic.Int32
	done := make(chan MeshSettingsEnvelope, 1)
	peerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/sync/settings" {
			var env MeshSettingsEnvelope
			if err := json.NewDecoder(r.Body).Decode(&env); err == nil {
				received.Add(1)
				select {
				case done <- env:
				default:
				}
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true,"applied":true}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer peerSrv.Close()

	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "node-a",
		Hostname: "node-a.local",
		DataDir:  t.TempDir(),
	})
	defer srv.Close()

	srv.meshPairing.mu.Lock()
	srv.meshPairing.putPeerLocked(&MeshPeer{
		ID:      "peer-b",
		PeerID:  "peer-b",
		HostURL: peerSrv.URL,
	})
	srv.meshPairing.mu.Unlock()

	rec := doJSON(t, hostTestHandler(srv), http.MethodPatch, "/api/settings", map[string]any{
		"defaultPreset":        "high",
		"vaultAutoLockSeconds": 450,
		"vaultLockOnSleep":     false,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH /api/settings status = %d, body = %s", rec.Code, rec.Body.String())
	}

	got := <-done
	if received.Load() != 1 {
		t.Fatalf("expected 1 push to peer, got %d", received.Load())
	}
	if got.Settings.DefaultPreset != "high" ||
		got.VaultSecurity.VaultAutoLockSeconds != 450 ||
		got.VaultSecurity.VaultLockOnSleep == nil || *got.VaultSecurity.VaultLockOnSleep ||
		got.UpdatedBy != "node-a" || got.UpdatedAt == "" {
		t.Fatalf("unexpected propagated envelope: %+v", got)
	}
}
