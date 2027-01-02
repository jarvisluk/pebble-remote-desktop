import Foundation

// Fast standalone regression test verifying macOS Press-and-Hold repeat bypass
// and stationary touch long-press right-click vs drag classification parity.
enum SmoothMacRepeatPolicy {
    static func shouldBypassPressAndHoldOnRepeat(
        isARepeat: Bool,
        hasMarkedText: Bool,
        hasShortcutMod: Bool,
        isSpecialKey: Bool,
        characters: String?
    ) -> Bool {
        guard isARepeat, !hasMarkedText, !hasShortcutMod, !isSpecialKey,
              let chars = characters, !chars.isEmpty else {
            return false
        }
        return true
    }
}

enum TouchLongPressReleaseAction: Equatable {
    case rightClick
    case endDrag
    case ignore

    static func classify(readOnly: Bool, didMove: Bool) -> TouchLongPressReleaseAction {
        if readOnly { return .ignore }
        return didMove ? .endDrag : .rightClick
    }
}

var passed = 0
var failed = 0

func expect<T: Equatable>(_ actual: T, _ expected: T, _ label: String) {
    if actual == expected {
        passed += 1
    } else {
        failed += 1
        fputs("FAIL [\(label)]: got \(actual), want \(expected)\n", stderr)
    }
}

// 1. Repeated printable key bypasses macOS Press-and-Hold accent popup
expect(
    SmoothMacRepeatPolicy.shouldBypassPressAndHoldOnRepeat(
        isARepeat: true,
        hasMarkedText: false,
        hasShortcutMod: false,
        isSpecialKey: false,
        characters: "a"
    ),
    true,
    "printable repeat bypasses Press-and-Hold"
)

// 2. Initial keyDown goes through NSTextInputClient IME
expect(
    SmoothMacRepeatPolicy.shouldBypassPressAndHoldOnRepeat(
        isARepeat: false,
        hasMarkedText: false,
        hasShortcutMod: false,
        isSpecialKey: false,
        characters: "a"
    ),
    false,
    "initial keyDown preserves IME path"
)

// 3. Active IME composition never bypassed
expect(
    SmoothMacRepeatPolicy.shouldBypassPressAndHoldOnRepeat(
        isARepeat: true,
        hasMarkedText: true,
        hasShortcutMod: false,
        isSpecialKey: false,
        characters: "a"
    ),
    false,
    "marked text IME composition never bypassed"
)

// 4. Shortcuts and special keys use key_down(repeat:true), not text repeat
expect(
    SmoothMacRepeatPolicy.shouldBypassPressAndHoldOnRepeat(
        isARepeat: true,
        hasMarkedText: false,
        hasShortcutMod: true,
        isSpecialKey: false,
        characters: "c"
    ),
    false,
    "shortcut mod uses key_down"
)
expect(
    SmoothMacRepeatPolicy.shouldBypassPressAndHoldOnRepeat(
        isARepeat: true,
        hasMarkedText: false,
        hasShortcutMod: false,
        isSpecialKey: true,
        characters: "\u{7F}"
    ),
    false,
    "special key uses key_down(repeat:true)"
)

// 5. Stationary long-press -> rightClick; moved long-press -> endDrag; viewOnly -> ignore
expect(TouchLongPressReleaseAction.classify(readOnly: false, didMove: false), .rightClick, "stationary long-press fires rightClick")
expect(TouchLongPressReleaseAction.classify(readOnly: false, didMove: true), .endDrag, "moved long-press ends drag")
expect(TouchLongPressReleaseAction.classify(readOnly: true, didMove: false), .ignore, "viewOnly ignores long-press")

// 6. Source contract: SmoothHardwareDesktopView, SmoothDesktopSession, RemoteDesktopView & Platform
// wire lossless continuous trackpad scroll + directionInverted + remote Space/Mission Control actions & shortcuts
let testsDir = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
let appleDir = testsDir.deletingLastPathComponent()
let viewSrc = (try? String(contentsOf: appleDir.appendingPathComponent("PebbleRemoteDesktop/Views/SmoothHardwareDesktopView.swift"), encoding: .utf8)) ?? ""
let sessionSrc = (try? String(contentsOf: appleDir.appendingPathComponent("PebbleRemoteDesktop/Core/SmoothDesktopSession.swift"), encoding: .utf8)) ?? ""
let remoteViewSrc = (try? String(contentsOf: appleDir.appendingPathComponent("PebbleRemoteDesktop/Views/RemoteDesktopView.swift"), encoding: .utf8)) ?? ""
let platformSrc = (try? String(contentsOf: appleDir.appendingPathComponent("PebbleRemoteDesktop/Design/Platform.swift"), encoding: .utf8)) ?? ""

expect(viewSrc.contains("DesktopMacScrollHelper.normalizeDiscreteWheel("), true, "SmoothHardwareDesktopView uses DesktopMacScrollHelper.normalizeDiscreteWheel")
expect(viewSrc.contains("DesktopMacScrollHelper.shouldStripShift("), true, "SmoothHardwareDesktopView strips shift on horizontal line wheel")
expect(viewSrc.contains("DesktopMacScrollHelper.phaseString("), true, "SmoothHardwareDesktopView forwards scroll phase")
expect(viewSrc.contains("DesktopMacScrollHelper.momentumPhaseString("), true, "SmoothHardwareDesktopView forwards momentumPhase")
expect(viewSrc.contains("DesktopMacScrollHelper.isLifecycleBoundary("), true, "SmoothHardwareDesktopView forwards zero-delta lifecycle boundaries")
expect(viewSrc.contains("DesktopMacScrollHelper.normalizePreciseDelta("), true, "SmoothHardwareDesktopView preserves fractional trackpad deltas")
expect(viewSrc.contains("isDirectionInvertedFromDevice"), true, "SmoothHardwareDesktopView forwards device natural scroll inversion")
expect(viewSrc.contains("DesktopMacScrollAccumulator"), false, "SmoothHardwareDesktopView removes lossy integer scrollAccumulator")
expect(viewSrc.contains("DesktopRemoteSystemShortcut.match("), true, "SmoothHardwareDesktopView handles non-conflicting remote Space/Mission Control shortcuts")
expect(viewSrc.contains("scrollUnit: \"line\""), true, "SmoothHardwareDesktopView emits discrete line scrollUnit")
expect(viewSrc.contains("scrollUnit: \"pixel\""), true, "SmoothHardwareDesktopView emits continuous pixel scrollUnit")

expect(sessionSrc.contains("momentumPhase: String? = nil"), true, "SmoothDesktopSession.sendScroll accepts momentumPhase")
expect(sessionSrc.contains("directionInverted: Bool? = nil"), true, "SmoothDesktopSession.sendScroll accepts directionInverted")
expect(sessionSrc.contains("dx: Double"), true, "SmoothDesktopSession.sendScroll accepts fractional Double deltas")
expect(sessionSrc.contains("payload[\"scrollUnit\"] = scrollUnit"), true, "SmoothDesktopSession forwards scrollUnit with modifiers")
expect(sessionSrc.contains("payload[\"directionInverted\"] = directionInverted"), true, "SmoothDesktopSession forwards directionInverted with modifiers")
expect(sessionSrc.contains("func switchRemoteSpaceLeft()"), true, "SmoothDesktopSession exposes switchRemoteSpaceLeft")
expect(sessionSrc.contains("func switchRemoteSpaceRight()"), true, "SmoothDesktopSession exposes switchRemoteSpaceRight")
expect(sessionSrc.contains("func triggerRemoteMissionControl()"), true, "SmoothDesktopSession exposes triggerRemoteMissionControl")

expect(remoteViewSrc.contains(".pebbleRemoteDesktopWindowToolbar("), true, "RemoteDesktopView attaches native macOS window topbar Space/Mission Control toolbar")
expect(remoteViewSrc.contains("desktop_remote_spaces"), true, "RemoteDesktopView drawer includes localized Remote Spaces actions")
expect(platformSrc.contains("ToolbarItem(placement: .principal)"), true, "Platform.swift implements native SwiftUI ToolbarItem for remote Spaces")
expect(platformSrc.contains("PebbleRemoteSpaceToolbarItems("), true, "Platform.swift delegates remote Space toolbar controls to shared PebbleRemoteSpaceToolbarItems")
expect(platformSrc.contains("includeKeyboardShortcuts: true"), true, "Platform.swift enables non-conflicting Ctrl+Opt+Cmd+Arrow shortcuts on PebbleRemoteSpaceToolbarItems")
expect(platformSrc.contains("case .spaceLeft: onSpaceLeft()") && platformSrc.contains("case .missionControl: onMissionControl()") && platformSrc.contains("case .spaceRight: onSpaceRight()"), true, "Platform.swift wires spaceLeft, missionControl, and spaceRight actions")

// 7. Remote system shortcut matcher unit tests (Ctrl+Opt+Cmd+Arrow only; never conflicts with local Ctrl+Arrow or Cmd/Opt editing)
enum RemoteSystemActionContract: Equatable {
    case spaceLeft
    case spaceRight
    case missionControl

    static func match(key: String, modifiers: [String]) -> RemoteSystemActionContract? {
        guard modifiers.count == 3,
              modifiers.contains("Control"),
              modifiers.contains("Alt"),
              modifiers.contains("Meta") else {
            return nil
        }
        switch key {
        case "ArrowLeft": return .spaceLeft
        case "ArrowRight": return .spaceRight
        case "ArrowUp": return .missionControl
        default: return nil
        }
    }
}
expect(RemoteSystemActionContract.match(key: "ArrowLeft", modifiers: ["Control", "Alt", "Meta"]), .spaceLeft, "Ctrl+Opt+Cmd+Left -> spaceLeft")
expect(RemoteSystemActionContract.match(key: "ArrowRight", modifiers: ["Meta", "Control", "Alt"]), .spaceRight, "Ctrl+Opt+Cmd+Right -> spaceRight")
expect(RemoteSystemActionContract.match(key: "ArrowUp", modifiers: ["Alt", "Meta", "Control"]), .missionControl, "Ctrl+Opt+Cmd+Up -> missionControl")
expect(RemoteSystemActionContract.match(key: "ArrowLeft", modifiers: ["Control"]), nil, "local Ctrl+Left never intercepted")
expect(RemoteSystemActionContract.match(key: "ArrowLeft", modifiers: ["Meta"]), nil, "Cmd+Left never intercepted")
expect(RemoteSystemActionContract.match(key: "ArrowLeft", modifiers: ["Alt", "Meta"]), nil, "Opt+Cmd+Left tab switch never intercepted")
expect(RemoteSystemActionContract.match(key: "ArrowLeft", modifiers: ["Control", "Alt"]), nil, "Ctrl+Opt+Left window tiling never intercepted")
expect(RemoteSystemActionContract.match(key: "ArrowDown", modifiers: ["Control", "Alt", "Meta"]), nil, "unmapped Ctrl+Opt+Cmd+Down ignored")

if failed > 0 {
    fputs("DesktopInteractionRegressionTests: \(passed) passed, \(failed) failed\n", stderr)
    exit(1)
}
print("DesktopInteractionRegressionTests: \(passed) passed, 0 failed")
