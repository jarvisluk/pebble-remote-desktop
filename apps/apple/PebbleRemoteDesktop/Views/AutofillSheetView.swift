import Combine
import SwiftUI

struct AutofillSheetView: View {
    @EnvironmentObject var client: RemoteClient
    @Environment(\.dismiss) private var dismiss

    @State private var isLoading = false
    @State private var errorMessage: String?

    @State private var focus: FocusContext?
    @State private var isSecureField: Bool = false
    @State private var focusHash: String = ""
    @State private var matchResult: MatchResult?

    @State private var selectedMode: String = "password_only"
    @State private var autoSubmit: Bool = false

    @State private var activeChallenge: FillChallenge?
    @State private var selectedCandidate: FillCandidate?
    @State private var remainingTTL: Int = 0
    @State private var isExecuting: Bool = false
    @State private var executeResult: FillExecuteResult?

    private let timer = Timer.publish(every: 1, on: .main, in: .common).autoconnect()

    private let fillModes: [(id: String, label: String)] = [
        ("password_only", "Password"),
        ("user_pass", "User + Pass"),
        ("user_pass_totp", "User + Pass + TOTP"),
        ("totp_only", "TOTP")
    ]

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 16) {
                    headerCard

                    if let errorMessage, !errorMessage.isEmpty {
                        errorBanner(errorMessage)
                    }

                    if let result = executeResult, result.success {
                        receiptSuccessCard(result)
                    }

                    if let challenge = activeChallenge, let candidate = selectedCandidate {
                        confirmationCard(challenge: challenge, candidate: candidate)
                    } else {
                        if let focus {
                            focusContextCard(focus)
                        }

                        fillOptionsCard

                        if let match = matchResult {
                            candidatesSection(match)
                        } else if !isLoading {
                            emptyProbeCard
                        }
                    }
                }
                .padding(16)
            }
            .background(PebbleTheme.bgPrimary.ignoresSafeArea())
            .navigationTitle("Smart Autofill")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Close") { dismiss() }
                }
            }
        }
        .task {
            await probeAndMatch()
        }
        .onReceive(timer) { _ in
            guard activeChallenge != nil else { return }
            if remainingTTL > 0 {
                remainingTTL -= 1
            }
        }
    }

    // MARK: - Top Header

    private var headerCard: some View {
        HStack(spacing: 12) {
            PebbleMascotView(size: 44, mood: .autofill)

            VStack(alignment: .leading, spacing: 2) {
                Text("Zero-Clipboard Autofill")
                    .font(PebbleTheme.headlineFont(.bold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                Text("Direct HID keystroke injection with live focus verification")
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(PebbleTheme.textSecondary)
            }

            Spacer()

            Button {
                Task { await probeAndMatch() }
            } label: {
                HStack(spacing: 6) {
                    if isLoading {
                        ProgressView()
                            .controlSize(.small)
                    } else {
                        Image(systemName: "scope")
                    }
                    Text("Probe Live Focus")
                        .font(PebbleTheme.captionFont(.semibold))
                }
                .foregroundStyle(PebbleTheme.onAccent)
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(PebbleTheme.accent, in: Capsule())
            }
            .buttonStyle(.plain)
            .disabled(isLoading)
        }
        .padding(14)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
    }

    // MARK: - Focus Context Card

    private func focusContextCard(_ fc: FocusContext) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("LIVE FOCUS CONTEXT")
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textMuted)
                Spacer()
                HStack(spacing: 5) {
                    Image(systemName: isSecureField ? "lock.fill" : "exclamationmark.triangle.fill")
                        .font(.caption2)
                    Text(isSecureField ? "Secure Password Field" : "Non-Secure Field")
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
                focusRow(label: "App", value: fc.app.isEmpty ? "—" : fc.app)
                focusRow(label: "Window", value: fc.windowTitle.isEmpty ? "—" : fc.windowTitle)
                if !fc.url.isEmpty {
                    focusRow(label: "URL", value: fc.url, mono: true)
                }
                focusRow(
                    label: "Focused Role",
                    value: fc.focusedRole.isEmpty ? "Unknown" : fc.focusedRole,
                    mono: true
                )
            }
        }
        .padding(14)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
    }

    private func focusRow(label: String, value: String, mono: Bool = false) -> some View {
        HStack(alignment: .top, spacing: 10) {
            Text(label)
                .font(PebbleTheme.captionFont(.semibold))
                .foregroundStyle(PebbleTheme.textMuted)
                .frame(width: 90, alignment: .leading)
            Text(value)
                .font(mono ? PebbleTheme.monoFont(12) : PebbleTheme.bodyFont())
                .foregroundStyle(PebbleTheme.textPrimary)
                .lineLimit(2)
                .truncationMode(.middle)
            Spacer(minLength: 0)
        }
    }

    // MARK: - Fill Mode & Auto-Submit

    private var fillOptionsCard: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("FILL MODE")
                .font(PebbleTheme.captionFont(.semibold))
                .foregroundStyle(PebbleTheme.textMuted)

            Picker("Fill Mode", selection: $selectedMode) {
                ForEach(fillModes, id: \.id) { mode in
                    Text(mode.label).tag(mode.id)
                }
            }
            .pickerStyle(.segmented)

            Toggle(isOn: $autoSubmit) {
                HStack(spacing: 8) {
                    Image(systemName: "return")
                        .foregroundStyle(PebbleTheme.accent)
                    Text("Auto-Submit (Enter)")
                        .font(PebbleTheme.bodyFont(.medium))
                        .foregroundStyle(PebbleTheme.textPrimary)
                }
            }
            .tint(PebbleTheme.accent)
        }
        .padding(14)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
    }

    // MARK: - Ranked Candidates

    private func candidatesSection(_ match: MatchResult) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("MATCHED CREDENTIALS (\(match.candidates.count))")
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textMuted)
                Spacer()
                if !match.normalizedHost.isEmpty {
                    Text(match.normalizedHost)
                        .font(PebbleTheme.monoFont(11))
                        .foregroundStyle(PebbleTheme.accent)
                }
            }

            if match.ambiguous {
                HStack(spacing: 10) {
                    Image(systemName: "person.2.fill")
                        .foregroundStyle(PebbleTheme.warning)
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Multi-Account Picker Required")
                            .font(PebbleTheme.captionFont(.bold))
                            .foregroundStyle(PebbleTheme.warning)
                        Text("Multiple credentials tied for top match. Explicitly pick the intended account below.")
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
                )
            }

            if match.candidates.isEmpty {
                Text("No matching credentials found in the Vault for this window. Add a credential in the Vault tab or focus a login form and probe again.")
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
                                .font(.system(size: 16, weight: .semibold))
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
                                            .font(PebbleTheme.monoFont(10, weight: .bold))
                                            .foregroundStyle(PebbleTheme.lilacInk)
                                            .padding(.horizontal, 6)
                                            .padding(.vertical, 2)
                                            .background(PebbleTheme.lilac, in: Capsule())
                                    }
                                }

                                if !candidate.item.username.isEmpty {
                                    Text(candidate.item.username)
                                        .font(PebbleTheme.monoFont(12))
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
                                    .font(PebbleTheme.monoFont(13, weight: .bold))
                                    .foregroundStyle(PebbleTheme.accent)
                                Text("score")
                                    .font(.system(size: 10, weight: .medium))
                                    .foregroundStyle(PebbleTheme.textMuted)
                            }
                        }
                        .padding(12)
                        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                        .overlay(
                            RoundedRectangle(cornerRadius: 14, style: .continuous)
                                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                        )
                    }
                    .buttonStyle(.plain)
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
                    Text("Explicit Human Confirmation")
                        .font(PebbleTheme.headlineFont(.bold))
                        .foregroundStyle(PebbleTheme.textPrimary)
                }

                Spacer()

                HStack(spacing: 4) {
                    Image(systemName: "timer")
                    Text("\(remainingTTL)s")
                }
                .font(PebbleTheme.monoFont(12, weight: .bold))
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
                Text("Zero-Clipboard HID Direct Injection")
                    .font(PebbleTheme.captionFont(.bold))
                    .foregroundStyle(PebbleTheme.success)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 7)
            .background(PebbleTheme.success.opacity(0.14), in: Capsule())

            VStack(alignment: .leading, spacing: 6) {
                focusRow(label: "Credential", value: candidate.item.title)
                if !candidate.item.username.isEmpty {
                    focusRow(label: "Account", value: candidate.item.username, mono: true)
                }
                focusRow(label: "Target Node", value: challenge.targetNodeId.isEmpty ? "local" : challenge.targetNodeId, mono: true)
                focusRow(label: "Fill Mode", value: challenge.mode, mono: true)
                focusRow(label: "Focus Hash", value: String(challenge.focusHash.prefix(16)), mono: true)
                focusRow(label: "Auto-Submit", value: autoSubmit ? "Yes (Enter)" : "No")
            }
            .padding(12)
            .background(PebbleTheme.bgSecondary, in: RoundedRectangle(cornerRadius: 12, style: .continuous))

            HStack(spacing: 10) {
                Button {
                    activeChallenge = nil
                    selectedCandidate = nil
                } label: {
                    Text("Cancel")
                        .font(PebbleTheme.bodyFont(.semibold))
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 11)
                        .background(PebbleTheme.surfaceElevated, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                        .overlay(
                            RoundedRectangle(cornerRadius: 12, style: .continuous)
                                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                        )
                }
                .buttonStyle(.plain)

                Button {
                    Task { await confirmAndExecute(challenge: challenge) }
                } label: {
                    HStack(spacing: 6) {
                        if isExecuting {
                            ProgressView()
                                .controlSize(.small)
                        } else {
                            Image(systemName: "checkmark.seal.fill")
                        }
                        Text(remainingTTL == 0 ? "Challenge Expired" : "Confirm & Inject")
                            .font(PebbleTheme.bodyFont(.bold))
                    }
                    .foregroundStyle(PebbleTheme.onAccent)
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 11)
                    .background(
                        remainingTTL == 0 ? PebbleTheme.textMuted : PebbleTheme.accent,
                        in: RoundedRectangle(cornerRadius: 12, style: .continuous)
                    )
                }
                .buttonStyle(.plain)
                .disabled(isExecuting || remainingTTL == 0)
            }
        }
        .padding(16)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.accent.opacity(0.65), lineWidth: 1.2)
        )
    }

    // MARK: - Audit Receipt Success Card

    private func receiptSuccessCard(_ result: FillExecuteResult) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Image(systemName: "checkmark.circle.fill")
                    .font(.title3)
                    .foregroundStyle(PebbleTheme.success)
                Text("Autofill Injected Safely")
                    .font(PebbleTheme.headlineFont(.bold))
                    .foregroundStyle(PebbleTheme.success)
                Spacer()
                if let receipt = result.receipt {
                    Text(receipt.clipboardTouched ? "Clipboard: Touched" : "Clipboard: Untouched")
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
                    Text("Receipt ID: \(receipt.receiptId)")
                        .font(PebbleTheme.monoFont(11))
                        .foregroundStyle(PebbleTheme.textSecondary)
                }
                if !receipt.stepsExecuted.isEmpty {
                    Text("Steps: \(receipt.stepsExecuted.joined(separator: " → "))")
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
        )
    }

    private var emptyProbeCard: some View {
        VStack(spacing: 10) {
            Image(systemName: "scope")
                .font(.title2)
                .foregroundStyle(PebbleTheme.accent)
            Text("Tap “Probe Live Focus” to inspect the active remote window and rank matching Vault credentials.")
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
            let probe = try await client.probeFocus()
            focus = probe.focus
            isSecureField = probe.isSecureField
            focusHash = probe.focusHash

            let matched = try await client.matchAutofill(focus: probe.focus)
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

        if client.remoteSettings.requireBiometricAutofill {
            let authenticated = await BiometricGuard.authenticate(
                reason: "Confirm zero-clipboard autofill injection"
            )
            guard authenticated else {
                errorMessage = "\(BiometricGuard.availableBiometry.displayName) verification cancelled."
                return
            }
        }

        do {
            let res = try await client.executeFill(
                challenge: challenge,
                confirmedBy: "ios-user",
                submit: autoSubmit
            )
            executeResult = res
            if res.success {
                activeChallenge = nil
                selectedCandidate = nil
            } else {
                errorMessage = res.errorMessage ?? "Autofill execution failed"
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}
