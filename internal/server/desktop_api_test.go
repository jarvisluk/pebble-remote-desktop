package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jarvisluk/pebble-kit/desktop"
	v2 "github.com/jarvisluk/pebble-kit/desktop/v2"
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
	ts := httptest.NewServer(srv.Handler())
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

	ts := httptest.NewServer(srv.Handler())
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

			pingRaw, _ := json.Marshal(map[string]any{"type": "ping", "ts": 12345})
			if err := conn.Write(ctx, websocket.MessageText, pingRaw); err != nil {
				t.Fatalf("write ping: %v", err)
			}
			_, rawPong, err := conn.Read(ctx)
			if err != nil {
				t.Fatalf("read pong: %v", err)
			}
			var pong v2.PongMsg
			if err := json.Unmarshal(rawPong, &pong); err != nil || pong.Type != "pong" || pong.TS != 12345 {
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
			pingRaw, _ := json.Marshal(map[string]any{"type": "ping", "ts": 67890})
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
				if json.Unmarshal(data, &pong) == nil && pong.Type == "pong" && pong.TS == 67890 {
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
