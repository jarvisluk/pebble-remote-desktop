package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func writeTestAgentVaultToken(t *testing.T, homeDir, token string) {
	t.Helper()
	dir := filepath.Join(homeDir, ".pebble")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir .pebble: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agent-vault.token"), []byte(token+"\n"), 0o600); err != nil {
		t.Fatalf("write agent-vault.token: %v", err)
	}
}

func TestPebbleDaemonClient_TokenHotReloadOnUpstream401(t *testing.T) {
	t.Setenv("PEBBLE_DAEMON_TOKEN", "")
	t.Setenv("PEBBLE_AGENT_VAULT_TOKEN", "")

	homeDir := t.TempDir()
	writeTestAgentVaultToken(t, homeDir, "token-v1")

	var activeToken atomic.Value
	activeToken.Store("token-v2")
	var v1Rejects atomic.Int32

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want := "Bearer " + activeToken.Load().(string)
		if r.Header.Get("Authorization") != want {
			v1Rejects.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/cluster/status":
			_, _ = w.Write([]byte(`{"peers":[{"id":"peer-1","name":"MacMini","online":true}]}`))
		case "/api/vault/items":
			_, _ = w.Write([]byte(`{"items":[{"id":"v1","title":"GitHub"}]}`))
		case "/api/autofill/resolve":
			body, _ := io.ReadAll(r.Body)
			_, _ = w.Write(body)
		default:
			if strings.HasSuffix(r.URL.Path, "/files") {
				_, _ = w.Write([]byte(`{"files":["a.txt"]}`))
				return
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer upstream.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: upstream.URL,
		HomeDir: homeDir,
	})
	client.tokenRefreshCooldown = 0
	if got := client.currentToken(); got != "token-v1" {
		t.Fatalf("initial token = %q, want token-v1", got)
	}

	// Simulate Pebble.app restarting and rotating ~/.pebble/agent-vault.token on disk.
	writeTestAgentVaultToken(t, homeDir, "token-v2")

	// 1. FetchMeshPeers hits 401 with token-v1, reloads token-v2, and succeeds on retry.
	peers, err := client.FetchMeshPeers(context.Background())
	if err != nil {
		t.Fatalf("FetchMeshPeers after token rotation failed: %v", err)
	}
	if len(peers) != 1 || peers[0].ID != "peer-1" {
		t.Fatalf("unexpected peers: %+v", peers)
	}
	if got := client.currentToken(); got != "token-v2" {
		t.Fatalf("reloaded token = %q, want token-v2", got)
	}
	if v1Rejects.Load() == 0 {
		t.Fatalf("expected at least one 401 before hot reload")
	}

	// Rotate again to token-v3 and verify ProxyVaultRequest (cached GET) hot-reloads.
	activeToken.Store("token-v3")
	writeTestAgentVaultToken(t, homeDir, "token-v3")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/vault/items", nil)
	if err := client.ProxyVaultRequest(rec, req); err != nil {
		t.Fatalf("ProxyVaultRequest GET after rotation failed: %v", err)
	}
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "GitHub") {
		t.Fatalf("ProxyVaultRequest GET unexpected response: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// Rotate again to token-v4 and verify ProxyAutofillRequest replays POST body after 401 reload.
	activeToken.Store("token-v4")
	writeTestAgentVaultToken(t, homeDir, "token-v4")
	payload := `{"url":"https://example.com/login"}`
	recAuto := httptest.NewRecorder()
	reqAuto := httptest.NewRequest(http.MethodPost, "/api/autofill/resolve", strings.NewReader(payload))
	if err := client.ProxyAutofillRequest(recAuto, reqAuto); err != nil {
		t.Fatalf("ProxyAutofillRequest POST after rotation failed: %v", err)
	}
	if recAuto.Code != http.StatusOK || recAuto.Body.String() != payload {
		t.Fatalf("ProxyAutofillRequest POST unexpected response: code=%d body=%s", recAuto.Code, recAuto.Body.String())
	}

	// Rotate again to token-v5 and verify ProxyDesktopRequest (ReverseProxy) hot-reloads.
	activeToken.Store("token-v5")
	writeTestAgentVaultToken(t, homeDir, "token-v5")
	recDesk := httptest.NewRecorder()
	reqDesk := httptest.NewRequest(http.MethodGet, "/api/desktop/v2/files?target=peer-1", nil)
	if err := client.ProxyDesktopRequest(recDesk, reqDesk, "/api/desktop/v2/files"); err != nil {
		t.Fatalf("ProxyDesktopRequest GET after rotation failed: %v", err)
	}
	if recDesk.Code != http.StatusOK || !strings.Contains(recDesk.Body.String(), "a.txt") {
		t.Fatalf("ProxyDesktopRequest GET unexpected response: code=%d body=%s", recDesk.Code, recDesk.Body.String())
	}
}

func TestPebbleDaemonClient_PersistentUpstream401NeverPasses401ToClient(t *testing.T) {
	t.Setenv("PEBBLE_DAEMON_TOKEN", "")
	t.Setenv("PEBBLE_AGENT_VAULT_TOKEN", "")

	homeDir := t.TempDir()
	writeTestAgentVaultToken(t, homeDir, "stuck-token")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"upstream unauthorized"}`))
	}))
	defer upstream.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: upstream.URL,
		HomeDir: homeDir,
	})
	client.tokenRefreshCooldown = 0

	// 1. ProxyDesktopRequest (HTTP ReverseProxy) MUST return 502 Bad Gateway with upstream_auth_failed, NEVER 401.
	recDesk := httptest.NewRecorder()
	reqDesk := httptest.NewRequest(http.MethodGet, "/api/desktop/v2/files?target=peer-1", nil)
	_ = client.ProxyDesktopRequest(recDesk, reqDesk, "/api/desktop/v2/files")
	if recDesk.Code == http.StatusUnauthorized {
		t.Fatalf("ProxyDesktopRequest forwarded upstream 401 to frontend")
	}
	if recDesk.Code != http.StatusBadGateway {
		t.Fatalf("ProxyDesktopRequest status = %d, want 502 (body=%s)", recDesk.Code, recDesk.Body.String())
	}
	var errPayload map[string]string
	if err := json.Unmarshal(recDesk.Body.Bytes(), &errPayload); err != nil || errPayload["code"] != "upstream_auth_failed" {
		t.Fatalf("unexpected ProxyDesktopRequest error body: %s", recDesk.Body.String())
	}

	// 2. ProxyVaultRequest (cached GET) MUST return ErrPebbleDaemonUnauthorized and NOT write 401.
	recVaultGet := httptest.NewRecorder()
	reqVaultGet := httptest.NewRequest(http.MethodGet, "/api/vault/items", nil)
	err := client.ProxyVaultRequest(recVaultGet, reqVaultGet)
	if !errors.Is(err, ErrPebbleDaemonUnauthorized) {
		t.Fatalf("ProxyVaultRequest GET err = %v, want ErrPebbleDaemonUnauthorized", err)
	}
	if recVaultGet.Flushed || recVaultGet.Body.Len() != 0 {
		t.Fatalf("ProxyVaultRequest GET should not write 401 body before fallback, got body=%q", recVaultGet.Body.String())
	}

	// 3. ProxyVaultRequest (POST) MUST return ErrPebbleDaemonUnauthorized and restore r.Body for local fallback.
	postBody := `{"title":"MySecret"}`
	recVaultPost := httptest.NewRecorder()
	reqVaultPost := httptest.NewRequest(http.MethodPost, "/api/vault/items", strings.NewReader(postBody))
	err = client.ProxyVaultRequest(recVaultPost, reqVaultPost)
	if !errors.Is(err, ErrPebbleDaemonUnauthorized) {
		t.Fatalf("ProxyVaultRequest POST err = %v, want ErrPebbleDaemonUnauthorized", err)
	}
	restoredBody, _ := io.ReadAll(reqVaultPost.Body)
	if string(restoredBody) != postBody {
		t.Fatalf("restored POST body = %q, want %q", string(restoredBody), postBody)
	}

	// 4. ProxyAutofillRequest MUST return ErrPebbleDaemonUnauthorized and restore r.Body.
	recAuto := httptest.NewRecorder()
	reqAuto := httptest.NewRequest(http.MethodPost, "/api/autofill/resolve", bytes.NewBufferString(`{"url":"https://a.test"}`))
	err = client.ProxyAutofillRequest(recAuto, reqAuto)
	if !errors.Is(err, ErrPebbleDaemonUnauthorized) {
		t.Fatalf("ProxyAutofillRequest err = %v, want ErrPebbleDaemonUnauthorized", err)
	}
	restoredAuto, _ := io.ReadAll(reqAuto.Body)
	if string(restoredAuto) != `{"url":"https://a.test"}` {
		t.Fatalf("restored autofill body = %q", string(restoredAuto))
	}

	// 5. FetchMeshPeers MUST wrap ErrPebbleDaemonUnauthorized.
	if _, err := client.FetchMeshPeers(context.Background()); !errors.Is(err, ErrPebbleDaemonUnauthorized) {
		t.Fatalf("FetchMeshPeers err = %v, want ErrPebbleDaemonUnauthorized", err)
	}
}

func TestPebbleDaemonClient_Concurrent401RefreshCoalescing(t *testing.T) {
	t.Setenv("PEBBLE_DAEMON_TOKEN", "")
	t.Setenv("PEBBLE_AGENT_VAULT_TOKEN", "")

	homeDir := t.TempDir()
	writeTestAgentVaultToken(t, homeDir, "old-token")

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: "http://127.0.0.1:1",
		HomeDir: homeDir,
	})
	client.tokenRefreshCooldown = 5 * time.Second

	writeTestAgentVaultToken(t, homeDir, "new-token")

	// Launch concurrent refresh calls with the old token; all must converge on new-token.
	const workers = 12
	var wg sync.WaitGroup
	results := make([]bool, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, ok := client.refreshTokenAfter401("old-token")
			results[idx] = ok
		}(i)
	}
	wg.Wait()

	for i, ok := range results {
		if !ok {
			t.Fatalf("worker %d expected refreshTokenAfter401 to report updated token", i)
		}
	}
	if got := client.currentToken(); got != "new-token" {
		t.Fatalf("currentToken = %q, want new-token", got)
	}

	// Calling again with the already-current token within cooldown must be debounced (returns false).
	writeTestAgentVaultToken(t, homeDir, "token-v3")
	if _, ok := client.refreshTokenAfter401("new-token"); ok {
		t.Fatalf("expected refreshTokenAfter401 within cooldown to be debounced")
	}
}

func TestProxyDesktopWebSocket_ReloadsTokenOn401AndNeverForwards401(t *testing.T) {
	t.Setenv("PEBBLE_DAEMON_TOKEN", "")
	t.Setenv("PEBBLE_AGENT_VAULT_TOKEN", "")

	homeDir := t.TempDir()
	writeTestAgentVaultToken(t, homeDir, "ws-token-v1")

	var expectedToken atomic.Value
	expectedToken.Store("ws-token-v2")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+expectedToken.Load().(string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"ws unauthorized"}`))
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")
		typ, msg, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		_ = conn.Write(r.Context(), typ, append([]byte("echo:"), msg...))
	}))
	defer upstream.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: upstream.URL,
		HomeDir: homeDir,
	})
	client.tokenRefreshCooldown = 0

	// Rotate disk token before connecting.
	writeTestAgentVaultToken(t, homeDir, "ws-token-v2")

	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = client.ProxyDesktopRequest(w, r, "/api/desktop/v2/video")
	}))
	defer proxySrv.Close()

	wsURL := "ws" + strings.TrimPrefix(proxySrv.URL, "http") + "/api/desktop/v2/video?target=peer-1"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Case A: WS dial encounters 401 with ws-token-v1, hot-reloads ws-token-v2, and succeeds.
	conn, resp, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("WS dial after token rotation failed (status=%d): %v", status, err)
	}
	if err := conn.Write(ctx, websocket.MessageText, []byte("ping")); err != nil {
		t.Fatalf("WS write failed: %v", err)
	}
	_, got, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("WS read failed: %v", err)
	}
	_ = conn.Close(websocket.StatusNormalClosure, "")
	if string(got) != "echo:ping" {
		t.Fatalf("WS echo = %q, want echo:ping", string(got))
	}

	// Case B: Upstream always rejects token; WS proxy MUST return 502 (NEVER 401).
	expectedToken.Store("ws-token-unmatched")
	_, badResp, err := websocket.Dial(ctx, wsURL, nil)
	if err == nil {
		t.Fatalf("expected WS dial to fail when upstream rejects all tokens")
	}
	if badResp == nil {
		t.Fatalf("expected HTTP response from WS proxy on upstream 401, got nil (err=%v)", err)
	}
	defer badResp.Body.Close()
	if badResp.StatusCode == http.StatusUnauthorized {
		t.Fatalf("WS proxy leaked upstream 401 to frontend")
	}
	if badResp.StatusCode != http.StatusBadGateway {
		t.Fatalf("WS proxy status = %d, want 502", badResp.StatusCode)
	}
	bodyBytes, _ := io.ReadAll(badResp.Body)
	if !strings.Contains(string(bodyBytes), "upstream_auth_failed") {
		t.Fatalf("WS proxy error body missing upstream_auth_failed: %s", string(bodyBytes))
	}
}
