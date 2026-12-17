package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestHostSettingsGetPatchValidateAndPersist(t *testing.T) {
	dataDir := t.TempDir()
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "node-settings",
		Hostname: "mac-mini.local",
		DataDir:  dataDir,
	})
	h := hostTestHandler(srv)

	// 1. GET /api/settings returns defaults.
	rec := doJSON(t, h, http.MethodGet, "/api/settings", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/settings status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got HostSettings
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal defaults: %v", err)
	}
	want := defaultHostSettings()
	if got != want {
		t.Fatalf("default settings = %+v, want %+v", got, want)
	}
	if got.DefaultFPS != 60 || !got.AudioEnabled {
		t.Fatalf("expected default 60fps and audioEnabled=true, got %+v", got)
	}

	// 2. PATCH /api/settings supports partial updates (including explicit 30fps / audioEnabled=false) and preserves untouched fields.
	patchRec := doJSON(t, h, http.MethodPatch, "/api/settings", map[string]any{
		"defaultPreset":         "high",
		"defaultFps":            30,
		"audioEnabled":          false,
		"clipboardClearSeconds": 120,
	})
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH /api/settings status = %d, body = %s", patchRec.Code, patchRec.Body.String())
	}
	var updated HostSettings
	if err := json.Unmarshal(patchRec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("unmarshal updated: %v", err)
	}
	if updated.DefaultPreset != "high" || updated.DefaultFPS != 30 || updated.AudioEnabled ||
		updated.CurtainEnabled != false || updated.AllowPeerView != true || updated.AllowPeerControl != true ||
		updated.RequireBiometricAutofill != true || updated.ClipboardClearSeconds != 120 {
		t.Fatalf("unexpected patched settings: %+v", updated)
	}

	// Verify file persisted to <dataDir>/settings.json.
	if _, err := os.Stat(filepath.Join(dataDir, settingsFilename)); err != nil {
		t.Fatalf("expected settings.json on disk: %v", err)
	}

	// 3. Invalid patch values return 400 and do not mutate stored settings.
	invalidCases := []map[string]any{
		{"defaultPreset": "extreme"},
		{"defaultFps": 45},
		{"clipboardClearSeconds": -1},
		{"clipboardClearSeconds": 301},
	}
	for _, tc := range invalidCases {
		badRec := doJSON(t, h, http.MethodPatch, "/api/settings", tc)
		if badRec.Code != http.StatusBadRequest {
			t.Fatalf("PATCH %+v status = %d, want 400", tc, badRec.Code)
		}
	}

	// 4. Boundary valid values (0s clipboard, 15fps, ultra preset, booleans toggled false).
	patchRec2 := doJSON(t, h, http.MethodPatch, "/api/settings", map[string]any{
		"defaultPreset":            "ultra",
		"defaultFps":               15,
		"audioEnabled":             true,
		"curtainEnabled":           true,
		"allowPeerControl":         false,
		"requireBiometricAutofill": false,
		"clipboardClearSeconds":    0,
	})
	if patchRec2.Code != http.StatusOK {
		t.Fatalf("boundary PATCH status = %d, body = %s", patchRec2.Code, patchRec2.Body.String())
	}

	// 5. Reload Server from same dataDir and verify persisted settings.
	srvReloaded := New(Config{
		Version:  "0.1.0",
		NodeID:   "node-settings",
		Hostname: "mac-mini.local",
		DataDir:  dataDir,
	})
	reloadRec := doJSON(t, hostTestHandler(srvReloaded), http.MethodGet, "/api/settings", nil)
	if reloadRec.Code != http.StatusOK {
		t.Fatalf("reloaded GET /api/settings status = %d", reloadRec.Code)
	}
	var reloaded HostSettings
	_ = json.Unmarshal(reloadRec.Body.Bytes(), &reloaded)
	if reloaded.DefaultPreset != "ultra" || reloaded.DefaultFPS != 15 || !reloaded.AudioEnabled ||
		!reloaded.CurtainEnabled || reloaded.AllowPeerControl || reloaded.RequireBiometricAutofill ||
		reloaded.ClipboardClearSeconds != 0 {
		t.Fatalf("unexpected reloaded settings: %+v", reloaded)
	}
}
