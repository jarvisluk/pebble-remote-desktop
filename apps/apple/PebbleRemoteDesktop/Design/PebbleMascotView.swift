import CoreGraphics
import Foundation
import PebbleDesktopKit
import SwiftUI

/// Visual mood states for Pebble's remote desktop mascot.
enum PebbleMascotMood: String, CaseIterable, Sendable {
    case idle
    case connected
    case autofill
    case locked
    case error
}

/// Optional expressive eye state for offline stage playground actors.
enum PebbleStageExpression: String, Equatable, Sendable {
    case awake
    case sleepy
    case happy
    case surprised
}

/// Optional matte minimalist prop for offline stage playground actors.
enum PebbleStageProp: String, Equatable, Sendable {
    case none
    case music
    case write
}

/// Exact canonical App Icon Pebble geometry (`scripts/generate-icons.swift` `PebbleSpec`).
/// Used for the primary brand Pebble across opening/onboarding screens, brand headers, and status states
/// so the main Pebble always matches the App Icon silhouette across launches.
private enum PebbleCanonicalIconSpec {
    static let n = 4
    static let circ = 49.0
    static let rot0 = Double.pi / 4.0
    static let sx = 1.02
    static let corner = 0.40
    static let asym = 0.35
    static let verts: [(s: Double, d: Double)] = [
        (0.97, -0.04),
        (1.06,  0.05),
        (0.94, -0.03),
        (1.03,  0.04),
    ]
    static let bodyRotDeg = -8.0
    static let eyeW = 5.0
    static let eyeH = 9.5
    static let eyeGap = 19.0
    static let eyeEx = 54.5
    static let eyeEy = 46.0
    static let eyeLeanDeg = -14.0

    static let outline: [PebblePoint] = {
        var pts: [PebblePoint] = []
        pts.reserveCapacity(n)
        for i in 0..<n {
            let v = verts[i]
            let a = rot0 + (Double(i) / Double(n)) * .pi * 2.0 + v.d * asym * 0.5
            let rr = circ * (1.0 + (v.s - 1.0) * asym)
            pts.append(PebblePoint(x: cos(a) * rr * sx, y: (sin(a) * rr) / sx))
        }
        let minX = pts.map(\.x).min() ?? 0
        let maxX = pts.map(\.x).max() ?? 0
        let minY = pts.map(\.y).min() ?? 0
        let maxY = pts.map(\.y).max() ?? 0
        let cx = (minX + maxX) / 2.0
        let cy = (minY + maxY) / 2.0
        return pts.map { PebblePoint(x: $0.x - cx, y: $0.y - cy) }
    }()

    static let params = PebbleParams(
        n: n,
        outline: outline,
        corner: corner,
        tilt: bodyRotDeg / 57.3,
        side: 1.0,
        breath: 0.65,
        blinkEvery: 4.2,
        blinkOff: 0.0,
        lookEvery: 3.2,
        lookOff: 0.0,
        lookSeed: pebbleHash("prd:canonical#l"),
        bob: 0.0
    )

    static let idleFrame: PebbleFrame = {
        let shifted = outline.map { PebblePoint(x: 50.0 + $0.x, y: 50.0 + $0.y) }
        let count = shifted.count
        let corners: [PebbleCorner] = (0..<count).map { i in
            let p = shifted[i]
            let prev = shifted[(i - 1 + count) % count]
            let next = shifted[(i + 1) % count]
            return PebbleCorner(
                ax: p.x + (prev.x - p.x) * corner,
                ay: p.y + (prev.y - p.y) * corner,
                vx: p.x,
                vy: p.y,
                bx: p.x + (next.x - p.x) * corner,
                by: p.y + (next.y - p.y) * corner
            )
        }
        let rx = min(eyeW, eyeH)
        let leftCx = eyeEx - eyeGap / 2.0
        let rightCx = eyeEx + eyeGap / 2.0
        let eyes = [
            PebbleEye(x: leftCx - eyeW, y: eyeEy - eyeH, width: eyeW * 2, height: eyeH * 2, rx: rx, cx: leftCx, cy: eyeEy, lean: eyeLeanDeg),
            PebbleEye(x: rightCx - eyeW, y: eyeEy - eyeH, width: eyeW * 2, height: eyeH * 2, rx: rx, cx: rightCx, cy: eyeEy, lean: eyeLeanDeg),
        ]
        return PebbleFrame(corners: corners, bodyRotDeg: bodyRotDeg, eyes: eyes)
    }()
}

/// Native SwiftUI renderer for Pebble's Living Soft-Stone character backed by `PebbleDesktopKit.PebbleCore`.
/// Defaults to the canonical App Icon Pebble (`seed == nil`); pass a non-empty `seed` to render that exact
/// deterministic `PebbleCore` silhouette (e.g., distinct 4/5/6-sided companions from `PebbleStageCast`).
struct PebbleMascotView: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.pebbleAnimationsActive) private var animationsActive

    let size: CGFloat
    let mood: PebbleMascotMood
    private let isCanonical: Bool
    private let cachedParams: PebbleParams
    private let bodyColorOverride: Color?
    private let stageExpression: PebbleStageExpression?
    private let stageProp: PebbleStageProp
    private let facing: Double
    private let gazeX: Double
    private let gazeY: Double
    private let ambientAlive: Bool
    @State private var startTime = Date()

    init(
        size: CGFloat = 44,
        mood: PebbleMascotMood = .idle,
        seed: String? = nil,
        bodyColorOverride: Color? = nil,
        stageExpression: PebbleStageExpression? = nil,
        stageProp: PebbleStageProp = .none,
        facing: Double = 1.0,
        gazeX: Double = 0,
        gazeY: Double = 0,
        ambientAlive: Bool = false
    ) {
        self.size = size
        self.mood = mood
        self.bodyColorOverride = bodyColorOverride
        self.stageExpression = stageExpression
        self.stageProp = stageProp
        self.facing = facing
        self.gazeX = gazeX
        self.gazeY = gazeY
        self.ambientAlive = ambientAlive
        if let seed, !seed.isEmpty {
            self.isCanonical = false
            self.cachedParams = pebbleParams(seed)
        } else {
            self.isCanonical = true
            self.cachedParams = PebbleCanonicalIconSpec.params
        }
    }

    private var coreMood: PebbleMood? {
        switch mood {
        case .idle:
            return nil
        case .connected:
            return .reply
        case .autofill:
            return .run
        case .locked:
            return .wait
        case .error:
            return .wait
        }
    }

    private var bodyColor: Color {
        if let bodyColorOverride {
            return bodyColorOverride
        }
        switch mood {
        case .idle, .connected:
            return PebbleTheme.mascotPrimary
        case .autofill:
            return PebbleTheme.lilacInk
        case .locked:
            return PebbleTheme.mascotLocked
        case .error:
            return PebbleTheme.mascotError
        }
    }

    private var auraColor: Color {
        if let bodyColorOverride {
            let alpha = stageExpression == .sleepy ? 0.14 : 0.26
            return bodyColorOverride.opacity(alpha)
        }
        switch mood {
        case .idle:
            return PebbleTheme.mascotPrimary.opacity(0.18)
        case .connected:
            return PebbleTheme.mascotPrimary.opacity(0.28)
        case .autofill:
            return PebbleTheme.lilacInk.opacity(0.28)
        case .locked:
            return PebbleTheme.warning.opacity(0.24)
        case .error:
            return PebbleTheme.danger.opacity(0.28)
        }
    }

    private var alertDotColor: Color? {
        switch mood {
        case .locked:
            return PebbleTheme.warning
        case .error:
            return PebbleTheme.danger
        default:
            return nil
        }
    }

    private var ambientFrameInterval: TimeInterval? {
        guard mood == .idle && ambientAlive else { return nil }
        if stageProp != .none { return 1.0 / 30.0 }
        return stageExpression == .sleepy ? (1.0 / 20.0) : (1.0 / 30.0)
    }

    var body: some View {
        let shouldAnimate = animationsActive && !reduceMotion && (mood != .idle || ambientAlive)

        ZStack {
            // Stage actors (bodyColorOverride != nil) stay clean matte solid with zero background glow aura
            if bodyColorOverride == nil {
                Circle()
                    .fill(
                        RadialGradient(
                            colors: [auraColor, auraColor.opacity(0.0)],
                            center: .center,
                            startRadius: size * 0.12,
                            endRadius: size * 0.62
                        )
                    )
                    .frame(width: size * 1.24, height: size * 1.24)
            }

            if shouldAnimate {
                TimelineView(.animation(minimumInterval: ambientFrameInterval)) { timeline in
                    let t = max(0.0, timeline.date.timeIntervalSince(startTime))
                    mascotCanvas(params: cachedParams, t: t, reduced: false)
                }
            } else {
                mascotCanvas(params: cachedParams, t: 0.0, reduced: true)
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }

    @ViewBuilder
    private func mascotCanvas(params: PebbleParams, t: Double, reduced: Bool) -> some View {
        Canvas { ctx, sz in
            drawPebbleBody(in: &ctx, size: sz, params: params, t: t)
            if let dotColor = alertDotColor {
                drawAlertDot(in: &ctx, size: sz, color: dotColor, t: t, reduced: reduced)
            }
        }
        .frame(width: size, height: size)
    }

    private func drawPebbleBody(in ctx: inout GraphicsContext, size sz: CGSize, params: PebbleParams, t: Double) {
        let k = min(sz.width, sz.height) / 100.0
        let gazeStrength = (abs(gazeX) > 0.01 || abs(gazeY) > 0.01) ? 0.85 : 0.0
        let gaze = PebbleGaze(k: gazeStrength, gx: gazeX, gy: gazeY, eye: 1.0)
        let frame = (isCanonical && mood == .idle && !ambientAlive && t == 0.0)
            ? PebbleCanonicalIconSpec.idleFrame
            : pebbleFrame(params, t: t, busy: mood != .idle, gaze: gaze, mood: coreMood)
        let scale = CGAffineTransform(scaleX: k, y: k)
        let bodyPath = Path(pebblePath(frame.corners, transform: scale))
        let faceDir = max(-1.0, min(1.0, facing))
        let bodyRotDeg = stageExpression != nil ? (-faceDir * abs(params.tilt) * 57.2957795) : frame.bodyRotDeg

        var bodyCtx = ctx
        bodyCtx.translateBy(x: 50.0 * k, y: 50.0 * k)
        bodyCtx.rotate(by: .degrees(bodyRotDeg))
        bodyCtx.translateBy(x: -50.0 * k, y: -50.0 * k)
        bodyCtx.fill(bodyPath, with: .color(bodyColor))

        if let expr = stageExpression {
            // Canonical PebbleCore capsule eyes with bold semicircular round-capped closed pills (zero cartoon arcs)
            let blinkFactor: Double
            if expr == .awake && t > 0 {
                let bp = (t + params.blinkOff).truncatingRemainder(dividingBy: params.blinkEvery) / params.blinkEvery
                blinkFactor = bp > 0.968 ? max(0.12, abs(cos(((bp - 0.968) / 0.032) * Double.pi))) : 1.0
            } else {
                blinkFactor = 1.0
            }
            let baseOpen: Double
            switch expr {
            case .sleepy: baseOpen = 0.15
            case .happy: baseOpen = 0.36
            case .surprised: baseOpen = 1.14
            case .awake: baseOpen = 1.0
            }
            let open = max(0.15, min(1.25, baseOpen * blinkFactor))
            let squashAmt = 1.0 - min(1.0, open)
            let ew = (10.0 + squashAmt * 6.8) * k
            let eh = max(7.2 * k, 19.0 * k * open)
            let rx = min(ew, eh) * 0.5
            let halfGap = (9.5 + squashAmt * 2.4) * k
            let eyeCenterX = (50.0 + faceDir * 4.5 + gazeX * 5.0) * k
            let eyeCenterY = (47.0 + squashAmt * 1.6 + gazeY * 4.0) * k
            let eyeLeanDeg = -faceDir * 14.0 * max(0.25, open)

            drawStageEye(in: ctx, x: eyeCenterX - halfGap, y: eyeCenterY, ew: ew, eh: eh, rx: rx, leanDeg: eyeLeanDeg)
            drawStageEye(in: ctx, x: eyeCenterX + halfGap, y: eyeCenterY, ew: ew, eh: eh, rx: rx, leanDeg: eyeLeanDeg)
        } else {
            for eye in frame.eyes {
                ctx.fill(Path(pebbleEyePath(eye, transform: scale)), with: .color(PebbleTheme.mascotEye))
            }
        }

        if stageProp == .music {
            drawHeadphonesProp(in: &ctx, k: k, params: params, bodyRotDeg: bodyRotDeg)
        } else if stageProp == .write {
            drawWriteProp(in: &ctx, k: k, t: t, writeDir: faceDir >= 0 ? 1.0 : -1.0)
        }
    }

    private static let headphoneBandColor = Color(hex: "#272A33")
    private static let headphonePadColor = Color(hex: "#3D4252")
    private static let headphoneCupColor = Color(hex: "#1E2129")
    private static let writeShadowColor = Color.black.opacity(0.32)
    private static let writePaperColor = Color(hex: "#E6E4DF")
    private static let writeBorderColor = Color(hex: "#94A3B8")
    private static let writeInkColor = Color(hex: "#475569")
    private static let writeTipColor = Color(hex: "#1E293B")
    private static let writeWoodColor = Color(hex: "#E0A96D")
    private static let writeEraserColor = Color(hex: "#D4746A")

    private func drawStageEye(
        in ctx: GraphicsContext,
        x: CGFloat,
        y: CGFloat,
        ew: CGFloat,
        eh: CGFloat,
        rx: CGFloat,
        leanDeg: Double
    ) {
        var eyeCtx = ctx
        eyeCtx.translateBy(x: x, y: y)
        eyeCtx.rotate(by: .degrees(leanDeg))
        let rect = CGRect(x: -ew / 2.0, y: -eh / 2.0, width: ew, height: eh)
        eyeCtx.fill(Path(roundedRect: rect, cornerRadius: rx), with: .color(PebbleTheme.mascotEye))
    }

    private func drawHeadphonesProp(in ctx: inout GraphicsContext, k: CGFloat, params: PebbleParams, bodyRotDeg: Double) {
        var minX = Double.infinity
        var maxX = -Double.infinity
        var minY = Double.infinity
        for pt in params.outline {
            if pt.x < minX { minX = pt.x }
            if pt.x > maxX { maxX = pt.x }
            if pt.y < minY { minY = pt.y }
        }
        if !minX.isFinite { minX = -36.0 }
        if !maxX.isFinite { maxX = 36.0 }
        if !minY.isFinite { minY = -36.0 }
        let rxSpan = max(abs(minX), abs(maxX)) + 1.5
        let archTopY = minY - 5.5
        let earY = -1.5

        var hpCtx = ctx
        hpCtx.translateBy(x: 50.0 * k, y: 50.0 * k)
        hpCtx.rotate(by: .degrees(bodyRotDeg))

        var band = Path()
        band.move(to: CGPoint(x: -rxSpan * k, y: earY * k))
        band.addCurve(
            to: CGPoint(x: rxSpan * k, y: earY * k),
            control1: CGPoint(x: -rxSpan * k, y: (archTopY - 8.0) * k),
            control2: CGPoint(x: rxSpan * k, y: (archTopY - 8.0) * k)
        )
        hpCtx.stroke(band, with: .color(Self.headphoneBandColor), style: StrokeStyle(lineWidth: 6.5 * k, lineCap: .round))

        var cushion = Path()
        cushion.move(to: CGPoint(x: -rxSpan * 0.45 * k, y: (archTopY - 1.2) * k))
        cushion.addQuadCurve(
            to: CGPoint(x: rxSpan * 0.45 * k, y: (archTopY - 1.2) * k),
            control: CGPoint(x: 0, y: (archTopY - 4.2) * k)
        )
        hpCtx.stroke(cushion, with: .color(Self.headphonePadColor), style: StrokeStyle(lineWidth: 3.0 * k, lineCap: .round))

        let cw = 11.5 * k
        let ch = 23.0 * k
        let earCenterY = earY * k - ch / 2.0
        let leftCX = -(rxSpan + 1.2) * k
        hpCtx.fill(Path(roundedRect: CGRect(x: leftCX - cw * 0.35, y: earCenterY, width: cw * 0.55, height: ch), cornerRadius: 4.5 * k), with: .color(Self.headphonePadColor))
        hpCtx.fill(Path(roundedRect: CGRect(x: leftCX - cw / 2.0, y: earCenterY, width: cw, height: ch), cornerRadius: 5.5 * k), with: .color(Self.headphoneCupColor))
        let rightCX = (rxSpan + 1.2) * k
        hpCtx.fill(Path(roundedRect: CGRect(x: rightCX - cw * 0.65, y: earCenterY, width: cw * 0.55, height: ch), cornerRadius: 4.5 * k), with: .color(Self.headphonePadColor))
        hpCtx.fill(Path(roundedRect: CGRect(x: rightCX - cw / 2.0, y: earCenterY, width: cw, height: ch), cornerRadius: 5.5 * k), with: .color(Self.headphoneCupColor))
    }

    private func drawWriteProp(in ctx: inout GraphicsContext, k: CGFloat, t: Double, writeDir: Double) {
        let cycle = t.truncatingRemainder(dividingBy: 1.4)
        let scribbling = cycle < 1.05
        let lineProgress = min(1.0, max(0.0, cycle / 1.05))
        let lineIdx = Int(floor(t / 1.4)) % 3
        let padW = 30.0 * k
        let padH = 11.0 * k

        var wCtx = ctx
        wCtx.translateBy(x: (50.0 + writeDir * 52.0) * k, y: 86.0 * k)
        wCtx.scaleBy(x: writeDir, y: 1.0)

        // Subtle notebook shadow
        let shadowRect = CGRect(x: -padW * 0.58, y: 1.5 * k, width: padW * 1.16, height: 6.4 * k)
        wCtx.fill(Path(ellipseIn: shadowRect), with: .color(Self.writeShadowColor))

        // Skewed matte paper slip
        var sheet = Path()
        sheet.move(to: CGPoint(x: -padW * 0.55, y: padH * 0.35))
        sheet.addLine(to: CGPoint(x: -padW * 0.35, y: -padH * 0.55))
        sheet.addLine(to: CGPoint(x: padW * 0.55, y: -padH * 0.55))
        sheet.addLine(to: CGPoint(x: padW * 0.35, y: padH * 0.35))
        sheet.closeSubpath()
        wCtx.fill(sheet, with: .color(Self.writePaperColor))
        wCtx.stroke(sheet, with: .color(Self.writeBorderColor), lineWidth: max(0.8, 1.1 * k))

        // Progressive ink lines
        for li in 0...lineIdx {
            let ly = (-padH * 0.32) + CGFloat(li) * (padH * 0.26)
            let lx0 = -padW * 0.28 - CGFloat(li) * 1.4 * k
            let frac = li < lineIdx ? 1.0 : lineProgress
            if frac > 0.04 {
                var line = Path()
                line.move(to: CGPoint(x: lx0, y: ly))
                line.addLine(to: CGPoint(x: lx0 + padW * 0.58 * frac, y: ly))
                wCtx.stroke(line, with: .color(Self.writeInkColor), style: StrokeStyle(lineWidth: max(0.9, 1.2 * k), lineCap: .round))
            }
        }

        // Matte angled pencil leaning back toward the BOT (-pi + 0.62 rad)
        let jx = scribbling ? sin(t * 28.0) * 1.6 * k : 0.0
        let jy = scribbling ? cos(t * 28.0) * 0.8 * k : -2.5 * k
        let tipX = (-padW * 0.28 - CGFloat(lineIdx) * 1.4 * k) + padW * 0.58 * lineProgress + jx
        let tipY = (-padH * 0.32) + CGFloat(lineIdx) * (padH * 0.26) + jy
        wCtx.translateBy(x: tipX, y: tipY)
        wCtx.rotate(by: .radians(-Double.pi + 0.62 + (scribbling ? sin(t * 24.0) * 0.06 : 0.0)))

        let pLen = 26.0 * k
        let pW = 4.6 * k
        var tip = Path()
        tip.move(to: .zero)
        tip.addLine(to: CGPoint(x: 5.5 * k, y: -pW * 0.5))
        tip.addLine(to: CGPoint(x: 5.5 * k, y: pW * 0.5))
        tip.closeSubpath()
        wCtx.fill(tip, with: .color(Self.writeTipColor))
        wCtx.fill(Path(CGRect(x: 5.2 * k, y: -pW * 0.5, width: pLen - 9.5 * k, height: pW)), with: .color(Self.writeWoodColor))
        wCtx.fill(Path(CGRect(x: pLen - 4.5 * k, y: -pW * 0.5, width: 2.4 * k, height: pW)), with: .color(Self.writeBorderColor))
        wCtx.fill(Path(roundedRect: CGRect(x: pLen - 2.3 * k, y: -pW * 0.5, width: 4.2 * k, height: pW), cornerRadius: 2.0 * k), with: .color(Self.writeEraserColor))
    }

    private func drawAlertDot(in ctx: inout GraphicsContext, size sz: CGSize, color: Color, t: Double, reduced: Bool) {
        let k = min(sz.width, sz.height) / 100.0
        let cyc = 2.3
        let u = reduced ? 0.16 : t.truncatingRemainder(dividingBy: cyc) / cyc
        let pulse: Double
        if u >= 0.08 && u < 0.24 {
            pulse = sin(((u - 0.08) / 0.16) * Double.pi)
        } else if u >= 0.24 && u < 0.38 {
            pulse = sin(((u - 0.24) / 0.14) * Double.pi) * 0.72
        } else {
            pulse = 0.0
        }
        let r = (7.0 + pulse * 1.4) * k
        let center = CGPoint(x: 87.0 * k, y: (14.0 - pulse * 1.8) * k)
        let rect = CGRect(x: center.x - r, y: center.y - r, width: r * 2, height: r * 2)
        ctx.fill(Path(ellipseIn: rect), with: .color(color.opacity(0.84 + 0.16 * pulse)))
    }
}
