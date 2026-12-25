package main

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultHibernateDelay      = 5 * time.Second
	hibernateDelayEnvVar       = "PEBBLE_WAILS_HIBERNATE_DELAY"
	hibernateDelayLegacyEnvVar = "PEBBLE_HIBERNATE_DELAY"
)

// managedWindow is the minimal window lifecycle surface controlled by
// windowHibernateController.
type managedWindow interface {
	ID() uint
	Show()
	Hide()
	Focus()
	Close()
}

// resolveHibernateDelay resolves the grace period before destroying a hidden
// WebView window from PEBBLE_WAILS_HIBERNATE_DELAY (or PEBBLE_HIBERNATE_DELAY).
// Accepts Go duration strings (e.g. "2s", "500ms") or numeric seconds (e.g. "5").
func resolveHibernateDelay(getenv func(string) string) time.Duration {
	if getenv == nil {
		return defaultHibernateDelay
	}
	raw := strings.TrimSpace(getenv(hibernateDelayEnvVar))
	if raw == "" {
		raw = strings.TrimSpace(getenv(hibernateDelayLegacyEnvVar))
	}
	if raw == "" {
		return defaultHibernateDelay
	}
	if d, err := time.ParseDuration(raw); err == nil && d > 0 {
		return d
	}
	if secs, err := strconv.ParseFloat(raw, 64); err == nil && secs > 0 {
		return time.Duration(secs * float64(time.Second))
	}
	return defaultHibernateDelay
}

func defaultHibernateDelayFromEnv() time.Duration {
	return resolveHibernateDelay(os.Getenv)
}

// windowHibernateController manages lazy creation and full destruction of the
// Wails WebView window when hidden in the system tray.
//
//   - Starting hidden (--background / --hidden) creates no WebView window at
//     all, avoiding msedgewebview2.exe / WebKitWebProcess overhead completely.
//   - Closing the window hides it immediately for instant reopen within the
//     grace delay, then destroys the native WebView window once the grace
//     period expires so all browser child processes exit, followed by trimming
//     Go and OS working-set memory.
//   - Reopening from the system tray or an incoming pairing request recreates
//     the WebView window on demand.
type windowHibernateController struct {
	mu           sync.Mutex
	delay        time.Duration
	createWindow func() managedWindow
	onTrimMemory func()

	win        managedWindow
	winID      uint64
	creating   bool
	hidden     bool
	hibernated bool
	stopped    bool
	destroying map[uint]struct{}
	timer      *time.Timer
}

func newWindowHibernateController(
	startHidden bool,
	delay time.Duration,
	createWindow func() managedWindow,
	onTrimMemory func(),
) *windowHibernateController {
	if delay <= 0 {
		delay = defaultHibernateDelay
	}
	return &windowHibernateController{
		delay:        delay,
		createWindow: createWindow,
		onTrimMemory: onTrimMemory,
		hidden:       startHidden,
		hibernated:   startHidden,
		destroying:   make(map[uint]struct{}),
	}
}

// IsHibernated reports whether no WebView window currently exists.
func (c *windowHibernateController) IsHibernated() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hibernated && c.win == nil
}

// HasWindow reports whether a live WebView window instance currently exists.
func (c *windowHibernateController) HasWindow() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.win != nil
}

// CurrentWindow returns the currently live managedWindow, or nil when hibernated.
func (c *windowHibernateController) CurrentWindow() managedWindow {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.win
}

// IsHidden reports whether the window is currently hidden in the tray or hibernated.
func (c *windowHibernateController) IsHidden() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hidden || c.win == nil
}

// IsDestroying reports whether windowID is currently being closed programmatically
// for tray hibernation (so hooks can avoid sampling hidden-window bounds).
func (c *windowHibernateController) IsDestroying(windowID uint) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.destroying[windowID]
	return ok
}

// ShouldInterceptClose is called from the Wails WindowClosing hook.
// It returns true when the close was user-initiated and should be converted
// into hide-to-tray + scheduled destruction, or false when the close is a
// programmatic hibernation destroy or application shutdown that must proceed.
func (c *windowHibernateController) ShouldInterceptClose(windowID uint) bool {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return false
	}
	if _, allow := c.destroying[windowID]; allow {
		c.mu.Unlock()
		return false
	}
	c.hidden = true
	if c.timer != nil {
		c.timer.Stop()
	}
	gen := c.winID
	c.timer = time.AfterFunc(c.delay, func() {
		c.performDestroy(gen)
	})
	c.mu.Unlock()
	return true
}

func (c *windowHibernateController) performDestroy(gen uint64) {
	c.mu.Lock()
	c.timer = nil
	if c.stopped || !c.hidden || c.win == nil || c.winID != gen {
		c.mu.Unlock()
		return
	}
	w := c.win
	wid := w.ID()
	c.win = nil
	c.destroying[wid] = struct{}{}
	c.hibernated = true
	onTrim := c.onTrimMemory
	c.mu.Unlock()

	w.Close()

	c.mu.Lock()
	delete(c.destroying, wid)
	shouldTrim := !c.stopped && c.hibernated && c.win == nil && !c.creating
	c.mu.Unlock()

	if shouldTrim && onTrim != nil {
		onTrim()
	}
}

// ShowWindow cancels any pending destruction, creates a fresh WebView window if
// none exists, and shows + focuses the window.
func (c *windowHibernateController) ShowWindow() {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return
	}
	c.hidden = false
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	if c.win != nil {
		w := c.win
		c.mu.Unlock()
		w.Show()
		w.Focus()
		return
	}
	if c.creating {
		// Another goroutine is already creating and showing the window.
		c.mu.Unlock()
		return
	}
	createFn := c.createWindow
	if createFn == nil {
		c.mu.Unlock()
		return
	}
	c.creating = true
	c.winID++
	c.mu.Unlock()

	w := createFn()

	c.mu.Lock()
	c.creating = false
	if w == nil {
		c.mu.Unlock()
		return
	}
	if c.stopped {
		wid := w.ID()
		c.destroying[wid] = struct{}{}
		c.mu.Unlock()
		w.Close()
		c.mu.Lock()
		delete(c.destroying, wid)
		c.mu.Unlock()
		return
	}
	c.win = w
	c.hibernated = false
	wasHidden := c.hidden
	c.mu.Unlock()

	if !wasHidden {
		w.Show()
		w.Focus()
	}
}

// Stop marks the controller as shutting down and cancels any pending destroy
// timer so application shutdown closes any remaining window without interception.
func (c *windowHibernateController) Stop() {
	c.mu.Lock()
	c.stopped = true
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	c.mu.Unlock()
}
