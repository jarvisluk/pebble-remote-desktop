package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jarvisluk/pebble-kit/desktop"
	v2 "github.com/jarvisluk/pebble-kit/desktop/v2"
)

func floatPtr(v float64) *float64 { return &v }

func TestWSHIDMessageNormalizedCoordinates(t *testing.T) {
	ev, ok := (wsHIDMessage{Type: "mouse_move", X: floatPtr(0.5), Y: floatPtr(0.25)}).toUnifiedInput()
	if !ok {
		t.Fatalf("expected mouse_move to be valid")
	}
	if ev.Kind != "move" || ev.NX == nil || ev.NY == nil || *ev.NX != 0.5 || *ev.NY != 0.25 {
		t.Fatalf("expected move with normalized NX=0.5, NY=0.25, got kind=%q NX=%v NY=%v", ev.Kind, ev.NX, ev.NY)
	}

	raw, ok := (wsHIDMessage{Type: "mouse_down", Button: "left", X: floatPtr(640), Y: floatPtr(360)}).toUnifiedInput()
	if !ok {
		t.Fatalf("expected mouse_down to be valid")
	}
	if raw.NX != nil || raw.NY != nil {
		t.Fatalf("expected raw pixel coordinates to keep NX/NY nil, got NX=%v NY=%v", raw.NX, raw.NY)
	}
}

func TestWSHIDMessageAllMobileAndDesktopEvents(t *testing.T) {
	cases := []struct {
		name     string
		msg      wsHIDMessage
		wantKind string
		wantNX   *float64
		wantNY   *float64
	}{
		{
			name:     "click with nx/ny",
			msg:      wsHIDMessage{Type: "click", NX: floatPtr(0.4), NY: floatPtr(0.6)},
			wantKind: "click",
			wantNX:   floatPtr(0.4),
			wantNY:   floatPtr(0.6),
		},
		{
			name:     "click with normalized x/y",
			msg:      wsHIDMessage{Type: "click", X: floatPtr(0.25), Y: floatPtr(0.75)},
			wantKind: "click",
			wantNX:   floatPtr(0.25),
			wantNY:   floatPtr(0.75),
		},
		{
			name:     "double_click with normalized x/y",
			msg:      wsHIDMessage{Type: "double_click", X: floatPtr(0.5), Y: floatPtr(0.5)},
			wantKind: "double_click",
			wantNX:   floatPtr(0.5),
			wantNY:   floatPtr(0.5),
		},
		{
			name:     "right_click with nx/ny",
			msg:      wsHIDMessage{Type: "right_click", NX: floatPtr(0.8), NY: floatPtr(0.2)},
			wantKind: "right_click",
			wantNX:   floatPtr(0.8),
			wantNY:   floatPtr(0.2),
		},
		{
			name:     "move alias",
			msg:      wsHIDMessage{Type: "move", X: floatPtr(0.1), Y: floatPtr(0.9)},
			wantKind: "move",
			wantNX:   floatPtr(0.1),
			wantNY:   floatPtr(0.9),
		},
		{
			name:     "mouse_up",
			msg:      wsHIDMessage{Type: "mouse_up", Button: "left", NX: floatPtr(0.3), NY: floatPtr(0.3)},
			wantKind: "mouse_up",
			wantNX:   floatPtr(0.3),
			wantNY:   floatPtr(0.3),
		},
		{
			name:     "wheel",
			msg:      wsHIDMessage{Type: "wheel", DX: 0, DY: -120, NX: floatPtr(0.5), NY: floatPtr(0.5)},
			wantKind: "wheel",
			wantNX:   floatPtr(0.5),
			wantNY:   floatPtr(0.5),
		},
		{
			name:     "mouse_wheel alias",
			msg:      wsHIDMessage{Type: "mouse_wheel", DeltaY: 45, X: floatPtr(0.5), Y: floatPtr(0.5)},
			wantKind: "wheel",
			wantNX:   floatPtr(0.5),
			wantNY:   floatPtr(0.5),
		},
		{
			name:     "key",
			msg:      wsHIDMessage{Type: "key", Key: "Enter", Meta: true},
			wantKind: "key",
		},
		{
			name:     "key_down",
			msg:      wsHIDMessage{Type: "key_down", Key: "Shift"},
			wantKind: "key_down",
		},
		{
			name:     "key_up",
			msg:      wsHIDMessage{Type: "key_up", Key: "Shift"},
			wantKind: "key_up",
		},
		{
			name:     "type_text",
			msg:      wsHIDMessage{Type: "type_text", Text: "hello pebble"},
			wantKind: "text",
		},
		{
			name:     "text alias",
			msg:      wsHIDMessage{Type: "text", Text: "world"},
			wantKind: "text",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev, ok := tc.msg.toUnifiedInput()
			if !ok {
				t.Fatalf("expected %s to be valid", tc.name)
			}
			if ev.Kind != tc.wantKind {
				t.Fatalf("kind = %q, want %q", ev.Kind, tc.wantKind)
			}
			if tc.wantNX != nil {
				if ev.NX == nil || *ev.NX != *tc.wantNX {
					t.Fatalf("NX = %v, want %v", ev.NX, *tc.wantNX)
				}
			}
			if tc.wantNY != nil {
				if ev.NY == nil || *ev.NY != *tc.wantNY {
					t.Fatalf("NY = %v, want %v", ev.NY, *tc.wantNY)
				}
			}
		})
	}
}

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

func TestDesktopWSAcceptOriginsQualityAndMobileHID(t *testing.T) {
	fakeJPEG := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F'}
	fakeB64 := base64.StdEncoding.EncodeToString(fakeJPEG)

	var (
		mu          sync.Mutex
		lastQuality int
		inputs      []desktop.UnifiedInput
		inputCh     = make(chan desktop.UnifiedInput, 16)
	)

	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "test-node",
		Hostname: "mac-mini.local",
	})
	srv.frameFn = func(_ context.Context, _ string, _ int, quality int) (string, error) {
		mu.Lock()
		lastQuality = quality
		mu.Unlock()
		return fakeB64, nil
	}
	srv.sendInputFn = func(_ context.Context, ev desktop.UnifiedInput) error {
		mu.Lock()
		inputs = append(inputs, ev)
		mu.Unlock()
		inputCh <- ev
		return nil
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")

	// 1. Native mobile client: empty Origin, explicit quality=55, send mobile HID events.
	t.Run("empty origin and mobile HID events", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		conn, resp, err := websocket.Dial(ctx, wsBase+"/ws/desktop?fps=30&quality=55", nil)
		if err != nil {
			t.Fatalf("websocket.Dial empty origin failed: %v", err)
		}
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		defer conn.Close(websocket.StatusNormalClosure, "done")

		// Verify a binary frame is streamed and quality=55 was passed.
		msgType, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("conn.Read frame failed: %v", err)
		}
		if msgType != websocket.MessageBinary || len(data) != len(fakeJPEG) {
			t.Fatalf("unexpected frame: type=%v len=%d", msgType, len(data))
		}
		mu.Lock()
		gotQ := lastQuality
		mu.Unlock()
		if gotQ != 55 {
			t.Fatalf("frame quality = %d, want 55", gotQ)
		}

		// Send mobile HID events: click, right_click, type_text, key.
		outgoing := []wsHIDMessage{
			{Type: "click", NX: floatPtr(0.5), NY: floatPtr(0.5)},
			{Type: "right_click", X: floatPtr(0.25), Y: floatPtr(0.75)},
			{Type: "type_text", Text: "hello from ios"},
			{Type: "key", Key: "Enter", Meta: true},
		}
		for _, m := range outgoing {
			raw, _ := json.Marshal(m)
			if err := conn.Write(ctx, websocket.MessageText, raw); err != nil {
				t.Fatalf("conn.Write(%s) failed: %v", m.Type, err)
			}
		}

		got := make([]desktop.UnifiedInput, 0, len(outgoing))
		for i := 0; i < len(outgoing); i++ {
			select {
			case ev := <-inputCh:
				got = append(got, ev)
			case <-ctx.Done():
				t.Fatalf("timed out waiting for HID event %d", i)
			}
		}

		if got[0].Kind != "click" || got[0].NX == nil || *got[0].NX != 0.5 || got[0].NY == nil || *got[0].NY != 0.5 {
			t.Fatalf("unexpected click event: %+v", got[0])
		}
		if got[1].Kind != "right_click" || got[1].NX == nil || *got[1].NX != 0.25 || got[1].NY == nil || *got[1].NY != 0.75 {
			t.Fatalf("unexpected right_click event: %+v", got[1])
		}
		if got[2].Kind != "text" || got[2].Text != "hello from ios" {
			t.Fatalf("unexpected type_text event: %+v", got[2])
		}
		if got[3].Kind != "key" || got[3].Key != "Enter" || !got[3].Meta {
			t.Fatalf("unexpected key event: %+v", got[3])
		}
	})

	// 2. LAN IP Origin and quality clamping (low bound -> 30).
	t.Run("LAN IP origin and low quality clamp", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		hdr := http.Header{}
		hdr.Set("Origin", "http://192.168.1.42:7890")
		conn, resp, err := websocket.Dial(ctx, wsBase+"/ws/desktop?fps=30&quality=15", &websocket.DialOptions{
			HTTPHeader: hdr,
		})
		if err != nil {
			t.Fatalf("websocket.Dial LAN origin failed: %v", err)
		}
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		defer conn.Close(websocket.StatusNormalClosure, "done")

		if _, _, err := conn.Read(ctx); err != nil {
			t.Fatalf("conn.Read failed: %v", err)
		}
		mu.Lock()
		gotQ := lastQuality
		mu.Unlock()
		if gotQ != 30 {
			t.Fatalf("clamped quality = %d, want 30", gotQ)
		}
	})

	// 3. .local mDNS Origin and quality clamping (high bound -> 95).
	t.Run("mDNS local origin and high quality clamp", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		hdr := http.Header{}
		hdr.Set("Origin", "http://mac-mini.local:7890")
		conn, resp, err := websocket.Dial(ctx, wsBase+"/ws/desktop?fps=30&quality=120", &websocket.DialOptions{
			HTTPHeader: hdr,
		})
		if err != nil {
			t.Fatalf("websocket.Dial .local origin failed: %v", err)
		}
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		defer conn.Close(websocket.StatusNormalClosure, "done")

		if _, _, err := conn.Read(ctx); err != nil {
			t.Fatalf("conn.Read failed: %v", err)
		}
		mu.Lock()
		gotQ := lastQuality
		mu.Unlock()
		if gotQ != 95 {
			t.Fatalf("clamped quality = %d, want 95", gotQ)
		}
	})
}

func TestDesktopV2RoutesControlAndVideo(t *testing.T) {
	inputCh := make(chan desktop.UnifiedInput, 8)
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

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")

	// Control WS on both mounted routes.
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

			// First message should be control hello.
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

			// Send ping -> expect pong.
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

			// Send click -> expect dispatched UnifiedInput and input_ack.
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

	// Video WS on both mounted routes with deterministic StillJPEG frame.
	fakeJPEG := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0xff, 0xd9}
	srv2 := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini-v2",
		Hostname: "mac-mini.local",
	})
	srv2.desktopV2 = v2.NewHandler(v2.Options{
		Target:          "mac-mini-v2",
		CanonicalTarget: "mac-mini-v2",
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
	// Re-mount routes against updated desktopV2 handler.
	srv2.mux = http.NewServeMux()
	srv2.registerRoutes()
	ts2 := httptest.NewServer(srv2.Handler())
	defer ts2.Close()
	wsBase2 := "ws" + strings.TrimPrefix(ts2.URL, "http")

	for _, route := range []string{"/ws/desktop/v2?codec=jpeg", "/api/desktop/v2/video?codec=jpeg"} {
		t.Run("video "+route, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			conn, resp, err := websocket.Dial(ctx, wsBase2+route, nil)
			if err != nil {
				t.Fatalf("dial %s failed: %v", route, err)
			}
			if resp != nil && resp.Body != nil {
				resp.Body.Close()
			}
			defer conn.Close(websocket.StatusNormalClosure, "done")

			// Read until we get a binary MsgStillJPEG V2 frame (skipping JSON video_ready/status).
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
}
