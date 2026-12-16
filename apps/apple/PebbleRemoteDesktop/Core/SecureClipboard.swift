import Foundation
import UIKit
import UniformTypeIdentifiers

/// Local-only, auto-expiring pasteboard writer for sensitive credentials and pairing URIs.
enum SecureClipboard {
    /// Copies `text` to the local device pasteboard (`localOnly: true`) so it never syncs via Universal Clipboard.
    /// When `clearAfterSeconds > 0`, sets a pasteboard expiration date so iOS clears it automatically.
    @MainActor
    static func copySensitive(_ text: String, clearAfterSeconds: Int) {
        guard !text.isEmpty else { return }

        var options: [UIPasteboard.OptionsKey: Any] = [
            .localOnly: true
        ]
        if clearAfterSeconds > 0 {
            options[.expirationDate] = Date().addingTimeInterval(TimeInterval(clearAfterSeconds))
        }

        UIPasteboard.general.setItems(
            [[UTType.plainText.identifier: text]],
            options: options
        )
    }

    /// Copies non-sensitive metadata (such as a URL or hostname) normally.
    @MainActor
    static func copyPlain(_ text: String) {
        guard !text.isEmpty else { return }
        UIPasteboard.general.string = text
    }
}
