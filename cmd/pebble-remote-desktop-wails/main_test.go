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

func TestWindowShellConfigForWindows(t *testing.T) {
	cfg := windowShellConfigForOS("windows")
	if !cfg.Frameless {
		t.Fatal("expected Frameless=true on windows")
	}
	if !cfg.AllowSimpleEventEmit {
		t.Fatal("expected AllowSimpleEventEmit=true on windows")
	}
	wantBG := [3]uint8{23, 23, 23}
	if cfg.BackgroundRGB != wantBG {
		t.Fatalf("BackgroundRGB = %v, want %v", cfg.BackgroundRGB, wantBG)
	}
	if cfg.DisableFramelessWindowDecorations {
		t.Fatal("expected DisableFramelessWindowDecorations=false to preserve Win11 rounded corners & shadow")
	}
	if !cfg.NonClientRegionSupport {
		t.Fatal("expected NonClientRegionSupport=true on windows")
	}
	if !strings.Contains(cfg.InitJS, "win-app") || !strings.Contains(cfg.InitJS, "__pebbleWinShell") {
		t.Fatalf("windows InitJS missing win-app shell injection: %q", cfg.InitJS)
	}
	if !strings.Contains(cfg.InitJS, "mac-app") {
		t.Fatalf("windows InitJS should retain mac-app guard: %q", cfg.InitJS)
	}
}

func TestWindowShellConfigForDarwin(t *testing.T) {
	cfg := windowShellConfigForOS("darwin")
	if cfg.Frameless {
		t.Fatal("expected Frameless=false on darwin")
	}
	if cfg.AllowSimpleEventEmit {
		t.Fatal("expected AllowSimpleEventEmit=false on darwin")
	}
	wantBG := [3]uint8{255, 255, 255}
	if cfg.BackgroundRGB != wantBG {
		t.Fatalf("BackgroundRGB = %v, want %v", cfg.BackgroundRGB, wantBG)
	}
	if !strings.Contains(cfg.InitJS, "mac-app") {
		t.Fatalf("darwin InitJS missing mac-app class: %q", cfg.InitJS)
	}
}
