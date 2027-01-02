package com.jarvislu.pebbleremotedesktop.data
import ai.pebble.desktop.DesktopPingRttTracker

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class DesktopPingRttTest {

    @Test
    fun nextPingIncludesSeqAndClientTsAndStartsWithNullRtt() {
        val tracker = DesktopPingRttTracker()
        assertNull(tracker.rttMs)

        val ping = tracker.nextPing(nowMonoMs = 1_000L, wallMs = 1_734_500_000_000L)
        assertEquals(1L, ping.seq)
        assertEquals(1_734_500_000_000L, ping.clientTsMs)
        assertTrue(ping.payload.contains("\"type\":\"ping\""))
        assertTrue(ping.payload.contains("\"seq\":1"))
        assertTrue(ping.payload.contains("\"clientTs\":1734500000000"))
    }

    @Test
    fun handlePongPrefersLocalSeqAndEchoedClientTsOverSkewedHostTs() {
        val tracker = DesktopPingRttTracker()
        tracker.nextPing(nowMonoMs = 5_000L, wallMs = 1_734_500_000_100L)

        // Host wall clock (`ts`) is 5 seconds ahead of client clock; seq match computes true 18ms RTT.
        val rttBySeq = tracker.handlePong(
            raw = """{"type":"pong","ts":1734500005118,"seq":1,"clientTs":1734500000100}""",
            nowMonoMs = 5_018L,
            wallMs = 1_734_500_000_118L,
        )
        assertEquals(18, rttBySeq)
        assertEquals(18, tracker.rttMs)

        // Unmatched seq falls back to echoed clientTs same-source wall delta (never subtracts host `ts`).
        val rttByClientTs = tracker.handlePong(
            raw = """{"type":"pong","ts":1734500099999,"clientTs":1734500000200}""",
            nowMonoMs = 5_100L,
            wallMs = 1_734_500_000_242L,
        )
        assertEquals(42, rttByClientTs)
        assertEquals(42, tracker.rttMs)
    }

    @Test
    fun unmatchedServerTsOnlyPongDoesNotProduceFakeZeroRtt() {
        val tracker = DesktopPingRttTracker()
        // Without a pending ping or echoed clientTs, host wall-clock `ts` alone must yield null.
        val rtt = tracker.handlePong(
            raw = """{"type":"pong","ts":1734500005000}""",
            nowMonoMs = 2_000L,
            wallMs = 1_734_500_000_000L,
        )
        assertNull(rtt)
        assertNull(tracker.rttMs)
    }
}
