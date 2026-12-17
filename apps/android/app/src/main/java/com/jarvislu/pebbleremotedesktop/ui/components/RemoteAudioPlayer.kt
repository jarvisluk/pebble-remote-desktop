package com.jarvislu.pebbleremotedesktop.ui.components

import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioTrack
import com.jarvislu.pebbleremotedesktop.data.ClientDiagnosticsLogger
import java.nio.ByteBuffer
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference

/**
 * Low-latency native Android [AudioTrack] player (`PERFORMANCE_MODE_LOW_LATENCY`) for
 * remote desktop audio streamed over `/ws/desktop/audio`.
 *
 * Accepts raw 16-bit signed little-endian PCM frames (48 kHz stereo default, reconfigurable
 * if the host announces a different sample rate or channel count over JSON control messages).
 *
 * All [AudioTrack] creation and teardown (`pause`/`flush`/`stop`/`release`) runs off the
 * main thread so [stop] and mute toggles always return in <1ms without UI jank.
 */
class RemoteAudioPlayer {

    private val running = AtomicBoolean(false)
    private val muted = AtomicBoolean(false)
    // Cap queued PCM packets at 10 (~200ms at 20ms/packet) to bound jitter latency and avoid stale audio buildup.
    private val queue = ArrayBlockingQueue<ByteBuffer>(10)
    private val droppedFrames = AtomicLong(0L)
    private val lastDropLogMs = AtomicLong(0L)
    private var startedAtMs: Long = 0L

    @Volatile
    private var sampleRateHz: Int = DEFAULT_SAMPLE_RATE

    @Volatile
    private var channelCount: Int = DEFAULT_CHANNELS

    private val playbackThread = AtomicReference<Thread?>(null)
    private val audioTrack = AtomicReference<AudioTrack?>(null)

    companion object {
        const val DEFAULT_SAMPLE_RATE = 48_000
        const val DEFAULT_CHANNELS = 2

        private val teardownExecutor = Executors.newSingleThreadExecutor { runnable ->
            Thread(runnable, "pebble-audio-teardown").apply { isDaemon = true }
        }
    }

    fun setMuted(isMuted: Boolean) {
        muted.set(isMuted)
        if (isMuted) {
            queue.clear()
        }
    }

    fun isRunning(): Boolean = running.get()

    fun configure(sampleRate: Int, channels: Int) {
        val safeRate = sampleRate.coerceIn(8_000, 96_000)
        val safeChannels = if (channels == 1) 1 else 2
        if (safeRate == sampleRateHz && safeChannels == channelCount) return
        sampleRateHz = safeRate
        channelCount = safeChannels
        if (running.get()) {
            stop()
            start()
        }
    }

    fun start() {
        if (!running.compareAndSet(false, true)) return
        queue.clear()
        droppedFrames.set(0L)
        startedAtMs = System.currentTimeMillis()
        ClientDiagnosticsLogger.log(
            level = "info",
            category = "desktop",
            message = "desktop_audio_perf (started ${sampleRateHz}Hz/${channelCount}ch)",
            fields = mapOf(
                "state" to "started",
                "sampleRate" to sampleRateHz.toString(),
                "channels" to channelCount.toString(),
            ),
        )
        val thread = Thread(::playbackLoop, "pebble-remote-audio").apply {
            priority = Thread.MAX_PRIORITY
            isDaemon = true
        }
        playbackThread.set(thread)
        thread.start()
    }

    fun enqueuePcmFrame(pcmBytes: ByteArray) {
        if (pcmBytes.isEmpty()) return
        enqueuePcmFrame(ByteBuffer.wrap(pcmBytes))
    }

    fun enqueuePcmFrame(pcmBuffer: ByteBuffer) {
        if (!running.get() || muted.get() || !pcmBuffer.hasRemaining()) return
        // Drop oldest queued packet if consumer falls behind to keep glass-to-glass audio latency low.
        if (!queue.offer(pcmBuffer)) {
            queue.poll()
            queue.offer(pcmBuffer)
            val drops = droppedFrames.incrementAndGet()
            val nowMs = System.currentTimeMillis()
            val prev = lastDropLogMs.get()
            if (nowMs - prev >= 5_000L && lastDropLogMs.compareAndSet(prev, nowMs)) {
                ClientDiagnosticsLogger.log(
                    level = "warn",
                    category = "desktop",
                    message = "desktop_audio_perf (queue overflow, drops=$drops)",
                    fields = mapOf(
                        "state" to "overflow",
                        "drops" to drops.toString(),
                    ),
                )
            }
        }
    }

    /**
     * Non-blocking stop: flips flags, clears the PCM queue, interrupts the playback thread,
     * and dispatches [AudioTrack] release to a background daemon thread so callers on the
     * main thread never block on AudioFlinger binder IPC.
     */
    fun stop() {
        val wasRunning = running.getAndSet(false)
        queue.clear()
        playbackThread.getAndSet(null)?.interrupt()
        val track = audioTrack.getAndSet(null)
        if (track != null) {
            teardownExecutor.execute { releaseTrack(track) }
        }
        if (wasRunning && startedAtMs > 0L) {
            val activeMs = (System.currentTimeMillis() - startedAtMs).coerceAtLeast(0L)
            val drops = droppedFrames.get()
            startedAtMs = 0L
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
        }
    }

    private fun playbackLoop() {
        val self = Thread.currentThread()
        val track = createTrack(sampleRateHz, channelCount) ?: run {
            if (playbackThread.compareAndSet(self, null)) {
                running.set(false)
            }
            return
        }
        if (!running.get() || self.isInterrupted) {
            releaseTrack(track)
            return
        }
        audioTrack.set(track)
        runCatching { track.play() }
        try {
            while (running.get() && !self.isInterrupted) {
                val chunk = try {
                    queue.take()
                } catch (_: InterruptedException) {
                    break
                }
                if (muted.get() || !running.get()) continue
                runCatching {
                    track.write(chunk, chunk.remaining(), AudioTrack.WRITE_BLOCKING)
                }
            }
        } finally {
            if (audioTrack.compareAndSet(track, null)) {
                releaseTrack(track)
            }
            if (playbackThread.compareAndSet(self, null)) {
                running.set(false)
            }
        }
    }

    private fun createTrack(rate: Int, channels: Int): AudioTrack? = runCatching {
        val channelMask = if (channels == 1) {
            AudioFormat.CHANNEL_OUT_MONO
        } else {
            AudioFormat.CHANNEL_OUT_STEREO
        }
        val minBuf = AudioTrack.getMinBufferSize(
            rate,
            channelMask,
            AudioFormat.ENCODING_PCM_16BIT,
        ).coerceAtLeast(rate / 25 * channels * 2)

        AudioTrack.Builder()
            .setAudioAttributes(
                AudioAttributes.Builder()
                    .setUsage(AudioAttributes.USAGE_MEDIA)
                    .setContentType(AudioAttributes.CONTENT_TYPE_MOVIE)
                    .build(),
            )
            .setAudioFormat(
                AudioFormat.Builder()
                    .setSampleRate(rate)
                    .setChannelMask(channelMask)
                    .setEncoding(AudioFormat.ENCODING_PCM_16BIT)
                    .build(),
            )
            .setBufferSizeInBytes(minBuf)
            .setTransferMode(AudioTrack.MODE_STREAM)
            .setPerformanceMode(AudioTrack.PERFORMANCE_MODE_LOW_LATENCY)
            .build()
    }.getOrNull()

    private fun releaseTrack(track: AudioTrack) {
        runCatching { track.pause() }
        runCatching { track.flush() }
        runCatching { track.stop() }
        runCatching { track.release() }
    }
}
