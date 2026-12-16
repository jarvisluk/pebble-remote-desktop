import SwiftUI
import PebbleDesktopKit

struct HostConnectView: View {
    @EnvironmentObject var client: RemoteClient
    var onOpenDesktop: (() -> Void)? = nil

    @State private var urlDraft: String = ""
    @State private var isRefreshing: Bool = false
    @State private var isRefreshingPeers: Bool = false
    @State private var revokingPeerID: String? = nil
    @State private var peerError: String? = nil
    @State private var isManualExpanded: Bool = false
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
        HostPreset(
            id: "lan",
            title: "Mac Mini LAN",
            subtitle: "192.168.31.86:7890",
            url: "http://192.168.31.86:7890",
            icon: "wifi"
        ),
        HostPreset(
            id: "mdns",
            title: "Mac Mini mDNS",
            subtitle: "Junrongs-Mac-mini.local:7890",
            url: "http://Junrongs-Mac-mini.local:7890",
            icon: "bonjour"
        ),
        HostPreset(
            id: "local",
            title: "Localhost",
            subtitle: "127.0.0.1:7890",
            url: "http://127.0.0.1:7890",
            icon: "desktopcomputer"
        )
    ]

    var body: some View {
        ScrollView {
            VStack(spacing: 16) {
                #if os(iOS)
                scanQRPrimaryButton
                #endif

                if let status = client.pairingStatusMessage, !status.isEmpty {
                    pairingSuccessBanner(status)
                }

                heroCard

                #if os(macOS)
                PebbleQRCodeView(autoGenerateOnAppear: true)
                    .environmentObject(client)
                #endif

                pairedPeersCard

                lanDiscoveryCard

                #if os(iOS)
                collapsibleManualSection
                #else
                customConnectionCard
                presetsCard
                #endif

                if let info = client.hostInfo {
                    hostInfoCard(info)
                }
            }
            .padding(16)
            #if os(iOS)
            .padding(.bottom, 84)
            #endif
            .frame(maxWidth: 720)
            .frame(maxWidth: .infinity)
        }
        .background(PebbleTheme.bgPrimary.ignoresSafeArea())
        #if os(iOS)
        .sheet(isPresented: $showQRScanner) {
            PebbleQRScannerSheet { _ in
                urlDraft = client.hostURLString
            }
            .environmentObject(client)
        }
        #endif
        .onAppear {
            if urlDraft.isEmpty {
                urlDraft = client.hostURLString
            }
            client.lanBrowser.start()
        }
        .onDisappear {
            client.lanBrowser.stop()
        }
        .task {
            await client.refreshMeshPeers()
        }
        .onChange(of: client.hostURLString) { _, newValue in
            if urlDraft != newValue {
                urlDraft = newValue
            }
        }
    }

    // MARK: - iOS Primary QR Pairing CTA

    #if os(iOS)
    private var scanQRPrimaryButton: some View {
        Button {
            showQRScanner = true
        } label: {
            HStack(spacing: 10) {
                Image(systemName: "qrcode.viewfinder")
                    .font(.system(size: 18, weight: .semibold))
                VStack(alignment: .leading, spacing: 1) {
                    Text("扫码组网 (Scan QR to Pair)")
                        .font(PebbleTheme.headlineFont(.bold))
                        .lineLimit(1)
                    Text("Scan Mac QR code to pair & connect instantly")
                        .font(PebbleTheme.captionFont(.medium))
                        .opacity(0.82)
                        .lineLimit(1)
                }
                Spacer(minLength: 4)
                Image(systemName: "chevron.right")
                    .font(.system(size: 13, weight: .bold))
                    .opacity(0.75)
            }
            .foregroundStyle(Color(hex: "#111110"))
            .padding(.horizontal, 18)
            .padding(.vertical, 15)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(PebbleTheme.accent, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                    .stroke(Color.white.opacity(0.18), lineWidth: 1)
            )
            .shadow(color: PebbleTheme.accent.opacity(0.24), radius: 12, y: 4)
        }
        .buttonStyle(PebblePressButtonStyle())
    }
    #endif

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

    // MARK: - Hero Card

    private var heroCard: some View {
        VStack(spacing: 14) {
            PebbleMascotView(
                size: 64,
                mood: client.isConnected ? .connected : (client.connectionError != nil ? .error : .idle)
            )

            VStack(spacing: 4) {
                Text(client.isConnected ? "Connected to Host" : "Pebble Remote Desktop")
                    .font(PebbleTheme.titleFont(.bold))
                    .foregroundStyle(PebbleTheme.textPrimary)

                Text(client.hostURLString)
                    .font(PebbleTheme.monoFont(12))
                    .foregroundStyle(PebbleTheme.textSecondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }

            if let err = client.connectionError, !err.isEmpty {
                HStack(spacing: 6) {
                    Image(systemName: "exclamationmark.triangle.fill")
                    Text(err)
                        .lineLimit(2)
                }
                .font(PebbleTheme.captionFont())
                .foregroundStyle(PebbleTheme.danger)
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(PebbleTheme.danger.opacity(0.14), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            }

            HStack(spacing: 10) {
                Button {
                    if client.isConnected {
                        client.disconnect()
                    } else {
                        connectToDraft()
                    }
                } label: {
                    HStack(spacing: 6) {
                        Image(systemName: client.isConnected ? "bolt.slash.fill" : "bolt.fill")
                        Text(client.isConnected ? "Disconnect" : "Connect")
                            .font(PebbleTheme.bodyFont(.semibold))
                            .lineLimit(1)
                    }
                    .foregroundStyle(client.isConnected ? PebbleTheme.textPrimary : PebbleTheme.bgPrimary)
                    .padding(.horizontal, 16)
                    .padding(.vertical, 10)
                    .background(
                        client.isConnected ? PebbleTheme.surfaceElevated : PebbleTheme.accent,
                        in: Capsule()
                    )
                    .overlay(
                        Capsule().stroke(client.isConnected ? PebbleTheme.borderSubtle : Color.clear, lineWidth: 1)
                    )
                }
                .buttonStyle(PebblePressButtonStyle())

                if let onOpenDesktop {
                    Button {
                        if !client.isConnected {
                            connectToDraft()
                        }
                        onOpenDesktop()
                    } label: {
                        HStack(spacing: 6) {
                            Image(systemName: "display")
                            Text("Desktop")
                                .font(PebbleTheme.bodyFont(.semibold))
                                .lineLimit(1)
                        }
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 10)
                        .background(PebbleTheme.surfaceElevated, in: Capsule())
                        .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
                    }
                    .buttonStyle(PebblePressButtonStyle())
                }

                Button {
                    Task {
                        isRefreshing = true
                        await client.refreshInfo()
                        await client.refreshVault()
                        await client.refreshAudit()
                        await client.refreshMeshPeers()
                        isRefreshing = false
                    }
                } label: {
                    if isRefreshing {
                        ProgressView()
                            .controlSize(.small)
                            .frame(width: 36, height: 36)
                    } else {
                        Image(systemName: "arrow.clockwise")
                            .font(.system(size: 14, weight: .semibold))
                            .foregroundStyle(PebbleTheme.textSecondary)
                            .frame(width: 36, height: 36)
                    }
                }
                .background(PebbleTheme.surfaceElevated, in: Circle())
                .overlay(Circle().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
                .buttonStyle(PebblePressButtonStyle())
                .help("Refresh Host Info")
            }
        }
        .padding(18)
        .frame(maxWidth: .infinity)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
    }

    // MARK: - Paired Peers Card

    private var pairedPeersCard: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                Image(systemName: "link.circle.fill")
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundStyle(PebbleTheme.accent)
                Text("已配对设备 (Paired Peers)")
                    .font(PebbleTheme.headlineFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .lineLimit(1)

                Spacer(minLength: 6)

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
                        ProgressView()
                            .controlSize(.small)
                            .frame(width: 28, height: 28)
                    } else {
                        Image(systemName: "arrow.clockwise")
                            .font(.system(size: 12, weight: .semibold))
                            .foregroundStyle(PebbleTheme.textSecondary)
                            .frame(width: 28, height: 28)
                    }
                }
                .background(PebbleTheme.surfaceElevated, in: Circle())
                .overlay(Circle().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
                .buttonStyle(.plain)
                .help("Refresh Paired Devices")
            }

            if let peerError, !peerError.isEmpty {
                Text(peerError)
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(PebbleTheme.danger)
            }

            if client.pairedPeers.isEmpty {
                HStack(spacing: 10) {
                    Image(systemName: "person.2.slash")
                        .font(.system(size: 16))
                        .foregroundStyle(PebbleTheme.textMuted)
                    Text("No paired mesh devices yet. Scan the QR code to add your phone, tablet, or Mac.")
                        .font(PebbleTheme.captionFont())
                        .foregroundStyle(PebbleTheme.textMuted)
                }
                .padding(12)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(PebbleTheme.bgSecondary, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
            } else {
                VStack(spacing: 8) {
                    ForEach(client.pairedPeers) { peer in
                        HStack(spacing: 10) {
                            Image(systemName: peer.iconName)
                                .font(.system(size: 16, weight: .semibold))
                                .foregroundStyle(PebbleTheme.accent)
                                .frame(width: 34, height: 34)
                                .background(PebbleTheme.accentSoft, in: RoundedRectangle(cornerRadius: 10, style: .continuous))

                            VStack(alignment: .leading, spacing: 2) {
                                Text(peer.deviceName.isEmpty ? peer.peerId : peer.deviceName)
                                    .font(PebbleTheme.bodyFont(.semibold))
                                    .foregroundStyle(PebbleTheme.textPrimary)
                                    .lineLimit(1)
                                HStack(spacing: 6) {
                                    Text(peer.displayPlatform)
                                        .font(PebbleTheme.monoFont(11))
                                        .foregroundStyle(PebbleTheme.textSecondary)
                                    if !peer.peerId.isEmpty {
                                        Text("· \(peer.peerId)")
                                            .font(PebbleTheme.monoFont(11))
                                            .foregroundStyle(PebbleTheme.textMuted)
                                            .lineLimit(1)
                                            .truncationMode(.middle)
                                    }
                                }
                            }

                            Spacer(minLength: 6)

                            Button(role: .destructive) {
                                revokePeer(peer)
                            } label: {
                                if revokingPeerID == peer.id {
                                    ProgressView()
                                        .controlSize(.small)
                                        .frame(width: 56, height: 28)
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
                        .overlay(
                            RoundedRectangle(cornerRadius: 12, style: .continuous)
                                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                        )
                    }
                }
            }
        }
        .padding(16)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
    }

    // MARK: - Bonjour / mDNS LAN Discovery Card

    private var lanDiscoveryCard: some View {
        let peers = client.lanBrowser.peers
        return Group {
            if !peers.isEmpty {
                VStack(alignment: .leading, spacing: 10) {
                    HStack(spacing: 8) {
                        Image(systemName: "bonjour")
                            .font(.system(size: 14, weight: .semibold))
                            .foregroundStyle(PebbleTheme.accent)
                        Text("LAN DISCOVERY")
                            .font(PebbleTheme.captionFont(.semibold))
                            .foregroundStyle(PebbleTheme.textMuted)
                        Spacer()
                        Text("\(peers.count)")
                            .font(PebbleTheme.monoFont(11, weight: .semibold))
                            .foregroundStyle(PebbleTheme.accent)
                            .padding(.horizontal, 8)
                            .padding(.vertical, 2)
                            .background(PebbleTheme.accentSoft, in: Capsule())
                    }

                    ForEach(peers) { peer in
                        let isSelected = client.hostURLString == peer.urlString
                        Button {
                            urlDraft = peer.urlString
                            client.setHostURL(peer.urlString)
                            client.connect()
                            onOpenDesktop?()
                        } label: {
                            HStack(spacing: 12) {
                                Image(systemName: "desktopcomputer")
                                    .font(.system(size: 15, weight: .semibold))
                                    .foregroundStyle(isSelected ? PebbleTheme.accent : PebbleTheme.textSecondary)
                                    .frame(width: 34, height: 34)
                                    .background(
                                        isSelected ? PebbleTheme.accentSoft : PebbleTheme.surfaceElevated,
                                        in: RoundedRectangle(cornerRadius: 10, style: .continuous)
                                    )
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(peer.name)
                                        .font(PebbleTheme.bodyFont(.semibold))
                                        .foregroundStyle(PebbleTheme.textPrimary)
                                        .lineLimit(1)
                                    Text("\(peer.host):\(peer.port)")
                                        .font(PebbleTheme.monoFont(11))
                                        .foregroundStyle(PebbleTheme.textMuted)
                                }
                                Spacer()
                                Image(systemName: isSelected ? "checkmark.circle.fill" : "bolt.fill")
                                    .foregroundStyle(PebbleTheme.accent)
                            }
                            .padding(10)
                            .background(PebbleTheme.bgSecondary, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                            .overlay(
                                RoundedRectangle(cornerRadius: 12, style: .continuous)
                                    .stroke(isSelected ? PebbleTheme.accent.opacity(0.6) : PebbleTheme.borderSubtle, lineWidth: 1)
                            )
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(16)
                .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                        .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                )
            }
        }
    }

    // MARK: - iOS Collapsible Manual / LAN Presets

    #if os(iOS)
    private var collapsibleManualSection: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                withAnimation(.easeOut(duration: 0.2)) {
                    isManualExpanded.toggle()
                }
            } label: {
                HStack(spacing: 10) {
                    Image(systemName: "slider.horizontal.3")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(PebbleTheme.accent)
                    VStack(alignment: .leading, spacing: 2) {
                        Text("手动输入 / 局域网预设")
                            .font(PebbleTheme.headlineFont(.semibold))
                            .foregroundStyle(PebbleTheme.textPrimary)
                        Text("Manual Host URL, LAN Presets & Target FPS")
                            .font(PebbleTheme.captionFont(.regular))
                            .foregroundStyle(PebbleTheme.textMuted)
                            .lineLimit(1)
                    }
                    Spacer()
                    Image(systemName: isManualExpanded ? "chevron.up" : "chevron.down")
                        .font(.system(size: 12, weight: .bold))
                        .foregroundStyle(PebbleTheme.textMuted)
                }
                .padding(16)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if isManualExpanded {
                VStack(spacing: 14) {
                    Divider().overlay(PebbleTheme.borderSubtle)
                    customConnectionInner
                    Divider().overlay(PebbleTheme.borderSubtle)
                    presetsInner
                }
                .padding(.horizontal, 16)
                .padding(.bottom, 16)
            }
        }
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
    }
    #endif

    // MARK: - Custom URL Input

    private var customConnectionCard: some View {
        customConnectionInner
            .padding(16)
            .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                    .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
            )
    }

    private var customConnectionInner: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("HOST ENDPOINT")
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
                    .overlay(
                        RoundedRectangle(cornerRadius: 10, style: .continuous)
                            .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                    )
                    .onSubmit {
                        connectToDraft()
                    }

                Button {
                    connectToDraft()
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

            HStack {
                Text("Target FPS")
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(PebbleTheme.textSecondary)
                Spacer()
                Picker("Target FPS", selection: $client.targetFPS) {
                    Text("10 FPS").tag(10)
                    Text("15 FPS").tag(15)
                    Text("24 FPS").tag(24)
                    Text("30 FPS").tag(30)
                }
                .pickerStyle(.segmented)
                .frame(maxWidth: 260)
            }
            .padding(.top, 4)
        }
    }

    // MARK: - Quick Presets

    private var presetsCard: some View {
        presetsInner
            .padding(16)
            .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                    .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
            )
    }

    private var presetsInner: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("QUICK PRESETS")
                .font(PebbleTheme.captionFont(.semibold))
                .foregroundStyle(PebbleTheme.textMuted)

            ForEach(presets) { preset in
                let isSelected = client.hostURLString == preset.url
                Button {
                    urlDraft = preset.url
                    client.setHostURL(preset.url)
                    client.connect()
                } label: {
                    HStack(spacing: 12) {
                        Image(systemName: preset.icon)
                            .font(.system(size: 16, weight: .semibold))
                            .foregroundStyle(isSelected ? PebbleTheme.accent : PebbleTheme.textSecondary)
                            .frame(width: 34, height: 34)
                            .background(
                                isSelected ? PebbleTheme.accentSoft : PebbleTheme.surfaceElevated,
                                in: RoundedRectangle(cornerRadius: 10, style: .continuous)
                            )

                        VStack(alignment: .leading, spacing: 2) {
                            Text(preset.title)
                                .font(PebbleTheme.bodyFont(.semibold))
                                .foregroundStyle(PebbleTheme.textPrimary)
                            Text(preset.subtitle)
                                .font(PebbleTheme.monoFont(12))
                                .foregroundStyle(PebbleTheme.textMuted)
                        }

                        Spacer()

                        if isSelected {
                            Image(systemName: "checkmark.circle.fill")
                                .foregroundStyle(PebbleTheme.accent)
                        } else {
                            Image(systemName: "chevron.right")
                                .font(.caption.bold())
                                .foregroundStyle(PebbleTheme.textMuted)
                        }
                    }
                    .padding(10)
                    .background(PebbleTheme.bgSecondary, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                    .overlay(
                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                            .stroke(isSelected ? PebbleTheme.accent.opacity(0.6) : PebbleTheme.borderSubtle, lineWidth: 1)
                    )
                }
                .buttonStyle(.plain)
            }
        }
    }

    // MARK: - Live Host Info Card

    private func hostInfoCard(_ info: HostInfo) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("LIVE HOST TELEMETRY")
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

            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text(info.hostname.isEmpty ? "Unknown Host" : info.hostname)
                        .font(PebbleTheme.headlineFont(.bold))
                        .foregroundStyle(PebbleTheme.textPrimary)
                    if !info.nodeId.isEmpty {
                        Text("Node ID: \(info.nodeId)")
                            .font(PebbleTheme.monoFont(11))
                            .foregroundStyle(PebbleTheme.textMuted)
                    }
                }
                Spacer()
            }

            HStack(spacing: 8) {
                permissionBadge(
                    title: "Screen Recording",
                    granted: info.permissions.screenRecording
                )
                permissionBadge(
                    title: "Accessibility",
                    granted: info.permissions.accessibility
                )
            }

            if !info.displays.isEmpty {
                VStack(alignment: .leading, spacing: 6) {
                    Text("Displays (\(info.displays.count))")
                        .font(PebbleTheme.captionFont(.semibold))
                        .foregroundStyle(PebbleTheme.textSecondary)

                    ForEach(info.displays) { disp in
                        HStack {
                            Image(systemName: disp.primary ? "display" : "rectangle.on.rectangle")
                                .foregroundStyle(PebbleTheme.accent)
                            Text(disp.name)
                                .font(PebbleTheme.bodyFont(.medium))
                                .foregroundStyle(PebbleTheme.textPrimary)
                            if disp.primary {
                                Text("Primary")
                                    .font(PebbleTheme.captionFont(.semibold))
                                    .foregroundStyle(PebbleTheme.accent)
                                    .padding(.horizontal, 6)
                                    .padding(.vertical, 2)
                                    .background(PebbleTheme.accentSoft, in: Capsule())
                            }
                            Spacer()
                            Text("\(disp.width)×\(disp.height)")
                                .font(PebbleTheme.monoFont(12))
                                .foregroundStyle(PebbleTheme.textMuted)
                        }
                        .padding(8)
                        .background(PebbleTheme.bgSecondary, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                    }
                }
            }
        }
        .padding(16)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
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
        .background(
            (granted ? PebbleTheme.success : PebbleTheme.warning).opacity(0.14),
            in: Capsule()
        )
    }

    private func connectToDraft() {
        client.setHostURL(urlDraft)
        client.connect()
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
