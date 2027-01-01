#if os(macOS)
import AppKit

private final class MockRemoteDesktopWindow: NSWindow {
    var mockVisible: Bool = true
    var mockMiniaturized: Bool = false
    var mockFullScreen: Bool = false
    var closeCallCount: Int = 0
    var toggleFullScreenCallCount: Int = 0

    override var isVisible: Bool { mockVisible }
    override var isMiniaturized: Bool { mockMiniaturized }

    override var styleMask: NSWindow.StyleMask {
        get {
            var mask = super.styleMask
            if mockFullScreen {
                mask.insert(.fullScreen)
            } else {
                mask.remove(.fullScreen)
            }
            return mask
        }
        set {
            super.styleMask = newValue
            mockFullScreen = newValue.contains(.fullScreen)
        }
    }

    override func close() {
        closeCallCount += 1
        mockVisible = false
        mockMiniaturized = false
        super.close()
    }

    override func toggleFullScreen(_ sender: Any?) {
        toggleFullScreenCallCount += 1
    }
}
#endif
import CoreGraphics
import Foundation

@main
enum DesktopWindowSizingTests {
    private static var passed = 0
    private static var failed = 0

    private static func expectEqual<T: Equatable>(
        _ actual: T,
        _ expected: T,
        _ label: String,
        file: StaticString = #file,
        line: UInt = #line
    ) {
        if actual == expected {
            passed += 1
        } else {
            failed += 1
            fputs("FAIL [\(label)] (\(file):\(line))\n  expected: \(expected)\n  actual:   \(actual)\n", stderr)
        }
    }

    private static func expectTrue(
        _ condition: Bool,
        _ label: String,
        file: StaticString = #file,
        line: UInt = #line
    ) {
        if condition {
            passed += 1
        } else {
            failed += 1
            fputs("FAIL [\(label)] (\(file):\(line))\n", stderr)
        }
    }

    static func main() {
        let laptop = CGRect(x: 0, y: 0, width: 1728, height: 1080)
        let smallDisplay = CGRect(x: 0, y: 0, width: 1024, height: 640)
        let largeMonitor = CGRect(x: 0, y: 0, width: 2560, height: 1415)

        // 1. Exact 1:1 when remote frame fits inside visibleFrame * 0.92
        let exact = DesktopWindowSizing.initialOneToOneSize(
            videoWidth: 1280,
            videoHeight: 720,
            visibleFrame: laptop
        )
        expectEqual(exact, CGSize(width: 1280, height: 720), "exact 1:1 size when frame fits")

        // 2. Proportional clamp when remote frame exceeds visibleFrame * 0.92
        let clamped4k = DesktopWindowSizing.initialOneToOneSize(
            videoWidth: 3840,
            videoHeight: 2160,
            visibleFrame: laptop
        )
        let maxLaptopW = floor(laptop.width * 0.92)
        let maxLaptopH = floor(laptop.height * 0.92)
        expectTrue(clamped4k.width <= maxLaptopW, "4K clamped width fits laptop visibleFrame")
        expectTrue(clamped4k.height <= maxLaptopH, "4K clamped height fits laptop visibleFrame")
        let ratio4k = clamped4k.width / clamped4k.height
        expectTrue(abs(ratio4k - (16.0 / 9.0)) < 0.02, "4K clamp preserves 16:9 ratio")

        // 3. Portrait remote display clamps cleanly to height
        let portrait = DesktopWindowSizing.initialOneToOneSize(
            videoWidth: 1080,
            videoHeight: 1920,
            visibleFrame: laptop
        )
        expectTrue(portrait.height <= maxLaptopH, "portrait height clamped to laptop visibleFrame")
        expectTrue(abs((portrait.width / portrait.height) - (9.0 / 16.0)) < 0.02, "portrait preserves 9:16 ratio")

        // 4. Fallback size when remote resolution not yet known
        let fallback = DesktopWindowSizing.initialOneToOneSize(
            videoWidth: 0,
            videoHeight: 0,
            visibleFrame: laptop
        )
        expectEqual(fallback, CGSize(width: 1280, height: 720), "0x0 falls back to 1280x720")

        // 5. Saved manual resize precedence over default 1:1 size
        let manual = CGSize(width: 980, height: 610)
        let resolvedManual = DesktopWindowSizing.resolveWindowSize(
            savedSize: manual,
            videoWidth: 3840,
            videoHeight: 2160,
            visibleFrame: largeMonitor
        )
        expectEqual(resolvedManual, manual, "saved manual resize wins over 1:1 default")

        // 6. Saved manual resize clamped when reopened on a smaller display
        let bigSaved = CGSize(width: 2100, height: 1200)
        let clampedSaved = DesktopWindowSizing.resolveWindowSize(
            savedSize: bigSaved,
            videoWidth: 3840,
            videoHeight: 2160,
            visibleFrame: smallDisplay
        )
        expectTrue(clampedSaved.width <= floor(smallDisplay.width * 0.92), "saved size width clamped on smaller display")
        expectTrue(clampedSaved.height <= floor(smallDisplay.height * 0.92), "saved size height clamped on smaller display")
        let savedRatio = bigSaved.width / bigSaved.height
        let clampedRatio = clampedSaved.width / clampedSaved.height
        expectTrue(abs(clampedRatio - savedRatio) < 0.02, "clamped saved size preserves user aspect ratio")

        // 7. Centered frame stays strictly inside visibleFrame
        let centered = DesktopWindowSizing.centeredFrame(
            size: CGSize(width: 800, height: 500),
            around: CGPoint(x: 10000, y: -500),
            visibleFrame: smallDisplay
        )
        expectTrue(centered.minX >= smallDisplay.minX && centered.maxX <= smallDisplay.maxX, "centered frame X stays in visibleFrame")
        expectTrue(centered.minY >= smallDisplay.minY && centered.maxY <= smallDisplay.maxY, "centered frame Y stays in visibleFrame")

        // 8. Per-host persistence separation & normalization
        let suiteName = "com.jarvislu.pebbleRemoteDesktop.tests.windowSizing.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suiteName)!
        defer { defaults.removePersistentDomain(forName: suiteName) }

        let store = DesktopWindowSizeStore(defaults: defaults, keyPrefix: "test.windowSize")
        expectEqual(store.savedSize(forHost: "Mac-Mini"), nil, "initially empty for host A")
        store.saveSize(CGSize(width: 1111, height: 777), forHost: "  Mac-Mini  ")
        store.saveSize(CGSize(width: 1500, height: 900), forHost: "predator")

        expectEqual(store.savedSize(forHost: "mac-mini"), CGSize(width: 1111, height: 777), "normalized host A round-trip")
        expectEqual(store.savedSize(forHost: "PREDATOR"), CGSize(width: 1500, height: 900), "host B stored separately")

        store.saveSize(CGSize(width: -10, height: 0), forHost: "mac-mini")
        expectEqual(store.savedSize(forHost: "mac-mini"), CGSize(width: 1111, height: 777), "invalid size does not overwrite saved size")

        store.clearSize(forHost: "mac-mini")
        expectEqual(store.savedSize(forHost: "mac-mini"), nil, "clear removes only host A")
        expectEqual(store.savedSize(forHost: "predator"), CGSize(width: 1500, height: 900), "clearing host A keeps host B")

        // 9. Empty host key normalizes to "local"
        expectEqual(DesktopWindowSizing.normalizeHostKey("   "), "local", "blank host key normalizes to local")

        // 10. Titlebar-compensated frame/content sizing preserves 1:1 video area in windowed mode
        let content1080 = CGSize(width: 1920, height: 1080)
        let frameWithBar = DesktopWindowSizing.frameSize(forContentSize: content1080, titlebarHeight: 28)
        expectEqual(frameWithBar, CGSize(width: 1920, height: 1108), "outer frame adds titlebar height")
        expectEqual(
            DesktopWindowSizing.contentSize(forFrameSize: frameWithBar, titlebarHeight: 28),
            content1080,
            "content size round-trips cleanly without shrinking video"
        )
        expectEqual(
            DesktopWindowSizing.frameSize(forContentSize: content1080, titlebarHeight: -10),
            content1080,
            "negative titlebar height clamped to 0"
        )
        expectEqual(
            DesktopWindowSizing.frameSize(forContentSize: content1080, titlebarHeight: .nan),
            content1080,
            "non-finite titlebar height clamped to 0"
        )

        // 11. Safe-area inset respected in windowed mode, ignored only in fullscreen
        expectEqual(DesktopWindowSizing.shouldIgnoreSafeArea(isFullScreen: false), false, "windowed mode respects titlebar safe area")
        expectEqual(DesktopWindowSizing.shouldIgnoreSafeArea(isFullScreen: true), true, "fullscreen mode fills edge-to-edge")

        // 12. Remote desktop standalone window origin persistence & multi-screen clamping
        store.saveOrigin(CGPoint(x: 2100, y: 140), forHost: "mac-mini")
        expectEqual(store.savedOrigin(forHost: "MAC-MINI"), CGPoint(x: 2100, y: 140), "origin round-trips per host")
        expectEqual(store.savedOrigin(forHost: "predator"), nil, "origin isolated per host")
        let primaryScreen = CGRect(x: 0, y: 25, width: 1728, height: 1055)
        let secondaryScreen = CGRect(x: 1728, y: 0, width: 2560, height: 1415)
        let onSecondary = DesktopWindowSizing.clampedFrame(
            origin: CGPoint(x: 2100, y: 140),
            size: CGSize(width: 1280, height: 720),
            availableVisibleFrames: [primaryScreen, secondaryScreen],
            fallbackVisibleFrame: primaryScreen
        )
        expectEqual(onSecondary, CGRect(x: 2100, y: 140, width: 1280, height: 720), "remote origin preserved on secondary monitor")
        let unpluggedFallback = DesktopWindowSizing.clampedFrame(
            origin: CGPoint(x: 2100, y: 140),
            size: CGSize(width: 1280, height: 720),
            availableVisibleFrames: [primaryScreen],
            fallbackVisibleFrame: primaryScreen
        )
        expectTrue(
            unpluggedFallback.minX >= primaryScreen.minX && unpluggedFallback.maxX <= primaryScreen.maxX
                && unpluggedFallback.minY >= primaryScreen.minY && unpluggedFallback.maxY <= primaryScreen.maxY,
            "disconnected secondary monitor clamps remote window onto primary screen"
        )
        store.clearOrigin(forHost: "mac-mini")
        expectEqual(store.savedOrigin(forHost: "mac-mini"), nil, "clearOrigin removes saved origin")

        // 13. Main window frame sizing, persistence, and multi-screen clamping
        expectEqual(MainWindowFrameSizing.isValidFrame(CGRect(x: 100, y: 100, width: 420, height: 280)), false, "rejects collapsed 420x280 frame")
        expectEqual(MainWindowFrameSizing.isValidFrame(CGRect(x: 100, y: 100, width: 1120, height: 740)), true, "accepts valid main window frame")

        let defaultMain = MainWindowFrameSizing.resolveFrame(
            savedFrame: nil,
            availableVisibleFrames: [primaryScreen],
            fallbackVisibleFrame: primaryScreen
        )
        expectEqual(defaultMain.size, MainWindowFrameSizing.defaultSize, "first launch uses 1120x740 default size")
        expectTrue(
            defaultMain.minX >= primaryScreen.minX && defaultMain.maxX <= primaryScreen.maxX
                && defaultMain.minY >= primaryScreen.minY && defaultMain.maxY <= primaryScreen.maxY,
            "default main frame centered inside visibleFrame"
        )

        let mainFrameStore = MainWindowFrameStore(defaults: defaults, key: "test.mainWindowFrame")
        expectEqual(mainFrameStore.savedFrame(), nil, "main frame store initially empty")
        let customMain = CGRect(x: 1960, y: 180, width: 1340, height: 860)
        mainFrameStore.saveFrame(customMain)
        // Simulate app restart with a fresh store reading the same UserDefaults.
        let reloadedMainStore = MainWindowFrameStore(defaults: defaults, key: "test.mainWindowFrame")
        expectEqual(reloadedMainStore.savedFrame(), customMain, "main frame persists across restart")

        // Collapsed/tiny frame must NOT overwrite a valid saved frame.
        reloadedMainStore.saveFrame(CGRect(x: 0, y: 0, width: 420, height: 280))
        expectEqual(reloadedMainStore.savedFrame(), customMain, "invalid tiny frame does not overwrite valid main frame")

        let restoredSecondaryMain = MainWindowFrameSizing.resolveFrame(
            savedFrame: reloadedMainStore.savedFrame(),
            availableVisibleFrames: [primaryScreen, secondaryScreen],
            fallbackVisibleFrame: primaryScreen
        )
        expectEqual(restoredSecondaryMain, customMain, "main window restores exact size and position on secondary screen")

        let restoredAfterUnplug = MainWindowFrameSizing.resolveFrame(
            savedFrame: reloadedMainStore.savedFrame(),
            availableVisibleFrames: [primaryScreen],
            fallbackVisibleFrame: primaryScreen
        )
        expectEqual(restoredAfterUnplug.size, customMain.size, "main window size kept when it fits primary screen")
        expectTrue(
            restoredAfterUnplug.minX >= primaryScreen.minX && restoredAfterUnplug.maxX <= primaryScreen.maxX
                && restoredAfterUnplug.minY >= primaryScreen.minY && restoredAfterUnplug.maxY <= primaryScreen.maxY,
            "main window origin clamped onto primary screen after monitor unplug"
        )

        let restoredOnSmall = MainWindowFrameSizing.resolveFrame(
            savedFrame: CGRect(x: 50, y: 50, width: 1500, height: 950),
            availableVisibleFrames: [smallDisplay],
            fallbackVisibleFrame: smallDisplay
        )
        expectEqual(restoredOnSmall.size, smallDisplay.size, "oversized saved main frame clamps to small display")
        reloadedMainStore.clear()
        expectEqual(reloadedMainStore.savedFrame(), nil, "clear removes saved main frame")

        // 14. Stage presentation policy separates active Exit Session from passive Session Paused
        expectEqual(
            DesktopStagePresentationPolicy.resolveBodyMode(isStageActive: true, isExitingSession: false),
            .activeStage,
            "active stream renders live desktop stage"
        )
        expectEqual(
            DesktopStagePresentationPolicy.resolveBodyMode(isStageActive: false, isExitingSession: false),
            .pausedOrInterrupted,
            "passive disconnect/pause keeps Session Paused card with Reconnect"
        )
        expectEqual(
            DesktopStagePresentationPolicy.resolveBodyMode(isStageActive: false, isExitingSession: true),
            .exiting,
            "intentional Exit Session never flashes or stays on Session Paused"
        )
        expectEqual(
            DesktopStagePresentationPolicy.resolveBodyMode(isStageActive: true, isExitingSession: true),
            .exiting,
            "intentional Exit Session immediately enters exiting mode before disconnect completes"
        )

        #if os(macOS)
        // 12. AppKit aspect-ratio unlock must restore resizeIncrements to (1, 1) so exiting fullscreen never hits NSWindow.m:1086
        MainActor.assumeIsolated {
            let win = NSWindow(
                contentRect: NSRect(x: 100, y: 100, width: 800, height: 600),
                styleMask: [.titled, .closable, .resizable],
                backing: .buffered,
                defer: false
            )
            win.isReleasedWhenClosed = false
            DesktopWindowSizing.applyContentAspectRatio(videoWidth: 1920, videoHeight: 1080, unlocked: false, to: win)
            expectEqual(win.contentAspectRatio, NSSize(width: 1920, height: 1080), "1:1 lock sets positive contentAspectRatio")

            DesktopWindowSizing.clearContentAspectRatio(on: win)
            expectEqual(win.contentAspectRatio, .zero, "clearContentAspectRatio resets contentAspectRatio to zero")
            expectEqual(win.resizeIncrements, NSSize(width: 1, height: 1), "clearContentAspectRatio restores resizeIncrements to (1,1)")
            expectEqual(win.contentResizeIncrements, NSSize(width: 1, height: 1), "clearContentAspectRatio restores contentResizeIncrements to (1,1)")

            DesktopWindowSizing.applyContentAspectRatio(videoWidth: 1920, videoHeight: 1080, unlocked: true, to: win)
            expectEqual(win.resizeIncrements, NSSize(width: 1, height: 1), "unlocked applyContentAspectRatio keeps resizeIncrements at (1,1)")

            DesktopWindowSizing.applyContentAspectRatio(videoWidth: 0, videoHeight: 0, unlocked: false, to: win)
            expectEqual(win.resizeIncrements, NSSize(width: 1, height: 1), "zero video dimensions keep resizeIncrements at (1,1)")

            var dismissedImmediately = false
            var completedImmediately = false
            DesktopWindowSizing.registerRemoteDesktopWindow(win, forHost: "test-host")
            DesktopWindowSizing.dismissRemoteDesktopWindowSafely(
                hostKey: "test-host",
                dismiss: { dismissedImmediately = true },
                onComplete: { completedImmediately = true }
            )
            expectTrue(dismissedImmediately, "non-fullscreen remote desktop window dismisses immediately")
            expectTrue(completedImmediately, "non-fullscreen remote desktop window invokes onComplete to reveal main window")
            expectEqual(DesktopWindowSizing.isRegisteredRemoteDesktopWindow(win), false, "dismiss unregisters remote desktop window")

            // 15. When SwiftUI dismissWindow no-ops on a visible macOS standalone window, AppKit close() guarantees teardown
            let stuckWin = MockRemoteDesktopWindow(
                contentRect: NSRect(x: 100, y: 100, width: 800, height: 600),
                styleMask: [.titled, .closable, .resizable],
                backing: .buffered,
                defer: false
            )
            stuckWin.isReleasedWhenClosed = false
            stuckWin.mockVisible = true
            DesktopWindowSizing.registerRemoteDesktopWindow(stuckWin, forHost: "predator")
            var stuckDismissCalled = false
            var stuckCompleted = false
            DesktopWindowSizing.dismissRemoteDesktopWindowSafely(
                hostKey: "predator",
                dismiss: {
                    // Simulate SwiftUI dismissWindow silently failing to close the NSWindow
                    stuckDismissCalled = true
                },
                onComplete: {
                    stuckCompleted = true
                }
            )
            expectTrue(stuckDismissCalled, "SwiftUI dismiss closure is still attempted")
            expectEqual(stuckWin.closeCallCount, 1, "AppKit close() fallback destroys standalone window when dismissWindow no-ops")
            expectEqual(stuckWin.mockVisible, false, "standalone window is no longer visible after fallback close()")
            expectTrue(stuckCompleted, "onComplete runs after AppKit close() fallback to activate main window")
            expectEqual(DesktopWindowSizing.isRegisteredRemoteDesktopWindow(stuckWin), false, "closed standalone window is unregistered")

            // 16. Main window is never registered as a remote desktop window and never closed by dismissRemoteDesktopWindowSafely
            let mainWin = MockRemoteDesktopWindow(
                contentRect: NSRect(x: 120, y: 120, width: 1120, height: 740),
                styleMask: [.titled, .closable, .miniaturizable, .resizable],
                backing: .buffered,
                defer: false
            )
            mainWin.isReleasedWhenClosed = false
            mainWin.mockVisible = true
            DesktopWindowSizing.registerMainWindow(mainWin)
            DesktopWindowSizing.registerRemoteDesktopWindow(mainWin, forHost: "main-host")
            expectEqual(DesktopWindowSizing.isRegisteredRemoteDesktopWindow(mainWin), false, "main window cannot be registered as remote desktop window")
            expectTrue(DesktopWindowSizing.resolveRemoteDesktopWindow(forHost: "main-host") == nil, "resolveRemoteDesktopWindow never returns main window")
            var mainFallbackDismissCalled = false
            var mainFallbackCompleteCalled = false
            DesktopWindowSizing.dismissRemoteDesktopWindowSafely(
                hostKey: "main-host",
                dismiss: { mainFallbackDismissCalled = true },
                onComplete: { mainFallbackCompleteCalled = true }
            )
            expectEqual(mainWin.closeCallCount, 0, "main window is never closed by dismissRemoteDesktopWindowSafely")
            expectTrue(mainFallbackDismissCalled && mainFallbackCompleteCalled, "unresolved hostKey still runs dismiss and onComplete safely")

            // 17. Fullscreen remote desktop window exits fullscreen BEFORE closing, ignores re-entrant exit, and closes on didExitFullScreenNotification
            let fsWin = MockRemoteDesktopWindow(
                contentRect: NSRect(x: 0, y: 0, width: 1440, height: 900),
                styleMask: [.titled, .closable, .miniaturizable, .resizable],
                backing: .buffered,
                defer: false
            )
            fsWin.isReleasedWhenClosed = false
            fsWin.mockVisible = true
            fsWin.mockFullScreen = true
            DesktopWindowSizing.applyContentAspectRatio(videoWidth: 1920, videoHeight: 1080, unlocked: false, to: fsWin)
            DesktopWindowSizing.registerRemoteDesktopWindow(fsWin, forHost: "fs-host")
            var fsDismissCount = 0
            var fsCompleteCount = 0
            DesktopWindowSizing.dismissRemoteDesktopWindowSafely(
                hostKey: "fs-host",
                dismiss: { fsDismissCount += 1 },
                onComplete: { fsCompleteCount += 1 }
            )
            expectEqual(fsWin.toggleFullScreenCallCount, 1, "fullscreen Exit Session calls toggleFullScreen first")
            expectEqual(fsWin.resizeIncrements, NSSize(width: 1, height: 1), "fullscreen Exit Session clears aspect ratio before exiting fullscreen")
            expectEqual(fsWin.closeCallCount, 0, "fullscreen window does not close before didExitFullScreenNotification")
            expectEqual(DesktopWindowSizing.isClosingRemoteDesktopWindow(fsWin), true, "window marked closing during fullscreen exit")

            // Re-entrant exit while fullscreen exit is in flight must be ignored (never re-toggle fullscreen)
            DesktopWindowSizing.dismissRemoteDesktopWindowSafely(
                hostKey: "fs-host",
                dismiss: { fsDismissCount += 1 },
                onComplete: { fsCompleteCount += 1 }
            )
            expectEqual(fsWin.toggleFullScreenCallCount, 1, "re-entrant Exit Session does not double-toggle fullscreen")

            // Simulate AppKit finishing fullscreen exit
            fsWin.mockFullScreen = false
            NotificationCenter.default.post(name: NSWindow.didExitFullScreenNotification, object: fsWin)
            let fsExitDeadline = Date().addingTimeInterval(1.2)
            while fsCompleteCount == 0 && Date() < fsExitDeadline {
                RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            }
            expectEqual(fsDismissCount, 1, "fullscreen window calls dismiss exactly once after exiting fullscreen")
            expectEqual(fsWin.closeCallCount, 1, "fullscreen window closes via AppKit fallback after exiting fullscreen")
            expectEqual(fsCompleteCount, 1, "fullscreen window invokes onComplete exactly once to restore main window")
            expectEqual(DesktopWindowSizing.isClosingRemoteDesktopWindow(fsWin), false, "closing flag cleared after window closes")

            // 13. Windowed remote-desktop chrome keeps opaque titlebar above content and all traffic lights visible
            let chromeWin = NSWindow(
                contentRect: NSRect(x: 100, y: 100, width: 800, height: 600),
                styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView],
                backing: .buffered,
                defer: false
            )
            let toolbar = NSToolbar(identifier: "test.remote.chrome.toolbar")
            toolbar.isVisible = true
            chromeWin.toolbar = toolbar
            chromeWin.titlebarAppearsTransparent = true
            chromeWin.titleVisibility = .visible
            for buttonType in [NSWindow.ButtonType.closeButton, .miniaturizeButton, .zoomButton] {
                chromeWin.standardWindowButton(buttonType)?.isHidden = true
                chromeWin.standardWindowButton(buttonType)?.alphaValue = 0.0
            }

            DesktopWindowSizing.applyWindowedRemoteDesktopChrome(to: chromeWin)
            expectEqual(chromeWin.styleMask.contains(.fullSizeContentView), false, "windowed chrome removes fullSizeContentView")
            expectTrue(
                chromeWin.styleMask.isSuperset(of: [.titled, .closable, .miniaturizable, .resizable]),
                "windowed chrome preserves standard window controls styleMask"
            )
            expectEqual(chromeWin.titlebarAppearsTransparent, false, "windowed chrome keeps titlebar opaque")
            expectEqual(chromeWin.titleVisibility, .hidden, "windowed chrome hides text title")
            expectEqual(chromeWin.toolbar?.isVisible, false, "windowed chrome hides NSToolbar without hiding titlebar")
            expectTrue(
                chromeWin.frame.height - chromeWin.contentLayoutRect.height > 0,
                "windowed chrome preserves non-zero titlebar height above contentLayoutRect"
            )
            for (name, buttonType) in [("close", NSWindow.ButtonType.closeButton), ("miniaturize", .miniaturizeButton), ("zoom", .zoomButton)] {
                if let btn = chromeWin.standardWindowButton(buttonType) {
                    expectEqual(btn.isHidden, false, "windowed chrome unhides \(name) traffic light")
                    expectEqual(btn.isHiddenOrHasHiddenAncestor, false, "windowed chrome keeps \(name) traffic light visible in hierarchy")
                    expectEqual(btn.alphaValue, 1.0, "windowed chrome restores \(name) traffic light alpha to 1.0")
                } else {
                    expectTrue(false, "windowed chrome must have \(name) standardWindowButton")
                }
            }

            // 14. Windowed remote-desktop chrome with keepToolbarVisible:true keeps unified compact toolbar visible with opaque titlebar and traffic lights
            DesktopWindowSizing.applyWindowedRemoteDesktopChrome(to: chromeWin, keepToolbarVisible: true)
            expectEqual(chromeWin.toolbar?.isVisible, true, "windowed chrome keeps toolbar visible when session toolbar controls are attached")
            expectEqual(chromeWin.toolbarStyle, .unifiedCompact, "windowed chrome uses compact unified toolbar style for session topbar controls")
            expectEqual(chromeWin.titlebarAppearsTransparent, false, "toolbar-enabled windowed chrome keeps titlebar opaque")
            expectEqual(chromeWin.styleMask.contains(.fullSizeContentView), false, "toolbar-enabled windowed chrome removes fullSizeContentView")
            for (name, buttonType) in [("close", NSWindow.ButtonType.closeButton), ("miniaturize", .miniaturizeButton), ("zoom", .zoomButton)] {
                if let btn = chromeWin.standardWindowButton(buttonType) {
                    expectEqual(btn.isHidden, false, "toolbar-enabled windowed chrome preserves \(name) traffic light")
                    expectEqual(btn.alphaValue, 1.0, "toolbar-enabled windowed chrome preserves \(name) traffic light alpha")
                }
            }
        }
        #endif

        if failed > 0 {
            fputs("DesktopWindowSizingTests: \(passed) passed, \(failed) failed\n", stderr)
            exit(1)
        }
        print("DesktopWindowSizingTests: \(passed) passed, 0 failed")
    }
}
