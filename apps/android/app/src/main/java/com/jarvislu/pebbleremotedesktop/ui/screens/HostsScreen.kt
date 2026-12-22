package com.jarvislu.pebbleremotedesktop.ui.screens

import android.content.ClipboardManager
import android.content.Context
import com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.ContentScale
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlin.math.abs
import kotlin.random.Random
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.jarvislu.pebbleremotedesktop.data.DiscoveredLanHost
import com.jarvislu.pebbleremotedesktop.data.MeshPeer
import com.jarvislu.pebbleremotedesktop.data.ParsedPairingUri
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.data.StreamStatus
import com.jarvislu.pebbleremotedesktop.data.cleanDeviceLabel
import com.jarvislu.pebbleremotedesktop.data.formatOsBadge
import com.jarvislu.pebbleremotedesktop.data.normalizeMeshHostUrl
import com.jarvislu.pebbleremotedesktop.ui.components.GuestAssistSheet
import com.jarvislu.pebbleremotedesktop.ui.components.GuestSecurityBar
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleMascot
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleMascotMood
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalPalette
import com.jarvislu.pebbleremotedesktop.ui.theme.MonoFont
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleDimens
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcon
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcons

private data class StagePebbleActor(
    val id: Int,
    val seed: String,
    val sizeDp: Float,
    val cardId: String,
    val xFraction: Float,
    val jumpArcDp: Float,
    val jumping: Boolean,
    val visible: Boolean,
)

@Composable
fun HostsScreen(
    state: RemoteAppState,
    onOpenDesktop: () -> Unit,
    onOpenTerminal: (String, String) -> Unit = { _, _ -> },
    onOpenSettings: () -> Unit = {},
) {
    val p = LocalPalette.current
    var showAddSheet by remember { mutableStateOf(false) }

    val syncedMeshComputers = state.syncedMeshComputers
    val syncedMeshUrls = remember(syncedMeshComputers) {
        syncedMeshComputers.mapNotNull { it.normalizedHostUrl.lowercase().ifBlank { null } }.toSet()
    }
    val secondarySavedHosts = remember(state.savedHosts, state.hostUrl, syncedMeshUrls) {
        val activeNorm = normalizeMeshHostUrl(state.hostUrl).lowercase()
        state.savedHosts.filterNot { host ->
            val hNorm = normalizeMeshHostUrl(host.url).lowercase()
            hNorm == activeNorm || hNorm in syncedMeshUrls
        }
    }
    // Periodically refresh live JPEG thumbnails for online Mesh computers
    LaunchedEffect(state.hostUrl, state.streamStatus, syncedMeshComputers) {
        while (isActive) {
            state.refreshDesktopPreviews()
            delay(5000L)
        }
    }

    val primaryPreview = state.previewFrames["primary"]
    val offlineCardIds = remember(
        state.hostUrl,
        state.streamStatus,
        primaryPreview,
        syncedMeshComputers,
        secondarySavedHosts,
        state.previewFrames.keys.toSet(),
    ) {
        buildList {
            if (state.hostUrl.isNotBlank() && primaryPreview == null && state.streamStatus != StreamStatus.Connected) {
                add("primary")
            }
            syncedMeshComputers.forEach { peer ->
                val cardId = "mesh-${peer.canonicalId.ifBlank { peer.normalizedHostUrl }}"
                if (!peer.online || state.previewFrames[cardId] == null) {
                    add(cardId)
                }
            }
            secondarySavedHosts.forEach { add("saved-${it.id}") }
        }
    }

    var stageActors by remember { mutableStateOf<List<StagePebbleActor>>(emptyList()) }

    LaunchedEffect(offlineCardIds) {
        if (offlineCardIds.isEmpty()) {
            stageActors = emptyList()
            return@LaunchedEffect
        }
        val actorSizes = if (offlineCardIds.size == 1) {
            listOf(48f, 54f)
        } else {
            listOf(48f, 52f, 56f)
        }
        val initialSlots = listOf(0.16f, 0.48f, 0.76f)
        stageActors = actorSizes.mapIndexed { idx, sizeDp ->
            val card = offlineCardIds[idx % offlineCardIds.size]
            val jitter = (Random.nextFloat() - 0.5f) * 0.12f
            StagePebbleActor(
                id = idx,
                seed = "pebble-stage-v2-$idx",
                sizeDp = sizeDp,
                cardId = card,
                xFraction = (initialSlots[idx % initialSlots.size] + jitter).coerceIn(0.08f, 0.80f),
                jumpArcDp = 30f,
                jumping = false,
                visible = true,
            )
        }

        fun pickSpacedX(cardId: String, excludeId: Int, currentX: Float): Float {
            val others = stageActors.filter { it.cardId == cardId && it.id != excludeId }.map { it.xFraction }
            var bestX = Random.nextFloat() * 0.72f + 0.08f
            var bestScore = -1f
            repeat(6) {
                val candidate = Random.nextFloat() * 0.72f + 0.08f
                val distOthers = others.minOfOrNull { abs(it - candidate) } ?: 1f
                val distSelf = abs(candidate - currentX)
                val score = distOthers * 1.4f + distSelf
                if (score > bestScore) {
                    bestScore = score
                    bestX = candidate
                }
            }
            return bestX
        }

        fun updateActor(actorId: Int, transform: (StagePebbleActor) -> StagePebbleActor) {
            stageActors = stageActors.map { if (it.id == actorId) transform(it) else it }
        }

        for (actorId in actorSizes.indices) {
            launch {
                // Stagger startup so the 2–3 Pebbles never hop in lockstep
                delay(Random.nextLong(280L, 1500L))
                while (isActive) {
                    delay(Random.nextLong(1400L, 3600L))
                    val current = stageActors.firstOrNull { it.id == actorId } ?: continue
                    val arcHeight = Random.nextFloat() * 22f + 24f // 24dp..46dp randomized arc
                    val shouldSwitchCard = offlineCardIds.size > 1 && Random.nextFloat() < 0.36f
                    if (shouldSwitchCard) {
                        updateActor(actorId) {
                            it.copy(jumping = true, jumpArcDp = arcHeight, visible = false)
                        }
                        delay(Random.nextLong(220L, 300L))
                        val nextCard = offlineCardIds.filter { it != current.cardId }.randomOrNull()
                            ?: offlineCardIds.first()
                        val landingX = pickSpacedX(nextCard, actorId, current.xFraction)
                        updateActor(actorId) {
                            it.copy(
                                cardId = nextCard,
                                xFraction = landingX,
                                jumpArcDp = arcHeight,
                                visible = true,
                            )
                        }
                        delay(Random.nextLong(220L, 300L))
                        updateActor(actorId) { it.copy(jumping = false) }
                    } else {
                        val nextX = pickSpacedX(current.cardId, actorId, current.xFraction)
                        val midX = (current.xFraction + nextX) / 2f
                        updateActor(actorId) {
                            it.copy(jumping = true, jumpArcDp = arcHeight, xFraction = midX)
                        }
                        delay(Random.nextLong(180L, 260L))
                        updateActor(actorId) {
                            it.copy(xFraction = nextX, jumping = false)
                        }
                    }
                }
            }
        }
    }

    val isEmptyOnboarding = state.savedHosts.isEmpty() && state.hostUrl.isBlank()

    if (isEmptyOnboarding) {
        EmptyOnboardingHero(
            state = state,
            onOpenPair = { state.openPairingModal() },
            onOpenManualHost = { showAddSheet = true },
        )
    } else {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .background(p.page)
                .statusBarsPadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            // L1 Top Bar: Mascot + Computers title + Add (+)
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    PebbleMascot(
                        mood = state.mascotMood,
                        size = 34.dp,
                        interactive = true,
                        showStatusDot = true,
                    )
                    Text(
                        text = "Computers",
                        color = p.text,
                        fontSize = 24.sp,
                        fontWeight = FontWeight.Bold,
                        letterSpacing = (-0.3).sp,
                    )
                }

                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .clip(PebbleDimens.pillShape)
                            .background(if (state.guestSession?.state?.isLiveSession == true) p.sage else p.s1)
                            .border(
                                0.75.dp,
                                if (state.guestSession?.state?.isLiveSession == true) p.brand.copy(alpha = 0.5f) else p.s2,
                                PebbleDimens.pillShape,
                            )
                            .clickable {
                                state.refreshGuestSession()
                                state.showGuestAssistSheet = true
                            }
                            .padding(horizontal = 12.dp, vertical = 8.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = PebbleI18n.t("guest_title", "Temporary Assistance"),
                            color = if (state.guestSession?.state?.isLiveSession == true) p.sageInk else p.text,
                            fontSize = 12.sp,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                        )
                    }
                    Box(
                        modifier = Modifier
                            .size(48.dp)
                            .clip(CircleShape)
                            .clickable { showAddSheet = true },
                        contentAlignment = Alignment.Center,
                    ) {
                        Box(
                            modifier = Modifier
                                .size(38.dp)
                                .clip(CircleShape)
                                .background(p.s1)
                                .border(0.75.dp, p.s2, CircleShape),
                            contentAlignment = Alignment.Center,
                        ) {
                            PebbleIcon(
                                iconRes = PebbleIcons.Add,
                                contentDescription = "Add Computer",
                                tint = p.text,
                                size = 20.dp,
                            )
                        }
                    }
                }
            }

            GuestSecurityBar(
                session = state.guestSession,
                client = state.client,
                hostUrl = state.hostUrl,
                onSessionChange = { state.updateGuestSession(it) },
            )

            // Clear 401 Re-pair Banner (preserves saved hosts list while guiding user to re-pair)
            if (state.authRequired) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(PebbleDimens.cardShape)
                        .background(p.amberBg)
                        .border(0.75.dp, p.busy.copy(alpha = 0.55f), PebbleDimens.cardShape)
                        .padding(14.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Row(
                        verticalAlignment = Alignment.Top,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.Warning,
                            contentDescription = null,
                            tint = p.busyInk,
                            size = 20.dp,
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(3.dp),
                        ) {
                            Text(
                                text = "Pairing Expired (401)",
                                color = p.busyInk,
                                fontSize = 14.sp,
                                fontWeight = FontWeight.Bold,
                            )
                            Text(
                                text = state.authErrorMessage
                                    ?: "Session expired or device access was revoked. Your saved computers are kept — please scan the QR code on your computer to pair again.",
                                color = p.busyInk.copy(alpha = 0.9f),
                                fontSize = 12.sp,
                                lineHeight = 17.sp,
                            )
                        }
                    }
                    Button(
                        onClick = { state.openPairingModal() },
                        colors = ButtonDefaults.buttonColors(
                            containerColor = p.brand,
                            contentColor = p.eye,
                        ),
                        shape = PebbleDimens.pillShape,
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        PebbleIcon(PebbleIcons.QrCodeScanner, contentDescription = null, tint = p.eye, size = 16.dp)
                        Spacer(Modifier.width(8.dp))
                        Text("Re-pair via QR Code", fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                    }
                }
            }

            // Cross-version compatibility feedback banner (non-blocking)
            val compatInfo = state.hostInfo
            if (compatInfo != null && compatInfo.isLegacyOrProtocolDegraded) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(PebbleDimens.cardShape)
                        .background(p.amberBg)
                        .border(0.75.dp, p.busy.copy(alpha = 0.55f), PebbleDimens.cardShape)
                        .padding(12.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    val titleText = PebbleI18n.t("compat_banner_title", "Compatibility Mode")
                    Text(
                        text = if (compatInfo.version.isNotBlank()) {
                            "$titleText (v${compatInfo.version} · proto ${maxOf(compatInfo.protocolVersion, 1)})"
                        } else {
                            titleText
                        },
                        color = p.busyInk,
                        fontSize = 13.sp,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Text(
                        text = if (compatInfo.protocolVersion > 0) {
                            PebbleI18n.t("compat_banner_version_diff", "Host version or protocol differs from this app. Paired normally; update the older side for full features.")
                        } else {
                            PebbleI18n.t("compat_banner_legacy_host", "Connected to an older host. Some newer features may be unavailable until the host is updated.")
                        },
                        color = p.busyInk.copy(alpha = 0.9f),
                        fontSize = 12.sp,
                        lineHeight = 17.sp,
                    )
                }
            }

            // Primary 16:9 Screen Tile for Active Host
            if (state.hostUrl.isNotBlank()) {
                val selfPeer = state.meshPeers.firstOrNull { it.isSelf }
                val primaryName = cleanDeviceLabel(
                    state.hostInfo?.hostname?.takeIf { it.isNotBlank() }
                        ?: selfPeer?.displayName?.takeIf { it.isNotBlank() }
                        ?: hostShortLabel(state.hostUrl),
                )
                val primaryOs = formatOsBadge(
                    state.hostInfo?.os?.takeIf { it.isNotBlank() }
                        ?: selfPeer?.os.orEmpty(),
                )
                val primaryStatusLabel = when {
                    state.authRequired -> "Re-pair Needed"
                    state.streamStatus == StreamStatus.Connected -> "Online"
                    state.streamStatus == StreamStatus.Connecting -> "Connecting"
                    state.streamStatus == StreamStatus.PermissionDenied -> "Permission Needed"
                    state.streamStatus == StreamStatus.Error -> "Offline"
                    else -> if (state.hostInfo != null && state.hostError == null) "Online" else "Offline"
                }
                val primaryDotColor = when {
                    state.authRequired -> p.busy
                    state.streamStatus == StreamStatus.Connected -> p.brand
                    state.streamStatus == StreamStatus.Connecting -> p.busy
                    state.streamStatus == StreamStatus.PermissionDenied -> p.busy
                    state.streamStatus == StreamStatus.Error -> p.danger
                    else -> if (state.hostInfo != null && state.hostError == null) p.brand else p.mute
                }
                ScreenTileCard(
                    name = primaryName,
                    osLabel = primaryOs,
                    statusLabel = primaryStatusLabel,
                    dotColor = primaryDotColor,
                    previewBitmap = primaryPreview,
                    stageActors = stageActors.filter { it.cardId == "primary" },
                    isLoading = state.streamStatus == StreamStatus.Connecting,
                    onClick = {
                        state.clearPeerSwitchStatus()
                        state.selectDesktopTarget(target = null, name = primaryName)
                        onOpenDesktop()
                    },
                    onOpenTerminal = if (state.hostInfo != null && state.hostError == null) {
                        { onOpenTerminal("local", primaryName) }
                    } else null,
                )
            }

            val switchNotice = state.peerSwitchStatusMessage
            if (!switchNotice.isNullOrBlank()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(PebbleDimens.rowShape)
                        .background(p.amberBg)
                        .border(0.75.dp, p.busy.copy(alpha = 0.45f), PebbleDimens.rowShape)
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Warning,
                        contentDescription = null,
                        tint = p.busyInk,
                        size = 16.dp,
                    )
                    Text(
                        text = switchNotice,
                        color = p.busyInk,
                        fontSize = 12.sp,
                        lineHeight = 16.sp,
                        modifier = Modifier.weight(1f),
                    )
                    Box(
                        modifier = Modifier
                            .size(48.dp)
                            .clip(CircleShape)
                            .clickable { state.clearPeerSwitchStatus() },
                        contentAlignment = Alignment.Center,
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.Close,
                            contentDescription = "Dismiss",
                            tint = p.busyInk,
                            size = 16.dp,
                        )
                    }
                }
            }

            // Synced Pebble Mesh Computers as Clean 16:9 Screen Tiles
            if (syncedMeshComputers.isNotEmpty()) {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text(
                        text = "Pebble Mesh",
                        color = p.mute,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.padding(start = 4.dp),
                    )
                    syncedMeshComputers.forEach { peer ->
                        val peerKey = peer.canonicalId.ifBlank { peer.normalizedHostUrl }
                        val cardId = "mesh-$peerKey"
                        val isConnecting = state.connectingPeerId == peerKey
                        val dotColor = when {
                            isConnecting -> p.busy
                            peer.online -> p.brand
                            else -> p.mute
                        }
                        val statusLabel = when {
                            isConnecting -> "Connecting"
                            peer.online -> "Online"
                            else -> "Offline"
                        }
                        ScreenTileCard(
                            name = peer.displayName,
                            osLabel = peer.osBadge,
                            statusLabel = statusLabel,
                            dotColor = dotColor,
                            previewBitmap = if (peer.online) state.previewFrames[cardId] else null,
                            stageActors = stageActors.filter { it.cardId == cardId },
                            isLoading = isConnecting,
                            onClick = {
                                state.connectToMeshPeer(peer, onOpenDesktop = onOpenDesktop)
                            },
                            onOpenTerminal = if (peer.online) {
                                {
                                    val target = peer.desktopTarget?.trim().takeIf { !it.isNullOrEmpty() } ?: peer.peerId
                                    onOpenTerminal(target, peer.displayName)
                                }
                            } else null,
                        )
                    }
                }
            }

            // Additional Saved Hosts as Clean 16:9 Screen Tiles
            if (secondarySavedHosts.isNotEmpty()) {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text(
                        text = "Saved Computers",
                        color = p.mute,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.padding(start = 4.dp),
                    )
                    secondarySavedHosts.forEach { saved ->
                        val cardId = "saved-${saved.id}"
                        ScreenTileCard(
                            name = cleanDeviceLabel(saved.name),
                            osLabel = "",
                            statusLabel = "Saved",
                            dotColor = p.mute,
                            previewBitmap = null,
                            stageActors = stageActors.filter { it.cardId == cardId },
                            onClick = {
                                state.selectSavedHost(saved)
                                onOpenDesktop()
                            },
                        )
                    }
                }
            }

            Spacer(Modifier.height(12.dp))
        }
    }

    if (showAddSheet) {
        AddComputerModal(
            state = state,
            onDismiss = { showAddSheet = false },
            onOpenQrPair = {
                showAddSheet = false
                state.openPairingModal()
            },
            onConnect = {
                showAddSheet = false
                onOpenDesktop()
            },
        )
    }

    if (state.showPairingModal) {
        MeshPairingModal(
            state = state,
            onDismiss = { state.closePairingModal() },
            onPaired = { onOpenDesktop() },
        )
    }

    if (state.showGuestAssistSheet) {
        GuestAssistSheet(
            client = state.client,
            hostUrl = state.hostUrl,
            session = state.guestSession,
            onDismiss = { state.showGuestAssistSheet = false },
            onSessionChange = { state.updateGuestSession(it) },
            onJoined = {
                state.setGuestViewerActive(true)
                onOpenDesktop()
            },
        )
    }
}

/**
 * Pebble-aligned centered Hero onboarding page shown when no hosts are saved yet.
 * Automatically starts LAN NsdManager discovery and surfaces nearby computers as one-tap cards.
 */
@Composable
private fun EmptyOnboardingHero(
    state: RemoteAppState,
    onOpenPair: () -> Unit,
    onOpenManualHost: () -> Unit,
) {
    val p = LocalPalette.current
    val discoveredHosts by state.lanDiscovery.discoveredHosts.collectAsState()
    val isScanning by state.lanDiscovery.isScanning.collectAsState()
    val lanError by state.lanDiscovery.error.collectAsState()

    DisposableEffect(Unit) {
        state.lanDiscovery.startScan()
        onDispose { state.lanDiscovery.stopScan() }
    }

    BoxWithConstraints(
        modifier = Modifier
            .fillMaxSize()
            .background(p.page)
            .statusBarsPadding(),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = maxHeight)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 24.dp, vertical = 28.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
        ) {
            PebbleMascot(
                mood = PebbleMascotMood.Idle,
                size = 84.dp,
                interactive = true,
            )

            Spacer(Modifier.height(18.dp))

            Text(
                text = "Pebble Remote Desktop",
                color = p.text,
                fontSize = 24.sp,
                fontWeight = FontWeight.Bold,
                letterSpacing = (-0.4).sp,
                textAlign = TextAlign.Center,
            )

            Spacer(Modifier.height(8.dp))

            Text(
                text = "Low-latency remote desktop and zero-clipboard Vault for your computers.",
                color = p.text2,
                fontSize = 14.sp,
                lineHeight = 20.sp,
                textAlign = TextAlign.Center,
                modifier = Modifier.padding(horizontal = 8.dp),
            )

            Spacer(Modifier.height(24.dp))

            // Auto-discovered nearby LAN computers card
            NearbyLanHostsCard(
                hosts = discoveredHosts,
                isScanning = isScanning,
                error = lanError,
                onRescan = { state.lanDiscovery.rescan() },
                onConnectHost = { host ->
                    state.connectToDiscoveredLanHost(host)
                },
            )

            Spacer(Modifier.height(20.dp))

            // Primary CTA: Scan / Paste Pairing Link
            Button(
                onClick = onOpenPair,
                colors = ButtonDefaults.buttonColors(
                    containerColor = p.brand,
                    contentColor = p.eye,
                ),
                shape = PebbleDimens.pillShape,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(52.dp),
            ) {
                PebbleIcon(PebbleIcons.QrCodeScanner, contentDescription = null, tint = p.eye, size = 19.dp)
                Spacer(Modifier.width(8.dp))
                Text(
                    text = "Scan or Paste Pairing Link",
                    fontSize = 15.sp,
                    fontWeight = FontWeight.SemiBold,
                )
            }

            Spacer(Modifier.height(10.dp))

            // Secondary CTA: Manual Host Address
            OutlinedButton(
                onClick = onOpenManualHost,
                shape = PebbleDimens.pillShape,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(48.dp),
            ) {
                Text(
                    text = "Enter Address Manually",
                    color = p.text,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.Medium,
                )
            }
        }
    }
}

@Composable
private fun NearbyLanHostsCard(
    hosts: List<DiscoveredLanHost>,
    isScanning: Boolean,
    error: String?,
    onRescan: () -> Unit,
    onConnectHost: (DiscoveredLanHost) -> Unit,
) {
    val p = LocalPalette.current
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(PebbleDimens.cardShape)
            .background(p.card)
            .border(0.75.dp, p.s2, PebbleDimens.cardShape)
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                PebbleIcon(
                    iconRes = PebbleIcons.Search,
                    contentDescription = null,
                    tint = p.brand,
                    size = 16.dp,
                )
                Text(
                    text = "Nearby on LAN",
                    color = p.text,
                    fontSize = 13.sp,
                    fontWeight = FontWeight.SemiBold,
                )
            }
            if (isScanning) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(12.dp),
                        strokeWidth = 1.75.dp,
                        color = p.brand,
                    )
                    Text(
                        text = "Scanning…",
                        color = p.mute,
                        fontSize = 11.sp,
                    )
                }
            } else {
                Text(
                    text = "Rescan",
                    color = p.brand,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier
                        .clip(PebbleDimens.pillShape)
                        .clickable(onClick = onRescan)
                        .padding(horizontal = 6.dp, vertical = 2.dp),
                )
            }
        }

        if (hosts.isEmpty()) {
            Text(
                text = when {
                    !error.isNullOrBlank() -> error
                    isScanning -> "Looking for Pebble computers on your local Wi-Fi network…"
                    else -> "No nearby computers detected yet. Make sure Pebble is running on the same Wi-Fi."
                },
                color = p.mute,
                fontSize = 12.sp,
                lineHeight = 17.sp,
            )
        } else {
            hosts.forEachIndexed { idx, found ->
                if (idx > 0) {
                    HorizontalDivider(color = p.s2.copy(alpha = 0.7f), thickness = 0.75.dp)
                }
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(PebbleDimens.rowShape)
                        .background(p.s1)
                        .clickable { onConnectHost(found) }
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(34.dp)
                            .clip(RoundedCornerShape(10.dp))
                            .background(p.sage),
                        contentAlignment = Alignment.Center,
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.Computer,
                            contentDescription = null,
                            tint = p.sageInk,
                            size = 18.dp,
                        )
                    }
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.Center,
                    ) {
                        Text(
                            text = found.displayName,
                            color = p.text,
                            fontSize = 14.sp,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    Box(
                        modifier = Modifier
                            .clip(PebbleDimens.pillShape)
                            .background(p.brand)
                            .padding(horizontal = 12.dp, vertical = 6.dp),
                    ) {
                        Text(
                            text = "Connect",
                            color = p.eye,
                            fontSize = 12.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                }
            }
        }
    }
}

/**
 * Clean 16:9 full-bleed screen tile modeled on Pebble's StageDesktopGridView:
 * displays a live JPEG desktop preview when online, or a playful multi-Pebble
 * hopping stage when disconnected, with a clean bottom-left device/OS/status pill.
 */
@Composable
private fun ScreenTileCard(
    name: String,
    osLabel: String,
    statusLabel: String,
    dotColor: Color,
    previewBitmap: ImageBitmap?,
    stageActors: List<StagePebbleActor>,
    isLoading: Boolean = false,
    onClick: () -> Unit,
    onOpenTerminal: (() -> Unit)? = null,
) {
    val p = LocalPalette.current
    val shape = RoundedCornerShape(16.dp)

    BoxWithConstraints(
        modifier = Modifier
            .fillMaxWidth()
            .aspectRatio(16f / 9f)
            .clip(shape)
            .background(
                Brush.verticalGradient(
                    colors = listOf(Color(0xFF151514), Color(0xFF0F0F0E)),
                ),
            )
            .border(
                width = 0.75.dp,
                color = Color.White.copy(alpha = 0.08f),
                shape = shape,
            )
            .clickable(onClick = onClick),
    ) {
        if (previewBitmap != null) {
            Image(
                bitmap = previewBitmap,
                contentDescription = "$name desktop preview",
                contentScale = ContentScale.Crop,
                modifier = Modifier.fillMaxSize(),
            )
        } else {
            // Subtle warm stage floor line for offline / waiting cards
            Box(
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .padding(bottom = 48.dp)
                    .fillMaxWidth()
                    .height(1.dp)
                    .background(Color.White.copy(alpha = 0.045f)),
            )

            // Playful wandering Pebbles visiting this card's stage
            stageActors.forEach { actor ->
                key(actor.id) {
                    val jumpOffsetY by animateDpAsState(
                        targetValue = if (actor.jumping) (-actor.jumpArcDp).dp else 0.dp,
                        animationSpec = spring(
                            dampingRatio = Spring.DampingRatioMediumBouncy,
                            stiffness = Spring.StiffnessMediumLow,
                        ),
                        label = "pebbleJump_${actor.id}",
                    )
                    val animatedX by animateFloatAsState(
                        targetValue = actor.xFraction,
                        animationSpec = spring(
                            dampingRatio = Spring.DampingRatioNoBouncy,
                            stiffness = Spring.StiffnessLow,
                        ),
                        label = "pebbleX_${actor.id}",
                    )
                    val actorAlpha by animateFloatAsState(
                        targetValue = if (actor.visible) 1f else 0f,
                        label = "pebbleAlpha_${actor.id}",
                    )
                    if (actorAlpha > 0.01f) {
                        val travelWidth = (maxWidth - actor.sizeDp.dp - 20.dp).coerceAtLeast(0.dp)
                        val xPos = travelWidth * animatedX + 10.dp
                        Box(
                            modifier = Modifier
                                .align(Alignment.BottomStart)
                                .offset(x = xPos, y = (-42).dp + jumpOffsetY)
                                .alpha(actorAlpha)
                                .graphicsLayer {
                                    scaleX = if (actor.jumping) 0.90f else 1.04f
                                    scaleY = if (actor.jumping) 1.11f else 0.96f
                                },
                        ) {
                            PebbleMascot(
                                mood = PebbleMascotMood.Idle,
                                size = actor.sizeDp.dp,
                                seed = actor.seed,
                                interactive = false,
                                showStatusDot = false,
                            )
                        }
                    }
                }
            }
        }

        if (onOpenTerminal != null) {
            Row(
                modifier = Modifier
                    .align(Alignment.TopEnd)
                    .padding(10.dp)
                    .clip(PebbleDimens.pillShape)
                    .background(Color(0xFF1C1C1E).copy(alpha = 0.84f))
                    .border(0.5.dp, Color.White.copy(alpha = 0.16f), PebbleDimens.pillShape)
                    .clickable(onClick = onOpenTerminal)
                    .padding(horizontal = 10.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(5.dp),
            ) {
                PebbleIcon(
                    iconRes = PebbleIcons.Terminal,
                    contentDescription = "Terminal",
                    tint = Color(0xFFF3F1EE),
                    size = 14.dp,
                )
                Text(
                    text = "Terminal",
                    color = Color(0xFFF3F1EE),
                    style = androidx.compose.material3.MaterialTheme.typography.labelSmall,
                )
            }
        }

        // Subtle bottom scrim for name pill legibility
        Box(
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .fillMaxWidth()
                .height(62.dp)
                .background(
                    Brush.verticalGradient(
                        colors = listOf(Color.Transparent, Color.Black.copy(alpha = 0.62f)),
                    ),
                ),
        )

        // Single frosted bottom-left pill: status dot + clean device name + OS badge + status
        Row(
            modifier = Modifier
                .align(Alignment.BottomStart)
                .padding(12.dp)
                .clip(PebbleDimens.pillShape)
                .background(Color(0xFF1C1C1E).copy(alpha = 0.84f))
                .border(0.5.dp, Color.White.copy(alpha = 0.12f), PebbleDimens.pillShape)
                .padding(horizontal = 11.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(7.dp),
        ) {
            if (isLoading) {
                CircularProgressIndicator(
                    color = dotColor,
                    strokeWidth = 1.5.dp,
                    modifier = Modifier.size(10.dp),
                )
            } else {
                Box(
                    modifier = Modifier
                        .size(7.dp)
                        .clip(CircleShape)
                        .background(dotColor),
                )
            }
            Text(
                text = name,
                color = p.text,
                fontSize = 13.sp,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (osLabel.isNotBlank()) {
                Box(
                    modifier = Modifier
                        .clip(PebbleDimens.pillShape)
                        .background(Color.White.copy(alpha = 0.10f))
                        .padding(horizontal = 6.dp, vertical = 1.dp),
                ) {
                    Text(
                        text = osLabel,
                        color = p.text2,
                        fontSize = 10.sp,
                        fontWeight = FontWeight.Medium,
                        maxLines = 1,
                    )
                }
            }
            if (statusLabel.isNotBlank()) {
                Text(
                    text = statusLabel,
                    color = if (statusLabel == "Online") p.brand else p.mute,
                    fontSize = 11.sp,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                )
            }
        }
    }
}

private fun hostShortLabel(url: String): String {
    val cleaned = url.trim()
        .removePrefix("https://")
        .removePrefix("http://")
        .substringBefore("/")
    return cleaned.ifBlank { "Pebble Host" }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun AddComputerModal(
    state: RemoteAppState,
    onDismiss: () -> Unit,
    onOpenQrPair: () -> Unit,
    onConnect: () -> Unit,
) {
    val p = LocalPalette.current
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var urlInput by remember { mutableStateOf(state.hostUrl) }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = p.card,
        contentColor = p.text,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = "Add Computer",
                    style = MaterialTheme.typography.titleMedium,
                    color = p.text,
                    fontWeight = FontWeight.Bold,
                )
                IconButton(
                    onClick = onDismiss,
                    modifier = Modifier.size(48.dp),
                ) {
                    PebbleIcon(PebbleIcons.Close, contentDescription = "Close", tint = p.text2, size = 20.dp)
                }
            }

            // Primary QR Mesh Pair CTA
            Button(
                onClick = onOpenQrPair,
                colors = ButtonDefaults.buttonColors(
                    containerColor = p.brand,
                    contentColor = p.eye,
                ),
                shape = RoundedCornerShape(16.dp),
                modifier = Modifier
                    .fillMaxWidth()
                    .height(52.dp),
            ) {
                PebbleIcon(PebbleIcons.QrCodeScanner, contentDescription = PebbleI18n.t("android_pair_cta", "QR Mesh Pair"), tint = p.eye, size = 20.dp)
                Spacer(Modifier.width(8.dp))
                Text(PebbleI18n.t("android_pair_cta", "QR Mesh Pair"), style = MaterialTheme.typography.labelLarge, fontWeight = FontWeight.Bold)
            }

            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedTextField(
                    value = urlInput,
                    onValueChange = { urlInput = it },
                    label = { Text(PebbleI18n.t("android_pair_manual_endpoint", "Manual Daemon Endpoint")) },
                    singleLine = true,
                    textStyle = TextStyle(color = p.text, fontSize = 14.sp, fontFamily = MonoFont),
                    modifier = Modifier.fillMaxWidth(),
                )
                Button(
                    onClick = {
                        state.updateHostUrl(urlInput)
                        onConnect()
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = p.s2, contentColor = p.text),
                    shape = PebbleDimens.pillShape,
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text(PebbleI18n.t("android_pair_save_connect", "Save & Connect"), fontWeight = FontWeight.SemiBold)
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun MeshPairingModal(
    state: RemoteAppState,
    onDismiss: () -> Unit,
    onPaired: () -> Unit,
) {
    val p = LocalPalette.current
    val context = LocalContext.current
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var uriInput by remember { mutableStateOf("") }

    LaunchedEffect(state.pendingPairingUri) {
        val pending = state.consumePendingPairingUri()
        if (!pending.isNullOrBlank()) {
            uriInput = pending
        }
    }

    val parseResult = remember(uriInput) {
        if (uriInput.isBlank()) null else ParsedPairingUri.parse(uriInput)
    }
    val parsedUri = parseResult?.getOrNull()
    val validationError = parseResult?.exceptionOrNull()?.message

    ModalBottomSheet(
        onDismissRequest = { if (!state.isJoiningMesh) onDismiss() },
        sheetState = sheetState,
        containerColor = p.card,
        contentColor = p.text,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(36.dp)
                            .clip(RoundedCornerShape(12.dp))
                            .background(p.sage),
                        contentAlignment = Alignment.Center,
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.QrCodeScanner,
                            contentDescription = null,
                            tint = p.brand,
                            size = 20.dp,
                        )
                    }
                    Column {
                        Text(
                            text = PebbleI18n.t("android_pair_modal_title", "QR Mesh Pair"),
                            style = MaterialTheme.typography.titleMedium,
                            color = p.text,
                            fontWeight = FontWeight.Bold,
                        )
                        Text(
                            text = PebbleI18n.t("android_pair_modal_subtitle", "Pebble QR Mesh Pairing"),
                            color = p.brand,
                            fontSize = 11.sp,
                            fontFamily = MonoFont,
                        )
                    }
                }
                IconButton(
                    onClick = onDismiss,
                    enabled = !state.isJoiningMesh,
                    modifier = Modifier.size(48.dp),
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Close,
                        contentDescription = PebbleI18n.t("action_close", "Close"),
                        tint = p.text2,
                        size = 20.dp,
                    )
                }
            }

            Text(
                text = PebbleI18n.t("android_pair_modal_desc", "Scan the desktop QR code with your camera, or paste a pebble://pair invite link. Once verified, this device joins the mesh and connects automatically."),
                style = MaterialTheme.typography.bodySmall,
                color = p.text2,
            )

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                FilledTonalButton(
                    onClick = {
                        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
                        val clipText = cm?.primaryClip?.getItemAt(0)?.coerceToText(context)?.toString()?.trim().orEmpty()
                        if (clipText.isNotEmpty()) {
                            uriInput = clipText
                        } else {
                            state.showToast(PebbleI18n.t("android_pair_clipboard_empty", "Clipboard is empty"))
                        }
                    },
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.ContentPaste,
                        contentDescription = null,
                        tint = p.brand,
                        size = 16.dp,
                    )
                    Spacer(Modifier.width(6.dp))
                    Text(text = PebbleI18n.t("android_pair_paste_clipboard", "Paste from clipboard"))
                }
                if (uriInput.isNotEmpty()) {
                    TextButton(onClick = { uriInput = "" }) {
                        Text(text = PebbleI18n.t("android_pair_clear", "Clear"), color = p.mute)
                    }
                }
            }

            OutlinedTextField(
                value = uriInput,
                onValueChange = { uriInput = it },
                placeholder = {
                    Text(
                        text = "pebble://pair?host=http%3A%2F%2F...&token=...&peer=...&name=...&invite=...",
                        fontSize = 12.sp,
                        fontFamily = MonoFont,
                    )
                },
                isError = validationError != null,
                minLines = 3,
                textStyle = TextStyle(
                    color = p.text,
                    fontSize = 12.sp,
                    fontFamily = MonoFont,
                    lineHeight = 17.sp,
                ),
                modifier = Modifier.fillMaxWidth(),
            )

            if (parsedUri != null) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(PebbleDimens.rowShape)
                        .background(p.sage)
                        .border(0.75.dp, p.brand.copy(alpha = 0.6f), PebbleDimens.rowShape)
                        .padding(12.dp),
                    verticalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        PebbleIcon(
                            iconRes = PebbleIcons.CheckCircle,
                            contentDescription = null,
                            tint = p.sageInk,
                            size = 16.dp,
                        )
                        Text(
                            text = PebbleI18n.t("android_pair_valid_invite", "Valid invite link · Ready"),
                            color = p.sageInk,
                            fontSize = 12.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                    PairingDetailRow(label = PebbleI18n.t("android_pair_label_host", "Host"), value = parsedUri.hostname.ifBlank { "Pebble Host" })
                    PairingDetailRow(label = PebbleI18n.t("android_pair_label_address", "Address"), value = parsedUri.hostUrl)
                    if (parsedUri.peerId.isNotBlank()) {
                        PairingDetailRow(label = PebbleI18n.t("android_pair_label_peer", "Peer"), value = parsedUri.peerId)
                    }
                    PairingDetailRow(label = PebbleI18n.t("android_pair_label_invite", "Invite"), value = parsedUri.inviteId)
                }
            } else if (validationError != null) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(PebbleDimens.rowShape)
                        .background(p.pink)
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Warning,
                        contentDescription = null,
                        tint = p.pinkInk,
                        size = 16.dp,
                    )
                    Text(
                        text = validationError,
                        color = p.pinkInk,
                        fontSize = 12.sp,
                    )
                }
            }

            val joinErr = state.meshJoinError
            if (!joinErr.isNullOrBlank()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(PebbleDimens.rowShape)
                        .background(p.pink)
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.SyncProblem,
                        contentDescription = null,
                        tint = p.pinkInk,
                        size = 16.dp,
                    )
                    Text(
                        text = joinErr,
                        color = p.pinkInk,
                        fontSize = 12.sp,
                    )
                }
            }

            val pendingSas = state.pendingPairingSasCode
            if (state.isJoiningMesh && !pendingSas.isNullOrBlank()) {
                val formattedSas = if (pendingSas.length == 6) {
                    "${pendingSas.substring(0, 3)} ${pendingSas.substring(3)}"
                } else {
                    pendingSas
                }
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(PebbleDimens.rowShape)
                        .background(p.s1)
                        .border(1.dp, p.s2, PebbleDimens.rowShape)
                        .padding(horizontal = 16.dp, vertical = 14.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text(
                        text = PebbleI18n.t("android_pair_sas_title", "Security Code"),
                        color = p.mute,
                        fontSize = 11.sp,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Text(
                        text = formattedSas,
                        color = p.text,
                        fontSize = 26.sp,
                        fontWeight = FontWeight.Bold,
                        fontFamily = MonoFont,
                        letterSpacing = 4.sp,
                    )
                    Text(
                        text = PebbleI18n.t("android_pair_sas_hint", "Confirm the code matches on your computer, then approve with Touch ID or your system password"),
                        color = p.text2,
                        fontSize = 12.sp,
                        textAlign = TextAlign.Center,
                    )
                }
            }

            Button(
                onClick = {
                    state.joinViaPairingUri(uriInput) {
                        onPaired()
                    }
                },
                enabled = parsedUri != null && !state.isJoiningMesh,
                colors = ButtonDefaults.buttonColors(
                    containerColor = p.brand,
                    contentColor = p.eye,
                    disabledContainerColor = p.s2,
                    disabledContentColor = p.mute,
                ),
                shape = PebbleDimens.pillShape,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(48.dp),
            ) {
                if (state.isJoiningMesh) {
                    CircularProgressIndicator(
                        color = p.eye,
                        strokeWidth = 2.dp,
                        modifier = Modifier.size(18.dp),
                    )
                    Spacer(Modifier.width(8.dp))
                    Text(
                        if (!pendingSas.isNullOrBlank()) PebbleI18n.t("android_pair_waiting_approval", "Waiting for computer approval…") else PebbleI18n.t("android_pair_joining", "Joining mesh…"),
                        fontWeight = FontWeight.SemiBold,
                    )
                } else {
                    Text(PebbleI18n.t("android_pair_join_connect", "Join Mesh & Connect"), fontWeight = FontWeight.Bold)
                }
            }
        }
    }
}

@Composable
private fun PairingDetailRow(label: String, value: String) {
    val p = LocalPalette.current
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = label,
            color = p.text2.copy(alpha = 0.78f),
            fontSize = 11.sp,
        )
        Spacer(Modifier.width(12.dp))
        Text(
            text = value,
            color = p.text,
            fontSize = 11.sp,
            fontFamily = MonoFont,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
