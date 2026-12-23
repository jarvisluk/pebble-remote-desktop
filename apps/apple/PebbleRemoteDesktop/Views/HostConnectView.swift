import PebbleDesktopKit
import SwiftUI

// MARK: - Plan A: L1 Computers Home (Clean 16:9 Screen Tile Wall)

struct ComputerTileItem: Identifiable, Hashable {
    let id: String
    let peerID: String
    let desktopTarget: String?
    let title: String
    let url: String
    let iconName: String
    let osBadgeLabel: String
    let rawOS: String
    let isCurrentConfigured: Bool
    let isOnline: Bool
    let isDesktopReachable: Bool
    let isMeshPeer: Bool
}

struct HostConnectView: View {
    @EnvironmentObject var client: RemoteClient
    var onOpenDesktop: (() -> Void)? = nil
    var onOpenTerminal: ((String, String) -> Void)? = nil
    var onOpenAddDevice: (() -> Void)? = nil
    var onRePairScan: (() -> Void)? = nil
    var onOpenHostSettings: (() -> Void)? = nil

    @State private var stageActors: [PebbleStageActor] = []
    @State private var tileStatusBanner: String? = nil
    @State private var probingTileID: String? = nil
    @State private var decodedThumbnails: [String: Image] = [:]
    @State private var decodedThumbnailData: [String: Data] = [:]
    @State private var startedPermissionsMonitor: Bool = false
    @State private var showGuestAssistSheet: Bool = false

    private var isLocalHostSelf: Bool {
        platformHasLocalHostDaemon && client.isLocalHostLoopback
    }

    private var tileItems: [ComputerTileItem] {
        Self.buildTileItems(
            hostURLString: client.hostURLString,
            hostInfo: client.hostInfo,
            isConnected: client.isConnected,
            meshPeers: client.meshPeers,
            reachableHostURLs: client.reachableHostURLs,
            excludeLocalHostSelf: isLocalHostSelf
        )
    }

    static func buildTileItems(
        hostURLString: String,
        hostInfo: HostInfo?,
        isConnected: Bool,
        meshPeers: [MeshPeer],
        reachableHostURLs: Set<String>,
        excludeLocalHostSelf: Bool
    ) -> [ComputerTileItem] {
        // L1 Computers Home shows your remote configured host (when not the local machine itself)
        // plus all paired/synced remote Pebble Mesh computers.
        // Raw Bonjour LAN broadcasts (which include many _pebble._tcp bot-hub instances)
        // stay cleanly inside the "+" Add Computer sheet with deduplication.
        let configuredURL = RemoteClient.normalizeBaseURL(hostURLString)
        guard !configuredURL.isEmpty else {
            return []
        }
        let configuredURLKey = configuredURL.lowercased()
        let activeNodeIDKey = hostInfo?.nodeId.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""

        let matchingSelfPeer = meshPeers.first { peer in
            if peer.isSelf == true {
                return true
            }
            if let rawHost = peer.hostUrl?.trimmingCharacters(in: .whitespacesAndNewlines),
               !rawHost.isEmpty,
               RemoteClient.normalizeBaseURL(rawHost).lowercased() == configuredURLKey {
                return true
            }
            if !activeNodeIDKey.isEmpty {
                let idMatch = peer.id.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == activeNodeIDKey
                let peerIDMatch = peer.peerId.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == activeNodeIDKey
                if idMatch || peerIDMatch {
                    return true
                }
            }
            return false
        }

        var items: [ComputerTileItem] = []

        if !excludeLocalHostSelf {
            let configuredName: String = {
                if let raw = hostInfo?.hostname, !raw.isEmpty {
                    let cleaned = PebbleHostNameCleaner.clean(raw)
                    return cleaned.isEmpty ? raw : cleaned
                }
                if let selfPeer = matchingSelfPeer {
                    return selfPeer.cleanDisplayName
                }
                if let host = URL(string: configuredURL)?.host, !host.isEmpty {
                    let cleaned = PebbleHostNameCleaner.clean(host)
                    return cleaned.isEmpty ? host : cleaned
                }
                return "Remote Computer"
            }()

            let configuredOS: String = {
                if let os = hostInfo?.os, !os.isEmpty {
                    return os
                }
                if let peerOS = matchingSelfPeer?.os, !peerOS.isEmpty {
                    return peerOS
                }
                return ""
            }()
            let configuredPlatformHelper = MeshPeer(os: configuredOS)
            let configuredReachable = hostInfo != nil || isConnected
            let configuredOnline = configuredReachable || (matchingSelfPeer?.online ?? false)

            let configuredPeerID = (matchingSelfPeer?.id.isEmpty == false) ? matchingSelfPeer!.id : "local"
            items.append(
                ComputerTileItem(
                    id: "configured-\(configuredURLKey)",
                    peerID: configuredPeerID,
                    desktopTarget: "local",
                    title: configuredName,
                    url: configuredURL,
                    iconName: configuredPlatformHelper.iconName,
                    osBadgeLabel: configuredPlatformHelper.osBadgeLabel,
                    rawOS: configuredOS,
                    isCurrentConfigured: true,
                    isOnline: configuredOnline,
                    isDesktopReachable: configuredReachable,
                    isMeshPeer: matchingSelfPeer != nil
                )
            )
        }

        var seenURLs: Set<String> = [configuredURLKey]
        var seenIDs: Set<String> = []
        if !activeNodeIDKey.isEmpty {
            seenIDs.insert(activeNodeIDKey)
        }
        if let selfPeer = matchingSelfPeer {
            let idKey = selfPeer.id.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            let peerIDKey = selfPeer.peerId.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            if !idKey.isEmpty { seenIDs.insert(idKey) }
            if !peerIDKey.isEmpty { seenIDs.insert(peerIDKey) }
            if let rawHost = selfPeer.hostUrl?.trimmingCharacters(in: .whitespacesAndNewlines), !rawHost.isEmpty {
                seenURLs.insert(RemoteClient.normalizeBaseURL(rawHost).lowercased())
            }
        }

        for peer in meshPeers {
            if peer.isSelf == true {
                continue
            }
            let rawDesktopTarget = peer.desktopTarget?.trimmingCharacters(in: .whitespacesAndNewlines)
            if excludeLocalHostSelf && rawDesktopTarget?.lowercased() == "local" {
                continue
            }
            let idKey = peer.id.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            let peerIDKey = peer.peerId.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            let normalizedPeerURL: String = {
                guard let raw = peer.hostUrl?.trimmingCharacters(in: .whitespacesAndNewlines), !raw.isEmpty else {
                    return ""
                }
                return RemoteClient.normalizeBaseURL(raw)
            }()
            let peerURLKey = normalizedPeerURL.lowercased()
            if excludeLocalHostSelf && !normalizedPeerURL.isEmpty && RemoteClient.isLoopbackURLString(normalizedPeerURL) {
                continue
            }

            if (!idKey.isEmpty && seenIDs.contains(idKey))
                || (!peerIDKey.isEmpty && seenIDs.contains(peerIDKey))
                || (!peerURLKey.isEmpty && seenURLs.contains(peerURLKey)) {
                continue
            }

            if !idKey.isEmpty { seenIDs.insert(idKey) }
            if !peerIDKey.isEmpty { seenIDs.insert(peerIDKey) }
            if !peerURLKey.isEmpty { seenURLs.insert(peerURLKey) }

            let desktopReachable = !peerURLKey.isEmpty && reachableHostURLs.contains(peerURLKey)
            let isOnline = (peer.online ?? false) || desktopReachable

            items.append(
                ComputerTileItem(
                    id: "mesh-\(peer.id)",
                    peerID: peer.id,
                    desktopTarget: (rawDesktopTarget?.isEmpty == false) ? rawDesktopTarget : nil,
                    title: peer.cleanDisplayName,
                    url: normalizedPeerURL,
                    iconName: peer.iconName,
                    osBadgeLabel: peer.osBadgeLabel,
                    rawOS: peer.os,
                    isCurrentConfigured: false,
                    isOnline: isOnline,
                    isDesktopReachable: desktopReachable,
                    isMeshPeer: true
                )
            )
        }

        return items
    }

    private var gridColumns: [GridItem] {
        [GridItem(.adaptive(minimum: 320), spacing: 14)]
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                HStack(spacing: 10) {
                    Spacer()
                    Button {
                        showGuestAssistSheet = true
                    } label: {
                        Label(PebbleI18n.t("guest_title"), systemImage: "shield.checkmark")
                            .font(PebbleTheme.captionFont(.semibold))
                    }
                    .buttonStyle(.bordered)
                    .controlSize(platformControlSize)
                    .accessibilityIdentifier("guest-assist-entry-button")
                }

                if client.isUnauthorized {
                    unauthorizedBanner
                }

                if client.showClientUpdateBanner, let info = client.clientUpdateInfo {
                    clientUpdateBanner(version: info.latestVersion)
                }

                if let status = client.pairingStatusMessage, !status.isEmpty {
                    pairingSuccessBanner(status)
                }

                if let banner = tileStatusBanner, !banner.isEmpty {
                    hostStatusBanner(banner)
                }

                if let info = client.hostInfo, info.isLegacyOrProtocolDegraded {
                    let detail = info.version.isEmpty
                        ? PebbleI18n.t("compat_banner_legacy_host", fallback: "Connected to an older host. Some newer features may be unavailable until the host is updated.")
                        : "\(PebbleI18n.t("compat_banner_title", fallback: "Compatibility Mode")) (v\(info.version) · proto \(max(info.protocolVersion, 1))): \(PebbleI18n.t("compat_banner_version_diff", fallback: "Host version or protocol differs from this app. Paired normally; update the older side for full features."))"
                    hostStatusBanner(detail)
                }

                if shouldShowLocalPermissionsBanner {
                    localPermissionsBanner
                }

                if tileItems.isEmpty {
                    if isLocalHostSelf {
                        if client.isUnauthorized || client.meshPeersSyncError != nil {
                            meshSyncFailedEmptyState
                        } else {
                            noRemoteComputersEmptyState
                        }
                    } else {
                        PairingOnboardingView(isGate: true)
                    }
                } else {
                    LazyVGrid(columns: gridColumns, spacing: 14) {
                        ForEach(tileItems) { item in
                            computerScreenTile(item)
                        }
                    }
                }
            }
            .padding(16)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .background(PebbleTheme.bgPrimary.ignoresSafeArea())
        .overlay(alignment: .bottom) {
            GuestSecurityBarView()
                .environmentObject(client)
                .padding(.horizontal, 16)
                .padding(.bottom, 12)
        }
        .sheet(isPresented: $showGuestAssistSheet) {
            GuestAssistSheetView { _ in
                if let onOpenDesktop {
                    onOpenDesktop()
                }
            }
            .environmentObject(client)
        }
        .refreshable {
            await client.refreshInfo()
            await client.refreshMeshPeers()
            await client.refreshMeshThumbnails()
        }
        .onAppear {
            #if DEBUG
            if AppShowcaseFixtures.isActive {
                for (key, data) in client.peerThumbnails {
                    if decodedThumbnails[key] == nil, let img = decodePlatformImage(from: data) {
                        decodedThumbnails[key] = img
                        decodedThumbnailData[key] = data
                    }
                }
                return
            }
            #endif
            client.lanBrowser.start()
        }
        .onDisappear {
            client.lanBrowser.stop()
            if startedPermissionsMonitor {
                client.permissionsCoordinator.stopLiveMonitor()
                startedPermissionsMonitor = false
            }
        }
        .task(id: offlineTileIDs) {
            await runPebbleStageLoop(offlineIDs: offlineTileIDs)
        }
        .task(id: client.peerThumbnails) {
            let rawSnapshots = client.peerThumbnails
            let existingRaw = decodedThumbnailData
            let changed = rawSnapshots.filter { existingRaw[$0.key] != $0.value }
            guard !changed.isEmpty else { return }
            let newlyDecoded: [String: Image] = await Task.detached(priority: .userInitiated) {
                var result: [String: Image] = [:]
                for (key, data) in changed {
                    if let img = decodePlatformImage(from: data) {
                        result[key] = img
                    }
                }
                return result
            }.value
            guard !Task.isCancelled else { return }
            for (key, img) in newlyDecoded {
                decodedThumbnails[key] = img
                decodedThumbnailData[key] = changed[key]
            }
        }
        .task {
            #if DEBUG
            if AppShowcaseFixtures.isActive { return }
            #endif
            if !(client.isLocalHostLoopback && platformIsLocalDaemonStarting()) {
                await client.refreshInfo()
                await client.refreshMeshPeers()
                if !client.isConnected && client.connectionState == .disconnected {
                    await client.refreshMeshThumbnails()
                }
            }

            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 10_000_000_000)
                guard !Task.isCancelled else { break }
                guard !client.isConnected && client.connectionState == .disconnected else { continue }
                if client.hostInfo == nil || client.isUnauthorized {
                    await client.refreshInfo()
                }
                await client.refreshMeshPeers()
                await client.refreshMeshThumbnails()
            }
        }
    }

    private var meshSyncFailedEmptyState: some View {
        ContentUnavailableView {
            Label(
                client.isUnauthorized ? "Reconnect to Load Computers" : "Unable to Sync Computers",
                systemImage: "exclamationmark.triangle"
            )
        } description: {
            Text(
                client.isUnauthorized
                    ? "Reconnect your local Pebble host to refresh your paired computers."
                    : (client.meshPeersSyncError ?? "Could not fetch paired computers from your local Pebble host.")
            )
        } actions: {
            Button {
                Task {
                    if client.isUnauthorized {
                        await client.reconnectLocalHost()
                    } else {
                        await client.refreshMeshPeers()
                    }
                }
            } label: {
                Label(
                    client.isUnauthorized ? "Reconnect Local Host" : "Retry",
                    systemImage: "arrow.clockwise"
                )
                .foregroundStyle(PebbleTheme.onAccent)
            }
            .buttonStyle(.borderedProminent)
            .controlSize(platformControlSize)
            .tint(PebbleTheme.accent)
        }
        .frame(maxWidth: .infinity, minHeight: 320)
    }

    private var noRemoteComputersEmptyState: some View {
        ContentUnavailableView {
            Label("No Remote Computers Yet", systemImage: "desktopcomputer")
        } description: {
            Text("Pair another computer with your Pebble Mesh to view and control it from here.")
        } actions: {
            if let onOpenAddDevice {
                Button {
                    onOpenAddDevice()
                } label: {
                    Label("Add Computer", systemImage: "plus")
                        .foregroundStyle(PebbleTheme.onAccent)
                }
                .buttonStyle(.borderedProminent)
                .controlSize(platformControlSize)
                .tint(PebbleTheme.accent)
            }
        }
        .frame(maxWidth: .infinity, minHeight: 320)
    }

    private var shouldShowLocalPermissionsBanner: Bool {
        guard platformHasLocalHostDaemon,
              client.isLocalHostLoopback,
              let info = client.hostInfo,
              info.isMacOSHost else {
            return false
        }
        if !client.permissionsCoordinator.items.isEmpty {
            return client.permissionsCoordinator.hasMissingCorePermissions
        }
        if info.permissions.unknown {
            return false
        }
        return !info.permissions.screenRecording || !info.permissions.accessibility
    }

    private var localPermissionsBanner: some View {
        let coord = client.permissionsCoordinator
        return VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Image(systemName: "hand.raised.fill")
                    .foregroundStyle(PebbleTheme.warning)
                    .accessibilityHidden(true)
                Text("Remote Desktop Permissions Needed")
                    .font(PebbleTheme.headlineFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                Spacer()
            }
            Text("Enable Screen Recording and Accessibility so remote devices can view and control this Mac.")
                .font(PebbleTheme.captionFont())
                .foregroundStyle(.secondary)
            PebbleFlowLayout(spacing: 8) {
                Button(coord.guidedAutoChain ? "Authorizing…" : "Enable Permissions") {
                    Task {
                        startedPermissionsMonitor = true
                        coord.startLiveMonitor()
                        await coord.startGuidedAuth()
                    }
                }
                .buttonStyle(.borderedProminent)
                .tint(PebbleTheme.accent)
                .pebbleProminentForeground(disabled: coord.requesting)
                .controlSize(platformControlSize)
                .disabled(coord.requesting)

                if let onOpenHostSettings {
                    Button("Manage in Settings") {
                        onOpenHostSettings()
                    }
                    .buttonStyle(.bordered)
                    .controlSize(platformControlSize)
                }
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .stroke(PebbleTheme.warning.opacity(0.35), lineWidth: 1)
        )
    }

    private func clientUpdateBanner(version: String) -> some View {
        let verLabel = version.hasPrefix("v") ? version : "v\(version)"
        return HStack(spacing: 12) {
            Image(systemName: "arrow.down.circle.fill")
                .foregroundStyle(PebbleTheme.accent)
            VStack(alignment: .leading, spacing: 2) {
                Text(PebbleI18n.t("updateAvailableTag", fallback: "Update available: \(verLabel)"))
                    .font(PebbleTheme.headlineFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                Text("Pebble Desktop \(verLabel) is available.")
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(.secondary)
            }
            Spacer(minLength: 8)
            Button(PebbleI18n.t(platformClientUpdateButtonKey, fallback: "Update")) {
                openPlatformExternalURL(platformClientUpdateURL)
            }
            .buttonStyle(.borderedProminent)
            .tint(PebbleTheme.accent)
            .pebbleProminentForeground()
            .controlSize(platformControlSize)
            Button {
                client.dismissClientUpdateBanner()
            } label: {
                Image(systemName: "xmark")
                    .font(AppFont.font(.caption, weight: .semibold))
                    .foregroundStyle(.secondary)
                    .frame(minWidth: platformMinHitTarget, minHeight: platformMinHitTarget)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.borderless)
            .accessibilityLabel("Dismiss update notification")
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
    }

    private var unauthorizedBanner: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Image(systemName: "exclamationmark.shield.fill")
                    .foregroundStyle(PebbleTheme.warning)
                Text("Session Expired or Unauthorized")
                    .font(PebbleTheme.headlineFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                Spacer()
            }
            if client.isLocalHostLoopback {
                Text("The local Pebble host restarted or its session token changed. Reconnect to refresh your local session.")
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(.secondary)
                Button {
                    Task {
                        await client.reconnectLocalHost()
                    }
                } label: {
                    Label("Reconnect Local Host", systemImage: "arrow.clockwise")
                        .foregroundStyle(PebbleTheme.onAccent)
                }
                .buttonStyle(.borderedProminent)
                .controlSize(platformControlSize)
                .tint(PebbleTheme.accent)
            } else if platformSupportsQRScanner {
                Text("Your saved host list is intact, but this device needs a fresh pairing token. Scan your computer's QR code to reconnect.")
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(.secondary)
                Button {
                    if let onRePairScan {
                        onRePairScan()
                    } else {
                        onOpenAddDevice?()
                    }
                } label: {
                    Label("Scan QR to Re-Pair", systemImage: "qrcode.viewfinder")
                        .foregroundStyle(PebbleTheme.onAccent)
                }
                .buttonStyle(.borderedProminent)
                .controlSize(platformControlSize)
                .tint(PebbleTheme.accent)
            } else {
                Text("Your saved host list is intact, but this device needs a fresh pairing token. Re-pair with your computer on your local network to reconnect.")
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(.secondary)
                Button {
                    onOpenAddDevice?()
                } label: {
                    Label("Re-Pair Device", systemImage: "link.badge.plus")
                        .foregroundStyle(PebbleTheme.onAccent)
                }
                .buttonStyle(.borderedProminent)
                .controlSize(platformControlSize)
                .tint(PebbleTheme.accent)
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(PebbleTheme.warning.opacity(0.12), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .stroke(PebbleTheme.warning.opacity(0.35), lineWidth: 1)
        )
    }

    private var offlineTileIDs: [String] {
        tileItems.filter { !$0.isOnline }.map(\.id)
    }

    // MARK: - Clean 16:9 Screen Tile (Pebble StageDesktopGridView Style)

    private func handleTileTap(_ item: ComputerTileItem) {
        if item.isCurrentConfigured {
            tileStatusBanner = nil
            if client.activeDesktopTarget != nil || !client.isConnected {
                client.selectDesktopTarget(target: nil, name: item.title, os: item.rawOS)
            }
            onOpenDesktop?()
            return
        }

        if let target = item.desktopTarget?.trimmingCharacters(in: .whitespacesAndNewlines),
           !target.isEmpty {
            if item.isOnline {
                tileStatusBanner = nil
                client.selectDesktopTarget(target: target, name: item.title, os: item.rawOS)
                onOpenDesktop?()
            } else {
                tileStatusBanner = "\(item.title) is currently offline on Pebble Mesh. Wake \(item.title) to connect."
            }
            return
        }

        // Direct hostURL fallback for non-Pebble standalone peers without a Mesh desktopTarget.
        guard !item.url.isEmpty else {
            tileStatusBanner = "\(item.title) is on Pebble Mesh, but has no remote desktop target or address yet."
            return
        }

        // If already known reachable, open immediately at 0ms without re-probing.
        if item.isDesktopReachable {
            tileStatusBanner = nil
            if RemoteClient.normalizeBaseURL(client.hostURLString).lowercased() != item.url.lowercased() {
                client.setHostURL(item.url, displayName: item.title)
            }
            client.connect()
            onOpenDesktop?()
            return
        }

        guard probingTileID == nil else { return }
        probingTileID = item.id
        tileStatusBanner = nil

        Task {
            let reachable = await client.probeRemoteDesktopHost(urlString: item.url, timeout: 1.5)
            probingTileID = nil
            if reachable {
                if RemoteClient.normalizeBaseURL(client.hostURLString).lowercased() != item.url.lowercased() {
                    client.setHostURL(item.url, displayName: item.title)
                }
                client.connect()
                onOpenDesktop?()
            } else {
                let port = URL(string: item.url)?.port ?? 7890
                if item.isOnline {
                    tileStatusBanner = "\(item.title) is online, but Pebble Remote Desktop isn't reachable on port \(port) yet."
                } else {
                    tileStatusBanner = "\(item.title) is currently offline. Wake \(item.title) and start Pebble Remote Desktop to connect."
                }
            }
        }
    }

    private func cachedThumbnailImage(for item: ComputerTileItem) -> Image? {
        if let img = decodedThumbnails[item.peerID] {
            return img
        }
        if item.isCurrentConfigured, let localImg = decodedThumbnails["local"] {
            return localImg
        }
        return nil
    }

    private func statusLabel(for item: ComputerTileItem, hasLivePreview: Bool) -> String {
        if hasLivePreview || (item.isCurrentConfigured && client.isConnected) {
            return "LIVE"
        }
        return item.isOnline ? "ONLINE" : "OFFLINE"
    }

    private func computerScreenTile(_ item: ComputerTileItem) -> some View {
        let liveImage = item.isOnline ? cachedThumbnailImage(for: item) : nil
        let statusText = statusLabel(for: item, hasLivePreview: liveImage != nil)

        return Button {
            handleTileTap(item)
        } label: {
            ZStack(alignment: .bottom) {
                tileBackground(for: item)

                if let liveImage {
                    liveImage
                        .resizable()
                        .aspectRatio(contentMode: .fill)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                }

                if !item.isOnline {
                    PebbleStageOverlay(
                        actors: stageActors.filter { $0.cardID == item.id }
                    )
                }

                LinearGradient(
                    colors: [Color.clear, Color.black.opacity(0.55)],
                    startPoint: .top,
                    endPoint: .bottom
                )
                .frame(height: 56)
                .allowsHitTesting(false)

                VStack {
                    HStack {
                        if item.isOnline, let onOpenTerminal {
                            Button {
                                let target = item.isCurrentConfigured
                                    ? "local"
                                    : (item.desktopTarget?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty == false
                                        ? item.desktopTarget!
                                        : item.peerID)
                                onOpenTerminal(target, item.title)
                            } label: {
                                Label("Terminal", systemImage: "terminal")
                                    .font(AppFont.font(.caption, weight: .semibold))
                                    .foregroundStyle(Color(hex: "#f3f1ee"))
                            }
                            .buttonStyle(.bordered)
                            .buttonBorderShape(.capsule)
                            .controlSize(platformControlSize)
                            .accessibilityLabel("Open Terminal on \(item.title)")
                        }
                        Spacer()
                        #if DEBUG
                        if let latency = AppShowcaseFixtures.latencyBadge(for: item.peerID) {
                            Text(latency)
                                .font(AppFont.mono(.caption, weight: .semibold))
                                .foregroundStyle(Color(hex: "#f3f1ee"))
                                .padding(.horizontal, 8)
                                .padding(.vertical, 4)
                                .background(PebbleTheme.stageGlass, in: Capsule())
                                .overlay(Capsule().stroke(Color(hex: "#E05A2B").opacity(0.45), lineWidth: 0.75))
                        }
                        #endif
                        HStack(spacing: 5) {
                            Circle()
                                .fill(item.isOnline ? PebbleTheme.success : Color(hex: "#948e88"))
                                .frame(width: 6, height: 6)
                            Text(statusText)
                                .font(AppFont.mono(.caption, weight: .bold))
                                .foregroundStyle(item.isOnline ? Color(hex: "#f3f1ee") : Color(hex: "#b5b0aa"))
                        }
                        .padding(.horizontal, 8)
                        .padding(.vertical, 4)
                        .background(PebbleTheme.stageGlass, in: Capsule())
                        .overlay(Capsule().stroke(Color.white.opacity(0.14), lineWidth: 0.75))
                    }
                    .padding(10)

                    Spacer()

                    HStack(spacing: 8) {
                        HStack(spacing: 6) {
                            Image(systemName: item.iconName)
                                .font(AppFont.font(.caption, weight: .semibold))
                                .foregroundStyle(Color(hex: "#ccc7c1"))
                            Text(item.title)
                                .font(PebbleTheme.captionFont(.semibold))
                                .foregroundStyle(Color(hex: "#f3f1ee"))
                                .lineLimit(1)
                        }
                        .padding(.horizontal, 11)
                        .padding(.vertical, 6)
                        .background(PebbleTheme.stageGlass, in: Capsule())
                        .overlay(Capsule().stroke(Color.white.opacity(0.14), lineWidth: 0.75))

                        Spacer(minLength: 4)

                        if probingTileID == item.id {
                            ProgressView()
                                .controlSize(platformInlineProgressControlSize)
                                .tint(.white)
                                .padding(.horizontal, 8)
                                .padding(.vertical, 5)
                                .background(PebbleTheme.stageGlass, in: Capsule())
                                .overlay(Capsule().stroke(Color.white.opacity(0.14), lineWidth: 0.75))
                        } else if !item.osBadgeLabel.isEmpty {
                            Text(item.osBadgeLabel)
                                .font(AppFont.mono(.caption, weight: .semibold))
                                .foregroundStyle(Color(hex: "#ccc7c1"))
                                .padding(.horizontal, 9)
                                .padding(.vertical, 5)
                                .background(PebbleTheme.stageGlass, in: Capsule())
                                .overlay(Capsule().stroke(Color.white.opacity(0.12), lineWidth: 0.75))
                        }
                    }
                    .padding(10)
                }
            }
            .aspectRatio(16.0 / 9.0, contentMode: .fit)
            .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 16, style: .continuous)
                    .stroke(Color.white.opacity(0.08), lineWidth: 1)
            )
            .contentShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
        }
        .buttonStyle(PebblePressButtonStyle())
        .accessibilityLabel("\(item.title), \(item.osBadgeLabel), \(statusText)")
    }

    private func tileBackground(for item: ComputerTileItem) -> some View {
        ZStack {
            LinearGradient(
                colors: [Color(hex: "#151514"), Color(hex: "#0F0F0E")],
                startPoint: .top,
                endPoint: .bottom
            )
            if !item.isOnline {
                // Subtle warm stage floor line so hopping Pebbles feel grounded
                VStack {
                    Spacer()
                    Rectangle()
                        .fill(Color.white.opacity(0.04))
                        .frame(height: 1)
                        .padding(.bottom, 44)
                }
            }
        }
    }

    @MainActor
    private func runPebbleStageLoop(offlineIDs: [String]) async {
        guard !offlineIDs.isEmpty else {
            withAnimation(.easeOut(duration: 0.25)) {
                stageActors = []
            }
            return
        }

        // Spawn 2–3 distinct, lively Pebbles (48–56pt) with subtle size variety
        // while keeping the warm obsidian stage clean and uncrowded.
        let desiredCount = offlineIDs.count >= 3 ? 3 : 2
        let sizePalette: [CGFloat] = [56, 51, 48]
        let initialXSlots: [CGFloat] = [0.28, 0.70, 0.49]
        let shuffledCards = offlineIDs.shuffled()

        var actors: [PebbleStageActor] = (0..<desiredCount).map { idx in
            let card = shuffledCards[idx % shuffledCards.count]
            let isInitiallyVisible = !(offlineIDs.count == 1 && idx == 2)
            return PebbleStageActor(
                id: idx,
                cardID: card,
                xFraction: initialXSlots[idx % initialXSlots.count] + CGFloat.random(in: -0.05...0.05),
                isJumping: false,
                isVisible: isInitiallyVisible,
                size: sizePalette[idx % sizePalette.count],
                tiltDeg: Double.random(in: -7...7),
                jumpHeight: CGFloat.random(in: 28...40)
            )
        }
        withAnimation(.spring(response: 0.48, dampingFraction: 0.70)) {
            stageActors = actors
        }

        var lastActorIdx: Int = -1
        var consecutiveSameActor: Int = 0

        while !Task.isCancelled {
            let pauseSec = Double.random(in: 0.95...2.35)
            try? await Task.sleep(nanoseconds: UInt64(pauseSec * 1_000_000_000))
            guard !Task.isCancelled else { break }

            // Pick a random Pebble, avoiding repeating the same one too many times in a row.
            var actorIdx = Int.random(in: 0..<actors.count)
            if actors.count > 1 && actorIdx == lastActorIdx && consecutiveSameActor >= 2 {
                actorIdx = (actorIdx + Int.random(in: 1..<actors.count)) % actors.count
            }
            if actorIdx == lastActorIdx {
                consecutiveSameActor += 1
            } else {
                lastActorIdx = actorIdx
                consecutiveSameActor = 1
            }

            // If this Pebble was resting off-stage, hop back onto a random offline card.
            if !actors[actorIdx].isVisible {
                let targetCard = pickRandomCard(excluding: nil, actors: actors, actorIdx: actorIdx, offlineIDs: offlineIDs)
                actors[actorIdx].cardID = targetCard
                actors[actorIdx].xFraction = pickSpacedX(on: targetCard, excluding: actorIdx, actors: actors)
                actors[actorIdx].jumpHeight = CGFloat.random(in: 26...44)
                actors[actorIdx].tiltDeg = Double.random(in: -11...11)
                let landResponse = Double.random(in: 0.30...0.42)
                withAnimation(.spring(response: landResponse, dampingFraction: 0.62)) {
                    actors[actorIdx].isVisible = true
                    actors[actorIdx].isJumping = true
                    stageActors = actors
                }
                let airNs = UInt64(Double.random(in: 0.20...0.30) * 1_000_000_000)
                try? await Task.sleep(nanoseconds: airNs)
                guard !Task.isCancelled else { break }
                withAnimation(.spring(response: 0.32, dampingFraction: 0.66)) {
                    actors[actorIdx].isJumping = false
                    actors[actorIdx].tiltDeg = Double.random(in: -5...5)
                    stageActors = actors
                }
                continue
            }

            // Occasionally let one Pebble hop off-stage briefly so cards never feel crowded.
            let visibleCount = actors.filter(\.isVisible).count
            let shouldRestOffStage = visibleCount >= 2 && Int.random(in: 0..<6) == 0
            if shouldRestOffStage {
                actors[actorIdx].jumpHeight = CGFloat.random(in: 30...42)
                withAnimation(.easeIn(duration: Double.random(in: 0.18...0.26))) {
                    actors[actorIdx].isJumping = true
                    actors[actorIdx].isVisible = false
                    stageActors = actors
                }
                continue
            }

            let shouldSwitchCard = offlineIDs.count > 1 && Int.random(in: 0..<100) < 48
            if shouldSwitchCard {
                let nextCard = pickRandomCard(
                    excluding: actors[actorIdx].cardID,
                    actors: actors,
                    actorIdx: actorIdx,
                    offlineIDs: offlineIDs
                )
                let leapOutDur = Double.random(in: 0.18...0.26)
                actors[actorIdx].jumpHeight = CGFloat.random(in: 30...46)
                withAnimation(.easeIn(duration: leapOutDur)) {
                    actors[actorIdx].isJumping = true
                    actors[actorIdx].isVisible = false
                    stageActors = actors
                }
                try? await Task.sleep(nanoseconds: UInt64((leapOutDur + 0.06) * 1_000_000_000))
                guard !Task.isCancelled else { break }

                actors[actorIdx].cardID = nextCard
                actors[actorIdx].xFraction = pickSpacedX(on: nextCard, excluding: actorIdx, actors: actors)
                actors[actorIdx].tiltDeg = Double.random(in: -12...12)
                actors[actorIdx].jumpHeight = CGFloat.random(in: 26...44)
                withAnimation(.spring(response: Double.random(in: 0.32...0.42), dampingFraction: 0.60)) {
                    actors[actorIdx].isVisible = true
                    actors[actorIdx].isJumping = true
                    stageActors = actors
                }
                let airNs = UInt64(Double.random(in: 0.20...0.30) * 1_000_000_000)
                try? await Task.sleep(nanoseconds: airNs)
                guard !Task.isCancelled else { break }
                withAnimation(.spring(response: Double.random(in: 0.28...0.38), dampingFraction: 0.64)) {
                    actors[actorIdx].isJumping = false
                    actors[actorIdx].tiltDeg = Double.random(in: -6...6)
                    stageActors = actors
                }
                continue
            }

            // Organic randomized hop within the current card
            let nextX = pickSpacedX(on: actors[actorIdx].cardID, excluding: actorIdx, actors: actors)
            let direction: Double = nextX >= actors[actorIdx].xFraction
                ? Double.random(in: 7...13)
                : Double.random(in: -13 ... -7)
            let liftDur = Double.random(in: 0.18...0.28)
            actors[actorIdx].jumpHeight = CGFloat.random(in: 24...44)

            withAnimation(.easeOut(duration: liftDur)) {
                actors[actorIdx].isJumping = true
                actors[actorIdx].xFraction = (actors[actorIdx].xFraction + nextX) * 0.5
                actors[actorIdx].tiltDeg = direction
                stageActors = actors
            }
            try? await Task.sleep(nanoseconds: UInt64(liftDur * 1_000_000_000))
            guard !Task.isCancelled else { break }
            withAnimation(.spring(response: Double.random(in: 0.28...0.40), dampingFraction: Double.random(in: 0.56...0.68))) {
                actors[actorIdx].isJumping = false
                actors[actorIdx].xFraction = nextX
                actors[actorIdx].tiltDeg = Double.random(in: -6...6)
                stageActors = actors
            }
        }
    }

    private func pickRandomCard(
        excluding currentCard: String?,
        actors: [PebbleStageActor],
        actorIdx: Int,
        offlineIDs: [String]
    ) -> String {
        let otherCards = offlineIDs.filter { $0 != currentCard }
        let pool = otherCards.isEmpty ? offlineIDs : otherCards
        let visibleCounts: [String: Int] = actors.enumerated().reduce(into: [:]) { counts, pair in
            guard pair.offset != actorIdx, pair.element.isVisible else { return }
            counts[pair.element.cardID, default: 0] += 1
        }
        // Prefer empty or least-occupied cards so no single card gets crowded.
        let minOccupancy = pool.map { visibleCounts[$0, default: 0] }.min() ?? 0
        let preferred = pool.filter { visibleCounts[$0, default: 0] == minOccupancy }
        return preferred.randomElement() ?? pool.randomElement() ?? offlineIDs[0]
    }

    private func pickSpacedX(on cardID: String, excluding actorIdx: Int, actors: [PebbleStageActor]) -> CGFloat {
        let peersX = actors.enumerated().compactMap { idx, actor -> CGFloat? in
            guard idx != actorIdx, actor.isVisible, actor.cardID == cardID else { return nil }
            return actor.xFraction
        }
        for _ in 0..<8 {
            let candidate = CGFloat.random(in: 0.20...0.80)
            if peersX.allSatisfy({ abs($0 - candidate) >= 0.24 }) {
                return candidate
            }
        }
        return CGFloat.random(in: 0.20...0.80)
    }

    private static func decodedImage(from data: Data) -> Image? {
        decodePlatformImage(from: data)
    }

    private func pairingSuccessBanner(_ message: String) -> some View {
        HStack(spacing: 8) {
            Image(systemName: "checkmark.circle.fill")
                .foregroundStyle(PebbleTheme.success)
            Text(message)
                .font(PebbleTheme.captionFont(.semibold))
                .foregroundStyle(PebbleTheme.textPrimary)
                .lineLimit(2)
            Spacer(minLength: 4)
            Button {
                client.pairingStatusMessage = nil
            } label: {
                Image(systemName: "xmark")
                    .font(AppFont.font(.caption, weight: .bold))
                    .foregroundStyle(PebbleTheme.textMuted)
                    .frame(minWidth: platformMinHitTarget, minHeight: platformMinHitTarget)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.borderless)
            .accessibilityLabel("Dismiss")
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 6)
        .background(PebbleTheme.sageSoft, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .stroke(PebbleTheme.accent.opacity(0.45), lineWidth: 1)
        )
    }

    private func hostStatusBanner(_ message: String) -> some View {
        HStack(alignment: .center, spacing: 10) {
            Image(systemName: "info.circle.fill")
                .foregroundStyle(PebbleTheme.warning)
            Text(message)
                .font(PebbleTheme.captionFont(.medium))
                .foregroundStyle(PebbleTheme.textPrimary)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 4)
            Button {
                tileStatusBanner = nil
            } label: {
                Image(systemName: "xmark")
                    .font(AppFont.font(.caption, weight: .bold))
                    .foregroundStyle(PebbleTheme.textMuted)
                    .frame(minWidth: platformMinHitTarget, minHeight: platformMinHitTarget)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.borderless)
            .accessibilityLabel("Dismiss")
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 6)
        .background(PebbleTheme.warning.opacity(0.12), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .stroke(PebbleTheme.warning.opacity(0.35), lineWidth: 1)
        )
    }
}

// MARK: - Add Device Sheet (Delegates to Pebble-Aligned PairingOnboardingView)

struct AddDeviceSheetView: View {
    var onConnected: (() -> Void)? = nil

    var body: some View {
        PairingOnboardingView(isGate: false, onConnected: onConnected)
    }
}

// MARK: - Pebble Stage Playground (Disconnected Card Hopping Pebbles)

private struct PebbleStageActor: Identifiable, Equatable {
    let id: Int
    var cardID: String
    var xFraction: CGFloat
    var isJumping: Bool
    var isVisible: Bool
    var size: CGFloat
    var tiltDeg: Double
    var jumpHeight: CGFloat
}

private struct PebbleStageOverlay: View {
    let actors: [PebbleStageActor]

    var body: some View {
        GeometryReader { geo in
            ZStack {
                ForEach(actors) { actor in
                    let floorLineY = geo.size.height - 44
                    let restCenterY = floorLineY - actor.size * 0.44
                    let sideInset = max(40, actor.size * 0.65)
                    let posX = max(sideInset, min(geo.size.width - sideInset, geo.size.width * actor.xFraction))
                    let jumpOffset: CGFloat = actor.isJumping ? -actor.jumpHeight : 0

                    ZStack {
                        // Soft ground shadow that shrinks & fades while Pebble hops
                        Ellipse()
                            .fill(Color.black.opacity(actor.isJumping ? 0.16 : 0.42))
                            .frame(
                                width: actor.size * (actor.isJumping ? 0.52 : 0.88),
                                height: actor.size * 0.20
                            )
                            .position(x: posX, y: floorLineY)
                            .opacity(actor.isVisible ? 1 : 0)

                        PebbleMascotView(size: actor.size, mood: .idle, seed: "stage-\(actor.id)")
                            .rotationEffect(.degrees(actor.tiltDeg))
                            .scaleEffect(
                                x: actor.isJumping ? 0.91 : 1.05,
                                y: actor.isJumping ? 1.11 : 0.95
                            )
                            .position(x: posX, y: restCenterY + jumpOffset)
                            .opacity(actor.isVisible ? 1 : 0)
                            .scaleEffect(actor.isVisible ? 1.0 : 0.45)
                    }
                }
            }
        }
        .allowsHitTesting(false)
    }
}

func deduplicatedLANPeers(_ peers: [FastLANDiscoveredPeer]) -> [FastLANDiscoveredPeer] {
    FastLANDiscoveryBrowser.deduplicate(peers)
}
