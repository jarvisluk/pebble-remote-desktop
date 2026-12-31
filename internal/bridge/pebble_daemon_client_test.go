package bridge

import (
	"bytes"
	"context"
	"encoding/base64"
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

func TestDiscoverPebbleAPITokenPrecedence(t *testing.T) {
	t.Setenv("PEBBLE_API_TOKEN", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	home := t.TempDir()

	// 1. Empty home -> empty token
	if got := DiscoverPebbleAPIToken(home); got != "" {
		t.Fatalf("expected empty token, got %q", got)
	}

	// 2. Fallback ~/.pebble/agent-vault.token
	agentTokPath := filepath.Join(home, ".pebble", "agent-vault.token")
	if err := os.MkdirAll(filepath.Dir(agentTokPath), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(agentTokPath, []byte("agent-tok-123\n"), 0o600); err != nil {
		t.Fatalf("write agent token: %v", err)
	}
	if got := DiscoverPebbleAPIToken(home); got != "agent-tok-123" {
		t.Fatalf("agent token = %q, want agent-tok-123", got)
	}

	// 3. ~/.config/bot-hub/config/bots.json overrides agent token
	xdgDefaultPath := filepath.Join(home, ".config", "bot-hub", "config", "bots.json")
	if err := os.MkdirAll(filepath.Dir(xdgDefaultPath), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(xdgDefaultPath, []byte(`{"http":{"apiToken":"linux-cfg-tok"}}`), 0o600); err != nil {
		t.Fatalf("write linux config: %v", err)
	}
	if got := DiscoverPebbleAPIToken(home); got != "linux-cfg-tok" {
		t.Fatalf("linux config token = %q, want linux-cfg-tok", got)
	}

	// 4. $XDG_CONFIG_HOME/bot-hub/config/bots.json overrides ~/.config
	xdgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	xdgPath := filepath.Join(xdgDir, "bot-hub", "config", "bots.json")
	if err := os.MkdirAll(filepath.Dir(xdgPath), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(xdgPath, []byte(`{"http":{"apiToken":"xdg-env-tok"}}`), 0o600); err != nil {
		t.Fatalf("write xdg config: %v", err)
	}
	if got := DiscoverPebbleAPIToken(home); got != "xdg-env-tok" {
		t.Fatalf("xdg token = %q, want xdg-env-tok", got)
	}

	// 5. macOS ~/Library/Application Support/bot-hub/config/bots.json takes precedence over XDG
	macCfgPath := filepath.Join(home, "Library", "Application Support", "bot-hub", "config", "bots.json")
	if err := os.MkdirAll(filepath.Dir(macCfgPath), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(macCfgPath, []byte(`{"http":{"apiToken":"macos-admin-tok"}}`), 0o600); err != nil {
		t.Fatalf("write mac config: %v", err)
	}
	if got := DiscoverPebbleAPIToken(home); got != "macos-admin-tok" {
		t.Fatalf("mac config token = %q, want macos-admin-tok", got)
	}

	// 6. PEBBLE_API_TOKEN env var takes highest precedence
	t.Setenv("PEBBLE_API_TOKEN", "env-override-tok")
	if got := DiscoverPebbleAPIToken(home); got != "env-override-tok" {
		t.Fatalf("env token = %q, want env-override-tok", got)
	}
}

func TestDiscoverPebbleAPITokenPrefersFresherSiblingConfig(t *testing.T) {
	t.Setenv("PEBBLE_API_TOKEN", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	home := t.TempDir()
	pebbleCfg := filepath.Join(home, "Library", "Application Support", "Pebble", "config", "bots.json")
	botHubCfg := filepath.Join(home, "Library", "Application Support", "bot-hub", "config", "bots.json")
	if err := os.MkdirAll(filepath.Dir(pebbleCfg), 0o700); err != nil {
		t.Fatalf("mkdir Pebble: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(botHubCfg), 0o700); err != nil {
		t.Fatalf("mkdir bot-hub: %v", err)
	}
	if err := os.WriteFile(pebbleCfg, []byte(`{"http":{"apiToken":"pebble-tok"}}`), 0o600); err != nil {
		t.Fatalf("write Pebble config: %v", err)
	}
	if err := os.WriteFile(botHubCfg, []byte(`{"http":{"apiToken":"bothub-tok"}}`), 0o600); err != nil {
		t.Fatalf("write bot-hub config: %v", err)
	}

	t0 := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	// When bot-hub config is newer (e.g. Mac Mini running bot-hub), pick bothub-tok.
	_ = os.Chtimes(pebbleCfg, t0, t0)
	_ = os.Chtimes(botHubCfg, t0.Add(time.Minute), t0.Add(time.Minute))
	if got := DiscoverPebbleAPIToken(home); got != "bothub-tok" {
		t.Fatalf("expected fresher bot-hub token, got %q", got)
	}

	// When Pebble config is newer (e.g. MacBook Pro running Pebble.app with stale bot-hub dir), pick pebble-tok.
	_ = os.Chtimes(pebbleCfg, t0.Add(2*time.Minute), t0.Add(2*time.Minute))
	if got := DiscoverPebbleAPIToken(home); got != "pebble-tok" {
		t.Fatalf("expected fresher Pebble token, got %q", got)
	}
}

func TestPebbleDaemonClientFetchMeshPeers(t *testing.T) {
	const wantToken = "secret-admin-token"

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+wantToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/cluster/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"selfHostId": "mac-mini-5c08",
				"mesh": map[string]any{
					"enabled": true,
					"peerId":  "e36449b4self",
				},
				"peers": []map[string]any{
					{
						"id":               "mac-mini-5c08",
						"name":             "Mac Mini",
						"os":               "darwin",
						"arch":             "arm64",
						"online":           true,
						"isSelf":           true,
						"isClientDevice":   false,
						"allowPeerView":    true,
						"allowPeerControl": true,
						"desktopTarget":    "local",
						"sourceKind":       "host",
						"lastSyncAt":       "2026-12-16T19:24:06Z",
					},
					{
						"id":               "predator-a0c1",
						"peerId":           "5d433508remote",
						"name":             "predator",
						"os":               "linux",
						"arch":             "amd64",
						"online":           true,
						"isSelf":           false,
						"isClientDevice":   false,
						"allowPeerView":    true,
						"allowPeerControl": false,
						"desktopTarget":    "host:predator-a0c1",
						"sourceKind":       "host",
						"lastSyncAt":       "2026-12-16T19:24:06Z",
					},
					{
						"id":             "iphone-client-1",
						"name":           "Jarvis iPhone",
						"os":             "ios",
						"arch":           "arm64",
						"online":         true,
						"isSelf":         false,
						"isClientDevice": true,
						"sourceKind":     "client",
					},
				},
			})
		case "/api/bootstrap":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"meshEntryLinks": []string{
					"mesh://e36449b4self@192.168.31.86:4433?addr=192.168.31.186%3A4433",
					"mesh://5d433508remote@192.168.31.13:43237?addr=%5B2409%3A8a55%3A%3A1%5D%3A43237",
				},
				"directMeshLink": "mesh://e36449b4self@192.168.31.86:4433",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL:    mock.URL,
		Token:      wantToken,
		HTTPClient: mock.Client(),
	})

	peers, err := client.FetchMeshPeers(context.Background())
	if err != nil {
		t.Fatalf("FetchMeshPeers: %v", err)
	}
	if len(peers) != 2 {
		t.Fatalf("expected 2 host peers (client device filtered out), got %d: %+v", len(peers), peers)
	}

	selfPeer := peers[0]
	if !selfPeer.IsSelf || selfPeer.ID != "mac-mini-5c08" || selfPeer.PeerID != "e36449b4self" {
		t.Fatalf("unexpected self peer: %+v", selfPeer)
	}
	if selfPeer.HostURL != mock.URL || selfPeer.DesktopTarget != "local" || selfPeer.Source != "pebble-mesh" {
		t.Fatalf("unexpected self peer fields: %+v", selfPeer)
	}

	remotePeer := peers[1]
	if remotePeer.IsSelf || remotePeer.ID != "predator-a0c1" || remotePeer.PeerID != "5d433508remote" {
		t.Fatalf("unexpected remote peer: %+v", remotePeer)
	}
	if remotePeer.HostURL != "http://192.168.31.13:7890" {
		t.Fatalf("remote hostURL = %q, want http://192.168.31.13:7890", remotePeer.HostURL)
	}
	if !remotePeer.Online || !remotePeer.AllowPeerView || remotePeer.AllowPeerControl || remotePeer.DesktopTarget != "host:predator-a0c1" {
		t.Fatalf("unexpected remote peer metadata: %+v", remotePeer)
	}
}

func TestParseMeshLinkPeerIPCanonicalAndLegacy(t *testing.T) {
	cases := []struct {
		raw      string
		wantPeer string
		wantIP   string
	}{
		{
			raw:      "pebble://mesh/e36449b4self@192.168.31.86:4433?addr=192.168.31.186%3A4433",
			wantPeer: "e36449b4self",
			wantIP:   "192.168.31.86",
		},
		{
			raw:      "pebble://mesh/5d433508remote@[2409:8a55::1]:43237?addr=192.168.31.13%3A43237",
			wantPeer: "5d433508remote",
			wantIP:   "192.168.31.13",
		},
		{
			raw:      "mesh://e36449b4self@192.168.31.86:4433",
			wantPeer: "e36449b4self",
			wantIP:   "192.168.31.86",
		},
		{
			raw:      "PEBBLE://MESH/peer-abc@127.0.0.1:4001?addr=192.168.1.99:4001",
			wantPeer: "peer-abc",
			wantIP:   "192.168.1.99",
		},
	}
	for _, tc := range cases {
		gotPeer, gotIP := parseMeshLinkPeerIP(tc.raw)
		if gotPeer != tc.wantPeer || gotIP != tc.wantIP {
			t.Errorf("parseMeshLinkPeerIP(%q) = (%q, %q), want (%q, %q)", tc.raw, gotPeer, gotIP, tc.wantPeer, tc.wantIP)
		}
	}
}

func TestPebbleDaemonClientProxyVaultRequestAndFallback(t *testing.T) {
	const wantToken = "vault-admin-tok"
	var gotMethod, gotPath, gotQuery, gotBody string

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+wantToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true,"proxied":true}`))
	}))
	defer mock.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL:    mock.URL,
		Token:      wantToken,
		HTTPClient: mock.Client(),
	})

	// PUT /api/vault/items/{id} must be translated to PATCH upstream.
	req := httptest.NewRequest(http.MethodPut, "/api/vault/items/vlt_123?source=ui", strings.NewReader(`{"title":"Updated"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	if err := client.ProxyVaultRequest(rec, req); err != nil {
		t.Fatalf("ProxyVaultRequest: %v", err)
	}
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"proxied":true`) {
		t.Fatalf("unexpected proxy response: code=%d body=%s", rec.Code, rec.Body.String())
	}
	if gotMethod != http.MethodPatch || gotPath != "/api/vault/items/vlt_123" || gotQuery != "source=ui" || gotBody != `{"title":"Updated"}` {
		t.Fatalf("unexpected upstream request: method=%s path=%s query=%s body=%s", gotMethod, gotPath, gotQuery, gotBody)
	}

	// Unreachable daemon returns ErrPebbleDaemonUnreachable and restores r.Body.
	closedSrv := httptest.NewServer(http.NewServeMux())
	closedURL := closedSrv.URL
	closedSrv.Close()

	deadClient := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: closedURL,
		Token:   wantToken,
	})
	payload := `{"kind":"website_login","title":"Fallback Item"}`
	req2 := httptest.NewRequest(http.MethodPost, "/api/vault/items", bytes.NewBufferString(payload))
	rec2 := httptest.NewRecorder()
	err := deadClient.ProxyVaultRequest(rec2, req2)
	if !errors.Is(err, ErrPebbleDaemonUnreachable) {
		t.Fatalf("expected ErrPebbleDaemonUnreachable, got %v", err)
	}
	restored, readErr := io.ReadAll(req2.Body)
	if readErr != nil || string(restored) != payload {
		t.Fatalf("expected request body restored after unreachable error, got %q (err=%v)", string(restored), readErr)
	}
}

func TestPebbleDaemonClientFetchDesktopFrameJPEG(t *testing.T) {
	const wantToken = "frame-admin-tok"
	fakeJPEG := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0xff, 0xd9}
	rawJPEG := []byte{0xff, 0xd8, 0xff, 0xe1, 'R', 'A', 'W', 0xff, 0xd9}

	var gotTarget, gotMaxWidth, gotMaxDim, gotQuality, gotHop string
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+wantToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/desktop/frame" {
			http.NotFound(w, r)
			return
		}
		gotTarget = r.URL.Query().Get("target")
		gotMaxWidth = r.URL.Query().Get("maxWidth")
		gotMaxDim = r.URL.Query().Get("maxDim")
		gotQuality = r.URL.Query().Get("quality")
		gotHop = r.Header.Get(DesktopProxyHopHeader)

		switch gotTarget {
		case "host:predator-a0c1":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jpegBase64": base64.StdEncoding.EncodeToString(fakeJPEG),
			})
		case "local":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(rawJPEG)
		case "host:denied":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "macOS Screen Recording permission is denied",
				"code":  "screen_recording_denied",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL:    mock.URL,
		Token:      wantToken,
		HTTPClient: mock.Client(),
	})

	// 1. JSON jpegBase64 response for remote Mesh peer
	got, err := client.FetchDesktopFrameJPEG(context.Background(), "host:predator-a0c1", 1280, 80)
	if err != nil {
		t.Fatalf("FetchDesktopFrameJPEG(remote): %v", err)
	}
	if !bytes.Equal(got, fakeJPEG) {
		t.Fatalf("remote JPEG mismatch: got %x, want %x", got, fakeJPEG)
	}
	if gotTarget != "host:predator-a0c1" || gotMaxWidth != "1280" || gotMaxDim != "1280" || gotQuality != "80" || gotHop != "1" {
		t.Fatalf("unexpected query/hop: target=%q maxWidth=%q maxDim=%q quality=%q hop=%q", gotTarget, gotMaxWidth, gotMaxDim, gotQuality, gotHop)
	}

	// 2. Raw image/jpeg response
	gotRaw, err := client.FetchDesktopFrameJPEG(context.Background(), "local", 1440, 75)
	if err != nil {
		t.Fatalf("FetchDesktopFrameJPEG(local raw): %v", err)
	}
	if !bytes.Equal(gotRaw, rawJPEG) {
		t.Fatalf("raw JPEG mismatch: got %x, want %x", gotRaw, rawJPEG)
	}

	// 3. Upstream HTTP error
	_, err = client.FetchDesktopFrameJPEG(context.Background(), "host:denied", 1440, 75)
	var httpErr *PebbleDaemonHTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusForbidden || httpErr.Code != "screen_recording_denied" {
		t.Fatalf("expected 403 PebbleDaemonHTTPError, got %v", err)
	}

	// 4. Unreachable daemon
	closedSrv := httptest.NewServer(http.NewServeMux())
	closedURL := closedSrv.URL
	closedSrv.Close()
	deadClient := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: closedURL, Token: wantToken})
	if _, err := deadClient.FetchDesktopFrameJPEG(context.Background(), "local", 1440, 75); !errors.Is(err, ErrPebbleDaemonUnreachable) {
		t.Fatalf("expected ErrPebbleDaemonUnreachable, got %v", err)
	}
}

func TestPebbleDaemonClientDesktopPermissions(t *testing.T) {
	const wantToken = "perm-admin-tok"
	var gotReqBody map[string]any

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+wantToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/desktop/permissions":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"target":   r.URL.Query().Get("target"),
				"platform": "darwin",
				"items": []map[string]any{
					{"id": "screen_recording", "name": "Screen Recording", "status": "granted", "canPrompt": false, "canOpenSettings": true},
					{"id": "accessibility", "name": "Accessibility", "status": "granted", "canPrompt": false, "canOpenSettings": true},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/desktop/permissions/request":
			_ = json.NewDecoder(r.Body).Decode(&gotReqBody)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":             true,
				"openedSettings": true,
				"item":           map[string]any{"id": "screen_recording", "status": "denied"},
				"items":          []map[string]any{{"id": "screen_recording", "status": "denied"}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL:    mock.URL,
		Token:      wantToken,
		HTTPClient: mock.Client(),
	})

	perms, err := client.FetchDesktopPermissions(context.Background(), "local")
	if err != nil {
		t.Fatalf("FetchDesktopPermissions: %v", err)
	}
	if perms.Target != "local" || perms.Platform != "darwin" || len(perms.Items) != 2 {
		t.Fatalf("unexpected permissions response: %+v", perms)
	}

	res, err := client.RequestDesktopPermission(context.Background(), "host:predator-a0c1", "screen_recording", true, false)
	if err != nil {
		t.Fatalf("RequestDesktopPermission: %v", err)
	}
	if !res.OK || !res.OpenedSettings || res.Item.ID != "screen_recording" {
		t.Fatalf("unexpected request result: %+v", res)
	}
	if gotReqBody["target"] != "host:predator-a0c1" || gotReqBody["permission"] != "screen_recording" || gotReqBody["openSettings"] != true {
		t.Fatalf("unexpected request payload: %+v", gotReqBody)
	}
}

func TestPebbleDaemonClientProxyDesktopRequestHTTPAndWebSocket(t *testing.T) {
	const wantToken = "desktop-proxy-tok"

	type capturedReq struct {
		Method string
		Path   string
		Query  string
		Auth   string
		Origin string
		Host   string
		Hop    string
		Body   string
	}
	reqCh := make(chan capturedReq, 4)

	var upstreamURL string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/desktop/input":
			body, _ := io.ReadAll(r.Body)
			reqCh <- capturedReq{
				Method: r.Method,
				Path:   r.URL.Path,
				Query:  r.URL.RawQuery,
				Auth:   r.Header.Get("Authorization"),
				Origin: r.Header.Get("Origin"),
				Host:   r.Host,
				Hop:    r.Header.Get(DesktopProxyHopHeader),
				Body:   string(body),
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true,"proxied":true}`))
		case "/api/desktop/v2/video/ws":
			reqCh <- capturedReq{
				Method: r.Method,
				Path:   r.URL.Path,
				Query:  r.URL.RawQuery,
				Auth:   r.Header.Get("Authorization"),
				Origin: r.Header.Get("Origin"),
				Host:   r.Host,
				Hop:    r.Header.Get(DesktopProxyHopHeader),
			}
			// Default AcceptOptions enforces same-origin check (Origin must match Host).
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close(websocket.StatusNormalClosure, "done")

			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()

			// Send binary frame downstream, then echo one client text message.
			if err := conn.Write(ctx, websocket.MessageBinary, []byte{0xde, 0xad, 0xbe, 0xef}); err != nil {
				return
			}
			msgType, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			_ = conn.Write(ctx, msgType, append([]byte("echo:"), data...))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	upstreamURL = upstream.URL
	wantHost := strings.TrimPrefix(upstreamURL, "http://")

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL:    upstreamURL,
		Token:      wantToken,
		HTTPClient: upstream.Client(),
	})

	// 1. HTTP POST /api/desktop/input proxying.
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/desktop/input":
			_ = client.ProxyDesktopRequest(w, r, "/api/desktop/input")
		case "/ws/desktop/v2":
			_ = client.ProxyDesktopRequest(w, r, "/api/desktop/v2/video/ws")
		default:
			http.NotFound(w, r)
		}
	}))
	defer proxySrv.Close()

	httpReq, err := http.NewRequest(http.MethodPost, proxySrv.URL+"/api/desktop/input?target=host:predator-a0c1", strings.NewReader(`{"kind":"click","x":120,"y":240}`))
	if err != nil {
		t.Fatalf("new input req: %v", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Origin", "http://192.168.31.100:7890")

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		t.Fatalf("POST /api/desktop/input failed: %v", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(respBody), `"proxied":true`) {
		t.Fatalf("unexpected input proxy response: code=%d body=%s", resp.StatusCode, string(respBody))
	}

	gotHTTP := <-reqCh
	if gotHTTP.Method != http.MethodPost || gotHTTP.Path != "/api/desktop/input" || gotHTTP.Query != "target=host:predator-a0c1" {
		t.Fatalf("unexpected upstream HTTP request: %+v", gotHTTP)
	}
	if gotHTTP.Auth != "Bearer "+wantToken || gotHTTP.Origin != upstreamURL || gotHTTP.Host != wantHost || gotHTTP.Hop != "1" {
		t.Fatalf("unexpected upstream HTTP headers: auth=%q origin=%q host=%q hop=%q (want host=%q)", gotHTTP.Auth, gotHTTP.Origin, gotHTTP.Host, gotHTTP.Hop, wantHost)
	}
	if gotHTTP.Body != `{"kind":"click","x":120,"y":240}` {
		t.Fatalf("unexpected upstream HTTP body: %q", gotHTTP.Body)
	}

	// 2. WebSocket Upgrade proxying with same-origin client Origin rewritten to upstreamURL.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wsURL := "ws" + strings.TrimPrefix(proxySrv.URL, "http") + "/ws/desktop/v2?target=host:predator-a0c1&preset=smooth"
	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Origin": []string{proxySrv.URL},
		},
	})
	if err != nil {
		t.Fatalf("websocket dial through proxy failed: %v", err)
	}
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}
	defer conn.Close(websocket.StatusNormalClosure, "done")

	gotWS := <-reqCh
	if gotWS.Path != "/api/desktop/v2/video/ws" || gotWS.Query != "target=host:predator-a0c1&preset=smooth" {
		t.Fatalf("unexpected upstream WS request: %+v", gotWS)
	}
	if gotWS.Auth != "Bearer "+wantToken || gotWS.Origin != upstreamURL || gotWS.Host != wantHost || gotWS.Hop != "1" {
		t.Fatalf("unexpected upstream WS headers: auth=%q origin=%q host=%q hop=%q", gotWS.Auth, gotWS.Origin, gotWS.Host, gotWS.Hop)
	}

	msgType, binData, err := conn.Read(ctx)
	if err != nil || msgType != websocket.MessageBinary || !bytes.Equal(binData, []byte{0xde, 0xad, 0xbe, 0xef}) {
		t.Fatalf("unexpected binary frame: type=%v data=%x err=%v", msgType, binData, err)
	}
	if err := conn.Write(ctx, websocket.MessageText, []byte("ping-mesh")); err != nil {
		t.Fatalf("ws write failed: %v", err)
	}
	msgType, echoData, err := conn.Read(ctx)
	if err != nil || msgType != websocket.MessageText || string(echoData) != "echo:ping-mesh" {
		t.Fatalf("unexpected echo frame: type=%v data=%q err=%v", msgType, string(echoData), err)
	}

	// 3. Unreachable upstream returns ErrPebbleDaemonUnreachable and 502.
	closedSrv := httptest.NewServer(http.NewServeMux())
	closedURL := closedSrv.URL
	closedSrv.Close()

	deadClient := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: closedURL, Token: wantToken})
	rec := httptest.NewRecorder()
	err = deadClient.ProxyDesktopRequest(rec, httptest.NewRequest(http.MethodPost, "/api/desktop/input", nil), "/api/desktop/input")
	if !errors.Is(err, ErrPebbleDaemonUnreachable) {
		t.Fatalf("expected ErrPebbleDaemonUnreachable, got %v", err)
	}
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("dead proxy status = %d, want 502", rec.Code)
	}

	// 4. Nil/empty baseURL and nil desktopProxy must write HTTP 502 (not silent 200 OK).
	for _, tc := range []struct {
		name   string
		client *PebbleDaemonClient
	}{
		{name: "nil_client", client: nil},
		{name: "empty_base_url", client: &PebbleDaemonClient{}},
		{name: "nil_desktop_proxy", client: &PebbleDaemonClient{baseURL: "http://127.0.0.1:1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			earlyRec := httptest.NewRecorder()
			earlyErr := tc.client.ProxyDesktopRequest(earlyRec, httptest.NewRequest(http.MethodPost, "/api/desktop/input", nil), "/api/desktop/input")
			if !errors.Is(earlyErr, ErrPebbleDaemonUnreachable) {
				t.Fatalf("%s: expected ErrPebbleDaemonUnreachable, got %v", tc.name, earlyErr)
			}
			if earlyRec.Code != http.StatusBadGateway {
				t.Fatalf("%s: status = %d, want 502", tc.name, earlyRec.Code)
			}
			if !strings.Contains(earlyRec.Body.String(), "pebble daemon proxy error") {
				t.Fatalf("%s: expected proxy error body, got %q", tc.name, earlyRec.Body.String())
			}
		})
	}
}

func TestPebbleDaemonClientCachingAndInvalidation(t *testing.T) {
	const wantToken = "cache-tok"
	var permHits, peerHits, vaultListHits, frameHits atomic.Int32
	var gotRawQuery, gotAccept atomic.Value
	fakeJPEG := []byte{0xff, 0xd8, 0xff, 0xe0, 'F', 'A', 'S', 'T', 0xff, 0xd9}

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/desktop/permissions":
			permHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"target":   r.URL.Query().Get("target"),
				"platform": "darwin",
				"items": []map[string]any{
					{"id": "screen_recording", "status": "granted"},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/desktop/permissions/request":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "items": []any{}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/cluster/status":
			peerHits.Add(1)
			time.Sleep(5 * time.Millisecond)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"selfHostId": "mac-mini",
				"peers": []map[string]any{
					{"id": "mac-mini", "name": "Mac Mini", "online": true, "isSelf": true, "sourceKind": "host"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/bootstrap":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{})
		case r.Method == http.MethodGet && r.URL.Path == "/api/vault/items":
			n := vaultListHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "rev": n})
		case r.Method == http.MethodPost && r.URL.Path == "/api/vault/items":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"vlt_1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/desktop/frame":
			frameHits.Add(1)
			gotRawQuery.Store(r.URL.Query().Get("raw"))
			gotAccept.Store(r.Header.Get("Accept"))
			time.Sleep(5 * time.Millisecond)
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(fakeJPEG)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL:    mock.URL,
		Token:      wantToken,
		HTTPClient: mock.Client(),
	})

	// 1. Permissions cache hit & invalidation on RequestDesktopPermission.
	if _, err := client.FetchDesktopPermissions(context.Background(), "local"); err != nil {
		t.Fatalf("FetchDesktopPermissions #1: %v", err)
	}
	if _, err := client.FetchDesktopPermissions(context.Background(), "local"); err != nil {
		t.Fatalf("FetchDesktopPermissions #2: %v", err)
	}
	if permHits.Load() != 1 {
		t.Fatalf("expected 1 upstream permissions hit (cached), got %d", permHits.Load())
	}
	if _, err := client.RequestDesktopPermission(context.Background(), "local", "screen_recording", false, false); err != nil {
		t.Fatalf("RequestDesktopPermission: %v", err)
	}
	if _, err := client.FetchDesktopPermissions(context.Background(), "local"); err != nil {
		t.Fatalf("FetchDesktopPermissions #3: %v", err)
	}
	if permHits.Load() != 2 {
		t.Fatalf("expected permissions cache invalidated after request, got %d hits", permHits.Load())
	}

	// 2. Mesh peers singleflight coalescing + cache hit.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			peers, err := client.FetchMeshPeers(context.Background())
			if err != nil || len(peers) != 1 {
				t.Errorf("FetchMeshPeers: len=%d err=%v", len(peers), err)
			}
		}()
	}
	wg.Wait()
	if peerHits.Load() != 1 {
		t.Fatalf("expected 1 upstream mesh peers hit via singleflight, got %d", peerHits.Load())
	}

	// 3. Vault read cache + invalidation on POST mutation.
	for i := 0; i < 3; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/vault/items", nil)
		if err := client.ProxyVaultRequest(rec, req); err != nil {
			t.Fatalf("ProxyVaultRequest GET #%d: %v", i, err)
		}
	}
	if vaultListHits.Load() != 1 {
		t.Fatalf("expected 1 upstream vault list hit (cached), got %d", vaultListHits.Load())
	}
	postRec := httptest.NewRecorder()
	postReq := httptest.NewRequest(http.MethodPost, "/api/vault/items", strings.NewReader(`{"title":"New"}`))
	if err := client.ProxyVaultRequest(postRec, postReq); err != nil {
		t.Fatalf("ProxyVaultRequest POST: %v", err)
	}
	afterRec := httptest.NewRecorder()
	afterReq := httptest.NewRequest(http.MethodGet, "/api/vault/items", nil)
	if err := client.ProxyVaultRequest(afterRec, afterReq); err != nil {
		t.Fatalf("ProxyVaultRequest GET after POST: %v", err)
	}
	if vaultListHits.Load() != 2 {
		t.Fatalf("expected vault list cache invalidated on POST, got %d hits", vaultListHits.Load())
	}

	// 4. Frame fetch raw=1 + Accept: image/jpeg + singleflight coalescing.
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := client.FetchDesktopFrameJPEG(context.Background(), "host:predator-a0c1", 640, 75)
			if err != nil || !bytes.Equal(got, fakeJPEG) {
				t.Errorf("FetchDesktopFrameJPEG: len=%d err=%v", len(got), err)
			}
		}()
	}
	wg.Wait()
	if frameHits.Load() != 1 {
		t.Fatalf("expected 1 upstream frame hit via singleflight, got %d", frameHits.Load())
	}
	if gotRawQuery.Load() != "1" || gotAccept.Load() != "image/jpeg" {
		t.Fatalf("expected raw=1 and Accept: image/jpeg, got raw=%v accept=%v", gotRawQuery.Load(), gotAccept.Load())
	}
}

func BenchmarkProxyDesktopRequest(b *testing.B) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: upstream.URL,
		Token:   "bench-tok",
	})

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/desktop/input?target=host:predator-a0c1", strings.NewReader(`{"kind":"click","x":100,"y":200}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		if err := client.ProxyDesktopRequest(rec, req, "/api/desktop/input"); err != nil {
			b.Fatalf("ProxyDesktopRequest: %v", err)
		}
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d, want 200", rec.Code)
		}
	}
}

func TestDiscoverPebbleAPITokenFindsLowercaseXDGConfig(t *testing.T) {
	t.Setenv("PEBBLE_API_TOKEN", "")
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	home := t.TempDir()

	cfgPath := filepath.Join(xdg, "pebble", "config", "bots.json")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatalf("mkdir xdg pebble: %v", err)
	}
	if err := os.WriteFile(cfgPath, []byte(`{"http":{"apiToken":"linux-pebble-tok"}}`), 0o600); err != nil {
		t.Fatalf("write xdg pebble bots.json: %v", err)
	}

	if got := DiscoverPebbleAPIToken(home); got != "linux-pebble-tok" {
		t.Fatalf("DiscoverPebbleAPIToken = %q, want linux-pebble-tok", got)
	}
}

func TestCachedMeshIDPreservesLastKnownClusterIDAndFiresOnChange(t *testing.T) {
	var curMeshID atomic.Value
	curMeshID.Store("080f13819d0e")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/cluster/status":
			mid := curMeshID.Load().(string)
			_, _ = w.Write([]byte(`{"meshId":"` + mid + `","peers":[{"peerId":"4908b6bec6d81234","name":"MBP","online":true}]}`))
		case "/api/bootstrap":
			_, _ = w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: upstream.URL,
		Token:   "tok-mesh",
	})
	changes := make(chan string, 4)
	client.SetOnMeshIDChange(func(id string) {
		changes <- id
	})

	if _, err := client.refreshMeshPeers(context.Background()); err != nil {
		t.Fatalf("initial refreshMeshPeers: %v", err)
	}
	if got := client.CachedMeshID(); got != "080f13819d0e" {
		t.Fatalf("initial CachedMeshID = %q, want 080f13819d0e", got)
	}
	select {
	case got := <-changes:
		if got != "080f13819d0e" {
			t.Fatalf("first onMeshIDChange = %q, want 080f13819d0e", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial onMeshIDChange")
	}

	// Simulate transient empty meshId from an older daemon: lastMeshID must win over peer-derived fallback.
	curMeshID.Store("")
	if _, err := client.refreshMeshPeers(context.Background()); err != nil {
		t.Fatalf("empty meshId refreshMeshPeers: %v", err)
	}
	if got := client.CachedMeshID(); got != "080f13819d0e" {
		t.Fatalf("CachedMeshID with empty snap.meshID = %q, want preserved 080f13819d0e", got)
	}

	// Simulate legacy cluster mesh_id auto-convergence to f3bb99851e18.
	curMeshID.Store("f3bb99851e18")
	if _, err := client.refreshMeshPeers(context.Background()); err != nil {
		t.Fatalf("converged refreshMeshPeers: %v", err)
	}
	if got := client.CachedMeshID(); got != "f3bb99851e18" {
		t.Fatalf("converged CachedMeshID = %q, want f3bb99851e18", got)
	}
	select {
	case got := <-changes:
		if got != "f3bb99851e18" {
			t.Fatalf("converged onMeshIDChange = %q, want f3bb99851e18", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for converged onMeshIDChange")
	}
}

func TestPebbleDaemonClientFetchDesktopFrameNoFallbackOnAsleepOrLocked(t *testing.T) {
	liveJPEG := []byte{0xff, 0xd8, 0xff, 0xe0, 'O', 'K', 0xff, 0xd9}
	var mode atomic.Value
	mode.Store("live")

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load().(string) {
		case "display_asleep":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "host display is asleep",
				"code":  "display_asleep",
			})
		case "screen_locked":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "host screen is locked",
				"code":  "screen_locked",
			})
		default:
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(liveJPEG)
		}
	}))
	defer mock.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL:    mock.URL,
		Token:      "tok-frame",
		HTTPClient: mock.Client(),
	})

	for _, wantCode := range []string{"display_asleep", "screen_locked"} {
		mode.Store("live")
		got, err := client.FetchDesktopFrameJPEG(context.Background(), "host:mac-mini", 1280, 65)
		if err != nil || !bytes.Equal(got, liveJPEG) {
			t.Fatalf("prime (%s) err=%v bytes=%x", wantCode, err, got)
		}

		// Expire fresh & stale TTLs while keeping storedAt well within daemonFrameFallbackMaxAge.
		past := time.Now().Add(-2 * time.Second).UnixNano()
		key := daemonFrameKey{target: "host:mac-mini", maxWidth: 1280, quality: 65}
		client.frameMu.Lock()
		if entry, ok := client.frameCache[key]; ok {
			entry.expiresAt = past
			entry.staleUntil = past
			client.frameCache[key] = entry
			client.lastFrame.Store(&lastDaemonFrameEntry{key: key, entry: entry})
		}
		client.frameMu.Unlock()

		mode.Store(wantCode)
		_, err = client.FetchDesktopFrameJPEG(context.Background(), "host:mac-mini", 1280, 65)
		var httpErr *PebbleDaemonHTTPError
		if !errors.As(err, &httpErr) || httpErr.Code != wantCode {
			t.Fatalf("%s expected PebbleDaemonHTTPError(code=%q), got %v", wantCode, wantCode, err)
		}
	}
}
