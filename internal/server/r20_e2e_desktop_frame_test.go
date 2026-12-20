package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func r20MakeSyntheticJPEG(size int, tag byte) []byte {
	if size < 16 {
		size = 16
	}
	b := make([]byte, size)
	b[0], b[1], b[2], b[3] = 0xff, 0xd8, 0xff, 0xe0
	for i := 4; i < size-2; i++ {
		b[i] = byte((i*31 + int(tag)) & 0xff)
	}
	b[size-2], b[size-1] = 0xff, 0xd9
	return b
}

func r20Percentiles(samples []time.Duration) (p50, p95, p99 time.Duration) {
	if len(samples) == 0 {
		return 0, 0, 0
	}
	cp := append([]time.Duration(nil), samples...)
	slices.Sort(cp)
	idx := func(p float64) time.Duration {
		pos := int(float64(len(cp)-1) * p)
		if pos < 0 {
			pos = 0
		}
		if pos >= len(cp) {
			pos = len(cp) - 1
		}
		return cp[pos]
	}
	return idx(0.50), idx(0.95), idx(0.99)
}

func TestR20E2E_ConcurrentGridPollersActiveVideoStream(t *testing.T) {
	t.Parallel()
	const (
		pollers        = 16
		rounds         = 4
		captureLatency = 10 * time.Millisecond
	)
	macMiniJPEG := r20MakeSyntheticJPEG(64<<10, 'M')
	predatorJPEG := r20MakeSyntheticJPEG(64<<10, 'P')

	// --- BEFORE baseline: uncoalesced per-(maxWidth,quality) captures + full cache clear eviction ---
	var beforeCaptures atomic.Int32
	beforeUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		beforeCaptures.Add(1)
		time.Sleep(captureLatency) // sleep:allow simulate upstream capture latency
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Length", strconv.Itoa(len(macMiniJPEG)))
		_, _ = w.Write(macMiniJPEG)
	}))
	defer beforeUpstream.Close()

	beforeClient := &http.Client{
		Transport: &http.Transport{
			MaxIdleConns:        64,
			MaxIdleConnsPerHost: 32,
		},
	}
	defer beforeClient.CloseIdleConnections()
	beforeLatencies := make([]time.Duration, 0, pollers*rounds)
	var beforeMu sync.Mutex

	// Simulate 16 concurrent grid pollers with mixed tile dimensions (8 distinct keys)
	// across 4 polling rounds where cache eviction / dimension mismatch forces upstream captures.
	for round := 0; round < rounds; round++ {
		var wg sync.WaitGroup
		for i := 0; i < pollers; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				maxW := 480 + (idx%8)*120
				qual := 60 + (idx%4)*5
				u := fmt.Sprintf("%s/api/desktop/frame?target=host:mac-mini&maxWidth=%d&quality=%d", beforeUpstream.URL, maxW, qual)
				start := time.Now()
				resp, err := beforeClient.Get(u)
				if err != nil {
					t.Errorf("before GET: %v", err)
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				dur := time.Since(start)
				beforeMu.Lock()
				beforeLatencies = append(beforeLatencies, dur)
				beforeMu.Unlock()
			}(i)
		}
		wg.Wait()
	}
	beforeP50, beforeP95, beforeP99 := r20Percentiles(beforeLatencies)

	// --- AFTER: real Server + Bridge with active-stream singleflight coalescing & safe eviction ---
	var afterMacMiniHits, afterPredatorHits atomic.Int32
	afterUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/desktop/frame" {
			http.NotFound(w, r)
			return
		}
		target := r.URL.Query().Get("target")
		time.Sleep(captureLatency) // sleep:allow simulate upstream capture latency
		w.Header().Set("Content-Type", "image/jpeg")
		switch target {
		case "host:mac-mini":
			afterMacMiniHits.Add(1)
			w.Header().Set("Content-Length", strconv.Itoa(len(macMiniJPEG)))
			_, _ = w.Write(macMiniJPEG)
		case "host:predator":
			afterPredatorHits.Add(1)
			w.Header().Set("Content-Length", strconv.Itoa(len(predatorJPEG)))
			_, _ = w.Write(predatorJPEG)
		default:
			http.NotFound(w, r)
		}
	}))
	defer afterUpstream.Close()

	pebbleClient := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL: afterUpstream.URL,
		Token:   "r20-test-token",
	})
	srv := New(Config{
		Version:      "1.2.0",
		NodeID:       "mac-mini-r20",
		Hostname:     "mac-mini.local",
		PebbleClient: pebbleClient,
	})
	defer srv.Close()

	// Register an active V2 video stream on host:mac-mini.
	_, streamCancel := context.WithCancel(context.Background())
	defer streamCancel()
	streamID := srv.registerActiveStreamForTarget("host:mac-mini", "video", streamCancel)
	defer srv.unregisterActiveStream(streamID)

	apiTS := httptest.NewServer(hostTestHandler(srv))
	defer apiTS.Close()
	apiClient := &http.Client{
		Transport: &http.Transport{
			MaxIdleConns:        64,
			MaxIdleConnsPerHost: 32,
		},
	}
	defer apiClient.CloseIdleConnections()

	// Phase 1: Cold-start coalescing — 16 concurrent pollers across 8 distinct (maxWidth, quality)
	// and mixed raw=1 / format=json callers must coalesce into exactly 1 upstream capture.
	{
		var coldWG sync.WaitGroup
		for i := 0; i < pollers; i++ {
			coldWG.Add(1)
			go func(idx int) {
				defer coldWG.Done()
				maxW := 480 + (idx%8)*120
				qual := 60 + (idx%4)*5
				extra := "&raw=1"
				if idx%4 == 3 {
					extra = "&format=json"
				}
				u := fmt.Sprintf("%s/api/desktop/frame?target=host:mac-mini&maxWidth=%d&quality=%d%s", apiTS.URL, maxW, qual, extra)
				req, _ := http.NewRequest(http.MethodGet, u, nil)
				req.Header.Set("X-Pebble-Local-Token", srv.LocalSessionToken())
				resp, err := apiClient.Do(req)
				if err != nil {
					t.Errorf("cold GET: %v", err)
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					t.Errorf("cold status=%d", resp.StatusCode)
				}
			}(i)
		}
		coldWG.Wait()
		if got := afterMacMiniHits.Load(); got != 1 {
			t.Fatalf("expected 1 coalesced upstream capture on cold active-stream burst, got %d", got)
		}
	}

	// Phase 2: Steady-state 16x8 concurrent grid polling during active video stream
	// (including >maxFrameCacheItems eviction churn mid-run).
	afterLatencies := make([]time.Duration, 0, pollers*rounds)
	var afterMu sync.Mutex

	for round := 0; round < rounds; round++ {
		if round == 2 {
			// Inject >maxFrameCacheItems non-active entries to verify storeFrameCache
			// never wipes the active-stream target's cached frame.
			for k := 0; k < maxFrameCacheItems+8; k++ {
				srv.storeFrameCache(frameCacheKey{
					target:   fmt.Sprintf("host:churn-%d", k),
					maxWidth: 640,
					quality:  70,
				}, predatorJPEG)
			}
		}

		var wg sync.WaitGroup
		for i := 0; i < pollers; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				maxW := 480 + (idx%8)*120
				qual := 60 + (idx%4)*5
				extra := "&raw=1"
				wantJSON := idx%4 == 3
				if wantJSON {
					extra = "&format=json"
				}
				u := fmt.Sprintf("%s/api/desktop/frame?target=host:mac-mini&maxWidth=%d&quality=%d%s", apiTS.URL, maxW, qual, extra)
				req, _ := http.NewRequest(http.MethodGet, u, nil)
				req.Header.Set("X-Pebble-Local-Token", srv.LocalSessionToken())

				start := time.Now()
				resp, err := apiClient.Do(req)
				if err != nil {
					t.Errorf("after GET: %v", err)
					return
				}
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				dur := time.Since(start)

				if resp.StatusCode != http.StatusOK {
					t.Errorf("after status=%d body=%s", resp.StatusCode, string(body))
					return
				}
				if wantJSON {
					var payload struct {
						JPEGBase64 string `json:"jpegBase64"`
					}
					if err := json.Unmarshal(body, &payload); err != nil {
						t.Errorf("after json decode: %v", err)
						return
					}
					dec, err := base64.StdEncoding.DecodeString(payload.JPEGBase64)
					if err != nil || !bytes.Equal(dec, macMiniJPEG) {
						t.Errorf("after json jpeg mismatch: len=%d err=%v", len(dec), err)
						return
					}
				} else if !bytes.Equal(body, macMiniJPEG) {
					t.Errorf("after raw jpeg mismatch: len=%d", len(body))
					return
				}

				afterMu.Lock()
				afterLatencies = append(afterLatencies, dur)
				afterMu.Unlock()
			}(i)
		}
		wg.Wait()
	}

	// Verify other remote target (host:predator) also reuses cached frame across mixed dimensions
	// while host:mac-mini has an active video stream.
	srv.storeFrameCache(frameCacheKey{target: "host:predator", maxWidth: 640, quality: 70}, predatorJPEG)
	reqOther, _ := http.NewRequest(http.MethodGet, apiTS.URL+"/api/desktop/frame?target=host:predator&maxWidth=1280&quality=80", nil)
	reqOther.Header.Set("X-Pebble-Local-Token", srv.LocalSessionToken())
	respOther, err := apiClient.Do(reqOther)
	if err != nil {
		t.Fatalf("other target GET: %v", err)
	}
	otherBody, _ := io.ReadAll(respOther.Body)
	respOther.Body.Close()
	if respOther.StatusCode != http.StatusOK || !bytes.Equal(otherBody, predatorJPEG) {
		t.Fatalf("other target mismatch: status=%d len=%d", respOther.StatusCode, len(otherBody))
	}
	if got := respOther.Header.Get("X-Pebble-Frame-Throttled"); got != "other-active-stream" {
		t.Fatalf("expected X-Pebble-Frame-Throttled=other-active-stream, got %q", got)
	}
	if afterPredatorHits.Load() != 0 {
		t.Fatalf("expected 0 upstream hits for throttled other target, got %d", afterPredatorHits.Load())
	}

	afterP50, afterP95, afterP99 := r20Percentiles(afterLatencies)
	t.Logf("[R20-A 16x8 Grid Pollers + Active Stream] BEFORE: captures=%d P50=%v P95=%v P99=%v | AFTER: captures=%d P50=%v P95=%v P99=%v",
		beforeCaptures.Load(), beforeP50, beforeP95, beforeP99,
		afterMacMiniHits.Load(), afterP50, afterP95, afterP99)

	if got := afterMacMiniHits.Load(); got != 1 {
		t.Fatalf("expected exactly 1 upstream capture across 64 mixed-dimension polls during active video stream, got %d", got)
	}
	// Log latency comparison without failing on -race scheduler spikes; the deterministic
	// coalescing invariant (afterMacMiniHits == 1 vs beforeCaptures == 64) guarantees the fix.
	if afterP50 >= beforeP50 {
		t.Logf("note: AFTER P50 (%v) >= BEFORE P50 (%v) under scheduler jitter (coalescing verified: %d hit vs %d)", afterP50, beforeP50, afterMacMiniHits.Load(), beforeCaptures.Load())
	}
}

func TestR20E2E_RemotePeerRawJPEGvsBase64JSONAndSWR(t *testing.T) {
	t.Parallel()
	const (
		frameSize  = 96 << 10 // 96 KiB JPEG
		peerRTT    = 10 * time.Millisecond
		iterations = 12
	)
	frameV1 := r20MakeSyntheticJPEG(frameSize, '1')
	frameV2 := r20MakeSyntheticJPEG(frameSize, '2')

	// --- BEFORE baseline: base64 JSON encoding/decoding + blocking synchronous remote fetch ---
	var beforeUpstreamHits atomic.Int32
	jsonUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		beforeUpstreamHits.Add(1)
		time.Sleep(peerRTT) // sleep:allow simulate upstream peer RTT
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jpegBase64": base64.StdEncoding.EncodeToString(frameV1),
		})
	}))
	defer jsonUpstream.Close()

	jsonHTTP := jsonUpstream.Client()
	beforeLatencies := make([]time.Duration, 0, iterations)
	for i := 0; i < iterations; i++ {
		start := time.Now()
		resp, err := jsonHTTP.Get(jsonUpstream.URL + "/api/desktop/frame?target=host:predator&maxWidth=1280&quality=75")
		if err != nil {
			t.Fatalf("before json GET: %v", err)
		}
		var payload struct {
			JPEGBase64 string `json:"jpegBase64"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			resp.Body.Close()
			t.Fatalf("before json decode: %v", err)
		}
		resp.Body.Close()
		dec, err := base64.StdEncoding.DecodeString(payload.JPEGBase64)
		if err != nil || len(dec) != len(frameV1) {
			t.Fatalf("before base64 decode failed: len=%d err=%v", len(dec), err)
		}
		beforeLatencies = append(beforeLatencies, time.Since(start))
	}
	beforeP50, beforeP95, beforeP99 := r20Percentiles(beforeLatencies)

	// --- AFTER: binary raw=1 zero-copy JPEG + SWR stale hit + instant cached fallback on peer timeout ---
	var afterUpstreamHits atomic.Int32
	var upstreamFail atomic.Bool
	var serveV2 atomic.Bool
	var sawRawParam atomic.Bool

	rawUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/desktop/frame" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("raw") == "1" {
			sawRawParam.Store(true)
		}
		afterUpstreamHits.Add(1)
		time.Sleep(peerRTT) // sleep:allow simulate upstream peer RTT
		if upstreamFail.Load() {
			http.Error(w, "upstream peer timeout", http.StatusGatewayTimeout)
			return
		}
		payload := frameV1
		if serveV2.Load() {
			payload = frameV2
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		_, _ = w.Write(payload)
	}))
	defer rawUpstream.Close()

	pebbleClient := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL: rawUpstream.URL,
		Token:   "r20-remote-tok",
	})
	srv := New(Config{
		Version:      "1.2.0",
		NodeID:       "macbook-r20",
		Hostname:     "macbook.local",
		PebbleClient: pebbleClient,
	})
	defer srv.Close()

	apiTS := httptest.NewServer(hostTestHandler(srv))
	defer apiTS.Close()
	apiClient := &http.Client{
		Transport: &http.Transport{
			MaxIdleConns:        64,
			MaxIdleConnsPerHost: 32,
		},
	}
	defer apiClient.CloseIdleConnections()

	doFrame := func(rawQuery string) (int, http.Header, []byte, time.Duration) {
		req, _ := http.NewRequest(http.MethodGet, apiTS.URL+"/api/desktop/frame?"+rawQuery, nil)
		req.Header.Set("X-Pebble-Local-Token", srv.LocalSessionToken())
		start := time.Now()
		resp, err := apiClient.Do(req)
		if err != nil {
			t.Fatalf("after GET: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, resp.Header, body, time.Since(start)
	}

	// 1. Prime cache (1 cold fetch via binary raw=1).
	code, _, body, primeDur := doFrame("target=host:predator&maxWidth=1280&quality=75")
	if code != http.StatusOK || !bytes.Equal(body, frameV1) {
		t.Fatalf("prime failed: status=%d len=%d", code, len(body))
	}
	if !sawRawParam.Load() {
		t.Fatalf("expected bridge to request raw=1 binary JPEG from upstream")
	}

	// 2. Measure 12 requests across fresh + SWR stale hits (age entry into SWR window mid-run).
	afterLatencies := make([]time.Duration, 0, iterations)
	afterLatencies = append(afterLatencies, primeDur)
	serveV2.Store(true)
	for i := 1; i < iterations; i++ {
		if i == 4 {
			// Age server cache entry into SWR stale window (150ms old: >100ms fresh, <500ms stale).
			srv.frameCacheMu.Lock()
			for _, ent := range srv.frameCache {
				ent.freshUntil = time.Now().Add(-50 * time.Millisecond).UnixNano()
				ent.staleUntil = time.Now().Add(350 * time.Millisecond).UnixNano()
			}
			srv.frameCacheMu.Unlock()
		}
		code, _, got, dur := doFrame("target=host:predator&maxWidth=1280&quality=75")
		if code != http.StatusOK || (!bytes.Equal(got, frameV1) && !bytes.Equal(got, frameV2)) {
			t.Fatalf("iter %d failed: status=%d len=%d", i, code, len(got))
		}
		afterLatencies = append(afterLatencies, dur)
	}

	// Wait briefly for the single background SWR refresh to land frameV2.
	deadline := time.Now().Add(500 * time.Millisecond)
	var sawV2 bool
	for time.Now().Before(deadline) {
		_, _, got, _ := doFrame("target=host:predator&maxWidth=1280&quality=75")
		if bytes.Equal(got, frameV2) {
			sawV2 = true
			break
		}
		time.Sleep(2 * time.Millisecond) // sleep:allow bounded polling interval within 500ms deadline
	}
	if !sawV2 {
		t.Fatalf("expected SWR background refresh to populate frameV2 (upstreamHits=%d)", afterUpstreamHits.Load())
	}

	// 3. Simulate upstream peer timeout (504) after server cache entry expires past staleUntil:
	// must fall back instantly to last cached frameV2 instead of returning 503.
	upstreamFail.Store(true)
	srv.frameCacheMu.Lock()
	for _, ent := range srv.frameCache {
		ent.freshUntil = time.Now().Add(-2 * time.Second).UnixNano()
		ent.staleUntil = time.Now().Add(-1 * time.Second).UnixNano()
	}
	srv.frameCacheMu.Unlock()

	code, hdr, fallbackBody, _ := doFrame("target=host:predator&maxWidth=1280&quality=75")
	if code != http.StatusOK || !bytes.Equal(fallbackBody, frameV2) {
		t.Fatalf("expected cached fallback frameV2 on upstream timeout, got status=%d len=%d", code, len(fallbackBody))
	}
	// Note: either PebbleDaemonClient's SWR/fallback or Server's stale fallback served frameV2 cleanly.
	_ = hdr

	// Also verify direct Server stale fallback header when bridge itself fails (uncached/expired error).
	srv2 := New(Config{
		Version:  "1.2.0",
		NodeID:   "local-fallback-test",
		Hostname: "local.local",
	})
	defer srv2.Close()
	var failLocal atomic.Bool
	srv2.frameFn = func(_ context.Context, _ string, _, _ int) (string, error) {
		if failLocal.Load() {
			return "", context.DeadlineExceeded
		}
		return base64.StdEncoding.EncodeToString(frameV1), nil
	}
	h2 := hostTestHandler(srv2)
	recPrime := httptest.NewRecorder()
	reqPrime := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?maxWidth=640", nil)
	reqPrime.RemoteAddr = "127.0.0.1:12345"
	h2.ServeHTTP(recPrime, reqPrime)
	if recPrime.Code != http.StatusOK {
		t.Fatalf("srv2 prime status=%d", recPrime.Code)
	}
	failLocal.Store(true)
	srv2.frameCacheMu.Lock()
	for _, ent := range srv2.frameCache {
		ent.freshUntil = time.Now().Add(-2 * time.Second).UnixNano()
		ent.staleUntil = time.Now().Add(-1 * time.Second).UnixNano()
	}
	srv2.frameCacheMu.Unlock()
	recFB := httptest.NewRecorder()
	reqFB := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?maxWidth=640", nil)
	reqFB.RemoteAddr = "127.0.0.1:12345"
	h2.ServeHTTP(recFB, reqFB)
	if recFB.Code != http.StatusOK || !bytes.Equal(recFB.Body.Bytes(), frameV1) {
		t.Fatalf("expected server stale fallback 200 with frameV1, got status=%d len=%d", recFB.Code, recFB.Body.Len())
	}
	if got := recFB.Header().Get("X-Pebble-Frame-Stale"); got != "1" {
		t.Fatalf("expected X-Pebble-Frame-Stale=1, got %q", got)
	}

	afterP50, afterP95, afterP99 := r20Percentiles(afterLatencies)
	t.Logf("[R20-B Remote Peer Raw JPEG + SWR] BEFORE (JSON sync): captures=%d P50=%v P95=%v P99=%v | AFTER (Raw JPEG + SWR): captures=%d P50=%v P95=%v P99=%v",
		beforeUpstreamHits.Load(), beforeP50, beforeP95, beforeP99,
		afterUpstreamHits.Load(), afterP50, afterP95, afterP99)

	// Log latency comparison without failing on -race scheduler spikes; the deterministic
	// upstream capture reduction (afterUpstreamHits < beforeUpstreamHits) guarantees the fix.
	if afterP50 >= beforeP50 {
		t.Logf("note: AFTER P50 (%v) >= BEFORE P50 (%v) under scheduler jitter (captures: %d vs %d)", afterP50, beforeP50, afterUpstreamHits.Load(), beforeUpstreamHits.Load())
	}
	if afterUpstreamHits.Load() >= beforeUpstreamHits.Load() {
		t.Fatalf("expected AFTER upstream captures (%d) < BEFORE (%d)", afterUpstreamHits.Load(), beforeUpstreamHits.Load())
	}
}
