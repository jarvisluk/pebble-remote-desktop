package com.jarvislu.pebbleremotedesktop.data

import kotlinx.serialization.encodeToString
import java.lang.ref.WeakReference
import java.net.URLEncoder

private val diagStrings: Map<String, String> = mapOf(
    "diagSpeedtestTitle" to "Network Speedtest",
    "diagSpeedtestRun" to "Run Speedtest",
    "diagSpeedtestRunning" to "Running Speedtest…",
    "diagSpeedtestRtt" to "RTT (Min / Avg / P95)",
    "diagSpeedtestJitter" to "Jitter",
    "diagSpeedtestDownlink" to "Downlink",
    "diagSpeedtestUplink" to "Uplink",
    "diagLogsTitle" to "Telemetry Logs",
    "diagLogsFilterAll" to "All",
    "diagLogsFilterPerf" to "Perf",
    "diagLogsFilterDesktop" to "Desktop",
    "diagLogsClear" to "Clear",
    "diagLogsEmpty" to "No telemetry logs yet.",
    "diagLogsRefresh" to "Refresh",
)

fun diagLocalized(key: String, fallback: String): String = diagStrings[key] ?: fallback

fun ClientDiagnosticsLogger.attach(client: RemoteClient, hostProvider: () -> String) {
    val clientRef = WeakReference(client)
    attachTransport(
        object : DiagLogTransport {
            override val canUpload: Boolean
                get() = clientRef.get() != null && hostProvider().trim().isNotBlank()

            override suspend fun uploadDebugLogs(
                source: String,
                sourceId: String,
                sourceName: String,
                entries: List<DiagLogEntry>,
            ): Int {
                val c = clientRef.get() ?: return 0
                val baseUrl = hostProvider().trim()
                if (baseUrl.isBlank()) return 0
                return c.uploadDebugLogs(
                    baseUrl = baseUrl,
                    source = source,
                    sourceId = sourceId,
                    sourceName = sourceName,
                    entries = entries,
                )
            }
        },
    )
}

suspend fun RemoteClient.fetchDebugLogs(
    baseUrl: String,
    category: String = "",
    level: String = "",
    query: String = "",
    limit: Int = 200,
): DiagLogsResponse {
    val parts = mutableListOf("limit=${limit.coerceIn(1, 1000)}")
    val cleanCat = category.trim()
    if (cleanCat.isNotEmpty() && !cleanCat.equals("all", ignoreCase = true)) {
        parts.add("category=${URLEncoder.encode(cleanCat, "UTF-8")}")
    }
    val cleanLvl = level.trim()
    if (cleanLvl.isNotEmpty() && !cleanLvl.equals("all", ignoreCase = true)) {
        parts.add("level=${URLEncoder.encode(cleanLvl, "UTF-8")}")
    }
    val cleanQ = query.trim()
    if (cleanQ.isNotEmpty()) {
        parts.add("q=${URLEncoder.encode(cleanQ, "UTF-8")}")
    }
    val raw = performAuthenticatedRequest(baseUrl, "GET", "/api/debug/logs?${parts.joinToString("&")}")
    return if (raw.isBlank()) DiagLogsResponse() else json.decodeFromString(raw)
}

suspend fun RemoteClient.uploadDebugLogs(
    baseUrl: String,
    source: String,
    sourceId: String,
    sourceName: String,
    entries: List<DiagLogEntry>,
): Int {
    val payload = DiagLogsUploadPayload(
        source = source,
        sourceId = sourceId,
        sourceName = sourceName,
        entries = entries.map {
            DiagLogsUploadEntry(
                ts = it.ts,
                level = it.level,
                category = it.category,
                message = it.message,
                fields = it.fields,
            )
        },
    )
    val body = json.encodeToString(payload)
    val raw = performAuthenticatedRequest(baseUrl, "POST", "/api/debug/logs", bodyJson = body)
    val resp = if (raw.isBlank()) DiagLogsUploadResponse() else json.decodeFromString<DiagLogsUploadResponse>(raw)
    return resp.accepted ?: entries.size
}

suspend fun RemoteClient.clearDebugLogs(baseUrl: String) {
    performAuthenticatedRequest(baseUrl, "DELETE", "/api/debug/logs")
}
