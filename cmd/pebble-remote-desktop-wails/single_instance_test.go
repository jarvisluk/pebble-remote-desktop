package main

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestSingleInstancePrimaryAndSecondaryWakeup(t *testing.T) {
	stateDir := t.TempDir()

	primary, isPrimary, err := acquireSingleInstance(stateDir, singleInstanceOptions{
		Getenv: func(string) string { return "" },
	})
	if err != nil {
		t.Fatalf("primary acquireSingleInstance failed: %v", err)
	}
	if !isPrimary || primary == nil {
		t.Fatalf("expected primary instance lock, got isPrimary=%v guard=%v", isPrimary, primary)
	}
	defer primary.Close()

	wokeCh := make(chan singleInstanceWakeRequest, 1)
	primary.SetWakeHandler(func(req singleInstanceWakeRequest) {
		wokeCh <- req
	})

	secGuard, secPrimary, secErr := acquireSingleInstance(stateDir, singleInstanceOptions{
		StartHidden:   false,
		Args:          []string{"--open-computers"},
		NotifyTimeout: time.Second,
		Getenv:        func(string) string { return "" },
	})
	if secPrimary || secGuard != nil {
		t.Fatalf("expected secondary launch to be rejected as non-primary, got isPrimary=%v guard=%v", secPrimary, secGuard)
	}
	if secErr != nil {
		t.Fatalf("expected secondary wakeup to succeed, got err=%v", secErr)
	}

	select {
	case req := <-wokeCh:
		if req.Action != "show" || req.StartHidden {
			t.Fatalf("unexpected wake request: %+v", req)
		}
		if req.Token != "" {
			t.Fatal("wake callback must not expose raw IPC secret token")
		}
		if len(req.Args) != 1 || req.Args[0] != "--open-computers" {
			t.Fatalf("forwarded args = %v, want [--open-computers]", req.Args)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for primary wakeup callback")
	}
}

func TestSingleInstanceWakesHibernatedTrayWindow(t *testing.T) {
	stateDir := t.TempDir()

	primary, isPrimary, err := acquireSingleInstance(stateDir, singleInstanceOptions{
		StartHidden: true,
		Getenv:      func(string) string { return "" },
	})
	if err != nil || !isPrimary || primary == nil {
		t.Fatalf("primary acquire failed: isPrimary=%v err=%v", isPrimary, err)
	}
	defer primary.Close()

	destroyedCh := make(chan uint, 4)
	shownCh := make(chan uint, 4)
	var nextID atomic.Uint64
	var ctrl *windowHibernateController

	ctrl = newWindowHibernateController(
		true, // start hibernated in tray (zero WebView windows)
		20*time.Millisecond,
		func() managedWindow {
			id := uint(nextID.Add(1))
			fw := &fakeManagedWindow{
				id:        id,
				closeHook: ctrl.ShouldInterceptClose,
				closedCh:  destroyedCh,
			}
			return fw
		},
		nil,
	)
	defer ctrl.Stop()

	primary.SetWakeHandler(func(req singleInstanceWakeRequest) {
		if !req.StartHidden {
			ctrl.ShowWindow()
			if cur := ctrl.CurrentWindow(); cur != nil {
				shownCh <- cur.ID()
			}
		}
	})

	if !ctrl.IsHibernated() || ctrl.HasWindow() {
		t.Fatal("expected primary to start hibernated with zero windows")
	}

	// Second launch in foreground must lazily create & focus window #1 from hidden startup.
	_, secPrimary, secErr := acquireSingleInstance(stateDir, singleInstanceOptions{
		StartHidden:   false,
		NotifyTimeout: time.Second,
		Getenv:        func(string) string { return "" },
	})
	if secPrimary || secErr != nil {
		t.Fatalf("second launch failed: isPrimary=%v err=%v", secPrimary, secErr)
	}
	select {
	case id := <-shownCh:
		if id != 1 {
			t.Fatalf("first recreated window ID = %d, want 1", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for hibernated startup window to open")
	}

	// User closes window #1 -> hides and destroys WebView after grace period.
	w1 := ctrl.CurrentWindow().(*fakeManagedWindow)
	w1.SimulateUserClose()
	select {
	case gotID := <-destroyedCh:
		if gotID != 1 {
			t.Fatalf("destroyed window ID = %d, want 1", gotID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for window #1 to hibernate/destroy")
	}
	if !ctrl.IsHibernated() || ctrl.HasWindow() {
		t.Fatal("expected hibernated state after tray destroy")
	}

	// Third launch must recreate brand-new window #2 from fully destroyed WebView state.
	_, thirdPrimary, thirdErr := acquireSingleInstance(stateDir, singleInstanceOptions{
		StartHidden:   false,
		NotifyTimeout: time.Second,
		Getenv:        func(string) string { return "" },
	})
	if thirdPrimary || thirdErr != nil {
		t.Fatalf("third launch failed: isPrimary=%v err=%v", thirdPrimary, thirdErr)
	}
	select {
	case id := <-shownCh:
		if id != 2 {
			t.Fatalf("recreated window ID after hibernation = %d, want 2", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for window #2 recreation from hibernated tray state")
	}
	w2 := ctrl.CurrentWindow().(*fakeManagedWindow)
	shown, _, focused, _, destroyed := w2.stats()
	if shown == 0 || focused == 0 || destroyed {
		t.Fatalf("unexpected window #2 stats: shown=%d focused=%d destroyed=%v", shown, focused, destroyed)
	}
}

func TestSingleInstanceSecondaryStartHiddenDoesNotWakeWindow(t *testing.T) {
	stateDir := t.TempDir()

	primary, isPrimary, err := acquireSingleInstance(stateDir, singleInstanceOptions{
		StartHidden: true,
		Getenv:      func(string) string { return "" },
	})
	if err != nil || !isPrimary || primary == nil {
		t.Fatalf("primary acquire failed: isPrimary=%v err=%v", isPrimary, err)
	}
	defer primary.Close()

	var wakeCalls atomic.Int32
	primary.SetWakeHandler(func(singleInstanceWakeRequest) {
		wakeCalls.Add(1)
	})

	_, secPrimary, secErr := acquireSingleInstance(stateDir, singleInstanceOptions{
		StartHidden:   true,
		NotifyTimeout: time.Second,
		Getenv:        func(string) string { return "" },
	})
	if secPrimary {
		t.Fatal("expected hidden secondary launch to be non-primary")
	}
	if secErr != nil {
		t.Fatalf("expected hidden secondary ping to succeed, got %v", secErr)
	}
	if got := wakeCalls.Load(); got != 0 {
		t.Fatalf("wakeHandler called %d times for hidden secondary launch, want 0", got)
	}
}

func TestSingleInstanceQueuesEarlyWakeBeforeHandlerRegistered(t *testing.T) {
	stateDir := t.TempDir()

	primary, isPrimary, err := acquireSingleInstance(stateDir, singleInstanceOptions{
		Getenv: func(string) string { return "" },
	})
	if err != nil || !isPrimary || primary == nil {
		t.Fatalf("primary acquire failed: isPrimary=%v err=%v", isPrimary, err)
	}
	defer primary.Close()

	// Secondary launches while primary is still initializing (before SetWakeHandler).
	_, secPrimary, secErr := acquireSingleInstance(stateDir, singleInstanceOptions{
		StartHidden:   false,
		Args:          []string{"--early"},
		NotifyTimeout: time.Second,
		Getenv:        func(string) string { return "" },
	})
	if secPrimary || secErr != nil {
		t.Fatalf("early secondary wakeup failed: isPrimary=%v err=%v", secPrimary, secErr)
	}

	deliveredCh := make(chan singleInstanceWakeRequest, 1)
	primary.SetWakeHandler(func(req singleInstanceWakeRequest) {
		deliveredCh <- req
	})

	select {
	case req := <-deliveredCh:
		if len(req.Args) != 1 || req.Args[0] != "--early" {
			t.Fatalf("replayed early wake args = %v, want [--early]", req.Args)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected queued early wakeup to be delivered immediately on SetWakeHandler")
	}
}

func TestSingleInstanceRejectsInvalidTokenAndNonLoopback(t *testing.T) {
	stateDir := t.TempDir()

	primary, isPrimary, err := acquireSingleInstance(stateDir, singleInstanceOptions{
		Getenv: func(string) string { return "" },
	})
	if err != nil || !isPrimary || primary == nil {
		t.Fatalf("primary acquire failed: isPrimary=%v err=%v", isPrimary, err)
	}
	defer primary.Close()

	var wakeCalls atomic.Int32
	primary.SetWakeHandler(func(singleInstanceWakeRequest) {
		wakeCalls.Add(1)
	})

	ep, err := readSingleInstanceEndpoint(primary.EndpointPath())
	if err != nil {
		t.Fatalf("read endpoint: %v", err)
	}

	if err := sendSingleInstanceWakeRequest(ep.Addr, singleInstanceWakeRequest{
		Token:  "deadbeef-wrong-token",
		Action: "show",
	}); err == nil {
		t.Fatal("expected invalid token to be rejected")
	}
	if got := wakeCalls.Load(); got != 0 {
		t.Fatalf("invalid token triggered wakeHandler %d times", got)
	}

	if err := sendSingleInstanceWakeRequest("192.0.2.1:7890", singleInstanceWakeRequest{
		Token:  ep.Token,
		Action: "show",
	}); err == nil {
		t.Fatal("expected non-loopback IPC host to be rejected")
	}
}

func TestSingleInstanceReacquireAfterClose(t *testing.T) {
	stateDir := t.TempDir()

	first, isPrimary, err := acquireSingleInstance(stateDir, singleInstanceOptions{
		Getenv: func(string) string { return "" },
	})
	if err != nil || !isPrimary || first == nil {
		t.Fatalf("first acquire failed: isPrimary=%v err=%v", isPrimary, err)
	}
	epPath := first.EndpointPath()
	first.Close()

	if _, statErr := os.Stat(epPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected endpoint metadata %s to be removed on Close, statErr=%v", epPath, statErr)
	}

	second, isSecondPrimary, err := acquireSingleInstance(stateDir, singleInstanceOptions{
		Getenv: func(string) string { return "" },
	})
	if err != nil || !isSecondPrimary || second == nil {
		t.Fatalf("reacquire after Close failed: isPrimary=%v err=%v", isSecondPrimary, err)
	}
	defer second.Close()
}

func TestSingleInstanceBypassEnv(t *testing.T) {
	stateDir := t.TempDir()

	guard, isPrimary, err := acquireSingleInstance(stateDir, singleInstanceOptions{
		Getenv: func(k string) string {
			if k == singleInstanceAllowMultiEnvVar {
				return "1"
			}
			return ""
		},
	})
	if err != nil || !isPrimary || guard != nil {
		t.Fatalf("expected bypass env to skip lock, got guard=%v isPrimary=%v err=%v", guard, isPrimary, err)
	}
	if _, statErr := os.Stat(filepath.Join(stateDir, singleInstanceLockFileName)); !os.IsNotExist(statErr) {
		t.Fatalf("expected no lock file created when bypassed, statErr=%v", statErr)
	}
}
