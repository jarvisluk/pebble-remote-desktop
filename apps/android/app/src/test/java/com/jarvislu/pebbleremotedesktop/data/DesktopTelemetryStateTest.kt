package com.jarvislu.pebbleremotedesktop.data

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class DesktopTelemetryStateTest {

    @Test
    fun `telemetry setters deduplicate unchanged values and isolate snapshot fields`() = runTest {
        val telemetry = DesktopTelemetryState()
        val emissions = mutableListOf<DesktopTelemetrySnapshot>()
        val job = launch(UnconfinedTestDispatcher(testScheduler)) {
            telemetry.snapshot.toList(emissions)
        }

        // Initial emission
        assertEquals(1, emissions.size)

        // Updating FPS only changes measuredFps
        assertTrue(telemetry.updateMeasuredFps(60))
        assertEquals(2, emissions.size)
        assertEquals(60, emissions.last().measuredFps)
        assertEquals(-1, emissions.last().rttMs)
        assertEquals(0, emissions.last().bitrateKbps)

        // Duplicate FPS update is ignored (no redundant snapshot emission)
        assertFalse(telemetry.updateMeasuredFps(60))
        assertEquals(2, emissions.size)

        // RTT update is isolated
        assertTrue(telemetry.updateRttMs(18))
        assertFalse(telemetry.updateRttMs(18))
        assertEquals(3, emissions.size)
        assertEquals(18, emissions.last().rttMs)
        assertEquals(60, emissions.last().measuredFps)

        // Combined stream telemetry ignores blank codec and non-positive bitrate/dimensions
        assertFalse(telemetry.updateStreamTelemetry(codec = "  ", bitrate = 0, width = -1, height = 0))
        assertEquals(3, emissions.size)

        assertTrue(telemetry.updateStreamTelemetry(codec = "H265", bitrate = 4200, width = 1920, height = 1080))
        assertEquals(4, emissions.size)
        assertEquals("H265", emissions.last().activeCodec)
        assertEquals(4200, emissions.last().bitrateKbps)
        assertEquals(1920, emissions.last().frameWidth)
        assertEquals(1080, emissions.last().frameHeight)

        // Identical combined telemetry does not emit again
        assertFalse(telemetry.updateStreamTelemetry(codec = "H265", bitrate = 4200, width = 1920, height = 1080))
        assertEquals(4, emissions.size)

        job.cancel()
    }

    @Test
    fun `telemetry reset methods clear transient stream fields`() {
        val telemetry = DesktopTelemetryState()
        telemetry.updateMeasuredFps(58)
        telemetry.updateRttMs(22)
        telemetry.updateActiveCodec("H264")
        telemetry.updateConnectStage("capture_starting")
        telemetry.updateCursorShape("ibeam")

        telemetry.resetForConnect()
        assertEquals("", telemetry.connectStage)
        assertEquals("", telemetry.activeCodec)
        assertEquals(-1, telemetry.rttMs)
        assertEquals("default", telemetry.remoteCursorShape)
        // Duplicate reset is a no-op
        telemetry.resetForConnect()

        telemetry.updateMeasuredFps(30)
        telemetry.updateRttMs(45)
        telemetry.updateCursorShape("pointer")

        telemetry.resetOnDisconnect()
        assertEquals(0, telemetry.measuredFps)
        assertEquals(-1, telemetry.rttMs)
        assertEquals("default", telemetry.remoteCursorShape)
    }

    @Test
    fun `challenge timer deduplicates unchanged ticks and clamps bounds`() = runTest {
        val timer = ChallengeTimerState()
        val emissions = mutableListOf<Long>()
        val job = launch(UnconfinedTestDispatcher(testScheduler)) {
            timer.remainingMsFlow.toList(emissions)
        }

        assertEquals(listOf(0L), emissions)

        timer.start(30_000L)
        assertEquals(30_000L, timer.totalMs)
        assertEquals(30_000L, timer.remainingMs)
        assertEquals(listOf(0L, 30_000L), emissions)

        assertTrue(timer.updateRemaining(29_900L))
        assertFalse(timer.updateRemaining(29_900L))
        assertTrue(timer.updateRemaining(-500L))
        assertEquals(0L, timer.remainingMs)
        assertFalse(timer.updateRemaining(0L))

        timer.clear()
        assertEquals(0L, timer.remainingMs)
        assertEquals(listOf(0L, 30_000L, 29_900L, 0L), emissions)

        // Start enforces minimum 1000ms total
        timer.start(100L)
        assertEquals(1_000L, timer.totalMs)

        job.cancel()
    }
}
