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

/// Exact canonical Pebble mascot geometry shared with Pebble-Bot & PebbleKit.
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

/// Draws the Cobalt Sky Stone Pebble head (Pebble Remote Desktop palette).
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
            color: RGB(hex: 0x000000, alpha: variant == .light ? 0.26 : 0.36).cgColor
        )
        ctx.addPath(bodyPath)
        ctx.setFillColor(RGB(hex: variant == .light ? 0x5A8EC8 : 0x7CB0E4).cgColor)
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

    // Body fill — Cobalt Sky Stone (#5A8EC8 Light / #7CB0E4 Dark)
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
            colors: [RGB(hex: 0x72A6DF).cgColor, RGB(hex: 0x5A8EC8).cgColor, RGB(hex: 0x487AB5).cgColor],
            locations: [0.0, 0.55, 1.0],
            start: CGPoint(x: 15, y: 12),
            end: CGPoint(x: 85, y: 88)
        )
    case .dark:
        drawLinearGradient(
            ctx: ctx,
            colors: [RGB(hex: 0x92C4F4).cgColor, RGB(hex: 0x7CB0E4).cgColor, RGB(hex: 0x6296CC).cgColor],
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

    // Signature tilted capsule eyes (#1C1917)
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
            ctx.setFillColor(RGB(hex: 0x1C1917, alpha: 0.94).cgColor)
        case .dark:
            ctx.setFillColor(RGB(hex: 0x1C1917, alpha: 0.96).cgColor)
        case .tinted:
            ctx.setFillColor(RGB(hex: 0x171717).cgColor)
        }
        ctx.fillPath()
        ctx.restoreGState()
    }

    ctx.restoreGState()
}

/// Draws the foreground artwork (minimal desktop screen + Cobalt Sky Stone Pebble)
/// inside a 1024x1024 virtual coordinate space.
func drawArtwork(ctx: CGContext, u: CGFloat, variant: Variant) {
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
        ctx.setFillColor(RGB(hex: 0x16191D).cgColor)
    case .dark:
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
            colors: [RGB(hex: 0x203142).cgColor, RGB(hex: 0x101419).cgColor],
            locations: [0.0, 1.0],
            center: CGPoint(x: screenRect.minX + screenRect.width * 0.70, y: screenRect.minY + screenRect.height * 0.32),
            radius: screenRect.width * 0.78
        )
    case .dark:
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
        ctx.setFillColor(RGB(hex: 0x7CB0E4, alpha: 0.62).cgColor)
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
        ctx.setFillColor(RGB(hex: 0x7CB0E4, alpha: 0.90).cgColor)
    case .dark:
        ctx.setFillColor(RGB(hex: 0x5A8EC8, alpha: 0.95).cgColor)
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
}

func renderRemoteDesktopIcon(size: Int, variant: Variant) -> NSBitmapImageRep {
    let (rep, ctx) = makeBitmapContext(size: size)
    let s = CGFloat(size)
    let u = s / 1024.0
    let rect = CGRect(x: 0, y: 0, width: s, height: s)

    drawBackground(ctx: ctx, rect: rect, variant: variant)
    drawArtwork(ctx: ctx, u: u, variant: variant)

    return rep
}

/// Android Adaptive Icon Background (1024x1024 solid crisp white, unified with Pebble-Bot).
func renderAndroidBackground(size: Int) -> NSBitmapImageRep {
    let (rep, ctx) = makeBitmapContext(size: size)
    let s = CGFloat(size)
    ctx.setFillColor(RGB(hex: 0xFFFFFF).cgColor)
    ctx.fill(CGRect(x: 0, y: 0, width: s, height: s))
    return rep
}

/// Android Adaptive Icon Foreground (1024x1024 transparent PNG).
/// Artwork is optically centered and scaled inside Android's 66/108 (~61%) circular safe zone
/// so it never clips on HyperOS, Pixel Circle, Squircle, or Rounded-Square masks.
func renderAndroidForeground(size: Int) -> NSBitmapImageRep {
    let (rep, ctx) = makeBitmapContext(size: size)
    let s = CGFloat(size)

    // In 1024-unit virtual artwork space:
    //   Screen spans x: 200..912, y: 138..676
    //   Pebble (center 348, 646, size 610) spans approx x: 85..611, y: 383..909
    //   Combined bounding box: x: 85..912 (w=827, cx=498.5), y: 138..909 (h=771, cy=523.5)
    // Scale 0.64 places combined bbox into ~529x493px centered at (512, 512),
    // keeping all corners comfortably inside the 66/108 (625px diameter) safe circle.
    let safeScale: CGFloat = 0.62
    let artworkCenter = CGPoint(x: 498.5, y: 523.5)
    let u = s / 1024.0

    ctx.saveGState()
    ctx.translateBy(x: s * 0.5, y: s * 0.5)
    ctx.scaleBy(x: safeScale, y: safeScale)
    ctx.translateBy(x: -artworkCenter.x * u, y: -artworkCenter.y * u)
    drawArtwork(ctx: ctx, u: u, variant: .light)
    ctx.restoreGState()

    return rep
}

/// Android 13+ Monochrome Themed Icon (1024x1024 transparent PNG, pure white silhouette)
/// centered inside the same 66/108 adaptive safe zone.
func renderAndroidMonochrome(size: Int) -> NSBitmapImageRep {
    let (rep, ctx) = makeBitmapContext(size: size)
    let s = CGFloat(size)
    let u = s / 1024.0
    let safeScale: CGFloat = 0.62
    let artworkCenter = CGPoint(x: 498.5, y: 523.5)

    ctx.saveGState()
    ctx.translateBy(x: s * 0.5, y: s * 0.5)
    ctx.scaleBy(x: safeScale, y: safeScale)
    ctx.translateBy(x: -artworkCenter.x * u, y: -artworkCenter.y * u)

    // Screen outline frame (white stroke)
    let frameRect = CGRect(x: 218 * u, y: 156 * u, width: 676 * u, height: 502 * u)
    let framePath = CGPath(roundedRect: frameRect, cornerWidth: 74 * u, cornerHeight: 74 * u, transform: nil)
    ctx.addPath(framePath)
    ctx.setStrokeColor(RGB(hex: 0xFFFFFF).cgColor)
    ctx.setLineWidth(44 * u)
    ctx.strokePath()

    // Subtle status dot inside screen
    let dotCenter = CGPoint(x: 806 * u, y: 235 * u)
    let dotR = 20 * u
    ctx.setFillColor(RGB(hex: 0xFFFFFF).cgColor)
    ctx.fillEllipse(in: CGRect(x: dotCenter.x - dotR, y: dotCenter.y - dotR, width: dotR * 2, height: dotR * 2))

    // Cut out halo around Pebble so it cleanly separates from the screen outline
    let pebbleCenter = CGPoint(x: 348 * u, y: 646 * u)
    let pebbleSize = 610 * u
    let scale = pebbleSize / 100.0
    let bodyPath = PebbleSpec.bodyCGPath()

    ctx.saveGState()
    ctx.translateBy(x: pebbleCenter.x - 50.0 * scale, y: pebbleCenter.y - 50.0 * scale)
    ctx.scaleBy(x: scale, y: scale)

    // Clear stroke halo
    ctx.saveGState()
    ctx.setBlendMode(.clear)
    ctx.translateBy(x: 50, y: 50)
    ctx.rotate(by: PebbleSpec.bodyRotDeg * .pi / 180.0)
    ctx.translateBy(x: -50, y: -50)
    ctx.addPath(bodyPath)
    ctx.setLineWidth(12.0)
    ctx.strokePath()
    ctx.addPath(bodyPath)
    ctx.fillPath()
    ctx.restoreGState()

    // Solid white Pebble body
    ctx.saveGState()
    ctx.translateBy(x: 50, y: 50)
    ctx.rotate(by: PebbleSpec.bodyRotDeg * .pi / 180.0)
    ctx.translateBy(x: -50, y: -50)
    ctx.addPath(bodyPath)
    ctx.setFillColor(RGB(hex: 0xFFFFFF).cgColor)
    ctx.fillPath()
    ctx.restoreGState()

    // Cut out signature tilted capsule eyes
    ctx.setBlendMode(.clear)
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
        ctx.fillPath()
        ctx.restoreGState()
    }

    ctx.restoreGState()
    ctx.restoreGState()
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

func renderRoundedTileIcon(size: Int, variant: Variant = .light) -> NSBitmapImageRep {
    let (rep, ctx) = makeBitmapContext(size: size)
    let s = CGFloat(size)
    let u = s / 1024.0
    let inset = max(1.0, 12.0 * u)
    let tileRect = CGRect(x: inset, y: inset, width: s - inset * 2.0, height: s - inset * 2.0)
    let radius = tileRect.width * 0.225
    let tilePath = CGPath(roundedRect: tileRect, cornerWidth: radius, cornerHeight: radius, transform: nil)

    ctx.saveGState()
    ctx.addPath(tilePath)
    ctx.clip()
    drawBackground(ctx: ctx, rect: tileRect, variant: variant)
    let innerScale = tileRect.width / s
    ctx.translateBy(x: tileRect.minX, y: tileRect.minY)
    ctx.scaleBy(x: innerScale, y: innerScale)
    drawArtwork(ctx: ctx, u: u, variant: variant)
    ctx.restoreGState()

    // Crisp subtle hairline so the white tile stays defined on light taskbars/tabs
    ctx.saveGState()
    ctx.addPath(tilePath)
    ctx.setStrokeColor(RGB(hex: 0x000000, alpha: variant == .light ? 0.10 : 0.24).cgColor)
    ctx.setLineWidth(max(1.0, 14.0 * u))
    ctx.strokePath()
    ctx.restoreGState()

    return rep
}

/// macOS menu bar template icon (44x44 monochrome black silhouette on transparent background).
func renderMacTrayTemplate(size: Int) -> NSBitmapImageRep {
    let (rep, ctx) = makeBitmapContext(size: size)
    let s = CGFloat(size)
    let u = s / 1024.0
    let fitScale: CGFloat = 0.88
    let artworkCenter = CGPoint(x: 498.5, y: 523.5)

    ctx.saveGState()
    ctx.translateBy(x: s * 0.5, y: s * 0.5)
    ctx.scaleBy(x: fitScale, y: fitScale)
    ctx.translateBy(x: -artworkCenter.x * u, y: -artworkCenter.y * u)

    // Screen outline frame (solid black stroke for macOS template rendering)
    let frameRect = CGRect(x: 218 * u, y: 156 * u, width: 676 * u, height: 502 * u)
    let framePath = CGPath(roundedRect: frameRect, cornerWidth: 74 * u, cornerHeight: 74 * u, transform: nil)
    ctx.addPath(framePath)
    ctx.setStrokeColor(RGB(hex: 0x000000).cgColor)
    ctx.setLineWidth(54 * u)
    ctx.strokePath()

    // Status dot inside screen
    let dotCenter = CGPoint(x: 806 * u, y: 235 * u)
    let dotR = 24 * u
    ctx.setFillColor(RGB(hex: 0x000000).cgColor)
    ctx.fillEllipse(in: CGRect(x: dotCenter.x - dotR, y: dotCenter.y - dotR, width: dotR * 2, height: dotR * 2))

    // Cut out halo around Pebble so it cleanly separates from the screen outline
    let pebbleCenter = CGPoint(x: 348 * u, y: 646 * u)
    let pebbleSize = 610 * u
    let scale = pebbleSize / 100.0
    let bodyPath = PebbleSpec.bodyCGPath()

    ctx.saveGState()
    ctx.translateBy(x: pebbleCenter.x - 50.0 * scale, y: pebbleCenter.y - 50.0 * scale)
    ctx.scaleBy(x: scale, y: scale)

    ctx.saveGState()
    ctx.setBlendMode(.clear)
    ctx.translateBy(x: 50, y: 50)
    ctx.rotate(by: PebbleSpec.bodyRotDeg * .pi / 180.0)
    ctx.translateBy(x: -50, y: -50)
    ctx.addPath(bodyPath)
    ctx.setLineWidth(14.0)
    ctx.strokePath()
    ctx.addPath(bodyPath)
    ctx.fillPath()
    ctx.restoreGState()

    // Solid black Pebble body
    ctx.saveGState()
    ctx.translateBy(x: 50, y: 50)
    ctx.rotate(by: PebbleSpec.bodyRotDeg * .pi / 180.0)
    ctx.translateBy(x: -50, y: -50)
    ctx.addPath(bodyPath)
    ctx.setFillColor(RGB(hex: 0x000000).cgColor)
    ctx.fillPath()
    ctx.restoreGState()

    // Cut out signature tilted capsule eyes
    ctx.setBlendMode(.clear)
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
        ctx.fillPath()
        ctx.restoreGState()
    }

    ctx.restoreGState()
    ctx.restoreGState()
    return rep
}

func pebbleSVGPathData() -> String {
    let V = PebbleSpec.polygonVertices()
    var cmds: [String] = []
    for i in 0..<V.count {
        let P = V[(i - 1 + V.count) % V.count]
        let v = V[i]
        let N = V[(i + 1) % V.count]
        let start = PebbleSpec.cut(v, P, PebbleSpec.corner)
        let end = PebbleSpec.cut(v, N, PebbleSpec.corner)
        if i == 0 {
            cmds.append(String(format: "M %.2f %.2f", start.x, start.y))
        } else {
            cmds.append(String(format: "L %.2f %.2f", start.x, start.y))
        }
        cmds.append(String(format: "Q %.2f %.2f %.2f %.2f", v.x, v.y, end.x, end.y))
    }
    cmds.append("Z")
    return cmds.joined(separator: " ")
}

func generateFaviconSVG() -> String {
    let bodyD = pebbleSVGPathData()
    let leftEyeCx = PebbleSpec.eyeEx - PebbleSpec.eyeGap / 2.0
    let rightEyeCx = PebbleSpec.eyeEx + PebbleSpec.eyeGap / 2.0
    let eyeW = PebbleSpec.eyeW * 2.0
    let eyeH = PebbleSpec.eyeH * 2.0
    let eyeRx = min(PebbleSpec.eyeW, PebbleSpec.eyeH)
    let leftEyeX = leftEyeCx - PebbleSpec.eyeW
    let rightEyeX = rightEyeCx - PebbleSpec.eyeW
    let eyeY = PebbleSpec.eyeEy - PebbleSpec.eyeH

    return """
    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024" fill="none">
      <defs>
        <radialGradient id="prd-screen" cx="70%" cy="32%" r="78%">
          <stop offset="0%" stop-color="#203142" />
          <stop offset="100%" stop-color="#101419" />
        </radialGradient>
        <linearGradient id="prd-cobalt" x1="15%" y1="12%" x2="85%" y2="88%">
          <stop offset="0%" stop-color="#72A6DF" />
          <stop offset="55%" stop-color="#5A8EC8" />
          <stop offset="100%" stop-color="#487AB5" />
        </linearGradient>
        <filter id="prd-pebble-shadow" x="-20%" y="-20%" width="140%" height="140%">
          <feDropShadow dx="2" dy="4" stdDeviation="6" flood-color="#000000" flood-opacity="0.28" />
        </filter>
      </defs>
      <rect x="12" y="12" width="1000" height="1000" rx="224" fill="#FFFFFF" stroke="#000000" stroke-opacity="0.08" stroke-width="14" />
      <rect x="200" y="138" width="712" height="538" rx="88" fill="#16191D" />
      <rect x="234" y="172" width="644" height="470" rx="58" fill="url(#prd-screen)" />
      <rect x="282" y="214" width="128" height="22" rx="11" fill="#7CB0E4" fill-opacity="0.62" />
      <circle cx="816" cy="225" r="14" fill="#7CB0E4" fill-opacity="0.90" />
      <rect x="520" y="576" width="286" height="30" rx="15" fill="#F3F1EE" fill-opacity="0.16" />
      <g transform="translate(43 341) scale(6.1)" filter="url(#prd-pebble-shadow)">
        <g transform="rotate(-8 50 50)">
          <path d="\(bodyD)" fill="url(#prd-cobalt)" />
        </g>
        <rect x="\(String(format: "%.2f", leftEyeX))" y="\(String(format: "%.2f", eyeY))" width="\(String(format: "%.2f", eyeW))" height="\(String(format: "%.2f", eyeH))" rx="\(String(format: "%.2f", eyeRx))" fill="#1C1917" fill-opacity="0.94" transform="rotate(\(Int(PebbleSpec.eyeLeanDeg)) \(String(format: "%.2f", leftEyeCx)) \(String(format: "%.2f", PebbleSpec.eyeEy)))" />
        <rect x="\(String(format: "%.2f", rightEyeX))" y="\(String(format: "%.2f", eyeY))" width="\(String(format: "%.2f", eyeW))" height="\(String(format: "%.2f", eyeH))" rx="\(String(format: "%.2f", eyeRx))" fill="#1C1917" fill-opacity="0.94" transform="rotate(\(Int(PebbleSpec.eyeLeanDeg)) \(String(format: "%.2f", rightEyeCx)) \(String(format: "%.2f", PebbleSpec.eyeEy)))" />
      </g>
    </svg>
    """
}

/// Generates an Android 24dp monochrome status bar VectorDrawable (desktop screen + Pebble silhouette)
/// aligned with `renderMacTrayTemplate` so Pebble Remote Desktop is distinct from Pebble-Bot.
func generateAndroidStatusBarXML() -> String {
    let bodyD = pebbleSVGPathData()
    // Build capsule eye paths in 0..100 Pebble coordinate space (rotated by eyeLeanDeg around eye center).
    func rotatedCapsulePath(cx: CGFloat, cy: CGFloat, rx: CGFloat, ry: CGFloat, deg: CGFloat) -> String {
        let rad = deg * .pi / 180.0
        let ca = cos(rad)
        let sa = sin(rad)
        func rot(_ x: CGFloat, _ y: CGFloat) -> CGPoint {
            CGPoint(x: cx + x * ca - y * sa, y: cy + x * sa + y * ca)
        }
        // Straight segment half-height between semicircle centers
        let sh = max(0.0, ry - rx)
        let p1 = rot(rx, -sh)
        let p2 = rot(rx, sh)
        let p3 = rot(-rx, sh)
        let p4 = rot(-rx, -sh)
        return String(
            format: "M%.2f,%.2f L%.2f,%.2f A%.2f,%.2f 0 0,1 %.2f,%.2f L%.2f,%.2f A%.2f,%.2f 0 0,1 %.2f,%.2f Z",
            p1.x, p1.y, p2.x, p2.y, rx, rx, p3.x, p3.y, p4.x, p4.y, rx, rx, p1.x, p1.y
        )
    }

    // Rotate bodyD points by bodyRotDeg around (50, 50) so body + eyes share one evenOdd path cleanly.
    func rotatedBodyPath() -> String {
        let V = PebbleSpec.polygonVertices()
        let rad = PebbleSpec.bodyRotDeg * .pi / 180.0
        let ca = cos(rad)
        let sa = sin(rad)
        func rot(_ p: CGPoint) -> CGPoint {
            let dx = p.x - 50.0
            let dy = p.y - 50.0
            return CGPoint(x: 50.0 + dx * ca - dy * sa, y: 50.0 + dx * sa + dy * ca)
        }
        var cmds: [String] = []
        for i in 0..<V.count {
            let P = V[(i - 1 + V.count) % V.count]
            let v = V[i]
            let N = V[(i + 1) % V.count]
            let start = rot(PebbleSpec.cut(v, P, PebbleSpec.corner))
            let ctrl = rot(v)
            let end = rot(PebbleSpec.cut(v, N, PebbleSpec.corner))
            if i == 0 {
                cmds.append(String(format: "M%.2f,%.2f", start.x, start.y))
            } else {
                cmds.append(String(format: "L%.2f,%.2f", start.x, start.y))
            }
            cmds.append(String(format: "Q%.2f,%.2f %.2f,%.2f", ctrl.x, ctrl.y, end.x, end.y))
        }
        cmds.append("Z")
        return cmds.joined(separator: " ")
    }

    let leftEyeCx = PebbleSpec.eyeEx - PebbleSpec.eyeGap / 2.0
    let rightEyeCx = PebbleSpec.eyeEx + PebbleSpec.eyeGap / 2.0
    let leftEyeD = rotatedCapsulePath(cx: leftEyeCx, cy: PebbleSpec.eyeEy, rx: PebbleSpec.eyeW, ry: PebbleSpec.eyeH, deg: PebbleSpec.eyeLeanDeg)
    let rightEyeD = rotatedCapsulePath(cx: rightEyeCx, cy: PebbleSpec.eyeEy, rx: PebbleSpec.eyeW, ry: PebbleSpec.eyeH, deg: PebbleSpec.eyeLeanDeg)
    let rotBodyD = rotatedBodyPath()
    _ = bodyD

    // Desktop screen rounded-rect outline (open at bottom-left where Pebble overlaps) in 1024x1024 space,
    // fitted with the same 0.88 scale centered on (498.5, 523.5) as renderMacTrayTemplate.
    return """
    <vector xmlns:android="http://schemas.android.com/apk/res/android"
        android:width="24dp"
        android:height="24dp"
        android:viewportWidth="1024"
        android:viewportHeight="1024">
        <group
            android:translateX="73.32"
            android:translateY="51.32"
            android:scaleX="0.88"
            android:scaleY="0.88">
            <!-- Minimal desktop screen frame (upper-right) -->
            <path
                android:strokeColor="#FFFFFF"
                android:strokeWidth="62"
                android:strokeLineCap="round"
                android:strokeLineJoin="round"
                android:pathData="M218,350 L218,230 Q218,156 292,156 L820,156 Q894,156 894,230 L894,584 Q894,658 820,658 L658,658" />
            <!-- Status dot inside screen -->
            <path
                android:fillColor="#FFFFFF"
                android:pathData="M806,207 A28,28 0 1,0 806,263 A28,28 0 1,0 806,207 Z" />
            <!-- Cobalt Sky Stone Pebble silhouette with cutout capsule eyes (bottom-left) -->
            <group
                android:translateX="43"
                android:translateY="341"
                android:scaleX="6.1"
                android:scaleY="6.1">
                <path
                    android:fillColor="#FFFFFF"
                    android:fillType="evenOdd"
                    android:pathData="\(rotBodyD) \(leftEyeD) \(rightEyeD)" />
            </group>
        </group>
    </vector>
    """
}

let root = FileManager.default.currentDirectoryPath
let appleIconDir = "\(root)/apps/apple/PebbleRemoteDesktop/Assets.xcassets/AppIcon.appiconset"
let appleMenuBarDir = "\(root)/apps/apple/PebbleRemoteDesktop/Assets.xcassets/MenuBarIcon.imageset"
let androidNodpiDir = "\(root)/apps/android/app/src/main/res/drawable-nodpi"
let androidDrawableDir = "\(root)/apps/android/app/src/main/res/drawable"
let webPublicDir = "\(root)/web/public"
let wailsAssetsDir = "\(root)/cmd/pebble-remote-desktop-wails/assets"

try savePNG(renderRemoteDesktopIcon(size: 1024, variant: .light), to: "\(appleIconDir)/icon.png", stripAlpha: true)
try savePNG(renderRemoteDesktopIcon(size: 1024, variant: .dark), to: "\(appleIconDir)/icon-dark.png", stripAlpha: true)
try savePNG(renderRemoteDesktopIcon(size: 1024, variant: .tinted), to: "\(appleIconDir)/icon-tinted.png", stripAlpha: true)

// macOS native menu bar template icons (desktop screen + Pebble silhouette, 18/36/54 px)
try savePNG(renderMacTrayTemplate(size: 18), to: "\(appleMenuBarDir)/menubar@1x.png")
try savePNG(renderMacTrayTemplate(size: 36), to: "\(appleMenuBarDir)/menubar@2x.png")
try savePNG(renderMacTrayTemplate(size: 54), to: "\(appleMenuBarDir)/menubar@3x.png")

try savePNG(renderAndroidBackground(size: 1024), to: "\(androidNodpiDir)/ic_launcher_background_img.png")
try savePNG(renderAndroidForeground(size: 1024), to: "\(androidNodpiDir)/ic_launcher_foreground_img.png")
try savePNG(renderAndroidMonochrome(size: 1024), to: "\(androidNodpiDir)/ic_launcher_monochrome_img.png")
try FileManager.default.createDirectory(atPath: androidDrawableDir, withIntermediateDirectories: true)
try generateAndroidStatusBarXML().write(toFile: "\(androidDrawableDir)/ic_stat_pebble.xml", atomically: true, encoding: .utf8)

// Web favicons & touch icon
try FileManager.default.createDirectory(atPath: webPublicDir, withIntermediateDirectories: true)
try savePNG(renderRoundedTileIcon(size: 64, variant: .light), to: "\(webPublicDir)/favicon.png")
try savePNG(renderRemoteDesktopIcon(size: 180, variant: .light), to: "\(webPublicDir)/apple-touch-icon.png", stripAlpha: true)
try generateFaviconSVG().write(toFile: "\(webPublicDir)/favicon.svg", atomically: true, encoding: .utf8)

// Wails desktop & tray assets
try FileManager.default.createDirectory(atPath: wailsAssetsDir, withIntermediateDirectories: true)
try savePNG(renderRoundedTileIcon(size: 256, variant: .light), to: "\(wailsAssetsDir)/app_icon.png")
try savePNG(renderRoundedTileIcon(size: 64, variant: .light), to: "\(wailsAssetsDir)/tray_color.png")
try savePNG(renderMacTrayTemplate(size: 44), to: "\(wailsAssetsDir)/tray_mac_template.png")

print("Generated Cobalt Sky Stone icons (Apple + MenuBar + Android + StatusBar + Web + Wails assets) successfully.")
