// Package guestguard provides host-side UI self-protection primitives for
// temporary guest remote assistance sessions.
package guestguard

import (
	"strings"
	"sync"
	"sync/atomic"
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

// hitGuardSnapshot is an immutable view of protected rects and bundle IDs.
// Writers copy-on-write and atomically swap the pointer so per-event input
// checks are lock-free.
type hitGuardSnapshot struct {
	protectedRects     []Rect
	protectedBundleIDs map[string]struct{}
}

// HitGuard blocks remote guest input targeting protected UI regions, protected
// application windows, or synthetic kill-switch chords.
type HitGuard struct {
	mu       sync.Mutex
	snapshot atomic.Pointer[hitGuardSnapshot]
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
	g := &HitGuard{}
	g.snapshot.Store(&hitGuardSnapshot{
		protectedBundleIDs: ids,
	})
	return g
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
	cur := g.snapshot.Load()
	g.snapshot.Store(&hitGuardSnapshot{
		protectedRects:     cleaned,
		protectedBundleIDs: cur.protectedBundleIDs,
	})
	g.mu.Unlock()
}

// ProtectedRects returns a defensive copy of the currently protected rectangles.
func (g *HitGuard) ProtectedRects() []Rect {
	snap := g.snapshot.Load()
	if snap == nil || len(snap.protectedRects) == 0 {
		return nil
	}
	out := make([]Rect, len(snap.protectedRects))
	copy(out, snap.protectedRects)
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
	cur := g.snapshot.Load()
	if _, exists := cur.protectedBundleIDs[norm]; exists {
		g.mu.Unlock()
		return
	}
	nextIDs := make(map[string]struct{}, len(cur.protectedBundleIDs)+1)
	for k := range cur.protectedBundleIDs {
		nextIDs[k] = struct{}{}
	}
	nextIDs[norm] = struct{}{}
	g.snapshot.Store(&hitGuardSnapshot{
		protectedRects:     cur.protectedRects,
		protectedBundleIDs: nextIDs,
	})
	g.mu.Unlock()
}

// ShouldBlockRemoteInput reports whether a remote pointer/input event at (x, y)
// with the given focused application bundle ID must be blocked.
func (g *HitGuard) ShouldBlockRemoteInput(x, y float64, focusedBundleID string, isSynthetic bool) (blocked bool, reason string) {
	_ = isSynthetic
	snap := g.snapshot.Load()
	if snap == nil {
		return false, ""
	}

	if isProtectedBundle(snap.protectedBundleIDs, focusedBundleID) {
		return true, "protected_bundle"
	}

	for _, r := range snap.protectedRects {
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
	snap := g.snapshot.Load()
	if snap != nil && isProtectedBundle(snap.protectedBundleIDs, focusedBundleID) {
		return true, "protected_bundle"
	}
	return false, ""
}

// IsKillSwitchChord reports whether ev matches either emergency kill-switch
// chord: Ctrl+Alt+Cmd+Esc or Ctrl+Alt+Shift+K.
func IsKillSwitchChord(ev KeyEvent) bool {
	if !ev.Ctrl || !ev.Alt {
		return false
	}
	hasCmd := ev.Cmd || ev.Meta
	if hasCmd && (equalNormalized(ev.Key, "esc") || equalNormalized(ev.Key, "escape")) {
		return true
	}
	if ev.Shift && equalNormalized(ev.Key, "k") {
		return true
	}
	return false
}

func isProtectedBundle(ids map[string]struct{}, raw string) bool {
	if len(ids) == 0 || raw == "" {
		return false
	}
	start := 0
	end := len(raw)
	for start < end && raw[start] <= ' ' {
		c := raw[start]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != '\v' && c != '\f' {
			break
		}
		start++
	}
	for end > start && raw[end-1] <= ' ' {
		c := raw[end-1]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != '\v' && c != '\f' {
			break
		}
		end--
	}
	trimmed := raw[start:end]
	if trimmed == "" {
		return false
	}
	if isLowerTrimmedASCII(trimmed) {
		_, ok := ids[trimmed]
		return ok
	}
	if len(trimmed) <= 128 {
		var buf [128]byte
		for i := 0; i < len(trimmed); i++ {
			c := trimmed[i]
			if c >= 0x80 {
				_, ok := ids[normalizeToken(trimmed)]
				return ok
			}
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			buf[i] = c
		}
		_, ok := ids[string(buf[:len(trimmed)])]
		return ok
	}
	_, ok := ids[normalizeToken(trimmed)]
	return ok
}

func normalizeToken(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}
