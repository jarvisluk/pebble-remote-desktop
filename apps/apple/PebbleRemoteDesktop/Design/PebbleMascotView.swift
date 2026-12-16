import CoreGraphics
import Foundation
import SwiftUI

/// Visual mood states for Pebble's remote desktop mascot.
enum PebbleMascotMood: String, CaseIterable, Sendable {
    case idle
    case connected
    case autofill
    case locked
    case error
}

/// Native SwiftUI port of Pebble's organic rounded-polygon character (`BotAvatar` + `PebbleCore`),
/// with mood-aware aura, work ring, and eye expressions.
struct PebbleMascotView: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    let size: CGFloat
    let mood: PebbleMascotMood
    let seed: String

    @State private var startTime = Date()

    init(size: CGFloat = 44, mood: PebbleMascotMood = .idle) {
        self.size = size
        self.mood = mood
        self.seed = "pebble-remote-desktop"
    }

    private var bodyColor: Color {
        switch mood {
        case .idle:
            return PebbleTheme.accent
        case .connected:
            return PebbleTheme.accent
        case .autofill:
            return PebbleTheme.accent
        case .locked:
            return Color(hex: "#6a887d")
        case .error:
            return Color(hex: "#c4605e")
        }
    }

    private var auraColor: Color {
        switch mood {
        case .idle:
            return PebbleTheme.accent.opacity(0.18)
        case .connected:
            return PebbleTheme.success.opacity(0.28)
        case .autofill:
            return PebbleTheme.lilacInk.opacity(0.32)
        case .locked:
            return PebbleTheme.warning.opacity(0.26)
        case .error:
            return PebbleTheme.danger.opacity(0.32)
        }
    }

    private var ringColor: Color {
        switch mood {
        case .idle:
            return PebbleTheme.accent
        case .connected:
            return PebbleTheme.success
        case .autofill:
            return PebbleTheme.lilacInk
        case .locked:
            return PebbleTheme.warning
        case .error:
            return PebbleTheme.danger
        }
    }

    var body: some View {
        let params = MascotGeometry.params(for: seed)
        let shouldAnimate = !reduceMotion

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
                TimelineView(.animation(minimumInterval: 1.0 / 24.0, paused: false)) { timeline in
                    let t = max(0.0, timeline.date.timeIntervalSince(startTime))
                    mascotCanvas(params: params, t: t, reduced: false)
                }
            } else {
                mascotCanvas(params: params, t: 0.0, reduced: true)
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }

    @ViewBuilder
    private func mascotCanvas(params: MascotGeometry.Params, t: Double, reduced: Bool) -> some View {
        Canvas { ctx, sz in
            drawMoodRing(in: &ctx, size: sz, t: t, reduced: reduced)
            drawPebbleBody(in: &ctx, size: sz, params: params, t: t)
        }
        .frame(width: size, height: size)
    }

    private func drawMoodRing(in ctx: inout GraphicsContext, size sz: CGSize, t: Double, reduced: Bool) {
        let k = min(sz.width, sz.height) / 100.0
        let center = CGPoint(x: 50.0 * k, y: 50.0 * k)
        let baseR = 51.0 * k
        let lw = 4.6 * k
        let strokeStyle = StrokeStyle(lineWidth: lw, lineCap: .round)

        func strokeArc(startDeg: Double, sweepDeg: Double, opacity: Double) {
            var path = Path()
            path.addArc(
                center: center,
                radius: baseR,
                startAngle: .degrees(startDeg - 90.0),
                endAngle: .degrees(startDeg + sweepDeg - 90.0),
                clockwise: false
            )
            ctx.stroke(path, with: .color(ringColor.opacity(opacity)), style: strokeStyle)
        }

        switch mood {
        case .idle:
            return
        case .connected:
            let pulse = reduced ? 0.5 : (0.5 + 0.5 * sin(t * 2.2))
            var circle = Path()
            circle.addEllipse(in: CGRect(x: center.x - baseR, y: center.y - baseR, width: baseR * 2, height: baseR * 2))
            ctx.stroke(circle, with: .color(ringColor.opacity(0.22 + 0.20 * pulse)), style: StrokeStyle(lineWidth: lw * 0.72, lineCap: .round))
        case .autofill:
            let deg = reduced ? 0.0 : (t * (360.0 / 2.0)).truncatingRemainder(dividingBy: 360.0)
            strokeArc(startDeg: deg, sweepDeg: 72.0, opacity: 0.84)
            strokeArc(startDeg: deg + 180.0, sweepDeg: 72.0, opacity: 0.84)
        case .locked:
            let ph = reduced ? 0.15 : (t / 1.9).truncatingRemainder(dividingBy: 1.0)
            let hop: Double = ph < 0.2 ? sin((ph / 0.2) * .pi) : ((ph >= 0.24 && ph < 0.44) ? sin(((ph - 0.24) / 0.2) * .pi) * 0.72 : 0.0)
            let rr = baseR * (1.0 + 0.03 * hop)
            var circle = Path()
            circle.addEllipse(in: CGRect(x: center.x - rr, y: center.y - rr, width: rr * 2, height: rr * 2))
            ctx.stroke(circle, with: .color(ringColor.opacity(0.36 + 0.50 * hop)), style: StrokeStyle(lineWidth: lw * 0.85, lineCap: .round, dash: [12.0 * k, 10.0 * k]))
        case .error:
            let op = reduced ? 0.82 : (0.48 + 0.38 * abs(sin(t * 3.8)))
            strokeArc(startDeg: 20.0, sweepDeg: 65.0, opacity: op)
            strokeArc(startDeg: 140.0, sweepDeg: 65.0, opacity: op)
            strokeArc(startDeg: 260.0, sweepDeg: 65.0, opacity: op)
        }
    }

    private func drawPebbleBody(in ctx: inout GraphicsContext, size sz: CGSize, params: MascotGeometry.Params, t: Double) {
        let k = min(sz.width, sz.height) / 100.0
        let frame = MascotGeometry.frame(params, t: t, mood: mood)
        let scale = CGAffineTransform(scaleX: k, y: k)
        let bodyPath = Path(MascotGeometry.bodyPath(frame.corners, transform: scale))

        var bodyCtx = ctx
        bodyCtx.translateBy(x: 50.0 * k, y: 50.0 * k)
        bodyCtx.rotate(by: .degrees(frame.bodyRotDeg))
        bodyCtx.translateBy(x: -50.0 * k, y: -50.0 * k)
        bodyCtx.fill(bodyPath, with: .color(bodyColor))

        for eye in frame.eyes {
            ctx.fill(Path(MascotGeometry.eyePath(eye, transform: scale)), with: .color(PebbleTheme.mascotEye))
        }
    }
}

// MARK: - Ported PebbleCore Organic Silhouette Geometry

private enum MascotGeometry {
    struct Point: Sendable {
        var x: Double
        var y: Double
    }

    struct Corner: Sendable {
        var ax: Double
        var ay: Double
        var vx: Double
        var vy: Double
        var bx: Double
        var by: Double
    }

    struct Eye: Sendable {
        var x: Double
        var y: Double
        var width: Double
        var height: Double
        var rx: Double
        var cx: Double
        var cy: Double
        var lean: Double
    }

    struct Params: Sendable {
        var n: Int
        var outline: [Point]
        var corner: Double
        var tilt: Double
        var side: Double
        var breath: Double
        var blinkEvery: Double
        var blinkOff: Double
        var lookEvery: Double
        var lookOff: Double
        var lookSeed: UInt32
        var bob: Double
    }

    struct Frame: Sendable {
        var corners: [Corner]
        var bodyRotDeg: Double
        var eyes: [Eye]
    }

    private struct Random {
        private var a: UInt32
        init(seed: UInt32) { a = seed }
        mutating func next() -> Double {
            a = a &+ 0x6d2b79f5
            var t = a
            t = (t ^ (t >> 15)) &* (t | 1)
            t ^= t &+ ((t ^ (t >> 7)) &* (t | 61))
            return Double(t ^ (t >> 14)) / 4294967296.0
        }
    }

    private static let radialJitter = 0.7
    private static let angleJitter = 0.45
    private static let maxAspect = 1.25
    private static let area = 4223.0
    private static let curveSteps = 16

    private static func hash(_ s: String) -> UInt32 {
        var h: UInt32 = 2166136261
        for c in s.unicodeScalars {
            h = (h ^ c.value) &* 16777619
        }
        return h
    }

    private static func lerp(_ a: Double, _ b: Double, _ t: Double) -> Double {
        a + (b - a) * t
    }

    private static func radius(_ n: Int) -> Double {
        switch n {
        case 4: return 49
        case 5: return 46
        default: return 45
        }
    }

    private static func pickSides(_ q: Double) -> Int {
        if q < 0.6 { return 4 }
        if q < 0.85 { return 5 }
        return 6
    }

    private static func smoothCorner(_ n: Int, _ corner: Double) -> Double {
        if n == 5 { return corner + (0.5 - corner) * 0.6 }
        if n == 6 { return 0.5 }
        return corner
    }

    private static func cornersOf(_ v: [Point], _ c: Double) -> [Corner] {
        let n = v.count
        return v.indices.map { i in
            let p = v[i]
            let prev = v[(i - 1 + n) % n]
            let next = v[(i + 1) % n]
            return Corner(
                ax: p.x + (prev.x - p.x) * c,
                ay: p.y + (prev.y - p.y) * c,
                vx: p.x,
                vy: p.y,
                bx: p.x + (next.x - p.x) * c,
                by: p.y + (next.y - p.y) * c
            )
        }
    }

    private static func curvePoints(_ v: [Point], _ c: Double) -> [Point] {
        var pts: [Point] = []
        pts.reserveCapacity(v.count * curveSteps)
        for q in cornersOf(v, c) {
            for k in 0..<curveSteps {
                let t = Double(k) / Double(curveSteps)
                let u = 1.0 - t
                pts.append(
                    Point(
                        x: u * u * q.ax + 2.0 * u * t * q.vx + t * t * q.bx,
                        y: u * u * q.ay + 2.0 * u * t * q.vy + t * t * q.by
                    )
                )
            }
        }
        return pts
    }

    private static func moments(_ pts: [Point]) -> (area: Double, cx: Double, cy: Double) {
        var a = 0.0
        var cx = 0.0
        var cy = 0.0
        for i in pts.indices {
            let p0 = pts[i]
            let p1 = pts[(i + 1) % pts.count]
            let c = p0.x * p1.y - p1.x * p0.y
            a += c
            cx += (p0.x + p1.x) * c
            cy += (p0.y + p1.y) * c
        }
        return (abs(a / 2.0), cx / (3.0 * a), cy / (3.0 * a))
    }

    private static func baseOutline(_ n: Int, _ verts: [(s: Double, d: Double)], _ rot0: Double, _ sx: Double, _ corner: Double) -> [Point] {
        var v = verts.enumerated().map { i, vert -> Point in
            let a = rot0 + (Double(i) / Double(n)) * Double.pi * 2.0 + vert.d * angleJitter
            let r = radius(n) * (1.0 + (vert.s - 1.0) * radialJitter)
            return Point(x: cos(a) * r * sx, y: (sin(a) * r) / sx)
        }
        let pts = curvePoints(v, corner)
        let xs = pts.map(\.x)
        let ys = pts.map(\.y)
        let w = (xs.max() ?? 0) - (xs.min() ?? 0)
        let h = (ys.max() ?? 0) - (ys.min() ?? 0)
        if w > h * maxAspect {
            let k = (h * maxAspect) / w
            v = v.map { Point(x: $0.x * k, y: $0.y) }
        } else if h > w * maxAspect {
            let k = (w * maxAspect) / h
            v = v.map { Point(x: $0.x, y: $0.y * k) }
        }
        let m = moments(curvePoints(v, corner))
        let k = (area / m.area).squareRoot()
        return v.map { Point(x: ($0.x - m.cx) * k, y: ($0.y - m.cy) * k) }
    }

    static func params(for id: String) -> Params {
        let key = id.isEmpty ? "pebble" : id
        var r = Random(seed: hash(key))
        let n = pickSides(r.next())
        var verts: [(s: Double, d: Double)] = []
        verts.reserveCapacity(n)
        for _ in 0..<n {
            let s = 0.86 + r.next() * 0.24
            let d = (r.next() - 0.5) * 0.35
            _ = r.next()
            verts.append((s, d))
        }
        _ = r.next()
        let sign: Double = r.next() < 0.5 ? -1.0 : 1.0
        let tilt = (sign * lerp(6.0, 12.0, r.next())) / 57.3
        _ = r.next()
        let rot0 = Double.pi / 2.0 - Double.pi / Double(n)
        let sx = lerp(0.92, 1.1, r.next())
        let corner = smoothCorner(n, lerp(0.34, 0.45, r.next()))
        let outline = baseOutline(n, verts, rot0, sx, corner)
        let breath = 0.5 + r.next() * 0.4
        let blinkEvery = 2.8 + r.next() * 3.5
        let blinkOff = r.next() * 10.0
        let lookEvery = 2.2 + r.next() * 3.0
        let lookOff = r.next() * 10.0
        let bob = r.next() * 6.28
        return Params(
            n: n,
            outline: outline,
            corner: corner,
            tilt: tilt,
            side: -sign,
            breath: breath,
            blinkEvery: blinkEvery,
            blinkOff: blinkOff,
            lookEvery: lookEvery,
            lookOff: lookOff,
            lookSeed: hash(key + "#l"),
            bob: bob
        )
    }

    private static func lookTarget(_ p: Params, _ i: Int) -> (Double, Double) {
        var q = Random(seed: p.lookSeed ^ (UInt32(truncatingIfNeeded: i &+ 1) &* 2654435761))
        let r1 = q.next()
        let r2 = q.next()
        let r3 = q.next()
        return (p.side * (3.0 + r1 * 6.0) - (r2 < 0.2 ? p.side * 8.0 : 0.0), -2.0 + r3 * 4.0)
    }

    static func frame(_ p: Params, t: Double, mood: PebbleMascotMood) -> Frame {
        let isActive = mood == .autofill || mood == .error
        let breathe = 1.0 + 0.022 * sin(t * p.breath * Double.pi * (isActive ? 2.2 : 1.0))

        var lx: Double = 0.0
        var ly: Double = 0.0
        var bobY: Double = sin(t * 1.2 + p.bob) * 0.7
        var rotExtra: Double = sin(t * 0.6 + p.bob) * 1.5
        var eyeScale: Double = 1.0
        var sx: Double = 1.0
        var sy: Double = 1.0

        switch mood {
        case .idle:
            let seg = (t + p.lookOff) / p.lookEvery
            let k = floor(seg)
            let f = seg - k
            let a = lookTarget(p, Int(k))
            let b = lookTarget(p, Int(k) + 1)
            let e = f < 0.85 ? 0.0 : (1.0 - cos(((f - 0.85) / 0.15) * Double.pi)) / 2.0
            lx = lerp(a.0, b.0, e)
            ly = lerp(a.1, b.1, e)
        case .connected:
            lx = sin(t * 1.2) * 2.4
            ly = -0.8 + sin(t * 1.8) * 0.8
            bobY = sin(t * 1.6 + p.bob) * 1.1
            rotExtra = sin(t * 0.9 + p.bob) * 2.2
            eyeScale = 1.04
        case .autofill:
            let ph = (t / 1.4).truncatingRemainder(dividingBy: 1.0)
            lx = ph < 0.82 ? lerp(-6.5, 6.5, ph / 0.82) : lerp(6.5, -6.5, (ph - 0.82) / 0.18)
            ly = 0.6
            bobY = sin(t * 2.4 + p.bob) * 1.4
            rotExtra = sin(t * 1.4) * 3.8
            eyeScale = 0.92
            sx = 1.02
            sy = 0.98
        case .locked:
            let ph = (t / 1.9).truncatingRemainder(dividingBy: 1.0)
            let hop: Double = ph < 0.2 ? sin((ph / 0.2) * Double.pi) : ((ph >= 0.24 && ph < 0.44) ? sin(((ph - 0.24) / 0.2) * Double.pi) * 0.72 : 0.0)
            lx = 0.0
            ly = -1.2 - hop * 1.8
            bobY = -hop * 2.8
            rotExtra = sin(t * 0.9 + p.bob) * 1.8
            eyeScale = 1.10
            sx = 1.0 - 0.03 * hop
            sy = 1.0 + 0.03 * hop
        case .error:
            let shake = sin(t * 9.0) * 1.6
            lx = shake
            ly = 1.4
            bobY = abs(sin(t * 4.0)) * 1.2
            rotExtra = sin(t * 6.0) * 4.5
            eyeScale = 0.52
            sx = 1.03
            sy = 0.97
        }

        let scaleX = 0.88 * breathe * sx
        let scaleY = 0.88 * breathe * sy
        let v = p.outline.map { Point(x: 50.0 + $0.x * scaleX, y: 50.0 + bobY + $0.y * scaleY) }

        let bp = (t + p.blinkOff).truncatingRemainder(dividingBy: p.blinkEvery) / p.blinkEvery
        let blink = t > 0 && bp > 0.965 ? max(0.12, abs(cos(((bp - 0.965) / 0.035) * Double.pi))) : 1.0

        let w = 4.6
        let h = 8.8 * max(0.14, blink * eyeScale)
        let gap = 17.6
        let lean = -p.side * 12.0
        let ex = 50.0 + lx
        let ey = 47.0 + bobY + ly

        func makeEye(_ cx: Double) -> Eye {
            Eye(x: cx - w, y: ey - h, width: w * 2.0, height: h * 2.0, rx: min(w, h), cx: cx, cy: ey, lean: lean)
        }

        return Frame(
            corners: cornersOf(v, p.corner),
            bodyRotDeg: p.tilt * 57.3 + rotExtra,
            eyes: [makeEye(ex - gap / 2.0), makeEye(ex + gap / 2.0)]
        )
    }

    static func bodyPath(_ corners: [Corner], transform: CGAffineTransform = .identity) -> CGPath {
        let path = CGMutablePath()
        for (i, q) in corners.enumerated() {
            let a = CGPoint(x: q.ax, y: q.ay)
            if i == 0 {
                path.move(to: a, transform: transform)
            } else {
                path.addLine(to: a, transform: transform)
            }
            path.addQuadCurve(
                to: CGPoint(x: q.bx, y: q.by),
                control: CGPoint(x: q.vx, y: q.vy),
                transform: transform
            )
        }
        path.closeSubpath()
        return path
    }

    static func eyePath(_ eye: Eye, transform: CGAffineTransform = .identity) -> CGPath {
        let rad = eye.lean * Double.pi / 180.0
        var t = CGAffineTransform(translationX: eye.cx, y: eye.cy)
            .rotated(by: rad)
            .concatenating(transform)
        let rect = CGRect(x: -eye.width / 2.0, y: -eye.height / 2.0, width: eye.width, height: eye.height)
        let r = min(eye.rx, eye.width / 2.0, eye.height / 2.0)
        return CGPath(roundedRect: rect, cornerWidth: r, cornerHeight: r, transform: &t)
    }
}
