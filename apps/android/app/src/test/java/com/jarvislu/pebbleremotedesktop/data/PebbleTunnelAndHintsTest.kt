package com.jarvislu.pebbleremotedesktop.data

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PebbleTunnelAndHintsTest {

    @After
    fun tearDown() {
        PebbleTunnel.startTunnelOverride = null
        PebbleTunnel.stopTunnelOverride = null
    }

    @Test
    fun hintStoreExpiresEntriesAfter24HoursAndPromotesWinner() {
        var now = 1_000_000L
        val store = PebbleMeshHintStore(prefs = null, nowMs = { now })
        val key = "pebble://mesh/peer-a@192.168.1.10:4433"

        store.saveEntryHints(
            listOf(
                "pebble://mesh/peer-a@192.168.1.10:4433",
                "pebble://mesh/peer-a?relay=relay.example:443",
            ),
            key,
        )
        store.saveDirectHint("pebble://mesh/peer-a@[2001:db8::1]:4433", key)
        store.promoteEntryHint("pebble://mesh/peer-a?relay=relay.example:443", key)

        assertEquals(
            listOf(
                "pebble://mesh/peer-a?relay=relay.example:443",
                "pebble://mesh/peer-a@192.168.1.10:4433",
            ),
            store.entryHints(key),
        )
        assertEquals("pebble://mesh/peer-a@[2001:db8::1]:4433", store.directHint(key))

        now += PebbleTunnel.MESH_HINT_TTL_MS + 1L
        assertTrue(store.entryHints(key).isEmpty())
        assertNull(store.directHint(key))
    }

    @Test
    fun controllerPassesOnCellularAndRetriesOnceAfterTransientTimeout() {
        var now = 5_000_000L
        val store = PebbleMeshHintStore(prefs = null, nowMs = { now })
        val sourceUrl = "pebble://mesh/peer-1@192.168.1.50:4433?relay=relay.pebble.test:443"
        store.saveEntryHints(listOf("pebble://mesh/peer-1@10.0.0.2:4433"), sourceUrl)

        val capturedPayloads = mutableListOf<String>()
        var stopCalls = 0
        PebbleTunnel.stopTunnelOverride = { stopCalls++ }
        PebbleTunnel.startTunnelOverride = { specOrLink, _ ->
            capturedPayloads.add(specOrLink)
            if (capturedPayloads.size == 1) {
                """{"error":"dial udp timeout: i/o timeout"}"""
            } else {
                """{"url":"http://127.0.0.1:45123","token":"tok","matchedLink":"pebble://mesh/peer-1?relay=relay.pebble.test:443"}"""
            }
        }

        val controller = TunnelSessionController(
            hintStore = store,
            isCellularOnly = { true },
        )

        val loopback = controller.resolveEffectiveBaseUrlBlocking(sourceUrl, token = "tok")
        assertEquals("http://127.0.0.1:45123", loopback)
        assertEquals(2, capturedPayloads.size)
        assertEquals(1, stopCalls)

        val firstSpec = Json.parseToJsonElement(capturedPayloads[0]).jsonObject
        assertTrue(firstSpec["onCellular"]!!.jsonPrimitive.boolean)
        assertEquals(1500, firstSpec["directTimeoutMs"]!!.jsonPrimitive.int)
        assertEquals(180, firstSpec["staggerMs"]!!.jsonPrimitive.int)
        assertEquals(2, firstSpec["candidates"]!!.jsonArray.size)

        val secondSpec = Json.parseToJsonElement(capturedPayloads[1]).jsonObject
        assertTrue(secondSpec["onCellular"]!!.jsonPrimitive.boolean)
        // Transient timeout MUST NOT wipe cached entry hints or collapse candidates to 1.
        assertEquals(2, secondSpec["candidates"]!!.jsonArray.size)

        assertEquals(
            listOf(
                "pebble://mesh/peer-1?relay=relay.pebble.test:443",
                "pebble://mesh/peer-1@10.0.0.2:4433",
            ),
            store.entryHints(sourceUrl),
        )
        assertEquals("http://127.0.0.1:45123", controller.cachedLoopbackFor(sourceUrl))
    }

    @Test
    fun controllerDoesNotRetryOnAuthFailureAndPassesThroughHttpUrls() {
        val store = PebbleMeshHintStore(prefs = null)
        val controller = TunnelSessionController(
            hintStore = store,
            isCellularOnly = { false },
        )

        assertEquals(
            "http://192.168.1.8:7890",
            controller.resolveEffectiveBaseUrlBlocking("http://192.168.1.8:7890/"),
        )

        val hintKey = "pebble://mesh/peer-x@192.168.1.8:4433"
        val siblingEntry = "pebble://mesh/peer-x?relay=derp-304.pebble.test:443"
        val directIPv6 = "pebble://mesh/peer-x@[2001:db8::99]:4433"
        store.saveEntryHints(listOf(siblingEntry), hintKey)
        store.saveDirectHint(directIPv6, hintKey)

        var calls = 0
        PebbleTunnel.startTunnelOverride = { _, _ ->
            calls++
            """{"error":"401 unauthorized"}"""
        }
        val failed = runCatching {
            controller.resolveEffectiveBaseUrlBlocking(hintKey)
        }
        assertTrue(failed.isFailure)
        assertEquals(1, calls)
        assertFalse(PebbleTunnel.isRetryableTransientError(failed.exceptionOrNull()!!))
        // Single-peer 401 MUST NOT wipe sibling/direct IPv6 hints.
        assertEquals(listOf(siblingEntry), store.entryHints(hintKey))
        assertEquals(directIPv6, store.directHint(hintKey))
    }

    @Test
    fun parsesRelayOnlyJoinUriAndRacesMultiCandidateInvite() {
        val parsed = ParsedPairingUri.parse(
            "pebble://join?p=peer_abc&t=enr_9&r=relay.pebble.test:443&tc=node-x&n=Studio",
        ).getOrThrow()
        assertEquals("pebble://mesh/peer_abc?relay=relay.pebble.test%3A443&tailcat=node-x", parsed.hostUrl)
        val candidates = PebbleTunnel.buildCandidateLinks(parsed)
        assertEquals(2, candidates.size)
        assertTrue(candidates.all { PebbleTunnel.isTunnelUrl(it) })

        val store = PebbleMeshHintStore(prefs = null)
        val controller = TunnelSessionController(
            hintStore = store,
            isCellularOnly = { true },
        )
        PebbleTunnel.startTunnelOverride = { _, _ ->
            """{"url":"http://127.0.0.1:48001","token":"enr_9","matchedLink":"pebble://mesh/peer_abc?relay=relay.pebble.test%3A443&tailcat=node-x"}"""
        }

        val (effective, persisted) = controller.resolveJoinEndpointBlocking(parsed)
        assertEquals("http://127.0.0.1:48001", effective)
        assertEquals("pebble://mesh/peer_abc?relay=relay.pebble.test%3A443&tailcat=node-x", persisted)
        assertEquals(2, store.entryHints(persisted).size)
    }

    @Test
    fun isPrivateLanHttpUrlMatchesRfc1918AndDotLocalOnly() {
        assertTrue(PebbleTunnel.isPrivateLanHttpUrl("http://192.168.31.6:7890"))
        assertTrue(PebbleTunnel.isPrivateLanHttpUrl("http://10.0.0.5:7890"))
        assertTrue(PebbleTunnel.isPrivateLanHttpUrl("http://172.16.0.10:7890"))
        assertTrue(PebbleTunnel.isPrivateLanHttpUrl("http://luks-macbook-pro.local:7890"))
        assertFalse(PebbleTunnel.isPrivateLanHttpUrl("http://127.0.0.1:7890"))
        assertFalse(PebbleTunnel.isPrivateLanHttpUrl("http://localhost:7890"))
        assertFalse(PebbleTunnel.isPrivateLanHttpUrl("https://remote.pebble.example:7890"))
        assertFalse(PebbleTunnel.isPrivateLanHttpUrl("pebble://mesh/peer_abc?tailcat=tc1"))
    }
}
