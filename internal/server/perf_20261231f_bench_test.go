package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestActiveVideoStreamState(t *testing.T) {
	s := New(Config{Version: "test"})
	defer s.Close()

	if active, anyActive := s.activeVideoStreamState("local"); active || anyActive {
		t.Fatalf("expected (false, false) initially, got (%v, %v)", active, anyActive)
	}

	_, cancelCtrl := context.WithCancel(context.Background())
	idCtrl := s.registerActiveStreamForTarget("peer-b", "control", cancelCtrl)
	if active, anyActive := s.activeVideoStreamState("peer-b"); active || anyActive {
		t.Fatalf("control stream must not activate video state, got (%v, %v)", active, anyActive)
	}

	_, cancelA := context.WithCancel(context.Background())
	idA := s.registerActiveStreamForTarget("peer-a", "video", cancelA)
	if active, anyActive := s.activeVideoStreamState("peer-a"); !active || !anyActive {
		t.Fatalf("expected (true, true) for peer-a, got (%v, %v)", active, anyActive)
	}
	if active, anyActive := s.activeVideoStreamState("local"); active || !anyActive {
		t.Fatalf("expected (false, true) for local while peer-a active, got (%v, %v)", active, anyActive)
	}
	if active, anyActive := s.activeVideoStreamState(""); active || !anyActive {
		t.Fatalf("expected (false, true) for empty target while peer-a active, got (%v, %v)", active, anyActive)
	}

	_, cancelLocal := context.WithCancel(context.Background())
	idLocal := s.registerActiveStreamForTarget("local", "video", cancelLocal)
	if active, anyActive := s.activeVideoStreamState(""); !active || !anyActive {
		t.Fatalf("expected (true, true) for empty target normalized to local, got (%v, %v)", active, anyActive)
	}

	s.unregisterActiveStream(idA)
	s.unregisterActiveStream(idLocal)
	s.unregisterActiveStream(idCtrl)
	if active, anyActive := s.activeVideoStreamState("local"); active || anyActive {
		t.Fatalf("expected (false, false) after unregistering all streams, got (%v, %v)", active, anyActive)
	}
}

func BenchmarkActiveVideoStreamState(b *testing.B) {
	srv := New(Config{Version: "bench"})
	defer srv.Close()

	_, cancel := context.WithCancel(context.Background())
	id := srv.registerActiveStreamForTarget("peer-a", "video", cancel)
	defer srv.unregisterActiveStream(id)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = srv.activeVideoStreamState("local")
	}
}

func BenchmarkHandleDesktopFrameLocalWithOtherActiveStream(b *testing.B) {
	srv := New(Config{Version: "bench"})
	defer srv.Close()

	_, cancel := context.WithCancel(context.Background())
	id := srv.registerActiveStreamForTarget("peer-a", "video", cancel)
	defer srv.unregisterActiveStream(id)

	jpeg := make([]byte, 1024)
	key := frameCacheKey{
		target:     "local",
		maxWidth:   1440,
		quality:    75,
		frameFnPtr: srv.frameFnPtr(),
	}
	srv.storeFrameCache(key, jpeg)

	req := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?raw=1&maxWidth=1440&quality=75", nil)
	req.RemoteAddr = "127.0.0.1:50001"
	req.Host = "127.0.0.1:7890"

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		srv.handleDesktopFrame(rec, req)
	}
}
