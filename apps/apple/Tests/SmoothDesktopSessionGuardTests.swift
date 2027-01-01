import Foundation

// Headless Swift unit tests for SmoothDesktopSession guard helpers and lightweight diagnostics.
// Executed in CI by slicing the pure Foundation types and nonisolated static guard methods
// directly from apps/apple/PebbleRemoteDesktop/Core/SmoothDesktopSession.swift so test assertions
// always track the live production implementation with zero duplication.

private func expect(_ condition: Bool, _ label: String, file: StaticString = #file, line: UInt = #line) {
    if !condition {
        fputs("FAIL [\(label)] (\(file):\(line))\n", stderr)
        exit(1)
    }
}

private func expectEqual<T: Equatable>(_ actual: T, _ expected: T, _ label: String, file: StaticString = #file, line: UInt = #line) {
    if actual != expected {
        fputs("FAIL [\(label)]: got \(actual), want \(expected) (\(file):\(line))\n", stderr)
        exit(1)
    }
}

private enum DummyPingError: Error {
    case closed
}

private final class CallbackBox: @unchecked Sendable {
    private let lock = NSLock()
    private var handler: (@Sendable ((any Error)?) -> Void)?

    func store(_ h: @escaping @Sendable ((any Error)?) -> Void) {
        lock.lock()
        handler = h
        lock.unlock()
    }

    func fire(_ error: (any Error)? = nil) {
        lock.lock()
        let h = handler
        lock.unlock()
        h?(error)
    }
}

@main
struct SmoothDesktopSessionGuardTests {
    static func main() async {
        // 1. shouldAcceptDecoderCallback generation/epoch guard
        expect(
            SmoothDesktopSession.shouldAcceptDecoderCallback(
                expectedGeneration: 3,
                currentGeneration: 3,
                expectedStreamEpoch: 42,
                currentStreamEpoch: 42
            ),
            "accepts matching generation and epoch"
        )
        expect(
            !SmoothDesktopSession.shouldAcceptDecoderCallback(
                expectedGeneration: 2,
                currentGeneration: 3,
                expectedStreamEpoch: 42,
                currentStreamEpoch: 42
            ),
            "rejects stale generation"
        )
        expect(
            !SmoothDesktopSession.shouldAcceptDecoderCallback(
                expectedGeneration: 3,
                currentGeneration: 3,
                expectedStreamEpoch: 41,
                currentStreamEpoch: 42
            ),
            "rejects stale streamEpoch"
        )
        expect(
            !SmoothDesktopSession.shouldAcceptDecoderCallback(
                expectedGeneration: 1,
                currentGeneration: 3,
                expectedStreamEpoch: 10,
                currentStreamEpoch: 42
            ),
            "rejects mismatched generation and epoch"
        )

        // 2. awaitKeepalivePingWithDiagnostics: pong success
        let pongResult = await SmoothDesktopSession.awaitKeepalivePingWithDiagnostics(timeoutSeconds: 2.0) { completion in
            DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + 0.01) {
                completion(nil)
            }
        }
        expectEqual(pongResult.ok, true, "pong ok")
        expectEqual(pongResult.outcome, .pong, "pong outcome")
        expect(pongResult.latencyMs >= 0, "pong latencyMs non-negative")

        // 3. awaitKeepalivePingWithDiagnostics: ping error
        let errResult = await SmoothDesktopSession.awaitKeepalivePingWithDiagnostics(timeoutSeconds: 2.0) { completion in
            completion(DummyPingError.closed)
        }
        expectEqual(errResult.ok, false, "error ok")
        expectEqual(errResult.outcome, .error, "error outcome")

        // 4. awaitKeepalivePingWithDiagnostics: timeout when no pong arrives
        let timeoutStart = ProcessInfo.processInfo.systemUptime
        let timeoutResult = await SmoothDesktopSession.awaitKeepalivePingWithDiagnostics(timeoutSeconds: 0.08) { _ in
            // Intentionally never reply.
        }
        let timeoutElapsed = ProcessInfo.processInfo.systemUptime - timeoutStart
        expectEqual(timeoutResult.ok, false, "timeout ok")
        expectEqual(timeoutResult.outcome, .timeout, "timeout outcome")
        expect(timeoutElapsed < 1.0, "timeout finishes promptly")

        // 5. awaitKeepalivePingWithDiagnostics: immediate cancellation (does not leak for 10s)
        let box = CallbackBox()
        let cancelStart = ProcessInfo.processInfo.systemUptime
        let pingTask = Task {
            await SmoothDesktopSession.awaitKeepalivePingWithDiagnostics(timeoutSeconds: 10.0) { completion in
                box.store(completion)
            }
        }
        try? await Task.sleep(nanoseconds: 50_000_000)
        pingTask.cancel()
        let cancelResult = await pingTask.value
        let cancelElapsed = ProcessInfo.processInfo.systemUptime - cancelStart
        expectEqual(cancelResult.ok, false, "cancelled ok")
        expectEqual(cancelResult.outcome, .cancelled, "cancelled outcome")
        expect(cancelElapsed < 1.0, "cancelled ping resumes immediately instead of waiting 10s")
        // Late callback after cancellation must be a safe no-op (no double-resume crash).
        box.fire(nil)

        // 6. awaitKeepalivePing boolean wrapper compatibility
        let boolOk = await SmoothDesktopSession.awaitKeepalivePing(timeoutSeconds: 2.0) { completion in
            completion(nil)
        }
        expectEqual(boolOk, true, "awaitKeepalivePing wrapper returns true on pong")

        // 7. SmoothSessionDiagnosticCounters accounting
        var counters = SmoothSessionDiagnosticCounters()
        counters.recordKeepalive(pongResult)
        counters.recordKeepalive(errResult)
        counters.recordKeepalive(timeoutResult)
        counters.recordKeepalive(cancelResult)
        expectEqual(counters.keepalivePongCount, 1, "pong count")
        expectEqual(counters.keepaliveErrorCount, 1, "error count")
        expectEqual(counters.keepaliveTimeoutCount, 1, "timeout count")
        expectEqual(counters.keepaliveCancelledCount, 1, "cancelled count")
        expectEqual(counters.keepaliveLastLatencyMs, cancelResult.latencyMs, "last latency recorded")

        counters.recordStaleDecoderCallbackDrop()
        counters.recordStaleDecoderCallbackDrop()
        expectEqual(counters.staleDecoderCallbackDrops, 2, "stale decoder drop count")

        counters.recordOfflineProbeAttempt()
        counters.recordOfflineProbeAttempt()
        counters.recordOfflineProbeAttempt()
        counters.recordOfflineRecovery(elapsedMs: 10_520.5)
        expectEqual(counters.offlineReconnectProbeAttempts, 3, "offline probe attempts")
        expectEqual(counters.offlineReconnectRecoveries, 1, "offline recoveries")
        expectEqual(counters.offlineReconnectLastRecoveryMs, 10_520.5, "offline last recovery ms")

        print("PASS: SmoothDesktopSessionGuardTests (all checks passed)")
    }
}
