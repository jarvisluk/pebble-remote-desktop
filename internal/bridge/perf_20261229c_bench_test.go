package bridge

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func BenchmarkPerf20261229c_ClientIPFromRemoteAddr(b *testing.B) {
	addrs := [3]string{
		"127.0.0.1:54321",
		"192.168.1.42:8443",
		"[::1]:54321",
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if ip := clientIPFromRemoteAddr(addrs[i%len(addrs)]); ip == "" {
			b.Fatal("empty ip")
		}
	}
}

func BenchmarkPerf20261229c_ResolveForwardedForLoopback(b *testing.B) {
	req := httptest.NewRequest(http.MethodGet, "/api/desktop/v2/video", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set(canonicalHeaderForwardedFor, "203.0.113.10")

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if xff := resolveForwardedForHeader(req); xff == "" {
			b.Fatal("empty xff")
		}
	}
}

func BenchmarkPerf20261229c_BuildUpstreamWSURL(b *testing.B) {
	c := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: "http://127.0.0.1:3789",
		Token:   "test-token",
	})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		u, err := c.buildUpstreamWSURL("/api/desktop/v2/video", "target=local")
		if err != nil || u == "" {
			b.Fatalf("unexpected err=%v u=%q", err, u)
		}
	}
}
