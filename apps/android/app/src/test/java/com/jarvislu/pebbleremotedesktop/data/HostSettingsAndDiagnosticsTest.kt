package com.jarvislu.pebbleremotedesktop.data

import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class HostSettingsAndDiagnosticsTest {

    private val json = Json {
        ignoreUnknownKeys = true
        isLenient = true
        encodeDefaults = true
        explicitNulls = false
    }

    @Test
    fun roundTripsRemoteSettingsContractJson() {
        val raw = """
            {
              "defaultPreset": "high",
              "defaultFps": 60,
              "audioEnabled": true,
              "curtainEnabled": false,
              "allowPeerView": true,
              "allowPeerControl": false,
              "requireBiometricAutofill": true,
              "clipboardClearSeconds": 120
            }
        """.trimIndent()

        val decoded = json.decodeFromString<RemoteSettings>(raw)
        assertEquals("high", decoded.defaultPreset)
        assertEquals(60, decoded.defaultFps)
        assertTrue(decoded.audioEnabled)
        assertFalse(decoded.curtainEnabled)
        assertTrue(decoded.allowPeerView)
        assertFalse(decoded.allowPeerControl)
        assertTrue(decoded.requireBiometricAutofill)
        assertEquals(120, decoded.clipboardClearSeconds)

        val encoded = json.encodeToString(decoded)
        val redecoded = json.decodeFromString<RemoteSettings>(encoded)
        assertEquals(decoded, redecoded)
    }

    @Test
    fun decodesHostDiagnosticsContractJson() {
        val raw = """
            {
              "app": "pebble-remote-desktop",
              "version": "0.2.0",
              "hostname": "studio-mac",
              "os": "darwin",
              "arch": "arm64",
              "uptimeSeconds": 86460,
              "pebbleLinked": true,
              "pebbleDaemonReachable": true,
              "pairedPeerCount": 3,
              "activeInviteCount": 1,
              "vaultItemCount": 14,
              "auditEventCount": 27
            }
        """.trimIndent()

        val diag = json.decodeFromString<HostDiagnostics>(raw)
        assertEquals("pebble-remote-desktop", diag.app)
        assertEquals("0.2.0", diag.version)
        assertEquals("studio-mac", diag.hostname)
        assertEquals("darwin", diag.os)
        assertEquals("arm64", diag.arch)
        assertEquals(86460L, diag.uptimeSeconds)
        assertTrue(diag.pebbleLinked)
        assertTrue(diag.pebbleDaemonReachable)
        assertEquals(3, diag.pairedPeerCount)
        assertEquals(1, diag.activeInviteCount)
        assertEquals(14, diag.vaultItemCount)
        assertEquals(27, diag.auditEventCount)
    }

    @Test
    fun parsesThemeModeAndQualityPresetWireValues() {
        assertEquals(ThemeMode.System, ThemeMode.fromWire("system"))
        assertEquals(ThemeMode.Light, ThemeMode.fromWire("LIGHT"))
        assertEquals(ThemeMode.Dark, ThemeMode.fromWire("dark"))
        assertEquals(ThemeMode.System, ThemeMode.fromWire("unknown"))

        assertEquals(QualityPreset.Auto, QualityPreset.fromWire("auto"))
        assertEquals(QualityPreset.Low, QualityPreset.fromWire("low"))
        assertEquals(QualityPreset.Medium, QualityPreset.fromWire("medium"))
        assertEquals(QualityPreset.High, QualityPreset.fromWire("high"))
        assertEquals(QualityPreset.Ultra, QualityPreset.fromWire("ultra"))
        assertEquals(QualityPreset.Auto, QualityPreset.fromWire(null))
    }

    @Test
    fun streamSettingsDefaultTo60FpsAndAudioEnabled() {
        val remote = RemoteSettings()
        assertEquals(60, remote.defaultFps)
        assertTrue(remote.audioEnabled)

        val local = LocalAppSettings()
        assertEquals(60, local.defaultFps)
        assertTrue(local.audioEnabled)

        val decoded = json.decodeFromString<RemoteSettings>("{}")
        assertEquals(60, decoded.defaultFps)
        assertTrue(decoded.audioEnabled)
    }

    @Test
    fun hostInfoIdentifiesMacOSHostsOnly() {
        assertTrue(HostInfoResponse(os = "darwin").isMacOSHost)
        assertTrue(HostInfoResponse(os = "macOS").isMacOSHost)
        assertTrue(HostInfoResponse(os = "osx").isMacOSHost)
        assertFalse(HostInfoResponse(os = "windows").isMacOSHost)
        assertFalse(HostInfoResponse(os = "linux").isMacOSHost)
        assertFalse(HostInfoResponse(os = "").isMacOSHost)
    }
}
