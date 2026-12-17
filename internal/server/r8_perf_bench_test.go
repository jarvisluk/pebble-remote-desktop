package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func newR8BenchServer(b *testing.B) *Server {
	b.Helper()
	srv := New(Config{
		Version:     "0.1.0",
		NodeID:      "node_r8_bench",
		Hostname:    "Mac-Mini.local",
		ListenAddr:  "0.0.0.0:7890",
		OwnerAuthFn: allowTestOwnerAuth,
	})
	b.Cleanup(srv.Close)
	return srv
}

func BenchmarkR8AuthMiddlewareHostBearer(b *testing.B) {
	srv := newR8BenchServer(b)
	h := srv.authMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7890/api/settings", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Authorization", "Bearer "+srv.localSessionToken)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status=%d", rec.Code)
		}
	}
}

func BenchmarkR8AuthMiddlewarePeerBearer(b *testing.B) {
	srv := newR8BenchServer(b)
	peerToken := "peer-secret-token-r8-benchmark-0123456789abcdef"
	srv.meshPairing.mu.Lock()
	srv.meshPairing.putPeerLocked(&MeshPeer{
		ID:               "peer-1",
		PeerID:           "peer-1",
		DeviceName:       "iPad Pro",
		SessionTokenHash: hashSessionToken(peerToken),
	})
	srv.meshPairing.rebuildTokenIndexLocked()
	srv.meshPairing.mu.Unlock()

	h := srv.authMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7890/api/settings", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Authorization", "Bearer "+peerToken)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status=%d", rec.Code)
		}
	}
}

func BenchmarkR8DesktopFrameBase64Decode(b *testing.B) {
	srv := newR8BenchServer(b)
	// Realistic 150 KiB JPEG frame payload.
	rawJPEG := bytes.Repeat([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x11, 0x22, 0x33, 0x44}, 19200)
	encoded := base64.StdEncoding.EncodeToString(rawJPEG)
	srv.frameFn = func(ctx context.Context, windowID string, maxWidth, quality int) (string, error) {
		return encoded, nil
	}

	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := srv.fetchDesktopFrameUncached(ctx, "local", "", 1440, 75, false)
		if err != nil || len(out) != len(rawJPEG) {
			b.Fatalf("unexpected frame decode: len=%d err=%v", len(out), err)
		}
	}
}

func BenchmarkR8DesktopInputProxied(b *testing.B) {
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	b.Cleanup(daemon.Close)

	srv := New(Config{
		Version:      "0.1.0",
		NodeID:       "node_r8_proxy",
		Hostname:     "Mac-Mini.local",
		ListenAddr:   "0.0.0.0:7890",
		PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{BaseURL: daemon.URL, Token: "daemon-tok-123"}),
		OwnerAuthFn:  allowTestOwnerAuth,
	})
	b.Cleanup(srv.Close)

	payload := []byte(`{"kind":"mouse_move","x":0.51234,"y":0.67891}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7890/api/desktop/input?target=host:remote-1", bytes.NewReader(payload))
		req = req.WithContext(withAuthPrincipal(req.Context(), authPrincipal{IsHost: true}))
		rec := httptest.NewRecorder()
		srv.handleDesktopInput(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
	}
}

func BenchmarkR8DesktopFrameThrottled(b *testing.B) {
	srv := newR8BenchServer(b)
	cancel := func() {}
	streamID := srv.registerActiveStreamForTarget("local", "video", cancel)
	b.Cleanup(func() { srv.unregisterActiveStream(streamID) })

	key := frameCacheKey{
		target:   "local",
		maxWidth: 1440,
		quality:  75,
	}
	srv.storeFrameCache(key, []byte{0xFF, 0xD8, 0xFF, 0xD9})

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7890/api/desktop/frame", nil)
	req = req.WithContext(withAuthPrincipal(req.Context(), authPrincipal{IsHost: true}))

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		srv.handleDesktopFrame(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status=%d", rec.Code)
		}
	}
}

func BenchmarkR8MergePebbleMeshPeersEmptyLocal(b *testing.B) {
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/cluster/status" {
			_, _ = w.Write([]byte(`{"selfHostId":"self-1","peers":[{"id":"self-1","peerId":"p1","name":"Mac Mini","os":"darwin","arch":"arm64","online":true,"isSelf":true,"sourceKind":"host"},{"id":"remote-2","peerId":"p2","name":"Windows PC","os":"windows","arch":"amd64","online":true,"sourceKind":"host","lanIp":"192.168.1.20"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"meshEntryLinks":[]}`))
	}))
	b.Cleanup(daemon.Close)

	srv := New(Config{
		Version:      "0.1.0",
		NodeID:       "node_r8_mesh",
		Hostname:     "Mac-Mini.local",
		ListenAddr:   "0.0.0.0:7890",
		PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{BaseURL: daemon.URL, Token: "tok"}),
		OwnerAuthFn:  allowTestOwnerAuth,
	})
	b.Cleanup(srv.Close)

	// Warm daemon cache.
	ctx := context.Background()
	if _, err := srv.pebbleClient.FetchMeshPeers(ctx); err != nil {
		b.Fatalf("warm peers: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7890/api/mesh/peers", nil)
	srv.meshPairing.nowFn = func() time.Time { return time.Unix(1700000000, 0).UTC() }

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := srv.mergePebbleMeshPeers(ctx, req, nil)
		if len(out) != 2 {
			b.Fatalf("len=%d", len(out))
		}
	}
}
