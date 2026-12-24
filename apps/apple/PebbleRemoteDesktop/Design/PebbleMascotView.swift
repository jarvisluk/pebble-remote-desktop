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

/// Generates a fresh per-launch session salt for secondary/playful Pebble companions (when an explicit `seed` slot is provided).
private enum PebbleLaunchSeeds {
    static let sessionToken: String = String(UUID().uuidString.prefix(8)).lowercased()

    static func resolve(slot: String) -> String {
        "prd:\(sessionToken):\(slot)"
    }
}

/// Native SwiftUI renderer for Pebble's Living Soft-Stone character backed by `PebbleDesktopKit.PebbleCore`.
/// Defaults to the canonical App Icon Pebble (`seed == nil`); pass a non-empty `seed` for playful secondary Pebbles.
struct PebbleMascotView: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.pebbleAnimationsActive) private var animationsActive

    let size: CGFloat
    let mood: PebbleMascotMood
    private let isCanonical: Bool
    private let cachedParams: PebbleParams
    private let bodyColorOverride: Color?
    private let stageExpression: PebbleStageExpression?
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
        gazeX: Double = 0,
        gazeY: Double = 0,
        ambientAlive: Bool = false
    ) {
        self.size = size
        self.mood = mood
        self.bodyColorOverride = bodyColorOverride
        self.stageExpression = stageExpression
        self.gazeX = gazeX
        self.gazeY = gazeY
        self.ambientAlive = ambientAlive
        if let seed, !seed.isEmpty {
            self.isCanonical = false
            self.cachedParams = pebbleParams(PebbleLaunchSeeds.resolve(slot: seed))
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
        return stageExpression == .sleepy ? (1.0 / 20.0) : (1.0 / 30.0)
    }

    var body: some View {
        let shouldAnimate = animationsActive && !reduceMotion && (mood != .idle || ambientAlive)

        ZStack {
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

        var bodyCtx = ctx
        bodyCtx.translateBy(x: 50.0 * k, y: 50.0 * k)
        bodyCtx.rotate(by: .degrees(frame.bodyRotDeg))
        bodyCtx.translateBy(x: -50.0 * k, y: -50.0 * k)
        bodyCtx.fill(bodyPath, with: .color(bodyColor))

        switch stageExpression {
        case .sleepy:
            for eye in frame.eyes {
                let cx = eye.cx * k
                let cy = (eye.cy + 1.5) * k
                let r = max(4.2, eye.width * 0.52) * k
                var arc = Path()
                arc.addArc(center: CGPoint(x: cx, y: cy), radius: r, startAngle: .degrees(20), endAngle: .degrees(160), clockwise: false)
                ctx.stroke(arc, with: .color(PebbleTheme.mascotEye), style: StrokeStyle(lineWidth: max(2.0, 5.2 * k), lineCap: .round))
            }
        case .happy:
            for eye in frame.eyes {
                let cx = eye.cx * k
                let cy = (eye.cy + 2.5) * k
                let r = max(4.2, eye.width * 0.52) * k
                var arc = Path()
                arc.addArc(center: CGPoint(x: cx, y: cy), radius: r, startAngle: .degrees(200), endAngle: .degrees(340), clockwise: false)
                ctx.stroke(arc, with: .color(PebbleTheme.mascotEye), style: StrokeStyle(lineWidth: max(2.0, 5.4 * k), lineCap: .round))
            }
        case .surprised:
            for eye in frame.eyes {
                ctx.fill(Path(pebbleEyePath(eye, transform: scale)), with: .color(PebbleTheme.mascotEye))
                let dotR = max(1.4, eye.width * 0.22) * k
                let dotRect = CGRect(
                    x: (eye.cx + eye.width * 0.12) * k - dotR,
                    y: (eye.cy - eye.height * 0.22) * k - dotR,
                    width: dotR * 2,
                    height: dotR * 2
                )
                ctx.fill(Path(ellipseIn: dotRect), with: .color(Color.white.opacity(0.85)))
            }
        case .awake, .none:
            for eye in frame.eyes {
                ctx.fill(Path(pebbleEyePath(eye, transform: scale)), with: .color(PebbleTheme.mascotEye))
            }
        }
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
