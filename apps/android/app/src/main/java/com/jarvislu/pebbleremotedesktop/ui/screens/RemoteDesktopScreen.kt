package com.jarvislu.pebbleremotedesktop.ui.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateCentroid
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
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
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.isAltPressed
import androidx.compose.ui.input.key.isCtrlPressed
import androidx.compose.ui.input.key.isMetaPressed
import androidx.compose.ui.input.key.isShiftPressed
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.key.utf16CodePoint
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChanged
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.jarvislu.pebbleremotedesktop.data.ClientDiagnosticsLogger
import com.jarvislu.pebbleremotedesktop.data.DisplayInfo
import com.jarvislu.pebbleremotedesktop.data.KeepScreenOnEffect
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.data.StreamStatus
import com.jarvislu.pebbleremotedesktop.data.TouchInputMode
import com.jarvislu.pebbleremotedesktop.ui.components.HardwareDesktopSurface
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleConnectPhase
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleConnectProgress
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleMotion
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageBarIconButton
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageChromeColors
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageChromeLayout
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageCircleButton
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleMascot
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleMascotMood
import com.jarvislu.pebbleremotedesktop.ui.components.rememberPebbleReducedMotion
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalPalette
import com.jarvislu.pebbleremotedesktop.ui.theme.MonoFont
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleDimens
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcon
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcons
import java.util.Locale
import kotlin.math.abs
import kotlin.math.hypot
import kotlin.math.min

@Composable
fun RemoteDesktopScreen(
    state: RemoteAppState,
    onExitSession: (() -> Unit)? = null,
    onOpenDiagnostics: (() -> Unit)? = null,
) {
    val p = LocalPalette.current
    val reducedMotion = rememberPebbleReducedMotion()
    var containerSize by remember { mutableStateOf(IntSize.Zero) }
    var showKeyboardBar by remember { mutableStateOf(false) }
    var showDisplayMenu by remember { mutableStateOf(false) }
    var showMoreMenu by remember { mutableStateOf(false) }
    var isControlsCollapsed by remember { mutableStateOf(false) }
    var isExiting by remember { mutableStateOf(false) }

    val handleExit: (() -> Unit)? = remember(onExitSession) {
        onExitSession?.let { exit ->
            {
                if (!isExiting) {
                    isExiting = true
                    exit()
                }
            }
        }
    }

    // Keep screen awake during active remote desktop sessions
    KeepScreenOnEffect(enabled = true)

    // On-demand streaming: connect on enter, disconnect on exit
    DisposableEffect(Unit) {
        ClientDiagnosticsLogger.log(
            level = "info",
            category = "desktop",
            message = "desktop_stage_appear",
            fields = mapOf("target" to (state.activeDesktopTarget ?: "local")),
        )
        state.enterDesktopSession()
        onDispose {
            ClientDiagnosticsLogger.log(
                level = "info",
                category = "desktop",
                message = "desktop_stage_disappear",
                fields = mapOf("target" to (state.activeDesktopTarget ?: "local")),
            )
            state.exitDesktopSession()
        }
    }

    // Pinch-to-zoom & pan state
    var zoomScale by remember { mutableFloatStateOf(1f) }
    var panOffset by remember { mutableStateOf(Offset.Zero) }
    val isZoomed by remember { derivedStateOf { zoomScale > 1.05f } }

    // Virtual cursor for Trackpad mode (normalized 0..1)
    var cursorNormX by remember { mutableFloatStateOf(0.5f) }
    var cursorNormY by remember { mutableFloatStateOf(0.5f) }
    var lastTapMs by remember { mutableLongStateOf(0L) }
    var lastTapPos by remember { mutableStateOf(Offset.Zero) }

    fun clampPan(rawPan: Offset, scale: Float): Offset =
        RemoteDesktopZoomMath.clampPan(
            rawPan = rawPan,
            scale = scale,
            containerWidth = containerSize.width.toFloat(),
            containerHeight = containerSize.height.toFloat(),
            frameWidth = state.frameWidth.toFloat(),
            frameHeight = state.frameHeight.toFloat(),
        )

    fun mapScreenOffsetToNormalized(screenOffset: Offset): Pair<Double, Double>? =
        RemoteDesktopZoomMath.screenOffsetToNormalized(
            screenOffset = screenOffset,
            zoomScale = zoomScale,
            panOffset = panOffset,
            containerWidth = containerSize.width.toFloat(),
            containerHeight = containerSize.height.toFloat(),
            frameWidth = state.frameWidth.toFloat(),
            frameHeight = state.frameHeight.toFloat(),
        )

    fun normalizedToScreenOffset(nx: Float, ny: Float): Offset =
        RemoteDesktopZoomMath.normalizedToScreenOffset(
            nx = nx,
            ny = ny,
            zoomScale = zoomScale,
            panOffset = panOffset,
            containerWidth = containerSize.width.toFloat(),
            containerHeight = containerSize.height.toFloat(),
            frameWidth = state.frameWidth.toFloat(),
            frameHeight = state.frameHeight.toFloat(),
        )

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(p.stage)
            .onPreviewKeyEvent { keyEvent ->
                if (state.isReadOnly || showKeyboardBar || keyEvent.type != KeyEventType.KeyDown) {
                    return@onPreviewKeyEvent false
                }
                val mappedKey = mapHardwareKey(keyEvent.key)
                if (mappedKey != null) {
                    state.client.sendKey(
                        key = mappedKey,
                        shift = keyEvent.isShiftPressed,
                        ctrl = keyEvent.isCtrlPressed,
                        alt = keyEvent.isAltPressed,
                        meta = keyEvent.isMetaPressed,
                    )
                    return@onPreviewKeyEvent true
                }
                val codePoint = keyEvent.utf16CodePoint
                if (codePoint >= 32) {
                    val ch = codePoint.toChar().toString()
                    if (keyEvent.isCtrlPressed || keyEvent.isAltPressed || keyEvent.isMetaPressed) {
                        state.client.sendKey(
                            key = ch,
                            shift = keyEvent.isShiftPressed,
                            ctrl = keyEvent.isCtrlPressed,
                            alt = keyEvent.isAltPressed,
                            meta = keyEvent.isMetaPressed,
                        )
                    } else {
                        state.client.sendTypeText(ch)
                    }
                    return@onPreviewKeyEvent true
                }
                false
            },
    ) {
        // Native Hardware V2 Desktop Viewport (MediaCodec TextureView + StillJPEG fallback)
        Box(
            modifier = Modifier
                .fillMaxSize()
                .onSizeChanged { containerSize = it }
                .pointerInput(state) {
                    val slopPx = viewConfiguration.touchSlop
                    val longPressMs = 450L
                    val doubleTapMs = 300L

                    awaitEachGesture {
                        val firstDown = awaitFirstDown(requireUnconsumed = true)
                        val downPos = firstDown.position
                        val downTime = System.currentTimeMillis()
                        var isMultiTouch = false
                        var isDragging = false
                        var longPressFired = false
                        var lastSinglePos = downPos
                        var lastDragNorm: Pair<Double, Double>? = null

                        while (true) {
                            val event = awaitPointerEvent()
                            var pressedCount = 0
                            var firstPressed: androidx.compose.ui.input.pointer.PointerInputChange? = null
                            val changes = event.changes
                            for (i in changes.indices) {
                                val c = changes[i]
                                if (c.pressed) {
                                    if (firstPressed == null) firstPressed = c
                                    pressedCount++
                                }
                            }

                            if (pressedCount >= 2) {
                                if (isDragging && state.touchMode == TouchInputMode.Direct && !state.isReadOnly) {
                                    lastDragNorm?.let { (nx, ny) ->
                                        state.client.sendMouseUp(nx, ny, button = "left")
                                    }
                                    isDragging = false
                                    lastDragNorm = null
                                }
                                isMultiTouch = true

                                val zoomChange = event.calculateZoom()
                                val panChange = event.calculatePan()
                                val centroid = event.calculateCentroid(useCurrent = true)

                                val isPinching = abs(zoomChange - 1f) > 0.015f
                                if (isPinching || zoomScale > 1.03f) {
                                    val prevScale = zoomScale
                                    val nextScale = (prevScale * zoomChange).coerceIn(1f, 6f)
                                    val ratio = nextScale / prevScale.coerceAtLeast(0.001f)
                                    val centerX = containerSize.width / 2f
                                    val centerY = containerSize.height / 2f
                                    val relX = centroid.x - centerX - panOffset.x
                                    val relY = centroid.y - centerY - panOffset.y
                                    val anchoredPan = Offset(
                                        x = panOffset.x + panChange.x - relX * (ratio - 1f),
                                        y = panOffset.y + panChange.y - relY * (ratio - 1f),
                                    )
                                    zoomScale = nextScale
                                    panOffset = if (nextScale <= 1.001f) Offset.Zero else clampPan(anchoredPan, nextScale)
                                } else if (panChange != Offset.Zero && !state.isReadOnly) {
                                    val scrollTarget = if (state.touchMode == TouchInputMode.Trackpad) {
                                        cursorNormX.toDouble() to cursorNormY.toDouble()
                                    } else {
                                        mapScreenOffsetToNormalized(centroid) ?: (0.5 to 0.5)
                                    }
                                    state.client.sendScroll(
                                        nx = scrollTarget.first,
                                        ny = scrollTarget.second,
                                        deltaX = panChange.x * 0.35,
                                        deltaY = panChange.y * 0.35,
                                    )
                                }
                                event.changes.forEach { if (it.positionChanged()) it.consume() }
                                continue
                            }

                            if (pressedCount == 0) {
                                if (!isMultiTouch && !state.isReadOnly) {
                                    val upTime = System.currentTimeMillis()
                                    if (isDragging) {
                                        if (state.touchMode == TouchInputMode.Direct) {
                                            lastDragNorm?.let { (nx, ny) ->
                                                state.client.sendMouseUp(nx, ny, button = "left")
                                            }
                                        }
                                    } else if (!longPressFired) {
                                        val heldMs = upTime - downTime
                                        val isDouble = (upTime - lastTapMs) <= doubleTapMs &&
                                            hypot(
                                                (downPos.x - lastTapPos.x).toDouble(),
                                                (downPos.y - lastTapPos.y).toDouble(),
                                            ) < slopPx * 4

                                        val target = if (state.touchMode == TouchInputMode.Trackpad) {
                                            cursorNormX.toDouble() to cursorNormY.toDouble()
                                        } else {
                                            mapScreenOffsetToNormalized(downPos)
                                        }

                                        if (target != null) {
                                            when {
                                                heldMs >= longPressMs -> {
                                                    state.client.sendClick(target.first, target.second, button = "right", clickCount = 1)
                                                    lastTapMs = 0L
                                                }
                                                isDouble -> {
                                                    state.client.sendClick(target.first, target.second, button = "left", clickCount = 2)
                                                    lastTapMs = 0L
                                                }
                                                else -> {
                                                    state.client.sendClick(target.first, target.second, button = "left", clickCount = 1)
                                                    lastTapMs = upTime
                                                    lastTapPos = downPos
                                                }
                                            }
                                        }
                                    }
                                }
                                break
                            }

                            if (!isMultiTouch && pressedCount == 1) {
                                val change = firstPressed ?: continue
                                val pos = change.position
                                if (state.isReadOnly) {
                                    if (zoomScale > 1.03f) {
                                        val delta = pos - lastSinglePos
                                        lastSinglePos = pos
                                        panOffset = clampPan(panOffset + delta, zoomScale)
                                        change.consume()
                                    }
                                    continue
                                }

                                val distFromDown = hypot(
                                    (pos.x - downPos.x).toDouble(),
                                    (pos.y - downPos.y).toDouble(),
                                )
                                val elapsed = System.currentTimeMillis() - downTime

                                if (!isDragging && !longPressFired && elapsed >= longPressMs && distFromDown < slopPx) {
                                    longPressFired = true
                                    val target = if (state.touchMode == TouchInputMode.Trackpad) {
                                        cursorNormX.toDouble() to cursorNormY.toDouble()
                                    } else {
                                        mapScreenOffsetToNormalized(pos)
                                    }
                                    target?.let { (nx, ny) ->
                                        state.client.sendClick(nx, ny, button = "right", clickCount = 1)
                                    }
                                    change.consume()
                                } else if (!longPressFired && distFromDown >= slopPx) {
                                    if (!isDragging) {
                                        isDragging = true
                                        lastSinglePos = pos
                                        if (state.touchMode == TouchInputMode.Direct) {
                                            mapScreenOffsetToNormalized(downPos)?.let { (nx, ny) ->
                                                lastDragNorm = nx to ny
                                                state.client.sendMouseDown(nx, ny, button = "left")
                                            }
                                        }
                                    }
                                    val delta = pos - lastSinglePos
                                    lastSinglePos = pos

                                    if (state.touchMode == TouchInputMode.Trackpad) {
                                        val cw = containerSize.width.toFloat().coerceAtLeast(1f)
                                        val ch = containerSize.height.toFloat().coerceAtLeast(1f)
                                        val fw = state.frameWidth.toFloat().coerceAtLeast(1f)
                                        val fh = state.frameHeight.toFloat().coerceAtLeast(1f)
                                        val containerAspect = cw / ch
                                        val frameAspect = fw / fh
                                        val fittedW = if (containerAspect > frameAspect) ch * frameAspect else cw
                                        val fittedH = if (containerAspect > frameAspect) ch else cw / frameAspect
                                        val gain = state.trackpadSensitivity / zoomScale.coerceAtLeast(1f)
                                        cursorNormX = (cursorNormX + (delta.x / fittedW.coerceAtLeast(1f)) * gain).coerceIn(0f, 1f)
                                        cursorNormY = (cursorNormY + (delta.y / fittedH.coerceAtLeast(1f)) * gain).coerceIn(0f, 1f)
                                        state.client.sendMouseMove(cursorNormX.toDouble(), cursorNormY.toDouble())
                                    } else {
                                        mapScreenOffsetToNormalized(pos)?.let { (nx, ny) ->
                                            lastDragNorm = nx to ny
                                            state.client.sendMouseMove(nx, ny)
                                        }
                                    }
                                    change.consume()
                                }
                            }
                        }
                    }
                },
            contentAlignment = Alignment.Center,
        ) {
            val revealAlpha by animateFloatAsState(
                targetValue = if (state.hasRenderedFrame) 1f else 0f,
                animationSpec = PebbleMotion.sheetTween(reducedMotion),
                label = "desktop_first_frame_alpha",
            )
            val revealScale by animateFloatAsState(
                targetValue = if (state.hasRenderedFrame || reducedMotion) 1f else 0.975f,
                animationSpec = PebbleMotion.sheetTween(reducedMotion),
                label = "desktop_first_frame_scale",
            )

            HardwareDesktopSurface(
                controller = state.videoController,
                modifier = Modifier
                    .fillMaxSize()
                    .graphicsLayer {
                        alpha = revealAlpha
                        scaleX = zoomScale * revealScale
                        scaleY = zoomScale * revealScale
                        translationX = panOffset.x
                        translationY = panOffset.y
                    },
            )

            // Virtual cursor reticle in Trackpad mode (reads cursor/zoom in draw phase — zero recomposition)
            TrackpadCursorOverlay(
                state = state,
                cursorScreenProvider = { normalizedToScreenOffset(cursorNormX, cursorNormY) },
            )

            AnimatedVisibility(
                visible = !state.hasRenderedFrame,
                enter = fadeIn(PebbleMotion.viewTween(reducedMotion)),
                exit = fadeOut(PebbleMotion.fastTween(reducedMotion)),
            ) {
                StreamEmptyOverlay(state = state)
            }
        }

        val chromeColors = remember(p) {
            PebbleStageChromeColors(
                surface = p.card.copy(alpha = 0.92f),
                border = p.s2,
                ink = p.text,
                accent = p.brand,
            )
        }

        PebbleStageChromeLayout(
            isZoomed = isZoomed,
            zoomScale = if (isZoomed) zoomScale else 1f,
            onResetZoom = {
                zoomScale = 1f
                panOffset = Offset.Zero
            },
            isControlsCollapsed = isControlsCollapsed,
            onToggleControlsCollapsed = { isControlsCollapsed = !isControlsCollapsed },
            colors = chromeColors,
            hideBottomBar = showKeyboardBar,
            collapseIcon = { collapsed ->
                PebbleIcon(
                    iconRes = if (collapsed) PebbleIcons.ExpandMore else PebbleIcons.ExpandLess,
                    contentDescription = if (collapsed) "Show Controls" else "Hide Controls",
                    tint = p.text,
                    size = 20.dp,
                )
            },
            topLeading = { _ ->
                if (handleExit != null) {
                    PebbleStageCircleButton(onClick = handleExit, colors = chromeColors) {
                        PebbleIcon(
                            iconRes = PebbleIcons.ArrowBack,
                            contentDescription = "Back to Computers",
                            tint = p.text,
                            size = 20.dp,
                        )
                    }
                } else {
                    PebbleMascot(
                        mood = state.mascotMood,
                        size = 36.dp,
                        showStatusDot = true,
                    )
                }
            },
            topCenter = { _ ->
                DesktopStatusPill(
                    state = state,
                    chromeColors = chromeColors,
                    onOpenDiagnostics = onOpenDiagnostics,
                )
            },
            bottomControls = { isCompact ->
                // 1. Touch / Trackpad Mode Toggle
                PebbleStageBarIconButton(
                    active = state.touchMode == TouchInputMode.Trackpad,
                    accentColor = p.brand,
                    onClick = {
                        state.toggleTouchMode()
                        state.showToast("${state.touchMode.label} mode")
                    },
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.PanTool,
                        contentDescription = "Mode: ${state.touchMode.label}",
                        tint = if (state.touchMode == TouchInputMode.Trackpad) p.brand else p.text,
                        size = 20.dp,
                    )
                }

                // 2. Soft Keyboard Toggle
                PebbleStageBarIconButton(
                    active = showKeyboardBar,
                    accentColor = p.brand,
                    onClick = { showKeyboardBar = !showKeyboardBar },
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Keyboard,
                        contentDescription = "Toggle Keyboard",
                        tint = if (showKeyboardBar) p.brand else p.text,
                        size = 20.dp,
                    )
                }

                // 3. Display Switcher (only if >1 display)
                if (state.displays.size > 1) {
                    Box {
                        PebbleStageBarIconButton(
                            active = false,
                            accentColor = p.brand,
                            onClick = { showDisplayMenu = true },
                        ) {
                            PebbleIcon(
                                iconRes = PebbleIcons.DesktopWindows,
                                contentDescription = "Switch Display",
                                tint = p.text,
                                size = 20.dp,
                            )
                        }
                        DropdownMenu(
                            expanded = showDisplayMenu,
                            onDismissRequest = { showDisplayMenu = false },
                            containerColor = p.card,
                        ) {
                            state.displays.forEach { d ->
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
                }

                // 4. More (•••) Session Menu
                Box {
                    PebbleStageBarIconButton(
                        active = state.sessionAudioEnabled || state.sessionCurtainEnabled || state.isReadOnly,
                        accentColor = p.brand,
                        onClick = { showMoreMenu = true },
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.MoreVert,
                            contentDescription = "More Session Options",
                            tint = if (state.sessionAudioEnabled || state.sessionCurtainEnabled || state.isReadOnly) p.brand else p.text,
                            size = 20.dp,
                        )
                    }
                    DropdownMenu(
                        expanded = showMoreMenu,
                        onDismissRequest = { showMoreMenu = false },
                        containerColor = p.card,
                    ) {
                        DropdownMenuItem(
                            text = {
                                Text(
                                    text = if (state.sessionAudioEnabled) "Remote Audio: On" else "Remote Audio: Off",
                                    color = if (state.sessionAudioEnabled) p.brand else p.text,
                                    fontSize = 13.sp,
                                )
                            },
                            onClick = {
                                showMoreMenu = false
                                state.toggleSessionAudio()
                            },
                        )
                        DropdownMenuItem(
                            text = {
                                Text(
                                    text = if (state.sessionCurtainEnabled) "Privacy Curtain: On" else "Privacy Curtain: Off",
                                    color = if (state.sessionCurtainEnabled) p.brand else p.text,
                                    fontSize = 13.sp,
                                )
                            },
                            onClick = {
                                showMoreMenu = false
                                state.toggleSessionCurtain()
                            },
                        )
                        DropdownMenuItem(
                            text = {
                                Text(
                                    text = if (state.isReadOnly) "Read-Only Mode: On" else "Read-Only Mode: Off",
                                    color = if (state.isReadOnly) p.busy else p.text,
                                    fontSize = 13.sp,
                                )
                            },
                            onClick = {
                                showMoreMenu = false
                                state.toggleReadOnly()
                            },
                        )
                        HorizontalDivider(color = p.s2)
                        listOf(
                            "auto" to "Codec: Auto (HEVC / H.264)",
                            "hevc" to "Codec: HEVC Hardware",
                            "h264" to "Codec: H.264 Hardware",
                            "jpeg" to "Codec: V2 Binary JPEG",
                        ).forEach { (wire, label) ->
                            DropdownMenuItem(
                                text = {
                                    Text(
                                        text = label,
                                        color = if (state.codecPreference == wire) p.brand else p.text,
                                        fontSize = 13.sp,
                                    )
                                },
                                onClick = {
                                    showMoreMenu = false
                                    state.selectCodec(wire)
                                },
                            )
                        }
                        HorizontalDivider(color = p.s2)
                        DropdownMenuItem(
                            text = { Text("Refresh Keyframe", color = p.text, fontSize = 13.sp) },
                            onClick = {
                                showMoreMenu = false
                                state.requestStreamRefresh()
                            },
                        )
                        if (onOpenDiagnostics != null) {
                            DropdownMenuItem(
                                text = { Text("Diagnostics", color = p.text, fontSize = 13.sp) },
                                onClick = {
                                    showMoreMenu = false
                                    onOpenDiagnostics()
                                },
                            )
                        }
                    }
                }

                // 5. Smart Autofill Primary Action
                if (isCompact) {
                    Box(
                        modifier = Modifier
                            .size(48.dp)
                            .clip(CircleShape)
                            .background(p.lilac)
                            .border(0.75.dp, p.lilacInk.copy(alpha = 0.55f), CircleShape)
                            .clickable { state.openSmartAutofill() },
                        contentAlignment = Alignment.Center,
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.Lock,
                            contentDescription = "Smart Autofill",
                            tint = p.lilacInk,
                            size = 20.dp,
                        )
                    }
                } else {
                    Row(
                        modifier = Modifier
                            .heightIn(min = 48.dp)
                            .clip(CircleShape)
                            .background(p.lilac)
                            .border(0.75.dp, p.lilacInk.copy(alpha = 0.55f), CircleShape)
                            .clickable { state.openSmartAutofill() }
                            .padding(horizontal = 14.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.Lock,
                            contentDescription = "Smart Autofill",
                            tint = p.lilacInk,
                            size = 18.dp,
                        )
                        Text(
                            text = "Autofill",
                            color = p.lilacInk,
                            fontSize = 12.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                }
            },
        )

        // Floating Soft Keyboard & Modifier Bar with imePadding() — isolated recomposition scope
        AnimatedVisibility(
            visible = showKeyboardBar,
            enter = fadeIn(PebbleMotion.viewTween(reducedMotion)) +
                slideInVertically(PebbleMotion.panelTween(reducedMotion)) { it / 2 },
            exit = fadeOut(PebbleMotion.fastTween(reducedMotion)) +
                slideOutVertically(PebbleMotion.panelTween(reducedMotion)) { it / 2 },
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .navigationBarsPadding()
                .imePadding()
                .padding(horizontal = 10.dp, vertical = 10.dp),
        ) {
            SoftKeyboardBar(state = state)
        }
    }
}

@Composable
private fun TrackpadCursorOverlay(
    state: RemoteAppState,
    cursorScreenProvider: () -> Offset,
) {
    if (!state.hasRenderedFrame || state.touchMode != TouchInputMode.Trackpad || state.isReadOnly) {
        return
    }
    val p = LocalPalette.current
    Canvas(modifier = Modifier.fillMaxSize()) {
        val cursorScreen = cursorScreenProvider()
        drawCircle(
            color = p.brand.copy(alpha = 0.25f),
            radius = 16.dp.toPx(),
            center = cursorScreen,
        )
        drawCircle(
            color = p.brand,
            radius = 6.dp.toPx(),
            center = cursorScreen,
        )
        drawCircle(
            color = Color.White,
            radius = 6.dp.toPx(),
            center = cursorScreen,
            style = Stroke(width = 1.5.dp.toPx()),
        )
    }
}

@Composable
private fun DesktopStatusPill(
    state: RemoteAppState,
    chromeColors: PebbleStageChromeColors,
    onOpenDiagnostics: (() -> Unit)?,
) {
    val p = LocalPalette.current
    Row(
        modifier = Modifier
            .heightIn(min = 48.dp)
            .clip(PebbleDimens.pillShape)
            .background(chromeColors.surface)
            .border(0.75.dp, chromeColors.border, PebbleDimens.pillShape)
            .clickable(enabled = onOpenDiagnostics != null) { onOpenDiagnostics?.invoke() }
            .padding(horizontal = 14.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Column(horizontalAlignment = Alignment.CenterHorizontally) {
            val displayTitle = state.activeComputerName?.takeIf { it.isNotBlank() }
                ?: state.hostInfo?.hostname?.takeIf { it.isNotBlank() }
                ?: "Pebble Host"
            Text(
                text = displayTitle,
                color = p.text,
                fontSize = 13.sp,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            val statusColor = when (state.streamStatus) {
                StreamStatus.Connected -> p.brand
                StreamStatus.Connecting -> p.busy
                StreamStatus.PermissionDenied -> p.busy
                StreamStatus.Error -> p.danger
                StreamStatus.Disconnected -> p.mute
            }
            val telemetryText = when (state.streamStatus) {
                StreamStatus.Connected -> {
                    val rttPart = if (state.rttMs >= 0) " · ${state.rttMs}ms" else ""
                    val roPart = if (state.isReadOnly) " · RO" else ""
                    "${state.activeCodec} · ${state.measuredFps}fps$rttPart$roPart"
                }
                StreamStatus.Connecting -> "V2 Connecting…"
                StreamStatus.PermissionDenied -> "Screen Denied"
                StreamStatus.Error -> "Offline"
                StreamStatus.Disconnected -> "Paused"
            }
            Text(
                text = telemetryText,
                color = statusColor,
                fontSize = 11.sp,
                fontFamily = MonoFont,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun SoftKeyboardBar(state: RemoteAppState) {
    val p = LocalPalette.current
    var modCmd by remember { mutableStateOf(false) }
    var modCtrl by remember { mutableStateOf(false) }
    var modAlt by remember { mutableStateOf(false) }
    var modShift by remember { mutableStateOf(false) }
    var typedBuffer by remember { mutableStateOf("") }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(20.dp))
            .background(p.card.copy(alpha = 0.94f))
            .border(0.75.dp, p.s2, RoundedCornerShape(20.dp))
            .padding(10.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            ModifierKeyChip("⌘ Cmd", modCmd) { modCmd = !modCmd }
            ModifierKeyChip("⌃ Ctrl", modCtrl) { modCtrl = !modCtrl }
            ModifierKeyChip("⌥ Alt", modAlt) { modAlt = !modAlt }
            ModifierKeyChip("⇧ Shift", modShift) { modShift = !modShift }

            SpecialKeyChip("Esc") { if (!state.isReadOnly) state.client.sendKey("Escape", modShift, modCtrl, modAlt, modCmd) }
            SpecialKeyChip("Tab") { if (!state.isReadOnly) state.client.sendKey("Tab", modShift, modCtrl, modAlt, modCmd) }
            SpecialKeyChip("Enter") { if (!state.isReadOnly) state.client.sendKey("Enter", modShift, modCtrl, modAlt, modCmd) }
            SpecialKeyChip("Bksp") { if (!state.isReadOnly) state.client.sendKey("Backspace", modShift, modCtrl, modAlt, modCmd) }
            SpecialKeyChip("↑") { if (!state.isReadOnly) state.client.sendKey("ArrowUp", modShift, modCtrl, modAlt, modCmd) }
            SpecialKeyChip("↓") { if (!state.isReadOnly) state.client.sendKey("ArrowDown", modShift, modCtrl, modAlt, modCmd) }
            SpecialKeyChip("←") { if (!state.isReadOnly) state.client.sendKey("ArrowLeft", modShift, modCtrl, modAlt, modCmd) }
            SpecialKeyChip("→") { if (!state.isReadOnly) state.client.sendKey("ArrowRight", modShift, modCtrl, modAlt, modCmd) }
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Box(
                modifier = Modifier
                    .weight(1f)
                    .heightIn(min = 48.dp)
                    .clip(PebbleDimens.rowShape)
                    .background(p.s1)
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                contentAlignment = Alignment.CenterStart,
            ) {
                if (typedBuffer.isEmpty()) {
                    Text(
                        text = if (state.isReadOnly) "Read-only mode active" else "Type text to send via V2 HID…",
                        color = p.mute,
                        fontSize = 13.sp,
                    )
                }
                BasicTextField(
                    value = typedBuffer,
                    onValueChange = { typedBuffer = it },
                    enabled = !state.isReadOnly,
                    singleLine = true,
                    textStyle = TextStyle(color = p.text, fontSize = 14.sp),
                    cursorBrush = SolidColor(p.brand),
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                    keyboardActions = KeyboardActions(
                        onSend = {
                            if (!state.isReadOnly && typedBuffer.isNotEmpty()) {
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
                    .heightIn(min = 48.dp)
                    .clip(PebbleDimens.rowShape)
                    .background(p.brand)
                    .clickable(enabled = !state.isReadOnly) {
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
                    .padding(horizontal = 14.dp),
                contentAlignment = Alignment.Center,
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

private fun mapHardwareKey(key: Key): String? = when (key) {
    Key.Enter, Key.NumPadEnter -> "Enter"
    Key.Backspace -> "Backspace"
    Key.Delete -> "Delete"
    Key.Tab -> "Tab"
    Key.Escape -> "Escape"
    Key.DirectionUp -> "ArrowUp"
    Key.DirectionDown -> "ArrowDown"
    Key.DirectionLeft -> "ArrowLeft"
    Key.DirectionRight -> "ArrowRight"
    Key.MoveHome -> "Home"
    Key.MoveEnd -> "End"
    Key.PageUp -> "PageUp"
    Key.PageDown -> "PageDown"
    else -> null
}

@Composable
private fun StreamEmptyOverlay(state: RemoteAppState) {
    val p = LocalPalette.current
    if (state.streamStatus == StreamStatus.Connecting) {
        val hasNegotiatedCodec = state.activeCodec.isNotBlank() && !state.activeCodec.equals("auto", ignoreCase = true)
        val phase = PebbleConnectPhase.forSessionState(
            isStreaming = state.hasRenderedFrame,
            isWaitingFirstFrame = hasNegotiatedCodec,
            isReconnecting = false,
        )
        val label = if (phase == PebbleConnectPhase.Decoding) {
            "Waiting for ${state.activeCodec.uppercase(Locale.US)} frame…"
        } else {
            "Connecting V2 Stream…"
        }
        Box(
            modifier = Modifier
                .padding(24.dp)
                .clip(PebbleDimens.cardShape)
                .background(Color(0xFF1F1D1B))
                .border(0.75.dp, Color(0xFF33302D), PebbleDimens.cardShape)
                .padding(horizontal = 20.dp, vertical = 16.dp),
            contentAlignment = Alignment.Center,
        ) {
            PebbleConnectProgress(
                phase = phase,
                label = label,
                accentColor = p.brand,
            )
        }
        return
    }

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
                ?: "V2 HEVC/H.264 stream from ${state.hostUrl.ifBlank { "unconfigured host" }}",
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
            .size(48.dp)
            .clip(CircleShape)
            .clickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier = Modifier
                .size(38.dp)
                .clip(CircleShape)
                .background(if (active) p.brand.copy(alpha = 0.22f) else Color.Transparent),
            contentAlignment = Alignment.Center,
        ) {
            PebbleIcon(
                iconRes = iconRes,
                contentDescription = contentDescription,
                tint = if (active) p.brand else p.text,
                size = 20.dp,
            )
        }
    }
}

@Composable
private fun ModifierKeyChip(label: String, active: Boolean, onClick: () -> Unit) {
    val p = LocalPalette.current
    Box(
        modifier = Modifier
            .heightIn(min = 48.dp)
            .clip(RoundedCornerShape(10.dp))
            .clickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier = Modifier
                .clip(RoundedCornerShape(10.dp))
                .background(if (active) p.brand else p.s1)
                .padding(horizontal = 10.dp, vertical = 7.dp),
        ) {
            Text(
                text = label,
                color = if (active) p.eye else p.text2,
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
            )
        }
    }
}

@Composable
private fun SpecialKeyChip(label: String, onClick: () -> Unit) {
    val p = LocalPalette.current
    Box(
        modifier = Modifier
            .heightIn(min = 48.dp)
            .clip(RoundedCornerShape(10.dp))
            .clickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier = Modifier
                .clip(RoundedCornerShape(10.dp))
                .background(p.s1)
                .padding(horizontal = 10.dp, vertical = 7.dp),
        ) {
            Text(
                text = label,
                color = p.text,
                fontSize = 12.sp,
                fontWeight = FontWeight.Medium,
            )
        }
    }
}
