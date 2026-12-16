import SwiftUI
import PebbleDesktopKit

// MARK: - Plan A: L1 Computers Home (Clean 16:9 Screen Tile Wall)

struct ComputerTileItem: Identifiable, Hashable {
    let id: String
    let title: String
    let url: String
    let isCurrentConfigured: Bool
    let isReachable: Bool
}

struct HostConnectView: View {
    @EnvironmentObject var client: RemoteClient
    var onOpenDesktop: (() -> Void)? = nil
    var onOpenAddDevice: (() -> Void)? = nil
    var onOpenHostSettings: (() -> Void)? = nil

    @State private var previewNonce: Int = 0

    private var tileItems: [ComputerTileItem] {
        var items: [ComputerTileItem] = []
        var seenURLs = Set<String>()

        let configuredURL = client.hostURLString
        let configuredName: String = {
            if let raw = client.hostInfo?.hostname, !raw.isEmpty {
                return raw.hasSuffix(".local") ? String(raw.dropLast(6)) : raw
            }
            if let host = URL(string: configuredURL)?.host, !host.isEmpty {
                return host == "127.0.0.1" || host == "localhost" ? "This Mac" : host
            }
            return "Mac Host"
        }()

        items.append(
            ComputerTileItem(
                id: "configured-\(configuredURL)",
                title: configuredName,
                url: configuredURL,
                isCurrentConfigured: true,
                isReachable: client.hostInfo != nil || client.isConnected
            )
        )
        seenURLs.insert(configuredURL.lowercased())

        for peer in client.lanBrowser.peers {
            let key = peer.urlString.lowercased()
            guard seenURLs.insert(key).inserted else { continue }
            let cleanName = peer.name.hasSuffix(".local") ? String(peer.name.dropLast(6)) : peer.name
            items.append(
                ComputerTileItem(
                    id: "lan-\(peer.id)",
                    title: cleanName.isEmpty ? peer.host : cleanName,
                    url: peer.urlString,
                    isCurrentConfigured: false,
                    isReachable: true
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
        .task {
            await client.refreshInfo()
            await client.refreshMeshPeers()
        }
    }

    // MARK: - Clean 16:9 Screen Tile (Pebble StageDesktopGridView Style)

    private func computerScreenTile(_ item: ComputerTileItem) -> some View {
        Button {
            if client.hostURLString != item.url {
                client.setHostURL(item.url)
            }
            client.connect()
            onOpenDesktop?()
        } label: {
            ZStack(alignment: .bottom) {
                tileBackground(for: item)

                if item.isReachable, let thumbURL = previewFrameURL(for: item.url) {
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

                if !item.isReachable {
                    VStack(spacing: 8) {
                        PebbleMascotView(size: 38, mood: client.connectionError != nil ? .error : .idle)
                        Text(client.connectionError != nil ? "Host Unreachable" : "Tap to Connect")
                            .font(PebbleTheme.captionFont(.semibold))
                            .foregroundStyle(PebbleTheme.textSecondary)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                }

                LinearGradient(
                    colors: [Color.clear, Color.black.opacity(0.62)],
                    startPoint: .top,
                    endPoint: .bottom
                )
                .frame(height: 62)
                .allowsHitTesting(false)

                HStack(spacing: 8) {
                    HStack(spacing: 6) {
                        Circle()
                            .fill(item.isReachable ? PebbleTheme.success : PebbleTheme.textMuted)
                            .frame(width: 7, height: 7)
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
                }
                .padding(10)
            }
            .aspectRatio(16.0 / 9.0, contentMode: .fit)
            .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 16, style: .continuous)
                    .stroke(Color.white.opacity(0.09), lineWidth: 1)
            )
            .contentShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
        }
        .buttonStyle(PebblePressButtonStyle())
        .accessibilityLabel("\(item.title), \(item.isReachable ? "Online" : "Offline")")
    }

    private func tileBackground(for item: ComputerTileItem) -> some View {
        ZStack {
            LinearGradient(
                colors: item.isReachable
                    ? [Color(hex: "#0d1715"), Color(hex: "#101824"), Color(hex: "#151320")]
                    : [PebbleTheme.surfaceCard, PebbleTheme.bgSecondary],
                startPoint: .topLeading,
                endPoint: .bottomTrailing
            )
            if item.isReachable {
                RadialGradient(
                    colors: [PebbleTheme.accent.opacity(0.22), Color.clear],
                    center: .topLeading,
                    startRadius: 8,
                    endRadius: 220
                )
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

                    // LAN Discovery
                    if !client.lanBrowser.peers.isEmpty {
                        VStack(alignment: .leading, spacing: 10) {
                            Text("NEARBY LAN HOSTS")
                                .font(PebbleTheme.captionFont(.semibold))
                                .foregroundStyle(PebbleTheme.textMuted)

                            ForEach(client.lanBrowser.peers) { peer in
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
                                Text(peer.deviceName.isEmpty ? peer.peerId : peer.deviceName)
                                    .font(PebbleTheme.bodyFont(.semibold))
                                    .foregroundStyle(PebbleTheme.textPrimary)
                                    .lineLimit(1)
                                Text(peer.displayPlatform)
                                    .font(PebbleTheme.monoFont(11))
                                    .foregroundStyle(PebbleTheme.textSecondary)
                            }
                            Spacer()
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
