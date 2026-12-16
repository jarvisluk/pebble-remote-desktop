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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalIsLifecycleStarted
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalPalette
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalReduceMotion
import kotlinx.coroutines.delay
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.floor
import kotlin.math.max
import kotlin.math.min
import kotlin.math.sin
import kotlin.math.sqrt

enum class PebbleMascotMood {
    Idle,
    Connected,
    Autofill,
    Locked,
    Error,
}

private fun pebbleHash(s: String): UInt {
    var h = 2166136261u
    var i = 0
    while (i < s.length) {
        val cp = s.codePointAt(i)
        h = (h xor cp.toUInt()) * 16777619u
        i += Character.charCount(cp)
    }
    return h
}

private class PebbleRandom(seed: UInt) {
    private var a = seed
    fun next(): Double {
        a += 0x6d2b79f5u
        var t = a
        t = (t xor (t shr 15)) * (t or 1u)
        t = t xor (t + (t xor (t shr 7)) * (t or 61u))
        return (t xor (t shr 14)).toDouble() / 4294967296.0
    }
}

private class PebbleParams(
    val n: Int,
    val outline: List<DoubleArray>,
    val corner: Double,
    val tilt: Double,
    val side: Double,
    val breath: Double,
    val blinkEvery: Double,
    val blinkOff: Double,
    val lookEvery: Double,
    val lookOff: Double,
    val lookSeed: UInt,
    val bob: Double,
)

private class PebbleEye(
    val x: Double,
    val y: Double,
    val width: Double,
    val height: Double,
    val rx: Double,
    val cx: Double,
    val cy: Double,
    val lean: Double,
)

private class PebbleFrame(
    val corners: List<DoubleArray>,
    val bodyRotDeg: Double,
    val eyes: List<PebbleEye>,
)

private data class PebblePressFX(val sx: Double, val sy: Double, val dy: Double, val eye: Double)
private class PebblePose(val lx: Double, val ly: Double, val bob: Double, val rot: Double, val eye: Double, val sx: Double, val sy: Double)

private fun pebbleLerp(a: Double, b: Double, t: Double) = a + (b - a) * t

private fun cornersOf(xs: DoubleArray, ys: DoubleArray, c: Double): List<DoubleArray> {
    val n = xs.size
    return List(n) { i ->
        val p = (i - 1 + n) % n
        val q = (i + 1) % n
        doubleArrayOf(
            xs[i] + (xs[p] - xs[i]) * c,
            ys[i] + (ys[p] - ys[i]) * c,
            xs[i],
            ys[i],
            xs[i] + (xs[q] - xs[i]) * c,
            ys[i] + (ys[q] - ys[i]) * c,
        )
    }
}

private fun curvePoints(xs: DoubleArray, ys: DoubleArray, c: Double): Pair<DoubleArray, DoubleArray> {
    val steps = 16
    val corners = cornersOf(xs, ys, c)
    val px = DoubleArray(corners.size * steps)
    val py = DoubleArray(corners.size * steps)
    var j = 0
    for (cr in corners) {
        for (k in 0 until steps) {
            val t = k.toDouble() / steps
            val u = 1 - t
            px[j] = u * u * cr[0] + 2 * u * t * cr[2] + t * t * cr[4]
            py[j] = u * u * cr[1] + 2 * u * t * cr[3] + t * t * cr[5]
            j++
        }
    }
    return px to py
}

private fun baseOutline(n: Int, s: DoubleArray, d: DoubleArray, rot0: Double, sx: Double, corner: Double): List<DoubleArray> {
    val xs = DoubleArray(n)
    val ys = DoubleArray(n)
    val radius = when (n) {
        4 -> 49.0
        5 -> 46.0
        else -> 45.0
    }
    for (i in 0 until n) {
        val a = rot0 + (i.toDouble() / n) * PI * 2 + d[i] * 0.45
        val r = radius * (1 + (s[i] - 1) * 0.7)
        xs[i] = cos(a) * r * sx
        ys[i] = (sin(a) * r) / sx
    }
    val (px, py) = curvePoints(xs, ys, corner)
    val w = px.max() - px.min()
    val h = py.max() - py.min()
    val limit = 1.25
    if (w > h * limit) {
        val k = (h * limit) / w
        for (i in 0 until n) xs[i] *= k
    } else if (h > w * limit) {
        val k = (w * limit) / h
        for (i in 0 until n) ys[i] *= k
    }
    val (mx, my) = curvePoints(xs, ys, corner)
    var area = 0.0
    var cx = 0.0
    var cy = 0.0
    for (i in mx.indices) {
        val j = (i + 1) % mx.size
        val cr = mx[i] * my[j] - mx[j] * my[i]
        area += cr
        cx += (mx[i] + mx[j]) * cr
        cy += (my[i] + my[j]) * cr
    }
    val mcx = cx / (3 * area)
    val mcy = cy / (3 * area)
    val k = sqrt(4223.0 / abs(area / 2))
    return List(n) { doubleArrayOf((xs[it] - mcx) * k, (ys[it] - mcy) * k) }
}

private fun buildPebbleParams(seed: String): PebbleParams {
    val r = PebbleRandom(pebbleHash(seed.ifEmpty { "pebble-v6" }))
    val q = r.next()
    val n = when {
        q < 0.6 -> 4
        q < 0.85 -> 5
        else -> 6
    }
    val s = DoubleArray(n)
    val d = DoubleArray(n)
    for (i in 0 until n) {
        s[i] = 0.86 + r.next() * 0.24
        d[i] = (r.next() - 0.5) * 0.35
        r.next()
    }
    r.next()
    val sign = if (r.next() < 0.5) -1.0 else 1.0
    val tilt = (sign * pebbleLerp(6.0, 12.0, r.next())) / 57.3
    r.next()
    val rot0 = PI / 2 - PI / n
    val sx = pebbleLerp(0.92, 1.1, r.next())
    val rawCorner = pebbleLerp(0.34, 0.45, r.next())
    val corner = when (n) {
        5 -> rawCorner + (0.5 - rawCorner) * 0.6
        6 -> 0.5
        else -> rawCorner
    }
    val outline = baseOutline(n, s, d, rot0, sx, corner)
    return PebbleParams(
        n = n,
        outline = outline,
        corner = corner,
        tilt = tilt,
        side = -sign,
        breath = 0.5 + r.next() * 0.4,
        blinkEvery = 2.8 + r.next() * 3.5,
        blinkOff = r.next() * 10,
        lookEvery = 2.2 + r.next() * 3,
        lookOff = r.next() * 10,
        lookSeed = pebbleHash("$seed#l"),
        bob = r.next() * 6.28,
    )
}

private fun lookTarget(p: PebbleParams, i: Int): Pair<Double, Double> {
    val q = PebbleRandom(p.lookSeed xor ((i + 1).toUInt() * 2654435761u))
    val r1 = q.next()
    val r2 = q.next()
    val r3 = q.next()
    return (p.side * (3 + r1 * 6) - (if (r2 < 0.2) p.side * 8 else 0.0)) to (-2 + r3 * 4)
}

private fun moodPose(p: PebbleParams, t: Double, mood: PebbleMascotMood): PebblePose? = when (mood) {
    PebbleMascotMood.Idle -> null
    PebbleMascotMood.Connected -> {
        val w = sin(t * 2.2)
        PebblePose(
            lx = sin(t * 1.1) * 2.8,
            ly = w * 1.2 - 0.5,
            bob = w * 1.1,
            rot = sin(t * 1.3) * 2.4,
            eye = 1.0,
            sx = 1 + 0.02 * w,
            sy = 1 - 0.02 * w,
        )
    }
    PebbleMascotMood.Autofill -> {
        val b = abs(sin(t * 5.6))
        PebblePose(
            lx = sin(t * 2.6) * 4.2,
            ly = -1.8,
            bob = -b * 3.0,
            rot = sin(t * 5.6) * 4.2,
            eye = 0.85,
            sx = 1.02 - 0.04 * b,
            sy = 0.985 + 0.04 * b,
        )
    }
    PebbleMascotMood.Locked -> {
        val ph = (t / 1.9) % 1.0
        val hop = if (ph < 0.2) sin((ph / 0.2) * PI) else if (ph >= 0.24 && ph < 0.44) sin(((ph - 0.24) / 0.2) * PI) * 0.72 else 0.0
        PebblePose(
            lx = 0.0,
            ly = -1.2 - hop * 1.8,
            bob = -hop * 2.8,
            rot = sin(t * 0.9 + p.bob) * 2.0,
            eye = 1.12,
            sx = 1 - 0.035 * hop,
            sy = 1 + 0.035 * hop,
        )
    }
    PebbleMascotMood.Error -> {
        val shake = sin(t * 11.0) * 2.6
        PebblePose(
            lx = shake * 1.1,
            ly = 2.0,
            bob = 0.8,
            rot = shake * 1.8,
            eye = 0.42,
            sx = 1.04,
            sy = 0.96,
        )
    }
}

private fun computeFrame(p: PebbleParams, t: Double, mood: PebbleMascotMood, fx: PebblePressFX?): PebbleFrame {
    val pose = moodPose(p, t, mood)
    val active = mood != PebbleMascotMood.Idle
    val breathe = 1 + 0.022 * sin(t * p.breath * PI * (if (active) 2.2 else 1.0))
    val bobY = pose?.bob ?: (sin(t * 1.2 + p.bob) * 0.6)
    val scaleX = breathe * (pose?.sx ?: 1.0)
    val scaleY = breathe * (pose?.sy ?: 1.0)
    val xs = DoubleArray(p.n) { 50 + p.outline[it][0] * scaleX }
    val ys = DoubleArray(p.n) { 50 + bobY + p.outline[it][1] * scaleY }
    val bp = ((t + p.blinkOff) % p.blinkEvery) / p.blinkEvery
    val blink = if (t > 0 && bp > 0.965) max(0.12, abs(cos(((bp - 0.965) / 0.035) * PI))) else 1.0

    val lx: Double
    val ly: Double
    if (pose != null) {
        lx = pose.lx
        ly = pose.ly
    } else {
        val seg = (t + p.lookOff) / p.lookEvery
        val k = floor(seg)
        val f = seg - k
        val a = lookTarget(p, k.toInt())
        val b = lookTarget(p, k.toInt() + 1)
        val e = if (f < 0.85) 0.0 else (1 - cos(((f - 0.85) / 0.15) * PI)) / 2
        lx = pebbleLerp(a.first, b.first, e)
        ly = pebbleLerp(a.second, b.second, e)
    }

    val w = 5.0
    val eyeScale = max(0.12, blink * (fx?.eye ?: 1.0) * (pose?.eye ?: 1.0))
    val h = 9.5 * eyeScale
    val gap = 19.0
    val lean = -p.side * 14.0
    val ex = 50 + lx
    val ey = 47.0 + bobY + ly
    fun eye(cx: Double) = PebbleEye(cx - w, ey - h, w * 2, h * 2, min(w, h), cx, ey, lean)

    return PebbleFrame(
        corners = cornersOf(xs, ys, p.corner),
        bodyRotDeg = p.tilt * 57.3 + (pose?.rot ?: (sin(t * 0.6 + p.bob) * 1.5)),
        eyes = listOf(eye(ex - gap / 2), eye(ex + gap / 2)),
    )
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

private fun DrawScope.drawMascotRing(
    mood: PebbleMascotMood,
    ringColor: Color,
    t: Double,
    reduceMotion: Boolean,
) {
    if (mood == PebbleMascotMood.Idle) return
    val k = min(size.width, size.height) / 100f
    val cx = 50f * k
    val cy = 50f * k
    val baseR = 52f * k
    val stroke = Stroke(width = 5.2f * k, cap = StrokeCap.Round)

    fun strokeArc(startDeg: Float, sweepDeg: Float, alpha: Float) {
        drawArc(
            color = ringColor.copy(alpha = alpha),
            startAngle = startDeg - 90f,
            sweepAngle = sweepDeg,
            useCenter = false,
            topLeft = Offset(cx - baseR, cy - baseR),
            size = Size(baseR * 2f, baseR * 2f),
            style = stroke,
        )
    }

    when (mood) {
        PebbleMascotMood.Connected -> {
            val ph = if (reduceMotion) 0.25 else (t / 2.6) % 1.0
            drawCircle(
                color = ringColor.copy(alpha = (0.45 * (1.0 - ph * 0.6)).toFloat()),
                radius = baseR,
                center = Offset(cx, cy),
                style = Stroke(width = 4.0f * k),
            )
        }
        PebbleMascotMood.Autofill -> {
            val deg = if (reduceMotion) 0f else ((t * (360.0 / 1.25)) % 360.0).toFloat()
            strokeArc(deg, 56f, 0.92f)
            strokeArc(deg + 120f, 56f, 0.92f)
            strokeArc(deg + 240f, 56f, 0.92f)
        }
        PebbleMascotMood.Locked -> {
            val ph = if (reduceMotion) 0.12 else (t / 1.9) % 1.0
            val hop = if (ph < 0.2) sin((ph / 0.2) * PI) else if (ph >= 0.24 && ph < 0.44) sin(((ph - 0.24) / 0.2) * PI) * 0.72 else 0.0
            drawCircle(
                color = ringColor.copy(alpha = (0.38 + 0.55 * hop).toFloat()),
                radius = baseR * (1f + 0.03f * hop.toFloat()),
                center = Offset(cx, cy),
                style = stroke,
            )
        }
        PebbleMascotMood.Error -> {
            val deg = if (reduceMotion) 0f else ((t * (360.0 / 2.2)) % 360.0).toFloat()
            strokeArc(deg, 78f, 0.85f)
            strokeArc(deg + 180f, 78f, 0.85f)
        }
        PebbleMascotMood.Idle -> Unit
    }
}

@Composable
fun PebbleMascot(
    mood: PebbleMascotMood = PebbleMascotMood.Idle,
    size: Dp = 44.dp,
    modifier: Modifier = Modifier,
    seed: String = "pebble-v6",
    interactive: Boolean = true,
    showStatusDot: Boolean = false,
) {
    val p = LocalPalette.current
    val isStarted = LocalIsLifecycleStarted.current
    val reduceMotion = LocalReduceMotion.current
    val params = remember(seed) { buildPebbleParams(seed) }
    val bodyPath = remember { Path() }

    var startNanos by remember { mutableLongStateOf(0L) }
    val elapsedSec = remember { mutableDoubleStateOf(0.0) }
    var pressDown by remember { mutableStateOf(false) }
    var pressActive by remember { mutableStateOf(false) }
    var pressT0 by remember { mutableDoubleStateOf(0.0) }
    var pressT1 by remember { mutableDoubleStateOf(0.0) }

    val shouldAnimate = isStarted && (!reduceMotion || pressActive)
    LaunchedEffect(shouldAnimate, pressActive) {
        if (!shouldAnimate) {
            elapsedSec.doubleValue = 0.0
            startNanos = 0L
            return@LaunchedEffect
        }
        var lastTickNanos = 0L
        val minIntervalNs = if (pressActive) 16_000_000L else 50_000_000L
        while (true) {
            withFrameNanos { frameNanos ->
                if (startNanos == 0L) startNanos = frameNanos
                if (frameNanos - lastTickNanos >= minIntervalNs) {
                    lastTickNanos = frameNanos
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

    val bodyColor = when (mood) {
        PebbleMascotMood.Idle -> p.brand
        PebbleMascotMood.Connected -> p.brand
        PebbleMascotMood.Autofill -> p.lilacInk
        PebbleMascotMood.Locked -> p.busy
        PebbleMascotMood.Error -> p.danger
    }

    val ringColor = when (mood) {
        PebbleMascotMood.Idle -> p.brand
        PebbleMascotMood.Connected -> p.sageInk
        PebbleMascotMood.Autofill -> p.lilacInk
        PebbleMascotMood.Locked -> p.busy
        PebbleMascotMood.Error -> p.danger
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

            drawMascotRing(mood = mood, ringColor = ringColor, t = t, reduceMotion = reduceMotion || !isStarted)

            val k = min(this.size.width, this.size.height) / 100f
            val drawBodyAndEyes: DrawScope.() -> Unit = {
                val frame = computeFrame(params, t, mood, fx)
                bodyPath.setPebbleOutline(frame.corners, k)
                rotate(degrees = frame.bodyRotDeg.toFloat(), pivot = Offset(50f * k, 50f * k)) {
                    drawPath(bodyPath, color = bodyColor)
                }
                for (e in frame.eyes) {
                    rotate(degrees = e.lean.toFloat(), pivot = Offset((e.cx * k).toFloat(), (e.cy * k).toFloat())) {
                        drawRoundRect(
                            color = p.eye,
                            topLeft = Offset((e.x * k).toFloat(), (e.y * k).toFloat()),
                            size = Size((e.width * k).toFloat(), (e.height * k).toFloat()),
                            cornerRadius = CornerRadius((e.rx * k).toFloat(), (e.rx * k).toFloat()),
                        )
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
        }

        if (showStatusDot) {
            val dotSize = max(9f, size.value * 0.25f).dp
            Box(
                modifier = Modifier
                    .align(Alignment.BottomEnd)
                    .size(dotSize)
                    .background(ringColor, CircleShape)
                    .border(2.dp, p.page, CircleShape),
            )
        }
    }
}
