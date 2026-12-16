import SwiftUI
import UIKit

extension Color {
    /// Initializes a `Color` from a 3- or 6-digit hex string (with or without `#`).
    init(hex: String) {
        let (r, g, b) = pebbleRGB(hex)
        self.init(.sRGB, red: r / 255.0, green: g / 255.0, blue: b / 255.0, opacity: 1.0)
    }

    /// Creates a dynamic `Color` that adapts cleanly to iOS Light and Dark Mode.
    init(lightHex: String, darkHex: String) {
        let light = pebbleRGB(lightHex)
        let dark = pebbleRGB(darkHex)
        self.init(uiColor: UIColor { traits in
            if traits.userInterfaceStyle == .dark {
                return UIColor(red: dark.0 / 255.0, green: dark.1 / 255.0, blue: dark.2 / 255.0, alpha: 1.0)
            } else {
                return UIColor(red: light.0 / 255.0, green: light.1 / 255.0, blue: light.2 / 255.0, alpha: 1.0)
            }
        })
    }
}

private func pebbleRGB(_ hex: String) -> (Double, Double, Double) {
    var s = hex.trimmingCharacters(in: .whitespacesAndNewlines)
    if s.hasPrefix("#") { s.removeFirst() }
    if s.count == 3 {
        s = s.map { "\($0)\($0)" }.joined()
    }
    let value = UInt32(s, radix: 16) ?? 0
    return (
        Double((value >> 16) & 0xFF),
        Double((value >> 8) & 0xFF),
        Double(value & 0xFF)
    )
}

/// User-selectable color scheme preference (Follow System / Light / Dark).
enum AppAppearance: String, CaseIterable, Identifiable, Sendable {
    case system
    case light
    case dark

    var id: String { rawValue }

    var label: String {
        switch self {
        case .system: return "System"
        case .light: return "Light"
        case .dark: return "Dark"
        }
    }

    var colorScheme: ColorScheme? {
        switch self {
        case .system: return nil
        case .light: return .light
        case .dark: return .dark
        }
    }
}

/// Pebble native iOS/iPadOS design system tokens with automatic Light/Dark mode contrast.
enum PebbleTheme {
    // MARK: - Signature Brand & Bot Palette
    static let pebbleHex = "#7aaa98"
    static let botColorHexes: [String] = [
        "#d9774b",
        "#e0a23a",
        "#7fa14a",
        "#7aaa98",
        "#5b8bb5",
        "#9a7bc0",
        "#c4605e"
    ]

    // MARK: - Adaptive System Surfaces (Native iOS HIG Hierarchy)
    static let bgPrimary = Color(uiColor: .systemGroupedBackground)
    static let bgSecondary = Color(uiColor: .secondarySystemGroupedBackground)
    static let surfaceCard = Color(uiColor: .secondarySystemGroupedBackground)
    static let surfaceElevated = Color(uiColor: .tertiarySystemFill)
    static let surfaceGlass = Color(uiColor: UIColor { traits in
        if traits.userInterfaceStyle == .dark {
            return UIColor(red: 28.0 / 255.0, green: 28.0 / 255.0, blue: 30.0 / 255.0, alpha: 0.80)
        } else {
            return UIColor(red: 28.0 / 255.0, green: 28.0 / 255.0, blue: 30.0 / 255.0, alpha: 0.72)
        }
    })
    static let borderSubtle = Color(uiColor: .separator).opacity(0.45)

    // MARK: - Accents & Semantic Status
    /// Deeper sage in Light Mode for high readability; signature Pebble sage in Dark Mode.
    static let accent = Color(lightHex: "#437B67", darkHex: "#7aaa98")
    static let accentSoft = accent.opacity(0.16)
    static let onAccent = Color(lightHex: "#ffffff", darkHex: "#111110")
    static let success = Color(uiColor: .systemGreen)
    static let warning = Color(uiColor: .systemOrange)
    static let danger = Color(uiColor: .systemRed)

    // MARK: - Adaptive Typography Ink
    static let textPrimary = Color(uiColor: .label)
    static let textSecondary = Color(uiColor: .secondaryLabel)
    static let textMuted = Color(uiColor: .tertiaryLabel)
    static let mascotEye = Color(hex: "#1c1917")

    // MARK: - Secondary Tints
    static let sageSoft = Color(lightHex: "#E7F2EE", darkHex: "#14261c")
    static let lilac = Color(lightHex: "#EFEBFB", darkHex: "#24203a")
    static let lilacInk = Color(lightHex: "#5B4BC4", darkHex: "#b7aaf5")
    static let pinkSoft = Color(lightHex: "#FDECEC", darkHex: "#2c1616")

    // MARK: - Geometry
    static let cornerRadiusCard: CGFloat = 16
    static let cornerRadiusPill: CGFloat = 999

    // MARK: - Typography Scale
    static func titleFont(_ weight: Font.Weight = .semibold) -> Font {
        .system(size: 18, weight: weight, design: .rounded)
    }

    static func headlineFont(_ weight: Font.Weight = .semibold) -> Font {
        .system(size: 15, weight: weight, design: .rounded)
    }

    static func bodyFont(_ weight: Font.Weight = .regular) -> Font {
        .system(size: 14, weight: weight, design: .default)
    }

    static func captionFont(_ weight: Font.Weight = .medium) -> Font {
        .system(size: 12, weight: weight, design: .default)
    }

    static func monoFont(_ size: CGFloat = 13, weight: Font.Weight = .medium) -> Font {
        .system(size: size, weight: weight, design: .monospaced)
    }
}
