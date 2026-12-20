package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func TestEventsSSEReplayAndResyncRequired(t *testing.T) {
	t.Parallel()
	srv, cleanup := newTestServer(t, &testProber{}, &testInjector{})
	defer cleanup()

	ts := httptest.NewServer(hostTestHandler(srv))
	defer ts.Close()

	// Publish 3 events into the ssebroker ring buffer before reconnecting.
	f1 := srv.events.broker.Publish("peers_updated", []byte(`{"seq":1}`))
	srv.events.broker.Publish("vault_changed", []byte(`{"seq":2}`))
	srv.events.broker.Publish("settings_changed", []byte(`{"seq":3}`))

	// 1. Reconnect with Last-Event-ID = f1.ID -> must replay events 2 and 3.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("new req: %v", err)
	}
	req.Header.Set("Last-Event-ID", f1.ID)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/events with Last-Event-ID: %v", err)
	}
	defer resp.Body.Close()

	scanner := bufio.NewScanner(resp.Body)
	var replayed []string
	for len(replayed) < 2 && scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: ") {
			replayed = append(replayed, strings.TrimSpace(strings.TrimPrefix(line, "event: ")))
		}
	}
	if len(replayed) != 2 || replayed[0] != "vault_changed" || replayed[1] != "settings_changed" {
		t.Fatalf("replayed events = %v, want [vault_changed settings_changed]", replayed)
	}

	// 2. Reconnect with mismatched epoch -> must emit resync_required immediately.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel2()
	req2, _ := http.NewRequestWithContext(ctx2, http.MethodGet, ts.URL+"/api/events", nil)
	req2.Header.Set("Last-Event-ID", "stale-epoch:99")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("GET /api/events with stale epoch: %v", err)
	}
	defer resp2.Body.Close()

	scanner2 := bufio.NewScanner(resp2.Body)
	sawResync := false
	for scanner2.Scan() {
		line := scanner2.Text()
		if line == "event: resync_required" {
			sawResync = true
			break
		}
	}
	if !sawResync {
		t.Fatalf("expected resync_required event on epoch mismatch")
	}
}

func TestDaemonSSEBridgesToClientSSE(t *testing.T) {
	t.Parallel()
	daemonPush := make(chan string, 4)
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
		_, _ = w.Write([]byte(": connected\n\n"))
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
		Token:   "bridge-sse-tok",
	})

	srv, cleanup := newTestServer(t, &testProber{}, &testInjector{})
	defer cleanup()
	srv.pebbleClient = daemonClient
	srv.StartDaemonEventSync()
	defer daemonClient.StopEventSync()

	ts := httptest.NewServer(hostTestHandler(srv))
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

	lines := make(chan string, 32)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()

	// Wait for client SSE connected comment.
	select {
	case line := <-lines:
		if line != ": connected" {
			t.Fatalf("first line = %q, want ': connected'", line)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for client SSE connect")
	}

	// Emit event from mock bot-hub daemon -> must bridge to PRD client SSE in 0ms.
	daemonPush <- "id: d1:1\nevent: peers_updated\ndata: {\"reason\":\"peer_joined\"}\n\n"

	for {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatal("client SSE closed before receiving bridged peers_updated")
			}
			if line == "event: peers_updated" {
				return
			}
		case <-ctx.Done():
			t.Fatal("timed out waiting for bridged peers_updated on client SSE")
		}
	}
}
