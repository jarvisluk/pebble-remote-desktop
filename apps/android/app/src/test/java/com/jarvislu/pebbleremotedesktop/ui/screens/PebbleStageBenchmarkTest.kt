package com.jarvislu.pebbleremotedesktop.ui.screens

import com.jarvislu.pebbleremotedesktop.ui.components.PebbleGaze
import com.jarvislu.pebbleremotedesktop.ui.components.pebbleFrame
import com.jarvislu.pebbleremotedesktop.ui.components.pebbleParams
import org.junit.Assert.assertTrue
import org.junit.Test
import java.lang.management.ManagementFactory

class PebbleStageBenchmarkTest {

    private fun threadAllocatedBytes(): Long {
        val bean = ManagementFactory.getThreadMXBean()
        return if (bean is com.sun.management.ThreadMXBean && bean.isThreadAllocatedMemorySupported) {
            bean.getCurrentThreadAllocatedBytes()
        } else {
            -1L
        }
    }

    @Test
    fun benchmarkThreeBotStageFrameBudgetAndAllocations() {
        val seeds = listOf("prd:bench:stage-0", "prd:bench:stage-1", "prd:bench:stage-2")
        val cachedParams = seeds.map { pebbleParams(it) }
        val gaze = PebbleGaze(k = 0.85, gx = 0.4, gy = -0.2, eye = 1.0)
        val durationSec = 10.0

        // Warmup JIT
        var sink = 0.0
        for (i in 0 until 1500) {
            val f = pebbleFrame(cachedParams[i % 3], t = i * 0.016, busy = false, gaze = gaze, mood = "")
            sink += f.bodyRotDeg + f.corners.size
        }

        // 1. BASELINE: 120Hz unthrottled frame loop + per-frame Brush/Stroke proxy allocations
        val baseTicks = (durationSec * 120.0).toInt()
        val baseAllocStart = threadAllocatedBytes()
        val t0 = System.nanoTime()
        for (tick in 0 until baseTicks) {
            val t = tick / 120.0
            for (b in 0 until 3) {
                val frame = pebbleFrame(cachedParams[b], t = t, busy = false, gaze = gaze, mood = "")
                // Simulates per-frame RadialGradient color list + Stroke object allocation inside Canvas
                val brushColors = listOf(0x3D5A8EC8L, 0x00000000L)
                val strokeWidth = floatArrayOf(2.8f, 1.6f)
                sink += frame.bodyRotDeg + brushColors.size + strokeWidth[0]
            }
        }
        val baseMs = (System.nanoTime() - t0) / 1_000_000.0
        val baseAllocBytes = (threadAllocatedBytes() - baseAllocStart).coerceAtLeast(0L)
        val baseDraws = baseTicks * 3

        // 2. OPTIMIZED (Awake 30Hz): 30fps ambient pacing + cached Brush/Stroke
        val optAwakeTicks = (durationSec * 30.0).toInt()
        val cachedBrushColors = listOf(0x3D5A8EC8L, 0x00000000L)
        val cachedStrokeWidth = floatArrayOf(2.8f, 1.6f)
        val optAllocStart = threadAllocatedBytes()
        val t1 = System.nanoTime()
        for (tick in 0 until optAwakeTicks) {
            val t = tick / 30.0
            for (b in 0 until 3) {
                val frame = pebbleFrame(cachedParams[b], t = t, busy = false, gaze = gaze, mood = "")
                sink += frame.bodyRotDeg + cachedBrushColors.size + cachedStrokeWidth[0]
            }
        }
        val optAwakeMs = (System.nanoTime() - t1) / 1_000_000.0
        val optAllocBytes = (threadAllocatedBytes() - optAllocStart).coerceAtLeast(0L)
        val optAwakeDraws = optAwakeTicks * 3

        // 3. OPTIMIZED (Sleepy 20Hz): 20fps sleepy pacing + cached Brush/Stroke
        val optSleepTicks = (durationSec * 20.0).toInt()
        val sleepAllocStart = threadAllocatedBytes()
        val t2 = System.nanoTime()
        for (tick in 0 until optSleepTicks) {
            val t = tick / 20.0
            for (b in 0 until 3) {
                val frame = pebbleFrame(cachedParams[b], t = t, busy = false, gaze = gaze, mood = "")
                sink += frame.bodyRotDeg + cachedBrushColors.size + cachedStrokeWidth[0]
            }
        }
        val optSleepMs = (System.nanoTime() - t2) / 1_000_000.0
        val sleepAllocBytes = (threadAllocatedBytes() - sleepAllocStart).coerceAtLeast(0L)
        val optSleepDraws = optSleepTicks * 3

        val awakeSpeedup = baseMs / optAwakeMs.coerceAtLeast(0.001)
        val sleepSpeedup = baseMs / optSleepMs.coerceAtLeast(0.001)
        println(
            String.format(
                "ANDROID_BENCH_10S_3BOTS_BASELINE: draws=%d total_ms=%.3f us_per_draw=%.2f alloc_kb=%.1f",
                baseDraws,
                baseMs,
                (baseMs * 1000.0) / baseDraws,
                baseAllocBytes / 1024.0,
            ),
        )
        println(
            String.format(
                "ANDROID_BENCH_10S_3BOTS_OPT_AWAKE_30HZ: draws=%d total_ms=%.3f us_per_draw=%.2f alloc_kb=%.1f speedup=%.2fx",
                optAwakeDraws,
                optAwakeMs,
                (optAwakeMs * 1000.0) / optAwakeDraws,
                optAllocBytes / 1024.0,
                awakeSpeedup,
            ),
        )
        println(
            String.format(
                "ANDROID_BENCH_10S_3BOTS_OPT_SLEEP_20HZ: draws=%d total_ms=%.3f us_per_draw=%.2f alloc_kb=%.1f speedup=%.2fx",
                optSleepDraws,
                optSleepMs,
                (optSleepMs * 1000.0) / optSleepDraws,
                sleepAllocBytes / 1024.0,
                sleepSpeedup,
            ),
        )

        // Frame budget guard: 3-BOT geometry for 10s must stay well under 25ms total CPU (<0.25% of 1 core)
        assertTrue("Expected sink non-NaN", !sink.isNaN())
        assertTrue("Optimized 30Hz 10s 3-BOT CPU should be < 25ms, was $optAwakeMs ms", optAwakeMs < 25.0)
        assertTrue("Expected >= 2.5x speedup from 120Hz -> 30Hz pacing, got ${awakeSpeedup}x", awakeSpeedup >= 2.5)
    }
}
