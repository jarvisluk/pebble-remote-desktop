import Foundation
import Security

/// Keychain-backed credential storage for Pebble session tokens and per-host auth secrets.
/// Automatically migrates any legacy plaintext token from `UserDefaults` on first access.
final class AuthKeychainStore: Sendable {
    static let shared = AuthKeychainStore()

    private let service = "com.jarvislu.pebble-remote-desktop.auth"
    private let legacySessionTokenKey = "pebble.remoteDesktop.meshSessionToken"
    private let globalSessionAccount = "session.token.default"

    private init() {
        migrateLegacyTokenIfNeeded()
    }

    // MARK: - Session Token API

    /// Returns the stored bearer token for a specific host URL, falling back to the global session token.
    func sessionToken(for hostURL: String? = nil) -> String? {
        if let hostURL, !hostURL.isEmpty {
            let account = hostAccountKey(for: hostURL)
            if let hostToken = readString(account: account), !hostToken.isEmpty {
                return hostToken
            }
        }
        return readString(account: globalSessionAccount)
    }

    /// Saves a bearer token into the iOS Keychain (scoped to `hostURL` if provided, and also as default).
    func saveSessionToken(_ token: String, for hostURL: String? = nil) {
        let trimmed = token.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            deleteSessionToken(for: hostURL)
            return
        }
        if let hostURL, !hostURL.isEmpty {
            writeString(trimmed, account: hostAccountKey(for: hostURL))
        }
        writeString(trimmed, account: globalSessionAccount)
    }

    /// Deletes the stored bearer token for `hostURL` (or the global token when `hostURL` is nil).
    func deleteSessionToken(for hostURL: String? = nil) {
        if let hostURL, !hostURL.isEmpty {
            deleteItem(account: hostAccountKey(for: hostURL))
        } else {
            deleteItem(account: globalSessionAccount)
        }
    }

    // MARK: - Legacy Migration

    func migrateLegacyTokenIfNeeded() {
        let defaults = UserDefaults.standard
        guard let legacy = defaults.string(forKey: legacySessionTokenKey)?
            .trimmingCharacters(in: .whitespacesAndNewlines),
              !legacy.isEmpty else {
            if defaults.object(forKey: legacySessionTokenKey) != nil {
                defaults.removeObject(forKey: legacySessionTokenKey)
            }
            return
        }

        if readString(account: globalSessionAccount) == nil {
            writeString(legacy, account: globalSessionAccount)
        }
        defaults.removeObject(forKey: legacySessionTokenKey)
    }

    // MARK: - Low-Level SecItem Helpers

    private func hostAccountKey(for hostURL: String) -> String {
        let normalized = hostURL
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
        return "host.token.\(normalized)"
    }

    private func readString(account: String) -> String? {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne
        ]

        var item: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &item)
        guard status == errSecSuccess,
              let data = item as? Data,
              let value = String(data: data, encoding: .utf8),
              !value.isEmpty else {
            return nil
        }
        return value
    }

    private func writeString(_ value: String, account: String) {
        guard let data = value.data(using: .utf8) else { return }

        let baseQuery: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account
        ]

        let attributesToUpdate: [String: Any] = [
            kSecValueData as String: data,
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        ]

        let updateStatus = SecItemUpdate(baseQuery as CFDictionary, attributesToUpdate as CFDictionary)
        if updateStatus == errSecItemNotFound {
            var addQuery = baseQuery
            addQuery[kSecValueData as String] = data
            addQuery[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
            _ = SecItemAdd(addQuery as CFDictionary, nil)
        }
    }

    private func deleteItem(account: String) {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account
        ]
        _ = SecItemDelete(query as CFDictionary)
    }
}
