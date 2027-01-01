package com.jarvislu.pebbleremotedesktop.data

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class OfflineReconnectCoordinatorTest {

    @Test
    fun offlineErrorClassifierMatchesExpectedMessages() {
        assertTrue(isOfflineErrorMessage("target_offline"))
        assertTrue(isOfflineErrorMessage("Host is currently OFFLINE"))
        assertTrue(isOfflineErrorMessage("peer unreachable via relay"))
        assertFalse(isOfflineErrorMessage(null))
        assertFalse(isOfflineErrorMessage(""))
        assertFalse(isOfflineErrorMessage("HTTP 401 unauthorized"))
    }

    @Test
    fun probesAfter3500msTracksFailuresAndResetsOnRecovery() = runTest {
        var fakeNow = 10_000L
        var probeCount = 0
        var recoveredCount = 0
        val coordinator = OfflineReconnectCoordinator(
            intervalMs = DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS,
            clockMs = {
                fakeNow = testScheduler.currentTime + 10_000L
                fakeNow
            },
        )

        coordinator.start(
            scope = this,
            canContinue = { true },
            probe = {
                probeCount += 1
                when (probeCount) {
                    1 -> OfflineProbeResult.Failed("http_503")
                    2 -> throw IllegalStateException("connect_timeout")
                    else -> OfflineProbeResult.Ready
                }
            },
            onRecovered = { recoveredCount += 1 },
        )

        // Not probed before interval elapses.
        advanceTimeBy(DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS - 1)
        runCurrent()
        assertEquals(0, probeCount)
        assertTrue(coordinator.snapshot().isActive)

        // 1st probe fails with explicit reason.
        advanceTimeBy(1)
        runCurrent()
        assertEquals(1, probeCount)
        assertEquals(1, coordinator.snapshot().attempts)
        assertEquals(1, coordinator.snapshot().consecutiveFailures)
        assertEquals("http_503", coordinator.snapshot().lastFailureReason)
        assertEquals(0, recoveredCount)

        // 2nd probe throws exception.
        advanceTimeBy(DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS)
        runCurrent()
        assertEquals(2, probeCount)
        assertEquals(2, coordinator.snapshot().attempts)
        assertEquals(2, coordinator.snapshot().consecutiveFailures)
        assertEquals("connect_timeout", coordinator.snapshot().lastFailureReason)
        assertEquals(0, recoveredCount)

        // 3rd probe succeeds -> resets failure state and records recovery duration.
        advanceTimeBy(DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS)
        runCurrent()
        val snap = coordinator.snapshot()
        assertEquals(3, probeCount)
        assertEquals(1, recoveredCount)
        assertEquals(3, snap.attempts)
        assertEquals(0, snap.consecutiveFailures)
        assertNull(snap.lastFailureReason)
        assertEquals(1, snap.recoveries)
        assertEquals(DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS * 3, snap.lastRecoveryDurationMs)
        assertFalse(snap.isActive)
        assertFalse(snap.isPausedForBackground)

        // No further probes after recovery.
        advanceTimeBy(DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS * 5)
        runCurrent()
        assertEquals(3, probeCount)
    }

    @Test
    fun backgroundPauseSuspendsProbingAndResumePreservesOfflineStartTime() = runTest {
        var probeCount = 0
        var recoveredCount = 0
        val coordinator = OfflineReconnectCoordinator(
            intervalMs = DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS,
            clockMs = { testScheduler.currentTime + 5_000L },
        )

        coordinator.start(
            scope = this,
            canContinue = { true },
            probe = {
                probeCount += 1
                OfflineProbeResult.Ready
            },
            onRecovered = { recoveredCount += 1 },
        )

        // Move to background before first probe fires.
        advanceTimeBy(1_500L)
        runCurrent()
        coordinator.pauseForBackground()
        val paused = coordinator.snapshot()
        assertFalse(paused.isActive)
        assertTrue(paused.isPausedForBackground)

        // Advance well past several intervals: zero probes while paused.
        advanceTimeBy(DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS * 4)
        runCurrent()
        assertEquals(0, probeCount)
        assertEquals(0, recoveredCount)

        // Resume from background: probes after one interval and preserves total offline duration.
        coordinator.resumeFromBackground(
            scope = this,
            canContinue = { true },
            probe = {
                probeCount += 1
                OfflineProbeResult.Ready
            },
            onRecovered = { recoveredCount += 1 },
        )
        advanceTimeBy(DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS)
        runCurrent()

        val recovered = coordinator.snapshot()
        assertEquals(1, probeCount)
        assertEquals(1, recoveredCount)
        assertEquals(1, recovered.recoveries)
        assertEquals(1_500L + DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS * 5, recovered.lastRecoveryDurationMs)
    }

    @Test
    fun cancelStopsProbingImmediatelyAndClearsActiveState() = runTest {
        var probeCount = 0
        val coordinator = OfflineReconnectCoordinator(
            intervalMs = DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS,
            clockMs = { testScheduler.currentTime },
        )

        coordinator.start(
            scope = this,
            canContinue = { true },
            probe = {
                probeCount += 1
                OfflineProbeResult.Failed("offline")
            },
            onRecovered = {},
        )

        advanceTimeBy(DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS)
        runCurrent()
        assertEquals(1, probeCount)

        coordinator.cancel()
        val snap = coordinator.snapshot()
        assertFalse(snap.isActive)
        assertFalse(snap.isPausedForBackground)

        advanceTimeBy(DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS * 5)
        runCurrent()
        assertEquals(1, probeCount)
    }
}
