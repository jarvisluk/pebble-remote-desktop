import SwiftUI
import PebbleDesktopKit

struct RemoteDesktopView: View {
    @EnvironmentObject var client: RemoteClient
    @Binding var isFullscreen: Bool
    var onOpenAutofill: () -> Void

    var body: some View {
        RemoteDesktopStageContent(
            session: client.desktopSession,
            isFullscreen: $isFullscreen,
            onOpenAutofill: onOpenAutofill
        )
    }
}

private struct RemoteDesktopStageContent: View {
    @EnvironmentObject var client: RemoteClient
    @ObservedObject var session: PebbleDesktopSession
    @Binding var isFullscreen: Bool
    var onOpenAutofill: () -> Void

    @State private var showKeyboardBar = false
    @State private var draftText = ""
    @State private var activeModifiers: Set<String> = []

    private let quickModifiers: [(id: String, label: String)] = [
        ("Meta", "⌘"),
        ("Control", "⌃"),
        ("Alt", "⌥"),
        ("Shift", "⇧")
    ]

    private var isStageActive: Bool {
        switch session.state {
        case .streaming, .connecting, .reconnecting:
            return true
        case .idle, .failed:
            return false
        }
    }

    var body: some View {
        ZStack {
            PebbleTheme.bgPrimary.ignoresSafeArea()

            if isStageActive {
                PebbleHardwareDesktopView(session: session)
                    .ignoresSafeArea(edges: isFullscreen ? .all : [])

                if !session.isConnected {
                    connectingBannerOverlay
                }
            } else {
                emptyStageView
            }

            VStack(spacing: 0) {
                if isFullscreen {
                    fullscreenTopOverlay
                        .padding(.top, 12)
                        .padding(.horizontal, 16)
                }

                Spacer()

                #if os(iOS)
                if session.viewport.isZoomed {
                    zoomResetPill
                        .padding(.bottom, 8)
                        .transition(.scale.combined(with: .opacity))
                }
                #endif

                if showKeyboardBar {
                    keyboardInputBar
                        .padding(.horizontal, 14)
                        .padding(.bottom, 8)
                        .transition(.move(edge: .bottom).combined(with: .opacity))
                }

                floatingControlBar
                    .padding(.horizontal, 14)
                    .padding(.bottom, 12)
            }
        }
        .animation(.spring(response: 0.28, dampingFraction: 0.86), value: showKeyboardBar)
        .animation(.easeOut(duration: 0.2), value: isFullscreen)
        .animation(.easeOut(duration: 0.2), value: session.viewport.isZoomed)
    }

    // MARK: - Connecting Overlay (Non-blocking while first IDR arrives)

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

    // MARK: - Disconnected / Ready Empty State

    private var emptyStageView: some View {
        VStack(spacing: 18) {
            PebbleMascotView(
                size: 72,
                mood: client.connectionError != nil ? .error : (session.isConnected ? .connected : .idle)
            )

            VStack(spacing: 6) {
                Text(statusHeadline)
                    .font(PebbleTheme.titleFont(.bold))
                    .foregroundStyle(PebbleTheme.textPrimary)

                Text(client.hostURLString)
                    .font(PebbleTheme.monoFont(12))
                    .foregroundStyle(PebbleTheme.textMuted)

                if let err = client.connectionError, !err.isEmpty {
                    Text(err)
                        .font(PebbleTheme.captionFont())
                        .foregroundStyle(PebbleTheme.danger)
                        .multilineTextAlignment(.center)
                        .padding(.horizontal, 28)
                        .padding(.top, 4)
                }
            }

            HStack(spacing: 12) {
                Button {
                    client.connect()
                } label: {
                    HStack(spacing: 6) {
                        Image(systemName: client.connectionError != nil ? "arrow.clockwise" : "bolt.fill")
                        Text(client.connectionError != nil ? "Retry" : "Connect")
                            .font(PebbleTheme.bodyFont(.semibold))
                    }
                    .foregroundStyle(PebbleTheme.bgPrimary)
                    .padding(.horizontal, 20)
                    .padding(.vertical, 10)
                    .background(PebbleTheme.accent, in: Capsule())
                }
                .buttonStyle(.plain)

                Button {
                    onOpenAutofill()
                } label: {
                    HStack(spacing: 6) {
                        Image(systemName: "lock.shield.fill")
                        Text("Smart Autofill")
                            .font(PebbleTheme.bodyFont(.semibold))
                    }
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .padding(.horizontal, 16)
                    .padding(.vertical, 10)
                    .background(PebbleTheme.surfaceElevated, in: Capsule())
                    .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
                }
                .buttonStyle(.plain)
            }
        }
        .padding(28)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
        .padding(24)
    }

    private var statusHeadline: String {
        if client.connectionError != nil {
            return "Connection Interrupted"
        }
        return "Ready to Stream Desktop"
    }

    // MARK: - Fullscreen Top Overlay

    private var fullscreenTopOverlay: some View {
        HStack {
            HStack(spacing: 8) {
                PebbleMascotView(size: 20, mood: session.isConnected ? .connected : .idle)
                Text(client.hostInfo?.hostname ?? "Remote Host")
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
            .background(PebbleTheme.surfaceGlass, in: Capsule())
            .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))

            Spacer()

            Button {
                isFullscreen = false
            } label: {
                Label("Exit Fullscreen", systemImage: "arrow.down.right.and.arrow.up.left")
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 6)
                    .background(PebbleTheme.surfaceGlass, in: Capsule())
                    .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
            }
            .buttonStyle(.plain)
        }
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

    // MARK: - Soft Keyboard & Quick Keys Bar

    private var keyboardInputBar: some View {
        VStack(spacing: 8) {
            HStack(spacing: 8) {
                TextField("Type text to remote Mac…", text: $draftText)
                    .textFieldStyle(.plain)
                    .font(PebbleTheme.bodyFont())
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .background(PebbleTheme.surfaceElevated, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                    .onSubmit {
                        sendDraftText()
                    }

                Button {
                    sendDraftText()
                } label: {
                    Text("Send")
                        .font(PebbleTheme.captionFont(.semibold))
                        .foregroundStyle(PebbleTheme.bgPrimary)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 8)
                        .background(PebbleTheme.accent, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                }
                .buttonStyle(.plain)
                .disabled(draftText.isEmpty)
            }

            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    quickKeyButton(title: "Esc", key: "Escape")
                    quickKeyButton(title: "Tab", key: "Tab")
                    quickKeyButton(title: "⏎", key: "Enter")
                    quickKeyButton(title: "⌫", key: "Backspace")

                    Divider()
                        .frame(height: 18)
                        .overlay(PebbleTheme.borderSubtle)

                    ForEach(quickModifiers, id: \.id) { mod in
                        let isActive = activeModifiers.contains(mod.id)
                        Button {
                            if isActive {
                                activeModifiers.remove(mod.id)
                            } else {
                                activeModifiers.insert(mod.id)
                            }
                        } label: {
                            Text(mod.label)
                                .font(PebbleTheme.monoFont(13, weight: .semibold))
                                .foregroundStyle(isActive ? PebbleTheme.bgPrimary : PebbleTheme.textPrimary)
                                .frame(minWidth: 32, minHeight: 28)
                                .background(
                                    isActive ? PebbleTheme.accent : PebbleTheme.surfaceElevated,
                                    in: RoundedRectangle(cornerRadius: 8, style: .continuous)
                                )
                                .overlay(
                                    RoundedRectangle(cornerRadius: 8, style: .continuous)
                                        .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                                )
                        }
                        .buttonStyle(.plain)
                    }

                    quickKeyButton(title: "↑", key: "ArrowUp")
                    quickKeyButton(title: "↓", key: "ArrowDown")
                    quickKeyButton(title: "←", key: "ArrowLeft")
                    quickKeyButton(title: "→", key: "ArrowRight")
                }
            }
        }
        .padding(10)
        .background(PebbleTheme.surfaceGlass, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
    }

    private func quickKeyButton(title: String, key: String) -> some View {
        Button {
            session.sendKey(key: key, modifiers: Array(activeModifiers))
            activeModifiers.removeAll()
        } label: {
            Text(title)
                .font(PebbleTheme.monoFont(12, weight: .semibold))
                .foregroundStyle(PebbleTheme.textPrimary)
                .padding(.horizontal, 10)
                .frame(minHeight: 28)
                .background(PebbleTheme.surfaceElevated, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 8, style: .continuous)
                        .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                )
        }
        .buttonStyle(.plain)
    }

    private func sendDraftText() {
        let text = draftText
        guard !text.isEmpty else { return }
        if !activeModifiers.isEmpty && text.count == 1 {
            session.sendKey(key: text.lowercased(), modifiers: Array(activeModifiers))
            activeModifiers.removeAll()
        } else {
            session.sendTypeText(text)
        }
        draftText = ""
    }

    // MARK: - Live Telemetry Pill & Floating Glass Bottom Control Bar

    private var telemetryLabel: String {
        guard session.isConnected else { return "Offline" }
        var parts: [String] = [session.codecLabel]
        parts.append(String(format: "%.0f FPS", session.fps))
        if let rtt = session.rttMs {
            parts.append("\(rtt)ms")
        }
        return parts.joined(separator: " · ")
    }

    private var floatingControlBar: some View {
        HStack(spacing: 6) {
            // Live codec / FPS / RTT telemetry pill
            HStack(spacing: 5) {
                Circle()
                    .fill(session.isConnected ? PebbleTheme.success : PebbleTheme.textMuted)
                    .frame(width: 7, height: 7)
                Text(telemetryLabel)
                    .font(PebbleTheme.monoFont(11, weight: .semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .lineLimit(1)
            }
            .fixedSize(horizontal: true, vertical: false)
            .padding(.horizontal, 10)
            .padding(.vertical, 7)
            .background(PebbleTheme.surfaceElevated.opacity(0.92), in: Capsule())

            Spacer(minLength: 4)

            #if os(iOS)
            // Direct Touch / Trackpad toggle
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

            // Quality Preset Picker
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

            // Soft Keyboard Toggle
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

            // Display Switcher (V2 Control WS displays or REST displays)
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

            // Fullscreen toggle
            Button {
                isFullscreen.toggle()
            } label: {
                Image(systemName: isFullscreen ? "arrow.down.right.and.arrow.up.left" : "arrow.up.left.and.arrow.down.right")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .frame(width: 34, height: 34)
                    .background(PebbleTheme.surfaceElevated, in: Circle())
            }
            .buttonStyle(.plain)
            .help(isFullscreen ? "Exit Fullscreen" : "Fullscreen")

            // Prominent Smart Autofill CTA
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
