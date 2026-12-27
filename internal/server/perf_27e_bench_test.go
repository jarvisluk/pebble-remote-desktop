package server

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/jarvisluk/pebble-kit/mesh"
)

func Benchmark27E_IsTrustedPeerID_PairedRemoteBase58(b *testing.B) {
	dir := b.TempDir()
	if _, err := mesh.LoadOrCreateIdentity(dir); err != nil {
		b.Fatal(err)
	}
	srv := New(Config{
		DataDir:    dir,
		ListenAddr: "127.0.0.1:7890",
		Hostname:   "bench-27e-host",
	})
	b.Cleanup(srv.Close)

	const numPeers = 16
	var targetPeerID string
	srv.meshPairing.mu.Lock()
	for i := 0; i < numPeers; i++ {
		pid := "12D3KooWBenchPeerABCDEFGHJKLMNPQRSTUVWXYZ" + strconv.Itoa(i)
		srv.meshPairing.putPeerLocked(&MeshPeer{
			ID:         "peer_" + strconv.Itoa(i),
			PeerID:     pid,
			DeviceName: "Device " + strconv.Itoa(i),
			HostURL:    "http://192.168.1." + strconv.Itoa(10+i) + ":7890",
			OS:         "darwin",
			Arch:       "arm64",
			JoinedAt:   "2026-12-27T00:00:00Z",
			LastSeenAt: "2026-12-27T00:00:00Z",
		})
		if i == numPeers-1 {
			targetPeerID = pid
		}
	}
	srv.meshPairing.mu.Unlock()

	if !srv.isTrustedPeerID(targetPeerID) {
		b.Fatalf("expected paired remote peer %q to be trusted", targetPeerID)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !srv.isTrustedPeerID(targetPeerID) {
			b.Fatal("expected trusted")
		}
	}
}

func Benchmark27E_AuthMiddleware_APIHeaders(b *testing.B) {
	srv := New(Config{
		ListenAddr: "127.0.0.1:7890",
		Hostname:   "bench-27e-host",
		Version:    "1.2.32",
	})
	b.Cleanup(srv.Close)

	h := srv.authMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Host = "127.0.0.1:7890"
	req.RemoteAddr = "127.0.0.1:12345"

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func TestIsTrustedPeerID_PairedRemoteAndCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	if _, err := mesh.LoadOrCreateIdentity(dir); err != nil {
		t.Fatal(err)
	}
	srv := New(Config{
		DataDir:    dir,
		ListenAddr: "127.0.0.1:7890",
		Hostname:   "test-27e-host",
	})
	t.Cleanup(srv.Close)

	const exactPeerID = "12D3KooWTestExactCasePeerABC123"
	srv.meshPairing.mu.Lock()
	srv.meshPairing.putPeerLocked(&MeshPeer{
		ID:         "peer_exact",
		PeerID:     exactPeerID,
		DeviceName: "Test Peer",
		HostURL:    "http://192.168.1.42:7890",
	})
	srv.meshPairing.peerIDs["lowercase-only-peer-id"] = struct{}{}
	srv.meshPairing.mu.Unlock()

	if !srv.isTrustedPeerID(exactPeerID) {
		t.Fatalf("expected exact-case paired peer %q to be trusted", exactPeerID)
	}
	if !srv.isTrustedPeerID("12d3koowtestexactcasepeerabc123") {
		t.Fatalf("expected case-folded paired peer to be trusted")
	}
	if !srv.isTrustedPeerID("LOWERCASE-ONLY-PEER-ID") {
		t.Fatalf("expected lowercase-indexed peer to be trusted case-insensitively")
	}
	if srv.isTrustedPeerID("12D3KooWUnknownPeer") {
		t.Fatalf("expected unknown peer not to be trusted")
	}
}
