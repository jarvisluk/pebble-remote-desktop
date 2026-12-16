import SwiftUI

extension Notification.Name {
    static let pebbleOpenAutofill = Notification.Name("com.jarvislu.pebbleRemoteDesktop.openAutofill")
    static let pebbleToggleFullscreen = Notification.Name("com.jarvislu.pebbleRemoteDesktop.toggleFullscreen")
}

@main
struct PebbleRemoteDesktopApp: App {
    @StateObject private var client = RemoteClient()

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(client)
                .tint(PebbleTheme.accent)
                .preferredColorScheme(.dark)
        }
        #if os(macOS)
        .windowStyle(.titleBar)
        .defaultSize(width: 1220, height: 780)
        .commands {
            CommandMenu("Autofill") {
                Button("Smart Autofill…") {
                    NotificationCenter.default.post(name: .pebbleOpenAutofill, object: nil)
                }
                .keyboardShortcut("l", modifiers: [.command, .shift])

                Divider()

                Button("Refresh Host & Vault") {
                    Task {
                        await client.refreshInfo()
                        await client.refreshVault()
                        await client.refreshAudit()
                    }
                }
                .keyboardShortcut("r", modifiers: [.command, .shift])
            }
        }
        #endif
    }
}
