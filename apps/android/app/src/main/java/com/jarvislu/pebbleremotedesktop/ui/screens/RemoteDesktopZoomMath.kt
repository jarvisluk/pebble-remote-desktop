package com.jarvislu.pebbleremotedesktop.ui.screens

import androidx.compose.ui.geometry.Offset
import kotlin.math.hypot
import kotlin.math.min

internal object RemoteDesktopZoomMath {
    const val MIN_SCALE = 1f
    const val MAX_SCALE = 6f
    const val DEFAULT_TRACKPAD_SENSITIVITY = 1.0f

    fun clampScale(rawScale: Float): Float = rawScale.coerceIn(MIN_SCALE, MAX_SCALE)

    /**
     * Pebble-parity velocity-accelerated, zoom-invariant trackpad cursor step.
     *
     * Screen-space invariant: at any zoomScale >= 1, a finger move of (deltaPxX, deltaPxY)
     * moves the rendered cursor by the exact same visual distance on screen because
     * deltaNorm = (deltaPx * gain) / (fittedDimPx * max(1, zoomScale)).
     *
     * Velocity curve (in dp/s):
     * - <= 80 dp/s  -> 1.0x (precision targeting)
     * - 80..400 dp/s -> linear 1.0x..1.6x
     * - >= 400 dp/s -> linear up to 2.2x cap
     */
    fun stepTrackpadCursor(
        cursorNormX: Float,
        cursorNormY: Float,
        deltaPxX: Float,
        deltaPxY: Float,
        dtSeconds: Float,
        density: Float,
        sensitivity: Float = DEFAULT_TRACKPAD_SENSITIVITY,
        zoomScale: Float = 1f,
        containerWidth: Float,
        containerHeight: Float,
        frameWidth: Float,
        frameHeight: Float,
    ): Pair<Float, Float> {
        if (containerWidth <= 0f || containerHeight <= 0f) return cursorNormX to cursorNormY
        val fw = frameWidth.takeIf { it > 0f } ?: containerWidth
        val fh = frameHeight.takeIf { it > 0f } ?: containerHeight
        val fitScale = min(containerWidth / fw, containerHeight / fh)
        val fittedW = (fw * fitScale).coerceAtLeast(1f)
        val fittedH = (fh * fitScale).coerceAtLeast(1f)

        val safeDensity = density.coerceAtLeast(0.5f)
        val dt = dtSeconds.coerceIn(0.004f, 0.05f)
        val speedDpPerSec = (hypot(deltaPxX.toDouble(), deltaPxY.toDouble()).toFloat() / safeDensity) / dt
        val accel = when {
            speedDpPerSec <= 80f -> 1.0f
            speedDpPerSec < 400f -> 1.0f + ((speedDpPerSec - 80f) / 320f) * 0.6f
            else -> min(2.2f, 1.6f + ((speedDpPerSec - 400f) / 400f) * 0.6f)
        }
        val gain = sensitivity.coerceIn(0.4f, 3.0f) * accel
        val zoomDamping = zoomScale.coerceAtLeast(1f)

        val nextX = (cursorNormX + (deltaPxX * gain) / (fittedW * zoomDamping)).coerceIn(0f, 1f)
        val nextY = (cursorNormY + (deltaPxY * gain) / (fittedH * zoomDamping)).coerceIn(0f, 1f)
        return nextX to nextY
    }

    /**
     * Auto-pans the zoomed viewport so a normalized cursor stays inside a comfortable screen margin.
     */
    fun ensuringVisible(
        nx: Float,
        ny: Float,
        zoomScale: Float,
        panOffset: Offset,
        containerWidth: Float,
        containerHeight: Float,
        frameWidth: Float,
        frameHeight: Float,
        marginPx: Float = 96f,
    ): Offset {
        if (zoomScale <= 1.03f || containerWidth <= 0f || containerHeight <= 0f) return panOffset
        val screen = normalizedToScreenOffset(
            nx = nx,
            ny = ny,
            zoomScale = zoomScale,
            panOffset = panOffset,
            containerWidth = containerWidth,
            containerHeight = containerHeight,
            frameWidth = frameWidth,
            frameHeight = frameHeight,
        )
        val mx = min(marginPx, containerWidth * 0.25f)
        val my = min(marginPx, containerHeight * 0.25f)
        var dx = 0f
        var dy = 0f
        if (screen.x < mx) dx = mx - screen.x
        else if (screen.x > containerWidth - mx) dx = (containerWidth - mx) - screen.x
        if (screen.y < my) dy = my - screen.y
        else if (screen.y > containerHeight - my) dy = (containerHeight - my) - screen.y
        if (dx == 0f && dy == 0f) return panOffset
        return clampPan(
            rawPan = Offset(panOffset.x + dx, panOffset.y + dy),
            scale = zoomScale,
            containerWidth = containerWidth,
            containerHeight = containerHeight,
            frameWidth = frameWidth,
            frameHeight = frameHeight,
        )
    }

    fun clampPan(
        rawPan: Offset,
        scale: Float,
        containerWidth: Float,
        containerHeight: Float,
        frameWidth: Float,
        frameHeight: Float,
        bottomInsetPx: Float = 0f,
    ): Offset {
        if (containerWidth <= 0f || containerHeight <= 0f) return Offset.Zero
        val safeScale = clampScale(scale)
        val fw = frameWidth.takeIf { it > 0f } ?: containerWidth
        val fh = frameHeight.takeIf { it > 0f } ?: containerHeight
        val fitScale = min(containerWidth / fw, containerHeight / fh)
        val fittedW = fw * fitScale
        val fittedH = fh * fitScale
        val minVisX = min(containerWidth * 0.22f, 220f)
        val minVisY = min(containerHeight * 0.18f, 220f)
        val maxX = maxOf(0f, (fittedW * safeScale + containerWidth) / 2f - minVisX)
        val maxDownY = maxOf(0f, (fittedH * safeScale + containerHeight) / 2f - minVisY)
        val maxUpY = maxDownY + maxOf(0f, bottomInsetPx)
        return Offset(
            x = rawPan.x.coerceIn(-maxX, maxX),
            y = rawPan.y.coerceIn(-maxUpY, maxDownY),
        )
    }

    fun screenOffsetToNormalized(
        screenOffset: Offset,
        zoomScale: Float,
        panOffset: Offset,
        containerWidth: Float,
        containerHeight: Float,
        frameWidth: Float,
        frameHeight: Float,
    ): Pair<Double, Double>? {
        if (containerWidth <= 0f || containerHeight <= 0f) return null
        val safeScale = zoomScale.coerceAtLeast(0.001f)
        val cx = containerWidth / 2f
        val cy = containerHeight / 2f
        val contentX = (screenOffset.x - panOffset.x - cx) / safeScale + cx
        val contentY = (screenOffset.y - panOffset.y - cy) / safeScale + cy

        val fw = frameWidth.takeIf { it > 0f } ?: containerWidth
        val fh = frameHeight.takeIf { it > 0f } ?: containerHeight
        val fitScale = min(containerWidth / fw, containerHeight / fh)
        val drawW = fw * fitScale
        val drawH = fh * fitScale
        val left = (containerWidth - drawW) / 2f
        val top = (containerHeight - drawH) / 2f

        val nx = ((contentX - left) / drawW).coerceIn(0f, 1f).toDouble()
        val ny = ((contentY - top) / drawH).coerceIn(0f, 1f).toDouble()
        return nx to ny
    }

    fun normalizedToScreenOffset(
        nx: Float,
        ny: Float,
        zoomScale: Float,
        panOffset: Offset,
        containerWidth: Float,
        containerHeight: Float,
        frameWidth: Float,
        frameHeight: Float,
    ): Offset {
        if (containerWidth <= 0f || containerHeight <= 0f) return Offset.Zero
        val fw = frameWidth.takeIf { it > 0f } ?: containerWidth
        val fh = frameHeight.takeIf { it > 0f } ?: containerHeight
        val fitScale = min(containerWidth / fw, containerHeight / fh)
        val drawW = fw * fitScale
        val drawH = fh * fitScale
        val left = (containerWidth - drawW) / 2f
        val top = (containerHeight - drawH) / 2f
        val contentX = left + nx * drawW
        val contentY = top + ny * drawH
        val cx = containerWidth / 2f
        val cy = containerHeight / 2f
        return Offset(
            x = (contentX - cx) * zoomScale + cx + panOffset.x,
            y = (contentY - cy) * zoomScale + cy + panOffset.y,
        )
    }
}
