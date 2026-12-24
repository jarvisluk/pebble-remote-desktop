package main

import (
	"sync"
	"time"
)

const (
	hibernateBlankURL     = "about:blank"
	defaultHibernateDelay = 5 * time.Second
)

// windowHibernateController releases WebView renderer/GPU memory when the Wails
// window is hidden in the system tray by navigating the hidden WebView to
// about:blank after a short grace delay, and restores the live UI URL on reopen.
type windowHibernateController struct {
	mu          sync.Mutex
	uiURL       string
	delay       time.Duration
	setURL      func(string)
	onHibernate func()

	hidden     bool
	hibernated bool
	stopped    bool
	timer      *time.Timer
}

func newWindowHibernateController(
	uiURL string,
	startHidden bool,
	delay time.Duration,
	setURL func(string),
	onHibernate func(),
) *windowHibernateController {
	if delay <= 0 {
		delay = defaultHibernateDelay
	}
	return &windowHibernateController{
		uiURL:       uiURL,
		delay:       delay,
		setURL:      setURL,
		onHibernate: onHibernate,
		hidden:      startHidden,
		hibernated:  startHidden,
	}
}

// InitialURL returns about:blank when launched hidden in the tray so the
// embedded WebView never boots React/WebCodecs/SSE until the user opens it.
func (c *windowHibernateController) InitialURL() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.hibernated {
		return hibernateBlankURL
	}
	return c.uiURL
}

// IsHibernated reports whether the hidden WebView is currently parked on about:blank.
func (c *windowHibernateController) IsHibernated() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hibernated
}

// OnWindowHide records that the window was hidden to the tray and schedules
// WebView hibernation after the configured grace delay.
func (c *windowHibernateController) OnWindowHide() {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return
	}
	c.hidden = true
	if c.hibernated {
		c.mu.Unlock()
		return
	}
	if c.timer != nil {
		c.timer.Stop()
	}
	c.timer = time.AfterFunc(c.delay, c.performHibernate)
	c.mu.Unlock()
}

func (c *windowHibernateController) performHibernate() {
	c.mu.Lock()
	c.timer = nil
	if c.stopped || !c.hidden || c.hibernated {
		c.mu.Unlock()
		return
	}
	c.hibernated = true
	setURL := c.setURL
	onHibernate := c.onHibernate
	c.mu.Unlock()

	if setURL != nil {
		setURL(hibernateBlankURL)
	}
	if onHibernate != nil {
		onHibernate()
	}
}

// OnWindowShow cancels any pending hibernation and reloads the live UI URL if
// the WebView was hibernated while in the system tray.
func (c *windowHibernateController) OnWindowShow() {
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
	wasHibernated := c.hibernated
	c.hibernated = false
	setURL := c.setURL
	uiURL := c.uiURL
	c.mu.Unlock()

	if wasHibernated && setURL != nil {
		setURL(uiURL)
	}
}

// Stop cancels any pending hibernation timer on application shutdown.
func (c *windowHibernateController) Stop() {
	c.mu.Lock()
	c.stopped = true
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	c.mu.Unlock()
}
