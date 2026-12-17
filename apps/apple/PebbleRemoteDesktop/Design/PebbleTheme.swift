import SwiftUI
#if canImport(UIKit)
import UIKit
#elseif canImport(AppKit)
import AppKit
#endif

extension Color {
    /// Initializes a `Color` from a 3- or 6-digit hex string (with or without `#`).
    init(hex: String) {
        let (r, g, b) = pebbleRGB(hex)
        self.init(.sRGB, red: r / 255.0, green: g / 255.0, blue: b / 255.0, opacity: 1.0)
    }

    /// Creates a dynamic `Color` that adapts cleanly to Light and Dark Mode across iOS, iPadOS, and macOS.
    init(lightHex: String, darkHex: String, lightAlpha: Double = 1.0, darkAlpha: Double = 1.0) {
        let light = pebbleRGB(lightHex)
        let dark = pebbleRGB(darkHex)
        #if canImport(UIKit)
        self.init(uiColor: UIColor { traits in
            if traits.userInterfaceStyle == .dark {
                return UIColor(red: dark.0 / 255.0, green: dark.1 / 255.0, blue: dark.2 / 255.0, alpha: darkAlpha)
            } else {
                return UIColor(red: light.0 / 255.0, green: light.1 / 255.0, blue: light.2 / 255.0, alpha: lightAlpha)
            }
        })
        #elseif canImport(AppKit)
        self.init(nsColor: NSColor(name: nil) { appearance in
            let isDark = appearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
            if isDark {
                return NSColor(srgbRed: dark.0 / 255.0, green: dark.1 / 255.0, blue: dark.2 / 255.0, alpha: darkAlpha)
            } else {
                return NSColor(srgbRed: light.0 / 255.0, green: light.1 / 255.0, blue: light.2 / 255.0, alpha: lightAlpha)
            }
        })
        #else
        self.init(.sRGB, red: light.0 / 255.0, green: light.1 / 255.0, blue: light.2 / 255.0, opacity: lightAlpha)
        #endif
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

/// Pebble native iOS/iPadOS/macOS design system tokens with WCAG AA (>= 4.5:1) Light & Dark palettes.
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

    // MARK: - Adaptive Neutral Surfaces (Pure Light / Pure Dark Hierarchy)
    static let bgPrimary = Color(lightHex: "#F5F5F7", darkHex: "#000000")
    static let bgSecondary = Color(lightHex: "#FFFFFF", darkHex: "#1C1C1E")
    static let surfaceCard = Color(lightHex: "#FFFFFF", darkHex: "#1C1C1E")
    static let surfaceElevated = Color(lightHex: "#EBEBEF", darkHex: "#2C2C2E")
    /// Adaptive translucent glass for light/dark cards and pills.
    static let surfaceGlass = Color(lightHex: "#FFFFFF", darkHex: "#1C1C1E", lightAlpha: 0.86, darkAlpha: 0.82)
    /// Dark translucent HUD glass strictly for overlays atop live dark video canvases.
    static let stageGlass = Color(hex: "#1C1C1E").opacity(0.82)
    static let borderSubtle = Color(lightHex: "#D1D1D6", darkHex: "#38383A", lightAlpha: 0.65, darkAlpha: 0.70)

    // MARK: - Accents & Semantic Status (WCAG AA >= 4.5:1)
    /// Deep forest sage (#2D6A56, 6.1:1 on #FFFFFF) in Light Mode; signature Pebble sage (#7AAA98, 7.7:1 on #111110) in Dark Mode.
    static let accent = Color(lightHex: "#2D6A56", darkHex: "#7AAA98")
    static let accentSoft = accent.opacity(0.16)
    static let onAccent = Color(lightHex: "#FFFFFF", darkHex: "#111110")
    static let success = Color(lightHex: "#1F7A4C", darkHex: "#30D158")
    static let warning = Color(lightHex: "#B25E09", darkHex: "#FF9F0A")
    static let danger = Color(lightHex: "#C62828", darkHex: "#FF453A")

    // MARK: - Adaptive Typography Ink (WCAG AA >= 4.5:1)
    static let textPrimary = Color(lightHex: "#111110", darkHex: "#F5F5F5")
    static let textSecondary = Color(lightHex: "#525252", darkHex: "#AEAEB2")
    static let textMuted = Color(lightHex: "#66666B", darkHex: "#8E8E93")
    static let mascotEye = Color(hex: "#1C1917")
    /// Signature Cobalt Sky Stone for Pebble Remote Desktop mascots (distinct from Pebble Bot's sage green; >=5.1:1 Light / >=7.6:1 Dark vs mascotEye).
    static let mascotPrimary = Color(lightHex: "#5A8EC8", darkHex: "#7CB0E4")
    static let mascotLocked = Color(lightHex: "#6D7DA6", darkHex: "#8B9CC7")
    static let mascotError = Color(lightHex: "#C4605E", darkHex: "#E07A78")

    // MARK: - Secondary Tints
    static let sageSoft = Color(lightHex: "#E7F2EE", darkHex: "#14261C")
    static let lilac = Color(lightHex: "#EFEBFB", darkHex: "#24203A")
    static let lilacInk = Color(lightHex: "#5B4BC4", darkHex: "#B7AAF5")
    static let pinkSoft = Color(lightHex: "#FDECEC", darkHex: "#2C1616")

    // MARK: - Geometry
    static let cornerRadiusCard: CGFloat = 16
    static let cornerRadiusPill: CGFloat = 999

    // MARK: - Dynamic Typography Scale (Delegates to 6-Tier AppFont)
    static func heroFont(_ weight: Font.Weight = .bold) -> Font {
        AppFont.font(.hero, weight: weight, design: .rounded)
    }

    static func titleFont(_ weight: Font.Weight = .semibold) -> Font {
        AppFont.font(.title, weight: weight, design: .rounded)
    }

    static func headlineFont(_ weight: Font.Weight = .semibold) -> Font {
        AppFont.font(.cardTitle, weight: weight, design: .rounded)
    }

    static func bodyFont(_ weight: Font.Weight = .regular) -> Font {
        AppFont.font(.body, weight: weight)
    }

    static func secondaryFont(_ weight: Font.Weight = .regular) -> Font {
        AppFont.font(.secondary, weight: weight)
    }

    static func captionFont(_ weight: Font.Weight = .medium) -> Font {
        AppFont.font(.caption, weight: weight)
    }

    static func monoFont(_ role: AppFont.Role = .secondary, weight: Font.Weight = .medium) -> Font {
        AppFont.mono(role, weight: weight)
    }
}
