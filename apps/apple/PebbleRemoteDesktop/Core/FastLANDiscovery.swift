import Foundation
import Observation
import PebbleDesktopKit

typealias LocalSelfHostFilter = PebbleDesktopKit.LocalNetworkIdentity
typealias PebbleHostNameCleaner = PebbleDesktopKit.PebbleHostNameCleaner
typealias FastLANDiscoveredPeer = PebbleDesktopKit.LANDiscoveredPeer

/// Thin adapter over `PebbleDesktopKit.LANDiscoveryBrowser` discovering both
/// dedicated Pebble Remote Desktop hosts (`_pebble-remote._tcp`, `_pebble-desktop._tcp`)
/// and Pebble Mesh nodes (`_pebble._tcp`) so iOS/macOS clients always discover
/// LAN Pebble networks and pair cleanly over `:7890` or `:3789`.
@MainActor
@Observable
final class FastLANDiscoveryBrowser {
    @ObservationIgnored nonisolated static let cacheDefaultsKey = "pebble.remoteDesktop.cachedLANPeers.v1"
    @ObservationIgnored nonisolated static let defaultServiceTypes = LANDiscoveryBrowser.defaultAllPebbleServiceTypes
    @ObservationIgnored nonisolated static let allowedServiceTXTs: Set<String> = [
        "pebble-remote-desktop",
        "pebble",
    ]

    @ObservationIgnored private let inner: LANDiscoveryBrowser

    var peers: [FastLANDiscoveredPeer] {
        #if DEBUG
        if AppShowcaseFixtures.isActive {
            return [
                FastLANDiscoveredPeer(
                    id: "showcase-mbp-m4-max",
                    name: "MacBook Pro M4 Max",
                    host: "mbp-m4-max.local",
                    port: 7890,
                    serviceType: "_pebble-remote._tcp.",
                    urlString: "https://mbp-m4-max.local:7890"
                ),
                FastLANDiscoveredPeer(
                    id: "showcase-mac-studio-ultra",
                    name: "Mac Studio Ultra",
                    host: "mac-studio-ultra.local",
                    port: 7890,
                    serviceType: "_pebble-remote._tcp.",
                    urlString: "https://mac-studio-ultra.local:7890"
                ),
            ]
        }
        #endif
        return inner.peers
    }
    var isScanning: Bool {
        #if DEBUG
        if AppShowcaseFixtures.isActive { return false }
        #endif
        return inner.isScanning
    }
    var serviceTypes: [String] { inner.serviceTypes }

    init(
        serviceTypes: [String] = FastLANDiscoveryBrowser.defaultServiceTypes,
        userDefaults: UserDefaults = .standard,
        cacheSettleDuration: Duration = .milliseconds(2500)
    ) {
        self.inner = LANDiscoveryBrowser(
            serviceTypes: serviceTypes,
            cacheDefaultsKey: Self.cacheDefaultsKey,
            userDefaults: userDefaults,
            cacheSettleDuration: cacheSettleDuration,
            remoteDesktopOnly: false,
            requiredServiceTXT: nil,
            allowedServiceTXTs: Self.allowedServiceTXTs
        )
    }

    func start(clearCache: Bool = false) {
        #if DEBUG
        if AppShowcaseFixtures.isActive { return }
        #endif
        inner.start(clearCache: clearCache)
    }

    func rescan() {
        #if DEBUG
        if AppShowcaseFixtures.isActive { return }
        #endif
        inner.rescan()
    }

    func stop() {
        inner.stop()
    }

    func evictStaleCachedPeers() {
        inner.evictStaleCachedPeers()
    }

    nonisolated static func cachedPeersSnapshot(
        userDefaults: UserDefaults = .standard
    ) -> [FastLANDiscoveredPeer] {
        LANDiscoveryBrowser.cachedPeersSnapshot(
            defaultsKey: Self.cacheDefaultsKey,
            userDefaults: userDefaults
        )
    }

    nonisolated static func deduplicate(_ input: [FastLANDiscoveredPeer]) -> [FastLANDiscoveredPeer] {
        LANDiscoveryBrowser.deduplicate(input, remoteDesktopOnly: false)
    }
}
