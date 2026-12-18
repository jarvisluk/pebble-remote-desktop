package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func seedBenchPeersAndInvites(srv *Server, peerCount, inviteCount int, now time.Time) (lastToken string) {
	nowStr := now.Format(time.RFC3339)
	expStr := now.Add(10 * time.Minute).Format(time.RFC3339)

	srv.meshPairing.mu.Lock()
	defer srv.meshPairing.mu.Unlock()

	srv.meshPairing.peers = make(map[string]*MeshPeer, peerCount)
	clear(srv.meshPairing.tokenHashIndex)
	clear(srv.meshPairing.peerIDIndex)
	srv.meshPairing.enforcedTokens.Store(0)
	for i := 0; i < peerCount; i++ {
		id := fmt.Sprintf("peer_%04d", i)
		tok := fmt.Sprintf("session-token-%04d-0123456789abcdef", i)
		hash := hashSessionToken(tok)
		srv.meshPairing.putPeerLocked(&MeshPeer{
			ID:               id,
			PeerID:           fmt.Sprintf("device-%04d", i),
			DeviceName:       fmt.Sprintf("Device %04d", i),
			OS:               "ios",
			Arch:             "arm64",
			JoinedAt:         nowStr,
			LastSeenAt:       nowStr,
			SessionTokenHash: hash,
		})
		lastToken = tok
	}

	srv.meshPairing.invites = make(map[string]*MeshInvite, inviteCount)
	for i := 0; i < inviteCount; i++ {
		id := fmt.Sprintf("inv_%04d", i)
		srv.meshPairing.invites[id] = &MeshInvite{
			ID:            id,
			EnrollToken:   fmt.Sprintf("enroll-token-%04d", i),
			URI:           "pebble://pair?invite=" + id,
			HostURL:       "http://192.168.1.10:7890",
			PeerID:        srv.nodeID,
			Hostname:      srv.hostname,
			CreatedAt:     nowStr,
			ExpiresAt:     expStr,
			TTLSeconds:    600,
			MaxUses:       5,
			createdAtTime: now,
			expiresAtTime: now.Add(10 * time.Minute),
		}
	}
	return lastToken
}

func BenchmarkMeshLeavePopulated(b *testing.B) {
	dataDir := b.TempDir()
	srv := New(Config{
		Version:  "1.0.1-bench",
		NodeID:   "node-bench-pop",
		Hostname: "MacMini-Bench",
		DataDir:  dataDir,
	})
	h := srv.Handler()
	now := time.Now().UTC()

	const (
		numPeers   = 200
		numInvites = 50
		numStreams = 50
		numSSE     = 50
	)

	unsubs := make([]func(), 0, numSSE)
	streamCancels := make([]context.CancelFunc, 0, numStreams)
	bodyBytes := []byte(`{"scope":"network"}`)

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		b.StopTimer()
		for _, unsub := range unsubs {
			unsub()
		}
		unsubs = unsubs[:0]
		streamCancels = streamCancels[:0]

		seedBenchPeersAndInvites(srv, numPeers, numInvites, now)

		for s := 0; s < numStreams; s++ {
			_, cancel := context.WithCancel(context.Background())
			srv.registerActiveStream(cancel)
			streamCancels = append(streamCancels, cancel)
		}
		for s := 0; s < numSSE; s++ {
			_, unsub := srv.events.subscribe()
			unsubs = append(unsubs, unsub)
		}

		req := httptest.NewRequest(http.MethodPost, "/api/mesh/leave", bytes.NewReader(bodyBytes))
		req.RemoteAddr = "127.0.0.1:50000"
		rec := httptest.NewRecorder()

		b.StartTimer()
		h.ServeHTTP(rec, req)
		b.StopTimer()

		if rec.Code != http.StatusOK {
			b.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}
	}

	b.StopTimer()
	for _, unsub := range unsubs {
		unsub()
	}
	for _, cancel := range streamCancels {
		cancel()
	}
}

func BenchmarkMeshLeaveIdempotentStorm(b *testing.B) {
	dataDir := b.TempDir()
	srv := New(Config{
		Version:  "1.0.1-bench",
		NodeID:   "node-bench-idem",
		Hostname: "MacMini-Bench",
		DataDir:  dataDir,
	})
	h := srv.Handler()

	// Perform one initial leave so the server is in a clean, already-left state.
	initReq := httptest.NewRequest(http.MethodPost, "/api/mesh/leave", bytes.NewBufferString(`{}`))
	initReq.RemoteAddr = "127.0.0.1:50001"
	initRec := httptest.NewRecorder()
	h.ServeHTTP(initRec, initReq)
	if initRec.Code != http.StatusOK {
		b.Fatalf("initial leave failed: %d %s", initRec.Code, initRec.Body.String())
	}

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		body := []byte(`{}`)
		for pb.Next() {
			req := httptest.NewRequest(http.MethodPost, "/api/mesh/leave", bytes.NewReader(body))
			req.RemoteAddr = "127.0.0.1:50002"
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				b.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
			}
		}
	})
}

func BenchmarkMeshLeaveSelfScope(b *testing.B) {
	dataDir := b.TempDir()
	srv := New(Config{
		Version:  "1.0.1-bench",
		NodeID:   "node-bench-self",
		Hostname: "MacMini-Bench",
		DataDir:  dataDir,
	})
	h := srv.Handler()
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	const numPeers = 500
	seedBenchPeersAndInvites(srv, numPeers-1, 0, now)

	targetID := "peer_target"
	targetToken := "target-self-leave-session-token-0123456789abcdef"
	targetHash := hashSessionToken(targetToken)
	bodyBytes := []byte(`{"scope":"self"}`)
	authHeader := "Bearer " + targetToken

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		b.StopTimer()
		srv.meshPairing.mu.Lock()
		srv.meshPairing.putPeerLocked(&MeshPeer{
			ID:               targetID,
			PeerID:           "device-target",
			DeviceName:       "Target iPhone",
			OS:               "ios",
			Arch:             "arm64",
			JoinedAt:         nowStr,
			LastSeenAt:       nowStr,
			SessionTokenHash: targetHash,
		})
		srv.meshPairing.mu.Unlock()

		req := httptest.NewRequest(http.MethodPost, "/api/mesh/leave", bytes.NewReader(bodyBytes))
		req.RemoteAddr = "192.168.1.88:50003"
		req.Header.Set("Authorization", authHeader)
		rec := httptest.NewRecorder()

		b.StartTimer()
		h.ServeHTTP(rec, req)
		b.StopTimer()

		if rec.Code != http.StatusOK {
			b.Fatalf("expected 200 for self leave, got %d: %s", rec.Code, rec.Body.String())
		}
	}
}

func TestMeshLeaveStressConcurrency(t *testing.T) {
	runtime.GC()
	baseGoroutines := runtime.NumGoroutine()

	dataDir := t.TempDir()
	srv := New(Config{
		Version:  "1.0.1-stress",
		NodeID:   "node-stress",
		Hostname: "MacMini-Stress",
		DataDir:  dataDir,
	})
	h := srv.Handler()

	const (
		leaveWorkers = 40
		peersWorkers = 30
		joinWorkers  = 25
		sseWorkers   = 25
		opsPerWorker = 25
	)

	var (
		wg            sync.WaitGroup
		latMu         sync.Mutex
		leaveLatNs    = make([]int64, 0, leaveWorkers*opsPerWorker)
		errCount      atomic.Int64
		totalLeaveOps atomic.Int64
		sseEventsRecv atomic.Int64
	)

	stopSSE := make(chan struct{})
	var sseWG sync.WaitGroup
	for i := 0; i < sseWorkers; i++ {
		sseWG.Add(1)
		go func() {
			defer sseWG.Done()
			for {
				select {
				case <-stopSSE:
					return
				default:
				}
				ch, unsub := srv.events.subscribe()
				select {
				case ev := <-ch:
					sseEventsRecv.Add(1)
					if ev != nil && ev.Event == "mesh_left" {
						unsub()
						continue
					}
				case <-stopSSE:
					unsub()
					return
				case <-time.After(10 * time.Millisecond):
				}
				unsub()
			}
		}()
	}

	startWall := time.Now()

	// Leave workers
	for i := 0; i < leaveWorkers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			localLats := make([]int64, 0, opsPerWorker)
			for j := 0; j < opsPerWorker; j++ {
				req := httptest.NewRequest(http.MethodPost, "/api/mesh/leave", bytes.NewBufferString(`{"scope":"network"}`))
				req.RemoteAddr = "127.0.0.1:55001"
				req.Header.Set(localTokenHeaderName, srv.LocalSessionToken())
				rec := httptest.NewRecorder()

				t0 := time.Now()
				h.ServeHTTP(rec, req)
				elapsed := time.Since(t0).Nanoseconds()

				if rec.Code != http.StatusOK {
					errCount.Add(1)
					continue
				}
				var resp struct {
					OK    bool   `json:"ok"`
					Scope string `json:"scope"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || !resp.OK || resp.Scope != "network" {
					errCount.Add(1)
					continue
				}
				localLats = append(localLats, elapsed)
				totalLeaveOps.Add(1)
			}
			latMu.Lock()
			leaveLatNs = append(leaveLatNs, localLats...)
			latMu.Unlock()
		}(i)
	}

	// Peers list workers
	for i := 0; i < peersWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < opsPerWorker; j++ {
				req := httptest.NewRequest(http.MethodGet, "/api/mesh/peers", nil)
				req.RemoteAddr = "127.0.0.1:55002"
				req.Header.Set(localTokenHeaderName, srv.LocalSessionToken())
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					errCount.Add(1)
				}
			}
		}()
	}

	// Invite + join workers
	for i := 0; i < joinWorkers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < opsPerWorker; j++ {
				invReq := httptest.NewRequest(http.MethodPost, "/api/mesh/invites", bytes.NewBufferString(`{"ttlSeconds":60,"maxUses":2}`))
				invReq.RemoteAddr = "127.0.0.1:55003"
				invReq.Header.Set(localTokenHeaderName, srv.LocalSessionToken())
				invRec := httptest.NewRecorder()
				h.ServeHTTP(invRec, invReq)
				if invRec.Code != http.StatusCreated {
					errCount.Add(1)
					continue
				}
				var invResp struct {
					Invite MeshInvite `json:"invite"`
				}
				if err := json.Unmarshal(invRec.Body.Bytes(), &invResp); err != nil {
					errCount.Add(1)
					continue
				}
				// Attempt join (may legitimately return 401 or 429 rate-limited).
				joinBody := fmt.Sprintf(`{"inviteId":%q,"token":"dummy","deviceName":"Stress-%d-%d"}`, invResp.Invite.ID, id, j)
				joinReq := httptest.NewRequest(http.MethodPost, "/api/mesh/join", bytes.NewBufferString(joinBody))
				joinReq.RemoteAddr = "192.168.1.77:55004"
				joinRec := httptest.NewRecorder()
				h.ServeHTTP(joinRec, joinReq)
				if joinRec.Code != http.StatusAccepted && joinRec.Code != http.StatusUnauthorized && joinRec.Code != http.StatusTooManyRequests {
					errCount.Add(1)
				}
			}
		}(i)
	}

	wg.Wait()
	wallElapsed := time.Since(startWall)

	close(stopSSE)
	sseWG.Wait()

	if errs := errCount.Load(); errs > 0 {
		t.Fatalf("stress test encountered %d unexpected HTTP/JSON errors", errs)
	}
	if len(leaveLatNs) == 0 {
		t.Fatal("no leave latencies recorded")
	}

	sort.Slice(leaveLatNs, func(i, j int) bool { return leaveLatNs[i] < leaveLatNs[j] })
	p50 := time.Duration(leaveLatNs[len(leaveLatNs)*50/100])
	p95 := time.Duration(leaveLatNs[len(leaveLatNs)*95/100])
	p99 := time.Duration(leaveLatNs[len(leaveLatNs)*99/100])
	qps := float64(totalLeaveOps.Load()) / wallElapsed.Seconds()

	t.Logf("STRESS_RESULT leave_ops=%d wall=%v qps=%.1f p50=%v p95=%v p99=%v sse_events=%d",
		totalLeaveOps.Load(), wallElapsed.Round(time.Millisecond), qps, p50, p95, p99, sseEventsRecv.Load())

	// Allow runtime scheduler to settle and verify no goroutine leak.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		if runtime.NumGoroutine() <= baseGoroutines+4 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	afterGoroutines := runtime.NumGoroutine()
	if afterGoroutines > baseGoroutines+8 {
		t.Fatalf("goroutine leak detected: before=%d after=%d", baseGoroutines, afterGoroutines)
	}
}
