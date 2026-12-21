import Foundation

// Fast standalone smoke test for UITestQRInjection launch-argument parsing.
enum UITestQRInjection {
    static func extractURI(from arguments: [String]) -> String? {
        for idx in arguments.indices {
            if arguments[idx] == "-UITestInjectQR" || arguments[idx] == "--uitest-inject-qr" {
                let next = idx + 1
                if next < arguments.count {
                    let raw = arguments[next].trimmingCharacters(in: .whitespacesAndNewlines)
                    return raw.isEmpty ? nil : raw
                }
            } else if arguments[idx].hasPrefix("-UITestInjectQR=") {
                let raw = String(arguments[idx].dropFirst("-UITestInjectQR=".count)).trimmingCharacters(in: .whitespacesAndNewlines)
                return raw.isEmpty ? nil : raw
            }
        }
        return nil
    }
}

func expectEqual(_ actual: String?, _ expected: String?, _ label: String) {
    guard actual == expected else {
        fputs("FAIL \(label): got \(String(describing: actual)), want \(String(describing: expected))\n", stderr)
        exit(1)
    }
}

expectEqual(
    UITestQRInjection.extractURI(from: ["App", "-UITestInjectQR", "pebble://pair?host=127.0.0.1:7890&token=abc"]),
    "pebble://pair?host=127.0.0.1:7890&token=abc",
    "space-separated flag"
)
expectEqual(
    UITestQRInjection.extractURI(from: ["App", "-UITestInjectQR=pebble-remote://pair?host=10.0.0.1:7890&invite=inv_1"]),
    "pebble-remote://pair?host=10.0.0.1:7890&invite=inv_1",
    "equals-separated flag"
)
expectEqual(
    UITestQRInjection.extractURI(from: ["App", "--uitest-inject-qr", "bothub://join?p=abc&t=def&a=10.0.0.2:3789"]),
    "bothub://join?p=abc&t=def&a=10.0.0.2:3789",
    "double-dash flag"
)
expectEqual(
    UITestQRInjection.extractURI(from: ["App", "-UITestInjectQR", "   "]),
    nil,
    "blank value returns nil"
)
expectEqual(
    UITestQRInjection.extractURI(from: ["App", "-UITestInjectQR"]),
    nil,
    "missing value returns nil"
)
print("PASS PairingCrossPlatformTests (5/5 UITestQRInjection checks)")
