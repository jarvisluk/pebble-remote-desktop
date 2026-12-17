package com.jarvislu.pebbleremotedesktop.data

import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class MeshPeerSyncTest {

    private val json = Json {
        ignoreUnknownKeys = true
        isLenient = true
        encodeDefaults = false
        explicitNulls = false
    }

    @Test
    fun decodesFullMeshPeersPayload() {
        val raw = """
            {
              "peers": [
                {
                  "id": "predator-a0c1",
                  "peerId": "predator-a0c1",
                  "deviceName": "predator",
                  "os": "linux",
                  "arch": "amd64",
                  "online": true,
                  "isSelf": false,
                  "hostUrl": "http://192.168.31.13:7890",
                  "desktopTarget": "host:predator-a0c1",
                  "source": "pebble-mesh",
                  "allowPeerView": true,
                  "allowPeerControl": true,
                  "joinedAt": "2026-12-16T19:22:06Z",
                  "lastSeenAt": "2026-12-16T19:22:06Z"
                }
              ]
            }
        """.trimIndent()

        val resp = json.decodeFromString<MeshPeersResponse>(raw)
        assertEquals(1, resp.peers.size)
        val peer = resp.peers.first()
        assertEquals("predator-a0c1", peer.id)
        assertEquals("predator-a0c1", peer.peerId)
        assertEquals("predator", peer.deviceName)
        assertEquals("linux", peer.os)
        assertEquals("amd64", peer.arch)
        assertTrue(peer.online)
        assertFalse(peer.isSelf)
        assertEquals("http://192.168.31.13:7890", peer.hostUrl)
        assertEquals("host:predator-a0c1", peer.desktopTarget)
        assertEquals("pebble-mesh", peer.source)
        assertTrue(peer.allowPeerView)
        assertTrue(peer.allowPeerControl)
    }

    @Test
    fun decodesLegacyMeshPeerWithoutOptionalFields() {
        val raw = """
            {
              "peers": [
                {
                  "id": "legacy-1",
                  "peerId": "legacy-peer",
                  "deviceName": "Old Host",
                  "os": "darwin",
                  "arch": "arm64",
                  "joinedAt": "2026-12-15T10:00:00Z"
                }
              ]
            }
        """.trimIndent()

        val resp = json.decodeFromString<MeshPeersResponse>(raw)
        assertEquals(1, resp.peers.size)
        val peer = resp.peers.first()
        assertEquals("legacy-1", peer.id)
        assertFalse(peer.online)
        assertFalse(peer.isSelf)
        assertEquals("", peer.hostUrl)
        assertEquals("", peer.desktopTarget)
        assertEquals("", peer.source)
        assertFalse(peer.allowPeerView)
        assertFalse(peer.allowPeerControl)
    }

    @Test
    fun filtersAndDeduplicatesSyncedMeshComputers() {
        val peers = listOf(
            // Self host (excluded by isSelf)
            MeshPeer(
                id = "mac-mini-01",
                peerId = "mac-mini-01",
                deviceName = "Mac Mini",
                os = "darwin",
                arch = "arm64",
                online = true,
                isSelf = true,
                hostUrl = "http://192.168.31.86:7890",
                source = "pebble-mesh",
            ),
            // Duplicate of active host by URL (trailing slash)
            MeshPeer(
                id = "mac-mini-dup",
                peerId = "mac-mini-dup",
                deviceName = "Mac Mini LAN",
                os = "darwin",
                online = true,
                hostUrl = "http://192.168.31.86:7890/",
            ),
            // Local Android phone (excluded by localPeerId & mobile-only)
            MeshPeer(
                id = "android-123456",
                peerId = "android-123456",
                deviceName = "Pixel 9",
                os = "android",
                arch = "arm64",
                online = true,
            ),
            // Another mobile phone (excluded as mobile-only)
            MeshPeer(
                id = "ios-999",
                peerId = "ios-999",
                deviceName = "iPhone",
                os = "ios",
                online = true,
            ),
            // Offline duplicate of predator
            MeshPeer(
                id = "predator-a0c1",
                peerId = "predator-a0c1",
                deviceName = "predator-stale",
                os = "linux",
                online = false,
                hostUrl = "",
            ),
            // Online predator (should win deduplication)
            MeshPeer(
                id = "predator-a0c1",
                peerId = "predator-a0c1",
                deviceName = "predator",
                os = "linux",
                arch = "amd64",
                online = true,
                hostUrl = "http://192.168.31.13:7890",
                desktopTarget = "host:predator-a0c1",
                source = "pebble-mesh",
            ),
            // Offline workstation without hostUrl yet (kept so user sees it & gets clear status on tap)
            MeshPeer(
                id = "win-studio",
                peerId = "win-studio",
                deviceName = "Studio PC",
                os = "windows",
                arch = "amd64",
                online = false,
                source = "pebble-mesh",
            ),
        )

        val result = filterSyncedMeshComputers(
            peers = peers,
            activeHostUrl = "http://192.168.31.86:7890",
            activeNodeId = "mac-mini-01",
            localPeerId = "android-123456",
        )

        assertEquals(2, result.size)
        assertEquals("predator", result[0].displayName)
        assertTrue(result[0].online)
        assertEquals("http://192.168.31.13:7890", result[0].normalizedHostUrl)
        assertEquals("Studio PC", result[1].displayName)
        assertFalse(result[1].online)
    }

    @Test
    fun cleansDeviceLabelAndFormatsOsBadgeAndDesktopTarget() {
        assertEquals("predator", cleanDeviceLabel("host:predator-a0c1"))
        assertEquals("predator", cleanDeviceLabel("predator-a0c1-5d43350874"))
        assertEquals("workstation-7", cleanDeviceLabel("workstation-7"))
        assertEquals("Mac-Mini", cleanDeviceLabel("Mac-Mini.local."))
        assertEquals("Mac Studio", cleanDeviceLabel("Mac Studio"))
        assertEquals("Mesh Computer", cleanDeviceLabel("host:"))

        assertEquals("macOS", formatOsBadge("darwin"))
        assertEquals("Linux", formatOsBadge("linux"))
        assertEquals("Windows", formatOsBadge("windows"))
        assertEquals("Android", formatOsBadge("android"))
        assertEquals("iOS", formatOsBadge("ios"))

        val peerWithTarget = MeshPeer(
            id = "predator-a0c1",
            peerId = "predator-a0c1",
            deviceName = "",
            os = "linux",
            desktopTarget = "host:predator-a0c1",
        )
        assertEquals("predator", peerWithTarget.displayName)
        assertEquals("Linux", peerWithTarget.osBadge)
        assertEquals("host:predator-a0c1", peerWithTarget.resolvedDesktopTarget)

        val peerFallbackTarget = MeshPeer(
            id = "workstation-7",
            peerId = "host:workstation-7",
            deviceName = "",
            os = "darwin",
            desktopTarget = "",
        )
        assertEquals("workstation-7", peerFallbackTarget.displayName)
        assertEquals("macOS", peerFallbackTarget.osBadge)
        assertEquals("host:workstation-7", peerFallbackTarget.resolvedDesktopTarget)
    }
}
