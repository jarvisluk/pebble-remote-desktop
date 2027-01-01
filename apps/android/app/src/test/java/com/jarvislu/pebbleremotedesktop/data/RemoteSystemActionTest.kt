package com.jarvislu.pebbleremotedesktop.data

import okhttp3.Request
import okhttp3.WebSocket
import okio.ByteString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import sun.misc.Unsafe
import java.io.File
import java.util.concurrent.atomic.AtomicReference

class RemoteSystemActionTest {

    private class RecordingWebSocket : WebSocket {
        val sent = mutableListOf<String>()

        override fun request(): Request = Request.Builder().url("ws://localhost/control").build()

        override fun queueSize(): Long = 0L

        override fun send(text: String): Boolean {
            sent.add(text)
            return true
        }

        override fun send(bytes: ByteString): Boolean = false

        override fun close(code: Int, reason: String?): Boolean = true

        override fun cancel() = Unit
    }

    private fun allocateClient(ws: WebSocket?): RemoteClient {
        val unsafeField = Unsafe::class.java.getDeclaredField("theUnsafe")
        unsafeField.isAccessible = true
        val unsafe = unsafeField.get(null) as Unsafe
        val client = unsafe.allocateInstance(RemoteClient::class.java) as RemoteClient

        val wsField = RemoteClient::class.java.getDeclaredField("controlWebSocket")
        wsField.isAccessible = true
        wsField.set(client, AtomicReference<WebSocket?>(ws))
        return client
    }

    @Test
    fun sendSystemActionDispatchesSupportedGestures() {
        val fakeWs = RecordingWebSocket()
        val client = allocateClient(fakeWs)

        assertTrue(client.sendSystemAction("space_left"))
        assertTrue(client.sendSystemAction("mission_control"))
        assertTrue(client.sendSystemAction("space_right"))
        assertTrue(client.sendSystemAction("app_expose"))
        assertTrue(client.sendSystemAction("  mission_control  "))

        assertEquals(
            listOf(
                """{"type":"gesture","gesture":"space_left"}""",
                """{"type":"gesture","gesture":"mission_control"}""",
                """{"type":"gesture","gesture":"space_right"}""",
                """{"type":"gesture","gesture":"app_expose"}""",
                """{"type":"gesture","gesture":"mission_control"}""",
            ),
            fakeWs.sent,
        )
    }

    @Test
    fun sendSystemActionRejectsUnknownGestureAndDisconnectedSocket() {
        val disconnected = allocateClient(null)
        assertFalse(disconnected.sendSystemAction("space_left"))

        val fakeWs = RecordingWebSocket()
        val client = allocateClient(fakeWs)
        assertFalse(client.sendSystemAction(""))
        assertFalse(client.sendSystemAction("unknown_action"))
        assertFalse(client.sendSystemAction("space_left\";\"injected\":\"1"))
        assertTrue(fakeWs.sent.isEmpty())
    }

    @Test
    fun remoteAppStateAndScreenWireSpaceActionsAndReadOnlyGuard() {
        val appStateFile = File("src/main/java/com/jarvislu/pebbleremotedesktop/data/RemoteAppState.kt")
        val appStateSrc = appStateFile.readText()
        assertTrue(
            "RemoteAppState.sendRemoteSystemAction must guard isReadOnly",
            Regex("""fun sendRemoteSystemAction\(gesture: String\)\s*\{\s*if \(isReadOnly\) return\s*client\.sendSystemAction\(gesture\)""")
                .containsMatchIn(appStateSrc),
        )

        val screenFile = File("src/main/java/com/jarvislu/pebbleremotedesktop/ui/screens/RemoteDesktopScreen.kt")
        val screenSrc = screenFile.readText()
        assertTrue(screenSrc.contains(""""space_left" to PebbleI18n.t("desktop_space_left""""))
        assertTrue(screenSrc.contains(""""mission_control" to PebbleI18n.t("desktop_mission_control""""))
        assertTrue(screenSrc.contains(""""space_right" to PebbleI18n.t("desktop_space_right""""))
        assertTrue(screenSrc.contains("state.sendRemoteSystemAction(gesture)"))
        assertTrue(screenSrc.contains("""if (gesture == "mission_control")"""))
    }
}
