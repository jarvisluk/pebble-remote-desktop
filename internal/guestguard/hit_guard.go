// Package guestguard provides host-side UI self-protection primitives for
// temporary guest remote assistance sessions.
package guestguard

import (
	"strings"
	"sync"
)

// Rect represents a screen-space rectangle in logical points or pixels.
type Rect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// IsEmpty reports whether the rectangle has zero or negative area.
func (r Rect) IsEmpty() bool {
	return r.W <= 0 || r.H <= 0
}

// Contains reports whether the point (x, y) lies inside or on the boundary of r.
func (r Rect) Contains(x, y float64) bool {
	if r.IsEmpty() {
		return false
	}
	return x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H
}

// KeyEvent represents a keyboard input event evaluated for blocked shortcuts.
type KeyEvent struct {
	Key   string
	Ctrl  bool
	Alt   bool
	Cmd   bool
	Meta  bool
	Shift bool
}

// DefaultProtectedBundleIDs lists the Pebble app itself and macOS system
// security/permission prompt bundle IDs that remote guest input must never control.
var DefaultProtectedBundleIDs = []string{
	"com.jarvislu.pebble-remote-desktop",
	"com.jarvislu.pebble-remote-desktop.dev",
	"com.apple.UserNotificationCenter",
	"com.apple.SecurityAgent",
	"com.apple.CoreServicesUIAgent",
	"com.apple.LocalAuthentication.UIAgent",
	"com.apple.systempreferences",
}

// HitGuard blocks remote guest input targeting protected UI regions, protected
// application windows, or synthetic kill-switch chords.
type HitGuard struct {
	mu                 sync.RWMutex
	protectedRects     []Rect
	protectedBundleIDs map[string]struct{}
}

// NewHitGuard creates a HitGuard initialized with DefaultProtectedBundleIDs
// plus any additional bundle IDs provided by the caller.
func NewHitGuard(extraBundleIDs ...string) *HitGuard {
	ids := make(map[string]struct{}, len(DefaultProtectedBundleIDs)+len(extraBundleIDs))
	for _, id := range DefaultProtectedBundleIDs {
		if norm := normalizeToken(id); norm != "" {
			ids[norm] = struct{}{}
		}
	}
	for _, id := range extraBundleIDs {
		if norm := normalizeToken(id); norm != "" {
			ids[norm] = struct{}{}
		}
	}
	return &HitGuard{
		protectedBundleIDs: ids,
	}
}

// UpdateProtectedRects replaces the current set of protected window rectangles
// (for example: Pebble main window, Vault window, permission prompts, floating security bar).
func (g *HitGuard) UpdateProtectedRects(rects []Rect) {
	cleaned := make([]Rect, 0, len(rects))
	for _, r := range rects {
		if !r.IsEmpty() {
			cleaned = append(cleaned, r)
		}
	}
	g.mu.Lock()
	g.protectedRects = cleaned
	g.mu.Unlock()
}

// ProtectedRects returns a defensive copy of the currently protected rectangles.
func (g *HitGuard) ProtectedRects() []Rect {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if len(g.protectedRects) == 0 {
		return nil
	}
	out := make([]Rect, len(g.protectedRects))
	copy(out, g.protectedRects)
	return out
}

// AddProtectedBundleID registers an additional bundle ID whose windows must
// block remote guest input when focused.
func (g *HitGuard) AddProtectedBundleID(bundleID string) {
	norm := normalizeToken(bundleID)
	if norm == "" {
		return
	}
	g.mu.Lock()
	g.protectedBundleIDs[norm] = struct{}{}
	g.mu.Unlock()
}

// ShouldBlockRemoteInput reports whether a remote pointer/input event at (x, y)
// with the given focused application bundle ID must be blocked.
func (g *HitGuard) ShouldBlockRemoteInput(x, y float64, focusedBundleID string, isSynthetic bool) (blocked bool, reason string) {
	_ = isSynthetic
	normBundle := normalizeToken(focusedBundleID)

	g.mu.RLock()
	defer g.mu.RUnlock()

	if normBundle != "" {
		if _, ok := g.protectedBundleIDs[normBundle]; ok {
			return true, "protected_bundle"
		}
	}

	for _, r := range g.protectedRects {
		if r.Contains(x, y) {
			return true, "protected_rect"
		}
	}

	return false, ""
}

// ShouldBlockRemoteKeyEvent reports whether a remote keyboard event must be
// blocked due to a protected focused bundle or a synthetic kill-switch chord.
func (g *HitGuard) ShouldBlockRemoteKeyEvent(ev KeyEvent, focusedBundleID string, isSynthetic bool) (blocked bool, reason string) {
	if isSynthetic && IsKillSwitchChord(ev) {
		return true, "synthetic_kill_switch"
	}
	normBundle := normalizeToken(focusedBundleID)
	if normBundle != "" {
		g.mu.RLock()
		_, ok := g.protectedBundleIDs[normBundle]
		g.mu.RUnlock()
		if ok {
			return true, "protected_bundle"
		}
	}
	return false, ""
}

// IsKillSwitchChord reports whether ev matches either emergency kill-switch
// chord: Ctrl+Alt+Cmd+Esc or Ctrl+Alt+Shift+K.
func IsKillSwitchChord(ev KeyEvent) bool {
	key := normalizeToken(ev.Key)
	hasCmd := ev.Cmd || ev.Meta
	if ev.Ctrl && ev.Alt && hasCmd && (key == "esc" || key == "escape") {
		return true
	}
	if ev.Ctrl && ev.Alt && ev.Shift && key == "k" {
		return true
	}
	return false
}

func normalizeToken(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}
