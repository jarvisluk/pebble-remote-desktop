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
                .preferredColorScheme(client.appAppearance.colorScheme)
        }
    }
}
