#if os(macOS)
import AppKit
import Combine
import Foundation
import PebbleDesktopKit
import SwiftUI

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
            if let runningVersion = await probeLocalHealthVersion() {
                let bundledVersion = (Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String)?
                    .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                let versionMatches = bundledVersion.isEmpty || runningVersion == bundledVersion
                let tokenValid: Bool
                if versionMatches, let existingToken = Self.readLocalSessionToken() {
                    tokenValid = await verifyLocalSessionToken(existingToken, requirePebbleLinked: isLinkedToPebble)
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
                // External daemon is outdated, has a mismatched local-session.token, or lacks --link-pebble; replace it.
                terminateStaleLocalDaemons()
                for _ in 0..<25 {
                    if !(await probeLocalHealth()) { break }
                    try? await Task.sleep(nanoseconds: 100_000_000)
                }
            }

            binaryPath = Self.resolveBinaryPath()
            guard let bin = binaryPath else {
                isRunning = false
                isManagedProcess = false
                statusText = "Binary Not Found"
                lastError = "No local pebble-remote-desktop binary found in bundle or PATH."
                isStarting = false
                return
            }

            spawnProcess(binaryPath: bin)
        }
    }

    private func spawnProcess(binaryPath bin: String) {
        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: bin)
        var args = ["--addr", "0.0.0.0:7890"]
        if isLinkedToPebble {
            args.append("--link-pebble")
        }
        proc.arguments = args
        proc.environment = ProcessInfo.processInfo.environment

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
        let decoder = JSONDecoder()

        struct PartialConfig: Decodable {
            struct HTTPConfig: Decodable { var apiToken: String? }
            var http: HTTPConfig?
        }

        func readConfigToken(_ path: String) -> (token: String, mtime: Date)? {
            guard let data = fm.contents(atPath: path),
                  let cfg = try? decoder.decode(PartialConfig.self, from: data),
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

    func verifyLocalSessionToken(_ token: String, requirePebbleLinked: Bool = false) async -> Bool {
        let clean = token.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty, let url = URL(string: "\(listenAddress)/api/info") else { return false }
        var req = URLRequest(url: url)
        req.timeoutInterval = 1.5
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        req.setValue("Bearer \(clean)", forHTTPHeaderField: "Authorization")
        do {
            let (data, resp) = try await URLSession.shared.data(for: req)
            if let http = resp as? HTTPURLResponse, (200..<300).contains(http.statusCode) {
                if requirePebbleLinked {
                    if let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                       let linked = obj["pebbleLinked"] as? Bool {
                        return linked
                    }
                    return false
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
        let decoder = RemoteClient.sharedJSONDecoder
        for path in configCandidates {
            guard let data = fm.contents(atPath: path),
                  let cfg = try? decoder.decode(BotHubConfigPartial.self, from: data) else {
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
               let status = try? decoder.decode(MeshStatusResponse.self, from: data),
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

    private func bringMainWindowFront() {
        PebbleRemoteDesktopLaunchAtLogin.shared.revealMainWindow(openWindow: openMainWindow)
        updateStatusItem()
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

    private func ensureMainWindowVisible() {
        guard !PebbleRemoteDesktopLaunchAtLogin.shared.isWindowlessSession else { return }
        if NSApp.activationPolicy() != .regular {
            NSApp.setActivationPolicy(.regular)
        }
        if let win = NSApp.windows.first(where: { $0.level == .normal && $0.canBecomeMain }) {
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
#endif
