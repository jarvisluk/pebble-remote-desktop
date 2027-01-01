import Foundation

// MARK: - Host & Display Models

struct HostPermissions: Codable, Hashable, Sendable {
    var screenRecording: Bool
    var accessibility: Bool
    var unknown: Bool

    init(screenRecording: Bool = false, accessibility: Bool = false, unknown: Bool = false) {
        self.screenRecording = screenRecording
        self.accessibility = accessibility
        self.unknown = unknown
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        screenRecording = try c.decodeIfPresent(Bool.self, forKey: .screenRecording) ?? false
        accessibility = try c.decodeIfPresent(Bool.self, forKey: .accessibility) ?? false
        unknown = try c.decodeIfPresent(Bool.self, forKey: .unknown) ?? false
    }
}

struct DisplayInfo: Codable, Identifiable, Hashable, Sendable {
    var id: String
    var name: String
    var width: Int
    var height: Int
    var primary: Bool

    init(id: String, name: String, width: Int, height: Int, primary: Bool) {
        self.id = id
        self.name = name
        self.width = width
        self.height = height
        self.primary = primary
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? "main"
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? "Primary Display"
        width = try c.decodeIfPresent(Int.self, forKey: .width) ?? 0
        height = try c.decodeIfPresent(Int.self, forKey: .height) ?? 0
        primary = try c.decodeIfPresent(Bool.self, forKey: .primary) ?? false
    }
}

struct HostInfo: Codable, Hashable, Sendable {
    var hostname: String
    var os: String
    var arch: String
    var nodeId: String
    var meshId: String
    var meshName: String
    var app: String
    var version: String
    var protocolVersion: Int
    var minClientProtocol: Int
    var pebbleLinked: Bool
    var localPebbleDetected: Bool
    var compat: UpdateCompatInfo?
    var permissions: HostPermissions
    var displays: [DisplayInfo]

    init(
        hostname: String = "",
        os: String = "",
        arch: String = "",
        nodeId: String = "",
        meshId: String = "",
        meshName: String = "",
        app: String = "",
        version: String = "",
        protocolVersion: Int = 0,
        minClientProtocol: Int = 0,
        pebbleLinked: Bool = false,
        localPebbleDetected: Bool = false,
        compat: UpdateCompatInfo? = nil,
        permissions: HostPermissions = HostPermissions(),
        displays: [DisplayInfo] = []
    ) {
        self.hostname = hostname
        self.os = os
        self.arch = arch
        self.nodeId = nodeId
        self.meshId = meshId
        self.meshName = meshName
        self.app = app
        self.version = version
        self.protocolVersion = protocolVersion
        self.minClientProtocol = minClientProtocol
        self.pebbleLinked = pebbleLinked
        self.localPebbleDetected = localPebbleDetected
        self.compat = compat
        self.permissions = permissions
        self.displays = displays
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hostname = try c.decodeIfPresent(String.self, forKey: .hostname) ?? ""
        os = try c.decodeIfPresent(String.self, forKey: .os) ?? ""
        arch = try c.decodeIfPresent(String.self, forKey: .arch) ?? ""
        nodeId = try c.decodeIfPresent(String.self, forKey: .nodeId) ?? ""
        meshId = try c.decodeIfPresent(String.self, forKey: .meshId) ?? ""
        meshName = try c.decodeIfPresent(String.self, forKey: .meshName) ?? ""
        app = try c.decodeIfPresent(String.self, forKey: .app) ?? ""
        version = try c.decodeIfPresent(String.self, forKey: .version) ?? ""
        protocolVersion = try c.decodeIfPresent(Int.self, forKey: .protocolVersion) ?? 0
        minClientProtocol = try c.decodeIfPresent(Int.self, forKey: .minClientProtocol) ?? 0
        pebbleLinked = try c.decodeIfPresent(Bool.self, forKey: .pebbleLinked) ?? false
        localPebbleDetected = try c.decodeIfPresent(Bool.self, forKey: .localPebbleDetected) ?? false
        compat = try c.decodeIfPresent(UpdateCompatInfo.self, forKey: .compat)
        permissions = try c.decodeIfPresent(HostPermissions.self, forKey: .permissions) ?? HostPermissions()
        displays = try c.decodeIfPresent([DisplayInfo].self, forKey: .displays) ?? []
    }

    var isMacOSHost: Bool {
        let normalized = os.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return normalized == "darwin" || normalized == "macos" || normalized == "osx"
    }

    var isLegacyOrProtocolDegraded: Bool {
        !hostname.isEmpty && (protocolVersion <= 0 || protocolVersion < 2)
    }
}

// MARK: - Vault Models

struct VaultItem: Codable, Identifiable, Hashable, Sendable {
    var id: String
    var kind: String
    var subtype: String
    var title: String
    var subtitle: String
    var username: String
    var url: String
    var hosts: [String]
    var envKeys: [String]
    var targetNodeId: String
    var hasTotp: Bool
    var updatedAt: String
    var sshPublicKey: String
    var sshFingerprint: String
    var sshAlgorithm: String
    var sshHost: String
    var sshPort: Int
    var otpType: String
    var hasRecoveryCodes: Bool
    var passkeyRpId: String
    var passkeyCredentialId: String
    var cardBrand: String
    var cardLast4: String
    var cardExpMonth: Int
    var cardExpYear: Int
    var cardNickname: String
    var billingAddressId: String
    var hasCvv: Bool
    var bankName: String
    var accountType: String
    var accountLast4: String
    var addrLabel: String
    var addrCitySummary: String

    enum CodingKeys: String, CodingKey {
        case id, kind, subtype, subkind, title, subtitle, username, url, hosts, envKeys, targetNodeId, hasTotp, updatedAt
        case sshPublicKey, sshFingerprint, sshAlgorithm, sshHost, sshPort
        case otpType, hasRecoveryCodes, passkeyRpId, passkeyCredentialId
        case cardBrand, cardLast4, cardExpMonth, cardExpYear, cardNickname, billingAddressId, hasCvv
        case bankName, accountType, accountLast4, addrLabel, addrCitySummary
    }

    init(
        id: String,
        kind: String,
        subtype: String = "",
        title: String,
        subtitle: String = "",
        username: String = "",
        url: String = "",
        hosts: [String] = [],
        envKeys: [String] = [],
        targetNodeId: String = "",
        hasTotp: Bool = false,
        updatedAt: String = "",
        sshPublicKey: String = "",
        sshFingerprint: String = "",
        sshAlgorithm: String = "",
        sshHost: String = "",
        sshPort: Int = 0,
        otpType: String = "",
        hasRecoveryCodes: Bool = false,
        passkeyRpId: String = "",
        passkeyCredentialId: String = "",
        cardBrand: String = "",
        cardLast4: String = "",
        cardExpMonth: Int = 0,
        cardExpYear: Int = 0,
        cardNickname: String = "",
        billingAddressId: String = "",
        hasCvv: Bool = false,
        bankName: String = "",
        accountType: String = "",
        accountLast4: String = "",
        addrLabel: String = "",
        addrCitySummary: String = ""
    ) {
        self.id = id
        self.kind = kind
        self.subtype = subtype
        self.title = title
        self.subtitle = subtitle
        self.username = username
        self.url = url
        self.hosts = hosts
        self.envKeys = envKeys
        self.targetNodeId = targetNodeId
        self.hasTotp = hasTotp
        self.updatedAt = updatedAt
        self.sshPublicKey = sshPublicKey
        self.sshFingerprint = sshFingerprint
        self.sshAlgorithm = sshAlgorithm
        self.sshHost = sshHost
        self.sshPort = sshPort
        self.otpType = otpType
        self.hasRecoveryCodes = hasRecoveryCodes
        self.passkeyRpId = passkeyRpId
        self.passkeyCredentialId = passkeyCredentialId
        self.cardBrand = cardBrand
        self.cardLast4 = cardLast4
        self.cardExpMonth = cardExpMonth
        self.cardExpYear = cardExpYear
        self.cardNickname = cardNickname
        self.billingAddressId = billingAddressId
        self.hasCvv = hasCvv
        self.bankName = bankName
        self.accountType = accountType
        self.accountLast4 = accountLast4
        self.addrLabel = addrLabel
        self.addrCitySummary = addrCitySummary
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? UUID().uuidString
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        let rawSubtype = try c.decodeIfPresent(String.self, forKey: .subtype) ?? ""
        let rawSubkind = try c.decodeIfPresent(String.self, forKey: .subkind) ?? ""
        subtype = rawSubtype.isEmpty ? rawSubkind : rawSubtype
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        subtitle = try c.decodeIfPresent(String.self, forKey: .subtitle) ?? ""
        username = try c.decodeIfPresent(String.self, forKey: .username) ?? ""
        url = try c.decodeIfPresent(String.self, forKey: .url) ?? ""
        hosts = try c.decodeIfPresent([String].self, forKey: .hosts) ?? []
        envKeys = try c.decodeIfPresent([String].self, forKey: .envKeys) ?? []
        targetNodeId = try c.decodeIfPresent(String.self, forKey: .targetNodeId) ?? ""
        hasTotp = try c.decodeIfPresent(Bool.self, forKey: .hasTotp) ?? false
        updatedAt = try c.decodeIfPresent(String.self, forKey: .updatedAt) ?? ""
        sshPublicKey = try c.decodeIfPresent(String.self, forKey: .sshPublicKey) ?? ""
        sshFingerprint = try c.decodeIfPresent(String.self, forKey: .sshFingerprint) ?? ""
        sshAlgorithm = try c.decodeIfPresent(String.self, forKey: .sshAlgorithm) ?? ""
        sshHost = try c.decodeIfPresent(String.self, forKey: .sshHost) ?? ""
        sshPort = try c.decodeIfPresent(Int.self, forKey: .sshPort) ?? 0
        otpType = try c.decodeIfPresent(String.self, forKey: .otpType) ?? ""
        hasRecoveryCodes = try c.decodeIfPresent(Bool.self, forKey: .hasRecoveryCodes) ?? false
        passkeyRpId = try c.decodeIfPresent(String.self, forKey: .passkeyRpId) ?? ""
        passkeyCredentialId = try c.decodeIfPresent(String.self, forKey: .passkeyCredentialId) ?? ""
        cardBrand = try c.decodeIfPresent(String.self, forKey: .cardBrand) ?? ""
        cardLast4 = try c.decodeIfPresent(String.self, forKey: .cardLast4) ?? ""
        cardExpMonth = try c.decodeIfPresent(Int.self, forKey: .cardExpMonth) ?? 0
        cardExpYear = try c.decodeIfPresent(Int.self, forKey: .cardExpYear) ?? 0
        cardNickname = try c.decodeIfPresent(String.self, forKey: .cardNickname) ?? ""
        billingAddressId = try c.decodeIfPresent(String.self, forKey: .billingAddressId) ?? ""
        hasCvv = try c.decodeIfPresent(Bool.self, forKey: .hasCvv) ?? false
        bankName = try c.decodeIfPresent(String.self, forKey: .bankName) ?? ""
        accountType = try c.decodeIfPresent(String.self, forKey: .accountType) ?? ""
        accountLast4 = try c.decodeIfPresent(String.self, forKey: .accountLast4) ?? ""
        addrLabel = try c.decodeIfPresent(String.self, forKey: .addrLabel) ?? ""
        addrCitySummary = try c.decodeIfPresent(String.self, forKey: .addrCitySummary) ?? ""
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(id, forKey: .id)
        try c.encode(kind, forKey: .kind)
        try c.encode(subtype, forKey: .subtype)
        try c.encode(title, forKey: .title)
        try c.encode(subtitle, forKey: .subtitle)
        try c.encode(username, forKey: .username)
        try c.encode(url, forKey: .url)
        try c.encode(hosts, forKey: .hosts)
        try c.encode(envKeys, forKey: .envKeys)
        try c.encode(targetNodeId, forKey: .targetNodeId)
        try c.encode(hasTotp, forKey: .hasTotp)
        try c.encode(updatedAt, forKey: .updatedAt)
        try c.encode(sshPublicKey, forKey: .sshPublicKey)
        try c.encode(sshFingerprint, forKey: .sshFingerprint)
        try c.encode(sshAlgorithm, forKey: .sshAlgorithm)
        try c.encode(sshHost, forKey: .sshHost)
        try c.encode(sshPort, forKey: .sshPort)
    }
}

struct VaultSecretPayload: Codable, Hashable, Sendable {
    var password: String
    var env: [String: String]
    var privateKey: String
    var passphrase: String
    var totpSecret: String
    var customFields: [String: String]
    var note: String

    init(
        password: String = "",
        env: [String: String] = [:],
        privateKey: String = "",
        passphrase: String = "",
        totpSecret: String = "",
        customFields: [String: String] = [:],
        note: String = ""
    ) {
        self.password = password
        self.env = env
        self.privateKey = privateKey
        self.passphrase = passphrase
        self.totpSecret = totpSecret
        self.customFields = customFields
        self.note = note
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        password = try c.decodeIfPresent(String.self, forKey: .password) ?? ""
        env = try c.decodeIfPresent([String: String].self, forKey: .env) ?? [:]
        privateKey = try c.decodeIfPresent(String.self, forKey: .privateKey) ?? ""
        passphrase = try c.decodeIfPresent(String.self, forKey: .passphrase) ?? ""
        totpSecret = try c.decodeIfPresent(String.self, forKey: .totpSecret) ?? ""
        customFields = try c.decodeIfPresent([String: String].self, forKey: .customFields) ?? [:]
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
    }
}

struct VaultRevealedItem: Codable, Hashable, Sendable {
    var item: VaultItem?
    var secret: VaultSecretPayload
    var totpCode: String
    var totpRemainingSec: Int

    init(
        item: VaultItem? = nil,
        secret: VaultSecretPayload = VaultSecretPayload(),
        totpCode: String = "",
        totpRemainingSec: Int = 0
    ) {
        self.item = item
        self.secret = secret
        self.totpCode = totpCode
        self.totpRemainingSec = totpRemainingSec
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        item = try c.decodeIfPresent(VaultItem.self, forKey: .item)
        secret = try c.decodeIfPresent(VaultSecretPayload.self, forKey: .secret) ?? VaultSecretPayload()
        totpCode = try c.decodeIfPresent(String.self, forKey: .totpCode) ?? ""
        totpRemainingSec = try c.decodeIfPresent(Int.self, forKey: .totpRemainingSec) ?? 0
    }
}

struct VaultCreateRequest: Codable, Sendable {
    var kind: String
    var subtype: String?
    var title: String
    var username: String?
    var password: String?
    var url: String?
    var hosts: [String]
    var targetNodeId: String?
    var totpSecret: String?

    init(
        kind: String,
        subtype: String? = nil,
        title: String,
        username: String? = nil,
        password: String? = nil,
        url: String? = nil,
        hosts: [String] = [],
        targetNodeId: String? = nil,
        totpSecret: String? = nil
    ) {
        self.kind = kind
        self.subtype = subtype
        self.title = title
        self.username = username
        self.password = password
        self.url = url
        self.hosts = hosts
        self.targetNodeId = targetNodeId
        self.totpSecret = totpSecret
    }

    enum CodingKeys: String, CodingKey {
        case kind, subtype, title, username, password, url, hosts, targetNodeId, totpSecret
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(kind, forKey: .kind)
        if let subtype, !subtype.isEmpty { try c.encode(subtype, forKey: .subtype) }
        try c.encode(title, forKey: .title)
        if let username, !username.isEmpty { try c.encode(username, forKey: .username) }
        if let password, !password.isEmpty { try c.encode(password, forKey: .password) }
        if let url, !url.isEmpty { try c.encode(url, forKey: .url) }
        if !hosts.isEmpty { try c.encode(hosts, forKey: .hosts) }
        if let targetNodeId, !targetNodeId.isEmpty { try c.encode(targetNodeId, forKey: .targetNodeId) }
        if let totpSecret, !totpSecret.isEmpty { try c.encode(totpSecret, forKey: .totpSecret) }
    }
}

struct TOTPCodeResponse: Codable, Hashable, Sendable {
    var code: String
    var remainingSec: Int
    var period: Int

    init(code: String = "", remainingSec: Int = 0, period: Int = 30) {
        self.code = code
        self.remainingSec = remainingSec
        self.period = period
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        code = try c.decodeIfPresent(String.self, forKey: .code) ?? ""
        remainingSec = try c.decodeIfPresent(Int.self, forKey: .remainingSec) ?? 0
        period = try c.decodeIfPresent(Int.self, forKey: .period) ?? 30
    }
}

// MARK: - Zero-Clipboard Autofill Models

struct FocusContext: Codable, Hashable, Sendable {
    var app: String
    var bundleId: String
    var windowTitle: String
    var url: String
    var focusedRole: String
    var focusedSubrole: String
    var isSecureField: Bool
    var targetNodeId: String
    var probedAt: String

    init(
        app: String = "",
        bundleId: String = "",
        windowTitle: String = "",
        url: String = "",
        focusedRole: String = "",
        focusedSubrole: String = "",
        isSecureField: Bool = false,
        targetNodeId: String = "",
        probedAt: String = ""
    ) {
        self.app = app
        self.bundleId = bundleId
        self.windowTitle = windowTitle
        self.url = url
        self.focusedRole = focusedRole
        self.focusedSubrole = focusedSubrole
        self.isSecureField = isSecureField
        self.targetNodeId = targetNodeId
        self.probedAt = probedAt
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        app = try c.decodeIfPresent(String.self, forKey: .app) ?? ""
        bundleId = try c.decodeIfPresent(String.self, forKey: .bundleId) ?? ""
        windowTitle = try c.decodeIfPresent(String.self, forKey: .windowTitle) ?? ""
        url = try c.decodeIfPresent(String.self, forKey: .url) ?? ""
        focusedRole = try c.decodeIfPresent(String.self, forKey: .focusedRole) ?? ""
        focusedSubrole = try c.decodeIfPresent(String.self, forKey: .focusedSubrole) ?? ""
        isSecureField = try c.decodeIfPresent(Bool.self, forKey: .isSecureField) ?? false
        targetNodeId = try c.decodeIfPresent(String.self, forKey: .targetNodeId) ?? ""
        probedAt = try c.decodeIfPresent(String.self, forKey: .probedAt) ?? ""
    }
}

struct AutofillCandidateItem: Codable, Identifiable, Hashable, Sendable {
    var id: String
    var kind: String
    var title: String
    var subtitle: String
    var url: String
    var hosts: [String]
    var username: String
    var hasTotp: Bool

    init(
        id: String = "",
        kind: String = "",
        title: String = "",
        subtitle: String = "",
        url: String = "",
        hosts: [String] = [],
        username: String = "",
        hasTotp: Bool = false
    ) {
        self.id = id
        self.kind = kind
        self.title = title
        self.subtitle = subtitle
        self.url = url
        self.hosts = hosts
        self.username = username
        self.hasTotp = hasTotp
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        subtitle = try c.decodeIfPresent(String.self, forKey: .subtitle) ?? ""
        url = try c.decodeIfPresent(String.self, forKey: .url) ?? ""
        hosts = try c.decodeIfPresent([String].self, forKey: .hosts) ?? []
        username = try c.decodeIfPresent(String.self, forKey: .username) ?? ""
        hasTotp = try c.decodeIfPresent(Bool.self, forKey: .hasTotp) ?? false
    }
}

struct FillCandidate: Codable, Identifiable, Hashable, Sendable {
    var id: String { item.id }
    var item: AutofillCandidateItem
    var score: Int
    var reason: String
    var recommendedMode: String

    init(
        item: AutofillCandidateItem = AutofillCandidateItem(),
        score: Int = 0,
        reason: String = "",
        recommendedMode: String = "password_only"
    ) {
        self.item = item
        self.score = score
        self.reason = reason
        self.recommendedMode = recommendedMode
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        item = try c.decodeIfPresent(AutofillCandidateItem.self, forKey: .item) ?? AutofillCandidateItem()
        score = try c.decodeIfPresent(Int.self, forKey: .score) ?? 0
        reason = try c.decodeIfPresent(String.self, forKey: .reason) ?? ""
        recommendedMode = try c.decodeIfPresent(String.self, forKey: .recommendedMode) ?? "password_only"
    }
}

struct MatchResult: Codable, Hashable, Sendable {
    var candidates: [FillCandidate]
    var ambiguous: Bool
    var isOsAuthContext: Bool
    var normalizedHost: String

    init(
        candidates: [FillCandidate] = [],
        ambiguous: Bool = false,
        isOsAuthContext: Bool = false,
        normalizedHost: String = ""
    ) {
        self.candidates = candidates
        self.ambiguous = ambiguous
        self.isOsAuthContext = isOsAuthContext
        self.normalizedHost = normalizedHost
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        candidates = try c.decodeIfPresent([FillCandidate].self, forKey: .candidates) ?? []
        ambiguous = try c.decodeIfPresent(Bool.self, forKey: .ambiguous) ?? false
        isOsAuthContext = try c.decodeIfPresent(Bool.self, forKey: .isOsAuthContext) ?? false
        normalizedHost = try c.decodeIfPresent(String.self, forKey: .normalizedHost) ?? ""
    }
}

struct AutofillProbeResponse: Codable, Hashable, Sendable {
    var focus: FocusContext
    var isSecureField: Bool
    var focusHash: String

    init(focus: FocusContext = FocusContext(), isSecureField: Bool = false, focusHash: String = "") {
        self.focus = focus
        self.isSecureField = isSecureField
        self.focusHash = focusHash
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        focus = try c.decodeIfPresent(FocusContext.self, forKey: .focus) ?? FocusContext()
        isSecureField = try c.decodeIfPresent(Bool.self, forKey: .isSecureField) ?? focus.isSecureField
        focusHash = try c.decodeIfPresent(String.self, forKey: .focusHash) ?? ""
    }
}

struct AutofillMatchResponse: Codable, Hashable, Sendable {
    var focus: FocusContext
    var isSecureField: Bool
    var match: MatchResult

    init(
        focus: FocusContext = FocusContext(),
        isSecureField: Bool = false,
        match: MatchResult = MatchResult()
    ) {
        self.focus = focus
        self.isSecureField = isSecureField
        self.match = match
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        focus = try c.decodeIfPresent(FocusContext.self, forKey: .focus) ?? FocusContext()
        isSecureField = try c.decodeIfPresent(Bool.self, forKey: .isSecureField) ?? focus.isSecureField
        match = try c.decodeIfPresent(MatchResult.self, forKey: .match) ?? MatchResult()
    }
}

struct FillChallenge: Codable, Identifiable, Hashable, Sendable {
    var id: String { challengeId }
    var challengeId: String
    var nonce: String
    var itemId: String
    var targetNodeId: String
    var mode: String
    var focusHash: String
    var expiresAt: String
    var ttlSeconds: Int

    init(
        challengeId: String = "",
        nonce: String = "",
        itemId: String = "",
        targetNodeId: String = "",
        mode: String = "password_only",
        focusHash: String = "",
        expiresAt: String = "",
        ttlSeconds: Int = 30
    ) {
        self.challengeId = challengeId
        self.nonce = nonce
        self.itemId = itemId
        self.targetNodeId = targetNodeId
        self.mode = mode
        self.focusHash = focusHash
        self.expiresAt = expiresAt
        self.ttlSeconds = ttlSeconds
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        challengeId = try c.decodeIfPresent(String.self, forKey: .challengeId) ?? ""
        nonce = try c.decodeIfPresent(String.self, forKey: .nonce) ?? ""
        itemId = try c.decodeIfPresent(String.self, forKey: .itemId) ?? ""
        targetNodeId = try c.decodeIfPresent(String.self, forKey: .targetNodeId) ?? ""
        mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? "password_only"
        focusHash = try c.decodeIfPresent(String.self, forKey: .focusHash) ?? ""
        expiresAt = try c.decodeIfPresent(String.self, forKey: .expiresAt) ?? ""
        ttlSeconds = try c.decodeIfPresent(Int.self, forKey: .ttlSeconds) ?? 30
    }
}

struct AuditReceipt: Codable, Hashable, Sendable {
    var receiptId: String
    var clipboardTouched: Bool
    var stepsExecuted: [String]

    init(receiptId: String = "", clipboardTouched: Bool = false, stepsExecuted: [String] = []) {
        self.receiptId = receiptId
        self.clipboardTouched = clipboardTouched
        self.stepsExecuted = stepsExecuted
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        receiptId = try c.decodeIfPresent(String.self, forKey: .receiptId) ?? ""
        clipboardTouched = try c.decodeIfPresent(Bool.self, forKey: .clipboardTouched) ?? false
        if let list = try? c.decodeIfPresent([String].self, forKey: .stepsExecuted) {
            stepsExecuted = list
        } else if let count = try? c.decodeIfPresent(Int.self, forKey: .stepsExecuted), count > 0 {
            stepsExecuted = ["\(count) step(s)"]
        } else {
            stepsExecuted = []
        }
    }
}

struct FillExecuteResult: Codable, Hashable, Sendable {
    var success: Bool
    var errorMessage: String?
    var receipt: AuditReceipt?

    init(success: Bool = false, errorMessage: String? = nil, receipt: AuditReceipt? = nil) {
        self.success = success
        self.errorMessage = errorMessage
        self.receipt = receipt
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        success = try c.decodeIfPresent(Bool.self, forKey: .success) ?? false
        errorMessage = try c.decodeIfPresent(String.self, forKey: .errorMessage)
        receipt = try c.decodeIfPresent(AuditReceipt.self, forKey: .receipt)
    }
}

struct AuditEvent: Codable, Identifiable, Hashable, Sendable {
    var id: String { "\(occurredAt)-\(action)-\(itemId)" }
    var occurredAt: String
    var action: String
    var outcome: String
    var reason: String
    var mode: String
    var itemId: String
    var clipboardTouched: Bool

    init(
        occurredAt: String = "",
        action: String = "",
        outcome: String = "",
        reason: String = "",
        mode: String = "",
        itemId: String = "",
        clipboardTouched: Bool = false
    ) {
        self.occurredAt = occurredAt
        self.action = action
        self.outcome = outcome
        self.reason = reason
        self.mode = mode
        self.itemId = itemId
        self.clipboardTouched = clipboardTouched
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        occurredAt = try c.decodeIfPresent(String.self, forKey: .occurredAt) ?? ""
        action = try c.decodeIfPresent(String.self, forKey: .action) ?? ""
        outcome = try c.decodeIfPresent(String.self, forKey: .outcome) ?? ""
        reason = try c.decodeIfPresent(String.self, forKey: .reason) ?? ""
        mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? ""
        itemId = try c.decodeIfPresent(String.self, forKey: .itemId) ?? ""
        clipboardTouched = try c.decodeIfPresent(Bool.self, forKey: .clipboardTouched) ?? false
    }
}

// MARK: - Multi-Host Management

struct SavedHost: Codable, Identifiable, Hashable, Sendable {
    var id: String
    var name: String
    var url: String
    var lastConnectedAt: Date?

    init(id: String = UUID().uuidString, name: String, url: String, lastConnectedAt: Date? = nil) {
        self.id = id
        self.name = name
        self.url = url
        self.lastConnectedAt = lastConnectedAt
    }

    var displayName: String {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmed.isEmpty {
            let cleaned = PebbleHostNameCleaner.clean(trimmed)
            return cleaned.isEmpty ? trimmed : cleaned
        }
        if let host = URL(string: url)?.host, !host.isEmpty {
            let cleaned = PebbleHostNameCleaner.clean(host)
            return cleaned.isEmpty ? host : cleaned
        }
        return url
    }
}

// MARK: - Remote Settings & Diagnostics Contract

struct RemoteSettings: Codable, Equatable, Sendable {
    var defaultPreset: String
    var defaultFps: Int
    var audioEnabled: Bool
    var curtainEnabled: Bool
    var allowPeerView: Bool
    var allowPeerControl: Bool
    var requireBiometricAutofill: Bool
    var clipboardClearSeconds: Int

    init(
        defaultPreset: String = "auto",
        defaultFps: Int = 60,
        audioEnabled: Bool = true,
        curtainEnabled: Bool = false,
        allowPeerView: Bool = true,
        allowPeerControl: Bool = true,
        requireBiometricAutofill: Bool = true,
        clipboardClearSeconds: Int = 60
    ) {
        self.defaultPreset = defaultPreset
        self.defaultFps = defaultFps
        self.audioEnabled = audioEnabled
        self.curtainEnabled = curtainEnabled
        self.allowPeerView = allowPeerView
        self.allowPeerControl = allowPeerControl
        self.requireBiometricAutofill = requireBiometricAutofill
        self.clipboardClearSeconds = clipboardClearSeconds
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        defaultPreset = try c.decodeIfPresent(String.self, forKey: .defaultPreset) ?? "auto"
        defaultFps = try c.decodeIfPresent(Int.self, forKey: .defaultFps) ?? 60
        audioEnabled = try c.decodeIfPresent(Bool.self, forKey: .audioEnabled) ?? true
        curtainEnabled = try c.decodeIfPresent(Bool.self, forKey: .curtainEnabled) ?? false
        allowPeerView = try c.decodeIfPresent(Bool.self, forKey: .allowPeerView) ?? true
        allowPeerControl = try c.decodeIfPresent(Bool.self, forKey: .allowPeerControl) ?? true
        requireBiometricAutofill = try c.decodeIfPresent(Bool.self, forKey: .requireBiometricAutofill) ?? true
        clipboardClearSeconds = try c.decodeIfPresent(Int.self, forKey: .clipboardClearSeconds) ?? 60
    }
}

enum AppLanguage: String, CaseIterable, Identifiable, Codable, Sendable {
    case system = "system"
    case en = "en"
    case zhCN = "zh-CN"
    case zhTW = "zh-TW"
    case ja = "ja"
    case ko = "ko"
    case ru = "ru"
    case es = "es"
    case fr = "fr"
    case de = "de"

    var id: String { rawValue }

    var nativeLabel: String {
        switch self {
        case .system: return PebbleI18n.t("settings_language_system", fallback: "Follow System")
        case .en: return "English"
        case .zhCN: return "简体中文" // i18n:allow-cjk
        case .zhTW: return "繁體中文" // i18n:allow-cjk
        case .ja: return "日本語" // i18n:allow-cjk
        case .ko: return "한국어" // i18n:allow-cjk
        case .ru: return "Русский"
        case .es: return "Español"
        case .fr: return "Français"
        case .de: return "Deutsch"
        }
    }
}

enum PebbleI18n {
    static let languageDefaultsKey = "pebble.remoteDesktop.language"
    static let supportedLocales: [String] = ["en", "zh-CN", "zh-TW", "ja", "ko", "ru", "es", "fr", "de"]

    private static let lock = NSLock()
    private static var cache: [String: [String: String]] = [:]
    private static var cachedActiveLocale: String?
    private static var currentPreference: String = {
        #if DEBUG
        if let arg = ProcessInfo.processInfo.arguments.first(where: { $0.hasPrefix("--showcase-lang=") }) {
            let val = String(arg.dropFirst("--showcase-lang=".count)).trimmingCharacters(in: .whitespacesAndNewlines)
            if !val.isEmpty { return normalizeLocaleTag(val) }
        }
        #endif
        if let saved = UserDefaults.standard.string(forKey: languageDefaultsKey), !saved.isEmpty {
            return saved
        }
        return AppLanguage.system.rawValue
    }()

    static func normalizeLocaleTag(_ raw: String) -> String {
        let lower = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            .replacingOccurrences(of: "_", with: "-")
            .lowercased()
        if lower.isEmpty || lower == "system" { return "en" }
        if lower.hasPrefix("zh-hant") || lower.hasPrefix("zh-tw") || lower.hasPrefix("zh-hk") || lower.hasPrefix("zh-mo") {
            return "zh-TW"
        }
        if lower.hasPrefix("zh") { return "zh-CN" }
        if lower.hasPrefix("ja") { return "ja" }
        if lower.hasPrefix("ko") { return "ko" }
        if lower.hasPrefix("ru") { return "ru" }
        if lower.hasPrefix("es") { return "es" }
        if lower.hasPrefix("fr") { return "fr" }
        if lower.hasPrefix("de") { return "de" }
        return "en"
    }

    static func systemPreferredLocale() -> String {
        #if DEBUG
        if let arg = ProcessInfo.processInfo.arguments.first(where: { $0.hasPrefix("--showcase-lang=") }) {
            let val = String(arg.dropFirst("--showcase-lang=".count)).trimmingCharacters(in: .whitespacesAndNewlines)
            if !val.isEmpty { return normalizeLocaleTag(val) }
        }
        #endif
        if let udLang = UserDefaults.standard.stringArray(forKey: "AppleLanguages")?.first, !udLang.isEmpty {
            return normalizeLocaleTag(udLang)
        }
        if let first = Locale.preferredLanguages.first, !first.isEmpty {
            return normalizeLocaleTag(first)
        }
        return "en"
    }

    static func resolveLocale(preference: String) -> String {
        let trimmed = preference.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty || trimmed == AppLanguage.system.rawValue {
            return systemPreferredLocale()
        }
        return normalizeLocaleTag(trimmed)
    }

    static func resourceName(for locale: String) -> String {
        switch locale {
        case "zh-CN": return "strings-zh"
        default: return "strings-\(locale)"
        }
    }

    static func setPreference(_ preference: String) {
        let normalizedPref = preference.isEmpty ? AppLanguage.system.rawValue : preference
        let resolved = resolveLocale(preference: normalizedPref)
        lock.lock()
        currentPreference = normalizedPref
        cachedActiveLocale = resolved
        lock.unlock()
    }

    static var activeLocale: String {
        lock.lock()
        if let cached = cachedActiveLocale {
            lock.unlock()
            return cached
        }
        let pref = currentPreference
        lock.unlock()
        let resolved = resolveLocale(preference: pref)
        lock.lock()
        if currentPreference == pref {
            cachedActiveLocale = resolved
        }
        lock.unlock()
        return resolved
    }

    private static let tableDecoderLock = NSLock()
    private static let tableDecoder = JSONDecoder()

    private static func decodeStringTable(from data: Data) -> [String: String]? {
        tableDecoderLock.lock()
        defer { tableDecoderLock.unlock() }
        return try? tableDecoder.decode([String: String].self, from: data)
    }

    private static func loadTable(for locale: String) -> [String: String] {
        lock.lock()
        if let cached = cache[locale] {
            lock.unlock()
            return cached
        }
        lock.unlock()

        let resource = resourceName(for: locale)
        var loaded: [String: String] = [:]
        if let url = Bundle.main.url(forResource: resource, withExtension: "json"),
           let data = try? Data(contentsOf: url),
           let dict = decodeStringTable(from: data) {
            loaded = dict
        }

        lock.lock()
        cache[locale] = loaded
        lock.unlock()
        return loaded
    }

    static func t(_ key: String, fallback: String? = nil) -> String {
        lock.lock()
        if let locale = cachedActiveLocale, let primary = cache[locale] {
            if let hit = primary[key] {
                lock.unlock()
                return hit
            }
            if locale == "en" {
                lock.unlock()
                return fallback ?? key
            }
            if let enTable = cache["en"] {
                lock.unlock()
                return enTable[key] ?? fallback ?? key
            }
        }
        lock.unlock()

        let locale = activeLocale
        let primary = loadTable(for: locale)
        if let hit = primary[key] {
            return hit
        }
        if locale != "en", let enHit = loadTable(for: "en")[key] {
            return enHit
        }
        return fallback ?? key
    }
}

struct HostDiagnostics: Codable, Equatable, Sendable {
    var app: String
    var version: String
    var hostname: String
    var os: String
    var arch: String
    var uptimeSeconds: Int
    var pebbleLinked: Bool
    var pebbleDaemonReachable: Bool
    var pairedPeerCount: Int
    var activeInviteCount: Int
    var vaultItemCount: Int
    var auditEventCount: Int

    init(
        app: String = "",
        version: String = "",
        hostname: String = "",
        os: String = "",
        arch: String = "",
        uptimeSeconds: Int = 0,
        pebbleLinked: Bool = false,
        pebbleDaemonReachable: Bool = false,
        pairedPeerCount: Int = 0,
        activeInviteCount: Int = 0,
        vaultItemCount: Int = 0,
        auditEventCount: Int = 0
    ) {
        self.app = app
        self.version = version
        self.hostname = hostname
        self.os = os
        self.arch = arch
        self.uptimeSeconds = uptimeSeconds
        self.pebbleLinked = pebbleLinked
        self.pebbleDaemonReachable = pebbleDaemonReachable
        self.pairedPeerCount = pairedPeerCount
        self.activeInviteCount = activeInviteCount
        self.vaultItemCount = vaultItemCount
        self.auditEventCount = auditEventCount
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        app = try c.decodeIfPresent(String.self, forKey: .app) ?? ""
        version = try c.decodeIfPresent(String.self, forKey: .version) ?? ""
        hostname = try c.decodeIfPresent(String.self, forKey: .hostname) ?? ""
        os = try c.decodeIfPresent(String.self, forKey: .os) ?? ""
        arch = try c.decodeIfPresent(String.self, forKey: .arch) ?? ""
        uptimeSeconds = try c.decodeIfPresent(Int.self, forKey: .uptimeSeconds) ?? 0
        pebbleLinked = try c.decodeIfPresent(Bool.self, forKey: .pebbleLinked) ?? false
        pebbleDaemonReachable = try c.decodeIfPresent(Bool.self, forKey: .pebbleDaemonReachable) ?? false
        pairedPeerCount = try c.decodeIfPresent(Int.self, forKey: .pairedPeerCount) ?? 0
        activeInviteCount = try c.decodeIfPresent(Int.self, forKey: .activeInviteCount) ?? 0
        vaultItemCount = try c.decodeIfPresent(Int.self, forKey: .vaultItemCount) ?? 0
        auditEventCount = try c.decodeIfPresent(Int.self, forKey: .auditEventCount) ?? 0
    }
}

// MARK: - Auto-Update & Compatibility Models

struct UpdateCompatInfo: Codable, Hashable, Sendable {
    var minClientVersion: String
    var minHostVersion: String
    var schemaVersion: Int

    init(minClientVersion: String = "", minHostVersion: String = "", schemaVersion: Int = 0) {
        self.minClientVersion = minClientVersion
        self.minHostVersion = minHostVersion
        self.schemaVersion = schemaVersion
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        minClientVersion = try c.decodeIfPresent(String.self, forKey: .minClientVersion) ?? ""
        minHostVersion = try c.decodeIfPresent(String.self, forKey: .minHostVersion) ?? ""
        schemaVersion = try c.decodeIfPresent(Int.self, forKey: .schemaVersion) ?? 0
    }
}

struct UpdateAsset: Codable, Hashable, Sendable {
    var name: String
    var url: String
    var sha256: String
    var size: Int64
    var platform: String
    var arch: String
    var kind: String

    init(
        name: String = "",
        url: String = "",
        sha256: String = "",
        size: Int64 = 0,
        platform: String = "",
        arch: String = "",
        kind: String = ""
    ) {
        self.name = name
        self.url = url
        self.sha256 = sha256
        self.size = size
        self.platform = platform
        self.arch = arch
        self.kind = kind
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        url = try c.decodeIfPresent(String.self, forKey: .url) ?? ""
        sha256 = try c.decodeIfPresent(String.self, forKey: .sha256) ?? ""
        size = try c.decodeIfPresent(Int64.self, forKey: .size) ?? 0
        platform = try c.decodeIfPresent(String.self, forKey: .platform) ?? ""
        arch = try c.decodeIfPresent(String.self, forKey: .arch) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
    }
}

struct UpdateReleaseInfo: Codable, Hashable, Sendable {
    var version: String
    var build: Int
    var tag: String
    var notes: String
    var publishedAt: String
    var htmlUrl: String
    var assets: [UpdateAsset]
    var compat: UpdateCompatInfo?

    enum CodingKeys: String, CodingKey {
        case version, build, tag, notes, publishedAt, htmlUrl, url, assets, compat
    }

    init(
        version: String = "",
        build: Int = 0,
        tag: String = "",
        notes: String = "",
        publishedAt: String = "",
        htmlUrl: String = "",
        assets: [UpdateAsset] = [],
        compat: UpdateCompatInfo? = nil
    ) {
        self.version = version
        self.build = build
        self.tag = tag
        self.notes = notes
        self.publishedAt = publishedAt
        self.htmlUrl = htmlUrl
        self.assets = assets
        self.compat = compat
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        version = try c.decodeIfPresent(String.self, forKey: .version) ?? ""
        build = try c.decodeIfPresent(Int.self, forKey: .build) ?? 0
        tag = try c.decodeIfPresent(String.self, forKey: .tag) ?? ""
        notes = try c.decodeIfPresent(String.self, forKey: .notes) ?? ""
        publishedAt = try c.decodeIfPresent(String.self, forKey: .publishedAt) ?? ""
        let rawHtmlUrl = try c.decodeIfPresent(String.self, forKey: .htmlUrl) ?? ""
        let rawUrl = try c.decodeIfPresent(String.self, forKey: .url) ?? ""
        htmlUrl = rawHtmlUrl.isEmpty ? rawUrl : rawHtmlUrl
        if let list = try? c.decodeIfPresent([UpdateAsset].self, forKey: .assets) {
            assets = list
        } else {
            assets = []
        }
        compat = try c.decodeIfPresent(UpdateCompatInfo.self, forKey: .compat)
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(version, forKey: .version)
        try c.encode(build, forKey: .build)
        try c.encode(tag, forKey: .tag)
        try c.encode(notes, forKey: .notes)
        try c.encode(publishedAt, forKey: .publishedAt)
        try c.encode(htmlUrl, forKey: .htmlUrl)
        try c.encode(assets, forKey: .assets)
        try c.encodeIfPresent(compat, forKey: .compat)
    }

    var displayTag: String {
        if !tag.isEmpty { return tag }
        if !version.isEmpty { return version.hasPrefix("v") ? version : "v\(version)" }
        return ""
    }
}

struct UpdateConfig: Codable, Hashable, Sendable {
    var autoCheck: Bool
    var autoApply: Bool
    var autoFollowPeers: Bool
    var channel: String
    var interval: String

    init(
        autoCheck: Bool = true,
        autoApply: Bool = false,
        autoFollowPeers: Bool = true,
        channel: String = "stable",
        interval: String = "6h"
    ) {
        self.autoCheck = autoCheck
        self.autoApply = autoApply
        self.autoFollowPeers = autoFollowPeers
        self.channel = channel
        self.interval = interval
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        autoCheck = try c.decodeIfPresent(Bool.self, forKey: .autoCheck) ?? true
        autoApply = try c.decodeIfPresent(Bool.self, forKey: .autoApply) ?? false
        autoFollowPeers = try c.decodeIfPresent(Bool.self, forKey: .autoFollowPeers) ?? true
        channel = try c.decodeIfPresent(String.self, forKey: .channel) ?? "stable"
        interval = try c.decodeIfPresent(String.self, forKey: .interval) ?? "6h"
    }
}

struct UpdateConfigPatch: Encodable, Sendable {
    var autoCheck: Bool?
    var autoApply: Bool?
    var autoFollowPeers: Bool?
    var channel: String?
    var interval: String?

    var isEmpty: Bool {
        autoCheck == nil && autoApply == nil && autoFollowPeers == nil && channel == nil && interval == nil
    }
}

struct UpdateDrainInfo: Codable, Hashable, Sendable {
    var activeViewers: Int
    var activeControllers: Int
    var activeTurns: Int
    var deferred: Bool
    var reason: String?

    var total: Int { activeViewers + activeControllers + activeTurns }

    init(
        activeViewers: Int = 0,
        activeControllers: Int = 0,
        activeTurns: Int = 0,
        deferred: Bool = false,
        reason: String? = nil
    ) {
        self.activeViewers = activeViewers
        self.activeControllers = activeControllers
        self.activeTurns = activeTurns
        self.deferred = deferred
        self.reason = reason
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        activeViewers = try c.decodeIfPresent(Int.self, forKey: .activeViewers) ?? 0
        activeControllers = try c.decodeIfPresent(Int.self, forKey: .activeControllers) ?? 0
        activeTurns = try c.decodeIfPresent(Int.self, forKey: .activeTurns) ?? 0
        deferred = try c.decodeIfPresent(Bool.self, forKey: .deferred) ?? false
        reason = try c.decodeIfPresent(String.self, forKey: .reason)
    }
}

struct UpdateStatus: Codable, Hashable, Sendable {
    var currentVersion: String
    var state: String
    var hasUpdate: Bool
    var latest: UpdateReleaseInfo?
    var checkedAt: String?
    var error: String?
    var errorCode: String?
    var config: UpdateConfig
    var selfUpdateSupported: Bool
    var selfUpdateReason: String?
    var installKind: String?
    var progress: Int?
    var drain: UpdateDrainInfo?

    init(
        currentVersion: String = "",
        state: String = "idle",
        hasUpdate: Bool = false,
        latest: UpdateReleaseInfo? = nil,
        checkedAt: String? = nil,
        error: String? = nil,
        errorCode: String? = nil,
        config: UpdateConfig = UpdateConfig(),
        selfUpdateSupported: Bool = false,
        selfUpdateReason: String? = nil,
        installKind: String? = nil,
        progress: Int? = nil,
        drain: UpdateDrainInfo? = nil
    ) {
        self.currentVersion = currentVersion
        self.state = state
        self.hasUpdate = hasUpdate
        self.latest = latest
        self.checkedAt = checkedAt
        self.error = error
        self.errorCode = errorCode
        self.config = config
        self.selfUpdateSupported = selfUpdateSupported
        self.selfUpdateReason = selfUpdateReason
        self.installKind = installKind
        self.progress = progress
        self.drain = drain
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        currentVersion = try c.decodeIfPresent(String.self, forKey: .currentVersion) ?? ""
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? "idle"
        hasUpdate = try c.decodeIfPresent(Bool.self, forKey: .hasUpdate) ?? false
        latest = try c.decodeIfPresent(UpdateReleaseInfo.self, forKey: .latest)
        checkedAt = try c.decodeIfPresent(String.self, forKey: .checkedAt)
        error = try c.decodeIfPresent(String.self, forKey: .error)
        errorCode = try c.decodeIfPresent(String.self, forKey: .errorCode)
        config = try c.decodeIfPresent(UpdateConfig.self, forKey: .config) ?? UpdateConfig()
        selfUpdateSupported = try c.decodeIfPresent(Bool.self, forKey: .selfUpdateSupported) ?? false
        selfUpdateReason = try c.decodeIfPresent(String.self, forKey: .selfUpdateReason)
        installKind = try c.decodeIfPresent(String.self, forKey: .installKind)
        progress = try c.decodeIfPresent(Int.self, forKey: .progress)
        drain = try c.decodeIfPresent(UpdateDrainInfo.self, forKey: .drain)
    }

    var isApplying: Bool {
        switch state {
        case "downloading", "staging", "ready_to_install", "applying", "verifying", "waiting_idle", "draining", "restarting":
            return true
        default:
            return false
        }
    }

    var isChecking: Bool {
        state == "checking"
    }
}

struct ClientUpdateInfo: Equatable, Sendable {
    var latestVersion: String
    var minClientVersion: String
    var hasUpdate: Bool
    var requiresUpgrade: Bool
    var notes: String
    var htmlUrl: String
    var checkedAt: Date
    var error: String?
}

struct UpdateManifestPayload: Codable, Sendable {
    var schemaVersion: Int?
    var version: String?
    var tag: String?
    var notes: String?
    var htmlUrl: String?
    var url: String?
    var latest: UpdateReleaseInfo?
    var channels: [String: UpdateReleaseInfo]?
    var compat: UpdateCompatInfo?

    /// Resolves the best release entry matching `preferredChannel`, supporting both
    /// schemaVersion 1 (`channels.stable`) and legacy flat/`latest` manifests.
    func resolvedRelease(preferredChannel: String = "stable") -> UpdateReleaseInfo? {
        if let channels {
            if let ch = channels[preferredChannel] { return ch }
            if let stable = channels["stable"] { return stable }
            if let first = channels.values.first { return first }
        }
        if let latest { return latest }
        let ver = (version ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if !ver.isEmpty {
            return UpdateReleaseInfo(
                version: ver,
                tag: tag ?? "",
                notes: notes ?? "",
                htmlUrl: (htmlUrl?.isEmpty == false ? htmlUrl : url) ?? "",
                compat: compat
            )
        }
        return nil
    }
}

struct GitHubLatestReleasePayload: Decodable, Sendable {
    var tag_name: String?
    var html_url: String?
    var body: String?

    func toReleaseInfo() -> UpdateReleaseInfo? {
        let rawTag = (tag_name ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard !rawTag.isEmpty else { return nil }
        let version = rawTag.hasPrefix("v") || rawTag.hasPrefix("V") ? String(rawTag.dropFirst()) : rawTag
        return UpdateReleaseInfo(
            version: version,
            tag: rawTag,
            notes: (body ?? "").trimmingCharacters(in: .whitespacesAndNewlines),
            htmlUrl: (html_url ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        )
    }
}
