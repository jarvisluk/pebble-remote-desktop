import Foundation

// MARK: - Cross-Platform Client Distribution & Update Policy

enum PlatformClientDistribution: String, Equatable, Hashable, Sendable {
    case appStore
    case testFlight
    case sideload
    case macOSDirect
}

enum PlatformAppTransactionEnvironment: String, Equatable, Hashable, Sendable {
    case production
    case sandbox
    case xcode
    case unknown
}

struct IOSDistributionSignals: Equatable, Sendable {
    var isDebugBuild: Bool
    var isSimulator: Bool
    var hasEmbeddedMobileProvision: Bool
    var receiptLastPathComponent: String?
    var receiptFileExists: Bool
    var appTransactionEnvironment: PlatformAppTransactionEnvironment?
    var appTransactionFailed: Bool

    init(
        isDebugBuild: Bool = false,
        isSimulator: Bool = false,
        hasEmbeddedMobileProvision: Bool = false,
        receiptLastPathComponent: String? = nil,
        receiptFileExists: Bool = false,
        appTransactionEnvironment: PlatformAppTransactionEnvironment? = nil,
        appTransactionFailed: Bool = false
    ) {
        self.isDebugBuild = isDebugBuild
        self.isSimulator = isSimulator
        self.hasEmbeddedMobileProvision = hasEmbeddedMobileProvision
        self.receiptLastPathComponent = receiptLastPathComponent
        self.receiptFileExists = receiptFileExists
        self.appTransactionEnvironment = appTransactionEnvironment
        self.appTransactionFailed = appTransactionFailed
    }
}

enum ClientUpdateCheckStrategy: Equatable, Sendable {
    /// iOS App Store build: query iTunes Lookup API (`id=6848324567`) only; never GitHub/update-manifest.
    case appStoreLookup
    /// iOS TestFlight (and App Store Review sandbox) build: silent, delegated to TestFlight itself.
    case silentManagedByTestFlight
    /// iOS Xcode debug / simulator / sideload build: suppress routine update prompts, keep compatibility warnings only.
    case disabledForSideload
    /// macOS direct distribution: check static update-manifest with GitHub Releases fallback.
    case directReleaseManifest
}

struct ClientUpdateAction: Equatable, Sendable {
    let url: URL
    let buttonTitleKey: String
    let buttonFallbackTitle: String
}

struct ITunesLookupResponse: Decodable, Equatable, Sendable {
    let resultCount: Int?
    let results: [ITunesLookupResult]?
}

struct ITunesLookupResult: Decodable, Equatable, Sendable {
    let trackId: Int?
    let bundleId: String?
    let version: String?
    let trackViewUrl: String?
    let releaseNotes: String?
    let currentVersionReleaseDate: String?
}

struct AppStoreLookupSnapshot: Equatable, Sendable {
    let version: String
    let trackViewUrl: String
    let releaseNotes: String
}

struct CachedAppStoreLookup: Codable, Equatable, Sendable {
    let version: String
    let trackViewUrl: String
    let releaseNotes: String
    let fetchedAt: Date

    var snapshot: AppStoreLookupSnapshot {
        AppStoreLookupSnapshot(
            version: version,
            trackViewUrl: trackViewUrl,
            releaseNotes: releaseNotes
        )
    }
}

struct ClientUpdateEvaluation: Equatable, Sendable {
    let latestVersion: String
    let minClientVersion: String
    let hasUpdate: Bool
    let requiresUpgrade: Bool
    let notes: String
    let htmlUrl: String
    let checkedAt: Date
}

enum ClientUpdatePolicy {
    static let appStoreID = "6848324567"
    static let expectedBundleID = "com.jarvislu.pebble-remote-desktop"
    static let appStoreURL = URL(string: "https://apps.apple.com/app/id6848324567")!
    static let iTunesLookupURL = URL(string: "https://itunes.apple.com/lookup?id=6848324567")!
    static let testFlightURL = URL(string: "https://testflight.apple.com/join/j6FUgSM9")!
    static let releasesURL = URL(string: "https://github.com/jarvisluk/pebble-remote-desktop/releases/latest")!
    static let defaultLookupCacheTTL: TimeInterval = 6 * 60 * 60

    /// Classifies an iOS build into `.appStore`, `.testFlight`, or `.sideload`.
    /// Priority order prevents real-device sideload / Xcode / Ad-Hoc builds from being
    /// misclassified as `.testFlight` or `.appStore`.
    static func resolveIOSDistribution(signals: IOSDistributionSignals) -> PlatformClientDistribution {
        if signals.isDebugBuild || signals.isSimulator {
            return .sideload
        }
        // Apple strips `embedded.mobileprovision` from App Store and TestFlight builds.
        // Local Xcode Release, Ad-Hoc, Enterprise, and sideloaded IPAs retain it.
        if signals.hasEmbeddedMobileProvision {
            return .sideload
        }
        if let env = signals.appTransactionEnvironment {
            switch env {
            case .production:
                return .appStore
            case .sandbox:
                return .testFlight
            case .xcode:
                return .sideload
            case .unknown:
                break
            }
        }
        if signals.receiptLastPathComponent == "sandboxReceipt" {
            return .testFlight
        }
        if signals.appTransactionFailed && !signals.receiptFileExists {
            return .sideload
        }
        return .appStore
    }

    static func checkStrategy(for distribution: PlatformClientDistribution) -> ClientUpdateCheckStrategy {
        switch distribution {
        case .appStore:
            return .appStoreLookup
        case .testFlight:
            return .silentManagedByTestFlight
        case .sideload:
            return .disabledForSideload
        case .macOSDirect:
            return .directReleaseManifest
        }
    }

    static func supportsClientUpdateCheck(for distribution: PlatformClientDistribution) -> Bool {
        switch checkStrategy(for: distribution) {
        case .appStoreLookup, .directReleaseManifest:
            return true
        case .silentManagedByTestFlight, .disabledForSideload:
            return false
        }
    }

    /// Permanent external download link row in Settings is shown only for direct macOS builds.
    /// iOS builds never show a permanent "Update on App Store" link when up-to-date or non-App Store.
    static func shouldShowDistributionLinkRow(for distribution: PlatformClientDistribution) -> Bool {
        distribution == .macOSDirect
    }

    static func distributionLabelKey(for distribution: PlatformClientDistribution) -> String {
        switch distribution {
        case .testFlight:
            return "updateDistTestFlight"
        case .appStore:
            return "updateDistAppStore"
        case .sideload:
            return "updateDistSideload"
        case .macOSDirect:
            return "updateDistDirect"
        }
    }

    static func updateAction(
        for distribution: PlatformClientDistribution,
        infoHTMLURL: String? = nil
    ) -> ClientUpdateAction? {
        switch distribution {
        case .appStore:
            let resolvedURL: URL
            if let raw = infoHTMLURL?.trimmingCharacters(in: .whitespacesAndNewlines),
               let parsed = URL(string: raw),
               isAllowedAppStoreURL(parsed) {
                resolvedURL = parsed
            } else {
                resolvedURL = appStoreURL
            }
            return ClientUpdateAction(
                url: resolvedURL,
                buttonTitleKey: "clientUpdateAppStoreBtn",
                buttonFallbackTitle: "Update on App Store"
            )
        case .macOSDirect:
            let resolvedURL: URL
            if let raw = infoHTMLURL?.trimmingCharacters(in: .whitespacesAndNewlines),
               let parsed = URL(string: raw),
               isAllowedExternalURL(parsed) {
                resolvedURL = parsed
            } else {
                resolvedURL = releasesURL
            }
            return ClientUpdateAction(
                url: resolvedURL,
                buttonTitleKey: "clientUpdateDownloadBtn",
                buttonFallbackTitle: "Download Update"
            )
        case .testFlight, .sideload:
            return nil
        }
    }

    static func hasActionableClientUpdate(
        distribution: PlatformClientDistribution,
        hasUpdate: Bool,
        latestVersion: String
    ) -> Bool {
        switch checkStrategy(for: distribution) {
        case .appStoreLookup, .directReleaseManifest:
            return hasUpdate && !latestVersion.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        case .silentManagedByTestFlight, .disabledForSideload:
            return false
        }
    }

    static func shouldShowClientUpdateBanner(
        distribution: PlatformClientDistribution,
        hasUpdate: Bool,
        latestVersion: String,
        dismissedVersion: String
    ) -> Bool {
        guard hasActionableClientUpdate(
            distribution: distribution,
            hasUpdate: hasUpdate,
            latestVersion: latestVersion
        ) else {
            return false
        }
        let trimmed = latestVersion.trimmingCharacters(in: .whitespacesAndNewlines)
        return dismissedVersion != trimmed
    }

    static func isAllowedExternalURL(_ url: URL) -> Bool {
        guard let scheme = url.scheme?.lowercased(), scheme == "https" || scheme == "http" else {
            return false
        }
        return url.host?.isEmpty == false
    }

    static func isAllowedAppStoreURL(_ url: URL) -> Bool {
        guard url.scheme?.lowercased() == "https",
              let host = url.host?.lowercased() else {
            return false
        }
        return host == "apps.apple.com" || host == "itunes.apple.com"
    }

    private static let lookupDecoderLock = NSLock()
    private static let lookupDecoder = JSONDecoder()

    private static func decodeLookupResponse(from data: Data) -> ITunesLookupResponse? {
        lookupDecoderLock.lock()
        defer { lookupDecoderLock.unlock() }
        return try? lookupDecoder.decode(ITunesLookupResponse.self, from: data)
    }

    static func parseAppStoreLookup(
        data: Data,
        expectedBundleID: String = expectedBundleID,
        fallbackStoreURL: URL = appStoreURL
    ) -> AppStoreLookupSnapshot? {
        guard let payload = decodeLookupResponse(from: data),
              let results = payload.results,
              !results.isEmpty else {
            return nil
        }
        guard let matched = results.first(where: { item in
            let bid = (item.bundleId ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            return bid.isEmpty || bid.caseInsensitiveCompare(expectedBundleID) == .orderedSame
        }) else {
            return nil
        }
        let version = (matched.version ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard !version.isEmpty else { return nil }
        let rawURL = (matched.trackViewUrl ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let resolvedURL: String
        if let parsed = URL(string: rawURL), isAllowedAppStoreURL(parsed) {
            resolvedURL = parsed.absoluteString
        } else {
            resolvedURL = fallbackStoreURL.absoluteString
        }
        let notes = (matched.releaseNotes ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        return AppStoreLookupSnapshot(
            version: version,
            trackViewUrl: resolvedURL,
            releaseNotes: notes
        )
    }

    static func isLookupCacheFresh(
        _ cached: CachedAppStoreLookup?,
        now: Date = Date(),
        ttl: TimeInterval = defaultLookupCacheTTL
    ) -> Bool {
        guard let cached,
              !cached.version.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
            return false
        }
        let age = now.timeIntervalSince(cached.fetchedAt)
        return age >= 0 && age < ttl
    }

    static func evaluateAppStoreUpdate(
        store: AppStoreLookupSnapshot,
        currentVersion: String,
        minClientVersion: String = "",
        checkedAt: Date = Date()
    ) -> ClientUpdateEvaluation {
        let storeVer = store.version.trimmingCharacters(in: .whitespacesAndNewlines)
        let minVer = minClientVersion.trimmingCharacters(in: .whitespacesAndNewlines)
        let hasNewer = !storeVer.isEmpty && isSemVerNewer(storeVer, than: currentVersion)
        let mustUpgrade = !minVer.isEmpty && isClientBelowMinimumVersion(current: currentVersion, minimum: minVer)
        let urlString: String
        if let parsed = URL(string: store.trackViewUrl), isAllowedAppStoreURL(parsed) {
            urlString = parsed.absoluteString
        } else {
            urlString = appStoreURL.absoluteString
        }
        return ClientUpdateEvaluation(
            latestVersion: storeVer,
            minClientVersion: minVer,
            hasUpdate: hasNewer,
            requiresUpgrade: mustUpgrade,
            notes: store.releaseNotes,
            htmlUrl: urlString,
            checkedAt: checkedAt
        )
    }

    static func evaluateDirectReleaseUpdate(
        latestVersion: String,
        minClientVersion: String,
        notes: String,
        htmlUrl: String,
        currentVersion: String,
        checkedAt: Date = Date()
    ) -> ClientUpdateEvaluation {
        let latest = latestVersion.trimmingCharacters(in: .whitespacesAndNewlines)
        let minVer = minClientVersion.trimmingCharacters(in: .whitespacesAndNewlines)
        let hasNewer = !latest.isEmpty && isSemVerNewer(latest, than: currentVersion)
        let mustUpgrade = !minVer.isEmpty && isClientBelowMinimumVersion(current: currentVersion, minimum: minVer)
        let trimmedURL = htmlUrl.trimmingCharacters(in: .whitespacesAndNewlines)
        let resolvedURL = trimmedURL.isEmpty ? releasesURL.absoluteString : trimmedURL
        return ClientUpdateEvaluation(
            latestVersion: latest,
            minClientVersion: minVer,
            hasUpdate: hasNewer,
            requiresUpgrade: mustUpgrade,
            notes: notes.trimmingCharacters(in: .whitespacesAndNewlines),
            htmlUrl: resolvedURL,
            checkedAt: checkedAt
        )
    }

    static func isSemVerNewer(_ candidate: String, than current: String) -> Bool {
        func parse(_ raw: String) -> (Int, Int, Int, [String])? {
            var s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            if s.hasPrefix("v") || s.hasPrefix("V") { s.removeFirst() }
            if s.isEmpty { return nil }
            if let plus = s.firstIndex(of: "+") { s = String(s[..<plus]) }
            let core: String
            let pre: [String]
            if let dash = s.firstIndex(of: "-") {
                core = String(s[..<dash])
                let p = String(s[s.index(after: dash)...])
                if p.isEmpty { return nil }
                pre = p.split(separator: ".", omittingEmptySubsequences: false).map(String.init)
                if pre.contains(where: { $0.isEmpty }) { return nil }
            } else {
                core = s
                pre = []
            }
            let nums = core.split(separator: ".", omittingEmptySubsequences: false)
            guard nums.count == 2 || nums.count == 3,
                  let maj = Int(nums[0]),
                  let min = Int(nums[1]),
                  maj >= 0, min >= 0 else { return nil }
            let pat: Int
            if nums.count == 3 {
                guard let parsedPat = Int(nums[2]), parsedPat >= 0 else { return nil }
                pat = parsedPat
            } else {
                pat = 0
            }
            return (maj, min, pat, pre)
        }
        guard let a = parse(candidate), let b = parse(current) else { return false }
        if a.0 != b.0 { return a.0 > b.0 }
        if a.1 != b.1 { return a.1 > b.1 }
        if a.2 != b.2 { return a.2 > b.2 }
        if a.3.isEmpty && b.3.isEmpty { return false }
        if a.3.isEmpty != b.3.isEmpty { return a.3.isEmpty }
        let limit = min(a.3.count, b.3.count)
        for i in 0..<limit {
            let ai = a.3[i], bi = b.3[i]
            if ai == bi { continue }
            let an = Int(ai), bn = Int(bi)
            switch (an, bn) {
            case let (x?, y?): return x > y
            case (_?, nil): return false
            case (nil, _?): return true
            default: return ai > bi
            }
        }
        return a.3.count > b.3.count
    }

    static func isClientBelowMinimumVersion(current: String, minimum: String) -> Bool {
        let minTrim = minimum.trimmingCharacters(in: .whitespacesAndNewlines)
        let curTrim = current.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !minTrim.isEmpty, !curTrim.isEmpty else { return false }
        return isSemVerNewer(minTrim, than: curTrim)
    }
}
