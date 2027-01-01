import Dispatch
import Foundation

// Unit tests guarding SmoothDesktopSession epoch/generation callback gating (6a22f48b)
// and statsLock-protected lagGuard telemetry counter synchronization (1c914eb2).
//
// Compiled together with a slice of `shouldAcceptDecoderCallback` extracted directly from
// `apps/apple/PebbleRemoteDesktop/Core/SmoothDesktopSession.swift`:
//   swiftc -parse-as-library <slice.swift> apps/apple/Tests/SmoothDesktopSessionEpochTests.swift -o /tmp/smooth_epoch_tests

private func expect(_ condition: Bool, _ label: String, file: StaticString = #file, line: UInt = #line) {
    if !condition {
        fputs("FAIL [\(label)] (\(file):\(line))\n", stderr)
        exit(1)
    }
}

private func expectEqual<T: Equatable>(_ actual: T, _ expected: T, _ label: String, file: StaticString = #file, line: UInt = #line) {
    if actual != expected {
        fputs("FAIL [\(label)] at \(file):\(line): got=\(actual) want=\(expected)\n", stderr)
        exit(1)
    }
}

/// Minimal harness mirroring SmoothDesktopSession's generation + activeDecoderStreamEpoch
/// state machine across connect, openVideoTier, disconnect, failSession, and 4 decoder callbacks.
private final class CallbackEpochHarness {
    var generation: Int = 0
    var activeDecoderStreamEpoch: UInt64 = 0

    var hasLiveVideoFrame: Bool = false
    var videoWidth: Int = 0
    var videoHeight: Int = 0
    var codecLabel: String = ""
    var keyframeRequests: Int = 0
    var fallbackTiers: [String] = []
    var errorMessage: String? = nil

    private var boundOnFirstFrame: ((Int, Int, String) -> Void)?
    private var boundOnDimensions: ((Int, Int) -> Void)?
    private var boundOnRequestKeyframe: (() -> Void)?
    private var boundOnDecodeFailureThreshold: ((String) -> Void)?

    struct CapturedCallbacks {
        let onFirstFrame: ((Int, Int, String) -> Void)?
        let onDimensions: ((Int, Int) -> Void)?
        let onRequestKeyframe: (() -> Void)?
        let onDecodeFailureThreshold: ((String) -> Void)?
    }

    func startTier(generation gen: Int) -> CapturedCallbacks {
        activeDecoderStreamEpoch &+= 1
        let expectedEpoch = activeDecoderStreamEpoch
        bind(expectedGeneration: gen, expectedEpoch: expectedEpoch)
        return CapturedCallbacks(
            onFirstFrame: boundOnFirstFrame,
            onDimensions: boundOnDimensions,
            onRequestKeyframe: boundOnRequestKeyframe,
            onDecodeFailureThreshold: boundOnDecodeFailureThreshold
        )
    }

    func disconnect() {
        generation &+= 1
        activeDecoderStreamEpoch &+= 1
        unbind()
    }

    func failSession(message: String, generation gen: Int) {
        guard self.generation == gen else { return }
        generation &+= 1
        activeDecoderStreamEpoch &+= 1
        unbind()
        errorMessage = message
    }

    private func unbind() {
        boundOnFirstFrame = nil
        boundOnDimensions = nil
        boundOnRequestKeyframe = nil
        boundOnDecodeFailureThreshold = nil
    }

    private func bind(expectedGeneration expectedGen: Int, expectedEpoch: UInt64) {
        boundOnFirstFrame = { [weak self] w, h, codec in
            guard let self,
                  SmoothDecoderCallbackGate.shouldAcceptDecoderCallback(
                    expectedGeneration: expectedGen,
                    currentGeneration: self.generation,
                    expectedStreamEpoch: expectedEpoch,
                    currentStreamEpoch: self.activeDecoderStreamEpoch
                  ) else { return }
            self.videoWidth = w
            self.videoHeight = h
            self.codecLabel = codec
            self.hasLiveVideoFrame = true
            self.errorMessage = nil
        }

        boundOnDimensions = { [weak self] w, h in
            guard let self,
                  SmoothDecoderCallbackGate.shouldAcceptDecoderCallback(
                    expectedGeneration: expectedGen,
                    currentGeneration: self.generation,
                    expectedStreamEpoch: expectedEpoch,
                    currentStreamEpoch: self.activeDecoderStreamEpoch
                  ) else { return }
            self.videoWidth = w
            self.videoHeight = h
        }

        boundOnRequestKeyframe = { [weak self] in
            guard let self,
                  SmoothDecoderCallbackGate.shouldAcceptDecoderCallback(
                    expectedGeneration: expectedGen,
                    currentGeneration: self.generation,
                    expectedStreamEpoch: expectedEpoch,
                    currentStreamEpoch: self.activeDecoderStreamEpoch
                  ) else { return }
            self.keyframeRequests += 1
        }

        boundOnDecodeFailureThreshold = { [weak self] failedCodec in
            guard let self,
                  SmoothDecoderCallbackGate.shouldAcceptDecoderCallback(
                    expectedGeneration: expectedGen,
                    currentGeneration: self.generation,
                    expectedStreamEpoch: expectedEpoch,
                    currentStreamEpoch: self.activeDecoderStreamEpoch
                  ) else { return }
            self.fallbackTiers.append(failedCodec)
        }
    }
}

/// Mirrors `PebbleVideoDecoderWorker`'s `statsLock`-protected lagGuard telemetry counters
/// and `syncLagGuardStatsIfChanged()` / `snapshotStats()` / `reset()` access pattern (1c914eb2).
private final class LockedLagGuardTelemetry: @unchecked Sendable {
    struct Snapshot: Equatable {
        let droppedFrames: UInt64
        let pliRequests: UInt64
        let catchupFlushes: UInt64
    }

    private let statsLock = NSLock()
    private var droppedFramesTotal: UInt64 = 0
    private var pliRequestsTotal: UInt64 = 0
    private var catchupFlushesTotal: UInt64 = 0

    // Decode-queue-owned fields (synchronized externally by serial queue in production)
    private let decodeQueue = DispatchQueue(label: "com.pebble.tests.lagguard.decode")
    private var lastSyncedDropped: UInt64 = 0
    private var lastSyncedPLIs: UInt64 = 0
    private var lastSyncedFlushes: UInt64 = 0
    private var rawDropped: UInt64 = 0
    private var rawPLIs: UInt64 = 0
    private var rawFlushes: UInt64 = 0

    func recordEvent(dropped: UInt64, plis: UInt64, flushes: UInt64) {
        decodeQueue.async { [self] in
            rawDropped &+= dropped
            rawPLIs &+= plis
            rawFlushes &+= flushes
            syncLagGuardStatsIfChanged()
        }
    }

    func reset() {
        decodeQueue.async { [self] in
            rawDropped = 0
            rawPLIs = 0
            rawFlushes = 0
            lastSyncedDropped = 0
            lastSyncedPLIs = 0
            lastSyncedFlushes = 0
            statsLock.lock()
            droppedFramesTotal = 0
            pliRequestsTotal = 0
            catchupFlushesTotal = 0
            statsLock.unlock()
        }
    }

    func drain() {
        decodeQueue.sync {}
    }

    private func syncLagGuardStatsIfChanged() {
        let d = rawDropped
        let p = rawPLIs
        let f = rawFlushes
        guard d != lastSyncedDropped || p != lastSyncedPLIs || f != lastSyncedFlushes else { return }
        lastSyncedDropped = d
        lastSyncedPLIs = p
        lastSyncedFlushes = f
        statsLock.lock()
        droppedFramesTotal = d
        pliRequestsTotal = p
        catchupFlushesTotal = f
        statsLock.unlock()
    }

    func snapshot() -> Snapshot {
        statsLock.lock()
        let snap = Snapshot(
            droppedFrames: droppedFramesTotal,
            pliRequests: pliRequestsTotal,
            catchupFlushes: catchupFlushesTotal
        )
        statsLock.unlock()
        return snap
    }
}

@main
struct SmoothDesktopSessionEpochTests {
    static func main() {
        var passed = 0

        // 1. Direct matrix test of extracted `shouldAcceptDecoderCallback`.
        expect(
            SmoothDecoderCallbackGate.shouldAcceptDecoderCallback(
                expectedGeneration: 5, currentGeneration: 5,
                expectedStreamEpoch: 12, currentStreamEpoch: 12
            ),
            "exact generation and epoch match must accept"
        )
        passed += 1

        expect(
            !SmoothDecoderCallbackGate.shouldAcceptDecoderCallback(
                expectedGeneration: 4, currentGeneration: 5,
                expectedStreamEpoch: 12, currentStreamEpoch: 12
            ),
            "stale generation must reject even when epoch matches"
        )
        passed += 1

        expect(
            !SmoothDecoderCallbackGate.shouldAcceptDecoderCallback(
                expectedGeneration: 5, currentGeneration: 5,
                expectedStreamEpoch: 11, currentStreamEpoch: 12
            ),
            "stale stream epoch must reject even when generation matches"
        )
        passed += 1

        expect(
            !SmoothDecoderCallbackGate.shouldAcceptDecoderCallback(
                expectedGeneration: 4, currentGeneration: 5,
                expectedStreamEpoch: 11, currentStreamEpoch: 12
            ),
            "both stale generation and epoch must reject"
        )
        passed += 1

        // Wrapping epoch edge case (UInt64.max -> 0).
        expect(
            !SmoothDecoderCallbackGate.shouldAcceptDecoderCallback(
                expectedGeneration: 1, currentGeneration: 1,
                expectedStreamEpoch: UInt64.max, currentStreamEpoch: UInt64.max &+ 1
            ),
            "wrapped UInt64 epoch must still reject stale callback"
        )
        passed += 1

        // 2. Tier switch within same session generation invalidates stale in-flight callbacks.
        let harness = CallbackEpochHarness()
        let oldTier = harness.startTier(generation: harness.generation)
        let newTier = harness.startTier(generation: harness.generation)

        // New tier renders first frame.
        newTier.onFirstFrame?(1920, 1080, "HEVC")
        expectEqual(harness.videoWidth, 1920, "new tier width")
        expectEqual(harness.videoHeight, 1080, "new tier height")
        expectEqual(harness.codecLabel, "HEVC", "new tier codec")
        expect(harness.hasLiveVideoFrame, "new tier live frame")

        // Delayed old tier callbacks fire after switch — all 4 must be dropped.
        oldTier.onFirstFrame?(640, 480, "JPEG")
        oldTier.onDimensions?(800, 600)
        oldTier.onRequestKeyframe?()
        oldTier.onDecodeFailureThreshold?("HEVC")

        expectEqual(harness.videoWidth, 1920, "old tier onFirstFrame/onDimensions must not overwrite width")
        expectEqual(harness.videoHeight, 1080, "old tier onFirstFrame/onDimensions must not overwrite height")
        expectEqual(harness.codecLabel, "HEVC", "old tier onFirstFrame must not overwrite codec")
        expectEqual(harness.keyframeRequests, 0, "old tier onRequestKeyframe must be ignored")
        expectEqual(harness.fallbackTiers.count, 0, "old tier onDecodeFailureThreshold must be ignored")
        passed += 1

        // 3. Disconnect invalidates callbacks from the disconnected generation.
        harness.disconnect()
        newTier.onFirstFrame?(1280, 720, "H.264")
        newTier.onDimensions?(1280, 720)
        newTier.onRequestKeyframe?()
        newTier.onDecodeFailureThreshold?("H.264")
        expectEqual(harness.videoWidth, 1920, "disconnected callback must not mutate width")
        expectEqual(harness.keyframeRequests, 0, "disconnected callback must not request keyframe")
        expectEqual(harness.fallbackTiers.count, 0, "disconnected callback must not trigger fallback")
        passed += 1

        // 4. failSession with matching generation bumps generation & epoch; stale failSession is ignored.
        let genBefore = harness.generation
        let s3 = harness.startTier(generation: genBefore)
        harness.failSession(message: "stale", generation: genBefore - 1)
        expect(harness.errorMessage == nil, "stale failSession must be ignored")
        s3.onRequestKeyframe?()
        expectEqual(harness.keyframeRequests, 1, "active callback before failSession still accepted")

        harness.failSession(message: "real failure", generation: genBefore)
        expectEqual(harness.errorMessage, "real failure", "matching failSession records error")
        s3.onFirstFrame?(320, 240, "JPEG")
        s3.onRequestKeyframe?()
        expectEqual(harness.videoWidth, 1920, "post-failSession callback must not overwrite width")
        expectEqual(harness.keyframeRequests, 1, "post-failSession callback must not increment keyframes")
        passed += 1

        // 5. Concurrent lagGuard telemetry counter safety under statsLock (1c914eb2).
        let telemetry = LockedLagGuardTelemetry()
        let group = DispatchGroup()
        let writerCount = 4
        let eventsPerWriter = 500
        let readerQueue = DispatchQueue(label: "com.pebble.tests.lagguard.readers", attributes: .concurrent)
        let writerQueue = DispatchQueue(label: "com.pebble.tests.lagguard.writers", attributes: .concurrent)

        let lock = NSLock()
        var tornCount = 0

        for _ in 0..<writerCount {
            group.enter()
            writerQueue.async {
                for _ in 0..<eventsPerWriter {
                    // Maintain invariant: each recorded burst adds (dropped=3, plis=1, flushes=2) atomically.
                    telemetry.recordEvent(dropped: 3, plis: 1, flushes: 2)
                }
                group.leave()
            }
        }

        for _ in 0..<4 {
            group.enter()
            readerQueue.async {
                for _ in 0..<1000 {
                    let s = telemetry.snapshot()
                    // Because statsLock protects all three fields together, ratios must never tear.
                    if s.droppedFrames != s.pliRequests * 3 || s.catchupFlushes != s.pliRequests * 2 {
                        lock.lock()
                        tornCount += 1
                        lock.unlock()
                    }
                }
                group.leave()
            }
        }

        group.wait()
        telemetry.drain()

        expectEqual(tornCount, 0, "lagGuard snapshot must never observe torn counters")
        let expectedPLIs = UInt64(writerCount * eventsPerWriter)
        let finalSnap = telemetry.snapshot()
        expectEqual(finalSnap.pliRequests, expectedPLIs, "final pliRequests count")
        expectEqual(finalSnap.droppedFrames, expectedPLIs * 3, "final droppedFrames count")
        expectEqual(finalSnap.catchupFlushes, expectedPLIs * 2, "final catchupFlushes count")

        telemetry.reset()
        telemetry.drain()
        expectEqual(
            telemetry.snapshot(),
            LockedLagGuardTelemetry.Snapshot(droppedFrames: 0, pliRequests: 0, catchupFlushes: 0),
            "reset zeroes all lagGuard counters"
        )
        passed += 1

        print("PASS: SmoothDesktopSessionEpochTests (\(passed) passed, 0 failed)")
    }
}
