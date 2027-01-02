package com.jarvislu.pebbleremotedesktop.ui.components
import ai.pebble.desktop.PebbleAsyncVideoDecoder
import ai.pebble.desktop.PebbleMediaCodecTuning

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Matrix
import android.graphics.SurfaceTexture
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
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
 * Thread-safe epoch & generation guard for still-JPEG executor scheduling and safe bitmap recycling.
 * Prevents stale worker epochs from draining new items after detach/background release (67cdcedd).
 */
internal class StillJpegEpochGuard<T : Any> {
    private val lock = Any()
    private val gen = AtomicLong(0L)
    private var epoch: Long = 0L
    private var scheduled: Boolean = false
    private var latest: T? = null

    fun currentGeneration(): Long = gen.get()

    /** Advances only the decode generation (e.g. when video texture takes over from still-JPEG). */
    fun bumpGeneration(): Long = gen.incrementAndGet()

    /**
     * Stores [item] as the latest pending frame. Returns the owner epoch if a new worker loop
     * should be scheduled, or `null` if a worker is already scheduled for the current epoch.
     */
    fun enqueue(item: T): Long? = synchronized(lock) {
        latest = item
        if (scheduled) return null
        scheduled = true
        epoch
    }

    /** Clears the scheduled flag if [ownerEpoch] is still current after executor rejection. */
    fun onExecuteRejected(ownerEpoch: Long) = synchronized(lock) {
        if (epoch == ownerEpoch) {
            scheduled = false
        }
    }

    /**
     * Polls the next pending item for [ownerEpoch]. Returns `null` if the epoch has been
     * invalidated or the queue is empty (clearing `scheduled` when empty).
     */
    fun pollNext(ownerEpoch: Long): T? = synchronized(lock) {
        if (epoch != ownerEpoch) return null
        val item = latest
        latest = null
        if (item == null) {
            scheduled = false
        }
        item
    }

    fun clearPending() = synchronized(lock) {
        latest = null
    }

    /** Advances both generation and loop epoch, drops any queued item, and clears `scheduled`. */
    fun invalidate() {
        gen.incrementAndGet()
        synchronized(lock) {
            epoch++
            latest = null
            scheduled = false
        }
    }

    fun shouldApplyDecoded(genBeforeDecode: Long, detached: Boolean): Boolean =
        !detached && gen.get() == genBeforeDecode
}

/**
 * Monotonic-clock frame stall detector.
 * Uses [clockMs] (defaults to [SystemClock.elapsedRealtime]) so NTP/wall-clock jumps
 * never trigger false stall alerts or emit negative `gapMs`.
 */
internal class FrameStallDetector(
    private val stallThresholdMs: Long = STALL_THRESHOLD_MS,
    private val reportCooldownMs: Long = REPORT_COOLDOWN_MS,
    private val clockMs: () -> Long = { SystemClock.elapsedRealtime() },
) {
    @Volatile
    private var lastRenderedFrameMs: Long = UNSET_MS

    @Volatile
    private var lastStallReportedMs: Long = UNSET_MS

    /**
     * Records a rendered frame and returns the stall gap in milliseconds if a stall should
     * be reported, or `null` otherwise.
     */
    fun onFrameRendered(isIdleHeartbeat: Boolean): Long? {
        val nowMs = clockMs()
        val prevMs = lastRenderedFrameMs
        var reportedGap: Long? = null
        if (!isIdleHeartbeat && prevMs != UNSET_MS) {
            val gapMs = nowMs - prevMs
            if (gapMs >= stallThresholdMs) {
                val lastReport = lastStallReportedMs
                if (lastReport == UNSET_MS || (nowMs - lastReport) >= reportCooldownMs) {
                    lastStallReportedMs = nowMs
                    reportedGap = gapMs
                }
            }
        }
        lastRenderedFrameMs = nowMs
        return reportedGap
    }

    fun reset() {
        lastRenderedFrameMs = UNSET_MS
        lastStallReportedMs = UNSET_MS
    }

    companion object {
        const val STALL_THRESHOLD_MS = 250L
        const val REPORT_COOLDOWN_MS = 5_000L
        private const val UNSET_MS = -1L
    }
}

/**
 * Returns `true` only when [candidate] is non-null and differs from the currently attached
 * surface texture reference, avoiding redundant `Surface(st)` JNI allocations on re-attach.
 */
internal fun shouldAttachSurfaceOnWindowAttach(attached: Any?, candidate: Any?): Boolean =
    candidate != null && attached !== candidate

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

    private val jpegExecutorLock = Any()
    private val stillJpegGuard = StillJpegEpochGuard<PendingStillJpeg>()
    private var stillJpegExecutor: ExecutorService? = null

    private fun acquireStillJpegExecutorIfAttached(epochToRun: Long): ExecutorService? {
        synchronized(jpegExecutorLock) {
            if (isDetached) {
                stillJpegGuard.onExecuteRejected(epochToRun)
                return null
            }
            val cur = stillJpegExecutor
            if (cur != null && !cur.isShutdown) return cur
            return Executors.newSingleThreadExecutor { r ->
                Thread(r, "pebble-still-jpeg").apply { isDaemon = true }
            }.also { stillJpegExecutor = it }
        }
    }

    private fun shutdownStillJpegExecutor() {
        stillJpegGuard.invalidate()
        synchronized(jpegExecutorLock) {
            stillJpegExecutor?.shutdownNow()
            stillJpegExecutor = null
        }
    }

    private var videoW: Int = 0
    private var videoH: Int = 0
    @Volatile
    private var decodeShowingTexture: Boolean = true
    private val transformMatrix = Matrix()
    private val stallDetector = FrameStallDetector()
    @Volatile
    private var attachedSurfaceTexture: SurfaceTexture? = null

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
                    stillJpegGuard.bumpGeneration()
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
        val gapMs = stallDetector.onFrameRendered(isIdleHeartbeat)
        if (gapMs != null) {
            controller.onDecodeStall?.invoke(gapMs, codecLabel)
        }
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
                if (shouldAttachSurfaceOnWindowAttach(attachedSurfaceTexture, st)) {
                    attachedSurfaceTexture = st
                    decoder.attachSurface(Surface(st), onlyIfMissing = true)
                }
            }
        }
        controller.attach(this)
    }

    override fun onDetachedFromWindow() {
        isDetached = true
        attachedSurfaceTexture = null
        shutdownStillJpegExecutor()
        controller.detach(this)
        decoder.shutdown()
        super.onDetachedFromWindow()
    }

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        super.onSizeChanged(w, h, oldw, oldh)
        updateAspectFitTransform()
    }

    override fun onSurfaceTextureAvailable(st: SurfaceTexture, width: Int, height: Int) {
        attachedSurfaceTexture = st
        decoder.attachSurface(Surface(st))
        updateAspectFitTransform()
    }

    override fun onSurfaceTextureSizeChanged(st: SurfaceTexture, width: Int, height: Int) {
        updateAspectFitTransform()
    }

    override fun onSurfaceTextureDestroyed(st: SurfaceTexture): Boolean {
        if (attachedSurfaceTexture === st) {
            attachedSurfaceTexture = null
        }
        return decoder.detachSurface(st)
    }

    override fun onSurfaceTextureUpdated(st: SurfaceTexture) = Unit

    fun resetDecoder(clearFrame: Boolean) {
        stillJpegGuard.clearPending()
        val nextSession = sessionSeq.incrementAndGet()
        decoder.beginSession(nextSession)
        decoder.postOnDecodeThreadIfAlive {
            stallDetector.reset()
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
        shutdownStillJpegExecutor()
        val nextSession = sessionSeq.incrementAndGet()
        decoder.beginSession(nextSession)
        decoder.reset()
        decoder.postOnDecodeThreadIfAlive {
            stallDetector.reset()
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
        val epochToRun = stillJpegGuard.enqueue(PendingStillJpeg(header, raw, offset, length)) ?: return
        val exec = acquireStillJpegExecutorIfAttached(epochToRun) ?: return
        try {
            exec.execute { processStillJpegLoop(epochToRun) }
        } catch (_: Throwable) {
            stillJpegGuard.onExecuteRejected(epochToRun)
        }
    }

    private fun processStillJpegLoop(ownerEpoch: Long) {
        while (true) {
            if (isDetached || Thread.currentThread().isInterrupted) return
            val next = stillJpegGuard.pollNext(ownerEpoch) ?: return

            val genBeforeDecode = stillJpegGuard.currentGeneration()
            val bmp: Bitmap = runCatching {
                BitmapFactory.decodeByteArray(next.raw, next.offset, next.length)
            }.getOrNull() ?: continue

            val w = next.header.width.takeIf { it > 0 } ?: bmp.width
            val h = next.header.height.takeIf { it > 0 } ?: bmp.height
            if (isDetached || Thread.currentThread().isInterrupted) {
                if (!bmp.isRecycled) bmp.recycle()
                return
            }
            if (!stillJpegGuard.shouldApplyDecoded(genBeforeDecode, isDetached)) {
                if (!bmp.isRecycled) bmp.recycle()
                continue
            }
            val posted = mainHandler.post {
                if (!stillJpegGuard.shouldApplyDecoded(genBeforeDecode, isDetached)) {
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
