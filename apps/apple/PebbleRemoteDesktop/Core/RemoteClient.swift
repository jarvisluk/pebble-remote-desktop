import Combine
import CoreGraphics
import Foundation
import PebbleDesktopKit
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

enum RemoteConnectionState: Equatable, Sendable {
    case disconnected
    case connecting
    case connected
}

/// Pure-Swift client for `pebble-remote-desktop` backed by `PebbleDesktopKit` V2 hardware streaming.
@MainActor
final class RemoteClient: ObservableObject {
    private static let hostURLDefaultsKey = "pebble.remoteDesktop.hostURL"
    private static let meshSessionTokenDefaultsKey = "pebble.remoteDesktop.meshSessionToken"
    private static let localPeerIDDefaultsKey = "pebble.remoteDesktop.localPeerID"
    private static let cachedMeshPeersDefaultsKey = "pebble.remoteDesktop.cachedMeshPeers"

    private static var defaultHostURL: String {
        #if os(iOS)
        return "http://192.168.31.86:7890"
        #else
        return "http://127.0.0.1:7890"
        #endif
    }

    /// High-performance hardware-decoded V2 remote desktop session (HEVC/H.264 + Control WS).
    let desktopSession = PebbleDesktopSession()

    /// Bonjour / mDNS LAN discovery browser (`_pebble._tcp` + `_pebble-remote._tcp`).
    let lanBrowser = LANDiscoveryBrowser()

    @Published var hostURLString: String
    @Published var activeDesktopTarget: String? = nil
    @Published var activeComputerName: String? = nil
    @Published var hostInfo: HostInfo?
    @Published var displays: [DisplayInfo] = []
    @Published var selectedDisplayID: String = "main"
    @Published var targetFPS: Int = 60
    @Published var isConnected: Bool = false
    @Published var connectionState: RemoteConnectionState = .disconnected
    @Published var connectionError: String?
    @Published var currentFPS: Double = 0
    @Published var vaultItems: [VaultItem] = []
    @Published var auditEvents: [AuditEvent] = []
    @Published var activeInvite: MeshInvite?
    @Published var pairedPeers: [MeshPeer] = []
    @Published var meshPeers: [MeshPeer] = []
    @Published var peerThumbnails: [String: Data] = [:]
    @Published var reachableHostURLs: Set<String> = []
    @Published var pairingStatusMessage: String?

    private let session: URLSession
    private var shouldStayConnected: Bool = false
    private var cancellables: Set<AnyCancellable> = []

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

        if let data = UserDefaults.standard.data(forKey: Self.cachedMeshPeersDefaultsKey),
           let cached = try? JSONDecoder().decode([MeshPeer].self, from: data) {
            self.meshPeers = Self.deduplicatedComputerPeers(cached)
        }

        bindDesktopSession()
    }

    private func bindDesktopSession() {
        desktopSession.$isConnected
            .receive(on: DispatchQueue.main)
            .sink { [weak self] connected in
                guard let self else { return }
                let wasConnected = self.isConnected
                self.isConnected = connected
                if connected {
                    self.connectionState = .connected
                    self.connectionError = nil
                    if !wasConnected {
                        Task { [weak self] in
                            await self?.refreshVault()
                            await self?.refreshMeshPeers()
                        }
                    }
                } else {
                    self.connectionState = self.shouldStayConnected ? .connecting : .disconnected
                }
            }
            .store(in: &cancellables)

        desktopSession.$fps
            .receive(on: DispatchQueue.main)
            .sink { [weak self] fps in
                self?.currentFPS = fps
            }
            .store(in: &cancellables)

        desktopSession.$errorMessage
            .receive(on: DispatchQueue.main)
            .sink { [weak self] err in
                if let err, !err.isEmpty {
                    self?.connectionError = err
                }
            }
            .store(in: &cancellables)
    }

    // MARK: - Parallel Non-Blocking Connection Lifecycle

    func setHostURL(_ raw: String) {
        let normalized = Self.normalizeBaseURL(raw)
        hostURLString = normalized
        activeDesktopTarget = nil
        activeComputerName = nil
        UserDefaults.standard.set(normalized, forKey: Self.hostURLDefaultsKey)
        if shouldStayConnected {
            connect()
        }
    }

    func selectDesktopTarget(target: String?, name: String? = nil, os: String? = nil) {
        let trimmed = target?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if trimmed.isEmpty || trimmed.lowercased() == "local" {
            activeDesktopTarget = nil
        } else {
            activeDesktopTarget = trimmed
        }

        if let name {
            let cleanName = name.trimmingCharacters(in: .whitespacesAndNewlines)
            if !cleanName.isEmpty {
                activeComputerName = cleanName
            }
        } else if activeDesktopTarget == nil {
            activeComputerName = hostInfo?.hostname
        }

        if let os {
            let cleanOS = os.trimmingCharacters(in: .whitespacesAndNewlines)
            if !cleanOS.isEmpty {
                desktopSession.remotePlatform = cleanOS
            }
        } else if activeDesktopTarget == nil, let localOS = hostInfo?.os, !localOS.isEmpty {
            desktopSession.remotePlatform = localOS
        }

        connect()
    }

    func connectToMeshPeer(_ peer: MeshPeer) {
        let rawTarget = peer.desktopTarget?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let target: String? = (peer.isSelf == true || rawTarget.isEmpty) ? nil : rawTarget
        selectDesktopTarget(target: target, name: peer.cleanDisplayName, os: peer.os)
    }

    /// Immediately opens V2 Video WS (`/ws/desktop/v2`) + Control WS (`/ws/desktop/control`) in parallel
    /// without blocking on `GET /api/info`, while refreshing host info, vault, and mesh peers concurrently.
    func connect() {
        shouldStayConnected = true
        connectionError = nil
        connectionState = isConnected ? .connected : .connecting

        let normalized = Self.normalizeBaseURL(hostURLString)
        guard let baseURL = URL(string: normalized) else {
            connectionError = RemoteClientError.invalidURL(hostURLString).localizedDescription
            isConnected = false
            connectionState = .disconnected
            return
        }

        let token = UserDefaults.standard.string(forKey: Self.meshSessionTokenDefaultsKey)
        let effectiveTarget: String? = {
            let trimmed = activeDesktopTarget?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if trimmed.isEmpty || trimmed.lowercased() == "local" {
                return nil
            }
            return trimmed
        }()
        let config = PebbleDesktopConnectionConfig(
            hostURL: baseURL,
            token: token,
            target: effectiveTarget,
            preset: desktopSession.preset,
            viewOnly: desktopSession.viewOnly,
            videoPath: "/ws/desktop/v2",
            controlPath: "/ws/desktop/control",
            audioPath: "/ws/desktop/audio",
            stillSnapshotPath: "/api/desktop/frame"
        )
        desktopSession.connect(config: config)

        // Run REST metadata syncs concurrently so they never delay the first video frame.
        Task { [weak self] in await self?.refreshInfo() }
        Task { [weak self] in await self?.refreshVault() }
        Task { [weak self] in await self?.refreshMeshPeers() }
    }

    func disconnect() {
        shouldStayConnected = false
        desktopSession.disconnect()
        isConnected = false
        connectionState = .disconnected
        currentFPS = 0
    }

    // MARK: - Host Info & Vault API

    func refreshInfo() async {
        do {
            let info: HostInfo = try await requestJSON(method: "GET", path: "/api/info")
            hostInfo = info
            displays = info.displays
            let isRemoteMeshTarget: Bool = {
                let trimmed = activeDesktopTarget?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                return !trimmed.isEmpty && trimmed.lowercased() != "local"
            }()
            if !isRemoteMeshTarget && !info.os.isEmpty {
                desktopSession.remotePlatform = info.os
            }
            if !displays.isEmpty && !displays.contains(where: { $0.id == selectedDisplayID }) {
                selectedDisplayID = displays.first(where: { $0.primary })?.id ?? displays[0].id
            }
            if isConnected {
                connectionError = nil
            }
            Task { [weak self] in
                await self?.refreshMeshThumbnails()
            }
        } catch {
            if !isConnected {
                connectionError = error.localizedDescription
            }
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
            if !isConnected {
                connectionError = error.localizedDescription
            }
        }
    }

    func refreshVaultItems() async {
        await refreshVault()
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

    func revealVaultItem(id: String) async throws -> VaultRevealedItem {
        struct EmptyBody: Encodable {}
        let escaped = id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id
        return try await requestJSON(method: "POST", path: "/api/vault/items/\(escaped)/reveal", body: EmptyBody())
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
            // Keep existing audit events without clobbering stream state.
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
        activeDesktopTarget = nil
        activeComputerName = nil
        UserDefaults.standard.set(resolvedHost, forKey: Self.hostURLDefaultsKey)
        if !bootstrap.sessionToken.isEmpty {
            UserDefaults.standard.set(bootstrap.sessionToken, forKey: Self.meshSessionTokenDefaultsKey)
        }
        if !bootstrap.peers.isEmpty {
            applyPairedPeers(bootstrap.peers)
        }

        let inviterLabel = !bootstrap.inviterName.isEmpty
            ? bootstrap.inviterName
            : (!parsed.hostname.isEmpty ? parsed.hostname : resolvedHost)
        pairingStatusMessage = "Paired with \(inviterLabel)"

        connect()
        Task { [weak self] in
            await self?.refreshVault()
            await self?.refreshMeshPeers()
        }
        return bootstrap
    }

    func refreshMeshPeers() async {
        struct PeersListResponse: Decodable {
            var peers: [MeshPeer]?
        }
        do {
            let resp: PeersListResponse = try await requestJSON(method: "GET", path: "/api/mesh/peers")
            applyPairedPeers(resp.peers ?? [])
            Task { [weak self] in
                await self?.probeMeshComputerReachability()
                await self?.refreshMeshThumbnails()
            }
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
        let remaining = pairedPeers.filter { $0.id != id }
        applyPairedPeers(remaining)
    }

    /// Fetches a live 16:9 screen thumbnail for a single Mesh target (`local` or `peer.desktopTarget`)
    /// via `GET /api/desktop/frame?target=<desktopTarget>&quality=65`.
    func fetchPeerThumbnail(peerID: String, desktopTarget: String, quality: Int = 65) async -> Data? {
        let target = desktopTarget.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !target.isEmpty,
              let url = makeHTTPURL(
                  path: "/api/desktop/frame",
                  queryItems: [
                      URLQueryItem(name: "target", value: target),
                      URLQueryItem(name: "quality", value: "\(quality)")
                  ]
              ) else {
            return nil
        }

        var req = URLRequest(url: url)
        req.httpMethod = "GET"
        req.timeoutInterval = 8
        req.setValue("image/jpeg, image/png, */*", forHTTPHeaderField: "Accept")
        applyAuthHeader(to: &req)

        do {
            let (data, response) = try await session.data(for: req)
            guard let http = response as? HTTPURLResponse,
                  (200..<300).contains(http.statusCode),
                  !data.isEmpty else {
                return nil
            }
            return data
        } catch {
            return nil
        }
    }

    /// Concurrently fetches live 16:9 screen thumbnails for all online Mesh computers (self + remote peers)
    /// and stores them in `peerThumbnails` keyed by peer ID.
    func refreshMeshThumbnails(quality: Int = 65) async {
        var targets: [(peerID: String, desktopTarget: String)] = []
        var seenPeerIDs = Set<String>()

        let selfPeer = meshPeers.first { $0.isSelf == true }
        let localID = (selfPeer?.id.isEmpty == false) ? selfPeer!.id : "local"
        if hostInfo != nil || isConnected || (selfPeer?.online ?? false) {
            targets.append((peerID: localID, desktopTarget: "local"))
            seenPeerIDs.insert(localID)
        }

        for peer in meshPeers {
            guard peer.isSelf != true else { continue }
            guard !seenPeerIDs.contains(peer.id) else { continue }

            let isReachableByURL: Bool = {
                guard let raw = peer.hostUrl?.trimmingCharacters(in: .whitespacesAndNewlines), !raw.isEmpty else {
                    return false
                }
                return reachableHostURLs.contains(Self.normalizeBaseURL(raw).lowercased())
            }()
            guard (peer.online ?? false) || isReachableByURL else { continue }

            let rawTarget = peer.desktopTarget?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            guard !rawTarget.isEmpty else { continue }

            targets.append((peerID: peer.id, desktopTarget: rawTarget))
            seenPeerIDs.insert(peer.id)
        }

        guard !targets.isEmpty else { return }

        await withTaskGroup(of: (String, Data?).self) { group in
            for item in targets {
                group.addTask { [weak self] in
                    let data = await self?.fetchPeerThumbnail(
                        peerID: item.peerID,
                        desktopTarget: item.desktopTarget,
                        quality: quality
                    )
                    return (item.peerID, data)
                }
            }
            for await (peerID, data) in group {
                if let data {
                    peerThumbnails[peerID] = data
                    if peerID == localID {
                        peerThumbnails["local"] = data
                    }
                }
            }
        }
    }

    /// Probes whether a remote Pebble Remote Desktop HTTP daemon (e.g. `:7890`) is reachable.
    func probeRemoteDesktopHost(urlString: String, timeout: TimeInterval = 3.0) async -> Bool {
        let normalized = Self.normalizeBaseURL(urlString)
        guard let url = URL(string: normalized + "/api/info") else {
            return false
        }
        var req = URLRequest(url: url)
        req.httpMethod = "GET"
        req.timeoutInterval = timeout
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        applyAuthHeader(to: &req)

        do {
            let (_, response) = try await session.data(for: req)
            let ok = (response as? HTTPURLResponse).map { (200..<300).contains($0.statusCode) } ?? false
            let key = normalized.lowercased()
            if ok {
                reachableHostURLs.insert(key)
            } else {
                reachableHostURLs.remove(key)
            }
            return ok
        } catch {
            reachableHostURLs.remove(normalized.lowercased())
            return false
        }
    }

    /// Concurrently probes non-self Pebble Mesh computers so reachable ones can display live screen previews.
    func probeMeshComputerReachability() async {
        let currentKey = Self.normalizeBaseURL(hostURLString).lowercased()
        let urlsToProbe: [String] = meshPeers.compactMap { peer in
            guard peer.isSelf != true,
                  let raw = peer.hostUrl?.trimmingCharacters(in: .whitespacesAndNewlines),
                  !raw.isEmpty else {
                return nil
            }
            let normalized = Self.normalizeBaseURL(raw)
            return normalized.lowercased() == currentKey ? nil : normalized
        }

        guard !urlsToProbe.isEmpty else { return }

        await withTaskGroup(of: (String, Bool).self) { group in
            for urlString in urlsToProbe {
                group.addTask { [weak self] in
                    let reachable = await self?.probeRemoteDesktopHost(urlString: urlString, timeout: 2.5) ?? false
                    return (urlString.lowercased(), reachable)
                }
            }
            for await (key, reachable) in group {
                if reachable {
                    reachableHostURLs.insert(key)
                } else {
                    reachableHostURLs.remove(key)
                }
            }
        }
    }

    private func applyPairedPeers(_ peers: [MeshPeer]) {
        pairedPeers = peers
        let computers = Self.deduplicatedComputerPeers(peers)
        meshPeers = computers
        if let encoded = try? JSONEncoder().encode(computers) {
            UserDefaults.standard.set(encoded, forKey: Self.cachedMeshPeersDefaultsKey)
        }
    }

    private static func deduplicatedComputerPeers(_ peers: [MeshPeer]) -> [MeshPeer] {
        var seenIDs = Set<String>()
        var seenURLs = Set<String>()
        var result: [MeshPeer] = []

        for peer in peers where peer.isComputerHost {
            let idKey = peer.id.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            let peerIDKey = peer.peerId.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            let urlKey: String? = {
                guard let raw = peer.hostUrl?.trimmingCharacters(in: .whitespacesAndNewlines), !raw.isEmpty else {
                    return nil
                }
                return Self.normalizeBaseURL(raw).lowercased()
            }()

            if (!idKey.isEmpty && seenIDs.contains(idKey))
                || (!peerIDKey.isEmpty && seenIDs.contains(peerIDKey))
                || (urlKey != nil && seenURLs.contains(urlKey!)) {
                continue
            }

            if !idKey.isEmpty { seenIDs.insert(idKey) }
            if !peerIDKey.isEmpty { seenIDs.insert(peerIDKey) }
            if let urlKey { seenURLs.insert(urlKey) }
            result.append(peer)
        }

        return result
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

    // MARK: - HID Convenience Forwarding (to PebbleDesktopSession Control WS)

    func sendKey(key: String, modifiers: [String] = []) {
        let mapped = modifiers.map { mod -> String in
            switch mod.lowercased() {
            case "meta", "cmd", "command": return "Meta"
            case "ctrl", "control": return "Control"
            case "alt", "option": return "Alt"
            case "shift": return "Shift"
            default: return mod
            }
        }
        desktopSession.sendKey(key: key, modifiers: mapped)
    }

    func sendTypeText(_ text: String) {
        desktopSession.sendTypeText(text)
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
        applyAuthHeader(to: &req)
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
        applyAuthHeader(to: &req)
        req.httpBody = try JSONEncoder().encode(body)
        return try await executeRequest(req)
    }

    private func applyAuthHeader(to req: inout URLRequest) {
        if let token = UserDefaults.standard.string(forKey: Self.meshSessionTokenDefaultsKey),
           !token.isEmpty {
            req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        }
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

    static func normalizeBaseURL(_ raw: String) -> String {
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
}
