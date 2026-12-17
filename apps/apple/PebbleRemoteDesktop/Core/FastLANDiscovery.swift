import Darwin
import Foundation
import Network
import Observation

enum LocalSelfHostFilter {
    static func localInterfaceIPs() -> Set<String> {
        var ips: Set<String> = ["127.0.0.1", "::1", "localhost"]
        var ifaddrPtr: UnsafeMutablePointer<ifaddrs>?
        guard getifaddrs(&ifaddrPtr) == 0, let firstAddr = ifaddrPtr else {
            return ips
        }
        defer { freeifaddrs(ifaddrPtr) }

        var ptr: UnsafeMutablePointer<ifaddrs>? = firstAddr
        while let current = ptr {
            defer { ptr = current.pointee.ifa_next }
            guard let sa = current.pointee.ifa_addr else { continue }
            let family = Int32(sa.pointee.sa_family)
            if family == AF_INET {
                var sin = sa.withMemoryRebound(to: sockaddr_in.self, capacity: 1) { $0.pointee }
                var buf = [CChar](repeating: 0, count: Int(INET_ADDRSTRLEN))
                if inet_ntop(AF_INET, &sin.sin_addr, &buf, socklen_t(INET_ADDRSTRLEN)) != nil {
                    let ip = String(cString: buf)
                    if ip != "0.0.0.0" { ips.insert(ip) }
                }
            } else if family == AF_INET6 {
                var sin6 = sa.withMemoryRebound(to: sockaddr_in6.self, capacity: 1) { $0.pointee }
                var buf = [CChar](repeating: 0, count: Int(INET6_ADDRSTRLEN))
                if inet_ntop(AF_INET6, &sin6.sin6_addr, &buf, socklen_t(INET6_ADDRSTRLEN)) != nil {
                    let ip = String(cString: buf).lowercased()
                    if ip != "::" { ips.insert(ip) }
                }
            }
        }
        return ips
    }

    static func localHostNames() -> Set<String> {
        var names: Set<String> = ["localhost"]
        let raw = ProcessInfo.processInfo.hostName
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .trimmingCharacters(in: CharacterSet(charactersIn: "."))
            .lowercased()
        if !raw.isEmpty {
            names.insert(raw)
            if raw.hasSuffix(".local") {
                let base = String(raw.dropLast(6))
                if !base.isEmpty { names.insert(base) }
            } else {
                names.insert("\(raw).local")
            }
        }
        return names
    }

    static func normalizedHost(_ raw: String) -> String {
        var value = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !value.isEmpty else { return "" }
        if value.contains("://"), let url = URL(string: value), let host = url.host {
            value = host
        } else if value.hasPrefix("[") {
            if let close = value.firstIndex(of: "]") {
                value = String(value[value.index(after: value.startIndex)..<close])
            }
        } else if value.filter({ $0 == ":" }).count == 1, let colon = value.firstIndex(of: ":") {
            value = String(value[..<colon])
        }
        if let pct = value.firstIndex(of: "%") {
            value = String(value[..<pct])
        }
        return value
            .trimmingCharacters(in: CharacterSet(charactersIn: "."))
            .lowercased()
    }

    static func isLocalHost(
        _ rawHost: String,
        localIPs: Set<String> = localInterfaceIPs(),
        localHosts: Set<String> = localHostNames()
    ) -> Bool {
        let host = normalizedHost(rawHost)
        guard !host.isEmpty else { return false }
        if localIPs.contains(host) || localHosts.contains(host) {
            return true
        }
        if host.hasPrefix("127.") || host == "::1" || host == "localhost" || host.hasSuffix(".localhost") {
            return true
        }
        return false
    }

    static func isLocalPeer(
        _ peer: FastLANDiscoveredPeer,
        localIPs: Set<String> = localInterfaceIPs(),
        localHosts: Set<String> = localHostNames()
    ) -> Bool {
        if isLocalHost(peer.host, localIPs: localIPs, localHosts: localHosts) {
            return true
        }
        if isLocalHost(peer.urlString, localIPs: localIPs, localHosts: localHosts) {
            return true
        }
        return false
    }
}

// MARK: - Clean Hostname Normalization

enum PebbleHostNameCleaner {
    /// Returns a clean, human-readable computer hostname:
    /// - Strips leading `host:` prefix
    /// - Strips trailing `.local.` / `.local`
    /// - Strips trailing Bonjour conflict suffixes like ` (2)`, ` (3)`
    /// - Strips trailing peer-ID / hex-hash suffixes like `-a0c1-5d43350874` or `-a0c1`
    ///   while preserving normal names like `Mac-Mini`, `Mac Studio`, or `workstation-7`.
    static func clean(_ raw: String) -> String {
        var value = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !value.isEmpty else { return "" }

        if value.lowercased().hasPrefix("host:") {
            value = String(value.dropFirst(5)).trimmingCharacters(in: .whitespacesAndNewlines)
        }

        while true {
            let prev = value
            while value.hasSuffix(".") {
                value.removeLast()
                value = value.trimmingCharacters(in: .whitespacesAndNewlines)
            }
            if value.lowercased().hasSuffix(".local") {
                value = String(value.dropLast(6)).trimmingCharacters(in: .whitespacesAndNewlines)
            }
            value = stripBonjourConflictSuffix(value)
            if value == prev { break }
        }

        // Repeatedly strip trailing peer-ID hex segments (e.g. "predator-a0c1-5d43350874" -> "predator").
        var strippedAnyHexTail = false
        while let hyphenIdx = value.lastIndex(of: "-") {
            let prefix = String(value[..<hyphenIdx])
            let suffix = String(value[value.index(after: hyphenIdx)...])
            guard !prefix.isEmpty else { break }
            if isPeerIDHexSegment(suffix, alreadyStrippedTail: strippedAnyHexTail) {
                value = prefix
                strippedAnyHexTail = true
            } else {
                break
            }
        }

        value = stripBonjourConflictSuffix(value)
        return value.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// Strips trailing Bonjour conflict suffixes like `" (2)"` or `" (12)"` while preserving
    /// normal names like `"Mac Studio"` or `"workstation-7"`.
    static func stripBonjourConflictSuffix(_ raw: String) -> String {
        var s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        while s.hasSuffix(")"), let openIdx = s.lastIndex(of: "("), openIdx > s.startIndex {
            let inside = s[s.index(after: openIdx)..<s.index(before: s.endIndex)]
            guard !inside.isEmpty, inside.unicodeScalars.allSatisfy({ $0.value >= 48 && $0.value <= 57 }) else {
                break
            }
            let beforeOpen = s[..<openIdx]
            guard let lastBefore = beforeOpen.last, lastBefore.isWhitespace else {
                break
            }
            let prefix = beforeOpen.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !prefix.isEmpty else { break }
            s = prefix
        }
        return s
    }

    static func isIPAddress(_ value: String) -> Bool {
        let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return false }
        var ipv4 = in_addr()
        if inet_pton(AF_INET, trimmed, &ipv4) == 1 { return true }
        var ipv6 = in6_addr()
        if inet_pton(AF_INET6, trimmed, &ipv6) == 1 { return true }
        return false
    }

    private static func isPeerIDHexSegment(_ segment: String, alreadyStrippedTail: Bool) -> Bool {
        guard segment.count >= 4 else { return false }
        var hasDigit = false
        for ch in segment.unicodeScalars {
            let isDigit = (ch.value >= 48 && ch.value <= 57) // 0-9
            let isLowerHex = (ch.value >= 97 && ch.value <= 102) // a-f
            let isUpperHex = (ch.value >= 65 && ch.value <= 70) // A-F
            if isDigit {
                hasDigit = true
            } else if !isLowerHex && !isUpperHex {
                return false
            }
        }
        // 6+ hex chars (e.g. 5d43350874, deadbeef) or 4+ hex chars containing a digit (e.g. a0c1)
        // or a 4-char hex segment immediately preceding an already-stripped hex tail.
        return segment.count >= 6 || hasDigit || alreadyStrippedTail
    }
}

// MARK: - Discovered LAN Peer Model

struct FastLANDiscoveredPeer: Identifiable, Hashable, Codable, Sendable {
    let id: String
    let rawServiceName: String
    let displayName: String
    let host: String
    let port: Int
    let serviceType: String
    let meshId: String?
    let peerId: String?
    let urlString: String
    var alternateURLs: [String]
    var lastSeenAt: Date

    /// Returns true only for dedicated remote-desktop mDNS services (`_pebble-remote._tcp`
    /// and legacy `_pebble-desktop._tcp`), excluding `_pebble._tcp` bot-hub nodes.
    var isRemoteDesktopService: Bool {
        let t = serviceType.lowercased()
        return t.contains("_pebble-remote.") || t.contains("_pebble-desktop.")
    }

    /// Priority rank for deduplication: canonical `_pebble-remote._tcp` beats legacy `_pebble-desktop._tcp`.
    var servicePriority: Int {
        let t = serviceType.lowercased()
        if t.contains("_pebble-remote.") { return 3 }
        if t.contains("_pebble-desktop.") { return 2 }
        return 0
    }
}

// MARK: - Instant Parallel LAN Discovery Browser

/// High-speed Bonjour / mDNS LAN discovery:
/// - 0ms instant display from UserDefaults cache on launch, refreshed live in background
/// - Parallel `NWBrowser` across `_pebble-remote._tcp` and legacy `_pebble-desktop._tcp`
///   (never mixing in `_pebble._tcp` bot-hub nodes)
/// - Immediate TXT record parsing from `NWBrowser.Result.metadata` (no blocking HTTP probes)
/// - Parallel fast `NetService` resolution with 1.8s timeout
/// - Clean hostname extraction (stripping Bonjour `(2)` suffixes) & smart deduplication
@MainActor
@Observable
final class FastLANDiscoveryBrowser: NSObject {
    var peers: [FastLANDiscoveredPeer] = []
    var isScanning: Bool = false

    @ObservationIgnored nonisolated static let cacheDefaultsKey = "pebble.remoteDesktop.cachedLANPeers.v1"
    @ObservationIgnored nonisolated static let defaultServiceTypes = [
        "_pebble-remote._tcp",
        "_pebble-desktop._tcp",
    ]

    @ObservationIgnored let serviceTypes: [String]
    @ObservationIgnored private let userDefaults: UserDefaults
    @ObservationIgnored private let cacheSettleDuration: Duration
    @ObservationIgnored private var browsers: [String: NWBrowser] = [:]
    @ObservationIgnored private var resolvers: [String: NetService] = [:]
    @ObservationIgnored private var serviceTypeByKey: [String: String] = [:]
    @ObservationIgnored private var txtHintsByKey: [String: [String: String]] = [:]
    @ObservationIgnored private var livePeersByKey: [String: FastLANDiscoveredPeer] = [:]
    @ObservationIgnored private var cachedPeers: [FastLANDiscoveredPeer] = []
    @ObservationIgnored private var cacheEvictionTask: Task<Void, Never>?
    @ObservationIgnored private let queue = DispatchQueue(
        label: "com.pebble.remotedesktop.fastlan",
        qos: .userInitiated,
        attributes: .concurrent
    )

    init(
        serviceTypes: [String] = FastLANDiscoveryBrowser.defaultServiceTypes,
        userDefaults: UserDefaults = .standard,
        cacheSettleDuration: Duration = .milliseconds(2500)
    ) {
        self.serviceTypes = serviceTypes
        self.userDefaults = userDefaults
        self.cacheSettleDuration = cacheSettleDuration
        super.init()
        loadCachedPeers()
    }

    func start(clearCache: Bool = false) {
        stopBrowsersOnly()
        livePeersByKey.removeAll()
        if clearCache {
            cachedPeers.removeAll()
            userDefaults.removeObject(forKey: Self.cacheDefaultsKey)
            peers = []
        } else {
            rebuildMergedPeers(persist: false)
        }
        isScanning = true

        // Launch all Bonjour browsers in parallel immediately.
        for serviceType in serviceTypes {
            let params = NWParameters()
            params.includePeerToPeer = true
            let browser = NWBrowser(for: .bonjour(type: serviceType, domain: "local."), using: params)
            browser.browseResultsChangedHandler = { [weak self] results, _ in
                Task { @MainActor [weak self] in
                    self?.handleResults(results, serviceType: serviceType)
                }
            }
            browser.start(queue: queue)
            browsers[serviceType] = browser
        }

        scheduleCacheEviction()
    }

    func rescan() {
        start(clearCache: true)
    }

    func stop() {
        stopBrowsersOnly()
        isScanning = false
    }

    private func scheduleCacheEviction() {
        cacheEvictionTask?.cancel()
        let delay = cacheSettleDuration
        cacheEvictionTask = Task { @MainActor [weak self] in
            try? await Task.sleep(for: delay)
            guard !Task.isCancelled, let self, self.isScanning else { return }
            self.evictStaleCachedPeers()
        }
    }

    func evictStaleCachedPeers() {
        cachedPeers.removeAll()
        rebuildMergedPeers(persist: true, allowEmptyPersist: true)
    }

    private func stopBrowsersOnly() {
        cacheEvictionTask?.cancel()
        cacheEvictionTask = nil
        for browser in browsers.values {
            browser.cancel()
        }
        browsers.removeAll()
        for service in resolvers.values {
            service.stop()
            service.delegate = nil
        }
        resolvers.removeAll()
        serviceTypeByKey.removeAll()
        txtHintsByKey.removeAll()
    }

    private func handleResults(_ results: Set<NWBrowser.Result>, serviceType: String) {
        var activeKeysForType: Set<String> = []

        for result in results {
            guard case .service(let name, let type, let domain, _) = result.endpoint else { continue }
            let key = "\(type)|\(name)|\(domain)"
            activeKeysForType.insert(key)

            let txtMap = Self.extractTXTMap(from: result.metadata)
            if !txtMap.isEmpty {
                txtHintsByKey[key] = txtMap
                // Instant 0-wait publish if TXT already carries IP/host and port!
                if let fastPeer = Self.makePeerFromTXT(
                    key: key,
                    rawName: name,
                    serviceType: serviceType,
                    txt: txtMap
                ) {
                    livePeersByKey[key] = fastPeer
                    rebuildMergedPeers(persist: true)
                }
            }

            if resolvers[key] == nil {
                let svc = NetService(domain: domain, type: type, name: name)
                svc.delegate = self
                resolvers[key] = svc
                serviceTypeByKey[key] = serviceType
                svc.resolve(withTimeout: 1.8)
            }
        }

        let staleKeys = serviceTypeByKey
            .filter { $0.value == serviceType && !activeKeysForType.contains($0.key) }
            .map(\.key)
        if !staleKeys.isEmpty {
            let staleKeySet = Set(staleKeys)
            for key in staleKeys {
                resolvers[key]?.stop()
                resolvers[key]?.delegate = nil
                resolvers.removeValue(forKey: key)
                serviceTypeByKey.removeValue(forKey: key)
                txtHintsByKey.removeValue(forKey: key)
                livePeersByKey.removeValue(forKey: key)
            }
            cachedPeers.removeAll { staleKeySet.contains($0.id) }
            let cacheSettled = cachedPeers.isEmpty
            rebuildMergedPeers(persist: cacheSettled, allowEmptyPersist: cacheSettled)
        }
    }

    private static let cacheJSONDecoder = JSONDecoder()
    private static let cacheJSONEncoder = JSONEncoder()

    private func loadCachedPeers() {
        guard let data = userDefaults.data(forKey: Self.cacheDefaultsKey),
              let decoded = try? Self.cacheJSONDecoder.decode([FastLANDiscoveredPeer].self, from: data) else {
            return
        }
        let cutoff = Date().addingTimeInterval(-7 * 24 * 3600)
        let localIPs = LocalSelfHostFilter.localInterfaceIPs()
        let localHosts = LocalSelfHostFilter.localHostNames()
        cachedPeers = decoded.filter {
            $0.lastSeenAt >= cutoff
                && !$0.host.isEmpty
                && $0.port > 0
                && $0.isRemoteDesktopService
                && !LocalSelfHostFilter.isLocalPeer($0, localIPs: localIPs, localHosts: localHosts)
        }
        rebuildMergedPeers(persist: false)
    }

    private func persistLivePeers(_ deduplicated: [FastLANDiscoveredPeer]) {
        let toSave = Array(deduplicated.prefix(12))
        if toSave.isEmpty {
            userDefaults.removeObject(forKey: Self.cacheDefaultsKey)
            return
        }
        if let data = try? Self.cacheJSONEncoder.encode(toSave) {
            userDefaults.set(data, forKey: Self.cacheDefaultsKey)
        }
    }

    private func rebuildMergedPeers(persist: Bool, allowEmptyPersist: Bool = false) {
        // Live peers take precedence; cached peers remain visible briefly for instant 0ms launch UX
        // until the settle window expires or an explicit rescan clears them. Always exclude self-hosted services.
        let localIPs = LocalSelfHostFilter.localInterfaceIPs()
        let localHosts = LocalSelfHostFilter.localHostNames()
        let filteredLive = livePeersByKey.values.filter {
            !LocalSelfHostFilter.isLocalPeer($0, localIPs: localIPs, localHosts: localHosts)
        }
        let filteredCached = cachedPeers.filter {
            !LocalSelfHostFilter.isLocalPeer($0, localIPs: localIPs, localHosts: localHosts)
        }
        let deduped = Self.deduplicate(filteredLive + filteredCached)
        peers = deduped
        if persist && (!livePeersByKey.isEmpty || allowEmptyPersist) {
            let liveDeduped = Self.deduplicate(filteredLive)
            persistLivePeers(liveDeduped)
        }
    }

    /// Deduplicates remote-desktop peers by peerId, host:port, host IP, or cleaned display name
    /// (stripping Bonjour `(2)` conflict suffixes), preferring canonical `_pebble-remote._tcp`
    /// over legacy `_pebble-desktop._tcp`, strictly excluding `_pebble._tcp` bot-hub nodes,
    /// and merging alternate endpoint URLs for fast parallel racing.
    nonisolated static func deduplicate(_ input: [FastLANDiscoveredPeer]) -> [FastLANDiscoveredPeer] {
        let normalized: [FastLANDiscoveredPeer] = input.compactMap { raw in
            guard raw.isRemoteDesktopService else { return nil }
            let cleanedName = PebbleHostNameCleaner.clean(raw.displayName)
            let finalName = cleanedName.isEmpty ? raw.displayName : cleanedName
            guard finalName != raw.displayName else { return raw }
            return FastLANDiscoveredPeer(
                id: raw.id,
                rawServiceName: raw.rawServiceName,
                displayName: finalName,
                host: raw.host,
                port: raw.port,
                serviceType: raw.serviceType,
                meshId: raw.meshId,
                peerId: raw.peerId,
                urlString: raw.urlString,
                alternateURLs: raw.alternateURLs,
                lastSeenAt: raw.lastSeenAt
            )
        }

        let sorted = normalized.sorted { lhs, rhs in
            if lhs.servicePriority != rhs.servicePriority {
                return lhs.servicePriority > rhs.servicePriority
            }
            let lhsIsIP = PebbleHostNameCleaner.isIPAddress(lhs.host)
            let rhsIsIP = PebbleHostNameCleaner.isIPAddress(rhs.host)
            if lhsIsIP != rhsIsIP {
                return lhsIsIP
            }
            if lhs.lastSeenAt != rhs.lastSeenAt {
                return lhs.lastSeenAt > rhs.lastSeenAt
            }
            return lhs.displayName.localizedCaseInsensitiveCompare(rhs.displayName) == .orderedAscending
        }

        var result: [FastLANDiscoveredPeer] = []
        var indexByPeerID: [String: Int] = [:]
        var indexByHostPort: [String: Int] = [:]
        var indexByHost: [String: Int] = [:]
        var indexByName: [String: Int] = [:]

        for peer in sorted {
            let peerIDKey = peer.peerId?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
            let hostKey = peer.host.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            let hostPortKey = (!hostKey.isEmpty && peer.port > 0) ? "\(hostKey):\(peer.port)" : ""
            let nameKey = peer.displayName.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()

            let existingIdx: Int? = {
                if !peerIDKey.isEmpty, let idx = indexByPeerID[peerIDKey] { return idx }
                if !hostPortKey.isEmpty, let idx = indexByHostPort[hostPortKey] { return idx }
                if !hostKey.isEmpty, let idx = indexByHost[hostKey] { return idx }
                if !nameKey.isEmpty, let idx = indexByName[nameKey] { return idx }
                return nil
            }()

            if let idx = existingIdx {
                // Merge alternate URLs and backfill missing identity fields so all addresses
                // discovered across _pebble-remote._tcp / _pebble-desktop._tcp / "(2)" collapse cleanly.
                let existing = result[idx]
                var alts = existing.alternateURLs
                let candidateURLs = [peer.urlString] + peer.alternateURLs
                for url in candidateURLs {
                    if !url.isEmpty && url.lowercased() != existing.urlString.lowercased()
                        && !alts.contains(where: { $0.lowercased() == url.lowercased() }) {
                        alts.append(url)
                    }
                }
                let mergedPeerID = (existing.peerId?.isEmpty == false) ? existing.peerId : peer.peerId
                let mergedMeshID = (existing.meshId?.isEmpty == false) ? existing.meshId : peer.meshId
                result[idx] = FastLANDiscoveredPeer(
                    id: existing.id,
                    rawServiceName: existing.rawServiceName,
                    displayName: existing.displayName,
                    host: existing.host,
                    port: existing.port,
                    serviceType: existing.serviceType,
                    meshId: mergedMeshID,
                    peerId: mergedPeerID,
                    urlString: existing.urlString,
                    alternateURLs: alts,
                    lastSeenAt: max(existing.lastSeenAt, peer.lastSeenAt)
                )
                if !peerIDKey.isEmpty { indexByPeerID[peerIDKey] = idx }
                if !hostPortKey.isEmpty { indexByHostPort[hostPortKey] = idx }
                if !hostKey.isEmpty { indexByHost[hostKey] = idx }
                if !nameKey.isEmpty { indexByName[nameKey] = idx }
            } else {
                let idx = result.count
                result.append(peer)
                if !peerIDKey.isEmpty { indexByPeerID[peerIDKey] = idx }
                if !hostPortKey.isEmpty { indexByHostPort[hostPortKey] = idx }
                if !hostKey.isEmpty { indexByHost[hostKey] = idx }
                if !nameKey.isEmpty { indexByName[nameKey] = idx }
            }
        }

        return result.sorted {
            $0.displayName.localizedCaseInsensitiveCompare($1.displayName) == .orderedAscending
        }
    }

    private static func isEligibleRemoteDesktopTXT(_ txt: [String: String]) -> Bool {
        if let svc = txt["service"]?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(), !svc.isEmpty {
            return svc == "pebble-remote-desktop"
        }
        return true
    }

    private static func extractTXTMap(from metadata: NWBrowser.Result.Metadata) -> [String: String] {
        guard case .bonjour(let txtRecord) = metadata else { return [:] }
        var map: [String: String] = [:]
        for key in ["name", "hostname", "host", "ip", "addr", "port", "mesh", "peer", "service"] {
            if let entry = txtRecord.getEntry(for: key) {
                switch entry {
                case .string(let val):
                    let trimmed = val.trimmingCharacters(in: .whitespacesAndNewlines)
                    if !trimmed.isEmpty { map[key] = trimmed }
                case .data(let data):
                    if let val = String(data: data, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines),
                       !val.isEmpty {
                        map[key] = val
                    }
                default:
                    break
                }
            }
        }
        return map
    }

    private static func extractTXTMap(from data: Data?) -> [String: String] {
        guard let data else { return [:] }
        let dict = NetService.dictionary(fromTXTRecord: data)
        var map: [String: String] = [:]
        for (rawKey, rawVal) in dict {
            if let str = String(data: rawVal, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines),
               !str.isEmpty {
                map[rawKey.lowercased()] = str
            }
        }
        return map
    }

    private static func resolveDisplayName(rawServiceName: String, txt: [String: String], fallbackHost: String) -> String {
        for key in ["name", "hostname", "host"] {
            if let candidate = txt[key], !candidate.isEmpty, !PebbleHostNameCleaner.isIPAddress(candidate) {
                let cleaned = PebbleHostNameCleaner.clean(candidate)
                if !cleaned.isEmpty { return cleaned }
            }
        }
        let cleanedService = PebbleHostNameCleaner.clean(rawServiceName)
        if !cleanedService.isEmpty { return cleanedService }
        let cleanedFallback = PebbleHostNameCleaner.clean(fallbackHost)
        return cleanedFallback.isEmpty ? rawServiceName : cleanedFallback
    }

    private static func makePeerFromTXT(
        key: String,
        rawName: String,
        serviceType: String,
        txt: [String: String]
    ) -> FastLANDiscoveredPeer? {
        guard isEligibleRemoteDesktopTXT(txt) else { return nil }
        let svcLower = serviceType.lowercased()
        guard svcLower.contains("_pebble-remote.") || svcLower.contains("_pebble-desktop.") else { return nil }
        let ipCandidate = txt["ip"] ?? txt["addr"] ?? ""
        guard !ipCandidate.isEmpty, PebbleHostNameCleaner.isIPAddress(ipCandidate) else { return nil }
        guard !LocalSelfHostFilter.isLocalHost(ipCandidate) else { return nil }
        guard let portStr = txt["port"], let port = Int(portStr), port > 0 else { return nil }

        let displayName = resolveDisplayName(rawServiceName: rawName, txt: txt, fallbackHost: ipCandidate)
        return FastLANDiscoveredPeer(
            id: key,
            rawServiceName: rawName,
            displayName: displayName,
            host: ipCandidate,
            port: port,
            serviceType: serviceType,
            meshId: txt["mesh"],
            peerId: txt["peer"],
            urlString: "http://\(ipCandidate):\(port)",
            alternateURLs: [],
            lastSeenAt: Date()
        )
    }

    private static func preferredIPv4(from addresses: [Data]) -> String? {
        var fallbackIPv4: String?
        for data in addresses {
            guard data.count >= MemoryLayout<sockaddr_in>.size else { continue }
            let ip: String? = data.withUnsafeBytes { raw in
                let addr = raw.bindMemory(to: sockaddr.self).baseAddress!
                guard addr.pointee.sa_family == sa_family_t(AF_INET) else { return nil }
                var inAddr = raw.bindMemory(to: sockaddr_in.self).baseAddress!.pointee.sin_addr
                var buf = [CChar](repeating: 0, count: Int(INET_ADDRSTRLEN))
                guard inet_ntop(AF_INET, &inAddr, &buf, socklen_t(INET_ADDRSTRLEN)) != nil else { return nil }
                return String(cString: buf)
            }
            guard let ip, !ip.hasPrefix("127."), !ip.hasPrefix("169.254.") else { continue }
            if ip.hasPrefix("192.168.") || ip.hasPrefix("10.") || ip.hasPrefix("172.") {
                return ip
            }
            if fallbackIPv4 == nil { fallbackIPv4 = ip }
        }
        return fallbackIPv4
    }
}

extension FastLANDiscoveryBrowser: NetServiceDelegate {
    nonisolated func netServiceDidResolveAddress(_ sender: NetService) {
        let name = sender.name
        let type = sender.type
        let domain = sender.domain
        let port = sender.port
        let hostName = sender.hostName?.trimmingCharacters(in: CharacterSet(charactersIn: "."))
        let addresses = sender.addresses ?? []
        let txtData = sender.txtRecordData()

        Task { @MainActor [weak self] in
            guard let self else { return }
            let key = "\(type)|\(name)|\(domain)"
            guard port > 0 else { return }
            let ip = Self.preferredIPv4(from: addresses) ?? hostName ?? ""
            guard !ip.isEmpty else { return }

            let localIPs = LocalSelfHostFilter.localInterfaceIPs()
            let localHosts = LocalSelfHostFilter.localHostNames()
            if LocalSelfHostFilter.isLocalHost(ip, localIPs: localIPs, localHosts: localHosts)
                || (hostName != nil && LocalSelfHostFilter.isLocalHost(hostName!, localIPs: localIPs, localHosts: localHosts)) {
                self.livePeersByKey.removeValue(forKey: key)
                self.rebuildMergedPeers(persist: false)
                return
            }

            var txt = self.txtHintsByKey[key] ?? [:]
            for (k, v) in Self.extractTXTMap(from: txtData) {
                txt[k] = v
            }

            let svcType = self.serviceTypeByKey[key] ?? type
            let svcLower = svcType.lowercased()
            guard svcLower.contains("_pebble-remote.") || svcLower.contains("_pebble-desktop.") else { return }
            guard Self.isEligibleRemoteDesktopTXT(txt) else { return }
            let displayName = Self.resolveDisplayName(
                rawServiceName: name,
                txt: txt,
                fallbackHost: hostName ?? ip
            )

            let peer = FastLANDiscoveredPeer(
                id: key,
                rawServiceName: name,
                displayName: displayName,
                host: ip,
                port: port,
                serviceType: svcType,
                meshId: txt["mesh"],
                peerId: txt["peer"],
                urlString: "http://\(ip):\(port)",
                alternateURLs: [],
                lastSeenAt: Date()
            )
            self.livePeersByKey[key] = peer
            self.rebuildMergedPeers(persist: true)
        }
    }
}
