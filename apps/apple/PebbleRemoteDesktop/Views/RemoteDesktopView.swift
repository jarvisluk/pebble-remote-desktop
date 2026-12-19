import Combine
import PebbleDesktopKit
import SwiftUI

struct RemoteDesktopView: View {
    @EnvironmentObject var client: RemoteClient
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

    var body: some View {
        RemoteDesktopStageContent(
            session: client.desktopSession,
            hostName: resolvedHostName,
            targetName: client.activeDesktopTarget ?? "local",
            isFullscreen: $isFullscreen,
            onToggleAudio: { enabled in client.setRemoteAudioEnabled(enabled) },
            onReconnect: { client.connect() },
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
    let hostName: String
    let targetName: String
    @Binding var isFullscreen: Bool
    var onToggleAudio: (Bool) -> Void
    var onReconnect: () -> Void
    var onOpenAutofill: () -> Void
    var onExitSession: (() -> Void)?
    var diagnosticsSheetBuilder: () -> AnyView

    @State private var isStageActive: Bool
    @State private var isConnected: Bool
    @State private var sessionErrorMessage: String?
    @State private var zoomSnapshot: StageZoomSnapshot
    @State private var stageResolution: StageResolution
    @State private var showKeyboardBar = ProcessInfo.processInfo.arguments.contains("--show-keybar")
    @State private var isControlsCollapsed = false
    @State private var isWindowFullScreen = false
    @State private var isFullScreenChromeHidden = false
    @State private var isHoveringChrome = false
    @State private var fullScreenAutoHideTask: Task<Void, Never>? = nil
    @State private var showDiagnosticsSheet = false

    private let hudInk = Color(hex: "#f3f1ee")
    private let hudBorder = Color.white.opacity(0.14)
    private let stageAccent = Color(hex: "#7CB0E4")

    init(
        session: SmoothDesktopSession,
        hostName: String,
        targetName: String,
        isFullscreen: Binding<Bool>,
        onToggleAudio: @escaping (Bool) -> Void,
        onReconnect: @escaping () -> Void,
        onOpenAutofill: @escaping () -> Void,
        onExitSession: (() -> Void)?,
        diagnosticsSheetBuilder: @escaping () -> AnyView
    ) {
        self.session = session
        self.hostName = hostName
        self.targetName = targetName
        self._isFullscreen = isFullscreen
        self.onToggleAudio = onToggleAudio
        self.onReconnect = onReconnect
        self.onOpenAutofill = onOpenAutofill
        self.onExitSession = onExitSession
        self.diagnosticsSheetBuilder = diagnosticsSheetBuilder
        self._isStageActive = State(initialValue: Self.stageActive(for: session.state))
        self._isConnected = State(initialValue: session.isConnected)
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

    private func handleExit() {
        fullScreenAutoHideTask?.cancel()
        fullScreenAutoHideTask = nil
        // Close any presented child sheet first so fullScreenCover dismissal is never blocked.
        showDiagnosticsSheet = false
        if let onExitSession {
            onExitSession()
        } else {
            dismiss()
        }
    }

    private func handleWindowFullScreenChanged(_ fullScreen: Bool) {
        isWindowFullScreen = fullScreen
        fullScreenAutoHideTask?.cancel()
        fullScreenAutoHideTask = nil
        if fullScreen {
            if isStageActive && !showKeyboardBar {
                isFullScreenChromeHidden = true
                isControlsCollapsed = true
            }
        } else {
            isFullScreenChromeHidden = false
            isControlsCollapsed = false
        }
    }

    private func revealFullScreenChrome() {
        guard isWindowFullScreen else { return }
        fullScreenAutoHideTask?.cancel()
        fullScreenAutoHideTask = nil
        isFullScreenChromeHidden = false
        isControlsCollapsed = false
        scheduleFullScreenAutoHide()
    }

    private func scheduleFullScreenAutoHide(delaySeconds: Double = 2.0) {
        fullScreenAutoHideTask?.cancel()
        guard isWindowFullScreen, isStageActive, !isHoveringChrome, !showKeyboardBar, !showDiagnosticsSheet else {
            return
        }
        fullScreenAutoHideTask = Task { @MainActor in
            try? await Task.sleep(nanoseconds: UInt64(delaySeconds * 1_000_000_000))
            guard !Task.isCancelled,
                  isWindowFullScreen,
                  isStageActive,
                  !isHoveringChrome,
                  !showKeyboardBar,
                  !showDiagnosticsSheet else {
                return
            }
            isFullScreenChromeHidden = true
            isControlsCollapsed = true
        }
    }

    var body: some View {
        ZStack {
            Color.black.ignoresSafeArea()

            if isStageActive {
                SmoothHardwareDesktopView(session: session)
                    .ignoresSafeArea()

                if !isConnected {
                    StageConnectingBanner(
                        session: session,
                        stageAccent: stageAccent,
                        hudInk: hudInk
                    )
                    .transition(.opacity)
                }

                StageViewOnlyTakeoverBanner(
                    session: session,
                    hudInk: hudInk
                )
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
                isControlsCollapsed: $isControlsCollapsed,
                isFullScreenChromeHidden: isWindowFullScreen && isStageActive && isFullScreenChromeHidden,
                onHoverTopEdge: { hovering in
                    if hovering {
                        revealFullScreenChrome()
                    }
                },
                onHoverChrome: { hovering in
                    isHoveringChrome = hovering
                    if hovering {
                        fullScreenAutoHideTask?.cancel()
                        fullScreenAutoHideTask = nil
                    } else if isWindowFullScreen {
                        scheduleFullScreenAutoHide()
                    }
                },
                onCollapseTap: {
                    if isWindowFullScreen && isStageActive {
                        fullScreenAutoHideTask?.cancel()
                        fullScreenAutoHideTask = nil
                        isFullScreenChromeHidden = true
                        isControlsCollapsed = true
                    } else {
                        PebbleMotion.withMotion(PebbleMotion.panel, reduceMotion: reduceMotion) {
                            isControlsCollapsed.toggle()
                        }
                    }
                },
                accentColor: stageAccent,
                inkColor: hudInk,
                topLeading: { isCompact in
                    if onExitSession != nil {
                        StageExitButton(
                            isCompact: isCompact,
                            hudInk: hudInk,
                            action: handleExit
                        )
                    } else {
                        Color.clear.frame(width: platformStageControlSize, height: platformStageControlSize)
                    }
                },
                topCenter: { isCompact in
                    StageTelemetryPillButton(
                        session: session,
                        hostName: shortHostName,
                        isCompact: isCompact,
                        stageAccent: stageAccent,
                        hudInk: hudInk,
                        onTap: { showDiagnosticsSheet = true }
                    )
                },
                keyboardOverlay: {
                    Group {
                        if showKeyboardBar {
                            SmoothMobileKeyBar(session: session, showTextInput: true)
                                .transition(.move(edge: .bottom).combined(with: .opacity))
                        }
                    }
                    .animation(
                        PebbleMotion.resolved(PebbleMotion.panel, reduceMotion: reduceMotion),
                        value: showKeyboardBar
                    )
                },
                bottomControls: { isCompact in
                    StageBottomControls(
                        session: session,
                        isCompact: isCompact,
                        stageAccent: stageAccent,
                        hudInk: hudInk,
                        showKeyboardBar: $showKeyboardBar,
                        onToggleAudio: onToggleAudio,
                        onOpenDiagnostics: {
                            showDiagnosticsSheet = true
                        },
                        onOpenAutofill: onOpenAutofill
                    )
                }
            )
        }
        .pebbleHideSystemOverlays()
        .pebbleDesktopWindowFit(
            videoWidth: stageResolution.width,
            videoHeight: stageResolution.height,
            onFullScreenChanged: handleWindowFullScreenChanged
        )
        .onChange(of: isStageActive) { _, active in
            if !active {
                fullScreenAutoHideTask?.cancel()
                fullScreenAutoHideTask = nil
                isFullScreenChromeHidden = false
                isControlsCollapsed = false
            } else if isWindowFullScreen && !showKeyboardBar {
                isFullScreenChromeHidden = true
                isControlsCollapsed = true
            }
        }
        .onDisappear {
            fullScreenAutoHideTask?.cancel()
            fullScreenAutoHideTask = nil
        }
        .onReceive(session.$state.map(Self.stageActive(for:)).removeDuplicates()) { active in
            isStageActive = active
        }
        .onReceive(session.$isConnected.removeDuplicates()) { connected in
            isConnected = connected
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
    }

    private var isVideoHealthy: Bool {
        isConnected && roundedFPS > 0
    }

    private var telemetryCompact: String {
        if let rtt = rttMs {
            return "\(roundedFPS) FPS · \(rtt)ms"
        }
        return "\(roundedFPS) FPS"
    }

    var body: some View {
        Button(action: onTap) {
            HStack(spacing: 5) {
                Circle()
                    .fill(isVideoHealthy ? PebbleTheme.success : PebbleTheme.warning)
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
        .accessibilityLabel("Open Stream Diagnostics")
        .onReceive(session.$isConnected.removeDuplicates()) { isConnected = $0 }
        .onReceive(session.$fps.map { Int($0.rounded()) }.removeDuplicates()) { roundedFPS = $0 }
        .onReceive(session.$rttMs.removeDuplicates()) { rttMs = $0 }
        .onReceive(session.$viewOnly.removeDuplicates()) { viewOnly = $0 }
    }
}

/// Lightweight, non-blocking floating banner shown when the session is in view-only mode
/// (e.g. another client took over control), with a one-tap Take Over button.
private struct StageViewOnlyTakeoverBanner: View {
    let session: SmoothDesktopSession
    let hudInk: Color

    @State private var viewOnly: Bool
    @State private var controlTakenOver: Bool
    @State private var isConnected: Bool

    init(session: SmoothDesktopSession, hudInk: Color) {
        self.session = session
        self.hudInk = hudInk
        self._viewOnly = State(initialValue: session.viewOnly)
        self._controlTakenOver = State(initialValue: session.controlTakenOver)
        self._isConnected = State(initialValue: session.isConnected)
    }

    var body: some View {
        VStack {
            if isConnected && viewOnly {
                HStack(spacing: 10) {
                    Image(systemName: "eye")
                        .font(AppFont.font(.caption, weight: .semibold))
                        .foregroundStyle(PebbleTheme.warning)
                    Text(
                        controlTakenOver
                            ? PebbleI18n.t(
                                "desktop_view_only_taken_over",
                                fallback: "View-only mode — control was taken over by another client"
                            )
                            : PebbleI18n.t("desktop_view_only_mode", fallback: "View-only mode")
                    )
                    .font(PebbleTheme.captionFont(.medium))
                    .foregroundStyle(hudInk)
                    .lineLimit(2)
                    Button {
                        session.takeOverControl()
                    } label: {
                        Text(PebbleI18n.t("desktop_take_over_control", fallback: "Take over"))
                            .font(PebbleTheme.captionFont(.semibold))
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                }
                .padding(.leading, 12)
                .padding(.trailing, 8)
                .padding(.vertical, 6)
                .pebbleStageGlassCapsule()
                .padding(.top, platformStageControlSize + 18)
                .padding(.horizontal, 16)
                .transition(.move(edge: .top).combined(with: .opacity))
            }
            Spacer()
        }
        .animation(.easeOut(duration: 0.2), value: viewOnly)
        .onReceive(session.$viewOnly.removeDuplicates()) { viewOnly = $0 }
        .onReceive(session.$controlTakenOver.removeDuplicates()) { controlTakenOver = $0 }
        .onReceive(session.$isConnected.removeDuplicates()) { isConnected = $0 }
    }
}

private struct StageDisplayItem: Identifiable, Equatable {
    let id: Int
    let name: String
    let width: Int
    let height: Int
}

/// Isolated bottom action bar that subscribes only to discrete control state changes (never FPS/RTT/cursor)
/// and applies 0ms optimistic UI updates on every tap.
private struct StageBottomControls: View {
    let session: SmoothDesktopSession
    let isCompact: Bool
    let stageAccent: Color
    let hudInk: Color
    @Binding var showKeyboardBar: Bool
    let onToggleAudio: (Bool) -> Void
    let onOpenDiagnostics: () -> Void
    let onOpenAutofill: () -> Void

    @State private var pointerMode: DesktopPointerMode
    @State private var audioEnabled: Bool
    @State private var curtainEnabled: Bool
    @State private var viewOnly: Bool
    @State private var preset: DesktopQualityPreset
    @State private var keyRemapMode: DesktopKeyRemapMode
    @State private var displays: [StageDisplayItem]
    @State private var activeDisplayId: Int

    init(
        session: SmoothDesktopSession,
        isCompact: Bool,
        stageAccent: Color,
        hudInk: Color,
        showKeyboardBar: Binding<Bool>,
        onToggleAudio: @escaping (Bool) -> Void,
        onOpenDiagnostics: @escaping () -> Void,
        onOpenAutofill: @escaping () -> Void
    ) {
        self.session = session
        self.isCompact = isCompact
        self.stageAccent = stageAccent
        self.hudInk = hudInk
        self._showKeyboardBar = showKeyboardBar
        self.onToggleAudio = onToggleAudio
        self.onOpenDiagnostics = onOpenDiagnostics
        self.onOpenAutofill = onOpenAutofill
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
        Group {
            // 1. Pointer Mode Toggle (0ms optimistic)
            Button {
                let next: DesktopPointerMode = (pointerMode == .directTouch) ? .trackpad : .directTouch
                pointerMode = next
                session.pointerMode = next
                session.virtualCursor.isVisible = (next == .trackpad)
            } label: {
                PebbleStageBarIcon(
                    systemName: pointerMode.icon,
                    active: pointerMode == .trackpad,
                    accentColor: stageAccent,
                    inkColor: hudInk
                )
                .frame(width: platformStageControlSize, height: platformStageControlSize)
                .contentShape(Circle())
            }
            .buttonStyle(PebblePressButtonStyle())
            .accessibilityLabel(pointerMode == .trackpad ? "Switch to Direct Touch" : "Switch to Trackpad")

            // 2. Keyboard Toggle (0ms optimistic)
            Button {
                showKeyboardBar.toggle()
            } label: {
                PebbleStageBarIcon(
                    systemName: showKeyboardBar ? "keyboard.chevron.compact.down" : "keyboard",
                    active: showKeyboardBar,
                    accentColor: stageAccent,
                    inkColor: hudInk
                )
                .frame(width: platformStageControlSize, height: platformStageControlSize)
                .contentShape(Circle())
            }
            .buttonStyle(PebblePressButtonStyle())
            .accessibilityLabel("Toggle Keyboard Input")

            // 3. Remote Audio Toggle (0ms optimistic + async AVAudioSession setup)
            Button {
                let next = !audioEnabled
                audioEnabled = next
                onToggleAudio(next)
            } label: {
                PebbleStageBarIcon(
                    systemName: audioEnabled ? "speaker.wave.2.fill" : "speaker.slash",
                    active: audioEnabled,
                    accentColor: stageAccent,
                    inkColor: hudInk
                )
                .frame(width: platformStageControlSize, height: platformStageControlSize)
                .contentShape(Circle())
            }
            .buttonStyle(PebblePressButtonStyle())
            .accessibilityLabel(audioEnabled ? "Mute Remote Audio" : "Enable Remote Audio")

            // 4. More Menu
            moreOptionsMenu

            // 5. Primary Trailing Action (Smart Autofill)
            Button(action: onOpenAutofill) {
                if isCompact {
                    Image(systemName: "lock.shield.fill")
                        .font(AppFont.font(.secondary, weight: .semibold))
                        .foregroundStyle(Color(hex: "#111110"))
                        .frame(width: platformStageControlSize, height: platformStageControlSize)
                        .background(stageAccent, in: Circle())
                        .contentShape(Circle())
                } else {
                    HStack(spacing: 4) {
                        Image(systemName: "lock.shield.fill")
                            .font(AppFont.font(.caption, weight: .bold))
                        Text("Autofill")
                            .font(PebbleTheme.captionFont(.bold))
                            .lineLimit(1)
                    }
                    .fixedSize(horizontal: true, vertical: false)
                    .foregroundStyle(Color(hex: "#111110"))
                    .padding(.horizontal, 10)
                    .frame(height: max(24, platformStageControlSize - 2))
                    .background(stageAccent, in: Capsule())
                    .contentShape(Capsule())
                }
            }
            .buttonStyle(PebblePressButtonStyle())
            .accessibilityLabel("Smart Autofill")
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

    private var moreOptionsMenu: some View {
        Menu {
            Menu {
                ForEach(DesktopQualityPreset.allCases) { item in
                    Button {
                        preset = item
                        session.setPreset(item)
                    } label: {
                        if preset == item {
                            Label(item.label, systemImage: "checkmark")
                        } else {
                            Text(item.label)
                        }
                    }
                }
            } label: {
                Label("Stream Quality: \(preset.label)", systemImage: "sparkles.tv")
            }

            Divider()

            Button {
                let next = !curtainEnabled
                curtainEnabled = next
                session.setCurtainEnabled(next)
            } label: {
                Label(
                    curtainEnabled ? "Disable Privacy Curtain" : "Enable Privacy Curtain",
                    systemImage: curtainEnabled ? "eye.slash.fill" : "eye.slash"
                )
            }

            Button {
                let next = !viewOnly
                viewOnly = next
                session.setViewOnly(next)
            } label: {
                Label(
                    viewOnly ? "Enable Interactive Control" : "Switch to View-Only",
                    systemImage: viewOnly ? "hand.draw" : "lock.fill"
                )
            }

            Button {
                session.refreshStream()
            } label: {
                Label("Refresh Keyframe", systemImage: "arrow.clockwise")
            }

            Divider()

            Menu {
                ForEach(DesktopKeyRemapMode.allCases) { mode in
                    Button {
                        keyRemapMode = mode
                        session.keyRemapMode = mode
                    } label: {
                        if keyRemapMode == mode {
                            Label(mode.label, systemImage: "checkmark")
                        } else {
                            Text(mode.label)
                        }
                    }
                }
            } label: {
                Label("Key Remap: \(keyRemapMode.label)", systemImage: "command")
            }

            if displays.count > 1 {
                Menu {
                    ForEach(displays) { display in
                        Button {
                            activeDisplayId = display.id
                            session.switchDisplay(display.id)
                        } label: {
                            let title = "\(display.name) (\(display.width)×\(display.height))"
                            if activeDisplayId == display.id {
                                Label(title, systemImage: "checkmark")
                            } else {
                                Text(title)
                            }
                        }
                    }
                } label: {
                    Label("Switch Display", systemImage: "display.2")
                }
            }

            Divider()

            Button {
                onOpenDiagnostics()
            } label: {
                Label("Stream Diagnostics", systemImage: "waveform.path.ecg")
            }
        } label: {
            PebbleStageBarIcon(
                systemName: "ellipsis",
                active: curtainEnabled || viewOnly,
                accentColor: stageAccent,
                inkColor: hudInk
            )
            .frame(width: platformStageControlSize, height: platformStageControlSize)
            .contentShape(Circle())
        }
        .pebbleStageBorderlessMenu()
        .accessibilityLabel("More Session Controls")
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
