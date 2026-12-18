package com.jarvislu.pebbleremotedesktop.data

import com.jarvislu.pebbleremotedesktop.ui.screens.formatLogTime
import okio.ByteString.Companion.toByteString
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.nio.ByteBuffer
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

class DesktopV2WirePerfTest {

    private fun buildAvccPayload(nalSize: Int): ByteArray {
        val payload = ByteArray(4 + nalSize)
        payload[0] = ((nalSize ushr 24) and 0xFF).toByte()
        payload[1] = ((nalSize ushr 16) and 0xFF).toByte()
        payload[2] = ((nalSize ushr 8) and 0xFF).toByte()
        payload[3] = (nalSize and 0xFF).toByte()
        for (i in 4 until payload.size) {
            payload[i] = (i and 0x7F).toByte()
        }
        return payload
    }

    @Test
    fun zeroCopyByteStringParseAndAnnexBMatchByteArrayBitForBit() {
        val payload = buildAvccPayload(4096)
        val header = DesktopV2FrameHeader(
            msgType = DesktopV2Wire.MSG_VIDEO_FRAME,
            codec = DesktopV2Wire.CODEC_HEVC,
            flags = DesktopV2Wire.FLAG_KEY,
            streamEpoch = 5,
            ptsUs = 1_000_000L,
            seq = 123L,
            payloadLen = payload.size.toLong(),
            width = 2560,
            height = 1440,
            logicalW = 1280,
            logicalH = 720,
            logicalX = -1280,
            logicalY = -360,
        )
        val encoded = DesktopV2Wire.encodeFrame(header, payload)
        val byteString = encoded.toByteString()

        val parsedLegacy = DesktopV2Wire.parseHeader(encoded)
        val parsedZeroCopy = DesktopV2Wire.parseHeader(byteString)
        assertNotNull(parsedZeroCopy)
        assertEquals(parsedLegacy, parsedZeroCopy)

        val dstLegacy = ByteBuffer.allocate(payload.size)
        val dstZeroCopy = ByteBuffer.allocate(payload.size)
        val writtenLegacy = DesktopV2Wire.writeLengthPrefixedAsAnnexB(
            encoded,
            DesktopV2Wire.HEADER_SIZE,
            payload.size,
            dstLegacy,
        )
        val writtenZeroCopy = DesktopV2Wire.writeLengthPrefixedAsAnnexB(
            byteString.asByteBuffer(),
            DesktopV2Wire.HEADER_SIZE,
            payload.size,
            dstZeroCopy,
        )
        assertEquals(writtenLegacy, writtenZeroCopy)
        assertArrayEquals(dstLegacy.array(), dstZeroCopy.array())
    }

    @Test
    fun benchmarkZeroCopyV2FramePipelineAndLogTimeFormat() {
        val payload = buildAvccPayload(256 * 1024)
        val header = DesktopV2FrameHeader(
            msgType = DesktopV2Wire.MSG_VIDEO_FRAME,
            codec = DesktopV2Wire.CODEC_H264,
            flags = DesktopV2Wire.FLAG_KEY,
            streamEpoch = 1,
            ptsUs = 16_666L,
            seq = 1L,
            payloadLen = payload.size.toLong(),
            width = 1920,
            height = 1080,
        )
        val byteString = DesktopV2Wire.encodeFrame(header, payload).toByteString()
        val dst = ByteBuffer.allocateDirect(payload.size + 64)

        // Warmup
        repeat(200) {
            val raw = byteString.toByteArray()
            val h = DesktopV2Wire.parseHeader(raw)!!
            dst.clear()
            DesktopV2Wire.writeLengthPrefixedAsAnnexB(raw, DesktopV2Wire.HEADER_SIZE, h.payloadLen.toInt(), dst)
            val hz = DesktopV2Wire.parseHeader(byteString)!!
            dst.clear()
            DesktopV2Wire.writeLengthPrefixedAsAnnexB(byteString.asByteBuffer(), DesktopV2Wire.HEADER_SIZE, hz.payloadLen.toInt(), dst)
        }

        val frameIters = 1_500
        var sink = 0L

        val t0 = System.nanoTime()
        repeat(frameIters) {
            val raw = byteString.toByteArray()
            val h = DesktopV2Wire.parseHeader(raw)!!
            dst.clear()
            sink += DesktopV2Wire.writeLengthPrefixedAsAnnexB(raw, DesktopV2Wire.HEADER_SIZE, h.payloadLen.toInt(), dst)
        }
        val legacyFrameMs = (System.nanoTime() - t0) / 1_000_000.0

        val t1 = System.nanoTime()
        repeat(frameIters) {
            val h = DesktopV2Wire.parseHeader(byteString)!!
            dst.clear()
            sink += DesktopV2Wire.writeLengthPrefixedAsAnnexB(byteString.asByteBuffer(), DesktopV2Wire.HEADER_SIZE, h.payloadLen.toInt(), dst)
        }
        val zeroCopyFrameMs = (System.nanoTime() - t1) / 1_000_000.0

        // Benchmark log time formatter (10,000 rows)
        val fmtIters = 10_000
        val baseTs = 1_766_016_000_000L
        repeat(500) {
            SimpleDateFormat("HH:mm:ss", Locale.US).format(Date(baseTs + it * 1000L))
            formatLogTime(baseTs + it * 1000L)
        }

        val t2 = System.nanoTime()
        repeat(fmtIters) {
            sink += SimpleDateFormat("HH:mm:ss", Locale.US).format(Date(baseTs + it * 1000L)).length
        }
        val legacyFmtMs = (System.nanoTime() - t2) / 1_000_000.0

        val t3 = System.nanoTime()
        repeat(fmtIters) {
            sink += formatLogTime(baseTs + it * 1000L).length
        }
        val cachedFmtMs = (System.nanoTime() - t3) / 1_000_000.0

        println(
            "[ANDROID BENCH] V2 frame parse+AnnexB ($frameIters x 256KB): " +
                "before=${"%.2f".format(legacyFrameMs)}ms after=${"%.2f".format(zeroCopyFrameMs)}ms " +
                "speedup=${"%.2f".format(legacyFrameMs / zeroCopyFrameMs)}x"
        )
        println(
            "[ANDROID BENCH] formatLogTime ($fmtIters rows): " +
                "before=${"%.2f".format(legacyFmtMs)}ms after=${"%.2f".format(cachedFmtMs)}ms " +
                "speedup=${"%.2f".format(legacyFmtMs / cachedFmtMs)}x"
        )

        assertTrue(sink > 0L)
        assertTrue("Expected zero-copy V2 pipeline to be faster", zeroCopyFrameMs < legacyFrameMs)
        assertTrue("Expected cached ThreadLocal SimpleDateFormat to be faster", cachedFmtMs < legacyFmtMs)
    }

    @Test
    fun r10ZeroCopyByteStringCodecConfigAndCsdParity() {
        val codecBytes = "hvc1.1.6.L120.90".toByteArray(Charsets.UTF_8)
        val desc = byteArrayOf(1, 2, 3, 4)
        val vps = byteArrayOf(0x40, 0x01, 0x0C, 0x01)
        val sps = byteArrayOf(0x42, 0x01, 0x01, 0x02, 0x03)
        val pps = byteArrayOf(0x44, 0x01, 0xC0.toByte(), 0x73)
        val payload = ByteArray(1 + codecBytes.size + 2 + desc.size + 1 + (3 + vps.size) + (3 + sps.size) + (3 + pps.size))
        var pos = 0
        payload[pos++] = codecBytes.size.toByte()
        System.arraycopy(codecBytes, 0, payload, pos, codecBytes.size)
        pos += codecBytes.size
        payload[pos++] = 0
        payload[pos++] = desc.size.toByte()
        System.arraycopy(desc, 0, payload, pos, desc.size)
        pos += desc.size
        payload[pos++] = 3
        for ((nalType, data) in listOf(32 to vps, 33 to sps, 34 to pps)) {
            payload[pos++] = nalType.toByte()
            payload[pos++] = 0
            payload[pos++] = data.size.toByte()
            System.arraycopy(data, 0, payload, pos, data.size)
            pos += data.size
        }

        val header = DesktopV2FrameHeader(
            msgType = DesktopV2Wire.MSG_CODEC_CONFIG,
            codec = DesktopV2Wire.CODEC_HEVC,
            flags = 0,
            streamEpoch = 1,
            ptsUs = 0L,
            seq = 1L,
            payloadLen = payload.size.toLong(),
            width = 2560,
            height = 1440,
        )
        val encoded = DesktopV2Wire.encodeFrame(header, payload)
        val byteString = encoded.toByteString()

        val legacyCfg = DesktopV2Wire.parseCodecConfig(encoded, DesktopV2Wire.HEADER_SIZE, payload.size)
        val zeroCopyCfg = DesktopV2Wire.parseCodecConfig(byteString, DesktopV2Wire.HEADER_SIZE, payload.size)
        assertNotNull(legacyCfg)
        assertNotNull(zeroCopyCfg)
        assertEquals(legacyCfg!!.codecStr, zeroCopyCfg!!.codecStr)
        assertArrayEquals(legacyCfg.description, zeroCopyCfg.description)
        assertEquals(legacyCfg.paramSets.size, zeroCopyCfg.paramSets.size)
        for (i in legacyCfg.paramSets.indices) {
            assertEquals(legacyCfg.paramSets[i].nalType, zeroCopyCfg.paramSets[i].nalType)
            assertArrayEquals(legacyCfg.paramSets[i].data, zeroCopyCfg.paramSets[i].data)
        }

        val csd = DesktopV2Wire.buildMediaCodecCsd(zeroCopyCfg, isHevc = true)
        assertNotNull(csd)
        assertEquals((4 + vps.size) + (4 + sps.size) + (4 + pps.size), csd!!.first.size)
        assertEquals(null, csd.second)

        // R11: matchesRawCodecConfig skips parseCodecConfig + CSD rebuild on identical periodic configs
        val lastPayload = byteString.substring(DesktopV2Wire.HEADER_SIZE, DesktopV2Wire.HEADER_SIZE + payload.size)
        assertEquals(true, DesktopV2Wire.matchesRawCodecConfig(byteString, payload.size, lastPayload))
        assertEquals(false, DesktopV2Wire.matchesRawCodecConfig(byteString, payload.size, null))
        val mutated = payload.copyOf().also { it[it.lastIndex] = (it[it.lastIndex].toInt() xor 0xFF).toByte() }
        val mutatedFrame = DesktopV2Wire.encodeFrame(header, mutated).toByteString()
        assertEquals(false, DesktopV2Wire.matchesRawCodecConfig(mutatedFrame, payload.size, lastPayload))
    }

    @Test
    fun r12FastPongParserAndKeyTapEncoderParity() {
        assertEquals(1734500000123L, DesktopV2Wire.parsePongTsFast("""{"type":"pong","ts":1734500000123}"""))
        assertEquals(1734500000999L, DesktopV2Wire.parsePongTsFast("""{"type": "pong", "ts": 1734500000999}"""))
        assertEquals(null, DesktopV2Wire.parsePongTsFast("""{"type":"pong","ts":0}"""))
        assertEquals(null, DesktopV2Wire.parsePongTsFast("""{"type":"video_qos","fps":60}"""))
        assertEquals(null, DesktopV2Wire.parsePongTsFast("""{"type":"error","error":"pong timeout"}"""))

        assertEquals("""{"type":"key_tap","key":"a"}""", DesktopV2Wire.encodeKeyTapFast("a"))
        assertEquals(
            """{"type":"hotkey","key":"c","modifiers":["ctrl"],"ctrl":true}""",
            DesktopV2Wire.encodeKeyTapFast("c", ctrl = true),
        )
        assertEquals(
            """{"type":"hotkey","key":"Tab","modifiers":["shift","alt"],"shift":true,"alt":true}""",
            DesktopV2Wire.encodeKeyTapFast("Tab", shift = true, alt = true),
        )
        assertEquals(null, DesktopV2Wire.encodeKeyTapFast(""))
        assertEquals(null, DesktopV2Wire.encodeKeyTapFast("\""))
        assertEquals(null, DesktopV2Wire.encodeKeyTapFast("\\"))
    }

    @Test
    fun r14FastVideoTelemetryParserAndTextInputEncoderParity() {
        val qos = DesktopV2Wire.parseVideoTelemetryFast("""{"type":"video_qos","codec":"hevc","fps":60,"bitrateKbps":4200}""")
        assertNotNull(qos)
        assertEquals("HEVC", qos!!.codec)
        assertEquals(60, qos.fps)
        assertEquals(4200, qos.bitrateKbps)

        val ready = DesktopV2Wire.parseVideoTelemetryFast("""{"type": "video_ready", "codec": "h264", "fps": 30}""")
        assertNotNull(ready)
        assertEquals("H264", ready!!.codec)
        assertEquals(30, ready.fps)
        assertEquals(null, ready.bitrateKbps)

        assertEquals(null, DesktopV2Wire.parseVideoTelemetryFast("""{"type":"error","error":"video_qos failed"}"""))
        assertEquals(null, DesktopV2Wire.parseVideoTelemetryFast("""{"type":"pong","ts":12345}"""))

        assertEquals("""{"type":"text_input","text":"hello world"}""", DesktopV2Wire.encodeTextInputFast("hello world"))
        assertEquals(
            """{"type":"text_input","text":"a\"b\\c\nd\te"}""",
            DesktopV2Wire.encodeTextInputFast("a\"b\\c\nd\te"),
        )
    }

    @Test
    fun r15FastMetaTelemetryAndAudioFormatParserParity() {
        val meta = DesktopV2Wire.parseMetaTelemetryFast(
            """{"type":"meta","imageWidth":2560,"imageHeight":1440,"fps":60,"bitrateKbps":6400}""",
        )
        assertNotNull(meta)
        assertEquals(2560, meta!!.width)
        assertEquals(1440, meta.height)
        assertEquals(60, meta.fps)
        assertEquals(6400, meta.bitrateKbps)

        val dm = DesktopV2Wire.parseMetaTelemetryFast(
            """{"type": "display_metrics", "pixelWidth": 1920, "pixelHeight": 1080}""",
        )
        assertNotNull(dm)
        assertEquals(1920, dm!!.width)
        assertEquals(1080, dm.height)
        assertEquals(null, dm.fps)
        assertEquals(null, dm.bitrateKbps)

        assertEquals(null, DesktopV2Wire.parseMetaTelemetryFast("""{"type":"error","error":"meta failed"}"""))

        val audio1 = DesktopV2Wire.parseAudioFormatFast("""{"type":"audio_format","sampleRate":48000,"channels":2}""")
        assertNotNull(audio1)
        assertEquals(48000, audio1!!.sampleRate)
        assertEquals(2, audio1.channels)

        val audio2 = DesktopV2Wire.parseAudioFormatFast("""{"sample_rate":44100,"channels":1}""")
        assertNotNull(audio2)
        assertEquals(44100, audio2!!.sampleRate)
        assertEquals(1, audio2.channels)

        assertEquals(null, DesktopV2Wire.parseAudioFormatFast("""{"type":"pong","ts":12345}"""))
    }

    @Test
    fun r16FastTargetStateAndErrorEventParserParity() {
        val ts = DesktopV2Wire.parseTargetStateFast(
            """{"type":"target_state","state":"offline","code":"target_offline","error":"Host is asleep"}""",
        )
        assertNotNull(ts)
        assertEquals("offline", ts!!.state)
        assertEquals("target_offline", ts.code)
        assertEquals("Host is asleep", ts.error)

        val err1 = DesktopV2Wire.parseErrorEventFast(
            """{"type":"error","code":"screen_recording_denied","error":"Permission denied","permissionRequired":true}""",
        )
        assertNotNull(err1)
        assertEquals("screen_recording_denied", err1!!.code)
        assertEquals("Permission denied", err1.error)
        assertEquals(true, err1.permissionRequired)

        val err2 = DesktopV2Wire.parseErrorEventFast("""{"type":"error","code":"target_offline"}""")
        assertNotNull(err2)
        assertEquals("target_offline", err2!!.code)
        assertEquals("", err2.error)
        assertEquals(false, err2.permissionRequired)

        // Escaped error message falls back cleanly to JSON DOM parser.
        assertEquals(null, DesktopV2Wire.parseErrorEventFast("""{"type":"error","error":"bad \"quote\""}"""))
    }

    @Test
    fun r17SinglePassParseMessageTypeFastParity() {
        assertEquals("input_ack", DesktopV2Wire.parseMessageTypeFast("""{"type":"input_ack","id":42}"""))
        assertEquals("pong", DesktopV2Wire.parseMessageTypeFast("""{"type":"pong","ts":1734500000000}"""))
        assertEquals("video_qos", DesktopV2Wire.parseMessageTypeFast("""{"type":"video_qos","fps":60,"bitrateKbps":4200}"""))
        assertEquals("meta", DesktopV2Wire.parseMessageTypeFast("""{"type":"meta","imageWidth":2560,"imageHeight":1440}"""))
        assertEquals("target_state", DesktopV2Wire.parseMessageTypeFast("""{"type":"target_state","state":"offline"}"""))
        assertEquals("error", DesktopV2Wire.parseMessageTypeFast("""{"type":"error","error":"Capture stalled"}"""))
        assertEquals(null, DesktopV2Wire.parseMessageTypeFast("""{"fps":60}"""))
    }
}

