package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func TestBootstrapAndDiagnosticsEndpoints(t *testing.T) {
	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case "/api/vault/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"unlocked": true, "totalItems": 12})
		case "/api/cluster/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"selfHostId": "host-1", "peers": []any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockDaemon.Close()

	srv, cleanup := newTestServer(t, &testProber{}, &testInjector{})
	defer cleanup()
	srv.pebbleClient = bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL:    mockDaemon.URL,
		Token:      "tok",
		HTTPClient: mockDaemon.Client(),
	})
	_ = srv.audit.RecordAudit(context.Background(), autofill.AuditEvent{
		Action: "fill_succeeded",
	})
	srv.ownerAuthFn = allowTestOwnerAuth
	h := hostTestHandler(srv)

	// Create 1 invite (maxUses=2 so it remains active after 1 join) and pair 1 peer via approval.
	invRec := doJSON(t, h, http.MethodPost, "/api/mesh/invites", map[string]any{"maxUses": 2})
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)
	u, _ := url.Parse(invResp.Invite.URI)
	_ = completeApprovedJoin(t, srv, "192.168.1.91:5000", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      u.Query().Get("token"),
		"deviceName": "Pixel 9",
		"os":         "android",
	})

	// 1. GET /api/bootstrap
	bsRec := doJSON(t, h, http.MethodGet, "/api/bootstrap", nil)
	if bsRec.Code != http.StatusOK {
		t.Fatalf("GET /api/bootstrap status = %d, body = %s", bsRec.Code, bsRec.Body.String())
	}
	var bs struct {
		Info         map[string]any     `json:"info"`
		Capabilities HostCapabilities   `json:"capabilities"`
		Permissions  PermissionsSummary `json:"permissions"`
		Peers        []MeshPeer         `json:"peers"`
		VaultStatus  map[string]any     `json:"vaultStatus"`
		Settings     HostSettings       `json:"settings"`
	}
	if err := json.Unmarshal(bsRec.Body.Bytes(), &bs); err != nil {
		t.Fatalf("unmarshal bootstrap: %v", err)
	}
	if bs.Info["hostname"] != "mac-mini.local" || !bs.Capabilities.H264 || !bs.Capabilities.PebbleLinked ||
		!bs.Capabilities.Autofill || !bs.Capabilities.Files || !bs.Permissions.ScreenRecording ||
		len(bs.Peers) != 1 || bs.VaultStatus["totalItems"] != float64(12) || bs.Settings.DefaultPreset != "auto" {
		t.Fatalf("unexpected bootstrap payload: %+v", bs)
	}

	// 2. GET /api/diagnostics
	diagRec := doJSON(t, h, http.MethodGet, "/api/diagnostics", nil)
	if diagRec.Code != http.StatusOK {
		t.Fatalf("GET /api/diagnostics status = %d, body = %s", diagRec.Code, diagRec.Body.String())
	}
	var diag DiagnosticsResponse
	if err := json.Unmarshal(diagRec.Body.Bytes(), &diag); err != nil {
		t.Fatalf("unmarshal diagnostics: %v", err)
	}
	if diag.App != AppName || diag.Version != "0.1.0" || diag.Hostname != "mac-mini.local" ||
		!diag.PebbleLinked || !diag.PebbleDaemonReachable ||
		diag.PairedPeerCount != 1 || diag.ActiveInviteCount != 1 ||
		diag.VaultItemCount != 12 || diag.AuditEventCount != 1 {
		t.Fatalf("unexpected diagnostics payload: %+v", diag)
	}
}

func TestEventsSSEBroadcastsAndHeartbeat(t *testing.T) {
	t.Parallel()
	srv, cleanup := newTestServer(t, &testProber{}, &testInjector{})
	defer cleanup()
	srv.sseHeartbeatInterval = 25 * time.Millisecond

	ts := httptest.NewServer(hostTestHandler(srv))
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("new SSE req: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/events failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("SSE Content-Type = %q, want text/event-stream", ct)
	}

	lines := make(chan string, 64)
	go func() {
		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
		close(lines)
	}()

	// Wait for initial : connected comment so subscription is active.
	select {
	case line := <-lines:
		if line != ": connected" {
			t.Fatalf("first SSE line = %q, want ': connected'", line)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for SSE connected comment")
	}

	// Trigger settings_changed, peers_updated (invite create + delete), and vault_changed.
	_, _ = http.DefaultClient.Do(mustNewReq(t, http.MethodPatch, ts.URL+"/api/settings", `{"defaultFps":60}`))
	invResp, err := http.Post(ts.URL+"/api/mesh/invites", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("create invite: %v", err)
	}
	var invPayload struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.NewDecoder(invResp.Body).Decode(&invPayload)
	invResp.Body.Close()

	delInvResp, _ := http.DefaultClient.Do(mustNewReq(t, http.MethodDelete, ts.URL+"/api/mesh/invites/"+invPayload.Invite.ID, ""))
	if delInvResp != nil {
		delInvResp.Body.Close()
	}

	vResp, err := http.Post(ts.URL+"/api/vault/items", "application/json", strings.NewReader(`{"kind":"website_login","title":"SSE Test","url":"https://example.com","username":"u","password":"p"}`))
	if err != nil {
		t.Fatalf("create vault item: %v", err)
	}
	vResp.Body.Close()

	seen := map[string]bool{}
	seenKeepalive := false
	deadline := time.After(3 * time.Second)
	for !(seen["settings_changed"] && seen["peers_updated"] && seen["vault_changed"] && seenKeepalive) {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("SSE stream closed early; seen=%+v keepalive=%v", seen, seenKeepalive)
			}
			if line == ": keepalive" {
				seenKeepalive = true
			}
			if strings.HasPrefix(line, "event: ") {
				seen[strings.TrimSpace(strings.TrimPrefix(line, "event: "))] = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for SSE events; seen=%+v keepalive=%v", seen, seenKeepalive)
		}
	}
}

func mustNewReq(t *testing.T, method, rawURL, body string) *http.Request {
	t.Helper()
	var r *http.Request
	var err error
	if body != "" {
		r, err = http.NewRequest(method, rawURL, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r, err = http.NewRequest(method, rawURL, nil)
	}
	if err != nil {
		t.Fatalf("new req: %v", err)
	}
	return r
}

func TestMeshInviteRevocationEndpoint(t *testing.T) {
	srv, cleanup := newTestServer(t, &testProber{}, &testInjector{})
	defer cleanup()
	h := hostTestHandler(srv)

	invRec := doJSON(t, h, http.MethodPost, "/api/mesh/invites", nil)
	if invRec.Code != http.StatusCreated {
		t.Fatalf("create invite status = %d", invRec.Code)
	}
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)
	u, _ := url.Parse(invResp.Invite.URI)
	token := u.Query().Get("token")

	// DELETE /api/mesh/invites/{id} revokes the invite.
	delRec := doJSON(t, h, http.MethodDelete, "/api/mesh/invites/"+invResp.Invite.ID, nil)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE invite status = %d, body = %s", delRec.Code, delRec.Body.String())
	}

	// Deleting again returns 404.
	delAgain := doJSON(t, h, http.MethodDelete, "/api/mesh/invites/"+invResp.Invite.ID, nil)
	if delAgain.Code != http.StatusNotFound {
		t.Fatalf("DELETE missing invite status = %d, want 404", delAgain.Code)
	}

	// Joining with revoked invite must fail with 401.
	joinRec := doJSON(t, h, http.MethodPost, "/api/mesh/join", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      token,
		"deviceName": "Late Device",
	})
	if joinRec.Code != http.StatusUnauthorized {
		t.Fatalf("join revoked invite status = %d, want 401", joinRec.Code)
	}
}

func TestRemoteProxyDisplaysAutofillAndFiles(t *testing.T) {
	var hitPaths []string
	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitPaths = append(hitPaths, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/desktop/displays":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"displays": []DisplayInfo{
					{ID: "d1", Name: "Studio Display", Width: 5120, Height: 2880, Primary: true},
					{ID: "d2", Name: "LG 4K", Width: 3840, Height: 2160, Primary: false},
				},
			})
		case "/api/autofill/probe":
			_ = json.NewEncoder(w).Encode(map[string]any{"isSecureField": true, "focusHash": "remote-hash"})
		case "/api/autofill/audit":
			_ = json.NewEncoder(w).Encode(map[string]any{"events": []any{}})
		case "/api/desktop/v2/files":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "files": []map[string]any{{"name": "remote.txt", "size": 10}}})
		case "/api/desktop/v2/files/remote.txt":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte("remote-file-body"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockDaemon.Close()

	srv, cleanup := newTestServer(t, &testProber{}, &testInjector{})
	defer cleanup()
	srv.pebbleClient = bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL:    mockDaemon.URL,
		Token:      "tok",
		HTTPClient: mockDaemon.Client(),
	})
	h := hostTestHandler(srv)

	// 1. Remote displays proxy
	dRec := doJSON(t, h, http.MethodGet, "/api/desktop/displays?target=host:predator-a0c1", nil)
	if dRec.Code != http.StatusOK || !strings.Contains(dRec.Body.String(), "Studio Display") || !strings.Contains(dRec.Body.String(), "LG 4K") {
		t.Fatalf("remote displays failed: code=%d body=%s", dRec.Code, dRec.Body.String())
	}

	// 2. Remote autofill probe & audit proxy
	pRec := doJSON(t, h, http.MethodPost, "/api/autofill/probe?target=host:predator-a0c1", nil)
	if pRec.Code != http.StatusOK || !strings.Contains(pRec.Body.String(), "remote-hash") {
		t.Fatalf("remote autofill probe failed: code=%d body=%s", pRec.Code, pRec.Body.String())
	}
	aRec := doJSON(t, h, http.MethodGet, "/api/autofill/audit?target=host:predator-a0c1", nil)
	if aRec.Code != http.StatusOK {
		t.Fatalf("remote autofill audit failed: code=%d body=%s", aRec.Code, aRec.Body.String())
	}

	// 3. Remote files list & download proxy
	fList := doJSON(t, h, http.MethodGet, "/api/desktop/v2/files?target=host:predator-a0c1", nil)
	if fList.Code != http.StatusOK || !strings.Contains(fList.Body.String(), "remote.txt") {
		t.Fatalf("remote files list failed: code=%d body=%s", fList.Code, fList.Body.String())
	}
	fDL := doJSON(t, h, http.MethodGet, "/api/desktop/v2/files/remote.txt?target=host:predator-a0c1", nil)
	if fDL.Code != http.StatusOK || fDL.Body.String() != "remote-file-body" {
		t.Fatalf("remote files download failed: code=%d body=%s", fDL.Code, fDL.Body.String())
	}

	// 4. Unlinked server rejects remote target on displays, autofill, and files with 503.
	standalone, cleanup2 := newTestServer(t, &testProber{}, &testInjector{})
	defer cleanup2()
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/desktop/displays?target=host:predator-a0c1"},
		{http.MethodPost, "/api/autofill/probe?target=host:predator-a0c1"},
		{http.MethodGet, "/api/desktop/v2/files?target=host:predator-a0c1"},
		{http.MethodGet, "/api/desktop/v2/files/a.txt?target=host:predator-a0c1"},
	} {
		rec := doJSON(t, hostTestHandler(standalone), tc.method, tc.path, nil)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("standalone %s %s status = %d, want 503", tc.method, tc.path, rec.Code)
		}
	}
}

func TestVaultItemDTOExtendedFields(t *testing.T) {
	srv, cleanup := newTestServer(t, &testProber{}, &testInjector{})
	defer cleanup()
	h := hostTestHandler(srv)

	// 1. SSH key item with sshHost, sshPort, tags, note.
	recSSH := doJSON(t, h, http.MethodPost, "/api/vault/items", map[string]any{
		"kind":        "ssh_key",
		"title":       "Prod Bastion",
		"username":    "ubuntu",
		"sshHost":     "10.0.0.5",
		"sshPort":     2222,
		"generateSsh": true,
		"tags":        []string{"prod", "infra"},
		"note":        "private ops note",
	})
	if recSSH.Code != http.StatusCreated {
		t.Fatalf("create ssh_key item status = %d, body = %s", recSSH.Code, recSSH.Body.String())
	}
	if strings.Contains(recSSH.Body.String(), "private ops note") {
		t.Fatalf("VaultItemDTO leaked encrypted note: %s", recSSH.Body.String())
	}
	var sshDTO VaultItemDTO
	if err := json.Unmarshal(recSSH.Body.Bytes(), &sshDTO); err != nil {
		t.Fatalf("unmarshal ssh dto: %v", err)
	}
	if sshDTO.SSHHost != "10.0.0.5" || sshDTO.SSHPort != 2222 || len(sshDTO.Tags) != 2 || !sshDTO.HasNote {
		t.Fatalf("unexpected SSH VaultItemDTO: %+v", sshDTO)
	}

	// 2. system_key / api_env item with subkind, envKeys, tags, note.
	recEnv := doJSON(t, h, http.MethodPost, "/api/vault/items", map[string]any{
		"kind":    "system_key",
		"subkind": "api_env",
		"title":   "OpenAI Prod",
		"tags":    []string{"ai", "prod"},
		"env":     map[string]string{"OPENAI_API_KEY": "sk-super-secret-val"},
		"note":    "rotate monthly",
	})
	if recEnv.Code != http.StatusCreated {
		t.Fatalf("create api_env item status = %d, body = %s", recEnv.Code, recEnv.Body.String())
	}
	if strings.Contains(recEnv.Body.String(), "sk-super-secret-val") || strings.Contains(recEnv.Body.String(), "rotate monthly") {
		t.Fatalf("VaultItemDTO leaked secret payload: %s", recEnv.Body.String())
	}
	var envDTO VaultItemDTO
	if err := json.Unmarshal(recEnv.Body.Bytes(), &envDTO); err != nil {
		t.Fatalf("unmarshal env dto: %v", err)
	}
	if envDTO.Subkind != "api_env" || envDTO.Subtype != "api_env" || len(envDTO.Tags) != 2 ||
		len(envDTO.EnvKeys) != 1 || envDTO.EnvKeys[0] != "OPENAI_API_KEY" || !envDTO.HasNote {
		t.Fatalf("unexpected api_env VaultItemDTO: %+v", envDTO)
	}
}
