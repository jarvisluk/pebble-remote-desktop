package com.jarvislu.pebbleremotedesktop.ui.screens

import androidx.compose.ui.geometry.Offset
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class RemoteDesktopViewportStateTest {
    @Test
    fun defaultStateIsNotTransformed() {
        val vp = RemoteDesktopViewportState()
        assertEquals(1f, vp.zoomScale, 0f)
        assertEquals(Offset.Zero, vp.panOffset)
        assertFalse(vp.isZoomed)
        assertFalse(vp.isTransformed)
        assertEquals(1f, vp.displayZoomScale, 0f)
    }

    @Test
    fun panThresholdMatchesFourPixelsSquared() {
        val vp = RemoteDesktopViewportState()
        vp.setPan(Offset(3f, 2f)) // 9 + 4 = 13 <= 16
        assertFalse(vp.isTransformed)

        vp.setPan(Offset(3f, 3f)) // 9 + 9 = 18 > 16
        assertTrue(vp.isTransformed)
        assertFalse(vp.isZoomed)
        assertEquals(1f, vp.displayZoomScale, 0f)
    }

    @Test
    fun zoomScaleAndDisplayTruncationAndReset() {
        val vp = RemoteDesktopViewportState()
        vp.zoomScale = 1.02f
        assertFalse(vp.isZoomed)
        assertEquals(1f, vp.displayZoomScale, 0f)

        vp.zoomScale = 1.79f
        vp.setPan(Offset(40f, -25f))
        assertTrue(vp.isZoomed)
        assertTrue(vp.isTransformed)
        assertEquals(1.7f, vp.displayZoomScale, 0.0001f)

        vp.reset()
        assertEquals(1f, vp.zoomScale, 0f)
        assertEquals(Offset.Zero, vp.panOffset)
        assertFalse(vp.isZoomed)
        assertFalse(vp.isTransformed)
    }
}
