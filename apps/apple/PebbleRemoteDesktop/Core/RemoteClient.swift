import AVFoundation
import Combine
import CoreGraphics
import Foundation
import PebbleDesktopKit

enum RemoteClientError: LocalizedError {
    case invalidURL(String)
    case serverError(statusCode: Int, message: String)
    case nonJSONResponse(statusCode: Int, path: String, contentType: String)
    case invalidResponse
    case noHostConfigured

    var errorDescription: String? {
        switch self {
        case .invalidURL(let raw):
            return "Invalid host URL: \(raw)"
        case .serverError(let code, let message):
            return message.isEmpty ? "Server returned HTTP \(code)" : message
        case .nonJSONResponse(let code, let path, let contentType):
            if path.hasPrefix("/api/terminal") {
                return "Host needs upgrade for Terminal."
            }
            let typeLabel = contentType.isEmpty ? "non-JSON" : contentType
            return "Server returned \(typeLabel) (HTTP \(code)). The host may need to be upgraded."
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

enum PeerThumbnailStatus: Equatable, Sendable {
    case asleep
    case locked
}

enum PeerThumbnailFetchResult: Sendable {
    case image(Data)
    case displayAsleep
    case screenLocked
    case unavailable
}

/// Pure-Swift iOS/iPadOS client for `pebble-remote-desktop` backed by `PebbleDesktopKit` V2 hardware streaming.
@MainActor
final class RemoteClient: ObservableObject {
    private nonisolated static let sharedJSONDecoderLock = NSLock()
    private nonisolated static let sharedJSONEncoderLock = NSLock()
    private nonisolated static let sharedJSONDecoder = JSONDecoder()
    private nonisolated static let sharedJSONEncoder = JSONEncoder()

    nonisolated static func decodeJSON<T: Decodable>(_ type: T.Type, from data: Data) throws -> T {
        sharedJSONDecoderLock.lock()
        defer { sharedJSONDecoderLock.unlock() }
        return try sharedJSONDecoder.decode(type, from: data)
    }

    nonisolated static func encodeJSON<T: Encodable>(_ value: T) throws -> Data {
        sharedJSONEncoderLock.lock()
        defer { sharedJSONEncoderLock.unlock() }
        return try sharedJSONEncoder.encode(value)
    }

    private static let hostURLDefaultsKey = "pebble.remoteDesktop.hostURL"
    private static let savedHostsDefaultsKey = "pebble.remoteDesktop.savedHosts"
    private static let localPeerIDDefaultsKey = "pebble.remoteDesktop.localPeerID"
    private static let cachedMeshPeersDefaultsKey = "pebble.remoteDesktop.cachedMeshPeers"
    private static let remoteSettingsDefaultsKey = "pebble.remoteDesktop.remoteSettings"
    private static let appearanceDefaultsKey = "pebble.remoteDesktop.appearance"
    private static let languageDefaultsKey = PebbleI18n.languageDefaultsKey
    private static let pointerModeDefaultsKey = "pebble.remoteDesktop.pointerMode"
    private static let trackpadSensitivityDefaultsKey = "pebble.remoteDesktop.trackpadSensitivity"
    private static let keyRemapModeDefaultsKey = "pebble.remoteDesktop.keyRemapMode"
    private static let biometricLockEnabledDefaultsKey = "pebble.remoteDesktop.biometricLockEnabled"
    private static let dismissedUpdateVersionDefaultsKey = "pebble.remoteDesktop.dismissedUpdateVersion"
    private static let lastClientUpdateCheckDefaultsKey = "pebble.remoteDesktop.lastClientUpdateCheckAt"
    private static let appStoreLookupCacheDefaultsKey = "pebble.remoteDesktop.appStoreLookupCache"
    private static let clientUpdateCheckInterval: TimeInterval = ClientUpdatePolicy.defaultLookupCacheTTL

    /// Zero-stutter hardware-decoded V2 remote desktop session (HEVC/H.264 + Control WS).
    let desktopSession = SmoothDesktopSession()

    /// High-speed Bonjour / mDNS LAN discovery browser with 0ms launch cache
    /// (`_pebble-desktop._tcp`, `_pebble-remote._tcp`, `_pebble._tcp`).
    let lanBrowser = FastLANDiscoveryBrowser()

    @Published var hostURLString: String
    /// Independent streaming target host URL (decoupled from persistent control-plane `hostURLString`).
    /// When set, desktop video/control/audio streams connect directly to this URL while control-plane
    /// APIs (`/api/info`, `/api/mesh/peers`, `/api/vault/*`) stay anchored on `controlPlaneHostURL`.
    @Published var activeStreamHostURL: String? = nil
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
    @Published var isUnauthorized: Bool = false
    /// Normalized host URLs that returned HTTP 401 (host-scoped, never wipes other healthy peers).
    @Published var unauthorizedHostURLs: Set<String> = []
    @Published var unauthorizedHostCodes: [String: PebbleAuthFailureCode] = [:]
    @Published var meshPeersSyncError: String? = nil
    var currentFPS: Double { desktopSession.fps }
    @Published var vaultItems: [VaultItem] = []
    @Published var auditEvents: [AuditEvent] = []
    @Published var activeInvite: MeshInvite?
    @Published var pairedPeers: [MeshPeer] = []
    @Published var meshPeers: [MeshPeer] = []
    @Published var peerThumbnails: [String: Data] = [:]
    @Published var peerThumbnailStatus: [String: PeerThumbnailStatus] = [:]
    @Published var reachableHostURLs: Set<String> = []
    @Published var pairingStatusMessage: String?
    @Published var pendingPairingSASCode: String?
    @Published var pendingPairingHostName: String?
    @Published var pendingHostJoinRequests: [PendingHostJoinRequest] = []
    @Published var guestSession: GuestSessionResponse? = nil
    @Published var isGuestViewerSession: Bool = false
    @Published var guestViewerSessionInfo: GuestSessionResponse? = nil

    // Settings, Diagnostics & Local iOS Preferences
    @Published var remoteSettings: RemoteSettings
    @Published var settingsSyncNotice: String? = nil
    @Published var hostDiagnostics: HostDiagnostics? = nil
    @Published var diagnosticsUnsupported: Bool = false
    @Published var updateStatus: UpdateStatus? = nil
    @Published var updateChecking: Bool = false
    @Published var updateSupported: Bool = true
    @Published var clientDistribution: PlatformClientDistribution = platformClientDistribution
    @Published var clientUpdateInfo: ClientUpdateInfo? = nil
    @Published var clientUpdateChecking: Bool = false
    @Published var dismissedUpdateVersion: String = ""
    @Published var appAppearance: AppAppearance {
        didSet {
            UserDefaults.standard.set(appAppearance.rawValue, forKey: Self.appearanceDefaultsKey)
        }
    }
    @Published var appLanguage: AppLanguage {
        didSet {
            UserDefaults.standard.set(appLanguage.rawValue, forKey: Self.languageDefaultsKey)
            PebbleI18n.setPreference(appLanguage.rawValue)
        }
    }
    var effectiveLocaleIdentifier: String {
        PebbleI18n.resolveLocale(preference: appLanguage.rawValue)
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
            desktopSession.trackpadSensitivity = min(max(trackpadSensitivity, 0.5), 2.5)
        }
    }
    @Published var defaultKeyRemapMode: DesktopKeyRemapMode {
        didSet {
            UserDefaults.standard.set(defaultKeyRemapMode.rawValue, forKey: Self.keyRemapModeDefaultsKey)
            desktopSession.keyRemapMode = defaultKeyRemapMode
        }
    }
    /// Pure device-local Face ID / Touch ID preference for Vault secret reveals & autofill.
    /// Defaults to `false` and is never synced to the remote Mac's `/api/settings`.
    @Published var biometricLockEnabled: Bool {
        didSet {
            UserDefaults.standard.set(biometricLockEnabled, forKey: Self.biometricLockEnabledDefaultsKey)
            if !biometricLockEnabled {
                BiometricGuard.invalidateSession()
            }
        }
    }

    let permissionsCoordinator = PebbleDesktopPermissionsCoordinator(
        appName: "Pebble Remote Desktop",
        defaultsPrefix: "pebble.remoteDesktop.perms"
    )

    /// Injectable retry backoff when a long-poll returns `pending` immediately.
    /// Real servers block via `notifyCh` (`?wait=1`), so a short initial retry avoids 1s stalls.
    var pollJoinRetryDelayNanoseconds: UInt64 = 100_000_000
    /// Optional QR URI injected via `-UITestInjectQR <uri>` for headless UI testing.
    @Published var pendingUITestQRURI: String? = nil
    /// Optional Temporary Assistance code or invite URL opened via `.onOpenURL` / Universal Link.
    @Published var pendingGuestAssistInput: String? = nil

    private let session: URLSession
    private let keychain = AuthKeychainStore.shared
    private var shouldStayConnected: Bool = false
    private var cancellables: Set<AnyCancellable> = []

    // Telemetry tracking state
    private var connectStartedAt: CFAbsoluteTime? = nil
    private var sessionOpenedAt: CFAbsoluteTime? = nil
    private var firstFrameRecordedForSession: Bool = false
    private var lastNonZeroFrameAt: CFAbsoluteTime? = nil
    private var lastDecodeStallLogAt: CFAbsoluteTime = 0
    private var lastInputRttLogAt: CFAbsoluteTime = 0
    private var lastInputRttWasHigh: Bool = false
    private var audioEnableStartedAt: CFAbsoluteTime? = nil
    private var activeTunnelLoopbackURL: String? = nil
    private var activeTunnelSourceURL: String? = nil
    private var tunnelStartTask: Task<Void, Never>? = nil
    private var isRefreshingThumbnails: Bool = false
    private var lastThumbnailRefreshAt: Date = .distantPast
    private var wasStreamingBeforeBackground: Bool = false
    private var wasAudioEnabledBeforeBackground: Bool = false
    private var memoryPressureSource: DispatchSourceMemoryPressure? = nil

    /// True when the configured host has failed to respond (timeout/network error) and no live session exists.
    var isHostUnreachable: Bool {
        guard hasConfiguredHost, !isConnected, hostInfo == nil, !isUnauthorized else { return false }
        return meshPeersSyncError != nil || (connectionError?.isEmpty == false)
    }

    private var effectiveBaseURLString: String {
        let normalized = Self.normalizeBaseURL(hostURLString)
        if let source = activeTunnelSourceURL,
           source.caseInsensitiveCompare(normalized) == .orderedSame,
           let loopback = activeTunnelLoopbackURL,
           !loopback.isEmpty {
            return loopback
        }
        return normalized
    }

    /// Returns true when `raw` is a direct HTTP(S) URL targeting a private RFC1918 / link-local / `.local`
    /// LAN host (excluding loopback `127.0.0.1` / `localhost` / `::1`), which is unreachable on cellular.
    nonisolated static func isPrivateLANHTTPURL(_ raw: String) -> Bool {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let url = URL(string: trimmed),
              let scheme = url.scheme?.lowercased(),
              scheme == "http" || scheme == "https",
              let host = url.host?.lowercased(), !host.isEmpty else {
            return false
        }
        if host == "localhost" || host == "::1" || host.hasPrefix("127.") {
            return false
        }
        if host.hasSuffix(".local") || host.hasPrefix("10.") || host.hasPrefix("192.168.") || host.hasPrefix("169.254.") {
            return true
        }
        if host.hasPrefix("172.") {
            let afterPrefix = host.dropFirst(4)
            let secondSlice = afterPrefix.prefix(while: { $0 != "." })
            if let second = Int(secondSlice), (16...31).contains(second) {
                return true
            }
        }
        return false
    }

    /// Collects deduplicated tunnel links (`pebble://mesh/...`, `mesh://...`, `tailcat://...`) that can
    /// replace an unreachable private LAN HTTP host URL when roaming onto cellular (5G/LTE).
    nonisolated static func cellularTunnelFallbackLinks(
        entryHints: [String],
        directHint: String?,
        savedHostURLs: [String],
        meshPeerHostURLs: [String]
    ) -> [String] {
        var links: [String] = []
        var seenLower: Set<String> = []
        func appendIfTunnel(_ raw: String?) {
            guard let trimmed = raw?.trimmingCharacters(in: .whitespacesAndNewlines),
                  !trimmed.isEmpty,
                  MobileTunnelBridge.isTunnelURL(trimmed) else {
                return
            }
            let key = trimmed.lowercased()
            if seenLower.insert(key).inserted {
                links.append(trimmed)
            }
        }
        for hint in entryHints {
            appendIfTunnel(hint)
        }
        appendIfTunnel(directHint)
        for url in savedHostURLs {
            appendIfTunnel(url)
        }
        for url in meshPeerHostURLs {
            appendIfTunnel(url)
        }
        return links
    }

    nonisolated static func buildTunnelRaceLinks(
        normalized: String,
        entryHints: [String],
        directHint: String?,
        cachedLANPeers: [FastLANDiscoveredPeer],
        isCellularOnly: Bool
    ) -> [String] {
        var raceLinks: [String] = []
        func appendUnique(_ link: String) {
            let trimmed = link.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !trimmed.isEmpty,
                  !raceLinks.contains(where: { $0.caseInsensitiveCompare(trimmed) == .orderedSame }) else {
                return
            }
            raceLinks.append(trimmed)
        }

        if !isCellularOnly && !cachedLANPeers.isEmpty {
            var knownAddrs: [String] = [normalized]
            knownAddrs.append(contentsOf: entryHints)
            if let directHint, !directHint.isEmpty {
                knownAddrs.append(directHint)
            }
            for lanLink in LANDiscoveryBrowser.matchingLANMeshLinks(
                forProfileAddresses: knownAddrs,
                cachedPeers: cachedLANPeers
            ) {
                appendUnique(lanLink)
            }
        }
        for hint in entryHints {
            appendUnique(hint)
        }
        if let directHint {
            appendUnique(directHint)
        }
        appendUnique(normalized)
        return raceLinks
    }

    private func resolveEffectiveBaseURL(for rawURL: String, token: String = "", allowTransientRetry: Bool = true) async throws -> String {
        let normalized = Self.normalizeBaseURL(rawURL)
        guard !normalized.isEmpty else {
            throw RemoteClientError.invalidURL(rawURL)
        }
        let isCellularOnly = DesktopNetworkPathMonitor.shared.isCellularOnly
        let isDirectTunnel = MobileTunnelBridge.isTunnelURL(normalized)
        let isPrivateLAN = !isDirectTunnel && Self.isPrivateLANHTTPURL(normalized)

        if !isDirectTunnel && !(isPrivateLAN && isCellularOnly) {
            return normalized
        }
        if let source = activeTunnelSourceURL,
           source.caseInsensitiveCompare(normalized) == .orderedSame,
           let loopback = activeTunnelLoopbackURL,
           !loopback.isEmpty {
            return loopback
        }
        let hintKey = normalized.lowercased()
        let raceLinks: [String]
        if isDirectTunnel {
            let cachedLANPeers = isCellularOnly
                ? []
                : FastLANDiscoveryBrowser.deduplicate(lanBrowser.peers + FastLANDiscoveryBrowser.cachedPeersSnapshot())
            raceLinks = Self.buildTunnelRaceLinks(
                normalized: normalized,
                entryHints: PebbleMeshHintStore.shared.entryHints(forKey: hintKey),
                directHint: PebbleMeshHintStore.shared.directHint(forKey: hintKey),
                cachedLANPeers: cachedLANPeers,
                isCellularOnly: isCellularOnly
            )
        } else {
            let fallbackLinks = Self.cellularTunnelFallbackLinks(
                entryHints: PebbleMeshHintStore.shared.entryHints(forKey: hintKey),
                directHint: PebbleMeshHintStore.shared.directHint(forKey: hintKey),
                savedHostURLs: savedHosts.map(\.url),
                meshPeerHostURLs: meshPeers.compactMap(\.hostUrl)
            )
            guard !fallbackLinks.isEmpty else {
                return normalized
            }
            raceLinks = fallbackLinks
        }

        do {
            let endpoint: MobileTunnelBridge.TunnelEndpoint
            if raceLinks.count > 1 || isCellularOnly {
                endpoint = try await MobileTunnelBridge.startRace(
                    candidates: raceLinks.map { (link: $0, token: token) },
                    defaultToken: token,
                    directTimeoutMs: PebbleTunnelRetryPolicy.defaultMobileDirectTimeoutMs,
                    staggerMs: Int(PebbleEndpointRacer.defaultLanStaggerMs),
                    onCellular: isCellularOnly,
                    probePath: "/api/health"
                )
            } else {
                endpoint = try await MobileTunnelBridge.start(link: normalized, token: token)
            }
            let matched = Self.normalizeBaseURL(endpoint.matchedLink)
            if !matched.isEmpty {
                PebbleMeshHintStore.shared.promoteEntryHint(matched, forKey: hintKey)
            }
            activeTunnelSourceURL = normalized
            activeTunnelLoopbackURL = Self.normalizeBaseURL(endpoint.localURL.absoluteString)
            return activeTunnelLoopbackURL ?? endpoint.localURL.absoluteString
        } catch {
            // Do not wipe cached entryHints/directHint on single-peer 401 or transient dial
            // timeouts; collapsing candidates to a single legacy URL can permanently brick
            // reconnects after a host restarts onto a new DERP region or IPv6 address.
            if allowTransientRetry && PebbleTunnelRetryPolicy.isRetryableTransientError(error) {
                await MobileTunnelBridge.stop()
                return try await resolveEffectiveBaseURL(for: normalized, token: token, allowTransientRetry: false)
            }
            throw error
        }
    }

    var hasConfiguredHost: Bool {
        !hostURLString.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    init() {
        let config = URLSessionConfiguration.default
        config.timeoutIntervalForRequest = 8
        config.timeoutIntervalForResource = 90
        config.httpMaximumConnectionsPerHost = 12
        config.requestCachePolicy = .reloadIgnoringLocalCacheData
        config.urlCache = nil
        config.waitsForConnectivity = false
        self.session = URLSession(configuration: config)

        // Load saved hosts (AuthKeychainStore.shared runs one-time legacy migration in its init)
        var loadedHosts: [SavedHost] = []
        if let data = UserDefaults.standard.data(forKey: Self.savedHostsDefaultsKey),
           let decoded = try? Self.decodeJSON([SavedHost].self, from: data) {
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
           let decoded = try? Self.decodeJSON(RemoteSettings.self, from: data) {
            self.remoteSettings = decoded
        } else {
            self.remoteSettings = RemoteSettings()
        }

        // Load local appearance & input preferences
        let rawAppearance = UserDefaults.standard.string(forKey: Self.appearanceDefaultsKey) ?? AppAppearance.system.rawValue
        let launchArgs = ProcessInfo.processInfo.arguments
        if launchArgs.contains("--appearance-light") {
            self.appAppearance = .light
        } else if launchArgs.contains("--appearance-dark") {
            self.appAppearance = .dark
        } else {
            self.appAppearance = AppAppearance(rawValue: rawAppearance) ?? .system
        }

        let savedLang = UserDefaults.standard.string(forKey: Self.languageDefaultsKey) ?? AppLanguage.system.rawValue
        let initialLanguage: AppLanguage
        #if DEBUG
        if let arg = launchArgs.first(where: { $0.hasPrefix("--showcase-lang=") }) {
            let norm = PebbleI18n.normalizeLocaleTag(String(arg.dropFirst("--showcase-lang=".count)))
            initialLanguage = AppLanguage(rawValue: norm) ?? .system
        } else {
            initialLanguage = AppLanguage(rawValue: savedLang) ?? .system
        }
        #else
        initialLanguage = AppLanguage(rawValue: savedLang) ?? .system
        #endif
        self.appLanguage = initialLanguage
        PebbleI18n.setPreference(initialLanguage.rawValue)

        let rawPointer = UserDefaults.standard.string(forKey: Self.pointerModeDefaultsKey) ?? DesktopPointerMode.directTouch.rawValue
        self.defaultPointerMode = DesktopPointerMode(rawValue: rawPointer) ?? .directTouch

        let savedSensitivity = UserDefaults.standard.double(forKey: Self.trackpadSensitivityDefaultsKey)
        self.trackpadSensitivity = savedSensitivity > 0 ? min(max(savedSensitivity, 0.5), 2.5) : 1.0

        let rawRemap = UserDefaults.standard.string(forKey: Self.keyRemapModeDefaultsKey) ?? DesktopKeyRemapMode.auto.rawValue
        self.defaultKeyRemapMode = DesktopKeyRemapMode(rawValue: rawRemap) ?? .auto

        self.biometricLockEnabled = PebbleVaultLockDefaults.resolve(
            defaults: .standard,
            key: Self.biometricLockEnabledDefaultsKey
        )
        self.dismissedUpdateVersion = UserDefaults.standard.string(forKey: Self.dismissedUpdateVersionDefaultsKey) ?? ""

        if let data = UserDefaults.standard.data(forKey: Self.cachedMeshPeersDefaultsKey),
           let cached = try? Self.decodeJSON([MeshPeer].self, from: data) {
            self.meshPeers = Self.markPeersOffline(Self.deduplicatedComputerPeers(cached))
        }

        self.desktopSession.trackpadSensitivity = min(max(self.trackpadSensitivity, 0.5), 2.5)
        applyLocalPreferencesToSession()
        bindDesktopSession()
        configurePermissionsCoordinator()
        installMemoryPressureMonitor()
        ClientDiagnosticsLogger.shared.attach(client: self)
    }

    deinit {
        memoryPressureSource?.cancel()
        memoryPressureSource = nil
    }

    private func installMemoryPressureMonitor() {
        let source = DispatchSource.makeMemoryPressureSource(
            eventMask: [.warning, .critical],
            queue: .main
        )
        source.setEventHandler { [weak self] in
            MainActor.assumeIsolated {
                self?.trimIdleMemory(aggressive: true)
            }
        }
        source.resume()
        memoryPressureSource = source
    }

    /// Releases transient thumbnail/cache/idle-media memory when the UI enters the background,
    /// the macOS main window closes to the menu bar, or the system signals memory pressure.
    func trimIdleMemory(aggressive: Bool = false) {
        lanBrowser.stop()
        if !peerThumbnails.isEmpty {
            peerThumbnails.removeAll(keepingCapacity: false)
        }
        PebbleDesktopPreviewCache.shared.clearMemoryCache()
        URLCache.shared.removeAllCachedResponses()
        if !isConnected && connectionState == .disconnected {
            desktopSession.releaseIdleResources()
        }
        if aggressive && !isConnected && connectionState == .disconnected {
            hostDiagnostics = nil
        }
    }

    private func configurePermissionsCoordinator() {
        permissionsCoordinator.configure(
            fetchPermissions: { [weak self] in
                guard let self, self.hasConfiguredHost else { return nil }
                return try await self.fetchDesktopPermissions(target: "local")
            },
            requestPermission: { [weak self] perm, openSettings, reset in
                guard let self, self.hasConfiguredHost else { return nil }
                let res = try await self.requestDesktopPermission(
                    target: "local",
                    permission: perm,
                    openSettings: openSettings,
                    reset: reset
                )
                Task { @MainActor [weak self] in
                    await self?.refreshInfo()
                }
                return res
            },
            reloadDaemon: { [weak self] in
                guard let self, self.isLocalHostLoopback else { return false }
                let res = await platformReloadLocalHostDaemon()
                if let tok = res.token, !tok.isEmpty {
                    let hostKey = Self.normalizeBaseURL(self.hostURLString)
                    self.keychain.saveSessionToken(tok, for: hostKey)
                }
                if res.reloaded {
                    await self.refreshInfo()
                }
                return res.reloaded
            },
            isLocalTarget: { [weak self] in
                guard let self else { return false }
                return platformHasLocalHostDaemon && self.isLocalHostLoopback
            }
        )
    }

    private func applyLocalPreferencesToSession() {
        desktopSession.pointerMode = defaultPointerMode
        desktopSession.virtualCursor.isVisible = (defaultPointerMode == .trackpad)
        desktopSession.keyRemapMode = defaultKeyRemapMode
        desktopSession.preset = Self.desktopPreset(from: remoteSettings.defaultPreset)
        targetFPS = remoteSettings.defaultFps
        desktopSession.targetFPS = targetFPS
    }

    private func runOnMain(_ work: @escaping @MainActor () -> Void) {
        if Thread.isMainThread {
            MainActor.assumeIsolated(work)
        } else {
            DispatchQueue.main.async {
                MainActor.assumeIsolated(work)
            }
        }
    }

    private func bindDesktopSession() {
        desktopSession.$isConnected
            .removeDuplicates()
            .sink { [weak self] connected in
                self?.runOnMain { [weak self] in
                    guard let self else { return }
                    let wasConnected = self.isConnected
                    if self.isConnected != connected {
                        self.isConnected = connected
                    }
                    if connected {
                        if self.connectionState != .connected {
                            self.connectionState = .connected
                        }
                        if self.connectionError != nil {
                            self.connectionError = nil
                        }
                        if !wasConnected {
                            if !self.firstFrameRecordedForSession, let started = self.connectStartedAt {
                                self.firstFrameRecordedForSession = true
                                let ms = max(0, Int((CFAbsoluteTimeGetCurrent() - started) * 1000))
                                let level = ms >= 1500 ? "warn" : "info"
                                ClientDiagnosticsLogger.shared.log(
                                    level,
                                    category: "desktop",
                                    "video_first_frame (\(ms)ms)",
                                    fields: [
                                        "firstFrameMs": "\(ms)",
                                        "codec": self.desktopSession.codecLabel,
                                        "target": self.activeDesktopTarget ?? "local"
                                    ]
                                )
                            }
                            self.lastNonZeroFrameAt = CFAbsoluteTimeGetCurrent()
                            if self.remoteSettings.audioEnabled && !self.desktopSession.audioEnabled {
                                self.setRemoteAudioEnabled(true)
                            }
                            if self.remoteSettings.curtainEnabled && !self.desktopSession.curtainEnabled {
                                self.desktopSession.setCurtainEnabled(true)
                            }
                        }
                    } else {
                        let nextState: RemoteConnectionState = self.shouldStayConnected ? .connecting : .disconnected
                        if self.connectionState != nextState {
                            self.connectionState = nextState
                        }
                    }
                }
            }
            .store(in: &cancellables)

        desktopSession.$lastFreezeMs
            .removeDuplicates()
            .sink { [weak self] freezeMs in
                self?.runOnMain { [weak self] in
                    guard let self, self.isConnected, freezeMs >= 400 else { return }
                    let now = CFAbsoluteTimeGetCurrent()
                    if (now - self.lastDecodeStallLogAt) >= 5.0 {
                        self.lastDecodeStallLogAt = now
                        ClientDiagnosticsLogger.shared.log(
                            "warn",
                            category: "desktop",
                            "desktop_decode_stall (gap=\(freezeMs)ms)",
                            fields: [
                                "gapMs": "\(freezeMs)",
                                "fps": String(format: "%.1f", self.desktopSession.fps),
                                "codec": self.desktopSession.codecLabel
                            ]
                        )
                    }
                }
            }
            .store(in: &cancellables)

        desktopSession.$rttMs
            .removeDuplicates()
            .sink { [weak self] rtt in
                self?.runOnMain { [weak self] in
                    guard let self, let rtt, rtt >= 0, self.isConnected else { return }
                    let now = CFAbsoluteTimeGetCurrent()
                    let isWarmup = (self.sessionOpenedAt.map { (now - $0) < 3.0 }) ?? false
                    let isHigh = rtt >= 150
                    let isWarn = isHigh && !isWarmup
                    let shouldLog = (isWarn && (now - self.lastInputRttLogAt) >= 5.0)
                        || (self.lastInputRttWasHigh && !isHigh)
                        || (now - self.lastInputRttLogAt) >= 15.0
                    if shouldLog {
                        self.lastInputRttLogAt = now
                        self.lastInputRttWasHigh = isHigh
                        let ackMs = self.desktopSession.controlClient.lastAckRoundTripMs
                        var fields: [String: String] = [
                            "rttMs": "\(rtt)",
                            "target": self.activeDesktopTarget ?? "local"
                        ]
                        if isWarmup {
                            fields["warmup"] = "true"
                        }
                        if let ackMs {
                            fields["inputAckMs"] = "\(ackMs)"
                        }
                        ClientDiagnosticsLogger.shared.log(
                            isWarn ? "warn" : "info",
                            category: "desktop",
                            "desktop_input_rtt (\(rtt)ms)",
                            fields: fields
                        )
                    }
                }
            }
            .store(in: &cancellables)
        desktopSession.$errorMessage
            .removeDuplicates()
            .sink { [weak self] err in
                self?.runOnMain { [weak self] in
                    if let err, !err.isEmpty, self?.connectionError != err {
                        self?.connectionError = err
                    }
                }
            }
            .store(in: &cancellables)

        desktopSession.controlClient.onClipboardText = { [weak self] text in
            guard let self, !self.desktopSession.viewOnly, !text.isEmpty else { return }
            SecureClipboard.copyPlain(text)
        }
    }

    // MARK: - Multi-Host Management

    /// Canonical control-plane host URL (anchored to `127.0.0.1:7890` on macOS).
    var controlPlaneHostURL: String {
        hostURLString
    }

    func hostReachability(for hostURL: String, peerOnline: Bool?) -> PebbleHostReachabilityState {
        PebbleControlPlaneFailover.resolveHostReachability(
            hostURL: hostURL,
            unauthorizedHostURLs: unauthorizedHostURLs,
            peerOnline: peerOnline
        )
    }

    func clearUnauthorizedHost(_ rawURL: String) {
        let norm = PebbleControlPlaneFailover.normalizeHostURL(rawURL)
        guard !norm.isEmpty else { return }
        unauthorizedHostURLs.remove(norm)
        unauthorizedHostCodes.removeValue(forKey: norm)
    }

    func setHostURL(_ raw: String, displayName: String? = nil, token: String? = nil) {
        let normalized = Self.normalizeBaseURL(raw)
        guard !normalized.isEmpty else { return }

        hostURLString = normalized
        activeStreamHostURL = nil
        activeDesktopTarget = nil
        activeComputerName = nil
        hostInfo = nil
        hostDiagnostics = nil
        settingsSyncNotice = nil
        isUnauthorized = false
        clearUnauthorizedHost(normalized)
        meshPeersSyncError = nil
        peerThumbnails.removeAll(keepingCapacity: false)
        peerThumbnailStatus.removeAll(keepingCapacity: false)
        UserDefaults.standard.set(normalized, forKey: Self.hostURLDefaultsKey)

        if let cleanToken = token?.trimmingCharacters(in: .whitespacesAndNewlines), !cleanToken.isEmpty {
            keychain.saveSessionToken(cleanToken, for: normalized)
        }

        upsertSavedHost(url: normalized, name: displayName)

        if shouldStayConnected {
            connect()
        }
    }

    /// Streams desktop directly from a standalone peer host WITHOUT overwriting `controlPlaneHostURL` (`hostURLString`).
    func selectDirectStreamHost(url raw: String, displayName: String? = nil, os: String? = nil) {
        let normalized = Self.normalizeBaseURL(raw)
        guard !normalized.isEmpty else { return }
        activeStreamHostURL = normalized
        activeDesktopTarget = nil
        if let cleanName = displayName?.trimmingCharacters(in: .whitespacesAndNewlines), !cleanName.isEmpty {
            activeComputerName = cleanName
        }
        if let cleanOS = os?.trimmingCharacters(in: .whitespacesAndNewlines), !cleanOS.isEmpty {
            desktopSession.remotePlatform = cleanOS
        }
        upsertSavedHost(url: normalized, name: displayName)
        connect(force: true)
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
        Task { [weak self] in
            guard let self else { return }
            async let info: Void = self.refreshInfo()
            async let peers: Void = self.refreshMeshPeers()
            async let settings: Void = self.refreshSettings()
            _ = await (info, peers, settings)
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
                Task { [weak self] in
                    guard let self else { return }
                    async let info: Void = self.refreshInfo()
                    async let peers: Void = self.refreshMeshPeers()
                    _ = await (info, peers)
                }
            } else {
                hostURLString = ""
                UserDefaults.standard.removeObject(forKey: Self.hostURLDefaultsKey)
            }
        }
    }

    private func persistSavedHosts() {
        if let data = try? Self.encodeJSON(savedHosts) {
            UserDefaults.standard.set(data, forKey: Self.savedHostsDefaultsKey)
        }
    }

    /// Immediately upgrades a legacy `mesh://`, `tailcat://`, or private LAN `http://192.168.x.x`
    /// persisted host URL to canonical `pebble://mesh/...` after a successful connect/bootstrap while
    /// preserving WAN reachability and migrating the host-scoped Keychain token.
    func upgradeLegacyHostAddressIfNeeded(
        meshEntryLinks: [String] = [],
        directMeshLink: String? = nil
    ) {
        let current = Self.normalizeBaseURL(hostURLString)
        let upgraded: String?
        if PebbleMeshURL.isLegacyPrefix(current) {
            upgraded = PebbleMeshURL.preferredUpgradedAddress(
                currentAddress: current,
                meshEntryLinks: meshEntryLinks,
                directMeshLink: directMeshLink
            )
        } else if Self.isPrivateLANHTTPURL(current) {
            let canonicalCandidates = ([directMeshLink].compactMap { $0 } + meshEntryLinks)
                .map { Self.normalizeBaseURL($0) }
                .filter { $0.lowercased().hasPrefix("pebble://mesh/") }
            upgraded = canonicalCandidates.first
        } else {
            upgraded = nil
        }
        guard let upgraded,
              !upgraded.isEmpty,
              upgraded.caseInsensitiveCompare(current) != .orderedSame else {
            return
        }
        if let existingToken = keychain.sessionToken(for: current),
           !existingToken.isEmpty,
           (keychain.sessionToken(for: upgraded) ?? "").isEmpty {
            keychain.saveSessionToken(existingToken, for: upgraded)
        }
        hostURLString = upgraded
        UserDefaults.standard.set(upgraded, forKey: Self.hostURLDefaultsKey)
        let oldKey = current.lowercased()
        let newKey = upgraded.lowercased()
        var changed = false
        for i in savedHosts.indices where savedHosts[i].url.lowercased() == oldKey {
            savedHosts[i].url = upgraded
            changed = true
        }
        if changed {
            var seen: Set<String> = []
            savedHosts = savedHosts.filter { seen.insert($0.url.lowercased()).inserted }
            if !savedHosts.contains(where: { $0.url.lowercased() == newKey }) {
                savedHosts.insert(SavedHost(name: hostInfo?.hostname ?? upgraded, url: upgraded, lastConnectedAt: Date()), at: 0)
            }
            persistSavedHosts()
        }
    }

    // MARK: - Parallel Non-Blocking Connection Lifecycle

    func selectDesktopTarget(target: String?, name: String? = nil, os: String? = nil) {
        activeStreamHostURL = nil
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

    /// Connects to a LAN-discovered peer with parallel endpoint racing:
    /// - If discovered on Pebble Bot port :3789 (`_pebble._tcp`), races `http://<host>:7890/api/info`
    ///   against `:3789` so machines running both Pebble Bot and Pebble Remote Desktop promote to :7890
    ///   in milliseconds, while Pebble-Bot-only machines still hydrate all Pebble Mesh peers via
    ///   `/api/cluster/status` + `/api/bootstrap`.
    func connectToDiscoveredPeer(_ peer: FastLANDiscoveredPeer) {
        let primaryURL = Self.normalizeBaseURL(peer.urlString)
        guard !primaryURL.isEmpty else { return }

        var candidates: [String] = []
        if peer.port == 3789 && !peer.host.isEmpty {
            candidates.append(Self.normalizeBaseURL("http://\(peer.host):7890"))
        }
        for alt in peer.alternateURLs {
            let norm = Self.normalizeBaseURL(alt)
            if !norm.isEmpty && !candidates.contains(where: { $0.lowercased() == norm.lowercased() }) {
                candidates.append(norm)
            }
        }
        if !candidates.contains(where: { $0.lowercased() == primaryURL.lowercased() }) {
            candidates.append(primaryURL)
        }

        // Start connecting immediately so the UI transitions at 0ms.
        setHostURL(primaryURL, displayName: peer.displayName)
        connect()

        // Race desktop endpoint (:7890 or alternateURLs) in parallel when primary is Pebble Bot (:3789).
        let raceTargets = candidates.filter { $0.lowercased() != primaryURL.lowercased() }
        guard !raceTargets.isEmpty else { return }

        Task { [weak self] in
            guard let self else { return }
            let promoted = await self.raceHealthyDesktopEndpoint(candidates: raceTargets, timeout: 1.5)
            guard let promoted,
                  Self.normalizeBaseURL(self.hostURLString).lowercased() == primaryURL.lowercased() else {
                return
            }
            self.setHostURL(promoted, displayName: peer.displayName)
            self.connect()
        }
    }

    private func raceHealthyDesktopEndpoint(candidates: [String], timeout: TimeInterval) async -> String? {
        await withTaskGroup(of: String?.self) { group in
            for urlString in candidates {
                group.addTask { [weak self] in
                    let ok = await self?.probeRemoteDesktopHost(urlString: urlString, timeout: timeout) ?? false
                    return ok ? urlString : nil
                }
            }
            for await winner in group {
                if let winner {
                    group.cancelAll()
                    return winner
                }
            }
            return nil
        }
    }

    /// Immediately opens V2 Video WS (`/ws/desktop/v2`) + Control WS (`/ws/desktop/control`) in parallel
    /// without blocking on `GET /api/info`, while refreshing host info, vault, settings, and mesh peers concurrently.
    /// Repeated non-forced calls with the exact same active/in-flight config coalesce so rapid double-clicks
    /// never tear down a 139ms-old session.
    func connect(force: Bool = false) {
        let normalized = Self.normalizeBaseURL(hostURLString)
        guard !normalized.isEmpty else {
            connectionError = RemoteClientError.noHostConfigured.localizedDescription
            isConnected = false
            connectionState = .disconnected
            return
        }

        let token = resolvedSessionToken(for: normalized)

        if MobileTunnelBridge.isTunnelURL(normalized) {
            let tunnelReady = (activeTunnelSourceURL?.caseInsensitiveCompare(normalized) == .orderedSame)
                && (activeTunnelLoopbackURL?.isEmpty == false)
            if !tunnelReady {
                shouldStayConnected = true
                connectionError = nil
                connectionState = .connecting
                tunnelStartTask?.cancel()
                tunnelStartTask = Task { [weak self] in
                    guard let self else { return }
                    do {
                        _ = try await self.resolveEffectiveBaseURL(for: normalized, token: token ?? "")
                        guard !Task.isCancelled,
                              Self.normalizeBaseURL(self.hostURLString).caseInsensitiveCompare(normalized) == .orderedSame else {
                            return
                        }
                        self.tunnelStartTask = nil
                        self.connect(force: true)
                    } catch {
                        guard !Task.isCancelled else { return }
                        self.tunnelStartTask = nil
                        self.connectionError = error.localizedDescription
                        self.isConnected = false
                        self.connectionState = .disconnected
                    }
                }
                return
            }
        }

        let directStreamBase = Self.normalizeBaseURL(activeStreamHostURL ?? "")
        let isDirectRemoteStream = !directStreamBase.isEmpty
            && directStreamBase.caseInsensitiveCompare(normalized) != .orderedSame

        let effectiveBase = isDirectRemoteStream ? directStreamBase : effectiveBaseURLString
        guard let baseURL = URL(string: effectiveBase) else {
            connectionError = RemoteClientError.noHostConfigured.localizedDescription
            isConnected = false
            connectionState = .disconnected
            return
        }
        let effectiveTarget: String? = {
            if isDirectRemoteStream {
                return nil
            }
            let trimmed = activeDesktopTarget?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if trimmed.isEmpty || trimmed.lowercased() == "local" {
                return nil
            }
            return trimmed
        }()

        // Fast path: when running on macOS with a linked local Pebble host-daemon and connecting
        // to a remote Mesh peer (e.g. LAN Mac Mini), connect Video/Control/Audio WS directly to
        // 127.0.0.1:3789 (/api/desktop/v2/...) — the exact same endpoint as Pebble.app — instead
        // of bouncing every frame through the local :7890 httputil.ReverseProxy hop.
        var streamHostURL = baseURL
        var streamToken = isDirectRemoteStream ? resolvedSessionToken(for: directStreamBase) : token
        if !isDirectRemoteStream,
           isLocalHostLoopback,
           effectiveTarget != nil,
           let direct = platformResolveLocalPebbleDirectEndpoint() {
            streamHostURL = direct.url
            streamToken = direct.token
        }
        let usePebbleDaemonPaths = (streamHostURL.port == 3789)
        let resolvedPreset = Self.desktopPreset(from: remoteSettings.defaultPreset)

        let config = PebbleDesktopConnectionConfig(
            hostURL: streamHostURL,
            token: streamToken,
            target: effectiveTarget,
            preset: resolvedPreset,
            viewOnly: desktopSession.viewOnly,
            videoPath: usePebbleDaemonPaths ? "/api/desktop/v2/video/ws" : "/ws/desktop/v2",
            controlPath: usePebbleDaemonPaths ? "/api/desktop/v2/control/ws" : "/ws/desktop/control",
            audioPath: usePebbleDaemonPaths ? "/api/desktop/v2/audio/ws" : "/ws/desktop/audio",
            stillSnapshotPath: usePebbleDaemonPaths ? "/api/desktop/frame.jpg" : "/api/desktop/frame"
        )
        let proxyFallbackConfig: PebbleDesktopConnectionConfig? = usePebbleDaemonPaths
            ? PebbleDesktopConnectionConfig(
                hostURL: baseURL,
                token: token,
                target: effectiveTarget,
                preset: resolvedPreset,
                viewOnly: desktopSession.viewOnly,
                videoPath: "/ws/desktop/v2",
                controlPath: "/ws/desktop/control",
                audioPath: "/ws/desktop/audio",
                stillSnapshotPath: "/api/desktop/frame"
            )
            : nil

        if !force && desktopSession.isActiveOrConnecting(matching: config, fallback: proxyFallbackConfig) {
            desktopSession.targetFPS = targetFPS
            return
        }

        shouldStayConnected = true
        connectionError = nil
        connectionState = isConnected ? .connected : .connecting
        DesktopStreamPrewarmer.prewarm()

        desktopSession.pointerMode = defaultPointerMode
        desktopSession.virtualCursor.isVisible = (defaultPointerMode == .trackpad)
        desktopSession.keyRemapMode = defaultKeyRemapMode
        desktopSession.targetFPS = targetFPS
        let now = CFAbsoluteTimeGetCurrent()
        connectStartedAt = now
        sessionOpenedAt = now
        firstFrameRecordedForSession = false
        lastNonZeroFrameAt = nil
        ClientDiagnosticsLogger.shared.log(
            "info",
            category: "desktop",
            "desktop_session_open",
            fields: [
                "target": effectiveTarget ?? "local",
                "preset": remoteSettings.defaultPreset,
                "host": streamHostURL.host ?? normalized,
                "port": "\(streamHostURL.port ?? 0)"
            ]
        )
        // Seed instant progressive preview from cached peer thumbnail if available
        let cacheKey = "\(streamHostURL.absoluteString)|\(effectiveTarget ?? "local")"
        if let target = effectiveTarget,
           let thumbData = peerThumbnails[target] ?? peerThumbnails[target.replacingOccurrences(of: "host:", with: "")] {
            desktopSession.seedPreviewImageData(thumbData, forKey: cacheKey)
        }

        let activeTunnelSource: String? = {
            if isDirectRemoteStream { return nil }
            if let src = activeTunnelSourceURL?.trimmingCharacters(in: .whitespacesAndNewlines), !src.isEmpty {
                return src
            }
            return MobileTunnelBridge.isTunnelURL(normalized) ? normalized : nil
        }()
        desktopSession.connect(config: config, fallbackConfig: proxyFallbackConfig, tunnelSourceURL: activeTunnelSource)

        // Run REST metadata syncs concurrently so they never delay the first video frame.
        Task { [weak self] in await self?.refreshInfo() }
        Task { [weak self] in await self?.refreshVault() }
        Task { [weak self] in await self?.refreshMeshPeers() }
        Task { [weak self] in await self?.refreshSettings() }
    }

    func reconnect() {
        connect(force: true)
    }

    func disconnect() {
        if let openedAt = sessionOpenedAt {
            let durationMs = max(0, Int((CFAbsoluteTimeGetCurrent() - openedAt) * 1000))
            ClientDiagnosticsLogger.shared.log(
                "info",
                category: "desktop",
                "desktop_session_close (\(durationMs)ms)",
                fields: [
                    "durationMs": "\(durationMs)",
                    "target": activeDesktopTarget ?? "local"
                ]
            )
            sessionOpenedAt = nil
        }
        connectStartedAt = nil
        firstFrameRecordedForSession = false
        lastNonZeroFrameAt = nil
        lastInputRttLogAt = 0
        lastInputRttWasHigh = false
        shouldStayConnected = false
        wasStreamingBeforeBackground = false
        wasAudioEnabledBeforeBackground = false
        tunnelStartTask?.cancel()
        tunnelStartTask = nil
        if activeTunnelLoopbackURL != nil {
            activeTunnelLoopbackURL = nil
            activeTunnelSourceURL = nil
            Task { await MobileTunnelBridge.stop() }
        }
        if isConnected {
            isConnected = false
        }
        if connectionState != .disconnected {
            connectionState = .disconnected
        }
        if desktopSession.audioEnabled {
            desktopSession.setAudioEnabled(false)
        }
        desktopSession.disconnect()
    }

    /// Cleanly pauses an active Remote Desktop livestream when the app enters background,
    /// the device locks, or the macOS desktop window is hidden/minimized/occluded/asleep,
    /// immediately dropping active host viewer count while keeping the view mounted.
    func pauseDesktopForBackground() {
        guard !wasStreamingBeforeBackground else { return }
        guard shouldStayConnected || isConnected || connectionState == .connecting || desktopSession.isConnected else {
            return
        }
        wasStreamingBeforeBackground = true
        wasAudioEnabledBeforeBackground = desktopSession.audioEnabled
        desktopSession.pauseForBackground()
        if isConnected {
            isConnected = false
        }
        if connectionState != .disconnected {
            connectionState = .disconnected
        }
    }

    /// Smoothly restores a background-paused Remote Desktop livestream when returning to foreground.
    func resumeDesktopFromBackground() {
        guard wasStreamingBeforeBackground else { return }
        wasStreamingBeforeBackground = false
        let restoreAudio = wasAudioEnabledBeforeBackground
        wasAudioEnabledBeforeBackground = false
        guard shouldStayConnected else { return }

        if desktopSession.resumeFromBackground() {
            if connectionState != .connecting {
                connectionState = .connecting
            }
            if restoreAudio && !desktopSession.audioEnabled {
                setRemoteAudioEnabled(true)
            }
        } else if hasConfiguredHost {
            connect(force: true)
            if restoreAudio && !desktopSession.audioEnabled {
                setRemoteAudioEnabled(true)
            }
        }
    }

    /// Configures audio playback before toggling remote desktop audio on touch platforms.
    func setRemoteAudioEnabled(_ enabled: Bool) {
        let now = CFAbsoluteTimeGetCurrent()
        if enabled {
            audioEnableStartedAt = now
            platformConfigureAudioSessionForPlayback()
        }
        desktopSession.setAudioEnabled(enabled)
        if enabled {
            let setupMs = max(0, Int((CFAbsoluteTimeGetCurrent() - now) * 1000))
            ClientDiagnosticsLogger.shared.log(
                setupMs >= 500 ? "warn" : "info",
                category: "desktop",
                "desktop_audio_perf (enabled, setup=\(setupMs)ms)",
                fields: [
                    "state": "enabled",
                    "setupMs": "\(setupMs)",
                    "target": activeDesktopTarget ?? "local"
                ]
            )
        } else if let started = audioEnableStartedAt {
            let activeMs = max(0, Int((now - started) * 1000))
            audioEnableStartedAt = nil
            ClientDiagnosticsLogger.shared.log(
                "info",
                category: "desktop",
                "desktop_audio_perf (muted, active=\(activeMs)ms)",
                fields: [
                    "state": "muted",
                    "activeMs": "\(activeMs)",
                    "target": activeDesktopTarget ?? "local"
                ]
            )
        }
    }

    // MARK: - Settings & Diagnostics API (with Graceful 404 Degradation)

    func refreshSettings() async {
        guard hasConfiguredHost else { return }
        do {
            let fetched: RemoteSettings = try await requestJSON(method: "GET", path: "/api/settings")
            if remoteSettings != fetched {
                remoteSettings = fetched
                persistLocalSettings(fetched)
            }
            if settingsSyncNotice != nil {
                settingsSyncNotice = nil
            }
            self.desktopSession.trackpadSensitivity = min(max(self.trackpadSensitivity, 0.5), 2.5)
            applyLocalPreferencesToSession()
        } catch RemoteClientError.serverError(let code, _) where code == 404 || code == 405 || code == 501 {
            let notice = diagLocalized("apple_settings_host_outdated_local_only", fallback: "Host version is outdated; preferences saved locally only")
            if settingsSyncNotice != notice {
                settingsSyncNotice = notice
            }
        } catch {
            // Keep locally cached preferences silently when host is offline.
        }
    }

    func saveSettings(_ updated: RemoteSettings) async {
        remoteSettings = updated
        persistLocalSettings(updated)
        self.desktopSession.trackpadSensitivity = min(max(self.trackpadSensitivity, 0.5), 2.5)
        applyLocalPreferencesToSession()

        if desktopSession.isConnected {
            desktopSession.setPreset(Self.desktopPreset(from: updated.defaultPreset))
        }

        guard hasConfiguredHost else { return }
        do {
            let confirmed: RemoteSettings = try await requestJSON(
                method: "PATCH",
                path: "/api/settings",
                body: updated,
                timeout: 75
            )
            remoteSettings = confirmed
            settingsSyncNotice = nil
            persistLocalSettings(confirmed)
        } catch RemoteClientError.serverError(let code, _) where code == 404 || code == 405 || code == 501 {
            settingsSyncNotice = diagLocalized("apple_settings_host_outdated_local_only", fallback: "Host version is outdated; preferences saved locally only")
        } catch {
            settingsSyncNotice = diagLocalized("apple_settings_host_offline_local_only", fallback: "Host is not connected; preferences saved locally")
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

    // MARK: - Auto-Update & Client Compatibility

    var effectiveMinClientVersion: String? {
        let candidates = [
            hostInfo?.compat?.minClientVersion,
            updateStatus?.latest?.compat?.minClientVersion,
            clientUpdateInfo?.minClientVersion
        ]
        for raw in candidates {
            let trimmed = raw?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if !trimmed.isEmpty { return trimmed }
        }
        return nil
    }

    var clientCompatibilityWarning: String? {
        guard let minVer = effectiveMinClientVersion else { return nil }
        let current = platformClientShortVersion
        guard isClientBelowMinimumVersion(current: current, minimum: minVer) else { return nil }
        return PebbleI18n.t(
            "updateCompatWarning",
            fallback: "Your app (v\(current)) is older than the minimum compatible version (v\(minVer)). Please update to avoid connection issues."
        )
    }

    var hasActionableClientUpdate: Bool {
        guard let info = clientUpdateInfo else { return false }
        return ClientUpdatePolicy.hasActionableClientUpdate(
            distribution: clientDistribution,
            hasUpdate: info.hasUpdate,
            latestVersion: info.latestVersion
        )
    }

    var showClientUpdateBanner: Bool {
        guard let info = clientUpdateInfo else { return false }
        return ClientUpdatePolicy.shouldShowClientUpdateBanner(
            distribution: clientDistribution,
            hasUpdate: info.hasUpdate,
            latestVersion: info.latestVersion,
            dismissedVersion: dismissedUpdateVersion
        )
    }

    var clientUpdateAction: ClientUpdateAction? {
        ClientUpdatePolicy.updateAction(
            for: clientDistribution,
            infoHTMLURL: clientUpdateInfo?.htmlUrl
        )
    }

    var supportsClientUpdateCheck: Bool {
        ClientUpdatePolicy.supportsClientUpdateCheck(for: clientDistribution)
    }

    var showClientDistributionLinkRow: Bool {
        ClientUpdatePolicy.shouldShowDistributionLinkRow(for: clientDistribution)
    }

    func refreshClientDistribution() async {
        let resolved = await platformResolveClientDistribution()
        if clientDistribution != resolved {
            clientDistribution = resolved
        }
    }

    func dismissClientUpdateBanner() {
        guard let ver = clientUpdateInfo?.latestVersion, !ver.isEmpty else { return }
        dismissedUpdateVersion = ver
        UserDefaults.standard.set(ver, forKey: Self.dismissedUpdateVersionDefaultsKey)
    }

    func checkClientUpdateIfDue() async {
        await refreshClientDistribution()
        switch ClientUpdatePolicy.checkStrategy(for: clientDistribution) {
        case .silentManagedByTestFlight, .disabledForSideload:
            if clientUpdateInfo != nil {
                clientUpdateInfo = nil
            }
            return
        case .appStoreLookup:
            if let cached = loadCachedAppStoreLookup(),
               ClientUpdatePolicy.isLookupCacheFresh(cached, ttl: Self.clientUpdateCheckInterval) {
                applyClientUpdateEvaluation(
                    ClientUpdatePolicy.evaluateAppStoreUpdate(
                        store: cached.snapshot,
                        currentVersion: platformClientShortVersion,
                        minClientVersion: effectiveMinClientVersion ?? "",
                        checkedAt: cached.fetchedAt
                    ),
                    silent: true
                )
                return
            }
        case .directReleaseManifest:
            let last = UserDefaults.standard.object(forKey: Self.lastClientUpdateCheckDefaultsKey) as? Date
            if let last, Date().timeIntervalSince(last) < Self.clientUpdateCheckInterval {
                return
            }
        }
        await checkClientUpdate(silent: true)
    }

    func refreshUpdateStatus() async {
        guard hasConfiguredHost else {
            if updateStatus != nil { updateStatus = nil }
            return
        }
        do {
            let st: UpdateStatus = try await requestJSON(method: "GET", path: "/api/update/status")
            if updateStatus != st {
                updateStatus = st
            }
            if !updateSupported {
                updateSupported = true
            }
        } catch RemoteClientError.serverError(let code, _) where code == 404 || code == 405 || code == 501 {
            if updateStatus != nil { updateStatus = nil }
            if updateSupported { updateSupported = false }
        } catch {
            // Retain last known update status when temporarily unreachable.
        }
    }

    func checkForUpdates() async {
        guard hasConfiguredHost else { return }
        updateChecking = true
        defer { updateChecking = false }
        do {
            let st: UpdateStatus = try await requestJSON(method: "POST", path: "/api/update/check", body: [String: String]())
            updateStatus = st
            updateSupported = true
        } catch RemoteClientError.serverError(let code, _) where code == 404 || code == 405 || code == 501 {
            updateSupported = false
        } catch let err as RemoteClientError {
            if var cur = updateStatus {
                cur.state = "error"
                cur.error = err.localizedDescription
                cur.errorCode = "network_error"
                updateStatus = cur
            }
        } catch {}
    }

    func applyUpdate() async {
        guard hasConfiguredHost else { return }
        do {
            let st: UpdateStatus = try await requestJSON(method: "POST", path: "/api/update/apply", body: [String: String]())
            updateStatus = st
        } catch let err as RemoteClientError {
            if var cur = updateStatus {
                cur.state = "error"
                cur.error = err.localizedDescription
                cur.errorCode = "apply_failed"
                updateStatus = cur
            }
        } catch {}
    }

    func cancelUpdate() async {
        guard hasConfiguredHost else { return }
        do {
            let st: UpdateStatus = try await requestJSON(method: "POST", path: "/api/update/cancel", body: [String: String]())
            updateStatus = st
        } catch {}
    }

    func updateUpdateConfig(
        autoCheck: Bool? = nil,
        autoApply: Bool? = nil,
        autoFollowPeers: Bool? = nil,
        channel: String? = nil,
        interval: String? = nil
    ) async {
        guard hasConfiguredHost else { return }
        let patch = UpdateConfigPatch(
            autoCheck: autoCheck,
            autoApply: autoApply,
            autoFollowPeers: autoFollowPeers,
            channel: channel,
            interval: interval
        )
        guard !patch.isEmpty else { return }
        do {
            let st: UpdateStatus = try await requestJSON(method: "PATCH", path: "/api/update/config", body: patch)
            updateStatus = st
            updateSupported = true
        } catch RemoteClientError.serverError(let code, _) where code == 404 || code == 405 || code == 501 {
            updateSupported = false
        } catch {}
    }

    func checkClientUpdate(silent: Bool = false) async {
        clientUpdateChecking = true
        defer { clientUpdateChecking = false }

        await refreshClientDistribution()
        let strategy = ClientUpdatePolicy.checkStrategy(for: clientDistribution)

        switch strategy {
        case .silentManagedByTestFlight, .disabledForSideload:
            // Never query GitHub/update-manifest or prompt an App Store redirect on TestFlight,
            // App Review sandbox, or Xcode/sideload builds.
            if clientUpdateInfo != nil {
                clientUpdateInfo = nil
            }
            return

        case .appStoreLookup:
            await checkAppStoreClientUpdate(silent: silent)
            return

        case .directReleaseManifest:
            let preferredChannel = updateStatus?.config.channel ?? "stable"
            let resolved = await fetchLatestClientRelease(preferredChannel: preferredChannel)
            UserDefaults.standard.set(Date(), forKey: Self.lastClientUpdateCheckDefaultsKey)

            guard let release = resolved else {
                if !silent {
                    clientUpdateInfo = ClientUpdateInfo(
                        latestVersion: "",
                        minClientVersion: effectiveMinClientVersion ?? "",
                        hasUpdate: false,
                        requiresUpgrade: false,
                        notes: "",
                        htmlUrl: platformReleasesURL.absoluteString,
                        checkedAt: Date(),
                        error: PebbleI18n.t("updateErrNetwork", fallback: "Unable to reach update server.")
                    )
                }
                return
            }

            let eval = ClientUpdatePolicy.evaluateDirectReleaseUpdate(
                latestVersion: release.version,
                minClientVersion: release.compat?.minClientVersion ?? "",
                notes: release.notes,
                htmlUrl: release.htmlUrl,
                currentVersion: platformClientShortVersion
            )
            applyClientUpdateEvaluation(eval, silent: silent)
        }
    }

    private func checkAppStoreClientUpdate(silent: Bool) async {
        let current = platformClientShortVersion
        let minVer = effectiveMinClientVersion ?? ""

        if silent,
           let cached = loadCachedAppStoreLookup(),
           ClientUpdatePolicy.isLookupCacheFresh(cached, ttl: Self.clientUpdateCheckInterval) {
            let eval = ClientUpdatePolicy.evaluateAppStoreUpdate(
                store: cached.snapshot,
                currentVersion: current,
                minClientVersion: minVer,
                checkedAt: cached.fetchedAt
            )
            applyClientUpdateEvaluation(eval, silent: true)
            return
        }

        let fetched = await fetchAppStoreLookup()
        let now = Date()
        UserDefaults.standard.set(now, forKey: Self.lastClientUpdateCheckDefaultsKey)

        guard let store = fetched else {
            if silent {
                if let cached = loadCachedAppStoreLookup() {
                    let eval = ClientUpdatePolicy.evaluateAppStoreUpdate(
                        store: cached.snapshot,
                        currentVersion: current,
                        minClientVersion: minVer,
                        checkedAt: cached.fetchedAt
                    )
                    applyClientUpdateEvaluation(eval, silent: true)
                }
            } else {
                clientUpdateInfo = ClientUpdateInfo(
                    latestVersion: "",
                    minClientVersion: minVer,
                    hasUpdate: false,
                    requiresUpgrade: !minVer.isEmpty && isClientBelowMinimumVersion(current: current, minimum: minVer),
                    notes: "",
                    htmlUrl: platformAppStoreURL.absoluteString,
                    checkedAt: now,
                    error: PebbleI18n.t("updateErrNetwork", fallback: "Unable to reach update server.")
                )
            }
            return
        }

        saveCachedAppStoreLookup(
            CachedAppStoreLookup(
                version: store.version,
                trackViewUrl: store.trackViewUrl,
                releaseNotes: store.releaseNotes,
                fetchedAt: now
            )
        )
        let eval = ClientUpdatePolicy.evaluateAppStoreUpdate(
            store: store,
            currentVersion: current,
            minClientVersion: minVer,
            checkedAt: now
        )
        applyClientUpdateEvaluation(eval, silent: silent)
    }

    private func applyClientUpdateEvaluation(_ eval: ClientUpdateEvaluation, silent: Bool) {
        let next = ClientUpdateInfo(
            latestVersion: eval.latestVersion,
            minClientVersion: eval.minClientVersion,
            hasUpdate: eval.hasUpdate,
            requiresUpgrade: eval.requiresUpgrade,
            notes: eval.notes,
            htmlUrl: eval.htmlUrl,
            checkedAt: eval.checkedAt,
            error: nil
        )
        let unchanged = clientUpdateInfo?.latestVersion == next.latestVersion
            && clientUpdateInfo?.minClientVersion == next.minClientVersion
            && clientUpdateInfo?.hasUpdate == next.hasUpdate
            && clientUpdateInfo?.requiresUpgrade == next.requiresUpgrade
            && clientUpdateInfo?.htmlUrl == next.htmlUrl
            && clientUpdateInfo?.error == nil
        if !unchanged || !silent {
            clientUpdateInfo = next
        }
    }

    private func loadCachedAppStoreLookup() -> CachedAppStoreLookup? {
        guard let data = UserDefaults.standard.data(forKey: Self.appStoreLookupCacheDefaultsKey) else {
            return nil
        }
        return try? Self.decodeJSON(CachedAppStoreLookup.self, from: data)
    }

    private func saveCachedAppStoreLookup(_ cached: CachedAppStoreLookup) {
        if let data = try? Self.encodeJSON(cached) {
            UserDefaults.standard.set(data, forKey: Self.appStoreLookupCacheDefaultsKey)
        }
    }

    private func fetchAppStoreLookup() async -> AppStoreLookupSnapshot? {
        var req = URLRequest(url: platformITunesLookupURL)
        req.timeoutInterval = 10
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        guard let (data, response) = try? await session.data(for: req),
              let http = response as? HTTPURLResponse,
              (200..<300).contains(http.statusCode) else {
            return nil
        }
        return ClientUpdatePolicy.parseAppStoreLookup(data: data)
    }

    private func fetchLatestClientRelease(preferredChannel: String) async -> UpdateReleaseInfo? {
        // 1. Primary: static update.json on the update-manifest branch (matches Go backend checker).
        var manifestReq = URLRequest(url: platformUpdateManifestURL)
        manifestReq.timeoutInterval = 10
        manifestReq.setValue("application/json", forHTTPHeaderField: "Accept")
        if let (data, response) = try? await session.data(for: manifestReq),
           let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode),
           let manifest = try? Self.decodeJSON(UpdateManifestPayload.self, from: data),
           let release = manifest.resolvedRelease(preferredChannel: preferredChannel) {
            return release
        }

        // 2. Fallback: GitHub Releases latest API (matches Go backend checker fallback).
        var apiReq = URLRequest(url: platformGitHubLatestReleaseURL)
        apiReq.timeoutInterval = 10
        apiReq.setValue("application/vnd.github+json", forHTTPHeaderField: "Accept")
        if let (data, response) = try? await session.data(for: apiReq),
           let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode),
           let payload = try? Self.decodeJSON(GitHubLatestReleasePayload.self, from: data),
           let release = payload.toReleaseInfo() {
            return release
        }

        return nil
    }

    func fetchDesktopPermissions(target: String = "local") async throws -> PebbleDesktopPermissionsResponse {
        let encodedTarget = target.addingPercentEncoding(withAllowedCharacters: .urlQueryAllowed) ?? "local"
        return try await requestJSON(method: "GET", path: "/api/desktop/permissions?target=\(encodedTarget)")
    }

    func requestDesktopPermission(
        target: String = "local",
        permission: String,
        openSettings: Bool,
        reset: Bool = false
    ) async throws -> PebbleDesktopPermissionRequestResult {
        if let info = hostInfo, !info.isMacOSHost {
            return PebbleDesktopPermissionRequestResult(ok: true, notRequired: true)
        }
        let body = PebbleDesktopPermissionRequestPayload(
            target: target,
            permission: permission,
            openSettings: openSettings,
            reset: reset
        )
        let resp: PebbleDesktopPermissionRequestResult = try await requestJSON(
            method: "POST",
            path: "/api/desktop/permissions/request",
            body: body
        )
        return resp
    }

    func requestHostPermission(_ permission: String) async throws {
        _ = try await requestDesktopPermission(target: "local", permission: permission, openSettings: true, reset: false)
        await refreshInfo()
    }

    private func persistLocalSettings(_ settings: RemoteSettings) {
        if let data = try? Self.encodeJSON(settings) {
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
        let start = CFAbsoluteTimeGetCurrent()
        do {
            let info: HostInfo
            do {
                info = try await requestJSON(method: "GET", path: "/api/info")
            } catch RemoteClientError.serverError(let code, _) where code == 404 || code == 405 || code == 501 {
                if let fallbackInfo = await fetchPebbleDaemonFallbackInfo() {
                    info = fallbackInfo
                } else {
                    throw RemoteClientError.serverError(statusCode: code, message: "")
                }
            }
            let elapsedMs = max(0, Int((CFAbsoluteTimeGetCurrent() - start) * 1000))
            ClientDiagnosticsLogger.shared.log(
                elapsedMs >= 1500 ? "warn" : "info",
                category: "perf",
                "host_connect_perf (\(elapsedMs)ms)",
                fields: [
                    "connectMs": "\(elapsedMs)",
                    "host": info.hostname.isEmpty ? hostURLString : info.hostname,
                    "status": "ok"
                ]
            )
            if hostInfo != info {
                hostInfo = info
            }
            if displays != info.displays {
                displays = info.displays
            }
            upgradeLegacyHostAddressIfNeeded()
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
        } catch {
            let elapsedMs = max(0, Int((CFAbsoluteTimeGetCurrent() - start) * 1000))
            ClientDiagnosticsLogger.shared.log(
                "warn",
                category: "perf",
                "host_connect_perf failed (\(elapsedMs)ms)",
                fields: [
                    "connectMs": "\(elapsedMs)",
                    "host": hostURLString,
                    "status": "error",
                    "err": String(error.localizedDescription.prefix(160))
                ]
            )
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
        return try await requestJSON(method: "GET", path: "/api/vault/items/\(escaped)/totp", timeout: 75)
    }

    func revealVaultItem(id: String) async throws -> VaultRevealedItem {
        struct EmptyBody: Encodable {}
        let escaped = id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id
        return try await requestJSON(
            method: "POST",
            path: "/api/vault/items/\(escaped)/reveal",
            body: EmptyBody(),
            timeout: 75
        )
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
        let wrapper: ExecuteWrapper = try await requestJSON(
            method: "POST",
            path: "/api/autofill/execute",
            body: body,
            timeout: 75
        )
        Task { [weak self] in
            await self?.refreshAudit()
        }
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

    var currentMeshID: String {
        if let infoMesh = hostInfo?.meshId.trimmingCharacters(in: .whitespacesAndNewlines), !infoMesh.isEmpty {
            return infoMesh
        }
        if let mid = activeInvite?.meshId.trimmingCharacters(in: .whitespacesAndNewlines), !mid.isEmpty {
            return mid
        }
        return ""
    }

    var currentMeshSize: Int {
        guard hasConfiguredHost else { return 1 }
        // Count unique known peers + self (at least 2 when connected to a remote host or paired with peers).
        let peerCount = max(meshPeers.count, pairedPeers.count)
        if peerCount > 1 {
            return peerCount
        }
        return isLocalHostLoopback ? max(1, peerCount + 1) : max(2, peerCount + 1)
    }

    func currentPairingNodeContext() -> PebblePairingNodeContext {
        let remotePeers = max(0, max(meshPeers.count, pairedPeers.count) - (isLocalHostLoopback ? 0 : 1))
        let linked: Bool? = hostInfo != nil ? hostInfo!.pebbleLinked : nil
        return PebblePairingNodeContext(
            peerId: hostInfo?.nodeId ?? "",
            meshId: currentMeshID,
            meshName: hostInfo?.meshName.isEmpty == false ? hostInfo!.meshName : (hostInfo?.hostname ?? ""),
            meshSize: currentMeshSize,
            peerCount: remotePeers,
            pebbleLinked: linked,
            hostUrl: controlPlaneHostURL
        )
    }

    func createMeshInvite(pullEnroll: Bool = false) async throws -> MeshInvite {
        struct InviteWrapper: Decodable {
            var invite: MeshInvite
        }
        struct InviteBody: Encodable {
            var pullEnroll: Bool
        }
        let wrapper: InviteWrapper
        if pullEnroll {
            wrapper = try await requestJSON(method: "POST", path: "/api/mesh/invites", body: InviteBody(pullEnroll: true))
        } else {
            wrapper = try await requestJSON(method: "POST", path: "/api/mesh/invites")
            activeInvite = wrapper.invite
        }
        return wrapper.invite
    }

    /// Pulls a standalone computer into this device's existing Mesh network by minting a single-use
    /// pull-enroll invite on the current Mesh and requesting approval on the scanned computer.
    func pullHostIntoCurrentMesh(_ parsed: ParsedPairingURI, allowReplaceNonEmptyMesh: Bool = false) async throws -> MeshJoinBootstrap {
        let targetBase = Self.normalizeBaseURL(parsed.hostUrl)
        let localCtx = currentPairingNodeContext()
        let targetCtx = PebblePairingNodeContext(
            peerId: parsed.peerId,
            meshId: parsed.meshId,
            meshName: parsed.hostname,
            meshSize: parsed.meshSize,
            peerCount: parsed.peerCount ?? max(0, parsed.meshSize - 1),
            pebbleLinked: parsed.pebbleLinked,
            hostUrl: targetBase
        )
        try PebblePairingPreflight.checkPullEnroll(
            local: localCtx,
            target: targetCtx,
            options: PebblePullPreflightOptions(allowReplaceNonEmptyMesh: allowReplaceNonEmptyMesh)
        )

        let effectiveTargetBase = try await resolveEffectiveBaseURL(for: targetBase, token: parsed.token)
        guard !effectiveTargetBase.isEmpty, let joinURL = URL(string: effectiveTargetBase + "/api/mesh/join") else {
            throw RemoteClientError.invalidURL(parsed.hostUrl)
        }

        let pullInvite = try await createMeshInvite(pullEnroll: true)
        let myMeshName = hostInfo?.hostname.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty == false
            ? hostInfo!.hostname
            : (savedHosts.first(where: { $0.url.lowercased() == hostURLString.lowercased() })?.displayName ?? "Pebble Mesh")

        struct PullJoinRequest: Encodable {
            var inviteId: String
            var token: String
            var deviceName: String
            var os: String
            var arch: String
            var peerId: String
            var direction: String
            var targetMeshId: String
            var targetMeshName: String
            var targetHostUrl: String
            var targetInviteUri: String
        }
        struct JoinOrPollResponse: Decodable {
            var status: String?
            var requestId: String?
            var sasCode: String?
            var pollNonce: String?
            var bootstrap: MeshJoinBootstrap?
        }

        let payload = PullJoinRequest(
            inviteId: parsed.inviteId,
            token: parsed.token,
            deviceName: Self.localDeviceName(),
            os: Self.localOSName(),
            arch: Self.localArchName(),
            peerId: Self.localPeerID(),
            direction: "pull",
            targetMeshId: pullInvite.meshId,
            targetMeshName: myMeshName,
            targetHostUrl: pullInvite.hostUrl,
            targetInviteUri: pullInvite.uri
        )

        var req = URLRequest(url: joinURL)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        req.httpBody = try Self.encodeJSON(payload)

        pendingPairingSASCode = nil
        defer { pendingPairingSASCode = nil }

        let initial: JoinOrPollResponse = try await executeRequest(req)
        let bootstrap: MeshJoinBootstrap
        if initial.status?.lowercased() == "pending",
           let requestId = initial.requestId, !requestId.isEmpty {
            guard let pollNonce = initial.pollNonce, !pollNonce.isEmpty else {
                throw RemoteClientError.invalidResponse
            }
            if let sas = initial.sasCode, !sas.isEmpty {
                pendingPairingSASCode = sas
                pairingStatusMessage = "Confirm on computer (code: \(sas))"
            } else {
                pairingStatusMessage = "Waiting for approval..."
            }
            bootstrap = try await pollJoinRequestApproval(
                hostBaseURL: effectiveTargetBase,
                requestId: requestId,
                pollNonce: pollNonce
            )
        } else if let direct = initial.bootstrap {
            bootstrap = direct
        } else {
            throw RemoteClientError.invalidResponse
        }

        let pulledLabel = !bootstrap.inviterName.isEmpty
            ? bootstrap.inviterName
            : (!parsed.hostname.isEmpty ? parsed.hostname : targetBase)
        upsertSavedHost(url: targetBase, name: pulledLabel)
        if !bootstrap.sessionToken.isEmpty {
            keychain.saveSessionToken(bootstrap.sessionToken, for: targetBase)
        }
        pairingStatusMessage = "Added \(pulledLabel) to Mesh"

        Task { [weak self] in
            guard let self else { return }
            await self.refreshMeshPeers()
        }
        return bootstrap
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
        let parsed: ParsedPairingURI
        var candidateLinks: [String] = []
        if let v1 = ParsedPairingURI.parse(uri) {
            parsed = v1
        } else if let invite = ParsedMeshInviteURI.parse(uri) {
            candidateLinks = MobileTunnelBridge.buildCandidateLinks(from: invite)
            guard let preferred = MobileTunnelBridge.preferredHostURL(from: invite) ?? candidateLinks.first else {
                throw RemoteClientError.invalidURL(uri)
            }
            parsed = ParsedPairingURI(
                rawURI: uri,
                hostUrl: preferred,
                token: invite.enrollToken,
                peerId: invite.peerId,
                hostname: invite.name,
                inviteId: "",
                meshId: invite.meshId,
                meshSize: invite.meshSize
            )
        } else {
            throw RemoteClientError.invalidURL(uri)
        }

        let targetBase = Self.normalizeBaseURL(parsed.hostUrl)
        let effectiveTargetBase: String
        let persistedTargetBase: String
        if MobileTunnelBridge.isTunnelURL(targetBase) {
            let tunnelCandidates = candidateLinks.filter { MobileTunnelBridge.isTunnelURL($0) }
            if tunnelCandidates.count > 1 {
                let isCellularOnly = DesktopNetworkPathMonitor.shared.isCellularOnly
                let endpoint = try await MobileTunnelBridge.startRace(
                    candidates: tunnelCandidates.map { (link: $0, token: parsed.token) },
                    defaultToken: parsed.token,
                    directTimeoutMs: PebbleTunnelRetryPolicy.defaultMobileDirectTimeoutMs,
                    staggerMs: Int(PebbleEndpointRacer.defaultLanStaggerMs),
                    onCellular: isCellularOnly,
                    probePath: "/api/health"
                )
                let matched = Self.normalizeBaseURL(endpoint.matchedLink)
                if !matched.isEmpty {
                    PebbleMeshHintStore.shared.saveEntryHints(tunnelCandidates, forKey: matched.lowercased())
                    PebbleMeshHintStore.shared.promoteEntryHint(matched, forKey: matched.lowercased())
                }
                activeTunnelSourceURL = matched
                activeTunnelLoopbackURL = Self.normalizeBaseURL(endpoint.localURL.absoluteString)
                effectiveTargetBase = activeTunnelLoopbackURL ?? endpoint.localURL.absoluteString
                persistedTargetBase = activeTunnelSourceURL ?? targetBase
            } else {
                effectiveTargetBase = try await resolveEffectiveBaseURL(for: targetBase, token: parsed.token)
                persistedTargetBase = targetBase
            }
        } else {
            effectiveTargetBase = targetBase
            persistedTargetBase = targetBase
        }
        guard !effectiveTargetBase.isEmpty, let joinURL = URL(string: effectiveTargetBase + "/api/mesh/join") else {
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
        req.httpBody = try Self.encodeJSON(payload)

        pendingPairingSASCode = nil
        defer { pendingPairingSASCode = nil }

        let initial: JoinOrPollResponse = try await executeRequest(req)
        let bootstrap: MeshJoinBootstrap
        if initial.status?.lowercased() == "pending",
           let requestId = initial.requestId, !requestId.isEmpty {
            guard let pollNonce = initial.pollNonce, !pollNonce.isEmpty else {
                throw RemoteClientError.invalidResponse
            }
            if let sas = initial.sasCode, !sas.isEmpty {
                pendingPairingSASCode = sas
                pairingStatusMessage = "Confirm on computer (code: \(sas))"
            } else {
                pairingStatusMessage = "Waiting for approval..."
            }
            bootstrap = try await pollJoinRequestApproval(
                hostBaseURL: effectiveTargetBase,
                requestId: requestId,
                pollNonce: pollNonce
            )
        } else if let direct = initial.bootstrap {
            bootstrap = direct
        } else {
            throw RemoteClientError.invalidResponse
        }

        // Validate bootstrap.hostUrl matches the scanned QR hostUrl when direct HTTP was used.
        if !MobileTunnelBridge.isTunnelURL(persistedTargetBase),
           !bootstrap.hostUrl.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            let returnedHost = Self.normalizeBaseURL(bootstrap.hostUrl)
            if returnedHost.lowercased() != targetBase.lowercased() {
                throw RemoteClientError.serverError(statusCode: 400, message: "Host URL mismatch in pairing bootstrap")
            }
        }

        let resolvedHost = persistedTargetBase
        let inviterLabel = !bootstrap.inviterName.isEmpty
            ? bootstrap.inviterName
            : (!parsed.hostname.isEmpty ? parsed.hostname : resolvedHost)

        hostURLString = resolvedHost
        activeDesktopTarget = nil
        activeComputerName = nil
        isUnauthorized = false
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
            guard let self else { return }
            async let vault: Void = self.refreshVault()
            async let peers: Void = self.refreshMeshPeers()
            async let settings: Void = self.refreshSettings()
            _ = await (vault, peers, settings)
        }
        return bootstrap
    }

    /// Initiates a real Pebble Mesh LAN pairing flow (6-digit SAS code + mandatory Host confirmation & OS auth)
    /// against a LAN-discovered peer. Never enters the main app until the host explicitly approves.
    func joinDiscoveredLANPeer(_ peer: FastLANDiscoveredPeer) async throws -> MeshJoinBootstrap {
        let primaryURL = Self.normalizeBaseURL(peer.urlString)
        guard !primaryURL.isEmpty else {
            throw RemoteClientError.invalidURL(peer.urlString)
        }

        var candidates: [String] = []
        if !peer.host.isEmpty {
            let desktopPortURL = Self.normalizeBaseURL("http://\(peer.host):7890")
            if !desktopPortURL.isEmpty {
                candidates.append(desktopPortURL)
            }
        }
        if !candidates.contains(where: { $0.lowercased() == primaryURL.lowercased() }) {
            candidates.append(primaryURL)
        }
        for alt in peer.alternateURLs {
            let norm = Self.normalizeBaseURL(alt)
            if !norm.isEmpty && !candidates.contains(where: { $0.lowercased() == norm.lowercased() }) {
                candidates.append(norm)
            }
        }

        let targetBase: String
        if candidates.count > 1,
           let healthy = await raceHealthyDesktopEndpoint(candidates: candidates, timeout: 1.5) {
            targetBase = healthy
        } else {
            targetBase = candidates.first ?? primaryURL
        }

        return try await joinLANHostURL(targetBase, displayName: peer.displayName)
    }

    /// Initiates a LAN Mesh join (`POST /api/mesh/lan-join`) requiring 6-digit SAS verification
    /// and mandatory Host-side approval + OS authentication.
    func joinLANHostURL(_ rawURL: String, displayName: String? = nil) async throws -> MeshJoinBootstrap {
        let targetBase = Self.normalizeBaseURL(rawURL)
        guard !targetBase.isEmpty, let joinURL = URL(string: targetBase + "/api/mesh/lan-join") else {
            throw RemoteClientError.invalidURL(rawURL)
        }

        struct LANJoinRequest: Encodable {
            var deviceName: String
            var os: String
            var arch: String
            var peerId: String
        }
        struct LANJoinResponse: Decodable {
            var status: String?
            var requestId: String?
            var sasCode: String?
            var pollNonce: String?
            var inviterName: String?
            var bootstrap: MeshJoinBootstrap?
        }

        let payload = LANJoinRequest(
            deviceName: Self.localDeviceName(),
            os: Self.localOSName(),
            arch: Self.localArchName(),
            peerId: Self.localPeerID()
        )

        var req = URLRequest(url: joinURL)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        req.httpBody = try Self.encodeJSON(payload)

        pendingPairingSASCode = nil
        pendingPairingHostName = displayName
        defer {
            pendingPairingSASCode = nil
            pendingPairingHostName = nil
        }

        let initial: LANJoinResponse = try await executeRequest(req)
        let bootstrap: MeshJoinBootstrap
        if initial.status?.lowercased() == "pending",
           let requestId = initial.requestId, !requestId.isEmpty {
            guard let pollNonce = initial.pollNonce, !pollNonce.isEmpty else {
                throw RemoteClientError.invalidResponse
            }
            if let hostName = initial.inviterName, !hostName.isEmpty {
                pendingPairingHostName = hostName
            }
            if let sas = initial.sasCode, !sas.isEmpty {
                pendingPairingSASCode = sas
                pairingStatusMessage = "Confirm on computer (code: \(sas))"
            } else {
                pairingStatusMessage = "Waiting for approval..."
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

        let inviterLabel = !bootstrap.inviterName.isEmpty
            ? bootstrap.inviterName
            : ((displayName?.isEmpty == false) ? displayName! : targetBase)

        hostURLString = targetBase
        activeDesktopTarget = nil
        activeComputerName = nil
        isUnauthorized = false
        UserDefaults.standard.set(targetBase, forKey: Self.hostURLDefaultsKey)
        upsertSavedHost(url: targetBase, name: inviterLabel)

        if !bootstrap.sessionToken.isEmpty {
            keychain.saveSessionToken(bootstrap.sessionToken, for: targetBase)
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

    /// Starts/verifies the bundled local macOS host daemon and connects to it as this computer's Mesh Host.
    func connectToLocalHostDaemon() async throws {
        let result = await platformEnsureLocalDaemonRunning()
        guard let url = result.url, !url.isEmpty else {
            throw RemoteClientError.serverError(
                statusCode: 503,
                message: result.error ?? "Local Pebble Remote Desktop host daemon failed to start."
            )
        }
        let normalized = Self.normalizeBaseURL(url)
        setHostURL(normalized, displayName: Self.localDeviceName(), token: result.token)
        await refreshInfo()
        await refreshMeshPeers()
        await refreshVault()
        await refreshSettings()
        connect()
    }

    /// Links this computer's local host daemon to an existing same-machine Pebble Mesh (explicit user action, no SAS/OS auth).
    func connectToLocalLinkedPebbleMesh() async throws {
        let result = await platformLinkLocalPebbleMesh()
        guard let url = result.url, !url.isEmpty else {
            throw RemoteClientError.serverError(
                statusCode: 503,
                message: result.error ?? "Failed to link with this computer's Pebble Mesh."
            )
        }
        let normalized = Self.normalizeBaseURL(url)
        setHostURL(normalized, displayName: Self.localDeviceName(), token: result.token)
        await refreshInfo()
        await refreshMeshPeers()
        await refreshVault()
        await refreshSettings()
        connect()
    }

    /// Refreshes the local loopback host daemon session token and reconnects without requiring QR re-pairing.
    func reconnectLocalHost() async {
        do {
            try await connectToLocalHostDaemon()
        } catch {
            connectionError = error.localizedDescription
        }
    }

    /// Verifies a manually provided host URL + session token before saving and entering the main UI.
    func verifyAndConnectWithToken(url rawURL: String, displayName: String? = nil, token: String) async throws {
        let targetBase = Self.normalizeBaseURL(rawURL)
        guard !targetBase.isEmpty, let infoURL = URL(string: targetBase + "/api/info") else {
            throw RemoteClientError.invalidURL(rawURL)
        }
        var req = URLRequest(url: infoURL)
        req.httpMethod = "GET"
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        let info: HostInfo = try await executeRequest(req)
        let resolvedName = (displayName?.isEmpty == false) ? displayName! : info.hostname
        setHostURL(targetBase, displayName: resolvedName, token: token)
        hostInfo = info
        connect()
        Task { [weak self] in
            await self?.refreshVault()
            await self?.refreshMeshPeers()
            await self?.refreshSettings()
        }
    }

    static func isLoopbackURLString(_ raw: String) -> Bool {
        guard let host = URL(string: normalizeBaseURL(raw))?.host?.lowercased() else { return false }
        return host == "127.0.0.1" || host == "localhost" || host == "::1"
    }

    var isLocalHostLoopback: Bool {
        Self.isLoopbackURLString(hostURLString)
    }

    func refreshPendingHostJoinRequests() async {
        guard hasConfiguredHost, isLocalHostLoopback else {
            if !pendingHostJoinRequests.isEmpty {
                pendingHostJoinRequests = []
            }
            return
        }
        struct ListResp: Decodable {
            var requests: [PendingHostJoinRequest]?
        }
        do {
            let resp: ListResp = try await requestJSON(method: "GET", path: "/api/mesh/join-requests")
            let next = (resp.requests ?? []).filter { $0.status == "pending" }
            if pendingHostJoinRequests != next {
                pendingHostJoinRequests = next
            }
        } catch {
            // Ignore when non-host or daemon restarting.
        }
    }

    private struct JoinRequestActionResponse: Decodable {
        var ok: Bool?
        var status: String?
        var requestId: String?
    }

    private func isStaleJoinRequestError(_ error: Error) -> Bool {
        if case let RemoteClientError.serverError(statusCode, message) = error {
            if statusCode == 404 || statusCode == 409 {
                return true
            }
            let lower = message.lowercased()
            if lower.contains("join request not found") || lower.contains("no longer pending") || lower.contains("join request already") {
                return true
            }
        }
        return false
    }

    func expireHostJoinRequest(_ requestID: String) {
        pendingHostJoinRequests.removeAll { $0.id == requestID }
    }

    func approveHostJoinRequest(_ requestID: String) async throws {
        let escaped = requestID.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? requestID
        do {
            let _: JoinRequestActionResponse = try await requestJSON(
                method: "POST",
                path: "/api/mesh/join-requests/\(escaped)/approve",
                timeout: 75
            )
            pendingHostJoinRequests.removeAll { $0.id == requestID }
            await refreshMeshPeers()
        } catch {
            if isStaleJoinRequestError(error) {
                pendingHostJoinRequests.removeAll { $0.id == requestID }
                return
            }
            throw error
        }
    }

    func rejectHostJoinRequest(_ requestID: String) async throws {
        let escaped = requestID.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? requestID
        do {
            let _: JoinRequestActionResponse = try await requestJSON(method: "POST", path: "/api/mesh/join-requests/\(escaped)/reject")
            pendingHostJoinRequests.removeAll { $0.id == requestID }
        } catch {
            if isStaleJoinRequestError(error) {
                pendingHostJoinRequests.removeAll { $0.id == requestID }
                return
            }
            throw error
        }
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
        var retryDelayNs = pollJoinRetryDelayNanoseconds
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
                if retryDelayNs > 0 {
                    try await Task.sleep(nanoseconds: retryDelayNs)
                    retryDelayNs = min(1_000_000_000, retryDelayNs * 2)
                }
            }
        }
        throw RemoteClientError.serverError(statusCode: 408, message: "Pairing confirmation timed out")
    }

    func refreshMeshPeers() async {
        guard hasConfiguredHost else { return }
        struct PeersListResponse: Decodable {
            var peers: [MeshPeer]?
            var degraded: Bool?
            var pebbleDaemonUnreachable: Bool?
            var syncError: String?
        }
        var resolvedPeers: [MeshPeer] = []
        var primarySucceeded = false
        var primaryDegraded = false
        var primarySyncError: String?
        var lastError: Error?
        do {
            let resp: PeersListResponse = try await requestJSON(method: "GET", path: "/api/mesh/peers")
            resolvedPeers = resp.peers ?? []
            primarySucceeded = true
            let trimmedError = resp.syncError?.trimmingCharacters(in: .whitespacesAndNewlines)
            primarySyncError = (trimmedError?.isEmpty == false) ? trimmedError : nil
            primaryDegraded = (resp.degraded == true)
                || (resp.pebbleDaemonUnreachable == true)
                || (primarySyncError != nil)
        } catch {
            lastError = error
            // Fall through to Pebble Bot native mesh endpoints (/api/cluster/status + /api/bootstrap).
        }

        // If /api/mesh/peers failed (e.g. 503 when host-daemon is unreachable or direct connection
        // to Pebble Bot :3789), returned degraded data, or returned no computers, hydrate the
        // full Pebble Mesh peer list from Pebble Bot's native cluster/bootstrap endpoints.
        var fallbackSucceeded = false
        if !primarySucceeded || primaryDegraded || Self.deduplicatedComputerPeers(resolvedPeers).isEmpty {
            let (fallbackPeers, ok) = await fetchPebbleDaemonMeshPeersWithStatus()
            fallbackSucceeded = ok
            if !fallbackPeers.isEmpty {
                resolvedPeers = fallbackPeers
            }
        }

        let nextPeersError: String?
        if fallbackSucceeded || (primarySucceeded && !primaryDegraded) {
            nextPeersError = nil
        } else if primaryDegraded {
            nextPeersError = primarySyncError ?? lastError?.localizedDescription ?? "Unable to sync mesh peers from host."
        } else if let lastError {
            nextPeersError = lastError.localizedDescription
        } else {
            nextPeersError = "Unable to sync mesh peers from host."
        }
        if meshPeersSyncError != nextPeersError {
            meshPeersSyncError = nextPeersError
        }

        if !resolvedPeers.isEmpty {
            applyPairedPeers(resolvedPeers)
            Task { [weak self] in
                await self?.probeMeshComputerReachability()
            }
        } else if (!primarySucceeded || primaryDegraded) && !fallbackSucceeded && !meshPeers.isEmpty {
            if !primarySucceeded && !isUnauthorized, await attemptUnreachableControlPlaneFailover() {
                return
            }
            // Only mark peers offline if control-plane failover did NOT recover and the host is
            // genuinely unreachable rather than mid-failover on a single-host 401.
            if isUnauthorized || unauthorizedHostURLs.isEmpty {
                meshPeers = Self.markPeersOffline(meshPeers)
            }
        }
    }

    /// Fallback host-info loader when connected directly to a Pebble Bot host-daemon (:3789)
    /// that exposes `/api/bootstrap` or `/api/health` instead of `/api/info`.
    private func fetchPebbleDaemonFallbackInfo() async -> HostInfo? {
        for path in ["/api/bootstrap", "/api/health"] {
            guard let obj = await fetchRawJSONObject(path: path) else { continue }
            let hostname = (obj["hostname"] as? String)
                ?? (obj["hostName"] as? String)
                ?? (obj["name"] as? String)
                ?? ((obj["self"] as? [String: Any])?["hostname"] as? String)
                ?? ((obj["node"] as? [String: Any])?["hostname"] as? String)
                ?? ""
            let os = (obj["os"] as? String)
                ?? ((obj["self"] as? [String: Any])?["os"] as? String)
                ?? ""
            let arch = (obj["arch"] as? String)
                ?? ((obj["self"] as? [String: Any])?["arch"] as? String)
                ?? ""
            let nodeId = (obj["nodeId"] as? String)
                ?? (obj["peerId"] as? String)
                ?? (obj["id"] as? String)
                ?? ((obj["self"] as? [String: Any])?["peerId"] as? String)
                ?? ""
            if !hostname.isEmpty || !nodeId.isEmpty {
                return HostInfo(
                    hostname: PebbleHostNameCleaner.clean(hostname.isEmpty ? nodeId : hostname),
                    os: os,
                    arch: arch,
                    nodeId: nodeId
                )
            }
        }
        return nil
    }

    /// Queries Pebble Bot's `/api/cluster/status` and `/api/bootstrap` in parallel and normalizes
    /// all Pebble Mesh computers into `[MeshPeer]`.
    private func fetchPebbleDaemonMeshPeersWithStatus() async -> ([MeshPeer], Bool) {
        async let clusterObj = fetchRawJSONObject(path: "/api/cluster/status", markUnauthorizedOn401: false)
        async let bootstrapObj = fetchRawJSONObject(path: "/api/bootstrap", markUnauthorizedOn401: false)
        let (cluster, bootstrap) = await (clusterObj, bootstrapObj)
        if let bootstrap {
            let entryLinks = (bootstrap["meshEntryLinks"] as? [String]) ?? []
            let directLink = bootstrap["directMeshLink"] as? String
            let hintKey = Self.normalizeBaseURL(hostURLString).lowercased()
            if !hintKey.isEmpty {
                if !entryLinks.isEmpty {
                    PebbleMeshHintStore.shared.saveEntryHints(entryLinks, forKey: hintKey)
                }
                if let directLink, !directLink.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    PebbleMeshHintStore.shared.saveDirectHint(directLink, forKey: hintKey)
                }
            }
            upgradeLegacyHostAddressIfNeeded(meshEntryLinks: entryLinks, directMeshLink: directLink)
        }
        let ok = cluster != nil || bootstrap != nil
        return (Self.parsePebbleDaemonMeshPeers(cluster: cluster, bootstrap: bootstrap), ok)
    }

    private func fetchRawJSONObject(path: String, markUnauthorizedOn401: Bool = false) async -> [String: Any]? {
        guard let url = makeHTTPURL(path: path) else { return nil }
        var req = URLRequest(url: url)
        req.httpMethod = "GET"
        req.timeoutInterval = 4.0
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        applyAuthHeader(to: &req)
        do {
            var (data, response) = try await session.data(for: req)
            guard var http = response as? HTTPURLResponse else { return nil }
            if http.statusCode == 401, await recoverLoopbackRequestToken(&req) {
                (data, response) = try await session.data(for: req)
                guard let retryHTTP = response as? HTTPURLResponse else { return nil }
                http = retryHTTP
            }
            if http.statusCode == 401 {
                if markUnauthorizedOn401 && !(isLocalHostLoopback && platformIsLocalDaemonStarting()) {
                    let code = PebbleAuthFailureCode.parse(Self.extractErrorCode(from: data))
                    await handleUnauthorizedResponse(for: req.url, failureCode: code)
                }
                return nil
            }
            guard (200..<300).contains(http.statusCode) else { return nil }
            if isUnauthorized {
                isUnauthorized = false
                connectionError = nil
            }
            clearUnauthorizedHost(hostURLString)
            return try JSONSerialization.jsonObject(with: data) as? [String: Any]
        } catch {
            return nil
        }
    }

    static func parsePebbleDaemonMeshPeers(
        cluster: [String: Any]?,
        bootstrap: [String: Any]?
    ) -> [MeshPeer] {
        var ipByPeerID: [String: String] = [:]
        if let links = bootstrap?["meshEntryLinks"] as? [[String: Any]] {
            for link in links {
                let pid = (link["peerId"] as? String ?? link["nodeId"] as? String ?? link["id"] as? String ?? "")
                    .trimmingCharacters(in: .whitespacesAndNewlines)
                    .lowercased()
                let rawURL = (link["url"] as? String ?? link["hostUrl"] as? String ?? link["addr"] as? String ?? "")
                    .trimmingCharacters(in: .whitespacesAndNewlines)
                if !pid.isEmpty, let parsed = URL(string: normalizeBaseURL(rawURL)), let host = parsed.host, !host.isEmpty {
                    ipByPeerID[pid] = host
                }
            }
        }

        var rawNodes: [[String: Any]] = []
        for container in [cluster, bootstrap] {
            guard let container else { continue }
            for key in ["nodes", "peers", "hosts", "members"] {
                if let list = container[key] as? [[String: Any]] {
                    rawNodes.append(contentsOf: list)
                }
            }
            if let selfNode = container["self"] as? [String: Any] {
                var copy = selfNode
                copy["isSelf"] = true
                rawNodes.append(copy)
            }
        }

        let selfNodeID = (
            (cluster?["selfNodeId"] as? String)
            ?? (cluster?["nodeId"] as? String)
            ?? (bootstrap?["nodeId"] as? String)
            ?? (bootstrap?["peerId"] as? String)
            ?? ""
        ).trimmingCharacters(in: .whitespacesAndNewlines).lowercased()

        var peers: [MeshPeer] = []
        for node in rawNodes {
            let peerID = (node["peerId"] as? String ?? node["nodeId"] as? String ?? node["id"] as? String ?? "")
                .trimmingCharacters(in: .whitespacesAndNewlines)
            let id = (node["id"] as? String ?? peerID).trimmingCharacters(in: .whitespacesAndNewlines)
            guard !id.isEmpty || !peerID.isEmpty else { continue }

            let rawName = (node["deviceName"] as? String)
                ?? (node["hostname"] as? String)
                ?? (node["hostName"] as? String)
                ?? (node["name"] as? String)
                ?? peerID
            let cleanName = PebbleHostNameCleaner.clean(rawName)
            let os = (node["os"] as? String ?? node["platform"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            let arch = (node["arch"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)

            let online: Bool = {
                if let b = node["online"] as? Bool { return b }
                if let b = node["connected"] as? Bool { return b }
                if let status = (node["status"] as? String)?.lowercased() {
                    return status == "online" || status == "connected" || status == "ready"
                }
                return false
            }()

            let isSelf: Bool = {
                if let b = node["isSelf"] as? Bool { return b }
                if let b = node["self"] as? Bool { return b }
                if !selfNodeID.isEmpty {
                    return peerID.lowercased() == selfNodeID || id.lowercased() == selfNodeID
                }
                return false
            }()

            var hostURL = (node["hostUrl"] as? String ?? node["url"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            if hostURL.isEmpty {
                let ip = (node["lanIp"] as? String)
                    ?? (node["ip"] as? String)
                    ?? (node["addr"] as? String)
                    ?? ipByPeerID[peerID.lowercased()]
                    ?? ipByPeerID[id.lowercased()]
                    ?? ""
                let cleanIP = ip.trimmingCharacters(in: .whitespacesAndNewlines)
                if !cleanIP.isEmpty {
                    hostURL = cleanIP.contains("://") ? cleanIP : "http://\(cleanIP):7890"
                }
            }

            let rawTarget = (node["desktopTarget"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            let canonicalID = peerID.isEmpty ? id : peerID
            let desktopTarget = !rawTarget.isEmpty
                ? rawTarget
                : (isSelf ? "local" : (canonicalID.lowercased().hasPrefix("host:") ? canonicalID : "host:\(canonicalID)"))

            peers.append(
                MeshPeer(
                    id: id.isEmpty ? peerID : id,
                    peerId: canonicalID,
                    deviceName: cleanName.isEmpty ? canonicalID : cleanName,
                    os: os,
                    arch: arch,
                    online: online || isSelf,
                    isSelf: isSelf,
                    hostUrl: hostURL.isEmpty ? nil : normalizeBaseURL(hostURL),
                    desktopTarget: desktopTarget,
                    source: "pebble-mesh",
                    allowPeerView: node["allowPeerView"] as? Bool ?? true,
                    allowPeerControl: node["allowPeerControl"] as? Bool ?? true
                )
            )
        }

        return deduplicatedComputerPeers(peers)
    }

    func revokeMeshPeer(id: String) async throws {
        struct RevokeResponse: Decodable {
            var ok: Bool?
        }
        let escaped = id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id
        let _: RevokeResponse = try await requestJSON(
            method: "DELETE",
            path: "/api/mesh/peers/\(escaped)",
            timeout: 75
        )
        let remaining = pairedPeers.filter { $0.id != id }
        applyPairedPeers(remaining)
    }

    /// Leaves the current mesh network: notifies the connected host via `POST /api/mesh/leave`
    /// (best-effort in the background if reachable), immediately disconnects active streams,
    /// clears all saved hosts, Keychain session tokens, and cached peer state, and returns to onboarding.
    func leaveNetwork() async {
        struct LeaveRequest: Encodable {
            var scope: String = "network"
        }

        if hasConfiguredHost, let leaveURL = makeHTTPURL(path: "/api/mesh/leave") {
            var req = URLRequest(url: leaveURL)
            req.httpMethod = "POST"
            req.timeoutInterval = 2.0
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            req.setValue("application/json", forHTTPHeaderField: "Accept")
            applyAuthHeader(to: &req)
            req.httpBody = try? Self.encodeJSON(LeaveRequest())
            let urlSession = self.session
            Task.detached(priority: .utility) {
                _ = try? await urlSession.data(for: req)
            }
        }

        disconnect()

        for host in savedHosts {
            keychain.deleteSessionToken(for: host.url)
        }
        if !hostURLString.isEmpty {
            keychain.deleteSessionToken(for: hostURLString)
        }
        keychain.deleteSessionToken(for: nil)

        savedHosts = []
        hostURLString = ""
        hostInfo = nil
        hostDiagnostics = nil
        pairedPeers = []
        meshPeers = []
        peerThumbnails = [:]
        peerThumbnailStatus = [:]
        vaultItems = []
        activeDesktopTarget = nil
        activeComputerName = ""
        connectionError = nil
        settingsSyncNotice = nil

        UserDefaults.standard.removeObject(forKey: Self.hostURLDefaultsKey)
        UserDefaults.standard.removeObject(forKey: Self.savedHostsDefaultsKey)
        UserDefaults.standard.removeObject(forKey: Self.cachedMeshPeersDefaultsKey)
    }

    /// Fetches a live 16:9 screen thumbnail for a single Mesh target (`local` or `peer.desktopTarget`)
    /// via `GET /api/desktop/frame?target=<desktopTarget>&quality=65`, distinguishing structured
    /// `display_asleep` / `screen_locked` responses from live JPEG frames.
    func fetchPeerThumbnailResult(peerID: String, desktopTarget: String, quality: Int = 65) async -> PeerThumbnailFetchResult {
        let target = desktopTarget.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !target.isEmpty,
              let url = makeHTTPURL(
                  path: "/api/desktop/frame",
                  queryItems: [
                      URLQueryItem(name: "target", value: target),
                      URLQueryItem(name: "quality", value: "\(quality)")
                  ]
              ) else {
            return .unavailable
        }

        var req = URLRequest(url: url)
        req.httpMethod = "GET"
        req.timeoutInterval = 8
        req.setValue("image/jpeg, image/png, */*", forHTTPHeaderField: "Accept")
        applyAuthHeader(to: &req)

        do {
            var (data, response) = try await session.data(for: req)
            if let http = response as? HTTPURLResponse,
               http.statusCode == 401,
               await recoverLoopbackRequestToken(&req) {
                (data, response) = try await session.data(for: req)
            }
            guard let http = response as? HTTPURLResponse else {
                return .unavailable
            }
            if (200..<300).contains(http.statusCode), !data.isEmpty {
                return .image(data)
            }
            if let code = Self.extractErrorCode(from: data)?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
                if code == "display_asleep" {
                    return .displayAsleep
                }
                if code == "screen_locked" {
                    return .screenLocked
                }
            }
            return .unavailable
        } catch {
            return .unavailable
        }
    }

    func fetchPeerThumbnail(peerID: String, desktopTarget: String, quality: Int = 65) async -> Data? {
        if case .image(let data) = await fetchPeerThumbnailResult(
            peerID: peerID,
            desktopTarget: desktopTarget,
            quality: quality
        ) {
            return data
        }
        return nil
    }

    /// Concurrently fetches live 16:9 screen thumbnails for all online Mesh computers (self + remote peers)
    /// and stores them in `peerThumbnails` keyed by peer ID, coalescing rapid redundant triggers.
    func refreshMeshThumbnails(quality: Int = 65, force: Bool = false) async {
        guard hasConfiguredHost, !isRefreshingThumbnails else { return }
        if !force && Date().timeIntervalSince(lastThumbnailRefreshAt) < 2.0 {
            return
        }
        // Avoid futile 8s frame timeouts when the configured host is known unreachable.
        if !isConnected && hostInfo == nil && meshPeersSyncError != nil {
            return
        }
        isRefreshingThumbnails = true
        lastThumbnailRefreshAt = Date()
        defer { isRefreshingThumbnails = false }
        var targets: [(peerID: String, desktopTarget: String)] = []
        var seenPeerIDs = Set<String>()

        let selfPeer = meshPeers.first { $0.isSelf == true }
        let localID = (selfPeer?.id.isEmpty == false) ? selfPeer!.id : "local"
        if !(platformHasLocalHostDaemon && isLocalHostLoopback),
           (hostInfo != nil || isConnected) {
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

        await withTaskGroup(of: (String, PeerThumbnailFetchResult).self) { group in
            for item in targets {
                group.addTask { [weak self] in
                    let result = await self?.fetchPeerThumbnailResult(
                        peerID: item.peerID,
                        desktopTarget: item.desktopTarget,
                        quality: quality
                    ) ?? .unavailable
                    return (item.peerID, result)
                }
            }
            for await (peerID, result) in group {
                switch result {
                case .image(let data):
                    peerThumbnails[peerID] = data
                    peerThumbnailStatus.removeValue(forKey: peerID)
                    if peerID == localID {
                        peerThumbnails["local"] = data
                        peerThumbnailStatus.removeValue(forKey: "local")
                    }
                case .displayAsleep:
                    peerThumbnails.removeValue(forKey: peerID)
                    peerThumbnailStatus[peerID] = .asleep
                    if peerID == localID {
                        peerThumbnails.removeValue(forKey: "local")
                        peerThumbnailStatus["local"] = .asleep
                    }
                case .screenLocked:
                    peerThumbnails.removeValue(forKey: peerID)
                    peerThumbnailStatus[peerID] = .locked
                    if peerID == localID {
                        peerThumbnails.removeValue(forKey: "local")
                        peerThumbnailStatus["local"] = .locked
                    }
                case .unavailable:
                    break
                }
            }
        }
    }

    /// Probes whether a remote Pebble Remote Desktop HTTP daemon (e.g. `:7890`) is reachable.
    /// Uses the public `/api/health` endpoint so unpaired LAN peers are detected as reachable
    /// before pairing tokens exist (unlike `/api/info`, which returns 401 when unpaired).
    func probeRemoteDesktopHost(urlString: String, timeout: TimeInterval = 3.0) async -> Bool {
        let normalized = Self.normalizeBaseURL(urlString)
        guard !normalized.isEmpty, let url = URL(string: normalized + "/api/health") else {
            return false
        }
        var req = URLRequest(url: url)
        req.httpMethod = "GET"
        req.timeoutInterval = timeout
        req.setValue("application/json", forHTTPHeaderField: "Accept")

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
        if pairedPeers != peers {
            pairedPeers = peers
        }
        let computers = Self.deduplicatedComputerPeers(peers)
        if meshPeers != computers {
            meshPeers = computers
            if let encoded = try? Self.encodeJSON(computers) {
                UserDefaults.standard.set(encoded, forKey: Self.cachedMeshPeersDefaultsKey)
            }
        }
    }

    static func markPeersOffline(_ peers: [MeshPeer]) -> [MeshPeer] {
        peers.map { peer in
            var copy = peer
            copy.online = false
            return copy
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
        platformDeviceName
    }

    private static func localOSName() -> String {
        platformOSName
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

    func makeAuthenticatedRequest(
        method: String,
        path: String,
        queryItems: [URLQueryItem] = [],
        timeout: TimeInterval = 12
    ) -> URLRequest? {
        guard let url = makeHTTPURL(path: path, queryItems: queryItems) else { return nil }
        var req = URLRequest(url: url)
        req.httpMethod = method
        req.timeoutInterval = timeout
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        applyAuthHeader(to: &req)
        return req
    }

    func executeAuthenticatedJSONRequest<Response: Decodable>(_ req: URLRequest) async throws -> Response {
        try await executeRequest(req)
    }

    func performRawRequest(_ req: URLRequest) async throws -> (Data, URLResponse) {
        try await session.data(for: req)
    }

    private func requestJSON<Response: Decodable>(
        method: String,
        path: String,
        timeout: TimeInterval? = nil
    ) async throws -> Response {
        guard let url = makeHTTPURL(path: path) else {
            throw hasConfiguredHost ? RemoteClientError.invalidURL(hostURLString) : RemoteClientError.noHostConfigured
        }
        var req = URLRequest(url: url)
        req.httpMethod = method
        if let timeout {
            req.timeoutInterval = timeout
        }
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        applyAuthHeader(to: &req)
        return try await executeRequest(req)
    }

    private func requestJSON<Body: Encodable, Response: Decodable>(
        method: String,
        path: String,
        body: Body,
        timeout: TimeInterval? = nil
    ) async throws -> Response {
        guard let url = makeHTTPURL(path: path) else {
            throw hasConfiguredHost ? RemoteClientError.invalidURL(hostURLString) : RemoteClientError.noHostConfigured
        }
        var req = URLRequest(url: url)
        req.httpMethod = method
        if let timeout {
            req.timeoutInterval = timeout
        }
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        applyAuthHeader(to: &req)
        req.httpBody = try Self.encodeJSON(body)
        return try await executeRequest(req)
    }

    private func resolvedSessionToken(for hostURL: String) -> String? {
        let normalized = Self.normalizeBaseURL(hostURL)
        guard !normalized.isEmpty else { return nil }
        // For loopback hosts, prefer the live on-disk local-session.token over any stale
        // Keychain/memory entry so daemon restarts and --link-pebble transitions do not
        // send an outdated token and trigger a false 401 banner.
        if Self.isLoopbackURLString(normalized),
           let liveToken = platformReadLocalHostSessionToken(),
           !liveToken.isEmpty {
            if keychain.sessionToken(for: normalized) != liveToken {
                keychain.saveSessionToken(liveToken, for: normalized)
            }
            return liveToken
        }
        if let saved = keychain.sessionToken(for: normalized), !saved.isEmpty {
            return saved
        }
        return nil
    }

    private var cachedOwnerAuthToken: String = ""

    private func applyAuthHeader(to req: inout URLRequest, forHostURL: String? = nil) {
        let targetHost = forHostURL ?? hostURLString
        if let token = resolvedSessionToken(for: targetHost), !token.isEmpty {
            req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        }
        if req.value(forHTTPHeaderField: "X-Pebble-App") == nil {
            req.setValue("pebble-desktop", forHTTPHeaderField: "X-Pebble-App")
        }
        if req.value(forHTTPHeaderField: "X-Pebble-Protocol") == nil {
            req.setValue("2", forHTTPHeaderField: "X-Pebble-Protocol")
        }
        if req.value(forHTTPHeaderField: "X-Pebble-Version") == nil,
           let appVer = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String,
           !appVer.isEmpty {
            req.setValue(appVer, forHTTPHeaderField: "X-Pebble-Version")
        }
        if !cachedOwnerAuthToken.isEmpty,
           let path = req.url?.path,
           path.hasPrefix("/api/vault/"),
           req.value(forHTTPHeaderField: "X-Pebble-Owner-Auth-Token") == nil {
            req.setValue(cachedOwnerAuthToken, forHTTPHeaderField: "X-Pebble-Owner-Auth-Token")
        }
    }

    private var loopbackTokenRecoveryTask: Task<String?, Never>?

    private func tryRefreshLoopbackRequestToken(_ req: inout URLRequest) -> Bool {
        guard isLocalHostLoopback,
              let fresh = platformReadLocalHostSessionToken(),
              !fresh.isEmpty else {
            return false
        }
        let expectedHeader = "Bearer \(fresh)"
        if req.value(forHTTPHeaderField: "Authorization") == expectedHeader {
            return false
        }
        let normalized = Self.normalizeBaseURL(hostURLString)
        if !normalized.isEmpty {
            keychain.saveSessionToken(fresh, for: normalized)
        }
        req.setValue(expectedHeader, forHTTPHeaderField: "Authorization")
        return true
    }

    /// Coalesced loopback 401 token recovery. Immediately swaps in an already-rotated
    /// on-disk token, or briefly polls while the bundled local daemon finishes starting
    /// and publishing `local-session.token` so concurrent requests don't falsely trigger
    /// the "Session Expired or Unauthorized" banner.
    private func recoverLoopbackRequestToken(_ req: inout URLRequest) async -> Bool {
        guard isLocalHostLoopback else { return false }
        if tryRefreshLoopbackRequestToken(&req) {
            return true
        }
        let failedHeader = req.value(forHTTPHeaderField: "Authorization")
        let failedToken: String = {
            guard let failedHeader, failedHeader.hasPrefix("Bearer ") else { return "" }
            return String(failedHeader.dropFirst("Bearer ".count)).trimmingCharacters(in: .whitespacesAndNewlines)
        }()

        let task: Task<String?, Never>
        if let existing = loopbackTokenRecoveryTask {
            task = existing
        } else {
            let created = Task<String?, Never> { @MainActor [weak self] in
                defer { self?.loopbackTokenRecoveryTask = nil }
                let maxAttempts = platformIsLocalDaemonStarting() ? 25 : 4
                for _ in 0..<maxAttempts {
                    if let live = platformReadLocalHostSessionToken(),
                       !live.isEmpty,
                       live != failedToken {
                        return live
                    }
                    try? await Task.sleep(nanoseconds: 120_000_000)
                }
                return nil
            }
            loopbackTokenRecoveryTask = created
            task = created
        }

        guard let fresh = await task.value, !fresh.isEmpty else {
            return false
        }
        let expectedHeader = "Bearer \(fresh)"
        if req.value(forHTTPHeaderField: "Authorization") == expectedHeader {
            return false
        }
        let normalized = Self.normalizeBaseURL(hostURLString)
        if !normalized.isEmpty {
            keychain.saveSessionToken(fresh, for: normalized)
        }
        req.setValue(expectedHeader, forHTTPHeaderField: "Authorization")
        return true
    }

    private var controlPlaneFailoverTask: Task<PebbleControlPlaneFailoverOutcome, Never>?

    private func markUnauthorized(code: PebbleAuthFailureCode = .invalidToken) {
        isUnauthorized = true
        if code == .meshProfileSwitched {
            connectionError = "Host switched Mesh profile. Re-pair with this computer or restore its previous Mesh backup."
        } else if isLocalHostLoopback {
            connectionError = "Local host session expired. Reconnect to refresh the local session token."
        } else if platformSupportsQRScanner {
            connectionError = "Session expired or unauthorized. Scan your computer's QR code to re-pair."
        } else {
            connectionError = "Session expired or unauthorized. Re-pair with this computer on your local network."
        }
    }

    private func requestOriginURLString(_ url: URL?) -> String {
        guard let url, let scheme = url.scheme, let host = url.host else { return "" }
        let portPart = url.port.map { ":\($0)" } ?? ""
        return PebbleControlPlaneFailover.normalizeHostURL("\(scheme)://\(host)\(portPart)")
    }

    private func buildFailoverCandidates() -> ([PebbleControlPlaneCandidate], [PebbleControlPlaneCandidate]) {
        let saved: [PebbleControlPlaneCandidate] = savedHosts.map { host in
            let norm = Self.normalizeBaseURL(host.url)
            let hasTok = (resolvedSessionToken(for: norm) ?? "").isEmpty == false
            return PebbleControlPlaneCandidate(
                url: norm,
                source: PebbleControlPlaneFailover.isLoopbackHostURL(norm) ? .localLoopbackDaemon : .savedHost,
                displayName: host.displayName,
                hasToken: hasTok,
                isRecentlyHealthy: !unauthorizedHostURLs.contains(PebbleControlPlaneFailover.normalizeHostURL(norm)),
                lastSuccessAt: host.lastConnectedAt
            )
        }
        let cachedPeers: [PebbleControlPlaneCandidate] = meshPeers.compactMap { peer in
            let raw = peer.hostUrl?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            guard !raw.isEmpty else { return nil }
            let norm = Self.normalizeBaseURL(raw)
            let hasTok = (resolvedSessionToken(for: norm) ?? "").isEmpty == false
            return PebbleControlPlaneCandidate(
                url: norm,
                source: .cachedMeshPeer,
                displayName: peer.cleanDisplayName,
                peerId: peer.peerId,
                hasToken: hasTok,
                isRecentlyHealthy: peer.online == true
            )
        }
        return (saved, cachedPeers)
    }

    private func probeControlPlaneCandidate(_ candidate: PebbleControlPlaneCandidate) async -> PebbleControlPlaneProbeResult.Outcome {
        let base = Self.normalizeBaseURL(candidate.url)
        guard !base.isEmpty else {
            return .unreachable(reason: "invalid url")
        }
        if DesktopNetworkPathMonitor.shared.isCellularOnly && Self.isPrivateLANHTTPURL(base) {
            return .unreachable(reason: "private LAN host unreachable on cellular")
        }

        var candidateToken: String? = resolvedSessionToken(for: base)
        if candidate.source == .localLoopbackDaemon,
           let localTok = platformReadLocalHostSessionToken(),
           !localTok.isEmpty {
            candidateToken = localTok
        } else if candidate.source == .localPebbleDaemon,
                  let direct = platformResolveLocalPebbleDirectEndpoint(),
                  !direct.token.isEmpty {
            candidateToken = direct.token
        }

        let effectiveBase: String
        if MobileTunnelBridge.isTunnelURL(base) {
            do {
                effectiveBase = try await resolveEffectiveBaseURL(
                    for: base,
                    token: candidateToken ?? "",
                    allowTransientRetry: false
                )
            } catch {
                return .unreachable(reason: error.localizedDescription)
            }
        } else {
            effectiveBase = base
        }

        guard let probeURL = URL(string: effectiveBase + "/api/info") else {
            return .unreachable(reason: "invalid url")
        }
        var req = URLRequest(url: probeURL)
        req.httpMethod = "GET"
        req.timeoutInterval = 2.5
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        if let candidateToken, !candidateToken.isEmpty {
            req.setValue("Bearer \(candidateToken)", forHTTPHeaderField: "Authorization")
        }

        do {
            let (data, response) = try await session.data(for: req)
            guard let http = response as? HTTPURLResponse else {
                return .unreachable(reason: "non-http response")
            }
            if (200..<300).contains(http.statusCode) {
                if let candidateToken, !candidateToken.isEmpty {
                    keychain.saveSessionToken(candidateToken, for: base)
                }
                return .healthy
            }
            if http.statusCode == 401 {
                let code = PebbleAuthFailureCode.parse(Self.extractErrorCode(from: data))
                return .unauthorized(code: code)
            }
            return .unreachable(reason: "HTTP \(http.statusCode)")
        } catch {
            return .unreachable(reason: error.localizedDescription)
        }
    }

    /// Attempts control-plane failover when the current control plane times out or is unreachable
    /// (for example, a persisted LAN IP `http://192.168.x.x:7890` after roaming onto 5G cellular).
    /// Returns true if a healthy alternate control plane was selected and promoted.
    private func attemptUnreachableControlPlaneFailover() async -> Bool {
        let currentControlPlane = PebbleControlPlaneFailover.normalizeHostURL(hostURLString)
        guard !currentControlPlane.isEmpty else { return false }
        let (saved, peers) = buildFailoverCandidates()
        let isCellularOnly = DesktopNetworkPathMonitor.shared.isCellularOnly
        let candidates = (saved + peers).filter { cand in
            let norm = PebbleControlPlaneFailover.normalizeHostURL(cand.url)
            guard !norm.isEmpty, norm != currentControlPlane else { return false }
            if isCellularOnly && Self.isPrivateLANHTTPURL(norm) { return false }
            return true
        }
        guard !candidates.isEmpty else { return false }

        let winningCandidate: PebbleControlPlaneCandidate? = await withTaskGroup(
            of: PebbleControlPlaneCandidate?.self
        ) { group in
            for candidate in candidates {
                group.addTask { [weak self] in
                    guard let self else { return nil }
                    if case .healthy = await self.probeControlPlaneCandidate(candidate) {
                        return candidate
                    }
                    return nil
                }
            }
            for await result in group {
                if let healthy = result {
                    group.cancelAll()
                    return healthy
                }
            }
            return nil
        }

        guard let candidate = winningCandidate else { return false }
        let nextURL = Self.normalizeBaseURL(candidate.url)
        clearUnauthorizedHost(nextURL)
        isUnauthorized = false
        connectionError = nil
        meshPeersSyncError = nil
        if PebbleControlPlaneFailover.normalizeHostURL(hostURLString) != PebbleControlPlaneFailover.normalizeHostURL(nextURL) {
            hostURLString = nextURL
            UserDefaults.standard.set(nextURL, forKey: Self.hostURLDefaultsKey)
            upsertSavedHost(url: nextURL, name: candidate.displayName)
        }
        Task { [weak self] in
            guard let self else { return }
            await self.refreshInfo()
            await self.refreshMeshPeers()
        }
        return true
    }

    /// Handles a 401 response with host-scoped isolation and automatic control-plane failover.
    /// Single-host 401 marks ONLY that host `authExpired` and fails over to local `:7890`/`:3789`
    /// or another healthy saved host so all other Mesh peers stay `ONLINE`.
    private func handleUnauthorizedResponse(for requestURL: URL?, failureCode: PebbleAuthFailureCode) async {
        let reqOrigin = requestOriginURLString(requestURL)
        let currentControlPlane = PebbleControlPlaneFailover.normalizeHostURL(hostURLString)
        let failedHost = reqOrigin.isEmpty ? currentControlPlane : reqOrigin

        if !failedHost.isEmpty {
            unauthorizedHostURLs.insert(failedHost)
            unauthorizedHostCodes[failedHost] = failureCode
        }

        // If the 401 came from a non-control-plane host (e.g. direct stream peer or pairing target),
        // isolate it to that host only without touching the healthy control plane.
        if !reqOrigin.isEmpty && !currentControlPlane.isEmpty && reqOrigin != currentControlPlane {
            return
        }

        let task: Task<PebbleControlPlaneFailoverOutcome, Never>
        if let existing = controlPlaneFailoverTask {
            task = existing
        } else {
            let (saved, peers) = buildFailoverCandidates()
            let existingUnauthorized = unauthorizedHostURLs
            let hasLocalDaemon = platformHasLocalHostDaemon
            let localHostURL = PebbleControlPlaneFailover.defaultLocalHostDaemonURL
            let created = Task<PebbleControlPlaneFailoverOutcome, Never> { @MainActor [weak self] in
                defer { self?.controlPlaneFailoverTask = nil }
                guard let self else {
                    return PebbleControlPlaneFailoverOutcome(
                        scope: .globalUnauthorized(failedHostURLs: [failedHost], lastCode: failureCode),
                        selectedCandidate: nil,
                        newlyUnauthorizedHostURLs: [failedHost],
                        probeResults: []
                    )
                }
                return await PebbleControlPlaneFailover.executeFailover(
                    failedHostURL: failedHost,
                    failureCode: failureCode,
                    unauthorizedHostURLs: existingUnauthorized,
                    platformHasLocalHostDaemon: hasLocalDaemon,
                    localHostDaemonURL: localHostURL,
                    localPebbleDaemonURL: PebbleControlPlaneFailover.defaultLocalPebbleDaemonURL,
                    savedHosts: saved,
                    cachedMeshPeers: peers,
                    probe: { [weak self] candidate in
                        guard let self else { return .unreachable(reason: "deallocated") }
                        return await self.probeControlPlaneCandidate(candidate)
                    }
                )
            }
            controlPlaneFailoverTask = created
            task = created
        }

        let outcome = await task.value
        unauthorizedHostURLs.formUnion(outcome.newlyUnauthorizedHostURLs)

        if let selected = outcome.selectedCandidate {
            let nextURL = Self.normalizeBaseURL(selected.url)
            clearUnauthorizedHost(nextURL)
            isUnauthorized = false
            connectionError = nil
            meshPeersSyncError = nil
            if PebbleControlPlaneFailover.normalizeHostURL(hostURLString) != PebbleControlPlaneFailover.normalizeHostURL(nextURL) {
                hostURLString = nextURL
                UserDefaults.standard.set(nextURL, forKey: Self.hostURLDefaultsKey)
                upsertSavedHost(url: nextURL, name: selected.displayName)
                Task { [weak self] in
                    guard let self else { return }
                    await self.refreshInfo()
                    await self.refreshMeshPeers()
                }
            }
        } else if outcome.shouldSetGlobalUnauthorized {
            markUnauthorized(code: failureCode)
        }
    }

    private func executeRequest<Response: Decodable>(_ req: URLRequest) async throws -> Response {
        var activeReq = req
        var (data, response) = try await session.data(for: activeReq)
        guard var http = response as? HTTPURLResponse else {
            throw RemoteClientError.invalidResponse
        }
        if http.statusCode == 401, await recoverLoopbackRequestToken(&activeReq) {
            (data, response) = try await session.data(for: activeReq)
            guard let retryHTTP = response as? HTTPURLResponse else {
                throw RemoteClientError.invalidResponse
            }
            http = retryHTTP
        }
        if let nextOwnerToken = http.value(forHTTPHeaderField: "X-Pebble-Owner-Auth-Token")?.trimmingCharacters(in: .whitespacesAndNewlines),
           !nextOwnerToken.isEmpty {
            cachedOwnerAuthToken = nextOwnerToken
        } else if http.statusCode == 403, activeReq.url?.path.hasPrefix("/api/vault/") == true {
            cachedOwnerAuthToken = ""
        }
        guard (200..<300).contains(http.statusCode) else {
            let msg = Self.extractErrorMessage(from: data)
            if http.statusCode == 401, !(isLocalHostLoopback && platformIsLocalDaemonStarting()) {
                let code = PebbleAuthFailureCode.parse(Self.extractErrorCode(from: data))
                await handleUnauthorizedResponse(for: activeReq.url, failureCode: code)
            }
            throw RemoteClientError.serverError(statusCode: http.statusCode, message: msg)
        }
        if isUnauthorized {
            isUnauthorized = false
            connectionError = nil
        }
        let okOrigin = requestOriginURLString(activeReq.url)
        if !okOrigin.isEmpty {
            clearUnauthorizedHost(okOrigin)
        }
        let contentType = http.value(forHTTPHeaderField: "Content-Type")
        if Self.isHTMLOrNonJSONPayload(contentType: contentType, data: data) {
            throw RemoteClientError.nonJSONResponse(
                statusCode: http.statusCode,
                path: activeReq.url?.path ?? "",
                contentType: Self.normalizedMediaType(contentType)
            )
        }
        return try Self.decodeJSON(Response.self, from: data)
    }

    static func normalizedMediaType(_ raw: String?) -> String {
        guard let raw else { return "" }
        return raw.split(separator: ";", maxSplits: 1).first?
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased() ?? ""
    }

    static func isHTMLOrNonJSONPayload(contentType: String?, data: Data) -> Bool {
        let mediaType = normalizedMediaType(contentType)
        if mediaType == "text/html" || mediaType == "application/xhtml+xml" {
            return true
        }
        if !mediaType.isEmpty && mediaType != "application/json" && !mediaType.hasSuffix("+json") {
            // Only flag clearly non-JSON responses; some servers omit or mislabel JSON content-type.
            if mediaType.hasPrefix("text/") {
                return true
            }
        }
        let prefix = data.prefix(64)
        if let text = String(data: prefix, encoding: .utf8)?
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased(),
           text.hasPrefix("<!doctype html") || text.hasPrefix("<html") {
            return true
        }
        return false
    }

    private static func extractErrorCode(from data: Data) -> String? {
        guard let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let code = obj["code"] as? String else {
            return nil
        }
        let cleaned = code.trimmingCharacters(in: .whitespacesAndNewlines)
        return cleaned.isEmpty ? nil : cleaned
    }

    private static func extractErrorMessage(from data: Data) -> String {
        if let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
           let err = obj["error"] as? String, !err.isEmpty {
            return err
        }
        if isHTMLOrNonJSONPayload(contentType: nil, data: data) {
            return ""
        }
        return String(data: data, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
    }

    // MARK: - Guest Assist API (mirrors internal/server/guest_api.go)

    private struct GuestEmptyBody: Encodable {}

    func createGuestSession(
        ttlSec: Int = 1800,
        allowInput: Bool = false,
        allowClipboard: Bool = false,
        allowAudio: Bool = false,
        relayOnly: Bool = false,
        mode: String = "app"
    ) async throws -> GuestSessionResponse {
        let body = GuestCreateRequestBody(
            ttlSec: ttlSec,
            allowInput: allowInput,
            allowClipboard: allowClipboard,
            allowAudio: allowAudio,
            relayOnly: relayOnly,
            mode: mode
        )
        let resp = try await performGuestRequest(method: "POST", path: "/api/guest/session", body: body)
        guestSession = resp.isActiveSession ? resp : nil
        return resp
    }

    @discardableResult
    func fetchGuestSession() async throws -> GuestSessionResponse? {
        let resp = try await performGuestRequest(method: "GET", path: "/api/guest/session", body: Optional<GuestEmptyBody>.none)
        if resp.isActiveSession {
            guestSession = resp
            return resp
        }
        guestSession = nil
        return nil
    }

    @discardableResult
    func deleteGuestSession() async throws -> GuestSessionResponse {
        let resp = try await performGuestRequest(method: "DELETE", path: "/api/guest/session", body: Optional<GuestEmptyBody>.none)
        guestSession = nil
        return resp
    }

    func joinGuestSession(assistCode: String) async throws -> GuestSessionResponse {
        let normalized = GuestCodeFormatter.normalizeAssistCode(assistCode)
        let body = GuestJoinRequestBody(assistCode: normalized)
        let resp = try await performGuestRequest(method: "POST", path: "/api/guest/session/join", body: body)
        isGuestViewerSession = true
        guestViewerSessionInfo = resp
        return resp
    }

    func approveGuestSession(allowInput: Bool = false) async throws -> GuestSessionResponse {
        let body = GuestApproveRequestBody(allowInput: allowInput)
        let resp = try await performGuestRequest(method: "POST", path: "/api/guest/session/approve", body: body)
        guestSession = resp.isActiveSession ? resp : nil
        return resp
    }

    func rejectGuestSession() async throws -> GuestSessionResponse {
        let resp = try await performGuestRequest(method: "POST", path: "/api/guest/session/reject", body: GuestEmptyBody())
        guestSession = nil
        return resp
    }

    func pauseGuestSession(paused: Bool? = nil) async throws -> GuestSessionResponse {
        let body = GuestPauseRequestBody(paused: paused)
        let resp = try await performGuestRequest(method: "POST", path: "/api/guest/session/pause", body: body)
        if resp.isActiveSession {
            guestSession = resp
        }
        return resp
    }

    func blackoutGuestSession(blackout: Bool? = nil) async throws -> GuestSessionResponse {
        let body = GuestBlackoutRequestBody(blackout: blackout)
        let resp = try await performGuestRequest(method: "POST", path: "/api/guest/session/blackout", body: body)
        if resp.isActiveSession {
            guestSession = resp
        }
        return resp
    }

    @discardableResult
    func killGuestSession() async throws -> GuestSessionResponse {
        let resp = try await performGuestRequest(method: "POST", path: "/api/guest/session/kill", body: GuestEmptyBody())
        guestSession = nil
        return resp
    }

    private func performGuestRequest<Body: Encodable>(
        method: String,
        path: String,
        body: Body?
    ) async throws -> GuestSessionResponse {
        guard let url = makeHTTPURL(path: path) else {
            throw hasConfiguredHost ? RemoteClientError.invalidURL(hostURLString) : RemoteClientError.noHostConfigured
        }
        var req = URLRequest(url: url)
        req.httpMethod = method
        req.timeoutInterval = 12
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        applyAuthHeader(to: &req)
        if let body {
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            req.httpBody = try Self.encodeJSON(body)
        }

        var (data, response) = try await session.data(for: req)
        guard var http = response as? HTTPURLResponse else {
            throw RemoteClientError.invalidResponse
        }
        if http.statusCode == 401, await recoverLoopbackRequestToken(&req) {
            (data, response) = try await session.data(for: req)
            guard let retryHTTP = response as? HTTPURLResponse else {
                throw RemoteClientError.invalidResponse
            }
            http = retryHTTP
        }
        guard (200..<300).contains(http.statusCode) else {
            if let payload = try? Self.decodeJSON(GuestErrorPayload.self, from: data) {
                throw GuestAPIError(
                    statusCode: http.statusCode,
                    code: payload.code,
                    serverMessage: payload.error ?? "",
                    failedAttempts: payload.failedAttempts,
                    remainingAttempts: payload.remainingAttempts,
                    isUnavailable: [404, 501, 502, 503].contains(http.statusCode)
                )
            }
            let fallbackMsg = Self.extractErrorMessage(from: data)
            throw GuestAPIError(
                statusCode: http.statusCode,
                code: nil,
                serverMessage: fallbackMsg,
                isUnavailable: [404, 501, 502, 503].contains(http.statusCode)
            )
        }
        return try Self.decodeJSON(GuestSessionResponse.self, from: data)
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
        let base = effectiveBaseURLString
        guard !base.isEmpty, var components = URLComponents(string: base + path) else {
            return nil
        }
        if !queryItems.isEmpty {
            components.queryItems = queryItems
        }
        return components.url
    }
}
