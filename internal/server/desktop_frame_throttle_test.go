package server

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func TestDesktopFrameThrottledDuringActiveVideoStream(t *testing.T) {
	var macMiniHits, predatorHits atomic.Int32
	macMiniJPEG := []byte{0xff, 0xd8, 0xff, 0xe0, 'M', 'I', 'N', 'I', 0xff, 0xd9}
	predatorJPEG := []byte{0xff, 0xd8, 0xff, 0xe0, 'P', 'R', 'E', 'D', 0xff, 0xd9}

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/desktop/frame" {
			http.NotFound(w, r)
			return
		}
		target := r.URL.Query().Get("target")
		w.Header().Set("Content-Type", "image/jpeg")
		switch target {
		case "host:mac-mini":
			macMiniHits.Add(1)
			_, _ = w.Write(macMiniJPEG)
		case "host:predator":
			predatorHits.Add(1)
			_, _ = w.Write(predatorJPEG)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	pebbleClient := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL: upstream.URL,
		Token:   "test-tok",
	})
	srv := New(Config{
		Version:      "1.1.6",
		NodeID:       "macbook-test",
		Hostname:     "macbook.local",
		PebbleClient: pebbleClient,
	})
	defer srv.Close()

	handler := hostTestHandler(srv)
	newHostGet := func(targetURL string) *http.Request {
		req := httptest.NewRequest(http.MethodGet, targetURL, nil)
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("X-Pebble-Local-Token", srv.LocalSessionToken())
		return req
	}

	// 1. Prime cache for both targets before live stream opens.
	for _, tc := range []struct {
		url  string
		want []byte
	}{
		{"/api/desktop/frame?target=host:mac-mini&maxWidth=640&quality=70", macMiniJPEG},
		{"/api/desktop/frame?target=host:predator&maxWidth=640&quality=70", predatorJPEG},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, newHostGet(tc.url))
		if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), tc.want) {
			t.Fatalf("prime %s: status=%d body=%x", tc.url, rec.Code, rec.Body.Bytes())
		}
	}
	if macMiniHits.Load() != 1 || predatorHits.Load() != 1 {
		t.Fatalf("expected 1 prime hit each, got macMini=%d predator=%d", macMiniHits.Load(), predatorHits.Load())
	}

	// 2. Register an active live V2 video stream for host:mac-mini.
	_, streamCancel := context.WithCancel(context.Background())
	streamID := srv.registerActiveStreamForTarget("host:mac-mini", "video", streamCancel)

	// Age cached entries past normal frameStaleTTL (500ms) without sleeping.
	ageBy := (2 * time.Second).Nanoseconds()
	srv.frameCacheMu.Lock()
	for _, entry := range srv.frameCache {
		entry.storedAt -= ageBy
		entry.freshUntil -= ageBy
		entry.staleUntil -= ageBy
	}
	srv.frameCacheMu.Unlock()

	// 3. Poll /api/desktop/frame for the ACTIVE target (including different maxWidth/quality):
	// must serve cached thumbnail immediately with X-Pebble-Frame-Throttled: active-stream and ZERO upstream hits!
	for _, u := range []string{
		"/api/desktop/frame?target=host:mac-mini&maxWidth=640&quality=70",
		"/api/desktop/frame?target=host:mac-mini&maxWidth=1440&quality=80",
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, newHostGet(u))
		if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), macMiniJPEG) {
			t.Fatalf("active-stream poll %s: status=%d body=%x", u, rec.Code, rec.Body.Bytes())
		}
		if got := rec.Header().Get("X-Pebble-Frame-Throttled"); got != "active-stream" {
			t.Fatalf("expected X-Pebble-Frame-Throttled=active-stream for %s, got %q", u, got)
		}
	}
	if macMiniHits.Load() != 1 {
		t.Fatalf("expected ZERO additional upstream hits for active video target, got %d", macMiniHits.Load())
	}

	// 4. Poll /api/desktop/frame for ANOTHER remote target while host:mac-mini is streaming:
	// must be throttled (other-active-stream) within 10s fresh window with ZERO upstream hits!
	recOther := httptest.NewRecorder()
	handler.ServeHTTP(recOther, newHostGet("/api/desktop/frame?target=host:predator&maxWidth=640&quality=70"))
	if recOther.Code != http.StatusOK || !bytes.Equal(recOther.Body.Bytes(), predatorJPEG) {
		t.Fatalf("other-target poll: status=%d body=%x", recOther.Code, recOther.Body.Bytes())
	}
	if got := recOther.Header().Get("X-Pebble-Frame-Throttled"); got != "other-active-stream" {
		t.Fatalf("expected X-Pebble-Frame-Throttled=other-active-stream, got %q", got)
	}
	if predatorHits.Load() != 1 {
		t.Fatalf("expected ZERO additional upstream hits for other remote target during active stream, got %d", predatorHits.Load())
	}

	// 5. Unregister active video stream -> normal capture resumes (using distinct dimensions
	// so PebbleDaemonClient's 80ms sub-second dedup cache is bypassed without sleeping).
	srv.unregisterActiveStream(streamID)
	streamCancel()

	recAfter := httptest.NewRecorder()
	handler.ServeHTTP(recAfter, newHostGet("/api/desktop/frame?target=host:mac-mini&maxWidth=800&quality=75"))
	if recAfter.Code != http.StatusOK || !bytes.Equal(recAfter.Body.Bytes(), macMiniJPEG) {
		t.Fatalf("post-stream poll: status=%d body=%x", recAfter.Code, recAfter.Body.Bytes())
	}
	if got := recAfter.Header().Get("X-Pebble-Frame-Throttled"); got != "" {
		t.Fatalf("expected no throttle header after stream closes, got %q", got)
	}
	if macMiniHits.Load() != 2 {
		t.Fatalf("expected fresh upstream capture after stream closes, got %d hits", macMiniHits.Load())
	}
}
