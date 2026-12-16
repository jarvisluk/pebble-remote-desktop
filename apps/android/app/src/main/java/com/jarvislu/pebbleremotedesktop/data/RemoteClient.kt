package com.jarvislu.pebbleremotedesktop.data

import android.content.Context
import android.os.Build
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.booleanOrNull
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
import java.util.UUID
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicLong

class RemoteApiException(message: String, val statusCode: Int = 0) : IOException(message)

data class V2StreamCallbacks(
    val onVideoOpen: () -> Unit = {},
    val onControlOpen: () -> Unit = {},
    val onCodecConfig: (DesktopV2FrameHeader, DesktopV2CodecConfig) -> Unit = { _, _ -> },
    val onVideoFrame: (DesktopV2FrameHeader, ByteArray, Int, Int) -> Unit = { _, _, _, _ -> },
    val onStillJpeg: (DesktopV2FrameHeader, ByteArray, Int, Int) -> Unit = { _, _, _, _ -> },
    val onTelemetry: (codec: String?, fps: Int?, bitrateKbps: Int?, width: Int?, height: Int?) -> Unit = { _, _, _, _, _ -> },
    val onRttMs: (Int) -> Unit = {},
    val onPermissionDenied: (String) -> Unit = {},
    val onError: (String) -> Unit = {},
    val onClosed: () -> Unit = {},
)

class RemoteClient(context: Context) {

    companion object {
        const val DEFAULT_HOST_URL = "http://192.168.31.86:7890"
        private const val PREFS_NAME = "pebble_remote_desktop_prefs"
        private const val KEY_HOST_URL = "host_url"
        private const val KEY_MESH_PEER_ID = "mesh_peer_id"
        private const val KEY_MESH_SESSION_TOKEN = "mesh_session_token"
        private const val KEY_MESH_ID = "mesh_id"
        private const val MOVE_COALESCE_INTERVAL_MS = 16L
        private val JSON_MEDIA = "application/json; charset=utf-8".toMediaType()
    }

    private val prefs = context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

    val json = Json {
        ignoreUnknownKeys = true
        isLenient = true
        encodeDefaults = false
        explicitNulls = false
    }

    private val httpClient = OkHttpClient.Builder()
        .connectTimeout(6, TimeUnit.SECONDS)
        .readTimeout(15, TimeUnit.SECONDS)
        .writeTimeout(15, TimeUnit.SECONDS)
        .pingInterval(15, TimeUnit.SECONDS)
        .build()

    @Volatile
    private var videoWebSocket: WebSocket? = null

    @Volatile
    private var controlWebSocket: WebSocket? = null

    private val connectionGen = AtomicLong(0L)
    private val lastMoveSentMs = AtomicLong(0L)

    fun getSavedHostUrl(): String =
        normalizeBaseUrl(prefs.getString(KEY_HOST_URL, DEFAULT_HOST_URL).orEmpty())

    fun saveHostUrl(raw: String): String {
        val normalized = normalizeBaseUrl(raw)
        prefs.edit().putString(KEY_HOST_URL, normalized).apply()
        return normalized
    }

    fun getOrCreateLocalPeerId(): String {
        val existing = prefs.getString(KEY_MESH_PEER_ID, null)
        if (!existing.isNullOrBlank()) return existing
        val created = "android-${UUID.randomUUID().toString().replace("-", "").take(12)}"
        prefs.edit().putString(KEY_MESH_PEER_ID, created).apply()
        return created
    }

    fun getSavedSessionToken(): String =
        prefs.getString(KEY_MESH_SESSION_TOKEN, "").orEmpty()

    fun getSavedMeshId(): String =
        prefs.getString(KEY_MESH_ID, "").orEmpty()

    private fun saveMeshSession(meshId: String, sessionToken: String) {
        prefs.edit()
            .putString(KEY_MESH_ID, meshId)
            .putString(KEY_MESH_SESSION_TOKEN, sessionToken)
            .apply()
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

    fun normalizeBaseUrl(raw: String): String {
        val trimmed = raw.trim().trimEnd('/')
        if (trimmed.isEmpty()) return DEFAULT_HOST_URL
        return if (trimmed.startsWith("http://") || trimmed.startsWith("https://")) {
            trimmed
        } else {
            "http://$trimmed"
        }
    }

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
        val base = "$wsBase/ws/desktop/v2?display=$encDisplay&codec=$encCodec&quality=$encQuality&fps=${fps.coerceIn(5, 60)}"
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
    ): T = withContext(Dispatchers.IO) {
        val url = "${normalizeBaseUrl(baseUrl)}$path"
        val reqBuilder = Request.Builder().url(url)
        when (method) {
            "GET" -> reqBuilder.get()
            "DELETE" -> reqBuilder.delete()
            "POST" -> reqBuilder.post((bodyJson ?: "{}").toRequestBody(JSON_MEDIA))
            "PUT" -> reqBuilder.put((bodyJson ?: "{}").toRequestBody(JSON_MEDIA))
            else -> reqBuilder.method(method, bodyJson?.toRequestBody(JSON_MEDIA))
        }
        httpClient.newCall(reqBuilder.build()).execute().use { resp ->
            val raw = resp.body?.string().orEmpty()
            if (!resp.isSuccessful) {
                val errMsg = runCatching {
                    val obj = json.parseToJsonElement(raw).jsonObject
                    obj["error"]?.jsonPrimitive?.content
                        ?: obj["errorMessage"]?.jsonPrimitive?.content
                        ?: obj["message"]?.jsonPrimitive?.content
                }.getOrNull() ?: "HTTP ${resp.code}"
                throw RemoteApiException(errMsg, resp.code)
            }
            if (raw.isBlank()) {
                json.decodeFromString<T>("{}")
            } else {
                json.decodeFromString<T>(raw)
            }
        }
    }

    suspend fun getInfo(baseUrl: String): HostInfoResponse =
        requestJson(baseUrl, "GET", "/api/info")

    suspend fun getDisplays(baseUrl: String): List<DisplayInfo> =
        requestJson<DisplaysResponse>(baseUrl, "GET", "/api/desktop/displays").displays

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

    suspend fun fetchDesktopFrame(
        baseUrl: String,
        target: String = "local",
        quality: Int = 65,
    ): ByteArray? = withContext(Dispatchers.IO) {
        val url = buildDesktopFrameUrl(baseUrl, target = target, quality = quality)
        val req = Request.Builder()
            .url(url)
            .header("Accept", "image/jpeg, image/*")
            .get()
            .build()
        runCatching {
            httpClient.newCall(req).execute().use { resp ->
                if (!resp.isSuccessful) return@use null
                val bytes = resp.body?.bytes() ?: return@use null
                bytes.takeIf { it.isNotEmpty() }
            }
        }.getOrNull()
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

    suspend fun joinViaPairingUri(uri: String): MeshJoinBootstrap {
        val parsed = ParsedPairingUri.parse(uri).getOrThrow()
        val req = MeshJoinRequest(
            inviteId = parsed.inviteId,
            token = parsed.token,
            deviceName = getLocalDeviceName(),
            os = "android",
            arch = getLocalArch(),
            peerId = getOrCreateLocalPeerId(),
        )
        val body = json.encodeToString(req)
        val bootstrap = requestJson<MeshJoinResponse>(parsed.hostUrl, "POST", "/api/mesh/join", body).bootstrap
        val targetHost = bootstrap.hostUrl.ifBlank { parsed.hostUrl }
        saveHostUrl(targetHost)
        if (bootstrap.sessionToken.isNotBlank() || bootstrap.meshId.isNotBlank()) {
            saveMeshSession(bootstrap.meshId, bootstrap.sessionToken)
        }
        return bootstrap
    }

    suspend fun refreshMeshPeers(baseUrl: String = getSavedHostUrl()): List<MeshPeer> =
        requestJson<MeshPeersResponse>(baseUrl, "GET", "/api/mesh/peers").peers

    suspend fun revokeMeshPeer(id: String, baseUrl: String = getSavedHostUrl()): Boolean {
        val enc = URLEncoder.encode(id, "UTF-8")
        return requestJson<MeshRevokeResponse>(baseUrl, "DELETE", "/api/mesh/peers/$enc").ok
    }

    // -------------------------------------------------------------------------
    // Desktop V2 Dual-WebSocket Streaming (`/ws/desktop/v2` + `/ws/desktop/control`)
    // -------------------------------------------------------------------------
    fun connectDesktopV2(
        baseUrl: String,
        displayId: String,
        codec: String = "auto",
        quality: String = "auto",
        fps: Int = 30,
        target: String? = null,
        callbacks: V2StreamCallbacks,
    ) {
        disconnectDesktopStream()
        val gen = connectionGen.incrementAndGet()
        val normalized = normalizeBaseUrl(baseUrl)

        val videoReq = Request.Builder()
            .url(buildV2VideoWsUrl(normalized, displayId, codec, quality, fps, target))
            .build()
        val controlReq = Request.Builder()
            .url(buildV2ControlWsUrl(normalized, displayId, target))
            .build()

        // Open Video WS and Control WS in parallel with zero serial HTTP blocking
        videoWebSocket = httpClient.newWebSocket(
            videoReq,
            object : WebSocketListener() {
                override fun onOpen(webSocket: WebSocket, response: Response) {
                    if (connectionGen.get() != gen) return
                    callbacks.onVideoOpen()
                    webSocket.send("""{"type":"ping","ts":${System.currentTimeMillis()}}""")
                }

                override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                    if (connectionGen.get() != gen) return
                    val raw = bytes.toByteArray()
                    val header = DesktopV2Wire.parseHeader(raw) ?: return
                    when (header.msgType) {
                        DesktopV2Wire.MSG_CODEC_CONFIG -> {
                            val cfg = DesktopV2Wire.parseCodecConfig(
                                raw,
                                offset = DesktopV2Wire.HEADER_SIZE,
                                length = header.payloadLen.toInt(),
                            ) ?: return
                            callbacks.onCodecConfig(header, cfg)
                        }

                        DesktopV2Wire.MSG_VIDEO_FRAME -> {
                            callbacks.onVideoFrame(
                                header,
                                raw,
                                DesktopV2Wire.HEADER_SIZE,
                                header.payloadLen.toInt(),
                            )
                        }

                        DesktopV2Wire.MSG_STILL_JPEG -> {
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
                    callbacks.onError(t.message ?: "V2 video WebSocket connection failed")
                }

                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    if (connectionGen.get() != gen) return
                    callbacks.onClosed()
                }
            },
        )

        controlWebSocket = httpClient.newWebSocket(
            controlReq,
            object : WebSocketListener() {
                override fun onOpen(webSocket: WebSocket, response: Response) {
                    if (connectionGen.get() != gen) return
                    callbacks.onControlOpen()
                    webSocket.send("""{"type":"ping","ts":${System.currentTimeMillis()}}""")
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
    }

    private fun handleV2TextMessage(text: String, callbacks: V2StreamCallbacks) {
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
                    val perms = obj["permissions"]?.jsonObject
                    val sr = perms?.get("screenRecording")?.jsonPrimitive?.content?.lowercase().orEmpty()
                    if (sr == "denied") {
                        callbacks.onPermissionDenied("Screen Recording permission required on macOS host.")
                    }
                    val dm = obj["displayMetrics"]?.jsonObject
                    val w = dm?.get("pixelWidth")?.jsonPrimitive?.intOrNull
                    val h = dm?.get("pixelHeight")?.jsonPrimitive?.intOrNull
                    if (w != null && h != null && w > 0 && h > 0) {
                        callbacks.onTelemetry(null, null, null, w, h)
                    }
                }

                "permissions" -> {
                    val sr = obj["screenRecording"]?.jsonPrimitive?.content?.lowercase().orEmpty()
                    if (sr == "denied") {
                        callbacks.onPermissionDenied("Screen Recording permission required on macOS host.")
                    }
                }

                "target_state" -> {
                    val st = obj["state"]?.jsonPrimitive?.content?.lowercase().orEmpty()
                    val code = obj["code"]?.jsonPrimitive?.content?.lowercase().orEmpty()
                    val err = obj["error"]?.jsonPrimitive?.content.orEmpty()
                    if (st == "permission_denied" || code == DesktopV2Wire.ERR_SCREEN_RECORDING_DENIED) {
                        callbacks.onPermissionDenied(err.ifBlank { "Screen Recording permission required on macOS host." })
                    } else if (st == "offline" || code == DesktopV2Wire.ERR_TARGET_OFFLINE) {
                        callbacks.onError(err.ifBlank { "Target desktop is offline." })
                    }
                }

                "error" -> {
                    val code = obj["code"]?.jsonPrimitive?.content?.lowercase().orEmpty()
                    val err = obj["error"]?.jsonPrimitive?.content.orEmpty()
                    val permReq = obj["permissionRequired"]?.jsonPrimitive?.booleanOrNull == true
                    if (permReq || code == DesktopV2Wire.ERR_SCREEN_RECORDING_DENIED) {
                        callbacks.onPermissionDenied(err.ifBlank { "Screen Recording permission required on macOS host." })
                    } else if (err.isNotBlank()) {
                        callbacks.onError(err)
                    }
                }

                "pong" -> {
                    val ts = obj["ts"]?.jsonPrimitive?.longOrNull ?: 0L
                    if (ts > 0L) {
                        val rtt = (System.currentTimeMillis() - ts).coerceIn(0L, 10_000L).toInt()
                        callbacks.onRttMs(rtt)
                    }
                }
            }
        }
    }

    fun disconnectDesktopStream() {
        connectionGen.incrementAndGet()
        runCatching { controlWebSocket?.send("""{"type":"release_all"}""") }
        videoWebSocket?.close(1000, "client disconnect")
        controlWebSocket?.close(1000, "client disconnect")
        videoWebSocket = null
        controlWebSocket = null
    }

    fun sendControlPing(): Boolean {
        val payload = """{"type":"ping","ts":${System.currentTimeMillis()}}"""
        val sentControl = controlWebSocket?.send(payload) == true
        if (sentControl) return true
        return videoWebSocket?.send(payload) == true
    }

    fun sendRefreshStream(): Boolean {
        val sentKey = videoWebSocket?.send("""{"type":"keyframe"}""") == true
        val sentRefresh = controlWebSocket?.send("""{"type":"refresh_stream"}""") == true
        return sentKey || sentRefresh
    }

    fun sendHidEvent(event: HidEventPayload): Boolean {
        val ws = controlWebSocket ?: return false
        val encoded = json.encodeToString(event)
        return ws.send(encoded)
    }

    fun sendMouseMove(nx: Double, ny: Double, force: Boolean = false): Boolean {
        val now = System.currentTimeMillis()
        if (!force) {
            val prev = lastMoveSentMs.get()
            if (now - prev < MOVE_COALESCE_INTERVAL_MS) return true
            if (!lastMoveSentMs.compareAndSet(prev, now)) return true
        } else {
            lastMoveSentMs.set(now)
        }
        return sendHidEvent(
            HidEventPayload(type = "mouse_move", x = nx, y = ny, nx = nx, ny = ny),
        )
    }

    fun sendMouseDown(nx: Double, ny: Double, button: String = "left"): Boolean = sendHidEvent(
        HidEventPayload(type = "mouse_down", x = nx, y = ny, nx = nx, ny = ny, button = button),
    )

    fun sendMouseUp(nx: Double, ny: Double, button: String = "left"): Boolean = sendHidEvent(
        HidEventPayload(type = "mouse_up", x = nx, y = ny, nx = nx, ny = ny, button = button),
    )

    fun sendClick(nx: Double, ny: Double, button: String = "left", clickCount: Int = 1): Boolean {
        val type = when {
            button == "right" -> "right_click"
            clickCount >= 2 -> "double_click"
            else -> "click"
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

    fun sendScroll(nx: Double, ny: Double, deltaX: Double, deltaY: Double): Boolean = sendHidEvent(
        HidEventPayload(
            type = "scroll",
            x = nx,
            y = ny,
            nx = nx,
            ny = ny,
            dx = deltaX,
            dy = deltaY,
            deltaX = deltaX,
            deltaY = deltaY,
        ),
    )

    fun sendKey(
        key: String,
        shift: Boolean = false,
        ctrl: Boolean = false,
        alt: Boolean = false,
        meta: Boolean = false,
    ): Boolean {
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
        return sendHidEvent(HidEventPayload(type = "text_input", text = text))
    }

    fun sendReleaseAll(): Boolean = sendHidEvent(HidEventPayload(type = "release_all"))
}
