import Foundation
import Observation
import PebbleDesktopKit

typealias LocalSelfHostFilter = PebbleDesktopKit.LocalNetworkIdentity
typealias PebbleHostNameCleaner = PebbleDesktopKit.PebbleHostNameCleaner
typealias FastLANDiscoveredPeer = PebbleDesktopKit.LANDiscoveredPeer

/// Thin adapter over `PebbleDesktopKit.LANDiscoveryBrowser` preserving
/// Pebble Remote Desktop's default remote-desktop service types, `UserDefaults`
/// cache key, TXT filter (`service=pebble-remote-desktop`), and call signatures.
@MainActor
@Observable
final class FastLANDiscoveryBrowser {
    @ObservationIgnored nonisolated static let cacheDefaultsKey = "pebble.remoteDesktop.cachedLANPeers.v1"
    @ObservationIgnored nonisolated static let defaultServiceTypes = LANDiscoveryBrowser.defaultRemoteDesktopServiceTypes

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
            remoteDesktopOnly: true,
            requiredServiceTXT: "pebble-remote-desktop"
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
        LANDiscoveryBrowser.deduplicate(input, remoteDesktopOnly: true)
    }
}
