import Foundation
import SwiftUI

// MARK: - Shared WebSocket helpers required by TerminalSurface.swift (reused from Pebble)

let hubWebSocketSession: URLSession = {
    let config = URLSessionConfiguration.default
    config.waitsForConnectivity = false
    config.timeoutIntervalForRequest = 30
    return URLSession(configuration: config)
}()

final class HubWebSocketTaskDelegate: NSObject, URLSessionWebSocketDelegate, @unchecked Sendable {
    private let onOpen: () -> Void
    private let onClose: (URLSessionWebSocketTask.CloseCode, Data?) -> Void

    init(
        onOpen: @escaping () -> Void,
        onClose: @escaping (URLSessionWebSocketTask.CloseCode, Data?) -> Void
    ) {
        self.onOpen = onOpen
        self.onClose = onClose
    }

    func urlSession(
        _ session: URLSession,
        webSocketTask: URLSessionWebSocketTask,
        didOpenWithProtocol protocol: String?
    ) {
        onOpen()
    }

    func urlSession(
        _ session: URLSession,
        webSocketTask: URLSessionWebSocketTask,
        didCloseWith closeCode: URLSessionWebSocketTask.CloseCode,
        reason: Data?
    ) {
        onClose(closeCode, reason)
    }
}

// MARK: - Terminal API Models

struct TerminalTarget: Codable, Identifiable, Hashable {
    let id: String
    let name: String
    let local: Bool?
    let hostId: String?
    let os: String?
    let arch: String?
    let online: Bool
    let kind: String?
    let hostUrl: String?
}

struct TerminalTargetsResponse: Codable {
    let targets: [TerminalTarget]
}

struct TerminalSessionInfo: Codable, Identifiable, Hashable {
    let id: String
    let botId: String?
    let title: String
    let target: String
    let targetName: String?
    let cwd: String?
    let shell: String?
    let status: String
    let exitCode: Int?
    let cols: Int
    let rows: Int
    let createdAt: String?
    let lastActivityAt: String?
}

struct TerminalListResponse: Codable {
    let terminals: [TerminalSessionInfo]
}

struct TerminalCreatePayload: Encodable {
    let target: String
    let targetName: String?
    let cols: Int
    let rows: Int
}

struct TerminalDeleteResponse: Codable {
    let ok: Bool?
    let id: String?
}

// MARK: - RemoteClient Direct Terminal API (Zero Video Overhead)

extension RemoteClient {
    func fetchTerminalTargets() async throws -> [TerminalTarget] {
        guard let req = makeAuthenticatedRequest(method: "GET", path: "/api/terminal/targets", timeout: 8) else {
            throw hasConfiguredHost ? RemoteClientError.invalidURL(hostURLString) : RemoteClientError.noHostConfigured
        }
        let resp: TerminalTargetsResponse = try await executeAuthenticatedJSONRequest(req)
        return resp.targets
    }

    func listTerminals() async throws -> [TerminalSessionInfo] {
        guard let req = makeAuthenticatedRequest(method: "GET", path: "/api/terminals", timeout: 8) else {
            throw hasConfiguredHost ? RemoteClientError.invalidURL(hostURLString) : RemoteClientError.noHostConfigured
        }
        let resp: TerminalListResponse = try await executeAuthenticatedJSONRequest(req)
        return resp.terminals
    }

    func createTerminal(
        target: String,
        targetName: String?,
        cols: Int = 120,
        rows: Int = 36
    ) async throws -> TerminalSessionInfo {
        guard var req = makeAuthenticatedRequest(method: "POST", path: "/api/terminals", timeout: 15) else {
            throw hasConfiguredHost ? RemoteClientError.invalidURL(hostURLString) : RemoteClientError.noHostConfigured
        }
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        let payload = TerminalCreatePayload(target: target, targetName: targetName, cols: cols, rows: rows)
        req.httpBody = try Self.sharedJSONEncoder.encode(payload)
        return try await executeAuthenticatedJSONRequest(req)
    }

    func deleteTerminal(id: String) async throws {
        let escaped = id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id
        guard let req = makeAuthenticatedRequest(method: "DELETE", path: "/api/terminals/\(escaped)", timeout: 8) else {
            throw hasConfiguredHost ? RemoteClientError.invalidURL(hostURLString) : RemoteClientError.noHostConfigured
        }
        let _: TerminalDeleteResponse = try await executeAuthenticatedJSONRequest(req)
    }

    func makeTerminalWebSocketRequest(id: String) -> URLRequest? {
        let escaped = id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id
        guard let httpReq = makeAuthenticatedRequest(method: "GET", path: "/api/terminals/\(escaped)/ws", timeout: 30),
              let httpURL = httpReq.url,
              var comps = URLComponents(url: httpURL, resolvingAgainstBaseURL: false) else {
            return nil
        }
        if comps.scheme == "https" {
            comps.scheme = "wss"
        } else {
            comps.scheme = "ws"
        }
        guard let wsURL = comps.url else { return nil }
        var wsReq = URLRequest(url: wsURL)
        wsReq.timeoutInterval = 30
        if let auth = httpReq.value(forHTTPHeaderField: "Authorization") {
            wsReq.setValue(auth, forHTTPHeaderField: "Authorization")
        }
        if let host = comps.host {
            let originScheme = (httpURL.scheme == "https") ? "https" : "http"
            let portPart = comps.port.map { ":\($0)" } ?? ""
            wsReq.setValue("\(originScheme)://\(host)\(portPart)", forHTTPHeaderField: "Origin")
        }
        return wsReq
    }
}

// MARK: - Multi-Tab Terminal Workspace Store

@MainActor
final class TerminalTabItem: Identifiable {
    let id: String
    let info: TerminalSessionInfo
    let controller: TerminalSurfaceController

    init(info: TerminalSessionInfo) {
        self.id = info.id
        self.info = info
        self.controller = TerminalSurfaceController()
    }

    var hostLabel: String {
        if let name = info.targetName?.trimmingCharacters(in: .whitespacesAndNewlines), !name.isEmpty {
            return name
        }
        if !info.target.isEmpty && info.target != "local" {
            return info.target
        }
        return "This Device"
    }
}

@MainActor
final class TerminalWorkspaceStore: ObservableObject {
    @Published var targets: [TerminalTarget] = []
    @Published var selectedTargetID: String = "local"
    @Published var tabs: [TerminalTabItem] = []
    @Published var activeTabID: String? = nil
    @Published var isCreating: Bool = false
    @Published var errorMessage: String? = nil

    var activeTab: TerminalTabItem? {
        guard let activeTabID else { return tabs.first }
        return tabs.first(where: { $0.id == activeTabID }) ?? tabs.first
    }

    static func friendlyTerminalError(_ error: Error) -> String {
        switch error {
        case RemoteClientError.serverError(let statusCode, _):
            if statusCode == 404 || statusCode == 405 || statusCode == 501 {
                return "Host needs upgrade for Terminal."
            }
            return error.localizedDescription
        case RemoteClientError.nonJSONResponse:
            return "Host needs upgrade for Terminal."
        case is DecodingError:
            return "Host returned an incompatible Terminal response. Upgrade the host app and try again."
        default:
            return error.localizedDescription
        }
    }

    func refreshTargetsAndSessions(client: RemoteClient) async {
        guard client.hasConfiguredHost else { return }
        do {
            async let fetchedTargets = client.fetchTerminalTargets()
            async let fetchedSessions = client.listTerminals()
            let (nextTargets, nextSessions) = try await (fetchedTargets, fetchedSessions)
            targets = nextTargets
            if !nextTargets.contains(where: { $0.id == selectedTargetID }) {
                selectedTargetID = nextTargets.first?.id ?? "local"
            }

            // Attach any existing server sessions not yet represented in local tabs.
            for sess in nextSessions where !tabs.contains(where: { $0.id == sess.id }) {
                let tab = TerminalTabItem(info: sess)
                if let wsReq = client.makeTerminalWebSocketRequest(id: sess.id) {
                    tab.controller.connect(request: wsReq)
                }
                tabs.append(tab)
            }
            if activeTabID == nil {
                activeTabID = tabs.first?.id
            }
            errorMessage = nil
        } catch {
            errorMessage = Self.friendlyTerminalError(error)
        }
    }

    func openNewTab(
        client: RemoteClient,
        targetOverride: String? = nil,
        targetNameOverride: String? = nil
    ) async {
        guard client.hasConfiguredHost else { return }
        let targetID = (targetOverride ?? selectedTargetID).trimmingCharacters(in: .whitespacesAndNewlines)
        let resolvedTarget = targetID.isEmpty ? "local" : targetID
        let matched = targets.first(where: { $0.id == resolvedTarget })
        let resolvedName = targetNameOverride ?? matched?.name ?? resolvedTarget

        isCreating = true
        errorMessage = nil
        defer { isCreating = false }

        do {
            let created = try await client.createTerminal(
                target: resolvedTarget,
                targetName: resolvedName,
                cols: 120,
                rows: 36
            )
            let tab = TerminalTabItem(info: created)
            if let wsReq = client.makeTerminalWebSocketRequest(id: created.id) {
                tab.controller.connect(request: wsReq)
            }
            tabs.append(tab)
            activeTabID = tab.id
            selectedTargetID = resolvedTarget
            updateActiveStates()
        } catch {
            errorMessage = Self.friendlyTerminalError(error)
        }
    }

    func selectTab(_ id: String) {
        activeTabID = id
        updateActiveStates()
    }

    func closeTab(client: RemoteClient, id: String) async {
        if let idx = tabs.firstIndex(where: { $0.id == id }) {
            let removed = tabs.remove(at: idx)
            removed.controller.disconnect()
            if activeTabID == id {
                activeTabID = tabs.last?.id
            }
            updateActiveStates()
        }
        try? await client.deleteTerminal(id: id)
    }

    func updateActiveStates() {
        for tab in tabs {
            let isActive = tab.id == activeTabID
            tab.controller.setActive(isActive)
            if isActive {
                tab.controller.focus()
            }
        }
    }

    func closeAll() {
        for tab in tabs {
            tab.controller.disconnect()
        }
        tabs.removeAll()
        activeTabID = nil
    }
}
