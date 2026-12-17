package com.jarvislu.pebbleremotedesktop.data

import android.content.SharedPreferences
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class SecureStorageTest {

    private class InMemorySharedPreferences : SharedPreferences {
        private val map = LinkedHashMap<String, Any?>()

        override fun getAll(): MutableMap<String, *> = HashMap(map)
        override fun getString(key: String, defValue: String?): String? = map[key] as? String ?: defValue
        @Suppress("UNCHECKED_CAST")
        override fun getStringSet(key: String, defValues: MutableSet<String>?): MutableSet<String>? =
            map[key] as? MutableSet<String> ?: defValues
        override fun getInt(key: String, defValue: Int): Int = map[key] as? Int ?: defValue
        override fun getLong(key: String, defValue: Long): Long = map[key] as? Long ?: defValue
        override fun getFloat(key: String, defValue: Float): Float = map[key] as? Float ?: defValue
        override fun getBoolean(key: String, defValue: Boolean): Boolean = map[key] as? Boolean ?: defValue
        override fun contains(key: String): Boolean = map.containsKey(key)

        override fun edit(): SharedPreferences.Editor = object : SharedPreferences.Editor {
            private val pending = LinkedHashMap<String, Any?>()
            private val removals = HashSet<String>()
            private var clearAll = false

            override fun putString(key: String, value: String?): SharedPreferences.Editor = apply { pending[key] = value }
            override fun putStringSet(key: String, values: MutableSet<String>?): SharedPreferences.Editor = apply { pending[key] = values }
            override fun putInt(key: String, value: Int): SharedPreferences.Editor = apply { pending[key] = value }
            override fun putLong(key: String, value: Long): SharedPreferences.Editor = apply { pending[key] = value }
            override fun putFloat(key: String, value: Float): SharedPreferences.Editor = apply { pending[key] = value }
            override fun putBoolean(key: String, value: Boolean): SharedPreferences.Editor = apply { pending[key] = value }
            override fun remove(key: String): SharedPreferences.Editor = apply { removals.add(key) }
            override fun clear(): SharedPreferences.Editor = apply { clearAll = true }

            override fun commit(): Boolean {
                apply()
                return true
            }

            override fun apply() {
                if (clearAll) map.clear()
                removals.forEach { map.remove(it) }
                pending.forEach { (k, v) ->
                    if (v == null) map.remove(k) else map[k] = v
                }
            }
        }

        override fun registerOnSharedPreferenceChangeListener(listener: SharedPreferences.OnSharedPreferenceChangeListener?) = Unit
        override fun unregisterOnSharedPreferenceChangeListener(listener: SharedPreferences.OnSharedPreferenceChangeListener?) = Unit
    }

    private class FakeAeadCipher : SecureValueCipher {
        override fun encrypt(plaintext: String): String =
            if (plaintext.isEmpty()) "" else "enc:${plaintext.reversed()}"

        override fun decrypt(ciphertext: String): String? =
            if (ciphertext.startsWith("enc:")) ciphertext.removePrefix("enc:").reversed() else null
    }

    @Test
    fun encryptsSessionTokenScopedPerHostAndNeverStoresPlaintext() {
        val securePrefs = InMemorySharedPreferences()
        val storage = SecureStorage(securePrefs, legacyPrefs = null, cipher = FakeAeadCipher())

        storage.saveActiveHostUrl("http://192.168.1.10:7890")
        storage.saveSessionToken("tok_secret_host_a", "http://192.168.1.10:7890/")
        storage.saveSessionToken("tok_secret_host_b", "192.168.1.20:7890")

        assertEquals("tok_secret_host_a", storage.getSessionToken("http://192.168.1.10:7890"))
        assertEquals("tok_secret_host_b", storage.getSessionToken("http://192.168.1.20:7890"))
        // Unpaired host must NEVER receive another host's token (no global fallback).
        assertEquals("", storage.getSessionToken("http://192.168.1.99:7890"))

        val rawStored = securePrefs.all.values.filterIsInstance<String>()
        assertFalse(rawStored.any { it.contains("tok_secret_host_a") || it.contains("tok_secret_host_b") })
        assertTrue(rawStored.any { it.startsWith("enc:") })
    }

    @Test
    fun migratesLegacyPlaintextTokenAndScrubsLegacyPrefs() {
        val securePrefs = InMemorySharedPreferences()
        val legacyPrefs = InMemorySharedPreferences()
        legacyPrefs.edit()
            .putString("mesh_session_token", "legacy_token_abc")
            .putString("host_url", "192.168.10.20:7890")
            .putString("mesh_peer_id", "android-legacy123")
            .putString("mesh_id", "mesh-01")
            .apply()

        val storage = SecureStorage(securePrefs, legacyPrefs, FakeAeadCipher())

        assertEquals("legacy_token_abc", storage.getSessionToken())
        assertEquals("http://192.168.10.20:7890", storage.getActiveHostUrl())
        assertEquals("android-legacy123", storage.getOrCreateLocalPeerId())
        assertEquals("mesh-01", storage.getMeshId())
        assertEquals(1, storage.getSavedHosts().size)
        assertEquals("http://192.168.10.20:7890", storage.getSavedHosts().first().url)

        // Plaintext token must be removed from legacy SharedPreferences
        assertNull(legacyPrefs.getString("mesh_session_token", null))
    }

    @Test
    fun managesMultiHostListWithDeduplicationAndRemoval() {
        val securePrefs = InMemorySharedPreferences()
        val storage = SecureStorage(securePrefs, legacyPrefs = null, cipher = FakeAeadCipher())

        storage.upsertHost(SavedHost(id = "h1", name = "Work Mac", url = "http://10.0.0.5:7890/"))
        storage.upsertHost(SavedHost(id = "h2", name = "Linux Box", url = "10.0.0.8:7890"))
        // Updating same URL deduplicates rather than adding duplicate
        storage.upsertHost(SavedHost(id = "h3", name = "Work Mac Renamed", url = "http://10.0.0.5:7890"))

        val hosts = storage.getSavedHosts()
        assertEquals(2, hosts.size)
        assertEquals("Work Mac Renamed", hosts[0].name)
        assertEquals("http://10.0.0.5:7890", hosts[0].url)
        assertEquals("http://10.0.0.8:7890", hosts[1].url)

        // Raw saved hosts in prefs must be encrypted
        val raw = securePrefs.getString("enc_saved_hosts", "").orEmpty()
        assertTrue(raw.startsWith("enc:"))
        assertNotEquals(-1, raw.length)

        val afterRemove = storage.removeHost(hosts[0].id)
        assertEquals(1, afterRemove.size)
        assertEquals("Linux Box", afterRemove[0].name)
    }

    @Test
    fun persistsLocalSettingsAndMergesRemoteSettings() {
        val securePrefs = InMemorySharedPreferences()
        val storage = SecureStorage(securePrefs, legacyPrefs = null, cipher = FakeAeadCipher())

        val initial = LocalAppSettings(
            defaultPreset = "high",
            defaultFps = 60,
            defaultTouchMode = "trackpad",
            trackpadSensitivity = 1.8f,
            audioEnabled = true,
            curtainEnabled = true,
            requireBiometricLock = true,
            clipboardClearSeconds = 30,
            screenSecurityEnabled = true,
            themeMode = "light",
            dynamicColorEnabled = false,
        )
        storage.saveLocalSettings(initial)
        assertEquals(initial, storage.getLocalSettings())

        val merged = initial.mergeRemote(
            RemoteSettings(
                defaultPreset = "ultra",
                defaultFps = 30,
                audioEnabled = false,
                curtainEnabled = true,
                requireBiometricAutofill = false,
                clipboardClearSeconds = 120,
            ),
        )
        assertEquals("ultra", merged.defaultPreset)
        assertEquals(30, merged.defaultFps)
        assertFalse(merged.audioEnabled)
        assertTrue(merged.curtainEnabled)
        // Biometric lock is strictly local-only and must not be overwritten by remote /api/settings
        assertTrue(merged.requireBiometricLock)
        assertEquals(120, merged.clipboardClearSeconds)
        // Local-only UI fields stay untouched
        assertEquals("light", merged.themeMode)
        assertEquals("trackpad", merged.defaultTouchMode)
        assertEquals(1.8f, merged.trackpadSensitivity, 0.001f)

        // Remote settings payload never pushes local biometric lock
        val remotePayload = initial.toRemoteSettings()
        assertFalse(remotePayload.requireBiometricAutofill)
    }

    @Test
    fun biometricLockDefaultsToFalseEvenWithLegacySyncedJson() {
        val securePrefs = InMemorySharedPreferences()
        // Simulate legacy JSON where requireBiometricLock=true was synced from remote
        securePrefs.edit()
            .putString("local_app_settings", """{"requireBiometricLock":true,"defaultFps":60}""")
            .apply()
        val storage = SecureStorage(securePrefs, legacyPrefs = null, cipher = FakeAeadCipher())

        assertFalse(storage.isBiometricLockEnabled())
        assertFalse(storage.getLocalSettings().requireBiometricLock)
        assertEquals(60, storage.getLocalSettings().defaultFps)

        storage.setBiometricLockEnabled(true)
        assertTrue(storage.isBiometricLockEnabled())
        assertTrue(storage.getLocalSettings().requireBiometricLock)
    }

    @Test
    fun biometricSessionCacheHonorsFiveMinuteWindowAndInvalidation() {
        var fakeNow = 1_000_000L
        BiometricSessionCache.clockMs = { fakeNow }
        try {
            BiometricSessionCache.invalidate()
            assertFalse(BiometricSessionCache.isUnlocked())
            assertEquals(0L, BiometricSessionCache.remainingMs())

            BiometricSessionCache.markUnlocked()
            assertTrue(BiometricSessionCache.isUnlocked())
            assertEquals(5L * 60L * 1000L, BiometricSessionCache.remainingMs())

            // Still unlocked after 4m59s
            fakeNow += 4L * 60L * 1000L + 59_000L
            assertTrue(BiometricSessionCache.isUnlocked())
            assertEquals(1_000L, BiometricSessionCache.remainingMs())

            // Expires at 5m00s
            fakeNow += 1_000L
            assertFalse(BiometricSessionCache.isUnlocked())
            assertEquals(0L, BiometricSessionCache.remainingMs())

            // Invalidate resets immediately (simulating ON_STOP backgrounding)
            BiometricSessionCache.markUnlocked()
            assertTrue(BiometricSessionCache.isUnlocked())
            BiometricSessionCache.invalidate()
            assertFalse(BiometricSessionCache.isUnlocked())
        } finally {
            BiometricSessionCache.invalidate()
            BiometricSessionCache.clockMs = { System.currentTimeMillis() }
        }
    }

    @Test
    fun clearNetworkCredentialsPreservesLocalPreferences() {
        val securePrefs = InMemorySharedPreferences()
        val storage = SecureStorage(securePrefs, legacyPrefs = null, cipher = FakeAeadCipher())

        val peerId = storage.getOrCreateLocalPeerId()
        storage.saveMeshSession("mesh-42", "tok-secret-999")
        storage.saveActiveHostUrl("http://192.168.1.10:7890")
        storage.upsertHost(SavedHost(id = "h1", name = "Mac Mini", url = "http://192.168.1.10:7890"))
        storage.saveLocalSettings(LocalAppSettings(defaultFps = 60, requireBiometricLock = true, themeMode = "dark"))

        storage.clearNetworkCredentials()

        assertEquals("", storage.getSessionToken())
        assertEquals("", storage.getMeshId())
        assertEquals("", storage.getActiveHostUrl())
        assertTrue(storage.getSavedHosts().isEmpty())
        // Local preferences and stable peer ID must remain intact
        assertEquals(peerId, storage.getOrCreateLocalPeerId())
        assertEquals(60, storage.getLocalSettings().defaultFps)
        assertTrue(storage.getLocalSettings().requireBiometricLock)
        assertEquals("dark", storage.getLocalSettings().themeMode)
    }
}
