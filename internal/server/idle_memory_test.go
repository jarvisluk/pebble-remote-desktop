package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/desktop"
)

func TestConfigureMemoryTuningRespectsEnvOverrides(t *testing.T) {
	var gotGC int
	var gotLimit int64
	gcCalls := 0
	limitCalls := 0

	res := configureMemoryTuning(
		func(string) string { return "" },
		func(v int) int { gcCalls++; gotGC = v; return 100 },
		func(v int64) int64 { limitCalls++; gotLimit = v; return -1 },
	)
	if !res.AppliedGCPercent || gcCalls != 1 || gotGC != defaultIdleGCPercent {
		t.Fatalf("expected default GOGC=%d applied once, got res=%+v calls=%d gc=%d", defaultIdleGCPercent, res, gcCalls, gotGC)
	}
	if !res.AppliedMemoryLimit || limitCalls != 1 || gotLimit != defaultIdleMemoryLimitByte {
		t.Fatalf("expected default GOMEMLIMIT=%d applied once, got res=%+v calls=%d limit=%d", defaultIdleMemoryLimitByte, res, limitCalls, gotLimit)
	}

	gcCalls, limitCalls = 0, 0
	resOverride := configureMemoryTuning(
		func(k string) string {
			if k == "GOGC" {
				return "200"
			}
			if k == "GOMEMLIMIT" {
				return "512MiB"
			}
			return ""
		},
		func(v int) int { gcCalls++; return 100 },
		func(v int64) int64 { limitCalls++; return -1 },
	)
	if resOverride.AppliedGCPercent || resOverride.AppliedMemoryLimit || gcCalls != 0 || limitCalls != 0 {
		t.Fatalf("expected explicit env vars to bypass defaults, got res=%+v gcCalls=%d limitCalls=%d", resOverride, gcCalls, limitCalls)
	}
}

func TestServerTrimIdleMemoryEvictsExpiredCachesAndSkipsActiveStreams(t *testing.T) {
	s := New(Config{
		DataDir: t.TempDir(),
	})
	defer s.Close()

	var freeCalls atomic.Int32
	s.freeOSMemoryFn = func() { freeCalls.Add(1) }

	key := frameCacheKey{target: "local", maxWidth: 1280, quality: 75}
	s.storeFrameCache(key, make([]byte, 128<<10))
	s.infoCache.Store(&cachedInfoPayload{
		jsonBytes: []byte(`{"ok":true}`),
		expiresAt: time.Now().Add(-time.Second).UnixNano(),
	})

	// While a stream is active, TrimIdleMemory must not evict caches or trigger GC.
	_, cancel := context.WithCancel(context.Background())
	sid := s.registerActiveStreamForTarget("local", "video", cancel)
	activeStats := s.trimIdleMemoryAt(time.Now().Add(time.Minute).UnixNano(), true)
	if !activeStats.SkippedDueToActiveStream {
		t.Fatalf("expected TrimIdleMemory to skip while stream active, got %+v", activeStats)
	}
	if freeCalls.Load() != 0 {
		t.Fatalf("expected 0 OS memory trims while active, got %d", freeCalls.Load())
	}

	// Once stream ends, trimming after expiry evicts frame + response caches and calls freeOSMemoryFn.
	s.unregisterActiveStream(sid)
	s.cancelIdleMemoryTrim()
	idleStats := s.trimIdleMemoryAt(time.Now().Add(time.Minute).UnixNano(), false)
	if idleStats.SkippedDueToActiveStream {
		t.Fatalf("expected idle trim to execute, got %+v", idleStats)
	}
	if idleStats.FrameEntriesEvicted < 2 {
		t.Fatalf("expected frameCache + lastFrame evicted, got %+v", idleStats)
	}
	if idleStats.ResponseCachesEvicted < 1 {
		t.Fatalf("expected expired infoCache evicted, got %+v", idleStats)
	}
	if !idleStats.OSMemoryReclaimed || freeCalls.Load() != 1 {
		t.Fatalf("expected OS memory reclaim once, got stats=%+v calls=%d", idleStats, freeCalls.Load())
	}
	s.frameCacheMu.RLock()
	frameCacheNil := s.frameCache == nil
	s.frameCacheMu.RUnlock()
	if !frameCacheNil || s.lastFrame.Load() != nil {
		t.Fatal("expected frameCache and lastFrame to be nil after idle eviction")
	}
}

func TestServerPostStreamIdleTrimRunsAfterLastStreamDisconnects(t *testing.T) {
	s := New(Config{
		DataDir: t.TempDir(),
	})
	defer s.Close()

	s.postStreamTrimDelay = 20 * time.Millisecond
	trimmed := make(chan struct{}, 1)
	s.freeOSMemoryFn = func() {
		select {
		case trimmed <- struct{}{}:
		default:
		}
	}

	_, cancel := context.WithCancel(context.Background())
	sid := s.registerActiveStreamForTarget("local", "video", cancel)
	s.unregisterActiveStream(sid)

	select {
	case <-trimmed:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for post-stream idle memory trim")
	}
}

func TestServerTrimIdleMemoryPurgesDesktopEngineCaches(t *testing.T) {
	s := New(Config{
		DataDir: t.TempDir(),
		Desktop: desktop.NewEngine(),
	})
	defer s.Close()

	var freeCalls atomic.Int32
	s.freeOSMemoryFn = func() { freeCalls.Add(1) }

	// Active stream skips engine cache purge.
	_, cancel := context.WithCancel(context.Background())
	sid := s.registerActiveStreamForTarget("local", "video", cancel)
	activeStats := s.TrimIdleMemory(true)
	if !activeStats.SkippedDueToActiveStream || activeStats.DesktopEnginePurged {
		t.Fatalf("expected active stream to skip engine purge, got %+v", activeStats)
	}

	// Idle periodic sweep purges desktop.Engine caches without forcing gratuitous GC.
	s.unregisterActiveStream(sid)
	s.cancelIdleMemoryTrim()
	sweepStats := s.TrimIdleMemory(false)
	if sweepStats.SkippedDueToActiveStream || !sweepStats.DesktopEnginePurged {
		t.Fatalf("expected idle sweep to purge desktop.Engine caches, got %+v", sweepStats)
	}
	if sweepStats.OSMemoryReclaimed || freeCalls.Load() != 0 {
		t.Fatalf("expected no gratuitous OS memory reclaim on empty periodic sweep, got stats=%+v calls=%d", sweepStats, freeCalls.Load())
	}

	// Forced post-stream/hibernate trim purges desktop.Engine caches and reclaims OS memory.
	forcedStats := s.TrimIdleMemory(true)
	if !forcedStats.DesktopEnginePurged || !forcedStats.OSMemoryReclaimed || freeCalls.Load() != 1 {
		t.Fatalf("expected forced idle trim to purge engine and reclaim OS memory, got stats=%+v calls=%d", forcedStats, freeCalls.Load())
	}

	// Nil desktop engine remains safe and reports DesktopEnginePurged=false.
	sNoDesktop := New(Config{DataDir: t.TempDir()})
	defer sNoDesktop.Close()
	sNoDesktop.freeOSMemoryFn = func() {}
	noDesktopStats := sNoDesktop.TrimIdleMemory(true)
	if noDesktopStats.DesktopEnginePurged {
		t.Fatalf("expected DesktopEnginePurged=false when Desktop is nil, got %+v", noDesktopStats)
	}
}

func TestServerOnPairingRequestCallbackFires(t *testing.T) {
	wakeupCh := make(chan struct{}, 2)
	s := New(Config{
		DataDir: t.TempDir(),
		OnPairingRequest: func() {
			wakeupCh <- struct{}{}
		},
	})
	defer s.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/mesh/lan-join", strings.NewReader(`{"deviceName":"Test Phone","os":"ios","peerId":"peer-test-wakeup"}`))
	req.RemoteAddr = "192.168.1.50:54321"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /api/mesh/lan-join status = %d, want 202 (body=%s)", rec.Code, rec.Body.String())
	}

	select {
	case <-wakeupCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for OnPairingRequest callback on LAN join")
	}

	// Upstream daemon SSE pairing_request must also trigger OnPairingRequest.
	s.handleDaemonSSEEvent("pairing_request", "", []byte(`{"requestId":"req_sse_1"}`))
	select {
	case <-wakeupCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for OnPairingRequest callback on daemon SSE pairing_request")
	}
}
