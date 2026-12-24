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
    @State private var codeInput: String
    @State private var busyAction: String? = nil
    @State private var errorCode: String? = nil
    @State private var errorMessage: String? = nil
    @State private var copiedKind: CopiedKind? = nil
    @State private var remainingSec: Int = 0
    @State private var cachedQRImage: CGImage? = nil
    @State private var cachedQRPayload: String = ""
    @State private var didAttemptAutoCreate: Bool = false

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

    init(
        initialTab: Tab = .host,
        initialCode: String = "",
        onJoined: ((GuestSessionResponse) -> Void)? = nil
    ) {
        self._selectedTab = State(initialValue: initialTab)
        self._codeInput = State(initialValue: initialCode)
        self.onJoined = onJoined
    }

    private var activeSession: GuestSessionResponse? {
        guard let session = client.guestSession, session.isActiveSession else { return nil }
        return session
    }

    private func qrPayload(for session: GuestSessionResponse) -> String {
        if !session.inviteUrl.isEmpty {
            return session.inviteUrl
        }
        if !session.assistCode.isEmpty {
            return "pebble-remote://guest?code=\(session.assistCode)"
        }
        return ""
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Picker(PebbleI18n.t("guest_mode_label"), selection: $selectedTab) {
                        Text(PebbleI18n.t("guest_tab_host")).tag(Tab.host)
                        Text(PebbleI18n.t("guest_tab_join")).tag(Tab.join)
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    .onChange(of: selectedTab) { _, nextTab in
                        clearError()
                        if nextTab == .host && activeSession == nil && busyAction == nil {
                            Task { await handleCreateSession() }
                        }
                    }
                }

                if selectedTab == .host {
                    hostTabSections
                } else {
                    joinTabSections
                }

                if let message = errorMessage, !message.isEmpty {
                    Section {
                        HStack(alignment: .top, spacing: 8) {
                            Image(systemName: "exclamationmark.triangle.fill")
                                .foregroundStyle(PebbleTheme.danger)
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
                        }
                    }
                }
            }
            .formStyle(.grouped)
            .navigationTitle(PebbleI18n.t("guest_title"))
            .pebbleNavTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(PebbleI18n.t("action_close", fallback: "Done")) {
                        dismiss()
                    }
                }
            }
        }
        .pebbleModalSheetFrame(minWidth: 440, idealWidth: 460, minHeight: 520)
        .pebblePresentationDragIndicatorVisible()
        .task {
            await initializeAndPoll()
        }
        .onChange(of: client.guestSession?.expiresAt) { _, _ in
            updateRemainingCountdown()
        }
        .onChange(of: client.guestSession?.inviteUrl) { _, _ in
            refreshCachedQRIfNeeded()
        }
        .onChange(of: client.guestSession?.assistCode) { _, _ in
            refreshCachedQRIfNeeded()
        }
        .onChange(of: client.guestSession?.state) { _, nextState in
            if nextState == .pendingApproval || nextState == .handshaking {
                approvalPermissionMode = client.guestSession?.permissionMode ?? .viewOnly
            }
        }
    }

    // MARK: - Host Tab

    @ViewBuilder
    private var hostTabSections: some View {
        if let session = activeSession {
            if session.isPendingApproval {
                approvalSections(session)
            } else {
                waitingOrActiveSections(session)
            }
        } else if busyAction == "create" {
            Section {
                HStack(spacing: 12) {
                    ProgressView()
                        .controlSize(.small)
                    Text(PebbleI18n.t("guest_create_code"))
                        .font(PebbleTheme.bodyFont())
                        .foregroundStyle(PebbleTheme.textSecondary)
                }
                .frame(maxWidth: .infinity, alignment: .center)
                .padding(.vertical, 24)
            }
        } else {
            Section {
                VStack(spacing: 12) {
                    Text(PebbleI18n.t("guest_share_code_hint"))
                        .font(PebbleTheme.captionFont())
                        .foregroundStyle(PebbleTheme.textSecondary)
                        .multilineTextAlignment(.center)

                    Button {
                        Task { await handleCreateSession() }
                    } label: {
                        Text(PebbleI18n.t("guest_create_code"))
                            .pebbleProminentForeground(disabled: busyAction != nil)
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(PebbleTheme.accent)
                    .controlSize(platformControlSize)
                    .disabled(busyAction != nil)
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, 12)
            }
        }
    }

    @ViewBuilder
    private func waitingOrActiveSections(_ session: GuestSessionResponse) -> some View {
        let payload = qrPayload(for: session)
        let shareURL = URL(string: payload)

        Section {
            VStack(spacing: 14) {
                HStack(spacing: 8) {
                    Label(
                        session.rendezvousConfigured
                            ? PebbleI18n.t("guest_rendezvous_ready", fallback: "Cross-network ready")
                            : PebbleI18n.t("guest_lan_only_ready", fallback: "Local network"),
                        systemImage: session.rendezvousConfigured ? "globe" : "wifi"
                    )
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(session.rendezvousConfigured ? PebbleTheme.success : PebbleTheme.textSecondary)

                    Spacer()

                    Text(GuestCodeFormatter.formatCountdownMMSS(remainingSec))
                        .font(AppFont.mono(.caption, weight: .semibold))
                        .foregroundStyle(remainingSec <= 60 ? PebbleTheme.danger : PebbleTheme.textPrimary)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 3)
                        .background(PebbleTheme.surfaceElevated, in: Capsule())
                }

                if !payload.isEmpty {
                    ZStack {
                        RoundedRectangle(cornerRadius: 16, style: .continuous)
                            .fill(Color.white)
                            .frame(width: 176, height: 176)
                            .shadow(color: .black.opacity(0.14), radius: 8, y: 3)

                        if let cgImage = (cachedQRPayload == payload ? cachedQRImage : nil) {
                            Image(decorative: cgImage, scale: 1.0)
                                .interpolation(.none)
                                .resizable()
                                .scaledToFit()
                                .frame(width: 152, height: 152)
                        } else {
                            Image(systemName: "qrcode")
                                .font(AppFont.font(.hero))
                                .foregroundStyle(Color.black.opacity(0.55))
                        }
                    }
                    .frame(maxWidth: .infinity)
                }

                HStack(spacing: 8) {
                    Text(session.displayCode.isEmpty ? "---------" : session.displayCode)
                        .font(AppFont.mono(.title, weight: .bold))
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .textSelection(.enabled)

                    Button {
                        copyValue(session.displayCode, kind: .code)
                    } label: {
                        Image(systemName: copiedKind == .code ? "checkmark" : "doc.on.doc")
                    }
                    .buttonStyle(.bordered)
                    .controlSize(platformControlSize)
                    .accessibilityLabel(PebbleI18n.t("action_copy", fallback: "Copy"))
                    .disabled(session.displayCode.isEmpty)
                }

                Text(PebbleI18n.t("guest_scan_or_type_hint", fallback: "Scan with your camera or enter the code on another computer."))
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(PebbleTheme.textSecondary)
                    .multilineTextAlignment(.center)

                HStack(spacing: 10) {
                    if !payload.isEmpty {
                        Button {
                            copyValue(payload, kind: .link)
                        } label: {
                            Label(
                                copiedKind == .link
                                    ? PebbleI18n.t("action_copied", fallback: "Copied")
                                    : PebbleI18n.t("guest_copy_link", fallback: "Copy Link"),
                                systemImage: copiedKind == .link ? "checkmark" : "link"
                            )
                            .pebbleProminentForeground(disabled: false)
                            .frame(maxWidth: .infinity)
                        }
                        .buttonStyle(.borderedProminent)
                        .tint(PebbleTheme.accent)
                        .controlSize(platformControlSize)
                    }

                    if let shareURL {
                        ShareLink(item: shareURL) {
                            Label(
                                PebbleI18n.t("guest_share_link", fallback: "Share"),
                                systemImage: "square.and.arrow.up"
                            )
                            .frame(maxWidth: .infinity)
                        }
                        .buttonStyle(.bordered)
                        .controlSize(platformControlSize)
                    }
                }
            }
            .padding(.vertical, 6)
        }

        Section {
            Picker(PebbleI18n.t("guest_permission_label"), selection: $defaultPermissionMode) {
                Text(PebbleI18n.t("guest_perm_view_only", fallback: "View Only")).tag(GuestPermissionMode.viewOnly)
                Text(PebbleI18n.t("guest_perm_full_control", fallback: "Allow Control")).tag(GuestPermissionMode.fullControl)
            }
            .onChange(of: defaultPermissionMode) { _, _ in
                if activeSession?.state == .waiting && busyAction == nil {
                    Task { await handleCreateSession() }
                }
            }

            Picker(PebbleI18n.t("pairing_expires_in", fallback: "Expires in"), selection: $selectedTTL) {
                ForEach(ttlOptions, id: \.value) { option in
                    Text(option.label).tag(option.value)
                }
            }
            .onChange(of: selectedTTL) { _, _ in
                if activeSession?.state == .waiting && busyAction == nil {
                    Task { await handleCreateSession() }
                }
            }

            LabeledContent(PebbleI18n.t("guest_clipboard_guest_to_host")) {
                Image(systemName: "checkmark.shield")
                    .foregroundStyle(PebbleTheme.textSecondary)
            }
        } header: {
            Text(PebbleI18n.t("guest_section_access", fallback: "Access"))
        } footer: {
            Text(PebbleI18n.t("guest_share_code_hint"))
        }

        Section(PebbleI18n.t("guest_section_session", fallback: "Session")) {
            Button {
                Task { await handleCreateSession() }
            } label: {
                Label(
                    PebbleI18n.t("guest_refresh_code", fallback: "Refresh Code"),
                    systemImage: "arrow.clockwise"
                )
            }
            .disabled(busyAction != nil)

            Button(role: .destructive) {
                Task { await handleEndSession() }
            } label: {
                Label(PebbleI18n.t("guest_end_session"), systemImage: "xmark.circle")
            }
            .disabled(busyAction != nil)
        }
    }

    @ViewBuilder
    private func approvalSections(_ session: GuestSessionResponse) -> some View {
        Section {
            VStack(spacing: 8) {
                Text(PebbleI18n.t("guest_approve_code_label", fallback: "Security Verification Code"))
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textSecondary)

                Text(session.displaySAS)
                    .font(AppFont.mono(.hero, weight: .bold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .textSelection(.enabled)
            }
            .frame(maxWidth: .infinity)
            .padding(.vertical, 10)
        } footer: {
            Text(PebbleI18n.t("guest_approve_subtitle", fallback: "Verify that the 6-digit security code matches the guest device."))
        }

        Section(PebbleI18n.t("guest_section_access", fallback: "Access")) {
            Picker(PebbleI18n.t("guest_permission_label"), selection: $approvalPermissionMode) {
                Text(PebbleI18n.t("guest_perm_view_only", fallback: "View Only")).tag(GuestPermissionMode.viewOnly)
                Text(PebbleI18n.t("guest_perm_full_control", fallback: "Allow Control")).tag(GuestPermissionMode.fullControl)
            }
        }

        Section {
            Button {
                Task { await handleApprove() }
            } label: {
                HStack {
                    Spacer()
                    if busyAction == "approve" {
                        ProgressView()
                            .controlSize(.small)
                    } else {
                        Text(PebbleI18n.t("guest_approve_btn", fallback: "Approve"))
                            .fontWeight(.semibold)
                    }
                    Spacer()
                }
                .pebbleProminentForeground(disabled: busyAction != nil)
            }
            .buttonStyle(.borderedProminent)
            .tint(PebbleTheme.accent)
            .controlSize(platformControlSize)
            .disabled(busyAction != nil)

            Button(role: .destructive) {
                Task { await handleReject() }
            } label: {
                HStack {
                    Spacer()
                    Text(PebbleI18n.t("guest_reject_btn", fallback: "Decline"))
                    Spacer()
                }
            }
            .disabled(busyAction != nil)
        }
    }

    // MARK: - Guest Join Tab

    @ViewBuilder
    private var joinTabSections: some View {
        Section {
            TextField(
                PebbleI18n.t("guest_join_placeholder", fallback: "Code or invite link"),
                text: $codeInput
            )
            .font(AppFont.mono(.body, weight: .semibold))
            .pebbleUppercaseCodeTextInput()
            .onSubmit {
                Task { await handleJoin() }
            }
        } header: {
            Text(PebbleI18n.t("guest_share_code_title"))
        } footer: {
            Text(PebbleI18n.t("guest_clipboard_guest_to_host"))
        }

        Section {
            let joinDisabled = busyAction != nil || GuestCodeFormatter.extractJoinCode(from: codeInput).isEmpty
            Button {
                Task { await handleJoin() }
            } label: {
                HStack {
                    Spacer()
                    if busyAction == "join" {
                        ProgressView()
                            .controlSize(.small)
                    } else {
                        Text(PebbleI18n.t("action_connect", fallback: "Connect"))
                            .fontWeight(.semibold)
                    }
                    Spacer()
                }
                .pebbleProminentForeground(disabled: joinDisabled)
            }
            .buttonStyle(.borderedProminent)
            .tint(PebbleTheme.accent)
            .controlSize(platformControlSize)
            .disabled(joinDisabled)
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

    private func refreshCachedQRIfNeeded() {
        guard let session = activeSession else {
            cachedQRImage = nil
            cachedQRPayload = ""
            return
        }
        let payload = qrPayload(for: session)
        guard !payload.isEmpty, payload != cachedQRPayload else { return }
        cachedQRPayload = payload
        cachedQRImage = PebbleQRCodeRenderer.makeCGImage(from: payload)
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

    private func initializeAndPoll() async {
        if selectedTab == .host {
            _ = try? await client.fetchGuestSession()
            updateRemainingCountdown()
            refreshCachedQRIfNeeded()
            if activeSession == nil && !didAttemptAutoCreate {
                didAttemptAutoCreate = true
                await handleCreateSession()
            }
        }
        while !Task.isCancelled {
            updateRemainingCountdown()
            if selectedTab == .host {
                _ = try? await client.fetchGuestSession()
                updateRemainingCountdown()
                refreshCachedQRIfNeeded()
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
            refreshCachedQRIfNeeded()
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
            cachedQRImage = nil
            cachedQRPayload = ""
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
        let normalized = GuestCodeFormatter.extractJoinCode(from: codeInput)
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
            showError(error)
        }
    }
}
