import Foundation
import LocalAuthentication

/// Face ID / Touch ID / device passcode gate for Vault secret reveals, Autofill confirmation,
/// and macOS native host owner-authentication delegation.
/// Caches biometry availability once at startup and maintains a 5-minute in-memory unlock session
/// that automatically resets when the app resigns active or enters the background.
enum BiometricGuard {
    enum BiometryKind: Sendable {
        case faceID
        case touchID
        case opticID
        case passcodeOnly

        var displayName: String {
            switch self {
            case .faceID: return "Face ID"
            case .touchID: return "Touch ID"
            case .opticID: return "Optic ID"
            case .passcodeOnly: return "Device Passcode"
            }
        }

        var systemImage: String {
            switch self {
            case .faceID: return "faceid"
            case .touchID: return "touchid"
            case .opticID: return "opticid"
            case .passcodeOnly: return "lock.shield"
            }
        }
    }

    enum AuthOutcome: Equatable, Sendable {
        case verified(method: String)
        case cancelled
        case unavailable(String)
        case failed(String)

        var isVerified: Bool {
            if case .verified = self { return true }
            return false
        }
    }

    /// Lazily evaluated once so SwiftUI `body` renders never call `LAContext` synchronously.
    private static let cachedBiometry: BiometryKind = {
        let context = LAContext()
        var error: NSError?
        _ = context.canEvaluatePolicy(.deviceOwnerAuthenticationWithBiometrics, error: &error)
        switch context.biometryType {
        case .faceID:
            return .faceID
        case .touchID:
            return .touchID
        case .opticID:
            return .opticID
        default:
            return .passcodeOnly
        }
    }()

    static var availableBiometry: BiometryKind {
        cachedBiometry
    }

    /// Normalizes a localized reason string to match Apple HIG for `LAContext`:
    /// - On macOS, the system renders `"<App> is trying to <reason>."` (and localized equivalents),
    ///   requiring a lowercase leading English verb phrase and no trailing punctuation.
    /// - On iOS/iPadOS, the system displays `<reason>` standalone, so sentence case is used.
    static func formatSystemReason(_ raw: String, forMacOS: Bool = platformIsMacOS) -> String {
        var text = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        while let last = text.last,
              last == "." || last == "!" || last == "\u{3002}" || last == "\u{FF01}" {
            text.removeLast()
            text = text.trimmingCharacters(in: .whitespacesAndNewlines)
        }
        guard !text.isEmpty else {
            return forMacOS
                ? "authorize a sensitive Pebble Desktop action"
                : "Authorize a sensitive Pebble Desktop action"
        }

        if forMacOS {
            if text.hasPrefix("\u{8BF7}") && text.count > 1 {
                text.removeFirst()
            }
            let scalars = Array(text.unicodeScalars)
            if scalars.count >= 2,
               scalars[0].value >= 65 && scalars[0].value <= 90,
               scalars[1].value >= 97 && scalars[1].value <= 122,
               let lowered = UnicodeScalar(scalars[0].value + 32) {
                var rebuilt = String(lowered)
                rebuilt.append(contentsOf: text.dropFirst())
                return rebuilt
            }
            return text
        } else {
            let scalars = Array(text.unicodeScalars)
            if let first = scalars.first,
               first.value >= 97 && first.value <= 122,
               let uppered = UnicodeScalar(first.value - 32) {
                var rebuilt = String(uppered)
                rebuilt.append(contentsOf: text.dropFirst())
                return rebuilt
            }
            return text
        }
    }

    /// Builds a localized, Apple-HIG-compliant `LAContext` reason for structured host owner-auth actions.
    static func formatOwnerAuthReason(
        action: String,
        deviceName: String = "",
        targetName: String = "",
        sasCode: String = "",
        fallbackReason: String = "",
        forMacOS: Bool = platformIsMacOS,
        translate: (String, String?) -> String = PebbleI18n.t
    ) -> String {
        let cleanAction = action.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanDevice = deviceName.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanTarget = targetName.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanCode = sasCode.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanFallback = fallbackReason.trimmingCharacters(in: .whitespacesAndNewlines)

        let raw: String
        switch cleanAction {
        case "approve_pairing":
            let device = cleanDevice.isEmpty ? "device" : cleanDevice
            if !cleanCode.isEmpty {
                raw = translate(
                    "apple_owner_auth_approve_pairing",
                    "approve pairing request from {device} (code {code})"
                )
                .replacingOccurrences(of: "{device}", with: device)
                .replacingOccurrences(of: "{code}", with: cleanCode)
            } else {
                raw = translate(
                    "apple_owner_auth_approve_pairing_no_code",
                    "approve pairing request from {device}"
                )
                .replacingOccurrences(of: "{device}", with: device)
            }
        case "pull_enroll":
            let device = cleanDevice.isEmpty ? "device" : cleanDevice
            let mesh = cleanTarget.isEmpty ? "Pebble Mesh" : cleanTarget
            if !cleanCode.isEmpty {
                raw = translate(
                    "apple_owner_auth_pull_enroll",
                    "join {mesh} requested by {device} (code {code})"
                )
                .replacingOccurrences(of: "{mesh}", with: mesh)
                .replacingOccurrences(of: "{device}", with: device)
                .replacingOccurrences(of: "{code}", with: cleanCode)
            } else {
                raw = translate(
                    "apple_owner_auth_pull_enroll_no_code",
                    "join {mesh} requested by {device}"
                )
                .replacingOccurrences(of: "{mesh}", with: mesh)
                .replacingOccurrences(of: "{device}", with: device)
            }
        case "revoke_device":
            let device = cleanDevice.isEmpty ? "device" : cleanDevice
            raw = translate(
                "apple_owner_auth_revoke_device",
                "revoke paired device {device}"
            )
            .replacingOccurrences(of: "{device}", with: device)
        case "vault_reveal":
            raw = translate("apple_owner_auth_vault_reveal", "reveal a Vault credential")
        case "vault_otp":
            raw = translate("apple_owner_auth_vault_otp", "view a Vault verification code")
        case "vault_passkey":
            raw = translate("apple_owner_auth_vault_passkey", "use a Vault passkey")
        case "vault_export":
            raw = translate("apple_owner_auth_vault_export", "export Vault credentials")
        case "autofill_execute":
            raw = translate("apple_owner_auth_autofill", "autofill a Vault credential")
        case "enable_biometric_autofill":
            raw = translate(
                "apple_owner_auth_enable_biometric_autofill",
                "enable biometric autofill confirmation"
            )
        case "disable_biometric_autofill":
            raw = translate(
                "apple_owner_auth_disable_biometric_autofill",
                "disable biometric autofill confirmation"
            )
        default:
            if !cleanFallback.isEmpty {
                raw = cleanFallback
            } else {
                raw = translate(
                    "apple_owner_auth_generic",
                    "authorize a sensitive Pebble Desktop action"
                )
            }
        }
        return formatSystemReason(raw, forMacOS: forMacOS)
    }

    /// Session unlock validity window (5 minutes).
    private static let sessionValidityInterval: TimeInterval = 5 * 60

    @MainActor
    private static var lastAuthenticatedAt: Date?

    @MainActor
    private static var activeAuthCount: Int = 0

    @MainActor
    static var isAuthenticating: Bool { activeAuthCount > 0 }

    @MainActor
    private static var lifecycleObserversInstalled = false

    @MainActor
    private static func installLifecycleObserversIfNeeded() {
        guard !lifecycleObserversInstalled else { return }
        lifecycleObserversInstalled = true

        let center = NotificationCenter.default
        center.addObserver(
            forName: platformAppWillResignActiveNotification,
            object: nil,
            queue: .main
        ) { _ in
            MainActor.assumeIsolated {
                // Touch ID / Face ID / passcode sheets temporarily resign app focus;
                // do not wipe the unlock session while an interactive auth prompt is active.
                guard !BiometricGuard.isAuthenticating else { return }
                BiometricGuard.invalidateSession()
            }
        }
        center.addObserver(
            forName: platformAppDidEnterBackgroundNotification,
            object: nil,
            queue: .main
        ) { _ in
            MainActor.assumeIsolated {
                BiometricGuard.invalidateSession()
            }
        }
    }

    /// Returns `true` if the user has authenticated within the last 5 minutes and the app has stayed active.
    @MainActor
    static var isSessionUnlocked: Bool {
        installLifecycleObserversIfNeeded()
        guard let lastAuthenticatedAt else { return false }
        if Date().timeIntervalSince(lastAuthenticatedAt) < sessionValidityInterval {
            return true
        }
        self.lastAuthenticatedAt = nil
        return false
    }

    /// Immediately locks the session so the next protected action requires authentication again.
    @MainActor
    static func invalidateSession() {
        lastAuthenticatedAt = nil
    }

    /// Evaluates `.deviceOwnerAuthentication` (biometrics with automatic passcode fallback) and
    /// returns a structured outcome so callers can distinguish cancellation, unavailability, and failure.
    @MainActor
    static func authenticateDetailed(reason: String, forcePrompt: Bool = false) async -> AuthOutcome {
        installLifecycleObserversIfNeeded()
        if !forcePrompt && isSessionUnlocked {
            return .verified(method: "apple_session_cache")
        }

        let context = LAContext()
        // Leave `localizedFallbackTitle` unset (nil) so macOS/iOS automatically uses the
        // system-localized fallback button ("Use Password..." or localized equivalent).

        var authError: NSError?
        guard context.canEvaluatePolicy(.deviceOwnerAuthentication, error: &authError) else {
            // Fail-closed: never bypass authentication when passcode/biometry is not enrolled.
            let msg = authError?.localizedDescription ?? "Device owner authentication unavailable"
            return .unavailable(msg)
        }

        let systemReason = formatSystemReason(reason)
        activeAuthCount += 1
        defer { activeAuthCount = max(0, activeAuthCount - 1) }

        let (success, evalError): (Bool, Error?) = await withCheckedContinuation { continuation in
            context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: systemReason) { ok, err in
                continuation.resume(returning: (ok, err))
            }
        }

        if success {
            lastAuthenticatedAt = Date()
            let method: String = {
                switch context.biometryType {
                case .touchID: return "macos_touch_id_or_passcode"
                case .faceID: return "apple_face_id_or_passcode"
                case .opticID: return "apple_optic_id_or_passcode"
                default: return "apple_local_auth"
                }
            }()
            return .verified(method: method)
        }

        if let nsErr = evalError as NSError?, nsErr.domain == LAErrorDomain {
            switch LAError.Code(rawValue: nsErr.code) {
            case .userCancel, .systemCancel, .appCancel:
                return .cancelled
            case .passcodeNotSet, .biometryNotAvailable, .biometryNotEnrolled:
                return .unavailable(nsErr.localizedDescription)
            default:
                return .failed(nsErr.localizedDescription)
            }
        }
        return .failed(evalError?.localizedDescription ?? "Owner authentication failed")
    }

    /// Evaluates `.deviceOwnerAuthentication` (biometrics with automatic passcode fallback).
    /// When `forcePrompt` is `true`, bypasses the 5-minute session unlock cache so security
    /// setting changes (such as toggling Vault biometric lock) always invoke interactive OS auth.
    /// Returns `true` when authenticated, or `false` when cancelled, failed, or unavailable (fail-closed).
    @MainActor
    static func authenticate(reason: String, forcePrompt: Bool = false) async -> Bool {
        let outcome = await authenticateDetailed(reason: reason, forcePrompt: forcePrompt)
        return outcome.isVerified
    }
}
