package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestShellSecurityHeaders(t *testing.T) {
	rec := httptest.NewRecorder()
	setShellSecurityHeaders(rec, true)
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q, want DENY", got)
	}
	if got := rec.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'self'") {
		t.Fatalf("CSP missing default-src: %q", got)
	}

	recNoCSP := httptest.NewRecorder()
	setShellSecurityHeaders(recNoCSP, false)
	if got := recNoCSP.Header().Get("Content-Security-Policy"); got != "" {
		t.Fatalf("expected empty CSP when includeCSP=false, got %q", got)
	}
}

func TestDefaultDataDirNonEmpty(t *testing.T) {
	if dir := defaultDataDir(); strings.TrimSpace(dir) == "" {
		t.Fatal("defaultDataDir returned empty string")
	}
}
