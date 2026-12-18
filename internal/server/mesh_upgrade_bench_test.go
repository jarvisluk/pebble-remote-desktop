package server

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/jarvisluk/pebble-kit/mesh"
)

func BenchmarkHTTPMeshUpgradeStatus(b *testing.B) {
	dir := b.TempDir()
	if _, err := mesh.LoadOrCreateIdentity(dir); err != nil {
		b.Fatal(err)
	}
	srv := New(Config{
		DataDir:    dir,
		ListenAddr: "127.0.0.1:7890",
		Hostname:   "bench-macbook",
	})
	b.Cleanup(srv.Close)

	srv.meshPairing.mu.Lock()
	for i := 0; i < 5; i++ {
		srv.meshPairing.putPeerLocked(&MeshPeer{
			ID:         "peer_" + strconv.Itoa(i),
			PeerID:     "pid_" + strconv.Itoa(i),
			DeviceName: "Device " + strconv.Itoa(i),
			HostURL:    "http://192.168.1." + strconv.Itoa(10+i) + ":7890",
			OS:         "ios",
			Arch:       "arm64",
			JoinedAt:   "2026-12-18T00:00:00Z",
			LastSeenAt: "2026-12-18T00:00:00Z",
		})
	}
	srv.meshPairing.mu.Unlock()

	h := hostTestHandler(srv)

	// Warm one-time migration and caches (steady-state polling).
	warmReq := httptest.NewRequest(http.MethodGet, "/api/mesh/upgrade-status", nil)
	warmReq.Host = "127.0.0.1:7890"
	warmReq.RemoteAddr = "127.0.0.1:12345"
	warmRec := httptest.NewRecorder()
	h.ServeHTTP(warmRec, warmReq)
	if warmRec.Code != http.StatusOK {
		b.Fatalf("warmup status = %d body=%s", warmRec.Code, warmRec.Body.String())
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/mesh/upgrade-status", nil)
		req.Host = "127.0.0.1:7890"
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}
