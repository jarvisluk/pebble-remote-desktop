import SwiftUI
import PebbleDesktopKit

#if os(iOS)
private enum IOSRootTab: String, CaseIterable, Hashable {
    case computers
    case vault

    var title: String {
        switch self {
        case .computers: return "Computers"
        case .vault: return "Vault"
        }
    }

    var systemImage: String {
        switch self {
        case .computers: return "display"
        case .vault: return "lock.shield"
        }
    }
}
#endif

#if os(macOS)
private enum MacSidebarItem: String, CaseIterable, Hashable, Identifiable {
    case computers
    case vault
    case thisMac

    var id: String { rawValue }

    var title: String {
        switch self {
        case .computers: return "Computers"
        case .vault: return "Vault"
        case .thisMac: return "This Mac"
        }
    }

    var systemImage: String {
        switch self {
        case .computers: return "display"
        case .vault: return "lock.shield"
        case .thisMac: return "antenna.radiowaves.left.and.right"
        }
    }
}
#endif

struct RootView: View {
    @EnvironmentObject var client: RemoteClient
    @State private var isSessionPresented = false
    @State private var isDesktopFullscreen = true
    @State private var showAutofillSheet = false
    @State private var showAddDeviceSheet = false
    @State private var showHostSettingsSheet = false

    #if os(iOS)
    @State private var selectedTab: IOSRootTab = ProcessInfo.processInfo.arguments.contains("--tab-vault") ? .vault : .computers
    #endif

    #if os(macOS)
    @State private var selectedSidebar: MacSidebarItem? = .computers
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
        .sheet(isPresented: $showAddDeviceSheet) {
            AddDeviceSheetView(onConnected: {
                isSessionPresented = true
            })
            .environmentObject(client)
            #if os(macOS)
            .frame(minWidth: 460, minHeight: 520)
            #endif
        }
        .onReceive(NotificationCenter.default.publisher(for: .pebbleOpenAutofill)) { _ in
            showAutofillSheet = true
        }
        .task {
            if ProcessInfo.processInfo.arguments.contains("--auto-connect") {
                isSessionPresented = true
                client.connect()
            } else {
                async let info: Void = client.refreshInfo()
                async let vault: Void = client.refreshVault()
                async let audit: Void = client.refreshAudit()
                _ = await (info, vault, audit)
            }
        }
    }

    private func exitRemoteSession() {
        client.disconnect()
        showAutofillSheet = false
        isSessionPresented = false
    }

    // MARK: - iOS / iPadOS Plan A Layout (2 Tabs + Fullscreen L2 Session)

    #if os(iOS)
    private var iosBody: some View {
        TabView(selection: $selectedTab) {
            NavigationStack {
                HostConnectView(
                    onOpenDesktop: {
                        isSessionPresented = true
                    },
                    onOpenAddDevice: {
                        showAddDeviceSheet = true
                    },
                    onOpenHostSettings: {
                        showHostSettingsSheet = true
                    }
                )
                .navigationTitle("Computers")
                .navigationBarTitleDisplayMode(.large)
                .toolbar {
                    ToolbarItem(placement: .topBarLeading) {
                        PebbleMascotView(
                            size: 26,
                            mood: client.isConnected ? .connected : (client.connectionError != nil ? .error : .idle)
                        )
                        .frame(width: 26, height: 26)
                    }
                    ToolbarItemGroup(placement: .topBarTrailing) {
                        Button {
                            showAddDeviceSheet = true
                        } label: {
                            Image(systemName: "plus")
                                .font(.system(size: 15, weight: .semibold))
                        }
                        .accessibilityLabel("Add Computer")

                        Button {
                            showHostSettingsSheet = true
                        } label: {
                            Image(systemName: "gearshape")
                                .font(.system(size: 15, weight: .medium))
                        }
                        .accessibilityLabel("Host Settings")
                    }
                }
            }
            .tag(IOSRootTab.computers)
            .tabItem {
                Label(IOSRootTab.computers.title, systemImage: IOSRootTab.computers.systemImage)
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
        }
        .tint(PebbleTheme.accent)
        .sheet(isPresented: $showHostSettingsSheet) {
            NavigationStack {
                ThisMacHostView()
                    .environmentObject(client)
                    .navigationTitle("Host & Pairing")
                    .navigationBarTitleDisplayMode(.inline)
                    .toolbar {
                        ToolbarItem(placement: .cancellationAction) {
                            Button("Done") { showHostSettingsSheet = false }
                        }
                    }
            }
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
    }
    #endif

    // MARK: - macOS Plan A Layout (3-Item Sidebar + Full-Bleed L2 Session)

    #if os(macOS)
    private var macBody: some View {
        Group {
            if isSessionPresented {
                RemoteDesktopView(
                    isFullscreen: $isDesktopFullscreen,
                    onOpenAutofill: { showAutofillSheet = true },
                    onExitSession: exitRemoteSession
                )
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(PebbleTheme.bgPrimary)
            } else {
                NavigationSplitView {
                    List(selection: $selectedSidebar) {
                        Section {
                            HStack(spacing: 10) {
                                PebbleMascotView(
                                    size: 36,
                                    mood: client.isConnected ? .connected : (client.connectionError != nil ? .error : .idle)
                                )
                                VStack(alignment: .leading, spacing: 2) {
                                    Text("Pebble")
                                        .font(PebbleTheme.headlineFont(.bold))
                                        .foregroundStyle(PebbleTheme.textPrimary)
                                    Text("Remote Desktop")
                                        .font(PebbleTheme.captionFont())
                                        .foregroundStyle(PebbleTheme.textMuted)
                                }
                            }
                            .padding(.vertical, 6)
                            .listRowInsets(EdgeInsets(top: 4, leading: 8, bottom: 4, trailing: 8))
                            .listRowBackground(Color.clear)
                        }

                        Section {
                            ForEach(MacSidebarItem.allCases) { item in
                                NavigationLink(value: item) {
                                    Label(item.title, systemImage: item.systemImage)
                                }
                            }
                        }
                    }
                    .listStyle(.sidebar)
                    .navigationSplitViewColumnWidth(min: 200, ideal: 224, max: 260)
                } detail: {
                    Group {
                        switch selectedSidebar ?? .computers {
                        case .computers:
                            HostConnectView(
                                onOpenDesktop: { isSessionPresented = true },
                                onOpenAddDevice: { showAddDeviceSheet = true }
                            )
                        case .vault:
                            VaultView(initialSegment: .credentials)
                        case .thisMac:
                            ThisMacHostView()
                        }
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(PebbleTheme.bgPrimary)
                    .toolbar {
                        ToolbarItemGroup(placement: .primaryAction) {
                            if (selectedSidebar ?? .computers) == .computers {
                                Button {
                                    showAddDeviceSheet = true
                                } label: {
                                    Label("Add Computer", systemImage: "plus")
                                }
                                .help("Pair or add a remote computer")
                            }
                        }
                    }
                }
            }
        }
        .sheet(isPresented: $showAutofillSheet) {
            AutofillSheetView()
                .environmentObject(client)
                .frame(minWidth: 520, minHeight: 620)
        }
    }
    #endif
}
