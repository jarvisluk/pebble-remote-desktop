package com.jarvislu.pebbleremotedesktop.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ParsedPairingUriTest {

    @Test
    fun parsesValidPebblePairingUri() {
        val raw = "pebble://pair?host=http%3A%2F%2F192.168.31.86%3A7890&token=tok_abc123&peer=node-macmini&name=Junrongs%20Mac%20mini&invite=inv_001"
        val res = ParsedPairingUri.parse(raw)
        assertTrue(res.isSuccess)
        val parsed = res.getOrThrow()
        assertEquals("http://192.168.31.86:7890", parsed.hostUrl)
        assertEquals("tok_abc123", parsed.token)
        assertEquals("node-macmini", parsed.peerId)
        assertEquals("Junrongs Mac mini", parsed.hostname)
        assertEquals("inv_001", parsed.inviteId)
    }

    @Test
    fun rejectsWrongSchemeOrMissingParams() {
        assertTrue(ParsedPairingUri.parse("https://example.com/pair?host=1.2.3.4&token=t&invite=i").isFailure)
        assertTrue(ParsedPairingUri.parse("pebble://pair?host=http%3A%2F%2F192.168.31.86%3A7890&invite=inv_1").isFailure)
        assertTrue(ParsedPairingUri.parse("pebble://pair?host=http%3A%2F%2F192.168.31.86%3A7890&token=tok_1").isFailure)
    }
}
