import PebbleDesktopKit
import SwiftUI

struct SettingsView: View {
    @EnvironmentObject var client: RemoteClient

    @State private var showAddHostSheet: Bool = false
    @State private var showAdvancedConnection: Bool = false
    @State private var hostPendingDelete: SavedHost? = nil
    @State private var peerPendingRevoke: MeshPeer? = nil
    @State private var revokingPeerID: String? = nil
    @State private var showLeaveNetworkConfirm: Bool = false
    @State private var isLeavingNetwork: Bool = false
    @State private var actionError: String? = nil
    @State private var biometricToggleGate = PebbleBiometricToggleGate()
    @State private var isAuthenticatingBiometricLock: Bool = false
    @State private var biometricToggleError: String? = nil
    @State private var updateNotesExpanded: Bool = false

    private let presetOptions: [(id: String, label: String)] = [
        ("auto", "Auto"),
        ("low", "Low Latency"),
        ("medium", "Medium"),
        ("high", "High"),
        ("ultra", "Ultra")
    ]

    private let fpsOptions: [Int] = [15, 30, 60, 120]

    private let clipboardClearOptions: [(seconds: Int, label: String)] = [
        (30, "30 Seconds"),
        (60, "60 Seconds"),
        (120, "2 Minutes"),
        (0, "Off")
    ]

    private var appVersionLabel: String {
        let short = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "1.0.0"
        let build = Bundle.main.infoDictionary?["CFBundleVersion"] as? String ?? "1"
        return "\(short) (\(build))"
    }

    var body: some View {
        Form {
            if let actionError, !actionError.isEmpty {
                Section {
                    Label {
                        Text(actionError)
                            .font(.footnote)
                            .foregroundStyle(PebbleTheme.danger)
                    } icon: {
                        Image(systemName: "exclamationmark.triangle.fill")
                            .foregroundStyle(PebbleTheme.danger)
                    }
                }
            }

            // MARK: - Section 1: macOS System Permissions (Shared Pebble Flow)
            if let info = client.hostInfo, info.isMacOSHost {
                DesktopPermissionsSectionView()
            }

            // MARK: - Section 2: Mesh QR Pairing & Paired Devices
            if client.hasConfiguredHost {
                Section("Pair Device (QR Code)") {
                    PebbleQRCodeView()
                        .listRowInsets(EdgeInsets(top: 8, leading: 0, bottom: 8, trailing: 0))
                        .listRowBackground(Color.clear)
                }
            }
            pairedDevicesSection

            // MARK: - Section 3: Desktop & Input
            desktopAndInputSection

            // MARK: - Section 4: Security & Privacy
            securityAndPrivacySection

            // MARK: - Section 5: Appearance, Diagnostics & About
            appearanceDiagnosticsAboutSection

            // MARK: - Section 5b: Software Updates (Host & Client)
            updatesSection

            // MARK: - Section 6: Network & Membership
            networkMembershipSection

            // MARK: - Section 7: macOS Host & Menu Bar (EmptyView on iOS)
            PlatformMacHostSettingsSection()
        }
        .formStyle(.grouped)
        .refreshable {
            await refreshAll()
        }
        .sheet(isPresented: $showAddHostSheet) {
            PairingOnboardingView(isGate: false)
                .environmentObject(client)
        }
        .task {
            await refreshAll()
        }
        .alert(
            "Remove Saved Host?",
            isPresented: Binding(
                get: { hostPendingDelete != nil },
                set: { if !$0 { hostPendingDelete = nil } }
            ),
            presenting: hostPendingDelete
        ) { host in
            Button("Cancel", role: .cancel) {
                hostPendingDelete = nil
            }
            Button("Remove", role: .destructive) {
                client.removeSavedHost(host)
                hostPendingDelete = nil
            }
        } message: { host in
            Text("Remove \"\(host.displayName)\" (\(host.url)) from saved hosts and clear its Keychain session token?")
        }
        .alert(
            "Revoke Paired Device?",
            isPresented: Binding(
                get: { peerPendingRevoke != nil },
                set: { if !$0 { peerPendingRevoke = nil } }
            ),
            presenting: peerPendingRevoke
        ) { peer in
            Button("Cancel", role: .cancel) {
                peerPendingRevoke = nil
            }
            Button("Revoke", role: .destructive) {
                let target = peer
                peerPendingRevoke = nil
                Task { await performRevoke(target) }
            }
        } message: { peer in
            Text("Are you sure you want to revoke access for \"\(peer.cleanDisplayName)\"? It will need to scan a new QR code to reconnect.")
        }
        .alert(
            "Leave Network?",
            isPresented: $showLeaveNetworkConfirm
        ) {
            Button("Cancel", role: .cancel) {
                showLeaveNetworkConfirm = false
            }
            Button("Leave", role: .destructive) {
                showLeaveNetworkConfirm = false
                Task { await performLeaveNetwork() }
            }
        } message: {
            Text("Leaving disconnects active sessions and clears paired devices and network credentials. You will need to pair again to rejoin.")
        }
    }

    // MARK: - Advanced Connection Rows (Folded into Network & Membership on Mobile)

    @ViewBuilder
    private var advancedConnectionRows: some View {
        if client.savedHosts.isEmpty {
            Text("No saved hosts yet. Scan a QR code or add a host address to connect.")
                .font(.footnote)
                .foregroundStyle(.secondary)
        } else {
            ForEach(client.savedHosts) { host in
                let isSelected = host.url.lowercased() == client.hostURLString.lowercased()
                HStack(spacing: 12) {
                    Button {
                        client.selectSavedHost(host)
                    } label: {
                        HStack(spacing: 12) {
                            Image(systemName: "desktopcomputer")
                                .foregroundStyle(isSelected ? PebbleTheme.accent : .secondary)
                                .frame(width: 24)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(host.displayName)
                                    .font(.body.weight(isSelected ? .semibold : .regular))
                                    .foregroundStyle(.primary)
                                Text(host.url)
                                    .font(.caption.monospaced())
                                    .foregroundStyle(.secondary)
                                    .lineLimit(1)
                                    .truncationMode(.middle)
                            }
                            Spacer()
                            if isSelected {
                                Image(systemName: "checkmark")
                                    .font(.footnote.weight(.bold))
                                    .foregroundStyle(PebbleTheme.accent)
                            }
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.borderless)

                    Menu {
                        if !isSelected {
                            Button {
                                client.selectSavedHost(host)
                            } label: {
                                Label("Connect", systemImage: "arrow.right.circle")
                            }
                        }
                        Button(role: .destructive) {
                            hostPendingDelete = host
                        } label: {
                            Label("Remove", systemImage: "trash")
                        }
                    } label: {
                        Image(systemName: "ellipsis.circle")
                            .font(AppFont.font(.title))
                            .foregroundStyle(.secondary)
                            .frame(minWidth: platformMinHitTarget, minHeight: platformMinHitTarget)
                            .contentShape(Rectangle())
                    }
                    .accessibilityLabel("Actions for \(host.displayName)")
                }
            }
        }

        Button {
            showAddHostSheet = true
        } label: {
            Label("Add Host", systemImage: "plus.circle.fill")
                .foregroundStyle(PebbleTheme.accent)
        }
        .buttonStyle(.borderless)

        if client.hasConfiguredHost {
            HStack {
                Label("Connection", systemImage: "antenna.radiowaves.left.and.right")
                Spacer()
                HStack(spacing: 6) {
                    Circle()
                        .fill(connectionStatusColor)
                        .frame(width: 8, height: 8)
                    Text(connectionStatusText)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
            }
        }
    }

    private var connectionStatusText: String {
        switch client.connectionState {
        case .connected: return "Connected"
        case .connecting: return "Connecting…"
        case .disconnected: return client.hostInfo != nil ? "Reachable" : "Offline"
        }
    }

    private var connectionStatusColor: Color {
        switch client.connectionState {
        case .connected: return PebbleTheme.success
        case .connecting: return PebbleTheme.warning
        case .disconnected: return client.hostInfo != nil ? PebbleTheme.success : PebbleTheme.textMuted
        }
    }



    // MARK: - Section 2: Paired Devices (Pure Peer Mesh Semantics + Menu-Gated Revoke)

    private var pairedDevicesSection: some View {
        Section {
            if client.pairedPeers.isEmpty {
                Text("No paired devices yet. Scan a Mesh QR code from your computer to pair.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            } else {
                ForEach(client.pairedPeers) { peer in
                    HStack(spacing: 12) {
                        Image(systemName: peer.iconName)
                            .font(AppFont.font(.cardTitle, weight: .semibold))
                            .foregroundStyle(PebbleTheme.accent)
                            .frame(width: 28, height: 28)
                            .background(PebbleTheme.accentSoft, in: RoundedRectangle(cornerRadius: 7, style: .continuous))

                        VStack(alignment: .leading, spacing: 2) {
                            HStack(spacing: 6) {
                                Circle()
                                    .fill((peer.online ?? false) ? PebbleTheme.success : PebbleTheme.textMuted)
                                    .frame(width: 7, height: 7)
                                Text(peer.cleanDisplayName)
                                    .font(.body.weight(.medium))
                                    .lineLimit(1)
                            }
                            Text(peerSubtitle(peer))
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }

                        Spacer()

                        if revokingPeerID == peer.id {
                            ProgressView()
                                .controlSize(.small)
                        } else if peer.isSelf != true {
                            Menu {
                                Button(role: .destructive) {
                                    peerPendingRevoke = peer
                                } label: {
                                    Label("Revoke Device", systemImage: "trash")
                                }
                            } label: {
                                Image(systemName: "ellipsis.circle")
                                    .font(AppFont.font(.title))
                                    .foregroundStyle(.secondary)
                                    .frame(minWidth: platformMinHitTarget, minHeight: platformMinHitTarget)
                                    .contentShape(Rectangle())
                            }
                            .accessibilityLabel("Actions for \(peer.cleanDisplayName)")
                        }
                    }
                }
            }
        } header: {
            HStack {
                Text("Paired Devices")
                Spacer()
                if !client.pairedPeers.isEmpty {
                    Text("\(client.pairedPeers.count)")
                        .font(.caption.monospaced())
                        .foregroundStyle(.secondary)
                }
            }
        }
    }

    private func peerSubtitle(_ peer: MeshPeer) -> String {
        let os = peer.osBadgeLabel.isEmpty ? peer.displayPlatform : peer.osBadgeLabel
        let status = (peer.online ?? false) ? "Online" : "Offline"
        return "\(os) · \(status)"
    }

    // MARK: - Section 3: Desktop & Input

    private var desktopAndInputSection: some View {
        Section {
            Picker("Default Quality", selection: settingBinding(\.defaultPreset)) {
                ForEach(presetOptions, id: \.id) { opt in
                    Text(opt.label).tag(opt.id)
                }
            }

            Picker("Default FPS", selection: settingBinding(\.defaultFps)) {
                ForEach(fpsOptions, id: \.self) { fps in
                    Text("\(fps) FPS").tag(fps)
                }
            }

            Picker("Pointer Mode", selection: $client.defaultPointerMode) {
                ForEach(DesktopPointerMode.allCases) { mode in
                    Text(mode.title).tag(mode)
                }
            }

            VStack(alignment: .leading, spacing: 6) {
                HStack {
                    Text("Trackpad Sensitivity")
                    Spacer()
                    Text(String(format: "%.2f×", client.trackpadSensitivity))
                        .font(.subheadline.monospaced())
                        .foregroundStyle(.secondary)
                }
                Slider(value: $client.trackpadSensitivity, in: 0.5...2.5, step: 0.05)
                    .tint(PebbleTheme.mascotPrimary)
            }
            .padding(.vertical, 2)

            Toggle("Remote Audio by Default", isOn: settingBinding(\.audioEnabled))
                .tint(PebbleTheme.success)

            Toggle("Privacy Curtain by Default", isOn: settingBinding(\.curtainEnabled))
                .tint(PebbleTheme.success)

            Picker("Shortcut Remapping", selection: $client.defaultKeyRemapMode) {
                ForEach(DesktopKeyRemapMode.allCases) { mode in
                    Text(mode.label).tag(mode)
                }
            }
        } header: {
            Text("Desktop & Input")
        } footer: {
            if let notice = client.settingsSyncNotice, !notice.isEmpty {
                Text(notice)
                    .foregroundStyle(PebbleTheme.warning)
            } else {
                Text("Stream defaults sync with the connected host and apply automatically to new sessions.")
            }
        }
    }

    // MARK: - Section 4: Security & Privacy

    private var securityAndPrivacySection: some View {
        Section {
            let biometry = BiometricGuard.availableBiometry
            Toggle(isOn: biometricLockBinding) {
                Label("Lock Vault Secrets with \(biometry.displayName)", systemImage: biometry.systemImage)
            }
            .tint(PebbleTheme.success)
            .disabled(isAuthenticatingBiometricLock)

            Picker("Auto-Clear Clipboard", selection: settingBinding(\.clipboardClearSeconds)) {
                ForEach(clipboardClearOptions, id: \.seconds) { opt in
                    Text(opt.label).tag(opt.seconds)
                }
            }
        } header: {
            Text("Security & Privacy")
        } footer: {
            if let biometricToggleError, !biometricToggleError.isEmpty {
                Text(biometricToggleError)
                    .foregroundStyle(PebbleTheme.danger)
            } else {
                Text("Applies to this device only. Once unlocked, access remains valid for 5 minutes until you leave the app. Copied secrets stay local-only and expire automatically.")
            }
        }
    }

    // MARK: - Section 5: Appearance, Diagnostics & About

    private var appearanceDiagnosticsAboutSection: some View {
        Section("Appearance, Diagnostics & About") {
            Picker("Appearance", selection: $client.appAppearance) {
                ForEach(AppAppearance.allCases) { mode in
                    Text(mode.label).tag(mode)
                }
            }

            NavigationLink {
                DiagnosticsView()
                    .environmentObject(client)
            } label: {
                Label("Diagnostics & Telemetry", systemImage: "waveform.path.ecg")
            }

            LabeledContent("Version", value: appVersionLabel)
        }
    }

    // MARK: - Section 5b: Software Updates (Zero #if os(...) in Business View)

    @ViewBuilder
    private var updatesSection: some View {
        Section {
            if let compatWarning = client.clientCompatibilityWarning {
                VStack(alignment: .leading, spacing: 8) {
                    Label {
                        Text(compatWarning)
                            .font(.footnote)
                            .foregroundStyle(PebbleTheme.warning)
                    } icon: {
                        Image(systemName: "exclamationmark.triangle.fill")
                            .foregroundStyle(PebbleTheme.warning)
                    }
                    Button {
                        openPlatformExternalURL(platformClientUpdateURL)
                    } label: {
                        Label(
                            PebbleI18n.t(platformClientUpdateButtonKey, fallback: "Update App"),
                            systemImage: "arrow.up.right.square"
                        )
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(PebbleTheme.accent)
                    .pebbleProminentForeground()
                    .controlSize(platformControlSize)
                }
                .padding(.vertical, 2)
            }

            // Host Update Sub-block
            if client.hasConfiguredHost && client.updateSupported {
                let st = client.updateStatus
                let isApplying = st?.isApplying ?? false
                let isChecking = client.updateChecking || (st?.isChecking ?? false)
                let hasUpdate = st?.hasUpdate ?? false
                let canSelfUpdate = st?.selfUpdateSupported ?? false

                HStack(spacing: 10) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(PebbleI18n.t("updateHostTitle", fallback: "Host Software"))
                            .font(.body.weight(.medium))
                        Text(hostUpdateStatusSummary(st: st, isChecking: isChecking))
                            .font(.caption)
                            .foregroundStyle(st?.state == "error" ? PebbleTheme.danger : .secondary)
                    }
                    Spacer()
                    if isChecking {
                        ProgressView()
                            .controlSize(platformInlineProgressControlSize)
                    } else if isApplying {
                        Button(PebbleI18n.t("updateCancelBtn", fallback: "Cancel")) {
                            Task { await client.cancelUpdate() }
                        }
                        .buttonStyle(.bordered)
                        .controlSize(platformControlSize)
                    } else {
                        Button(PebbleI18n.t("updateCheckBtn", fallback: "Check Now")) {
                            Task { await client.checkForUpdates() }
                        }
                        .buttonStyle(.bordered)
                        .controlSize(platformControlSize)
                    }
                }

                if isApplying, let pct = st?.progress, pct >= 0 {
                    ProgressView(value: Double(min(pct, 100)), total: 100)
                        .tint(PebbleTheme.accent)
                }

                if !isApplying && hasUpdate && canSelfUpdate {
                    Button {
                        Task { await client.applyUpdate() }
                    } label: {
                        Label(
                            PebbleI18n.t("updateApplyBtn", fallback: "Install & Restart"),
                            systemImage: "arrow.down.circle.fill"
                        )
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(PebbleTheme.accent)
                    .pebbleProminentForeground()
                    .controlSize(platformControlSize)
                }

                if hasUpdate, let notes = st?.latest?.notes, !notes.isEmpty {
                    DisclosureGroup(
                        PebbleI18n.t("updateReleaseNotes", fallback: "Release Notes"),
                        isExpanded: $updateNotesExpanded
                    ) {
                        Text(notes)
                            .font(AppFont.mono(.caption))
                            .foregroundStyle(.secondary)
                            .textSelection(.enabled)
                            .padding(.top, 4)
                    }
                }

                if hasUpdate, let rawURL = st?.latest?.htmlUrl,
                   let url = URL(string: rawURL), isAllowedPlatformExternalURL(url) {
                    Link(destination: url) {
                        HStack {
                            Text(PebbleI18n.t("updateViewRelease", fallback: "View Release Page"))
                            Spacer()
                            Image(systemName: "arrow.up.right")
                                .font(.caption.weight(.semibold))
                                .foregroundStyle(.secondary)
                        }
                    }
                }

                if let st {
                    Picker(
                        PebbleI18n.t("updateChannel", fallback: "Update Channel"),
                        selection: Binding(
                            get: { st.config.channel },
                            set: { next in Task { await client.updateUpdateConfig(channel: next) } }
                        )
                    ) {
                        Text(PebbleI18n.t("updateChannel_stable", fallback: "Stable")).tag("stable")
                        Text(PebbleI18n.t("updateChannel_prerelease", fallback: "Prerelease")).tag("prerelease")
                    }

                    Toggle(
                        PebbleI18n.t("updateAutoCheck", fallback: "Check for Updates Automatically"),
                        isOn: Binding(
                            get: { st.config.autoCheck },
                            set: { next in Task { await client.updateUpdateConfig(autoCheck: next) } }
                        )
                    )
                    .tint(PebbleTheme.success)

                    Toggle(
                        PebbleI18n.t("updateAutoApply", fallback: "Install Automatically When Idle"),
                        isOn: Binding(
                            get: { st.config.autoApply },
                            set: { next in Task { await client.updateUpdateConfig(autoApply: next) } }
                        )
                    )
                    .tint(PebbleTheme.success)
                }
            }

            // Client Update Sub-block (App Store 2.5.2 compliant on iOS/iPadOS)
            HStack(spacing: 10) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(PebbleI18n.t("updateClientTitle", fallback: "This App"))
                        .font(.body.weight(.medium))
                    Text(clientUpdateSummaryText)
                        .font(.caption)
                        .foregroundStyle(client.clientUpdateInfo?.error != nil ? PebbleTheme.danger : .secondary)
                }
                Spacer()
                if client.clientUpdateChecking {
                    ProgressView()
                        .controlSize(platformInlineProgressControlSize)
                } else {
                    Button(PebbleI18n.t("updateCheckBtn", fallback: "Check Now")) {
                        Task { await client.checkClientUpdate() }
                    }
                    .buttonStyle(.bordered)
                    .controlSize(platformControlSize)
                }
            }

            Link(destination: platformClientUpdateURL) {
                HStack {
                    Text(PebbleI18n.t(platformClientUpdateButtonKey, fallback: "Get Latest App"))
                        .foregroundStyle(PebbleTheme.accent)
                    Spacer()
                    Text(PebbleI18n.t(platformClientDistributionLabelKey, fallback: platformClientDistribution.rawValue))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    Image(systemName: "arrow.up.right")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(.secondary)
                }
            }
        } header: {
            Text(PebbleI18n.t("updateSection", fallback: "Software Updates"))
        }
    }

    private func hostUpdateStatusSummary(st: UpdateStatus?, isChecking: Bool) -> String {
        if isChecking {
            return PebbleI18n.t("updateStateChecking", fallback: "Checking for updates…")
        }
        guard let st else {
            return PebbleI18n.t("updateNeverChecked", fallback: "Not checked yet")
        }
        switch st.state {
        case "downloading":
            let pct = st.progress ?? 0
            return PebbleI18n.t("updateStateDownloading", fallback: "Downloading update (\(pct)%)…")
        case "staging", "verifying":
            return PebbleI18n.t("updateStateStaging", fallback: "Verifying & staging update…")
        case "ready_to_install":
            let ver = st.latest?.displayTag ?? ""
            return PebbleI18n.t("updateStateReady", fallback: "Ready to install \(ver)")
        case "applying", "restarting":
            return PebbleI18n.t("updateStateApplying", fallback: "Installing update & restarting…")
        case "waiting_idle", "draining":
            return PebbleI18n.t("updateStateWaitingIdle", fallback: "Waiting for active sessions to finish…")
        case "available":
            let ver = st.latest?.displayTag ?? ""
            return PebbleI18n.t("updateAvailableTag", fallback: "Update available: \(ver)")
        case "error":
            if let code = st.errorCode, !code.isEmpty {
                return st.error?.isEmpty == false ? st.error! : code
            }
            return st.error ?? PebbleI18n.t("updateErrGeneric", fallback: "Update check failed")
        default:
            if st.hasUpdate, let ver = st.latest?.displayTag, !ver.isEmpty {
                return PebbleI18n.t("updateAvailableTag", fallback: "Update available: \(ver)")
            }
            let cur = st.currentVersion.isEmpty ? "" : " (v\(st.currentVersion))"
            return PebbleI18n.t("updateUpToDate", fallback: "Up to date\(cur)")
        }
    }

    private var clientUpdateSummaryText: String {
        let cur = platformClientShortVersion
        if let info = client.clientUpdateInfo {
            if let err = info.error, !err.isEmpty {
                return err
            }
            if info.hasUpdate && !info.latestVersion.isEmpty {
                return PebbleI18n.t(
                    "updateClientAvailable",
                    fallback: "v\(info.latestVersion) available (current: v\(cur))"
                )
            }
            return PebbleI18n.t("updateUpToDate", fallback: "Up to date (v\(cur))")
        }
        return "v\(cur)"
    }

    // MARK: - Section 6: Network & Membership

    private var networkMembershipSection: some View {
        Section {
            if !platformHasLocalHostDaemon {
                DisclosureGroup(isExpanded: $showAdvancedConnection) {
                    advancedConnectionRows
                } label: {
                    Label("Advanced Connection", systemImage: "network")
                }
            }

            Button(role: .destructive) {
                showLeaveNetworkConfirm = true
            } label: {
                HStack {
                    Label("Leave Network", systemImage: "rectangle.portrait.and.arrow.right")
                    Spacer()
                    if isLeavingNetwork {
                        ProgressView()
                            .controlSize(.small)
                    }
                }
                .foregroundStyle(PebbleTheme.danger)
                .contentShape(Rectangle())
            }
            .buttonStyle(.borderless)
            .disabled(isLeavingNetwork)
        } header: {
            Text("Network & Membership")
        } footer: {
            Text("Disconnect active sessions, clear paired devices and saved network credentials.")
        }
    }

    // MARK: - Bindings & Actions

    private var biometricLockBinding: Binding<Bool> {
        Binding(
            get: { client.biometricLockEnabled },
            set: { nextValue in
                requestBiometricLockChange(to: nextValue)
            }
        )
    }

    private func requestBiometricLockChange(to nextValue: Bool) {
        let currentValue = client.biometricLockEnabled
        guard nextValue != currentValue, !isAuthenticatingBiometricLock else { return }

        biometricToggleError = nil
        isAuthenticatingBiometricLock = true
        let reason = nextValue
            ? diagLocalized("apple_biometric_toggle_enable_reason", fallback: "Verify your identity to enable Vault lock.")
            : diagLocalized("apple_biometric_toggle_disable_reason", fallback: "Verify your identity to disable Vault lock.")

        Task { @MainActor in
            defer { isAuthenticatingBiometricLock = false }
            let result = await biometricToggleGate.requestToggle(
                currentValue: currentValue,
                targetValue: nextValue,
                reason: reason,
                authenticate: { authReason in
                    await BiometricGuard.authenticate(reason: authReason, forcePrompt: true)
                },
                commit: { confirmed in
                    client.biometricLockEnabled = confirmed
                }
            )
            if case .cancelled = result {
                biometricToggleError = diagLocalized(
                    "apple_biometric_verification_cancelled",
                    fallback: "\(BiometricGuard.availableBiometry.displayName) verification cancelled."
                )
            }
        }
    }

    private func settingBinding<T: Equatable>(_ keyPath: WritableKeyPath<RemoteSettings, T>) -> Binding<T> {
        Binding(
            get: { client.remoteSettings[keyPath: keyPath] },
            set: { newValue in
                guard client.remoteSettings[keyPath: keyPath] != newValue else { return }
                var updated = client.remoteSettings
                updated[keyPath: keyPath] = newValue
                Task {
                    await client.saveSettings(updated)
                }
            }
        )
    }

    private func refreshAll() async {
        actionError = nil
        async let info: Void = client.refreshInfo()
        async let peers: Void = client.refreshMeshPeers()
        async let settings: Void = client.refreshSettings()
        async let update: Void = client.refreshUpdateStatus()
        _ = await (info, peers, settings, update)
    }

    private func performRevoke(_ peer: MeshPeer) async {
        revokingPeerID = peer.id
        actionError = nil
        do {
            try await client.revokeMeshPeer(id: peer.id)
        } catch {
            actionError = error.localizedDescription
        }
        revokingPeerID = nil
    }



    private func performLeaveNetwork() async {
        isLeavingNetwork = true
        actionError = nil
        await client.leaveNetwork()
        isLeavingNetwork = false
    }
}
