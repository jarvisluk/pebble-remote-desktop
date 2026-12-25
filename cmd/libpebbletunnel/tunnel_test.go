package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTunnelProxyAuthAndJoinRotation(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/info":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/api/mesh/join":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"bootstrap":{"sessionToken":"rotated-tok"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer backend.Close()
	backendAddr := strings.TrimPrefix(backend.URL, "http://")

	dial := func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", backendAddr)
	}

	orig := meshConnectFn
	defer func() {
		meshConnectFn = orig
		stopTunnelInternal()
	}()
	meshConnectFn = func(ctx context.Context, rawLink string, directTimeout time.Duration) (dialerFunc, func() error, error) {
		return dial, func() error { return nil }, nil
	}

	rawResp := startTunnelJSON("pebble://mesh/0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef?relay=wss%3A%2F%2Frelay.example.com%2Fws", "initial-tok")
	var resp tunnelResp
	if err := json.Unmarshal([]byte(rawResp), &resp); err != nil {
		t.Fatalf("unmarshal response: %v (%s)", err, rawResp)
	}
	if resp.Error != "" || resp.URL == "" {
		t.Fatalf("expected success response, got %+v", resp)
	}

	client := &http.Client{Timeout: 5 * time.Second}

	// Unauthenticated /api/info should be rejected.
	r1, err := client.Get(resp.URL + "/api/info")
	if err != nil {
		t.Fatalf("unauth GET: %v", err)
	}
	_ = r1.Body.Close()
	if r1.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", r1.StatusCode)
	}

	// Authorized /api/info should succeed.
	req, _ := http.NewRequest(http.MethodGet, resp.URL+"/api/info", nil)
	req.Header.Set("Authorization", "Bearer initial-tok")
	r2, err := client.Do(req)
	if err != nil {
		t.Fatalf("auth GET: %v", err)
	}
	body, _ := io.ReadAll(r2.Body)
	_ = r2.Body.Close()
	if r2.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("expected 200 ok, got %d %s", r2.StatusCode, string(body))
	}

	// Unauthenticated /api/mesh/join is allowed and rotates the active token.
	joinReq, _ := http.NewRequest(http.MethodPost, resp.URL+"/api/mesh/join", strings.NewReader(`{}`))
	r3, err := client.Do(joinReq)
	if err != nil {
		t.Fatalf("join POST: %v", err)
	}
	_ = r3.Body.Close()
	if r3.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on join, got %d", r3.StatusCode)
	}

	// Old token should now fail, rotated token should succeed.
	oldReq, _ := http.NewRequest(http.MethodGet, resp.URL+"/api/info", nil)
	oldReq.Header.Set("Authorization", "Bearer initial-tok")
	r4, err := client.Do(oldReq)
	if err != nil {
		t.Fatalf("old token GET: %v", err)
	}
	_ = r4.Body.Close()
	if r4.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for old token after rotation, got %d", r4.StatusCode)
	}

	newReq, _ := http.NewRequest(http.MethodGet, resp.URL+"/api/info", nil)
	newReq.Header.Set("Authorization", "Bearer rotated-tok")
	r5, err := client.Do(newReq)
	if err != nil {
		t.Fatalf("rotated token GET: %v", err)
	}
	_ = r5.Body.Close()
	if r5.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for rotated token, got %d", r5.StatusCode)
	}
}

func TestParseTunnelRaceSpec(t *testing.T) {
	spec, isRace, err := parseTunnelRaceSpec(`{"candidates":[{"link":"pebble://mesh/abc","token":"t1"}],"directTimeoutMs":1200,"staggerMs":100}`)
	if !isRace || err != nil {
		t.Fatalf("expected valid race spec, got isRace=%v err=%v", isRace, err)
	}
	if len(spec.Candidates) != 1 || spec.Candidates[0].Link != "pebble://mesh/abc" {
		t.Fatalf("unexpected candidates: %+v", spec.Candidates)
	}
	if _, isRace, err := parseTunnelRaceSpec("pebble://mesh/abc"); isRace || err != nil {
		t.Fatalf("plain URL should not be treated as race spec")
	}
}

func TestStartTunnelRejectsUnsupportedScheme(t *testing.T) {
	raw := startTunnelJSON("http://example.com:7890", "")
	var resp tunnelResp
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Error == "" {
		t.Fatalf("expected error for unsupported scheme, got %+v", resp)
	}
}

func TestStartTunnelRaceConcurrentWinner(t *testing.T) {
	orig := meshConnectFn
	defer func() {
		meshConnectFn = orig
		stopTunnelInternal()
	}()

	slowLink := "pebble://mesh/0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef@192.0.2.1:9999"
	fastLink := "pebble://mesh/0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef?relay=wss%3A%2F%2Frelay.example.com%2Fws"

	meshConnectFn = func(ctx context.Context, rawLink string, directTimeout time.Duration) (dialerFunc, func() error, error) {
		if strings.Contains(rawLink, "192.0.2.1") {
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-time.After(1500 * time.Millisecond):
				return func(context.Context) (net.Conn, error) { return nil, context.DeadlineExceeded }, func() error { return nil }, nil
			}
		}
		return func(context.Context) (net.Conn, error) {
			c1, c2 := net.Pipe()
			_ = c2.Close()
			return c1, nil
		}, func() error { return nil }, nil
	}

	start := time.Now()
	localURL, tok, matched, err := startTunnelRaceInternal(tunnelRaceSpec{
		Candidates: []tunnelRaceCandidate{
			{Link: slowLink, Token: "t1"},
			{Link: fastLink, Token: "t2"},
		},
		DirectTimeoutMs: 2000,
		StaggerMs:       25,
	}, "")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("expected concurrent race winner, got err=%v", err)
	}
	if localURL == "" || tok != "t2" || matched != fastLink {
		t.Fatalf("unexpected winner: url=%q tok=%q matched=%q", localURL, tok, matched)
	}
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("expected fast second candidate to win concurrently (<500ms), took %v", elapsed)
	}
}

func TestStartTunnelRaceOnCellularFiltersPrivateLAN(t *testing.T) {
	orig := meshConnectFn
	defer func() {
		meshConnectFn = orig
		stopTunnelInternal()
	}()

	var dialedLinks []string
	meshConnectFn = func(ctx context.Context, rawLink string, directTimeout time.Duration) (dialerFunc, func() error, error) {
		dialedLinks = append(dialedLinks, rawLink)
		return func(context.Context) (net.Conn, error) {
			c1, c2 := net.Pipe()
			_ = c2.Close()
			return c1, nil
		}, func() error { return nil }, nil
	}

	lanWithRelay := "pebble://mesh/0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef@192.168.31.6:7890?relay=wss%3A%2F%2Frelay.example.com%2Fws"
	_, _, _, err := startTunnelRaceInternal(tunnelRaceSpec{
		Candidates: []tunnelRaceCandidate{{Link: lanWithRelay, Token: "t1"}},
		OnCellular: true,
		StaggerMs:  20,
	}, "")
	if err != nil {
		t.Fatalf("expected relay fallback on cellular, got err=%v", err)
	}
	if len(dialedLinks) != 1 || strings.Contains(dialedLinks[0], "192.168.31.6") {
		t.Fatalf("expected private LAN address to be stripped on cellular when relay exists, got %v", dialedLinks)
	}

	lanOnly := "pebble://mesh/0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef@192.168.31.6:7890"
	_, _, _, err = startTunnelRaceInternal(tunnelRaceSpec{
		Candidates: []tunnelRaceCandidate{{Link: lanOnly, Token: "t1"}},
		OnCellular: true,
		StaggerMs:  20,
	}, "")
	if err == nil {
		t.Fatalf("expected private-LAN-only candidate to be dropped on cellular")
	}
}

func TestStartTunnelRaceToleratesSinglePeer401AndLaunchesNextImmediately(t *testing.T) {
	orig := meshConnectFn
	defer func() {
		meshConnectFn = orig
		stopTunnelInternal()
	}()

	unauthorizedLink := "pebble://mesh/0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef@192.0.2.10:4433"
	healthyLink := "pebble://mesh/0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef?relay=wss%3A%2F%2Frelay.example.com%2Fws"

	// Simulate an immediate single-peer 401 failure on candidate 0 while candidate 1 succeeds.
	meshConnectFn = func(ctx context.Context, rawLink string, directTimeout time.Duration) (dialerFunc, func() error, error) {
		if strings.Contains(rawLink, "192.0.2.10") {
			return nil, nil, httpError401{}
		}
		return func(context.Context) (net.Conn, error) {
			c1, c2 := net.Pipe()
			_ = c2.Close()
			return c1, nil
		}, func() error { return nil }, nil
	}

	start := time.Now()
	localURL, tok, matched, err := startTunnelRaceInternal(tunnelRaceSpec{
		Candidates: []tunnelRaceCandidate{
			{Link: unauthorizedLink, Token: "stale-tok"},
			{Link: healthyLink, Token: "fresh-tok"},
		},
		DirectTimeoutMs: 2000,
		StaggerMs:       1500, // Large stagger to verify immediate fallback launch when candidate 0 fails fast.
	}, "")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("expected race to tolerate single-peer 401 and succeed on healthy peer, got err=%v", err)
	}
	if localURL == "" || tok != "fresh-tok" || matched != healthyLink {
		t.Fatalf("unexpected winner: url=%q tok=%q matched=%q", localURL, tok, matched)
	}
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("expected next candidate to launch immediately after fast 401 (<500ms), took %v", elapsed)
	}
}

type httpError401 struct{}

func (httpError401) Error() string { return "401 unauthorized" }
