import Foundation

// MARK: - Guest Assist Models (mirrors internal/server/guest_api.go)

enum GuestPermissionMode: String, CaseIterable, Identifiable, Codable, Sendable {
    case viewOnly = "view_only"
    case fullControl = "full_control"

    var id: String { rawValue }

    var allowInput: Bool {
        self == .fullControl
    }
}

enum GuestSessionState: String, Codable, Equatable, Sendable {
    case idle
    case waiting
    case handshaking
    case pendingApproval = "pending_approval"
    case active
    case pausedInput = "paused_input"
    case blackout
    case closed

    init(rawState: String) {
        self = GuestSessionState(rawValue: rawState.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()) ?? .idle
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        let raw = (try? container.decode(String.self)) ?? "idle"
        self = GuestSessionState(rawState: raw)
    }
}

enum GuestErrorCode: String, CaseIterable, Sendable {
    case codeExpired = "GUEST_CODE_EXPIRED"
    case codeInvalid = "GUEST_CODE_INVALID"
    case connTimeout = "GUEST_CONN_TIMEOUT"
    case controlPreempted = "GUEST_CONTROL_PREEMPTED"
    case hostPaused = "GUEST_HOST_PAUSED"
    case hostRejected = "GUEST_HOST_REJECTED"
    case permissionDenied = "GUEST_PERMISSION_DENIED"
    case rateLimited = "GUEST_RATE_LIMITED"
    case relayFallback = "GUEST_RELAY_FALLBACK"
    case sessionFull = "GUEST_SESSION_FULL"

    static func parse(_ raw: String?) -> GuestErrorCode? {
        guard let normalized = raw?.trimmingCharacters(in: .whitespacesAndNewlines).uppercased(),
              !normalized.isEmpty else {
            return nil
        }
        return GuestErrorCode(rawValue: normalized)
    }
}

struct GuestCapabilities: Codable, Equatable, Hashable, Sendable {
    var view: Bool
    var allowInput: Bool
    var allowClipboard: Bool
    var allowAudio: Bool
    var relayOnly: Bool
    var mask: UInt32

    enum CodingKeys: String, CodingKey {
        case view
        case allowInput = "allow_input"
        case allowClipboard = "allow_clipboard"
        case allowAudio = "allow_audio"
        case relayOnly = "relay_only"
        case mask
    }

    init(
        view: Bool = true,
        allowInput: Bool = false,
        allowClipboard: Bool = false,
        allowAudio: Bool = false,
        relayOnly: Bool = false,
        mask: UInt32 = 1
    ) {
        self.view = view
        self.allowInput = allowInput
        self.allowClipboard = allowClipboard
        self.allowAudio = allowAudio
        self.relayOnly = relayOnly
        self.mask = mask
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        view = try c.decodeIfPresent(Bool.self, forKey: .view) ?? false
        allowInput = try c.decodeIfPresent(Bool.self, forKey: .allowInput) ?? false
        allowClipboard = try c.decodeIfPresent(Bool.self, forKey: .allowClipboard) ?? false
        allowAudio = try c.decodeIfPresent(Bool.self, forKey: .allowAudio) ?? false
        relayOnly = try c.decodeIfPresent(Bool.self, forKey: .relayOnly) ?? false
        mask = try c.decodeIfPresent(UInt32.self, forKey: .mask) ?? 0
    }
}

struct GuestSessionResponse: Codable, Equatable, Sendable {
    var sessionId: String
    var state: GuestSessionState
    var assistCode: String
    var formattedCode: String
    var inviteUrl: String
    var sasCode: String
    var formattedSas: String
    var capabilities: GuestCapabilities
    var expiresAt: String
    var ttlSec: Int
    var remainingSec: Int
    var activeDurationSec: Int
    var failedAttempts: Int
    var maxFailedAttempts: Int
    var pausedInput: Bool
    var screenBlackout: Bool
    var ownerPriorityPreempted: Bool
    var ownerPriorityRemainingMs: Int64
    var killed: Bool
    var releaseModifiersCount: Int64
    var reconnectTicketIssued: Bool
    var rendezvousConfigured: Bool
    var code: String
    var error: String

    enum CodingKeys: String, CodingKey {
        case sessionId = "session_id"
        case state
        case assistCode = "assist_code"
        case formattedCode = "formatted_code"
        case inviteUrl = "invite_url"
        case sasCode = "sas_code"
        case formattedSas = "formatted_sas"
        case capabilities
        case expiresAt = "expires_at"
        case ttlSec = "ttl_sec"
        case remainingSec = "remaining_sec"
        case activeDurationSec = "active_duration_sec"
        case failedAttempts = "failed_attempts"
        case maxFailedAttempts = "max_failed_attempts"
        case pausedInput = "paused_input"
        case screenBlackout = "screen_blackout"
        case ownerPriorityPreempted = "owner_priority_preempted"
        case ownerPriorityRemainingMs = "owner_priority_remaining_ms"
        case killed
        case releaseModifiersCount = "release_modifiers_count"
        case reconnectTicketIssued = "reconnect_ticket_issued"
        case rendezvousConfigured = "rendezvous_configured"
        case code
        case error
    }

    init(
        sessionId: String = "",
        state: GuestSessionState = .idle,
        assistCode: String = "",
        formattedCode: String = "",
        inviteUrl: String = "",
        sasCode: String = "",
        formattedSas: String = "",
        capabilities: GuestCapabilities = GuestCapabilities(),
        expiresAt: String = "",
        ttlSec: Int = 0,
        remainingSec: Int = 0,
        activeDurationSec: Int = 0,
        failedAttempts: Int = 0,
        maxFailedAttempts: Int = 5,
        pausedInput: Bool = false,
        screenBlackout: Bool = false,
        ownerPriorityPreempted: Bool = false,
        ownerPriorityRemainingMs: Int64 = 0,
        killed: Bool = false,
        releaseModifiersCount: Int64 = 0,
        reconnectTicketIssued: Bool = false,
        rendezvousConfigured: Bool = false,
        code: String = "",
        error: String = ""
    ) {
        self.sessionId = sessionId
        self.state = state
        self.assistCode = assistCode
        self.formattedCode = formattedCode
        self.inviteUrl = inviteUrl
        self.sasCode = sasCode
        self.formattedSas = formattedSas
        self.capabilities = capabilities
        self.expiresAt = expiresAt
        self.ttlSec = ttlSec
        self.remainingSec = remainingSec
        self.activeDurationSec = activeDurationSec
        self.failedAttempts = failedAttempts
        self.maxFailedAttempts = maxFailedAttempts
        self.pausedInput = pausedInput
        self.screenBlackout = screenBlackout
        self.ownerPriorityPreempted = ownerPriorityPreempted
        self.ownerPriorityRemainingMs = ownerPriorityRemainingMs
        self.killed = killed
        self.releaseModifiersCount = releaseModifiersCount
        self.reconnectTicketIssued = reconnectTicketIssued
        self.rendezvousConfigured = rendezvousConfigured
        self.code = code
        self.error = error
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId) ?? ""
        state = try c.decodeIfPresent(GuestSessionState.self, forKey: .state) ?? .idle
        assistCode = try c.decodeIfPresent(String.self, forKey: .assistCode) ?? ""
        formattedCode = try c.decodeIfPresent(String.self, forKey: .formattedCode) ?? ""
        inviteUrl = try c.decodeIfPresent(String.self, forKey: .inviteUrl) ?? ""
        sasCode = try c.decodeIfPresent(String.self, forKey: .sasCode) ?? ""
        formattedSas = try c.decodeIfPresent(String.self, forKey: .formattedSas) ?? ""
        capabilities = try c.decodeIfPresent(GuestCapabilities.self, forKey: .capabilities) ?? GuestCapabilities()
        expiresAt = try c.decodeIfPresent(String.self, forKey: .expiresAt) ?? ""
        ttlSec = try c.decodeIfPresent(Int.self, forKey: .ttlSec) ?? 0
        remainingSec = try c.decodeIfPresent(Int.self, forKey: .remainingSec) ?? 0
        activeDurationSec = try c.decodeIfPresent(Int.self, forKey: .activeDurationSec) ?? 0
        failedAttempts = try c.decodeIfPresent(Int.self, forKey: .failedAttempts) ?? 0
        maxFailedAttempts = try c.decodeIfPresent(Int.self, forKey: .maxFailedAttempts) ?? 5
        pausedInput = try c.decodeIfPresent(Bool.self, forKey: .pausedInput) ?? false
        screenBlackout = try c.decodeIfPresent(Bool.self, forKey: .screenBlackout) ?? false
        ownerPriorityPreempted = try c.decodeIfPresent(Bool.self, forKey: .ownerPriorityPreempted) ?? false
        ownerPriorityRemainingMs = try c.decodeIfPresent(Int64.self, forKey: .ownerPriorityRemainingMs) ?? 0
        killed = try c.decodeIfPresent(Bool.self, forKey: .killed) ?? false
        releaseModifiersCount = try c.decodeIfPresent(Int64.self, forKey: .releaseModifiersCount) ?? 0
        reconnectTicketIssued = try c.decodeIfPresent(Bool.self, forKey: .reconnectTicketIssued) ?? false
        rendezvousConfigured = try c.decodeIfPresent(Bool.self, forKey: .rendezvousConfigured) ?? false
        code = try c.decodeIfPresent(String.self, forKey: .code) ?? ""
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
    }

    /// Least-privilege invariant: defaults to `.viewOnly` unless `allow_input` is explicitly true.
    var permissionMode: GuestPermissionMode {
        capabilities.allowInput ? .fullControl : .viewOnly
    }

    var isPendingApproval: Bool {
        state == .pendingApproval || state == .handshaking
    }

    var isPaused: Bool {
        pausedInput || state == .pausedInput
    }

    var isBlackout: Bool {
        screenBlackout || state == .blackout
    }

    var isPreempted: Bool {
        ownerPriorityPreempted
    }

    var isActiveSession: Bool {
        state != .idle && state != .closed && !killed
    }

    var isSecurityBarVisible: Bool {
        !killed && (state == .active || state == .pausedInput || state == .blackout || ownerPriorityPreempted)
    }

    var displayCode: String {
        if !formattedCode.isEmpty {
            return GuestCodeFormatter.formatAssistCode(formattedCode)
        }
        return GuestCodeFormatter.formatAssistCode(assistCode)
    }

    var displaySAS: String {
        if !formattedSas.isEmpty {
            return GuestCodeFormatter.formatSAS(formattedSas)
        }
        return GuestCodeFormatter.formatSAS(sasCode)
    }
}

struct GuestErrorPayload: Codable, Equatable, Sendable {
    var code: String?
    var error: String?
    var failedAttempts: Int?
    var remainingAttempts: Int?

    enum CodingKeys: String, CodingKey {
        case code
        case error
        case failedAttempts = "failed_attempts"
        case remainingAttempts = "remaining_attempts"
    }
}

struct GuestAPIError: LocalizedError, Equatable, Sendable {
    let statusCode: Int
    let code: String?
    let serverMessage: String
    let failedAttempts: Int?
    let remainingAttempts: Int?
    let isUnavailable: Bool

    init(
        statusCode: Int,
        code: String? = nil,
        serverMessage: String = "",
        failedAttempts: Int? = nil,
        remainingAttempts: Int? = nil,
        isUnavailable: Bool = false
    ) {
        self.statusCode = statusCode
        self.code = code?.trimmingCharacters(in: .whitespacesAndNewlines).uppercased()
        self.serverMessage = serverMessage
        self.failedAttempts = failedAttempts
        self.remainingAttempts = remainingAttempts
        self.isUnavailable = isUnavailable
    }

    var knownGuestCode: GuestErrorCode? {
        GuestErrorCode.parse(code)
    }

    var errorDescription: String? {
        if let known = knownGuestCode {
            return PebbleI18n.t(known.rawValue)
        }
        if !serverMessage.isEmpty {
            return serverMessage
        }
        if statusCode > 0 {
            return "\(PebbleI18n.t("error_network", fallback: "Network error")) (HTTP \(statusCode))"
        }
        return PebbleI18n.t("error_unknown", fallback: "Something went wrong. Please try again.")
    }
}

// MARK: - Request Payloads

struct GuestCreateRequestBody: Encodable, Equatable, Sendable {
    var ttlSec: Int
    var allowInput: Bool
    var allowClipboard: Bool
    var allowAudio: Bool
    var relayOnly: Bool
    var mode: String

    enum CodingKeys: String, CodingKey {
        case ttlSec = "ttl_sec"
        case allowInput = "allow_input"
        case allowClipboard = "allow_clipboard"
        case allowAudio = "allow_audio"
        case relayOnly = "relay_only"
        case mode
    }

    init(
        ttlSec: Int = 1800,
        allowInput: Bool = false,
        allowClipboard: Bool = false,
        allowAudio: Bool = false,
        relayOnly: Bool = false,
        mode: String = "app"
    ) {
        self.ttlSec = ttlSec
        self.allowInput = allowInput
        self.allowClipboard = allowClipboard
        self.allowAudio = allowAudio
        self.relayOnly = relayOnly
        self.mode = mode
    }
}

struct GuestJoinRequestBody: Encodable, Equatable, Sendable {
    var assistCode: String

    enum CodingKeys: String, CodingKey {
        case assistCode = "assist_code"
    }
}

struct GuestApproveRequestBody: Encodable, Equatable, Sendable {
    var allowInput: Bool

    enum CodingKeys: String, CodingKey {
        case allowInput = "allow_input"
    }
}

struct GuestPauseRequestBody: Encodable, Equatable, Sendable {
    var paused: Bool?
}

struct GuestBlackoutRequestBody: Encodable, Equatable, Sendable {
    var blackout: Bool?
}

// MARK: - Formatting & Error Mapping Helpers

enum GuestCodeFormatter {
    static func normalizeAssistCode(_ raw: String) -> String {
        let filtered = raw.uppercased().filter { ch in
            ch.isASCII && (ch.isLetter || ch.isNumber)
        }
        return String(filtered.prefix(9))
    }

    static func formatAssistCode(_ raw: String) -> String {
        let cleaned = normalizeAssistCode(raw)
        guard !cleaned.isEmpty else { return "" }
        let chars = Array(cleaned)
        if chars.count <= 3 {
            return String(chars)
        }
        if chars.count <= 6 {
            return "\(String(chars[0..<3])) \(String(chars[3..<chars.count]))"
        }
        return "\(String(chars[0..<3])) \(String(chars[3..<6])) \(String(chars[6..<chars.count]))"
    }

    static func formatSAS(_ raw: String) -> String {
        let cleaned = raw.filter { !$0.isWhitespace }
        guard !cleaned.isEmpty else { return "------" }
        let chars = Array(cleaned)
        if chars.count == 6 {
            return "\(String(chars[0..<3])) \(String(chars[3..<6]))"
        }
        return String(chars)
    }

    static func formatCountdownMMSS(_ totalSec: Int) -> String {
        let clamped = max(0, totalSec)
        let mins = clamped / 60
        let secs = clamped % 60
        return String(format: "%02d:%02d", mins, secs)
    }

    private static let isoFormatterLock = NSLock()
    nonisolated(unsafe) private static let isoFracFormatter: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f
    }()
    nonisolated(unsafe) private static let isoPlainFormatter: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime]
        return f
    }()

    static func remainingSeconds(expiresAt: String, fallback: Int = 0, now: Date = Date()) -> Int {
        let trimmed = expiresAt.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            return max(0, fallback)
        }
        isoFormatterLock.lock()
        let parsed = isoFracFormatter.date(from: trimmed) ?? isoPlainFormatter.date(from: trimmed)
        isoFormatterLock.unlock()
        guard let date = parsed else {
            return max(0, fallback)
        }
        return max(0, Int(ceil(date.timeIntervalSince(now))))
    }

    static func mappedError(from error: Error) -> (code: String?, message: String) {
        if let apiError = error as? GuestAPIError {
            return (apiError.knownGuestCode?.rawValue ?? apiError.code, apiError.errorDescription ?? PebbleI18n.t("error_unknown"))
        }
        let message = error.localizedDescription.trimmingCharacters(in: .whitespacesAndNewlines)
        return (nil, message.isEmpty ? PebbleI18n.t("error_unknown") : message)
    }

    static func extractJoinCode(from raw: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return "" }
        if let parsed = GuestDeepLinkParser.parse(trimmed) {
            switch parsed {
            case .guestAssist(let code, _, _):
                if let code, !code.isEmpty {
                    return normalizeAssistCode(code)
                }
            case .meshPair:
                break
            }
        }
        return normalizeAssistCode(trimmed)
    }
}

// MARK: - Deep Link & Universal Link Parser

enum GuestDeepLinkTarget: Equatable, Sendable {
    case guestAssist(code: String?, sessionID: String?, inviteURL: String)
    case meshPair(uri: String)
}

enum GuestDeepLinkParser {
    static func parse(_ url: URL) -> GuestDeepLinkTarget? {
        parse(url.absoluteString)
    }

    static func parse(_ raw: String) -> GuestDeepLinkTarget? {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, let components = URLComponents(string: trimmed) else {
            return nil
        }
        let scheme = (components.scheme ?? "").lowercased()
        let host = (components.host ?? "").lowercased()
        let path = components.path.lowercased()
        let queryItems = components.queryItems ?? []
        let queryValue: (String) -> String? = { name in
            queryItems.first(where: { $0.name.lowercased() == name })?.value?
                .trimmingCharacters(in: .whitespacesAndNewlines)
        }

        // Custom URL schemes: pebble-remote://, pebble://, mesh://, tailcat://
        if scheme == "pebble-remote" || scheme == "pebble" {
            if host == "guest" || host == "assist" || path.hasPrefix("/guest") || path.hasPrefix("/j/") {
                let rawCode = queryValue("code") ?? queryValue("assist_code")
                let normalizedCode = rawCode.map { GuestCodeFormatter.normalizeAssistCode($0) }.flatMap { $0.isEmpty ? nil : $0 }
                let sessionID = queryValue("session") ?? extractShortJoinRef(from: components.path)
                return .guestAssist(code: normalizedCode, sessionID: sessionID, inviteURL: trimmed)
            }
            return .meshPair(uri: trimmed)
        }
        if scheme == "mesh" || scheme == "tailcat" {
            return .meshPair(uri: trimmed)
        }

        // HTTPS / HTTP Universal Links: https://<domain>/guest?... or https://<domain>/j/<ref>#k=...
        if scheme == "https" || scheme == "http" {
            if path == "/guest" || path.hasPrefix("/guest/") || path.hasPrefix("/j/") {
                let rawCode = queryValue("code") ?? queryValue("assist_code")
                let normalizedCode = rawCode.map { GuestCodeFormatter.normalizeAssistCode($0) }.flatMap { $0.isEmpty ? nil : $0 }
                let sessionID = queryValue("session") ?? extractShortJoinRef(from: components.path)
                if normalizedCode != nil || (sessionID != nil && !(sessionID ?? "").isEmpty) {
                    return .guestAssist(code: normalizedCode, sessionID: sessionID, inviteURL: trimmed)
                }
            }
        }

        return nil
    }

    private static func extractShortJoinRef(from path: String) -> String? {
        let parts = path.split(separator: "/").map(String.init)
        guard parts.count >= 2 else { return nil }
        if parts[0].lowercased() == "j" || parts[0].lowercased() == "guest" {
            let ref = parts[1].trimmingCharacters(in: .whitespacesAndNewlines)
            return ref.isEmpty ? nil : ref
        }
        return nil
    }
}
