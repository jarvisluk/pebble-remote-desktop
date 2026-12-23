import PebbleDesktopKit
import SwiftUI

private enum RootDestination: String, CaseIterable, Hashable, Identifiable {
    case computers
    case terminal
    case vault
    case settings

    var id: String { rawValue }

    var title: String {
        switch self {
        case .computers: return "Computers"
        case .terminal: return "Terminal"
        case .vault: return "Vault"
        case .settings: return "Settings"
        }
    }

    var systemImage: String {
        switch self {
        case .computers: return "display"
        case .terminal: return "terminal"
        case .vault: return "key.horizontal"
        case .settings: return "gearshape"
        }
    }
}

struct RootView: View {
    @EnvironmentObject var client: RemoteClient
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass
    @StateObject private var terminalStore = TerminalWorkspaceStore()

    @State private var isSessionPresented = false
    @State private var pendingDesktopWindowHostKey: String? = nil
    @State private var sessionGeneration = 0
    @State private var isDesktopFullscreen = true
    @State private var showAutofillSheet = false
    @State private var showAddDeviceSheet = false
    @State private var addDeviceStartScan = false
    @State private var showPairQRSheet = false
    @State private var resolvingJoinRequestID: String? = nil
    @State private var joinApprovalError: String? = nil
    @State private var joinRequestRemainingSeconds: Int = 90

    private var hasExplicitTabLaunchArg: Bool {
        let args = ProcessInfo.processInfo.arguments
        #if DEBUG
        if AppShowcaseFixtures.isActive { return true }
        #endif
        return args.contains("--tab-vault") || args.contains("--tab-settings")
    }

    private var shouldShowOnboardingGate: Bool {
        let args = ProcessInfo.processInfo.arguments
        #if DEBUG
        if let scene = AppShowcaseFixtures.currentScene {
            return scene == .onboarding
        }
        #endif
        if args.contains("--onboarding") { return true }
        return !client.hasConfiguredHost && !hasExplicitTabLaunchArg
    }

    @State private var selectedTab: RootDestination = {
        #if DEBUG
        if let scene = AppShowcaseFixtures.currentScene {
            switch scene {
            case .terminal: return .terminal
            case .vault: return .vault
            case .computers, .desktop, .onboarding: return .computers
            }
        }
        #endif
        let args = ProcessInfo.processInfo.arguments
        if args.contains("--tab-vault") { return .vault }
        if args.contains("--tab-settings") { return .settings }
        return .computers
    }()

    @State private var sidebarSelection: RootDestination = {
        #if DEBUG
        if let scene = AppShowcaseFixtures.currentScene {
            switch scene {
            case .terminal: return .terminal
            case .vault: return .vault
            case .computers, .desktop, .onboarding: return .computers
            }
        }
        #endif
        let args = ProcessInfo.processInfo.arguments
        if args.contains("--tab-vault") { return .vault }
        if args.contains("--tab-settings") { return .settings }
        return .computers
    }()

    private var useWideSplitLayout: Bool {
        platformDefaultWideLayout || horizontalSizeClass == .regular
    }

    private var activeHostDisplayName: String {
        if let host = client.hostInfo?.hostname, !host.isEmpty {
            let cleaned = PebbleHostNameCleaner.clean(host)
            return cleaned.isEmpty ? host : cleaned
        }
        if let saved = client.savedHosts.first(where: { $0.url.lowercased() == client.hostURLString.lowercased() }) {
            return saved.displayName
        }
        return "Not Connected"
    }

    var body: some View {
        Group {
            #if DEBUG
            if AppShowcaseFixtures.currentScene == .desktop {
                RemoteDesktopView(
                    isFullscreen: $isDesktopFullscreen,
                    onOpenAutofill: { showAutofillSheet = true },
                    onExitSession: exitRemoteSession
                )
                .environmentObject(client)
            } else if shouldShowOnboardingGate {
                PairingOnboardingView(isGate: true)
            } else if useWideSplitLayout {
                wideSplitLayout
            } else {
                compactTabLayout
            }
            #else
            if shouldShowOnboardingGate {
                PairingOnboardingView(isGate: true)
            } else if useWideSplitLayout {
                wideSplitLayout
            } else {
                compactTabLayout
            }
            #endif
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
        .sheet(isPresented: $showPairQRSheet) {
            NavigationStack {
                ScrollView {
                    PebbleQRCodeView()
                        .padding(16)
                }
                .background(PebbleTheme.bgPrimary)
                .navigationTitle("Pair Device")
                .pebbleNavTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("Done") {
                            showPairQRSheet = false
                        }
                    }
                }
            }
            .environmentObject(client)
            .frame(minWidth: 360, minHeight: 440)
            .pebblePresentationDragIndicatorVisible()
        }
        .sheet(
            item: Binding(
                get: { client.pendingHostJoinRequests.first },
                set: { _ in }
            )
        ) { request in
            hostPairingApprovalSheet(request)
                .interactiveDismissDisabled(resolvingJoinRequestID == request.id)
        }
        .pebbleRemoteDesktopWindowLauncher(
            requestHostKey: $pendingDesktopWindowHostKey,
            onFallbackOpen: {
                sessionGeneration &+= 1
                isSessionPresented = true
            }
        )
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
        .onReceive(NotificationCenter.default.publisher(for: .pebbleCheckForUpdates)) { _ in
            selectedTab = .settings
            sidebarSelection = .settings
            Task { @MainActor in
                async let clientCheck: Void = client.checkClientUpdate(silent: false)
                async let hostCheck: Void = client.checkForUpdates()
                _ = await (clientCheck, hostCheck)
            }
        }
        .onReceive(NotificationCenter.default.publisher(for: .pebbleOpenAddComputer)) { _ in
            showAddDeviceSheet = true
        }
        .onReceive(NotificationCenter.default.publisher(for: .pebbleLocalDaemonReady)) { _ in
            guard client.hasConfiguredHost, client.isLocalHostLoopback else { return }
            Task { @MainActor in
                async let info: Void = client.refreshInfo()
                async let peers: Void = client.refreshMeshPeers()
                async let vault: Void = client.refreshVault()
                async let audit: Void = client.refreshAudit()
                async let settings: Void = client.refreshSettings()
                _ = await (info, peers, vault, audit, settings)
                if !client.isConnected && client.connectionState == .disconnected {
                    await client.refreshMeshThumbnails()
                }
            }
        }
        .onAppear {
            #if DEBUG
            if AppShowcaseFixtures.isActive {
                AppShowcaseFixtures.applyIfNeeded(client: client, terminalStore: terminalStore)
            }
            #endif
        }
        .task {
            #if DEBUG
            if AppShowcaseFixtures.isActive {
                AppShowcaseFixtures.applyIfNeeded(client: client, terminalStore: terminalStore)
                return
            }
            #endif
            if ProcessInfo.processInfo.arguments.contains("--auto-connect") && client.hasConfiguredHost {
                openRemoteSession()
                client.connect()
            } else if client.hasConfiguredHost,
                      !(client.isLocalHostLoopback && platformIsLocalDaemonStarting()) {
                async let info: Void = client.refreshInfo()
                async let vault: Void = client.refreshVault()
                async let audit: Void = client.refreshAudit()
                async let settings: Void = client.refreshSettings()
                async let clientUpdate: Void = client.checkClientUpdateIfDue()
                _ = await (info, vault, audit, settings, clientUpdate)
            } else {
                await client.checkClientUpdateIfDue()
            }
        }
        .task(id: client.hostURLString) {
            #if DEBUG
            if AppShowcaseFixtures.isActive { return }
            #endif
            guard client.hasConfiguredHost, client.isLocalHostLoopback else { return }
            while !Task.isCancelled {
                await client.refreshPendingHostJoinRequests()
                try? await Task.sleep(nanoseconds: 2_000_000_000)
            }
        }
    }

    private var activeSessionHostKey: String {
        if let active = client.activeComputerName, !active.isEmpty {
            return DesktopWindowSizing.normalizeHostKey(active)
        }
        if let host = client.hostInfo?.hostname, !host.isEmpty {
            return DesktopWindowSizing.normalizeHostKey(host)
        }
        return DesktopWindowSizing.normalizeHostKey(URL(string: client.hostURLString)?.host ?? client.hostURLString)
    }

    private func openRemoteSession() {
        pendingDesktopWindowHostKey = activeSessionHostKey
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

    // MARK: - Native Host Pairing Approval Sheet (Mandatory Host Confirmation + OS Auth)

    private func hostPairingApprovalSheet(_ req: PendingHostJoinRequest) -> some View {
        VStack(spacing: 16) {
            PebbleMascotView(size: 56, mood: .idle)
                .frame(width: 56, height: 56)

            VStack(spacing: 4) {
                Text(req.direction == "pull" ? "Join Mesh Request" : "Pairing Request")
                    .font(AppFont.font(.title, weight: .bold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                Text(
                    req.direction == "pull" && !req.targetMeshName.isEmpty
                        ? "\"\(req.deviceName)\" wants to add this computer to \"\(req.targetMeshName)\"."
                        : "\"\(req.deviceName)\" wants to join your Pebble Mesh."
                )
                    .font(AppFont.font(.secondary))
                    .foregroundStyle(PebbleTheme.textSecondary)
                    .multilineTextAlignment(.center)
            }

            VStack(spacing: 4) {
                Text("Verification Code")
                    .font(AppFont.font(.caption))
                    .foregroundStyle(PebbleTheme.textMuted)
                Text(req.formattedSASCode)
                    .font(.title.weight(.bold).monospaced())
                    .tracking(4)
                    .foregroundStyle(PebbleTheme.textPrimary)
                if joinRequestRemainingSeconds > 0 {
                    let timeText = joinRequestRemainingSeconds >= 60
                        ? String(format: "%d:%02d", joinRequestRemainingSeconds / 60, joinRequestRemainingSeconds % 60)
                        : "\(joinRequestRemainingSeconds)s"
                    Text("Expires in \(timeText)")
                        .font(AppFont.font(.caption, weight: joinRequestRemainingSeconds <= 15 ? .semibold : .regular))
                        .monospacedDigit()
                        .foregroundStyle(joinRequestRemainingSeconds <= 15 ? PebbleTheme.danger : PebbleTheme.textMuted)
                }
            }
            .frame(maxWidth: .infinity)
            .padding(.vertical, 14)
            .background(PebbleTheme.surfaceElevated, in: RoundedRectangle(cornerRadius: 14, style: .continuous))

            if let joinApprovalError, !joinApprovalError.isEmpty {
                Text(joinApprovalError)
                    .font(AppFont.font(.caption))
                    .foregroundStyle(PebbleTheme.danger)
                    .multilineTextAlignment(.center)
            }

            HStack(spacing: 10) {
                Button("Reject") {
                    resolvingJoinRequestID = req.id
                    joinApprovalError = nil
                    Task {
                        do {
                            try await client.rejectHostJoinRequest(req.id)
                        } catch {
                            joinApprovalError = error.localizedDescription
                        }
                        resolvingJoinRequestID = nil
                    }
                }
                .buttonStyle(.bordered)
                .controlSize(platformControlSize)
                .disabled(resolvingJoinRequestID != nil)

                Button {
                    resolvingJoinRequestID = req.id
                    joinApprovalError = nil
                    Task {
                        do {
                            try await client.approveHostJoinRequest(req.id)
                        } catch {
                            joinApprovalError = error.localizedDescription
                        }
                        resolvingJoinRequestID = nil
                    }
                } label: {
                    Text(resolvingJoinRequestID == req.id ? "Approving…" : "Approve")
                }
                .buttonStyle(.borderedProminent)
                .tint(PebbleTheme.accent)
                .pebbleProminentForeground(disabled: resolvingJoinRequestID != nil)
                .controlSize(platformControlSize)
                .disabled(resolvingJoinRequestID != nil)
            }
        }
        .padding(24)
        .frame(minWidth: 340, maxWidth: 400)
        .background(PebbleTheme.bgPrimary)
        .task(id: "\(req.id)|\(req.expiresAt)") {
            joinApprovalError = nil
            let deadline = PebbleMeshDateParser.parse(req.expiresAt)
                ?? PebbleMeshDateParser.parse(req.createdAt)?.addingTimeInterval(90)
                ?? Date().addingTimeInterval(90)
            while !Task.isCancelled {
                let rem = Int(ceil(deadline.timeIntervalSinceNow))
                joinRequestRemainingSeconds = max(0, rem)
                if rem <= 0 {
                    if resolvingJoinRequestID == nil {
                        client.expireHostJoinRequest(req.id)
                        break
                    }
                }
                try? await Task.sleep(nanoseconds: 1_000_000_000)
            }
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
                TerminalWorkspaceView(store: terminalStore)
                    .navigationTitle("Terminal")
                    .pebbleNavTitleDisplayMode(.inline)
            }
            .tag(RootDestination.terminal)
            .tabItem {
                Label(RootDestination.terminal.title, systemImage: RootDestination.terminal.systemImage)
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

    // MARK: - Wide NavigationSplitView (Pebble Monochrome Sidebar for macOS & iPadOS)

    private var visibleComputersCount: Int {
        HostConnectView.buildTileItems(
            hostURLString: client.hostURLString,
            hostInfo: client.hostInfo,
            isConnected: client.isConnected,
            meshPeers: client.meshPeers,
            reachableHostURLs: client.reachableHostURLs,
            excludeLocalHostSelf: platformHasLocalHostDaemon && client.isLocalHostLoopback
        ).count
    }

    private var wideSplitLayout: some View {
        NavigationSplitView {
            VStack(spacing: 0) {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 4) {
                        sidebarNavButton(.computers, badgeCount: visibleComputersCount)
                        sidebarNavButton(.terminal, badgeCount: terminalStore.tabs.count)
                        sidebarNavButton(.vault, badgeCount: client.vaultItems.count)
                    }
                    .padding(.horizontal, 12)
                    .padding(.top, 8)
                    .padding(.bottom, 12)
                }

                Rectangle()
                    .fill(PebbleTheme.borderSubtle)
                    .frame(height: 0.5)
                    .padding(.horizontal, 12)

                sidebarFooterBar
            }
            .background(PebbleTheme.bgSecondary.ignoresSafeArea())
            .navigationTitle("")
            .navigationSplitViewColumnWidth(min: 220, ideal: 252, max: 300)
        } detail: {
            NavigationStack {
                switch sidebarSelection {
                case .computers:
                    computersContent
                case .terminal:
                    TerminalWorkspaceView(store: terminalStore)
                        .navigationTitle("Terminal")
                        .pebbleNavTitleDisplayMode(.inline)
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
        .padding(.top, platformSplitViewTopClearance)
        .background(PebbleTheme.bgPrimary.ignoresSafeArea())
    }

    private func sidebarNavButton(_ destination: RootDestination, badgeCount: Int = 0) -> some View {
        let active = sidebarSelection == destination
        return Button {
            sidebarSelection = destination
        } label: {
            HStack(spacing: 10) {
                Image(systemName: destination.systemImage)
                    .font(AppFont.font(.body, weight: active ? .semibold : .regular))
                    .foregroundStyle(active ? PebbleTheme.textPrimary : PebbleTheme.textSecondary)
                    .frame(width: 18, alignment: .center)

                Text(destination.title)
                    .font(AppFont.font(.body, weight: active ? .semibold : .regular))
                    .foregroundStyle(active ? PebbleTheme.textPrimary : PebbleTheme.textSecondary)
                    .lineLimit(1)

                Spacer(minLength: 4)

                if badgeCount > 0 {
                    Text("\(badgeCount)")
                        .font(AppFont.font(.caption, weight: .medium))
                        .foregroundStyle(PebbleTheme.textMuted)
                        .monospacedDigit()
                }
            }
            .padding(.vertical, 8)
            .padding(.horizontal, 12)
            .frame(maxWidth: .infinity, minHeight: platformMinHitTarget, alignment: .leading)
            .contentShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
        }
        .buttonStyle(PebbleListRowButtonStyle(selected: active, cornerRadius: 12))
        .accessibilityAddTraits(active ? .isSelected : [])
    }

    private var sidebarFooterBar: some View {
        HStack(spacing: 8) {
            HStack(spacing: 6) {
                Circle()
                    .fill(
                        client.isUnauthorized
                            ? PebbleTheme.warning
                            : (client.hostInfo != nil || client.isConnected ? PebbleTheme.success : PebbleTheme.textMuted)
                    )
                    .frame(width: 7, height: 7)
                Text(activeHostDisplayName)
                    .font(AppFont.font(.secondary, weight: .medium))
                    .foregroundStyle(PebbleTheme.textSecondary)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .layoutPriority(1)
            }
            .padding(.leading, 6)
            .help(activeHostDisplayName)

            Spacer(minLength: 4)

            let settingsActive = sidebarSelection == .settings
            Button {
                sidebarSelection = .settings
            } label: {
                Image(systemName: settingsActive ? "gearshape.fill" : "gearshape")
                    .font(AppFont.font(.body, weight: settingsActive ? .semibold : .regular))
                    .foregroundStyle(settingsActive ? PebbleTheme.textPrimary : PebbleTheme.textSecondary)
                    .frame(width: max(28, platformMinHitTarget), height: max(28, platformMinHitTarget))
                    .contentShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
            }
            .buttonStyle(PebbleListRowButtonStyle(selected: settingsActive, cornerRadius: 8, fullWidth: false))
            .accessibilityLabel("Settings")
            .help("Settings")
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
    }

    private var computersContent: some View {
        HostConnectView(
            onOpenDesktop: {
                openRemoteSession()
            },
            onOpenTerminal: { target, label in
                selectedTab = .terminal
                sidebarSelection = .terminal
                Task {
                    await terminalStore.openNewTab(
                        client: client,
                        targetOverride: target,
                        targetNameOverride: label
                    )
                }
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
            ToolbarItemGroup(placement: platformToolbarTrailingPlacement) {
                if client.hasConfiguredHost {
                    Button {
                        showPairQRSheet = true
                    } label: {
                        Label("Pair QR", systemImage: "qrcode")
                    }
                    .accessibilityLabel("Show Pairing QR Code")
                    .help("Show Pairing QR Code")
                }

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
