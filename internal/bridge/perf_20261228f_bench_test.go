package bridge

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type staticRoundTripper struct {
	fn func(*http.Request) (*http.Response, error)
}

func (s staticRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return s.fn(req)
}

func BenchmarkRefreshPingUncached(b *testing.B) {
	c := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: "http://127.0.0.1:3789",
		Token:   "bench-token",
		HTTPClient: &http.Client{
			Transport: staticRoundTripper{
				fn: func(req *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": {"application/json"}},
						Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
						Request:    req,
					}, nil
				},
			},
		},
	})
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.InvalidatePingCache()
		if _, err := c.refreshPing(ctx); err != nil {
			b.Fatalf("refreshPing: %v", err)
		}
	}
}

func BenchmarkProxyVaultRequestCacheMiss(b *testing.B) {
	payload := `{"items":[{"id":"1","title":"demo"}],"total":1}`
	c := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: "http://127.0.0.1:3789",
		Token:   "bench-token",
		HTTPClient: &http.Client{
			Transport: staticRoundTripper{
				fn: func(req *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header: http.Header{
							"Content-Type":  {"application/json; charset=utf-8"},
							"Cache-Control": {"no-store"},
						},
						Body:    io.NopCloser(strings.NewReader(payload)),
						Request: req,
					}, nil
				},
			},
		},
	})
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7890/api/vault/items?kind=login", nil)
	req.Header.Set("Accept", "application/json")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.InvalidateVaultCache()
		rw := httptest.NewRecorder()
		if err := c.ProxyVaultRequest(rw, req); err != nil {
			b.Fatalf("ProxyVaultRequest: %v", err)
		}
	}
}

func BenchmarkIsJPEGContentTypeHeader(b *testing.B) {
	canonical := http.Header{"Content-Type": {"image/jpeg; charset=binary"}}
	nonCanonical := http.Header{"content-type": {"image/jpeg; charset=binary"}}
	b.Run("Canonical", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if !isJPEGContentTypeHeader(canonical) {
				b.Fatal("expected true")
			}
		}
	})
	b.Run("NonCanonical", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if !isJPEGContentTypeHeader(nonCanonical) {
				b.Fatal("expected true")
			}
		}
	})
}

func TestIsJPEGContentTypeHeaderNonCanonical(t *testing.T) {
	cases := []struct {
		name string
		hdr  http.Header
		want bool
	}{
		{name: "canonical_jpeg", hdr: http.Header{"Content-Type": {"image/jpeg"}}, want: true},
		{name: "canonical_jpeg_charset", hdr: http.Header{"Content-Type": {"image/jpeg; charset=binary"}}, want: true},
		{name: "non_canonical_lower", hdr: http.Header{"content-type": {"image/jpeg"}}, want: true},
		{name: "non_canonical_mixed", hdr: http.Header{"CONTENT-TYPE": {"image/jpg; q=1"}}, want: true},
		{name: "json", hdr: http.Header{"Content-Type": {"application/json"}}, want: false},
		{name: "empty", hdr: http.Header{}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isJPEGContentTypeHeader(tc.hdr); got != tc.want {
				t.Fatalf("isJPEGContentTypeHeader(%v) = %v, want %v", tc.hdr, got, tc.want)
			}
		})
	}
}
