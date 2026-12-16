# Repository Engineering Rules

## Mandatory UI Visual Walkthrough (Every UI Change)

Whenever ANY change touches UI (SwiftUI iOS/iPadOS/macOS, Jetpack Compose Android, or Web UI):

1. **Walk through every modified screen/state visually before shipping or installing to a physical device.** Never rely solely on compilation (`swiftc`, `xcodebuild`, `gradlew`, or `go test`).
2. **Capture real rendered screenshots** on the target simulator / emulator / native window (`xcrun simctl io booted screenshot`, macOS window capture, or Android emulator screenshot) for every screen you edited, and inspect each image directly.
3. **Verify zero visual defects**:
   - No overlapping text, icons, or mascot badges (especially in iOS Liquid Glass navigation toolbars and Dynamic Island / safe-area edges).
   - No unintended text wrapping, clipping, or truncation on iPhone portrait width.
   - Clean spacing between floating control bars and system tab bars / home indicators.
4. **Re-capture after every fix** until every touched screen passes visual inspection, then build and install to physical devices.

