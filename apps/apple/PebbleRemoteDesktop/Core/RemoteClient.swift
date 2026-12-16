import Combine
import CoreGraphics
import Foundation
import ImageIO
#if os(iOS)
import UIKit
#endif

enum RemoteClientError: LocalizedError {
    case invalidURL(String)
    case serverError(statusCode: Int, message: String)
    case invalidResponse

    var errorDescription: String? {
        switch self {
        case .invalidURL(let raw):
            return "Invalid host URL: \(raw)"
        case .serverError(let code, let message):
            return message.isEmpty ? "Server returned HTTP \(code)" : message
        case .invalidResponse:
            return "Invalid server response"
        }
    }
}

/// Pure-Swift URLSession + WebSocket + ImageIO client for `pebble-remote-desktop`.
@MainActor
final class RemoteClient: ObservableObject {
    private static let hostURLDefaultsKey = "pebble.remoteDesktop.hostURL"
    private static let meshSessionTokenDefaultsKey = "pebble.remoteDesktop.meshSessionToken"
    private static let localPeerIDDefaultsKey = "pebble.remoteDesktop.localPeerID"

    private static var defaultHostURL: String {
        #if os(iOS)
        return "http://192.168.31.86:7890"
        #else
        return "http://127.0.0.1:7890"
        #endif
    }

    @Published var hostURLString: String
    @Published var hostInfo: HostInfo?
    @Published var displays: [DisplayInfo] = []
    @Published var selectedDisplayID: String = "main"
    @Published var targetFPS: Int = 30
    @Published var isConnected: Bool = false
    @Published var connectionError: String?
    @Published var currentFrame: CGImage?
    @Published var currentFPS: Double = 0
    @Published var vaultItems: [VaultItem] = []
    @Published var auditEvents: [AuditEvent] = []
    @Published var activeInvite: MeshInvite?
    @Published var pairedPeers: [MeshPeer] = []
    @Published var pairingStatusMessage: String?

    private let session: URLSession
    private var webSocketTask: URLSessionWebSocketTask?
    private var streamTask: Task<Void, Never>?
    private var fallbackPollTask: Task<Void, Never>?
    private var shouldStayConnected: Bool = false
    private var frameTimestamps: [CFTimeInterval] = []

    init() {
        let config = URLSessionConfiguration.default
        config.timeoutIntervalForRequest = 15
        config.timeoutIntervalForResource = 60
        config.waitsForConnectivity = false
        self.session = URLSession(configuration: config)

        let saved = UserDefaults.standard.string(forKey: Self.hostURLDefaultsKey)?
            .trimmingCharacters(in: .whitespacesAndNewlines)
        if let saved, !saved.isEmpty {
            self.hostURLString = Self.normalizeBaseURL(saved)
        } else {
            self.hostURLString = Self.defaultHostURL
        }
    }

    deinit {
        streamTask?.cancel()
        fallbackPollTask?.cancel()
        webSocketTask?.cancel(with: .goingAway, reason: nil)
    }

    // MARK: - Connection Lifecycle

    func setHostURL(_ raw: String) {
        let normalized = Self.normalizeBaseURL(raw)
        hostURLString = normalized
        UserDefaults.standard.set(normalized, forKey: Self.hostURLDefaultsKey)
        if shouldStayConnected {
            connect()
        }
    }

    func connect() {
        stopTasks()
        shouldStayConnected = true
        connectionError = nil

        streamTask = Task { [weak self] in
            guard let self else { return }
            await self.refreshInfo()
            await self.runWebSocketLoop()
        }
    }

    func disconnect() {
        shouldStayConnected = false
        stopTasks()
        isConnected = false
        currentFPS = 0
        frameTimestamps.removeAll()
    }

    private func stopTasks() {
        streamTask?.cancel()
        streamTask = nil
        fallbackPollTask?.cancel()
        fallbackPollTask = nil
        webSocketTask?.cancel(with: .normalClosure, reason: nil)
        webSocketTask = nil
    }

    private func runWebSocketLoop() async {
        var reconnectDelaySec: Double = 1.0

        while !Task.isCancelled && shouldStayConnected {
            guard let wsURL = makeWebSocketURL() else {
                connectionError = RemoteClientError.invalidURL(hostURLString).localizedDescription
                isConnected = false
                return
            }

            let task = session.webSocketTask(with: wsURL)
            webSocketTask = task
            task.resume()

            var receivedAnyFrame = false

            do {
                while !Task.isCancelled && shouldStayConnected {
                    let message = try await task.receive()
                    switch message {
                    case .data(let data):
                        if let cgImage = await Self.decodeCGImageOffMain(data) {
                            stopFallbackPolling()
                            currentFrame = cgImage
                            isConnected = true
                            connectionError = nil
                            receivedAnyFrame = true
                            reconnectDelaySec = 1.0
                            recordFrameTimestamp()
                        }
                    case .string(let text):
                        handleServerStatusText(text)
                    @unknown default:
                        break
                    }
                }
            } catch {
                if Task.isCancelled || !shouldStayConnected {
                    break
                }
                isConnected = false
                currentFPS = 0
                frameTimestamps.removeAll()
                connectionError = error.localizedDescription

                // Fall back to HTTP frame polling while waiting to reconnect WebSocket.
                startFallbackPolling()
            }

            task.cancel(with: .goingAway, reason: nil)
            if webSocketTask === task {
                webSocketTask = nil
            }

            if !shouldStayConnected || Task.isCancelled {
                break
            }

            let delay = receivedAnyFrame ? 1.0 : reconnectDelaySec
            try? await Task.sleep(nanoseconds: UInt64(delay * 1_000_000_000))
            reconnectDelaySec = min(reconnectDelaySec * 2.0, 5.0)
        }
    }

    private func startFallbackPolling() {
        guard fallbackPollTask == nil, shouldStayConnected else { return }
        fallbackPollTask = Task { [weak self] in
            guard let self else { return }
            while !Task.isCancelled && self.shouldStayConnected && !self.isConnected {
                if let frame = await self.fetchSingleFrameHTTP() {
                    self.currentFrame = frame
                    self.recordFrameTimestamp()
                }
                let fps = max(1, min(self.targetFPS, 10))
                let intervalNs = UInt64((1.0 / Double(fps)) * 1_000_000_000)
                try? await Task.sleep(nanoseconds: intervalNs)
            }
            self.fallbackPollTask = nil
        }
    }

    private func stopFallbackPolling() {
        fallbackPollTask?.cancel()
        fallbackPollTask = nil
    }

    private func fetchSingleFrameHTTP() async -> CGImage? {
        guard let url = makeHTTPURL(
            path: "/api/desktop/frame",
            queryItems: [URLQueryItem(name: "display", value: selectedDisplayID)]
        ) else {
            return nil
        }
        var req = URLRequest(url: url)
        req.cachePolicy = .reloadIgnoringLocalCacheData
        guard let (data, response) = try? await session.data(for: req),
              let http = response as? HTTPURLResponse,
              (200..<300).contains(http.statusCode),
              !data.isEmpty else {
            return nil
        }
        return await Self.decodeCGImageOffMain(data)
    }

    private func handleServerStatusText(_ text: String) {
        guard let data = text.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            return
        }
        if let connected = obj["connected"] as? Bool {
            isConnected = connected
        }
        if let err = obj["error"] as? String, !err.isEmpty {
            connectionError = err
        }
    }

    private func recordFrameTimestamp() {
        let now = CFAbsoluteTimeGetCurrent()
        frameTimestamps.append(now)
        let cutoff = now - 1.0
        while let first = frameTimestamps.first, first < cutoff {
            frameTimestamps.removeFirst()
        }
        currentFPS = Double(frameTimestamps.count)
    }

    private nonisolated static func decodeCGImageOffMain(_ data: Data) async -> CGImage? {
        await Task.detached(priority: .userInitiated) {
            guard let source = CGImageSourceCreateWithData(data as CFData, nil) else {
                return nil
            }
            let options: [CFString: Any] = [
                kCGImageSourceShouldCache: false,
                kCGImageSourceShouldCacheImmediately: true
            ]
            return CGImageSourceCreateImageAtIndex(source, 0, options as CFDictionary)
        }.value
    }

    // MARK: - Host Info & Vault API

    func refreshInfo() async {
        do {
            let info: HostInfo = try await requestJSON(method: "GET", path: "/api/info")
            hostInfo = info
            displays = info.displays
            if !displays.isEmpty && !displays.contains(where: { $0.id == selectedDisplayID }) {
                selectedDisplayID = displays.first(where: { $0.primary })?.id ?? displays[0].id
            }
            connectionError = nil
        } catch {
            connectionError = error.localizedDescription
        }
    }

    func refreshVault() async {
        struct VaultListResponse: Decodable {
            var items: [VaultItem]?
        }
        do {
            let resp: VaultListResponse = try await requestJSON(method: "GET", path: "/api/vault/items")
            vaultItems = resp.items ?? []
        } catch {
            connectionError = error.localizedDescription
        }
    }

    func createVaultItem(_ request: VaultCreateRequest) async throws -> VaultItem {
        let created: VaultItem = try await requestJSON(method: "POST", path: "/api/vault/items", body: request)
        await refreshVault()
        return created
    }

    func deleteVaultItem(id: String) async throws {
        struct DeleteResp: Decodable { var ok: Bool? }
        let escaped = id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id
        let _: DeleteResp = try await requestJSON(method: "DELETE", path: "/api/vault/items/\(escaped)")
        vaultItems.removeAll { $0.id == id }
    }

    func fetchTOTP(id: String) async throws -> TOTPCodeResponse {
        let escaped = id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id
        return try await requestJSON(method: "GET", path: "/api/vault/items/\(escaped)/totp")
    }

    // MARK: - Zero-Clipboard Autofill API

    func probeFocus() async throws -> AutofillProbeResponse {
        try await requestJSON(method: "POST", path: "/api/autofill/probe")
    }

    func matchAutofill(focus: FocusContext? = nil) async throws -> AutofillMatchResponse {
        struct MatchRequest: Encodable {
            var focus: FocusContext?
        }
        if let focus {
            return try await requestJSON(method: "POST", path: "/api/autofill/match", body: MatchRequest(focus: focus))
        } else {
            return try await requestJSON(method: "POST", path: "/api/autofill/match")
        }
    }

    func issueChallenge(
        itemId: String,
        mode: String,
        focus: FocusContext,
        targetNodeId: String? = nil
    ) async throws -> FillChallenge {
        struct ChallengeRequest: Encodable {
            var itemId: String
            var mode: String
            var focus: FocusContext
            var targetNodeId: String?
        }
        struct ChallengeWrapper: Decodable {
            var challenge: FillChallenge
        }
        let body = ChallengeRequest(
            itemId: itemId,
            mode: mode,
            focus: focus,
            targetNodeId: targetNodeId ?? (focus.targetNodeId.isEmpty ? hostInfo?.nodeId : focus.targetNodeId)
        )
        let wrapper: ChallengeWrapper = try await requestJSON(method: "POST", path: "/api/autofill/challenge", body: body)
        return wrapper.challenge
    }

    func executeFill(
        challenge: FillChallenge,
        confirmedBy: String = "apple-user",
        submit: Bool = false
    ) async throws -> FillExecuteResult {
        struct ExecuteRequest: Encodable {
            var challengeId: String
            var nonce: String
            var itemId: String
            var targetNodeId: String
            var mode: String
            var confirmedBy: String
            var submit: Bool
            var submitAfterFill: Bool
        }
        struct ExecuteWrapper: Decodable {
            var result: FillExecuteResult
        }
        let body = ExecuteRequest(
            challengeId: challenge.challengeId,
            nonce: challenge.nonce,
            itemId: challenge.itemId,
            targetNodeId: challenge.targetNodeId.isEmpty ? (hostInfo?.nodeId ?? "") : challenge.targetNodeId,
            mode: challenge.mode,
            confirmedBy: confirmedBy,
            submit: submit,
            submitAfterFill: submit
        )
        let wrapper: ExecuteWrapper = try await requestJSON(method: "POST", path: "/api/autofill/execute", body: body)
        await refreshAudit()
        return wrapper.result
    }

    func refreshAudit() async {
        struct AuditListResponse: Decodable {
            var events: [AuditEvent]?
        }
        do {
            let resp: AuditListResponse = try await requestJSON(method: "GET", path: "/api/autofill/audit")
            auditEvents = resp.events ?? []
        } catch {
            connectionError = error.localizedDescription
        }
    }

    // MARK: - Mesh QR Pairing API

    func createMeshInvite() async throws -> MeshInvite {
        struct InviteWrapper: Decodable {
            var invite: MeshInvite
        }
        let wrapper: InviteWrapper = try await requestJSON(method: "POST", path: "/api/mesh/invites")
        activeInvite = wrapper.invite
        return wrapper.invite
    }

    func joinViaPairingURI(_ uri: String) async throws -> MeshJoinBootstrap {
        guard let parsed = ParsedPairingURI.parse(uri) else {
            throw RemoteClientError.invalidURL(uri)
        }

        let targetBase = Self.normalizeBaseURL(parsed.hostUrl)
        guard let joinURL = URL(string: targetBase + "/api/mesh/join") else {
            throw RemoteClientError.invalidURL(parsed.hostUrl)
        }

        struct JoinRequest: Encodable {
            var inviteId: String
            var token: String
            var deviceName: String
            var os: String
            var arch: String
            var peerId: String
        }
        struct BootstrapWrapper: Decodable {
            var bootstrap: MeshJoinBootstrap
        }

        let payload = JoinRequest(
            inviteId: parsed.inviteId,
            token: parsed.token,
            deviceName: Self.localDeviceName(),
            os: Self.localOSName(),
            arch: Self.localArchName(),
            peerId: Self.localPeerID()
        )

        var req = URLRequest(url: joinURL)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        req.httpBody = try JSONEncoder().encode(payload)

        let wrapper: BootstrapWrapper = try await executeRequest(req)
        let bootstrap = wrapper.bootstrap

        let resolvedHost = Self.normalizeBaseURL(bootstrap.hostUrl.isEmpty ? parsed.hostUrl : bootstrap.hostUrl)
        hostURLString = resolvedHost
        UserDefaults.standard.set(resolvedHost, forKey: Self.hostURLDefaultsKey)
        if !bootstrap.sessionToken.isEmpty {
            UserDefaults.standard.set(bootstrap.sessionToken, forKey: Self.meshSessionTokenDefaultsKey)
        }
        if !bootstrap.peers.isEmpty {
            pairedPeers = bootstrap.peers
        }

        let inviterLabel = !bootstrap.inviterName.isEmpty
            ? bootstrap.inviterName
            : (!parsed.hostname.isEmpty ? parsed.hostname : resolvedHost)
        pairingStatusMessage = "Paired with \(inviterLabel)"

        connect()
        await refreshInfo()
        await refreshVault()
        await refreshMeshPeers()
        return bootstrap
    }

    func refreshMeshPeers() async {
        struct PeersListResponse: Decodable {
            var peers: [MeshPeer]?
        }
        do {
            let resp: PeersListResponse = try await requestJSON(method: "GET", path: "/api/mesh/peers")
            pairedPeers = resp.peers ?? []
        } catch {
            // Keep existing peers list without clobbering primary desktop connection error.
        }
    }

    func revokeMeshPeer(id: String) async throws {
        struct RevokeResponse: Decodable {
            var ok: Bool?
        }
        let escaped = id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id
        let _: RevokeResponse = try await requestJSON(method: "DELETE", path: "/api/mesh/peers/\(escaped)")
        pairedPeers.removeAll { $0.id == id }
    }

    private static func localPeerID() -> String {
        if let existing = UserDefaults.standard.string(forKey: localPeerIDDefaultsKey), !existing.isEmpty {
            return existing
        }
        let generated = "peer-\(UUID().uuidString.prefix(12).lowercased())"
        UserDefaults.standard.set(generated, forKey: localPeerIDDefaultsKey)
        return generated
    }

    private static func localDeviceName() -> String {
        #if os(iOS)
        return UIDevice.current.name
        #else
        return Host.current().localizedName ?? ProcessInfo.processInfo.hostName
        #endif
    }

    private static func localOSName() -> String {
        #if os(iOS)
        return UIDevice.current.userInterfaceIdiom == .pad ? "ipados" : "ios"
        #else
        return "macos"
        #endif
    }

    private static func localArchName() -> String {
        #if arch(arm64)
        return "arm64"
        #elseif arch(x86_64)
        return "x86_64"
        #else
        return "unknown"
        #endif
    }

    // MARK: - HID WebSocket Input

    func sendMouseMove(nx: Double, ny: Double) {
        let cx = Self.clampUnit(nx)
        let cy = Self.clampUnit(ny)
        sendHIDPayload([
            "type": "mouse_move",
            "nx": cx,
            "ny": cy,
            "x": cx,
            "y": cy
        ])
    }

    func sendMouseDown(button: String = "left", nx: Double, ny: Double) {
        let cx = Self.clampUnit(nx)
        let cy = Self.clampUnit(ny)
        sendHIDPayload([
            "type": "mouse_down",
            "button": button,
            "nx": cx,
            "ny": cy,
            "x": cx,
            "y": cy
        ])
    }

    func sendMouseUp(button: String = "left", nx: Double, ny: Double) {
        let cx = Self.clampUnit(nx)
        let cy = Self.clampUnit(ny)
        sendHIDPayload([
            "type": "mouse_up",
            "button": button,
            "nx": cx,
            "ny": cy,
            "x": cx,
            "y": cy
        ])
    }

    func sendClick(button: String = "left", nx: Double, ny: Double, clickCount: Int = 1) {
        let cx = Self.clampUnit(nx)
        let cy = Self.clampUnit(ny)
        sendHIDPayload([
            "type": "click",
            "button": button,
            "clickCount": max(1, clickCount),
            "nx": cx,
            "ny": cy,
            "x": cx,
            "y": cy
        ])
    }

    func sendWheel(dx: Double, dy: Double) {
        sendHIDPayload([
            "type": "mouse_wheel",
            "dx": dx,
            "dy": dy,
            "deltaX": dx,
            "deltaY": dy
        ])
    }

    func sendKey(key: String, modifiers: [String] = []) {
        let lowered = Set(modifiers.map { $0.lowercased() })
        sendHIDPayload([
            "type": "key",
            "key": key,
            "modifiers": modifiers,
            "shift": lowered.contains("shift"),
            "ctrl": lowered.contains("ctrl") || lowered.contains("control"),
            "alt": lowered.contains("alt") || lowered.contains("option"),
            "meta": lowered.contains("meta") || lowered.contains("cmd") || lowered.contains("command")
        ])
    }

    func sendTypeText(_ text: String) {
        guard !text.isEmpty else { return }
        sendHIDPayload([
            "type": "type_text",
            "text": text
        ])
    }

    private func sendHIDPayload(_ dict: [String: Any]) {
        guard let ws = webSocketTask,
              let data = try? JSONSerialization.data(withJSONObject: dict),
              let text = String(data: data, encoding: .utf8) else {
            return
        }
        ws.send(.string(text)) { _ in }
    }

    // MARK: - HTTP Helpers

    private func requestJSON<Response: Decodable>(
        method: String,
        path: String
    ) async throws -> Response {
        guard let url = makeHTTPURL(path: path) else {
            throw RemoteClientError.invalidURL(hostURLString)
        }
        var req = URLRequest(url: url)
        req.httpMethod = method
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        return try await executeRequest(req)
    }

    private func requestJSON<Body: Encodable, Response: Decodable>(
        method: String,
        path: String,
        body: Body
    ) async throws -> Response {
        guard let url = makeHTTPURL(path: path) else {
            throw RemoteClientError.invalidURL(hostURLString)
        }
        var req = URLRequest(url: url)
        req.httpMethod = method
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        req.httpBody = try JSONEncoder().encode(body)
        return try await executeRequest(req)
    }

    private func executeRequest<Response: Decodable>(_ req: URLRequest) async throws -> Response {
        let (data, response) = try await session.data(for: req)
        guard let http = response as? HTTPURLResponse else {
            throw RemoteClientError.invalidResponse
        }
        guard (200..<300).contains(http.statusCode) else {
            let msg = Self.extractErrorMessage(from: data)
            throw RemoteClientError.serverError(statusCode: http.statusCode, message: msg)
        }
        return try JSONDecoder().decode(Response.self, from: data)
    }

    private static func extractErrorMessage(from data: Data) -> String {
        if let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
           let err = obj["error"] as? String, !err.isEmpty {
            return err
        }
        return String(data: data, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
    }

    // MARK: - URL Construction

    private static func normalizeBaseURL(_ raw: String) -> String {
        var trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty {
            return defaultHostURL
        }
        if !trimmed.contains("://") {
            trimmed = "http://\(trimmed)"
        }
        while trimmed.hasSuffix("/") {
            trimmed.removeLast()
        }
        return trimmed
    }

    private func makeHTTPURL(path: String, queryItems: [URLQueryItem] = []) -> URL? {
        let base = Self.normalizeBaseURL(hostURLString)
        guard var components = URLComponents(string: base + path) else {
            return nil
        }
        if !queryItems.isEmpty {
            components.queryItems = queryItems
        }
        return components.url
    }

    private func makeWebSocketURL() -> URL? {
        let base = Self.normalizeBaseURL(hostURLString)
        guard var components = URLComponents(string: base + "/ws/desktop") else {
            return nil
        }
        if components.scheme == "https" {
            components.scheme = "wss"
        } else {
            components.scheme = "ws"
        }
        let clampedFPS = max(1, min(targetFPS, 30))
        components.queryItems = [
            URLQueryItem(name: "display", value: selectedDisplayID),
            URLQueryItem(name: "fps", value: String(clampedFPS))
        ]
        return components.url
    }

    private static func clampUnit(_ value: Double) -> Double {
        guard value.isFinite else { return 0.0 }
        return min(1.0, max(0.0, value))
    }
}
