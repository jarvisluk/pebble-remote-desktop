package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/jarvisluk/pebble-remote-desktop/internal/testenv"
)

var (
	sharedDaemonBinOnce sync.Once
	sharedDaemonBinDir  string
	sharedDaemonBinPath string
	sharedDaemonBinErr  error

	hostHome    string
	hadHostHome bool
)

func TestMain(m *testing.M) {
	var tmpHome string
	if os.Getenv("PEBBLE_PERM_PROBE_CHILD") != "1" {
		testenv.ScrubHostEnv()
		hostHome, hadHostHome = os.LookupEnv("HOME")
		var err error
		tmpHome, err = os.MkdirTemp("", "prd-cmd-test-home-*")
		if err != nil {
			panic("create temp HOME for tests: " + err.Error())
		}
		_ = os.Setenv("HOME", tmpHome)
		_ = os.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	}

	code := m.Run()
	if tmpHome != "" {
		_ = os.RemoveAll(tmpHome)
	}
	if sharedDaemonBinDir != "" {
		_ = os.RemoveAll(sharedDaemonBinDir)
	}
	os.Exit(code)
}

func sharedDaemonBinary(t *testing.T) string {
	t.Helper()
	sharedDaemonBinOnce.Do(func() {
		dir, err := os.MkdirTemp("", "prd-test-bin-*")
		if err != nil {
			sharedDaemonBinErr = fmt.Errorf("create temp bin dir: %w", err)
			return
		}
		binName := "pebble-remote-desktop"
		if runtime.GOOS == "windows" {
			binName += ".exe"
		}
		bin := filepath.Join(dir, binName)
		buildCmd := exec.Command("go", "build", "-o", bin, ".")
		if hadHostHome {
			buildCmd.Env = append(os.Environ(), "HOME="+hostHome)
		}
		if out, err := buildCmd.CombinedOutput(); err != nil {
			_ = os.RemoveAll(dir)
			sharedDaemonBinErr = fmt.Errorf("build pebble-remote-desktop: %w\n%s", err, string(out))
			return
		}
		sharedDaemonBinDir = dir
		sharedDaemonBinPath = bin
	})
	if sharedDaemonBinErr != nil {
		t.Fatalf("%v", sharedDaemonBinErr)
	}
	return sharedDaemonBinPath
}
