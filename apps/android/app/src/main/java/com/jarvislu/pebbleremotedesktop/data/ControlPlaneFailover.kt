package com.jarvislu.pebbleremotedesktop.data

import java.net.URI

enum class ControlPlaneCandidateSource(val priority: Int) {
    LOCAL_LOOPBACK_DAEMON(0),
    LOCAL_PEBBLE_DAEMON(1),
    SAVED_HOST(2),
    CACHED_MESH_PEER(3),
}

enum class AuthFailureCode(val wire: String) {
    MESH_PROFILE_SWITCHED("mesh_profile_switched"),
    TOKEN_ROTATED("token_rotated"),
    TOKEN_EXPIRED("token_expired"),
    INVALID_TOKEN("invalid_token"),
    STANDALONE_PULL_UNSUPPORTED("standalone_pull_unsupported"),
    UNKNOWN("unknown"),
    ;

    companion object {
        fun parse(raw: String?): AuthFailureCode {
            val clean = raw?.trim()?.lowercase().orEmpty()
            if (clean.isEmpty()) return UNKNOWN
            return entries.firstOrNull { it.wire == clean } ?: UNKNOWN
        }
    }
}

enum class HostReachabilityState {
    ONLINE,
    AUTH_EXPIRED,
    OFFLINE,
}

data class ControlPlaneCandidate(
    val url: String,
    val source: ControlPlaneCandidateSource,
    val displayName: String = "",
    val peerId: String = "",
    val hasToken: Boolean = true,
    val isRecentlyHealthy: Boolean = true,
    val lastSuccessAtMs: Long = 0L,
) {
    val normalizedUrl: String = ControlPlaneFailover.normalizeHostUrl(url)
    val isLoopback: Boolean = ControlPlaneFailover.isLoopbackHostUrl(url)
}

sealed class ControlPlaneProbeOutcome {
    data object Healthy : ControlPlaneProbeOutcome()
    data class Unauthorized(val code: AuthFailureCode) : ControlPlaneProbeOutcome()
    data class Unreachable(val reason: String) : ControlPlaneProbeOutcome()
}

sealed class UnauthorizedScope {
    data class HostScopedUnauthorized(
        val hostUrl: String,
        val code: AuthFailureCode,
        val fallbackCandidate: ControlPlaneCandidate?,
    ) : UnauthorizedScope()

    data class GlobalUnauthorized(
        val failedHostUrls: List<String>,
        val lastCode: AuthFailureCode,
    ) : UnauthorizedScope()
}

data class ControlPlaneFailoverOutcome(
    val scope: UnauthorizedScope,
    val selectedCandidate: ControlPlaneCandidate?,
    val newlyUnauthorizedHostUrls: Set<String>,
) {
    val shouldPreserveOtherPeersOnline: Boolean
        get() = scope is UnauthorizedScope.HostScopedUnauthorized || selectedCandidate != null

    val shouldSetGlobalUnauthorized: Boolean
        get() = scope is UnauthorizedScope.GlobalUnauthorized
}

object ControlPlaneFailover {
    fun normalizeHostUrl(raw: String): String {
        val trimmed = raw.trim().trimEnd('/')
        if (trimmed.isEmpty()) return ""
        return try {
            val uri = URI(trimmed)
            val scheme = uri.scheme?.lowercase() ?: return trimmed.lowercase()
            val rawHost = uri.host?.trim('[', ']')?.lowercase() ?: return trimmed.lowercase()
            val host = if (rawHost == "localhost" || rawHost == "::1") "127.0.0.1" else rawHost
            val portPart = if (uri.port > 0) ":${uri.port}" else ""
            val pathPart = uri.path?.trimEnd('/').orEmpty()
            "$scheme://$host$portPart$pathPart"
        } catch (_: Exception) {
            trimmed.lowercase()
        }
    }

    fun isLoopbackHostUrl(raw: String): Boolean {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) return false
        val candidate = if (trimmed.contains("://")) trimmed else "http://$trimmed"
        val host = try {
            URI(candidate).host?.trim('[', ']')?.lowercase().orEmpty()
        } catch (_: Exception) {
            ""
        }
        return host == "localhost" || host == "127.0.0.1" || host == "::1" || host.startsWith("127.")
    }

    fun shouldOverrideControlPlane(
        currentControlPlaneUrl: String,
        tappedTargetUrl: String,
        platformHasLocalHostDaemon: Boolean = false,
        isExplicitControlPlaneSwitch: Boolean = false,
    ): Boolean {
        if (isExplicitControlPlaneSwitch) return true
        val normCurrent = normalizeHostUrl(currentControlPlaneUrl)
        val normTarget = normalizeHostUrl(tappedTargetUrl)
        if (normTarget.isEmpty()) return false
        if (normCurrent.isEmpty()) return true
        if (normCurrent == normTarget) return false
        if (platformHasLocalHostDaemon && isLoopbackHostUrl(normCurrent) && !isLoopbackHostUrl(normTarget)) {
            return false
        }
        return false
    }

    fun rankCandidates(
        failedHostUrl: String? = null,
        unauthorizedHostUrls: Set<String> = emptySet(),
        savedHosts: List<ControlPlaneCandidate> = emptyList(),
        cachedMeshPeers: List<ControlPlaneCandidate> = emptyList(),
    ): List<ControlPlaneCandidate> {
        val normFailed = failedHostUrl?.let(::normalizeHostUrl).orEmpty()
        val excluded = buildSet {
            unauthorizedHostUrls.map(::normalizeHostUrl).filter { it.isNotEmpty() }.forEach(::add)
            if (normFailed.isNotEmpty()) add(normFailed)
        }

        val all = buildList {
            addAll(savedHosts)
            addAll(cachedMeshPeers)
        }.filter { cand ->
            cand.normalizedUrl.isNotEmpty() &&
                cand.normalizedUrl !in excluded &&
                (cand.hasToken || cand.isLoopback)
        }

        val bestByUrl = LinkedHashMap<String, ControlPlaneCandidate>()
        for (cand in all) {
            val prev = bestByUrl[cand.normalizedUrl]
            if (prev == null || compareCandidates(cand, prev) < 0) {
                bestByUrl[cand.normalizedUrl] = cand
            }
        }
        return bestByUrl.values.sortedWith(::compareCandidates)
    }

    suspend fun executeFailover(
        failedHostUrl: String,
        failureCode: AuthFailureCode = AuthFailureCode.INVALID_TOKEN,
        unauthorizedHostUrls: Set<String> = emptySet(),
        savedHosts: List<ControlPlaneCandidate> = emptyList(),
        cachedMeshPeers: List<ControlPlaneCandidate> = emptyList(),
        probe: suspend (ControlPlaneCandidate) -> ControlPlaneProbeOutcome,
    ): ControlPlaneFailoverOutcome {
        val normFailed = normalizeHostUrl(failedHostUrl)
        val newlyUnauthorized = LinkedHashSet<String>()
        if (normFailed.isNotEmpty()) newlyUnauthorized.add(normFailed)

        val candidates = rankCandidates(
            failedHostUrl = failedHostUrl,
            unauthorizedHostUrls = unauthorizedHostUrls,
            savedHosts = savedHosts,
            cachedMeshPeers = cachedMeshPeers,
        )

        var lastCode = failureCode
        val orderedFailed = ArrayList<String>()
        if (normFailed.isNotEmpty()) orderedFailed.add(normFailed)

        for (candidate in candidates) {
            when (val res = probe(candidate)) {
                is ControlPlaneProbeOutcome.Healthy -> {
                    return ControlPlaneFailoverOutcome(
                        scope = UnauthorizedScope.HostScopedUnauthorized(
                            hostUrl = normFailed,
                            code = failureCode,
                            fallbackCandidate = candidate,
                        ),
                        selectedCandidate = candidate,
                        newlyUnauthorizedHostUrls = newlyUnauthorized,
                    )
                }

                is ControlPlaneProbeOutcome.Unauthorized -> {
                    newlyUnauthorized.add(candidate.normalizedUrl)
                    orderedFailed.add(candidate.normalizedUrl)
                    lastCode = res.code
                }

                is ControlPlaneProbeOutcome.Unreachable -> {
                    orderedFailed.add(candidate.normalizedUrl)
                }
            }
        }

        return ControlPlaneFailoverOutcome(
            scope = UnauthorizedScope.GlobalUnauthorized(
                failedHostUrls = orderedFailed,
                lastCode = lastCode,
            ),
            selectedCandidate = null,
            newlyUnauthorizedHostUrls = newlyUnauthorized,
        )
    }

    fun resolveHostReachability(
        hostUrl: String,
        unauthorizedHostUrls: Set<String>,
        peerOnline: Boolean,
    ): HostReachabilityState {
        val norm = normalizeHostUrl(hostUrl)
        if (norm.isNotEmpty() && unauthorizedHostUrls.any { normalizeHostUrl(it) == norm }) {
            return HostReachabilityState.AUTH_EXPIRED
        }
        return if (peerOnline) HostReachabilityState.ONLINE else HostReachabilityState.OFFLINE
    }

    private fun compareCandidates(a: ControlPlaneCandidate, b: ControlPlaneCandidate): Int {
        if (a.source.priority != b.source.priority) return a.source.priority.compareTo(b.source.priority)
        if (a.isRecentlyHealthy != b.isRecentlyHealthy) return if (a.isRecentlyHealthy) -1 else 1
        if (a.hasToken != b.hasToken) return if (a.hasToken) -1 else 1
        if (a.lastSuccessAtMs != b.lastSuccessAtMs) return b.lastSuccessAtMs.compareTo(a.lastSuccessAtMs)
        return a.normalizedUrl.compareTo(b.normalizedUrl)
    }
}

// -----------------------------------------------------------------------------
// Pairing Preflight Hard Gates (mirrors pebble-kit/mesh/pairing_preflight.go)
// -----------------------------------------------------------------------------

data class PairingNodeContext(
    val peerId: String = "",
    val meshId: String = "",
    val meshName: String = "",
    val meshSize: Int = 1,
    val peerCount: Int = 0,
    val pebbleLinked: Boolean? = null,
    val hostUrl: String = "",
) {
    val effectivePeerCount: Int
        get() = if (peerCount > 0) peerCount else maxOf(0, meshSize - 1)

    val effectiveMeshSize: Int
        get() = maxOf(1, maxOf(meshSize, if (peerCount > 0) peerCount + 1 else 1))

    val isNonEmptyMesh: Boolean
        get() = peerCount > 0 || meshSize > 1

    val isStandaloneHost: Boolean
        get() = pebbleLinked == false
}

data class PullPreflightOptions(
    val allowReplaceNonEmptyMesh: Boolean = false,
    val requireTargetPebbleLinked: Boolean = false,
    val allowEmptyTargetMeshId: Boolean = false,
    val allowSameMesh: Boolean = false,
)

class PairingPreflightException(
    val code: String,
    override val message: String,
    val requireConfirmation: Boolean = false,
    val targetPeerCount: Int = 0,
) : IllegalStateException(message)

object PairingPreflight {
    const val CODE_STANDALONE_PULL_UNSUPPORTED = "standalone_pull_unsupported"
    const val CODE_UNTRUSTED_MESH_ID = "untrusted_mesh_id"
    const val CODE_NON_EMPTY_MESH_SWITCH_BLOCKED = "non_empty_mesh_switch_blocked"
    const val CODE_SELF_PAIRING_BLOCKED = "self_pairing_blocked"
    const val CODE_ALREADY_SAME_MESH = "already_same_mesh"

    private val placeholders = setOf(
        "default", "unknown", "none", "null", "nil", "undefined", "n/a", "na", "standalone", "local",
    )

    fun isTrustedMeshId(raw: String): Boolean {
        val s = raw.trim()
        if (s.isEmpty() || s.length > 128) return false
        if (s == "." || s == ".." || s.contains("..") || s.contains('/') || s.contains('\\') || s.contains('\u0000')) {
            return false
        }
        if (s.any { it.code < 0x20 || it.code == 0x7f || it == ' ' || it == '\t' || it == '\r' || it == '\n' }) {
            return false
        }
        if (s.lowercase() in placeholders) return false
        return s.trim('.').isNotEmpty()
    }

    fun validatePullEnroll(
        local: PairingNodeContext,
        target: PairingNodeContext,
        options: PullPreflightOptions = PullPreflightOptions(),
    ): Result<Unit> {
        if (isSameNode(local, target)) {
            return Result.failure(
                PairingPreflightException(CODE_SELF_PAIRING_BLOCKED, "Cannot pull-enroll a node into itself"),
            )
        }
        if (target.isStandaloneHost) {
            return Result.failure(
                PairingPreflightException(
                    CODE_STANDALONE_PULL_UNSUPPORTED,
                    "Standalone host (pebbleLinked=false) cannot be pulled into a Pebble Mesh; link local Pebble first or connect directly",
                    targetPeerCount = target.effectivePeerCount,
                ),
            )
        }
        if (local.isStandaloneHost) {
            return Result.failure(
                PairingPreflightException(
                    CODE_STANDALONE_PULL_UNSUPPORTED,
                    "Standalone host (pebbleLinked=false) cannot initiate pullEnroll into a Pebble Mesh",
                ),
            )
        }
        if (options.requireTargetPebbleLinked && target.pebbleLinked != true) {
            return Result.failure(
                PairingPreflightException(
                    CODE_STANDALONE_PULL_UNSUPPORTED,
                    "Target host has not confirmed Pebble Mesh capability (pebbleLinked!=true)",
                ),
            )
        }
        val lm = local.meshId.trim()
        val tm = target.meshId.trim()
        if (!isTrustedMeshId(lm)) {
            return Result.failure(
                PairingPreflightException(CODE_UNTRUSTED_MESH_ID, "Source meshId is missing or untrusted; refusing pullEnroll"),
            )
        }
        if (tm.isEmpty()) {
            if (!options.allowEmptyTargetMeshId) {
                return Result.failure(
                    PairingPreflightException(CODE_UNTRUSTED_MESH_ID, "Target meshId is missing; refusing automatic pullEnroll"),
                )
            }
        } else if (!isTrustedMeshId(tm)) {
            return Result.failure(
                PairingPreflightException(CODE_UNTRUSTED_MESH_ID, "Target meshId is untrusted; refusing pullEnroll"),
            )
        }
        if (tm.isNotEmpty() && lm.equals(tm, ignoreCase = true)) {
            if (!options.allowSameMesh) {
                return Result.failure(
                    PairingPreflightException(CODE_ALREADY_SAME_MESH, "Source and target are already in the same mesh"),
                )
            }
            return Result.success(Unit)
        }
        if (target.isNonEmptyMesh && !options.allowReplaceNonEmptyMesh) {
            val pc = target.effectivePeerCount
            return Result.failure(
                PairingPreflightException(
                    code = CODE_NON_EMPTY_MESH_SWITCH_BLOCKED,
                    message = "Target node already belongs to a healthy mesh with $pc paired peer(s); explicit confirmation is required to switch",
                    requireConfirmation = true,
                    targetPeerCount = pc,
                ),
            )
        }
        return Result.success(Unit)
    }

    fun resolveDirection(local: PairingNodeContext, target: PairingNodeContext): PairingDirection {
        if (isSameNode(local, target)) return PairingDirection.SameMesh
        val lm = local.meshId.trim()
        val tm = target.meshId.trim()
        val localTrusted = isTrustedMeshId(lm)
        val targetTrusted = isTrustedMeshId(tm)
        if (localTrusted && targetTrusted && lm.equals(tm, ignoreCase = true)) {
            return PairingDirection.SameMesh
        }
        if (local.effectiveMeshSize <= 1) return PairingDirection.JoinTarget
        if (target.isStandaloneHost) return PairingDirection.JoinTarget
        if (local.isStandaloneHost || !localTrusted || !targetTrusted) return PairingDirection.Choose
        if (target.isNonEmptyMesh) return PairingDirection.Choose
        return PairingDirection.PullTarget
    }

    private fun isSameNode(local: PairingNodeContext, target: PairingNodeContext): Boolean {
        val lp = local.peerId.trim()
        val tp = target.peerId.trim()
        if (lp.isNotEmpty() && tp.isNotEmpty()) {
            return lp.equals(tp, ignoreCase = true)
        }
        val lh = ControlPlaneFailover.normalizeHostUrl(local.hostUrl)
        val th = ControlPlaneFailover.normalizeHostUrl(target.hostUrl)
        return lh.isNotEmpty() && th.isNotEmpty() && lh == th
    }
}
