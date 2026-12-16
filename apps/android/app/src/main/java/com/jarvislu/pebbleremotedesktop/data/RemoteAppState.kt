package com.jarvislu.pebbleremotedesktop.data

import android.graphics.BitmapFactory
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import com.jarvislu.pebbleremotedesktop.ui.components.DesktopVideoDecoderController
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleMascotMood
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.time.Instant
import java.util.concurrent.atomic.AtomicInteger

enum class StreamStatus {
    Connecting,
    Connected,
    PermissionDenied,
    Error,
    Disconnected,
}

enum class TouchInputMode(val label: String) {
    Direct("Direct"),
    Trackpad("Trackpad"),
}

data class TotpLiveState(
    val code: String,
    val remainingSec: Int,
    val period: Int,
)

class RemoteAppState(
    val client: RemoteClient,
    private val scope: CoroutineScope,
) {
    val hostPresets = listOf(
        HostPreset("Mac Mini (LAN)", "http://192.168.31.86:7890", "192.168.31.86:7890 · Primary"),
        HostPreset("Mac Mini (mDNS)", "http://Junrongs-Mac-mini.local:7890", "Junrongs-Mac-mini.local:7890"),
    )

    var hostUrl by mutableStateOf(client.getSavedHostUrl())
        private set
    var activeDesktopTarget by mutableStateOf<String?>(null)
        private set
    var activeComputerName by mutableStateOf<String?>(null)
        private set

    // Host Info & Displays
    var hostInfo by mutableStateOf<HostInfoResponse?>(null)
        private set
    var displays by mutableStateOf<List<DisplayInfo>>(emptyList())
        private set
    var selectedDisplayId by mutableStateOf("main")
        private set
    var targetFps by mutableIntStateOf(60)
        private set
    var codecPreference by mutableStateOf("auto")
        private set
    var touchMode by mutableStateOf(TouchInputMode.Direct)
    var hostError by mutableStateOf<String?>(null)
        private set
    var isRefreshingHost by mutableStateOf(false)
        private set

    // Desktop V2 Stream & Live Telemetry
    val videoController = DesktopVideoDecoderController()
    var streamStatus by mutableStateOf(StreamStatus.Disconnected)
        private set
    var streamError by mutableStateOf<String?>(null)
        private set
    var hasRenderedFrame by mutableStateOf(false)
        private set
    var frameWidth by mutableIntStateOf(0)
        private set
    var frameHeight by mutableIntStateOf(0)
        private set
    var measuredFps by mutableIntStateOf(0)
        private set
    var activeCodec by mutableStateOf("AUTO")
        private set
    var rttMs by mutableIntStateOf(-1)
        private set
    var bitrateKbps by mutableIntStateOf(0)
        private set

    private val frameCounter = AtomicInteger(0)
    private var fpsJob: Job? = null
    private var pingJob: Job? = null
    private var steppedDownToJpeg = false

    // Smart Autofill Sheet
    var showAutofillSheet by mutableStateOf(false)
    var isProbingAutofill by mutableStateOf(false)
        private set
    var autofillError by mutableStateOf<String?>(null)
        private set
    var focusContext by mutableStateOf<FocusContext?>(null)
        private set
    var isSecureField by mutableStateOf(false)
        private set
    var focusHash by mutableStateOf("")
        private set
    var candidates by mutableStateOf<List<FillCandidate>>(emptyList())
        private set
    var isAmbiguous by mutableStateOf(false)
        private set
    var selectedFillMode by mutableStateOf(FillModeOption.UserPass)
    var submitAfterFill by mutableStateOf(false)

    // Confirmation Challenge Step
    var activeCandidate by mutableStateOf<FillCandidate?>(null)
        private set
    var activeChallenge by mutableStateOf<AutofillChallenge?>(null)
        private set
    var isExecutingChallenge by mutableStateOf(false)
        private set
    var challengeRemainingMs by mutableLongStateOf(0L)
        private set
    var challengeTotalMs by mutableLongStateOf(30_000L)
        private set
    private var challengeTimerJob: Job? = null

    // Vault & TOTP & Audit
    var vaultItems by mutableStateOf<List<VaultItem>>(emptyList())
        private set
    var isLoadingVault by mutableStateOf(false)
        private set
    var vaultError by mutableStateOf<String?>(null)
        private set
    val totpMap = mutableStateMapOf<String, TotpLiveState>()
    private var totpTickerJob: Job? = null

    var auditEvents by mutableStateOf<List<AuditEvent>>(emptyList())
        private set
    var isLoadingAudit by mutableStateOf(false)
        private set

    // Mesh QR Pairing & Paired Peers
    var showPairingModal by mutableStateOf(false)
    var pendingPairingUri by mutableStateOf<String?>(null)
        private set
    var isJoiningMesh by mutableStateOf(false)
        private set
    var meshJoinError by mutableStateOf<String?>(null)
        private set
    var lastBootstrap by mutableStateOf<MeshJoinBootstrap?>(null)
        private set
    var meshPeers by mutableStateOf<List<MeshPeer>>(emptyList())
        private set
    var isLoadingMeshPeers by mutableStateOf(false)
        private set
    var meshPeersError by mutableStateOf<String?>(null)
        private set
    var revokingPeerIds by mutableStateOf<Set<String>>(emptySet())
        private set
    var connectingPeerId by mutableStateOf<String?>(null)
        private set
    var peerSwitchStatusMessage by mutableStateOf<String?>(null)
        private set

    // Live JPEG Desktop Preview Cache (keyed by cardId: "primary" or "mesh-<peerKey>")
    val previewFrames = mutableStateMapOf<String, ImageBitmap>()
    private var previewRefreshJob: Job? = null

    val localPeerId: String
        get() = client.getOrCreateLocalPeerId()

    val syncedMeshComputers: List<MeshPeer>
        get() = filterSyncedMeshComputers(
            peers = meshPeers,
            activeHostUrl = hostUrl,
            activeNodeId = hostInfo?.nodeId.orEmpty(),
            localPeerId = localPeerId,
        )

    // Snackbar / Receipt feedback
    var snackbarMessage by mutableStateOf<String?>(null)
        private set

    val mascotMood: PebbleMascotMood
        get() = when {
            activeChallenge != null || isProbingAutofill || isExecutingChallenge -> PebbleMascotMood.Autofill
            streamStatus == StreamStatus.PermissionDenied -> PebbleMascotMood.Locked
            streamStatus == StreamStatus.Error || hostError != null -> PebbleMascotMood.Error
            streamStatus == StreamStatus.Connected -> PebbleMascotMood.Connected
            else -> PebbleMascotMood.Idle
        }

    fun start() {
        wireVideoControllerCallbacks()
        startFpsMonitor()
        startPingLoop()
        startTotpTicker()
        refreshAllAndConnect()
    }

    fun stop() {
        fpsJob?.cancel()
        pingJob?.cancel()
        totpTickerJob?.cancel()
        challengeTimerJob?.cancel()
        previewRefreshJob?.cancel()
        videoController.reset(clearFrame = false)
        client.disconnectDesktopStream()
    }

    private fun wireVideoControllerCallbacks() {
        videoController.onFrameRendered = { w, h, codecLabel, isIdleHeartbeat ->
            if (!isIdleHeartbeat) {
                frameCounter.incrementAndGet()
            }
            scope.launch(Dispatchers.Main) {
                hasRenderedFrame = true
                if (w > 0) frameWidth = w
                if (h > 0) frameHeight = h
                if (codecLabel.isNotBlank()) activeCodec = codecLabel
                if (streamStatus != StreamStatus.Connected) {
                    streamStatus = StreamStatus.Connected
                }
                streamError = null
            }
        }
        videoController.onHardwareDecodeFailed = { reason ->
            scope.launch(Dispatchers.Main) {
                if (!steppedDownToJpeg && codecPreference != "jpeg") {
                    steppedDownToJpeg = true
                    activeCodec = "JPEG"
                    showToast("Hardware decoder fallback -> V2 JPEG ($reason)")
                    connectStream(overrideCodec = "jpeg")
                }
            }
        }
    }

    fun clearSnackbar() {
        snackbarMessage = null
    }

    fun showToast(message: String) {
        snackbarMessage = message
    }

    fun clearPeerSwitchStatus() {
        peerSwitchStatusMessage = null
    }

    fun updateHostUrl(newUrl: String) {
        peerSwitchStatusMessage = null
        activeDesktopTarget = null
        activeComputerName = null
        previewFrames.clear()
        hostUrl = client.saveHostUrl(newUrl)
        refreshAllAndConnect()
    }

    fun selectDesktopTarget(target: String?, name: String? = null) {
        val clean = target?.trim().orEmpty()
        activeDesktopTarget = if (clean.isEmpty() || clean.equals("local", ignoreCase = true)) null else clean
        activeComputerName = name?.trim()?.takeIf { it.isNotBlank() }
            ?: if (activeDesktopTarget == null) hostInfo?.hostname?.takeIf { it.isNotBlank() } else null
        peerSwitchStatusMessage = null
        connectStream()
    }

    fun refreshAllAndConnect() {
        // Connect V2 Video + Control WebSockets immediately in parallel with metadata fetches
        connectStream()
        scope.launch {
            launch { refreshHostInfo() }
            launch { loadVaultItems() }
            launch { loadAuditEvents() }
            launch { refreshMeshPeers() }
        }
    }

    suspend fun refreshHostInfo() {
        isRefreshingHost = true
        hostError = null
        try {
            val info = client.getInfo(hostUrl)
            hostInfo = info
            val foundDisplays = if (info.displays.isNotEmpty()) {
                info.displays
            } else {
                runCatching { client.getDisplays(hostUrl) }.getOrDefault(emptyList())
            }
            displays = foundDisplays
            if (foundDisplays.isNotEmpty() && foundDisplays.none { it.id == selectedDisplayId }) {
                selectedDisplayId = (foundDisplays.firstOrNull { it.primary } ?: foundDisplays.first()).id
            }
            if (!info.permissions.screenRecording && info.hostname.isNotBlank()) {
                streamStatus = StreamStatus.PermissionDenied
                streamError = "Screen Recording permission required on ${info.hostname}"
            }
            if ((meshPeers.isEmpty() || meshPeersError != null) && !isLoadingMeshPeers) {
                refreshMeshPeers()
            }
            if ((vaultItems.isEmpty() || vaultError != null) && !isLoadingVault) {
                loadVaultItems()
            }
            refreshDesktopPreviews()
        } catch (e: Exception) {
            hostError = e.message ?: "Unable to reach host"
            streamStatus = StreamStatus.Error
            streamError = hostError
        } finally {
            isRefreshingHost = false
        }
    }

    fun selectDisplay(displayId: String) {
        if (selectedDisplayId == displayId) return
        selectedDisplayId = displayId
        connectStream()
    }

    fun selectFps(fps: Int) {
        targetFps = fps.coerceIn(5, 60)
        connectStream()
    }

    fun selectCodec(codec: String) {
        val clean = codec.trim().lowercase().ifBlank { "auto" }
        if (codecPreference == clean) return
        codecPreference = clean
        steppedDownToJpeg = (clean == "jpeg")
        connectStream()
    }

    fun toggleTouchMode() {
        touchMode = if (touchMode == TouchInputMode.Direct) {
            TouchInputMode.Trackpad
        } else {
            TouchInputMode.Direct
        }
    }

    fun requestStreamRefresh() {
        if (!client.sendRefreshStream()) {
            connectStream()
        }
    }

    fun connectStream(overrideCodec: String? = null) {
        wireVideoControllerCallbacks()
        val requestedCodec = overrideCodec ?: when (codecPreference) {
            "auto" -> if (DesktopVideoDecoderController.supportsHardwareHevc) "auto" else "h264"
            else -> codecPreference
        }
        streamStatus = StreamStatus.Connecting
        streamError = null
        hasRenderedFrame = false
        rttMs = -1
        videoController.reset(clearFrame = false)

        client.connectDesktopV2(
            baseUrl = hostUrl,
            displayId = selectedDisplayId,
            codec = requestedCodec,
            quality = "auto",
            fps = targetFps,
            target = activeDesktopTarget,
            callbacks = V2StreamCallbacks(
                onVideoOpen = {
                    scope.launch(Dispatchers.Main) {
                        streamStatus = StreamStatus.Connected
                        streamError = null
                        if ((meshPeers.isEmpty() || meshPeersError != null) && !isLoadingMeshPeers) {
                            refreshMeshPeers()
                        }
                        if ((vaultItems.isEmpty() || vaultError != null) && !isLoadingVault) {
                            loadVaultItems()
                        }
                    }
                },
                onCodecConfig = { header, config ->
                    videoController.onCodecConfig(header, config)
                    scope.launch(Dispatchers.Main) {
                        activeCodec = header.codecName
                        if (header.width > 0) frameWidth = header.width
                        if (header.height > 0) frameHeight = header.height
                    }
                },
                onVideoFrame = { header, raw, offset, length ->
                    videoController.onVideoFrame(header, raw, offset, length)
                },
                onStillJpeg = { header, raw, offset, length ->
                    videoController.onStillJpeg(header, raw, offset, length)
                },
                onTelemetry = { codec, _, bitrate, w, h ->
                    scope.launch(Dispatchers.Main) {
                        if (!codec.isNullOrBlank()) activeCodec = codec
                        if (bitrate != null && bitrate > 0) bitrateKbps = bitrate
                        if (w != null && w > 0) frameWidth = w
                        if (h != null && h > 0) frameHeight = h
                    }
                },
                onRttMs = { rtt ->
                    scope.launch(Dispatchers.Main) {
                        rttMs = rtt
                    }
                },
                onPermissionDenied = { msg ->
                    scope.launch(Dispatchers.Main) {
                        streamStatus = StreamStatus.PermissionDenied
                        streamError = msg
                    }
                },
                onError = { err ->
                    scope.launch(Dispatchers.Main) {
                        streamStatus = StreamStatus.Error
                        streamError = err
                    }
                },
                onClosed = {
                    scope.launch(Dispatchers.Main) {
                        if (streamStatus == StreamStatus.Connected) {
                            streamStatus = StreamStatus.Disconnected
                        }
                    }
                },
            ),
        )
    }

    private fun startFpsMonitor() {
        fpsJob?.cancel()
        fpsJob = scope.launch {
            while (isActive) {
                delay(1000)
                measuredFps = frameCounter.getAndSet(0)
            }
        }
    }

    private fun startPingLoop() {
        pingJob?.cancel()
        pingJob = scope.launch {
            while (isActive) {
                delay(3000)
                if (streamStatus == StreamStatus.Connected) {
                    client.sendControlPing()
                }
            }
        }
    }

    // -------------------------------------------------------------------------
    // Smart Autofill Flow
    // -------------------------------------------------------------------------
    fun openSmartAutofill() {
        showAutofillSheet = true
        clearChallenge()
        probeAndMatchAutofill()
    }

    fun closeAutofillSheet() {
        showAutofillSheet = false
        clearChallenge()
    }

    fun probeAndMatchAutofill() {
        scope.launch {
            isProbingAutofill = true
            autofillError = null
            try {
                val probeDeferred = async { runCatching { client.probeAutofill(hostUrl) }.getOrNull() }
                val matchDeferred = async { client.matchAutofill(hostUrl) }
                val probeRes = probeDeferred.await()
                val matchRes = matchDeferred.await()

                focusContext = matchRes.focus
                isSecureField = matchRes.isSecureField || (probeRes?.isSecureField == true) || matchRes.focus.isSecureField
                focusHash = probeRes?.focusHash.orEmpty()
                candidates = matchRes.match.candidates
                isAmbiguous = matchRes.match.ambiguous

                if (!isAmbiguous && candidates.isNotEmpty()) {
                    val rec = candidates.first().recommendedMode
                    if (rec.isNotBlank()) {
                        selectedFillMode = FillModeOption.fromWire(rec)
                    }
                }
            } catch (e: Exception) {
                autofillError = e.message ?: "Failed to probe remote focus"
            } finally {
                isProbingAutofill = false
            }
        }
    }

    fun requestChallenge(candidate: FillCandidate) {
        scope.launch {
            autofillError = null
            val item = candidate.resolvedItem
            val focus = focusContext ?: FocusContext(targetNodeId = hostInfo?.nodeId.orEmpty())
            val targetNode = item.targetNodeId
                .ifBlank { focus.targetNodeId }
                .ifBlank { hostInfo?.nodeId.orEmpty() }
                .ifBlank { "local" }

            try {
                val ch = client.issueAutofillChallenge(
                    hostUrl,
                    AutofillChallengeRequest(
                        itemId = item.id,
                        mode = selectedFillMode.wireValue,
                        focus = focus,
                        targetNodeId = targetNode,
                    ),
                )
                activeCandidate = candidate
                activeChallenge = ch
                startChallengeTimer(ch)
            } catch (e: Exception) {
                autofillError = e.message ?: "Failed to issue challenge"
                showToast("Challenge failed: ${e.message}")
            }
        }
    }

    private fun startChallengeTimer(challenge: AutofillChallenge) {
        challengeTimerJob?.cancel()
        val expiresMs = runCatching { Instant.parse(challenge.expiresAt).toEpochMilli() }
            .getOrElse { System.currentTimeMillis() + 30_000L }
        val total = (expiresMs - System.currentTimeMillis()).coerceAtLeast(1_000L)
        challengeTotalMs = total
        challengeRemainingMs = total
        challengeTimerJob = scope.launch {
            while (isActive) {
                val rem = (expiresMs - System.currentTimeMillis()).coerceAtLeast(0L)
                challengeRemainingMs = rem
                if (rem <= 0L) break
                delay(100)
            }
        }
    }

    fun clearChallenge() {
        challengeTimerJob?.cancel()
        activeChallenge = null
        activeCandidate = null
        challengeRemainingMs = 0L
        isExecutingChallenge = false
    }

    fun executeActiveChallenge() {
        val ch = activeChallenge ?: return
        if (challengeRemainingMs <= 0L || isExecutingChallenge) return
        scope.launch {
            isExecutingChallenge = true
            autofillError = null
            try {
                val res = client.executeAutofill(
                    hostUrl,
                    AutofillExecuteRequest(
                        challengeId = ch.challengeId,
                        nonce = ch.nonce,
                        itemId = ch.itemId,
                        targetNodeId = ch.targetNodeId,
                        mode = ch.mode.ifBlank { selectedFillMode.wireValue },
                        confirmedBy = "android-operator",
                        submit = submitAfterFill,
                        submitAfterFill = submitAfterFill,
                    ),
                )
                if (!res.isOk) {
                    autofillError = res.resolvedError.ifBlank { "Autofill execution was rejected." }
                    showToast("Autofill rejected: ${autofillError}")
                } else {
                    val receipt = res.receipt
                    val auditId = (receipt?.auditId?.ifBlank { receipt.receiptId } ?: ch.challengeId).take(12)
                    val clip = if (receipt?.clipboardTouched == true) "Clipboard Touched" else "Zero-Clipboard"
                    val fields = receipt?.injectedFields?.takeIf { it.isNotEmpty() }?.joinToString(", ") ?: "HID injected"
                    showToast("Receipt $auditId · $fields · $clip")
                    clearChallenge()
                    showAutofillSheet = false
                }
                loadAuditEvents()
            } catch (e: Exception) {
                autofillError = e.message ?: "Autofill execution failed"
                showToast("Autofill error: ${e.message}")
                loadAuditEvents()
            } finally {
                isExecutingChallenge = false
            }
        }
    }

    // -------------------------------------------------------------------------
    // Vault & TOTP & Audit
    // -------------------------------------------------------------------------
    fun loadVaultItems() {
        scope.launch {
            isLoadingVault = true
            vaultError = null
            try {
                val items = client.listVaultItems(hostUrl)
                vaultItems = items
                items.filter { it.hasTotp }.forEach { refreshTotp(it.id) }
            } catch (e: Exception) {
                vaultError = e.message ?: "Unable to load vault"
            } finally {
                isLoadingVault = false
            }
        }
    }

    fun refreshTotp(itemId: String) {
        scope.launch {
            runCatching { client.getVaultItemTotp(hostUrl, itemId) }.onSuccess { resp ->
                if (resp.code.isNotBlank()) {
                    totpMap[itemId] = TotpLiveState(
                        code = resp.code,
                        remainingSec = resp.remainingSec.toInt().coerceAtLeast(1),
                        period = resp.period.coerceAtLeast(1),
                    )
                }
            }
        }
    }

    private fun startTotpTicker() {
        totpTickerJob?.cancel()
        totpTickerJob = scope.launch {
            while (isActive) {
                delay(1000)
                val keys = totpMap.keys.toList()
                for (id in keys) {
                    val cur = totpMap[id] ?: continue
                    val next = (cur.remainingSec - 1).coerceAtLeast(0)
                    totpMap[id] = cur.copy(remainingSec = next)
                    if (next == 0) {
                        refreshTotp(id)
                    }
                }
            }
        }
    }

    fun createVaultItem(req: CreateVaultItemRequest, onSuccess: () -> Unit) {
        scope.launch {
            try {
                client.createVaultItem(hostUrl, req)
                showToast("Saved \"${req.title}\" to Pebble Vault")
                onSuccess()
                loadVaultItems()
            } catch (e: Exception) {
                showToast("Save failed: ${e.message}")
            }
        }
    }

    fun deleteVaultItem(item: VaultItem) {
        scope.launch {
            try {
                client.deleteVaultItem(hostUrl, item.id)
                totpMap.remove(item.id)
                showToast("Deleted \"${item.title.ifBlank { item.id }}\"")
                loadVaultItems()
            } catch (e: Exception) {
                showToast("Delete failed: ${e.message}")
            }
        }
    }

    suspend fun revealVaultItem(itemId: String): VaultRevealedItem {
        return client.revealVaultItem(hostUrl, itemId)
    }

    fun notifyCopied(label: String) {
        showToast("Copied $label")
    }

    fun loadAuditEvents() {
        scope.launch {
            isLoadingAudit = true
            try {
                auditEvents = client.listAutofillAudit(hostUrl)
            } catch (_: Exception) {
                // Keep existing audit events
            } finally {
                isLoadingAudit = false
            }
        }
    }

    // -------------------------------------------------------------------------
    // Mesh QR Pairing & Paired Peers
    // -------------------------------------------------------------------------
    fun openPairingModal(prefillUri: String? = null) {
        meshJoinError = null
        if (!prefillUri.isNullOrBlank()) {
            pendingPairingUri = prefillUri.trim()
        }
        showPairingModal = true
    }

    fun closePairingModal() {
        showPairingModal = false
        meshJoinError = null
        pendingPairingUri = null
    }

    fun consumePendingPairingUri(): String? {
        val current = pendingPairingUri
        pendingPairingUri = null
        return current
    }

    fun joinViaPairingUri(
        uri: String,
        onSuccess: (MeshJoinBootstrap) -> Unit = {},
    ) {
        if (isJoiningMesh) return
        val parsed = ParsedPairingUri.parse(uri).getOrElse { err ->
            meshJoinError = err.message ?: "组网链接格式无效"
            return
        }
        scope.launch {
            isJoiningMesh = true
            meshJoinError = null
            try {
                val bootstrap = client.joinViaPairingUri(parsed.rawUri)
                lastBootstrap = bootstrap
                val targetHost = bootstrap.hostUrl.ifBlank { parsed.hostUrl }
                activeDesktopTarget = null
                activeComputerName = null
                hostUrl = client.saveHostUrl(targetHost)
                if (bootstrap.peers.isNotEmpty()) {
                    meshPeers = bootstrap.peers
                }
                val inviterLabel = bootstrap.inviterName.ifBlank { parsed.hostname.ifBlank { hostUrl } }
                showToast("已加入组网 · $inviterLabel")
                showPairingModal = false
                pendingPairingUri = null
                refreshAllAndConnect()
                onSuccess(bootstrap)
            } catch (e: Exception) {
                meshJoinError = e.message ?: "扫码组网失败，请检查网络或邀请有效期"
                showToast("组网失败: ${meshJoinError}")
            } finally {
                isJoiningMesh = false
            }
        }
    }

    fun refreshMeshPeers() {
        scope.launch {
            isLoadingMeshPeers = true
            meshPeersError = null
            try {
                meshPeers = client.refreshMeshPeers(hostUrl)
                refreshDesktopPreviews()
            } catch (e: Exception) {
                meshPeersError = e.message ?: "无法获取已配对设备"
            } finally {
                isLoadingMeshPeers = false
            }
        }
    }

    fun refreshDesktopPreviews() {
        val baseUrl = hostUrl
        val primaryOnline = hostError == null && (streamStatus == StreamStatus.Connected || hostInfo != null)
        val meshList = syncedMeshComputers

        // Drop cached thumbnails for computers that are no longer online
        val validOnlineKeys = buildSet {
            if (primaryOnline) add("primary")
            meshList.forEach { peer ->
                if (peer.online) {
                    add("mesh-${peer.canonicalId.ifBlank { peer.normalizedHostUrl }}")
                }
            }
        }
        val staleKeys = previewFrames.keys.filterNot { it in validOnlineKeys }
        staleKeys.forEach { previewFrames.remove(it) }

        if (validOnlineKeys.isEmpty()) return

        previewRefreshJob?.cancel()
        previewRefreshJob = scope.launch {
            if (primaryOnline) {
                launch {
                    fetchAndCachePreview(baseUrl = baseUrl, cacheKey = "primary", target = "local")
                }
            }
            meshList.forEach { peer ->
                if (!peer.online) return@forEach
                val cacheKey = "mesh-${peer.canonicalId.ifBlank { peer.normalizedHostUrl }}"
                val target = peer.resolvedDesktopTarget
                if (target.isBlank()) return@forEach
                launch {
                    fetchAndCachePreview(baseUrl = baseUrl, cacheKey = cacheKey, target = target)
                }
            }
        }
    }

    private suspend fun fetchAndCachePreview(
        baseUrl: String,
        cacheKey: String,
        target: String,
    ) {
        val bytes = client.fetchDesktopFrame(baseUrl = baseUrl, target = target, quality = 65) ?: return
        val imageBitmap = withContext(Dispatchers.Default) {
            runCatching {
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size)?.asImageBitmap()
            }.getOrNull()
        } ?: return
        withContext(Dispatchers.Main) {
            if (hostUrl == baseUrl) {
                previewFrames[cacheKey] = imageBitmap
            }
        }
    }

    fun connectToMeshPeer(
        peer: MeshPeer,
        onOpenDesktop: () -> Unit,
    ) {
        peerSwitchStatusMessage = null
        val activeUrl = normalizeMeshHostUrl(hostUrl)
        val targetUrl = peer.normalizedHostUrl
        val activeNode = hostInfo?.nodeId?.trim().orEmpty()
        val isActivePeer = peer.isSelf ||
            (targetUrl.isNotEmpty() && targetUrl.equals(activeUrl, ignoreCase = true)) ||
            (activeNode.isNotEmpty() && (peer.peerId.equals(activeNode, ignoreCase = true) || peer.id.equals(activeNode, ignoreCase = true)))

        if (isActivePeer) {
            if (activeDesktopTarget != null) {
                selectDesktopTarget(target = null, name = peer.displayName)
            } else if (streamStatus != StreamStatus.Connected) {
                refreshAllAndConnect()
            }
            onOpenDesktop()
            return
        }

        // Route online Pebble Mesh computers directly through the connected Mesh gateway proxy
        // using ?target=<desktopTarget> — no standalone :7890 daemon required on the remote computer.
        val meshTarget = peer.resolvedDesktopTarget
        if (peer.online && meshTarget.isNotBlank()) {
            selectDesktopTarget(target = meshTarget, name = peer.displayName)
            onOpenDesktop()
            return
        }

        if (!peer.online && peer.desktopTarget.isNotBlank()) {
            peerSwitchStatusMessage = "${peer.displayName} is currently offline on Pebble Mesh. Wake ${peer.displayName} to connect."
            return
        }

        if (targetUrl.isBlank()) {
            peerSwitchStatusMessage = if (peer.online) {
                "${peer.displayName}: remote desktop target is not available yet."
            } else {
                "${peer.displayName} is currently offline on Pebble Mesh. Wake ${peer.displayName} to connect."
            }
            return
        }

        val peerKey = peer.canonicalId.ifBlank { targetUrl }
        if (connectingPeerId == peerKey) return

        scope.launch {
            connectingPeerId = peerKey
            try {
                val info = client.getInfo(targetUrl)
                previewFrames.clear()
                activeDesktopTarget = null
                activeComputerName = null
                hostUrl = client.saveHostUrl(targetUrl)
                hostInfo = info
                peerSwitchStatusMessage = null
                refreshAllAndConnect()
                onOpenDesktop()
            } catch (_: Exception) {
                val shortAddr = targetUrl.removePrefix("https://").removePrefix("http://").substringBefore("/")
                peerSwitchStatusMessage = "${peer.displayName} ($shortAddr) isn't reachable on :7890 yet — make sure pebble-remote-desktop is running on that computer."
            } finally {
                if (connectingPeerId == peerKey) {
                    connectingPeerId = null
                }
            }
        }
    }

    fun revokeMeshPeer(id: String) {
        if (id.isBlank() || id in revokingPeerIds) return
        scope.launch {
            revokingPeerIds = revokingPeerIds + id
            try {
                val ok = client.revokeMeshPeer(id, hostUrl)
                if (ok) {
                    val removed = meshPeers.firstOrNull { it.id == id }
                    meshPeers = meshPeers.filterNot { it.id == id }
                    showToast("已移除设备 · ${removed?.deviceName?.ifBlank { id } ?: id}")
                    refreshMeshPeers()
                } else {
                    showToast("移除设备失败")
                }
            } catch (e: Exception) {
                showToast("移除失败: ${e.message}")
            } finally {
                revokingPeerIds = revokingPeerIds - id
            }
        }
    }
}
