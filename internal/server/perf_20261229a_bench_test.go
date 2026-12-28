package server

import (
	"bytes"
	"io"
	"testing"
)

func BenchmarkReadSmallRequestBodyOverflow(b *testing.B) {
	payload := bytes.Repeat([]byte("a"), 2048)
	var stack [512]byte
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		out, err := readSmallRequestBody(io.NopCloser(bytes.NewReader(payload)), 64<<10, stack[:])
		if err != nil || len(out) != len(payload) {
			b.Fatalf("unexpected result: len=%d err=%v", len(out), err)
		}
	}
}

func BenchmarkReadLimitedBody(b *testing.B) {
	payload := bytes.Repeat([]byte("z"), 4096)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		out, err := readLimitedBody(bytes.NewReader(payload), 1<<20)
		if err != nil || len(out) != len(payload) {
			b.Fatalf("unexpected result: len=%d err=%v", len(out), err)
		}
	}
}
