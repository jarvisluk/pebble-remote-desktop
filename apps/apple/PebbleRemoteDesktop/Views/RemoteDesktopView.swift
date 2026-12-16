import PebbleDesktopKit
import SwiftUI

struct RemoteDesktopView: View {
    @EnvironmentObject var client: RemoteClient
    @Binding var isFullscreen: Bool
    var onOpenAutofill: () -> Void
    var onExitSession: (() -> Void)? = nil

    var body: some View {
        RemoteDesktopStageContent(
            session: client.desktopSession,
            isFullscreen: $isFullscreen,
            onOpenAutofill: onOpenAutofill,
            onExitSession: onExitSession
        )
    }
}

private struct RemoteDesktopStageContent: View {
    @EnvironmentObject var client: RemoteClient
    @ObservedObject var session: PebbleDesktopSession
    @Binding var isFullscreen: Bool
    var onOpenAutofill: () -> Void
    var onExitSession: (() -> Void)?

    @State private var showKeyboardBar = ProcessInfo.processInfo.arguments.contains("--show-keybar")
    @State private var isControlsCollapsed = false
    @State private var showDiagnosticsSheet = false

    private let hudInk = Color(hex: "#f3f1ee")
    private let hudBorder = Color.white.opacity(0.14)
    private let stageAccent = Color(hex: "#7aaa98")

    private var isStageActive: Bool {
        switch session.state {
        case .streaming, .connecting, .reconnecting:
            return true
        case .idle, .failed:
            return false
        }
    }

    private var shortHostName: String {
        if let active = client.activeComputerName, !active.isEmpty {
            return active
        }
        guard let raw = client.hostInfo?.hostname, !raw.isEmpty else {
            return URL(string: client.hostURLString)?.host ?? "Remote Host"
        }
        return raw.hasSuffix(".local") ? String(raw.dropLast(6)) : raw
    }

    private let controlButtonSize: CGFloat = 44

    var body: some View {
        GeometryReader { geo in
            let isCompact = geo.size.width < 540

            ZStack {
                Color.black.ignoresSafeArea()

                if isStageActive {
                    PebbleHardwareDesktopView(session: session)
                        .ignoresSafeArea()

                    if !session.isConnected {
                        connectingBannerOverlay
                    }
                } else {
                    emptyStageView
                }

                VStack(spacing: 0) {
                    topSessionBar(isCompact: isCompact)
                        .padding(.top, 8)
                        .padding(.horizontal, 14)

                    Spacer()

                    if showKeyboardBar && !isControlsCollapsed {
                        PebbleMobileKeyBar(session: session, showTextInput: true)
                            .padding(.horizontal, 14)
                            .padding(.bottom, 8)
                            .transition(.move(edge: .bottom).combined(with: .opacity))
                    }

                    if !isControlsCollapsed {
                        floatingControlBar(isCompact: isCompact)
                            .padding(.horizontal, 14)
                            .padding(.bottom, 12)
                            .transition(.move(edge: .bottom).combined(with: .opacity))
                    }
                }
            }
            .persistentSystemOverlays(.hidden)
            .animation(.spring(response: 0.28, dampingFraction: 0.86), value: showKeyboardBar)
            .animation(.easeOut(duration: 0.2), value: isControlsCollapsed)
            .animation(.easeOut(duration: 0.2), value: session.viewport.isZoomed)
            .sheet(isPresented: $showDiagnosticsSheet) {
                NavigationStack {
                    DiagnosticsView(isModal: true)
                        .environmentObject(client)
                }
                .presentationDetents([.medium, .large])
                .presentationDragIndicator(.visible)
            }
        }
    }

    // MARK: - Top Session Bar (Native Liquid Glass + Tappable Diagnostics Pill)

    private func topSessionBar(isCompact: Bool) -> some View {
        HStack(spacing: 10) {
            if let onExitSession {
                Button {
                    onExitSession()
                } label: {
                    if isCompact {
                        Image(systemName: "chevron.left")
                            .font(.system(size: 16, weight: .semibold))
                            .foregroundStyle(hudInk)
                            .frame(width: controlButtonSize, height: controlButtonSize)
                            .stageGlassCircle()
                    } else {
                        HStack(spacing: 5) {
                            Image(systemName: "chevron.left")
                                .font(.system(size: 13, weight: .semibold))
                            Text("Computers")
                                .font(PebbleTheme.captionFont(.semibold))
                        }
                        .foregroundStyle(hudInk)
                        .padding(.horizontal, 14)
                        .frame(height: controlButtonSize)
                        .stageGlassCapsule()
                    }
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Back to Computers")
            }

            Spacer(minLength: 4)

            Button {
                showDiagnosticsSheet = true
            } label: {
                HStack(spacing: 6) {
                    Circle()
                        .fill(session.isConnected ? PebbleTheme.success : PebbleTheme.warning)
                        .frame(width: 7, height: 7)
                    Text(shortHostName)
                        .font(PebbleTheme.captionFont(.semibold))
                        .foregroundStyle(hudInk)
                        .lineLimit(1)
                        .truncationMode(.tail)
                    if session.isConnected {
                        Text(telemetryCompact)
                            .font(PebbleTheme.monoFont(10, weight: .semibold))
                            .foregroundStyle(stageAccent)
                            .lineLimit(1)
                            .fixedSize(horizontal: true, vertical: false)
                    }
                    if session.viewOnly {
                        Image(systemName: "eye")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(PebbleTheme.warning)
                    }
                }
                .padding(.horizontal, 12)
                .frame(minHeight: isCompact ? 38 : controlButtonSize)
                .stageGlassCapsule()
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Open Stream Diagnostics")

            Spacer(minLength: 4)

            if session.viewport.isZoomed {
                Button {
                    session.resetZoom()
                } label: {
                    Text(String(format: "%.1f×", session.viewport.scale))
                        .font(PebbleTheme.monoFont(12, weight: .semibold))
                        .foregroundStyle(stageAccent)
                        .padding(.horizontal, 12)
                        .frame(minHeight: controlButtonSize)
                        .stageGlassCapsule()
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Reset Zoom")
            } else {
                Button {
                    isControlsCollapsed.toggle()
                } label: {
                    Image(systemName: isControlsCollapsed ? "chevron.down" : "chevron.up")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(hudInk)
                        .frame(width: controlButtonSize, height: controlButtonSize)
                        .stageGlassCircle()
                }
                .buttonStyle(.plain)
                .accessibilityLabel(isControlsCollapsed ? "Show Controls" : "Hide Controls")
            }
        }
    }

    private var telemetryCompact: String {
        var parts = [String(format: "%.0f FPS", session.fps)]
        if let rtt = session.rttMs {
            parts.append("\(rtt)ms")
        }
        return parts.joined(separator: " · ")
    }

    // MARK: - Connecting Overlay

    private var connectingBannerOverlay: some View {
        HStack(spacing: 10) {
            ProgressView()
                .controlSize(.small)
                .tint(stageAccent)
            Text("Streaming \(session.codecLabel)…")
                .font(PebbleTheme.captionFont(.semibold))
                .foregroundStyle(hudInk)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .stageGlassCapsule()
        .allowsHitTesting(false)
    }

    // MARK: - Disconnected / Interrupted Fallback

    private var emptyStageView: some View {
        VStack(spacing: 16) {
            PebbleMascotView(
                size: 64,
                mood: client.connectionError != nil ? .error : .idle
            )

            VStack(spacing: 4) {
                Text(client.connectionError != nil ? "Connection Interrupted" : "Session Paused")
                    .font(PebbleTheme.titleFont(.bold))
                    .foregroundStyle(hudInk)

                if let err = client.connectionError, !err.isEmpty {
                    Text(err)
                        .font(PebbleTheme.captionFont())
                        .foregroundStyle(PebbleTheme.danger)
                        .multilineTextAlignment(.center)
                        .padding(.horizontal, 20)
                }
            }

            HStack(spacing: 10) {
                Button {
                    client.connect()
                } label: {
                    HStack(spacing: 6) {
                        Image(systemName: "arrow.clockwise")
                        Text("Reconnect")
                            .font(PebbleTheme.bodyFont(.semibold))
                    }
                    .foregroundStyle(Color(hex: "#111110"))
                    .padding(.horizontal, 18)
                    .frame(minHeight: 44)
                    .background(stageAccent, in: Capsule())
                }
                .buttonStyle(.plain)

                if let onExitSession {
                    Button {
                        onExitSession()
                    } label: {
                        Text("Back to Computers")
                            .font(PebbleTheme.bodyFont(.semibold))
                            .foregroundStyle(hudInk)
                            .padding(.horizontal, 16)
                            .frame(minHeight: 44)
                            .stageGlassCapsule()
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .padding(24)
        .background(Color(hex: "#171717"), in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous).stroke(hudBorder, lineWidth: 1))
        .padding(24)
    }

    // MARK: - Floating Liquid Glass Bottom Control Bar (Responsive iOS/iPadOS)

    private func floatingControlBar(isCompact: Bool) -> some View {
        HStack(spacing: isCompact ? 4 : 6) {
            // Pointer Mode Toggle (Direct Touch / Trackpad)
            Button {
                session.pointerMode = (session.pointerMode == .directTouch) ? .trackpad : .directTouch
                session.virtualCursor.isVisible = (session.pointerMode == .trackpad)
            } label: {
                barIcon(
                    systemName: session.pointerMode.icon,
                    active: session.pointerMode == .trackpad
                )
            }
            .buttonStyle(.plain)
            .accessibilityLabel(session.pointerMode == .trackpad ? "Switch to Direct Touch" : "Switch to Trackpad")

            // Keyboard Bar Toggle
            Button {
                showKeyboardBar.toggle()
            } label: {
                barIcon(
                    systemName: showKeyboardBar ? "keyboard.chevron.compact.down" : "keyboard",
                    active: showKeyboardBar
                )
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Toggle Keyboard Input")

            // Remote Audio Toggle (AVAudioSession-backed on iOS/iPadOS)
            Button {
                client.setRemoteAudioEnabled(!session.audioEnabled)
            } label: {
                barIcon(
                    systemName: session.audioEnabled ? "speaker.wave.2.fill" : "speaker.slash",
                    active: session.audioEnabled
                )
            }
            .buttonStyle(.plain)
            .accessibilityLabel(session.audioEnabled ? "Mute Remote Audio" : "Enable Remote Audio")

            if !isCompact {
                // Stream Quality Preset Menu (direct on iPad/wide)
                Menu {
                    ForEach(DesktopQualityPreset.allCases) { preset in
                        Button {
                            session.setPreset(preset)
                        } label: {
                            if session.preset == preset {
                                Label(preset.label, systemImage: "checkmark")
                            } else {
                                Text(preset.label)
                            }
                        }
                    }
                } label: {
                    barIcon(systemName: "sparkles.tv", active: false)
                }
                .accessibilityLabel("Stream Quality Preset")
            }

            // Overflow Menu: Quality (compact), Curtain, View-Only, Force Keyframe, Key Remap, Display Switch, Diagnostics
            Menu {
                if isCompact {
                    Menu {
                        ForEach(DesktopQualityPreset.allCases) { preset in
                            Button {
                                session.setPreset(preset)
                            } label: {
                                if session.preset == preset {
                                    Label(preset.label, systemImage: "checkmark")
                                } else {
                                    Text(preset.label)
                                }
                            }
                        }
                    } label: {
                        Label("Stream Quality: \(session.preset.label)", systemImage: "sparkles.tv")
                    }

                    Divider()
                }

                Button {
                    session.setCurtainEnabled(!session.curtainEnabled)
                } label: {
                    Label(
                        session.curtainEnabled ? "Disable Privacy Curtain" : "Enable Privacy Curtain",
                        systemImage: session.curtainEnabled ? "eye.slash.fill" : "eye.slash"
                    )
                }

                Button {
                    session.setViewOnly(!session.viewOnly)
                } label: {
                    Label(
                        session.viewOnly ? "Enable Interactive Control" : "Switch to View-Only",
                        systemImage: session.viewOnly ? "hand.draw" : "lock.fill"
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
                            session.keyRemapMode = mode
                        } label: {
                            if session.keyRemapMode == mode {
                                Label(mode.label, systemImage: "checkmark")
                            } else {
                                Text(mode.label)
                            }
                        }
                    }
                } label: {
                    Label("Key Remap: \(session.keyRemapMode.label)", systemImage: "command")
                }

                if session.displays.count > 1 {
                    Menu {
                        ForEach(session.displays) { display in
                            Button {
                                session.switchDisplay(display.id)
                            } label: {
                                let title = "\(display.name) (\(display.width)×\(display.height))"
                                if session.activeDisplayId == display.id {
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
                    showDiagnosticsSheet = true
                } label: {
                    Label("Stream Diagnostics", systemImage: "waveform.path.ecg")
                }
            } label: {
                barIcon(systemName: "ellipsis", active: session.curtainEnabled || session.viewOnly)
            }
            .accessibilityLabel("More Session Controls")

            // Prominent Smart Autofill Action (icon circle on compact iPhone, pill on iPad)
            Button {
                onOpenAutofill()
            } label: {
                if isCompact {
                    Image(systemName: "lock.shield.fill")
                        .font(.system(size: 16, weight: .semibold))
                        .foregroundStyle(Color(hex: "#111110"))
                        .frame(width: controlButtonSize, height: controlButtonSize)
                        .background(stageAccent, in: Circle())
                } else {
                    HStack(spacing: 5) {
                        Image(systemName: "lock.shield.fill")
                            .font(.system(size: 12, weight: .bold))
                        Text("Autofill")
                            .font(PebbleTheme.captionFont(.bold))
                            .lineLimit(1)
                    }
                    .fixedSize(horizontal: true, vertical: false)
                    .foregroundStyle(Color(hex: "#111110"))
                    .padding(.horizontal, 14)
                    .frame(height: controlButtonSize)
                    .background(stageAccent, in: Capsule())
                }
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Smart Autofill")
        }
        .padding(.horizontal, isCompact ? 6 : 8)
        .padding(.vertical, 5)
        .stageGlassCapsule()
    }

    private func barIcon(systemName: String, active: Bool) -> some View {
        Image(systemName: systemName)
            .font(.system(size: 16, weight: .semibold))
            .foregroundStyle(active ? stageAccent : hudInk)
            .frame(width: controlButtonSize, height: controlButtonSize)
            .background(
                Circle().fill(active ? stageAccent.opacity(0.18) : Color.clear)
            )
            .contentShape(Circle())
    }
}

private extension View {
    @ViewBuilder
    func stageGlassCapsule() -> some View {
        if #available(iOS 26.0, macOS 26.0, *) {
            self.glassEffect(.regular.interactive(), in: Capsule())
        } else {
            self
                .background(.ultraThinMaterial, in: Capsule())
                .overlay(Capsule().stroke(Color.white.opacity(0.14), lineWidth: 1))
                .shadow(color: .black.opacity(0.38), radius: 12, y: 5)
        }
    }

    @ViewBuilder
    func stageGlassCircle() -> some View {
        if #available(iOS 26.0, macOS 26.0, *) {
            self.glassEffect(.regular.interactive(), in: Circle())
        } else {
            self
                .background(.ultraThinMaterial, in: Circle())
                .overlay(Circle().stroke(Color.white.opacity(0.14), lineWidth: 1))
                .shadow(color: .black.opacity(0.38), radius: 10, y: 4)
        }
    }
}
