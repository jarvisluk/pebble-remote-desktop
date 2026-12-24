import PebbleDesktopKit
import SwiftUI

/// Reusable macOS System Permissions section powered by PebbleDesktopKit's
/// shared PebbleDesktopPermissionsCoordinator & floating PebblePermissionDragGuidePanel.
/// Decoupled from global RemoteClient @EnvironmentObject to avoid 2s polling churn.
struct DesktopPermissionsSectionView: View {
    var coordinator: PebbleDesktopPermissionsCoordinator
    var isLocalHostLoopback: Bool
    @Environment(\.scenePhase) private var scenePhase

    @State private var advancedExpanded: Bool = false

    var body: some View {
        Section {
            if coordinator.isTranslocatedOrDMG {
                translocatedBanner
            }

            if coordinator.signatureChangedDetected && coordinator.hasPendingRemoteDesktop {
                signatureChangedBanner
            }

            guidedControlsRow

            if coordinator.items.isEmpty && coordinator.loading {
                HStack(spacing: 8) {
                    ProgressView()
                        .controlSize(platformInlineProgressControlSize)
                    Text("Checking macOS permissions…")
                        .font(AppFont.font(.secondary))
                        .foregroundStyle(.secondary)
                }
                .padding(.vertical, 4)
            } else {
                ForEach(coordinator.remoteDesktopItems) { item in
                    permissionRow(item)
                }

                if !coordinator.advancedItems.isEmpty {
                    DisclosureGroup(isExpanded: $advancedExpanded) {
                        ForEach(coordinator.advancedItems) { item in
                            permissionRow(item)
                        }
                    } label: {
                        VStack(alignment: .leading, spacing: 2) {
                            Text("Advanced Permissions")
                                .font(AppFont.font(.body, weight: .medium))
                            Text("Optional access for protected folders or sandboxed app data.")
                                .font(AppFont.font(.caption))
                                .foregroundStyle(.secondary)
                        }
                    }
                }
            }

            if !coordinator.feedback.isEmpty {
                Text(coordinator.feedback)
                    .font(AppFont.font(.caption))
                    .foregroundStyle(.secondary)
            }

            if let err = coordinator.lastError, !err.isEmpty {
                Label {
                    Text(err)
                        .font(AppFont.font(.caption))
                        .foregroundStyle(PebbleTheme.danger)
                } icon: {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .foregroundStyle(PebbleTheme.danger)
                }
            }
        } header: {
            HStack(spacing: 8) {
                Text("System Permissions")
                Spacer()
                if !coordinator.remoteDesktopItems.isEmpty {
                    let ready = coordinator.allRemoteDesktopGranted
                    Text(
                        ready
                            ? "All Ready"
                            : "\(coordinator.remoteDesktopGrantedCount)/\(coordinator.remoteDesktopItems.count) Ready"
                    )
                    .font(AppFont.font(.caption, weight: .semibold))
                    .foregroundStyle(ready ? PebbleTheme.success : PebbleTheme.warning)
                }
                Button {
                    Task { await coordinator.refresh(force: true) }
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(AppFont.font(.caption, weight: .semibold))
                        .frame(minWidth: platformMinHitTarget, minHeight: platformMinHitTarget)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
                .disabled(coordinator.loading || coordinator.requesting)
                .accessibilityLabel("Refresh Permissions")
                .help("Refresh Permissions")
            }
        } footer: {
            Text(PebbleI18n.t("perm_enable_footer", fallback: "Enable Screen Recording, Accessibility, Input Monitoring, and Automation on this Mac to stream and control the desktop. Clicking Enable opens macOS System Settings alongside the drag-to-grant guide."))
        }
        .task {
            await coordinator.refresh(force: true)
            coordinator.startLiveMonitor()
        }
        .onDisappear {
            coordinator.stopGuidedAuth()
            coordinator.stopLiveMonitor()
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active {
                Task { await coordinator.refresh(silent: true, force: true) }
            }
        }
        .onReceive(NotificationCenter.default.publisher(for: platformAppDidBecomeActiveNotification)) { _ in
            Task { await coordinator.refresh(silent: true, force: true) }
        }
    }

    private var translocatedBanner: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label {
                Text("App is running from a disk image or translocated path")
                    .font(AppFont.font(.body, weight: .semibold))
            } icon: {
                Image(systemName: "exclamationmark.triangle.fill")
                    .foregroundStyle(PebbleTheme.warning)
            }
            Text(PebbleI18n.t("perm_move_to_apps_hint", fallback: "Move Pebble Remote Desktop into /Applications so macOS can remember Screen Recording and Accessibility permissions reliably."))
                .font(AppFont.font(.caption))
                .foregroundStyle(.secondary)
            Button("Reveal in Finder") {
                coordinator.revealRunningAppInFinder()
            }
            .buttonStyle(.bordered)
            .controlSize(platformControlSize)
        }
        .padding(.vertical, 4)
    }

    private var signatureChangedBanner: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label {
                Text("App signature changed — previous macOS permissions may be stale")
                    .font(AppFont.font(.body, weight: .semibold))
            } icon: {
                Image(systemName: "key.slash.fill")
                    .foregroundStyle(PebbleTheme.warning)
            }
            Text("If System Settings will not toggle or remove an old entry, reset stale records below and grant again.")
                .font(AppFont.font(.caption))
                .foregroundStyle(.secondary)
            Button("Reset Stale Permissions") {
                Task { await coordinator.resetAllTCC() }
            }
            .buttonStyle(.borderedProminent)
            .tint(PebbleTheme.accent)
            .pebbleProminentForeground(disabled: !coordinator.busyItemId.isEmpty)
            .controlSize(platformControlSize)
            .disabled(!coordinator.busyItemId.isEmpty)
        }
        .padding(.vertical, 4)
    }

    @ViewBuilder
    private var guidedControlsRow: some View {
        let ready = coordinator.allRemoteDesktopGranted
        if coordinator.guidedAutoChain,
           let activeItem = coordinator.remoteDesktopItems.first(where: { $0.id == coordinator.guidedActiveItemId }) {
            HStack(spacing: 10) {
                ProgressView()
                    .controlSize(platformInlineProgressControlSize)
                Text("Waiting for \(displayName(for: activeItem))…")
                    .font(AppFont.font(.secondary))
                    .foregroundStyle(.primary)
                Spacer(minLength: 8)
                Button("Stop") {
                    coordinator.stopGuidedAuth()
                }
                .buttonStyle(.bordered)
                .controlSize(platformControlSize)
            }
            .padding(.vertical, 2)
        } else if !ready && coordinator.hasPromptableRemoteDesktop {
            PebbleFlowLayout(spacing: 8) {
                Button("Enable Remote Desktop Permissions") {
                    Task { await coordinator.startGuidedAuth() }
                }
                .buttonStyle(.borderedProminent)
                .tint(PebbleTheme.accent)
                .pebbleProminentForeground(disabled: coordinator.requesting || !coordinator.busyItemId.isEmpty)
                .controlSize(platformControlSize)
                .disabled(coordinator.requesting || !coordinator.busyItemId.isEmpty)

                if coordinator.hasAnyNeedsRestart && platformHasLocalHostDaemon && isLocalHostLoopback {
                    Button("Reload Service to Apply") {
                        Task { await coordinator.reloadServiceNow() }
                    }
                    .buttonStyle(.bordered)
                    .controlSize(platformControlSize)
                    .disabled(coordinator.busyItemId == "reload")
                }
            }
            .padding(.vertical, 2)
        } else if coordinator.hasAnyNeedsRestart && platformHasLocalHostDaemon && isLocalHostLoopback {
            Button("Reload Service to Apply") {
                Task { await coordinator.reloadServiceNow() }
            }
            .buttonStyle(.bordered)
            .controlSize(platformControlSize)
            .disabled(coordinator.busyItemId == "reload")
        }
    }

    @ViewBuilder
    private func permissionRow(_ item: PebbleDesktopPermissionItem) -> some View {
        let resolved = item.isResolved
        let rowBusy = coordinator.requesting || coordinator.busyItemId == item.id || coordinator.busyItemId == "reload" || coordinator.busyItemId == "reset_all"
        let attempted = coordinator.hasAttempted(item)
        let canReset = coordinator.canResetTCC(for: item)
        let isGuidedTarget = coordinator.guidedAutoChain && coordinator.guidedActiveItemId == item.id
        let statusPair = statusLabelAndColor(for: item, isGuidedTarget: isGuidedTarget)

        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                Image(systemName: resolved ? "checkmark.shield.fill" : "exclamationmark.shield.fill")
                    .foregroundStyle(resolved ? PebbleTheme.success : (item.permissionStatus == .denied ? PebbleTheme.danger : PebbleTheme.warning))
                    .accessibilityHidden(true)
                Text(displayName(for: item))
                    .font(AppFont.font(.body, weight: .semibold))
                Spacer(minLength: 8)
                Text(statusPair.label)
                    .font(AppFont.font(.caption, weight: .semibold))
                    .foregroundStyle(statusPair.color)
            }

            if !resolved {
                let desc = displayDescription(for: item)
                if !desc.isEmpty {
                    Text(desc)
                        .font(AppFont.font(.secondary))
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }

                if canReset {
                    Text("Already toggled on in System Settings without being detected? Reset the stale authorization record and re-request.")
                        .font(AppFont.font(.caption))
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }

                if (item.canPrompt == true) || (item.canOpenSettings ?? true) {
                    PebbleFlowLayout(spacing: 8) {
                        if item.canPrompt == true && !attempted && item.permissionStatus != .denied {
                            Button("Enable") {
                                Task { await coordinator.requestItem(item, openSettings: false) }
                            }
                            .buttonStyle(.borderedProminent)
                            .tint(PebbleTheme.accent)
                            .pebbleProminentForeground(disabled: rowBusy)
                            .controlSize(platformControlSize)
                            .disabled(rowBusy)

                            if item.canOpenSettings ?? true {
                                Button("System Settings") {
                                    Task { await coordinator.requestItem(item, openSettings: true) }
                                }
                                .buttonStyle(.bordered)
                                .controlSize(platformControlSize)
                                .disabled(rowBusy)
                            }
                        } else if item.canOpenSettings ?? true {
                            Button("System Settings") {
                                Task { await coordinator.requestItem(item, openSettings: true) }
                            }
                            .buttonStyle(.borderedProminent)
                            .tint(PebbleTheme.accent)
                            .pebbleProminentForeground(disabled: rowBusy)
                            .controlSize(platformControlSize)
                            .disabled(rowBusy)

                            if item.canPrompt == true {
                                Button("Request") {
                                    Task { await coordinator.requestItem(item, openSettings: false) }
                                }
                                .buttonStyle(.bordered)
                                .controlSize(platformControlSize)
                                .disabled(rowBusy)
                            }
                        }

                        if canReset {
                            Button("Reset & Retry") {
                                Task { await coordinator.requestItem(item, openSettings: false, reset: true) }
                            }
                            .buttonStyle(.bordered)
                            .controlSize(platformControlSize)
                            .disabled(rowBusy)
                        }
                    }
                    .padding(.top, 2)
                }
            } else if item.needsRestart == true && platformHasLocalHostDaemon && isLocalHostLoopback {
                Button("Reload Service to Apply") {
                    Task { await coordinator.reloadServiceNow() }
                }
                .buttonStyle(.bordered)
                .controlSize(platformControlSize)
                .disabled(rowBusy)
            }
        }
        .padding(.vertical, 3)
    }

    private func displayName(for item: PebbleDesktopPermissionItem) -> String {
        switch item.id {
        case "screen_recording": return PebbleI18n.t("settings_perm_screen_recording", fallback: "Screen Recording")
        case "accessibility": return PebbleI18n.t("settings_perm_accessibility", fallback: "Accessibility")
        case "input_monitoring": return PebbleI18n.t("settings_perm_input_monitoring", fallback: "Input Monitoring")
        case "automation": return PebbleI18n.t("settings_perm_automation", fallback: "Automation (System Events)")
        case "full_disk_access": return PebbleI18n.t("settings_perm_full_disk_access", fallback: "Full Disk Access")
        default: return item.name.isEmpty ? item.id : item.name
        }
    }

    private func displayDescription(for item: PebbleDesktopPermissionItem) -> String {
        if !item.description.isEmpty {
            return item.description
        }
        switch item.id {
        case "screen_recording":
            return "Capture this Mac's desktop screen for live remote desktop preview."
        case "accessibility":
            return "Control mouse, scroll, keyboard shortcuts, and desktop windows remotely."
        case "input_monitoring":
            return "Inject remote keyboard events and pass through shortcuts."
        case "automation":
            return "Switch focused apps, list desktop windows, and run AppleScript automation."
        case "full_disk_access":
            return "Optional; access protected system directories or sandboxed app data."
        default:
            return ""
        }
    }

    private func statusLabelAndColor(
        for item: PebbleDesktopPermissionItem,
        isGuidedTarget: Bool
    ) -> (label: String, color: Color) {
        if isGuidedTarget && !item.isResolved {
            return ("Auto-detecting…", PebbleTheme.warning)
        }
        switch item.permissionStatus {
        case .granted:
            return (item.needsRestart == true ? "Granted · Restart Needed" : "Granted", PebbleTheme.success)
        case .requested:
            return ("Requested", PebbleTheme.success)
        case .denied:
            return ("Denied", PebbleTheme.danger)
        case .notRequired, .unsupported:
            return ("Not required", PebbleTheme.textMuted)
        case .notDetermined:
            return ("Not Requested", PebbleTheme.textSecondary)
        default:
            return ("Unknown", PebbleTheme.textSecondary)
        }
    }
}
