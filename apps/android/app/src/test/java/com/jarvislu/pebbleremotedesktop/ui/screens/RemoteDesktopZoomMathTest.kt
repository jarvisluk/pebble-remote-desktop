package com.jarvislu.pebbleremotedesktop.ui.screens

import androidx.compose.ui.geometry.Offset
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Test

class RemoteDesktopZoomMathTest {

    @Test
    fun portraitLetterboxPanClampsAgainstContainerAndSupports6x() {
        val cw = 390f
        val ch = 844f
        val fw = 1920f
        val fh = 1080f

        assertEquals(6f, RemoteDesktopZoomMath.clampScale(10f), 1e-4f)

        // At 2.0x on portrait 390x844, fitted height is 219.375 * 2 = 438.75 < 844 -> maxY == 0.
        val pan2x = RemoteDesktopZoomMath.clampPan(Offset(9999f, 9999f), 2f, cw, ch, fw, fh)
        assertEquals(195f, pan2x.x, 1e-2f)
        assertEquals(0f, pan2x.y, 1e-4f)

        // At 6.0x, fitted height is 219.375 * 6 = 1316.25 > 844 -> maxY == (1316.25 - 844) / 2 = 236.125.
        val pan6x = RemoteDesktopZoomMath.clampPan(Offset(9999f, -9999f), 6f, cw, ch, fw, fh)
        assertEquals((390f * 6f - 390f) / 2f, pan6x.x, 1e-2f)
        assertEquals(-(219.375f * 6f - 844f) / 2f, pan6x.y, 1e-1f)
    }

    @Test
    fun zoom6xCoordinateRoundTripAndResetToExactFit() {
        val cw = 390f
        val ch = 844f
        val fw = 1920f
        val fh = 1080f
        val pan = RemoteDesktopZoomMath.clampPan(Offset(-120f, 80f), 6f, cw, ch, fw, fh)

        val samples = listOf(0.15f to 0.2f, 0.5f to 0.5f, 0.85f to 0.82f)
        for ((nx, ny) in samples) {
            val screen = RemoteDesktopZoomMath.normalizedToScreenOffset(nx, ny, 6f, pan, cw, ch, fw, fh)
            val mapped = RemoteDesktopZoomMath.screenOffsetToNormalized(screen, 6f, pan, cw, ch, fw, fh)
            assertNotNull(mapped)
            assertEquals(nx.toDouble(), mapped!!.first, 1e-4)
            assertEquals(ny.toDouble(), mapped.second, 1e-4)
        }

        // Reset from 6.0x back to 1.0x restores exact aspect-fit rect.
        val resetPan = RemoteDesktopZoomMath.clampPan(pan, 1f, cw, ch, fw, fh)
        assertEquals(Offset.Zero, resetPan)
        val topLeft = RemoteDesktopZoomMath.normalizedToScreenOffset(0f, 0f, 1f, resetPan, cw, ch, fw, fh)
        val bottomRight = RemoteDesktopZoomMath.normalizedToScreenOffset(1f, 1f, 1f, resetPan, cw, ch, fw, fh)
        assertEquals(0f, topLeft.x, 1e-3f)
        assertEquals((844f - 219.375f) / 2f, topLeft.y, 1e-2f)
        assertEquals(390f, bottomRight.x, 1e-3f)
        assertEquals((844f + 219.375f) / 2f, bottomRight.y, 1e-2f)
    }
}
