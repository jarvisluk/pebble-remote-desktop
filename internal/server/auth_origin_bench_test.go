package server

import (
	"net"
	"strings"
	"testing"
)

func legacyNormalizeOriginHostPort(scheme, rawHost string) string {
	host := strings.ToLower(strings.TrimSpace(rawHost))
	if host == "" {
		return ""
	}
	h, port, err := net.SplitHostPort(host)
	if err != nil {
		h = strings.Trim(host, "[]")
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return net.JoinHostPort(strings.ToLower(strings.TrimSpace(h)), strings.TrimSpace(port))
}

func TestNormalizeOriginHostPortParity(t *testing.T) {
	cases := [][2]string{
		{"http", ""},
		{"https", "   "},
		{"http", "localhost"},
		{"https", "localhost"},
		{"http", "localhost:3789"},
		{"https", "Example.COM:8443"},
		{"https", " 127.0.0.1:43237 "},
		{"http", "[::1]:8080"},
		{"https", "[::1]"},
		{"https", "::1"},
		{"http", "2001:db8::1"},
	}
	for _, tc := range cases {
		want := legacyNormalizeOriginHostPort(tc[0], tc[1])
		got := normalizeOriginHostPort(tc[0], tc[1])
		if got != want {
			t.Fatalf("normalizeOriginHostPort(%q, %q) = %q, want %q", tc[0], tc[1], got, want)
		}
	}
}

var sinkNormHost string

func BenchmarkNormalizeOriginHostPort_Before(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		sinkNormHost = legacyNormalizeOriginHostPort("https", "localhost:43237")
	}
}

func BenchmarkNormalizeOriginHostPort_After(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		sinkNormHost = normalizeOriginHostPort("https", "localhost:43237")
	}
}
