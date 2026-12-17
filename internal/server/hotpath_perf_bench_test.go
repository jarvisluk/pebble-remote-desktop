package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func TestBootstrapCacheAndInvalidation(t *testing.T) {
	var permCalls atomic.Int32
	srv := New(Config{
		Version:     "0.1.0",
		NodeID:      "node_boot_test",
		Hostname:    "Mac-Mini.local",
		ListenAddr:  "0.0.0.0:7890",
		OwnerAuthFn: allowTestOwnerAuth,
		PermissionsFn: func(context.Context) PermissionsSummary {
			permCalls.Add(1)
			return PermissionsSummary{Platform: "darwin", Required: true, ScreenRecording: true, Accessibility: true}
		},
		DisplaysFn: func(context.Context) []DisplayInfo {
			return []DisplayInfo{{ID: "main", Name: "Display 1", Width: 1920, Height: 1080, Primary: true}}
		},
	})
	defer srv.Close()
	h := hostTestHandler(srv)

	// Concurrent cold requests coalesce via singleflight.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
			req.Host = "127.0.0.1:7890"
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("bootstrap status = %d", rec.Code)
			}
		}()
	}
	wg.Wait()
	if got := permCalls.Load(); got != 1 {
		t.Fatalf("expected 1 permission call across coalesced bootstrap requests, got %d", got)
	}

	// Patching settings must immediately invalidate the bootstrap cache.
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/settings", strings.NewReader(`{"defaultFps":30}`))
	patchReq.Host = "127.0.0.1:7890"
	patchReq.RemoteAddr = "127.0.0.1:12345"
	patchReq.Header.Set("Content-Type", "application/json")
	patchRec := httptest.NewRecorder()
	h.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("settings patch status = %d body=%s", patchRec.Code, patchRec.Body.String())
	}

	req2 := httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
	req2.Host = "127.0.0.1:7890"
	req2.RemoteAddr = "127.0.0.1:12345"
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("bootstrap after patch status = %d", rec2.Code)
	}
	var payload struct {
		Settings HostSettings `json:"settings"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal bootstrap: %v", err)
	}
	if payload.Settings.DefaultFPS != 30 {
		t.Fatalf("expected updated defaultFps=30 after patch invalidation, got %d", payload.Settings.DefaultFPS)
	}
}

func TestMeshPeersCacheAndInvalidation(t *testing.T) {
	srv := New(Config{
		Version:     "0.1.0",
		NodeID:      "node_peers_test",
		Hostname:    "Mac-Mini.local",
		ListenAddr:  "0.0.0.0:7890",
		OwnerAuthFn: allowTestOwnerAuth,
	})
	defer srv.Close()
	h := hostTestHandler(srv)

	getPeers := func() int {
		req := httptest.NewRequest(http.MethodGet, "/api/mesh/peers", nil)
		req.Host = "127.0.0.1:7890"
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("mesh/peers status = %d", rec.Code)
		}
		var out struct {
			Peers []MeshPeer `json:"peers"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal peers: %v", err)
		}
		return len(out.Peers)
	}

	if got := getPeers(); got != 0 {
		t.Fatalf("initial peers = %d, want 0", got)
	}

	// Mutate peers via putPeerLocked (bumps peersVersion) -> cache invalidates immediately.
	srv.meshPairing.mu.Lock()
	srv.meshPairing.putPeerLocked(&MeshPeer{
		ID:         "peer_new",
		PeerID:     "pid_new",
		DeviceName: "iPhone",
		OS:         "ios",
		Arch:       "arm64",
		JoinedAt:   "2026-12-18T00:00:00Z",
		LastSeenAt: "2026-12-18T00:00:00Z",
	})
	srv.meshPairing.mu.Unlock()

	if got := getPeers(); got != 1 {
		t.Fatalf("peers after add = %d, want 1", got)
	}

	srv.meshPairing.mu.Lock()
	srv.meshPairing.deletePeerLocked("peer_new")
	srv.meshPairing.mu.Unlock()

	if got := getPeers(); got != 0 {
		t.Fatalf("peers after delete = %d, want 0", got)
	}
}

func TestDesktopInputSingleUnmarshal(t *testing.T) {
	var received atomic.Int32
	srv := New(Config{
		Version:     "0.1.0",
		NodeID:      "node_input_test",
		Hostname:    "Mac-Mini.local",
		ListenAddr:  "0.0.0.0:7890",
		OwnerAuthFn: allowTestOwnerAuth,
	})
	defer srv.Close()
	srv.sendInputFn = func(_ context.Context, in desktop.UnifiedInput) error {
		if in.Kind != "move" || in.X == nil || *in.X != 0.25 {
			t.Errorf("unexpected input: %+v", in)
		}
		received.Add(1)
		return nil
	}
	h := hostTestHandler(srv)

	// Valid local input.
	req := httptest.NewRequest(http.MethodPost, "/api/desktop/input", strings.NewReader(`{"kind":"move","x":0.25,"y":0.75}`))
	req.Host = "127.0.0.1:7890"
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("input status = %d body=%s", rec.Code, rec.Body.String())
	}
	if received.Load() != 1 {
		t.Fatalf("expected 1 input dispatched, got %d", received.Load())
	}

	// Invalid JSON returns 400.
	badReq := httptest.NewRequest(http.MethodPost, "/api/desktop/input", strings.NewReader(`{not-json`))
	badReq.Host = "127.0.0.1:7890"
	badReq.RemoteAddr = "127.0.0.1:12345"
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid json status = %d, want 400", badRec.Code)
	}
}

func newMockLinkedDaemon(b *testing.B, artificialLatency time.Duration) *httptest.Server {
	b.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if artificialLatency > 0 {
			time.Sleep(artificialLatency) // sleep:allow simulated daemon IPC latency in benchmark
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/health":
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/api/vault/status":
			_, _ = w.Write([]byte(`{"unlocked":true,"totalItems":42,"itemCounts":{"website_login":30,"ssh_key":12}}`))
		case "/api/cluster/status":
			_, _ = w.Write([]byte(`{"selfHostId":"mac-mini","peers":[{"id":"mac-mini","peerId":"peer-self","name":"Mac Mini","os":"darwin","arch":"arm64","online":true,"isSelf":true,"allowPeerView":true,"allowPeerControl":true,"desktopTarget":"local","sourceKind":"host","lastSyncAt":"2026-12-18T00:00:00Z"},{"id":"predator","peerId":"peer-predator","name":"Predator","os":"linux","arch":"amd64","online":true,"isSelf":false,"allowPeerView":true,"allowPeerControl":true,"desktopTarget":"host:predator","sourceKind":"host","lanIp":"192.168.1.50","lastSyncAt":"2026-12-18T00:00:00Z"}]}`))
		case "/api/bootstrap":
			_, _ = w.Write([]byte(`{"meshEntryLinks":["mesh://peer-self@192.168.1.42:4433","mesh://peer-predator@192.168.1.50:4433"]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	b.Cleanup(ts.Close)
	return ts
}

func newHotpathBenchServer(b *testing.B, mockDaemon *httptest.Server) (*Server, http.Handler) {
	b.Helper()
	auditSink := bridge.NewRingAuditSink(256)
	for i := 0; i < 256; i++ {
		_ = auditSink.RecordAudit(context.Background(), autofill.AuditEvent{
			Action: "fill_succeeded",
		})
	}
	var pebbleClient *bridge.PebbleDaemonClient
	if mockDaemon != nil {
		pebbleClient = bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
			BaseURL:    mockDaemon.URL,
			Token:      "bench-token",
			HTTPClient: mockDaemon.Client(),
		})
	}
	srv := New(Config{
		Version:      "0.1.0",
		NodeID:       "node_hotpath_bench",
		Hostname:     "Mac-Mini.local",
		ListenAddr:   "0.0.0.0:7890",
		Audit:        auditSink,
		PebbleClient: pebbleClient,
		OwnerAuthFn:  allowTestOwnerAuth,
		PermissionsFn: func(context.Context) PermissionsSummary {
			return PermissionsSummary{Platform: "darwin", Required: true, ScreenRecording: true, Accessibility: true}
		},
		DisplaysFn: func(context.Context) []DisplayInfo {
			return []DisplayInfo{
				{ID: "main", Name: "Studio Display", Width: 5120, Height: 2880, Primary: true},
				{ID: "ext1", Name: "LG UltraFine", Width: 3840, Height: 2160, Primary: false},
			}
		},
	})
	srv.sendInputFn = func(context.Context, desktop.UnifiedInput) error { return nil }
	// Seed 10 local paired peers.
	srv.meshPairing.mu.Lock()
	for i := 0; i < 10; i++ {
		id := "peer_" + strconv.Itoa(i)
		srv.meshPairing.putPeerLocked(&MeshPeer{
			ID:         id,
			PeerID:     "pid_" + strconv.Itoa(i),
			DeviceName: "Device " + strconv.Itoa(i),
			OS:         "ios",
			Arch:       "arm64",
			JoinedAt:   "2026-12-18T00:00:00Z",
			LastSeenAt: "2026-12-18T00:00:00Z",
		})
	}
	srv.meshPairing.mu.Unlock()
	b.Cleanup(srv.Close)
	return srv, hostTestHandler(srv)
}

func BenchmarkBootstrapLinkedPolling(b *testing.B) {
	mock := newMockLinkedDaemon(b, 500*time.Microsecond)
	_, h := newHotpathBenchServer(b, mock)

	// Warm initial caches (like production steady-state polling).
	warmReq := httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
	warmReq.Host = "127.0.0.1:7890"
	warmReq.RemoteAddr = "127.0.0.1:12345"
	h.ServeHTTP(httptest.NewRecorder(), warmReq)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
		req.Host = "127.0.0.1:7890"
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func BenchmarkDiagnosticsLinkedPolling(b *testing.B) {
	mock := newMockLinkedDaemon(b, 500*time.Microsecond)
	_, h := newHotpathBenchServer(b, mock)

	// Warm initial caches.
	warmReq := httptest.NewRequest(http.MethodGet, "/api/diagnostics", nil)
	warmReq.Host = "127.0.0.1:7890"
	warmReq.RemoteAddr = "127.0.0.1:12345"
	h.ServeHTTP(httptest.NewRecorder(), warmReq)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/diagnostics", nil)
		req.Host = "127.0.0.1:7890"
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func BenchmarkMeshPeersLinkedPolling(b *testing.B) {
	mock := newMockLinkedDaemon(b, 0)
	_, h := newHotpathBenchServer(b, mock)

	// Warm initial caches.
	warmReq := httptest.NewRequest(http.MethodGet, "/api/mesh/peers", nil)
	warmReq.Host = "127.0.0.1:7890"
	warmReq.RemoteAddr = "127.0.0.1:12345"
	h.ServeHTTP(httptest.NewRecorder(), warmReq)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/mesh/peers", nil)
		req.Host = "127.0.0.1:7890"
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func BenchmarkHealthEndpoint(b *testing.B) {
	_, h := newHotpathBenchServer(b, nil)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		req.Host = "127.0.0.1:7890"
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func BenchmarkSettingsGetEndpoint(b *testing.B) {
	_, h := newHotpathBenchServer(b, nil)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/settings", nil)
		req.Host = "127.0.0.1:7890"
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func BenchmarkDesktopDisplaysLocal(b *testing.B) {
	_, h := newHotpathBenchServer(b, nil)

	// Warm displays cache.
	warmReq := httptest.NewRequest(http.MethodGet, "/api/desktop/displays", nil)
	warmReq.Host = "127.0.0.1:7890"
	warmReq.RemoteAddr = "127.0.0.1:12345"
	h.ServeHTTP(httptest.NewRecorder(), warmReq)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/desktop/displays", nil)
		req.Host = "127.0.0.1:7890"
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func BenchmarkDesktopInputLocal(b *testing.B) {
	_, h := newHotpathBenchServer(b, nil)
	x, y := 0.5, 0.5
	payload, _ := json.Marshal(desktop.UnifiedInput{
		Kind: "move",
		X:    &x,
		Y:    &y,
	})

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/desktop/input", bytes.NewReader(payload))
		req.Host = "127.0.0.1:7890"
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
		}
	}
}
