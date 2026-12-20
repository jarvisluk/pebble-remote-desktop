package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-kit/vault"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

type testProber struct {
	mu      sync.Mutex
	focuses []autofill.FocusContext
	idx     int
}

func (p *testProber) ProbeFocus(_ context.Context, _ autofill.ContextProbeRequest) (autofill.FocusContext, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.focuses) == 0 {
		return autofill.FocusContext{TargetNodeID: "test-node", ProbedAt: time.Now().UTC()}, nil
	}
	i := p.idx
	if i >= len(p.focuses) {
		i = len(p.focuses) - 1
	}
	p.idx++
	return p.focuses[i], nil
}

type testInjector struct {
	mu    sync.Mutex
	typed []string
	keys  []string
}

func (inj *testInjector) TypeText(_ context.Context, b []byte) error {
	inj.mu.Lock()
	defer inj.mu.Unlock()
	inj.typed = append(inj.typed, string(b))
	return nil
}

func (inj *testInjector) PressKey(_ context.Context, k string) error {
	inj.mu.Lock()
	defer inj.mu.Unlock()
	inj.keys = append(inj.keys, k)
	return nil
}

func allowTestOwnerAuth(_ context.Context, _ string) error {
	return nil
}

// hostTestHandler wraps srv.Handler() with the server's real per-process localSessionToken
// cookie on loopback requests, simulating a same-origin local host browser session.
func hostTestHandler(srv *Server) http.Handler {
	base := srv.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.RemoteAddr == "" {
			r.RemoteAddr = "127.0.0.1:12345"
		}
		if _, err := r.Cookie(localSessionCookieName); err != nil &&
			r.Header.Get("Authorization") == "" &&
			r.Header.Get(localTokenHeaderName) == "" {
			r.AddCookie(&http.Cookie{Name: localSessionCookieName, Value: srv.LocalSessionToken()})
		}
		base.ServeHTTP(w, r)
	})
}

func newTestServer(t *testing.T, prober autofill.ContextProber, injector autofill.KeystrokeInjector) (*Server, func()) {
	t.Helper()
	tmpDir := t.TempDir()
	store, err := bridge.NewFileVaultStore(filepath.Join(tmpDir, "vault.json"))
	if err != nil {
		t.Fatalf("NewFileVaultStore: %v", err)
	}
	vSvc, err := vault.NewService(vault.ServiceOptions{
		StateDir:       tmpDir,
		Store:          store,
		HostIDProvider: func() string { return "test-node" },
	})
	if err != nil {
		t.Fatalf("vault.NewService: %v", err)
	}
	auditSink := bridge.NewRingAuditSink(64)
	afEngine := autofill.NewEngine(autofill.EngineConfig{
		Prober:   prober,
		Secrets:  bridge.NewVaultSecretProvider(vSvc),
		Injector: injector,
		Audit:    auditSink,
	})
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "test-node",
		Hostname: "mac-mini.local",
		Vault:    vSvc,
		Autofill: afEngine,
		Prober:   prober,
		Audit:    auditSink,
		PermissionsFn: func(context.Context) PermissionsSummary {
			return PermissionsSummary{ScreenRecording: true, Accessibility: true}
		},
		DisplaysFn: func(context.Context) []DisplayInfo {
			return []DisplayInfo{{ID: "main", Name: "Primary Display", Width: 2560, Height: 1440, Primary: true}}
		},
		OwnerAuthFn: allowTestOwnerAuth,
	})
	return srv, func() { srv.Close(); vSvc.Close() }
}

func doJSON(t *testing.T, handler http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Host = "127.0.0.1:7890"
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://127.0.0.1:7890")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestHealthAndInfoEndpoints(t *testing.T) {
	srv, cleanup := newTestServer(t, &testProber{}, &testInjector{})
	defer cleanup()
	h := hostTestHandler(srv)

	// GET /api/health
	rec := doJSON(t, h, http.MethodGet, "/api/health", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/health status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var health map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatalf("unmarshal health: %v", err)
	}
	if health["ok"] != true || health["app"] != "pebble-remote-desktop" || health["version"] != "0.1.0" {
		t.Fatalf("unexpected health payload: %+v", health)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "http://127.0.0.1:7890" {
		t.Fatalf("expected localhost CORS header, got %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}

	// GET /api/info
	rec = doJSON(t, h, http.MethodGet, "/api/info", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/info status = %d", rec.Code)
	}
	var info struct {
		Hostname    string             `json:"hostname"`
		OS          string             `json:"os"`
		Arch        string             `json:"arch"`
		NodeID      string             `json:"nodeId"`
		Permissions PermissionsSummary `json:"permissions"`
		Displays    []DisplayInfo      `json:"displays"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatalf("unmarshal info: %v", err)
	}
	if info.Hostname != "mac-mini.local" || info.NodeID != "test-node" || !info.Permissions.ScreenRecording || len(info.Displays) != 1 {
		t.Fatalf("unexpected info payload: %+v", info)
	}

	// GET /api/desktop/displays
	rec = doJSON(t, h, http.MethodGet, "/api/desktop/displays", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/desktop/displays status = %d", rec.Code)
	}
}

func TestVaultCRUDAndTOTPNoSecretLeak(t *testing.T) {
	srv, cleanup := newTestServer(t, &testProber{}, &testInjector{})
	defer cleanup()
	h := hostTestHandler(srv)

	secretPass := "UltraSecretPassword!99"
	totpSeed := "JBSWY3DPEHPK3PXP"

	// POST /api/vault/items
	rec := doJSON(t, h, http.MethodPost, "/api/vault/items", map[string]any{
		"kind":       "website_login",
		"title":      "GitHub",
		"url":        "https://github.com/login",
		"username":   "jarvisluk",
		"password":   secretPass,
		"totpSecret": totpSeed,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/vault/items status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), secretPass) || strings.Contains(rec.Body.String(), totpSeed) {
		t.Fatalf("POST response leaked plaintext secret: %s", rec.Body.String())
	}
	var created VaultItemDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal created item: %v", err)
	}
	if created.ID == "" || !created.HasTOTP || created.Username != "jarvisluk" {
		t.Fatalf("unexpected created item: %+v", created)
	}

	// GET /api/vault/items
	rec = doJSON(t, h, http.MethodGet, "/api/vault/items", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/vault/items status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), secretPass) || strings.Contains(rec.Body.String(), totpSeed) {
		t.Fatalf("GET /api/vault/items leaked plaintext secret")
	}
	var listResp struct {
		Items []VaultItemDTO `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	if len(listResp.Items) != 1 || listResp.Items[0].ID != created.ID {
		t.Fatalf("unexpected vault list: %+v", listResp.Items)
	}

	// GET /api/vault/items/{id}/totp
	rec = doJSON(t, h, http.MethodGet, "/api/vault/items/"+created.ID+"/totp", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET totp status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var totpResp struct {
		Code         string `json:"code"`
		RemainingSec int    `json:"remainingSec"`
		Period       int    `json:"period"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &totpResp); err != nil {
		t.Fatalf("unmarshal totp: %v", err)
	}
	if len(totpResp.Code) != 6 || totpResp.Period != 30 || totpResp.RemainingSec <= 0 {
		t.Fatalf("unexpected totp response: %+v", totpResp)
	}

	// DELETE /api/vault/items/{id}
	rec = doJSON(t, h, http.MethodDelete, "/api/vault/items/"+created.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE item status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodGet, "/api/vault/items", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal list after delete: %v", err)
	}
	if len(listResp.Items) != 0 {
		t.Fatalf("expected 0 items after delete, got %d", len(listResp.Items))
	}
}

func TestAutofillHTTPFlowEndToEnd(t *testing.T) {
	secureFocus := autofill.FocusContext{
		App:           "SecurityAgent",
		BundleID:      "com.apple.SecurityAgent",
		WindowTitle:   "Authentication Required",
		FocusedRole:   "AXSecureTextField",
		FocusedLabel:  "Password",
		IsSecureField: true,
		TargetNodeID:  "test-node",
		ProbedAt:      time.Now().UTC(),
	}
	prober := &testProber{focuses: []autofill.FocusContext{secureFocus, secureFocus, secureFocus}}
	injector := &testInjector{}

	srv, cleanup := newTestServer(t, prober, injector)
	defer cleanup()
	h := hostTestHandler(srv)

	// Seed an OS password in the vault.
	osPass := "mac-sudo-secret-42"
	rec := doJSON(t, h, http.MethodPost, "/api/vault/items", map[string]any{
		"kind":         "system_key",
		"subtype":      "os_password",
		"title":        "Mac Mini sudo",
		"username":     "zippy",
		"password":     osPass,
		"targetNodeId": "test-node",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create os_password status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var created VaultItemDTO
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	// 1. POST /api/autofill/probe
	rec = doJSON(t, h, http.MethodPost, "/api/autofill/probe", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("probe status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var probeResp struct {
		Focus         autofill.FocusContext `json:"focus"`
		IsSecureField bool                  `json:"isSecureField"`
		FocusHash     string                `json:"focusHash"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &probeResp); err != nil {
		t.Fatalf("unmarshal probe: %v", err)
	}
	if !probeResp.IsSecureField || probeResp.FocusHash == "" {
		t.Fatalf("unexpected probe response: %+v", probeResp)
	}

	// 2. POST /api/autofill/match
	rec = doJSON(t, h, http.MethodPost, "/api/autofill/match", map[string]any{
		"focus": probeResp.Focus,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("match status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var matchResp struct {
		Focus         autofill.FocusContext `json:"focus"`
		IsSecureField bool                  `json:"isSecureField"`
		Match         autofill.MatchResult  `json:"match"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &matchResp); err != nil {
		t.Fatalf("unmarshal match: %v", err)
	}
	if !matchResp.Match.IsOSAuthContext || len(matchResp.Match.Candidates) != 1 || matchResp.Match.Candidates[0].Item.ID != created.ID {
		t.Fatalf("unexpected match response: %+v", matchResp.Match)
	}

	// 3. POST /api/autofill/challenge
	rec = doJSON(t, h, http.MethodPost, "/api/autofill/challenge", map[string]any{
		"itemId":       created.ID,
		"mode":         "password_only",
		"focus":        probeResp.Focus,
		"targetNodeId": "test-node",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("challenge status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var chResp struct {
		Challenge autofill.FillChallenge `json:"challenge"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &chResp); err != nil {
		t.Fatalf("unmarshal challenge: %v", err)
	}
	if chResp.Challenge.ChallengeID == "" || chResp.Challenge.Nonce == "" {
		t.Fatalf("unexpected challenge: %+v", chResp.Challenge)
	}

	// 4. POST /api/autofill/execute
	rec = doJSON(t, h, http.MethodPost, "/api/autofill/execute", map[string]any{
		"challengeId":  chResp.Challenge.ChallengeID,
		"nonce":        chResp.Challenge.Nonce,
		"itemId":       created.ID,
		"targetNodeId": "test-node",
		"mode":         "password_only",
		"confirmedBy":  "user:jarvis",
		"submit":       true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("execute status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var execResp struct {
		Result autofill.FillExecuteResult `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &execResp); err != nil {
		t.Fatalf("unmarshal execute: %v", err)
	}
	if !execResp.Result.Success || execResp.Result.Receipt == nil || execResp.Result.Receipt.ClipboardTouched {
		t.Fatalf("unexpected execute result: %+v", execResp.Result)
	}
	if len(injector.typed) != 1 || injector.typed[0] != osPass {
		t.Fatalf("expected osPass injected, got %v", injector.typed)
	}
	if len(injector.keys) != 1 || injector.keys[0] != "Enter" {
		t.Fatalf("expected Enter pressed, got %v", injector.keys)
	}

	// 5. GET /api/autofill/audit
	rec = doJSON(t, h, http.MethodGet, "/api/autofill/audit", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("audit status = %d", rec.Code)
	}
	var auditResp struct {
		Events []autofill.AuditEvent `json:"events"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &auditResp); err != nil {
		t.Fatalf("unmarshal audit: %v", err)
	}
	if len(auditResp.Events) != 2 || auditResp.Events[0].Action != "fill_succeeded" {
		t.Fatalf("unexpected audit events: %+v", auditResp.Events)
	}
}

func TestLANCORSMiddleware(t *testing.T) {
	srv, cleanup := newTestServer(t, &testProber{}, &testInjector{})
	defer cleanup()
	h := srv.Handler()

	// Exact same-origin requests are allowed and reflected.
	sameOriginCases := []struct {
		host   string
		origin string
	}{
		{"localhost:7890", "http://localhost:7890"},
		{"127.0.0.1:7890", "http://127.0.0.1:7890"},
		{"192.168.1.50:7890", "http://192.168.1.50:7890"},
		{"mac-mini.local:7890", "http://mac-mini.local:7890"},
	}
	for _, tc := range sameOriginCases {
		req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		req.Host = tc.host
		req.Header.Set("Origin", tc.origin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET host=%q origin=%q: status = %d", tc.host, tc.origin, rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != tc.origin {
			t.Fatalf("GET host=%q origin=%q: ACAO = %q, want %q", tc.host, tc.origin, got, tc.origin)
		}

		optReq := httptest.NewRequest(http.MethodOptions, "/api/health", nil)
		optReq.Host = tc.host
		optReq.Header.Set("Origin", tc.origin)
		optRec := httptest.NewRecorder()
		h.ServeHTTP(optRec, optReq)
		if optRec.Code != http.StatusNoContent {
			t.Fatalf("OPTIONS host=%q origin=%q: status = %d", tc.host, tc.origin, optRec.Code)
		}
		if got := optRec.Header().Get("Access-Control-Allow-Origin"); got != tc.origin {
			t.Fatalf("OPTIONS host=%q origin=%q: ACAO = %q, want %q", tc.host, tc.origin, got, tc.origin)
		}
	}

	// Native clients with empty Origin pass through cleanly.
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Host = "127.0.0.1:7890"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET with empty origin: status = %d", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("GET with empty origin: unexpected ACAO %q", got)
	}

	// Cross-origin requests (including RFC1918, CGNAT, different ports, and external sites)
	// must NOT receive Access-Control-Allow-Origin.
	disallowed := []string{
		"https://evil.example.com",
		"http://192.168.1.50:7890",
		"http://10.0.0.12:3000",
		"http://172.16.5.2:7890",
		"http://100.64.1.10:7890",
		"http://localhost:3000",
		"http://.local:7890",
		"javascript://localhost",
	}
	for _, origin := range disallowed {
		req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		req.Host = "127.0.0.1:7890"
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("cross-origin %q against host 127.0.0.1:7890 should not be reflected, got ACAO=%q", origin, got)
		}
	}
}

func TestPermissionsSummaryUnknownJSONAndDegradation(t *testing.T) {
	// JSON serialization omits unknown when false and includes it when true.
	knownJSON := string(appendPermissionsSummaryJSON(nil, PermissionsSummary{
		Platform:        "darwin",
		Required:        true,
		ScreenRecording: false,
		Accessibility:   false,
		Unknown:         false,
	}))
	if strings.Contains(knownJSON, `"unknown"`) {
		t.Fatalf("expected unknown omitted when false, got %s", knownJSON)
	}

	unknownJSON := string(appendPermissionsSummaryJSON(nil, PermissionsSummary{
		Platform:        "darwin",
		Required:        true,
		ScreenRecording: false,
		Accessibility:   false,
		Unknown:         true,
	}))
	if !strings.Contains(unknownJSON, `"unknown":true`) {
		t.Fatalf("expected unknown:true when true, got %s", unknownJSON)
	}

	// Local inspection returning nil/error on a required platform degrades to Unknown: true
	// rather than asserting TCC permissions are denied.
	srv, cleanup := newTestServer(t, &testProber{}, &testInjector{})
	defer cleanup()
	srv.permissionsFn = nil
	srv.listPermissionsFn = func(_ context.Context) (*desktop.PermissionsResponse, error) {
		return nil, context.DeadlineExceeded
	}
	got := srv.getPermissions(context.Background())
	if got.Required && !got.Unknown {
		t.Fatalf("expected Unknown=true when local permissions probe fails on required platform, got %+v", got)
	}

	// Successful local inspection with granted permissions clears Unknown.
	srv.listPermissionsFn = func(_ context.Context) (*desktop.PermissionsResponse, error) {
		return &desktop.PermissionsResponse{
			Platform: "darwin",
			Items: []desktop.PermissionItem{
				{ID: "screen_recording", Status: "granted"},
				{ID: "accessibility", Status: "granted"},
			},
		}, nil
	}
	got = srv.getPermissions(context.Background())
	if got.Unknown {
		t.Fatalf("expected Unknown=false on successful permissions probe, got %+v", got)
	}
}
