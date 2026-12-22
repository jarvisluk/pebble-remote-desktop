import Combine
import PebbleDesktopKit
import SwiftUI

struct RemoteDesktopView: View {
    @EnvironmentObject var client: RemoteClient
    var hostKeyOverride: String? = nil
    @Binding var isFullscreen: Bool
    var onOpenAutofill: () -> Void
    var onExitSession: (() -> Void)? = nil

    private var resolvedHostName: String {
        if let active = client.activeComputerName, !active.isEmpty {
            return active
        }
        guard let raw = client.hostInfo?.hostname, !raw.isEmpty else {
            return URL(string: client.hostURLString)?.host ?? "Remote Host"
        }
        return raw.hasSuffix(".local") ? String(raw.dropLast(6)) : raw
    }

    private var resolvedWindowHostKey: String {
        if let hostKeyOverride, !hostKeyOverride.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return DesktopWindowSizing.normalizeHostKey(hostKeyOverride)
        }
        if let active = client.activeComputerName, !active.isEmpty {
            return DesktopWindowSizing.normalizeHostKey(active)
        }
        if let host = client.hostInfo?.hostname, !host.isEmpty {
            return DesktopWindowSizing.normalizeHostKey(host)
        }
        return DesktopWindowSizing.normalizeHostKey(URL(string: client.hostURLString)?.host ?? client.hostURLString)
    }

    var body: some View {
        RemoteDesktopStageContent(
            session: client.desktopSession,
            hostKey: resolvedWindowHostKey,
            hostName: resolvedHostName,
            targetName: client.activeDesktopTarget ?? "local",
            isGuestViewer: client.isGuestViewerSession,
            guestViewerSession: client.guestViewerSessionInfo,
            isFullscreen: $isFullscreen,
            onToggleAudio: { enabled in client.setRemoteAudioEnabled(enabled) },
            onReconnect: { client.reconnect() },
            onOpenAutofill: onOpenAutofill,
            onExitSession: onExitSession,
            diagnosticsSheetBuilder: {
                AnyView(
                    NavigationStack {
                        DiagnosticsView(isModal: true)
                            .environmentObject(client)
                    }
                )
            }
        )
    }
}

private struct StageZoomSnapshot: Equatable {
    let isZoomed: Bool
    let scaleBucket: Int

    init(viewport: DesktopViewportState) {
        self.isZoomed = viewport.isZoomed
        self.scaleBucket = Int((viewport.scale * 20).rounded())
    }

    var scale: CGFloat {
        CGFloat(scaleBucket) / 20.0
    }
}

private struct StageResolution: Equatable {
    let width: Int
    let height: Int
}

/// Decoupled stage host that deliberately avoids `@ObservedObject var session` AND `@EnvironmentObject var client`
/// so high-frequency video telemetry and background REST/mDNS refreshes never invalidate the video stage or toolbar.
private struct RemoteDesktopStageContent: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    let session: SmoothDesktopSession
    let hostKey: String
    let hostName: String
    let targetName: String
    let isGuestViewer: Bool
    let guestViewerSession: GuestSessionResponse?
    @Binding var isFullscreen: Bool
    var onToggleAudio: (Bool) -> Void
    var onReconnect: () -> Void
    var onOpenAutofill: () -> Void
    var onExitSession: (() -> Void)?
    var diagnosticsSheetBuilder: () -> AnyView

    @State private var isStageActive: Bool
    @State private var isConnected: Bool
    @State private var isViewOnly: Bool
    @State private var sessionErrorMessage: String?
    @State private var zoomSnapshot: StageZoomSnapshot
    @State private var stageResolution: StageResolution
    @State private var showKeyboardBar = ProcessInfo.processInfo.arguments.contains("--show-keybar")
    @State private var isDrawerOpen = false
    @AppStorage("pebble.desktop.edgeSide") private var edgeSideRaw: String = PebbleStageEdgeSide.trailing.rawValue
    @State private var showDiagnosticsSheet = false

    private let hudInk = Color(hex: "#f3f1ee")
    private let hudBorder = Color.white.opacity(0.14)
    private let stageAccent = Color(hex: "#7CB0E4")

    init(
        session: SmoothDesktopSession,
        hostKey: String,
        hostName: String,
        targetName: String,
        isGuestViewer: Bool = false,
        guestViewerSession: GuestSessionResponse? = nil,
        isFullscreen: Binding<Bool>,
        onToggleAudio: @escaping (Bool) -> Void,
        onReconnect: @escaping () -> Void,
        onOpenAutofill: @escaping () -> Void,
        onExitSession: (() -> Void)?,
        diagnosticsSheetBuilder: @escaping () -> AnyView
    ) {
        self.session = session
        self.hostKey = hostKey
        self.hostName = hostName
        self.targetName = targetName
        self.isGuestViewer = isGuestViewer
        self.guestViewerSession = guestViewerSession
        self._isFullscreen = isFullscreen
        self.onToggleAudio = onToggleAudio
        self.onReconnect = onReconnect
        self.onOpenAutofill = onOpenAutofill
        self.onExitSession = onExitSession
        self.diagnosticsSheetBuilder = diagnosticsSheetBuilder
        self._isStageActive = State(initialValue: Self.stageActive(for: session.state))
        self._isConnected = State(initialValue: session.isConnected)
        self._isViewOnly = State(initialValue: session.viewOnly)
        self._sessionErrorMessage = State(initialValue: session.errorMessage)
        self._zoomSnapshot = State(initialValue: StageZoomSnapshot(viewport: session.viewport))
        let initialWidth: Int
        let initialHeight: Int
        if session.videoWidth > 0, session.videoHeight > 0 {
            initialWidth = session.videoWidth
            initialHeight = session.videoHeight
        } else if let active = session.displays.first(where: { $0.id == session.activeDisplayId }) ?? session.displays.first,
                  active.width > 0, active.height > 0 {
            initialWidth = active.width
            initialHeight = active.height
        } else {
            initialWidth = 0
            initialHeight = 0
        }
        self._stageResolution = State(initialValue: StageResolution(width: initialWidth, height: initialHeight))
    }

    private static func stageActive(for state: DesktopSessionState) -> Bool {
        switch state {
        case .streaming, .connecting, .reconnecting:
            return true
        case .idle, .failed:
            return false
        }
    }

    private var shortHostName: String {
        hostName
    }

    private var edgeSide: PebbleStageEdgeSide {
        PebbleStageEdgeSide(rawValue: edgeSideRaw) ?? .trailing
    }

    private func toggleEdgeSide() {
        edgeSideRaw = (edgeSide == .trailing ? PebbleStageEdgeSide.leading : .trailing).rawValue
    }

    private func handleExit() {
        isDrawerOpen = false
        showDiagnosticsSheet = false
        if let onExitSession {
            onExitSession()
        } else {
            dismiss()
        }
    }

    private func handleWindowFullScreenChanged(_ fullScreen: Bool) {
        isFullscreen = fullScreen
    }

    private var stageStatusTone: PebbleStageStatusTone {
        if !isStageActive { return .offline }
        if !isConnected { return .connecting }
        if isViewOnly { return .alert }
        return .connected
    }

    var body: some View {
        ZStack {
            Color.black.ignoresSafeArea()

            if isStageActive {
                SmoothHardwareDesktopView(session: session)
                    .pebbleDesktopStageSafeArea(isFullScreen: isFullscreen)

                if !isConnected {
                    StageConnectingBanner(
                        session: session,
                        stageAccent: stageAccent,
                        hudInk: hudInk
                    )
                    .transition(.opacity)
                }
            } else {
                emptyStageView
            }

            PebbleStageChromeLayout(
                isZoomed: zoomSnapshot.isZoomed,
                zoomScale: zoomSnapshot.scale,
                onResetZoom: {
                    zoomSnapshot = StageZoomSnapshot(viewport: DesktopViewportState())
                    session.resetZoom()
                },
                isDrawerOpen: $isDrawerOpen,
                edgeSide: edgeSide,
                statusTone: stageStatusTone,
                accentColor: stageAccent,
                inkColor: hudInk,
                healthProvider: {
                    let connState: String = {
                        switch session.state {
                        case .streaming: return "streaming"
                        case .reconnecting: return "reconnecting"
                        case .connecting: return "connecting"
                        case .failed: return "error"
                        case .idle: return "disconnected"
                        }
                    }()
                    return PebbleDesktopHealthMetrics(
                        connectionState: connState,
                        fps: session.fps,
                        rttMs: Double(session.rttMs ?? 0),
                        bitrateKbps: Double(session.liveBitrateKbps),
                        totalDroppedFrames: Int(session.frameDropCount),
                        stallGapMs: Double(session.lastFreezeMs),
                        codecLabel: session.codecLabel,
                        isIdleFrame: false,
                        isLowQuality: session.preset == .lowLatency
                    )
                },
                onLowerQuality: {
                    session.setPreset(.lowLatency)
                },
                onRefreshStream: {
                    session.refreshStream()
                },
                compactTopPill: nil,
                isKeyboardOpen: showKeyboardBar,
                onEdgeSideChange: { next in
                    edgeSideRaw = next.rawValue
                },
                onLongPressPill: {
                    showKeyboardBar = true
                },
                topBanner: {
                    if isGuestViewer, let guest = guestViewerSession {
                        let statusText: String = {
                            if guest.isPreempted {
                                return PebbleI18n.t(GuestErrorCode.controlPreempted.rawValue)
                            }
                            if guest.isPaused {
                                return PebbleI18n.t(GuestErrorCode.hostPaused.rawValue)
                            }
                            if !guest.capabilities.allowInput || isViewOnly {
                                return PebbleI18n.t("guest_clipboard_guest_to_host")
                            }
                            return PebbleI18n.t("guest_control_bar_title")
                        }()
                        HStack(spacing: 8) {
                            Image(systemName: guest.isPreempted || guest.isPaused ? "pause.circle.fill" : "shield.checkmark.fill")
                                .font(AppFont.font(.caption, weight: .semibold))
                                .foregroundStyle(guest.isPreempted || guest.isPaused ? Color(hex: "#F59E0B") : stageAccent)
                            Text(statusText)
                                .font(PebbleTheme.captionFont(.semibold))
                                .foregroundStyle(hudInk)
                                .lineLimit(1)
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 6)
                        .pebbleStageGlassCapsule()
                    } else if isViewOnly && isConnected {
                        HStack(spacing: 10) {
                            Image(systemName: "eye.fill")
                                .font(AppFont.font(.caption, weight: .semibold))
                                .foregroundStyle(Color(hex: "#F59E0B"))
                            Text("View-only mode")
                                .font(PebbleTheme.captionFont(.semibold))
                                .foregroundStyle(hudInk)
                            Button("Take over") {
                                isViewOnly = false
                                session.setViewOnly(false)
                            }
                            .font(PebbleTheme.captionFont(.semibold))
                            .foregroundStyle(Color(hex: "#111110"))
                            .padding(.horizontal, 10)
                            .padding(.vertical, 6)
                            .frame(minHeight: platformMinHitTarget)
                            .background(stageAccent, in: Capsule())
                            .buttonStyle(PebblePressButtonStyle())
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 6)
                        .pebbleStageGlassCapsule()
                    }
                },
                keyboardOverlay: {
                    Group {
                        if showKeyboardBar {
                            SmoothMobileKeyBar(
                                session: session,
                                showTextInput: true,
                                onDismiss: { showKeyboardBar = false }
                            )
                            .transition(.move(edge: .bottom).combined(with: .opacity))
                        }
                    }
                    .animation(
                        PebbleMotion.resolved(PebbleMotion.panel, reduceMotion: reduceMotion),
                        value: showKeyboardBar
                    )
                },
                drawerContent: { isCompact in
                    StageControlCenterDrawer(
                        session: session,
                        hostName: shortHostName,
                        isCompact: isCompact,
                        stageAccent: stageAccent,
                        hudInk: hudInk,
                        showKeyboardBar: $showKeyboardBar,
                        edgeSide: edgeSide,
                        onToggleEdgeSide: toggleEdgeSide,
                        onToggleAudio: onToggleAudio,
                        onOpenDiagnostics: {
                            isDrawerOpen = false
                            showDiagnosticsSheet = true
                        },
                        onOpenAutofill: {
                            isDrawerOpen = false
                            onOpenAutofill()
                        },
                        onCloseDrawer: {
                            isDrawerOpen = false
                        },
                        onExit: onExitSession != nil ? handleExit : nil
                    )
                }
            )
        }
        .pebbleHideSystemOverlays()
        .pebbleDesktopWindowFit(
            hostKey: hostKey,
            videoWidth: stageResolution.width,
            videoHeight: stageResolution.height,
            onFullScreenChanged: handleWindowFullScreenChanged
        )
        .onReceive(session.$state.map(Self.stageActive(for:)).removeDuplicates()) { active in
            isStageActive = active
        }
        .onReceive(session.$isConnected.removeDuplicates()) { connected in
            isConnected = connected
        }
        .onReceive(session.$viewOnly.removeDuplicates()) { ro in
            isViewOnly = ro
        }
        .onReceive(session.$errorMessage.removeDuplicates()) { err in
            sessionErrorMessage = err
        }
        .onReceive(session.$viewport.map(StageZoomSnapshot.init(viewport:)).removeDuplicates()) { snap in
            zoomSnapshot = snap
        }
        .onReceive(
            Publishers.CombineLatest(session.$videoWidth, session.$videoHeight)
                .map { StageResolution(width: $0, height: $1) }
                .removeDuplicates()
        ) { res in
            if res.width > 0, res.height > 0 {
                stageResolution = res
            }
        }
        .onReceive(
            Publishers.CombineLatest(session.$displays, session.$activeDisplayId)
                .map { displays, activeId -> StageResolution in
                    let active = displays.first(where: { $0.id == activeId }) ?? displays.first
                    return StageResolution(width: active?.width ?? 0, height: active?.height ?? 0)
                }
                .removeDuplicates()
        ) { res in
            if (stageResolution.width <= 0 || stageResolution.height <= 0), res.width > 0, res.height > 0 {
                stageResolution = res
            }
        }
        .sheet(isPresented: $showDiagnosticsSheet) {
            diagnosticsSheetBuilder()
                .pebbleSheetDetentsMediumLarge()
        }
        .onAppear {
            ClientDiagnosticsLogger.shared.log(
                "info",
                category: "desktop",
                "desktop_stage_appear",
                fields: ["target": targetName]
            )
        }
        .onDisappear {
            ClientDiagnosticsLogger.shared.log(
                "info",
                category: "desktop",
                "desktop_stage_disappear",
                fields: ["target": targetName]
            )
        }
    }

    private var emptyStageView: some View {
        VStack(spacing: 16) {
            PebbleMascotView(
                size: 64,
                mood: sessionErrorMessage != nil ? .error : .idle
            )

            VStack(spacing: 4) {
                Text(sessionErrorMessage != nil ? "Connection Interrupted" : "Session Paused")
                    .font(PebbleTheme.titleFont(.bold))
                    .foregroundStyle(hudInk)

                if let err = sessionErrorMessage, !err.isEmpty {
                    Text(err)
                        .font(PebbleTheme.captionFont())
                        .foregroundStyle(PebbleTheme.danger)
                        .multilineTextAlignment(.center)
                        .padding(.horizontal, 20)
                }
            }

            HStack(spacing: 10) {
                PebblePrimaryButton("Reconnect", systemImage: "arrow.clockwise", tint: stageAccent) {
                    isStageActive = true
                    onReconnect()
                }

                if onExitSession != nil {
                    Button("Back to Computers") {
                        handleExit()
                    }
                    .buttonStyle(.bordered)
                    .buttonBorderShape(.capsule)
                    .controlSize(platformControlSize)
                    .tint(hudInk)
                    .frame(minHeight: platformMinHitTarget)
                    .contentShape(Capsule())
                }
            }
        }
        .padding(24)
        .background(Color(hex: "#171717"), in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous).stroke(hudBorder, lineWidth: 1))
        .padding(24)
    }
}

// MARK: - Isolated Stage Controls (Zero Telemetry Re-Render Contention)

/// Completely stateless exit button so high-frequency stream updates never cancel or delay taps.
private struct StageExitButton: View {
    let isCompact: Bool
    let hudInk: Color
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            if isCompact {
                Image(systemName: "chevron.left")
                    .font(AppFont.font(.secondary, weight: .semibold))
                    .foregroundStyle(hudInk)
                    .frame(width: platformStageControlSize, height: platformStageControlSize)
                    .pebbleStageGlassCircle()
                    .contentShape(Circle())
            } else {
                HStack(spacing: 4) {
                    Image(systemName: "chevron.left")
                        .font(AppFont.font(.caption, weight: .semibold))
                    Text("Computers")
                        .font(PebbleTheme.captionFont(.semibold))
                }
                .foregroundStyle(hudInk)
                .padding(.horizontal, 10)
                .frame(height: platformStageControlSize)
                .pebbleStageGlassCapsule()
                .contentShape(Capsule())
            }
        }
        .buttonStyle(PebblePressButtonStyle())
        .accessibilityLabel("Back to Computers")
    }
}

/// Isolated telemetry pill — the ONLY view on the stage that updates when FPS/RTT ticks.
private struct StageTelemetryPillButton: View {
    let session: SmoothDesktopSession
    let hostName: String
    let isCompact: Bool
    let stageAccent: Color
    let hudInk: Color
    let onTap: () -> Void

    @State private var isConnected: Bool
    @State private var roundedFPS: Int
    @State private var rttMs: Int?
    @State private var viewOnly: Bool
    @State private var showPopover = false
    @State private var decodeMs: Double
    @State private var frameLatencyMs: Double?
    @State private var bitrateExactKbps: Double
    @State private var decodedFrames: UInt64
    @State private var droppedFrames: UInt64
    @State private var videoReadyMeta: DesktopVideoReadyMeta?
    @State private var codecLabel: String

    init(
        session: SmoothDesktopSession,
        hostName: String,
        isCompact: Bool,
        stageAccent: Color,
        hudInk: Color,
        onTap: @escaping () -> Void
    ) {
        self.session = session
        self.hostName = hostName
        self.isCompact = isCompact
        self.stageAccent = stageAccent
        self.hudInk = hudInk
        self.onTap = onTap
        self._isConnected = State(initialValue: session.isConnected)
        self._roundedFPS = State(initialValue: Int(session.fps.rounded()))
        self._rttMs = State(initialValue: session.rttMs)
        self._viewOnly = State(initialValue: session.viewOnly)
        self._decodeMs = State(initialValue: session.decodeMs)
        self._frameLatencyMs = State(initialValue: session.frameLatencyMs)
        self._bitrateExactKbps = State(initialValue: session.liveBitrateExactKbps)
        self._decodedFrames = State(initialValue: session.decodedFrameCount)
        self._droppedFrames = State(initialValue: session.frameDropCount)
        self._videoReadyMeta = State(initialValue: session.videoReadyMeta)
        self._codecLabel = State(initialValue: session.codecLabel)
    }

    private var lossPercent: Double? {
        DesktopTelemetryDetailFormat.lossPercentValue(decoded: decodedFrames, dropped: droppedFrames)
    }

    private var healthLevel: DesktopStreamHealthLevel {
        DesktopTelemetryDetailFormat.healthLevel(
            live: isConnected,
            fps: roundedFPS,
            rttMs: rttMs,
            lossPercent: lossPercent
        )
    }

    private var healthColor: Color {
        switch healthLevel {
        case .healthy: return PebbleTheme.success
        case .warning: return PebbleTheme.warning
        case .degraded: return PebbleTheme.danger
        case .offline: return .secondary
        }
    }

    private var telemetryCompact: String {
        if let badge = DesktopTelemetryDetailFormat.frameLatencyBadgeText(frameLatencyMs, live: isConnected) {
            return "\(roundedFPS) FPS · \(badge)"
        }
        return "\(roundedFPS) FPS"
    }

    private var codecModeLabel: String {
        DesktopTelemetryDetailFormat.codecModeText(
            rawCodec: videoReadyMeta?.codec.isEmpty == false ? (videoReadyMeta?.codec ?? "") : codecLabel,
            codecMode: videoReadyMeta?.codecMode ?? ""
        )
    }

    private var captureLabel: String {
        DesktopTelemetryDetailFormat.captureBackendText(
            rawBackend: videoReadyMeta?.backend ?? "",
            captureBackend: videoReadyMeta?.captureBackend ?? ""
        )
    }

    private var codecPipelineLabel: String {
        let hwDecode = DesktopTelemetryDetailFormat.hardwareDecodeSupported(for: codecModeLabel)
        return DesktopTelemetryDetailFormat.codecPipelineText(
            hwEncode: videoReadyMeta?.hwEncode,
            hwDecode: hwDecode,
            hwEncodeLabel: diagLocalized("deskInfoHWEnc", fallback: "HW Enc"),
            swEncodeLabel: diagLocalized("deskInfoSWEnc", fallback: "SW Enc"),
            hwDecodeLabel: diagLocalized("deskInfoHWDec", fallback: "HW Dec"),
            swDecodeLabel: diagLocalized("deskInfoSWDec", fallback: "SW Dec")
        )
    }

    private var channelLabel: String {
        let kind = DesktopTelemetryDetailFormat.classifyChannel(
            transportClass: videoReadyMeta?.transportClass ?? "",
            backend: videoReadyMeta?.backend ?? ""
        )
        let fallback: String = {
            switch kind {
            case .lanQUIC: return "QUIC LAN Direct"
            case .lanUDP: return "UDP LAN Direct"
            case .tailscale: return "Tailscale Direct"
            case .wanDirect: return "WAN Direct"
            case .relay: return "Encrypted Relay"
            case .local: return "Local Loopback"
            case .unknown: return "Encrypted Channel"
            }
        }()
        return diagLocalized("deskInfoChannel_\(kind.rawValue)", fallback: fallback)
    }

    var body: some View {
        Button {
            showPopover.toggle()
        } label: {
            HStack(spacing: 5) {
                Circle()
                    .fill(healthColor)
                    .frame(width: 6, height: 6)
                Text(hostName)
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(hudInk)
                    .lineLimit(1)
                    .truncationMode(.tail)
                if isConnected {
                    Text(telemetryCompact)
                        .font(AppFont.mono(.caption, weight: .semibold))
                        .foregroundStyle(stageAccent)
                        .lineLimit(1)
                        .fixedSize(horizontal: true, vertical: false)
                        .pebbleNumericTransition()
                }
                if viewOnly {
                    Image(systemName: "eye")
                        .font(AppFont.font(.caption, weight: .semibold))
                        .foregroundStyle(PebbleTheme.warning)
                }
            }
            .padding(.horizontal, 10)
            .frame(height: platformStageControlSize)
            .pebbleStageGlassCapsule()
            .contentShape(Capsule())
        }
        .buttonStyle(PebblePressButtonStyle())
        .accessibilityLabel(diagLocalized("deskInfoTitle", fallback: "Connection Info"))
        .popover(isPresented: $showPopover, arrowEdge: .bottom) {
            telemetryDetailPopover
                .presentationCompactAdaptation(.popover)
        }
        .onReceive(session.$isConnected.removeDuplicates()) { isConnected = $0 }
        .onReceive(session.$fps.map { Int($0.rounded()) }.removeDuplicates()) { roundedFPS = $0 }
        .onReceive(session.$rttMs.removeDuplicates()) { rttMs = $0 }
        .onReceive(session.$viewOnly.removeDuplicates()) { viewOnly = $0 }
        .onReceive(session.$decodeMs.removeDuplicates()) { decodeMs = $0 }
        .onReceive(session.$frameLatencyMs.removeDuplicates()) { frameLatencyMs = $0 }
        .onReceive(session.$liveBitrateExactKbps.removeDuplicates()) { bitrateExactKbps = $0 }
        .onReceive(session.$decodedFrameCount.removeDuplicates()) { decodedFrames = $0 }
        .onReceive(session.$frameDropCount.removeDuplicates()) { droppedFrames = $0 }
        .onReceive(session.$videoReadyMeta.removeDuplicates()) { videoReadyMeta = $0 }
        .onReceive(session.$codecLabel.removeDuplicates()) { codecLabel = $0 }
    }

    private var telemetryDetailPopover: some View {
        let hostIP = (videoReadyMeta?.hostIP ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let clientIP = (videoReadyMeta?.clientIP ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let filledBars = DesktopTelemetryDetailFormat.signalBarsFilled(for: healthLevel, rttMs: rttMs)
        let rttLabel = DesktopTelemetryDetailFormat.rttText(rttMs, live: isConnected)
        let frameLatencyLabel = DesktopTelemetryDetailFormat.frameLatencyText(frameLatencyMs, live: isConnected)
        let fpsLabel = DesktopTelemetryDetailFormat.fpsText(roundedFPS, live: isConnected)
        let bitrateLabel = DesktopTelemetryDetailFormat.bitrateText(exactKbps: bitrateExactKbps, live: isConnected)
        let lossLabel = DesktopTelemetryDetailFormat.lossPercentText(decoded: decodedFrames, dropped: droppedFrames, live: isConnected)

        return VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 10) {
                HStack(alignment: .bottom, spacing: 2.5) {
                    ForEach(0..<3, id: \.self) { index in
                        RoundedRectangle(cornerRadius: 1.5, style: .continuous)
                            .fill(index < filledBars ? healthColor : Color.secondary.opacity(0.28))
                            .frame(width: 3.5, height: 7.0 + CGFloat(index) * 4.5)
                    }
                }
                .frame(height: 16, alignment: .bottom)
                .accessibilityHidden(true)

                Text("\(diagLocalized("deskInfoNetLatency", fallback: "Network Latency")): \(rttLabel)")
                    .font(AppFont.font(.body, weight: .semibold))
                    .monospacedDigit()
                    .foregroundStyle(.primary)
            }

            Divider()

            VStack(alignment: .leading, spacing: 7) {
                detailRow(label: diagLocalized("deskInfoFrameLatency", fallback: "Frame Latency"), value: frameLatencyLabel, monospaced: true)
                detailRow(label: diagLocalized("deskInfoFps", fallback: "Frame Rate"), value: fpsLabel, monospaced: true)
                detailRow(label: diagLocalized("deskInfoBandwidth", fallback: "Bandwidth"), value: bitrateLabel, monospaced: true)
                detailRow(label: diagLocalized("deskInfoPacketLoss", fallback: "Packet Loss"), value: lossLabel, monospaced: true)
            }

            Divider()

            VStack(alignment: .leading, spacing: 7) {
                detailRow(label: diagLocalized("deskInfoChannel", fallback: "Encrypted Channel"), value: channelLabel)
                if !hostIP.isEmpty {
                    detailRow(label: diagLocalized("deskInfoHostIP", fallback: "Host IP"), value: hostIP, monospaced: true, multiline: true)
                }
                if !clientIP.isEmpty {
                    detailRow(label: diagLocalized("deskInfoClientIP", fallback: "Client IP"), value: clientIP, monospaced: true, multiline: true)
                }
                detailRow(label: diagLocalized("deskInfoClientVersion", fallback: "Client Version"), value: DesktopTelemetryDetailFormat.clientVersionText())
                detailRow(label: diagLocalized("deskInfoClientOS", fallback: "Client OS"), value: DesktopTelemetryDetailFormat.clientOSText())
            }

            Divider()

            VStack(alignment: .leading, spacing: 7) {
                detailRow(label: diagLocalized("deskInfoCodecPipeline", fallback: "Codec Pipeline"), value: codecPipelineLabel)
                detailRow(label: diagLocalized("deskInfoCodecMode", fallback: "Encoding Mode"), value: codecModeLabel)
                detailRow(label: diagLocalized("deskInfoCapture", fallback: "Capture"), value: captureLabel)
            }

            Divider()

            Button {
                showPopover = false
                onTap()
            } label: {
                HStack {
                    Text(diagLocalized("diagnostics_title", fallback: "Diagnostics"))
                        .font(AppFont.font(.caption, weight: .medium))
                    Spacer()
                    Image(systemName: "chevron.right")
                        .font(AppFont.font(.caption))
                        .foregroundStyle(.secondary)
                }
            }
            .buttonStyle(.borderless)
        }
        .padding(16)
        .frame(minWidth: 280, maxWidth: 320, alignment: .leading)
    }

    private func detailRow(
        label: String,
        value: String,
        monospaced: Bool = false,
        multiline: Bool = false
    ) -> some View {
        HStack(alignment: .top, spacing: 12) {
            Text("\(label):")
                .font(AppFont.font(.secondary))
                .foregroundStyle(.secondary)
                .frame(width: 82, alignment: .leading)
                .lineLimit(1)
            Text(value)
                .font(monospaced ? AppFont.font(.secondary, weight: .medium).monospacedDigit() : AppFont.font(.secondary, weight: .medium))
                .foregroundStyle(.primary)
                .lineLimit(multiline ? nil : 1)
                .fixedSize(horizontal: false, vertical: multiline)
                .frame(maxWidth: .infinity, alignment: .leading)
                .textSelection(.enabled)
        }
    }
}

private struct StageDisplayItem: Identifiable, Equatable {
    let id: Int
    let name: String
    let width: Int
    let height: Int
}

/// Isolated Scheme B1 Control Center Drawer content that subscribes only to discrete
/// control state changes (never FPS/RTT/cursor) and applies 0ms optimistic UI updates.
private struct StageControlCenterDrawer: View {
    let session: SmoothDesktopSession
    let hostName: String
    let isCompact: Bool
    let stageAccent: Color
    let hudInk: Color
    @Binding var showKeyboardBar: Bool
    let edgeSide: PebbleStageEdgeSide
    let onToggleEdgeSide: () -> Void
    let onToggleAudio: (Bool) -> Void
    let onOpenDiagnostics: () -> Void
    let onOpenAutofill: () -> Void
    let onCloseDrawer: () -> Void
    let onExit: (() -> Void)?

    @State private var pointerMode: DesktopPointerMode
    @State private var audioEnabled: Bool
    @State private var curtainEnabled: Bool
    @State private var viewOnly: Bool
    @State private var preset: DesktopQualityPreset
    @State private var keyRemapMode: DesktopKeyRemapMode
    @State private var displays: [StageDisplayItem]
    @State private var activeDisplayId: Int
    @State private var showInlineDiagnostics: Bool = false
    @State private var exitConfirmArmed: Bool = false
    @State private var exitArmResetTask: Task<Void, Never>? = nil

    init(
        session: SmoothDesktopSession,
        hostName: String,
        isCompact: Bool,
        stageAccent: Color,
        hudInk: Color,
        showKeyboardBar: Binding<Bool>,
        edgeSide: PebbleStageEdgeSide,
        onToggleEdgeSide: @escaping () -> Void,
        onToggleAudio: @escaping (Bool) -> Void,
        onOpenDiagnostics: @escaping () -> Void,
        onOpenAutofill: @escaping () -> Void,
        onCloseDrawer: @escaping () -> Void,
        onExit: (() -> Void)?
    ) {
        self.session = session
        self.hostName = hostName
        self.isCompact = isCompact
        self.stageAccent = stageAccent
        self.hudInk = hudInk
        self._showKeyboardBar = showKeyboardBar
        self.edgeSide = edgeSide
        self.onToggleEdgeSide = onToggleEdgeSide
        self.onToggleAudio = onToggleAudio
        self.onOpenDiagnostics = onOpenDiagnostics
        self.onOpenAutofill = onOpenAutofill
        self.onCloseDrawer = onCloseDrawer
        self.onExit = onExit
        self._pointerMode = State(initialValue: session.pointerMode)
        self._audioEnabled = State(initialValue: session.audioEnabled)
        self._curtainEnabled = State(initialValue: session.curtainEnabled)
        self._viewOnly = State(initialValue: session.viewOnly)
        self._preset = State(initialValue: session.preset)
        self._keyRemapMode = State(initialValue: session.keyRemapMode)
        self._displays = State(initialValue: session.displays.map {
            StageDisplayItem(id: $0.id, name: $0.name, width: $0.width, height: $0.height)
        })
        self._activeDisplayId = State(initialValue: session.activeDisplayId)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            // L1 Header: Status + Host + clickable telemetry pill (toggles inline diagnostics) + Refresh + Close
            HStack(spacing: 6) {
                Button {
                    pebbleTriggerDesktopHaptic(.selection)
                    withAnimation(.easeOut(duration: 0.16)) {
                        showInlineDiagnostics.toggle()
                    }
                } label: {
                    HStack(spacing: 6) {
                        StageTelemetryPillButton(
                            session: session,
                            hostName: hostName,
                            isCompact: true,
                            stageAccent: stageAccent,
                            hudInk: hudInk,
                            onTap: {
                                withAnimation(.easeOut(duration: 0.16)) {
                                    showInlineDiagnostics.toggle()
                                }
                            }
                        )
                        Image(systemName: showInlineDiagnostics ? "chevron.up" : "chevron.down")
                            .font(.caption2.weight(.semibold))
                            .foregroundStyle(hudInk.opacity(0.65))
                    }
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Toggle Stream Diagnostics")

                Spacer(minLength: 4)

                Button {
                    pebbleTriggerDesktopHaptic(.selection)
                    session.refreshStream()
                    onCloseDrawer()
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(AppFont.font(.caption, weight: .semibold))
                        .foregroundStyle(hudInk.opacity(0.85))
                        .frame(width: 30, height: 30)
                        .background(Color.white.opacity(0.08), in: Circle())
                        .frame(width: 36, height: 36)
                        .contentShape(Circle())
                }
                .buttonStyle(PebblePressButtonStyle())
                .accessibilityLabel("Refresh Keyframe")

                Button(action: onCloseDrawer) {
                    Image(systemName: "xmark")
                        .font(AppFont.font(.caption, weight: .semibold))
                        .foregroundStyle(hudInk.opacity(0.85))
                        .frame(width: 30, height: 30)
                        .background(Color.white.opacity(0.08), in: Circle())
                        .frame(width: 36, height: 36)
                        .contentShape(Circle())
                }
                .buttonStyle(PebblePressButtonStyle())
                .accessibilityLabel("Close Controls")
            }

            // Inline collapsible read-only stream diagnostics (0 separate modal sheets)
            if showInlineDiagnostics {
                HStack(spacing: 10) {
                    inlineDiagMetric("Codec", session.codecLabel)
                    inlineDiagMetric("FPS", "\(Int(session.fps.rounded()))")
                    inlineDiagMetric("RTT", session.rttMs.map { "\($0)ms" } ?? "--")
                    inlineDiagMetric("Bitrate", session.liveBitrateKbps >= 1000
                        ? String(format: "%.1fM", Double(session.liveBitrateKbps) / 1000.0)
                        : "\(session.liveBitrateKbps)k")
                    inlineDiagMetric("Drops", "\(session.frameDropCount)")
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color.white.opacity(0.05), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .stroke(Color.white.opacity(0.08), lineWidth: 0.75)
                )
                .transition(.opacity.combined(with: .move(edge: .top)))
            }

            // L2 Core 4 Action Tiles (2x2)
            LazyVGrid(columns: [GridItem(.flexible(), spacing: 8), GridItem(.flexible(), spacing: 8)], spacing: 8) {
                PebbleStageDrawerTile(
                    systemName: showKeyboardBar ? "keyboard.chevron.compact.down" : "keyboard",
                    title: "Keyboard",
                    active: showKeyboardBar,
                    accentColor: stageAccent,
                    inkColor: hudInk
                ) {
                    showKeyboardBar.toggle()
                    if showKeyboardBar {
                        onCloseDrawer()
                    }
                }

                PebbleStageDrawerTile(
                    systemName: pointerMode.icon,
                    title: pointerMode == .trackpad ? "Trackpad" : "Direct Touch",
                    active: pointerMode == .trackpad,
                    accentColor: stageAccent,
                    inkColor: hudInk
                ) {
                    let next: DesktopPointerMode = (pointerMode == .directTouch) ? .trackpad : .directTouch
                    pointerMode = next
                    session.pointerMode = next
                    session.virtualCursor.isVisible = (next == .trackpad)
                }

                PebbleStageDrawerTile(
                    systemName: audioEnabled ? "speaker.wave.2.fill" : "speaker.slash",
                    title: "Audio",
                    subtitle: audioEnabled ? "On" : "Muted",
                    active: audioEnabled,
                    accentColor: stageAccent,
                    inkColor: hudInk
                ) {
                    let next = !audioEnabled
                    audioEnabled = next
                    onToggleAudio(next)
                }

                PebbleStageDrawerTile(
                    systemName: "lock.shield.fill",
                    title: "Autofill",
                    active: false,
                    accentColor: stageAccent,
                    inkColor: hudInk,
                    action: onOpenAutofill
                )
            }

            // L3 Inline Segmented Controls (0 submenus)
            VStack(alignment: .leading, spacing: 8) {
                Picker("Stream Quality", selection: Binding(
                    get: { preset },
                    set: { next in
                        preset = next
                        session.setPreset(next)
                    }
                )) {
                    ForEach(DesktopQualityPreset.allCases) { item in
                        Text(item.label).tag(item)
                    }
                }
                .pickerStyle(.segmented)
                .labelsHidden()

                HStack(spacing: 8) {
                    if displays.count > 1 {
                        HStack(spacing: 4) {
                            ForEach(Array(displays.enumerated()), id: \.element.id) { idx, display in
                                let active = activeDisplayId == display.id
                                Button("\(idx + 1)") {
                                    pebbleTriggerDesktopHaptic(.selection)
                                    activeDisplayId = display.id
                                    session.switchDisplay(display.id)
                                }
                                .font(PebbleTheme.captionFont(.semibold))
                                .foregroundStyle(active ? Color(hex: "#111110") : hudInk.opacity(0.85))
                                .frame(minWidth: 32, minHeight: 30)
                                .background(
                                    active ? stageAccent : Color.white.opacity(0.08),
                                    in: RoundedRectangle(cornerRadius: 8, style: .continuous)
                                )
                                .buttonStyle(.plain)
                                .accessibilityLabel(display.name)
                            }
                        }
                    }

                    Picker("Key Remap", selection: Binding(
                        get: { keyRemapMode },
                        set: { next in
                            keyRemapMode = next
                            session.keyRemapMode = next
                        }
                    )) {
                        ForEach(DesktopKeyRemapMode.allCases) { mode in
                            Text(mode.label).tag(mode)
                        }
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                }
            }

            // L4 Footer: Compact inline toggles (Privacy Curtain, View-Only) + 2-tap safe Exit at bottom-right
            HStack(spacing: 6) {
                Button {
                    pebbleTriggerDesktopHaptic(.selection)
                    let next = !curtainEnabled
                    curtainEnabled = next
                    session.setCurtainEnabled(next)
                } label: {
                    Label("Curtain", systemImage: curtainEnabled ? "eye.slash.fill" : "eye.slash")
                        .font(PebbleTheme.captionFont(.semibold))
                        .foregroundStyle(curtainEnabled ? Color(hex: "#111110") : hudInk.opacity(0.85))
                        .lineLimit(1)
                        .padding(.horizontal, 10)
                        .frame(minHeight: 34)
                        .background(
                            curtainEnabled ? stageAccent : Color.white.opacity(0.08),
                            in: Capsule()
                        )
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Privacy Curtain")

                Button {
                    pebbleTriggerDesktopHaptic(.selection)
                    let next = !viewOnly
                    viewOnly = next
                    session.setViewOnly(next)
                } label: {
                    Label("View-Only", systemImage: viewOnly ? "lock.fill" : "hand.draw")
                        .font(PebbleTheme.captionFont(.semibold))
                        .foregroundStyle(viewOnly ? Color(hex: "#111110") : hudInk.opacity(0.85))
                        .lineLimit(1)
                        .padding(.horizontal, 10)
                        .frame(minHeight: 34)
                        .background(
                            viewOnly ? Color(red: 0.96, green: 0.62, blue: 0.04) : Color.white.opacity(0.08),
                            in: Capsule()
                        )
                }
                .buttonStyle(.plain)
                .accessibilityLabel("View-Only Mode")

                Spacer(minLength: 4)

                if let onExit {
                    Button(role: .destructive) {
                        if exitConfirmArmed {
                            exitArmResetTask?.cancel()
                            exitConfirmArmed = false
                            onExit()
                        } else {
                            pebbleTriggerDesktopHaptic(.selection)
                            exitConfirmArmed = true
                            exitArmResetTask?.cancel()
                            exitArmResetTask = Task {
                                try? await Task.sleep(nanoseconds: 3_000_000_000)
                                if !Task.isCancelled {
                                    await MainActor.run { exitConfirmArmed = false }
                                }
                            }
                        }
                    } label: {
                        Label(
                            exitConfirmArmed ? "Tap to exit" : "Exit",
                            systemImage: "rectangle.portrait.and.arrow.right"
                        )
                        .font(PebbleTheme.captionFont(.semibold))
                        .foregroundStyle(exitConfirmArmed ? .white : Color(red: 0.95, green: 0.42, blue: 0.40))
                        .lineLimit(1)
                        .padding(.horizontal, 12)
                        .frame(minHeight: 34)
                        .background(
                            exitConfirmArmed
                                ? Color(red: 0.85, green: 0.24, blue: 0.24)
                                : Color(red: 0.95, green: 0.42, blue: 0.40).opacity(0.14),
                            in: Capsule()
                        )
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(exitConfirmArmed ? "Confirm Exit Session" : "Exit Session")
                }
            }
        }
        .onDisappear {
            exitArmResetTask?.cancel()
            exitConfirmArmed = false
        }
        .onReceive(session.$pointerMode.removeDuplicates()) { pointerMode = $0 }
        .onReceive(session.$audioEnabled.removeDuplicates()) { audioEnabled = $0 }
        .onReceive(session.$curtainEnabled.removeDuplicates()) { curtainEnabled = $0 }
        .onReceive(session.$viewOnly.removeDuplicates()) { viewOnly = $0 }
        .onReceive(session.$preset.removeDuplicates()) { preset = $0 }
        .onReceive(session.$keyRemapMode.removeDuplicates()) { keyRemapMode = $0 }
        .onReceive(session.$displays.map { list in
            list.map { StageDisplayItem(id: $0.id, name: $0.name, width: $0.width, height: $0.height) }
        }.removeDuplicates()) { displays = $0 }
        .onReceive(session.$activeDisplayId.removeDuplicates()) { activeDisplayId = $0 }
    }

    private func inlineDiagMetric(_ label: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label)
                .font(.caption2)
                .foregroundStyle(hudInk.opacity(0.55))
            Text(value)
                .font(.caption.monospaced().weight(.semibold))
                .foregroundStyle(hudInk)
                .lineLimit(1)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

private struct StageConnectingBanner: View {
    let session: SmoothDesktopSession
    let stageAccent: Color
    let hudInk: Color

    @State private var codecLabel: String
    @State private var sessionState: DesktopSessionState

    init(session: SmoothDesktopSession, stageAccent: Color, hudInk: Color) {
        self.session = session
        self.stageAccent = stageAccent
        self.hudInk = hudInk
        self._codecLabel = State(initialValue: session.codecLabel)
        self._sessionState = State(initialValue: session.state)
    }

    private static func phase(for state: DesktopSessionState) -> PebbleConnectPhase {
        switch state {
        case .connecting:
            return PebbleConnectPhase.forSessionState(isStreaming: false, isWaitingFirstFrame: false, isReconnecting: false)
        case .reconnecting:
            return PebbleConnectPhase.forSessionState(isStreaming: false, isWaitingFirstFrame: false, isReconnecting: true)
        case .streaming:
            return PebbleConnectPhase.forSessionState(isStreaming: true, isWaitingFirstFrame: false, isReconnecting: false)
        case .idle, .failed:
            return .handshake
        }
    }

    private var phase: PebbleConnectPhase {
        Self.phase(for: sessionState)
    }

    private var statusLabel: String {
        switch sessionState {
        case .connecting:
            return "Connecting \(codecLabel)…"
        case .reconnecting(_, let attempt):
            return attempt > 1 ? "Reconnecting \(codecLabel) (\(attempt))…" : "Reconnecting \(codecLabel)…"
        case .streaming:
            return "Streaming \(codecLabel)"
        case .idle, .failed:
            return "Connecting \(codecLabel)…"
        }
    }

    var body: some View {
        PebbleConnectProgressView(
            phase: phase,
            label: statusLabel,
            accentColor: stageAccent,
            inkColor: hudInk
        )
        .padding(.horizontal, 18)
        .padding(.vertical, 14)
        .pebbleStageGlassCapsule()
        .allowsHitTesting(false)
        .onReceive(session.$codecLabel.removeDuplicates()) { codecLabel = $0 }
        .onReceive(session.$state.removeDuplicates()) { sessionState = $0 }
    }
}
