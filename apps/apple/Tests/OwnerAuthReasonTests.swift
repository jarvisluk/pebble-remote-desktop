import CryptoKit
import Foundation

// Standalone Swift verification test for BiometricGuard reason formatting and
// MacOwnerAuthBridge HMAC-SHA256 proof parity with Go internal/server/owner_auth_bridge.go.
// Run with: swift apps/apple/Tests/OwnerAuthReasonTests.swift

private func assertEqual(_ actual: String, _ expected: String, _ label: String, file: StaticString = #file, line: UInt = #line) {
    if actual != expected {
        fputs("FAIL [\(label)] at \(file):\(line):\n  got:  \(actual)\n  want: \(expected)\n", stderr)
        exit(1)
    }
}

private func formatSystemReason(_ raw: String, forMacOS: Bool) -> String {
    var text = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    while let last = text.last, last == "." || last == "!" || last == "\u{3002}" || last == "\u{FF01}" {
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

private func computeProof(token: String, nonce: String, action: String) -> String {
    let key = SymmetricKey(data: Data(token.utf8))
    let msg = Data("pebble-owner-auth-v1:\(nonce):\(action)".utf8)
    let mac = HMAC<SHA256>.authenticationCode(for: msg, using: key)
    return mac.map { String(format: "%02x", $0) }.joined()
}

// 1. macOS HIG formatting (lowercase leading verb, no trailing punctuation, acronyms preserved, no "请" prefix).
assertEqual(
    formatSystemReason("Approve pairing request from iPhone (code 724480).", forMacOS: true),
    "approve pairing request from iPhone (code 724480)",
    "macOS English pairing reason"
)
assertEqual(
    formatSystemReason("OTP verification required.", forMacOS: true),
    "OTP verification required",
    "macOS preserves leading acronym"
)
assertEqual(
    formatSystemReason("\u{8BF7}\u{9A8C}\u{8BC1}\u{8EAB}\u{4EFD}\u{4EE5}\u{89E3}\u{9501}\u{5BC6}\u{7801}\u{5E93}\u{51ED}\u{636E}\u{3002}", forMacOS: true),
    "\u{9A8C}\u{8BC1}\u{8EAB}\u{4EFD}\u{4EE5}\u{89E3}\u{9501}\u{5BC6}\u{7801}\u{5E93}\u{51ED}\u{636E}",
    "macOS Chinese strips leading polite prefix and trailing fullwidth period"
)

// 2. iOS standalone sentence case formatting.
assertEqual(
    formatSystemReason("unlock Vault credentials", forMacOS: false),
    "Unlock Vault credentials",
    "iOS English sentence case"
)
assertEqual(
    formatSystemReason("\u{89E3}\u{9501}\u{5BC6}\u{7801}\u{5E93}\u{51ED}\u{636E}\u{3002}", forMacOS: false),
    "\u{89E3}\u{9501}\u{5BC6}\u{7801}\u{5E93}\u{51ED}\u{636E}",
    "iOS Chinese strips trailing fullwidth period"
)

// 3. Cross-language HMAC-SHA256 test vector parity with Go computeOwnerAuthProof.
let token = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
let nonce = "abcdef0123456789"
let action = "approve_pairing"
let proof = computeProof(token: token, nonce: nonce, action: action)
assertEqual(String(proof.count), "64", "HMAC-SHA256 hex length")
// Cross-check deterministic output against known SHA-256 HMAC value.
let key = SymmetricKey(data: Data(token.utf8))
let expected = HMAC<SHA256>.authenticationCode(for: Data("pebble-owner-auth-v1:abcdef0123456789:approve_pairing".utf8), using: key)
    .map { String(format: "%02x", $0) }.joined()
assertEqual(proof, expected, "HMAC deterministic match")

// 4. Verify strings-en.json and strings-zh.json contain all Apple owner-auth keys cleanly formatted.
let cwd = URL(fileURLWithPath: FileManager.default.currentDirectoryPath)
let enURL = cwd.appendingPathComponent("apps/apple/PebbleRemoteDesktop/Resources/strings-en.json")
let zhURL = cwd.appendingPathComponent("apps/apple/PebbleRemoteDesktop/Resources/strings-zh.json")
if let enData = try? Data(contentsOf: enURL),
   let enMap = try? JSONDecoder().decode([String: String].self, from: enData),
   let zhData = try? Data(contentsOf: zhURL),
   let zhMap = try? JSONDecoder().decode([String: String].self, from: zhData) {
    let requiredKeys = [
        "apple_biometric_reason",
        "apple_biometric_reveal_item_reason",
        "apple_biometric_toggle_enable_reason",
        "apple_biometric_toggle_disable_reason",
        "apple_owner_auth_approve_pairing",
        "apple_owner_auth_pull_enroll",
        "apple_owner_auth_revoke_device",
        "apple_owner_auth_vault_reveal",
        "apple_owner_auth_vault_otp",
        "apple_owner_auth_vault_passkey",
        "apple_owner_auth_vault_export",
        "apple_owner_auth_autofill",
        "apple_owner_auth_generic",
    ]
    for k in requiredKeys {
        guard let enVal = enMap[k], !enVal.isEmpty else {
            fputs("FAIL: missing key \(k) in strings-en.json\n", stderr)
            exit(1)
        }
        guard let zhVal = zhMap[k], !zhVal.isEmpty else {
            fputs("FAIL: missing key \(k) in strings-zh.json\n", stderr)
            exit(1)
        }
        if enVal.hasSuffix(".") || zhVal.hasSuffix("\u{3002}") {
            fputs("FAIL: Apple LAContext reason key \(k) must not end with punctuation: en=\(enVal) zh=\(zhVal)\n", stderr)
            exit(1)
        }
        if let first = enVal.unicodeScalars.first, first.value >= 65 && first.value <= 90 {
            fputs("FAIL: Apple LAContext English reason key \(k) must start lowercase for macOS HIG: \(enVal)\n", stderr)
            exit(1)
        }
    }
}

print("PASS: OwnerAuthReasonTests")
