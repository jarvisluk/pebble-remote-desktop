package server

import (
	"bytes"
	"io"
	"net/http"
	"testing"
)

type reusableBytesReader struct {
	data []byte
	pos  int
}

func (r *reusableBytesReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}

func (r *reusableBytesReader) Close() error { return nil }

func BenchmarkDecodeMeshLeaveScope(b *testing.B) {
	body := []byte(`{"scope":"self"}`)
	req := &http.Request{Method: http.MethodPost}
	rr := &reusableBytesReader{data: body}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rr.pos = 0
		req.Body = rr
		scope, err := decodeMeshLeaveScope(req)
		if err != nil || scope != "self" {
			b.Fatalf("decodeMeshLeaveScope = (%q, %v), want (\"self\", nil)", scope, err)
		}
	}
}

func TestDecodeMeshLeaveScopeVariants(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
		err  bool
	}{
		{name: "empty", body: "", want: "network"},
		{name: "empty_obj", body: "{}", want: "network"},
		{name: "network", body: `{"scope":"network"}`, want: "network"},
		{name: "self", body: `{"scope":"self"}`, want: "self"},
		{name: "padded_self", body: "  \n{\"scope\":\"self\"}\t\n", want: "self"},
		{name: "large_whitespace_self", body: bytes.NewBuffer(bytes.Repeat([]byte(" "), 300)).String() + `{"scope":"self"}`, want: "self"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := &http.Request{
				Method: http.MethodPost,
				Body:   io.NopCloser(bytes.NewBufferString(tc.body)),
			}
			got, err := decodeMeshLeaveScope(req)
			if tc.err && err == nil {
				t.Fatalf("expected error, got nil")
			}
			if !tc.err && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
