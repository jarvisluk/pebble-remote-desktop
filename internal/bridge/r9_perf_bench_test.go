package bridge

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestR9WSProxyQueueFramesForwardedCount(t *testing.T) {
	q := newWSProxyQueue(wsProxyKindControl)
	for i := 0; i < 10; i++ {
		buf := acquireWSFrameBuf()
		buf.WriteString("hello")
		q.Enqueue(websocket.MessageText, buf)
	}
	var batch [16]wsQueuedFrame
	n, eof := q.PopBatch(batch[:])
	if n != 10 || eof {
		t.Fatalf("PopBatch n=%d eof=%v, want 10 false", n, eof)
	}
	for i := 0; i < n; i++ {
		releaseWSFrameBuf(batch[i].buf)
	}
	if got := q.framesForwarded.Load(); got != 10 {
		t.Fatalf("framesForwarded=%d, want 10", got)
	}
}

func TestR9CachedVaultResponseHeaders(t *testing.T) {
	body := []byte(`{"items":[]}`)
	entry := cachedVaultResponse{
		statusCode:         http.StatusOK,
		contentType:        "application/json; charset=utf-8",
		cacheControl:       "no-store",
		contentTypeSlice:   []string{"application/json; charset=utf-8"},
		cacheControlSlice:  []string{"no-store"},
		contentLengthSlice: []string{strconv.Itoa(len(body))},
		body:               body,
	}
	rec := httptest.NewRecorder()
	writeCachedVaultResponse(rec, entry)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type=%q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control=%q", got)
	}
	if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(len(body)) {
		t.Fatalf("Content-Length=%q", got)
	}
}

func BenchmarkR9WriteCachedVaultResponse_LegacySetHeaders(b *testing.B) {
	body := bytes.Repeat([]byte(`{"id":"1","title":"GitHub"}`), 16)
	entry := cachedVaultResponse{
		statusCode:   http.StatusOK,
		contentType:  "application/json; charset=utf-8",
		cacheControl: "no-store",
		body:         body,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", entry.contentType)
		rec.Header().Set("Cache-Control", entry.cacheControl)
		rec.Header().Set("Content-Length", strconv.Itoa(len(entry.body)))
		rec.WriteHeader(entry.statusCode)
		_, _ = rec.Write(entry.body)
	}
}

func BenchmarkR9WriteCachedVaultResponse_PrecomputedHeaders(b *testing.B) {
	body := bytes.Repeat([]byte(`{"id":"1","title":"GitHub"}`), 16)
	entry := cachedVaultResponse{
		statusCode:         http.StatusOK,
		contentType:        "application/json; charset=utf-8",
		cacheControl:       "no-store",
		contentTypeSlice:   []string{"application/json; charset=utf-8"},
		cacheControlSlice:  []string{"no-store"},
		contentLengthSlice: []string{strconv.Itoa(len(body))},
		body:               body,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		writeCachedVaultResponse(rec, entry)
	}
}

func BenchmarkR9FetchDesktopFrameJPEG_LegacyRWMutexParallel(b *testing.B) {
	rawJPEG := bytes.Repeat([]byte{0xFF, 0xD8, 0xFF, 0xE0}, 1024)
	client := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: "http://127.0.0.1:3789", Token: "tok"})
	key := daemonFrameKey{target: "local", maxWidth: 1440, quality: 75}
	entry := cachedDaemonFrame{
		jpeg:      rawJPEG,
		expiresAt: time.Now().Add(time.Hour).UnixNano(),
	}
	client.frameCache = map[daemonFrameKey]cachedDaemonFrame{key: entry}
	// Do NOT populate lastFrame so FetchDesktopFrameJPEG falls through to RWMutex + map lookup.

	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			out, err := client.FetchDesktopFrameJPEG(ctx, "local", 1440, 75)
			if err != nil || len(out) != len(rawJPEG) {
				b.Fatalf("len=%d err=%v", len(out), err)
			}
		}
	})
}

func BenchmarkR9FetchDesktopFrameJPEG_CachedHitParallel(b *testing.B) {
	rawJPEG := bytes.Repeat([]byte{0xFF, 0xD8, 0xFF, 0xE0}, 1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(rawJPEG)
	}))
	defer srv.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: srv.URL, Token: "tok"})
	// Seed cache with long TTL for deterministic hit benchmarking.
	key := daemonFrameKey{target: "local", maxWidth: 1440, quality: 75}
	entry := cachedDaemonFrame{
		jpeg:      rawJPEG,
		expiresAt: time.Now().Add(time.Hour).UnixNano(),
	}
	client.frameCache = map[daemonFrameKey]cachedDaemonFrame{key: entry}
	client.lastFrame.Store(&lastDaemonFrameEntry{key: key, entry: entry})

	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			out, err := client.FetchDesktopFrameJPEG(ctx, "local", 1440, 75)
			if err != nil || len(out) != len(rawJPEG) {
				b.Fatalf("len=%d err=%v", len(out), err)
			}
		}
	})
}

func BenchmarkR9WSProxyQueue_PopBatch16(b *testing.B) {
	q := newWSProxyQueue(wsProxyKindControl)
	payload := []byte(`{"id":99,"type":"mouse_move","nx":0.42,"ny":0.73}`)
	var batch [16]wsQueuedFrame

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for j := 0; j < 16; j++ {
			buf := acquireWSFrameBuf()
			buf.Write(payload)
			q.Enqueue(websocket.MessageText, buf)
		}
		n, _ := q.PopBatch(batch[:])
		if n != 16 {
			b.Fatalf("n=%d", n)
		}
		for j := 0; j < n; j++ {
			releaseWSFrameBuf(batch[j].buf)
			batch[j] = wsQueuedFrame{}
		}
	}
}
