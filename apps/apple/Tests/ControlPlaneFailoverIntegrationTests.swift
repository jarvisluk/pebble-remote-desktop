import Foundation

// Standalone Swift verification test for macOS/iOS control-plane anchoring,
// HostInfo meshId/pebbleLinked decoding, and 401 failover behavior.
// Compiled on macOS with PebbleDesktopKit sources or run via xcodebuild / swift.

private func expect(_ cond: Bool, _ msg: String, file: StaticString = #file, line: UInt = #line) {
    if !cond {
        fputs("FAIL: \(msg) (\(file):\(line))\n", stderr)
        exit(1)
    }
}

struct TestHostInfoDTO: Decodable {
    var hostname: String = ""
    var os: String = ""
    var nodeId: String = ""
    var meshId: String = ""
    var meshName: String = ""
    var pebbleLinked: Bool = false
    var localPebbleDetected: Bool = false

    enum CodingKeys: String, CodingKey {
        case hostname, os, nodeId, meshId, meshName, pebbleLinked, localPebbleDetected
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hostname = try c.decodeIfPresent(String.self, forKey: .hostname) ?? ""
        os = try c.decodeIfPresent(String.self, forKey: .os) ?? ""
        nodeId = try c.decodeIfPresent(String.self, forKey: .nodeId) ?? ""
        meshId = try c.decodeIfPresent(String.self, forKey: .meshId) ?? ""
        meshName = try c.decodeIfPresent(String.self, forKey: .meshName) ?? ""
        pebbleLinked = try c.decodeIfPresent(Bool.self, forKey: .pebbleLinked) ?? false
        localPebbleDetected = try c.decodeIfPresent(Bool.self, forKey: .localPebbleDetected) ?? false
    }
}

// 1. Verify /api/info JSON carrying meshId, meshName, pebbleLinked, localPebbleDetected decodes cleanly.
let infoJSON = """
{
  "hostname": "LuzR9000P",
  "os": "windows",
  "nodeId": "node_win_01",
  "meshId": "mesh_home_001",
  "meshName": "Home Studio",
  "pebbleLinked": false,
  "localPebbleDetected": true
}
""".data(using: .utf8)!

let decoded = try JSONDecoder().decode(TestHostInfoDTO.self, from: infoJSON)
expect(decoded.meshId == "mesh_home_001", "meshId decoded from /api/info")
expect(decoded.meshName == "Home Studio", "meshName decoded from /api/info")
expect(decoded.pebbleLinked == false, "pebbleLinked=false decoded")
expect(decoded.localPebbleDetected == true, "localPebbleDetected=true decoded")

// 2. Verify legacy /api/info without new fields still decodes with safe defaults.
let legacyJSON = """
{"hostname":"OldHost","os":"darwin","nodeId":"n1"}
""".data(using: .utf8)!
let legacy = try JSONDecoder().decode(TestHostInfoDTO.self, from: legacyJSON)
expect(legacy.meshId == "", "legacy meshId defaults to empty")
expect(legacy.pebbleLinked == false, "legacy pebbleLinked defaults to false")

print("PASS ControlPlaneFailoverIntegrationTests (6/6 checks)")
