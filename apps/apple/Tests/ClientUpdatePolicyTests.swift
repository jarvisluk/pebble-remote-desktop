import Foundation

// Compiled directly against apps/apple/PebbleRemoteDesktop/Core/ClientUpdatePolicy.swift:
//   swiftc -parse-as-library \
//     apps/apple/PebbleRemoteDesktop/Core/ClientUpdatePolicy.swift \
//     apps/apple/Tests/ClientUpdatePolicyTests.swift \
//     -o /tmp/client_update_policy_tests && /tmp/client_update_policy_tests

@main
enum ClientUpdatePolicyTests {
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

    private static func expectNotNil<T>(
        _ value: T?,
        _ label: String,
        file: StaticString = #file,
        line: UInt = #line
    ) -> T? {
        if let value {
            passed += 1
            return value
        }
        failed += 1
        fputs("FAIL [\(label)] (\(file):\(line)): expected non-nil\n", stderr)
        return nil
    }

    private static func expectNil<T>(
        _ value: T?,
        _ label: String,
        file: StaticString = #file,
        line: UInt = #line
    ) {
        if value == nil {
            passed += 1
        } else {
            failed += 1
            fputs("FAIL [\(label)] (\(file):\(line)): expected nil, got \(String(describing: value))\n", stderr)
        }
    }

    static func main() {
        testIOSDistributionDetection()
        testChannelStrategiesAndActions()
        testITunesLookupParsingAndCache()
        testAppStoreAndDirectEvaluation()
        testSemVerAndCompatComparisons()

        if failed > 0 {
            fputs("ClientUpdatePolicyTests: \(passed) passed, \(failed) failed\n", stderr)
            exit(1)
        }
        print("PASS: ClientUpdatePolicyTests (\(passed) passed, 0 failed)")
    }

    private static func testIOSDistributionDetection() {
        // 1. DEBUG builds are always sideload regardless of receipt or AppTransaction.
        expectEqual(
            ClientUpdatePolicy.resolveIOSDistribution(
                signals: IOSDistributionSignals(
                    isDebugBuild: true,
                    isSimulator: false,
                    hasEmbeddedMobileProvision: false,
                    receiptLastPathComponent: "receipt",
                    receiptFileExists: true,
                    appTransactionEnvironment: .production
                )
            ),
            .sideload,
            "debug build always resolves to sideload"
        )

        // 2. Simulator builds (even Release) are always sideload.
        expectEqual(
            ClientUpdatePolicy.resolveIOSDistribution(
                signals: IOSDistributionSignals(
                    isDebugBuild: false,
                    isSimulator: true,
                    hasEmbeddedMobileProvision: false,
                    receiptLastPathComponent: "sandboxReceipt",
                    receiptFileExists: false,
                    appTransactionEnvironment: .sandbox
                )
            ),
            .sideload,
            "simulator build always resolves to sideload"
        )

        // 3. Real-device sideload with embedded.mobileprovision AND sandboxReceipt must NOT be misclassified as TestFlight.
        expectEqual(
            ClientUpdatePolicy.resolveIOSDistribution(
                signals: IOSDistributionSignals(
                    isDebugBuild: false,
                    isSimulator: false,
                    hasEmbeddedMobileProvision: true,
                    receiptLastPathComponent: "sandboxReceipt",
                    receiptFileExists: false,
                    appTransactionEnvironment: .sandbox
                )
            ),
            .sideload,
            "embedded.mobileprovision + sandboxReceipt resolves to sideload, not testFlight"
        )

        // 4. Real-device sideload with embedded.mobileprovision AND standard receipt must NOT be misclassified as App Store.
        expectEqual(
            ClientUpdatePolicy.resolveIOSDistribution(
                signals: IOSDistributionSignals(
                    isDebugBuild: false,
                    isSimulator: false,
                    hasEmbeddedMobileProvision: true,
                    receiptLastPathComponent: "receipt",
                    receiptFileExists: false
                )
            ),
            .sideload,
            "embedded.mobileprovision + receipt resolves to sideload, not appStore"
        )

        // 5. StoreKit AppTransaction .xcode resolves to sideload.
        expectEqual(
            ClientUpdatePolicy.resolveIOSDistribution(
                signals: IOSDistributionSignals(
                    isDebugBuild: false,
                    isSimulator: false,
                    hasEmbeddedMobileProvision: false,
                    receiptLastPathComponent: "receipt",
                    receiptFileExists: false,
                    appTransactionEnvironment: .xcode
                )
            ),
            .sideload,
            "AppTransaction.xcode resolves to sideload"
        )

        // 6. Stripped sideloaded IPA where AppTransaction throws and no receipt file exists resolves to sideload.
        expectEqual(
            ClientUpdatePolicy.resolveIOSDistribution(
                signals: IOSDistributionSignals(
                    isDebugBuild: false,
                    isSimulator: false,
                    hasEmbeddedMobileProvision: false,
                    receiptLastPathComponent: "receipt",
                    receiptFileExists: false,
                    appTransactionEnvironment: nil,
                    appTransactionFailed: true
                )
            ),
            .sideload,
            "failed AppTransaction without receipt file resolves to sideload"
        )

        // 7. TestFlight / App Store Review sandbox build resolves to testFlight.
        expectEqual(
            ClientUpdatePolicy.resolveIOSDistribution(
                signals: IOSDistributionSignals(
                    isDebugBuild: false,
                    isSimulator: false,
                    hasEmbeddedMobileProvision: false,
                    receiptLastPathComponent: "sandboxReceipt",
                    receiptFileExists: true,
                    appTransactionEnvironment: .sandbox
                )
            ),
            .testFlight,
            "AppTransaction.sandbox without embedded.mobileprovision resolves to testFlight"
        )

        // 8. Sync fallback before AppTransaction completes detects TestFlight via sandboxReceipt.
        expectEqual(
            ClientUpdatePolicy.resolveIOSDistribution(
                signals: IOSDistributionSignals(
                    isDebugBuild: false,
                    isSimulator: false,
                    hasEmbeddedMobileProvision: false,
                    receiptLastPathComponent: "sandboxReceipt",
                    receiptFileExists: true,
                    appTransactionEnvironment: nil,
                    appTransactionFailed: false
                )
            ),
            .testFlight,
            "sync fallback with sandboxReceipt resolves to testFlight"
        )

        // 9. App Store production install resolves to appStore.
        expectEqual(
            ClientUpdatePolicy.resolveIOSDistribution(
                signals: IOSDistributionSignals(
                    isDebugBuild: false,
                    isSimulator: false,
                    hasEmbeddedMobileProvision: false,
                    receiptLastPathComponent: "receipt",
                    receiptFileExists: true,
                    appTransactionEnvironment: .production
                )
            ),
            .appStore,
            "AppTransaction.production resolves to appStore"
        )

        // 10. App Store install with transient StoreKit error still resolves to appStore when receipt exists on disk.
        expectEqual(
            ClientUpdatePolicy.resolveIOSDistribution(
                signals: IOSDistributionSignals(
                    isDebugBuild: false,
                    isSimulator: false,
                    hasEmbeddedMobileProvision: false,
                    receiptLastPathComponent: "receipt",
                    receiptFileExists: true,
                    appTransactionEnvironment: nil,
                    appTransactionFailed: true
                )
            ),
            .appStore,
            "offline AppTransaction failure with on-disk production receipt keeps appStore"
        )
    }

    private static func testChannelStrategiesAndActions() {
        expectEqual(ClientUpdatePolicy.checkStrategy(for: .appStore), .appStoreLookup, "appStore uses iTunes Lookup")
        expectEqual(ClientUpdatePolicy.checkStrategy(for: .testFlight), .silentManagedByTestFlight, "testFlight is silent")
        expectEqual(ClientUpdatePolicy.checkStrategy(for: .sideload), .disabledForSideload, "sideload disables routine checks")
        expectEqual(ClientUpdatePolicy.checkStrategy(for: .macOSDirect), .directReleaseManifest, "macOS uses direct release manifest")

        expectEqual(ClientUpdatePolicy.supportsClientUpdateCheck(for: .appStore), true, "appStore supports check")
        expectEqual(ClientUpdatePolicy.supportsClientUpdateCheck(for: .macOSDirect), true, "macOS supports check")
        expectEqual(ClientUpdatePolicy.supportsClientUpdateCheck(for: .testFlight), false, "testFlight hides manual update check")
        expectEqual(ClientUpdatePolicy.supportsClientUpdateCheck(for: .sideload), false, "sideload hides manual update check")

        expectEqual(ClientUpdatePolicy.shouldShowDistributionLinkRow(for: .macOSDirect), true, "macOS keeps download link row")
        expectEqual(ClientUpdatePolicy.shouldShowDistributionLinkRow(for: .appStore), false, "appStore omits permanent link row")
        expectEqual(ClientUpdatePolicy.shouldShowDistributionLinkRow(for: .testFlight), false, "testFlight omits permanent link row")
        expectEqual(ClientUpdatePolicy.shouldShowDistributionLinkRow(for: .sideload), false, "sideload omits permanent link row")

        // TestFlight & sideload must NEVER return an App Store update action or show a routine update banner.
        expectNil(
            ClientUpdatePolicy.updateAction(for: .testFlight, infoHTMLURL: "https://apps.apple.com/app/id6848324567"),
            "testFlight has no App Store action"
        )
        expectNil(
            ClientUpdatePolicy.updateAction(for: .sideload, infoHTMLURL: "https://apps.apple.com/app/id6848324567"),
            "sideload has no App Store action"
        )
        expectEqual(
            ClientUpdatePolicy.shouldShowClientUpdateBanner(
                distribution: .testFlight,
                hasUpdate: true,
                latestVersion: "1.2.17",
                dismissedVersion: ""
            ),
            false,
            "testFlight never shows update banner"
        )
        expectEqual(
            ClientUpdatePolicy.shouldShowClientUpdateBanner(
                distribution: .sideload,
                hasUpdate: true,
                latestVersion: "1.2.17",
                dismissedVersion: ""
            ),
            false,
            "sideload never shows update banner"
        )

        // App Store action validates Apple host and falls back safely.
        let storeAction = expectNotNil(
            ClientUpdatePolicy.updateAction(
                for: .appStore,
                infoHTMLURL: "https://apps.apple.com/us/app/pebble-desktop/id6848324567?uo=4"
            ),
            "appStore returns update action"
        )
        expectEqual(
            storeAction?.url.absoluteString,
            "https://apps.apple.com/us/app/pebble-desktop/id6848324567?uo=4",
            "appStore keeps verified Apple URL"
        )
        expectEqual(storeAction?.buttonTitleKey, "clientUpdateAppStoreBtn", "appStore button key")

        let sanitizedStoreAction = expectNotNil(
            ClientUpdatePolicy.updateAction(for: .appStore, infoHTMLURL: "https://github.com/jarvisluk/pebble-remote-desktop/releases/latest"),
            "appStore sanitizes non-Apple URL"
        )
        expectEqual(
            sanitizedStoreAction?.url,
            ClientUpdatePolicy.appStoreURL,
            "appStore rejects GitHub URL and falls back to App Store URL"
        )

        // macOS direct action uses release HTML URL and download button key.
        let macAction = expectNotNil(
            ClientUpdatePolicy.updateAction(
                for: .macOSDirect,
                infoHTMLURL: "https://github.com/jarvisluk/pebble-remote-desktop/releases/tag/v1.2.17"
            ),
            "macOS returns release update action"
        )
        expectEqual(
            macAction?.url.absoluteString,
            "https://github.com/jarvisluk/pebble-remote-desktop/releases/tag/v1.2.17",
            "macOS uses release htmlUrl"
        )
        expectEqual(macAction?.buttonTitleKey, "clientUpdateDownloadBtn", "macOS button key")

        // Banner visibility respects dismissal on appStore and macOSDirect.
        expectEqual(
            ClientUpdatePolicy.shouldShowClientUpdateBanner(
                distribution: .appStore,
                hasUpdate: true,
                latestVersion: "1.2.18",
                dismissedVersion: ""
            ),
            true,
            "appStore shows banner when live store version is newer"
        )
        expectEqual(
            ClientUpdatePolicy.shouldShowClientUpdateBanner(
                distribution: .appStore,
                hasUpdate: true,
                latestVersion: "1.2.18",
                dismissedVersion: "1.2.18"
            ),
            false,
            "appStore hides dismissed banner"
        )
        expectEqual(
            ClientUpdatePolicy.shouldShowClientUpdateBanner(
                distribution: .macOSDirect,
                hasUpdate: true,
                latestVersion: "1.2.18",
                dismissedVersion: ""
            ),
            true,
            "macOS shows banner when release is newer"
        )
    }

    private static func testITunesLookupParsingAndCache() {
        let validJSON = """
        {
          "resultCount": 1,
          "results": [
            {
              "trackId": 6848324567,
              "bundleId": "com.jarvislu.pebble-remote-desktop",
              "version": "1.2.1",
              "trackViewUrl": "https://apps.apple.com/us/app/pebble-desktop/id6848324567?uo=4",
              "releaseNotes": null
            }
          ]
        }
        """.data(using: .utf8)!

        let parsed = expectNotNil(
            ClientUpdatePolicy.parseAppStoreLookup(data: validJSON),
            "parses live iTunes Lookup payload"
        )
        expectEqual(parsed?.version, "1.2.1", "parsed store version")
        expectEqual(
            parsed?.trackViewUrl,
            "https://apps.apple.com/us/app/pebble-desktop/id6848324567?uo=4",
            "parsed store trackViewUrl"
        )
        expectEqual(parsed?.releaseNotes, "", "null releaseNotes normalizes to empty string")

        // Empty results (e.g. unlisted storefront) returns nil.
        let emptyJSON = #"{"resultCount": 0, "results": []}"#.data(using: .utf8)!
        expectNil(ClientUpdatePolicy.parseAppStoreLookup(data: emptyJSON), "empty results returns nil")

        // Malformed JSON returns nil.
        expectNil(ClientUpdatePolicy.parseAppStoreLookup(data: Data("not-json".utf8)), "invalid JSON returns nil")

        // Mismatched bundleId is rejected.
        let wrongBundleJSON = """
        {
          "resultCount": 1,
          "results": [
            {
              "bundleId": "com.example.other-app",
              "version": "9.9.9",
              "trackViewUrl": "https://apps.apple.com/us/app/other/id123"
            }
          ]
        }
        """.data(using: .utf8)!
        expectNil(ClientUpdatePolicy.parseAppStoreLookup(data: wrongBundleJSON), "mismatched bundleId rejected")

        // Non-Apple trackViewUrl falls back to canonical App Store URL.
        let untrustedURLJSON = """
        {
          "resultCount": 1,
          "results": [
            {
              "bundleId": "com.jarvislu.pebble-remote-desktop",
              "version": "1.2.2",
              "trackViewUrl": "https://evil.example.com/phish",
              "releaseNotes": "Bug fixes"
            }
          ]
        }
        """.data(using: .utf8)!
        let sanitized = expectNotNil(
            ClientUpdatePolicy.parseAppStoreLookup(data: untrustedURLJSON),
            "untrusted trackViewUrl still parses version safely"
        )
        expectEqual(sanitized?.trackViewUrl, ClientUpdatePolicy.appStoreURL.absoluteString, "untrusted URL replaced with App Store URL")
        expectEqual(sanitized?.releaseNotes, "Bug fixes", "release notes preserved")

        // Cache TTL validation.
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let freshCache = CachedAppStoreLookup(
            version: "1.2.1",
            trackViewUrl: ClientUpdatePolicy.appStoreURL.absoluteString,
            releaseNotes: "",
            fetchedAt: now.addingTimeInterval(-3600)
        )
        expectEqual(ClientUpdatePolicy.isLookupCacheFresh(freshCache, now: now), true, "1h cache is fresh")

        let staleCache = CachedAppStoreLookup(
            version: "1.2.1",
            trackViewUrl: ClientUpdatePolicy.appStoreURL.absoluteString,
            releaseNotes: "",
            fetchedAt: now.addingTimeInterval(-7 * 3600)
        )
        expectEqual(ClientUpdatePolicy.isLookupCacheFresh(staleCache, now: now), false, "7h cache is stale")

        let futureCache = CachedAppStoreLookup(
            version: "1.2.1",
            trackViewUrl: ClientUpdatePolicy.appStoreURL.absoluteString,
            releaseNotes: "",
            fetchedAt: now.addingTimeInterval(600)
        )
        expectEqual(ClientUpdatePolicy.isLookupCacheFresh(futureCache, now: now), false, "clock-skew future cache rejected")
    }

    private static func testAppStoreAndDirectEvaluation() {
        let store121 = AppStoreLookupSnapshot(
            version: "1.2.1",
            trackViewUrl: "https://apps.apple.com/us/app/pebble-desktop/id6848324567?uo=4",
            releaseNotes: ""
        )

        // Core regression: current 1.2.17 vs App Store 1.2.1 MUST NOT report an update!
        let evalAhead = ClientUpdatePolicy.evaluateAppStoreUpdate(
            store: store121,
            currentVersion: "1.2.17",
            minClientVersion: "1.0.0"
        )
        expectEqual(evalAhead.hasUpdate, false, "1.2.17 build does not prompt to downgrade to App Store 1.2.1")
        expectEqual(evalAhead.requiresUpgrade, false, "1.2.17 satisfies minClientVersion 1.0.0")

        // Equal version 1.2.1 vs App Store 1.2.1 -> up to date.
        let evalEqual = ClientUpdatePolicy.evaluateAppStoreUpdate(
            store: store121,
            currentVersion: "1.2.1",
            minClientVersion: "1.0.0"
        )
        expectEqual(evalEqual.hasUpdate, false, "1.2.1 equals App Store 1.2.1")

        // Older App Store install 1.2.0 vs App Store 1.2.1 -> prompts update!
        let evalBehind = ClientUpdatePolicy.evaluateAppStoreUpdate(
            store: store121,
            currentVersion: "1.2.0",
            minClientVersion: "1.0.0"
        )
        expectEqual(evalBehind.hasUpdate, true, "1.2.0 prompts App Store update when store has 1.2.1")
        expectEqual(evalBehind.latestVersion, "1.2.1", "latestVersion is App Store version")
        expectEqual(
            evalBehind.htmlUrl,
            "https://apps.apple.com/us/app/pebble-desktop/id6848324567?uo=4",
            "htmlUrl is App Store trackViewUrl"
        )

        // macOS direct release evaluation keeps full GitHub release flow.
        let macEval = ClientUpdatePolicy.evaluateDirectReleaseUpdate(
            latestVersion: "1.2.18",
            minClientVersion: "1.2.0",
            notes: "New features",
            htmlUrl: "https://github.com/jarvisluk/pebble-remote-desktop/releases/tag/v1.2.18",
            currentVersion: "1.2.17"
        )
        expectEqual(macEval.hasUpdate, true, "macOS detects 1.2.18 > 1.2.17")
        expectEqual(macEval.requiresUpgrade, false, "macOS 1.2.17 meets minClientVersion 1.2.0")
    }

    private static func testSemVerAndCompatComparisons() {
        expectEqual(ClientUpdatePolicy.isSemVerNewer("1.2.1", than: "1.2.0"), true, "1.2.1 > 1.2.0")
        expectEqual(ClientUpdatePolicy.isSemVerNewer("1.2.1", than: "1.2"), true, "1.2.1 > 1.2 (2-part)")
        expectEqual(ClientUpdatePolicy.isSemVerNewer("1.2", than: "1.2.0"), false, "1.2 == 1.2.0")
        expectEqual(ClientUpdatePolicy.isSemVerNewer("1.3", than: "1.2.17"), true, "1.3 > 1.2.17")
        expectEqual(ClientUpdatePolicy.isSemVerNewer("1.2.1", than: "1.2.17"), false, "1.2.1 < 1.2.17")
        expectEqual(ClientUpdatePolicy.isSemVerNewer("1.3.0-rc.1", than: "1.2.17"), true, "1.3.0-rc.1 > 1.2.17")
        expectEqual(ClientUpdatePolicy.isSemVerNewer("1.3.0", than: "1.3.0-rc.1"), true, "1.3.0 > 1.3.0-rc.1")
        expectEqual(ClientUpdatePolicy.isSemVerNewer("invalid", than: "1.2.0"), false, "invalid version returns false")

        // Compatibility warning still triggers on sideload when host requires newer minimum client version.
        expectEqual(ClientUpdatePolicy.isClientBelowMinimumVersion(current: "1.2.17", minimum: "1.3.0"), true, "1.2.17 below min 1.3.0")
        expectEqual(ClientUpdatePolicy.isClientBelowMinimumVersion(current: "1.2.17", minimum: "1.0.0"), false, "1.2.17 satisfies min 1.0.0")
    }
}
