package com.jarvislu.pebbleremotedesktop.data

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * Immutable snapshot of high-frequency desktop stream telemetry.
 * Emitted through [DesktopTelemetryState.snapshot] only when a value actually changes.
 */
data class DesktopTelemetrySnapshot(
    val measuredFps: Int = 0,
    val rttMs: Int = -1,
    val bitrateKbps: Int = 0,
    val activeCodec: String = "AUTO",
    val frameWidth: Int = 0,
    val frameHeight: Int = 0,
    val connectStage: String = "",
    val remoteCursorShape: String = "default",
)

/**
 * Isolated state holder for high-frequency desktop stream telemetry (FPS, RTT, bitrate,
 * codec, frame dimensions, connect stage, and remote cursor shape).
 *
 * Keeping these fields out of [RemoteAppState]'s top-level mutable properties lets narrow
 * leaf composables observe only the telemetry they display without invalidating full screens
 * such as [HostsScreen] or the root of [RemoteDesktopScreen].
 *
 * All setters deduplicate unchanged values to avoid redundant Compose snapshot invalidations
 * and duplicate [StateFlow] emissions.
 */
class DesktopTelemetryState {
    var measuredFps by mutableIntStateOf(0)
        private set
    var rttMs by mutableIntStateOf(-1)
        private set
    var bitrateKbps by mutableIntStateOf(0)
        private set
    var activeCodec by mutableStateOf("AUTO")
        private set
    var frameWidth by mutableIntStateOf(0)
        private set
    var frameHeight by mutableIntStateOf(0)
        private set
    var connectStage by mutableStateOf("")
        private set
    var remoteCursorShape by mutableStateOf("default")
        private set

    private val _snapshot = MutableStateFlow(DesktopTelemetrySnapshot())
    val snapshot: StateFlow<DesktopTelemetrySnapshot> = _snapshot.asStateFlow()

    private fun publishSnapshot() {
        val next = DesktopTelemetrySnapshot(
            measuredFps = measuredFps,
            rttMs = rttMs,
            bitrateKbps = bitrateKbps,
            activeCodec = activeCodec,
            frameWidth = frameWidth,
            frameHeight = frameHeight,
            connectStage = connectStage,
            remoteCursorShape = remoteCursorShape,
        )
        if (_snapshot.value != next) {
            _snapshot.value = next
        }
    }

    fun updateMeasuredFps(fps: Int): Boolean {
        if (measuredFps == fps) return false
        measuredFps = fps
        publishSnapshot()
        return true
    }

    fun updateRttMs(rtt: Int): Boolean {
        if (rttMs == rtt) return false
        rttMs = rtt
        publishSnapshot()
        return true
    }

    fun updateBitrateKbps(bitrate: Int): Boolean {
        if (bitrateKbps == bitrate) return false
        bitrateKbps = bitrate
        publishSnapshot()
        return true
    }

    fun updateActiveCodec(codec: String): Boolean {
        if (activeCodec == codec) return false
        activeCodec = codec
        publishSnapshot()
        return true
    }

    fun updateFrameSize(width: Int, height: Int): Boolean {
        var changed = false
        if (width > 0 && frameWidth != width) {
            frameWidth = width
            changed = true
        }
        if (height > 0 && frameHeight != height) {
            frameHeight = height
            changed = true
        }
        if (changed) publishSnapshot()
        return changed
    }

    fun updateConnectStage(stage: String): Boolean {
        if (connectStage == stage) return false
        connectStage = stage
        publishSnapshot()
        return true
    }

    fun updateCursorShape(shape: String): Boolean {
        if (remoteCursorShape == shape) return false
        remoteCursorShape = shape
        publishSnapshot()
        return true
    }

    fun updateStreamTelemetry(
        codec: String?,
        bitrate: Int?,
        width: Int?,
        height: Int?,
    ): Boolean {
        var changed = false
        if (!codec.isNullOrBlank() && activeCodec != codec) {
            activeCodec = codec
            changed = true
        }
        if (bitrate != null && bitrate > 0 && bitrateKbps != bitrate) {
            bitrateKbps = bitrate
            changed = true
        }
        if (width != null && width > 0 && frameWidth != width) {
            frameWidth = width
            changed = true
        }
        if (height != null && height > 0 && frameHeight != height) {
            frameHeight = height
            changed = true
        }
        if (changed) publishSnapshot()
        return changed
    }

    fun resetForConnect() {
        var changed = false
        if (connectStage.isNotEmpty()) {
            connectStage = ""
            changed = true
        }
        if (activeCodec.isNotEmpty()) {
            activeCodec = ""
            changed = true
        }
        if (rttMs != -1) {
            rttMs = -1
            changed = true
        }
        if (remoteCursorShape != "default") {
            remoteCursorShape = "default"
            changed = true
        }
        if (changed) publishSnapshot()
    }

    fun resetOnDisconnect() {
        var changed = false
        if (measuredFps != 0) {
            measuredFps = 0
            changed = true
        }
        if (rttMs != -1) {
            rttMs = -1
            changed = true
        }
        if (remoteCursorShape != "default") {
            remoteCursorShape = "default"
            changed = true
        }
        if (changed) publishSnapshot()
    }
}

/**
 * Isolated state holder for the 100ms Smart Autofill challenge countdown timer.
 * Prevents 10Hz ticks from invalidating unrelated state observers.
 */
class ChallengeTimerState {
    var remainingMs by mutableLongStateOf(0L)
        private set
    var totalMs by mutableLongStateOf(30_000L)
        private set

    private val _remainingMsFlow = MutableStateFlow(0L)
    val remainingMsFlow: StateFlow<Long> = _remainingMsFlow.asStateFlow()

    fun start(total: Long) {
        val clamped = total.coerceAtLeast(1_000L)
        totalMs = clamped
        remainingMs = clamped
        _remainingMsFlow.value = clamped
    }

    fun updateRemaining(rem: Long): Boolean {
        val clamped = rem.coerceAtLeast(0L)
        if (remainingMs == clamped) return false
        remainingMs = clamped
        _remainingMsFlow.value = clamped
        return true
    }

    fun clear() {
        if (remainingMs != 0L) {
            remainingMs = 0L
            _remainingMsFlow.value = 0L
        }
    }
}
