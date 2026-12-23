package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

var (
	sharedDaemonBinOnce sync.Once
	sharedDaemonBinDir  string
	sharedDaemonBinPath string
	sharedDaemonBinErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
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
