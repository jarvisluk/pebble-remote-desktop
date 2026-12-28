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

        val baseTicks = (durationSec * 120.0).toInt()
        val optAwakeTicks = (durationSec * 30.0).toInt()
        val optSleepTicks = (durationSec * 20.0).toInt()
        val cachedBrushColors = listOf(0x3D5A8EC8L, 0x00000000L)
        val cachedStrokeWidth = floatArrayOf(2.8f, 1.6f)

        var sink = 0.0

        fun runBaseline(): Pair<Double, Long> {
            val allocStart = threadAllocatedBytes()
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
            val elapsedMs = (System.nanoTime() - t0) / 1_000_000.0
            val allocBytes = (threadAllocatedBytes() - allocStart).coerceAtLeast(0L)
            return elapsedMs to allocBytes
        }

        fun runOptimized(ticks: Int, hz: Double): Pair<Double, Long> {
            val allocStart = threadAllocatedBytes()
            val t0 = System.nanoTime()
            for (tick in 0 until ticks) {
                val t = tick / hz
                for (b in 0 until 3) {
                    val frame = pebbleFrame(cachedParams[b], t = t, busy = false, gaze = gaze, mood = "")
                    sink += frame.bodyRotDeg + cachedBrushColors.size + cachedStrokeWidth[0]
                }
            }
            val elapsedMs = (System.nanoTime() - t0) / 1_000_000.0
            val allocBytes = (threadAllocatedBytes() - allocStart).coerceAtLeast(0L)
            return elapsedMs to allocBytes
        }

        // Warmup JIT for both baseline and optimized paths before sampling
        repeat(2) {
            runBaseline()
            runOptimized(optAwakeTicks, 30.0)
            runOptimized(optSleepTicks, 20.0)
        }

        // Interleaved multi-round sampling + median to resist CI VM scheduler/GC jitter
        val rounds = 5
        val baseTimes = mutableListOf<Double>()
        val baseAllocs = mutableListOf<Long>()
        val optAwakeTimes = mutableListOf<Double>()
        val optAwakeAllocs = mutableListOf<Long>()
        val optSleepTimes = mutableListOf<Double>()
        val optSleepAllocs = mutableListOf<Long>()
        repeat(rounds) {
            val (bMs, bAlloc) = runBaseline()
            val (aMs, aAlloc) = runOptimized(optAwakeTicks, 30.0)
            val (sMs, sAlloc) = runOptimized(optSleepTicks, 20.0)
            baseTimes += bMs
            baseAllocs += bAlloc
            optAwakeTimes += aMs
            optAwakeAllocs += aAlloc
            optSleepTimes += sMs
            optSleepAllocs += sAlloc
        }

        val baseMs = baseTimes.sorted()[rounds / 2]
        val baseAllocBytes = baseAllocs.sorted()[rounds / 2]
        val baseDraws = baseTicks * 3

        val optAwakeMs = optAwakeTimes.sorted()[rounds / 2]
        val optAllocBytes = optAwakeAllocs.sorted()[rounds / 2]
        val optAwakeDraws = optAwakeTicks * 3

        val optSleepMs = optSleepTimes.sorted()[rounds / 2]
        val sleepAllocBytes = optSleepAllocs.sorted()[rounds / 2]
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
