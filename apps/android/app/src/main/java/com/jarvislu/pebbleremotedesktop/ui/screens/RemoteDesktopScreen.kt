package com.jarvislu.pebbleremotedesktop.ui.screens

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.BorderStroke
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
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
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
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.TextFieldValue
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
import com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n
import com.jarvislu.pebbleremotedesktop.ui.components.HardwareDesktopSurface
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleConnectPhase
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleConnectProgress
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleDesktopHealthMetrics
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleMotion
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageBarIconButton
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageChromeColors
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageChromeLayout
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageCircleButton
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageCompactTopPillConfig
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageDrawerRow
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageDrawerTile
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageEdgeSide
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageStatusTone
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
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

@Composable
fun RemoteDesktopScreen(
    state: RemoteAppState,
    onExitSession: (() -> Unit)? = null,
    onOpenDiagnostics: (() -> Unit)? = null,
) {
    val p = LocalPalette.current
    val reducedMotion = rememberPebbleReducedMotion()
    val haptic = LocalHapticFeedback.current
    val gestureScope = rememberCoroutineScope()
    var containerSize by remember { mutableStateOf(IntSize.Zero) }
    var showKeyboardBar by remember { mutableStateOf(false) }
    var isDrawerOpen by remember { mutableStateOf(false) }
    var edgeSide by remember { mutableStateOf(PebbleStageEdgeSide.END) }
    var isExiting by remember { mutableStateOf(false) }

    // System Back priority: dismiss keyboard -> collapse control drawer -> exit session (MainScreen).
    BackHandler(enabled = showKeyboardBar || isDrawerOpen) {
        when (
            resolveRemoteDesktopBackAction(
                showKeyboardBar = showKeyboardBar,
                isDrawerOpen = isDrawerOpen,
                showDiagnostics = false,
                isSessionOpen = false,
            )
        ) {
            RemoteDesktopBackAction.DISMISS_KEYBOARD -> showKeyboardBar = false
            RemoteDesktopBackAction.CLOSE_DRAWER -> isDrawerOpen = false
            else -> Unit
        }
    }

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
    val densityValue = LocalDensity.current.density
    var zoomScale by remember { mutableFloatStateOf(1f) }
    var panOffset by remember { mutableStateOf(Offset.Zero) }
    val isZoomed by remember { derivedStateOf { zoomScale > 1.03f } }

    // Virtual cursor for Trackpad mode (normalized 0..1)
    var cursorNormX by remember { mutableFloatStateOf(0.5f) }
    var cursorNormY by remember { mutableFloatStateOf(0.5f) }
    var lastTapMs by remember { mutableLongStateOf(0L) }
    var lastTapPos by remember { mutableStateOf(Offset.Zero) }
    var tapStreakCount by remember { mutableIntStateOf(0) }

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
                    val longPressMs = 400L
                    val doubleTapMs = 300L
                    val tapDragArmMs = 260L

                    awaitEachGesture {
                        val firstDown = awaitFirstDown(requireUnconsumed = true)
                        val downPos = firstDown.position
                        val downTime = System.currentTimeMillis()
                        var isMultiTouch = false
                        var isPanningViewport = false
                        var isRemoteMouseDragging = false
                        var isTrackpadMoving = false
                        var longPressArmed = false
                        var pinchActive = false
                        var lastSinglePos = downPos
                        var lastMoveMs = downTime
                        var lastDragNorm: Pair<Double, Double>? = null

                        // Tap-and-a-half drag arming (within 260ms of previous tap)
                        val dragArmedOnDown = !state.isReadOnly &&
                            lastTapMs > 0L &&
                            (downTime - lastTapMs) <= tapDragArmMs &&
                            hypot(
                                (downPos.x - lastTapPos.x).toDouble(),
                                (downPos.y - lastTapPos.y).toDouble(),
                            ) < slopPx * 4

                        var longPressJob: Job? = if (state.isReadOnly || dragArmedOnDown) {
                            null
                        } else {
                            gestureScope.launch {
                                delay(longPressMs)
                                if (!isMultiTouch && !isPanningViewport && !isRemoteMouseDragging && !isTrackpadMoving && !longPressArmed) {
                                    longPressArmed = true
                                    haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                                }
                            }
                        }

                        try {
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
                                longPressJob?.cancel()
                                longPressJob = null
                                longPressArmed = false
                                if (isRemoteMouseDragging && !state.isReadOnly) {
                                    lastDragNorm?.let { (nx, ny) ->
                                        state.client.sendMouseUp(nx, ny, button = "left")
                                    }
                                    isRemoteMouseDragging = false
                                    lastDragNorm = null
                                }
                                isMultiTouch = true

                                val zoomChange = event.calculateZoom()
                                val panChange = event.calculatePan()
                                val centroid = event.calculateCentroid(useCurrent = true)

                                if (abs(zoomChange - 1f) > 0.015f) {
                                    pinchActive = true
                                }
                                if (pinchActive) {
                                    val prevScale = zoomScale
                                    val nextScale = RemoteDesktopZoomMath.clampScale(prevScale * zoomChange)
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
                                    panOffset = if (nextScale <= 1.03f) Offset.Zero else clampPan(anchoredPan, nextScale)
                                } else if (panChange != Offset.Zero && !state.isReadOnly) {
                                    // Two-finger scroll works at ANY zoom level (parity with Pebble)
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
                                // Snap back near 1.0x
                                if (zoomScale <= 1.03f && (zoomScale != 1f || panOffset != Offset.Zero)) {
                                    zoomScale = 1f
                                    panOffset = Offset.Zero
                                }
                                if (!isMultiTouch && !state.isReadOnly) {
                                    val upTime = System.currentTimeMillis()
                                    if (isRemoteMouseDragging) {
                                        lastDragNorm?.let { (nx, ny) ->
                                            state.client.sendMouseUp(nx, ny, button = "left")
                                        }
                                    } else if (!isPanningViewport && !isTrackpadMoving) {
                                        val heldMs = upTime - downTime
                                        val withinMultiTap = (upTime - lastTapMs) <= doubleTapMs &&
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
                                            if (longPressArmed || heldMs >= longPressMs) {
                                                state.client.sendClick(target.first, target.second, button = "right", clickCount = 1)
                                                lastTapMs = 0L
                                                tapStreakCount = 0
                                            } else {
                                                val nextClickCount = if (withinMultiTap) (tapStreakCount + 1).coerceAtMost(3) else 1
                                                state.client.sendClick(target.first, target.second, button = "left", clickCount = nextClickCount)
                                                if (nextClickCount >= 3) {
                                                    lastTapMs = 0L
                                                    tapStreakCount = 0
                                                } else {
                                                    lastTapMs = upTime
                                                    lastTapPos = downPos
                                                    tapStreakCount = nextClickCount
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
                                val nowMs = System.currentTimeMillis()
                                val dtSec = ((nowMs - lastMoveMs).coerceAtLeast(4L)) / 1000f
                                lastMoveMs = nowMs

                                // View-only mode: single-finger pans zoomed viewport
                                if (state.isReadOnly) {
                                    if (zoomScale > 1.03f) {
                                        val delta = pos - lastSinglePos
                                        lastSinglePos = pos
                                        if (delta != Offset.Zero) {
                                            isPanningViewport = true
                                            panOffset = clampPan(panOffset + delta, zoomScale)
                                            change.consume()
                                        }
                                    }
                                    continue
                                }

                                val distFromDown = hypot(
                                    (pos.x - downPos.x).toDouble(),
                                    (pos.y - downPos.y).toDouble(),
                                )
                                val elapsed = nowMs - downTime

                                if (!isPanningViewport && !isRemoteMouseDragging && !isTrackpadMoving &&
                                    !longPressArmed && elapsed >= longPressMs && distFromDown < slopPx
                                ) {
                                    longPressJob?.cancel()
                                    longPressJob = null
                                    longPressArmed = true
                                    haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                                    change.consume()
                                    continue
                                }

                                if (distFromDown >= slopPx) {
                                    longPressJob?.cancel()
                                    longPressJob = null
                                    val delta = pos - lastSinglePos
                                    lastSinglePos = pos

                                    if (state.touchMode == TouchInputMode.Trackpad) {
                                        if (!isTrackpadMoving) {
                                            isTrackpadMoving = true
                                            if (dragArmedOnDown || longPressArmed) {
                                                longPressArmed = false
                                                isRemoteMouseDragging = true
                                                val nx = cursorNormX.toDouble()
                                                val ny = cursorNormY.toDouble()
                                                lastDragNorm = nx to ny
                                                state.client.sendMouseDown(nx, ny, button = "left")
                                            }
                                        }
                                        val (nextX, nextY) = RemoteDesktopZoomMath.stepTrackpadCursor(
                                            cursorNormX = cursorNormX,
                                            cursorNormY = cursorNormY,
                                            deltaPxX = delta.x,
                                            deltaPxY = delta.y,
                                            dtSeconds = dtSec,
                                            density = densityValue,
                                            sensitivity = state.trackpadSensitivity,
                                            zoomScale = zoomScale,
                                            containerWidth = containerSize.width.toFloat(),
                                            containerHeight = containerSize.height.toFloat(),
                                            frameWidth = state.frameWidth.toFloat(),
                                            frameHeight = state.frameHeight.toFloat(),
                                        )
                                        cursorNormX = nextX
                                        cursorNormY = nextY
                                        if (zoomScale > 1.03f) {
                                            panOffset = RemoteDesktopZoomMath.ensuringVisible(
                                                nx = cursorNormX,
                                                ny = cursorNormY,
                                                zoomScale = zoomScale,
                                                panOffset = panOffset,
                                                containerWidth = containerSize.width.toFloat(),
                                                containerHeight = containerSize.height.toFloat(),
                                                frameWidth = state.frameWidth.toFloat(),
                                                frameHeight = state.frameHeight.toFloat(),
                                            )
                                        }
                                        val nx = cursorNormX.toDouble()
                                        val ny = cursorNormY.toDouble()
                                        if (isRemoteMouseDragging) lastDragNorm = nx to ny
                                        state.client.sendMouseMove(
                                            nx,
                                            ny,
                                            buttons = if (isRemoteMouseDragging) 1 else 0,
                                        )
                                        change.consume()
                                    } else {
                                        // Direct Touch mode (Pebble parity):
                                        // When zoomed & not drag-armed / long-pressed, single-finger drags PAN the viewport.
                                        if (!isRemoteMouseDragging && !isPanningViewport) {
                                            if (zoomScale > 1.03f && !dragArmedOnDown && !longPressArmed) {
                                                isPanningViewport = true
                                            } else {
                                                longPressArmed = false
                                                isRemoteMouseDragging = true
                                                mapScreenOffsetToNormalized(downPos)?.let { (nx, ny) ->
                                                    lastDragNorm = nx to ny
                                                    state.client.sendMouseDown(nx, ny, button = "left")
                                                }
                                            }
                                        }
                                        if (isPanningViewport) {
                                            panOffset = clampPan(panOffset + delta, zoomScale)
                                        } else {
                                            mapScreenOffsetToNormalized(pos)?.let { (nx, ny) ->
                                                lastDragNorm = nx to ny
                                                state.client.sendMouseMove(
                                                    nx,
                                                    ny,
                                                    buttons = if (isRemoteMouseDragging) 1 else 0,
                                                )
                                            }
                                        }
                                        change.consume()
                                    }
                                }
                            }
                        }
                        } finally {
                            longPressJob?.cancel()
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

            AnimatedVisibility(
                visible = state.hasRenderedFrame && state.isReadOnly,
                enter = fadeIn(PebbleMotion.fastTween(reducedMotion)),
                exit = fadeOut(PebbleMotion.fastTween(reducedMotion)),
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .statusBarsPadding()
                    .padding(top = 60.dp, start = 16.dp, end = 16.dp),
            ) {
                Surface(
                    shape = RoundedCornerShape(999.dp),
                    color = p.card.copy(alpha = 0.94f),
                    shadowElevation = 6.dp,
                ) {
                    Row(
                        modifier = Modifier
                            .border(1.dp, p.s2, RoundedCornerShape(999.dp))
                            .padding(start = 14.dp, end = 8.dp, top = 6.dp, bottom = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Text(
                            text = if (state.controlTakenOver) {
                                PebbleI18n.t(
                                    "desktop_view_only_taken_over",
                                    "View-only mode — control was taken over by another client",
                                )
                            } else {
                                PebbleI18n.t("desktop_view_only_mode", "View-only mode")
                            },
                            color = p.text,
                            style = MaterialTheme.typography.labelMedium,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                        Button(
                            onClick = { state.takeOverControl() },
                            shape = RoundedCornerShape(999.dp),
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = p.brand),
                        ) {
                            Text(
                                text = PebbleI18n.t("desktop_take_over_control", "Take over"),
                                style = MaterialTheme.typography.labelMedium,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                    }
                }
            }
        }

        val chromeColors = remember(p) {
            PebbleStageChromeColors(
                surface = p.card.copy(alpha = 0.92f),
                border = p.s2,
                ink = p.text,
                accent = p.brand,
                warn = p.busy,
                danger = p.danger,
            )
        }

        val statusTone = when {
            state.streamStatus == StreamStatus.Error || state.streamStatus == StreamStatus.PermissionDenied -> PebbleStageStatusTone.OFFLINE
            state.streamStatus == StreamStatus.Connecting -> PebbleStageStatusTone.CONNECTING
            state.isReadOnly -> PebbleStageStatusTone.ALERT
            else -> PebbleStageStatusTone.CONNECTED
        }

        val compactTopPill = remember(
            handleExit,
            state.streamStatus,
            state.measuredFps,
            showKeyboardBar,
        ) {
            handleExit?.let { exit ->
                PebbleStageCompactTopPillConfig(
                    fpsText = resolveCompactTopPillFpsText(
                        isConnected = state.streamStatus == StreamStatus.Connected,
                        measuredFps = state.measuredFps,
                    ),
                    isKeyboardActive = showKeyboardBar,
                    backLabel = "Exit Session",
                    keyboardLabel = "Keyboard",
                    menuLabel = "Open Controls",
                    onBack = exit,
                    onToggleKeyboard = { showKeyboardBar = !showKeyboardBar },
                    onOpenMenu = { isDrawerOpen = true },
                )
            }
        }

        PebbleStageChromeLayout(
            isZoomed = isZoomed,
            zoomScale = if (isZoomed) zoomScale else 1f,
            onResetZoom = {
                zoomScale = 1f
                panOffset = Offset.Zero
            },
            isDrawerOpen = isDrawerOpen,
            onDrawerOpenChange = { isDrawerOpen = it },
            colors = chromeColors,
            edgeSide = edgeSide,
            statusTone = statusTone,
            compactTopPill = compactTopPill,
            healthProvider = {
                val connState = when (state.streamStatus) {
                    StreamStatus.Connected -> "streaming"
                    StreamStatus.Connecting -> "connecting"
                    StreamStatus.Error, StreamStatus.PermissionDenied -> "error"
                    StreamStatus.Disconnected -> "disconnected"
                }
                PebbleDesktopHealthMetrics(
                    connectionState = connState,
                    fps = state.measuredFps.toDouble(),
                    rttMs = if (state.rttMs >= 0) state.rttMs.toDouble() else 0.0,
                    bitrateKbps = state.bitrateKbps.toDouble(),
                    codecLabel = state.activeCodec,
                    isLowQuality = state.codecPreference == "jpeg",
                )
            },
            onRefreshStream = { state.connectStream() },
            drawerContent = { _ ->
                // Header: status pill + close-drawer IconButton (48dp touch target)
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Box(modifier = Modifier.weight(1f)) {
                        DesktopStatusPill(
                            state = state,
                            chromeColors = chromeColors,
                            onOpenDiagnostics = onOpenDiagnostics?.let { open ->
                                {
                                    isDrawerOpen = false
                                    open()
                                }
                            },
                        )
                    }
                    Spacer(modifier = Modifier.width(8.dp))
                    IconButton(
                        onClick = { isDrawerOpen = false },
                        modifier = Modifier.size(48.dp),
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.Close,
                            contentDescription = "Close Controls",
                            tint = p.text,
                            size = 18.dp,
                        )
                    }
                }

                // Pinned top session exit action (outside the lower scrolled options area)
                if (handleExit != null) {
                    PebbleStageDrawerRow(
                        title = "Exit Session",
                        destructive = true,
                        colors = chromeColors,
                        onClick = {
                            isDrawerOpen = false
                            handleExit()
                        },
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.ArrowBack,
                            contentDescription = "Exit Session",
                            tint = p.danger,
                            size = 18.dp,
                        )
                    }
                    HorizontalDivider(color = p.s2)
                }

                // 2x2 Quick Action Tiles
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    PebbleStageDrawerTile(
                        title = state.touchMode.label,
                        active = state.touchMode == TouchInputMode.Trackpad,
                        colors = chromeColors,
                        modifier = Modifier.weight(1f),
                        onClick = {
                            state.toggleTouchMode()
                            state.showToast("${state.touchMode.label} mode")
                        },
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.PanTool,
                            contentDescription = "Mode: ${state.touchMode.label}",
                            tint = if (state.touchMode == TouchInputMode.Trackpad) p.brand else p.text,
                            size = 18.dp,
                        )
                    }
                    PebbleStageDrawerTile(
                        title = "Keyboard",
                        active = showKeyboardBar,
                        colors = chromeColors,
                        modifier = Modifier.weight(1f),
                        onClick = {
                            showKeyboardBar = !showKeyboardBar
                            if (showKeyboardBar) isDrawerOpen = false
                        },
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.Keyboard,
                            contentDescription = "Toggle Keyboard",
                            tint = if (showKeyboardBar) p.brand else p.text,
                            size = 18.dp,
                        )
                    }
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    PebbleStageDrawerTile(
                        title = "Audio",
                        subtitle = if (state.sessionAudioEnabled) "On" else "Muted",
                        active = state.sessionAudioEnabled,
                        colors = chromeColors,
                        modifier = Modifier.weight(1f),
                        onClick = { state.toggleSessionAudio() },
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.Tune,
                            contentDescription = "Remote Audio",
                            tint = if (state.sessionAudioEnabled) p.brand else p.text,
                            size = 18.dp,
                        )
                    }
                    PebbleStageDrawerTile(
                        title = "Autofill",
                        active = false,
                        colors = chromeColors,
                        modifier = Modifier.weight(1f),
                        onClick = {
                            isDrawerOpen = false
                            state.openSmartAutofill()
                        },
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.Lock,
                            contentDescription = "Smart Autofill",
                            tint = p.lilacInk,
                            size = 18.dp,
                        )
                    }
                }

                // Native Material 3 Codec selector
                val codecOptions = remember {
                    listOf("auto" to "Auto", "hevc" to "HEVC", "h264" to "H.264", "jpeg" to "JPEG")
                }
                SingleChoiceSegmentedButtonRow(
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    codecOptions.forEachIndexed { idx, (wire, label) ->
                        val active = state.codecPreference == wire
                        SegmentedButton(
                            selected = active,
                            onClick = { state.selectCodec(wire) },
                            shape = SegmentedButtonDefaults.itemShape(idx, codecOptions.size),
                            icon = {},
                            colors = SegmentedButtonDefaults.colors(
                                activeContainerColor = p.brand.copy(alpha = 0.22f),
                                activeContentColor = p.brand,
                                activeBorderColor = p.brand.copy(alpha = 0.55f),
                                inactiveContainerColor = p.s1,
                                inactiveContentColor = p.text,
                                inactiveBorderColor = p.s2,
                            ),
                            label = {
                                Text(
                                    text = label,
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            },
                        )
                    }
                }

                // Display switcher (only when >1 display)
                if (state.displays.size > 1) {
                    state.displays.forEach { d ->
                        val active = d.id == state.selectedDisplayId
                        PebbleStageDrawerRow(
                            title = d.name,
                            value = "${d.width}×${d.height}",
                            active = active,
                            colors = chromeColors,
                            onClick = { state.selectDisplay(d.id) },
                        ) {
                            PebbleIcon(
                                iconRes = PebbleIcons.DesktopWindows,
                                contentDescription = d.name,
                                tint = if (active) p.brand else p.text,
                                size = 18.dp,
                            )
                        }
                    }
                }

                // Session rows
                PebbleStageDrawerRow(
                    title = "Privacy Curtain",
                    value = if (state.sessionCurtainEnabled) "On" else "Off",
                    active = state.sessionCurtainEnabled,
                    colors = chromeColors,
                    onClick = { state.toggleSessionCurtain() },
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.VisibilityOff,
                        contentDescription = "Privacy Curtain",
                        tint = if (state.sessionCurtainEnabled) p.brand else p.text,
                        size = 18.dp,
                    )
                }

                PebbleStageDrawerRow(
                    title = "Read-Only Mode",
                    value = if (state.isReadOnly) "On" else "Off",
                    active = state.isReadOnly,
                    colors = chromeColors,
                    onClick = { state.toggleReadOnly() },
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Visibility,
                        contentDescription = "Read-Only Mode",
                        tint = if (state.isReadOnly) p.busy else p.text,
                        size = 18.dp,
                    )
                }

                PebbleStageDrawerRow(
                    title = "Refresh Keyframe",
                    colors = chromeColors,
                    onClick = {
                        state.requestStreamRefresh()
                        isDrawerOpen = false
                    },
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Refresh,
                        contentDescription = "Refresh Keyframe",
                        tint = p.text,
                        size = 18.dp,
                    )
                }

                if (onOpenDiagnostics != null) {
                    PebbleStageDrawerRow(
                        title = "Diagnostics",
                        colors = chromeColors,
                        onClick = {
                            isDrawerOpen = false
                            onOpenDiagnostics()
                        },
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.MoreVert,
                            contentDescription = "Diagnostics",
                            tint = p.text,
                            size = 18.dp,
                        )
                    }
                }

                PebbleStageDrawerRow(
                    title = "Edge Handle",
                    value = if (edgeSide == PebbleStageEdgeSide.END) "Right" else "Left",
                    colors = chromeColors,
                    onClick = {
                        edgeSide = if (edgeSide == PebbleStageEdgeSide.END) {
                            PebbleStageEdgeSide.START
                        } else {
                            PebbleStageEdgeSide.END
                        }
                    },
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.MoreVert,
                        contentDescription = "Edge Handle",
                        tint = p.text,
                        size = 18.dp,
                    )
                }
            },
        )

        // Floating Direct-Input Soft Keyboard Accessory Strip with imePadding()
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
            SoftKeyboardBar(
                state = state,
                onDismiss = { showKeyboardBar = false },
            )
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
private fun SoftKeyboardBar(
    state: RemoteAppState,
    onDismiss: () -> Unit,
) {
    val p = LocalPalette.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val focusRequester = remember { FocusRequester() }
    var modCmd by remember { mutableStateOf(false) }
    var modCtrl by remember { mutableStateOf(false) }
    var modAlt by remember { mutableStateOf(false) }
    var modShift by remember { mutableStateOf(false) }

    val sentinel = "\u200B"
    var hiddenField by remember {
        mutableStateOf(TextFieldValue(text = sentinel, selection = TextRange(sentinel.length)))
    }

    fun resetMods() {
        modCmd = false
        modCtrl = false
        modAlt = false
        modShift = false
    }

    fun sendKeyDirect(key: String) {
        if (state.isReadOnly) return
        state.client.sendKey(key, modShift, modCtrl, modAlt, modCmd)
        resetMods()
    }

    fun forwardCommittedText(committed: String) {
        if (state.isReadOnly || committed.isEmpty()) return
        val hasSticky = modCmd || modCtrl || modAlt || modShift
        if (hasSticky) {
            if (committed.length == 1 && committed[0].code in 0x20..0x7E) {
                val ch = committed[0]
                val keyName = when (ch) {
                    '\n', '\r' -> "Enter"
                    '\t' -> "Tab"
                    ' ' -> " "
                    else -> ch.toString()
                }
                state.client.sendKey(keyName, modShift, modCtrl, modAlt, modCmd)
                resetMods()
                return
            }
            resetMods()
        }
        var chunk = StringBuilder()
        fun flushChunk() {
            if (chunk.isNotEmpty()) {
                state.client.sendTypeText(chunk.toString())
                chunk = StringBuilder()
            }
        }
        for (ch in committed) {
            when (ch) {
                '\n', '\r' -> {
                    flushChunk()
                    state.client.sendKey("Enter")
                }
                '\t' -> {
                    flushChunk()
                    state.client.sendKey("Tab")
                }
                else -> chunk.append(ch)
            }
        }
        flushChunk()
    }

    LaunchedEffect(Unit) {
        if (!state.isReadOnly) {
            runCatching { focusRequester.requestFocus() }
            keyboardController?.show()
        }
    }

    DisposableEffect(Unit) {
        onDispose {
            keyboardController?.hide()
        }
    }

    Surface(
        shape = RoundedCornerShape(20.dp),
        color = p.card.copy(alpha = 0.94f),
        tonalElevation = 6.dp,
        border = BorderStroke(0.75.dp, p.s2),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 8.dp, vertical = 6.dp),
        ) {
        // Zero-footprint direct-input IME bridge (no visible draft box or Submit button)
        if (!state.isReadOnly) {
            BasicTextField(
                value = hiddenField,
                onValueChange = { next ->
                    val raw = next.text
                    // Backspace pressed when buffer only contains sentinel
                    if (!raw.startsWith(sentinel)) {
                        sendKeyDirect("Backspace")
                        hiddenField = TextFieldValue(text = sentinel, selection = TextRange(sentinel.length))
                        return@BasicTextField
                    }
                    // Keep composing IME text (e.g. Pinyin) in hidden buffer until committed
                    if (next.composition != null) {
                        hiddenField = next
                        return@BasicTextField
                    }
                    val committed = raw.removePrefix(sentinel)
                    if (committed.isNotEmpty()) {
                        forwardCommittedText(committed)
                    }
                    hiddenField = TextFieldValue(text = sentinel, selection = TextRange(sentinel.length))
                },
                singleLine = false,
                textStyle = TextStyle(color = Color.Transparent, fontSize = 1.sp),
                cursorBrush = SolidColor(Color.Transparent),
                keyboardOptions = KeyboardOptions(
                    autoCorrectEnabled = false,
                    imeAction = ImeAction.Default,
                ),
                keyboardActions = KeyboardActions(
                    onDone = { sendKeyDirect("Enter") },
                    onSend = { sendKeyDirect("Enter") },
                    onGo = { sendKeyDirect("Enter") },
                    onSearch = { sendKeyDirect("Enter") },
                ),
                modifier = Modifier
                    .size(1.dp)
                    .alpha(0f)
                    .focusRequester(focusRequester)
                    .onPreviewKeyEvent { ev ->
                        if (ev.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                        val mapped = resolveDirectImePreviewKey(
                            key = ev.key,
                            hasComposition = hiddenField.composition != null,
                            textEqualsSentinel = hiddenField.text == sentinel,
                        )
                        if (mapped != null) {
                            sendKeyDirect(mapped)
                            true
                        } else {
                            false
                        }
                    },
            )
        }

        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState()),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            SpecialKeyChip("✕") {
                keyboardController?.hide()
                onDismiss()
            }
            ModifierKeyChip("⌘", modCmd) { modCmd = !modCmd }
            ModifierKeyChip("⌃", modCtrl) { modCtrl = !modCtrl }
            ModifierKeyChip("⌥", modAlt) { modAlt = !modAlt }
            ModifierKeyChip("⇧", modShift) { modShift = !modShift }

            SpecialKeyChip("Esc") { sendKeyDirect("Escape") }
            SpecialKeyChip("Tab") { sendKeyDirect("Tab") }
            SpecialKeyChip("↵") { sendKeyDirect("Enter") }
            SpecialKeyChip("⌫") { sendKeyDirect("Backspace") }
            SpecialKeyChip("Del") { sendKeyDirect("Delete") }
            SpecialKeyChip("↑") { sendKeyDirect("ArrowUp") }
            SpecialKeyChip("↓") { sendKeyDirect("ArrowDown") }
            SpecialKeyChip("←") { sendKeyDirect("ArrowLeft") }
            SpecialKeyChip("→") { sendKeyDirect("ArrowRight") }
            SpecialKeyChip("Home") { sendKeyDirect("Home") }
            SpecialKeyChip("End") { sendKeyDirect("End") }
            SpecialKeyChip("PgUp") { sendKeyDirect("PageUp") }
            SpecialKeyChip("PgDn") { sendKeyDirect("PageDown") }
            SpecialKeyChip("⌃⌥⌫") {
                if (!state.isReadOnly) {
                    state.client.sendKey("Delete", shift = false, ctrl = true, alt = true, meta = false)
                    resetMods()
                }
            }
            SpecialKeyChip("Rel") {
                if (!state.isReadOnly) {
                    resetMods()
                    state.client.sendReleaseAll()
                }
            }
        }
        }
    }
}

internal fun resolveDirectImePreviewKey(
    key: Key,
    hasComposition: Boolean,
    textEqualsSentinel: Boolean,
): String? {
    if (hasComposition) return null
    return when (key) {
        Key.Enter, Key.NumPadEnter -> "Enter"
        Key.Backspace -> if (textEqualsSentinel) "Backspace" else null
        Key.Tab -> "Tab"
        else -> null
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
