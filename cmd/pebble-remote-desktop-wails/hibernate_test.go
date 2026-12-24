package main

import (
	"sync"
	"testing"
	"time"
)

func TestWindowHibernateControllerStartHiddenUsesBlankURLAndRestoresOnShow(t *testing.T) {
	var urls []string
	var mu sync.Mutex
	ctrl := newWindowHibernateController(
		"http://127.0.0.1:7890",
		true,
		20*time.Millisecond,
		func(u string) {
			mu.Lock()
			urls = append(urls, u)
			mu.Unlock()
		},
		nil,
	)
	defer ctrl.Stop()

	if got := ctrl.InitialURL(); got != hibernateBlankURL {
		t.Fatalf("InitialURL = %q, want %q", got, hibernateBlankURL)
	}
	if !ctrl.IsHibernated() {
		t.Fatal("expected startHidden controller to begin hibernated")
	}

	ctrl.OnWindowShow()
	if ctrl.IsHibernated() {
		t.Fatal("expected controller to exit hibernated state on show")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(urls) != 1 || urls[0] != "http://127.0.0.1:7890" {
		t.Fatalf("expected restore URL call, got %v", urls)
	}
}

func TestWindowHibernateControllerHideTriggersHibernateAndCancelOnQuickReopen(t *testing.T) {
	hibernatedCh := make(chan string, 2)
	trimCh := make(chan struct{}, 2)

	ctrl := newWindowHibernateController(
		"http://127.0.0.1:7890",
		false,
		25*time.Millisecond,
		func(u string) { hibernatedCh <- u },
		func() { trimCh <- struct{}{} },
	)
	defer ctrl.Stop()

	if got := ctrl.InitialURL(); got != "http://127.0.0.1:7890" {
		t.Fatalf("InitialURL = %q, want live UI URL", got)
	}

	// Quick hide + show before delay must cancel hibernation.
	ctrl.OnWindowHide()
	ctrl.OnWindowShow()
	if ctrl.IsHibernated() {
		t.Fatal("expected quick reopen to cancel hibernation")
	}

	// Sustained hide must navigate to about:blank and invoke trim callback.
	ctrl.OnWindowHide()
	select {
	case got := <-hibernatedCh:
		if got != hibernateBlankURL {
			t.Fatalf("hibernated URL = %q, want %q", got, hibernateBlankURL)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for hibernation URL navigation")
	}
	select {
	case <-trimCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for hibernation memory trim callback")
	}
	if !ctrl.IsHibernated() {
		t.Fatal("expected controller to report hibernated")
	}

	// Reopening after hibernation must reload live UI URL.
	ctrl.OnWindowShow()
	select {
	case got := <-hibernatedCh:
		if got != "http://127.0.0.1:7890" {
			t.Fatalf("reopened URL = %q, want live UI URL", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for reopen URL navigation")
	}
}
