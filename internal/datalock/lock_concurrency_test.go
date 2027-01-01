package datalock

import (
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func TestTryAcquire_ConcurrentExclusiveOwnership(t *testing.T) {
	t.Parallel()

	dataDir := filepath.Join(t.TempDir(), "concurrent-lock")
	const workers = 16

	start := make(chan struct{})
	var acquiredCount atomic.Int64
	var lockedErrCount atomic.Int64
	var unexpectedErr atomic.Value

	var mu sync.Mutex
	var held *Lock

	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			<-start
			lock, err := TryAcquire(dataDir, "worker")
			if err == nil {
				acquiredCount.Add(1)
				mu.Lock()
				held = lock
				mu.Unlock()
				return
			}
			if errors.Is(err, ErrLocked) {
				lockedErrCount.Add(1)
				return
			}
			unexpectedErr.Store(err)
		}()
	}
	close(start)
	wg.Wait()

	if err := unexpectedErr.Load(); err != nil {
		t.Fatalf("unexpected acquire error: %v", err)
	}
	if got := acquiredCount.Load(); got != 1 {
		t.Fatalf("acquiredCount = %d, want exactly 1", got)
	}
	if got := lockedErrCount.Load(); got != workers-1 {
		t.Fatalf("lockedErrCount = %d, want %d", got, workers-1)
	}
	if held == nil {
		t.Fatal("expected winning lock handle")
	}
	if err := held.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if IsLocked(dataDir) {
		t.Fatal("expected dataDir unlocked after Close()")
	}

	next, err := TryAcquire(dataDir, "successor")
	if err != nil {
		t.Fatalf("successor TryAcquire() error = %v", err)
	}
	defer func() { _ = next.Close() }()
}
