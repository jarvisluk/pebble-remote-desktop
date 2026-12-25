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
        case .system: return PebbleI18n.t("settings_theme_system", fallback: "System")
        case .light: return PebbleI18n.t("settings_theme_light", fallback: "Light")
        case .dark: return PebbleI18n.t("settings_theme_dark", fallback: "Dark")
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
    static let pebbleHex = "#5A8EC8"
    static let botColorHexes: [String] = PebbleStageCast.officialColors

    // MARK: - Adaptive Neutral Surfaces (DESIGN.md & Pebble Monochrome Hierarchy)
    static let bgPrimary = Color(lightHex: "#FFFFFF", darkHex: "#000000")
    static let bgSecondary = Color(lightHex: "#F6F6F7", darkHex: "#171717")
    static let surfaceCard = Color(lightHex: "#F6F6F7", darkHex: "#171717")
    static let surfaceElevated = Color(lightHex: "#EDEDEF", darkHex: "#232323")
    static let selectionFill = Color(lightHex: "#E6E6EB", darkHex: "#262626")
    /// Adaptive translucent glass for light/dark cards and pills.
    static let surfaceGlass = Color(lightHex: "#FFFFFF", darkHex: "#171717", lightAlpha: 0.88, darkAlpha: 0.84)
    /// Dark translucent HUD glass strictly for overlays atop live dark video canvases.
    static let stageGlass = Color(hex: "#1F1D1B").opacity(0.86)
    static let borderSubtle = Color(lightHex: "#E2E2E7", darkHex: "#303030")

    // MARK: - Accents & Semantic Status (Neutral Monochrome Accent per DESIGN.md)
    static let accent = Color(lightHex: "#171717", darkHex: "#F3F1EE")
    static let accentSoft = Color(lightHex: "#E6E6EB", darkHex: "#2A2A2A")
    static let onAccent = Color(lightHex: "#FFFFFF", darkHex: "#171717")
    static let success = Color(lightHex: "#16A34A", darkHex: "#30D158")
    static let warning = Color(lightHex: "#92400E", darkHex: "#FF9F0A")
    static let danger = Color(lightHex: "#DC2626", darkHex: "#FF453A")

    // MARK: - Adaptive Typography Ink (WCAG AA >= 4.5:1)
    static let textPrimary = Color(lightHex: "#171717", darkHex: "#F3F1EE")
    static let textSecondary = Color(lightHex: "#52525B", darkHex: "#CCC7C1")
    static let textMuted = Color(lightHex: "#8E8E98", darkHex: "#948E88")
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
