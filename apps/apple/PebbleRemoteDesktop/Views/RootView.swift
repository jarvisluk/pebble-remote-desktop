import SwiftUI
import PebbleDesktopKit

#if os(iOS)
private enum IOSRootTab: String, CaseIterable, Hashable {
    case desktop
    case vault
    case hosts

    var title: String {
        switch self {
        case .desktop: return "Desktop"
        case .vault: return "Vault"
        case .hosts: return "Hosts"
        }
    }

    var systemImage: String {
        switch self {
        case .desktop: return "display"
        case .vault: return "lock.shield"
        case .hosts: return "server.rack"
        }
    }
}
#endif

#if os(macOS)
private enum MacSidebarItem: String, CaseIterable, Hashable, Identifiable {
    case desktop
    case hosts
    case vault
    case audit

    var id: String { rawValue }

    var title: String {
        switch self {
        case .desktop: return "Remote Desktop"
        case .hosts: return "Hosts"
        case .vault: return "Vault"
        case .audit: return "Audit Log"
        }
    }

    var systemImage: String {
        switch self {
        case .desktop: return "display"
        case .hosts: return "server.rack"
        case .vault: return "lock.shield"
        case .audit: return "checkmark.shield"
        }
    }
}
#endif

struct RootView: View {
    @EnvironmentObject var client: RemoteClient
    @State private var showAutofillSheet = false
    @State private var isDesktopFullscreen = false

    #if os(iOS)
    @State private var selectedTab: IOSRootTab = ProcessInfo.processInfo.arguments.contains("--tab-hosts") ? .hosts : .desktop
    #endif

    #if os(macOS)
    @State private var selectedSidebar: MacSidebarItem? = .desktop
    #endif

    var body: some View {
        Group {
            #if os(iOS)
            iosBody
            #else
            macBody
            #endif
        }
        .background(PebbleTheme.bgPrimary.ignoresSafeArea())
        .sheet(isPresented: $showAutofillSheet) {
            AutofillSheetView()
                .environmentObject(client)
                #if os(macOS)
                .frame(minWidth: 520, minHeight: 620)
                #endif
        }
        .onReceive(NotificationCenter.default.publisher(for: .pebbleOpenAutofill)) { _ in
            showAutofillSheet = true
        }
        .task {
            if ProcessInfo.processInfo.arguments.contains("--auto-connect") {
                client.connect()
            } else {
                async let info: Void = client.refreshInfo()
                async let vault: Void = client.refreshVault()
                async let audit: Void = client.refreshAudit()
                _ = await (info, vault, audit)
            }
        }
    }

    private var shortHostDisplayName: String {
        guard let raw = client.hostInfo?.hostname, !raw.isEmpty else {
            return "Pebble Desktop"
        }
        if raw.hasSuffix(".local") {
            return String(raw.dropLast(6))
        }
        return raw
    }

    // MARK: - iOS / iPadOS Layout

    #if os(iOS)
    private var iosBody: some View {
        ZStack(alignment: .bottomTrailing) {
            TabView(selection: $selectedTab) {
                NavigationStack {
                    RemoteDesktopView(
                        isFullscreen: $isDesktopFullscreen,
                        onOpenAutofill: { showAutofillSheet = true }
                    )
                    .navigationBarTitleDisplayMode(.inline)
                    .toolbar(isDesktopFullscreen ? .hidden : .visible, for: .navigationBar)
                    .toolbar(isDesktopFullscreen ? .hidden : .visible, for: .tabBar)
                    .toolbar {
                        if !isDesktopFullscreen {
                            ToolbarItem(placement: .principal) {
                                HStack(spacing: 8) {
                                    PebbleMascotView(
                                        size: 24,
                                        mood: client.isConnected ? .connected : (client.connectionError != nil ? .error : .idle)
                                    )
                                    .frame(width: 24, height: 24)
                                    Text(shortHostDisplayName)
                                        .font(PebbleTheme.bodyFont(.semibold))
                                        .foregroundStyle(PebbleTheme.textPrimary)
                                        .lineLimit(1)
                                        .truncationMode(.tail)
                                }
                                .fixedSize(horizontal: true, vertical: false)
                            }
                            ToolbarItem(placement: .topBarTrailing) {
                                Button {
                                    if client.isConnected {
                                        client.disconnect()
                                    } else {
                                        client.connect()
                                    }
                                } label: {
                                    Image(systemName: client.isConnected ? "bolt.horizontal.circle.fill" : "bolt.horizontal.circle")
                                        .foregroundStyle(client.isConnected ? PebbleTheme.success : PebbleTheme.accent)
                                }
                            }
                        }
                    }
                }
                .tag(IOSRootTab.desktop)
                .tabItem {
                    Label(IOSRootTab.desktop.title, systemImage: IOSRootTab.desktop.systemImage)
                }

                NavigationStack {
                    VaultView(initialSegment: .credentials)
                        .navigationTitle("Vault")
                        .navigationBarTitleDisplayMode(.large)
                }
                .tag(IOSRootTab.vault)
                .tabItem {
                    Label(IOSRootTab.vault.title, systemImage: IOSRootTab.vault.systemImage)
                }

                NavigationStack {
                    HostConnectView(onOpenDesktop: {
                        selectedTab = .desktop
                    })
                    .navigationTitle("Hosts")
                    .navigationBarTitleDisplayMode(.large)
                }
                .tag(IOSRootTab.hosts)
                .tabItem {
                    Label(IOSRootTab.hosts.title, systemImage: IOSRootTab.hosts.systemImage)
                }
            }
            .tint(PebbleTheme.accent)

            if selectedTab == .vault {
                floatingAutofillButton
                    .padding(.trailing, 18)
                    .padding(.bottom, 74)
            }
        }
        .statusBarHidden(selectedTab == .desktop && isDesktopFullscreen)
    }

    private var floatingAutofillButton: some View {
        Button {
            showAutofillSheet = true
        } label: {
            HStack(spacing: 8) {
                Image(systemName: "lock.shield.fill")
                    .font(.system(size: 15, weight: .semibold))
                Text("Autofill")
                    .font(PebbleTheme.captionFont(.semibold))
            }
            .foregroundStyle(PebbleTheme.bgPrimary)
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
            .background(PebbleTheme.accent, in: Capsule())
            .shadow(color: .black.opacity(0.42), radius: 12, y: 6)
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Open Smart Autofill")
    }
    #endif

    // MARK: - macOS Layout

    #if os(macOS)
    private var macBody: some View {
        NavigationSplitView {
            List(selection: $selectedSidebar) {
                Section {
                    HStack(spacing: 10) {
                        PebbleMascotView(
                            size: 38,
                            mood: client.isConnected ? .connected : (client.connectionError != nil ? .error : .idle)
                        )
                        VStack(alignment: .leading, spacing: 2) {
                            Text("Pebble Desktop")
                                .font(PebbleTheme.headlineFont(.bold))
                                .foregroundStyle(PebbleTheme.textPrimary)
                            HStack(spacing: 5) {
                                Circle()
                                    .fill(client.isConnected ? PebbleTheme.success : PebbleTheme.textMuted)
                                    .frame(width: 7, height: 7)
                                Text(client.isConnected ? (client.hostInfo?.hostname ?? "Connected") : "Disconnected")
                                    .font(PebbleTheme.captionFont())
                                    .foregroundStyle(PebbleTheme.textSecondary)
                                    .lineLimit(1)
                            }
                        }
                    }
                    .padding(.vertical, 6)
                    .listRowInsets(EdgeInsets(top: 4, leading: 8, bottom: 4, trailing: 8))
                    .listRowBackground(Color.clear)
                }

                Section("Workspace") {
                    ForEach(MacSidebarItem.allCases) { item in
                        NavigationLink(value: item) {
                            Label(item.title, systemImage: item.systemImage)
                        }
                    }
                }

                if !client.displays.isEmpty {
                    Section("Displays") {
                        ForEach(client.displays) { display in
                            Button {
                                client.selectedDisplayID = display.id
                                selectedSidebar = .desktop
                                if client.isConnected {
                                    client.connect()
                                }
                            } label: {
                                HStack(spacing: 8) {
                                    Image(systemName: display.primary ? "display" : "rectangle.on.rectangle")
                                        .foregroundStyle(client.selectedDisplayID == display.id ? PebbleTheme.accent : PebbleTheme.textSecondary)
                                    VStack(alignment: .leading, spacing: 1) {
                                        Text(display.name)
                                            .font(PebbleTheme.bodyFont(.medium))
                                            .foregroundStyle(PebbleTheme.textPrimary)
                                            .lineLimit(1)
                                        Text("\(display.width)×\(display.height)")
                                            .font(PebbleTheme.monoFont(11))
                                            .foregroundStyle(PebbleTheme.textMuted)
                                    }
                                    Spacer()
                                    if client.selectedDisplayID == display.id {
                                        Image(systemName: "checkmark")
                                            .font(.caption.bold())
                                            .foregroundStyle(PebbleTheme.accent)
                                    }
                                }
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
            }
            .listStyle(.sidebar)
            .navigationSplitViewColumnWidth(min: 210, ideal: 240, max: 300)
        } detail: {
            Group {
                switch selectedSidebar ?? .desktop {
                case .desktop:
                    RemoteDesktopView(
                        isFullscreen: $isDesktopFullscreen,
                        onOpenAutofill: { showAutofillSheet = true }
                    )
                case .hosts:
                    HostConnectView(onOpenDesktop: {
                        selectedSidebar = .desktop
                    })
                case .vault:
                    VaultView(initialSegment: .credentials)
                case .audit:
                    VaultView(initialSegment: .audit)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(PebbleTheme.bgPrimary)
            .toolbar {
                ToolbarItemGroup(placement: .primaryAction) {
                    if client.isConnected {
                        HStack(spacing: 6) {
                            Circle()
                                .fill(PebbleTheme.success)
                                .frame(width: 7, height: 7)
                            Text("\(client.desktopSession.codecLabel) · \(String(format: "%.0f FPS", client.currentFPS))")
                                .font(PebbleTheme.monoFont(11, weight: .semibold))
                                .foregroundStyle(PebbleTheme.textSecondary)
                        }
                        .padding(.horizontal, 10)
                        .padding(.vertical, 4)
                        .background(PebbleTheme.surfaceCard, in: Capsule())
                        .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))

                        Button {
                            client.desktopSession.setAudioEnabled(!client.desktopSession.audioEnabled)
                        } label: {
                            Label(
                                client.desktopSession.audioEnabled ? "Mute Audio" : "Remote Audio",
                                systemImage: client.desktopSession.audioEnabled ? "speaker.wave.2.fill" : "speaker.slash"
                            )
                        }
                        .help("Toggle Remote Audio")

                        Button {
                            client.desktopSession.setCurtainEnabled(!client.desktopSession.curtainEnabled)
                        } label: {
                            Label(
                                "Privacy Curtain",
                                systemImage: client.desktopSession.curtainEnabled ? "eye.slash.fill" : "eye.slash"
                            )
                        }
                        .help("Toggle Privacy Curtain")

                        Button {
                            client.desktopSession.setViewOnly(!client.desktopSession.viewOnly)
                        } label: {
                            Label(
                                client.desktopSession.viewOnly ? "View Only" : "Interactive",
                                systemImage: client.desktopSession.viewOnly ? "lock.fill" : "hand.draw"
                            )
                        }
                        .help("Toggle View-Only Mode")

                        Button {
                            client.desktopSession.refreshStream()
                        } label: {
                            Label("Refresh Stream", systemImage: "arrow.clockwise")
                        }
                        .help("Refresh Stream Keyframe")
                    }

                    Button {
                        if client.isConnected {
                            client.disconnect()
                        } else {
                            client.connect()
                        }
                    } label: {
                        Label(
                            client.isConnected ? "Disconnect" : "Connect",
                            systemImage: client.isConnected ? "bolt.slash.fill" : "bolt.fill"
                        )
                    }

                    Button {
                        showAutofillSheet = true
                    } label: {
                        Label("Smart Autofill", systemImage: "lock.shield.fill")
                    }
                    .keyboardShortcut("l", modifiers: [.command, .shift])
                    .help("Smart Autofill (⌘⇧L)")
                }
            }
        }
    }
    #endif
}
