import Foundation

// MARK: - Mesh Pairing Models

struct MeshInvite: Codable, Identifiable, Hashable, Sendable {
    var id: String
    var uri: String
    var hostUrl: String
    var peerId: String
    var hostname: String
    var createdAt: String
    var expiresAt: String
    var ttlSeconds: Int
    var maxUses: Int
    var usedCount: Int

    init(
        id: String = "",
        uri: String = "",
        hostUrl: String = "",
        peerId: String = "",
        hostname: String = "",
        createdAt: String = "",
        expiresAt: String = "",
        ttlSeconds: Int = 300,
        maxUses: Int = 1,
        usedCount: Int = 0
    ) {
        self.id = id
        self.uri = uri
        self.hostUrl = hostUrl
        self.peerId = peerId
        self.hostname = hostname
        self.createdAt = createdAt
        self.expiresAt = expiresAt
        self.ttlSeconds = ttlSeconds
        self.maxUses = maxUses
        self.usedCount = usedCount
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        uri = try c.decodeIfPresent(String.self, forKey: .uri) ?? ""
        hostUrl = try c.decodeIfPresent(String.self, forKey: .hostUrl) ?? ""
        peerId = try c.decodeIfPresent(String.self, forKey: .peerId) ?? ""
        hostname = try c.decodeIfPresent(String.self, forKey: .hostname) ?? ""
        createdAt = try c.decodeIfPresent(String.self, forKey: .createdAt) ?? ""
        expiresAt = try c.decodeIfPresent(String.self, forKey: .expiresAt) ?? ""
        ttlSeconds = try c.decodeIfPresent(Int.self, forKey: .ttlSeconds) ?? 300
        maxUses = try c.decodeIfPresent(Int.self, forKey: .maxUses) ?? 1
        usedCount = try c.decodeIfPresent(Int.self, forKey: .usedCount) ?? 0
    }

    var expiresDate: Date? {
        MeshDateParser.parse(expiresAt)
    }

    func remainingSeconds(at now: Date = Date()) -> Int {
        guard let exp = expiresDate else {
            return max(0, ttlSeconds)
        }
        return max(0, Int(ceil(exp.timeIntervalSince(now))))
    }

    func isExpired(at now: Date = Date()) -> Bool {
        guard let exp = expiresDate else { return false }
        return now >= exp
    }
}

struct MeshPeer: Codable, Identifiable, Hashable, Sendable {
    var id: String
    var peerId: String
    var deviceName: String
    var os: String
    var arch: String
    var joinedAt: String
    var lastSeenAt: String

    init(
        id: String = "",
        peerId: String = "",
        deviceName: String = "",
        os: String = "",
        arch: String = "",
        joinedAt: String = "",
        lastSeenAt: String = ""
    ) {
        self.id = id
        self.peerId = peerId
        self.deviceName = deviceName
        self.os = os
        self.arch = arch
        self.joinedAt = joinedAt
        self.lastSeenAt = lastSeenAt
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let decodedId = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        let decodedPeerId = try c.decodeIfPresent(String.self, forKey: .peerId) ?? ""
        id = decodedId.isEmpty ? (decodedPeerId.isEmpty ? UUID().uuidString : decodedPeerId) : decodedId
        peerId = decodedPeerId
        deviceName = try c.decodeIfPresent(String.self, forKey: .deviceName) ?? "Unknown Device"
        os = try c.decodeIfPresent(String.self, forKey: .os) ?? ""
        arch = try c.decodeIfPresent(String.self, forKey: .arch) ?? ""
        joinedAt = try c.decodeIfPresent(String.self, forKey: .joinedAt) ?? ""
        lastSeenAt = try c.decodeIfPresent(String.self, forKey: .lastSeenAt) ?? ""
    }

    var displayPlatform: String {
        switch (os.isEmpty, arch.isEmpty) {
        case (false, false): return "\(os)/\(arch)"
        case (false, true): return os
        case (true, false): return arch
        case (true, true): return "peer"
        }
    }

    var iconName: String {
        let lowered = os.lowercased()
        if lowered.contains("ios") || lowered.contains("iphone") {
            return "iphone"
        }
        if lowered.contains("ipad") {
            return "ipad"
        }
        if lowered.contains("mac") || lowered.contains("darwin") {
            return "desktopcomputer"
        }
        if lowered.contains("android") {
            return "candybarphone"
        }
        if lowered.contains("win") {
            return "pc"
        }
        return "laptopcomputer"
    }
}

struct MeshJoinBootstrap: Codable, Hashable, Sendable {
    var meshId: String
    var inviterPeerId: String
    var inviterName: String
    var hostUrl: String
    var sessionToken: String
    var role: String
    var peers: [MeshPeer]

    init(
        meshId: String = "",
        inviterPeerId: String = "",
        inviterName: String = "",
        hostUrl: String = "",
        sessionToken: String = "",
        role: String = "member",
        peers: [MeshPeer] = []
    ) {
        self.meshId = meshId
        self.inviterPeerId = inviterPeerId
        self.inviterName = inviterName
        self.hostUrl = hostUrl
        self.sessionToken = sessionToken
        self.role = role
        self.peers = peers
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        meshId = try c.decodeIfPresent(String.self, forKey: .meshId) ?? ""
        inviterPeerId = try c.decodeIfPresent(String.self, forKey: .inviterPeerId) ?? ""
        inviterName = try c.decodeIfPresent(String.self, forKey: .inviterName) ?? ""
        hostUrl = try c.decodeIfPresent(String.self, forKey: .hostUrl) ?? ""
        sessionToken = try c.decodeIfPresent(String.self, forKey: .sessionToken) ?? ""
        role = try c.decodeIfPresent(String.self, forKey: .role) ?? "member"
        peers = try c.decodeIfPresent([MeshPeer].self, forKey: .peers) ?? []
    }
}

/// Parses `pebble://pair?...` and `pebble-remote://pair?...` QR pairing URIs.
struct ParsedPairingURI: Hashable, Sendable {
    var rawURI: String
    var hostUrl: String
    var token: String
    var peerId: String
    var hostname: String
    var inviteId: String

    static func parse(_ raw: String) -> ParsedPairingURI? {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty,
              let components = URLComponents(string: trimmed),
              let scheme = components.scheme?.lowercased(),
              scheme == "pebble" || scheme == "pebble-remote" else {
            return nil
        }

        let hostAction = components.host?.lowercased() ?? ""
        let pathAction = components.path.trimmingCharacters(in: CharacterSet(charactersIn: "/")).lowercased()
        guard hostAction == "pair" || pathAction == "pair" else {
            return nil
        }

        var params: [String: String] = [:]
        for item in components.queryItems ?? [] {
            if let value = item.value {
                params[item.name.lowercased()] = value
            }
        }

        guard let rawHost = params["host"]?.trimmingCharacters(in: .whitespacesAndNewlines),
              !rawHost.isEmpty else {
            return nil
        }

        let token = params["token"]?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let inviteId = params["invite"]?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        guard !token.isEmpty || !inviteId.isEmpty else {
            return nil
        }

        let peerId = params["peer"]?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let hostname = params["name"]?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""

        return ParsedPairingURI(
            rawURI: trimmed,
            hostUrl: rawHost,
            token: token,
            peerId: peerId,
            hostname: hostname,
            inviteId: inviteId
        )
    }

    static func isValid(_ raw: String) -> Bool {
        parse(raw) != nil
    }
}

enum MeshDateParser {
    private static let fractionalFormatter: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f
    }()

    private static let standardFormatter: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime]
        return f
    }()

    static func parse(_ raw: String) -> Date? {
        let s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !s.isEmpty else { return nil }
        return fractionalFormatter.date(from: s) ?? standardFormatter.date(from: s)
    }
}
