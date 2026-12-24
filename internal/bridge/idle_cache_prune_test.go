package bridge

import (
	"testing"
	"time"
)

func TestPebbleDaemonClientPruneExpiredCaches(t *testing.T) {
	c := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: "http://127.0.0.1:3789"})
	now := time.Now().UnixNano()
	past := now - int64(time.Minute)
	future := now + int64(time.Minute)

	expiredKey := daemonFrameKey{target: "peer-old", maxWidth: 1280, quality: 70}
	freshKey := daemonFrameKey{target: "peer-fresh", maxWidth: 1280, quality: 70}
	c.frameMu.Lock()
	c.frameCache = map[daemonFrameKey]cachedDaemonFrame{
		expiredKey: {jpeg: make([]byte, 64<<10), expiresAt: past, staleUntil: past},
		freshKey:   {jpeg: make([]byte, 16<<10), expiresAt: future, staleUntil: future},
	}
	c.frameMu.Unlock()
	c.lastFrame.Store(&lastDaemonFrameEntry{
		key:   expiredKey,
		entry: cachedDaemonFrame{jpeg: make([]byte, 32<<10), expiresAt: past, staleUntil: past},
	})
	c.peersCache.Store(&cachedPeersEntry{expiresAt: past, staleUntil: past})
	c.vaultStatusCache.Store(&cachedVaultStatusEntry{expiresAt: past, staleUntil: past})
	c.pingCache.Store(&cachedPingEntry{expiresAt: past, staleUntil: past})

	evicted := c.PruneExpiredCachesAt(now)
	if evicted < 5 {
		t.Fatalf("expected at least 5 evicted cache entries, got %d", evicted)
	}
	c.frameMu.RLock()
	if len(c.frameCache) != 1 {
		c.frameMu.RUnlock()
		t.Fatalf("expected fresh frame entry to remain, got len=%d", len(c.frameCache))
	}
	c.frameMu.RUnlock()
	if c.lastFrame.Load() != nil {
		t.Fatal("expected expired lastFrame to be cleared")
	}
	if c.peersCache.Load() != nil || c.vaultStatusCache.Load() != nil || c.pingCache.Load() != nil {
		t.Fatal("expected expired metadata caches to be cleared")
	}

	// Once all frame entries expire, the map itself should be released (nil).
	evicted2 := c.PruneExpiredCachesAt(future + int64(time.Second))
	if evicted2 != 1 {
		t.Fatalf("expected 1 evicted frame entry on second pass, got %d", evicted2)
	}
	c.frameMu.RLock()
	isNil := c.frameCache == nil
	c.frameMu.RUnlock()
	if !isNil {
		t.Fatal("expected empty frameCache map to be reset to nil for GC reclamation")
	}
}
