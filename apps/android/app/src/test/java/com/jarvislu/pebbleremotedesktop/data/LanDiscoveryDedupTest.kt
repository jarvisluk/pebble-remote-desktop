package com.jarvislu.pebbleremotedesktop.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class LanDiscoveryDedupTest {
    @Test
    fun stripsBonjourConflictSuffixes() {
        assertEquals("Junrongs-Mac-mini", stripBonjourConflictSuffix("Junrongs-Mac-mini (2)"))
        assertEquals("Junrongs-Mac-mini", stripBonjourConflictSuffix("Junrongs-Mac-mini (3) (2)"))
        assertEquals("Mac Studio", stripBonjourConflictSuffix("Mac Studio"))
        assertEquals("workstation-7", stripBonjourConflictSuffix("workstation-7"))
    }

    @Test
    fun deduplicatesRemoteAndLegacyServicesAndIncludesPebbleMesh() {
        val hosts = listOf(
            DiscoveredLanHost(
                serviceName = "predator",
                hostAddress = "192.168.31.13",
                port = 7890,
                serviceType = "_pebble-desktop._tcp.",
                hostname = "predator",
                peerId = "peer-predator",
            ),
            DiscoveredLanHost(
                serviceName = "predator",
                hostAddress = "192.168.31.13",
                port = 7890,
                serviceType = "_pebble-remote._tcp.",
                hostname = "predator",
                peerId = "peer-predator",
            ),
            DiscoveredLanHost(
                serviceName = "Junrongs-Mac-mini (2)",
                hostAddress = "192.168.31.86",
                port = 7890,
                serviceType = "_pebble-desktop._tcp.",
                hostname = "Junrongs-Mac-mini (2).local",
            ),
            DiscoveredLanHost(
                serviceName = "Junrongs-Mac-mini",
                hostAddress = "192.168.31.86",
                port = 7890,
                serviceType = "_pebble-remote._tcp.",
                hostname = "Junrongs-Mac-mini.local",
                peerId = "30c02bfeee01",
            ),
            DiscoveredLanHost(
                serviceName = "Junrongs-Mac-mini",
                hostAddress = "192.168.31.86",
                port = 3789,
                serviceType = "_pebble._tcp.",
                hostname = "Junrongs-Mac-mini",
                peerId = "30c02bfeee01",
            ),
            DiscoveredLanHost(
                serviceName = "Luks-MacBook-Pro",
                hostAddress = "192.168.31.88",
                port = 63223,
                serviceType = "_pebble._tcp.",
                hostname = "Luks-MacBook-Pro",
                peerId = "peer-macbook",
            ),
            DiscoveredLanHost(
                serviceName = "Printer",
                hostAddress = "192.168.31.99",
                port = 80,
                serviceType = "_http._tcp.",
                hostname = "Printer",
            ),
        )

        val deduped = LanDiscoveryManager.deduplicateHosts(hosts)
        assertEquals(3, deduped.size)
        assertEquals("Junrongs-Mac-mini", deduped[0].displayName)
        assertEquals("_pebble-remote._tcp.", deduped[0].serviceType)
        assertEquals("30c02bfeee01", deduped[0].peerId)
        assertEquals("Luks-MacBook-Pro", deduped[1].displayName)
        assertEquals("_pebble._tcp.", deduped[1].serviceType)
        assertEquals("predator", deduped[2].displayName)
        assertEquals("_pebble-remote._tcp.", deduped[2].serviceType)
        assertTrue(deduped.none { it.serviceType.contains("_http._tcp") })
    }
}
