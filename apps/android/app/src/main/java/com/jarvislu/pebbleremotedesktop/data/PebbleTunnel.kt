package com.jarvislu.pebbleremotedesktop.data

import android.content.Context
import android.content.SharedPreferences
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import java.io.IOException
import java.net.URI
import java.net.URLEncoder

data class TunnelEndpoint(
    val localUrl: String,
    val token: String,
    val matchedLink: String,
)

@Serializable
data class TunnelRaceCandidate(
    val link: String,
    val token: String = "",
)

@Serializable
data class TunnelRaceSpec(
    val candidates: List<TunnelRaceCandidate>,
    val directTimeoutMs: Int = PebbleTunnel.DEFAULT_DIRECT_TIMEOUT_MS,
    val staggerMs: Int = PebbleTunnel.DEFAULT_STAGGER_MS,
    val directOnly: Boolean = false,
    val onCellular: Boolean = false,
    val probePath: String = "/api/health",
)

@Serializable
private data class NativeTunnelResponse(
    val url: String = "",
    val token: String = "",
    val matchedLink: String = "",
    val error: String = "",
)

class TunnelException(
    message: String,
    val isUnavailable: Boolean = false,
) : IOException(message)

object PebbleTunnel {
    const val DEFAULT_DIRECT_TIMEOUT_MS: Int = 1500
    const val DEFAULT_STAGGER_MS: Int = 180
    const val MESH_HINT_TTL_MS: Long = 24L * 3600L * 1000L

    private val wireJson = Json {
        ignoreUnknownKeys = true
        encodeDefaults = true
        explicitNulls = false
    }

    @Volatile
    private var nativeLoadAttempted = false

    @Volatile
    private var nativeLoaded = false

    internal var startTunnelOverride: ((String, String) -> String)? = null
    internal var stopTunnelOverride: (() -> Unit)? = null

    val isAvailable: Boolean
        get() = startTunnelOverride != null || ensureNativeLoaded()

    private fun ensureNativeLoaded(): Boolean {
        if (nativeLoadAttempted) return nativeLoaded
        synchronized(this) {
            if (nativeLoadAttempted) return nativeLoaded
            nativeLoaded = try {
                System.loadLibrary("pebbletunnel")
                true
            } catch (_: UnsatisfiedLinkError) {
                false
            } catch (_: SecurityException) {
                false
            }
            nativeLoadAttempted = true
            return nativeLoaded
        }
    }

    external fun nativeStartTunnel(link: String, token: String): String
    external fun nativeStopTunnel()

    fun isPrivateLanHttpUrl(raw: String): Boolean {
        val trimmed = raw.trim()
        val uri = runCatching { URI(trimmed) }.getOrNull() ?: return false
        val scheme = uri.scheme?.lowercase() ?: return false
        if (scheme != "http" && scheme != "https") return false
        val host = uri.host?.lowercase() ?: return false
        if (host == "localhost" || host == "::1" || host.startsWith("127.")) return false
        if (host.endsWith(".local") || host.startsWith("10.") || host.startsWith("192.168.") || host.startsWith("169.254.")) {
            return true
        }
        if (host.startsWith("172.")) {
            val dotIdx = host.indexOf('.', 4)
            val second = if (dotIdx > 4) host.substring(4, dotIdx).toIntOrNull() else null
            if (second != null && second in 16..31) return true
        }
        return false
    }

    fun isTunnelUrl(raw: String): Boolean {
        val lower = raw.trim().lowercase()
        return lower.startsWith("pebble://mesh/") ||
            lower.startsWith("pebble://mesh?") ||
            lower.startsWith("mesh://") ||
            lower.startsWith("tailcat://") ||
            lower.startsWith("tailscale://")
    }

    fun isPureCellularNetwork(context: Context?): Boolean {
        if (context == null) return false
        return runCatching {
            val cm = context.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
                ?: return@runCatching false
            val net = cm.activeNetwork ?: return@runCatching false
            val caps = cm.getNetworkCapabilities(net) ?: return@runCatching false
            val hasCell = caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR)
            val hasWifiOrEth = caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) ||
                caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET)
            hasCell && !hasWifiOrEth
        }.getOrDefault(false)
    }

    fun isRetryableTransientError(error: Throwable): Boolean {
        if (error is TunnelException && error.isUnavailable) return false
        if (error is RemoteApiException && (error.statusCode == 401 || error.statusCode == 403)) return false
        val msg = error.message.orEmpty().lowercase()
        if (msg.isBlank()) return false
        if (msg.contains("unauthorized") || msg.contains("forbidden") || msg.contains("401") || msg.contains("403")) {
            return false
        }
        return msg.contains("timeout") ||
            msg.contains("timed out") ||
            msg.contains("deadline exceeded") ||
            msg.contains("i/o timeout") ||
            msg.contains("no valid tunnel") ||
            msg.contains("all tunnel race candidates failed") ||
            msg.contains("connection refused") ||
            msg.contains("connection reset") ||
            msg.contains("broken pipe") ||
            msg.contains("no route to host") ||
            msg.contains("network is unreachable") ||
            msg.contains("eof")
    }

    fun buildCandidateLinks(parsed: ParsedPairingUri): List<String> {
        val out = mutableListOf<String>()
        val seen = mutableSetOf<String>()
        fun appendUnique(link: String) {
            val trimmed = link.trim()
            if (trimmed.isNotEmpty() && seen.add(trimmed.lowercase())) {
                out.add(trimmed)
            }
        }

        val cleanPeerId = parsed.peerId.trim()
        val cleanRelay = parsed.relay.trim()
        val cleanTailcat = parsed.tailcat.trim()

        fun encodeQuery(value: String): String =
            URLEncoder.encode(value, "UTF-8").replace("+", "%20")

        for (rawAddr in parsed.addrs) {
            val cleanAddr = rawAddr.trim()
            if (cleanAddr.isEmpty()) continue
            if (cleanAddr.startsWith("http://", ignoreCase = true) ||
                cleanAddr.startsWith("https://", ignoreCase = true)
            ) {
                appendUnique(cleanAddr.trimEnd('/'))
            } else if (cleanPeerId.isNotEmpty()) {
                val queryParts = mutableListOf<String>()
                if (cleanRelay.isNotEmpty()) queryParts.add("relay=${encodeQuery(cleanRelay)}")
                if (cleanTailcat.isNotEmpty()) queryParts.add("tailcat=${encodeQuery(cleanTailcat)}")
                val q = if (queryParts.isEmpty()) "" else "?${queryParts.joinToString("&")}"
                appendUnique("pebble://mesh/$cleanPeerId@$cleanAddr$q")
            } else {
                appendUnique("http://${cleanAddr.trimEnd('/')}")
            }
        }

        if (cleanPeerId.isNotEmpty() && cleanRelay.isNotEmpty()) {
            val queryParts = mutableListOf("relay=${encodeQuery(cleanRelay)}")
            if (cleanTailcat.isNotEmpty()) queryParts.add("tailcat=${encodeQuery(cleanTailcat)}")
            appendUnique("pebble://mesh/$cleanPeerId?${queryParts.joinToString("&")}")
        }

        if (cleanTailcat.isNotEmpty()) {
            when {
                cleanTailcat.startsWith("tailcat://", ignoreCase = true) -> appendUnique(cleanTailcat)
                cleanPeerId.isNotEmpty() -> appendUnique("pebble://mesh/$cleanPeerId?tailcat=${encodeQuery(cleanTailcat)}")
                else -> appendUnique("tailcat://connect/$cleanTailcat?port=7890")
            }
        }

        if (out.isEmpty() && parsed.hostUrl.isNotBlank()) {
            appendUnique(parsed.hostUrl)
        }
        return out
    }

    suspend fun start(link: String, token: String = ""): TunnelEndpoint = withContext(Dispatchers.IO) {
        startBlocking(link, token)
    }

    fun startBlocking(link: String, token: String = ""): TunnelEndpoint {
        val rawJson = invokeStart(link, token)
        return parseResponse(rawJson, fallbackMatchedLink = link)
    }

    suspend fun startRace(
        candidates: List<TunnelRaceCandidate>,
        defaultToken: String = "",
        directTimeoutMs: Int = DEFAULT_DIRECT_TIMEOUT_MS,
        staggerMs: Int = DEFAULT_STAGGER_MS,
        directOnly: Boolean = false,
        onCellular: Boolean = false,
        probePath: String = "/api/health",
    ): TunnelEndpoint = withContext(Dispatchers.IO) {
        startRaceBlocking(
            candidates = candidates,
            defaultToken = defaultToken,
            directTimeoutMs = directTimeoutMs,
            staggerMs = staggerMs,
            directOnly = directOnly,
            onCellular = onCellular,
            probePath = probePath,
        )
    }

    fun startRaceBlocking(
        candidates: List<TunnelRaceCandidate>,
        defaultToken: String = "",
        directTimeoutMs: Int = DEFAULT_DIRECT_TIMEOUT_MS,
        staggerMs: Int = DEFAULT_STAGGER_MS,
        directOnly: Boolean = false,
        onCellular: Boolean = false,
        probePath: String = "/api/health",
    ): TunnelEndpoint {
        if (candidates.isEmpty()) {
            throw TunnelException("No reachable Pebble Mesh address was found.")
        }
        val spec = wireJson.encodeToString(
            TunnelRaceSpec(
                candidates = candidates,
                directTimeoutMs = directTimeoutMs,
                staggerMs = staggerMs,
                directOnly = directOnly,
                onCellular = onCellular,
                probePath = probePath,
            ),
        )
        val rawJson = invokeStart(spec, defaultToken)
        return parseResponse(rawJson, fallbackMatchedLink = candidates.first().link)
    }

    suspend fun stop() = withContext(Dispatchers.IO) {
        stopBlocking()
    }

    fun stopBlocking() {
        val override = stopTunnelOverride
        if (override != null) {
            override()
            return
        }
        if (ensureNativeLoaded()) {
            runCatching { nativeStopTunnel() }
        }
    }

    private fun invokeStart(linkOrSpec: String, token: String): String {
        val override = startTunnelOverride
        if (override != null) {
            return override(linkOrSpec, token)
        }
        if (!ensureNativeLoaded()) {
            throw TunnelException("Embedded mobile tunnel is not linked in this build.", isUnavailable = true)
        }
        return nativeStartTunnel(linkOrSpec, token)
    }

    private fun parseResponse(rawJson: String, fallbackMatchedLink: String): TunnelEndpoint {
        val parsed = runCatching {
            wireJson.decodeFromString<NativeTunnelResponse>(rawJson)
        }.getOrElse {
            throw TunnelException("Invalid response from mobile tunnel kernel.")
        }
        if (parsed.error.isNotBlank()) {
            throw TunnelException(parsed.error)
        }
        val localUrl = parsed.url.trim().trimEnd('/')
        if (localUrl.isEmpty()) {
            throw TunnelException("Mobile tunnel did not return a local loopback URL.")
        }
        val matched = parsed.matchedLink.trim().ifEmpty { fallbackMatchedLink.trim() }
        return TunnelEndpoint(
            localUrl = localUrl,
            token = parsed.token.trim(),
            matchedLink = matched,
        )
    }
}

internal data class TimedMeshEntryHints(
    val links: List<String>,
    val savedAtMs: Long,
)

internal data class TimedDirectMeshHint(
    val link: String,
    val savedAtMs: Long,
)

class PebbleMeshHintStore(
    private val prefs: SharedPreferences? = null,
    private val nowMs: () -> Long = System::currentTimeMillis,
    private val ttlMs: Long = PebbleTunnel.MESH_HINT_TTL_MS,
) {
    companion object {
        private const val ENTRY_HINTS_KEY = "pebble.meshEntryHints.v1"
        private const val DIRECT_HINTS_KEY = "pebble.directMeshHints.v1"
        private const val MAX_ENTRIES = 16
        private const val MAX_LINKS_PER_KEY = 12

        private val json = Json { ignoreUnknownKeys = true }

        internal fun decodeEntryHintsMap(
            raw: String,
            nowMs: Long,
            ttlMs: Long = PebbleTunnel.MESH_HINT_TTL_MS,
        ): Map<String, TimedMeshEntryHints> {
            val root = runCatching { json.parseToJsonElement(raw).jsonObject }.getOrNull() ?: return emptyMap()
            val out = LinkedHashMap<String, TimedMeshEntryHints>(root.size)
            for ((key, value) in root) {
                when (value) {
                    is JsonArray -> {
                        val links = value.mapNotNull { (it as? JsonPrimitive)?.contentOrNull?.trim() }
                            .filter { it.isNotEmpty() }
                            .take(MAX_LINKS_PER_KEY)
                        if (links.isNotEmpty()) {
                            out[key] = TimedMeshEntryHints(links = links, savedAtMs = nowMs)
                        }
                    }
                    is JsonObject -> {
                        val savedAt = value["savedAtMs"]?.jsonPrimitive?.longOrNull ?: nowMs
                        if ((nowMs - savedAt) > ttlMs) continue
                        val links = value["links"]?.jsonArray
                            ?.mapNotNull { (it as? JsonPrimitive)?.contentOrNull?.trim() }
                            ?.filter { it.isNotEmpty() }
                            ?.take(MAX_LINKS_PER_KEY)
                            .orEmpty()
                        if (links.isNotEmpty()) {
                            out[key] = TimedMeshEntryHints(links = links, savedAtMs = savedAt)
                        }
                    }
                    else -> Unit
                }
            }
            return out
        }

        internal fun encodeEntryHintsMap(map: Map<String, TimedMeshEntryHints>): String {
            val obj = JsonObject(
                map.mapValues { (_, v) ->
                    JsonObject(
                        mapOf(
                            "links" to JsonArray(v.links.map { JsonPrimitive(it) }),
                            "savedAtMs" to JsonPrimitive(v.savedAtMs),
                        ),
                    )
                },
            )
            return obj.toString()
        }

        internal fun decodeDirectHintsMap(
            raw: String,
            nowMs: Long,
            ttlMs: Long = PebbleTunnel.MESH_HINT_TTL_MS,
        ): Map<String, TimedDirectMeshHint> {
            val root = runCatching { json.parseToJsonElement(raw).jsonObject }.getOrNull() ?: return emptyMap()
            val out = LinkedHashMap<String, TimedDirectMeshHint>(root.size)
            for ((key, value) in root) {
                when (value) {
                    is JsonPrimitive -> {
                        val link = value.contentOrNull?.trim().orEmpty()
                        if (link.isNotEmpty()) {
                            out[key] = TimedDirectMeshHint(link = link, savedAtMs = nowMs)
                        }
                    }
                    is JsonObject -> {
                        val savedAt = value["savedAtMs"]?.jsonPrimitive?.longOrNull ?: nowMs
                        if ((nowMs - savedAt) > ttlMs) continue
                        val link = value["link"]?.jsonPrimitive?.contentOrNull?.trim().orEmpty()
                        if (link.isNotEmpty()) {
                            out[key] = TimedDirectMeshHint(link = link, savedAtMs = savedAt)
                        }
                    }
                    else -> Unit
                }
            }
            return out
        }

        internal fun encodeDirectHintsMap(map: Map<String, TimedDirectMeshHint>): String {
            val obj = JsonObject(
                map.mapValues { (_, v) ->
                    JsonObject(
                        mapOf(
                            "link" to JsonPrimitive(v.link),
                            "savedAtMs" to JsonPrimitive(v.savedAtMs),
                        ),
                    )
                },
            )
            return obj.toString()
        }
    }

    private val lock = Any()
    private var entryHintsLoaded = false
    private var entryHintsMap = LinkedHashMap<String, TimedMeshEntryHints>()
    private var directHintsLoaded = false
    private var directHintsMap = LinkedHashMap<String, TimedDirectMeshHint>()

    private fun normalizeKey(key: String): String = key.trim().lowercase()

    private fun ensureEntryHintsLocked(now: Long): LinkedHashMap<String, TimedMeshEntryHints> {
        if (!entryHintsLoaded) {
            val raw = prefs?.getString(ENTRY_HINTS_KEY, null).orEmpty()
            entryHintsMap = LinkedHashMap(decodeEntryHintsMap(raw, nowMs = now, ttlMs = ttlMs))
            entryHintsLoaded = true
        }
        val expired = entryHintsMap.filterValues { (now - it.savedAtMs) > ttlMs }.keys.toList()
        if (expired.isNotEmpty()) {
            expired.forEach { entryHintsMap.remove(it) }
            persistEntryHintsLocked()
        }
        return entryHintsMap
    }

    private fun ensureDirectHintsLocked(now: Long): LinkedHashMap<String, TimedDirectMeshHint> {
        if (!directHintsLoaded) {
            val raw = prefs?.getString(DIRECT_HINTS_KEY, null).orEmpty()
            directHintsMap = LinkedHashMap(decodeDirectHintsMap(raw, nowMs = now, ttlMs = ttlMs))
            directHintsLoaded = true
        }
        val expired = directHintsMap.filterValues { (now - it.savedAtMs) > ttlMs }.keys.toList()
        if (expired.isNotEmpty()) {
            expired.forEach { directHintsMap.remove(it) }
            persistDirectHintsLocked()
        }
        return directHintsMap
    }

    private fun persistEntryHintsLocked() {
        prefs?.edit()?.putString(ENTRY_HINTS_KEY, encodeEntryHintsMap(entryHintsMap))?.apply()
    }

    private fun persistDirectHintsLocked() {
        prefs?.edit()?.putString(DIRECT_HINTS_KEY, encodeDirectHintsMap(directHintsMap))?.apply()
    }

    fun entryHints(key: String): List<String> = synchronized(lock) {
        val k = normalizeKey(key)
        if (k.isEmpty()) return emptyList()
        ensureEntryHintsLocked(nowMs())[k]?.links.orEmpty()
    }

    fun directHint(key: String): String? = synchronized(lock) {
        val k = normalizeKey(key)
        if (k.isEmpty()) return null
        ensureDirectHintsLocked(nowMs())[k]?.link
    }

    fun saveEntryHints(links: List<String>, key: String) {
        synchronized(lock) {
            val k = normalizeKey(key)
            if (k.isEmpty()) return
            val now = nowMs()
            val map = ensureEntryHintsLocked(now)
            val clean = links.map { it.trim() }.filter { it.isNotEmpty() }.distinctBy { it.lowercase() }.take(MAX_LINKS_PER_KEY)
            if (clean.isEmpty()) {
                if (map.remove(k) != null) persistEntryHintsLocked()
                return
            }
            if (map.size >= MAX_ENTRIES && !map.containsKey(k)) {
                val oldest = map.entries.minByOrNull { it.value.savedAtMs }?.key
                if (oldest != null) map.remove(oldest)
            }
            map[k] = TimedMeshEntryHints(links = clean, savedAtMs = now)
            persistEntryHintsLocked()
        }
    }

    fun saveDirectHint(link: String, key: String) {
        synchronized(lock) {
            val k = normalizeKey(key)
            val clean = link.trim()
            if (k.isEmpty() || clean.isEmpty()) return
            val now = nowMs()
            val map = ensureDirectHintsLocked(now)
            if (map.size >= MAX_ENTRIES && !map.containsKey(k)) {
                val oldest = map.entries.minByOrNull { it.value.savedAtMs }?.key
                if (oldest != null) map.remove(oldest)
            }
            map[k] = TimedDirectMeshHint(link = clean, savedAtMs = now)
            persistDirectHintsLocked()
        }
    }

    fun promoteEntryHint(link: String, key: String) {
        synchronized(lock) {
            val k = normalizeKey(key)
            val clean = link.trim()
            if (k.isEmpty() || clean.isEmpty()) return
            val now = nowMs()
            val map = ensureEntryHintsLocked(now)
            val existing = map[k]?.links.orEmpty()
            val merged = buildList {
                add(clean)
                for (item in existing) {
                    if (!item.equals(clean, ignoreCase = true) && size < MAX_LINKS_PER_KEY) {
                        add(item)
                    }
                }
            }
            if (map.size >= MAX_ENTRIES && !map.containsKey(k)) {
                val oldest = map.entries.minByOrNull { it.value.savedAtMs }?.key
                if (oldest != null) map.remove(oldest)
            }
            map[k] = TimedMeshEntryHints(links = merged, savedAtMs = now)
            persistEntryHintsLocked()
        }
    }

    fun clearAll(key: String) {
        synchronized(lock) {
            val k = normalizeKey(key)
            if (k.isEmpty()) return
            val now = nowMs()
            val entries = ensureEntryHintsLocked(now)
            val directs = ensureDirectHintsLocked(now)
            if (entries.remove(k) != null) persistEntryHintsLocked()
            if (directs.remove(k) != null) persistDirectHintsLocked()
        }
    }
}

internal class TunnelSessionController(
    val hintStore: PebbleMeshHintStore,
    private val isCellularOnly: () -> Boolean,
    private val normalizeUrl: (String) -> String = ::normalizeMeshHostUrl,
) {
    private val lock = Any()
    private var activeSourceUrl: String? = null
    private var activeLoopbackUrl: String? = null

    fun cachedLoopbackFor(rawUrl: String): String? {
        val normalized = normalizeUrl(rawUrl)
        synchronized(lock) {
            if (activeSourceUrl?.equals(normalized, ignoreCase = true) == true) {
                activeLoopbackUrl?.takeIf { it.isNotBlank() }?.let { return it }
            }
        }
        if (!PebbleTunnel.isTunnelUrl(normalized)) return normalized.takeIf { it.isNotBlank() }
        return null
    }

    fun buildRaceLinks(normalized: String): List<String> {
        val key = normalized.lowercase()
        val out = mutableListOf<String>()
        fun appendUnique(link: String) {
            val trimmed = link.trim()
            if (trimmed.isNotEmpty() && out.none { it.equals(trimmed, ignoreCase = true) }) {
                out.add(trimmed)
            }
        }
        hintStore.entryHints(key).forEach(::appendUnique)
        hintStore.directHint(key)?.let(::appendUnique)
        appendUnique(normalized)
        return out
    }

    fun resolveEffectiveBaseUrlBlocking(
        rawUrl: String,
        token: String = "",
        allowTransientRetry: Boolean = true,
    ): String {
        val normalized = normalizeUrl(rawUrl)
        if (normalized.isBlank()) throw RemoteApiException("No host configured", 0)
        val isDirectTunnel = PebbleTunnel.isTunnelUrl(normalized)
        val cellularOnly = isCellularOnly()
        val isPrivateLan = !isDirectTunnel && PebbleTunnel.isPrivateLanHttpUrl(normalized)
        if (!isDirectTunnel && !(isPrivateLan && cellularOnly)) return normalized

        synchronized(lock) {
            if (activeSourceUrl?.equals(normalized, ignoreCase = true) == true) {
                activeLoopbackUrl?.takeIf { it.isNotBlank() }?.let { return it }
            }
        }

        val hintKey = normalized.lowercase()
        val raceLinks = if (isDirectTunnel) {
            buildRaceLinks(normalized)
        } else {
            val tunnelFallbacks = buildRaceLinks(normalized).filter { PebbleTunnel.isTunnelUrl(it) }
            if (tunnelFallbacks.isEmpty()) return normalized
            tunnelFallbacks
        }

        return try {
            val endpoint = if (raceLinks.size > 1 || cellularOnly) {
                PebbleTunnel.startRaceBlocking(
                    candidates = raceLinks.map { TunnelRaceCandidate(link = it, token = token) },
                    defaultToken = token,
                    directTimeoutMs = PebbleTunnel.DEFAULT_DIRECT_TIMEOUT_MS,
                    staggerMs = PebbleTunnel.DEFAULT_STAGGER_MS,
                    onCellular = cellularOnly,
                    probePath = "/api/health",
                )
            } else {
                PebbleTunnel.startBlocking(link = normalized, token = token)
            }
            val matched = normalizeUrl(endpoint.matchedLink)
            if (matched.isNotBlank()) {
                hintStore.promoteEntryHint(matched, hintKey)
            }
            val loopback = normalizeUrl(endpoint.localUrl)
            synchronized(lock) {
                activeSourceUrl = normalized
                activeLoopbackUrl = loopback
            }
            loopback
        } catch (err: Throwable) {
            // Do not wipe cached entryHints/directHint on single-peer 401 or transient dial
            // timeouts; collapsing candidates to a single legacy URL can permanently brick
            // reconnects after a host restarts onto a new DERP region or IPv6 address.
            if (allowTransientRetry && PebbleTunnel.isRetryableTransientError(err)) {
                PebbleTunnel.stopBlocking()
                synchronized(lock) {
                    activeSourceUrl = null
                    activeLoopbackUrl = null
                }
                return resolveEffectiveBaseUrlBlocking(
                    rawUrl = normalized,
                    token = token,
                    allowTransientRetry = false,
                )
            }
            throw err
        }
    }

    fun resolveJoinEndpointBlocking(parsed: ParsedPairingUri): Pair<String, String> {
        val targetBase = normalizeUrl(parsed.hostUrl)
        if (targetBase.isBlank()) throw RemoteApiException("No host configured", 0)
        if (!PebbleTunnel.isTunnelUrl(targetBase)) {
            return targetBase to targetBase
        }
        val tunnelCandidates = PebbleTunnel.buildCandidateLinks(parsed)
            .map(normalizeUrl)
            .filter { PebbleTunnel.isTunnelUrl(it) }
            .distinctBy { it.lowercase() }
        if (tunnelCandidates.size > 1) {
            val cellularOnly = isCellularOnly()
            val endpoint = PebbleTunnel.startRaceBlocking(
                candidates = tunnelCandidates.map { TunnelRaceCandidate(link = it, token = parsed.token) },
                defaultToken = parsed.token,
                directTimeoutMs = PebbleTunnel.DEFAULT_DIRECT_TIMEOUT_MS,
                staggerMs = PebbleTunnel.DEFAULT_STAGGER_MS,
                onCellular = cellularOnly,
                probePath = "/api/health",
            )
            val matched = normalizeUrl(endpoint.matchedLink).ifBlank { targetBase }
            hintStore.saveEntryHints(tunnelCandidates, matched.lowercase())
            hintStore.promoteEntryHint(matched, matched.lowercase())
            val loopback = normalizeUrl(endpoint.localUrl)
            synchronized(lock) {
                activeSourceUrl = matched
                activeLoopbackUrl = loopback
            }
            return loopback to matched
        }
        val effective = resolveEffectiveBaseUrlBlocking(targetBase, token = parsed.token)
        return effective to targetBase
    }

    fun stopAndReset() {
        synchronized(lock) {
            activeSourceUrl = null
            activeLoopbackUrl = null
        }
        PebbleTunnel.stopBlocking()
    }
}
