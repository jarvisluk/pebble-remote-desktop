import SwiftUI

/// Pebble press feedback button style (ported from `HubPrimitives.swift`).
struct PebblePressButtonStyle: ButtonStyle {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(!reduceMotion && configuration.isPressed ? 0.97 : 1.0)
            .opacity(configuration.isPressed ? 0.88 : 1.0)
            .animation(reduceMotion ? nil : .easeOut(duration: 0.08), value: configuration.isPressed)
    }
}

/// Pebble monochrome sidebar/list row button style (ported directly from Pebble's `HubListRowButtonStyle`).
struct PebbleListRowButtonStyle: ButtonStyle {
    @Environment(\.colorScheme) private var colorScheme
    var selected: Bool = false
    var cornerRadius: CGFloat = 12
    var fullWidth: Bool = true
    @State private var hovering = false

    func makeBody(configuration: Configuration) -> some View {
        let isDark = colorScheme == .dark
        let fill: Color = if selected {
            Color.primary.opacity(isDark ? 0.14 : 0.08)
        } else if configuration.isPressed {
            Color.primary.opacity(isDark ? 0.12 : 0.07)
        } else if hovering {
            Color.primary.opacity(isDark ? 0.06 : 0.04)
        } else {
            Color.clear
        }
        configuration.label
            .frame(maxWidth: fullWidth ? .infinity : nil, alignment: .leading)
            .background(
                RoundedRectangle(cornerRadius: cornerRadius, style: .continuous)
                    .fill(fill)
            )
            .contentShape(RoundedRectangle(cornerRadius: cornerRadius, style: .continuous))
            .animation(.easeOut(duration: 0.12), value: hovering)
            .animation(.easeOut(duration: 0.10), value: configuration.isPressed)
            .onHover { hovering = $0 }
    }
}

/// Ensures `.borderedProminent` button labels remain high-contrast in both active and inactive macOS windows.
private struct PebbleProminentForegroundModifier: ViewModifier {
    @Environment(\.isEnabled) private var isEnabled
    #if os(macOS)
    @Environment(\.controlActiveState) private var controlActiveState
    #endif
    var disabled: Bool = false

    func body(content: Content) -> some View {
        let off = disabled || !isEnabled
        #if os(macOS)
        let fg: Color = off
            ? PebbleTheme.textMuted
            : (controlActiveState == .inactive ? PebbleTheme.textPrimary : PebbleTheme.onAccent)
        #else
        let fg: Color = off ? PebbleTheme.textMuted : PebbleTheme.onAccent
        #endif
        content.foregroundStyle(fg)
    }
}

extension View {
    func pebbleProminentForeground(disabled: Bool = false) -> some View {
        modifier(PebbleProminentForegroundModifier(disabled: disabled))
    }
}

/// Compact Pebble-styled pill badge for connection status, FPS, permissions, and tags.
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
                    .font(AppFont.font(.caption, weight: .semibold))
                    .foregroundStyle(color)
            } else if showDot {
                Circle()
                    .fill(color)
                    .frame(width: 7, height: 7)
                    .accessibilityHidden(true)
            }
            Text(text)
                .font(AppFont.font(.caption, weight: .semibold))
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
                            .font(AppFont.font(.cardTitle, weight: .semibold))
                            .foregroundStyle(PebbleTheme.accent)
                    }
                    VStack(alignment: .leading, spacing: 2) {
                        if let title {
                            Text(title)
                                .font(AppFont.font(.cardTitle, weight: .semibold))
                                .foregroundStyle(PebbleTheme.textPrimary)
                        }
                        if let subtitle, !subtitle.isEmpty {
                            Text(subtitle)
                                .font(AppFont.font(.caption))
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

/// Native prominent action button backed by `.borderedProminent` with guaranteed platform hit targets.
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
                        .controlSize(platformInlineProgressControlSize)
                        .tint(PebbleTheme.onAccent)
                } else if let systemImage {
                    Image(systemName: systemImage)
                        .font(AppFont.font(.secondary, weight: .semibold))
                }
                Text(title)
                    .font(AppFont.font(.body, weight: .semibold))
                    .lineLimit(1)
            }
            .foregroundStyle(PebbleTheme.onAccent)
            .frame(maxWidth: fullWidth ? .infinity : nil, minHeight: platformIsTouch ? 28 : 20)
        }
        .buttonStyle(.borderedProminent)
        .buttonBorderShape(.capsule)
        .controlSize(platformControlSize)
        .tint(tint)
        .frame(minHeight: platformMinHitTarget)
        .contentShape(Capsule())
        .disabled(isDisabled || isLoading)
    }
}

/// Native bordered/prominent icon button with guaranteed platform hit target (>= 44pt on iOS).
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
        tint: Color = PebbleTheme.accent,
        isActive: Bool = false,
        size: CGFloat = platformMinHitTarget,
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
        let hit = max(size, platformMinHitTarget)
        Group {
            if isActive {
                Button(action: action) {
                    buttonContent
                        .foregroundStyle(PebbleTheme.onAccent)
                }
                .buttonStyle(.borderedProminent)
                .buttonBorderShape(.capsule)
                .tint(tint)
            } else {
                Button(action: action) {
                    buttonContent
                }
                .buttonStyle(.bordered)
                .buttonBorderShape(.capsule)
                .tint(tint)
            }
        }
        .controlSize(platformControlSize)
        .frame(minWidth: hit, minHeight: hit)
        .contentShape(Capsule())
        .accessibilityLabel(label ?? systemImage)
    }

    private var buttonContent: some View {
        HStack(spacing: 6) {
            Image(systemName: systemImage)
                .font(AppFont.font(.secondary, weight: .semibold))
            if let label, !label.isEmpty {
                Text(label)
                    .font(AppFont.font(.caption, weight: .semibold))
                    .lineLimit(1)
            }
        }
    }
}
