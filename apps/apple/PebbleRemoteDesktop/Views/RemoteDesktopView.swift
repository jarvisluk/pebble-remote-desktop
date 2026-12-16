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
    private let hudMuted = Color(hex: "#b5b0aa")
    private let hudGlass = Color(hex: "#1c1c1e").opacity(0.80)
    private let hudElevated = Color(hex: "#2c2c2e").opacity(0.90)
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

    var body: some View {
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
                topSessionBar
                    .padding(.top, 8)
                    .padding(.horizontal, 14)

                Spacer()

                if session.viewport.isZoomed {
                    zoomResetPill
                        .padding(.bottom, 8)
                        .transition(.scale.combined(with: .opacity))
                }

                if showKeyboardBar && !isControlsCollapsed {
                    PebbleMobileKeyBar(session: session, showTextInput: true)
                        .padding(.horizontal, 14)
                        .padding(.bottom, 8)
                        .transition(.move(edge: .bottom).combined(with: .opacity))
                }

                if !isControlsCollapsed {
                    floatingControlBar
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

    // MARK: - Top Session Bar (Tappable Telemetry Pill -> Diagnostics)

    private var topSessionBar: some View {
        HStack(spacing: 8) {
            if let onExitSession {
                Button {
                    onExitSession()
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: "chevron.left")
                            .font(.system(size: 12, weight: .bold))
                        Text("Computers")
                            .font(PebbleTheme.captionFont(.semibold))
                    }
                    .foregroundStyle(hudInk)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 7)
                    .background(hudGlass, in: Capsule())
                    .overlay(Capsule().stroke(hudBorder, lineWidth: 1))
                }
                .buttonStyle(.plain)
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
                    if session.isConnected {
                        Text(telemetryCompact)
                            .font(PebbleTheme.monoFont(10, weight: .semibold))
                            .foregroundStyle(stageAccent)
                            .lineLimit(1)
                    }
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 7)
                .background(hudGlass, in: Capsule())
                .overlay(Capsule().stroke(hudBorder, lineWidth: 1))
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Open Stream Diagnostics")

            Spacer(minLength: 4)

            Button {
                isControlsCollapsed.toggle()
            } label: {
                Image(systemName: isControlsCollapsed ? "chevron.up" : "chevron.down")
                    .font(.system(size: 12, weight: .bold))
                    .foregroundStyle(hudInk)
                    .frame(width: 30, height: 30)
                    .background(hudGlass, in: Circle())
                    .overlay(Circle().stroke(hudBorder, lineWidth: 1))
            }
            .buttonStyle(.plain)
            .accessibilityLabel(isControlsCollapsed ? "Show Controls" : "Hide Controls")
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
        .background(hudGlass, in: Capsule())
        .overlay(Capsule().stroke(hudBorder, lineWidth: 1))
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
                    .padding(.vertical, 10)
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
                            .padding(.vertical, 10)
                            .background(hudElevated, in: Capsule())
                            .overlay(Capsule().stroke(hudBorder, lineWidth: 1))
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

    // MARK: - Zoom Reset Pill

    private var zoomResetPill: some View {
        Button {
            session.resetZoom()
        } label: {
            HStack(spacing: 6) {
                Image(systemName: "arrow.up.left.and.down.right.magnifyingglass")
                    .font(.system(size: 12, weight: .semibold))
                Text(String(format: "%.1f× · Reset Zoom", session.viewport.scale))
                    .font(PebbleTheme.monoFont(11, weight: .semibold))
            }
            .foregroundStyle(hudInk)
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
            .background(hudGlass, in: Capsule())
            .overlay(Capsule().stroke(hudBorder, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }

    // MARK: - Floating Glass Bottom Control Bar (Full iOS/iPadOS Feature Parity)

    private var floatingControlBar: some View {
        HStack(spacing: 6) {
            // Pointer Mode Toggle (Direct Touch / Trackpad)
            Button {
                session.pointerMode = (session.pointerMode == .directTouch) ? .trackpad : .directTouch
                session.virtualCursor.isVisible = (session.pointerMode == .trackpad)
            } label: {
                Image(systemName: session.pointerMode.icon)
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(session.pointerMode == .trackpad ? stageAccent : hudInk)
                    .frame(width: 34, height: 34)
                    .background(hudElevated, in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(session.pointerMode == .trackpad ? "Switch to Direct Touch" : "Switch to Trackpad")

            // Keyboard Bar Toggle
            Button {
                showKeyboardBar.toggle()
            } label: {
                Image(systemName: showKeyboardBar ? "keyboard.chevron.compact.down" : "keyboard")
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(showKeyboardBar ? stageAccent : hudInk)
                    .frame(width: 34, height: 34)
                    .background(hudElevated, in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Toggle Keyboard Input")

            // Remote Audio Toggle (AVAudioSession-backed on iOS/iPadOS)
            Button {
                client.setRemoteAudioEnabled(!session.audioEnabled)
            } label: {
                Image(systemName: session.audioEnabled ? "speaker.wave.2.fill" : "speaker.slash")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(session.audioEnabled ? stageAccent : hudInk)
                    .frame(width: 34, height: 34)
                    .background(hudElevated, in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(session.audioEnabled ? "Mute Remote Audio" : "Enable Remote Audio")

            // Stream Quality Preset Menu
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
                Image(systemName: "sparkles.tv")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(hudInk)
                    .frame(width: 34, height: 34)
                    .background(hudElevated, in: Circle())
            }
            .accessibilityLabel("Stream Quality Preset")

            // Overflow Menu: Curtain, View-Only, Force Keyframe, Key Remap, Display Switch, Diagnostics
            Menu {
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
                Image(systemName: "ellipsis")
                    .font(.system(size: 14, weight: .bold))
                    .foregroundStyle((session.curtainEnabled || session.viewOnly) ? stageAccent : hudInk)
                    .frame(width: 34, height: 34)
                    .background(hudElevated, in: Circle())
            }
            .accessibilityLabel("More Session Controls")

            Spacer(minLength: 4)

            // Prominent Smart Autofill Action
            Button {
                onOpenAutofill()
            } label: {
                HStack(spacing: 5) {
                    Image(systemName: "lock.shield.fill")
                        .font(.system(size: 12, weight: .bold))
                    Text("Autofill")
                        .font(PebbleTheme.captionFont(.bold))
                        .lineLimit(1)
                }
                .fixedSize(horizontal: true, vertical: false)
                .foregroundStyle(Color(hex: "#111110"))
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(stageAccent, in: Capsule())
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .background(hudGlass, in: Capsule())
        .overlay(Capsule().stroke(hudBorder, lineWidth: 1))
        .shadow(color: .black.opacity(0.45), radius: 14, y: 6)
    }
}
