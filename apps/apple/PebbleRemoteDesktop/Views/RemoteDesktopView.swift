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
    let isPanned: Bool
    let scaleBucket: Int

    init(viewport: DesktopViewportState) {
        self.isZoomed = viewport.isZoomed
        self.isPanned = viewport.isPanned
        self.scaleBucket = Int((viewport.scale * 20).rounded())
    }

    var isTransformed: Bool { isZoomed || isPanned }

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
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.pebbleAnimationsActive) private var animationsActive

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
    @State private var keyBarMode: PebbleKeyboardDrawerMode = .ime
    @State private var directKeyboardFocused = false
    @StateObject private var softKeyboard = PebbleSoftKeyboardObserver()
    @State private var isDrawerOpen = false

    private var forceShowKeyBarForTest: Bool {
        ProcessInfo.processInfo.arguments.contains("--show-keybar")
    }

    private var isKeyBarVisiblyShown: Bool {
        guard isStageActive && !isViewOnly && !isExitingSession && scenePhase == .active else {
            return false
        }
        if forceShowKeyBarForTest && showKeyboardBar {
            return true
        }
        if keyBarMode == .pcKeyboard {
            return showKeyboardBar
        }
        return PebbleSoftKeyboardGeometry.shouldShowAccessoryBar(
            isTouchPlatform: platformIsTouch,
            isTabActive: isStageActive,
            isReadOnly: isViewOnly,
            isSceneActive: scenePhase == .active,
            isSoftKeyboardVisible: softKeyboard.isVisible,
            isInputFocused: directKeyboardFocused || showKeyboardBar
        )
    }

    private func dismissKeyboardBar(resetMode: Bool = false) {
        if showKeyboardBar { showKeyboardBar = false }
        if directKeyboardFocused { directKeyboardFocused = false }
        if resetMode && keyBarMode != .ime { keyBarMode = .ime }
        session.stickyModifiers.clear()
    }

    private func sendDirectBridgeText(_ text: String) {
        guard !text.isEmpty, !isViewOnly else { return }
        if !session.stickyModifiers.isEmpty,
           text.count == 1,
           let ch = text.first,
           ch.isASCII {
            let activeMods = session.stickyModifiers.activeList
            session.stickyModifiers.consumeSticky()
            if ch == " " {
                session.sendKey(key: "Space", modifiers: activeMods)
            } else {
                session.sendKey(key: text.lowercased(), modifiers: activeMods)
            }
        } else {
            if !session.stickyModifiers.isEmpty {
                session.stickyModifiers.consumeSticky()
            }
            session.sendTypeText(text)
        }
    }
    @State private var isExitingSession = false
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
        guard !isExitingSession else { return }
        isExitingSession = true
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

            switch DesktopStagePresentationPolicy.resolveBodyMode(
                isStageActive: isStageActive,
                isExitingSession: isExitingSession
            ) {
            case .activeStage:
                SmoothHardwareDesktopView(
                    session: session,
                    keyboardBottomInset: isKeyBarVisiblyShown ? (keyBarMode == .ime ? max(softKeyboard.visibleHeight + 100, 280) : 280) : 0,
                    onThreeFingerTap: {
                        isDrawerOpen.toggle()
                    }
                )
                    .pebbleDesktopStageSafeArea(isFullScreen: isFullscreen)

                if !isConnected {
                    StageConnectingBanner(
                        session: session,
                        stageAccent: stageAccent,
                        hudInk: hudInk
                    )
                    .transition(.opacity)
                }
            case .pausedOrInterrupted:
                emptyStageView
            case .exiting:
                Color.black.ignoresSafeArea()
            }

            if !isExitingSession {
                PebbleStageChromeLayout(
                isZoomed: zoomSnapshot.isTransformed,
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
                healthProvider: isConnected ? { () -> PebbleDesktopHealthMetrics in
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
                } : nil,
                onLowerQuality: {
                    session.setPreset(.lowLatency)
                },
                onRefreshStream: {
                    session.refreshStream()
                },
                compactTopPill: PebbleStageCompactTopPillConfig(
                    fpsText: isConnected && session.fps > 0 ? "\(Int(session.fps.rounded())) FPS" : nil,
                    isKeyboardActive: isKeyBarVisiblyShown,
                    onBack: {
                        Task { @MainActor in
                            handleExit()
                        }
                    },
                    onToggleKeyboard: {
                        Task { @MainActor in
                            if isKeyBarVisiblyShown || showKeyboardBar {
                                dismissKeyboardBar(resetMode: true)
                            } else if !isViewOnly {
                                keyBarMode = .ime
                                showKeyboardBar = true
                            }
                        }
                    },
                    onOpenMenu: {
                        Task { @MainActor in
                            isDrawerOpen.toggle()
                        }
                    }
                ),
                isKeyboardOpen: isKeyBarVisiblyShown,
                onEdgeSideChange: { next in
                    edgeSideRaw = next.rawValue
                },
                onLongPressPill: {
                    if !isViewOnly {
                        keyBarMode = .ime
                        showKeyboardBar = true
                    }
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
                        if isKeyBarVisiblyShown {
                            SmoothMobileKeyBar(
                                session: session,
                                mode: $keyBarMode,
                                showTextInput: false,
                                onDismiss: { dismissKeyboardBar(resetMode: true) }
                            )
                            .transition(.move(edge: .bottom).combined(with: .opacity))
                        }
                    }
                    .animation(
                        PebbleMotion.resolved(PebbleMotion.panel, reduceMotion: reduceMotion),
                        value: isKeyBarVisiblyShown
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
            .environment(\.pebbleStageAnimationsActive, animationsActive)
            }
        }
        .background(
            PebbleDirectKeyboardBridge(
                isActive: isStageActive && !isViewOnly && !isExitingSession && scenePhase == .active && showKeyboardBar && keyBarMode == .ime,
                onCommitText: { text in
                    sendDirectBridgeText(text)
                },
                onSpecialKey: { key in
                    let activeMods = session.stickyModifiers.activeList
                    if !session.stickyModifiers.isEmpty {
                        session.stickyModifiers.consumeSticky()
                    }
                    session.sendKey(key: key, modifiers: activeMods)
                },
                onKeyboardDismissed: {
                    DispatchQueue.main.async {
                        if keyBarMode == .ime {
                            dismissKeyboardBar()
                        }
                    }
                },
                onEditingChanged: { focused in
                    DispatchQueue.main.async {
                        directKeyboardFocused = focused
                        if !focused && !softKeyboard.isVisible && keyBarMode == .ime && showKeyboardBar {
                            dismissKeyboardBar()
                        }
                    }
                }
            )
            .frame(width: 1, height: 1)
            .allowsHitTesting(false)
        )
        .onChange(of: softKeyboard.isVisible) { wasVisible, nowVisible in
            if wasVisible && !nowVisible && keyBarMode == .ime {
                dismissKeyboardBar()
            }
        }
        .onChange(of: scenePhase) { _, next in
            if next != .active {
                dismissKeyboardBar(resetMode: true)
            }
        }
        .onChange(of: isStageActive) { _, active in
            if !active {
                dismissKeyboardBar(resetMode: true)
            }
        }
        .onChange(of: isViewOnly) { _, ro in
            if ro {
                dismissKeyboardBar(resetMode: true)
            }
        }
        .pebbleHideSystemOverlays()
        .pebbleRemoteDesktopWindowToolbar(
            isConnected: isConnected,
            isViewOnly: isViewOnly,
            onSpaceLeft: { session.switchRemoteSpaceLeft() },
            onMissionControl: { session.triggerRemoteMissionControl() },
            onSpaceRight: { session.switchRemoteSpaceRight() }
        )
        .pebbleDesktopWindowFit(
            hostKey: hostKey,
            videoWidth: stageResolution.width,
            videoHeight: stageResolution.height,
            onFullScreenChanged: handleWindowFullScreenChanged
        )
        .onReceive(session.$state.map(Self.stageActive(for:)).removeDuplicates()) { active in
            isStageActive = active
            if active {
                isExitingSession = false
            }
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
            dismissKeyboardBar(resetMode: true)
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
                    isExitingSession = false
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
        .overlay(RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous).stroke(hudBorder, lineWidth: 1).allowsHitTesting(false))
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
                .frame(minWidth: 82, idealWidth: 108, maxWidth: 132, alignment: .leading)
                .lineLimit(2)
                .minimumScaleFactor(0.85)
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
    @State private var showExitConfirm: Bool = false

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

    private var telemetrySummary: String {
        let fpsText = "\(Int(session.fps.rounded())) FPS"
        if let rtt = session.rttMs {
            return "\(fpsText) · \(rtt)ms"
        }
        return fpsText
    }

    private var bitrateSummary: String {
        session.liveBitrateKbps >= 1000
            ? String(format: "%.1f Mbps", Double(session.liveBitrateKbps) / 1000.0)
            : "\(session.liveBitrateKbps) kbps"
    }

    var body: some View {
        PebbleStageDrawerScaffold(
            title: hostName,
            refreshLabel: "Refresh Keyframe",
            closeTitle: "Done",
            closeAccessibilityLabel: "Close Controls",
            onRefresh: {
                pebbleTriggerDesktopHaptic(.selection)
                session.refreshStream()
                onCloseDrawer()
            },
            onClose: onCloseDrawer
        ) {
            Form {
                Section {
                    DisclosureGroup(isExpanded: $showInlineDiagnostics) {
                        LabeledContent("Codec", value: session.codecLabel)
                        LabeledContent("FPS", value: "\(Int(session.fps.rounded()))")
                        LabeledContent("RTT", value: session.rttMs.map { "\($0) ms" } ?? "--")
                        LabeledContent("Bitrate", value: bitrateSummary)
                        LabeledContent("Frame Drops", value: "\(session.frameDropCount)")
                    } label: {
                        LabeledContent {
                            Text(telemetrySummary)
                                .font(.caption.monospaced())
                                .foregroundStyle(.secondary)
                        } label: {
                            Label("Stream Health", systemImage: "waveform.path.ecg")
                        }
                    }
                }

                Section("Input & Audio") {
                    Toggle(isOn: Binding(
                        get: { showKeyboardBar },
                        set: { next in
                            pebbleTriggerDesktopHaptic(.selection)
                            showKeyboardBar = next
                            if next {
                                onCloseDrawer()
                            }
                        }
                    )) {
                        Label("Keyboard", systemImage: showKeyboardBar ? "keyboard.chevron.compact.down" : "keyboard")
                    }

                    Toggle(isOn: Binding(
                        get: { pointerMode == .trackpad },
                        set: { useTrackpad in
                            pebbleTriggerDesktopHaptic(.selection)
                            let next: DesktopPointerMode = useTrackpad ? .trackpad : .directTouch
                            pointerMode = next
                            session.pointerMode = next
                            session.virtualCursor.isVisible = useTrackpad
                        }
                    )) {
                        Label(
                            pointerMode == .trackpad ? "Trackpad Mode" : "Direct Touch",
                            systemImage: pointerMode.icon
                        )
                    }

                    Toggle(isOn: Binding(
                        get: { audioEnabled },
                        set: { next in
                            pebbleTriggerDesktopHaptic(.selection)
                            audioEnabled = next
                            onToggleAudio(next)
                        }
                    )) {
                        Label("Remote Audio", systemImage: audioEnabled ? "speaker.wave.2.fill" : "speaker.slash")
                    }

                    Button {
                        pebbleTriggerDesktopHaptic(.selection)
                        onOpenAutofill()
                    } label: {
                        Label("Autofill", systemImage: "lock.shield.fill")
                    }
                }

                Section(PebbleI18n.t("desktop_remote_spaces", fallback: "Remote Spaces")) {
                    let spaceLeftTitle = PebbleI18n.t("desktop_space_left", fallback: "Previous Space")
                    let missionControlTitle = PebbleI18n.t("desktop_mission_control", fallback: "Mission Control")
                    let spaceRightTitle = PebbleI18n.t("desktop_space_right", fallback: "Next Space")
                    HStack(spacing: 8) {
                        Button {
                            pebbleTriggerDesktopHaptic(.selection)
                            session.switchRemoteSpaceLeft()
                        } label: {
                            Image(systemName: "chevron.left")
                                .frame(maxWidth: .infinity, minHeight: platformIsTouch ? 24 : 0)
                        }
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.roundedRectangle(radius: 8))
                        .controlSize(platformControlSize)
                        .accessibilityLabel(spaceLeftTitle)
                        .help("\(spaceLeftTitle) (\(DesktopRemoteSystemShortcut.spaceLeftDisplay))")
                        .disabled(viewOnly)

                        Button {
                            pebbleTriggerDesktopHaptic(.selection)
                            session.triggerRemoteMissionControl()
                            onCloseDrawer()
                        } label: {
                            Label(missionControlTitle, systemImage: "rectangle.3.group")
                                .labelStyle(.iconOnly)
                                .frame(maxWidth: .infinity, minHeight: platformIsTouch ? 24 : 0)
                        }
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.roundedRectangle(radius: 8))
                        .controlSize(platformControlSize)
                        .accessibilityLabel(missionControlTitle)
                        .help("\(missionControlTitle) (\(DesktopRemoteSystemShortcut.missionControlDisplay))")
                        .disabled(viewOnly)

                        Button {
                            pebbleTriggerDesktopHaptic(.selection)
                            session.switchRemoteSpaceRight()
                        } label: {
                            Image(systemName: "chevron.right")
                                .frame(maxWidth: .infinity, minHeight: platformIsTouch ? 24 : 0)
                        }
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.roundedRectangle(radius: 8))
                        .controlSize(platformControlSize)
                        .accessibilityLabel(spaceRightTitle)
                        .help("\(spaceRightTitle) (\(DesktopRemoteSystemShortcut.spaceRightDisplay))")
                        .disabled(viewOnly)
                    }
                    .padding(.vertical, 2)
                }

                Section("Display & Quality") {
                    VStack(alignment: .leading, spacing: 8) {
                        Text("Stream Quality")
                            .font(AppFont.font(.body))
                            .foregroundStyle(PebbleTheme.textPrimary)
                        PebbleOptionGrid(
                            options: DesktopQualityPreset.allCases,
                            selection: preset,
                            label: \.label
                        ) { next in
                            pebbleTriggerDesktopHaptic(.selection)
                            preset = next
                            session.setPreset(next)
                        }
                    }
                    .padding(.vertical, 2)

                    if displays.count > 1 {
                        Picker("Display", selection: Binding(
                            get: { activeDisplayId },
                            set: { next in
                                pebbleTriggerDesktopHaptic(.selection)
                                activeDisplayId = next
                                session.switchDisplay(next)
                            }
                        )) {
                            ForEach(Array(displays.enumerated()), id: \.element.id) { idx, display in
                                Text(display.name.isEmpty ? "Display \(idx + 1)" : display.name)
                                    .tag(display.id)
                            }
                        }
                    }

                    Picker("Key Remap", selection: Binding(
                        get: { keyRemapMode },
                        set: { next in
                            pebbleTriggerDesktopHaptic(.selection)
                            keyRemapMode = next
                            session.keyRemapMode = next
                        }
                    )) {
                        ForEach(DesktopKeyRemapMode.allCases) { mode in
                            Text(mode.label).tag(mode)
                        }
                    }
                    .pickerStyle(.segmented)
                }

                Section("Session") {
                    Toggle(isOn: Binding(
                        get: { curtainEnabled },
                        set: { next in
                            pebbleTriggerDesktopHaptic(.selection)
                            curtainEnabled = next
                            session.setCurtainEnabled(next)
                        }
                    )) {
                        Label("Privacy Curtain", systemImage: curtainEnabled ? "eye.slash.fill" : "eye.slash")
                    }

                    Toggle(isOn: Binding(
                        get: { viewOnly },
                        set: { next in
                            pebbleTriggerDesktopHaptic(.selection)
                            viewOnly = next
                            session.setViewOnly(next)
                        }
                    )) {
                        Label("View-Only Mode", systemImage: viewOnly ? "lock.fill" : "hand.draw")
                    }
                }

                if onExit != nil {
                    Section {
                        Button(role: .destructive) {
                            pebbleTriggerDesktopHaptic(.selection)
                            showExitConfirm = true
                        } label: {
                            Label("Exit Session", systemImage: "rectangle.portrait.and.arrow.right")
                                .frame(maxWidth: .infinity, alignment: .center)
                        }
                    }
                }
            }
            .formStyle(.grouped)
        }
        .confirmationDialog("Exit Session?", isPresented: $showExitConfirm, titleVisibility: .visible) {
            Button("Exit Session", role: .destructive) {
                onCloseDrawer()
                onExit?()
            }
            Button("Cancel", role: .cancel) {}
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
}

private struct StageConnectingBanner: View {
    let session: SmoothDesktopSession
    let stageAccent: Color
    let hudInk: Color

    @State private var codecLabel: String
    @State private var sessionState: DesktopSessionState
    @State private var isWaitingFirstFrame: Bool
    @State private var lastServerStage: String
    @State private var diagnostics: PebbleConnectDiagnostics?

    init(session: SmoothDesktopSession, stageAccent: Color, hudInk: Color) {
        self.session = session
        self.stageAccent = stageAccent
        self.hudInk = hudInk
        self._codecLabel = State(initialValue: session.codecLabel)
        self._sessionState = State(initialValue: session.state)
        self._isWaitingFirstFrame = State(initialValue: session.isWaitingFirstFrame)
        self._lastServerStage = State(initialValue: session.lastServerStage)
        self._diagnostics = State(initialValue: session.connectDiagnostics)
    }

    private var phase: PebbleConnectPhase {
        let isReconnecting: Bool = {
            if case .reconnecting = sessionState { return true }
            return false
        }()
        return PebbleConnectPhase.forSessionState(
            isStreaming: sessionState.isConnected,
            isWaitingFirstFrame: isWaitingFirstFrame,
            isReconnecting: isReconnecting
        )
    }

    private var statusLabel: String {
        switch sessionState {
        case .reconnecting(_, let attempt):
            let base = PebbleI18n.t("desktop_state_reconnecting", fallback: "Reconnecting…")
            return attempt > 1 ? "\(base) (#\(attempt))" : base
        case .streaming:
            let base = PebbleI18n.t("desktop_streaming", fallback: "Streaming")
            return codecLabel.isEmpty ? base : "\(base) \(codecLabel)"
        case .connecting, .idle, .failed:
            if let stageLabel = SmoothDesktopSession.localizedLabel(forServerStage: lastServerStage) {
                return stageLabel
            }
            if isWaitingFirstFrame {
                let base = PebbleI18n.t("desktop_state_waiting_frame", fallback: "Waiting for first frame…")
                return codecLabel.isEmpty ? base : "\(base) (\(codecLabel))"
            }
            let base = PebbleI18n.t("desktop_state_connecting", fallback: "Connecting…")
            return codecLabel.isEmpty ? base : "\(base) (\(codecLabel))"
        }
    }

    var body: some View {
        let canSwitchCompat = sessionState.activeTier != .degradedPolling
        GeometryReader { proxy in
            ScrollView(.vertical, showsIndicators: false) {
                PebbleConnectProgressView(
                    phase: phase,
                    label: statusLabel,
                    accentColor: stageAccent,
                    inkColor: hudInk,
                    diagnostics: diagnostics,
                    onRetry: { session.manualRetry() },
                    onCompatMode: canSwitchCompat ? { session.switchCompatMode() } : nil,
                    onCopyDiagnostics: diagnostics.map { snap in
                        { session.copyConnectDiagnostics(snap) }
                    }
                )
                .padding(.horizontal, 18)
                .padding(.vertical, 14)
                .pebbleStageGlassPanel(cornerRadius: 20)
                .padding(16)
                .frame(maxWidth: .infinity, minHeight: proxy.size.height)
            }
            .scrollBounceBehavior(.basedOnSize)
        }
        .onReceive(session.$codecLabel.removeDuplicates()) { codecLabel = $0 }
        .onReceive(session.$state.removeDuplicates()) { sessionState = $0 }
        .onReceive(session.$isWaitingFirstFrame.removeDuplicates()) { isWaitingFirstFrame = $0 }
        .onReceive(session.$lastServerStage.removeDuplicates()) { lastServerStage = $0 }
        .onReceive(session.$connectDiagnostics.removeDuplicates()) { diagnostics = $0 }
    }
}
