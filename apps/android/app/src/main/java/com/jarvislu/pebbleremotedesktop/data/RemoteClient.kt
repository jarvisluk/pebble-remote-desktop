package com.jarvislu.pebbleremotedesktop.data

import android.content.Context
import android.graphics.BitmapFactory
import android.os.Build
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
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

class RemoteApiException(message: String, val statusCode: Int = 0) : IOException(message)

class RemoteClient(context: Context) {

    companion object {
        const val DEFAULT_HOST_URL = "http://192.168.31.86:7890"
        private const val PREFS_NAME = "pebble_remote_desktop_prefs"
        private const val KEY_HOST_URL = "host_url"
        private const val KEY_MESH_PEER_ID = "mesh_peer_id"
        private const val KEY_MESH_SESSION_TOKEN = "mesh_session_token"
        private const val KEY_MESH_ID = "mesh_id"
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
    private var activeWebSocket: WebSocket? = null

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

    private fun buildWsUrl(baseUrl: String, displayId: String, fps: Int): String {
        val wsBase = when {
            baseUrl.startsWith("https://") -> "wss://" + baseUrl.removePrefix("https://")
            baseUrl.startsWith("http://") -> "ws://" + baseUrl.removePrefix("http://")
            else -> "ws://$baseUrl"
        }
        val encDisplay = URLEncoder.encode(displayId.ifBlank { "main" }, "UTF-8")
        return "$wsBase/ws/desktop?display=$encDisplay&fps=${fps.coerceIn(1, 30)}"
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

    fun connectDesktopStream(
        baseUrl: String,
        displayId: String,
        fps: Int,
        onOpen: () -> Unit,
        onFrame: (ImageBitmap, Int, Int) -> Unit,
        onStatus: (WsStatusMessage) -> Unit,
        onError: (String) -> Unit,
        onClosed: () -> Unit,
    ) {
        disconnectDesktopStream()
        val wsUrl = buildWsUrl(normalizeBaseUrl(baseUrl), displayId, fps)
        val req = Request.Builder().url(wsUrl).build()
        activeWebSocket = httpClient.newWebSocket(
            req,
            object : WebSocketListener() {
                override fun onOpen(webSocket: WebSocket, response: Response) {
                    onOpen()
                }

                override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                    val arr = bytes.toByteArray()
                    if (arr.isEmpty()) return
                    val bmp = BitmapFactory.decodeByteArray(arr, 0, arr.size) ?: return
                    onFrame(bmp.asImageBitmap(), bmp.width, bmp.height)
                }

                override fun onMessage(webSocket: WebSocket, text: String) {
                    runCatching {
                        json.decodeFromString<WsStatusMessage>(text)
                    }.onSuccess { msg ->
                        onStatus(msg)
                    }
                }

                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    onError(t.message ?: "WebSocket connection failed")
                }

                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    onClosed()
                }
            },
        )
    }

    fun disconnectDesktopStream() {
        activeWebSocket?.close(1000, "client disconnect")
        activeWebSocket = null
    }

    fun sendHidEvent(event: HidEventPayload): Boolean {
        val ws = activeWebSocket ?: return false
        val encoded = json.encodeToString(event)
        return ws.send(encoded)
    }

    fun sendMouseMove(nx: Double, ny: Double): Boolean = sendHidEvent(
        HidEventPayload(type = "mouse_move", x = nx, y = ny, nx = nx, ny = ny)
    )

    fun sendMouseDown(nx: Double, ny: Double, button: String = "left"): Boolean = sendHidEvent(
        HidEventPayload(type = "mouse_down", x = nx, y = ny, nx = nx, ny = ny, button = button)
    )

    fun sendMouseUp(nx: Double, ny: Double, button: String = "left"): Boolean = sendHidEvent(
        HidEventPayload(type = "mouse_up", x = nx, y = ny, nx = nx, ny = ny, button = button)
    )

    fun sendClick(nx: Double, ny: Double, button: String = "left", clickCount: Int = 1): Boolean = sendHidEvent(
        HidEventPayload(
            type = if (button == "right") "right_click" else "click",
            x = nx,
            y = ny,
            nx = nx,
            ny = ny,
            button = button,
            clickCount = clickCount,
        )
    )

    fun sendMouseWheel(nx: Double, ny: Double, deltaX: Double, deltaY: Double): Boolean = sendHidEvent(
        HidEventPayload(
            type = "mouse_wheel",
            x = nx,
            y = ny,
            nx = nx,
            ny = ny,
            dx = deltaX,
            dy = deltaY,
            deltaX = deltaX,
            deltaY = deltaY,
        )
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
        return sendHidEvent(
            HidEventPayload(
                type = "key",
                key = key,
                modifiers = mods.ifEmpty { null },
                shift = shift.takeIf { it },
                ctrl = ctrl.takeIf { it },
                alt = alt.takeIf { it },
                meta = meta.takeIf { it },
            )
        )
    }

    fun sendTypeText(text: String): Boolean {
        if (text.isEmpty()) return false
        return sendHidEvent(HidEventPayload(type = "type_text", text = text))
    }
}
