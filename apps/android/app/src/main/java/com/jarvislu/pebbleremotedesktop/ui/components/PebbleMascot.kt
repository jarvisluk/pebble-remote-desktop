package com.jarvislu.pebbleremotedesktop.ui.components

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableDoubleStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalIsLifecycleStarted
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalPalette
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalReduceMotion
import kotlinx.coroutines.delay
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.max
import kotlin.math.min
import kotlin.math.sin

enum class PebbleMascotMood {
    Idle,
    Connected,
    Autofill,
    Locked,
    Error,
}

enum class PebbleStageExpression {
    Awake,
    Sleepy,
    Happy,
    Surprised,
}

private data class PebblePressFX(val sx: Double, val sy: Double, val dy: Double, val eye: Double)

private object PebbleCanonicalIconSpec {
    private const val N = 4
    private const val CIRC = 49.0
    private const val ROT0 = PI / 4.0
    private const val SX = 1.02
    private const val CORNER = 0.40
    private const val ASYM = 0.35
    private val VERTS = listOf(
        0.97 to -0.04,
        1.06 to 0.05,
        0.94 to -0.03,
        1.03 to 0.04,
    )
    private const val BODY_ROT_DEG = -8.0
    private const val EYE_W = 5.0
    private const val EYE_H = 9.5
    private const val EYE_GAP = 19.0
    private const val EYE_EX = 54.5
    private const val EYE_EY = 46.0
    private const val EYE_LEAN_DEG = -14.0

    val outline: List<DoubleArray> = run {
        val raw = VERTS.mapIndexed { i, (s, d) ->
            val a = ROT0 + (i.toDouble() / N) * PI * 2.0 + d * ASYM * 0.5
            val rr = CIRC * (1.0 + (s - 1.0) * ASYM)
            doubleArrayOf(cos(a) * rr * SX, (sin(a) * rr) / SX)
        }
        val minX = raw.minOf { it[0] }
        val maxX = raw.maxOf { it[0] }
        val minY = raw.minOf { it[1] }
        val maxY = raw.maxOf { it[1] }
        val cx = (minX + maxX) / 2.0
        val cy = (minY + maxY) / 2.0
        raw.map { doubleArrayOf(it[0] - cx, it[1] - cy) }
    }

    val params: PebbleParams = PebbleParams(
        n = N,
        outline = outline,
        corner = CORNER,
        tilt = BODY_ROT_DEG / 57.3,
        side = 1.0,
        breath = 0.65,
        blinkEvery = 4.2,
        blinkOff = 0.0,
        lookEvery = 3.2,
        lookOff = 0.0,
        lookSeed = pebbleHash("prd:canonical#l"),
        bob = 0.0,
    )

    val idleFrame: PebbleFrame = run {
        val shifted = outline.map { doubleArrayOf(50.0 + it[0], 50.0 + it[1]) }
        val count = shifted.size
        val corners = List(count) { i ->
            val p = shifted[i]
            val prev = shifted[(i - 1 + count) % count]
            val next = shifted[(i + 1) % count]
            doubleArrayOf(
                p[0] + (prev[0] - p[0]) * CORNER,
                p[1] + (prev[1] - p[1]) * CORNER,
                p[0],
                p[1],
                p[0] + (next[0] - p[0]) * CORNER,
                p[1] + (next[1] - p[1]) * CORNER,
            )
        }
        val rx = min(EYE_W, EYE_H)
        val leftCx = EYE_EX - EYE_GAP / 2.0
        val rightCx = EYE_EX + EYE_GAP / 2.0
        val eyes = listOf(
            PebbleEye(leftCx - EYE_W, EYE_EY - EYE_H, EYE_W * 2, EYE_H * 2, rx, leftCx, EYE_EY, EYE_LEAN_DEG),
            PebbleEye(rightCx - EYE_W, EYE_EY - EYE_H, EYE_W * 2, EYE_H * 2, rx, rightCx, EYE_EY, EYE_LEAN_DEG),
        )
        PebbleFrame(corners = corners, bodyRotDeg = BODY_ROT_DEG, eyes = eyes)
    }
}

private object PebbleLaunchSeeds {
    val sessionToken: String = java.util.UUID.randomUUID().toString().take(8)

    fun resolve(slot: String): String = "prd:$sessionToken:$slot"
}

private fun PebbleMascotMood.toCoreMood(): String = when (this) {
    PebbleMascotMood.Idle -> ""
    PebbleMascotMood.Connected -> "reply"
    PebbleMascotMood.Autofill -> "run"
    PebbleMascotMood.Locked -> "wait"
    PebbleMascotMood.Error -> "wait"
}

private fun Path.setPebbleOutline(corners: List<DoubleArray>, k: Float) {
    reset()
    corners.forEachIndexed { i, c ->
        val ax = (c[0] * k).toFloat()
        val ay = (c[1] * k).toFloat()
        if (i == 0) moveTo(ax, ay) else lineTo(ax, ay)
        quadraticTo((c[2] * k).toFloat(), (c[3] * k).toFloat(), (c[4] * k).toFloat(), (c[5] * k).toFloat())
    }
    close()
}

private fun DrawScope.drawAlertDot(
    color: Color,
    t: Double,
    reduceMotion: Boolean,
) {
    val k = min(size.width, size.height) / 100f
    val cyc = 2.3
    val u = if (reduceMotion) 0.16 else (t % cyc) / cyc
    val pulse = when {
        u >= 0.08 && u < 0.24 -> sin(((u - 0.08) / 0.16) * PI)
        u >= 0.24 && u < 0.38 -> sin(((u - 0.24) / 0.14) * PI) * 0.72
        else -> 0.0
    }
    val r = (7.0 + pulse * 1.4).toFloat() * k
    val cx = 87f * k
    val cy = (14.0 - pulse * 1.8).toFloat() * k
    drawCircle(
        color = color.copy(alpha = (0.84 + 0.16 * pulse).toFloat()),
        radius = r,
        center = Offset(cx, cy),
    )
}

@Composable
fun PebbleMascot(
    mood: PebbleMascotMood = PebbleMascotMood.Idle,
    size: Dp = 44.dp,
    modifier: Modifier = Modifier,
    seed: String? = null,
    interactive: Boolean = true,
    showStatusDot: Boolean = false,
    bodyColorOverride: Color? = null,
    stageExpression: PebbleStageExpression? = null,
    gazeX: Double = 0.0,
    gazeY: Double = 0.0,
    ambientAlive: Boolean = false,
) {
    val p = LocalPalette.current
    val isStarted = LocalIsLifecycleStarted.current
    val reduceMotion = LocalReduceMotion.current
    val isCanonical = seed.isNullOrBlank()
    val params = remember(seed) {
        if (isCanonical) {
            PebbleCanonicalIconSpec.params
        } else {
            pebbleParams(PebbleLaunchSeeds.resolve(seed!!))
        }
    }
    val bodyPath = remember { Path() }
    val eyeArcPath = remember { Path() }

    var startNanos by remember { mutableLongStateOf(0L) }
    val elapsedSec = remember { mutableDoubleStateOf(0.0) }
    var pressDown by remember { mutableStateOf(false) }
    var pressActive by remember { mutableStateOf(false) }
    var pressT0 by remember { mutableDoubleStateOf(0.0) }
    var pressT1 by remember { mutableDoubleStateOf(0.0) }

    val coreMood = mood.toCoreMood()
    val isWorking = coreMood.isNotEmpty()
    val shouldAnimate = isStarted && ((!reduceMotion && (isWorking || ambientAlive)) || pressActive)
    val ambientMinIntervalNanos = when {
        !ambientAlive || isWorking || pressActive -> 0L
        stageExpression == PebbleStageExpression.Sleepy -> 50_000_000L // 20fps sleepy breathing
        else -> 33_333_333L // 30fps awake ambient breathing/blink
    }
    LaunchedEffect(shouldAnimate, pressActive, ambientMinIntervalNanos) {
        if (!shouldAnimate) {
            elapsedSec.doubleValue = 0.0
            startNanos = 0L
            return@LaunchedEffect
        }
        var lastEmitNanos = 0L
        while (true) {
            withFrameNanos { frameNanos ->
                if (startNanos == 0L) startNanos = frameNanos
                if (ambientMinIntervalNanos == 0L || lastEmitNanos == 0L || (frameNanos - lastEmitNanos) >= ambientMinIntervalNanos) {
                    lastEmitNanos = frameNanos
                    elapsedSec.doubleValue = (frameNanos - startNanos) / 1_000_000_000.0
                }
            }
        }
    }

    LaunchedEffect(pressDown, pressActive) {
        if (!pressDown && pressActive) {
            delay(1500)
            if (!pressDown) pressActive = false
        }
    }

    val bodyColor = bodyColorOverride ?: when (mood) {
        PebbleMascotMood.Idle -> p.mascotPrimary
        PebbleMascotMood.Connected -> p.mascotPrimary
        PebbleMascotMood.Autofill -> p.lilacInk
        PebbleMascotMood.Locked -> p.mascotLocked
        PebbleMascotMood.Error -> p.mascotError
    }

    val density = LocalDensity.current
    val sizePx = with(density) { size.toPx() }
    val cachedK = sizePx / 100f
    val cachedAuraBrush = remember(bodyColor, sizePx, bodyColorOverride != null) {
        if (bodyColorOverride != null) {
            Brush.radialGradient(
                colors = listOf(bodyColor.copy(alpha = 0.24f), Color.Transparent),
                center = Offset(50f * cachedK, 52f * cachedK),
                radius = 58f * cachedK,
            )
        } else {
            null
        }
    }
    val cachedEyeStroke = remember(sizePx) {
        Stroke(width = max(1.6f, 2.8f * cachedK), cap = StrokeCap.Round)
    }

    val statusColor = when (mood) {
        PebbleMascotMood.Idle -> p.mascotPrimary
        PebbleMascotMood.Connected -> p.sageInk
        PebbleMascotMood.Autofill -> p.lilacInk
        PebbleMascotMood.Locked -> p.busy
        PebbleMascotMood.Error -> p.danger
    }

    val alertDotColor: Color? = when (mood) {
        PebbleMascotMood.Locked -> p.busy
        PebbleMascotMood.Error -> p.danger
        else -> null
    }

    val tapModifier = if (interactive) {
        Modifier.pointerInput(Unit) {
            detectTapGestures(
                onPress = {
                    pressDown = true
                    pressT0 = elapsedSec.doubleValue
                    pressActive = true
                    tryAwaitRelease()
                    pressDown = false
                    pressT1 = elapsedSec.doubleValue
                },
            )
        }
    } else {
        Modifier
    }

    Box(modifier = modifier.size(size).then(tapModifier)) {
        Canvas(modifier = Modifier.matchParentSize()) {
            val t = elapsedSec.doubleValue
            val fx: PebblePressFX? = if (pressActive) {
                val d = if (pressDown) min(1.0, max(0.0, (t - pressT0) / 0.08)) else 0.0
                val r = if (pressDown) 0.0 else max(0.0, t - pressT1)
                if (!pressDown && r > 1.4) {
                    null
                } else {
                    val b = if (pressDown) 0.0 else exp(-5.0 * r) * sin(r * 22.0)
                    val hop = if (!pressDown && r < 0.32) sin((r / 0.32) * PI) else 0.0
                    val eye = if (pressDown) 0.0 else if (r < 0.14) r / 0.14 else 1.0
                    PebblePressFX(
                        sx = 1.0 + 0.08 * d - 0.07 * b,
                        sy = 1.0 - 0.10 * d + 0.09 * b,
                        dy = -5.0 * hop,
                        eye = eye,
                    )
                }
            } else {
                null
            }

            val k = min(this.size.width, this.size.height) / 100f
            val hasExplicitGaze = gazeX != 0.0 || gazeY != 0.0
            val gaze = when {
                fx != null -> PebbleGaze(
                    k = if (hasExplicitGaze) 1.0 else 0.0,
                    gx = gazeX,
                    gy = gazeY,
                    eye = fx.eye,
                )
                hasExplicitGaze -> PebbleGaze(k = 1.0, gx = gazeX, gy = gazeY, eye = 1.0)
                else -> PebbleGaze()
            }
            val drawBodyAndEyes: DrawScope.() -> Unit = {
                val frame = if (isCanonical && !isWorking && !ambientAlive && fx == null && t == 0.0) {
                    PebbleCanonicalIconSpec.idleFrame
                } else {
                    pebbleFrame(params, t = t, busy = isWorking, gaze = gaze, mood = coreMood)
                }
                if (cachedAuraBrush != null) {
                    drawCircle(
                        brush = cachedAuraBrush,
                        radius = 58f * k,
                        center = Offset(50f * k, 52f * k),
                    )
                }
                bodyPath.setPebbleOutline(frame.corners, k)
                rotate(degrees = frame.bodyRotDeg.toFloat(), pivot = Offset(50f * k, 50f * k)) {
                    drawPath(bodyPath, color = bodyColor)
                }
                for (e in frame.eyes) {
                    val cx = (e.cx * k).toFloat()
                    val cy = (e.cy * k).toFloat()
                    val halfW = (e.width * k * 0.56).toFloat()
                    val halfH = (e.height * k * 0.34).toFloat()
                    rotate(degrees = e.lean.toFloat(), pivot = Offset(cx, cy)) {
                        when (stageExpression) {
                            PebbleStageExpression.Sleepy -> {
                                eyeArcPath.reset()
                                eyeArcPath.moveTo(cx - halfW, cy - halfH * 0.15f)
                                eyeArcPath.quadraticTo(cx, cy + halfH * 1.15f, cx + halfW, cy - halfH * 0.15f)
                                drawPath(eyeArcPath, color = p.mascotEye, style = cachedEyeStroke)
                            }
                            PebbleStageExpression.Happy -> {
                                eyeArcPath.reset()
                                eyeArcPath.moveTo(cx - halfW, cy + halfH * 0.25f)
                                eyeArcPath.quadraticTo(cx, cy - halfH * 1.25f, cx + halfW, cy + halfH * 0.25f)
                                drawPath(eyeArcPath, color = p.mascotEye, style = cachedEyeStroke)
                            }
                            PebbleStageExpression.Surprised -> {
                                val sw = (e.width * k * 1.15).toFloat()
                                val sh = (e.height * k * 1.12).toFloat()
                                val srx = min(sw, sh) * 0.5f
                                drawRoundRect(
                                    color = p.mascotEye,
                                    topLeft = Offset(cx - sw / 2f, cy - sh / 2f),
                                    size = Size(sw, sh),
                                    cornerRadius = CornerRadius(srx, srx),
                                )
                                drawCircle(
                                    color = Color.White.copy(alpha = 0.85f),
                                    radius = max(1.1f, sw * 0.22f),
                                    center = Offset(cx - sw * 0.18f, cy - sh * 0.22f),
                                )
                            }
                            else -> {
                                drawRoundRect(
                                    color = p.mascotEye,
                                    topLeft = Offset((e.x * k).toFloat(), (e.y * k).toFloat()),
                                    size = Size((e.width * k).toFloat(), (e.height * k).toFloat()),
                                    cornerRadius = CornerRadius((e.rx * k).toFloat(), (e.rx * k).toFloat()),
                                )
                            }
                        }
                    }
                }
            }

            if (fx != null) {
                translate(left = 0f, top = (fx.dy * k).toFloat()) {
                    scale(scaleX = fx.sx.toFloat(), scaleY = fx.sy.toFloat(), pivot = Offset(50f * k, 90f * k)) {
                        drawBodyAndEyes()
                    }
                }
            } else {
                drawBodyAndEyes()
            }

            if (alertDotColor != null && !showStatusDot) {
                drawAlertDot(color = alertDotColor, t = t, reduceMotion = reduceMotion || !isStarted)
            }
        }

        if (showStatusDot) {
            val dotSize = max(9f, size.value * 0.25f).dp
            Box(
                modifier = Modifier
                    .align(Alignment.BottomEnd)
                    .size(dotSize)
                    .background(statusColor, CircleShape)
                    .border(2.dp, p.page, CircleShape),
            )
        }
    }
}
