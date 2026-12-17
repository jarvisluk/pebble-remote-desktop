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

/// Generates a fresh per-launch session salt so every Pebble in the UI has its own
/// distinct organic silhouette and refreshes cleanly on each app launch without mid-session flicker.
private enum PebbleLaunchSeeds {
    static let sessionToken: String = String(UUID().uuidString.prefix(8)).lowercased()
    private static let lock = NSLock()
    private static var counter: Int = 0

    static func resolve(slot: String?) -> String {
        if let slot, !slot.isEmpty {
            return "prd:\(sessionToken):\(slot)"
        }
        lock.lock()
        counter += 1
        let next = counter
        lock.unlock()
        return "prd:\(sessionToken):auto-\(next)"
    }
}

/// Native SwiftUI renderer for Pebble's Living Soft-Stone character backed by `PebbleDesktopKit.PebbleCore`.
struct PebbleMascotView: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    let size: CGFloat
    let mood: PebbleMascotMood
    @State private var resolvedSeed: String
    @State private var startTime = Date()

    init(size: CGFloat = 44, mood: PebbleMascotMood = .idle, seed: String? = nil) {
        self.size = size
        self.mood = mood
        _resolvedSeed = State(initialValue: PebbleLaunchSeeds.resolve(slot: seed))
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

    var body: some View {
        let params = pebbleParams(resolvedSeed)
        let shouldAnimate = !reduceMotion && mood != .idle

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
                TimelineView(.animation(minimumInterval: 1.0 / 60.0, paused: false)) { timeline in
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
        let frame = pebbleFrame(params, t: t, busy: mood != .idle, mood: coreMood)
        let scale = CGAffineTransform(scaleX: k, y: k)
        let bodyPath = Path(pebblePath(frame.corners, transform: scale))

        var bodyCtx = ctx
        bodyCtx.translateBy(x: 50.0 * k, y: 50.0 * k)
        bodyCtx.rotate(by: .degrees(frame.bodyRotDeg))
        bodyCtx.translateBy(x: -50.0 * k, y: -50.0 * k)
        bodyCtx.fill(bodyPath, with: .color(bodyColor))

        for eye in frame.eyes {
            ctx.fill(Path(pebbleEyePath(eye, transform: scale)), with: .color(PebbleTheme.mascotEye))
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
