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

    private var controlButtonSize: CGFloat {
        platformMinHitTarget
    }

    private var telemetryCompact: String {
        var parts = [String(format: "%.0f FPS", session.fps)]
        if let rtt = session.rttMs {
            parts.append("\(rtt)ms")
        }
        return parts.joined(separator: " · ")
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

            PebbleStageChromeLayout(
                isZoomed: session.viewport.isZoomed,
                zoomScale: session.viewport.scale,
                onResetZoom: { session.resetZoom() },
                isControlsCollapsed: $isControlsCollapsed,
                accentColor: stageAccent,
                inkColor: hudInk,
                topLeading: { isCompact in
                    if let onExitSession {
                        Button(action: onExitSession) {
                            if isCompact {
                                Image(systemName: "chevron.left")
                                    .font(.callout.weight(.semibold))
                                    .foregroundStyle(hudInk)
                                    .frame(width: 44, height: 44)
                                    .pebbleStageGlassCircle()
                            } else {
                                HStack(spacing: 5) {
                                    Image(systemName: "chevron.left")
                                        .font(.footnote.weight(.semibold))
                                    Text("Computers")
                                        .font(PebbleTheme.captionFont(.semibold))
                                }
                                .foregroundStyle(hudInk)
                                .padding(.horizontal, 14)
                                .frame(height: 44)
                                .pebbleStageGlassCapsule()
                            }
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("Back to Computers")
                    } else {
                        Color.clear.frame(width: 44, height: 44)
                    }
                },
                topCenter: { isCompact in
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
                                    .font(AppFont.mono(.caption, weight: .semibold))
                                    .foregroundStyle(stageAccent)
                                    .lineLimit(1)
                                    .fixedSize(horizontal: true, vertical: false)
                            }
                            if session.viewOnly {
                                Image(systemName: "eye")
                                    .font(.caption2.weight(.semibold))
                                    .foregroundStyle(PebbleTheme.warning)
                            }
                        }
                        .padding(.horizontal, 12)
                        .frame(minHeight: isCompact ? 38 : 44)
                        .pebbleStageGlassCapsule()
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Open Stream Diagnostics")
                },
                keyboardOverlay: {
                    if showKeyboardBar {
                        PebbleMobileKeyBar(session: session, showTextInput: true)
                    }
                },
                bottomControls: { isCompact in
                    // 1. Pointer Mode Toggle
                    Button {
                        session.pointerMode = (session.pointerMode == .directTouch) ? .trackpad : .directTouch
                        session.virtualCursor.isVisible = (session.pointerMode == .trackpad)
                    } label: {
                        PebbleStageBarIcon(
                            systemName: session.pointerMode.icon,
                            active: session.pointerMode == .trackpad,
                            accentColor: stageAccent,
                            inkColor: hudInk
                        )
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(session.pointerMode == .trackpad ? "Switch to Direct Touch" : "Switch to Trackpad")

                    // 2. Keyboard Toggle
                    Button {
                        showKeyboardBar.toggle()
                    } label: {
                        PebbleStageBarIcon(
                            systemName: showKeyboardBar ? "keyboard.chevron.compact.down" : "keyboard",
                            active: showKeyboardBar,
                            accentColor: stageAccent,
                            inkColor: hudInk
                        )
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Toggle Keyboard Input")

                    // 3. Remote Audio Toggle
                    Button {
                        client.setRemoteAudioEnabled(!session.audioEnabled)
                    } label: {
                        PebbleStageBarIcon(
                            systemName: session.audioEnabled ? "speaker.wave.2.fill" : "speaker.slash",
                            active: session.audioEnabled,
                            accentColor: stageAccent,
                            inkColor: hudInk
                        )
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(session.audioEnabled ? "Mute Remote Audio" : "Enable Remote Audio")

                    // 4. More Menu
                    moreOptionsMenu(isCompact: isCompact)

                    // 5. Primary Trailing Action (Smart Autofill)
                    Button(action: onOpenAutofill) {
                        if isCompact {
                            Image(systemName: "lock.shield.fill")
                                .font(.callout.weight(.semibold))
                                .foregroundStyle(Color(hex: "#111110"))
                                .frame(width: 44, height: 44)
                                .background(stageAccent, in: Circle())
                        } else {
                            HStack(spacing: 5) {
                                Image(systemName: "lock.shield.fill")
                                    .font(.caption.weight(.bold))
                                Text("Autofill")
                                    .font(PebbleTheme.captionFont(.bold))
                                    .lineLimit(1)
                            }
                            .fixedSize(horizontal: true, vertical: false)
                            .foregroundStyle(Color(hex: "#111110"))
                            .padding(.horizontal, 14)
                            .frame(height: 44)
                            .background(stageAccent, in: Capsule())
                        }
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Smart Autofill")
                }
            )
        }
        .pebbleHideSystemOverlays()
        .animation(.spring(response: 0.28, dampingFraction: 0.86), value: showKeyboardBar)
        .sheet(isPresented: $showDiagnosticsSheet) {
            NavigationStack {
                DiagnosticsView(isModal: true)
                    .environmentObject(client)
            }
            .pebbleSheetDetentsMediumLarge()
        }
        .onAppear {
            ClientDiagnosticsLogger.shared.log(
                "info",
                category: "desktop",
                "desktop_stage_appear",
                fields: ["target": client.activeDesktopTarget ?? "local"]
            )
        }
        .onDisappear {
            ClientDiagnosticsLogger.shared.log(
                "info",
                category: "desktop",
                "desktop_stage_disappear",
                fields: ["target": client.activeDesktopTarget ?? "local"]
            )
        }
    }

    private func moreOptionsMenu(isCompact: Bool) -> some View {
        Menu {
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
            PebbleStageBarIcon(
                systemName: "ellipsis",
                active: session.curtainEnabled || session.viewOnly,
                accentColor: stageAccent,
                inkColor: hudInk
            )
        }
        .accessibilityLabel("More Session Controls")
    }

    // MARK: - Connecting & Empty Overlays

    private var connectingBannerOverlay: some View {
        HStack(spacing: 10) {
            ProgressView()
                .controlSize(platformInlineProgressControlSize)
                .tint(stageAccent)
            Text("Streaming \(session.codecLabel)…")
                .font(AppFont.font(.caption, weight: .semibold))
                .foregroundStyle(hudInk)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .pebbleStageGlassCapsule()
        .allowsHitTesting(false)
    }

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
                PebblePrimaryButton("Reconnect", systemImage: "arrow.clockwise", tint: stageAccent) {
                    client.connect()
                }

                if let onExitSession {
                    Button("Back to Computers") {
                        onExitSession()
                    }
                    .buttonStyle(.bordered)
                    .buttonBorderShape(.capsule)
                    .controlSize(platformControlSize)
                    .tint(hudInk)
                    .frame(minHeight: platformMinHitTarget)
                }
            }
        }
        .padding(24)
        .background(Color(hex: "#171717"), in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous).stroke(hudBorder, lineWidth: 1))
        .padding(24)
    }
}
