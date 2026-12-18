package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func TestR12DecodeBase64FrameFastParity(t *testing.T) {
	cases := [][]byte{
		{},
		[]byte("hello world"),
		bytes.Repeat([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46}, 4096),
	}
	for _, raw := range cases {
		encoded := base64.StdEncoding.EncodeToString(raw)
		want, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			t.Fatalf("legacy decode failed: %v", err)
		}
		got, err := decodeBase64FrameFast(encoded)
		if err != nil {
			t.Fatalf("fast decode failed: %v", err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("decoded mismatch: len(got)=%d len(want)=%d", len(got), len(want))
		}
	}
	if _, err := decodeBase64FrameFast("!!!not-base64!!!"); err == nil {
		t.Fatal("expected error for invalid base64 input")
	}
}

func TestR12SetQueryParamFastParity(t *testing.T) {
	tests := []struct {
		rawQuery string
		key      string
		val      string
	}{
		{"", "name", "report.pdf"},
		{"", "name", "my report (1).pdf"},
		{"target=local&token=abc123", "name", "archive.tar.gz"},
		{"name=old.txt&target=local", "name", "new.txt"},
	}
	for _, tc := range tests {
		got := setQueryParamFast(tc.rawQuery, tc.key, tc.val)
		gotParsed, err := url.ParseQuery(got)
		if err != nil {
			t.Fatalf("parse got %q: %v", got, err)
		}
		wantParsed, _ := url.ParseQuery(tc.rawQuery)
		wantParsed.Set(tc.key, tc.val)
		if gotParsed.Encode() != wantParsed.Encode() {
			t.Fatalf("query mismatch for (%q, %q, %q): got %q, want %q", tc.rawQuery, tc.key, tc.val, gotParsed.Encode(), wantParsed.Encode())
		}
	}
}

func TestR12FlightKeyAndPermissionsSummaryParity(t *testing.T) {
	k := frameCacheKey{target: "local", windowID: "main", maxWidth: 1920, quality: 75, hasHop: true}
	wantKey := "local|main|1920|75|1"
	if got := k.flightKey(); got != wantKey {
		t.Fatalf("flightKey=%q, want %q", got, wantKey)
	}
	k.hasHop = false
	if got := k.flightKey(); got != "local|main|1920|75|0" {
		t.Fatalf("flightKey(hop=false)=%q", got)
	}

	resp := &desktop.PermissionsResponse{
		Platform: " Darwin ",
		Items: []desktop.PermissionItem{
			{ID: "screen_recording", Status: " GRANTED "},
			{ID: "accessibility", Status: "denied"},
		},
	}
	sum := permissionsSummaryFromResponse(resp)
	if sum.Platform != "darwin" || !sum.Required || !sum.ScreenRecording || sum.Accessibility {
		t.Fatalf("unexpected darwin summary: %+v", sum)
	}

	linuxSum := permissionsSummaryFromResponse(&desktop.PermissionsResponse{Platform: "LINUX"})
	if linuxSum.Platform != "linux" || linuxSum.Required || !linuxSum.ScreenRecording || !linuxSum.Accessibility {
		t.Fatalf("unexpected linux summary: %+v", linuxSum)
	}
}

func TestR12HandleDiagnosticsWarmCacheFastPath(t *testing.T) {
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/api/vault/status":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"totalItems":7}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer daemon.Close()

	srv := New(Config{
		PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{BaseURL: daemon.URL}),
	})

	// Cold call warms both Ping and VaultItemCount caches.
	req1 := httptest.NewRequest(http.MethodGet, "/api/diagnostics", nil)
	rec1 := httptest.NewRecorder()
	srv.handleDiagnostics(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("cold diagnostics status=%d", rec1.Code)
	}

	// Warm call hits TryCachedPing + TryCachedVaultItemCount without spawning goroutines.
	req2 := httptest.NewRequest(http.MethodGet, "/api/diagnostics", nil)
	rec2 := httptest.NewRecorder()
	srv.handleDiagnostics(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("warm diagnostics status=%d", rec2.Code)
	}

	var payload struct {
		PebbleLinked          bool `json:"pebbleLinked"`
		PebbleDaemonReachable bool `json:"pebbleDaemonReachable"`
		VaultItemCount        int  `json:"vaultItemCount"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal diagnostics: %v", err)
	}
	if !payload.PebbleLinked || !payload.PebbleDaemonReachable || payload.VaultItemCount != 7 {
		t.Fatalf("unexpected warm diagnostics payload: %+v", payload)
	}
}

func BenchmarkR12_DecodeBase64Frame_Before(b *testing.B) {
	raw := bytes.Repeat([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x11, 0x22, 0x33, 0x44}, 16384) // 128KB
	encoded := base64.StdEncoding.EncodeToString(raw)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(out) != len(raw) {
			b.Fatal(err)
		}
	}
}

func BenchmarkR12_DecodeBase64Frame_After(b *testing.B) {
	raw := bytes.Repeat([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x11, 0x22, 0x33, 0x44}, 16384) // 128KB
	encoded := base64.StdEncoding.EncodeToString(raw)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := decodeBase64FrameFast(encoded)
		if err != nil || len(out) != len(raw) {
			b.Fatal(err)
		}
	}
}

func BenchmarkR12_FlightKey_Before(b *testing.B) {
	k := frameCacheKey{target: "local", windowID: "display-1", maxWidth: 1920, quality: 75, hasHop: false}
	var sink string
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		hop := "0"
		if k.hasHop {
			hop = "1"
		}
		sink = k.target + "|" + k.windowID + "|" + strconv.Itoa(k.maxWidth) + "|" + strconv.Itoa(k.quality) + "|" + hop
	}
	_ = sink
}

func BenchmarkR12_FlightKey_After(b *testing.B) {
	k := frameCacheKey{target: "local", windowID: "display-1", maxWidth: 1920, quality: 75, hasHop: false}
	var sink string
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sink = k.flightKey()
	}
	_ = sink
}

func BenchmarkR12_PermissionsSummary_Before(b *testing.B) {
	resp := &desktop.PermissionsResponse{
		Platform: "Darwin",
		Items: []desktop.PermissionItem{
			{ID: "screen_recording", Status: "Granted"},
			{ID: "accessibility", Status: "Granted"},
		},
	}
	var sink PermissionsSummary
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		platform := runtime.GOOS
		if resp != nil && strings.TrimSpace(resp.Platform) != "" {
			platform = strings.ToLower(strings.TrimSpace(resp.Platform))
		}
		out := PermissionsSummary{Platform: platform, Required: isDarwinPlatform(platform)}
		for _, it := range resp.Items {
			status := strings.ToLower(strings.TrimSpace(it.Status))
			granted := status == "granted" || status == "not_required"
			switch it.ID {
			case "screen_recording":
				out.ScreenRecording = granted
			case "accessibility":
				out.Accessibility = granted
			}
		}
		sink = out
	}
	_ = sink
}

func BenchmarkR12_PermissionsSummary_After(b *testing.B) {
	resp := &desktop.PermissionsResponse{
		Platform: "Darwin",
		Items: []desktop.PermissionItem{
			{ID: "screen_recording", Status: "Granted"},
			{ID: "accessibility", Status: "Granted"},
		},
	}
	var sink PermissionsSummary
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sink = permissionsSummaryFromResponse(resp)
	}
	_ = sink
}

func BenchmarkR12_V2FilesPathRewrite_Before(b *testing.B) {
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:19816/api/desktop/v2/files/report.pdf?target=local", nil)
	req.Header.Set("Authorization", "Bearer tok123")
	req.Header.Set("User-Agent", "PebbleDesktop/1.0")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Origin", "http://127.0.0.1:19816")
	name := "report.pdf"
	var sink string
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r2 := req.Clone(req.Context())
		q := r2.URL.Query()
		q.Set("name", name)
		r2.URL.RawQuery = q.Encode()
		sink = r2.URL.RawQuery
	}
	_ = sink
}

func BenchmarkR12_V2FilesPathRewrite_After(b *testing.B) {
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:19816/api/desktop/v2/files/report.pdf?target=local", nil)
	req.Header.Set("Authorization", "Bearer tok123")
	req.Header.Set("User-Agent", "PebbleDesktop/1.0")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Origin", "http://127.0.0.1:19816")
	name := "report.pdf"
	var sink string
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r2 := *req
		u2 := *req.URL
		u2.RawQuery = setQueryParamFast(u2.RawQuery, "name", name)
		r2.URL = &u2
		sink = r2.URL.RawQuery
	}
	_ = sink
}

func BenchmarkR12_DiagnosticsWarmCache_Before(b *testing.B) {
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/api/vault/status":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"totalItems":7}`))
		}
	}))
	defer daemon.Close()

	srv := New(Config{PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{BaseURL: daemon.URL})})
	// Warm caches
	req := httptest.NewRequest(http.MethodGet, "/api/diagnostics", nil)
	srv.handleDiagnostics(httptest.NewRecorder(), req)
	ctx := req.Context()

	var sink int
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var (
			wg              sync.WaitGroup
			pebbleReachable bool
			vaultItemCount  int
		)
		wg.Add(2)
		go func() {
			defer wg.Done()
			pebbleReachable = srv.pebbleClient.Ping(ctx)
		}()
		go func() {
			defer wg.Done()
			vaultItemCount = srv.countVaultItems(ctx)
		}()
		wg.Wait()
		if pebbleReachable {
			sink += vaultItemCount
		}
	}
	_ = sink
}

func BenchmarkR12_DiagnosticsWarmCache_After(b *testing.B) {
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/api/vault/status":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"totalItems":7}`))
		}
	}))
	defer daemon.Close()

	srv := New(Config{PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{BaseURL: daemon.URL})})
	// Warm caches
	req := httptest.NewRequest(http.MethodGet, "/api/diagnostics", nil)
	srv.handleDiagnostics(httptest.NewRecorder(), req)

	var sink int
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pingVal, pingHit := srv.pebbleClient.TryCachedPing()
		vaultCount, vaultValid, vaultHit := srv.pebbleClient.TryCachedVaultItemCount()
		if pingHit && vaultHit && pingVal && vaultValid {
			sink += vaultCount
		}
	}
	_ = sink
}
