package archcheck

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const expectedBundleID = "com.jarvislu.pebble-remote-desktop"
const forbiddenBundleIDTypo = "com.jarvisluk.pebble-remote-desktop"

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

func TestRequiredDocsAndVersionExist(t *testing.T) {
	root := repoRoot(t)
	required := []string{
		"AGENTS.md",
		"CLAUDE.md",
		"DESIGN.md",
		"version.json",
		"Makefile",
		"scripts/sync_i18n.py",
	}
	for _, rel := range required {
		abs := filepath.Join(root, rel)
		info, err := os.Stat(abs)
		if err != nil || info.IsDir() {
			t.Fatalf("required file missing: %s", rel)
		}
	}

	raw, err := os.ReadFile(filepath.Join(root, "version.json"))
	if err != nil {
		t.Fatalf("read version.json: %v", err)
	}
	var ver struct {
		Version string `json:"version"`
		Build   int    `json:"build"`
	}
	if err := json.Unmarshal(raw, &ver); err != nil {
		t.Fatalf("parse version.json: %v", err)
	}
	if strings.TrimSpace(ver.Version) == "" {
		t.Fatal("version.json must define a non-empty version string")
	}
	if ver.Build <= 0 {
		t.Fatalf("version.json build must be > 0, got %d", ver.Build)
	}
}

func TestNoFakeBashLauncherInMakefile(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "Makefile"))
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
	content := string(raw)

	forbidden := []string{
		"pebble-remote-desktop-launcher",
		"#!/usr/bin/env bash",
		"nohup",
	}
	for _, needle := range forbidden {
		if strings.Contains(content, needle) {
			t.Errorf("Makefile contains legacy fake bash launcher token %q", needle)
		}
	}

	requiredTargets := []string{
		"web:",
		"desktop-wails:",
		"app:",
		"check-arch:",
		"check-i18n:",
		"check-web:",
		"check-native:",
		"check-ui:",
	}
	for _, target := range requiredTargets {
		if !strings.Contains(content, "\n"+target) && !strings.HasPrefix(content, target) {
			t.Errorf("Makefile missing required target %q", target)
		}
	}
	if !strings.Contains(content, "xcodebuild") {
		t.Error("Makefile 'app' target must build native macOS app via xcodebuild")
	}
}

func TestBundleIDConsistency(t *testing.T) {
	root := repoRoot(t)
	files := []string{
		"Makefile",
		"apps/apple/PebbleRemoteDesktop.xcodeproj/project.pbxproj",
	}
	for _, rel := range files {
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		content := string(raw)
		if strings.Contains(content, forbiddenBundleIDTypo) {
			t.Errorf("%s contains typo bundle ID %q; expected %q", rel, forbiddenBundleIDTypo, expectedBundleID)
		}
		if !strings.Contains(content, expectedBundleID) {
			t.Errorf("%s missing canonical bundle ID %q", rel, expectedBundleID)
		}
	}
}

func TestWailsDesktopShellLayout(t *testing.T) {
	root := repoRoot(t)
	wailsFiles := []string{
		"cmd/pebble-remote-desktop-wails/main.go",
		"cmd/pebble-remote-desktop-wails/window_darwin.go",
		"cmd/pebble-remote-desktop-wails/window_other.go",
	}
	for _, rel := range wailsFiles {
		info, err := os.Stat(filepath.Join(root, rel))
		if err != nil || info.IsDir() {
			t.Errorf("missing Wails desktop shell file: %s", rel)
		}
	}
}
