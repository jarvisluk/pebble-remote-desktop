#if os(macOS)
import AppKit
import Darwin
import Foundation

extension Notification.Name {
    /// Cross-process distributed notification posted by a secondary macOS app launch
    /// to wake and reveal the already-running primary Pebble Desktop instance.
    static let pebbleRevealExistingInstance = Notification.Name(
        "com.jarvislu.pebble-remote-desktop.revealExistingInstance"
    )
}

/// Result of attempting to claim single-instance ownership on macOS.
enum MacSingleInstanceAcquireOutcome: Equatable {
    /// This process holds the exclusive single-instance lock and may proceed with startup.
    case acquired
    /// Single-instance enforcement was intentionally bypassed (XCTest / UITest / showcase / explicit opt-out).
    case bypassed
    /// Another instance is already running; this process should wake it and exit silently.
    case alreadyRunning(existingPID: pid_t?)
}

/// Enforces strict single-instance execution for `PebbleRemoteDesktop.app` on macOS using
/// a kernel-atomic non-blocking `flock(LOCK_EX | LOCK_NB)` (with `O_CLOEXEC` so the bundled
/// Go sidecar child process never inherits the lock descriptor) combined with
/// `NSRunningApplication` detection and `DistributedNotificationCenter` wakeup.
final class MacSingleInstanceGuard: @unchecked Sendable {
    static let shared = MacSingleInstanceGuard()

    static let canonicalNotificationObject = "com.jarvislu.pebble-remote-desktop"
    static let knownBundleIdentifiers: [String] = [
        "com.jarvislu.pebble-remote-desktop",
        "com.jarvislu.pebble-remote-desktop.macos",
    ]

    private let lock = NSLock()
    private let lockFileURL: URL
    private let bundleIdentifiers: [String]
    private let notificationObject: String
    private let currentPID: pid_t
    private let findOtherRunningPID: ([String], pid_t) -> pid_t?
    private let activateExistingApp: (pid_t?, [String], pid_t) -> Void
    private let postRevealNotification: (String, pid_t) -> Void

    private var lockFD: Int32 = -1
    private var hasAcquired = false
    private var revealObserver: NSObjectProtocol?

    init(
        lockFileURL: URL? = nil,
        bundleIdentifiers: [String]? = nil,
        notificationObject: String = MacSingleInstanceGuard.canonicalNotificationObject,
        currentPID: pid_t = ProcessInfo.processInfo.processIdentifier,
        findOtherRunningPID: (([String], pid_t) -> pid_t?)? = nil,
        activateExistingApp: ((pid_t?, [String], pid_t) -> Void)? = nil,
        postRevealNotification: ((String, pid_t) -> Void)? = nil
    ) {
        self.lockFileURL = lockFileURL ?? Self.defaultLockFileURL()
        if let bundleIdentifiers {
            self.bundleIdentifiers = bundleIdentifiers
        } else {
            var ids: [String] = []
            if let current = Bundle.main.bundleIdentifier?.trimmingCharacters(in: .whitespacesAndNewlines),
               !current.isEmpty {
                ids.append(current)
            }
            for known in Self.knownBundleIdentifiers where !ids.contains(known) {
                ids.append(known)
            }
            self.bundleIdentifiers = ids
        }
        self.notificationObject = notificationObject
        self.currentPID = currentPID
        self.findOtherRunningPID = findOtherRunningPID ?? Self.defaultFindOtherRunningPID
        self.activateExistingApp = activateExistingApp ?? Self.defaultActivateExistingApp
        self.postRevealNotification = postRevealNotification ?? Self.defaultPostRevealNotification
    }

    deinit {
        release()
    }

    /// Returns true when running under XCTest/UITest, showcase fixture rendering, or explicit multi-instance opt-out.
    static func shouldBypass(
        arguments: [String] = CommandLine.arguments,
        environment: [String: String] = ProcessInfo.processInfo.environment
    ) -> Bool {
        if let xcTestCfg = environment["XCTestConfigurationFilePath"]?.trimmingCharacters(in: .whitespacesAndNewlines),
           !xcTestCfg.isEmpty {
            return true
        }
        if let xcTestSession = environment["XCTestSessionIdentifier"]?.trimmingCharacters(in: .whitespacesAndNewlines),
           !xcTestSession.isEmpty {
            return true
        }
        if let allowMulti = environment["PEBBLE_ALLOW_MULTI_INSTANCE"]?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(),
           allowMulti == "1" || allowMulti == "true" || allowMulti == "yes" {
            return true
        }
        for arg in arguments {
            let trimmed = arg.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed == "--allow-multi-instance"
                || trimmed == "-UITest"
                || trimmed.hasPrefix("-UITest")
                || trimmed == "--uitest-inject-qr"
                || trimmed.hasPrefix("--uitest-")
                || trimmed == "--showcase"
                || trimmed.hasPrefix("--showcase=") {
                return true
            }
        }
        return false
    }

    static func defaultLockFileURL() -> URL {
        let fm = FileManager.default
        if let appSupport = fm.urls(for: .applicationSupportDirectory, in: .userDomainMask).first {
            let dir = appSupport.appendingPathComponent("PebbleRemoteDesktop", isDirectory: true)
            return dir.appendingPathComponent("app.instance.lock")
        }
        return URL(fileURLWithPath: NSTemporaryDirectory(), isDirectory: true)
            .appendingPathComponent("com.jarvislu.pebble-remote-desktop.instance.lock")
    }

    /// Attempts to claim single-instance ownership using non-blocking `flock` + `NSRunningApplication`.
    func acquireOrFindExisting(
        arguments: [String] = CommandLine.arguments,
        environment: [String: String] = ProcessInfo.processInfo.environment
    ) -> MacSingleInstanceAcquireOutcome {
        if Self.shouldBypass(arguments: arguments, environment: environment) {
            return .bypassed
        }

        lock.lock()
        defer { lock.unlock() }

        if hasAcquired && lockFD >= 0 {
            return .acquired
        }

        let parentDir = lockFileURL.deletingLastPathComponent()
        try? FileManager.default.createDirectory(
            at: parentDir,
            withIntermediateDirectories: true,
            attributes: [.posixPermissions: NSNumber(value: Int16(0o700))]
        )

        // O_CLOEXEC guarantees child processes (such as the bundled Go sidecar) never inherit the lock fd.
        let fd = Darwin.open(lockFileURL.path, O_CREAT | O_RDWR | O_CLOEXEC, S_IRUSR | S_IWUSR)
        if fd < 0 {
            if let existingPID = findOtherRunningPID(bundleIdentifiers, currentPID) {
                return .alreadyRunning(existingPID: existingPID)
            }
            return .acquired
        }

        if flock(fd, LOCK_EX | LOCK_NB) != 0 {
            let err = errno
            if err == EWOULDBLOCK || err == EAGAIN {
                let filePID = Self.readPID(from: fd, excludingPID: currentPID)
                Darwin.close(fd)
                let resolvedPID = filePID ?? findOtherRunningPID(bundleIdentifiers, currentPID)
                return .alreadyRunning(existingPID: resolvedPID)
            }
            Darwin.close(fd)
            if let existingPID = findOtherRunningPID(bundleIdentifiers, currentPID) {
                return .alreadyRunning(existingPID: existingPID)
            }
            return .acquired
        }

        // Also guard against an already-running older build that predates the flock file.
        if let existingPID = findOtherRunningPID(bundleIdentifiers, currentPID) {
            _ = flock(fd, LOCK_UN)
            Darwin.close(fd)
            return .alreadyRunning(existingPID: existingPID)
        }

        Self.writePID(currentPID, to: fd)
        lockFD = fd
        hasAcquired = true
        return .acquired
    }

    /// Enforces single-instance startup as early as possible (before window creation or sidecar startup).
    /// When another instance is already running, notifies it to reveal its main window and exits cleanly.
    func enforceSingleInstanceOrExit(
        arguments: [String] = CommandLine.arguments,
        environment: [String: String] = ProcessInfo.processInfo.environment,
        exitProcess: (Int32) -> Void = { Darwin.exit($0) }
    ) {
        switch acquireOrFindExisting(arguments: arguments, environment: environment) {
        case .acquired, .bypassed:
            return
        case .alreadyRunning(let existingPID):
            notifyExistingInstance(existingPID: existingPID)
            // Brief runloop spin ensures distnoted / WindowServer IPC is flushed prior to process exit.
            RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.05))
            exitProcess(0)
        }
    }

    /// Signals the already-running primary instance to reveal/focus its main window.
    func notifyExistingInstance(existingPID: pid_t?) {
        postRevealNotification(notificationObject, currentPID)
        activateExistingApp(existingPID, bundleIdentifiers, currentPID)
    }

    /// Registers an observer in the primary instance to reveal/focus its main window when a duplicate launch occurs.
    func installRevealObserver(handler: @escaping @MainActor () -> Void) {
        lock.lock()
        defer { lock.unlock() }

        if revealObserver != nil {
            return
        }
        let expectedPID = currentPID
        revealObserver = DistributedNotificationCenter.default().addObserver(
            forName: .pebbleRevealExistingInstance,
            object: notificationObject,
            queue: .main
        ) { note in
            if let sender = note.userInfo?["senderPID"] as? NSNumber,
               pid_t(sender.int32Value) == expectedPID {
                return
            }
            Task { @MainActor in
                handler()
            }
        }
    }

    /// Releases the exclusive file lock and unregisters the distributed reveal observer.
    func release() {
        lock.lock()
        let fd = lockFD
        let obs = revealObserver
        lockFD = -1
        hasAcquired = false
        revealObserver = nil
        lock.unlock()

        if let obs {
            DistributedNotificationCenter.default().removeObserver(obs)
        }
        if fd >= 0 {
            _ = flock(fd, LOCK_UN)
            Darwin.close(fd)
        }
    }

    /// Exposed for tests verifying `O_CLOEXEC` is set on the live lock file descriptor.
    var currentLockFileDescriptor: Int32 {
        lock.lock()
        defer { lock.unlock() }
        return lockFD
    }

    private static func readPID(from fd: Int32, excludingPID: pid_t) -> pid_t? {
        var buf = [UInt8](repeating: 0, count: 64)
        let n = Darwin.pread(fd, &buf, buf.count, 0)
        guard n > 0 else { return nil }
        let raw = String(decoding: buf.prefix(Int(n)), as: UTF8.self)
            .trimmingCharacters(in: .whitespacesAndNewlines)
        guard let parsed = Int32(raw), parsed > 0, parsed != excludingPID else {
            return nil
        }
        return pid_t(parsed)
    }

    private static func writePID(_ pid: pid_t, to fd: Int32) {
        let payload = Array("\(pid)\n".utf8)
        _ = Darwin.lseek(fd, 0, SEEK_SET)
        _ = Darwin.ftruncate(fd, 0)
        _ = payload.withUnsafeBytes { ptr in
            Darwin.write(fd, ptr.baseAddress, ptr.count)
        }
    }

    private static func defaultFindOtherRunningPID(bundleIdentifiers: [String], excludingPID: pid_t) -> pid_t? {
        for bundleID in bundleIdentifiers where !bundleID.isEmpty {
            let apps = NSRunningApplication.runningApplications(withBundleIdentifier: bundleID)
            if let other = apps.first(where: { $0.processIdentifier != excludingPID && !$0.isTerminated }) {
                return other.processIdentifier
            }
        }
        return nil
    }

    private static func defaultActivateExistingApp(
        existingPID: pid_t?,
        bundleIdentifiers: [String],
        excludingPID: pid_t
    ) {
        if let existingPID, existingPID != excludingPID,
           let app = NSRunningApplication(processIdentifier: existingPID),
           !app.isTerminated {
            _ = app.unhide()
            _ = app.activate(options: [.activateAllWindows])
            return
        }
        for bundleID in bundleIdentifiers where !bundleID.isEmpty {
            let apps = NSRunningApplication.runningApplications(withBundleIdentifier: bundleID)
            if let other = apps.first(where: { $0.processIdentifier != excludingPID && !$0.isTerminated }) {
                _ = other.unhide()
                _ = other.activate(options: [.activateAllWindows])
                return
            }
        }
    }

    private static func defaultPostRevealNotification(object: String, senderPID: pid_t) {
        DistributedNotificationCenter.default().postNotificationName(
            .pebbleRevealExistingInstance,
            object: object,
            userInfo: ["senderPID": NSNumber(value: senderPID)],
            deliverImmediately: true
        )
    }
}
#endif
