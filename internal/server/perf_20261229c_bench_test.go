package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func BenchmarkPerf20261229c_OwnerAuthCachedParallel(b *testing.B) {
	s := New(Config{
		Version: "test",
	})
	defer s.Close()

	const tok = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	s.ownerAuthTokens = map[string]time.Time{
		tok: time.Now().Add(ownerAuthTokenTTL),
	}

	req := httptest.NewRequest(http.MethodGet, "/api/vault/items", nil)
	req.Header.Set(ownerAuthTokenHeader, tok)
	prompt := ownerAuthPrompt{
		Action: ownerAuthActionVaultReveal,
		Reason: "reveal",
	}

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		w := httptest.NewRecorder()
		for pb.Next() {
			if !s.requireHostOwnerAuthPromptCached(w, req, prompt) {
				b.Fatal("expected cached owner auth token to succeed")
			}
		}
	})
}

func BenchmarkPerf20261229c_ActiveVideoStreamLookupParallel(b *testing.B) {
	s := New(Config{
		Version: "test",
	})
	defer s.Close()

	id := s.registerActiveStreamForTarget("local", "video", func() {})
	defer s.unregisterActiveStream(id)
	id2 := s.registerActiveStreamForTarget("peer-1", "video", func() {})
	defer s.unregisterActiveStream(id2)

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if !s.hasActiveVideoStreamForTarget("local") {
				b.Fatal("expected active video stream for local")
			}
		}
	})
}

func BenchmarkPerf20261229c_SnapshotActiveVideoTargets(b *testing.B) {
	s := New(Config{
		Version: "test",
	})
	defer s.Close()

	id := s.registerActiveStreamForTarget("local", "video", func() {})
	defer s.unregisterActiveStream(id)
	id2 := s.registerActiveStreamForTarget("peer-1", "video", func() {})
	defer s.unregisterActiveStream(id2)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snap := s.snapshotActiveVideoTargets()
		if len(snap) != 2 {
			b.Fatalf("expected 2 targets, got %d", len(snap))
		}
	}
}

func BenchmarkPerf20261229c_BroadcastVaultChanged(b *testing.B) {
	s := New(Config{
		Version: "test",
	})
	defer s.Close()

	ch, unsub := s.events.subscribe()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ch:
			case <-stop:
				return
			}
		}
	}()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.broadcastVaultChanged("updated", "item-12345678")
	}
	b.StopTimer()
	close(stop)
	unsub()
	<-done
}

func BenchmarkPerf20261229c_BroadcastTerminalUpdated(b *testing.B) {
	s := New(Config{
		Version: "test",
	})
	defer s.Close()

	ch, unsub := s.events.subscribe()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ch:
			case <-stop:
				return
			}
		}
	}()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.broadcastTerminalUpdated("created", "term-abc123", "local")
	}
	b.StopTimer()
	close(stop)
	unsub()
	<-done
}

func BenchmarkPerf20261229c_BroadcastPeersUpdated(b *testing.B) {
	s := New(Config{
		Version: "test",
	})
	defer s.Close()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.broadcastPeersUpdated("peer_revoked", "peer-xyz789")
	}
}
