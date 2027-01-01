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
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.zIndex
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlin.math.abs
import kotlin.random.Random
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.jarvislu.pebbleremotedesktop.data.DiscoveredLanHost
import com.jarvislu.pebbleremotedesktop.data.HostReachabilityState
import com.jarvislu.pebbleremotedesktop.data.MeshPeer
import com.jarvislu.pebbleremotedesktop.data.ParsedPairingUri
import com.jarvislu.pebbleremotedesktop.data.PreviewDisplayState
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.data.StreamStatus
import com.jarvislu.pebbleremotedesktop.data.cleanDeviceLabel
import com.jarvislu.pebbleremotedesktop.data.formatOsBadge
import com.jarvislu.pebbleremotedesktop.data.normalizeMeshHostUrl
import com.jarvislu.pebbleremotedesktop.ui.components.GuestAssistSheet
import com.jarvislu.pebbleremotedesktop.ui.components.GuestSecurityBar
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleMascot
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleMascotMood
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageCast
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageExpression
import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageProp
import com.jarvislu.pebbleremotedesktop.ui.components.StageActorAppearance
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalIsLifecycleStarted
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalPalette
import com.jarvislu.pebbleremotedesktop.ui.theme.LocalReduceMotion
import com.jarvislu.pebbleremotedesktop.ui.theme.MonoFont
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleDimens
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcon
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleIcons

private fun parsePebbleHexColor(hex: String): Color {
    val clean = hex.removePrefix("#")
    val rgb = clean.toLongOrNull(16) ?: 0x5A8EC8L
    return Color((0xFF000000L or rgb).toInt())
}

private enum class StageEdge {
    Left,
    Right,
    Top,
    Bottom,
}

private data class StagePebbleActor(
    val id: Int,
    val seed: String,
    val colorHex: String,
    val sizeDp: Float,
    val cardId: String,
    val xFraction: Float,
    val elevFraction: Float = 0f,
    val scaleX: Float = 1f,
    val scaleY: Float = 1f,
    val tiltDeg: Float = 0f,
    val expression: PebbleStageExpression = PebbleStageExpression.Awake,
    val prop: PebbleStageProp = PebbleStageProp.None,
    val facing: Double = 1.0,
    val gazeX: Double = 0.0,
    val gazeY: Double = 0.0,
    val inFlightToCardId: String? = null,
    val hopToken: Int = 0,
)

private fun resolveStageExitEdge(
    sourceId: String,
    targetId: String,
    bounds: Map<String, Rect>,
): StageEdge {
    val src = bounds[sourceId]
    val dst = bounds[targetId]
    if (src != null && dst != null && !src.isEmpty && !dst.isEmpty) {
        val dx = dst.center.x - src.center.x
        val dy = dst.center.y - src.center.y
        return if (abs(dx) >= abs(dy)) {
            if (dx >= 0f) StageEdge.Right else StageEdge.Left
        } else {
            if (dy >= 0f) StageEdge.Bottom else StageEdge.Top
        }
    }
    return if (Random.nextBoolean()) StageEdge.Right else StageEdge.Left
}

private fun StageEdge.opposite(): StageEdge = when (this) {
    StageEdge.Left -> StageEdge.Right
    StageEdge.Right -> StageEdge.Left
    StageEdge.Top -> StageEdge.Bottom
    StageEdge.Bottom -> StageEdge.Top
}

private fun reconcileStageActors(
    current: List<StagePebbleActor>,
    offlineCardIds: List<String>,
): List<StagePebbleActor> {
    if (offlineCardIds.isEmpty()) return emptyList()
    val validSet = offlineCardIds.toSet()
    val desiredCount = if (offlineCardIds.size == 1) 2 else 3
    val sizes = if (desiredCount == 2) listOf(48f, 54f) else listOf(48f, 52f, 56f)

    // Keep surviving actors, clearing any stale in-flight reservation pointing to an offline-removed card
    val kept = current.take(desiredCount).map { actor ->
        val validFlight = actor.inFlightToCardId?.takeIf { it in validSet }
        actor.copy(
            inFlightToCardId = validFlight,
            elevFraction = 0f,
            scaleX = 1f,
            scaleY = 1f,
            tiltDeg = 0f,
            expression = PebbleStageExpression.Awake,
            prop = PebbleStageProp.None,
        )
    }.toMutableList()

    // Ensure distinct silhouette shapes (4/5/6 sides) and distinct official colors across all actors
    val appearances = PebbleStageCast.reconcileAppearances(
        cardIds = offlineCardIds,
        existing = kept.map { StageActorAppearance(seed = it.seed, colorHex = it.colorHex) },
        targetCount = desiredCount,
    )
    for (i in kept.indices) {
        kept[i] = kept[i].copy(
            seed = appearances[i].seed,
            colorHex = appearances[i].colorHex,
        )
    }
    while (kept.size < desiredCount) {
        val idx = kept.size
        val appearance = appearances[idx]
        kept.add(
            StagePebbleActor(
                id = (kept.maxOfOrNull { it.id } ?: -1) + 1,
                seed = appearance.seed,
                colorHex = appearance.colorHex,
                sizeDp = sizes[idx % sizes.size],
                cardId = offlineCardIds[idx % offlineCardIds.size],
                xFraction = if (idx == 0) 0.30f else if (idx == 1) 0.68f else 0.50f,
            ),
        )
    }

    // Re-home any actor whose card went online or disappeared, enforcing resident + reservedIncoming <= 2
    val occupancy = mutableMapOf<String, Int>()
    for (id in offlineCardIds) occupancy[id] = 0
    for (actor in kept) {
        if (actor.cardId in validSet) {
            occupancy[actor.cardId] = (occupancy[actor.cardId] ?: 0) + 1
        }
    }

    val reconciled = kept.mapIndexed { idx, actor ->
        var targetCard = actor.cardId
        if (targetCard !in validSet) {
            targetCard = offlineCardIds.minByOrNull { occupancy[it] ?: 0 } ?: offlineCardIds.first()
            occupancy[targetCard] = (occupancy[targetCard] ?: 0) + 1
        }
        actor.copy(
            cardId = targetCard,
            sizeDp = sizes[idx % sizes.size],
        )
    }.toMutableList()

    // Enforce max 2 residents per card (spill over excess to least-occupied card)
    val grouped = reconciled.groupBy { it.cardId }
    for ((cardId, residents) in grouped) {
        if (residents.size > 2 && offlineCardIds.size > 1) {
            residents.drop(2).forEach { overflow ->
                val dest = offlineCardIds
                    .filter { it != cardId }
                    .minByOrNull { cid -> reconciled.count { it.cardId == cid } }
                    ?: cardId
                val i = reconciled.indexOfFirst { it.id == overflow.id }
                if (i >= 0) {
                    reconciled[i] = reconciled[i].copy(cardId = dest, xFraction = 0.50f)
                }
            }
        }
    }

    // Tidy resting horizontal slots per card so co-located BOTs never overlap
    val finalByCard = reconciled.groupBy { it.cardId }
    return reconciled.map { actor ->
        val peers = finalByCard[actor.cardId].orEmpty()
        val (slotX, faceDir) = if (peers.size >= 2) {
            val rank = peers.indexOfFirst { it.id == actor.id }
            if (rank == 0) 0.30f to 1.0 else 0.70f to -1.0
        } else {
            actor.xFraction.coerceIn(0.24f, 0.76f) to actor.facing
        }
        actor.copy(xFraction = slotX, facing = faceDir, prop = PebbleStageProp.None)
    }
}

private fun applyCalmRestingPose(actors: List<StagePebbleActor>): List<StagePebbleActor> {
    val grouped = actors.groupBy { it.cardId }
    return actors.map { actor ->
        val peers = grouped[actor.cardId].orEmpty()
        val (x, faceDir) = if (peers.size >= 2) {
            if (peers.first().id == actor.id) 0.30f to 1.0 else 0.70f to -1.0
        } else {
            0.50f to 1.0
        }
        actor.copy(
            xFraction = x,
            elevFraction = 0f,
            scaleX = 1f,
            scaleY = 1f,
            tiltDeg = 0f,
            expression = PebbleStageExpression.Awake,
            prop = PebbleStageProp.None,
            facing = faceDir,
            gazeX = 0.0,
            gazeY = 0.0,
            inFlightToCardId = null,
        )
    }
}

@Composable
private fun rememberIsLifecycleResumed(): Boolean {
    val lifecycleOwner = LocalLifecycleOwner.current
    var isResumed by remember(lifecycleOwner) {
        mutableStateOf(lifecycleOwner.lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED))
    }
    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, _ ->
            isResumed = lifecycleOwner.lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED)
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }
    return isResumed
}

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
    val reduceMotion = LocalReduceMotion.current
    val isLifecycleStarted = LocalIsLifecycleStarted.current
    val isLifecycleResumed = rememberIsLifecycleResumed()

    // Periodically refresh live JPEG thumbnails only while resumed/focused (45s interval, immediate on return)
    LaunchedEffect(state.hostUrl, state.streamStatus, syncedMeshComputers, isLifecycleResumed) {
        if (!isLifecycleResumed) return@LaunchedEffect
        while (isActive) {
            state.refreshDesktopPreviews()
            delay(45_000L)
        }
    }

    val primaryPreview = state.previewFrames["primary"]
    val primaryPreviewStatus = state.previewStatus["primary"]
    val offlineCardIds by remember(state, secondarySavedHosts) {
        derivedStateOf {
            buildList {
                val pPreview = state.previewFrames["primary"]
                val pStatus = state.previewStatus["primary"]
                if (state.hostUrl.isNotBlank() && pPreview == null && pStatus == null && state.streamStatus != StreamStatus.Connected) {
                    add("primary")
                }
                state.syncedMeshComputers.forEach { peer ->
                    val cardId = "mesh-${peer.canonicalId.ifBlank { peer.normalizedHostUrl }}"
                    if (!peer.online || (state.previewFrames[cardId] == null && state.previewStatus[cardId] == null)) {
                        add(cardId)
                    }
                }
                secondarySavedHosts.forEach { add("saved-${it.id}") }
            }
        }
    }
    val probingCardIds = remember(state.streamStatus, state.connectingPeerId, syncedMeshComputers) {
        buildSet {
            if (state.streamStatus == StreamStatus.Connecting) add("primary")
            val connPeer = state.connectingPeerId
            if (!connPeer.isNullOrBlank()) {
                add("mesh-$connPeer")
            }
        }
    }

    var stageActors by remember { mutableStateOf<List<StagePebbleActor>>(emptyList()) }
    // Plain HashMap (non-snapshot): bounds are only read inside the coroutine director, never during composition
    val cardBounds = remember { HashMap<String, Rect>() }
    val updateCardBounds: (String, Rect) -> Unit = remember {
        { id, rect ->
            val prev = cardBounds[id]
            if (prev == null ||
                abs(prev.left - rect.left) > 1f ||
                abs(prev.top - rect.top) > 1f ||
                abs(prev.width - rect.width) > 1f ||
                abs(prev.height - rect.height) > 1f
            ) {
                cardBounds[id] = rect
            }
        }
    }
    var stageSparkCardId by remember { mutableStateOf<String?>(null) }
    var stageHopToken by remember { mutableIntStateOf(0) }

    LaunchedEffect(offlineCardIds, reduceMotion, isLifecycleStarted) {
        stageSparkCardId = null
        stageActors = reconcileStageActors(stageActors, offlineCardIds)
        if (offlineCardIds.isEmpty()) return@LaunchedEffect
        if (reduceMotion || !isLifecycleStarted) {
            stageActors = applyCalmRestingPose(stageActors)
            return@LaunchedEffect
        }

        fun updateActor(actorId: Int, transform: (StagePebbleActor) -> StagePebbleActor) {
            stageActors = stageActors.map { if (it.id == actorId) transform(it) else it }
        }

        fun updateActors(ids: Set<Int>, transform: (StagePebbleActor) -> StagePebbleActor) {
            stageActors = stageActors.map { if (it.id in ids) transform(it) else it }
        }

        suspend fun runStackBeat(cardId: String, baseId: Int, topId: Int) {
            val baseX = 0.50f
            // Turn toward target & crisp 180ms anticipation crouch
            updateActor(baseId) {
                it.copy(xFraction = baseX, elevFraction = 0f, scaleX = 1.05f, scaleY = 0.95f, facing = -1.0, expression = PebbleStageExpression.Awake, prop = PebbleStageProp.None, gazeX = 0.0, gazeY = -0.35)
            }
            updateActor(topId) {
                it.copy(xFraction = 0.24f, elevFraction = 0f, scaleX = 1.12f, scaleY = 0.86f, facing = 1.0, expression = PebbleStageExpression.Awake, prop = PebbleStageProp.None, gazeX = 0.65, gazeY = -0.2)
            }
            delay(180L)
            // Snappy parabolic leap onto base's crown
            updateActor(topId) {
                it.copy(xFraction = 0.38f, elevFraction = 0.68f, scaleX = 0.88f, scaleY = 1.14f, tiltDeg = 10f)
            }
            delay(190L)
            // Zero-gap landing & squash both
            updateActor(topId) {
                it.copy(xFraction = baseX, elevFraction = 0.36f, scaleX = 1.12f, scaleY = 0.86f, tiltDeg = 2f, expression = PebbleStageExpression.Happy, gazeX = 0.0, gazeY = 0.0)
            }
            updateActor(baseId) {
                it.copy(scaleX = 1.14f, scaleY = 0.86f, expression = PebbleStageExpression.Happy)
            }
            delay(180L)
            // Balance sway cleanly with zero air gap
            updateActor(topId) { it.copy(scaleX = 1f, scaleY = 1f, tiltDeg = -5f) }
            updateActor(baseId) { it.copy(scaleX = 1.02f, scaleY = 0.98f, tiltDeg = 2f) }
            delay(620L)
            updateActor(topId) { it.copy(tiltDeg = 5f) }
            updateActor(baseId) { it.copy(tiltDeg = -2f) }
            delay(620L)
            // Hop off smoothly to the right
            updateActor(topId) {
                it.copy(xFraction = 0.64f, elevFraction = 0.54f, scaleX = 0.90f, scaleY = 1.12f, tiltDeg = -10f, facing = 1.0, expression = PebbleStageExpression.Awake)
            }
            updateActor(baseId) {
                it.copy(scaleX = 0.96f, scaleY = 1.04f, tiltDeg = 0f, facing = 1.0, expression = PebbleStageExpression.Awake, gazeX = 0.4, gazeY = 0.0)
            }
            delay(190L)
            updateActor(topId) {
                it.copy(xFraction = 0.70f, elevFraction = 0f, scaleX = 1.08f, scaleY = 0.92f, tiltDeg = 0f, facing = -1.0)
            }
            updateActor(baseId) { it.copy(xFraction = 0.30f, scaleX = 1f, scaleY = 1f, facing = 1.0, gazeX = 0.0) }
            delay(170L)
            updateActors(setOf(baseId, topId)) { it.copy(scaleX = 1f, scaleY = 1f, tiltDeg = 0f, expression = PebbleStageExpression.Awake, gazeX = 0.0, gazeY = 0.0) }
        }

        suspend fun runCozyNapBeat(leftId: Int, rightId: Int) {
            // Cozy nap: keep natural body proportions (no squash) and safe ground separation
            updateActor(leftId) {
                it.copy(xFraction = 0.38f, elevFraction = 0f, tiltDeg = 4f, scaleX = 1f, scaleY = 1f, facing = 1.0, expression = PebbleStageExpression.Sleepy, prop = PebbleStageProp.None, gazeX = 0.25, gazeY = 0.20)
            }
            updateActor(rightId) {
                it.copy(xFraction = 0.62f, elevFraction = 0f, tiltDeg = -4f, scaleX = 1f, scaleY = 1f, facing = -1.0, expression = PebbleStageExpression.Sleepy, prop = PebbleStageProp.None, gazeX = -0.25, gazeY = 0.20)
            }
            delay(2200L)
            // Crisp wake-up
            updateActors(setOf(leftId, rightId)) {
                it.copy(scaleX = 0.97f, scaleY = 1.04f, tiltDeg = 0f, expression = PebbleStageExpression.Awake, gazeX = 0.0, gazeY = 0.0)
            }
            delay(190L)
            updateActor(leftId) { it.copy(xFraction = 0.30f, scaleX = 1f, scaleY = 1f, facing = 1.0) }
            updateActor(rightId) { it.copy(xFraction = 0.70f, scaleX = 1f, scaleY = 1f, facing = -1.0) }
        }

        suspend fun runGentleBoopBeat(cardId: String, leftId: Int, rightId: Int) {
            updateActor(leftId) { it.copy(xFraction = 0.36f, facing = 1.0, gazeX = 0.65, scaleX = 1.08f, scaleY = 0.92f, prop = PebbleStageProp.None) }
            updateActor(rightId) { it.copy(xFraction = 0.64f, facing = -1.0, gazeX = -0.65, scaleX = 1.08f, scaleY = 0.92f, prop = PebbleStageProp.None) }
            delay(180L)
            // Lean in & boop!
            updateActor(leftId) { it.copy(xFraction = 0.43f, tiltDeg = 10f, scaleX = 0.92f, scaleY = 1.08f, expression = PebbleStageExpression.Happy) }
            updateActor(rightId) { it.copy(xFraction = 0.57f, tiltDeg = -10f, scaleX = 0.92f, scaleY = 1.08f, expression = PebbleStageExpression.Surprised) }
            stageSparkCardId = cardId
            delay(280L)
            stageSparkCardId = null
            // Playful recoil hop
            updateActor(leftId) { it.copy(xFraction = 0.30f, elevFraction = 0.16f, tiltDeg = -5f, expression = PebbleStageExpression.Happy) }
            updateActor(rightId) { it.copy(xFraction = 0.70f, elevFraction = 0.16f, tiltDeg = 5f, expression = PebbleStageExpression.Happy) }
            delay(190L)
            updateActors(setOf(leftId, rightId)) {
                it.copy(elevFraction = 0f, tiltDeg = 0f, scaleX = 1f, scaleY = 1f, expression = PebbleStageExpression.Awake, gazeX = 0.0, gazeY = 0.0)
            }
        }

        suspend fun runMusicBeat(ids: Set<Int>) {
            // Put on matte over-ear headphones & bob rhythmically at ~120 BPM
            updateActors(ids) {
                it.copy(prop = PebbleStageProp.Music, expression = PebbleStageExpression.Happy, gazeX = 0.0, gazeY = -0.10)
            }
            for (beat in 0 until 6) {
                val up = beat % 2 == 0
                val tilt = if (beat % 4 < 2) 5f else -5f
                updateActors(ids) {
                    it.copy(
                        elevFraction = if (up) 0.05f else 0f,
                        scaleX = if (up) 0.97f else 1.05f,
                        scaleY = if (up) 1.04f else 0.95f,
                        tiltDeg = tilt,
                    )
                }
                delay(250L)
            }
            updateActors(ids) {
                it.copy(
                    elevFraction = 0f,
                    scaleX = 1f,
                    scaleY = 1f,
                    tiltDeg = 0f,
                    prop = PebbleStageProp.None,
                    expression = PebbleStageExpression.Awake,
                    gazeX = 0.0,
                    gazeY = 0.0,
                )
            }
        }

        suspend fun runWriteBeat(leftId: Int, rightId: Int) {
            // Face-to-face focused writing across the notebook with >= 0.34 ground separation
            updateActor(leftId) {
                it.copy(xFraction = 0.33f, elevFraction = 0f, facing = 1.0, prop = PebbleStageProp.Write, expression = PebbleStageExpression.Awake, gazeX = 0.38, gazeY = 0.35, tiltDeg = 4f)
            }
            updateActor(rightId) {
                it.copy(xFraction = 0.67f, elevFraction = 0f, facing = -1.0, prop = PebbleStageProp.Write, expression = PebbleStageExpression.Awake, gazeX = -0.38, gazeY = 0.35, tiltDeg = -4f)
            }
            for (step in 0 until 4) {
                val lean = if (step % 2 == 0) 6f else 3f
                updateActor(leftId) { it.copy(tiltDeg = lean, scaleX = 1.02f, scaleY = 0.98f) }
                updateActor(rightId) { it.copy(tiltDeg = -lean, scaleX = 1.02f, scaleY = 0.98f) }
                delay(450L)
            }
            updateActors(setOf(leftId, rightId)) {
                it.copy(prop = PebbleStageProp.None, scaleX = 1f, scaleY = 1f, tiltDeg = 0f, expression = PebbleStageExpression.Awake, gazeX = 0.0, gazeY = 0.0)
            }
        }

        suspend fun runSoloWriteBeat(actorId: Int) {
            val faceDir = if (Random.nextBoolean()) 1.0 else -1.0
            updateActor(actorId) {
                it.copy(elevFraction = 0f, facing = faceDir, prop = PebbleStageProp.Write, expression = PebbleStageExpression.Awake, gazeX = faceDir * 0.38, gazeY = 0.35, tiltDeg = (faceDir * 4.0).toFloat())
            }
            for (step in 0 until 4) {
                val lean = (faceDir * (if (step % 2 == 0) 6.0 else 3.0)).toFloat()
                updateActor(actorId) { it.copy(tiltDeg = lean, scaleX = 1.02f, scaleY = 0.98f) }
                delay(450L)
            }
            updateActor(actorId) {
                it.copy(prop = PebbleStageProp.None, scaleX = 1f, scaleY = 1f, tiltDeg = 0f, expression = PebbleStageExpression.Awake, gazeX = 0.0, gazeY = 0.0)
            }
        }

        suspend fun runEdgeCrossHop(actor: StagePebbleActor, targetCardId: String) {
            stageHopToken += 1
            val token = stageHopToken
            val exitEdge = resolveStageExitEdge(actor.cardId, targetCardId, cardBounds)
            val entryEdge = exitEdge.opposite()

            // Turn toward exit edge BEFORE the crisp 180ms anticipation crouch
            val lookX = when (exitEdge) {
                StageEdge.Right -> 0.8
                StageEdge.Left -> -0.8
                else -> 0.0
            }
            val lookY = when (exitEdge) {
                StageEdge.Top -> -0.7
                StageEdge.Bottom -> 0.7
                else -> 0.0
            }
            val hopFacing = when (exitEdge) {
                StageEdge.Right -> 1.0
                StageEdge.Left -> -1.0
                else -> actor.facing
            }
            updateActor(actor.id) {
                it.copy(
                    inFlightToCardId = targetCardId,
                    hopToken = token,
                    prop = PebbleStageProp.None,
                    facing = hopFacing,
                    scaleX = 1.12f,
                    scaleY = 0.86f,
                    gazeX = lookX,
                    gazeY = lookY,
                )
            }
            delay(180L)

            // Leap smoothly past the exit edge (clipped by card's RoundedCornerShape)
            val exitX = when (exitEdge) {
                StageEdge.Left -> -0.22f
                StageEdge.Right -> 1.22f
                else -> actor.xFraction
            }
            val exitElev = when (exitEdge) {
                StageEdge.Top -> 1.15f
                StageEdge.Bottom -> -0.68f
                else -> 0.28f
            }
            updateActor(actor.id) {
                it.copy(
                    xFraction = exitX,
                    elevFraction = exitElev,
                    scaleX = 0.86f,
                    scaleY = 1.16f,
                    tiltDeg = when (exitEdge) {
                        StageEdge.Right -> 14f
                        StageEdge.Left -> -14f
                        else -> 0f
                    },
                )
            }
            delay(240L)

            // Validate hopToken & target still offline and under capacity before committing
            val currentActor = stageActors.firstOrNull { it.id == actor.id }
            if (currentActor == null || currentActor.hopToken != token || targetCardId !in offlineCardIds) {
                return
            }

            val entryX = when (entryEdge) {
                StageEdge.Left -> -0.20f
                StageEdge.Right -> 1.20f
                else -> 0.50f
            }
            val entryElev = when (entryEdge) {
                StageEdge.Top -> 1.10f
                StageEdge.Bottom -> -0.62f
                else -> 0.26f
            }
            // Place just outside target card's opposite edge
            updateActor(actor.id) {
                it.copy(
                    cardId = targetCardId,
                    xFraction = entryX,
                    elevFraction = entryElev,
                    inFlightToCardId = null,
                )
            }
            delay(30L)

            // Choose non-overlapping landing slot (>= 0.24 separation) on target card
            val existingOnTarget = stageActors.filter { it.cardId == targetCardId && it.id != actor.id }
            val landX = if (existingOnTarget.isNotEmpty()) {
                val peerX = existingOnTarget.first().xFraction
                if (peerX < 0.50f) 0.70f else 0.30f
            } else {
                Random.nextFloat() * 0.40f + 0.30f
            }
            val landFacing = if (existingOnTarget.isNotEmpty()) {
                if (landX < existingOnTarget.first().xFraction) 1.0 else -1.0
            } else {
                hopFacing
            }
            updateActor(actor.id) {
                it.copy(
                    xFraction = landX,
                    elevFraction = 0f,
                    scaleX = 1.12f,
                    scaleY = 0.88f,
                    tiltDeg = 0f,
                    facing = landFacing,
                    expression = PebbleStageExpression.Happy,
                )
            }
            delay(200L)
            updateActor(actor.id) {
                it.copy(scaleX = 1f, scaleY = 1f, expression = PebbleStageExpression.Awake, gazeX = 0.0, gazeY = 0.0)
            }
        }

        // Single Active Beat Director Loop
        delay(Random.nextLong(500L, 950L))
        while (isActive) {
            delay(Random.nextLong(1400L, 2500L))
            val actorsSnapshot = stageActors
            if (actorsSnapshot.isEmpty()) continue

            val byCard = actorsSnapshot.groupBy { it.cardId }
            val pairCards = byCard.entries
                .filter { (cid, list) -> list.size >= 2 && cid !in probingCardIds }
                .map { it.key }

            val canHop = offlineCardIds.size >= 2
            val shouldHop = canHop && (pairCards.isEmpty() || Random.nextFloat() < 0.34f)

            if (shouldHop) {
                val candidates = actorsSnapshot.filter { it.cardId !in probingCardIds }
                val mover = candidates.randomOrNull()
                if (mover != null) {
                    val eligibleTargets = offlineCardIds.filter { targetId ->
                        if (targetId == mover.cardId || targetId in probingCardIds) return@filter false
                        val residentCount = actorsSnapshot.count { it.cardId == targetId }
                        val incomingCount = actorsSnapshot.count { it.inFlightToCardId == targetId }
                        residentCount + incomingCount < 2
                    }
                    if (eligibleTargets.isNotEmpty()) {
                        // Weight cards with 1 resident 1.8x when N >= 4 so pairs form organically
                        val target = if (offlineCardIds.size >= 4) {
                            val weights = eligibleTargets.map { cid ->
                                if (actorsSnapshot.count { it.cardId == cid } == 1) 1.8f else 1.0f
                            }
                            val total = weights.sum()
                            var pick = Random.nextFloat() * total
                            var chosen = eligibleTargets.last()
                            for (i in eligibleTargets.indices) {
                                pick -= weights[i]
                                if (pick <= 0f) {
                                    chosen = eligibleTargets[i]
                                    break
                                }
                            }
                            chosen
                        } else {
                            eligibleTargets.random()
                        }
                        runEdgeCrossHop(mover, target)
                        continue
                    }
                }
            }

            if (pairCards.isNotEmpty()) {
                val activeCard = pairCards.random()
                val pair = byCard[activeCard].orEmpty().take(2).sortedBy { it.xFraction }
                if (pair.size == 2) {
                    val leftActor = pair[0]
                    val rightActor = pair[1]
                    val roll = Random.nextFloat()
                    when {
                        roll < 0.24f -> runStackBeat(activeCard, rightActor.id, leftActor.id)
                        roll < 0.44f -> runCozyNapBeat(leftActor.id, rightActor.id)
                        roll < 0.60f -> runGentleBoopBeat(activeCard, leftActor.id, rightActor.id)
                        roll < 0.80f -> runMusicBeat(setOf(leftActor.id, rightActor.id))
                        else -> runWriteBeat(leftActor.id, rightActor.id)
                    }
                    continue
                }
            }

            // Solo beat: music, focused writing, or crisp micro-hop
            val solo = actorsSnapshot.filter { it.cardId !in probingCardIds }.randomOrNull()
            if (solo != null) {
                val soloRoll = Random.nextFloat()
                when {
                    soloRoll < 0.35f -> runMusicBeat(setOf(solo.id))
                    soloRoll < 0.65f -> runSoloWriteBeat(solo.id)
                    else -> {
                        val targetX = (solo.xFraction + (if (Random.nextBoolean()) 0.16f else -0.16f)).coerceIn(0.24f, 0.76f)
                        val dir = if (targetX >= solo.xFraction) 1.0 else -1.0
                        // Turn before leaping + crisp 160ms crouch
                        updateActor(solo.id) {
                            it.copy(facing = dir, scaleX = 1.10f, scaleY = 0.88f, gazeX = dir * 0.55)
                        }
                        delay(160L)
                        updateActor(solo.id) {
                            it.copy(
                                xFraction = (solo.xFraction + targetX) / 2f,
                                elevFraction = 0.22f,
                                scaleX = 0.90f,
                                scaleY = 1.12f,
                                tiltDeg = (dir * 8.0).toFloat(),
                            )
                        }
                        delay(180L)
                        updateActor(solo.id) {
                            it.copy(
                                xFraction = targetX,
                                elevFraction = 0f,
                                scaleX = 1.06f,
                                scaleY = 0.94f,
                                tiltDeg = 0f,
                            )
                        }
                        delay(160L)
                        updateActor(solo.id) { it.copy(scaleX = 1f, scaleY = 1f, gazeX = 0.0) }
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
                                    ?: PebbleI18n.t(
                                        "hosts_repair_qr_prompt",
                                        "Pairing expired or access was revoked. Scan your computer's QR code to reconnect.",
                                    ),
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
                    primaryPreview == null && primaryPreviewStatus == PreviewDisplayState.LOCKED ->
                        PebbleI18n.t("status_locked", "Locked")
                    primaryPreview == null && primaryPreviewStatus == PreviewDisplayState.ASLEEP ->
                        PebbleI18n.t("status_asleep", "Asleep")
                    else -> if (state.hostInfo != null && state.hostError == null) "Online" else "Offline"
                }
                val primaryDotColor = when {
                    state.authRequired -> p.busy
                    state.streamStatus == StreamStatus.Connected -> p.brand
                    state.streamStatus == StreamStatus.Connecting -> p.busy
                    state.streamStatus == StreamStatus.PermissionDenied -> p.busy
                    state.streamStatus == StreamStatus.Error -> p.danger
                    primaryPreview == null && primaryPreviewStatus != null -> p.busy
                    else -> if (state.hostInfo != null && state.hostError == null) p.brand else p.mute
                }
                ScreenTileCard(
                    cardId = "primary",
                    name = primaryName,
                    osLabel = primaryOs,
                    statusLabel = primaryStatusLabel,
                    dotColor = primaryDotColor,
                    previewBitmap = primaryPreview,
                    previewDisplayState = if (primaryPreview == null && state.hostInfo != null && state.hostError == null) primaryPreviewStatus else null,
                    stageActorsProvider = { stageActors.filter { it.cardId == "primary" } },
                    isLoading = state.streamStatus == StreamStatus.Connecting,
                    showSparkProvider = { stageSparkCardId == "primary" },
                    onBoundsChanged = updateCardBounds,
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
                        val reachability = state.hostReachability(peer.normalizedHostUrl, peer.online)
                        val effectiveOnline = reachability == HostReachabilityState.ONLINE
                        val peerPreviewBitmap = if (effectiveOnline) state.previewFrames[cardId] else null
                        val peerPreviewStatus = if (effectiveOnline && peerPreviewBitmap == null) state.previewStatus[cardId] else null
                        val dotColor = when {
                            isConnecting -> p.busy
                            reachability == HostReachabilityState.AUTH_EXPIRED -> p.busy
                            peerPreviewStatus != null -> p.busy
                            effectiveOnline -> p.brand
                            else -> p.mute
                        }
                        val statusLabel = when {
                            isConnecting -> "Connecting"
                            reachability == HostReachabilityState.AUTH_EXPIRED -> "Auth Expired"
                            peerPreviewStatus == PreviewDisplayState.LOCKED -> PebbleI18n.t("status_locked", "Locked")
                            peerPreviewStatus == PreviewDisplayState.ASLEEP -> PebbleI18n.t("status_asleep", "Asleep")
                            effectiveOnline -> "Online"
                            else -> "Offline"
                        }
                        ScreenTileCard(
                            cardId = cardId,
                            name = peer.displayName,
                            osLabel = peer.osBadge,
                            statusLabel = statusLabel,
                            dotColor = dotColor,
                            previewBitmap = peerPreviewBitmap,
                            previewDisplayState = peerPreviewStatus,
                            stageActorsProvider = { stageActors.filter { it.cardId == cardId } },
                            isLoading = isConnecting,
                            showSparkProvider = { stageSparkCardId == cardId },
                            onBoundsChanged = updateCardBounds,
                            onClick = {
                                if (reachability == HostReachabilityState.AUTH_EXPIRED) {
                                    state.openPairingModal()
                                } else {
                                    state.connectToMeshPeer(peer, onOpenDesktop = onOpenDesktop)
                                }
                            },
                            onOpenTerminal = if (effectiveOnline) {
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
                            cardId = cardId,
                            name = cleanDeviceLabel(saved.name),
                            osLabel = "",
                            statusLabel = "Saved",
                            dotColor = p.mute,
                            previewBitmap = null,
                            stageActorsProvider = { stageActors.filter { it.cardId == cardId } },
                            showSparkProvider = { stageSparkCardId == cardId },
                            onBoundsChanged = updateCardBounds,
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
private fun PebbleStageLayer(
    maxWidthDp: Dp,
    maxHeightDp: Dp,
    actorsProvider: () -> List<StagePebbleActor>,
    sparkProvider: () -> Boolean,
    isLoading: Boolean,
) {
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current
    val maxWidthPx = with(density) { maxWidthDp.toPx() }
    val maxHeightPx = with(density) { maxHeightDp.toPx() }
    val horizonFromBottomDp = maxHeightDp * 0.34f
    val horizonFromBottomPx = maxHeightPx * 0.34f
    val floorSinkPx = with(density) { 4.dp.toPx() }
    val shadowOffsetYPx = with(density) { 3.dp.toPx() }

    val stageActors = actorsProvider()
    val showSpark = sparkProvider()

    Box(modifier = Modifier.fillMaxSize()) {
        val orderedActors = stageActors.sortedBy { it.elevFraction }
        orderedActors.forEach { actor ->
            key(actor.id) {
                val effectiveElev = if (isLoading) maxOf(actor.elevFraction, 0.14f) else actor.elevFraction
                val effectiveExpr = if (isLoading) PebbleStageExpression.Awake else actor.expression
                val effectiveProp = if (isLoading) PebbleStageProp.None else actor.prop
                // Hold State<Float> without delegating in Composition; read strictly inside graphicsLayer
                // so spring motion causes ZERO recompositions and ZERO relayouts per frame (60-120fps).
                val animatedX = animateFloatAsState(
                    targetValue = actor.xFraction,
                    animationSpec = spring(
                        dampingRatio = 0.76f,
                        stiffness = Spring.StiffnessMedium,
                    ),
                    label = "pebbleX_${actor.id}",
                )
                val animatedElev = animateFloatAsState(
                    targetValue = effectiveElev,
                    animationSpec = spring(
                        dampingRatio = 0.68f,
                        stiffness = Spring.StiffnessHigh,
                    ),
                    label = "pebbleElev_${actor.id}",
                )
                val animatedScaleX = animateFloatAsState(
                    targetValue = if (reduceMotion) 1f else actor.scaleX,
                    animationSpec = spring(
                        dampingRatio = 0.66f,
                        stiffness = Spring.StiffnessHigh,
                    ),
                    label = "pebbleSx_${actor.id}",
                )
                val animatedScaleY = animateFloatAsState(
                    targetValue = if (reduceMotion) 1f else actor.scaleY,
                    animationSpec = spring(
                        dampingRatio = 0.66f,
                        stiffness = Spring.StiffnessHigh,
                    ),
                    label = "pebbleSy_${actor.id}",
                )
                val animatedTilt = animateFloatAsState(
                    targetValue = if (reduceMotion) 0f else actor.tiltDeg,
                    animationSpec = spring(
                        dampingRatio = 0.72f,
                        stiffness = Spring.StiffnessMedium,
                    ),
                    label = "pebbleTilt_${actor.id}",
                )

                val actorSize = actor.sizeDp.dp
                val actorSizePx = with(density) { actorSize.toPx() }
                val actorColor = remember(actor.colorHex) { parsePebbleHexColor(actor.colorHex) }

                // Ground shadow anchored on the stage floor, positioned purely via graphicsLayer
                Box(
                    modifier = Modifier
                        .align(Alignment.BottomStart)
                        .size(width = actorSize * 0.68f, height = 6.dp)
                        .graphicsLayer {
                            val xFrac = animatedX.value
                            val elev = animatedElev.value.coerceIn(0f, 1f)
                            translationX = maxWidthPx * xFrac - actorSizePx * 0.34f
                            translationY = -horizonFromBottomPx + shadowOffsetYPx
                            scaleX = (1f - elev * 0.55f).coerceIn(0.35f, 1f)
                            alpha = (0.38f * (1f - elev * 0.65f)).coerceIn(0.06f, 0.38f)
                        }
                        .background(Color.Black, CircleShape),
                )

                Box(
                    modifier = Modifier
                        .align(Alignment.BottomStart)
                        .zIndex(1f + actor.elevFraction * 2f)
                        .graphicsLayer {
                            val xFrac = animatedX.value
                            val elev = animatedElev.value
                            translationX = maxWidthPx * xFrac - actorSizePx * 0.5f
                            translationY = -(horizonFromBottomPx + maxHeightPx * (elev * 0.48f) - floorSinkPx)
                            scaleX = animatedScaleX.value
                            scaleY = animatedScaleY.value
                            rotationZ = animatedTilt.value
                        },
                ) {
                    PebbleMascot(
                        mood = PebbleMascotMood.Idle,
                        size = actorSize,
                        seed = actor.seed,
                        interactive = false,
                        showStatusDot = false,
                        bodyColorOverride = actorColor,
                        stageExpression = effectiveExpr,
                        stageProp = effectiveProp,
                        facing = actor.facing,
                        gazeX = actor.gazeX,
                        gazeY = actor.gazeY,
                        ambientAlive = !reduceMotion,
                    )
                    if (effectiveExpr == PebbleStageExpression.Sleepy && !reduceMotion) {
                        Text(
                            text = "z",
                            color = Color.White.copy(alpha = 0.58f),
                            fontSize = 11.sp,
                            fontWeight = FontWeight.SemiBold,
                            modifier = Modifier
                                .align(Alignment.TopEnd)
                                .offset(x = 4.dp, y = (-6).dp),
                        )
                    } else if (effectiveProp == PebbleStageProp.Music && !reduceMotion) {
                        Text(
                            text = "♪",
                            color = Color.White.copy(alpha = 0.66f),
                            fontSize = 11.sp,
                            fontWeight = FontWeight.Medium,
                            modifier = Modifier
                                .align(Alignment.TopEnd)
                                .offset(x = 6.dp, y = (-8).dp),
                        )
                    }
                }
            }
        }

        if (showSpark && !reduceMotion) {
            Text(
                text = "✦",
                color = Color(0xFFFFD87A),
                fontSize = 14.sp,
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .padding(bottom = horizonFromBottomDp + 44.dp)
                    .zIndex(5f),
            )
        }
    }
}

@Composable
private fun ScreenTileCard(
    cardId: String,
    name: String,
    osLabel: String,
    statusLabel: String,
    dotColor: Color,
    previewBitmap: ImageBitmap?,
    previewDisplayState: PreviewDisplayState? = null,
    stageActorsProvider: () -> List<StagePebbleActor>,
    isLoading: Boolean = false,
    showSparkProvider: () -> Boolean = { false },
    onBoundsChanged: (String, Rect) -> Unit = { _, _ -> },
    onClick: () -> Unit,
    onOpenTerminal: (() -> Unit)? = null,
) {
    val p = LocalPalette.current
    val shape = RoundedCornerShape(16.dp)

    BoxWithConstraints(
        modifier = Modifier
            .fillMaxWidth()
            .aspectRatio(16f / 9f)
            .onGloballyPositioned { coords ->
                onBoundsChanged(cardId, coords.boundsInRoot())
            }
            .clip(shape)
            .background(Color(0xFF131315))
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
        } else if (previewDisplayState != null) {
            Column(
                modifier = Modifier.fillMaxSize(),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.Center,
            ) {
                PebbleIcon(
                    iconRes = if (previewDisplayState == PreviewDisplayState.LOCKED) {
                        PebbleIcons.Lock
                    } else {
                        PebbleIcons.VisibilityOff
                    },
                    contentDescription = null,
                    tint = Color(0xFFCCC7C1),
                    size = 28.dp,
                )
                Spacer(Modifier.height(6.dp))
                Text(
                    text = if (previewDisplayState == PreviewDisplayState.LOCKED) {
                        PebbleI18n.t("status_locked", "Locked")
                    } else {
                        PebbleI18n.t("status_asleep", "Asleep")
                    },
                    color = Color(0xFFB5B0AA),
                    style = MaterialTheme.typography.labelMedium,
                )
            }
        } else {
            PebbleStageLayer(
                maxWidthDp = maxWidth,
                maxHeightDp = maxHeight,
                actorsProvider = stageActorsProvider,
                sparkProvider = showSparkProvider,
                isLoading = isLoading,
            )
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
