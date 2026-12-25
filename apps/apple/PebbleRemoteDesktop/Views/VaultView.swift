import Combine
import PebbleDesktopKit
import SwiftUI

enum VaultSegment: String, CaseIterable, Hashable {
    case credentials = "Credentials"
    case audit = "Audit"
}

private enum VaultCategoryFilter: String, CaseIterable, Identifiable {
    case all = "All"
    case website = "Website"
    case passkey = "Passkey"
    case osPassword = "OS Password"
    case ssh = "SSH"
    case apiEnv = "API Env"

    var id: String { rawValue }

    var systemImage: String {
        switch self {
        case .all: return "square.grid.2x2"
        case .website: return "globe"
        case .passkey: return "person.badge.key"
        case .osPassword: return "macbook"
        case .ssh: return "terminal"
        case .apiEnv: return "chevron.left.forwardslash.chevron.right"
        }
    }

    func matches(_ item: VaultItem) -> Bool {
        let kind = item.kind.lowercased()
        let sub = item.subtype.lowercased()
        switch self {
        case .all:
            return true
        case .website:
            return (kind == "login" || kind == "website_login") && sub != "os_password" && sub != "os" && sub != "sudo"
        case .passkey:
            return kind == "passkey" || !item.passkeyRpId.isEmpty
        case .osPassword:
            return kind == "os_password" || sub == "os_password" || sub != "api_env" && (sub == "sudo"
                || ((kind == "system" || kind == "system_key") && item.envKeys.isEmpty))
        case .ssh:
            return kind == "ssh" || kind == "ssh_key" || sub == "ssh"
        case .apiEnv:
            return kind == "env" || kind == "api_env" || kind == "api" || kind == "secret"
                || sub == "api_env" || !item.envKeys.isEmpty
        }
    }
}

private enum VaultCreateCategory: String, CaseIterable, Identifiable {
    case websiteLogin = "website_login"
    case osPassword = "os_password"
    case sshKey = "ssh_key"
    case apiEnv = "api_env"

    var id: String { rawValue }

    var label: String {
        switch self {
        case .websiteLogin: return "Website Login"
        case .osPassword: return "OS Password"
        case .sshKey: return "SSH Credential"
        case .apiEnv: return "API Env Secret"
        }
    }

    var wireKind: String {
        switch self {
        case .websiteLogin: return "website_login"
        case .osPassword, .apiEnv: return "system_key"
        case .sshKey: return "ssh_key"
        }
    }

    var wireSubtype: String? {
        switch self {
        case .osPassword: return "os_password"
        case .apiEnv: return "api_env"
        case .websiteLogin, .sshKey: return nil
        }
    }
}

struct VaultView: View {
    @EnvironmentObject var client: RemoteClient
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass
    @Environment(\.scenePhase) private var scenePhase

    @State private var segment: VaultSegment
    @State private var searchText: String = ""
    @State private var selectedCategory: VaultCategoryFilter = .all
    @State private var selectedItemID: String? = nil
    @State private var showAddSheet: Bool = false
    @State private var itemPendingDelete: VaultItem? = nil
    @State private var errorMessage: String?

    @State private var totpByItemID: [String: TOTPCodeResponse] = [:]
    @State private var loadingTOTPIDs: Set<String> = []
    @State private var vaultGate = PebbleVaultAccessGate()
    @State private var isAppActive: Bool = true

    private let totpTimer = Timer.publish(every: 1, on: .main, in: .common).autoconnect()

    private var useWideSplitLayout: Bool {
        platformDefaultWideLayout || horizontalSizeClass == .regular
    }

    private var isVaultAccessLocked: Bool {
        client.biometricLockEnabled && !vaultGate.isUnlocked
    }

    private var selectedItem: VaultItem? {
        guard let id = selectedItemID else { return nil }
        return filteredItems.first(where: { $0.id == id })
    }

    init(initialSegment: VaultSegment = .credentials) {
        _segment = State(initialValue: initialSegment)
    }

    private var trimmedSearch: String {
        searchText.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    }

    private var filteredItems: [VaultItem] {
        client.vaultItems.filter { item in
            guard selectedCategory.matches(item) else { return false }
            if trimmedSearch.isEmpty { return true }
            return item.title.lowercased().contains(trimmedSearch)
                || item.subtitle.lowercased().contains(trimmedSearch)
                || item.username.lowercased().contains(trimmedSearch)
                || item.url.lowercased().contains(trimmedSearch)
                || item.hosts.joined(separator: " ").lowercased().contains(trimmedSearch)
                || item.envKeys.joined(separator: " ").lowercased().contains(trimmedSearch)
        }
    }

    private var filteredAuditEvents: [AuditEvent] {
        let sorted = client.auditEvents.sorted { $0.occurredAt > $1.occurredAt }
        guard !trimmedSearch.isEmpty else { return sorted }
        return sorted.filter { ev in
            ev.action.lowercased().contains(trimmedSearch)
                || ev.outcome.lowercased().contains(trimmedSearch)
                || ev.mode.lowercased().contains(trimmedSearch)
                || ev.reason.lowercased().contains(trimmedSearch)
                || ev.itemId.lowercased().contains(trimmedSearch)
        }
    }

    private var usesToolbarSegmentPicker: Bool {
        platformUsesUnifiedScopeToolbar || useWideSplitLayout
    }

    var body: some View {
        Group {
            if isVaultAccessLocked {
                vaultLockedGateView
            } else if useWideSplitLayout {
                wideContentView
            } else {
                compactListView
            }
        }
        .background((useWideSplitLayout ? platformPaneBackground : PebbleTheme.bgPrimary).ignoresSafeArea())
        .pebbleSearchable(
            text: $searchText,
            prompt: segment == .credentials ? "Search credentials, hosts…" : "Search audit log…"
        )
        .toolbar {
            if usesToolbarSegmentPicker && !isVaultAccessLocked {
                ToolbarItem(placement: .principal) {
                    segmentPicker
                        .frame(minWidth: 220)
                }
            }

            ToolbarItemGroup(placement: platformToolbarTrailingPlacement) {
                if !isVaultAccessLocked {
                    if segment == .credentials {
                        categoryFilterMenu
                        Button {
                            showAddSheet = true
                        } label: {
                            Label("Add Credential", systemImage: "plus")
                        }
                        .accessibilityLabel("Add Credential")
                        .help("Add Credential")
                    } else {
                        Button {
                            Task { await reloadVault() }
                        } label: {
                            Label("Refresh Audit Log", systemImage: "arrow.clockwise")
                        }
                        .accessibilityLabel("Refresh Audit Log")
                        .help("Refresh Audit Log")
                    }
                }
            }
        }
        .navigationDestination(for: VaultItem.self) { item in
            VaultItemDetailView(item: item)
                .environmentObject(client)
        }
        .sheet(isPresented: $showAddSheet) {
            AddCredentialSheetView(defaultCategory: defaultCreateCategory) { request in
                _ = try await client.createVaultItem(request)
            }
            .pebblePresentationDragIndicatorVisible()
        }
        .task(id: client.hostURLString) {
            #if DEBUG
            if AppShowcaseFixtures.isActive {
                if totpByItemID.isEmpty {
                    totpByItemID = AppShowcaseFixtures.totpFixtures()
                }
                return
            }
            #endif
            syncVaultLockState()
            guard !isVaultAccessLocked else { return }
            await reloadVault()
            ensureValidSelection()
        }
        .onAppear {
            #if DEBUG
            if AppShowcaseFixtures.isActive {
                if totpByItemID.isEmpty {
                    totpByItemID = AppShowcaseFixtures.totpFixtures()
                }
                return
            }
            #endif
            syncVaultLockState()
            ensureValidSelection()
            guard !isVaultAccessLocked else { return }
            Task {
                await reloadVault()
                ensureValidSelection()
            }
        }
        .onChange(of: client.vaultItems.count) { _, _ in
            ensureValidSelection()
        }
        .onChange(of: selectedCategory) { _, _ in
            ensureValidSelection()
        }
        .onChange(of: searchText) { _, _ in
            ensureValidSelection()
        }
        .onReceive(client.$biometricLockEnabled.removeDuplicates()) { enabled in
            vaultGate.syncLockState(
                lockEnabled: enabled,
                isSessionUnlocked: BiometricGuard.isSessionUnlocked
            )
            if !enabled || BiometricGuard.isSessionUnlocked {
                Task { await reloadVault() }
            }
        }
        .onReceive(NotificationCenter.default.publisher(for: platformAppWillResignActiveNotification)) { _ in
            guard client.biometricLockEnabled,
                  !vaultGate.isAuthenticating,
                  !BiometricGuard.isAuthenticating else { return }
            isAppActive = false
            BiometricGuard.invalidateSession()
            vaultGate.handleWillResignActive()
        }
        .onReceive(NotificationCenter.default.publisher(for: platformAppDidBecomeActiveNotification)) { _ in
            isAppActive = true
            syncVaultLockState()
        }
        .task(id: "\(isVaultAccessLocked)|\(scenePhase == .active)|\(isAppActive)") {
            #if DEBUG
            if AppShowcaseFixtures.isActive { return }
            #endif
            guard isVaultAccessLocked, scenePhase == .active, isAppActive else { return }
            await autoUnlockVaultAccessIfNeeded()
        }
        .onReceive(client.$connectionState.removeDuplicates()) { state in
            if state == .connected && !isVaultAccessLocked {
                Task { await reloadVault() }
            }
        }
        .onReceive(totpTimer) { _ in
            tickTOTPCodes()
        }
        .alert(
            "Delete Credential?",
            isPresented: Binding(
                get: { itemPendingDelete != nil },
                set: { if !$0 { itemPendingDelete = nil } }
            ),
            presenting: itemPendingDelete
        ) { item in
            Button("Cancel", role: .cancel) {
                itemPendingDelete = nil
            }
            Button("Delete", role: .destructive) {
                let target = item
                itemPendingDelete = nil
                Task { await deleteItem(target) }
            }
        } message: { item in
            let displayTitle = item.title.isEmpty ? item.id : item.title
            Text("Are you sure you want to permanently delete \"\(displayTitle)\"? This action cannot be undone.")
        }
    }

    private func syncVaultLockState() {
        vaultGate.syncLockState(
            lockEnabled: client.biometricLockEnabled,
            isSessionUnlocked: BiometricGuard.isSessionUnlocked
        )
    }

    private var segmentPicker: some View {
        Picker("View", selection: $segment) {
            ForEach(VaultSegment.allCases, id: \.self) { seg in
                Text(segmentTitle(seg)).tag(seg)
            }
        }
        .labelsHidden()
        .pickerStyle(.segmented)
        .accessibilityLabel("Vault section")
    }

    private func errorBannerRow(_ message: String) -> some View {
        HStack(spacing: 8) {
            Image(systemName: "exclamationmark.triangle.fill")
                .foregroundStyle(PebbleTheme.danger)
            Text(message)
                .font(.footnote)
                .foregroundStyle(PebbleTheme.danger)
            Spacer()
            Button {
                self.errorMessage = nil
            } label: {
                Image(systemName: "xmark")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.secondary)
            }
            .buttonStyle(.borderless)
            .accessibilityLabel("Dismiss error")
        }
    }

    private var compactListView: some View {
        List {
            Section {
                segmentPicker
                    .listRowInsets(EdgeInsets(top: 4, leading: 0, bottom: 4, trailing: 0))
                    .listRowBackground(Color.clear)
                    .listRowSeparator(.hidden)
            }

            if let errorMessage, !errorMessage.isEmpty {
                Section {
                    errorBannerRow(errorMessage)
                        .listRowBackground(PebbleTheme.surfaceCard)
                }
            }

            if segment == .credentials {
                if filteredItems.isEmpty {
                    Section {
                        credentialsEmptyView
                            .frame(minHeight: 280)
                            .listRowInsets(EdgeInsets(top: 12, leading: 0, bottom: 12, trailing: 0))
                            .listRowBackground(Color.clear)
                            .listRowSeparator(.hidden)
                    }
                } else {
                    credentialsListSection
                }
            } else {
                if filteredAuditEvents.isEmpty {
                    Section {
                        auditEmptyView
                            .frame(minHeight: 280)
                            .listRowInsets(EdgeInsets(top: 12, leading: 0, bottom: 12, trailing: 0))
                            .listRowBackground(Color.clear)
                            .listRowSeparator(.hidden)
                    }
                } else {
                    auditListSection
                }
            }
        }
        .pebbleGroupedListStyle()
        .scrollDismissesKeyboard(.interactively)
        .refreshable {
            await reloadVault()
        }
    }

    private var wideContentView: some View {
        VStack(spacing: 0) {
            if let errorMessage, !errorMessage.isEmpty {
                errorBannerRow(errorMessage)
                    .padding(.horizontal, 16)
                    .padding(.vertical, 8)
            }

            if segment == .credentials {
                if filteredItems.isEmpty {
                    credentialsEmptyView
                } else {
                    credentialsMasterDetailView
                }
            } else {
                if filteredAuditEvents.isEmpty {
                    auditEmptyView
                } else {
                    Form {
                        auditListSection
                    }
                    .formStyle(.grouped)
                    .refreshable {
                        await reloadVault()
                    }
                }
            }
        }
    }

    private func ensureValidSelection() {
        guard useWideSplitLayout else { return }
        if let id = selectedItemID, filteredItems.contains(where: { $0.id == id }) {
            return
        }
        selectedItemID = filteredItems.first?.id
    }

    private func autoUnlockVaultAccessIfNeeded() async {
        let result = await vaultGate.autoUnlockIfNeeded(
            reason: PebbleI18n.t("apple_biometric_reason", fallback: "unlock Vault credentials"),
            lockEnabled: client.biometricLockEnabled,
            isSessionUnlocked: BiometricGuard.isSessionUnlocked,
            cancelledMessage: PebbleI18n.t("apple_biometric_verification_cancelled", fallback: "Biometric verification cancelled."),
            authenticate: { reason in
                await BiometricGuard.authenticate(reason: reason)
            }
        )
        if result == .unlocked {
            await reloadVault()
            ensureValidSelection()
        }
    }

    private func unlockVaultAccess() async {
        let result = await vaultGate.unlock(
            reason: PebbleI18n.t("apple_biometric_reason", fallback: "unlock Vault credentials"),
            lockEnabled: client.biometricLockEnabled,
            isSessionUnlocked: BiometricGuard.isSessionUnlocked,
            cancelledMessage: PebbleI18n.t("apple_biometric_verification_cancelled", fallback: "Biometric verification cancelled."),
            authenticate: { reason in
                await BiometricGuard.authenticate(reason: reason)
            }
        )
        if result == .unlocked {
            await reloadVault()
            ensureValidSelection()
        }
    }

    private var vaultLockedGateView: some View {
        let biometry = BiometricGuard.availableBiometry
        return VStack(spacing: 14) {
            Spacer()
            Image(systemName: biometry.systemImage)
                .font(AppFont.font(.hero, weight: .medium))
                .foregroundStyle(PebbleTheme.accent)
                .accessibilityHidden(true)

            Text("Vault Locked")
                .font(.title3.weight(.semibold))
                .foregroundStyle(PebbleTheme.textPrimary)

            Text("Verify your identity with \(biometry.displayName) or your device passcode before viewing or managing Vault credentials.")
                .font(.footnote)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .frame(maxWidth: 340)

            if let error = vaultGate.authError, !error.isEmpty {
                Text(error)
                    .font(.caption)
                    .foregroundStyle(PebbleTheme.danger)
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: 340)
            }

            Button {
                Task { await unlockVaultAccess() }
            } label: {
                Label(
                    vaultGate.hasAttemptedVerification
                        ? "Retry with \(biometry.displayName)"
                        : "Unlock with \(biometry.displayName)",
                    systemImage: biometry.systemImage
                )
                .foregroundStyle(PebbleTheme.onAccent)
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.large)
            .tint(PebbleTheme.accent)
            .disabled(vaultGate.isAuthenticating)
            Spacer()
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .padding(.horizontal, 24)
    }

    private var defaultCreateCategory: VaultCreateCategory {
        switch selectedCategory {
        case .osPassword: return .osPassword
        case .ssh: return .sshKey
        case .apiEnv: return .apiEnv
        case .all, .website, .passkey: return .websiteLogin
        }
    }

    private func segmentTitle(_ seg: VaultSegment) -> String {
        switch seg {
        case .credentials:
            return client.vaultItems.isEmpty ? "Credentials" : "Credentials (\(client.vaultItems.count))"
        case .audit:
            return client.auditEvents.isEmpty ? "Audit" : "Audit (\(client.auditEvents.count))"
        }
    }

    private var categoryFilterMenu: some View {
        Menu {
            Picker("Category", selection: $selectedCategory) {
                ForEach(VaultCategoryFilter.allCases) { category in
                    let count = client.vaultItems.filter { category.matches($0) }.count
                    Label("\(category.rawValue) (\(count))", systemImage: category.systemImage)
                        .tag(category)
                }
            }
        } label: {
            Image(
                systemName: selectedCategory == .all
                    ? "line.3.horizontal.decrease.circle"
                    : "line.3.horizontal.decrease.circle.fill"
            )
            .foregroundStyle(selectedCategory == .all ? PebbleTheme.textPrimary : PebbleTheme.accent)
        }
        .accessibilityLabel("Filter by Category")
    }

    // MARK: - Credentials Views

    @ViewBuilder
    private var credentialsEmptyView: some View {
        Group {
            if client.vaultItems.isEmpty {
                ContentUnavailableView {
                    Label("Vault is Empty", systemImage: "key.horizontal")
                } description: {
                    Text(PebbleI18n.t("vault_encrypted_hid_hint", fallback: "Credentials stay encrypted on the host and type directly via native HID."))
                } actions: {
                    Button {
                        showAddSheet = true
                    } label: {
                        Label("Add Credential", systemImage: "plus")
                            .foregroundStyle(PebbleTheme.onAccent)
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.regular)
                    .tint(PebbleTheme.accent)
                }
            } else {
                ContentUnavailableView {
                    Label("No Matching Credentials", systemImage: "magnifyingglass")
                } description: {
                    Text("Try a different search term or reset the category filter.")
                } actions: {
                    Button("Reset Filters") {
                        searchText = ""
                        selectedCategory = .all
                    }
                    .buttonStyle(.bordered)
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var credentialsMasterDetailView: some View {
        PebbleMasterDetailContainer(
            masterMinWidth: 270,
            masterIdealWidth: 320,
            masterMaxWidth: 400
        ) {
            VStack(spacing: 0) {
                if selectedCategory != .all {
                    HStack(spacing: 8) {
                        Label(selectedCategory.rawValue, systemImage: selectedCategory.systemImage)
                            .font(AppFont.font(.caption, weight: .semibold))
                            .foregroundStyle(PebbleTheme.textSecondary)
                        Text("· \(filteredItems.count)")
                            .font(AppFont.font(.caption))
                            .foregroundStyle(PebbleTheme.textMuted)
                            .monospacedDigit()
                        Spacer()
                        Button("Show All") {
                            selectedCategory = .all
                        }
                        .font(AppFont.font(.caption, weight: .semibold))
                        .buttonStyle(.borderless)
                    }
                    .padding(.horizontal, 14)
                    .padding(.vertical, 8)

                    Divider()
                }

                ScrollView {
                    LazyVStack(spacing: 2) {
                        ForEach(filteredItems) { item in
                            masterCredentialRow(item)
                        }
                    }
                    .padding(.horizontal, 8)
                    .padding(.vertical, 8)
                }

                Divider()

                HStack(spacing: 6) {
                    Image(systemName: "lock.shield")
                        .font(AppFont.font(.caption))
                        .foregroundStyle(PebbleTheme.textMuted)
                    Text("\(filteredItems.count) \(filteredItems.count == 1 ? "credential" : "credentials") · Encrypted on host")
                        .font(AppFont.font(.caption))
                        .foregroundStyle(PebbleTheme.textMuted)
                        .lineLimit(1)
                    Spacer()
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 7)
            }
            .background(PebbleTheme.bgSecondary)
        } detail: {
            Group {
                if let item = selectedItem {
                    VaultItemDetailView(item: item, embedded: true)
                        .id(item.id)
                        .environmentObject(client)
                } else {
                    ContentUnavailableView {
                        Label("Select a Credential", systemImage: "key.horizontal")
                    } description: {
                        Text("Choose an item from the list to inspect details or reveal secrets.")
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(platformPaneBackground)
                }
            }
        }
    }

    private func masterCredentialRow(_ item: VaultItem) -> some View {
        let isSelected = selectedItemID == item.id
        let subtitleLine = compactSubtitle(for: item)

        return Button {
            selectedItemID = item.id
        } label: {
            HStack(spacing: 10) {
                Image(systemName: iconForItem(item))
                    .font(AppFont.font(.secondary, weight: .medium))
                    .foregroundStyle(isSelected ? PebbleTheme.textPrimary : PebbleTheme.textSecondary)
                    .frame(width: 28, height: 28)
                    .background(
                        isSelected ? PebbleTheme.surfaceElevated : PebbleTheme.accentSoft.opacity(0.65),
                        in: RoundedRectangle(cornerRadius: 7, style: .continuous)
                    )

                VStack(alignment: .leading, spacing: 2) {
                    Text(item.title.isEmpty ? item.id : item.title)
                        .font(AppFont.font(.body, weight: isSelected ? .semibold : .medium))
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .lineLimit(1)

                    if !subtitleLine.isEmpty {
                        Text(subtitleLine)
                            .font(AppFont.font(.caption))
                            .foregroundStyle(isSelected ? PebbleTheme.textSecondary : PebbleTheme.textMuted)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                }

                Spacer(minLength: 4)

                Text(categoryBadgeLabel(for: item))
                    .font(AppFont.font(.caption, weight: .medium))
                    .foregroundStyle(PebbleTheme.textMuted)
                    .lineLimit(1)
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
            .contentShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
        }
        .buttonStyle(PebbleListRowButtonStyle(selected: isSelected, cornerRadius: 8))
        .accessibilityAddTraits(isSelected ? .isSelected : [])
        .contextMenu {
            if item.hasTotp {
                Button {
                    Task { await loadTOTP(for: item.id) }
                } label: {
                    Label(
                        totpByItemID[item.id] == nil ? "Reveal Live TOTP" : "Refresh TOTP",
                        systemImage: "clock.badge.checkmark"
                    )
                }
                Divider()
            }
            Button(role: .destructive) {
                itemPendingDelete = item
            } label: {
                Label("Delete Credential", systemImage: "trash")
            }
        }
    }

    private func compactSubtitle(for item: VaultItem) -> String {
        let primary = item.username.isEmpty ? item.subtitle : item.username
        let secondary = secondaryMetadata(for: item)
        if !primary.isEmpty {
            return primary
        }
        return secondary
    }

    private var credentialsListSection: some View {
        Section {
            ForEach(filteredItems) { item in
                NavigationLink(value: item) {
                    vaultItemRow(item)
                }
                .listRowBackground(PebbleTheme.surfaceCard)
                .swipeActions(edge: .trailing, allowsFullSwipe: false) {
                    Button {
                        itemPendingDelete = item
                    } label: {
                        Label("Delete", systemImage: "trash")
                    }
                    .tint(PebbleTheme.danger)
                }
                .contextMenu {
                    if item.hasTotp {
                        Button {
                            Task { await loadTOTP(for: item.id) }
                        } label: {
                            Label(
                                totpByItemID[item.id] == nil ? "Reveal Live TOTP" : "Refresh TOTP",
                                systemImage: "clock.badge.checkmark"
                            )
                        }
                        Divider()
                    }
                    Button(role: .destructive) {
                        itemPendingDelete = item
                    } label: {
                        Label("Delete Credential", systemImage: "trash")
                    }
                }
            }
        } header: {
            HStack {
                if selectedCategory == .all {
                    Text("\(filteredItems.count) \(filteredItems.count == 1 ? "Credential" : "Credentials")")
                } else {
                    Text("\(selectedCategory.rawValue) · \(filteredItems.count)")
                }
                Spacer()
                if selectedCategory != .all {
                    Button("Show All") {
                        selectedCategory = .all
                    }
                    .font(.caption.weight(.semibold))
                    .textCase(nil)
                }
            }
        } footer: {
            Text(PebbleI18n.t("vault_encrypted_hid_hint", fallback: "Credentials stay encrypted on the host and type directly via native HID."))
        }
    }

    private func vaultItemRow(_ item: VaultItem) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 12) {
                Image(systemName: iconForItem(item))
                    .font(AppFont.font(.cardTitle, weight: .semibold))
                    .foregroundStyle(PebbleTheme.accent)
                    .frame(width: 36, height: 36)
                    .background(PebbleTheme.accentSoft, in: RoundedRectangle(cornerRadius: 9, style: .continuous))

                VStack(alignment: .leading, spacing: 2) {
                    Text(item.title.isEmpty ? item.id : item.title)
                        .font(.body.weight(.semibold))
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .lineLimit(1)

                    let primaryDetail = item.username.isEmpty ? item.subtitle : item.username
                    if !primaryDetail.isEmpty {
                        Text(primaryDetail)
                            .font(.subheadline.monospaced())
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }

                    let secondaryDetail = secondaryMetadata(for: item)
                    if !secondaryDetail.isEmpty {
                        Text(secondaryDetail)
                            .font(.caption)
                            .foregroundStyle(PebbleTheme.textMuted)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                }

                Spacer(minLength: 8)

                Text(categoryBadgeLabel(for: item))
                    .font(.caption2.weight(.semibold))
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
                    .background(PebbleTheme.surfaceElevated, in: Capsule())
            }

            if item.hasTotp {
                totpRow(for: item)
            }
        }
        .padding(.vertical, 4)
    }

    private func totpRow(for item: VaultItem) -> some View {
        HStack(spacing: 10) {
            if let totp = totpByItemID[item.id] {
                let period = max(1, totp.period)
                let progress = Double(max(0, totp.remainingSec)) / Double(period)

                ZStack {
                    Circle()
                        .stroke(PebbleTheme.borderSubtle, lineWidth: 2.5)
                    Circle()
                        .trim(from: 0, to: progress)
                        .stroke(
                            totp.remainingSec <= 5 ? PebbleTheme.danger : PebbleTheme.accent,
                            style: StrokeStyle(lineWidth: 2.5, lineCap: .round)
                        )
                        .rotationEffect(.degrees(-90))
                    Text("\(totp.remainingSec)")
                        .font(AppFont.mono(.caption, weight: .bold))
                        .foregroundStyle(.secondary)
                        .pebbleNumericTransition()
                }
                .frame(width: 24, height: 24)
                .animation(PebbleMotion.resolved(PebbleMotion.view, reduceMotion: reduceMotion), value: totp.remainingSec)

                Text(formattedTOTP(totp.code))
                    .font(AppFont.mono(.cardTitle, weight: .bold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .tracking(2)
                    .pebbleNumericTransition()
                    .animation(PebbleMotion.resolved(PebbleMotion.view, reduceMotion: reduceMotion), value: totp.code)

                Spacer()

                Button {
                    Task { await loadTOTP(for: item.id) }
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.caption.weight(.semibold))
                }
                .buttonStyle(.borderless)
                .tint(PebbleTheme.accent)
                .accessibilityLabel("Refresh TOTP")
            } else {
                Button {
                    Task { await loadTOTP(for: item.id) }
                } label: {
                    HStack(spacing: 6) {
                        if loadingTOTPIDs.contains(item.id) {
                            ProgressView()
                                .controlSize(.small)
                        } else {
                            Image(systemName: "clock.badge.checkmark")
                        }
                        Text("Reveal Live TOTP")
                    }
                    .font(.caption.weight(.semibold))
                }
                .buttonStyle(.bordered)
                .controlSize(platformControlSize)
                .tint(PebbleTheme.accent)

                Spacer()
            }
        }
        .padding(.leading, 48)
    }

    // MARK: - Audit Log Views

    private var auditEmptyView: some View {
        ContentUnavailableView {
            Label(
                client.auditEvents.isEmpty ? "No Audit Events Yet" : "No Matching Events",
                systemImage: "checkmark.shield"
            )
        } description: {
            Text(
                client.auditEvents.isEmpty
                    ? "Every autofill challenge, completion, or security abort is recorded here."
                    : "Try clearing your search query."
            )
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var auditListSection: some View {
        Section {
            ForEach(filteredAuditEvents) { event in
                auditEventRow(event)
            }
        } header: {
            Text("\(filteredAuditEvents.count) \(filteredAuditEvents.count == 1 ? "Event" : "Events")")
        }
    }

    private func auditEventRow(_ event: AuditEvent) -> some View {
        let lower = event.outcome.lowercased()
        let isSuccess = lower == "success" || lower == "ok" || lower == "allowed" || lower.contains("complete")
        let outcomeColor = isSuccess ? PebbleTheme.success : PebbleTheme.warning
        let clipColor = event.clipboardTouched ? PebbleTheme.warning : PebbleTheme.success

        return VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                Text(event.action.isEmpty ? "autofill" : event.action)
                    .font(.body.weight(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)

                Text(event.outcome.isEmpty ? "RECORDED" : event.outcome.uppercased())
                    .font(AppFont.mono(.caption, weight: .bold))
                    .foregroundStyle(outcomeColor)
                    .padding(.horizontal, 7)
                    .padding(.vertical, 2)
                    .background(outcomeColor.opacity(0.16), in: Capsule())

                Spacer(minLength: 4)

                Label(
                    event.clipboardTouched ? "Clipboard Touched" : "Clipboard Clean",
                    systemImage: event.clipboardTouched ? "doc.on.clipboard.fill" : "checkmark.shield.fill"
                )
                .font(.caption2.weight(.semibold))
                .foregroundStyle(clipColor)
            }

            HStack(spacing: 10) {
                if !event.mode.isEmpty {
                    Text("Mode: \(event.mode)")
                        .font(.caption.monospaced())
                        .foregroundStyle(.secondary)
                }
                if !event.itemId.isEmpty {
                    Text("Item: \(event.itemId)")
                        .font(.caption.monospaced())
                        .foregroundStyle(PebbleTheme.textMuted)
                        .lineLimit(1)
                }
            }

            if !event.reason.isEmpty {
                Text(event.reason)
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }

            if !event.occurredAt.isEmpty {
                Text(event.occurredAt.prefix(19).replacingOccurrences(of: "T", with: " "))
                    .font(.caption2.monospaced())
                    .foregroundStyle(PebbleTheme.textMuted)
            }
        }
        .padding(.vertical, 4)
    }

    // MARK: - Helpers

    private func reloadVault() async {
        await client.refreshVault()
        await client.refreshAudit()
    }

    private func iconForItem(_ item: VaultItem) -> String {
        let sub = item.subtype.lowercased()
        if sub == "api_env" || !item.envKeys.isEmpty {
            return "chevron.left.forwardslash.chevron.right"
        }
        switch item.kind.lowercased() {
        case "ssh", "ssh_key": return "terminal.fill"
        case "env", "api_env", "api": return "chevron.left.forwardslash.chevron.right"
        case "os_password", "system", "system_key": return "macbook"
        case "payment_card": return "creditcard.fill"
        case "bank_account": return "building.columns.fill"
        case "billing_address": return "house.fill"
        default: return "globe"
        }
    }

    private func categoryBadgeLabel(for item: VaultItem) -> String {
        let sub = item.subtype.lowercased()
        if sub == "api_env" || !item.envKeys.isEmpty {
            return "API Env"
        }
        if sub == "os_password" || sub == "sudo" {
            return "OS"
        }
        switch item.kind.lowercased() {
        case "ssh", "ssh_key": return "SSH"
        case "website_login", "login": return "Website"
        case "system_key", "system", "os_password": return "System"
        case "payment_card": return "Card"
        case "bank_account": return "Bank"
        case "billing_address": return "Address"
        default: return item.subtype.isEmpty ? (item.kind.isEmpty ? "Secret" : item.kind) : item.subtype
        }
    }

    private func secondaryMetadata(for item: VaultItem) -> String {
        if !item.cardLast4.isEmpty {
            let parts = [item.cardBrand, "•••• \(item.cardLast4)"].filter { !$0.isEmpty }
            return parts.joined(separator: " · ")
        }
        if !item.accountLast4.isEmpty {
            let parts = [item.bankName, "•••• \(item.accountLast4)"].filter { !$0.isEmpty }
            return parts.joined(separator: " · ")
        }
        if !item.addrCitySummary.isEmpty {
            return [item.addrLabel, item.addrCitySummary].filter { !$0.isEmpty }.joined(separator: " · ")
        }
        if !item.hosts.isEmpty {
            return item.hosts.joined(separator: ", ")
        }
        if !item.url.isEmpty {
            return item.url
        }
        if !item.username.isEmpty && !item.subtitle.isEmpty && item.subtitle != item.username {
            return item.subtitle
        }
        return ""
    }

    private func formattedTOTP(_ code: String) -> String {
        guard code.count == 6 else { return code }
        return "\(code.prefix(3)) \(code.suffix(3))"
    }

    private func loadTOTP(for itemID: String) async {
        #if DEBUG
        if AppShowcaseFixtures.isActive, let fixture = AppShowcaseFixtures.totpFixtures()[itemID] {
            totpByItemID[itemID] = fixture
            return
        }
        #endif
        loadingTOTPIDs.insert(itemID)
        defer { loadingTOTPIDs.remove(itemID) }
        do {
            let resp = try await client.fetchTOTP(id: itemID)
            totpByItemID[itemID] = resp
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func tickTOTPCodes() {
        var expiredIDs: [String] = []
        for (id, var resp) in totpByItemID {
            if resp.remainingSec > 1 {
                resp.remainingSec -= 1
                totpByItemID[id] = resp
            } else {
                expiredIDs.append(id)
            }
        }
        for id in expiredIDs {
            Task { await loadTOTP(for: id) }
        }
    }

    private func deleteItem(_ item: VaultItem) async {
        do {
            try await client.deleteVaultItem(id: item.id)
            totpByItemID.removeValue(forKey: item.id)
            if selectedItemID == item.id {
                selectedItemID = nil
                ensureValidSelection()
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}

// MARK: - Add Credential Native Form Sheet

private struct AddCredentialSheetView: View {
    @Environment(\.dismiss) private var dismiss

    var defaultCategory: VaultCreateCategory = .websiteLogin
    var onSave: (VaultCreateRequest) async throws -> Void

    @State private var category: VaultCreateCategory = .websiteLogin
    @State private var title: String = ""
    @State private var username: String = ""
    @State private var password: String = ""
    @State private var url: String = ""
    @State private var hostsCSV: String = ""
    @State private var totpSecret: String = ""
    @State private var isSaving: Bool = false
    @State private var errorMessage: String?

    var body: some View {
        NavigationStack {
            Form {
                Section("Category") {
                    Picker("Type", selection: $category) {
                        ForEach(VaultCreateCategory.allCases) { cat in
                            Text(cat.label).tag(cat)
                        }
                    }
                }

                Section("Details") {
                    TextField("Title (e.g. GitHub Personal)", text: $title)

                    if category != .apiEnv {
                        TextField("Username / Email", text: $username)
                            .pebbleNoAutocap()
                    }

                    SecureField(
                        category == .apiEnv ? "Secret / Token Value" : "Password / Secret",
                        text: $password
                    )

                    if category == .websiteLogin {
                        TextField("URL (https://...)", text: $url)
                            .pebbleURLInputSemantics()
                    }

                    if category == .sshKey || category == .osPassword || category == .websiteLogin {
                        TextField("Hosts (comma-separated, optional)", text: $hostsCSV)
                            .pebbleNoAutocap()
                    }
                }

                if category == .websiteLogin {
                    Section {
                        SecureField("Base32 TOTP Secret or otpauth:// URI", text: $totpSecret)
                            .pebbleNoAutocap()
                    } header: {
                        Text("2FA / TOTP (Optional)")
                    } footer: {
                        Text(PebbleI18n.t("vault_totp_direct_hint", fallback: "Codes are generated on the host and typed directly."))
                    }
                }

                if let errorMessage, !errorMessage.isEmpty {
                    Section {
                        Label(errorMessage, systemImage: "exclamationmark.triangle.fill")
                            .foregroundStyle(PebbleTheme.danger)
                    }
                }
            }
            .formStyle(.grouped)
            .navigationTitle("Add Credential")
            .pebbleNavTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(isSaving ? "Saving…" : "Save") {
                        Task { await save() }
                    }
                    .disabled(isSaving || title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
            .onAppear {
                category = defaultCategory
            }
        }
    }

    private func save() async {
        isSaving = true
        errorMessage = nil
        defer { isSaving = false }

        let parsedHosts = hostsCSV
            .split(separator: ",")
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }

        let req = VaultCreateRequest(
            kind: category.wireKind,
            subtype: category.wireSubtype,
            title: title.trimmingCharacters(in: .whitespacesAndNewlines),
            username: username.isEmpty ? nil : username,
            password: password.isEmpty ? nil : password,
            url: url.isEmpty ? nil : url,
            hosts: parsedHosts,
            targetNodeId: nil,
            totpSecret: totpSecret.isEmpty ? nil : totpSecret
        )

        do {
            try await onSave(req)
            dismiss()
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}

// MARK: - Vault Item Detail & Secret Reveal View

struct VaultItemDetailView: View {
    @EnvironmentObject var client: RemoteClient
    @Environment(\.dismiss) private var dismiss
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    let item: VaultItem
    var embedded: Bool = false

    @State private var revealed: VaultRevealedItem? = nil
    @State private var isLoading: Bool = false
    @State private var isUnlocked: Bool = false
    @State private var errorMessage: String? = nil
    @State private var visibleFieldIDs: Set<String> = []
    @State private var copiedFieldID: String? = nil
    @State private var showDeleteConfirm: Bool = false
    @State private var isDeleting: Bool = false

    @State private var liveTOTPCode: String = ""
    @State private var liveTOTPRemaining: Int = 0
    @State private var liveTOTPPeriod: Int = 30

    private let totpTimer = Timer.publish(every: 1, on: .main, in: .common).autoconnect()

    private var activeItem: VaultItem {
        revealed?.item ?? item
    }

    private var displayTitle: String {
        activeItem.title.isEmpty ? activeItem.id : activeItem.title
    }

    var body: some View {
        detailForm
            .modifier(VaultDetailNavigationModifier(
                embedded: embedded,
                title: displayTitle,
                actionsMenu: { detailActionsMenu }
            ))
            .task(id: item.id) {
                // Never auto-prompt Face ID on view appear.
                // If Face ID lock is off or the 5-minute session is already unlocked, reveal immediately.
                if !client.biometricLockEnabled || BiometricGuard.isSessionUnlocked {
                    isUnlocked = true
                    await loadReveal()
                }
            }
            .onReceive(NotificationCenter.default.publisher(for: platformAppWillResignActiveNotification)) { _ in
                if client.biometricLockEnabled {
                    isUnlocked = false
                    revealed = nil
                    visibleFieldIDs.removeAll()
                }
            }
            .onReceive(totpTimer) { _ in
                guard !liveTOTPCode.isEmpty else { return }
                if liveTOTPRemaining > 1 {
                    liveTOTPRemaining -= 1
                } else {
                    Task { await refreshLiveTOTP() }
                }
            }
            .alert("Delete Credential?", isPresented: $showDeleteConfirm) {
                Button("Cancel", role: .cancel) {}
                Button("Delete", role: .destructive) {
                    Task { await performDelete() }
                }
            } message: {
                Text("Are you sure you want to permanently delete \"\(displayTitle)\"? This action cannot be undone.")
            }
    }

    private var detailActionsMenu: some View {
        Menu {
            Button {
                Task {
                    if client.biometricLockEnabled && !BiometricGuard.isSessionUnlocked {
                        await unlockAndReveal()
                    } else {
                        await loadReveal()
                    }
                }
            } label: {
                Label("Refresh", systemImage: "arrow.clockwise")
            }
            Divider()
            Button(role: .destructive) {
                showDeleteConfirm = true
            } label: {
                Label("Delete Credential", systemImage: "trash")
            }
        } label: {
            Image(systemName: "ellipsis.circle")
                .foregroundStyle(PebbleTheme.textSecondary)
        }
        .accessibilityLabel("Credential actions")
        .help("More actions")
    }

    private var detailForm: some View {
        Form {
            // Overview Header
            Section {
                HStack(spacing: 14) {
                    Image(systemName: detailIconName)
                        .font(AppFont.font(.hero, weight: .semibold))
                        .foregroundStyle(PebbleTheme.accent)
                        .frame(width: 44, height: 44)
                        .background(PebbleTheme.accentSoft, in: RoundedRectangle(cornerRadius: 11, style: .continuous))

                    VStack(alignment: .leading, spacing: 2) {
                        Text(displayTitle)
                            .font(.headline)
                            .foregroundStyle(PebbleTheme.textPrimary)
                        Text(detailCategoryLabel)
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                    }
                    Spacer()

                    if embedded {
                        detailActionsMenu
                    }
                }
                .padding(.vertical, 4)
            }

            // Revealed Secrets
            Section {
                if client.biometricLockEnabled && !isUnlocked && revealed == nil {
                    let biometry = BiometricGuard.availableBiometry
                    VStack(spacing: 12) {
                        Image(systemName: biometry.systemImage)
                            .font(AppFont.font(.hero, weight: .medium))
                            .foregroundStyle(PebbleTheme.accent)

                        Text("Vault Secret Locked")
                            .font(.headline)
                            .foregroundStyle(PebbleTheme.textPrimary)

                        Text("Authenticate once to view secrets for 5 minutes until you leave the app.")
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                            .multilineTextAlignment(.center)

                        if let errorMessage, !errorMessage.isEmpty {
                            Text(errorMessage)
                                .font(.caption)
                                .foregroundStyle(PebbleTheme.danger)
                                .multilineTextAlignment(.center)
                        }

                        Button {
                            Task { await unlockAndReveal() }
                        } label: {
                            Label("Unlock with \(biometry.displayName)", systemImage: biometry.systemImage)
                                .foregroundStyle(PebbleTheme.onAccent)
                        }
                        .buttonStyle(.borderedProminent)
                        .controlSize(.regular)
                        .tint(PebbleTheme.accent)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 12)
                } else if isLoading && revealed == nil {
                    HStack(spacing: 10) {
                        ProgressView()
                        Text("Decrypting credential on host…")
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                    }
                } else if let errorMessage, !errorMessage.isEmpty, revealed == nil {
                    VStack(alignment: .leading, spacing: 8) {
                        Label(errorMessage, systemImage: "exclamationmark.triangle.fill")
                            .font(.subheadline)
                            .foregroundStyle(PebbleTheme.danger)
                        Button("Retry") {
                            Task { await loadReveal() }
                        }
                        .buttonStyle(.bordered)
                        .controlSize(platformControlSize)
                    }
                } else if let rev = revealed {
                    revealedSecretsRows(rev)
                }
            } header: {
                HStack {
                    Text("Secret Values")
                    Spacer()
                    if let env = revealed?.secret.env, !env.isEmpty {
                        Button {
                            let allEnv = env.keys.sorted().map { "\($0)=\(env[$0] ?? "")" }.joined(separator: "\n")
                            triggerCopy(allEnv, fieldID: "env-all")
                        } label: {
                            Label(
                                copiedFieldID == "env-all" ? "Copied .env" : "Copy All (.env)",
                                systemImage: copiedFieldID == "env-all" ? "checkmark" : "doc.on.doc"
                            )
                            .font(.caption.weight(.semibold))
                            .textCase(nil)
                        }
                    }
                }
            } footer: {
                Text("Values are decrypted on demand from the host vault. \(platformIsTouch ? "Tap" : "Click") the eye icon to inspect or copy directly.")
            }

            // Live TOTP Section
            if activeItem.hasTotp || !liveTOTPCode.isEmpty {
                Section("One-Time Password (TOTP)") {
                    if !liveTOTPCode.isEmpty {
                        let progress = Double(max(0, liveTOTPRemaining)) / Double(max(1, liveTOTPPeriod))
                        HStack(spacing: 12) {
                            ZStack {
                                Circle()
                                    .stroke(PebbleTheme.borderSubtle, lineWidth: 3)
                                Circle()
                                    .trim(from: 0, to: progress)
                                    .stroke(
                                        liveTOTPRemaining <= 5 ? PebbleTheme.danger : PebbleTheme.accent,
                                        style: StrokeStyle(lineWidth: 3, lineCap: .round)
                                    )
                                    .rotationEffect(.degrees(-90))
                                Text("\(liveTOTPRemaining)")
                                    .font(AppFont.mono(.caption, weight: .bold))
                                    .foregroundStyle(.secondary)
                                    .pebbleNumericTransition()
                            }
                            .frame(width: 28, height: 28)
                            .animation(PebbleMotion.resolved(PebbleMotion.view, reduceMotion: reduceMotion), value: liveTOTPRemaining)

                            Text(formattedTOTP(liveTOTPCode))
                                .font(AppFont.mono(.hero, weight: .bold))
                                .foregroundStyle(PebbleTheme.textPrimary)
                                .tracking(2)
                                .pebbleNumericTransition()
                                .animation(PebbleMotion.resolved(PebbleMotion.view, reduceMotion: reduceMotion), value: liveTOTPCode)

                            Spacer()

                            Button {
                                triggerCopy(liveTOTPCode, fieldID: "totp-live")
                            } label: {
                                Image(systemName: copiedFieldID == "totp-live" ? "checkmark.circle.fill" : "doc.on.doc")
                                    .foregroundStyle(copiedFieldID == "totp-live" ? PebbleTheme.success : PebbleTheme.accent)
                                    .scaleEffect(copiedFieldID == "totp-live" && !reduceMotion ? 1.08 : 1.0)
                                    .animation(PebbleMotion.resolved(PebbleMotion.fast, reduceMotion: reduceMotion), value: copiedFieldID == "totp-live")
                            }
                            .buttonStyle(.borderless)
                            .accessibilityLabel("Copy TOTP code")
                            .help("Copy TOTP code")
                        }
                        .padding(.vertical, 4)
                    } else {
                        Button("Load Live TOTP Code") {
                            Task { await refreshLiveTOTP() }
                        }
                        .buttonStyle(.borderless)
                        .foregroundStyle(PebbleTheme.accent)
                    }
                }
            }

            // Metadata Section
            if hasMetadata {
                Section("Details") {
                    if !activeItem.cardLast4.isEmpty {
                        let cardVal = [activeItem.cardBrand, "•••• \(activeItem.cardLast4)"].filter { !$0.isEmpty }.joined(separator: " · ")
                        metadataRow(label: "Card", value: cardVal, copyID: nil, mono: true)
                    }
                    if !activeItem.accountLast4.isEmpty {
                        let bankVal = [activeItem.bankName, "•••• \(activeItem.accountLast4)"].filter { !$0.isEmpty }.joined(separator: " · ")
                        metadataRow(label: "Bank Account", value: bankVal, copyID: nil, mono: true)
                    }
                    if !activeItem.addrCitySummary.isEmpty {
                        let addrVal = [activeItem.addrLabel, activeItem.addrCitySummary].filter { !$0.isEmpty }.joined(separator: " · ")
                        metadataRow(label: "Billing Address", value: addrVal, copyID: nil)
                    }
                    if !activeItem.url.isEmpty {
                        metadataRow(label: "URL", value: activeItem.url, copyID: "meta-url")
                    }
                    if !activeItem.hosts.isEmpty {
                        metadataRow(label: "Hosts", value: activeItem.hosts.joined(separator: ", "), copyID: "meta-hosts")
                    }
                    if !activeItem.sshHost.isEmpty {
                        let sshTarget = activeItem.sshPort > 0 && activeItem.sshPort != 22
                            ? "\(activeItem.sshHost):\(activeItem.sshPort)"
                            : activeItem.sshHost
                        metadataRow(label: "SSH Host", value: sshTarget, copyID: "meta-ssh-host")
                    }
                    if !activeItem.sshFingerprint.isEmpty {
                        metadataRow(label: "Fingerprint", value: activeItem.sshFingerprint, copyID: "meta-ssh-fp", mono: true)
                    }
                    if !activeItem.targetNodeId.isEmpty {
                        metadataRow(label: "Target Device", value: activeItem.targetNodeId.replacingOccurrences(of: "host:", with: ""), copyID: nil)
                    }
                    if !activeItem.updatedAt.isEmpty {
                        metadataRow(label: "Updated", value: String(activeItem.updatedAt.prefix(19)).replacingOccurrences(of: "T", with: " "), copyID: nil, mono: true)
                    }
                }
            }
        }
        .formStyle(.grouped)
    }

    @ViewBuilder
    private func revealedSecretsRows(_ rev: VaultRevealedItem) -> some View {
        let usernameVal = activeItem.username
        let hasAny = !usernameVal.isEmpty
            || !rev.secret.password.isEmpty
            || !rev.secret.env.isEmpty
            || !activeItem.sshPublicKey.isEmpty
            || !rev.secret.privateKey.isEmpty
            || !rev.secret.passphrase.isEmpty
            || !rev.secret.totpSecret.isEmpty
            || !rev.secret.customFields.isEmpty
            || !rev.secret.note.isEmpty

        if !hasAny {
            Text("No secret fields stored for this credential.")
                .font(.subheadline)
                .foregroundStyle(.secondary)
        } else {
            if !usernameVal.isEmpty {
                secretFieldRow(id: "username", label: "Username", value: usernameVal, sensitive: false)
            }
            if !rev.secret.password.isEmpty {
                secretFieldRow(id: "password", label: "Password", value: rev.secret.password, sensitive: true)
            }
            if !rev.secret.env.isEmpty {
                ForEach(rev.secret.env.keys.sorted(), id: \.self) { key in
                    secretFieldRow(id: "env-\(key)", label: key, value: rev.secret.env[key] ?? "", sensitive: true)
                }
            }
            if !activeItem.sshPublicKey.isEmpty {
                secretFieldRow(id: "ssh-pub", label: "SSH Public Key", value: activeItem.sshPublicKey, sensitive: false, multiline: true)
            }
            if !rev.secret.privateKey.isEmpty {
                secretFieldRow(id: "ssh-priv", label: "SSH Private Key", value: rev.secret.privateKey, sensitive: true, multiline: true)
            }
            if !rev.secret.passphrase.isEmpty {
                secretFieldRow(id: "ssh-passphrase", label: "Key Passphrase", value: rev.secret.passphrase, sensitive: true)
            }
            if !rev.secret.totpSecret.isEmpty {
                secretFieldRow(id: "totp-secret", label: "TOTP Secret", value: rev.secret.totpSecret, sensitive: true)
            }
            if !rev.secret.customFields.isEmpty {
                ForEach(rev.secret.customFields.keys.sorted(), id: \.self) { key in
                    secretFieldRow(id: "custom-\(key)", label: key, value: rev.secret.customFields[key] ?? "", sensitive: true)
                }
            }
            if !rev.secret.note.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Text("Note")
                        .font(.caption.weight(.medium))
                        .foregroundStyle(.secondary)
                    Text(rev.secret.note)
                        .font(.subheadline)
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .textSelection(.enabled)
                }
                .padding(.vertical, 2)
            }
        }
    }

    private func secretFieldRow(
        id: String,
        label: String,
        value: String,
        sensitive: Bool,
        multiline: Bool = false
    ) -> some View {
        let isVisible = !sensitive || visibleFieldIDs.contains(id)
        let isCopied = copiedFieldID == id

        return HStack(alignment: .center, spacing: 10) {
            VStack(alignment: .leading, spacing: 3) {
                Text(label)
                    .font(.caption.weight(.medium))
                    .foregroundStyle(.secondary)

                if isVisible {
                    Text(value)
                        .font(.subheadline.monospaced())
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .lineLimit(multiline ? 6 : 3)
                        .textSelection(.enabled)
                } else {
                    Text(String(repeating: "•", count: min(max(value.count, 8), 18)))
                        .font(.subheadline.monospaced())
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
            }

            Spacer(minLength: 6)

            if sensitive {
                Button {
                    if visibleFieldIDs.contains(id) {
                        visibleFieldIDs.remove(id)
                    } else {
                        visibleFieldIDs.insert(id)
                    }
                } label: {
                    Image(systemName: isVisible ? "eye.slash" : "eye")
                        .font(AppFont.font(.secondary))
                        .foregroundStyle(.secondary)
                        .frame(minWidth: platformMinHitTarget, minHeight: platformMinHitTarget)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
                .accessibilityLabel(isVisible ? "Hide \(label)" : "Show \(label)")
                .help(isVisible ? "Hide \(label)" : "Show \(label)")
            }

            Button {
                triggerCopy(value, fieldID: id, sensitive: sensitive)
            } label: {
                Image(systemName: isCopied ? "checkmark.circle.fill" : "doc.on.doc")
                    .font(AppFont.font(.secondary))
                    .foregroundStyle(isCopied ? PebbleTheme.success : PebbleTheme.accent)
                    .scaleEffect(isCopied && !reduceMotion ? 1.08 : 1.0)
                    .animation(PebbleMotion.resolved(PebbleMotion.fast, reduceMotion: reduceMotion), value: isCopied)
                    .frame(minWidth: platformMinHitTarget, minHeight: platformMinHitTarget)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.borderless)
            .accessibilityLabel("Copy \(label)")
            .help("Copy \(label)")
        }
        .padding(.vertical, 2)
    }

    private func metadataRow(label: String, value: String, copyID: String?, mono: Bool = false) -> some View {
        HStack(spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                Text(label)
                    .font(.caption.weight(.medium))
                    .foregroundStyle(.secondary)
                Text(value)
                    .font(mono ? .subheadline.monospaced() : .subheadline)
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .lineLimit(2)
                    .textSelection(.enabled)
            }
            Spacer(minLength: 6)
            if let copyID {
                let isCopied = copiedFieldID == copyID
                Button {
                    triggerCopy(value, fieldID: copyID, sensitive: false)
                } label: {
                    Image(systemName: isCopied ? "checkmark.circle.fill" : "doc.on.doc")
                        .font(AppFont.font(.secondary))
                        .foregroundStyle(isCopied ? PebbleTheme.success : .secondary)
                        .scaleEffect(isCopied && !reduceMotion ? 1.08 : 1.0)
                        .animation(PebbleMotion.resolved(PebbleMotion.fast, reduceMotion: reduceMotion), value: isCopied)
                        .frame(minWidth: platformMinHitTarget, minHeight: platformMinHitTarget)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
                .accessibilityLabel("Copy \(label)")
                .help("Copy \(label)")
            }
        }
        .padding(.vertical, 2)
    }

    private var hasMetadata: Bool {
        !activeItem.cardLast4.isEmpty
            || !activeItem.accountLast4.isEmpty
            || !activeItem.addrCitySummary.isEmpty
            || !activeItem.url.isEmpty
            || !activeItem.hosts.isEmpty
            || !activeItem.sshHost.isEmpty
            || !activeItem.sshFingerprint.isEmpty
            || !activeItem.targetNodeId.isEmpty
            || !activeItem.updatedAt.isEmpty
    }

    private var detailIconName: String {
        let sub = activeItem.subtype.lowercased()
        if sub == "api_env" || !activeItem.envKeys.isEmpty {
            return "chevron.left.forwardslash.chevron.right"
        }
        switch activeItem.kind.lowercased() {
        case "ssh", "ssh_key": return "terminal.fill"
        case "env", "api_env", "api": return "chevron.left.forwardslash.chevron.right"
        case "os_password", "system", "system_key": return "macbook"
        default: return "globe"
        }
    }

    private var detailCategoryLabel: String {
        let sub = activeItem.subtype.lowercased()
        if sub == "api_env" || !activeItem.envKeys.isEmpty { return "API Environment Secret" }
        if sub == "os_password" || sub == "sudo" { return "OS Password" }
        switch activeItem.kind.lowercased() {
        case "ssh", "ssh_key": return "SSH Credential"
        case "website_login", "login": return "Website Login"
        case "system_key", "system": return "System Key"
        default: return activeItem.kind.isEmpty ? "Credential" : activeItem.kind
        }
    }

    private func formattedTOTP(_ code: String) -> String {
        guard code.count == 6 else { return code }
        return "\(code.prefix(3)) \(code.suffix(3))"
    }

    private func triggerCopy(_ text: String, fieldID: String, sensitive: Bool = true) {
        if sensitive {
            SecureClipboard.copySensitive(
                text,
                clearAfterSeconds: client.remoteSettings.clipboardClearSeconds
            )
        } else {
            SecureClipboard.copyPlain(text)
        }
        PebbleMotion.withMotion(PebbleMotion.fast, reduceMotion: reduceMotion) {
            copiedFieldID = fieldID
        }
        Task {
            try? await Task.sleep(for: .seconds(1.8))
            if copiedFieldID == fieldID {
                PebbleMotion.withMotion(PebbleMotion.fast, reduceMotion: reduceMotion) {
                    copiedFieldID = nil
                }
            }
        }
    }

    private func unlockAndReveal() async {
        errorMessage = nil
        if client.biometricLockEnabled && !BiometricGuard.isSessionUnlocked {
            let reason = PebbleI18n.t(
                "apple_biometric_reveal_item_reason",
                fallback: "reveal Vault secrets for {name}"
            ).replacingOccurrences(of: "{name}", with: displayTitle)
            let ok = await BiometricGuard.authenticate(reason: reason)
            guard ok else {
                errorMessage = PebbleI18n.t("apple_biometric_verification_cancelled", fallback: "Biometric verification cancelled.")
                return
            }
        }
        isUnlocked = true
        await loadReveal()
    }

    private func loadReveal() async {
        isLoading = true
        errorMessage = nil
        defer { isLoading = false }
        do {
            let rev = try await client.revealVaultItem(id: item.id)
            revealed = rev
            if !rev.totpCode.isEmpty {
                liveTOTPCode = rev.totpCode
                liveTOTPRemaining = max(1, rev.totpRemainingSec)
                liveTOTPPeriod = 30
            } else if activeItem.hasTotp {
                await refreshLiveTOTP()
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func refreshLiveTOTP() async {
        do {
            let resp = try await client.fetchTOTP(id: item.id)
            liveTOTPCode = resp.code
            liveTOTPRemaining = max(1, resp.remainingSec)
            liveTOTPPeriod = max(1, resp.period)
        } catch {
            // Keep existing reveal state even if TOTP refresh fails
        }
    }

    private func performDelete() async {
        guard !isDeleting else { return }
        isDeleting = true
        defer { isDeleting = false }
        do {
            try await client.deleteVaultItem(id: item.id)
            if !embedded {
                dismiss()
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}

private struct VaultDetailNavigationModifier<ActionsMenu: View>: ViewModifier {
    let embedded: Bool
    let title: String
    @ViewBuilder let actionsMenu: () -> ActionsMenu

    func body(content: Content) -> some View {
        if embedded {
            content
        } else {
            content
                .pebbleNavTitleDisplayMode(.inline)
                .navigationTitle(title)
                .toolbar {
                    ToolbarItem(placement: .primaryAction) {
                        actionsMenu()
                    }
                }
        }
    }
}
