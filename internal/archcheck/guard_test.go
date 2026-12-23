package archcheck

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jarvisluk/pebble-kit/checkkit"
)

const expectedBundleID = "com.jarvislu.pebble-remote-desktop"
const forbiddenBundleIDTypo = "com.jarvisluk.pebble-remote-desktop"

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := checkkit.FindRepoRoot(".")
	if err != nil {
		t.Fatalf("repoRoot: %v", err)
	}
	return root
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
		"scripts/sync_icons.py",
		"scripts/icons.manifest.json",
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

func TestAgentsDocsRulesLinksComplete(t *testing.T) {
	root := repoRoot(t)
	agentsRaw, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
	if err != nil {
		t.Fatalf("read AGENTS.md: %v", err)
	}
	agentsText := string(agentsRaw)

	rulesDir := filepath.Join(root, "docs", "rules")
	entries, err := os.ReadDir(rulesDir)
	if err != nil {
		t.Fatalf("read docs/rules: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("docs/rules/ must contain rule documents")
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		relLink := "docs/rules/" + entry.Name()
		if !strings.Contains(agentsText, relLink) {
			t.Errorf("AGENTS.md does not link to %s", relLink)
		}
	}

	linkRE := regexp.MustCompile(`docs/rules/[A-Za-z0-9_.-]+\.md`)
	for _, m := range linkRE.FindAllString(agentsText, -1) {
		if _, err := os.Stat(filepath.Join(root, m)); err != nil {
			t.Errorf("AGENTS.md links to missing rule doc %s", m)
		}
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
		"test-web:",
		"desktop-wails:",
		"verify-wails:",
		"app:",
		"check-arch:",
		"check-i18n:",
		"check-web:",
		"check-native:",
		"check-icons:",
		"check-web-layout:",
		"check-ui:",
		"worktree-bootstrap:",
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
		"apps/apple/Config/Signing.xcconfig",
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
	pbxRel := "apps/apple/PebbleRemoteDesktop.xcodeproj/project.pbxproj"
	pbxRaw, err := os.ReadFile(filepath.Join(root, pbxRel))
	if err != nil {
		t.Fatalf("read %s: %v", pbxRel, err)
	}
	if strings.Contains(string(pbxRaw), forbiddenBundleIDTypo) {
		t.Errorf("%s contains typo bundle ID %q; expected %q", pbxRel, forbiddenBundleIDTypo, expectedBundleID)
	}
	if !strings.Contains(string(pbxRaw), `"$(APP_BUNDLE_ID)"`) {
		t.Errorf("%s must reference $(APP_BUNDLE_ID) from Signing.xcconfig", pbxRel)
	}
}

func TestWailsDesktopShellLayout(t *testing.T) {
	root := repoRoot(t)
	wailsFiles := []string{
		"cmd/pebble-remote-desktop-wails/main.go",
		"cmd/pebble-remote-desktop-wails/autostart.go",
	}
	for _, rel := range wailsFiles {
		info, err := os.Stat(filepath.Join(root, rel))
		if err != nil || info.IsDir() {
			t.Errorf("missing Wails desktop shell file: %s", rel)
		}
	}
	if raw, err := os.ReadFile(filepath.Join(root, "cmd/pebble-remote-desktop-wails/autostart.go")); err != nil || !strings.Contains(string(raw), "github.com/jarvisluk/pebble-kit/wailskit") {
		t.Errorf("cmd/pebble-remote-desktop-wails/autostart.go must delegate to pebble-kit/wailskit")
	}
}

func TestNoMeshInternalTermsInUserI18n(t *testing.T) {
	root := repoRoot(t)
	targets := []string{
		"i18n/en.json",
		"i18n/zh-CN.json",
		"web/src/i18n/messages.ts",
		"apps/android/app/src/main/res/values/strings.xml",
	}
	forbidden := []string{
		"host:",
		"This Host",
		"当前宿主",
		"宿主节点",
	}
	var violations []string
	for _, rel := range targets {
		abs := filepath.Join(root, rel)
		raw, err := os.ReadFile(abs)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			t.Fatalf("read %s: %v", rel, err)
		}
		for idx, line := range strings.Split(string(raw), "\n") {
			if strings.Contains(line, "mesh:allow-term") {
				continue
			}
			for _, term := range forbidden {
				if strings.Contains(line, term) {
					violations = append(violations, fmt.Sprintf("%s:%d contains internal mesh term %q: %s", rel, idx+1, term, strings.TrimSpace(line)))
				}
			}
		}
	}
	if len(violations) > 0 {
		t.Fatalf("internal mesh terminology leaked into user-facing i18n:\n%s", strings.Join(violations, "\n"))
	}
}

func TestPebbleKitDeduplication(t *testing.T) {
	root := repoRoot(t)
	internalDir := filepath.Join(root, "internal")
	forbiddenSymbols := []struct {
		needle string
		reason string
	}{
		{"CGPreflightScreenCaptureAccess", "macOS Screen Recording checks must be imported from pebble-kit/desktop"},
		{"CGRequestScreenCaptureAccess", "macOS Screen Recording prompts must be imported from pebble-kit/desktop"},
		{"AXIsProcessTrustedWithOptions", "macOS Accessibility checks must be imported from pebble-kit/desktop"},
		{"CGWindowListCreateImage", "macOS screen capture must be imported from pebble-kit/desktop"},
		{"SCStream", "ScreenCaptureKit capture must be imported from pebble-kit/desktop"},
		{"VTCompressionSession", "VideoToolbox hardware encoding must be imported from pebble-kit/desktop"},
		{"/usr/sbin/screencapture", "macOS still-frame fallback must reuse pebble-kit/desktop (zero-fork SCK JPEG first)"},
	}
	var violations []string
	err := filepath.WalkDir(internalDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		for idx, line := range strings.Split(string(raw), "\n") {
			for _, f := range forbiddenSymbols {
				if strings.Contains(line, f.needle) {
					violations = append(violations, fmt.Sprintf("%s:%d duplicates pebble-kit symbol %s (%s)", filepath.ToSlash(rel), idx+1, f.needle, f.reason))
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal/: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("pebble-kit deduplication violations:\n%s", strings.Join(violations, "\n"))
	}
}

func TestNoTimeSleepInTests(t *testing.T) {
	root := repoRoot(t)
	dirs := []string{"cmd", "internal"}
	sleepRE := regexp.MustCompile(`\btime\.Sleep\s*\(`)
	// Pre-existing test time.Sleep baselines; ratchet down to 0 by replacing with channels/polling.
	// TODO: replace legacy time.Sleep calls in bridge/server tests with condition polling or channels.
	baselineMaxSleep := map[string]int{
		"internal/bridge/pebble_daemon_client_test.go": 2,
		"internal/bridge/pebble_link_test.go":          2,
		"internal/server/desktop_api_test.go":          3,
		"internal/server/mesh_leave_bench_test.go":     1,
		"internal/server/pairing_perf_bench_test.go":   2,
	}
	fileCounts := map[string]int{}
	fileSamples := map[string][]string{}
	for _, relDir := range dirs {
		absDir := filepath.Join(root, relDir)
		if _, err := os.Stat(absDir); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(absDir, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() || !strings.HasSuffix(d.Name(), "_test.go") {
				return walkErr
			}
			rel, _ := filepath.Rel(root, path)
			slashRel := filepath.ToSlash(rel)
			if slashRel == "internal/archcheck/guard_test.go" {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for idx, line := range strings.Split(string(raw), "\n") {
				trim := strings.TrimSpace(line)
				if strings.HasPrefix(trim, "//") || strings.Contains(trim, "sleep:allow") {
					continue
				}
				if sleepRE.MatchString(line) {
					fileCounts[slashRel]++
					fileSamples[slashRel] = append(fileSamples[slashRel], fmt.Sprintf("%s:%d %s", slashRel, idx+1, trim))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", relDir, err)
		}
	}
	var violations []string
	for slashRel, count := range fileCounts {
		if count > baselineMaxSleep[slashRel] {
			violations = append(violations, fileSamples[slashRel]...)
		}
	}
	if len(violations) > 0 {
		t.Fatalf("time.Sleep found in tests (use channels or bounded polling with deadline, or document with // sleep:allow):\n%s", strings.Join(violations, "\n"))
	}
}
