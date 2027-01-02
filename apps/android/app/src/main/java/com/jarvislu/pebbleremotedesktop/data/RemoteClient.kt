package com.jarvislu.pebbleremotedesktop.data
import ai.pebble.desktop.DesktopAdaptiveMoveCoalescer
import ai.pebble.desktop.DesktopControlJsonCore
import ai.pebble.desktop.DesktopPingRttTracker
import ai.pebble.desktop.DesktopPointerMoveSample
import ai.pebble.desktop.DesktopV2WireCore

import android.content.Context
import android.os.Build
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import okhttp3.ConnectionPool
import kotlinx.coroutines.withContext
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import java.io.IOException
import java.net.URLEncoder
import java.nio.ByteBuffer
import java.util.Locale
import java.util.UUID
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference

class RemoteApiException(
    message: String,
    val statusCode: Int = 0,
    val errorCode: String? = null,
) : IOException(message)

sealed interface DesktopFrameFetchResult {
    data class Bytes(val data: ByteArray) : DesktopFrameFetchResult
    data object DisplayAsleep : DesktopFrameFetchResult
    data object ScreenLocked : DesktopFrameFetchResult
    data object Error : DesktopFrameFetchResult
}

data class V2StreamCallbacks(
    val onVideoOpen: () -> Unit = {},
    val onControlOpen: () -> Unit = {},
    val onCodecConfig: (DesktopV2FrameHeader, DesktopV2CodecConfig) -> Unit = { _, _ -> },
    val onVideoFrame: (DesktopV2FrameHeader, ByteArray, Int, Int) -> Unit = { _, _, _, _ -> },
    val onVideoFrameBuffer: ((DesktopV2FrameHeader, java.nio.ByteBuffer, Int, Int) -> Unit)? = null,
    val onStillJpeg: (DesktopV2FrameHeader, ByteArray, Int, Int) -> Unit = { _, _, _, _ -> },
    val onTelemetry: (codec: String?, fps: Int?, bitrateKbps: Int?, width: Int?, height: Int?) -> Unit = { _, _, _, _, _ -> },
    val onRttMs: (Int) -> Unit = {},
    val onCursorShape: (String) -> Unit = {},
    val onConnectStage: (stage: String) -> Unit = {},
    val onPermissionDenied: (String) -> Unit = {},
    val onControlRoleChanged: (viewOnly: Boolean, reason: String) -> Unit = { _, _ -> },
    val onError: (String) -> Unit = {},
    val onClosed: () -> Unit = {},
)

data class AudioStreamCallbacks(
    val onOpen: () -> Unit = {},
    val onFormat: (sampleRate: Int, channels: Int) -> Unit = { _, _ -> },
    val onPcmFrame: (ByteBuffer) -> Unit = {},
    val onClosed: () -> Unit = {},
    val onError: (String) -> Unit = {},
)

class RemoteClient(
    context: Context,
    private val storage: SecureStorage = SecureStorage(context),
) {

    private val appContext: Context = context.applicationContext

    internal val meshHintStore: PebbleMeshHintStore = PebbleMeshHintStore(
        prefs = appContext.getSharedPreferences("pebble_mesh_hints_v1", Context.MODE_PRIVATE),
    )

    internal val tunnelController: TunnelSessionController = TunnelSessionController(
        hintStore = meshHintStore,
        isCellularOnly = { PebbleTunnel.isPureCellularNetwork(appContext) },
        normalizeUrl = ::normalizeBaseUrl,
    )

    fun stopTunnel() {
        tunnelController.stopAndReset()
    }

    private fun resolveEffectiveBaseUrlBlocking(rawUrl: String, token: String = ""): String {
        val normalized = normalizeBaseUrl(rawUrl)
        val effectiveToken = token.ifBlank { storage.getSessionToken(normalized) }
        return tunnelController.resolveEffectiveBaseUrlBlocking(normalized, token = effectiveToken)
    }

    private suspend fun resolveEffectiveBaseUrl(rawUrl: String, token: String = ""): String =
        withContext(Dispatchers.IO) {
            resolveEffectiveBaseUrlBlocking(rawUrl, token)
        }

    companion object {
        private val JSON_MEDIA = "application/json; charset=utf-8".toMediaType()
        private val OCTET_MEDIA = "application/octet-stream".toMediaType()

        internal fun encodeFastMouseMoveJson(nx: Double, ny: Double, buttons: Int = 0): String {
            val sx = nx.toString()
            val sy = ny.toString()
            return if (buttons > 0) {
                """{"type":"mouse_move","x":$sx,"y":$sy,"nx":$sx,"ny":$sy,"buttons":$buttons,"buttonsSet":true}"""
            } else {
                """{"type":"mouse_move","x":$sx,"y":$sy,"nx":$sx,"ny":$sy}"""
            }
        }

        /**
         * Encodes a 1 Hz closed-loop `qos_feedback` JSON message matching `pebble-kit/desktop/v2`
         * (`wire.go` / `qos.go`): uses `decodedFps` and preserves `-1` for unknown RTT.
         */
        fun encodeQosFeedback(
            rttMs: Int,
            decodeMs: Double,
            decodedFps: Double,
            droppedFrames: Int,
            queueDepth: Int,
        ): String {
            val safeRtt = if (rttMs < 0) -1 else rttMs.coerceAtMost(60_000)
            val safeDecode = if (decodeMs.isFinite()) {
                kotlin.math.round(decodeMs.coerceIn(0.0, 10_000.0) * 10.0) / 10.0
            } else {
                0.0
            }
            val safeFps = if (decodedFps.isFinite()) {
                kotlin.math.round(decodedFps.coerceIn(0.0, 240.0) * 10.0) / 10.0
            } else {
                0.0
            }
            val safeDrops = droppedFrames.coerceAtLeast(0)
            val safeQueue = queueDepth.coerceAtLeast(0)
            return """{"type":"qos_feedback","rttMs":$safeRtt,"decodeMs":$safeDecode,"decodedFps":$safeFps,"droppedFrames":$safeDrops,"queueDepth":$safeQueue}"""
        }

        /**
         * Fast zero-DOM extractor for `{"type":"cursor_shape","shape":"..."}` (or `"cursor":"..."`).
         * Returns normalized lowercase shape, or null to let callers fall back to JSON parsing.
         */
        fun parseCursorShapeFast(raw: String): String? {
            if (!raw.contains("\"cursor_shape\"")) return null
            val extracted = extractUnescapedJsonStringField(raw, "\"shape\"")
                ?: extractUnescapedJsonStringField(raw, "\"cursor\"")
                ?: return null
            val normalized = extracted.trim().lowercase(Locale.ROOT)
            return normalized.ifEmpty { null }
        }

        private fun extractUnescapedJsonStringField(raw: String, quotedKey: String): String? {
            val keyIdx = raw.indexOf(quotedKey)
            if (keyIdx < 0) return null
            var i = keyIdx + quotedKey.length
            val len = raw.length
            while (i < len) {
                val c = raw[i]
                if (c == ' ' || c == '\t' || c == ':') i++ else break
            }
            if (i >= len || raw[i] != '"') return null
            i++
            val start = i
            while (i < len) {
                val c = raw[i]
                if (c == '"') {
                    return if (i > start) raw.substring(start, i) else null
                }
                if (c == '\\' || c.code < 0x20) return null
                i++
            }
            return null
        }
    }

    val json = Json {
        ignoreUnknownKeys = true
        isLenient = true
        encodeDefaults = false
        explicitNulls = false
    }

    /**
     * Injectable retry backoff when a long-poll returns `pending` immediately.
     * Real servers block via `notifyCh` (`?wait=1`), so a short initial retry avoids 1s stalls.
     */
    internal var pollJoinRetryDelayMs: Long = 100L

    private val ownerAuthTokens = java.util.concurrent.ConcurrentHashMap<String, String>()

    private val httpClient = OkHttpClient.Builder()
        .connectTimeout(3, TimeUnit.SECONDS)
        .readTimeout(10, TimeUnit.SECONDS)
        .writeTimeout(10, TimeUnit.SECONDS)
        .pingInterval(15, TimeUnit.SECONDS)
        .connectionPool(ConnectionPool(12, 60, TimeUnit.SECONDS))
        .build()

    private val probeHttpClient = OkHttpClient.Builder()
        .connectTimeout(1200, TimeUnit.MILLISECONDS)
        .readTimeout(1500, TimeUnit.MILLISECONDS)
        .writeTimeout(1500, TimeUnit.MILLISECONDS)
        .connectionPool(ConnectionPool(8, 30, TimeUnit.SECONDS))
        .build()

    private val longPollHttpClient by lazy {
        httpClient.newBuilder()
            .readTimeout(30, TimeUnit.SECONDS)
            .build()
    }

    internal val downloadHttpClient by lazy {
        httpClient.newBuilder()
            .connectTimeout(15, TimeUnit.SECONDS)
            .readTimeout(120, TimeUnit.SECONDS)
            .writeTimeout(30, TimeUnit.SECONDS)
            .build()
    }

    private val videoWebSocket = AtomicReference<WebSocket?>(null)
    private val controlWebSocket = AtomicReference<WebSocket?>(null)
    private val audioWebSocket = AtomicReference<WebSocket?>(null)

    private val streamIoExecutor = Executors.newCachedThreadPool { runnable ->
        Thread(runnable, "pebble-stream-io").apply { isDaemon = true }
    }

    private val moveCoalesceScheduler = Executors.newSingleThreadScheduledExecutor { runnable ->
        Thread(runnable, "pebble-move-coalescer").apply { isDaemon = true }
    }

    private val moveCoalescer = DesktopAdaptiveMoveCoalescer(
        scheduleDelayed = { delayMs, action ->
            val future = moveCoalesceScheduler.schedule(action, delayMs.coerceAtLeast(0L), TimeUnit.MILLISECONDS)
            return@DesktopAdaptiveMoveCoalescer { future.cancel(false) }
        },
        onEmit = { sample ->
            emitMouseMoveNow(sample.nx, sample.ny, sample.buttons)
        },
    )

    private val connectionGen = AtomicLong(0L)
    private val audioConnectionGen = AtomicLong(0L)
    private val lastInputRttLogMs = AtomicLong(0L)
    private val pingRttTracker = DesktopPingRttTracker()

    private fun nextTrackedPingPayload(): String = synchronized(pingRttTracker) {
        pingRttTracker.nextPing().payload
    }

    private fun handleIncomingPong(raw: String, callbacks: V2StreamCallbacks) {
        val rtt = synchronized(pingRttTracker) { pingRttTracker.handlePong(raw) } ?: return
        callbacks.onRttMs(rtt)
        val nowMs = System.currentTimeMillis()
        val isHigh = rtt >= 150
        val minInterval = if (isHigh) 5_000L else 15_000L
        val prev = lastInputRttLogMs.get()
        if (nowMs - prev >= minInterval && lastInputRttLogMs.compareAndSet(prev, nowMs)) {
            ClientDiagnosticsLogger.log(
                level = if (isHigh) "warn" else "info",
                category = "desktop",
                message = "desktop_input_rtt (${rtt}ms)",
                fields = mapOf("rttMs" to rtt.toString()),
            )
        }
    }

    fun getSavedHostUrl(): String = storage.getActiveHostUrl()

    fun saveHostUrl(raw: String, name: String? = null): String {
        val normalized = normalizeBaseUrl(raw)
        storage.saveActiveHostUrl(normalized)
        if (normalized.isNotBlank()) {
            storage.upsertHost(
                SavedHost(
                    id = UUID.randomUUID().toString(),
                    name = name?.trim().orEmpty().ifBlank { hostDisplayLabel(normalized) },
                    url = normalized,
                    addedAt = System.currentTimeMillis(),
                ),
            )
        }
        return normalized
    }

    fun getOrCreateLocalPeerId(): String = storage.getOrCreateLocalPeerId()

    fun getSavedSessionToken(hostUrl: String = getSavedHostUrl()): String = storage.getSessionToken(hostUrl)

    fun getSavedMeshId(): String = storage.getMeshId()

    private fun saveMeshSession(meshId: String, sessionToken: String, hostUrl: String) {
        storage.saveMeshSession(meshId, sessionToken, hostUrl)
    }

    private fun Request.Builder.withBearerAuth(hostUrl: String): Request.Builder {
        val token = storage.getSessionToken(hostUrl).trim()
        if (token.isNotEmpty()) {
            header("Authorization", "Bearer $token")
        }
        return this
    }

    private fun getLocalDeviceName(): String {
        val manufacturer = Build.MANUFACTURER?.trim().orEmpty()
        val model = Build.MODEL?.trim().orEmpty()
        return when {
            model.isBlank() -> "Android Device"
            manufacturer.isBlank() || model.startsWith(manufacturer, ignoreCase = true) -> model
            else -> "$manufacturer $model"
        }
    }

    private fun getLocalArch(): String {
        val abi = Build.SUPPORTED_ABIS?.firstOrNull().orEmpty().lowercase()
        return when {
            abi.contains("arm64") || abi.contains("aarch64") -> "arm64"
            abi.contains("armeabi") || abi.contains("arm") -> "arm"
            abi.contains("x86_64") || abi.contains("amd64") -> "amd64"
            abi.contains("x86") -> "386"
            else -> System.getProperty("os.arch").orEmpty().ifBlank { "arm64" }
        }
    }

    fun normalizeBaseUrl(raw: String): String = normalizeMeshHostUrl(raw)

    private fun toWsBase(baseUrl: String): String = when {
        baseUrl.startsWith("https://") -> "wss://" + baseUrl.removePrefix("https://")
        baseUrl.startsWith("http://") -> "ws://" + baseUrl.removePrefix("http://")
        else -> "ws://$baseUrl"
    }

    private fun normalizeTargetParam(target: String?): String? {
        val clean = target?.trim().orEmpty()
        if (clean.isEmpty() || clean.equals("local", ignoreCase = true)) return null
        return clean
    }

    internal fun buildV2VideoWsUrl(
        baseUrl: String,
        displayId: String,
        codec: String,
        quality: String,
        fps: Int,
        target: String? = null,
    ): String {
        val wsBase = toWsBase(baseUrl)
        val encDisplay = URLEncoder.encode(displayId.ifBlank { "main" }, "UTF-8")
        val encCodec = URLEncoder.encode(codec.ifBlank { "auto" }, "UTF-8")
        val encQuality = URLEncoder.encode(quality.ifBlank { "auto" }, "UTF-8")
        val base = "$wsBase/ws/desktop/v2?display=$encDisplay&codec=$encCodec&quality=$encQuality&fps=${fps.coerceIn(5, 120)}"
        val cleanTarget = normalizeTargetParam(target) ?: return base
        return "$base&target=${URLEncoder.encode(cleanTarget, "UTF-8")}"
    }

    internal fun buildV2ControlWsUrl(
        baseUrl: String,
        displayId: String,
        target: String? = null,
    ): String {
        val wsBase = toWsBase(baseUrl)
        val encDisplay = URLEncoder.encode(displayId.ifBlank { "main" }, "UTF-8")
        val base = "$wsBase/ws/desktop/control?display=$encDisplay"
        val cleanTarget = normalizeTargetParam(target) ?: return base
        return "$base&target=${URLEncoder.encode(cleanTarget, "UTF-8")}"
    }

    internal fun buildV2AudioWsUrl(
        baseUrl: String,
        displayId: String = "main",
        target: String? = null,
    ): String {
        val wsBase = toWsBase(baseUrl)
        val encDisplay = URLEncoder.encode(displayId.ifBlank { "main" }, "UTF-8")
        val base = "$wsBase/ws/desktop/audio?display=$encDisplay"
        val cleanTarget = normalizeTargetParam(target) ?: return base
        return "$base&target=${URLEncoder.encode(cleanTarget, "UTF-8")}"
    }

    private suspend inline fun <reified T> requestJson(
        baseUrl: String,
        method: String,
        path: String,
        bodyJson: String? = null,
        includeAuth: Boolean = true,
        extraHeaders: Map<String, String> = emptyMap(),
        client: OkHttpClient = httpClient,
    ): T = withContext(Dispatchers.IO) {
        val normalized = normalizeBaseUrl(baseUrl)
        if (normalized.isBlank()) {
            throw RemoteApiException("No host configured", 0)
        }
        val effectiveBase = resolveEffectiveBaseUrlBlocking(normalized)
        val url = "$effectiveBase$path"
        val isUnauthenticatedPath = path == "/api/mesh/join" ||
            path == "/api/health" ||
            path == "/api/guest/session/join" ||
            path.startsWith("/api/mesh/join-requests/")
        val reqBuilder = Request.Builder().url(url)
        if (includeAuth && !isUnauthenticatedPath) {
            reqBuilder.withBearerAuth(normalized)
        }
        val cachedOwnerToken = ownerAuthTokens[normalized]
        if (!cachedOwnerToken.isNullOrBlank() && path.startsWith("/api/vault/") && !extraHeaders.containsKey("X-Pebble-Owner-Auth-Token")) {
            reqBuilder.header("X-Pebble-Owner-Auth-Token", cachedOwnerToken)
        }
        if (!extraHeaders.containsKey("X-Pebble-App")) {
            reqBuilder.header("X-Pebble-App", "pebble-desktop")
        }
        if (!extraHeaders.containsKey("X-Pebble-Protocol")) {
            reqBuilder.header("X-Pebble-Protocol", "2")
        }
        extraHeaders.forEach { (k, v) -> reqBuilder.header(k, v) }
        when (method) {
            "GET" -> reqBuilder.get()
            "DELETE" -> reqBuilder.delete()
            "POST" -> reqBuilder.post((bodyJson ?: "{}").toRequestBody(JSON_MEDIA))
            "PUT" -> reqBuilder.put((bodyJson ?: "{}").toRequestBody(JSON_MEDIA))
            "PATCH" -> reqBuilder.patch((bodyJson ?: "{}").toRequestBody(JSON_MEDIA))
            else -> reqBuilder.method(method, bodyJson?.toRequestBody(JSON_MEDIA))
        }
        client.newCall(reqBuilder.build()).execute().use { resp ->
            val nextOwnerToken = resp.header("X-Pebble-Owner-Auth-Token")?.trim()
            if (!nextOwnerToken.isNullOrEmpty()) {
                ownerAuthTokens[normalized] = nextOwnerToken
            } else if (resp.code == 403 && path.startsWith("/api/vault/")) {
                ownerAuthTokens.remove(normalized)
            }
            val raw = resp.body?.string().orEmpty()
            if (!resp.isSuccessful) {
                val parsedErr = runCatching {
                    val obj = json.parseToJsonElement(raw).jsonObject
                    val code = obj["code"]?.jsonPrimitive?.content?.trim()?.takeIf { it.isNotEmpty() }
                    val msg = obj["error"]?.jsonPrimitive?.content
                        ?: obj["errorMessage"]?.jsonPrimitive?.content
                        ?: obj["message"]?.jsonPrimitive?.content
                    code to msg
                }.getOrNull()
                val errCode = parsedErr?.first
                val errMsg = parsedErr?.second ?: "HTTP ${resp.code}"
                throw RemoteApiException(errMsg, resp.code, errorCode = errCode)
            }
            if (raw.isBlank()) {
                json.decodeFromString<T>("{}")
            } else {
                json.decodeFromString<T>(raw)
            }
        }
    }

    suspend fun raceHealthyDesktopEndpoint(candidates: List<String>): String? = withContext(Dispatchers.IO) {
        val unique = candidates.map { normalizeBaseUrl(it) }.filter { it.isNotBlank() }.distinct()
        if (unique.isEmpty()) return@withContext null
        if (unique.size == 1) return@withContext unique.first()

        val httpCandidates = unique.filterNot { PebbleTunnel.isTunnelUrl(it) }
        if (httpCandidates.isEmpty()) return@withContext unique.first()
        if (httpCandidates.size == 1) return@withContext httpCandidates.first()

        val results = coroutineScope {
            httpCandidates.mapIndexed { idx, url ->
                async {
                    val isDesktop = probeUrl(url, "/api/info")
                    if (isDesktop) return@async Triple(0, idx, url)
                    val isPebbleBot = probeUrl(url, "/api/bootstrap") || probeUrl(url, "/api/health")
                    if (isPebbleBot) return@async Triple(1, idx, url)
                    null
                }
            }.awaitAll().filterNotNull()
        }
        results.sortedWith(compareBy<Triple<Int, Int, String>> { it.first }.thenBy { it.second })
            .firstOrNull()?.third ?: unique.first()
    }

    private fun probeUrl(baseUrl: String, path: String): Boolean {
        val req = Request.Builder()
            .url("$baseUrl$path")
            .withBearerAuth(baseUrl)
            .get()
            .build()
        return runCatching {
            probeHttpClient.newCall(req).execute().use { resp ->
                resp.isSuccessful || resp.code == 401
            }
        }.getOrDefault(false)
    }

    internal suspend fun performAuthenticatedRequest(
        baseUrl: String,
        method: String,
        path: String,
        bodyJson: String? = null,
    ): String = withContext(Dispatchers.IO) {
        val normalized = normalizeBaseUrl(baseUrl)
        if (normalized.isBlank()) throw RemoteApiException("No host configured", 0)
        val effectiveBase = resolveEffectiveBaseUrlBlocking(normalized)
        val reqBuilder = Request.Builder()
            .url("$effectiveBase$path")
            .withBearerAuth(normalized)
            .header("Accept", "application/json")
        when (method) {
            "GET" -> reqBuilder.get()
            "DELETE" -> reqBuilder.delete()
            "POST" -> reqBuilder.post((bodyJson ?: "{}").toRequestBody(JSON_MEDIA))
            "PUT" -> reqBuilder.put((bodyJson ?: "{}").toRequestBody(JSON_MEDIA))
            "PATCH" -> reqBuilder.patch((bodyJson ?: "{}").toRequestBody(JSON_MEDIA))
            else -> reqBuilder.method(method, bodyJson?.toRequestBody(JSON_MEDIA))
        }
        httpClient.newCall(reqBuilder.build()).execute().use { resp ->
            val raw = resp.body?.string().orEmpty()
            if (!resp.isSuccessful) {
                throw RemoteApiException("HTTP ${resp.code}", resp.code)
            }
            raw
        }
    }

    internal suspend fun performAuthenticatedRawGet(
        baseUrl: String,
        path: String,
    ): ByteArray = withContext(Dispatchers.IO) {
        val normalized = normalizeBaseUrl(baseUrl)
        if (normalized.isBlank()) throw RemoteApiException("No host configured", 0)
        val effectiveBase = resolveEffectiveBaseUrlBlocking(normalized)
        val req = Request.Builder()
            .url("$effectiveBase$path")
            .withBearerAuth(normalized)
            .get()
            .build()
        httpClient.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) {
                throw RemoteApiException("HTTP ${resp.code}", resp.code)
            }
            resp.body?.bytes() ?: ByteArray(0)
        }
    }

    internal suspend fun performAuthenticatedBinaryPost(
        baseUrl: String,
        path: String,
        payload: ByteArray,
    ): String = withContext(Dispatchers.IO) {
        val normalized = normalizeBaseUrl(baseUrl)
        if (normalized.isBlank()) throw RemoteApiException("No host configured", 0)
        val effectiveBase = resolveEffectiveBaseUrlBlocking(normalized)
        val req = Request.Builder()
            .url("$effectiveBase$path")
            .withBearerAuth(normalized)
            .post(payload.toRequestBody(OCTET_MEDIA))
            .build()
        httpClient.newCall(req).execute().use { resp ->
            val raw = resp.body?.string().orEmpty()
            if (!resp.isSuccessful) {
                throw RemoteApiException("HTTP ${resp.code}", resp.code)
            }
            raw
        }
    }

    suspend fun getInfo(baseUrl: String): HostInfoResponse {
        val startNs = System.nanoTime()
        return try {
            val info = try {
                requestJson<HostInfoResponse>(baseUrl, "GET", "/api/info")
            } catch (err: RemoteApiException) {
                if (err.statusCode != 404) throw err
                // Fallback for Pebble Bot host-daemon (:3789) which exposes /api/bootstrap and /api/health
                fetchPebbleBotHostInfo(baseUrl) ?: throw err
            }
            val elapsedMs = ((System.nanoTime() - startNs) / 1_000_000L).coerceAtLeast(0L)
            ClientDiagnosticsLogger.log(
                level = if (elapsedMs >= 1500L) "warn" else "info",
                category = "perf",
                message = "host_connect_perf (${elapsedMs}ms)",
                fields = mapOf(
                    "connectMs" to elapsedMs.toString(),
                    "host" to info.hostname.ifBlank { baseUrl },
                    "status" to "ok",
                ),
            )
            info
        } catch (err: Throwable) {
            val elapsedMs = ((System.nanoTime() - startNs) / 1_000_000L).coerceAtLeast(0L)
            ClientDiagnosticsLogger.log(
                level = "warn",
                category = "perf",
                message = "host_connect_perf failed (${elapsedMs}ms)",
                fields = mapOf(
                    "connectMs" to elapsedMs.toString(),
                    "host" to baseUrl,
                    "status" to "error",
                    "err" to (err.message ?: err.javaClass.simpleName).take(160),
                ),
            )
            throw err
        }
    }

    private suspend fun fetchPebbleBotHostInfo(baseUrl: String): HostInfoResponse? = withContext(Dispatchers.IO) {
        val bootRaw = fetchRawJson(baseUrl, "/api/bootstrap") ?: fetchRawJson(baseUrl, "/api/health") ?: return@withContext null
        val obj = runCatching { json.parseToJsonElement(bootRaw).jsonObject }.getOrNull() ?: return@withContext null
        val selfObj = obj["self"] as? JsonObject ?: obj["node"] as? JsonObject ?: obj
        val hostname = firstString(selfObj, "hostname", "deviceName", "name", "displayName", "label")
            .ifBlank { firstString(obj, "hostname", "hostName", "name") }
        val nodeId = firstString(selfObj, "nodeId", "peerId", "id")
            .ifBlank { firstString(obj, "nodeId", "peerId", "id") }
        val os = firstString(selfObj, "os", "platform").ifBlank { firstString(obj, "os", "platform") }
        val arch = firstString(selfObj, "arch").ifBlank { firstString(obj, "arch") }
        HostInfoResponse(
            hostname = cleanDeviceLabel(hostname.ifBlank { nodeId.ifBlank { hostDisplayLabel(baseUrl) } }),
            os = os,
            arch = arch,
            nodeId = nodeId,
        )
    }

    suspend fun getDisplays(baseUrl: String): List<DisplayInfo> =
        requestJson<DisplaysResponse>(baseUrl, "GET", "/api/desktop/displays").displays

    suspend fun requestHostPermission(baseUrl: String, permission: String, openSettings: Boolean = true): Boolean {
        val body = json.encodeToString(PermissionRequestPayload(permission = permission, openSettings = openSettings))
        return runCatching {
            requestJson<Map<String, Boolean>>(baseUrl, "POST", "/api/desktop/permissions/request", body)
            true
        }.getOrElse { err ->
            if (err is RemoteApiException && err.statusCode == 404) false else throw err
        }
    }

    /**
     * Fetches remote daemon settings (`GET /api/settings`).
     * Returns `null` gracefully on 404 so older daemons never crash the client.
     */
    suspend fun getSettings(baseUrl: String): RemoteSettings? {
        return try {
            requestJson<RemoteSettings>(baseUrl, "GET", "/api/settings")
        } catch (e: RemoteApiException) {
            if (e.statusCode == 404) null else throw e
        }
    }

    /**
     * Updates remote daemon settings (`PATCH /api/settings`).
     * Returns `null` gracefully on 404 so local settings remain authoritative on older daemons.
     */
    suspend fun patchSettings(baseUrl: String, settings: RemoteSettings): RemoteSettings? {
        val body = json.encodeToString(settings)
        return try {
            requestJson<RemoteSettings>(baseUrl, "PATCH", "/api/settings", body)
        } catch (e: RemoteApiException) {
            if (e.statusCode == 404) null else throw e
        }
    }

    /**
     * Fetches host diagnostics (`GET /api/diagnostics`).
     * Returns `null` gracefully on 404.
     */
    suspend fun getDiagnostics(baseUrl: String): HostDiagnostics? {
        return try {
            requestJson<HostDiagnostics>(baseUrl, "GET", "/api/diagnostics")
        } catch (e: RemoteApiException) {
            if (e.statusCode == 404) null else throw e
        }
    }

    // =========================================================================
    // Auto-Update API (shared contract with desktop-backend-web / bot-hub)
    // =========================================================================

    suspend fun getUpdateStatus(baseUrl: String): UpdateStatus? {
        return try {
            requestJson<UpdateStatus>(baseUrl, "GET", "/api/update/status")
        } catch (e: RemoteApiException) {
            if (e.statusCode == 404 || e.statusCode == 405 || e.statusCode == 501) null else throw e
        }
    }

    suspend fun checkForUpdates(baseUrl: String): UpdateStatus? {
        return try {
            requestJson<UpdateStatus>(baseUrl, "POST", "/api/update/check", "{}")
        } catch (e: RemoteApiException) {
            if (e.statusCode == 404 || e.statusCode == 405 || e.statusCode == 501) null else throw e
        }
    }

    suspend fun applyUpdate(baseUrl: String): UpdateStatus {
        return requestJson<UpdateStatus>(baseUrl, "POST", "/api/update/apply", "{}")
    }

    suspend fun cancelUpdate(baseUrl: String): UpdateStatus {
        return requestJson<UpdateStatus>(baseUrl, "POST", "/api/update/cancel", "{}")
    }

    suspend fun patchUpdateConfig(baseUrl: String, patch: UpdateConfigPatch): UpdateStatus? {
        val body = json.encodeToString(patch)
        return try {
            requestJson<UpdateStatus>(baseUrl, "PATCH", "/api/update/config", body)
        } catch (e: RemoteApiException) {
            if (e.statusCode == 404 || e.statusCode == 405 || e.statusCode == 501) null else throw e
        }
    }

    suspend fun fetchUpdateManifest(
        manifestUrl: String = ApkSelfUpdater.UPDATE_MANIFEST_URL,
    ): UpdateManifestPayload = withContext(Dispatchers.IO) {
        val req = Request.Builder()
            .url(manifestUrl)
            .header("Accept", "application/json")
            .get()
            .build()
        httpClient.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) {
                throw RemoteApiException("Update manifest request failed: HTTP ${resp.code}", resp.code)
            }
            val raw = resp.body?.string().orEmpty()
            json.decodeFromString<UpdateManifestPayload>(raw)
        }
    }

    suspend fun fetchLatestGitHubRelease(
        apiUrl: String = ApkSelfUpdater.GITHUB_LATEST_RELEASE_URL,
    ): UpdateReleaseInfo? = withContext(Dispatchers.IO) {
        val req = Request.Builder()
            .url(apiUrl)
            .header("Accept", "application/vnd.github+json")
            .get()
            .build()
        httpClient.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) {
                throw RemoteApiException("GitHub release check failed: HTTP ${resp.code}", resp.code)
            }
            val raw = resp.body?.string().orEmpty()
            json.decodeFromString<GitHubLatestReleasePayload>(raw).toReleaseInfo()
        }
    }

    fun buildDesktopFrameUrl(
        baseUrl: String,
        target: String = "local",
        quality: Int = 65,
    ): String {
        val normalized = normalizeBaseUrl(baseUrl)
        val cleanTarget = target.trim().ifBlank { "local" }
        val encTarget = URLEncoder.encode(cleanTarget, "UTF-8")
        val clampedQuality = quality.coerceIn(10, 95)
        return "$normalized/api/desktop/frame?target=$encTarget&quality=$clampedQuality"
    }

    suspend fun fetchDesktopFrameResult(
        baseUrl: String,
        target: String = "local",
        quality: Int = 65,
    ): DesktopFrameFetchResult = withContext(Dispatchers.IO) {
        val normalized = normalizeBaseUrl(baseUrl)
        if (normalized.isBlank()) return@withContext DesktopFrameFetchResult.Error
        val effectiveBase = runCatching { resolveEffectiveBaseUrlBlocking(normalized) }.getOrNull()
            ?: return@withContext DesktopFrameFetchResult.Error
        val url = buildDesktopFrameUrl(effectiveBase, target = target, quality = quality)
        val req = Request.Builder()
            .url(url)
            .withBearerAuth(normalized)
            .header("Accept", "image/jpeg, image/*")
            .get()
            .build()
        runCatching {
            httpClient.newCall(req).execute().use { resp ->
                if (!resp.isSuccessful) {
                    val raw = resp.body?.string().orEmpty()
                    val code = runCatching {
                        json.parseToJsonElement(raw).jsonObject["code"]?.jsonPrimitive?.content?.trim()?.lowercase()
                    }.getOrNull()
                    return@use when (code) {
                        DesktopV2WireCore.ERR_DISPLAY_ASLEEP -> DesktopFrameFetchResult.DisplayAsleep
                        DesktopV2WireCore.ERR_SCREEN_LOCKED -> DesktopFrameFetchResult.ScreenLocked
                        else -> DesktopFrameFetchResult.Error
                    }
                }
                val bytes = resp.body?.bytes() ?: return@use DesktopFrameFetchResult.Error
                if (bytes.isEmpty()) DesktopFrameFetchResult.Error else DesktopFrameFetchResult.Bytes(bytes)
            }
        }.getOrDefault(DesktopFrameFetchResult.Error)
    }

    suspend fun fetchDesktopFrame(
        baseUrl: String,
        target: String = "local",
        quality: Int = 65,
    ): ByteArray? = when (val result = fetchDesktopFrameResult(baseUrl = baseUrl, target = target, quality = quality)) {
        is DesktopFrameFetchResult.Bytes -> result.data
        else -> null
    }

    suspend fun listVaultItems(baseUrl: String, kind: String = "", query: String = ""): List<VaultItem> {
        val params = buildList {
            if (kind.isNotBlank()) add("kind=${URLEncoder.encode(kind, "UTF-8")}")
            if (query.isNotBlank()) add("q=${URLEncoder.encode(query, "UTF-8")}")
        }
        val suffix = if (params.isEmpty()) "" else "?" + params.joinToString("&")
        return requestJson<VaultListResponse>(baseUrl, "GET", "/api/vault/items$suffix").items
    }

    suspend fun createVaultItem(baseUrl: String, req: CreateVaultItemRequest): VaultItem {
        val body = json.encodeToString(req)
        return requestJson(baseUrl, "POST", "/api/vault/items", body)
    }

    suspend fun updateVaultItem(baseUrl: String, id: String, req: UpdateVaultItemRequest): VaultItem {
        val enc = URLEncoder.encode(id, "UTF-8")
        val body = json.encodeToString(req)
        return requestJson(baseUrl, "PUT", "/api/vault/items/$enc", body)
    }

    suspend fun deleteVaultItem(baseUrl: String, id: String) {
        val enc = URLEncoder.encode(id, "UTF-8")
        requestJson<Map<String, Boolean>>(baseUrl, "DELETE", "/api/vault/items/$enc")
    }

    suspend fun getVaultItemTotp(baseUrl: String, id: String): TotpResponse {
        val enc = URLEncoder.encode(id, "UTF-8")
        return requestJson(baseUrl, "GET", "/api/vault/items/$enc/totp")
    }

    suspend fun revealVaultItem(baseUrl: String, id: String): VaultRevealedItem {
        val enc = URLEncoder.encode(id, "UTF-8")
        return requestJson(baseUrl, "POST", "/api/vault/items/$enc/reveal", "{}")
    }

    suspend fun probeAutofill(baseUrl: String): AutofillProbeResponse =
        requestJson(baseUrl, "POST", "/api/autofill/probe", "{}")

    suspend fun matchAutofill(baseUrl: String): AutofillMatchResponse =
        requestJson(baseUrl, "POST", "/api/autofill/match", "{}")

    suspend fun issueAutofillChallenge(baseUrl: String, req: AutofillChallengeRequest): AutofillChallenge {
        val body = json.encodeToString(req)
        return requestJson<AutofillChallengeResponse>(baseUrl, "POST", "/api/autofill/challenge", body).challenge
    }

    suspend fun executeAutofill(baseUrl: String, req: AutofillExecuteRequest): AutofillExecuteResult {
        val body = json.encodeToString(req)
        return requestJson<AutofillExecuteResponse>(baseUrl, "POST", "/api/autofill/execute", body).result
    }

    suspend fun listAutofillAudit(baseUrl: String): List<AuditEvent> =
        requestJson<AuditListResponse>(baseUrl, "GET", "/api/autofill/audit").events

    // -------------------------------------------------------------------------
    // Mesh QR Pairing API
    // -------------------------------------------------------------------------
    suspend fun createMeshInvite(baseUrl: String = getSavedHostUrl()): MeshInvite =
        requestJson<MeshInviteResponse>(baseUrl, "POST", "/api/mesh/invites", "{}").invite

    suspend fun deleteMeshInvite(id: String, baseUrl: String = getSavedHostUrl()): Boolean {
        val enc = URLEncoder.encode(id, "UTF-8")
        return try {
            requestJson<MeshRevokeResponse>(baseUrl, "DELETE", "/api/mesh/invites/$enc").ok
        } catch (e: RemoteApiException) {
            if (e.statusCode == 404) false else throw e
        }
    }

    suspend fun joinViaPairingUri(
        uri: String,
        onPendingApproval: ((sasCode: String, requestId: String) -> Unit)? = null,
    ): MeshJoinBootstrap {
        val parsed = ParsedPairingUri.parse(uri).getOrThrow()
        val (effectiveHost, persistedHost) = withContext(Dispatchers.IO) {
            tunnelController.resolveJoinEndpointBlocking(parsed)
        }
        val req = MeshJoinRequest(
            inviteId = parsed.inviteId,
            token = parsed.token,
            deviceName = getLocalDeviceName(),
            os = "android",
            arch = getLocalArch(),
            peerId = getOrCreateLocalPeerId(),
        )
        val body = json.encodeToString(req)
        val joinResp = requestJson<MeshJoinResponse>(
            baseUrl = effectiveHost,
            method = "POST",
            path = "/api/mesh/join",
            bodyJson = body,
            includeAuth = false,
        )

        val bootstrap = if (joinResp.status.equals("pending", ignoreCase = true) && joinResp.requestId.isNotBlank()) {
            if (joinResp.pollNonce.isBlank()) {
                throw RemoteApiException("Missing poll nonce for pending pairing request", 502)
            }
            onPendingApproval?.invoke(joinResp.sasCode, joinResp.requestId)
            pollJoinRequestApproval(effectiveHost, joinResp.requestId, joinResp.pollNonce)
        } else {
            joinResp.bootstrap ?: throw RemoteApiException("Pairing response missing bootstrap", 502)
        }

        if (bootstrap.hostUrl.isNotBlank() && !PebbleTunnel.isTunnelUrl(persistedHost)) {
            val returnedHost = normalizeBaseUrl(bootstrap.hostUrl)
            if (!returnedHost.equals(persistedHost, ignoreCase = true)) {
                throw RemoteApiException("Host URL mismatch in pairing bootstrap", 400)
            }
        }

        saveHostUrl(persistedHost, name = bootstrap.inviterName.ifBlank { parsed.hostname })
        if (bootstrap.sessionToken.isNotBlank() || bootstrap.meshId.isNotBlank()) {
            saveMeshSession(bootstrap.meshId, bootstrap.sessionToken, persistedHost)
        }
        return bootstrap
    }

    private suspend fun pollJoinRequestApproval(
        hostUrl: String,
        requestId: String,
        pollNonce: String,
    ): MeshJoinBootstrap {
        val encId = URLEncoder.encode(requestId, "UTF-8")
        val deadlineMs = System.currentTimeMillis() + 95_000L
        var retryDelayMs = pollJoinRetryDelayMs.coerceAtLeast(0L)
        while (System.currentTimeMillis() < deadlineMs) {
            val poll = requestJson<MeshJoinResponse>(
                baseUrl = hostUrl,
                method = "GET",
                path = "/api/mesh/join-requests/$encId?wait=1",
                includeAuth = false,
                extraHeaders = mapOf("X-Pebble-Join-Nonce" to pollNonce),
                client = longPollHttpClient,
            )
            when (poll.status.lowercase()) {
                "approved" -> return poll.bootstrap
                    ?: throw RemoteApiException("Approved pairing response missing bootstrap", 502)
                "rejected" -> throw RemoteApiException("Pairing request rejected by host", 403)
                "expired" -> throw RemoteApiException("Pairing request expired", 408)
                else -> {
                    if (retryDelayMs > 0L) {
                        delay(retryDelayMs)
                        retryDelayMs = (retryDelayMs * 2L).coerceAtMost(1_000L)
                    }
                }
            }
        }
        throw RemoteApiException("Pairing confirmation timed out", 408)
    }

    suspend fun refreshMeshPeers(baseUrl: String = getSavedHostUrl()): List<MeshPeer> {
        return try {
            val resp = requestJson<MeshPeersResponse>(baseUrl, "GET", "/api/mesh/peers")
            if (resp.peers.isNotEmpty() && !resp.degraded) return resp.peers
            // If empty or degraded on desktop daemon, still try Pebble Bot fallback if reachable
            val botPeers = fetchPebbleDaemonMeshPeers(baseUrl)
            botPeers.ifEmpty { resp.peers }
        } catch (err: RemoteApiException) {
            if (err.statusCode != 404 && err.statusCode != 503) throw err
            val botPeers = fetchPebbleDaemonMeshPeers(baseUrl)
            if (botPeers.isNotEmpty()) botPeers else throw err
        }
    }

    private suspend fun fetchRawJson(baseUrl: String, path: String): String? = withContext(Dispatchers.IO) {
        val normalized = normalizeBaseUrl(baseUrl)
        if (normalized.isBlank()) return@withContext null
        val effectiveBase = runCatching { resolveEffectiveBaseUrlBlocking(normalized) }.getOrNull() ?: return@withContext null
        val req = Request.Builder()
            .url("$effectiveBase$path")
            .withBearerAuth(normalized)
            .get()
            .build()
        runCatching {
            httpClient.newCall(req).execute().use { resp ->
                if (!resp.isSuccessful) return@use null
                resp.body?.string()?.takeIf { it.isNotBlank() }
            }
        }.getOrNull()
    }

    internal fun persistBootstrapMeshHints(baseUrl: String, bootRaw: String?) {
        if (bootRaw.isNullOrBlank()) return
        val hintKey = normalizeBaseUrl(baseUrl).lowercase()
        if (hintKey.isBlank()) return
        val root = runCatching { json.parseToJsonElement(bootRaw).jsonObject }.getOrNull() ?: return
        val entryLinks = (root["meshEntryLinks"] as? JsonArray)
            ?.mapNotNull { (it as? JsonPrimitive)?.contentOrNull?.trim() }
            ?.filter { it.isNotEmpty() }
            .orEmpty()
        if (entryLinks.isNotEmpty()) {
            meshHintStore.saveEntryHints(entryLinks, hintKey)
        }
        val directLink = (root["directMeshLink"] as? JsonPrimitive)?.contentOrNull?.trim().orEmpty()
        if (directLink.isNotEmpty()) {
            meshHintStore.saveDirectHint(directLink, hintKey)
        }
    }

    private suspend fun fetchPebbleDaemonMeshPeers(baseUrl: String): List<MeshPeer> = coroutineScope {
        val clusterDeferred = async { fetchRawJson(baseUrl, "/api/cluster/status") }
        val bootDeferred = async { fetchRawJson(baseUrl, "/api/bootstrap") }
        val clusterRaw = clusterDeferred.await()
        val bootRaw = bootDeferred.await()
        persistBootstrapMeshHints(baseUrl, bootRaw)
        parsePebbleDaemonMeshPeers(clusterRaw, bootRaw)
    }

    private fun parsePebbleDaemonMeshPeers(clusterRaw: String?, bootRaw: String?): List<MeshPeer> {
        val peers = mutableListOf<MeshPeer>()
        val seen = mutableSetOf<String>()

        fun addNode(obj: JsonObject, isSelfHint: Boolean = false) {
            val id = firstString(obj, "peerId", "nodeId", "id", "hostId")
            val rawName = firstString(obj, "deviceName", "hostname", "name", "displayName", "label")
            val hostUrl = firstString(obj, "desktopUrl", "remoteDesktopUrl", "hostUrl", "url", "endpoint", "lanUrl")
            val os = firstString(obj, "os", "platform")
            val arch = firstString(obj, "arch")
            val online = obj["online"]?.jsonPrimitive?.booleanOrNull
                ?: obj["connected"]?.jsonPrimitive?.booleanOrNull
                ?: (firstString(obj, "status", "state").lowercase() in setOf("online", "connected", "ready", "active"))
            val isSelf = isSelfHint || (obj["isSelf"]?.jsonPrimitive?.booleanOrNull == true) ||
                (obj["self"]?.jsonPrimitive?.booleanOrNull == true)
            val key = (id.ifBlank { rawName.ifBlank { hostUrl } }).lowercase()
            if (key.isBlank() || !seen.add(key)) return
            val desktopTarget = firstString(obj, "desktopTarget").ifBlank {
                if (id.isNotBlank()) "host:$id" else ""
            }
            peers.add(
                MeshPeer(
                    id = id.ifBlank { key },
                    peerId = id.ifBlank { key },
                    deviceName = cleanDeviceLabel(rawName.ifBlank { id }),
                    os = os,
                    arch = arch,
                    online = online || isSelf,
                    isSelf = isSelf,
                    hostUrl = hostUrl,
                    desktopTarget = desktopTarget,
                    source = "pebble-mesh",
                    allowPeerView = true,
                    allowPeerControl = true,
                ),
            )
        }

        fun extractFromRoot(raw: String?) {
            if (raw.isNullOrBlank()) return
            val root = runCatching { json.parseToJsonElement(raw).jsonObject }.getOrNull() ?: return
            (root["self"] as? JsonObject)?.let { addNode(it, isSelfHint = true) }
            val arrayKeys = listOf("peers", "nodes", "hosts", "members", "meshEntryLinks", "entries")
            for (k in arrayKeys) {
                val arr = root[k] as? JsonArray ?: continue
                for (el in arr) {
                    (el as? JsonObject)?.let { addNode(it) }
                }
            }
            val clusterObj = root["cluster"] as? JsonObject
            if (clusterObj != null) {
                (clusterObj["self"] as? JsonObject)?.let { addNode(it, isSelfHint = true) }
                for (k in arrayKeys) {
                    val arr = clusterObj[k] as? JsonArray ?: continue
                    for (el in arr) {
                        (el as? JsonObject)?.let { addNode(it) }
                    }
                }
            }
        }

        extractFromRoot(clusterRaw)
        extractFromRoot(bootRaw)
        return peers
    }

    private fun firstString(obj: JsonObject, vararg keys: String): String {
        for (k in keys) {
            val v = runCatching { obj[k]?.jsonPrimitive?.content?.trim() }.getOrNull()
            if (!v.isNullOrBlank()) return v
        }
        return ""
    }

    suspend fun revokeMeshPeer(id: String, baseUrl: String = getSavedHostUrl()): Boolean {
        val enc = URLEncoder.encode(id, "UTF-8")
        return requestJson<MeshRevokeResponse>(baseUrl, "DELETE", "/api/mesh/peers/$enc").ok
    }

    suspend fun leaveMeshNetwork(baseUrl: String = getSavedHostUrl()): Boolean {
        return requestJson<MeshRevokeResponse>(baseUrl, "POST", "/api/mesh/leave", "{}").ok
    }

    // -------------------------------------------------------------------------
    // Desktop V2 Dual-WebSocket Streaming (`/ws/desktop/v2` + `/ws/desktop/control`)
    // -------------------------------------------------------------------------
    fun connectDesktopV2(
        baseUrl: String,
        displayId: String,
        codec: String = "auto",
        quality: String = "auto",
        fps: Int = 60,
        target: String? = null,
        callbacks: V2StreamCallbacks,
    ) {
        disconnectDesktopStream()
        val normalized = normalizeBaseUrl(baseUrl)
        if (normalized.isBlank()) {
            callbacks.onError("No host configured")
            return
        }
        val gen = connectionGen.incrementAndGet()

        streamIoExecutor.execute {
            if (connectionGen.get() != gen) return@execute

            val effectiveBase = try {
                resolveEffectiveBaseUrlBlocking(normalized)
            } catch (err: Throwable) {
                if (connectionGen.get() == gen) {
                    callbacks.onError(err.message ?: "Failed to start mesh tunnel")
                }
                return@execute
            }
            if (connectionGen.get() != gen) return@execute

            val videoUrl = buildV2VideoWsUrl(effectiveBase, displayId, codec, quality, fps, target)
            val controlUrl = buildV2ControlWsUrl(effectiveBase, displayId, target)

            val videoReq = Request.Builder()
                .url(videoUrl)
                .withBearerAuth(normalized)
                .build()
            val controlReq = Request.Builder()
                .url(controlUrl)
                .withBearerAuth(normalized)
                .build()

            if (connectionGen.get() != gen) return@execute

            // Open Video WS and Control WS in parallel with zero serial HTTP blocking
            val vWs = httpClient.newWebSocket(
                videoReq,
                object : WebSocketListener() {
                    private var lastCodecConfigPayload: ByteString? = null
                    private var lastCodecConfigCodec: Int = -1
                    private var lastCodecConfigW: Int = -1
                    private var lastCodecConfigH: Int = -1

                    override fun onOpen(webSocket: WebSocket, response: Response) {
                        if (connectionGen.get() != gen) {
                            runCatching { webSocket.close(1000, "stale") }
                            return
                        }
                        callbacks.onVideoOpen()
                        webSocket.send("""{"type":"ping","ts":${System.currentTimeMillis()}}""")
                    }

                    override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                        if (connectionGen.get() != gen) return
                        // Zero-copy header parse directly on Okio ByteString (no full-frame copy)
                        val header = DesktopV2Wire.parseHeader(bytes) ?: return
                        when (header.msgType) {
                            DesktopV2Wire.MSG_CODEC_CONFIG -> {
                                val payloadLen = header.payloadLen.toInt()
                                if (header.codec == lastCodecConfigCodec &&
                                    header.width == lastCodecConfigW &&
                                    header.height == lastCodecConfigH &&
                                    DesktopV2Wire.matchesRawCodecConfig(bytes, payloadLen, lastCodecConfigPayload)
                                ) {
                                    return
                                }
                                val cfg = DesktopV2Wire.parseCodecConfig(
                                    bytes,
                                    offset = DesktopV2Wire.HEADER_SIZE,
                                    length = payloadLen,
                                ) ?: return
                                lastCodecConfigCodec = header.codec
                                lastCodecConfigW = header.width
                                lastCodecConfigH = header.height
                                lastCodecConfigPayload = bytes.substring(
                                    DesktopV2Wire.HEADER_SIZE,
                                    DesktopV2Wire.HEADER_SIZE + payloadLen,
                                )
                                callbacks.onCodecConfig(header, cfg)
                            }

                            DesktopV2Wire.MSG_VIDEO_FRAME -> {
                                val bufCallback = callbacks.onVideoFrameBuffer
                                if (bufCallback != null) {
                                    bufCallback(
                                        header,
                                        bytes.asByteBuffer(),
                                        DesktopV2Wire.HEADER_SIZE,
                                        header.payloadLen.toInt(),
                                    )
                                } else {
                                    val raw = bytes.toByteArray()
                                    callbacks.onVideoFrame(
                                        header,
                                        raw,
                                        DesktopV2Wire.HEADER_SIZE,
                                        header.payloadLen.toInt(),
                                    )
                                }
                            }

                            DesktopV2Wire.MSG_STILL_JPEG -> {
                                val raw = bytes.toByteArray()
                                callbacks.onStillJpeg(
                                    header,
                                    raw,
                                    DesktopV2Wire.HEADER_SIZE,
                                    header.payloadLen.toInt(),
                                )
                            }
                        }
                    }

                    override fun onMessage(webSocket: WebSocket, text: String) {
                        if (connectionGen.get() != gen) return
                        handleV2TextMessage(text, callbacks)
                    }

                    override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                        if (connectionGen.get() != gen) return
                        val msg = if (response?.code == 401) {
                            "HTTP 401: Unauthorized — please re-pair via QR code"
                        } else {
                            t.message ?: "V2 video WebSocket connection failed"
                        }
                        callbacks.onError(msg)
                    }

                    override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                        if (connectionGen.get() != gen) return
                        dispatchV2VideoSocketClosed(code, reason, callbacks)
                    }
                },
            )

            val cWs = httpClient.newWebSocket(
                controlReq,
                object : WebSocketListener() {
                    override fun onOpen(webSocket: WebSocket, response: Response) {
                        if (connectionGen.get() != gen) {
                            runCatching { webSocket.close(1000, "stale") }
                            return
                        }
                        callbacks.onControlOpen()
                        webSocket.send(nextTrackedPingPayload())
                    }

                    override fun onMessage(webSocket: WebSocket, text: String) {
                        if (connectionGen.get() != gen) return
                        handleV2TextMessage(text, callbacks)
                    }

                    override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                        // Video stream continues independently if control momentarily drops
                    }

                    override fun onClosed(webSocket: WebSocket, code: Int, reason: String) = Unit
                },
            )

            if (connectionGen.get() != gen) {
                runCatching { vWs.cancel() }
                runCatching { cWs.cancel() }
            } else {
                videoWebSocket.getAndSet(vWs)?.let { prev -> runCatching { prev.close(1000, "replaced") } }
                controlWebSocket.getAndSet(cWs)?.let { prev -> runCatching { prev.close(1000, "replaced") } }
            }
        }
    }

    // -------------------------------------------------------------------------
    // Desktop Audio WebSocket (`/ws/desktop/audio`)
    // -------------------------------------------------------------------------
    fun connectDesktopAudio(
        baseUrl: String,
        displayId: String = "main",
        target: String? = null,
        callbacks: AudioStreamCallbacks,
    ) {
        disconnectDesktopAudio()
        val normalized = normalizeBaseUrl(baseUrl)
        if (normalized.isBlank()) return
        val gen = audioConnectionGen.incrementAndGet()

        streamIoExecutor.execute {
            if (audioConnectionGen.get() != gen) return@execute

            val effectiveBase = try {
                resolveEffectiveBaseUrlBlocking(normalized)
            } catch (err: Throwable) {
                if (audioConnectionGen.get() == gen) {
                    callbacks.onError(err.message ?: "Failed to start mesh tunnel")
                }
                return@execute
            }
            if (audioConnectionGen.get() != gen) return@execute

            val audioUrl = buildV2AudioWsUrl(effectiveBase, displayId, target)
            val audioReq = Request.Builder()
                .url(audioUrl)
                .withBearerAuth(normalized)
                .build()

            if (audioConnectionGen.get() != gen) return@execute

            val aWs = httpClient.newWebSocket(
                audioReq,
                object : WebSocketListener() {
                    override fun onOpen(webSocket: WebSocket, response: Response) {
                        if (audioConnectionGen.get() != gen) {
                            runCatching { webSocket.close(1000, "stale") }
                            return
                        }
                        callbacks.onOpen()
                    }

                    override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                        if (audioConnectionGen.get() != gen) return
                        callbacks.onPcmFrame(bytes.asByteBuffer())
                    }

                    override fun onMessage(webSocket: WebSocket, text: String) {
                        if (audioConnectionGen.get() != gen) return
                        DesktopV2Wire.parseAudioFormatFast(text)?.let { fmt ->
                            callbacks.onFormat(fmt.sampleRate, fmt.channels)
                            return
                        }
                        runCatching {
                            val obj = json.parseToJsonElement(text).jsonObject
                            val rate = obj["sampleRate"]?.jsonPrimitive?.intOrNull
                                ?: obj["sample_rate"]?.jsonPrimitive?.intOrNull
                            val channels = obj["channels"]?.jsonPrimitive?.intOrNull
                            if (rate != null && rate > 0) {
                                callbacks.onFormat(rate, channels ?: 2)
                            }
                        }
                    }

                    override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                        if (audioConnectionGen.get() != gen) return
                        callbacks.onError(t.message ?: "Audio stream unavailable")
                    }

                    override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                        if (audioConnectionGen.get() != gen) return
                        callbacks.onClosed()
                    }
                },
            )

            if (audioConnectionGen.get() != gen) {
                runCatching { aWs.cancel() }
            } else {
                audioWebSocket.getAndSet(aWs)?.let { prev -> runCatching { prev.close(1000, "replaced") } }
            }
        }
    }

    fun disconnectDesktopAudio() {
        audioConnectionGen.incrementAndGet()
        val aWs = audioWebSocket.getAndSet(null) ?: return
        streamIoExecutor.execute {
            runCatching { aWs.close(1000, "audio disconnect") }
        }
    }

    private fun handleV2TextMessage(text: String, callbacks: V2StreamCallbacks) {
        // Single-pass message-type dispatch without per-frame `.lowercase()` String/Locale allocation:
        // canonical wire types are already lowercase ASCII; only normalize if an uppercase char is present.
        val rawType = DesktopV2Wire.parseMessageTypeFast(text)
        val msgType = if (rawType == null) {
            null
        } else {
            var hasUpper = false
            for (i in 0 until rawType.length) {
                val c = rawType[i]
                if (c in 'A'..'Z') {
                    hasUpper = true
                    break
                }
            }
            if (hasUpper) rawType.lowercase(Locale.ROOT) else rawType
        }
        when (msgType) {
            "input_ack" -> return
            "pong" -> {
                handleIncomingPong(text, callbacks)
                return
            }
            "cursor_shape" -> {
                parseCursorShapeFast(text)?.let { shape ->
                    callbacks.onCursorShape(shape)
                    return
                }
            }
            "video_qos", "video_ready" -> {
                DesktopV2Wire.parseVideoTelemetryFast(text)?.let { tel ->
                    callbacks.onTelemetry(tel.codec, tel.fps, tel.bitrateKbps, null, null)
                    return
                }
            }
            "meta", "display_metrics" -> {
                DesktopV2Wire.parseMetaTelemetryFast(text)?.let { meta ->
                    callbacks.onTelemetry(null, meta.fps, meta.bitrateKbps, meta.width, meta.height)
                    return
                }
            }
            "target_state" -> {
                DesktopV2Wire.parseTargetStateFast(text)?.let { ts ->
                    if (ts.state == "permission_denied" || ts.code == DesktopV2Wire.ERR_SCREEN_RECORDING_DENIED) {
                        callbacks.onPermissionDenied(ts.error.ifBlank { "Screen Recording permission required on host." })
                    } else if (ts.state == "offline" || ts.code == DesktopV2Wire.ERR_TARGET_OFFLINE) {
                        callbacks.onError(ts.error.ifBlank { "Target desktop is offline." })
                    }
                    return
                }
            }
            "error" -> {
                DesktopV2Wire.parseErrorEventFast(text)?.let { ev ->
                    if (ev.permissionRequired || ev.code == DesktopV2Wire.ERR_SCREEN_RECORDING_DENIED) {
                        callbacks.onPermissionDenied(ev.error.ifBlank { "Screen Recording permission required on host." })
                    } else if (ev.error.isNotBlank()) {
                        callbacks.onError(ev.error)
                    }
                    return
                }
            }
        }
        runCatching {
            val obj = json.parseToJsonElement(text).jsonObject
            when (obj["type"]?.jsonPrimitive?.content?.lowercase().orEmpty()) {
                "video_ready", "video_qos" -> {
                    val codec = obj["codec"]?.jsonPrimitive?.content?.uppercase()?.ifBlank { null }
                    val fps = obj["fps"]?.jsonPrimitive?.intOrNull
                    val bitrate = obj["bitrateKbps"]?.jsonPrimitive?.intOrNull
                    callbacks.onTelemetry(codec, fps, bitrate, null, null)
                }

                "meta", "display_metrics" -> {
                    val w = obj["imageWidth"]?.jsonPrimitive?.intOrNull
                        ?: obj["pixelWidth"]?.jsonPrimitive?.intOrNull
                    val h = obj["imageHeight"]?.jsonPrimitive?.intOrNull
                        ?: obj["pixelHeight"]?.jsonPrimitive?.intOrNull
                    val fps = obj["fps"]?.jsonPrimitive?.intOrNull
                    val bitrate = obj["bitrateKbps"]?.jsonPrimitive?.intOrNull
                    callbacks.onTelemetry(null, fps, bitrate, w, h)
                }

                "hello" -> {
                    val platform = firstString(obj, "platform", "os").lowercase()
                    val isExplicitNonMac = platform.isNotEmpty() && platform != "darwin" && platform != "macos" && platform != "osx"
                    val perms = obj["permissions"]?.jsonObject
                    val sr = perms?.get("screenRecording")?.jsonPrimitive?.content?.lowercase().orEmpty()
                    if (!isExplicitNonMac && sr == "denied") {
                        callbacks.onPermissionDenied("Screen Recording permission required on host.")
                    }
                    val dm = obj["displayMetrics"]?.jsonObject
                    val w = dm?.get("pixelWidth")?.jsonPrimitive?.intOrNull
                    val h = dm?.get("pixelHeight")?.jsonPrimitive?.intOrNull
                    if (w != null && h != null && w > 0 && h > 0) {
                        callbacks.onTelemetry(null, null, null, w, h)
                    }
                    val roleStr = obj["role"]?.jsonPrimitive?.content?.lowercase().orEmpty()
                    val helloViewOnly = obj["viewOnly"]?.jsonPrimitive?.booleanOrNull == true || roleStr == "view_only"
                    if (helloViewOnly || roleStr.isNotEmpty()) {
                        callbacks.onControlRoleChanged(helloViewOnly, if (helloViewOnly) "connected" else "")
                    }
                }

                "control_role" -> {
                    val roleStr = obj["role"]?.jsonPrimitive?.content?.lowercase().orEmpty()
                    val isViewOnly = obj["viewOnly"]?.jsonPrimitive?.booleanOrNull == true || roleStr == "view_only"
                    val reason = obj["reason"]?.jsonPrimitive?.content.orEmpty()
                    callbacks.onControlRoleChanged(isViewOnly, reason)
                }

                "cursor_shape" -> {
                    val shape = (
                        obj["shape"]?.jsonPrimitive?.contentOrNull
                            ?: obj["cursor"]?.jsonPrimitive?.contentOrNull
                        )?.trim()?.lowercase(Locale.ROOT).orEmpty()
                    if (shape.isNotEmpty()) {
                        callbacks.onCursorShape(shape)
                    }
                }

                "permissions" -> {
                    val platform = firstString(obj, "platform", "os").lowercase()
                    val isExplicitNonMac = platform.isNotEmpty() && platform != "darwin" && platform != "macos" && platform != "osx"
                    val sr = obj["screenRecording"]?.jsonPrimitive?.content?.lowercase().orEmpty()
                    if (!isExplicitNonMac && sr == "denied") {
                        callbacks.onPermissionDenied("Screen Recording permission required on host.")
                    }
                }

                "target_state" -> {
                    val st = obj["state"]?.jsonPrimitive?.content?.lowercase().orEmpty()
                    val code = obj["code"]?.jsonPrimitive?.content?.lowercase().orEmpty()
                    val err = obj["error"]?.jsonPrimitive?.content.orEmpty()
                    if (st == "permission_denied" || code == DesktopV2Wire.ERR_SCREEN_RECORDING_DENIED) {
                        callbacks.onPermissionDenied(err.ifBlank { "Screen Recording permission required on host." })
                    } else if (st == "offline" || code == DesktopV2Wire.ERR_TARGET_OFFLINE) {
                        callbacks.onError(err.ifBlank { "Target desktop is offline." })
                    }
                }

                "connect_stage" -> {
                    dispatchV2ConnectStageMessage(obj, callbacks)
                }

                "error" -> {
                    val code = obj["code"]?.jsonPrimitive?.content?.lowercase().orEmpty()
                    val err = obj["error"]?.jsonPrimitive?.content.orEmpty()
                    val permReq = obj["permissionRequired"]?.jsonPrimitive?.booleanOrNull == true
                    if (permReq || code == DesktopV2Wire.ERR_SCREEN_RECORDING_DENIED) {
                        callbacks.onPermissionDenied(err.ifBlank { "Screen Recording permission required on host." })
                    } else if (err.isNotBlank()) {
                        callbacks.onError(err)
                    } else if (code.isNotBlank()) {
                        callbacks.onError(code)
                    }
                }

                "pong" -> {
                    handleIncomingPong(text, callbacks)
                }
            }
        }
    }

    fun disconnectDesktopStream() {
        moveCoalescer.reset()
        synchronized(pingRttTracker) { pingRttTracker.reset() }
        connectionGen.incrementAndGet()
        audioConnectionGen.incrementAndGet()
        val vWs = videoWebSocket.getAndSet(null)
        val cWs = controlWebSocket.getAndSet(null)
        val aWs = audioWebSocket.getAndSet(null)
        if (vWs == null && cWs == null && aWs == null) return
        streamIoExecutor.execute {
            runCatching { cWs?.send("""{"type":"release_all"}""") }
            runCatching { vWs?.close(1000, "client disconnect") }
            runCatching { cWs?.close(1000, "client disconnect") }
            runCatching { aWs?.close(1000, "audio disconnect") }
        }
    }

    fun sendControlPing(): Boolean {
        val payload = nextTrackedPingPayload()
        val sentControl = controlWebSocket.get()?.send(payload) == true
        if (sentControl) return true
        return videoWebSocket.get()?.send(payload) == true
    }

    fun sendVideoKeyframeRequest(): Boolean {
        return videoWebSocket.get()?.send("""{"type":"keyframe"}""") == true
    }

    fun sendVideoQosFeedback(
        rttMs: Int,
        decodeMs: Double,
        decodedFps: Double,
        droppedFrames: Int,
        queueDepth: Int,
    ): Boolean {
        val ws = videoWebSocket.get() ?: return false
        return ws.send(encodeQosFeedback(rttMs, decodeMs, decodedFps, droppedFrames, queueDepth))
    }

    fun sendRefreshStream(): Boolean {
        val sentKey = videoWebSocket.get()?.send("""{"type":"keyframe"}""") == true
        val sentRefresh = controlWebSocket.get()?.send("""{"type":"refresh_stream"}""") == true
        return sentKey || sentRefresh
    }

    fun sendCurtainMode(enabled: Boolean): Boolean {
        val payload = if (enabled) """{"type":"curtain","enabled":true}""" else """{"type":"curtain","enabled":false}"""
        return controlWebSocket.get()?.send(payload) == true
    }

    fun sendTakeOverControl(): Boolean {
        return controlWebSocket.get()?.send("""{"type":"take_over_control"}""") == true
    }

    fun sendViewOnly(enabled: Boolean): Boolean {
        val payload = if (enabled) """{"type":"view_only","enabled":true}""" else """{"type":"view_only","enabled":false}"""
        return controlWebSocket.get()?.send(payload) == true
    }

    fun sendHidEvent(event: HidEventPayload): Boolean {
        val ws = controlWebSocket.get() ?: return false
        val encoded = json.encodeToString(event)
        return ws.send(encoded)
    }

    private fun emitMouseMoveNow(nx: Double, ny: Double, buttons: Int = 0): Boolean {
        val ws = controlWebSocket.get() ?: return false
        if (!nx.isFinite() || !ny.isFinite()) return false
        return ws.send(encodeFastMouseMoveJson(nx, ny, buttons))
    }

    fun sendMouseMove(nx: Double, ny: Double, force: Boolean = false, buttons: Int = 0): Boolean {
        if (controlWebSocket.get() == null) return false
        if (!nx.isFinite() || !ny.isFinite()) return false
        if (force) {
            moveCoalescer.reset()
            return emitMouseMoveNow(nx, ny, buttons)
        }
        moveCoalescer.enqueue(DesktopPointerMoveSample(nx = nx, ny = ny, buttons = buttons))
        return true
    }

    fun sendMouseDown(nx: Double, ny: Double, button: String = "left"): Boolean {
        val ws = controlWebSocket.get() ?: return false
        if (!nx.isFinite() || !ny.isFinite()) return false
        val buttonMask = when (button) {
            "right" -> 2
            "middle" -> 4
            else -> 1
        }
        moveCoalescer.onButtonTransition(buttonMask)
        if (button == "left" || button == "right" || button == "middle") {
            val sx = nx.toString()
            val sy = ny.toString()
            return ws.send("""{"type":"mouse_down","x":$sx,"y":$sy,"nx":$sx,"ny":$sy,"button":"$button"}""")
        }
        return sendHidEvent(
            HidEventPayload(type = "mouse_down", x = nx, y = ny, nx = nx, ny = ny, button = button),
        )
    }

    fun sendMouseUp(nx: Double, ny: Double, button: String = "left"): Boolean {
        val ws = controlWebSocket.get() ?: return false
        if (!nx.isFinite() || !ny.isFinite()) return false
        moveCoalescer.onButtonTransition(0)
        if (button == "left" || button == "right" || button == "middle") {
            val sx = nx.toString()
            val sy = ny.toString()
            return ws.send("""{"type":"mouse_up","x":$sx,"y":$sy,"nx":$sx,"ny":$sy,"button":"$button"}""")
        }
        return sendHidEvent(
            HidEventPayload(type = "mouse_up", x = nx, y = ny, nx = nx, ny = ny, button = button),
        )
    }

    fun sendClick(nx: Double, ny: Double, button: String = "left", clickCount: Int = 1): Boolean {
        moveCoalescer.flush()
        val type = when {
            button == "right" -> "right_click"
            clickCount >= 2 -> "double_click"
            else -> "click"
        }
        val ws = controlWebSocket.get() ?: return false
        if (!nx.isFinite() || !ny.isFinite()) return false
        if (button == "left" || button == "right" || button == "middle") {
            val sx = nx.toString()
            val sy = ny.toString()
            return ws.send("""{"type":"$type","x":$sx,"y":$sy,"nx":$sx,"ny":$sy,"button":"$button","clickCount":$clickCount}""")
        }
        return sendHidEvent(
            HidEventPayload(
                type = type,
                x = nx,
                y = ny,
                nx = nx,
                ny = ny,
                button = button,
                clickCount = clickCount,
            ),
        )
    }

    fun sendScroll(
        nx: Double,
        ny: Double,
        deltaX: Double,
        deltaY: Double,
        scrollUnit: String = "pixel",
        phase: String? = null,
        momentumPhase: String? = null,
        shift: Boolean = false,
        ctrl: Boolean = false,
        alt: Boolean = false,
        meta: Boolean = false,
    ): Boolean {
        val ws = controlWebSocket.get() ?: return false
        val payload = buildScrollControlJson(
            nx = nx,
            ny = ny,
            dx = deltaX,
            dy = deltaY,
            scrollUnit = scrollUnit,
            phase = phase,
            momentumPhase = momentumPhase,
            shift = shift,
            ctrl = ctrl,
            alt = alt,
            meta = meta,
        ) ?: return false
        return ws.send(payload)
    }

    fun sendSystemAction(gesture: String): Boolean {
        val ws = controlWebSocket.get() ?: return false
        val clean = when (gesture.trim()) {
            "space_left", "space_right", "mission_control", "app_expose" -> gesture.trim()
            else -> return false
        }
        return ws.send("""{"type":"gesture","gesture":"$clean"}""")
    }

    fun sendKey(
        key: String,
        shift: Boolean = false,
        ctrl: Boolean = false,
        alt: Boolean = false,
        meta: Boolean = false,
    ): Boolean {
        DesktopV2Wire.encodeKeyTapFast(key, shift, ctrl, alt, meta)?.let { fastPayload ->
            return controlWebSocket.get()?.send(fastPayload) == true
        }
        val mods = buildList {
            if (shift) add("shift")
            if (ctrl) add("ctrl")
            if (alt) add("alt")
            if (meta) add("meta")
        }
        val msgType = if (mods.isNotEmpty()) "hotkey" else "key_tap"
        return sendHidEvent(
            HidEventPayload(
                type = msgType,
                key = key,
                modifiers = mods.ifEmpty { null },
                shift = shift.takeIf { it },
                ctrl = ctrl.takeIf { it },
                alt = alt.takeIf { it },
                meta = meta.takeIf { it },
            ),
        )
    }

    fun sendTypeText(text: String): Boolean {
        if (text.isEmpty()) return false
        return controlWebSocket.get()?.send(DesktopV2Wire.encodeTextInputFast(text)) == true
    }

    fun sendReleaseAll(): Boolean = controlWebSocket.get()?.send("""{"type":"release_all"}""") == true

    // --- Guest Assist API (/api/guest/session*) ---

    suspend fun createGuestSession(
        baseUrl: String = getSavedHostUrl(),
        ttlSec: Int = 1800,
        allowInput: Boolean = false,
        allowClipboard: Boolean = false,
        allowAudio: Boolean = false,
        relayOnly: Boolean = false,
        mode: String = "app",
    ): GuestSessionResponse {
        val body = GuestWireJson.encodeToString(
            GuestSessionCreateRequest(
                ttlSec = ttlSec,
                allowInput = allowInput,
                allowClipboard = allowClipboard,
                allowAudio = allowAudio,
                relayOnly = relayOnly,
                mode = mode,
            ),
        )
        return requestJson(baseUrl, "POST", "/api/guest/session", body)
    }

    suspend fun getGuestSession(baseUrl: String = getSavedHostUrl()): GuestSessionResponse =
        requestJson(baseUrl, "GET", "/api/guest/session")

    suspend fun deleteGuestSession(baseUrl: String = getSavedHostUrl()): GuestSessionResponse =
        requestJson(baseUrl, "DELETE", "/api/guest/session")

    suspend fun joinGuestSession(
        baseUrl: String = getSavedHostUrl(),
        assistCode: String,
    ): GuestSessionResponse {
        val body = GuestWireJson.encodeToString(
            GuestSessionJoinRequest(assistCode = normalizeGuestCode9(assistCode)),
        )
        return requestJson(
            baseUrl = baseUrl,
            method = "POST",
            path = "/api/guest/session/join",
            bodyJson = body,
            includeAuth = false,
        )
    }

    suspend fun approveGuestSession(
        baseUrl: String = getSavedHostUrl(),
        allowInput: Boolean = false,
    ): GuestSessionResponse {
        val body = GuestWireJson.encodeToString(
            GuestSessionApproveRequest(allowInput = allowInput),
        )
        return requestJson(baseUrl, "POST", "/api/guest/session/approve", body)
    }

    suspend fun rejectGuestSession(baseUrl: String = getSavedHostUrl()): GuestSessionResponse =
        requestJson(baseUrl, "POST", "/api/guest/session/reject", "{}")

    suspend fun pauseGuestSession(
        baseUrl: String = getSavedHostUrl(),
        paused: Boolean,
    ): GuestSessionResponse {
        val body = GuestWireJson.encodeToString(GuestSessionPauseRequest(paused = paused))
        return requestJson(baseUrl, "POST", "/api/guest/session/pause", body)
    }

    suspend fun blackoutGuestSession(
        baseUrl: String = getSavedHostUrl(),
        blackout: Boolean,
    ): GuestSessionResponse {
        val body = GuestWireJson.encodeToString(GuestSessionBlackoutRequest(blackout = blackout))
        return requestJson(baseUrl, "POST", "/api/guest/session/blackout", body)
    }

    suspend fun killGuestSession(baseUrl: String = getSavedHostUrl()): GuestSessionResponse =
        requestJson(baseUrl, "POST", "/api/guest/session/kill", "{}")

    // --- Direct Interactive Terminal API (Zero Video Stream Overhead) ---

    suspend fun fetchTerminalTargets(rawBaseUrl: String = getSavedHostUrl()): List<TerminalTarget> =
        withContext(Dispatchers.IO) {
            val base = normalizeBaseUrl(rawBaseUrl)
            if (base.isBlank()) return@withContext emptyList()
            val effectiveBase = resolveEffectiveBaseUrlBlocking(base)
            val req = Request.Builder()
                .url("$effectiveBase/api/terminal/targets")
                .withBearerAuth(base)
                .get()
                .build()
            httpClient.newCall(req).execute().use { resp ->
                val raw = resp.body?.string().orEmpty()
                if (!resp.isSuccessful) throw RemoteApiException(raw.ifBlank { "HTTP ${resp.code}" }, resp.code)
                json.decodeFromString<TerminalTargetsResponse>(raw).targets
            }
        }

    suspend fun listTerminals(rawBaseUrl: String = getSavedHostUrl()): List<TerminalSessionInfo> =
        withContext(Dispatchers.IO) {
            val base = normalizeBaseUrl(rawBaseUrl)
            if (base.isBlank()) return@withContext emptyList()
            val effectiveBase = resolveEffectiveBaseUrlBlocking(base)
            val req = Request.Builder()
                .url("$effectiveBase/api/terminals")
                .withBearerAuth(base)
                .get()
                .build()
            httpClient.newCall(req).execute().use { resp ->
                val raw = resp.body?.string().orEmpty()
                if (!resp.isSuccessful) throw RemoteApiException(raw.ifBlank { "HTTP ${resp.code}" }, resp.code)
                json.decodeFromString<TerminalListResponse>(raw).terminals
            }
        }

    suspend fun createTerminal(
        target: String = "local",
        targetName: String? = null,
        cols: Int = 120,
        rows: Int = 36,
        rawBaseUrl: String = getSavedHostUrl(),
    ): TerminalSessionInfo = withContext(Dispatchers.IO) {
        val base = normalizeBaseUrl(rawBaseUrl)
        if (base.isBlank()) throw RemoteApiException("No host configured", 0)
        val effectiveBase = resolveEffectiveBaseUrlBlocking(base)
        val payload = json.encodeToString(
            TerminalCreateRequest(target = target, targetName = targetName, cols = cols, rows = rows),
        )
        val req = Request.Builder()
            .url("$effectiveBase/api/terminals")
            .withBearerAuth(base)
            .post(payload.toRequestBody(JSON_MEDIA))
            .build()
        httpClient.newCall(req).execute().use { resp ->
            val raw = resp.body?.string().orEmpty()
            if (!resp.isSuccessful) throw RemoteApiException(raw.ifBlank { "HTTP ${resp.code}" }, resp.code)
            json.decodeFromString<TerminalSessionInfo>(raw)
        }
    }

    suspend fun deleteTerminal(termId: String, rawBaseUrl: String = getSavedHostUrl()) =
        withContext(Dispatchers.IO) {
            val base = normalizeBaseUrl(rawBaseUrl)
            if (base.isBlank() || termId.isBlank()) return@withContext
            val effectiveBase = resolveEffectiveBaseUrlBlocking(base)
            val encoded = URLEncoder.encode(termId, "UTF-8")
            val req = Request.Builder()
                .url("$effectiveBase/api/terminals/$encoded")
                .withBearerAuth(base)
                .delete()
                .build()
            httpClient.newCall(req).execute().use { }
        }

    fun openTerminalWebSocket(
        termId: String,
        listener: WebSocketListener,
        rawBaseUrl: String = getSavedHostUrl(),
    ): WebSocket? {
        val base = normalizeBaseUrl(rawBaseUrl)
        if (base.isBlank() || termId.isBlank()) return null
        val effectiveBase = tunnelController.cachedLoopbackFor(base)
            ?: runCatching { resolveEffectiveBaseUrlBlocking(base) }.getOrNull()
            ?: return null
        val wsBase = toWsBase(effectiveBase)
        val encoded = URLEncoder.encode(termId, "UTF-8")
        val req = Request.Builder()
            .url("$wsBase/api/terminals/$encoded/ws")
            .header("Origin", effectiveBase)
            .withBearerAuth(base)
            .build()
        return httpClient.newWebSocket(req, listener)
    }
}


internal fun dispatchV2ConnectStageMessage(
    obj: JsonObject,
    callbacks: V2StreamCallbacks,
): Boolean {
    val raw = obj.toString()
    val parsedFatal = DesktopV2WireCore.parseConnectStageFatalFast(raw)
    if (parsedFatal != null) {
        if (parsedFatal.isPermissionDenied) {
            callbacks.onPermissionDenied(parsedFatal.message)
        } else {
            callbacks.onError(parsedFatal.message)
        }
        return true
    }
    val stageEvent = DesktopV2WireCore.parseConnectStageFast(raw) ?: return false
    if (!stageEvent.isFatal) {
        callbacks.onConnectStage(stageEvent.stage)
        return true
    }
    return false
}

internal fun dispatchV2VideoSocketClosed(
    code: Int,
    reason: String,
    callbacks: V2StreamCallbacks,
) {
    val classified = DesktopV2WireCore.classifySocketClose(code, reason)
    if (classified != null) {
        if (classified.isPermissionDenied) {
            callbacks.onPermissionDenied(classified.message)
        } else {
            callbacks.onError(classified.message)
        }
        return
    }
    callbacks.onClosed()
}

internal fun buildScrollControlJson(
    nx: Double,
    ny: Double,
    dx: Double,
    dy: Double,
    scrollUnit: String = "pixel",
    phase: String? = null,
    momentumPhase: String? = null,
    shift: Boolean = false,
    ctrl: Boolean = false,
    alt: Boolean = false,
    meta: Boolean = false,
): String? {
    if (!nx.isFinite() || !ny.isFinite() || !dx.isFinite() || !dy.isFinite()) return null
    val unit = if (scrollUnit.equals("line", ignoreCase = true)) "line" else "pixel"
    val effectiveShift = shift && !(unit == "line" && dx != 0.0 && dy == 0.0)
    return buildString(128) {
        append("""{"type":"scroll","x":""")
        append(nx)
        append(""","y":""")
        append(ny)
        append(""","nx":""")
        append(nx)
        append(""","ny":""")
        append(ny)
        append(""","dx":""")
        append(dx)
        append(""","dy":""")
        append(dy)
        append(""","scrollUnit":"""")
        append(unit)
        append('"')
        if (!phase.isNullOrEmpty()) {
            append(""","phase":"""")
            DesktopControlJsonCore.appendEscaped(this, phase)
            append('"')
        }
        if (!momentumPhase.isNullOrEmpty()) {
            append(""","momentumPhase":"""")
            DesktopControlJsonCore.appendEscaped(this, momentumPhase)
            append('"')
        }
        if (effectiveShift) append(""","shift":true""")
        if (ctrl) append(""","ctrl":true""")
        if (alt) append(""","alt":true""")
        if (meta) append(""","meta":true""")
        append('}')
    }
}
