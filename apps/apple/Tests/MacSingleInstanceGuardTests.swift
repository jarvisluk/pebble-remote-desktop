#if os(macOS)
import AppKit
import Darwin
import Foundation

// Compiled directly against apps/apple/PebbleRemoteDesktop/Core/MacSingleInstanceGuard.swift:
//   swiftc -parse-as-library \
//     apps/apple/PebbleRemoteDesktop/Core/MacSingleInstanceGuard.swift \
//     apps/apple/Tests/MacSingleInstanceGuardTests.swift \
//     -o /tmp/mac_single_instance_tests && /tmp/mac_single_instance_tests

@main
enum MacSingleInstanceGuardTests {
    private static var passed = 0
    private static var failed = 0

    private static func expectEqual<T: Equatable>(
        _ actual: T,
        _ expected: T,
        _ label: String,
        file: StaticString = #file,
        line: UInt = #line
    ) {
        if actual == expected {
            passed += 1
        } else {
            failed += 1
            fputs("FAIL [\(label)] (\(file):\(line))\n  expected: \(expected)\n  actual:   \(actual)\n", stderr)
        }
    }

    private static func expectTrue(
        _ condition: Bool,
        _ label: String,
        file: StaticString = #file,
        line: UInt = #line
    ) {
        if condition {
            passed += 1
        } else {
            failed += 1
            fputs("FAIL [\(label)] (\(file):\(line))\n", stderr)
        }
    }

    static func main() {
        let tempDir = FileManager.default.temporaryDirectory
            .appendingPathComponent("pebble-single-instance-tests-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: tempDir) }
        try? FileManager.default.createDirectory(at: tempDir, withIntermediateDirectories: true)

        // 1. Bypass matrix: normal launch does NOT bypass; XCTest / UITest / showcase / opt-out DO bypass.
        expectEqual(
            MacSingleInstanceGuard.shouldBypass(arguments: ["PebbleRemoteDesktop"], environment: [:]),
            false,
            "normal launch enforces single instance"
        )
        expectEqual(
            MacSingleInstanceGuard.shouldBypass(
                arguments: ["PebbleRemoteDesktop"],
                environment: ["XCTestConfigurationFilePath": "/tmp/Test.xctestconfiguration"]
            ),
            true,
            "XCTestConfigurationFilePath bypasses single instance"
        )
        expectEqual(
            MacSingleInstanceGuard.shouldBypass(
                arguments: ["PebbleRemoteDesktop"],
                environment: ["XCTestSessionIdentifier": "session-123"]
            ),
            true,
            "XCTestSessionIdentifier bypasses single instance"
        )
        expectEqual(
            MacSingleInstanceGuard.shouldBypass(
                arguments: ["PebbleRemoteDesktop"],
                environment: ["PEBBLE_ALLOW_MULTI_INSTANCE": "1"]
            ),
            true,
            "PEBBLE_ALLOW_MULTI_INSTANCE=1 bypasses single instance"
        )
        expectEqual(
            MacSingleInstanceGuard.shouldBypass(
                arguments: ["PebbleRemoteDesktop", "-UITestInjectQR", "pebble://pair"],
                environment: [:]
            ),
            true,
            "-UITestInjectQR bypasses single instance"
        )
        expectEqual(
            MacSingleInstanceGuard.shouldBypass(
                arguments: ["PebbleRemoteDesktop", "-UITestInjectQR=pebble://pair"],
                environment: [:]
            ),
            true,
            "-UITestInjectQR= bypasses single instance"
        )
        expectEqual(
            MacSingleInstanceGuard.shouldBypass(
                arguments: ["PebbleRemoteDesktop", "--showcase=computers"],
                environment: [:]
            ),
            true,
            "--showcase= bypasses single instance"
        )
        expectEqual(
            MacSingleInstanceGuard.shouldBypass(
                arguments: ["PebbleRemoteDesktop", "--allow-multi-instance"],
                environment: [:]
            ),
            true,
            "--allow-multi-instance bypasses single instance"
        )

        // 2. Primary lock acquisition sets O_CLOEXEC, writes PID, is idempotent, and blocks second instance.
        let lockURL = tempDir.appendingPathComponent("app.instance.lock")
        let notifObj = "com.jarvislu.pebble-remote-desktop.test.\(UUID().uuidString)"
        let primaryPID: pid_t = 42001
        let secondaryPID: pid_t = 42002

        let primary = MacSingleInstanceGuard(
            lockFileURL: lockURL,
            bundleIdentifiers: ["com.jarvislu.pebble-remote-desktop.test"],
            notificationObject: notifObj,
            currentPID: primaryPID,
            findOtherRunningPID: { _, _ in nil },
            activateExistingApp: { _, _, _ in },
            postRevealNotification: { _, _ in }
        )
        let firstOutcome = primary.acquireOrFindExisting(arguments: ["App"], environment: [:])
        expectEqual(firstOutcome, .acquired, "primary acquires exclusive flock")
        expectEqual(
            primary.acquireOrFindExisting(arguments: ["App"], environment: [:]),
            .acquired,
            "repeated acquire on same primary guard is idempotent"
        )

        let fd = primary.currentLockFileDescriptor
        expectTrue(fd >= 0, "primary holds open lock fd")
        if fd >= 0 {
            let flags = Darwin.fcntl(fd, F_GETFD)
            expectTrue((flags & FD_CLOEXEC) != 0, "lock fd has FD_CLOEXEC so sidecar never inherits lock")
        }

        // 3. Secondary instance hits flock contention, detects primary PID, notifies, and requests silent exit(0).
        var notifiedObject: String?
        var notifiedSenderPID: pid_t?
        var activatedPID: pid_t?
        var exitCode: Int32?

        let secondary = MacSingleInstanceGuard(
            lockFileURL: lockURL,
            bundleIdentifiers: ["com.jarvislu.pebble-remote-desktop.test"],
            notificationObject: notifObj,
            currentPID: secondaryPID,
            findOtherRunningPID: { _, _ in nil },
            activateExistingApp: { existingPID, _, _ in
                activatedPID = existingPID
            },
            postRevealNotification: { obj, sender in
                notifiedObject = obj
                notifiedSenderPID = sender
            }
        )
        secondary.enforceSingleInstanceOrExit(
            arguments: ["App"],
            environment: [:],
            exitProcess: { code in exitCode = code }
        )
        expectEqual(exitCode, 0, "secondary instance exits cleanly with status 0")
        expectEqual(activatedPID, primaryPID, "secondary activates existing primary PID read from lock file")
        expectEqual(notifiedObject, notifObj, "secondary posts distributed reveal notification")
        expectEqual(notifiedSenderPID, secondaryPID, "reveal notification carries secondary sender PID")

        // 4. Bypassed secondary launch (UITest) does NOT exit or notify even while primary holds lock.
        var uiTestExited = false
        secondary.enforceSingleInstanceOrExit(
            arguments: ["App", "-UITestInjectQR=pebble://pair"],
            environment: [:],
            exitProcess: { _ in uiTestExited = true }
        )
        expectEqual(uiTestExited, false, "UITest launch bypasses single-instance exit while primary holds lock")

        // 5. After primary releases lock, another instance can cleanly acquire ownership.
        primary.release()
        let nextOwner = MacSingleInstanceGuard(
            lockFileURL: lockURL,
            bundleIdentifiers: ["com.jarvislu.pebble-remote-desktop.test"],
            notificationObject: notifObj,
            currentPID: 42003,
            findOtherRunningPID: { _, _ in nil },
            activateExistingApp: { _, _, _ in },
            postRevealNotification: { _, _ in }
        )
        expectEqual(
            nextOwner.acquireOrFindExisting(arguments: ["App"], environment: [:]),
            .acquired,
            "new instance acquires lock cleanly after primary release"
        )
        nextOwner.release()

        // 6. NSRunningApplication fallback catches an already-running pre-fix instance without flock.
        let legacyLockURL = tempDir.appendingPathComponent("legacy.instance.lock")
        let legacyRunningPID: pid_t = 55123
        let guardWithLegacyPeer = MacSingleInstanceGuard(
            lockFileURL: legacyLockURL,
            bundleIdentifiers: ["com.jarvislu.pebble-remote-desktop"],
            notificationObject: notifObj,
            currentPID: 55124,
            findOtherRunningPID: { _, _ in legacyRunningPID },
            activateExistingApp: { _, _, _ in },
            postRevealNotification: { _, _ in }
        )
        expectEqual(
            guardWithLegacyPeer.acquireOrFindExisting(arguments: ["App"], environment: [:]),
            .alreadyRunning(existingPID: legacyRunningPID),
            "NSRunningApplication fallback detects already-running instance without flock"
        )
        expectEqual(guardWithLegacyPeer.currentLockFileDescriptor, -1, "failed fallback releases temporary lock fd")

        // 7. Real DistributedNotificationCenter observer ignores self-sender and triggers on peer sender.
        var revealCount = 0
        let receiver = MacSingleInstanceGuard(
            lockFileURL: tempDir.appendingPathComponent("dist.instance.lock"),
            bundleIdentifiers: [],
            notificationObject: notifObj,
            currentPID: 61001,
            findOtherRunningPID: { _, _ in nil }
        )
        receiver.installRevealObserver {
            revealCount += 1
        }
        // Self-notification should be ignored.
        DistributedNotificationCenter.default().postNotificationName(
            .pebbleRevealExistingInstance,
            object: notifObj,
            userInfo: ["senderPID": NSNumber(value: Int32(61001))],
            deliverImmediately: true
        )
        RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.15))
        expectEqual(revealCount, 0, "reveal observer ignores self-originated notification")

        // Peer notification should trigger reveal handler.
        DistributedNotificationCenter.default().postNotificationName(
            .pebbleRevealExistingInstance,
            object: notifObj,
            userInfo: ["senderPID": NSNumber(value: Int32(61002))],
            deliverImmediately: true
        )
        let deadline = Date(timeIntervalSinceNow: 1.5)
        while revealCount == 0 && Date() < deadline {
            RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.02))
        }
        expectEqual(revealCount, 1, "reveal observer triggers once on peer notification")
        receiver.release()

        if failed > 0 {
            fputs("MacSingleInstanceGuardTests: \(passed) passed, \(failed) failed\n", stderr)
            exit(1)
        }
        print("PASS: MacSingleInstanceGuardTests (\(passed) passed, 0 failed)")
    }
}
#endif
