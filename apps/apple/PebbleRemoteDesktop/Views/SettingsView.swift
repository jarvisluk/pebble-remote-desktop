import PebbleDesktopKit
import SwiftUI

/// Root Settings view organized into 3 groups · 6 subpages (max depth 2).
/// Zero `#if os(...)` branches — platform specifics live in `Platform.swift`.
struct SettingsView: View {
    @EnvironmentObject var client: RemoteClient

    private var appVersionLabel: String {
        let short = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "1.0.0"
        let build = Bundle.main.infoDictionary?["CFBundleVersion"] as? String ?? "1"
        return "\(short) (\(build))"
    }

    private var permissionsStatusBadge: String? {
        guard let info = client.hostInfo, info.isMacOSHost else { return nil }
        let items = client.permissionsCoordinator.remoteDesktopItems
        guard !items.isEmpty else { return nil }
        let ready = client.permissionsCoordinator.allRemoteDesktopGranted
        return ready
            ? PebbleI18n.t("settings_perm_granted", fallback: "All Ready")
            : "\(client.permissionsCoordinator.remoteDesktopGrantedCount)/\(items.count)"
    }

    private var updatesStatusBadge: String? {
        if client.hasActionableClientUpdate || client.updateStatus?.hasUpdate == true {
            return PebbleI18n.t("updateAvailableTag", fallback: "Update available")
        }
        return appVersionLabel
    }

    var body: some View {
        Form {
            // MARK: - Group 1: App
            Section(PebbleI18n.t("settings_group_app", fallback: "App")) {
                NavigationLink {
                    SettingsGeneralView()
                        .environmentObject(client)
                } label: {
                    settingsNavRow(
                        title: PebbleI18n.t("settings_section_general", fallback: "General"),
                        subtitle: PebbleI18n.t("settings_subpage_general_desc", fallback: "Appearance, menu bar, and launch behavior"),
                        systemImage: "gearshape",
                        tint: PebbleTheme.accent,
                        badge: client.appAppearance.label
                    )
                }

                NavigationLink {
                    SettingsSystemUpdatesView()
                        .environmentObject(client)
                } label: {
                    settingsNavRow(
                        title: PebbleI18n.t("settings_page_system_updates", fallback: "System & Updates"),
                        subtitle: PebbleI18n.t("settings_subpage_system_desc", fallback: "Updates, diagnostics, and version info"),
                        systemImage: "arrow.triangle.2.circlepath",
                        tint: (client.hasActionableClientUpdate || client.updateStatus?.hasUpdate == true) ? PebbleTheme.warning : PebbleTheme.accent,
                        badge: updatesStatusBadge
                    )
                }
            }

            // MARK: - Group 2: Desktop & Security
            Section(PebbleI18n.t("settings_group_desktop_security", fallback: "Desktop & Security")) {
                NavigationLink {
                    SettingsDesktopInputView()
                        .environmentObject(client)
                } label: {
                    settingsNavRow(
                        title: PebbleI18n.t("settings_page_desktop_input", fallback: "Desktop & Input"),
                        subtitle: PebbleI18n.t("settings_subpage_desktop_desc", fallback: "Quality, frame rate, pointer, and audio"),
                        systemImage: "display",
                        tint: PebbleTheme.mascotPrimary,
                        badge: nil
                    )
                }

                NavigationLink {
                    SettingsSecurityPrivacyView()
                        .environmentObject(client)
                } label: {
                    settingsNavRow(
                        title: PebbleI18n.t("settings_page_security_privacy", fallback: "Security & Privacy"),
                        subtitle: PebbleI18n.t("settings_subpage_security_desc", fallback: "Vault lock and clipboard protection"),
                        systemImage: "lock.shield",
                        tint: PebbleTheme.success,
                        badge: nil
                    )
                }
            }

            // MARK: - Group 3: Devices & Network
            Section(PebbleI18n.t("settings_group_devices_network", fallback: "Devices & Network")) {
                NavigationLink {
                    SettingsHostPermissionsView()
                        .environmentObject(client)
                } label: {
                    settingsNavRow(
                        title: PebbleI18n.t("settings_page_host_permissions", fallback: "Host & Permissions"),
                        subtitle: PebbleI18n.t("settings_subpage_permissions_desc", fallback: "Screen Recording, Accessibility, and local service"),
                        systemImage: "hand.raised",
                        tint: PebbleTheme.warning,
                        badge: permissionsStatusBadge
                    )
                }

                NavigationLink {
                    SettingsDevicesNetworkView()
                        .environmentObject(client)
                } label: {
                    settingsNavRow(
                        title: PebbleI18n.t("settings_page_devices_network", fallback: "Devices & Network"),
                        subtitle: PebbleI18n.t("settings_subpage_network_desc", fallback: "Pairing QR, devices, advanced connection, and membership"),
                        systemImage: "network",
                        tint: PebbleTheme.accent,
                        badge: client.pairedPeers.isEmpty ? nil : "\(client.pairedPeers.count)"
                    )
                }
            }
        }
        .formStyle(.grouped)
        .refreshable {
            await refreshSummary()
        }
        .task {
            await refreshSummary()
        }
    }

    private func settingsNavRow(
        title: String,
        subtitle: String,
        systemImage: String,
        tint: Color,
        badge: String?
    ) -> some View {
        HStack(spacing: 12) {
            Image(systemName: systemImage)
                .font(AppFont.font(.body, weight: .semibold))
                .foregroundStyle(tint)
                .frame(width: 28, height: 28)
                .background(tint.opacity(0.14), in: RoundedRectangle(cornerRadius: 7, style: .continuous))
                .accessibilityHidden(true)

            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(.body.weight(.medium))
                    .foregroundStyle(.primary)
                    .lineLimit(2)
                Text(subtitle)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(2)
            }

            Spacer(minLength: 8)

            if let badge, !badge.isEmpty {
                Text(badge)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .minimumScaleFactor(0.85)
            }
        }
        .padding(.vertical, 2)
    }

    private func refreshSummary() async {
        async let info: Void = client.refreshInfo()
        async let peers: Void = client.refreshMeshPeers()
        async let settings: Void = client.refreshSettings()
        async let update: Void = client.refreshUpdateStatus()
        _ = await (info, peers, settings, update)
    }
}

// MARK: - Scope Badge Helper

private struct SettingsScopeBadge: View {
    let isSyncedWithHost: Bool

    var body: some View {
        Text(
            isSyncedWithHost
                ? PebbleI18n.t("settings_scope_synced_host", fallback: "Synced with Host")
                : PebbleI18n.t("settings_scope_this_device", fallback: "This Device")
        )
        .font(.caption2.weight(.semibold))
        .foregroundStyle(isSyncedWithHost ? PebbleTheme.accent : PebbleTheme.textSecondary)
        .padding(.horizontal, 7)
        .padding(.vertical, 2)
        .background(
            (isSyncedWithHost ? PebbleTheme.accentSoft : PebbleTheme.borderSubtle.opacity(0.5)),
            in: Capsule()
        )
        .textCase(nil)
    }
}

// MARK: - Subpage 1: App -> General

private struct SettingsGeneralView: View {
    @EnvironmentObject var client: RemoteClient

    var body: some View {
        Form {
            Section {
                Picker(PebbleI18n.t("settings_theme", fallback: "Appearance"), selection: $client.appAppearance) {
                    ForEach(AppAppearance.allCases) { mode in
                        Text(mode.label).tag(mode)
                    }
                }
                Picker(PebbleI18n.t("settings_language", fallback: "Language"), selection: $client.appLanguage) {
                    ForEach(AppLanguage.allCases) { lang in
                        Text(lang.nativeLabel).tag(lang)
                    }
                }
            } header: {
                HStack {
                    Text(PebbleI18n.t("settings_theme", fallback: "Appearance"))
                    Spacer()
                    SettingsScopeBadge(isSyncedWithHost: false)
                }
            }

            // macOS Menu Bar & Launch at Login moved up from bottom (EmptyView on iOS)
            PlatformMacMenuBarLoginSettingsSection()
        }
        .formStyle(.grouped)
        .navigationTitle(PebbleI18n.t("settings_section_general", fallback: "General"))
        .pebbleNavTitleDisplayMode(.inline)
    }
}

// MARK: - Subpage 2: App -> System & Updates (Updates -> Diagnostics -> About)

private struct SettingsSystemUpdatesView: View {
    @EnvironmentObject var client: RemoteClient
    @State private var updateNotesExpanded: Bool = false
    @State private var showAdvancedUpdates: Bool = false

    private var appVersionLabel: String {
        let short = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "1.0.0"
        let build = Bundle.main.infoDictionary?["CFBundleVersion"] as? String ?? "1"
        return "\(short) (\(build))"
    }

    var body: some View {
        Form {
            // Updates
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
                        if let action = client.clientUpdateAction {
                            Button {
                                openPlatformExternalURL(action.url)
                            } label: {
                                Label(
                                    PebbleI18n.t(action.buttonTitleKey, fallback: action.buttonFallbackTitle),
                                    systemImage: "arrow.up.right.square"
                                )
                            }
                            .buttonStyle(.borderedProminent)
                            .tint(PebbleTheme.accent)
                            .pebbleProminentForeground()
                            .controlSize(platformControlSize)
                        }
                    }
                    .padding(.vertical, 2)
                } else if !platformSupportsInAppSelfUpdate,
                          client.hasActionableClientUpdate,
                          let info = client.clientUpdateInfo,
                          let action = client.clientUpdateAction {
                    VStack(alignment: .leading, spacing: 8) {
                        Label {
                            Text(
                                info.latestVersion.isEmpty
                                    ? PebbleI18n.t("clientUpdateSummaryText", fallback: "A newer app version is available.")
                                    : PebbleI18n.t("updateAvailableTag", fallback: "Update available: v\(info.latestVersion)")
                            )
                                .font(.footnote)
                                .foregroundStyle(PebbleTheme.accent)
                        } icon: {
                            Image(systemName: "arrow.up.circle.fill")
                                .foregroundStyle(PebbleTheme.accent)
                        }
                        Button {
                            openPlatformExternalURL(action.url)
                        } label: {
                            Label(
                                PebbleI18n.t(action.buttonTitleKey, fallback: action.buttonFallbackTitle),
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
                    if client.supportsClientUpdateCheck {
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
                }

                if client.showClientDistributionLinkRow, let action = client.clientUpdateAction {
                    Link(destination: action.url) {
                        HStack {
                            Text(PebbleI18n.t(action.buttonTitleKey, fallback: action.buttonFallbackTitle))
                                .foregroundStyle(PebbleTheme.accent)
                            Spacer()
                            Text(
                                PebbleI18n.t(
                                    ClientUpdatePolicy.distributionLabelKey(for: client.clientDistribution),
                                    fallback: client.clientDistribution.rawValue
                                )
                            )
                                .font(.caption)
                                .foregroundStyle(.secondary)
                            Image(systemName: "arrow.up.right")
                                .font(.caption.weight(.semibold))
                                .foregroundStyle(.secondary)
                        }
                    }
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
                        DisclosureGroup(
                            PebbleI18n.t("settings_section_advanced", fallback: "Advanced"),
                            isExpanded: $showAdvancedUpdates
                        ) {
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
                }
            } header: {
                Text(PebbleI18n.t("updateSection", fallback: "Software Updates"))
            }

            // Diagnostics
            Section {
                NavigationLink {
                    DiagnosticsView()
                        .environmentObject(client)
                } label: {
                    Label(PebbleI18n.t("diagnostics_title", fallback: "Diagnostics"), systemImage: "waveform.path.ecg")
                }
            } header: {
                Text(PebbleI18n.t("diagnostics_title", fallback: "Diagnostics"))
            }

            // About
            Section(PebbleI18n.t("settings_section_about", fallback: "About")) {
                LabeledContent(PebbleI18n.t("settings_version", fallback: "Version"), value: appVersionLabel)
            }
        }
        .formStyle(.grouped)
        .navigationTitle(PebbleI18n.t("settings_page_system_updates", fallback: "System & Updates"))
        .pebbleNavTitleDisplayMode(.inline)
        .refreshable {
            await client.refreshUpdateStatus()
        }
        .task {
            async let dist: Void = client.refreshClientDistribution()
            async let hostUpdate: Void = client.refreshUpdateStatus()
            _ = await (dist, hostUpdate)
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
        if !client.supportsClientUpdateCheck {
            if client.clientDistribution == .sideload {
                let dist = PebbleI18n.t("updateDistSideload", fallback: "Sideload")
                return "v\(cur) · \(dist)"
            }
            return "v\(cur)"
        }
        if let info = client.clientUpdateInfo {
            if let err = info.error, !err.isEmpty {
                return err
            }
            if client.hasActionableClientUpdate && !info.latestVersion.isEmpty {
                return PebbleI18n.t(
                    "updateClientAvailable",
                    fallback: "v\(info.latestVersion) available (current: v\(cur))"
                )
            }
            return PebbleI18n.t("updateUpToDate", fallback: "Up to date (v\(cur))")
        }
        return "v\(cur)"
    }
}

// MARK: - Subpage 3: Desktop & Security -> Desktop & Input

private struct SettingsDesktopInputView: View {
    @EnvironmentObject var client: RemoteClient

    private let presetOptions: [(id: String, label: String)] = [
        ("auto", "Auto"),
        ("low", "Low Latency"),
        ("medium", "Medium"),
        ("high", "High"),
        ("ultra", "Ultra")
    ]

    private let fpsOptions: [Int] = [15, 30, 60, 120]

    var body: some View {
        Form {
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

                Toggle("Remote Audio by Default", isOn: settingBinding(\.audioEnabled))
                    .tint(PebbleTheme.success)

                Toggle("Privacy Curtain by Default", isOn: settingBinding(\.curtainEnabled))
                    .tint(PebbleTheme.success)
            } header: {
                HStack {
                    Text(PebbleI18n.t("settings_stream_defaults_header", fallback: "Stream Defaults"))
                    Spacer()
                    SettingsScopeBadge(isSyncedWithHost: true)
                }
            } footer: {
                if let notice = client.settingsSyncNotice, !notice.isEmpty {
                    Text(notice)
                        .foregroundStyle(PebbleTheme.warning)
                } else {
                    Text("Stream defaults sync with the connected host and apply automatically to new sessions.")
                }
            }

            Section {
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

                Picker("Shortcut Remapping", selection: $client.defaultKeyRemapMode) {
                    ForEach(DesktopKeyRemapMode.allCases) { mode in
                        Text(mode.label).tag(mode)
                    }
                }
            } header: {
                HStack {
                    Text(PebbleI18n.t("settings_local_input_header", fallback: "Input Preferences"))
                    Spacer()
                    SettingsScopeBadge(isSyncedWithHost: false)
                }
            }
        }
        .formStyle(.grouped)
        .navigationTitle(PebbleI18n.t("settings_page_desktop_input", fallback: "Desktop & Input"))
        .pebbleNavTitleDisplayMode(.inline)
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
}

// MARK: - Subpage 4: Desktop & Security -> Security & Privacy

private struct SettingsSecurityPrivacyView: View {
    @EnvironmentObject var client: RemoteClient
    @State private var biometricToggleGate = PebbleBiometricToggleGate()
    @State private var isAuthenticatingBiometricLock: Bool = false
    @State private var biometricToggleError: String? = nil

    private let clipboardClearOptions: [(seconds: Int, label: String)] = [
        (30, "30 Seconds"),
        (60, "60 Seconds"),
        (120, "2 Minutes"),
        (0, "Off")
    ]

    var body: some View {
        Form {
            Section {
                let biometry = BiometricGuard.availableBiometry
                Toggle(isOn: biometricLockBinding) {
                    Label("Lock Vault Secrets with \(biometry.displayName)", systemImage: biometry.systemImage)
                }
                .tint(PebbleTheme.success)
                .disabled(isAuthenticatingBiometricLock)
            } header: {
                HStack {
                    Text(PebbleI18n.t("settings_local_security_header", fallback: "App Lock"))
                    Spacer()
                    SettingsScopeBadge(isSyncedWithHost: false)
                }
            } footer: {
                if let biometricToggleError, !biometricToggleError.isEmpty {
                    Text(biometricToggleError)
                        .foregroundStyle(PebbleTheme.danger)
                } else {
                    Text("Applies to this device only. Once unlocked, access remains valid for 5 minutes until you leave the app.")
                }
            }

            Section {
                Picker("Auto-Clear Clipboard", selection: settingBinding(\.clipboardClearSeconds)) {
                    ForEach(clipboardClearOptions, id: \.seconds) { opt in
                        Text(opt.label).tag(opt.seconds)
                    }
                }
            } header: {
                HStack {
                    Text(PebbleI18n.t("settings_host_security_header", fallback: "Clipboard"))
                    Spacer()
                    SettingsScopeBadge(isSyncedWithHost: true)
                }
            } footer: {
                Text(PebbleI18n.t("settings_clipboard_clear_footer", fallback: "Copied credentials clear automatically on this device after the selected interval."))
            }
        }
        .formStyle(.grouped)
        .navigationTitle(PebbleI18n.t("settings_page_security_privacy", fallback: "Security & Privacy"))
        .pebbleNavTitleDisplayMode(.inline)
    }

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
            ? diagLocalized("apple_biometric_toggle_enable_reason", fallback: "enable Vault lock")
            : diagLocalized("apple_biometric_toggle_disable_reason", fallback: "disable Vault lock")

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
                    fallback: "Biometric verification cancelled."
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
}

// MARK: - Subpage 5: Devices & Network -> Host & Permissions

private struct SettingsHostPermissionsView: View {
    @EnvironmentObject var client: RemoteClient

    var body: some View {
        Form {
            if let info = client.hostInfo, info.isMacOSHost {
                // Decoupled from RemoteClient @EnvironmentObject polling churn
                DesktopPermissionsSectionView(
                    coordinator: client.permissionsCoordinator,
                    isLocalHostLoopback: client.isLocalHostLoopback
                )
            } else {
                Section(PebbleI18n.t("settings_section_permissions", fallback: "System Permissions")) {
                    Text(PebbleI18n.t("settings_perm_not_required", fallback: "Not required"))
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
            }
        }
        .formStyle(.grouped)
        .navigationTitle(PebbleI18n.t("settings_page_host_permissions", fallback: "Host & Permissions"))
        .pebbleNavTitleDisplayMode(.inline)
    }
}

// MARK: - Subpage 6: Devices & Network -> Devices & Network

private struct SettingsDevicesNetworkView: View {
    @EnvironmentObject var client: RemoteClient

    @State private var showPairQRSheet: Bool = false
    @State private var showAddHostSheet: Bool = false
    @State private var showAdvancedConnection: Bool = false
    @State private var hostPendingDelete: SavedHost? = nil
    @State private var peerPendingRevoke: MeshPeer? = nil
    @State private var revokingPeerID: String? = nil
    @State private var showLeaveNetworkConfirm: Bool = false
    @State private var isLeavingNetwork: Bool = false
    @State private var actionError: String? = nil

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

            // Pairing QR button (reuses Computers QR sheet instead of large inline QR in Settings)
            if client.hasConfiguredHost {
                Section {
                    Button {
                        showPairQRSheet = true
                    } label: {
                        Label(
                            PebbleI18n.t("pairing_show_qr", fallback: "Show Pairing QR"),
                            systemImage: "qrcode"
                        )
                        .foregroundStyle(PebbleTheme.accent)
                    }
                    .buttonStyle(.borderless)
                } header: {
                    Text(PebbleI18n.t("pairing_title", fallback: "Pairing"))
                }
            }

            // Paired Devices (Pure Peer Mesh Semantics + Menu-Gated Revoke)
            pairedDevicesSection

            // Advanced: manual host, mDNS scan, local daemon debug
            Section {
                DisclosureGroup(isExpanded: $showAdvancedConnection) {
                    if !platformHasLocalHostDaemon {
                        advancedConnectionRows
                    }
                    PlatformMacDaemonControls()
                } label: {
                    Label(PebbleI18n.t("settings_section_advanced", fallback: "Advanced"), systemImage: "wrench.and.screwdriver")
                }
            }

            // Bottom Danger Zone: Leave Network isolated
            Section {
                Button(role: .destructive) {
                    showLeaveNetworkConfirm = true
                } label: {
                    HStack {
                        Label(PebbleI18n.t("mesh_leave_action", fallback: "Leave Network"), systemImage: "rectangle.portrait.and.arrow.right")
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
                Text(PebbleI18n.t("settings_section_danger_zone", fallback: "Danger Zone"))
            } footer: {
                Text(PebbleI18n.t("mesh_leave_subtitle", fallback: "Disconnect active sessions, clear paired devices and saved network credentials."))
            }
        }
        .formStyle(.grouped)
        .navigationTitle(PebbleI18n.t("settings_page_devices_network", fallback: "Devices & Network"))
        .pebbleNavTitleDisplayMode(.inline)
        .refreshable {
            await client.refreshMeshPeers()
        }
        .sheet(isPresented: $showPairQRSheet) {
            PairDeviceQRSheetView()
                .environmentObject(client)
        }
        .sheet(isPresented: $showAddHostSheet) {
            PairingOnboardingView(isGate: false)
                .environmentObject(client)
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
            PebbleI18n.t("pairing_revoke_confirm_title", fallback: "Revoke Paired Device?"),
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
            PebbleI18n.t("mesh_leave_confirm_title", fallback: "Leave Network?"),
            isPresented: $showLeaveNetworkConfirm
        ) {
            Button("Cancel", role: .cancel) {
                showLeaveNetworkConfirm = false
            }
            Button(PebbleI18n.t("mesh_leave_confirm_action", fallback: "Leave"), role: .destructive) {
                showLeaveNetworkConfirm = false
                Task { await performLeaveNetwork() }
            }
        } message: {
            Text(PebbleI18n.t("mesh_leave_confirm_message", fallback: "Leaving disconnects active sessions and clears paired devices and network credentials. You will need to pair again to rejoin."))
        }
    }

    private var pairedDevicesSection: some View {
        Section {
            if client.pairedPeers.isEmpty {
                Text(PebbleI18n.t("pairing_empty_devices", fallback: "No paired devices yet. Scan a Mesh QR code from your computer to pair."))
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
                Text(PebbleI18n.t("pairing_paired_devices", fallback: "Paired Devices"))
                Spacer()
                if !client.pairedPeers.isEmpty {
                    Text("\(client.pairedPeers.count)")
                        .font(.caption.monospaced())
                        .foregroundStyle(.secondary)
                }
            }
        }
    }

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
            Label(PebbleI18n.t("hosts_add_host", fallback: "Add Host"), systemImage: "plus.circle.fill")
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

    private func peerSubtitle(_ peer: MeshPeer) -> String {
        let os = peer.osBadgeLabel.isEmpty ? peer.displayPlatform : peer.osBadgeLabel
        let status = (peer.online ?? false) ? "Online" : "Offline"
        return "\(os) · \(status)"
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
