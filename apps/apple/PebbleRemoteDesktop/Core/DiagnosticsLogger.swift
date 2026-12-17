import Foundation
import PebbleDesktopKit

typealias DiagLogEntry = PebbleDesktopKit.DiagLogEntry
typealias DiagLogSourceSummary = PebbleDesktopKit.DiagLogSourceSummary
typealias DiagLogsResponse = PebbleDesktopKit.DiagLogsResponse
typealias DiagLogsUploadResponse = PebbleDesktopKit.DiagLogsUploadResponse
typealias DiagLogTransport = PebbleDesktopKit.DiagLogTransport
typealias ClientDiagnosticsLogger = PebbleDesktopKit.ClientDiagnosticsLogger

// MARK: - Localization Helper (English fallback, zero hardcoded CJK)

func diagLocalized(_ key: String, fallback: String) -> String {
    let resolved = Bundle.main.localizedString(forKey: key, value: fallback, table: nil)
    return resolved == key ? fallback : resolved
}

// MARK: - RemoteClient Transport Adapter

extension ClientDiagnosticsLogger {
    func attach(client: RemoteClient) {
        attach(transport: client)
    }
}

extension RemoteClient: DiagLogTransport {
    var canUploadDiagLogs: Bool { hasConfiguredHost }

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
        req.httpBody = try RemoteClient.sharedJSONEncoder.encode(payload)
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
}
