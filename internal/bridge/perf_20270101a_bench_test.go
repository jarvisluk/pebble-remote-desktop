package bridge

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
)

type failingAfterHeaderBody struct {
	prefix []byte
	pos    int
	err    error
}

func (r *failingAfterHeaderBody) Read(p []byte) (int, error) {
	if r.pos < len(r.prefix) {
		n := copy(p, r.prefix[r.pos:])
		r.pos += n
		return n, nil
	}
	return 0, r.err
}

func (r *failingAfterHeaderBody) Close() error { return nil }

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPerf20270101aProxyDesktopInputLargeOKReadError(t *testing.T) {
	wantErr := errors.New("upstream stream reset")
	prefix := bytes.Repeat([]byte("a"), 300) // >= 256 bytes to trigger pooled readFromBounded path

	client := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: "http://127.0.0.1:3789", Token: "tok"})
	client.httpClient = &http.Client{
		Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body: &failingAfterHeaderBody{
					prefix: prefix,
					err:    wantErr,
				},
			}, nil
		}),
	}

	_, body, _, err := client.ProxyDesktopInput(context.Background(), "target=local", []byte(`{"kind":"click"}`))
	if err == nil {
		t.Fatalf("expected error from truncated >=256-byte OK body, got nil (body len=%d)", len(body))
	}
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected wrapped error %v, got %v", wantErr, err)
	}
}

func BenchmarkPerf20270101aProxyDesktopInputLargeOK(b *testing.B) {
	payload := append([]byte(`{"ok":true,"padding":"`), bytes.Repeat([]byte("x"), 384)...)
	payload = append(payload, []byte(`"}`)...)

	client := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: "http://127.0.0.1:3789", Token: "tok"})
	client.httpClient = &http.Client{
		Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(payload)),
			}, nil
		}),
	}

	reqBody := []byte(`{"kind":"mouse_move","x":1,"y":2}`)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, _, err := client.ProxyDesktopInput(ctx, "target=local", reqBody); err != nil {
			b.Fatal(err)
		}
	}
}
