package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newR7BenchServer(b *testing.B) *Server {
	b.Helper()
	srv := New(Config{
		Version:     "0.1.0",
		NodeID:      "node_r7_bench",
		Hostname:    "Mac-Mini.local",
		ListenAddr:  "0.0.0.0:7890",
		OwnerAuthFn: allowTestOwnerAuth,
	})
	b.Cleanup(srv.Close)
	return srv
}

func BenchmarkR7AuthenticateLocalSessionCookie(b *testing.B) {
	srv := newR7BenchServer(b)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4193/api/info", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Cookie", "theme=dark; "+localSessionCookieName+"="+srv.localSessionToken+"; lang=en")

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !srv.authenticateLocalSession(req) {
			b.Fatal("expected local session auth to succeed")
		}
	}
}

func BenchmarkR7LANCORSMiddlewareSameOrigin(b *testing.B) {
	noop := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	h := lanCORSMiddleware(noop)

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4193/api/health", nil)
	req.Host = "127.0.0.1:4193"
	req.Header.Set("Origin", "http://127.0.0.1:4193")

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
	}
}

func BenchmarkR7HandleInfoCachedProdNilHooks(b *testing.B) {
	srv := newR7BenchServer(b)
	srv.permissionsFn = nil
	srv.listPermissionsFn = nil
	srv.displaysFn = nil
	raw := []byte(`{"nodeId":"n1","hostname":"mac","os":"darwin","arch":"arm64","version":"dev"}` + "\n")
	srv.infoCache.Store(&cachedInfoPayload{
		jsonBytes: raw,
		expiresAt: 1<<62 - 1,
	})

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4193/api/info", nil)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		srv.handleInfo(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status=%d", rec.Code)
		}
	}
}

func BenchmarkR7HandleSettingsGet(b *testing.B) {
	srv := newR7BenchServer(b)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4193/api/settings", nil)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		srv.handleSettingsGet(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status=%d", rec.Code)
		}
	}
}

func BenchmarkR7HandleSpeedtestPing(b *testing.B) {
	srv := newR7BenchServer(b)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4193/api/speedtest?ping=1", nil)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		srv.handleSpeedtestGet(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status=%d", rec.Code)
		}
	}
}

func BenchmarkR7HandleSpeedtestUploadPost(b *testing.B) {
	srv := newR7BenchServer(b)
	bodyStr := strings.Repeat("x", 1024)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4193/api/speedtest", strings.NewReader(bodyStr))
		req.Header.Set("Content-Type", "application/octet-stream")
		rec := httptest.NewRecorder()
		srv.handleSpeedtestPost(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status=%d", rec.Code)
		}
	}
}

func BenchmarkR7HandleDebugLogsGet(b *testing.B) {
	srv := newR7BenchServer(b)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4193/api/debug/logs?limit=10", nil)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		srv.handleDebugLogsGet(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status=%d", rec.Code)
		}
	}
}

func BenchmarkR7PeerSessionTrackerHostNoop(b *testing.B) {
	tr := newPeerSessionTracker()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		unreg := tr.register("", nil)
		unreg()
	}
}

func TestR7CookieValueFast(t *testing.T) {
	h := http.Header{
		"Cookie": []string{
			`a=1; pebble_local_session="tok_quoted"; b=2`,
			`other=xyz`,
		},
	}
	if v, ok := cookieValueFast(h, "pebble_local_session"); !ok || v != "tok_quoted" {
		t.Fatalf("got (%q, %v), want (%q, true)", v, ok, "tok_quoted")
	}
	if v, ok := cookieValueFast(h, "other"); !ok || v != "xyz" {
		t.Fatalf("got (%q, %v), want (%q, true)", v, ok, "xyz")
	}
	if _, ok := cookieValueFast(h, "missing"); ok {
		t.Fatal("expected missing cookie to return false")
	}
}

func TestR7ParseSpeedtestBytes(t *testing.T) {
	rPing := httptest.NewRequest(http.MethodGet, "/api/speedtest?ping=1&bytes=4096", nil)
	if got := parseSpeedtestBytes(rPing); got != 0 {
		t.Fatalf("ping=1 got %d, want 0", got)
	}
	rBytes := httptest.NewRequest(http.MethodGet, "/api/speedtest?bytes=2048", nil)
	if got := parseSpeedtestBytes(rBytes); got != 2048 {
		t.Fatalf("bytes=2048 got %d, want 2048", got)
	}
	rDefault := httptest.NewRequest(http.MethodGet, "/api/speedtest", nil)
	if got := parseSpeedtestBytes(rDefault); got != defaultSpeedtestBytes {
		t.Fatalf("default got %d, want %d", got, defaultSpeedtestBytes)
	}
}
