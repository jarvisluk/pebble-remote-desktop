package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkMeshProfilesList_HTTP(b *testing.B) {
	dataDir := b.TempDir()
	srv := newPerfBenchServer(b, dataDir)
	hostH := hostTestHandler(srv)

	// Seed 8 backed-up mesh profiles on disk.
	for i := 0; i < 8; i++ {
		meshID := fmt.Sprintf("mesh_bench_profile_%02d", i)
		if _, err := srv.switchMeshProfile(meshID, fmt.Sprintf("Studio Mesh %d", i)); err != nil {
			b.Fatalf("seed switch %s: %v", meshID, err)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/mesh/profiles", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	w := &benchStatusWriter{hdr: make(http.Header)}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w.status = 0
		hostH.ServeHTTP(w, req)
		if w.status != http.StatusOK {
			b.Fatalf("GET /api/mesh/profiles status = %d", w.status)
		}
	}
}

func BenchmarkMeshProfilesList_Parallel(b *testing.B) {
	dataDir := b.TempDir()
	srv := newPerfBenchServer(b, dataDir)
	hostH := hostTestHandler(srv)

	for i := 0; i < 8; i++ {
		meshID := fmt.Sprintf("mesh_bench_par_%02d", i)
		if _, err := srv.switchMeshProfile(meshID, fmt.Sprintf("Studio Mesh %d", i)); err != nil {
			b.Fatalf("seed switch %s: %v", meshID, err)
		}
	}

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		req := httptest.NewRequest(http.MethodGet, "/api/mesh/profiles", nil)
		req.RemoteAddr = "127.0.0.1:12345"
		w := &benchStatusWriter{hdr: make(http.Header)}
		for pb.Next() {
			w.status = 0
			hostH.ServeHTTP(w, req)
			if w.status != http.StatusOK {
				b.Fatalf("GET /api/mesh/profiles status = %d", w.status)
			}
		}
	})
}

func BenchmarkMeshProfileSwitch(b *testing.B) {
	dataDir := b.TempDir()
	srv := newPerfBenchServer(b, dataDir)
	h := srv.Handler()
	hostH := hostTestHandler(srv)

	meshA := srv.currentMeshID()
	meshB := "mesh_bench_switch_b"

	for i := 0; i < 4; i++ {
		addr := fmt.Sprintf("10.0.1.%d:50000", i+1)
		pairPeerForBench(b, srv, h, hostH, addr, fmt.Sprintf("Device-A-%d", i), fmt.Sprintf("peer_a_%d", i))
	}
	_ = srv.FlushPeers()
	_ = os.WriteFile(filepath.Join(dataDir, "vault-store.json"), []byte(`{"version":1,"mesh":"A","items":[{"id":"1"}]}`), 0o600)

	if _, err := srv.switchMeshProfile(meshB, "Mesh B"); err != nil {
		b.Fatalf("seed switch B: %v", err)
	}
	for i := 0; i < 4; i++ {
		addr := fmt.Sprintf("10.0.2.%d:50000", i+1)
		pairPeerForBench(b, srv, h, hostH, addr, fmt.Sprintf("Device-B-%d", i), fmt.Sprintf("peer_b_%d", i))
	}
	_ = srv.FlushPeers()
	_ = os.WriteFile(filepath.Join(dataDir, "vault-store.json"), []byte(`{"version":1,"mesh":"B","items":[{"id":"2"}]}`), 0o600)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		target := meshA
		if i%2 == 1 {
			target = meshB
		}
		res, err := srv.switchMeshProfile(target, "")
		if err != nil || !res.Restored || res.PeerCount != 4 {
			b.Fatalf("switchMeshProfile(%s) err=%v res=%+v", target, err, res)
		}
	}
}

func BenchmarkMeshInvitesCreate(b *testing.B) {
	srv := newPerfBenchServer(b, "")
	h := srv.Handler()
	hostH := hostTestHandler(srv)

	// Seed 16 paired peers to exercise currentMeshSize + currentMeshID + BuildMeshPairURIWithMesh.
	for i := 0; i < 16; i++ {
		addr := fmt.Sprintf("10.0.3.%d:50000", i+1)
		pairPeerForBench(b, srv, h, hostH, addr, fmt.Sprintf("Device-%d", i), fmt.Sprintf("peer_inv_%d", i))
	}

	body := []byte(`{"ttlSeconds":120,"maxUses":1}`)
	w := &benchStatusWriter{hdr: make(http.Header)}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/mesh/invites", bytes.NewReader(body))
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("Content-Type", "application/json")
		w.status = 0
		hostH.ServeHTTP(w, req)
		if w.status != http.StatusCreated {
			b.Fatalf("POST /api/mesh/invites status = %d", w.status)
		}
	}
}

func BenchmarkBuildMeshPairURIWithMesh(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		uri := BuildMeshPairURIWithMesh(
			"http://192.168.1.42:7890",
			"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			"node_30c02bfeee01",
			"Jarvis Mac Mini",
			"inv_abcdef1234567890",
			"mesh_9f8e7d6c5b4a",
			4,
		)
		if len(uri) == 0 {
			b.Fatal("empty uri")
		}
	}
}

func BenchmarkGenerateSASCode(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		code, err := generateSASCode()
		if err != nil || len(code) != 6 {
			b.Fatalf("generateSASCode: err=%v code=%q", err, code)
		}
	}
}

func BenchmarkMeshJoinPullEnroll(b *testing.B) {
	srv := newPerfBenchServer(b, "")
	h := srv.Handler()
	hostH := hostTestHandler(srv)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		srv.meshPairing.resetRateLimitForBench()
		srv.meshPairing.mu.Lock()
		clear(srv.meshPairing.peers)
		clear(srv.meshPairing.peerIDs)
		clear(srv.meshPairing.tokenHashIndex)
		clear(srv.meshPairing.peerIDIndex)
		srv.meshPairing.invites = make(map[string]*MeshInvite)
		srv.meshPairing.rebuildTokenIndexLocked()
		srv.meshPairing.mu.Unlock()

		invReq := httptest.NewRequest(http.MethodPost, "/api/mesh/invites", bytes.NewReader([]byte(`{"pullEnroll":true}`)))
		invReq.RemoteAddr = "127.0.0.1:12345"
		invReq.Header.Set("Content-Type", "application/json")
		invRec := httptest.NewRecorder()
		hostH.ServeHTTP(invRec, invReq)
		var invResp struct {
			Invite MeshInvite `json:"invite"`
		}
		_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)
		u, _ := url.Parse(invResp.Invite.URI)
		joinBody, _ := json.Marshal(map[string]any{
			"inviteId":   invResp.Invite.ID,
			"token":      u.Query().Get("token"),
			"deviceName": "Pulled MacBook",
			"os":         "darwin",
			"arch":       "arm64",
			"peerId":     fmt.Sprintf("pull_peer_%d", i),
			"hostUrl":    "http://192.168.1.99:7890",
		})
		joinReq := httptest.NewRequest(http.MethodPost, "/api/mesh/join", bytes.NewReader(joinBody))
		joinReq.RemoteAddr = "192.168.1.99:50000"
		joinReq.Header.Set("Content-Type", "application/json")
		w := &benchStatusWriter{hdr: make(http.Header)}
		b.StartTimer()

		h.ServeHTTP(w, joinReq)
		if w.status != http.StatusOK {
			b.Fatalf("pull-enroll join status = %d", w.status)
		}
	}
}
