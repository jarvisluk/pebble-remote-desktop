package bridge

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// --- Correctness tests for Round-11 bridge optimizations ---

func TestR11IsWebSocketUpgradeParity(t *testing.T) {
	reqWS := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18790/api/desktop/v2/video", nil)
	reqWS.Header.Set("Upgrade", "websocket")
	reqWS.Header.Set("Connection", "keep-alive, Upgrade")
	if !isWebSocketUpgrade(reqWS) {
		t.Fatal("expected websocket upgrade true")
	}

	reqMixed := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18790/api/desktop/v2/video", nil)
	reqMixed.Header.Set("Upgrade", "WebSocket")
	reqMixed.Header.Set("Connection", "upgrade")
	if !isWebSocketUpgrade(reqMixed) {
		t.Fatal("expected mixed-case websocket upgrade true")
	}

	reqHTTP := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18790/api/desktop/input", nil)
	reqHTTP.Header.Set("Content-Type", "application/json")
	if isWebSocketUpgrade(reqHTTP) {
		t.Fatal("expected plain HTTP request false")
	}
}

func TestR11ClassifyWSProxyKindParity(t *testing.T) {
	cases := []struct {
		path string
		want wsProxyStreamKind
	}{
		{"/api/desktop/v2/video/ws", wsProxyKindVideo},
		{"/api/desktop/v2/control/ws", wsProxyKindControl},
		{"/api/desktop/v2/CONTROL/ws", wsProxyKindControl},
		{"/api/desktop/v2/audio/ws", wsProxyKindAudio},
		{"/api/desktop/v2/Audio/ws", wsProxyKindAudio},
	}
	for _, tc := range cases {
		if got := classifyWSProxyKind(tc.path); got != tc.want {
			t.Fatalf("classifyWSProxyKind(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestR11BuildUpstreamWSURLParity(t *testing.T) {
	cHTTP := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: "http://127.0.0.1:3789"})
	got, err := cHTTP.buildUpstreamWSURL("/api/desktop/v2/video/ws", "target=local&fps=60")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got != "ws://127.0.0.1:3789/api/desktop/v2/video/ws?target=local&fps=60" {
		t.Fatalf("got %q", got)
	}

	cHTTPS := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: "https://host.local:3789"})
	gotS, err := cHTTPS.buildUpstreamWSURL("/api/desktop/v2/control/ws", "")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if gotS != "wss://host.local:3789/api/desktop/v2/control/ws" {
		t.Fatalf("got %q", gotS)
	}
}

func TestR11ParseMeshLinkPeerIPParity(t *testing.T) {
	cases := []struct {
		raw      string
		wantPeer string
		wantIP   string
	}{
		{"mesh://peer-abc@192.168.1.42:4001", "peer-abc", "192.168.1.42"},
		{"mesh://peer-abc@192.168.1.42:4001?addr=10.0.0.5:4001", "peer-abc", "192.168.1.42"},
		{"mesh://peer-abc@127.0.0.1:4001?addr=192.168.1.99:4001", "peer-abc", "192.168.1.99"},
		{"mesh://peer-abc@127.0.0.1:4001", "peer-abc", ""},
		{"http://192.168.1.42:4001", "", ""},
		{"", "", ""},
	}
	for _, tc := range cases {
		p, ip := parseMeshLinkPeerIP(tc.raw)
		if p != tc.wantPeer || ip != tc.wantIP {
			t.Fatalf("parseMeshLinkPeerIP(%q) = (%q, %q), want (%q, %q)", tc.raw, p, ip, tc.wantPeer, tc.wantIP)
		}
	}
}

// --- Round-11 before/after benchmarks ---

func legacyIsWebSocketUpgrade(r *http.Request) bool {
	if r == nil {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
		return false
	}
	for _, v := range r.Header["Connection"] {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), "upgrade") {
				return true
			}
		}
	}
	return false
}

func BenchmarkR11IsWebSocketUpgrade(b *testing.B) {
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18790/api/desktop/v2/video", nil)
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "keep-alive, Upgrade")

	b.Run("before_header_get_split", func(b *testing.B) {
		b.ReportAllocs()
		var ok bool
		for i := 0; i < b.N; i++ {
			ok = legacyIsWebSocketUpgrade(req)
		}
		if !ok {
			b.Fatal("expected true")
		}
	})
	b.Run("after_direct_map_scan", func(b *testing.B) {
		b.ReportAllocs()
		var ok bool
		for i := 0; i < b.N; i++ {
			ok = isWebSocketUpgrade(req)
		}
		if !ok {
			b.Fatal("expected true")
		}
	})
}

func BenchmarkR11ClassifyWSProxyKind(b *testing.B) {
	path := "/api/desktop/v2/Control/ws"
	b.Run("before_tolower_contains", func(b *testing.B) {
		b.ReportAllocs()
		var k wsProxyStreamKind
		for i := 0; i < b.N; i++ {
			p := strings.ToLower(path)
			switch {
			case strings.Contains(p, "control"):
				k = wsProxyKindControl
			case strings.Contains(p, "audio"):
				k = wsProxyKindAudio
			default:
				k = wsProxyKindVideo
			}
		}
		if k != wsProxyKindControl {
			b.Fatal("unexpected")
		}
	})
	b.Run("after_asciiContainsFold", func(b *testing.B) {
		b.ReportAllocs()
		var k wsProxyStreamKind
		for i := 0; i < b.N; i++ {
			k = classifyWSProxyKind(path)
		}
		if k != wsProxyKindControl {
			b.Fatal("unexpected")
		}
	})
}

func BenchmarkR11BuildUpstreamWSURL(b *testing.B) {
	c := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: "http://127.0.0.1:3789"})
	upstreamPath := "/api/desktop/v2/video/ws"
	rawQuery := "target=local&fps=60&preset=high"

	b.Run("before_url_copy_string", func(b *testing.B) {
		b.ReportAllocs()
		var s string
		for i := 0; i < b.N; i++ {
			u := *c.parsedBaseURL
			switch strings.ToLower(u.Scheme) {
			case "https", "wss":
				u.Scheme = "wss"
			default:
				u.Scheme = "ws"
			}
			u.Path = upstreamPath
			u.RawPath = ""
			u.RawQuery = rawQuery
			s = u.String()
		}
		if s == "" {
			b.Fatal("empty")
		}
	})
	b.Run("after_precomputed_wsBaseURL", func(b *testing.B) {
		b.ReportAllocs()
		var s string
		for i := 0; i < b.N; i++ {
			var err error
			s, err = c.buildUpstreamWSURL(upstreamPath, rawQuery)
			if err != nil {
				b.Fatal(err)
			}
		}
		if s == "" {
			b.Fatal("empty")
		}
	})
}

func legacyParseMeshLinkPeerIP(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "mesh") || u.User == nil {
		return "", ""
	}
	peerID := strings.TrimSpace(u.User.Username())
	if peerID == "" {
		return "", ""
	}
	candidates := []string{u.Host}
	candidates = append(candidates, u.Query()["addr"]...)
	for _, cand := range candidates {
		host := strings.TrimSpace(cand)
		if host == "" {
			continue
		}
		if h, _, splitErr := net.SplitHostPort(host); splitErr == nil {
			host = h
		}
		ip := net.ParseIP(strings.Trim(host, "[]"))
		if ip == nil {
			continue
		}
		if ip4 := ip.To4(); ip4 != nil && !ip4.IsLoopback() && !ip4.IsUnspecified() {
			return peerID, ip4.String()
		}
	}
	return peerID, ""
}

func BenchmarkR11ParseMeshLinkPeerIP(b *testing.B) {
	raw := "mesh://0123456789abcdef@192.168.1.42:4001?addr=10.0.0.5:4001"
	b.Run("before_url_parse", func(b *testing.B) {
		b.ReportAllocs()
		var p, ip string
		for i := 0; i < b.N; i++ {
			p, ip = legacyParseMeshLinkPeerIP(raw)
		}
		if p == "" || ip == "" {
			b.Fatal("empty")
		}
	})
	b.Run("after_zero_alloc_fast_path", func(b *testing.B) {
		b.ReportAllocs()
		var p, ip string
		for i := 0; i < b.N; i++ {
			p, ip = parseMeshLinkPeerIP(raw)
		}
		if p == "" || ip == "" {
			b.Fatal("empty")
		}
	})
}
