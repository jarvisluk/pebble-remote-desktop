package com.jarvislu.pebbleremotedesktop.data

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

const val DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS: Long = 3_500L

data class OfflineReconnectDiagnostics(
    val attempts: Int = 0,
    val consecutiveFailures: Int = 0,
    val lastFailureReason: String? = null,
    val recoveries: Int = 0,
    val lastRecoveryDurationMs: Long? = null,
    val isActive: Boolean = false,
    val isPausedForBackground: Boolean = false,
)

sealed class OfflineProbeResult {
    data object Ready : OfflineProbeResult()
    data class Failed(val reason: String) : OfflineProbeResult()
}

fun isOfflineErrorMessage(message: String?): Boolean {
    if (message.isNullOrBlank()) return false
    val lower = message.lowercase()
    return lower.contains("target_offline") ||
        lower.contains("offline") ||
        lower.contains("unreachable")
}

class OfflineReconnectCoordinator(
    private val intervalMs: Long = DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS,
    private val clockMs: () -> Long = { System.currentTimeMillis() },
    private val onDiagnostics: (OfflineReconnectDiagnostics) -> Unit = {},
) {
    private var job: Job? = null
    private var attempts: Int = 0
    private var consecutiveFailures: Int = 0
    private var lastFailureReason: String? = null
    private var recoveries: Int = 0
    private var lastRecoveryDurationMs: Long? = null
    private var isActiveFlag: Boolean = false
    private var isPausedFlag: Boolean = false
    private var offlineStartedAtMs: Long? = null

    fun snapshot(): OfflineReconnectDiagnostics = OfflineReconnectDiagnostics(
        attempts = attempts,
        consecutiveFailures = consecutiveFailures,
        lastFailureReason = lastFailureReason,
        recoveries = recoveries,
        lastRecoveryDurationMs = lastRecoveryDurationMs,
        isActive = isActiveFlag,
        isPausedForBackground = isPausedFlag,
    )

    private fun emit() {
        onDiagnostics(snapshot())
    }

    fun start(
        scope: CoroutineScope,
        canContinue: () -> Boolean,
        probe: suspend () -> OfflineProbeResult,
        onRecovered: () -> Unit,
    ) {
        job?.cancel()
        if (offlineStartedAtMs == null) {
            offlineStartedAtMs = clockMs()
        }
        isActiveFlag = true
        isPausedFlag = false
        emit()

        job = scope.launch {
            try {
                while (isActive && !isPausedFlag && canContinue()) {
                    delay(intervalMs)
                    if (!isActive || isPausedFlag || !canContinue()) break

                    attempts += 1
                    emit()

                    val result = try {
                        probe()
                    } catch (ce: CancellationException) {
                        throw ce
                    } catch (t: Throwable) {
                        OfflineProbeResult.Failed(t.message?.takeIf { it.isNotBlank() } ?: "probe_exception")
                    }

                    if (!isActive || isPausedFlag || !canContinue()) break

                    when (result) {
                        is OfflineProbeResult.Ready -> {
                            val startedAt = offlineStartedAtMs ?: clockMs()
                            recoveries += 1
                            lastRecoveryDurationMs = (clockMs() - startedAt).coerceAtLeast(0L)
                            consecutiveFailures = 0
                            lastFailureReason = null
                            isActiveFlag = false
                            isPausedFlag = false
                            offlineStartedAtMs = null
                            emit()
                            onRecovered()
                            break
                        }

                        is OfflineProbeResult.Failed -> {
                            consecutiveFailures += 1
                            lastFailureReason = result.reason.ifBlank { "probe_failed" }
                            emit()
                        }
                    }
                }
            } finally {
                if (isActiveFlag && !isPausedFlag) {
                    isActiveFlag = false
                    emit()
                }
            }
        }
    }

    fun pauseForBackground() {
        if (!isActiveFlag) return
        job?.cancel()
        job = null
        isPausedFlag = true
        isActiveFlag = false
        emit()
    }

    fun resumeFromBackground(
        scope: CoroutineScope,
        canContinue: () -> Boolean,
        probe: suspend () -> OfflineProbeResult,
        onRecovered: () -> Unit,
    ) {
        if (!isPausedFlag) return
        if (!canContinue()) {
            cancel()
            return
        }
        start(scope, canContinue, probe, onRecovered)
    }

    fun cancel() {
        job?.cancel()
        job = null
        isActiveFlag = false
        isPausedFlag = false
        offlineStartedAtMs = null
        emit()
    }

    fun resetDiagnostics() {
        attempts = 0
        consecutiveFailures = 0
        lastFailureReason = null
        recoveries = 0
        lastRecoveryDurationMs = null
        offlineStartedAtMs = if (isActiveFlag || isPausedFlag) clockMs() else null
        emit()
    }
}
