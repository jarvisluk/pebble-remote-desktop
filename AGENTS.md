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

## Upstream-First Workflow (`pebble-kit` Single Source of Truth)

`pebble-remote-desktop` is a **consumer** of `../pebble-kit`. All shared remote desktop streaming, V2 wire protocol, hardware video rendering, and multi-touch/keyboard interaction logic belongs upstream in `pebble-kit`:

- **Go backend**: consume `github.com/jarvisluk/pebble-kit/desktop` and `github.com/jarvisluk/pebble-kit/desktop/v2` instead of writing bespoke capture loops, JPEG tickers, or V2 wire parsers in `internal/server/`.
- **Apple clients**: consume `../pebble-kit/sdk/apple/PebbleDesktopKit` instead of duplicating `AVSampleBufferDisplayLayer` renderers, V2 wire parsers, or UIKit/AppKit touch/trackpad/keyboard engines in `apps/apple/`.
- **Android client**: consume `../pebble-kit/sdk/android` once extracted; never embed `WKWebView`/`WebView` wrappers for native streaming.

### Mandatory Change Sequence

1. **Modify in `../pebble-kit` first** (see `../pebble-kit/AGENTS.md` for the 3-layer shared boundary).
2. **Test & visually walk through** the upstream change (Go tests, Swift Package build, and rendered UI screenshots if UI changed).
3. **Sync & verify consumers** by running:
   ```bash
   ../pebble-kit/scripts/sync-consumers.sh --test
   ```
   Resolve any drift warnings before committing.
