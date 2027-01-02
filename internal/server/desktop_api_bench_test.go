package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func BenchmarkHandleInfo(b *testing.B) {
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
		DisplaysFn: func(_ context.Context) []DisplayInfo {
			return []DisplayInfo{{ID: "main", Name: "Primary Display", Width: 2560, Height: 1440, Primary: true}}
		},
	})
	srv.listPermissionsFn = func(_ context.Context) (*desktop.PermissionsResponse, error) {
		return &desktop.PermissionsResponse{
			Platform: "darwin",
			Items: []desktop.PermissionItem{
				{ID: "screen_recording", Name: "Screen Recording", Status: "granted"},
				{ID: "accessibility", Name: "Accessibility", Status: "granted"},
			},
		}, nil
	}
	h := hostTestHandler(srv)
	req := httptest.NewRequest(http.MethodGet, "/api/info", nil)
	req.RemoteAddr = "127.0.0.1:12345"

	// Warm cache.
	warm := httptest.NewRecorder()
	h.ServeHTTP(warm, req)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func BenchmarkHandleDesktopPermissions(b *testing.B) {
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
	})
	srv.listPermissionsFn = func(_ context.Context) (*desktop.PermissionsResponse, error) {
		return &desktop.PermissionsResponse{
			Platform: "darwin",
			Items: []desktop.PermissionItem{
				{ID: "screen_recording", Name: "Screen Recording", Status: "granted"},
				{ID: "accessibility", Name: "Accessibility", Status: "granted"},
			},
		}, nil
	}
	h := hostTestHandler(srv)
	req := httptest.NewRequest(http.MethodGet, "/api/desktop/permissions?target=local", nil)
	req.RemoteAddr = "127.0.0.1:12345"

	warm := httptest.NewRecorder()
	h.ServeHTTP(warm, req)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func BenchmarkShouldProxyDesktopToPebble(b *testing.B) {
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
		Desktop:  &desktop.Engine{},
		PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
			BaseURL: "http://127.0.0.1:1",
			Token:   "bench-tok",
		}),
	})
	srv.listPermissionsFn = func(_ context.Context) (*desktop.PermissionsResponse, error) {
		return &desktop.PermissionsResponse{
			Platform: "darwin",
			Items: []desktop.PermissionItem{
				{ID: "screen_recording", Status: "granted"},
				{ID: "accessibility", Status: "granted"},
			},
		}, nil
	}
	req := httptest.NewRequest(http.MethodGet, "/ws/desktop/v2", nil)
	_ = srv.shouldProxyDesktopToPebble(req, "local", true)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if srv.shouldProxyDesktopToPebble(req, "local", true) {
			b.Fatal("expected false")
		}
	}
}

func BenchmarkHandleDesktopFrameLocal(b *testing.B) {
	fakeJPEG := bytes.Repeat([]byte{0xff, 0xd8, 0xaa, 0x55}, 13*1024) // ~52KB
	fakeB64 := base64.StdEncoding.EncodeToString(fakeJPEG)

	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
	})
	srv.frameFn = func(_ context.Context, _ string, _, _ int) (string, error) {
		return fakeB64, nil
	}
	h := hostTestHandler(srv)
	req := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?maxWidth=640", nil)
	req.RemoteAddr = "127.0.0.1:12345"

	warm := httptest.NewRecorder()
	h.ServeHTTP(warm, req)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func BenchmarkHandleDesktopFrameMeshProxy(b *testing.B) {
	fakeJPEG := bytes.Repeat([]byte{0xff, 0xd8, 0xbb, 0x66}, 4*1024) // ~16KB
	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(fakeJPEG)
	}))
	defer mockDaemon.Close()

	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "mac-mini",
		Hostname: "mac-mini.local",
		PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
			BaseURL: mockDaemon.URL,
			Token:   "bench-tok",
		}),
	})
	h := hostTestHandler(srv)
	req := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?target=host:predator-a0c1&maxWidth=640", nil)
	req.RemoteAddr = "127.0.0.1:12345"

	warm := httptest.NewRecorder()
	h.ServeHTTP(warm, req)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func BenchmarkHandleDesktopInputFallbackProxy(b *testing.B) {
	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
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
			Token:   "bench-tok",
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
	payload := []byte(`{"kind":"mouse_move","x":0.42,"y":0.58}`)

	warmReq := httptest.NewRequest(http.MethodPost, "/api/desktop/input", bytes.NewReader(payload))
	warmReq.RemoteAddr = "127.0.0.1:12345"
	warmReq.Header.Set("Content-Type", "application/json")
	warmRec := httptest.NewRecorder()
	h.ServeHTTP(warmRec, warmReq)
	if warmRec.Code != http.StatusOK {
		b.Fatalf("warm status = %d body=%s", warmRec.Code, warmRec.Body.String())
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/desktop/input", bytes.NewReader(payload))
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func BenchmarkDesktopInputFastScroll(b *testing.B) {
	payload := []byte(`{"kind":"scroll","nx":0.42,"ny":0.63,"dx":-0.35,"dy":0.25,"scrollUnit":"pixel","phase":"changed","momentumPhase":"none","directionInverted":true,"meta":true}`)
	var out desktop.UnifiedInput
	var target string
	var coords [4]float64

	if !parseDesktopInputRequestFast(payload, &out, &target, &coords) {
		b.Fatal("parseDesktopInputRequestFast returned false for fractional scroll payload")
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out = desktop.UnifiedInput{}
		target = ""
		coords = [4]float64{}
		if !parseDesktopInputRequestFast(payload, &out, &target, &coords) {
			b.Fatal("parseDesktopInputRequestFast returned false")
		}
	}
}

func BenchmarkDesktopInputFastSpaceGestures(b *testing.B) {
	gestures := []string{"space_left", "space_right", "mission_control", "app_expose"}
	for _, g := range gestures {
		payload := []byte(`{"kind":"gesture","gesture":"` + g + `"}`)
		b.Run(g, func(b *testing.B) {
			var out desktop.UnifiedInput
			var target string
			var coords [4]float64
			if !parseDesktopInputRequestFast(payload, &out, &target, &coords) {
				b.Fatalf("parseDesktopInputRequestFast returned false for gesture=%s", g)
			}

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				out = desktop.UnifiedInput{}
				target = ""
				coords = [4]float64{}
				if !parseDesktopInputRequestFast(payload, &out, &target, &coords) {
					b.Fatalf("parseDesktopInputRequestFast returned false for gesture=%s", g)
				}
			}
		})
	}
}
