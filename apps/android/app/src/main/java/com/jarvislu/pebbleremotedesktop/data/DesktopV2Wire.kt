package com.jarvislu.pebbleremotedesktop.data

import okio.ByteString
import java.nio.ByteBuffer

/**
 * Pebble Desktop V2 binary frame protocol (36-byte big-endian header) matching
 * `pebble-kit/desktop/v2/wire.go`.
 *
 * Header layout (36 bytes, big-endian):
 *   [0]     Version      (0x02)
 *   [1]     MsgType      (0x01=CodecConfig, 0x02=VideoFrame, 0x03=StillJPEG)
 *   [2]     Codec        (0x01=H264, 0x02=HEVC, 0x03=JPEG)
 *   [3]     Flags        (bit0=Key, bit1=ConfigChanged, bit2=Discontinuity, bit3=RemoteFallback, bit4=IdleHeartbeat)
 *   [4:6]   StreamEpoch  (uint16)
 *   [6:8]   Reserved     (uint16)
 *   [8:16]  PTSUs        (uint64)
 *   [16:20] Seq          (uint32)
 *   [20:24] PayloadLen   (uint32)
 *   [24:26] Width        (uint16)
 *   [26:28] Height       (uint16)
 *   [28:30] LogicalW     (uint16)
 *   [30:32] LogicalH     (uint16)
 *   [32:34] LogicalX     (int16, signed)
 *   [34:36] LogicalY     (int16, signed)
 */
object DesktopV2Wire {
    const val WIRE_VERSION: Int = 0x02
    const val HEADER_SIZE: Int = 36

    const val MSG_CODEC_CONFIG: Int = 0x01
    const val MSG_VIDEO_FRAME: Int = 0x02
    const val MSG_STILL_JPEG: Int = 0x03

    const val CODEC_H264: Int = 0x01
    const val CODEC_HEVC: Int = 0x02
    const val CODEC_JPEG: Int = 0x03

    const val FLAG_KEY: Int = 0x01
    const val FLAG_CONFIG_CHANGED: Int = 0x02
    const val FLAG_DISCONTINUITY: Int = 0x04
    const val FLAG_REMOTE_FALLBACK: Int = 0x08
    const val FLAG_IDLE_HEARTBEAT: Int = 0x10

    const val ERR_SCREEN_RECORDING_DENIED = "screen_recording_denied"
    const val ERR_ACCESSIBILITY_DENIED = "accessibility_denied"
    const val ERR_CAPTURE_STALLED = "capture_stalled"
    const val ERR_CAPTURE_INTERRUPTED = "capture_interrupted"
    const val ERR_STREAM_TIMEOUT = "stream_timeout"
    const val ERR_DECODER_FAILED = "decoder_failed"
    const val ERR_TARGET_OFFLINE = "target_offline"

    fun codecLabel(codec: Int): String = when (codec) {
        CODEC_H264 -> "H.264"
        CODEC_HEVC -> "HEVC"
        CODEC_JPEG -> "JPEG"
        else -> "UNKNOWN"
    }

    /**
     * Zero-copy header parser for Okio [ByteString] frames received on the WebSocket thread,
     * avoiding a full-frame `toByteArray()` copy on every 60fps video frame.
     */
    fun parseHeader(bytes: ByteString): DesktopV2FrameHeader? {
        val totalLen = bytes.size
        if (totalLen < HEADER_SIZE) return null

        val version = bytes[0].toInt() and 0xFF
        if (version != WIRE_VERSION) return null

        val msgType = bytes[1].toInt() and 0xFF
        if (msgType != MSG_CODEC_CONFIG && msgType != MSG_VIDEO_FRAME && msgType != MSG_STILL_JPEG) {
            return null
        }

        val codec = bytes[2].toInt() and 0xFF
        if (codec != CODEC_H264 && codec != CODEC_HEVC && codec != CODEC_JPEG) {
            return null
        }

        if (msgType == MSG_STILL_JPEG && codec != CODEC_JPEG) return null
        if ((msgType == MSG_CODEC_CONFIG || msgType == MSG_VIDEO_FRAME) && codec == CODEC_JPEG) return null

        val flags = bytes[3].toInt() and 0xFF
        val streamEpoch = ((bytes[4].toInt() and 0xFF) shl 8) or (bytes[5].toInt() and 0xFF)
        val reserved = ((bytes[6].toInt() and 0xFF) shl 8) or (bytes[7].toInt() and 0xFF)
        val ptsUs = ((bytes[8].toLong() and 0xFFL) shl 56) or
            ((bytes[9].toLong() and 0xFFL) shl 48) or
            ((bytes[10].toLong() and 0xFFL) shl 40) or
            ((bytes[11].toLong() and 0xFFL) shl 32) or
            ((bytes[12].toLong() and 0xFFL) shl 24) or
            ((bytes[13].toLong() and 0xFFL) shl 16) or
            ((bytes[14].toLong() and 0xFFL) shl 8) or
            (bytes[15].toLong() and 0xFFL)
        val seq = ((bytes[16].toLong() and 0xFFL) shl 24) or
            ((bytes[17].toLong() and 0xFFL) shl 16) or
            ((bytes[18].toLong() and 0xFFL) shl 8) or
            (bytes[19].toLong() and 0xFFL)
        val payloadLen = ((bytes[20].toLong() and 0xFFL) shl 24) or
            ((bytes[21].toLong() and 0xFFL) shl 16) or
            ((bytes[22].toLong() and 0xFFL) shl 8) or
            (bytes[23].toLong() and 0xFFL)
        if (totalLen.toLong() != HEADER_SIZE.toLong() + payloadLen) return null

        val width = ((bytes[24].toInt() and 0xFF) shl 8) or (bytes[25].toInt() and 0xFF)
        val height = ((bytes[26].toInt() and 0xFF) shl 8) or (bytes[27].toInt() and 0xFF)
        if (width <= 0 || height <= 0) return null

        val logicalW = ((bytes[28].toInt() and 0xFF) shl 8) or (bytes[29].toInt() and 0xFF)
        val logicalH = ((bytes[30].toInt() and 0xFF) shl 8) or (bytes[31].toInt() and 0xFF)
        val logicalX = (((bytes[32].toInt() and 0xFF) shl 8) or (bytes[33].toInt() and 0xFF)).toShort().toInt()
        val logicalY = (((bytes[34].toInt() and 0xFF) shl 8) or (bytes[35].toInt() and 0xFF)).toShort().toInt()

        return DesktopV2FrameHeader(
            version = version,
            msgType = msgType,
            codec = codec,
            flags = flags,
            streamEpoch = streamEpoch,
            reserved = reserved,
            ptsUs = ptsUs,
            seq = seq,
            payloadLen = payloadLen,
            width = width,
            height = height,
            logicalW = logicalW,
            logicalH = logicalH,
            logicalX = logicalX,
            logicalY = logicalY,
        )
    }

    fun parseHeader(
        raw: ByteArray,
        offset: Int = 0,
        totalLen: Int = raw.size - offset,
    ): DesktopV2FrameHeader? {
        if (offset < 0 || totalLen < HEADER_SIZE || offset + totalLen > raw.size) return null

        val version = u8(raw, offset + 0)
        if (version != WIRE_VERSION) return null

        val msgType = u8(raw, offset + 1)
        if (msgType != MSG_CODEC_CONFIG && msgType != MSG_VIDEO_FRAME && msgType != MSG_STILL_JPEG) {
            return null
        }

        val codec = u8(raw, offset + 2)
        if (codec != CODEC_H264 && codec != CODEC_HEVC && codec != CODEC_JPEG) {
            return null
        }

        // Enforce wire codec <-> msgType consistency
        if (msgType == MSG_STILL_JPEG && codec != CODEC_JPEG) return null
        if ((msgType == MSG_CODEC_CONFIG || msgType == MSG_VIDEO_FRAME) && codec == CODEC_JPEG) return null

        val flags = u8(raw, offset + 3)
        val streamEpoch = u16be(raw, offset + 4)
        val reserved = u16be(raw, offset + 6)
        val ptsUs = u64be(raw, offset + 8)
        val seq = u32be(raw, offset + 16)
        val payloadLen = u32be(raw, offset + 20)
        if (totalLen.toLong() != HEADER_SIZE.toLong() + payloadLen) return null

        val width = u16be(raw, offset + 24)
        val height = u16be(raw, offset + 26)
        if (width <= 0 || height <= 0) return null

        val logicalW = u16be(raw, offset + 28)
        val logicalH = u16be(raw, offset + 30)
        val logicalX = i16be(raw, offset + 32)
        val logicalY = i16be(raw, offset + 34)

        return DesktopV2FrameHeader(
            version = version,
            msgType = msgType,
            codec = codec,
            flags = flags,
            streamEpoch = streamEpoch,
            reserved = reserved,
            ptsUs = ptsUs,
            seq = seq,
            payloadLen = payloadLen,
            width = width,
            height = height,
            logicalW = logicalW,
            logicalH = logicalH,
            logicalX = logicalX,
            logicalY = logicalY,
        )
    }

    /**
     * Encodes a 36-byte big-endian Desktop V2 frame header + payload (used for conformance & unit tests).
     */
    fun encodeFrame(header: DesktopV2FrameHeader, payload: ByteArray): ByteArray {
        val out = ByteArray(HEADER_SIZE + payload.size)
        out[0] = (header.version and 0xFF).toByte()
        out[1] = (header.msgType and 0xFF).toByte()
        out[2] = (header.codec and 0xFF).toByte()
        out[3] = (header.flags and 0xFF).toByte()
        putU16be(out, 4, header.streamEpoch)
        putU16be(out, 6, header.reserved)
        putU64be(out, 8, header.ptsUs)
        putU32be(out, 16, header.seq)
        putU32be(out, 20, payload.size.toLong())
        putU16be(out, 24, header.width)
        putU16be(out, 26, header.height)
        putU16be(out, 28, header.logicalW)
        putU16be(out, 30, header.logicalH)
        putU16be(out, 32, header.logicalX and 0xFFFF)
        putU16be(out, 34, header.logicalY and 0xFFFF)
        if (payload.isNotEmpty()) {
            System.arraycopy(payload, 0, out, HEADER_SIZE, payload.size)
        }
        return out
    }

    private val ANNEX_B_START_CODE = byteArrayOf(0x00, 0x00, 0x00, 0x01)
    private val EMPTY_BYTES = ByteArray(0)

    /**
     * Zero-copy overload parsing a V2 CodecConfig payload directly from an Okio [ByteString]
     * without copying the entire WebSocket frame into a temporary `ByteArray`.
     */
    fun parseCodecConfig(
        bytes: ByteString,
        offset: Int = HEADER_SIZE,
        length: Int = bytes.size - offset,
    ): DesktopV2CodecConfig? {
        if (offset < 0 || length < 4 || offset + length > bytes.size) return null
        val end = offset + length
        var pos = offset

        val codecStrLen = u8(bytes, pos)
        pos += 1
        if (pos + codecStrLen > end) return null
        val codecStr = bytes.substring(pos, pos + codecStrLen).utf8()
        pos += codecStrLen

        if (pos + 2 > end) return null
        val descLen = u16be(bytes, pos)
        pos += 2
        if (pos + descLen > end) return null
        val description = if (descLen > 0) bytes.substring(pos, pos + descLen).toByteArray() else EMPTY_BYTES
        pos += descLen

        if (pos + 1 > end) return null
        val psCount = u8(bytes, pos)
        pos += 1

        val paramSets = ArrayList<DesktopV2ParamSet>(psCount)
        for (i in 0 until psCount) {
            if (pos + 3 > end) return null
            val nalType = u8(bytes, pos)
            val nalLen = u16be(bytes, pos + 1)
            pos += 3
            if (nalLen == 0 || pos + nalLen > end) return null
            val nalData = bytes.substring(pos, pos + nalLen).toByteArray()
            pos += nalLen
            paramSets.add(DesktopV2ParamSet(nalType = nalType, data = nalData))
        }
        if (pos != end) return null

        return DesktopV2CodecConfig(
            codecStr = codecStr,
            description = description,
            paramSets = paramSets,
        )
    }

    /**
     * Parses a V2 CodecConfig payload:
     *   [codecStrLen:u8][codecStr:utf8][descLen:u16be][description:bytes][psCount:u8]
     *   repeated psCount times: [nalType:u8][nalLen:u16be][nalData:bytes]
     */
    fun parseCodecConfig(
        raw: ByteArray,
        offset: Int = HEADER_SIZE,
        length: Int = raw.size - offset,
    ): DesktopV2CodecConfig? {
        if (offset < 0 || length < 4 || offset + length > raw.size) return null
        val end = offset + length
        var pos = offset

        val codecStrLen = u8(raw, pos)
        pos += 1
        if (pos + codecStrLen > end) return null
        val codecStr = String(raw, pos, codecStrLen, Charsets.UTF_8)
        pos += codecStrLen

        if (pos + 2 > end) return null
        val descLen = u16be(raw, pos)
        pos += 2
        if (pos + descLen > end) return null
        val description = if (descLen > 0) raw.copyOfRange(pos, pos + descLen) else EMPTY_BYTES
        pos += descLen

        if (pos + 1 > end) return null
        val psCount = u8(raw, pos)
        pos += 1

        val paramSets = ArrayList<DesktopV2ParamSet>(psCount)
        for (i in 0 until psCount) {
            if (pos + 3 > end) return null
            val nalType = u8(raw, pos)
            val nalLen = u16be(raw, pos + 1)
            pos += 3
            if (nalLen == 0 || pos + nalLen > end) return null
            val nalData = raw.copyOfRange(pos, pos + nalLen)
            pos += nalLen
            paramSets.add(DesktopV2ParamSet(nalType = nalType, data = nalData))
        }
        if (pos != end) return null

        return DesktopV2CodecConfig(
            codecStr = codecStr,
            description = description,
            paramSets = paramSets,
        )
    }

    /**
     * Builds Android MediaCodec `csd-0` (and optional `csd-1` for H.264) in Annex-B format.
     * - HEVC: VPS (32) + SPS (33) + PPS (34) concatenated into `csd-0`.
     * - H.264: SPS (7) in `csd-0`, PPS (8) in `csd-1`.
     */
    fun buildMediaCodecCsd(
        config: DesktopV2CodecConfig,
        isHevc: Boolean,
    ): Pair<ByteArray, ByteArray?>? {
        val paramSets = config.paramSets
        return if (isHevc) {
            var vpsSize = 0
            var spsSize = 0
            var ppsSize = 0
            for (i in 0 until paramSets.size) {
                val ps = paramSets[i]
                when (ps.nalType) {
                    32 -> vpsSize += 4 + ps.data.size
                    33 -> spsSize += 4 + ps.data.size
                    34 -> ppsSize += 4 + ps.data.size
                }
            }
            if (vpsSize == 0 || spsSize == 0 || ppsSize == 0) return null
            val csd0 = ByteArray(vpsSize + spsSize + ppsSize)
            var vpsPos = 0
            var spsPos = vpsSize
            var ppsPos = vpsSize + spsSize
            for (i in 0 until paramSets.size) {
                val ps = paramSets[i]
                val data = ps.data
                when (ps.nalType) {
                    32 -> {
                        System.arraycopy(ANNEX_B_START_CODE, 0, csd0, vpsPos, 4)
                        vpsPos += 4
                        System.arraycopy(data, 0, csd0, vpsPos, data.size)
                        vpsPos += data.size
                    }
                    33 -> {
                        System.arraycopy(ANNEX_B_START_CODE, 0, csd0, spsPos, 4)
                        spsPos += 4
                        System.arraycopy(data, 0, csd0, spsPos, data.size)
                        spsPos += data.size
                    }
                    34 -> {
                        System.arraycopy(ANNEX_B_START_CODE, 0, csd0, ppsPos, 4)
                        ppsPos += 4
                        System.arraycopy(data, 0, csd0, ppsPos, data.size)
                        ppsPos += data.size
                    }
                }
            }
            csd0 to null
        } else {
            var spsSize = 0
            var ppsSize = 0
            for (i in 0 until paramSets.size) {
                val ps = paramSets[i]
                when (ps.nalType) {
                    7 -> spsSize += 4 + ps.data.size
                    8 -> ppsSize += 4 + ps.data.size
                }
            }
            if (spsSize == 0 || ppsSize == 0) return null
            val csd0 = ByteArray(spsSize)
            val csd1 = ByteArray(ppsSize)
            var spsPos = 0
            var ppsPos = 0
            for (i in 0 until paramSets.size) {
                val ps = paramSets[i]
                val data = ps.data
                when (ps.nalType) {
                    7 -> {
                        System.arraycopy(ANNEX_B_START_CODE, 0, csd0, spsPos, 4)
                        spsPos += 4
                        System.arraycopy(data, 0, csd0, spsPos, data.size)
                        spsPos += data.size
                    }
                    8 -> {
                        System.arraycopy(ANNEX_B_START_CODE, 0, csd1, ppsPos, 4)
                        ppsPos += 4
                        System.arraycopy(data, 0, csd1, ppsPos, data.size)
                        ppsPos += data.size
                    }
                }
            }
            csd0 to csd1
        }
    }

    /**
     * Zero-copy overload converting 4-byte length-prefixed AVCC/HVCC NALUs directly from a
     * read-only [ByteBuffer] (e.g. `okio.ByteString.asByteBuffer()`) into `dst` without an
     * intermediate `ByteArray` copy.
     */
    fun writeLengthPrefixedAsAnnexB(
        src: ByteBuffer,
        offset: Int,
        length: Int,
        dst: ByteBuffer,
    ): Int {
        if (offset < 0 || length <= 4 || offset + length > src.limit() || dst.remaining() < length) {
            return -1
        }
        val startPos = dst.position()
        val end = offset + length
        var pos = offset
        var count = 0
        val dup = src.duplicate()
        while (pos < end) {
            if (pos + 4 > end) {
                dst.position(startPos)
                return -1
            }
            val nalLen = ((src.get(pos).toLong() and 0xFFL) shl 24) or
                ((src.get(pos + 1).toLong() and 0xFFL) shl 16) or
                ((src.get(pos + 2).toLong() and 0xFFL) shl 8) or
                (src.get(pos + 3).toLong() and 0xFFL)
            if (nalLen <= 0L || pos.toLong() + 4L + nalLen > end.toLong()) {
                dst.position(startPos)
                return -1
            }
            val lenInt = nalLen.toInt()
            dst.put(ANNEX_B_START_CODE)
            dup.limit(pos + 4 + lenInt)
            dup.position(pos + 4)
            dst.put(dup)
            pos += 4 + lenInt
            count += 1
        }
        if (count <= 0 || pos != end) {
            dst.position(startPos)
            return -1
        }
        return length
    }

    /**
     * Converts 4-byte length-prefixed AVCC/HVCC NALUs into Annex-B (`00 00 00 01`) directly into `dst`.
     * Returns total bytes written, or -1 if malformed or destination buffer is too small.
     */
    fun writeLengthPrefixedAsAnnexB(
        src: ByteArray,
        offset: Int,
        length: Int,
        dst: ByteBuffer,
    ): Int {
        if (offset < 0 || length <= 4 || offset + length > src.size || dst.remaining() < length) {
            return -1
        }
        val startPos = dst.position()
        val end = offset + length
        var pos = offset
        var count = 0
        while (pos < end) {
            if (pos + 4 > end) {
                dst.position(startPos)
                return -1
            }
            val nalLen = u32be(src, pos)
            if (nalLen <= 0L || pos.toLong() + 4L + nalLen > end.toLong()) {
                dst.position(startPos)
                return -1
            }
            val lenInt = nalLen.toInt()
            dst.put(ANNEX_B_START_CODE)
            dst.put(src, pos + 4, lenInt)
            pos += 4 + lenInt
            count += 1
        }
        if (count <= 0 || pos != end) {
            dst.position(startPos)
            return -1
        }
        return length
    }

    private fun u8(buf: ByteArray, idx: Int): Int = buf[idx].toInt() and 0xFF

    private fun u16be(buf: ByteArray, idx: Int): Int =
        ((buf[idx].toInt() and 0xFF) shl 8) or (buf[idx + 1].toInt() and 0xFF)

    private fun i16be(buf: ByteArray, idx: Int): Int =
        (((buf[idx].toInt() and 0xFF) shl 8) or (buf[idx + 1].toInt() and 0xFF)).toShort().toInt()

    private fun u32be(buf: ByteArray, idx: Int): Long =
        ((buf[idx].toLong() and 0xFFL) shl 24) or
            ((buf[idx + 1].toLong() and 0xFFL) shl 16) or
            ((buf[idx + 2].toLong() and 0xFFL) shl 8) or
            (buf[idx + 3].toLong() and 0xFFL)

    private fun u64be(buf: ByteArray, idx: Int): Long =
        ((buf[idx].toLong() and 0xFFL) shl 56) or
            ((buf[idx + 1].toLong() and 0xFFL) shl 48) or
            ((buf[idx + 2].toLong() and 0xFFL) shl 40) or
            ((buf[idx + 3].toLong() and 0xFFL) shl 32) or
            ((buf[idx + 4].toLong() and 0xFFL) shl 24) or
            ((buf[idx + 5].toLong() and 0xFFL) shl 16) or
            ((buf[idx + 6].toLong() and 0xFFL) shl 8) or
            (buf[idx + 7].toLong() and 0xFFL)

    private fun putU16be(buf: ByteArray, idx: Int, value: Int) {
        buf[idx] = ((value ushr 8) and 0xFF).toByte()
        buf[idx + 1] = (value and 0xFF).toByte()
    }

    private fun putU32be(buf: ByteArray, idx: Int, value: Long) {
        buf[idx] = ((value ushr 24) and 0xFFL).toByte()
        buf[idx + 1] = ((value ushr 16) and 0xFFL).toByte()
        buf[idx + 2] = ((value ushr 8) and 0xFFL).toByte()
        buf[idx + 3] = (value and 0xFFL).toByte()
    }

    private fun putU64be(buf: ByteArray, idx: Int, value: Long) {
        buf[idx] = ((value ushr 56) and 0xFFL).toByte()
        buf[idx + 1] = ((value ushr 48) and 0xFFL).toByte()
        buf[idx + 2] = ((value ushr 40) and 0xFFL).toByte()
        buf[idx + 3] = ((value ushr 32) and 0xFFL).toByte()
        buf[idx + 4] = ((value ushr 24) and 0xFFL).toByte()
        buf[idx + 5] = ((value ushr 16) and 0xFFL).toByte()
        buf[idx + 6] = ((value ushr 8) and 0xFFL).toByte()
        buf[idx + 7] = (value and 0xFFL).toByte()
    }
}

data class DesktopV2FrameHeader(
    val version: Int = DesktopV2Wire.WIRE_VERSION,
    val msgType: Int,
    val codec: Int,
    val flags: Int = 0,
    val streamEpoch: Int = 0,
    val reserved: Int = 0,
    val ptsUs: Long = 0L,
    val seq: Long = 0L,
    val payloadLen: Long = 0L,
    val width: Int,
    val height: Int,
    val logicalW: Int = width,
    val logicalH: Int = height,
    val logicalX: Int = 0,
    val logicalY: Int = 0,
) {
    val isKey: Boolean get() = (flags and DesktopV2Wire.FLAG_KEY) != 0
    val isConfigChanged: Boolean get() = (flags and DesktopV2Wire.FLAG_CONFIG_CHANGED) != 0
    val isDiscontinuity: Boolean get() = (flags and DesktopV2Wire.FLAG_DISCONTINUITY) != 0
    val isRemoteFallback: Boolean get() = (flags and DesktopV2Wire.FLAG_REMOTE_FALLBACK) != 0
    val isIdleHeartbeat: Boolean get() = (flags and DesktopV2Wire.FLAG_IDLE_HEARTBEAT) != 0
    val isHevc: Boolean get() = codec == DesktopV2Wire.CODEC_HEVC
    val codecName: String get() = DesktopV2Wire.codecLabel(codec)
}

data class DesktopV2ParamSet(
    val nalType: Int,
    val data: ByteArray,
) {
    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is DesktopV2ParamSet) return false
        return nalType == other.nalType && data.contentEquals(other.data)
    }

    override fun hashCode(): Int = 31 * nalType + data.contentHashCode()
}

data class DesktopV2CodecConfig(
    val codecStr: String,
    val description: ByteArray,
    val paramSets: List<DesktopV2ParamSet>,
) {
    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is DesktopV2CodecConfig) return false
        return codecStr == other.codecStr &&
            description.contentEquals(other.description) &&
            paramSets == other.paramSets
    }

    override fun hashCode(): Int {
        var r = codecStr.hashCode()
        r = 31 * r + description.contentHashCode()
        r = 31 * r + paramSets.hashCode()
        return r
    }
}
