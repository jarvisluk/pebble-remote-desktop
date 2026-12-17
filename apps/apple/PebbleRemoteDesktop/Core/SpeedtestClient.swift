import Foundation
import PebbleDesktopKit

// MARK: - Speedtest Wire Models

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

// MARK: - Speedtest Runner (5x Ping RTT + 512KB Downlink + 256KB Uplink)

@MainActor
enum SpeedtestClient {
    static func run(client: RemoteClient, target: String? = nil) async -> SpeedtestResult {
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
            rttMinMs: round2(rttMin),
            rttAvgMs: round2(rttAvg),
            rttP95Ms: round2(rttP95),
            jitterMs: round2(jitter),
            downlinkMbps: round2(downlinkMbps),
            uplinkMbps: round2(uplinkMbps),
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
        ClientDiagnosticsLogger.shared.log(level, category: "perf", msg, fields: fields)

        await client.reportSpeedtestResult(result)
        return result
    }

    private static func round2(_ value: Double) -> Double {
        (value * 100.0).rounded() / 100.0
    }
}

// MARK: - RemoteClient Speedtest API

extension RemoteClient {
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
        let decoded = try? RemoteClient.sharedJSONDecoder.decode(SpeedtestUplinkProbeResponse.self, from: data)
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
        guard let encoded = try? RemoteClient.sharedJSONEncoder.encode(result) else { return }
        req.httpBody = encoded
        _ = try? await performRawRequest(req)
    }
}
