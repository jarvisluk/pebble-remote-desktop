import SwiftUI

/// Pebble press feedback button style (ported from `HubPrimitives.swift`).
struct PebblePressButtonStyle: ButtonStyle {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(!reduceMotion && configuration.isPressed ? 0.96 : 1.0)
            .opacity(configuration.isPressed ? 0.88 : 1.0)
            .animation(reduceMotion ? nil : .easeOut(duration: 0.14), value: configuration.isPressed)
    }
}

/// Compact Pebble-styled glass pill badge for connection status, FPS, permissions, and tags.
struct PebbleStatusPill: View {
    let text: String
    let color: Color
    let systemImage: String?
    let showDot: Bool

    init(_ text: String, color: Color = PebbleTheme.accent, systemImage: String? = nil, showDot: Bool = true) {
        self.text = text
        self.color = color
        self.systemImage = systemImage
        self.showDot = showDot
    }

    init(text: String, color: Color = PebbleTheme.accent, systemImage: String? = nil, showDot: Bool = true) {
        self.text = text
        self.color = color
        self.systemImage = systemImage
        self.showDot = showDot
    }

    var body: some View {
        HStack(spacing: 6) {
            if let systemImage {
                Image(systemName: systemImage)
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(color)
            } else if showDot {
                Circle()
                    .fill(color)
                    .frame(width: 7, height: 7)
                    .accessibilityHidden(true)
            }
            Text(text)
                .font(PebbleTheme.captionFont(.semibold))
                .foregroundStyle(PebbleTheme.textPrimary)
                .lineLimit(1)
                .fixedSize(horizontal: true, vertical: false)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 5)
        .background(PebbleTheme.surfaceGlass, in: Capsule())
        .overlay(
            Capsule()
                .stroke(color.opacity(0.35), lineWidth: 1)
        )
    }
}

/// Reusable Pebble section card container with continuous corners and subtle hairline border.
struct PebbleCard<Content: View>: View {
    let title: String?
    let subtitle: String?
    let systemImage: String?
    let padding: CGFloat
    @ViewBuilder let content: () -> Content

    init(
        padding: CGFloat = 16,
        @ViewBuilder content: @escaping () -> Content
    ) {
        self.title = nil
        self.subtitle = nil
        self.systemImage = nil
        self.padding = padding
        self.content = content
    }

    init(
        title: String,
        subtitle: String? = nil,
        systemImage: String? = nil,
        padding: CGFloat = 16,
        @ViewBuilder content: @escaping () -> Content
    ) {
        self.title = title
        self.subtitle = subtitle
        self.systemImage = systemImage
        self.padding = padding
        self.content = content
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if title != nil || subtitle != nil {
                HStack(spacing: 8) {
                    if let systemImage {
                        Image(systemName: systemImage)
                            .font(.system(size: 14, weight: .semibold))
                            .foregroundStyle(PebbleTheme.accent)
                    }
                    VStack(alignment: .leading, spacing: 2) {
                        if let title {
                            Text(title)
                                .font(PebbleTheme.headlineFont(.semibold))
                                .foregroundStyle(PebbleTheme.textPrimary)
                        }
                        if let subtitle, !subtitle.isEmpty {
                            Text(subtitle)
                                .font(PebbleTheme.captionFont(.regular))
                                .foregroundStyle(PebbleTheme.textMuted)
                        }
                    }
                    Spacer(minLength: 0)
                }
            }

            content()
        }
        .padding(padding)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .fill(PebbleTheme.surfaceCard)
        )
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
    }
}

/// Prominent Pebble-styled primary action button compatible with iOS 17+ and macOS 14+.
struct PebblePrimaryButton: View {
    let title: String
    let systemImage: String?
    let tint: Color
    let isLoading: Bool
    let isDisabled: Bool
    let fullWidth: Bool
    let action: () -> Void

    init(
        _ title: String,
        systemImage: String? = nil,
        tint: Color = PebbleTheme.accent,
        isLoading: Bool = false,
        isDisabled: Bool = false,
        fullWidth: Bool = false,
        action: @escaping () -> Void
    ) {
        self.title = title
        self.systemImage = systemImage
        self.tint = tint
        self.isLoading = isLoading
        self.isDisabled = isDisabled
        self.fullWidth = fullWidth
        self.action = action
    }

    init(
        title: String,
        systemImage: String? = nil,
        tint: Color = PebbleTheme.accent,
        isLoading: Bool = false,
        isDisabled: Bool = false,
        fullWidth: Bool = false,
        action: @escaping () -> Void
    ) {
        self.title = title
        self.systemImage = systemImage
        self.tint = tint
        self.isLoading = isLoading
        self.isDisabled = isDisabled
        self.fullWidth = fullWidth
        self.action = action
    }

    var body: some View {
        Button(action: action) {
            HStack(spacing: 8) {
                if isLoading {
                    ProgressView()
                        .controlSize(.small)
                        .tint(Color(hex: "#171717"))
                } else if let systemImage {
                    Image(systemName: systemImage)
                        .font(.system(size: 13, weight: .semibold))
                }
                Text(title)
                    .font(PebbleTheme.bodyFont(.semibold))
                    .lineLimit(1)
            }
            .foregroundStyle(Color(hex: "#171717"))
            .padding(.horizontal, 16)
            .padding(.vertical, 10)
            .frame(maxWidth: fullWidth ? .infinity : nil)
            .background(
                Capsule()
                    .fill(isDisabled ? PebbleTheme.surfaceElevated : tint)
            )
            .overlay(
                Capsule()
                    .stroke(isDisabled ? PebbleTheme.borderSubtle : tint.opacity(0.25), lineWidth: 1)
            )
        }
        .buttonStyle(PebblePressButtonStyle())
        .disabled(isDisabled || isLoading)
    }
}

/// Pebble-styled translucent glass icon button for floating desktop HUDs and toolbars.
struct PebbleGlassIconButton: View {
    let systemImage: String
    let label: String?
    let tint: Color
    let isActive: Bool
    let size: CGFloat
    let action: () -> Void

    init(
        systemImage: String,
        label: String? = nil,
        tint: Color = PebbleTheme.textPrimary,
        isActive: Bool = false,
        size: CGFloat = 36,
        action: @escaping () -> Void
    ) {
        self.systemImage = systemImage
        self.label = label
        self.tint = tint
        self.isActive = isActive
        self.size = size
        self.action = action
    }

    var body: some View {
        Button(action: action) {
            HStack(spacing: 6) {
                Image(systemName: systemImage)
                    .font(.system(size: 14, weight: .semibold))
                if let label, !label.isEmpty {
                    Text(label)
                        .font(PebbleTheme.captionFont(.semibold))
                        .lineLimit(1)
                }
            }
            .foregroundStyle(isActive ? Color(hex: "#171717") : tint)
            .padding(.horizontal, label == nil ? 0 : 12)
            .frame(minWidth: size, minHeight: size)
            .background(
                Group {
                    if isActive {
                        Capsule().fill(PebbleTheme.accent)
                    } else {
                        Capsule().fill(PebbleTheme.surfaceGlass)
                    }
                }
            )
            .overlay(
                Capsule()
                    .stroke(isActive ? PebbleTheme.accent : PebbleTheme.borderSubtle, lineWidth: 1)
            )
        }
        .buttonStyle(PebblePressButtonStyle())
        .accessibilityLabel(label ?? systemImage)
    }
}
