package com.jarvislu.pebbleremotedesktop.data

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class RemoteClientFatalErrorTest {

    @Test
    fun connectStageFatalErrorRoutesPermissionDeniedAndFatalErrors() {
        var permMsg: String? = null
        var errMsg: String? = null
        var stageMsg: String? = null
        var closed = false

        val callbacks = V2StreamCallbacks(
            onPermissionDenied = { permMsg = it },
            onError = { errMsg = it },
            onConnectStage = { stageMsg = it },
            onClosed = { closed = true },
        )

        val deniedObj = Json.parseToJsonElement(
            """{"type":"connect_stage","stage":"fatal_error","errorCode":"screen_recording_denied"}""",
        ).jsonObject
        assertTrue(dispatchV2ConnectStageMessage(deniedObj, callbacks))
        assertEquals("Screen Recording permission required on host.", permMsg)
        assertNull(errMsg)
        assertFalse(closed)

        permMsg = null
        val slotObj = Json.parseToJsonElement(
            """{"type":"connect_stage","stage":"fatal_error","errorCode":"unsupported_slot","detail":"Display slot unavailable"}""",
        ).jsonObject
        assertTrue(dispatchV2ConnectStageMessage(slotObj, callbacks))
        assertNull(permMsg)
        assertEquals("Display slot unavailable", errMsg)
        assertFalse(closed)

        errMsg = null
        val nonFatalObj = Json.parseToJsonElement(
            """{"type":"connect_stage","stage":"encoder_ready"}""",
        ).jsonObject
        assertTrue(dispatchV2ConnectStageMessage(nonFatalObj, callbacks))
        assertEquals("encoder_ready", stageMsg)
        assertNull(permMsg)
        assertNull(errMsg)
    }

    @Test
    fun videoSocketClose1008FailsFastInsteadOfGenericClose() {
        var permMsg: String? = null
        var errMsg: String? = null
        var stageMsg: String? = null
        var closed = false

        val callbacks = V2StreamCallbacks(
            onPermissionDenied = { permMsg = it },
            onError = { errMsg = it },
            onConnectStage = { stageMsg = it },
            onClosed = { closed = true },
        )

        dispatchV2VideoSocketClosed(1008, "screen_recording_denied", callbacks)
        assertEquals("Screen Recording permission required on host.", permMsg)
        assertNull(errMsg)
        assertFalse(closed)

        permMsg = null
        dispatchV2VideoSocketClosed(1008, "unsupported_slot", callbacks)
        assertNull(permMsg)
        assertEquals("unsupported_slot", errMsg)
        assertFalse(closed)

        errMsg = null
        dispatchV2VideoSocketClosed(1008, "", callbacks)
        assertNull(permMsg)
        assertEquals("Connection rejected by remote host (1008)", errMsg)
        assertFalse(closed)

        errMsg = null
        dispatchV2VideoSocketClosed(1000, "", callbacks)
        assertNull(permMsg)
        assertNull(errMsg)
        assertTrue(closed)
    }
}
