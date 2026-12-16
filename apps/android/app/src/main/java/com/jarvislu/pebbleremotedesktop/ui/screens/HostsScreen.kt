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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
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
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.jarvislu.pebbleremotedesktop.data.MeshPeer
import com.jarvislu.pebbleremotedesktop.data.ParsedPairingUri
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

        // Prominent Pebble Sage "扫码组网" Primary CTA
        Button(
            onClick = { state.openPairingModal() },
            colors = ButtonDefaults.buttonColors(
                containerColor = p.brand,
                contentColor = p.eye,
            ),
            shape = RoundedCornerShape(18.dp),
            modifier = Modifier
                .fillMaxWidth()
                .height(56.dp),
        ) {
            PebbleIcon(
                iconRes = PebbleIcons.Hub,
                contentDescription = "扫码组网",
                tint = p.eye,
                size = 22.dp,
            )
            Spacer(Modifier.width(10.dp))
            Text(
                text = "扫码组网",
                fontSize = 16.sp,
                fontWeight = FontWeight.Bold,
            )
            Spacer(Modifier.width(8.dp))
            Text(
                text = "· QR Mesh Pair",
                fontSize = 12.sp,
                fontWeight = FontWeight.Medium,
                color = p.eye.copy(alpha = 0.78f),
            )
        }

        // Paired Peers Section (已配对设备)
        PairedPeersSection(
            peers = state.meshPeers,
            isLoading = state.isLoadingMeshPeers,
            error = state.meshPeersError,
            revokingIds = state.revokingPeerIds,
            onRefresh = { state.refreshMeshPeers() },
            onRevoke = { peerId -> state.revokeMeshPeer(peerId) },
        )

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

    if (state.showPairingModal) {
        MeshPairingModal(
            state = state,
            onDismiss = { state.closePairingModal() },
            onPaired = { onOpenDesktop() },
        )
    }
}

@Composable
private fun PairedPeersSection(
    peers: List<MeshPeer>,
    isLoading: Boolean,
    error: String?,
    revokingIds: Set<String>,
    onRefresh: () -> Unit,
    onRevoke: (String) -> Unit,
) {
    val p = LocalPalette.current
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(20.dp))
            .background(p.card)
            .border(0.75.dp, p.s2, RoundedCornerShape(20.dp))
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = "已配对设备 (Paired Peers)",
                    color = p.text2,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold,
                )
                Box(
                    modifier = Modifier
                        .clip(PebbleDimens.pillShape)
                        .background(p.s1)
                        .padding(horizontal = 8.dp, vertical = 2.dp),
                ) {
                    Text(
                        text = "${peers.size}",
                        color = if (peers.isNotEmpty()) p.brand else p.mute,
                        fontSize = 11.sp,
                        fontFamily = MonoFont,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
            Box(
                modifier = Modifier
                    .clip(PebbleDimens.pillShape)
                    .background(p.s1)
                    .clickable(enabled = !isLoading) { onRefresh() }
                    .padding(horizontal = 10.dp, vertical = 6.dp),
                contentAlignment = Alignment.Center,
            ) {
                if (isLoading) {
                    CircularProgressIndicator(
                        color = p.brand,
                        strokeWidth = 2.dp,
                        modifier = Modifier.size(14.dp),
                    )
                } else {
                    PebbleIcon(
                        iconRes = PebbleIcons.Refresh,
                        contentDescription = "刷新已配对设备",
                        tint = p.text2,
                        size = 15.dp,
                    )
                }
            }
        }

        if (peers.isEmpty()) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(PebbleDimens.rowShape)
                    .background(p.s1)
                    .padding(14.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                PebbleIcon(
                    iconRes = PebbleIcons.Devices,
                    contentDescription = null,
                    tint = p.mute,
                    size = 22.dp,
                )
                Text(
                    text = if (isLoading) "正在同步已配对设备…" else "暂无已配对设备",
                    color = p.text2,
                    fontSize = 13.sp,
                    fontWeight = FontWeight.Medium,
                )
                Text(
                    text = error ?: "点击上方「扫码组网」粘贴或扫描 pebble://pair 邀请链接",
                    color = if (error != null) p.pinkInk else p.mute,
                    fontSize = 11.sp,
                )
            }
        } else {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                peers.forEach { peer ->
                    val isRevoking = peer.id in revokingIds
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(PebbleDimens.rowShape)
                            .background(p.s1)
                            .padding(horizontal = 12.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Box(
                            modifier = Modifier
                                .size(34.dp)
                                .clip(RoundedCornerShape(10.dp))
                                .background(p.sage),
                            contentAlignment = Alignment.Center,
                        ) {
                            PebbleIcon(
                                iconRes = PebbleIcons.Devices,
                                contentDescription = null,
                                tint = p.brand,
                                size = 18.dp,
                            )
                        }
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Text(
                                text = peer.deviceName.ifBlank { peer.peerId.ifBlank { peer.id } },
                                color = p.text,
                                fontSize = 14.sp,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            val platform = listOf(peer.os, peer.arch)
                                .filter { it.isNotBlank() }
                                .joinToString("/")
                                .ifBlank { "peer" }
                            Text(
                                text = "$platform · ${peer.peerId.ifBlank { peer.id }.take(18)}",
                                color = p.mute,
                                fontSize = 11.sp,
                                fontFamily = MonoFont,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            val stamp = peer.lastSeenAt.ifBlank { peer.joinedAt }
                            if (stamp.isNotBlank()) {
                                Text(
                                    text = formatPeerStamp(stamp),
                                    color = p.text2.copy(alpha = 0.72f),
                                    fontSize = 10.sp,
                                    fontFamily = MonoFont,
                                )
                            }
                        }
                        Box(
                            modifier = Modifier
                                .clip(PebbleDimens.pillShape)
                                .background(p.pink)
                                .clickable(enabled = !isRevoking) { onRevoke(peer.id) }
                                .padding(horizontal = 10.dp, vertical = 6.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            if (isRevoking) {
                                CircularProgressIndicator(
                                    color = p.pinkInk,
                                    strokeWidth = 2.dp,
                                    modifier = Modifier.size(14.dp),
                                )
                            } else {
                                PebbleIcon(
                                    iconRes = PebbleIcons.DeleteOutline,
                                    contentDescription = "移除设备",
                                    tint = p.pinkInk,
                                    size = 16.dp,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun MeshPairingModal(
    state: RemoteAppState,
    onDismiss: () -> Unit,
    onPaired: () -> Unit,
) {
    val p = LocalPalette.current
    val clipboard = LocalClipboardManager.current
    var uriInput by remember { mutableStateOf("") }

    LaunchedEffect(state.pendingPairingUri) {
        val pending = state.consumePendingPairingUri()
        if (!pending.isNullOrBlank()) {
            uriInput = pending
        }
    }

    val parseResult = remember(uriInput) {
        if (uriInput.isBlank()) null else ParsedPairingUri.parse(uriInput)
    }
    val parsedUri = parseResult?.getOrNull()
    val validationError = parseResult?.exceptionOrNull()?.message

    Dialog(
        onDismissRequest = { if (!state.isJoiningMesh) onDismiss() },
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 18.dp)
                .clip(PebbleDimens.cardShape)
                .background(p.card)
                .border(1.dp, p.s2, PebbleDimens.cardShape)
                .padding(18.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            // Modal Header
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(36.dp)
                            .clip(RoundedCornerShape(12.dp))
                            .background(p.sage),
                        contentAlignment = Alignment.Center,
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.Hub,
                            contentDescription = null,
                            tint = p.brand,
                            size = 20.dp,
                        )
                    }
                    Column {
                        Text(
                            text = "扫码组网",
                            color = p.text,
                            fontSize = 17.sp,
                            fontWeight = FontWeight.Bold,
                        )
                        Text(
                            text = "Pebble QR Mesh Pairing",
                            color = p.brand,
                            fontSize = 11.sp,
                            fontFamily = MonoFont,
                        )
                    }
                }
                Box(
                    modifier = Modifier
                        .clip(PebbleDimens.pillShape)
                        .background(p.s1)
                        .clickable(enabled = !state.isJoiningMesh) { onDismiss() }
                        .padding(8.dp),
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Close,
                        contentDescription = "关闭",
                        tint = p.text2,
                        size = 18.dp,
                    )
                }
            }

            Text(
                text = "使用系统相机扫描桌面端二维码，或直接粘贴 pebble://pair 邀请链接。校验通过后将自动加入组网并切换主机连接。",
                color = p.text2,
                fontSize = 12.sp,
                lineHeight = 17.sp,
            )

            // Quick Clipboard Paste Row
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(
                    modifier = Modifier
                        .clip(PebbleDimens.pillShape)
                        .background(p.s1)
                        .border(0.75.dp, p.s2, PebbleDimens.pillShape)
                        .clickable {
                            val clipText = clipboard.getText()?.text?.trim().orEmpty()
                            if (clipText.isNotEmpty()) {
                                uriInput = clipText
                            } else {
                                state.showToast("剪贴板为空")
                            }
                        }
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.ContentPaste,
                        contentDescription = "从剪贴板粘贴",
                        tint = p.brand,
                        size = 15.dp,
                    )
                    Text(
                        text = "从剪贴板粘贴",
                        color = p.text,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.Medium,
                    )
                }
                if (uriInput.isNotEmpty()) {
                    Box(
                        modifier = Modifier
                            .clip(PebbleDimens.pillShape)
                            .background(p.s1)
                            .clickable { uriInput = "" }
                            .padding(horizontal = 12.dp, vertical = 8.dp),
                    ) {
                        Text(
                            text = "清空",
                            color = p.mute,
                            fontSize = 12.sp,
                        )
                    }
                }
            }

            // URI Input Field
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 84.dp)
                    .clip(PebbleDimens.rowShape)
                    .background(p.s1)
                    .border(
                        width = 1.dp,
                        color = when {
                            parsedUri != null -> p.brand
                            validationError != null -> p.pinkInk
                            else -> p.s2
                        },
                        shape = PebbleDimens.rowShape,
                    )
                    .padding(12.dp),
            ) {
                if (uriInput.isEmpty()) {
                    Text(
                        text = "pebble://pair?host=http%3A%2F%2F...&token=...&peer=...&name=...&invite=...",
                        color = p.mute,
                        fontSize = 12.sp,
                        fontFamily = MonoFont,
                        lineHeight = 17.sp,
                    )
                }
                BasicTextField(
                    value = uriInput,
                    onValueChange = { uriInput = it },
                    textStyle = TextStyle(
                        color = p.text,
                        fontSize = 12.sp,
                        fontFamily = MonoFont,
                        lineHeight = 17.sp,
                    ),
                    cursorBrush = SolidColor(p.brand),
                    modifier = Modifier.fillMaxWidth(),
                )
            }

            // Instant Validation Feedback
            if (parsedUri != null) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(PebbleDimens.rowShape)
                        .background(p.sage)
                        .border(0.75.dp, p.brand.copy(alpha = 0.6f), PebbleDimens.rowShape)
                        .padding(12.dp),
                    verticalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.CheckCircle,
                            contentDescription = null,
                            tint = p.sageInk,
                            size = 16.dp,
                        )
                        Text(
                            text = "有效邀请链接 · 准备就绪",
                            color = p.sageInk,
                            fontSize = 12.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                    PairingDetailRow(label = "主机", value = parsedUri.hostname.ifBlank { "Pebble Host" })
                    PairingDetailRow(label = "地址", value = parsedUri.hostUrl)
                    if (parsedUri.peerId.isNotBlank()) {
                        PairingDetailRow(label = "节点", value = parsedUri.peerId)
                    }
                    PairingDetailRow(label = "邀请", value = parsedUri.inviteId)
                }
            } else if (validationError != null) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(PebbleDimens.rowShape)
                        .background(p.pink)
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Warning,
                        contentDescription = null,
                        tint = p.pinkInk,
                        size = 16.dp,
                    )
                    Text(
                        text = validationError,
                        color = p.pinkInk,
                        fontSize = 12.sp,
                    )
                }
            }

            // Network / Server Join Error
            val joinErr = state.meshJoinError
            if (!joinErr.isNullOrBlank()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(PebbleDimens.rowShape)
                        .background(p.pink)
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.SyncProblem,
                        contentDescription = null,
                        tint = p.pinkInk,
                        size = 16.dp,
                    )
                    Text(
                        text = joinErr,
                        color = p.pinkInk,
                        fontSize = 12.sp,
                    )
                }
            }

            // Primary Submit CTA
            Button(
                onClick = {
                    state.joinViaPairingUri(uriInput) {
                        onPaired()
                    }
                },
                enabled = parsedUri != null && !state.isJoiningMesh,
                colors = ButtonDefaults.buttonColors(
                    containerColor = p.brand,
                    contentColor = p.eye,
                    disabledContainerColor = p.s2,
                    disabledContentColor = p.mute,
                ),
                shape = PebbleDimens.pillShape,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(48.dp),
            ) {
                if (state.isJoiningMesh) {
                    CircularProgressIndicator(
                        color = p.eye,
                        strokeWidth = 2.dp,
                        modifier = Modifier.size(18.dp),
                    )
                    Spacer(Modifier.width(8.dp))
                    Text("正在加入组网…", fontWeight = FontWeight.SemiBold)
                } else {
                    Text("加入组网并自动连接", fontWeight = FontWeight.Bold)
                }
            }
        }
    }
}

@Composable
private fun PairingDetailRow(label: String, value: String) {
    val p = LocalPalette.current
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = label,
            color = p.text2.copy(alpha = 0.78f),
            fontSize = 11.sp,
        )
        Spacer(Modifier.width(12.dp))
        Text(
            text = value,
            color = p.text,
            fontSize = 11.sp,
            fontFamily = MonoFont,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

private fun formatPeerStamp(raw: String): String {
    val trimmed = raw.trim()
    if (trimmed.length >= 16 && trimmed.contains('T')) {
        return trimmed.substring(0, 16).replace('T', ' ')
    }
    return trimmed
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
