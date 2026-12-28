package nativecheck

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jarvisluk/pebble-kit/checkkit"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := checkkit.FindRepoRoot(".")
	if err != nil {
		t.Fatalf("repoRoot: %v", err)
	}
	return root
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
	if !strings.Contains(content, "Signing.xcconfig") {
		t.Error("project.pbxproj must wire Signing.xcconfig as baseConfigurationReference")
	}
	if !strings.Contains(content, `"$(APP_BUNDLE_ID)"`) {
		t.Error("project.pbxproj must derive PRODUCT_BUNDLE_IDENTIFIER from $(APP_BUNDLE_ID)")
	}
	signingPath := filepath.Join(root, "apps", "apple", "Config", "Signing.xcconfig")
	signingRaw, err := os.ReadFile(signingPath)
	if err != nil {
		t.Fatalf("read Signing.xcconfig: %v", err)
	}
	signing := string(signingRaw)
	if strings.Contains(signing, "com.jarvisluk.") {
		t.Error("Signing.xcconfig contains typo bundle prefix com.jarvisluk.; expected com.jarvislu.")
	}
	if !strings.Contains(signing, "APP_BUNDLE_ID = com.jarvislu.pebble-remote-desktop") {
		t.Error("Signing.xcconfig missing canonical APP_BUNDLE_ID = com.jarvislu.pebble-remote-desktop")
	}
	if !strings.Contains(signing, `#include "Version.xcconfig"`) {
		t.Error("Signing.xcconfig must include Version.xcconfig")
	}
	if !strings.Contains(signing, `#include? "Signing.local.xcconfig"`) {
		t.Error("Signing.xcconfig must optionally include Signing.local.xcconfig")
	}
}

var (
	swiftIfOSRE          = regexp.MustCompile(`^\s*#if\s+os\(`)
	swiftSystemFontSzRE  = regexp.MustCompile(`\.font\(\s*\.system\(\s*size\s*:`)
	androidFontSpRE      = regexp.MustCompile(`fontSize\s*=\s*\d+\.sp\b`)
	androidSmallSizeDpRE = regexp.MustCompile(`\.size\(\s*(\d+)\.dp\s*\)`)
)

func TestAppleBusinessViewsNoPlatformIfDef(t *testing.T) {
	root := repoRoot(t)
	viewsDir := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Views")
	if _, err := os.Stat(viewsDir); os.IsNotExist(err) {
		t.Skip("Apple Views directory not present")
	}

	var violations []string
	err := filepath.WalkDir(viewsDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".swift") {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		for idx, line := range strings.Split(string(raw), "\n") {
			if swiftIfOSRE.MatchString(line) {
				violations = append(violations, fmt.Sprintf("%s:%d %s", filepath.ToSlash(rel), idx+1, strings.TrimSpace(line)))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk Apple Views: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("business views in apps/apple/PebbleRemoteDesktop/Views must not use #if os(...) (isolate platform differences in Core/ or Design/):\n%s", strings.Join(violations, "\n"))
	}
}

func TestAppleNoHardcodedFontSizesInViews(t *testing.T) {
	root := repoRoot(t)
	viewsDir := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Views")
	if _, err := os.Stat(viewsDir); os.IsNotExist(err) {
		t.Skip("Apple Views directory not present")
	}

	// Pre-existing SAS verification code displays using fixed monospaced 30pt readout.
	// TODO: replace with scaled @ScaledMetric / PebbleTheme.Font display token.
	allowLines := map[string]bool{
		`apps/apple/PebbleRemoteDesktop/Views/PairingOnboardingView.swift:.font(.system(size: 30, weight: .bold, design: .monospaced))`: true,
		`apps/apple/PebbleRemoteDesktop/Views/QRPairingView.swift:.font(.system(size: 30, weight: .bold, design: .monospaced))`:         true,
	}

	var violations []string
	err := filepath.WalkDir(viewsDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".swift") {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		slashRel := filepath.ToSlash(rel)
		for idx, line := range strings.Split(string(raw), "\n") {
			trim := strings.TrimSpace(line)
			if strings.Contains(trim, "hig:allow-font-size") || allowLines[slashRel+":"+trim] {
				continue
			}
			if swiftSystemFontSzRE.MatchString(trim) {
				violations = append(violations, fmt.Sprintf("%s:%d %s", slashRel, idx+1, trim))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk Apple Views: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("hardcoded .font(.system(size:)) in Apple Views (use Dynamic Type / PebbleTheme tokens):\n%s", strings.Join(violations, "\n"))
	}
}

func TestAppleIconOnlyButtonsHaveAccessibilityLabels(t *testing.T) {
	root := repoRoot(t)
	viewsDir := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Views")
	if _, err := os.Stat(viewsDir); os.IsNotExist(err) {
		t.Skip("Apple Views directory not present")
	}

	iconLabelRE := regexp.MustCompile(`Image\(systemName:\s*"[^"]+"\)\s*\}?\s*$`)
	var violations []string
	err := filepath.WalkDir(viewsDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".swift") {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		lines := strings.Split(string(raw), "\n")
		for i, line := range lines {
			if !strings.Contains(line, "Button") || !strings.Contains(line, "label:") {
				continue
			}
			end := i + 8
			if end > len(lines) {
				end = len(lines)
			}
			window := strings.Join(lines[i:end], "\n")
			if iconLabelRE.MatchString(window) &&
				!strings.Contains(window, "Text(") &&
				!strings.Contains(window, "Label(") &&
				!strings.Contains(window, ".accessibilityLabel(") &&
				!strings.Contains(window, ".help(") {
				violations = append(violations, fmt.Sprintf("%s:%d icon-only Button missing .accessibilityLabel or .help", filepath.ToSlash(rel), i+1))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk Apple Views: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("Apple icon-only buttons missing accessibility labels:\n%s", strings.Join(violations, "\n"))
	}
}

func TestAndroidM3DeprecatedAPIsAndHitTargets(t *testing.T) {
	root := repoRoot(t)
	androidSrc := filepath.Join(root, "apps", "android", "app", "src", "main", "java")
	if _, err := os.Stat(androidSrc); os.IsNotExist(err) {
		t.Skip("Android source directory not present")
	}

	forbiddenAPIs := []struct {
		needle string
		reason string
	}{
		{"LocalClipboardManager", "deprecated in Compose 1.8+; use LocalClipboard or Context ClipboardManager"},
		{"Icons.Filled.", "use PebbleIcons + local Material Symbols Rounded drawables instead of material-icons-extended"},
		{"Icons.Outlined.", "use PebbleIcons + local Material Symbols Rounded drawables instead of material-icons-extended"},
		{"Icons.Rounded.", "use PebbleIcons + local Material Symbols Rounded drawables instead of material-icons-extended"},
		{"Icons.Default.", "use PebbleIcons + local Material Symbols Rounded drawables instead of material-icons-extended"},
		{"LocalMinimumInteractiveComponentSize", "do not suppress M3 48dp minimum interactive touch targets"},
	}

	m2DividerRE := regexp.MustCompile(`\bDivider\s*\(`)
	// Pre-existing Compose 1.7 LocalClipboardManager usages in HostsScreen.kt (non-icon logic).
	// TODO: migrate HostsScreen.kt clipboard read to LocalClipboard / Context ClipboardManager.
	baselineMaxClipboard := map[string]int{
		"apps/android/app/src/main/java/com/jarvislu/pebbleremotedesktop/ui/screens/HostsScreen.kt": 2,
	}
	clipboardCounts := map[string]int{}
	var violations []string
	err := filepath.WalkDir(androidSrc, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".kt") {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		slashRel := filepath.ToSlash(rel)
		lines := strings.Split(string(raw), "\n")
		for idx, line := range lines {
			trim := strings.TrimSpace(line)
			if strings.HasPrefix(trim, "//") || strings.Contains(trim, "m3:allow") {
				continue
			}
			for _, f := range forbiddenAPIs {
				if strings.Contains(line, f.needle) {
					if f.needle == "LocalClipboardManager" {
						clipboardCounts[slashRel]++
						if clipboardCounts[slashRel] <= baselineMaxClipboard[slashRel] {
							continue
						}
					}
					violations = append(violations, fmt.Sprintf("%s:%d uses forbidden %s (%s)", slashRel, idx+1, f.needle, f.reason))
				}
			}
			if m2DividerRE.MatchString(line) && !strings.Contains(line, "HorizontalDivider(") && !strings.Contains(line, "VerticalDivider(") {
				violations = append(violations, fmt.Sprintf("%s:%d uses deprecated M2 Divider(); use HorizontalDivider() or VerticalDivider()", slashRel, idx+1))
			}
			if strings.Contains(line, "IconButton") && androidSmallSizeDpRE.MatchString(line) {
				for _, m := range androidSmallSizeDpRE.FindAllStringSubmatch(line, -1) {
					if dp, err := strconv.Atoi(m[1]); err == nil && dp < 48 {
						violations = append(violations, fmt.Sprintf("%s:%d IconButton hit target %ddp < 48dp M3 minimum", slashRel, idx+1, dp))
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk Android sources: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("Android Material 3 violations found:\n%s", strings.Join(violations, "\n"))
	}
}

func TestAndroidNoHardcodedFontSpInScreens(t *testing.T) {
	root := repoRoot(t)
	screensDir := filepath.Join(root, "apps", "android", "app", "src", "main", "java")
	if _, err := os.Stat(screensDir); os.IsNotExist(err) {
		t.Skip("Android source directory not present")
	}

	// Pre-existing hardcoded fontSize baselines per Android screen; ratchet down to 0 as screens migrate to MaterialTheme.typography.
	// TODO: replace hardcoded fontSize = N.sp in existing Android screens with MaterialTheme.typography tokens.
	baselineMaxFontSp := map[string]int{
		"apps/android/app/src/main/java/com/jarvislu/pebbleremotedesktop/ui/screens/AutofillBottomSheet.kt": 25,
		"apps/android/app/src/main/java/com/jarvislu/pebbleremotedesktop/ui/screens/HostsScreen.kt":         39,
		"apps/android/app/src/main/java/com/jarvislu/pebbleremotedesktop/ui/screens/RemoteDesktopScreen.kt": 17,
		"apps/android/app/src/main/java/com/jarvislu/pebbleremotedesktop/ui/screens/VaultScreen.kt":         9,
	}
	fileCounts := map[string]int{}
	fileSamples := map[string][]string{}
	err := filepath.WalkDir(screensDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".kt") {
			return walkErr
		}
		if !strings.Contains(filepath.ToSlash(path), "/ui/screens/") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		slashRel := filepath.ToSlash(rel)
		for idx, line := range strings.Split(string(raw), "\n") {
			if strings.Contains(line, "m3:allow-font-sp") {
				continue
			}
			if androidFontSpRE.MatchString(line) {
				fileCounts[slashRel]++
				fileSamples[slashRel] = append(fileSamples[slashRel], fmt.Sprintf("%s:%d hardcoded fontSize in screen (use MaterialTheme.typography): %s", slashRel, idx+1, strings.TrimSpace(line)))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk Android screens: %v", err)
	}
	var violations []string
	for slashRel, count := range fileCounts {
		if count > baselineMaxFontSp[slashRel] {
			violations = append(violations, fileSamples[slashRel]...)
		}
	}
	if len(violations) > 0 {
		t.Fatalf("hardcoded fontSize = N.sp found in Android screens:\n%s", strings.Join(violations, "\n"))
	}
}

func TestComputersListExcludesLocalHostSelf(t *testing.T) {
	root := repoRoot(t)

	appleHostViewPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Views", "HostConnectView.swift")
	appleHostViewRaw, err := os.ReadFile(appleHostViewPath)
	if err != nil {
		t.Fatalf("read HostConnectView.swift: %v", err)
	}
	appleHostView := string(appleHostViewRaw)
	for _, want := range []string{
		"platformHasLocalHostDaemon && client.isLocalHostLoopback",
		"excludeLocalHostSelf",
		"if !excludeLocalHostSelf",
		"noRemoteComputersEmptyState",
	} {
		if !strings.Contains(appleHostView, want) {
			t.Errorf("HostConnectView.swift missing local-self exclusion guard %q", want)
		}
	}

	remoteClientPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Core", "RemoteClient.swift")
	remoteClientRaw, err := os.ReadFile(remoteClientPath)
	if err != nil {
		t.Fatalf("read RemoteClient.swift: %v", err)
	}
	if !strings.Contains(string(remoteClientRaw), "!(platformHasLocalHostDaemon && isLocalHostLoopback)") {
		t.Errorf("RemoteClient.swift refreshMeshThumbnails must skip local host capture when running on local daemon loopback")
	}

	webHostsViewPath := filepath.Join(root, "web", "src", "components", "HostsView.tsx")
	webHostsViewRaw, err := os.ReadFile(webHostsViewPath)
	if err != nil {
		t.Fatalf("read HostsView.tsx: %v", err)
	}
	webHostsView := string(webHostsViewRaw)
	for _, want := range []string{
		"isLocalHostLoopback",
		"peers.filter((p) => !isSelfPeer(p))",
	} {
		if !strings.Contains(webHostsView, want) {
			t.Errorf("HostsView.tsx missing local-self exclusion guard %q", want)
		}
	}

	appleRootViewPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Views", "RootView.swift")
	appleRootViewRaw, err := os.ReadFile(appleRootViewPath)
	if err != nil {
		t.Fatalf("read RootView.swift: %v", err)
	}
	appleRootView := string(appleRootViewRaw)
	if !strings.Contains(appleRootView, "HostConnectView.buildTileItems(") {
		t.Errorf("RootView.swift Computers sidebar badge must derive count from HostConnectView.buildTileItems")
	}
	if strings.Contains(appleRootView, "client.meshPeers.filter(\\.isComputerHost).count") {
		t.Errorf("RootView.swift must not count raw meshPeers (which includes local self) for the Computers sidebar badge")
	}

	webAppPath := filepath.Join(root, "web", "src", "App.tsx")
	webAppRaw, err := os.ReadFile(webAppPath)
	if err != nil {
		t.Fatalf("read App.tsx: %v", err)
	}
	webApp := string(webAppRaw)
	if !strings.Contains(webApp, "buildVisibleHostPeers(") {
		t.Errorf("web/src/App.tsx Computers nav badge must derive count from buildVisibleHostPeers")
	}
	if strings.Contains(webApp, "Math.max(1, peers.length)") {
		t.Errorf("web/src/App.tsx must not use raw peers.length (which includes local self) for the Computers nav badge")
	}
}

func TestAppleFatalErrorAndReconnectBannerGuards(t *testing.T) {
	root := repoRoot(t)

	remoteViewPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Views", "RemoteDesktopView.swift")
	remoteViewRaw, err := os.ReadFile(remoteViewPath)
	if err != nil {
		t.Fatalf("read RemoteDesktopView.swift: %v", err)
	}
	remoteView := string(remoteViewRaw)
	idx := strings.Index(remoteView, "private struct StageConnectingBanner")
	if idx < 0 {
		t.Fatalf("StageConnectingBanner not found in RemoteDesktopView.swift")
	}
	bannerSrc := remoteView[idx:]
	if strings.Contains(bannerSrc, "return .decoding") {
		t.Errorf("StageConnectingBanner must not map .reconnecting to .decoding (causes misleading 78%% Decoding banner)")
	}
	if strings.Contains(bannerSrc, `"Decoding `) {
		t.Errorf("StageConnectingBanner must not show misleading 'Decoding ...' label when no stream is decoding")
	}
	if !strings.Contains(bannerSrc, `"Reconnecting `) && !strings.Contains(bannerSrc, `PebbleI18n.t("desktop_state_reconnecting"`) {
		t.Errorf("StageConnectingBanner must show a distinct 'Reconnecting ...' label for .reconnecting state")
	}
	if !strings.Contains(bannerSrc, "isWaitingFirstFrame: isWaitingFirstFrame") {
		t.Errorf("StageConnectingBanner must wire live isWaitingFirstFrame into PebbleConnectPhase.forSessionState")
	}
	if !strings.Contains(bannerSrc, "diagnostics: diagnostics") {
		t.Errorf("StageConnectingBanner must pass connectDiagnostics to PebbleConnectProgressView")
	}
	bannerCode := checkkit.StripCommentsLineByLine(bannerSrc)
	for _, forbidden := range []string{
		".pebbleStageGlassCapsule()",
		".pebbleStageGlassCircle()",
		"Capsule()",
		"Circle()",
	} {
		if strings.Contains(bannerCode, forbidden) {
			t.Errorf("StageConnectingBanner must not use %s (causes giant circular halo + rectangular diagnostic card overflow; use .pebbleStageGlassPanel(cornerRadius: 20))", forbidden)
		}
	}
	if !strings.Contains(bannerCode, ".pebbleStageGlassPanel(cornerRadius:") {
		t.Errorf("StageConnectingBanner must use .pebbleStageGlassPanel(cornerRadius: ...) to frame the expandable diagnostics card")
	}
	if !strings.Contains(bannerCode, "ScrollView(.vertical") {
		t.Errorf("StageConnectingBanner must wrap its panel in ScrollView(.vertical, ...) for short-viewport protection")
	}
	stageCode := checkkit.StripCommentsLineByLine(remoteView[:idx])
	if !strings.Contains(stageCode, "healthProvider: isConnected ?") && !strings.Contains(stageCode, "healthProvider: (isStageActive && !isConnected) ? nil :") {
		t.Errorf("RemoteDesktopStageContent must suppress healthProvider while !isConnected so PebbleDesktopHealthDock autoAlertCapsule does not overlap StageConnectingBanner")
	}

	sessionPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Core", "SmoothDesktopSession.swift")
	sessionRaw, err := os.ReadFile(sessionPath)
	if err != nil {
		t.Fatalf("read SmoothDesktopSession.swift: %v", err)
	}
	sessionSrc := string(sessionRaw)
	for _, want := range []string{
		"enum SmoothDesktopSessionErrorClassifier",
		`"screen_recording_denied"`,
		`"unsupported_slot"`,
		`"unauthorized"`,
		`"fatal_error"`,
		"closeCode == .policyViolation",
		"func failSession(",
		"state = .failed(message:",
	} {
		if !strings.Contains(sessionSrc, want) {
			t.Errorf("SmoothDesktopSession.swift missing fatal error handling guard %q", want)
		}
	}
}

func TestMacOSDisplayNameAndLaunchWindowGuards(t *testing.T) {
	root := repoRoot(t)

	infoMacPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Info-macOS.plist")
	infoMacRaw, err := os.ReadFile(infoMacPath)
	if err != nil {
		t.Fatalf("read Info-macOS.plist: %v", err)
	}
	infoMac := string(infoMacRaw)
	for _, want := range []string{
		"<key>CFBundleDisplayName</key>\n\t<string>Pebble Desktop</string>",
		"<key>CFBundleName</key>\n\t<string>Pebble Desktop</string>",
		"<key>LSHasLocalizedDisplayName</key>\n\t<true/>",
	} {
		if !strings.Contains(infoMac, want) {
			t.Errorf("Info-macOS.plist missing %q", want)
		}
	}

	for _, locale := range []string{"en.lproj", "zh-Hans.lproj"} {
		stringsPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", locale, "InfoPlist.strings")
		raw, err := os.ReadFile(stringsPath)
		if err != nil {
			t.Fatalf("read %s/InfoPlist.strings: %v", locale, err)
		}
		src := string(raw)
		for _, want := range []string{
			`"CFBundleDisplayName" = "Pebble Desktop";`,
			`"CFBundleName" = "Pebble Desktop";`,
		} {
			if !strings.Contains(src, want) {
				t.Errorf("%s/InfoPlist.strings missing %q", locale, want)
			}
		}
	}

	appSwiftPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "PebbleRemoteDesktopApp.swift")
	appSwiftRaw, err := os.ReadFile(appSwiftPath)
	if err != nil {
		t.Fatalf("read PebbleRemoteDesktopApp.swift: %v", err)
	}
	appSwift := string(appSwiftRaw)
	if !strings.Contains(appSwift, `Window("Pebble Desktop", id: "main")`) {
		t.Errorf(`PebbleRemoteDesktopApp.swift must title the main Window scene "Pebble Desktop"`)
	}
	if idx := strings.Index(appSwift, "appDelegate.onReopenWindow = {"); idx >= 0 {
		end := strings.Index(appSwift[idx:], "MacStatusBarController")
		if end > 0 && strings.Contains(appSwift[idx:idx+end], "revealMainWindow") {
			t.Errorf("appDelegate.onReopenWindow must not recursively call revealMainWindow")
		}
	}

	// Single-instance guard must run at the earliest macOS launch stage before diagnostics/window/sidecar startup.
	enforceIdx := strings.Index(appSwift, "MacSingleInstanceGuard.shared.enforceSingleInstanceOrExit()")
	diagIdx := strings.Index(appSwift, "ClientDiagnosticsLogger.shared.startSession()")
	if enforceIdx < 0 {
		t.Errorf("PebbleRemoteDesktopApp.swift must call MacSingleInstanceGuard.shared.enforceSingleInstanceOrExit() in init()")
	} else if diagIdx >= 0 && enforceIdx > diagIdx {
		t.Errorf("PebbleRemoteDesktopApp.swift must enforce MacSingleInstanceGuard before starting diagnostics/window/sidecar")
	}

	guardSwiftPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Core", "MacSingleInstanceGuard.swift")
	guardSwiftRaw, err := os.ReadFile(guardSwiftPath)
	if err != nil {
		t.Fatalf("read MacSingleInstanceGuard.swift: %v", err)
	}
	guardSwift := string(guardSwiftRaw)
	for _, want := range []string{
		"O_CLOEXEC",
		"flock(",
		"NSRunningApplication",
		"DistributedNotificationCenter",
		"XCTestConfigurationFilePath",
		"-UITest",
	} {
		if !strings.Contains(guardSwift, want) {
			t.Errorf("MacSingleInstanceGuard.swift missing required single-instance primitive %q", want)
		}
	}

	macRuntimePath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Core", "MacHostRuntime.swift")
	macRuntimeRaw, err := os.ReadFile(macRuntimePath)
	if err != nil {
		t.Fatalf("read MacHostRuntime.swift: %v", err)
	}
	macRuntime := string(macRuntimeRaw)
	for _, want := range []string{
		"MacSingleInstanceGuard.shared.installRevealObserver",
		"MacSingleInstanceGuard.shared.release()",
	} {
		if !strings.Contains(macRuntime, want) {
			t.Errorf("MacHostRuntime.swift missing single-instance lifecycle wiring %q", want)
		}
	}
}

func TestMacDirectPebbleEndpointAndSessionDedupeGuards(t *testing.T) {
	root := repoRoot(t)

	macRuntimePath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Core", "MacHostRuntime.swift")
	macRuntimeRaw, err := os.ReadFile(macRuntimePath)
	if err != nil {
		t.Fatalf("read MacHostRuntime.swift: %v", err)
	}
	macRuntime := string(macRuntimeRaw)
	for _, want := range []string{
		"discoverLocalPebbleAdminAPIToken",
		"Pebble/config/bots.json",
		"bot-hub/config/bots.json",
		"PEBBLE_DATA_DIR",
	} {
		if !strings.Contains(macRuntime, want) {
			t.Errorf("MacHostRuntime.swift missing direct Pebble admin token discovery %q", want)
		}
	}
	// Vault-scoped agent-vault.token (pbl_vag_*) lacks /api/desktop/v2/* permission and must never be returned by discoverLocalPebbleAdminAPIToken.
	if idx := strings.Index(macRuntime, "func discoverLocalPebbleAdminAPIToken"); idx >= 0 {
		body := macRuntime[idx:]
		if end := strings.Index(body, "private func terminateStaleLocalDaemons"); end > 0 {
			body = body[:end]
		}
		if strings.Contains(body, `"agent-vault.token"`) {
			t.Errorf("discoverLocalPebbleAdminAPIToken must not read vault-only agent-vault.token for desktop WS direct endpoint")
		}
	}

	remoteClientPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Core", "RemoteClient.swift")
	remoteClientRaw, err := os.ReadFile(remoteClientPath)
	if err != nil {
		t.Fatalf("read RemoteClient.swift: %v", err)
	}
	remoteClient := string(remoteClientRaw)
	for _, want := range []string{
		"func connect(force: Bool = false)",
		"desktopSession.isActiveOrConnecting(matching: config",
		"func reconnect()",
	} {
		if !strings.Contains(remoteClient, want) {
			t.Errorf("RemoteClient.swift missing duplicate-connect coalescing guard %q", want)
		}
	}

	hostConnectPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Views", "HostConnectView.swift")
	hostConnectRaw, err := os.ReadFile(hostConnectPath)
	if err != nil {
		t.Fatalf("read HostConnectView.swift: %v", err)
	}
	hostConnect := string(hostConnectRaw)
	if idx := strings.Index(hostConnect, "private func handleTileTap"); idx >= 0 {
		sub := hostConnect[idx:]
		if end := strings.Index(sub, "private func cachedThumbnailImage"); end > 0 {
			sub = sub[:end]
		}
		selIdx := strings.Index(sub, "client.selectDesktopTarget(target: target")
		openIdx := strings.Index(sub[max(0, selIdx-120):], "onOpenDesktop?()")
		if selIdx < 0 || (selIdx >= 120 && openIdx < 120) {
			t.Errorf("handleTileTap must update selectDesktopTarget before invoking onOpenDesktop?() so macOS WindowGroup receives the target hostKey")
		}
	}
}

func TestAppleSwipeActionsExplicitSafeTint(t *testing.T) {
	root := repoRoot(t)
	reSwipe := regexp.MustCompile(`\.swipeActions\s*(?:\([^)]*\))?\s*\{`)
	reBtn := regexp.MustCompile(`\bButton\s*(?:\(|\{)`)
	reDestructive := regexp.MustCompile(`role:\s*\.destructive`)
	reTint := regexp.MustCompile(`\.tint\s*\(([^)]*)\)`)
	reUnsafeTint := regexp.MustCompile(`(?:\baccent\b|accentColor|\.white\b|\.clear\b)`)
	reSafeDestructiveTint := regexp.MustCompile(`(?:\bdanger\b|\.red\b)`)

	var violations []string
	viewsDir := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Views")
	err := filepath.WalkDir(viewsDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || filepath.Ext(path) != ".swift" {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		lines := strings.Split(checkkit.StripCommentsLineByLine(string(raw)), "\n")
		for i, line := range lines {
			loc := reSwipe.FindStringIndex(line)
			if loc == nil {
				continue
			}
			braceCol := strings.IndexByte(line[loc[0]:], '{')
			if braceCol == -1 {
				continue
			}
			depth, seen, end := 0, false, -1
			for k := i; k < len(lines); k++ {
				col := 0
				if k == i {
					col = loc[0] + braceCol
				}
				for ; col < len(lines[k]); col++ {
					if lines[k][col] == '{' {
						depth++
						seen = true
					} else if lines[k][col] == '}' && seen {
						depth--
						if depth == 0 {
							end = k
							break
						}
					}
				}
				if end != -1 {
					break
				}
			}
			if end == -1 {
				continue
			}
			block := strings.Join(lines[i:end+1], "\n")
			if !reBtn.MatchString(block) {
				continue
			}
			m := reTint.FindStringSubmatch(block)
			if len(m) < 2 {
				violations = append(violations, fmt.Sprintf("%s:%d: .swipeActions Button missing explicit safe .tint(...) (inherits monochrome accent on dark Liquid Glass -> white-on-white)", rel, i+1))
				continue
			}
			tintArg := strings.TrimSpace(m[1])
			if reUnsafeTint.MatchString(tintArg) {
				violations = append(violations, fmt.Sprintf("%s:%d: .swipeActions Button uses unsafe .tint(%s)", rel, i+1, tintArg))
			} else if reDestructive.MatchString(block) && !reSafeDestructiveTint.MatchString(tintArg) {
				violations = append(violations, fmt.Sprintf("%s:%d: destructive .swipeActions Button must use explicit .tint(PebbleTheme.danger) or .tint(.red), got .tint(%s)", rel, i+1, tintArg))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk views: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("Apple .swipeActions explicit safe tint violations:\n%s", strings.Join(violations, "\n"))
	}
}

func TestAppleProminentButtonContrast(t *testing.T) {
	root := repoRoot(t)
	reProm := regexp.MustCompile(`\.buttonStyle\s*\(\s*\.borderedProminent\b`)
	reTint := regexp.MustCompile(`\.tint\s*\(`)
	reFG := regexp.MustCompile(`\.pebbleProminentForeground\s*\(|\.foregroundStyle\s*\(`)

	var violations []string
	appleDir := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop")
	err := filepath.WalkDir(appleDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || filepath.Ext(path) != ".swift" {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		lines := strings.Split(checkkit.StripCommentsLineByLine(string(raw)), "\n")
		for i, line := range lines {
			if !reProm.MatchString(line) {
				continue
			}
			start := max(0, i-12)
			end := min(len(lines)-1, i+8)
			window := strings.Join(lines[start:end+1], "\n")
			if !reTint.MatchString(window) {
				violations = append(violations, fmt.Sprintf("%s:%d: .borderedProminent button missing explicit .tint(...)", rel, i+1))
			}
			if !reFG.MatchString(window) {
				violations = append(violations, fmt.Sprintf("%s:%d: .borderedProminent button missing paired foreground (.pebbleProminentForeground / .foregroundStyle)", rel, i+1))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk appleDir: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("Apple .borderedProminent contrast violations:\n%s", strings.Join(violations, "\n"))
	}
}

func TestAppleDesktopHoverMoveOmitsButtonsSetClobber(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Views", "SmoothHardwareDesktopView.swift"))
	if err != nil {
		t.Fatalf("read SmoothHardwareDesktopView.swift: %v", err)
	}
	text := checkkit.StripCommentsLineByLine(string(raw))
	if strings.Contains(text, "sendMouseMove(x: x, y: y, buttons: buttons, buttonsSet: true)") {
		t.Fatalf("SmoothHardwareDesktopView.swift emitMovePayload must only set buttonsSet when buttons > 0 so hover moves never clobber held drag/long-press buttons")
	}
}

func TestAppleNoZeroContentAspectRatioGuard(t *testing.T) {
	root := repoRoot(t)
	appleDir := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop")
	reZeroAspect := regexp.MustCompile(`\.(?:contentAspectRatio|aspectRatio)\s*=\s*(?:\.zero|NSZeroSize|CGSize\.zero|NSSize\.zero)`)
	var violations []string
	err := filepath.WalkDir(appleDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || filepath.Ext(path) != ".swift" {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		lines := strings.Split(checkkit.StripCommentsLineByLine(string(raw)), "\n")
		for i, line := range lines {
			if reZeroAspect.MatchString(line) {
				violations = append(violations, fmt.Sprintf("%s:%d: use DesktopWindowSizing.clearContentAspectRatio(on:) (contentResizeIncrements = 1x1) instead of assigning .zero to contentAspectRatio (triggers NSWindow.m:1086 fullscreen exit freeze)", rel, i+1))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk appleDir: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("Apple NSWindow contentAspectRatio=.zero violations:\n%s", strings.Join(violations, "\n"))
	}
}

func TestAppleControlSizeAccessibilityGuard(t *testing.T) {
	root := repoRoot(t)
	platformPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Design", "Platform.swift")
	platformRaw, err := os.ReadFile(platformPath)
	if err != nil {
		t.Fatalf("read Platform.swift: %v", err)
	}
	pLines := strings.Split(checkkit.StripCommentsLineByLine(string(platformRaw)), "\n")
	inBlock := false
	depth := 0
	for i, line := range pLines {
		if !inBlock && strings.Contains(line, "var platformControlSize: ControlSize") {
			inBlock = true
			depth = 0
		}
		if !inBlock {
			continue
		}
		depth += strings.Count(line, "{") - strings.Count(line, "}")
		if strings.Contains(line, "return .small") || strings.Contains(line, "return .mini") {
			t.Fatalf("Platform.swift:%d: platformControlSize must not return .small or .mini (violates WCAG 2.2 AA 24pt / macOS 28pt target)", i+1)
		}
		if depth <= 0 && strings.Contains(line, "}") {
			break
		}
	}

	viewsDir := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Views")
	reSmallMini := regexp.MustCompile(`\.controlSize\s*\(\s*\.(?:small|mini)\b`)
	var violations []string
	err = filepath.WalkDir(viewsDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || filepath.Ext(path) != ".swift" {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		lines := strings.Split(checkkit.StripCommentsLineByLine(string(raw)), "\n")
		for i, line := range lines {
			if !reSmallMini.MatchString(line) {
				continue
			}
			prev := ""
			if i > 0 {
				prev = lines[i-1]
			}
			if strings.Contains(line, "ProgressView") || strings.Contains(prev, "ProgressView") {
				continue
			}
			violations = append(violations, fmt.Sprintf("%s:%d: raw .controlSize(.small/.mini) on interactive control (use .controlSize(platformControlSize)): %s", rel, i+1, strings.TrimSpace(line)))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk viewsDir: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("Apple small/mini controlSize accessibility violations:\n%s", strings.Join(violations, "\n"))
	}
}

func TestAndroidNoTinyClickableBox(t *testing.T) {
	root := repoRoot(t)
	androidDir := filepath.Join(root, "apps", "android", "app", "src", "main", "java")
	reTinySize := regexp.MustCompile(`\.size\s*\(\s*([0-9]+(?:\.[0-9]+)?)\.dp\s*\)`)
	var violations []string
	err := filepath.WalkDir(androidDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || filepath.Ext(path) != ".kt" {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		lines := strings.Split(checkkit.StripCommentsLineByLine(string(raw)), "\n")
		for i, line := range lines {
			m := reTinySize.FindStringSubmatch(line)
			if len(m) < 2 {
				continue
			}
			var dp float64
			if _, err := fmt.Sscanf(m[1], "%f", &dp); err != nil || dp >= 44 || dp < 16 {
				continue
			}
			end := min(len(lines)-1, i+4)
			window := strings.Join(lines[i:end+1], "\n")
			if strings.Contains(window, ".clickable") {
				violations = append(violations, fmt.Sprintf("%s:%d: clickable Box/modifier with .size(%.0fdp) < 44dp (use Material 3 IconButton or >= 48dp hit target)", rel, i+1, dp))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk androidDir: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("Android tiny clickable target violations:\n%s", strings.Join(violations, "\n"))
	}
}

func TestAppleStageControlCenterDrawerGuards(t *testing.T) {
	root := repoRoot(t)

	remoteViewPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Views", "RemoteDesktopView.swift")
	remoteViewRaw, err := os.ReadFile(remoteViewPath)
	if err != nil {
		t.Fatalf("read RemoteDesktopView.swift: %v", err)
	}
	remoteView := checkkit.StripCommentsLineByLine(string(remoteViewRaw))
	start := strings.Index(remoteView, "private struct StageControlCenterDrawer")
	end := strings.Index(remoteView, "private struct StageConnectingBanner")
	if start < 0 || end <= start {
		t.Fatalf("StageControlCenterDrawer slice not found in RemoteDesktopView.swift")
	}
	drawerSrc := remoteView[start:end]

	if !strings.Contains(drawerSrc, "PebbleStageDrawerScaffold(") {
		t.Errorf("StageControlCenterDrawer must wrap content in PebbleStageDrawerScaffold so macOS floating overlay drawers never hoist title/toolbar buttons into the NSWindow titlebar")
	}
	for _, forbidden := range []string{"NavigationStack", ".toolbar", ".navigationTitle("} {
		if strings.Contains(drawerSrc, forbidden) {
			t.Errorf("StageControlCenterDrawer must not directly use %s (causes macOS overlay drawer controls to leak into the enclosing NSWindow titlebar)", forbidden)
		}
	}
	if !strings.Contains(drawerSrc, "PebbleOptionGrid(") {
		t.Errorf("StageControlCenterDrawer must use PebbleOptionGrid for 4-option Stream Quality so labels never clip in the 320pt floating drawer")
	}
	if strings.Contains(drawerSrc, "DesktopQualityPreset.allCases") && strings.Contains(drawerSrc, `Picker("Stream Quality"`) {
		t.Errorf("StageControlCenterDrawer must not render 4-option Stream Quality as a single-row segmented Picker (clips 'Auto' in 320pt drawer)")
	}

	primitivesPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Design", "PebblePrimitives.swift")
	primitivesRaw, err := os.ReadFile(primitivesPath)
	if err != nil {
		t.Fatalf("read PebblePrimitives.swift: %v", err)
	}
	primitives := checkkit.StripCommentsLineByLine(string(primitivesRaw))
	scaffoldIdx := strings.Index(primitives, "struct PebbleStageDrawerScaffold")
	if scaffoldIdx < 0 {
		t.Fatalf("PebbleStageDrawerScaffold not found in PebblePrimitives.swift")
	}
	scaffoldSrc := primitives[scaffoldIdx:]
	if gridIdx := strings.Index(scaffoldSrc, "struct PebbleOptionGrid"); gridIdx > 0 {
		scaffoldSrc = scaffoldSrc[:gridIdx]
	}
	elseIdx := strings.Index(scaffoldSrc, "#else")
	if !strings.Contains(scaffoldSrc, "#if os(macOS)") || elseIdx < 0 {
		t.Fatalf("PebbleStageDrawerScaffold must split #if os(macOS) inline header from #else iOS/iPadOS NavigationStack")
	}
	macBranch := scaffoldSrc[:elseIdx]
	iosBranch := scaffoldSrc[elseIdx:]
	for _, forbidden := range []string{"NavigationStack", ".toolbar", ".navigationTitle("} {
		if strings.Contains(macBranch, forbidden) {
			t.Errorf("PebbleStageDrawerScaffold macOS branch must not use %s (hoists drawer controls into NSWindow titlebar)", forbidden)
		}
	}
	if !strings.Contains(iosBranch, "NavigationStack") || !strings.Contains(iosBranch, ".toolbar") {
		t.Errorf("PebbleStageDrawerScaffold iOS/iPadOS branch must preserve native NavigationStack + .toolbar")
	}

	appPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "PebbleRemoteDesktopApp.swift")
	appRaw, err := os.ReadFile(appPath)
	if err != nil {
		t.Fatalf("read PebbleRemoteDesktopApp.swift: %v", err)
	}
	appSrc := checkkit.StripCommentsLineByLine(string(appRaw))
	if winIdx := strings.Index(appSrc, `WindowGroup("Remote Desktop"`); winIdx >= 0 {
		winSlice := appSrc[winIdx:min(len(appSrc), winIdx+500)]
		if !strings.Contains(winSlice, ".pebbleMacHideSessionToolbar()") {
			t.Errorf("RemoteDesktop WindowGroup must apply .pebbleMacHideSessionToolbar() on macOS")
		}
	}

	autofillPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Views", "AutofillSheetView.swift")
	autofillRaw, err := os.ReadFile(autofillPath)
	if err != nil {
		t.Fatalf("read AutofillSheetView.swift: %v", err)
	}
	autofillSrc := checkkit.StripCommentsLineByLine(string(autofillRaw))
	if !strings.Contains(autofillSrc, "PebbleOptionGrid(") {
		t.Errorf("AutofillSheetView must use PebbleOptionGrid for 4-option Fill Mode so long localized labels do not clip")
	}
}

func TestAppleMacOSTrafficLightsPreserved(t *testing.T) {
	root := repoRoot(t)
	appleRoot := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop")

	// 1. No SwiftUI file in PebbleRemoteDesktop may call `.toolbar(.hidden, for: .windowToolbar)`:
	// on macOS 15+ (and macOS 26/27), SwiftUI translates it on Window/WindowGroup scenes into
	// hiding NSTitlebarContainerView (isHidden=true, NSTitlebarView.alphaValue=0), wiping out
	// the standard close/minimize/zoom traffic-light buttons.
	err := filepath.WalkDir(appleRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !strings.HasSuffix(path, ".swift") {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		src := checkkit.StripCommentsLineByLine(string(raw))
		if strings.Contains(src, ".toolbar(.hidden, for: .windowToolbar)") {
			rel, _ := filepath.Rel(root, path)
			t.Errorf("%s uses .toolbar(.hidden, for: .windowToolbar), which hides macOS traffic-light buttons on SwiftUI Window/WindowGroup scenes", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk apps/apple/PebbleRemoteDesktop: %v", err)
	}

	// 2. Verify pebbleMacHideSessionToolbar still strips title + sidebarToggle and
	// DesktopWindowSizing.applyWindowedRemoteDesktopChrome preserves opaque titlebar + traffic lights.
	platformPath := filepath.Join(appleRoot, "Design", "Platform.swift")
	platformRaw, err := os.ReadFile(platformPath)
	if err != nil {
		t.Fatalf("read Platform.swift: %v", err)
	}
	platformSrc := checkkit.StripCommentsLineByLine(string(platformRaw))

	hideIdx := strings.Index(platformSrc, "func pebbleMacHideSessionToolbar()")
	if hideIdx < 0 {
		t.Fatalf("pebbleMacHideSessionToolbar not found in Platform.swift")
	}
	hideSlice := platformSrc[hideIdx:min(len(platformSrc), hideIdx+600)]
	for _, required := range []string{".toolbar(removing: .title)", ".toolbar(removing: .sidebarToggle)"} {
		if !strings.Contains(hideSlice, required) {
			t.Errorf("pebbleMacHideSessionToolbar must retain %s", required)
		}
	}

	chromeIdx := strings.Index(platformSrc, "static func applyWindowedRemoteDesktopChrome(")
	if chromeIdx < 0 {
		t.Fatalf("DesktopWindowSizing.applyWindowedRemoteDesktopChrome not found in Platform.swift")
	}
	chromeSlice := platformSrc[chromeIdx:min(len(platformSrc), chromeIdx+1400)]
	for _, required := range []string{
		"window.titlebarAppearsTransparent = false",
		"window.styleMask.remove(.fullSizeContentView)",
		"window.standardWindowButton(buttonType)",
	} {
		if !strings.Contains(chromeSlice, required) {
			t.Errorf("applyWindowedRemoteDesktopChrome must contain %q", required)
		}
	}
}

func TestDesktopExitSessionGuards(t *testing.T) {
	root := repoRoot(t)

	// 1. Apple RemoteDesktopView must route body rendering through DesktopStagePresentationPolicy
	// so intentional Exit Session never flashes or stays on "Session Paused".
	remoteViewRaw, err := os.ReadFile(filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Views", "RemoteDesktopView.swift"))
	if err != nil {
		t.Fatalf("read RemoteDesktopView.swift: %v", err)
	}
	remoteView := checkkit.StripCommentsLineByLine(string(remoteViewRaw))
	for _, required := range []string{
		"DesktopStagePresentationPolicy.resolveBodyMode(",
		"isExitingSession = true",
		"case .exiting:",
		"case .pausedOrInterrupted:",
	} {
		if !strings.Contains(remoteView, required) {
			t.Errorf("RemoteDesktopView.swift missing exit presentation guard %q", required)
		}
	}

	// 2. Apple macOS RemoteDesktopWindowSceneView must dismiss the current window safely,
	// disconnect once, and reveal/activate the main window on completion.
	appRaw, err := os.ReadFile(filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "PebbleRemoteDesktopApp.swift"))
	if err != nil {
		t.Fatalf("read PebbleRemoteDesktopApp.swift: %v", err)
	}
	appSrc := checkkit.StripCommentsLineByLine(string(appRaw))
	sceneIdx := strings.Index(appSrc, "struct RemoteDesktopWindowSceneView")
	if sceneIdx < 0 {
		t.Fatalf("RemoteDesktopWindowSceneView not found in PebbleRemoteDesktopApp.swift")
	}
	sceneSlice := appSrc[sceneIdx:min(len(appSrc), sceneIdx+1800)]
	for _, required := range []string{
		"DesktopWindowSizing.dismissRemoteDesktopWindowSafely(",
		"dismissWindow()",
		"MacStatusBarController.shared.revealMainWindow(",
		"didDisconnectOnExit",
	} {
		if !strings.Contains(sceneSlice, required) {
			t.Errorf("RemoteDesktopWindowSceneView missing %q", required)
		}
	}

	// 3. Apple Platform.swift dismissRemoteDesktopWindowSafely must end attached sheets,
	// exit fullscreen before closing, fall back to AppKit window.close(), and never close the main window.
	platformRaw, err := os.ReadFile(filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Design", "Platform.swift"))
	if err != nil {
		t.Fatalf("read Platform.swift: %v", err)
	}
	platformSrc := checkkit.StripCommentsLineByLine(string(platformRaw))
	dismissIdx := strings.Index(platformSrc, "static func dismissRemoteDesktopWindowSafely(")
	if dismissIdx < 0 {
		t.Fatalf("dismissRemoteDesktopWindowSafely not found in Platform.swift")
	}
	dismissSlice := platformSrc[dismissIdx:min(len(platformSrc), dismissIdx+2800)]
	for _, required := range []string{
		"resolveRemoteDesktopWindow(forHost:",
		"window.endSheet(",
		"window.toggleFullScreen(nil)",
		"window.close()",
		"onComplete?()",
	} {
		if !strings.Contains(dismissSlice, required) {
			t.Errorf("dismissRemoteDesktopWindowSafely missing %q", required)
		}
	}

	// 4. Android RemoteDesktopScreen must wire compactTopPill.onBack through handleExit
	// (not raw state.exitDesktopSession()) and gate StreamEmptyOverlay via shouldShowRemoteDesktopEmptyOverlay.
	androidRaw, err := os.ReadFile(filepath.Join(root, "apps", "android", "app", "src", "main", "java", "com", "jarvislu", "pebbleremotedesktop", "ui", "screens", "RemoteDesktopScreen.kt"))
	if err != nil {
		t.Fatalf("read RemoteDesktopScreen.kt: %v", err)
	}
	androidSrc := checkkit.StripCommentsLineByLine(string(androidRaw))
	if strings.Contains(androidSrc, "onBack = { state.exitDesktopSession() }") {
		t.Errorf("RemoteDesktopScreen.kt compactTopPill.onBack must invoke handleExit (not raw state.exitDesktopSession(), which strands user on RemoteDesktopScreen)")
	}
	if !strings.Contains(androidSrc, "shouldShowRemoteDesktopEmptyOverlay(") {
		t.Errorf("RemoteDesktopScreen.kt must gate StreamEmptyOverlay via shouldShowRemoteDesktopEmptyOverlay")
	}
}

func TestAppleDecorativeOverlaysDisableHitTesting(t *testing.T) {
	root := repoRoot(t)
	appleDir := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop")
	if _, err := os.Stat(appleDir); os.IsNotExist(err) {
		t.Skip("Apple app directory not present")
	}

	decorativeMarkers := []string{
		".stroke(",
		".strokeBorder(",
		"LinearGradient",
		"RadialGradient",
		"AngularGradient",
	}

	var inspected int
	var violations []string
	err := filepath.WalkDir(appleDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".swift") {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		src := checkkit.StripCommentsLineByLine(string(raw))
		rel, _ := filepath.Rel(root, path)

		for searchFrom := 0; searchFrom < len(src); {
			relIdx := strings.Index(src[searchFrom:], ".overlay(")
			if relIdx < 0 {
				break
			}
			start := searchFrom + relIdx
			depth := 0
			end := len(src)
			for i := start + len(".overlay"); i < len(src); i++ {
				switch src[i] {
				case '(':
					depth++
				case ')':
					depth--
					if depth == 0 {
						end = i + 1
						goto matched
					}
				}
			}
		matched:
			snippet := src[start:end]
			isDecorative := false
			for _, marker := range decorativeMarkers {
				if strings.Contains(snippet, marker) {
					isDecorative = true
					break
				}
			}
			if isDecorative {
				inspected++
				if !strings.Contains(snippet, ".allowsHitTesting(false)") {
					line := strings.Count(src[:start], "\n") + 1
					violations = append(violations, fmt.Sprintf("%s:%d", rel, line))
				}
			}
			searchFrom = start + len(".overlay(")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk apple sources: %v", err)
	}
	if inspected < 30 {
		t.Errorf("expected decorative overlay audit to inspect >=30 stroke/gradient overlays, got %d", inspected)
	}
	if len(violations) > 0 {
		t.Errorf("decorative SwiftUI overlays must call .allowsHitTesting(false) to avoid intercepting touches: %s", strings.Join(violations, ", "))
	}
}
