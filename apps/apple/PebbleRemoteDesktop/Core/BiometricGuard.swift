import Foundation
import LocalAuthentication
import UIKit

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
    private static var lifecycleObserversInstalled = false

    @MainActor
    private static func installLifecycleObserversIfNeeded() {
        guard !lifecycleObserversInstalled else { return }
        lifecycleObserversInstalled = true

        let center = NotificationCenter.default
        center.addObserver(
            forName: UIApplication.willResignActiveNotification,
            object: nil,
            queue: .main
        ) { _ in
            Task { @MainActor in
                BiometricGuard.invalidateSession()
            }
        }
        center.addObserver(
            forName: UIApplication.didEnterBackgroundNotification,
            object: nil,
            queue: .main
        ) { _ in
            Task { @MainActor in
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
    /// Reuses an active 5-minute session when available.
    /// Returns `true` when authenticated, or `false` when cancelled/failed.
    /// If the device has no passcode or biometry configured (e.g., fresh iOS Simulator), returns `true`
    /// so the user is not permanently locked out.
    @MainActor
    static func authenticate(reason: String) async -> Bool {
        installLifecycleObserversIfNeeded()
        if isSessionUnlocked {
            return true
        }

        let context = LAContext()
        context.localizedFallbackTitle = "Use Passcode"

        var authError: NSError?
        guard context.canEvaluatePolicy(.deviceOwnerAuthentication, error: &authError) else {
            // No passcode / biometry enrolled on this device (common on fresh Simulators).
            lastAuthenticatedAt = Date()
            return true
        }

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
