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

func TestBuildApplicationOptionsKeepsAppAliveWithoutWindows(t *testing.T) {
	opts := buildApplicationOptions(nil, nil)
	if opts.Mac.ApplicationShouldTerminateAfterLastWindowClosed {
		t.Fatal("expected Mac.ApplicationShouldTerminateAfterLastWindowClosed=false")
	}
	if !opts.Windows.DisableQuitOnLastWindowClosed {
		t.Fatal("expected Windows.DisableQuitOnLastWindowClosed=true so destroying the WebView window never exits the tray app")
	}
	if !opts.Linux.DisableQuitOnLastWindowClosed {
		t.Fatal("expected Linux.DisableQuitOnLastWindowClosed=true so destroying the WebView window never exits the tray app")
	}
}

func TestBuildWindowOptionsWithStateRestoresBoundsAndMaximisedState(t *testing.T) {
	screens := []*application.Screen{
		{
			ID:        "primary",
			IsPrimary: true,
			WorkArea:  application.Rect{X: 0, Y: 0, Width: 1920, Height: 1040},
		},
		{
			ID:        "secondary",
			IsPrimary: false,
			WorkArea:  application.Rect{X: 1920, Y: 0, Width: 2560, Height: 1400},
		},
	}

	// Default launch: centered on primary screen at default size.
	defOpts, defDeferMax := buildWindowOptionsWithState("http://127.0.0.1:7890", "windows", nil, screens)
	if defOpts.InitialPosition != application.WindowCentered {
		t.Fatalf("default InitialPosition = %v, want WindowCentered", defOpts.InitialPosition)
	}
	if defOpts.Width != defaultWindowWidth || defOpts.Height != defaultWindowHeight {
		t.Fatalf("default size = %dx%d, want %dx%d", defOpts.Width, defOpts.Height, defaultWindowWidth, defaultWindowHeight)
	}
	if defOpts.Screen != screens[0] {
		t.Fatal("expected default launch to target primary screen")
	}
	if defDeferMax || defOpts.StartState != application.WindowStateNormal {
		t.Fatalf("expected normal non-deferred state, got StartState=%v deferMax=%v", defOpts.StartState, defDeferMax)
	}

	// Saved maximized state on secondary monitor:
	// Windows defers Maximise() until WindowShow so normal bounds & screen placement apply first.
	saved := &windowState{
		X:           2120,
		Y:           160,
		Width:       1380,
		Height:      860,
		HasPosition: true,
		Maximised:   true,
	}
	winOpts, winDeferMax := buildWindowOptionsWithState("http://127.0.0.1:7890", "windows", saved, screens)
	if winOpts.InitialPosition != application.WindowXY {
		t.Fatalf("windows InitialPosition = %v, want WindowXY", winOpts.InitialPosition)
	}
	if winOpts.Screen != screens[1] {
		t.Fatal("expected saved secondary screen to be selected")
	}
	if winOpts.X != 200 || winOpts.Y != 160 || winOpts.Width != 1380 || winOpts.Height != 860 {
		t.Fatalf("windows restored geometry = (%d,%d,%dx%d), want (200,160,1380x860)", winOpts.X, winOpts.Y, winOpts.Width, winOpts.Height)
	}
	if winOpts.StartState != application.WindowStateNormal || !winDeferMax {
		t.Fatalf("windows maximized restore should defer maximise: StartState=%v deferMax=%v", winOpts.StartState, winDeferMax)
	}

	// Linux applies screen placement before StartState in Wails, so StartState=WindowStateMaximised.
	linuxOpts, linuxDeferMax := buildWindowOptionsWithState("http://127.0.0.1:7890", "linux", saved, screens)
	if linuxOpts.StartState != application.WindowStateMaximised || linuxDeferMax {
		t.Fatalf("linux maximized restore: StartState=%v deferMax=%v", linuxOpts.StartState, linuxDeferMax)
	}
	if linuxOpts.X != 200 || linuxOpts.Y != 160 || linuxOpts.Width != 1380 || linuxOpts.Height != 860 {
		t.Fatalf("linux restored geometry = (%d,%d,%dx%d), want (200,160,1380x860)", linuxOpts.X, linuxOpts.Y, linuxOpts.Width, linuxOpts.Height)
	}
}
