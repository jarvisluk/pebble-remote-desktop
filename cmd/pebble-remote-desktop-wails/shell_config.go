package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/jarvisluk/pebble-remote-desktop/internal/server"
)

const (
	desktopAppName     = "Pebble Remote Desktop"
	defaultListenAddr  = "127.0.0.1:0"
	defaultWindowWidth = 1160
	defaultWindowHeight = 760
	minWindowWidth     = 720
	minWindowHeight    = 520
	desktopShellCSP    = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https:; media-src 'self' data: blob:; font-src 'self' data:; connect-src 'self' ws: wss:; worker-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'"
	macShellInitJS     = "if(/Mac/.test(navigator.platform)){window.__pebbleDesktopShell=true;document.documentElement.classList.add('mac-app');}"
	winShellInitJS     = "if(/Win/i.test(navigator.platform)||/Windows/i.test(navigator.userAgent)){window.__pebbleWinShell=true;document.documentElement.classList.add('win-app');}"
)

type windowShellConfig struct {
	Frameless                         bool
	AllowSimpleEventEmit              bool
	BackgroundRGB                     [3]uint8
	DisableFramelessWindowDecorations bool
	NonClientRegionSupport            bool
	InitJS                            string
}

func windowShellConfigForOS(goos string) windowShellConfig {
	isWin := goos == "windows"
	bg := [3]uint8{255, 255, 255}
	initJS := macShellInitJS
	if isWin {
		bg = [3]uint8{23, 23, 23}
		initJS = macShellInitJS + winShellInitJS
	}
	return windowShellConfig{
		Frameless:                         isWin,
		AllowSimpleEventEmit:              isWin,
		BackgroundRGB:                     bg,
		DisableFramelessWindowDecorations: false,
		NonClientRegionSupport:            true,
		InitJS:                            initJS,
	}
}

var version = server.DefaultVersion

func defaultDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ".pebble-remote-desktop"
	}
	return filepath.Join(home, ".pebble-remote-desktop")
}

func expandHome(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

func setShellSecurityHeaders(w http.ResponseWriter, includeCSP bool) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if includeCSP {
		w.Header().Set("Content-Security-Policy", desktopShellCSP)
	}
}
