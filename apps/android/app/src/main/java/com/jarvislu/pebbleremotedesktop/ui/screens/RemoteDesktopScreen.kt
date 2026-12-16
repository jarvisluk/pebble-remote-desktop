package com.jarvislu.pebbleremotedesktop.ui.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.data.StreamStatus
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleMascot
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleMascotMood
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalPalette
import com.jarvislu.pebbleremotedesktop.ui.theme.MonoFont
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleDimens
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcon
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcons
import kotlin.math.min

@Composable
fun RemoteDesktopScreen(state: RemoteAppState) {
    val p = LocalPalette.current
    var containerSize by remember { mutableStateOf(IntSize.Zero) }
    var showKeyboardBar by remember { mutableStateOf(false) }
    var showDisplayMenu by remember { mutableStateOf(false) }
    var showFpsMenu by remember { mutableStateOf(false) }

    var modCmd by remember { mutableStateOf(false) }
    var modCtrl by remember { mutableStateOf(false) }
    var modAlt by remember { mutableStateOf(false) }
    var modShift by remember { mutableStateOf(false) }
    var typedBuffer by remember { mutableStateOf("") }

    fun mapOffsetToNormalized(offset: Offset): Pair<Double, Double>? {
        val cw = containerSize.width.toFloat()
        val ch = containerSize.height.toFloat()
        if (cw <= 0f || ch <= 0f) return null
        val fw = state.frameWidth.toFloat().takeIf { it > 0f } ?: cw
        val fh = state.frameHeight.toFloat().takeIf { it > 0f } ?: ch
        val scale = min(cw / fw, ch / fh)
        val drawW = fw * scale
        val drawH = fh * scale
        val left = (cw - drawW) / 2f
        val top = (ch - drawH) / 2f
        val nx = ((offset.x - left) / drawW).coerceIn(0f, 1f).toDouble()
        val ny = ((offset.y - top) / drawH).coerceIn(0f, 1f).toDouble()
        return nx to ny
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(p.stage),
    ) {
        // Native Remote Desktop Viewport
        Box(
            modifier = Modifier
                .fillMaxSize()
                .onSizeChanged { containerSize = it }
                .pointerInput(state.frameWidth, state.frameHeight) {
                    detectTapGestures(
                        onTap = { pos ->
                            mapOffsetToNormalized(pos)?.let { (nx, ny) ->
                                state.client.sendClick(nx, ny, button = "left", clickCount = 1)
                            }
                        },
                        onDoubleTap = { pos ->
                            mapOffsetToNormalized(pos)?.let { (nx, ny) ->
                                state.client.sendClick(nx, ny, button = "left", clickCount = 2)
                            }
                        },
                        onLongPress = { pos ->
                            mapOffsetToNormalized(pos)?.let { (nx, ny) ->
                                state.client.sendClick(nx, ny, button = "right", clickCount = 1)
                            }
                        },
                    )
                }
                .pointerInput(state.frameWidth, state.frameHeight) {
                    var lastDragNorm: Pair<Double, Double>? = null
                    detectDragGestures(
                        onDragStart = { start ->
                            mapOffsetToNormalized(start)?.let { (nx, ny) ->
                                lastDragNorm = nx to ny
                                state.client.sendMouseDown(nx, ny, button = "left")
                            }
                        },
                        onDrag = { change, _ ->
                            change.consume()
                            mapOffsetToNormalized(change.position)?.let { (nx, ny) ->
                                lastDragNorm = nx to ny
                                state.client.sendMouseMove(nx, ny)
                            }
                        },
                        onDragEnd = {
                            lastDragNorm?.let { (nx, ny) ->
                                state.client.sendMouseUp(nx, ny, button = "left")
                            }
                            lastDragNorm = null
                        },
                        onDragCancel = {
                            lastDragNorm?.let { (nx, ny) ->
                                state.client.sendMouseUp(nx, ny, button = "left")
                            }
                            lastDragNorm = null
                        },
                    )
                },
            contentAlignment = Alignment.Center,
        ) {
            val frame = state.currentFrame
            if (frame != null) {
                Image(
                    bitmap = frame,
                    contentDescription = "Remote Desktop Stream",
                    contentScale = ContentScale.Fit,
                    modifier = Modifier.fillMaxSize(),
                )
            } else {
                StreamEmptyOverlay(state = state)
            }
        }

        // Floating Glass Top Toolbar
        Row(
            modifier = Modifier
                .align(Alignment.TopCenter)
                .statusBarsPadding()
                .padding(horizontal = 12.dp, vertical = 10.dp)
                .fillMaxWidth()
                .clip(PebbleDimens.pillShape)
                .background(p.card.copy(alpha = 0.88f))
                .border(0.75.dp, p.s2, PebbleDimens.pillShape)
                .padding(horizontal = 10.dp, vertical = 7.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            PebbleMascot(
                mood = state.mascotMood,
                size = 30.dp,
                showStatusDot = true,
            )

            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = state.hostInfo?.hostname?.ifBlank { "Pebble Host" } ?: "Pebble Host",
                    color = p.text,
                    fontSize = 13.sp,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Row(
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    val statusLabel = when (state.streamStatus) {
                        StreamStatus.Connected -> "${state.measuredFps} FPS"
                        StreamStatus.Connecting -> "Connecting…"
                        StreamStatus.PermissionDenied -> "Screen Denied"
                        StreamStatus.Error -> "Offline"
                        StreamStatus.Disconnected -> "Paused"
                    }
                    val statusColor = when (state.streamStatus) {
                        StreamStatus.Connected -> p.sageInk
                        StreamStatus.Connecting -> p.busy
                        StreamStatus.PermissionDenied -> p.busy
                        StreamStatus.Error -> p.danger
                        StreamStatus.Disconnected -> p.mute
                    }
                    Text(
                        text = statusLabel,
                        color = statusColor,
                        fontSize = 11.sp,
                        fontFamily = MonoFont,
                        fontWeight = FontWeight.Medium,
                    )
                    if (state.frameWidth > 0 && state.frameHeight > 0) {
                        Text(
                            text = "${state.frameWidth}×${state.frameHeight}",
                            color = p.mute,
                            fontSize = 11.sp,
                            fontFamily = MonoFont,
                        )
                    }
                }
            }

            // Display Switcher
            Box {
                ToolbarIconButton(
                    iconRes = PebbleIcons.DesktopWindows,
                    contentDescription = "Switch Display",
                    onClick = { showDisplayMenu = true },
                )
                DropdownMenu(
                    expanded = showDisplayMenu,
                    onDismissRequest = { showDisplayMenu = false },
                    containerColor = p.card,
                ) {
                    val list = state.displays.ifEmpty {
                        listOf(
                            com.jarvislu.pebbleremotedesktop.data.DisplayInfo(
                                id = "main",
                                name = "Primary Display",
                            ),
                        )
                    }
                    list.forEach { d ->
                        DropdownMenuItem(
                            text = {
                                Text(
                                    text = "${d.name} (${d.width}×${d.height})",
                                    color = if (d.id == state.selectedDisplayId) p.brand else p.text,
                                    fontSize = 13.sp,
                                )
                            },
                            onClick = {
                                showDisplayMenu = false
                                state.selectDisplay(d.id)
                            },
                        )
                    }
                }
            }

            // FPS Selector
            Box {
                Box(
                    modifier = Modifier
                        .clip(PebbleDimens.pillShape)
                        .background(p.s1)
                        .clickable { showFpsMenu = true }
                        .padding(horizontal = 8.dp, vertical = 5.dp),
                ) {
                    Text(
                        text = "${state.targetFps}fps",
                        color = p.text2,
                        fontSize = 11.sp,
                        fontFamily = MonoFont,
                    )
                }
                DropdownMenu(
                    expanded = showFpsMenu,
                    onDismissRequest = { showFpsMenu = false },
                    containerColor = p.card,
                ) {
                    listOf(5, 10, 15, 24, 30).forEach { fps ->
                        DropdownMenuItem(
                            text = {
                                Text(
                                    text = "$fps FPS",
                                    color = if (fps == state.targetFps) p.brand else p.text,
                                    fontFamily = MonoFont,
                                )
                            },
                            onClick = {
                                showFpsMenu = false
                                state.selectFps(fps)
                            },
                        )
                    }
                }
            }

            // Soft Keyboard Toggle
            ToolbarIconButton(
                iconRes = PebbleIcons.Keyboard,
                contentDescription = "Toggle Keyboard",
                active = showKeyboardBar,
                onClick = { showKeyboardBar = !showKeyboardBar },
            )

            // Smart Autofill CTA Pill
            Row(
                modifier = Modifier
                    .clip(PebbleDimens.pillShape)
                    .background(p.lilac)
                    .border(0.75.dp, p.lilacInk.copy(alpha = 0.55f), PebbleDimens.pillShape)
                    .clickable { state.openSmartAutofill() }
                    .padding(horizontal = 10.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(5.dp),
            ) {
                PebbleIcon(
                    iconRes = PebbleIcons.VpnKey,
                    contentDescription = "Smart Autofill",
                    tint = p.lilacInk,
                    size = 15.dp,
                )
                Text(
                    text = "Autofill",
                    color = p.lilacInk,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold,
                )
            }
        }

        // Floating Soft Keyboard & Modifier Bar
        AnimatedVisibility(
            visible = showKeyboardBar,
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .padding(horizontal = 10.dp, vertical = 10.dp),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(20.dp))
                    .background(p.card.copy(alpha = 0.94f))
                    .border(0.75.dp, p.s2, RoundedCornerShape(20.dp))
                    .padding(10.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                // Modifier keys + Special HID keys
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    ModifierKeyChip("⌘ Cmd", modCmd) { modCmd = !modCmd }
                    ModifierKeyChip("⌃ Ctrl", modCtrl) { modCtrl = !modCtrl }
                    ModifierKeyChip("⌥ Alt", modAlt) { modAlt = !modAlt }
                    ModifierKeyChip("⇧ Shift", modShift) { modShift = !modShift }

                    SpecialKeyChip("Esc") { state.client.sendKey("Escape", modShift, modCtrl, modAlt, modCmd) }
                    SpecialKeyChip("Tab") { state.client.sendKey("Tab", modShift, modCtrl, modAlt, modCmd) }
                    SpecialKeyChip("Enter") { state.client.sendKey("Enter", modShift, modCtrl, modAlt, modCmd) }
                    SpecialKeyChip("Bksp") { state.client.sendKey("Backspace", modShift, modCtrl, modAlt, modCmd) }
                    SpecialKeyChip("↑") { state.client.sendKey("ArrowUp", modShift, modCtrl, modAlt, modCmd) }
                    SpecialKeyChip("↓") { state.client.sendKey("ArrowDown", modShift, modCtrl, modAlt, modCmd) }
                    SpecialKeyChip("←") { state.client.sendKey("ArrowLeft", modShift, modCtrl, modAlt, modCmd) }
                    SpecialKeyChip("→") { state.client.sendKey("ArrowRight", modShift, modCtrl, modAlt, modCmd) }
                }

                // Direct HID Text Input Bar
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .clip(PebbleDimens.rowShape)
                            .background(p.s1)
                            .padding(horizontal = 12.dp, vertical = 10.dp),
                    ) {
                        if (typedBuffer.isEmpty()) {
                            Text(
                                text = "Type text to send via HID…",
                                color = p.mute,
                                fontSize = 13.sp,
                            )
                        }
                        BasicTextField(
                            value = typedBuffer,
                            onValueChange = { typedBuffer = it },
                            singleLine = true,
                            textStyle = TextStyle(color = p.text, fontSize = 14.sp),
                            cursorBrush = SolidColor(p.brand),
                            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                            keyboardActions = KeyboardActions(
                                onSend = {
                                    if (typedBuffer.isNotEmpty()) {
                                        if (modCmd || modCtrl || modAlt) {
                                            state.client.sendKey(typedBuffer.last().toString(), modShift, modCtrl, modAlt, modCmd)
                                        } else {
                                            state.client.sendTypeText(typedBuffer)
                                        }
                                        typedBuffer = ""
                                    }
                                },
                            ),
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }

                    Box(
                        modifier = Modifier
                            .clip(PebbleDimens.rowShape)
                            .background(p.brand)
                            .clickable {
                                if (typedBuffer.isNotEmpty()) {
                                    if (modCmd || modCtrl || modAlt) {
                                        state.client.sendKey(typedBuffer.last().toString(), modShift, modCtrl, modAlt, modCmd)
                                    } else {
                                        state.client.sendTypeText(typedBuffer)
                                    }
                                    typedBuffer = ""
                                } else {
                                    state.client.sendKey("Enter", modShift, modCtrl, modAlt, modCmd)
                                }
                            }
                            .padding(horizontal = 14.dp, vertical = 10.dp),
                    ) {
                        Text(
                            text = if (typedBuffer.isEmpty()) "Enter" else "Send",
                            color = p.eye,
                            fontSize = 13.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun StreamEmptyOverlay(state: RemoteAppState) {
    val p = LocalPalette.current
    val mood = when (state.streamStatus) {
        StreamStatus.PermissionDenied -> PebbleMascotMood.Locked
        StreamStatus.Error -> PebbleMascotMood.Error
        else -> PebbleMascotMood.Idle
    }
    Column(
        modifier = Modifier
            .padding(28.dp)
            .clip(PebbleDimens.cardShape)
            .background(p.card)
            .border(0.75.dp, p.s2, PebbleDimens.cardShape)
            .padding(24.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        PebbleMascot(mood = mood, size = 68.dp, interactive = true)
        Text(
            text = when (state.streamStatus) {
                StreamStatus.Connecting -> "Connecting to Desktop…"
                StreamStatus.PermissionDenied -> "Screen Recording Required"
                StreamStatus.Error -> "Host Unreachable"
                else -> "Ready to Stream"
            },
            color = p.text,
            fontSize = 17.sp,
            fontWeight = FontWeight.SemiBold,
        )
        Text(
            text = state.streamError
                ?: "Streaming from ${state.hostUrl}",
            color = p.text2,
            fontSize = 13.sp,
        )
        Button(
            onClick = { state.refreshAllAndConnect() },
            colors = ButtonDefaults.buttonColors(containerColor = p.brand, contentColor = p.eye),
            shape = PebbleDimens.pillShape,
        ) {
            PebbleIcon(iconRes = PebbleIcons.Refresh, contentDescription = null, tint = p.eye, size = 16.dp)
            Spacer(Modifier.width(6.dp))
            Text("Reconnect", fontWeight = FontWeight.SemiBold)
        }
    }
}

@Composable
private fun ToolbarIconButton(
    iconRes: Int,
    contentDescription: String,
    active: Boolean = false,
    onClick: () -> Unit,
) {
    val p = LocalPalette.current
    Box(
        modifier = Modifier
            .size(32.dp)
            .clip(CircleShape)
            .background(if (active) p.brand.copy(alpha = 0.22f) else p.s1)
            .clickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        PebbleIcon(
            iconRes = iconRes,
            contentDescription = contentDescription,
            tint = if (active) p.brand else p.text2,
            size = 17.dp,
        )
    }
}

@Composable
private fun ModifierKeyChip(label: String, active: Boolean, onClick: () -> Unit) {
    val p = LocalPalette.current
    Box(
        modifier = Modifier
            .clip(RoundedCornerShape(10.dp))
            .background(if (active) p.brand else p.s1)
            .clickable(onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 6.dp),
    ) {
        Text(
            text = label,
            color = if (active) p.eye else p.text,
            fontSize = 12.sp,
            fontWeight = FontWeight.SemiBold,
        )
    }
}

@Composable
private fun SpecialKeyChip(label: String, onClick: () -> Unit) {
    val p = LocalPalette.current
    Box(
        modifier = Modifier
            .clip(RoundedCornerShape(10.dp))
            .background(p.s2)
            .clickable(onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 6.dp),
    ) {
        Text(
            text = label,
            color = p.text2,
            fontSize = 12.sp,
            fontFamily = MonoFont,
            fontWeight = FontWeight.Medium,
        )
    }
}
