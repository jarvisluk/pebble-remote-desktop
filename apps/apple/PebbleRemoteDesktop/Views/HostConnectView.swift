import SwiftUI

struct HostConnectView: View {
    @EnvironmentObject var client: RemoteClient
    var onOpenDesktop: (() -> Void)? = nil

    @State private var urlDraft: String = ""
    @State private var isRefreshing: Bool = false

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
                heroCard
                customConnectionCard
                presetsCard
                if let info = client.hostInfo {
                    hostInfoCard(info)
                }
            }
            .padding(16)
            .frame(maxWidth: 720)
            .frame(maxWidth: .infinity)
        }
        .background(PebbleTheme.bgPrimary.ignoresSafeArea())
        .onAppear {
            if urlDraft.isEmpty {
                urlDraft = client.hostURLString
            }
        }
        .onChange(of: client.hostURLString) { _, newValue in
            if urlDraft != newValue {
                urlDraft = newValue
            }
        }
    }

    // MARK: - Hero Card

    private var heroCard: some View {
        VStack(spacing: 14) {
            PebbleMascotView(
                size: 68,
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
                    }
                    .foregroundStyle(client.isConnected ? PebbleTheme.textPrimary : PebbleTheme.bgPrimary)
                    .padding(.horizontal, 18)
                    .padding(.vertical, 10)
                    .background(
                        client.isConnected ? PebbleTheme.surfaceElevated : PebbleTheme.accent,
                        in: Capsule()
                    )
                    .overlay(
                        Capsule().stroke(client.isConnected ? PebbleTheme.borderSubtle : Color.clear, lineWidth: 1)
                    )
                }
                .buttonStyle(.plain)

                if let onOpenDesktop {
                    Button {
                        if !client.isConnected {
                            connectToDraft()
                        }
                        onOpenDesktop()
                    } label: {
                        HStack(spacing: 6) {
                            Image(systemName: "display")
                            Text("Open Desktop")
                                .font(PebbleTheme.bodyFont(.semibold))
                        }
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .padding(.horizontal, 16)
                        .padding(.vertical, 10)
                        .background(PebbleTheme.surfaceElevated, in: Capsule())
                        .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                }

                Button {
                    Task {
                        isRefreshing = true
                        await client.refreshInfo()
                        await client.refreshVault()
                        await client.refreshAudit()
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
                .buttonStyle(.plain)
                .help("Refresh Host Info")
            }
        }
        .padding(20)
        .frame(maxWidth: .infinity)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
    }

    // MARK: - Custom URL Input

    private var customConnectionCard: some View {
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
        .padding(16)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
    }

    // MARK: - Quick Presets

    private var presetsCard: some View {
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
        .padding(16)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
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
}
