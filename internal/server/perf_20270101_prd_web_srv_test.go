package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestHealthzAndHealthPrecomputedHeaders(t *testing.T) {
	srv := New(Config{Version: "1.2.62", Hostname: "test-host"})
	h := srv.Handler()

	// /healthz
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/healthz status = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != `{"ok":true}` {
		t.Fatalf("/healthz body = %q, want %q", got, `{"ok":true}`)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("/healthz Content-Type = %q", got)
	}
	if got := rec.Header().Get("Content-Length"); got != "11" {
		t.Fatalf("/healthz Content-Length = %q, want 11", got)
	}

	// /api/health
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req2.Header.Set("Authorization", "Bearer "+srv.localSessionToken)
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("/api/health status = %d, want 200", rec2.Code)
	}
	var payload struct {
		OK      bool   `json:"ok"`
		App     string `json:"app"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &payload); err != nil {
		t.Fatalf("/api/health invalid json: %v", err)
	}
	if !payload.OK || payload.Version != "1.2.62" {
		t.Fatalf("/api/health unexpected payload: %+v", payload)
	}
	wantLen := strconv.Itoa(rec2.Body.Len())
	if got := rec2.Header().Get("Content-Length"); got != wantLen {
		t.Fatalf("/api/health Content-Length = %q, want %q", got, wantLen)
	}
}

func TestStoreFrameCachePrecomputesContentLength(t *testing.T) {
	srv := New(Config{Version: "1.2.62", Hostname: "test-host"})
	img := bytes.Repeat([]byte{0xFF, 0xD8, 0x01, 0x02}, 2048) // 8192 bytes (>4096 cache table)
	key := frameCacheKey{target: "local", maxWidth: 1280, quality: 75}
	srv.storeFrameCache(key, img)

	entry := srv.lastFrame.Load()
	if entry == nil {
		t.Fatal("expected cached frame entry")
	}
	wantCL := strconv.Itoa(len(img))
	if len(entry.clHeader) != 1 || entry.clHeader[0] != wantCL {
		t.Fatalf("clHeader = %v, want [%s]", entry.clHeader, wantCL)
	}

	rec := httptest.NewRecorder()
	writeDesktopFrameOutputWithLength(rec, false, entry.jpeg, entry.clHeader)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Fatalf("Content-Type = %q, want image/jpeg", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	if got := rec.Header().Get("Content-Length"); got != wantCL {
		t.Fatalf("Content-Length = %q, want %s", got, wantCL)
	}
	if !bytes.Equal(rec.Body.Bytes(), img) {
		t.Fatal("response body mismatch")
	}
}

type prd2DiscardResponseWriter struct {
	header http.Header
	status int
}

func (d *prd2DiscardResponseWriter) Header() http.Header         { return d.header }
func (d *prd2DiscardResponseWriter) WriteHeader(code int)        { d.status = code }
func (d *prd2DiscardResponseWriter) Write(p []byte) (int, error) { return io.Discard.Write(p) }

func BenchmarkHealthzEndpoint(b *testing.B) {
	srv := New(Config{Version: "1.2.62", Hostname: "bench-host"})
	h := srv.Handler()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := &prd2DiscardResponseWriter{header: make(http.Header, 2)}
		h.ServeHTTP(w, req)
	}
}

func BenchmarkWriteJPEGFrame_DynamicCL(b *testing.B) {
	img := bytes.Repeat([]byte{0xAB}, 65536) // >4096 bytes so dynamic strconv.Itoa runs
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := &prd2DiscardResponseWriter{header: make(http.Header, 4)}
		writeJPEGFrame(w, img)
	}
}

func BenchmarkWriteJPEGFrame_PrecomputedCL(b *testing.B) {
	img := bytes.Repeat([]byte{0xAB}, 65536)
	cl := contentLengthHeader(len(img))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := &prd2DiscardResponseWriter{header: make(http.Header, 4)}
		writeJPEGFrameWithLength(w, img, cl)
	}
}
