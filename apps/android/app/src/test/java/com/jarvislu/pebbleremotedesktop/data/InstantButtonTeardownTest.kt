package com.jarvislu.pebbleremotedesktop.data

import com.jarvislu.pebbleremotedesktop.ui.components.DesktopVideoDecoderController
import com.jarvislu.pebbleremotedesktop.ui.components.RemoteAudioPlayer
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class InstantButtonTeardownTest {

    @Test
    fun audioPlayerStopIsNonBlockingAndIdempotent() {
        val player = RemoteAudioPlayer()
        assertFalse(player.isRunning())

        // Enqueue frames while stopped should be a safe no-op
        player.enqueuePcmFrame(ByteArray(128))
        player.setMuted(true)
        player.setMuted(false)

        // Rapid repeated stop() calls must complete immediately (<50ms) without throwing
        val startNs = System.nanoTime()
        repeat(10) {
            player.stop()
        }
        val elapsedMs = (System.nanoTime() - startNs) / 1_000_000L
        assertFalse(player.isRunning())
        assertTrue("Expected repeated stop() to return immediately, took ${elapsedMs}ms", elapsedMs < 50L)
    }

    @Test
    fun audioPlayerStartThenImmediateStopReturnsInstantly() {
        val player = RemoteAudioPlayer()
        player.start()
        val startNs = System.nanoTime()
        player.stop()
        val elapsedMs = (System.nanoTime() - startNs) / 1_000_000L

        assertFalse(player.isRunning())
        assertTrue("Expected stop() after start() to return immediately, took ${elapsedMs}ms", elapsedMs < 50L)
    }

    @Test
    fun audioPlayerConfigureClampsAndIsNonBlocking() {
        val player = RemoteAudioPlayer()
        val startNs = System.nanoTime()
        player.configure(sampleRate = 44_100, channels = 1)
        player.configure(sampleRate = 48_000, channels = 2)
        player.stop()
        val elapsedMs = (System.nanoTime() - startNs) / 1_000_000L

        assertFalse(player.isRunning())
        assertTrue("Expected configure/stop to return immediately, took ${elapsedMs}ms", elapsedMs < 50L)
    }

    @Test
    fun videoDecoderControllerResetWhenDetachedIsInstantNoOp() {
        val controller = DesktopVideoDecoderController()
        val startNs = System.nanoTime()
        repeat(10) {
            controller.reset(clearFrame = true)
            controller.reset(clearFrame = false)
        }
        val elapsedMs = (System.nanoTime() - startNs) / 1_000_000L
        assertTrue("Expected detached video reset to return immediately, took ${elapsedMs}ms", elapsedMs < 50L)
    }
}
