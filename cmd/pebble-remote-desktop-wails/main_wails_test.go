//go:build wails

package main

import (
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestBuildWindowOptionsWindows(t *testing.T) {
	opts := buildWindowOptions("http://127.0.0.1:7890", "windows")
	if !opts.Frameless {
		t.Fatal("expected Frameless=true for windows")
	}
	if !opts.AllowSimpleEventEmit {
		t.Fatal("expected AllowSimpleEventEmit=true for windows")
	}
	wantBG := application.NewRGB(23, 23, 23)
	if opts.BackgroundColour != wantBG {
		t.Fatalf("BackgroundColour = %+v, want %+v", opts.BackgroundColour, wantBG)
	}
	if opts.Windows.Theme != application.SystemDefault {
		t.Fatalf("Windows.Theme = %v, want SystemDefault", opts.Windows.Theme)
	}
	if opts.Windows.DisableFramelessWindowDecorations {
		t.Fatal("expected Windows.DisableFramelessWindowDecorations=false")
	}
	if !opts.Windows.NonClientRegionSupport {
		t.Fatal("expected Windows.NonClientRegionSupport=true")
	}
	if !strings.Contains(opts.JS, "win-app") {
		t.Fatalf("JS missing win-app: %q", opts.JS)
	}
	if len(appIcon) == 0 || len(trayColorIcon) == 0 || len(trayMacTemplateIcon) == 0 {
		t.Fatal("expected embedded Wails app and tray icons to be non-empty")
	}
}
