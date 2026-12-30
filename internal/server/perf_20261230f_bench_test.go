package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
)

type discardResponseWriter struct {
	header http.Header
	status int
	bytes  int
}

func newDiscardResponseWriter() *discardResponseWriter {
	return &discardResponseWriter{header: make(http.Header, 4)}
}

func (w *discardResponseWriter) Header() http.Header         { return w.header }
func (w *discardResponseWriter) WriteHeader(statusCode int)  { w.status = statusCode }
func (w *discardResponseWriter) Write(p []byte) (int, error) { w.bytes += len(p); return len(p), nil }
func (w *discardResponseWriter) reset() {
	clear(w.header)
	w.status = 0
	w.bytes = 0
}

func BenchmarkWriteDesktopFrameOutputJSON(b *testing.B) {
	sizes := []struct {
		name string
		size int
	}{
		{"16KiB", 16 * 1024},
		{"64KiB", 64 * 1024},
		{"256KiB", 256 * 1024},
	}
	for _, tc := range sizes {
		img := bytes.Repeat([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x42, 0x13, 0x37, 0x99}, tc.size/8)
		b.Run(tc.name, func(b *testing.B) {
			w := newDiscardResponseWriter()
			b.ReportAllocs()
			b.SetBytes(int64(len(img)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				w.reset()
				writeDesktopFrameOutput(w, true, img)
			}
		})
	}
}

func BenchmarkWriteDesktopFrameOutputJSONParallel(b *testing.B) {
	img := bytes.Repeat([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x42, 0x13, 0x37, 0x99}, (64*1024)/8)
	b.ReportAllocs()
	b.SetBytes(int64(len(img)))
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		w := newDiscardResponseWriter()
		for pb.Next() {
			w.reset()
			writeDesktopFrameOutput(w, true, img)
		}
	})
}

func BenchmarkBroadcastUpdatePeerOfferKeepAlive(b *testing.B) {
	var newConns atomic.Int64
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"status":"accepted","deduplicated":false}`))
	}))
	ts.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			newConns.Add(1)
		}
	}
	ts.Start()
	defer ts.Close()

	s := newTestServerForPeerOfferBench(ts.URL)
	ctx := context.Background()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.broadcastUpdatePeerOffer(ctx, "1.2.47", "http://127.0.0.1:7890")
	}
	b.ReportMetric(float64(newConns.Load())/float64(b.N), "conns/op")
}

func newTestServerForPeerOfferBench(peerURL string) *Server {
	online := true
	st := &meshPairingStore{
		peers: map[string]*MeshPeer{
			"peer-1": {
				ID:      "peer-1",
				PeerID:  "peer-1",
				HostURL: peerURL,
				Version: "1.2.46",
				OS:      "linux",
				Arch:    "amd64",
				Online:  &online,
			},
		},
	}
	return &Server{
		nodeID:      "bench-host",
		meshPairing: st,
	}
}

func TestWriteDesktopFrameOutputJSONCorrectnessAndConcurrency(t *testing.T) {
	cases := []struct {
		name string
		img  []byte
	}{
		{"empty", nil},
		{"small", []byte{0xFF, 0xD8, 0x01, 0x02, 0xFF, 0xD9}},
		{"64KiB", bytes.Repeat([]byte{0xDE, 0xAD, 0xBE, 0xEF}, (64*1024)/4)},
		{"over_pool_cap", bytes.Repeat([]byte{0xAB}, (2<<20)+16)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeDesktopFrameOutput(rec, true, tc.img)
			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d want 200", rec.Code)
			}
			want := `{"jpegBase64":"` + base64.StdEncoding.EncodeToString(tc.img) + "\"}\n"
			if rec.Body.String() != want {
				t.Fatalf("body mismatch: got len=%d want len=%d", rec.Body.Len(), len(want))
			}
		})
	}

	// Verify concurrent callers do not corrupt each other's responses under -race.
	imgA := bytes.Repeat([]byte{0x11, 0x22, 0x33, 0x44}, 8192)
	imgB := bytes.Repeat([]byte{0xAA, 0xBB, 0xCC, 0xDD}, 8192)
	wantA := `{"jpegBase64":"` + base64.StdEncoding.EncodeToString(imgA) + "\"}\n"
	wantB := `{"jpegBase64":"` + base64.StdEncoding.EncodeToString(imgB) + "\"}\n"

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			img, want := imgA, wantA
			if id%2 == 1 {
				img, want = imgB, wantB
			}
			for i := 0; i < 64; i++ {
				rec := httptest.NewRecorder()
				writeDesktopFrameOutput(rec, true, img)
				if rec.Body.String() != want {
					t.Errorf("goroutine %d iter %d: corrupted pooled JSON output", id, i)
					return
				}
			}
		}(g)
	}
	wg.Wait()
}
