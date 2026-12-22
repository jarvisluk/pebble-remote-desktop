package com.jarvislu.pebbleremotedesktop.data

import com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import java.time.Instant

enum class GuestPermissionMode(val wireValue: String) {
    VIEW_ONLY("view_only"),
    FULL_CONTROL("full_control");

    val allowInput: Boolean
        get() = this == FULL_CONTROL

    companion object {
        val DEFAULT: GuestPermissionMode = VIEW_ONLY

        fun fromAllowInput(allowInput: Boolean?): GuestPermissionMode =
            if (allowInput == true) FULL_CONTROL else VIEW_ONLY
    }
}

enum class GuestSessionState(val wireValue: String) {
    IDLE("idle"),
    WAITING("waiting"),
    PENDING_APPROVAL("pending_approval"),
    ACTIVE("active"),
    PAUSED("paused"),
    PREEMPTED("preempted"),
    ENDED("ended");

    val isLiveSession: Boolean
        get() = this == WAITING ||
            this == PENDING_APPROVAL ||
            this == ACTIVE ||
            this == PAUSED ||
            this == PREEMPTED

    val isSecurityBarVisible: Boolean
        get() = this == ACTIVE || this == PAUSED || this == PREEMPTED

    companion object {
        fun fromRaw(raw: GuestSessionResponse): GuestSessionState {
            return when (raw.state.trim().lowercase()) {
                "waiting" -> WAITING
                "handshaking", "pending_approval" -> PENDING_APPROVAL
                "paused_input", "paused" -> PAUSED
                "blackout" -> if (raw.pausedInput) PAUSED else ACTIVE
                "active" -> if (raw.ownerPriorityPreempted) PREEMPTED else ACTIVE
                "preempted" -> PREEMPTED
                "closed", "ended" -> ENDED
                else -> IDLE
            }
        }
    }
}

@Serializable
data class GuestCapabilities(
    val view: Boolean = true,
    @SerialName("allow_input")
    val allowInput: Boolean = false,
    @SerialName("allow_clipboard")
    val allowClipboard: Boolean = false,
    @SerialName("allow_audio")
    val allowAudio: Boolean = false,
    @SerialName("relay_only")
    val relayOnly: Boolean = false,
    val mask: Int = 0,
) {
    val permissionMode: GuestPermissionMode
        get() = GuestPermissionMode.fromAllowInput(allowInput)
}

@Serializable
data class GuestSessionResponse(
    @SerialName("session_id")
    val sessionId: String = "",
    val state: String = "idle",
    @SerialName("assist_code")
    val assistCode: String = "",
    @SerialName("formatted_code")
    val formattedCode: String = "",
    @SerialName("invite_url")
    val inviteUrl: String = "",
    @SerialName("sas_code")
    val sasCode: String = "",
    @SerialName("formatted_sas")
    val formattedSas: String = "",
    val capabilities: GuestCapabilities = GuestCapabilities(),
    @SerialName("expires_at")
    val expiresAt: String = "",
    @SerialName("ttl_sec")
    val ttlSec: Int = 0,
    @SerialName("remaining_sec")
    val remainingSec: Int = 0,
    @SerialName("paused_input")
    val pausedInput: Boolean = false,
    @SerialName("screen_blackout")
    val screenBlackout: Boolean = false,
    @SerialName("owner_priority_preempted")
    val ownerPriorityPreempted: Boolean = false,
    val killed: Boolean = false,
    val code: String = "",
    val error: String = "",
) {
    val mappedState: GuestSessionState
        get() = GuestSessionState.fromRaw(this)

    val permissionMode: GuestPermissionMode
        get() = capabilities.permissionMode

    val displayAssistCode: String
        get() = formattedCode.ifBlank { formatGuestCode9(assistCode) }

    val displaySasCode: String
        get() = formattedSas.ifBlank { formatGuestSas6(sasCode) }

    val isPausedEffective: Boolean
        get() = pausedInput || mappedState == GuestSessionState.PAUSED

    val isPreemptedEffective: Boolean
        get() = ownerPriorityPreempted || mappedState == GuestSessionState.PREEMPTED

    val isBlackoutEffective: Boolean
        get() = screenBlackout || state.equals("blackout", ignoreCase = true)

    fun toDomainSession(): GuestSession? {
        val st = mappedState
        if (sessionId.isBlank() || st == GuestSessionState.IDLE || st == GuestSessionState.ENDED) {
            return null
        }
        return GuestSession(
            sessionId = sessionId,
            state = st,
            assistCode = assistCode.ifBlank { normalizeGuestCode9(formattedCode) },
            formattedCode = displayAssistCode,
            inviteUrl = inviteUrl,
            sasCode = sasCode.ifBlank { formattedSas.replace(" ", "") },
            formattedSas = displaySasCode,
            capabilities = capabilities,
            expiresAt = expiresAt,
            ttlSec = if (ttlSec > 0) ttlSec else remainingSec,
            remainingSec = remainingSec.coerceAtLeast(0),
            pausedInput = isPausedEffective,
            screenBlackout = isBlackoutEffective,
            ownerPriorityPreempted = isPreemptedEffective,
            killed = killed,
            code = code,
            error = error,
        )
    }
}

data class GuestSession(
    val sessionId: String,
    val state: GuestSessionState,
    val assistCode: String = "",
    val formattedCode: String = "",
    val inviteUrl: String = "",
    val sasCode: String = "",
    val formattedSas: String = "",
    val capabilities: GuestCapabilities = GuestCapabilities(),
    val expiresAt: String = "",
    val ttlSec: Int = 0,
    val remainingSec: Int = 0,
    val pausedInput: Boolean = false,
    val screenBlackout: Boolean = false,
    val ownerPriorityPreempted: Boolean = false,
    val killed: Boolean = false,
    val code: String = "",
    val error: String = "",
) {
    val permissionMode: GuestPermissionMode
        get() = capabilities.permissionMode

    val displayCode: String
        get() = formattedCode.ifBlank { formatGuestCode9(assistCode) }

    val displaySas: String
        get() = formattedSas.ifBlank { formatGuestSas6(sasCode) }
}

@Serializable
data class GuestSessionCreateRequest(
    @SerialName("ttl_sec")
    val ttlSec: Int = 1800,
    @SerialName("allow_input")
    val allowInput: Boolean = false,
    @SerialName("allow_clipboard")
    val allowClipboard: Boolean = false,
    @SerialName("allow_audio")
    val allowAudio: Boolean = false,
    @SerialName("relay_only")
    val relayOnly: Boolean = false,
    val mode: String = "app",
)

@Serializable
data class GuestSessionJoinRequest(
    @SerialName("assist_code")
    val assistCode: String,
)

@Serializable
data class GuestSessionApproveRequest(
    @SerialName("allow_input")
    val allowInput: Boolean = false,
)

@Serializable
data class GuestSessionPauseRequest(
    val paused: Boolean,
)

@Serializable
data class GuestSessionBlackoutRequest(
    val blackout: Boolean,
)

data class MappedGuestError(
    val code: String?,
    val message: String,
    val statusCode: Int = 0,
)

object GuestErrorCodes {
    const val EXPIRED = "GUEST_CODE_EXPIRED"
    const val INVALID = "GUEST_CODE_INVALID"
    const val CONN_TIMEOUT = "GUEST_CONN_TIMEOUT"
    const val CONTROL_PREEMPTED = "GUEST_CONTROL_PREEMPTED"
    const val HOST_PAUSED = "GUEST_HOST_PAUSED"
    const val HOST_REJECTED = "GUEST_HOST_REJECTED"
    const val PERMISSION_DENIED = "GUEST_PERMISSION_DENIED"
    const val RATE_LIMITED = "GUEST_RATE_LIMITED"
    const val RELAY_FALLBACK = "GUEST_RELAY_FALLBACK"
    const val SESSION_FULL = "GUEST_SESSION_FULL"

    val ALL: Set<String> = setOf(
        EXPIRED,
        INVALID,
        CONN_TIMEOUT,
        CONTROL_PREEMPTED,
        HOST_PAUSED,
        HOST_REJECTED,
        PERMISSION_DENIED,
        RATE_LIMITED,
        RELAY_FALLBACK,
        SESSION_FULL,
    )
}

internal val GuestWireJson: Json = Json {
    ignoreUnknownKeys = true
    isLenient = true
    encodeDefaults = true
    explicitNulls = false
}

fun normalizeGuestCode9(raw: String): String =
    raw.filter { it.isLetterOrDigit() }.uppercase().take(9)

fun formatGuestCode9(raw: String): String {
    val clean = normalizeGuestCode9(raw)
    return when {
        clean.length <= 3 -> clean
        clean.length <= 6 -> "${clean.substring(0, 3)} ${clean.substring(3)}"
        else -> "${clean.substring(0, 3)} ${clean.substring(3, 6)} ${clean.substring(6)}"
    }
}

fun formatGuestSas6(raw: String): String {
    val clean = raw.filter { !it.isWhitespace() }
    if (clean.length == 6) {
        return "${clean.substring(0, 3)} ${clean.substring(3)}"
    }
    return clean.ifEmpty { "------" }
}

fun computeGuestRemainingSeconds(expiresAt: String, nowMs: Long = System.currentTimeMillis()): Int {
    if (expiresAt.isBlank()) return 0
    val expiryMs = runCatching { Instant.parse(expiresAt).toEpochMilli() }.getOrNull() ?: return 0
    val diffSec = ((expiryMs - nowMs) + 999L) / 1000L
    return diffSec.coerceAtLeast(0L).toInt()
}

fun formatGuestCountdownMMSS(totalSec: Int): String {
    val clamped = totalSec.coerceAtLeast(0)
    val mins = clamped / 60
    val secs = clamped % 60
    return "%02d:%02d".format(mins, secs)
}

fun guestErrorMessage(code: String?): String? {
    val normalized = code?.trim()?.uppercase().orEmpty()
    if (normalized !in GuestErrorCodes.ALL) return null
    return PebbleI18n.t(normalized, normalized)
}

fun mapGuestError(err: Throwable): MappedGuestError {
    if (err is RemoteApiException) {
        val code = err.errorCode?.trim()?.uppercase()?.takeIf { it.isNotEmpty() }
        val localized = guestErrorMessage(code)
        if (localized != null) {
            return MappedGuestError(code = code, message = localized, statusCode = err.statusCode)
        }
        val fallbackMsg = err.message?.takeIf { it.isNotBlank() }
            ?: PebbleI18n.t("error_unknown", "Something went wrong. Please try again.")
        if (err.statusCode in listOf(404, 501, 502, 503)) {
            return MappedGuestError(
                code = code ?: "HTTP_${err.statusCode}",
                message = "${PebbleI18n.t("error_network", "Unable to reach host.")} (HTTP ${err.statusCode})",
                statusCode = err.statusCode,
            )
        }
        return MappedGuestError(code = code ?: "HTTP_${err.statusCode}", message = fallbackMsg, statusCode = err.statusCode)
    }
    return MappedGuestError(
        code = null,
        message = err.message?.takeIf { it.isNotBlank() }
            ?: PebbleI18n.t("error_unknown", "Something went wrong. Please try again."),
    )
}
