package com.jarvislu.pebbleremotedesktop.ui.components
import ai.pebble.desktop.PebbleDesktopAudioCallbacks
import ai.pebble.desktop.PebbleDesktopAudioClient
import ai.pebble.desktop.PebbleDesktopAudioProtocol

import android.media.AudioAttributes
import com.jarvislu.pebbleremotedesktop.data.ClientDiagnosticsLogger
import java.nio.ByteBuffer

/**
 * Low-latency native Android [android.media.AudioTrack] player (`PERFORMANCE_MODE_LOW_LATENCY`)
 * for remote desktop audio streamed over `/ws/desktop/audio`.
 *
 * Delegates all AudioTrack creation, bounded jitter queue management, dedicated high-priority
 * playback loop, and non-blocking teardown to canonical [PebbleDesktopAudioClient].
 */
class RemoteAudioPlayer {

    companion object {
        const val DEFAULT_SAMPLE_RATE = PebbleDesktopAudioProtocol.DEFAULT_PLAYBACK_SAMPLE_RATE
        const val DEFAULT_CHANNELS = PebbleDesktopAudioProtocol.DEFAULT_CHANNELS
    }

    private val engine = PebbleDesktopAudioClient(
        defaultSampleRate = DEFAULT_SAMPLE_RATE,
        defaultChannels = DEFAULT_CHANNELS,
        contentType = AudioAttributes.CONTENT_TYPE_MOVIE,
        callbacks = PebbleDesktopAudioCallbacks(
            onStarted = { rate, channels ->
                ClientDiagnosticsLogger.log(
                    level = "info",
                    category = "desktop",
                    message = "desktop_audio_perf (started ${rate}Hz/${channels}ch)",
                    fields = mapOf(
                        "state" to "started",
                        "sampleRate" to rate.toString(),
                        "channels" to channels.toString(),
                    ),
                )
            },
            onQueueOverflow = { drops ->
                ClientDiagnosticsLogger.log(
                    level = "warn",
                    category = "desktop",
                    message = "desktop_audio_perf (queue overflow, drops=$drops)",
                    fields = mapOf(
                        "state" to "overflow",
                        "drops" to drops.toString(),
                    ),
                )
            },
            onStopped = { activeMs, drops ->
                ClientDiagnosticsLogger.log(
                    level = "info",
                    category = "desktop",
                    message = "desktop_audio_perf (stopped, active=${activeMs}ms, drops=$drops)",
                    fields = mapOf(
                        "state" to "stopped",
                        "activeMs" to activeMs.toString(),
                        "drops" to drops.toString(),
                    ),
                )
            },
        ),
    )

    fun setMuted(isMuted: Boolean) = engine.setMuted(isMuted)

    fun setVolume(gain: Float) = engine.setVolume(gain)

    fun isRunning(): Boolean = engine.isRunning()

    fun configure(sampleRate: Int, channels: Int) = engine.configure(sampleRate, channels)

    fun start() = engine.start()

    fun enqueuePcmFrame(pcmBytes: ByteArray) = engine.enqueuePcmFrame(pcmBytes)

    fun enqueuePcmFrame(pcmBuffer: ByteBuffer) = engine.enqueuePcmFrame(pcmBuffer)

    fun stop() = engine.stop()
}
