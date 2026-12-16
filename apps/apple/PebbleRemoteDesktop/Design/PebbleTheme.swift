import SwiftUI

extension Color {
    /// Initializes a `Color` from a 3- or 6-digit hex string (with or without `#`).
    init(hex: String) {
        let (r, g, b) = pebbleRGB(hex)
        self.init(.sRGB, red: r / 255.0, green: g / 255.0, blue: b / 255.0, opacity: 1.0)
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

/// Pebble native design system tokens ported faithfully from Pebble's `Theme.swift`.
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

    // MARK: - Core Surfaces (Pebble Dark Stage & Card Hierarchy)
    static let bgPrimary = Color(hex: "#050505")
    static let bgSecondary = Color(hex: "#111110")
    static let surfaceCard = Color(hex: "#171717")
    static let surfaceElevated = Color(hex: "#232323")
    static let surfaceGlass = Color(hex: "#1c1c1e").opacity(0.78)
    static let borderSubtle = Color(hex: "#303030")

    // MARK: - Accents & Semantic Status
    static let accent = Color(hex: "#7aaa98")
    static let accentSoft = Color(hex: "#7aaa98").opacity(0.20)
    static let success = Color(hex: "#30d158")
    static let warning = Color(hex: "#ff9f0a")
    static let danger = Color(hex: "#ff453a")

    // MARK: - Typography Ink
    static let textPrimary = Color(hex: "#f3f1ee")
    static let textSecondary = Color(hex: "#ccc7c1")
    static let textMuted = Color(hex: "#948e88")
    static let mascotEye = Color(hex: "#1c1917")

    // MARK: - Secondary Tints (from Pebble Palette)
    static let sageSoft = Color(hex: "#14261c")
    static let lilac = Color(hex: "#24203a")
    static let lilacInk = Color(hex: "#b7aaf5")
    static let pinkSoft = Color(hex: "#2c1616")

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
