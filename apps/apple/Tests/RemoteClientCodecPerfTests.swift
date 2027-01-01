import Foundation

private struct CodecBenchPayload: Codable, Equatable {
    struct Entry: Codable, Equatable {
        var id: String
        var name: String
        var online: Bool
        var latencyMs: Int
    }
    var version: String
    var hostName: String
    var peers: [Entry]
}

private enum LockedJSONCodec {
    private static let decoderLock = NSLock()
    private static let encoderLock = NSLock()
    private static let decoder = JSONDecoder()
    private static let encoder = JSONEncoder()

    static func decode<T: Decodable>(_ type: T.Type, from data: Data) throws -> T {
        decoderLock.lock()
        defer { decoderLock.unlock() }
        return try decoder.decode(type, from: data)
    }

    static func encode<T: Encodable>(_ value: T) throws -> Data {
        encoderLock.lock()
        defer { encoderLock.unlock() }
        return try encoder.encode(value)
    }
}

@main
struct RemoteClientCodecPerfTests {
    static func main() {
        var failures = 0
        func check(_ cond: @autoclosure () -> Bool, _ label: String) {
            if !cond() {
                failures += 1
                fputs("FAIL: \(label)\n", stderr)
            }
        }

        // 1. Concurrent decode stress test on ClientUpdatePolicy.parseAppStoreLookup (locked shared JSONDecoder).
        let lookupJSON = Data(#"""
        {
          "resultCount": 1,
          "results": [
            {
              "bundleId": "com.jarvislu.pebble-remote-desktop",
              "version": "1.2.3",
              "trackViewUrl": "https://apps.apple.com/app/id1234567890",
              "releaseNotes": "Performance improvements and bug fixes."
            }
          ]
        }
        """#.utf8)

        let group = DispatchGroup()
        let workers = 8
        let perWorker = 250
        let mismatchCountLock = NSLock()
        var mismatchCount = 0

        for _ in 0..<workers {
            group.enter()
            DispatchQueue.global(qos: .userInitiated).async {
                defer { group.leave() }
                for _ in 0..<perWorker {
                    guard let snap = ClientUpdatePolicy.parseAppStoreLookup(data: lookupJSON),
                          snap.version == "1.2.3",
                          snap.trackViewUrl == "https://apps.apple.com/app/id1234567890" else {
                        mismatchCountLock.lock()
                        mismatchCount += 1
                        mismatchCountLock.unlock()
                        continue
                    }
                }
            }
        }
        group.wait()
        check(mismatchCount == 0, "concurrent ClientUpdatePolicy.parseAppStoreLookup (\(workers)x\(perWorker)) had \(mismatchCount) mismatches")

        // 2. Concurrent round-trip stress test on LockedJSONCodec.
        let sample = CodecBenchPayload(
            version: "2.4.1",
            hostName: "macbook-pro.local",
            peers: (0..<12).map {
                CodecBenchPayload.Entry(
                    id: "peer-\($0)",
                    name: "Node \($0)",
                    online: $0.isMultiple(of: 2),
                    latencyMs: 5 + $0 * 3
                )
            }
        )
        let sampleData = try! LockedJSONCodec.encode(sample)
        var codecMismatches = 0
        for _ in 0..<workers {
            group.enter()
            DispatchQueue.global(qos: .userInitiated).async {
                defer { group.leave() }
                for _ in 0..<perWorker {
                    do {
                        let encoded = try LockedJSONCodec.encode(sample)
                        let decoded = try LockedJSONCodec.decode(CodecBenchPayload.self, from: encoded)
                        if decoded != sample {
                            mismatchCountLock.lock()
                            codecMismatches += 1
                            mismatchCountLock.unlock()
                        }
                    } catch {
                        mismatchCountLock.lock()
                        codecMismatches += 1
                        mismatchCountLock.unlock()
                    }
                }
            }
        }
        group.wait()
        check(codecMismatches == 0, "concurrent LockedJSONCodec round-trip had \(codecMismatches) mismatches")

        // 3. Benchmark: per-call JSONDecoder() vs reused locked JSONDecoder.
        let iterations = 5_000
        let t0 = CFAbsoluteTimeGetCurrent()
        for _ in 0..<iterations {
            _ = try! JSONDecoder().decode(CodecBenchPayload.self, from: sampleData)
        }
        let allocDecodeMs = (CFAbsoluteTimeGetCurrent() - t0) * 1000.0

        let t1 = CFAbsoluteTimeGetCurrent()
        for _ in 0..<iterations {
            _ = try! LockedJSONCodec.decode(CodecBenchPayload.self, from: sampleData)
        }
        let reusedDecodeMs = (CFAbsoluteTimeGetCurrent() - t1) * 1000.0

        let t2 = CFAbsoluteTimeGetCurrent()
        for _ in 0..<iterations {
            _ = try! JSONEncoder().encode(sample)
        }
        let allocEncodeMs = (CFAbsoluteTimeGetCurrent() - t2) * 1000.0

        let t3 = CFAbsoluteTimeGetCurrent()
        for _ in 0..<iterations {
            _ = try! LockedJSONCodec.encode(sample)
        }
        let reusedEncodeMs = (CFAbsoluteTimeGetCurrent() - t3) * 1000.0

        let decodeSpeedup = allocDecodeMs / max(reusedDecodeMs, 0.001)
        let encodeSpeedup = allocEncodeMs / max(reusedEncodeMs, 0.001)
        print(String(
            format: "BENCH decode (%d iters): alloc=%.2fms reused_locked=%.2fms speedup=%.2fx",
            iterations, allocDecodeMs, reusedDecodeMs, decodeSpeedup
        ))
        print(String(
            format: "BENCH encode (%d iters): alloc=%.2fms reused_locked=%.2fms speedup=%.2fx",
            iterations, allocEncodeMs, reusedEncodeMs, encodeSpeedup
        ))

        if failures > 0 {
            fputs("FAILED: RemoteClientCodecPerfTests (\(failures) failures)\n", stderr)
            exit(1)
        }
        print("PASS: RemoteClientCodecPerfTests (all checks passed)")
    }
}
