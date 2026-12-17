package com.jarvislu.pebbleremotedesktop.data

import android.content.Context
import android.content.SharedPreferences
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import java.security.KeyStore
import java.util.UUID
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * Abstraction for symmetric AEAD encryption so storage logic can be unit-tested on JVM
 * while production uses Android Keystore (`AES/GCM/NoPadding`).
 */
interface SecureValueCipher {
    fun encrypt(plaintext: String): String
    fun decrypt(ciphertext: String): String?
}

class AndroidKeystoreCipher(
    private val keyAlias: String = KEY_ALIAS,
) : SecureValueCipher {

    companion object {
        private const val ANDROID_KEYSTORE = "AndroidKeyStore"
        private const val KEY_ALIAS = "pebble_remote_desktop_aes_gcm_v1"
        private const val TRANSFORMATION = "AES/GCM/NoPadding"
        private const val GCM_IV_BYTES = 12
        private const val GCM_TAG_BITS = 128
        private const val PREFIX = "v1:"
    }

    private fun getOrCreateKey(): SecretKey {
        val ks = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
        val existing = ks.getKey(keyAlias, null) as? SecretKey
        if (existing != null) return existing

        val keyGen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, ANDROID_KEYSTORE)
        val spec = KeyGenParameterSpec.Builder(
            keyAlias,
            KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
        )
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .build()
        keyGen.init(spec)
        return keyGen.generateKey()
    }

    override fun encrypt(plaintext: String): String {
        if (plaintext.isEmpty()) return ""
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, getOrCreateKey())
        val iv = cipher.iv
        val encrypted = cipher.doFinal(plaintext.toByteArray(Charsets.UTF_8))
        val combined = ByteArray(iv.size + encrypted.size)
        System.arraycopy(iv, 0, combined, 0, iv.size)
        System.arraycopy(encrypted, 0, combined, iv.size, encrypted.size)
        return PREFIX + Base64.encodeToString(combined, Base64.NO_WRAP)
    }

    override fun decrypt(ciphertext: String): String? {
        if (ciphertext.isEmpty()) return ""
        if (!ciphertext.startsWith(PREFIX)) return null
        return runCatching {
            val raw = Base64.decode(ciphertext.removePrefix(PREFIX), Base64.NO_WRAP)
            if (raw.size <= GCM_IV_BYTES) return null
            val iv = raw.copyOfRange(0, GCM_IV_BYTES)
            val body = raw.copyOfRange(GCM_IV_BYTES, raw.size)
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.DECRYPT_MODE, getOrCreateKey(), GCMParameterSpec(GCM_TAG_BITS, iv))
            String(cipher.doFinal(body), Charsets.UTF_8)
        }.getOrNull()
    }
}

/**
 * Encrypted storage backed by Android Keystore (`AES/GCM/NoPadding`) for sensitive
 * session tokens and multi-host profiles, plus non-sensitive UI/streaming preferences.
 * Automatically migrates and removes legacy plaintext tokens from `pebble_remote_desktop_prefs`.
 */
class SecureStorage(
    private val securePrefs: SharedPreferences,
    private val legacyPrefs: SharedPreferences?,
    private val cipher: SecureValueCipher,
) {
    constructor(context: Context) : this(
        securePrefs = context.applicationContext.getSharedPreferences(SECURE_PREFS_NAME, Context.MODE_PRIVATE),
        legacyPrefs = context.applicationContext.getSharedPreferences(LEGACY_PREFS_NAME, Context.MODE_PRIVATE),
        cipher = AndroidKeystoreCipher(),
    )

    companion object {
        const val SECURE_PREFS_NAME = "pebble_remote_secure_prefs"
        const val LEGACY_PREFS_NAME = "pebble_remote_desktop_prefs"

        private const val KEY_ENC_SESSION_TOKEN = "enc_mesh_session_token"
        private const val KEY_ENC_SAVED_HOSTS = "enc_saved_hosts"
        private const val KEY_ACTIVE_HOST_URL = "active_host_url"
        private const val KEY_MESH_PEER_ID = "mesh_peer_id"
        private const val KEY_MESH_ID = "mesh_id"
        private const val KEY_LOCAL_SETTINGS = "local_app_settings"
        private const val KEY_LOCAL_BIOMETRIC_LOCK = "local_biometric_lock_enabled"
        private const val KEY_MIGRATED_V1 = "migrated_legacy_v1"

        private const val LEGACY_KEY_HOST_URL = "host_url"
        private const val LEGACY_KEY_PEER_ID = "mesh_peer_id"
        private const val LEGACY_KEY_SESSION_TOKEN = "mesh_session_token"
        private const val LEGACY_KEY_MESH_ID = "mesh_id"
    }

    private val json = Json {
        ignoreUnknownKeys = true
        isLenient = true
        encodeDefaults = true
        explicitNulls = false
    }

    init {
        migrateLegacyIfNeeded()
    }

    private fun migrateLegacyIfNeeded() {
        val legacy = legacyPrefs ?: return
        if (securePrefs.getBoolean(KEY_MIGRATED_V1, false)) return

        val legacyToken = legacy.getString(LEGACY_KEY_SESSION_TOKEN, "").orEmpty()
        val legacyHost = legacy.getString(LEGACY_KEY_HOST_URL, "").orEmpty().trim()
        val legacyPeerId = legacy.getString(LEGACY_KEY_PEER_ID, "").orEmpty().trim()
        val legacyMeshId = legacy.getString(LEGACY_KEY_MESH_ID, "").orEmpty().trim()

        if (legacyToken.isNotBlank() && getSessionToken().isBlank()) {
            saveSessionToken(legacyToken)
        }
        if (legacyPeerId.isNotBlank() && securePrefs.getString(KEY_MESH_PEER_ID, null).isNullOrBlank()) {
            securePrefs.edit().putString(KEY_MESH_PEER_ID, legacyPeerId).apply()
        }
        if (legacyMeshId.isNotBlank() && securePrefs.getString(KEY_MESH_ID, null).isNullOrBlank()) {
            securePrefs.edit().putString(KEY_MESH_ID, legacyMeshId).apply()
        }
        if (legacyHost.isNotBlank() && getActiveHostUrl().isBlank()) {
            val normalized = normalizeMeshHostUrl(legacyHost)
            if (normalized.isNotBlank()) {
                saveActiveHostUrl(normalized)
                upsertHost(
                    SavedHost(
                        id = UUID.randomUUID().toString(),
                        name = hostDisplayLabel(normalized),
                        url = normalized,
                    ),
                )
            }
        }

        // Scrub plaintext token from legacy SharedPreferences immediately
        legacy.edit()
            .remove(LEGACY_KEY_SESSION_TOKEN)
            .apply()
        securePrefs.edit().putBoolean(KEY_MIGRATED_V1, true).apply()
    }

    fun getSessionToken(): String {
        val enc = securePrefs.getString(KEY_ENC_SESSION_TOKEN, "").orEmpty()
        if (enc.isBlank()) return ""
        return cipher.decrypt(enc).orEmpty()
    }

    fun saveSessionToken(token: String) {
        val clean = token.trim()
        if (clean.isEmpty()) {
            securePrefs.edit().remove(KEY_ENC_SESSION_TOKEN).apply()
            return
        }
        val enc = runCatching { cipher.encrypt(clean) }.getOrDefault("")
        if (enc.isNotEmpty()) {
            securePrefs.edit().putString(KEY_ENC_SESSION_TOKEN, enc).apply()
        }
    }

    fun getMeshId(): String = securePrefs.getString(KEY_MESH_ID, "").orEmpty()

    fun saveMeshSession(meshId: String, sessionToken: String) {
        securePrefs.edit().putString(KEY_MESH_ID, meshId.trim()).apply()
        if (sessionToken.isNotBlank()) {
            saveSessionToken(sessionToken)
        }
    }

    fun getOrCreateLocalPeerId(): String {
        val existing = securePrefs.getString(KEY_MESH_PEER_ID, null)
        if (!existing.isNullOrBlank()) return existing
        val created = "android-${UUID.randomUUID().toString().replace("-", "").take(12)}"
        securePrefs.edit().putString(KEY_MESH_PEER_ID, created).apply()
        return created
    }

    fun getActiveHostUrl(): String =
        normalizeMeshHostUrl(securePrefs.getString(KEY_ACTIVE_HOST_URL, "").orEmpty())

    fun saveActiveHostUrl(raw: String): String {
        val normalized = normalizeMeshHostUrl(raw)
        securePrefs.edit().putString(KEY_ACTIVE_HOST_URL, normalized).apply()
        return normalized
    }

    fun getSavedHosts(): List<SavedHost> {
        val enc = securePrefs.getString(KEY_ENC_SAVED_HOSTS, "").orEmpty()
        if (enc.isBlank()) return emptyList()
        val decoded = cipher.decrypt(enc).orEmpty()
        if (decoded.isBlank()) return emptyList()
        return runCatching { json.decodeFromString<List<SavedHost>>(decoded) }.getOrDefault(emptyList())
    }

    fun saveHosts(hosts: List<SavedHost>) {
        val deduped = hosts.distinctBy { normalizeMeshHostUrl(it.url).lowercase() }
        val payload = json.encodeToString(deduped)
        val enc = runCatching { cipher.encrypt(payload) }.getOrDefault("")
        if (enc.isNotEmpty()) {
            securePrefs.edit().putString(KEY_ENC_SAVED_HOSTS, enc).apply()
        }
    }

    fun upsertHost(host: SavedHost): List<SavedHost> {
        val normUrl = normalizeMeshHostUrl(host.url)
        if (normUrl.isBlank()) return getSavedHosts()
        val existing = getSavedHosts().toMutableList()
        val idx = existing.indexOfFirst {
            it.id == host.id || normalizeMeshHostUrl(it.url).equals(normUrl, ignoreCase = true)
        }
        val clean = host.copy(
            id = host.id.ifBlank { UUID.randomUUID().toString() },
            name = host.name.trim().ifBlank { hostDisplayLabel(normUrl) },
            url = normUrl,
        )
        if (idx >= 0) {
            existing[idx] = clean
        } else {
            existing.add(clean)
        }
        saveHosts(existing)
        return existing
    }

    fun removeHost(hostId: String): List<SavedHost> {
        val remaining = getSavedHosts().filterNot { it.id == hostId }
        saveHosts(remaining)
        return remaining
    }

    /**
     * Clears all saved network/host credentials and membership state while preserving
     * non-network local device preferences (theme, biometric lock, local peer ID).
     */
    fun clearNetworkCredentials() {
        securePrefs.edit()
            .remove(KEY_ENC_SESSION_TOKEN)
            .remove(KEY_ENC_SAVED_HOSTS)
            .remove(KEY_ACTIVE_HOST_URL)
            .remove(KEY_MESH_ID)
            .apply()
    }

    fun isBiometricLockEnabled(): Boolean =
        securePrefs.getBoolean(KEY_LOCAL_BIOMETRIC_LOCK, false)

    fun setBiometricLockEnabled(enabled: Boolean) {
        securePrefs.edit().putBoolean(KEY_LOCAL_BIOMETRIC_LOCK, enabled).apply()
    }

    fun getLocalSettings(): LocalAppSettings {
        val raw = securePrefs.getString(KEY_LOCAL_SETTINGS, "").orEmpty()
        val base = if (raw.isBlank()) {
            LocalAppSettings()
        } else {
            runCatching { json.decodeFromString<LocalAppSettings>(raw) }.getOrDefault(LocalAppSettings())
        }
        // Biometric lock is strictly a local-device preference (default false) and never synced from remote.
        return base.copy(requireBiometricLock = isBiometricLockEnabled())
    }

    fun saveLocalSettings(settings: LocalAppSettings) {
        setBiometricLockEnabled(settings.requireBiometricLock)
        val encoded = json.encodeToString(settings)
        securePrefs.edit().putString(KEY_LOCAL_SETTINGS, encoded).apply()
    }
}

fun hostDisplayLabel(url: String): String {
    val cleaned = url.trim()
        .removePrefix("https://")
        .removePrefix("http://")
        .substringBefore("/")
    return cleaned.ifBlank { "Pebble Host" }
}
