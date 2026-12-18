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

    var peers: [FastLANDiscoveredPeer] { inner.peers }
    var isScanning: Bool { inner.isScanning }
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
        inner.start(clearCache: clearCache)
    }

    func rescan() {
        inner.rescan()
    }

    func stop() {
        inner.stop()
    }

    func evictStaleCachedPeers() {
        inner.evictStaleCachedPeers()
    }

    nonisolated static func deduplicate(_ input: [FastLANDiscoveredPeer]) -> [FastLANDiscoveredPeer] {
        LANDiscoveryBrowser.deduplicate(input, remoteDesktopOnly: false)
    }
}
