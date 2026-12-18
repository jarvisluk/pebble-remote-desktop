package com.jarvislu.pebbleremotedesktop.ui.screens

import androidx.compose.ui.geometry.Offset
import kotlin.math.min

internal object RemoteDesktopZoomMath {
    const val MIN_SCALE = 1f
    const val MAX_SCALE = 6f

    fun clampScale(rawScale: Float): Float = rawScale.coerceIn(MIN_SCALE, MAX_SCALE)

    fun clampPan(
        rawPan: Offset,
        scale: Float,
        containerWidth: Float,
        containerHeight: Float,
        frameWidth: Float,
        frameHeight: Float,
    ): Offset {
        if (scale <= 1.01f || containerWidth <= 0f || containerHeight <= 0f) return Offset.Zero
        val fw = frameWidth.takeIf { it > 0f } ?: containerWidth
        val fh = frameHeight.takeIf { it > 0f } ?: containerHeight
        val fitScale = min(containerWidth / fw, containerHeight / fh)
        val fittedW = fw * fitScale
        val fittedH = fh * fitScale
        val maxX = maxOf(0f, (fittedW * scale - containerWidth) / 2f)
        val maxY = maxOf(0f, (fittedH * scale - containerHeight) / 2f)
        return Offset(
            x = rawPan.x.coerceIn(-maxX, maxX),
            y = rawPan.y.coerceIn(-maxY, maxY),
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
