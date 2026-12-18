import AVFoundation
import Combine
import CoreGraphics
import CoreMedia
import Foundation
import PebbleDesktopKit
import VideoToolbox

#if os(macOS)
import AppKit
#elseif canImport(UIKit)
import UIKit
#endif

// MARK: - Non-blocking WebSocket Cancel Helper

private func smoothCancelWebSocketAsync(_ ws: URLSessionWebSocketTask?, delegate: PebbleWebSocketTaskDelegate?) {
    guard ws != nil || delegate != nil else { return }
    DispatchQueue.global(qos: .utility).async {
        ws?.cancel(with: .normalClosure, reason: nil)
        _ = delegate
    }
}

// MARK: - Smooth Render Lag & GOP Guard (delegates to PebbleDesktopKit.DesktopSmoothRenderLagGuard)

// MARK: - Bounded Ping Tracker (Zero 5–10 Min Memory Growth)

struct BoundedPingTracker: Sendable {
    static let maxEntries: Int = 64
    static let maxAgeSeconds: TimeInterval = 30.0

    private(set) var pending: [UInt64: TimeInterval] = [:]

    mutating func recordSent(seq: UInt64, now: TimeInterval) {
        prune(now: now)
        pending[seq] = now
        if pending.count > Self.maxEntries {
            let overflow = pending.count - Self.maxEntries
            let oldestKeys = pending.sorted { $0.value < $1.value }.prefix(overflow).map(\.key)
            for key in oldestKeys {
                pending.removeValue(forKey: key)
            }
        }
    }

    mutating func recordPong(seq: UInt64, now: TimeInterval) -> Int? {
        defer { prune(now: now) }
        guard let sent = pending.removeValue(forKey: seq) else { return nil }
        return max(0, Int(((now - sent) * 1000.0).rounded()))
    }

    mutating func prune(now: TimeInterval) {
        guard !pending.isEmpty else { return }
        let cutoff = now - Self.maxAgeSeconds
        var expired: [UInt64]? = nil
        for (seq, sentAt) in pending where sentAt < cutoff {
            if expired == nil {
                expired = [seq]
            } else {
                expired!.append(seq)
            }
        }
        if let expired {
            for seq in expired {
                pending.removeValue(forKey: seq)
            }
        }
    }

    mutating func reset() {
        pending.removeAll(keepingCapacity: false)
    }
}

// MARK: - Instant Preview Disk + Memory Cache

final class SmoothDesktopPreviewCache: @unchecked Sendable {
    static let shared = SmoothDesktopPreviewCache()

    private let lock = NSLock()
    private var memoryCache: [String: PebblePlatformImage] = [:]
    private var lastDiskWriteUptime: [String: TimeInterval] = [:]
    private let maxMemoryItems = 12
    private let diskWriteMinInterval: TimeInterval = 5.0
    private let ioQueue = DispatchQueue(label: "com.pebble.rdp.preview.cache", qos: .utility)

    private lazy var cacheDirectory: URL? = {
        guard let caches = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first else {
            return nil
        }
        let dir = caches.appendingPathComponent("PebbleRemoteDesktopPreviews", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir
    }()

    private func sanitizedFileName(for key: String) -> String {
        guard !key.isEmpty else { return "default.jpg" }
        var out = [UInt8]()
        out.reserveCapacity(min(key.utf8.count, 80) + 4)
        var scalarCount = 0
        for scalar in key.unicodeScalars {
            if scalarCount >= 80 { break }
            let v = scalar.value
            let isSafeASCII =
                (v >= 0x30 && v <= 0x39) || // 0-9
                (v >= 0x41 && v <= 0x5A) || // A-Z
                (v >= 0x61 && v <= 0x7A) || // a-z
                v == 0x2D || v == 0x5F      // '-', '_'
            out.append(isSafeASCII ? UInt8(v) : 0x5F)
            scalarCount += 1
        }
        guard !out.isEmpty else { return "default.jpg" }
        out.append(contentsOf: [0x2E, 0x6A, 0x70, 0x67]) // ".jpg"
        return String(decoding: out, as: UTF8.self)
    }

    func loadMemory(forKey key: String) -> PebblePlatformImage? {
        guard !key.isEmpty else { return nil }
        lock.lock()
        let hit = memoryCache[key]
        lock.unlock()
        return hit
    }

    func loadAsync(forKey key: String, completion: @escaping @Sendable (PebblePlatformImage?) -> Void) {
        guard !key.isEmpty else {
            completion(nil)
            return
        }
        if let hit = loadMemory(forKey: key) {
            completion(hit)
            return
        }
        ioQueue.async { [weak self] in
            guard let self, let dir = self.cacheDirectory else {
                completion(nil)
                return
            }
            let fileURL = dir.appendingPathComponent(self.sanitizedFileName(for: key))
            guard let data = try? Data(contentsOf: fileURL),
                  let image = pebbleDecodePlatformImageSync(from: data) else {
                completion(nil)
                return
            }
            self.storeInMemory(image, forKey: key)
            completion(image)
        }
    }

    func load(forKey key: String) -> PebblePlatformImage? {
        guard !key.isEmpty else { return nil }
        if let hit = loadMemory(forKey: key) {
            return hit
        }

        guard let dir = cacheDirectory else { return nil }
        let fileURL = dir.appendingPathComponent(sanitizedFileName(for: key))
        guard let data = try? Data(contentsOf: fileURL),
              let image = pebbleDecodePlatformImageSync(from: data) else {
            return nil
        }
        storeInMemory(image, forKey: key)
        return image
    }

    func store(imageData: Data, forKey key: String) {
        guard !key.isEmpty, !imageData.isEmpty else { return }
        if let img = pebbleDecodePlatformImageSync(from: imageData) {
            storeInMemory(img, forKey: key)
        }
        scheduleDiskWrite(imageData: imageData, forKey: key)
    }

    /// Stores an already-decoded platform image in memory without re-decoding the JPEG bytes,
    /// and throttles atomic disk writes to avoid hammering flash storage during JPEG streaming.
    func store(image: PebblePlatformImage, imageData: Data, forKey key: String) {
        guard !key.isEmpty else { return }
        storeInMemory(image, forKey: key)
        guard !imageData.isEmpty else { return }
        scheduleDiskWrite(imageData: imageData, forKey: key)
    }

    private func scheduleDiskWrite(imageData: Data, forKey key: String) {
        let now = ProcessInfo.processInfo.systemUptime
        lock.lock()
        let prev = lastDiskWriteUptime[key] ?? -diskWriteMinInterval
        if now - prev < diskWriteMinInterval {
            lock.unlock()
            return
        }
        lastDiskWriteUptime[key] = now
        lock.unlock()

        ioQueue.async { [weak self] in
            guard let self, let dir = self.cacheDirectory else { return }
            let fileURL = dir.appendingPathComponent(self.sanitizedFileName(for: key))
            try? imageData.write(to: fileURL, options: .atomic)
        }
    }

    private func storeInMemory(_ image: PebblePlatformImage, forKey key: String) {
        lock.lock()
        if memoryCache.count >= maxMemoryItems && memoryCache[key] == nil,
           let firstKey = memoryCache.keys.first {
            memoryCache.removeValue(forKey: firstKey)
        }
        memoryCache[key] = image
        lock.unlock()
    }
}

// MARK: - Zero-Stutter Hardware Video Decoder Worker

/// Decodes HEVC (H.265) and H.264 AVCC/HVCC payloads directly into an `AVSampleBufferDisplayLayer`
/// off the main thread, matching `Pebble.app`'s smooth hardware pipeline:
/// - Monotonic PTS + `kCMSampleAttachmentKey_DisplayImmediately` (zero clock/PTS drift over 36,000+ frames)
/// - `AVSampleBufferDisplayLayerFailedToDecode` observer + `requiresFlushToResumeDecoding` recovery
/// - Safe `DesktopSmoothRenderLagGuard` (never flushes before a P-frame)
/// - 0 main-thread work per video frame
final class SmoothVideoDecoderWorker: @unchecked Sendable {
    private let decodeQueue = DispatchQueue(label: "com.pebble.rdp.smooth.decoder", qos: .userInteractive)
    private let statsLock = NSLock()
    private let pendingLock = NSLock()

    private weak var displayLayer: AVSampleBufferDisplayLayer?
    private var failedObserver: NSObjectProtocol?

    private var formatDescription: CMVideoFormatDescription?
    private var activeCodec: DesktopV2Codec?
    private var currentConfigHash: Int = 0
    private var ptsCounter: Int64 = 0
    private let lagGuard = DesktopSmoothRenderLagGuard()
    private var pendingPackets: Int = 0
    private var consecutiveDecodeFailures: Int = 0

    // Telemetry counters (read at 1 Hz by SmoothDesktopSession)
    private var decodedFramesTotal: UInt64 = 0
    private var droppedFramesTotal: UInt64 = 0
    private var pliRequestsTotal: UInt64 = 0
    private var catchupFlushesTotal: UInt64 = 0
    private var windowFrames: Int = 0
    private var windowBytes: Int64 = 0
    private var windowDecodeMsSum: Double = 0
    private var windowDecodeMsCount: Int = 0
    private var windowStartAt: TimeInterval = ProcessInfo.processInfo.systemUptime
    private var currentFPS: Double = 0
    private var currentBitrateKbps: Int = 0
    private var currentDecodeMs: Double = 0
    private var videoWidth: Int = 0
    private var videoHeight: Int = 0
    private var decodeQueueWidth: Int = 0
    private var decodeQueueHeight: Int = 0
    private var lastSyncedDropped: UInt64 = 0
    private var lastSyncedPLIs: UInt64 = 0
    private var lastSyncedFlushes: UInt64 = 0
    private var lastDecodedAt: TimeInterval = 0
    private var lastFreezeMs: Int = 0
    private var hasRenderedFirstFrame: Bool = false

    // Decode-queue-only telemetry batch accumulators (flushed under statsLock at <=4 Hz
    // or on discrete state transitions, cutting lock acquisitions ~15x at 60fps)
    private var pendingDecodedFrames: UInt64 = 0
    private var pendingWindowFrames: Int = 0
    private var pendingWindowBytes: Int64 = 0
    private var pendingDecodeMsSum: Double = 0
    private var pendingDecodeMsCount: Int = 0
    private var pendingLastDecodedAt: TimeInterval = 0
    private var pendingMaxFreezeMs: Int = 0
    private var lastStatsFlushAt: TimeInterval = 0
    private var decodeQueueHasFirstFrame: Bool = false
    private var decodeQueueLastFrameAt: TimeInterval = 0
    private var decodeQueueStreamingActive: Bool = false

    // Callbacks (invoked sparingly on discrete state transitions only, never per frame)
    var onFirstFrameRendered: ((_ width: Int, _ height: Int, _ codec: DesktopV2Codec) -> Void)?
    var onDimensionsChanged: ((_ width: Int, _ height: Int) -> Void)?
    var onRequestKeyframe: (() -> Void)?
    var onCodecDecodeFailureThreshold: ((_ codec: DesktopV2Codec, _ count: Int) -> Void)?

    struct TelemetrySnapshot: Sendable {
        let fps: Double
        let bitrateKbps: Int
        let decodeMs: Double
        let queueDepth: Int
        let width: Int
        let height: Int
        let decodedFrames: UInt64
        let droppedFrames: UInt64
        let pliRequests: UInt64
        let catchupFlushes: UInt64
        let lastDecodedAt: TimeInterval
        let lastFreezeMs: Int
    }

    init(displayLayer: AVSampleBufferDisplayLayer) {
        self.displayLayer = displayLayer
        installFailedToDecodeObserver(for: displayLayer)
    }

    deinit {
        if let observer = failedObserver {
            NotificationCenter.default.removeObserver(observer)
            failedObserver = nil
        }
    }

    private func installFailedToDecodeObserver(for layer: AVSampleBufferDisplayLayer) {
        failedObserver = NotificationCenter.default.addObserver(
            forName: .AVSampleBufferDisplayLayerFailedToDecode,
            object: layer,
            queue: nil
        ) { [weak self] _ in
            self?.handleLayerDecodeFailure()
        }
    }

    private func handleLayerDecodeFailure() {
        decodeQueue.async { [weak self] in
            guard let self else { return }
            self.flushLayerLocked(removeImage: false)
            let now = ProcessInfo.processInfo.systemUptime
            self.consecutiveDecodeFailures += 1
            let shouldPLI = self.lagGuard.markDecoderError(now: now)
            self.syncLagGuardStatsLocked()
            if shouldPLI {
                self.onRequestKeyframe?()
            }
            if let codec = self.activeCodec, self.consecutiveDecodeFailures >= 4 {
                let count = self.consecutiveDecodeFailures
                self.consecutiveDecodeFailures = 0
                self.onCodecDecodeFailureThreshold?(codec, count)
            }
        }
    }

    func reset(removeImage: Bool = true) {
        pendingLock.lock()
        pendingPackets = 0
        pendingLock.unlock()

        decodeQueue.async { [weak self] in
            guard let self else { return }
            self.formatDescription = nil
            self.activeCodec = nil
            self.currentConfigHash = 0
            self.ptsCounter = 0
            self.consecutiveDecodeFailures = 0
            self.lagGuard.reset()
            self.decodeQueueWidth = 0
            self.decodeQueueHeight = 0
            self.lastSyncedDropped = 0
            self.lastSyncedPLIs = 0
            self.lastSyncedFlushes = 0
            self.pendingDecodedFrames = 0
            self.pendingWindowFrames = 0
            self.pendingWindowBytes = 0
            self.pendingDecodeMsSum = 0
            self.pendingDecodeMsCount = 0
            self.pendingLastDecodedAt = 0
            self.pendingMaxFreezeMs = 0
            self.lastStatsFlushAt = 0
            self.decodeQueueHasFirstFrame = false
            self.decodeQueueLastFrameAt = 0
            self.decodeQueueStreamingActive = false
            self.flushLayerLocked(removeImage: removeImage)

            self.statsLock.lock()
            self.decodedFramesTotal = 0
            self.droppedFramesTotal = 0
            self.pliRequestsTotal = 0
            self.catchupFlushesTotal = 0
            self.windowFrames = 0
            self.windowBytes = 0
            self.windowDecodeMsSum = 0
            self.windowDecodeMsCount = 0
            self.windowStartAt = ProcessInfo.processInfo.systemUptime
            self.currentFPS = 0
            self.currentBitrateKbps = 0
            self.currentDecodeMs = 0
            self.lastDecodedAt = 0
            self.lastFreezeMs = 0
            self.hasRenderedFirstFrame = false
            self.statsLock.unlock()
        }
    }

    func handleCodecConfig(_ config: DesktopV2CodecConfig) {
        decodeQueue.async { [weak self] in
            guard let self else { return }
            let hash = Self.configHash(config)
            if hash == self.currentConfigHash, self.formatDescription != nil, self.activeCodec == config.codec {
                return
            }
            guard let desc = Self.makeFormatDescription(from: config) else {
                return
            }
            self.formatDescription = desc
            self.activeCodec = config.codec
            self.currentConfigHash = hash
            self.consecutiveDecodeFailures = 0
            let dims = CMVideoFormatDescriptionGetDimensions(desc)
            let w = Int(dims.width)
            let h = Int(dims.height)
            self.updateDimensionsIfNeeded(width: w, height: h)
        }
    }

    func enqueueVideoFrame(_ header: DesktopV2FrameHeader, payload: Data) {
        pendingLock.lock()
        pendingPackets += 1
        let depth = pendingPackets
        pendingLock.unlock()

        decodeQueue.async { [weak self] in
            guard let self else { return }
            defer {
                self.pendingLock.lock()
                self.pendingPackets = max(0, self.pendingPackets - 1)
                self.pendingLock.unlock()
            }
            self.processVideoFrame(header: header, payload: payload, depthAtArrival: depth)
        }
    }

    func snapshotTelemetry() -> TelemetrySnapshot {
        let now = ProcessInfo.processInfo.systemUptime
        pendingLock.lock()
        let queueDepth = pendingPackets
        pendingLock.unlock()

        statsLock.lock()
        let elapsed = now - windowStartAt
        if elapsed >= 1.0 {
            currentFPS = Double(windowFrames) / elapsed
            currentBitrateKbps = Int((Double(windowBytes) * 8.0 / 1000.0) / elapsed)
            currentDecodeMs = windowDecodeMsCount > 0 ? (windowDecodeMsSum / Double(windowDecodeMsCount)) : 0
            windowFrames = 0
            windowBytes = 0
            windowDecodeMsSum = 0
            windowDecodeMsCount = 0
            windowStartAt = now
        }
        let snap = TelemetrySnapshot(
            fps: currentFPS,
            bitrateKbps: currentBitrateKbps,
            decodeMs: currentDecodeMs,
            queueDepth: queueDepth,
            width: videoWidth,
            height: videoHeight,
            decodedFrames: decodedFramesTotal,
            droppedFrames: droppedFramesTotal,
            pliRequests: pliRequestsTotal,
            catchupFlushes: catchupFlushesTotal,
            lastDecodedAt: lastDecodedAt,
            lastFreezeMs: lastFreezeMs
        )
        // Consume one-shot freeze spike after reporting it once
        lastFreezeMs = 0
        statsLock.unlock()
        return snap
    }

    private func processVideoFrame(header: DesktopV2FrameHeader, payload: Data, depthAtArrival: Int) {
        guard !payload.isEmpty,
              let layer = displayLayer,
              let desc = formatDescription else {
            return
        }

        let isKeyframe = header.flags.contains(.key)
        let isDiscontinuity = header.flags.contains(.discontinuity)
        let now = ProcessInfo.processInfo.systemUptime
        let decision = lagGuard.evaluate(
            seq: header.seq,
            epoch: header.streamEpoch,
            isKeyframe: isKeyframe,
            isDiscontinuity: isDiscontinuity,
            pendingQueueDepth: depthAtArrival,
            now: now
        )

        switch decision {
        case .dropSilently:
            syncLagGuardStatsIfChanged()
            return
        case .dropAndRequestPLI(let flushLayer, let shouldSendPLI):
            syncLagGuardStatsIfChanged()
            if flushLayer {
                flushLayerLocked(removeImage: false)
            }
            if shouldSendPLI {
                onRequestKeyframe?()
            }
            return
        case .enqueue(let flushBeforeEnqueue):
            if flushBeforeEnqueue {
                flushLayerLocked(removeImage: false)
            }
        }

        // Recover proactively if the layer entered a failed or flush-required state
        // (common after sleep/wake, display reconfiguration, or thousands of frames).
        let renderer = layer.sampleBufferRenderer
        if renderer.status == .failed || renderer.requiresFlushToResumeDecoding {
            renderer.flush()
            if !isKeyframe {
                let shouldPLI = lagGuard.markDecoderError(now: now)
                syncLagGuardStatsLocked()
                if shouldPLI {
                    onRequestKeyframe?()
                }
                return
            }
        }

        guard let sampleBuffer = makeSampleBuffer(
            payload: payload,
            formatDescription: desc,
            isKeyframe: isKeyframe
        ) else {
            let shouldPLI = lagGuard.markDecoderError(now: now)
            syncLagGuardStatsLocked()
            if shouldPLI {
                onRequestKeyframe?()
            }
            return
        }

        renderer.enqueue(sampleBuffer)

        // Post-enqueue check: catch immediate hardware decode rejection
        if renderer.status == .failed {
            renderer.flush()
            consecutiveDecodeFailures += 1
            let shouldPLI = lagGuard.markDecoderError(now: now)
            syncLagGuardStatsLocked()
            if shouldPLI {
                onRequestKeyframe?()
            }
            if let codec = activeCodec, consecutiveDecodeFailures >= 4 {
                let count = consecutiveDecodeFailures
                consecutiveDecodeFailures = 0
                onCodecDecodeFailureThreshold?(codec, count)
            }
            return
        }

        consecutiveDecodeFailures = 0

        let w = header.width > 0 ? Int(header.width) : Int(CMVideoFormatDescriptionGetDimensions(desc).width)
        let h = header.height > 0 ? Int(header.height) : Int(CMVideoFormatDescriptionGetDimensions(desc).height)
        let dimsChanged = (w > 0 && h > 0 && (w != decodeQueueWidth || h != decodeQueueHeight))
        if dimsChanged {
            decodeQueueWidth = w
            decodeQueueHeight = h
        }

        var shouldNotifyFirstFrame = false
        let codecForCallback = activeCodec ?? header.codec
        let dropped = lagGuard.droppedFrames
        let plis = lagGuard.pliRequests
        let flushes = lagGuard.catchupFlushes
        let lagStatsDirty = (dropped != lastSyncedDropped || plis != lastSyncedPLIs || flushes != lastSyncedFlushes)

        let decodeElapsedMs = max(0, (ProcessInfo.processInfo.systemUptime - now) * 1000.0)
        let prevDecoded = decodeQueueLastFrameAt
        decodeQueueLastFrameAt = now
        pendingDecodedFrames &+= 1
        pendingWindowFrames += 1
        pendingWindowBytes += Int64(payload.count)
        pendingDecodeMsSum += decodeElapsedMs
        pendingDecodeMsCount += 1
        pendingLastDecodedAt = now
        if prevDecoded > 0 && decodeQueueStreamingActive {
            let gapMs = Int((now - prevDecoded) * 1000.0)
            if gapMs >= 400 && gapMs <= 2500 {
                pendingMaxFreezeMs = max(pendingMaxFreezeMs, gapMs)
            }
        }

        let isFirstFrame = !decodeQueueHasFirstFrame
        if isFirstFrame {
            decodeQueueHasFirstFrame = true
        }

        // Flush batched telemetry under statsLock at <=4 Hz (every 250ms) or immediately
        // on first frame, dimension change, lag event, or detected freeze spike.
        let shouldFlushStats = isFirstFrame
            || dimsChanged
            || lagStatsDirty
            || pendingMaxFreezeMs > 0
            || (now - lastStatsFlushAt) >= 0.25

        if shouldFlushStats {
            statsLock.lock()
            if dimsChanged {
                videoWidth = w
                videoHeight = h
            }
            if lagStatsDirty {
                droppedFramesTotal = dropped
                pliRequestsTotal = plis
                catchupFlushesTotal = flushes
                lastSyncedDropped = dropped
                lastSyncedPLIs = plis
                lastSyncedFlushes = flushes
            }
            decodedFramesTotal &+= pendingDecodedFrames
            windowFrames += pendingWindowFrames
            windowBytes += pendingWindowBytes
            windowDecodeMsSum += pendingDecodeMsSum
            windowDecodeMsCount += pendingDecodeMsCount
            lastDecodedAt = pendingLastDecodedAt
            if pendingMaxFreezeMs > 0 {
                lastFreezeMs = max(lastFreezeMs, pendingMaxFreezeMs)
            }
            if !hasRenderedFirstFrame {
                hasRenderedFirstFrame = true
                shouldNotifyFirstFrame = true
            }
            decodeQueueStreamingActive = currentFPS >= 10.0
            statsLock.unlock()

            pendingDecodedFrames = 0
            pendingWindowFrames = 0
            pendingWindowBytes = 0
            pendingDecodeMsSum = 0
            pendingDecodeMsCount = 0
            pendingMaxFreezeMs = 0
            lastStatsFlushAt = now
        }

        if dimsChanged {
            onDimensionsChanged?(w, h)
        }
        if shouldNotifyFirstFrame {
            onFirstFrameRendered?(w, h, codecForCallback)
        }
    }

    private func updateDimensionsIfNeeded(width: Int, height: Int) {
        guard width > 0, height > 0 else { return }
        guard width != decodeQueueWidth || height != decodeQueueHeight else { return }
        decodeQueueWidth = width
        decodeQueueHeight = height
        statsLock.lock()
        videoWidth = width
        videoHeight = height
        statsLock.unlock()
        onDimensionsChanged?(width, height)
    }

    private func syncLagGuardStatsIfChanged() {
        let dropped = lagGuard.droppedFrames
        let plis = lagGuard.pliRequests
        let flushes = lagGuard.catchupFlushes
        guard dropped != lastSyncedDropped || plis != lastSyncedPLIs || flushes != lastSyncedFlushes else { return }
        lastSyncedDropped = dropped
        lastSyncedPLIs = plis
        lastSyncedFlushes = flushes
        statsLock.lock()
        droppedFramesTotal = dropped
        pliRequestsTotal = plis
        catchupFlushesTotal = flushes
        statsLock.unlock()
    }

    private func syncLagGuardStatsLocked() {
        syncLagGuardStatsIfChanged()
    }

    private func flushLayerLocked(removeImage: Bool) {
        guard let layer = displayLayer else { return }
        if removeImage {
            layer.sampleBufferRenderer.flush(removingDisplayedImage: true, completionHandler: nil)
        } else {
            layer.sampleBufferRenderer.flush()
        }
    }

    private func makeSampleBuffer(
        payload: Data,
        formatDescription: CMVideoFormatDescription,
        isKeyframe: Bool
    ) -> CMSampleBuffer? {
        let length = payload.count
        guard length > 0 else { return nil }

        // Zero-copy CMBlockBuffer backed directly by the retained NSData storage,
        // eliminating per-frame malloc + memcpy on the 60fps VideoToolbox decode path.
        let nsData = payload as NSData
        let retained = Unmanaged.passRetained(nsData)
        var customSource = CMBlockBufferCustomBlockSource(
            version: kCMBlockBufferCustomBlockSourceVersion,
            AllocateBlock: nil,
            FreeBlock: { refcon, _, _ in
                if let refcon {
                    Unmanaged<NSData>.fromOpaque(refcon).release()
                }
            },
            refCon: retained.toOpaque()
        )
        var blockBuffer: CMBlockBuffer?
        let createStatus = CMBlockBufferCreateWithMemoryBlock(
            allocator: kCFAllocatorDefault,
            memoryBlock: UnsafeMutableRawPointer(mutating: nsData.bytes),
            blockLength: length,
            blockAllocator: nil,
            customBlockSource: &customSource,
            offsetToData: 0,
            dataLength: length,
            flags: 0,
            blockBufferOut: &blockBuffer
        )
        guard createStatus == kCMBlockBufferNoErr, let block = blockBuffer else {
            retained.release()
            return nil
        }

        ptsCounter &+= 1
        var timing = CMSampleTimingInfo(
            duration: CMTime(value: 1, timescale: 60),
            presentationTimeStamp: CMTime(value: ptsCounter, timescale: 600),
            decodeTimeStamp: .invalid
        )
        var sampleSize = length
        var sampleBuffer: CMSampleBuffer?
        let status = CMSampleBufferCreateReady(
            allocator: kCFAllocatorDefault,
            dataBuffer: block,
            formatDescription: formatDescription,
            sampleCount: 1,
            sampleTimingEntryCount: 1,
            sampleTimingArray: &timing,
            sampleSizeEntryCount: 1,
            sampleSizeArray: &sampleSize,
            sampleBufferOut: &sampleBuffer
        )
        guard status == noErr, let buffer = sampleBuffer else {
            return nil
        }

        if let attachments = CMSampleBufferGetSampleAttachmentsArray(buffer, createIfNecessary: true),
           CFArrayGetCount(attachments) > 0,
           let rawDict = CFArrayGetValueAtIndex(attachments, 0) {
            let dict = unsafeBitCast(rawDict, to: CFMutableDictionary.self)
            CFDictionarySetValue(
                dict,
                Unmanaged.passUnretained(kCMSampleAttachmentKey_DisplayImmediately).toOpaque(),
                Unmanaged.passUnretained(kCFBooleanTrue).toOpaque()
            )
            if !isKeyframe {
                CFDictionarySetValue(
                    dict,
                    Unmanaged.passUnretained(kCMSampleAttachmentKey_NotSync).toOpaque(),
                    Unmanaged.passUnretained(kCFBooleanTrue).toOpaque()
                )
            }
        }
        return buffer
    }

    private static func configHash(_ config: DesktopV2CodecConfig) -> Int {
        var hasher = Hasher()
        hasher.combine(config.codec.rawValue)
        for ps in config.paramSets {
            hasher.combine(ps.data)
        }
        return hasher.finalize()
    }

    private static func makeFormatDescription(from config: DesktopV2CodecConfig) -> CMVideoFormatDescription? {
        let sets = config.paramSets.map(\.data).filter { !$0.isEmpty }
        guard !sets.isEmpty else { return nil }

        var pointers: [UnsafePointer<UInt8>] = []
        var sizes: [Int] = []
        pointers.reserveCapacity(sets.count)
        sizes.reserveCapacity(sets.count)

        var formatDesc: CMVideoFormatDescription?

        func buildWithPointers(index: Int) -> OSStatus {
            if index == sets.count {
                switch config.codec {
                case .h264:
                    guard pointers.count >= 2 else { return kCMFormatDescriptionError_InvalidParameter }
                    return CMVideoFormatDescriptionCreateFromH264ParameterSets(
                        allocator: kCFAllocatorDefault,
                        parameterSetCount: pointers.count,
                        parameterSetPointers: pointers,
                        parameterSetSizes: sizes,
                        nalUnitHeaderLength: 4,
                        formatDescriptionOut: &formatDesc
                    )
                case .hevc:
                    guard pointers.count >= 3 else { return kCMFormatDescriptionError_InvalidParameter }
                    return CMVideoFormatDescriptionCreateFromHEVCParameterSets(
                        allocator: kCFAllocatorDefault,
                        parameterSetCount: pointers.count,
                        parameterSetPointers: pointers,
                        parameterSetSizes: sizes,
                        nalUnitHeaderLength: 4,
                        extensions: nil,
                        formatDescriptionOut: &formatDesc
                    )
                case .jpeg:
                    return kCMFormatDescriptionError_InvalidParameter
                }
            }
            return sets[index].withUnsafeBytes { rawBuf in
                guard let base = rawBuf.bindMemory(to: UInt8.self).baseAddress else {
                    return kCMFormatDescriptionError_InvalidParameter
                }
                pointers.append(base)
                sizes.append(rawBuf.count)
                return buildWithPointers(index: index + 1)
            }
        }

        let status = buildWithPointers(index: 0)
        return status == noErr ? formatDesc : nil
    }
}

// MARK: - Smooth Control Client (Bounded Ping Map + .userInteractive HID Priority)

@MainActor
final class SmoothDesktopControlClient {
    var connected: Bool = false
    var rttMs: Int? = nil
    var lastAckRoundTripMs: Int? = nil
    var remoteCursorShape: DesktopCursorShape = .arrow
    var displays: [DesktopDisplayInfo] = []
    var activeDisplayId: Int = 0
    var curtainEnabled: Bool = false
    var lockOnDisconnect: Bool = false
    var viewOnly: Bool = false
    var remotePlatform: String = ""
    var screenState: PebbleDesktopScreenState = PebbleDesktopScreenState()

    var onConnectedChanged: ((Bool) -> Void)?
    var onRTTChanged: ((Int) -> Void)?
    var onCursorShapeChanged: ((DesktopCursorShape) -> Void)?
    var onDisplaysChanged: (([DesktopDisplayInfo], Int) -> Void)?
    var onCurtainChanged: ((Bool) -> Void)?
    var onViewOnlyChanged: ((Bool) -> Void)?
    var onRemotePlatformChanged: ((String) -> Void)?
    var onScreenStateChanged: ((PebbleDesktopScreenState) -> Void)?
    var onClipboardText: ((String) -> Void)?
    var onDisconnect: ((String) -> Void)?

    let hidDispatcher = DesktopHIDPriorityDispatcher(pointerMinInterval: 1.0 / 60.0)

    private var task: URLSessionWebSocketTask?
    private var taskDelegate: PebbleWebSocketTaskDelegate?
    private var receiveLoop: Task<Void, Never>?
    private var pingLoop: Task<Void, Never>?
    private var pingTracker = BoundedPingTracker()
    private var pingSeq: UInt64 = 0
    private var generation: Int = 0

    deinit {
        pingLoop?.cancel()
        receiveLoop?.cancel()
        hidDispatcher.reset()
        smoothCancelWebSocketAsync(task, delegate: taskDelegate)
    }

    func connect(request: URLRequest) {
        disconnect()
        generation &+= 1
        let gen = generation

        let ws = PebbleWebSocketSession.shared.webSocketTask(with: request)
        ws.maximumMessageSize = 8 * 1024 * 1024
        let del = PebbleWebSocketTaskDelegate(
            onOpen: { [weak self] in
                Task { @MainActor [weak self] in
                    guard let self, self.generation == gen, self.task === ws else { return }
                    self.connected = true
                    self.onConnectedChanged?(true)
                    self.startPingLoop(gen: gen)
                }
            },
            onClose: { [weak self] _, _ in
                Task { @MainActor [weak self] in
                    guard let self, self.generation == gen, self.task === ws else { return }
                    if self.connected {
                        self.connected = false
                        self.onConnectedChanged?(false)
                    }
                }
            }
        )
        ws.delegate = del
        taskDelegate = del
        task = ws
        hidDispatcher.setSink { [weak ws] text in
            ws?.send(.string(text)) { _ in }
        }
        ws.resume()

        receiveLoop = Task.detached(priority: .userInitiated) { [weak self, ws] in
            var lastInputAckHopUptime: TimeInterval = 0
            while !Task.isCancelled {
                do {
                    let message = try await ws.receive()
                    if Task.isCancelled { break }
                    let rawData: Data?
                    var isFastInputAck = false
                    switch message {
                    case .string(let text):
                        if text.contains("\"input_ack\"") {
                            let now = ProcessInfo.processInfo.systemUptime
                            if now - lastInputAckHopUptime < 1.0 {
                                isFastInputAck = true
                            } else {
                                lastInputAckHopUptime = now
                            }
                        } else if let pong = Self.parsePongFieldsFast(text) {
                            let now = ProcessInfo.processInfo.systemUptime
                            await self?.handleIncomingPongFast(seq: pong.seq, clientTs: pong.clientTs, nowUptime: now, generation: gen)
                            continue
                        } else if let shape = Self.parseCursorShapeFast(text) {
                            await self?.handleIncomingCursorShapeFast(shape, generation: gen)
                            continue
                        }
                        rawData = isFastInputAck ? nil : text.data(using: .utf8)
                    case .data(let data):
                        rawData = data
                    @unknown default:
                        rawData = nil
                    }
                    if let data = rawData,
                       let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] {
                        await self?.handleIncomingJSON(obj, generation: gen)
                    }
                } catch {
                    let msg = error.localizedDescription
                    await MainActor.run { [weak self] in
                        guard let self, self.generation == gen, self.task === ws else { return }
                        if self.connected {
                            self.connected = false
                            self.onConnectedChanged?(false)
                        }
                        self.onDisconnect?(msg)
                    }
                    break
                }
            }
        }
    }

    func disconnect() {
        generation &+= 1
        if connected {
            connected = false
            onConnectedChanged?(false)
        }
        pingLoop?.cancel()
        pingLoop = nil
        receiveLoop?.cancel()
        receiveLoop = nil
        let wsToCancel = task
        let delToRelease = taskDelegate
        task = nil
        taskDelegate = nil
        hidDispatcher.reset()
        pingTracker.reset()
        smoothCancelWebSocketAsync(wsToCancel, delegate: delToRelease)
    }

    func sendInput(_ payload: [String: Any]) {
        guard connected, task != nil, !viewOnly else { return }
        hidDispatcher.submitInput(payload)
    }

    func sendControl(_ payload: [String: Any]) {
        guard connected, let ws = task else { return }
        guard let data = try? JSONSerialization.data(withJSONObject: payload),
              let text = String(data: data, encoding: .utf8) else { return }
        ws.send(.string(text)) { _ in }
    }

    func sendMouseMove(x: Double, y: Double) {
        sendInput(["type": "mouse_move", "x": x, "y": y])
    }

    func sendMouseDown(x: Double, y: Double, button: String = "left") {
        sendInput(["type": "mouse_down", "x": x, "y": y, "button": button])
    }

    func sendMouseUp(x: Double, y: Double, button: String = "left") {
        sendInput(["type": "mouse_up", "x": x, "y": y, "button": button])
    }

    func sendClick(x: Double, y: Double, button: String = "left", double: Bool = false) {
        sendInput(["type": double ? "double_click" : "click", "x": x, "y": y, "button": button])
    }

    func sendScroll(x: Double, y: Double, dx: Int, dy: Int) {
        sendInput(["type": "scroll", "x": x, "y": y, "dx": dx, "dy": dy])
    }

    func sendKey(key: String, modifiers: [String] = []) {
        var payload: [String: Any] = ["type": "key", "key": key]
        if !modifiers.isEmpty { payload["modifiers"] = modifiers }
        sendInput(payload)
    }

    func sendKeyDown(key: String, modifiers: [String] = []) {
        var payload: [String: Any] = ["type": "key_down", "key": key]
        if !modifiers.isEmpty { payload["modifiers"] = modifiers }
        sendInput(payload)
    }

    func sendKeyUp(key: String, modifiers: [String] = []) {
        var payload: [String: Any] = ["type": "key_up", "key": key]
        if !modifiers.isEmpty { payload["modifiers"] = modifiers }
        sendInput(payload)
    }

    func sendTypeText(_ text: String) {
        guard !text.isEmpty else { return }
        sendInput(["type": "type", "text": text])
    }

    func sendPaste(_ text: String) {
        guard !text.isEmpty else { return }
        sendInput(["type": "paste", "text": text])
    }

    func sendSwitchDisplay(_ displayId: Int) {
        guard connected, let ws = task else { return }
        ws.send(.string("{\"type\":\"switch_display\",\"displayId\":\(displayId)}")) { _ in }
    }

    func sendSetCurtain(_ enabled: Bool) {
        guard connected, let ws = task else { return }
        ws.send(.string(enabled ? "{\"type\":\"set_curtain\",\"enabled\":true}" : "{\"type\":\"set_curtain\",\"enabled\":false}")) { _ in }
    }

    func sendSetViewOnly(_ enabled: Bool) {
        guard connected, let ws = task else { return }
        ws.send(.string(enabled ? "{\"type\":\"set_view_only\",\"enabled\":true}" : "{\"type\":\"set_view_only\",\"enabled\":false}")) { _ in }
    }

    func sendUnlock(password: String) {
        sendControl(["type": "unlock", "password": password])
    }

    private func startPingLoop(gen: Int) {
        pingLoop?.cancel()
        pingLoop = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 2_000_000_000)
                guard let self, !Task.isCancelled, self.generation == gen, self.connected else { break }
                self.pingSeq &+= 1
                let seq = self.pingSeq
                let now = ProcessInfo.processInfo.systemUptime
                self.pingTracker.recordSent(seq: seq, now: now)
                let clientTs = Int64(Date().timeIntervalSince1970 * 1000.0)
                self.task?.send(.string("{\"type\":\"ping\",\"seq\":\(seq),\"clientTs\":\(clientTs)}")) { _ in }
            }
        }
    }

    private nonisolated static let seqKeyUTF8: [UInt8] = Array("\"seq\"".utf8)
    private nonisolated static let clientTsKeyUTF8: [UInt8] = Array("\"clientTs\"".utf8)
    private nonisolated static let shapeKeyUTF8: [UInt8] = Array("\"shape\"".utf8)

    private nonisolated static func findUTF8Needle(_ needle: [UInt8], in buf: UnsafeBufferPointer<UInt8>) -> Int? {
        let n = buf.count
        let m = needle.count
        guard m > 0, m <= n else { return nil }
        let first = needle[0]
        var i = 0
        let limit = n - m
        while i <= limit {
            if buf[i] == first {
                var matched = true
                var j = 1
                while j < m {
                    if buf[i + j] != needle[j] {
                        matched = false
                        break
                    }
                    j += 1
                }
                if matched { return i }
            }
            i += 1
        }
        return nil
    }

    private nonisolated static func parseUInt64After(_ key: [UInt8], in buf: UnsafeBufferPointer<UInt8>) -> UInt64? {
        guard let idx = findUTF8Needle(key, in: buf) else { return nil }
        let n = buf.count
        var p = idx + key.count
        while p < n && (buf[p] == 32 || buf[p] == 9 || buf[p] == 58) { p += 1 }
        guard p < n, buf[p] >= 48 && buf[p] <= 57 else { return nil }
        var val: UInt64 = 0
        while p < n && buf[p] >= 48 && buf[p] <= 57 {
            val = val &* 10 &+ UInt64(buf[p] - 48)
            p += 1
        }
        return val
    }

    /// Zero-copy, zero-JSONSerialization fast parser for periodic `{"type":"pong","seq":...,"clientTs":...}`
    /// control messages on the background receive loop (scans contiguous UTF-8 storage directly).
    private nonisolated static func parsePongFieldsFast(_ text: String) -> (seq: UInt64?, clientTs: Int64?)? {
        guard text.contains("\"pong\"") else { return nil }
        var mutableText = text
        return mutableText.withUTF8 { buf in
            guard buf.count >= 15 else { return nil }
            let seq = parseUInt64After(seqKeyUTF8, in: buf)
            let clientTsRaw = parseUInt64After(clientTsKeyUTF8, in: buf)
            let clientTs = clientTsRaw.map { Int64(bitPattern: $0) }
            guard seq != nil || clientTs != nil else { return nil }
            return (seq, clientTs)
        }
    }

    /// Zero-JSONSerialization fast parser for high-frequency `{"type":"cursor_shape","shape":"..."}`
    /// messages on the background receive loop.
    private nonisolated static func parseCursorShapeFast(_ text: String) -> DesktopCursorShape? {
        guard text.contains("\"cursor_shape\"") else { return nil }
        var mutableText = text
        let rawShape: String? = mutableText.withUTF8 { buf in
            guard let idx = findUTF8Needle(shapeKeyUTF8, in: buf) else { return nil }
            let n = buf.count
            var p = idx + shapeKeyUTF8.count
            while p < n && (buf[p] == 32 || buf[p] == 9 || buf[p] == 58) { p += 1 }
            guard p < n, buf[p] == 34 else { return nil } // '"'
            p += 1
            let start = p
            while p < n && buf[p] != 34 {
                if buf[p] == 92 { return nil } // '\\' escape -> fall back
                p += 1
            }
            guard p < n, p > start else { return nil }
            return String(decoding: buf[start..<p], as: UTF8.self)
        }
        guard let rawShape else { return nil }
        return DesktopCursorShape(rawValue: rawShape) ?? .arrow
    }

    private func handleIncomingCursorShapeFast(_ shape: DesktopCursorShape, generation gen: Int) {
        guard self.generation == gen else { return }
        if shape != remoteCursorShape {
            remoteCursorShape = shape
            onCursorShapeChanged?(shape)
        }
    }

    private func handleIncomingPongFast(seq: UInt64?, clientTs: Int64?, nowUptime: TimeInterval, generation gen: Int) {
        guard self.generation == gen else { return }
        if let seq, let rtt = pingTracker.recordPong(seq: seq, now: nowUptime) {
            rttMs = rtt
            onRTTChanged?(rtt)
        } else if let clientTs {
            let nowMs = Int64(Date().timeIntervalSince1970 * 1000.0)
            let rtt = max(0, Int(nowMs - clientTs))
            rttMs = rtt
            onRTTChanged?(rtt)
        }
    }

    private func handleIncomingJSON(_ obj: [String: Any], generation gen: Int) {
        guard self.generation == gen else { return }
        guard let type = obj["type"] as? String else { return }

        switch type {
        case "pong":
            let now = ProcessInfo.processInfo.systemUptime
            if let seqNum = (obj["seq"] as? NSNumber)?.uint64Value,
               let rtt = pingTracker.recordPong(seq: seqNum, now: now) {
                rttMs = rtt
                onRTTChanged?(rtt)
            } else if let clientTs = (obj["clientTs"] as? NSNumber)?.int64Value {
                let nowMs = Int64(Date().timeIntervalSince1970 * 1000.0)
                let rtt = max(0, Int(nowMs - clientTs))
                rttMs = rtt
                onRTTChanged?(rtt)
            }

        case "input_ack":
            if let clientTs = (obj["clientTs"] as? NSNumber)?.int64Value {
                let nowMs = Int64(Date().timeIntervalSince1970 * 1000.0)
                lastAckRoundTripMs = max(0, Int(nowMs - clientTs))
            }

        case "cursor_shape":
            if let shapeRaw = obj["shape"] as? String {
                let parsed = DesktopCursorShape(rawValue: shapeRaw) ?? .arrow
                if parsed != remoteCursorShape {
                    remoteCursorShape = parsed
                    onCursorShapeChanged?(parsed)
                }
            }

        case "displays":
            let activeId = (obj["activeDisplayId"] as? NSNumber)?.intValue ?? activeDisplayId
            if let rawList = obj["displays"] as? [[String: Any]] {
                let parsed: [DesktopDisplayInfo] = rawList.compactMap { item in
                    let id = (item["id"] as? NSNumber)?.intValue ?? 0
                    let name = (item["name"] as? String) ?? "Display \(id + 1)"
                    let width = (item["width"] as? NSNumber)?.intValue ?? 0
                    let height = (item["height"] as? NSNumber)?.intValue ?? 0
                    let isPrimary = (item["isPrimary"] as? Bool) ?? (item["isMain"] as? Bool) ?? (id == 0)
                    return DesktopDisplayInfo(id: id, name: name, width: width, height: height, isPrimary: isPrimary)
                }
                if parsed != displays || activeId != activeDisplayId {
                    displays = parsed
                    activeDisplayId = activeId
                    onDisplaysChanged?(parsed, activeId)
                }
            }

        case "curtain_state":
            if let enabled = obj["enabled"] as? Bool, enabled != curtainEnabled {
                curtainEnabled = enabled
                onCurtainChanged?(enabled)
            }

        case "view_only":
            if let enabled = obj["enabled"] as? Bool, enabled != viewOnly {
                viewOnly = enabled
                onViewOnlyChanged?(enabled)
            }

        case "platform", "hello":
            if let os = (obj["platform"] as? String) ?? (obj["os"] as? String), !os.isEmpty, os != remotePlatform {
                remotePlatform = os
                onRemotePlatformChanged?(os)
            }

        case "screen_state":
            let locked = (obj["locked"] as? Bool) ?? false
            let sleeping = (obj["sleeping"] as? Bool) ?? false
            let next = PebbleDesktopScreenState(locked: locked, sleeping: sleeping)
            if next != screenState {
                screenState = next
                onScreenStateChanged?(next)
            }

        case "clipboard":
            if let text = obj["text"] as? String {
                onClipboardText?(text)
            }

        default:
            break
        }
    }
}

// MARK: - SmoothDesktopSession (Zero-Stutter Drop-In Replacement for PebbleDesktopSession)

@MainActor
final class SmoothDesktopSession: ObservableObject {
    // Public Published State (strictly discrete or 1 Hz throttled — NEVER mutated per frame!)
    @Published var state: DesktopSessionState = .idle
    @Published var isConnected: Bool = false
    @Published var tier: DesktopSessionTier = SmoothDesktopSession.preferredInitialTier
    @Published var codecLabel: String = SmoothDesktopSession.label(for: SmoothDesktopSession.preferredInitialTier)
    @Published var fps: Double = 0
    @Published var effectiveFPS: Double = 0
    @Published var liveBitrateKbps: Int = 0
    @Published var rttMs: Int? = nil
    @Published var videoWidth: Int = 0
    @Published var videoHeight: Int = 0
    @Published var frameDropCount: UInt64 = 0
    @Published var pliCount: UInt64 = 0
    @Published var lastFreezeMs: Int = 0
    @Published var errorMessage: String? = nil

    // Still image (JPEG fallback) & instant progressive preview
    @Published var stillImage: PebblePlatformImage? = nil
    @Published var previewImage: PebblePlatformImage? = nil
    @Published var hasLiveVideoFrame: Bool = false

    // Interactive Controls & Display State
    @Published var pointerMode: DesktopPointerMode = .directTouch
    @Published var viewport: DesktopViewportState = DesktopViewportState()
    @Published var virtualCursor: DesktopVirtualCursorState = DesktopVirtualCursorState()
    @Published var stickyModifiers: DesktopStickyModifiers = DesktopStickyModifiers()
    @Published var keyRemapMode: DesktopKeyRemapMode = .auto
    @Published var preset: DesktopQualityPreset = .auto
    @Published var viewOnly: Bool = false
    @Published var audioEnabled: Bool = false
    @Published var curtainEnabled: Bool = false
    @Published var remotePlatform: String = ""
    @Published var remoteCursorShape: DesktopCursorShape = .arrow
    @Published var displays: [DesktopDisplayInfo] = []
    @Published var activeDisplayId: Int = 0
    @Published var screenState: PebbleDesktopScreenState = PebbleDesktopScreenState()
    @Published var tapRipples: [DesktopTapRipple] = []

    /// Persistent hardware display layer owned by the session (never recreated on SwiftUI redraws).
    let displayLayer: AVSampleBufferDisplayLayer = {
        let layer = AVSampleBufferDisplayLayer()
        layer.videoGravity = .resizeAspect
        return layer
    }()

    let controlClient = SmoothDesktopControlClient()
    let audioClient = DesktopAudioClient()

    private let decoderWorker: SmoothVideoDecoderWorker
    private let networkPathMonitor = DesktopNetworkPathMonitor.shared
    private let stillCoalescer = LatestStillJPEGCoalescer()
    private var config: PebbleDesktopConnectionConfig?
    private var activeCacheKey: String = ""
    private var generation: Int = 0

    // Video WebSocket
    private var videoTask: URLSessionWebSocketTask?
    private var videoDelegate: PebbleWebSocketTaskDelegate?
    private var videoReceiveLoop: Task<Void, Never>?
    private var videoPingLoop: Task<Void, Never>?
    private var firstFrameTimeoutTask: Task<Void, Never>?
    private var pollingTask: Task<Void, Never>?
    private var telemetryTask: Task<Void, Never>?
    private var reconnectTask: Task<Void, Never>?
    private var reconnectAttempt: Int = 0

    // JPEG still fallback stats (only used when on v2-jpeg or degraded-polling)
    private var jpegWindowFrames: Int = 0
    private var jpegWindowBytes: Int64 = 0
    private var jpegWindowStartAt: TimeInterval = ProcessInfo.processInfo.systemUptime

    var remoteAspect: CGFloat {
        if videoWidth > 0 && videoHeight > 0 {
            return CGFloat(videoWidth) / CGFloat(videoHeight)
        }
        if let active = displays.first(where: { $0.id == activeDisplayId }) ?? displays.first,
           active.width > 0, active.height > 0 {
            return CGFloat(active.width) / CGFloat(active.height)
        }
        return 16.0 / 9.0
    }

    init() {
        DesktopStreamPrewarmer.prewarm()
        self.decoderWorker = SmoothVideoDecoderWorker(displayLayer: displayLayer)
        bindDecoderCallbacks()
        bindControlCallbacks()
    }

    deinit {
        videoReceiveLoop?.cancel()
        videoPingLoop?.cancel()
        firstFrameTimeoutTask?.cancel()
        pollingTask?.cancel()
        telemetryTask?.cancel()
        reconnectTask?.cancel()
        smoothCancelWebSocketAsync(videoTask, delegate: videoDelegate)
    }

    // MARK: - Preview Cache Seeding (Millisecond First Paint)

    func seedPreviewImageData(_ data: Data, forKey key: String) {
        SmoothDesktopPreviewCache.shared.store(imageData: data, forKey: key)
        if key == activeCacheKey, !hasLiveVideoFrame,
           let img = pebbleDecodePlatformImageSync(from: data) {
            previewImage = img
        }
    }

    // MARK: - Session Lifecycle

    func connect(config: PebbleDesktopConnectionConfig) {
        disconnectInternal(resetState: false)
        generation &+= 1
        let gen = generation
        self.config = config
        self.preset = config.preset
        self.viewOnly = config.viewOnly
        self.reconnectAttempt = 0
        self.errorMessage = nil
        self.hasLiveVideoFrame = false
        self.stillImage = nil

        // Load instant cached preview from memory immediately; fall back to async disk I/O
        // off the MainActor so connect() never stalls the UI thread.
        let cacheKey = "\(config.hostURL.absoluteString)|\(config.target ?? "local")"
        self.activeCacheKey = cacheKey
        if let memPreview = SmoothDesktopPreviewCache.shared.loadMemory(forKey: cacheKey) {
            self.previewImage = memPreview
        } else {
            self.previewImage = nil
            SmoothDesktopPreviewCache.shared.loadAsync(forKey: cacheKey) { [weak self] diskPreview in
                guard let diskPreview else { return }
                Task { @MainActor [weak self] in
                    guard let self, self.generation == gen, !self.hasLiveVideoFrame, self.previewImage == nil else {
                        return
                    }
                    self.previewImage = diskPreview
                }
            }
        }

        DesktopStreamPrewarmer.prewarm()
        let initialTier = Self.preferredInitialTier
        self.tier = initialTier
        self.codecLabel = Self.label(for: initialTier)
        self.state = .connecting(tier: initialTier)
        self.isConnected = false

        openControlSocket(config: config)
        openVideoTier(initialTier, config: config, generation: gen)
        startTelemetryLoop(generation: gen)
    }

    func disconnect() {
        disconnectInternal(resetState: true)
    }

    private func disconnectInternal(resetState: Bool) {
        generation &+= 1
        videoReceiveLoop?.cancel()
        videoReceiveLoop = nil
        videoPingLoop?.cancel()
        videoPingLoop = nil
        firstFrameTimeoutTask?.cancel()
        firstFrameTimeoutTask = nil
        pollingTask?.cancel()
        pollingTask = nil
        telemetryTask?.cancel()
        telemetryTask = nil
        reconnectTask?.cancel()
        reconnectTask = nil

        let wsToCancel = videoTask
        let delToRelease = videoDelegate
        videoTask = nil
        videoDelegate = nil
        smoothCancelWebSocketAsync(wsToCancel, delegate: delToRelease)

        controlClient.disconnect()
        stillCoalescer.reset()
        if audioEnabled {
            audioClient.stop()
            audioEnabled = false
        }
        decoderWorker.reset(removeImage: resetState)

        if resetState {
            state = .idle
            isConnected = false
            hasLiveVideoFrame = false
            stillImage = nil
            fps = 0
            effectiveFPS = 0
            liveBitrateKbps = 0
            rttMs = nil
            frameDropCount = 0
            pliCount = 0
            lastFreezeMs = 0
            errorMessage = nil
        }
    }

    // MARK: - Controls & Actions

    func setPreset(_ next: DesktopQualityPreset) {
        guard preset != next else { return }
        preset = next
        let dims = resolvedMaxDimensions(for: next, config: config)
        let profileJSON = DesktopQoSMessageEncoder.encodeProfileChange(
            preset: next,
            maxWidth: dims.width,
            maxHeight: dims.height
        )
        sendVideoRawString(profileJSON)
        sendVideoRawString(DesktopQoSMessageEncoder.encodeKeyframeRequest())
    }

    func setViewOnly(_ enabled: Bool) {
        viewOnly = enabled
        controlClient.viewOnly = enabled
        controlClient.sendSetViewOnly(enabled)
    }

    func setCurtainEnabled(_ enabled: Bool) {
        curtainEnabled = enabled
        controlClient.sendSetCurtain(enabled)
    }

    func setAudioEnabled(_ enabled: Bool) {
        audioEnabled = enabled
        guard let config else { return }
        if enabled {
            if let req = buildWebSocketRequest(baseURL: config.hostURL, path: config.audioPath, queryItems: baseQueryItems(config: config), token: config.token) {
                audioClient.start(request: req)
            }
        } else {
            audioClient.stop()
        }
    }

    func switchDisplay(_ displayId: Int) {
        activeDisplayId = displayId
        controlClient.sendSwitchDisplay(displayId)
        sendVideoRawString(DesktopQoSMessageEncoder.encodeKeyframeRequest())
    }

    func refreshStream() {
        sendVideoRawString(DesktopQoSMessageEncoder.encodeKeyframeRequest())
    }

    func resetZoom() {
        viewport = DesktopViewportState()
    }

    func applyZoom(scale: CGFloat, offset: CGSize) {
        let clamped = min(max(scale, 1.0), 4.0)
        viewport = DesktopViewportState(
            scale: clamped,
            offset: clamped <= 1.01 ? .zero : offset
        )
    }

    func triggerTapRipple(at normalized: CGPoint, isRightClick: Bool = false) {
        let ripple = DesktopTapRipple(point: normalized, isRightClick: isRightClick)
        tapRipples.append(ripple)
        if tapRipples.count > 6 {
            tapRipples.removeFirst(tapRipples.count - 6)
        }
        let id = ripple.id
        Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: 450_000_000)
            self?.tapRipples.removeAll { $0.id == id }
        }
    }

    // MARK: - HID Input Forwarding (Zero-Delay .userInteractive Dispatcher)

    func sendMouseMove(x: Double, y: Double) {
        controlClient.sendMouseMove(x: x, y: y)
    }

    func sendMouseDown(x: Double, y: Double, button: String = "left") {
        controlClient.sendMouseDown(x: x, y: y, button: button)
    }

    func sendMouseUp(x: Double, y: Double, button: String = "left") {
        controlClient.sendMouseUp(x: x, y: y, button: button)
    }

    func sendClick(x: Double, y: Double, button: String = "left", double: Bool = false) {
        controlClient.sendClick(x: x, y: y, button: button, double: double)
    }

    func sendScroll(x: Double, y: Double, dx: Int, dy: Int) {
        controlClient.sendScroll(x: x, y: y, dx: dx, dy: dy)
    }

    func sendKey(key: String, modifiers: [String] = []) {
        let combined = Array(Set(modifiers + stickyModifiers.activeList))
        var payload: [String: Any] = ["type": "key", "key": key]
        if !combined.isEmpty { payload["modifiers"] = combined }
        #if os(macOS)
        let isMacClient = true
        #else
        let isMacClient = false
        #endif
        let translated = DesktopShortcutMapper.translate(payload, clientIsMac: isMacClient, remotePlatform: remotePlatform, mode: keyRemapMode)
        controlClient.sendInput(translated)
        if !stickyModifiers.isEmpty {
            stickyModifiers.clear()
        }
    }

    func sendKeyDown(key: String, modifiers: [String] = []) {
        var payload: [String: Any] = ["type": "key_down", "key": key]
        if !modifiers.isEmpty { payload["modifiers"] = modifiers }
        #if os(macOS)
        let isMacClient = true
        #else
        let isMacClient = false
        #endif
        let translated = DesktopShortcutMapper.translate(payload, clientIsMac: isMacClient, remotePlatform: remotePlatform, mode: keyRemapMode)
        controlClient.sendInput(translated)
    }

    func sendKeyUp(key: String, modifiers: [String] = []) {
        var payload: [String: Any] = ["type": "key_up", "key": key]
        if !modifiers.isEmpty { payload["modifiers"] = modifiers }
        #if os(macOS)
        let isMacClient = true
        #else
        let isMacClient = false
        #endif
        let translated = DesktopShortcutMapper.translate(payload, clientIsMac: isMacClient, remotePlatform: remotePlatform, mode: keyRemapMode)
        controlClient.sendInput(translated)
    }

    func sendTypeText(_ text: String) {
        controlClient.sendTypeText(text)
    }

    func sendPaste(_ text: String) {
        controlClient.sendPaste(text)
    }

    func sendUnlock(password: String) {
        controlClient.sendUnlock(password: password)
    }

    // MARK: - Video Stream Management (NO Destructive 1500ms Idle Downgrade!)

    private func openControlSocket(config: PebbleDesktopConnectionConfig) {
        guard let req = buildWebSocketRequest(
            baseURL: config.hostURL,
            path: config.controlPath,
            queryItems: baseQueryItems(config: config),
            token: config.token
        ) else { return }
        controlClient.viewOnly = config.viewOnly
        controlClient.connect(request: req)
    }

    private func openVideoTier(_ nextTier: DesktopSessionTier, config: PebbleDesktopConnectionConfig, generation gen: Int) {
        guard self.generation == gen else { return }

        videoReceiveLoop?.cancel()
        videoReceiveLoop = nil
        videoPingLoop?.cancel()
        videoPingLoop = nil
        firstFrameTimeoutTask?.cancel()
        firstFrameTimeoutTask = nil
        pollingTask?.cancel()
        pollingTask = nil

        let prevWS = videoTask
        let prevDel = videoDelegate
        videoTask = nil
        videoDelegate = nil
        smoothCancelWebSocketAsync(prevWS, delegate: prevDel)

        tier = nextTier
        codecLabel = Self.label(for: nextTier)
        if !isConnected {
            state = .connecting(tier: nextTier)
        }

        if nextTier == .degradedPolling {
            startDegradedPolling(config: config, generation: gen)
            return
        }

        decoderWorker.reset(removeImage: false)
        stillCoalescer.reset()

        let codecName: String
        switch nextTier {
        case .v2HEVC:
            codecName = "hevc"
        case .v2H264:
            codecName = "h264"
        case .v2JPEG:
            codecName = "jpeg"
        case .degradedPolling:
            codecName = "jpeg"
        }

        let netState = networkPathMonitor.state
        let dims = resolvedMaxDimensions(for: preset, config: config, networkState: netState)
        guard var request = DesktopVideoStreamURLBuilder.buildURLRequest(
            baseURL: config.hostURL.absoluteString,
            path: config.videoPath,
            target: config.target ?? "",
            token: config.token,
            bearerToken: config.token,
            codec: codecName,
            preset: preset.rawValue,
            maxWidth: dims.width,
            maxHeight: dims.height,
            isCellular: netState.isCellular,
            viewOnly: config.viewOnly
        ) else {
            errorMessage = "Invalid desktop stream URL"
            state = .failed(message: "Invalid desktop stream URL")
            return
        }
        request.timeoutInterval = netState.scaledTimeout(15.0)

        let ws = PebbleWebSocketSession.shared.webSocketTask(with: request)
        ws.maximumMessageSize = 16 * 1024 * 1024
        let del = PebbleWebSocketTaskDelegate(
            onOpen: { [weak self] in
                Task { @MainActor [weak self] in
                    guard let self, self.generation == gen, self.videoTask === ws else { return }
                    self.startVideoKeepalivePing(ws: ws, generation: gen)
                    self.armFirstFrameTimeout(for: nextTier, config: config, generation: gen)
                }
            },
            onClose: { [weak self] _, _ in
                Task { @MainActor [weak self] in
                    guard let self, self.generation == gen, self.videoTask === ws else { return }
                    self.scheduleVideoReconnect(config: config, generation: gen, reason: "Video socket closed")
                }
            }
        )
        ws.delegate = del
        videoDelegate = del
        videoTask = ws
        ws.resume()

        // Detached receive loop: decodes binary video packets strictly off the main thread!
        let worker = decoderWorker
        let coalescer = stillCoalescer
        let isJPEGTier = (nextTier == .v2JPEG)
        let capturedCacheKey = activeCacheKey
        videoReceiveLoop = Task.detached(priority: .userInitiated) { [weak self, ws] in
            var lastRawCodecConfig: Data?
            var lastRawCodecType: DesktopV2Codec?
            while !Task.isCancelled {
                do {
                    let message = try await ws.receive()
                    if Task.isCancelled { break }
                    switch message {
                    case .data(let data):
                        if let packet = try? DesktopV2Packet.parse(data) {
                            switch packet.header.msgType {
                            case .codecConfig:
                                if lastRawCodecType == packet.header.codec && lastRawCodecConfig == packet.payload {
                                    break
                                }
                                if let cfg = try? DesktopV2CodecConfig.parse(packet.payload, codec: packet.header.codec) {
                                    lastRawCodecType = packet.header.codec
                                    lastRawCodecConfig = packet.payload
                                    worker.handleCodecConfig(cfg)
                                }
                            case .videoFrame:
                                let hdr = packet.header
                                let payload = packet.payload
                                if hdr.codec == .jpeg || isJPEGTier {
                                    let bytes = Int64(payload.count)
                                    coalescer.submit(payload) { [weak self] img in
                                        if !capturedCacheKey.isEmpty {
                                            SmoothDesktopPreviewCache.shared.store(image: img, imageData: payload, forKey: capturedCacheKey)
                                        }
                                        Task { @MainActor [weak self] in
                                            guard let self, self.generation == gen else { return }
                                            self.stillImage = img
                                            self.jpegWindowFrames += 1
                                            self.jpegWindowBytes += bytes
                                            if !self.isConnected {
                                                self.firstFrameTimeoutTask?.cancel()
                                                self.firstFrameTimeoutTask = nil
                                                self.isConnected = true
                                                self.hasLiveVideoFrame = true
                                                self.state = .streaming(tier: self.tier)
                                                self.reconnectAttempt = 0
                                                self.errorMessage = nil
                                            }
                                        }
                                    }
                                } else {
                                    worker.enqueueVideoFrame(hdr, payload: payload)
                                }
                            default:
                                break
                            }
                        }
                    case .string(let text):
                        if text.contains("\"error\""),
                           let data = text.data(using: .utf8),
                           let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                           let msgType = obj["type"] as? String,
                           msgType == "error",
                           let detail = obj["error"] as? String {
                            await MainActor.run { [weak self] in
                                guard let self, self.generation == gen else { return }
                                self.errorMessage = detail
                            }
                        }
                    @unknown default:
                        break
                    }
                } catch {
                    if Task.isCancelled { break }
                    let msg = error.localizedDescription
                    await MainActor.run { [weak self] in
                        guard let self, self.generation == gen, self.videoTask === ws else { return }
                        self.scheduleVideoReconnect(config: config, generation: gen, reason: msg)
                    }
                    break
                }
            }
        }
    }

    /// Keepalive ping every 6 seconds to detect actually dead sockets WITHOUT ever
    /// misclassifying a static macOS desktop (0 FPS during idle) as a decode stall!
    private func startVideoKeepalivePing(ws: URLSessionWebSocketTask, generation gen: Int) {
        videoPingLoop?.cancel()
        videoPingLoop = Task { [weak self, weak ws] in
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 6_000_000_000)
                guard let self, let ws, !Task.isCancelled, self.generation == gen, self.videoTask === ws else { break }
                let pongReceived = await withCheckedContinuation { (continuation: CheckedContinuation<Bool, Never>) in
                    var resumed = false
                    let lock = NSLock()
                    func finish(_ ok: Bool) {
                        lock.lock()
                        defer { lock.unlock() }
                        guard !resumed else { return }
                        resumed = true
                        continuation.resume(returning: ok)
                    }
                    ws.sendPing { error in
                        finish(error == nil)
                    }
                    DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + 10.0) {
                        finish(false)
                    }
                }
                guard !Task.isCancelled, self.generation == gen, self.videoTask === ws else { break }
                if !pongReceived, let cfg = self.config {
                    self.scheduleVideoReconnect(config: cfg, generation: gen, reason: "Video socket keepalive timeout")
                    break
                }
            }
        }
    }

    /// Only downgrades codec tier if the initial first frame fails to arrive within 5.0 seconds.
    /// Once streaming, a healthy HEVC/H.264 stream is NEVER downgraded on idle frame gaps.
    private func armFirstFrameTimeout(for activeTier: DesktopSessionTier, config: PebbleDesktopConnectionConfig, generation gen: Int) {
        firstFrameTimeoutTask?.cancel()
        let timeoutSec = networkPathMonitor.state.scaledTimeout(5.0)
        firstFrameTimeoutTask = Task { [weak self] in
            try? await Task.sleep(nanoseconds: UInt64(timeoutSec * 1_000_000_000))
            guard let self, !Task.isCancelled, self.generation == gen, !self.hasLiveVideoFrame else { return }
            if let fallback = Self.nextFallbackTier(after: activeTier) {
                self.openVideoTier(fallback, config: config, generation: gen)
            }
        }
    }

    private func scheduleVideoReconnect(config: PebbleDesktopConnectionConfig, generation gen: Int, reason: String) {
        guard self.generation == gen else { return }
        videoReceiveLoop?.cancel()
        videoReceiveLoop = nil
        videoPingLoop?.cancel()
        videoPingLoop = nil
        firstFrameTimeoutTask?.cancel()
        firstFrameTimeoutTask = nil

        reconnectAttempt += 1
        state = .reconnecting(tier: tier, attempt: reconnectAttempt)
        if !reason.isEmpty {
            errorMessage = reason
        }
        let delayNs = UInt64(min(5.0, 0.5 * pow(1.6, Double(min(reconnectAttempt, 6)))) * 1_000_000_000)
        reconnectTask?.cancel()
        reconnectTask = Task { [weak self] in
            try? await Task.sleep(nanoseconds: delayNs)
            guard let self, !Task.isCancelled, self.generation == gen else { return }
            self.openVideoTier(self.tier == .degradedPolling ? Self.preferredInitialTier : self.tier, config: config, generation: gen)
        }
    }

    private func startDegradedPolling(config: PebbleDesktopConnectionConfig, generation gen: Int) {
        pollingTask?.cancel()
        stillCoalescer.reset()
        let coalescer = stillCoalescer
        let capturedCacheKey = activeCacheKey
        pollingTask = Task { [weak self] in
            while !Task.isCancelled {
                guard let self, self.generation == gen else { break }
                if let url = self.buildHTTPURL(baseURL: config.hostURL, path: config.stillSnapshotPath, queryItems: self.baseQueryItems(config: config)) {
                    var req = URLRequest(url: url)
                    req.timeoutInterval = 4.0
                    if let token = config.token, !token.isEmpty {
                        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
                    }
                    if let (data, resp) = try? await PebbleWebSocketSession.probe.data(for: req),
                       let http = resp as? HTTPURLResponse,
                       (200...299).contains(http.statusCode),
                       !data.isEmpty {
                        let bytes = Int64(data.count)
                        coalescer.submit(data) { [weak self] img in
                            if !capturedCacheKey.isEmpty {
                                SmoothDesktopPreviewCache.shared.store(image: img, imageData: data, forKey: capturedCacheKey)
                            }
                            Task { @MainActor [weak self] in
                                guard let self, self.generation == gen else { return }
                                self.stillImage = img
                                self.jpegWindowFrames += 1
                                self.jpegWindowBytes += bytes
                                if !self.isConnected {
                                    self.isConnected = true
                                    self.hasLiveVideoFrame = true
                                    self.state = .streaming(tier: self.tier)
                                    self.errorMessage = nil
                                }
                            }
                        }
                    }
                }
                try? await Task.sleep(nanoseconds: 500_000_000)
            }
        }
    }

    private func startTelemetryLoop(generation gen: Int) {
        telemetryTask?.cancel()
        telemetryTask = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 1_000_000_000)
                guard let self, !Task.isCancelled, self.generation == gen else { break }

                if self.tier == .v2JPEG || self.tier == .degradedPolling {
                    let now = ProcessInfo.processInfo.systemUptime
                    let elapsed = max(0.2, now - self.jpegWindowStartAt)
                    let nextFPS = Double(self.jpegWindowFrames) / elapsed
                    let nextKbps = Int((Double(self.jpegWindowBytes) * 8.0 / 1000.0) / elapsed)
                    self.jpegWindowFrames = 0
                    self.jpegWindowBytes = 0
                    self.jpegWindowStartAt = now
                    if abs(self.fps - nextFPS) >= 0.2 { self.fps = nextFPS }
                    if abs(self.effectiveFPS - nextFPS) >= 0.2 { self.effectiveFPS = nextFPS }
                    if self.liveBitrateKbps != nextKbps { self.liveBitrateKbps = nextKbps }

                    if self.tier == .v2JPEG, self.isConnected, self.videoTask != nil {
                        let qosJSON = DesktopQoSMessageEncoder.encodeQoSFeedback(
                            rttMs: self.rttMs ?? 0,
                            decodeMs: 0,
                            decodedFps: Int(nextFPS.rounded()),
                            droppedFrames: self.frameDropCount,
                            queueDepth: 0
                        )
                        self.sendVideoRawString(qosJSON)
                    }
                } else {
                    let snap = self.decoderWorker.snapshotTelemetry()
                    if abs(self.fps - snap.fps) >= 0.2 { self.fps = snap.fps }
                    if abs(self.effectiveFPS - snap.fps) >= 0.2 { self.effectiveFPS = snap.fps }
                    if self.liveBitrateKbps != snap.bitrateKbps { self.liveBitrateKbps = snap.bitrateKbps }
                    if self.frameDropCount != snap.droppedFrames { self.frameDropCount = snap.droppedFrames }
                    if self.pliCount != snap.pliRequests { self.pliCount = snap.pliRequests }
                    if snap.lastFreezeMs > 0 && self.lastFreezeMs != snap.lastFreezeMs {
                        self.lastFreezeMs = snap.lastFreezeMs
                    } else if snap.lastFreezeMs == 0 && self.lastFreezeMs != 0 {
                        self.lastFreezeMs = 0
                    }

                    if self.isConnected, self.videoTask != nil {
                        let qosJSON = DesktopQoSMessageEncoder.encodeQoSFeedback(
                            rttMs: self.rttMs ?? 0,
                            decodeMs: snap.decodeMs,
                            decodedFps: Int(snap.fps.rounded()),
                            droppedFrames: snap.droppedFrames,
                            queueDepth: snap.queueDepth
                        )
                        self.sendVideoRawString(qosJSON)
                    }
                }
            }
        }
    }

    // MARK: - Internal Bindings

    private func bindDecoderCallbacks() {
        decoderWorker.onFirstFrameRendered = { [weak self] width, height, codec in
            Task { @MainActor [weak self] in
                guard let self else { return }
                self.firstFrameTimeoutTask?.cancel()
                self.firstFrameTimeoutTask = nil
                self.reconnectAttempt = 0
                if width > 0, height > 0 {
                    if self.videoWidth != width { self.videoWidth = width }
                    if self.videoHeight != height { self.videoHeight = height }
                }
                let label: String = {
                    switch codec {
                    case .hevc: return "HEVC"
                    case .h264: return "H.264"
                    case .jpeg: return "JPEG"
                    }
                }()
                if self.codecLabel != label { self.codecLabel = label }
                if !self.hasLiveVideoFrame { self.hasLiveVideoFrame = true }
                if !self.isConnected { self.isConnected = true }
                if self.state != .streaming(tier: self.tier) { self.state = .streaming(tier: self.tier) }
                if self.errorMessage != nil { self.errorMessage = nil }
                self.capturePreviewSnapshotInBackground()
            }
        }

        decoderWorker.onDimensionsChanged = { [weak self] width, height in
            Task { @MainActor [weak self] in
                guard let self else { return }
                if width > 0, height > 0 {
                    if self.videoWidth != width { self.videoWidth = width }
                    if self.videoHeight != height { self.videoHeight = height }
                }
            }
        }

        decoderWorker.onRequestKeyframe = { [weak self] in
            Task { @MainActor [weak self] in
                self?.sendVideoRawString(DesktopQoSMessageEncoder.encodeKeyframeRequest())
            }
        }

        decoderWorker.onCodecDecodeFailureThreshold = { [weak self] failedCodec, _ in
            Task { @MainActor [weak self] in
                guard let self, let config = self.config else { return }
                let gen = self.generation
                let fallback: DesktopSessionTier? = {
                    switch failedCodec {
                    case .hevc: return .v2H264
                    case .h264: return .v2JPEG
                    case .jpeg: return .degradedPolling
                    }
                }()
                if let fallback {
                    self.openVideoTier(fallback, config: config, generation: gen)
                }
            }
        }
    }

    private func bindControlCallbacks() {
        controlClient.onRTTChanged = { [weak self] rtt in
            guard let self else { return }
            if self.rttMs != rtt { self.rttMs = rtt }
        }
        controlClient.onCursorShapeChanged = { [weak self] shape in
            guard let self else { return }
            if self.remoteCursorShape != shape { self.remoteCursorShape = shape }
        }
        controlClient.onDisplaysChanged = { [weak self] list, activeId in
            guard let self else { return }
            if self.displays != list { self.displays = list }
            if self.activeDisplayId != activeId { self.activeDisplayId = activeId }
        }
        controlClient.onCurtainChanged = { [weak self] enabled in
            guard let self else { return }
            if self.curtainEnabled != enabled { self.curtainEnabled = enabled }
        }
        controlClient.onViewOnlyChanged = { [weak self] enabled in
            guard let self else { return }
            if self.viewOnly != enabled { self.viewOnly = enabled }
        }
        controlClient.onRemotePlatformChanged = { [weak self] os in
            guard let self else { return }
            if self.remotePlatform != os { self.remotePlatform = os }
        }
        controlClient.onScreenStateChanged = { [weak self] next in
            guard let self else { return }
            if self.screenState != next { self.screenState = next }
        }
    }

    /// Captures a single low-priority JPEG thumbnail 2 seconds after connecting so the next session
    /// for this host has a fresh instant preview without touching the video stream.
    private func capturePreviewSnapshotInBackground() {
        guard let config, !activeCacheKey.isEmpty else { return }
        let cacheKey = activeCacheKey
        let gen = generation
        let url = buildHTTPURL(baseURL: config.hostURL, path: config.stillSnapshotPath, queryItems: baseQueryItems(config: config))
        let token = config.token
        Task.detached(priority: .background) { [weak self] in
            try? await Task.sleep(nanoseconds: 2_000_000_000)
            guard let url, !Task.isCancelled else { return }
            let stillActive = await MainActor.run { self?.generation == gen }
            guard stillActive else { return }
            var req = URLRequest(url: url)
            req.timeoutInterval = 4.0
            if let token, !token.isEmpty {
                req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
            }
            if let (data, resp) = try? await PebbleWebSocketSession.probe.data(for: req),
               let http = resp as? HTTPURLResponse,
               (200...299).contains(http.statusCode),
               !data.isEmpty {
                SmoothDesktopPreviewCache.shared.store(imageData: data, forKey: cacheKey)
            }
        }
    }

    // MARK: - Helpers

    private static var preferredInitialTier: DesktopSessionTier {
        platformSupportsHardwareHEVC() ? .v2HEVC : .v2H264
    }

    private func resolvedMaxDimensions(
        for preset: DesktopQualityPreset,
        config: PebbleDesktopConnectionConfig?,
        networkState: DesktopNetworkPathState? = nil
    ) -> (width: Int, height: Int) {
        let netState = networkState ?? networkPathMonitor.state
        let defaultW = preset == .crisp ? 3840 : 2560
        let defaultH = preset == .crisp ? 2160 : 1600
        let baseW = (preset == .crisp) ? max(config?.maxWidth ?? defaultW, defaultW) : (config?.maxWidth ?? defaultW)
        let baseH = (preset == .crisp) ? max(config?.maxHeight ?? defaultH, defaultH) : (config?.maxHeight ?? defaultH)
        if netState.isCellular {
            return (
                width: min(baseW, DesktopNetworkPathState.cellularMaxWidth),
                height: min(baseH, DesktopNetworkPathState.cellularMaxHeight)
            )
        }
        return (width: baseW, height: baseH)
    }

    private func sendVideoRawString(_ text: String) {
        videoTask?.send(.string(text)) { _ in }
    }

    private func baseQueryItems(config: PebbleDesktopConnectionConfig) -> [URLQueryItem] {
        var items: [URLQueryItem] = []
        if let target = config.target, !target.isEmpty {
            items.append(URLQueryItem(name: "target", value: target))
        }
        if let token = config.token, !token.isEmpty {
            items.append(URLQueryItem(name: "token", value: token))
        }
        return items
    }

    private func buildHTTPURL(baseURL: URL, path: String, queryItems: [URLQueryItem]) -> URL? {
        guard var comps = URLComponents(url: baseURL, resolvingAgainstBaseURL: false) else { return nil }
        comps.path = path
        if !queryItems.isEmpty {
            comps.queryItems = queryItems
        }
        return comps.url
    }

    private func buildWebSocketRequest(baseURL: URL, path: String, queryItems: [URLQueryItem], token: String?) -> URLRequest? {
        guard var comps = URLComponents(url: baseURL, resolvingAgainstBaseURL: false) else { return nil }
        switch comps.scheme?.lowercased() {
        case "https": comps.scheme = "wss"
        case "http": comps.scheme = "ws"
        default: break
        }
        comps.path = path
        if !queryItems.isEmpty {
            comps.queryItems = queryItems
        }
        guard let url = comps.url else { return nil }
        var req = URLRequest(url: url)
        req.timeoutInterval = 15
        if let token, !token.isEmpty {
            req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        }
        return req
    }

    private static func label(for tier: DesktopSessionTier) -> String {
        switch tier {
        case .v2HEVC: return "HEVC"
        case .v2H264: return "H.264"
        case .v2JPEG: return "JPEG"
        case .degradedPolling: return "Polling"
        }
    }

    private static func nextFallbackTier(after tier: DesktopSessionTier) -> DesktopSessionTier? {
        switch tier {
        case .v2HEVC: return .v2H264
        case .v2H264: return .v2JPEG
        case .v2JPEG: return .degradedPolling
        case .degradedPolling: return nil
        }
    }
}
