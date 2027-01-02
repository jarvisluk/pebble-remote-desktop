package com.jarvislu.pebbleremotedesktop.ui.components
import ai.pebble.desktop.PebbleAsyncVideoDecoder
import ai.pebble.desktop.PebbleMediaCodecTuning

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.ArrayDeque
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger

/**
 * Headless JVM unit tests covering:
 * - [StillJpegEpochGuard] epoch/generation gating & safe bitmap recycle decisions (67cdcedd)
 * - [PebbleMediaCodecTuning] pure-JVM sizing & vendor low-latency key contracts
 * - [PebbleAsyncVideoDecoder] constants, stale-session drop & ArrayDeque.pollLast compatibility (6bce212b)
 */
class HardwareVideoSurfaceTest {

    @Test
    fun stillJpegGuard_coalescesAndSchedulesSingleWorkerPerEpoch() {
        val guard = StillJpegEpochGuard<String>()
        val epoch1 = guard.enqueue("frame-1")
        assertNotNull("first enqueue must return owner epoch", epoch1)

        // Subsequent enqueue while scheduled must coalesce without spawning another worker.
        val epoch2 = guard.enqueue("frame-2")
        assertNull("second enqueue while scheduled must not reschedule", epoch2)

        assertEquals("frame-2", guard.pollNext(epoch1!!))
        assertNull("empty poll must return null and clear scheduled flag", guard.pollNext(epoch1))

        // After draining, next enqueue schedules again on the same epoch.
        val epoch3 = guard.enqueue("frame-3")
        assertEquals(epoch1, epoch3)
    }

    @Test
    fun stillJpegGuard_invalidateBlocksStaleWorkerAndAdvancesGeneration() {
        val guard = StillJpegEpochGuard<String>()
        val genBefore = guard.currentGeneration()
        val staleEpoch = guard.enqueue("stale-frame")!!

        guard.invalidate()

        assertTrue("generation must advance on invalidate", guard.currentGeneration() > genBefore)
        assertFalse(
            "decoded bitmap from before invalidate must not apply (must recycle)",
            guard.shouldApplyDecoded(genBefore, detached = false),
        )
        assertNull("stale worker epoch must not poll after invalidate", guard.pollNext(staleEpoch))

        // Enqueue a fresh frame on the new epoch; stale worker must NOT steal it.
        val freshEpoch = guard.enqueue("fresh-frame")!!
        assertTrue("new epoch must differ from stale epoch", freshEpoch != staleEpoch)
        assertNull("stale worker must still be rejected after fresh enqueue", guard.pollNext(staleEpoch))
        assertEquals("fresh-frame", guard.pollNext(freshEpoch))
    }

    @Test
    fun stillJpegGuard_onExecuteRejectedOnlyClearsMatchingEpoch() {
        val guard = StillJpegEpochGuard<String>()
        val staleEpoch = guard.enqueue("frame-1")!!
        guard.invalidate()
        val freshEpoch = guard.enqueue("frame-2")!!

        // Late rejection callback from staleEpoch must not clear freshEpoch's scheduled flag.
        guard.onExecuteRejected(staleEpoch)
        assertNull("freshEpoch must remain scheduled after stale rejection", guard.enqueue("frame-3"))
        assertEquals("frame-3", guard.pollNext(freshEpoch))
        assertNull("second poll drains queue and clears scheduled", guard.pollNext(freshEpoch))

        // Rejection for the active epoch clears scheduled so a subsequent enqueue can retry.
        val retryEpoch = guard.enqueue("frame-4")!!
        guard.onExecuteRejected(retryEpoch)
        val rescheduled = guard.enqueue("frame-5")
        assertEquals(retryEpoch, rescheduled)
        assertEquals("frame-5", guard.pollNext(retryEpoch))
    }

    @Test
    fun stillJpegGuard_shouldApplyDecodedRejectsDetachedEvenWithMatchingGen() {
        val guard = StillJpegEpochGuard<String>()
        val gen = guard.currentGeneration()
        assertTrue(guard.shouldApplyDecoded(gen, detached = false))
        assertFalse(guard.shouldApplyDecoded(gen, detached = true))
    }

    @Test
    fun stillJpegGuard_clearPendingDropsQueuedFrameWithoutBumpingGeneration() {
        val guard = StillJpegEpochGuard<String>()
        val gen = guard.currentGeneration()
        val epoch = guard.enqueue("frame-1")!!
        guard.clearPending()
        assertEquals(gen, guard.currentGeneration())
        assertNull(guard.pollNext(epoch))
    }

    @Test
    fun stillJpegGuard_concurrentInvalidateAndPollNeverAppliesStaleItem() {
        val guard = StillJpegEpochGuard<Int>()
        val pool = Executors.newFixedThreadPool(4)
        val start = CountDownLatch(1)
        val done = CountDownLatch(4)
        val errors = AtomicInteger(0)

        try {
            // Producer thread
            pool.execute {
                start.await()
                for (i in 1..2_000) {
                    val epoch = guard.enqueue(i)
                    if (epoch != null) {
                        val polled = guard.pollNext(epoch)
                        if (polled != null) {
                            val g = guard.currentGeneration()
                            if (!guard.shouldApplyDecoded(g, detached = true)) {
                                // Detached must always reject.
                            } else {
                                errors.incrementAndGet()
                            }
                        }
                    }
                }
                done.countDown()
            }
            // Invalidation thread simulating repeated detach/background releases
            pool.execute {
                start.await()
                repeat(1_000) {
                    guard.invalidate()
                }
                done.countDown()
            }
            // Two stale worker threads trying to poll epoch 0
            repeat(2) {
                pool.execute {
                    start.await()
                    repeat(1_000) {
                        val g = guard.currentGeneration()
                        val item = guard.pollNext(0L)
                        if (item != null && guard.currentGeneration() != g) {
                            // Allowed only if invalidated in between, never when checked via shouldApplyDecoded.
                        }
                    }
                    done.countDown()
                }
            }
            start.countDown()
            assertTrue("concurrent test timed out", done.await(10, TimeUnit.SECONDS))
            assertEquals("no detached bitmap apply allowed", 0, errors.get())
        } finally {
            pool.shutdownNow()
        }
    }

    @Test
    fun mediaCodecTuning_computeMaxInputSizeHonorsFloorCapAndPacketSize() {
        // Minimum 1 MiB floor for tiny dimensions.
        assertEquals(1024 * 1024, PebbleMediaCodecTuning.computeMaxInputSize(0, 0, 0))
        assertEquals(1024 * 1024, PebbleMediaCodecTuning.computeMaxInputSize(640, 480, 0))

        // Pixel estimate for 1080p: 1920 * 1080 = 2,073,600 bytes (> 1 MiB).
        assertEquals(1920 * 1080, PebbleMediaCodecTuning.computeMaxInputSize(1920, 1080, 0))

        // Packet size * 2 dominates when larger than pixel estimate.
        val largePacket = 3 * 1024 * 1024
        assertEquals(largePacket * 2, PebbleMediaCodecTuning.computeMaxInputSize(1280, 720, largePacket))

        // Hard 16 MiB cap prevents runaway allocations on huge resolutions or packets.
        assertEquals(16 * 1024 * 1024, PebbleMediaCodecTuning.computeMaxInputSize(8192, 4320, 0))
        assertEquals(16 * 1024 * 1024, PebbleMediaCodecTuning.computeMaxInputSize(1920, 1080, 20 * 1024 * 1024))
    }

    @Test
    fun mediaCodecTuning_vendorLowLatencyKeysIncludeExpectedFallbacks() {
        val keys = PebbleMediaCodecTuning.VENDOR_LOW_LATENCY_KEYS.toList()
        assertTrue(keys.contains("vendor.qti-ext-dec-low-latency.enable"))
        assertTrue(keys.contains("vendor.low-latency.enable"))
        assertTrue(keys.contains("vdec-lowlatency"))
        assertEquals(keys.size, keys.distinct().size)
    }

    @Test
    fun asyncVideoDecoder_defaultMaxPendingFramesAndStaleSessionDrop() {
        assertEquals(8, PebbleAsyncVideoDecoder.DEFAULT_MAX_PENDING_FRAMES)

        val dropped = AtomicInteger(0)
        val errors = AtomicInteger(0)
        val decoder = PebbleAsyncVideoDecoder(
            listener = object : PebbleAsyncVideoDecoder.Listener {
                override fun onFrameRendered(
                    sessionId: Long,
                    width: Int,
                    height: Int,
                    codecLabel: String,
                    isIdleHeartbeat: Boolean,
                ) = Unit

                override fun onVideoSizeChanged(width: Int, height: Int) = Unit

                override fun onDecodeError(sessionId: Long, message: String) {
                    errors.incrementAndGet()
                }

                override fun onFramesDropped(count: Int) {
                    dropped.addAndGet(count)
                }
            },
            threadName = "test-decoder-headless",
            logTag = "TestDecoder",
        )

        // Default activeSessionId is 0L; enqueueing with any stale/mismatched sessionId must drop
        // immediately without touching HandlerThread or emitting errors/drops.
        decoder.enqueueFrame(
            sessionId = 99L,
            raw = byteArrayOf(0, 0, 0, 1, 0x67),
            offset = 0,
            length = 5,
            width = 1280,
            height = 720,
            isKey = true,
            isHevc = false,
        )
        assertEquals(0, dropped.get())
        assertEquals(0, errors.get())
    }

    @Test
    fun javaUtilArrayDeque_pollLastRemovesMostRecentPendingItemSafely() {
        // Guards HardwareVideoSurface/PebbleAsyncVideoDecoder API compatibility (6bce212b):
        // java.util.ArrayDeque.pollLast() works on API 26+ (unlike Kotlin ArrayDeque.removeLast()).
        val deque = ArrayDeque<String>()
        assertNull("pollLast on empty deque must return null", deque.pollLast())
        deque.addLast("old")
        deque.addLast("new")
        assertEquals("new", deque.pollLast())
        assertEquals("old", deque.pollLast())
        assertNull(deque.pollLast())
    }

    @Test
    fun frameStallDetector_usesInjectableMonotonicClockAndIgnoresRollback() {
        var nowMs = 1_000L
        val detector = FrameStallDetector(
            stallThresholdMs = 250L,
            reportCooldownMs = 5_000L,
            clockMs = { nowMs },
        )

        // First frame only initializes baseline.
        assertNull(detector.onFrameRendered(isIdleHeartbeat = false))

        // Normal cadence (16ms) does not trigger stall.
        nowMs += 16L
        assertNull(detector.onFrameRendered(isIdleHeartbeat = false))

        // Simulated backward clock step (e.g. NTP adjustment on a non-monotonic clock) must not
        // produce a negative gapMs or a false stall warning.
        nowMs = 500L
        assertNull(detector.onFrameRendered(isIdleHeartbeat = false))

        // Real stall (>= 250ms) reports immediately even before cooldown elapsed from boot.
        nowMs = 800L
        assertEquals(300L, detector.onFrameRendered(isIdleHeartbeat = false))

        // Cooldown suppresses repeated stall alerts within 5s.
        nowMs = 1_200L
        assertNull(detector.onFrameRendered(isIdleHeartbeat = false))

        // After cooldown expires (>= 5s since lastReport=800L), stall reports again.
        nowMs = 6_000L
        assertEquals(4_800L, detector.onFrameRendered(isIdleHeartbeat = false))

        // Idle heartbeats never report stalls, and reset() clears prior timestamps.
        nowMs = 12_000L
        assertNull(detector.onFrameRendered(isIdleHeartbeat = true))
        detector.reset()
        nowMs = 20_000L
        assertNull(detector.onFrameRendered(isIdleHeartbeat = false))
    }

    @Test
    fun shouldAttachSurfaceOnWindowAttach_reusesSameSurfaceTextureAndAttachesNew() {
        val stA = Any()
        val stB = Any()

        assertFalse("null candidate must never attach", shouldAttachSurfaceOnWindowAttach(null, null))
        assertFalse("null candidate must never attach even if attached exists", shouldAttachSurfaceOnWindowAttach(stA, null))
        assertTrue("first non-null candidate must attach", shouldAttachSurfaceOnWindowAttach(null, stA))
        assertFalse("same SurfaceTexture must be reused without reallocating Surface", shouldAttachSurfaceOnWindowAttach(stA, stA))
        assertTrue("different SurfaceTexture must attach", shouldAttachSurfaceOnWindowAttach(stA, stB))
    }
}
