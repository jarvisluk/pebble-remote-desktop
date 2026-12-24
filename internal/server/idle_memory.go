package server

import (
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
)

const (
	defaultIdleGCPercent       = 50
	defaultIdleMemoryLimitByte = 192 << 20 // 192 MiB soft ceiling for idle/sidecar daemon

	defaultPostStreamTrimDelay = 15 * time.Second
	defaultIdleSweepInterval   = 60 * time.Second
	defaultOSMemoryTrimGap     = 10 * time.Second
)

// MemoryTuningResult describes the Go runtime GC/memory-limit configuration applied at startup.
type MemoryTuningResult struct {
	AppliedGCPercent   bool
	GCPercent          int
	AppliedMemoryLimit bool
	MemoryLimitBytes   int64
}

// ConfigureDefaultMemoryTuning configures conservative background-daemon Go GC
// defaults (GOGC=50, GOMEMLIMIT=192MiB) unless the caller explicitly set GOGC
// or GOMEMLIMIT in the environment.
func ConfigureDefaultMemoryTuning() MemoryTuningResult {
	return configureMemoryTuning(os.Getenv, debug.SetGCPercent, debug.SetMemoryLimit)
}

func configureMemoryTuning(
	getenv func(string) string,
	setGCPercent func(int) int,
	setMemoryLimit func(int64) int64,
) MemoryTuningResult {
	var res MemoryTuningResult
	if strings.TrimSpace(getenv("GOGC")) == "" {
		setGCPercent(defaultIdleGCPercent)
		res.AppliedGCPercent = true
		res.GCPercent = defaultIdleGCPercent
	}
	if strings.TrimSpace(getenv("GOMEMLIMIT")) == "" {
		setMemoryLimit(defaultIdleMemoryLimitByte)
		res.AppliedMemoryLimit = true
		res.MemoryLimitBytes = defaultIdleMemoryLimitByte
	}
	return res
}

// TrimIdleMemoryStats summarizes caches and OS pages reclaimed during an idle trim pass.
type TrimIdleMemoryStats struct {
	FrameEntriesEvicted      int
	ProxyPermsEvicted        int
	ResponseCachesEvicted    int
	DaemonClientCachesEvict  int
	DesktopEnginePurged      bool
	OSMemoryReclaimed        bool
	SkippedDueToActiveStream bool
}

// TrimIdleMemory evicts expired cached screenshots and response payloads when
// no desktop stream is active, and optionally triggers GC + FreeOSMemory to
// drain sync.Pool frame buffers and return unused heap pages to the OS.
func (s *Server) TrimIdleMemory(forceGC bool) TrimIdleMemoryStats {
	return s.trimIdleMemoryAt(time.Now().UnixNano(), forceGC)
}

func (s *Server) trimIdleMemoryAt(nowNano int64, forceGC bool) TrimIdleMemoryStats {
	var stats TrimIdleMemoryStats
	if s == nil {
		return stats
	}
	if s.activeVideoStreams.Load() > 0 || s.activeStreamsCount.Load() > 0 {
		stats.SkippedDueToActiveStream = true
		return stats
	}

	// 1. Evict expired JPEG frame cache entries (and nil out empty map buckets).
	frameMaxAgeNano := frameErrorFallbackMaxAge.Nanoseconds()
	s.frameCacheMu.Lock()
	if len(s.frameCache) > 0 {
		for k, v := range s.frameCache {
			if v == nil || nowNano >= v.staleUntil || nowNano-v.storedAt >= frameMaxAgeNano {
				delete(s.frameCache, k)
				stats.FrameEntriesEvicted++
			}
		}
		if len(s.frameCache) == 0 {
			s.frameCache = nil
		}
	}
	s.frameCacheMu.Unlock()

	if last := s.lastFrame.Load(); last != nil {
		if last.entry == nil || nowNano >= last.entry.staleUntil || nowNano-last.entry.storedAt >= frameMaxAgeNano {
			if s.lastFrame.CompareAndSwap(last, nil) {
				stats.FrameEntriesEvicted++
			}
		}
	}

	// 2. Evict expired proxy permission cache entries.
	s.proxyPermsMu.Lock()
	if len(s.proxyPermsMap) > 0 {
		for k, v := range s.proxyPermsMap {
			if v == nil || nowNano >= v.expiresAt {
				delete(s.proxyPermsMap, k)
				stats.ProxyPermsEvicted++
			}
		}
		if len(s.proxyPermsMap) == 0 {
			s.proxyPermsMap = nil
		}
	}
	s.proxyPermsMu.Unlock()
	if last := s.proxyPermsLast.Load(); last != nil && nowNano >= last.expiresAt {
		if s.proxyPermsLast.CompareAndSwap(last, nil) {
			stats.ProxyPermsEvicted++
		}
	}

	// 3. Evict expired pre-encoded atomic JSON response caches.
	if snap := s.localPermsCache.Load(); snap != nil && nowNano >= snap.expiresAt {
		if s.localPermsCache.CompareAndSwap(snap, nil) {
			stats.ResponseCachesEvicted++
		}
	}
	if snap := s.displaysCache.Load(); snap != nil && nowNano >= snap.expiresAt {
		if s.displaysCache.CompareAndSwap(snap, nil) {
			stats.ResponseCachesEvicted++
		}
	}
	if snap := s.infoCache.Load(); snap != nil && nowNano >= snap.expiresAt {
		if s.infoCache.CompareAndSwap(snap, nil) {
			stats.ResponseCachesEvicted++
		}
	}
	if snap := s.bootstrapCache.Load(); snap != nil && nowNano >= snap.staleUntil {
		if s.bootstrapCache.CompareAndSwap(snap, nil) {
			stats.ResponseCachesEvicted++
		}
	}
	if snap := s.peersRespCache.Load(); snap != nil && nowNano >= snap.expiresAt {
		if s.peersRespCache.CompareAndSwap(snap, nil) {
			stats.ResponseCachesEvicted++
		}
	}
	if snap := s.invitesRespCache.Load(); snap != nil && nowNano >= snap.expiresAt {
		if s.invitesRespCache.CompareAndSwap(snap, nil) {
			stats.ResponseCachesEvicted++
		}
	}
	if snap := s.vaultItemsCache.Load(); snap != nil && nowNano >= snap.expiresAt {
		if s.vaultItemsCache.CompareAndSwap(snap, nil) {
			stats.ResponseCachesEvicted++
		}
	}
	if snap := s.vaultStatusCache.Load(); snap != nil && nowNano >= snap.expiresAt {
		if s.vaultStatusCache.CompareAndSwap(snap, nil) {
			stats.ResponseCachesEvicted++
		}
	}
	if snap := s.diagnosticsCache.Load(); snap != nil && nowNano >= snap.expiresAt {
		if s.diagnosticsCache.CompareAndSwap(snap, nil) {
			stats.ResponseCachesEvicted++
		}
	}

	// 4. Prune expired linked Pebble host-daemon client caches (e.g. proxied JPEG frames).
	if s.pebbleClient != nil {
		stats.DaemonClientCachesEvict = s.pebbleClient.PruneExpiredCachesAt(nowNano)
	}

	// 5. Evict expired capture frame caches and cold stream snapshots inside pebble-kit desktop.Engine.
	if s.desktop != nil {
		s.desktop.PurgeIdleCaches()
		stats.DesktopEnginePurged = true
	}

	// 6. Reclaim Go sync.Pool frame buffers and return unused pages to the OS when idle.
	evictedTotal := stats.FrameEntriesEvicted + stats.ProxyPermsEvicted + stats.ResponseCachesEvicted + stats.DaemonClientCachesEvict
	if !forceGC && evictedTotal == 0 {
		return stats
	}
	minGap := s.idleOSMemoryTrimGap
	if minGap <= 0 {
		minGap = defaultOSMemoryTrimGap
	}
	prevTrim := s.lastIdleOSMemoryTrimNs.Load()
	if !forceGC && prevTrim > 0 && nowNano-prevTrim < minGap.Nanoseconds() {
		return stats
	}
	if s.activeVideoStreams.Load() > 0 || s.activeStreamsCount.Load() > 0 {
		return stats
	}
	s.lastIdleOSMemoryTrimNs.Store(nowNano)
	if s.freeOSMemoryFn != nil {
		s.freeOSMemoryFn()
	} else {
		// Two GC passes evacuate Go's sync.Pool victim cache (including up to 4 MiB
		// video/proxy frame buffers) before FreeOSMemory returns spans to the OS.
		runtime.GC()
		runtime.GC()
		debug.FreeOSMemory()
	}
	stats.OSMemoryReclaimed = true
	return stats
}

func (s *Server) cancelIdleMemoryTrim() {
	if s == nil {
		return
	}
	s.idleTrimMu.Lock()
	if s.idleTrimTimer != nil {
		s.idleTrimTimer.Stop()
		s.idleTrimTimer = nil
	}
	s.idleTrimMu.Unlock()
}

func (s *Server) closeIdleMemoryTrim() {
	if s == nil {
		return
	}
	s.idleTrimMu.Lock()
	s.idleTrimClosed = true
	if s.idleTrimTimer != nil {
		s.idleTrimTimer.Stop()
		s.idleTrimTimer = nil
	}
	s.idleTrimMu.Unlock()
}

func (s *Server) schedulePostStreamIdleTrim() {
	if s == nil {
		return
	}
	delay := s.postStreamTrimDelay
	if delay <= 0 {
		delay = defaultPostStreamTrimDelay
	}
	s.idleTrimMu.Lock()
	if s.idleTrimClosed {
		s.idleTrimMu.Unlock()
		return
	}
	if s.idleTrimTimer != nil {
		s.idleTrimTimer.Stop()
	}
	s.idleTrimTimer = time.AfterFunc(delay, func() {
		if !s.trackBG() {
			return
		}
		defer s.bgWG.Done()
		s.idleTrimMu.Lock()
		s.idleTrimTimer = nil
		s.idleTrimMu.Unlock()
		s.TrimIdleMemory(true)
	})
	s.idleTrimMu.Unlock()
}

func (s *Server) startIdleMemorySweeper() {
	if s == nil || !s.trackBG() {
		return
	}
	interval := s.idleSweepInterval
	if interval <= 0 {
		interval = defaultIdleSweepInterval
	}
	go func() {
		defer s.bgWG.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-s.closeCtx.Done():
				return
			case <-ticker.C:
				if s.activeStreamsCount.Load() == 0 {
					s.TrimIdleMemory(false)
				}
			}
		}
	}()
}
