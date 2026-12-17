package server

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/jarvisluk/pebble-kit/desktop"
)

// --- Correctness tests for Round-10 optimizations ---

func TestR10ParseFrameQueryParamsParity(t *testing.T) {
	cases := []struct {
		raw      string
		target   string
		maxWidth int
		quality  int
		display  string
	}{
		{"", "", 1440, 75, ""},
		{"target=local&maxWidth=1920&quality=80&display=2", "local", 1920, 80, "2"},
		{"maxDim=1280&quality=65", "", 1280, 65, ""},
		{"maxWidth=2560&maxDim=1280", "", 2560, 75, ""},
		{"maxWidth=100&quality=150", "", 320, 95, ""},
		{"maxWidth=9999&quality=5", "", 3840, 30, ""},
		{"target=peer%201&display=primary", "peer 1", 1440, 75, "primary"},
	}
	for _, tc := range cases {
		got := parseFrameQueryParams(tc.raw, 1440, 75)
		if got.target != tc.target || got.maxWidth != tc.maxWidth || got.quality != tc.quality || got.display != tc.display {
			t.Fatalf("parseFrameQueryParams(%q) = %+v, want target=%q maxWidth=%d quality=%d display=%q",
				tc.raw, got, tc.target, tc.maxWidth, tc.quality, tc.display)
		}
	}
}

func TestR10ExtractPortFastParity(t *testing.T) {
	cases := []struct {
		addr string
		want string
	}{
		{"127.0.0.1:18790", "18790"},
		{":18790", "18790"},
		{"[::1]:18790", "18790"},
		{"localhost", ""},
		{"::1", ""},
		{"", ""},
		{" 192.168.1.10:8080 ", "8080"},
	}
	for _, tc := range cases {
		if got := extractPortFast(tc.addr); got != tc.want {
			t.Fatalf("extractPortFast(%q) = %q, want %q", tc.addr, got, tc.want)
		}
	}
}

func TestR10IsStreamingAPIPathParity(t *testing.T) {
	cases := []struct {
		path   string
		upg    string
		accept string
		want   bool
	}{
		{"/index.html", "", "text/html", true},
		{"/assets/app.js", "", "*/*", true},
		{"/api/info", "", "application/json", false},
		{"/api/desktop/frame", "", "image/jpeg", false},
		{"/api/desktop/permissions", "", "application/json", false},
		{"/api/events", "", "text/event-stream", true},
		{"/api/desktop/v2/video", "websocket", "", true},
		{"/api/desktop/v2/audio", "", "", true},
		{"/api/desktop/v2/control", "", "", true},
		{"/api/desktop/stream", "", "", true},
		{"/api/ws", "", "", true},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18790"+tc.path, nil)
		if tc.upg != "" {
			req.Header.Set("Upgrade", tc.upg)
		}
		if tc.accept != "" {
			req.Header.Set("Accept", tc.accept)
		}
		if got := isStreamingAPIPath(req); got != tc.want {
			t.Fatalf("isStreamingAPIPath(%q, upg=%q, accept=%q) = %v, want %v", tc.path, tc.upg, tc.accept, got, tc.want)
		}
	}
}

// --- Round-10 before/after benchmarks ---

func legacyFnPointer(fn any) uintptr {
	if fn == nil {
		return 0
	}
	v := reflect.ValueOf(fn)
	if v.Kind() != reflect.Func || v.IsNil() {
		return 0
	}
	return v.Pointer()
}

func BenchmarkR10FuncPtr(b *testing.B) {
	fn := func(ctx context.Context) (*desktop.PermissionsResponse, error) { return nil, nil }
	b.Run("before_reflect", func(b *testing.B) {
		b.ReportAllocs()
		var sink uintptr
		for i := 0; i < b.N; i++ {
			sink ^= legacyFnPointer(fn)
		}
		if sink == 1 {
			b.Fatal("unreachable")
		}
	})
	b.Run("after_unsafe_funcPtr", func(b *testing.B) {
		b.ReportAllocs()
		var sink uintptr
		for i := 0; i < b.N; i++ {
			sink ^= funcPtr(&fn)
		}
		if sink == 1 {
			b.Fatal("unreachable")
		}
	})
}

func legacyResolveHostPort(listenAddr string, r *http.Request) string {
	if addr := strings.TrimSpace(listenAddr); addr != "" {
		if _, port, err := net.SplitHostPort(addr); err == nil && strings.TrimSpace(port) != "" {
			return strings.TrimSpace(port)
		}
	}
	if r != nil && strings.TrimSpace(r.Host) != "" {
		if _, port, err := net.SplitHostPort(strings.TrimSpace(r.Host)); err == nil && strings.TrimSpace(port) != "" {
			return strings.TrimSpace(port)
		}
	}
	return defaultMeshPairingPort
}

func BenchmarkR10ResolveHostPort(b *testing.B) {
	srv := New(Config{ListenAddr: "0.0.0.0:18790"})
	defer srv.Close()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18790/api/bootstrap", nil)

	b.Run("before_splitHostPort", func(b *testing.B) {
		b.ReportAllocs()
		var sink int
		for i := 0; i < b.N; i++ {
			sink += len(legacyResolveHostPort(srv.listenAddr, req))
		}
		if sink == 0 {
			b.Fatal("empty")
		}
	})
	b.Run("after_precomputed_listenPort", func(b *testing.B) {
		b.ReportAllocs()
		var sink int
		for i := 0; i < b.N; i++ {
			sink += len(srv.resolveHostPort(req))
		}
		if sink == 0 {
			b.Fatal("empty")
		}
	})
}

func BenchmarkR10DesktopPermissionsLocal(b *testing.B) {
	srv := New(Config{ListenAddr: "127.0.0.1:18790"})
	defer srv.Close()
	srv.listPermissionsFn = func(ctx context.Context) (*desktop.PermissionsResponse, error) {
		return &desktop.PermissionsResponse{
			Platform: "darwin",
			Items: []desktop.PermissionItem{
				{ID: "screen_recording", Name: "Screen Recording", Status: "granted"},
				{ID: "accessibility", Name: "Accessibility", Status: "granted"},
			},
		}, nil
	}
	// Warm cache
	warmReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18790/api/desktop/permissions?target=local", nil)
	warmRec := httptest.NewRecorder()
	srv.handleDesktopPermissions(warmRec, warmReq)
	if warmRec.Code != http.StatusOK {
		b.Fatalf("warm status = %d", warmRec.Code)
	}

	b.Run("before_clone_normalize_marshal", func(b *testing.B) {
		b.ReportAllocs()
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18790/api/desktop/permissions?target=local", nil)
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			resp, err := srv.inspectLocalPermissions(req.Context())
			if err != nil {
				b.Fatal(err)
			}
			writeJSON(rec, http.StatusOK, normalizePermissionsResponse(resp, "local"))
		}
	})

	b.Run("after_preencoded_localJSON", func(b *testing.B) {
		b.ReportAllocs()
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18790/api/desktop/permissions?target=local", nil)
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			srv.handleDesktopPermissions(rec, req)
		}
	})
}

func BenchmarkR10ParseFrameQueryParams(b *testing.B) {
	raw := "target=local&maxWidth=1920&quality=80&display=main&t=1766016000000"
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18790/api/desktop/frame?"+raw, nil)

	b.Run("before_5pass_queryParamFast", func(b *testing.B) {
		b.ReportAllocs()
		var sink int
		for i := 0; i < b.N; i++ {
			t := trimASCIIWhitespace(queryParamFast(req.URL.RawQuery, "target"))
			mw := parseMaxWidthParam(req, 1440)
			q := parseQualityParam(queryParamFast(req.URL.RawQuery, "quality"), 75)
			d := trimASCIIWhitespace(queryParamFast(req.URL.RawQuery, "display"))
			sink += len(t) + mw + q + len(d)
		}
		if sink == 0 {
			b.Fatal("empty")
		}
	})

	b.Run("after_1pass_parseFrameQueryParams", func(b *testing.B) {
		b.ReportAllocs()
		var sink int
		for i := 0; i < b.N; i++ {
			p := parseFrameQueryParams(req.URL.RawQuery, 1440, 75)
			sink += len(p.target) + p.maxWidth + p.quality + len(p.display)
		}
		if sink == 0 {
			b.Fatal("empty")
		}
	})
}

func legacyIsStreamingAPIPath(r *http.Request) bool {
	if r == nil {
		return true
	}
	if upg := headerFirstFast(r.Header, "Upgrade"); upg != "" && strings.EqualFold(upg, "websocket") {
		return true
	}
	if accept := headerFirstFast(r.Header, "Accept"); accept != "" && asciiContainsFold(accept, "text/event-stream") {
		return true
	}
	p := r.URL.Path
	if !strings.HasPrefix(p, "/api/") {
		return true
	}
	for _, sub := range []string{"/events", "/stream", "/video", "/audio", "/ws"} {
		if strings.Contains(p, sub) {
			return true
		}
	}
	return strings.Contains(p, "/desktop/v2/control")
}

func BenchmarkR10IsStreamingAPIPath(b *testing.B) {
	apiReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18790/api/desktop/frame?target=local", nil)
	apiReq.Header.Set("Accept", "image/jpeg, */*")
	staticReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18790/assets/index-abc123.js", nil)
	staticReq.Header.Set("Accept", "application/javascript, */*;q=0.8")

	b.Run("before_api", func(b *testing.B) {
		b.ReportAllocs()
		var hits int
		for i := 0; i < b.N; i++ {
			if legacyIsStreamingAPIPath(apiReq) {
				hits++
			}
		}
		if hits != 0 {
			b.Fatal("unexpected")
		}
	})
	b.Run("after_api", func(b *testing.B) {
		b.ReportAllocs()
		var hits int
		for i := 0; i < b.N; i++ {
			if isStreamingAPIPath(apiReq) {
				hits++
			}
		}
		if hits != 0 {
			b.Fatal("unexpected")
		}
	})
	b.Run("before_static", func(b *testing.B) {
		b.ReportAllocs()
		var hits int
		for i := 0; i < b.N; i++ {
			if legacyIsStreamingAPIPath(staticReq) {
				hits++
			}
		}
		if hits == 0 {
			b.Fatal("unexpected")
		}
	})
	b.Run("after_static", func(b *testing.B) {
		b.ReportAllocs()
		var hits int
		for i := 0; i < b.N; i++ {
			if isStreamingAPIPath(staticReq) {
				hits++
			}
		}
		if hits == 0 {
			b.Fatal("unexpected")
		}
	})
}

func BenchmarkR10PeerAuthContext(b *testing.B) {
	srv := New(Config{ListenAddr: "127.0.0.1:18790"})
	defer srv.Close()
	token := "r10-bench-peer-session-token-1234567890"
	srv.meshPairing.mu.Lock()
	srv.meshPairing.putPeerLocked(&MeshPeer{
		ID:               "peer-r10-bench",
		SessionTokenHash: hashSessionToken(token),
	})
	srv.meshPairing.rebuildTokenIndexLocked()
	srv.meshPairing.mu.Unlock()

	baseCtx := context.Background()
	b.Run("before_box_per_request", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			peerID, ok := srv.meshPairing.validateSessionTokenPeer(token)
			if !ok {
				b.Fatal("invalid")
			}
			_ = withAuthPrincipal(baseCtx, authPrincipal{IsHost: false, PeerID: peerID})
		}
	})
	b.Run("after_preboxed_principal", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			principalAny, ok := srv.meshPairing.validateSessionTokenPrincipal(token)
			if !ok {
				b.Fatal("invalid")
			}
			_ = context.WithValue(baseCtx, authPrincipalContextKey{}, principalAny)
		}
	})
}
