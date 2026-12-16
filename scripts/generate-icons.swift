#!/usr/bin/env swift
import AppKit
import CoreGraphics
import Foundation
import ImageIO
import UniformTypeIdentifiers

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

func drawRadialGradient(
    ctx: CGContext,
    colors: [CGColor],
    locations: [CGFloat],
    center: CGPoint,
    radius: CGFloat
) {
    let space = CGColorSpace(name: CGColorSpace.sRGB)!
    let grad = CGGradient(colorsSpace: space, colors: colors as CFArray, locations: locations)!
    ctx.drawRadialGradient(
        grad,
        startCenter: center,
        startRadius: 0,
        endCenter: center,
        endRadius: radius,
        options: [.drawsBeforeStartLocation, .drawsAfterEndLocation]
    )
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

    // Crisp layered shadow separating Pebble foreground from the screen behind it
    if variant != .tinted {
        ctx.saveGState()
        ctx.translateBy(x: 50, y: 52.8)
        ctx.rotate(by: PebbleSpec.bodyRotDeg * .pi / 180.0)
        ctx.translateBy(x: -50, y: -50)
        ctx.setShadow(
            offset: CGSize(width: 2.0 * scale, height: -4.2 * scale),
            blur: 9.5 * scale,
            color: RGB(hex: 0x000000, alpha: variant == .light ? 0.28 : 0.36).cgColor
        )
        ctx.addPath(bodyPath)
        ctx.setFillColor(RGB(hex: 0x7AAA98).cgColor)
        ctx.fillPath()
        ctx.restoreGState()
    } else {
        ctx.saveGState()
        ctx.translateBy(x: 50, y: 50)
        ctx.rotate(by: PebbleSpec.bodyRotDeg * .pi / 180.0)
        ctx.translateBy(x: -50, y: -50)
        ctx.addPath(bodyPath)
        ctx.setStrokeColor(RGB(hex: 0x171717).cgColor)
        ctx.setLineWidth(7.5)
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
            colors: [RGB(hex: 0x88BBA8).cgColor, RGB(hex: 0x7AAA98).cgColor, RGB(hex: 0x669785).cgColor],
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

/// Variant 3: Pure minimal glass screen backing at upper-right + bold Pebble at bottom-left.
/// - Light mode: crisp white card -> dark obsidian glass screen
/// - Dark mode: deep dark card -> bright white screen
func renderRemoteDesktopIcon(size: Int, variant: Variant) -> NSBitmapImageRep {
    let (rep, ctx) = makeBitmapContext(size: size)
    let s = CGFloat(size)
    let u = s / 1024.0
    let rect = CGRect(x: 0, y: 0, width: s, height: s)

    drawBackground(ctx: ctx, rect: rect, variant: variant)

    // Back layer: Pure minimal rounded desktop screen (upper-right)
    let frameRect = CGRect(x: 200 * u, y: 138 * u, width: 712 * u, height: 538 * u)
    let framePath = CGPath(roundedRect: frameRect, cornerWidth: 88 * u, cornerHeight: 88 * u, transform: nil)

    let screenRect = CGRect(x: 234 * u, y: 172 * u, width: 644 * u, height: 470 * u)
    let screenPath = CGPath(roundedRect: screenRect, cornerWidth: 58 * u, cornerHeight: 58 * u, transform: nil)

    // Outer bezel with soft shadow
    ctx.saveGState()
    if variant != .tinted {
        ctx.setShadow(
            offset: CGSize(width: 0, height: -18 * u),
            blur: 36 * u,
            color: RGB(hex: 0x000000, alpha: variant == .light ? 0.16 : 0.48).cgColor
        )
    }
    ctx.addPath(framePath)
    switch variant {
    case .light:
        ctx.setFillColor(RGB(hex: 0x171A19).cgColor)
    case .dark:
        // Bright white bezel in Dark Mode
        ctx.setFillColor(RGB(hex: 0xE6E5E1).cgColor)
    case .tinted:
        ctx.setFillColor(RGB(hex: 0x9C9C9C).cgColor)
    }
    ctx.fillPath()
    ctx.restoreGState()

    // Inner display surface
    ctx.saveGState()
    ctx.addPath(screenPath)
    ctx.clip()

    switch variant {
    case .light:
        drawRadialGradient(
            ctx: ctx,
            colors: [RGB(hex: 0x24352F).cgColor, RGB(hex: 0x111514).cgColor],
            locations: [0.0, 1.0],
            center: CGPoint(x: screenRect.minX + screenRect.width * 0.70, y: screenRect.minY + screenRect.height * 0.32),
            radius: screenRect.width * 0.78
        )
    case .dark:
        // Crisp bright white screen in Dark Mode
        drawLinearGradient(
            ctx: ctx,
            colors: [RGB(hex: 0xFFFFFF).cgColor, RGB(hex: 0xF3F2EE).cgColor],
            locations: [0.0, 1.0],
            start: CGPoint(x: screenRect.minX, y: screenRect.minY),
            end: CGPoint(x: screenRect.maxX, y: screenRect.maxY)
        )
    case .tinted:
        ctx.setFillColor(RGB(hex: 0x2A2A2A).cgColor)
        ctx.fill(screenRect)
    }

    // Minimal top menu bar pill + right status dot + bottom dock pill
    let barRect = CGRect(x: 282 * u, y: 214 * u, width: 128 * u, height: 22 * u)
    let barPath = CGPath(roundedRect: barRect, cornerWidth: 11 * u, cornerHeight: 11 * u, transform: nil)
    switch variant {
    case .light:
        ctx.setFillColor(RGB(hex: 0x7AAA98, alpha: 0.58).cgColor)
    case .dark:
        ctx.setFillColor(RGB(hex: 0x1C1917, alpha: 0.16).cgColor)
    case .tinted:
        ctx.setFillColor(RGB(hex: 0xE4E4E4, alpha: 0.55).cgColor)
    }
    ctx.addPath(barPath)
    ctx.fillPath()

    let dotCenter = CGPoint(x: 816 * u, y: 225 * u)
    let dotR = 14 * u
    switch variant {
    case .light:
        ctx.setFillColor(RGB(hex: 0x7AAA98, alpha: 0.85).cgColor)
    case .dark:
        ctx.setFillColor(RGB(hex: 0x7AAA98, alpha: 0.92).cgColor)
    case .tinted:
        ctx.setFillColor(RGB(hex: 0xE4E4E4, alpha: 0.80).cgColor)
    }
    ctx.fillEllipse(in: CGRect(x: dotCenter.x - dotR, y: dotCenter.y - dotR, width: dotR * 2, height: dotR * 2))

    let dockRect = CGRect(x: 520 * u, y: 576 * u, width: 286 * u, height: 30 * u)
    let dockPath = CGPath(roundedRect: dockRect, cornerWidth: 15 * u, cornerHeight: 15 * u, transform: nil)
    switch variant {
    case .light:
        ctx.setFillColor(RGB(hex: 0xF3F1EE, alpha: 0.16).cgColor)
    case .dark:
        ctx.setFillColor(RGB(hex: 0x1C1917, alpha: 0.12).cgColor)
    case .tinted:
        ctx.setFillColor(RGB(hex: 0xF3F1EE, alpha: 0.22).cgColor)
    }
    ctx.addPath(dockPath)
    ctx.fillPath()

    ctx.restoreGState()

    // Front layer: Oversized canonical Pebble mascot head at bottom-left
    drawPebbleHead(
        ctx: ctx,
        center: CGPoint(x: 348 * u, y: 646 * u),
        size: 610 * u,
        variant: variant
    )

    return rep
}

func savePNG(_ rep: NSBitmapImageRep, to path: String, stripAlpha: Bool = false) throws {
    let url = URL(fileURLWithPath: path)
    try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)

    if stripAlpha, let srcCG = rep.cgImage {
        let width = srcCG.width
        let height = srcCG.height
        let colorSpace = CGColorSpace(name: CGColorSpace.sRGB)!
        guard let opaqueCtx = CGContext(
            data: nil,
            width: width,
            height: height,
            bitsPerComponent: 8,
            bytesPerRow: width * 4,
            space: colorSpace,
            bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue | CGBitmapInfo.byteOrder32Big.rawValue
        ) else {
            fatalError("Failed to create opaque RGB context for: \(path)")
        }
        opaqueCtx.draw(srcCG, in: CGRect(x: 0, y: 0, width: width, height: height))
        guard let opaqueCG = opaqueCtx.makeImage(),
              let dest = CGImageDestinationCreateWithURL(url as CFURL, UTType.png.identifier as CFString, 1, nil) else {
            fatalError("Failed to create PNG destination: \(path)")
        }
        CGImageDestinationAddImage(dest, opaqueCG, nil)
        guard CGImageDestinationFinalize(dest) else {
            fatalError("Failed to finalize opaque PNG: \(path)")
        }
        return
    }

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

        <!-- Back layer: Crisp white screen on dark adaptive icon background -->
        <path
            android:fillColor="#E6E5E1"
            android:pathData="M34,22 L82,22 C86.4,22 90,25.6 90,30 L90,58 C90,62.4 86.4,66 82,66 L34,66 C29.6,66 26,62.4 26,58 L26,30 C26,25.6 29.6,22 34,22 Z" />

        <path
            android:fillColor="#FFFFFF"
            android:pathData="M35,25 L81,25 C83.8,25 86,27.2 86,30 L86,58 C86,60.8 83.8,63 81,63 L35,63 C32.2,63 30,60.8 30,58 L30,30 C30,27.2 32.2,25 35,25 Z" />

        <!-- Subtle menu pill & dock on white screen -->
        <path
            android:fillColor="#261C1917"
            android:pathData="M35,29 L47,29 C47.6,29 48,29.4 48,30 C48,30.6 47.6,31 47,31 L35,31 C34.4,31 34,30.6 34,30 C34,29.4 34.4,29 35,29 Z" />
        <path
            android:fillColor="#7AAA98"
            android:pathData="M80,29 A1.5,1.5 0 1,0 80,32 A1.5,1.5 0 1,0 80,29 Z" />
        <path
            android:fillColor="#201C1917"
            android:pathData="M56,57 L79,57 C79.8,57 80.5,57.7 80.5,58.5 C80.5,59.3 79.8,60 79,60 L56,60 C55.2,60 54.5,59.3 54.5,58.5 C54.5,57.7 55.2,57 56,57 Z" />

        <!-- Front layer: Oversized canonical Pebble mascot head at bottom-left -->
        <group
            android:translateX="15"
            android:translateY="34"
            android:scaleX="0.52"
            android:scaleY="0.52">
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

try savePNG(renderRemoteDesktopIcon(size: 1024, variant: .light), to: "\(appleIconDir)/icon.png", stripAlpha: true)
try savePNG(renderRemoteDesktopIcon(size: 1024, variant: .dark), to: "\(appleIconDir)/icon-dark.png", stripAlpha: true)
try savePNG(renderRemoteDesktopIcon(size: 1024, variant: .tinted), to: "\(appleIconDir)/icon-tinted.png", stripAlpha: true)
try writeAndroidVectorForeground(to: androidFgPath)

print("Generated Variant 3 icons (Light=dark screen, Dark=white screen, Tinted + Android) successfully.")
