import PebbleDesktopKit
import SwiftUI

private enum RootDestination: String, CaseIterable, Hashable, Identifiable {
    case computers
    case vault
    case settings

    var id: String { rawValue }

    var title: String {
        switch self {
        case .computers: return "Computers"
        case .vault: return "Vault"
        case .settings: return "Settings"
        }
    }

    var systemImage: String {
        switch self {
        case .computers: return "display"
        case .vault: return "lock.shield"
        case .settings: return "gearshape"
        }
    }
}

struct RootView: View {
    @EnvironmentObject var client: RemoteClient
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass

    @State private var isSessionPresented = false
    @State private var sessionGeneration = 0
    @State private var isDesktopFullscreen = true
    @State private var showAutofillSheet = false
    @State private var showAddDeviceSheet = false
    @State private var addDeviceStartScan = false

    private var hasExplicitTabLaunchArg: Bool {
        let args = ProcessInfo.processInfo.arguments
        return args.contains("--tab-vault") || args.contains("--tab-settings")
    }

    private var shouldShowOnboardingGate: Bool {
        let args = ProcessInfo.processInfo.arguments
        if args.contains("--onboarding") { return true }
        return !client.hasConfiguredHost && !hasExplicitTabLaunchArg
    }

    @State private var selectedTab: RootDestination = {
        let args = ProcessInfo.processInfo.arguments
        if args.contains("--tab-vault") { return .vault }
        if args.contains("--tab-settings") { return .settings }
        return .computers
    }()

    @State private var sidebarSelection: RootDestination? = {
        let args = ProcessInfo.processInfo.arguments
        if args.contains("--tab-vault") { return .vault }
        if args.contains("--tab-settings") { return .settings }
        return .computers
    }()

    private var useWideSplitLayout: Bool {
        platformDefaultWideLayout || horizontalSizeClass == .regular
    }

    var body: some View {
        Group {
            if shouldShowOnboardingGate {
                PairingOnboardingView(isGate: true)
            } else if useWideSplitLayout {
                wideSplitLayout
            } else {
                compactTabLayout
            }
        }
        .tint(PebbleTheme.accent)
        .sheet(isPresented: $showAddDeviceSheet, onDismiss: {
            addDeviceStartScan = false
        }) {
            PairingOnboardingView(
                isGate: false,
                startScan: addDeviceStartScan,
                onConnected: {
                    showAddDeviceSheet = false
                }
            )
            .environmentObject(client)
            .pebblePresentationDragIndicatorVisible()
        }
        .pebbleSessionPresentation(
            isPresented: $isSessionPresented,
            onDismiss: {
                let gen = sessionGeneration
                Task { @MainActor in
                    guard sessionGeneration == gen, !isSessionPresented else { return }
                    if client.isConnected || client.connectionState == .connecting {
                        client.disconnect()
                    }
                }
            }
        ) {
            RemoteDesktopView(
                isFullscreen: $isDesktopFullscreen,
                onOpenAutofill: { showAutofillSheet = true },
                onExitSession: exitRemoteSession
            )
            .environmentObject(client)
            .sheet(isPresented: $showAutofillSheet) {
                AutofillSheetView()
                    .environmentObject(client)
                    .pebblePresentationDragIndicatorVisible()
            }
        }
        .onReceive(NotificationCenter.default.publisher(for: .pebbleOpenAutofill)) { _ in
            showAutofillSheet = true
        }
        .onReceive(NotificationCenter.default.publisher(for: .pebbleOpenSettings)) { _ in
            selectedTab = .settings
            sidebarSelection = .settings
        }
        .onReceive(NotificationCenter.default.publisher(for: .pebbleOpenAddComputer)) { _ in
            showAddDeviceSheet = true
        }
        .task {
            if ProcessInfo.processInfo.arguments.contains("--auto-connect") && client.hasConfiguredHost {
                openRemoteSession()
                client.connect()
            } else if client.hasConfiguredHost {
                async let info: Void = client.refreshInfo()
                async let vault: Void = client.refreshVault()
                async let audit: Void = client.refreshAudit()
                async let settings: Void = client.refreshSettings()
                _ = await (info, vault, audit, settings)
            }
        }
    }

    private func openRemoteSession() {
        sessionGeneration &+= 1
        isSessionPresented = true
    }

    private func exitRemoteSession() {
        let exitGen = sessionGeneration
        // 1. Update UI state at 0ms so fullScreenCover / overlay dismisses immediately without waiting on teardown.
        showAutofillSheet = false
        isSessionPresented = false
        // 2. Defer stream/audio/socket teardown to the next runloop tick so dismissal begins on the current frame.
        Task { @MainActor in
            guard sessionGeneration == exitGen, !isSessionPresented else { return }
            client.disconnect()
        }
    }

    // MARK: - Compact TabView (iPhone / Compact Width)

    private var compactTabLayout: some View {
        TabView(selection: $selectedTab) {
            NavigationStack {
                computersContent
            }
            .tag(RootDestination.computers)
            .tabItem {
                Label(RootDestination.computers.title, systemImage: RootDestination.computers.systemImage)
            }

            NavigationStack {
                VaultView(initialSegment: .credentials)
                    .navigationTitle("Vault")
                    .pebbleNavTitleDisplayMode(.large)
            }
            .tag(RootDestination.vault)
            .tabItem {
                Label(RootDestination.vault.title, systemImage: RootDestination.vault.systemImage)
            }

            NavigationStack {
                SettingsView()
                    .navigationTitle("Settings")
                    .pebbleNavTitleDisplayMode(.large)
            }
            .tag(RootDestination.settings)
            .tabItem {
                Label(RootDestination.settings.title, systemImage: RootDestination.settings.systemImage)
            }
        }
    }

    // MARK: - Wide NavigationSplitView (iPadOS Regular & macOS)

    private var wideSplitLayout: some View {
        NavigationSplitView {
            List(selection: $sidebarSelection) {
                Section {
                    HStack(spacing: 10) {
                        PebbleMascotView(
                            size: 32,
                            mood: client.isConnected ? .connected : (client.connectionError != nil ? .error : .idle)
                        )
                        .frame(width: 32, height: 32)
                        VStack(alignment: .leading, spacing: 2) {
                            Text("Pebble")
                                .font(AppFont.font(.cardTitle, weight: .bold, design: .rounded))
                            Text("Remote Desktop")
                                .font(AppFont.font(.caption))
                                .foregroundStyle(.secondary)
                        }
                    }
                    .padding(.vertical, 4)
                    .listRowBackground(Color.clear)
                }

                Section {
                    ForEach(RootDestination.allCases) { item in
                        NavigationLink(value: item) {
                            Label(item.title, systemImage: item.systemImage)
                        }
                    }
                }
            }
            .navigationTitle("Pebble")
            .navigationSplitViewColumnWidth(min: 200, ideal: 230, max: 280)
        } detail: {
            NavigationStack {
                switch sidebarSelection ?? .computers {
                case .computers:
                    computersContent
                case .vault:
                    VaultView(initialSegment: .credentials)
                        .navigationTitle("Vault")
                        .pebbleNavTitleDisplayMode(.large)
                case .settings:
                    SettingsView()
                        .navigationTitle("Settings")
                        .pebbleNavTitleDisplayMode(.large)
                }
            }
        }
    }

    private var computersContent: some View {
        HostConnectView(
            onOpenDesktop: {
                openRemoteSession()
            },
            onOpenAddDevice: {
                addDeviceStartScan = false
                showAddDeviceSheet = true
            },
            onRePairScan: {
                addDeviceStartScan = true
                showAddDeviceSheet = true
            },
            onOpenHostSettings: {
                selectedTab = .settings
                sidebarSelection = .settings
            }
        )
        .navigationTitle("Computers")
        .pebbleNavTitleDisplayMode(.large)
        .toolbar {
            ToolbarItem(placement: platformToolbarTrailingPlacement) {
                Button {
                    addDeviceStartScan = false
                    showAddDeviceSheet = true
                } label: {
                    Label("Add Computer", systemImage: "plus")
                }
                .accessibilityLabel("Add Computer")
            }
        }
    }
}
