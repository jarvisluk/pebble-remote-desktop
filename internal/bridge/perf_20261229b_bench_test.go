package bridge

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func BenchmarkOpenTerminal_20261229b(b *testing.B) {
	respPayload := `{"id":"term-1","target":"local","cwd":"/tmp","shell":"/bin/zsh","cols":120,"rows":36}`
	c := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: "http://127.0.0.1:3789",
		Token:   "bench-token",
		HTTPClient: &http.Client{
			Transport: staticRoundTripper{
				fn: func(req *http.Request) (*http.Response, error) {
					if req.Body != nil {
						_, _ = io.Copy(io.Discard, req.Body)
						_ = req.Body.Close()
					}
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": {"application/json"}},
						Body:       io.NopCloser(strings.NewReader(respPayload)),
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
		meta, err := c.OpenTerminal(ctx, "local", "/tmp", "/bin/zsh", 120, 36)
		if err != nil || meta == nil || meta.ID != "term-1" {
			b.Fatalf("OpenTerminal failed: meta=%v err=%v", meta, err)
		}
	}
}
