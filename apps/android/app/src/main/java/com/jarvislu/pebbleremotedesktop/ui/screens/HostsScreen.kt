package com.jarvislu.pebbleremotedesktop.ui.screens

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
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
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
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.jarvislu.pebbleremotedesktop.data.MeshPeer
import com.jarvislu.pebbleremotedesktop.data.ParsedPairingUri
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.data.StreamStatus
import com.jarvislu.pebbleremotedesktop.data.cleanDeviceLabel
import com.jarvislu.pebbleremotedesktop.data.formatOsBadge
import com.jarvislu.pebbleremotedesktop.data.normalizeMeshHostUrl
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
) {
    val p = LocalPalette.current
    var showAddSheet by remember { mutableStateOf(false) }
    var showHostSettingsSheet by remember { mutableStateOf(false) }

    val syncedMeshComputers = state.syncedMeshComputers
    val syncedMeshUrls = remember(syncedMeshComputers) {
        syncedMeshComputers.mapNotNull { it.normalizedHostUrl.lowercase().ifBlank { null } }.toSet()
    }
    val secondaryPresets = remember(state.hostPresets, state.hostUrl, syncedMeshUrls) {
        val activeNorm = normalizeMeshHostUrl(state.hostUrl).lowercase()
        state.hostPresets.filterNot { preset ->
            val pNorm = normalizeMeshHostUrl(preset.url).lowercase()
            pNorm == activeNorm || pNorm in syncedMeshUrls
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
        state.streamStatus,
        primaryPreview,
        syncedMeshComputers,
        secondaryPresets,
        state.previewFrames.keys.toSet(),
    ) {
        buildList {
            if (primaryPreview == null && state.streamStatus != StreamStatus.Connected) {
                add("primary")
            }
            syncedMeshComputers.forEach { peer ->
                val cardId = "mesh-${peer.canonicalId.ifBlank { peer.normalizedHostUrl }}"
                if (!peer.online || state.previewFrames[cardId] == null) {
                    add(cardId)
                }
            }
            secondaryPresets.forEach { add("preset-${it.url}") }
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

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(p.page)
            .statusBarsPadding()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        // L1 Top Bar: Mascot + Computers title + Add (+) + Host Settings (⚙)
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
                        .size(38.dp)
                        .clip(CircleShape)
                        .background(p.s1)
                        .border(0.75.dp, p.s2, CircleShape)
                        .clickable { showAddSheet = true },
                    contentAlignment = Alignment.Center,
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Add,
                        contentDescription = "Add Computer",
                        tint = p.text,
                        size = 20.dp,
                    )
                }
                Box(
                    modifier = Modifier
                        .size(38.dp)
                        .clip(CircleShape)
                        .background(p.s1)
                        .border(0.75.dp, p.s2, CircleShape)
                        .clickable {
                            state.refreshMeshPeers()
                            showHostSettingsSheet = true
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Settings,
                        contentDescription = "Host & Mesh Settings",
                        tint = p.text2,
                        size = 19.dp,
                    )
                }
            }
        }

        // Primary 16:9 Screen Tile for Active Host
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
        val primaryStatusLabel = when (state.streamStatus) {
            StreamStatus.Connected -> "Online"
            StreamStatus.Connecting -> "Connecting"
            StreamStatus.PermissionDenied -> "Permission Needed"
            StreamStatus.Error -> "Offline"
            StreamStatus.Disconnected -> if (state.hostInfo != null && state.hostError == null) "Online" else "Offline"
        }
        val primaryDotColor = when (state.streamStatus) {
            StreamStatus.Connected -> p.brand
            StreamStatus.Connecting -> p.busy
            StreamStatus.PermissionDenied -> p.busy
            StreamStatus.Error -> p.danger
            StreamStatus.Disconnected -> if (state.hostInfo != null && state.hostError == null) p.brand else p.mute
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
                if (state.activeDesktopTarget != null) {
                    state.selectDesktopTarget(target = null, name = primaryName)
                } else if (state.streamStatus != StreamStatus.Connected) {
                    state.refreshAllAndConnect()
                }
                onOpenDesktop()
            },
        )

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
                        .clip(CircleShape)
                        .clickable { state.clearPeerSwitchStatus() }
                        .padding(4.dp),
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Close,
                        contentDescription = "Dismiss",
                        tint = p.busyInk,
                        size = 14.dp,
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
                    )
                }
            }
        }

        // Additional Presets as Clean 16:9 Screen Tiles
        if (secondaryPresets.isNotEmpty()) {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(
                    text = "Saved Computers",
                    color = p.mute,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.padding(start = 4.dp),
                )
                secondaryPresets.forEach { preset ->
                    val cardId = "preset-${preset.url}"
                    ScreenTileCard(
                        name = cleanDeviceLabel(preset.name),
                        osLabel = "",
                        statusLabel = "Offline",
                        dotColor = p.mute,
                        previewBitmap = null,
                        stageActors = stageActors.filter { it.cardId == cardId },
                        onClick = {
                            state.updateHostUrl(preset.url)
                            onOpenDesktop()
                        },
                    )
                }
            }
        }

        Spacer(Modifier.height(12.dp))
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

    if (showHostSettingsSheet) {
        HostSettingsModal(
            state = state,
            onDismiss = { showHostSettingsSheet = false },
        )
    }

    if (state.showPairingModal) {
        MeshPairingModal(
            state = state,
            onDismiss = { state.closePairingModal() },
            onPaired = { onOpenDesktop() },
        )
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

@Composable
private fun AddComputerModal(
    state: RemoteAppState,
    onDismiss: () -> Unit,
    onOpenQrPair: () -> Unit,
    onConnect: () -> Unit,
) {
    val p = LocalPalette.current
    var urlInput by remember { mutableStateOf(state.hostUrl) }

    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 18.dp)
                .clip(PebbleDimens.cardShape)
                .background(p.card)
                .border(1.dp, p.s2, PebbleDimens.cardShape)
                .padding(18.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = "Add Computer",
                    color = p.text,
                    fontSize = 17.sp,
                    fontWeight = FontWeight.Bold,
                )
                Box(
                    modifier = Modifier
                        .clip(PebbleDimens.pillShape)
                        .background(p.s1)
                        .clickable(onClick = onDismiss)
                        .padding(8.dp),
                ) {
                    PebbleIcon(PebbleIcons.Close, contentDescription = "Close", tint = p.text2, size = 18.dp)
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
                PebbleIcon(PebbleIcons.Hub, contentDescription = "扫码组网", tint = p.eye, size = 20.dp)
                Spacer(Modifier.width(8.dp))
                Text("扫码组网 · QR Mesh Pair", fontSize = 15.sp, fontWeight = FontWeight.Bold)
            }

            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    text = "Manual Daemon Endpoint",
                    color = p.text2,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold,
                )
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(PebbleDimens.rowShape)
                        .background(p.s1)
                        .border(0.75.dp, p.s2, PebbleDimens.rowShape)
                        .padding(horizontal = 12.dp, vertical = 12.dp),
                ) {
                    BasicTextField(
                        value = urlInput,
                        onValueChange = { urlInput = it },
                        singleLine = true,
                        textStyle = TextStyle(color = p.text, fontSize = 14.sp, fontFamily = MonoFont),
                        cursorBrush = SolidColor(p.brand),
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
                Button(
                    onClick = {
                        state.updateHostUrl(urlInput)
                        onConnect()
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = p.s2, contentColor = p.text),
                    shape = PebbleDimens.pillShape,
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text("Save & Connect", fontWeight = FontWeight.SemiBold)
                }
            }
        }
    }
}

@Composable
private fun HostSettingsModal(
    state: RemoteAppState,
    onDismiss: () -> Unit,
) {
    val p = LocalPalette.current
    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 24.dp)
                .clip(PebbleDimens.cardShape)
                .background(p.page)
                .border(1.dp, p.s2, PebbleDimens.cardShape)
                .verticalScroll(rememberScrollState())
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = "Host & Mesh",
                    color = p.text,
                    fontSize = 17.sp,
                    fontWeight = FontWeight.Bold,
                )
                Box(
                    modifier = Modifier
                        .clip(PebbleDimens.pillShape)
                        .background(p.s1)
                        .clickable(onClick = onDismiss)
                        .padding(8.dp),
                ) {
                    PebbleIcon(PebbleIcons.Close, contentDescription = "Close", tint = p.text2, size = 18.dp)
                }
            }

            PairedPeersSection(
                peers = state.meshPeers,
                isLoading = state.isLoadingMeshPeers,
                error = state.meshPeersError,
                revokingIds = state.revokingPeerIds,
                onRefresh = { state.refreshMeshPeers() },
                onRevoke = { peerId -> state.revokeMeshPeer(peerId) },
            )

            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(20.dp))
                    .background(p.card)
                    .border(0.75.dp, p.s2, RoundedCornerShape(20.dp))
                    .padding(14.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Text(
                    text = "Host Health & Permissions",
                    color = p.text2,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold,
                )
                val perms = state.hostInfo?.permissions
                PermissionRow(
                    title = "Screen Recording",
                    subtitle = "Required for remote desktop capture",
                    granted = perms?.screenRecording,
                )
                PermissionRow(
                    title = "Accessibility (AX)",
                    subtitle = "Required for HID injection & Smart Autofill probe",
                    granted = perms?.accessibility,
                )

                if (state.displays.isNotEmpty()) {
                    Spacer(Modifier.height(2.dp))
                    Text(
                        text = "Displays (${state.displays.size})",
                        color = p.mute,
                        fontSize = 11.sp,
                        fontWeight = FontWeight.SemiBold,
                    )
                    state.displays.forEach { d ->
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(PebbleDimens.rowShape)
                                .background(p.s1)
                                .padding(horizontal = 10.dp, vertical = 8.dp),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(d.name, color = p.text, fontSize = 13.sp)
                            Text(
                                text = "${d.width}×${d.height}${if (d.primary) " ★" else ""}",
                                color = p.mute,
                                fontSize = 12.sp,
                                fontFamily = MonoFont,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun PairedPeersSection(
    peers: List<MeshPeer>,
    isLoading: Boolean,
    error: String?,
    revokingIds: Set<String>,
    onRefresh: () -> Unit,
    onRevoke: (String) -> Unit,
) {
    val p = LocalPalette.current
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(20.dp))
            .background(p.card)
            .border(0.75.dp, p.s2, RoundedCornerShape(20.dp))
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
                Text(
                    text = "已配对设备 (Paired Peers)",
                    color = p.text2,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold,
                )
                Box(
                    modifier = Modifier
                        .clip(PebbleDimens.pillShape)
                        .background(p.s1)
                        .padding(horizontal = 8.dp, vertical = 2.dp),
                ) {
                    Text(
                        text = "${peers.size}",
                        color = if (peers.isNotEmpty()) p.brand else p.mute,
                        fontSize = 11.sp,
                        fontFamily = MonoFont,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
            Box(
                modifier = Modifier
                    .clip(PebbleDimens.pillShape)
                    .background(p.s1)
                    .clickable(enabled = !isLoading) { onRefresh() }
                    .padding(horizontal = 10.dp, vertical = 6.dp),
                contentAlignment = Alignment.Center,
            ) {
                if (isLoading) {
                    CircularProgressIndicator(
                        color = p.brand,
                        strokeWidth = 2.dp,
                        modifier = Modifier.size(14.dp),
                    )
                } else {
                    PebbleIcon(
                        iconRes = PebbleIcons.Refresh,
                        contentDescription = "刷新已配对设备",
                        tint = p.text2,
                        size = 15.dp,
                    )
                }
            }
        }

        if (peers.isEmpty()) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(PebbleDimens.rowShape)
                    .background(p.s1)
                    .padding(14.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                PebbleIcon(
                    iconRes = PebbleIcons.Devices,
                    contentDescription = null,
                    tint = p.mute,
                    size = 22.dp,
                )
                Text(
                    text = if (isLoading) "正在同步已配对设备…" else "暂无已配对设备",
                    color = p.text2,
                    fontSize = 13.sp,
                    fontWeight = FontWeight.Medium,
                )
                Text(
                    text = error ?: "点击右上角 +「扫码组网」粘贴或扫描 pebble://pair 邀请链接",
                    color = if (error != null) p.pinkInk else p.mute,
                    fontSize = 11.sp,
                )
            }
        } else {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                peers.forEach { peer ->
                    val isRevoking = peer.id in revokingIds
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(PebbleDimens.rowShape)
                            .background(p.s1)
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
                                iconRes = PebbleIcons.Devices,
                                contentDescription = null,
                                tint = p.brand,
                                size = 18.dp,
                            )
                        }
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                Box(
                                    modifier = Modifier
                                        .size(7.dp)
                                        .clip(CircleShape)
                                        .background(if (peer.online) p.brand else p.mute),
                                )
                                Text(
                                    text = peer.displayName,
                                    color = p.text,
                                    fontSize = 14.sp,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            val osLabel = peer.osBadge.ifBlank { "Device" }
                            val statusText = if (peer.online) "Online" else "Offline"
                            val metaLine = listOf(osLabel, statusText).joinToString(" · ")
                            Text(
                                text = metaLine,
                                color = p.mute,
                                fontSize = 11.sp,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            val stamp = peer.lastSeenAt.ifBlank { peer.joinedAt }
                            if (stamp.isNotBlank()) {
                                Text(
                                    text = formatPeerStamp(stamp),
                                    color = p.text2.copy(alpha = 0.72f),
                                    fontSize = 10.sp,
                                    fontFamily = MonoFont,
                                )
                            }
                        }
                        Box(
                            modifier = Modifier
                                .clip(PebbleDimens.pillShape)
                                .background(p.pink)
                                .clickable(enabled = !isRevoking) { onRevoke(peer.id) }
                                .padding(horizontal = 10.dp, vertical = 6.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            if (isRevoking) {
                                CircularProgressIndicator(
                                    color = p.pinkInk,
                                    strokeWidth = 2.dp,
                                    modifier = Modifier.size(14.dp),
                                )
                            } else {
                                PebbleIcon(
                                    iconRes = PebbleIcons.DeleteOutline,
                                    contentDescription = "移除设备",
                                    tint = p.pinkInk,
                                    size = 16.dp,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun MeshPairingModal(
    state: RemoteAppState,
    onDismiss: () -> Unit,
    onPaired: () -> Unit,
) {
    val p = LocalPalette.current
    val clipboard = LocalClipboardManager.current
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

    Dialog(
        onDismissRequest = { if (!state.isJoiningMesh) onDismiss() },
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 18.dp)
                .clip(PebbleDimens.cardShape)
                .background(p.card)
                .border(1.dp, p.s2, PebbleDimens.cardShape)
                .padding(18.dp),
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
                            iconRes = PebbleIcons.Hub,
                            contentDescription = null,
                            tint = p.brand,
                            size = 20.dp,
                        )
                    }
                    Column {
                        Text(
                            text = "扫码组网",
                            color = p.text,
                            fontSize = 17.sp,
                            fontWeight = FontWeight.Bold,
                        )
                        Text(
                            text = "Pebble QR Mesh Pairing",
                            color = p.brand,
                            fontSize = 11.sp,
                            fontFamily = MonoFont,
                        )
                    }
                }
                Box(
                    modifier = Modifier
                        .clip(PebbleDimens.pillShape)
                        .background(p.s1)
                        .clickable(enabled = !state.isJoiningMesh) { onDismiss() }
                        .padding(8.dp),
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.Close,
                        contentDescription = "关闭",
                        tint = p.text2,
                        size = 18.dp,
                    )
                }
            }

            Text(
                text = "使用系统相机扫描桌面端二维码，或直接粘贴 pebble://pair 邀请链接。校验通过后将自动加入组网并切换主机连接。",
                color = p.text2,
                fontSize = 12.sp,
                lineHeight = 17.sp,
            )

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(
                    modifier = Modifier
                        .clip(PebbleDimens.pillShape)
                        .background(p.s1)
                        .border(0.75.dp, p.s2, PebbleDimens.pillShape)
                        .clickable {
                            val clipText = clipboard.getText()?.text?.trim().orEmpty()
                            if (clipText.isNotEmpty()) {
                                uriInput = clipText
                            } else {
                                state.showToast("剪贴板为空")
                            }
                        }
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    PebbleIcon(
                        iconRes = PebbleIcons.ContentPaste,
                        contentDescription = "从剪贴板粘贴",
                        tint = p.brand,
                        size = 15.dp,
                    )
                    Text(
                        text = "从剪贴板粘贴",
                        color = p.text,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.Medium,
                    )
                }
                if (uriInput.isNotEmpty()) {
                    Box(
                        modifier = Modifier
                            .clip(PebbleDimens.pillShape)
                            .background(p.s1)
                            .clickable { uriInput = "" }
                            .padding(horizontal = 12.dp, vertical = 8.dp),
                    ) {
                        Text(
                            text = "清空",
                            color = p.mute,
                            fontSize = 12.sp,
                        )
                    }
                }
            }

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 84.dp)
                    .clip(PebbleDimens.rowShape)
                    .background(p.s1)
                    .border(
                        width = 1.dp,
                        color = when {
                            parsedUri != null -> p.brand
                            validationError != null -> p.pinkInk
                            else -> p.s2
                        },
                        shape = PebbleDimens.rowShape,
                    )
                    .padding(12.dp),
            ) {
                if (uriInput.isEmpty()) {
                    Text(
                        text = "pebble://pair?host=http%3A%2F%2F...&token=...&peer=...&name=...&invite=...",
                        color = p.mute,
                        fontSize = 12.sp,
                        fontFamily = MonoFont,
                        lineHeight = 17.sp,
                    )
                }
                BasicTextField(
                    value = uriInput,
                    onValueChange = { uriInput = it },
                    textStyle = TextStyle(
                        color = p.text,
                        fontSize = 12.sp,
                        fontFamily = MonoFont,
                        lineHeight = 17.sp,
                    ),
                    cursorBrush = SolidColor(p.brand),
                    modifier = Modifier.fillMaxWidth(),
                )
            }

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
                            text = "有效邀请链接 · 准备就绪",
                            color = p.sageInk,
                            fontSize = 12.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                    PairingDetailRow(label = "主机", value = parsedUri.hostname.ifBlank { "Pebble Host" })
                    PairingDetailRow(label = "地址", value = parsedUri.hostUrl)
                    if (parsedUri.peerId.isNotBlank()) {
                        PairingDetailRow(label = "节点", value = parsedUri.peerId)
                    }
                    PairingDetailRow(label = "邀请", value = parsedUri.inviteId)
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
                    Text("正在加入组网…", fontWeight = FontWeight.SemiBold)
                } else {
                    Text("加入组网并自动连接", fontWeight = FontWeight.Bold)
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

private fun formatPeerStamp(raw: String): String {
    val trimmed = raw.trim()
    if (trimmed.length >= 16 && trimmed.contains('T')) {
        return trimmed.substring(0, 16).replace('T', ' ')
    }
    return trimmed
}

@Composable
private fun PermissionRow(
    title: String,
    subtitle: String,
    granted: Boolean?,
) {
    val p = LocalPalette.current
    val (bg, ink, label) = when (granted) {
        true -> Triple(p.sage, p.sageInk, "Granted")
        false -> Triple(p.pink, p.pinkInk, "Denied")
        null -> Triple(p.s1, p.mute, "Unknown")
    }
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Column(modifier = Modifier.weight(1f)) {
            Text(title, color = p.text, fontSize = 14.sp, fontWeight = FontWeight.Medium)
            Text(subtitle, color = p.mute, fontSize = 11.sp)
        }
        Spacer(Modifier.width(8.dp))
        Box(
            modifier = Modifier
                .clip(PebbleDimens.pillShape)
                .background(bg)
                .padding(horizontal = 10.dp, vertical = 4.dp),
        ) {
            Text(label, color = ink, fontSize = 11.sp, fontWeight = FontWeight.SemiBold)
        }
    }
}
