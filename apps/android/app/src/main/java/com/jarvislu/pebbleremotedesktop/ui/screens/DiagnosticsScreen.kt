package com.jarvislu.pebbleremotedesktop.ui.screens

import android.content.Intent
import android.media.MediaCodecList
import android.media.MediaFormat
import android.os.Build
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.jarvislu.pebbleremotedesktop.BuildConfig
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.data.diagLocalized
import com.jarvislu.pebbleremotedesktop.ui.theme.MonoFont
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcon
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcons
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

private data class HardwareDecoderInfo(
    val name: String,
    val codec: String,
    val isHardware: Boolean,
)

private fun queryLocalVideoDecoders(): List<HardwareDecoderInfo> = runCatching {
    val list = MediaCodecList(MediaCodecList.REGULAR_CODECS)
    buildList {
        for (info in list.codecInfos) {
            if (info.isEncoder) continue
            val isHw = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                info.isHardwareAccelerated && !info.isSoftwareOnly
            } else {
                val lower = info.name.lowercase()
                !lower.startsWith("omx.google.") && !lower.startsWith("c2.android.")
            }
            for (type in info.supportedTypes) {
                val label = when {
                    type.equals(MediaFormat.MIMETYPE_VIDEO_HEVC, ignoreCase = true) -> "HEVC (H.265)"
                    type.equals(MediaFormat.MIMETYPE_VIDEO_AVC, ignoreCase = true) -> "H.264 (AVC)"
                    else -> null
                }
                if (label != null) {
                    add(HardwareDecoderInfo(name = info.name, codec = label, isHardware = isHw))
                }
            }
        }
    }.sortedWith(compareByDescending<HardwareDecoderInfo> { it.isHardware }.thenBy { it.codec }.thenBy { it.name })
}.getOrDefault(emptyList())

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun DiagnosticsScreen(
    state: RemoteAppState,
    onBack: () -> Unit,
) {
    val cs = MaterialTheme.colorScheme
    val context = LocalContext.current
    val decoders = remember { queryLocalVideoDecoders() }
    val hwDecoders = remember(decoders) { decoders.filter { it.isHardware } }

    LaunchedEffect(state.hostUrl) {
        state.loadDiagnostics()
        state.loadDebugLogs()
    }

    fun buildReportText(): String = buildString {
        appendLine("Pebble Remote Desktop Diagnostics")
        appendLine("App: ${BuildConfig.VERSION_NAME} (${BuildConfig.VERSION_CODE})")
        appendLine("Device: ${Build.MANUFACTURER} ${Build.MODEL} (Android ${Build.VERSION.RELEASE}, API ${Build.VERSION.SDK_INT})")
        appendLine("Active Host: ${state.hostUrl.ifBlank { "None" }}")
        appendLine()
        appendLine("[Live Stream]")
        appendLine("Status: ${state.streamStatus}")
        appendLine("Codec: ${state.activeCodec}")
        appendLine("FPS: ${state.measuredFps} (target ${state.targetFps})")
        appendLine("RTT: ${if (state.rttMs >= 0) "${state.rttMs} ms" else "N/A"}")
        appendLine("Bitrate: ${if (state.bitrateKbps > 0) "${state.bitrateKbps} kbps" else "N/A"}")
        appendLine("Resolution: ${if (state.frameWidth > 0) "${state.frameWidth}x${state.frameHeight}" else "N/A"}")
        appendLine()
        appendLine("[Local Hardware Decoders (${hwDecoders.size})]")
        if (hwDecoders.isEmpty()) {
            appendLine("None detected (software fallback)")
        } else {
            hwDecoders.forEach { d -> appendLine("- ${d.codec}: ${d.name}") }
        }
        appendLine()
        appendLine("[Host Diagnostics]")
        val diag = state.hostDiagnostics
        if (diag != null) {
            appendLine("App: ${diag.app} ${diag.version}")
            appendLine("Host: ${diag.hostname} (${diag.os}/${diag.arch})")
            appendLine("Uptime: ${formatUptime(diag.uptimeSeconds)}")
            appendLine("Pebble Linked: ${diag.pebbleLinked}, Daemon Reachable: ${diag.pebbleDaemonReachable}")
            appendLine("Peers: ${diag.pairedPeerCount}, Invites: ${diag.activeInviteCount}, Vault: ${diag.vaultItemCount}, Audit: ${diag.auditEventCount}")
        } else if (state.diagnosticsUnsupported) {
            appendLine("Endpoint /api/diagnostics not supported by this host (404).")
        } else {
            appendLine("Unavailable: ${state.diagnosticsError ?: "Not loaded"}")
        }
        state.speedtestResult?.let { res ->
            appendLine()
            appendLine("[Network Speedtest]")
            appendLine("RTT (min/avg/p95): %.1f / %.1f / %.1f ms".format(Locale.US, res.rttMinMs, res.rttAvgMs, res.rttP95Ms))
            appendLine("Jitter: %.1f ms".format(Locale.US, res.jitterMs))
            appendLine("Downlink: %.1f Mbps".format(Locale.US, res.downlinkMbps))
            appendLine("Uplink: %.1f Mbps".format(Locale.US, res.uplinkMbps))
            appendLine("Status: ${res.status}")
        }
        if (state.diagLogs.isNotEmpty()) {
            appendLine()
            appendLine("[Recent Telemetry Logs (${state.diagLogs.size})]")
            state.diagLogs.takeLast(30).forEach { entry ->
                appendLine("${formatLogTime(entry.ts)} [${entry.level.uppercase()}][${entry.category}] ${entry.message}")
            }
        }
    }

    Scaffold(
        modifier = Modifier
            .fillMaxSize()
            .statusBarsPadding(),
        containerColor = cs.background,
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        topBar = {
            TopAppBar(
                windowInsets = WindowInsets(0, 0, 0, 0),
                navigationIcon = {
                    IconButton(onClick = onBack) {
                        PebbleIcon(
                            iconRes = PebbleIcons.ArrowBack,
                            contentDescription = "Back",
                            tint = cs.onBackground,
                        )
                    }
                },
                title = {
                    Text(
                        text = "Diagnostics",
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.Bold,
                    )
                },
                actions = {
                    IconButton(
                        onClick = { state.loadDiagnostics() },
                        enabled = !state.isLoadingDiagnostics,
                    ) {
                        if (state.isLoadingDiagnostics) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(18.dp),
                                strokeWidth = 2.dp,
                                color = cs.primary,
                            )
                        } else {
                            PebbleIcon(
                                iconRes = PebbleIcons.Refresh,
                                contentDescription = "Refresh Diagnostics",
                                tint = cs.onSurfaceVariant,
                                size = 22.dp,
                            )
                        }
                    }
                },
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = cs.background,
                    titleContentColor = cs.onBackground,
                ),
            )
        },
    ) { innerPadding ->
        LazyColumn(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding),
            contentPadding = PaddingValues(horizontal = 16.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            // Section 1: Live Stream Telemetry
            item(key = "diag-stream") {
                DiagSectionHeader("Live Stream Telemetry")
                DiagCard {
                    DiagRow("Stream Status", state.streamStatus.name)
                    HorizontalDivider(color = cs.outlineVariant)
                    DiagRow("Active Codec", state.activeCodec)
                    HorizontalDivider(color = cs.outlineVariant)
                    DiagRow("Frame Rate", "${state.measuredFps} / ${state.targetFps} FPS")
                    HorizontalDivider(color = cs.outlineVariant)
                    DiagRow("Round-Trip Time (RTT)", if (state.rttMs >= 0) "${state.rttMs} ms" else "—")
                    HorizontalDivider(color = cs.outlineVariant)
                    DiagRow("Bitrate", if (state.bitrateKbps > 0) "${state.bitrateKbps} kbps" else "—")
                    HorizontalDivider(color = cs.outlineVariant)
                    DiagRow(
                        "Resolution",
                        if (state.frameWidth > 0 && state.frameHeight > 0) "${state.frameWidth}×${state.frameHeight}" else "—",
                    )
                }
            }

            // Section 2: Local MediaCodec Hardware Decoders
            item(key = "diag-codecs") {
                DiagSectionHeader("Local Hardware Decoders (${hwDecoders.size})")
                DiagCard {
                    if (hwDecoders.isEmpty()) {
                        ListItem(
                            headlineContent = { Text("No hardware HEVC/H.264 decoders detected") },
                            supportingContent = { Text("Streaming will fall back to software or V2 JPEG.") },
                            colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                        )
                    } else {
                        hwDecoders.forEachIndexed { idx, dec ->
                            if (idx > 0) HorizontalDivider(color = cs.outlineVariant)
                            ListItem(
                                headlineContent = { Text(dec.codec, fontWeight = FontWeight.Medium) },
                                supportingContent = { Text(dec.name, fontFamily = MonoFont) },
                                colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                            )
                        }
                    }
                }
            }

            // Section 3: Host Health (/api/diagnostics)
            item(key = "diag-host") {
                DiagSectionHeader("Host Health")
                DiagCard {
                    val diag = state.hostDiagnostics
                    when {
                        state.isLoadingDiagnostics && diag == null -> {
                            ListItem(
                                headlineContent = { Text("Loading host diagnostics…") },
                                trailingContent = {
                                    CircularProgressIndicator(
                                        modifier = Modifier.size(18.dp),
                                        strokeWidth = 2.dp,
                                    )
                                },
                                colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                            )
                        }
                        state.diagnosticsUnsupported -> {
                            ListItem(
                                headlineContent = { Text("Host diagnostics not available") },
                                supportingContent = {
                                    Text("This host does not expose /api/diagnostics yet (HTTP 404). Update the host daemon to enable detailed health metrics.")
                                },
                                colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                            )
                        }
                        diag == null -> {
                            ListItem(
                                headlineContent = { Text("Host unreachable") },
                                supportingContent = { Text(state.diagnosticsError ?: "Connect to a host to view health metrics.") },
                                colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                            )
                        }
                        else -> {
                            DiagRow("Application", "${diag.app.ifBlank { "pebble-remote-desktop" }} ${diag.version}".trim())
                            HorizontalDivider(color = cs.outlineVariant)
                            DiagRow("Host", "${diag.hostname.ifBlank { "—" }} (${diag.os}/${diag.arch})")
                            HorizontalDivider(color = cs.outlineVariant)
                            DiagRow("Uptime", formatUptime(diag.uptimeSeconds))
                            HorizontalDivider(color = cs.outlineVariant)
                            DiagRow("Pebble Daemon", if (diag.pebbleLinked) {
                                if (diag.pebbleDaemonReachable) "Linked & Reachable" else "Linked (Unreachable)"
                            } else {
                                "Standalone"
                            })
                            HorizontalDivider(color = cs.outlineVariant)
                            DiagRow("Paired Peers", "${diag.pairedPeerCount}")
                            HorizontalDivider(color = cs.outlineVariant)
                            DiagRow("Active Invites", "${diag.activeInviteCount}")
                            HorizontalDivider(color = cs.outlineVariant)
                            DiagRow("Vault Items", "${diag.vaultItemCount}")
                            HorizontalDivider(color = cs.outlineVariant)
                            DiagRow("Audit Events", "${diag.auditEventCount}")
                        }
                    }
                }
            }

            // Section 4: Network Speedtest Debug
            item(key = "diag-speedtest") {
                DiagSectionHeader(diagLocalized("diagSpeedtestTitle", "Network Speedtest"))
                DiagCard {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 16.dp, vertical = 12.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        FilledTonalButton(
                            onClick = { state.runSpeedtest() },
                            enabled = !state.isRunningSpeedtest && state.hostUrl.isNotBlank(),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            if (state.isRunningSpeedtest) {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(16.dp),
                                    strokeWidth = 2.dp,
                                )
                                Spacer(Modifier.width(8.dp))
                                Text(diagLocalized("diagSpeedtestRunning", "Running Speedtest…"))
                            } else {
                                Text(diagLocalized("diagSpeedtestRun", "Run Speedtest"))
                            }
                        }
                    }
                    val res = state.speedtestResult
                    if (res != null) {
                        HorizontalDivider(color = cs.outlineVariant)
                        DiagRow(
                            diagLocalized("diagSpeedtestRtt", "RTT (Min / Avg / P95)"),
                            "%.1f / %.1f / %.1f ms".format(Locale.US, res.rttMinMs, res.rttAvgMs, res.rttP95Ms),
                        )
                        HorizontalDivider(color = cs.outlineVariant)
                        DiagRow(
                            diagLocalized("diagSpeedtestJitter", "Jitter"),
                            "%.1f ms".format(Locale.US, res.jitterMs),
                        )
                        HorizontalDivider(color = cs.outlineVariant)
                        DiagRow(
                            diagLocalized("diagSpeedtestDownlink", "Downlink"),
                            "%.1f Mbps".format(Locale.US, res.downlinkMbps),
                        )
                        HorizontalDivider(color = cs.outlineVariant)
                        DiagRow(
                            diagLocalized("diagSpeedtestUplink", "Uplink"),
                            "%.1f Mbps".format(Locale.US, res.uplinkMbps),
                        )
                        res.err?.takeIf { it.isNotBlank() }?.let { err ->
                            HorizontalDivider(color = cs.outlineVariant)
                            ListItem(
                                headlineContent = {
                                    Text(
                                        text = err,
                                        style = MaterialTheme.typography.bodySmall,
                                        color = cs.error,
                                    )
                                },
                                colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                            )
                        }
                    }
                }
            }

            // Section 5: Debug & Perf Telemetry Logs
            item(key = "diag-logs") {
                DiagSectionHeader(diagLocalized("diagLogsTitle", "Telemetry Logs"))
                DiagCard {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 16.dp, vertical = 10.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            FilterChip(
                                selected = state.selectedLogCategory.isEmpty(),
                                onClick = { state.selectLogCategory("") },
                                label = { Text(diagLocalized("diagLogsFilterAll", "All")) },
                            )
                            FilterChip(
                                selected = state.selectedLogCategory == "perf",
                                onClick = { state.selectLogCategory("perf") },
                                label = { Text(diagLocalized("diagLogsFilterPerf", "Perf")) },
                            )
                            FilterChip(
                                selected = state.selectedLogCategory == "desktop",
                                onClick = { state.selectLogCategory("desktop") },
                                label = { Text(diagLocalized("diagLogsFilterDesktop", "Desktop")) },
                            )
                        }
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            OutlinedButton(
                                onClick = { state.loadDebugLogs() },
                                enabled = !state.isLoadingLogs,
                                modifier = Modifier.weight(1f),
                            ) {
                                Text(diagLocalized("diagLogsRefresh", "Refresh"))
                            }
                            OutlinedButton(
                                onClick = { state.clearDebugLogs() },
                                modifier = Modifier.weight(1f),
                            ) {
                                Text(diagLocalized("diagLogsClear", "Clear"))
                            }
                        }
                    }

                    HorizontalDivider(color = cs.outlineVariant)

                    if (state.diagLogs.isEmpty()) {
                        ListItem(
                            headlineContent = {
                                Text(
                                    text = diagLocalized("diagLogsEmpty", "No telemetry logs yet."),
                                    style = MaterialTheme.typography.bodyMedium,
                                    color = cs.onSurfaceVariant,
                                )
                            },
                            colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                        )
                    } else {
                        val recent = state.diagLogs.takeLast(50).asReversed()
                        recent.forEachIndexed { idx, entry ->
                            if (idx > 0) HorizontalDivider(color = cs.outlineVariant)
                            val lvlColor = when (entry.level.lowercase()) {
                                "error" -> cs.error
                                "warn" -> cs.tertiary
                                else -> cs.primary
                            }
                            ListItem(
                                overlineContent = {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                    ) {
                                        Text(
                                            text = "${entry.level.uppercase()} [${entry.category}]",
                                            style = MaterialTheme.typography.labelSmall,
                                            fontFamily = MonoFont,
                                            color = lvlColor,
                                        )
                                        Text(
                                            text = formatLogTime(entry.ts),
                                            style = MaterialTheme.typography.labelSmall,
                                            fontFamily = MonoFont,
                                            color = cs.onSurfaceVariant,
                                        )
                                    }
                                },
                                headlineContent = {
                                    Text(
                                        text = entry.message,
                                        style = MaterialTheme.typography.bodySmall,
                                        fontFamily = MonoFont,
                                        maxLines = 3,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                },
                                colors = ListItemDefaults.colors(containerColor = cs.surfaceContainer),
                            )
                        }
                    }
                }
            }

            // Section 6: Export / Share Diagnostics
            item(key = "diag-export") {
                FilledTonalButton(
                    onClick = {
                        val sendIntent = Intent(Intent.ACTION_SEND).apply {
                            type = "text/plain"
                            putExtra(Intent.EXTRA_SUBJECT, "Pebble Remote Desktop Diagnostics")
                            putExtra(Intent.EXTRA_TEXT, buildReportText())
                        }
                        val chooser = Intent.createChooser(sendIntent, "Export Diagnostics Log")
                        runCatching { context.startActivity(chooser) }
                            .onFailure { state.showToast("Unable to open share sheet") }
                    },
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text("Export & Share Diagnostics Log", fontWeight = FontWeight.SemiBold)
                }
                Spacer(Modifier.height(16.dp))
            }
        }
    }
}

@Composable
private fun DiagSectionHeader(title: String) {
    Text(
        text = title,
        style = MaterialTheme.typography.labelLarge,
        color = MaterialTheme.colorScheme.primary,
        fontWeight = FontWeight.SemiBold,
        modifier = Modifier.padding(horizontal = 4.dp, vertical = 4.dp),
    )
}

@Composable
private fun DiagCard(content: @Composable () -> Unit) {
    Surface(
        shape = RoundedCornerShape(20.dp),
        color = MaterialTheme.colorScheme.surfaceContainer,
        tonalElevation = 1.dp,
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            content()
        }
    }
}

@Composable
private fun DiagRow(label: String, value: String) {
    ListItem(
        headlineContent = { Text(label) },
        trailingContent = {
            Text(
                text = value,
                style = MaterialTheme.typography.bodyMedium,
                fontFamily = MonoFont,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        },
        colors = ListItemDefaults.colors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
    )
}

private fun formatUptime(seconds: Long): String {
    if (seconds <= 0L) return "—"
    val days = seconds / 86_400
    val hours = (seconds % 86_400) / 3_600
    val mins = (seconds % 3_600) / 60
    return buildList {
        if (days > 0) add("${days}d")
        if (hours > 0) add("${hours}h")
        add("${mins}m")
    }.joinToString(" ")
}

private val logTimeFormatThreadLocal = object : ThreadLocal<SimpleDateFormat>() {
    override fun initialValue(): SimpleDateFormat = SimpleDateFormat("HH:mm:ss", Locale.US)
}

internal fun formatLogTime(tsMs: Long): String {
    if (tsMs <= 0L) return "--:--:--"
    return runCatching {
        logTimeFormatThreadLocal.get()!!.format(Date(tsMs))
    }.getOrDefault("--:--:--")
}
