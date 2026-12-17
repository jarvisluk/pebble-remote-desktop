package main

import "testing"

func TestAutostartPrefsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if p := loadAutostartPrefs(dir); !p.StartWithoutWindow {
		t.Fatal("expected default StartWithoutWindow=true")
	}
	if err := saveAutostartPrefs(dir, autostartPrefs{StartWithoutWindow: false}); err != nil {
		t.Fatalf("saveAutostartPrefs: %v", err)
	}
	if p := loadAutostartPrefs(dir); p.StartWithoutWindow {
		t.Fatal("expected persisted StartWithoutWindow=false")
	}
}

func TestFormatAutostartExecLine(t *testing.T) {
	if got := formatAutostartExecLine(`/usr/bin/pebble-remote-desktop`, true); got != `"/usr/bin/pebble-remote-desktop" --background` {
		t.Fatalf("got %q", got)
	}
	if got := formatAutostartExecLine(`/usr/bin/pebble-remote-desktop`, false); got != `"/usr/bin/pebble-remote-desktop"` {
		t.Fatalf("got %q", got)
	}
}
