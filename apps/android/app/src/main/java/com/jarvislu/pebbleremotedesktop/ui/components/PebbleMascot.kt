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

enum class PebbleStageProp {
    None,
    Music,
    Write,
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
    stageProp: PebbleStageProp = PebbleStageProp.None,
    facing: Double = 1.0,
    gazeX: Double = 0.0,
    gazeY: Double = 0.0,
    ambientAlive: Boolean = false,
) {
    val p = LocalPalette.current
    val isStarted = LocalIsLifecycleStarted.current
    val reduceMotion = LocalReduceMotion.current
    val isCanonical = seed.isNullOrBlank()
    val params = remember(seed) {
        if (seed.isNullOrBlank()) {
            PebbleCanonicalIconSpec.params
        } else {
            pebbleParams(seed)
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
        stageProp != PebbleStageProp.None -> 33_333_333L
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
    // Stage actors stay clean matte solid with zero background glow aura
    val cachedAuraBrush: Brush? = null
    val cachedEyeStroke = remember(sizePx) {
        Stroke(width = max(1.6f, 2.8f * cachedK), cap = StrokeCap.Round)
    }
    val cachedHeadphoneBandStroke = remember(sizePx) {
        Stroke(width = 6.5f * cachedK, cap = StrokeCap.Round)
    }
    val cachedHeadphonePadStroke = remember(sizePx) {
        Stroke(width = 3.0f * cachedK, cap = StrokeCap.Round)
    }
    val cachedWritePaperStroke = remember(sizePx) {
        Stroke(width = max(0.8f, 1.1f * cachedK))
    }
    val cachedHeadphoneGeom = remember(params.outline) {
        var minX = Double.POSITIVE_INFINITY
        var maxX = Double.NEGATIVE_INFINITY
        var minY = Double.POSITIVE_INFINITY
        for (pt in params.outline) {
            if (pt[0] < minX) minX = pt[0]
            if (pt[0] > maxX) maxX = pt[0]
            if (pt[1] < minY) minY = pt[1]
        }
        if (!minX.isFinite()) minX = -36.0
        if (!maxX.isFinite()) maxX = 36.0
        if (!minY.isFinite()) minY = -36.0
        Pair((max(kotlin.math.abs(minX), kotlin.math.abs(maxX)) + 1.5).toFloat(), (minY - 5.5).toFloat())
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
                val faceDir = facing.coerceIn(-1.0, 1.0)
                val bodyRotDeg = if (stageExpression != null) {
                    (-faceDir * kotlin.math.abs(params.tilt) * 57.2957795).toFloat()
                } else {
                    frame.bodyRotDeg.toFloat()
                }
                bodyPath.setPebbleOutline(frame.corners, k)
                rotate(degrees = bodyRotDeg, pivot = Offset(50f * k, 50f * k)) {
                    drawPath(bodyPath, color = bodyColor)
                }
                if (stageExpression != null) {
                    // Canonical PebbleCore tilted capsule eyes + bold semicircular round-capped closed pills
                    val blinkFactor = if (stageExpression == PebbleStageExpression.Awake && t > 0.0) {
                        val bp = ((t + params.blinkOff) % params.blinkEvery) / params.blinkEvery
                        if (bp > 0.968) max(0.12, kotlin.math.abs(cos(((bp - 0.968) / 0.032) * PI))) else 1.0
                    } else {
                        1.0
                    }
                    val baseOpen = when (stageExpression) {
                        PebbleStageExpression.Sleepy -> 0.15
                        PebbleStageExpression.Happy -> 0.36
                        PebbleStageExpression.Surprised -> 1.14
                        PebbleStageExpression.Awake -> 1.0
                    }
                    val open = (baseOpen * blinkFactor).coerceIn(0.15, 1.25)
                    val squashAmt = 1.0 - min(1.0, open)
                    val ew = ((10.0 + squashAmt * 6.8) * k).toFloat()
                    val eh = max(7.2f * k, (19.0 * open * k).toFloat())
                    val rx = min(ew, eh) * 0.5f
                    val halfGap = ((9.5 + squashAmt * 2.4) * k).toFloat()
                    val eyeCenterX = ((50.0 + faceDir * 4.5 + gazeX * 5.0) * k).toFloat()
                    val eyeCenterY = ((47.0 + squashAmt * 1.6 + gazeY * 4.0) * k).toFloat()
                    val eyeLeanDeg = (-faceDir * 14.0 * max(0.25, open)).toFloat()

                    for (i in 0..1) {
                        val cx = eyeCenterX + if (i == 0) -halfGap else halfGap
                        val cy = eyeCenterY
                        rotate(degrees = eyeLeanDeg, pivot = Offset(cx, cy)) {
                            drawRoundRect(
                                color = p.mascotEye,
                                topLeft = Offset(cx - ew / 2f, cy - eh / 2f),
                                size = Size(ew, eh),
                                cornerRadius = CornerRadius(rx, rx),
                            )
                        }
                    }
                } else {
                    for (e in frame.eyes) {
                        val cx = (e.cx * k).toFloat()
                        val cy = (e.cy * k).toFloat()
                        rotate(degrees = e.lean.toFloat(), pivot = Offset(cx, cy)) {
                            drawRoundRect(
                                color = p.mascotEye,
                                topLeft = Offset((e.x * k).toFloat(), (e.y * k).toFloat()),
                                size = Size((e.width * k).toFloat(), (e.height * k).toFloat()),
                                cornerRadius = CornerRadius((e.rx * k).toFloat(), (e.rx * k).toFloat()),
                            )
                        }
                    }
                }

                if (stageProp == PebbleStageProp.Music) {
                    val rxSpan = cachedHeadphoneGeom.first
                    val archTopY = cachedHeadphoneGeom.second
                    val earY = -1.5f
                    val bandColor = Color(0xFF272A33)
                    val padColor = Color(0xFF3D4252)
                    val cupColor = Color(0xFF1E2129)

                    rotate(degrees = bodyRotDeg, pivot = Offset(50f * k, 50f * k)) {
                        translate(left = 50f * k, top = 50f * k) {
                            eyeArcPath.reset()
                            eyeArcPath.moveTo(-rxSpan * k, earY * k)
                            eyeArcPath.cubicTo(
                                -rxSpan * k, (archTopY - 8f) * k,
                                rxSpan * k, (archTopY - 8f) * k,
                                rxSpan * k, earY * k,
                            )
                            drawPath(eyeArcPath, color = bandColor, style = cachedHeadphoneBandStroke)

                            eyeArcPath.reset()
                            eyeArcPath.moveTo(-rxSpan * 0.45f * k, (archTopY - 1.2f) * k)
                            eyeArcPath.quadraticTo(0f, (archTopY - 4.2f) * k, rxSpan * 0.45f * k, (archTopY - 1.2f) * k)
                            drawPath(eyeArcPath, color = padColor, style = cachedHeadphonePadStroke)

                            val cw = 11.5f * k
                            val ch = 23.0f * k
                            val earCenterY = earY * k - ch / 2f
                            for (i in 0..1) {
                                val side = if (i == 0) -1f else 1f
                                val cx = side * (rxSpan + 1.2f) * k
                                val innerX = cx - (if (side < 0f) cw * 0.35f else cw * 0.65f)
                                drawRoundRect(
                                    color = padColor,
                                    topLeft = Offset(innerX, earCenterY),
                                    size = Size(cw * 0.55f, ch),
                                    cornerRadius = CornerRadius(4.5f * k, 4.5f * k),
                                )
                                drawRoundRect(
                                    color = cupColor,
                                    topLeft = Offset(cx - cw / 2f, earCenterY),
                                    size = Size(cw, ch),
                                    cornerRadius = CornerRadius(5.5f * k, 5.5f * k),
                                )
                            }
                        }
                    }
                } else if (stageProp == PebbleStageProp.Write) {
                    val writeDir = if (faceDir >= 0.0) 1f else -1f
                    val cycle = t % 1.4
                    val scribbling = cycle < 1.05
                    val lineProgress = (cycle / 1.05).coerceIn(0.0, 1.0).toFloat()
                    val lineIdx = (t / 1.4).toInt() % 3
                    val padW = 30f * k
                    val padH = 11f * k

                    translate(left = (50f + writeDir * 52f) * k, top = 86f * k) {
                        scale(scaleX = writeDir, scaleY = 1f, pivot = Offset.Zero) {
                            drawOval(
                                color = Color.Black.copy(alpha = 0.32f),
                                topLeft = Offset(-padW * 0.58f, 1.5f * k),
                                size = Size(padW * 1.16f, 6.4f * k),
                            )
                            eyeArcPath.reset()
                            eyeArcPath.moveTo(-padW * 0.55f, padH * 0.35f)
                            eyeArcPath.lineTo(-padW * 0.35f, -padH * 0.55f)
                            eyeArcPath.lineTo(padW * 0.55f, -padH * 0.55f)
                            eyeArcPath.lineTo(padW * 0.35f, padH * 0.35f)
                            eyeArcPath.close()
                            drawPath(eyeArcPath, color = Color(0xFFE6E4DF))
                            drawPath(eyeArcPath, color = Color(0xFF94A3B8), style = cachedWritePaperStroke)

                            for (li in 0..lineIdx) {
                                val ly = (-padH * 0.32f) + li * (padH * 0.26f)
                                val lx0 = -padW * 0.28f - li * 1.4f * k
                                val frac = if (li < lineIdx) 1f else lineProgress
                                if (frac > 0.04f) {
                                    drawLine(
                                        color = Color(0xFF475569),
                                        start = Offset(lx0, ly),
                                        end = Offset(lx0 + padW * 0.58f * frac, ly),
                                        strokeWidth = max(0.9f, 1.2f * k),
                                        cap = StrokeCap.Round,
                                    )
                                }
                            }

                            val jx = if (scribbling) (sin(t * 28.0) * 1.6 * k).toFloat() else 0f
                            val jy = if (scribbling) (cos(t * 28.0) * 0.8 * k).toFloat() else -2.5f * k
                            val tipX = (-padW * 0.28f - lineIdx * 1.4f * k) + padW * 0.58f * lineProgress + jx
                            val tipY = (-padH * 0.32f) + lineIdx * (padH * 0.26f) + jy
                            val pencilDeg = ((-PI + 0.62 + (if (scribbling) sin(t * 24.0) * 0.06 else 0.0)) * 57.2957795).toFloat()
                            translate(left = tipX, top = tipY) {
                                rotate(degrees = pencilDeg, pivot = Offset.Zero) {
                                    val pLen = 26f * k
                                    val pW = 4.6f * k
                                    eyeArcPath.reset()
                                    eyeArcPath.moveTo(0f, 0f)
                                    eyeArcPath.lineTo(5.5f * k, -pW * 0.5f)
                                    eyeArcPath.lineTo(5.5f * k, pW * 0.5f)
                                    eyeArcPath.close()
                                    drawPath(eyeArcPath, color = Color(0xFF1E293B))
                                    drawRect(
                                        color = Color(0xFFE0A96D),
                                        topLeft = Offset(5.2f * k, -pW * 0.5f),
                                        size = Size(pLen - 9.5f * k, pW),
                                    )
                                    drawRect(
                                        color = Color(0xFF94A3B8),
                                        topLeft = Offset(pLen - 4.5f * k, -pW * 0.5f),
                                        size = Size(2.4f * k, pW),
                                    )
                                    drawRoundRect(
                                        color = Color(0xFFD4746A),
                                        topLeft = Offset(pLen - 2.3f * k, -pW * 0.5f),
                                        size = Size(4.2f * k, pW),
                                        cornerRadius = CornerRadius(2.0f * k, 2.0f * k),
                                    )
                                }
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
