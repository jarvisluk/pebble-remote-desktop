package com.jarvislu.pebbleremotedesktop.data

import okio.ByteString
import java.nio.ByteBuffer

typealias DesktopV2FrameHeader = DesktopV2WireCore.FrameHeader
typealias DesktopV2ParamSet = DesktopV2WireCore.ParamSet
typealias DesktopV2CodecConfig = DesktopV2WireCore.CodecConfig

/**
 * Pebble Desktop V2 binary frame protocol facade delegating to the canonical
 * `DesktopV2WireCore` synced from `pebble-kit`, with Okio [ByteString] convenience overloads.
 */
object DesktopV2Wire {
    const val WIRE_VERSION: Int = DesktopV2WireCore.WIRE_VERSION
    const val HEADER_SIZE: Int = DesktopV2WireCore.HEADER_SIZE

    const val MSG_CODEC_CONFIG: Int = DesktopV2WireCore.MSG_CODEC_CONFIG
    const val MSG_VIDEO_FRAME: Int = DesktopV2WireCore.MSG_VIDEO_FRAME
    const val MSG_STILL_JPEG: Int = DesktopV2WireCore.MSG_STILL_JPEG

    const val CODEC_H264: Int = DesktopV2WireCore.CODEC_H264
    const val CODEC_HEVC: Int = DesktopV2WireCore.CODEC_HEVC
    const val CODEC_JPEG: Int = DesktopV2WireCore.CODEC_JPEG

    const val FLAG_KEY: Int = DesktopV2WireCore.FLAG_KEY
    const val FLAG_CONFIG_CHANGED: Int = DesktopV2WireCore.FLAG_CONFIG_CHANGED
    const val FLAG_DISCONTINUITY: Int = DesktopV2WireCore.FLAG_DISCONTINUITY
    const val FLAG_REMOTE_FALLBACK: Int = DesktopV2WireCore.FLAG_REMOTE_FALLBACK
    const val FLAG_IDLE_HEARTBEAT: Int = DesktopV2WireCore.FLAG_IDLE_HEARTBEAT

    const val ERR_SCREEN_RECORDING_DENIED: String = DesktopV2WireCore.ERR_SCREEN_RECORDING_DENIED
    const val ERR_ACCESSIBILITY_DENIED: String = DesktopV2WireCore.ERR_ACCESSIBILITY_DENIED
    const val ERR_CAPTURE_STALLED: String = DesktopV2WireCore.ERR_CAPTURE_STALLED
    const val ERR_CAPTURE_INTERRUPTED: String = DesktopV2WireCore.ERR_CAPTURE_INTERRUPTED
    const val ERR_STREAM_TIMEOUT: String = DesktopV2WireCore.ERR_STREAM_TIMEOUT
    const val ERR_DECODER_FAILED: String = DesktopV2WireCore.ERR_DECODER_FAILED
    const val ERR_TARGET_OFFLINE: String = DesktopV2WireCore.ERR_TARGET_OFFLINE

    fun codecLabel(codec: Int): String = DesktopV2WireCore.codecLabel(codec)

    /**
     * Zero-copy header parser for Okio [ByteString] frames received on the WebSocket thread,
     * avoiding a full-frame `toByteArray()` copy on every 60fps video frame.
     */
    fun parseHeader(bytes: ByteString): DesktopV2FrameHeader? =
        DesktopV2WireCore.parseHeader(bytes.asByteBuffer())

    fun parseHeader(
        raw: ByteArray,
        offset: Int = 0,
        totalLen: Int = raw.size - offset,
    ): DesktopV2FrameHeader? =
        DesktopV2WireCore.parseHeader(raw, offset, totalLen)

    /**
     * Encodes a 36-byte big-endian Desktop V2 frame header + payload (used for conformance & unit tests).
     */
    fun encodeFrame(header: DesktopV2FrameHeader, payload: ByteArray): ByteArray =
        DesktopV2WireCore.encodeFrame(header, payload)

    /**
     * Zero-copy overload parsing a V2 CodecConfig payload directly from an Okio [ByteString]
     * without copying the entire WebSocket frame into a temporary `ByteArray`.
     */
    fun parseCodecConfig(
        bytes: ByteString,
        offset: Int = HEADER_SIZE,
        length: Int = bytes.size - offset,
    ): DesktopV2CodecConfig? =
        DesktopV2WireCore.parseCodecConfig(bytes.asByteBuffer(), offset, length)

    /**
     * Parses a V2 CodecConfig payload:
     *   [codecStrLen:u8][codecStr:utf8][descLen:u16be][description:bytes][psCount:u8]
     *   repeated psCount times: [nalType:u8][nalLen:u16be][nalData:bytes]
     */
    fun parseCodecConfig(
        raw: ByteArray,
        offset: Int = HEADER_SIZE,
        length: Int = raw.size - offset,
    ): DesktopV2CodecConfig? =
        DesktopV2WireCore.parseCodecConfig(raw, offset, length)

    /**
     * Zero-copy raw byte check for periodic identical MSG_CODEC_CONFIG packets on
     * an Okio [ByteString], allowing callers to skip [parseCodecConfig] and CSD rebuilds.
     */
    fun matchesRawCodecConfig(
        frame: ByteString,
        payloadLen: Int,
        lastPayload: ByteString?,
    ): Boolean {
        if (lastPayload == null || payloadLen <= 0 || lastPayload.size != payloadLen) {
            return false
        }
        if (HEADER_SIZE + payloadLen > frame.size) {
            return false
        }
        return frame.rangeEquals(HEADER_SIZE, lastPayload, 0, payloadLen)
    }

    /**
     * Zero-DOM fast parser for periodic `{"type":"pong","ts":1734500000000}` messages on
     * the control/video WebSocket, avoiding `kotlinx.serialization` JSON tree allocation.
     * Returns `null` if the message is not a simple pong or cannot be parsed cleanly.
     */
    fun parsePongTsFast(raw: String): Long? {
        if (!raw.contains("\"pong\"")) return null
        val typeIdx = raw.indexOf("\"type\"")
        if (typeIdx < 0) return null
        var i = typeIdx + 6
        val n = raw.length
        while (i < n && (raw[i] == ' ' || raw[i] == '\t' || raw[i] == ':')) i++
        if (i + 6 > n || !raw.regionMatches(i, "\"pong\"", 0, 6)) return null
        val tsIdx = raw.indexOf("\"ts\"")
        if (tsIdx < 0) return null
        var j = tsIdx + 4
        while (j < n && (raw[j] == ' ' || raw[j] == '\t' || raw[j] == ':')) j++
        if (j >= n || raw[j] !in '0'..'9') return null
        var ts = 0L
        while (j < n) {
            val c = raw[j]
            if (c !in '0'..'9') break
            ts = ts * 10L + (c - '0')
            j++
        }
        return if (ts > 0L) ts else null
    }

    /**
     * Fast JSON encoder for simple ASCII key taps / hotkeys, bypassing `buildList` +
     * `HidEventPayload` + `kotlinx.serialization` encoder overhead.
     * Returns `null` if [key] requires JSON string escaping so callers fall back to `json.encodeToString`.
     */
    fun encodeKeyTapFast(
        key: String,
        shift: Boolean = false,
        ctrl: Boolean = false,
        alt: Boolean = false,
        meta: Boolean = false,
    ): String? {
        if (key.isEmpty()) return null
        for (i in key.indices) {
            val c = key[i]
            if (c < ' ' || c == '"' || c == '\\' || c > '~') return null
        }
        if (!shift && !ctrl && !alt && !meta) {
            return """{"type":"key_tap","key":"$key"}"""
        }
        val sb = StringBuilder(64 + key.length)
        sb.append("""{"type":"hotkey","key":"""").append(key).append("""","modifiers":[""")
        var first = true
        if (shift) { sb.append("\"shift\""); first = false }
        if (ctrl) { if (!first) sb.append(','); sb.append("\"ctrl\""); first = false }
        if (alt) { if (!first) sb.append(','); sb.append("\"alt\""); first = false }
        if (meta) { if (!first) sb.append(','); sb.append("\"meta\"") }
        sb.append(']')
        if (shift) sb.append(""","shift":true""")
        if (ctrl) sb.append(""","ctrl":true""")
        if (alt) sb.append(""","alt":true""")
        if (meta) sb.append(""","meta":true""")
        sb.append('}')
        return sb.toString()
    }

    data class VideoTelemetryFast(
        val codec: String?,
        val fps: Int?,
        val bitrateKbps: Int?,
    )

    private fun parseIntFieldFast(raw: String, key: String): Int? {
        val idx = raw.indexOf(key)
        if (idx < 0) return null
        var pos = idx + key.length
        val n = raw.length
        while (pos < n && (raw[pos] == ' ' || raw[pos] == '\t' || raw[pos] == ':')) pos++
        if (pos >= n || raw[pos] !in '0'..'9') return null
        var value = 0
        while (pos < n && raw[pos] in '0'..'9') {
            value = value * 10 + (raw[pos] - '0')
            pos++
        }
        return value
    }

    private fun parseAsciiStringFieldFast(raw: String, key: String): String? {
        val idx = raw.indexOf(key)
        if (idx < 0) return null
        var pos = idx + key.length
        val n = raw.length
        while (pos < n && (raw[pos] == ' ' || raw[pos] == '\t' || raw[pos] == ':')) pos++
        if (pos >= n || raw[pos] != '"') return null
        val start = pos + 1
        val end = raw.indexOf('"', start)
        if (end < 0) return null
        for (i in start until end) {
            if (raw[i] == '\\') return null
        }
        return raw.substring(start, end)
    }

    /**
     * Single-pass fast extractor for the `"type"` field of incoming V2 WebSocket JSON
     * control/video text messages, allowing callers to dispatch directly without running
     * 5-6 redundant full-string `.contains(...)` scans per message.
     */
    fun parseMessageTypeFast(raw: String): String? =
        parseAsciiStringFieldFast(raw, "\"type\"")

    /**
     * Zero-DOM fast parser for periodic `video_qos` and `video_ready` text messages on the
     * video/control WebSocket, avoiding `kotlinx.serialization` JSON tree allocation.
     */
    fun parseVideoTelemetryFast(raw: String): VideoTelemetryFast? {
        if (!raw.contains("\"video_qos\"") && !raw.contains("\"video_ready\"")) return null
        val type = parseAsciiStringFieldFast(raw, "\"type\"") ?: return null
        if (!type.equals("video_qos", ignoreCase = true) && !type.equals("video_ready", ignoreCase = true)) {
            return null
        }
        val codec = parseAsciiStringFieldFast(raw, "\"codec\"")?.uppercase()?.ifBlank { null }
        val fps = parseIntFieldFast(raw, "\"fps\"")
        val bitrate = parseIntFieldFast(raw, "\"bitrateKbps\"")
        return VideoTelemetryFast(codec = codec, fps = fps, bitrateKbps = bitrate)
    }

    data class MetaTelemetryFast(
        val width: Int?,
        val height: Int?,
        val fps: Int?,
        val bitrateKbps: Int?,
    )

    /**
     * Zero-DOM fast parser for periodic `meta` and `display_metrics` text messages on the
     * video/control WebSocket, avoiding `kotlinx.serialization` JSON tree allocation.
     */
    fun parseMetaTelemetryFast(raw: String): MetaTelemetryFast? {
        if (!raw.contains("\"meta\"") && !raw.contains("\"display_metrics\"")) return null
        val type = parseAsciiStringFieldFast(raw, "\"type\"") ?: return null
        if (!type.equals("meta", ignoreCase = true) && !type.equals("display_metrics", ignoreCase = true)) {
            return null
        }
        val width = parseIntFieldFast(raw, "\"imageWidth\"") ?: parseIntFieldFast(raw, "\"pixelWidth\"")
        val height = parseIntFieldFast(raw, "\"imageHeight\"") ?: parseIntFieldFast(raw, "\"pixelHeight\"")
        val fps = parseIntFieldFast(raw, "\"fps\"")
        val bitrate = parseIntFieldFast(raw, "\"bitrateKbps\"")
        return MetaTelemetryFast(width = width, height = height, fps = fps, bitrateKbps = bitrate)
    }

    data class AudioFormatFast(
        val sampleRate: Int,
        val channels: Int,
    )

    private fun parseBooleanFieldFast(raw: String, key: String): Boolean? {
        val idx = raw.indexOf(key)
        if (idx < 0) return null
        var pos = idx + key.length
        val n = raw.length
        while (pos < n && (raw[pos] == ' ' || raw[pos] == '\t' || raw[pos] == ':')) pos++
        if (pos + 4 <= n && raw.regionMatches(pos, "true", 0, 4)) return true
        if (pos + 5 <= n && raw.regionMatches(pos, "false", 0, 5)) return false
        return null
    }

    data class TargetStateFast(
        val state: String,
        val code: String,
        val error: String,
    )

    /**
     * Zero-DOM fast parser for `target_state` WebSocket messages, avoiding
     * `kotlinx.serialization` JSON tree allocation on common ASCII payloads.
     */
    fun parseTargetStateFast(raw: String): TargetStateFast? {
        if (!raw.contains("\"target_state\"")) return null
        val type = parseAsciiStringFieldFast(raw, "\"type\"") ?: return null
        if (!type.equals("target_state", ignoreCase = true)) return null
        val state = parseAsciiStringFieldFast(raw, "\"state\"") ?.lowercase().orEmpty()
        val code = parseAsciiStringFieldFast(raw, "\"code\"") ?.lowercase().orEmpty()
        val error = if (raw.contains("\"error\":")) {
            parseAsciiStringFieldFast(raw, "\"error\":") ?: return null
        } else {
            ""
        }
        return TargetStateFast(state = state, code = code, error = error)
    }

    data class ErrorEventFast(
        val code: String,
        val error: String,
        val permissionRequired: Boolean,
    )

    /**
     * Zero-DOM fast parser for `error` WebSocket messages, avoiding
     * `kotlinx.serialization` JSON tree allocation on common ASCII payloads.
     */
    fun parseErrorEventFast(raw: String): ErrorEventFast? {
        if (!raw.contains("\"error\"")) return null
        val type = parseAsciiStringFieldFast(raw, "\"type\"") ?: return null
        if (!type.equals("error", ignoreCase = true)) return null
        val code = parseAsciiStringFieldFast(raw, "\"code\"") ?.lowercase().orEmpty()
        val error = if (raw.contains("\"error\":")) {
            parseAsciiStringFieldFast(raw, "\"error\":") ?: return null
        } else {
            ""
        }
        val permReq = parseBooleanFieldFast(raw, "\"permissionRequired\"") == true
        return ErrorEventFast(code = code, error = error, permissionRequired = permReq)
    }

    /**
     * Zero-DOM fast parser for audio WebSocket format messages (`sampleRate`/`sample_rate`, `channels`).
     */
    fun parseAudioFormatFast(raw: String): AudioFormatFast? {
        val rate = parseIntFieldFast(raw, "\"sampleRate\"") ?: parseIntFieldFast(raw, "\"sample_rate\"") ?: return null
        if (rate <= 0) return null
        val channels = parseIntFieldFast(raw, "\"channels\"") ?: 2
        return AudioFormatFast(sampleRate = rate, channels = channels)
    }

    /**
     * Fast JSON encoder for `{"type":"text_input","text":"..."}` avoiding `HidEventPayload`
     * allocation and `kotlinx.serialization` reflection overhead.
     */
    fun encodeTextInputFast(text: String): String {
        var needsEscape = false
        for (i in text.indices) {
            val c = text[i]
            if (c < ' ' || c == '"' || c == '\\') {
                needsEscape = true
                break
            }
        }
        if (!needsEscape) {
            return """{"type":"text_input","text":"$text"}"""
        }
        val sb = StringBuilder(text.length + 32)
        sb.append("""{"type":"text_input","text":"""")
        for (i in text.indices) {
            when (val c = text[i]) {
                '"' -> sb.append("\\\"")
                '\\' -> sb.append("\\\\")
                '\b' -> sb.append("\\b")
                '\u000C' -> sb.append("\\f")
                '\n' -> sb.append("\\n")
                '\r' -> sb.append("\\r")
                '\t' -> sb.append("\\t")
                else -> if (c < ' ') {
                    sb.append("\\u00")
                    val hi = (c.code ushr 4) and 0xF
                    val lo = c.code and 0xF
                    sb.append(if (hi < 10) ('0' + hi) else ('a' + (hi - 10)))
                    sb.append(if (lo < 10) ('0' + lo) else ('a' + (lo - 10)))
                } else {
                    sb.append(c)
                }
            }
        }
        sb.append("\"}")
        return sb.toString()
    }

    /**
     * Builds Android MediaCodec `csd-0` (and optional `csd-1` for H.264) in Annex-B format.
     * - HEVC: VPS (32) + SPS (33) + PPS (34) concatenated into `csd-0`.
     * - H.264: SPS (7) in `csd-0`, PPS (8) in `csd-1`.
     */
    fun buildMediaCodecCsd(
        config: DesktopV2CodecConfig,
        isHevc: Boolean,
    ): Pair<ByteArray, ByteArray?>? =
        DesktopV2WireCore.buildMediaCodecCsd(config, isHevc)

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
    ): Int =
        DesktopV2WireCore.writeLengthPrefixedAsAnnexB(src, offset, length, dst)

    /**
     * Converts 4-byte length-prefixed AVCC/HVCC NALUs into Annex-B (`00 00 00 01`) directly into `dst`.
     * Returns total bytes written, or -1 if malformed or destination buffer is too small.
     */
    fun writeLengthPrefixedAsAnnexB(
        src: ByteArray,
        offset: Int,
        length: Int,
        dst: ByteBuffer,
    ): Int =
        DesktopV2WireCore.writeLengthPrefixedAsAnnexB(src, offset, length, dst)
}
