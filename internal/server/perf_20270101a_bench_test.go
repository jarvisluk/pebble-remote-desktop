package server

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func BenchmarkPerf20270101aStoreFrameCacheDirect(b *testing.B) {
	srv := New(Config{})
	defer srv.Close()

	key := frameCacheKey{
		target:   "local",
		maxWidth: 1440,
		quality:  75,
	}
	jpeg := make([]byte, 1024)
	srv.storeFrameCache(key, jpeg)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		srv.storeFrameCache(key, jpeg)
	}
}

func BenchmarkPerf20270101aProxyDesktopInputHeaderFastPath(b *testing.B) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true,"echo":"custom"}`))
	}))
	defer upstream.Close()

	srv := New(Config{
		PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
			BaseURL: upstream.URL,
			Token:   "tok",
		}),
		OwnerAuthFn: allowTestOwnerAuth,
	})
	defer srv.Close()

	body := []byte(`{"kind":"mouse_move","x":10,"y":20}`)
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7890/api/desktop/input?target=host:peer-a", nil)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		srv.proxyDesktopInputFast(rec, req, "host:peer-a", body, time.Now())
	}
}

func TestPerf20270101aLastFrameDirectEntry(t *testing.T) {
	srv := New(Config{})
	defer srv.Close()

	_, cancel := context.WithCancel(context.Background())
	id := srv.registerActiveStreamForTarget("local", "video", cancel)
	defer srv.unregisterActiveStream(id)

	key := frameCacheKey{target: "local", maxWidth: 1280, quality: 70}
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x11, 0x22, 0xFF, 0xD9}
	srv.storeFrameCache(key, jpeg)

	last := srv.lastFrame.Load()
	if last == nil {
		t.Fatal("expected lastFrame to be populated")
	}
	if last.key != key {
		t.Fatalf("lastFrame key mismatch: got %+v want %+v", last.key, key)
	}
	if !bytes.Equal(last.jpeg, jpeg) {
		t.Fatalf("lastFrame jpeg mismatch: got %x want %x", last.jpeg, jpeg)
	}

	srv.evictTargetFrameCache("local")
	if srv.lastFrame.Load() != nil {
		t.Fatal("expected lastFrame to be cleared after evictTargetFrameCache")
	}
}

func TestPerf20270101aProxyDesktopInputJSONHeaderReuse(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true,"detail":"ok"}`))
	}))
	defer upstream.Close()

	srv := New(Config{
		PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
			BaseURL: upstream.URL,
			Token:   "tok",
		}),
		OwnerAuthFn: allowTestOwnerAuth,
	})
	defer srv.Close()

	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7890/api/desktop/input?target=host:peer-a", nil)
	rec := httptest.NewRecorder()
	srv.proxyDesktopInputFast(rec, req, "host:peer-a", []byte(`{"kind":"click"}`), time.Now())
	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("unexpected content-type: %q", got)
	}
}
