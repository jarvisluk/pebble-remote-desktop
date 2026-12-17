import Foundation
import Security

/// Keychain-backed credential storage for Pebble session tokens strictly scoped per host URL.
/// Automatically migrates any legacy plaintext token from `UserDefaults` and removes any legacy
/// unscoped global Keychain token on first access.
final class AuthKeychainStore: @unchecked Sendable {
    static let shared = AuthKeychainStore()

    private let service = "com.jarvislu.pebble-remote-desktop.auth"
    private let legacySessionTokenKey = "pebble.remoteDesktop.meshSessionToken"
    private let legacyHostURLKey = "pebble.remoteDesktop.hostURL"
    private let legacyGlobalSessionAccount = "session.token.default"
    private let migrationDoneDefaultsKey = "pebble.remoteDesktop.authMigratedV1"

    private let cacheLock = NSLock()
    private var tokenCache: [String: String?] = [:]
    private var hasMigratedInProcess = false

    private init() {
        migrateLegacyTokenIfNeeded()
    }

    // MARK: - Session Token API

    /// Returns the stored bearer token strictly scoped to `hostURL`.
    /// Never falls back to a global token across hosts.
    func sessionToken(for hostURL: String? = nil) -> String? {
        guard let account = hostAccountKey(for: hostURL) else {
            return nil
        }
        return readString(account: account)
    }

    /// Saves a bearer token into the iOS Keychain strictly scoped to `hostURL`.
    func saveSessionToken(_ token: String, for hostURL: String? = nil) {
        guard let account = hostAccountKey(for: hostURL) else {
            return
        }
        let trimmed = token.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            deleteItem(account: account)
            return
        }
        writeString(trimmed, account: account)
    }

    /// Deletes the stored bearer token for `hostURL`.
    func deleteSessionToken(for hostURL: String? = nil) {
        guard let account = hostAccountKey(for: hostURL) else {
            return
        }
        deleteItem(account: account)
    }

    // MARK: - Legacy Migration

    func migrateLegacyTokenIfNeeded() {
        cacheLock.lock()
        if hasMigratedInProcess {
            cacheLock.unlock()
            return
        }
        hasMigratedInProcess = true
        cacheLock.unlock()

        let defaults = UserDefaults.standard
        let hasLegacyDefaultsToken = defaults.object(forKey: legacySessionTokenKey) != nil
        if defaults.bool(forKey: migrationDoneDefaultsKey) && !hasLegacyDefaultsToken {
            return
        }

        let savedHost = defaults.string(forKey: legacyHostURLKey)?
            .trimmingCharacters(in: .whitespacesAndNewlines)

        if let legacy = defaults.string(forKey: legacySessionTokenKey)?
            .trimmingCharacters(in: .whitespacesAndNewlines),
           !legacy.isEmpty,
           let account = hostAccountKey(for: savedHost),
           readString(account: account) == nil {
            writeString(legacy, account: account)
        }
        if hasLegacyDefaultsToken {
            defaults.removeObject(forKey: legacySessionTokenKey)
        }

        // Scrub any legacy unscoped global Keychain item so tokens cannot leak across hosts.
        if let legacyGlobal = readString(account: legacyGlobalSessionAccount),
           !legacyGlobal.isEmpty,
           let account = hostAccountKey(for: savedHost),
           readString(account: account) == nil {
            writeString(legacyGlobal, account: account)
        }
        deleteItem(account: legacyGlobalSessionAccount)
        defaults.set(true, forKey: migrationDoneDefaultsKey)
    }

    // MARK: - Low-Level SecItem Helpers

    private func hostAccountKey(for hostURL: String?) -> String? {
        guard let raw = hostURL else { return nil }
        var normalized = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !normalized.isEmpty else { return nil }
        if !normalized.contains("://") {
            normalized = "http://\(normalized)"
        }
        while normalized.hasSuffix("/") {
            normalized.removeLast()
        }
        guard !normalized.isEmpty else { return nil }
        return "host.token.\(normalized.lowercased())"
    }

    private func readString(account: String) -> String? {
        cacheLock.lock()
        if let cached = tokenCache[account] {
            cacheLock.unlock()
            return cached
        }
        cacheLock.unlock()

        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne
        ]

        var item: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &item)
        let resolved: String?
        if status == errSecSuccess,
           let data = item as? Data,
           let value = String(data: data, encoding: .utf8),
           !value.isEmpty {
            resolved = value
        } else {
            resolved = nil
        }

        cacheLock.lock()
        tokenCache[account] = resolved
        cacheLock.unlock()
        return resolved
    }

    private func writeString(_ value: String, account: String) {
        cacheLock.lock()
        tokenCache[account] = value
        cacheLock.unlock()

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
        cacheLock.lock()
        tokenCache[account] = .some(nil)
        cacheLock.unlock()

        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account
        ]
        _ = SecItemDelete(query as CFDictionary)
    }
}
