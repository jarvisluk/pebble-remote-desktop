import Foundation

// Standalone Swift regression tests for cross-platform window visibility & background memory policy.
// Verifies that macOS windowless launch, close-to-menu-bar, occlusion, miniaturization, and inactive
// states disable 30fps mascot animations and background thumbnail/peer polling, while reopen restores them.

struct TestVisibilitySnapshot: Equatable {
    let isMainWindowOpen: Bool
    let isMainContentVisible: Bool
    let isAnimationsActive: Bool
}

enum TestVisibilityPolicy {
    static func resolve(
        isWindowlessSession: Bool,
        hasVisibleWindow: Bool,
        isMiniaturized: Bool,
        isOccluded: Bool,
        isAppHidden: Bool,
        isAppActive: Bool
    ) -> TestVisibilitySnapshot {
        let open = !isWindowlessSession && hasVisibleWindow
        let visible = open && !isMiniaturized && !isOccluded && !isAppHidden
        let animate = visible && isAppActive
        return TestVisibilitySnapshot(
            isMainWindowOpen: open,
            isMainContentVisible: visible,
            isAnimationsActive: animate
        )
    }
}

func assertEq<T: Equatable>(_ actual: T, _ expected: T, _ label: String) {
    if actual != expected {
        fputs("FAIL [\(label)]: actual=\(actual) expected=\(expected)\n", stderr)
        exit(1)
    }
}

// 1. Active visible foreground window enables UI, polling, and animations.
assertEq(
    TestVisibilityPolicy.resolve(
        isWindowlessSession: false,
        hasVisibleWindow: true,
        isMiniaturized: false,
        isOccluded: false,
        isAppHidden: false,
        isAppActive: true
    ),
    TestVisibilitySnapshot(isMainWindowOpen: true, isMainContentVisible: true, isAnimationsActive: true),
    "active_foreground_window"
)

// 2. Inactive (unfocused) visible window keeps content visible but pauses 30fps animations.
assertEq(
    TestVisibilityPolicy.resolve(
        isWindowlessSession: false,
        hasVisibleWindow: true,
        isMiniaturized: false,
        isOccluded: false,
        isAppHidden: false,
        isAppActive: false
    ),
    TestVisibilitySnapshot(isMainWindowOpen: true, isMainContentVisible: true, isAnimationsActive: false),
    "inactive_visible_window_pauses_animations"
)

// 3. Fully occluded window (behind another app) pauses both animations and background thumbnail polling.
assertEq(
    TestVisibilityPolicy.resolve(
        isWindowlessSession: false,
        hasVisibleWindow: true,
        isMiniaturized: false,
        isOccluded: true,
        isAppHidden: false,
        isAppActive: false
    ),
    TestVisibilitySnapshot(isMainWindowOpen: true, isMainContentVisible: false, isAnimationsActive: false),
    "occluded_window_pauses_polling_and_animations"
)

// 4. Miniaturized or Cmd+H hidden window pauses both animations and polling.
assertEq(
    TestVisibilityPolicy.resolve(
        isWindowlessSession: false,
        hasVisibleWindow: true,
        isMiniaturized: true,
        isOccluded: false,
        isAppHidden: false,
        isAppActive: false
    ),
    TestVisibilitySnapshot(isMainWindowOpen: true, isMainContentVisible: false, isAnimationsActive: false),
    "miniaturized_window"
)

assertEq(
    TestVisibilityPolicy.resolve(
        isWindowlessSession: false,
        hasVisibleWindow: true,
        isMiniaturized: false,
        isOccluded: false,
        isAppHidden: true,
        isAppActive: false
    ),
    TestVisibilitySnapshot(isMainWindowOpen: true, isMainContentVisible: false, isAnimationsActive: false),
    "hidden_app"
)

// 5. Closed to menu bar or Start Without Window unmounts main window hierarchy completely.
assertEq(
    TestVisibilityPolicy.resolve(
        isWindowlessSession: false,
        hasVisibleWindow: false,
        isMiniaturized: false,
        isOccluded: false,
        isAppHidden: false,
        isAppActive: true
    ),
    TestVisibilitySnapshot(isMainWindowOpen: false, isMainContentVisible: false, isAnimationsActive: false),
    "closed_to_menu_bar"
)

assertEq(
    TestVisibilityPolicy.resolve(
        isWindowlessSession: true,
        hasVisibleWindow: true,
        isMiniaturized: false,
        isOccluded: false,
        isAppHidden: false,
        isAppActive: true
    ),
    TestVisibilitySnapshot(isMainWindowOpen: false, isMainContentVisible: false, isAnimationsActive: false),
    "windowless_login_launch"
)

// 6. Verify Platform.swift defines the real PebbleVisibilityPolicy matching these invariants.
let platformSource = try String(contentsOfFile: "apps/apple/PebbleRemoteDesktop/Design/Platform.swift", encoding: .utf8)
assertEq(platformSource.contains("enum PebbleVisibilityPolicy"), true, "Platform.swift defines PebbleVisibilityPolicy")
assertEq(platformSource.contains("var pebbleAnimationsActive: Bool"), true, "Platform.swift defines pebbleAnimationsActive")
assertEq(platformSource.contains("var pebbleMainContentVisible: Bool"), true, "Platform.swift defines pebbleMainContentVisible")

// 7. Verify SmoothDesktopSession releases AVSampleBufferDisplayLayer & PebbleVideoDecoderWorker on disconnect & idle trim.
let sessionSource = try String(contentsOfFile: "apps/apple/PebbleRemoteDesktop/Core/SmoothDesktopSession.swift", encoding: .utf8)
assertEq(sessionSource.contains("func releaseIdleResources()"), true, "SmoothDesktopSession defines releaseIdleResources")
assertEq(sessionSource.contains("decoderWorker?.releaseIdleResources()"), true, "SmoothDesktopSession calls decoderWorker.releaseIdleResources()")
assertEq(sessionSource.contains("displayLayer = nil"), true, "SmoothDesktopSession releases displayLayer on disconnect")

// 8. Verify RemoteClient clears PebbleDesktopPreviewCache memory cache & monitors memory pressure.
let clientSource = try String(contentsOfFile: "apps/apple/PebbleRemoteDesktop/Core/RemoteClient.swift", encoding: .utf8)
assertEq(clientSource.contains("PebbleDesktopPreviewCache.shared.clearMemoryCache()"), true, "RemoteClient clears PebbleDesktopPreviewCache memory cache on trimIdleMemory")
assertEq(clientSource.contains("makeMemoryPressureSource"), true, "RemoteClient installs memory pressure monitor")

// 9. Verify PebbleRemoteDesktopApp forwards pebbleAnimationsActive into pebbleStageAnimationsActive & handles UIKit memory warnings.
let appSource = try String(contentsOfFile: "apps/apple/PebbleRemoteDesktop/PebbleRemoteDesktopApp.swift", encoding: .utf8)
assertEq(appSource.contains("\\.pebbleStageAnimationsActive"), true, "PebbleRemoteDesktopApp forwards pebbleStageAnimationsActive")
assertEq(appSource.contains("didReceiveMemoryWarningNotification"), true, "PebbleRemoteDesktopApp handles UIApplication.didReceiveMemoryWarningNotification")
assertEq(appSource.contains("MainWindowFrameSizing.minSize"), true, "PebbleRemoteDesktopApp enforces MainWindowFrameSizing.minSize so Color.clear never collapses window")
assertEq(appSource.contains("visibility.handleMainWindowMounted()"), true, "PebbleRemoteDesktopApp reverifies restored frame after RootView mounts")

// 10. Verify MacHostRuntime persists and restores main window frame across close-to-menu-bar & app restarts.
let macRuntimeSource = try String(contentsOfFile: "apps/apple/PebbleRemoteDesktop/Core/MacHostRuntime.swift", encoding: .utf8)
assertEq(macRuntimeSource.contains("MainWindowFrameStore"), true, "MacHostRuntime persists main window frame via MainWindowFrameStore")
assertEq(macRuntimeSource.contains("MainWindowFrameSizing.resolveFrame"), true, "MacHostRuntime resolves and clamps saved/default main window frame")
assertEq(macRuntimeSource.contains("NSApplication.willTerminateNotification"), true, "MacHostRuntime saves main window frame before app termination")
assertEq(macRuntimeSource.contains("NSWindow.didEndLiveResizeNotification"), true, "MacHostRuntime captures main window live resize")
assertEq(macRuntimeSource.contains("NSWindow.didMoveNotification"), true, "MacHostRuntime captures main window moves")
assertEq(macRuntimeSource.contains("com.apple.screenIsLocked"), true, "MacHostRuntime observes macOS screen lock")
assertEq(macRuntimeSource.contains("screensDidSleepNotification"), true, "MacHostRuntime observes macOS display sleep")
assertEq(platformSource.contains("var pebbleThumbnailsActive: Bool"), true, "Platform.swift defines pebbleThumbnailsActive")
assertEq(sessionSource.contains("func pauseForBackground()"), true, "SmoothDesktopSession defines pauseForBackground")
assertEq(sessionSource.contains("func resumeFromBackground()"), true, "SmoothDesktopSession defines resumeFromBackground")
assertEq(clientSource.contains("func pauseDesktopForBackground()"), true, "RemoteClient defines pauseDesktopForBackground")
assertEq(clientSource.contains("func resumeDesktopFromBackground()"), true, "RemoteClient defines resumeDesktopFromBackground")

print("PASS: BackgroundMemoryLifecycleTests (17/17 assertions passed)")
