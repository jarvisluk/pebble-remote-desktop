package bridge

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func BenchmarkDrainHTTPBody(b *testing.B) {
	payload := strings.Repeat("x", 256)
	b.Run("256B", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			drainHTTPBody(strings.NewReader(payload))
		}
	})
	payload4k := strings.Repeat("y", 4096)
	b.Run("4KB", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			drainHTTPBody(strings.NewReader(payload4k))
		}
	})
}

func BenchmarkReadFromBounded(b *testing.B) {
	payload := bytes.Repeat([]byte("a"), 8192)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		buf := acquireJSONReadBuf()
		if _, err := readFromBounded(buf, bytes.NewReader(payload), maxVaultProxyBodyBytes); err != nil {
			b.Fatalf("readFromBounded: %v", err)
		}
		releaseJSONReadBuf(buf)
	}
}

func BenchmarkRevealVaultItemTOTPFast(b *testing.B) {
	payload := `{"secret":{"totpSecret":"JBSWY3DPEHPK3PXP"}}`
	c := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: "http://127.0.0.1:3789",
		Token:   "bench-token",
		HTTPClient: &http.Client{
			Transport: staticRoundTripper{
				fn: func(req *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": {"application/json"}},
						Body:       io.NopCloser(strings.NewReader(payload)),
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
		tok, status, err := c.RevealVaultItemTOTP(ctx, "item-1")
		if err != nil || status != http.StatusOK || tok != "JBSWY3DPEHPK3PXP" {
			b.Fatalf("unexpected result: tok=%q status=%d err=%v", tok, status, err)
		}
	}
}
