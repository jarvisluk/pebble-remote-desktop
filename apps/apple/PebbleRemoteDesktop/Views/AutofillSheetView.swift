import SwiftUI

struct AutofillSheetView: View {
    @EnvironmentObject var client: RemoteClient
    @Environment(\.dismiss) private var dismiss

    @State private var isLoading = false
    @State private var errorMessage: String?

    @State private var focus: FocusContext?
    @State private var isSecureField: Bool = false
    @State private var matchResult: MatchResult?

    @State private var selectedMode: String = "password_only"
    @State private var autoSubmit: Bool = false

    @State private var activeChallenge: FillChallenge?
    @State private var selectedCandidate: FillCandidate?
    @State private var remainingTTL: Int = 0
    @State private var isExecuting: Bool = false
    @State private var executeResult: FillExecuteResult?

    private struct FillModeOption: Identifiable, Equatable {
        let id: String
        let label: String
    }

    private var fillModes: [FillModeOption] {
        [
            FillModeOption(id: "password_only", label: PebbleI18n.t("autofill_mode_password", fallback: "Password")),
            FillModeOption(id: "user_pass", label: PebbleI18n.t("autofill_mode_user_pass", fallback: "User + Pass")),
            FillModeOption(id: "user_pass_totp", label: PebbleI18n.t("autofill_mode_user_pass_totp", fallback: "User + Pass + TOTP")),
            FillModeOption(id: "totp_only", label: PebbleI18n.t("autofill_mode_totp", fallback: "TOTP"))
        ]
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    headerCard
                }

                if let errorMessage, !errorMessage.isEmpty {
                    Section {
                        errorBanner(errorMessage)
                    }
                }

                if let result = executeResult, result.success {
                    Section {
                        receiptSuccessCard(result)
                    }
                }

                if let challenge = activeChallenge, let candidate = selectedCandidate {
                    Section {
                        confirmationCard(challenge: challenge, candidate: candidate)
                    }
                } else {
                    if let focus {
                        Section {
                            focusContextCard(focus)
                        }
                    }

                    Section {
                        fillOptionsCard
                    }

                    if let match = matchResult {
                        Section {
                            candidatesSection(match)
                        }
                    } else if !isLoading {
                        Section {
                            emptyProbeCard
                        }
                    }
                }
            }
            .formStyle(.grouped)
            .navigationTitle(PebbleI18n.t("autofill_title", fallback: "Smart Autofill"))
            .pebbleNavTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(PebbleI18n.t("autofill_close", fallback: "Close")) { dismiss() }
                }
            }
        }
        .pebbleModalSheetFrame(minWidth: 460, idealWidth: 500, minHeight: 460)
        .task {
            await probeAndMatch()
        }
        .task(id: activeChallenge?.id) {
            guard activeChallenge != nil else { return }
            while !Task.isCancelled && remainingTTL > 0 {
                try? await Task.sleep(nanoseconds: 1_000_000_000)
                guard !Task.isCancelled, activeChallenge != nil else { break }
                if remainingTTL > 0 {
                    remainingTTL -= 1
                }
            }
        }
    }

    // MARK: - Top Header

    private var headerCard: some View {
        HStack(spacing: 12) {
            PebbleMascotView(size: 44, mood: .autofill)

            VStack(alignment: .leading, spacing: 2) {
                Text(PebbleI18n.t("autofill_subtitle", fallback: "Zero-Clipboard HID Direct Injection"))
                    .font(PebbleTheme.headlineFont(.bold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                Text(PebbleI18n.t("autofill_subtitle_detail", fallback: "Direct HID keystroke injection with live focus verification"))
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(PebbleTheme.textSecondary)
            }

            Spacer()

            PebblePrimaryButton(
                PebbleI18n.t("autofill_probe_focus", fallback: "Probe Focus"),
                systemImage: "scope",
                isLoading: isLoading
            ) {
                Task { await probeAndMatch() }
            }
        }
        .padding(14)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                .allowsHitTesting(false)
        )
    }

    // MARK: - Focus Context Card

    private func focusContextCard(_ fc: FocusContext) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text(PebbleI18n.t("autofill_live_focus_header", fallback: "LIVE FOCUS CONTEXT"))
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textMuted)
                Spacer()
                HStack(spacing: 5) {
                    Image(systemName: isSecureField ? "lock.fill" : "exclamationmark.triangle.fill")
                        .font(.caption2)
                    Text(isSecureField
                        ? PebbleI18n.t("autofill_secure_password_field", fallback: "Secure Password Field")
                        : PebbleI18n.t("autofill_non_secure_field", fallback: "Non-Secure Field"))
                        .font(PebbleTheme.captionFont(.semibold))
                }
                .foregroundStyle(isSecureField ? PebbleTheme.success : PebbleTheme.warning)
                .padding(.horizontal, 10)
                .padding(.vertical, 4)
                .background(
                    (isSecureField ? PebbleTheme.success : PebbleTheme.warning).opacity(0.16),
                    in: Capsule()
                )
            }

            VStack(alignment: .leading, spacing: 6) {
                focusRow(label: PebbleI18n.t("autofill_label_app", fallback: "App"), value: fc.app.isEmpty ? "—" : fc.app)
                focusRow(label: PebbleI18n.t("autofill_label_window", fallback: "Window"), value: fc.windowTitle.isEmpty ? "—" : fc.windowTitle)
                if !fc.url.isEmpty {
                    focusRow(label: PebbleI18n.t("autofill_label_url", fallback: "URL"), value: fc.url, mono: true)
                }
                focusRow(
                    label: PebbleI18n.t("autofill_label_focused_role", fallback: "Focused Role"),
                    value: fc.focusedRole.isEmpty ? PebbleI18n.t("autofill_unknown", fallback: "Unknown") : fc.focusedRole,
                    mono: true
                )
            }
        }
        .padding(14)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                .allowsHitTesting(false)
        )
    }

    private func focusRow(label: String, value: String, mono: Bool = false) -> some View {
        HStack(alignment: .top, spacing: 10) {
            Text(label)
                .font(PebbleTheme.captionFont(.semibold))
                .foregroundStyle(PebbleTheme.textMuted)
                .frame(minWidth: 88, maxWidth: 124, alignment: .leading)
                .lineLimit(2)
                .minimumScaleFactor(0.85)
            Text(value)
                .font(mono ? AppFont.mono(.caption) : PebbleTheme.bodyFont())
                .foregroundStyle(PebbleTheme.textPrimary)
                .lineLimit(2)
                .truncationMode(.middle)
            Spacer(minLength: 0)
        }
    }

    // MARK: - Fill Mode & Auto-Submit

    private var fillOptionsCard: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(PebbleI18n.t("autofill_fill_mode_upper", fallback: "FILL MODE"))
                .font(PebbleTheme.captionFont(.semibold))
                .foregroundStyle(PebbleTheme.textMuted)

            let currentOption = fillModes.first(where: { $0.id == selectedMode }) ?? fillModes[0]
            PebbleOptionGrid(
                options: fillModes,
                selection: currentOption,
                label: \.label
            ) { mode in
                selectedMode = mode.id
            }

            Toggle(isOn: $autoSubmit) {
                HStack(spacing: 8) {
                    Image(systemName: "return")
                        .foregroundStyle(PebbleTheme.accent)
                    Text(PebbleI18n.t("autofill_auto_submit_enter", fallback: "Auto-Submit (Enter)"))
                        .font(PebbleTheme.bodyFont(.medium))
                        .foregroundStyle(PebbleTheme.textPrimary)
                }
            }
            .tint(PebbleTheme.success)
        }
        .padding(14)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                .allowsHitTesting(false)
        )
    }

    // MARK: - Ranked Candidates

    private func candidatesSection(_ match: MatchResult) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("\(PebbleI18n.t("autofill_matched_credentials_upper", fallback: "MATCHED CREDENTIALS")) (\(match.candidates.count))")
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textMuted)
                Spacer()
                if !match.normalizedHost.isEmpty {
                    Text(match.normalizedHost)
                        .font(AppFont.mono(.caption))
                        .foregroundStyle(PebbleTheme.accent)
                }
            }

            if match.ambiguous {
                HStack(spacing: 10) {
                    Image(systemName: "person.2.fill")
                        .foregroundStyle(PebbleTheme.warning)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(PebbleI18n.t("autofill_multi_account_title", fallback: "Multi-Account Picker Required"))
                            .font(PebbleTheme.captionFont(.bold))
                            .foregroundStyle(PebbleTheme.warning)
                        Text(PebbleI18n.t("autofill_multi_account_desc", fallback: "Multiple credentials tied for top match. Explicitly pick the intended account below."))
                            .font(PebbleTheme.captionFont())
                            .foregroundStyle(PebbleTheme.textSecondary)
                    }
                }
                .padding(12)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(PebbleTheme.warning.opacity(0.14), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 12, style: .continuous)
                        .stroke(PebbleTheme.warning.opacity(0.45), lineWidth: 1)
                        .allowsHitTesting(false)
                )
            }

            if match.candidates.isEmpty {
                Text(PebbleI18n.t("autofill_no_matches_apple", fallback: "No matching credentials found in the Vault for this window. Add a credential in the Vault tab or focus a login form and probe again."))
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(PebbleTheme.textSecondary)
                    .padding(14)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            } else {
                ForEach(match.candidates) { candidate in
                    Button {
                        Task { await requestChallenge(for: candidate) }
                    } label: {
                        HStack(spacing: 12) {
                            Image(systemName: candidate.item.hasTotp ? "key.viewfinder" : "key.fill")
                                .font(AppFont.font(.cardTitle, weight: .semibold))
                                .foregroundStyle(PebbleTheme.accent)
                                .frame(width: 36, height: 36)
                                .background(PebbleTheme.accentSoft, in: RoundedRectangle(cornerRadius: 10, style: .continuous))

                            VStack(alignment: .leading, spacing: 3) {
                                HStack(spacing: 6) {
                                    Text(candidate.item.title.isEmpty ? candidate.item.id : candidate.item.title)
                                        .font(PebbleTheme.bodyFont(.semibold))
                                        .foregroundStyle(PebbleTheme.textPrimary)
                                    if candidate.item.hasTotp {
                                        Text("TOTP")
                                            .font(AppFont.mono(.caption, weight: .bold))
                                            .foregroundStyle(PebbleTheme.lilacInk)
                                            .padding(.horizontal, 6)
                                            .padding(.vertical, 2)
                                            .background(PebbleTheme.lilac, in: Capsule())
                                    }
                                }

                                if !candidate.item.username.isEmpty {
                                    Text(candidate.item.username)
                                        .font(AppFont.mono(.caption))
                                        .foregroundStyle(PebbleTheme.textSecondary)
                                }

                                if !candidate.reason.isEmpty {
                                    Text(candidate.reason)
                                        .font(PebbleTheme.captionFont())
                                        .foregroundStyle(PebbleTheme.textMuted)
                                        .lineLimit(1)
                                }
                            }

                            Spacer()

                            VStack(alignment: .trailing, spacing: 2) {
                                Text("\(candidate.score)")
                                    .font(AppFont.mono(.secondary, weight: .bold))
                                    .foregroundStyle(PebbleTheme.accent)
                                Text(PebbleI18n.t("autofill_score", fallback: "score"))
                                    .font(AppFont.font(.caption, weight: .medium))
                                    .foregroundStyle(PebbleTheme.textMuted)
                            }
                        }
                        .padding(12)
                        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                        .overlay(
                            RoundedRectangle(cornerRadius: 14, style: .continuous)
                                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                                .allowsHitTesting(false)
                        )
                        .contentShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                    }
                    .buttonStyle(PebblePressButtonStyle())
                }
            }
        }
    }

    // MARK: - Explicit Human Confirmation Card

    private func confirmationCard(challenge: FillChallenge, candidate: FillCandidate) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                HStack(spacing: 8) {
                    Image(systemName: "hand.raised.fill")
                        .foregroundStyle(PebbleTheme.warning)
                    Text(PebbleI18n.t("autofill_confirm_header", fallback: "Explicit Human Confirmation"))
                        .font(PebbleTheme.headlineFont(.bold))
                        .foregroundStyle(PebbleTheme.textPrimary)
                }

                Spacer()

                HStack(spacing: 4) {
                    Image(systemName: "timer")
                    Text("\(remainingTTL)s")
                }
                .font(AppFont.mono(.caption, weight: .bold))
                .foregroundStyle(remainingTTL <= 5 ? PebbleTheme.danger : PebbleTheme.warning)
                .padding(.horizontal, 10)
                .padding(.vertical, 4)
                .background(
                    (remainingTTL <= 5 ? PebbleTheme.danger : PebbleTheme.warning).opacity(0.16),
                    in: Capsule()
                )
            }

            // Zero-Clipboard HID Direct Injection badge
            HStack(spacing: 8) {
                Image(systemName: "checkmark.shield.fill")
                    .foregroundStyle(PebbleTheme.success)
                Text(PebbleI18n.t("autofill_subtitle", fallback: "Zero-Clipboard HID Direct Injection"))
                    .font(PebbleTheme.captionFont(.bold))
                    .foregroundStyle(PebbleTheme.success)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 7)
            .background(PebbleTheme.success.opacity(0.14), in: Capsule())

            VStack(alignment: .leading, spacing: 6) {
                focusRow(label: PebbleI18n.t("autofill_label_credential", fallback: "Credential"), value: candidate.item.title)
                if !candidate.item.username.isEmpty {
                    focusRow(label: PebbleI18n.t("autofill_label_account", fallback: "Account"), value: candidate.item.username, mono: true)
                }
                focusRow(label: PebbleI18n.t("autofill_label_target_node", fallback: "Target Node"), value: challenge.targetNodeId.isEmpty ? "local" : challenge.targetNodeId, mono: true)
                focusRow(label: PebbleI18n.t("autofill_label_mode", fallback: "Fill Mode"), value: challenge.mode, mono: true)
                focusRow(label: PebbleI18n.t("autofill_label_focus_hash", fallback: "Focus Hash"), value: String(challenge.focusHash.prefix(16)), mono: true)
                focusRow(label: PebbleI18n.t("autofill_label_auto_submit", fallback: "Auto-Submit"), value: autoSubmit ? PebbleI18n.t("autofill_yes_enter", fallback: "Yes (Enter)") : PebbleI18n.t("autofill_no", fallback: "No"))
            }
            .padding(12)
            .background(PebbleTheme.bgSecondary, in: RoundedRectangle(cornerRadius: 12, style: .continuous))

            HStack(spacing: 10) {
                Button(PebbleI18n.t("autofill_cancel", fallback: "Cancel")) {
                    activeChallenge = nil
                    selectedCandidate = nil
                }
                .buttonStyle(.bordered)
                .buttonBorderShape(.capsule)
                .controlSize(platformControlSize)
                .frame(maxWidth: .infinity, minHeight: platformMinHitTarget)
                .contentShape(Capsule())

                PebblePrimaryButton(
                    remainingTTL == 0
                        ? PebbleI18n.t("autofill_challenge_expired", fallback: "Challenge Expired")
                        : PebbleI18n.t("autofill_confirm_inject", fallback: "Confirm & Inject"),
                    systemImage: "checkmark.seal.fill",
                    isLoading: isExecuting,
                    isDisabled: remainingTTL == 0,
                    fullWidth: true
                ) {
                    Task { await confirmAndExecute(challenge: challenge) }
                }
            }
        }
        .padding(16)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.accent.opacity(0.65), lineWidth: 1.2)
                .allowsHitTesting(false)
        )
    }

    // MARK: - Audit Receipt Success Card

    private func receiptSuccessCard(_ result: FillExecuteResult) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Image(systemName: "checkmark.circle.fill")
                    .font(.title3)
                    .foregroundStyle(PebbleTheme.success)
                Text(PebbleI18n.t("autofill_injected_safely", fallback: "Autofill Injected Safely"))
                    .font(PebbleTheme.headlineFont(.bold))
                    .foregroundStyle(PebbleTheme.success)
                Spacer()
                if let receipt = result.receipt {
                    Text(receipt.clipboardTouched
                        ? PebbleI18n.t("autofill_clipboard_touched", fallback: "Clipboard: Touched")
                        : PebbleI18n.t("autofill_clipboard_untouched", fallback: "Mode: Direct HID"))
                        .font(PebbleTheme.captionFont(.bold))
                        .foregroundStyle(receipt.clipboardTouched ? PebbleTheme.warning : PebbleTheme.success)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 4)
                        .background(
                            (receipt.clipboardTouched ? PebbleTheme.warning : PebbleTheme.success).opacity(0.16),
                            in: Capsule()
                        )
                }
            }

            if let receipt = result.receipt {
                if !receipt.receiptId.isEmpty {
                    Text("\(PebbleI18n.t("autofill_receipt_id", fallback: "Receipt ID")): \(receipt.receiptId)")
                        .font(AppFont.mono(.caption))
                        .foregroundStyle(PebbleTheme.textSecondary)
                }
                if !receipt.stepsExecuted.isEmpty {
                    Text("\(PebbleI18n.t("autofill_steps", fallback: "Steps")): \(receipt.stepsExecuted.joined(separator: " → "))")
                        .font(PebbleTheme.captionFont())
                        .foregroundStyle(PebbleTheme.textSecondary)
                }
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(PebbleTheme.success.opacity(0.12), in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.success.opacity(0.45), lineWidth: 1)
                .allowsHitTesting(false)
        )
    }

    private var emptyProbeCard: some View {
        VStack(spacing: 10) {
            Image(systemName: "scope")
                .font(.title2)
                .foregroundStyle(PebbleTheme.accent)
            Text(PebbleI18n.t("autofill_empty_probe_hint", fallback: "Tap “Probe Live Focus” to inspect the active remote window and rank matching Vault credentials."))
                .font(PebbleTheme.captionFont())
                .foregroundStyle(PebbleTheme.textSecondary)
                .multilineTextAlignment(.center)
        }
        .padding(20)
        .frame(maxWidth: .infinity)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
    }

    private func errorBanner(_ message: String) -> some View {
        HStack(spacing: 8) {
            Image(systemName: "exclamationmark.triangle.fill")
            Text(message)
                .font(PebbleTheme.captionFont())
            Spacer()
        }
        .foregroundStyle(PebbleTheme.danger)
        .padding(12)
        .background(PebbleTheme.danger.opacity(0.14), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
    }

    // MARK: - Actions

    private func probeAndMatch() async {
        isLoading = true
        errorMessage = nil
        activeChallenge = nil
        selectedCandidate = nil
        executeResult = nil
        defer { isLoading = false }

        do {
            // Single round-trip: POST /api/autofill/match probes live focus and ranks credentials atomically.
            let matched = try await client.matchAutofill(focus: nil)
            focus = matched.focus
            isSecureField = matched.isSecureField
            matchResult = matched.match
            if let recommended = matched.match.candidates.first?.recommendedMode, !recommended.isEmpty {
                selectedMode = recommended
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func requestChallenge(for candidate: FillCandidate) async {
        guard let currentFocus = focus else { return }
        errorMessage = nil
        executeResult = nil

        do {
            let modeToUse = selectedMode.isEmpty ? candidate.recommendedMode : selectedMode
            let challenge = try await client.issueChallenge(
                itemId: candidate.item.id,
                mode: modeToUse,
                focus: currentFocus,
                targetNodeId: currentFocus.targetNodeId.isEmpty ? client.hostInfo?.nodeId : currentFocus.targetNodeId
            )
            selectedCandidate = candidate
            activeChallenge = challenge
            remainingTTL = max(1, challenge.ttlSeconds)
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func confirmAndExecute(challenge: FillChallenge) async {
        isExecuting = true
        errorMessage = nil
        defer { isExecuting = false }

        // When executing against the local macOS daemon with server-enforced biometric autofill
        // and our native owner-auth bridge active, the server invokes our own MacOwnerAuthBridge
        // (showing one native Pebble Desktop Touch ID prompt); avoid double-prompting here.
        let delegatedToLocalHostBridge = client.isLocalHostLoopback
            && client.remoteSettings.requireBiometricAutofill
            && platformUsesNativeOwnerAuthBridge()
        if !delegatedToLocalHostBridge && (client.biometricLockEnabled || client.remoteSettings.requireBiometricAutofill) {
            let authenticated = await BiometricGuard.authenticate(
                reason: PebbleI18n.t("autofill_confirm_biometric_reason", fallback: "confirm zero-clipboard autofill injection")
            )
            guard authenticated else {
                errorMessage = PebbleI18n.t("apple_biometric_verification_cancelled", fallback: "Biometric verification cancelled.")
                return
            }
        }

        do {
            let res = try await client.executeFill(
                challenge: challenge,
                confirmedBy: "\(platformOSName)-user",
                submit: autoSubmit
            )
            executeResult = res
            if res.success {
                activeChallenge = nil
                selectedCandidate = nil
            } else {
                errorMessage = res.errorMessage ?? PebbleI18n.t("autofill_execution_failed", fallback: "Autofill execution failed")
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}
