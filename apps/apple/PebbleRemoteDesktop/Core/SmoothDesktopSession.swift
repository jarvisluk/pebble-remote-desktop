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

// MARK: - Canonical Video Decoder, Preview Cache & Control Client (from PebbleDesktopKit)

typealias SmoothDesktopPreviewCache = PebbleDesktopPreviewCache
typealias SmoothVideoDecoderWorker = PebbleVideoDecoderWorker

// MARK: - Fatal Video Error Classifier

struct SmoothDesktopParsedVideoError: Equatable, Sendable {
    let code: String
    let message: String
    let isFatal: Bool
}

enum SmoothDesktopSessionErrorClassifier {
    static let fatalErrorCodes: Set<String> = [
        "screen_recording_denied",
        "permission_denied",
        "unsupported_slot",
        "unauthorized",
        "forbidden",
        "fatal_error",
        "target_offline",
        "too_many_viewers",
        "peer_view_disabled",
        "self_control_blocked",
    ]

    static func parseServerTextMessage(_ text: String) -> SmoothDesktopParsedVideoError? {
        guard text.contains("\"error\"")
            || text.contains("\"connect_stage\"")
            || text.contains("\"target_state\"")
            || text.contains("\"fatal_error\"")
            || text.contains("\"permissionRequired\"")
            || text.contains("\"screen_recording_denied\"") else {
            return nil
        }
        guard let data = text.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let msgType = (obj["type"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() else {
            return nil
        }

        switch msgType {
        case "error":
            let rawCode = ((obj["code"] as? String) ?? (obj["errorCode"] as? String) ?? "")
                .trimmingCharacters(in: .whitespacesAndNewlines)
                .lowercased()
            let rawMessage = ((obj["error"] as? String) ?? (obj["message"] as? String) ?? (obj["detail"] as? String) ?? "")
                .trimmingCharacters(in: .whitespacesAndNewlines)
            let retryable = obj["retryable"] as? Bool
            let permissionRequired = (obj["permissionRequired"] as? Bool) == true
            let effectiveCode = rawCode.isEmpty && permissionRequired ? "screen_recording_denied" : rawCode
            let fatal = permissionRequired
                || retryable == false
                || isFatalCodeOrMessage(code: effectiveCode, message: rawMessage)
            let display = humanReadableMessage(rawMessage: rawMessage, code: effectiveCode)
            return SmoothDesktopParsedVideoError(code: effectiveCode, message: display, isFatal: fatal)

        case "connect_stage":
            let stage = ((obj["stage"] as? String) ?? "")
                .trimmingCharacters(in: .whitespacesAndNewlines)
                .lowercased()
            guard stage == "fatal_error" else { return nil }
            let rawCode = ((obj["errorCode"] as? String) ?? (obj["code"] as? String) ?? "fatal_error")
                .trimmingCharacters(in: .whitespacesAndNewlines)
                .lowercased()
            let rawMessage = ((obj["error"] as? String) ?? (obj["message"] as? String) ?? (obj["detail"] as? String) ?? "")
                .trimmingCharacters(in: .whitespacesAndNewlines)
            let display = humanReadableMessage(rawMessage: rawMessage, code: rawCode)
            return SmoothDesktopParsedVideoError(code: rawCode, message: display, isFatal: true)

        case "target_state":
            let stateStr = ((obj["state"] as? String) ?? "")
                .trimmingCharacters(in: .whitespacesAndNewlines)
                .lowercased()
            let rawCode = ((obj["code"] as? String) ?? (obj["errorCode"] as? String) ?? "")
                .trimmingCharacters(in: .whitespacesAndNewlines)
                .lowercased()
            let rawMessage = ((obj["error"] as? String) ?? (obj["message"] as? String) ?? (obj["detail"] as? String) ?? "")
                .trimmingCharacters(in: .whitespacesAndNewlines)
            let permissionRequired = (obj["permissionRequired"] as? Bool) == true || stateStr == "permission_denied"
            let isOffline = stateStr == "offline"
            guard permissionRequired || isOffline || !rawCode.isEmpty || !rawMessage.isEmpty else {
                return nil
            }
            let effectiveCode: String = {
                if !rawCode.isEmpty { return rawCode }
                if permissionRequired { return "screen_recording_denied" }
                if isOffline { return "target_offline" }
                return ""
            }()
            let retryable = obj["retryable"] as? Bool
            let fatal = permissionRequired
                || isOffline
                || retryable == false
                || isFatalCodeOrMessage(code: effectiveCode, message: rawMessage)
            let display = humanReadableMessage(rawMessage: rawMessage, code: effectiveCode)
            return SmoothDesktopParsedVideoError(code: effectiveCode, message: display, isFatal: fatal)

        default:
            return nil
        }
    }

    static func classifyClose(
        closeCode: URLSessionWebSocketTask.CloseCode,
        reason: Data?,
        existingErrorMessage: String?
    ) -> SmoothDesktopParsedVideoError? {
        let reasonStr = reason
            .flatMap { String(data: $0, encoding: .utf8) }?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let reasonLower = reasonStr.lowercased()
        let existingTrimmed = existingErrorMessage?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""

        let isPolicyViolation = (closeCode == .policyViolation)
        let reasonIsFatal = isFatalCodeOrMessage(code: reasonLower, message: reasonStr)
        let existingIsFatal = !existingTrimmed.isEmpty && isFatalCodeOrMessage(code: "", message: existingTrimmed)

        guard isPolicyViolation || reasonIsFatal || existingIsFatal else {
            return nil
        }

        let effectiveCode: String = {
            if !reasonLower.isEmpty { return reasonLower }
            if isPolicyViolation { return "policy_violation" }
            return ""
        }()

        let message: String = {
            if !existingTrimmed.isEmpty && existingTrimmed.lowercased() != effectiveCode {
                return existingTrimmed
            }
            return humanReadableMessage(rawMessage: reasonStr, code: effectiveCode)
        }()

        return SmoothDesktopParsedVideoError(code: effectiveCode, message: message, isFatal: true)
    }

    static func isFatalCodeOrMessage(code: String, message: String) -> Bool {
        let normalizedCode = code.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if !normalizedCode.isEmpty && fatalErrorCodes.contains(normalizedCode) {
            return true
        }
        let lowerMsg = message.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if lowerMsg.contains("fatal_error") || lowerMsg.contains("unsupported_slot") {
            return true
        }
        if case .fatal = DesktopSessionFSM.classifyError(message, code: normalizedCode.isEmpty ? nil : normalizedCode) {
            return true
        }
        return false
    }

    static func humanReadableMessage(rawMessage: String, code: String) -> String {
        let trimmedMsg = rawMessage.trimmingCharacters(in: .whitespacesAndNewlines)
        let normalizedCode = code.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if !trimmedMsg.isEmpty && trimmedMsg.lowercased() != normalizedCode {
            return trimmedMsg
        }
        switch normalizedCode {
        case "screen_recording_denied":
            return "Screen Recording permission is required on the remote host."
        case "permission_denied":
            return "Permission denied by the remote host."
        case "unsupported_slot":
            return "Requested desktop display slot is not supported by the remote host."
        case "unauthorized":
            return "Authentication failed or pairing expired. Please re-pair with the remote host."
        case "forbidden":
            return "Access forbidden by the remote host."
        case "target_offline":
            return "Target desktop is offline."
        case "too_many_viewers":
            return "Too many active viewers connected to the remote host."
        case "peer_view_disabled":
            return "Remote desktop viewing is disabled on this host."
        case "self_control_blocked":
            return "Cannot connect a host to itself."
        case "fatal_error":
            return "Remote desktop stream failed with a fatal error."
        case "policy_violation":
            return "Connection rejected by remote host (policy violation)."
        default:
            if !trimmedMsg.isEmpty { return trimmedMsg }
            if !normalizedCode.isEmpty { return normalizedCode }
            return "Desktop stream error"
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

    let controlClient = PebbleDesktopKit.DesktopControlClient()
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
            onClose: { [weak self] closeCode, reason in
                Task { @MainActor [weak self] in
                    guard let self, self.generation == gen, self.videoTask === ws else { return }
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
                        if let parsed = SmoothDesktopSessionErrorClassifier.parseServerTextMessage(text) {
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

    private func failSession(message: String, generation gen: Int) {
        guard self.generation == gen else { return }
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
