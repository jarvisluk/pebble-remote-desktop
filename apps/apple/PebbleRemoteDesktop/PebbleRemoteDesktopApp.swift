import PebbleDesktopKit
import SwiftUI

extension Notification.Name {
    static let pebbleOpenAutofill = Notification.Name("com.jarvislu.pebbleRemoteDesktop.openAutofill")
    static let pebbleToggleFullscreen = Notification.Name("com.jarvislu.pebbleRemoteDesktop.toggleFullscreen")
    static let pebbleOpenSettings = Notification.Name("com.jarvislu.pebbleRemoteDesktop.openSettings")
    static let pebbleOpenAddComputer = Notification.Name("com.jarvislu.pebbleRemoteDesktop.openAddComputer")
}

private struct PebbleRemoteCommands: Commands {
    var body: some Commands {
        SidebarCommands()
        CommandGroup(replacing: .appSettings) {
            Button("Settings…") {
                NotificationCenter.default.post(name: .pebbleOpenSettings, object: nil)
            }
            .keyboardShortcut(",", modifiers: .command)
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
    @StateObject private var client = RemoteClient()
    @Environment(\.scenePhase) private var scenePhase

    init() {
        ClientDiagnosticsLogger.shared.startSession()
    }

    var body: some Scene {
        #if os(macOS)
        Window("Pebble Remote Desktop", id: "main") {
            MacWindowHostView(appDelegate: appDelegate)
                .environmentObject(client)
                .tint(PebbleTheme.accent)
                .font(AppFont.font(.body))
                .pebbleApplyAppearance(client.appAppearance)
                .pebbleMacSeamlessWindowToolbar()
                .frame(minWidth: 420, minHeight: 280)
                .onAppear {
                    ClientDiagnosticsLogger.shared.attach(client: client)
                    ClientDiagnosticsLogger.shared.recordColdStartIfNeeded(stage: "macos_window_appear")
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
        .defaultSize(width: 1120, height: 740)
        .commands {
            PebbleRemoteCommands()
        }
        #else
        WindowGroup {
            RootView()
                .dynamicTypeSize(...DynamicTypeSize.accessibility3)
                .environmentObject(client)
                .tint(PebbleTheme.accent)
                .pebbleApplyAppearance(client.appAppearance)
                .onAppear {
                    ClientDiagnosticsLogger.shared.attach(client: client)
                    ClientDiagnosticsLogger.shared.recordColdStartIfNeeded(stage: "ios_window_appear")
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
        .commands {
            PebbleRemoteCommands()
        }
        #endif
    }
}

#if os(macOS)
private struct MacWindowHostView: View {
    @EnvironmentObject var client: RemoteClient
    @Environment(\.openWindow) private var openWindow
    var appDelegate: MacAppDelegate

    var body: some View {
        RootView()
            .background(PebbleMacBackgroundLaunchWindowSuppressor(manager: PebbleRemoteDesktopLaunchAtLogin.shared))
            .onAppear {
                appDelegate.onReopenWindow = {
                    PebbleRemoteDesktopLaunchAtLogin.shared.revealMainWindow(openWindow: {
                        openWindow(id: "main")
                    })
                    MacStatusBarController.shared.updateStatusItem()
                }
                MacStatusBarController.shared.configure(
                    client: client,
                    openMainWindow: { openWindow(id: "main") }
                )
                MacDaemonManager.shared.startIfNeeded()
            }
    }
}
#endif
