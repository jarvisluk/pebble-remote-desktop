package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jarvisluk/pebble-remote-desktop/internal/testenv"
)

func TestMain(m *testing.M) {
	testenv.ScrubHostEnv()
	tmpHome, err := os.MkdirTemp("", "pebble-server-test-home-*")
	if err != nil {
		panic("create temp HOME for tests: " + err.Error())
	}
	prevHome, hadHome := os.LookupEnv("HOME")
	prevXDG, hadXDG := os.LookupEnv("XDG_CONFIG_HOME")
	_ = os.Setenv("HOME", tmpHome)
	_ = os.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))

	code := m.Run()

	if hadHome {
		_ = os.Setenv("HOME", prevHome)
	} else {
		_ = os.Unsetenv("HOME")
	}
	if hadXDG {
		_ = os.Setenv("XDG_CONFIG_HOME", prevXDG)
	} else {
		_ = os.Unsetenv("XDG_CONFIG_HOME")
	}
	_ = os.RemoveAll(tmpHome)
	os.Exit(code)
}

func TestTestMainIsolatesEnv(t *testing.T) {
	t.Parallel()
	home := os.Getenv("HOME")
	if home == "" {
		t.Fatal("HOME is empty under TestMain")
	}
	if !filepath.IsAbs(home) || filepath.Base(home) == "" {
		t.Fatalf("unexpected HOME=%q", home)
	}
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if want := filepath.Join(home, ".config"); xdg != want {
		t.Fatalf("XDG_CONFIG_HOME=%q, want %q", xdg, want)
	}
}

func TestEnsureMeshUpgradeReadyRequiresDataDir(t *testing.T) {
	t.Parallel()
	srv := New(Config{
		Version:  "0.1.0",
		NodeID:   "no-datadir",
		Hostname: "no-datadir.local",
	})
	defer srv.Close()

	_, _, err := srv.ensureMeshUpgradeReady()
	if err == nil {
		t.Fatal("expected error when dataDir is empty, got nil")
	}
}
