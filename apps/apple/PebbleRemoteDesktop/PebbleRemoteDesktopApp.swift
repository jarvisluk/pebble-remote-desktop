import PebbleDesktopKit
import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

extension Notification.Name {
    static let pebbleOpenAutofill = Notification.Name("com.jarvislu.pebbleRemoteDesktop.openAutofill")
    static let pebbleToggleFullscreen = Notification.Name("com.jarvislu.pebbleRemoteDesktop.toggleFullscreen")
    static let pebbleOpenSettings = Notification.Name("com.jarvislu.pebbleRemoteDesktop.openSettings")
    static let pebbleCheckForUpdates = Notification.Name("com.jarvislu.pebbleRemoteDesktop.checkForUpdates")
    static let pebbleOpenAddComputer = Notification.Name("com.jarvislu.pebbleRemoteDesktop.openAddComputer")
    static let pebbleLocalDaemonReady = Notification.Name("com.jarvislu.pebbleRemoteDesktop.localDaemonReady")
    static let pebbleUITestInjectQR = Notification.Name("com.jarvislu.pebbleRemoteDesktop.uiTestInjectQR")
    static let pebbleOpenGuestAssist = Notification.Name("com.jarvislu.pebbleRemoteDesktop.openGuestAssist")
}

/// Parses `-UITestInjectQR <uri>` from launch arguments for headless simulator/macOS UI testing.
enum UITestQRInjection {
    static func extractURI(from arguments: [String] = CommandLine.arguments) -> String? {
        for idx in arguments.indices {
            if arguments[idx] == "-UITestInjectQR" || arguments[idx] == "--uitest-inject-qr" {
                let next = idx + 1
                if next < arguments.count {
                    let raw = arguments[next].trimmingCharacters(in: .whitespacesAndNewlines)
                    return raw.isEmpty ? nil : raw
                }
            } else if arguments[idx].hasPrefix("-UITestInjectQR=") {
                let raw = String(arguments[idx].dropFirst("-UITestInjectQR=".count)).trimmingCharacters(in: .whitespacesAndNewlines)
                return raw.isEmpty ? nil : raw
            }
        }
        return nil
    }
}

private struct PebbleRemoteCommands: Commands {
    var body: some Commands {
        SidebarCommands()
        CommandGroup(replacing: .appSettings) {
            Button("Settings…") {
                NotificationCenter.default.post(name: .pebbleOpenSettings, object: nil)
            }
            .keyboardShortcut(",", modifiers: .command)
            Button("Check for Updates…") {
                NotificationCenter.default.post(name: .pebbleCheckForUpdates, object: nil)
            }
        }
        CommandGroup(replacing: .newItem) {
            Button("Add Computer…") {
                NotificationCenter.default.post(name: .pebbleOpenAddComputer, object: nil)
            }
            .keyboardShortcut("n", modifiers: .command)

            Button("Smart Autofill") {
                NotificationCenter.default.post(name: .pebbleOpenAutofill, object: nil)
            }
            .keyboardShortcut("a", modifiers: [.command, .shift])
        }
    }
}

@main
struct PebbleRemoteDesktopApp: App {
    #if os(macOS)
    @NSApplicationDelegateAdaptor(MacAppDelegate.self) private var appDelegate
    #endif
    @StateObject private var client: RemoteClient = {
        let c = RemoteClient()
        #if DEBUG
        AppShowcaseFixtures.applyIfNeeded(client: c)
        #endif
        return c
    }()
    @Environment(\.scenePhase) private var scenePhase
    #if !os(macOS)
    @State private var inactivePauseTask: Task<Void, Never>? = nil
    #endif

    init() {
        #if os(macOS)
        // Enforce single-instance ownership before starting diagnostics, opening windows,
        // or spawning the bundled Go sidecar on :7890.
        MacSingleInstanceGuard.shared.enforceSingleInstanceOrExit()
        #endif
        ClientDiagnosticsLogger.shared.startSession()
    }

    var body: some Scene {
        #if os(macOS)
        Window("Pebble Desktop", id: "main") {
            MacWindowHostView(appDelegate: appDelegate)
                .environmentObject(client)
                .tint(PebbleTheme.accent)
                .font(AppFont.font(.body))
                .pebbleApplyAppearance(client.appAppearance)
                .environment(\.locale, Locale(identifier: client.effectiveLocaleIdentifier))
                .pebbleMacSeamlessWindowToolbar()
                .frame(
                    minWidth: MainWindowFrameSizing.minSize.width,
                    minHeight: MainWindowFrameSizing.minSize.height
                )
                .onAppear {
                    ClientDiagnosticsLogger.shared.attach(client: client)
                    ClientDiagnosticsLogger.shared.recordColdStartIfNeeded(stage: "macos_window_appear")
                    if let injectedURI = UITestQRInjection.extractURI() {
                        client.pendingUITestQRURI = injectedURI
                        NotificationCenter.default.post(name: .pebbleUITestInjectQR, object: injectedURI)
                    }
                }
                .onOpenURL { url in
                    handleIncomingURL(url)
                }
                .onChange(of: scenePhase) { _, phase in
                    switch phase {
                    case .active:
                        ClientDiagnosticsLogger.shared.markActive()
                    case .background:
                        ClientDiagnosticsLogger.shared.markCleanBackground()
                    default:
                        break
                    }
                }
        }
        .defaultSize(
            width: MainWindowFrameSizing.defaultSize.width,
            height: MainWindowFrameSizing.defaultSize.height
        )
        .handlesExternalEvents(matching: Set(arrayLiteral: "*"))
        .commands {
            PebbleRemoteCommands()
        }

        WindowGroup("Remote Desktop", id: "remote-desktop", for: String.self) { $hostKey in
            RemoteDesktopWindowSceneView(hostKey: hostKey ?? "local")
                .environmentObject(client)
                .tint(PebbleTheme.accent)
                .font(AppFont.font(.body))
                .pebbleApplyAppearance(client.appAppearance)
                .environment(\.locale, Locale(identifier: client.effectiveLocaleIdentifier))
                .pebbleMacHideSessionToolbar()
                .frame(minWidth: 320, minHeight: 240)
        }
        .defaultSize(width: 1280, height: 720)
        #else
        WindowGroup {
            RootView()
                .dynamicTypeSize(...DynamicTypeSize.accessibility3)
                .environmentObject(client)
                .environment(\.pebbleAnimationsActive, scenePhase == .active)
                .environment(\.pebbleStageAnimationsActive, scenePhase == .active)
                .environment(\.pebbleMainContentVisible, scenePhase == .active)
                .environment(\.pebbleThumbnailsActive, scenePhase == .active)
                .tint(PebbleTheme.accent)
                .pebbleApplyAppearance(client.appAppearance)
                .environment(\.locale, Locale(identifier: client.effectiveLocaleIdentifier))
                .onAppear {
                    ClientDiagnosticsLogger.shared.attach(client: client)
                    ClientDiagnosticsLogger.shared.recordColdStartIfNeeded(stage: "ios_window_appear")
                    if let injectedURI = UITestQRInjection.extractURI() {
                        client.pendingUITestQRURI = injectedURI
                        NotificationCenter.default.post(name: .pebbleUITestInjectQR, object: injectedURI)
                    }
                }
                .onOpenURL { url in
                    handleIncomingURL(url)
                }
                .onReceive(NotificationCenter.default.publisher(for: UIApplication.didReceiveMemoryWarningNotification)) { _ in
                    client.trimIdleMemory(aggressive: true)
                }
                .onReceive(NotificationCenter.default.publisher(for: UIApplication.didEnterBackgroundNotification)) { _ in
                    inactivePauseTask?.cancel()
                    inactivePauseTask = nil
                    client.pauseDesktopForBackground()
                }
                .onReceive(NotificationCenter.default.publisher(for: UIApplication.protectedDataWillBecomeUnavailableNotification)) { _ in
                    inactivePauseTask?.cancel()
                    inactivePauseTask = nil
                    client.pauseDesktopForBackground()
                }
                .onChange(of: scenePhase) { _, phase in
                    switch phase {
                    case .active:
                        inactivePauseTask?.cancel()
                        inactivePauseTask = nil
                        ClientDiagnosticsLogger.shared.markActive()
                        client.resumeDesktopFromBackground()
                    case .inactive:
                        inactivePauseTask?.cancel()
                        inactivePauseTask = Task { @MainActor in
                            try? await Task.sleep(nanoseconds: 2_000_000_000)
                            guard !Task.isCancelled else { return }
                            client.pauseDesktopForBackground()
                        }
                    case .background:
                        inactivePauseTask?.cancel()
                        inactivePauseTask = nil
                        ClientDiagnosticsLogger.shared.markCleanBackground()
                        client.pauseDesktopForBackground()
                        client.trimIdleMemory(aggressive: true)
                    default:
                        break
                    }
                }
        }
        .commands {
            PebbleRemoteCommands()
        }
        #endif
    }

    @MainActor
    private func handleIncomingURL(_ url: URL) {
        guard let target = GuestDeepLinkParser.parse(url) else { return }
        switch target {
        case .guestAssist(let code, _, let inviteURL):
            let payload = code ?? inviteURL
            client.pendingGuestAssistInput = payload
            NotificationCenter.default.post(name: .pebbleOpenGuestAssist, object: payload)
        case .meshPair(let uri):
            client.pendingUITestQRURI = uri
            NotificationCenter.default.post(name: .pebbleUITestInjectQR, object: uri)
        }
    }
}

#if os(macOS)
private struct RemoteDesktopWindowSceneView: View {
    @EnvironmentObject var client: RemoteClient
    @Environment(\.openWindow) private var openWindow
    @Environment(\.dismissWindow) private var dismissWindow
    @Environment(\.pebbleAnimationsActive) private var animationsActive
    @StateObject private var desktopWindowMonitor = MacRemoteDesktopWindowMonitor()
    let hostKey: String
    @State private var isFullscreen = false
    @State private var showAutofillSheet = false
    @State private var didDisconnectOnExit = false

    var body: some View {
        RemoteDesktopView(
            hostKeyOverride: hostKey,
            isFullscreen: $isFullscreen,
            onOpenAutofill: { showAutofillSheet = true },
            onExitSession: {
                showAutofillSheet = false
                if !didDisconnectOnExit {
                    didDisconnectOnExit = true
                    client.disconnect()
                }
                DesktopWindowSizing.dismissRemoteDesktopWindowSafely(
                    hostKey: hostKey,
                    dismiss: {
                        dismissWindow()
                    },
                    onComplete: {
                        MacStatusBarController.shared.revealMainWindow(fallbackOpenWindow: {
                            openWindow(id: "main")
                        })
                    }
                )
            }
        )
        .environmentObject(client)
        .environment(\.pebbleStageAnimationsActive, animationsActive)
        .background(MacRemoteDesktopWindowAttachView(monitor: desktopWindowMonitor))
        .sheet(isPresented: $showAutofillSheet) {
            AutofillSheetView()
                .environmentObject(client)
                .pebblePresentationDragIndicatorVisible()
        }
        .onAppear {
            didDisconnectOnExit = false
            desktopWindowMonitor.onPauseChanged = { [weak client] paused in
                if paused {
                    client?.pauseDesktopForBackground()
                } else {
                    client?.resumeDesktopFromBackground()
                }
            }
        }
        .onDisappear {
            desktopWindowMonitor.onPauseChanged = nil
            showAutofillSheet = false
            if !didDisconnectOnExit {
                client.disconnect()
            }
        }
    }
}

private struct MacWindowHostView: View {
    @EnvironmentObject var client: RemoteClient
    @Environment(\.openWindow) private var openWindow
    @StateObject private var visibility = MacWindowVisibilityMonitor()
    var appDelegate: MacAppDelegate

    var body: some View {
        Group {
            if visibility.snapshot.isMainWindowOpen {
                RootView()
                    .environment(\.pebbleAnimationsActive, visibility.snapshot.isAnimationsActive)
                    .environment(\.pebbleStageAnimationsActive, visibility.snapshot.isAnimationsActive)
                    .environment(\.pebbleMainContentVisible, visibility.snapshot.isMainContentVisible)
                    .environment(\.pebbleThumbnailsActive, visibility.snapshot.isThumbnailsActive)
            } else {
                // Main window is closed to the menu bar or launched windowless:
                // unmount the SwiftUI view hierarchy so GPU/CoreAnimation surfaces and caches stay minimal.
                Color.clear
            }
        }
        .background(PebbleMacBackgroundLaunchWindowSuppressor(manager: PebbleRemoteDesktopLaunchAtLogin.shared))
        .background(MacWindowVisibilityAttachView(monitor: visibility))
        .onChange(of: visibility.snapshot.isMainWindowOpen) { _, isOpen in
            if isOpen {
                visibility.handleMainWindowMounted()
            }
        }
        .onAppear {
            visibility.onBackgroundTransition = { [weak client] windowClosed in
                client?.trimIdleMemory(aggressive: windowClosed)
            }
            appDelegate.onReopenWindow = {
                visibility.markWindowRevealing()
                openWindow(id: "main")
            }
            MacStatusBarController.shared.configure(
                client: client,
                openMainWindow: {
                    visibility.markWindowRevealing()
                    openWindow(id: "main")
                }
            )
            MacDaemonManager.shared.startIfNeeded()
        }
        .task(id: "\(visibility.snapshot.isMainWindowOpen)|\(client.hostURLString)") {
            #if DEBUG
            if AppShowcaseFixtures.isActive { return }
            #endif
            guard !visibility.snapshot.isMainWindowOpen,
                  client.hasConfiguredHost,
                  client.isLocalHostLoopback else {
                return
            }
            // Lightweight background join-request watcher while residing in the menu bar:
            // wakes and reveals the main window only when a peer actually requests pairing approval.
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 5_000_000_000)
                guard !Task.isCancelled else { break }
                await client.refreshPendingHostJoinRequests()
                if !client.pendingHostJoinRequests.isEmpty {
                    visibility.markWindowRevealing()
                    PebbleRemoteDesktopLaunchAtLogin.shared.revealMainWindow(openWindow: {
                        openWindow(id: "main")
                    })
                    break
                }
            }
        }
    }
}
#endif
