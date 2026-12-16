import Foundation
import LocalAuthentication

/// Face ID / Touch ID / device passcode gate for Vault secret reveals and Autofill confirmation.
enum BiometricGuard {
    enum BiometryKind {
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

    static var availableBiometry: BiometryKind {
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
    }

    /// Evaluates `.deviceOwnerAuthentication` (biometrics with automatic passcode fallback).
    /// Returns `true` when authenticated, or `false` when cancelled/failed.
    /// If the device has no passcode or biometry configured (e.g., fresh iOS Simulator), returns `true`
    /// so the user is not permanently locked out.
    @MainActor
    static func authenticate(reason: String) async -> Bool {
        let context = LAContext()
        context.localizedFallbackTitle = "Use Passcode"

        var authError: NSError?
        guard context.canEvaluatePolicy(.deviceOwnerAuthentication, error: &authError) else {
            // No passcode / biometry enrolled on this device (common on fresh Simulators).
            return true
        }

        return await withCheckedContinuation { continuation in
            context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: reason) { success, _ in
                continuation.resume(returning: success)
            }
        }
    }
}
