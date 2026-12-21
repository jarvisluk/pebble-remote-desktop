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
        assertEquals("", parsed.meshId)
        assertEquals(1, parsed.meshSize)
    }

    @Test
    fun parsesMeshIdAndSizeLongAndShortParams() {
        val longUri = "pebble://pair?host=http%3A%2F%2F192.168.31.86%3A7890&token=tok_1&peer=p1&name=Mini&invite=inv_1&mesh=mesh_home_42&size=3"
        val longParsed = ParsedPairingUri.parse(longUri).getOrThrow()
        assertEquals("mesh_home_42", longParsed.meshId)
        assertEquals(3, longParsed.meshSize)

        val shortUri = "pebble://pair?host=192.168.31.86:7890&token=tok_2&invite=inv_2&m=mesh_lab_7&s=2"
        val shortParsed = ParsedPairingUri.parse(shortUri).getOrThrow()
        assertEquals("mesh_lab_7", shortParsed.meshId)
        assertEquals(2, shortParsed.meshSize)

        val invalidSizeUri = "pebble://pair?host=192.168.31.86:7890&token=tok_3&invite=inv_3&mesh=mesh_x&size=0"
        val clamped = ParsedPairingUri.parse(invalidSizeUri).getOrThrow()
        assertEquals("mesh_x", clamped.meshId)
        assertEquals(1, clamped.meshSize)
    }

    @Test
    fun resolvesPairingDirectionForAllCases() {
        // Same mesh (case-insensitive & trimmed)
        assertEquals(
            PairingDirection.SameMesh,
            resolvePairingDirection("mesh_ABC", 3, "  MESH_abc ", 2),
        )
        // Local standalone scanning standalone or multi-node target -> JoinTarget
        assertEquals(
            PairingDirection.JoinTarget,
            resolvePairingDirection("mesh_local", 1, "mesh_target", 1),
        )
        assertEquals(
            PairingDirection.JoinTarget,
            resolvePairingDirection("mesh_local", 0, "mesh_target", 4),
        )
        // Local multi-node scanning standalone target -> PullTarget
        assertEquals(
            PairingDirection.PullTarget,
            resolvePairingDirection("mesh_local", 2, "mesh_target", 1),
        )
        assertEquals(
            PairingDirection.PullTarget,
            resolvePairingDirection("mesh_local", 5, "", 0),
        )
        // Both multi-node in different meshes -> Choose
        assertEquals(
            PairingDirection.Choose,
            resolvePairingDirection("mesh_home", 2, "mesh_work", 3),
        )
        // Empty mesh IDs never falsely match SameMesh
        assertEquals(
            PairingDirection.Choose,
            resolvePairingDirection("", 2, "", 2),
        )
    }

    @Test
    fun rejectsWrongSchemeOrMissingParams() {
        assertTrue(ParsedPairingUri.parse("https://example.com/pair?host=1.2.3.4&token=t&invite=i").isFailure)
        assertTrue(ParsedPairingUri.parse("pebble://pair?host=http%3A%2F%2F192.168.31.86%3A7890").isFailure)
        assertTrue(ParsedPairingUri.parse("pebble://pair?token=tok_1&invite=inv_1").isFailure)
        assertTrue(ParsedPairingUri.parse("pebble://join?t=tok_only").isFailure)
    }

    @Test
    fun parsesCrossAppSchemesAndSingleAuthParam() {
        assertTrue(ParsedPairingUri.parse("pebble-mesh://pair?host=10.0.0.2:7890&invite=inv_9").isSuccess)
        assertTrue(ParsedPairingUri.parse("pebble-remote://pair?host=10.0.0.2:7890&token=tok_9").isSuccess)
        val join = ParsedPairingUri.parse("pebble://join?p=peer_abc&t=enr_1&a=192.168.1.10:3789&n=Mac%20Mini&m=mesh1&s=2").getOrThrow()
        assertEquals("peer_abc", join.peerId)
        assertEquals("enr_1", join.token)
        assertEquals("http://192.168.1.10:3789", join.hostUrl)
        assertEquals("Mac Mini", join.hostname)
        assertEquals("mesh1", join.meshId)
        assertEquals(2, join.meshSize)
        assertTrue(ParsedPairingUri.parse("bothub://join?p=peer_leg&t=enr_2&a=10.0.0.8:3789").isSuccess)
    }

    @Test
    fun parsesPebbleRemotePairingSchemeAndCanonicalMeshUrls() {
        val remoteRes = ParsedPairingUri.parse(
            "pebble-remote://pair?host=192.168.31.86:7890&token=tok_r&invite=inv_r",
        )
        assertTrue(remoteRes.isSuccess)
        assertEquals("http://192.168.31.86:7890", remoteRes.getOrThrow().hostUrl)

        assertEquals(
            "pebble://mesh/peer1@192.168.1.5:3789",
            normalizeMeshHostUrl("pebble://mesh/peer1@192.168.1.5:3789/"),
        )
        assertEquals(
            "mesh://peer1@192.168.1.5:3789",
            normalizeMeshHostUrl("mesh://peer1@192.168.1.5:3789/"),
        )
        assertEquals(
            "tailcat://connect/node-1",
            normalizeMeshHostUrl("tailcat://connect/node-1/"),
        )
        assertEquals(
            "pebble://mesh/peer1@192.168.1.5:3789?relay=relay.example:443",
            canonicalizeMeshUrl("mesh://peer1@192.168.1.5:3789?relay=relay.example:443"),
        )
        assertEquals(
            "pebble://mesh/peer1@192.168.1.5:3789?relay=relay.example:443",
            preferredUpgradedMeshAddress(
                currentAddress = "mesh://peer1@192.168.1.5:3789?relay=relay.example:443",
            ),
        )
        assertEquals(
            null,
            preferredUpgradedMeshAddress(
                currentAddress = "tailcat://connect/node-1",
                meshEntryLinks = listOf("pebble://mesh/peer1@192.168.1.5:3789"),
            ),
        )
        assertEquals(
            "pebble://mesh/peer1@192.168.1.5:3789?relay=relay.example:443",
            preferredUpgradedMeshAddress(
                currentAddress = "tailcat://connect/node-1",
                meshEntryLinks = listOf("mesh://peer1@192.168.1.5:3789?relay=relay.example:443"),
            ),
        )
    }
}
