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

// 6. Source contract: SmoothHardwareDesktopView & SmoothDesktopSession wire discrete line vs pixel + phase/momentumPhase
let testsDir = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
let appleDir = testsDir.deletingLastPathComponent()
let viewSrc = (try? String(contentsOf: appleDir.appendingPathComponent("PebbleRemoteDesktop/Views/SmoothHardwareDesktopView.swift"), encoding: .utf8)) ?? ""
let sessionSrc = (try? String(contentsOf: appleDir.appendingPathComponent("PebbleRemoteDesktop/Core/SmoothDesktopSession.swift"), encoding: .utf8)) ?? ""
expect(viewSrc.contains("DesktopMacScrollHelper.normalizeDiscreteWheel("), true, "SmoothHardwareDesktopView uses DesktopMacScrollHelper.normalizeDiscreteWheel")
expect(viewSrc.contains("DesktopMacScrollHelper.shouldStripShift("), true, "SmoothHardwareDesktopView strips shift on horizontal line wheel")
expect(viewSrc.contains("DesktopMacScrollHelper.phaseString("), true, "SmoothHardwareDesktopView forwards scroll phase")
expect(viewSrc.contains("DesktopMacScrollHelper.momentumPhaseString("), true, "SmoothHardwareDesktopView forwards momentumPhase")
expect(viewSrc.contains("scrollUnit: \"line\""), true, "SmoothHardwareDesktopView emits discrete line scrollUnit")
expect(viewSrc.contains("scrollUnit: \"pixel\""), true, "SmoothHardwareDesktopView emits continuous pixel scrollUnit")
expect(sessionSrc.contains("momentumPhase: String? = nil"), true, "SmoothDesktopSession.sendScroll accepts momentumPhase")
expect(sessionSrc.contains("payload[\"scrollUnit\"] = scrollUnit"), true, "SmoothDesktopSession forwards scrollUnit with modifiers")

if failed > 0 {
    fputs("DesktopInteractionRegressionTests: \(passed) passed, \(failed) failed\n", stderr)
    exit(1)
}
print("DesktopInteractionRegressionTests: \(passed) passed, 0 failed")
