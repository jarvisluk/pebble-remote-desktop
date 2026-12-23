import CoreGraphics
import Foundation

// Pebble Stage Animation Smoothness Micro-Benchmark (Apple)
// Compiled with: swiftc -O /Users/junrong/codespace/pebble-kit/sdk/apple/PebbleDesktopKit/Sources/PebbleDesktopKit/PebbleCore.swift scripts/bench_pebble_stage.swift -o /tmp/bench_pebble_stage && /tmp/bench_pebble_stage

@inline(never)
func blackhole(_ x: Double) -> Double { x }

func nowNs() -> UInt64 {
    DispatchTime.now().uptimeNanoseconds
}

struct BenchActor {
    let id: Int
    let seed: String
    let colorHex: String
    var cardID: String
    var xFraction: CGFloat
    var inFlightToCardID: String?
}

let officialPalette = ["#d9774b", "#e0a23a", "#7fa14a", "#5A8EC8", "#5b8bb5", "#9a7bc0", "#c4605e"]

func reconcileBench(current: [BenchActor], offlineIDs: [String]) -> [BenchActor] {
    if offlineIDs.isEmpty { return [] }
    let validSet = Set(offlineIDs)
    let targetCount = offlineIDs.count == 1 ? 2 : 3
    var next = Array(current.prefix(targetCount))
    var counts: [String: Int] = [:]
    for id in offlineIDs { counts[id] = 0 }
    for i in next.indices {
        if let f = next[i].inFlightToCardID, !validSet.contains(f) {
            next[i].inFlightToCardID = nil
        }
        if !validSet.contains(next[i].cardID) {
            let dest = offlineIDs.min(by: { (counts[$0] ?? 0) < (counts[$1] ?? 0) }) ?? offlineIDs[0]
            next[i].cardID = dest
        }
        counts[next[i].cardID, default: 0] += 1
    }
    var usedColors = Set(next.map(\.colorHex))
    var pool = officialPalette.filter { !usedColors.contains($0) }
    while next.count < targetCount {
        let idx = next.count
        let color = pool.isEmpty ? officialPalette[idx % officialPalette.count] : pool.removeFirst()
        usedColors.insert(color)
        let dest = offlineIDs.min(by: { (counts[$0] ?? 0) < (counts[$1] ?? 0) }) ?? offlineIDs[0]
        counts[dest, default: 0] += 1
        next.append(BenchActor(id: idx, seed: "pebble-stage-bench-\(idx)", colorHex: color, cardID: dest, xFraction: 0.5, inFlightToCardID: nil))
    }
    return next
}

func runAppleBench() {
    let seeds = ["prd:bench:stage-0", "prd:bench:stage-1", "prd:bench:stage-2"]
    let cachedParams = seeds.map { pebbleParams($0) }
    let k: CGFloat = 0.52
    let scale = CGAffineTransform(scaleX: k, y: k)
    let gaze = PebbleGaze(k: 0.85, gx: 0.4, gy: -0.2, eye: 1.0)
    let durationSec = 10.0

    // Warmup
    var sink = 0.0
    for i in 0..<200 {
        let f = pebbleFrame(cachedParams[i % 3], t: Double(i) * 0.016, busy: false, gaze: gaze, mood: nil)
        let p = pebblePath(f.corners, transform: scale)
        sink += Double(p.boundingBox.width)
    }

    // 1. BASELINE: 120Hz ProMotion unthrottled TimelineView + recomputing pebbleParams per body eval
    let baseTicks = Int(durationSec * 120.0) // 1200 ticks * 3 bots = 3600 draws
    let t0 = nowNs()
    for tick in 0..<baseTicks {
        let t = Double(tick) / 120.0
        for b in 0..<3 {
            let params = pebbleParams(seeds[b]) // recomputed in body
            let frame = pebbleFrame(params, t: t, busy: false, gaze: gaze, mood: nil)
            let bodyPath = pebblePath(frame.corners, transform: scale)
            sink += Double(bodyPath.boundingBox.width)
            for eye in frame.eyes {
                let ep = pebbleEyePath(eye, transform: scale)
                sink += Double(ep.boundingBox.height)
            }
        }
    }
    let baseElapsedMs = Double(nowNs() - t0) / 1_000_000.0
    let baseDraws = baseTicks * 3

    // 2. OPTIMIZED (Awake 30Hz): cached PebbleParams + 30Hz ambient TimelineView pacing
    let optAwakeTicks = Int(durationSec * 30.0) // 300 ticks * 3 bots = 900 draws
    let t1 = nowNs()
    for tick in 0..<optAwakeTicks {
        let t = Double(tick) / 30.0
        for b in 0..<3 {
            let frame = pebbleFrame(cachedParams[b], t: t, busy: false, gaze: gaze, mood: nil)
            let bodyPath = pebblePath(frame.corners, transform: scale)
            sink += Double(bodyPath.boundingBox.width)
            for eye in frame.eyes {
                let ep = pebbleEyePath(eye, transform: scale)
                sink += Double(ep.boundingBox.height)
            }
        }
    }
    let optAwakeMs = Double(nowNs() - t1) / 1_000_000.0
    let optAwakeDraws = optAwakeTicks * 3

    // 3. OPTIMIZED (Sleepy 20Hz): cached PebbleParams + 20Hz sleepy TimelineView pacing
    let optSleepTicks = Int(durationSec * 20.0) // 200 ticks * 3 bots = 600 draws
    let t2 = nowNs()
    for tick in 0..<optSleepTicks {
        let t = Double(tick) / 20.0
        for b in 0..<3 {
            let frame = pebbleFrame(cachedParams[b], t: t, busy: false, gaze: gaze, mood: nil)
            let bodyPath = pebblePath(frame.corners, transform: scale)
            sink += Double(bodyPath.boundingBox.width)
        }
    }
    let optSleepMs = Double(nowNs() - t2) / 1_000_000.0
    let optSleepDraws = optSleepTicks * 3

    print(String(format: "APPLE_BENCH_10S_3BOTS_BASELINE: draws=%d total_ms=%.3f us_per_draw=%.2f", baseDraws, baseElapsedMs, (baseElapsedMs * 1000.0) / Double(baseDraws)))
    print(String(format: "APPLE_BENCH_10S_3BOTS_OPT_AWAKE_30HZ: draws=%d total_ms=%.3f us_per_draw=%.2f speedup=%.2fx", optAwakeDraws, optAwakeMs, (optAwakeMs * 1000.0) / Double(optAwakeDraws), baseElapsedMs / max(0.0001, optAwakeMs)))
    print(String(format: "APPLE_BENCH_10S_3BOTS_OPT_SLEEP_20HZ: draws=%d total_ms=%.3f us_per_draw=%.2f speedup=%.2fx", optSleepDraws, optSleepMs, (optSleepMs * 1000.0) / Double(optSleepDraws), baseElapsedMs / max(0.0001, optSleepMs)))

    // 4. Multi-card reconcile() stress (1 / 2 / 4 / 8 cards, 10,000 iterations each)
    for cardCount in [1, 2, 4, 8] {
        let cards = (0..<cardCount).map { "card-\($0)" }
        let shrunk = cardCount > 1 ? Array(cards.dropLast()) : cards
        var state = reconcileBench(current: [], offlineIDs: cards)
        let iters = 10_000
        let rt0 = nowNs()
        for i in 0..<iters {
            state = reconcileBench(current: state, offlineIDs: i % 2 == 0 ? shrunk : cards)
        }
        let rMs = Double(nowNs() - rt0) / 1_000_000.0
        let nsPerOp = Double(nowNs() - rt0) / Double(iters)
        print(String(format: "APPLE_RECONCILE_CARDS_%d: iters=%d total_ms=%.3f ns_per_op=%.1f final_actors=%d", cardCount, iters, rMs, nsPerOp, state.count))
    }
    _ = blackhole(sink)
}

@main
struct PebbleStageBenchMain {
    static func main() {
        runAppleBench()
    }
}
