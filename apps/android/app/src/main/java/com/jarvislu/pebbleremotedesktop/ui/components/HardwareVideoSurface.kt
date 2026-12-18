package com.jarvislu.pebbleremotedesktop.ui.components

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Matrix
import android.graphics.SurfaceTexture
import android.media.MediaCodec
import android.media.MediaCodecList
import android.media.MediaFormat
import android.os.Build
import android.os.Handler
import android.os.HandlerThread
import android.os.Looper
import android.view.Surface
import android.view.TextureView
import android.view.View
import android.widget.FrameLayout
import android.widget.ImageView
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.viewinterop.AndroidView
import com.jarvislu.pebbleremotedesktop.data.DesktopV2CodecConfig
import com.jarvislu.pebbleremotedesktop.data.DesktopV2FrameHeader
import com.jarvislu.pebbleremotedesktop.data.DesktopV2Wire
import java.nio.ByteBuffer
import java.util.ArrayDeque
import java.util.concurrent.ConcurrentHashMap

/**
 * Hardware MediaCodec (HEVC/H.264) + V2 StillJPEG surface controller.
 * Keeps decoding off the main thread with latest-frame coalescing on a native TextureView/ImageView surface.
 */
class DesktopVideoDecoderController {
    @Volatile
    private var attachedView: HardwareDesktopNativeView? = null

    var onFrameRendered: ((width: Int, height: Int, codec: String, isIdleHeartbeat: Boolean) -> Unit)? = null
    var onHardwareDecodeFailed: ((reason: String) -> Unit)? = null
    var onDecodeStall: ((gapMs: Long, codec: String) -> Unit)? = null

    internal fun attach(view: HardwareDesktopNativeView) {
        attachedView = view
    }

    internal fun detach(view: HardwareDesktopNativeView) {
        if (attachedView === view) {
            attachedView = null
        }
    }

    fun onCodecConfig(header: DesktopV2FrameHeader, config: DesktopV2CodecConfig) {
        attachedView?.enqueueCodecConfig(header, config)
    }

    fun onVideoFrame(header: DesktopV2FrameHeader, raw: ByteArray, offset: Int, length: Int) {
        attachedView?.enqueueVideoFrame(header, raw, offset, length)
    }

    fun onVideoFrameBuffer(header: DesktopV2FrameHeader, buffer: ByteBuffer, offset: Int, length: Int) {
        attachedView?.enqueueVideoFrameBuffer(header, buffer, offset, length)
    }

    fun onStillJpeg(header: DesktopV2FrameHeader, raw: ByteArray, offset: Int, length: Int) {
        attachedView?.enqueueStillJpeg(header, raw, offset, length)
    }

    fun reset(clearFrame: Boolean = false) {
        attachedView?.resetDecoder(clearFrame)
    }

    companion object {
        val supportsHardwareHevc: Boolean by lazy {
            runCatching {
                val list = MediaCodecList(MediaCodecList.REGULAR_CODECS)
                list.codecInfos.any { info ->
                    !info.isEncoder && info.supportedTypes.any {
                        it.equals(MediaFormat.MIMETYPE_VIDEO_HEVC, ignoreCase = true)
                    }
                }
            }.getOrDefault(false)
        }

        private val hardwareDecoderCache = ConcurrentHashMap<String, String>()

        internal fun selectHardwareDecoderName(mime: String): String? {
            hardwareDecoderCache[mime]?.let { return it.ifEmpty { null } }
            val resolved = runCatching {
                val list = MediaCodecList(MediaCodecList.REGULAR_CODECS)
                var fallback: String? = null
                for (info in list.codecInfos) {
                    if (info.isEncoder) continue
                    if (!info.supportedTypes.any { it.equals(mime, ignoreCase = true) }) continue
                    val isHw = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                        info.isHardwareAccelerated && !info.isSoftwareOnly
                    } else {
                        val lower = info.name.lowercase()
                        !lower.startsWith("omx.google.") && !lower.startsWith("c2.android.")
                    }
                    if (isHw) return@runCatching info.name
                    if (fallback == null) fallback = info.name
                }
                fallback
            }.getOrNull()
            hardwareDecoderCache[mime] = resolved ?: ""
            return resolved
        }
    }
}

@Composable
fun HardwareDesktopSurface(
    controller: DesktopVideoDecoderController,
    modifier: Modifier = Modifier,
) {
    AndroidView(
        modifier = modifier,
        factory = { ctx ->
            HardwareDesktopNativeView(ctx, controller)
        },
        update = { view ->
            controller.attach(view)
        },
    )
}

internal class HardwareDesktopNativeView(
    context: Context,
    private val controller: DesktopVideoDecoderController,
) : FrameLayout(context), TextureView.SurfaceTextureListener {

    private class PendingVideoFrame(
        var header: DesktopV2FrameHeader,
        var raw: ByteArray?,
        var buffer: ByteBuffer?,
        var offset: Int,
        var length: Int,
    )

    private data class PendingStillJpeg(
        val header: DesktopV2FrameHeader,
        val raw: ByteArray,
        val offset: Int,
        val length: Int,
    )

    private val textureView = TextureView(context).apply {
        visibility = View.VISIBLE
    }
    private val jpegImageView = ImageView(context).apply {
        scaleType = ImageView.ScaleType.FIT_CENTER
        visibility = View.GONE
    }

    private val mainHandler = Handler(Looper.getMainLooper())
    private val decodeThreadLock = Any()
    private var decodeThread: HandlerThread? = null
    @Volatile
    private var decodeHandler: Handler? = null

    private var surface: Surface? = null
    private var codec: MediaCodec? = null
    private var configuredMime: String = ""
    private var configuredW: Int = 0
    private var configuredH: Int = 0
    private var csd0: ByteArray? = null
    private var csd1: ByteArray? = null
    private var needKeyframe: Boolean = true
    private var lastConfigHeader: DesktopV2FrameHeader? = null
    private var lastConfig: DesktopV2CodecConfig? = null
    private var pendingKeyFrame: PendingVideoFrame? = null
    private val videoQueueLock = Any()
    private val pendingFrames = ArrayDeque<PendingVideoFrame>(16)
    private val pendingFramePool = ArrayDeque<PendingVideoFrame>(16)
    private var videoDrainScheduled: Boolean = false
    private val drainVideoRunnable = Runnable { drainPendingFramesLoop() }
    private val bufferInfo = MediaCodec.BufferInfo()
    private var syntheticPtsUs: Long = 0L

    private val jpegLock = Any()
    private var latestStillJpeg: PendingStillJpeg? = null
    private var stillJpegScheduled: Boolean = false
    private val drainStillJpegRunnable = Runnable { processStillJpegLoop() }

    private var videoW: Int = 0
    private var videoH: Int = 0
    private var decodeReportedW: Int = 0
    private var decodeReportedH: Int = 0
    private var decodeShowingTexture: Boolean = true
    private val transformMatrix = Matrix()
    private var lastRenderedFrameMs: Long = 0L
    private var lastStallReportedMs: Long = 0L

    private fun checkFrameStall(codecLabel: String, isIdleHeartbeat: Boolean) {
        val nowMs = System.currentTimeMillis()
        if (!isIdleHeartbeat && lastRenderedFrameMs > 0L) {
            val gapMs = nowMs - lastRenderedFrameMs
            if (gapMs >= 250L && (nowMs - lastStallReportedMs) >= 5_000L) {
                lastStallReportedMs = nowMs
                controller.onDecodeStall?.invoke(gapMs, codecLabel)
            }
        }
        lastRenderedFrameMs = nowMs
    }

    @Volatile
    private var isDetached: Boolean = false

    init {
        textureView.surfaceTextureListener = this
        addView(textureView, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))
        addView(jpegImageView, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))
        ensureDecodeHandler()
        controller.attach(this)
    }

    private fun ensureDecodeHandler(): Handler {
        decodeHandler?.let { existing ->
            if (!isDetached) return existing
        }
        return synchronized(decodeThreadLock) {
            val existing = decodeHandler
            val thread = decodeThread
            if (existing != null && thread != null && thread.isAlive) {
                return@synchronized existing
            }
            val nextThread = HandlerThread("pebble-v2-decode").apply { start() }
            val nextHandler = Handler(nextThread.looper)
            decodeThread = nextThread
            decodeHandler = nextHandler
            nextHandler
        }
    }

    private fun postDecode(block: () -> Unit) {
        if (isDetached) return
        ensureDecodeHandler().post(block)
    }

    private fun postDecodeIfAlive(block: () -> Unit): Boolean {
        val handler = synchronized(decodeThreadLock) {
            val thread = decodeThread
            if (thread != null && thread.isAlive) decodeHandler else null
        } ?: return false
        return handler.post(block)
    }

    override fun onAttachedToWindow() {
        super.onAttachedToWindow()
        isDetached = false
        controller.attach(this)
    }

    override fun onDetachedFromWindow() {
        isDetached = true
        controller.detach(this)
        val (handler, thread) = synchronized(decodeThreadLock) {
            val h = decodeHandler
            val t = decodeThread
            decodeHandler = null
            decodeThread = null
            h to t
        }
        if (handler != null && thread != null && thread.isAlive) {
            handler.post {
                releaseCodecLocked()
                surface?.release()
                surface = null
            }
            thread.quitSafely()
        }
        super.onDetachedFromWindow()
    }

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        super.onSizeChanged(w, h, oldw, oldh)
        updateAspectFitTransform()
    }

    override fun onSurfaceTextureAvailable(st: SurfaceTexture, width: Int, height: Int) {
        val newSurface = Surface(st)
        postDecode {
            surface?.release()
            surface = newSurface
            val cfgHdr = lastConfigHeader
            val cfg = lastConfig
            if (cfgHdr != null && cfg != null) {
                configureCodecLocked(cfgHdr, cfg)
                pendingKeyFrame?.let { key ->
                    decodeVideoFrameLocked(key)
                }
            }
        }
        updateAspectFitTransform()
    }

    override fun onSurfaceTextureSizeChanged(st: SurfaceTexture, width: Int, height: Int) {
        updateAspectFitTransform()
    }

    override fun onSurfaceTextureDestroyed(st: SurfaceTexture): Boolean {
        postDecodeIfAlive {
            releaseCodecLocked()
            surface?.release()
            surface = null
        }
        return true
    }

    override fun onSurfaceTextureUpdated(st: SurfaceTexture) = Unit

    fun resetDecoder(clearFrame: Boolean) {
        synchronized(jpegLock) {
            latestStillJpeg = null
        }
        postDecodeIfAlive {
            releaseCodecLocked()
            synchronized(videoQueueLock) {
                pendingFrames.clear()
                videoDrainScheduled = false
                shedUntilKeyframe = false
            }
            pendingKeyFrame = null
            lastConfigHeader = null
            lastConfig = null
            csd0 = null
            csd1 = null
            needKeyframe = true
            syntheticPtsUs = 0L
            lastRenderedFrameMs = 0L
            lastStallReportedMs = 0L
        }
        if (clearFrame && !isDetached) {
            mainHandler.post {
                jpegImageView.setImageBitmap(null)
                jpegImageView.visibility = View.GONE
                textureView.visibility = View.VISIBLE
            }
        }
    }

    fun enqueueCodecConfig(header: DesktopV2FrameHeader, config: DesktopV2CodecConfig) {
        postDecode {
            val mime = if (header.isHevc) MediaFormat.MIMETYPE_VIDEO_HEVC else MediaFormat.MIMETYPE_VIDEO_AVC
            if (codec != null &&
                configuredMime == mime &&
                configuredW == header.width &&
                configuredH == header.height &&
                config == lastConfig
            ) {
                return@postDecode
            }
            val csd = DesktopV2Wire.buildMediaCodecCsd(config, isHevc = header.isHevc)
            if (csd == null) {
                notifyDecodeError("Missing SPS/PPS/VPS in V2 CodecConfig")
                return@postDecode
            }
            lastConfigHeader = header
            lastConfig = config
            val newCsd0 = csd.first
            val newCsd1 = csd.second
            val changed = configuredMime != mime ||
                configuredW != header.width ||
                configuredH != header.height ||
                !newCsd0.contentEquals(csd0) ||
                !nullableBytesEqual(newCsd1, csd1)
            csd0 = newCsd0
            csd1 = newCsd1
            if (changed || codec == null) {
                configureCodecLocked(header, config)
            }
        }
    }

    private fun obtainPendingFrameLocked(
        header: DesktopV2FrameHeader,
        raw: ByteArray?,
        buffer: ByteBuffer?,
        offset: Int,
        length: Int,
    ): PendingVideoFrame {
        val pooled = pendingFramePool.pollLast()
        if (pooled != null) {
            pooled.header = header
            pooled.raw = raw
            pooled.buffer = buffer
            pooled.offset = offset
            pooled.length = length
            return pooled
        }
        return PendingVideoFrame(header, raw = raw, buffer = buffer, offset = offset, length = length)
    }

    private fun recyclePendingFrameLocked(frame: PendingVideoFrame) {
        if (frame === pendingKeyFrame) return
        frame.raw = null
        frame.buffer = null
        frame.offset = 0
        frame.length = 0
        if (pendingFramePool.size < 16) {
            pendingFramePool.addLast(frame)
        }
    }

    private fun clearPendingFramesLocked() {
        while (pendingFrames.isNotEmpty()) {
            recyclePendingFrameLocked(pendingFrames.removeFirst())
        }
    }

    fun enqueueVideoFrame(header: DesktopV2FrameHeader, raw: ByteArray, offset: Int, length: Int) {
        enqueuePendingVideoFrame(header, raw = raw, buffer = null, offset = offset, length = length)
    }

    fun enqueueVideoFrameBuffer(header: DesktopV2FrameHeader, buffer: ByteBuffer, offset: Int, length: Int) {
        enqueuePendingVideoFrame(header, raw = null, buffer = buffer, offset = offset, length = length)
    }

    @Volatile private var shedUntilKeyframe = false

    private fun enqueuePendingVideoFrame(
        header: DesktopV2FrameHeader,
        raw: ByteArray?,
        buffer: ByteBuffer?,
        offset: Int,
        length: Int,
    ) {
        if (isDetached) return
        val shouldSchedule: Boolean
        synchronized(videoQueueLock) {
            if (header.isKey) {
                // Fresh IDR arrived: clear any stale backlog and resume cleanly.
                shedUntilKeyframe = false
                if (pendingFrames.isNotEmpty()) {
                    clearPendingFramesLocked()
                }
            } else if (shedUntilKeyframe) {
                // Shed orphan P-frames until the next IDR to avoid corrupting MediaCodec.
                return
            } else if (pendingFrames.size >= 8) {
                // Severe decode backlog: drop queued stale frames and await next IDR.
                clearPendingFramesLocked()
                shedUntilKeyframe = true
                return
            }
            pendingFrames.addLast(obtainPendingFrameLocked(header, raw, buffer, offset, length))
            shouldSchedule = !videoDrainScheduled
            if (shouldSchedule) videoDrainScheduled = true
        }
        if (shouldSchedule) {
            ensureDecodeHandler().post(drainVideoRunnable)
        }
    }

    fun enqueueStillJpeg(header: DesktopV2FrameHeader, raw: ByteArray, offset: Int, length: Int) {
        if (isDetached) return
        val shouldSchedule: Boolean
        synchronized(jpegLock) {
            latestStillJpeg = PendingStillJpeg(header, raw, offset, length)
            shouldSchedule = !stillJpegScheduled
            if (shouldSchedule) stillJpegScheduled = true
        }
        if (shouldSchedule) {
            ensureDecodeHandler().post(drainStillJpegRunnable)
        }
    }

    private fun processStillJpegLoop() {
        while (true) {
            val next = synchronized(jpegLock) {
                val item = latestStillJpeg
                latestStillJpeg = null
                if (item == null) {
                    stillJpegScheduled = false
                }
                item
            } ?: return

            val bmp: Bitmap = runCatching {
                BitmapFactory.decodeByteArray(next.raw, next.offset, next.length)
            }.getOrNull() ?: continue

            val w = next.header.width.takeIf { it > 0 } ?: bmp.width
            val h = next.header.height.takeIf { it > 0 } ?: bmp.height
            decodeShowingTexture = false
            decodeReportedW = w
            decodeReportedH = h
            if (isDetached) return
            mainHandler.post {
                if (isDetached) return@post
                videoW = w
                videoH = h
                if (jpegImageView.visibility != View.VISIBLE) {
                    jpegImageView.visibility = View.VISIBLE
                    textureView.visibility = View.INVISIBLE
                }
                jpegImageView.setImageBitmap(bmp)
                checkFrameStall("JPEG", next.header.isIdleHeartbeat)
                controller.onFrameRendered?.invoke(w, h, "JPEG", next.header.isIdleHeartbeat)
            }
        }
    }

    private fun configureCodecLocked(header: DesktopV2FrameHeader, config: DesktopV2CodecConfig) {
        val activeSurface = surface ?: return
        val localCsd0 = csd0 ?: return
        val mime = if (header.isHevc) MediaFormat.MIMETYPE_VIDEO_HEVC else MediaFormat.MIMETYPE_VIDEO_AVC
        val w = header.width.coerceAtLeast(16)
        val h = header.height.coerceAtLeast(16)

        releaseCodecLocked()
        try {
            val decoderName = DesktopVideoDecoderController.selectHardwareDecoderName(mime)
            val mc = if (decoderName != null) {
                MediaCodec.createByCodecName(decoderName)
            } else {
                MediaCodec.createDecoderByType(mime)
            }
            val fmt = MediaFormat.createVideoFormat(mime, w, h).apply {
                setByteBuffer("csd-0", ByteBuffer.wrap(localCsd0))
                csd1?.let { setByteBuffer("csd-1", ByteBuffer.wrap(it)) }
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                    setInteger(MediaFormat.KEY_LOW_LATENCY, 1)
                }
                setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, (w * h).coerceAtLeast(2 * 1024 * 1024))
            }
            mc.configure(fmt, activeSurface, null, 0)
            mc.start()
            codec = mc
            configuredMime = mime
            configuredW = w
            configuredH = h
            needKeyframe = true
            decodeReportedW = w
            decodeReportedH = h
            decodeShowingTexture = true
            mainHandler.post {
                videoW = w
                videoH = h
                if (textureView.visibility != View.VISIBLE) {
                    textureView.visibility = View.VISIBLE
                    jpegImageView.visibility = View.GONE
                }
                updateAspectFitTransform()
            }
        } catch (t: Throwable) {
            releaseCodecLocked()
            notifyDecodeError("MediaCodec configure failed ($mime ${w}x${h}): ${t.message}")
        }
    }

    private fun drainPendingFramesLoop() {
        while (true) {
            val frame = synchronized(videoQueueLock) {
                if (pendingFrames.isEmpty()) {
                    videoDrainScheduled = false
                    return
                }
                pendingFrames.removeFirst()
            }
            var prevKeyFrame: PendingVideoFrame? = null
            if (frame.header.isKey) {
                prevKeyFrame = pendingKeyFrame
                pendingKeyFrame = frame
            }
            decodeVideoFrameLocked(frame)
            if (prevKeyFrame != null && prevKeyFrame !== frame) {
                synchronized(videoQueueLock) {
                    recyclePendingFrameLocked(prevKeyFrame)
                }
            } else if (!frame.header.isKey) {
                synchronized(videoQueueLock) {
                    recyclePendingFrameLocked(frame)
                }
            }
        }
    }

    private fun decodeVideoFrameLocked(frame: PendingVideoFrame) {
        val mc = codec
        if (mc == null) {
            val cfgHdr = lastConfigHeader
            val cfg = lastConfig
            if (cfgHdr != null && cfg != null && surface != null) {
                configureCodecLocked(cfgHdr, cfg)
            }
        }
        val activeCodec = codec ?: return

        if (frame.header.isDiscontinuity) {
            needKeyframe = true
        }
        if (needKeyframe) {
            if (!frame.header.isKey) return
            needKeyframe = false
        }

        try {
            val inIdx = activeCodec.dequeueInputBuffer(10_000L)
            if (inIdx >= 0) {
                val inputBuf = activeCodec.getInputBuffer(inIdx)
                if (inputBuf != null) {
                    inputBuf.clear()
                    val frameBuf = frame.buffer
                    val frameRaw = frame.raw
                    val written = when {
                        frameBuf != null -> DesktopV2Wire.writeLengthPrefixedAsAnnexB(
                            frameBuf,
                            frame.offset,
                            frame.length,
                            inputBuf,
                        )
                        frameRaw != null -> DesktopV2Wire.writeLengthPrefixedAsAnnexB(
                            frameRaw,
                            frame.offset,
                            frame.length,
                            inputBuf,
                        )
                        else -> -1
                    }
                    if (written > 0) {
                        val pts = if (frame.header.ptsUs > 0L) {
                            frame.header.ptsUs
                        } else {
                            syntheticPtsUs += 16_666L
                            syntheticPtsUs
                        }
                        val flags = if (frame.header.isKey) MediaCodec.BUFFER_FLAG_KEY_FRAME else 0
                        activeCodec.queueInputBuffer(inIdx, 0, written, pts, flags)
                    } else {
                        activeCodec.queueInputBuffer(inIdx, 0, 0, 0L, 0)
                    }
                }
            }

            var rendered = false
            while (true) {
                val outIdx = activeCodec.dequeueOutputBuffer(bufferInfo, 0L)
                when {
                    outIdx >= 0 -> {
                        activeCodec.releaseOutputBuffer(outIdx, true)
                        rendered = true
                    }
                    outIdx == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED -> {
                        val outFmt = activeCodec.outputFormat
                        val ow = outFmt.getInteger(MediaFormat.KEY_WIDTH)
                        val oh = outFmt.getInteger(MediaFormat.KEY_HEIGHT)
                        if (ow > 0 && oh > 0) {
                            mainHandler.post {
                                videoW = ow
                                videoH = oh
                                updateAspectFitTransform()
                            }
                        }
                    }
                    else -> break
                }
            }

            if (rendered && !isDetached) {
                val w = frame.header.width.takeIf { it > 0 } ?: configuredW
                val h = frame.header.height.takeIf { it > 0 } ?: configuredH
                val codecLabel = frame.header.codecName
                val isHeartbeat = frame.header.isIdleHeartbeat
                // Only hop to the main thread when view dimensions or visibility actually change,
                // avoiding 60fps mainHandler.post + closure allocations on steady-state frames.
                if (decodeReportedW != w || decodeReportedH != h || !decodeShowingTexture) {
                    decodeReportedW = w
                    decodeReportedH = h
                    decodeShowingTexture = true
                    mainHandler.post {
                        if (isDetached) return@post
                        if (videoW != w || videoH != h) {
                            videoW = w
                            videoH = h
                            updateAspectFitTransform()
                        }
                        if (textureView.visibility != View.VISIBLE) {
                            textureView.visibility = View.VISIBLE
                            jpegImageView.visibility = View.GONE
                        }
                    }
                }
                checkFrameStall(codecLabel, isHeartbeat)
                controller.onFrameRendered?.invoke(w, h, codecLabel, isHeartbeat)
            }
        } catch (t: Throwable) {
            releaseCodecLocked()
            notifyDecodeError("MediaCodec decode failed: ${t.message}")
        }
    }

    private fun releaseCodecLocked() {
        val mc = codec
        codec = null
        configuredMime = ""
        configuredW = 0
        configuredH = 0
        if (mc != null) {
            runCatching { mc.stop() }
            runCatching { mc.release() }
        }
    }

    private fun notifyDecodeError(reason: String) {
        mainHandler.post {
            controller.onHardwareDecodeFailed?.invoke(reason)
        }
    }

    private fun updateAspectFitTransform() {
        val vw = width.toFloat()
        val vh = height.toFloat()
        if (vw <= 0f || vh <= 0f || videoW <= 0 || videoH <= 0) return

        val viewAspect = vw / vh
        val videoAspect = videoW.toFloat() / videoH.toFloat()
        val scaleX: Float
        val scaleY: Float
        if (videoAspect > viewAspect) {
            scaleX = 1f
            scaleY = viewAspect / videoAspect
        } else {
            scaleX = videoAspect / viewAspect
            scaleY = 1f
        }
        transformMatrix.reset()
        transformMatrix.setScale(scaleX, scaleY, vw / 2f, vh / 2f)
        textureView.setTransform(transformMatrix)
    }

    private fun nullableBytesEqual(a: ByteArray?, b: ByteArray?): Boolean {
        if (a === b) return true
        if (a == null || b == null) return false
        return a.contentEquals(b)
    }
}
