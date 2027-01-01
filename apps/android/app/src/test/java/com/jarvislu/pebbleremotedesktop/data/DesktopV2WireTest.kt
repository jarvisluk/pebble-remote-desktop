package com.jarvislu.pebbleremotedesktop.data

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.ByteArrayOutputStream
import java.nio.ByteBuffer

class DesktopV2WireTest {

    @Test
    fun parseStillJpegHeaderRoundTripWithSignedLogicalOrigin() {
        val jpegPayload = byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 0xD9.toByte())
        val expected = DesktopV2FrameHeader(
            version = DesktopV2Wire.WIRE_VERSION,
            msgType = DesktopV2Wire.MSG_STILL_JPEG,
            codec = DesktopV2Wire.CODEC_JPEG,
            flags = DesktopV2Wire.FLAG_KEY or DesktopV2Wire.FLAG_REMOTE_FALLBACK,
            streamEpoch = 7,
            reserved = 0,
            ptsUs = 1_234_567_890_123L,
            seq = 42L,
            payloadLen = jpegPayload.size.toLong(),
            width = 2560,
            height = 1440,
            logicalW = 1280,
            logicalH = 720,
            logicalX = -1280,
            logicalY = -360,
        )

        val encoded = DesktopV2Wire.encodeFrame(expected, jpegPayload)
        assertEquals(DesktopV2Wire.HEADER_SIZE + jpegPayload.size, encoded.size)

        val parsed = DesktopV2Wire.parseHeader(encoded)
        assertNotNull(parsed)
        assertEquals(expected, parsed)
        assertTrue(parsed!!.isKey)
        assertTrue(parsed.isRemoteFallback)
        assertFalse(parsed.isIdleHeartbeat)
        assertFalse(parsed.isHevc)
        assertEquals("JPEG", parsed.codecName)
    }

    @Test
    fun parseHevcVideoFrameHeaderFlagsAndMetadata() {
        val payload = byteArrayOf(0x00, 0x00, 0x00, 0x02, 0x26, 0x01)
        val header = DesktopV2FrameHeader(
            msgType = DesktopV2Wire.MSG_VIDEO_FRAME,
            codec = DesktopV2Wire.CODEC_HEVC,
            flags = DesktopV2Wire.FLAG_KEY or DesktopV2Wire.FLAG_IDLE_HEARTBEAT,
            streamEpoch = 3,
            ptsUs = 99_000L,
            seq = 1001L,
            payloadLen = payload.size.toLong(),
            width = 1920,
            height = 1080,
            logicalW = 1920,
            logicalH = 1080,
            logicalX = 0,
            logicalY = 0,
        )

        val encoded = DesktopV2Wire.encodeFrame(header, payload)
        val parsed = DesktopV2Wire.parseHeader(encoded)
        assertNotNull(parsed)
        assertEquals(header, parsed)
        assertTrue(parsed!!.isHevc)
        assertTrue(parsed.isKey)
        assertTrue(parsed.isIdleHeartbeat)
        assertEquals("HEVC", parsed.codecName)
    }

    @Test
    fun rejectsMalformedOrMismatchedHeaders() {
        val payload = byteArrayOf(1, 2, 3, 4)
        val valid = DesktopV2Wire.encodeFrame(
            DesktopV2FrameHeader(
                msgType = DesktopV2Wire.MSG_STILL_JPEG,
                codec = DesktopV2Wire.CODEC_JPEG,
                width = 1440,
                height = 900,
                payloadLen = payload.size.toLong(),
            ),
            payload,
        )

        // Truncated header
        assertNull(DesktopV2Wire.parseHeader(ByteArray(35)))

        // Wrong version
        val badVersion = valid.copyOf().apply { this[0] = 0x01 }
        assertNull(DesktopV2Wire.parseHeader(badVersion))

        // Unknown msgType
        val badMsgType = valid.copyOf().apply { this[1] = 0x09 }
        assertNull(DesktopV2Wire.parseHeader(badMsgType))

        // Mismatch: StillJPEG with H264 codec
        val mismatchJpeg = valid.copyOf().apply { this[2] = DesktopV2Wire.CODEC_H264.toByte() }
        assertNull(DesktopV2Wire.parseHeader(mismatchJpeg))

        // Mismatch: VideoFrame with JPEG codec
        val mismatchVideo = valid.copyOf().apply {
            this[1] = DesktopV2Wire.MSG_VIDEO_FRAME.toByte()
            this[2] = DesktopV2Wire.CODEC_JPEG.toByte()
        }
        assertNull(DesktopV2Wire.parseHeader(mismatchVideo))

        // Payload length mismatch
        val extraByte = valid + byteArrayOf(0x00)
        assertNull(DesktopV2Wire.parseHeader(extraByte))

        // Zero width
        val zeroWidth = valid.copyOf().apply {
            this[24] = 0
            this[25] = 0
        }
        assertNull(DesktopV2Wire.parseHeader(zeroWidth))
    }

    @Test
    fun parseCodecConfigAndBuildH264AndHevcCsd() {
        val sps = byteArrayOf(0x67, 0x64, 0x00, 0x28)
        val pps = byteArrayOf(0x68, 0xEE.toByte(), 0x3C)
        val h264Payload = buildCodecConfigPayload(
            codecStr = "avc1.640028",
            description = byteArrayOf(0x01, 0x64),
            paramSets = listOf(7 to sps, 8 to pps),
        )
        val h264Frame = DesktopV2Wire.encodeFrame(
            DesktopV2FrameHeader(
                msgType = DesktopV2Wire.MSG_CODEC_CONFIG,
                codec = DesktopV2Wire.CODEC_H264,
                flags = DesktopV2Wire.FLAG_CONFIG_CHANGED,
                width = 1920,
                height = 1080,
                payloadLen = h264Payload.size.toLong(),
            ),
            h264Payload,
        )

        val h264Header = DesktopV2Wire.parseHeader(h264Frame)
        assertNotNull(h264Header)
        val h264Cfg = DesktopV2Wire.parseCodecConfig(h264Frame)
        assertNotNull(h264Cfg)
        assertEquals("avc1.640028", h264Cfg!!.codecStr)
        val h264Csd = DesktopV2Wire.buildMediaCodecCsd(h264Cfg, isHevc = false)
        assertNotNull(h264Csd)
        assertArrayEquals(byteArrayOf(0, 0, 0, 1) + sps, h264Csd!!.first)
        assertArrayEquals(byteArrayOf(0, 0, 0, 1) + pps, h264Csd.second)

        val vps = byteArrayOf(0x40, 0x01)
        val hevcSps = byteArrayOf(0x42, 0x01)
        val hevcPps = byteArrayOf(0x44, 0x01)
        val hevcPayload = buildCodecConfigPayload(
            codecStr = "hvc1.1.6.L120.90",
            description = ByteArray(0),
            paramSets = listOf(32 to vps, 33 to hevcSps, 34 to hevcPps),
        )
        val hevcCfg = DesktopV2Wire.parseCodecConfig(hevcPayload, offset = 0, length = hevcPayload.size)
        assertNotNull(hevcCfg)
        val hevcCsd = DesktopV2Wire.buildMediaCodecCsd(hevcCfg!!, isHevc = true)
        assertNotNull(hevcCsd)
        assertNull(hevcCsd!!.second)
        assertArrayEquals(
            byteArrayOf(0, 0, 0, 1) + vps + byteArrayOf(0, 0, 0, 1) + hevcSps + byteArrayOf(0, 0, 0, 1) + hevcPps,
            hevcCsd.first,
        )
    }

    @Test
    fun writeLengthPrefixedAsAnnexBConvertsValidAndRejectsCorrupt() {
        val avcc = byteArrayOf(
            0x00, 0x00, 0x00, 0x02, 0x65, 0x88.toByte(),
            0x00, 0x00, 0x00, 0x03, 0x06, 0x05, 0x01,
        )
        val dst = ByteBuffer.allocate(avcc.size)
        val written = DesktopV2Wire.writeLengthPrefixedAsAnnexB(avcc, 0, avcc.size, dst)
        assertEquals(avcc.size, written)
        assertArrayEquals(
            byteArrayOf(
                0x00, 0x00, 0x00, 0x01, 0x65, 0x88.toByte(),
                0x00, 0x00, 0x00, 0x01, 0x06, 0x05, 0x01,
            ),
            dst.array(),
        )

        // Corrupt length exceeding buffer
        val corrupt = byteArrayOf(0x00, 0x00, 0x00, 0x10, 0x65)
        val dstBad = ByteBuffer.allocate(16)
        assertEquals(-1, DesktopV2Wire.writeLengthPrefixedAsAnnexB(corrupt, 0, corrupt.size, dstBad))
        assertEquals(0, dstBad.position())
    }

    @Test
    fun buildScrollControlJsonSeparatesLineVsPixelAndPassesPhases() {
        val lineHorizontal = buildScrollControlJson(
            nx = 0.5,
            ny = 0.5,
            dx = 3.0,
            dy = 0.0,
            scrollUnit = "line",
            shift = true,
            ctrl = true,
        )
        assertNotNull(lineHorizontal)
        assertTrue(lineHorizontal!!.contains(""""scrollUnit":"line""""))
        assertTrue(lineHorizontal.contains(""""dx":3.0"""))
        assertTrue(lineHorizontal.contains(""""ctrl":true"""))
        assertFalse("Horizontal line scroll must strip shift", lineHorizontal.contains(""""shift":true"""))
        assertFalse("Modern scroll JSON must not emit legacy deltaX", lineHorizontal.contains(""""deltaX":"""))

        val trackpadTerminal = buildScrollControlJson(
            nx = 0.25,
            ny = 0.75,
            dx = 0.0,
            dy = 0.0,
            scrollUnit = "pixel",
            phase = "ended",
            momentumPhase = "none",
        )
        assertNotNull(trackpadTerminal)
        assertTrue(trackpadTerminal!!.contains(""""scrollUnit":"pixel""""))
        assertTrue(trackpadTerminal.contains(""""phase":"ended""""))
        assertTrue(trackpadTerminal.contains(""""momentumPhase":"none""""))
    }

    private fun buildCodecConfigPayload(
        codecStr: String,
        description: ByteArray,
        paramSets: List<Pair<Int, ByteArray>>,
    ): ByteArray {
        val out = ByteArrayOutputStream()
        val codecBytes = codecStr.toByteArray(Charsets.UTF_8)
        out.write(codecBytes.size and 0xFF)
        out.write(codecBytes)
        out.write((description.size ushr 8) and 0xFF)
        out.write(description.size and 0xFF)
        out.write(description)
        out.write(paramSets.size and 0xFF)
        for ((nalType, data) in paramSets) {
            out.write(nalType and 0xFF)
            out.write((data.size ushr 8) and 0xFF)
            out.write(data.size and 0xFF)
            out.write(data)
        }
        return out.toByteArray()
    }
}
