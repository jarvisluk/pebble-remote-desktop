package server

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
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jarvisluk/pebble-kit/desktop"
	v2 "github.com/jarvisluk/pebble-kit/desktop/v2"
	"github.com/jarvisluk/pebble-kit/diaglog"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func TestParseQualityParam(t *testing.T) {
	cases := []struct {
		raw        string
		defaultVal int
		want       int
	}{
		{"", 70, 70},
		{"abc", 70, 70},
		{"0", 70, 70},
		{"-10", 70, 70},
		{"10", 70, 30},
		{"30", 70, 30},
		{"55", 70, 55},
		{"95", 70, 95},
		{"120", 70, 95},
	}
	for _, tc := range cases {
		if got := parseQualityParam(tc.raw, tc.defaultVal); got != tc.want {
			t.Errorf("parseQualityParam(%q, %d) = %d, want %d", tc.raw, tc.defaultVal, got, tc.want)
		}
	}
}

func TestLegacyDesktopWSRemoved(t *testing.T) {
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini-v2",
		Hostname: "mac-mini.local",
	})
	ts := httptest.NewServer(hostTestHandler(srv))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/ws/desktop")
	if err != nil {
		t.Fatalf("GET /ws/desktop: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /ws/desktop status = %d, want 404 (legacy JPEG WS must be removed)", resp.StatusCode)
	}
}

func TestDesktopV2RoutesVideoControlAudioAndFiles(t *testing.T) {
	inputCh := make(chan desktop.UnifiedInput, 8)
	fakeJPEG := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0xff, 0xd9}
	fakeAudioPCM := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08}
	transferDir := t.TempDir()

	audioHub := desktop.NewAudioHub(func(ctx context.Context, onFrame func(ptsUs uint64, pcm16le []byte)) error {
		onFrame(1000, fakeAudioPCM)
		<-ctx.Done()
		return ctx.Err()
	})

	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini-v2",
		Hostname: "mac-mini.local",
		PermissionsFn: func(_ context.Context) PermissionsSummary {
			return PermissionsSummary{ScreenRecording: true, Accessibility: true}
		},
		DisplaysFn: func(_ context.Context) []DisplayInfo {
			return []DisplayInfo{{ID: "main", Name: "Primary", Width: 1920, Height: 1080, Primary: true}}
		},
	})
	srv.sendInputFn = func(_ context.Context, ev desktop.UnifiedInput) error {
		inputCh <- ev
		return nil
	}
	srv.desktopV2 = v2.NewHandler(v2.Options{
		Target:          "mac-mini-v2",
		CanonicalTarget: "mac-mini-v2",
		AudioHub:        audioHub,
		TransferDir:     transferDir,
		SendInput: func(ctx context.Context, ev desktop.UnifiedInput) error {
			return srv.dispatchInput(ctx, ev)
		},
		Permissions: func(_ context.Context) v2.PermissionsState {
			return v2.PermissionsState{ScreenRecording: "granted", Accessibility: "granted"}
		},
		DisplayMetrics: func(_ context.Context) desktop.DisplayMetrics {
			return desktop.DisplayMetrics{
				LogicalWidth:  1920,
				LogicalHeight: 1080,
				PixelWidth:    1920,
				PixelHeight:   1080,
			}
		},
		StillFrameFunc: func(_ context.Context, _ v2.StillFrameRequest) (v2.StillFrame, error) {
			return v2.StillFrame{
				JPEG:          fakeJPEG,
				ImageWidth:    1280,
				ImageHeight:   720,
				LogicalWidth:  1280,
				LogicalHeight: 720,
			}, nil
		},
	})
	srv.mux = http.NewServeMux()
	srv.registerRoutes()

	defer srv.Close()
	ts := httptest.NewServer(hostTestHandler(srv))
	defer ts.Close()
	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")

	// 1. Control WS on both mounted routes.
	for _, route := range []string{"/ws/desktop/control", "/api/desktop/v2/control"} {
		t.Run("control "+route, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			conn, resp, err := websocket.Dial(ctx, wsBase+route, nil)
			if err != nil {
				t.Fatalf("dial %s failed: %v", route, err)
			}
			if resp != nil && resp.Body != nil {
				resp.Body.Close()
			}
			defer conn.Close(websocket.StatusNormalClosure, "done")

			_, rawHello, err := conn.Read(ctx)
			if err != nil {
				t.Fatalf("read hello failed: %v", err)
			}
			var hello v2.ControlHelloMsg
			if err := json.Unmarshal(rawHello, &hello); err != nil {
				t.Fatalf("unmarshal hello: %v", err)
			}
			if hello.Type != "hello" || hello.Target != "mac-mini-v2" {
				t.Fatalf("unexpected hello: %+v", hello)
			}
			if hello.Permissions.ScreenRecording != "granted" || hello.Permissions.Accessibility != "granted" {
				t.Fatalf("unexpected permissions in hello: %+v", hello.Permissions)
			}

			pingRaw, _ := json.Marshal(map[string]any{"type": "ping", "ts": 12345, "clientTs": 12345})
			if err := conn.Write(ctx, websocket.MessageText, pingRaw); err != nil {
				t.Fatalf("write ping: %v", err)
			}
			_, rawPong, err := conn.Read(ctx)
			if err != nil {
				t.Fatalf("read pong: %v", err)
			}
			var pong v2.PongMsg
			if err := json.Unmarshal(rawPong, &pong); err != nil || pong.Type != "pong" || pong.TS <= 0 || pong.ClientTS != 12345 {
				t.Fatalf("unexpected pong: %s (err=%v)", string(rawPong), err)
			}

			clickRaw, _ := json.Marshal(map[string]any{"type": "click", "id": 7, "nx": 0.5, "ny": 0.25})
			if err := conn.Write(ctx, websocket.MessageText, clickRaw); err != nil {
				t.Fatalf("write click: %v", err)
			}
			select {
			case ev := <-inputCh:
				if ev.Kind != "click" || ev.X == nil || *ev.X != 960 || ev.Y == nil || *ev.Y != 270 {
					t.Fatalf("unexpected dispatched input: %+v", ev)
				}
			case <-ctx.Done():
				t.Fatalf("timed out waiting for dispatched input on %s", route)
			}

			pinchRaw, _ := json.Marshal(map[string]any{
				"type":    "gesture",
				"gesture": "pinch",
				"id":      8,
				"nx":      0.4,
				"ny":      0.6,
				"scale":   1.12,
				"phase":   "began",
			})
			if err := conn.Write(ctx, websocket.MessageText, pinchRaw); err != nil {
				t.Fatalf("write pinch: %v", err)
			}
			select {
			case ev := <-inputCh:
				if ev.Kind != "gesture" || ev.Gesture != "pinch" || ev.Phase != "began" || ev.Scale != 1.12 {
					t.Fatalf("unexpected dispatched pinch input: %+v", ev)
				}
			case <-ctx.Done():
				t.Fatalf("timed out waiting for dispatched pinch input on %s", route)
			}
		})
	}

	// 2. Video WS on both mounted routes with V2 StillJPEG frame.
	for _, route := range []string{"/ws/desktop/v2?codec=jpeg", "/api/desktop/v2/video?codec=jpeg"} {
		t.Run("video "+route, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			conn, resp, err := websocket.Dial(ctx, wsBase+route, nil)
			if err != nil {
				t.Fatalf("dial %s failed: %v", route, err)
			}
			if resp != nil && resp.Body != nil {
				resp.Body.Close()
			}
			defer conn.Close(websocket.StatusNormalClosure, "done")

			for {
				msgType, data, err := conn.Read(ctx)
				if err != nil {
					t.Fatalf("read from %s failed: %v", route, err)
				}
				if msgType != websocket.MessageBinary {
					continue
				}
				hdr, payload, err := v2.DecodeFrame(data)
				if err != nil {
					t.Fatalf("DecodeFrame failed: %v", err)
				}
				if hdr.Version != v2.WireVersion || hdr.MsgType != v2.MsgStillJPEG || hdr.Codec != v2.CodecJPEG {
					t.Fatalf("unexpected V2 frame header: %+v", hdr)
				}
				if len(payload) != len(fakeJPEG) {
					t.Fatalf("payload len = %d, want %d", len(payload), len(fakeJPEG))
				}
				break
			}
		})
	}

	// 3. Audio WS on both mounted routes.
	for _, route := range []string{"/ws/desktop/audio", "/api/desktop/v2/audio"} {
		t.Run("audio "+route, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			conn, resp, err := websocket.Dial(ctx, wsBase+route, nil)
			if err != nil {
				t.Fatalf("dial %s failed: %v", route, err)
			}
			if resp != nil && resp.Body != nil {
				resp.Body.Close()
			}
			defer conn.Close(websocket.StatusNormalClosure, "done")

			// Verify ping/pong or binary audio frame works on audio WS.
			pingRaw, _ := json.Marshal(map[string]any{"type": "ping", "ts": 67890, "clientTs": 67890})
			if err := conn.Write(ctx, websocket.MessageText, pingRaw); err != nil {
				t.Fatalf("write audio ping: %v", err)
			}
			gotPongOrAudio := false
			for i := 0; i < 4; i++ {
				msgType, data, err := conn.Read(ctx)
				if err != nil {
					t.Fatalf("read from %s failed: %v", route, err)
				}
				if msgType == websocket.MessageBinary && len(data) > 0 {
					gotPongOrAudio = true
					break
				}
				var pong v2.PongMsg
				if json.Unmarshal(data, &pong) == nil && pong.Type == "pong" && pong.TS > 0 && pong.ClientTS == 67890 {
					gotPongOrAudio = true
					break
				}
			}
			if !gotPongOrAudio {
				t.Fatalf("expected audio binary frame or pong on %s", route)
			}
		})
	}

	// 4. File Transfer endpoints: POST /api/desktop/v2/files, GET /api/desktop/v2/files, GET /api/desktop/v2/files/{name}.
	t.Run("files upload list and download", func(t *testing.T) {
		body := []byte("hello pebble v2 file transfer")
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/desktop/v2/files", bytes.NewReader(body))
		if err != nil {
			t.Fatalf("new upload req: %v", err)
		}
		req.Header.Set("X-Filename", "note.txt")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("upload POST failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			raw, _ := io.ReadAll(resp.Body)
			t.Fatalf("upload status = %d, body = %s", resp.StatusCode, string(raw))
		}

		// List files
		listResp, err := http.Get(ts.URL + "/api/desktop/v2/files")
		if err != nil {
			t.Fatalf("list GET failed: %v", err)
		}
		defer listResp.Body.Close()
		if listResp.StatusCode != http.StatusOK {
			t.Fatalf("list status = %d, want 200", listResp.StatusCode)
		}
		var listPayload struct {
			OK    bool                  `json:"ok"`
			Files []v2.TransferFileInfo `json:"files"`
		}
		if err := json.NewDecoder(listResp.Body).Decode(&listPayload); err != nil {
			t.Fatalf("decode list: %v", err)
		}
		if !listPayload.OK || len(listPayload.Files) != 1 || listPayload.Files[0].Name != "note.txt" {
			t.Fatalf("unexpected file list: %+v", listPayload)
		}

		// Download via /api/desktop/v2/files/{name}
		dlResp, err := http.Get(ts.URL + "/api/desktop/v2/files/note.txt")
		if err != nil {
			t.Fatalf("download GET failed: %v", err)
		}
		defer dlResp.Body.Close()
		if dlResp.StatusCode != http.StatusOK {
			t.Fatalf("download status = %d, want 200", dlResp.StatusCode)
		}
		gotBytes, _ := io.ReadAll(dlResp.Body)
		if !bytes.Equal(gotBytes, body) {
			t.Fatalf("downloaded bytes = %q, want %q", string(gotBytes), string(body))
		}
	})
}

func TestDesktopFrameMeshProxyAndLocalFallback(t *testing.T) {
	predatorJPEG := []byte{0xff, 0xd8, 0xff, 0xe0, 'P', 'R', 'E', 'D', 0xff, 0xd9}
	localDaemonJPEG := []byte{0xff, 0xd8, 0xff, 0xe0, 'M', 'A', 'C', 'M', 0xff, 0xd9}

	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/desktop/frame" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("target") {
		case "host:predator-a0c1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jpegBase64": base64.StdEncoding.EncodeToString(predatorJPEG),
			})
		case "local":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jpegBase64": base64.StdEncoding.EncodeToString(localDaemonJPEG),
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockDaemon.Close()

	pebbleClient := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL:    mockDaemon.URL,
		Token:      "test-token",
		HTTPClient: mockDaemon.Client(),
	})

	// Server linked to Pebble whose local capture fails with macOS Screen Recording TCC denial.
	srv := New(Config{
		Version:      "0.1.0",
		NodeID:       "mac-mini",
		Hostname:     "mac-mini.local",
		PebbleClient: pebbleClient,
	})
	srv.frameFn = func(_ context.Context, _ string, _, _ int) (string, error) {
		return "", errors.New("macOS Screen Recording permission is denied")
	}
	h := hostTestHandler(srv)

	// 1. Remote Mesh target proxies directly via Pebble host-daemon.
	rec := httptest.NewRecorder()
	reqRemote := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?target=host:predator-a0c1&quality=80", nil)
	reqRemote.RemoteAddr = "127.0.0.1:12345"
	h.ServeHTTP(rec, reqRemote)
	if rec.Code != http.StatusOK {
		t.Fatalf("remote frame status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("remote frame Content-Type = %q, want image/jpeg", ct)
	}
	if !bytes.Equal(rec.Body.Bytes(), predatorJPEG) {
		t.Fatalf("remote frame bytes = %x, want %x", rec.Body.Bytes(), predatorJPEG)
	}

	// 2. Local target automatically falls back to Pebble host-daemon on TCC denial.
	recLocal := httptest.NewRecorder()
	reqLocal := httptest.NewRequest(http.MethodGet, "/api/desktop/frame", nil)
	reqLocal.RemoteAddr = "127.0.0.1:12345"
	h.ServeHTTP(recLocal, reqLocal)
	if recLocal.Code != http.StatusOK {
		t.Fatalf("local fallback frame status = %d, body = %s", recLocal.Code, recLocal.Body.String())
	}
	if !bytes.Equal(recLocal.Body.Bytes(), localDaemonJPEG) {
		t.Fatalf("local fallback bytes = %x, want %x", recLocal.Body.Bytes(), localDaemonJPEG)
	}

	// 3. Standalone (unlinked) server reports 503 with permissionRequired=true on local TCC denial.
	standalone := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
	})
	standalone.frameFn = func(_ context.Context, _ string, _, _ int) (string, error) {
		return "", errors.New("macOS Screen Recording permission is denied")
	}
	recDenied := httptest.NewRecorder()
	reqDenied := httptest.NewRequest(http.MethodGet, "/api/desktop/frame", nil)
	reqDenied.RemoteAddr = "127.0.0.1:12345"
	hostTestHandler(standalone).ServeHTTP(recDenied, reqDenied)
	if recDenied.Code != http.StatusServiceUnavailable {
		t.Fatalf("standalone denied status = %d, want 503", recDenied.Code)
	}
	var errPayload struct {
		Error              string `json:"error"`
		PermissionRequired bool   `json:"permissionRequired"`
	}
	if err := json.Unmarshal(recDenied.Body.Bytes(), &errPayload); err != nil {
		t.Fatalf("unmarshal denied response: %v", err)
	}
	if !errPayload.PermissionRequired {
		t.Fatalf("expected permissionRequired=true, got %+v", errPayload)
	}

	// 4. Standalone server rejects remote target with 503.
	recRemoteNoLink := httptest.NewRecorder()
	reqRemoteNoLink := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?target=host:predator-a0c1", nil)
	reqRemoteNoLink.RemoteAddr = "127.0.0.1:12345"
	hostTestHandler(standalone).ServeHTTP(recRemoteNoLink, reqRemoteNoLink)
	if recRemoteNoLink.Code != http.StatusServiceUnavailable {
		t.Fatalf("standalone remote status = %d, want 503", recRemoteNoLink.Code)
	}
}

func TestDesktopPermissionsAndInfoReflectRealStatus(t *testing.T) {
	// 1. Standalone mode: GET /api/desktop/permissions, POST /api/desktop/permissions/request, and GET /api/info.
	var gotReqOpts desktop.PermissionRequestOptions
	standalone := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
	})
	standalone.listPermissionsFn = func(_ context.Context) (*desktop.PermissionsResponse, error) {
		return &desktop.PermissionsResponse{
			Platform: "darwin",
			Items: []desktop.PermissionItem{
				{ID: "screen_recording", Name: "Screen Recording", Status: "denied", CanPrompt: true, CanOpenSettings: true},
				{ID: "accessibility", Name: "Accessibility", Status: "not_determined", CanPrompt: true, CanOpenSettings: true},
			},
		}, nil
	}
	standalone.requestPermissionFn = func(_ context.Context, opts desktop.PermissionRequestOptions) (*desktop.PermissionRequestResult, error) {
		gotReqOpts = opts
		return &desktop.PermissionRequestResult{
			OK:             true,
			Prompted:       !opts.OpenSettings,
			OpenedSettings: opts.OpenSettings,
			Item:           desktop.PermissionItem{ID: opts.ID, Status: "denied"},
			Items: []desktop.PermissionItem{
				{ID: "screen_recording", Status: "denied"},
				{ID: "accessibility", Status: "not_determined"},
			},
		}, nil
	}

	// GET /api/info must report real false/false permissions (not hardcoded true).
	recInfo := doJSON(t, hostTestHandler(standalone), http.MethodGet, "/api/info", nil)
	if recInfo.Code != http.StatusOK {
		t.Fatalf("GET /api/info status = %d", recInfo.Code)
	}
	var infoResp struct {
		Permissions PermissionsSummary `json:"permissions"`
	}
	if err := json.Unmarshal(recInfo.Body.Bytes(), &infoResp); err != nil {
		t.Fatalf("unmarshal /api/info: %v", err)
	}
	if infoResp.Permissions.ScreenRecording || infoResp.Permissions.Accessibility {
		t.Fatalf("expected false/false permissions in standalone mode, got %+v", infoResp.Permissions)
	}

	// GET /api/desktop/permissions
	recPerms := doJSON(t, hostTestHandler(standalone), http.MethodGet, "/api/desktop/permissions?target=local", nil)
	if recPerms.Code != http.StatusOK {
		t.Fatalf("GET /api/desktop/permissions status = %d, body = %s", recPerms.Code, recPerms.Body.String())
	}
	var permsResp desktop.PermissionsResponse
	if err := json.Unmarshal(recPerms.Body.Bytes(), &permsResp); err != nil {
		t.Fatalf("unmarshal permissions: %v", err)
	}
	if permsResp.Target != "local" || permsResp.Platform != "darwin" || len(permsResp.Items) != 2 || permsResp.Items[0].Status != "denied" {
		t.Fatalf("unexpected standalone permissions: %+v", permsResp)
	}

	// POST /api/desktop/permissions/request (missing permission -> 400)
	recBad := doJSON(t, hostTestHandler(standalone), http.MethodPost, "/api/desktop/permissions/request", map[string]any{})
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty permission, got %d", recBad.Code)
	}

	// POST /api/desktop/permissions/request (valid)
	recReq := doJSON(t, hostTestHandler(standalone), http.MethodPost, "/api/desktop/permissions/request", map[string]any{
		"target":       "local",
		"permission":   "screen_recording",
		"openSettings": true,
	})
	if recReq.Code != http.StatusOK {
		t.Fatalf("POST /api/desktop/permissions/request status = %d, body = %s", recReq.Code, recReq.Body.String())
	}
	if gotReqOpts.ID != "screen_recording" || !gotReqOpts.OpenSettings {
		t.Fatalf("unexpected local request opts: %+v", gotReqOpts)
	}

	// 2. Linked Pebble mode: remote target proxies to Pebble daemon, and GET /api/info reflects Pebble daemon grant.
	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/desktop/permissions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"target":   r.URL.Query().Get("target"),
				"platform": "darwin",
				"items": []map[string]any{
					{"id": "screen_recording", "name": "Screen Recording", "status": "granted", "canPrompt": false, "canOpenSettings": true},
					{"id": "accessibility", "name": "Accessibility", "status": "granted", "canPrompt": false, "canOpenSettings": true},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/desktop/permissions/request":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":             true,
				"openedSettings": true,
				"item":           map[string]any{"id": "accessibility", "status": "granted"},
				"items":          []map[string]any{{"id": "accessibility", "status": "granted"}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockDaemon.Close()

	linked := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
		PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
			BaseURL:    mockDaemon.URL,
			Token:      "tok",
			HTTPClient: mockDaemon.Client(),
		}),
	})
	linked.listPermissionsFn = standalone.listPermissionsFn

	// GET /api/info merges linked Pebble daemon granted status since frame proxying works.
	recLinkedInfo := doJSON(t, hostTestHandler(linked), http.MethodGet, "/api/info", nil)
	if recLinkedInfo.Code != http.StatusOK {
		t.Fatalf("linked GET /api/info status = %d", recLinkedInfo.Code)
	}
	var linkedInfo struct {
		Permissions PermissionsSummary `json:"permissions"`
	}
	_ = json.Unmarshal(recLinkedInfo.Body.Bytes(), &linkedInfo)
	if !linkedInfo.Permissions.ScreenRecording || !linkedInfo.Permissions.Accessibility {
		t.Fatalf("expected linked /api/info permissions true/true via Pebble daemon, got %+v", linkedInfo.Permissions)
	}

	// GET /api/desktop/permissions?target=host:predator-a0c1 proxies to Pebble daemon.
	recRemotePerms := doJSON(t, hostTestHandler(linked), http.MethodGet, "/api/desktop/permissions?target=host:predator-a0c1", nil)
	if recRemotePerms.Code != http.StatusOK {
		t.Fatalf("remote permissions status = %d, body = %s", recRemotePerms.Code, recRemotePerms.Body.String())
	}
	var remotePerms desktop.PermissionsResponse
	_ = json.Unmarshal(recRemotePerms.Body.Bytes(), &remotePerms)
	if remotePerms.Target != "host:predator-a0c1" || len(remotePerms.Items) != 2 || remotePerms.Items[0].Status != "granted" {
		t.Fatalf("unexpected remote permissions: %+v", remotePerms)
	}

	// POST /api/desktop/permissions/request for remote target proxies to Pebble daemon.
	recRemoteReq := doJSON(t, hostTestHandler(linked), http.MethodPost, "/api/desktop/permissions/request", map[string]any{
		"target":       "host:predator-a0c1",
		"permission":   "accessibility",
		"openSettings": true,
	})
	if recRemoteReq.Code != http.StatusOK {
		t.Fatalf("remote permission request status = %d, body = %s", recRemoteReq.Code, recRemoteReq.Body.String())
	}
	var remoteReqRes desktop.PermissionRequestResult
	_ = json.Unmarshal(recRemoteReq.Body.Bytes(), &remoteReqRes)
	if !remoteReqRes.OK || !remoteReqRes.OpenedSettings || remoteReqRes.Item.ID != "accessibility" {
		t.Fatalf("unexpected remote permission request result: %+v", remoteReqRes)
	}
}

func TestDesktopPermissionsLocalPriorityWhenPebbleLinked(t *testing.T) {
	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/desktop/permissions" {
			writeJSON(w, http.StatusOK, desktop.PermissionsResponse{
				Target:     "local",
				Platform:   "darwin",
				BundlePath: "/Applications/Pebble.app",
				Items: []desktop.PermissionItem{
					{ID: "screen_recording", Name: "Screen Recording", Status: "not_determined"},
					{ID: "accessibility", Name: "Accessibility", Status: "granted"},
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer mockDaemon.Close()

	srv := New(Config{
		Version:  "1.1.19",
		NodeID:   "mbp",
		Hostname: "mbp.local",
		PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
			BaseURL:    mockDaemon.URL,
			Token:      "tok",
			HTTPClient: mockDaemon.Client(),
		}),
	})
	srv.listPermissionsFn = func(_ context.Context) (*desktop.PermissionsResponse, error) {
		return &desktop.PermissionsResponse{
			Target:     "local",
			Platform:   "darwin",
			BundlePath: "/Applications/PebbleRemoteDesktop.app",
			Items: []desktop.PermissionItem{
				{ID: "screen_recording", Name: "Screen Recording", Status: "granted"},
				{ID: "accessibility", Name: "Accessibility", Status: "granted"},
			},
		}, nil
	}

	rec := doJSON(t, hostTestHandler(srv), http.MethodGet, "/api/desktop/permissions?target=local", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/desktop/permissions?target=local status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got desktop.PermissionsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.BundlePath != "/Applications/PebbleRemoteDesktop.app" {
		t.Fatalf("expected local bundlePath /Applications/PebbleRemoteDesktop.app, got %q", got.BundlePath)
	}
	if corePermissionsGrantedCount(&got) != 2 {
		t.Fatalf("expected both local core permissions granted, got %+v", got.Items)
	}
}

func TestDesktopPermissionsNonDarwinPlatform(t *testing.T) {
	for _, platform := range []string{"windows", "linux"} {
		t.Run(platform, func(t *testing.T) {
			var requestCalled atomic.Bool
			srv := New(Config{
				Version:  "0.1.0",
				NodeID:   "win-pc",
				Hostname: "workstation",
				Desktop:  &desktop.Engine{},
				PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
					BaseURL: "http://127.0.0.1:1",
					Token:   "tok",
				}),
			})
			// Simulate pebble-kit/desktop/permissions_other.go output on non-darwin hosts.
			srv.listPermissionsFn = func(_ context.Context) (*desktop.PermissionsResponse, error) {
				return &desktop.PermissionsResponse{
					Platform: platform,
					Items: []desktop.PermissionItem{
						{ID: "screen_recording", Name: "Screen Recording", Status: "unsupported", CanPrompt: false, CanOpenSettings: false},
						{ID: "accessibility", Name: "Accessibility", Status: "unsupported", CanPrompt: false, CanOpenSettings: false},
					},
				}, nil
			}
			srv.requestPermissionFn = func(_ context.Context, _ desktop.PermissionRequestOptions) (*desktop.PermissionRequestResult, error) {
				requestCalled.Store(true)
				return nil, errors.New("should not trigger OS permission prompt on non-darwin")
			}

			// 1. GET /api/info reports required=false and screenRecording/accessibility=true.
			recInfo := doJSON(t, hostTestHandler(srv), http.MethodGet, "/api/info", nil)
			if recInfo.Code != http.StatusOK {
				t.Fatalf("GET /api/info status = %d, body = %s", recInfo.Code, recInfo.Body.String())
			}
			var infoResp struct {
				Permissions PermissionsSummary `json:"permissions"`
			}
			if err := json.Unmarshal(recInfo.Body.Bytes(), &infoResp); err != nil {
				t.Fatalf("unmarshal /api/info: %v", err)
			}
			if infoResp.Permissions.Platform != platform || infoResp.Permissions.Required ||
				!infoResp.Permissions.ScreenRecording || !infoResp.Permissions.Accessibility {
				t.Fatalf("unexpected non-darwin /api/info permissions: %+v", infoResp.Permissions)
			}

			// 2. GET /api/bootstrap reports the same non-darwin permissions summary.
			recBoot := doJSON(t, hostTestHandler(srv), http.MethodGet, "/api/bootstrap", nil)
			if recBoot.Code != http.StatusOK {
				t.Fatalf("GET /api/bootstrap status = %d, body = %s", recBoot.Code, recBoot.Body.String())
			}
			var bootResp struct {
				Permissions PermissionsSummary `json:"permissions"`
			}
			if err := json.Unmarshal(recBoot.Body.Bytes(), &bootResp); err != nil {
				t.Fatalf("unmarshal /api/bootstrap: %v", err)
			}
			if bootResp.Permissions.Platform != platform || bootResp.Permissions.Required ||
				!bootResp.Permissions.ScreenRecording || !bootResp.Permissions.Accessibility {
				t.Fatalf("unexpected non-darwin /api/bootstrap permissions: %+v", bootResp.Permissions)
			}

			// 3. GET /api/desktop/permissions normalizes unsupported -> not_required and sets required=false.
			srvStandalone := New(Config{
				Version:  "0.1.0",
				NodeID:   "win-pc",
				Hostname: "workstation",
			})
			srvStandalone.listPermissionsFn = srv.listPermissionsFn
			srvStandalone.requestPermissionFn = srv.requestPermissionFn

			recPerms := doJSON(t, hostTestHandler(srvStandalone), http.MethodGet, "/api/desktop/permissions?target=local", nil)
			if recPerms.Code != http.StatusOK {
				t.Fatalf("GET /api/desktop/permissions status = %d, body = %s", recPerms.Code, recPerms.Body.String())
			}
			var permsResp struct {
				Target   string                   `json:"target"`
				Platform string                   `json:"platform"`
				Required bool                     `json:"required"`
				Items    []desktop.PermissionItem `json:"items"`
			}
			if err := json.Unmarshal(recPerms.Body.Bytes(), &permsResp); err != nil {
				t.Fatalf("unmarshal permissions: %v", err)
			}
			if permsResp.Platform != platform || permsResp.Required || len(permsResp.Items) != 2 {
				t.Fatalf("unexpected non-darwin permissions response: %+v", permsResp)
			}
			for _, it := range permsResp.Items {
				if it.Status != "not_required" || it.CanPrompt || it.CanOpenSettings {
					t.Fatalf("expected not_required non-promptable item, got %+v", it)
				}
			}

			// 4. POST /api/desktop/permissions/request succeeds cleanly with notRequired=true and never prompts OS.
			recReq := doJSON(t, hostTestHandler(srvStandalone), http.MethodPost, "/api/desktop/permissions/request", map[string]any{
				"target":       "local",
				"permission":   "screen_recording",
				"openSettings": true,
			})
			if recReq.Code != http.StatusOK {
				t.Fatalf("POST /api/desktop/permissions/request status = %d, body = %s", recReq.Code, recReq.Body.String())
			}
			var reqResp struct {
				OK             bool                     `json:"ok"`
				Platform       string                   `json:"platform"`
				Required       bool                     `json:"required"`
				NotRequired    bool                     `json:"notRequired"`
				Prompted       bool                     `json:"prompted"`
				OpenedSettings bool                     `json:"openedSettings"`
				Item           desktop.PermissionItem   `json:"item"`
				Items          []desktop.PermissionItem `json:"items"`
			}
			if err := json.Unmarshal(recReq.Body.Bytes(), &reqResp); err != nil {
				t.Fatalf("unmarshal permission request: %v", err)
			}
			if !reqResp.OK || reqResp.Platform != platform || reqResp.Required || !reqResp.NotRequired ||
				reqResp.Prompted || reqResp.OpenedSettings || reqResp.Item.Status != "not_required" {
				t.Fatalf("unexpected non-darwin permission request response: %+v", reqResp)
			}
			if requestCalled.Load() {
				t.Fatalf("requestLocalPermission must not be invoked on %s", platform)
			}

			// 5. Unknown permission ID still returns 400.
			recBad := doJSON(t, hostTestHandler(srvStandalone), http.MethodPost, "/api/desktop/permissions/request", map[string]any{
				"permission": "nonexistent_perm",
			})
			if recBad.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 for unknown permission on %s, got %d", platform, recBad.Code)
			}

			// 6. Local non-darwin host with linked Pebble daemon must NOT needlessly proxy local streams.
			plainReq := httptest.NewRequest(http.MethodGet, "/ws/desktop/v2", nil)
			if srv.shouldProxyDesktopToPebble(plainReq, "local", false) || srv.shouldProxyDesktopToPebble(plainReq, "", true) {
				t.Fatalf("expected local non-darwin target NOT to proxy to Pebble daemon")
			}

			// 7. Desktop V2 control hello reports "not_required" instead of "denied".
			defer srvStandalone.Close()
			ts := httptest.NewServer(hostTestHandler(srvStandalone))
			defer ts.Close()
			wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/desktop/control"
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			conn, resp, err := websocket.Dial(ctx, wsURL, nil)
			if err != nil {
				t.Fatalf("dial control WS failed: %v", err)
			}
			if resp != nil && resp.Body != nil {
				resp.Body.Close()
			}
			defer conn.Close(websocket.StatusNormalClosure, "done")
			_, rawHello, err := conn.Read(ctx)
			if err != nil {
				t.Fatalf("read control hello failed: %v", err)
			}
			var hello v2.ControlHelloMsg
			if err := json.Unmarshal(rawHello, &hello); err != nil {
				t.Fatalf("unmarshal hello: %v", err)
			}
			if hello.Permissions.ScreenRecording != "not_required" || hello.Permissions.Accessibility != "not_required" {
				t.Fatalf("expected not_required in V2 hello on %s, got %+v", platform, hello.Permissions)
			}
		})
	}
}

func TestShouldProxyDesktopToPebble(t *testing.T) {
	plainReq := httptest.NewRequest(http.MethodGet, "/ws/desktop/v2", nil)
	hopReq := httptest.NewRequest(http.MethodGet, "/ws/desktop/v2", nil)
	hopReq.Header.Set(bridge.DesktopProxyHopHeader, "1")

	// 1. Unlinked standalone server never proxies.
	standalone := New(Config{Version: "0.1.0", NodeID: "mac-mini", Hostname: "mac-mini.local"})
	if standalone.shouldProxyDesktopToPebble(plainReq, "", false) ||
		standalone.shouldProxyDesktopToPebble(plainReq, "local", true) ||
		standalone.shouldProxyDesktopToPebble(plainReq, "host:predator-a0c1", false) {
		t.Fatalf("standalone server must never proxy to pebble")
	}

	client := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL: "http://127.0.0.1:1",
		Token:   "tok",
	})

	// 2. Linked server with nil desktop engine proxies both remote and local targets,
	// unless X-Pebble-Desktop-Hop is already present.
	linkedNoDesktop := New(Config{
		Version:      "0.1.0",
		NodeID:       "mac-mini",
		Hostname:     "mac-mini.local",
		PebbleClient: client,
	})
	if !linkedNoDesktop.shouldProxyDesktopToPebble(plainReq, "host:predator-a0c1", false) {
		t.Fatalf("expected remote target to proxy")
	}
	if !linkedNoDesktop.shouldProxyDesktopToPebble(plainReq, "host:luks-macbook-pro-local-4693", true) {
		t.Fatalf("expected remote MacBook target to proxy")
	}
	if !linkedNoDesktop.shouldProxyDesktopToPebble(plainReq, "", false) || !linkedNoDesktop.shouldProxyDesktopToPebble(plainReq, "local", true) {
		t.Fatalf("expected local target with nil desktop engine to proxy")
	}
	if linkedNoDesktop.shouldProxyDesktopToPebble(hopReq, "local", false) ||
		linkedNoDesktop.shouldProxyDesktopToPebble(hopReq, "local", true) ||
		linkedNoDesktop.shouldProxyDesktopToPebble(hopReq, "host:predator-a0c1", false) {
		t.Fatalf("expected X-Pebble-Desktop-Hop header to block loopback proxying")
	}

	// 3. Linked server with non-nil desktop engine checks exact required permissions per endpoint.
	linkedWithDesktop := New(Config{
		Version:      "0.1.0",
		NodeID:       "mac-mini",
		Hostname:     "mac-mini.local",
		Desktop:      &desktop.Engine{},
		PebbleClient: client,
	})

	// Screen Recording denied, Accessibility granted -> both video/audio and control/input proxy.
	linkedWithDesktop.listPermissionsFn = func(_ context.Context) (*desktop.PermissionsResponse, error) {
		return &desktop.PermissionsResponse{
			Platform: "darwin",
			Items: []desktop.PermissionItem{
				{ID: "screen_recording", Status: "denied"},
				{ID: "accessibility", Status: "granted"},
			},
		}, nil
	}
	if !linkedWithDesktop.shouldProxyDesktopToPebble(plainReq, "local", false) || !linkedWithDesktop.shouldProxyDesktopToPebble(plainReq, "", true) {
		t.Fatalf("expected local target to proxy when local screen_recording is denied")
	}
	if linkedWithDesktop.shouldProxyDesktopToPebble(hopReq, "local", false) {
		t.Fatalf("expected X-Pebble-Desktop-Hop to prevent proxy even when local screen_recording is denied")
	}

	// Screen Recording granted, Accessibility denied -> video/audio stays local, control/input proxies!
	linkedWithDesktop.listPermissionsFn = func(_ context.Context) (*desktop.PermissionsResponse, error) {
		return &desktop.PermissionsResponse{
			Platform: "darwin",
			Items: []desktop.PermissionItem{
				{ID: "screen_recording", Status: "granted"},
				{ID: "accessibility", Status: "denied"},
			},
		}, nil
	}
	if linkedWithDesktop.shouldProxyDesktopToPebble(plainReq, "local", false) {
		t.Fatalf("expected video/audio local target NOT to proxy when screen_recording is granted")
	}
	if !linkedWithDesktop.shouldProxyDesktopToPebble(plainReq, "local", true) {
		t.Fatalf("expected control/input local target to proxy when accessibility is denied")
	}
	if linkedWithDesktop.shouldProxyDesktopToPebble(hopReq, "local", true) {
		t.Fatalf("expected X-Pebble-Desktop-Hop to prevent control/input loopback proxy")
	}

	// Both Screen Recording and Accessibility granted -> local targets stay local, remote still proxies.
	linkedWithDesktop.listPermissionsFn = func(_ context.Context) (*desktop.PermissionsResponse, error) {
		return &desktop.PermissionsResponse{
			Platform: "darwin",
			Items: []desktop.PermissionItem{
				{ID: "screen_recording", Status: "granted"},
				{ID: "accessibility", Status: "granted"},
			},
		}, nil
	}
	if linkedWithDesktop.shouldProxyDesktopToPebble(plainReq, "local", false) || linkedWithDesktop.shouldProxyDesktopToPebble(plainReq, "", true) {
		t.Fatalf("expected local target NOT to proxy when both permissions are granted")
	}
	if !linkedWithDesktop.shouldProxyDesktopToPebble(plainReq, "host:predator-a0c1", false) {
		t.Fatalf("expected remote target to still proxy when local permissions are granted")
	}
}

func TestDesktopProxyHopHeaderPreventsLoopback(t *testing.T) {
	var daemonHits atomic.Int32
	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		daemonHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer mockDaemon.Close()

	var localInputCount atomic.Int32
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
		PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
			BaseURL:    mockDaemon.URL,
			Token:      "tok",
			HTTPClient: mockDaemon.Client(),
		}),
	})
	srv.frameFn = func(_ context.Context, _ string, _, _ int) (string, error) {
		return "", errors.New("macOS Screen Recording permission is denied")
	}
	srv.sendInputFn = func(_ context.Context, _ desktop.UnifiedInput) error {
		localInputCount.Add(1)
		return nil
	}
	srv.desktopV2 = v2.NewHandler(v2.Options{
		Target:          "mac-mini",
		CanonicalTarget: "mac-mini",
		SendInput: func(ctx context.Context, ev desktop.UnifiedInput) error {
			return srv.dispatchInput(ctx, ev)
		},
		Permissions: func(_ context.Context) v2.PermissionsState {
			return v2.PermissionsState{ScreenRecording: "denied", Accessibility: "denied"}
		},
	})
	srv.mux = http.NewServeMux()
	srv.registerRoutes()

	defer srv.Close()
	ts := httptest.NewServer(hostTestHandler(srv))
	defer ts.Close()

	// 1. GET /api/desktop/frame with X-Pebble-Desktop-Hop: 1 must NOT fall back to Pebble daemon.
	frameReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/desktop/frame", nil)
	frameReq.Header.Set(bridge.DesktopProxyHopHeader, "1")
	frameResp, err := http.DefaultClient.Do(frameReq)
	if err != nil {
		t.Fatalf("GET /api/desktop/frame: %v", err)
	}
	frameResp.Body.Close()
	if frameResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("frame with hop header status = %d, want 503 (no fallback loop)", frameResp.StatusCode)
	}

	// 2. POST /api/desktop/input with X-Pebble-Desktop-Hop: 1 must dispatch locally and NOT proxy to Pebble daemon.
	inputReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/desktop/input", strings.NewReader(`{"kind":"click","x":10,"y":20}`))
	inputReq.Header.Set("Content-Type", "application/json")
	inputReq.Header.Set(bridge.DesktopProxyHopHeader, "1")
	inputResp, err := http.DefaultClient.Do(inputReq)
	if err != nil {
		t.Fatalf("POST /api/desktop/input: %v", err)
	}
	inputResp.Body.Close()
	if inputResp.StatusCode != http.StatusOK {
		t.Fatalf("input with hop header status = %d, want 200", inputResp.StatusCode)
	}
	if localInputCount.Load() != 1 {
		t.Fatalf("expected 1 local input dispatch, got %d", localInputCount.Load())
	}

	// 3. GET /ws/desktop/control with X-Pebble-Desktop-Hop: 1 must hit local desktopV2 instead of proxying to Pebble daemon.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/desktop/control"
	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			bridge.DesktopProxyHopHeader: []string{"1"},
		},
	})
	if err != nil {
		t.Fatalf("dial control WS with hop header failed: %v", err)
	}
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}
	defer conn.Close(websocket.StatusNormalClosure, "done")

	_, rawHello, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read local control hello failed: %v", err)
	}
	var hello v2.ControlHelloMsg
	if err := json.Unmarshal(rawHello, &hello); err != nil || hello.Target != "mac-mini" {
		t.Fatalf("expected local desktopV2 hello for mac-mini, got %s (err=%v)", string(rawHello), err)
	}

	if hits := daemonHits.Load(); hits != 0 {
		t.Fatalf("expected 0 upstream Pebble daemon hits when %s is set, got %d", bridge.DesktopProxyHopHeader, hits)
	}
}

func TestDesktopV2MeshWebSocketAndInputProxy(t *testing.T) {
	const wantToken = "mesh-v2-secret"

	type upstreamHit struct {
		Path   string
		Query  string
		Auth   string
		Origin string
		Body   string
	}
	hits := make(chan upstreamHit, 16)

	var mockDaemonURL string
	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+wantToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/desktop/v2/video/ws", "/api/desktop/v2/control/ws", "/api/desktop/v2/audio/ws":
			hits <- upstreamHit{
				Path:   r.URL.Path,
				Query:  r.URL.RawQuery,
				Auth:   r.Header.Get("Authorization"),
				Origin: r.Header.Get("Origin"),
			}
			// Default websocket.Accept validates same-origin against Host.
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close(websocket.StatusNormalClosure, "done")
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()

			payload := map[string]string{
				"upstreamPath": r.URL.Path,
				"target":       r.URL.Query().Get("target"),
			}
			raw, _ := json.Marshal(payload)
			_ = conn.Write(ctx, websocket.MessageText, raw)
			// Keep open briefly until client closes or sends a message.
			_, _, _ = conn.Read(ctx)
		case "/api/desktop/input":
			body, _ := io.ReadAll(r.Body)
			hits <- upstreamHit{
				Path:   r.URL.Path,
				Query:  r.URL.RawQuery,
				Auth:   r.Header.Get("Authorization"),
				Origin: r.Header.Get("Origin"),
				Body:   string(body),
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true,"proxied":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockDaemon.Close()
	mockDaemonURL = mockDaemon.URL

	linked := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
		PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
			BaseURL:    mockDaemonURL,
			Token:      wantToken,
			HTTPClient: mockDaemon.Client(),
		}),
	})

	defer linked.Close()
	ts := httptest.NewServer(hostTestHandler(linked))
	defer ts.Close()
	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")

	// 1. All 6 V2 WebSocket routes proxy to their exact Pebble daemon upstream paths.
	wsCases := []struct {
		clientRoute  string
		wantUpstream string
		wantTarget   string
	}{
		{"/ws/desktop/v2?target=host:predator-a0c1&preset=smooth", "/api/desktop/v2/video/ws", "host:predator-a0c1"},
		{"/api/desktop/v2/video?target=host:luks-macbook-pro-local-4693&preset=sharp", "/api/desktop/v2/video/ws", "host:luks-macbook-pro-local-4693"},
		{"/ws/desktop/control?target=host:predator-a0c1", "/api/desktop/v2/control/ws", "host:predator-a0c1"},
		{"/api/desktop/v2/control?target=host:predator-a0c1", "/api/desktop/v2/control/ws", "host:predator-a0c1"},
		{"/ws/desktop/audio?target=host:predator-a0c1", "/api/desktop/v2/audio/ws", "host:predator-a0c1"},
		{"/api/desktop/v2/audio?target=local", "/api/desktop/v2/audio/ws", "local"},
	}

	for _, tc := range wsCases {
		t.Run("ws_proxy "+tc.clientRoute, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			conn, resp, err := websocket.Dial(ctx, wsBase+tc.clientRoute, &websocket.DialOptions{
				HTTPHeader: http.Header{
					"Origin": []string{ts.URL},
				},
			})
			if err != nil {
				t.Fatalf("dial %s failed: %v", tc.clientRoute, err)
			}
			if resp != nil && resp.Body != nil {
				resp.Body.Close()
			}
			defer conn.Close(websocket.StatusNormalClosure, "done")

			_, raw, err := conn.Read(ctx)
			if err != nil {
				t.Fatalf("read %s failed: %v", tc.clientRoute, err)
			}
			var got struct {
				UpstreamPath string `json:"upstreamPath"`
				Target       string `json:"target"`
			}
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("unmarshal ws payload: %v", err)
			}
			if got.UpstreamPath != tc.wantUpstream || got.Target != tc.wantTarget {
				t.Fatalf("got %+v, want path=%s target=%s", got, tc.wantUpstream, tc.wantTarget)
			}

			hit := <-hits
			if hit.Path != tc.wantUpstream || hit.Auth != "Bearer "+wantToken || hit.Origin != mockDaemonURL {
				t.Fatalf("unexpected upstream hit: %+v", hit)
			}
		})
	}

	// 2. POST /api/desktop/input proxies via query param target AND JSON body target.
	for _, tc := range []struct {
		name  string
		path  string
		body  string
		query string
	}{
		{
			name:  "query target",
			path:  "/api/desktop/input?target=host:predator-a0c1",
			body:  `{"kind":"click","x":300,"y":400}`,
			query: "target=host:predator-a0c1",
		},
		{
			name:  "body target",
			path:  "/api/desktop/input",
			body:  `{"target":"host:luks-macbook-pro-local-4693","kind":"type","text":"hello"}`,
			query: "",
		},
	} {
		t.Run("input_proxy "+tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, ts.URL+tc.path, strings.NewReader(tc.body))
			if err != nil {
				t.Fatalf("new req: %v", err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", "http://192.168.31.50:7890")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("POST %s failed: %v", tc.path, err)
			}
			defer resp.Body.Close()
			raw, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"proxied":true`) {
				t.Fatalf("unexpected response: status=%d body=%s", resp.StatusCode, string(raw))
			}

			hit := <-hits
			if hit.Path != "/api/desktop/input" || hit.Query != tc.query || hit.Body != tc.body || hit.Origin != mockDaemonURL {
				t.Fatalf("unexpected upstream input hit: %+v", hit)
			}
		})
	}

	// 3. Standalone (unlinked) server dispatches local POST /api/desktop/input and rejects remote targets with 503.
	var localInput desktop.UnifiedInput
	standalone := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
	})
	standalone.sendInputFn = func(_ context.Context, ev desktop.UnifiedInput) error {
		localInput = ev
		return nil
	}

	recLocal := doJSON(t, hostTestHandler(standalone), http.MethodPost, "/api/desktop/input", map[string]any{
		"kind": "click",
		"x":    150,
		"y":    250,
	})
	if recLocal.Code != http.StatusOK {
		t.Fatalf("standalone local input status = %d, body = %s", recLocal.Code, recLocal.Body.String())
	}
	if localInput.Kind != "click" || localInput.X == nil || *localInput.X != 150 || localInput.Y == nil || *localInput.Y != 250 {
		t.Fatalf("unexpected local dispatched input: %+v", localInput)
	}

	recRemoteInput := doJSON(t, hostTestHandler(standalone), http.MethodPost, "/api/desktop/input?target=host:predator-a0c1", map[string]any{
		"kind": "click",
		"x":    10,
		"y":    20,
	})
	if recRemoteInput.Code != http.StatusServiceUnavailable {
		t.Fatalf("standalone remote input status = %d, want 503", recRemoteInput.Code)
	}

	recRemoteWS := httptest.NewRecorder()
	reqRemoteWS := httptest.NewRequest(http.MethodGet, "/ws/desktop/v2?target=host:predator-a0c1", nil)
	reqRemoteWS.RemoteAddr = "127.0.0.1:12345"
	hostTestHandler(standalone).ServeHTTP(recRemoteWS, reqRemoteWS)
	if recRemoteWS.Code != http.StatusServiceUnavailable {
		t.Fatalf("standalone remote WS status = %d, want 503", recRemoteWS.Code)
	}
}

func TestDesktopFrameSingleflightAndSWR(t *testing.T) {
	t.Parallel()
	frame1 := []byte{0xff, 0xd8, 0xff, 0xe0, 'F', 'R', 'M', '1', 0xff, 0xd9}
	frame2 := []byte{0xff, 0xd8, 0xff, 0xe0, 'F', 'R', 'M', '2', 0xff, 0xd9}
	frame1B64 := base64.StdEncoding.EncodeToString(frame1)
	frame2B64 := base64.StdEncoding.EncodeToString(frame2)

	var captures atomic.Int32
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
	})
	defer srv.Close()
	srv.frameFn = func(_ context.Context, _ string, _, _ int) (string, error) {
		n := captures.Add(1)
		time.Sleep(15 * time.Millisecond)
		if n == 1 {
			return frame1B64, nil
		}
		return frame2B64, nil
	}
	h := hostTestHandler(srv)

	// 1. 32 concurrent requests coalesce into 1 capture call.
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?maxWidth=640", nil)
			req.RemoteAddr = "127.0.0.1:12345"
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), frame1) {
				t.Errorf("concurrent frame mismatch: code=%d body=%x", rec.Code, rec.Body.Bytes())
			}
		}()
	}
	wg.Wait()
	if got := captures.Load(); got != 1 {
		t.Fatalf("expected 1 capture across 32 concurrent requests, got %d", got)
	}

	// 2. Age entry past 100ms fresh TTL (still within 500ms SWR window):
	// serves stale frame1 immediately while asynchronously refreshing to frame2.
	srv.frameCacheMu.Lock()
	for _, ent := range srv.frameCache {
		ent.freshUntil = time.Now().Add(-50 * time.Millisecond).UnixNano()
		ent.staleUntil = time.Now().Add(350 * time.Millisecond).UnixNano()
	}
	srv.frameCacheMu.Unlock()
	start := time.Now()
	recStale := httptest.NewRecorder()
	reqStale := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?maxWidth=640", nil)
	reqStale.RemoteAddr = "127.0.0.1:12345"
	h.ServeHTTP(recStale, reqStale)
	elapsed := time.Since(start)
	if recStale.Code != http.StatusOK || !bytes.Equal(recStale.Body.Bytes(), frame1) {
		t.Fatalf("expected immediate stale frame1, got code=%d body=%x", recStale.Code, recStale.Body.Bytes())
	}
	if elapsed > 10*time.Millisecond {
		t.Fatalf("SWR hit took %v, expected immediate memory serve", elapsed)
	}

	// 3. Wait for async background refresh to complete, then verify frame2 is served.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		recFresh := httptest.NewRecorder()
		reqFresh := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?maxWidth=640", nil)
		reqFresh.RemoteAddr = "127.0.0.1:12345"
		h.ServeHTTP(recFresh, reqFresh)
		if bytes.Equal(recFresh.Body.Bytes(), frame2) {
			return
		}
		time.Sleep(2 * time.Millisecond) // sleep:allow bounded polling interval within 500ms deadline
	}
	t.Fatalf("timed out waiting for SWR background refresh to serve frame2 (captures=%d)", captures.Load())
}

func TestDesktopPermissionsCacheInvalidatedOnRequest(t *testing.T) {
	var permCalls atomic.Int32
	var granted atomic.Bool

	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
	})
	srv.listPermissionsFn = func(_ context.Context) (*desktop.PermissionsResponse, error) {
		permCalls.Add(1)
		status := "denied"
		if granted.Load() {
			status = "granted"
		}
		return &desktop.PermissionsResponse{
			Platform: "darwin",
			Items: []desktop.PermissionItem{
				{ID: "screen_recording", Name: "Screen Recording", Status: status},
				{ID: "accessibility", Name: "Accessibility", Status: status},
			},
		}, nil
	}
	srv.requestPermissionFn = func(_ context.Context, opts desktop.PermissionRequestOptions) (*desktop.PermissionRequestResult, error) {
		granted.Store(true)
		return &desktop.PermissionRequestResult{
			OK:    true,
			Item:  desktop.PermissionItem{ID: opts.ID, Status: "granted"},
			Items: []desktop.PermissionItem{{ID: opts.ID, Status: "granted"}},
		}, nil
	}
	h := hostTestHandler(srv)

	// Warm both /api/desktop/permissions and /api/info -> single inspectLocalPermissions call.
	doJSON(t, h, http.MethodGet, "/api/desktop/permissions", nil)
	doJSON(t, h, http.MethodGet, "/api/desktop/permissions", nil)
	doJSON(t, h, http.MethodGet, "/api/info", nil)
	doJSON(t, h, http.MethodGet, "/api/info", nil)
	if permCalls.Load() != 1 {
		t.Fatalf("expected 1 inspectLocalPermissions call while cached, got %d", permCalls.Load())
	}

	// POST /api/desktop/permissions/request immediately invalidates both caches.
	recReq := doJSON(t, h, http.MethodPost, "/api/desktop/permissions/request", map[string]any{
		"permission": "screen_recording",
	})
	if recReq.Code != http.StatusOK {
		t.Fatalf("permission request status = %d", recReq.Code)
	}

	recInfo := doJSON(t, h, http.MethodGet, "/api/info", nil)
	var infoResp struct {
		Permissions PermissionsSummary `json:"permissions"`
	}
	if err := json.Unmarshal(recInfo.Body.Bytes(), &infoResp); err != nil {
		t.Fatalf("unmarshal /api/info: %v", err)
	}
	if !infoResp.Permissions.ScreenRecording || !infoResp.Permissions.Accessibility {
		t.Fatalf("expected refreshed true/true permissions after invalidation, got %+v", infoResp.Permissions)
	}
	if permCalls.Load() != 2 {
		t.Fatalf("expected 2 inspectLocalPermissions calls after invalidation, got %d", permCalls.Load())
	}
}

func TestHandleDesktopPermissionsNonDarwinSkipsPebbleFallback(t *testing.T) {
	var pebbleCalls atomic.Int32
	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pebbleCalls.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"platform":"linux","items":[]}`))
	}))
	defer mockDaemon.Close()

	for _, plat := range []string{"linux", "windows"} {
		t.Run(plat, func(t *testing.T) {
			pebbleCalls.Store(0)
			srv := New(Config{
				Version:  "0.1.0",
				NodeID:   "host-" + plat,
				Hostname: plat + ".local",
				Desktop:  &desktop.Engine{},
				PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
					BaseURL: mockDaemon.URL,
					Token:   "tok",
				}),
			})
			srv.listPermissionsFn = func(_ context.Context) (*desktop.PermissionsResponse, error) {
				return &desktop.PermissionsResponse{
					Platform: plat,
					Items: []desktop.PermissionItem{
						{ID: "screen_recording", Status: "unsupported"},
						{ID: "accessibility", Status: "unsupported"},
					},
				}, nil
			}
			h := hostTestHandler(srv)
			req := httptest.NewRequest(http.MethodGet, "/api/desktop/permissions?target=local", nil)
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			if got := pebbleCalls.Load(); got != 0 {
				t.Fatalf("expected 0 Pebble daemon calls on %s, got %d", plat, got)
			}
		})
	}
}

func TestHandleDesktopInputFallbackProxyFastAndAuthRetry(t *testing.T) {
	homeDir := t.TempDir()
	pebbleDir := filepath.Join(homeDir, ".pebble")
	if err := os.MkdirAll(pebbleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PEBBLE_API_TOKEN", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(homeDir, "xdg"))
	cfgPath := filepath.Join(pebbleDir, "agent-vault.token")
	if err := os.WriteFile(cfgPath, []byte("stale-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	var lastBody atomic.Value
	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		lastBody.Store(string(body))
		if r.Header.Get(bridge.DesktopProxyHopHeader) != "1" {
			t.Errorf("missing %s header", bridge.DesktopProxyHopHeader)
		}
		if calls.Add(1) == 1 {
			_ = os.WriteFile(cfgPath, []byte("fresh-token-2\n"), 0o600)
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer fresh-token-2" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer mockDaemon.Close()

	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
		Desktop:  &desktop.Engine{},
		PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
			BaseURL: mockDaemon.URL,
			HomeDir: homeDir,
		}),
	})
	srv.listPermissionsFn = func(_ context.Context) (*desktop.PermissionsResponse, error) {
		return &desktop.PermissionsResponse{
			Platform: "darwin",
			Items: []desktop.PermissionItem{
				{ID: "screen_recording", Status: "granted"},
				{ID: "accessibility", Status: "denied"},
			},
		}, nil
	}
	h := hostTestHandler(srv)
	payload := `{"kind":"click","x":0.25,"y":0.75}`
	req := httptest.NewRequest(http.MethodPost, "/api/desktop/input", strings.NewReader(payload))
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 upstream attempts (401 retry), got %d", calls.Load())
	}
	if got, _ := lastBody.Load().(string); got != payload {
		t.Fatalf("retried body = %q, want %q", got, payload)
	}
}

func TestDesktopV2MultiViewerSingleControllerTakeoverAndDisconnect(t *testing.T) {
	var inputCount atomic.Int32
	inputCh := make(chan desktop.UnifiedInput, 16)
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini-v2",
		Hostname: "mac-mini.local",
		PermissionsFn: func(_ context.Context) PermissionsSummary {
			return PermissionsSummary{ScreenRecording: true, Accessibility: true}
		},
		DisplaysFn: func(_ context.Context) []DisplayInfo {
			return []DisplayInfo{{ID: "main", Name: "Primary", Width: 1920, Height: 1080, Primary: true}}
		},
	})
	srv.desktopV2 = v2.NewHandler(v2.Options{
		Engine:             srv.desktop,
		SessionCoordinator: srv.desktopSessionCoord,
		Target:             srv.nodeID,
		CanonicalTarget:    srv.nodeID,
		SendInput: func(_ context.Context, ev desktop.UnifiedInput) error {
			inputCount.Add(1)
			inputCh <- ev
			return nil
		},
		Permissions: func(_ context.Context) v2.PermissionsState {
			return v2.PermissionsState{ScreenRecording: "granted", Accessibility: "granted"}
		},
	})
	ts := httptest.NewServer(hostTestHandler(srv))
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/desktop/control"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	readJSONType := func(conn *websocket.Conn, wantType string) map[string]any {
		t.Helper()
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				t.Fatalf("read %s: %v", wantType, err)
			}
			var msg map[string]any
			if err := json.Unmarshal(data, &msg); err != nil {
				t.Fatalf("unmarshal %s: %v", wantType, err)
			}
			if typ, _ := msg["type"].(string); typ == wantType {
				return msg
			}
		}
	}

	c1, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial c1: %v", err)
	}
	defer c1.CloseNow()
	hello1 := readJSONType(c1, "hello")
	if role, _ := hello1["role"].(string); role != string(desktop.ControlRoleController) {
		t.Fatalf("c1 hello role = %q, want controller", role)
	}
	if vo, _ := hello1["viewOnly"].(bool); vo {
		t.Fatalf("c1 hello viewOnly = true, want false")
	}

	// Second client connects in control mode -> automatically takes over; c1 demoted to view_only.
	c2, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial c2: %v", err)
	}
	defer c2.CloseNow()
	hello2 := readJSONType(c2, "hello")
	if role, _ := hello2["role"].(string); role != string(desktop.ControlRoleController) {
		t.Fatalf("c2 hello role = %q, want controller", role)
	}
	demote1 := readJSONType(c1, "control_role")
	if role, _ := demote1["role"].(string); role != string(desktop.ControlRoleViewOnly) {
		t.Fatalf("c1 demote role = %q, want view_only", role)
	}
	if reason, _ := demote1["reason"].(string); reason != desktop.ControlReasonTakenOver {
		t.Fatalf("c1 demote reason = %q, want taken_over", reason)
	}

	// Demoted c1 HID is ignored; active c2 HID is delivered.
	if err := c1.Write(ctx, websocket.MessageText, []byte(`{"type":"click","x":0.2,"y":0.2}`)); err != nil {
		t.Fatalf("c1 click write: %v", err)
	}
	if err := c2.Write(ctx, websocket.MessageText, []byte(`{"type":"click","x":0.8,"y":0.8}`)); err != nil {
		t.Fatalf("c2 click write: %v", err)
	}
	select {
	case ev := <-inputCh:
		if ev.X == nil || *ev.X < 0.7 {
			t.Fatalf("received HID from demoted c1 (x=%v), want only c2 (x=0.8)", ev.X)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for c2 click")
	}

	// c1 taps Take Over -> regains controller, c2 demoted to view_only.
	if err := c1.Write(ctx, websocket.MessageText, []byte(`{"type":"take_over_control"}`)); err != nil {
		t.Fatalf("c1 take_over_control write: %v", err)
	}
	promo1 := readJSONType(c1, "control_role")
	if role, _ := promo1["role"].(string); role != string(desktop.ControlRoleController) {
		t.Fatalf("c1 promo role = %q, want controller", role)
	}
	demote2 := readJSONType(c2, "control_role")
	if role, _ := demote2["role"].(string); role != string(desktop.ControlRoleViewOnly) {
		t.Fatalf("c2 demote role = %q, want view_only", role)
	}

	// Disconnect active controller c1 -> controller lease released cleanly and viewer count drops to 1.
	_ = c1.Close(websocket.StatusNormalClosure, "bye")
	ticker := time.NewTicker(15 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		activeID, _ := srv.desktopSessionCoord.ActiveController()
		if activeID == "" && srv.desktopSessionCoord.ViewerCount() == 1 {
			break
		}
		<-ticker.C
	}
	if got, _ := srv.desktopSessionCoord.ActiveController(); got != "" {
		t.Fatalf("ActiveController after c1 disconnect = %q, want empty", got)
	}
	if got := srv.desktopSessionCoord.ViewerCount(); got != 1 {
		t.Fatalf("ViewerCount after c1 disconnect = %d, want 1", got)
	}
}

func TestHandleDesktopInputEnforcesSessionControlLease(t *testing.T) {
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "test-host",
		Hostname: "test-host.local",
		DataDir:  t.TempDir(),
	})
	defer srv.Close()
	srv.sendInputFn = func(context.Context, desktop.UnifiedInput) error { return nil }

	sid := "s1"
	_, detach := srv.desktopSessionCoord.AttachSession(sid, "Controller", true, nil)
	defer detach()

	makeReq := func(sessionID string, isHost bool) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/api/desktop/input", strings.NewReader(`{"kind":"move","x":10,"y":10}`))
		if sessionID != "" {
			r.Header.Set("X-Pebble-Session-Id", sessionID)
		}
		return r.WithContext(withAuthPrincipal(r.Context(), authPrincipal{IsHost: isHost}))
	}

	recDenied := httptest.NewRecorder()
	srv.handleDesktopInput(recDenied, makeReq("other-viewer", false))
	if recDenied.Code != http.StatusConflict {
		t.Fatalf("non-controller HTTP input status = %d, want 409 (%s)", recDenied.Code, recDenied.Body.String())
	}

	recNoSID := httptest.NewRecorder()
	srv.handleDesktopInput(recNoSID, makeReq("", false))
	if recNoSID.Code != http.StatusConflict {
		t.Fatalf("peer HTTP input without sessionId status = %d, want 409 (%s)", recNoSID.Code, recNoSID.Body.String())
	}

	recOK := httptest.NewRecorder()
	srv.handleDesktopInput(recOK, makeReq(sid, false))
	if recOK.Code != http.StatusOK {
		t.Fatalf("active controller HTTP input status = %d, want 200 (%s)", recOK.Code, recOK.Body.String())
	}
}

func TestDesktopV2TelemetryDirectVsProxyAndCORS(t *testing.T) {
	t.Run("cors allows trace and transport headers", func(t *testing.T) {
		srv := New(Config{
			Version:  "0.1.0",
			NodeID:   "cors-node",
			Hostname: "cors-host",
			DataDir:  t.TempDir(),
		})
		defer srv.Close()
		req := httptest.NewRequest(http.MethodOptions, "http://127.0.0.1:7890/api/desktop/displays", nil)
		req.Host = "127.0.0.1:7890"
		req.Header.Set("Origin", "http://127.0.0.1:7890")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		allow := rec.Header().Get("Access-Control-Allow-Headers")
		if !strings.Contains(allow, v2.HeaderTraceID) || !strings.Contains(allow, v2.HeaderClientTransportClass) {
			t.Fatalf("Access-Control-Allow-Headers = %q, missing trace or transport header", allow)
		}
	})

	t.Run("direct mode emits side=server route=local traceId", func(t *testing.T) {
		srv := New(Config{
			Version:  "0.1.0",
			NodeID:   "direct-node",
			Hostname: "direct-host",
			DataDir:  t.TempDir(),
		})
		defer srv.Close()
		req := httptest.NewRequest(http.MethodGet, "/ws/desktop/v2?trace_id=eval_dir01", nil)
		req = req.WithContext(withAuthPrincipal(req.Context(), authPrincipal{IsHost: true}))
		rec := httptest.NewRecorder()
		srv.handleDesktopVideoWS(rec, req)

		res := srv.getDiagLogs().Query(diaglog.QueryFilter{Query: "eval_dir01", Limit: 20})
		var sawOpen, sawClose bool
		for _, e := range res.Entries {
			if e.Source == "server" {
				t.Fatalf("unexpected raw source=server entry: %+v", e)
			}
			if strings.Contains(e.Message, "desktop_session_open") {
				sawOpen = true
				if e.Fields["side"] != "server" || e.Fields["route"] != "local" || e.Fields["traceId"] != "eval_dir01" {
					t.Fatalf("unexpected direct open fields: %+v", e.Fields)
				}
			}
			if strings.Contains(e.Message, "desktop_session_close") {
				sawClose = true
				if e.Fields["side"] != "server" || e.Fields["route"] != "local" || e.Fields["traceId"] != "eval_dir01" {
					t.Fatalf("unexpected direct close fields: %+v", e.Fields)
				}
			}
		}
		if !sawOpen || !sawClose {
			t.Fatalf("missing direct open/close events: open=%v close=%v entries=%+v", sawOpen, sawClose, res.Entries)
		}
	})

	t.Run("proxy mode emits side=proxy route=proxy traceId and summary", func(t *testing.T) {
		gotTrace := make(chan string, 1)
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotTrace <- r.Header.Get(v2.HeaderTraceID)
			conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
			if err != nil {
				return
			}
			defer conn.Close(websocket.StatusNormalClosure, "")
			_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"type":"ready"}`))
			<-r.Context().Done()
		}))
		defer upstream.Close()

		srv := New(Config{
			Version:  "0.1.0",
			NodeID:   "proxy-node",
			Hostname: "proxy-host",
			DataDir:  t.TempDir(),
		})
		defer srv.Close()
		srv.pebbleClient = bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
			BaseURL: upstream.URL,
			Token:   "tok-proxy",
		})
		ts := httptest.NewServer(hostTestHandler(srv))
		defer ts.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/desktop/v2?target=remote-mac"
		conn, resp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
			HTTPHeader: http.Header{
				v2.HeaderTraceID: []string{"eval_pxy_api1"},
			},
		})
		if err != nil {
			t.Fatalf("dial proxy ws: %v", err)
		}
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		if _, _, err := conn.Read(ctx); err != nil {
			t.Fatalf("read ready: %v", err)
		}
		_ = conn.Close(websocket.StatusNormalClosure, "done")

		select {
		case tr := <-gotTrace:
			if tr != "eval_pxy_api1" {
				t.Fatalf("upstream traceId = %q, want eval_pxy_api1", tr)
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for upstream traceId")
		}

		deadline := time.Now().Add(3 * time.Second)
		ticker := time.NewTicker(15 * time.Millisecond)
		defer ticker.Stop()
		for time.Now().Before(deadline) {
			res := srv.getDiagLogs().Query(diaglog.QueryFilter{Query: "eval_pxy_api1", Limit: 20})
			var sawOpen, sawClose, sawSummary bool
			for _, e := range res.Entries {
				switch {
				case strings.Contains(e.Message, "desktop_session_open"):
					if e.Fields["side"] == "proxy" && e.Fields["route"] == "proxy" && e.Fields["traceId"] == "eval_pxy_api1" {
						sawOpen = true
					}
				case strings.Contains(e.Message, "desktop_session_close"):
					if e.Fields["side"] == "proxy" && e.Fields["route"] == "proxy" && e.Fields["traceId"] == "eval_pxy_api1" {
						sawClose = true
					}
				case strings.HasPrefix(e.Message, "desktop_session_summary"):
					if e.Category == "perf" && e.Fields["side"] == "proxy" && e.Fields["route"] == "proxy" && e.Fields["traceId"] == "eval_pxy_api1" {
						sawSummary = true
					}
				}
			}
			if sawOpen && sawClose && sawSummary {
				return
			}
			<-ticker.C
		}
		res := srv.getDiagLogs().Query(diaglog.QueryFilter{Query: "eval_pxy_api1", Limit: 20})
		t.Fatalf("missing proxy telemetry events: %+v", res.Entries)
	})
}

func TestHandleDesktopFrameCanceledOnServerClose(t *testing.T) {
	t.Parallel()

	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
	})
	started := make(chan struct{})
	ctxErrCh := make(chan error, 1)
	srv.frameFn = func(ctx context.Context, _ string, _, _ int) (string, error) {
		close(started)
		<-ctx.Done()
		ctxErrCh <- ctx.Err()
		return "", ctx.Err()
	}

	h := hostTestHandler(srv)
	done := make(chan int, 1)
	go func() {
		req := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?maxWidth=640", nil)
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		done <- rec.Code
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for frameFn to start")
	}

	closeStart := time.Now()
	srv.Close()

	select {
	case err := <-ctxErrCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("frameFn context was not canceled promptly on Server.Close() (elapsed %v)", time.Since(closeStart))
	}

	select {
	case code := <-done:
		if code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 after Server.Close() cancellation, got %d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for handleDesktopFrame response after Server.Close()")
	}
}

func TestReadSmallRequestBodyEdgeCases(t *testing.T) {
	var stack [8]byte

	// Empty body returns nil.
	got, err := readSmallRequestBody(io.NopCloser(strings.NewReader("")), 64, stack[:])
	if err != nil || got != nil {
		t.Fatalf("empty body: got=%q err=%v, want nil, nil", got, err)
	}

	// Smaller than stackBuf stays in stackBuf.
	got, err = readSmallRequestBody(io.NopCloser(strings.NewReader("hello")), 64, stack[:])
	if err != nil || string(got) != "hello" {
		t.Fatalf("small body: got=%q err=%v, want hello, nil", got, err)
	}

	// Exact stackBuf length returns full contents without allocating overflow.
	got, err = readSmallRequestBody(io.NopCloser(strings.NewReader("12345678")), 64, stack[:])
	if err != nil || string(got) != "12345678" {
		t.Fatalf("exact stackBuf body: got=%q err=%v, want 12345678, nil", got, err)
	}

	// Larger than stackBuf concatenates cleanly up to maxBytes.
	got, err = readSmallRequestBody(io.NopCloser(strings.NewReader("1234567890abcdef")), 64, stack[:])
	if err != nil || string(got) != "1234567890abcdef" {
		t.Fatalf("overflow body: got=%q err=%v, want 1234567890abcdef, nil", got, err)
	}

	// Enforces maxBytes cap.
	got, err = readSmallRequestBody(io.NopCloser(strings.NewReader("1234567890abcdef")), 10, stack[:])
	if err != nil || string(got) != "1234567890" {
		t.Fatalf("capped body: got=%q err=%v, want 1234567890, nil", got, err)
	}

	// maxBytes smaller than stackBuf caps at maxBytes.
	got, err = readSmallRequestBody(io.NopCloser(strings.NewReader("12345678")), 4, stack[:])
	if err != nil || string(got) != "1234" {
		t.Fatalf("small cap body: got=%q err=%v, want 1234, nil", got, err)
	}
}

func TestHandleDesktopFrameDisplayAsleepAndScreenLockedNoStaleFallback(t *testing.T) {
	liveJPEG := []byte{0xff, 0xd8, 0xff, 0xe0, 'L', 'I', 'V', 'E', 0xff, 0xd9}
	liveB64 := base64.StdEncoding.EncodeToString(liveJPEG)

	// 1. Local capture: once cached, screen_locked and display_asleep must bypass
	// frameErrorFallbackMaxAge and return structured 503 JSON instead of stale JPEG.
	var mode atomic.Value
	mode.Store("live")

	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
	})
	srv.frameFn = func(_ context.Context, _ string, _, _ int) (string, error) {
		switch mode.Load().(string) {
		case "locked":
			return "", desktop.ErrScreenLocked
		case "asleep":
			return "", desktop.ErrDisplayAsleep
		default:
			return liveB64, nil
		}
	}
	h := hostTestHandler(srv)

	// Prime cache with a valid frame.
	recPrime := httptest.NewRecorder()
	reqPrime := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?quality=75", nil)
	reqPrime.RemoteAddr = "127.0.0.1:12345"
	h.ServeHTTP(recPrime, reqPrime)
	if recPrime.Code != http.StatusOK || !bytes.Equal(recPrime.Body.Bytes(), liveJPEG) {
		t.Fatalf("prime frame status=%d body=%x", recPrime.Code, recPrime.Body.Bytes())
	}

	expireFrameCacheEntries := func(s *Server) {
		past := time.Now().Add(-2 * time.Second).UnixNano()
		s.frameCacheMu.Lock()
		for _, v := range s.frameCache {
			v.freshUntil = past
			v.staleUntil = past
		}
		s.frameCacheMu.Unlock()
		if last := s.lastFrame.Load(); last != nil {
			last.freshUntil = past
			last.staleUntil = past
		}
	}

	for _, tc := range []struct {
		mode     string
		wantCode string
	}{
		{mode: "locked", wantCode: "screen_locked"},
		{mode: "asleep", wantCode: "display_asleep"},
	} {
		// Re-prime cache before each unavailability transition so storedAt is well inside frameErrorFallbackMaxAge.
		mode.Store("live")
		recLive := httptest.NewRecorder()
		reqLive := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?quality=75", nil)
		reqLive.RemoteAddr = "127.0.0.1:12345"
		h.ServeHTTP(recLive, reqLive)
		if recLive.Code != http.StatusOK {
			t.Fatalf("re-prime (%s) status=%d", tc.mode, recLive.Code)
		}

		expireFrameCacheEntries(srv)
		mode.Store(tc.mode)

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?quality=75", nil)
		req.RemoteAddr = "127.0.0.1:12345"
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s status = %d, want 503; body=%s", tc.mode, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("X-Pebble-Frame-Stale") != "" {
			t.Fatalf("%s must not serve stale cached frame header", tc.mode)
		}
		if strings.Contains(rec.Header().Get("Content-Type"), "image/jpeg") {
			t.Fatalf("%s must not serve JPEG Content-Type, got %q", tc.mode, rec.Header().Get("Content-Type"))
		}
		var payload struct {
			Error              string `json:"error"`
			Code               string `json:"code"`
			PermissionRequired bool   `json:"permissionRequired"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("%s unmarshal JSON: %v (body=%s)", tc.mode, err, rec.Body.String())
		}
		if payload.Code != tc.wantCode {
			t.Fatalf("%s code = %q, want %q", tc.mode, payload.Code, tc.wantCode)
		}
		if payload.PermissionRequired {
			t.Fatalf("%s permissionRequired = true, want false", tc.mode)
		}
	}

	// 2. Proxied remote target via PebbleDaemonClient: upstream screen_locked / display_asleep
	// must propagate structured code without falling back to cached daemon or server JPEG.
	var remoteMode atomic.Value
	remoteMode.Store("live")
	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch remoteMode.Load().(string) {
		case "locked":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "host screen is locked",
				"code":  "screen_locked",
			})
		case "asleep":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "host display is asleep",
				"code":  "display_asleep",
			})
		default:
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(liveJPEG)
		}
	}))
	defer mockDaemon.Close()

	pebbleClient := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL:    mockDaemon.URL,
		Token:      "test-token",
		HTTPClient: mockDaemon.Client(),
	})
	proxiedSrv := New(Config{
		Version:      "0.1.0",
		NodeID:       "mac-mini",
		Hostname:     "mac-mini.local",
		PebbleClient: pebbleClient,
	})
	ph := hostTestHandler(proxiedSrv)

	recRemotePrime := httptest.NewRecorder()
	reqRemotePrime := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?target=host:peer-1&quality=70", nil)
	reqRemotePrime.RemoteAddr = "127.0.0.1:12345"
	ph.ServeHTTP(recRemotePrime, reqRemotePrime)
	if recRemotePrime.Code != http.StatusOK || !bytes.Equal(recRemotePrime.Body.Bytes(), liveJPEG) {
		t.Fatalf("remote prime status=%d", recRemotePrime.Code)
	}

	expireFrameCacheEntries(proxiedSrv)
	remoteMode.Store("asleep")

	// Request a fresh quality so daemon cache also misses fresh TTL and hits upstream asleep response.
	recRemoteAsleep := httptest.NewRecorder()
	reqRemoteAsleep := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?target=host:peer-1&quality=71", nil)
	reqRemoteAsleep.RemoteAddr = "127.0.0.1:12345"
	ph.ServeHTTP(recRemoteAsleep, reqRemoteAsleep)
	if recRemoteAsleep.Code != http.StatusServiceUnavailable {
		t.Fatalf("remote asleep status=%d, want 503; body=%s", recRemoteAsleep.Code, recRemoteAsleep.Body.String())
	}
	var remotePayload struct {
		Code               string `json:"code"`
		PermissionRequired bool   `json:"permissionRequired"`
	}
	if err := json.Unmarshal(recRemoteAsleep.Body.Bytes(), &remotePayload); err != nil {
		t.Fatalf("remote asleep unmarshal: %v", err)
	}
	if remotePayload.Code != "display_asleep" || remotePayload.PermissionRequired {
		t.Fatalf("remote asleep payload = %+v, want code=display_asleep permissionRequired=false", remotePayload)
	}
}

func TestDesktopPreciseScrollAndRemoteSystemActionsPassthrough(t *testing.T) {
	t.Parallel()

	// 1. Fast HTTP parser preserves fractional scroll deltas, lifecycle phases, directionInverted, and system actions.
	var scrollOut desktop.UnifiedInput
	var target string
	var coords [4]float64
	scrollBody := []byte(`{"kind":"scroll","nx":0.42,"ny":0.63,"dx":-0.35,"dy":0.25,"scrollUnit":"pixel","phase":"changed","momentumPhase":"none","directionInverted":true,"meta":true}`)
	if !parseDesktopInputRequestFast(scrollBody, &scrollOut, &target, &coords) {
		t.Fatalf("parseDesktopInputRequestFast returned false for precise scroll payload")
	}
	if scrollOut.Kind != "scroll" || scrollOut.ScrollUnit != "pixel" || scrollOut.Phase != "changed" || scrollOut.MomentumPhase != "none" {
		t.Fatalf("unexpected scroll metadata: %+v", scrollOut)
	}
	if scrollOut.DX != -0.35 || scrollOut.DY != 0.25 {
		t.Fatalf("fractional scroll deltas lost: dx=%v dy=%v", scrollOut.DX, scrollOut.DY)
	}
	if scrollOut.DirectionInverted == nil || !*scrollOut.DirectionInverted {
		t.Fatalf("directionInverted lost: %v", scrollOut.DirectionInverted)
	}
	if !scrollOut.Meta {
		t.Fatalf("meta modifier lost")
	}

	for _, gesture := range []string{"space_left", "space_right", "mission_control", "app_expose"} {
		var sysOut desktop.UnifiedInput
		var sysTarget string
		var sysCoords [4]float64
		body := []byte(`{"kind":"gesture","gesture":"` + gesture + `"}`)
		if !parseDesktopInputRequestFast(body, &sysOut, &sysTarget, &sysCoords) {
			t.Fatalf("parseDesktopInputRequestFast returned false for gesture=%s", gesture)
		}
		if sysOut.Kind != "gesture" || sysOut.Gesture != gesture {
			t.Fatalf("unexpected system action parsed: %+v (want gesture=%s)", sysOut, gesture)
		}
	}

	// 2. End-to-end V2 Control WebSocket delivers fractional trackpad scroll + directionInverted + Space/Mission Control actions.
	inputCh := make(chan desktop.UnifiedInput, 16)
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "test-mac-host",
		Hostname: "mac-host.local",
		DataDir:  t.TempDir(),
	})
	defer srv.Close()
	srv.sendInputFn = func(_ context.Context, ev desktop.UnifiedInput) error {
		inputCh <- ev
		return nil
	}
	srv.desktopV2 = v2.NewHandler(v2.Options{
		Target:          "test-mac-host",
		CanonicalTarget: "test-mac-host",
		SendInput: func(ctx context.Context, ev desktop.UnifiedInput) error {
			return srv.dispatchInput(ctx, ev)
		},
		Permissions: func(_ context.Context) v2.PermissionsState {
			return v2.PermissionsState{ScreenRecording: "granted", Accessibility: "granted"}
		},
		DisplayMetrics: func(_ context.Context) desktop.DisplayMetrics {
			return desktop.DisplayMetrics{
				LogicalWidth:  1920,
				LogicalHeight: 1080,
				PixelWidth:    1920,
				PixelHeight:   1080,
			}
		},
	})
	srv.mux = http.NewServeMux()
	srv.registerRoutes()

	ts := httptest.NewServer(hostTestHandler(srv))
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/desktop/v2/control"
	conn, resp, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial control ws: %v", err)
	}
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	defer conn.Close(websocket.StatusNormalClosure, "done")

	wireMsgs := []string{
		`{"type":"scroll","nx":0.5,"ny":0.5,"dx":-0.25,"dy":0.75,"scrollUnit":"pixel","phase":"may_begin","directionInverted":true,"seq":1}`,
		`{"type":"scroll","nx":0.5,"ny":0.5,"dx":0,"dy":0.15,"scrollUnit":"pixel","momentumPhase":"changed","directionInverted":false,"seq":2}`,
		`{"type":"gesture","gesture":"space_left","seq":3}`,
		`{"type":"gesture","gesture":"space_right","seq":4}`,
		`{"type":"gesture","gesture":"mission_control","seq":5}`,
	}
	for _, msg := range wireMsgs {
		if err := conn.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
			t.Fatalf("write control msg %s: %v", msg, err)
		}
	}

	got := make([]desktop.UnifiedInput, 0, len(wireMsgs))
	for len(got) < len(wireMsgs) {
		select {
		case ev := <-inputCh:
			got = append(got, ev)
		case <-ctx.Done():
			t.Fatalf("timed out waiting for control inputs: got %d/%d (%+v)", len(got), len(wireMsgs), got)
		}
	}

	if got[0].Kind != "scroll" || got[0].DX != -0.25 || got[0].DY != 0.75 || got[0].Phase != "may_begin" || got[0].DirectionInverted == nil || !*got[0].DirectionInverted {
		t.Fatalf("ws precise scroll[0] mismatch: %+v", got[0])
	}
	if got[1].Kind != "scroll" || got[1].DY != 0.15 || got[1].MomentumPhase != "changed" || got[1].DirectionInverted == nil || *got[1].DirectionInverted {
		t.Fatalf("ws momentum scroll[1] mismatch: %+v", got[1])
	}
	if got[2].Kind != "gesture" || got[2].Gesture != "space_left" {
		t.Fatalf("ws space_left[2] mismatch: %+v", got[2])
	}
	if got[3].Kind != "gesture" || got[3].Gesture != "space_right" {
		t.Fatalf("ws space_right[3] mismatch: %+v", got[3])
	}
	if got[4].Kind != "gesture" || got[4].Gesture != "mission_control" {
		t.Fatalf("ws mission_control[4] mismatch: %+v", got[4])
	}
}

func TestParseDesktopInputRequestFastBoundaryAndFallback(t *testing.T) {
	t.Parallel()

	validCases := []string{
		`{}`,
		" \t\r\n{\"kind\":\"gesture\",\"gesture\":\"space_left\"}\n ",
		`{"kind":"gesture","gesture":"space_right"}`,
		`{"kind":"gesture","gesture":"mission_control"}`,
		`{"kind":"gesture","gesture":"app_expose"}`,
		`{"kind":"gesture","gesture":"pinch","nx":0.42,"ny":0.58,"scale":1.25,"rotation":-0.375,"phase":"may_begin","momentumPhase":"none"}`,
		`{"kind":"gesture","gesture":"pinch","scale":0.8,"rotation":1.5e-2,"phase":"changed","momentumPhase":"began"}`,
		`{"kind":"gesture","gesture":"pinch","scale":1.0,"rotation":0,"phase":"cancelled","momentumPhase":"ended"}`,
		`{"kind":"scroll","nx":0.5,"ny":0.5,"dx":-0.35,"dy":0.25,"scrollUnit":"pixel","phase":"ended","momentumPhase":"cancelled","directionInverted":true,"meta":true}`,
		`{"kind":"scroll","dx":0,"dy":-3,"scrollUnit":"line","momentumPhase":"changed","directionInverted":false}`,
		`{"kind":"scroll","dx":1,"dy":2,"scrollUnit":"pixel"}`,
		`{"kind":"click","x":100,"y":200,"button":"right","clickCount":2,"buttons":255,"buttonsSet":true,"relative":false}`,
		`{"kind":"click","x":0,"y":0,"button":"middle","clickCount":1,"buttons":0,"buttonsSet":false}`,
		`{"kind":"key_down","key":"a","code":"KeyA","shift":true,"ctrl":true,"alt":true,"meta":false}`,
		`{"kind":"text","text":"hello world","target":"local","windowId":"w-1","app":"Finder"}`,
	}

	for _, raw := range validCases {
		var want struct {
			desktop.UnifiedInput
			Target string `json:"target"`
		}
		if err := json.Unmarshal([]byte(raw), &want); err != nil {
			t.Fatalf("json.Unmarshal(%s) failed: %v", raw, err)
		}
		var got desktop.UnifiedInput
		var gotTarget string
		var coords [4]float64
		if !parseDesktopInputRequestFast([]byte(raw), &got, &gotTarget, &coords) {
			t.Fatalf("parseDesktopInputRequestFast(%s) returned false, want true", raw)
		}
		if !reflect.DeepEqual(got, want.UnifiedInput) {
			t.Fatalf("UnifiedInput mismatch for %s:\ngot:  %+v\nwant: %+v", raw, got, want.UnifiedInput)
		}
		if gotTarget != want.Target {
			t.Fatalf("Target mismatch for %s: got %q want %q", raw, gotTarget, want.Target)
		}
	}

	fallbackCases := []string{
		``,
		`[]`,
		`123`,
		`null`,
		`"gesture"`,
		`{"kind":"scroll"`,
		`{"kind":`,
		`{"kind":"click",}`,
		`{"kind" "click"}`,
		`{"kind":"click"} trailing`,
		`{"kind":"gesture","gesturePhase":"began"}`,
		`{"kind":"key","modifiers":["meta"]}`,
		`{"kind":"text","text":"line1\nline2"}`,
		`{"kind":"text","text":"quote\"here"}`,
		`{"kind":"click","x":"10"}`,
		`{"kind":"scroll","directionInverted":"true"}`,
		`{"kind":"scroll","directionInverted":null}`,
		`{"kind":"gesture","rotation":true}`,
		`{"kind":123}`,
		`{"kind":"click","clickCount":1.0}`,
		`{"kind":"click","clickCount":1.5}`,
		`{"kind":"click","buttons":-1}`,
		`{"kind":"click","buttons":256}`,
		`{"kind":"click","buttons":1.2}`,
		`{"kind":"scroll","dx":1e309}`,
		`{"kind":"scroll","dy":NaN}`,
		`{"kind":"key_down","meta":true1}`,
		`{"kind":"key_down","shift":falsex}`,
	}

	for _, raw := range fallbackCases {
		var got desktop.UnifiedInput
		var gotTarget string
		var coords [4]float64
		if parseDesktopInputRequestFast([]byte(raw), &got, &gotTarget, &coords) {
			t.Fatalf("parseDesktopInputRequestFast(%q) returned true, want false (fallback)", raw)
		}
	}
}

func TestHandleDesktopInputFastParseTelemetry(t *testing.T) {
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "test-input-telemetry",
		Hostname: "mac-host.local",
		DataDir:  t.TempDir(),
	})
	defer srv.Close()
	srv.sendInputFn = func(_ context.Context, _ desktop.UnifiedInput) error {
		return nil
	}
	h := hostTestHandler(srv)

	hitsBefore := desktopInputFastParseHits.Load()
	fallbacksBefore := desktopInputFastParseFallbacks.Load()

	// 1. Fast-path request (space_left gesture).
	recFast := httptest.NewRecorder()
	reqFast := httptest.NewRequest(http.MethodPost, "/api/desktop/input", strings.NewReader(`{"kind":"gesture","gesture":"space_left"}`))
	reqFast.RemoteAddr = "127.0.0.1:12345"
	reqFast.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(recFast, reqFast)
	if recFast.Code != http.StatusOK {
		t.Fatalf("fast input status=%d want 200; body=%s", recFast.Code, recFast.Body.String())
	}
	if got := desktopInputFastParseHits.Load() - hitsBefore; got != 1 {
		t.Fatalf("fast parse hits delta=%d, want 1", got)
	}
	if got := desktopInputFastParseFallbacks.Load() - fallbacksBefore; got != 0 {
		t.Fatalf("fast parse fallbacks delta=%d, want 0", got)
	}

	// 2. Fallback request (escaped newline forces json.Unmarshal).
	recFallback := httptest.NewRecorder()
	reqFallback := httptest.NewRequest(http.MethodPost, "/api/desktop/input", strings.NewReader(`{"kind":"text","text":"hello\nworld"}`))
	reqFallback.RemoteAddr = "127.0.0.1:12345"
	reqFallback.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(recFallback, reqFallback)
	if recFallback.Code != http.StatusOK {
		t.Fatalf("fallback input status=%d want 200; body=%s", recFallback.Code, recFallback.Body.String())
	}
	if got := desktopInputFastParseHits.Load() - hitsBefore; got != 1 {
		t.Fatalf("fast parse hits delta after fallback=%d, want 1", got)
	}
	if got := desktopInputFastParseFallbacks.Load() - fallbacksBefore; got != 1 {
		t.Fatalf("fast parse fallbacks delta=%d, want 1", got)
	}
}

var (
	benchScrollPayload       = []byte(`{"kind":"scroll","nx":0.42,"ny":0.63,"dx":-0.35,"dy":0.25,"scrollUnit":"pixel","phase":"changed","momentumPhase":"none","directionInverted":true,"meta":true}`)
	benchGestureSpacePayload = []byte(`{"kind":"gesture","gesture":"mission_control"}`)
	benchPinchPayload        = []byte(`{"kind":"gesture","gesture":"pinch","nx":0.5,"ny":0.5,"scale":1.12,"rotation":-0.25,"phase":"changed","momentumPhase":"none"}`)
)

func benchParseFast(b *testing.B, payload []byte) {
	b.ReportAllocs()
	var out desktop.UnifiedInput
	var target string
	var coords [4]float64
	for i := 0; i < b.N; i++ {
		out = desktop.UnifiedInput{}
		target = ""
		if !parseDesktopInputRequestFast(payload, &out, &target, &coords) {
			b.Fatal("expected fast path hit")
		}
	}
}

func benchUnmarshalJSON(b *testing.B, payload []byte) {
	b.ReportAllocs()
	var req struct {
		desktop.UnifiedInput
		Target string `json:"target"`
	}
	for i := 0; i < b.N; i++ {
		req.UnifiedInput = desktop.UnifiedInput{}
		req.Target = ""
		if err := json.Unmarshal(payload, &req); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseDesktopInputFast_Scroll(b *testing.B) {
	benchParseFast(b, benchScrollPayload)
}

func BenchmarkUnmarshalDesktopInput_Scroll(b *testing.B) {
	benchUnmarshalJSON(b, benchScrollPayload)
}

func BenchmarkParseDesktopInputFast_GestureSpace(b *testing.B) {
	benchParseFast(b, benchGestureSpacePayload)
}

func BenchmarkUnmarshalDesktopInput_GestureSpace(b *testing.B) {
	benchUnmarshalJSON(b, benchGestureSpacePayload)
}

func BenchmarkParseDesktopInputFast_PinchRotation(b *testing.B) {
	benchParseFast(b, benchPinchPayload)
}

func BenchmarkUnmarshalDesktopInput_PinchRotation(b *testing.B) {
	benchUnmarshalJSON(b, benchPinchPayload)
}
