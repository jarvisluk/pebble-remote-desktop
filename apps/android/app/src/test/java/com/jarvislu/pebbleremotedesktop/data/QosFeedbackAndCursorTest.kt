package com.jarvislu.pebbleremotedesktop.data

import android.view.PointerIcon
import com.jarvislu.pebbleremotedesktop.ui.components.DesktopVideoDecoderController
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class QosFeedbackAndCursorTest {
    @Test
    fun encodeQosFeedback_formatsCanonicalDecodedFpsAndPreservesUnknownRtt() {
        val normal = RemoteClient.encodeQosFeedback(
            rttMs = 42,
            decodeMs = 3.456,
            decodedFps = 59.94,
            droppedFrames = 2,
            queueDepth = 1,
        )
        assertEquals(
            """{"type":"qos_feedback","rttMs":42,"decodeMs":3.5,"decodedFps":59.9,"droppedFrames":2,"queueDepth":1}""",
            normal,
        )

        // Unknown RTT (-1 or any negative value) must stay -1 per pebble-kit/desktop/qos.go
        val unknownRtt = RemoteClient.encodeQosFeedback(
            rttMs = -10,
            decodeMs = Double.NaN,
            decodedFps = Double.POSITIVE_INFINITY,
            droppedFrames = -5,
            queueDepth = -1,
        )
        assertEquals(
            """{"type":"qos_feedback","rttMs":-1,"decodeMs":0.0,"decodedFps":0.0,"droppedFrames":0,"queueDepth":0}""",
            unknownRtt,
        )

        // Sub-1ms LAN RTT (0) stays 0
        val subMsLan = RemoteClient.encodeQosFeedback(
            rttMs = 0,
            decodeMs = 1.2,
            decodedFps = 120.0,
            droppedFrames = 0,
            queueDepth = 0,
        )
        assertTrue(subMsLan.contains(""""rttMs":0"""))
        assertTrue(subMsLan.contains(""""decodedFps":120.0"""))
    }

    @Test
    fun encodeQosFeedback_capsExtremeRttAndFps() {
        val high = RemoteClient.encodeQosFeedback(
            rttMs = 999_999,
            decodeMs = 99_999.0,
            decodedFps = 999.0,
            droppedFrames = 12,
            queueDepth = 4,
        )
        assertTrue(high.contains(""""rttMs":60000"""))
        assertTrue(high.contains(""""decodeMs":10000.0"""))
        assertTrue(high.contains(""""decodedFps":240.0"""))
    }

    @Test
    fun parseCursorShapeFast_extractsShapeAndCursorFieldsCleanly() {
        assertEquals("pointer", RemoteClient.parseCursorShapeFast("""{"type":"cursor_shape","shape":"pointer"}"""))
        assertEquals("ew-resize", RemoteClient.parseCursorShapeFast("""{"type":"cursor_shape","shape":"EW-RESIZE"}"""))
        assertEquals("text", RemoteClient.parseCursorShapeFast("""{"type":"cursor_shape","cursor":" text "}"""))
        assertNull(RemoteClient.parseCursorShapeFast("""{"type":"pong","ts":1234}"""))
        assertNull(RemoteClient.parseCursorShapeFast("""{"type":"cursor_shape","shape":"bad\"quote"}"""))
        assertNull(RemoteClient.parseCursorShapeFast("""{"type":"cursor_shape","shape":""}"""))
    }

    @Test
    fun mapCursorShapeToPointerIconType_coversCanonicalPebbleKitShapes() {
        assertEquals(PointerIcon.TYPE_ARROW, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("default"))
        assertEquals(PointerIcon.TYPE_ARROW, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("arrow"))
        assertEquals(PointerIcon.TYPE_TEXT, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("text"))
        assertEquals(PointerIcon.TYPE_TEXT, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("ibeam"))
        assertEquals(PointerIcon.TYPE_HAND, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("pointer"))
        assertEquals(PointerIcon.TYPE_HAND, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("pointingHand"))
        assertEquals(PointerIcon.TYPE_CROSSHAIR, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("crosshair"))
        assertEquals(PointerIcon.TYPE_GRAB, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("grab"))
        assertEquals(PointerIcon.TYPE_GRABBING, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("grabbing"))
        assertEquals(PointerIcon.TYPE_HORIZONTAL_DOUBLE_ARROW, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("ew-resize"))
        assertEquals(PointerIcon.TYPE_HORIZONTAL_DOUBLE_ARROW, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("resize_ew"))
        assertEquals(PointerIcon.TYPE_VERTICAL_DOUBLE_ARROW, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("ns-resize"))
        assertEquals(PointerIcon.TYPE_VERTICAL_DOUBLE_ARROW, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("resize_ns"))
        assertEquals(PointerIcon.TYPE_TOP_LEFT_DIAGONAL_DOUBLE_ARROW, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("nwse-resize"))
        assertEquals(PointerIcon.TYPE_TOP_RIGHT_DIAGONAL_DOUBLE_ARROW, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("nesw-resize"))
        assertEquals(PointerIcon.TYPE_NO_DROP, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("not-allowed"))
        assertEquals(PointerIcon.TYPE_NO_DROP, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("not_allowed"))
        assertEquals(PointerIcon.TYPE_WAIT, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("wait"))
        assertEquals(PointerIcon.TYPE_ALL_SCROLL, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("move"))
        assertEquals(PointerIcon.TYPE_NULL, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("hidden"))
        assertEquals(PointerIcon.TYPE_ARROW, DesktopVideoDecoderController.mapCursorShapeToPointerIconType("unknown_custom"))
        assertEquals(PointerIcon.TYPE_ARROW, DesktopVideoDecoderController.mapCursorShapeToPointerIconType(null))
    }
}
