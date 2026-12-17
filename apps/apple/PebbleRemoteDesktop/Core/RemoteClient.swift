import AVFoundation
import Combine
import CoreGraphics
import Foundation
import PebbleDesktopKit
import UIKit

enum RemoteClientError: LocalizedError {
    case invalidURL(String)
    case serverError(statusCode: Int, message: String)
    case invalidResponse
    case noHostConfigured

    var errorDescription: String? {
        switch self {
        case .invalidURL(let raw):
            return "Invalid host URL: \(raw)"
        case .serverError(let code, let message):
            return message.isEmpty ? "Server returned HTTP \(code)" : message
        case .invalidResponse:
            return "Invalid server response"
        case .noHostConfigured:
            return "No host configured yet"
        }
    }
}

enum RemoteConnectionState: Equatable, Sendable {
    case disconnected
    case connecting
    case connected
}

/// Pure-Swift iOS/iPadOS client for `pebble-remote-desktop` backed by `PebbleDesktopKit` V2 hardware streaming.
@MainActor
final class RemoteClient: ObservableObject {
    private static let hostURLDefaultsKey = "pebble.remoteDesktop.hostURL"
    private static let savedHostsDefaultsKey = "pebble.remoteDesktop.savedHosts"
    private static let localPeerIDDefaultsKey = "pebble.remoteDesktop.localPeerID"
    private static let cachedMeshPeersDefaultsKey = "pebble.remoteDesktop.cachedMeshPeers"
    private static let remoteSettingsDefaultsKey = "pebble.remoteDesktop.remoteSettings"
    private static let appearanceDefaultsKey = "pebble.remoteDesktop.appearance"
    private static let pointerModeDefaultsKey = "pebble.remoteDesktop.pointerMode"
    private static let trackpadSensitivityDefaultsKey = "pebble.remoteDesktop.trackpadSensitivity"
    private static let keyRemapModeDefaultsKey = "pebble.remoteDesktop.keyRemapMode"

    /// High-performance hardware-decoded V2 remote desktop session (HEVC/H.264 + Control WS).
    let desktopSession = PebbleDesktopSession()

    /// Bonjour / mDNS LAN discovery browser (`_pebble._tcp` + `_pebble-remote._tcp`).
    let lanBrowser = LANDiscoveryBrowser()

    @Published var hostURLString: String
    @Published var savedHosts: [SavedHost] = []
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

    // Settings, Diagnostics & Local iOS Preferences
    @Published var remoteSettings: RemoteSettings
    @Published var settingsSyncNotice: String? = nil
    @Published var hostDiagnostics: HostDiagnostics? = nil
    @Published var diagnosticsUnsupported: Bool = false
    @Published var appAppearance: AppAppearance {
        didSet {
            UserDefaults.standard.set(appAppearance.rawValue, forKey: Self.appearanceDefaultsKey)
        }
    }
    @Published var defaultPointerMode: DesktopPointerMode {
        didSet {
            UserDefaults.standard.set(defaultPointerMode.rawValue, forKey: Self.pointerModeDefaultsKey)
            desktopSession.pointerMode = defaultPointerMode
            desktopSession.virtualCursor.isVisible = (defaultPointerMode == .trackpad)
        }
    }
    @Published var trackpadSensitivity: Double {
        didSet {
            UserDefaults.standard.set(trackpadSensitivity, forKey: Self.trackpadSensitivityDefaultsKey)
        }
    }
    @Published var defaultKeyRemapMode: DesktopKeyRemapMode {
        didSet {
            UserDefaults.standard.set(defaultKeyRemapMode.rawValue, forKey: Self.keyRemapModeDefaultsKey)
            desktopSession.keyRemapMode = defaultKeyRemapMode
        }
    }

    private let session: URLSession
    private let keychain = AuthKeychainStore.shared
    private var shouldStayConnected: Bool = false
    private var cancellables: Set<AnyCancellable> = []

    var hasConfiguredHost: Bool {
        !hostURLString.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    init() {
        let config = URLSessionConfiguration.default
        config.timeoutIntervalForRequest = 15
        config.timeoutIntervalForResource = 60
        config.waitsForConnectivity = false
        self.session = URLSession(configuration: config)

        // Ensure legacy UserDefaults sessionToken is migrated into Keychain and removed from plaintext.
        AuthKeychainStore.shared.migrateLegacyTokenIfNeeded()

        // Load saved hosts
        var loadedHosts: [SavedHost] = []
        if let data = UserDefaults.standard.data(forKey: Self.savedHostsDefaultsKey),
           let decoded = try? JSONDecoder().decode([SavedHost].self, from: data) {
            loadedHosts = decoded
        }

        let savedURL = UserDefaults.standard.string(forKey: Self.hostURLDefaultsKey)?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let normalizedInitial = savedURL.isEmpty ? "" : Self.normalizeBaseURL(savedURL)

        if !normalizedInitial.isEmpty && !loadedHosts.contains(where: { $0.url.lowercased() == normalizedInitial.lowercased() }) {
            let inferredName = URL(string: normalizedInitial)?.host ?? normalizedInitial
            loadedHosts.insert(SavedHost(name: inferredName, url: normalizedInitial), at: 0)
        }

        self.savedHosts = loadedHosts
        self.hostURLString = !normalizedInitial.isEmpty ? normalizedInitial : (loadedHosts.first?.url ?? "")

        // Load local cached RemoteSettings
        if let data = UserDefaults.standard.data(forKey: Self.remoteSettingsDefaultsKey),
           let decoded = try? JSONDecoder().decode(RemoteSettings.self, from: data) {
            self.remoteSettings = decoded
        } else {
            self.remoteSettings = RemoteSettings()
        }

        // Load local appearance & input preferences
        let rawAppearance = UserDefaults.standard.string(forKey: Self.appearanceDefaultsKey) ?? AppAppearance.system.rawValue
        self.appAppearance = AppAppearance(rawValue: rawAppearance) ?? .system

        let rawPointer = UserDefaults.standard.string(forKey: Self.pointerModeDefaultsKey) ?? DesktopPointerMode.directTouch.rawValue
        self.defaultPointerMode = DesktopPointerMode(rawValue: rawPointer) ?? .directTouch

        let savedSensitivity = UserDefaults.standard.double(forKey: Self.trackpadSensitivityDefaultsKey)
        self.trackpadSensitivity = savedSensitivity > 0 ? min(max(savedSensitivity, 0.5), 2.5) : 1.35

        let rawRemap = UserDefaults.standard.string(forKey: Self.keyRemapModeDefaultsKey) ?? DesktopKeyRemapMode.auto.rawValue
        self.defaultKeyRemapMode = DesktopKeyRemapMode(rawValue: rawRemap) ?? .auto

        if let data = UserDefaults.standard.data(forKey: Self.cachedMeshPeersDefaultsKey),
           let cached = try? JSONDecoder().decode([MeshPeer].self, from: data) {
            self.meshPeers = Self.deduplicatedComputerPeers(cached)
        }

        applyLocalPreferencesToSession()
        bindDesktopSession()
    }

    private func applyLocalPreferencesToSession() {
        desktopSession.pointerMode = defaultPointerMode
        desktopSession.virtualCursor.isVisible = (defaultPointerMode == .trackpad)
        desktopSession.keyRemapMode = defaultKeyRemapMode
        desktopSession.preset = Self.desktopPreset(from: remoteSettings.defaultPreset)
        targetFPS = remoteSettings.defaultFps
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
                        if self.remoteSettings.audioEnabled && !self.desktopSession.audioEnabled {
                            self.setRemoteAudioEnabled(true)
                        }
                        if self.remoteSettings.curtainEnabled && !self.desktopSession.curtainEnabled {
                            self.desktopSession.setCurtainEnabled(true)
                        }
                        Task { [weak self] in
                            await self?.refreshVault()
                            await self?.refreshMeshPeers()
                            await self?.refreshSettings()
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

    // MARK: - Multi-Host Management

    func setHostURL(_ raw: String, displayName: String? = nil) {
        let normalized = Self.normalizeBaseURL(raw)
        guard !normalized.isEmpty else { return }

        hostURLString = normalized
        activeDesktopTarget = nil
        activeComputerName = nil
        hostInfo = nil
        hostDiagnostics = nil
        settingsSyncNotice = nil
        UserDefaults.standard.set(normalized, forKey: Self.hostURLDefaultsKey)

        upsertSavedHost(url: normalized, name: displayName)

        if shouldStayConnected {
            connect()
        }
    }

    func upsertSavedHost(url: String, name: String? = nil) {
        let normalized = Self.normalizeBaseURL(url)
        guard !normalized.isEmpty else { return }
        let key = normalized.lowercased()
        let fallbackName = URL(string: normalized)?.host ?? normalized
        let cleanName = name?.trimmingCharacters(in: .whitespacesAndNewlines)

        if let idx = savedHosts.firstIndex(where: { $0.url.lowercased() == key }) {
            if let cleanName, !cleanName.isEmpty {
                savedHosts[idx].name = cleanName
            }
            savedHosts[idx].lastConnectedAt = Date()
        } else {
            let entry = SavedHost(
                name: (cleanName?.isEmpty == false) ? cleanName! : fallbackName,
                url: normalized,
                lastConnectedAt: Date()
            )
            savedHosts.insert(entry, at: 0)
        }
        persistSavedHosts()
    }

    func selectSavedHost(_ host: SavedHost) {
        setHostURL(host.url, displayName: host.name)
        Task {
            await refreshInfo()
            await refreshMeshPeers()
            await refreshSettings()
        }
    }

    func removeSavedHost(_ host: SavedHost) {
        let key = host.url.lowercased()
        savedHosts.removeAll { $0.id == host.id || $0.url.lowercased() == key }
        persistSavedHosts()
        keychain.deleteSessionToken(for: host.url)

        if hostURLString.lowercased() == key {
            disconnect()
            hostInfo = nil
            hostDiagnostics = nil
            pairedPeers = []
            meshPeers = []
            vaultItems = []
            if let next = savedHosts.first {
                hostURLString = next.url
                UserDefaults.standard.set(next.url, forKey: Self.hostURLDefaultsKey)
                Task {
                    await refreshInfo()
                    await refreshMeshPeers()
                }
            } else {
                hostURLString = ""
                UserDefaults.standard.removeObject(forKey: Self.hostURLDefaultsKey)
            }
        }
    }

    private func persistSavedHosts() {
        if let data = try? JSONEncoder().encode(savedHosts) {
            UserDefaults.standard.set(data, forKey: Self.savedHostsDefaultsKey)
        }
    }

    // MARK: - Parallel Non-Blocking Connection Lifecycle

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
    /// without blocking on `GET /api/info`, while refreshing host info, vault, settings, and mesh peers concurrently.
    func connect() {
        let normalized = Self.normalizeBaseURL(hostURLString)
        guard !normalized.isEmpty, let baseURL = URL(string: normalized) else {
            connectionError = RemoteClientError.noHostConfigured.localizedDescription
            isConnected = false
            connectionState = .disconnected
            return
        }

        shouldStayConnected = true
        connectionError = nil
        connectionState = isConnected ? .connected : .connecting

        let token = keychain.sessionToken(for: normalized)
        let effectiveTarget: String? = {
            let trimmed = activeDesktopTarget?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if trimmed.isEmpty || trimmed.lowercased() == "local" {
                return nil
            }
            return trimmed
        }()

        desktopSession.pointerMode = defaultPointerMode
        desktopSession.virtualCursor.isVisible = (defaultPointerMode == .trackpad)
        desktopSession.keyRemapMode = defaultKeyRemapMode

        let config = PebbleDesktopConnectionConfig(
            hostURL: baseURL,
            token: token,
            target: effectiveTarget,
            preset: Self.desktopPreset(from: remoteSettings.defaultPreset),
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
        Task { [weak self] in await self?.refreshSettings() }
    }

    func disconnect() {
        shouldStayConnected = false
        setRemoteAudioEnabled(false)
        desktopSession.disconnect()
        isConnected = false
        connectionState = .disconnected
        currentFPS = 0
    }

    /// Configures `AVAudioSession` for playback before toggling remote desktop audio on iOS/iPadOS.
    func setRemoteAudioEnabled(_ enabled: Bool) {
        if enabled {
            do {
                let audioSession = AVAudioSession.sharedInstance()
                try audioSession.setCategory(.playback, mode: .default, options: [.mixWithOthers])
                try audioSession.setActive(true)
            } catch {
                // Continue even if AVAudioSession throws on simulator.
            }
        }
        desktopSession.setAudioEnabled(enabled)
    }

    // MARK: - Settings & Diagnostics API (with Graceful 404 Degradation)

    func refreshSettings() async {
        guard hasConfiguredHost else { return }
        do {
            let fetched: RemoteSettings = try await requestJSON(method: "GET", path: "/api/settings")
            remoteSettings = fetched
            settingsSyncNotice = nil
            persistLocalSettings(fetched)
            applyLocalPreferencesToSession()
        } catch RemoteClientError.serverError(let code, _) where code == 404 || code == 405 || code == 501 {
            settingsSyncNotice = "宿主机版本较旧，仅保存本地偏好"
        } catch {
            // Keep locally cached preferences silently when host is offline.
        }
    }

    func saveSettings(_ updated: RemoteSettings) async {
        remoteSettings = updated
        persistLocalSettings(updated)
        applyLocalPreferencesToSession()

        if desktopSession.isConnected {
            desktopSession.setPreset(Self.desktopPreset(from: updated.defaultPreset))
        }

        guard hasConfiguredHost else { return }
        do {
            let confirmed: RemoteSettings = try await requestJSON(method: "PATCH", path: "/api/settings", body: updated)
            remoteSettings = confirmed
            settingsSyncNotice = nil
            persistLocalSettings(confirmed)
        } catch RemoteClientError.serverError(let code, _) where code == 404 || code == 405 || code == 501 {
            settingsSyncNotice = "宿主机版本较旧，仅保存本地偏好"
        } catch {
            settingsSyncNotice = "宿主机未连接，已保存本地偏好"
        }
    }

    func refreshDiagnostics() async {
        guard hasConfiguredHost else {
            hostDiagnostics = nil
            return
        }
        do {
            let diag: HostDiagnostics = try await requestJSON(method: "GET", path: "/api/diagnostics")
            hostDiagnostics = diag
            diagnosticsUnsupported = false
        } catch RemoteClientError.serverError(let code, _) where code == 404 || code == 405 || code == 501 {
            hostDiagnostics = nil
            diagnosticsUnsupported = true
        } catch {
            // Retain last known diagnostics when temporarily unreachable.
        }
    }

    func requestHostPermission(_ permission: String) async throws {
        struct PermissionReq: Encodable {
            var target: String
            var permission: String
            var openSettings: Bool
        }
        struct PermissionResp: Decodable {
            var ok: Bool?
        }
        let body = PermissionReq(target: "local", permission: permission, openSettings: true)
        let _: PermissionResp = try await requestJSON(method: "POST", path: "/api/desktop/permissions/request", body: body)
        await refreshInfo()
    }

    private func persistLocalSettings(_ settings: RemoteSettings) {
        if let data = try? JSONEncoder().encode(settings) {
            UserDefaults.standard.set(data, forKey: Self.remoteSettingsDefaultsKey)
        }
    }

    static func desktopPreset(from raw: String) -> DesktopQualityPreset {
        switch raw.lowercased() {
        case "low", "low-latency":
            return .lowLatency
        case "medium", "balanced":
            return .balanced
        case "high", "ultra", "crisp":
            return .crisp
        default:
            return .auto
        }
    }

    // MARK: - Host Info & Vault API

    func refreshInfo() async {
        guard hasConfiguredHost else { return }
        do {
            let info: HostInfo = try await requestJSON(method: "GET", path: "/api/info")
            hostInfo = info
            displays = info.displays
            if !info.hostname.isEmpty {
                upsertSavedHost(url: hostURLString, name: info.hostname)
            }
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
        guard hasConfiguredHost else { return }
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
        confirmedBy: String = "ios-user",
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
        guard hasConfiguredHost else { return }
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

    func revokeMeshInvite(id: String) async throws {
        struct RevokeResp: Decodable { var ok: Bool? }
        let escaped = id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id
        let _: RevokeResp = try await requestJSON(method: "DELETE", path: "/api/mesh/invites/\(escaped)")
        if activeInvite?.id == id {
            activeInvite = nil
        }
    }

    func joinViaPairingURI(_ uri: String) async throws -> MeshJoinBootstrap {
        guard let parsed = ParsedPairingURI.parse(uri) else {
            throw RemoteClientError.invalidURL(uri)
        }

        let targetBase = Self.normalizeBaseURL(parsed.hostUrl)
        guard !targetBase.isEmpty, let joinURL = URL(string: targetBase + "/api/mesh/join") else {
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
        struct JoinOrPollResponse: Decodable {
            var status: String?
            var requestId: String?
            var sasCode: String?
            var pollNonce: String?
            var bootstrap: MeshJoinBootstrap?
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
        // Never attach Authorization header on unauthenticated /api/mesh/join.
        req.httpBody = try JSONEncoder().encode(payload)

        let initial: JoinOrPollResponse = try await executeRequest(req)
        let bootstrap: MeshJoinBootstrap
        if initial.status?.lowercased() == "pending",
           let requestId = initial.requestId, !requestId.isEmpty {
            guard let pollNonce = initial.pollNonce, !pollNonce.isEmpty else {
                throw RemoteClientError.invalidResponse
            }
            if let sas = initial.sasCode, !sas.isEmpty {
                pairingStatusMessage = "Confirm on host (code: \(sas))"
            } else {
                pairingStatusMessage = "Waiting for host approval..."
            }
            bootstrap = try await pollJoinRequestApproval(
                hostBaseURL: targetBase,
                requestId: requestId,
                pollNonce: pollNonce
            )
        } else if let direct = initial.bootstrap {
            bootstrap = direct
        } else {
            throw RemoteClientError.invalidResponse
        }

        // Validate bootstrap.hostUrl matches the scanned QR hostUrl.
        if !bootstrap.hostUrl.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            let returnedHost = Self.normalizeBaseURL(bootstrap.hostUrl)
            if returnedHost.lowercased() != targetBase.lowercased() {
                throw RemoteClientError.serverError(statusCode: 400, message: "Host URL mismatch in pairing bootstrap")
            }
        }

        let resolvedHost = targetBase
        let inviterLabel = !bootstrap.inviterName.isEmpty
            ? bootstrap.inviterName
            : (!parsed.hostname.isEmpty ? parsed.hostname : resolvedHost)

        hostURLString = resolvedHost
        activeDesktopTarget = nil
        activeComputerName = nil
        UserDefaults.standard.set(resolvedHost, forKey: Self.hostURLDefaultsKey)
        upsertSavedHost(url: resolvedHost, name: inviterLabel)

        if !bootstrap.sessionToken.isEmpty {
            keychain.saveSessionToken(bootstrap.sessionToken, for: resolvedHost)
        }
        if !bootstrap.peers.isEmpty {
            applyPairedPeers(bootstrap.peers)
        }

        pairingStatusMessage = "Paired with \(inviterLabel)"

        connect()
        Task { [weak self] in
            await self?.refreshVault()
            await self?.refreshMeshPeers()
            await self?.refreshSettings()
        }
        return bootstrap
    }

    private func pollJoinRequestApproval(
        hostBaseURL: String,
        requestId: String,
        pollNonce: String
    ) async throws -> MeshJoinBootstrap {
        struct PollResponse: Decodable {
            var status: String?
            var bootstrap: MeshJoinBootstrap?
        }
        let escapedId = requestId.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? requestId
        guard let pollURL = URL(string: hostBaseURL + "/api/mesh/join-requests/\(escapedId)?wait=1") else {
            throw RemoteClientError.invalidURL(hostBaseURL)
        }
        let deadline = Date().addingTimeInterval(95)
        while Date() < deadline {
            var pollReq = URLRequest(url: pollURL)
            pollReq.httpMethod = "GET"
            pollReq.timeoutInterval = 30
            pollReq.setValue("application/json", forHTTPHeaderField: "Accept")
            pollReq.setValue(pollNonce, forHTTPHeaderField: "X-Pebble-Join-Nonce")

            let resp: PollResponse = try await executeRequest(pollReq)
            switch resp.status?.lowercased() {
            case "approved":
                guard let bootstrap = resp.bootstrap else {
                    throw RemoteClientError.invalidResponse
                }
                return bootstrap
            case "rejected":
                throw RemoteClientError.serverError(statusCode: 403, message: "Pairing request rejected by host")
            case "expired":
                throw RemoteClientError.serverError(statusCode: 408, message: "Pairing request expired")
            default:
                try await Task.sleep(nanoseconds: 1_000_000_000)
            }
        }
        throw RemoteClientError.serverError(statusCode: 408, message: "Pairing confirmation timed out")
    }

    func refreshMeshPeers() async {
        guard hasConfiguredHost else { return }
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
        guard hasConfiguredHost else { return }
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
        guard !normalized.isEmpty, let url = URL(string: normalized + "/api/info") else {
            return false
        }
        var req = URLRequest(url: url)
        req.httpMethod = "GET"
        req.timeoutInterval = timeout
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        applyAuthHeader(to: &req, forHostURL: normalized)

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
        UIDevice.current.name
    }

    private static func localOSName() -> String {
        UIDevice.current.userInterfaceIdiom == .pad ? "ipados" : "ios"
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
            throw hasConfiguredHost ? RemoteClientError.invalidURL(hostURLString) : RemoteClientError.noHostConfigured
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
            throw hasConfiguredHost ? RemoteClientError.invalidURL(hostURLString) : RemoteClientError.noHostConfigured
        }
        var req = URLRequest(url: url)
        req.httpMethod = method
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        applyAuthHeader(to: &req)
        req.httpBody = try JSONEncoder().encode(body)
        return try await executeRequest(req)
    }

    private func applyAuthHeader(to req: inout URLRequest, forHostURL: String? = nil) {
        let targetHost = forHostURL ?? hostURLString
        if let token = keychain.sessionToken(for: targetHost), !token.isEmpty {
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
        guard !trimmed.isEmpty else {
            return ""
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
        guard !base.isEmpty, var components = URLComponents(string: base + path) else {
            return nil
        }
        if !queryItems.isEmpty {
            components.queryItems = queryItems
        }
        return components.url
    }
}
