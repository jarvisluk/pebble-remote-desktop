import SwiftUI
import PebbleDesktopKit
#if os(iOS)
import UIKit
#else
import AppKit
#endif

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
    var onOpenAddDevice: (() -> Void)? = nil
    var onOpenHostSettings: (() -> Void)? = nil

    @State private var stageActors: [PebbleStageActor] = []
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

        let configuredPeerID = (matchingSelfPeer?.id.isEmpty == false) ? matchingSelfPeer!.id : "local"
        var items: [ComputerTileItem] = [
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
            let rawDesktopTarget = peer.desktopTarget?.trimmingCharacters(in: .whitespacesAndNewlines)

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
            await client.refreshMeshThumbnails()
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
            await client.refreshMeshThumbnails()

            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 10_000_000_000)
                guard !Task.isCancelled else { break }
                await client.refreshMeshThumbnails()
            }
        }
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
                    tileStatusBanner = "\(item.title) is online, but Pebble Remote Desktop isn't reachable on port \(port) yet."
                } else {
                    tileStatusBanner = "\(item.title) is currently offline. Wake \(item.title) and start Pebble Remote Desktop to connect."
                }
            }
        }
    }

    private func thumbnailData(for item: ComputerTileItem) -> Data? {
        if let data = client.peerThumbnails[item.peerID] {
            return data
        }
        if item.isCurrentConfigured, let localData = client.peerThumbnails["local"] {
            return localData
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
        let liveImage = item.isOnline ? thumbnailData(for: item).flatMap(Self.decodedImage(from:)) : nil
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
                        Spacer()
                        HStack(spacing: 5) {
                            Circle()
                                .fill(item.isOnline ? PebbleTheme.success : PebbleTheme.textMuted)
                                .frame(width: 6, height: 6)
                            Text(statusText)
                                .font(PebbleTheme.monoFont(9, weight: .bold))
                                .foregroundStyle(item.isOnline ? PebbleTheme.textPrimary : PebbleTheme.textMuted)
                        }
                        .padding(.horizontal, 8)
                        .padding(.vertical, 4)
                        .background(PebbleTheme.surfaceGlass, in: Capsule())
                        .overlay(Capsule().stroke(Color.white.opacity(0.1), lineWidth: 0.75))
                    }
                    .padding(10)

                    Spacer()

                    HStack(spacing: 8) {
                        HStack(spacing: 6) {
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
        #if os(iOS)
        guard let uiImage = UIImage(data: data) else { return nil }
        return Image(uiImage: uiImage)
        #else
        guard let nsImage = NSImage(data: data) else { return nil }
        return Image(nsImage: nsImage)
        #endif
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
                                Text(peer.osBadgeLabel.isEmpty ? peer.displayPlatform : peer.osBadgeLabel)
                                    .font(PebbleTheme.monoFont(11))
                                    .foregroundStyle(PebbleTheme.textSecondary)
                            }
                            Spacer()
                            if peer.isSelf == true {
                                Text(peer.online == false ? "OFFLINE" : "LIVE")
                                    .font(PebbleTheme.monoFont(10, weight: .bold))
                                    .foregroundStyle(peer.online == false ? PebbleTheme.textMuted : PebbleTheme.success)
                                    .padding(.horizontal, 10)
                                    .padding(.vertical, 6)
                                    .background((peer.online == false ? PebbleTheme.surfaceElevated : PebbleTheme.success.opacity(0.14)), in: Capsule())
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

                        PebbleMascotView(size: actor.size, mood: .idle)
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
