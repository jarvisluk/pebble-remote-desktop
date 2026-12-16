#!/usr/bin/env swift
import AppKit
import CoreGraphics
import Foundation

struct RGB {
    let r: CGFloat
    let g: CGFloat
    let b: CGFloat
    let a: CGFloat

    init(hex: UInt32, alpha: CGFloat = 1.0) {
        self.r = CGFloat((hex >> 16) & 0xFF) / 255.0
        self.g = CGFloat((hex >> 8) & 0xFF) / 255.0
        self.b = CGFloat(hex & 0xFF) / 255.0
        self.a = alpha
    }

    var cgColor: CGColor { CGColor(srgbRed: r, green: g, blue: b, alpha: a) }
}

enum Variant {
    case light
    case dark
    case tinted
}

/// Exact canonical Pebble mascot geometry shared with Pebble-Bot.
struct PebbleSpec {
    static let n = 4
    static let circ: CGFloat = 49.0
    static let rot0: CGFloat = .pi / 4.0
    static let sx: CGFloat = 1.02
    static let corner: CGFloat = 0.40
    static let asym: CGFloat = 0.35
    static let verts: [(s: CGFloat, d: CGFloat)] = [
        (0.97, -0.04),
        (1.06,  0.05),
        (0.94, -0.03),
        (1.03,  0.04),
    ]
    static let bodyRotDeg: CGFloat = -8.0
    static let eyeW: CGFloat = 5.0
    static let eyeH: CGFloat = 9.5
    static let eyeGap: CGFloat = 19.0
    static let eyeEx: CGFloat = 54.5
    static let eyeEy: CGFloat = 46.0
    static let eyeLeanDeg: CGFloat = -14.0

    static func polygonVertices() -> [CGPoint] {
        var pts: [CGPoint] = []
        for i in 0..<n {
            let v = verts[i]
            let a = rot0 + (CGFloat(i) / CGFloat(n)) * .pi * 2.0 + v.d * asym * 0.5
            let rr = circ * (1.0 + (v.s - 1.0) * asym)
            pts.append(CGPoint(x: cos(a) * rr * sx, y: (sin(a) * rr) / sx))
        }
        let minX = pts.map(\.x).min()!
        let maxX = pts.map(\.x).max()!
        let minY = pts.map(\.y).min()!
        let maxY = pts.map(\.y).max()!
        let ox = 50.0 - (minX + maxX) / 2.0
        let oy = 50.0 - (minY + maxY) / 2.0
        return pts.map { CGPoint(x: $0.x + ox, y: $0.y + oy) }
    }

    static func cut(_ a: CGPoint, _ b: CGPoint, _ k: CGFloat) -> CGPoint {
        CGPoint(x: a.x + (b.x - a.x) * k, y: a.y + (b.y - a.y) * k)
    }

    static func bodyCGPath() -> CGPath {
        let V = polygonVertices()
        let path = CGMutablePath()
        for i in 0..<V.count {
            let P = V[(i - 1 + V.count) % V.count]
            let v = V[i]
            let N = V[(i + 1) % V.count]
            let start = cut(v, P, corner)
            let end = cut(v, N, corner)
            if i == 0 {
                path.move(to: start)
            } else {
                path.addLine(to: start)
            }
            path.addQuadCurve(to: end, control: v)
        }
        path.closeSubpath()
        return path
    }

    static func bodySVGPathD() -> String {
        let V = polygonVertices()
        func fmt(_ p: CGPoint) -> String { String(format: "%.2f %.2f", Double(p.x), Double(p.y)) }
        var d = ""
        for i in 0..<V.count {
            let P = V[(i - 1 + V.count) % V.count]
            let v = V[i]
            let N = V[(i + 1) % V.count]
            d += (i == 0 ? "M" : "L") + fmt(cut(v, P, corner)) + "Q" + fmt(v) + " " + fmt(cut(v, N, corner))
        }
        return d + "Z"
    }
}

func makeBitmapContext(size: Int) -> (NSBitmapImageRep, CGContext) {
    let rep = NSBitmapImageRep(
        bitmapDataPlanes: nil,
        pixelsWide: size,
        pixelsHigh: size,
        bitsPerSample: 8,
        samplesPerPixel: 4,
        hasAlpha: true,
        isPlanar: false,
        colorSpaceName: .deviceRGB,
        bytesPerRow: 0,
        bitsPerPixel: 0
    )!
    rep.size = NSSize(width: size, height: size)
    let ctx = NSGraphicsContext(bitmapImageRep: rep)!.cgContext
    ctx.setAllowsAntialiasing(true)
    ctx.setShouldAntialias(true)
    ctx.interpolationQuality = .high
    ctx.translateBy(x: 0, y: CGFloat(size))
    ctx.scaleBy(x: 1, y: -1)
    return (rep, ctx)
}

func drawLinearGradient(
    ctx: CGContext,
    colors: [CGColor],
    locations: [CGFloat],
    start: CGPoint,
    end: CGPoint
) {
    let space = CGColorSpace(name: CGColorSpace.sRGB)!
    let grad = CGGradient(colorsSpace: space, colors: colors as CFArray, locations: locations)!
    ctx.drawLinearGradient(grad, start: start, end: end, options: [.drawsBeforeStartLocation, .drawsAfterEndLocation])
}

func drawBackground(ctx: CGContext, rect: CGRect, variant: Variant) {
    switch variant {
    case .light:
        ctx.setFillColor(RGB(hex: 0xFFFFFF).cgColor)
        ctx.fill(rect)
    case .dark:
        drawLinearGradient(
            ctx: ctx,
            colors: [RGB(hex: 0x1E1E1E).cgColor, RGB(hex: 0x141414).cgColor, RGB(hex: 0x0D0D0D).cgColor],
            locations: [0.0, 0.5, 1.0],
            start: CGPoint(x: rect.minX, y: rect.minY),
            end: CGPoint(x: rect.maxX, y: rect.maxY)
        )
    case .tinted:
        ctx.setFillColor(RGB(hex: 0x171717).cgColor)
        ctx.fill(rect)
    }
}

func drawPebbleHead(ctx: CGContext, center: CGPoint, size: CGFloat, variant: Variant) {
    let scale = size / 100.0
    ctx.saveGState()
    ctx.translateBy(x: center.x - 50.0 * scale, y: center.y - 50.0 * scale)
    ctx.scaleBy(x: scale, y: scale)

    let bodyPath = PebbleSpec.bodyCGPath()

    // Crisp layered shadow separating Pebble foreground from the desktop screen behind it
    if variant != .tinted {
        ctx.saveGState()
        ctx.translateBy(x: 50, y: 52.8)
        ctx.rotate(by: PebbleSpec.bodyRotDeg * .pi / 180.0)
        ctx.translateBy(x: -50, y: -50)
        ctx.setShadow(
            offset: CGSize(width: 2.0 * scale, height: -4.0 * scale),
            blur: 9.0 * scale,
            color: RGB(hex: 0x000000, alpha: variant == .light ? 0.28 : 0.62).cgColor
        )
        ctx.addPath(bodyPath)
        ctx.setFillColor(RGB(hex: 0x7AAA98).cgColor)
        ctx.fillPath()
        ctx.restoreGState()
    } else {
        // Subtle cutout halo in tinted mode so Pebble cleanly separates from the screen
        ctx.saveGState()
        ctx.translateBy(x: 50, y: 50)
        ctx.rotate(by: PebbleSpec.bodyRotDeg * .pi / 180.0)
        ctx.translateBy(x: -50, y: -50)
        ctx.addPath(bodyPath)
        ctx.setStrokeColor(RGB(hex: 0x171717).cgColor)
        ctx.setLineWidth(7.0)
        ctx.strokePath()
        ctx.restoreGState()
    }

    // Body fill
    ctx.saveGState()
    ctx.translateBy(x: 50, y: 50)
    ctx.rotate(by: PebbleSpec.bodyRotDeg * .pi / 180.0)
    ctx.translateBy(x: -50, y: -50)
    ctx.addPath(bodyPath)
    ctx.clip()

    switch variant {
    case .light:
        drawLinearGradient(
            ctx: ctx,
            colors: [RGB(hex: 0x86B9A6).cgColor, RGB(hex: 0x7AAA98).cgColor, RGB(hex: 0x6A9B89).cgColor],
            locations: [0.0, 0.55, 1.0],
            start: CGPoint(x: 15, y: 12),
            end: CGPoint(x: 85, y: 88)
        )
    case .dark:
        drawLinearGradient(
            ctx: ctx,
            colors: [RGB(hex: 0x8BC0AC).cgColor, RGB(hex: 0x7AAA98).cgColor, RGB(hex: 0x679785).cgColor],
            locations: [0.0, 0.55, 1.0],
            start: CGPoint(x: 15, y: 12),
            end: CGPoint(x: 85, y: 88)
        )
    case .tinted:
        drawLinearGradient(
            ctx: ctx,
            colors: [RGB(hex: 0xF0F0F0).cgColor, RGB(hex: 0xD2D2D2).cgColor],
            locations: [0.0, 1.0],
            start: CGPoint(x: 15, y: 12),
            end: CGPoint(x: 85, y: 88)
        )
    }
    ctx.restoreGState()

    // Signature tilted capsule eyes
    let eyeCxs = [
        PebbleSpec.eyeEx - PebbleSpec.eyeGap / 2.0,
        PebbleSpec.eyeEx + PebbleSpec.eyeGap / 2.0,
    ]
    let w = PebbleSpec.eyeW * 2.0
    let h = PebbleSpec.eyeH * 2.0
    let rx = min(PebbleSpec.eyeW, PebbleSpec.eyeH)

    for cx in eyeCxs {
        ctx.saveGState()
        ctx.translateBy(x: cx, y: PebbleSpec.eyeEy)
        ctx.rotate(by: PebbleSpec.eyeLeanDeg * .pi / 180.0)
        ctx.translateBy(x: -cx, y: -PebbleSpec.eyeEy)
        let eyeRect = CGRect(x: cx - PebbleSpec.eyeW, y: PebbleSpec.eyeEy - PebbleSpec.eyeH, width: w, height: h)
        let eyePath = CGPath(roundedRect: eyeRect, cornerWidth: rx, cornerHeight: rx, transform: nil)
        ctx.addPath(eyePath)
        switch variant {
        case .light:
            ctx.setFillColor(RGB(hex: 0x1C140E, alpha: 0.92).cgColor)
        case .dark:
            ctx.setFillColor(RGB(hex: 0x14100D, alpha: 0.94).cgColor)
        case .tinted:
            ctx.setFillColor(RGB(hex: 0x171717).cgColor)
        }
        ctx.fillPath()
        ctx.restoreGState()
    }

    ctx.restoreGState()
}

/// Layered composition:
/// - Back layer (upper-right): sleek desktop screen backing the icon
/// - Front layer (bottom-left): bold canonical Pebble mascot head overlapping the screen
func renderRemoteDesktopIcon(size: Int, variant: Variant) -> NSBitmapImageRep {
    let (rep, ctx) = makeBitmapContext(size: size)
    let s = CGFloat(size)
    let u = s / 1024.0
    let rect = CGRect(x: 0, y: 0, width: s, height: s)

    drawBackground(ctx: ctx, rect: rect, variant: variant)

    // Back layer: Desktop Monitor positioned upper-right
    let frameRect = CGRect(x: 232 * u, y: 152 * u, width: 676 * u, height: 500 * u)
    let framePath = CGPath(roundedRect: frameRect, cornerWidth: 68 * u, cornerHeight: 68 * u, transform: nil)

    let screenRect = CGRect(x: 266 * u, y: 186 * u, width: 608 * u, height: 432 * u)
    let screenPath = CGPath(roundedRect: screenRect, cornerWidth: 40 * u, cornerHeight: 40 * u, transform: nil)

    let standCenterX = frameRect.midX
    let neckRect = CGRect(x: standCenterX - 54 * u, y: 642 * u, width: 108 * u, height: 78 * u)
    let neckPath = CGPath(roundedRect: neckRect, cornerWidth: 16 * u, cornerHeight: 16 * u, transform: nil)

    let baseRect = CGRect(x: standCenterX - 150 * u, y: 706 * u, width: 300 * u, height: 42 * u)
    let basePath = CGPath(roundedRect: baseRect, cornerWidth: 21 * u, cornerHeight: 21 * u, transform: nil)

    // Stand
    ctx.saveGState()
    switch variant {
    case .light:
        ctx.setFillColor(RGB(hex: 0x323433).cgColor)
    case .dark:
        ctx.setFillColor(RGB(hex: 0x303432).cgColor)
    case .tinted:
        ctx.setFillColor(RGB(hex: 0x5E5E5E).cgColor)
    }
    ctx.addPath(neckPath)
    ctx.fillPath()

    switch variant {
    case .light:
        ctx.setFillColor(RGB(hex: 0x202221).cgColor)
    case .dark:
        ctx.setFillColor(RGB(hex: 0x424745).cgColor)
    case .tinted:
        ctx.setFillColor(RGB(hex: 0x7A7A7A).cgColor)
    }
    ctx.addPath(basePath)
    ctx.fillPath()
    ctx.restoreGState()

    // Monitor outer frame
    ctx.saveGState()
    if variant != .tinted {
        ctx.setShadow(
            offset: CGSize(width: 0, height: -16 * u),
            blur: 32 * u,
            color: RGB(hex: 0x000000, alpha: variant == .light ? 0.16 : 0.50).cgColor
        )
    }
    ctx.addPath(framePath)
    switch variant {
    case .light:
        ctx.setFillColor(RGB(hex: 0x1E2120).cgColor)
    case .dark:
        ctx.setFillColor(RGB(hex: 0x383D3B).cgColor)
    case .tinted:
        ctx.setFillColor(RGB(hex: 0x8A8A8A).cgColor)
    }
    ctx.fillPath()
    ctx.restoreGState()

    if variant == .dark {
        ctx.saveGState()
        ctx.addPath(framePath)
        ctx.setStrokeColor(RGB(hex: 0xFFFFFF, alpha: 0.11).cgColor)
        ctx.setLineWidth(3 * u)
        ctx.strokePath()
        ctx.restoreGState()
    }

    // Inner Display Screen with subtle desktop window silhouette
    ctx.saveGState()
    ctx.addPath(screenPath)
    ctx.clip()

    switch variant {
    case .light:
        drawLinearGradient(
            ctx: ctx,
            colors: [RGB(hex: 0x1D2824).cgColor, RGB(hex: 0x101413).cgColor],
            locations: [0.0, 1.0],
            start: CGPoint(x: screenRect.minX, y: screenRect.minY),
            end: CGPoint(x: screenRect.maxX, y: screenRect.maxY)
        )
    case .dark:
        drawLinearGradient(
            ctx: ctx,
            colors: [RGB(hex: 0x1B2622).cgColor, RGB(hex: 0x0C0F0E).cgColor],
            locations: [0.0, 1.0],
            start: CGPoint(x: screenRect.minX, y: screenRect.minY),
            end: CGPoint(x: screenRect.maxX, y: screenRect.maxY)
        )
    case .tinted:
        ctx.setFillColor(RGB(hex: 0x242424).cgColor)
        ctx.fill(screenRect)
    }

    // Minimal macOS menu/window chrome in top-left & right of the display
    let dotY = 232 * u
    let dotR = 11 * u
    let dotSpecs: [(CGFloat, UInt32, CGFloat)] = [
        (314 * u, variant == .tinted ? 0xDCDCDC : 0x7AAA98, 0.90),
        (350 * u, 0xF3F1EE, 0.24),
        (386 * u, 0xF3F1EE, 0.14),
    ]
    for (dx, hex, alpha) in dotSpecs {
        ctx.setFillColor(RGB(hex: hex, alpha: alpha).cgColor)
        ctx.fillEllipse(in: CGRect(x: dx - dotR, y: dotY - dotR, width: dotR * 2, height: dotR * 2))
    }

    // Two subtle abstract desktop window cards on the upper-right of the screen
    let win1 = CGPath(
        roundedRect: CGRect(x: 472 * u, y: 274 * u, width: 344 * u, height: 152 * u),
        cornerWidth: 24 * u,
        cornerHeight: 24 * u,
        transform: nil
    )
    ctx.setFillColor(RGB(hex: variant == .tinted ? 0xFFFFFF : 0x7AAA98, alpha: variant == .tinted ? 0.14 : 0.14).cgColor)
    ctx.addPath(win1)
    ctx.fillPath()

    let win1Line = CGPath(
        roundedRect: CGRect(x: 506 * u, y: 312 * u, width: 170 * u, height: 22 * u),
        cornerWidth: 11 * u,
        cornerHeight: 11 * u,
        transform: nil
    )
    ctx.setFillColor(RGB(hex: variant == .tinted ? 0xFFFFFF : 0x7AAA98, alpha: variant == .tinted ? 0.28 : 0.34).cgColor)
    ctx.addPath(win1Line)
    ctx.fillPath()

    let win1Sub = CGPath(
        roundedRect: CGRect(x: 506 * u, y: 356 * u, width: 256 * u, height: 18 * u),
        cornerWidth: 9 * u,
        cornerHeight: 9 * u,
        transform: nil
    )
    ctx.setFillColor(RGB(hex: 0xF3F1EE, alpha: 0.14).cgColor)
    ctx.addPath(win1Sub)
    ctx.fillPath()

    // Subtle dock pill at bottom-right of screen
    let dock = CGPath(
        roundedRect: CGRect(x: 560 * u, y: 552 * u, width: 220 * u, height: 32 * u),
        cornerWidth: 16 * u,
        cornerHeight: 16 * u,
        transform: nil
    )
    ctx.setFillColor(RGB(hex: 0xF3F1EE, alpha: 0.14).cgColor)
    ctx.addPath(dock)
    ctx.fillPath()

    ctx.restoreGState()

    // Front layer: Bold canonical Pebble mascot head at bottom-left, overlapping the screen
    drawPebbleHead(
        ctx: ctx,
        center: CGPoint(x: 344 * u, y: 658 * u),
        size: 528 * u,
        variant: variant
    )

    return rep
}

func savePNG(_ rep: NSBitmapImageRep, to path: String) throws {
    let url = URL(fileURLWithPath: path)
    try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
    guard let data = rep.representation(using: .png, properties: [:]) else {
        fatalError("Failed to encode PNG: \(path)")
    }
    try data.write(to: url)
}

func writeAndroidVectorForeground(to path: String) throws {
    let bodyD = PebbleSpec.bodySVGPathD()
    let xml = """
    <?xml version="1.0" encoding="utf-8"?>
    <vector xmlns:android="http://schemas.android.com/apk/res/android"
        android:width="108dp"
        android:height="108dp"
        android:viewportWidth="108"
        android:viewportHeight="108">

        <!-- Back layer: Desktop Monitor positioned upper-right -->
        <path
            android:fillColor="#343937"
            android:pathData="M56,64 L64,64 L64,71 L56,71 Z" />
        <path
            android:fillColor="#474D4A"
            android:pathData="M49,70 L71,70 C72.1,70 73,70.9 73,72 C73,73.1 72.1,74 71,74 L49,74 C47.9,74 47,73.1 47,72 C47,70.9 47.9,70 49,70 Z" />

        <path
            android:fillColor="#343937"
            android:pathData="M34,24 L82,24 C85.3,24 88,26.7 88,30 L88,60 C88,63.3 85.3,66 82,66 L34,66 C30.7,66 28,63.3 28,60 L28,30 C28,26.7 30.7,24 34,24 Z" />

        <path
            android:fillColor="#131917"
            android:pathData="M36,27 L80,27 C82.2,27 84,28.8 84,31 L84,59 C84,61.2 82.2,63 80,63 L36,63 C33.8,63 32,61.2 32,59 L32,31 C32,28.8 33.8,27 36,27 Z" />

        <!-- Subtle abstract window card inside display -->
        <path
            android:fillColor="#253630"
            android:pathData="M54,35 L78,35 C79.1,35 80,35.9 80,37 L80,47 C80,48.1 79.1,49 78,49 L54,49 C52.9,49 52,48.1 52,47 L52,37 C52,35.9 52.9,35 54,35 Z" />

        <!-- Front layer: Canonical Pebble mascot head at bottom-left -->
        <group
            android:translateX="18"
            android:translateY="39"
            android:scaleX="0.46"
            android:scaleY="0.46">
            <group
                android:pivotX="50"
                android:pivotY="50"
                android:rotation="-8">
                <path
                    android:fillColor="#7AAA98"
                    android:pathData="\(bodyD)" />
            </group>
            <group
                android:pivotX="45"
                android:pivotY="46"
                android:rotation="-14">
                <path
                    android:fillColor="#1C140E"
                    android:pathData="M45,36.5 C47.76,36.5 50,38.74 50,41.5 L50,50.5 C50,53.26 47.76,55.5 45,55.5 C42.24,55.5 40,53.26 40,50.5 L40,41.5 C40,38.74 42.24,36.5 45,36.5 Z" />
            </group>
            <group
                android:pivotX="64"
                android:pivotY="46"
                android:rotation="-14">
                <path
                    android:fillColor="#1C140E"
                    android:pathData="M64,36.5 C66.76,36.5 69,38.74 69,41.5 L69,50.5 C69,53.26 66.76,55.5 64,55.5 C61.24,55.5 59,53.26 59,50.5 L59,41.5 C59,38.74 61.24,36.5 64,36.5 Z" />
            </group>
        </group>
    </vector>
    """
    try xml.write(toFile: path, atomically: true, encoding: .utf8)
}

let root = FileManager.default.currentDirectoryPath
let appleIconDir = "\(root)/apps/apple/PebbleRemoteDesktop/Assets.xcassets/AppIcon.appiconset"
let androidFgPath = "\(root)/apps/android/app/src/main/res/drawable/ic_launcher_foreground.xml"

try savePNG(renderRemoteDesktopIcon(size: 1024, variant: .light), to: "\(appleIconDir)/icon.png")
try savePNG(renderRemoteDesktopIcon(size: 1024, variant: .dark), to: "\(appleIconDir)/icon-dark.png")
try savePNG(renderRemoteDesktopIcon(size: 1024, variant: .tinted), to: "\(appleIconDir)/icon-tinted.png")
try writeAndroidVectorForeground(to: androidFgPath)

print("Generated layered Pebble + desktop screen icons successfully.")
