import SwiftUI
import PebbleDesktopKit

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

    private var isStageActive: Bool {
        switch session.state {
        case .streaming, .connecting, .reconnecting:
            return true
        case .idle, .failed:
            return false
        }
    }

    private var shortHostName: String {
        guard let raw = client.hostInfo?.hostname, !raw.isEmpty else {
            return URL(string: client.hostURLString)?.host ?? "Remote Host"
        }
        return raw.hasSuffix(".local") ? String(raw.dropLast(6)) : raw
    }

    var body: some View {
        ZStack {
            PebbleTheme.bgPrimary.ignoresSafeArea()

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

                #if os(iOS)
                if session.viewport.isZoomed {
                    zoomResetPill
                        .padding(.bottom, 8)
                        .transition(.scale.combined(with: .opacity))
                }
                #endif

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
        .animation(.spring(response: 0.28, dampingFraction: 0.86), value: showKeyboardBar)
        .animation(.easeOut(duration: 0.2), value: isControlsCollapsed)
        .animation(.easeOut(duration: 0.2), value: session.viewport.isZoomed)
    }

    // MARK: - Top Session Bar (Plan A Floating Pill)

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
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 7)
                    .background(PebbleTheme.surfaceGlass, in: Capsule())
                    .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
                }
                .buttonStyle(.plain)
            }

            Spacer(minLength: 4)

            HStack(spacing: 6) {
                Circle()
                    .fill(session.isConnected ? PebbleTheme.success : PebbleTheme.warning)
                    .frame(width: 7, height: 7)
                Text(shortHostName)
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .lineLimit(1)
                if session.isConnected {
                    Text(telemetryCompact)
                        .font(PebbleTheme.monoFont(10, weight: .semibold))
                        .foregroundStyle(PebbleTheme.accent)
                        .lineLimit(1)
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 7)
            .background(PebbleTheme.surfaceGlass, in: Capsule())
            .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))

            Spacer(minLength: 4)

            Button {
                isControlsCollapsed.toggle()
            } label: {
                Image(systemName: isControlsCollapsed ? "chevron.up" : "chevron.down")
                    .font(.system(size: 12, weight: .bold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .frame(width: 30, height: 30)
                    .background(PebbleTheme.surfaceGlass, in: Circle())
                    .overlay(Circle().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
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
                .tint(PebbleTheme.accent)
            Text("Streaming \(session.codecLabel)…")
                .font(PebbleTheme.captionFont(.semibold))
                .foregroundStyle(PebbleTheme.textPrimary)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .background(PebbleTheme.surfaceGlass, in: Capsule())
        .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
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
                    .foregroundStyle(PebbleTheme.textPrimary)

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
                    .foregroundStyle(PebbleTheme.bgPrimary)
                    .padding(.horizontal, 18)
                    .padding(.vertical, 10)
                    .background(PebbleTheme.accent, in: Capsule())
                }
                .buttonStyle(.plain)

                if let onExitSession {
                    Button {
                        onExitSession()
                    } label: {
                        Text("Back to Computers")
                            .font(PebbleTheme.bodyFont(.semibold))
                            .foregroundStyle(PebbleTheme.textPrimary)
                            .padding(.horizontal, 16)
                            .padding(.vertical, 10)
                            .background(PebbleTheme.surfaceElevated, in: Capsule())
                            .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .padding(24)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous).stroke(PebbleTheme.borderSubtle, lineWidth: 1))
        .padding(24)
    }

    // MARK: - iOS Zoom Reset Pill

    #if os(iOS)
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
            .foregroundStyle(PebbleTheme.textPrimary)
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
            .background(PebbleTheme.surfaceGlass, in: Capsule())
            .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }
    #endif

    // MARK: - Floating Glass Bottom Control Bar

    private var floatingControlBar: some View {
        HStack(spacing: 6) {
            #if os(iOS)
            Button {
                session.pointerMode = (session.pointerMode == .directTouch) ? .trackpad : .directTouch
                session.virtualCursor.isVisible = (session.pointerMode == .trackpad)
            } label: {
                Image(systemName: session.pointerMode.icon)
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(session.pointerMode == .trackpad ? PebbleTheme.accent : PebbleTheme.textPrimary)
                    .frame(width: 34, height: 34)
                    .background(PebbleTheme.surfaceElevated, in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(session.pointerMode == .trackpad ? "Switch to Direct Touch" : "Switch to Trackpad")
            #endif

            #if os(macOS)
            Button {
                session.setAudioEnabled(!session.audioEnabled)
            } label: {
                Image(systemName: session.audioEnabled ? "speaker.wave.2.fill" : "speaker.slash")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(session.audioEnabled ? PebbleTheme.accent : PebbleTheme.textPrimary)
                    .frame(width: 34, height: 34)
                    .background(PebbleTheme.surfaceElevated, in: Circle())
            }
            .buttonStyle(.plain)
            .help(session.audioEnabled ? "Mute Remote Audio" : "Enable Remote Audio")

            Button {
                session.setCurtainEnabled(!session.curtainEnabled)
            } label: {
                Image(systemName: session.curtainEnabled ? "eye.slash.fill" : "eye.slash")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(session.curtainEnabled ? PebbleTheme.accent : PebbleTheme.textPrimary)
                    .frame(width: 34, height: 34)
                    .background(PebbleTheme.surfaceElevated, in: Circle())
            }
            .buttonStyle(.plain)
            .help("Toggle Privacy Curtain")

            Button {
                session.setViewOnly(!session.viewOnly)
            } label: {
                Image(systemName: session.viewOnly ? "lock.fill" : "hand.draw")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(session.viewOnly ? PebbleTheme.accent : PebbleTheme.textPrimary)
                    .frame(width: 34, height: 34)
                    .background(PebbleTheme.surfaceElevated, in: Circle())
            }
            .buttonStyle(.plain)
            .help(session.viewOnly ? "View-Only Enabled" : "Interactive Control")

            Button {
                session.refreshStream()
            } label: {
                Image(systemName: "arrow.clockwise")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .frame(width: 34, height: 34)
                    .background(PebbleTheme.surfaceElevated, in: Circle())
            }
            .buttonStyle(.plain)
            .help("Refresh Stream Keyframe")

            Menu {
                ForEach(DesktopKeyRemapMode.allCases) { mode in
                    Button {
                        session.keyRemapMode = mode
                    } label: {
                        HStack {
                            Text(mode.label)
                            if session.keyRemapMode == mode {
                                Image(systemName: "checkmark")
                            }
                        }
                    }
                }
            } label: {
                Image(systemName: "command")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(session.keyRemapMode == .raw ? PebbleTheme.textSecondary : PebbleTheme.accent)
                    .frame(width: 34, height: 34)
                    .background(PebbleTheme.surfaceElevated, in: Circle())
            }
            .menuStyle(.borderlessButton)
            .help("Shortcut Remap Mode (\(session.keyRemapMode.label))")
            #endif

            Menu {
                ForEach(DesktopQualityPreset.allCases) { preset in
                    Button {
                        session.setPreset(preset)
                    } label: {
                        HStack {
                            Text(preset.label)
                            if session.preset == preset {
                                Image(systemName: "checkmark")
                            }
                        }
                    }
                }
            } label: {
                Image(systemName: "sparkles.tv")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .frame(width: 34, height: 34)
                    .background(PebbleTheme.surfaceElevated, in: Circle())
            }
            .menuStyle(.borderlessButton)
            .help("Stream Quality Preset")

            Button {
                showKeyboardBar.toggle()
            } label: {
                Image(systemName: showKeyboardBar ? "keyboard.chevron.compact.down" : "keyboard")
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(showKeyboardBar ? PebbleTheme.accent : PebbleTheme.textPrimary)
                    .frame(width: 34, height: 34)
                    .background(PebbleTheme.surfaceElevated, in: Circle())
            }
            .buttonStyle(.plain)
            .help("Toggle Keyboard Input")

            if session.displays.count > 1 {
                Menu {
                    ForEach(session.displays) { display in
                        Button {
                            session.switchDisplay(display.id)
                        } label: {
                            HStack {
                                Text("\(display.name) (\(display.width)×\(display.height))")
                                if session.activeDisplayId == display.id {
                                    Image(systemName: "checkmark")
                                }
                            }
                        }
                    }
                } label: {
                    Image(systemName: "display.2")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .frame(width: 34, height: 34)
                        .background(PebbleTheme.surfaceElevated, in: Circle())
                }
                .menuStyle(.borderlessButton)
                .help("Switch Display")
            }

            Spacer(minLength: 4)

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
                .foregroundStyle(PebbleTheme.bgPrimary)
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(PebbleTheme.accent, in: Capsule())
            }
            .buttonStyle(.plain)
            #if os(macOS)
            .keyboardShortcut("l", modifiers: [.command, .shift])
            .help("Smart Autofill (⌘⇧L)")
            #endif
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .background(PebbleTheme.surfaceGlass, in: Capsule())
        .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
        .shadow(color: .black.opacity(0.45), radius: 14, y: 6)
    }
}
