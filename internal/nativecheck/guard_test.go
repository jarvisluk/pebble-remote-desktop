package nativecheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not locate repo root containing go.mod")
		}
		dir = parent
	}
}

func TestAppleProjectBundleIDClean(t *testing.T) {
	root := repoRoot(t)
	pbx := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop.xcodeproj", "project.pbxproj")
	raw, err := os.ReadFile(pbx)
	if err != nil {
		t.Fatalf("read project.pbxproj: %v", err)
	}
	content := string(raw)
	if strings.Contains(content, "com.jarvisluk.") {
		t.Error("project.pbxproj contains typo bundle prefix com.jarvisluk.; expected com.jarvislu.")
	}
	if !strings.Contains(content, "com.jarvislu.pebble-remote-desktop") {
		t.Error("project.pbxproj missing canonical bundle ID com.jarvislu.pebble-remote-desktop")
	}
}
