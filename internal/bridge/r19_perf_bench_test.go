package bridge

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

type r19RoundTripFunc func(*http.Request) (*http.Response, error)

func (f r19RoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func newR19TestClient(rt http.RoundTripper) *PebbleDaemonClient {
	c := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: "http://127.0.0.1:3789",
		Token:   "tok-r19",
	})
	c.httpClient = &http.Client{Transport: rt}
	return c
}

func TestR19ProxyDesktopInputBoundaries(t *testing.T) {
	t.Run("ok_literal_with_whitespace", func(t *testing.T) {
		c := newR19TestClient(r19RoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader("  {\"ok\":true}\n")),
			}, nil
		}))
		status, body, ct, err := c.ProxyDesktopInput(context.Background(), "target=local", []byte(`{"kind":"mouse_move","x":1,"y":2}`))
		if err != nil || status != http.StatusOK || body != nil || ct != "" {
			t.Fatalf("got (%d, %q, %q, %v), want (200, nil, \"\", nil)", status, body, ct, err)
		}
	})

	t.Run("small_custom_json_non_canonical_ct", func(t *testing.T) {
		want := `{"ok":true,"note":"custom"}`
		c := newR19TestClient(r19RoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"content-type": {"application/json; charset=utf-8"}},
				Body:       io.NopCloser(strings.NewReader(want)),
			}, nil
		}))
		status, body, ct, err := c.ProxyDesktopInput(context.Background(), "target=local", []byte(`{"kind":"click"}`))
		if err != nil || status != http.StatusOK || string(body) != want || ct != "application/json; charset=utf-8" {
			t.Fatalf("got (%d, %q, %q, %v), want (200, %q, %q, nil)", status, body, ct, err, want, "application/json; charset=utf-8")
		}
	})

	t.Run("exact_256_bytes_body", func(t *testing.T) {
		want := strings.Repeat("a", 256)
		c := newR19TestClient(r19RoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"text/plain"}},
				Body:       io.NopCloser(strings.NewReader(want)),
			}, nil
		}))
		status, body, ct, err := c.ProxyDesktopInput(context.Background(), "", []byte(`{"kind":"click"}`))
		if err != nil || status != http.StatusOK || string(body) != want || ct != "text/plain" {
			t.Fatalf("got (%d, len=%d, %q, %v), want (200, 256, text/plain, nil)", status, len(body), ct, err)
		}
	})

	t.Run("large_body_over_256_bytes", func(t *testing.T) {
		want := strings.Repeat("z", 1024)
		c := newR19TestClient(r19RoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(want)),
			}, nil
		}))
		status, body, ct, err := c.ProxyDesktopInput(context.Background(), "", []byte(`{"kind":"type_text"}`))
		if err != nil || status != http.StatusOK || string(body) != want || ct != "application/json" {
			t.Fatalf("got (%d, len=%d, %q, %v), want (200, 1024, application/json, nil)", status, len(body), ct, err)
		}
	})

	t.Run("error_status_body", func(t *testing.T) {
		want := `{"error":"denied"}`
		c := newR19TestClient(r19RoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusForbidden,
				Header:     http.Header{"content-type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(want)),
			}, nil
		}))
		status, body, ct, err := c.ProxyDesktopInput(context.Background(), "", []byte(`{"kind":"click"}`))
		if err != nil || status != http.StatusForbidden || string(body) != want || ct != "application/json" {
			t.Fatalf("got (%d, %q, %q, %v), want (403, %q, application/json, nil)", status, body, ct, err, want)
		}
	})
}

func TestR19FetchDesktopFrameJPEGUncachedQuery(t *testing.T) {
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0xff, 0xd9}
	var gotPath, gotQuery string
	c := newR19TestClient(r19RoundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		return &http.Response{
			StatusCode:    http.StatusOK,
			ContentLength: int64(len(jpeg)),
			Header:        http.Header{"Content-Type": {"image/jpeg"}},
			Body:          io.NopCloser(bytes.NewReader(jpeg)),
		}, nil
	}))
	out, err := c.fetchDesktopFrameJPEGUncached(context.Background(), "peer a/b", 1280, 72)
	if err != nil {
		t.Fatalf("fetchDesktopFrameJPEGUncached error: %v", err)
	}
	if !bytes.Equal(out, jpeg) {
		t.Fatalf("jpeg mismatch: got %x want %x", out, jpeg)
	}
	if gotPath != "/api/desktop/frame" {
		t.Fatalf("path = %q, want /api/desktop/frame", gotPath)
	}
	wantQuery := "raw=1&target=peer+a%2Fb&maxWidth=1280&maxDim=1280&quality=72"
	if gotQuery != wantQuery {
		t.Fatalf("query = %q, want %q", gotQuery, wantQuery)
	}
}

func BenchmarkR19ProxyDesktopInputOK(b *testing.B) {
	okBytes := []byte("{\"ok\":true}\n")
	payload := []byte(`{"kind":"mouse_move","x":0.5,"y":0.5}`)
	hdr := http.Header{"Content-Type": {"application/json"}}
	c := newR19TestClient(r19RoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     hdr,
			Body:       io.NopCloser(bytes.NewReader(okBytes)),
		}, nil
	}))
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		status, _, _, err := c.ProxyDesktopInput(ctx, "target=local", payload)
		if err != nil || status != http.StatusOK {
			b.Fatalf("status=%d err=%v", status, err)
		}
	}
}

func BenchmarkR19FetchDesktopFrameJPEGUncached(b *testing.B) {
	jpeg := bytes.Repeat([]byte{0xab}, 1024)
	hdr := http.Header{"Content-Type": {"image/jpeg"}}
	cl := int64(len(jpeg))
	_ = strconv.Itoa(len(jpeg))
	c := newR19TestClient(r19RoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode:    http.StatusOK,
			ContentLength: cl,
			Header:        hdr,
			Body:          io.NopCloser(bytes.NewReader(jpeg)),
		}, nil
	}))
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := c.fetchDesktopFrameJPEGUncached(ctx, "local", 1440, 75)
		if err != nil || len(out) != len(jpeg) {
			b.Fatalf("len=%d err=%v", len(out), err)
		}
	}
}
