package com.jarvislu.pebbleremotedesktop.ui.screens

import android.content.Intent
import android.media.MediaCodecList
import android.media.MediaFormat
import android.os.Build
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.jarvislu.pebbleremotedesktop.BuildConfig
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.ui.theme.MonoFont
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcon
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcons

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

            // Section 4: Export / Share Diagnostics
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
