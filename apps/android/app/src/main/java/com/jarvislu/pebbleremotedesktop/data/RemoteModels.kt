package com.jarvislu.pebbleremotedesktop.data

import com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n
import kotlinx.serialization.Serializable
import java.net.URI
import java.net.URLDecoder
import java.nio.charset.StandardCharsets

@Serializable
data class PermissionsSummary(
    val screenRecording: Boolean = false,
    val accessibility: Boolean = false,
)

@Serializable
data class DisplayInfo(
    val id: String = "main",
    val name: String = "Primary Display",
    val width: Int = 1440,
    val height: Int = 900,
    val primary: Boolean = true,
)

@Serializable
data class HostInfoResponse(
    val hostname: String = "",
    val os: String = "",
    val arch: String = "",
    val nodeId: String = "",
    val meshId: String = "",
    val meshName: String = "",
    val app: String = "",
    val version: String = "",
    val protocolVersion: Int = 0,
    val minClientProtocol: Int = 0,
    val pebbleLinked: Boolean = false,
    val localPebbleDetected: Boolean = false,
    val compat: UpdateCompatInfo? = null,
    val permissions: PermissionsSummary = PermissionsSummary(),
    val displays: List<DisplayInfo> = emptyList(),
) {
    val isMacOSHost: Boolean
        get() {
            val clean = os.trim().lowercase()
            return clean == "darwin" || clean == "macos" || clean == "osx"
        }

    val isLegacyOrProtocolDegraded: Boolean
        get() = hostname.isNotBlank() && (protocolVersion <= 0 || protocolVersion < 2)
}

@Serializable
data class DisplaysResponse(
    val displays: List<DisplayInfo> = emptyList(),
)

@Serializable
data class WsStatusMessage(
    val type: String = "",
    val connected: Boolean = false,
    val fps: Int = 0,
    val error: String = "",
    val permissionRequired: Boolean = false,
)

@Serializable
data class HidEventPayload(
    val type: String,
    val x: Double? = null,
    val y: Double? = null,
    val nx: Double? = null,
    val ny: Double? = null,
    val button: String? = null,
    val clickCount: Int? = null,
    val dx: Double? = null,
    val dy: Double? = null,
    val deltaX: Double? = null,
    val deltaY: Double? = null,
    val key: String? = null,
    val code: String? = null,
    val modifiers: List<String>? = null,
    val shift: Boolean? = null,
    val ctrl: Boolean? = null,
    val alt: Boolean? = null,
    val meta: Boolean? = null,
    val text: String? = null,
)

@Serializable
data class VaultItem(
    val id: String = "",
    val kind: String = "",
    val subtype: String = "",
    val subkind: String = "",
    val title: String = "",
    val subtitle: String = "",
    val username: String = "",
    val url: String = "",
    val hosts: List<String> = emptyList(),
    val envKeys: List<String> = emptyList(),
    val targetNodeId: String = "",
    val hasTotp: Boolean = false,
    val updatedAt: String = "",
    val sshPublicKey: String = "",
    val sshFingerprint: String = "",
    val sshAlgorithm: String = "",
    val sshHost: String = "",
    val sshPort: Int = 0,
    val otpType: String = "",
    val hasRecoveryCodes: Boolean = false,
    val passkeyRpId: String = "",
    val passkeyCredentialId: String = "",
    val cardBrand: String = "",
    val cardLast4: String = "",
    val cardExpMonth: Int = 0,
    val cardExpYear: Int = 0,
    val cardNickname: String = "",
    val billingAddressId: String = "",
    val hasCvv: Boolean = false,
    val bankName: String = "",
    val accountType: String = "",
    val accountLast4: String = "",
    val addrLabel: String = "",
    val addrCitySummary: String = "",
) {
    val resolvedSubtype: String get() = subtype.ifBlank { subkind }
}

@Serializable
data class VaultSecretPayload(
    val password: String = "",
    val env: Map<String, String> = emptyMap(),
    val privateKey: String = "",
    val passphrase: String = "",
    val totpSecret: String = "",
    val recoveryCodes: List<String> = emptyList(),
    val customFields: Map<String, String> = emptyMap(),
    val note: String = "",
)

@Serializable
data class VaultRevealedItem(
    val item: VaultItem? = null,
    val secret: VaultSecretPayload = VaultSecretPayload(),
    val totpCode: String = "",
    val totpRemainingSec: Int = 0,
)

@Serializable
data class VaultListResponse(
    val items: List<VaultItem> = emptyList(),
)

@Serializable
data class CreateVaultItemRequest(
    val kind: String,
    val subtype: String = "",
    val title: String,
    val username: String = "",
    val password: String? = null,
    val url: String = "",
    val hosts: List<String> = emptyList(),
    val targetNodeId: String = "",
    val totpSecret: String? = null,
)

@Serializable
data class UpdateVaultItemRequest(
    val title: String? = null,
    val username: String? = null,
    val password: String? = null,
    val url: String? = null,
    val hosts: List<String>? = null,
    val totpSecret: String? = null,
)

@Serializable
data class PermissionRequestPayload(
    val permission: String,
    val openSettings: Boolean = true,
)

@Serializable
data class SavedHost(
    val id: String = "",
    val name: String = "",
    val url: String = "",
    val addedAt: Long = 0L,
)

enum class ThemeMode(val wireValue: String, val label: String) {
    System("system", "System"),
    Light("light", "Light"),
    Dark("dark", "Dark");

    fun localizedLabel(): String = when (this) {
        System -> com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n.t("settings_theme_system", label)
        Light -> com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n.t("settings_theme_light", label)
        Dark -> com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n.t("settings_theme_dark", label)
    }

    companion object {
        fun fromWire(value: String?): ThemeMode =
            entries.firstOrNull { it.wireValue.equals(value, ignoreCase = true) } ?: System
    }
}

enum class QualityPreset(val wireValue: String, val label: String) {
    Auto("auto", "Auto"),
    Low("low", "Low"),
    Medium("medium", "Medium"),
    High("high", "High"),
    Ultra("ultra", "Ultra");

    companion object {
        fun fromWire(value: String?): QualityPreset =
            entries.firstOrNull { it.wireValue.equals(value, ignoreCase = true) } ?: Auto
    }
}

@Serializable
data class RemoteSettings(
    val defaultPreset: String = "auto",
    val defaultFps: Int = 60,
    val audioEnabled: Boolean = true,
    val curtainEnabled: Boolean = false,
    val allowPeerView: Boolean = true,
    val allowPeerControl: Boolean = true,
    val requireBiometricAutofill: Boolean = true,
    val clipboardClearSeconds: Int = 60,
)

@Serializable
data class LocalAppSettings(
    val defaultPreset: String = "auto",
    val defaultFps: Int = 60,
    val defaultTouchMode: String = "direct",
    val trackpadSensitivity: Float = 1.0f,
    val audioEnabled: Boolean = true,
    val curtainEnabled: Boolean = false,
    val requireBiometricLock: Boolean = true,
    val clipboardClearSeconds: Int = 60,
    val screenSecurityEnabled: Boolean = true,
    val themeMode: String = "system",
    val dynamicColorEnabled: Boolean = true,
    val language: String = "system",
) {
    fun toRemoteSettings(
        allowPeerView: Boolean = true,
        allowPeerControl: Boolean = true,
        requireBiometricAutofill: Boolean = true,
    ): RemoteSettings = RemoteSettings(
        defaultPreset = defaultPreset,
        defaultFps = defaultFps,
        audioEnabled = audioEnabled,
        curtainEnabled = curtainEnabled,
        allowPeerView = allowPeerView,
        allowPeerControl = allowPeerControl,
        requireBiometricAutofill = requireBiometricAutofill,
        clipboardClearSeconds = clipboardClearSeconds,
    )

    fun mergeRemote(remote: RemoteSettings): LocalAppSettings = copy(
        defaultPreset = QualityPreset.fromWire(remote.defaultPreset).wireValue,
        defaultFps = if (remote.defaultFps in listOf(15, 30, 60, 120)) remote.defaultFps else defaultFps,
        audioEnabled = remote.audioEnabled,
        curtainEnabled = remote.curtainEnabled,
        // Keep requireBiometricLock strictly local-only; never overwrite from remote /api/settings.
        clipboardClearSeconds = remote.clipboardClearSeconds.coerceAtLeast(0),
    )
}

@Serializable
data class HostDiagnostics(
    val app: String = "",
    val version: String = "",
    val hostname: String = "",
    val os: String = "",
    val arch: String = "",
    val uptimeSeconds: Long = 0L,
    val pebbleLinked: Boolean = false,
    val pebbleDaemonReachable: Boolean = false,
    val pairedPeerCount: Int = 0,
    val activeInviteCount: Int = 0,
    val vaultItemCount: Int = 0,
    val auditEventCount: Int = 0,
)

// =====================================================================
// Auto-Update & Compatibility Models
// =====================================================================

@Serializable
data class UpdateCompatInfo(
    val minClientVersion: String = "",
    val minHostVersion: String = "",
    val schemaVersion: Int = 0,
)

@Serializable
data class UpdateAsset(
    val name: String = "",
    val url: String = "",
    val sha256: String = "",
    val size: Long = 0L,
    val platform: String = "",
    val arch: String = "",
    val kind: String = "",
)

@Serializable
data class UpdateReleaseInfo(
    val version: String = "",
    val build: Int = 0,
    val tag: String = "",
    val notes: String = "",
    val publishedAt: String = "",
    val htmlUrl: String = "",
    val url: String = "",
    val assets: List<UpdateAsset> = emptyList(),
    val compat: UpdateCompatInfo? = null,
) {
    val resolvedHtmlUrl: String
        get() = htmlUrl.ifBlank { url }

    val displayTag: String
        get() = when {
            tag.isNotBlank() -> tag
            version.isNotBlank() -> if (version.startsWith("v", ignoreCase = true)) version else "v$version"
            else -> ""
        }
}

@Serializable
data class UpdateConfig(
    val autoCheck: Boolean = true,
    val autoApply: Boolean = false,
    val autoFollowPeers: Boolean = true,
    val channel: String = "stable",
    val interval: String = "6h",
)

@Serializable
data class UpdateConfigPatch(
    val autoCheck: Boolean? = null,
    val autoApply: Boolean? = null,
    val autoFollowPeers: Boolean? = null,
    val channel: String? = null,
    val interval: String? = null,
) {
    val isEmpty: Boolean
        get() = autoCheck == null && autoApply == null && autoFollowPeers == null && channel == null && interval == null
}

@Serializable
data class UpdateDrainInfo(
    val activeViewers: Int = 0,
    val activeControllers: Int = 0,
    val activeTurns: Int = 0,
    val deferred: Boolean = false,
    val reason: String? = null,
) {
    val total: Int
        get() = activeViewers + activeControllers + activeTurns
}

@Serializable
data class UpdateStatus(
    val currentVersion: String = "",
    val state: String = "idle",
    val hasUpdate: Boolean = false,
    val latest: UpdateReleaseInfo? = null,
    val checkedAt: String? = null,
    val error: String? = null,
    val errorCode: String? = null,
    val config: UpdateConfig = UpdateConfig(),
    val selfUpdateSupported: Boolean = false,
    val selfUpdateReason: String? = null,
    val installKind: String? = null,
    val progress: Int? = null,
    val drain: UpdateDrainInfo? = null,
) {
    val isApplying: Boolean
        get() = state in setOf(
            "downloading",
            "staging",
            "ready_to_install",
            "applying",
            "verifying",
            "waiting_idle",
            "draining",
            "restarting",
        )

    val isChecking: Boolean
        get() = state == "checking"
}

@Serializable
data class UpdateManifestPayload(
    val schemaVersion: Int = 0,
    val version: String = "",
    val tag: String = "",
    val notes: String = "",
    val htmlUrl: String = "",
    val url: String = "",
    val assets: List<UpdateAsset> = emptyList(),
    val latest: UpdateReleaseInfo? = null,
    val channels: Map<String, UpdateReleaseInfo> = emptyMap(),
    val compat: UpdateCompatInfo? = null,
) {
    /**
     * Resolves the best release entry matching [preferredChannel], supporting both
     * schemaVersion 1 (`channels.stable` / `channels.prerelease`) and legacy flat/`latest` manifests.
     */
    fun resolvedRelease(preferredChannel: String = "stable"): UpdateReleaseInfo? {
        if (channels.isNotEmpty()) {
            channels[preferredChannel]?.let { return it }
            channels["stable"]?.let { return it }
            channels.values.firstOrNull()?.let { return it }
        }
        latest?.let { return it }
        val ver = version.trim()
        if (ver.isNotEmpty()) {
            return UpdateReleaseInfo(
                version = ver,
                tag = tag,
                notes = notes,
                htmlUrl = htmlUrl.ifBlank { url },
                assets = assets,
                compat = compat,
            )
        }
        return null
    }
}

@Serializable
data class GitHubReleaseAsset(
    val name: String = "",
    val browser_download_url: String = "",
    val size: Long = 0L,
    val digest: String? = null,
)

@Serializable
data class GitHubLatestReleasePayload(
    val tag_name: String = "",
    val html_url: String = "",
    val body: String = "",
    val assets: List<GitHubReleaseAsset> = emptyList(),
) {
    fun toReleaseInfo(): UpdateReleaseInfo? {
        val rawTag = tag_name.trim()
        if (rawTag.isEmpty()) return null
        val ver = if (rawTag.startsWith("v") || rawTag.startsWith("V")) rawTag.substring(1) else rawTag
        val mappedAssets = assets.mapNotNull { asset ->
            val dlUrl = asset.browser_download_url.trim()
            if (dlUrl.isEmpty()) return@mapNotNull null
            val sha = asset.digest.orEmpty().trim().removePrefix("sha256:").removePrefix("SHA256:")
            val isApk = asset.name.endsWith(".apk", ignoreCase = true) || dlUrl.endsWith(".apk", ignoreCase = true)
            UpdateAsset(
                name = asset.name,
                url = dlUrl,
                sha256 = sha,
                size = asset.size,
                platform = if (isApk) "android" else "",
            )
        }
        return UpdateReleaseInfo(
            version = ver,
            tag = rawTag,
            notes = body.trim(),
            htmlUrl = html_url.trim(),
            assets = mappedAssets,
        )
    }
}

data class ClientUpdateInfo(
    val latestVersion: String = "",
    val minClientVersion: String = "",
    val hasUpdate: Boolean = false,
    val requiresUpgrade: Boolean = false,
    val notes: String = "",
    val htmlUrl: String = "",
    val apkAsset: UpdateAsset? = null,
    val checkedAtMs: Long = 0L,
    val error: String? = null,
)

fun isSemVerNewer(candidate: String, current: String): Boolean {
    data class Parsed(val maj: Int, val min: Int, val pat: Int, val pre: List<String>)
    fun parse(raw: String): Parsed? {
        var s = raw.trim()
        if (s.startsWith("v") || s.startsWith("V")) s = s.substring(1)
        if (s.isEmpty()) return null
        val plusIdx = s.indexOf('+')
        if (plusIdx >= 0) s = s.substring(0, plusIdx)
        val dashIdx = s.indexOf('-')
        val core: String
        val pre: List<String>
        if (dashIdx >= 0) {
            core = s.substring(0, dashIdx)
            val preRaw = s.substring(dashIdx + 1)
            if (preRaw.isEmpty()) return null
            pre = preRaw.split('.')
            if (pre.any { it.isEmpty() }) return null
        } else {
            core = s
            pre = emptyList()
        }
        val nums = core.split('.')
        if (nums.size != 3) return null
        val maj = nums[0].toIntOrNull() ?: return null
        val min = nums[1].toIntOrNull() ?: return null
        val pat = nums[2].toIntOrNull() ?: return null
        if (maj < 0 || min < 0 || pat < 0) return null
        return Parsed(maj, min, pat, pre)
    }

    val a = parse(candidate) ?: return false
    val b = parse(current) ?: return false
    if (a.maj != b.maj) return a.maj > b.maj
    if (a.min != b.min) return a.min > b.min
    if (a.pat != b.pat) return a.pat > b.pat
    if (a.pre.isEmpty() && b.pre.isEmpty()) return false
    if (a.pre.isEmpty() != b.pre.isEmpty()) return a.pre.isEmpty()
    val limit = minOf(a.pre.size, b.pre.size)
    for (i in 0 until limit) {
        val ai = a.pre[i]
        val bi = b.pre[i]
        if (ai == bi) continue
        val an = ai.toIntOrNull()
        val bn = bi.toIntOrNull()
        return when {
            an != null && bn != null -> an > bn
            an != null -> false
            bn != null -> true
            else -> ai > bi
        }
    }
    return a.pre.size > b.pre.size
}

fun isClientBelowMinimumVersion(current: String, minimum: String): Boolean {
    val cur = current.trim()
    val min = minimum.trim()
    if (cur.isEmpty() || min.isEmpty()) return false
    return isSemVerNewer(min, cur)
}

@Serializable
data class TotpResponse(
    val code: String = "",
    val remainingSec: Double = 30.0,
    val period: Int = 30,
)

@Serializable
data class FocusContext(
    val targetNodeId: String = "",
    val app: String = "",
    val bundleId: String = "",
    val windowTitle: String = "",
    val url: String = "",
    val focusedRole: String = "",
    val focusedSubrole: String = "",
    val isSecureField: Boolean = false,
    val probedAt: String = "",
)

@Serializable
data class AutofillProbeResponse(
    val focus: FocusContext = FocusContext(),
    val isSecureField: Boolean = false,
    val focusHash: String = "",
)

@Serializable
data class FillCandidate(
    val item: VaultItem? = null,
    val id: String = "",
    val title: String = "",
    val username: String = "",
    val kind: String = "",
    val score: Int = 0,
    val reason: String = "",
    val recommendedMode: String = "",
) {
    val resolvedItem: VaultItem
        get() = item ?: VaultItem(
            id = id,
            title = title,
            username = username,
            kind = kind,
        )
}

@Serializable
data class AutofillMatchPayload(
    val candidates: List<FillCandidate> = emptyList(),
    val ambiguous: Boolean = false,
)

@Serializable
data class AutofillMatchResponse(
    val focus: FocusContext = FocusContext(),
    val isSecureField: Boolean = false,
    val match: AutofillMatchPayload = AutofillMatchPayload(),
)

@Serializable
data class AutofillChallengeRequest(
    val itemId: String,
    val mode: String,
    val focus: FocusContext,
    val targetNodeId: String = "",
)

@Serializable
data class AutofillChallenge(
    val challengeId: String = "",
    val nonce: String = "",
    val itemId: String = "",
    val targetNodeId: String = "",
    val mode: String = "",
    val focusHash: String = "",
    val expiresAt: String = "",
)

@Serializable
data class AutofillChallengeResponse(
    val challenge: AutofillChallenge = AutofillChallenge(),
)

@Serializable
data class AutofillExecuteRequest(
    val challengeId: String,
    val nonce: String,
    val itemId: String,
    val targetNodeId: String = "",
    val mode: String,
    val confirmedBy: String = "android-operator",
    val submit: Boolean = false,
    val submitAfterFill: Boolean = false,
    val requireSecureField: Boolean? = null,
)

@Serializable
data class AutofillReceipt(
    val auditId: String = "",
    val receiptId: String = "",
    val clipboardTouched: Boolean = false,
    val injectedFields: List<String> = emptyList(),
    val stepsExecuted: Int = 0,
)

@Serializable
data class AutofillExecuteResult(
    val ok: Boolean = false,
    val success: Boolean = false,
    val error: String = "",
    val errorMessage: String = "",
    val receipt: AutofillReceipt? = null,
) {
    val isOk: Boolean get() = ok || success
    val resolvedError: String get() = errorMessage.ifBlank { error }
}

@Serializable
data class AutofillExecuteResponse(
    val result: AutofillExecuteResult = AutofillExecuteResult(),
)

@Serializable
data class AuditEvent(
    val id: String = "",
    val action: String = "",
    val outcome: String = "",
    val itemId: String = "",
    val mode: String = "",
    val reason: String = "",
    val clipboardTouched: Boolean = false,
    val injectedFields: List<String> = emptyList(),
    val occurredAt: String = "",
    val executedAt: String = "",
    val timestamp: String = "",
) {
    val resolvedTimestamp: String
        get() = occurredAt.ifBlank { executedAt.ifBlank { timestamp } }
}

@Serializable
data class AuditListResponse(
    val events: List<AuditEvent> = emptyList(),
)

enum class FillModeOption(val wireValue: String, val label: String, val shortLabel: String) {
    PasswordOnly("password_only", "Password Only", "Password"),
    UserPass("user_pass", "Username + Password", "User + Pass"),
    UserPassTotp("user_pass_totp", "Username + Password + TOTP", "User + Pass + 2FA"),
    TotpOnly("totp_only", "TOTP Only", "TOTP Only");

    companion object {
        fun fromWire(value: String?): FillModeOption =
            entries.firstOrNull { it.wireValue == value } ?: UserPass
    }
}

data class HostPreset(
    val name: String,
    val url: String,
    val subtitle: String,
)

@Serializable
data class MeshInvite(
    val id: String = "",
    val uri: String = "",
    val hostUrl: String = "",
    val peerId: String = "",
    val hostname: String = "",
    val createdAt: String = "",
    val expiresAt: String = "",
    val ttlSeconds: Int = 0,
    val maxUses: Int = 1,
    val usedCount: Int = 0,
)

@Serializable
data class MeshInviteResponse(
    val invite: MeshInvite = MeshInvite(),
)

@Serializable
data class MeshPeer(
    val id: String = "",
    val peerId: String = "",
    val deviceName: String = "",
    val os: String = "",
    val arch: String = "",
    val online: Boolean = false,
    val isSelf: Boolean = false,
    val hostUrl: String = "",
    val desktopTarget: String = "",
    val source: String = "",
    val allowPeerView: Boolean = false,
    val allowPeerControl: Boolean = false,
    val joinedAt: String = "",
    val lastSeenAt: String = "",
) {
    val canonicalId: String
        get() = peerId.ifBlank { id }.trim()

    val displayName: String
        get() = cleanDeviceLabel(
            deviceName.ifBlank { peerId.ifBlank { id.ifBlank { "Mesh Computer" } } },
        )

    val osBadge: String
        get() = formatOsBadge(os)

    val resolvedDesktopTarget: String
        get() = desktopTarget.trim().ifBlank {
            canonicalId.takeIf { it.isNotBlank() }?.let { cid ->
                if (cid.startsWith("host:", ignoreCase = true)) cid else "host:$cid"
            }.orEmpty()
        }

    val normalizedHostUrl: String
        get() = normalizeMeshHostUrl(hostUrl)

    val isMobileOnlyPeer: Boolean
        get() {
            val osLower = os.trim().lowercase()
            val isMobileOs = osLower == "android" || osLower == "ios"
            return isMobileOs && hostUrl.isBlank() && desktopTarget.isBlank()
        }
}

private val PEER_ID_TAIL_REGEX = Regex("-[0-9a-fA-F]{4,}$")

fun cleanDeviceLabel(raw: String): String {
    var s = raw.trim()
    if (s.startsWith("host:", ignoreCase = true)) {
        s = s.substringAfter(':').trim()
    }
    while (s.endsWith(".local.", ignoreCase = true) || s.endsWith(".local", ignoreCase = true)) {
        s = if (s.endsWith(".local.", ignoreCase = true)) {
            s.dropLast(7).trim()
        } else {
            s.dropLast(6).trim()
        }
    }
    if (s.endsWith(".")) {
        s = s.dropLast(1).trim()
    }
    while (true) {
        val match = PEER_ID_TAIL_REGEX.find(s) ?: break
        val candidate = s.substring(0, match.range.first).trim()
        if (candidate.isEmpty()) break
        val tail = match.value.drop(1)
        val hasDigit = tail.any { it.isDigit() }
        val isPureLongHex = tail.length >= 6 && tail.all { it in '0'..'9' || it in 'a'..'f' || it in 'A'..'F' }
        if (!hasDigit && !isPureLongHex) break
        s = candidate
    }
    return s.ifBlank { "Mesh Computer" }
}

fun formatOsBadge(os: String): String {
    val clean = os.trim().lowercase()
    return when {
        clean.isBlank() -> ""
        clean == "darwin" || clean == "macos" || clean == "osx" -> "macOS"
        clean == "linux" -> "Linux"
        clean == "windows" || clean == "win32" || clean == "win" -> "Windows"
        clean == "android" -> "Android"
        clean == "ios" -> "iOS"
        else -> clean.replaceFirstChar { it.uppercase() }
    }
}

const val CANONICAL_MESH_URL_PREFIX = "pebble://mesh/"
const val LEGACY_MESH_URL_PREFIX = "mesh://"
const val LEGACY_TAILCAT_URL_PREFIX = "tailcat://"

fun isAnyMeshUrl(raw: String): Boolean {
    val trimmed = raw.trim()
    return trimmed.startsWith(CANONICAL_MESH_URL_PREFIX, ignoreCase = true) ||
        trimmed.startsWith(LEGACY_MESH_URL_PREFIX, ignoreCase = true)
}

fun isLegacyMeshOrTailcatPrefix(raw: String): Boolean {
    val trimmed = raw.trim()
    return trimmed.startsWith(LEGACY_MESH_URL_PREFIX, ignoreCase = true) ||
        trimmed.startsWith(LEGACY_TAILCAT_URL_PREFIX, ignoreCase = true)
}

fun stripMeshSchemePrefix(raw: String): String? {
    val trimmed = raw.trim()
    return when {
        trimmed.startsWith(CANONICAL_MESH_URL_PREFIX, ignoreCase = true) ->
            trimmed.substring(CANONICAL_MESH_URL_PREFIX.length)
        trimmed.startsWith(LEGACY_MESH_URL_PREFIX, ignoreCase = true) ->
            trimmed.substring(LEGACY_MESH_URL_PREFIX.length)
        else -> null
    }
}

fun canonicalizeMeshUrl(raw: String): String {
    val trimmed = raw.trim()
    if (trimmed.startsWith(CANONICAL_MESH_URL_PREFIX, ignoreCase = true)) {
        return CANONICAL_MESH_URL_PREFIX + trimmed.substring(CANONICAL_MESH_URL_PREFIX.length)
    }
    if (trimmed.startsWith(LEGACY_MESH_URL_PREFIX, ignoreCase = true)) {
        return CANONICAL_MESH_URL_PREFIX + trimmed.substring(LEGACY_MESH_URL_PREFIX.length)
    }
    return trimmed
}

private fun isPrivateLanHostPort(hostPort: String): Boolean {
    val trimmed = hostPort.trim()
    if (trimmed.isEmpty()) return false
    val host = if (trimmed.startsWith("[")) {
        trimmed.substringAfter("[").substringBefore("]").lowercase()
    } else {
        val lastColon = trimmed.lastIndexOf(':')
        if (lastColon > 0 && trimmed.indexOf(':') == lastColon) {
            trimmed.substring(0, lastColon).lowercase()
        } else {
            trimmed.lowercase()
        }
    }
    if (host.startsWith("10.") || host.startsWith("192.168.") || host.startsWith("127.") ||
        host.startsWith("169.254.") || host.startsWith("100.") || host == "localhost" || host.endsWith(".local")
    ) {
        return true
    }
    if (host.startsWith("172.")) {
        val second = host.split('.').getOrNull(1)?.toIntOrNull()
        if (second != null && second in 16..31) return true
    }
    if (host == "::1" || host.startsWith("fe80:") || host.startsWith("fc") || host.startsWith("fd")) {
        return true
    }
    return false
}

fun hasRemoteMeshEndpoint(raw: String): Boolean {
    val body = stripMeshSchemePrefix(raw) ?: return false
    val qIdx = body.indexOf('?')
    val authority = (if (qIdx >= 0) body.substring(0, qIdx) else body).substringBefore('/')
    val query = if (qIdx >= 0) body.substring(qIdx + 1) else ""
    val atIdx = authority.indexOf('@')
    if (atIdx >= 0) {
        val primaryHost = authority.substring(atIdx + 1).trim()
        if (primaryHost.isNotEmpty() && !isPrivateLanHostPort(primaryHost)) {
            return true
        }
    }
    if (query.isEmpty()) return false
    for (part in query.split('&')) {
        val eq = part.indexOf('=')
        if (eq <= 0) continue
        val key = URLDecoder.decode(part.substring(0, eq), StandardCharsets.UTF_8.name()).lowercase()
        val value = URLDecoder.decode(part.substring(eq + 1), StandardCharsets.UTF_8.name()).trim()
        if (value.isEmpty()) continue
        if (key == "relay" || key == "tailcat") return true
        if (key == "addr" && !isPrivateLanHostPort(value)) return true
    }
    return false
}

fun preferredUpgradedMeshAddress(
    currentAddress: String,
    meshEntryLinks: List<String> = emptyList(),
    directMeshLink: String? = null,
): String? {
    val trimmed = currentAddress.trim()
    if (!isLegacyMeshOrTailcatPrefix(trimmed)) return null

    val currentIsTailcat = trimmed.startsWith(LEGACY_TAILCAT_URL_PREFIX, ignoreCase = true)
    val currentHasRemote = currentIsTailcat || hasRemoteMeshEndpoint(trimmed)

    val candidates = buildList {
        if (!directMeshLink.isNullOrBlank()) add(directMeshLink.trim())
        addAll(meshEntryLinks.map { it.trim() })
    }.filter { isAnyMeshUrl(it) }.map { canonicalizeMeshUrl(it) }.distinct()

    if (currentHasRemote) {
        candidates.firstOrNull { hasRemoteMeshEndpoint(it) }?.let { return it }
        return if (!currentIsTailcat) canonicalizeMeshUrl(trimmed) else null
    }
    return candidates.firstOrNull() ?: canonicalizeMeshUrl(trimmed)
}

fun normalizeMeshHostUrl(raw: String): String {
    val trimmed = raw.trim().trimEnd('/')
    if (trimmed.isEmpty()) return ""
    if (trimmed.startsWith(CANONICAL_MESH_URL_PREFIX, ignoreCase = true)) {
        return CANONICAL_MESH_URL_PREFIX + trimmed.substring(CANONICAL_MESH_URL_PREFIX.length)
    }
    if (trimmed.startsWith(LEGACY_MESH_URL_PREFIX, ignoreCase = true) ||
        trimmed.startsWith(LEGACY_TAILCAT_URL_PREFIX, ignoreCase = true)
    ) {
        return trimmed
    }
    return if (trimmed.startsWith("http://", ignoreCase = true) ||
        trimmed.startsWith("https://", ignoreCase = true)
    ) {
        trimmed
    } else {
        "http://$trimmed"
    }
}

fun filterSyncedMeshComputers(
    peers: List<MeshPeer>,
    activeHostUrl: String,
    activeNodeId: String = "",
    localPeerId: String = "",
): List<MeshPeer> {
    val normActiveUrl = normalizeMeshHostUrl(activeHostUrl)
    val normActiveNode = activeNodeId.trim()
    val normLocalPeer = localPeerId.trim()

    val candidates = peers.filter { peer ->
        if (peer.isSelf) return@filter false
        if (peer.isMobileOnlyPeer) return@filter false

        val peerId = peer.peerId.trim()
        val id = peer.id.trim()
        val peerUrl = peer.normalizedHostUrl

        if (normLocalPeer.isNotEmpty() &&
            (peerId.equals(normLocalPeer, ignoreCase = true) || id.equals(normLocalPeer, ignoreCase = true))
        ) {
            return@filter false
        }
        if (normActiveNode.isNotEmpty() &&
            (peerId.equals(normActiveNode, ignoreCase = true) || id.equals(normActiveNode, ignoreCase = true))
        ) {
            return@filter false
        }
        if (normActiveUrl.isNotEmpty() && peerUrl.isNotEmpty() &&
            peerUrl.equals(normActiveUrl, ignoreCase = true)
        ) {
            return@filter false
        }
        true
    }

    val seenIds = mutableSetOf<String>()
    val seenUrls = mutableSetOf<String>()
    val sorted = candidates.sortedWith(
        compareByDescending<MeshPeer> { it.online }
            .thenByDescending { it.normalizedHostUrl.isNotEmpty() }
            .thenBy { it.displayName.lowercase() },
    )
    return buildList {
        for (peer in sorted) {
            val idKeys = listOf(peer.id.trim().lowercase(), peer.peerId.trim().lowercase())
                .filter { it.isNotEmpty() }
            val urlKey = peer.normalizedHostUrl.lowercase()

            if (idKeys.any { it in seenIds }) continue
            if (urlKey.isNotEmpty() && urlKey in seenUrls) continue

            seenIds.addAll(idKeys)
            if (urlKey.isNotEmpty()) seenUrls.add(urlKey)
            add(peer)
        }
    }
}

@Serializable
data class MeshPeersResponse(
    val peers: List<MeshPeer> = emptyList(),
    val degraded: Boolean = false,
    val pebbleDaemonUnreachable: Boolean = false,
    val syncError: String? = null,
)

@Serializable
data class MeshJoinRequest(
    val inviteId: String,
    val token: String,
    val deviceName: String,
    val os: String = "android",
    val arch: String = "",
    val peerId: String = "",
)

@Serializable
data class MeshJoinBootstrap(
    val meshId: String = "",
    val inviterPeerId: String = "",
    val inviterName: String = "",
    val hostUrl: String = "",
    val sessionToken: String = "",
    val role: String = "",
    val peers: List<MeshPeer> = emptyList(),
)

@Serializable
data class MeshJoinResponse(
    val status: String = "",
    val requestId: String = "",
    val sasCode: String = "",
    val pollNonce: String = "",
    val expiresAt: String = "",
    val bootstrap: MeshJoinBootstrap? = null,
)

@Serializable
data class MeshRevokeResponse(
    val ok: Boolean = false,
)

enum class PairingDirection(val wireValue: String) {
    SameMesh("same_mesh"),
    JoinTarget("join_target"),
    PullTarget("pull_target"),
    Choose("choose"),
}

/**
 * Decides automatic pairing direction from both sides' Mesh identity and peer counts
 * (matches pebble-kit ResolvePairingDirection).
 */
fun resolvePairingDirection(
    localMeshId: String,
    localMeshSize: Int,
    targetMeshId: String,
    targetMeshSize: Int,
): PairingDirection {
    val lm = localMeshId.trim()
    val tm = targetMeshId.trim()
    if (lm.isNotEmpty() && tm.isNotEmpty() && lm.equals(tm, ignoreCase = true)) {
        return PairingDirection.SameMesh
    }
    val lSize = maxOf(1, localMeshSize)
    val tSize = maxOf(1, targetMeshSize)
    if (lSize <= 1) {
        return PairingDirection.JoinTarget
    }
    if (tSize <= 1) {
        return PairingDirection.PullTarget
    }
    return PairingDirection.Choose
}

data class ParsedPairingUri(
    val rawUri: String,
    val hostUrl: String,
    val token: String,
    val peerId: String,
    val hostname: String,
    val inviteId: String,
    val meshId: String = "",
    val meshSize: Int = 1,
    val peerCount: Int? = null,
    val pebbleLinked: Boolean? = null,
    val addrs: List<String> = emptyList(),
    val relay: String = "",
    val tailcat: String = "",
) {
    companion object {
        private fun parseOptionalBool(raw: String?): Boolean? = when (raw?.trim()?.lowercase()) {
            "1", "true", "yes" -> true
            "0", "false", "no" -> false
            else -> null
        }

        fun parse(raw: String): Result<ParsedPairingUri> {
            val trimmed = raw.trim()
            if (trimmed.isEmpty()) {
                return Result.failure(IllegalArgumentException(PebbleI18n.t("android_pair_err_empty", "Enter or paste a pebble://pair invite link")))
            }
            val uri = try {
                URI(trimmed)
            } catch (_: Exception) {
                return Result.failure(IllegalArgumentException(PebbleI18n.t("android_pair_err_invalid_uri", "Invalid link format; check the full URI")))
            }
            val scheme = uri.scheme?.lowercase().orEmpty()
            val hostAction = uri.host?.lowercase().orEmpty()
            val isPairAction = (scheme == "pebble" || scheme == "pebble-remote" || scheme == "pebble-mesh") && hostAction == "pair"
            val isJoinAction = (scheme == "pebble" || scheme == "bothub" || scheme == "pebble-mesh") && hostAction == "join"
            if (!isPairAction && !isJoinAction) {
                return Result.failure(IllegalArgumentException(PebbleI18n.t("android_pair_err_invalid_scheme", "Link must start with pebble://pair? or pebble://join?")))
            }

            val rawQuery = uri.rawQuery.orEmpty()
            if (rawQuery.isBlank()) {
                return Result.failure(IllegalArgumentException(PebbleI18n.t("android_pair_err_missing_params", "Missing pairing parameters")))
            }

            val params = mutableMapOf<String, String>()
            for (part in rawQuery.split('&')) {
                if (part.isEmpty()) continue
                val idx = part.indexOf('=')
                if (idx <= 0) continue
                val key = URLDecoder.decode(part.substring(0, idx), StandardCharsets.UTF_8.name()).lowercase()
                val value = URLDecoder.decode(part.substring(idx + 1), StandardCharsets.UTF_8.name())
                params[key] = value.trim()
            }

            if (isJoinAction) {
                val peerId = (params["p"] ?: params["peer"]).orEmpty()
                val token = (params["t"] ?: params["token"]).orEmpty()
                val addrs = (params["a"] ?: params["addr"]).orEmpty()
                    .split(',')
                    .map { it.trim() }
                    .filter { it.isNotEmpty() }
                val relay = (params["r"] ?: params["relay"]).orEmpty()
                val tailcat = (params["tc"] ?: params["tailcat"]).orEmpty()
                val rawHost = addrs.firstOrNull().orEmpty()
                val hostname = (params["n"] ?: params["name"]).orEmpty()
                val meshId = (params["m"] ?: params["mesh"]).orEmpty()
                val rawSize = (params["s"] ?: params["size"]).orEmpty()
                val meshSize = maxOf(1, rawSize.toIntOrNull() ?: 1)
                val peerCount = (params["pc"] ?: params["peercount"])?.toIntOrNull()?.takeIf { it >= 0 }
                val pebbleLinked = parseOptionalBool(params["pl"] ?: params["pebblelinked"])
                if (peerId.isBlank()) {
                    return Result.failure(IllegalArgumentException(PebbleI18n.t("android_pair_err_missing_peer_id", "Missing required parameter: p (peerId)")))
                }
                val provisional = ParsedPairingUri(
                    rawUri = trimmed,
                    hostUrl = "",
                    token = token,
                    peerId = peerId,
                    hostname = hostname.ifBlank { peerId.take(12) },
                    inviteId = "",
                    meshId = meshId,
                    meshSize = meshSize,
                    peerCount = peerCount,
                    pebbleLinked = pebbleLinked,
                    addrs = addrs,
                    relay = relay,
                    tailcat = tailcat,
                )
                val normalizedHost = if (rawHost.isNotBlank()) {
                    if (rawHost.startsWith("http://", ignoreCase = true) || rawHost.startsWith("https://", ignoreCase = true)) {
                        rawHost.trimEnd('/')
                    } else {
                        "http://${rawHost.trimEnd('/')}"
                    }
                } else {
                    PebbleTunnel.buildCandidateLinks(provisional).firstOrNull().orEmpty()
                }
                return Result.success(provisional.copy(hostUrl = normalizedHost))
            }

            val rawHost = params["host"].orEmpty()
            val token = params["token"].orEmpty()
            val peerId = params["peer"].orEmpty()
            val hostname = params["name"].orEmpty()
            val inviteId = params["invite"].orEmpty()
            val meshId = (params["mesh"] ?: params["m"]).orEmpty()
            val rawSize = (params["size"] ?: params["s"]).orEmpty()
            val meshSize = maxOf(1, rawSize.toIntOrNull() ?: 1)
            val peerCount = (params["pc"] ?: params["peercount"])?.toIntOrNull()?.takeIf { it >= 0 }
            val pebbleLinked = parseOptionalBool(params["pl"] ?: params["pebblelinked"])

            if (rawHost.isBlank()) {
                return Result.failure(IllegalArgumentException(PebbleI18n.t("android_pair_err_missing_host", "Missing required parameter: host")))
            }
            val normalizedHost = if (rawHost.startsWith("http://", ignoreCase = true) ||
                rawHost.startsWith("https://", ignoreCase = true)
            ) {
                rawHost.trimEnd('/')
            } else {
                "http://${rawHost.trimEnd('/')}"
            }
            val hostCheck = runCatching { URI(normalizedHost) }.getOrNull()
            if (hostCheck == null || hostCheck.host.isNullOrBlank()) {
                return Result.failure(IllegalArgumentException("${PebbleI18n.t("android_pair_err_invalid_host", "Invalid host address:")} $rawHost"))
            }

            if (token.isBlank() && inviteId.isBlank()) {
                return Result.failure(IllegalArgumentException(PebbleI18n.t("android_pair_err_missing_token", "Missing required parameter: token or invite")))
            }

            return Result.success(
                ParsedPairingUri(
                    rawUri = trimmed,
                    hostUrl = normalizedHost,
                    token = token,
                    peerId = peerId,
                    hostname = hostname.ifBlank { hostCheck.host.orEmpty() },
                    inviteId = inviteId,
                    meshId = meshId,
                    meshSize = meshSize,
                    peerCount = peerCount,
                    pebbleLinked = pebbleLinked,
                ),
            )
        }
    }
}

@Serializable
data class TerminalTarget(
    val id: String = "local",
    val name: String = "",
    val local: Boolean = false,
    val hostId: String = "",
    val os: String = "",
    val arch: String = "",
    val online: Boolean = true,
    val kind: String = "",
    val hostUrl: String = "",
)

@Serializable
data class TerminalTargetsResponse(
    val targets: List<TerminalTarget> = emptyList(),
)

@Serializable
data class TerminalSessionInfo(
    val id: String = "",
    val botId: String = "",
    val title: String = "",
    val target: String = "local",
    val targetName: String = "",
    val cwd: String = "",
    val shell: String = "",
    val status: String = "running",
    val exitCode: Int? = null,
    val cols: Int = 120,
    val rows: Int = 36,
    val createdAt: String = "",
    val lastActivityAt: String = "",
) {
    val hostDisplayLabel: String
        get() = targetName.trim().ifEmpty {
            if (target.isNotBlank() && !target.equals("local", ignoreCase = true)) target else "This Device"
        }
}

@Serializable
data class TerminalListResponse(
    val terminals: List<TerminalSessionInfo> = emptyList(),
)

@Serializable
data class TerminalCreateRequest(
    val target: String = "local",
    val targetName: String? = null,
    val cols: Int = 120,
    val rows: Int = 36,
)
