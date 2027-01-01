package server

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

// TestServerClose_StopsAndFlushesMeshPeerPersistTimer guards 49a64bce:
// ensures Server.Close cancels any pending debounce timer, blocks subsequent async
// schedules, synchronously flushes dirty peer state to disk, and leaks no goroutines.
func TestServerClose_StopsAndFlushesMeshPeerPersistTimer(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	srv := New(Config{
		Version:    "1.2.61",
		NodeID:     "close-test-node",
		Hostname:   "close-test.local",
		ListenAddr: "127.0.0.1:0",
		DataDir:    dataDir,
	})
	srv.meshPairing.nowFn = func() time.Time { return now }

	// Seed a peer record directly in memory and schedule a debounced async persist.
	srv.meshPairing.mu.Lock()
	srv.meshPairing.peers["peer-flush-1"] = &MeshPeer{
		ID:         "peer-flush-1",
		PeerID:     "peer-flush-1",
		DeviceName: "Flush-Test-Device",
		HostURL:    "http://192.168.1.99:7890",
		JoinedAt:   now.Format(time.RFC3339),
		LastSeenAt: now.Format(time.RFC3339),
	}
	srv.meshPairing.mu.Unlock()

	srv.meshPairing.schedulePersist()

	srv.meshPairing.persistTimerMu.Lock()
	hasTimerBeforeClose := srv.meshPairing.persistTimer != nil
	srv.meshPairing.persistTimerMu.Unlock()
	if !hasTimerBeforeClose {
		t.Fatal("expected pending persistTimer after schedulePersist()")
	}

	// Graceful close must stop the timer and synchronously flush to disk.
	srv.Close()

	srv.meshPairing.persistTimerMu.Lock()
	closed := srv.meshPairing.persistClosed
	timerAfterClose := srv.meshPairing.persistTimer
	srv.meshPairing.persistTimerMu.Unlock()
	if !closed {
		t.Fatal("expected persistClosed=true after Server.Close()")
	}
	if timerAfterClose != nil {
		t.Fatal("expected persistTimer=nil after Server.Close()")
	}

	peersPath := filepath.Join(dataDir, meshPeersFilename)
	raw, err := os.ReadFile(peersPath)
	if err != nil {
		t.Fatalf("expected persisted %s after Server.Close(): %v", meshPeersFilename, err)
	}
	if len(raw) == 0 || !bytesContains(raw, "Flush-Test-Device") {
		t.Fatalf("persisted file missing peer record: %s", string(raw))
	}

	// Subsequent schedulePersist calls after Close must be ignored (no new timer).
	srv.meshPairing.schedulePersist()
	srv.meshPairing.persistTimerMu.Lock()
	timerAfterLateSchedule := srv.meshPairing.persistTimer
	srv.meshPairing.persistTimerMu.Unlock()
	if timerAfterLateSchedule != nil {
		t.Fatal("expected late schedulePersist() after Close() to not create a timer")
	}
}

func TestMeshPairingStore_ConcurrentSchedulePersistAndCloseNoLeak(t *testing.T) {
	before := runtime.NumGoroutine()

	for round := 0; round < 5; round++ {
		dataDir := t.TempDir()
		st := newMeshPairingStore(dataDir)
		st.mu.Lock()
		st.peers["p1"] = &MeshPeer{
			ID:         "p1",
			PeerID:     "p1",
			DeviceName: "Race-Device",
			HostURL:    "http://192.168.1.50:7890",
		}
		st.mu.Unlock()

		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := 0; j < 25; j++ {
					st.schedulePersist()
				}
			}()
		}
		closeDone := make(chan struct{})
		go func() {
			defer close(closeDone)
			st.Close()
		}()
		wg.Wait()
		<-closeDone

		st.persistTimerMu.Lock()
		if !st.persistClosed || st.persistTimer != nil {
			st.persistTimerMu.Unlock()
			t.Fatalf("round %d: expected persistClosed=true and persistTimer=nil", round)
		}
		st.persistTimerMu.Unlock()
	}

	// Poll briefly for any exiting runtime goroutines without fixed sleep assertions.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= before+2 {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("goroutine leak detected: before=%d after=%d", before, runtime.NumGoroutine())
}

func bytesContains(b []byte, sub string) bool {
	return len(sub) == 0 || (len(b) >= len(sub) && stringIndex(string(b), sub) >= 0)
}

func stringIndex(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
