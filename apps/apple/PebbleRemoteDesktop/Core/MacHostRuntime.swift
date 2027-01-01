#if os(macOS)
import AppKit
import Combine
import CryptoKit
import Foundation
import Network
import PebbleDesktopKit
import Security
import SwiftUI

/// Loopback HTTP callback hosted inside `PebbleRemoteDesktop.app` so the bundled Go sidecar
/// delegates macOS Touch ID / password verification to the native app bundle.
///
/// This ensures macOS LocalAuthentication presents the real Pebble Desktop icon, display name,
/// and localized reason instead of the raw sidecar binary name with an EXEC icon, while proving
/// verification with a per-launch HMAC-SHA256 challenge-response.
final class MacOwnerAuthBridge: @unchecked Sendable {
    static let shared = MacOwnerAuthBridge()

    struct Config: Sendable {
        let endpointURL: String
        let token: String
        let bridgeID: String
    }

    private struct BridgeRequest: Decodable, Sendable {
        var nonce: String
        var action: String
        var deviceName: String?
        var targetName: String?
        var sasCode: String?
        var reason: String?
        var allowSessionCache: Bool?
    }

    private struct BridgeResponse: Encodable, Sendable {
        var verified: Bool
        var method: String?
        var proof: String?
        var code: String?
        var message: String?
    }

    private static let proofPrefix = "pebble-owner-auth-v1:"
    private static let maxRequestBytes = 16 * 1024
    private static let sharedJSONDecoderLock = NSLock()
    private static let sharedJSONEncoderLock = NSLock()
    private static let sharedJSONDecoder = JSONDecoder()
    private static let sharedJSONEncoder = JSONEncoder()

    fileprivate static func decodeJSON<T: Decodable>(_ type: T.Type, from data: Data) throws -> T {
        sharedJSONDecoderLock.lock()
        defer { sharedJSONDecoderLock.unlock() }
        return try sharedJSONDecoder.decode(type, from: data)
    }

    fileprivate static func encodeJSON<T: Encodable>(_ value: T) throws -> Data {
        sharedJSONEncoderLock.lock()
        defer { sharedJSONEncoderLock.unlock() }
        return try sharedJSONEncoder.encode(value)
    }

    let bridgeID: String = UUID().uuidString
    private let token: String
    private let queue = DispatchQueue(label: "com.jarvislu.pebble-remote-desktop.owner-auth-bridge")
    private var listener: NWListener?
    private var activePort: UInt16 = 0
    private var isReady: Bool = false

    private init() {
        var bytes = [UInt8](repeating: 0, count: 32)
        let rc = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
        if rc == errSecSuccess {
            token = bytes.map { String(format: "%02x", $0) }.joined()
        } else {
            token = UUID().uuidString.replacingOccurrences(of: "-", with: "")
                + UUID().uuidString.replacingOccurrences(of: "-", with: "")
        }
    }

    var isRunning: Bool {
        queue.sync { isReady && activePort > 0 }
    }

    func currentConfig() -> Config? {
        queue.sync {
            guard isReady, activePort > 0 else { return nil }
            return Config(
                endpointURL: "http://127.0.0.1:\(activePort)/owner-auth",
                token: token,
                bridgeID: bridgeID
            )
        }
    }

    func ensureStarted() async -> Config? {
        if let existing = currentConfig() {
            return existing
        }
        return await withCheckedContinuation { continuation in
            queue.async { [weak self] in
                guard let self else {
                    continuation.resume(returning: nil)
                    return
                }
                if self.isReady, self.activePort > 0 {
                    continuation.resume(returning: Config(
                        endpointURL: "http://127.0.0.1:\(self.activePort)/owner-auth",
                        token: self.token,
                        bridgeID: self.bridgeID
                    ))
                    return
                }

                self.listener?.cancel()
                self.listener = nil
                self.activePort = 0
                self.isReady = false

                let params = NWParameters.tcp
                params.requiredLocalEndpoint = NWEndpoint.hostPort(host: .ipv4(.loopback), port: .any)
                guard let newListener = try? NWListener(using: params) else {
                    continuation.resume(returning: nil)
                    return
                }

                var resumed = false
                var timeoutWork: DispatchWorkItem?
                let finishStart: (Config?) -> Void = { cfg in
                    guard !resumed else { return }
                    resumed = true
                    timeoutWork?.cancel()
                    timeoutWork = nil
                    continuation.resume(returning: cfg)
                }

                newListener.stateUpdateHandler = { [weak self] state in
                    guard let self else {
                        finishStart(nil)
                        return
                    }
                    switch state {
                    case .ready:
                        if let port = newListener.port?.rawValue, port > 0 {
                            self.activePort = port
                            self.isReady = true
                            finishStart(Config(
                                endpointURL: "http://127.0.0.1:\(port)/owner-auth",
                                token: self.token,
                                bridgeID: self.bridgeID
                            ))
                        } else {
                            self.isReady = false
                            finishStart(nil)
                        }
                    case .failed, .cancelled:
                        self.isReady = false
                        self.activePort = 0
                        finishStart(nil)
                    default:
                        break
                    }
                }

                newListener.newConnectionHandler = { [weak self] conn in
                    self?.handleConnection(conn)
                }

                self.listener = newListener
                newListener.start(queue: self.queue)

                let work = DispatchWorkItem {
                    finishStart(nil)
                }
                timeoutWork = work
                self.queue.asyncAfter(deadline: .now() + 2.0, execute: work)
            }
        }
    }

    func stop() {
        queue.async { [weak self] in
            self?.listener?.cancel()
            self?.listener = nil
            self?.activePort = 0
            self?.isReady = false
        }
    }

    private func handleConnection(_ conn: NWConnection) {
        conn.start(queue: queue)
        receiveHTTPRequest(on: conn, buffer: Data())
    }

    private func receiveHTTPRequest(on conn: NWConnection, buffer: Data) {
        conn.receive(minimumIncompleteLength: 1, maximumLength: 4096) { [weak self] chunk, _, isComplete, error in
            guard let self else {
                conn.cancel()
                return
            }
            var accumulated = buffer
            if let chunk, !chunk.isEmpty {
                accumulated.append(chunk)
            }
            if accumulated.count > Self.maxRequestBytes {
                self.sendHTTP(conn: conn, statusLine: "413 Payload Too Large", body: Data("{\"verified\":false,\"code\":\"owner_auth_failed\"}".utf8))
                return
            }
            if let parsed = Self.tryParseHTTPRequest(accumulated) {
                self.processRequest(parsed, on: conn)
                return
            }
            if error != nil || isComplete {
                self.sendHTTP(conn: conn, statusLine: "400 Bad Request", body: Data("{\"verified\":false,\"code\":\"owner_auth_failed\"}".utf8))
                return
            }
            self.receiveHTTPRequest(on: conn, buffer: accumulated)
        }
    }

    private struct ParsedHTTPRequest: Sendable {
        let method: String
        let path: String
        let headers: [String: String]
        let body: Data
    }

    private static func tryParseHTTPRequest(_ data: Data) -> ParsedHTTPRequest? {
        let separator = Data([0x0D, 0x0A, 0x0D, 0x0A])
        guard let range = data.range(of: separator) else { return nil }
        let headerData = data[..<range.lowerBound]
        guard let headerText = String(data: headerData, encoding: .utf8) else { return nil }
        let lines = headerText.components(separatedBy: "\r\n")
        guard let requestLine = lines.first else { return nil }
        let parts = requestLine.split(separator: " ", maxSplits: 2)
        guard parts.count >= 2 else { return nil }
        let method = String(parts[0]).uppercased()
        let path = String(parts[1])

        var headers: [String: String] = [:]
        for line in lines.dropFirst() {
            guard let colon = line.firstIndex(of: ":") else { continue }
            let key = line[..<colon].trimmingCharacters(in: .whitespaces).lowercased()
            let val = line[line.index(after: colon)...].trimmingCharacters(in: .whitespaces)
            headers[key] = val
        }

        let contentLength = Int(headers["content-length"] ?? "0") ?? 0
        let bodyStart = range.upperBound
        guard data.count - bodyStart >= contentLength else { return nil }
        let body = Data(data[bodyStart..<(bodyStart + max(0, contentLength))])
        return ParsedHTTPRequest(method: method, path: path, headers: headers, body: body)
    }

    private func processRequest(_ req: ParsedHTTPRequest, on conn: NWConnection) {
        guard req.method == "POST", req.path == "/owner-auth" else {
            sendHTTP(conn: conn, statusLine: "404 Not Found", body: Data("{\"verified\":false,\"code\":\"owner_auth_failed\"}".utf8))
            return
        }
        let expectedAuth = "Bearer \(token)"
        guard let providedAuth = req.headers["authorization"],
              Self.constantTimeEquals(providedAuth, expectedAuth) else {
            sendHTTP(conn: conn, statusLine: "401 Unauthorized", body: Data("{\"verified\":false,\"code\":\"owner_auth_failed\"}".utf8))
            return
        }
        guard let decoded = try? Self.decodeJSON(BridgeRequest.self, from: req.body) else {
            sendHTTP(conn: conn, statusLine: "400 Bad Request", body: Data("{\"verified\":false,\"code\":\"owner_auth_failed\"}".utf8))
            return
        }
        let nonce = decoded.nonce.trimmingCharacters(in: .whitespacesAndNewlines)
        let action = decoded.action.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !nonce.isEmpty, !action.isEmpty else {
            sendHTTP(conn: conn, statusLine: "400 Bad Request", body: Data("{\"verified\":false,\"code\":\"owner_auth_failed\"}".utf8))
            return
        }

        let tokenCopy = self.token
        Task { @MainActor in
            let localizedReason = BiometricGuard.formatOwnerAuthReason(
                action: action,
                deviceName: decoded.deviceName ?? "",
                targetName: decoded.targetName ?? "",
                sasCode: decoded.sasCode ?? "",
                fallbackReason: decoded.reason ?? "",
                forMacOS: true
            )
            let forcePrompt = !(decoded.allowSessionCache ?? false)
            let outcome = await BiometricGuard.authenticateDetailed(
                reason: localizedReason,
                forcePrompt: forcePrompt
            )
            let resp: BridgeResponse
            switch outcome {
            case .verified(let method):
                let proof = Self.computeProof(token: tokenCopy, nonce: nonce, action: action)
                resp = BridgeResponse(verified: true, method: method, proof: proof)
            case .cancelled:
                resp = BridgeResponse(
                    verified: false,
                    code: "owner_auth_cancelled",
                    message: "owner authentication cancelled"
                )
            case .unavailable(let msg):
                resp = BridgeResponse(
                    verified: false,
                    code: "owner_auth_unavailable",
                    message: msg
                )
            case .failed(let msg):
                resp = BridgeResponse(
                    verified: false,
                    code: "owner_auth_failed",
                    message: msg
                )
            }
            let payload = (try? Self.encodeJSON(resp))
                ?? Data("{\"verified\":false,\"code\":\"owner_auth_failed\"}".utf8)
            self.queue.async {
                self.sendHTTP(conn: conn, statusLine: "200 OK", body: payload)
            }
        }
    }

    private func sendHTTP(conn: NWConnection, statusLine: String, body: Data) {
        let header = "HTTP/1.1 \(statusLine)\r\nContent-Type: application/json\r\nContent-Length: \(body.count)\r\nConnection: close\r\n\r\n"
        var wire = Data(header.utf8)
        wire.append(body)
        conn.send(content: wire, completion: .contentProcessed { _ in
            conn.cancel()
        })
    }

    static func computeProof(token: String, nonce: String, action: String) -> String {
        let key = SymmetricKey(data: Data(token.utf8))
        let msg = Data("\(proofPrefix)\(nonce):\(action)".utf8)
        let mac = HMAC<SHA256>.authenticationCode(for: msg, using: key)
        return mac.map { String(format: "%02x", $0) }.joined()
    }

    static func constantTimeEquals(_ lhs: String, _ rhs: String) -> Bool {
        let a = Array(lhs.utf8)
        let b = Array(rhs.utf8)
        guard a.count == b.count else { return false }
        var diff: UInt8 = 0
        for i in 0..<a.count {
            diff |= a[i] ^ b[i]
        }
        return diff == 0
    }
}

/// App-scoped launch-at-login coordinator preserving Pebble Remote Desktop's existing UserDefaults key.
@MainActor
enum PebbleRemoteDesktopLaunchAtLogin {
    static let shared = PebbleMacLaunchAtLoginManager(
        startWithoutWindowKey: "pebble.remoteDesktop.mac.startWithoutWindow"
    )
}

/// Manages the local Go `pebble-remote-desktop` sidecar daemon lifecycle on macOS.
@MainActor
final class MacDaemonManager: ObservableObject {
    static let shared = MacDaemonManager()

    private static let linkPebbleKey = "pebble.remoteDesktop.mac.linkPebble"

    @Published private(set) var isRunning: Bool = false
    @Published private(set) var isStarting: Bool = false
    @Published private(set) var isManagedProcess: Bool = false
    @Published private(set) var isLinkedToPebble: Bool = UserDefaults.standard.bool(forKey: linkPebbleKey)
    @Published private(set) var binaryPath: String? = nil
    @Published private(set) var listenAddress: String = "http://127.0.0.1:7890"
    @Published private(set) var statusText: String = "Stopped"
    @Published private(set) var lastError: String? = nil

    private var process: Process?
    private var stderrHandle: FileHandle?

    private init() {
        binaryPath = Self.resolveBinaryPath()
    }

    /// Resolves the Go daemon binary from env var, app bundle resources, or standard local install paths.
    static func resolveBinaryPath() -> String? {
        let env = ProcessInfo.processInfo.environment
        for key in ["PEBBLE_REMOTE_DAEMON_BIN", "PEBBLE_DAEMON_BIN"] {
            if let custom = env[key]?.trimmingCharacters(in: .whitespacesAndNewlines),
               !custom.isEmpty,
               FileManager.default.isExecutableFile(atPath: custom) {
                return custom
            }
        }

        let bundleCandidates = [
            "bin/pebble-remote-desktop",
            "pebble-remote-desktop"
        ]
        for rel in bundleCandidates {
            if let bundled = Bundle.main.resourceURL?.appendingPathComponent(rel).path,
               FileManager.default.isExecutableFile(atPath: bundled) {
                return bundled
            }
        }
        if let macOSDir = Bundle.main.executableURL?.deletingLastPathComponent() {
            let sidecar = macOSDir.appendingPathComponent("pebble-remote-desktop-daemon").path
            if FileManager.default.isExecutableFile(atPath: sidecar) {
                return sidecar
            }
        }

        let home = FileManager.default.homeDirectoryForCurrentUser.path
        let systemCandidates = [
            "/opt/homebrew/bin/pebble-remote-desktop",
            "/usr/local/bin/pebble-remote-desktop",
            "\(home)/.local/bin/pebble-remote-desktop"
        ]
        for path in systemCandidates where FileManager.default.isExecutableFile(atPath: path) {
            return path
        }
        return nil
    }

    var hasActiveOwnerAuthBridge: Bool {
        isRunning && isManagedProcess && MacOwnerAuthBridge.shared.isRunning
    }

    func startIfNeeded() {
        guard !ProcessInfo.processInfo.arguments.contains("--no-daemon") else {
            statusText = "Disabled (--no-daemon)"
            return
        }
        guard process == nil, !isStarting else { return }
        isStarting = true
        lastError = nil
        statusText = "Checking local host…"

        Task { @MainActor in
            let bridgeConfig = await MacOwnerAuthBridge.shared.ensureStarted()
            let availableBinary = Self.resolveBinaryPath()
            if let runningVersion = await probeLocalHealthVersion() {
                let bundledVersion = (Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String)?
                    .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                let versionMatches = bundledVersion.isEmpty || runningVersion == bundledVersion
                let requiredBridgeID = availableBinary != nil ? bridgeConfig?.bridgeID : nil
                let tokenValid: Bool
                if versionMatches, let existingToken = Self.readLocalSessionToken() {
                    tokenValid = await verifyLocalSessionToken(
                        existingToken,
                        requirePebbleLinked: isLinkedToPebble,
                        expectedOwnerAuthBridgeID: requiredBridgeID
                    )
                } else {
                    tokenValid = false
                }
                if versionMatches && tokenValid {
                    isRunning = true
                    isManagedProcess = false
                    statusText = "Running (External)"
                    isStarting = false
                    NotificationCenter.default.post(name: .pebbleLocalDaemonReady, object: nil)
                    return
                }
                // External daemon is outdated, has a mismatched local-session.token, lacks --link-pebble,
                // or is not wired to this app's native owner-auth bridge; replace it when a binary is available.
                if availableBinary != nil {
                    terminateStaleLocalDaemons()
                    for _ in 0..<25 {
                        if !(await probeLocalHealth()) { break }
                        try? await Task.sleep(nanoseconds: 100_000_000)
                    }
                }
            }

            binaryPath = availableBinary ?? Self.resolveBinaryPath()
            guard let bin = binaryPath else {
                isRunning = false
                isManagedProcess = false
                statusText = "Binary Not Found"
                lastError = "No local pebble-remote-desktop binary found in bundle or PATH."
                isStarting = false
                return
            }

            spawnProcess(binaryPath: bin, bridgeConfig: bridgeConfig)
        }
    }

    private func spawnProcess(binaryPath bin: String, bridgeConfig: MacOwnerAuthBridge.Config?) {
        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: bin)
        var args = ["--addr", "0.0.0.0:7890"]
        if isLinkedToPebble {
            args.append("--link-pebble")
        }
        proc.arguments = args
        var env = ProcessInfo.processInfo.environment
        if let bridgeConfig {
            env["PEBBLE_OWNER_AUTH_URL"] = bridgeConfig.endpointURL
            env["PEBBLE_OWNER_AUTH_TOKEN"] = bridgeConfig.token
            env["PEBBLE_OWNER_AUTH_BRIDGE_ID"] = bridgeConfig.bridgeID
        }
        proc.environment = env

        let logHandle = Self.openLogHandle()
        proc.standardOutput = logHandle ?? FileHandle.nullDevice
        proc.standardError = logHandle ?? FileHandle.standardError

        proc.terminationHandler = { [weak self] terminated in
            Task { @MainActor [weak self] in
                guard let self, self.process === terminated else { return }
                self.process = nil
                try? self.stderrHandle?.close()
                self.stderrHandle = nil
                self.isRunning = false
                self.isManagedProcess = false
                self.isStarting = false
                if terminated.terminationStatus != 0 {
                    self.statusText = "Exited (\(terminated.terminationStatus))"
                    self.lastError = "Local daemon exited with status \(terminated.terminationStatus)."
                } else {
                    self.statusText = "Stopped"
                }
            }
        }

        do {
            try proc.run()
            process = proc
            stderrHandle = logHandle
            isRunning = true
            isManagedProcess = true
            statusText = "Starting (Bundled)…"
            Task { @MainActor [weak self] in
                guard let self else { return }
                var tokenVerified = false
                for _ in 0..<50 {
                    guard self.process === proc, proc.isRunning else { return }
                    if await self.probeLocalHealth(),
                       let token = Self.readLocalSessionToken(),
                       !token.isEmpty,
                       await self.verifyLocalSessionToken(token) {
                        tokenVerified = true
                        break
                    }
                    try? await Task.sleep(nanoseconds: 100_000_000)
                }
                guard self.process === proc, proc.isRunning else { return }
                if tokenVerified {
                    self.statusText = "Running (Bundled)"
                    self.isStarting = false
                    NotificationCenter.default.post(name: .pebbleLocalDaemonReady, object: nil)
                } else {
                    // Keep isStarting true until token verification succeeds or terminationHandler fires,
                    // avoiding premature 401 "Session Expired" banners while the daemon finishes initializing.
                    self.statusText = "Starting (Waiting for session token)…"
                }
            }
        } catch {
            try? logHandle?.close()
            isRunning = false
            isManagedProcess = false
            statusText = "Failed to Start"
            lastError = error.localizedDescription
            isStarting = false
        }
    }

    func stop() {
        if let proc = process, proc.isRunning {
            proc.terminate()
        }
        process = nil
        try? stderrHandle?.close()
        stderrHandle = nil
        isRunning = false
        isManagedProcess = false
        isStarting = false
        statusText = "Stopped"
    }

    func restart() {
        stop()
        startIfNeeded()
    }

    func stopAndWait(includeExternal: Bool = false) async {
        let runningProc = process
        let wasManaged = isManagedProcess
        stop()
        if let runningProc {
            for _ in 0..<25 {
                if !runningProc.isRunning {
                    break
                }
                try? await Task.sleep(nanoseconds: 100_000_000)
            }
        }
        if includeExternal {
            let shouldKillExternal: Bool
            if runningProc == nil {
                shouldKillExternal = true
            } else {
                shouldKillExternal = await probeLocalHealth()
            }
            if shouldKillExternal {
                terminateStaleLocalDaemons()
            }
        }
        if wasManaged || includeExternal {
            for _ in 0..<25 {
                if !(await probeLocalHealth()) {
                    break
                }
                try? await Task.sleep(nanoseconds: 100_000_000)
            }
        }
    }

    func enablePebbleLinkAndRestart() {
        isLinkedToPebble = true
        UserDefaults.standard.set(true, forKey: Self.linkPebbleKey)
        Task { @MainActor in
            await stopAndWait(includeExternal: true)
            startIfNeeded()
        }
    }

    func enablePebbleLinkAndRestartAsync() async {
        isLinkedToPebble = true
        UserDefaults.standard.set(true, forKey: Self.linkPebbleKey)
        await stopAndWait(includeExternal: true)
        startIfNeeded()
    }

    nonisolated static func readLocalSessionToken() -> String? {
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        let path = "\(home)/.pebble-remote-desktop/local-session.token"
        guard let raw = try? String(contentsOfFile: path, encoding: .utf8) else {
            return nil
        }
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? nil : trimmed
    }

    /// Resolves the local Pebble host-daemon (`http://127.0.0.1:3789`) + admin API token so macOS
    /// remote-mesh desktop streams can connect directly to `pebble host-daemon` without an
    /// extra local `:7890` WebSocket reverse-proxy hop.
    nonisolated static func resolveLocalPebbleDirectEndpoint(
        homeDirectory: String = FileManager.default.homeDirectoryForCurrentUser.path,
        environment: [String: String] = ProcessInfo.processInfo.environment
    ) -> (url: URL, token: String)? {
        let rawBase = (environment["PEBBLE_URL"] ?? "http://127.0.0.1:3789")
            .trimmingCharacters(in: .whitespacesAndNewlines)
        guard let url = URL(string: rawBase),
              let host = url.host?.lowercased(),
              host == "127.0.0.1" || host == "localhost" || host == "::1" else {
            return nil
        }
        guard let tok = discoverLocalPebbleAdminAPIToken(homeDirectory: homeDirectory, environment: environment),
              !tok.isEmpty else {
            return nil
        }
        return (url, tok)
    }

    /// Discovers the local Pebble host-daemon admin Bearer token across canonical `bots.json` locations
    /// (picking the freshest modified config when both `Pebble` and `bot-hub` sibling directories exist).
    /// Intentionally excludes vault-scoped `agent-vault.token` (`pbl_vag_...`), which lacks desktop WS scope.
    nonisolated static func discoverLocalPebbleAdminAPIToken(
        homeDirectory: String = FileManager.default.homeDirectoryForCurrentUser.path,
        environment: [String: String] = ProcessInfo.processInfo.environment
    ) -> String? {
        if let envTok = environment["PEBBLE_API_TOKEN"]?.trimmingCharacters(in: .whitespacesAndNewlines),
           !envTok.isEmpty {
            return envTok
        }
        let fm = FileManager.default

        struct PartialConfig: Decodable {
            struct HTTPConfig: Decodable { var apiToken: String? }
            var http: HTTPConfig?
        }

        func readConfigToken(_ path: String) -> (token: String, mtime: Date)? {
            guard let data = fm.contents(atPath: path),
                  let cfg = try? MacOwnerAuthBridge.decodeJSON(PartialConfig.self, from: data),
                  let raw = cfg.http?.apiToken?.trimmingCharacters(in: .whitespacesAndNewlines),
                  !raw.isEmpty else {
                return nil
            }
            let attrs = try? fm.attributesOfItem(atPath: path)
            let mtime = (attrs?[.modificationDate] as? Date) ?? .distantPast
            return (raw, mtime)
        }

        func pickFreshest(in baseDir: String) -> String? {
            let paths = [
                "\(baseDir)/Pebble/config/bots.json",
                "\(baseDir)/pebble/config/bots.json",
                "\(baseDir)/bot-hub/config/bots.json",
            ]
            var best: (token: String, mtime: Date)?
            for p in paths {
                guard let hit = readConfigToken(p) else { continue }
                if let cur = best {
                    if hit.mtime > cur.mtime {
                        best = hit
                    }
                } else {
                    best = hit
                }
            }
            return best?.token
        }

        for envKey in ["PEBBLE_DATA_DIR", "BOT_HUB_DATA_DIR"] {
            if let dir = environment[envKey]?.trimmingCharacters(in: .whitespacesAndNewlines),
               !dir.isEmpty,
               let hit = readConfigToken("\(dir)/config/bots.json") {
                return hit.token
            }
        }
        if !homeDirectory.isEmpty,
           let tok = pickFreshest(in: "\(homeDirectory)/Library/Application Support") {
            return tok
        }
        if let xdg = environment["XDG_CONFIG_HOME"]?.trimmingCharacters(in: .whitespacesAndNewlines),
           !xdg.isEmpty,
           let tok = pickFreshest(in: xdg) {
            return tok
        }
        if !homeDirectory.isEmpty,
           let tok = pickFreshest(in: "\(homeDirectory)/.config") {
            return tok
        }
        if !homeDirectory.isEmpty {
            for legacyPath in ["\(homeDirectory)/.pebble/api.token", "\(homeDirectory)/.bot-hub/api.token"] {
                if let raw = try? String(contentsOfFile: legacyPath, encoding: .utf8) {
                    let tok = raw.trimmingCharacters(in: .whitespacesAndNewlines)
                    if !tok.isEmpty {
                        return tok
                    }
                }
            }
        }
        return nil
    }

    private func terminateStaleLocalDaemons() {
        let killProc = Process()
        killProc.executableURL = URL(fileURLWithPath: "/usr/bin/pkill")
        killProc.arguments = ["-TERM", "-f", "pebble-remote-desktop --addr (127\\.0\\.0\\.1|0\\.0\\.0\\.0):7890"]
        killProc.standardOutput = FileHandle.nullDevice
        killProc.standardError = FileHandle.nullDevice
        try? killProc.run()
        killProc.waitUntilExit()
    }

    func probeLocalHealthVersion() async -> String? {
        guard let url = URL(string: "\(listenAddress)/api/health") else { return nil }
        var req = URLRequest(url: url)
        req.timeoutInterval = 1.5
        do {
            let (data, resp) = try await URLSession.shared.data(for: req)
            if let http = resp as? HTTPURLResponse, (200..<300).contains(http.statusCode) {
                if let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                   let ver = obj["version"] as? String {
                    return ver.trimmingCharacters(in: .whitespacesAndNewlines)
                }
                return ""
            }
        } catch {
            return nil
        }
        return nil
    }

    func probeLocalHealth() async -> Bool {
        return (await probeLocalHealthVersion()) != nil
    }

    func verifyLocalSessionToken(
        _ token: String,
        requirePebbleLinked: Bool = false,
        expectedOwnerAuthBridgeID: String? = nil
    ) async -> Bool {
        let clean = token.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty, let url = URL(string: "\(listenAddress)/api/info") else { return false }
        var req = URLRequest(url: url)
        req.timeoutInterval = 1.5
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        req.setValue("Bearer \(clean)", forHTTPHeaderField: "Authorization")
        do {
            let (data, resp) = try await URLSession.shared.data(for: req)
            if let http = resp as? HTTPURLResponse, (200..<300).contains(http.statusCode) {
                let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any]
                if requirePebbleLinked {
                    guard (obj?["pebbleLinked"] as? Bool) == true else { return false }
                }
                if let expectedBridge = expectedOwnerAuthBridgeID, !expectedBridge.isEmpty {
                    guard (obj?["ownerAuthBridgeId"] as? String) == expectedBridge else { return false }
                }
                return true
            }
        } catch {
            return false
        }
        return false
    }

    private static func openLogHandle() -> FileHandle? {
        guard let base = FileManager.default.urls(for: .libraryDirectory, in: .userDomainMask).first else {
            return nil
        }
        let dir = base.appendingPathComponent("Logs/PebbleRemoteDesktop", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let logURL = dir.appendingPathComponent("daemon.log")
        if !FileManager.default.fileExists(atPath: logURL.path) {
            FileManager.default.createFile(atPath: logURL.path, contents: nil)
        }
        if let fh = try? FileHandle(forWritingTo: logURL) {
            fh.seekToEndOfFile()
            return fh
        }
        return nil
    }
}

/// Detects an existing same-machine, same-user Pebble (bot-hub) Mesh installation or running loopback daemon.
enum MacLocalPebbleDetector {
    private struct BotHubConfigPartial: Decodable {
        struct HTTPConfig: Decodable { var apiToken: String? }
        struct NodeConfig: Decodable { var name: String? }
        var http: HTTPConfig?
        var node: NodeConfig?
    }

    private struct MeshStatusResponse: Decodable {
        var enabled: Bool?
        var peerId: String?
        var connectedPeers: [String]?
    }

    static func detect() async -> LocalSiblingMeshInfo? {
        let fm = FileManager.default
        let home = fm.homeDirectoryForCurrentUser.path

        let configCandidates = [
            "\(home)/Library/Application Support/Pebble/config/bots.json",
            "\(home)/Library/Application Support/bot-hub/config/bots.json",
            "\(home)/.config/Pebble/config/bots.json",
            "\(home)/.config/bot-hub/config/bots.json"
        ]
        var apiToken = MacDaemonManager.discoverLocalPebbleAdminAPIToken(homeDirectory: home) ?? ""
        var configuredNodeName = ""
        for path in configCandidates {
            guard let data = fm.contents(atPath: path),
                  let cfg = try? RemoteClient.decodeJSON(BotHubConfigPartial.self, from: data) else {
                continue
            }
            if configuredNodeName.isEmpty, let n = cfg.node?.name?.trimmingCharacters(in: .whitespacesAndNewlines), !n.isEmpty {
                configuredNodeName = n
                break
            }
        }
        if apiToken.isEmpty,
           let raw = try? String(contentsOfFile: "\(home)/.pebble/agent-vault.token", encoding: .utf8) {
            apiToken = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        }

        let identityCandidates = [
            "\(home)/Library/Application Support/Pebble/state/mesh-identity.json",
            "\(home)/Library/Application Support/bot-hub/state/mesh-identity.json",
            "\(home)/.pebble/mesh-identity.json",
            "\(home)/codespace/bot-hub/state/mesh-identity.json"
        ]
        let hasLocalIdentity = identityCandidates.contains { fm.fileExists(atPath: $0) }
        let fallbackHostName = configuredNodeName.isEmpty
            ? (Host.current().localizedName ?? ProcessInfo.processInfo.hostName)
            : configuredNodeName

        // Strictly probe loopback 127.0.0.1:3789 only (same-machine trust boundary).
        if let url = URL(string: "http://127.0.0.1:3789/api/mesh/status") {
            var req = URLRequest(url: url)
            req.timeoutInterval = 1.2
            req.setValue("application/json", forHTTPHeaderField: "Accept")
            if !apiToken.isEmpty {
                req.setValue("Bearer \(apiToken)", forHTTPHeaderField: "Authorization")
            }
            if let (data, resp) = try? await URLSession.shared.data(for: req),
               let http = resp as? HTTPURLResponse,
               (200..<300).contains(http.statusCode),
               let status = try? RemoteClient.decodeJSON(MeshStatusResponse.self, from: data),
               status.enabled == true {
                let peerID = status.peerId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                let shortID = peerID.isEmpty ? nil : String(peerID.prefix(8))
                return LocalSiblingMeshInfo(
                    appName: "Pebble",
                    nodeName: fallbackHostName,
                    peerCount: status.connectedPeers?.count ?? 0,
                    isRunning: true,
                    peerIDShort: shortID
                )
            }
        }

        if hasLocalIdentity {
            return LocalSiblingMeshInfo(
                appName: "Pebble",
                nodeName: fallbackHostName,
                peerCount: 0,
                isRunning: false,
                peerIDShort: nil
            )
        }

        return nil
    }
}

/// Native macOS NSStatusItem menu bar controller with quick access to computers, autofill, and local daemon.
@MainActor
final class MacStatusBarController: NSObject, NSMenuDelegate {
    static let shared = MacStatusBarController()

    private static let showMenuBarKey = "pebble.remoteDesktop.mac.showMenuBarIcon"

    private weak var client: RemoteClient?
    private var openMainWindow: (() -> Void)?
    private var statusItem: NSStatusItem?
    private let menu = NSMenu()
    private var actions: [Int: () -> Void] = [:]
    private var nextTag = 1

    var showMenuBarIcon: Bool {
        get {
            if UserDefaults.standard.object(forKey: Self.showMenuBarKey) == nil {
                return true
            }
            return UserDefaults.standard.bool(forKey: Self.showMenuBarKey)
        }
        set {
            UserDefaults.standard.set(newValue, forKey: Self.showMenuBarKey)
            updateStatusItem()
        }
    }

    private override init() {
        super.init()
        menu.delegate = self
        menu.autoenablesItems = false
    }

    func configure(client: RemoteClient, openMainWindow: @escaping () -> Void) {
        self.client = client
        self.openMainWindow = openMainWindow
        updateStatusItem()
    }

    func teardown() {
        if let item = statusItem {
            NSStatusBar.system.removeStatusItem(item)
            statusItem = nil
        }
        actions.removeAll()
    }

    func updateStatusItem() {
        let shouldShow = showMenuBarIcon || PebbleRemoteDesktopLaunchAtLogin.shared.isWindowlessSession
        guard shouldShow else {
            if let item = statusItem {
                NSStatusBar.system.removeStatusItem(item)
                statusItem = nil
            }
            return
        }

        if statusItem == nil {
            let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
            item.menu = menu
            statusItem = item
        }

        guard let button = statusItem?.button else { return }
        if let icon = NSImage(named: "MenuBarIcon") {
            icon.isTemplate = true
            button.image = icon
        } else if let sym = NSImage(systemSymbolName: "display", accessibilityDescription: "Pebble Desktop") {
            sym.isTemplate = true
            button.image = sym
        }
        button.imagePosition = .imageOnly
        button.setAccessibilityLabel("Pebble Desktop")
    }

    private func symbolImage(_ name: String) -> NSImage? {
        let cfg = NSImage.SymbolConfiguration(pointSize: 13, weight: .regular)
        let img = NSImage(systemSymbolName: name, accessibilityDescription: nil)?.withSymbolConfiguration(cfg)
        img?.isTemplate = true
        return img
    }

    private func makeActionItem(
        title: String,
        image: NSImage? = nil,
        keyEquivalent: String = "",
        enabled: Bool = true,
        action: @escaping () -> Void
    ) -> NSMenuItem {
        let item = NSMenuItem(title: title, action: #selector(handleMenuItem(_:)), keyEquivalent: keyEquivalent)
        item.target = self
        item.image = image
        item.isEnabled = enabled
        let tag = nextTag
        nextTag += 1
        item.tag = tag
        actions[tag] = action
        return item
    }

    @objc private func handleMenuItem(_ sender: NSMenuItem) {
        actions[sender.tag]?()
    }

    func revealMainWindow(fallbackOpenWindow: (() -> Void)? = nil) {
        let opener = openMainWindow ?? fallbackOpenWindow
        PebbleRemoteDesktopLaunchAtLogin.shared.revealMainWindow(openWindow: opener)
        updateStatusItem()
    }

    private func bringMainWindowFront() {
        revealMainWindow()
    }

    func menuNeedsUpdate(_ menu: NSMenu) {
        menu.removeAllItems()
        actions.removeAll()
        nextTag = 1

        let daemon = MacDaemonManager.shared
        let statusHeader = NSMenuItem(
            title: "Local Host Daemon: \(daemon.statusText)",
            action: nil,
            keyEquivalent: ""
        )
        statusHeader.isEnabled = false
        menu.addItem(statusHeader)

        if let client, client.hasConfiguredHost {
            let hostLabel = client.hostInfo?.hostname ?? client.hostURLString
            let connItem = NSMenuItem(
                title: "Active Host: \(hostLabel)",
                action: nil,
                keyEquivalent: ""
            )
            connItem.isEnabled = false
            menu.addItem(connItem)
        }

        menu.addItem(.separator())

        menu.addItem(makeActionItem(title: "Open Pebble Desktop", image: symbolImage("macwindow")) { [weak self] in
            self?.bringMainWindowFront()
        })

        menu.addItem(makeActionItem(title: "Add Computer…", image: symbolImage("plus"), keyEquivalent: "n") { [weak self] in
            self?.bringMainWindowFront()
            DispatchQueue.main.async {
                NotificationCenter.default.post(name: .pebbleOpenAddComputer, object: nil)
            }
        })

        menu.addItem(makeActionItem(title: "Smart Autofill", image: symbolImage("key.horizontal")) { [weak self] in
            self?.bringMainWindowFront()
            DispatchQueue.main.async {
                NotificationCenter.default.post(name: .pebbleOpenAutofill, object: nil)
            }
        })

        menu.addItem(.separator())

        if daemon.isRunning {
            menu.addItem(makeActionItem(title: "Restart Local Daemon", image: symbolImage("arrow.clockwise")) {
                daemon.restart()
            })
            if daemon.isManagedProcess {
                menu.addItem(makeActionItem(title: "Stop Local Daemon", image: symbolImage("stop.circle")) {
                    daemon.stop()
                })
            }
        } else {
            menu.addItem(makeActionItem(title: "Start Local Daemon", image: symbolImage("play.circle")) {
                daemon.startIfNeeded()
            })
        }

        menu.addItem(.separator())

        menu.addItem(makeActionItem(title: "Check for Updates…", image: symbolImage("arrow.down.circle")) { [weak self] in
            self?.bringMainWindowFront()
            DispatchQueue.main.async {
                NotificationCenter.default.post(name: .pebbleCheckForUpdates, object: nil)
            }
        })

        menu.addItem(makeActionItem(title: "Settings…", image: symbolImage("gearshape"), keyEquivalent: ",") { [weak self] in
            self?.bringMainWindowFront()
            DispatchQueue.main.async {
                NotificationCenter.default.post(name: .pebbleOpenSettings, object: nil)
            }
        })

        menu.addItem(makeActionItem(title: "Quit Pebble Desktop", image: symbolImage("power"), keyEquivalent: "q") {
            NSApp.terminate(nil)
        })
    }
}

/// AppKit delegate for macOS lifecycle (daemon teardown, windowless login start, dock icon reopen).
@MainActor
final class MacAppDelegate: NSObject, NSApplicationDelegate {
    var onReopenWindow: (() -> Void)?

    func applicationWillFinishLaunching(_ notification: Notification) {
        MacSingleInstanceGuard.shared.enforceSingleInstanceOrExit()
        MacSingleInstanceGuard.shared.installRevealObserver { [weak self] in
            self?.revealExistingMainWindow()
        }
        if PebbleRemoteDesktopLaunchAtLogin.shared.evaluateInitialLaunch() {
            MacStatusBarController.shared.updateStatusItem()
        }
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        if PebbleRemoteDesktopLaunchAtLogin.shared.evaluateInitialLaunch() {
            MacStatusBarController.shared.updateStatusItem()
        } else {
            // Ensure the single-window SwiftUI scene is visible and focused on normal launch.
            DispatchQueue.main.async { [weak self] in
                self?.ensureMainWindowVisible()
            }
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) { [weak self] in
                self?.ensureMainWindowVisible()
            }
        }
        PebbleRemoteDesktopLaunchAtLogin.shared.refreshStatus()
        MacDaemonManager.shared.startIfNeeded()
    }

    func applicationDidBecomeActive(_ notification: Notification) {
        PebbleRemoteDesktopLaunchAtLogin.shared.refreshStatus()
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        false
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        if PebbleRemoteDesktopLaunchAtLogin.shared.isWindowlessSession || !flag {
            PebbleRemoteDesktopLaunchAtLogin.shared.revealMainWindow(openWindow: { [weak self] in
                self?.triggerOpenMainWindow()
            })
            MacStatusBarController.shared.updateStatusItem()
            return false
        }
        return true
    }

    private func triggerOpenMainWindow() {
        if let onReopenWindow {
            onReopenWindow()
            return
        }
        // Fallback when SwiftUI has not yet mounted MacWindowHostView (e.g. window closed on previous launch).
        if let windowMenu = NSApp.windowsMenu ?? NSApp.mainMenu?.items.first(where: { $0.title == "Window" })?.submenu,
           let item = windowMenu.items.first(where: { $0.title == "Pebble Desktop" || $0.title == "Pebble Remote Desktop" }) {
            if let action = item.action {
                NSApp.sendAction(action, to: item.target, from: item)
            }
        }
    }

    private func revealExistingMainWindow() {
        PebbleRemoteDesktopLaunchAtLogin.shared.revealMainWindow(openWindow: { [weak self] in
            self?.triggerOpenMainWindow()
        })
        MacStatusBarController.shared.updateStatusItem()
        DispatchQueue.main.async { [weak self] in
            self?.ensureMainWindowVisible()
        }
    }

    private func ensureMainWindowVisible() {
        guard !PebbleRemoteDesktopLaunchAtLogin.shared.isWindowlessSession else { return }
        if NSApp.activationPolicy() != .regular {
            NSApp.setActivationPolicy(.regular)
        }
        if NSApp.isHidden {
            NSApp.unhide(nil)
        }
        if let win = DesktopWindowSizing.registeredMainWindow
            ?? NSApp.windows.first(where: {
                $0.level == .normal
                    && $0.canBecomeMain
                    && !DesktopWindowSizing.isRegisteredRemoteDesktopWindow($0)
            }) {
            if win.isMiniaturized {
                win.deminiaturize(nil)
            }
            if win.alphaValue < 1 {
                win.alphaValue = 1
            }
            win.makeKeyAndOrderFront(nil)
            NSApp.activate(ignoringOtherApps: true)
            return
        }
        PebbleRemoteDesktopLaunchAtLogin.shared.revealMainWindow(openWindow: { [weak self] in
            self?.triggerOpenMainWindow()
        })
    }

    func applicationWillTerminate(_ notification: Notification) {
        MacStatusBarController.shared.teardown()
        MacDaemonManager.shared.stop()
        MacOwnerAuthBridge.shared.stop()
        MacSingleInstanceGuard.shared.release()
    }
}

/// Native macOS Settings section for Menu Bar icon and Launch at Login (App -> General).
struct MacHostMenuBarLoginSectionView: View {
    private var launchManager = PebbleRemoteDesktopLaunchAtLogin.shared
    @State private var showMenuBarIcon: Bool = MacStatusBarController.shared.showMenuBarIcon

    var body: some View {
        Section {
            Toggle("Show Menu Bar Icon", isOn: $showMenuBarIcon)
                .tint(PebbleTheme.success)
                .onChange(of: showMenuBarIcon) { _, next in
                    MacStatusBarController.shared.showMenuBarIcon = next
                }

            Toggle("Launch at Login", isOn: Binding(
                get: { launchManager.isEnabled },
                set: { next in
                    launchManager.setEnabled(next, ensureMenuBar: {
                        if !MacStatusBarController.shared.showMenuBarIcon {
                            MacStatusBarController.shared.showMenuBarIcon = true
                        }
                    })
                    showMenuBarIcon = MacStatusBarController.shared.showMenuBarIcon
                }
            ))
            .tint(PebbleTheme.success)

            VStack(alignment: .leading, spacing: 2) {
                Toggle("Start Without Window", isOn: Binding(
                    get: { launchManager.startWithoutWindow },
                    set: { next in
                        launchManager.setStartWithoutWindow(next, ensureMenuBar: {
                            if !MacStatusBarController.shared.showMenuBarIcon {
                                MacStatusBarController.shared.showMenuBarIcon = true
                            }
                        })
                        showMenuBarIcon = MacStatusBarController.shared.showMenuBarIcon
                    }
                ))
                .tint(PebbleTheme.success)
                .disabled(!launchManager.isEnabled)
                Text("Starts in the menu bar without opening a window at login.")
                    .font(AppFont.font(.caption))
                    .foregroundStyle(.secondary)
            }
            .onAppear {
                launchManager.refreshStatus()
                showMenuBarIcon = MacStatusBarController.shared.showMenuBarIcon
            }

            if launchManager.requiresApproval {
                HStack(spacing: 8) {
                    Label("Approval required in Login Items.", systemImage: "exclamationmark.triangle.fill")
                        .font(AppFont.font(.caption))
                        .foregroundStyle(PebbleTheme.warning)
                    Spacer()
                    Button("Open Login Items") {
                        launchManager.openSystemSettingsLoginItems()
                    }
                    .buttonStyle(.bordered)
                    .controlSize(platformControlSize)
                }
            }

            if !launchManager.lastError.isEmpty {
                Label(launchManager.lastError, systemImage: "exclamationmark.triangle.fill")
                    .font(AppFont.font(.caption))
                    .foregroundStyle(PebbleTheme.warning)
            }
        } header: {
            Text(PebbleI18n.t("settings_menu_bar_login", fallback: "Menu Bar & Login"))
        }
    }
}

/// Native macOS Settings controls for Local Go Daemon lifecycle (Devices & Network -> Advanced).
struct MacHostDaemonControlsView: View {
    @ObservedObject private var daemon = MacDaemonManager.shared

    var body: some View {
        LabeledContent(PebbleI18n.t("settings_host_daemon", fallback: "Local Daemon")) {
            HStack(spacing: 6) {
                Circle()
                    .fill(daemon.isRunning ? PebbleTheme.success : PebbleTheme.textMuted)
                    .frame(width: 7, height: 7)
                Text(daemon.statusText)
                    .foregroundStyle(.secondary)
            }
        }

        if let bin = daemon.binaryPath, !bin.isEmpty {
            LabeledContent("Binary") {
                Text(bin)
                    .font(AppFont.mono(.caption))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
        }

        if let err = daemon.lastError, !err.isEmpty {
            Label(err, systemImage: "exclamationmark.triangle.fill")
                .font(AppFont.font(.caption))
                .foregroundStyle(PebbleTheme.warning)
        }

        HStack(spacing: 8) {
            Button(daemon.isRunning ? "Restart Daemon" : "Start Daemon") {
                if daemon.isRunning {
                    daemon.restart()
                } else {
                    daemon.startIfNeeded()
                }
            }
            .buttonStyle(.bordered)
            .controlSize(platformControlSize)

            if daemon.isManagedProcess && daemon.isRunning {
                Button("Stop", role: .destructive) {
                    daemon.stop()
                }
                .buttonStyle(.bordered)
                .controlSize(platformControlSize)
            }
        }
    }
}

/// Native macOS Settings section combining Menu Bar icon, Launch at Login, and Local Go Daemon lifecycle.
struct MacHostSettingsSectionView: View {
    var body: some View {
        MacHostMenuBarLoginSectionView()
        Section(PebbleI18n.t("settings_host_daemon", fallback: "Local Daemon")) {
            MacHostDaemonControlsView()
        }
    }
}

/// Observes real macOS AppKit window/app visibility (close to menu bar, Start Without Window,
/// miniaturize, occlusion, app hide, resign active) because SwiftUI `scenePhase` remains `.active`
/// on macOS even when the main window is closed or occluded, and preserves/restores the main
/// window's frame (size + position, multi-screen clamped) across close-to-menu-bar and app restarts.
@MainActor
final class MacWindowVisibilityMonitor: ObservableObject {
    @Published private(set) var snapshot: PebbleVisibilitySnapshot

    var onBackgroundTransition: ((_ windowClosed: Bool) -> Void)?

    private let frameStore: MainWindowFrameStore
    private weak var window: NSWindow?
    private var appObservers: [NSObjectProtocol] = []
    private var windowObservers: [NSObjectProtocol] = []
    private var distributedObservers: [NSObjectProtocol] = []
    private var workspaceObservers: [NSObjectProtocol] = []
    private var hasOpenWindow: Bool
    private var isScreenLocked: Bool = false
    private var isSystemOrScreenAsleep: Bool = false
    private var needsFrameRestore: Bool = true
    private var hasPresentedMainWindow: Bool = false
    private var isApplyingProgrammaticFrame: Bool = false
    private var userInteractedSinceRestore: Bool = false
    private var expectedRestoredFrame: CGRect?
    private var lastProgrammaticRestoreAt: Date = .distantPast

    init(frameStore: MainWindowFrameStore = MainWindowFrameStore()) {
        self.frameStore = frameStore
        let windowless = PebbleRemoteDesktopLaunchAtLogin.shared.isWindowlessSession
        self.hasOpenWindow = !windowless
        self.snapshot = PebbleVisibilityPolicy.resolve(
            isWindowlessSession: windowless,
            hasVisibleWindow: !windowless,
            isMiniaturized: false,
            isOccluded: false,
            isAppHidden: NSApp.isHidden,
            isAppActive: NSApp.isActive
        )
        installAppObservers()
    }

    deinit {
        for obs in appObservers {
            NotificationCenter.default.removeObserver(obs)
        }
        for obs in windowObservers {
            NotificationCenter.default.removeObserver(obs)
        }
        let dnc = DistributedNotificationCenter.default()
        for obs in distributedObservers {
            dnc.removeObserver(obs)
        }
        let wsnc = NSWorkspace.shared.notificationCenter
        for obs in workspaceObservers {
            wsnc.removeObserver(obs)
        }
    }

    func attachWindow(_ nextWindow: NSWindow) {
        DesktopWindowSizing.registerMainWindow(nextWindow)
        enforceMinimumSize(on: nextWindow)
        if window === nextWindow {
            if !PebbleRemoteDesktopLaunchAtLogin.shared.isWindowlessSession && nextWindow.isVisible && !hasOpenWindow {
                hasOpenWindow = true
            }
            recompute()
            restoreFrameIfNeeded(for: nextWindow)
            return
        }
        removeWindowObservers()
        window = nextWindow
        needsFrameRestore = true
        hasPresentedMainWindow = false
        userInteractedSinceRestore = false
        expectedRestoredFrame = nil
        if !PebbleRemoteDesktopLaunchAtLogin.shared.isWindowlessSession && nextWindow.isVisible {
            hasOpenWindow = true
        }
        let nc = NotificationCenter.default
        let names: [Notification.Name] = [
            NSWindow.willCloseNotification,
            NSWindow.willStartLiveResizeNotification,
            NSWindow.didEndLiveResizeNotification,
            NSWindow.didResizeNotification,
            NSWindow.didMoveNotification,
            NSWindow.didMiniaturizeNotification,
            NSWindow.didDeminiaturizeNotification,
            NSWindow.didChangeOcclusionStateNotification,
            NSWindow.didBecomeKeyNotification,
            NSWindow.didBecomeMainNotification
        ]
        for name in names {
            let token = nc.addObserver(forName: name, object: nextWindow, queue: .main) { [weak self] note in
                MainActor.assumeIsolated {
                    guard let self, let win = self.window else { return }
                    switch note.name {
                    case NSWindow.willCloseNotification:
                        // Persist synchronously BEFORE unmounting RootView -> Color.clear so
                        // NSHostingController cannot shrink the frame prior to capture.
                        self.persistFrameIfAllowed(for: win)
                        self.needsFrameRestore = true
                        self.hasPresentedMainWindow = false
                        self.userInteractedSinceRestore = false
                        self.expectedRestoredFrame = nil
                        self.hasOpenWindow = false
                        self.recompute()
                    case NSWindow.willStartLiveResizeNotification:
                        if !self.isApplyingProgrammaticFrame {
                            self.userInteractedSinceRestore = true
                        }
                    case NSWindow.didEndLiveResizeNotification:
                        if !self.isApplyingProgrammaticFrame {
                            self.userInteractedSinceRestore = true
                            self.persistFrameIfAllowed(for: win)
                        }
                    case NSWindow.didResizeNotification,
                         NSWindow.didMoveNotification:
                        if !self.isApplyingProgrammaticFrame && !win.inLiveResize {
                            let withinRestoreGrace = Date().timeIntervalSince(self.lastProgrammaticRestoreAt) < 0.25
                            let userDragging = NSEvent.pressedMouseButtons != 0
                            if !withinRestoreGrace || userDragging {
                                if self.hasPresentedMainWindow {
                                    self.userInteractedSinceRestore = true
                                }
                                self.persistFrameIfAllowed(for: win)
                            }
                        }
                    case NSWindow.didBecomeKeyNotification,
                         NSWindow.didBecomeMainNotification,
                         NSWindow.didDeminiaturizeNotification:
                        if !PebbleRemoteDesktopLaunchAtLogin.shared.isWindowlessSession {
                            self.hasOpenWindow = true
                        }
                        self.recompute()
                        self.restoreFrameIfNeeded(for: win)
                    case NSWindow.didChangeOcclusionStateNotification:
                        if !PebbleRemoteDesktopLaunchAtLogin.shared.isWindowlessSession,
                           win.isVisible,
                           win.occlusionState.contains(.visible),
                           !self.hasOpenWindow {
                            self.hasOpenWindow = true
                        }
                        self.recompute()
                        self.restoreFrameIfNeeded(for: win)
                    default:
                        self.recompute()
                    }
                }
            }
            windowObservers.append(token)
        }
        recompute()
        restoreFrameIfNeeded(for: nextWindow)
    }

    func markWindowRevealing() {
        hasOpenWindow = true
        recompute()
        if let win = window {
            restoreFrameIfNeeded(for: win)
        }
    }

    func handleMainWindowMounted() {
        guard let win = window else { return }
        restoreFrameIfNeeded(for: win)
        DispatchQueue.main.async { [weak self, weak win] in
            guard let self, let win, self.window === win else { return }
            self.reverifyRestoredFrameIfNeeded(for: win)
        }
    }

    private func installAppObservers() {
        let nc = NotificationCenter.default
        let names: [Notification.Name] = [
            NSApplication.didBecomeActiveNotification,
            NSApplication.didResignActiveNotification,
            NSApplication.didHideNotification,
            NSApplication.didUnhideNotification,
            NSApplication.willTerminateNotification,
            .pebbleMacWindowRevealing
        ]
        for name in names {
            let token = nc.addObserver(forName: name, object: nil, queue: .main) { [weak self] note in
                MainActor.assumeIsolated {
                    guard let self else { return }
                    if note.name == NSApplication.willTerminateNotification {
                        if self.hasOpenWindow, let win = self.window {
                            self.persistFrameIfAllowed(for: win)
                        }
                        return
                    }
                    if note.name == .pebbleMacWindowRevealing {
                        self.hasOpenWindow = true
                    }
                    self.recompute()
                    if self.hasOpenWindow, let win = self.window {
                        self.restoreFrameIfNeeded(for: win)
                    }
                }
            }
            appObservers.append(token)
        }

        let dnc = DistributedNotificationCenter.default()
        let lockNames: [(Notification.Name, Bool)] = [
            (Notification.Name("com.apple.screenIsLocked"), true),
            (Notification.Name("com.apple.screenIsUnlocked"), false)
        ]
        for (name, locked) in lockNames {
            let token = dnc.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated {
                    guard let self else { return }
                    self.isScreenLocked = locked
                    self.recompute()
                }
            }
            distributedObservers.append(token)
        }

        let wsnc = NSWorkspace.shared.notificationCenter
        let powerNames: [(Notification.Name, Bool)] = [
            (NSWorkspace.screensDidSleepNotification, true),
            (NSWorkspace.screensDidWakeNotification, false),
            (NSWorkspace.willSleepNotification, true),
            (NSWorkspace.didWakeNotification, false)
        ]
        for (name, asleep) in powerNames {
            let token = wsnc.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated {
                    guard let self else { return }
                    self.isSystemOrScreenAsleep = asleep
                    self.recompute()
                }
            }
            workspaceObservers.append(token)
        }
    }

    private func removeWindowObservers() {
        for obs in windowObservers {
            NotificationCenter.default.removeObserver(obs)
        }
        windowObservers.removeAll()
    }

    private func enforceMinimumSize(on win: NSWindow) {
        let minSize = NSSize(
            width: MainWindowFrameSizing.minSize.width,
            height: MainWindowFrameSizing.minSize.height
        )
        if win.contentMinSize.width < minSize.width || win.contentMinSize.height < minSize.height {
            win.contentMinSize = minSize
        }
    }

    private func canPersistFrame(for win: NSWindow) -> Bool {
        guard !isApplyingProgrammaticFrame,
              !PebbleRemoteDesktopLaunchAtLogin.shared.isWindowlessSession,
              hasPresentedMainWindow,
              !win.styleMask.contains(.fullScreen),
              !win.isMiniaturized,
              win.alphaValue > 0.5 else {
            return false
        }
        return MainWindowFrameSizing.isValidFrame(win.frame)
    }

    private func persistFrameIfAllowed(for win: NSWindow) {
        guard canPersistFrame(for: win) else { return }
        frameStore.saveFrame(win.frame)
    }

    private func restoreFrameIfNeeded(for win: NSWindow) {
        guard hasOpenWindow,
              !PebbleRemoteDesktopLaunchAtLogin.shared.isWindowlessSession,
              !win.styleMask.contains(.fullScreen),
              !win.isMiniaturized else {
            return
        }
        enforceMinimumSize(on: win)
        guard needsFrameRestore else { return }

        let availableVisibleFrames = NSScreen.screens.map(\.visibleFrame)
        let fallbackVisible = win.screen?.visibleFrame
            ?? NSScreen.main?.visibleFrame
            ?? availableVisibleFrames.first
            ?? NSRect(x: 0, y: 0, width: 1440, height: 900)
        let target = MainWindowFrameSizing.resolveFrame(
            savedFrame: frameStore.savedFrame(),
            availableVisibleFrames: availableVisibleFrames,
            fallbackVisibleFrame: fallbackVisible
        )

        needsFrameRestore = false
        userInteractedSinceRestore = false
        expectedRestoredFrame = target
        hasPresentedMainWindow = true
        lastProgrammaticRestoreAt = Date()
        applyProgrammaticFrame(target, to: win)

        // Guard against SwiftUI's NSHostingController overriding setFrame during initial
        // view mount or Color.clear -> RootView() transition.
        DispatchQueue.main.async { [weak self, weak win] in
            guard let self, let win, self.window === win else { return }
            self.reverifyRestoredFrameIfNeeded(for: win)
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.08) { [weak self, weak win] in
            guard let self, let win, self.window === win else { return }
            self.reverifyRestoredFrameIfNeeded(for: win)
        }
    }

    private func reverifyRestoredFrameIfNeeded(for win: NSWindow) {
        guard hasOpenWindow,
              !PebbleRemoteDesktopLaunchAtLogin.shared.isWindowlessSession,
              !userInteractedSinceRestore,
              !win.inLiveResize,
              !win.styleMask.contains(.fullScreen),
              !win.isMiniaturized,
              let target = expectedRestoredFrame else {
            return
        }
        applyProgrammaticFrame(target, to: win)
    }

    private func applyProgrammaticFrame(_ target: CGRect, to win: NSWindow) {
        enforceMinimumSize(on: win)
        let current = win.frame
        let needsUpdate = abs(current.origin.x - target.origin.x) > 1.0
            || abs(current.origin.y - target.origin.y) > 1.0
            || abs(current.width - target.width) > 1.0
            || abs(current.height - target.height) > 1.0
        guard needsUpdate else { return }
        isApplyingProgrammaticFrame = true
        win.setFrame(target, display: true, animate: false)
        isApplyingProgrammaticFrame = false
    }

    private func recompute() {
        let windowless = PebbleRemoteDesktopLaunchAtLogin.shared.isWindowlessSession
        if windowless {
            hasOpenWindow = false
        }
        let isMini = window?.isMiniaturized ?? false
        let isOccluded: Bool = {
            guard let w = window else { return false }
            return !w.occlusionState.contains(.visible)
        }()
        let next = PebbleVisibilityPolicy.resolve(
            isWindowlessSession: windowless,
            hasVisibleWindow: hasOpenWindow,
            isMiniaturized: isMini,
            isOccluded: isOccluded,
            isAppHidden: NSApp.isHidden,
            isAppActive: NSApp.isActive,
            isScreenLocked: isScreenLocked,
            isSystemOrScreenAsleep: isSystemOrScreenAsleep
        )
        let prev = snapshot
        if next != prev {
            snapshot = next
            if (prev.isMainContentVisible && !next.isMainContentVisible)
                || (prev.isMainWindowOpen && !next.isMainWindowOpen) {
                onBackgroundTransition?(!next.isMainWindowOpen)
            }
        }
    }
}

private final class MacWindowVisibilityAttachNSView: NSView {
    let monitor: MacWindowVisibilityMonitor

    init(monitor: MacWindowVisibilityMonitor) {
        self.monitor = monitor
        super.init(frame: .zero)
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        guard let window else { return }
        MainActor.assumeIsolated {
            monitor.attachWindow(window)
        }
    }
}

struct MacWindowVisibilityAttachView: NSViewRepresentable {
    let monitor: MacWindowVisibilityMonitor

    func makeNSView(context: Context) -> NSView {
        MacWindowVisibilityAttachNSView(monitor: monitor)
    }

    func updateNSView(_ nsView: NSView, context: Context) {
        if let win = nsView.window {
            monitor.attachWindow(win)
        }
    }
}

/// Observes a standalone macOS Remote Desktop window for miniaturize, app hide, occlusion,
/// screen lock, and display/system sleep so live capture/streaming pauses immediately while
/// keeping dual-monitor unfocused visible windows running smoothly.
@MainActor
final class MacRemoteDesktopWindowMonitor: ObservableObject {
    @Published private(set) var shouldPauseStream: Bool = false

    var onPauseChanged: ((Bool) -> Void)?

    private weak var window: NSWindow?
    private var appObservers: [NSObjectProtocol] = []
    private var windowObservers: [NSObjectProtocol] = []
    private var distributedObservers: [NSObjectProtocol] = []
    private var workspaceObservers: [NSObjectProtocol] = []
    private var isScreenLocked: Bool = false
    private var isSystemOrScreenAsleep: Bool = false

    init() {
        let nc = NotificationCenter.default
        for name in [NSApplication.didHideNotification, NSApplication.didUnhideNotification] {
            let token = nc.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.recompute() }
            }
            appObservers.append(token)
        }

        let dnc = DistributedNotificationCenter.default()
        for (name, locked) in [
            (Notification.Name("com.apple.screenIsLocked"), true),
            (Notification.Name("com.apple.screenIsUnlocked"), false)
        ] {
            let token = dnc.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated {
                    guard let self else { return }
                    self.isScreenLocked = locked
                    self.recompute()
                }
            }
            distributedObservers.append(token)
        }

        let wsnc = NSWorkspace.shared.notificationCenter
        for (name, asleep) in [
            (NSWorkspace.screensDidSleepNotification, true),
            (NSWorkspace.screensDidWakeNotification, false),
            (NSWorkspace.willSleepNotification, true),
            (NSWorkspace.didWakeNotification, false)
        ] {
            let token = wsnc.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated {
                    guard let self else { return }
                    self.isSystemOrScreenAsleep = asleep
                    self.recompute()
                }
            }
            workspaceObservers.append(token)
        }
    }

    deinit {
        for obs in appObservers { NotificationCenter.default.removeObserver(obs) }
        for obs in windowObservers { NotificationCenter.default.removeObserver(obs) }
        let dnc = DistributedNotificationCenter.default()
        for obs in distributedObservers { dnc.removeObserver(obs) }
        let wsnc = NSWorkspace.shared.notificationCenter
        for obs in workspaceObservers { wsnc.removeObserver(obs) }
    }

    func attachWindow(_ nextWindow: NSWindow) {
        if window === nextWindow {
            recompute()
            return
        }
        for obs in windowObservers {
            NotificationCenter.default.removeObserver(obs)
        }
        windowObservers.removeAll()
        window = nextWindow

        let nc = NotificationCenter.default
        let names: [Notification.Name] = [
            NSWindow.didMiniaturizeNotification,
            NSWindow.didDeminiaturizeNotification,
            NSWindow.didChangeOcclusionStateNotification
        ]
        for name in names {
            let token = nc.addObserver(forName: name, object: nextWindow, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.recompute() }
            }
            windowObservers.append(token)
        }
        recompute()
    }

    private func recompute() {
        let isMini = window?.isMiniaturized ?? false
        let isOccluded: Bool = {
            guard let w = window else { return false }
            return !w.occlusionState.contains(.visible)
        }()
        let next = isMini || isOccluded || NSApp.isHidden || isScreenLocked || isSystemOrScreenAsleep
        if next != shouldPauseStream {
            shouldPauseStream = next
            onPauseChanged?(next)
        }
    }
}

private final class MacRemoteDesktopWindowAttachNSView: NSView {
    let monitor: MacRemoteDesktopWindowMonitor

    init(monitor: MacRemoteDesktopWindowMonitor) {
        self.monitor = monitor
        super.init(frame: .zero)
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        guard let window else { return }
        MainActor.assumeIsolated {
            monitor.attachWindow(window)
        }
    }
}

struct MacRemoteDesktopWindowAttachView: NSViewRepresentable {
    let monitor: MacRemoteDesktopWindowMonitor

    func makeNSView(context: Context) -> NSView {
        MacRemoteDesktopWindowAttachNSView(monitor: monitor)
    }

    func updateNSView(_ nsView: NSView, context: Context) {
        if let win = nsView.window {
            monitor.attachWindow(win)
        }
    }
}
#endif
