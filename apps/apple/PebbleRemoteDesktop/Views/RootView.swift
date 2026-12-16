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

    var body: some View {
        Group {
            if shouldShowOnboardingGate {
                PairingOnboardingView(isGate: true)
            } else if horizontalSizeClass == .regular {
                iPadSidebarLayout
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
        }
        .fullScreenCover(isPresented: $isSessionPresented) {
            RemoteDesktopView(
                isFullscreen: $isDesktopFullscreen,
                onOpenAutofill: { showAutofillSheet = true },
                onExitSession: exitRemoteSession
            )
            .environmentObject(client)
            .statusBarHidden(true)
            .sheet(isPresented: $showAutofillSheet) {
                AutofillSheetView()
                    .environmentObject(client)
            }
        }
        .onReceive(NotificationCenter.default.publisher(for: .pebbleOpenAutofill)) { _ in
            showAutofillSheet = true
        }
        .task {
            if ProcessInfo.processInfo.arguments.contains("--auto-connect") && client.hasConfiguredHost {
                isSessionPresented = true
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

    private func exitRemoteSession() {
        client.disconnect()
        showAutofillSheet = false
        isSessionPresented = false
    }

    // MARK: - Compact iPhone TabView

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
                    .navigationBarTitleDisplayMode(.large)
            }
            .tag(RootDestination.vault)
            .tabItem {
                Label(RootDestination.vault.title, systemImage: RootDestination.vault.systemImage)
            }

            NavigationStack {
                SettingsView()
                    .navigationTitle("Settings")
                    .navigationBarTitleDisplayMode(.large)
            }
            .tag(RootDestination.settings)
            .tabItem {
                Label(RootDestination.settings.title, systemImage: RootDestination.settings.systemImage)
            }
        }
    }

    // MARK: - Regular iPadOS NavigationSplitView

    private var iPadSidebarLayout: some View {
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
                                .font(PebbleTheme.headlineFont(.bold))
                            Text("Remote Desktop")
                                .font(PebbleTheme.captionFont())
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
            .listStyle(.sidebar)
            .navigationTitle("Pebble")
        } detail: {
            NavigationStack {
                switch sidebarSelection ?? .computers {
                case .computers:
                    computersContent
                case .vault:
                    VaultView(initialSegment: .credentials)
                        .navigationTitle("Vault")
                        .navigationBarTitleDisplayMode(.large)
                case .settings:
                    SettingsView()
                        .navigationTitle("Settings")
                        .navigationBarTitleDisplayMode(.large)
                }
            }
        }
    }

    private var computersContent: some View {
        HostConnectView(
            onOpenDesktop: {
                isSessionPresented = true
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
        .navigationBarTitleDisplayMode(.large)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    addDeviceStartScan = false
                    showAddDeviceSheet = true
                } label: {
                    Image(systemName: "plus")
                        .font(.system(size: 15, weight: .semibold))
                }
                .accessibilityLabel("Add Computer")
            }
        }
    }
}
