import Foundation

// MARK: - Mesh Pairing Models

struct MeshInvite: Codable, Identifiable, Hashable, Sendable {
    var id: String
    var uri: String
    var hostUrl: String
    var peerId: String
    var hostname: String
    var meshId: String
    var meshSize: Int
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
        meshId: String = "",
        meshSize: Int = 1,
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
        self.meshId = meshId
        self.meshSize = meshSize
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
        meshId = try c.decodeIfPresent(String.self, forKey: .meshId) ?? ""
        meshSize = max(1, try c.decodeIfPresent(Int.self, forKey: .meshSize) ?? 1)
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

struct PendingHostJoinRequest: Codable, Identifiable, Hashable, Sendable {
    var id: String
    var deviceName: String
    var os: String
    var arch: String
    var remoteAddr: String
    var direction: String
    var targetMeshId: String
    var targetMeshName: String
    var sasCode: String
    var status: String
    var expiresAt: String

    enum CodingKeys: String, CodingKey {
        case id = "requestId"
        case deviceName
        case os
        case arch
        case remoteAddr
        case direction
        case targetMeshId
        case targetMeshName
        case sasCode
        case status
        case expiresAt
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? UUID().uuidString
        deviceName = try c.decodeIfPresent(String.self, forKey: .deviceName) ?? "New Device"
        os = try c.decodeIfPresent(String.self, forKey: .os) ?? ""
        arch = try c.decodeIfPresent(String.self, forKey: .arch) ?? ""
        remoteAddr = try c.decodeIfPresent(String.self, forKey: .remoteAddr) ?? ""
        direction = try c.decodeIfPresent(String.self, forKey: .direction) ?? "join"
        targetMeshId = try c.decodeIfPresent(String.self, forKey: .targetMeshId) ?? ""
        targetMeshName = try c.decodeIfPresent(String.self, forKey: .targetMeshName) ?? ""
        sasCode = try c.decodeIfPresent(String.self, forKey: .sasCode) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? "pending"
        expiresAt = try c.decodeIfPresent(String.self, forKey: .expiresAt) ?? ""
    }
}

struct MeshPeer: Codable, Identifiable, Hashable, Sendable {
    var id: String
    var peerId: String
    var deviceName: String
    var os: String
    var arch: String
    var online: Bool?
    var isSelf: Bool?
    var hostUrl: String?
    var desktopTarget: String?
    var source: String?
    var allowPeerView: Bool?
    var allowPeerControl: Bool?
    var joinedAt: String
    var lastSeenAt: String

    init(
        id: String = "",
        peerId: String = "",
        deviceName: String = "",
        os: String = "",
        arch: String = "",
        online: Bool? = nil,
        isSelf: Bool? = nil,
        hostUrl: String? = nil,
        desktopTarget: String? = nil,
        source: String? = nil,
        allowPeerView: Bool? = nil,
        allowPeerControl: Bool? = nil,
        joinedAt: String = "",
        lastSeenAt: String = ""
    ) {
        self.id = id
        self.peerId = peerId
        self.deviceName = deviceName
        self.os = os
        self.arch = arch
        self.online = online
        self.isSelf = isSelf
        self.hostUrl = hostUrl
        self.desktopTarget = desktopTarget
        self.source = source
        self.allowPeerView = allowPeerView
        self.allowPeerControl = allowPeerControl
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
        online = try c.decodeIfPresent(Bool.self, forKey: .online)
        isSelf = try c.decodeIfPresent(Bool.self, forKey: .isSelf)
        hostUrl = try c.decodeIfPresent(String.self, forKey: .hostUrl)
        desktopTarget = try c.decodeIfPresent(String.self, forKey: .desktopTarget)
        source = try c.decodeIfPresent(String.self, forKey: .source)
        allowPeerView = try c.decodeIfPresent(Bool.self, forKey: .allowPeerView)
        allowPeerControl = try c.decodeIfPresent(Bool.self, forKey: .allowPeerControl)
        joinedAt = try c.decodeIfPresent(String.self, forKey: .joinedAt) ?? ""
        lastSeenAt = try c.decodeIfPresent(String.self, forKey: .lastSeenAt) ?? ""
    }

    var cleanDisplayName: String {
        let raw = deviceName.trimmingCharacters(in: .whitespacesAndNewlines)
        let base = raw.isEmpty ? (peerId.isEmpty ? id : peerId) : raw
        let cleaned = PebbleHostNameCleaner.clean(base)
        return cleaned.isEmpty ? base : cleaned
    }

    var isMobileOS: Bool {
        let lowered = os.lowercased()
        return lowered.contains("ios")
            || lowered.contains("iphone")
            || lowered.contains("ipad")
            || lowered.contains("android")
    }

    /// True when this peer represents a computer host on Pebble Mesh (excluding client-only mobile devices).
    var isComputerHost: Bool {
        guard !isMobileOS else { return false }
        let hasHostURL = !(hostUrl?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true)
        let hasDesktopTarget = !(desktopTarget?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true)
        return source == "pebble-mesh" || hasHostURL || hasDesktopTarget
    }

    var displayPlatform: String {
        switch (os.isEmpty, arch.isEmpty) {
        case (false, false): return "\(os)/\(arch)"
        case (false, true): return os
        case (true, false): return arch
        case (true, true): return "peer"
        }
    }

    var osBadgeLabel: String {
        let lowered = os.lowercased()
        if lowered.contains("mac") || lowered.contains("darwin") {
            return "macOS"
        }
        if lowered.contains("linux") {
            return "Linux"
        }
        if lowered.contains("win") {
            return "Windows"
        }
        if lowered.contains("ipad") {
            return "iPadOS"
        }
        if lowered.contains("ios") || lowered.contains("iphone") {
            return "iOS"
        }
        if lowered.contains("android") {
            return "Android"
        }
        return os.isEmpty ? "" : os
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
        if lowered.contains("linux") {
            return "server.rack"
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
    var direction: String
    var peers: [MeshPeer]

    init(
        meshId: String = "",
        inviterPeerId: String = "",
        inviterName: String = "",
        hostUrl: String = "",
        sessionToken: String = "",
        role: String = "member",
        direction: String = "join",
        peers: [MeshPeer] = []
    ) {
        self.meshId = meshId
        self.inviterPeerId = inviterPeerId
        self.inviterName = inviterName
        self.hostUrl = hostUrl
        self.sessionToken = sessionToken
        self.role = role
        self.direction = direction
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
        direction = try c.decodeIfPresent(String.self, forKey: .direction) ?? "join"
        peers = try c.decodeIfPresent([MeshPeer].self, forKey: .peers) ?? []
    }
}

enum PairingDirection: String, Hashable, Sendable {
    case sameMesh = "same_mesh"
    case joinTarget = "join_target"
    case pullTarget = "pull_target"
    case choose = "choose"
}

/// Decides automatic pairing direction from both sides' Mesh identity and peer counts (matches pebble-kit ResolvePairingDirection).
func resolvePairingDirection(
    localMeshID: String,
    localMeshSize: Int,
    targetMeshID: String,
    targetMeshSize: Int
) -> PairingDirection {
    let lm = localMeshID.trimmingCharacters(in: .whitespacesAndNewlines)
    let tm = targetMeshID.trimmingCharacters(in: .whitespacesAndNewlines)
    if !lm.isEmpty && !tm.isEmpty && lm.caseInsensitiveCompare(tm) == .orderedSame {
        return .sameMesh
    }
    let lSize = max(1, localMeshSize)
    let tSize = max(1, targetMeshSize)
    if lSize <= 1 {
        return .joinTarget
    }
    if tSize <= 1 {
        return .pullTarget
    }
    return .choose
}

/// Parses `pebble://pair?...` and `pebble-remote://pair?...` QR pairing URIs.
struct ParsedPairingURI: Hashable, Sendable {
    var rawURI: String
    var hostUrl: String
    var token: String
    var peerId: String
    var hostname: String
    var inviteId: String
    var meshId: String
    var meshSize: Int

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
        let meshId = (params["mesh"] ?? params["m"])?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let rawSize = (params["size"] ?? params["s"])?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let meshSize = max(1, Int(rawSize) ?? 1)

        return ParsedPairingURI(
            rawURI: trimmed,
            hostUrl: rawHost,
            token: token,
            peerId: peerId,
            hostname: hostname,
            inviteId: inviteId,
            meshId: meshId,
            meshSize: meshSize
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
