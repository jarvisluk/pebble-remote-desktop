package com.jarvislu.pebbleremotedesktop.data

import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class UpdateModelsTest {
    private val json = Json {
        ignoreUnknownKeys = true
        isLenient = true
    }

    @Test
    fun semVerNewer_handlesCoreAndPrerelease() {
        assertTrue(isSemVerNewer("1.2.0", "1.1.9"))
        assertTrue(isSemVerNewer("v2.0.0", "1.9.9"))
        assertFalse(isSemVerNewer("1.2.0", "1.2.0"))
        assertFalse(isSemVerNewer("1.1.0", "1.2.0"))
        assertTrue(isSemVerNewer("1.2.0", "1.2.0-beta.1"))
        assertFalse(isSemVerNewer("1.2.0-beta.1", "1.2.0"))
        assertTrue(isSemVerNewer("1.2.0-beta.2", "1.2.0-beta.1"))
    }

    @Test
    fun clientCompatibility_detectsOutdatedClient() {
        assertTrue(isClientBelowMinimumVersion("0.9.5", "1.0.0"))
        assertFalse(isClientBelowMinimumVersion("1.0.0", "1.0.0"))
        assertFalse(isClientBelowMinimumVersion("1.2.0", "1.0.0"))
        assertFalse(isClientBelowMinimumVersion("1.0.0", ""))
    }

    @Test
    fun pickAndroidApkAsset_prefersMatchingAbiThenUniversal() {
        val assets = listOf(
            UpdateAsset(name = "pebble-desktop-x86_64.apk", url = "https://example.com/x86.apk", platform = "android", arch = "x86_64"),
            UpdateAsset(name = "pebble-desktop-universal.apk", url = "https://example.com/uni.apk", platform = "android", arch = "universal"),
            UpdateAsset(name = "pebble-desktop-arm64-v8a.apk", url = "https://example.com/arm64.apk", platform = "android", arch = "arm64-v8a"),
            UpdateAsset(name = "pebble-desktop-macos.dmg", url = "https://example.com/mac.dmg", platform = "macos", arch = "arm64"),
        )
        assertEquals("pebble-desktop-arm64-v8a.apk", ApkSelfUpdater.pickAndroidApkAsset(assets, listOf("arm64-v8a"))?.name)
        assertEquals("pebble-desktop-universal.apk", ApkSelfUpdater.pickAndroidApkAsset(assets, listOf("armeabi-v7a"))?.name)
        assertNull(ApkSelfUpdater.pickAndroidApkAsset(emptyList(), listOf("arm64-v8a")))
    }

    @Test
    fun updateStatus_decodesFullContractPayload() {
        val raw = """
            {
              "currentVersion": "1.0.0",
              "state": "available",
              "hasUpdate": true,
              "latest": {
                "version": "1.1.0",
                "build": 42,
                "tag": "v1.1.0",
                "notes": "Bug fixes",
                "publishedAt": "2026-12-22T00:00:00Z",
                "htmlUrl": "https://github.com/jarvisluk/pebble-remote-desktop/releases/tag/v1.1.0",
                "assets": [],
                "compat": { "minClientVersion": "1.0.5", "minHostVersion": "1.0.0", "schemaVersion": 2 }
              },
              "checkedAt": "2026-12-22T01:00:00Z",
              "config": { "autoCheck": true, "autoApply": true, "autoFollowPeers": false, "channel": "prerelease", "interval": "6h" },
              "selfUpdateSupported": true,
              "progress": 65
            }
        """.trimIndent()
        val status = json.decodeFromString<UpdateStatus>(raw)
        assertEquals("1.0.0", status.currentVersion)
        assertEquals("available", status.state)
        assertTrue(status.hasUpdate)
        assertTrue(status.selfUpdateSupported)
        assertEquals(65, status.progress)
        assertNotNull(status.latest)
        assertEquals("1.0.5", status.latest?.compat?.minClientVersion)
        assertEquals("prerelease", status.config.channel)
        assertTrue(status.config.autoApply)
        assertFalse(status.config.autoFollowPeers)
    }
}
