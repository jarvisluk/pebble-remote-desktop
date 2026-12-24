import SwiftUI

struct GuestAssistSheetView: View {
    enum Tab: String, CaseIterable, Identifiable {
        case host
        case join
        var id: String { rawValue }
    }

    @EnvironmentObject private var client: RemoteClient
    @Environment(\.dismiss) private var dismiss

    @State private var selectedTab: Tab
    @State private var selectedTTL: Int = 1800
    @State private var defaultPermissionMode: GuestPermissionMode = .viewOnly
    @State private var approvalPermissionMode: GuestPermissionMode = .viewOnly
    @State private var codeInput: String = ""
    @State private var busyAction: String? = nil
    @State private var errorCode: String? = nil
    @State private var errorMessage: String? = nil
    @State private var copiedKind: CopiedKind? = nil
    @State private var remainingSec: Int = 0

    var onJoined: ((GuestSessionResponse) -> Void)? = nil

    private enum CopiedKind {
        case code
        case link
    }

    private let ttlOptions: [(value: Int, label: String)] = [
        (900, "15m"),
        (1800, "30m"),
        (3600, "60m"),
    ]

    init(initialTab: Tab = .host, onJoined: ((GuestSessionResponse) -> Void)? = nil) {
        self._selectedTab = State(initialValue: initialTab)
        self.onJoined = onJoined
    }

    private var activeSession: GuestSessionResponse? {
        guard let session = client.guestSession, session.isActiveSession else { return nil }
        return session
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Picker(PebbleI18n.t("guest_mode_label"), selection: $selectedTab) {
                        Text(PebbleI18n.t("guest_tab_host")).tag(Tab.host)
                        Text(PebbleI18n.t("guest_tab_join")).tag(Tab.join)
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    .onChange(of: selectedTab) { _, _ in
                        clearError()
                    }

                    if selectedTab == .host {
                        hostTabContent
                    } else {
                        joinTabContent
                    }
                }
                .padding(20)
            }
            .background(PebbleTheme.bgPrimary)
            .navigationTitle(PebbleI18n.t("guest_title"))
            .pebbleNavTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(PebbleI18n.t("action_close", fallback: "Close")) {
                        dismiss()
                    }
                }
            }
        }
        .pebbleModalSheetFrame(minWidth: 440, idealWidth: 460, minHeight: 420)
        .task {
            await syncRemainingAndPoll()
        }
        .onChange(of: client.guestSession?.expiresAt) { _, _ in
            updateRemainingCountdown()
        }
        .onChange(of: client.guestSession?.state) { _, nextState in
            if nextState == .pendingApproval || nextState == .handshaking {
                approvalPermissionMode = client.guestSession?.permissionMode ?? .viewOnly
            }
        }
    }

    // MARK: - Host Tab

    @ViewBuilder
    private var hostTabContent: some View {
        if let session = activeSession {
            if session.isPendingApproval {
                approvalCard(session)
            } else {
                waitingOrActiveCard(session)
            }
        } else {
            createSessionCard
        }
    }

    private var createSessionCard: some View {
        VStack(alignment: .leading, spacing: 14) {
            VStack(alignment: .leading, spacing: 8) {
                Text(PebbleI18n.t("pairing_expires_in", fallback: "Expires in"))
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textSecondary)

                Picker(PebbleI18n.t("pairing_expires_in", fallback: "Expires in"), selection: $selectedTTL) {
                    ForEach(ttlOptions, id: \.value) { option in
                        Text(option.label).tag(option.value)
                    }
                }
                .pickerStyle(.segmented)
                .labelsHidden()
            }

            VStack(alignment: .leading, spacing: 8) {
                Text(PebbleI18n.t("guest_permission_label"))
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textSecondary)

                Picker(PebbleI18n.t("guest_permission_label"), selection: $defaultPermissionMode) {
                    Text(PebbleI18n.t("guest_perm_view_only", fallback: "View Only")).tag(GuestPermissionMode.viewOnly)
                    Text(PebbleI18n.t("guest_perm_full_control", fallback: "Allow Control")).tag(GuestPermissionMode.fullControl)
                }
                .pickerStyle(.segmented)
                .labelsHidden()
            }

            hintLines(includeShareHint: true)

            errorBanner

            HStack(spacing: 10) {
                Button(PebbleI18n.t("action_cancel", fallback: "Cancel")) {
                    dismiss()
                }
                .buttonStyle(.bordered)
                .controlSize(platformControlSize)

                Spacer()

                Button {
                    Task { await handleCreateSession() }
                } label: {
                    if busyAction == "create" {
                        ProgressView()
                            .controlSize(.small)
                    } else {
                        Text(PebbleI18n.t("guest_create_code"))
                    }
                }
                .buttonStyle(.borderedProminent)
                .tint(PebbleTheme.accent)
                .pebbleProminentForeground(disabled: busyAction != nil)
                .controlSize(platformControlSize)
                .disabled(busyAction != nil)
            }
        }
    }

    private func waitingOrActiveCard(_ session: GuestSessionResponse) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            VStack(alignment: .leading, spacing: 10) {
                HStack {
                    Text(PebbleI18n.t("guest_share_code_title"))
                        .font(PebbleTheme.captionFont(.semibold))
                        .foregroundStyle(PebbleTheme.textSecondary)
                    Spacer()
                    Text(GuestCodeFormatter.formatCountdownMMSS(remainingSec))
                        .font(AppFont.mono(.caption, weight: .semibold))
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 3)
                        .background(PebbleTheme.surfaceElevated, in: Capsule())
                }

                Text(session.displayCode.isEmpty ? "---------" : session.displayCode)
                    .font(AppFont.mono(.hero, weight: .bold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .frame(maxWidth: .infinity, alignment: .center)
                    .padding(.vertical, 8)
                    .textSelection(.enabled)
            }
            .padding(14)
            .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
            )

            if !session.inviteUrl.isEmpty {
                Text(session.inviteUrl)
                    .font(AppFont.mono(.caption))
                    .foregroundStyle(PebbleTheme.textSecondary)
                    .lineLimit(2)
                    .textSelection(.enabled)
                    .padding(10)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            }

            HStack(spacing: 10) {
                Button {
                    copyValue(session.displayCode, kind: .code)
                } label: {
                    Label(
                        copiedKind == .code
                            ? PebbleI18n.t("action_copied", fallback: "Copied")
                            : PebbleI18n.t("action_copy", fallback: "Copy"),
                        systemImage: copiedKind == .code ? "checkmark" : "doc.on.doc"
                    )
                }
                .buttonStyle(.borderedProminent)
                .tint(PebbleTheme.accent)
                .pebbleProminentForeground(disabled: session.displayCode.isEmpty)
                .controlSize(platformControlSize)
                .disabled(session.displayCode.isEmpty)

                if !session.inviteUrl.isEmpty {
                    Button {
                        copyValue(session.inviteUrl, kind: .link)
                    } label: {
                        Label(
                            copiedKind == .link
                                ? PebbleI18n.t("action_copied", fallback: "Copied")
                                : PebbleI18n.t("guest_copy_link", fallback: "Copy Link"),
                            systemImage: copiedKind == .link ? "checkmark" : "link"
                        )
                    }
                    .buttonStyle(.bordered)
                    .controlSize(platformControlSize)
                }
            }

            hintLines(includeShareHint: true)

            errorBanner

            HStack {
                Spacer()
                Button(role: .destructive) {
                    Task { await handleEndSession() }
                } label: {
                    Text(PebbleI18n.t("guest_end_session"))
                }
                .buttonStyle(.bordered)
                .controlSize(platformControlSize)
                .disabled(busyAction != nil)
            }
        }
    }

    private func approvalCard(_ session: GuestSessionResponse) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(PebbleI18n.t("guest_approve_subtitle", fallback: "Verify that the 6-digit security code matches the guest device."))
                .font(PebbleTheme.captionFont())
                .foregroundStyle(PebbleTheme.textSecondary)

            VStack(spacing: 8) {
                Text(PebbleI18n.t("guest_approve_code_label", fallback: "Security Verification Code"))
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textSecondary)

                Text(session.displaySAS)
                    .font(AppFont.mono(.hero, weight: .bold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .frame(maxWidth: .infinity, alignment: .center)
                    .textSelection(.enabled)
            }
            .padding(16)
            .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .stroke(PebbleTheme.accent.opacity(0.28), lineWidth: 1)
            )

            VStack(alignment: .leading, spacing: 8) {
                Text(PebbleI18n.t("guest_permission_label"))
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textSecondary)

                Picker(PebbleI18n.t("guest_permission_label"), selection: $approvalPermissionMode) {
                    Text(PebbleI18n.t("guest_perm_view_only", fallback: "View Only")).tag(GuestPermissionMode.viewOnly)
                    Text(PebbleI18n.t("guest_perm_full_control", fallback: "Allow Control")).tag(GuestPermissionMode.fullControl)
                }
                .pickerStyle(.segmented)
                .labelsHidden()
            }

            hintLines(includeShareHint: false)

            errorBanner

            HStack(spacing: 10) {
                Button {
                    Task { await handleReject() }
                } label: {
                    Text(PebbleI18n.t("guest_reject_btn", fallback: "Decline"))
                }
                .buttonStyle(.bordered)
                .controlSize(platformControlSize)
                .disabled(busyAction != nil)

                Spacer()

                Button {
                    Task { await handleApprove() }
                } label: {
                    if busyAction == "approve" {
                        ProgressView()
                            .controlSize(.small)
                    } else {
                        Text(PebbleI18n.t("guest_approve_btn", fallback: "Approve"))
                    }
                }
                .buttonStyle(.borderedProminent)
                .tint(PebbleTheme.accent)
                .pebbleProminentForeground(disabled: busyAction != nil)
                .controlSize(platformControlSize)
                .disabled(busyAction != nil)
            }
        }
    }

    // MARK: - Guest Join Tab

    private var joinTabContent: some View {
        VStack(alignment: .leading, spacing: 14) {
            VStack(alignment: .leading, spacing: 8) {
                Text(PebbleI18n.t("guest_share_code_title"))
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textSecondary)

                TextField("XXX XXX XXX", text: $codeInput)
                    .font(AppFont.mono(.title, weight: .semibold))
                    .padding(12)
                    .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                    .overlay(
                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                            .stroke(errorMessage != nil ? PebbleTheme.danger : PebbleTheme.borderSubtle, lineWidth: 1)
                    )
                    .pebbleUppercaseCodeTextInput()
                    .onSubmit {
                        Task { await handleJoin() }
                    }
            }

            hintLines(includeShareHint: false)

            errorBanner

            HStack(spacing: 10) {
                Button(PebbleI18n.t("action_cancel", fallback: "Cancel")) {
                    dismiss()
                }
                .buttonStyle(.bordered)
                .controlSize(platformControlSize)

                Spacer()

                Button {
                    Task { await handleJoin() }
                } label: {
                    if busyAction == "join" {
                        ProgressView()
                            .controlSize(.small)
                    } else {
                        Text(PebbleI18n.t("action_connect", fallback: "Connect"))
                    }
                }
                .buttonStyle(.borderedProminent)
                .tint(PebbleTheme.accent)
                .pebbleProminentForeground(disabled: busyAction != nil)
                .controlSize(platformControlSize)
                .disabled(busyAction != nil)
            }
        }
    }

    // MARK: - Shared Pieces

    private func hintLines(includeShareHint: Bool) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            if includeShareHint {
                Text(PebbleI18n.t("guest_share_code_hint"))
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(PebbleTheme.textMuted)
            }
            Text(PebbleI18n.t("guest_clipboard_guest_to_host"))
                .font(PebbleTheme.captionFont())
                .foregroundStyle(PebbleTheme.textMuted)
        }
    }

    @ViewBuilder
    private var errorBanner: some View {
        if let message = errorMessage, !message.isEmpty {
            HStack(alignment: .top, spacing: 8) {
                Image(systemName: "exclamationmark.triangle.fill")
                    .foregroundStyle(PebbleTheme.danger)
                    .padding(.top, 1)
                VStack(alignment: .leading, spacing: 2) {
                    if let code = errorCode, !code.isEmpty {
                        Text(code)
                            .font(AppFont.mono(.caption, weight: .semibold))
                            .foregroundStyle(PebbleTheme.danger)
                    }
                    Text(message)
                        .font(PebbleTheme.captionFont())
                        .foregroundStyle(PebbleTheme.textPrimary)
                }
                Spacer(minLength: 0)
            }
            .padding(10)
            .background(PebbleTheme.danger.opacity(0.1), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 10, style: .continuous)
                    .stroke(PebbleTheme.danger.opacity(0.32), lineWidth: 1)
            )
        }
    }

    // MARK: - Actions

    private func clearError() {
        errorCode = nil
        errorMessage = nil
    }

    private func showError(_ error: Error) {
        let mapped = GuestCodeFormatter.mappedError(from: error)
        errorCode = mapped.code
        errorMessage = mapped.message
    }

    private func copyValue(_ value: String, kind: CopiedKind) {
        guard !value.isEmpty else { return }
        SecureClipboard.copyPlain(value)
        copiedKind = kind
        Task {
            try? await Task.sleep(nanoseconds: 1_600_000_000)
            if copiedKind == kind {
                copiedKind = nil
            }
        }
    }

    private func updateRemainingCountdown() {
        guard let session = activeSession else {
            remainingSec = 0
            return
        }
        remainingSec = GuestCodeFormatter.remainingSeconds(
            expiresAt: session.expiresAt,
            fallback: session.remainingSec
        )
    }

    private func syncRemainingAndPoll() async {
        updateRemainingCountdown()
        while !Task.isCancelled {
            updateRemainingCountdown()
            if selectedTab == .host {
                _ = try? await client.fetchGuestSession()
                updateRemainingCountdown()
            }
            try? await Task.sleep(nanoseconds: 1_000_000_000)
        }
    }

    private func handleCreateSession() async {
        guard busyAction == nil else { return }
        busyAction = "create"
        clearError()
        defer { busyAction = nil }
        do {
            let created = try await client.createGuestSession(
                ttlSec: selectedTTL,
                allowInput: defaultPermissionMode.allowInput
            )
            remainingSec = GuestCodeFormatter.remainingSeconds(
                expiresAt: created.expiresAt,
                fallback: created.remainingSec > 0 ? created.remainingSec : selectedTTL
            )
        } catch {
            showError(error)
        }
    }

    private func handleEndSession() async {
        guard busyAction == nil else { return }
        busyAction = "end"
        clearError()
        defer { busyAction = nil }
        do {
            _ = try await client.deleteGuestSession()
            remainingSec = 0
        } catch {
            showError(error)
        }
    }

    private func handleApprove() async {
        guard busyAction == nil else { return }
        busyAction = "approve"
        clearError()
        defer { busyAction = nil }
        do {
            _ = try await client.approveGuestSession(allowInput: approvalPermissionMode.allowInput)
        } catch {
            showError(error)
        }
    }

    private func handleReject() async {
        guard busyAction == nil else { return }
        busyAction = "reject"
        clearError()
        defer { busyAction = nil }
        do {
            _ = try await client.rejectGuestSession()
            errorCode = GuestErrorCode.hostRejected.rawValue
            errorMessage = PebbleI18n.t(GuestErrorCode.hostRejected.rawValue)
        } catch {
            showError(error)
        }
    }

    private func handleJoin() async {
        guard busyAction == nil else { return }
        let normalized = GuestCodeFormatter.normalizeAssistCode(codeInput)
        guard normalized.count == 9 else {
            errorCode = GuestErrorCode.codeInvalid.rawValue
            errorMessage = PebbleI18n.t(GuestErrorCode.codeInvalid.rawValue)
            return
        }
        busyAction = "join"
        clearError()
        defer { busyAction = nil }
        do {
            let joined = try await client.joinGuestSession(assistCode: normalized)
            onJoined?(joined)
            dismiss()
        } catch {
            // Preserve user input on error so they can inspect and retry.
            showError(error)
        }
    }
}
