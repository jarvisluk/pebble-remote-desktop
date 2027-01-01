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

/// Non-conflicting macOS remote desktop keyboard shortcuts for one-shot remote Space switching
/// and Mission Control triggers. Only active while the remote desktop window/canvas is focused
/// and never intercepts local macOS 3/4-finger trackpad gestures or Ctrl+Arrow local Spaces.
enum DesktopRemoteSystemShortcut {
    static let spaceLeftDisplay = "⌃⌥⌘←"
    static let spaceRightDisplay = "⌃⌥⌘→"
    static let missionControlDisplay = "⌃⌥⌘↑"

    static func match(key: String, modifiers: [String]) -> DesktopRemoteSystemAction? {
        guard modifiers.count == 3,
              modifiers.contains("Control"),
              modifiers.contains("Alt"),
              modifiers.contains("Meta") else {
            return nil
        }
        switch key {
        case "ArrowLeft":
            return .spaceLeft
        case "ArrowRight":
            return .spaceRight
        case "ArrowUp":
            return .missionControl
        default:
            return nil
        }
    }
}

// MARK: - Lightweight Guard Diagnostics (Headless Testable)

enum SmoothKeepaliveOutcome: String, Equatable, Sendable {
    case pong
    case error
    case timeout
    case cancelled
}

struct SmoothKeepalivePingResult: Equatable, Sendable {
    let ok: Bool
    let outcome: SmoothKeepaliveOutcome
    let latencyMs: Double
}

struct SmoothSessionDiagnosticCounters: Equatable, Sendable {
    var keepalivePongCount: Int = 0
    var keepaliveErrorCount: Int = 0
    var keepaliveTimeoutCount: Int = 0
    var keepaliveCancelledCount: Int = 0
    var keepaliveLastLatencyMs: Double? = nil
    var staleDecoderCallbackDrops: Int = 0
    var offlineReconnectProbeAttempts: Int = 0
    var offlineReconnectRecoveries: Int = 0
    var offlineReconnectLastRecoveryMs: Double? = nil

    mutating func recordKeepalive(_ result: SmoothKeepalivePingResult) {
        keepaliveLastLatencyMs = result.latencyMs
        switch result.outcome {
        case .pong: keepalivePongCount += 1
        case .error: keepaliveErrorCount += 1
        case .timeout: keepaliveTimeoutCount += 1
        case .cancelled: keepaliveCancelledCount += 1
        }
    }

    mutating func recordStaleDecoderCallbackDrop() {
        staleDecoderCallbackDrops += 1
    }

    mutating func recordOfflineProbeAttempt() {
        offlineReconnectProbeAttempts += 1
    }

    mutating func recordOfflineRecovery(elapsedMs: Double) {
        offlineReconnectRecoveries += 1
        offlineReconnectLastRecoveryMs = elapsedMs
    }
}

// MARK: - Non-blocking WebSocket Cancel Helper

private func smoothCancelWebSocketAsync(_ ws: URLSessionWebSocketTask?, delegate: PebbleWebSocketTaskDelegate?) {
    guard ws != nil || delegate != nil else { return }
    DispatchQueue.global(qos: .utility).async {
        ws?.cancel(with: .normalClosure, reason: nil)
        _ = delegate
    }
}

// MARK: - Smooth Render Lag & GOP Guard (delegates to PebbleDesktopKit.DesktopSmoothRenderLagGuard)

// MARK: - Canonical Video Decoder, Preview Cache & Control Client (from PebbleDesktopKit)

typealias SmoothDesktopPreviewCache = PebbleDesktopPreviewCache
typealias SmoothVideoDecoderWorker = PebbleVideoDecoderWorker

// MARK: - Fatal Video Error Classifier (delegates to PebbleDesktopKit.DesktopV2ErrorClassifier SSOT)

typealias SmoothDesktopParsedVideoError = DesktopV2ParsedVideoError

/// Delegates fatal WS error classification ("screen_recording_denied", "unsupported_slot",
/// "unauthorized", "fatal_error", closeCode == .policyViolation, etc.) to
/// `PebbleDesktopKit.DesktopV2ErrorClassifier` (SSOT).
enum SmoothDesktopSessionErrorClassifier {
    static let fatalErrorCodes: Set<String> = DesktopV2ErrorClassifier.fatalErrorCodes

    static func parseServerTextMessage(_ text: String) -> SmoothDesktopParsedVideoError? {
        DesktopV2ErrorClassifier.parseServerTextMessage(text)
    }

    static func classifyClose(
        closeCode: URLSessionWebSocketTask.CloseCode,
        reason: Data?,
        existingErrorMessage: String?
    ) -> SmoothDesktopParsedVideoError? {
        // Explicit policyViolation (1008) & fatal close reason classification via PebbleDesktopKit SSOT.
        if closeCode == .policyViolation {
            return DesktopV2ErrorClassifier.classifyClose(
                closeCode: .policyViolation,
                reason: reason,
                existingErrorMessage: existingErrorMessage
            )
        }
        return DesktopV2ErrorClassifier.classifyClose(
            closeCode: closeCode,
            reason: reason,
            existingErrorMessage: existingErrorMessage
        )
    }

    static func isFatalCodeOrMessage(code: String, message: String) -> Bool {
        DesktopV2ErrorClassifier.isFatalCodeOrMessage(code: code, message: message)
    }

    static func humanReadableMessage(rawMessage: String, code: String) -> String {
        DesktopV2ErrorClassifier.humanReadableMessage(rawMessage: rawMessage, code: code)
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
    @Published var targetFPS: Int = 0
    @Published var effectiveFPS: Double = 0
    @Published var liveBitrateKbps: Int = 0
    @Published var liveBitrateExactKbps: Double = 0
    @Published var decodeMs: Double = 0
    @Published var frameLatencyMs: Double? = nil
    @Published var decodedFrameCount: UInt64 = 0
    @Published var videoReadyMeta: DesktopVideoReadyMeta? = nil
    @Published var rttMs: Int? = nil
    @Published var videoWidth: Int = 0
    @Published var videoHeight: Int = 0
    @Published var frameDropCount: UInt64 = 0
    @Published var pliCount: UInt64 = 0
    @Published var lastFreezeMs: Int = 0
    @Published var errorMessage: String? = nil

    // Intermediate connection progress & diagnostics (discrete / 0.5s ticker while connecting only!)
    @Published var connectDiagnostics: PebbleConnectDiagnostics? = nil
    @Published var isWaitingFirstFrame: Bool = false
    @Published var lastServerStage: String = ""

    // Still image (JPEG fallback) & instant progressive preview
    @Published var stillImage: PebblePlatformImage? = nil
    @Published var previewImage: PebblePlatformImage? = nil
    @Published var hasLiveVideoFrame: Bool = false

    // Interactive Controls & Display State
    @Published var pointerMode: DesktopPointerMode = .directTouch
    @Published var trackpadSensitivity: Double = 1.0
    @Published var viewport: DesktopViewportState = DesktopViewportState()
    @Published var virtualCursor: DesktopVirtualCursorState = DesktopVirtualCursorState()
    @Published var stickyModifiers: DesktopStickyModifiers = DesktopStickyModifiers()
    @Published var keyRemapMode: DesktopKeyRemapMode = .auto
    @Published var preset: DesktopQualityPreset = .auto
    @Published var viewOnly: Bool = false
    @Published var controlTakenOver: Bool = false
    @Published var audioEnabled: Bool = false
    @Published var curtainEnabled: Bool = false
    @Published var remotePlatform: String = ""
    @Published var remoteCursorShape: DesktopCursorShape = .arrow
    @Published var displays: [DesktopDisplayInfo] = []
    @Published var activeDisplayId: Int = 0
    @Published var screenState: PebbleDesktopScreenState = PebbleDesktopScreenState()
    @Published var tapRipples: [DesktopTapRipple] = []

    /// On-demand hardware display layer owned by the session while streaming, and released
    /// on disconnect so macOS/iOS reclaim CoreMedia `FigImageQueue` & VideoToolbox GPU buffers.
    @Published private(set) var displayLayer: AVSampleBufferDisplayLayer? = nil

    let controlClient = PebbleDesktopKit.DesktopControlClient()
    let audioClient = DesktopAudioClient()

    private var decoderWorker: SmoothVideoDecoderWorker? = nil
    private let networkPathMonitor = DesktopNetworkPathMonitor.shared
    private let stillCoalescer = LatestStillJPEGCoalescer()
    private var config: PebbleDesktopConnectionConfig?
    private var fallbackConfig: PebbleDesktopConnectionConfig?
    private var tunnelSourceURL: String? = nil
    private var activeCacheKey: String = ""
    private var generation: Int = 0
    private var activeDecoderStreamEpoch: UInt64 = 0

    // Background auto-pause state (preserves connection config & audio preference across background/lock)
    @Published private(set) var isPausedForBackground: Bool = false
    private var pausedConfig: PebbleDesktopConnectionConfig? = nil
    private var pausedFallbackConfig: PebbleDesktopConnectionConfig? = nil
    private var pausedTunnelSourceURL: String? = nil
    private var wasAudioEnabledBeforeBackground: Bool = false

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
    private var diagTickerTask: Task<Void, Never>?

    // Internal connection telemetry counters (published only via throttled connectDiagnostics snapshot)
    private var connectStartedAt: TimeInterval = 0
    private var connectTraceId: String = ""
    private var connectRoute: String = "ws"
    private var connectWsOpen: Bool = false
    private var connectVideoReady: Bool = false
    private var connectCodecConfigReady: Bool = false
    private var connectBinaryPackets: Int = 0
    private var connectKeyFrames: Int = 0
    private var connectKeyframeRequests: Int = 0
    private var connectSteps: [PebbleConnectStep] = []
    private(set) var guardDiagnostics = SmoothSessionDiagnosticCounters()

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
        bindControlCallbacks()
    }

    private func ensureMediaPipeline() -> SmoothVideoDecoderWorker {
        if let worker = decoderWorker, displayLayer != nil {
            return worker
        }
        let layer = AVSampleBufferDisplayLayer()
        layer.videoGravity = .resizeAspect
        let worker = SmoothVideoDecoderWorker(displayLayer: layer)
        self.displayLayer = layer
        self.decoderWorker = worker
        return worker
    }

    /// Releases hardware video layer, decoder worker, and cached preview bitmaps when idle.
    func releaseIdleResources() {
        guard !isConnected, videoTask == nil, pollingTask == nil else { return }
        decoderWorker?.releaseIdleResources()
        decoderWorker = nil
        displayLayer?.removeFromSuperlayer()
        displayLayer = nil
        if previewImage != nil { previewImage = nil }
        if stillImage != nil { stillImage = nil }
    }

    deinit {
        videoReceiveLoop?.cancel()
        videoPingLoop?.cancel()
        firstFrameTimeoutTask?.cancel()
        pollingTask?.cancel()
        telemetryTask?.cancel()
        reconnectTask?.cancel()
        diagTickerTask?.cancel()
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

    func isActiveOrConnecting(
        matching nextConfig: PebbleDesktopConnectionConfig,
        fallback nextFallback: PebbleDesktopConnectionConfig? = nil
    ) -> Bool {
        guard errorMessage == nil, state.activeTier != nil else { return false }
        let matchesActive = (config == nextConfig) || (nextFallback != nil && config == nextFallback)
        guard matchesActive else { return false }
        return isConnected || videoTask != nil || pollingTask != nil
    }

    private func tryFallbackConfigIfNeeded(generation gen: Int) -> Bool {
        guard self.generation == gen, !hasLiveVideoFrame, let fb = fallbackConfig else {
            return false
        }
        fallbackConfig = nil
        recordConnectStep(
            label: PebbleI18n.t("desktop_state_fallback_tier", fallback: "Switching to fallback stream…"),
            detail: fb.hostURL.host ?? "",
            isWarning: true
        )
        connect(config: fb, fallbackConfig: nil)
        return true
    }

    func manualRetry() {
        guard let cfg = config else { return }
        connect(config: cfg, fallbackConfig: fallbackConfig)
    }

    func switchCompatMode() {
        guard let cfg = config else { return }
        let gen = generation
        recordConnectStep(
            label: PebbleI18n.t("desktop_action_compat_mode", fallback: "Compat Mode"),
            detail: "polling",
            isWarning: true
        )
        openVideoTier(.degradedPolling, config: cfg, generation: gen)
    }

    func copyConnectDiagnostics(_ snapshot: PebbleConnectDiagnostics) {
        let summary = snapshot.diagnosticSummaryText
        #if os(macOS)
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(summary, forType: .string)
        #elseif canImport(UIKit)
        UIPasteboard.general.string = summary
        #endif
    }

    func connect(
        config: PebbleDesktopConnectionConfig,
        fallbackConfig: PebbleDesktopConnectionConfig? = nil,
        tunnelSourceURL: String? = nil
    ) {
        clearBackgroundPauseState()
        disconnectInternal(resetState: false)
        generation &+= 1
        let gen = generation
        self.config = config
        self.fallbackConfig = (fallbackConfig != config) ? fallbackConfig : nil
        self.tunnelSourceURL = tunnelSourceURL
        self.preset = config.preset
        self.viewOnly = config.viewOnly
        self.controlTakenOver = false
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
        self.isWaitingFirstFrame = false
        self.lastServerStage = ""
        self.startConnectDiagnostics(for: config, tier: initialTier, generation: gen)

        openControlSocket(config: config)
        openVideoTier(initialTier, config: config, generation: gen)
        startTelemetryLoop(generation: gen)
    }

    func disconnect() {
        clearBackgroundPauseState()
        disconnectInternal(resetState: true)
    }

    private func clearBackgroundPauseState() {
        isPausedForBackground = false
        pausedConfig = nil
        pausedFallbackConfig = nil
        pausedTunnelSourceURL = nil
        wasAudioEnabledBeforeBackground = false
    }

    /// Cleanly tears down video/control/audio sockets, reconnect/ping tasks, and idle decoder
    /// resources while preserving connection config and audio preference for foreground resume.
    func pauseForBackground() {
        guard !isPausedForBackground else { return }
        guard let activeCfg = config,
              isConnected || videoTask != nil || pollingTask != nil || state.activeTier != nil else {
            return
        }
        pausedConfig = activeCfg
        pausedFallbackConfig = fallbackConfig
        pausedTunnelSourceURL = tunnelSourceURL
        wasAudioEnabledBeforeBackground = audioEnabled
        isPausedForBackground = true

        disconnectInternal(resetState: false)
        decoderWorker?.releaseIdleResources()
        decoderWorker = nil
        displayLayer?.removeFromSuperlayer()
        displayLayer = nil
        isConnected = false
        hasLiveVideoFrame = false
        state = .idle
        errorMessage = nil
        clearConnectDiagnostics()
    }

    /// Smoothly reconnects video/control sockets (and restores remote audio if previously enabled)
    /// after returning from background/lock/sleep. Returns true when a paused session was resumed.
    @discardableResult
    func resumeFromBackground() -> Bool {
        guard isPausedForBackground, let cfg = pausedConfig else {
            return false
        }
        let fb = pausedFallbackConfig
        let tunnel = pausedTunnelSourceURL
        let restoreAudio = wasAudioEnabledBeforeBackground
        clearBackgroundPauseState()

        connect(config: cfg, fallbackConfig: fb, tunnelSourceURL: tunnel)
        if restoreAudio {
            setAudioEnabled(true)
        }
        return true
    }

    private func disconnectInternal(resetState: Bool) {
        generation &+= 1
        activeDecoderStreamEpoch &+= 1
        if let worker = decoderWorker {
            unbindDecoderCallbacks(worker)
        }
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
        stopConnectDiagTicker()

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
        if resetState {
            decoderWorker?.releaseIdleResources()
            decoderWorker = nil
            displayLayer?.removeFromSuperlayer()
            displayLayer = nil
            previewImage = nil
            config = nil
            fallbackConfig = nil
            state = .idle
            isConnected = false
            hasLiveVideoFrame = false
            stillImage = nil
            fps = 0
            effectiveFPS = 0
            liveBitrateKbps = 0
            rttMs = nil
            frameDropCount = 0
            decodedFrameCount = 0
            decodeMs = 0
            frameLatencyMs = nil
            liveBitrateExactKbps = 0
            videoReadyMeta = nil
            pliCount = 0
            lastFreezeMs = 0
            errorMessage = nil
            clearConnectDiagnostics()
        } else {
            decoderWorker?.reset(removeImage: false)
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
        if !enabled {
            controlTakenOver = false
        }
        controlClient.viewOnly = enabled
        controlClient.sendSetViewOnly(enabled)
    }

    func takeOverControl() {
        controlTakenOver = false
        controlClient.sendTakeOverControl()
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
        let clamped = DesktopViewportState.clampScale(scale)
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

    func sendMouseMove(x: Double, y: Double, buttons: Int? = nil, buttonsSet: Bool = false) {
        controlClient.sendMouseMove(x: x, y: y, buttons: buttons, buttonsSet: buttonsSet)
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

    func sendClick(x: Double, y: Double, button: String = "left", clickCount: Int) {
        if clickCount >= 3 {
            controlClient.sendInput([
                "type": "click",
                "x": x,
                "y": y,
                "button": button,
                "clickCount": clickCount,
            ])
        } else {
            controlClient.sendClick(x: x, y: y, button: button, double: clickCount == 2)
        }
    }

    func sendScroll(
        x: Double,
        y: Double,
        dx: Int,
        dy: Int,
        scrollUnit: String? = nil,
        phase: String? = nil,
        momentumPhase: String? = nil,
        directionInverted: Bool? = nil,
        ctrl: Bool = false,
        meta: Bool = false,
        alt: Bool = false,
        shift: Bool = false
    ) {
        sendScroll(
            x: x,
            y: y,
            dx: Double(dx),
            dy: Double(dy),
            scrollUnit: scrollUnit,
            phase: phase,
            momentumPhase: momentumPhase,
            directionInverted: directionInverted,
            ctrl: ctrl,
            meta: meta,
            alt: alt,
            shift: shift
        )
    }

    func sendScroll(
        x: Double,
        y: Double,
        dx: Double,
        dy: Double,
        scrollUnit: String? = nil,
        phase: String? = nil,
        momentumPhase: String? = nil,
        directionInverted: Bool? = nil,
        ctrl: Bool = false,
        meta: Bool = false,
        alt: Bool = false,
        shift: Bool = false
    ) {
        if !ctrl && !meta && !alt && !shift {
            controlClient.sendScroll(
                x: x,
                y: y,
                dx: dx,
                dy: dy,
                scrollUnit: scrollUnit,
                phase: phase,
                momentumPhase: momentumPhase,
                directionInverted: directionInverted
            )
            return
        }
        var payload = Dictionary<String, Any>(minimumCapacity: 13)
        payload["type"] = "scroll"
        payload["nx"] = x
        payload["ny"] = y
        payload["dx"] = dx
        payload["dy"] = dy
        if let scrollUnit, !scrollUnit.isEmpty { payload["scrollUnit"] = scrollUnit }
        if let phase, !phase.isEmpty { payload["phase"] = phase }
        if let momentumPhase, !momentumPhase.isEmpty { payload["momentumPhase"] = momentumPhase }
        if let directionInverted { payload["directionInverted"] = directionInverted }
        if ctrl { payload["ctrl"] = true }
        if meta { payload["meta"] = true }
        if alt { payload["alt"] = true }
        if shift { payload["shift"] = true }
        controlClient.sendInput(payload)
    }

    func sendPinch(x: Double, y: Double, scale: Double, phase: String? = nil) {
        guard !viewOnly else { return }
        controlClient.sendPinch(x: x, y: y, scale: scale, phase: phase)
    }

    func sendSystemAction(_ action: DesktopRemoteSystemAction) {
        guard !viewOnly else { return }
        controlClient.sendSystemAction(action)
    }

    func switchRemoteSpaceLeft() {
        sendSystemAction(.spaceLeft)
    }

    func switchRemoteSpaceRight() {
        sendSystemAction(.spaceRight)
    }

    func triggerRemoteMissionControl() {
        sendSystemAction(.missionControl)
    }

    func triggerRemoteAppExpose() {
        sendSystemAction(.appExpose)
    }

    nonisolated static func mergeKeyModifiers(_ modifiers: [String], sticky: [String]) -> [String] {
        if sticky.isEmpty {
            return modifiers
        }
        if modifiers.isEmpty {
            return sticky
        }
        let totalCount = modifiers.count + sticky.count
        var seen = Set<String>(minimumCapacity: totalCount)
        var result: [String] = []
        result.reserveCapacity(totalCount)
        for mod in modifiers where seen.insert(mod).inserted {
            result.append(mod)
        }
        for mod in sticky where seen.insert(mod).inserted {
            result.append(mod)
        }
        return result
    }

    func sendKey(key: String, modifiers: [String] = []) {
        let hasSticky = !stickyModifiers.isEmpty
        if modifiers.isEmpty && !hasSticky {
            controlClient.sendInput(["type": "key", "key": key])
            return
        }
        let combined = hasSticky
            ? Self.mergeKeyModifiers(modifiers, sticky: stickyModifiers.activeList)
            : modifiers
        var payload: [String: Any] = ["type": "key", "key": key]
        if !combined.isEmpty { payload["modifiers"] = combined }
        #if os(macOS)
        let isMacClient = true
        #else
        let isMacClient = false
        #endif
        let translated = DesktopShortcutMapper.translate(payload, clientIsMac: isMacClient, remotePlatform: remotePlatform, mode: keyRemapMode)
        controlClient.sendInput(translated)
        if hasSticky {
            stickyModifiers.consumeSticky()
        }
    }

    func sendKeyDown(key: String, modifiers: [String] = [], isRepeat: Bool = false) {
        var payload: [String: Any] = ["type": "key_down", "key": key]
        if !modifiers.isEmpty { payload["modifiers"] = modifiers }
        if isRepeat { payload["repeat"] = true }
        #if os(macOS)
        let isMacClient = true
        #else
        let isMacClient = false
        #endif
        var translated = DesktopShortcutMapper.translate(payload, clientIsMac: isMacClient, remotePlatform: remotePlatform, mode: keyRemapMode)
        if isRepeat { translated["repeat"] = true }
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

    func sendReleaseAll() {
        stickyModifiers.clear()
        controlClient.sendReleaseAll()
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
            isWaitingFirstFrame = false
            recordConnectStep(
                label: nextTier == Self.preferredInitialTier
                    ? PebbleI18n.t("desktop_state_connecting", fallback: "Connecting…")
                    : PebbleI18n.t("desktop_state_fallback_tier", fallback: "Switching to fallback stream…"),
                detail: Self.label(for: nextTier),
                isWarning: nextTier != Self.preferredInitialTier
            )
            publishConnectDiagnostics()
        }

        if nextTier == .degradedPolling {
            startDegradedPolling(config: config, generation: gen)
            return
        }

        let worker = ensureMediaPipeline()
        activeDecoderStreamEpoch &+= 1
        let streamEpoch = activeDecoderStreamEpoch
        bindDecoderCallbacks(worker, generation: gen, streamEpoch: streamEpoch)
        worker.reset(removeImage: false)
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
            viewOnly: config.viewOnly,
            fps: targetFPS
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
                    self.connectWsOpen = true
                    self.recordConnectStep(label: "Socket open", detail: Self.label(for: nextTier))
                    self.publishConnectDiagnostics()
                    self.startVideoKeepalivePing(ws: ws, generation: gen)
                    self.armFirstFrameTimeout(for: nextTier, config: config, generation: gen)
                }
            },
            onClose: { [weak self] closeCode, reason in
                Task { @MainActor [weak self] in
                    guard let self, self.generation == gen, self.videoTask === ws else { return }
                    if self.tryFallbackConfigIfNeeded(generation: gen) {
                        return
                    }
                    if let fatal = SmoothDesktopSessionErrorClassifier.classifyClose(
                        closeCode: closeCode,
                        reason: reason,
                        existingErrorMessage: self.errorMessage
                    ) {
                        self.failSession(message: fatal.message, generation: gen)
                    } else {
                        self.scheduleVideoReconnect(config: config, generation: gen, reason: "Video socket closed")
                    }
                }
            }
        )
        ws.delegate = del
        videoDelegate = del
        videoTask = ws
        ws.resume()

        // Detached receive loop: decodes binary video packets strictly off the main thread!
        let coalescer = stillCoalescer
        let isJPEGTier = (nextTier == .v2JPEG)
        let capturedCacheKey = activeCacheKey
        videoReceiveLoop = Task.detached(priority: .userInitiated) { [weak self, ws] in
            var lastRawCodecConfig: Data?
            var lastRawCodecType: DesktopV2Codec?
            var firstPacketNotified = false
            var firstKeyFrameNotified = false
            var lastPreviewStoreAt: TimeInterval = 0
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
                                    await MainActor.run { [weak self] in
                                        guard let self, self.generation == gen else { return }
                                        self.connectCodecConfigReady = true
                                        if !self.hasLiveVideoFrame {
                                            self.isWaitingFirstFrame = true
                                            self.recordConnectStep(label: "Codec config", detail: Self.label(for: self.tier))
                                            self.publishConnectDiagnostics()
                                        }
                                    }
                                }
                            case .videoFrame:
                                let hdr = packet.header
                                let payload = packet.payload
                                let isKey = hdr.flags.contains(.key)
                                if !firstPacketNotified || (!firstKeyFrameNotified && isKey) {
                                    let isFirstPkt = !firstPacketNotified
                                    let isFirstKF = !firstKeyFrameNotified && isKey
                                    firstPacketNotified = true
                                    if isFirstKF { firstKeyFrameNotified = true }
                                    await MainActor.run { [weak self] in
                                        guard let self, self.generation == gen else { return }
                                        if isFirstPkt { self.connectBinaryPackets += 1 }
                                        if isFirstKF {
                                            self.connectKeyFrames += 1
                                            self.isWaitingFirstFrame = true
                                            self.recordConnectStep(label: "Keyframe received", detail: "\(payload.count)B")
                                        }
                                        if !self.hasLiveVideoFrame { self.publishConnectDiagnostics() }
                                    }
                                }
                                if hdr.codec == .jpeg || isJPEGTier {
                                    let bytes = Int64(payload.count)
                                    let nowUptime = ProcessInfo.processInfo.systemUptime
                                    let shouldStorePreview = !capturedCacheKey.isEmpty && (lastPreviewStoreAt == 0 || (nowUptime - lastPreviewStoreAt) >= 2.0)
                                    if shouldStorePreview {
                                        lastPreviewStoreAt = nowUptime
                                    }
                                    coalescer.submit(payload) { [weak self] img in
                                        if shouldStorePreview {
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
                                                self.clearConnectDiagnostics()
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
                        let isBenignType = text.contains("\"type\":\"pong\"")
                            || text.contains("\"type\":\"video_qos\"")
                            || text.contains("\"type\":\"input_ack\"")
                        if isBenignType
                            && !text.contains("\"error\"")
                            && !text.contains("\"code\"")
                            && !text.contains("\"connect_stage\"")
                            && !text.contains("\"target_state\"")
                            && !text.contains("\"fatal_error\"")
                            && !text.contains("\"permissionRequired\"")
                            && !text.contains("\"screen_recording_denied\"")
                            && !text.contains("\"video_ready\"") {
                            break
                        }
                        if text.contains("\"connect_stage\""),
                           let jsonData = text.data(using: .utf8),
                           let obj = try? JSONSerialization.jsonObject(with: jsonData) as? [String: Any],
                           (obj["type"] as? String)?.lowercased() == "connect_stage" {
                            let stage = (obj["stage"] as? String) ?? ""
                            let detail = (obj["detail"] as? String) ?? ""
                            let route = (obj["route"] as? String) ?? ""
                            let transport = (obj["transport"] as? String) ?? ""
                            if stage.lowercased() == "fatal_error" {
                                if let parsed = SmoothDesktopSessionErrorClassifier.parseServerTextMessage(text), parsed.isFatal {
                                    await MainActor.run { [weak self] in
                                        guard let self, self.generation == gen else { return }
                                        self.failSession(message: parsed.message, generation: gen)
                                    }
                                    break
                                }
                            } else if !stage.isEmpty {
                                await MainActor.run { [weak self] in
                                    guard let self, self.generation == gen else { return }
                                    self.handleServerConnectStage(stage, detail: detail, route: route, transport: transport)
                                }
                            }
                        } else if let parsed = SmoothDesktopSessionErrorClassifier.parseServerTextMessage(text) {
                            if parsed.isFatal {
                                await MainActor.run { [weak self] in
                                    guard let self, self.generation == gen else { return }
                                    self.failSession(message: parsed.message, generation: gen)
                                }
                                break
                            } else {
                                await MainActor.run { [weak self] in
                                    guard let self, self.generation == gen else { return }
                                    self.errorMessage = parsed.message
                                }
                            }
                        } else if text.contains("\"video_ready\""),
                                  let jsonData = text.data(using: .utf8),
                                  let obj = try? JSONSerialization.jsonObject(with: jsonData) as? [String: Any],
                                  (obj["type"] as? String)?.lowercased() == "video_ready" {
                            let readyMeta = DesktopVideoReadyMeta.parse(from: obj)
                            await MainActor.run { [weak self] in
                                guard let self, self.generation == gen else { return }
                                if self.videoReadyMeta != readyMeta {
                                    self.videoReadyMeta = readyMeta
                                }
                                if !readyMeta.transportClass.isEmpty {
                                    self.connectRoute = Self.resolveServerConnectRoute(
                                        currentRoute: self.connectRoute,
                                        serverRoute: "",
                                        serverTransport: readyMeta.transportClass,
                                        isCellular: self.networkPathMonitor.state.isCellular,
                                        isRemoteTunnel: self.isCurrentSessionRemoteTunnel
                                    )
                                }
                                if !readyMeta.codec.isEmpty {
                                    let badge = readyMeta.codec.uppercased()
                                    if self.codecLabel != badge { self.codecLabel = badge }
                                }
                                self.connectVideoReady = true
                                if !self.hasLiveVideoFrame {
                                    self.isWaitingFirstFrame = true
                                    self.recordConnectStep(label: "Video ready", detail: self.codecLabel)
                                    self.publishConnectDiagnostics()
                                }
                            }
                        } else if text.contains("\"error\""),
                                  let fastDetail = DesktopControlClient.parseVideoErrorFast(text) {
                            await MainActor.run { [weak self] in
                                guard let self, self.generation == gen else { return }
                                if SmoothDesktopSessionErrorClassifier.isFatalCodeOrMessage(code: "", message: fastDetail) {
                                    self.failSession(message: fastDetail, generation: gen)
                                } else {
                                    self.errorMessage = fastDetail
                                }
                            }
                        }
                    @unknown default:
                        break
                    }
                } catch {
                    if Task.isCancelled { break }
                    let msg = error.localizedDescription
                    let closeCode = ws.closeCode
                    let closeReason = ws.closeReason
                    await MainActor.run { [weak self] in
                        guard let self, self.generation == gen, self.videoTask === ws else { return }
                        if self.tryFallbackConfigIfNeeded(generation: gen) {
                            return
                        }
                        if let fatal = SmoothDesktopSessionErrorClassifier.classifyClose(
                            closeCode: closeCode,
                            reason: closeReason,
                            existingErrorMessage: self.errorMessage
                        ) {
                            self.failSession(message: fatal.message, generation: gen)
                        } else if SmoothDesktopSessionErrorClassifier.isFatalCodeOrMessage(code: "", message: msg) {
                            let resolved = (self.errorMessage?.isEmpty == false) ? self.errorMessage! : msg
                            self.failSession(message: resolved, generation: gen)
                        } else {
                            self.scheduleVideoReconnect(config: config, generation: gen, reason: msg)
                        }
                    }
                    break
                }
            }
        }
    }

    /// Sends a keepalive ping with a timeout and immediate task-cancellation cleanup.
    /// When the enclosing `Task` is cancelled while waiting on `sendPing`, the timeout
    /// `DispatchWorkItem` is cancelled and the continuation is resumed immediately instead
    /// of leaking for up to `timeoutSeconds`.
    nonisolated static func awaitKeepalivePingWithDiagnostics(
        timeoutSeconds: TimeInterval = 10.0,
        sendPing: @escaping (@escaping @Sendable ((any Error)?) -> Void) -> Void
    ) async -> SmoothKeepalivePingResult {
        final class WaitState: @unchecked Sendable {
            private let lock = NSLock()
            private var continuation: CheckedContinuation<SmoothKeepalivePingResult, Never>?
            private var timeoutWork: DispatchWorkItem?
            private var finished = false
            private var result: SmoothKeepalivePingResult?
            private let startedAt: TimeInterval

            init(startedAt: TimeInterval) {
                self.startedAt = startedAt
            }

            func install(continuation: CheckedContinuation<SmoothKeepalivePingResult, Never>, timeoutWork: DispatchWorkItem) -> Bool {
                let capturedResult: SmoothKeepalivePingResult?
                lock.lock()
                if finished {
                    capturedResult = result
                } else {
                    self.continuation = continuation
                    self.timeoutWork = timeoutWork
                    capturedResult = nil
                }
                lock.unlock()
                if let capturedResult {
                    timeoutWork.cancel()
                    continuation.resume(returning: capturedResult)
                    return false
                }
                return true
            }

            func finish(outcome: SmoothKeepaliveOutcome) {
                let cont: CheckedContinuation<SmoothKeepalivePingResult, Never>?
                let work: DispatchWorkItem?
                let resolved: SmoothKeepalivePingResult
                lock.lock()
                if finished {
                    lock.unlock()
                    return
                }
                finished = true
                let latencyMs = max(0, (ProcessInfo.processInfo.systemUptime - startedAt) * 1000.0)
                resolved = SmoothKeepalivePingResult(ok: outcome == .pong, outcome: outcome, latencyMs: latencyMs)
                result = resolved
                cont = continuation
                continuation = nil
                work = timeoutWork
                timeoutWork = nil
                lock.unlock()
                work?.cancel()
                cont?.resume(returning: resolved)
            }
        }

        let state = WaitState(startedAt: ProcessInfo.processInfo.systemUptime)
        return await withTaskCancellationHandler {
            await withCheckedContinuation { (continuation: CheckedContinuation<SmoothKeepalivePingResult, Never>) in
                let timeoutWork = DispatchWorkItem {
                    state.finish(outcome: .timeout)
                }
                guard state.install(continuation: continuation, timeoutWork: timeoutWork) else {
                    return
                }
                DispatchQueue.global(qos: .utility).asyncAfter(
                    deadline: .now() + timeoutSeconds,
                    execute: timeoutWork
                )
                sendPing { error in
                    state.finish(outcome: error == nil ? .pong : .error)
                }
            }
        } onCancel: {
            state.finish(outcome: .cancelled)
        }
    }

    nonisolated static func awaitKeepalivePing(
        timeoutSeconds: TimeInterval = 10.0,
        sendPing: @escaping (@escaping @Sendable ((any Error)?) -> Void) -> Void
    ) async -> Bool {
        await awaitKeepalivePingWithDiagnostics(timeoutSeconds: timeoutSeconds, sendPing: sendPing).ok
    }

    /// Keepalive ping every 6 seconds to detect actually dead sockets WITHOUT ever
    /// misclassifying a static macOS desktop (0 FPS during idle) as a decode stall!
    private func startVideoKeepalivePing(ws: URLSessionWebSocketTask, generation gen: Int) {
        videoPingLoop?.cancel()
        videoPingLoop = Task { [weak self, weak ws] in
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 6_000_000_000)
                guard let self, let ws, !Task.isCancelled, self.generation == gen, self.videoTask === ws else { break }
                let pingResult = await Self.awaitKeepalivePingWithDiagnostics(timeoutSeconds: 10.0) { completion in
                    ws.sendPing(pongReceiveHandler: completion)
                }
                self.guardDiagnostics.recordKeepalive(pingResult)
                if pingResult.outcome != .pong {
                    NSLog(
                        "[SmoothDesktopSession] keepalive outcome=%@ latency_ms=%.1f gen=%d timeouts=%d errors=%d cancelled=%d",
                        pingResult.outcome.rawValue,
                        pingResult.latencyMs,
                        gen,
                        self.guardDiagnostics.keepaliveTimeoutCount,
                        self.guardDiagnostics.keepaliveErrorCount,
                        self.guardDiagnostics.keepaliveCancelledCount
                    )
                }
                guard !Task.isCancelled, self.generation == gen, self.videoTask === ws else { break }
                if !pingResult.ok, let cfg = self.config {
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

    private func failSession(message: String, generation gen: Int) {
        guard self.generation == gen else { return }
        generation &+= 1
        activeDecoderStreamEpoch &+= 1
        if let worker = decoderWorker {
            unbindDecoderCallbacks(worker)
        }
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
        stopConnectDiagTicker()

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

        let trimmed = message.trimmingCharacters(in: .whitespacesAndNewlines)
        let resolved: String = {
            if !trimmed.isEmpty { return trimmed }
            if let existing = errorMessage?.trimmingCharacters(in: .whitespacesAndNewlines), !existing.isEmpty {
                return existing
            }
            return "Desktop stream error"
        }()
        isConnected = false
        errorMessage = resolved
        state = .failed(message: resolved)

        // Auto-reconnect once controlled host recovers from target_offline.
        let lowerErr = resolved.lowercased()
        let isOfflineErr = lowerErr.contains("target_offline")
            || lowerErr.contains("offline")
            || lowerErr.contains("unreachable")
        if isOfflineErr, let cfg = self.config {
            let expectedGen = self.generation
            let fb = self.fallbackConfig
            let tunnel = self.tunnelSourceURL
            let offlineStartedAt = ProcessInfo.processInfo.systemUptime
            reconnectTask = Task { [weak self] in
                var probeAttempts = 0
                while !Task.isCancelled {
                    try? await Task.sleep(nanoseconds: 3_500_000_000)
                    guard let self, !Task.isCancelled, self.generation == expectedGen, !self.isPausedForBackground else { break }
                    probeAttempts += 1
                    self.guardDiagnostics.recordOfflineProbeAttempt()
                    if let url = self.buildHTTPURL(baseURL: cfg.hostURL, path: cfg.stillSnapshotPath, queryItems: self.baseQueryItems(config: cfg)) {
                        var req = URLRequest(url: url)
                        req.timeoutInterval = 3.0
                        if let token = cfg.token, !token.isEmpty {
                            req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
                        }
                        if let (_, resp) = try? await PebbleWebSocketSession.probe.data(for: req),
                           let http = resp as? HTTPURLResponse,
                           (200..<300).contains(http.statusCode) {
                            guard !Task.isCancelled, self.generation == expectedGen else { break }
                            let recoveryMs = max(0, (ProcessInfo.processInfo.systemUptime - offlineStartedAt) * 1000.0)
                            self.guardDiagnostics.recordOfflineRecovery(elapsedMs: recoveryMs)
                            NSLog(
                                "[SmoothDesktopSession] offline_reconnect recovered=true attempts=%d recovery_ms=%.1f gen=%d total_recoveries=%d",
                                probeAttempts,
                                recoveryMs,
                                expectedGen,
                                self.guardDiagnostics.offlineReconnectRecoveries
                            )
                            self.connect(config: cfg, fallbackConfig: fb, tunnelSourceURL: tunnel)
                            break
                        }
                    }
                }
            }
        }
    }

    private func scheduleVideoReconnect(config: PebbleDesktopConnectionConfig, generation gen: Int, reason: String) {
        guard self.generation == gen else { return }
        if SmoothDesktopSessionErrorClassifier.isFatalCodeOrMessage(code: "", message: reason) {
            failSession(message: reason, generation: gen)
            return
        }
        videoReceiveLoop?.cancel()
        videoReceiveLoop = nil
        videoPingLoop?.cancel()
        videoPingLoop = nil
        firstFrameTimeoutTask?.cancel()
        firstFrameTimeoutTask = nil

        reconnectAttempt += 1
        isWaitingFirstFrame = false
        state = .reconnecting(tier: tier, attempt: reconnectAttempt)
        if !reason.isEmpty {
            errorMessage = reason
        }
        if connectStartedAt <= 0 {
            connectStartedAt = ProcessInfo.processInfo.systemUptime
        }
        recordConnectStep(
            label: "\(PebbleI18n.t("desktop_state_reconnecting", fallback: "Reconnecting…")) (#\(reconnectAttempt))",
            detail: reason,
            isWarning: true
        )
        publishConnectDiagnostics()
        startConnectDiagTicker(generation: gen)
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
            var lastPreviewStoreAt: TimeInterval = 0
            while !Task.isCancelled {
                guard let self, self.generation == gen else { break }
                if let url = self.buildHTTPURL(baseURL: config.hostURL, path: config.stillSnapshotPath, queryItems: self.baseQueryItems(config: config)) {
                    var req = URLRequest(url: url)
                    req.timeoutInterval = 4.0
                    if let token = config.token, !token.isEmpty {
                        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
                    }
                    if let (data, resp) = try? await PebbleWebSocketSession.probe.data(for: req),
                       let http = resp as? HTTPURLResponse {
                        if http.statusCode == 401 || http.statusCode == 403 {
                            let bodyText = String(data: data, encoding: .utf8) ?? ""
                            let parsed = SmoothDesktopSessionErrorClassifier.parseServerTextMessage(bodyText)
                            let fallbackMsg = http.statusCode == 401
                                ? SmoothDesktopSessionErrorClassifier.humanReadableMessage(rawMessage: "", code: "unauthorized")
                                : SmoothDesktopSessionErrorClassifier.humanReadableMessage(rawMessage: "", code: "forbidden")
                            self.failSession(message: parsed?.message ?? fallbackMsg, generation: gen)
                            break
                        }
                        if (200...299).contains(http.statusCode), !data.isEmpty {
                            let bytes = Int64(data.count)
                            let nowUptime = ProcessInfo.processInfo.systemUptime
                            let shouldStorePreview = !capturedCacheKey.isEmpty && (lastPreviewStoreAt == 0 || (nowUptime - lastPreviewStoreAt) >= 2.0)
                            if shouldStorePreview {
                                lastPreviewStoreAt = nowUptime
                            }
                            coalescer.submit(data) { [weak self] img in
                                if shouldStorePreview {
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
                                        self.clearConnectDiagnostics()
                                    }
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
            var lastReportedDrops: UInt64 = 0
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 1_000_000_000)
                guard let self, !Task.isCancelled, self.generation == gen else { break }

                if self.tier == .v2JPEG || self.tier == .degradedPolling {
                    let now = ProcessInfo.processInfo.systemUptime
                    let elapsed = max(0.2, now - self.jpegWindowStartAt)
                    let nextFPS = Double(self.jpegWindowFrames) / elapsed
                    let nextExactKbps = (Double(self.jpegWindowBytes) * 8.0 / 1000.0) / elapsed
                    let nextKbps = Int(nextExactKbps)
                    self.jpegWindowFrames = 0
                    self.jpegWindowBytes = 0
                    self.jpegWindowStartAt = now
                    if abs(self.fps - nextFPS) >= 0.2 { self.fps = nextFPS }
                    if abs(self.effectiveFPS - nextFPS) >= 0.2 { self.effectiveFPS = nextFPS }
                    if self.liveBitrateKbps != nextKbps { self.liveBitrateKbps = nextKbps }
                    if abs(self.liveBitrateExactKbps - nextExactKbps) >= 0.1 { self.liveBitrateExactKbps = nextExactKbps }

                    if self.tier == .v2JPEG, self.isConnected, self.videoTask != nil {
                        let totalDrops = self.frameDropCount
                        let deltaDrops = totalDrops >= lastReportedDrops ? totalDrops - lastReportedDrops : 0
                        lastReportedDrops = totalDrops
                        let qosJSON = DesktopQoSMessageEncoder.encodeQoSFeedback(
                            rttMs: self.rttMs ?? -1,
                            decodeMs: 0,
                            decodedFps: Int(nextFPS.rounded()),
                            droppedFrames: deltaDrops,
                            queueDepth: 0
                        )
                        self.sendVideoRawString(qosJSON)
                    }
                } else {
                    guard let snap = self.decoderWorker?.snapshotTelemetry() else { continue }
                    if abs(self.fps - snap.fps) >= 0.2 { self.fps = snap.fps }
                    if abs(self.effectiveFPS - snap.fps) >= 0.2 { self.effectiveFPS = snap.fps }
                    if self.liveBitrateKbps != snap.bitrateKbps { self.liveBitrateKbps = snap.bitrateKbps }
                    if abs(self.liveBitrateExactKbps - Double(snap.bitrateKbps)) >= 0.1 { self.liveBitrateExactKbps = Double(snap.bitrateKbps) }
                    if (self.decodeMs == 0 && snap.decodeMs > 0) || abs(self.decodeMs - snap.decodeMs) >= 0.05 { self.decodeMs = snap.decodeMs }
                    if let nextLatency = snap.frameLatencyMs {
                        if let cur = self.frameLatencyMs {
                            if abs(cur - nextLatency) >= 0.5 { self.frameLatencyMs = nextLatency }
                        } else {
                            self.frameLatencyMs = nextLatency
                        }
                    } else if self.frameLatencyMs != nil {
                        self.frameLatencyMs = nil
                    }
                    if self.decodedFrameCount != snap.decodedFrames { self.decodedFrameCount = snap.decodedFrames }
                    if self.frameDropCount != snap.droppedFrames { self.frameDropCount = snap.droppedFrames }
                    if self.pliCount != snap.pliRequests { self.pliCount = snap.pliRequests }
                    if snap.lastFreezeMs > 0 && self.lastFreezeMs != snap.lastFreezeMs {
                        self.lastFreezeMs = snap.lastFreezeMs
                    } else if snap.lastFreezeMs == 0 && self.lastFreezeMs != 0 {
                        self.lastFreezeMs = 0
                    }

                    if self.isConnected, self.videoTask != nil {
                        let deltaDrops = snap.droppedFrames >= lastReportedDrops ? snap.droppedFrames - lastReportedDrops : 0
                        lastReportedDrops = snap.droppedFrames
                        let qosJSON = DesktopQoSMessageEncoder.encodeQoSFeedback(
                            rttMs: self.rttMs ?? -1,
                            decodeMs: snap.decodeMs,
                            decodedFps: Int(snap.fps.rounded()),
                            droppedFrames: deltaDrops,
                            queueDepth: snap.queueDepth
                        )
                        self.sendVideoRawString(qosJSON)
                    }
                }
            }
        }
    }

    // MARK: - Internal Bindings

    nonisolated static func shouldAcceptDecoderCallback(
        expectedGeneration: Int,
        currentGeneration: Int,
        expectedStreamEpoch: UInt64,
        currentStreamEpoch: UInt64
    ) -> Bool {
        expectedGeneration == currentGeneration && expectedStreamEpoch == currentStreamEpoch
    }

    private func recordStaleDecoderDrop(expectedGen: Int, expectedEpoch: UInt64, callback: String) {
        guardDiagnostics.recordStaleDecoderCallbackDrop()
        let count = guardDiagnostics.staleDecoderCallbackDrops
        if count == 1 || count % 50 == 0 {
            NSLog(
                "[SmoothDesktopSession] stale_decoder_callback_drop callback=%@ expected_gen=%d current_gen=%d expected_epoch=%llu current_epoch=%llu total_drops=%d",
                callback,
                expectedGen,
                generation,
                expectedEpoch,
                activeDecoderStreamEpoch,
                count
            )
        }
    }

    private func unbindDecoderCallbacks(_ worker: SmoothVideoDecoderWorker) {
        worker.onFirstFrameRendered = nil
        worker.onDimensionsChanged = nil
        worker.onRequestKeyframe = nil
        worker.onCodecDecodeFailureThreshold = nil
    }

    private func bindDecoderCallbacks(_ worker: SmoothVideoDecoderWorker, generation expectedGen: Int, streamEpoch expectedEpoch: UInt64) {
        worker.onFirstFrameRendered = { [weak self] width, height, codec in
            Task { @MainActor [weak self] in
                guard let self else { return }
                guard Self.shouldAcceptDecoderCallback(
                    expectedGeneration: expectedGen,
                    currentGeneration: self.generation,
                    expectedStreamEpoch: expectedEpoch,
                    currentStreamEpoch: self.activeDecoderStreamEpoch
                ) else {
                    self.recordStaleDecoderDrop(expectedGen: expectedGen, expectedEpoch: expectedEpoch, callback: "onFirstFrameRendered")
                    return
                }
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
                self.fallbackConfig = nil
                if !self.isConnected { self.isConnected = true }
                if self.state != .streaming(tier: self.tier) { self.state = .streaming(tier: self.tier) }
                if self.errorMessage != nil { self.errorMessage = nil }
                self.clearConnectDiagnostics()
                self.capturePreviewSnapshotInBackground()
            }
        }

        worker.onDimensionsChanged = { [weak self] width, height in
            Task { @MainActor [weak self] in
                guard let self else { return }
                guard Self.shouldAcceptDecoderCallback(
                    expectedGeneration: expectedGen,
                    currentGeneration: self.generation,
                    expectedStreamEpoch: expectedEpoch,
                    currentStreamEpoch: self.activeDecoderStreamEpoch
                ) else {
                    self.recordStaleDecoderDrop(expectedGen: expectedGen, expectedEpoch: expectedEpoch, callback: "onDimensionsChanged")
                    return
                }
                if width > 0, height > 0 {
                    if self.videoWidth != width { self.videoWidth = width }
                    if self.videoHeight != height { self.videoHeight = height }
                }
            }
        }

        worker.onRequestKeyframe = { [weak self] in
            Task { @MainActor [weak self] in
                guard let self else { return }
                guard Self.shouldAcceptDecoderCallback(
                    expectedGeneration: expectedGen,
                    currentGeneration: self.generation,
                    expectedStreamEpoch: expectedEpoch,
                    currentStreamEpoch: self.activeDecoderStreamEpoch
                ) else {
                    self.recordStaleDecoderDrop(expectedGen: expectedGen, expectedEpoch: expectedEpoch, callback: "onRequestKeyframe")
                    return
                }
                self.connectKeyframeRequests += 1
                self.sendVideoRawString(DesktopQoSMessageEncoder.encodeKeyframeRequest())
            }
        }

        worker.onCodecDecodeFailureThreshold = { [weak self] failedCodec, _ in
            Task { @MainActor [weak self] in
                guard let self else { return }
                guard Self.shouldAcceptDecoderCallback(
                    expectedGeneration: expectedGen,
                    currentGeneration: self.generation,
                    expectedStreamEpoch: expectedEpoch,
                    currentStreamEpoch: self.activeDecoderStreamEpoch
                ) else {
                    self.recordStaleDecoderDrop(expectedGen: expectedGen, expectedEpoch: expectedEpoch, callback: "onCodecDecodeFailureThreshold")
                    return
                }
                guard let config = self.config else { return }
                let fallback: DesktopSessionTier? = {
                    switch failedCodec {
                    case .hevc: return .v2H264
                    case .h264: return .v2JPEG
                    case .jpeg: return .degradedPolling
                    }
                }()
                if let fallback {
                    self.openVideoTier(fallback, config: config, generation: expectedGen)
                }
            }
        }
    }

    private func bindControlCallbacks() {
        controlClient.onRTTChanged = { [weak self] rtt in
            guard let self else { return }
            if self.rttMs != rtt { self.rttMs = rtt }
        }
        controlClient.onClockOffsetChanged = { [weak self] offsetMs in
            guard let self else { return }
            self.decoderWorker?.setClockOffsetMs(offsetMs)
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
            if !enabled && self.controlTakenOver { self.controlTakenOver = false }
        }
        controlClient.onControlRoleChanged = { [weak self] role in
            guard let self else { return }
            if self.viewOnly != role.viewOnly { self.viewOnly = role.viewOnly }
            let takenOver = role.viewOnly && role.reason == "taken_over"
            if self.controlTakenOver != takenOver { self.controlTakenOver = takenOver }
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
        let fallbackCap = PebbleDesktopSession.defaultViewportPixelCap(for: preset)
        let baseW = (preset == .crisp) ? max(config?.maxWidth ?? fallbackCap.width, fallbackCap.width) : (config?.maxWidth ?? fallbackCap.width)
        let baseH = (preset == .crisp) ? max(config?.maxHeight ?? fallbackCap.height, fallbackCap.height) : (config?.maxHeight ?? fallbackCap.height)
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

    // MARK: - Intermediate Connection Diagnostics Helpers

    static func localizedLabel(forServerStage stage: String) -> String? {
        switch stage.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "mesh_resolving":
            return PebbleI18n.t("desktop_stage_mesh_resolving", fallback: "Resolving peer…")
        case "mesh_dialing":
            return PebbleI18n.t("desktop_stage_mesh_dialing", fallback: "Dialing tunnel…")
        case "mesh_stream_handshake":
            return PebbleI18n.t("desktop_stage_mesh_handshake", fallback: "Authenticating & handshaking…")
        case "mesh_fallback_datagram":
            return PebbleI18n.t("desktop_stage_mesh_fallback_datagram", fallback: "Switching to datagram fallback…")
        case "mesh_fallback_ws":
            return PebbleI18n.t("desktop_stage_mesh_fallback_ws", fallback: "Switching to WebSocket fallback…")
        case "capture_starting":
            return PebbleI18n.t("desktop_stage_capture_starting", fallback: "Starting remote capture…")
        case "first_frame_proxied":
            return PebbleI18n.t("desktop_stage_first_frame_proxied", fallback: "Waiting for first frame…")
        case "stall_warning":
            return PebbleI18n.t("desktop_stage_stall_warning", fallback: "Connection is taking longer than usual")
        default:
            return nil
        }
    }

    static func isLoopbackHost(_ rawHost: String) -> Bool {
        let host = rawHost
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .trimmingCharacters(in: CharacterSet(charactersIn: "[]"))
            .lowercased()
        return host == "127.0.0.1" || host == "localhost" || host == "::1" || host.hasPrefix("127.")
    }

    static func isTailscaleHost(_ rawHost: String) -> Bool {
        let host = rawHost
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .trimmingCharacters(in: CharacterSet(charactersIn: "[]"))
            .lowercased()
        if host.hasSuffix(".ts.net") {
            return true
        }
        let parts = host.split(separator: ".")
        if parts.count == 4,
           let a = Int(parts[0]), let b = Int(parts[1]),
           let c = Int(parts[2]), let d = Int(parts[3]),
           a == 100, (64...127).contains(b), (0...255).contains(c), (0...255).contains(d) {
            return true
        }
        return false
    }

    static func isPrivateLANHost(_ rawHost: String) -> Bool {
        let host = rawHost
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .trimmingCharacters(in: CharacterSet(charactersIn: "[]"))
            .lowercased()
        guard !host.isEmpty, !isLoopbackHost(host), !isTailscaleHost(host) else {
            return false
        }
        if host.hasSuffix(".local") || host.hasPrefix("10.") || host.hasPrefix("192.168.") || host.hasPrefix("169.254.") {
            return true
        }
        if host.hasPrefix("172.") {
            let parts = host.split(separator: ".")
            if parts.count == 4, let second = Int(parts[1]), (16...31).contains(second) {
                return true
            }
        }
        if host.contains(":") && (host.hasPrefix("fe80:") || host.hasPrefix("fc") || host.hasPrefix("fd")) {
            return true
        }
        return false
    }

    static func inferInitialConnectRoute(
        hostURL: URL,
        target: String?,
        tunnelSourceURL: String? = nil,
        isCellular: Bool,
        hasLocalHostDaemon: Bool = platformHasLocalHostDaemon
    ) -> String {
        let host = (hostURL.host ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let cleanTarget = (target ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let hasRemoteTarget = !cleanTarget.isEmpty && cleanTarget != "local"
        let cleanTunnel = (tunnelSourceURL ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let loopback = isLoopbackHost(host)

        if loopback && hasLocalHostDaemon && !hasRemoteTarget && cleanTunnel.isEmpty {
            return "local"
        }
        if isCellular {
            return "cellular"
        }
        if !cleanTunnel.isEmpty {
            if cleanTunnel.hasPrefix("tailscale://") {
                return "tailscale"
            }
            if cleanTunnel.hasPrefix("tailcat://") || cleanTunnel.hasPrefix("pebble://mesh") || cleanTunnel.hasPrefix("mesh://") {
                return "tailcat"
            }
            return "ws"
        }
        if loopback {
            // Loopback without a same-host local desktop target (e.g. iOS MobileTunnelBridge
            // or macOS local daemon proxying a remote Mesh peer) must never be hardcoded as "local".
            return "ws"
        }
        if isTailscaleHost(host) {
            return "tailscale"
        }
        if isPrivateLANHost(host) {
            return "lan-direct"
        }
        return "ws"
    }

    static func resolveServerConnectRoute(
        currentRoute: String,
        serverRoute: String,
        serverTransport: String = "",
        isCellular: Bool,
        isRemoteTunnel: Bool
    ) -> String {
        let cleanRoute = serverRoute.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let cleanTransport = serverTransport.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let candidate: String = {
            if !cleanRoute.isEmpty { return cleanRoute }
            switch cleanTransport {
            case "relay": return "relay"
            case "cellular": return "cellular"
            case "tailscale": return "tailscale"
            case "tailcat": return "tailcat"
            case "wan": return "wan-direct"
            case "lan": return "lan-direct"
            case "local": return "local"
            default: return ""
            }
        }()

        let fallback = currentRoute.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if candidate == "relay" {
            return "relay"
        }
        let isLocalOrLAN = candidate.isEmpty || candidate == "local" || candidate == "lan" || candidate == "lan-direct"
        if isCellular {
            if isLocalOrLAN || candidate == "ws" || candidate == "wan" || candidate == "wan-direct" {
                return "cellular"
            }
            return candidate
        }
        if isRemoteTunnel && candidate == "local" {
            return fallback.isEmpty || fallback == "local" ? "ws" : fallback
        }
        if !candidate.isEmpty {
            return candidate
        }
        return fallback.isEmpty ? "ws" : fallback
    }

    private var isCurrentSessionRemoteTunnel: Bool {
        if let tunnel = tunnelSourceURL?.trimmingCharacters(in: .whitespacesAndNewlines), !tunnel.isEmpty {
            return true
        }
        if let target = config?.target?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(),
           !target.isEmpty, target != "local" {
            return true
        }
        if let host = config?.hostURL.host, Self.isLoopbackHost(host), !platformHasLocalHostDaemon {
            return true
        }
        return false
    }

    private func startConnectDiagnostics(for config: PebbleDesktopConnectionConfig, tier: DesktopSessionTier, generation gen: Int) {
        connectStartedAt = ProcessInfo.processInfo.systemUptime
        connectTraceId = String(format: "%08x", UInt32.random(in: 0...UInt32.max))
        connectRoute = Self.inferInitialConnectRoute(
            hostURL: config.hostURL,
            target: config.target,
            tunnelSourceURL: tunnelSourceURL,
            isCellular: networkPathMonitor.state.isCellular
        )
        connectWsOpen = false
        connectVideoReady = false
        connectCodecConfigReady = false
        connectBinaryPackets = 0
        connectKeyFrames = 0
        connectKeyframeRequests = 0
        connectSteps = []
        recordConnectStep(
            label: PebbleI18n.t("desktop_state_connecting", fallback: "Connecting…"),
            detail: Self.label(for: tier)
        )
        publishConnectDiagnostics()
        startConnectDiagTicker(generation: gen)
    }

    private func handleServerConnectStage(_ stage: String, detail: String, route: String = "", transport: String = "") {
        let cleanStage = stage.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !cleanStage.isEmpty else { return }
        if !route.isEmpty || !transport.isEmpty {
            connectRoute = Self.resolveServerConnectRoute(
                currentRoute: connectRoute,
                serverRoute: route,
                serverTransport: transport,
                isCellular: networkPathMonitor.state.isCellular,
                isRemoteTunnel: isCurrentSessionRemoteTunnel
            )
        }
        lastServerStage = cleanStage
        if cleanStage == "capture_starting" || cleanStage == "first_frame_proxied" {
            isWaitingFirstFrame = true
        }
        let isWarn = cleanStage == "stall_warning" || cleanStage.contains("fallback")
        let label = Self.localizedLabel(forServerStage: cleanStage) ?? cleanStage
        recordConnectStep(label: label, detail: detail, isWarning: isWarn)
        publishConnectDiagnostics()
    }

    private func recordConnectStep(label: String, detail: String = "", isWarning: Bool = false) {
        let now = ProcessInfo.processInfo.systemUptime
        let elapsedMs = connectStartedAt > 0 ? max(0, Int(((now - connectStartedAt) * 1000.0).rounded())) : 0
        connectSteps.append(PebbleConnectStep(elapsedMs: elapsedMs, label: label, detail: detail, isWarning: isWarning))
        if connectSteps.count > 24 {
            connectSteps.removeFirst(connectSteps.count - 24)
        }
    }

    private func publishConnectDiagnostics() {
        guard !hasLiveVideoFrame, connectStartedAt > 0 else { return }
        let elapsed = max(0, ProcessInfo.processInfo.systemUptime - connectStartedAt)
        let substatus: String = {
            if let stageLabel = Self.localizedLabel(forServerStage: lastServerStage) {
                return stageLabel
            }
            if case .reconnecting(_, let attempt) = state {
                let base = PebbleI18n.t("desktop_state_reconnecting", fallback: "Reconnecting…")
                return attempt > 1 ? "\(base) (#\(attempt))" : base
            }
            if isWaitingFirstFrame {
                return PebbleI18n.t("desktop_state_waiting_frame", fallback: "Waiting for first frame…")
            }
            return PebbleI18n.t("desktop_state_connecting", fallback: "Connecting…")
        }()
        let stallHint: String = {
            guard elapsed >= 2.5 else { return "" }
            if !connectWsOpen {
                return PebbleI18n.t("desktop_stage_mesh_dialing", fallback: "Dialing tunnel…")
            }
            if !connectCodecConfigReady {
                return PebbleI18n.t("desktop_stage_capture_starting", fallback: "Starting remote capture…")
            }
            return PebbleI18n.t("desktop_state_waiting_frame", fallback: "Waiting for first frame…")
        }()
        connectDiagnostics = PebbleConnectDiagnostics(
            traceId: connectTraceId,
            target: config?.target ?? "local",
            route: connectRoute,
            tier: tier.rawValue,
            substatus: substatus,
            elapsedSec: elapsed,
            wsOpen: connectWsOpen,
            videoReady: connectVideoReady,
            codecConfigReady: connectCodecConfigReady,
            binaryPackets: connectBinaryPackets,
            keyFrames: connectKeyFrames,
            droppedNonKey: 0,
            formatDescNilDrops: 0,
            layerNilDrops: 0,
            keyframeRequestsSent: connectKeyframeRequests,
            lastServerStage: lastServerStage,
            stallHint: stallHint,
            steps: connectSteps
        )
    }

    private func startConnectDiagTicker(generation gen: Int) {
        diagTickerTask?.cancel()
        diagTickerTask = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 500_000_000)
                guard let self, !Task.isCancelled, self.generation == gen, !self.hasLiveVideoFrame else { break }
                self.publishConnectDiagnostics()
            }
        }
    }

    private func stopConnectDiagTicker() {
        diagTickerTask?.cancel()
        diagTickerTask = nil
    }

    private func clearConnectDiagnostics() {
        stopConnectDiagTicker()
        connectStartedAt = 0
        connectWsOpen = false
        connectVideoReady = false
        connectCodecConfigReady = false
        connectBinaryPackets = 0
        connectKeyFrames = 0
        connectKeyframeRequests = 0
        connectSteps = []
        if isWaitingFirstFrame { isWaitingFirstFrame = false }
        if !lastServerStage.isEmpty { lastServerStage = "" }
        if connectDiagnostics != nil { connectDiagnostics = nil }
    }
}
