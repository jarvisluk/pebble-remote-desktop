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

        // Free-pan at 1.0x and 2.0x on portrait 390x844 allows dragging both X and Y past bezel while keeping minVisible overlap.
        val minVisX = minOf(cw * 0.22f, 220f)
        val minVisY = minOf(ch * 0.18f, 220f)
        val pan1x = RemoteDesktopZoomMath.clampPan(Offset(9999f, -9999f), 1f, cw, ch, fw, fh)
        assertEquals((390f + 390f) / 2f - minVisX, pan1x.x, 1e-2f)
        assertEquals(-((219.375f + 844f) / 2f - minVisY), pan1x.y, 1e-1f)

        val pan2x = RemoteDesktopZoomMath.clampPan(Offset(9999f, 9999f), 2f, cw, ch, fw, fh)
        assertEquals((390f * 2f + 390f) / 2f - minVisX, pan2x.x, 1e-2f)
        assertEquals((219.375f * 2f + 844f) / 2f - minVisY, pan2x.y, 1e-1f)

        // Keyboard bottomInsetPx expands upward pan (negative Y).
        val pan1xKb = RemoteDesktopZoomMath.clampPan(Offset(0f, -9999f), 1f, cw, ch, fw, fh, bottomInsetPx = 300f)
        assertEquals(pan1x.y - 300f, pan1xKb.y, 1e-1f)

        // At 6.0x, free-pan still clamps cleanly with minVisible overlap.
        val pan6x = RemoteDesktopZoomMath.clampPan(Offset(9999f, -9999f), 6f, cw, ch, fw, fh)
        assertEquals((390f * 6f + 390f) / 2f - minVisX, pan6x.x, 1e-2f)
        assertEquals(-((219.375f * 6f + 844f) / 2f - minVisY), pan6x.y, 1e-1f)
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

        // Explicit reset restores exact 1.0x aspect-fit rect.
        val resetPan = Offset.Zero
        val topLeft = RemoteDesktopZoomMath.normalizedToScreenOffset(0f, 0f, 1f, resetPan, cw, ch, fw, fh)
        val bottomRight = RemoteDesktopZoomMath.normalizedToScreenOffset(1f, 1f, 1f, resetPan, cw, ch, fw, fh)
        assertEquals(0f, topLeft.x, 1e-3f)
        assertEquals((844f - 219.375f) / 2f, topLeft.y, 1e-2f)
        assertEquals(390f, bottomRight.x, 1e-3f)
        assertEquals((844f + 219.375f) / 2f, bottomRight.y, 1e-2f)
    }

    @Test
    fun trackpadMovementIsZoomInvariantInScreenSpace() {
        val cw = 1080f
        val ch = 1920f
        val fw = 1920f
        val fh = 1080f
        val density = 3f
        val fingerDxPx = 120f // 40dp slow precision move (dt = 0.5s -> clamped 0.05s -> 800dp/s? Use smaller dx for 1.0x tier)
        val slowDxPx = 6f // 2dp in 0.05s = 40dp/s <= 80dp/s -> accel == 1.0

        val (nx1, _) = RemoteDesktopZoomMath.stepTrackpadCursor(
            cursorNormX = 0.5f, cursorNormY = 0.5f,
            deltaPxX = slowDxPx, deltaPxY = 0f,
            dtSeconds = 0.05f, density = density, sensitivity = 1.0f, zoomScale = 1f,
            containerWidth = cw, containerHeight = ch, frameWidth = fw, frameHeight = fh,
        )
        val (nx2, _) = RemoteDesktopZoomMath.stepTrackpadCursor(
            cursorNormX = 0.5f, cursorNormY = 0.5f,
            deltaPxX = slowDxPx, deltaPxY = 0f,
            dtSeconds = 0.05f, density = density, sensitivity = 1.0f, zoomScale = 2f,
            containerWidth = cw, containerHeight = ch, frameWidth = fw, frameHeight = fh,
        )
        val (nx4, _) = RemoteDesktopZoomMath.stepTrackpadCursor(
            cursorNormX = 0.5f, cursorNormY = 0.5f,
            deltaPxX = slowDxPx, deltaPxY = 0f,
            dtSeconds = 0.05f, density = density, sensitivity = 1.0f, zoomScale = 4f,
            containerWidth = cw, containerHeight = ch, frameWidth = fw, frameHeight = fh,
        )

        val d1 = nx1 - 0.5f
        val d2 = nx2 - 0.5f
        val d4 = nx4 - 0.5f
        // Visual screen-space travel = dNorm * fittedW * scale must be identical at 1x, 2x, 4x
        assertEquals(d1, d2 * 2f, 1e-5f)
        assertEquals(d1, d4 * 4f, 1e-5f)
        // At 1.0x slow move, screen travel equals exact finger travel (6px)
        val screen0 = RemoteDesktopZoomMath.normalizedToScreenOffset(0.5f, 0.5f, 4f, Offset.Zero, cw, ch, fw, fh)
        val screen4 = RemoteDesktopZoomMath.normalizedToScreenOffset(nx4, 0.5f, 4f, Offset.Zero, cw, ch, fw, fh)
        assertEquals(slowDxPx, screen4.x - screen0.x, 1e-3f)
        // Ensure fast flick accelerates above 1.0x
        val (nxFast, _) = RemoteDesktopZoomMath.stepTrackpadCursor(
            cursorNormX = 0.5f, cursorNormY = 0.5f,
            deltaPxX = fingerDxPx, deltaPxY = 0f,
            dtSeconds = 0.016f, density = density, sensitivity = 1.0f, zoomScale = 1f,
            containerWidth = cw, containerHeight = ch, frameWidth = fw, frameHeight = fh,
        )
        assertEquals(true, (nxFast - 0.5f) > (fingerDxPx / cw) * 1.5f)
    }

    @Test
    fun ensuringVisibleAutoPansWhenCursorApproachesZoomedEdge() {
        val cw = 1000f
        val ch = 600f
        val fw = 1920f
        val fh = 1080f
        val updated = RemoteDesktopZoomMath.ensuringVisible(
            nx = 0.98f, ny = 0.5f, zoomScale = 2.5f, panOffset = Offset.Zero,
            containerWidth = cw, containerHeight = ch, frameWidth = fw, frameHeight = fh,
            marginPx = 80f,
        )
        assertEquals(true, updated.x < 0f)
    }
}
