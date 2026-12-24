import Foundation

// Standalone unit tests for GuestModels.swift contracts.
// Run with:
//   swiftc -o /tmp/guest_assist_tests \
//     apps/apple/PebbleRemoteDesktop/Core/GuestModels.swift \
//     apps/apple/Tests/GuestAssistTests.swift \
//     && /tmp/guest_assist_tests

enum PebbleI18n {
    static func t(_ key: String, fallback: String? = nil) -> String {
        return fallback ?? key
    }
}

private func expectEqual<T: Equatable>(_ actual: T, _ expected: T, _ label: String) {
    guard actual == expected else {
        fputs("FAIL \(label): got \(actual), want \(expected)\n", stderr)
        exit(1)
    }
}

private func expectTrue(_ condition: Bool, _ label: String) {
    guard condition else {
        fputs("FAIL \(label): expected true\n", stderr)
        exit(1)
    }
}

private func expectFalse(_ condition: Bool, _ label: String) {
    guard !condition else {
        fputs("FAIL \(label): expected false\n", stderr)
        exit(1)
    }
}

@main
struct GuestAssistTests {
    static func main() throws {
        // 1. Default least-privilege invariant: view_only by default
        let defaultCreate = GuestCreateRequestBody()
        expectEqual(defaultCreate.ttlSec, 1800, "default TTL is 1800s")
        expectFalse(defaultCreate.allowInput, "default allow_input must be false")
        expectFalse(defaultCreate.allowClipboard, "default allow_clipboard must be false")
        expectFalse(defaultCreate.allowAudio, "default allow_audio must be false")
        expectFalse(defaultCreate.relayOnly, "default relay_only must be false")
        expectEqual(defaultCreate.mode, "app", "default mode is app")

        let encodedCreate = try JSONEncoder().encode(defaultCreate)
        let createObj = try JSONSerialization.jsonObject(with: encodedCreate) as? [String: Any]
        expectEqual(createObj?["ttl_sec"] as? Int, 1800, "encoded ttl_sec")
        expectEqual(createObj?["allow_input"] as? Bool, false, "encoded allow_input")
        expectEqual(createObj?["allow_clipboard"] as? Bool, false, "encoded allow_clipboard")
        expectEqual(createObj?["allow_audio"] as? Bool, false, "encoded allow_audio")
        expectEqual(createObj?["relay_only"] as? Bool, false, "encoded relay_only")
        expectEqual(createObj?["mode"] as? String, "app", "encoded mode")

        // 2. Full snake_case JSON decoding matching internal/server/guest_api.go
        let rawJSON = """
        {
          "session_id": "gs_0123456789abcdef",
          "state": "pending_approval",
          "assist_code": "123456789",
          "formatted_code": "123 456 789",
          "invite_url": "http://127.0.0.1:7890/guest?session=gs_0123456789abcdef",
          "sas_code": "654321",
          "formatted_sas": "654 321",
          "capabilities": {
            "view": true,
            "allow_input": false,
            "allow_clipboard": true,
            "allow_audio": false,
            "relay_only": true,
            "mask": 69
          },
          "expires_at": "2026-12-22T17:00:00Z",
          "ttl_sec": 1800,
          "remaining_sec": 1795,
          "active_duration_sec": 0,
          "failed_attempts": 1,
          "max_failed_attempts": 5,
          "paused_input": false,
          "screen_blackout": false,
          "owner_priority_preempted": true,
          "owner_priority_remaining_ms": 2500,
          "killed": false,
          "release_modifiers_count": 2,
          "reconnect_ticket_issued": true,
          "rendezvous_configured": false,
          "code": "",
          "error": ""
        }
        """.data(using: .utf8)!

        let decoded = try JSONDecoder().decode(GuestSessionResponse.self, from: rawJSON)
        expectEqual(decoded.sessionId, "gs_0123456789abcdef", "session_id")
        expectEqual(decoded.state, .pendingApproval, "state")
        expectEqual(decoded.assistCode, "123456789", "assist_code")
        expectEqual(decoded.formattedCode, "123 456 789", "formatted_code")
        expectEqual(decoded.sasCode, "654321", "sas_code")
        expectEqual(decoded.formattedSas, "654 321", "formatted_sas")
        expectTrue(decoded.capabilities.view, "capabilities.view")
        expectFalse(decoded.capabilities.allowInput, "capabilities.allow_input")
        expectTrue(decoded.capabilities.allowClipboard, "capabilities.allow_clipboard")
        expectFalse(decoded.capabilities.allowAudio, "capabilities.allow_audio")
        expectTrue(decoded.capabilities.relayOnly, "capabilities.relay_only")
        expectEqual(decoded.capabilities.mask, 69, "capabilities.mask")
        expectEqual(decoded.permissionMode, .viewOnly, "permissionMode defaults to view_only")
        expectTrue(decoded.isPendingApproval, "isPendingApproval")
        expectTrue(decoded.isPreempted, "isPreempted")
        expectEqual(decoded.ownerPriorityRemainingMs, 2500, "owner_priority_remaining_ms")
        expectEqual(decoded.failedAttempts, 1, "failed_attempts")
        expectEqual(decoded.maxFailedAttempts, 5, "max_failed_attempts")
        expectEqual(decoded.releaseModifiersCount, 2, "release_modifiers_count")
        expectTrue(decoded.isActiveSession, "isActiveSession")
        expectTrue(decoded.isSecurityBarVisible, "isSecurityBarVisible when preempted")

        // 3. 9-digit assist code normalization & formatting
        expectEqual(GuestCodeFormatter.normalizeAssistCode("123 456-789"), "123456789", "normalize digits")
        expectEqual(GuestCodeFormatter.normalizeAssistCode("ab1 2cd 3ef99"), "AB12CD3EF", "normalize uppercase max 9")
        expectEqual(GuestCodeFormatter.formatAssistCode("123456789"), "123 456 789", "format 9-digit")
        expectEqual(GuestCodeFormatter.formatAssistCode("12345"), "123 45", "format partial 5")
        expectEqual(GuestCodeFormatter.formatAssistCode(""), "", "format empty")

        // 4. 6-digit SAS formatting
        expectEqual(GuestCodeFormatter.formatSAS("654321"), "654 321", "format 6-digit SAS")
        expectEqual(GuestCodeFormatter.formatSAS("654 321"), "654 321", "format spaced SAS")
        expectEqual(GuestCodeFormatter.formatSAS(""), "------", "format empty SAS")

        // 5. Countdown MM:SS formatting
        expectEqual(GuestCodeFormatter.formatCountdownMMSS(1800), "30:00", "countdown 30:00")
        expectEqual(GuestCodeFormatter.formatCountdownMMSS(65), "01:05", "countdown 01:05")
        expectEqual(GuestCodeFormatter.formatCountdownMMSS(-5), "00:00", "countdown clamps negative")

        // 6. All 10 GUEST_* error codes parse cleanly
        let expectedCodes = [
            "GUEST_CODE_EXPIRED",
            "GUEST_CODE_INVALID",
            "GUEST_CONN_TIMEOUT",
            "GUEST_CONTROL_PREEMPTED",
            "GUEST_HOST_PAUSED",
            "GUEST_HOST_REJECTED",
            "GUEST_PERMISSION_DENIED",
            "GUEST_RATE_LIMITED",
            "GUEST_RELAY_FALLBACK",
            "GUEST_SESSION_FULL",
        ]
        expectEqual(GuestErrorCode.allCases.count, 10, "10 GUEST_* error codes")
        for code in expectedCodes {
            expectEqual(GuestErrorCode.parse(code.lowercased())?.rawValue, code, "parse \(code)")
        }

        // 7. State mapping checks
        expectEqual(GuestSessionState(rawState: "waiting"), .waiting, "state waiting")
        expectEqual(GuestSessionState(rawState: "handshaking"), .handshaking, "state handshaking")
        expectEqual(GuestSessionState(rawState: "pending_approval"), .pendingApproval, "state pending_approval")
        expectEqual(GuestSessionState(rawState: "active"), .active, "state active")
        expectEqual(GuestSessionState(rawState: "paused_input"), .pausedInput, "state paused_input")
        expectEqual(GuestSessionState(rawState: "blackout"), .blackout, "state blackout")
        expectEqual(GuestSessionState(rawState: "closed"), .closed, "state closed")
        expectEqual(GuestSessionState(rawState: "unknown_future"), .idle, "state unknown -> idle")

        // 8. Request body encoding checks
        let joinBody = try JSONEncoder().encode(GuestJoinRequestBody(assistCode: "123456789"))
        let joinObj = try JSONSerialization.jsonObject(with: joinBody) as? [String: Any]
        expectEqual(joinObj?["assist_code"] as? String, "123456789", "join assist_code key")

        let approveBody = try JSONEncoder().encode(GuestApproveRequestBody(allowInput: true))
        let approveObj = try JSONSerialization.jsonObject(with: approveBody) as? [String: Any]
        expectEqual(approveObj?["allow_input"] as? Bool, true, "approve allow_input key")

        let pauseBody = try JSONEncoder().encode(GuestPauseRequestBody(paused: true))
        let pauseObj = try JSONSerialization.jsonObject(with: pauseBody) as? [String: Any]
        expectEqual(pauseObj?["paused"] as? Bool, true, "pause paused key")

        let blackoutBody = try JSONEncoder().encode(GuestBlackoutRequestBody(blackout: true))
        let blackoutObj = try JSONSerialization.jsonObject(with: blackoutBody) as? [String: Any]
        expectEqual(blackoutObj?["blackout"] as? Bool, true, "blackout blackout key")

        // 7. Deep link & Universal Link parser
        let universalLink = GuestDeepLinkParser.parse("https://assist.pebbledesktop.app/j/a8x9Qp2k?code=123-456-789#k=secretKey")
        expectEqual(
            universalLink,
            .guestAssist(
                code: "123456789",
                sessionID: "a8x9Qp2k",
                inviteURL: "https://assist.pebbledesktop.app/j/a8x9Qp2k?code=123-456-789#k=secretKey"
            ),
            "parse universal link with code and short ref"
        )
        let schemeLink = GuestDeepLinkParser.parse("pebble-remote://guest?code=987654321")
        expectEqual(
            schemeLink,
            .guestAssist(code: "987654321", sessionID: nil, inviteURL: "pebble-remote://guest?code=987654321"),
            "parse custom scheme guest link"
        )
        let meshLink = GuestDeepLinkParser.parse("pebble://pair?host=192.168.1.10&invite=abc")
        expectEqual(meshLink, .meshPair(uri: "pebble://pair?host=192.168.1.10&invite=abc"), "parse mesh pair link")
        expectEqual(
            GuestCodeFormatter.extractJoinCode(from: "pebble-remote://guest?code=123-456-789"),
            "123456789",
            "extractJoinCode from URL"
        )

        print("PASS GuestAssistTests (all checks)")
    }
}
