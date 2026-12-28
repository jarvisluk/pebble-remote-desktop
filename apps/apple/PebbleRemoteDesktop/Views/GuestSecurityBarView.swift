import SwiftUI

struct GuestSecurityBarView: View {
    @EnvironmentObject private var client: RemoteClient

    @State private var isCollapsed: Bool = false
    @State private var isHovered: Bool = false
    @State private var busyAction: String? = nil
    @State private var collapseTask: Task<Void, Never>? = nil

    private let autoCollapseDelayNanoseconds: UInt64 = 5_000_000_000

    private var activeSession: GuestSessionResponse? {
        guard let session = client.guestSession, session.isSecurityBarVisible else { return nil }
        return session
    }

    var body: some View {
        if let session = activeSession {
            VStack(spacing: 6) {
                if isCollapsed {
                    collapsedPill(session)
                } else {
                    expandedBar(session)
                }
            }
            .animation(.easeInOut(duration: 0.2), value: isCollapsed)
            .onAppear {
                isCollapsed = false
                scheduleCollapse()
            }
            .onChange(of: session.sessionId) { _, _ in
                isCollapsed = false
                scheduleCollapse()
            }
            .onDisappear {
                cancelCollapse()
            }
        }
    }

    private func collapsedPill(_ session: GuestSessionResponse) -> some View {
        Button {
            isCollapsed = false
            scheduleCollapse()
        } label: {
            HStack(spacing: 8) {
                statusDot(session)
                Text(PebbleI18n.t("guest_control_bar_title"))
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .background(PebbleTheme.surfaceGlass, in: Capsule())
            .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1).allowsHitTesting(false))
            .shadow(color: .black.opacity(0.14), radius: 10, y: 4)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(PebbleI18n.t("guest_control_bar_title"))
    }

    private func expandedBar(_ session: GuestSessionResponse) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                statusDot(session)
                Image(systemName: "shield.checkmark.fill")
                    .font(AppFont.font(.caption, weight: .semibold))
                    .foregroundStyle(session.isPaused || session.isPreempted ? PebbleTheme.warning : PebbleTheme.success)
                Text(PebbleI18n.t("guest_control_bar_title"))
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .lineLimit(1)
                Spacer(minLength: 4)
                Button {
                    cancelCollapse()
                    isCollapsed = true
                } label: {
                    Image(systemName: "chevron.up")
                        .font(AppFont.font(.caption, weight: .semibold))
                        .foregroundStyle(PebbleTheme.textSecondary)
                        .frame(minWidth: platformMinHitTarget, minHeight: platformMinHitTarget)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(PebbleI18n.t("action_close", fallback: "Close"))
                .help(PebbleI18n.t("action_close", fallback: "Close"))
            }

            HStack(spacing: 8) {
                Button {
                    Task { await togglePause(session) }
                } label: {
                    Text(session.isPaused ? PebbleI18n.t("guest_resume_input") : PebbleI18n.t("guest_pause_input"))
                        .font(PebbleTheme.captionFont(.semibold))
                        .lineLimit(1)
                        .minimumScaleFactor(0.8)
                }
                .buttonStyle(.bordered)
                .tint(session.isPaused ? PebbleTheme.warning : nil)
                .controlSize(platformControlSize)
                .disabled(busyAction != nil)

                Button {
                    Task { await toggleBlackout(session) }
                } label: {
                    Label(PebbleI18n.t("guest_blackout_screen"), systemImage: session.isBlackout ? "eye.slash.fill" : "eye.fill")
                        .font(PebbleTheme.captionFont(.semibold))
                        .lineLimit(1)
                        .minimumScaleFactor(0.8)
                }
                .buttonStyle(.bordered)
                .tint(session.isBlackout ? PebbleTheme.warning : nil)
                .controlSize(platformControlSize)
                .disabled(busyAction != nil)

                Button(role: .destructive) {
                    Task { await endSession() }
                } label: {
                    Text(PebbleI18n.t("guest_end_session"))
                        .font(PebbleTheme.captionFont(.semibold))
                        .lineLimit(1)
                        .minimumScaleFactor(0.8)
                        .foregroundStyle(.white)
                }
                .buttonStyle(.borderedProminent)
                .tint(PebbleTheme.danger)
                .controlSize(platformControlSize)
                .disabled(busyAction != nil)
            }

            if session.isPreempted {
                Text(PebbleI18n.t("guest_owner_preempted"))
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(PebbleTheme.warning)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .background(PebbleTheme.surfaceGlass, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                .allowsHitTesting(false)
        )
        .shadow(color: .black.opacity(0.16), radius: 14, y: 6)
        .onHover { hovering in
            isHovered = hovering
            if hovering {
                cancelCollapse()
            } else {
                scheduleCollapse()
            }
        }
    }

    private func statusDot(_ session: GuestSessionResponse) -> some View {
        Circle()
            .fill(session.isPaused || session.isPreempted ? PebbleTheme.warning : PebbleTheme.success)
            .frame(width: 8, height: 8)
    }

    private func cancelCollapse() {
        collapseTask?.cancel()
        collapseTask = nil
    }

    private func scheduleCollapse() {
        cancelCollapse()
        guard !isHovered else { return }
        collapseTask = Task {
            try? await Task.sleep(nanoseconds: autoCollapseDelayNanoseconds)
            guard !Task.isCancelled, !isHovered else { return }
            isCollapsed = true
        }
    }

    private func togglePause(_ session: GuestSessionResponse) async {
        guard busyAction == nil else { return }
        busyAction = "pause"
        scheduleCollapse()
        defer { busyAction = nil }
        _ = try? await client.pauseGuestSession(paused: !session.isPaused)
    }

    private func toggleBlackout(_ session: GuestSessionResponse) async {
        guard busyAction == nil else { return }
        busyAction = "blackout"
        scheduleCollapse()
        defer { busyAction = nil }
        _ = try? await client.blackoutGuestSession(blackout: !session.isBlackout)
    }

    private func endSession() async {
        guard busyAction == nil else { return }
        busyAction = "end"
        cancelCollapse()
        defer { busyAction = nil }
        _ = try? await client.killGuestSession()
    }
}
