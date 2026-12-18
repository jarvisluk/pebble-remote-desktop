import Foundation
import UniformTypeIdentifiers
#if canImport(UIKit)
import UIKit
#elseif canImport(AppKit)
import AppKit
#endif

/// Local-only, auto-expiring pasteboard writer for sensitive credentials and pairing URIs.
enum SecureClipboard {
    #if canImport(AppKit)
    @MainActor
    private static var clearTask: Task<Void, Never>?
    #endif

    /// Copies `text` to the local device pasteboard so it never syncs via Universal Clipboard.
    /// When `clearAfterSeconds > 0`, clears it automatically after the configured interval.
    @MainActor
    static func copySensitive(_ text: String, clearAfterSeconds: Int) {
        guard !text.isEmpty else { return }

        #if canImport(UIKit)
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
        #elseif canImport(AppKit)
        let pb = NSPasteboard.general
        pb.clearContents()
        let item = NSPasteboardItem()
        item.setString(text, forType: .string)
        // Standard macOS pasteboard markers to exclude from clipboard history & Universal Clipboard.
        item.setData(Data(), forType: NSPasteboard.PasteboardType("org.nspasteboard.TransientType"))
        item.setData(Data(), forType: NSPasteboard.PasteboardType("org.nspasteboard.ConcealedType"))
        item.setData(Data(), forType: NSPasteboard.PasteboardType("com.apple.is-remote-clipboard"))
        pb.writeObjects([item])

        clearTask?.cancel()
        if clearAfterSeconds > 0 {
            let expectedChangeCount = pb.changeCount
            clearTask = Task { @MainActor in
                try? await Task.sleep(for: .seconds(clearAfterSeconds))
                guard !Task.isCancelled else { return }
                if NSPasteboard.general.changeCount == expectedChangeCount {
                    NSPasteboard.general.clearContents()
                }
            }
        }
        #endif
    }

    /// Copies non-sensitive metadata (such as a URL or hostname) normally.
    @MainActor
    static func copyPlain(_ text: String) {
        guard !text.isEmpty else { return }
        #if canImport(UIKit)
        UIPasteboard.general.string = text
        #elseif canImport(AppKit)
        let pb = NSPasteboard.general
        pb.clearContents()
        pb.setString(text, forType: .string)
        #endif
    }

    /// Reads plain text from the local system pasteboard.
    @MainActor
    static func readPlain() -> String? {
        #if canImport(UIKit)
        return UIPasteboard.general.string
        #elseif canImport(AppKit)
        return NSPasteboard.general.string(forType: .string)
        #else
        return nil
        #endif
    }
}
