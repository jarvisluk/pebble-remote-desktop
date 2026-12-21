package com.jarvislu.pebbleremotedesktop.data

import com.jarvislu.pebbleremotedesktop.ui.components.DesktopAdaptiveMoveCoalescer
import com.jarvislu.pebbleremotedesktop.ui.components.DesktopPointerMoveSample
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class RemoteDesktopLongPressInteractionTest {

    @Test
    fun dragMouseMoveSerializesButtonsAndButtonsSetWhileHoverOmitsZeroClobber() {
        val hoverJson = RemoteClient.encodeFastMouseMoveJson(0.25, 0.75, buttons = 0)
        assertEquals("""{"type":"mouse_move","x":0.25,"y":0.75,"nx":0.25,"ny":0.75}""", hoverJson)
        assertFalse(hoverJson.contains("buttonsSet"))

        val dragJson = RemoteClient.encodeFastMouseMoveJson(0.4, 0.6, buttons = 1)
        assertEquals(
            """{"type":"mouse_move","x":0.4,"y":0.6,"nx":0.4,"ny":0.6,"buttons":1,"buttonsSet":true}""",
            dragJson,
        )
    }

    @Test
    fun coalescerPreservesButtonsThroughTransitionAndFlush() {
        val emitted = mutableListOf<DesktopPointerMoveSample>()
        val coalescer = DesktopAdaptiveMoveCoalescer(
            scheduleDelayed = { _, _ -> {} },
            onEmit = { sample -> emitted.add(sample) },
        )

        coalescer.onButtonTransition(1)
        coalescer.enqueue(DesktopPointerMoveSample(nx = 0.2, ny = 0.3, buttons = 1))
        coalescer.flush()

        assertTrue(emitted.isNotEmpty())
        val last = emitted.last()
        assertEquals(1, last.buttons)
        val wire = RemoteClient.encodeFastMouseMoveJson(last.nx, last.ny, last.buttons)
        assertTrue(wire.contains(""""buttons":1,"buttonsSet":true"""))
    }
}
