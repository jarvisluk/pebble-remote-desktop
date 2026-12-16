import SwiftUI
import PebbleDesktopKit

// MARK: - Plan A: L1 Computers Home (Clean 16:9 Screen Tile Wall)

struct ComputerTileItem: Identifiable, Hashable {
    let id: String
    let title: String
    let url: String
    let iconName: String
    let osBadgeLabel: String
    let isCurrentConfigured: Bool
    let isOnline: Bool
    let isDesktopReachable: Bool
    let isMeshPeer: Bool
}

struct HostConnectView: View {
    @EnvironmentObject var client: RemoteClient
    var onOpenDesktop: (() -> Void)? = nil
    var onOpenAddDevice: (() -> Void)? = nil
    var onOpenHostSettings: (() -> Void)? = nil

    @State private var previewNonce: Int = 0
    @State private var stageActors: [PebbleStageActor] = []
    @State private var stageLoopID: UUID = UUID()
    @State private var tileStatusBanner: String? = nil
    @State private var probingTileID: String? = nil

    private var tileItems: [ComputerTileItem] {
        // L1 Computers Home shows your configured host plus all paired/synced Pebble Mesh computers.
        // Raw Bonjour LAN broadcasts (which include many _pebble._tcp bot-hub instances)
        // stay cleanly inside the "+" Add Computer sheet with deduplication.
        let configuredURL = RemoteClient.normalizeBaseURL(client.hostURLString)
        let configuredURLKey = configuredURL.lowercased()
        let activeNodeIDKey = client.hostInfo?.nodeId.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""

        let matchingSelfPeer = client.meshPeers.first { peer in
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

        let configuredName: String = {
            if let raw = client.hostInfo?.hostname, !raw.isEmpty {
                return raw.hasSuffix(".local") ? String(raw.dropLast(6)) : raw
            }
            if let selfPeer = matchingSelfPeer {
                return selfPeer.cleanDisplayName
            }
            if let host = URL(string: configuredURL)?.host, !host.isEmpty {
                return host == "127.0.0.1" || host == "localhost" ? "This Mac" : host
            }
            return "Mac Host"
        }()

        let configuredOS: String = {
            if let os = client.hostInfo?.os, !os.isEmpty {
                return os
            }
            if let peerOS = matchingSelfPeer?.os, !peerOS.isEmpty {
                return peerOS
            }
            return "darwin"
        }()
        let configuredPlatformHelper = MeshPeer(os: configuredOS)
        let configuredReachable = client.hostInfo != nil || client.isConnected
        let configuredOnline = configuredReachable || (matchingSelfPeer?.online ?? false)

        var items: [ComputerTileItem] = [
            ComputerTileItem(
                id: "configured-\(configuredURLKey)",
                title: configuredName,
                url: configuredURL,
                iconName: configuredPlatformHelper.iconName,
                osBadgeLabel: configuredPlatformHelper.osBadgeLabel,
                isCurrentConfigured: true,
                isOnline: configuredOnline,
                isDesktopReachable: configuredReachable,
                isMeshPeer: matchingSelfPeer != nil
            )
        ]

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

        for peer in client.meshPeers {
            if peer.isSelf == true {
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

            if (!idKey.isEmpty && seenIDs.contains(idKey))
                || (!peerIDKey.isEmpty && seenIDs.contains(peerIDKey))
                || (!peerURLKey.isEmpty && seenURLs.contains(peerURLKey)) {
                continue
            }

            if !idKey.isEmpty { seenIDs.insert(idKey) }
            if !peerIDKey.isEmpty { seenIDs.insert(peerIDKey) }
            if !peerURLKey.isEmpty { seenURLs.insert(peerURLKey) }

            let desktopReachable = !peerURLKey.isEmpty && client.reachableHostURLs.contains(peerURLKey)
            let isOnline = (peer.online ?? false) || desktopReachable

            items.append(
                ComputerTileItem(
                    id: "mesh-\(peer.id)",
                    title: peer.cleanDisplayName,
                    url: normalizedPeerURL,
                    iconName: peer.iconName,
                    osBadgeLabel: peer.osBadgeLabel,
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
        #if os(iOS)
        return [GridItem(.adaptive(minimum: 320), spacing: 14)]
        #else
        return [GridItem(.adaptive(minimum: 300, maximum: 480), spacing: 16)]
        #endif
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                if let status = client.pairingStatusMessage, !status.isEmpty {
                    pairingSuccessBanner(status)
                }

                if let banner = tileStatusBanner, !banner.isEmpty {
                    hostStatusBanner(banner)
                }

                LazyVGrid(columns: gridColumns, spacing: 14) {
                    ForEach(tileItems) { item in
                        computerScreenTile(item)
                    }
                }
            }
            .padding(16)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .background(PebbleTheme.bgPrimary.ignoresSafeArea())
        .refreshable {
            await client.refreshInfo()
            await client.refreshMeshPeers()
            previewNonce += 1
        }
        .onAppear {
            client.lanBrowser.start()
        }
        .onDisappear {
            client.lanBrowser.stop()
        }
        .task(id: offlineTileIDs) {
            await runPebbleStageLoop(offlineIDs: offlineTileIDs)
        }
        .task {
            await client.refreshInfo()
            await client.refreshMeshPeers()
        }
    }

    private var offlineTileIDs: [String] {
        tileItems.filter { !$0.isDesktopReachable }.map(\.id)
    }

    // MARK: - Clean 16:9 Screen Tile (Pebble StageDesktopGridView Style)

    private func handleTileTap(_ item: ComputerTileItem) {
        if item.isCurrentConfigured {
            tileStatusBanner = nil
            if !client.isConnected {
                client.connect()
            }
            onOpenDesktop?()
            return
        }

        guard !item.url.isEmpty else {
            tileStatusBanner = "\(item.title) is on Pebble Mesh, but has no remote desktop address yet. Start Pebble Remote Desktop on \(item.title) to connect."
            return
        }

        guard probingTileID == nil else { return }
        probingTileID = item.id
        tileStatusBanner = nil

        Task {
            let reachable = await client.probeRemoteDesktopHost(urlString: item.url)
            probingTileID = nil
            if reachable {
                if RemoteClient.normalizeBaseURL(client.hostURLString).lowercased() != item.url.lowercased() {
                    client.setHostURL(item.url)
                }
                client.connect()
                onOpenDesktop?()
            } else {
                let port = URL(string: item.url)?.port ?? 7890
                if item.isOnline {
                    tileStatusBanner = "\(item.title) is online on Pebble Mesh, but Pebble Remote Desktop isn't reachable on port \(port) yet. Start the Pebble Remote Desktop daemon on \(item.title) to stream its screen."
                } else {
                    tileStatusBanner = "\(item.title) is currently offline. Wake \(item.title) and start Pebble Remote Desktop to connect."
                }
            }
        }
    }

    private func computerScreenTile(_ item: ComputerTileItem) -> some View {
        Button {
            handleTileTap(item)
        } label: {
            ZStack(alignment: .bottom) {
                tileBackground(for: item)

                if item.isDesktopReachable, let thumbURL = previewFrameURL(for: item.url) {
                    AsyncImage(url: thumbURL) { phase in
                        switch phase {
                        case .success(let image):
                            image
                                .resizable()
                                .aspectRatio(contentMode: .fill)
                                .frame(maxWidth: .infinity, maxHeight: .infinity)
                        default:
                            EmptyView()
                        }
                    }
                }

                if !item.isDesktopReachable {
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

                HStack(spacing: 8) {
                    HStack(spacing: 6) {
                        Circle()
                            .fill(item.isOnline ? PebbleTheme.success : PebbleTheme.textMuted)
                            .frame(width: 7, height: 7)
                        Image(systemName: item.iconName)
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(PebbleTheme.textSecondary)
                        Text(item.title)
                            .font(PebbleTheme.captionFont(.semibold))
                            .foregroundStyle(PebbleTheme.textPrimary)
                            .lineLimit(1)
                    }
                    .padding(.horizontal, 11)
                    .padding(.vertical, 6)
                    .background(PebbleTheme.surfaceGlass, in: Capsule())
                    .overlay(Capsule().stroke(Color.white.opacity(0.1), lineWidth: 0.75))

                    Spacer(minLength: 4)

                    if probingTileID == item.id {
                        ProgressView()
                            .controlSize(.small)
                            .padding(.horizontal, 8)
                            .padding(.vertical, 5)
                            .background(PebbleTheme.surfaceGlass, in: Capsule())
                            .overlay(Capsule().stroke(Color.white.opacity(0.1), lineWidth: 0.75))
                    } else if !item.osBadgeLabel.isEmpty {
                        Text(item.osBadgeLabel)
                            .font(PebbleTheme.monoFont(10, weight: .semibold))
                            .foregroundStyle(PebbleTheme.textSecondary)
                            .padding(.horizontal, 9)
                            .padding(.vertical, 5)
                            .background(PebbleTheme.surfaceGlass, in: Capsule())
                            .overlay(Capsule().stroke(Color.white.opacity(0.08), lineWidth: 0.75))
                    }
                }
                .padding(10)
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
        .accessibilityLabel("\(item.title), \(item.osBadgeLabel), \(item.isOnline ? "Online" : "Offline")")
    }

    private func tileBackground(for item: ComputerTileItem) -> some View {
        ZStack {
            LinearGradient(
                colors: [Color(hex: "#151514"), Color(hex: "#0F0F0E")],
                startPoint: .top,
                endPoint: .bottom
            )
            if !item.isDesktopReachable {
                // Subtle warm stage floor line so hopping Pebbles feel grounded
                VStack {
                    Spacer()
                    Rectangle()
                        .fill(Color.white.opacity(0.035))
                        .frame(height: 1)
                        .padding(.bottom, 42)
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

        // At most 1 hopping Pebble for 1–2 offline cards, 2 for 3+ offline cards;
        // never simultaneously occupying every card.
        let desiredCount = offlineIDs.count >= 3 ? 2 : 1
        var actors: [PebbleStageActor] = (0..<desiredCount).map { idx in
            PebbleStageActor(
                id: idx,
                cardID: offlineIDs[idx % offlineIDs.count],
                xFraction: idx == 0 ? 0.62 : 0.34,
                isJumping: false,
                isVisible: true,
                size: idx == 0 ? 28 : 23,
                tiltDeg: idx == 0 ? -6 : 5
            )
        }
        withAnimation(.spring(response: 0.45, dampingFraction: 0.72)) {
            stageActors = actors
        }

        var tick = 0
        while !Task.isCancelled {
            let pauseNs = UInt64(Double.random(in: 1.9...3.4) * 1_000_000_000)
            try? await Task.sleep(nanoseconds: pauseNs)
            guard !Task.isCancelled else { break }

            let actorIdx = tick % actors.count
            tick += 1

            let shouldSwitchCard = (offlineIDs.count > 1 && Int.random(in: 0..<3) == 0)
            let shouldRestOffStage = (offlineIDs.count == 1 && Int.random(in: 0..<4) == 0)

            if shouldRestOffStage {
                // Occasionally hop off-stage briefly when there is only 1 offline card
                withAnimation(.easeIn(duration: 0.22)) {
                    actors[actorIdx].isJumping = true
                    actors[actorIdx].isVisible = false
                    stageActors = actors
                }
                try? await Task.sleep(nanoseconds: 2_200_000_000)
                guard !Task.isCancelled else { break }
                actors[actorIdx].xFraction = CGFloat.random(in: 0.24...0.78)
                withAnimation(.spring(response: 0.42, dampingFraction: 0.68)) {
                    actors[actorIdx].isVisible = true
                    actors[actorIdx].isJumping = false
                    stageActors = actors
                }
                continue
            }

            if shouldSwitchCard {
                let occupied = Set(actors.enumerated().filter { $0.offset != actorIdx }.map(\.element.cardID))
                let candidates = offlineIDs.filter { $0 != actors[actorIdx].cardID && !occupied.contains($0) }
                if let nextCard = candidates.randomElement() ?? offlineIDs.filter({ $0 != actors[actorIdx].cardID }).randomElement() {
                    // Leap out of current card
                    withAnimation(.easeIn(duration: 0.20)) {
                        actors[actorIdx].isJumping = true
                        actors[actorIdx].isVisible = false
                        stageActors = actors
                    }
                    try? await Task.sleep(nanoseconds: 260_000_000)
                    guard !Task.isCancelled else { break }
                    // Land onto another card
                    actors[actorIdx].cardID = nextCard
                    actors[actorIdx].xFraction = CGFloat.random(in: 0.24...0.78)
                    actors[actorIdx].tiltDeg = Double.random(in: -10...10)
                    withAnimation(.spring(response: 0.36, dampingFraction: 0.62)) {
                        actors[actorIdx].isVisible = true
                        actors[actorIdx].isJumping = true
                        stageActors = actors
                    }
                    try? await Task.sleep(nanoseconds: 260_000_000)
                    guard !Task.isCancelled else { break }
                    withAnimation(.spring(response: 0.34, dampingFraction: 0.66)) {
                        actors[actorIdx].isJumping = false
                        stageActors = actors
                    }
                    continue
                }
            }

            // Playful little hop within the current card
            let nextX = CGFloat.random(in: 0.22...0.80)
            let direction: Double = nextX >= actors[actorIdx].xFraction ? 8 : -8
            withAnimation(.easeOut(duration: 0.22)) {
                actors[actorIdx].isJumping = true
                actors[actorIdx].xFraction = (actors[actorIdx].xFraction + nextX) * 0.5
                actors[actorIdx].tiltDeg = direction
                stageActors = actors
            }
            try? await Task.sleep(nanoseconds: 210_000_000)
            guard !Task.isCancelled else { break }
            withAnimation(.spring(response: 0.32, dampingFraction: 0.58)) {
                actors[actorIdx].isJumping = false
                actors[actorIdx].xFraction = nextX
                actors[actorIdx].tiltDeg = Double.random(in: -5...5)
                stageActors = actors
            }
        }
    }

    private func previewFrameURL(for baseURLString: String) -> URL? {
        let trimmed = baseURLString.trimmingCharacters(in: .whitespacesAndNewlines)
            .trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        return URL(string: "\(trimmed)/api/desktop/frame?w=640&q=55&n=\(previewNonce)")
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
                    .font(.system(size: 11, weight: .bold))
                    .foregroundStyle(PebbleTheme.textMuted)
                    .frame(width: 24, height: 24)
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .background(PebbleTheme.sageSoft, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .stroke(PebbleTheme.accent.opacity(0.45), lineWidth: 1)
        )
    }

    private func hostStatusBanner(_ message: String) -> some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "info.circle.fill")
                .foregroundStyle(PebbleTheme.warning)
                .padding(.top, 1)
            Text(message)
                .font(PebbleTheme.captionFont(.medium))
                .foregroundStyle(PebbleTheme.textPrimary)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 4)
            Button {
                tileStatusBanner = nil
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 11, weight: .bold))
                    .foregroundStyle(PebbleTheme.textMuted)
                    .frame(width: 24, height: 24)
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 11)
        .background(PebbleTheme.warning.opacity(0.12), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .stroke(PebbleTheme.warning.opacity(0.35), lineWidth: 1)
        )
    }
}

// MARK: - Add Device Sheet (QR Pairing + LAN Discovery + Manual Endpoint)

struct AddDeviceSheetView: View {
    @EnvironmentObject var client: RemoteClient
    @Environment(\.dismiss) private var dismiss
    var onConnected: (() -> Void)? = nil

    @State private var urlDraft: String = ""
    #if os(iOS)
    @State private var showQRScanner: Bool = false
    #endif

    private struct HostPreset: Identifiable {
        let id: String
        let title: String
        let subtitle: String
        let url: String
        let icon: String
    }

    private let presets: [HostPreset] = [
        HostPreset(id: "lan", title: "Mac Mini LAN", subtitle: "192.168.31.86:7890", url: "http://192.168.31.86:7890", icon: "wifi"),
        HostPreset(id: "mdns", title: "Mac Mini mDNS", subtitle: "Junrongs-Mac-mini.local:7890", url: "http://Junrongs-Mac-mini.local:7890", icon: "bonjour"),
        HostPreset(id: "local", title: "Localhost", subtitle: "127.0.0.1:7890", url: "http://127.0.0.1:7890", icon: "desktopcomputer")
    ]

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 16) {
                    #if os(iOS)
                    Button {
                        showQRScanner = true
                    } label: {
                        HStack(spacing: 10) {
                            Image(systemName: "qrcode.viewfinder")
                                .font(.system(size: 18, weight: .semibold))
                            VStack(alignment: .leading, spacing: 2) {
                                Text("扫码组网 (Scan QR to Pair)")
                                    .font(PebbleTheme.headlineFont(.bold))
                                Text("Scan Mac QR code to pair & connect instantly")
                                    .font(PebbleTheme.captionFont())
                                    .opacity(0.82)
                            }
                            Spacer()
                            Image(systemName: "chevron.right")
                                .font(.system(size: 13, weight: .bold))
                                .opacity(0.75)
                        }
                        .foregroundStyle(Color(hex: "#111110"))
                        .padding(.horizontal, 18)
                        .padding(.vertical, 15)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(PebbleTheme.accent, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
                    }
                    .buttonStyle(PebblePressButtonStyle())
                    #endif

                    // Manual Endpoint
                    VStack(alignment: .leading, spacing: 10) {
                        Text("MANUAL HOST ADDRESS")
                            .font(PebbleTheme.captionFont(.semibold))
                            .foregroundStyle(PebbleTheme.textMuted)

                        HStack(spacing: 10) {
                            TextField("http://192.168.31.86:7890", text: $urlDraft)
                                .textFieldStyle(.plain)
                                .font(PebbleTheme.monoFont(13))
                                .foregroundStyle(PebbleTheme.textPrimary)
                                #if os(iOS)
                                .keyboardType(.URL)
                                .textInputAutocapitalization(.never)
                                #endif
                                .autocorrectionDisabled(true)
                                .padding(.horizontal, 12)
                                .padding(.vertical, 10)
                                .background(PebbleTheme.surfaceElevated, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                                .overlay(RoundedRectangle(cornerRadius: 10, style: .continuous).stroke(PebbleTheme.borderSubtle, lineWidth: 1))
                                .onSubmit { connectURL(urlDraft) }

                            Button {
                                connectURL(urlDraft)
                            } label: {
                                Text("Connect")
                                    .font(PebbleTheme.bodyFont(.semibold))
                                    .foregroundStyle(PebbleTheme.bgPrimary)
                                    .padding(.horizontal, 16)
                                    .padding(.vertical, 10)
                                    .background(PebbleTheme.accent, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(16)
                    .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
                    .overlay(RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous).stroke(PebbleTheme.borderSubtle, lineWidth: 1))

                    // LAN Discovery (deduplicated by host:port to avoid stale ephemeral _pebble._tcp spam)
                    let uniqueLANPeers = deduplicatedLANPeers(client.lanBrowser.peers)
                    if !uniqueLANPeers.isEmpty {
                        VStack(alignment: .leading, spacing: 10) {
                            Text("NEARBY LAN HOSTS")
                                .font(PebbleTheme.captionFont(.semibold))
                                .foregroundStyle(PebbleTheme.textMuted)

                            ForEach(uniqueLANPeers) { peer in
                                Button {
                                    connectURL(peer.urlString)
                                } label: {
                                    HStack(spacing: 12) {
                                        Image(systemName: "bonjour")
                                            .foregroundStyle(PebbleTheme.accent)
                                        VStack(alignment: .leading, spacing: 2) {
                                            Text(peer.name)
                                                .font(PebbleTheme.bodyFont(.semibold))
                                                .foregroundStyle(PebbleTheme.textPrimary)
                                            Text("\(peer.host):\(peer.port)")
                                                .font(PebbleTheme.monoFont(11))
                                                .foregroundStyle(PebbleTheme.textMuted)
                                        }
                                        Spacer()
                                        Image(systemName: "bolt.fill")
                                            .foregroundStyle(PebbleTheme.accent)
                                    }
                                    .padding(10)
                                    .background(PebbleTheme.bgSecondary, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                                }
                                .buttonStyle(.plain)
                            }
                        }
                        .padding(16)
                        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
                        .overlay(RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous).stroke(PebbleTheme.borderSubtle, lineWidth: 1))
                    }

                    // Quick Presets
                    VStack(alignment: .leading, spacing: 10) {
                        Text("QUICK PRESETS")
                            .font(PebbleTheme.captionFont(.semibold))
                            .foregroundStyle(PebbleTheme.textMuted)

                        ForEach(presets) { preset in
                            Button {
                                connectURL(preset.url)
                            } label: {
                                HStack(spacing: 12) {
                                    Image(systemName: preset.icon)
                                        .foregroundStyle(PebbleTheme.accent)
                                        .frame(width: 28)
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(preset.title)
                                            .font(PebbleTheme.bodyFont(.semibold))
                                            .foregroundStyle(PebbleTheme.textPrimary)
                                        Text(preset.subtitle)
                                            .font(PebbleTheme.monoFont(11))
                                            .foregroundStyle(PebbleTheme.textMuted)
                                    }
                                    Spacer()
                                    Image(systemName: "chevron.right")
                                        .font(.caption.bold())
                                        .foregroundStyle(PebbleTheme.textMuted)
                                }
                                .padding(10)
                                .background(PebbleTheme.bgSecondary, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(16)
                    .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
                    .overlay(RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous).stroke(PebbleTheme.borderSubtle, lineWidth: 1))
                }
                .padding(16)
            }
            .background(PebbleTheme.bgPrimary.ignoresSafeArea())
            .navigationTitle("Add Computer")
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #endif
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Done") { dismiss() }
                }
            }
        }
        #if os(iOS)
        .sheet(isPresented: $showQRScanner) {
            PebbleQRScannerSheet { _ in
                dismiss()
                onConnected?()
            }
            .environmentObject(client)
        }
        #endif
        .onAppear {
            urlDraft = client.hostURLString
            client.lanBrowser.start()
        }
    }

    private func connectURL(_ raw: String) {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        client.setHostURL(trimmed)
        client.connect()
        dismiss()
        onConnected?()
    }
}

// MARK: - This Mac (Host) & Settings View (QR Sharing + Permissions + Paired Peers)

struct ThisMacHostView: View {
    @EnvironmentObject var client: RemoteClient
    @State private var isRefreshingPeers: Bool = false
    @State private var revokingPeerID: String? = nil
    @State private var peerError: String? = nil

    var body: some View {
        ScrollView {
            VStack(spacing: 16) {
                #if os(macOS)
                PebbleQRCodeView(autoGenerateOnAppear: true)
                    .environmentObject(client)
                #endif

                if let info = client.hostInfo {
                    hostStatusCard(info)
                }

                pairedPeersCard
            }
            .padding(16)
            .frame(maxWidth: 720)
            .frame(maxWidth: .infinity)
        }
        .background(PebbleTheme.bgPrimary.ignoresSafeArea())
        .task {
            await client.refreshInfo()
            await client.refreshMeshPeers()
        }
    }

    private func hostStatusCard(_ info: HostInfo) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("HOST PERMISSIONS & STATUS")
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textMuted)
                Spacer()
                Text("\(info.os)/\(info.arch)")
                    .font(PebbleTheme.monoFont(11, weight: .semibold))
                    .foregroundStyle(PebbleTheme.accent)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
                    .background(PebbleTheme.accentSoft, in: Capsule())
            }

            VStack(alignment: .leading, spacing: 2) {
                Text(info.hostname.isEmpty ? "Local Host" : info.hostname)
                    .font(PebbleTheme.headlineFont(.bold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                if !info.nodeId.isEmpty {
                    Text("Node ID: \(info.nodeId)")
                        .font(PebbleTheme.monoFont(11))
                        .foregroundStyle(PebbleTheme.textMuted)
                }
            }

            HStack(spacing: 8) {
                permissionBadge(title: "Screen Recording", granted: info.permissions.screenRecording)
                permissionBadge(title: "Accessibility", granted: info.permissions.accessibility)
            }
        }
        .padding(16)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous).stroke(PebbleTheme.borderSubtle, lineWidth: 1))
    }

    private func permissionBadge(title: String, granted: Bool) -> some View {
        HStack(spacing: 6) {
            Image(systemName: granted ? "checkmark.shield.fill" : "exclamationmark.shield.fill")
                .font(.caption)
            Text(title)
                .font(PebbleTheme.captionFont(.semibold))
        }
        .foregroundStyle(granted ? PebbleTheme.success : PebbleTheme.warning)
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .background((granted ? PebbleTheme.success : PebbleTheme.warning).opacity(0.14), in: Capsule())
    }

    private var pairedPeersCard: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                Image(systemName: "link.circle.fill")
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundStyle(PebbleTheme.accent)
                Text("Paired Mesh Devices")
                    .font(PebbleTheme.headlineFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                Spacer()
                Text("\(client.pairedPeers.count)")
                    .font(PebbleTheme.monoFont(11, weight: .semibold))
                    .foregroundStyle(PebbleTheme.accent)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
                    .background(PebbleTheme.accentSoft, in: Capsule())

                Button {
                    Task {
                        isRefreshingPeers = true
                        peerError = nil
                        await client.refreshMeshPeers()
                        isRefreshingPeers = false
                    }
                } label: {
                    if isRefreshingPeers {
                        ProgressView().controlSize(.small).frame(width: 28, height: 28)
                    } else {
                        Image(systemName: "arrow.clockwise")
                            .font(.system(size: 12, weight: .semibold))
                            .foregroundStyle(PebbleTheme.textSecondary)
                            .frame(width: 28, height: 28)
                    }
                }
                .background(PebbleTheme.surfaceElevated, in: Circle())
                .buttonStyle(.plain)
            }

            if let peerError, !peerError.isEmpty {
                Text(peerError)
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(PebbleTheme.danger)
            }

            if client.pairedPeers.isEmpty {
                Text("No paired mesh devices yet. Scan the QR code to pair your phone, tablet, or Mac.")
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(PebbleTheme.textMuted)
                    .padding(12)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(PebbleTheme.bgSecondary, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
            } else {
                VStack(spacing: 8) {
                    ForEach(client.pairedPeers) { peer in
                        HStack(spacing: 10) {
                            Image(systemName: peer.iconName)
                                .font(.system(size: 15, weight: .semibold))
                                .foregroundStyle(PebbleTheme.accent)
                                .frame(width: 34, height: 34)
                                .background(PebbleTheme.accentSoft, in: RoundedRectangle(cornerRadius: 10, style: .continuous))

                            VStack(alignment: .leading, spacing: 2) {
                                HStack(spacing: 6) {
                                    if let online = peer.online {
                                        Circle()
                                            .fill(online ? PebbleTheme.success : PebbleTheme.textMuted)
                                            .frame(width: 6, height: 6)
                                    }
                                    Text(peer.cleanDisplayName)
                                        .font(PebbleTheme.bodyFont(.semibold))
                                        .foregroundStyle(PebbleTheme.textPrimary)
                                        .lineLimit(1)
                                }
                                Text(peer.displayPlatform)
                                    .font(PebbleTheme.monoFont(11))
                                    .foregroundStyle(PebbleTheme.textSecondary)
                            }
                            Spacer()
                            if peer.isSelf == true {
                                Text("This Host")
                                    .font(PebbleTheme.captionFont(.semibold))
                                    .foregroundStyle(PebbleTheme.accent)
                                    .padding(.horizontal, 10)
                                    .padding(.vertical, 6)
                                    .background(PebbleTheme.accentSoft, in: Capsule())
                            } else {
                                Button(role: .destructive) {
                                    revokePeer(peer)
                                } label: {
                                    if revokingPeerID == peer.id {
                                        ProgressView().controlSize(.small).frame(width: 52, height: 26)
                                    } else {
                                        Text("Revoke")
                                            .font(PebbleTheme.captionFont(.semibold))
                                            .foregroundStyle(PebbleTheme.danger)
                                            .padding(.horizontal, 10)
                                            .padding(.vertical, 6)
                                            .background(PebbleTheme.danger.opacity(0.14), in: Capsule())
                                    }
                                }
                                .buttonStyle(.plain)
                                .disabled(revokingPeerID != nil)
                            }
                        }
                        .padding(10)
                        .background(PebbleTheme.bgSecondary, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                    }
                }
            }
        }
        .padding(16)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous).stroke(PebbleTheme.borderSubtle, lineWidth: 1))
    }

    private func revokePeer(_ peer: MeshPeer) {
        revokingPeerID = peer.id
        peerError = nil
        Task {
            do {
                try await client.revokeMeshPeer(id: peer.id)
            } catch {
                peerError = error.localizedDescription
            }
            revokingPeerID = nil
        }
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
}

private struct PebbleStageOverlay: View {
    let actors: [PebbleStageActor]

    var body: some View {
        GeometryReader { geo in
            ZStack {
                ForEach(actors) { actor in
                    let floorY = geo.size.height - 46
                    let posX = max(36, min(geo.size.width - 36, geo.size.width * actor.xFraction))
                    let jumpOffset: CGFloat = actor.isJumping ? -26 : 0

                    ZStack {
                        // Soft ground shadow that shrinks & fades while Pebble hops
                        Ellipse()
                            .fill(Color.black.opacity(actor.isJumping ? 0.16 : 0.38))
                            .frame(
                                width: actor.size * (actor.isJumping ? 0.58 : 0.92),
                                height: actor.size * 0.22
                            )
                            .position(x: posX, y: floorY + actor.size * 0.44)
                            .opacity(actor.isVisible ? 1 : 0)

                        PebbleMascotView(size: actor.size, mood: .idle)
                            .rotationEffect(.degrees(actor.tiltDeg))
                            .scaleEffect(
                                x: actor.isJumping ? 0.92 : 1.04,
                                y: actor.isJumping ? 1.10 : 0.96
                            )
                            .position(x: posX, y: floorY + jumpOffset)
                            .opacity(actor.isVisible ? 1 : 0)
                            .scaleEffect(actor.isVisible ? 1.0 : 0.45)
                    }
                }
            }
        }
        .allowsHitTesting(false)
    }
}

private func deduplicatedLANPeers(_ peers: [LANDiscoveredPeer]) -> [LANDiscoveredPeer] {
    var seen = Set<String>()
    var result: [LANDiscoveredPeer] = []
    for peer in peers {
        let hostKey = "\(peer.host.lowercased()):\(peer.port)"
        if seen.insert(hostKey).inserted {
            result.append(peer)
        }
    }
    return result
}
