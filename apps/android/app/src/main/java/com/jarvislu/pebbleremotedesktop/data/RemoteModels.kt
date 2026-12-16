package com.jarvislu.pebbleremotedesktop.data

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
    val permissions: PermissionsSummary = PermissionsSummary(),
    val displays: List<DisplayInfo> = emptyList(),
)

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
    val username: String = "",
    val url: String = "",
    val hosts: List<String> = emptyList(),
    val targetNodeId: String = "",
    val hasTotp: Boolean = false,
    val updatedAt: String = "",
) {
    val resolvedSubtype: String get() = subtype.ifBlank { subkind }
}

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
    val joinedAt: String = "",
    val lastSeenAt: String = "",
)

@Serializable
data class MeshPeersResponse(
    val peers: List<MeshPeer> = emptyList(),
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
    val bootstrap: MeshJoinBootstrap = MeshJoinBootstrap(),
)

@Serializable
data class MeshRevokeResponse(
    val ok: Boolean = false,
)

data class ParsedPairingUri(
    val rawUri: String,
    val hostUrl: String,
    val token: String,
    val peerId: String,
    val hostname: String,
    val inviteId: String,
) {
    companion object {
        fun parse(raw: String): Result<ParsedPairingUri> {
            val trimmed = raw.trim()
            if (trimmed.isEmpty()) {
                return Result.failure(IllegalArgumentException("请输入或粘贴 pebble://pair 组网链接"))
            }
            val uri = try {
                URI(trimmed)
            } catch (_: Exception) {
                return Result.failure(IllegalArgumentException("链接格式无效，请检查完整 URI"))
            }
            if (!"pebble".equals(uri.scheme, ignoreCase = true) ||
                !"pair".equals(uri.host, ignoreCase = true)
            ) {
                return Result.failure(IllegalArgumentException("链接必须以 pebble://pair? 开头"))
            }

            val rawQuery = uri.rawQuery.orEmpty()
            if (rawQuery.isBlank()) {
                return Result.failure(IllegalArgumentException("缺少配对参数"))
            }

            val params = mutableMapOf<String, String>()
            for (part in rawQuery.split('&')) {
                if (part.isEmpty()) continue
                val idx = part.indexOf('=')
                if (idx <= 0) continue
                val key = URLDecoder.decode(part.substring(0, idx), StandardCharsets.UTF_8.name())
                val value = URLDecoder.decode(part.substring(idx + 1), StandardCharsets.UTF_8.name())
                params[key] = value.trim()
            }

            val rawHost = params["host"].orEmpty()
            val token = params["token"].orEmpty()
            val peerId = params["peer"].orEmpty()
            val hostname = params["name"].orEmpty()
            val inviteId = params["invite"].orEmpty()

            if (rawHost.isBlank()) {
                return Result.failure(IllegalArgumentException("缺少必需参数: host"))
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
                return Result.failure(IllegalArgumentException("host 地址无效: $rawHost"))
            }

            if (token.isBlank()) {
                return Result.failure(IllegalArgumentException("缺少必需参数: token"))
            }
            if (inviteId.isBlank()) {
                return Result.failure(IllegalArgumentException("缺少必需参数: invite"))
            }

            return Result.success(
                ParsedPairingUri(
                    rawUri = trimmed,
                    hostUrl = normalizedHost,
                    token = token,
                    peerId = peerId,
                    hostname = hostname.ifBlank { hostCheck.host.orEmpty() },
                    inviteId = inviteId,
                ),
            )
        }
    }
}
