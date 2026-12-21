import Foundation
import LocalAuthentication

/// Face ID / Touch ID / device passcode gate for Vault secret reveals and Autofill confirmation.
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

    /// Evaluates `.deviceOwnerAuthentication` (biometrics with automatic passcode fallback).
    /// When `forcePrompt` is `true`, bypasses the 5-minute session unlock cache so security
    /// setting changes (such as toggling Vault biometric lock) always invoke interactive OS auth.
    /// Returns `true` when authenticated, or `false` when cancelled, failed, or unavailable (fail-closed).
    @MainActor
    static func authenticate(reason: String, forcePrompt: Bool = false) async -> Bool {
        installLifecycleObserversIfNeeded()
        if !forcePrompt && isSessionUnlocked {
            return true
        }

        let context = LAContext()
        context.localizedFallbackTitle = "Use Passcode"

        var authError: NSError?
        guard context.canEvaluatePolicy(.deviceOwnerAuthentication, error: &authError) else {
            // Fail-closed: never bypass authentication when passcode/biometry is not enrolled.
            return false
        }

        activeAuthCount += 1
        defer { activeAuthCount = max(0, activeAuthCount - 1) }

        let success: Bool = await withCheckedContinuation { continuation in
            context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: reason) { ok, _ in
                continuation.resume(returning: ok)
            }
        }

        if success {
            lastAuthenticatedAt = Date()
        }
        return success
    }
}
