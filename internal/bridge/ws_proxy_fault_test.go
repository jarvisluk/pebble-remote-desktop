package bridge

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

type countingReadCloser struct {
	reader    *strings.Reader
	closes    atomic.Int64
	reads     atomic.Int64
	onClose   func()
	closeOnce sync.Once
}

func newCountingBody(body string) *countingReadCloser {
	return &countingReadCloser{reader: strings.NewReader(body)}
}

func (c *countingReadCloser) Read(p []byte) (int, error) {
	c.reads.Add(1)
	return c.reader.Read(p)
}

func (c *countingReadCloser) Close() error {
	c.closes.Add(1)
	if c.onClose != nil {
		c.closeOnce.Do(c.onClose)
	}
	return nil
}

type wsFaultRoundTripper struct {
	fn func(*http.Request) (*http.Response, error)
}

func (rt wsFaultRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return rt.fn(r)
}

// TestProxyDesktopWebSocket_UpstreamErrorClosesBodyOnce guards b37cc24c:
// ensures upstream 401/403/503 responses during WS dial drain/close each response body
// exactly once with no double-close or resource leak, including across 401 token refresh.
func TestProxyDesktopWebSocket_UpstreamErrorClosesBodyOnce(t *testing.T) {
	t.Parallel()

	t.Run("401_no_token_change", func(t *testing.T) {
		body := newCountingBody(`{"error":"unauthorized"}`)
		client := NewPebbleDaemonClient(PebbleDaemonConfig{
			BaseURL: "http://127.0.0.1:3789",
			Token:   "tok-initial",
		})
		client.wsHTTPClient = &http.Client{
			Transport: wsFaultRoundTripper{
				fn: func(_ *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusUnauthorized,
						Status:     "401 Unauthorized",
						Header:     http.Header{"Content-Type": {"application/json"}},
						Body:       body,
					}, nil
				},
			},
		}

		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7890/ws/desktop/v2", nil)
		rec := httptest.NewRecorder()
		err := client.proxyDesktopWebSocket(rec, req, "/ws/desktop/v2")
		if !errors.Is(err, ErrPebbleDaemonUnauthorized) {
			t.Fatalf("err = %v, want ErrPebbleDaemonUnauthorized", err)
		}
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("status = %d, want 502", rec.Code)
		}
		if got := body.closes.Load(); got != 1 {
			t.Fatalf("401 response body Close() count = %d, want 1", got)
		}
	})

	t.Run("401_with_token_refresh_both_401", func(t *testing.T) {
		homeDir := t.TempDir()
		tokenDir := filepath.Join(homeDir, ".pebble")
		if err := os.MkdirAll(tokenDir, 0o700); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		tokenFile := filepath.Join(tokenDir, "agent-vault.token")
		if err := os.WriteFile(tokenFile, []byte("tok-stale\n"), 0o600); err != nil {
			t.Fatalf("WriteFile initial token: %v", err)
		}

		var mu sync.Mutex
		var bodies []*countingReadCloser
		var attempt atomic.Int64

		client := NewPebbleDaemonClient(PebbleDaemonConfig{
			BaseURL: "http://127.0.0.1:3789",
			HomeDir: homeDir,
		})
		client.tokenRefreshCooldown = 0
		client.wsHTTPClient = &http.Client{
			Transport: wsFaultRoundTripper{
				fn: func(_ *http.Request) (*http.Response, error) {
					n := attempt.Add(1)
					if n == 1 {
						// Rotate token on disk so refreshTokenAfter401 triggers a real retry.
						_ = os.WriteFile(tokenFile, []byte("tok-refreshed\n"), 0o600)
					}
					b := newCountingBody(`{"error":"unauthorized"}`)
					mu.Lock()
					bodies = append(bodies, b)
					mu.Unlock()
					if n > 2 {
						t.Errorf("unexpected dial attempt %d", n)
					}
					return &http.Response{
						StatusCode: http.StatusUnauthorized,
						Status:     "401 Unauthorized",
						Header:     http.Header{"Content-Type": {"application/json"}},
						Body:       b,
					}, nil
				},
			},
		}

		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7890/ws/desktop/v2", nil)
		rec := httptest.NewRecorder()
		err := client.proxyDesktopWebSocket(rec, req, "/ws/desktop/v2")
		if !errors.Is(err, ErrPebbleDaemonUnauthorized) {
			t.Fatalf("err = %v, want ErrPebbleDaemonUnauthorized", err)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(bodies) != 2 {
			t.Fatalf("captured %d bodies, want 2", len(bodies))
		}
		for i, b := range bodies {
			if got := b.closes.Load(); got != 1 {
				t.Fatalf("attempt %d body Close() count = %d, want 1", i+1, got)
			}
		}
	})

	for _, status := range []int{http.StatusForbidden, http.StatusServiceUnavailable} {
		status := status
		t.Run(http.StatusText(status), func(t *testing.T) {
			payload := "upstream error body"
			body := newCountingBody(payload)
			client := NewPebbleDaemonClient(PebbleDaemonConfig{
				BaseURL: "http://127.0.0.1:3789",
				Token:   "tok-ok",
			})
			client.wsHTTPClient = &http.Client{
				Transport: wsFaultRoundTripper{
					fn: func(_ *http.Request) (*http.Response, error) {
						return &http.Response{
							StatusCode: status,
							Status:     http.StatusText(status),
							Header:     http.Header{"Content-Type": {"text/plain; charset=utf-8"}},
							Body:       body,
						}, nil
					},
				},
			}

			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7890/ws/desktop/v2", nil)
			rec := httptest.NewRecorder()
			err := client.proxyDesktopWebSocket(rec, req, "/ws/desktop/v2")
			if !errors.Is(err, ErrPebbleDaemonUnreachable) {
				t.Fatalf("status %d err = %v, want ErrPebbleDaemonUnreachable", status, err)
			}
			if rec.Code != status {
				t.Fatalf("status = %d, want %d", rec.Code, status)
			}
			gotBody, _ := io.ReadAll(rec.Result().Body)
			if string(gotBody) != payload {
				t.Fatalf("forwarded body = %q, want %q", string(gotBody), payload)
			}
			if got := body.closes.Load(); got != 1 {
				t.Fatalf("status %d body Close() count = %d, want 1", status, got)
			}
		})
	}
}

func TestProxyDesktopWebSocket_ConcurrentErrorResponsesNoLeak(t *testing.T) {
	t.Parallel()

	statuses := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusServiceUnavailable}
	var mu sync.Mutex
	var allBodies []*countingReadCloser
	var seq atomic.Int64

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: "http://127.0.0.1:3789",
		Token:   "tok-conc",
	})
	client.wsHTTPClient = &http.Client{
		Transport: wsFaultRoundTripper{
			fn: func(_ *http.Request) (*http.Response, error) {
				idx := seq.Add(1) - 1
				code := statuses[idx%int64(len(statuses))]
				b := newCountingBody("err")
				mu.Lock()
				allBodies = append(allBodies, b)
				mu.Unlock()
				return &http.Response{
					StatusCode: code,
					Status:     http.StatusText(code),
					Header:     http.Header{"Content-Type": {"text/plain"}},
					Body:       b,
				}, nil
			},
		},
	}

	const workers = 24
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7890/ws/desktop/v2", nil)
			rec := httptest.NewRecorder()
			_ = client.proxyDesktopWebSocket(rec, req, "/ws/desktop/v2")
		}()
	}
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if len(allBodies) != workers {
		t.Fatalf("recorded %d response bodies, want %d", len(allBodies), workers)
	}
	for i, b := range allBodies {
		if got := b.closes.Load(); got != 1 {
			t.Fatalf("body[%d] Close() count = %d, want 1", i, got)
		}
	}
}
