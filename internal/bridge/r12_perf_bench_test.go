package bridge

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestR12SameOriginWSRequestParity(t *testing.T) {
	tests := []struct {
		name   string
		origin string
		host   string
		useTLS bool
		want   bool
	}{
		{"empty origin allowed", "", "127.0.0.1:19816", false, true},
		{"exact match with port", "http://127.0.0.1:19816", "127.0.0.1:19816", false, true},
		{"default http port match", "http://example.com:80", "example.com", false, true},
		{"default https port match", "https://Example.COM:443", "example.com", true, true},
		{"https origin on http rejected", "https://example.com:443", "example.com", false, false},
		{"ipv6 loopback match", "http://[::1]:19816", "[::1]:19816", false, true},
		{"different port rejected", "http://127.0.0.1:19817", "127.0.0.1:19816", false, false},
		{"different host rejected", "http://evil.example:19816", "127.0.0.1:19816", false, false},
		{"missing scheme rejected", "127.0.0.1:19816", "127.0.0.1:19816", false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://"+tc.host+"/ws/desktop/v2", nil)
			req.Host = tc.host
			if tc.useTLS {
				req.TLS = &tls.ConnectionState{}
			}
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if got := isSameOriginWSRequest(req); got != tc.want {
				t.Fatalf("isSameOriginWSRequest(%q, %q, tls=%v) = %v, want %v", tc.origin, tc.host, tc.useTLS, got, tc.want)
			}
		})
	}
}

func TestR12BuildProxyWSHeadersAndSubprotocolsParity(t *testing.T) {
	c := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: "http://127.0.0.1:19815", Token: "secret-token"})
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:19816/ws/desktop/v2", nil)
	req.Header.Set("User-Agent", "PebbleWeb/2.0")
	req.Header.Set("X-Pebble-Client", " web-v2 ")
	req.Header.Set("X-Pebble-Protocol", "2")
	req.Header.Set("Sec-WebSocket-Protocol", "pebble.v2, binary.frame , ")

	hdr := c.buildProxyWSHeaders(req)
	if hdr.Get("Authorization") != "Bearer secret-token" {
		t.Fatalf("unexpected auth header: %q", hdr.Get("Authorization"))
	}
	if hdr.Get(DesktopProxyHopHeader) != "1" {
		t.Fatalf("unexpected hop header: %q", hdr.Get(DesktopProxyHopHeader))
	}
	if hdr.Get("User-Agent") != "PebbleWeb/2.0" {
		t.Fatalf("unexpected user-agent: %q", hdr.Get("User-Agent"))
	}
	if hdr.Get("X-Pebble-Client") != "web-v2" {
		t.Fatalf("unexpected x-pebble-client: %q", hdr.Get("X-Pebble-Client"))
	}
	if hdr.Get("X-Pebble-Protocol") != "2" {
		t.Fatalf("unexpected x-pebble-protocol: %q", hdr.Get("X-Pebble-Protocol"))
	}

	protos := parseWSSubprotocolsFast(req.Header)
	if len(protos) != 2 || protos[0] != "pebble.v2" || protos[1] != "binary.frame" {
		t.Fatalf("unexpected subprotocols: %#v", protos)
	}
}

func TestR12IsJPEGContentTypeHeader(t *testing.T) {
	cases := []struct {
		ct   string
		want bool
	}{
		{"image/jpeg", true},
		{"IMAGE/JPEG; charset=binary", true},
		{" image/jpg ; quality=80 ", true},
		{"application/json", false},
		{"", false},
	}
	for _, tc := range cases {
		h := http.Header{}
		if tc.ct != "" {
			h.Set("Content-Type", tc.ct)
		}
		if got := isJPEGContentTypeHeader(h); got != tc.want {
			t.Fatalf("isJPEGContentTypeHeader(%q) = %v, want %v", tc.ct, got, tc.want)
		}
	}
}

func r12LegacyIsSameOriginWSRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	rawOrigin := strings.TrimSpace(r.Header.Get("Origin"))
	if rawOrigin == "" {
		return true
	}
	originURL, err := url.Parse(rawOrigin)
	if err != nil || originURL.Host == "" {
		return false
	}
	reqHost := strings.TrimSpace(r.Host)
	if reqHost == "" {
		return false
	}
	return strings.EqualFold(
		normalizeOriginHostPort(originURL.Host, originURL.Scheme),
		normalizeOriginHostPort(reqHost, originURL.Scheme),
	)
}

func BenchmarkR12_IsSameOriginWSRequest_Before(b *testing.B) {
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:19816/ws/desktop/v2", nil)
	req.Host = "127.0.0.1:19816"
	req.Header.Set("Origin", "http://127.0.0.1:19816")
	var sink bool
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sink = r12LegacyIsSameOriginWSRequest(req)
	}
	_ = sink
}

func BenchmarkR12_IsSameOriginWSRequest_After(b *testing.B) {
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:19816/ws/desktop/v2", nil)
	req.Host = "127.0.0.1:19816"
	req.Header.Set("Origin", "http://127.0.0.1:19816")
	var sink bool
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sink = isSameOriginWSRequest(req)
	}
	_ = sink
}

func BenchmarkR12_BuildProxyWSHeaders_Before(b *testing.B) {
	c := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: "http://127.0.0.1:19815", Token: "secret-token"})
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:19816/ws/desktop/v2", nil)
	req.Header.Set("User-Agent", "PebbleWeb/2.0")
	req.Header.Set("X-Pebble-Client", "web-v2")
	req.Header.Set("X-Pebble-Protocol", "2")
	var sink http.Header
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		upHeaders := http.Header{}
		if tok := c.currentToken(); tok != "" {
			upHeaders.Set("Authorization", "Bearer "+tok)
		}
		upHeaders.Set(DesktopProxyHopHeader, "1")
		upHeaders.Set("Origin", c.baseURL)
		for _, hdr := range []string{"X-Pebble-Client", "X-Pebble-Client-Id", "X-Pebble-Protocol", "User-Agent"} {
			if val := strings.TrimSpace(req.Header.Get(hdr)); val != "" {
				upHeaders.Set(hdr, val)
			}
		}
		sink = upHeaders
	}
	_ = sink
}

func BenchmarkR12_BuildProxyWSHeaders_After(b *testing.B) {
	c := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: "http://127.0.0.1:19815", Token: "secret-token"})
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:19816/ws/desktop/v2", nil)
	req.Header.Set("User-Agent", "PebbleWeb/2.0")
	req.Header.Set("X-Pebble-Client", "web-v2")
	req.Header.Set("X-Pebble-Protocol", "2")
	var sink http.Header
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sink = c.buildProxyWSHeaders(req)
	}
	_ = sink
}

func BenchmarkR12_ParseWSSubprotocols_Before(b *testing.B) {
	h := http.Header{}
	h.Set("Sec-WebSocket-Protocol", "pebble.v2, binary.frame")
	var sink []string
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var subprotocols []string
		for _, raw := range h.Values("Sec-WebSocket-Protocol") {
			for _, part := range strings.Split(raw, ",") {
				if p := strings.TrimSpace(part); p != "" {
					subprotocols = append(subprotocols, p)
				}
			}
		}
		sink = subprotocols
	}
	_ = sink
}

func BenchmarkR12_ParseWSSubprotocols_After(b *testing.B) {
	h := http.Header{}
	h.Set("Sec-WebSocket-Protocol", "pebble.v2, binary.frame")
	var sink []string
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sink = parseWSSubprotocolsFast(h)
	}
	_ = sink
}

func BenchmarkR12_IsJPEGContentTypeHeader_Before(b *testing.B) {
	h := http.Header{}
	h.Set("Content-Type", "image/jpeg; charset=binary")
	var sink bool
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ct := strings.ToLower(strings.TrimSpace(h.Get("Content-Type")))
		sink = strings.HasPrefix(ct, "image/jpeg") || strings.HasPrefix(ct, "image/jpg")
	}
	_ = sink
}

func BenchmarkR12_IsJPEGContentTypeHeader_After(b *testing.B) {
	h := http.Header{}
	h.Set("Content-Type", "image/jpeg; charset=binary")
	var sink bool
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sink = isJPEGContentTypeHeader(h)
	}
	_ = sink
}

func TestR12RealClientTransportClassNonCanonicalAndSpoofGuard(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		rawHeaders map[string]string
		want       string
	}{
		{"canonical cellular", "127.0.0.1:5000", map[string]string{"X-Pebble-Client-Net": "cellular"}, "cellular"},
		{"lowercase non-canonical cellular", "127.0.0.1:5000", map[string]string{"x-pebble-client-net": " Cellular "}, "cellular"},
		{"spoofed transport header ignored", "127.0.0.1:5000", map[string]string{"X-Pebble-Client-Transport": "cellular"}, "lan"},
		{"wan remote addr", "203.0.113.9:5000", nil, "wan"},
		{"non-canonical cellular overrides wan", "203.0.113.9:5000", map[string]string{"x-pebble-client-net": "CELLULAR"}, "cellular"},
		{"non-cellular net hint falls back to IP", "127.0.0.1:5000", map[string]string{"x-pebble-client-net": "wifi"}, "lan"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:19816/ws/desktop/v2", nil)
			req.RemoteAddr = tc.remoteAddr
			for k, v := range tc.rawHeaders {
				req.Header[k] = []string{v}
			}
			if got := realClientTransportClass(req); got != tc.want {
				t.Fatalf("realClientTransportClass() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestR12BuildProxyWSHeadersNonCanonicalTraceAndXFF(t *testing.T) {
	c := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: "http://127.0.0.1:19815", Token: "secret-token"})
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:19816/ws/desktop/v2", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header["x-pebble-trace-id"] = []string{"ds_noncanonical123"}
	req.Header["x-pebble-client-net"] = []string{"cellular"}
	req.Header["x-forwarded-for"] = []string{"198.51.100.7"}

	hdr := c.buildProxyWSHeaders(req)
	if got := hdr.Get("X-Pebble-Trace-ID"); got != "ds_noncanonical123" {
		t.Fatalf("X-Pebble-Trace-ID = %q, want ds_noncanonical123", got)
	}
	if got := hdr.Get("X-Pebble-Client-Transport"); got != "cellular" {
		t.Fatalf("X-Pebble-Client-Transport = %q, want cellular", got)
	}
	if got := hdr.Get("X-Forwarded-For"); got != "198.51.100.7, 127.0.0.1" {
		t.Fatalf("X-Forwarded-For = %q, want %q", got, "198.51.100.7, 127.0.0.1")
	}
}

func BenchmarkR12_RealClientTransportClass_Cellular(b *testing.B) {
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:19816/ws/desktop/v2", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("X-Pebble-Client-Net", "cellular")
	var sink string
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sink = realClientTransportClass(req)
	}
	_ = sink
}

func BenchmarkR12_BuildProxyWSHeaders_WithTraceID(b *testing.B) {
	c := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: "http://127.0.0.1:19815", Token: "secret-token"})
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:19816/ws/desktop/v2?trace_id=ds_0123456789abcdef", nil)
	req.Header.Set("User-Agent", "PebbleWeb/2.0")
	req.Header.Set("X-Pebble-Client", "web-v2")
	req.Header.Set("X-Pebble-Protocol", "2")
	var sink http.Header
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sink = c.buildProxyWSHeaders(req)
	}
	_ = sink
}
