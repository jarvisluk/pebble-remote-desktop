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
	"testing"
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

	var gotTarget, gotMaxWidth, gotMaxDim, gotQuality string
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
	if gotTarget != "host:predator-a0c1" || gotMaxWidth != "1280" || gotMaxDim != "1280" || gotQuality != "80" {
		t.Fatalf("unexpected query params: target=%q maxWidth=%q maxDim=%q quality=%q", gotTarget, gotMaxWidth, gotMaxDim, gotQuality)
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
