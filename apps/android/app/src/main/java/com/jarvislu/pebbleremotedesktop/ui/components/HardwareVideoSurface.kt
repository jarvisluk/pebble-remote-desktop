package com.jarvislu.pebbleremotedesktop.ui.components

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Matrix
import android.graphics.SurfaceTexture
import android.os.Handler
import android.os.Looper
import android.view.PointerIcon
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
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicLong

/**
 * Hardware MediaCodec (HEVC/H.264) + V2 StillJPEG surface controller.
 * Delegates hardware decoding to the canonical async [PebbleAsyncVideoDecoder] kernel synced
 * from `pebble-kit`, eliminating synchronous `dequeueInputBuffer` polling while keeping
 * zero steady-state main-thread hops.
 */
class DesktopVideoDecoderController {
    @Volatile
    private var attachedView: HardwareDesktopNativeView? = null

    var onFrameRendered: ((width: Int, height: Int, codec: String, isIdleHeartbeat: Boolean) -> Unit)? = null
    var onHardwareDecodeFailed: ((reason: String) -> Unit)? = null
    var onDecodeStall: ((gapMs: Long, codec: String) -> Unit)? = null
    var onRequestKeyframe: (() -> Unit)? = null
    var onDecodeLatencySample: ((decodeMs: Double) -> Unit)? = null
    var onFramesDropped: ((count: Int) -> Unit)? = null
    var onQueueDepthChanged: ((depth: Int) -> Unit)? = null

    @Volatile
    private var currentCursorShape: String = "default"

    internal fun attach(view: HardwareDesktopNativeView) {
        attachedView = view
        view.setCursorShape(currentCursorShape)
    }

    internal fun detach(view: HardwareDesktopNativeView) {
        if (attachedView === view) {
            attachedView = null
        }
    }

    fun setCursorShape(shape: String) {
        val normalized = shape.trim().ifEmpty { "default" }
        currentCursorShape = normalized
        attachedView?.setCursorShape(normalized)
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

    /**
     * Releases hardware MediaCodec buffers, decoded StillJPEG bitmaps, and the
     * auxiliary JPEG decode executor when the app moves to background or exits a session.
     */
    fun releaseForBackground() {
        attachedView?.releaseForBackground()
    }

    companion object {
        val supportsHardwareHevc: Boolean
            get() = PebbleMediaCodecTuning.supportsHardwareHevc

        internal fun selectHardwareDecoderName(mime: String): String? =
            PebbleMediaCodecTuning.selectHardwareDecoderName(mime)

        /**
         * Maps canonical `pebble-kit/desktop` cursor shape names (`cursor_darwin.m` &
         * `DesktopCursorShape`) plus legacy underscore aliases to Android [PointerIcon] types.
         */
        fun mapCursorShapeToPointerIconType(shape: String?): Int {
            val key = shape?.trim()?.lowercase(java.util.Locale.ROOT).orEmpty()
            return when (key) {
                "", "arrow", "default" -> PointerIcon.TYPE_ARROW
                "text", "ibeam" -> PointerIcon.TYPE_TEXT
                "pointer", "pointinghand", "hand" -> PointerIcon.TYPE_HAND
                "crosshair" -> PointerIcon.TYPE_CROSSHAIR
                "grab", "openhand" -> PointerIcon.TYPE_GRAB
                "grabbing", "closedhand" -> PointerIcon.TYPE_GRABBING
                "ew-resize", "resize_ew", "resizeleftright", "col-resize" -> PointerIcon.TYPE_HORIZONTAL_DOUBLE_ARROW
                "ns-resize", "resize_ns", "resizeupdown", "row-resize" -> PointerIcon.TYPE_VERTICAL_DOUBLE_ARROW
                "nwse-resize", "resize_nwse" -> PointerIcon.TYPE_TOP_LEFT_DIAGONAL_DOUBLE_ARROW
                "nesw-resize", "resize_nesw" -> PointerIcon.TYPE_TOP_RIGHT_DIAGONAL_DOUBLE_ARROW
                "not-allowed", "not_allowed", "operationnotallowed" -> PointerIcon.TYPE_NO_DROP
                "wait", "progress" -> PointerIcon.TYPE_WAIT
                "move", "all-scroll" -> PointerIcon.TYPE_ALL_SCROLL
                "zoom-in" -> PointerIcon.TYPE_ZOOM_IN
                "zoom-out" -> PointerIcon.TYPE_ZOOM_OUT
                "hidden", "none" -> PointerIcon.TYPE_NULL
                else -> PointerIcon.TYPE_ARROW
            }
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
    private val sessionSeq = AtomicLong(1L)

    private val jpegLock = Any()
    private var latestStillJpeg: PendingStillJpeg? = null
    private var stillJpegScheduled: Boolean = false
    private var stillJpegLoopEpoch: Long = 0L
    private val stillJpegGen = AtomicLong(0L)
    private var stillJpegExecutor: ExecutorService? = null

    private fun ensureStillJpegExecutorLocked(): ExecutorService {
        val cur = stillJpegExecutor
        if (cur != null && !cur.isShutdown) return cur
        return Executors.newSingleThreadExecutor { r ->
            Thread(r, "pebble-still-jpeg").apply { isDaemon = true }
        }.also { stillJpegExecutor = it }
    }

    private var videoW: Int = 0
    private var videoH: Int = 0
    @Volatile
    private var decodeShowingTexture: Boolean = true
    private val transformMatrix = Matrix()
    @Volatile
    private var lastRenderedFrameMs: Long = 0L
    @Volatile
    private var lastStallReportedMs: Long = 0L

    @Volatile
    private var isDetached: Boolean = false
    private var appliedCursorShape: String? = null

    private val decoder = PebbleAsyncVideoDecoder(
        listener = object : PebbleAsyncVideoDecoder.Listener {
            override fun onFrameRendered(
                sessionId: Long,
                width: Int,
                height: Int,
                codecLabel: String,
                isIdleHeartbeat: Boolean,
            ) {
                if (isDetached || sessionId != sessionSeq.get()) return
                // Zero mainHandler.post on steady-state frames: only hop to main thread
                // when transitioning back from StillJPEG visibility.
                if (!decodeShowingTexture) {
                    stillJpegGen.incrementAndGet()
                    decodeShowingTexture = true
                    mainHandler.post {
                        if (isDetached) return@post
                        if (textureView.visibility != View.VISIBLE) {
                            textureView.visibility = View.VISIBLE
                            jpegImageView.visibility = View.GONE
                        }
                    }
                }
                checkFrameStall(codecLabel, isIdleHeartbeat)
                controller.onFrameRendered?.invoke(width, height, codecLabel, isIdleHeartbeat)
            }

            override fun onVideoSizeChanged(width: Int, height: Int) {
                if (isDetached) return
                decodeShowingTexture = true
                mainHandler.post {
                    if (isDetached) return@post
                    if (videoW != width || videoH != height) {
                        videoW = width
                        videoH = height
                        updateAspectFitTransform()
                    }
                    if (textureView.visibility != View.VISIBLE) {
                        textureView.visibility = View.VISIBLE
                        jpegImageView.visibility = View.GONE
                    }
                }
            }

            override fun onDecodeError(sessionId: Long, message: String) {
                if (sessionId != sessionSeq.get()) return
                notifyDecodeError(message)
            }

            override fun onRequestKeyframe() {
                controller.onRequestKeyframe?.invoke()
            }

            override fun onDecodeLatencySample(decodeMs: Double) {
                controller.onDecodeLatencySample?.invoke(decodeMs)
            }

            override fun onFramesDropped(count: Int) {
                controller.onFramesDropped?.invoke(count)
            }

            override fun onQueueDepthChanged(depth: Int) {
                controller.onQueueDepthChanged?.invoke(depth)
            }
        },
        threadName = "pebble-v2-decode",
        logTag = "PebbleV2Decoder",
    )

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

    init {
        textureView.surfaceTextureListener = this
        addView(textureView, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))
        addView(jpegImageView, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))
        decoder.beginSession(sessionSeq.get())
        controller.attach(this)
    }

    override fun onAttachedToWindow() {
        super.onAttachedToWindow()
        isDetached = false
        decoder.ensureDecodeHandler()
        if (textureView.isAvailable) {
            textureView.surfaceTexture?.let { st ->
                decoder.attachSurface(Surface(st), onlyIfMissing = true)
            }
        }
        controller.attach(this)
    }

    override fun onDetachedFromWindow() {
        isDetached = true
        stillJpegGen.incrementAndGet()
        synchronized(jpegLock) {
            stillJpegLoopEpoch++
            latestStillJpeg = null
            stillJpegScheduled = false
            stillJpegExecutor?.shutdownNow()
            stillJpegExecutor = null
        }
        controller.detach(this)
        decoder.shutdown()
        super.onDetachedFromWindow()
    }

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        super.onSizeChanged(w, h, oldw, oldh)
        updateAspectFitTransform()
    }

    override fun onSurfaceTextureAvailable(st: SurfaceTexture, width: Int, height: Int) {
        decoder.attachSurface(Surface(st))
        updateAspectFitTransform()
    }

    override fun onSurfaceTextureSizeChanged(st: SurfaceTexture, width: Int, height: Int) {
        updateAspectFitTransform()
    }

    override fun onSurfaceTextureDestroyed(st: SurfaceTexture): Boolean {
        return decoder.detachSurface(st)
    }

    override fun onSurfaceTextureUpdated(st: SurfaceTexture) = Unit

    fun resetDecoder(clearFrame: Boolean) {
        synchronized(jpegLock) {
            latestStillJpeg = null
        }
        val nextSession = sessionSeq.incrementAndGet()
        decoder.beginSession(nextSession)
        decoder.postOnDecodeThreadIfAlive {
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

    fun releaseForBackground() {
        stillJpegGen.incrementAndGet()
        synchronized(jpegLock) {
            stillJpegLoopEpoch++
            latestStillJpeg = null
            stillJpegScheduled = false
            stillJpegExecutor?.shutdownNow()
            stillJpegExecutor = null
        }
        val nextSession = sessionSeq.incrementAndGet()
        decoder.beginSession(nextSession)
        decoder.reset()
        decoder.postOnDecodeThreadIfAlive {
            lastRenderedFrameMs = 0L
            lastStallReportedMs = 0L
        }
        if (!isDetached) {
            mainHandler.post {
                jpegImageView.setImageBitmap(null)
                jpegImageView.visibility = View.GONE
                textureView.visibility = View.VISIBLE
            }
        }
    }

    fun enqueueCodecConfig(header: DesktopV2FrameHeader, config: DesktopV2CodecConfig) {
        if (isDetached) return
        val csd = DesktopV2Wire.buildMediaCodecCsd(config, isHevc = header.isHevc)
        if (csd == null) {
            notifyDecodeError("Missing SPS/PPS/VPS in V2 CodecConfig")
            return
        }
        decoder.updateCodecConfig(
            sessionId = sessionSeq.get(),
            isHevc = header.isHevc,
            width = header.width,
            height = header.height,
            newCsd0 = csd.first,
            newCsd1 = csd.second,
            configureImmediately = true,
        )
    }

    fun enqueueVideoFrame(header: DesktopV2FrameHeader, raw: ByteArray, offset: Int, length: Int) {
        if (isDetached) return
        decoder.enqueueFrame(
            sessionId = sessionSeq.get(),
            raw = raw,
            buffer = null,
            offset = offset,
            length = length,
            width = header.width,
            height = header.height,
            isKey = header.isKey,
            isHevc = header.isHevc,
            isLengthPrefixed = true,
            isIdleHeartbeat = header.isIdleHeartbeat,
            isDiscontinuity = header.isDiscontinuity,
            ptsUs = header.ptsUs,
            trackFrame = true,
        )
    }

    fun enqueueVideoFrameBuffer(header: DesktopV2FrameHeader, buffer: ByteBuffer, offset: Int, length: Int) {
        if (isDetached) return
        decoder.enqueueFrame(
            sessionId = sessionSeq.get(),
            raw = null,
            buffer = buffer,
            offset = offset,
            length = length,
            width = header.width,
            height = header.height,
            isKey = header.isKey,
            isHevc = header.isHevc,
            isLengthPrefixed = true,
            isIdleHeartbeat = header.isIdleHeartbeat,
            isDiscontinuity = header.isDiscontinuity,
            ptsUs = header.ptsUs,
            trackFrame = true,
        )
    }

    fun enqueueStillJpeg(header: DesktopV2FrameHeader, raw: ByteArray, offset: Int, length: Int) {
        if (isDetached) return
        var executorToRun: ExecutorService? = null
        var epochToRun: Long = 0L
        synchronized(jpegLock) {
            if (isDetached) return
            latestStillJpeg = PendingStillJpeg(header, raw, offset, length)
            if (!stillJpegScheduled) {
                stillJpegScheduled = true
                executorToRun = ensureStillJpegExecutorLocked()
                epochToRun = stillJpegLoopEpoch
            }
        }
        val exec = executorToRun ?: return
        try {
            exec.execute { processStillJpegLoop(epochToRun) }
        } catch (_: Throwable) {
            synchronized(jpegLock) {
                if (stillJpegLoopEpoch == epochToRun) {
                    stillJpegScheduled = false
                }
            }
        }
    }

    private fun processStillJpegLoop(ownerEpoch: Long) {
        while (true) {
            if (isDetached || Thread.currentThread().isInterrupted) return
            val next = synchronized(jpegLock) {
                if (stillJpegLoopEpoch != ownerEpoch) {
                    return
                }
                val item = latestStillJpeg
                latestStillJpeg = null
                if (item == null) {
                    stillJpegScheduled = false
                }
                item
            } ?: return

            val genBeforeDecode = stillJpegGen.get()
            val bmp: Bitmap = runCatching {
                BitmapFactory.decodeByteArray(next.raw, next.offset, next.length)
            }.getOrNull() ?: continue

            val w = next.header.width.takeIf { it > 0 } ?: bmp.width
            val h = next.header.height.takeIf { it > 0 } ?: bmp.height
            if (isDetached || Thread.currentThread().isInterrupted) {
                if (!bmp.isRecycled) bmp.recycle()
                return
            }
            if (stillJpegGen.get() != genBeforeDecode) {
                if (!bmp.isRecycled) bmp.recycle()
                continue
            }
            val posted = mainHandler.post {
                if (isDetached || stillJpegGen.get() != genBeforeDecode) {
                    if (!bmp.isRecycled) bmp.recycle()
                    return@post
                }
                decodeShowingTexture = false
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
            if (!posted && !bmp.isRecycled) {
                bmp.recycle()
            }
        }
    }

    private fun notifyDecodeError(reason: String) {
        mainHandler.post {
            controller.onHardwareDecodeFailed?.invoke(reason)
        }
    }

    fun setCursorShape(shape: String) {
        if (isDetached) return
        if (Looper.myLooper() == Looper.getMainLooper()) {
            applyCursorShapeOnMain(shape)
        } else {
            mainHandler.post { applyCursorShapeOnMain(shape) }
        }
    }

    private fun applyCursorShapeOnMain(shape: String) {
        if (isDetached || appliedCursorShape == shape) return
        appliedCursorShape = shape
        val iconType = DesktopVideoDecoderController.mapCursorShapeToPointerIconType(shape)
        pointerIcon = PointerIcon.getSystemIcon(context, iconType)
    }

    private fun updateAspectFitTransform() {
        if (PebbleAsyncVideoDecoder.computeAspectFitMatrix(width, height, videoW, videoH, transformMatrix)) {
            textureView.setTransform(transformMatrix)
        }
    }
}
