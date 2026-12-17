package com.jarvislu.pebbleremotedesktop.data

import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlin.math.abs
import kotlin.math.ceil
import kotlin.math.roundToInt

@Serializable
data class SpeedtestUplinkProbeResponse(
    val ok: Boolean? = null,
    val bytes: Int? = null,
    val serverRecvMs: Double? = null,
    val uplinkMbps: Double? = null,
)

@Serializable
data class SpeedtestResult(
    val rttMinMs: Double = 0.0,
    val rttAvgMs: Double = 0.0,
    val rttP95Ms: Double = 0.0,
    val jitterMs: Double = 0.0,
    val downlinkMbps: Double = 0.0,
    val uplinkMbps: Double = 0.0,
    val payloadBytes: Int = 0,
    val samples: Int = 0,
    val transport: String = "http",
    val target: String = "local",
    val status: String = "ok",
    val err: String? = null,
)

object SpeedtestRunner {
    suspend fun run(
        client: RemoteClient,
        baseUrl: String,
        target: String? = null,
    ): SpeedtestResult {
        val resolvedTarget = target?.trim()?.takeIf { it.isNotEmpty() } ?: "local"
        val downlinkPayloadBytes = 512 * 1024
        val uplinkPayloadBytes = 256 * 1024
        val pingSamplesTarget = 5

        val rttSamples = mutableListOf<Double>()
        var firstErr: String? = null

        repeat(pingSamplesTarget) {
            runCatching { client.probeSpeedtestPing(baseUrl) }
                .onSuccess { rttSamples.add(it) }
                .onFailure { if (firstErr == null) firstErr = it.message ?: "Ping probe failed" }
        }

        var downlinkMbps = 0.0
        var actualDownlinkBytes = 0
        runCatching { client.probeSpeedtestDownlink(baseUrl, downlinkPayloadBytes) }
            .onSuccess { (bytes, elapsedMs) ->
                actualDownlinkBytes = bytes
                if (elapsedMs > 0.0 && bytes > 0) {
                    downlinkMbps = (bytes.toDouble() * 8.0) / (elapsedMs * 1000.0)
                }
            }
            .onFailure { if (firstErr == null) firstErr = it.message ?: "Downlink probe failed" }

        var uplinkMbps = 0.0
        var actualUplinkBytes = 0
        runCatching { client.probeSpeedtestUplink(baseUrl, uplinkPayloadBytes) }
            .onSuccess { (bytes, elapsedMs, serverMbps) ->
                actualUplinkBytes = bytes
                uplinkMbps = when {
                    serverMbps != null && serverMbps > 0.0 -> serverMbps
                    elapsedMs > 0.0 && bytes > 0 -> (bytes.toDouble() * 8.0) / (elapsedMs * 1000.0)
                    else -> 0.0
                }
            }
            .onFailure { if (firstErr == null) firstErr = it.message ?: "Uplink probe failed" }

        val sorted = rttSamples.sorted()
        val rttMin = sorted.firstOrNull() ?: 0.0
        val rttAvg = if (sorted.isEmpty()) 0.0 else sorted.sum() / sorted.size
        val rttP95 = if (sorted.isEmpty()) {
            0.0
        } else {
            val idx = (ceil(sorted.size * 0.95).toInt() - 1).coerceIn(0, sorted.lastIndex)
            sorted[idx]
        }
        val jitter = if (rttSamples.size >= 2) {
            var diffSum = 0.0
            for (i in 1 until rttSamples.size) {
                diffSum += abs(rttSamples[i] - rttSamples[i - 1])
            }
            diffSum / (rttSamples.size - 1)
        } else {
            0.0
        }

        val status = if (rttSamples.isNotEmpty() && (downlinkMbps > 0.0 || uplinkMbps > 0.0)) "ok" else "error"
        val result = SpeedtestResult(
            rttMinMs = round2(rttMin),
            rttAvgMs = round2(rttAvg),
            rttP95Ms = round2(rttP95),
            jitterMs = round2(jitter),
            downlinkMbps = round2(downlinkMbps),
            uplinkMbps = round2(uplinkMbps),
            payloadBytes = maxOf(actualDownlinkBytes, actualUplinkBytes),
            samples = rttSamples.size,
            transport = "http",
            target = resolvedTarget,
            status = status,
            err = if (status == "ok") null else firstErr,
        )

        val level = if (status != "ok" || result.rttAvgMs >= 200.0) "warn" else "info"
        val fields = buildMap {
            put("rttMinMs", "%.2f".format(result.rttMinMs))
            put("rttAvgMs", "%.2f".format(result.rttAvgMs))
            put("rttP95Ms", "%.2f".format(result.rttP95Ms))
            put("jitterMs", "%.2f".format(result.jitterMs))
            put("downlinkMbps", "%.2f".format(result.downlinkMbps))
            put("uplinkMbps", "%.2f".format(result.uplinkMbps))
            put("payloadBytes", result.payloadBytes.toString())
            put("samples", result.samples.toString())
            put("transport", result.transport)
            put("target", result.target)
            put("status", result.status)
            result.err?.takeIf { it.isNotBlank() }?.let { put("err", it.take(200)) }
        }
        val msg = "desktop_speedtest rtt=%.1fms jitter=%.1fms dl=%.1fMbps ul=%.1fMbps (%s)".format(
            result.rttAvgMs,
            result.jitterMs,
            result.downlinkMbps,
            result.uplinkMbps,
            result.status,
        )
        ClientDiagnosticsLogger.log(level, "perf", msg, fields)

        runCatching { client.reportSpeedtestResult(baseUrl, result) }
        return result
    }

    private fun round2(v: Double): Double = (v * 100.0).roundToInt() / 100.0
}

suspend fun RemoteClient.probeSpeedtestPing(baseUrl: String): Double {
    val startNs = System.nanoTime()
    performAuthenticatedRawGet(baseUrl, "/api/debug/speedtest?ping=1")
    return ((System.nanoTime() - startNs) / 1_000_000.0).coerceAtLeast(0.0)
}

suspend fun RemoteClient.probeSpeedtestDownlink(baseUrl: String, bytes: Int): Pair<Int, Double> {
    val startNs = System.nanoTime()
    val data = performAuthenticatedRawGet(baseUrl, "/api/debug/speedtest?bytes=$bytes")
    val elapsedMs = ((System.nanoTime() - startNs) / 1_000_000.0).coerceAtLeast(0.001)
    return data.size to elapsedMs
}

suspend fun RemoteClient.probeSpeedtestUplink(baseUrl: String, bytes: Int): Triple<Int, Double, Double?> {
    val payload = ByteArray(bytes.coerceAtLeast(1024)) { 0xA5.toByte() }
    val startNs = System.nanoTime()
    val respText = performAuthenticatedBinaryPost(baseUrl, "/api/debug/speedtest", payload)
    val elapsedMs = ((System.nanoTime() - startNs) / 1_000_000.0).coerceAtLeast(0.001)
    val decoded = runCatching {
        if (respText.isBlank()) null else json.decodeFromString<SpeedtestUplinkProbeResponse>(respText)
    }.getOrNull()
    return Triple(decoded?.bytes ?: payload.size, elapsedMs, decoded?.uplinkMbps)
}

suspend fun RemoteClient.reportSpeedtestResult(baseUrl: String, result: SpeedtestResult) {
    val body = json.encodeToString(result)
    performAuthenticatedRequest(baseUrl, "POST", "/api/debug/speedtest", bodyJson = body)
}
