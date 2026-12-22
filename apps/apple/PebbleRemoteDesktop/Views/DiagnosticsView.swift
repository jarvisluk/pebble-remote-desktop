import PebbleDesktopKit
import SwiftUI

struct DiagnosticsView: View {
    @EnvironmentObject var client: RemoteClient
    @Environment(\.dismiss) private var dismiss

    var isModal: Bool = false

    var body: some View {
        DiagnosticsContentView(
            session: client.desktopSession,
            isModal: isModal,
            onDismiss: { dismiss() }
        )
    }
}

private struct DiagnosticsContentView: View {
    @EnvironmentObject var client: RemoteClient
    @ObservedObject var session: SmoothDesktopSession
    let isModal: Bool
    let onDismiss: () -> Void

    @State private var isRefreshing: Bool = false
    @State private var isRunningSpeedtest: Bool = false
    @State private var speedtestResult: SpeedtestResult? = nil
    @State private var selectedLogCategory: String = ""
    @State private var diagLogs: [DiagLogEntry] = []
    @State private var isLoadingLogs: Bool = false

    private var connectionLabel: String {
        switch client.connectionState {
        case .connected: return "Connected"
        case .connecting: return "Connecting"
        case .disconnected: return "Disconnected"
        }
    }

    private var connectionColor: Color {
        switch client.connectionState {
        case .connected: return PebbleTheme.success
        case .connecting: return PebbleTheme.warning
        case .disconnected: return PebbleTheme.textMuted
        }
    }

    private var resolutionText: String {
        guard session.videoWidth > 0, session.videoHeight > 0 else { return "—" }
        return "\(session.videoWidth) × \(session.videoHeight)"
    }

    private var activeHostLabel: String {
        if let name = client.activeComputerName, !name.isEmpty {
            return name
        }
        if let hostname = client.hostInfo?.hostname, !hostname.isEmpty {
            return hostname.hasSuffix(".local") ? String(hostname.dropLast(6)) : hostname
        }
        return client.hasConfiguredHost ? client.hostURLString : "Not Configured"
    }

    var body: some View {
        List {
            // MARK: - Connection Health
            Section("Connection Health") {
                HStack {
                    Label("Status", systemImage: "network")
                    Spacer()
                    HStack(spacing: 6) {
                        Circle()
                            .fill(connectionColor)
                            .frame(width: 8, height: 8)
                        Text(connectionLabel)
                            .foregroundStyle(.secondary)
                    }
                }

                LabeledContent("Active Computer", value: activeHostLabel)

                if client.hasConfiguredHost {
                    LabeledContent("Endpoint") {
                        Text(client.hostURLString)
                            .font(.footnote.monospaced())
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                }

                if let err = client.connectionError, !err.isEmpty {
                    Label {
                        Text(err)
                            .font(.footnote)
                            .foregroundStyle(PebbleTheme.danger)
                    } icon: {
                        Image(systemName: "exclamationmark.triangle.fill")
                            .foregroundStyle(PebbleTheme.danger)
                    }
                }
            }

            // MARK: - Live Stream Telemetry
            Section("Live Stream Telemetry") {
                LabeledContent("Decoder / Codec", value: session.codecLabel)
                LabeledContent("Frame Rate", value: String(format: "%.1f FPS", session.fps))
                LabeledContent("Bitrate", value: DesktopTelemetryFormat.bitrateString(kbps: session.liveBitrateKbps))
                LabeledContent("Round-Trip (RTT)", value: DesktopTelemetryFormat.rttString(ms: session.rttMs))
                LabeledContent("Resolution", value: resolutionText)
                LabeledContent("Quality Preset", value: session.preset.label)
                LabeledContent("Pointer Mode", value: session.pointerMode.title)
                LabeledContent("Remote Audio", value: session.audioEnabled ? "Active" : "Muted")
                LabeledContent("Privacy Curtain", value: session.curtainEnabled ? "On" : "Off")
                LabeledContent("View-Only Mode", value: session.viewOnly ? "Enabled" : "Interactive")
            }

            // MARK: - Host Diagnostics (/api/diagnostics)
            Section {
                if let diag = client.hostDiagnostics {
                    LabeledContent("Host App", value: diag.app.isEmpty ? "pebble-remote-desktop" : diag.app)
                    LabeledContent("Host Version", value: diag.version.isEmpty ? "—" : diag.version)
                    LabeledContent("Hostname", value: diag.hostname.isEmpty ? "—" : diag.hostname)
                    LabeledContent("Platform", value: [diag.os, diag.arch].filter { !$0.isEmpty }.joined(separator: "/"))
                    LabeledContent("Uptime", value: formatUptime(diag.uptimeSeconds))
                    LabeledContent("Pebble Linked", value: diag.pebbleLinked ? "Yes" : "Standalone")
                    LabeledContent("Pebble Daemon", value: diag.pebbleDaemonReachable ? "Reachable" : "Unavailable")
                    LabeledContent("Paired Devices", value: "\(diag.pairedPeerCount)")
                    LabeledContent("Active Invites", value: "\(diag.activeInviteCount)")
                    LabeledContent("Vault Items", value: "\(diag.vaultItemCount)")
                    LabeledContent("Audit Events", value: "\(diag.auditEventCount)")
                } else if client.diagnosticsUnsupported {
                    Label {
                        Text(diagLocalized("apple_diagnostics_unsupported", fallback: "Host version is outdated and does not support /api/diagnostics yet."))
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                    } icon: {
                        Image(systemName: "info.circle")
                            .foregroundStyle(.secondary)
                    }
                } else if !client.hasConfiguredHost {
                    Text("Add or connect to a host to inspect host diagnostics.")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                } else {
                    HStack(spacing: 10) {
                        if isRefreshing {
                            ProgressView()
                                .controlSize(.small)
                        }
                        Text(isRefreshing ? "Fetching host diagnostics…" : "Host diagnostics unavailable. Pull to refresh.")
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                    }
                }
            } header: {
                Text("Host Diagnostics")
            }

            // MARK: - Network Speedtest Debug
            Section(diagLocalized("diagSpeedtestTitle", fallback: "Network Speedtest")) {
                Button {
                    Task { await runSpeedtest() }
                } label: {
                    HStack(spacing: 8) {
                        if isRunningSpeedtest {
                            ProgressView()
                                .controlSize(platformInlineProgressControlSize)
                        } else {
                            Image(systemName: "speedometer")
                        }
                        Text(
                            isRunningSpeedtest
                                ? diagLocalized("diagSpeedtestRunning", fallback: "Running Speedtest…")
                                : diagLocalized("diagSpeedtestRun", fallback: "Run Speedtest")
                        )
                    }
                    .foregroundStyle(PebbleTheme.accent)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
                .disabled(isRunningSpeedtest || !client.hasConfiguredHost)

                if let res = speedtestResult {
                    LabeledContent(
                        diagLocalized("diagSpeedtestRtt", fallback: "RTT (Min / Avg / P95)"),
                        value: String(format: "%.1f / %.1f / %.1f ms", res.rttMinMs, res.rttAvgMs, res.rttP95Ms)
                    )
                    LabeledContent(
                        diagLocalized("diagSpeedtestJitter", fallback: "Jitter"),
                        value: String(format: "%.1f ms", res.jitterMs)
                    )
                    LabeledContent(
                        diagLocalized("diagSpeedtestDownlink", fallback: "Downlink"),
                        value: String(format: "%.1f Mbps", res.downlinkMbps)
                    )
                    LabeledContent(
                        diagLocalized("diagSpeedtestUplink", fallback: "Uplink"),
                        value: String(format: "%.1f Mbps", res.uplinkMbps)
                    )
                    if let err = res.err, !err.isEmpty {
                        Text(err)
                            .font(.footnote)
                            .foregroundStyle(PebbleTheme.danger)
                    }
                }
            }

            // MARK: - Debug & Perf Telemetry Logs
            Section(diagLocalized("diagLogsTitle", fallback: "Telemetry Logs")) {
                Picker(diagLocalized("diagLogsTitle", fallback: "Telemetry Logs"), selection: $selectedLogCategory) {
                    Text(diagLocalized("diagLogsFilterAll", fallback: "All")).tag("")
                    Text(diagLocalized("diagLogsFilterPerf", fallback: "Perf")).tag("perf")
                    Text(diagLocalized("diagLogsFilterDesktop", fallback: "Desktop")).tag("desktop")
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .onChange(of: selectedLogCategory) { _, _ in
                    Task { await refreshLogs() }
                }

                HStack(spacing: 12) {
                    Button {
                        Task { await refreshLogs() }
                    } label: {
                        Label(
                            diagLocalized("diagLogsRefresh", fallback: "Refresh"),
                            systemImage: "arrow.clockwise"
                        )
                    }
                    .disabled(isLoadingLogs)

                    Spacer()

                    Button(role: .destructive) {
                        Task { await clearLogs() }
                    } label: {
                        Label(
                            diagLocalized("diagLogsClear", fallback: "Clear"),
                            systemImage: "trash"
                        )
                    }
                }
                .buttonStyle(.borderless)
                .font(.footnote)

                if diagLogs.isEmpty {
                    Text(diagLocalized("diagLogsEmpty", fallback: "No telemetry logs yet."))
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                } else {
                    ForEach(diagLogs.suffix(50).reversed()) { entry in
                        VStack(alignment: .leading, spacing: 3) {
                            HStack(spacing: 6) {
                                Text(entry.level.uppercased())
                                    .font(.caption2.monospaced().weight(.semibold))
                                    .foregroundStyle(logLevelColor(entry.level))
                                Text("[\(entry.category)]")
                                    .font(.caption2.monospaced())
                                    .foregroundStyle(.secondary)
                                Spacer()
                                Text(formatLogTime(entry.ts))
                                    .font(.caption2.monospaced())
                                    .foregroundStyle(.secondary)
                            }
                            Text(entry.message)
                                .font(.caption.monospaced())
                                .lineLimit(3)
                        }
                        .padding(.vertical, 2)
                    }
                }
            }

            // MARK: - Host Permissions
            if let info = client.hostInfo, info.isMacOSHost {
                Section("Host Permissions") {
                    permissionRow("Screen Recording", granted: info.permissions.screenRecording)
                    permissionRow("Accessibility", granted: info.permissions.accessibility)
                }
            }
        }
        .pebbleGroupedListStyle()
        .navigationTitle("Diagnostics")
        .pebbleNavTitleDisplayMode(.inline)
        .refreshable {
            await refreshAll()
        }
        .toolbar {
            if isModal {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Done") { onDismiss() }
                }
            }
            ToolbarItem(placement: platformToolbarTrailingPlacement) {
                ShareLink(
                    item: buildDiagnosticReport(),
                    subject: Text("Pebble Remote Desktop Diagnostics")
                ) {
                    Label("Export Diagnostics Report", systemImage: "square.and.arrow.up")
                }
                .accessibilityLabel("Export Diagnostics Report")
            }
        }
        .task {
            await refreshAll()
        }
    }

    private func permissionRow(_ title: String, granted: Bool) -> some View {
        HStack {
            Text(title)
            Spacer()
            Label(granted ? "Granted" : "Required", systemImage: granted ? "checkmark.circle.fill" : "exclamationmark.triangle.fill")
                .font(.footnote.weight(.semibold))
                .foregroundStyle(granted ? PebbleTheme.success : PebbleTheme.warning)
        }
    }

    private func refreshAll() async {
        isRefreshing = true
        async let info: Void = client.refreshInfo()
        async let diag: Void = client.refreshDiagnostics()
        async let logs: Void = refreshLogs()
        _ = await (info, diag, logs)
        isRefreshing = false
    }

    private func runSpeedtest() async {
        guard !isRunningSpeedtest, client.hasConfiguredHost else { return }
        isRunningSpeedtest = true
        let result = await SpeedtestClient.run(
            client: client,
            target: client.activeDesktopTarget
        )
        speedtestResult = result
        isRunningSpeedtest = false
        await refreshLogs()
    }

    private func refreshLogs() async {
        isLoadingLogs = true
        if client.hasConfiguredHost {
            _ = await ClientDiagnosticsLogger.shared.flushNow()
            if let remote = try? await client.fetchDebugLogs(category: selectedLogCategory, limit: 200) {
                diagLogs = remote.entries
                isLoadingLogs = false
                return
            }
        }
        diagLogs = ClientDiagnosticsLogger.shared.localEntries(category: selectedLogCategory, limit: 200)
        isLoadingLogs = false
    }

    private func clearLogs() async {
        ClientDiagnosticsLogger.shared.clearLocal()
        if client.hasConfiguredHost {
            try? await client.clearDebugLogs()
        }
        diagLogs = []
    }

    private func logLevelColor(_ level: String) -> Color {
        switch level.lowercased() {
        case "error": return PebbleTheme.danger
        case "warn": return PebbleTheme.warning
        default: return PebbleTheme.accent
        }
    }

    private static let logTimeFormatter: DateFormatter = {
        let f = DateFormatter()
        f.dateFormat = "HH:mm:ss"
        return f
    }()

    private static let reportISOFormatter = ISO8601DateFormatter()

    private func formatLogTime(_ tsMs: Int64) -> String {
        let date = Date(timeIntervalSince1970: TimeInterval(tsMs) / 1000.0)
        return Self.logTimeFormatter.string(from: date)
    }

    private func formatUptime(_ seconds: Int) -> String {
        guard seconds > 0 else { return "—" }
        let days = seconds / 86400
        let hours = (seconds % 86400) / 3600
        let mins = (seconds % 3600) / 60
        if days > 0 {
            return "\(days)d \(hours)h \(mins)m"
        } else if hours > 0 {
            return "\(hours)h \(mins)m"
        } else {
            return "\(max(1, mins))m"
        }
    }

    private func buildDiagnosticReport() -> String {
        let appVersion = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "1.0.0"
        let buildNumber = Bundle.main.infoDictionary?["CFBundleVersion"] as? String ?? "1"
        var lines: [String] = [
            "Pebble Remote Desktop — Diagnostic Report",
            "Generated: \(Self.reportISOFormatter.string(from: Date()))",
            "Client: \(platformClientDescription(version: appVersion, build: buildNumber))",
            "",
            "[Connection]",
            "Status: \(connectionLabel)",
            "Active Computer: \(activeHostLabel)",
            "Endpoint: \(client.hasConfiguredHost ? client.hostURLString : "None")",
            "Error: \(client.connectionError ?? "None")",
            "",
            "[Live Stream Telemetry]",
            "Codec: \(session.codecLabel)",
            "FPS: \(String(format: "%.1f", session.fps))",
            "Bitrate: \(DesktopTelemetryFormat.bitrateString(kbps: session.liveBitrateKbps))",
            "RTT: \(DesktopTelemetryFormat.rttString(ms: session.rttMs))",
            "Resolution: \(resolutionText)",
            "Preset: \(session.preset.label)",
            "Pointer Mode: \(session.pointerMode.title)",
            "Audio: \(session.audioEnabled ? "Active" : "Muted")",
            "Privacy Curtain: \(session.curtainEnabled ? "On" : "Off")",
            "View-Only: \(session.viewOnly ? "Enabled" : "Interactive")"
        ]

        if let diag = client.hostDiagnostics {
            lines.append(contentsOf: [
                "",
                "[Host Diagnostics]",
                "App: \(diag.app) \(diag.version)",
                "Hostname: \(diag.hostname)",
                "Platform: \(diag.os)/\(diag.arch)",
                "Uptime: \(formatUptime(diag.uptimeSeconds))",
                "Pebble Linked: \(diag.pebbleLinked)",
                "Pebble Daemon Reachable: \(diag.pebbleDaemonReachable)",
                "Paired Devices: \(diag.pairedPeerCount)",
                "Active Invites: \(diag.activeInviteCount)",
                "Vault Items: \(diag.vaultItemCount)",
                "Audit Events: \(diag.auditEventCount)"
            ])
        } else if client.diagnosticsUnsupported {
            lines.append(contentsOf: [
                "",
                "[Host Diagnostics]",
                "Unsupported by host (HTTP 404 — legacy host version)"
            ])
        }

        if let info = client.hostInfo, info.isMacOSHost {
            lines.append(contentsOf: [
                "",
                "[Host Permissions]",
                "Screen Recording: \(info.permissions.screenRecording ? "Granted" : "Required")",
                "Accessibility: \(info.permissions.accessibility ? "Granted" : "Required")"
            ])
        }

        if let res = speedtestResult {
            lines.append(contentsOf: [
                "",
                "[Network Speedtest]",
                String(format: "RTT (min/avg/p95): %.1f / %.1f / %.1f ms", res.rttMinMs, res.rttAvgMs, res.rttP95Ms),
                String(format: "Jitter: %.1f ms", res.jitterMs),
                String(format: "Downlink: %.1f Mbps", res.downlinkMbps),
                String(format: "Uplink: %.1f Mbps", res.uplinkMbps),
                "Status: \(res.status)"
            ])
        }

        if !diagLogs.isEmpty {
            lines.append("")
            lines.append("[Recent Telemetry Logs (\(diagLogs.count))]")
            for entry in diagLogs.suffix(30) {
                lines.append("\(formatLogTime(entry.ts)) [\(entry.level.uppercased())][\(entry.category)] \(entry.message)")
            }
        }

        return lines.joined(separator: "\n")
    }
}
