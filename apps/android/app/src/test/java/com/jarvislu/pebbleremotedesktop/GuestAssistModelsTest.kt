package com.jarvislu.pebbleremotedesktop

import com.jarvislu.pebbleremotedesktop.data.GuestCapabilities
import com.jarvislu.pebbleremotedesktop.data.GuestErrorCodes
import com.jarvislu.pebbleremotedesktop.data.GuestPermissionMode
import com.jarvislu.pebbleremotedesktop.data.GuestSessionCreateRequest
import com.jarvislu.pebbleremotedesktop.data.GuestSessionResponse
import com.jarvislu.pebbleremotedesktop.data.GuestSessionState
import com.jarvislu.pebbleremotedesktop.data.GuestWireJson
import com.jarvislu.pebbleremotedesktop.data.RemoteApiException
import com.jarvislu.pebbleremotedesktop.data.computeGuestRemainingSeconds
import com.jarvislu.pebbleremotedesktop.data.formatGuestCode9
import com.jarvislu.pebbleremotedesktop.data.formatGuestCountdownMMSS
import com.jarvislu.pebbleremotedesktop.data.formatGuestSas6
import com.jarvislu.pebbleremotedesktop.data.guestErrorMessage
import com.jarvislu.pebbleremotedesktop.data.mapGuestError
import com.jarvislu.pebbleremotedesktop.data.normalizeGuestCode9
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant

class GuestAssistModelsTest {

    @Test
    fun defaultPermissionInvariantIsViewOnly() {
        assertEquals(GuestPermissionMode.VIEW_ONLY, GuestPermissionMode.DEFAULT)
        assertFalse(GuestPermissionMode.VIEW_ONLY.allowInput)
        assertTrue(GuestPermissionMode.FULL_CONTROL.allowInput)

        val defaultCaps = GuestCapabilities()
        assertTrue(defaultCaps.view)
        assertFalse(defaultCaps.allowInput)
        assertEquals(GuestPermissionMode.VIEW_ONLY, defaultCaps.permissionMode)

        val createReq = GuestSessionCreateRequest()
        assertFalse(createReq.allowInput)
        assertEquals(1800, createReq.ttlSec)
    }

    @Test
    fun parsesFullSnakeCaseSessionResponse() {
        val rawJson = """
            {
              "session_id": "gs_0123456789abcdef",
              "state": "waiting",
              "assist_code": "123456789",
              "formatted_code": "123 456 789",
              "invite_url": "https://host.example/guest?id=gs_0123",
              "sas_code": "654321",
              "formatted_sas": "654 321",
              "capabilities": {
                "view": true,
                "allow_input": false,
                "allow_clipboard": true,
                "allow_audio": false,
                "relay_only": true,
                "mask": 13
              },
              "expires_at": "2030-01-01T00:10:00Z",
              "ttl_sec": 600,
              "remaining_sec": 599,
              "paused_input": false,
              "screen_blackout": false,
              "owner_priority_preempted": false,
              "killed": false,
              "code": "",
              "error": ""
            }
        """.trimIndent()

        val resp = GuestWireJson.decodeFromString<GuestSessionResponse>(rawJson)
        assertEquals("gs_0123456789abcdef", resp.sessionId)
        assertEquals(GuestSessionState.WAITING, resp.mappedState)
        assertEquals("123456789", resp.assistCode)
        assertEquals("123 456 789", resp.formattedCode)
        assertEquals("https://host.example/guest?id=gs_0123", resp.inviteUrl)
        assertEquals("654321", resp.sasCode)
        assertEquals("654 321", resp.formattedSas)
        assertTrue(resp.capabilities.view)
        assertFalse(resp.capabilities.allowInput)
        assertTrue(resp.capabilities.allowClipboard)
        assertFalse(resp.capabilities.allowAudio)
        assertTrue(resp.capabilities.relayOnly)
        assertEquals(13, resp.capabilities.mask)
        assertEquals(GuestPermissionMode.VIEW_ONLY, resp.permissionMode)
        assertEquals(600, resp.ttlSec)
        assertEquals(599, resp.remainingSec)

        val domain = resp.toDomainSession()
        assertNotNull(domain)
        assertEquals("123 456 789", domain!!.displayCode)
        assertEquals("654 321", domain.displaySas)
    }

    @Test
    fun formatsAssistCode9AndSas6() {
        assertEquals("ABC123DEF", normalizeGuestCode9("abc-123 def!!"))
        assertEquals("ABC 123 DEF", formatGuestCode9("abc123def"))
        assertEquals("123 45", formatGuestCode9("12345"))
        assertEquals("12", formatGuestCode9("12"))
        assertEquals("654 321", formatGuestSas6("654321"))
        assertEquals("654 321", formatGuestSas6("654 321"))
        assertEquals("------", formatGuestSas6(""))
    }

    @Test
    fun mapsAllGoGuestStatesAccurately() {
        assertEquals(GuestSessionState.WAITING, GuestSessionResponse(state = "waiting").mappedState)
        assertEquals(GuestSessionState.PENDING_APPROVAL, GuestSessionResponse(state = "handshaking").mappedState)
        assertEquals(GuestSessionState.PENDING_APPROVAL, GuestSessionResponse(state = "pending_approval").mappedState)
        assertEquals(GuestSessionState.ACTIVE, GuestSessionResponse(state = "active").mappedState)
        assertEquals(
            GuestSessionState.PREEMPTED,
            GuestSessionResponse(state = "active", ownerPriorityPreempted = true).mappedState,
        )
        assertEquals(GuestSessionState.PAUSED, GuestSessionResponse(state = "paused_input").mappedState)
        assertEquals(GuestSessionState.PAUSED, GuestSessionResponse(state = "blackout", pausedInput = true).mappedState)
        assertEquals(GuestSessionState.ACTIVE, GuestSessionResponse(state = "blackout", pausedInput = false).mappedState)
        assertEquals(GuestSessionState.ENDED, GuestSessionResponse(state = "closed").mappedState)
        assertEquals(GuestSessionState.IDLE, GuestSessionResponse(state = "idle").mappedState)

        assertNull(GuestSessionResponse(sessionId = "gs_1", state = "idle").toDomainSession())
        assertNull(GuestSessionResponse(sessionId = "gs_1", state = "closed").toDomainSession())
        assertNull(GuestSessionResponse(sessionId = "", state = "active").toDomainSession())
    }

    @Test
    fun mapsAllTenGuestErrorCodes() {
        assertEquals(10, GuestErrorCodes.ALL.size)
        for (code in GuestErrorCodes.ALL) {
            val msg = guestErrorMessage(code)
            assertNotNull("Expected localized message for $code", msg)
            val mapped = mapGuestError(RemoteApiException("server error", 400, errorCode = code))
            assertEquals(code, mapped.code)
            assertEquals(msg, mapped.message)
        }
    }

    @Test
    fun computesRemainingSecondsAndFormatsCountdown() {
        val nowMs = Instant.parse("2030-01-01T00:00:00Z").toEpochMilli()
        assertEquals(95, computeGuestRemainingSeconds("2030-01-01T00:01:35Z", nowMs))
        assertEquals(0, computeGuestRemainingSeconds("2029-12-31T23:59:59Z", nowMs))
        assertEquals("01:35", formatGuestCountdownMMSS(95))
        assertEquals("00:00", formatGuestCountdownMMSS(-5))
    }
}
