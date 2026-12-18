package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

type unwrappedFlusherWriter struct {
	w http.ResponseWriter
}

func (u *unwrappedFlusherWriter) Header() http.Header         { return u.w.Header() }
func (u *unwrappedFlusherWriter) Write(b []byte) (int, error) { return u.w.Write(b) }
func (u *unwrappedFlusherWriter) WriteHeader(code int)        { u.w.WriteHeader(code) }
func (u *unwrappedFlusherWriter) Unwrap() http.ResponseWriter { return u.w }

// TestDaemonSSEBridgesBotHubLiveEvents verifies that real bot-hub :3789 SSE
// events (ready, nodes_changed, desktop, desktop_target, takeover, bot_status)
// are forwarded immediately to :7890 clients instead of being silently dropped
// (7890_evs=0 regression).
func TestDaemonSSEBridgesBotHubLiveEvents(t *testing.T) {
	daemonPush := make(chan string, 16)
	daemonConnected := make(chan struct{}, 2)

	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/events" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "no flusher", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(": epoch=testepoch\n\n"))
		flusher.Flush()
		select {
		case daemonConnected <- struct{}{}:
		default:
		}
		for {
			select {
			case <-r.Context().Done():
				return
			case frame := <-daemonPush:
				_, _ = w.Write([]byte(frame))
				flusher.Flush()
			}
		}
	}))
	defer mockDaemon.Close()

	daemonClient := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL: mockDaemon.URL,
		Token:   "bridge-sse-live-tok",
	})

	srv, cleanup := newTestServer(t, &testProber{}, &testInjector{})
	defer cleanup()
	srv.pebbleClient = daemonClient
	srv.StartDaemonEventSync()
	defer daemonClient.StopEventSync()

	// Wrap the handler's ResponseWriter without directly implementing http.Flusher
	// to verify resolveSSEFlusher unwraps via ResponseController with zero buffering.
	baseHandler := hostTestHandler(srv)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		baseHandler.ServeHTTP(&unwrappedFlusherWriter{w: w}, r)
	}))
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	select {
	case <-daemonConnected:
	case <-ctx.Done():
		t.Fatal("timed out waiting for daemon SSE subscription")
	}

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/events: %v", err)
	}
	defer resp.Body.Close()

	events := make(chan string, 32)
	connected := make(chan struct{}, 1)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			line := sc.Text()
			if line == ": connected" {
				select {
				case connected <- struct{}{}:
				default:
				}
				continue
			}
			if strings.HasPrefix(line, "event: ") {
				events <- strings.TrimSpace(strings.TrimPrefix(line, "event: "))
			}
		}
		close(events)
	}()

	select {
	case <-connected:
	case <-ctx.Done():
		t.Fatal("timed out waiting for : connected")
	}

	// Push real bot-hub events emitted on :3789/api/events.
	daemonPush <- "event: ready\ndata: {}\n\n"
	daemonPush <- "event: nodes_changed\ndata: {\"nodes\":3}\n\n"
	daemonPush <- "event: desktop\ndata: {\"active\":true}\n\n"
	daemonPush <- "event: desktop_target\ndata: {\"target\":\"predator\"}\n\n"
	daemonPush <- "event: takeover\ndata: {\"owner\":\"client-1\"}\n\n"
	daemonPush <- "event: bot_status\ndata: {\"running\":true}\n\n"
	daemonPush <- "event: task_updated\ndata: {\"taskId\":\"t-1\"}\n\n"

	want := []string{
		"daemon_ready",
		"peers_updated",
		"desktop",
		"desktop_target",
		"takeover",
		"peers_updated", // bot_status maps to peers_updated
		"task_updated",  // pass-through instead of silent drop
	}
	got := make([]string, 0, len(want))
	for len(got) < len(want) {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatalf("client SSE closed early: got %v, want %v", got, want)
			}
			got = append(got, ev)
		case <-ctx.Done():
			t.Fatalf("timed out waiting for bridged events: got %v, want %v", got, want)
		}
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("event[%d] = %q, want %q (all=%v)", i, got[i], want[i], got)
		}
	}
}

// TestDaemonSSEReconnectRefreshesTokenOn403 verifies that if :3789/api/events
// initially rejects a stale/vault-scoped token with HTTP 403, StartEventSync
// reloads the full apiToken from disk and reconnects cleanly.
func TestDaemonSSEReconnectRefreshesTokenOn403(t *testing.T) {
	homeDir := t.TempDir()
	cfgDir := filepath.Join(homeDir, ".config", "bot-hub", "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	cfgPath := filepath.Join(cfgDir, "bots.json")
	if err := os.WriteFile(cfgPath, []byte(`{"apiToken":"stale-tok"}`), 0o600); err != nil {
		t.Fatalf("write initial bots.json: %v", err)
	}

	var attempts atomic.Int32
	connectedOK := make(chan struct{}, 1)
	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth != "Bearer fresh-tok" {
			attempts.Add(1)
			// Rotate token on disk after first 403 so the reconnect refresh picks it up.
			_ = os.WriteFile(cfgPath, []byte(`{"http":{"apiToken":"fresh-tok"}}`), 0o600)
			http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
			return
		}
		flusher := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("event: nodes_changed\ndata: {\"ok\":true}\n\n"))
		flusher.Flush()
		select {
		case connectedOK <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	}))
	defer mockDaemon.Close()

	// Ensure PEBBLE_API_TOKEN env does not override our temp homeDir config.
	t.Setenv("PEBBLE_API_TOKEN", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(homeDir, ".config"))

	client := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL: mockDaemon.URL,
		HomeDir: homeDir,
	})
	gotEv := make(chan string, 4)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client.StartEventSync(ctx, func(ev, _ string, _ []byte) {
		if ev != "resync_required" {
			gotEv <- ev
		}
	})
	defer client.StopEventSync()

	select {
	case ev := <-gotEv:
		if ev != "nodes_changed" {
			t.Fatalf("received event = %q, want nodes_changed", ev)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for SSE reconnect with refreshed token (403 attempts=%d)", attempts.Load())
	}
	if attempts.Load() == 0 {
		t.Fatal("expected at least one 403 before token refresh")
	}
}

func BenchmarkHandleDaemonSSEEventDirect(b *testing.B) {
	srv := &Server{events: newEventBroker()}
	defer srv.events.close()
	_, unsub := srv.events.subscribe()
	defer unsub()

	payload := []byte(`{"nodes":4,"ts":1700000000}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		srv.handleDaemonSSEEvent("nodes_changed", "", payload)
	}
}

func BenchmarkHandleDaemonSSEEventMapped(b *testing.B) {
	srv := &Server{events: newEventBroker()}
	defer srv.events.close()
	_, unsub := srv.events.subscribe()
	defer unsub()

	payload := []byte(`{"status":"online"}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		srv.handleDaemonSSEEvent("bot_status", "", payload)
	}
}

func BenchmarkHandleDaemonSSEEventEndToEndLatency(b *testing.B) {
	srv := &Server{events: newEventBroker()}
	defer srv.events.close()
	ch, unsub := srv.events.subscribe()
	defer unsub()

	payload := []byte(`{"nodes":4}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		srv.handleDaemonSSEEvent("nodes_changed", "", payload)
		<-ch
	}
}
