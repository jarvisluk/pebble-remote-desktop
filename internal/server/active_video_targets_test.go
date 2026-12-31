package server

import (
	"context"
	"sync"
	"testing"
)

func TestActiveVideoTargetsSnapshotLifecycle(t *testing.T) {
	s := New(Config{Version: "test"})
	defer s.Close()

	if s.hasActiveVideoStreamForTarget("local") {
		t.Fatal("expected no active video stream initially")
	}
	if snap := s.snapshotActiveVideoTargets(); snap != nil {
		t.Fatalf("expected nil snapshot initially, got %v", snap)
	}

	_, cancel1 := context.WithCancel(context.Background())
	_, cancel2 := context.WithCancel(context.Background())
	_, cancel3 := context.WithCancel(context.Background())
	_, cancelCtrl := context.WithCancel(context.Background())

	id1 := s.registerActiveStreamForTarget(" local ", "video", cancel1)
	id2 := s.registerActiveStreamForTarget("local", "video", cancel2)
	id3 := s.registerActiveStreamForTarget("peer-a", "video", cancel3)
	idCtrl := s.registerActiveStreamForTarget("peer-b", "control", cancelCtrl)

	if !s.hasActiveVideoStreamForTarget("local") {
		t.Fatal("expected local active")
	}
	if !s.hasActiveVideoStreamForTarget("peer-a") {
		t.Fatal("expected peer-a active")
	}
	if s.hasActiveVideoStreamForTarget("peer-b") {
		t.Fatal("control stream must not mark target as active video")
	}
	if s.hasActiveVideoStreamForTarget("") {
		// empty target normalizes to "local"
		// local IS active, so this should be true
	} else {
		t.Fatal("empty target should normalize to active local target")
	}

	snap := s.snapshotActiveVideoTargets()
	if len(snap) != 2 || !snap["local"] || !snap["peer-a"] {
		t.Fatalf("unexpected snapshot: %v", snap)
	}

	// Unregistering one of two local streams must keep local active.
	s.unregisterActiveStream(id1)
	if !s.hasActiveVideoStreamForTarget("local") {
		t.Fatal("expected local to remain active while second stream exists")
	}

	// Unregistering the last local stream must remove local while keeping peer-a active.
	s.unregisterActiveStream(id2)
	if s.hasActiveVideoStreamForTarget("local") {
		t.Fatal("expected local inactive after last stream unregistered")
	}
	if !s.hasActiveVideoStreamForTarget("peer-a") {
		t.Fatal("expected peer-a to remain active")
	}
	// Earlier snapshot must remain immutable.
	if !snap["local"] {
		t.Fatal("prior snapshot mutated unexpectedly")
	}

	// Unregistering control stream must not affect video snapshot.
	s.unregisterActiveStream(idCtrl)
	if !s.hasActiveVideoStreamForTarget("peer-a") {
		t.Fatal("expected peer-a to remain active after control unregister")
	}

	// Unregistering last video stream clears snapshot.
	s.unregisterActiveStream(id3)
	if s.hasActiveVideoStreamForTarget("peer-a") {
		t.Fatal("expected peer-a inactive after unregister")
	}
	if snapAfter := s.snapshotActiveVideoTargets(); snapAfter != nil {
		t.Fatalf("expected nil snapshot after all video streams closed, got %v", snapAfter)
	}

	// disconnectActiveStreams clears snapshot cleanly.
	_, cancel4 := context.WithCancel(context.Background())
	s.registerActiveStreamForTarget("peer-c", "video", cancel4)
	if !s.hasActiveVideoStreamForTarget("peer-c") {
		t.Fatal("expected peer-c active")
	}
	if n := s.disconnectActiveStreams(); n != 1 {
		t.Fatalf("expected 1 disconnected stream, got %d", n)
	}
	if s.hasActiveVideoStreamForTarget("peer-c") {
		t.Fatal("expected peer-c inactive after disconnectActiveStreams")
	}
	if snapAfter := s.snapshotActiveVideoTargets(); snapAfter != nil {
		t.Fatalf("expected nil snapshot after disconnectActiveStreams, got %v", snapAfter)
	}
}

func TestActiveVideoTargetsSnapshotConcurrentRaceFree(t *testing.T) {
	s := New(Config{Version: "test"})
	defer s.Close()

	var readersWG sync.WaitGroup
	var writersWG sync.WaitGroup
	stop := make(chan struct{})

	for r := 0; r < 4; r++ {
		readersWG.Add(1)
		go func() {
			defer readersWG.Done()
			for {
				select {
				case <-stop:
					return
				default:
					_ = s.hasActiveVideoStreamForTarget("local")
					_ = s.hasActiveVideoStreamForTarget("peer-1")
					snap := s.snapshotActiveVideoTargets()
					_ = snap["local"]
				}
			}
		}()
	}

	for w := 0; w < 2; w++ {
		writersWG.Add(1)
		target := "local"
		if w == 1 {
			target = "peer-1"
		}
		go func(tgt string) {
			defer writersWG.Done()
			for i := 0; i < 200; i++ {
				id := s.registerActiveStreamForTarget(tgt, "video", func() {})
				s.unregisterActiveStream(id)
			}
		}(target)
	}

	writersWG.Wait()
	close(stop)
	readersWG.Wait()
}
