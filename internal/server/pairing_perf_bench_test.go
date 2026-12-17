package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newPerfBenchServer(tb testing.TB, dataDir string) *Server {
	tb.Helper()
	srv := New(Config{
		Version:     "0.1.0",
		NodeID:      "node_perf_bench",
		Hostname:    "Perf Mac Mini",
		DataDir:     dataDir,
		ListenAddr:  "0.0.0.0:7890",
		OwnerAuthFn: allowTestOwnerAuth,
		PermissionsFn: func(context.Context) PermissionsSummary {
			return PermissionsSummary{ScreenRecording: true, Accessibility: true}
		},
		DisplaysFn: func(context.Context) []DisplayInfo {
			return []DisplayInfo{{ID: "main", Name: "Primary", Width: 1920, Height: 1080, Primary: true}}
		},
	})
	srv.meshPairing.lanIPsFn = func() []net.IP { return []net.IP{net.ParseIP("192.168.1.42")} }
	tb.Cleanup(srv.Close)
	return srv
}

func pairPeerForBench(tb testing.TB, srv *Server, h, hostH http.Handler, remoteAddr, deviceName, peerID string) (string, string) {
	tb.Helper()
	// Create invite
	invReq := httptest.NewRequest(http.MethodPost, "/api/mesh/invites", bytes.NewReader([]byte(`{"ttlSeconds":300,"maxUses":1}`)))
	invReq.RemoteAddr = "127.0.0.1:12345"
	invReq.Header.Set("Content-Type", "application/json")
	invRec := httptest.NewRecorder()
	hostH.ServeHTTP(invRec, invReq)
	if invRec.Code != http.StatusCreated {
		tb.Fatalf("create invite status = %d, body = %s", invRec.Code, invRec.Body.String())
	}
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	if err := json.Unmarshal(invRec.Body.Bytes(), &invResp); err != nil {
		tb.Fatalf("unmarshal invite: %v", err)
	}
	u, err := url.Parse(invResp.Invite.URI)
	if err != nil {
		tb.Fatalf("parse invite uri: %v", err)
	}
	enrollToken := u.Query().Get("token")

	// Submit join
	joinBody, _ := json.Marshal(map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      enrollToken,
		"deviceName": deviceName,
		"os":         "ios",
		"arch":       "arm64",
		"peerId":     peerID,
	})
	joinReq := httptest.NewRequest(http.MethodPost, "/api/mesh/join", bytes.NewReader(joinBody))
	joinReq.RemoteAddr = remoteAddr
	joinReq.Header.Set("Content-Type", "application/json")
	joinRec := httptest.NewRecorder()
	h.ServeHTTP(joinRec, joinReq)
	if joinRec.Code != http.StatusAccepted {
		tb.Fatalf("join status = %d, body = %s", joinRec.Code, joinRec.Body.String())
	}
	var pending pendingJoinPayload
	if err := json.Unmarshal(joinRec.Body.Bytes(), &pending); err != nil {
		tb.Fatalf("unmarshal pending: %v", err)
	}

	// Host approve
	appReq := httptest.NewRequest(http.MethodPost, "/api/mesh/join-requests/"+pending.RequestID+"/approve", nil)
	appReq.RemoteAddr = "127.0.0.1:12345"
	appRec := httptest.NewRecorder()
	hostH.ServeHTTP(appRec, appReq)
	if appRec.Code != http.StatusOK {
		tb.Fatalf("approve status = %d, body = %s", appRec.Code, appRec.Body.String())
	}
	var appResp struct {
		Peer MeshPeer `json:"peer"`
	}
	if err := json.Unmarshal(appRec.Body.Bytes(), &appResp); err != nil {
		tb.Fatalf("unmarshal approve: %v", err)
	}

	// Client poll to claim bootstrap
	pollReq := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/"+pending.RequestID, nil)
	pollReq.RemoteAddr = remoteAddr
	pollReq.Header.Set(joinPollNonceHeader, pending.PollNonce)
	pollRec := httptest.NewRecorder()
	h.ServeHTTP(pollRec, pollReq)
	if pollRec.Code != http.StatusOK {
		tb.Fatalf("poll status = %d, body = %s", pollRec.Code, pollRec.Body.String())
	}
	var pollResp struct {
		Status    string        `json:"status"`
		Bootstrap MeshBootstrap `json:"bootstrap"`
	}
	if err := json.Unmarshal(pollRec.Body.Bytes(), &pollResp); err != nil {
		tb.Fatalf("unmarshal poll: %v", err)
	}
	if pollResp.Status != "approved" || pollResp.Bootstrap.SessionToken == "" {
		tb.Fatalf("unexpected poll response: %+v", pollResp)
	}
	return appResp.Peer.ID, pollResp.Bootstrap.SessionToken
}

type benchStatusWriter struct {
	hdr    http.Header
	status int
}

func (w *benchStatusWriter) Header() http.Header         { return w.hdr }
func (w *benchStatusWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *benchStatusWriter) WriteHeader(code int)        { w.status = code }

// BenchmarkAuthMiddleware_PeerToken_Parallel measures the hot-path peer token
// authentication middleware under parallel load with 64 paired peers.
func BenchmarkAuthMiddleware_PeerToken_Parallel(b *testing.B) {
	srv := newPerfBenchServer(b, "")
	h := srv.Handler()
	hostH := hostTestHandler(srv)

	const numPeers = 64
	reqs := make([]*http.Request, numPeers)
	for i := 0; i < numPeers; i++ {
		addr := fmt.Sprintf("10.0.%d.%d:50000", (i/200)+1, (i%200)+1)
		_, tok := pairPeerForBench(b, srv, h, hostH, addr, fmt.Sprintf("Device-%d", i), fmt.Sprintf("peer_bench_%d", i))
		req := httptest.NewRequest(http.MethodGet, "/api/desktop/displays", nil)
		req.RemoteAddr = "10.0.99.99:54321"
		req.Header.Set("Authorization", "Bearer "+tok)
		reqs[i] = req
	}

	noop := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	authHandler := srv.authMiddleware(noop)

	var idx atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		w := &benchStatusWriter{hdr: make(http.Header)}
		for pb.Next() {
			i := idx.Add(1) % numPeers
			w.status = 0
			authHandler.ServeHTTP(w, reqs[i])
			if w.status != http.StatusOK {
				b.Fatalf("authMiddleware status = %d, want 200", w.status)
			}
		}
	})
}

// BenchmarkPairingApprovalToClientReady_Latency measures end-to-end latency from
// Host clicking Approve to the mobile client receiving the MeshBootstrap token.
// Clients send `?wait=1` (long-poll) with a fallback poll interval of 50ms when
// the server returns `pending` immediately (real mobile clients use 1000ms).
func BenchmarkPairingApprovalToClientReady_Latency(b *testing.B) {
	srv := newPerfBenchServer(b, b.TempDir())
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	const fallbackPollTick = 50 * time.Millisecond

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		// 1. Host creates invite
		invReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/mesh/invites", bytes.NewReader([]byte(`{"ttlSeconds":300,"maxUses":1}`)))
		invReq.Header.Set("Content-Type", "application/json")
		invReq.Header.Set(localTokenHeaderName, srv.LocalSessionToken())
		invRespHTTP, err := client.Do(invReq)
		if err != nil {
			b.Fatalf("create invite: %v", err)
		}
		var invResp struct {
			Invite MeshInvite `json:"invite"`
		}
		_ = json.NewDecoder(invRespHTTP.Body).Decode(&invResp)
		invRespHTTP.Body.Close()
		u, _ := url.Parse(invResp.Invite.URI)
		enrollToken := u.Query().Get("token")

		// 2. Client joins (using unique synthetic peerId; reset peers & rate limiter bucket for steady-state latency)
		srv.meshPairing.mu.Lock()
		clear(srv.meshPairing.peers)
		clear(srv.meshPairing.peerIDs)
		clear(srv.meshPairing.pendingJoins)
		srv.meshPairing.rebuildTokenIndexLocked()
		srv.meshPairing.mu.Unlock()
		srv.meshPairing.resetRateLimitForBench()

		joinBody, _ := json.Marshal(map[string]any{
			"inviteId":   invResp.Invite.ID,
			"token":      enrollToken,
			"deviceName": "iPhone Latency Bench",
			"os":         "ios",
			"arch":       "arm64",
			"peerId":     fmt.Sprintf("lat_peer_%d", i),
		})

		joinRespHTTP, err := client.Post(ts.URL+"/api/mesh/join", "application/json", bytes.NewReader(joinBody))
		if err != nil || joinRespHTTP.StatusCode != http.StatusAccepted {
			b.Fatalf("join failed: err=%v status=%v", err, joinRespHTTP)
		}
		var pending pendingJoinPayload
		_ = json.NewDecoder(joinRespHTTP.Body).Decode(&pending)
		joinRespHTTP.Body.Close()

		// 3. Start client waiter goroutine (with ?wait=1)
		doneCh := make(chan error, 1)
		startedCh := make(chan struct{})
		go func() {
			close(startedCh)
			pollURL := ts.URL + "/api/mesh/join-requests/" + pending.RequestID + "?wait=1"
			for {
				req, _ := http.NewRequest(http.MethodGet, pollURL, nil)
				req.Header.Set(joinPollNonceHeader, pending.PollNonce)
				resp, reqErr := client.Do(req)
				if reqErr != nil {
					doneCh <- reqErr
					return
				}
				var pr struct {
					Status    string         `json:"status"`
					Bootstrap *MeshBootstrap `json:"bootstrap"`
				}
				_ = json.NewDecoder(resp.Body).Decode(&pr)
				resp.Body.Close()
				if pr.Status == "approved" && pr.Bootstrap != nil && pr.Bootstrap.SessionToken != "" {
					doneCh <- nil
					return
				}
				if pr.Status != "pending" {
					doneCh <- fmt.Errorf("unexpected status %q", pr.Status)
					return
				}
				time.Sleep(fallbackPollTick)
			}
		}()
		<-startedCh
		// Give the client request a brief moment to reach the server handler before timing Host Approve -> Client Ready.
		time.Sleep(300 * time.Microsecond)

		// 4. Measure: Host Approve -> Client receives bootstrap
		b.StartTimer()
		appReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/mesh/join-requests/"+pending.RequestID+"/approve", nil)
		appReq.Header.Set(localTokenHeaderName, srv.LocalSessionToken())
		appRespHTTP, err := client.Do(appReq)
		if err != nil || appRespHTTP.StatusCode != http.StatusOK {
			b.Fatalf("approve failed: err=%v status=%v", err, appRespHTTP)
		}
		appRespHTTP.Body.Close()

		if err := <-doneCh; err != nil {
			b.Fatalf("client waiter failed: %v", err)
		}
		b.StopTimer()
	}
}

// BenchmarkMeshJoinAndApprove_Throughput measures the full pairing lifecycle
// (invite create -> join -> approve -> mint token -> persist -> claim bootstrap)
// in both serial and parallel modes.
func BenchmarkMeshJoinAndApprove_Throughput(b *testing.B) {
	b.Run("Serial", func(b *testing.B) {
		srv := newPerfBenchServer(b, b.TempDir())
		h := srv.Handler()
		hostH := hostTestHandler(srv)

		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if i > 0 && i%32 == 0 {
				b.StopTimer()
				srv.meshPairing.mu.Lock()
				clear(srv.meshPairing.peers)
				clear(srv.meshPairing.peerIDs)
				clear(srv.meshPairing.pendingJoins)
				srv.meshPairing.rebuildTokenIndexLocked()
				srv.meshPairing.mu.Unlock()
				b.StartTimer()
			}
			addr := fmt.Sprintf("10.%d.%d.%d:50000", (i/60000)%250+1, (i/250)%250+1, (i%250)+1)
			_, _ = pairPeerForBench(b, srv, h, hostH, addr, "Serial Phone", fmt.Sprintf("serial_peer_%d", i))
		}
		b.StopTimer()
		_ = srv.FlushPeers()
	})

	b.Run("Parallel", func(b *testing.B) {
		srv := newPerfBenchServer(b, b.TempDir())
		h := srv.Handler()
		hostH := hostTestHandler(srv)

		var seq atomic.Uint64
		b.ReportAllocs()
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				n := int(seq.Add(1))
				if n%64 == 0 {
					srv.meshPairing.mu.Lock()
					if len(srv.meshPairing.peers) > 64 {
						clear(srv.meshPairing.peers)
						clear(srv.meshPairing.peerIDs)
						srv.meshPairing.rebuildTokenIndexLocked()
					}
					srv.meshPairing.mu.Unlock()
				}
				addr := fmt.Sprintf("10.%d.%d.%d:50000", (n/60000)%250+1, (n/250)%250+1, (n%250)+1)
				_, _ = pairPeerForBench(b, srv, h, hostH, addr, "Parallel Phone", fmt.Sprintf("par_peer_%d", n))
			}
		})
		b.StopTimer()
		_ = srv.FlushPeers()
	})
}

// BenchmarkJoinRateLimiter_Parallel hammers the join rate limiter with 64+
// concurrent goroutines across many client IPs.
func BenchmarkJoinRateLimiter_Parallel(b *testing.B) {
	srv := newPerfBenchServer(b, "")
	fixedNow := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	srv.meshPairing.nowFn = func() time.Time { return fixedNow }

	const numIPs = 1024
	ips := make([]string, numIPs)
	for i := 0; i < numIPs; i++ {
		ips[i] = fmt.Sprintf("192.168.%d.%d", (i/250)+1, (i%250)+1)
	}

	var seq atomic.Uint64
	b.SetParallelism(8)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			ip := ips[seq.Add(1)%numIPs]
			_ = srv.meshPairing.checkJoinRateLimit(ip, fixedNow)
		}
	})
}

// BenchmarkSameOriginCheck_Parallel measures the WebSocket & CORS same-origin
// verification hot path under parallel load.
func BenchmarkSameOriginCheck_Parallel(b *testing.B) {
	sameReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.42:7890/ws/desktop/v2", nil)
	sameReq.Host = "192.168.1.42:7890"
	sameReq.Header.Set("Origin", "http://192.168.1.42:7890")

	defaultPortReq := httptest.NewRequest(http.MethodGet, "http://mac-mini.local/ws/desktop/v2", nil)
	defaultPortReq.Host = "mac-mini.local:80"
	defaultPortReq.Header.Set("Origin", "http://mac-mini.local")

	evilReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.42:7890/ws/desktop/v2", nil)
	evilReq.Host = "192.168.1.42:7890"
	evilReq.Header.Set("Origin", "https://evil.example.com")

	nativeReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.42:7890/ws/desktop/v2", nil)
	nativeReq.Host = "192.168.1.42:7890"

	reqs := []*http.Request{sameReq, defaultPortReq, evilReq, nativeReq}
	want := []bool{true, true, false, true}

	var seq atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			idx := seq.Add(1) % 4
			if got := isSameOriginRequest(reqs[idx]); got != want[idx] {
				b.Fatalf("isSameOriginRequest[%d] = %v, want %v", idx, got, want[idx])
			}
		}
	})
}

// TestDesktopPairingAndAuthHighConcurrencyStress drives 64 concurrent goroutines
// through invite creation, join, approval, bootstrap claim, peer authentication,
// live session registration, revocation (verifying immediate context cancel), and
// post-revocation 401 verification under -race.
func TestDesktopPairingAndAuthHighConcurrencyStress(t *testing.T) {
	srv := newPerfBenchServer(t, t.TempDir())
	h := srv.Handler()
	hostH := hostTestHandler(srv)

	const workers = 64
	var wg sync.WaitGroup
	errCh := make(chan error, workers)

	for w := 0; w < workers; w++ {
		w := w
		wg.Add(1)
		go func() {
			defer wg.Done()
			remoteAddr := fmt.Sprintf("10.42.%d.%d:51000", (w/200)+1, (w%200)+1)
			peerIDReq := fmt.Sprintf("stress_peer_%d", w)

			// 1. Create invite
			invReq := httptest.NewRequest(http.MethodPost, "/api/mesh/invites", bytes.NewReader([]byte(`{"ttlSeconds":120,"maxUses":1}`)))
			invReq.RemoteAddr = "127.0.0.1:12345"
			invReq.Header.Set("Content-Type", "application/json")
			invRec := httptest.NewRecorder()
			hostH.ServeHTTP(invRec, invReq)
			if invRec.Code != http.StatusCreated {
				errCh <- fmt.Errorf("worker %d create invite status=%d", w, invRec.Code)
				return
			}
			var invResp struct {
				Invite MeshInvite `json:"invite"`
			}
			if err := json.Unmarshal(invRec.Body.Bytes(), &invResp); err != nil {
				errCh <- fmt.Errorf("worker %d unmarshal invite: %w", w, err)
				return
			}
			u, _ := url.Parse(invResp.Invite.URI)
			enrollToken := u.Query().Get("token")

			// 2. Join
			joinBody, _ := json.Marshal(map[string]any{
				"inviteId":   invResp.Invite.ID,
				"token":      enrollToken,
				"deviceName": fmt.Sprintf("Stress Device %d", w),
				"os":         "ios",
				"arch":       "arm64",
				"peerId":     peerIDReq,
			})
			joinReq := httptest.NewRequest(http.MethodPost, "/api/mesh/join", bytes.NewReader(joinBody))
			joinReq.RemoteAddr = remoteAddr
			joinReq.Header.Set("Content-Type", "application/json")
			joinRec := httptest.NewRecorder()
			h.ServeHTTP(joinRec, joinReq)
			if joinRec.Code != http.StatusAccepted {
				errCh <- fmt.Errorf("worker %d join status=%d body=%s", w, joinRec.Code, joinRec.Body.String())
				return
			}
			var pending pendingJoinPayload
			_ = json.Unmarshal(joinRec.Body.Bytes(), &pending)

			// 3. Approve
			appReq := httptest.NewRequest(http.MethodPost, "/api/mesh/join-requests/"+pending.RequestID+"/approve", nil)
			appReq.RemoteAddr = "127.0.0.1:12345"
			appRec := httptest.NewRecorder()
			hostH.ServeHTTP(appRec, appReq)
			if appRec.Code != http.StatusOK {
				errCh <- fmt.Errorf("worker %d approve status=%d body=%s", w, appRec.Code, appRec.Body.String())
				return
			}
			var appResp struct {
				Peer MeshPeer `json:"peer"`
			}
			_ = json.Unmarshal(appRec.Body.Bytes(), &appResp)

			// 4. Poll & claim bootstrap
			pollReq := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/"+pending.RequestID, nil)
			pollReq.RemoteAddr = remoteAddr
			pollReq.Header.Set(joinPollNonceHeader, pending.PollNonce)
			pollRec := httptest.NewRecorder()
			h.ServeHTTP(pollRec, pollReq)
			if pollRec.Code != http.StatusOK {
				errCh <- fmt.Errorf("worker %d poll status=%d body=%s", w, pollRec.Code, pollRec.Body.String())
				return
			}
			var pollResp struct {
				Status    string        `json:"status"`
				Bootstrap MeshBootstrap `json:"bootstrap"`
			}
			_ = json.Unmarshal(pollRec.Body.Bytes(), &pollResp)
			token := pollResp.Bootstrap.SessionToken
			if pollResp.Status != "approved" || token == "" {
				errCh <- fmt.Errorf("worker %d invalid bootstrap: %+v", w, pollResp)
				return
			}

			// 5. Authenticate repeatedly as paired peer
			for j := 0; j < 5; j++ {
				authReq := httptest.NewRequest(http.MethodGet, "/api/desktop/displays", nil)
				authReq.RemoteAddr = remoteAddr
				authReq.Header.Set("Authorization", "Bearer "+token)
				authRec := httptest.NewRecorder()
				h.ServeHTTP(authRec, authReq)
				if authRec.Code != http.StatusOK {
					errCh <- fmt.Errorf("worker %d auth[%d] status=%d", w, j, authRec.Code)
					return
				}
			}

			// 6. Register live session and revoke peer -> verify immediate session cancellation
			sessCtx, sessCancel := context.WithCancel(context.Background())
			unreg := srv.peerSessions.register(appResp.Peer.ID, sessCancel)
			defer unreg()

			delReq := httptest.NewRequest(http.MethodDelete, "/api/mesh/peers/"+appResp.Peer.ID, nil)
			delReq.RemoteAddr = "127.0.0.1:12345"
			delRec := httptest.NewRecorder()
			hostH.ServeHTTP(delRec, delReq)
			if delRec.Code != http.StatusOK {
				errCh <- fmt.Errorf("worker %d revoke status=%d body=%s", w, delRec.Code, delRec.Body.String())
				return
			}

			select {
			case <-sessCtx.Done():
			case <-time.After(2 * time.Second):
				errCh <- fmt.Errorf("worker %d live session not cancelled upon revocation", w)
				return
			}

			// 7. Revoked token MUST immediately return 401
			postRevokeReq := httptest.NewRequest(http.MethodGet, "/api/desktop/displays", nil)
			postRevokeReq.RemoteAddr = remoteAddr
			postRevokeReq.Header.Set("Authorization", "Bearer "+token)
			postRevokeRec := httptest.NewRecorder()
			h.ServeHTTP(postRevokeRec, postRevokeReq)
			if postRevokeRec.Code != http.StatusUnauthorized {
				errCh <- fmt.Errorf("worker %d post-revoke status=%d, want 401", w, postRevokeRec.Code)
				return
			}
		}()
	}

	wg.Wait()
	close(errCh)
	var errs []string
	for err := range errCh {
		errs = append(errs, err.Error())
	}
	if len(errs) > 0 {
		t.Fatalf("high-concurrency stress failures (%d):\n%s", len(errs), strings.Join(errs, "\n"))
	}
}

// BenchmarkValidateSessionTokenPeer_Parallel isolates the lock-free atomic.Pointer
// SHA-256 token lookup path under parallel load with 64 paired peers.
func BenchmarkValidateSessionTokenPeer_Parallel(b *testing.B) {
	srv := newPerfBenchServer(b, "")
	h := srv.Handler()
	hostH := hostTestHandler(srv)

	const numPeers = 64
	tokens := make([]string, numPeers)
	for i := 0; i < numPeers; i++ {
		addr := fmt.Sprintf("10.0.%d.%d:50000", (i/200)+1, (i%200)+1)
		_, tok := pairPeerForBench(b, srv, h, hostH, addr, fmt.Sprintf("Device-%d", i), fmt.Sprintf("peer_tok_%d", i))
		tokens[i] = tok
	}

	var idx atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			tok := tokens[idx.Add(1)%numPeers]
			if id, ok := srv.meshPairing.validateSessionTokenPeer(tok); !ok || id == "" {
				b.Fatalf("validateSessionTokenPeer failed")
			}
		}
	})
}

func TestJoinRequestLongPollWakeupAndPersistenceFlush(t *testing.T) {
	dataDir := t.TempDir()
	srv := newPerfBenchServer(t, dataDir)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	createAndJoin := func(peerID string) pendingJoinPayload {
		t.Helper()
		invReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/mesh/invites", bytes.NewReader([]byte(`{"ttlSeconds":120,"maxUses":1}`)))
		invReq.Header.Set("Content-Type", "application/json")
		invReq.Header.Set(localTokenHeaderName, srv.LocalSessionToken())
		invRespHTTP, err := client.Do(invReq)
		if err != nil || invRespHTTP.StatusCode != http.StatusCreated {
			t.Fatalf("create invite failed: err=%v resp=%v", err, invRespHTTP)
		}
		var invResp struct {
			Invite MeshInvite `json:"invite"`
		}
		_ = json.NewDecoder(invRespHTTP.Body).Decode(&invResp)
		invRespHTTP.Body.Close()
		u, _ := url.Parse(invResp.Invite.URI)

		joinBody, _ := json.Marshal(map[string]any{
			"inviteId":   invResp.Invite.ID,
			"token":      u.Query().Get("token"),
			"deviceName": "LongPoll Phone",
			"os":         "ios",
			"arch":       "arm64",
			"peerId":     peerID,
		})
		joinRespHTTP, err := client.Post(ts.URL+"/api/mesh/join", "application/json", bytes.NewReader(joinBody))
		if err != nil || joinRespHTTP.StatusCode != http.StatusAccepted {
			t.Fatalf("join failed: err=%v resp=%v", err, joinRespHTTP)
		}
		var pending pendingJoinPayload
		_ = json.NewDecoder(joinRespHTTP.Body).Decode(&pending)
		joinRespHTTP.Body.Close()
		return pending
	}

	// 1. Default non-wait poll returns pending immediately (backward compatibility).
	p1 := createAndJoin("lp_peer_approve")
	immReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/mesh/join-requests/"+p1.RequestID, nil)
	immReq.Header.Set(joinPollNonceHeader, p1.PollNonce)
	immResp, err := client.Do(immReq)
	if err != nil || immResp.StatusCode != http.StatusOK {
		t.Fatalf("immediate poll failed: err=%v resp=%v", err, immResp)
	}
	var immBody struct {
		Status string `json:"status"`
	}
	_ = json.NewDecoder(immResp.Body).Decode(&immBody)
	immResp.Body.Close()
	if immBody.Status != "pending" {
		t.Fatalf("immediate poll status = %q, want pending", immBody.Status)
	}

	// 2. ?wait=1 wakes up immediately when Host approves.
	type pollResult struct {
		status    string
		bootstrap *MeshBootstrap
		err       error
	}
	waitCh := make(chan pollResult, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/mesh/join-requests/"+p1.RequestID+"?wait=1", nil)
		req.Header.Set(joinPollNonceHeader, p1.PollNonce)
		resp, reqErr := client.Do(req)
		if reqErr != nil {
			waitCh <- pollResult{err: reqErr}
			return
		}
		defer resp.Body.Close()
		var pr struct {
			Status    string         `json:"status"`
			Bootstrap *MeshBootstrap `json:"bootstrap"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&pr)
		waitCh <- pollResult{status: pr.Status, bootstrap: pr.Bootstrap}
	}()

	start := time.Now()
	appReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/mesh/join-requests/"+p1.RequestID+"/approve", nil)
	appReq.Header.Set(localTokenHeaderName, srv.LocalSessionToken())
	appResp, err := client.Do(appReq)
	if err != nil || appResp.StatusCode != http.StatusOK {
		t.Fatalf("approve failed: err=%v resp=%v", err, appResp)
	}
	appResp.Body.Close()

	select {
	case res := <-waitCh:
		if res.err != nil {
			t.Fatalf("long-poll approve err: %v", res.err)
		}
		if res.status != "approved" || res.bootstrap == nil || res.bootstrap.SessionToken == "" {
			t.Fatalf("unexpected long-poll approve result: %+v", res)
		}
		if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
			t.Fatalf("long-poll approve wakeup too slow: %v", elapsed)
		}
		// Verify FlushPeers persists cleanly and reloads into a fresh server with valid atomic token index.
		if err := srv.FlushPeers(); err != nil {
			t.Fatalf("FlushPeers: %v", err)
		}
		reloaded := newPerfBenchServer(t, dataDir)
		if _, ok := reloaded.meshPairing.validateSessionTokenPeer(res.bootstrap.SessionToken); !ok {
			t.Fatalf("reloaded server failed to authenticate flushed peer token")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("long-poll approve timed out")
	}

	// 3. ?wait=1 wakes up immediately when Host rejects.
	p2 := createAndJoin("lp_peer_reject")
	rejWaitCh := make(chan pollResult, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/mesh/join-requests/"+p2.RequestID+"?wait=1", nil)
		req.Header.Set(joinPollNonceHeader, p2.PollNonce)
		resp, reqErr := client.Do(req)
		if reqErr != nil {
			rejWaitCh <- pollResult{err: reqErr}
			return
		}
		defer resp.Body.Close()
		var pr struct {
			Status string `json:"status"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&pr)
		rejWaitCh <- pollResult{status: pr.Status}
	}()

	rejReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/mesh/join-requests/"+p2.RequestID+"/reject", nil)
	rejReq.Header.Set(localTokenHeaderName, srv.LocalSessionToken())
	rejResp, err := client.Do(rejReq)
	if err != nil || rejResp.StatusCode != http.StatusOK {
		t.Fatalf("reject failed: err=%v resp=%v", err, rejResp)
	}
	rejResp.Body.Close()

	select {
	case res := <-rejWaitCh:
		if res.err != nil || res.status != "rejected" {
			t.Fatalf("unexpected long-poll reject result: %+v", res)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("long-poll reject timed out")
	}

	// 4. ?wait=1 honors client context cancellation cleanly.
	p3 := createAndJoin("lp_peer_cancel")
	ctx, cancel := context.WithCancel(context.Background())
	cancelDone := make(chan error, 1)
	go func() {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/mesh/join-requests/"+p3.RequestID+"?wait=1", nil)
		req.Header.Set(joinPollNonceHeader, p3.PollNonce)
		resp, reqErr := client.Do(req)
		if resp != nil {
			resp.Body.Close()
		}
		cancelDone <- reqErr
	}()
	cancel()
	select {
	case err := <-cancelDone:
		if err == nil {
			t.Fatalf("expected context cancellation error")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("long-poll context cancel timed out")
	}
}
