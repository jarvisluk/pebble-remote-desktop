package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func TestR13StaticAssetHandlerHeadersAnd304(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html":          &fstest.MapFile{Data: []byte("<!doctype html><title>Pebble</title>")},
		"assets/app-12345.js": &fstest.MapFile{Data: []byte("console.log('pebble');")},
	}
	h := newStaticAssetHandler(fsys)

	// Fingerprinted Vite asset gets immutable cache + ETag.
	req := httptest.NewRequest(http.MethodGet, "/assets/app-12345.js", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("expected immutable Cache-Control, got %q", cc)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("expected non-empty ETag")
	}

	// Revalidation with matching If-None-Match returns 304 with empty body.
	req304 := httptest.NewRequest(http.MethodGet, "/assets/app-12345.js", nil)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	h.ServeHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("expected 304, got %d", rec304.Code)
	}
	if rec304.Body.Len() != 0 {
		t.Fatalf("expected empty 304 body, got %d bytes", rec304.Body.Len())
	}

	// Root "/" inherits index.html ETag and no-cache.
	reqRoot := httptest.NewRequest(http.MethodGet, "/", nil)
	recRoot := httptest.NewRecorder()
	h.ServeHTTP(recRoot, reqRoot)
	if cc := recRoot.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("expected no-cache for /, got %q", cc)
	}
	rootETag := recRoot.Header().Get("ETag")
	if rootETag == "" {
		t.Fatal("expected ETag for /")
	}
	reqRoot304 := httptest.NewRequest(http.MethodGet, "/", nil)
	reqRoot304.Header.Set("If-None-Match", "W/"+rootETag)
	recRoot304 := httptest.NewRecorder()
	h.ServeHTTP(recRoot304, reqRoot304)
	if recRoot304.Code != http.StatusNotModified {
		t.Fatalf("expected 304 for weak ETag on /, got %d", recRoot304.Code)
	}
}

func TestR13AppendTOTPResponseJSONParity(t *testing.T) {
	var buf [96]byte
	got := appendTOTPResponseJSON(buf[:0], "482913", 19, 30)

	var decoded totpResponse
	if err := json.Unmarshal(got, &decoded); err != nil {
		t.Fatalf("unmarshal failed: %v (raw=%q)", err, string(got))
	}
	if decoded.Code != "482913" || decoded.RemainingSec != 19 || decoded.Period != 30 {
		t.Fatalf("unexpected decoded payload: %+v", decoded)
	}
}

func TestR13ProxyPermsCacheAndInvalidation(t *testing.T) {
	daemonCalls := 0
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		daemonCalls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"target":"local","platform":"darwin","items":[{"id":"screen_recording","status":"granted"}]}`))
	}))
	defer daemon.Close()

	srv := New(Config{
		PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{BaseURL: daemon.URL, Token: "tok"}),
	})
	// Simulate an ungranted local CLI binary so local permissions fall back to the linked Pebble daemon.
	srv.listPermissionsFn = func(_ context.Context) (*desktop.PermissionsResponse, error) {
		return &desktop.PermissionsResponse{
			Target:   "local",
			Platform: "darwin",
			Items: []desktop.PermissionItem{
				{ID: "screen_recording", Name: "Screen Recording", Status: "not_determined"},
				{ID: "accessibility", Name: "Accessibility", Status: "not_determined"},
			},
		}, nil
	}
	defer srv.Close()

	for i := 0; i < 5; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/desktop/permissions?target=local", nil)
		rec := httptest.NewRecorder()
		srv.handleDesktopPermissions(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("call %d: expected 200, got %d", i, rec.Code)
		}
		if !bytes.Contains(rec.Body.Bytes(), []byte(`"required":true`)) {
			t.Fatalf("call %d: missing normalized required:true in %s", i, rec.Body.String())
		}
	}
	if daemonCalls != 1 {
		t.Fatalf("expected 1 daemon call, got %d", daemonCalls)
	}

	// Invalidation clears both server pre-encoded cache and daemon client cache.
	srv.invalidatePermissionsCache()
	req := httptest.NewRequest(http.MethodGet, "/api/desktop/permissions?target=local", nil)
	rec := httptest.NewRecorder()
	srv.handleDesktopPermissions(rec, req)
	if rec.Code != http.StatusOK || daemonCalls != 2 {
		t.Fatalf("expected cache miss after invalidation (code=%d calls=%d)", rec.Code, daemonCalls)
	}
}

func BenchmarkR13StaticAsset304(b *testing.B) {
	payload := bytes.Repeat([]byte("export const x = 1;\n"), 2048) // ~40 KiB bundle
	fsys := fstest.MapFS{
		"assets/main-abc123.js": &fstest.MapFile{Data: payload},
	}
	legacy := http.FileServer(http.FS(fsys))
	fast := newStaticAssetHandler(fsys)

	// Discover ETag once.
	probeRec := httptest.NewRecorder()
	fast.ServeHTTP(probeRec, httptest.NewRequest(http.MethodGet, "/assets/main-abc123.js", nil))
	etag := probeRec.Header().Get("ETag")

	b.Run("LegacyFileServer", func(b *testing.B) {
		req := httptest.NewRequest(http.MethodGet, "/assets/main-abc123.js", nil)
		req.Header.Set("If-None-Match", etag)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			legacy.ServeHTTP(rec, req)
		}
	})

	b.Run("R13StaticAssetHandler304", func(b *testing.B) {
		req := httptest.NewRequest(http.MethodGet, "/assets/main-abc123.js", nil)
		req.Header.Set("If-None-Match", etag)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			fast.ServeHTTP(rec, req)
		}
	})
}

func BenchmarkR13TOTPResponseJSON(b *testing.B) {
	b.Run("LegacyWriteJSON", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			writeJSON(rec, http.StatusOK, totpResponse{
				Code:         "482913",
				RemainingSec: 19,
				Period:       30,
			})
		}
	})

	b.Run("R13StackPreEncoded", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			var stackBuf [96]byte
			buf := appendTOTPResponseJSON(stackBuf[:0], "482913", 19, 30)
			writePreEncodedJSON(rec, http.StatusOK, buf)
		}
	})
}

func BenchmarkR13ProxyDesktopPermissions(b *testing.B) {
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"target":"local","platform":"darwin","items":[{"id":"screen_recording","name":"Screen Recording","status":"granted","canPrompt":false,"canOpenSettings":true},{"id":"accessibility","name":"Accessibility","status":"granted","canPrompt":false,"canOpenSettings":true}]}`))
	}))
	defer daemon.Close()

	client := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{BaseURL: daemon.URL, Token: "tok"})
	// Warm daemon client cache.
	if _, err := client.FetchDesktopPermissions(context.Background(), "local"); err != nil {
		b.Fatal(err)
	}

	b.Run("LegacyCloneAndMarshal", func(b *testing.B) {
		ctx := context.Background()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			resp, err := client.FetchDesktopPermissions(ctx, "local")
			if err != nil {
				b.Fatal(err)
			}
			rec := httptest.NewRecorder()
			writeJSON(rec, http.StatusOK, normalizePermissionsResponseOwned(resp, "local"))
		}
	})

	b.Run("R13PreEncodedCache", func(b *testing.B) {
		srv := New(Config{PebbleClient: client})
		defer srv.Close()
		req := httptest.NewRequest(http.MethodGet, "/api/desktop/permissions?target=local", nil)
		// Warm server pre-encoded cache.
		srv.handleDesktopPermissions(httptest.NewRecorder(), req)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			srv.handleDesktopPermissions(rec, req)
		}
	})
}

func BenchmarkR13MergePebbleMeshPeers(b *testing.B) {
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"peers":[{"id":"p1","peerId":"node-1","deviceName":"Mac Mini","os":"darwin","arch":"arm64","online":true,"hostUrl":"http://192.168.1.10:19190"},{"id":"p2","peerId":"node-2","deviceName":"MacBook","os":"darwin","arch":"arm64","online":true,"hostUrl":"http://192.168.1.11:19190"},{"id":"p3","peerId":"node-3","deviceName":"Predator","os":"windows","arch":"amd64","online":false,"hostUrl":"http://192.168.1.12:19190"}]}`))
	}))
	defer daemon.Close()

	srv := New(Config{
		PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{BaseURL: daemon.URL, Token: "tok"}),
	})
	// Simulate an ungranted local CLI binary so local permissions fall back to the linked Pebble daemon.
	srv.listPermissionsFn = func(_ context.Context) (*desktop.PermissionsResponse, error) {
		return &desktop.PermissionsResponse{
			Target:   "local",
			Platform: "darwin",
			Items: []desktop.PermissionItem{
				{ID: "screen_recording", Name: "Screen Recording", Status: "not_determined"},
				{ID: "accessibility", Name: "Accessibility", Status: "not_determined"},
			},
		}, nil
	}
	defer srv.Close()
	req := httptest.NewRequest(http.MethodGet, "/api/mesh/peers", nil)
	ctx := context.Background()
	// Warm peer cache in PebbleDaemonClient.
	_, _ = srv.pebbleClient.FetchMeshPeers(ctx)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := srv.mergePebbleMeshPeers(ctx, req, nil)
		if len(out) != 3 {
			b.Fatalf("expected 3 peers, got %d", len(out))
		}
	}
}

var _ = (*desktop.PermissionsResponse)(nil)
