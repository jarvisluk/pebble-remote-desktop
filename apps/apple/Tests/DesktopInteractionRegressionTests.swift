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

if failed > 0 {
    fputs("DesktopInteractionRegressionTests: \(passed) passed, \(failed) failed\n", stderr)
    exit(1)
}
print("DesktopInteractionRegressionTests: \(passed) passed, 0 failed")
