import Darwin
import Foundation
import os
#if canImport(MetricKit)
import MetricKit
#endif

// MARK: - Localization Helper (English fallback, zero hardcoded CJK)

func diagLocalized(_ key: String, fallback: String) -> String {
    let resolved = Bundle.main.localizedString(forKey: key, value: fallback, table: nil)
    return resolved == key ? fallback : resolved
}

// MARK: - Telemetry & Speedtest Wire Models

struct DiagLogEntry: Codable, Identifiable, Hashable, Sendable {
    var seq: UInt64
    var ts: Int64
    var level: String
    var source: String
    var sourceId: String?
    var sourceName: String?
    var category: String
    var message: String
    var fields: [String: String]?

    var id: String { "\(seq)-\(ts)-\(category)-\(message.prefix(24))" }
}

struct DiagLogSourceSummary: Codable, Identifiable, Hashable, Sendable {
    var source: String
    var sourceId: String?
    var sourceName: String?
    var count: Int
    var lastTs: Int64
    var errorCount: Int?

    var id: String { "\(source)|\(sourceId ?? "")" }
}

struct DiagLogsResponse: Codable, Sendable {
    var entries: [DiagLogEntry]
    var latestSeq: UInt64
    var sources: [DiagLogSourceSummary]
    var total: Int?
    var enabled: Bool?
}

struct DiagLogsUploadResponse: Codable, Sendable {
    var accepted: Int?
    var latestSeq: UInt64?
}

struct SpeedtestUplinkProbeResponse: Codable, Sendable {
    var ok: Bool?
    var bytes: Int?
    var serverRecvMs: Double?
    var uplinkMbps: Double?
}

struct SpeedtestResult: Codable, Equatable, Sendable {
    var rttMinMs: Double
    var rttAvgMs: Double
    var rttP95Ms: Double
    var jitterMs: Double
    var downlinkMbps: Double
    var uplinkMbps: Double
    var payloadBytes: Int
    var samples: Int
    var transport: String
    var target: String
    var status: String
    var err: String?
}

// MARK: - Crash Persistence & MetricKit

private struct DiagCrashRecord: Codable, Sendable {
    var ts: Int64
    var name: String
    var reason: String
    var stack: [String]
}

private nonisolated(unsafe) var diagPreviousExceptionHandler: (@convention(c) (NSException) -> Void)?
private nonisolated(unsafe) var diagCrashFileURL: URL?

private func diagUncaughtExceptionHandler(_ exception: NSException) {
    if let url = diagCrashFileURL {
        let record = DiagCrashRecord(
            ts: Int64(Date().timeIntervalSince1970 * 1000),
            name: exception.name.rawValue,
            reason: exception.reason ?? "",
            stack: Array(exception.callStackSymbols.prefix(20))
        )
        if let data = try? JSONEncoder().encode(record) {
            try? data.write(to: url, options: .atomic)
        }
    }
    diagPreviousExceptionHandler?(exception)
}

#if canImport(MetricKit)
@available(iOS 14.0, macOS 12.0, *)
private final class DiagMetricKitSubscriber: NSObject, MXMetricManagerSubscriber {
    nonisolated func didReceive(_ payloads: [MXMetricPayload]) {}

    nonisolated func didReceive(_ payloads: [MXDiagnosticPayload]) {
        for payload in payloads {
            if let crashes = payload.crashDiagnostics {
                for crash in crashes {
                    var fields: [String: String] = ["kind": "mx_crash"]
                    if let sig = crash.signal { fields["signal"] = sig.stringValue }
                    if let excType = crash.exceptionType { fields["exceptionType"] = excType.stringValue }
                    if let excCode = crash.exceptionCode { fields["exceptionCode"] = excCode.stringValue }
                    if let reason = crash.terminationReason, !reason.isEmpty {
                        fields["terminationReason"] = String(reason.prefix(240))
                    }
                    let frames = Self.extractTopFrames(from: crash.callStackTree.jsonRepresentation())
                    if !frames.isEmpty { fields["topFrames"] = frames }
                    let msg = "MetricKit crash: \(crash.terminationReason ?? "signal \(crash.signal?.stringValue ?? "unknown")")"
                    Task { @MainActor in
                        ClientDiagnosticsLogger.shared.log("error", category: "crash", msg, fields: fields)
                    }
                }
            }
            if let hangs = payload.hangDiagnostics {
                for hang in hangs {
                    var fields: [String: String] = ["kind": "mx_hang"]
                    let sec = hang.hangDuration.converted(to: .seconds).value
                    fields["durationSec"] = String(format: "%.2f", sec)
                    let frames = Self.extractTopFrames(from: hang.callStackTree.jsonRepresentation())
                    if !frames.isEmpty { fields["topFrames"] = frames }
                    let msg = String(format: "MetricKit hang: %.2fs", sec)
                    Task { @MainActor in
                        ClientDiagnosticsLogger.shared.log("error", category: "crash", msg, fields: fields)
                    }
                }
            }
        }
    }

    private nonisolated static func extractTopFrames(from data: Data) -> String {
        guard let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let stacks = root["callStacks"] as? [[String: Any]] else { return "" }
        var names: [String] = []
        func walk(_ frame: [String: Any]) {
            if names.count >= 8 { return }
            if let bin = frame["binaryName"] as? String {
                let offset = (frame["offsetIntoBinaryTextSegment"] as? NSNumber)?.stringValue ?? ""
                names.append(offset.isEmpty ? bin : "\(bin)+\(offset)")
            }
            if let sub = frame["subFrames"] as? [[String: Any]], let first = sub.first {
                walk(first)
            }
        }
        if let firstStack = stacks.first,
           let rootFrames = firstStack["callStackRootFrames"] as? [[String: Any]],
           let firstRoot = rootFrames.first {
            walk(firstRoot)
        }
        return names.joined(separator: " -> ")
    }
}
#endif

// MARK: - ClientDiagnosticsLogger

@MainActor
final class ClientDiagnosticsLogger {
    static let shared = ClientDiagnosticsLogger()

    private static let processStartUnixTime: TimeInterval = {
        var info = kinfo_proc()
        var size = MemoryLayout<kinfo_proc>.stride
        var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_PID, getpid()]
        let result = mib.withUnsafeMutableBufferPointer { ptr in
            sysctl(ptr.baseAddress, u_int(ptr.count), &info, &size, nil, 0)
        }
        if result == 0 {
            let tv = info.kp_proc.p_starttime
            if tv.tv_sec > 0 {
                return TimeInterval(tv.tv_sec) + TimeInterval(tv.tv_usec) / 1_000_000.0
            }
        }
        return Date().timeIntervalSince1970
    }()

    private var coldStartRecorded = false
    private let maxRingCount = 500
    private let maxPendingCount = 240
    private let maxDiskBytes = 512 * 1024
    private let trimTargetBytes = 384 * 1024
    private let deviceIDKey = "pebble.remoteDesktop.diag.device_id"
    private let sessionActiveKey = "pebble.remoteDesktop.diag.session_active"
    private let diskQueue = DispatchQueue(label: "com.jarvislu.pebbleRemoteDesktop.diag.disk", qos: .utility)
    private let osLog = Logger(
        subsystem: Bundle.main.bundleIdentifier ?? "com.jarvislu.pebble-remote-desktop",
        category: "diag"
    )

    private var ring: [DiagLogEntry] = []
    private var pending: [DiagLogEntry] = []
    private var localSeq: UInt64 = 0
    private weak var client: RemoteClient?
    private var flushTask: Task<Void, Never>?
    private var flushing = false
    private var consecutiveFlushFailures = 0
    private var sessionStarted = false
    private var exceptionHandlerInstalled = false
    #if canImport(MetricKit)
    private var metricKitSubscriber: AnyObject?
    #endif

    private let currentLogURL: URL?
    private let prevLogURL: URL?
    private let crashFileURL: URL?

    let source: String
    let sourceId: String
    let sourceName: String

    private init() {
        #if os(macOS)
        let diagSource = "macos"
        #else
        let diagSource = "ios"
        #endif
        self.source = diagSource
        self.sourceName = platformDeviceName
        if let saved = UserDefaults.standard.string(forKey: deviceIDKey), !saved.isEmpty {
            self.sourceId = saved
        } else {
            let fresh = "\(diagSource)-\(UUID().uuidString.prefix(8).lowercased())"
            UserDefaults.standard.set(fresh, forKey: deviceIDKey)
            self.sourceId = fresh
        }

        if let caches = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first {
            let dir = caches.appendingPathComponent("PebbleDesktopDiagnostics", isDirectory: true)
            try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            self.currentLogURL = dir.appendingPathComponent("session-current.jsonl")
            self.prevLogURL = dir.appendingPathComponent("session-prev.jsonl")
            self.crashFileURL = dir.appendingPathComponent("crash-last.json")
        } else {
            self.currentLogURL = nil
            self.prevLogURL = nil
            self.crashFileURL = nil
        }
    }

    func startSession() {
        guard !sessionStarted else { return }
        sessionStarted = true
        let wasActive = UserDefaults.standard.bool(forKey: sessionActiveKey)
        UserDefaults.standard.set(true, forKey: sessionActiveKey)

        let curURL = currentLogURL
        let prevURL = prevLogURL
        let crashURL = crashFileURL

        installExceptionHandler()
        registerMetricKit()

        diskQueue.async { [weak self] in
            var crashRecord: DiagCrashRecord?
            var prevTail: [DiagLogEntry] = []
            let fm = FileManager.default
            if let curURL, let prevURL, fm.fileExists(atPath: curURL.path) {
                let size = (try? fm.attributesOfItem(atPath: curURL.path)[.size] as? Int) ?? 0
                if size > 0 {
                    try? fm.removeItem(at: prevURL)
                    try? fm.moveItem(at: curURL, to: prevURL)
                } else {
                    try? fm.removeItem(at: curURL)
                }
            }
            if let crashURL, fm.fileExists(atPath: crashURL.path) {
                if let data = try? Data(contentsOf: crashURL),
                   let decoded = try? JSONDecoder().decode(DiagCrashRecord.self, from: data) {
                    crashRecord = decoded
                }
                try? fm.removeItem(at: crashURL)
            }
            if (wasActive || crashRecord != nil), let prevURL {
                prevTail = Self.readJSONLTail(from: prevURL, limit: 40)
            }
            guard wasActive || crashRecord != nil else { return }
            let capturedCrash = crashRecord
            let capturedTail = prevTail
            Task { @MainActor [weak self] in
                guard let self else { return }
                for var entry in capturedTail {
                    var f = entry.fields ?? [:]
                    f["prevSession"] = "true"
                    entry.fields = f
                    self.appendToMemory(entry, enqueuePending: true)
                }
                if let crash = capturedCrash {
                    var fields: [String: String] = ["kind": "ns_exception", "name": crash.name]
                    if !crash.reason.isEmpty { fields["reason"] = String(crash.reason.prefix(240)) }
                    if !crash.stack.isEmpty { fields["topFrames"] = String(crash.stack.prefix(8).joined(separator: " | ").prefix(480)) }
                    let msg = crash.reason.isEmpty ? "Uncaught exception: \(crash.name)" : "Uncaught exception: \(crash.name) — \(crash.reason)"
                    self.log("error", category: "crash", msg, fields: fields)
                } else {
                    self.log("error", category: "crash", "Previous session did not exit cleanly (crash or jetsam)", fields: ["kind": "unclean_exit", "prevEntries": "\(capturedTail.count)"])
                }
            }
        }
    }

    func markActive() {
        if !sessionStarted { startSession(); return }
        UserDefaults.standard.set(true, forKey: sessionActiveKey)
    }

    func markCleanBackground() {
        UserDefaults.standard.set(false, forKey: sessionActiveKey)
    }

    func markCleanExit() {
        UserDefaults.standard.set(false, forKey: sessionActiveKey)
        diskQueue.sync {}
    }

    private func installExceptionHandler() {
        guard !exceptionHandlerInstalled else { return }
        exceptionHandlerInstalled = true
        diagCrashFileURL = crashFileURL
        diagPreviousExceptionHandler = NSGetUncaughtExceptionHandler()
        NSSetUncaughtExceptionHandler(diagUncaughtExceptionHandler)
    }

    private func registerMetricKit() {
        #if canImport(MetricKit)
        if #available(iOS 14.0, macOS 12.0, *) {
            guard metricKitSubscriber == nil else { return }
            let sub = DiagMetricKitSubscriber()
            metricKitSubscriber = sub
            MXMetricManager.shared.add(sub)
        }
        #endif
    }

    func recordColdStartIfNeeded(stage: String) {
        guard !coldStartRecorded else { return }
        coldStartRecorded = true
        let ms = max(0, Int((Date().timeIntervalSince1970 - Self.processStartUnixTime) * 1000))
        let level = ms >= 2000 ? "warn" : "info"
        log(level, category: "perf", "app_cold_start (\(ms)ms)", fields: [
            "coldStartMs": "\(ms)",
            "stage": stage
        ])
    }

    func attach(client: RemoteClient) {
        self.client = client
        self.consecutiveFlushFailures = 0
        if !pending.isEmpty {
            scheduleFlush(delayMs: 800)
        }
    }

    func log(_ level: String, category: String, _ message: String, fields: [String: String] = [:]) {
        let cleanMsg = message.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cleanMsg.isEmpty else { return }
        localSeq += 1
        let lvl = level.lowercased()
        let cat = category.lowercased()
        let entry = DiagLogEntry(
            seq: localSeq,
            ts: Int64(Date().timeIntervalSince1970 * 1000),
            level: lvl,
            source: source,
            sourceId: sourceId,
            sourceName: sourceName,
            category: cat,
            message: String(cleanMsg.prefix(600)),
            fields: fields.isEmpty ? nil : fields
        )
        appendToMemory(entry, enqueuePending: true)
        persistEntry(entry)
        mirrorToOSLog(entry)
        let urgent = (lvl == "error" || lvl == "warn")
        scheduleFlush(delayMs: urgent ? 1_000 : 4_000)
    }

    func clearLocal() {
        ring.removeAll()
        pending.removeAll()
        if let url = currentLogURL {
            diskQueue.async {
                try? FileManager.default.removeItem(at: url)
            }
        }
    }

    func localEntries(category: String = "", level: String = "", query: String = "", limit: Int = 200) -> [DiagLogEntry] {
        let catFilter = category.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let lvlFilter = level.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let filtered = ring.filter { e in
            if !catFilter.isEmpty && catFilter != "all" && e.category.lowercased() != catFilter { return false }
            if !lvlFilter.isEmpty && lvlFilter != "all" && e.level.lowercased() != lvlFilter { return false }
            if !q.isEmpty {
                let fieldsStr = e.fields?.map { "\($0.key)=\($0.value)" }.joined(separator: " ") ?? ""
                let hay = "\(e.category) \(e.message) \(fieldsStr)".lowercased()
                if !hay.contains(q) { return false }
            }
            return true
        }
        let clampedLimit = max(1, min(1000, limit))
        return Array(filtered.suffix(clampedLimit))
    }

    private func appendToMemory(_ entry: DiagLogEntry, enqueuePending: Bool) {
        ring.append(entry)
        if ring.count > maxRingCount { ring.removeFirst(ring.count - maxRingCount) }
        if enqueuePending {
            pending.append(entry)
            if pending.count > maxPendingCount { pending.removeFirst(pending.count - maxPendingCount) }
        }
    }

    private func mirrorToOSLog(_ entry: DiagLogEntry) {
        let cat = entry.category
        let msg = entry.message
        switch entry.level {
        case "error": osLog.error("[\(cat, privacy: .public)] \(msg, privacy: .public)")
        case "warn": osLog.warning("[\(cat, privacy: .public)] \(msg, privacy: .public)")
        case "debug": osLog.debug("[\(cat, privacy: .public)] \(msg, privacy: .public)")
        default: osLog.info("[\(cat, privacy: .public)] \(msg, privacy: .public)")
        }
    }

    private func persistEntry(_ entry: DiagLogEntry) {
        guard let url = currentLogURL else { return }
        let maxBytes = maxDiskBytes
        let trimBytes = trimTargetBytes
        diskQueue.async {
            guard let encoded = try? JSONEncoder().encode(entry) else { return }
            var line = encoded
            line.append(0x0A)
            let fm = FileManager.default
            if !fm.fileExists(atPath: url.path) {
                try? line.write(to: url, options: .atomic)
                return
            }
            if let handle = try? FileHandle(forWritingTo: url) {
                defer { try? handle.close() }
                _ = try? handle.seekToEnd()
                try? handle.write(contentsOf: line)
            }
            if let size = (try? fm.attributesOfItem(atPath: url.path)[.size] as? Int), size > maxBytes,
               let full = try? Data(contentsOf: url), full.count > trimBytes {
                var slice = full.suffix(trimBytes)
                if let nl = slice.firstIndex(of: 0x0A), nl < slice.endIndex {
                    slice = slice[slice.index(after: nl)...]
                }
                try? Data(slice).write(to: url, options: .atomic)
            }
        }
    }

    private nonisolated static func readJSONLTail(from url: URL, limit: Int) -> [DiagLogEntry] {
        guard let data = try? Data(contentsOf: url), !data.isEmpty,
              let text = String(data: data, encoding: .utf8) else { return [] }
        let lines = text.split(separator: "\n", omittingEmptySubsequences: true)
        let decoder = JSONDecoder()
        var out: [DiagLogEntry] = []
        for line in lines.suffix(limit) {
            if let d = line.data(using: .utf8), let entry = try? decoder.decode(DiagLogEntry.self, from: d) {
                out.append(entry)
            }
        }
        return out
    }

    @discardableResult
    func flushNow(includeRecentIfEmpty: Bool = false, fromScheduledTimer: Bool = false) async -> Int {
        guard let client, client.hasConfiguredHost else { return 0 }
        guard !flushing else { return 0 }
        if !fromScheduledTimer {
            flushTask?.cancel()
            flushTask = nil
        }
        let fromPending = !pending.isEmpty
        let uploadedCount: Int
        let batch: [DiagLogEntry]
        if fromPending {
            uploadedCount = min(pending.count, 80)
            batch = Array(pending.prefix(uploadedCount))
        } else if includeRecentIfEmpty {
            uploadedCount = 0
            batch = Array(ring.suffix(60))
        } else {
            return 0
        }
        guard !batch.isEmpty else { return 0 }
        flushing = true
        defer { flushing = false }
        do {
            let accepted = try await client.uploadDebugLogs(
                source: source,
                sourceId: sourceId,
                sourceName: sourceName,
                entries: batch
            )
            consecutiveFlushFailures = 0
            if fromPending && uploadedCount > 0 {
                let toRemove = min(uploadedCount, pending.count)
                pending.removeFirst(toRemove)
            }
            if !pending.isEmpty {
                scheduleFlush(delayMs: 600)
            }
            return accepted
        } catch {
            consecutiveFlushFailures += 1
            if !pending.isEmpty, let client = self.client, client.hasConfiguredHost {
                let shift = min(consecutiveFlushFailures - 1, 3)
                let backoffMs = min(UInt64(60_000), UInt64(5_000) * (UInt64(1) << shift))
                scheduleFlush(delayMs: backoffMs)
            }
            return 0
        }
    }

    private func scheduleFlush(delayMs: UInt64) {
        guard let client, client.hasConfiguredHost else { return }
        if flushTask != nil && delayMs > 1_500 { return }
        flushTask?.cancel()
        flushTask = Task { [weak self] in
            try? await Task.sleep(nanoseconds: delayMs * 1_000_000)
            guard let self, !Task.isCancelled else { return }
            self.flushTask = nil
            _ = await self.flushNow(includeRecentIfEmpty: false, fromScheduledTimer: true)
        }
    }

    // MARK: - Speedtest Runner (5x Ping RTT + 512KB Downlink + 256KB Uplink)

    func runSpeedtest(client: RemoteClient, target: String? = nil) async -> SpeedtestResult {
        let resolvedTarget = (target?.trimmingCharacters(in: .whitespacesAndNewlines)).flatMap { $0.isEmpty ? nil : $0 }
            ?? client.activeDesktopTarget
            ?? "local"
        let downlinkPayloadBytes = 512 * 1024
        let uplinkPayloadBytes = 256 * 1024
        let pingSamplesTarget = 5

        var rttSamples: [Double] = []
        var firstError: String? = nil

        for _ in 0..<pingSamplesTarget {
            do {
                let ms = try await client.probeSpeedtestPing()
                rttSamples.append(ms)
            } catch {
                if firstError == nil { firstError = error.localizedDescription }
            }
        }

        var downlinkMbps = 0.0
        var actualDownlinkBytes = 0
        do {
            let dl = try await client.probeSpeedtestDownlink(bytes: downlinkPayloadBytes)
            actualDownlinkBytes = dl.bytes
            if dl.elapsedMs > 0 && dl.bytes > 0 {
                downlinkMbps = (Double(dl.bytes) * 8.0) / (dl.elapsedMs * 1000.0)
            }
        } catch {
            if firstError == nil { firstError = error.localizedDescription }
        }

        var uplinkMbps = 0.0
        var actualUplinkBytes = 0
        do {
            let ul = try await client.probeSpeedtestUplink(bytes: uplinkPayloadBytes)
            actualUplinkBytes = ul.bytes
            if let serverMbps = ul.serverMbps, serverMbps > 0 {
                uplinkMbps = serverMbps
            } else if ul.elapsedMs > 0 && ul.bytes > 0 {
                uplinkMbps = (Double(ul.bytes) * 8.0) / (ul.elapsedMs * 1000.0)
            }
        } catch {
            if firstError == nil { firstError = error.localizedDescription }
        }

        let sortedRtts = rttSamples.sorted()
        let rttMin = sortedRtts.first ?? 0.0
        let rttAvg = sortedRtts.isEmpty ? 0.0 : (sortedRtts.reduce(0, +) / Double(sortedRtts.count))
        let rttP95: Double = {
            guard !sortedRtts.isEmpty else { return 0.0 }
            let idx = min(sortedRtts.count - 1, Int(ceil(Double(sortedRtts.count) * 0.95)) - 1)
            return sortedRtts[max(0, idx)]
        }()
        let jitter: Double = {
            guard rttSamples.count >= 2 else { return 0.0 }
            var diffSum = 0.0
            for i in 1..<rttSamples.count {
                diffSum += abs(rttSamples[i] - rttSamples[i - 1])
            }
            return diffSum / Double(rttSamples.count - 1)
        }()

        let status = (!rttSamples.isEmpty && (downlinkMbps > 0 || uplinkMbps > 0)) ? "ok" : "error"
        let result = SpeedtestResult(
            rttMinMs: Self.round2(rttMin),
            rttAvgMs: Self.round2(rttAvg),
            rttP95Ms: Self.round2(rttP95),
            jitterMs: Self.round2(jitter),
            downlinkMbps: Self.round2(downlinkMbps),
            uplinkMbps: Self.round2(uplinkMbps),
            payloadBytes: max(actualDownlinkBytes, actualUplinkBytes),
            samples: rttSamples.count,
            transport: "http",
            target: resolvedTarget,
            status: status,
            err: status == "ok" ? nil : firstError
        )

        let level = (status != "ok" || result.rttAvgMs >= 200.0) ? "warn" : "info"
        var fields: [String: String] = [
            "rttMinMs": String(format: "%.2f", result.rttMinMs),
            "rttAvgMs": String(format: "%.2f", result.rttAvgMs),
            "rttP95Ms": String(format: "%.2f", result.rttP95Ms),
            "jitterMs": String(format: "%.2f", result.jitterMs),
            "downlinkMbps": String(format: "%.2f", result.downlinkMbps),
            "uplinkMbps": String(format: "%.2f", result.uplinkMbps),
            "payloadBytes": "\(result.payloadBytes)",
            "samples": "\(result.samples)",
            "transport": result.transport,
            "target": result.target,
            "status": result.status
        ]
        if let err = result.err, !err.isEmpty {
            fields["err"] = String(err.prefix(200))
        }
        let msg = String(
            format: "desktop_speedtest rtt=%.1fms jitter=%.1fms dl=%.1fMbps ul=%.1fMbps (%@)",
            result.rttAvgMs,
            result.jitterMs,
            result.downlinkMbps,
            result.uplinkMbps,
            result.status
        )
        log(level, category: "perf", msg, fields: fields)

        await client.reportSpeedtestResult(result)
        return result
    }

    private static func round2(_ value: Double) -> Double {
        (value * 100.0).rounded() / 100.0
    }
}

// MARK: - RemoteClient Diagnostics & Speedtest API

extension RemoteClient {
    func fetchDebugLogs(
        category: String = "",
        level: String = "",
        query: String = "",
        limit: Int = 200
    ) async throws -> DiagLogsResponse {
        var items: [URLQueryItem] = [
            URLQueryItem(name: "limit", value: String(max(1, min(1000, limit))))
        ]
        let cleanCat = category.trimmingCharacters(in: .whitespacesAndNewlines)
        if !cleanCat.isEmpty && cleanCat.lowercased() != "all" {
            items.append(URLQueryItem(name: "category", value: cleanCat))
        }
        let cleanLevel = level.trimmingCharacters(in: .whitespacesAndNewlines)
        if !cleanLevel.isEmpty && cleanLevel.lowercased() != "all" {
            items.append(URLQueryItem(name: "level", value: cleanLevel))
        }
        let cleanQ = query.trimmingCharacters(in: .whitespacesAndNewlines)
        if !cleanQ.isEmpty {
            items.append(URLQueryItem(name: "q", value: cleanQ))
        }
        guard let req = makeAuthenticatedRequest(method: "GET", path: "/api/debug/logs", queryItems: items, timeout: 12) else {
            throw hasConfiguredHost ? RemoteClientError.invalidURL(hostURLString) : RemoteClientError.noHostConfigured
        }
        return try await executeAuthenticatedJSONRequest(req)
    }

    func uploadDebugLogs(
        source: String,
        sourceId: String,
        sourceName: String,
        entries: [DiagLogEntry]
    ) async throws -> Int {
        struct UploadEntry: Encodable {
            var ts: Int64
            var level: String
            var category: String
            var message: String
            var fields: [String: String]?
        }
        struct UploadPayload: Encodable {
            var source: String
            var sourceId: String
            var sourceName: String
            var entries: [UploadEntry]
        }
        guard var req = makeAuthenticatedRequest(method: "POST", path: "/api/debug/logs", timeout: 10) else {
            throw hasConfiguredHost ? RemoteClientError.invalidURL(hostURLString) : RemoteClientError.noHostConfigured
        }
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        let payload = UploadPayload(
            source: source,
            sourceId: sourceId,
            sourceName: sourceName,
            entries: entries.map {
                UploadEntry(
                    ts: $0.ts,
                    level: $0.level,
                    category: $0.category,
                    message: $0.message,
                    fields: $0.fields
                )
            }
        )
        req.httpBody = try JSONEncoder().encode(payload)
        let resp: DiagLogsUploadResponse = try await executeAuthenticatedJSONRequest(req)
        return resp.accepted ?? entries.count
    }

    func clearDebugLogs() async throws {
        struct OKResp: Decodable { var ok: Bool? }
        guard let req = makeAuthenticatedRequest(method: "DELETE", path: "/api/debug/logs", timeout: 10) else {
            throw hasConfiguredHost ? RemoteClientError.invalidURL(hostURLString) : RemoteClientError.noHostConfigured
        }
        let _: OKResp = try await executeAuthenticatedJSONRequest(req)
    }

    func probeSpeedtestPing() async throws -> Double {
        guard let req = makeAuthenticatedRequest(
            method: "GET",
            path: "/api/debug/speedtest",
            queryItems: [URLQueryItem(name: "ping", value: "1")],
            timeout: 8
        ) else {
            throw hasConfiguredHost ? RemoteClientError.invalidURL(hostURLString) : RemoteClientError.noHostConfigured
        }
        let start = CFAbsoluteTimeGetCurrent()
        let (_, response) = try await performRawRequest(req)
        let elapsedMs = (CFAbsoluteTimeGetCurrent() - start) * 1000.0
        guard let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode) else {
            let code = (response as? HTTPURLResponse)?.statusCode ?? 0
            throw RemoteClientError.serverError(statusCode: code, message: "Speedtest ping failed (HTTP \(code))")
        }
        return max(0.0, elapsedMs)
    }

    func probeSpeedtestDownlink(bytes: Int) async throws -> (bytes: Int, elapsedMs: Double) {
        guard let req = makeAuthenticatedRequest(
            method: "GET",
            path: "/api/debug/speedtest",
            queryItems: [URLQueryItem(name: "bytes", value: "\(bytes)")],
            timeout: 20
        ) else {
            throw hasConfiguredHost ? RemoteClientError.invalidURL(hostURLString) : RemoteClientError.noHostConfigured
        }
        let start = CFAbsoluteTimeGetCurrent()
        let (data, response) = try await performRawRequest(req)
        let elapsedMs = (CFAbsoluteTimeGetCurrent() - start) * 1000.0
        guard let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode) else {
            let code = (response as? HTTPURLResponse)?.statusCode ?? 0
            throw RemoteClientError.serverError(statusCode: code, message: "Speedtest downlink failed (HTTP \(code))")
        }
        return (data.count, max(0.001, elapsedMs))
    }

    func probeSpeedtestUplink(bytes: Int) async throws -> (bytes: Int, elapsedMs: Double, serverMbps: Double?) {
        guard var req = makeAuthenticatedRequest(
            method: "POST",
            path: "/api/debug/speedtest",
            timeout: 20
        ) else {
            throw hasConfiguredHost ? RemoteClientError.invalidURL(hostURLString) : RemoteClientError.noHostConfigured
        }
        req.setValue("application/octet-stream", forHTTPHeaderField: "Content-Type")
        req.httpBody = Data(repeating: 0xA5, count: max(1024, bytes))
        let start = CFAbsoluteTimeGetCurrent()
        let (data, response) = try await performRawRequest(req)
        let elapsedMs = (CFAbsoluteTimeGetCurrent() - start) * 1000.0
        guard let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode) else {
            let code = (response as? HTTPURLResponse)?.statusCode ?? 0
            throw RemoteClientError.serverError(statusCode: code, message: "Speedtest uplink failed (HTTP \(code))")
        }
        let decoded = try? JSONDecoder().decode(SpeedtestUplinkProbeResponse.self, from: data)
        return (decoded?.bytes ?? bytes, max(0.001, elapsedMs), decoded?.uplinkMbps)
    }

    func reportSpeedtestResult(_ result: SpeedtestResult) async {
        guard var req = makeAuthenticatedRequest(
            method: "POST",
            path: "/api/debug/speedtest",
            timeout: 10
        ) else {
            return
        }
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        guard let encoded = try? JSONEncoder().encode(result) else { return }
        req.httpBody = encoded
        _ = try? await performRawRequest(req)
    }
}
