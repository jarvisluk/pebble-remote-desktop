package server

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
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
