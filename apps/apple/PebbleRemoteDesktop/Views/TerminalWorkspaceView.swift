import PebbleDesktopKit
import SwiftUI

struct TerminalWorkspaceView: View {
    @EnvironmentObject var client: RemoteClient
    @ObservedObject var store: TerminalWorkspaceStore
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    @State private var ctrlArmed = false
    @StateObject private var softKeyboard = PebbleSoftKeyboardObserver()

    private var shouldShowAccessoryKeybar: Bool {
        PebbleSoftKeyboardGeometry.shouldShowAccessoryBar(
            isTouchPlatform: platformIsTouch,
            isTabActive: !store.tabs.isEmpty,
            isReadOnly: false,
            isSceneActive: scenePhase == .active,
            isSoftKeyboardVisible: softKeyboard.isVisible,
            isInputFocused: store.activeTab?.controller.isInputFocused == true
        )
    }

    private var isCompactWidth: Bool {
        !platformDefaultWideLayout && horizontalSizeClass == .compact
    }

    private var selectedTargetName: String {
        if let found = store.targets.first(where: { $0.id == store.selectedTargetID }) {
            return found.name
        }
        return client.hostInfo?.hostname ?? "This Device"
    }

    var body: some View {
        VStack(spacing: 0) {
            topToolbar

            if !store.tabs.isEmpty {
                tabStrip
            }

            if let err = store.errorMessage, !err.isEmpty {
                HStack(spacing: 8) {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .foregroundStyle(PebbleTheme.warning)
                        .accessibilityHidden(true)
                    Text(err)
                        .font(AppFont.font(.caption))
                        .foregroundStyle(PebbleTheme.textSecondary)
                        .lineLimit(2)
                    Spacer()
                    Button {
                        store.errorMessage = nil
                    } label: {
                        Image(systemName: "xmark")
                            .font(AppFont.font(.caption, weight: .semibold))
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Dismiss error")
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(PebbleTheme.surfaceElevated)
            }

            terminalCanvasArea

            if shouldShowAccessoryKeybar {
                accessoryKeybar
                    .transition(.move(edge: .bottom).combined(with: .opacity))
            }
        }
        .animation(reduceMotion ? nil : .easeOut(duration: softKeyboard.animationDuration), value: shouldShowAccessoryKeybar)
        .background(PebbleTheme.bgPrimary)
        .onChange(of: softKeyboard.isVisible) { wasVisible, nowVisible in
            if wasVisible && !nowVisible {
                ctrlArmed = false
                store.activeTab?.controller.blur()
            }
        }
        .onChange(of: scenePhase) { _, next in
            if next != .active {
                ctrlArmed = false
                store.activeTab?.controller.blur()
            }
        }
        .onChange(of: store.activeTab?.id) { _, _ in
            ctrlArmed = false
        }
        .onDisappear {
            ctrlArmed = false
            store.activeTab?.controller.blur()
        }
        .task {
            #if DEBUG
            if AppShowcaseFixtures.isActive { return }
            #endif
            await store.refreshTargetsAndSessions(client: client)
        }
    }

    private var topToolbar: some View {
        HStack(spacing: 8) {
            Menu {
                if store.targets.isEmpty {
                    Button {
                        store.selectedTargetID = "local"
                    } label: {
                        Label(selectedTargetName, systemImage: "desktopcomputer")
                    }
                } else {
                    ForEach(store.targets) { target in
                        Button {
                            store.selectedTargetID = target.id
                        } label: {
                            HStack {
                                Text(target.online ? target.name : "\(target.name) (Offline)")
                                if target.id == store.selectedTargetID {
                                    Image(systemName: "checkmark")
                                }
                            }
                        }
                        .disabled(!target.online)
                    }
                }
            } label: {
                HStack(spacing: 6) {
                    Image(systemName: "terminal")
                        .font(AppFont.font(.caption, weight: .semibold))
                    Text(selectedTargetName)
                        .font(AppFont.font(.secondary, weight: .medium))
                        .lineLimit(1)
                    Image(systemName: "chevron.up.chevron.down")
                        .font(AppFont.font(.caption))
                        .foregroundStyle(PebbleTheme.textMuted)
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(PebbleTheme.surfaceElevated, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Select target machine")

            Button {
                Task {
                    await store.openNewTab(client: client)
                }
            } label: {
                if isCompactWidth {
                    Image(systemName: "plus")
                        .font(AppFont.font(.secondary, weight: .semibold))
                } else {
                    Label("New Terminal", systemImage: "plus")
                        .font(AppFont.font(.caption, weight: .semibold))
                        .lineLimit(1)
                        .fixedSize(horizontal: true, vertical: false)
                }
            }
            .buttonStyle(.borderedProminent)
            .tint(PebbleTheme.accent)
            .pebbleProminentForeground(disabled: store.isCreating)
            .controlSize(platformControlSize)
            .fixedSize(horizontal: true, vertical: false)
            .accessibilityLabel("New Terminal")
            .disabled(store.isCreating)

            Spacer(minLength: 4)

            if let tab = store.activeTab {
                HStack(spacing: 6) {
                    Button {
                        tab.controller.copySelectionToClipboard(fallbackToVisible: true)
                    } label: {
                        Image(systemName: "doc.on.doc")
                            .font(AppFont.font(.secondary))
                    }
                    .buttonStyle(.bordered)
                    .controlSize(platformControlSize)
                    .accessibilityLabel("Copy selection")

                    Button {
                        if let text = SecureClipboard.readPlain(), !text.isEmpty {
                            tab.controller.pasteText(text)
                        }
                    } label: {
                        Image(systemName: "doc.on.clipboard")
                            .font(AppFont.font(.secondary))
                    }
                    .buttonStyle(.bordered)
                    .controlSize(platformControlSize)
                    .accessibilityLabel("Paste")

                    Button {
                        tab.controller.clear()
                    } label: {
                        Image(systemName: "trash")
                            .font(AppFont.font(.secondary))
                    }
                    .buttonStyle(.bordered)
                    .controlSize(platformControlSize)
                    .accessibilityLabel("Clear terminal")

                    Button {
                        tab.controller.reconnect()
                    } label: {
                        Image(systemName: "arrow.clockwise")
                            .font(AppFont.font(.secondary))
                    }
                    .buttonStyle(.bordered)
                    .controlSize(platformControlSize)
                    .accessibilityLabel("Reconnect terminal")
                }
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .background(PebbleTheme.bgSecondary)
        .overlay(alignment: .bottom) {
            Rectangle()
                .fill(PebbleTheme.borderSubtle)
                .frame(height: 0.5)
        }
    }

    private var tabStrip: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                ForEach(Array(store.tabs.enumerated()), id: \.element.id) { index, tab in
                    let isSelected = tab.id == store.activeTab?.id
                    HStack(spacing: 6) {
                        Button {
                            store.selectTab(tab.id)
                        } label: {
                            HStack(spacing: 6) {
                                Circle()
                                    .fill(tab.controller.connected ? PebbleTheme.success : PebbleTheme.textMuted)
                                    .frame(width: 6, height: 6)
                                Text(tab.hostLabel)
                                    .font(AppFont.font(.caption, weight: isSelected ? .semibold : .regular))
                                    .foregroundStyle(isSelected ? PebbleTheme.textPrimary : PebbleTheme.textSecondary)
                                    .lineLimit(1)
                                Text("#\(index + 1)")
                                    .font(AppFont.mono(.caption))
                                    .foregroundStyle(PebbleTheme.textMuted)
                            }
                        }
                        .buttonStyle(.plain)
                        Button {
                            Task {
                                await store.closeTab(client: client, id: tab.id)
                            }
                        } label: {
                            Image(systemName: "xmark")
                                .font(AppFont.font(.caption, weight: .semibold))
                                .foregroundStyle(PebbleTheme.textMuted)
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("Close tab \(tab.hostLabel)")
                    }
                    .padding(.horizontal, 10)
                    .padding(.vertical, 6)
                    .background(
                        isSelected ? PebbleTheme.surfaceElevated : PebbleTheme.bgSecondary,
                        in: RoundedRectangle(cornerRadius: 8, style: .continuous)
                    )
                    .overlay(
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .stroke(isSelected ? PebbleTheme.accent.opacity(0.6) : PebbleTheme.borderSubtle, lineWidth: 1)
                            .allowsHitTesting(false)
                    )
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
        }
        .background(PebbleTheme.bgPrimary)
        .overlay(alignment: .bottom) {
            Rectangle()
                .fill(PebbleTheme.borderSubtle)
                .frame(height: 0.5)
        }
    }

    private var terminalCanvasArea: some View {
        ZStack {
            if store.tabs.isEmpty {
                ContentUnavailableView {
                    Label("No Open Terminals", systemImage: "terminal")
                } description: {
                    Text("Open an interactive shell directly on any online machine without starting remote desktop video.")
                } actions: {
                    Button {
                        Task {
                            await store.openNewTab(client: client)
                        }
                    } label: {
                        Label("Open Terminal", systemImage: "plus")
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(PebbleTheme.accent)
                    .pebbleProminentForeground(disabled: store.isCreating)
                    .disabled(store.isCreating)
                }
            } else {
                ForEach(store.tabs) { tab in
                    let isSelected = tab.id == store.activeTab?.id
                    TerminalSurfaceView(controller: tab.controller)
                        .opacity(isSelected ? 1 : 0)
                        .allowsHitTesting(isSelected)
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var accessoryKeybar: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                keyButton("Esc") { sendKey("\u{1B}") }
                keyButton("Tab") { sendKey("\t") }
                Button {
                    ctrlArmed.toggle()
                } label: {
                    Text("Ctrl")
                        .font(AppFont.mono(.caption, weight: .semibold))
                        .padding(.horizontal, 10)
                        .padding(.vertical, 6)
                        .background(
                            ctrlArmed ? PebbleTheme.accent : PebbleTheme.surfaceElevated,
                            in: RoundedRectangle(cornerRadius: 6, style: .continuous)
                        )
                        .foregroundStyle(ctrlArmed ? PebbleTheme.onAccent : PebbleTheme.textPrimary)
                }
                .buttonStyle(.plain)
                keyButton("^C") { sendKey("\u{03}") }
                keyButton("^D") { sendKey("\u{04}") }
                keyButton("^L") { sendKey("\u{0C}") }
                keyButton("↑") { sendKey("\u{1B}[A") }
                keyButton("↓") { sendKey("\u{1B}[B") }
                keyButton("←") { sendKey("\u{1B}[D") }
                keyButton("→") { sendKey("\u{1B}[C") }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
        }
        .background(PebbleTheme.bgSecondary)
        .overlay(alignment: .top) {
            Rectangle()
                .fill(PebbleTheme.borderSubtle)
                .frame(height: 0.5)
        }
    }

    private func keyButton(_ label: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(label)
                .font(AppFont.mono(.caption, weight: .medium))
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(PebbleTheme.surfaceElevated, in: RoundedRectangle(cornerRadius: 6, style: .continuous))
                .foregroundStyle(PebbleTheme.textPrimary)
        }
        .buttonStyle(.plain)
    }

    private func sendKey(_ seq: String) {
        guard let tab = store.activeTab else { return }
        if ctrlArmed && seq.count == 1, let scalar = seq.uppercased().unicodeScalars.first, scalar.value >= 64, scalar.value <= 95 {
            let ctrlScalar = UnicodeScalar(scalar.value - 64)!
            tab.controller.sendInput(String(ctrlScalar))
            ctrlArmed = false
            return
        }
        tab.controller.sendInput(seq)
    }
}
