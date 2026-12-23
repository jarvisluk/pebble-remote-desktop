package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func percentileDuration(samples []time.Duration, p float64) time.Duration {
	if len(samples) == 0 {
		return 0
	}
	cp := make([]time.Duration, len(samples))
	copy(cp, samples)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	idx := int(float64(len(cp)-1) * p)
	return cp[idx]
}

func TestR21E2EBootstrapSWRAndCoherence(t *testing.T) {
	t.Parallel()
	const (
		waves      = 4
		callers    = 16
		probeDelay = 15 * time.Millisecond
	)

	newTestServer := func(permCalls, dispCalls *atomic.Int64) (*Server, *httptest.Server) {
		srv := New(Config{
			Version:     "0.1.0",
			NodeID:      "node_r21_swr",
			Hostname:    "Mac-Mini.local",
			ListenAddr:  "0.0.0.0:7890",
			OwnerAuthFn: allowTestOwnerAuth,
			PermissionsFn: func(context.Context) PermissionsSummary {
				permCalls.Add(1)
				time.Sleep(probeDelay) // sleep:allow simulate slow OS permissions probe
				return PermissionsSummary{Platform: "darwin", Required: true, ScreenRecording: true, Accessibility: true}
			},
			DisplaysFn: func(context.Context) []DisplayInfo {
				dispCalls.Add(1)
				time.Sleep(probeDelay) // sleep:allow simulate slow OS displays probe
				return []DisplayInfo{{ID: "main", Name: "Display 1", Width: 1920, Height: 1080, Primary: true}}
			},
		})
		ts := httptest.NewServer(hostTestHandler(srv))
		return srv, ts
	}

	runWaves := func(t *testing.T, hardTTL bool) (latencies []time.Duration, permCount, dispCount int64) {
		t.Helper()
		var permCalls, dispCalls atomic.Int64
		srv, ts := newTestServer(&permCalls, &dispCalls)
		defer func() {
			ts.Close()
			srv.Close()
		}()

		client := ts.Client()
		reqURL := ts.URL + "/api/bootstrap"

		// Initial warm-up request so the cache is populated before expiry waves.
		warmReq, _ := http.NewRequest(http.MethodGet, reqURL, nil)
		warmReq.Host = "127.0.0.1:7890"
		resp, err := client.Do(warmReq)
		if err != nil {
			t.Fatalf("warmup GET failed: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("warmup status = %d", resp.StatusCode)
		}
		permCalls.Store(0)
		dispCalls.Store(0)

		latencies = make([]time.Duration, 0, waves*callers)
		for w := 0; w < waves; w++ {
			// Expire the fresh TTL window.
			if cur := srv.bootstrapCache.Load(); cur != nil {
				expired := *cur
				expired.expiresAt = time.Now().Add(-time.Second).UnixNano()
				if hardTTL {
					// Simulate pre-SWR hard-TTL behavior (no stale serving window).
					expired.staleUntil = 0
				} else {
					expired.staleUntil = time.Now().Add(bootstrapCacheStaleTTL).UnixNano()
				}
				srv.bootstrapCache.Store(&expired)
			}

			waveLat := make([]time.Duration, callers)
			var wg sync.WaitGroup
			for c := 0; c < callers; c++ {
				wg.Add(1)
				go func(idx int) {
					defer wg.Done()
					start := time.Now()
					req, _ := http.NewRequest(http.MethodGet, reqURL, nil)
					req.Host = "127.0.0.1:7890"
					r, err := client.Do(req)
					if err != nil {
						t.Errorf("GET failed: %v", err)
						return
					}
					r.Body.Close()
					if r.StatusCode != http.StatusOK {
						t.Errorf("status = %d", r.StatusCode)
					}
					waveLat[idx] = time.Since(start)
				}(c)
			}
			wg.Wait()
			latencies = append(latencies, waveLat...)

			// Allow background SWR refresh to settle before the next wave.
			deadline := time.Now().Add(500 * time.Millisecond)
			for srv.bootstrapRefreshing.Load() && time.Now().Before(deadline) {
				time.Sleep(1 * time.Millisecond) // sleep:allow bounded polling interval within 500ms deadline
			}
		}
		return latencies, permCalls.Load(), dispCalls.Load()
	}

	beforeLat, beforePerm, beforeDisp := runWaves(t, true)
	afterLat, afterPerm, afterDisp := runWaves(t, false)

	t.Logf("BEFORE (hard-TTL blocking): n=%d P50=%v P95=%v P99=%v permCalls=%d dispCalls=%d",
		len(beforeLat),
		percentileDuration(beforeLat, 0.50),
		percentileDuration(beforeLat, 0.95),
		percentileDuration(beforeLat, 0.99),
		beforePerm, beforeDisp,
	)
	t.Logf("AFTER  (SWR + singleflight): n=%d P50=%v P95=%v P99=%v permCalls=%d dispCalls=%d",
		len(afterLat),
		percentileDuration(afterLat, 0.50),
		percentileDuration(afterLat, 0.95),
		percentileDuration(afterLat, 0.99),
		afterPerm, afterDisp,
	)

	// Assert median P50 stays bounded and beats hard-TTL blocking when contended, so
	// -race scheduler jitter on busy CI runners does not cause spurious failures while
	// real blocking regressions still fail.
	beforeP50 := percentileDuration(beforeLat, 0.50)
	afterP50 := percentileDuration(afterLat, 0.50)
	const maxSWRP50 = 3 * probeDelay
	if afterP50 >= maxSWRP50 || (afterP50 >= probeDelay && afterP50 >= beforeP50) {
		t.Fatalf("expected SWR P50 < %v (and < hard-TTL P50=%v when >= %v), got %v", maxSWRP50, beforeP50, probeDelay, afterP50)
	}
	if afterPerm > waves || afterDisp > waves {
		t.Fatalf("expected at most %d coalesced refreshes, got perm=%d disp=%d", waves, afterPerm, afterDisp)
	}

	// Verify immediate coherence on settingsVersion and peersVersion bumps.
	var permCalls, dispCalls atomic.Int64
	srv, ts := newTestServer(&permCalls, &dispCalls)
	defer func() {
		ts.Close()
		srv.Close()
	}()
	h := hostTestHandler(srv)

	getBootstrap := func() (HostSettings, int) {
		req := httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
		req.Host = "127.0.0.1:7890"
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("bootstrap status = %d body=%s", rec.Code, rec.Body.String())
		}
		var out struct {
			Settings HostSettings `json:"settings"`
			Peers    []MeshPeer   `json:"peers"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal bootstrap: %v", err)
		}
		return out.Settings, len(out.Peers)
	}

	_, _ = getBootstrap()

	// Patch settings while cached snapshot is still valid / stale.
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/settings", strings.NewReader(`{"defaultFps":30}`))
	patchReq.Host = "127.0.0.1:7890"
	patchReq.RemoteAddr = "127.0.0.1:12345"
	patchReq.Header.Set("Content-Type", "application/json")
	patchRec := httptest.NewRecorder()
	h.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("settings patch status = %d body=%s", patchRec.Code, patchRec.Body.String())
	}
	settings, _ := getBootstrap()
	if settings.DefaultFPS != 30 {
		t.Fatalf("expected immediate settings coherence defaultFps=30, got %d", settings.DefaultFPS)
	}

	// Mutate peersVersion while snapshot is cached and confirm immediate coherence.
	srv.meshPairing.mu.Lock()
	srv.meshPairing.peers["peer_r21"] = &MeshPeer{ID: "peer_r21", DeviceName: "R21 Phone"}
	srv.meshPairing.peersVersion.Add(1)
	srv.meshPairing.mu.Unlock()
	_, peerCount := getBootstrap()
	if peerCount != 1 {
		t.Fatalf("expected immediate peers coherence count=1, got %d", peerCount)
	}
}

func TestR21PrewarmBootstrap(t *testing.T) {
	t.Parallel()
	var permCalls atomic.Int64
	srv := New(Config{
		Version:     "0.1.0",
		NodeID:      "node_r21_prewarm",
		Hostname:    "Mac-Mini.local",
		ListenAddr:  "0.0.0.0:7890",
		OwnerAuthFn: allowTestOwnerAuth,
		PermissionsFn: func(context.Context) PermissionsSummary {
			permCalls.Add(1)
			time.Sleep(15 * time.Millisecond) // sleep:allow simulate slow OS permissions probe
			return PermissionsSummary{Platform: "darwin", Required: true, ScreenRecording: true, Accessibility: true}
		},
		DisplaysFn: func(context.Context) []DisplayInfo {
			return []DisplayInfo{{ID: "main", Name: "Display 1", Width: 1920, Height: 1080, Primary: true}}
		},
	})
	defer srv.Close()

	srv.PrewarmBootstrap()
	deadline := time.Now().Add(500 * time.Millisecond)
	for srv.bootstrapCache.Load() == nil && time.Now().Before(deadline) {
		time.Sleep(1 * time.Millisecond) // sleep:allow bounded polling interval within 500ms deadline
	}
	if srv.bootstrapCache.Load() == nil {
		t.Fatalf("expected PrewarmBootstrap to populate bootstrapCache")
	}

	before := permCalls.Load()
	start := time.Now()
	req := httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
	req.Host = "127.0.0.1:7890"
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()
	hostTestHandler(srv).ServeHTTP(rec, req)
	elapsed := time.Since(start)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap status = %d", rec.Code)
	}
	if permCalls.Load() != before {
		t.Fatalf("expected prewarmed cold-start to hit cache without extra probe (before=%d after=%d)", before, permCalls.Load())
	}
	t.Logf("Prewarmed first cold-start latency: %v (permCalls=%d)", elapsed, permCalls.Load())
}
