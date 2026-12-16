package com.jarvislu.pebbleremotedesktop.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.data.StreamStatus
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleMascot
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalPalette
import com.jarvislu.pebbleremotedesktop.ui.theme.MonoFont
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleDimens
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcon
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcons

@Composable
fun HostsScreen(
    state: RemoteAppState,
    onOpenDesktop: () -> Unit,
) {
    val p = LocalPalette.current
    var urlInput by remember { mutableStateOf(state.hostUrl) }

    LaunchedEffect(state.hostUrl) {
        urlInput = state.hostUrl
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(p.page)
            .statusBarsPadding()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        // Pebble Mascot Hero Header
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clip(PebbleDimens.cardShape)
                .background(p.card)
                .border(0.75.dp, p.s2, PebbleDimens.cardShape)
                .padding(18.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            PebbleMascot(
                mood = state.mascotMood,
                size = 64.dp,
                interactive = true,
                showStatusDot = true,
            )
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(
                    text = "Pebble Remote Desktop",
                    color = p.text,
                    fontSize = 18.sp,
                    fontWeight = FontWeight.Bold,
                )
                val info = state.hostInfo
                Text(
                    text = if (info != null) {
                        "${info.hostname} · ${info.os}/${info.arch}"
                    } else {
                        state.hostError ?: "Not connected"
                    },
                    color = if (info != null) p.brand else p.mute,
                    fontSize = 12.sp,
                    fontFamily = MonoFont,
                )
                val statusText = when (state.streamStatus) {
                    StreamStatus.Connected -> "Live · ${state.measuredFps} FPS"
                    StreamStatus.Connecting -> "Connecting…"
                    StreamStatus.PermissionDenied -> "Screen Recording Denied"
                    StreamStatus.Error -> "Unreachable"
                    StreamStatus.Disconnected -> "Disconnected"
                }
                Text(
                    text = statusText,
                    color = p.text2,
                    fontSize = 12.sp,
                )
            }
        }

        // Custom Host Endpoint Editor
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(20.dp))
                .background(p.card)
                .border(0.75.dp, p.s2, RoundedCornerShape(20.dp))
                .padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(
                text = "Daemon Endpoint",
                color = p.text2,
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
            )
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(PebbleDimens.rowShape)
                    .background(p.s1)
                    .padding(horizontal = 12.dp, vertical = 12.dp),
            ) {
                BasicTextField(
                    value = urlInput,
                    onValueChange = { urlInput = it },
                    singleLine = true,
                    textStyle = TextStyle(color = p.text, fontSize = 14.sp, fontFamily = MonoFont),
                    cursorBrush = SolidColor(p.brand),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Button(
                    onClick = {
                        state.updateHostUrl(urlInput)
                        onOpenDesktop()
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = p.brand, contentColor = p.eye),
                    shape = PebbleDimens.pillShape,
                    modifier = Modifier.weight(1f),
                ) {
                    Text("Save & Connect", fontWeight = FontWeight.SemiBold)
                }
                Box(
                    modifier = Modifier
                        .clip(PebbleDimens.pillShape)
                        .background(p.s1)
                        .clickable { state.refreshAllAndConnect() }
                        .padding(horizontal = 14.dp, vertical = 10.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    PebbleIcon(PebbleIcons.Refresh, contentDescription = "Refresh", tint = p.text2, size = 18.dp)
                }
            }
        }

        // Host Presets
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                text = "Quick Host Presets",
                color = p.text2,
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
            )
            state.hostPresets.forEach { preset ->
                val isSelected = state.hostUrl.equals(preset.url, ignoreCase = true)
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(16.dp))
                        .background(if (isSelected) p.s1 else p.card)
                        .border(
                            width = 0.75.dp,
                            color = if (isSelected) p.brand else p.s2,
                            shape = RoundedCornerShape(16.dp),
                        )
                        .clickable {
                            urlInput = preset.url
                            state.updateHostUrl(preset.url)
                        }
                        .padding(14.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Computer,
                        contentDescription = null,
                        tint = if (isSelected) p.brand else p.mute,
                        size = 22.dp,
                    )
                    Column(modifier = Modifier.weight(1f)) {
                        Text(preset.name, color = p.text, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                        Text(preset.subtitle, color = p.mute, fontSize = 12.sp, fontFamily = MonoFont)
                    }
                    if (isSelected) {
                        PebbleIcon(PebbleIcons.CheckCircle, contentDescription = "Active", tint = p.brand, size = 18.dp)
                    }
                }
            }
        }

        // Live Health & macOS Permissions Card
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(20.dp))
                .background(p.card)
                .border(0.75.dp, p.s2, RoundedCornerShape(20.dp))
                .padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(
                text = "Host Health & Permissions",
                color = p.text2,
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
            )
            val perms = state.hostInfo?.permissions
            PermissionRow(
                title = "Screen Recording",
                subtitle = "Required for remote desktop capture",
                granted = perms?.screenRecording,
            )
            PermissionRow(
                title = "Accessibility (AX)",
                subtitle = "Required for HID injection & Smart Autofill probe",
                granted = perms?.accessibility,
            )

            if (state.displays.isNotEmpty()) {
                Spacer(Modifier.height(2.dp))
                Text(
                    text = "Displays (${state.displays.size})",
                    color = p.mute,
                    fontSize = 11.sp,
                    fontWeight = FontWeight.SemiBold,
                )
                state.displays.forEach { d ->
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(PebbleDimens.rowShape)
                            .background(p.s1)
                            .padding(horizontal = 10.dp, vertical = 8.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(d.name, color = p.text, fontSize = 13.sp)
                        Text(
                            text = "${d.width}×${d.height}${if (d.primary) " ★" else ""}",
                            color = p.mute,
                            fontSize = 12.sp,
                            fontFamily = MonoFont,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun PermissionRow(
    title: String,
    subtitle: String,
    granted: Boolean?,
) {
    val p = LocalPalette.current
    val (bg, ink, label) = when (granted) {
        true -> Triple(p.sage, p.sageInk, "Granted")
        false -> Triple(p.pink, p.pinkInk, "Denied")
        null -> Triple(p.s1, p.mute, "Unknown")
    }
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Column(modifier = Modifier.weight(1f)) {
            Text(title, color = p.text, fontSize = 14.sp, fontWeight = FontWeight.Medium)
            Text(subtitle, color = p.mute, fontSize = 11.sp)
        }
        Spacer(Modifier.width(8.dp))
        Box(
            modifier = Modifier
                .clip(PebbleDimens.pillShape)
                .background(bg)
                .padding(horizontal = 10.dp, vertical = 4.dp),
        ) {
            Text(label, color = ink, fontSize = 11.sp, fontWeight = FontWeight.SemiBold)
        }
    }
}
