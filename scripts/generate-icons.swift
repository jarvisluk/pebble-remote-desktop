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

    // Soft grounding shadow inside screen
    if variant != .tinted {
        ctx.saveGState()
        ctx.translateBy(x: 50, y: 52.5)
        ctx.rotate(by: PebbleSpec.bodyRotDeg * .pi / 180.0)
        ctx.translateBy(x: -50, y: -50)
        ctx.setShadow(
            offset: CGSize(width: 0, height: -2.2 * scale),
            blur: 5.5 * scale,
            color: RGB(hex: 0x000000, alpha: 0.42).cgColor
        )
        ctx.addPath(bodyPath)
        ctx.setFillColor(RGB(hex: 0x7AAA98).cgColor)
        ctx.fillPath()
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
            colors: [RGB(hex: 0x86B9A6).cgColor, RGB(hex: 0x7AAA98).cgColor, RGB(hex: 0x6B9B89).cgColor],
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
            colors: [RGB(hex: 0xECECEC).cgColor, RGB(hex: 0xCFCFCF).cgColor],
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

func renderRemoteDesktopIcon(size: Int, variant: Variant) -> NSBitmapImageRep {
    let (rep, ctx) = makeBitmapContext(size: size)
    let s = CGFloat(size)
    let u = s / 1024.0
    let rect = CGRect(x: 0, y: 0, width: s, height: s)

    drawBackground(ctx: ctx, rect: rect, variant: variant)

    // Geometry in 1024x1024 space
    let frameRect = CGRect(x: 124 * u, y: 184 * u, width: 776 * u, height: 552 * u)
    let framePath = CGPath(roundedRect: frameRect, cornerWidth: 74 * u, cornerHeight: 74 * u, transform: nil)

    let screenRect = CGRect(x: 162 * u, y: 222 * u, width: 700 * u, height: 476 * u)
    let screenPath = CGPath(roundedRect: screenRect, cornerWidth: 44 * u, cornerHeight: 44 * u, transform: nil)

    let neckRect = CGRect(x: 452 * u, y: 726 * u, width: 120 * u, height: 82 * u)
    let neckPath = CGPath(roundedRect: neckRect, cornerWidth: 16 * u, cornerHeight: 16 * u, transform: nil)

    let baseRect = CGRect(x: 344 * u, y: 794 * u, width: 336 * u, height: 48 * u)
    let basePath = CGPath(roundedRect: baseRect, cornerWidth: 24 * u, cornerHeight: 24 * u, transform: nil)

    // Stand neck & base
    ctx.saveGState()
    switch variant {
    case .light:
        ctx.setFillColor(RGB(hex: 0x2C2D2C).cgColor)
    case .dark:
        ctx.setFillColor(RGB(hex: 0x2E3230).cgColor)
    case .tinted:
        ctx.setFillColor(RGB(hex: 0x6E6E6E).cgColor)
    }
    ctx.addPath(neckPath)
    ctx.fillPath()

    switch variant {
    case .light:
        ctx.setFillColor(RGB(hex: 0x1D1E1E).cgColor)
    case .dark:
        ctx.setFillColor(RGB(hex: 0x3D4240).cgColor)
    case .tinted:
        ctx.setFillColor(RGB(hex: 0x8E8E8E).cgColor)
    }
    ctx.addPath(basePath)
    ctx.fillPath()
    ctx.restoreGState()

    // Monitor outer frame with crisp shadow
    ctx.saveGState()
    if variant != .tinted {
        ctx.setShadow(
            offset: CGSize(width: 0, height: -18 * u),
            blur: 36 * u,
            color: RGB(hex: 0x000000, alpha: variant == .light ? 0.18 : 0.55).cgColor
        )
    }
    ctx.addPath(framePath)
    switch variant {
    case .light:
        ctx.setFillColor(RGB(hex: 0x1E201F).cgColor)
    case .dark:
        ctx.setFillColor(RGB(hex: 0x343937).cgColor)
    case .tinted:
        ctx.setFillColor(RGB(hex: 0x9A9A9A).cgColor)
    }
    ctx.fillPath()
    ctx.restoreGState()

    // Subtle bezel highlight stroke on dark mode
    if variant == .dark {
        ctx.saveGState()
        ctx.addPath(framePath)
        ctx.setStrokeColor(RGB(hex: 0xFFFFFF, alpha: 0.10).cgColor)
        ctx.setLineWidth(3 * u)
        ctx.strokePath()
        ctx.restoreGState()
    }

    // Inner display screen
    ctx.saveGState()
    ctx.addPath(screenPath)
    ctx.clip()
    switch variant {
    case .light:
        drawLinearGradient(
            ctx: ctx,
            colors: [RGB(hex: 0x171D1B).cgColor, RGB(hex: 0x0E1110).cgColor],
            locations: [0.0, 1.0],
            start: CGPoint(x: screenRect.minX, y: screenRect.minY),
            end: CGPoint(x: screenRect.maxX, y: screenRect.maxY)
        )
    case .dark:
        drawLinearGradient(
            ctx: ctx,
            colors: [RGB(hex: 0x161D1A).cgColor, RGB(hex: 0x0B0E0D).cgColor],
            locations: [0.0, 1.0],
            start: CGPoint(x: screenRect.minX, y: screenRect.minY),
            end: CGPoint(x: screenRect.maxX, y: screenRect.maxY)
        )
    case .tinted:
        ctx.setFillColor(RGB(hex: 0x1E1E1E).cgColor)
        ctx.fill(screenRect)
    }

    // Subtle top-left live desktop indicator dots
    let dotY = 266 * u
    let dotR = 10 * u
    let dotSpecs: [(CGFloat, UInt32, CGFloat)] = [
        (214 * u, variant == .tinted ? 0xDCDCDC : 0x7AAA98, 0.85),
        (246 * u, 0xF3F1EE, 0.22),
        (278 * u, 0xF3F1EE, 0.14),
    ]
    for (dx, hex, alpha) in dotSpecs {
        ctx.setFillColor(RGB(hex: hex, alpha: alpha).cgColor)
        ctx.fillEllipse(in: CGRect(x: dx - dotR, y: dotY - dotR, width: dotR * 2, height: dotR * 2))
    }

    // Canonical Pebble mascot head centered in the desktop screen
    drawPebbleHead(
        ctx: ctx,
        center: CGPoint(x: screenRect.midX, y: screenRect.midY + 10 * u),
        size: 380 * u,
        variant: variant
    )
    ctx.restoreGState()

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

        <!-- Stand neck & base -->
        <path
            android:fillColor="#343937"
            android:pathData="M49,73 L59,73 L59,79 L49,79 Z" />
        <path
            android:fillColor="#474D4A"
            android:pathData="M40,78 L68,78 C69.1,78 70,78.9 70,80 C70,81.1 69.1,82 68,82 L40,82 C38.9,82 38,81.1 38,80 C38,78.9 38.9,78 40,78 Z" />

        <!-- Monitor outer bezel -->
        <path
            android:fillColor="#2E3331"
            android:pathData="M26,26 L82,26 C85.3,26 88,28.7 88,32 L88,68 C88,71.3 85.3,74 82,74 L26,74 C22.7,74 20,71.3 20,68 L20,32 C20,28.7 22.7,26 26,26 Z" />

        <!-- Inner display screen -->
        <path
            android:fillColor="#111514"
            android:pathData="M28,30 L80,30 C82.2,30 84,31.8 84,34 L84,66 C84,68.2 82.2,70 80,70 L28,70 C25.8,70 24,68.2 24,66 L24,34 C24,31.8 25.8,30 28,30 Z" />

        <!-- Canonical Pebble mascot head centered inside screen -->
        <group
            android:translateX="36"
            android:translateY="32.5"
            android:scaleX="0.36"
            android:scaleY="0.36">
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

print("Generated Pebble Remote Desktop icons (Apple Light/Dark/Tinted + Android vector) successfully.")
