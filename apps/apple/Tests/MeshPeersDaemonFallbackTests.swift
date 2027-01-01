import Foundation

// Standalone Swift verification test for /api/mesh/peers degraded/syncError decoding
// and error-preservation behavior when pebble host-daemon (:3789) is unreachable.

private func expect(_ cond: Bool, _ msg: String, file: StaticString = #file, line: UInt = #line) {
    if !cond {
        fputs("FAIL: \(msg) (\(file):\(line))\n", stderr)
        exit(1)
    }
}

struct TestMeshPeerDTO: Decodable {
    var id: String
    var peerId: String
    var deviceName: String
    var online: Bool?
}

struct TestPeersListResponse: Decodable {
    var peers: [TestMeshPeerDTO]?
    var degraded: Bool?
    var pebbleDaemonUnreachable: Bool?
    var syncError: String?
}

private func resolveNextPeersError(
    primarySucceeded: Bool,
    primaryDegraded: Bool,
    primarySyncError: String?,
    fallbackSucceeded: Bool,
    lastErrorMessage: String?
) -> String? {
    if fallbackSucceeded || (primarySucceeded && !primaryDegraded) {
        return nil
    } else if primaryDegraded {
        return primarySyncError ?? lastErrorMessage ?? "Unable to sync mesh peers from host."
    } else if let lastErrorMessage {
        return lastErrorMessage
    } else {
        return "Unable to sync mesh peers from host."
    }
}

// 1. Degraded 200 payload with cached offline peer decodes cleanly.
let degradedJSON = """
{
  "peers": [
    {"id": "peer-remote-1", "peerId": "peer-remote-1", "deviceName": "studio-mac", "online": false}
  ],
  "degraded": true,
  "pebbleDaemonUnreachable": true,
  "syncError": "bridge: pebble host-daemon unreachable"
}
""".data(using: .utf8)!

let degradedResp = try JSONDecoder().decode(TestPeersListResponse.self, from: degradedJSON)
expect(degradedResp.degraded == true, "degraded flag decoded")
expect(degradedResp.pebbleDaemonUnreachable == true, "pebbleDaemonUnreachable flag decoded")
expect(degradedResp.syncError == "bridge: pebble host-daemon unreachable", "syncError decoded")
expect(degradedResp.peers?.count == 1 && degradedResp.peers?.first?.online == false, "cached peer marked offline")

// 2. Healthy legacy payload without degraded fields still decodes cleanly.
let healthyJSON = """
{"peers":[{"id":"p1","peerId":"p1","deviceName":"Mac","online":true}]}
""".data(using: .utf8)!
let healthyResp = try JSONDecoder().decode(TestPeersListResponse.self, from: healthyJSON)
expect(healthyResp.degraded == nil, "legacy degraded defaults to nil")
expect(healthyResp.syncError == nil, "legacy syncError defaults to nil")

// 3. Error preservation when primary is degraded and fallback fails.
expect(
    resolveNextPeersError(
        primarySucceeded: true,
        primaryDegraded: true,
        primarySyncError: degradedResp.syncError,
        fallbackSucceeded: false,
        lastErrorMessage: nil
    ) == "bridge: pebble host-daemon unreachable",
    "degraded response keeps syncError when fallback fails"
)

// 4. Error cleared when primary is healthy.
expect(
    resolveNextPeersError(
        primarySucceeded: true,
        primaryDegraded: false,
        primarySyncError: nil,
        fallbackSucceeded: false,
        lastErrorMessage: nil
    ) == nil,
    "healthy primary clears syncError"
)

// 5. Error preserved when primary returns 503 and fallback fails.
expect(
    resolveNextPeersError(
        primarySucceeded: false,
        primaryDegraded: false,
        primarySyncError: nil,
        fallbackSucceeded: false,
        lastErrorMessage: "Server error (503): pebble host-daemon unreachable"
    ) == "Server error (503): pebble host-daemon unreachable",
    "503 failure keeps error when fallback fails"
)

// 6. Error cleared when direct :3789 fallback succeeds.
expect(
    resolveNextPeersError(
        primarySucceeded: true,
        primaryDegraded: true,
        primarySyncError: degradedResp.syncError,
        fallbackSucceeded: true,
        lastErrorMessage: nil
    ) == nil,
    "fallback recovery clears syncError"
)

print("PASS MeshPeersDaemonFallbackTests (10/10 checks)")
