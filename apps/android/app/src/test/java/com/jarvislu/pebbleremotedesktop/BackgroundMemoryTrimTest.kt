package com.jarvislu.pebbleremotedesktop

import com.jarvislu.pebbleremotedesktop.ui.components.DesktopVideoDecoderController
import org.junit.Assert.assertTrue
import org.junit.Test

class BackgroundMemoryTrimTest {
    @Test
    fun releaseForBackgroundIsSafeWhenDetached() {
        val controller = DesktopVideoDecoderController()
        // Calling releaseForBackground before any native surface attaches must be a safe no-op.
        controller.releaseForBackground()
        assertTrue(true)
    }
}
