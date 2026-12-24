package server

import (
	"context"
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
	// Toggling requireBiometricAutofill requires host owner auth.
	srv.ownerAuthFn = func(_ context.Context, _ string) error { return nil }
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

	// 6. High-refresh 120fps setting is accepted and persisted.
	patchRec120 := doJSON(t, hostTestHandler(srvReloaded), http.MethodPatch, "/api/settings", map[string]any{
		"defaultFps": 120,
	})
	if patchRec120.Code != http.StatusOK {
		t.Fatalf("PATCH defaultFps=120 status = %d, body = %s", patchRec120.Code, patchRec120.Body.String())
	}
	var updated120 HostSettings
	_ = json.Unmarshal(patchRec120.Body.Bytes(), &updated120)
	if updated120.DefaultFPS != 120 {
		t.Fatalf("expected defaultFps=120, got %d", updated120.DefaultFPS)
	}
}

func TestHostSettingsPatchRequireBiometricAutofillRequiresOwnerAuth(t *testing.T) {
	dataDir := t.TempDir()
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "node-settings-auth",
		Hostname: "win-host.local",
		DataDir:  dataDir,
	})
	h := hostTestHandler(srv)

	var calls int
	var lastReason string
	var authErr error
	srv.ownerAuthFn = func(_ context.Context, reason string) error {
		calls++
		lastReason = reason
		return authErr
	}

	// Non-biometric setting changes must NOT invoke host owner auth.
	rec := doJSON(t, h, http.MethodPatch, "/api/settings", map[string]any{
		"defaultFps":   30,
		"audioEnabled": false,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("non-biometric PATCH status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if calls != 0 {
		t.Fatalf("expected 0 owner auth calls for non-biometric patch, got %d", calls)
	}

	// No-op patch (already true -> true) must NOT invoke host owner auth.
	recNoop := doJSON(t, h, http.MethodPatch, "/api/settings", map[string]any{
		"requireBiometricAutofill": true,
	})
	if recNoop.Code != http.StatusOK || calls != 0 {
		t.Fatalf("no-op PATCH status=%d calls=%d, want 200 and 0 calls", recNoop.Code, calls)
	}

	// Cancelled host owner auth (e.g. Windows Hello PIN / Touch ID / polkit dismissed) blocks disabling and preserves state.
	authErr = ErrOwnerAuthCancelled
	recCancel := doJSON(t, h, http.MethodPatch, "/api/settings", map[string]any{
		"requireBiometricAutofill": false,
	})
	if recCancel.Code != http.StatusForbidden {
		t.Fatalf("cancelled PATCH status = %d, want 403, body = %s", recCancel.Code, recCancel.Body.String())
	}
	var errResp map[string]string
	_ = json.Unmarshal(recCancel.Body.Bytes(), &errResp)
	if errResp["code"] != "owner_auth_cancelled" {
		t.Fatalf("expected code=owner_auth_cancelled, got %+v", errResp)
	}
	if calls != 1 || lastReason != "disable biometric autofill confirmation" {
		t.Fatalf("unexpected auth call: calls=%d reason=%q", calls, lastReason)
	}
	if !srv.settings.Get().RequireBiometricAutofill {
		t.Fatalf("expected RequireBiometricAutofill to remain true after cancelled auth")
	}

	// Unavailable host owner auth fails closed and preserves state.
	authErr = ErrOwnerAuthUnavailable
	recUnavail := doJSON(t, h, http.MethodPatch, "/api/settings", map[string]any{
		"requireBiometricAutofill": false,
	})
	if recUnavail.Code != http.StatusForbidden {
		t.Fatalf("unavailable PATCH status = %d, want 403", recUnavail.Code)
	}
	if !srv.settings.Get().RequireBiometricAutofill {
		t.Fatalf("expected RequireBiometricAutofill to remain true when owner auth unavailable")
	}

	// Approved host owner auth persists disabling, and re-enabling also requires confirmation.
	authErr = nil
	recDisable := doJSON(t, h, http.MethodPatch, "/api/settings", map[string]any{
		"requireBiometricAutofill": false,
	})
	if recDisable.Code != http.StatusOK || srv.settings.Get().RequireBiometricAutofill {
		t.Fatalf("disable PATCH failed: status=%d val=%v", recDisable.Code, srv.settings.Get().RequireBiometricAutofill)
	}

	recEnable := doJSON(t, h, http.MethodPatch, "/api/settings", map[string]any{
		"requireBiometricAutofill": true,
	})
	if recEnable.Code != http.StatusOK || !srv.settings.Get().RequireBiometricAutofill {
		t.Fatalf("enable PATCH failed: status=%d val=%v", recEnable.Code, srv.settings.Get().RequireBiometricAutofill)
	}
	if lastReason != "enable biometric autofill confirmation" {
		t.Fatalf("expected enable reason, got %q", lastReason)
	}
}
