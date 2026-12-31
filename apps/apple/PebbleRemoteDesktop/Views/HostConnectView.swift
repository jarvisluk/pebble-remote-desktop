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
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.pebbleMainContentVisible) private var isContentVisible
    @Environment(\.pebbleAnimationsActive) private var animationsActive
    @Environment(\.pebbleThumbnailsActive) private var thumbnailsActive
    var onOpenDesktop: (() -> Void)? = nil
    var onOpenTerminal: ((String, String) -> Void)? = nil
    var onOpenAddDevice: (() -> Void)? = nil
    var onRePairScan: (() -> Void)? = nil
    var onOpenHostSettings: (() -> Void)? = nil

    @State private var stageStore = PebbleStageStore()
    @State private var tileStatusBanner: String? = nil
    @State private var probingTileID: String? = nil
    @State private var decodedThumbnails: [String: Image] = [:]
    @State private var decodedThumbnailData: [String: Data] = [:]
    @State private var startedPermissionsMonitor: Bool = false
    @State private var showGuestAssistSheet: Bool = false
    @State private var guestAssistInitialTab: GuestAssistSheetView.Tab = .host
    @State private var guestAssistInitialCode: String = ""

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
            excludeLocalHostSelf: isLocalHostSelf,
            isHostSyncFailed: client.isHostUnreachable
        )
    }

    static func buildTileItems(
        hostURLString: String,
        hostInfo: HostInfo?,
        isConnected: Bool,
        meshPeers: [MeshPeer],
        reachableHostURLs: Set<String>,
        excludeLocalHostSelf: Bool,
        isHostSyncFailed: Bool = false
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
            let configuredOnline = configuredReachable || (!isHostSyncFailed && (matchingSelfPeer?.online ?? false))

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
            let isOnline = desktopReachable || (!isHostSyncFailed && (peer.online ?? false))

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
                        guestAssistInitialTab = .host
                        guestAssistInitialCode = ""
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

                if let compatWarning = client.clientCompatibilityWarning {
                    hostStatusBanner(compatWarning)
                }

                if let status = client.pairingStatusMessage, !status.isEmpty {
                    pairingSuccessBanner(status)
                }

                if let banner = tileStatusBanner, !banner.isEmpty {
                    hostStatusBanner(banner)
                }

                if client.isHostUnreachable {
                    hostUnreachableBanner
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
                                .background(
                                    GeometryReader { proxy in
                                        Color.clear.preference(
                                            key: PebbleTileFramePreferenceKey.self,
                                            value: [item.id: proxy.frame(in: .named("pebbleComputersGrid"))]
                                        )
                                    }
                                )
                        }
                    }
                    .coordinateSpace(name: "pebbleComputersGrid")
                    .onPreferenceChange(PebbleTileFramePreferenceKey.self) { frames in
                        stageStore.updateTileFrames(frames)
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
            GuestAssistSheetView(
                initialTab: guestAssistInitialTab,
                initialCode: guestAssistInitialCode
            ) { _ in
                if let onOpenDesktop {
                    onOpenDesktop()
                }
            }
            .environmentObject(client)
        }
        .onReceive(NotificationCenter.default.publisher(for: .pebbleOpenGuestAssist)) { note in
            let incoming = (note.object as? String) ?? client.pendingGuestAssistInput ?? ""
            client.pendingGuestAssistInput = nil
            guestAssistInitialTab = .join
            guestAssistInitialCode = incoming
            showGuestAssistSheet = true
        }
        .refreshable {
            await client.refreshInfo()
            await client.refreshMeshPeers()
            await client.refreshMeshThumbnails(force: true)
        }
        .onAppear {
            if let pending = client.pendingGuestAssistInput, !pending.isEmpty {
                client.pendingGuestAssistInput = nil
                guestAssistInitialTab = .join
                guestAssistInitialCode = pending
                showGuestAssistSheet = true
            }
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
            if isContentVisible {
                client.lanBrowser.start()
            }
        }
        .onChange(of: isContentVisible) { _, visible in
            #if DEBUG
            if AppShowcaseFixtures.isActive { return }
            #endif
            if visible {
                client.lanBrowser.start()
            } else {
                client.lanBrowser.stop()
                if !decodedThumbnails.isEmpty {
                    decodedThumbnails.removeAll(keepingCapacity: false)
                }
                if !decodedThumbnailData.isEmpty {
                    decodedThumbnailData.removeAll(keepingCapacity: false)
                }
            }
        }
        .onDisappear {
            client.lanBrowser.stop()
            if !decodedThumbnails.isEmpty {
                decodedThumbnails.removeAll(keepingCapacity: false)
            }
            if !decodedThumbnailData.isEmpty {
                decodedThumbnailData.removeAll(keepingCapacity: false)
            }
            if startedPermissionsMonitor {
                client.permissionsCoordinator.stopLiveMonitor()
                startedPermissionsMonitor = false
            }
        }
        .task(id: PebbleStageLoopKey(offlineIDs: offlineTileIDs, reduceMotion: reduceMotion, isActive: scenePhase == .active && animationsActive)) {
            await runPebbleStageLoop(
                offlineIDs: offlineTileIDs,
                reduceMotion: reduceMotion,
                isActive: scenePhase == .active && animationsActive
            )
        }
        .task(id: client.peerThumbnails) {
            guard isContentVisible else { return }
            let rawSnapshots = client.peerThumbnails
            if rawSnapshots.isEmpty {
                if !decodedThumbnails.isEmpty { decodedThumbnails.removeAll(keepingCapacity: false) }
                if !decodedThumbnailData.isEmpty { decodedThumbnailData.removeAll(keepingCapacity: false) }
                return
            }
            for key in decodedThumbnails.keys where rawSnapshots[key] == nil {
                decodedThumbnails.removeValue(forKey: key)
                decodedThumbnailData.removeValue(forKey: key)
            }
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
            guard !Task.isCancelled, isContentVisible else { return }
            for (key, img) in newlyDecoded {
                decodedThumbnails[key] = img
                decodedThumbnailData[key] = changed[key]
            }
        }
        .task(id: thumbnailsActive) {
            #if DEBUG
            if AppShowcaseFixtures.isActive { return }
            #endif
            guard thumbnailsActive else { return }
            if !(client.isLocalHostLoopback && platformIsLocalDaemonStarting()) {
                async let infoTask: Void = client.refreshInfo()
                async let peersTask: Void = client.refreshMeshPeers()
                _ = await (infoTask, peersTask)
                if !client.isConnected && client.connectionState == .disconnected && !client.isHostUnreachable {
                    await client.refreshMeshThumbnails()
                }
            }

            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 45_000_000_000)
                guard !Task.isCancelled else { break }
                guard !client.isConnected && client.connectionState == .disconnected else { continue }
                if client.hostInfo == nil || client.isUnauthorized {
                    async let infoTask: Void = client.refreshInfo()
                    async let peersTask: Void = client.refreshMeshPeers()
                    _ = await (infoTask, peersTask)
                } else {
                    await client.refreshMeshPeers()
                }
                if !client.isHostUnreachable {
                    await client.refreshMeshThumbnails()
                }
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
            Text(PebbleI18n.t("perm_enable_short_desc", fallback: "Enable Screen Recording and Accessibility so remote devices can view and control this Mac."))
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
                .allowsHitTesting(false)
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
            if let action = client.clientUpdateAction {
                Button(PebbleI18n.t(action.buttonTitleKey, fallback: action.buttonFallbackTitle)) {
                    openPlatformExternalURL(action.url)
                }
                .buttonStyle(.borderedProminent)
                .tint(PebbleTheme.accent)
                .pebbleProminentForeground()
                .controlSize(platformControlSize)
            }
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
                .allowsHitTesting(false)
        )
    }

    private var hostUnreachableBanner: some View {
        let hostLabel = URL(string: RemoteClient.normalizeBaseURL(client.hostURLString))?.host ?? client.hostURLString
        let detail = client.meshPeersSyncError ?? client.connectionError ?? ""
        return HStack(spacing: 12) {
            Image(systemName: "wifi.exclamationmark")
                .foregroundStyle(PebbleTheme.warning)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text(PebbleI18n.t("desktop_overlay_host_unreachable", fallback: "Host Unreachable"))
                    .font(PebbleTheme.headlineFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                Text(detail.isEmpty ? "\(hostLabel) is not responding. Showing saved devices offline." : "\(hostLabel) · \(detail)")
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(.secondary)
                    .lineLimit(2)
            }
            Spacer(minLength: 8)
            Button {
                Task {
                    async let infoTask: Void = client.refreshInfo()
                    async let peersTask: Void = client.refreshMeshPeers()
                    _ = await (infoTask, peersTask)
                    if !client.isHostUnreachable {
                        await client.refreshMeshThumbnails(force: true)
                    }
                }
            } label: {
                Label(PebbleI18n.t("action_retry", fallback: "Retry"), systemImage: "arrow.clockwise")
            }
            .buttonStyle(.bordered)
            .controlSize(platformControlSize)
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(PebbleTheme.warning.opacity(0.10), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .stroke(PebbleTheme.warning.opacity(0.35), lineWidth: 1)
                .allowsHitTesting(false)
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
                Text(PebbleI18n.t("hosts_repair_qr_prompt", fallback: "Pairing expired or access was revoked. Scan your computer's QR code to reconnect."))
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
                Text(PebbleI18n.t("hosts_repair_lan_prompt", fallback: "Pairing expired or access was revoked. Re-pair with your computer on the local network to reconnect."))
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
                .allowsHitTesting(false)
        )
    }

    private var offlineTileIDs: [String] {
        tileItems.filter { !$0.isOnline }.map(\.id)
    }

    // MARK: - Clean 16:9 Screen Tile (Pebble StageDesktopGridView Style)

    private func handleTileTap(_ item: ComputerTileItem) {
        let reachability = client.hostReachability(for: item.url, peerOnline: item.isOnline)
        if reachability == .authExpired {
            tileStatusBanner = PebbleI18n.t(
                "hosts_peer_session_expired",
                fallback: "{name} session expired. Re-pair to reconnect."
            ).replacingOccurrences(of: "{name}", with: item.title)
            onOpenAddDevice?()
            return
        }

        if item.isCurrentConfigured {
            tileStatusBanner = nil
            if client.activeDesktopTarget != nil || client.activeStreamHostURL != nil || !client.isConnected {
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
        // Keep control-plane anchored (e.g. macOS 127.0.0.1:7890) and stream directly from `item.url`.
        guard !item.url.isEmpty else {
            tileStatusBanner = "\(item.title) is on Pebble Mesh, but has no remote desktop target or address yet."
            return
        }

        let openDirectStream = {
            let shouldReplaceControlPlane = PebbleControlPlaneFailover.shouldOverrideControlPlane(
                currentControlPlaneURL: client.controlPlaneHostURL,
                tappedTargetURL: item.url,
                platformHasLocalHostDaemon: platformHasLocalHostDaemon
            )
            if shouldReplaceControlPlane {
                client.setHostURL(item.url, displayName: item.title)
                client.connect()
            } else {
                client.selectDirectStreamHost(url: item.url, displayName: item.title, os: item.rawOS)
            }
            onOpenDesktop?()
        }

        // If already known reachable, open immediately at 0ms without re-probing.
        if item.isDesktopReachable {
            tileStatusBanner = nil
            openDirectStream()
            return
        }

        guard probingTileID == nil else { return }
        probingTileID = item.id
        tileStatusBanner = nil

        Task {
            let reachable = await client.probeRemoteDesktopHost(urlString: item.url, timeout: 1.5)
            probingTileID = nil
            if reachable {
                openDirectStream()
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

    private func cachedThumbnailStatus(for item: ComputerTileItem) -> PeerThumbnailStatus? {
        if let status = client.peerThumbnailStatus[item.peerID] {
            return status
        }
        if item.isCurrentConfigured, let localStatus = client.peerThumbnailStatus["local"] {
            return localStatus
        }
        return nil
    }

    private func statusLabel(
        for item: ComputerTileItem,
        reachability: PebbleHostReachabilityState,
        hasLivePreview: Bool,
        thumbnailStatus: PeerThumbnailStatus?
    ) -> String {
        if reachability == .authExpired {
            return "AUTH EXPIRED"
        }
        if let thumbnailStatus {
            switch thumbnailStatus {
            case .locked:
                return PebbleI18n.t("status_locked", fallback: "Locked")
            case .asleep:
                return PebbleI18n.t("status_asleep", fallback: "Asleep")
            }
        }
        if hasLivePreview || (item.isCurrentConfigured && client.isConnected && client.activeStreamHostURL == nil) {
            return "LIVE"
        }
        return reachability == .online ? "ONLINE" : "OFFLINE"
    }

    private func computerScreenTile(_ item: ComputerTileItem) -> some View {
        let reachability = client.hostReachability(for: item.url, peerOnline: item.isOnline)
        let isEffectiveOnline = (reachability == .online)
        let liveImage = isEffectiveOnline ? cachedThumbnailImage(for: item) : nil
        let thumbnailStatus = (isEffectiveOnline && liveImage == nil) ? cachedThumbnailStatus(for: item) : nil
        let statusText = statusLabel(
            for: item,
            reachability: reachability,
            hasLivePreview: liveImage != nil,
            thumbnailStatus: thumbnailStatus
        )
        let statusDotColor: Color = switch reachability {
        case .online:
            thumbnailStatus != nil ? PebbleTheme.warning : PebbleTheme.success
        case .authExpired:
            PebbleTheme.warning
        case .offline:
            Color(hex: "#948e88")
        }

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
                } else if let thumbnailStatus {
                    VStack(spacing: 6) {
                        Image(systemName: thumbnailStatus == .locked ? "lock.fill" : "moon.zzz.fill")
                            .font(AppFont.font(.hero, weight: .medium))
                            .foregroundStyle(Color(hex: "#ccc7c1"))
                            .accessibilityHidden(true)
                        Text(
                            thumbnailStatus == .locked
                                ? PebbleI18n.t("status_locked", fallback: "Locked")
                                : PebbleI18n.t("status_asleep", fallback: "Asleep")
                        )
                        .font(PebbleTheme.captionFont(.semibold))
                        .foregroundStyle(Color(hex: "#b5b0aa"))
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .allowsHitTesting(false)
                }

                if !isEffectiveOnline {
                    PebbleStageOverlay(
                        cardID: item.id,
                        stageStore: stageStore,
                        isProbing: probingTileID == item.id,
                        reduceMotion: reduceMotion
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
                        if isEffectiveOnline, let onOpenTerminal {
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
                                .overlay(Capsule().stroke(Color(hex: "#E05A2B").opacity(0.45), lineWidth: 0.75).allowsHitTesting(false))
                        }
                        #endif
                        HStack(spacing: 5) {
                            Circle()
                                .fill(statusDotColor)
                                .frame(width: 6, height: 6)
                            Text(statusText)
                                .font(AppFont.mono(.caption, weight: .bold))
                                .foregroundStyle(isEffectiveOnline ? Color(hex: "#f3f1ee") : (reachability == .authExpired ? PebbleTheme.warning : Color(hex: "#b5b0aa")))
                        }
                        .padding(.horizontal, 8)
                        .padding(.vertical, 4)
                        .background(PebbleTheme.stageGlass, in: Capsule())
                        .overlay(Capsule().stroke(Color.white.opacity(0.14), lineWidth: 0.75).allowsHitTesting(false))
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
                        .overlay(Capsule().stroke(Color.white.opacity(0.14), lineWidth: 0.75).allowsHitTesting(false))

                        Spacer(minLength: 4)

                        if probingTileID == item.id {
                            ProgressView()
                                .controlSize(platformInlineProgressControlSize)
                                .tint(.white)
                                .padding(.horizontal, 8)
                                .padding(.vertical, 5)
                                .background(PebbleTheme.stageGlass, in: Capsule())
                                .overlay(Capsule().stroke(Color.white.opacity(0.14), lineWidth: 0.75).allowsHitTesting(false))
                        } else if !item.osBadgeLabel.isEmpty {
                            Text(item.osBadgeLabel)
                                .font(AppFont.mono(.caption, weight: .semibold))
                                .foregroundStyle(Color(hex: "#ccc7c1"))
                                .padding(.horizontal, 9)
                                .padding(.vertical, 5)
                                .background(PebbleTheme.stageGlass, in: Capsule())
                                .overlay(Capsule().stroke(Color.white.opacity(0.12), lineWidth: 0.75).allowsHitTesting(false))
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
                    .allowsHitTesting(false)
            )
            .contentShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
        }
        .buttonStyle(PebblePressButtonStyle())
        .accessibilityLabel("\(item.title), \(item.osBadgeLabel), \(statusText)")
    }

    private func tileBackground(for item: ComputerTileItem) -> some View {
        // Pure solid matte card backdrop (zero gradient, zero floor horizon line)
        Color(hex: "#131315")
    }

    /// Idempotent stage reconciliation enforcing:
    /// - Global cast M: 0 (N==0), 2 (N==1), 3 (N>=2) with distinct official Pebble colors
    /// - Every actor resides on a valid offline card, max 2 actors per card
    /// - Stale in-flight hops invalidated via hopToken when offline set or lifecycle changes
    @MainActor
    private func reconcilePebbleStage(
        offlineIDs: [String],
        reduceMotion: Bool,
        isActive: Bool
    ) -> [PebbleStageActor] {
        guard !offlineIDs.isEmpty else {
            stageStore.sparkCardID = nil
            withAnimation(.easeOut(duration: 0.22)) {
                stageStore.actors = []
            }
            return []
        }

        let validSet = Set(offlineIDs)
        let targetCount = offlineIDs.count == 1 ? 2 : 3
        let sizePalette: [CGFloat] = [56, 48, 51]
        var next = stageStore.actors.filter { validSet.contains($0.cardID) }

        // Clear any in-flight state on reconcile (backgrounding, resize, card removal, or online transition)
        for i in next.indices {
            next[i].inFlightToCardID = nil
            next[i].elevFraction = 0
            next[i].scaleX = 1.0
            next[i].scaleY = 1.0
            next[i].isVisible = true
            next[i].tiltDeg = i.isMultiple(of: 2) ? -4.5 : 4.5
        }

        // Trim if N shrank from 2+ -> 1 (3 -> 2 BOTs)
        if next.count > targetCount {
            next = Array(next.prefix(targetCount))
        }

        // Reconcile distinct silhouette shapes (4/5/6 sides) and distinct official colors
        let appearances = PebbleStageCast.reconcileAppearances(
            cardIDs: offlineIDs,
            existing: next.map { PebbleStageActorAppearance(seed: $0.seed, colorHex: $0.colorHex) },
            targetCount: targetCount
        )
        for i in next.indices {
            next[i].seed = appearances[i].seed
            next[i].colorHex = appearances[i].colorHex
        }

        let nextStartID = (next.map(\.id).max() ?? -1) + 1
        while next.count < targetCount {
            let idx = next.count
            let appearance = appearances[idx]
            // Place first pair on card 0 for cozy duet interactions, 3rd on card 1 when N >= 2
            let targetCard: String = if offlineIDs.count == 1 {
                offlineIDs[0]
            } else if idx < 2 {
                offlineIDs[0]
            } else {
                offlineIDs[1]
            }
            let xSlot: CGFloat = idx == 0 ? 0.36 : (idx == 1 ? 0.64 : 0.50)
            next.append(
                PebbleStageActor(
                    id: nextStartID + idx,
                    seed: appearance.seed,
                    colorHex: appearance.colorHex,
                    cardID: targetCard,
                    xFraction: xSlot,
                    elevFraction: 0,
                    scaleX: 1.0,
                    scaleY: 1.0,
                    tiltDeg: idx.isMultiple(of: 2) ? -4.5 : 4.5,
                    size: sizePalette[idx % sizePalette.count],
                    expression: idx == 2 ? .sleepy : .awake,
                    prop: .none,
                    facing: idx == 0 ? 1.0 : -1.0,
                    gazeX: idx == 0 ? 0.35 : (idx == 1 ? -0.35 : 0),
                    gazeY: 0,
                    isVisible: true,
                    inFlightToCardID: nil,
                    hopToken: stageStore.hopToken
                )
            )
        }

        // Enforce per-card capacity <= 2
        var counts: [String: Int] = [:]
        for i in next.indices {
            let cid = next[i].cardID
            if counts[cid, default: 0] >= 2 {
                if let fallback = offlineIDs.first(where: { counts[$0, default: 0] < 2 }) {
                    next[i].cardID = fallback
                    next[i].xFraction = 0.50
                }
            }
            counts[next[i].cardID, default: 0] += 1
        }

        // Set calm mutual gaze / solo nap pose
        applyCalmRestingPose(to: &next, forceNap: reduceMotion || !isActive)

        if reduceMotion || !isActive {
            stageStore.actors = next
        } else {
            withAnimation(.spring(response: 0.52, dampingFraction: 0.78)) {
                stageStore.actors = next
            }
        }
        return next
    }

    private func applyCalmRestingPose(to actors: inout [PebbleStageActor], forceNap: Bool = false) {
        let grouped = Dictionary(grouping: actors.indices, by: { actors[$0].cardID })
        for (_, indices) in grouped {
            if indices.count == 1, let idx = indices.first {
                actors[idx].elevFraction = 0
                actors[idx].scaleX = 1.0
                actors[idx].scaleY = 1.0
                actors[idx].tiltDeg = actors[idx].id.isMultiple(of: 2) ? -3.5 : 4.0
                actors[idx].expression = .sleepy
                actors[idx].prop = .none
                actors[idx].gazeX = 0
                actors[idx].gazeY = 0
            } else if indices.count >= 2 {
                let leftIdx = actors[indices[0]].xFraction <= actors[indices[1]].xFraction ? indices[0] : indices[1]
                let rightIdx = leftIdx == indices[0] ? indices[1] : indices[0]
                if actors[rightIdx].xFraction - actors[leftIdx].xFraction < 0.24 {
                    actors[leftIdx].xFraction = 0.32
                    actors[rightIdx].xFraction = 0.68
                }
                actors[leftIdx].elevFraction = 0
                actors[rightIdx].elevFraction = 0
                actors[leftIdx].scaleX = 1.0
                actors[leftIdx].scaleY = 1.0
                actors[rightIdx].scaleX = 1.0
                actors[rightIdx].scaleY = 1.0
                actors[leftIdx].tiltDeg = -3.5
                actors[rightIdx].tiltDeg = 4.0
                actors[leftIdx].expression = forceNap ? .sleepy : .awake
                actors[rightIdx].expression = forceNap ? .sleepy : .awake
                actors[leftIdx].prop = .none
                actors[rightIdx].prop = .none
                actors[leftIdx].facing = 1.0
                actors[rightIdx].facing = -1.0
                actors[leftIdx].gazeX = forceNap ? 0 : 0.36
                actors[leftIdx].gazeY = 0
                actors[rightIdx].gazeX = forceNap ? 0 : -0.36
                actors[rightIdx].gazeY = 0
            }
        }
    }

    @MainActor
    private func runPebbleStageLoop(offlineIDs: [String], reduceMotion: Bool, isActive: Bool) async {
        stageStore.hopToken &+= 1
        var actors = reconcilePebbleStage(offlineIDs: offlineIDs, reduceMotion: reduceMotion, isActive: isActive)
        guard !actors.isEmpty, !reduceMotion, isActive else { return }

        var lastBeat: String = ""

        while !Task.isCancelled {
            let pauseSec = Double.random(in: 1.3...2.4)
            try? await Task.sleep(nanoseconds: UInt64(pauseSec * 1_000_000_000))
            guard !Task.isCancelled else { break }

            // Single Active Beat Director: snappy rotation across CrossHop, Music, Write, Stack, Nap, Boop
            let pairIndices = findPairIndices(in: actors, excludingCard: probingTileID)
            let roll = Double.random(in: 0..<1)

            if offlineIDs.count > 1 && (pairIndices == nil || (roll < 0.22 && lastBeat != "cross")) {
                lastBeat = "cross"
                await performEdgeCrossHop(actors: &actors, offlineIDs: offlineIDs)
            } else if roll < 0.40 && lastBeat != "music" {
                lastBeat = "music"
                await performMusicBeat(actors: &actors, excludingCard: probingTileID)
            } else if roll < 0.58 && lastBeat != "write" {
                lastBeat = "write"
                await performWriteBeat(actors: &actors, excludingCard: probingTileID)
            } else if let pair = pairIndices {
                if roll < 0.74 && lastBeat != "stack" {
                    lastBeat = "stack"
                    await performStackBeat(actors: &actors, pair: pair)
                } else if roll < 0.88 && lastBeat != "nap" {
                    lastBeat = "nap"
                    await performCozyNapBeat(actors: &actors, pair: pair)
                } else {
                    lastBeat = "boop"
                    await performGentleBoopBeat(actors: &actors, pair: pair)
                }
            } else {
                applyCalmRestingPose(to: &actors)
                withAnimation(.spring(response: 0.34, dampingFraction: 0.76)) {
                    stageStore.actors = actors
                }
            }
        }
    }

    private func findPairIndices(in actors: [PebbleStageActor], excludingCard: String?) -> (Int, Int)? {
        let grouped = Dictionary(grouping: actors.indices, by: { actors[$0].cardID })
        let candidates = grouped.compactMap { cardID, idxs -> (Int, Int)? in
            guard cardID != excludingCard, idxs.count >= 2 else { return nil }
            return (idxs[0], idxs[1])
        }
        return candidates.randomElement()
    }

    @MainActor
    private func performStackBeat(actors: inout [PebbleStageActor], pair: (Int, Int)) async {
        // Bigger BOT acts as base, smaller BOT turns toward base and hops cleanly onto its crown (zero gap)
        let (baseIdx, topIdx) = actors[pair.0].size >= actors[pair.1].size ? (pair.0, pair.1) : (pair.1, pair.0)

        // 1. Snappy turn-toward-base + anticipation crouch (180ms)
        withAnimation(.spring(response: 0.24, dampingFraction: 0.74)) {
            actors[baseIdx].prop = .none
            actors[topIdx].prop = .none
            actors[baseIdx].xFraction = 0.50
            actors[baseIdx].elevFraction = 0
            actors[baseIdx].tiltDeg = -3.0
            actors[baseIdx].expression = .awake
            actors[baseIdx].facing = 1.0
            actors[baseIdx].gazeX = 0.45
            actors[baseIdx].gazeY = 0

            actors[topIdx].xFraction = 0.68
            actors[topIdx].facing = -1.0
            actors[topIdx].scaleX = 1.18
            actors[topIdx].scaleY = 0.82
            actors[topIdx].expression = .awake
            actors[topIdx].gazeX = -0.45
            stageStore.actors = actors
        }
        try? await Task.sleep(nanoseconds: 180_000_000)
        guard !Task.isCancelled else { return }

        // 2. Crisp ballistic leap
        withAnimation(.easeOut(duration: 0.22)) {
            actors[topIdx].xFraction = 0.56
            actors[topIdx].elevFraction = 0.36
            actors[topIdx].scaleX = 0.90
            actors[topIdx].scaleY = 1.12
            actors[topIdx].tiltDeg = -10.0
            actors[baseIdx].gazeX = 0.08
            actors[baseIdx].gazeY = -0.75
            stageStore.actors = actors
        }
        try? await Task.sleep(nanoseconds: 210_000_000)
        guard !Task.isCancelled else { return }

        // 3. Zero-gap landing directly onto base's crown + crisp elastic under-weight squash
        withAnimation(.spring(response: 0.30, dampingFraction: 0.62)) {
            actors[topIdx].xFraction = 0.50
            actors[topIdx].elevFraction = 0.19
            actors[topIdx].scaleX = 1.05
            actors[topIdx].scaleY = 0.95
            actors[topIdx].tiltDeg = 3.5
            actors[topIdx].expression = .happy

            actors[baseIdx].scaleX = 1.12
            actors[baseIdx].scaleY = 0.86
            actors[baseIdx].expression = .surprised
            actors[baseIdx].gazeX = 0
            actors[baseIdx].gazeY = -0.70
            stageStore.actors = actors
        }
        try? await Task.sleep(nanoseconds: 340_000_000)
        guard !Task.isCancelled else { return }

        // 4. Coupled balance sway
        withAnimation(.easeInOut(duration: 0.62)) {
            actors[baseIdx].expression = .awake
            actors[topIdx].xFraction = 0.515
            actors[topIdx].tiltDeg = 6.0
            stageStore.actors = actors
        }
        try? await Task.sleep(nanoseconds: 640_000_000)
        guard !Task.isCancelled else { return }

        withAnimation(.easeInOut(duration: 0.62)) {
            actors[topIdx].xFraction = 0.485
            actors[topIdx].tiltDeg = -5.5
            stageStore.actors = actors
        }
        try? await Task.sleep(nanoseconds: 640_000_000)
        guard !Task.isCancelled else { return }

        // 5. Snappy turn-right & dismount hop
        withAnimation(.easeOut(duration: 0.20)) {
            actors[topIdx].facing = 1.0
            actors[topIdx].xFraction = 0.60
            actors[topIdx].elevFraction = 0.28
            actors[topIdx].scaleX = 0.92
            actors[topIdx].scaleY = 1.10
            actors[topIdx].tiltDeg = 8.0
            actors[baseIdx].scaleX = 1.0
            actors[baseIdx].scaleY = 1.0
            actors[baseIdx].expression = .awake
            stageStore.actors = actors
        }
        try? await Task.sleep(nanoseconds: 190_000_000)
        guard !Task.isCancelled else { return }

        withAnimation(.spring(response: 0.32, dampingFraction: 0.66)) {
            actors[topIdx].xFraction = 0.68
            actors[topIdx].elevFraction = 0
            actors[topIdx].scaleX = 1.0
            actors[topIdx].scaleY = 1.0
            actors[topIdx].tiltDeg = 4.0
            actors[topIdx].expression = .awake
            actors[baseIdx].xFraction = 0.32
            applyCalmRestingPose(to: &actors)
            stageStore.actors = actors
        }
    }

    @MainActor
    private func performCozyNapBeat(actors: inout [PebbleStageActor], pair: (Int, Int)) async {
        let leftIdx = actors[pair.0].xFraction <= actors[pair.1].xFraction ? pair.0 : pair.1
        let rightIdx = leftIdx == pair.0 ? pair.1 : pair.0
        // No body squash or opacity dimming when closing eyes to nap
        withAnimation(.spring(response: 0.38, dampingFraction: 0.78)) {
            actors[leftIdx].prop = .none
            actors[rightIdx].prop = .none
            actors[leftIdx].xFraction = 0.38
            actors[rightIdx].xFraction = 0.62
            actors[leftIdx].elevFraction = 0
            actors[rightIdx].elevFraction = 0
            actors[leftIdx].scaleX = 1.0
            actors[leftIdx].scaleY = 1.0
            actors[rightIdx].scaleX = 1.0
            actors[rightIdx].scaleY = 1.0
            actors[leftIdx].tiltDeg = -4.0
            actors[rightIdx].tiltDeg = 5.5
            actors[leftIdx].expression = .sleepy
            actors[rightIdx].expression = .sleepy
            actors[leftIdx].gazeX = 0
            actors[rightIdx].gazeX = 0
            stageStore.actors = actors
        }
        try? await Task.sleep(nanoseconds: 3_600_000_000)
        guard !Task.isCancelled else { return }

        withAnimation(.spring(response: 0.34, dampingFraction: 0.76)) {
            actors[leftIdx].xFraction = 0.32
            actors[rightIdx].xFraction = 0.68
            applyCalmRestingPose(to: &actors)
            stageStore.actors = actors
        }
    }

    @MainActor
    private func performMusicBeat(actors: inout [PebbleStageActor], excludingCard: String?) async {
        let eligibleIndices = actors.indices.filter { actors[$0].cardID != excludingCard }
        guard let listenerIdx = eligibleIndices.randomElement() else { return }
        let cardID = actors[listenerIdx].cardID
        let peerIdx = actors.indices.first { $0 != listenerIdx && actors[$0].cardID == cardID }
        let onLeft = peerIdx == nil || actors[listenerIdx].xFraction <= actors[peerIdx!].xFraction
        let dir: Double = onLeft ? 1.0 : -1.0

        withAnimation(.spring(response: 0.32, dampingFraction: 0.74)) {
            for i in actors.indices { actors[i].prop = .none }
            actors[listenerIdx].xFraction = peerIdx != nil ? (onLeft ? 0.34 : 0.66) : 0.50
            actors[listenerIdx].elevFraction = 0
            actors[listenerIdx].scaleX = 1.0
            actors[listenerIdx].scaleY = 1.0
            actors[listenerIdx].facing = dir
            actors[listenerIdx].expression = .happy
            actors[listenerIdx].prop = .music
            actors[listenerIdx].gazeX = dir * 0.35
            actors[listenerIdx].gazeY = -0.18
            if let pIdx = peerIdx {
                actors[pIdx].xFraction = onLeft ? 0.68 : 0.32
                actors[pIdx].facing = -dir
                actors[pIdx].expression = .awake
                actors[pIdx].gazeX = -dir * 0.55
                actors[pIdx].gazeY = -0.10
            }
            stageStore.actors = actors
        }

        // 120 BPM rhythmic head-bobbing (8 crisp beats)
        for beat in 0..<8 {
            try? await Task.sleep(nanoseconds: 500_000_000)
            guard !Task.isCancelled else { return }
            let sign: Double = beat.isMultiple(of: 2) ? 1.0 : -1.0
            withAnimation(.spring(response: 0.24, dampingFraction: 0.68)) {
                actors[listenerIdx].tiltDeg = sign * 7.5
                actors[listenerIdx].scaleX = 1.045
                actors[listenerIdx].scaleY = 0.96
                if let pIdx = peerIdx {
                    actors[pIdx].tiltDeg = sign * 3.0
                }
                stageStore.actors = actors
            }
        }

        withAnimation(.spring(response: 0.34, dampingFraction: 0.76)) {
            applyCalmRestingPose(to: &actors)
            stageStore.actors = actors
        }
    }

    @MainActor
    private func performWriteBeat(actors: inout [PebbleStageActor], excludingCard: String?) async {
        let eligibleIndices = actors.indices.filter { actors[$0].cardID != excludingCard }
        guard let writerIdx = eligibleIndices.randomElement() else { return }
        let cardID = actors[writerIdx].cardID
        let peerIdx = actors.indices.first { $0 != writerIdx && actors[$0].cardID == cardID }
        // Respect existing left/right position so paired BOTs ALWAYS face each other across the notebook
        let onLeft = peerIdx == nil || actors[writerIdx].xFraction <= actors[peerIdx!].xFraction
        let dir: Double = onLeft ? 1.0 : -1.0

        withAnimation(.spring(response: 0.32, dampingFraction: 0.74)) {
            for i in actors.indices { actors[i].prop = .none }
            actors[writerIdx].xFraction = peerIdx != nil ? (onLeft ? 0.30 : 0.70) : 0.45
            actors[writerIdx].elevFraction = 0
            actors[writerIdx].scaleX = 1.0
            actors[writerIdx].scaleY = 1.0
            actors[writerIdx].facing = dir
            actors[writerIdx].tiltDeg = dir * 5.2
            actors[writerIdx].expression = .awake
            actors[writerIdx].prop = .write
            actors[writerIdx].gazeX = dir * 0.62
            actors[writerIdx].gazeY = 0.44
            if let pIdx = peerIdx {
                actors[pIdx].xFraction = onLeft ? 0.72 : 0.28
                actors[pIdx].facing = -dir
                actors[pIdx].expression = .awake
                actors[pIdx].gazeX = -dir * 0.55
                actors[pIdx].gazeY = 0.25
            }
            stageStore.actors = actors
        }

        try? await Task.sleep(nanoseconds: 4_200_000_000)
        guard !Task.isCancelled else { return }

        withAnimation(.spring(response: 0.34, dampingFraction: 0.76)) {
            applyCalmRestingPose(to: &actors)
            stageStore.actors = actors
        }
    }

    @MainActor
    private func performGentleBoopBeat(actors: inout [PebbleStageActor], pair: (Int, Int)) async {
        let leftIdx = actors[pair.0].xFraction <= actors[pair.1].xFraction ? pair.0 : pair.1
        let rightIdx = leftIdx == pair.0 ? pair.1 : pair.0
        let cardID = actors[leftIdx].cardID

        // Snappy hop toward center
        withAnimation(.easeOut(duration: 0.18)) {
            actors[leftIdx].prop = .none
            actors[rightIdx].prop = .none
            actors[leftIdx].facing = 1.0
            actors[rightIdx].facing = -1.0
            actors[leftIdx].xFraction = 0.42
            actors[leftIdx].elevFraction = 0.14
            actors[leftIdx].tiltDeg = 8.0
            actors[rightIdx].xFraction = 0.58
            actors[rightIdx].elevFraction = 0.16
            actors[rightIdx].tiltDeg = -8.0
            stageStore.actors = actors
        }
        try? await Task.sleep(nanoseconds: 180_000_000)
        guard !Task.isCancelled else { return }

        // Crisp boop + sparkle
        stageStore.sparkCardID = cardID
        withAnimation(.spring(response: 0.26, dampingFraction: 0.60)) {
            actors[leftIdx].xFraction = 0.445
            actors[leftIdx].elevFraction = 0
            actors[leftIdx].scaleX = 0.90
            actors[leftIdx].scaleY = 1.10
            actors[leftIdx].expression = .happy
            actors[rightIdx].xFraction = 0.555
            actors[rightIdx].elevFraction = 0
            actors[rightIdx].scaleX = 0.90
            actors[rightIdx].scaleY = 1.10
            actors[rightIdx].expression = .happy
            stageStore.actors = actors
        }
        try? await Task.sleep(nanoseconds: 420_000_000)
        stageStore.sparkCardID = nil
        guard !Task.isCancelled else { return }

        // Crisp hop back
        withAnimation(.spring(response: 0.32, dampingFraction: 0.70)) {
            actors[leftIdx].xFraction = 0.32
            actors[rightIdx].xFraction = 0.68
            applyCalmRestingPose(to: &actors)
            stageStore.actors = actors
        }
    }

    /// Unified dominant-axis edge-to-edge cross-card hop:
    /// Turns toward exit edge BEFORE crouching & leaping, then lands in non-overlapping slot.
    @MainActor
    private func performEdgeCrossHop(actors: inout [PebbleStageActor], offlineIDs: [String]) async {
        guard offlineIDs.count > 1, !actors.isEmpty else { return }
        let actorIdx = Int.random(in: 0..<actors.count)
        let sourceCard = actors[actorIdx].cardID

        var counts: [String: Int] = [:]
        for (i, a) in actors.enumerated() where i != actorIdx {
            counts[a.cardID, default: 0] += 1
            if let incoming = a.inFlightToCardID {
                counts[incoming, default: 0] += 1
            }
        }
        let eligible = offlineIDs.filter { cid in
            cid != sourceCard && cid != probingTileID && counts[cid, default: 0] < 2
        }
        guard !eligible.isEmpty else { return }

        let targetCard: String
        if offlineIDs.count >= 4 {
            let weighted = eligible.flatMap { cid -> [String] in
                counts[cid, default: 0] == 1 ? [cid, cid] : [cid]
            }
            targetCard = weighted.randomElement() ?? eligible[0]
        } else {
            targetCard = eligible.randomElement() ?? eligible[0]
        }

        let exitEdge = resolveExitEdge(from: sourceCard, to: targetCard, offlineIDs: offlineIDs)
        let exitDir: Double = exitEdge == .left ? -1.0 : 1.0
        stageStore.hopToken &+= 1
        let token = stageStore.hopToken
        actors[actorIdx].inFlightToCardID = targetCard
        actors[actorIdx].hopToken = token

        // 1. Turn toward exit edge FIRST + crisp 180ms anticipation crouch
        withAnimation(.spring(response: 0.20, dampingFraction: 0.74)) {
            actors[actorIdx].prop = .none
            actors[actorIdx].facing = exitDir
            actors[actorIdx].gazeX = exitDir * 0.85
            actors[actorIdx].gazeY = -0.15
            actors[actorIdx].scaleX = 1.15
            actors[actorIdx].scaleY = 0.85
            actors[actorIdx].expression = .awake
            stageStore.actors = actors
        }
        try? await Task.sleep(nanoseconds: 180_000_000)
        guard !Task.isCancelled, actors[actorIdx].hopToken == token else { return }

        // 2. Crisp ballistic leap out through dominant edge
        withAnimation(.easeOut(duration: 0.28)) {
            actors[actorIdx].scaleX = 0.90
            actors[actorIdx].scaleY = 1.12
            switch exitEdge {
            case .right:
                actors[actorIdx].xFraction = 1.22
                actors[actorIdx].elevFraction = 0.22
                actors[actorIdx].tiltDeg = 16.0
            case .left:
                actors[actorIdx].xFraction = -0.22
                actors[actorIdx].elevFraction = 0.22
                actors[actorIdx].tiltDeg = -16.0
            case .bottom:
                actors[actorIdx].elevFraction = -0.58
                actors[actorIdx].tiltDeg = 8.0
            case .top:
                actors[actorIdx].elevFraction = 0.95
                actors[actorIdx].tiltDeg = -8.0
            }
            actors[actorIdx].isVisible = false
            stageStore.actors = actors
        }
        try? await Task.sleep(nanoseconds: 290_000_000)
        guard !Task.isCancelled, actors[actorIdx].hopToken == token else { return }

        guard offlineTileIDs.contains(targetCard) else {
            actors[actorIdx].inFlightToCardID = nil
            actors[actorIdx].isVisible = true
            applyCalmRestingPose(to: &actors)
            stageStore.actors = actors
            return
        }

        // 3. Position at opposite entry edge without animation, then snap-land in open slot
        let residentOnTarget = actors.enumerated().first { $0.offset != actorIdx && $0.element.cardID == targetCard }
        let landX: CGFloat = if let resident = residentOnTarget {
            resident.element.xFraction < 0.5 ? 0.68 : 0.32
        } else {
            0.50
        }

        actors[actorIdx].cardID = targetCard
        actors[actorIdx].inFlightToCardID = nil
        actors[actorIdx].facing = exitDir
        switch exitEdge {
        case .right:
            actors[actorIdx].xFraction = -0.20
            actors[actorIdx].elevFraction = 0.22
        case .left:
            actors[actorIdx].xFraction = 1.20
            actors[actorIdx].elevFraction = 0.22
        case .bottom:
            actors[actorIdx].xFraction = landX
            actors[actorIdx].elevFraction = 0.92
        case .top:
            actors[actorIdx].xFraction = landX
            actors[actorIdx].elevFraction = -0.52
        }
        actors[actorIdx].isVisible = true
        stageStore.actors = actors

        try? await Task.sleep(nanoseconds: 30_000_000)
        guard !Task.isCancelled, actors[actorIdx].hopToken == token else { return }

        withAnimation(.spring(response: 0.34, dampingFraction: 0.68)) {
            actors[actorIdx].xFraction = landX
            actors[actorIdx].elevFraction = 0
            actors[actorIdx].scaleX = 1.0
            actors[actorIdx].scaleY = 1.0
            actors[actorIdx].tiltDeg = 0
            actors[actorIdx].expression = .awake
            if let r = residentOnTarget {
                actors[actorIdx].facing = r.element.xFraction >= landX ? 1.0 : -1.0
                actors[r.offset].facing = landX >= r.element.xFraction ? 1.0 : -1.0
                actors[r.offset].expression = .surprised
                actors[r.offset].gazeX = landX > r.element.xFraction ? 0.75 : -0.75
            }
            stageStore.actors = actors
        }
        try? await Task.sleep(nanoseconds: 320_000_000)
        guard !Task.isCancelled, actors[actorIdx].hopToken == token else { return }

        withAnimation(.spring(response: 0.34, dampingFraction: 0.76)) {
            applyCalmRestingPose(to: &actors)
            stageStore.actors = actors
        }
    }

    private func resolveExitEdge(from sourceID: String, to targetID: String, offlineIDs: [String]) -> PebbleStageEdge {
        if let src = stageStore.tileFrames[sourceID], let dst = stageStore.tileFrames[targetID], !src.isEmpty, !dst.isEmpty {
            let dx = dst.midX - src.midX
            let dy = dst.midY - src.midY
            if abs(dx) >= abs(dy) {
                return dx >= 0 ? .right : .left
            } else {
                return dy >= 0 ? .bottom : .top
            }
        }
        let sIdx = offlineIDs.firstIndex(of: sourceID) ?? 0
        let tIdx = offlineIDs.firstIndex(of: targetID) ?? 0
        return tIdx >= sIdx ? .right : .left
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
                .allowsHitTesting(false)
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
                .allowsHitTesting(false)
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

// MARK: - Pebble Stage Playground (Spring-Physics Multi-BOT Stage & Edge Cross-Hopping)

private enum PebbleStageEdge: Sendable {
    case left, right, top, bottom
}

private struct PebbleStageLoopKey: Equatable {
    let offlineIDs: [String]
    let reduceMotion: Bool
    let isActive: Bool
}

private struct PebbleTileFramePreferenceKey: PreferenceKey {
    static let defaultValue: [String: CGRect] = [:]
    static func reduce(value: inout [String: CGRect], nextValue: () -> [String: CGRect]) {
        value.merge(nextValue(), uniquingKeysWith: { _, new in new })
    }
}

private struct PebbleStageActor: Identifiable, Equatable {
    let id: Int
    var seed: String
    var colorHex: String
    var cardID: String
    var xFraction: CGFloat
    var elevFraction: CGFloat
    var scaleX: CGFloat
    var scaleY: CGFloat
    var tiltDeg: Double
    var size: CGFloat
    var expression: PebbleStageExpression
    var prop: PebbleStageProp = .none
    var facing: Double = 1.0
    var gazeX: Double
    var gazeY: Double
    var isVisible: Bool
    var inFlightToCardID: String?
    var hopToken: Int
}

@MainActor
private final class PebbleStageStore: ObservableObject {
    @Published var actors: [PebbleStageActor] = []
    @Published var sparkCardID: String? = nil
    // Non-published: layout bounds and hop token never need to trigger SwiftUI view invalidations
    var tileFrames: [String: CGRect] = [:]
    var hopToken: Int = 0

    func updateTileFrames(_ incoming: [String: CGRect]) {
        for (id, rect) in incoming {
            if let existing = tileFrames[id],
               abs(existing.origin.x - rect.origin.x) <= 1.0,
               abs(existing.origin.y - rect.origin.y) <= 1.0,
               abs(existing.size.width - rect.size.width) <= 1.0,
               abs(existing.size.height - rect.size.height) <= 1.0 {
                continue
            }
            tileFrames[id] = rect
        }
    }
}

private struct PebbleStageOverlay: View {
    let cardID: String
    @ObservedObject var stageStore: PebbleStageStore
    let isProbing: Bool
    let reduceMotion: Bool

    var body: some View {
        let actors = stageStore.actors.filter { $0.cardID == cardID }
        let showSpark = stageStore.sparkCardID == cardID
        GeometryReader { geo in
            let floorLineY = geo.size.height * 0.66
            let sortedActors = actors.sorted { $0.elevFraction < $1.elevFraction }

            ZStack {
                ForEach(sortedActors) { actor in
                    let posX = geo.size.width * actor.xFraction
                    let elevPx = geo.size.height * actor.elevFraction
                    let restCenterY = floorLineY - actor.size * 0.43 * actor.scaleY
                    let posY = restCenterY - elevPx
                    let shadowScale = max(0.35, 1.0 - max(0, elevPx) / max(1, geo.size.height * 0.48))
                    let effectiveExpression: PebbleStageExpression = isProbing ? .surprised : actor.expression
                    let effectiveGazeX = isProbing ? 0.78 : actor.gazeX
                    let effectiveGazeY = isProbing ? -0.82 : actor.gazeY

                    ZStack {
                        // Soft ground shadow scaling smoothly with height
                        Ellipse()
                            .fill(Color.black.opacity(0.40 * shadowScale))
                            .frame(
                                width: actor.size * 0.84 * shadowScale,
                                height: actor.size * 0.18
                            )
                            .position(x: posX, y: floorLineY + 1.5)
                            .opacity(actor.isVisible && actor.xFraction >= 0 && actor.xFraction <= 1 ? 1 : 0)

                        PebbleMascotView(
                            size: actor.size,
                            mood: .idle,
                            seed: actor.seed,
                            bodyColorOverride: Color(hex: actor.colorHex),
                            stageExpression: effectiveExpression,
                            stageProp: isProbing ? .none : actor.prop,
                            facing: actor.facing,
                            gazeX: effectiveGazeX,
                            gazeY: effectiveGazeY,
                            ambientAlive: true
                        )
                        .rotationEffect(.degrees(actor.tiltDeg))
                        .scaleEffect(x: actor.scaleX, y: actor.scaleY)
                        .position(x: posX, y: posY)
                        .opacity(actor.isVisible ? 1.0 : 0)

                        if effectiveExpression == .sleepy && actor.isVisible && !reduceMotion {
                            Text("z")
                                .font(AppFont.font(.caption, weight: .semibold))
                                .foregroundStyle(Color.white.opacity(0.36))
                                .position(x: posX + actor.size * 0.48, y: posY - actor.size * 0.42)
                        } else if actor.prop == .music && !isProbing && actor.isVisible && !reduceMotion {
                            Text("♪")
                                .font(AppFont.font(.caption, weight: .semibold))
                                .foregroundStyle(Color.white.opacity(0.55))
                                .position(x: posX + actor.size * 0.48, y: posY - actor.size * 0.44)
                        }
                    }
                }

                if showSpark && !reduceMotion {
                    Image(systemName: "sparkle")
                        .font(AppFont.font(.body, weight: .bold))
                        .foregroundStyle(Color(hex: "#FDE68A"))
                        .position(x: geo.size.width * 0.5, y: floorLineY - geo.size.height * 0.24)
                        .transition(.scale.combined(with: .opacity))
                }
            }
        }
        .allowsHitTesting(false)
    }
}

func deduplicatedLANPeers(_ peers: [FastLANDiscoveredPeer]) -> [FastLANDiscoveredPeer] {
    FastLANDiscoveryBrowser.deduplicate(peers)
}
