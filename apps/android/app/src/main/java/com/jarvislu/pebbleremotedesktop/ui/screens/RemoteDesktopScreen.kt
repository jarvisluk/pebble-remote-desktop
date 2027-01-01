package com.jarvislu.pebbleremotedesktop.ui.screens

import android.content.res.Configuration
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
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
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
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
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
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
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
import androidx.compose.ui.focus.onFocusChanged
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
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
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

@Stable
internal class RemoteDesktopViewportState {
    var zoomScale by mutableFloatStateOf(1f)
    var panOffsetX by mutableFloatStateOf(0f)
    var panOffsetY by mutableFloatStateOf(0f)
    var cursorNormX by mutableFloatStateOf(0.5f)
    var cursorNormY by mutableFloatStateOf(0.5f)

    val panOffset: Offset
        get() = Offset(panOffsetX, panOffsetY)

    fun setPan(offset: Offset) {
        if (panOffsetX != offset.x) panOffsetX = offset.x
        if (panOffsetY != offset.y) panOffsetY = offset.y
    }

    fun reset() {
        zoomScale = 1f
        panOffsetX = 0f
        panOffsetY = 0f
    }

    val isZoomed: Boolean
        get() = zoomScale > 1.03f

    val isTransformed: Boolean
        get() = zoomScale > 1.03f || (panOffsetX * panOffsetX + panOffsetY * panOffsetY) > 16f

    val displayZoomScale: Float
        get() = if (isZoomed) ((zoomScale * 10f).toInt() / 10f) else 1f
}

@Composable
private fun RemoteDesktopChromeHost(
    viewport: RemoteDesktopViewportState,
    isDrawerOpen: Boolean,
    onDrawerOpenChange: (Boolean) -> Unit,
    colors: PebbleStageChromeColors,
    edgeSide: PebbleStageEdgeSide,
    statusTone: PebbleStageStatusTone,
    compactTopPill: PebbleStageCompactTopPillConfig,
    isKeyboardOpen: Boolean,
    onEdgeSideChange: (PebbleStageEdgeSide) -> Unit,
    onLongPressPill: () -> Unit,
    healthProvider: () -> PebbleDesktopHealthMetrics,
    onLowerQuality: () -> Unit,
    onRefreshStream: () -> Unit,
    drawerContent: @Composable androidx.compose.foundation.layout.ColumnScope.(Boolean) -> Unit,
) {
    // Scope viewport derivedStateOf reads to this thin chrome host so continuous pan/zoom/cursor
    // motion never recomposes RemoteDesktopScreen or the HardwareDesktopSurface tree.
    val isViewportTransformed by remember(viewport) { derivedStateOf { viewport.isTransformed } }
    val displayZoomScale by remember(viewport) { derivedStateOf { viewport.displayZoomScale } }

    PebbleStageChromeLayout(
        isZoomed = isViewportTransformed,
        zoomScale = displayZoomScale,
        onResetZoom = { viewport.reset() },
        isDrawerOpen = isDrawerOpen,
        onDrawerOpenChange = onDrawerOpenChange,
        colors = colors,
        edgeSide = edgeSide,
        statusTone = statusTone,
        compactTopPill = compactTopPill,
        isKeyboardOpen = isKeyboardOpen,
        onEdgeSideChange = onEdgeSideChange,
        onLongPressPill = onLongPressPill,
        healthProvider = healthProvider,
        onLowerQuality = onLowerQuality,
        onRefreshStream = onRefreshStream,
        drawerContent = drawerContent,
    )
}

@Composable
fun RemoteDesktopScreen(
    state: RemoteAppState,
    onExitSession: (() -> Unit)? = null,
    onOpenDiagnostics: (() -> Unit)? = null,
) {
    val p = LocalPalette.current
    val reducedMotion = rememberPebbleReducedMotion()
    val haptic = LocalHapticFeedback.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val configuration = LocalConfiguration.current
    val density = LocalDensity.current
    val imeBottomPx = WindowInsets.ime.getBottom(density)
    val imeVisible = imeBottomPx > 0
    val isWindowFocused = LocalWindowInfo.current.isWindowFocused
    val lifecycleOwner = LocalLifecycleOwner.current
    val gestureScope = rememberCoroutineScope()
    var containerSize by remember { mutableStateOf(IntSize.Zero) }
    var showKeyboardBar by remember { mutableStateOf(false) }
    var pcMode by remember { mutableStateOf(false) }
    var hiddenImeFocused by remember { mutableStateOf(false) }
    var wasImeVisibleForDesktop by remember { mutableStateOf(false) }
    val hiddenImeFocusRequester = remember { FocusRequester() }
    var modCmd by remember { mutableIntStateOf(0) }
    var modCtrl by remember { mutableIntStateOf(0) }
    var modAlt by remember { mutableIntStateOf(0) }
    var modShift by remember { mutableIntStateOf(0) }
    var isDrawerOpen by remember { mutableStateOf(false) }
    var edgeSide by remember { mutableStateOf(PebbleStageEdgeSide.END) }
    var isExiting by remember { mutableStateOf(false) }

    val isKeyboardBarVisiblyShown = shouldShowSoftKeyboardAccessoryBar(
        isReadOnly = state.isReadOnly,
        isWindowFocused = isWindowFocused,
        isImeVisible = imeVisible,
        isInputOwned = showKeyboardBar || hiddenImeFocused,
        isVirtualPcKeyboardMode = pcMode && showKeyboardBar,
    )

    fun dismissKeyboardState(resetMode: Boolean = true) {
        showKeyboardBar = false
        hiddenImeFocused = false
        wasImeVisibleForDesktop = false
        if (resetMode) pcMode = false
        modCmd = 0
        modCtrl = 0
        modAlt = 0
        modShift = 0
        keyboardController?.hide()
    }

    LaunchedEffect(showKeyboardBar, pcMode, imeVisible, isWindowFocused, state.isReadOnly) {
        when {
            !showKeyboardBar || state.isReadOnly -> {
                wasImeVisibleForDesktop = false
                if (state.isReadOnly && showKeyboardBar) {
                    dismissKeyboardState(resetMode = true)
                }
            }
            !isWindowFocused -> dismissKeyboardState(resetMode = true)
            pcMode -> {
                wasImeVisibleForDesktop = false
                keyboardController?.hide()
            }
            imeVisible -> wasImeVisibleForDesktop = true
            shouldAutoDismissImeKeyboardRequest(
                isRequested = showKeyboardBar,
                isVirtualPcKeyboardMode = pcMode,
                wasImeVisible = wasImeVisibleForDesktop,
                isImeVisible = imeVisible,
            ) -> dismissKeyboardState(resetMode = false)
        }
    }

    LaunchedEffect(showKeyboardBar, pcMode, state.isReadOnly) {
        if (showKeyboardBar && !pcMode && !state.isReadOnly) {
            runCatching { hiddenImeFocusRequester.requestFocus() }
            keyboardController?.show()
            val hasHardwareKeyboard =
                configuration.keyboard != Configuration.KEYBOARD_NOKEYS &&
                    configuration.hardKeyboardHidden == Configuration.HARDKEYBOARDHIDDEN_NO
            if (hasHardwareKeyboard) {
                delay(450L)
                if (showKeyboardBar && !pcMode && !imeVisible) {
                    dismissKeyboardState(resetMode = false)
                }
            }
        } else {
            keyboardController?.hide()
        }
    }

    DisposableEffect(lifecycleOwner) {
        val obs = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_PAUSE || event == Lifecycle.Event.ON_STOP) {
                dismissKeyboardState(resetMode = true)
            }
        }
        lifecycleOwner.lifecycle.addObserver(obs)
        onDispose { lifecycleOwner.lifecycle.removeObserver(obs) }
    }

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
            RemoteDesktopBackAction.DISMISS_KEYBOARD -> dismissKeyboardState(resetMode = true)
            RemoteDesktopBackAction.CLOSE_DRAWER -> isDrawerOpen = false
            else -> Unit
        }
    }

    val handleExit: (() -> Unit)? = remember(onExitSession) {
        onExitSession?.let { exit ->
            {
                if (!isExiting) {
                    isExiting = true
                    dismissKeyboardState(resetMode = true)
                    isDrawerOpen = false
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

    // Pinch-to-zoom, pan & virtual cursor state holder (primitive mutableFloatStateOf fields;
    // reads are deferred to graphicsLayer / Canvas draw phase / RemoteDesktopChromeHost).
    val densityValue = LocalDensity.current.density
    val viewport = remember { RemoteDesktopViewportState() }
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
            bottomInsetPx = if (isKeyboardBarVisiblyShown) {
                if (!pcMode && imeBottomPx > 0) imeBottomPx.toFloat() else containerSize.height * 0.38f
            } else {
                0f
            },
        )

    LaunchedEffect(isKeyboardBarVisiblyShown, imeBottomPx, containerSize, state.frameWidth, state.frameHeight) {
        val currentPan = viewport.panOffset
        val clamped = clampPan(currentPan, viewport.zoomScale)
        if (clamped != currentPan) {
            viewport.setPan(clamped)
        }
    }

    fun mapScreenOffsetToNormalized(screenOffset: Offset): Pair<Double, Double>? =
        RemoteDesktopZoomMath.screenOffsetToNormalized(
            screenOffset = screenOffset,
            zoomScale = viewport.zoomScale,
            panOffset = viewport.panOffset,
            containerWidth = containerSize.width.toFloat(),
            containerHeight = containerSize.height.toFloat(),
            frameWidth = state.frameWidth.toFloat(),
            frameHeight = state.frameHeight.toFloat(),
        )

    fun normalizedToScreenOffset(nx: Float, ny: Float): Offset =
        RemoteDesktopZoomMath.normalizedToScreenOffset(
            nx = nx,
            ny = ny,
            zoomScale = viewport.zoomScale,
            panOffset = viewport.panOffset,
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
                        var maxPointersInGesture = 1
                        var threeFingerMoved = false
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

                        var pendingScrollDx = 0.0
                        var pendingScrollDy = 0.0
                        var pendingScrollTarget: Pair<Double, Double> = 0.5 to 0.5
                        var lastScrollSentMs = 0L
                        var touchScrollActive = false
                        fun flushPendingScroll(force: Boolean = false, terminalPhase: String? = null) {
                            val hasDelta = pendingScrollDx != 0.0 || pendingScrollDy != 0.0
                            if (!hasDelta && !(terminalPhase != null && touchScrollActive)) return
                            val nowMs = System.currentTimeMillis()
                            if (!force && terminalPhase == null && nowMs - lastScrollSentMs < 8L) return
                            val phase = when {
                                terminalPhase != null -> terminalPhase
                                !touchScrollActive -> "began"
                                else -> "changed"
                            }
                            if (terminalPhase != null) {
                                touchScrollActive = false
                            } else {
                                touchScrollActive = true
                            }
                            state.client.sendScroll(
                                nx = pendingScrollTarget.first,
                                ny = pendingScrollTarget.second,
                                deltaX = pendingScrollDx,
                                deltaY = pendingScrollDy,
                                scrollUnit = "pixel",
                                phase = phase,
                            )
                            pendingScrollDx = 0.0
                            pendingScrollDy = 0.0
                            lastScrollSentMs = nowMs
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
                                maxPointersInGesture = maxOf(maxPointersInGesture, pressedCount)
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

                                if (pressedCount >= 3) {
                                    if (hypot(panChange.x.toDouble(), panChange.y.toDouble()) > slopPx * 0.6) {
                                        threeFingerMoved = true
                                    }
                                    for (i in changes.indices) {
                                        val c = changes[i]
                                        if (c.positionChanged()) c.consume()
                                    }
                                    continue
                                }

                                if (abs(zoomChange - 1f) > 0.015f) {
                                    pinchActive = true
                                }
                                if (pinchActive) {
                                    val prevScale = viewport.zoomScale
                                    val nextScale = RemoteDesktopZoomMath.clampScale(prevScale * zoomChange)
                                    val ratio = nextScale / prevScale.coerceAtLeast(0.001f)
                                    val centerX = containerSize.width / 2f
                                    val centerY = containerSize.height / 2f
                                    val curPanX = viewport.panOffsetX
                                    val curPanY = viewport.panOffsetY
                                    val relX = centroid.x - centerX - curPanX
                                    val relY = centroid.y - centerY - curPanY
                                    val anchoredPan = Offset(
                                        x = curPanX + panChange.x - relX * (ratio - 1f),
                                        y = curPanY + panChange.y - relY * (ratio - 1f),
                                    )
                                    viewport.zoomScale = nextScale
                                    viewport.setPan(clampPan(anchoredPan, nextScale))
                                } else if (panChange != Offset.Zero && !state.isReadOnly) {
                                    // Two-finger scroll works at ANY zoom level (coalesced on an 8ms window)
                                    val scrollTarget = if (state.touchMode == TouchInputMode.Trackpad) {
                                        viewport.cursorNormX.toDouble() to viewport.cursorNormY.toDouble()
                                    } else {
                                        mapScreenOffsetToNormalized(centroid) ?: (0.5 to 0.5)
                                    }
                                    pendingScrollTarget = scrollTarget
                                    pendingScrollDx += panChange.x * 0.35
                                    pendingScrollDy += panChange.y * 0.35
                                    flushPendingScroll(force = false)
                                }
                                for (i in changes.indices) {
                                    val c = changes[i]
                                    if (c.positionChanged()) c.consume()
                                }
                                continue
                            }

                            flushPendingScroll(force = true, terminalPhase = "ended")

                            if (pressedCount == 0) {
                                if (maxPointersInGesture == 3 && !threeFingerMoved) {
                                    haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                                    isDrawerOpen = !isDrawerOpen
                                    break
                                }
                                // Snap scale near 1.0x while preserving free-pan offset clamped for 1.0x
                                if (viewport.zoomScale <= 1.03f && viewport.zoomScale != 1f) {
                                    viewport.zoomScale = 1f
                                    viewport.setPan(clampPan(viewport.panOffset, 1f))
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
                                            viewport.cursorNormX.toDouble() to viewport.cursorNormY.toDouble()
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

                                // View-only mode: single-finger free-pans viewport at 1.0x and zoomed
                                if (state.isReadOnly) {
                                    val delta = pos - lastSinglePos
                                    lastSinglePos = pos
                                    if (delta != Offset.Zero) {
                                        isPanningViewport = true
                                        viewport.setPan(clampPan(viewport.panOffset + delta, viewport.zoomScale))
                                        change.consume()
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
                                                val nx = viewport.cursorNormX.toDouble()
                                                val ny = viewport.cursorNormY.toDouble()
                                                lastDragNorm = nx to ny
                                                state.client.sendMouseDown(nx, ny, button = "left")
                                            }
                                        }
                                        val (nextX, nextY) = RemoteDesktopZoomMath.stepTrackpadCursor(
                                            cursorNormX = viewport.cursorNormX,
                                            cursorNormY = viewport.cursorNormY,
                                            deltaPxX = delta.x,
                                            deltaPxY = delta.y,
                                            dtSeconds = dtSec,
                                            density = densityValue,
                                            sensitivity = state.trackpadSensitivity,
                                            zoomScale = viewport.zoomScale,
                                            containerWidth = containerSize.width.toFloat(),
                                            containerHeight = containerSize.height.toFloat(),
                                            frameWidth = state.frameWidth.toFloat(),
                                            frameHeight = state.frameHeight.toFloat(),
                                        )
                                        viewport.cursorNormX = nextX
                                        viewport.cursorNormY = nextY
                                        if (viewport.zoomScale > 1.03f) {
                                            viewport.setPan(
                                                RemoteDesktopZoomMath.ensuringVisible(
                                                    nx = viewport.cursorNormX,
                                                    ny = viewport.cursorNormY,
                                                    zoomScale = viewport.zoomScale,
                                                    panOffset = viewport.panOffset,
                                                    containerWidth = containerSize.width.toFloat(),
                                                    containerHeight = containerSize.height.toFloat(),
                                                    frameWidth = state.frameWidth.toFloat(),
                                                    frameHeight = state.frameHeight.toFloat(),
                                                ),
                                            )
                                        }
                                        val nx = viewport.cursorNormX.toDouble()
                                        val ny = viewport.cursorNormY.toDouble()
                                        if (isRemoteMouseDragging) lastDragNorm = nx to ny
                                        state.client.sendMouseMove(
                                            nx,
                                            ny,
                                            buttons = if (isRemoteMouseDragging) 1 else 0,
                                        )
                                        change.consume()
                                    } else {
                                        // Direct Touch mode (free-pan parity):
                                        // Regular single-finger drags PAN the viewport at 1.0x and zoomed;
                                        // drag-armed (tap-and-a-half) or long-press performs remote mouse drag.
                                        if (!isRemoteMouseDragging && !isPanningViewport) {
                                            if (!dragArmedOnDown && !longPressArmed) {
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
                                            viewport.setPan(clampPan(viewport.panOffset + delta, viewport.zoomScale))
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
                        val scale = viewport.zoomScale * revealScale
                        alpha = revealAlpha
                        scaleX = scale
                        scaleY = scale
                        translationX = viewport.panOffsetX
                        translationY = viewport.panOffsetY
                    },
            )

            // Virtual cursor reticle in Trackpad mode (reads cursor/zoom in draw phase — zero recomposition)
            TrackpadCursorOverlay(
                state = state,
                cursorScreenProvider = { normalizedToScreenOffset(viewport.cursorNormX, viewport.cursorNormY) },
            )

            AnimatedVisibility(
                visible = shouldShowRemoteDesktopEmptyOverlay(
                    hasRenderedFrame = state.hasRenderedFrame,
                    isExiting = isExiting,
                ),
                enter = fadeIn(PebbleMotion.viewTween(reducedMotion)),
                exit = fadeOut(PebbleMotion.fastTween(reducedMotion)),
            ) {
                StreamEmptyOverlay(state = state, onExitSession = handleExit)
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
                            colors = ButtonDefaults.buttonColors(containerColor = p.brand, contentColor = p.eye),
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

            // Compact Guest-only status pill (shown only during temporary assistance sessions)
            val activeGuestSession = state.guestSession
            AnimatedVisibility(
                visible = state.isGuestViewerSession && state.hasRenderedFrame,
                enter = fadeIn(PebbleMotion.fastTween(reducedMotion)),
                exit = fadeOut(PebbleMotion.fastTween(reducedMotion)),
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .statusBarsPadding()
                    .padding(top = if (state.isReadOnly) 112.dp else 14.dp, start = 16.dp, end = 16.dp),
            ) {
                val isPreempted = activeGuestSession?.ownerPriorityPreempted == true
                val isPaused = activeGuestSession?.pausedInput == true
                val statusText = when {
                    isPreempted -> PebbleI18n.t("GUEST_CONTROL_PREEMPTED", "Remote control suspended while owner uses this computer.")
                    isPaused -> PebbleI18n.t("GUEST_HOST_PAUSED", "Remote control is paused by the owner.")
                    state.isReadOnly -> PebbleI18n.t("desktop_view_only_mode", "View-only mode")
                    else -> PebbleI18n.t("guest_control_bar_title", "Assistance Active")
                }
                val dotColor = if (isPreempted || isPaused) p.busy else p.brand
                Surface(
                    shape = RoundedCornerShape(999.dp),
                    color = p.card.copy(alpha = 0.92f),
                    shadowElevation = 4.dp,
                ) {
                    Row(
                        modifier = Modifier
                            .border(0.75.dp, p.s2, RoundedCornerShape(999.dp))
                            .padding(horizontal = 12.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Box(
                            modifier = Modifier
                                .size(7.dp)
                                .clip(CircleShape)
                                .background(dotColor),
                        )
                        Text(
                            text = statusText,
                            color = p.text,
                            style = MaterialTheme.typography.labelSmall,
                            fontWeight = FontWeight.Medium,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }
        }

        val m3Colors = MaterialTheme.colorScheme
        val chromeColors = remember(p, m3Colors) {
            PebbleStageChromeColors(
                surface = m3Colors.surfaceContainerLow,
                border = m3Colors.outlineVariant,
                ink = m3Colors.onSurface,
                accent = p.brand,
                warn = p.busy,
                danger = m3Colors.error,
            )
        }

        val statusTone = when {
            state.streamStatus == StreamStatus.Error || state.streamStatus == StreamStatus.PermissionDenied -> PebbleStageStatusTone.OFFLINE
            state.streamStatus == StreamStatus.Connecting -> PebbleStageStatusTone.CONNECTING
            state.isReadOnly -> PebbleStageStatusTone.ALERT
            else -> PebbleStageStatusTone.CONNECTED
        }

        var showInlineDiagnostics by remember { mutableStateOf(false) }
        var exitConfirmArmed by remember { mutableStateOf(false) }
        LaunchedEffect(exitConfirmArmed) {
            if (exitConfirmArmed) {
                kotlinx.coroutines.delay(3_000L)
                exitConfirmArmed = false
            }
        }
        LaunchedEffect(isDrawerOpen) {
            if (!isDrawerOpen) {
                exitConfirmArmed = false
            }
        }

        RemoteDesktopChromeHost(
            viewport = viewport,
            isDrawerOpen = isDrawerOpen,
            onDrawerOpenChange = { isDrawerOpen = it },
            colors = chromeColors,
            edgeSide = edgeSide,
            statusTone = statusTone,
            compactTopPill = com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageCompactTopPillConfig(
                fpsText = resolveCompactTopPillFpsText(
                    isConnected = state.streamStatus == StreamStatus.Connected,
                    measuredFps = state.telemetry.measuredFps,
                ),
                isKeyboardActive = isKeyboardBarVisiblyShown,
                onBack = {
                    if (handleExit != null) {
                        handleExit()
                    } else {
                        state.exitDesktopSession()
                    }
                },
                onToggleKeyboard = {
                    if (isKeyboardBarVisiblyShown || showKeyboardBar) {
                        dismissKeyboardState(resetMode = true)
                    } else if (!state.isReadOnly) {
                        pcMode = false
                        showKeyboardBar = true
                    }
                },
                onOpenMenu = { isDrawerOpen = !isDrawerOpen },
            ),
            isKeyboardOpen = isKeyboardBarVisiblyShown,
            onEdgeSideChange = { edgeSide = it },
            onLongPressPill = {
                if (!state.isReadOnly) {
                    pcMode = false
                    showKeyboardBar = true
                }
            },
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
            onLowerQuality = { state.selectCodec("jpeg") },
            onRefreshStream = { state.connectStream() },
            drawerContent = { _ ->
                // L1 Header: clickable telemetry pill (toggles inline diagnostics) + Refresh + Close
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Box(modifier = Modifier.weight(1f)) {
                        DesktopStatusPill(
                            state = state,
                            chromeColors = chromeColors,
                            onOpenDiagnostics = { showInlineDiagnostics = !showInlineDiagnostics },
                        )
                    }
                    IconButton(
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

                // Inline collapsible read-only stream diagnostics (0 separate modal sheets)
                if (showInlineDiagnostics) {
                    InlineStreamDiagnostics(telemetry = state.telemetry)
                }

                // L2 Core 4 Action Tiles (2x2)
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    PebbleStageDrawerTile(
                        title = "Keyboard",
                        active = isKeyboardBarVisiblyShown,
                        colors = chromeColors,
                        modifier = Modifier.weight(1f),
                        onClick = {
                            if (isKeyboardBarVisiblyShown || showKeyboardBar) {
                                dismissKeyboardState(resetMode = true)
                            } else if (!state.isReadOnly) {
                                pcMode = false
                                showKeyboardBar = true
                                isDrawerOpen = false
                            }
                        },
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.Keyboard,
                            contentDescription = "Toggle Keyboard",
                            tint = if (isKeyboardBarVisiblyShown) p.brand else p.text,
                            size = 18.dp,
                        )
                    }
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

                // Remote Spaces & Mission Control one-shot triggers (macOS/desktop host workspaces)
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    val spaceActions = listOf(
                        "space_left" to PebbleI18n.t("desktop_space_left", "Previous Space"),
                        "mission_control" to PebbleI18n.t("desktop_mission_control", "Mission Control"),
                        "space_right" to PebbleI18n.t("desktop_space_right", "Next Space"),
                    )
                    spaceActions.forEach { (gesture, label) ->
                        OutlinedButton(
                            onClick = {
                                state.sendRemoteSystemAction(gesture)
                                if (gesture == "mission_control") {
                                    isDrawerOpen = false
                                }
                            },
                            enabled = !state.isReadOnly,
                            shape = RoundedCornerShape(12.dp),
                            contentPadding = PaddingValues(horizontal = 8.dp, vertical = 10.dp),
                            modifier = Modifier
                                .weight(1f)
                                .heightIn(min = 48.dp),
                        ) {
                            Text(
                                text = label,
                                style = MaterialTheme.typography.labelMedium,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }

                // L3 Inline Segmented Controls (0 submenus)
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

                // Inline Display segmented selector (only when >1 display)
                if (state.displays.size > 1) {
                    SingleChoiceSegmentedButtonRow(
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        state.displays.forEachIndexed { idx, d ->
                            val active = d.id == state.selectedDisplayId
                            SegmentedButton(
                                selected = active,
                                onClick = { state.selectDisplay(d.id) },
                                shape = SegmentedButtonDefaults.itemShape(idx, state.displays.size),
                                icon = {},
                                label = {
                                    Text(
                                        text = "${idx + 1}",
                                        style = MaterialTheme.typography.labelMedium,
                                        fontWeight = FontWeight.SemiBold,
                                        maxLines = 1,
                                    )
                                },
                            )
                        }
                    }
                }

                // L4 Native M3 Switches (Curtain, View-Only) + Native Destructive Exit Button
                Surface(
                    shape = RoundedCornerShape(16.dp),
                    color = MaterialTheme.colorScheme.surfaceContainer,
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(modifier = Modifier.fillMaxWidth()) {
                        ListItem(
                            headlineContent = {
                                Text(
                                    text = "Privacy Curtain",
                                    style = MaterialTheme.typography.bodyMedium,
                                    fontWeight = FontWeight.Medium,
                                )
                            },
                            trailingContent = {
                                Switch(
                                    checked = state.sessionCurtainEnabled,
                                    onCheckedChange = { state.toggleSessionCurtain() },
                                )
                            },
                            colors = ListItemDefaults.colors(containerColor = Color.Transparent),
                        )
                        HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                        ListItem(
                            headlineContent = {
                                Text(
                                    text = "View-Only Mode",
                                    style = MaterialTheme.typography.bodyMedium,
                                    fontWeight = FontWeight.Medium,
                                )
                            },
                            trailingContent = {
                                Switch(
                                    checked = state.isReadOnly,
                                    onCheckedChange = { state.toggleReadOnly() },
                                )
                            },
                            colors = ListItemDefaults.colors(containerColor = Color.Transparent),
                        )
                    }
                }

                if (handleExit != null) {
                    Button(
                        onClick = {
                            if (exitConfirmArmed) {
                                exitConfirmArmed = false
                                isDrawerOpen = false
                                handleExit()
                            } else {
                                exitConfirmArmed = true
                            }
                        },
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(min = 48.dp),
                        shape = RoundedCornerShape(14.dp),
                        colors = ButtonDefaults.buttonColors(
                            containerColor = if (exitConfirmArmed) {
                                MaterialTheme.colorScheme.error
                            } else {
                                MaterialTheme.colorScheme.errorContainer
                            },
                            contentColor = if (exitConfirmArmed) {
                                MaterialTheme.colorScheme.onError
                            } else {
                                MaterialTheme.colorScheme.onErrorContainer
                            },
                        ),
                    ) {
                        Text(
                            text = if (exitConfirmArmed) "Tap again to exit session" else "Exit Session",
                            style = MaterialTheme.typography.labelLarge,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                        )
                    }
                }
            },
        )

        // Always-mounted zero-footprint IME bridge while IME typing is requested so requesting
        // focus summons the system soft keyboard; visual accessory bar below strictly follows IME.
        if (showKeyboardBar && !pcMode && !state.isReadOnly) {
            val sentinel = "\u200B"
            var hiddenField by remember {
                mutableStateOf(TextFieldValue(text = sentinel, selection = TextRange(sentinel.length)))
            }
            fun consumeStickyModsForBridge() {
                if (modCmd == 1) modCmd = 0
                if (modCtrl == 1) modCtrl = 0
                if (modAlt == 1) modAlt = 0
                if (modShift == 1) modShift = 0
            }
            fun sendBridgeKey(key: String) {
                if (state.isReadOnly) return
                state.client.sendKey(key, modShift > 0, modCtrl > 0, modAlt > 0, modCmd > 0)
                consumeStickyModsForBridge()
            }
            fun forwardBridgeText(committed: String) {
                if (state.isReadOnly || committed.isEmpty()) return
                val hasSticky = modCmd > 0 || modCtrl > 0 || modAlt > 0 || modShift > 0
                if (hasSticky) {
                    if (committed.length == 1 && committed[0].code in 0x20..0x7E) {
                        val ch = committed[0]
                        val keyName = when (ch) {
                            '\n', '\r' -> "Enter"
                            '\t' -> "Tab"
                            ' ' -> " "
                            else -> ch.toString()
                        }
                        state.client.sendKey(keyName, modShift > 0, modCtrl > 0, modAlt > 0, modCmd > 0)
                        consumeStickyModsForBridge()
                        return
                    }
                    consumeStickyModsForBridge()
                }
                val chunk = StringBuilder()
                fun flushChunk() {
                    if (chunk.isNotEmpty()) {
                        state.client.sendTypeText(chunk.toString())
                        chunk.setLength(0)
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
            BasicTextField(
                value = hiddenField,
                onValueChange = { next ->
                    val raw = next.text
                    if (!raw.startsWith(sentinel)) {
                        sendBridgeKey("Backspace")
                        hiddenField = TextFieldValue(text = sentinel, selection = TextRange(sentinel.length))
                        return@BasicTextField
                    }
                    if (next.composition != null) {
                        hiddenField = next
                        return@BasicTextField
                    }
                    val committed = raw.removePrefix(sentinel)
                    if (committed.isNotEmpty()) {
                        forwardBridgeText(committed)
                    }
                    hiddenField = TextFieldValue(text = sentinel, selection = TextRange(sentinel.length))
                },
                singleLine = false,
                textStyle = MaterialTheme.typography.labelSmall.copy(color = Color.Transparent),
                cursorBrush = SolidColor(Color.Transparent),
                keyboardOptions = KeyboardOptions(
                    autoCorrectEnabled = false,
                    imeAction = ImeAction.Default,
                ),
                keyboardActions = KeyboardActions(
                    onDone = { sendBridgeKey("Enter") },
                    onSend = { sendBridgeKey("Enter") },
                    onGo = { sendBridgeKey("Enter") },
                    onSearch = { sendBridgeKey("Enter") },
                ),
                modifier = Modifier
                    .align(Alignment.BottomStart)
                    .size(1.dp)
                    .alpha(0f)
                    .focusRequester(hiddenImeFocusRequester)
                    .onFocusChanged { focusState ->
                        val wasFocused = hiddenImeFocused
                        hiddenImeFocused = focusState.isFocused
                        if (wasFocused && !focusState.isFocused && !imeVisible && !pcMode && showKeyboardBar) {
                            dismissKeyboardState(resetMode = false)
                        }
                    }
                    .onPreviewKeyEvent { ev ->
                        if (ev.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                        val mapped = resolveDirectImePreviewKey(
                            key = ev.key,
                            hasComposition = hiddenField.composition != null,
                            textEqualsSentinel = hiddenField.text == sentinel,
                        )
                        if (mapped != null) {
                            sendBridgeKey(mapped)
                            true
                        } else {
                            false
                        }
                    },
            )
        }

        // Floating Direct-Input Soft Keyboard Accessory Strip with imePadding()
        AnimatedVisibility(
            visible = isKeyboardBarVisiblyShown,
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
                pcMode = pcMode,
                onPcModeChange = { pcMode = it },
                modCmd = modCmd,
                modCtrl = modCtrl,
                modAlt = modAlt,
                modShift = modShift,
                onModCmdChange = { modCmd = it },
                onModCtrlChange = { modCtrl = it },
                onModAltChange = { modAlt = it },
                onModShiftChange = { modShift = it },
                onDismiss = { dismissKeyboardState(resetMode = true) },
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
private fun InlineStreamDiagnostics(
    telemetry: com.jarvislu.pebbleremotedesktop.data.DesktopTelemetryState,
) {
    val p = LocalPalette.current
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .background(p.s1)
            .border(0.75.dp, p.s2, RoundedCornerShape(10.dp))
            .padding(horizontal = 10.dp, vertical = 8.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        val bitrateKbps = telemetry.bitrateKbps
        val bitrateLabel = if (bitrateKbps >= 1000) {
            String.format(Locale.US, "%.1fM", bitrateKbps / 1000f)
        } else {
            "${bitrateKbps}k"
        }
        val rttMs = telemetry.rttMs
        val rttLabel = if (rttMs >= 0) "${rttMs}ms" else "--"
        listOf(
            "Codec" to telemetry.activeCodec.ifBlank { "Auto" },
            "FPS" to "${telemetry.measuredFps}",
            "RTT" to rttLabel,
            "Bitrate" to bitrateLabel,
        ).forEach { (k, v) ->
            Column {
                Text(
                    text = k,
                    color = p.mute,
                    style = MaterialTheme.typography.labelSmall,
                )
                Text(
                    text = v,
                    color = p.text,
                    style = MaterialTheme.typography.labelMedium,
                    fontFamily = MonoFont,
                    fontWeight = FontWeight.SemiBold,
                )
            }
        }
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
                style = MaterialTheme.typography.labelLarge,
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
                    val telemetry = state.telemetry
                    val rttPart = if (telemetry.rttMs >= 0) " · ${telemetry.rttMs}ms" else ""
                    val roPart = if (state.isReadOnly) " · RO" else ""
                    "${telemetry.activeCodec} · ${telemetry.measuredFps}fps$rttPart$roPart"
                }
                StreamStatus.Connecting -> "V2 Connecting…"
                StreamStatus.PermissionDenied -> "Screen Denied"
                StreamStatus.Error -> "Offline"
                StreamStatus.Disconnected -> "Paused"
            }
            Text(
                text = telemetryText,
                color = statusColor,
                style = MaterialTheme.typography.labelSmall,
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
    pcMode: Boolean,
    onPcModeChange: (Boolean) -> Unit,
    modCmd: Int,
    modCtrl: Int,
    modAlt: Int,
    modShift: Int,
    onModCmdChange: (Int) -> Unit,
    onModCtrlChange: (Int) -> Unit,
    onModAltChange: (Int) -> Unit,
    onModShiftChange: (Int) -> Unit,
    onDismiss: () -> Unit,
) {
    val p = LocalPalette.current
    val keyboardController = LocalSoftwareKeyboardController.current
    var pcPage by remember { mutableIntStateOf(0) }

    fun resetAllMods() {
        onModCmdChange(0)
        onModCtrlChange(0)
        onModAltChange(0)
        onModShiftChange(0)
    }

    fun consumeStickyMods() {
        if (modCmd == 1) onModCmdChange(0)
        if (modCtrl == 1) onModCtrlChange(0)
        if (modAlt == 1) onModAltChange(0)
        if (modShift == 1) onModShiftChange(0)
    }

    fun sendKeyDirect(key: String) {
        if (state.isReadOnly) return
        state.client.sendKey(key, modShift > 0, modCtrl > 0, modAlt > 0, modCmd > 0)
        consumeStickyMods()
    }

    Surface(
        shape = RoundedCornerShape(18.dp),
        color = p.card.copy(alpha = 0.96f),
        tonalElevation = 6.dp,
        border = BorderStroke(0.75.dp, p.s2),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 8.dp, vertical = 6.dp),
            verticalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            // Mode header: [IME | PC Keyboard] + Release (when active) + Dismiss
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Row(
                    modifier = Modifier
                        .clip(CircleShape)
                        .background(p.s1)
                        .padding(2.dp),
                    horizontalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .clip(CircleShape)
                            .background(if (!pcMode) p.brand else Color.Transparent)
                            .clickable { onPcModeChange(false) }
                            .padding(horizontal = 12.dp, vertical = 5.dp),
                    ) {
                        Text(
                            text = "IME",
                            color = if (!pcMode) p.eye else p.text2,
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                    Box(
                        modifier = Modifier
                            .clip(CircleShape)
                            .background(if (pcMode) p.brand else Color.Transparent)
                            .clickable { onPcModeChange(true) }
                            .padding(horizontal = 12.dp, vertical = 5.dp),
                    ) {
                        Text(
                            text = "PC Keyboard",
                            color = if (pcMode) p.eye else p.text2,
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                }
                Spacer(modifier = Modifier.weight(1f))
                if (modCmd > 0 || modCtrl > 0 || modAlt > 0 || modShift > 0) {
                    SpecialKeyChip("Rel") {
                        if (!state.isReadOnly) {
                            resetAllMods()
                            state.client.sendReleaseAll()
                        }
                    }
                }
                SpecialKeyChip("✕") {
                    keyboardController?.hide()
                    onDismiss()
                }
            }

            // Always-visible compact quick-nav bar
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                SpecialKeyChip("Esc") { sendKeyDirect("Escape") }
                SpecialKeyChip("Tab") { sendKeyDirect("Tab") }
                SpecialKeyChip("↑") { sendKeyDirect("ArrowUp") }
                SpecialKeyChip("↓") { sendKeyDirect("ArrowDown") }
                SpecialKeyChip("←") { sendKeyDirect("ArrowLeft") }
                SpecialKeyChip("→") { sendKeyDirect("ArrowRight") }
                SpecialKeyChip("Del") { sendKeyDirect("Delete") }
                SpecialKeyChip("⌘+Tab") {
                    if (!state.isReadOnly) {
                        state.client.sendKey("Tab", shift = false, ctrl = false, alt = false, meta = true)
                    }
                }
                SpecialKeyChip("Desktop") {
                    if (!state.isReadOnly) {
                        state.client.sendKey("F11", shift = false, ctrl = false, alt = false, meta = false)
                    }
                }
            }

            // Unified 4 modifiers: single tap = sticky once, double tap = locked
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(5.dp),
            ) {
                ModifierKeyChip(
                    label = "Ctrl",
                    lockState = modCtrl,
                    modifier = Modifier.weight(1f),
                    onTap = { onModCtrlChange(if (modCtrl == 0) 1 else 0) },
                    onDoubleTap = { onModCtrlChange(if (modCtrl == 2) 0 else 2) },
                )
                ModifierKeyChip(
                    label = "Shift",
                    lockState = modShift,
                    modifier = Modifier.weight(1f),
                    onTap = { onModShiftChange(if (modShift == 0) 1 else 0) },
                    onDoubleTap = { onModShiftChange(if (modShift == 2) 0 else 2) },
                )
                ModifierKeyChip(
                    label = "Alt",
                    lockState = modAlt,
                    modifier = Modifier.weight(1f),
                    onTap = { onModAltChange(if (modAlt == 0) 1 else 0) },
                    onDoubleTap = { onModAltChange(if (modAlt == 2) 0 else 2) },
                )
                ModifierKeyChip(
                    label = "⌘",
                    lockState = modCmd,
                    modifier = Modifier.weight(1f),
                    onTap = { onModCmdChange(if (modCmd == 0) 1 else 0) },
                    onDoubleTap = { onModCmdChange(if (modCmd == 2) 0 else 2) },
                )
            }

            // Tab 2: Full 2-page virtual PC/Mac keyboard
            if (pcMode) {
                if (pcPage == 0) {
                    val rows = listOf(
                        listOf("-" to "-", "=" to "=", "[" to "[", "]" to "]", "\\" to "\\", ";" to ";", "'" to "'", "," to ",", "." to ".", "/" to "/"),
                        listOf("1", "2", "3", "4", "5", "6", "7", "8", "9", "0").map { it to it },
                        listOf("Q", "W", "E", "R", "T", "Y", "U", "I", "O", "P").map { it to it.lowercase(Locale.US) },
                        listOf("A", "S", "D", "F", "G", "H", "J", "K", "L").map { it to it.lowercase(Locale.US) } + ("⌫" to "Backspace"),
                    )
                    rows.forEach { row ->
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(3.dp),
                        ) {
                            row.forEach { (label, keyName) ->
                                Box(
                                    modifier = Modifier
                                        .weight(1f)
                                        .height(34.dp)
                                        .clip(RoundedCornerShape(7.dp))
                                        .background(p.s1)
                                        .clickable { sendKeyDirect(keyName) },
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text(
                                        text = label,
                                        color = p.text,
                                        style = MaterialTheme.typography.labelMedium,
                                        fontFamily = MonoFont,
                                        fontWeight = FontWeight.Medium,
                                        maxLines = 1,
                                    )
                                }
                            }
                        }
                    }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(3.dp),
                    ) {
                        listOf("Z", "X", "C", "V", "B", "N", "M").forEach { label ->
                            Box(
                                modifier = Modifier
                                    .weight(1f)
                                    .height(34.dp)
                                    .clip(RoundedCornerShape(7.dp))
                                    .background(p.s1)
                                    .clickable { sendKeyDirect(label.lowercase(Locale.US)) },
                                contentAlignment = Alignment.Center,
                            ) {
                                Text(text = label, color = p.text, style = MaterialTheme.typography.labelMedium, fontFamily = MonoFont, maxLines = 1)
                            }
                        }
                        Box(
                            modifier = Modifier
                                .weight(2f)
                                .height(34.dp)
                                .clip(RoundedCornerShape(7.dp))
                                .background(p.s1)
                                .clickable { sendKeyDirect(" ") },
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(text = "Space", color = p.text, style = MaterialTheme.typography.labelSmall, fontFamily = MonoFont, maxLines = 1)
                        }
                        Box(
                            modifier = Modifier
                                .weight(1.5f)
                                .height(34.dp)
                                .clip(RoundedCornerShape(7.dp))
                                .background(p.brand)
                                .clickable { sendKeyDirect("Enter") },
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(text = "Enter", color = p.eye, style = MaterialTheme.typography.labelSmall, fontWeight = FontWeight.SemiBold, maxLines = 1)
                        }
                    }
                } else {
                    val fnRows = listOf(
                        (1..6).map { "F$it" to "F$it" },
                        (7..12).map { "F$it" to "F$it" },
                        listOf("Home" to "Home", "End" to "End", "PgUp" to "PageUp", "PgDn" to "PageDown", "Ins" to "Insert"),
                    )
                    fnRows.forEach { row ->
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            row.forEach { (label, keyName) ->
                                Box(
                                    modifier = Modifier
                                        .weight(1f)
                                        .height(34.dp)
                                        .clip(RoundedCornerShape(7.dp))
                                        .background(p.s1)
                                        .clickable { sendKeyDirect(keyName) },
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text(text = label, color = p.text, style = MaterialTheme.typography.labelSmall, fontFamily = MonoFont, maxLines = 1)
                                }
                            }
                        }
                    }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        listOf("⌘C" to "c", "⌘V" to "v", "⌘X" to "x", "⌘Z" to "z", "⌘A" to "a").forEach { (lbl, k) ->
                            Box(
                                modifier = Modifier
                                    .weight(1f)
                                    .height(34.dp)
                                    .clip(RoundedCornerShape(7.dp))
                                    .background(p.s1)
                                    .clickable {
                                        if (!state.isReadOnly) {
                                            state.client.sendKey(k, shift = false, ctrl = false, alt = false, meta = true)
                                        }
                                    },
                                contentAlignment = Alignment.Center,
                            ) {
                                Text(text = lbl, color = p.text, style = MaterialTheme.typography.labelSmall, fontFamily = MonoFont, maxLines = 1)
                            }
                        }
                        Box(
                            modifier = Modifier
                                .weight(1.2f)
                                .height(34.dp)
                                .clip(RoundedCornerShape(7.dp))
                                .background(p.s1)
                                .clickable {
                                    if (!state.isReadOnly) {
                                        state.client.sendKey("Delete", shift = false, ctrl = true, alt = true, meta = false)
                                        resetAllMods()
                                    }
                                },
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(text = "⌃⌥⌫", color = p.text, style = MaterialTheme.typography.labelSmall, fontFamily = MonoFont, maxLines = 1)
                        }
                    }
                }
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.Center,
                ) {
                    Box(
                        modifier = Modifier
                            .clip(CircleShape)
                            .background(if (pcPage == 0) p.brand else p.s1)
                            .clickable { pcPage = 0 }
                            .padding(horizontal = 10.dp, vertical = 3.dp),
                    ) {
                        Text("ABC", color = if (pcPage == 0) p.eye else p.text2, style = MaterialTheme.typography.labelSmall, fontWeight = FontWeight.SemiBold)
                    }
                    Spacer(modifier = Modifier.width(8.dp))
                    Box(
                        modifier = Modifier
                            .clip(CircleShape)
                            .background(if (pcPage == 1) p.brand else p.s1)
                            .clickable { pcPage = 1 }
                            .padding(horizontal = 10.dp, vertical = 3.dp),
                    ) {
                        Text("Fn · Nav", color = if (pcPage == 1) p.eye else p.text2, style = MaterialTheme.typography.labelSmall, fontWeight = FontWeight.SemiBold)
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

private fun localizedConnectStageLabel(stage: String): String? = when (stage.trim().lowercase(Locale.US)) {
    "mesh_resolving" -> PebbleI18n.t("desktop_stage_mesh_resolving", "Resolving peer…")
    "mesh_dialing" -> PebbleI18n.t("desktop_stage_mesh_dialing", "Dialing tunnel…")
    "mesh_stream_handshake" -> PebbleI18n.t("desktop_stage_mesh_handshake", "Authenticating & handshaking…")
    "mesh_fallback_datagram" -> PebbleI18n.t("desktop_stage_mesh_fallback_datagram", "Switching to datagram fallback…")
    "mesh_fallback_ws" -> PebbleI18n.t("desktop_stage_mesh_fallback_ws", "Switching to WebSocket fallback…")
    "capture_starting" -> PebbleI18n.t("desktop_stage_capture_starting", "Starting remote capture…")
    "first_frame_proxied" -> PebbleI18n.t("desktop_stage_first_frame_proxied", "Waiting for first frame…")
    "stall_warning" -> PebbleI18n.t("desktop_stage_stall_warning", "Connection is taking longer than usual")
    else -> null
}

@Composable
private fun StreamEmptyOverlay(
    state: RemoteAppState,
    onExitSession: (() -> Unit)? = null,
) {
    val p = LocalPalette.current
    val isAwaitingFirstFrame = state.streamStatus == StreamStatus.Connecting ||
        (state.streamStatus == StreamStatus.Connected && !state.hasRenderedFrame)
    if (isAwaitingFirstFrame) {
        val hasNegotiatedCodec = state.activeCodec.isNotBlank() && !state.activeCodec.equals("auto", ignoreCase = true)
        val stageWaitingFrame = state.connectStage == "capture_starting" || state.connectStage == "first_frame_proxied"
        val waitingFirstFrame = hasNegotiatedCodec || stageWaitingFrame || state.streamStatus == StreamStatus.Connected
        val phase = PebbleConnectPhase.forSessionState(
            isStreaming = state.hasRenderedFrame,
            isWaitingFirstFrame = waitingFirstFrame,
            isReconnecting = false,
        )
        val label = localizedConnectStageLabel(state.connectStage) ?: if (phase == PebbleConnectPhase.Decoding) {
            val base = PebbleI18n.t("desktop_state_waiting_frame", "Waiting for first frame…")
            if (hasNegotiatedCodec) "$base (${state.activeCodec.uppercase(Locale.US)})" else base
        } else {
            PebbleI18n.t("desktop_state_connecting", "Connecting…")
        }
        Box(
            modifier = Modifier
                .padding(24.dp)
                .clip(PebbleDimens.cardShape)
                .background(p.stagePill)
                .border(0.75.dp, p.s2, PebbleDimens.cardShape)
                .padding(horizontal = 20.dp, vertical = 16.dp),
            contentAlignment = Alignment.Center,
        ) {
            PebbleConnectProgress(
                phase = phase,
                label = label,
                accentColor = p.brand,
                onRetry = { state.refreshAllAndConnect() },
                onCompatMode = if (state.codecPreference != "jpeg") {
                    { state.selectCodec("jpeg") }
                } else {
                    null
                },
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
                StreamStatus.PermissionDenied -> PebbleI18n.t("desktop_overlay_perm_required", "Screen Recording Required")
                StreamStatus.Error -> PebbleI18n.t("desktop_overlay_host_unreachable", "Host Unreachable")
                else -> PebbleI18n.t("desktop_overlay_ready_to_stream", "Ready to Stream")
            },
            color = p.text,
            style = MaterialTheme.typography.titleMedium,
            fontWeight = FontWeight.SemiBold,
        )
        Text(
            text = state.streamError
                ?: PebbleI18n.t("desktop_overlay_stream_from", "V2 HEVC/H.264 stream from") +
                    " ${state.hostUrl.ifBlank { PebbleI18n.t("desktop_overlay_unconfigured_host", "unconfigured host") }}",
            color = p.text2,
            style = MaterialTheme.typography.bodySmall,
        )
        Row(
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Button(
                onClick = { state.refreshAllAndConnect() },
                colors = ButtonDefaults.buttonColors(containerColor = p.brand, contentColor = p.eye),
                shape = PebbleDimens.pillShape,
                modifier = Modifier.heightIn(min = 48.dp),
            ) {
                PebbleIcon(iconRes = PebbleIcons.Refresh, contentDescription = null, tint = p.eye, size = 16.dp)
                Spacer(Modifier.width(6.dp))
                Text(PebbleI18n.t("desktop_overlay_reconnect", "Reconnect"), fontWeight = FontWeight.SemiBold)
            }
            if (onExitSession != null) {
                OutlinedButton(
                    onClick = onExitSession,
                    shape = PebbleDimens.pillShape,
                    border = BorderStroke(1.dp, p.s2),
                    modifier = Modifier.heightIn(min = 48.dp),
                ) {
                    Text(
                        text = "Back to Computers",
                        color = p.text,
                        style = MaterialTheme.typography.labelLarge,
                        fontWeight = FontWeight.Medium,
                    )
                }
            }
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

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun ModifierKeyChip(
    label: String,
    lockState: Int,
    modifier: Modifier = Modifier,
    onTap: () -> Unit,
    onDoubleTap: () -> Unit,
) {
    val p = LocalPalette.current
    val isLocked = lockState == 2
    val isSticky = lockState == 1
    Box(
        modifier = modifier
            .heightIn(min = 36.dp)
            .clip(RoundedCornerShape(8.dp))
            .background(
                when {
                    isLocked -> p.brand
                    isSticky -> p.brand.copy(alpha = 0.22f)
                    else -> p.s1
                },
            )
            .border(
                0.75.dp,
                if (lockState > 0) p.brand.copy(alpha = 0.7f) else p.s2,
                RoundedCornerShape(8.dp),
            )
            .combinedClickable(
                onClick = onTap,
                onDoubleClick = onDoubleTap,
            )
            .padding(horizontal = 8.dp, vertical = 6.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = if (isLocked) "$label 🔒" else if (isSticky) "$label •" else label,
            color = when {
                isLocked -> p.eye
                isSticky -> p.brand
                else -> p.text2
            },
            style = MaterialTheme.typography.labelMedium,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
        )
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
                style = MaterialTheme.typography.labelMedium,
                fontWeight = FontWeight.Medium,
            )
        }
    }
}
