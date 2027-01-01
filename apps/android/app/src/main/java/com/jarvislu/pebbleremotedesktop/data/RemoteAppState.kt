package com.jarvislu.pebbleremotedesktop.data

import android.graphics.BitmapFactory
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n
import com.jarvislu.pebbleremotedesktop.ui.components.DesktopVideoDecoderController
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleMascotMood
import com.jarvislu.pebbleremotedesktop.ui.components.RemoteAudioPlayer
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.time.Instant
import java.util.UUID
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong

enum class StreamStatus {
    Connecting,
    Connected,
    PermissionDenied,
    Error,
    Disconnected,
}

enum class PreviewDisplayState {
    ASLEEP,
    LOCKED,
}

enum class TouchInputMode(val wireValue: String, val label: String) {
    Direct("direct", "Direct"),
    Trackpad("trackpad", "Trackpad");

    companion object {
        fun fromWire(value: String?): TouchInputMode =
            entries.firstOrNull { it.wireValue.equals(value, ignoreCase = true) } ?: Direct
    }
}

data class TotpLiveState(
    val code: String,
    val remainingSec: Int,
    val period: Int,
)

class RemoteAppState(
    val client: RemoteClient,
    val storage: SecureStorage,
    val lanDiscovery: LanDiscoveryManager,
    val scope: CoroutineScope,
) {
    // Multi-host state (persisted encrypted in SecureStorage; no hardcoded LAN IPs)
    var savedHosts by mutableStateOf(storage.getSavedHosts())
        private set
    var hostUrl by mutableStateOf(client.getSavedHostUrl())
        private set
    var activeStreamHostUrl by mutableStateOf<String?>(null)
        private set
    val controlPlaneHostUrl: String
        get() = hostUrl
    val effectiveStreamHostUrl: String
        get() = activeStreamHostUrl?.takeIf { it.isNotBlank() } ?: hostUrl
    var unauthorizedHostUrls by mutableStateOf<Set<String>>(emptySet())
        private set
    private var controlPlaneFailoverJob: Job? = null
    var activeDesktopTarget by mutableStateOf<String?>(null)
        private set
    var activeComputerName by mutableStateOf<String?>(null)
        private set

    // Local & Remote Settings
    var localSettings by mutableStateOf(storage.getLocalSettings())
        private set
    var remoteSettingsSupported by mutableStateOf(true)
        private set
    var isSyncingSettings by mutableStateOf(false)
        private set
    var allowPeerView by mutableStateOf(true)
        private set
    var allowPeerControl by mutableStateOf(true)
        private set
    var hostRequireBiometricAutofill by mutableStateOf(true)
        private set

    val themeMode: ThemeMode get() = ThemeMode.fromWire(localSettings.themeMode)
    val languagePreference: String get() = localSettings.language
    val dynamicColorEnabled: Boolean get() = localSettings.dynamicColorEnabled
    val trackpadSensitivity: Float get() = localSettings.trackpadSensitivity.coerceIn(0.5f, 2.5f)
    val requireBiometricLock: Boolean get() = localSettings.requireBiometricLock
    val clipboardClearSeconds: Int get() = localSettings.clipboardClearSeconds
    val screenSecurityEnabled: Boolean get() = localSettings.screenSecurityEnabled
    val qualityPreset: QualityPreset get() = QualityPreset.fromWire(localSettings.defaultPreset)

    // Diagnostics
    var hostDiagnostics by mutableStateOf<HostDiagnostics?>(null)
        private set
    var isLoadingDiagnostics by mutableStateOf(false)
        private set
    var diagnosticsError by mutableStateOf<String?>(null)
        private set
    var diagnosticsUnsupported by mutableStateOf(false)
        private set
    var speedtestResult by mutableStateOf<SpeedtestResult?>(null)
        private set
    var isRunningSpeedtest by mutableStateOf(false)
        private set
    var diagLogs by mutableStateOf<List<DiagLogEntry>>(emptyList())
        private set
    var selectedLogCategory by mutableStateOf("")
        private set
    var isLoadingLogs by mutableStateOf(false)
        private set

    // Auto-Update & Compatibility
    var updateStatus by mutableStateOf<UpdateStatus?>(null)
        private set
    var updateChecking by mutableStateOf(false)
        private set
    var updateSupported by mutableStateOf(true)
        private set
    var clientUpdateInfo by mutableStateOf<ClientUpdateInfo?>(null)
        private set
    var clientUpdateChecking by mutableStateOf(false)
        private set
    var apkUpdateState by mutableStateOf(ApkUpdateState())
        private set

    val effectiveMinClientVersion: String?
        get() = listOf(
            hostInfo?.compat?.minClientVersion,
            updateStatus?.latest?.compat?.minClientVersion,
            clientUpdateInfo?.minClientVersion,
        ).firstOrNull { !it.isNullOrBlank() }?.trim()

    val clientCompatibilityWarning: String?
        get() {
            val minVer = effectiveMinClientVersion ?: return null
            val current = com.jarvislu.pebbleremotedesktop.BuildConfig.VERSION_NAME
            if (!isClientBelowMinimumVersion(current, minVer)) return null
            return "Your app (v$current) is older than the minimum compatible version (v$minVer). Please update to avoid connection issues."
        }

    // Host Info & Displays
    var hostInfo by mutableStateOf<HostInfoResponse?>(null)
        private set
    var displays by mutableStateOf<List<DisplayInfo>>(emptyList())
        private set
    var selectedDisplayId by mutableStateOf("main")
        private set
    var targetFps by mutableIntStateOf(localSettings.defaultFps)
        private set
    var codecPreference by mutableStateOf("auto")
        private set
    var touchMode by mutableStateOf(TouchInputMode.fromWire(localSettings.defaultTouchMode))
    var hostError by mutableStateOf<String?>(null)
        private set
    var authRequired by mutableStateOf(false)
        private set
    var authErrorMessage by mutableStateOf<String?>(null)
        private set
    var isRefreshingHost by mutableStateOf(false)
        private set

    // Desktop V2 Stream & Live Telemetry (On-Demand)
    val videoController = DesktopVideoDecoderController()
    val audioPlayer = RemoteAudioPlayer()

    var isInDesktopSession by mutableStateOf(false)
        private set
    var sessionAudioEnabled by mutableStateOf(localSettings.audioEnabled)
        private set
    var sessionCurtainEnabled by mutableStateOf(localSettings.curtainEnabled)
        private set
    var isReadOnly by mutableStateOf(false)
        private set
    var controlTakenOver by mutableStateOf(false)
        private set

    var streamStatus by mutableStateOf(StreamStatus.Disconnected)
        private set
    var streamError by mutableStateOf<String?>(null)
        private set
    var connectStage by mutableStateOf("")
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
    var remoteCursorShape by mutableStateOf("default")
        private set

    private val frameCounter = AtomicInteger(0)
    private val droppedFramesCounter = AtomicInteger(0)
    private val decodeLatencySumMicros = AtomicLong(0L)
    private val decodeLatencySamples = AtomicInteger(0)
    private val latestQueueDepth = AtomicInteger(0)
    private var fpsJob: Job? = null
    internal var offlineReconnectDiagnostics by mutableStateOf(OfflineReconnectDiagnostics())
        private set
    internal val offlineReconnectCoordinator = OfflineReconnectCoordinator(
        intervalMs = DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS,
        onDiagnostics = { diag -> offlineReconnectDiagnostics = diag },
    )
    private var pingJob: Job? = null
    private var steppedDownToJpeg = false
    private var sessionOpenedAtMs: Long = 0L
    private var streamConnectStartedMs: Long = 0L
    private var firstFrameRecordedForSession = false

    // Guest Assist (Temporary Assistance)
    var guestSession by mutableStateOf<GuestSession?>(null)
        private set
    var showGuestAssistSheet by mutableStateOf(false)
    var isGuestViewerSession by mutableStateOf(false)
        private set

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
    var pendingPairingSasCode by mutableStateOf<String?>(null)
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
    var isLeavingNetwork by mutableStateOf(false)
        private set
    var connectingPeerId by mutableStateOf<String?>(null)
        private set
    var peerSwitchStatusMessage by mutableStateOf<String?>(null)
        private set

    // Live JPEG Desktop Preview Cache (keyed by cardId: "primary" or "mesh-<peerKey>")
    val previewFrames = mutableStateMapOf<String, ImageBitmap>()
    val previewStatus = mutableStateMapOf<String, PreviewDisplayState>()
    private var previewRefreshJob: Job? = null
    var isAppForeground by mutableStateOf(true)
        private set
    private var pausedForBackground = false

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
            authRequired || streamStatus == StreamStatus.PermissionDenied -> PebbleMascotMood.Locked
            streamStatus == StreamStatus.Error || hostError != null -> PebbleMascotMood.Error
            streamStatus == StreamStatus.Connected || (hostInfo != null && hostError == null) -> PebbleMascotMood.Connected
            else -> PebbleMascotMood.Idle
        }

    /**
     * Initializes background tickers and fetches host metadata WITHOUT opening video/audio streams.
     * Streaming is strictly on-demand when entering [RemoteDesktopScreen].
     */
    fun start() {
        ClientDiagnosticsLogger.attach(client) { hostUrl }
        wireVideoControllerCallbacks()
        startTotpTicker()
        if (hostUrl.isNotBlank()) {
            refreshMetadataOnly()
        }
    }

    fun stop() {
        exitDesktopSession()
        BiometricSessionCache.invalidate()
        totpTickerJob?.cancel()
        challengeTimerJob?.cancel()
        previewRefreshJob?.cancel()
        lanDiscovery.stopScan()
    }

    fun onAppBackground() {
        isAppForeground = false
        // Reset the 5-minute biometric unlock window whenever the app moves to background (ON_STOP).
        BiometricSessionCache.invalidate()
        totpTickerJob?.cancel()
        totpTickerJob = null
        if (isInDesktopSession) {
            pausedForBackground = true
            offlineReconnectCoordinator.pauseForBackground()
            disconnectStreamsKeepSessionFlag(releaseDecoder = true, cancelOfflineRecovery = false)
        }
        previewRefreshJob?.cancel()
        previewRefreshJob = null
        lanDiscovery.stopScan()
        trimBackgroundMemory(aggressive = true)
    }

    fun onAppForeground() {
        isAppForeground = true
        if (totpTickerJob == null || totpTickerJob?.isActive != true) {
            startTotpTicker()
        }
        if (pausedForBackground && isInDesktopSession && hostUrl.isNotBlank()) {
            pausedForBackground = false
            offlineReconnectCoordinator.cancel()
            startFpsMonitor()
            startPingLoop()
            connectStream()
            if (sessionAudioEnabled) {
                connectAudioStream()
            }
        } else {
            pausedForBackground = false
        }
    }

    fun onTrimMemory(level: Int) {
        if (level >= android.content.ComponentCallbacks2.TRIM_MEMORY_UI_HIDDEN) {
            trimBackgroundMemory(aggressive = level >= android.content.ComponentCallbacks2.TRIM_MEMORY_BACKGROUND)
        }
    }

    internal fun trimBackgroundMemory(aggressive: Boolean = false) {
        if (previewFrames.isNotEmpty()) {
            previewFrames.clear()
        }
        if (!isInDesktopSession || streamStatus == StreamStatus.Disconnected) {
            videoController.releaseForBackground()
        }
        if (aggressive && !isInDesktopSession) {
            hostDiagnostics = null
        }
    }

    fun enterDesktopSession() {
        if (isInDesktopSession && streamStatus == StreamStatus.Connected) return
        isInDesktopSession = true
        sessionOpenedAtMs = System.currentTimeMillis()
        sessionAudioEnabled = localSettings.audioEnabled
        sessionCurtainEnabled = localSettings.curtainEnabled
        touchMode = TouchInputMode.fromWire(localSettings.defaultTouchMode)
        targetFps = localSettings.defaultFps
        ClientDiagnosticsLogger.log(
            level = "info",
            category = "desktop",
            message = "desktop_session_open",
            fields = mapOf(
                "target" to (activeDesktopTarget ?: "local"),
                "preset" to qualityPreset.wireValue,
                "fps" to targetFps.toString(),
            ),
        )
        startFpsMonitor()
        startPingLoop()
        if (hostUrl.isNotBlank()) {
            connectStream()
            if (sessionAudioEnabled) {
                connectAudioStream()
            }
        }
    }

    fun exitDesktopSession() {
        if (!isInDesktopSession && streamStatus == StreamStatus.Disconnected && !hasRenderedFrame) {
            return
        }
        val wasInSession = isInDesktopSession
        isInDesktopSession = false
        pausedForBackground = false
        if (wasInSession && sessionOpenedAtMs > 0L) {
            val durationMs = (System.currentTimeMillis() - sessionOpenedAtMs).coerceAtLeast(0L)
            sessionOpenedAtMs = 0L
            ClientDiagnosticsLogger.log(
                level = "info",
                category = "desktop",
                message = "desktop_session_close (${durationMs}ms)",
                fields = mapOf(
                    "durationMs" to durationMs.toString(),
                    "target" to (activeDesktopTarget ?: "local"),
                ),
            )
        }
        disconnectStreamsKeepSessionFlag(releaseDecoder = true)
    }

    private fun disconnectStreamsKeepSessionFlag(
        releaseDecoder: Boolean = false,
        cancelOfflineRecovery: Boolean = true,
    ) {
        fpsJob?.cancel()
        fpsJob = null
        if (cancelOfflineRecovery) {
            offlineReconnectCoordinator.cancel()
        }
        pingJob?.cancel()
        pingJob = null
        // Update observable UI state immediately (<0.1ms) before non-blocking IO teardown
        streamStatus = StreamStatus.Disconnected
        streamError = null
        hasRenderedFrame = false
        measuredFps = 0
        rttMs = -1
        remoteCursorShape = "default"
        frameCounter.set(0)
        droppedFramesCounter.set(0)
        decodeLatencySumMicros.set(0L)
        decodeLatencySamples.set(0)
        latestQueueDepth.set(0)
        videoController.setCursorShape("default")
        audioPlayer.stop()
        if (releaseDecoder) {
            videoController.releaseForBackground()
        } else {
            videoController.reset(clearFrame = false)
        }
        client.disconnectDesktopStream()
    }

    private fun wireVideoControllerCallbacks() {
        videoController.onFrameRendered = { w, h, codecLabel, isIdleHeartbeat ->
            if (isInDesktopSession) {
                if (!isIdleHeartbeat) {
                    frameCounter.incrementAndGet()
                }
                if (!firstFrameRecordedForSession && streamConnectStartedMs > 0L) {
                    firstFrameRecordedForSession = true
                    val firstFrameMs = (System.currentTimeMillis() - streamConnectStartedMs).coerceAtLeast(0L)
                    ClientDiagnosticsLogger.log(
                        level = if (firstFrameMs >= 1500L) "warn" else "info",
                        category = "desktop",
                        message = "video_first_frame (${firstFrameMs}ms)",
                        fields = mapOf(
                            "firstFrameMs" to firstFrameMs.toString(),
                            "codec" to codecLabel.ifBlank { activeCodec },
                            "target" to (activeDesktopTarget ?: "local"),
                        ),
                    )
                }
                val needsUiUpdate = !hasRenderedFrame ||
                    (w > 0 && frameWidth != w) ||
                    (h > 0 && frameHeight != h) ||
                    (codecLabel.isNotBlank() && activeCodec != codecLabel) ||
                    streamStatus != StreamStatus.Connected ||
                    streamError != null
                if (needsUiUpdate) {
                    scope.launch(Dispatchers.Main.immediate) {
                        if (!isInDesktopSession) return@launch
                        hasRenderedFrame = true
                        if (w > 0) frameWidth = w
                        if (h > 0) frameHeight = h
                        if (codecLabel.isNotBlank()) activeCodec = codecLabel
                        if (streamStatus != StreamStatus.Connected) {
                            streamStatus = StreamStatus.Connected
                        }
                        if (connectStage.isNotEmpty()) connectStage = ""
                        streamError = null
                    }
                }
            }
        }
        videoController.onDecodeStall = { gapMs, codecLabel ->
            ClientDiagnosticsLogger.log(
                level = "warn",
                category = "desktop",
                message = "desktop_decode_stall (gap=${gapMs}ms)",
                fields = mapOf(
                    "gapMs" to gapMs.toString(),
                    "codec" to codecLabel.ifBlank { activeCodec },
                    "target" to (activeDesktopTarget ?: "local"),
                ),
            )
        }
        videoController.onRequestKeyframe = {
            client.sendVideoKeyframeRequest()
        }
        videoController.onFramesDropped = { count ->
            if (isInDesktopSession && count > 0) {
                droppedFramesCounter.addAndGet(count)
            }
        }
        videoController.onDecodeLatencySample = { decodeMs ->
            if (isInDesktopSession && decodeMs.isFinite() && decodeMs >= 0.0) {
                decodeLatencySumMicros.addAndGet((decodeMs * 1000.0).toLong())
                decodeLatencySamples.incrementAndGet()
            }
        }
        videoController.onQueueDepthChanged = { depth ->
            if (isInDesktopSession) {
                latestQueueDepth.set(depth.coerceAtLeast(0))
            }
        }
        videoController.onHardwareDecodeFailed = { reason ->
            scope.launch(Dispatchers.Main.immediate) {
                if (isInDesktopSession && !steppedDownToJpeg && codecPreference != "jpeg") {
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

    fun clearAuthError() {
        authRequired = false
        authErrorMessage = null
    }

    fun clearUnauthorizedHost(url: String) {
        val norm = ControlPlaneFailover.normalizeHostUrl(url)
        if (norm.isNotEmpty() && norm in unauthorizedHostUrls) {
            unauthorizedHostUrls = unauthorizedHostUrls - norm
        }
    }

    fun hostReachability(url: String, peerOnline: Boolean): HostReachabilityState =
        ControlPlaneFailover.resolveHostReachability(
            hostUrl = url,
            unauthorizedHostUrls = unauthorizedHostUrls,
            peerOnline = peerOnline,
        )

    private fun isHttp401ErrorMessage(message: String?): Boolean =
        DesktopV2WireCore.isHttp401ErrorMessage(message)

    private fun handleApiError(e: Throwable, failedHostUrl: String = hostUrl): Boolean {
        val is401 = (e is RemoteApiException && e.statusCode == 401) ||
            isHttp401ErrorMessage(e.message)
        if (!is401) return false

        val failureCode = AuthFailureCode.parse((e as? RemoteApiException)?.errorCode)
        val normFailed = ControlPlaneFailover.normalizeHostUrl(failedHostUrl)
        if (normFailed.isNotEmpty()) {
            unauthorizedHostUrls = unauthorizedHostUrls + normFailed
        }

        val normControlPlane = ControlPlaneFailover.normalizeHostUrl(hostUrl)
        if (normFailed.isNotEmpty() && normControlPlane.isNotEmpty() && normFailed != normControlPlane) {
            return true
        }

        attemptControlPlaneFailover(failedHostUrl = failedHostUrl, failureCode = failureCode)
        return true
    }

    private fun attemptControlPlaneFailover(failedHostUrl: String, failureCode: AuthFailureCode) {
        if (controlPlaneFailoverJob?.isActive == true) return
        val savedCandidates = savedHosts.map { host ->
            val norm = normalizeMeshHostUrl(host.url)
            ControlPlaneCandidate(
                url = norm,
                source = ControlPlaneCandidateSource.SAVED_HOST,
                displayName = host.name,
                hasToken = storage.getSessionToken(norm).isNotBlank(),
                isRecentlyHealthy = ControlPlaneFailover.normalizeHostUrl(norm) !in unauthorizedHostUrls,
                lastSuccessAtMs = host.addedAt,
            )
        }
        val peerCandidates = meshPeers.mapNotNull { peer ->
            val norm = peer.normalizedHostUrl
            if (norm.isBlank()) null
            else ControlPlaneCandidate(
                url = norm,
                source = ControlPlaneCandidateSource.CACHED_MESH_PEER,
                displayName = peer.displayName,
                peerId = peer.peerId,
                hasToken = storage.getSessionToken(norm).isNotBlank(),
                isRecentlyHealthy = peer.online,
            )
        }

        controlPlaneFailoverJob = scope.launch {
            try {
                val outcome = ControlPlaneFailover.executeFailover(
                    failedHostUrl = failedHostUrl,
                    failureCode = failureCode,
                    unauthorizedHostUrls = unauthorizedHostUrls,
                    savedHosts = savedCandidates,
                    cachedMeshPeers = peerCandidates,
                    probe = { cand ->
                        try {
                            client.getInfo(cand.url)
                            ControlPlaneProbeOutcome.Healthy
                        } catch (err: RemoteApiException) {
                            if (err.statusCode == 401) {
                                ControlPlaneProbeOutcome.Unauthorized(AuthFailureCode.parse(err.errorCode))
                            } else {
                                ControlPlaneProbeOutcome.Unreachable(err.message ?: "HTTP ${err.statusCode}")
                            }
                        } catch (err: Exception) {
                            ControlPlaneProbeOutcome.Unreachable(err.message ?: "unreachable")
                        }
                    },
                )
                unauthorizedHostUrls = unauthorizedHostUrls + outcome.newlyUnauthorizedHostUrls
                val selected = outcome.selectedCandidate
                if (selected != null) {
                    clearUnauthorizedHost(selected.url)
                    clearAuthError()
                    if (!normalizeMeshHostUrl(hostUrl).equals(normalizeMeshHostUrl(selected.url), ignoreCase = true)) {
                        hostUrl = client.saveHostUrl(selected.url, name = selected.displayName.takeIf { it.isNotBlank() })
                        savedHosts = storage.getSavedHosts()
                    }
                    refreshMetadataOnly()
                } else if (outcome.shouldSetGlobalUnauthorized) {
                    authRequired = true
                    authErrorMessage = if (failureCode == AuthFailureCode.MESH_PROFILE_SWITCHED) {
                        "Host switched Mesh profile (401). Re-pair with your computer or restore its previous Mesh backup."
                    } else {
                        PebbleI18n.t(
                            "hosts_repair_qr_prompt",
                            "Pairing expired or access was revoked. Scan your computer's QR code to reconnect.",
                        )
                    }
                }
            } finally {
                controlPlaneFailoverJob = null
            }
        }
    }

    // -------------------------------------------------------------------------
    // Multi-Host Management
    // -------------------------------------------------------------------------
    fun addAndSelectHost(name: String, rawUrl: String) {
        val normalized = normalizeMeshHostUrl(rawUrl)
        if (normalized.isBlank()) {
            showToast("Please enter a valid host address")
            return
        }
        val cleanName = cleanDeviceLabel(name.trim().ifBlank { hostDisplayLabel(normalized) })
        savedHosts = storage.upsertHost(
            SavedHost(
                id = UUID.randomUUID().toString(),
                name = cleanName,
                url = normalized,
                addedAt = System.currentTimeMillis(),
            ),
        )
        updateHostUrl(normalized, displayName = cleanName)
    }

    fun connectToDiscoveredLanHost(host: DiscoveredLanHost) {
        lanDiscovery.stopScan()
        val cleanName = host.displayName
        scope.launch {
            val bestUrl = client.raceHealthyDesktopEndpoint(host.candidateUrls) ?: host.url
            addAndSelectHost(cleanName, bestUrl)
        }
    }

    fun selectSavedHost(host: SavedHost) {
        updateHostUrl(host.url, displayName = host.name.takeIf { it.isNotBlank() })
    }

    fun removeSavedHost(host: SavedHost) {
        savedHosts = storage.removeHost(host.id)
        if (normalizeMeshHostUrl(hostUrl).equals(normalizeMeshHostUrl(host.url), ignoreCase = true)) {
            val next = savedHosts.firstOrNull()
            if (next != null) {
                updateHostUrl(next.url, displayName = next.name)
            } else {
                exitDesktopSession()
                hostUrl = client.saveHostUrl("")
                hostInfo = null
                displays = emptyList()
                meshPeers = emptyList()
                vaultItems = emptyList()
                previewFrames.clear()
                previewStatus.clear()
                hostError = null
            }
        }
        showToast("Removed host \"${host.name.ifBlank { hostDisplayLabel(host.url) }}\"")
    }

    fun updateHostUrl(newUrl: String, displayName: String? = null) {
        peerSwitchStatusMessage = null
        clearAuthError()
        clearUnauthorizedHost(newUrl)
        activeStreamHostUrl = null
        activeDesktopTarget = null
        activeComputerName = displayName
        previewFrames.clear()
        previewStatus.clear()
        hostUrl = client.saveHostUrl(newUrl, name = displayName)
        savedHosts = storage.getSavedHosts()
        if (hostUrl.isNotBlank()) {
            refreshMetadataOnly()
            if (isInDesktopSession) {
                connectStream()
                if (sessionAudioEnabled) connectAudioStream()
            }
        }
    }

    fun selectDesktopTarget(target: String?, name: String? = null) {
        activeStreamHostUrl = null
        val clean = target?.trim().orEmpty()
        activeDesktopTarget = if (clean.isEmpty() || clean.equals("local", ignoreCase = true)) null else clean
        activeComputerName = name?.trim()?.takeIf { it.isNotBlank() }
            ?: if (activeDesktopTarget == null) hostInfo?.hostname?.takeIf { it.isNotBlank() } else null
        peerSwitchStatusMessage = null
        if (isInDesktopSession) {
            connectStream()
            if (sessionAudioEnabled) connectAudioStream()
        }
    }

    fun refreshMetadataOnly() {
        if (hostUrl.isBlank()) return
        scope.launch {
            launch { refreshHostInfo() }
            launch { loadVaultItems() }
            launch { loadAuditEvents() }
            launch { refreshMeshPeers() }
            launch { loadRemoteSettings() }
            launch { refreshUpdateStatus() }
        }
    }

    suspend fun refreshUpdateStatus() {
        if (hostUrl.isBlank()) {
            updateStatus = null
            return
        }
        runCatching { client.getUpdateStatus(hostUrl) }
            .onSuccess { res ->
                if (res == null) {
                    updateSupported = false
                    updateStatus = null
                } else {
                    updateSupported = true
                    updateStatus = res
                }
            }
    }

    fun checkForUpdates() {
        if (hostUrl.isBlank() || updateChecking) return
        scope.launch {
            updateChecking = true
            try {
                val res = client.checkForUpdates(hostUrl)
                if (res == null) {
                    updateSupported = false
                } else {
                    updateSupported = true
                    updateStatus = res
                }
            } catch (err: Throwable) {
                val cur = updateStatus
                if (cur != null) {
                    updateStatus = cur.copy(
                        state = "error",
                        error = err.message ?: "Update check failed",
                        errorCode = "network_error",
                    )
                }
            } finally {
                updateChecking = false
            }
        }
    }

    fun applyUpdate() {
        if (hostUrl.isBlank()) return
        scope.launch {
            try {
                updateStatus = client.applyUpdate(hostUrl)
            } catch (err: Throwable) {
                val cur = updateStatus
                if (cur != null) {
                    updateStatus = cur.copy(
                        state = "error",
                        error = err.message ?: "Failed to apply update",
                        errorCode = "apply_failed",
                    )
                }
            }
        }
    }

    fun cancelUpdate() {
        if (hostUrl.isBlank()) return
        scope.launch {
            runCatching { client.cancelUpdate(hostUrl) }
                .onSuccess { updateStatus = it }
        }
    }

    fun updateUpdateConfig(
        autoCheck: Boolean? = null,
        autoApply: Boolean? = null,
        autoFollowPeers: Boolean? = null,
        channel: String? = null,
        interval: String? = null,
    ) {
        if (hostUrl.isBlank()) return
        val patch = UpdateConfigPatch(
            autoCheck = autoCheck,
            autoApply = autoApply,
            autoFollowPeers = autoFollowPeers,
            channel = channel,
            interval = interval,
        )
        if (patch.isEmpty) return
        scope.launch {
            runCatching { client.patchUpdateConfig(hostUrl, patch) }
                .onSuccess { res ->
                    if (res == null) {
                        updateSupported = false
                    } else {
                        updateSupported = true
                        updateStatus = res
                    }
                }
        }
    }

    fun checkClientUpdate() {
        if (clientUpdateChecking) return
        scope.launch {
            clientUpdateChecking = true
            try {
                val preferredChannel = updateStatus?.config?.channel?.ifBlank { "stable" } ?: "stable"
                val release = runCatching {
                    client.fetchUpdateManifest().resolvedRelease(preferredChannel)
                }.getOrNull() ?: client.fetchLatestGitHubRelease()
                    ?: throw IllegalStateException("No release metadata available.")

                val latestVer = release.version.trim()
                val minVer = release.compat?.minClientVersion?.trim().orEmpty()
                val apk = ApkSelfUpdater.pickAndroidApkAsset(release.assets)
                val current = com.jarvislu.pebbleremotedesktop.BuildConfig.VERSION_NAME
                val hasNewer = latestVer.isNotEmpty() && isSemVerNewer(latestVer, current)
                val mustUpgrade = minVer.isNotEmpty() && isClientBelowMinimumVersion(current, minVer)
                val notes = release.notes.trim()
                val htmlUrl = release.resolvedHtmlUrl.ifBlank { ApkSelfUpdater.RELEASES_PAGE_URL }.trim()

                clientUpdateInfo = ClientUpdateInfo(
                    latestVersion = latestVer,
                    minClientVersion = minVer,
                    hasUpdate = hasNewer,
                    requiresUpgrade = mustUpgrade,
                    notes = notes,
                    htmlUrl = htmlUrl,
                    apkAsset = apk,
                    checkedAtMs = System.currentTimeMillis(),
                    error = null,
                )
            } catch (err: Throwable) {
                clientUpdateInfo = ClientUpdateInfo(
                    minClientVersion = effectiveMinClientVersion.orEmpty(),
                    htmlUrl = ApkSelfUpdater.RELEASES_PAGE_URL,
                    checkedAtMs = System.currentTimeMillis(),
                    error = err.message ?: "Unable to check for client updates.",
                )
            } finally {
                clientUpdateChecking = false
            }
        }
    }

    fun downloadAndInstallClientApk(context: android.content.Context) {
        val asset = clientUpdateInfo?.apkAsset
        if (asset == null) {
            ApkSelfUpdater.openExternalUrl(
                context,
                clientUpdateInfo?.htmlUrl?.ifBlank { null } ?: ApkSelfUpdater.RELEASES_PAGE_URL,
            )
            return
        }
        val appContext = context.applicationContext
        if (apkUpdateState.phase == ApkUpdatePhase.DOWNLOADING || apkUpdateState.phase == ApkUpdatePhase.VERIFYING) {
            return
        }
        scope.launch {
            apkUpdateState = ApkUpdateState(phase = ApkUpdatePhase.DOWNLOADING, progress = 0)
            val result = ApkSelfUpdater.downloadAndVerifyApkWithMeshFallback(
                context = appContext,
                httpClient = client.downloadHttpClient,
                asset = asset,
                meshHostUrl = hostUrl.takeIf { it.isNotBlank() },
                meshAuthToken = hostUrl.takeIf { it.isNotBlank() }?.let { client.getSavedSessionToken(it) },
                version = clientUpdateInfo?.latestVersion,
                abi = android.os.Build.SUPPORTED_ABIS?.firstOrNull().orEmpty(),
                onProgress = { pct ->
                    apkUpdateState = ApkUpdateState(phase = ApkUpdatePhase.DOWNLOADING, progress = pct)
                },
            )
            result.onSuccess { file ->
                apkUpdateState = ApkUpdateState(
                    phase = ApkUpdatePhase.READY_TO_INSTALL,
                    progress = 100,
                    downloadedFilePath = file.absolutePath,
                )
                if (!ApkSelfUpdater.canRequestPackageInstalls(appContext)) {
                    ApkSelfUpdater.openInstallPermissionSettings(appContext)
                    showToast("Allow installing unknown apps, then tap Install APK.")
                    return@onSuccess
                }
                val launched = ApkSelfUpdater.launchApkInstaller(appContext, file)
                if (launched) {
                    apkUpdateState = apkUpdateState.copy(phase = ApkUpdatePhase.INSTALLING)
                } else {
                    apkUpdateState = apkUpdateState.copy(
                        phase = ApkUpdatePhase.ERROR,
                        error = "Unable to launch package installer.",
                    )
                }
            }.onFailure { err ->
                apkUpdateState = ApkUpdateState(
                    phase = ApkUpdatePhase.ERROR,
                    error = err.message ?: "APK verification or download failed.",
                )
            }
        }
    }

    fun installDownloadedApkIfReady(context: android.content.Context) {
        val path = apkUpdateState.downloadedFilePath ?: return
        val file = java.io.File(path)
        if (!file.isFile) return
        if (!ApkSelfUpdater.canRequestPackageInstalls(context)) {
            ApkSelfUpdater.openInstallPermissionSettings(context)
            showToast("Allow installing unknown apps to continue.")
            return
        }
        if (ApkSelfUpdater.launchApkInstaller(context, file)) {
            apkUpdateState = apkUpdateState.copy(phase = ApkUpdatePhase.INSTALLING)
        } else {
            apkUpdateState = apkUpdateState.copy(
                phase = ApkUpdatePhase.ERROR,
                error = "Unable to launch package installer.",
            )
        }
    }

    fun refreshAllAndConnect() {
        refreshMetadataOnly()
        if (isInDesktopSession && hostUrl.isNotBlank()) {
            connectStream()
            if (sessionAudioEnabled) connectAudioStream()
        }
    }

    fun upgradeLegacyHostAddressIfNeeded(
        meshEntryLinks: List<String> = emptyList(),
        directMeshLink: String? = null,
    ) {
        val current = normalizeMeshHostUrl(hostUrl)
        if (!isLegacyMeshOrTailcatPrefix(current)) return
        val upgraded = preferredUpgradedMeshAddress(
            currentAddress = current,
            meshEntryLinks = meshEntryLinks,
            directMeshLink = directMeshLink,
        ) ?: return
        if (upgraded.equals(current, ignoreCase = true)) return

        val existingToken = storage.getSessionToken(current)
        if (existingToken.isNotBlank() && storage.getSessionToken(upgraded).isBlank()) {
            storage.saveSessionToken(existingToken, upgraded)
        }
        val existingHost = savedHosts.firstOrNull {
            normalizeMeshHostUrl(it.url).equals(current, ignoreCase = true)
        }
        if (existingHost != null) {
            storage.removeHost(existingHost.id)
        }
        val label = existingHost?.name?.ifBlank { null }
            ?: hostInfo?.hostname?.ifBlank { null }
            ?: hostDisplayLabel(upgraded)
        hostUrl = client.saveHostUrl(upgraded, name = label)
        savedHosts = storage.getSavedHosts()
    }

    suspend fun refreshHostInfo() {
        if (hostUrl.isBlank()) {
            hostInfo = null
            hostError = null
            return
        }
        isRefreshingHost = true
        hostError = null
        try {
            val info = client.getInfo(hostUrl)
            clearAuthError()
            hostInfo = info
            upgradeLegacyHostAddressIfNeeded()
            if (activeDesktopTarget == null && info.hostname.isNotBlank()) {
                activeComputerName = cleanDeviceLabel(info.hostname)
            }
            val foundDisplays = if (info.displays.isNotEmpty()) {
                info.displays
            } else {
                runCatching { client.getDisplays(hostUrl) }.getOrDefault(emptyList())
            }
            displays = foundDisplays
            if (foundDisplays.isNotEmpty() && foundDisplays.none { it.id == selectedDisplayId }) {
                selectedDisplayId = (foundDisplays.firstOrNull { it.primary } ?: foundDisplays.first()).id
            }
            if (info.isMacOSHost && !info.permissions.screenRecording && info.hostname.isNotBlank() && isInDesktopSession) {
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
            if (handleApiError(e)) {
                hostError = authErrorMessage
            } else {
                hostError = e.message ?: "Unable to reach host"
            }
            if (isInDesktopSession) {
                streamStatus = StreamStatus.Error
                streamError = hostError
            }
        } finally {
            isRefreshingHost = false
        }
    }

    fun requestHostPermission(permission: String) {
        if (hostUrl.isBlank()) {
            showToast("No host configured")
            return
        }
        if (hostInfo != null && hostInfo?.isMacOSHost == false) {
            showToast("System permissions are not required on this host")
            return
        }
        scope.launch {
            runCatching { client.requestHostPermission(hostUrl, permission, openSettings = true) }
                .onSuccess { ok ->
                    if (ok) {
                        showToast("Permission prompt sent to host")
                        delay(1000L)
                        refreshHostInfo()
                    } else {
                        showToast("Host does not support remote permission request")
                    }
                }
                .onFailure { err ->
                    showToast("Permission request failed: ${err.message}")
                }
        }
    }

    // -------------------------------------------------------------------------
    // Settings & Diagnostics Sync (with graceful 404 fallback)
    // -------------------------------------------------------------------------
    fun loadRemoteSettings() {
        if (hostUrl.isBlank()) return
        scope.launch {
            runCatching { client.getSettings(hostUrl) }
                .onSuccess { remote ->
                    if (remote == null) {
                        remoteSettingsSupported = false
                    } else {
                        remoteSettingsSupported = true
                        allowPeerView = remote.allowPeerView
                        allowPeerControl = remote.allowPeerControl
                        hostRequireBiometricAutofill = remote.requireBiometricAutofill
                        val merged = localSettings.mergeRemote(remote)
                        localSettings = merged
                        storage.saveLocalSettings(merged)
                        targetFps = merged.defaultFps
                    }
                }
        }
    }

    fun updateSettings(
        syncToHost: Boolean = true,
        transform: (LocalAppSettings) -> LocalAppSettings,
    ) {
        val next = transform(localSettings)
        localSettings = next
        storage.saveLocalSettings(next)
        PebbleI18n.setLanguagePreference(next.language)
        targetFps = next.defaultFps
        touchMode = TouchInputMode.fromWire(next.defaultTouchMode)

        if (syncToHost && hostUrl.isNotBlank()) {
            scope.launch {
                isSyncingSettings = true
                runCatching {
                    client.patchSettings(
                        hostUrl,
                        next.toRemoteSettings(
                            allowPeerView = allowPeerView,
                            allowPeerControl = allowPeerControl,
                            requireBiometricAutofill = hostRequireBiometricAutofill,
                        ),
                    )
                }.onSuccess { resp ->
                    if (resp == null) {
                        remoteSettingsSupported = false
                    } else {
                        remoteSettingsSupported = true
                    }
                }
                isSyncingSettings = false
            }
        }
    }

    fun loadDiagnostics() {
        if (hostUrl.isBlank()) {
            hostDiagnostics = null
            diagnosticsError = "No host configured"
            return
        }
        scope.launch {
            isLoadingDiagnostics = true
            diagnosticsError = null
            diagnosticsUnsupported = false
            runCatching { client.getDiagnostics(hostUrl) }
                .onSuccess { diag ->
                    if (diag == null) {
                        diagnosticsUnsupported = true
                        hostDiagnostics = null
                    } else {
                        hostDiagnostics = diag
                    }
                }
                .onFailure { err ->
                    diagnosticsError = err.message ?: "Unable to fetch host diagnostics"
                }
            isLoadingDiagnostics = false
        }
    }

    fun runSpeedtest() {
        if (isRunningSpeedtest || hostUrl.isBlank()) return
        scope.launch {
            isRunningSpeedtest = true
            val res = SpeedtestRunner.run(
                client = client,
                baseUrl = hostUrl,
                target = activeDesktopTarget,
            )
            speedtestResult = res
            isRunningSpeedtest = false
            loadDebugLogs(selectedLogCategory)
        }
    }

    fun selectLogCategory(category: String) {
        selectedLogCategory = category
        loadDebugLogs(category)
    }

    fun loadDebugLogs(category: String = selectedLogCategory) {
        scope.launch {
            isLoadingLogs = true
            val entries = if (hostUrl.isNotBlank()) {
                runCatching { ClientDiagnosticsLogger.flushNow() }
                runCatching {
                    client.fetchDebugLogs(baseUrl = hostUrl, category = category, limit = 200).entries
                }.getOrElse {
                    ClientDiagnosticsLogger.localEntries(category = category, limit = 200)
                }
            } else {
                ClientDiagnosticsLogger.localEntries(category = category, limit = 200)
            }
            diagLogs = entries
            isLoadingLogs = false
        }
    }

    fun clearDebugLogs() {
        scope.launch {
            ClientDiagnosticsLogger.clearLocal()
            if (hostUrl.isNotBlank()) {
                runCatching { client.clearDebugLogs(hostUrl) }
            }
            diagLogs = emptyList()
        }
    }

    // -------------------------------------------------------------------------
    // Stream Controls (Audio, Curtain, Read-Only, Codec, Display)
    // -------------------------------------------------------------------------
    fun selectDisplay(displayId: String) {
        if (selectedDisplayId == displayId) return
        selectedDisplayId = displayId
        if (isInDesktopSession) connectStream()
    }

    fun selectFps(fps: Int) {
        targetFps = fps.coerceIn(5, 120)
        if (isInDesktopSession) connectStream()
    }

    fun selectCodec(codec: String) {
        val clean = codec.trim().lowercase().ifBlank { "auto" }
        if (codecPreference == clean) return
        codecPreference = clean
        steppedDownToJpeg = (clean == "jpeg")
        if (isInDesktopSession) connectStream()
    }

    fun toggleTouchMode() {
        touchMode = if (touchMode == TouchInputMode.Direct) {
            TouchInputMode.Trackpad
        } else {
            TouchInputMode.Direct
        }
    }

    fun toggleReadOnly() {
        isReadOnly = !isReadOnly
        if (!isReadOnly) {
            controlTakenOver = false
        }
        client.sendViewOnly(isReadOnly)
        showToast(if (isReadOnly) "Read-only mode enabled" else "Interactive control enabled")
    }

    fun takeOverControl() {
        controlTakenOver = false
        client.sendTakeOverControl()
    }

    fun toggleSessionAudio() {
        sessionAudioEnabled = !sessionAudioEnabled
        if (sessionAudioEnabled) {
            connectAudioStream()
            showToast("Remote audio enabled")
        } else {
            audioPlayer.stop()
            client.disconnectDesktopAudio()
            showToast("Remote audio muted")
        }
    }

    fun toggleSessionCurtain() {
        val next = !sessionCurtainEnabled
        sessionCurtainEnabled = next
        val sent = client.sendCurtainMode(next)
        if (sent) {
            showToast(if (next) "Privacy curtain enabled" else "Privacy curtain disabled")
        } else {
            showToast("Curtain preference updated")
        }
    }

    fun requestStreamRefresh() {
        if (!client.sendRefreshStream() && isInDesktopSession) {
            connectStream()
        }
    }

    private fun connectAudioStream() {
        val streamBase = effectiveStreamHostUrl
        if (!isInDesktopSession || streamBase.isBlank()) return
        val streamTarget = if (activeStreamHostUrl.isNullOrBlank()) activeDesktopTarget else null
        audioPlayer.setMuted(false)
        audioPlayer.start()
        client.connectDesktopAudio(
            baseUrl = streamBase,
            displayId = selectedDisplayId,
            target = streamTarget,
            callbacks = AudioStreamCallbacks(
                onFormat = { rate, channels ->
                    audioPlayer.configure(rate, channels)
                },
                onPcmFrame = { pcm ->
                    audioPlayer.enqueuePcmFrame(pcm)
                },
                onClosed = {
                    // Keep player quiet until reopened
                },
                onError = {
                    // Audio is optional; never disrupt video/control stream
                },
            ),
        )
    }

    fun connectStream(overrideCodec: String? = null) {
        val streamBase = effectiveStreamHostUrl
        if (streamBase.isBlank()) {
            streamStatus = StreamStatus.Error
            streamError = "No host configured"
            return
        }
        val streamTarget = if (activeStreamHostUrl.isNullOrBlank()) activeDesktopTarget else null
        wireVideoControllerCallbacks()
        val requestedCodec = overrideCodec ?: when (codecPreference) {
            "auto" -> if (DesktopVideoDecoderController.supportsHardwareHevc) "auto" else "h264"
            else -> codecPreference
        }
        streamStatus = StreamStatus.Connecting
        streamError = null
        connectStage = ""
        isReadOnly = false
        controlTakenOver = false
        activeCodec = ""
        hasRenderedFrame = false
        rttMs = -1
        remoteCursorShape = "default"
        frameCounter.set(0)
        droppedFramesCounter.set(0)
        decodeLatencySumMicros.set(0L)
        decodeLatencySamples.set(0)
        latestQueueDepth.set(0)
        videoController.setCursorShape("default")
        streamConnectStartedMs = System.currentTimeMillis()
        firstFrameRecordedForSession = false
        videoController.reset(clearFrame = false)

        client.connectDesktopV2(
            baseUrl = streamBase,
            displayId = selectedDisplayId,
            codec = requestedCodec,
            quality = qualityPreset.wireValue,
            fps = targetFps,
            target = streamTarget,
            callbacks = V2StreamCallbacks(
                onVideoOpen = {
                    scope.launch(Dispatchers.Main) {
                        if (!isInDesktopSession) return@launch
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
                onControlOpen = {
                    if (isInDesktopSession && sessionCurtainEnabled) {
                        client.sendCurtainMode(true)
                    }
                },
                onCodecConfig = { header, config ->
                    if (!isInDesktopSession) return@V2StreamCallbacks
                    videoController.onCodecConfig(header, config)
                    scope.launch(Dispatchers.Main) {
                        if (!isInDesktopSession) return@launch
                        activeCodec = header.codecName
                        if (header.width > 0) frameWidth = header.width
                        if (header.height > 0) frameHeight = header.height
                    }
                },
                onVideoFrame = { header, raw, offset, length ->
                    if (!isInDesktopSession) return@V2StreamCallbacks
                    videoController.onVideoFrame(header, raw, offset, length)
                },
                onVideoFrameBuffer = { header, buffer, offset, length ->
                    if (!isInDesktopSession) return@V2StreamCallbacks
                    videoController.onVideoFrameBuffer(header, buffer, offset, length)
                },
                onStillJpeg = { header, raw, offset, length ->
                    if (!isInDesktopSession) return@V2StreamCallbacks
                    videoController.onStillJpeg(header, raw, offset, length)
                },
                onTelemetry = { codec, _, bitrate, w, h ->
                    if (!isInDesktopSession) return@V2StreamCallbacks
                    scope.launch(Dispatchers.Main) {
                        if (!isInDesktopSession) return@launch
                        if (!codec.isNullOrBlank()) activeCodec = codec
                        if (bitrate != null && bitrate > 0) bitrateKbps = bitrate
                        if (w != null && w > 0) frameWidth = w
                        if (h != null && h > 0) frameHeight = h
                    }
                },
                onRttMs = { rtt ->
                    if (!isInDesktopSession) return@V2StreamCallbacks
                    scope.launch(Dispatchers.Main) {
                        if (!isInDesktopSession) return@launch
                        rttMs = rtt
                    }
                },
                onCursorShape = { shape ->
                    if (!isInDesktopSession) return@V2StreamCallbacks
                    videoController.setCursorShape(shape)
                    scope.launch(Dispatchers.Main.immediate) {
                        if (!isInDesktopSession) return@launch
                        if (remoteCursorShape != shape) {
                            remoteCursorShape = shape
                        }
                    }
                },
                onConnectStage = { stage ->
                    if (!isInDesktopSession) return@V2StreamCallbacks
                    scope.launch(Dispatchers.Main) {
                        if (!isInDesktopSession || hasRenderedFrame) return@launch
                        connectStage = stage.lowercase()
                    }
                },
                onPermissionDenied = { msg ->
                    if (!isInDesktopSession) return@V2StreamCallbacks
                    scope.launch(Dispatchers.Main) {
                        if (!isInDesktopSession) return@launch
                        streamStatus = StreamStatus.PermissionDenied
                        streamError = msg
                    }
                },
                onControlRoleChanged = { viewOnly, reason ->
                    if (!isInDesktopSession) return@V2StreamCallbacks
                    scope.launch(Dispatchers.Main) {
                        if (!isInDesktopSession) return@launch
                        isReadOnly = viewOnly
                        val takenOver = viewOnly && reason == "taken_over"
                        controlTakenOver = takenOver
                        if (takenOver) {
                            showToast(
                                PebbleI18n.t(
                                    "desktop_view_only_taken_over",
                                    "View-only mode — control was taken over by another client",
                                ),
                            )
                        }
                    }
                },
                onError = { err ->
                    if (!isInDesktopSession) return@V2StreamCallbacks
                    scope.launch(Dispatchers.Main) {
                        if (!isInDesktopSession) return@launch
                        if (isHttp401ErrorMessage(err)) {
                            authRequired = true
                            authErrorMessage = PebbleI18n.t(
                                "hosts_repair_qr_prompt",
                                "Pairing expired or access was revoked. Scan your computer's QR code to reconnect.",
                            )
                        }
                        streamStatus = StreamStatus.Error
                        streamError = err
                        if (!authRequired && isOfflineErrorMessage(err)) {
                            scheduleOfflineHostRecovery()
                        }
                    }
                },
                onClosed = {
                    scope.launch(Dispatchers.Main) {
                        if (isInDesktopSession && streamStatus == StreamStatus.Connected) {
                            streamStatus = StreamStatus.Disconnected
                        }
                    }
                },
            ),
        )
    }

    private fun scheduleOfflineHostRecovery() {
        offlineReconnectCoordinator.start(
            scope = scope,
            canContinue = {
                isInDesktopSession && isAppForeground && streamStatus == StreamStatus.Error && !authRequired
            },
            probe = {
                refreshHostInfo()
                val err = hostError
                if (err == null && hostInfo != null) {
                    OfflineProbeResult.Ready
                } else {
                    OfflineProbeResult.Failed(err?.takeIf { it.isNotBlank() } ?: "host_unreachable")
                }
            },
            onRecovered = {
                refreshAllAndConnect()
            },
        )
    }

    private fun startFpsMonitor() {
        fpsJob?.cancel()
        fpsJob = scope.launch {
            while (isActive) {
                delay(1000)
                val fps = frameCounter.getAndSet(0)
                measuredFps = fps
                if (isInDesktopSession && streamStatus == StreamStatus.Connected && hasRenderedFrame) {
                    val dropped = droppedFramesCounter.getAndSet(0)
                    val sumUs = decodeLatencySumMicros.getAndSet(0L)
                    val samples = decodeLatencySamples.getAndSet(0)
                    val avgDecodeMs = if (samples > 0) (sumUs / 1000.0) / samples else 0.0
                    val qDepth = latestQueueDepth.get()
                    client.sendVideoQosFeedback(
                        rttMs = rttMs,
                        decodeMs = avgDecodeMs,
                        decodedFps = fps.toDouble(),
                        droppedFrames = dropped,
                        queueDepth = qDepth,
                    )
                }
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
        if (hostUrl.isBlank()) {
            autofillError = "No host configured"
            return
        }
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
        if (hostUrl.isBlank()) {
            vaultItems = emptyList()
            vaultError = null
            return
        }
        scope.launch {
            isLoadingVault = true
            vaultError = null
            try {
                val items = client.listVaultItems(hostUrl)
                vaultItems = items
                items.filter { it.hasTotp }.forEach { refreshTotp(it.id) }
            } catch (e: Exception) {
                handleApiError(e)
                vaultError = if (authRequired) authErrorMessage else (e.message ?: "Unable to load vault")
            } finally {
                isLoadingVault = false
            }
        }
    }

    fun refreshTotp(itemId: String) {
        if (hostUrl.isBlank()) return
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

    fun updateVaultItem(id: String, req: UpdateVaultItemRequest, onSuccess: () -> Unit) {
        scope.launch {
            try {
                client.updateVaultItem(hostUrl, id, req)
                showToast("Updated credential")
                onSuccess()
                loadVaultItems()
            } catch (e: Exception) {
                showToast("Update failed: ${e.message}")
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

    fun notifyCopied(label: String, clearAfterSeconds: Int = 0) {
        val suffix = if (clearAfterSeconds > 0) " (auto-clears in ${clearAfterSeconds}s)" else ""
        showToast("Copied $label$suffix")
    }

    fun loadAuditEvents() {
        if (hostUrl.isBlank()) return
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
            meshJoinError = err.message ?: PebbleI18n.t("android_mesh_join_invalid_uri", "Invalid mesh invite link")
            return
        }
        scope.launch {
            isJoiningMesh = true
            pendingPairingSasCode = null
            meshJoinError = null
            try {
                val bootstrap = client.joinViaPairingUri(
                    uri = parsed.rawUri,
                    onPendingApproval = { sasCode, _ ->
                        pendingPairingSasCode = sasCode.trim().ifBlank { null }
                    },
                )
                lastBootstrap = bootstrap
                val targetHost = bootstrap.hostUrl.ifBlank { parsed.hostUrl }
                val inviterLabel = bootstrap.inviterName.ifBlank { parsed.hostname.ifBlank { hostDisplayLabel(targetHost) } }
                activeDesktopTarget = null
                activeComputerName = inviterLabel
                hostUrl = client.saveHostUrl(targetHost, name = inviterLabel)
                savedHosts = storage.getSavedHosts()
                if (bootstrap.peers.isNotEmpty()) {
                    meshPeers = bootstrap.peers
                }
                showToast("${PebbleI18n.t("android_mesh_joined", "Joined mesh ·")} $inviterLabel")
                clearAuthError()
                showPairingModal = false
                pendingPairingUri = null
                refreshMetadataOnly()
                onSuccess(bootstrap)
            } catch (e: Exception) {
                meshJoinError = e.message ?: PebbleI18n.t("android_mesh_join_failed", "QR mesh pairing failed; check network or invite expiry")
                showToast("${PebbleI18n.t("android_mesh_join_failed_prefix", "Mesh join failed:")} ${meshJoinError}")
            } finally {
                pendingPairingSasCode = null
                isJoiningMesh = false
            }
        }
    }

    fun refreshMeshPeers() {
        if (hostUrl.isBlank()) {
            meshPeers = emptyList()
            meshPeersError = null
            return
        }
        scope.launch {
            isLoadingMeshPeers = true
            meshPeersError = null
            try {
                val activeBase = hostUrl
                meshPeers = client.refreshMeshPeers(activeBase)
                clearUnauthorizedHost(activeBase)
                refreshDesktopPreviews()
            } catch (e: Exception) {
                val handled401 = handleApiError(e, failedHostUrl = hostUrl)
                // Do not blanket-wipe healthy peers offline on a single-host 401 while failover runs.
                if (!handled401 && meshPeers.isNotEmpty()) {
                    meshPeers = meshPeers.map { it.copy(online = false) }
                }
                meshPeersError = if (authRequired) authErrorMessage else (e.message ?: PebbleI18n.t("android_mesh_peers_load_failed", "Unable to load paired devices"))
            } finally {
                isLoadingMeshPeers = false
            }
        }
    }

    fun refreshDesktopPreviews() {
        if (!isAppForeground) return
        val baseUrl = hostUrl
        if (baseUrl.isBlank()) {
            previewFrames.clear()
            previewStatus.clear()
            return
        }
        val primaryOnline = hostError == null && (streamStatus == StreamStatus.Connected || hostInfo != null)
        val meshList = syncedMeshComputers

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
        val staleStatusKeys = previewStatus.keys.filterNot { it in validOnlineKeys }
        staleStatusKeys.forEach { previewStatus.remove(it) }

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
        if (!isAppForeground) return
        when (val result = client.fetchDesktopFrameResult(baseUrl = baseUrl, target = target, quality = 65)) {
            is DesktopFrameFetchResult.Bytes -> {
                val imageBitmap = withContext(Dispatchers.Default) {
                    runCatching {
                        BitmapFactory.decodeByteArray(result.data, 0, result.data.size)?.asImageBitmap()
                    }.getOrNull()
                } ?: return
                withContext(Dispatchers.Main) {
                    if (hostUrl == baseUrl && isAppForeground) {
                        previewFrames[cacheKey] = imageBitmap
                        previewStatus.remove(cacheKey)
                    }
                }
            }
            DesktopFrameFetchResult.DisplayAsleep -> {
                withContext(Dispatchers.Main) {
                    if (hostUrl == baseUrl) {
                        previewFrames.remove(cacheKey)
                        previewStatus[cacheKey] = PreviewDisplayState.ASLEEP
                    }
                }
            }
            DesktopFrameFetchResult.ScreenLocked -> {
                withContext(Dispatchers.Main) {
                    if (hostUrl == baseUrl) {
                        previewFrames.remove(cacheKey)
                        previewStatus[cacheKey] = PreviewDisplayState.LOCKED
                    }
                }
            }
            DesktopFrameFetchResult.Error -> Unit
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
            selectDesktopTarget(target = null, name = peer.displayName)
            onOpenDesktop()
            return
        }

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
                clearUnauthorizedHost(targetUrl)
                activeDesktopTarget = null
                activeComputerName = peer.displayName
                val shouldOverrideControlPlane = ControlPlaneFailover.shouldOverrideControlPlane(
                    currentControlPlaneUrl = hostUrl,
                    tappedTargetUrl = targetUrl,
                )
                if (shouldOverrideControlPlane) {
                    activeStreamHostUrl = null
                    previewFrames.clear()
                    previewStatus.clear()
                    hostUrl = client.saveHostUrl(targetUrl, name = peer.displayName)
                    savedHosts = storage.getSavedHosts()
                    hostInfo = info
                    refreshMetadataOnly()
                } else {
                    // Keep control plane anchored on `hostUrl`; stream directly from standalone `targetUrl`.
                    activeStreamHostUrl = targetUrl
                    savedHosts = storage.upsertHost(
                        SavedHost(
                            id = UUID.randomUUID().toString(),
                            name = cleanDeviceLabel(peer.displayName),
                            url = targetUrl,
                            addedAt = System.currentTimeMillis(),
                        ),
                    )
                }
                peerSwitchStatusMessage = null
                onOpenDesktop()
            } catch (err: Exception) {
                val is401 = (err is RemoteApiException && err.statusCode == 401) || isHttp401ErrorMessage(err.message)
                if (is401) {
                    handleApiError(err, failedHostUrl = targetUrl)
                    peerSwitchStatusMessage = PebbleI18n.t(
                        "hosts_peer_session_expired",
                        "{name} session expired. Re-pair to reconnect.",
                    ).replace("{name}", peer.displayName)
                } else {
                    val shortAddr = targetUrl.removePrefix("https://").removePrefix("http://").substringBefore("/")
                    peerSwitchStatusMessage = "${peer.displayName} ($shortAddr) isn't reachable on :7890 yet — make sure pebble-remote-desktop is running on that computer."
                }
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
                    showToast("${PebbleI18n.t("android_mesh_peer_removed", "Removed device ·")} ${removed?.displayName ?: id}")
                    refreshMeshPeers()
                } else {
                    showToast(PebbleI18n.t("android_mesh_peer_remove_failed", "Failed to remove device"))
                }
            } catch (e: Exception) {
                showToast("${PebbleI18n.t("android_mesh_peer_remove_failed_prefix", "Remove failed:")} ${e.message}")
            } finally {
                revokingPeerIds = revokingPeerIds - id
            }
        }
    }

    fun leaveNetwork() {
        if (isLeavingNetwork) return
        scope.launch {
            isLeavingNetwork = true
            try {
                val activeUrl = hostUrl.trim()
                if (activeUrl.isNotBlank()) {
                    runCatching { client.leaveMeshNetwork(activeUrl) }
                }
                exitDesktopSession()
                storage.clearNetworkCredentials()
                hostUrl = ""
                savedHosts = emptyList()
                hostInfo = null
                displays = emptyList()
                meshPeers = emptyList()
                vaultItems = emptyList()
                auditEvents = emptyList()
                previewFrames.clear()
                previewStatus.clear()
                activeDesktopTarget = null
                activeComputerName = null
                hostError = null
                meshPeersError = null
                peerSwitchStatusMessage = null
                clearAuthError()
                showToast("Left network")
            } finally {
                isLeavingNetwork = false
            }
        }
    }

    // --- Direct Interactive Terminal Workspace State (Zero Video Overhead) ---

    var terminalTargets by mutableStateOf<List<TerminalTarget>>(emptyList())
        private set
    var terminalSessions by mutableStateOf<List<TerminalSessionInfo>>(emptyList())
        private set
    var activeTerminalId by mutableStateOf<String?>(null)
        private set
    var selectedTerminalTargetId by mutableStateOf("local")
        private set
    var isCreatingTerminal by mutableStateOf(false)
        private set
    var terminalError by mutableStateOf<String?>(null)
        private set

    fun selectTerminalTarget(targetId: String) {
        selectedTerminalTargetId = targetId.trim().ifEmpty { "local" }
    }

    fun selectTerminalTab(termId: String) {
        activeTerminalId = termId
    }

    fun clearTerminalError() {
        terminalError = null
    }

    fun refreshTerminalTargetsAndSessions() {
        val activeUrl = hostUrl.trim()
        if (activeUrl.isBlank()) return
        scope.launch {
            try {
                val targetsDeferred = async { client.fetchTerminalTargets(activeUrl) }
                val sessionsDeferred = async { client.listTerminals(activeUrl) }
                val nextTargets = targetsDeferred.await()
                val nextSessions = sessionsDeferred.await()
                terminalTargets = nextTargets
                if (nextTargets.none { it.id == selectedTerminalTargetId }) {
                    selectedTerminalTargetId = nextTargets.firstOrNull()?.id ?: "local"
                }
                terminalSessions = nextSessions
                if (activeTerminalId == null || nextSessions.none { it.id == activeTerminalId }) {
                    activeTerminalId = nextSessions.firstOrNull()?.id
                }
                terminalError = null
            } catch (e: Exception) {
                terminalError = e.message ?: "Failed to load terminals"
            }
        }
    }

    fun openNewTerminal(
        targetOverride: String? = null,
        targetNameOverride: String? = null,
    ) {
        val activeUrl = hostUrl.trim()
        if (activeUrl.isBlank() || isCreatingTerminal) return
        val targetId = (targetOverride ?: selectedTerminalTargetId).trim().ifEmpty { "local" }
        val matched = terminalTargets.firstOrNull { it.id == targetId }
        val targetName = targetNameOverride?.trim().takeIf { !it.isNullOrEmpty() } ?: matched?.name ?: targetId
        scope.launch {
            isCreatingTerminal = true
            terminalError = null
            try {
                val created = client.createTerminal(
                    target = targetId,
                    targetName = targetName,
                    cols = 120,
                    rows = 36,
                    rawBaseUrl = activeUrl,
                )
                if (terminalSessions.none { it.id == created.id }) {
                    terminalSessions = terminalSessions + created
                }
                activeTerminalId = created.id
                selectedTerminalTargetId = targetId
            } catch (e: Exception) {
                terminalError = e.message ?: "Failed to open terminal"
            } finally {
                isCreatingTerminal = false
            }
        }
    }

    fun closeTerminalTab(termId: String) {
        val remaining = terminalSessions.filterNot { it.id == termId }
        terminalSessions = remaining
        if (activeTerminalId == termId) {
            activeTerminalId = remaining.lastOrNull()?.id
        }
        val activeUrl = hostUrl.trim()
        if (activeUrl.isNotBlank()) {
            scope.launch {
                runCatching { client.deleteTerminal(termId, activeUrl) }
            }
        }
    }

    fun updateGuestSession(next: GuestSession?) {
        guestSession = next
    }

    fun setGuestViewerActive(active: Boolean) {
        isGuestViewerSession = active
    }

    fun refreshGuestSession() {
        val activeUrl = hostUrl.trim()
        if (activeUrl.isBlank()) return
        scope.launch {
            runCatching { client.getGuestSession(activeUrl) }
                .onSuccess { resp -> guestSession = resp.toDomainSession() }
        }
    }
}
