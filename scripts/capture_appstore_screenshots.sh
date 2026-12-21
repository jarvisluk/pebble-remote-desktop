#!/usr/bin/env bash
set -euo pipefail

WORKTREE="${1:-/Users/junrong/codespace/pebble-remote-desktop-worktrees/appstore-showcase}"
IOS_APP_PATH="${2:-/tmp/pebble-showcase-dd/Build/Products/Debug-iphonesimulator/PebbleRemoteDesktop.app}"
MAC_APP_BIN="${3:-/tmp/pebble-showcase-mac-dd/Build/Products/Debug/PebbleRemoteDesktop.app/Contents/MacOS/PebbleRemoteDesktop}"
OUT_BASE="$WORKTREE/docs/appstore/screenshots"
BUNDLE_ID="com.jarvislu.pebble-remote-desktop"

# Official Pebble Showcase Hardware Targets (per repo standard):
# - iPhone: Base Pro model (iPhone 18 Pro, non-Max)
# - iPad:   iPad Pro 11-inch (M5) in Landscape orientation
# - macOS:  Native PebbleRemoteDesktop-macOS window
IPHONE_UDID="FD006E19-2762-4F7E-8A09-B1345C631024"
IPAD_UDID="11B932B3-26F3-4FD2-A89E-5266415D8ABF"

SCENES=(
  "computers:01_computers.png"
  "desktop:02_desktop.png"
  "terminal:03_terminal.png"
  "vault:04_vault.png"
  "onboarding:05_onboarding.png"
)

MAC_SCENES=(
  "computers:01_computers.png"
  "desktop:02_desktop.png"
  "terminal:03_terminal.png"
  "vault:04_vault.png"
)

LOCALES=("en-US:en:(en)" "zh-Hans:zh-Hans:(zh-Hans)")

if [[ ! -d "$IOS_APP_PATH" ]]; then
  echo "ERROR: iOS app bundle not found at $IOS_APP_PATH" >&2
  exit 1
fi

capture_ios_device() {
  local dev_key="$1"
  local udid="$2"
  local extra_arg="${3:-}"

  echo "=== Preparing simulator $dev_key ($udid) ==="
  xcrun simctl boot "$udid" 2>/dev/null || true
  xcrun simctl bootstatus "$udid" -b
  xcrun simctl ui "$udid" appearance light
  xcrun simctl status_bar "$udid" override --time "9:41" --batteryState charged --batteryLevel 100 --wifiBars 3 --cellularBars 4
  xcrun simctl uninstall "$udid" "$BUNDLE_ID" 2>/dev/null || true
  xcrun simctl install "$udid" "$IOS_APP_PATH"

  for loc in "${LOCALES[@]}"; do
    IFS=':' read -r loc_key short_lang apple_lang <<< "$loc"
    local raw_dir="$OUT_BASE/raw/$loc_key/$dev_key"
    mkdir -p "$raw_dir"

    for entry in "${SCENES[@]}"; do
      local scene="${entry%%:*}"
      local fname="${entry##*:}"
      local out_png="$raw_dir/$fname"

      xcrun simctl terminate "$udid" "$BUNDLE_ID" 2>/dev/null || true
      if [[ -n "$extra_arg" ]]; then
        xcrun simctl launch "$udid" "$BUNDLE_ID" \
          "-AppleLanguages" "$apple_lang" \
          "--appearance-light" \
          "--showcase-lang=$short_lang" \
          "$extra_arg" \
          "--showcase=$scene" >/dev/null
      else
        xcrun simctl launch "$udid" "$BUNDLE_ID" \
          "-AppleLanguages" "$apple_lang" \
          "--appearance-light" \
          "--showcase-lang=$short_lang" \
          "--showcase=$scene" >/dev/null
      fi

      if [[ "$scene" == "terminal" ]]; then
        sleep 4.5
      elif [[ "$scene" == "computers" || "$scene" == "desktop" ]]; then
        sleep 3.0
      else
        sleep 2.4
      fi
      xcrun simctl io "$udid" screenshot "$out_png"
      if [[ "$extra_arg" == "--showcase-landscape" ]]; then
        local pw ph
        pw=$(sips -g pixelWidth "$out_png" | awk '/pixelWidth/{print $2}')
        ph=$(sips -g pixelHeight "$out_png" | awk '/pixelHeight/{print $2}')
        if [[ "$pw" -lt "$ph" ]]; then
          echo "ERROR: $out_png captured in portrait (${pw}x${ph}); rotate iPad simulator to Landscape in DeviceHub first!" >&2
          exit 1
        fi
      fi
      echo "Captured $out_png ($(sips -g pixelWidth -g pixelHeight "$out_png" | awk '/pixel/{printf "%s ", $2}'))"
    done
  done
}

capture_ios_device "iphone-pro" "$IPHONE_UDID" ""
capture_ios_device "ipad-11-landscape" "$IPAD_UDID" "--showcase-landscape"

# Generate clean macOS workstation preview thumbnails so macOS showcase matches iOS
mkdir -p /tmp/pebble-showcase-macos-thumbs
swift -e '
import AppKit
import CoreGraphics
import Foundation

func makeThumb(_ outPath: String, _ w: Int, _ h: Int, _ c1: (CGFloat,CGFloat,CGFloat), _ c2: (CGFloat,CGFloat,CGFloat), _ title: String) {
    let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: w, pixelsHigh: h, bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
    rep.size = NSSize(width: w, height: h)
    NSGraphicsContext.saveGraphicsState()
    let ctx = NSGraphicsContext(bitmapImageRep: rep)!
    NSGraphicsContext.current = ctx
    let cg = ctx.cgContext
    let cs = CGColorSpaceCreateDeviceRGB()
    let grad = CGGradient(colorsSpace: cs, colors: [
        NSColor(srgbRed: c1.0, green: c1.1, blue: c1.2, alpha: 1).cgColor,
        NSColor(srgbRed: c2.0, green: c2.1, blue: c2.2, alpha: 1).cgColor
    ] as CFArray, locations: [0, 1])!
    cg.drawLinearGradient(grad, start: .zero, end: CGPoint(x: w, y: h), options: [])
    // Clean IDE window mock
    let winRect = CGRect(x: CGFloat(w)*0.09, y: CGFloat(h)*0.11, width: CGFloat(w)*0.82, height: CGFloat(h)*0.78)
    let path = NSBezierPath(roundedRect: winRect, xRadius: CGFloat(w)*0.015, yRadius: CGFloat(w)*0.015)
    NSColor(srgbRed: 0.11, green: 0.12, blue: 0.16, alpha: 0.96).setFill()
    path.fill()
    NSColor.white.withAlphaComponent(0.12).setStroke()
    path.lineWidth = 2
    path.stroke()
    // Traffic lights
    let dots: [NSColor] = [
        NSColor(srgbRed: 1.0, green: 0.37, blue: 0.34, alpha: 1),
        NSColor(srgbRed: 1.0, green: 0.74, blue: 0.18, alpha: 1),
        NSColor(srgbRed: 0.15, green: 0.79, blue: 0.25, alpha: 1),
    ]
    let s = CGFloat(w) / 1280.0
    for (i, d) in dots.enumerated() {
        d.setFill()
        NSBezierPath(ovalIn: CGRect(x: winRect.minX + (20 + CGFloat(i)*20)*s, y: winRect.maxY - 30*s, width: 12*s, height: 12*s)).fill()
    }
    let attrs: [NSAttributedString.Key: Any] = [
        .font: NSFont.monospacedSystemFont(ofSize: 18*s, weight: .semibold),
        .foregroundColor: NSColor(srgbRed: 0.49, green: 0.69, blue: 0.89, alpha: 1)
    ]
    (title as NSString).draw(at: CGPoint(x: winRect.minX + 32*s, y: winRect.maxY - 96*s), withAttributes: attrs)
    for row in 0..<12 {
        let rw = CGFloat(((row * 73) % 45) + 28) / 100.0 * (winRect.width - 100*s)
        let bar = CGRect(x: winRect.minX + 36*s, y: winRect.maxY - CGFloat(145 + row*32)*s, width: rw, height: 12*s)
        NSColor.white.withAlphaComponent(row % 3 == 0 ? 0.28 : 0.14).setFill()
        NSBezierPath(roundedRect: bar, xRadius: 6*s, yRadius: 6*s).fill()
    }
    NSGraphicsContext.restoreGraphicsState()
    if let data = rep.representation(using: .jpeg, properties: [.compressionFactor: 0.9]) {
        try? data.write(to: URL(fileURLWithPath: outPath))
    }
}
makeThumb("/tmp/pebble-showcase-macos-thumbs/mbp.jpg", 1280, 720, (0.14, 0.22, 0.34), (0.35, 0.56, 0.78), "PebbleDesktopKit · SmoothDesktopSession.swift")
makeThumb("/tmp/pebble-showcase-macos-thumbs/desktop_hero.jpg", 2560, 1440, (0.14, 0.22, 0.34), (0.35, 0.56, 0.78), "PebbleDesktopKit · QUIC 60 FPS HEVC Pipeline")
makeThumb("/tmp/pebble-showcase-macos-thumbs/studio.jpg", 1280, 720, (0.07, 0.14, 0.22), (0.14, 0.32, 0.42), "Mac Studio Ultra · Release Build Pipeline")
makeThumb("/tmp/pebble-showcase-macos-thumbs/ubuntu.jpg", 1280, 720, (0.12, 0.10, 0.22), (0.24, 0.18, 0.38), "Ubuntu RTX 4090 · CUDA Training Telemetry")
makeThumb("/tmp/pebble-showcase-macos-thumbs/win.jpg", 1280, 720, (0.08, 0.15, 0.28), (0.16, 0.32, 0.54), "Windows Dev Box · Direct3D DXGI Capture")
'

# Capture native macOS Pebble Desktop screenshots
if [[ -x "$MAC_APP_BIN" ]]; then
  echo "=== Capturing native macOS Pebble Desktop screenshots ==="
  for loc in "${LOCALES[@]}"; do
    IFS=':' read -r loc_key short_lang apple_lang <<< "$loc"
    raw_dir="$OUT_BASE/raw/$loc_key/macos"
    mkdir -p "$raw_dir"

    for entry in "${MAC_SCENES[@]}"; do
      scene="${entry%%:*}"
      fname="${entry##*:}"
      out_png="$raw_dir/$fname"

      pkill -f "$MAC_APP_BIN" 2>/dev/null || true
      sleep 0.4
      "$MAC_APP_BIN" -AppleLanguages "$apple_lang" --appearance-light "--showcase-lang=$short_lang" "--showcase=$scene" >/tmp/pebble-mac-showcase.log 2>&1 &
      MAC_PID=$!
      if [[ "$scene" == "terminal" ]]; then
        sleep 4.0
      else
        sleep 2.8
      fi

      WIN_ID=$(swift -e "
import CoreGraphics
import Foundation
let targetPID = Int32($MAC_PID)
let opts = CGWindowListOption(arrayLiteral: .optionOnScreenOnly, .excludeDesktopElements)
if let list = CGWindowListCopyWindowInfo(opts, kCGNullWindowID) as? [[String: Any]] {
    var bestID: Int = 0
    var bestArea: Double = 0
    for w in list {
        if let pid = w[kCGWindowOwnerPID as String] as? Int32, pid == targetPID,
           let bounds = w[kCGWindowBounds as String] as? [String: Double],
           let wid = w[kCGWindowNumber as String] as? Int {
            let area = (bounds[\"Width\"] ?? 0) * (bounds[\"Height\"] ?? 0)
            if area > bestArea {
                bestArea = area
                bestID = wid
            }
        }
    }
    if bestID > 0 { print(bestID) }
}
" 2>/dev/null || true)

      if [[ -n "$WIN_ID" ]]; then
        screencapture -l "$WIN_ID" -o -x "$out_png"
        echo "Captured macOS $out_png (window $WIN_ID)"
      else
        echo "WARN: Could not find macOS window for $loc_key/$scene" >&2
      fi
      kill "$MAC_PID" 2>/dev/null || true
      wait "$MAC_PID" 2>/dev/null || true
    done
  done
else
  echo "WARN: macOS binary not found at $MAC_APP_BIN" >&2
fi

echo "=== Composing Apple-framed Pebble-branded showcase assets ==="
swift "$WORKTREE/scripts/compose_appstore_screenshots.swift" "$OUT_BASE"
echo "=== Done! ==="
