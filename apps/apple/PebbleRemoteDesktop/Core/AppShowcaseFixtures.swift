#if DEBUG
import Foundation
import PebbleDesktopKit
import SwiftUI
#if canImport(UIKit)
import UIKit
#elseif canImport(AppKit)
import AppKit
#endif

enum AppShowcaseScene: String, CaseIterable {
    case computers
    case desktop
    case terminal
    case vault
    case onboarding

    static var current: AppShowcaseScene? {
        for arg in ProcessInfo.processInfo.arguments {
            if arg.hasPrefix("--showcase=") {
                let raw = String(arg.dropFirst("--showcase=".count))
                    .trimmingCharacters(in: .whitespacesAndNewlines)
                    .lowercased()
                return AppShowcaseScene(rawValue: raw)
            }
        }
        return nil
    }
}

@MainActor
enum AppShowcaseFixtures {
    static var currentScene: AppShowcaseScene? {
        AppShowcaseScene.current
    }

    static var isActive: Bool {
        currentScene != nil
    }

    static var isChinese: Bool {
        if let arg = ProcessInfo.processInfo.arguments.first(where: { $0.hasPrefix("--showcase-lang=") }) {
            let val = String(arg.dropFirst("--showcase-lang=".count)).trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            return val.hasPrefix("zh")
        }
        if let udLang = UserDefaults.standard.stringArray(forKey: "AppleLanguages")?.first?.lowercased(), !udLang.isEmpty {
            return udLang.hasPrefix("zh")
        }
        if let first = Locale.preferredLanguages.first?.lowercased(), first.hasPrefix("zh") {
            return true
        }
        return false
    }

    static let latencyBadgesByPeerID: [String: String] = [
        "peer-mbp-m4-max": "1.8 ms · LAN",
        "local": "1.8 ms · LAN",
        "peer-mac-studio": "9 ms · QUIC",
        "peer-ubuntu-4090": "18 ms · Tailcat",
        "peer-win-dev": "24 ms · QUIC",
    ]

    static func latencyBadge(for peerID: String) -> String? {
        guard isActive else { return nil }
        return latencyBadgesByPeerID[peerID]
    }

    static func totpFixtures() -> [String: TOTPCodeResponse] {
        [
            "vault-github-ent": TOTPCodeResponse(code: "482917", remainingSec: 23, period: 30),
            "vault-cloudflare-zt": TOTPCodeResponse(code: "739204", remainingSec: 17, period: 30),
        ]
    }

    private static var hasApplied = false

    static func applyIfNeeded(client: RemoteClient, terminalStore: TerminalWorkspaceStore? = nil) {
        guard let scene = currentScene else { return }

        if !hasApplied {
            hasApplied = true

            if ProcessInfo.processInfo.arguments.contains("--showcase-appearance=dark") {
                client.appAppearance = .dark
            } else {
                client.appAppearance = .light
            }

            #if canImport(UIKit)
            if ProcessInfo.processInfo.arguments.contains("--showcase-landscape") {
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.12) {
                    for connected in UIApplication.shared.connectedScenes {
                        if let ws = connected as? UIWindowScene {
                            ws.requestGeometryUpdate(.iOS(interfaceOrientations: .landscapeRight)) { _ in }
                        }
                    }
                }
            }
            #elseif canImport(AppKit)
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) {
                NSApp.activate(ignoringOtherApps: true)
                if let win = NSApp.windows.first {
                    win.setContentSize(NSSize(width: 1280, height: 800))
                    win.center()
                    win.makeKeyAndOrderFront(nil)
                }
            }
            #endif

            client.hostURLString = "https://mbp-m4-max.mesh.local:7890"
            client.activeComputerName = "MacBook Pro M4 Max"
            client.activeDesktopTarget = "local"
            client.isUnauthorized = false
            client.meshPeersSyncError = nil
            client.biometricLockEnabled = false
            client.pairingStatusMessage = nil

            client.hostInfo = HostInfo(
                hostname: "MacBook Pro M4 Max",
                os: "darwin",
                arch: "arm64",
                nodeId: "peer-mbp-m4-max",
                permissions: HostPermissions(screenRecording: true, accessibility: true, unknown: false),
                displays: [
                    DisplayInfo(id: "main", name: "Liquid Retina XDR", width: 3456, height: 2234, primary: true)
                ]
            )

            client.savedHosts = [
                SavedHost(id: "host-mbp", name: "MacBook Pro M4 Max", url: "https://mbp-m4-max.mesh.local:7890", lastConnectedAt: Date())
            ]

            let peers: [MeshPeer] = [
                MeshPeer(
                    id: "peer-mbp-m4-max",
                    peerId: "peer-mbp-m4-max",
                    deviceName: "MacBook Pro M4 Max",
                    os: "darwin",
                    arch: "arm64",
                    online: true,
                    isSelf: true,
                    hostUrl: "https://mbp-m4-max.mesh.local:7890",
                    desktopTarget: "local",
                    source: "pebble-mesh",
                    allowPeerView: true,
                    allowPeerControl: true
                ),
                MeshPeer(
                    id: "peer-mac-studio",
                    peerId: "peer-mac-studio",
                    deviceName: "Mac Studio Ultra",
                    os: "darwin",
                    arch: "arm64",
                    online: true,
                    isSelf: false,
                    hostUrl: "https://mac-studio.mesh.local:7890",
                    desktopTarget: "host:peer-mac-studio",
                    source: "pebble-mesh",
                    allowPeerView: true,
                    allowPeerControl: true
                ),
                MeshPeer(
                    id: "peer-ubuntu-4090",
                    peerId: "peer-ubuntu-4090",
                    deviceName: "Ubuntu RTX 4090",
                    os: "linux",
                    arch: "amd64",
                    online: true,
                    isSelf: false,
                    hostUrl: "https://ubuntu-4090.mesh.local:7890",
                    desktopTarget: "host:peer-ubuntu-4090",
                    source: "pebble-mesh",
                    allowPeerView: true,
                    allowPeerControl: true
                ),
                MeshPeer(
                    id: "peer-win-dev",
                    peerId: "peer-win-dev",
                    deviceName: "Windows Dev Box",
                    os: "windows",
                    arch: "amd64",
                    online: true,
                    isSelf: false,
                    hostUrl: "https://win-dev.mesh.local:7890",
                    desktopTarget: "host:peer-win-dev",
                    source: "pebble-mesh",
                    allowPeerView: true,
                    allowPeerControl: true
                ),
            ]
            client.meshPeers = peers
            client.pairedPeers = peers
            client.reachableHostURLs = Set(peers.compactMap { $0.hostUrl?.lowercased() })

            client.vaultItems = [
                VaultItem(
                    id: "vault-github-ent",
                    kind: "website_login",
                    title: "GitHub Enterprise",
                    subtitle: "X25519 + ML-KEM-1024",
                    username: "dev@pebble-demo.example",
                    url: "https://github.pebble-demo.example",
                    hosts: ["github.pebble-demo.example"],
                    hasTotp: true,
                    updatedAt: "2026-12-19T18:42:00Z",
                    otpType: "totp",
                    hasRecoveryCodes: true
                ),
                VaultItem(
                    id: "vault-ssh-bastion",
                    kind: "ssh_key",
                    subtype: "ssh",
                    title: "Production Bastion",
                    subtitle: "Ed25519 · Hardware Sealed",
                    username: "deploy",
                    hosts: ["bastion.demo.internal"],
                    updatedAt: "2026-12-18T11:20:00Z",
                    sshFingerprint: "SHA256:9xK2mN8pQ4rT7vW1yZ3bC5eG6hJ0kL",
                    sshAlgorithm: "ssh-ed25519",
                    sshHost: "bastion.demo.internal",
                    sshPort: 22
                ),
                VaultItem(
                    id: "vault-api-tokens",
                    kind: "system_key",
                    subtype: "api_env",
                    title: "AI Inference API Keys",
                    subtitle: "Zero-Clipboard Env Inject",
                    envKeys: ["ANTHROPIC_API_KEY", "OPENAI_API_KEY"],
                    updatedAt: "2026-12-17T09:15:00Z"
                ),
                VaultItem(
                    id: "vault-macos-admin",
                    kind: "system_key",
                    subtype: "os_password",
                    title: "MacBook Pro M4 Max",
                    subtitle: "macOS Admin Password",
                    username: "alex",
                    hosts: ["mbp-m4-max.mesh.local"],
                    updatedAt: "2026-12-16T22:05:00Z"
                ),
                VaultItem(
                    id: "vault-cloudflare-zt",
                    kind: "website_login",
                    title: "Cloudflare Zero Trust",
                    subtitle: "X25519 + ML-KEM-1024",
                    username: "ops@pebble-demo.example",
                    url: "https://dash.cloudflare.com",
                    hosts: ["dash.cloudflare.com"],
                    hasTotp: true,
                    updatedAt: "2026-12-15T14:30:00Z",
                    otpType: "totp"
                ),
            ]

            client.auditEvents = [
                AuditEvent(
                    occurredAt: "2026-12-20T08:12:04Z",
                    action: "autofill_execute",
                    outcome: "success",
                    reason: "Verified focus hash · X25519+ML-KEM-1024",
                    mode: "totp_and_password",
                    itemId: "vault-github-ent",
                    clipboardTouched: false
                ),
                AuditEvent(
                    occurredAt: "2026-12-20T07:55:19Z",
                    action: "ssh_env_inject",
                    outcome: "success",
                    reason: "Direct PTY inject on Ubuntu RTX 4090",
                    mode: "env_keys",
                    itemId: "vault-api-tokens",
                    clipboardTouched: false
                ),
                AuditEvent(
                    occurredAt: "2026-12-19T22:41:08Z",
                    action: "totp_reveal",
                    outcome: "success",
                    reason: "Local Face ID gate passed",
                    mode: "totp",
                    itemId: "vault-cloudflare-zt",
                    clipboardTouched: false
                ),
            ]

            #if canImport(UIKit)
            let mbpThumb = renderWorkstationImage(
                size: CGSize(width: 1280, height: 720),
                variant: .macbookIDE
            )
            let studioThumb = renderWorkstationImage(
                size: CGSize(width: 1280, height: 720),
                variant: .macStudioBuild
            )
            let ubuntuThumb = renderWorkstationImage(
                size: CGSize(width: 1280, height: 720),
                variant: .ubuntuGPU
            )
            let winThumb = renderWorkstationImage(
                size: CGSize(width: 1280, height: 720),
                variant: .windowsDev
            )

            var thumbs: [String: Data] = [:]
            if let data = mbpThumb.jpegData(compressionQuality: 0.9) {
                thumbs["peer-mbp-m4-max"] = data
                thumbs["local"] = data
            }
            if let data = studioThumb.jpegData(compressionQuality: 0.9) {
                thumbs["peer-mac-studio"] = data
            }
            if let data = ubuntuThumb.jpegData(compressionQuality: 0.9) {
                thumbs["peer-ubuntu-4090"] = data
            }
            if let data = winThumb.jpegData(compressionQuality: 0.9) {
                thumbs["peer-win-dev"] = data
            }
            client.peerThumbnails = thumbs

            let desktopHero = renderWorkstationImage(
                size: CGSize(width: 2560, height: 1440),
                variant: .macbookIDE
            )
            let ds = client.desktopSession
            ds.state = .streaming(tier: .v2HEVC)
            ds.isConnected = true
            ds.fps = 60
            ds.targetFPS = 60
            ds.effectiveFPS = 60
            ds.rttMs = 2
            ds.liveBitrateKbps = 18400
            ds.frameDropCount = 0
            ds.lastFreezeMs = 0
            ds.codecLabel = "HEVC · QUIC"
            ds.videoWidth = 2560
            ds.videoHeight = 1440
            ds.viewOnly = false
            ds.remotePlatform = "darwin"
            ds.displays = [
                DesktopDisplayInfo(id: 0, name: "Built-in Retina Display", width: 2560, height: 1440, isPrimary: true)
            ]
            ds.activeDisplayId = 0
            ds.stillImage = desktopHero
            ds.hasLiveVideoFrame = false
            #elseif canImport(AppKit)
            let thumbDir = "/tmp/pebble-showcase-macos-thumbs"
            let thumbMap: [(String, String)] = [
                ("peer-mbp-m4-max", "mbp.jpg"),
                ("local", "mbp.jpg"),
                ("peer-mac-studio", "studio.jpg"),
                ("peer-ubuntu-4090", "ubuntu.jpg"),
                ("peer-win-dev", "win.jpg"),
            ]
            var thumbs: [String: Data] = [:]
            for (peerId, fname) in thumbMap {
                if let d = try? Data(contentsOf: URL(fileURLWithPath: "\(thumbDir)/\(fname)")) {
                    thumbs[peerId] = d
                }
            }
            client.peerThumbnails = thumbs

            let ds = client.desktopSession
            ds.state = .streaming(tier: .v2HEVC)
            ds.isConnected = true
            ds.fps = 60
            ds.targetFPS = 60
            ds.effectiveFPS = 60
            ds.rttMs = 2
            ds.liveBitrateKbps = 18400
            ds.frameDropCount = 0
            ds.lastFreezeMs = 0
            ds.codecLabel = "HEVC · QUIC"
            ds.videoWidth = 2560
            ds.videoHeight = 1440
            ds.viewOnly = false
            ds.remotePlatform = "darwin"
            ds.displays = [
                DesktopDisplayInfo(id: 0, name: "Built-in Retina Display", width: 2560, height: 1440, isPrimary: true)
            ]
            ds.activeDisplayId = 0
            if let heroImg = NSImage(contentsOfFile: "\(thumbDir)/desktop_hero.jpg") {
                ds.stillImage = heroImg
            }
            ds.hasLiveVideoFrame = false
            #endif
        }

        if let terminalStore, terminalStore.tabs.isEmpty {
            seedTerminalWorkspace(terminalStore)
        }
    }

    private static func seedTerminalWorkspace(_ store: TerminalWorkspaceStore) {
        store.targets = [
            TerminalTarget(id: "local", name: "MacBook Pro M4 Max", local: true, hostId: "peer-mbp-m4-max", os: "darwin", arch: "arm64", online: true, kind: "host", hostUrl: "https://mbp-m4-max.mesh.local:7890"),
            TerminalTarget(id: "host:peer-mac-studio", name: "Mac Studio Ultra", local: false, hostId: "peer-mac-studio", os: "darwin", arch: "arm64", online: true, kind: "host", hostUrl: "https://mac-studio.mesh.local:7890"),
            TerminalTarget(id: "host:peer-ubuntu-4090", name: "Ubuntu RTX 4090", local: false, hostId: "peer-ubuntu-4090", os: "linux", arch: "amd64", online: true, kind: "host", hostUrl: "https://ubuntu-4090.mesh.local:7890"),
        ]
        store.selectedTargetID = "local"

        let tab1 = TerminalTabItem(
            info: TerminalSessionInfo(
                id: "term-demo-1",
                botId: nil,
                title: "zsh — pebble",
                target: "local",
                targetName: "MacBook Pro M4 Max",
                cwd: "~/codespace/pebble-remote-desktop",
                shell: "/bin/zsh",
                status: "running",
                exitCode: nil,
                cols: 90,
                rows: 32,
                createdAt: "2026-12-20T08:00:00Z",
                lastActivityAt: "2026-12-20T08:15:00Z"
            )
        )
        tab1.controller.seedShowcaseOutput(sampleTerminalANSI)

        let tab2 = TerminalTabItem(
            info: TerminalSessionInfo(
                id: "term-demo-2",
                botId: nil,
                title: "bash — gpu-train",
                target: "host:peer-ubuntu-4090",
                targetName: "Ubuntu RTX 4090",
                cwd: "/srv/models",
                shell: "/bin/bash",
                status: "running",
                exitCode: nil,
                cols: 90,
                rows: 32,
                createdAt: "2026-12-20T07:50:00Z",
                lastActivityAt: "2026-12-20T08:14:00Z"
            )
        )
        tab2.controller.seedShowcaseOutput(sampleUbuntuANSI)

        store.tabs = [tab1, tab2]
        store.activeTabID = tab1.id
        store.errorMessage = nil
    }

    private static let sampleTerminalANSI: String = {
        let lines = [
            "\u{1B}[38;5;74m╭──────────────────────────────────────────────────────────────╮\u{1B}[0m",
            "\u{1B}[38;5;74m│\u{1B}[0m \u{1B}[1mPebble Desktop Terminal\u{1B}[0m · \u{1B}[32m● Direct QUIC\u{1B}[0m · 1.8 ms RTT       \u{1B}[38;5;74m│\u{1B}[0m",
            "\u{1B}[38;5;74m╰──────────────────────────────────────────────────────────────╯\u{1B}[0m",
            "",
            "\u{1B}[36malex@mbp-m4-max\u{1B}[0m \u{1B}[33m~/codespace/pebble-desktop\u{1B}[0m \u{1B}[32m(main)\u{1B}[0m",
            "\u{1B}[1;37m❯\u{1B}[0m git status -sb",
            "## main...origin/main",
            " M apps/apple/PebbleRemoteDesktop/Core/SmoothDesktopSession.swift",
            "",
            "\u{1B}[36malex@mbp-m4-max\u{1B}[0m \u{1B}[33m~/codespace/pebble-desktop\u{1B}[0m \u{1B}[32m(main)\u{1B}[0m",
            "\u{1B}[1;37m❯\u{1B}[0m cargo test --release --package pebble-quic-transport",
            "   \u{1B}[32mCompiling\u{1B}[0m pebble-quic-transport v2.4.0",
            "    \u{1B}[32mFinished\u{1B}[0m `release` profile [optimized] in 3.41s",
            "     \u{1B}[32mRunning\u{1B}[0m unittests src/lib.rs",
            "",
            "running 14 tests",
            "test crypto::pq_handshake_x25519_mlkem1024 ... \u{1B}[32mok\u{1B}[0m",
            "test stream::hevc_idr_recovery_under_loss  ... \u{1B}[32mok\u{1B}[0m",
            "test stream::pacing_60fps_lan_jitter       ... \u{1B}[32mok\u{1B}[0m",
            "test mesh::tailcat_fallback_seamless       ... \u{1B}[32mok\u{1B}[0m",
            "",
            "test result: \u{1B}[32mok\u{1B}[0m. 14 passed; 0 failed; 0 ignored; 0.42s",
            "",
            "\u{1B}[36malex@mbp-m4-max\u{1B}[0m \u{1B}[33m~/codespace/pebble-desktop\u{1B}[0m \u{1B}[32m(main)\u{1B}[0m",
            "\u{1B}[1;37m❯\u{1B}[0m pebble mesh status",
            "  \u{1B}[32m●\u{1B}[0m MacBook Pro M4 Max   \u{1B}[2m1.8 ms  LAN      HEVC 60fps\u{1B}[0m",
            "  \u{1B}[32m●\u{1B}[0m Mac Studio Ultra     \u{1B}[2m9.0 ms  QUIC     HEVC 60fps\u{1B}[0m",
            "  \u{1B}[32m●\u{1B}[0m Ubuntu RTX 4090      \u{1B}[2m18 ms   Tailcat  AV1  60fps\u{1B}[0m",
            "  \u{1B}[32m●\u{1B}[0m Windows Dev Box      \u{1B}[2m24 ms   QUIC     H264 60fps\u{1B}[0m",
            "",
            "\u{1B}[36malex@mbp-m4-max\u{1B}[0m \u{1B}[33m~/codespace/pebble-desktop\u{1B}[0m \u{1B}[32m(main)\u{1B}[0m",
            "\u{1B}[1;37m❯\u{1B}[0m \u{1B}[7m \u{1B}[0m"
        ]
        return lines.joined(separator: "\r\n")
    }()

    private static let sampleUbuntuANSI: String = {
        let lines = [
            "\u{1B}[32malex@ubuntu-4090\u{1B}[0m:\u{1B}[34m/srv/models\u{1B}[0m$ nvidia-smi --query-gpu=name,utilization.gpu,memory.used --format=csv",
            "name, utilization.gpu [%], memory.used [MiB]",
            "NVIDIA GeForce RTX 4090, 94 %, 19842 MiB",
            "",
            "\u{1B}[32malex@ubuntu-4090\u{1B}[0m:\u{1B}[34m/srv/models\u{1B}[0m$ tail -n 3 train.log",
            "[epoch 12/20] step=4820 loss=0.1428 lr=2.4e-5 tok/s=48,210",
            "[epoch 12/20] step=4840 loss=0.1419 lr=2.4e-5 tok/s=48,305",
            "[epoch 12/20] step=4860 loss=0.1411 lr=2.4e-5 tok/s=48,288",
            "\u{1B}[32malex@ubuntu-4090\u{1B}[0m:\u{1B}[34m/srv/models\u{1B}[0m$ \u{1B}[7m \u{1B}[0m"
        ]
        return lines.joined(separator: "\r\n")
    }()

    #if canImport(UIKit)
    private enum WorkstationVariant {
        case macbookIDE
        case macStudioBuild
        case ubuntuGPU
        case windowsDev
    }

    private static func renderWorkstationImage(size: CGSize, variant: WorkstationVariant) -> UIImage {
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1.0
        format.opaque = true
        let renderer = UIGraphicsImageRenderer(size: size, format: format)
        let s = size.width / 1280.0

        return renderer.image { ctx in
            let cg = ctx.cgContext

            let colors: [CGColor]
            switch variant {
            case .macbookIDE:
                colors = [
                    UIColor(red: 0.14, green: 0.22, blue: 0.34, alpha: 1).cgColor,
                    UIColor(red: 0.22, green: 0.36, blue: 0.54, alpha: 1).cgColor,
                    UIColor(red: 0.35, green: 0.56, blue: 0.78, alpha: 1).cgColor,
                ]
            case .macStudioBuild:
                colors = [
                    UIColor(red: 0.06, green: 0.10, blue: 0.16, alpha: 1).cgColor,
                    UIColor(red: 0.09, green: 0.18, blue: 0.26, alpha: 1).cgColor,
                    UIColor(red: 0.08, green: 0.24, blue: 0.28, alpha: 1).cgColor,
                ]
            case .ubuntuGPU:
                colors = [
                    UIColor(red: 0.12, green: 0.07, blue: 0.14, alpha: 1).cgColor,
                    UIColor(red: 0.22, green: 0.09, blue: 0.18, alpha: 1).cgColor,
                    UIColor(red: 0.34, green: 0.14, blue: 0.10, alpha: 1).cgColor,
                ]
            case .windowsDev:
                colors = [
                    UIColor(red: 0.05, green: 0.09, blue: 0.17, alpha: 1).cgColor,
                    UIColor(red: 0.07, green: 0.16, blue: 0.30, alpha: 1).cgColor,
                    UIColor(red: 0.10, green: 0.22, blue: 0.38, alpha: 1).cgColor,
                ]
            }

            let cs = CGColorSpaceCreateDeviceRGB()
            if let grad = CGGradient(colorsSpace: cs, colors: colors as CFArray, locations: [0.0, 0.55, 1.0]) {
                cg.drawLinearGradient(
                    grad,
                    start: .zero,
                    end: CGPoint(x: size.width, y: size.height),
                    options: []
                )
            }

            let glowColor = variant == .macbookIDE
                ? UIColor(red: 0.88, green: 0.35, blue: 0.17, alpha: 0.28).cgColor
                : UIColor(red: 0.35, green: 0.56, blue: 0.88, alpha: 0.24).cgColor
            if let glow = CGGradient(colorsSpace: cs, colors: [glowColor, UIColor.clear.cgColor] as CFArray, locations: [0.0, 1.0]) {
                cg.drawRadialGradient(
                    glow,
                    startCenter: CGPoint(x: size.width * 0.82, y: size.height * 0.18),
                    startRadius: 0,
                    endCenter: CGPoint(x: size.width * 0.82, y: size.height * 0.18),
                    endRadius: 420 * s,
                    options: []
                )
            }

            let barH = 30 * s
            cg.setFillColor(UIColor(white: 0.06, alpha: 0.72).cgColor)
            cg.fill(CGRect(x: 0, y: 0, width: size.width, height: barH))

            let barTitle: String
            switch variant {
            case .macbookIDE: barTitle = "Xcode  ·  Pebble Desktop  ·  Debug"
            case .macStudioBuild: barTitle = "Terminal  ·  build-server  ·  M2 Ultra 24-Core"
            case .ubuntuGPU: barTitle = "Ubuntu 24.04  ·  RTX 4090  ·  CUDA 12.6"
            case .windowsDev: barTitle = "Windows 11 Pro  ·  VS Code  ·  WSL2"
            }
            drawText(barTitle, at: CGPoint(x: 20 * s, y: 7 * s), size: 13 * s, weight: .semibold, color: UIColor(white: 0.94, alpha: 0.92))
            drawText("Tue 9:41 AM", at: CGPoint(x: size.width - 108 * s, y: 7 * s), size: 13 * s, weight: .medium, color: UIColor(white: 0.92, alpha: 0.86))

            let winRect = CGRect(x: 52 * s, y: 58 * s, width: 790 * s, height: 556 * s)
            drawWindowChrome(cg: cg, rect: winRect, scale: s, title: variant == .ubuntuGPU ? "train_pipeline.py — /srv/models" : "SmoothDesktopSession.swift — PebbleRemoteDesktop")

            let sideRect = CGRect(x: winRect.minX, y: winRect.minY + 38 * s, width: 175 * s, height: winRect.height - 38 * s)
            cg.setFillColor(UIColor(red: 0.09, green: 0.10, blue: 0.12, alpha: 1).cgColor)
            cg.fill(sideRect)
            let files = variant == .ubuntuGPU
                ? ["train_pipeline.py", "model_config.yaml", "eval_metrics.py", "cuda_kernels.cu", "README.md"]
                : ["RootView.swift", "SmoothDesktopSession.swift", "RemoteClient.swift", "VaultView.swift", "PebbleTheme.swift", "TerminalSurface.swift"]
            for (i, file) in files.enumerated() {
                let fy = sideRect.minY + (16 + CGFloat(i) * 30) * s
                if i == 1 {
                    cg.setFillColor(UIColor(red: 0.88, green: 0.35, blue: 0.17, alpha: 0.22).cgColor)
                    cg.fill(CGRect(x: sideRect.minX + 8 * s, y: fy - 4 * s, width: sideRect.width - 16 * s, height: 24 * s))
                }
                drawText(file, at: CGPoint(x: sideRect.minX + 18 * s, y: fy), size: 12 * s, weight: i == 1 ? .semibold : .regular, color: i == 1 ? .white : UIColor(white: 0.68, alpha: 1), mono: false)
            }

            let codeLines: [(String, UIColor)]
            if variant == .ubuntuGPU {
                codeLines = [
                    ("import torch", UIColor(red: 0.94, green: 0.50, blue: 0.48, alpha: 1)),
                    ("from pebble_mesh import StreamTelemetry", UIColor(red: 0.94, green: 0.50, blue: 0.48, alpha: 1)),
                    ("", .clear),
                    ("def train_epoch(model, loader, opt):", UIColor(red: 0.48, green: 0.72, blue: 0.96, alpha: 1)),
                    ("    telemetry = StreamTelemetry(target='rtx-4090')", UIColor(white: 0.88, alpha: 1)),
                    ("    for step, (x, y) in enumerate(loader):", UIColor(red: 0.94, green: 0.50, blue: 0.48, alpha: 1)),
                    ("        loss = model(x.cuda(), y.cuda()).loss", UIColor(white: 0.88, alpha: 1)),
                    ("        loss.backward()", UIColor(red: 0.56, green: 0.84, blue: 0.60, alpha: 1)),
                    ("        opt.step()", UIColor(red: 0.56, green: 0.84, blue: 0.60, alpha: 1)),
                    ("        opt.zero_grad(set_to_none=True)", UIColor(white: 0.84, alpha: 1)),
                    ("        if step % 20 == 0:", UIColor(red: 0.94, green: 0.74, blue: 0.42, alpha: 1)),
                    ("            telemetry.log(loss=loss.item())", UIColor(red: 0.48, green: 0.72, blue: 0.96, alpha: 1)),
                ]
            } else {
                codeLines = [
                    ("import AVFoundation", UIColor(red: 0.94, green: 0.50, blue: 0.48, alpha: 1)),
                    ("import PebbleDesktopKit", UIColor(red: 0.94, green: 0.50, blue: 0.48, alpha: 1)),
                    ("", .clear),
                    ("@MainActor final class SmoothDesktopSession {", UIColor(red: 0.48, green: 0.72, blue: 0.96, alpha: 1)),
                    ("    @Published var fps: Double = 60.0", UIColor(white: 0.88, alpha: 1)),
                    ("    @Published var codecLabel = \"HEVC · QUIC\"", UIColor(red: 0.56, green: 0.84, blue: 0.60, alpha: 1)),
                    ("    @Published var rttMs: Int? = 2", UIColor(white: 0.88, alpha: 1)),
                    ("", .clear),
                    ("    func enqueueSampleBuffer(_ sb: CMSampleBuffer) {", UIColor(red: 0.48, green: 0.72, blue: 0.96, alpha: 1)),
                    ("        guard displayLayer.isReadyForMoreMediaData else {", UIColor(red: 0.94, green: 0.50, blue: 0.48, alpha: 1)),
                    ("            return recoverIfNeeded()", UIColor(red: 0.94, green: 0.74, blue: 0.42, alpha: 1)),
                    ("        }", UIColor(white: 0.88, alpha: 1)),
                    ("        displayLayer.enqueue(sb)", UIColor(red: 0.56, green: 0.84, blue: 0.60, alpha: 1)),
                    ("    }", UIColor(white: 0.88, alpha: 1)),
                    ("}", UIColor(white: 0.88, alpha: 1)),
                ]
            }

            for (i, (line, color)) in codeLines.enumerated() {
                let ly = winRect.minY + (56 + CGFloat(i) * 28) * s
                drawText(String(format: "%2d", i + 1), at: CGPoint(x: sideRect.maxX + 14 * s, y: ly), size: 12 * s, weight: .regular, color: UIColor(white: 0.42, alpha: 1), mono: true)
                if !line.isEmpty {
                    drawText(line, at: CGPoint(x: sideRect.maxX + 46 * s, y: ly), size: 13.5 * s, weight: .regular, color: color, mono: true)
                }
            }

            let statsRect = CGRect(x: 874 * s, y: 58 * s, width: 354 * s, height: 248 * s)
            drawWindowChrome(cg: cg, rect: statsRect, scale: s, title: "System & Stream Telemetry")

            let metrics: [(String, String, UIColor, CGFloat)]
            switch variant {
            case .ubuntuGPU:
                metrics = [
                    ("RTX 4090 GPU", "94%", UIColor(red: 0.88, green: 0.35, blue: 0.17, alpha: 1), 0.94),
                    ("VRAM Usage", "19.8 / 24 GB", UIColor(red: 0.38, green: 0.76, blue: 0.48, alpha: 1), 0.82),
                    ("AV1 Encode", "60.0 fps", UIColor(red: 0.48, green: 0.72, blue: 0.96, alpha: 1), 0.98),
                ]
            default:
                metrics = [
                    ("Frame Rate", "60.0 fps", UIColor(red: 0.30, green: 0.82, blue: 0.45, alpha: 1), 0.96),
                    ("Network RTT", "1.8 ms · QUIC", UIColor(red: 0.88, green: 0.35, blue: 0.17, alpha: 1), 0.18),
                    ("Video Bitrate", "18.4 Mbps", UIColor(red: 0.48, green: 0.72, blue: 0.96, alpha: 1), 0.62),
                ]
            }

            for (idx, (label, val, col, pct)) in metrics.enumerated() {
                let my = statsRect.minY + (58 + CGFloat(idx) * 58) * s
                drawText(label, at: CGPoint(x: statsRect.minX + 20 * s, y: my), size: 13 * s, weight: .medium, color: UIColor(white: 0.72, alpha: 1))
                drawText(val, at: CGPoint(x: statsRect.maxX - 132 * s, y: my), size: 13 * s, weight: .bold, color: .white, mono: true)

                let track = CGRect(x: statsRect.minX + 20 * s, y: my + 24 * s, width: statsRect.width - 40 * s, height: 8 * s)
                let trackPath = UIBezierPath(roundedRect: track, cornerRadius: 4 * s)
                UIColor(white: 0.22, alpha: 1).setFill()
                trackPath.fill()

                let fill = CGRect(x: track.minX, y: track.minY, width: max(12 * s, track.width * pct), height: track.height)
                let fillPath = UIBezierPath(roundedRect: fill, cornerRadius: 4 * s)
                col.setFill()
                fillPath.fill()
            }

            let termRect = CGRect(x: 874 * s, y: 330 * s, width: 354 * s, height: 284 * s)
            drawWindowChrome(cg: cg, rect: termRect, scale: s, title: "zsh — pebble-agent")

            let termLines: [(String, UIColor)] = [
                ("❯ pebble status", UIColor(red: 0.48, green: 0.72, blue: 0.96, alpha: 1)),
                ("● Mesh: 4/4 online", UIColor(red: 0.30, green: 0.82, blue: 0.45, alpha: 1)),
                ("● Crypto: X25519 + ML-KEM-1024", UIColor(red: 0.88, green: 0.35, blue: 0.17, alpha: 1)),
                ("● Transport: QUIC v1 (0-RTT)", UIColor(white: 0.82, alpha: 1)),
                ("● Video: HEVC 10-bit Hardware", UIColor(white: 0.82, alpha: 1)),
                ("● Vault: Zero-Clipboard Ready", UIColor(white: 0.82, alpha: 1)),
                ("", .clear),
                ("❯ _", UIColor(white: 0.95, alpha: 1)),
            ]
            for (idx, (line, col)) in termLines.enumerated() {
                if !line.isEmpty {
                    drawText(line, at: CGPoint(x: termRect.minX + 18 * s, y: termRect.minY + (56 + CGFloat(idx) * 26) * s), size: 12.5 * s, weight: .regular, color: col, mono: true)
                }
            }

            let dockW = 460 * s
            let dockH = 54 * s
            let dockRect = CGRect(x: (size.width - dockW) / 2, y: size.height - dockH - 18 * s, width: dockW, height: dockH)
            let dockPath = UIBezierPath(roundedRect: dockRect, cornerRadius: 18 * s)
            UIColor(white: 0.14, alpha: 0.72).setFill()
            dockPath.fill()
            UIColor(white: 1.0, alpha: 0.14).setStroke()
            dockPath.lineWidth = 1.0 * s
            dockPath.stroke()

            let dockColors: [UIColor] = [
                UIColor(red: 0.88, green: 0.35, blue: 0.17, alpha: 1),
                UIColor(red: 0.24, green: 0.56, blue: 0.92, alpha: 1),
                UIColor(red: 0.18, green: 0.18, blue: 0.20, alpha: 1),
                UIColor(red: 0.26, green: 0.74, blue: 0.44, alpha: 1),
                UIColor(red: 0.62, green: 0.42, blue: 0.88, alpha: 1),
                UIColor(red: 0.94, green: 0.68, blue: 0.22, alpha: 1),
                UIColor(red: 0.36, green: 0.72, blue: 0.82, alpha: 1),
            ]
            for (idx, col) in dockColors.enumerated() {
                let iconSize = 34 * s
                let ix = dockRect.minX + (28 + CGFloat(idx) * 60) * s
                let iy = dockRect.minY + (dockH - iconSize) / 2
                let p = UIBezierPath(roundedRect: CGRect(x: ix, y: iy, width: iconSize, height: iconSize), cornerRadius: 9 * s)
                col.setFill()
                p.fill()
            }
        }
    }

    private static func drawWindowChrome(cg: CGContext, rect: CGRect, scale s: CGFloat, title: String) {
        let shadowPath = UIBezierPath(roundedRect: rect, cornerRadius: 14 * s)
        cg.saveGState()
        cg.setShadow(offset: CGSize(width: 0, height: 14 * s), blur: 28 * s, color: UIColor.black.withAlphaComponent(0.45).cgColor)
        UIColor(red: 0.11, green: 0.12, blue: 0.15, alpha: 0.96).setFill()
        shadowPath.fill()
        cg.restoreGState()

        UIColor(white: 1.0, alpha: 0.12).setStroke()
        shadowPath.lineWidth = 1.0 * s
        shadowPath.stroke()

        cg.setFillColor(UIColor(white: 1.0, alpha: 0.08).cgColor)
        cg.fill(CGRect(x: rect.minX, y: rect.minY + 38 * s, width: rect.width, height: 1 * s))

        let dotColors = [
            UIColor(red: 1.0, green: 0.37, blue: 0.34, alpha: 1),
            UIColor(red: 1.0, green: 0.74, blue: 0.18, alpha: 1),
            UIColor(red: 0.15, green: 0.79, blue: 0.25, alpha: 1),
        ]
        for (i, c) in dotColors.enumerated() {
            let dot = CGRect(x: rect.minX + (16 + CGFloat(i) * 18) * s, y: rect.minY + 13 * s, width: 11 * s, height: 11 * s)
            c.setFill()
            UIBezierPath(ovalIn: dot).fill()
        }

        drawText(title, at: CGPoint(x: rect.minX + 82 * s, y: rect.minY + 11 * s), size: 12.5 * s, weight: .semibold, color: UIColor(white: 0.80, alpha: 1))
    }

    private static func drawText(_ text: String, at point: CGPoint, size: CGFloat, weight: UIFont.Weight, color: UIColor, mono: Bool = false) {
        let font: UIFont = mono
            ? UIFont.monospacedSystemFont(ofSize: size, weight: weight)
            : UIFont.systemFont(ofSize: size, weight: weight)
        let attrs: [NSAttributedString.Key: Any] = [
            .font: font,
            .foregroundColor: color,
        ]
        (text as NSString).draw(at: point, withAttributes: attrs)
    }
    #endif
}
#endif
