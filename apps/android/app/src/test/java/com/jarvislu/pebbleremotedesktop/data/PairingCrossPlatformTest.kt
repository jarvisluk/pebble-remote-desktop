package com.jarvislu.pebbleremotedesktop.data

import com.jarvislu.pebbleremotedesktop.MainActivity
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PairingCrossPlatformTest {

    @Test
    fun extractPairingUriAcceptsAllCrossPlatformSchemesAndRejectsMalformed() {
        val accepted = listOf(
            "pebble://pair?host=http%3A%2F%2F192.168.31.86%3A7890&token=tok_1&invite=inv_1",
            "pebble://pair/v2?exp=1800000300&fp=0123456789abcdef&sid=s1",
            "pebble://join?p=peer1&t=enr1&a=192.168.1.5:3789",
            "pebble://mesh/peer1@192.168.1.5:43237",
            "pebble-remote://pair?host=10.0.0.12:7890&token=tok_r",
            "pebble-mesh://pair?host=10.0.0.2:7890&invite=inv_m",
            "bothub://join?p=peer_leg&t=enr_leg&a=10.0.0.8:3789",
            "mesh://peer1@192.168.1.5:43237",
            "tailcat://connect/tc-home?port=3789",
        )
        for (uri in accepted) {
            assertNotNull("Expected accepted deep link: $uri", MainActivity.extractPairingUriFromString(uri))
        }

        val rejected = listOf(
            null,
            "",
            "   ",
            "javascript:alert(1)",
            "https://example.com/pair?host=http://10.0.0.1&token=abc",
            "pebble://unknown?host=http://10.0.0.1&token=abc",
            "bothub://settings",
        )
        for (uri in rejected) {
            assertNull("Expected rejected deep link: $uri", MainActivity.extractPairingUriFromString(uri))
        }
    }

    @Test
    fun parsedPairingUriHandlesAllGoldenPairV1AndJoinVariants() {
        val pairFull = ParsedPairingUri.parse(
            "pebble://pair?host=http%3A%2F%2F192.168.31.86%3A7890&token=tok_abc123&peer=node-macmini&name=Junrongs%20Mac%20mini&invite=inv_001&mesh=mesh_home_42&size=3",
        )
        assertTrue(pairFull.isSuccess)
        val p = pairFull.getOrThrow()
        assertEquals("http://192.168.31.86:7890", p.hostUrl)
        assertEquals("tok_abc123", p.token)
        assertEquals("inv_001", p.inviteId)
        assertEquals("mesh_home_42", p.meshId)
        assertEquals(3, p.meshSize)

        val joinBothub = ParsedPairingUri.parse(
            "bothub://join?p=abcdef0123456789&t=enr_legacy&a=10.0.0.8:3789&n=Predator",
        )
        assertTrue(joinBothub.isSuccess)
        assertEquals("abcdef0123456789", joinBothub.getOrThrow().peerId)
        assertEquals("http://10.0.0.8:3789", joinBothub.getOrThrow().hostUrl)
    }
}
