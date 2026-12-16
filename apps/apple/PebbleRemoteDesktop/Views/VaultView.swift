import Combine
import SwiftUI

enum VaultSegment: String, CaseIterable, Hashable {
    case credentials = "Credentials"
    case audit = "Audit"
}

private enum VaultCategoryFilter: String, CaseIterable, Identifiable {
    case all = "All"
    case website = "Website"
    case osPassword = "OS Password"
    case ssh = "SSH"
    case apiEnv = "API Env"

    var id: String { rawValue }

    var systemImage: String {
        switch self {
        case .all: return "square.grid.2x2"
        case .website: return "globe"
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
        case .osPassword:
            return kind == "os_password" || sub == "os_password" || sub == "sudo"
                || ((kind == "system" || kind == "system_key") && sub != "api_env" && item.envKeys.isEmpty)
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

    @State private var segment: VaultSegment
    @State private var searchText: String = ""
    @State private var selectedCategory: VaultCategoryFilter = .all
    @State private var showAddSheet: Bool = false
    @State private var itemPendingDelete: VaultItem? = nil
    @State private var errorMessage: String?

    @State private var totpByItemID: [String: TOTPCodeResponse] = [:]
    @State private var loadingTOTPIDs: Set<String> = []

    private let totpTimer = Timer.publish(every: 1, on: .main, in: .common).autoconnect()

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

    var body: some View {
        List {
            // Native segmented switcher inside grouped list header
            Section {
                Picker("View", selection: $segment) {
                    ForEach(VaultSegment.allCases, id: \.self) { seg in
                        Text(segmentTitle(seg)).tag(seg)
                    }
                }
                .pickerStyle(.segmented)
                .listRowInsets(EdgeInsets(top: 0, leading: 0, bottom: 0, trailing: 0))
                .listRowBackground(Color.clear)
            }

            if let errorMessage, !errorMessage.isEmpty {
                Section {
                    Label {
                        Text(errorMessage)
                            .font(.footnote)
                            .foregroundStyle(PebbleTheme.danger)
                    } icon: {
                        Image(systemName: "exclamationmark.triangle.fill")
                            .foregroundStyle(PebbleTheme.danger)
                    }
                }
            }

            if segment == .credentials {
                credentialsSections
            } else {
                auditSections
            }
        }
        #if os(iOS)
        .listStyle(.insetGrouped)
        .searchable(
            text: $searchText,
            placement: .navigationBarDrawer(displayMode: .automatic),
            prompt: segment == .credentials ? "Search credentials, hosts…" : "Search audit log…"
        )
        #else
        .listStyle(.inset)
        .searchable(
            text: $searchText,
            prompt: segment == .credentials ? "Search credentials, hosts…" : "Search audit log…"
        )
        #endif
        .scrollContentBackground(.hidden)
        .background(PebbleTheme.bgPrimary.ignoresSafeArea())
        .refreshable {
            await reloadVault()
        }
        .toolbar {
            #if os(iOS)
            ToolbarItemGroup(placement: .topBarTrailing) {
                if segment == .credentials {
                    categoryFilterMenu
                    Button {
                        showAddSheet = true
                    } label: {
                        Image(systemName: "plus")
                            .font(.system(size: 15, weight: .semibold))
                    }
                    .accessibilityLabel("Add Credential")
                } else {
                    Button {
                        Task { await reloadVault() }
                    } label: {
                        Image(systemName: "arrow.clockwise")
                            .font(.system(size: 15, weight: .medium))
                    }
                    .accessibilityLabel("Refresh Audit Log")
                }
            }
            #else
            ToolbarItemGroup(placement: .primaryAction) {
                if segment == .credentials {
                    categoryFilterMenu
                    Button {
                        showAddSheet = true
                    } label: {
                        Label("Add Credential", systemImage: "plus")
                    }
                }
                Button {
                    Task { await reloadVault() }
                } label: {
                    Label("Refresh", systemImage: "arrow.clockwise")
                }
            }
            #endif
        }
        .sheet(isPresented: $showAddSheet) {
            AddCredentialSheetView(defaultCategory: defaultCreateCategory) { request in
                _ = try await client.createVaultItem(request)
            }
            #if os(iOS)
            .presentationDragIndicator(.visible)
            #else
            .frame(minWidth: 460, minHeight: 500)
            #endif
        }
        .task(id: client.hostURLString) {
            await reloadVault()
        }
        .onAppear {
            Task { await reloadVault() }
        }
        .onReceive(client.$connectionState.removeDuplicates()) { state in
            if state == .connected {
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

    private var defaultCreateCategory: VaultCreateCategory {
        switch selectedCategory {
        case .osPassword: return .osPassword
        case .ssh: return .sshKey
        case .apiEnv: return .apiEnv
        case .all, .website: return .websiteLogin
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
            .font(.system(size: 16, weight: .medium))
            .foregroundStyle(selectedCategory == .all ? PebbleTheme.textPrimary : PebbleTheme.accent)
        }
        .accessibilityLabel("Filter by Category")
    }

    // MARK: - Credentials Sections

    @ViewBuilder
    private var credentialsSections: some View {
        if filteredItems.isEmpty {
            Section {
                if client.vaultItems.isEmpty {
                    ContentUnavailableView {
                        Label("Vault is Empty", systemImage: "lock.shield")
                    } description: {
                        Text("Secrets remain encrypted on the host and never touch the clipboard.")
                    } actions: {
                        Button {
                            showAddSheet = true
                        } label: {
                            Label("Add Credential", systemImage: "plus")
                        }
                        .buttonStyle(.borderedProminent)
                        .tint(PebbleTheme.accent)
                    }
                    .listRowBackground(Color.clear)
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
                    .listRowBackground(Color.clear)
                }
            }
        } else {
            Section {
                ForEach(filteredItems) { item in
                    vaultItemRow(item)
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
                Text("Secrets remain encrypted on the host and are never copied to the clipboard.")
            }
        }
    }

    private func vaultItemRow(_ item: VaultItem) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 12) {
                Image(systemName: iconForItem(item))
                    .font(.system(size: 16, weight: .semibold))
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

                Menu {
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
                } label: {
                    Image(systemName: "ellipsis.circle")
                        .font(.system(size: 18, weight: .regular))
                        .foregroundStyle(.secondary)
                        .frame(width: 28, height: 28)
                }
                .buttonStyle(.borderless)
                .accessibilityLabel("More actions for \(item.title.isEmpty ? item.id : item.title)")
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
                        .font(.system(size: 9, weight: .bold, design: .monospaced))
                        .foregroundStyle(.secondary)
                }
                .frame(width: 24, height: 24)

                Text(formattedTOTP(totp.code))
                    .font(.system(size: 17, weight: .bold, design: .monospaced))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .tracking(2)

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
                .controlSize(.small)
                .tint(PebbleTheme.accent)

                Spacer()
            }
        }
        .padding(.leading, 48)
    }

    // MARK: - Audit Log Sections

    @ViewBuilder
    private var auditSections: some View {
        if filteredAuditEvents.isEmpty {
            Section {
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
                .listRowBackground(Color.clear)
            }
        } else {
            Section {
                ForEach(filteredAuditEvents) { event in
                    auditEventRow(event)
                        .listRowBackground(PebbleTheme.surfaceCard)
                }
            } header: {
                Text("\(filteredAuditEvents.count) \(filteredAuditEvents.count == 1 ? "Event" : "Events")")
            }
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
                    .font(.system(size: 10, weight: .bold, design: .monospaced))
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
        default: return item.subtype.isEmpty ? (item.kind.isEmpty ? "Secret" : item.kind) : item.subtype
        }
    }

    private func secondaryMetadata(for item: VaultItem) -> String {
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
                            #if os(iOS)
                            .textInputAutocapitalization(.never)
                            #endif
                            .autocorrectionDisabled(true)
                    }

                    SecureField(
                        category == .apiEnv ? "Secret / Token Value" : "Password / Secret",
                        text: $password
                    )

                    if category == .websiteLogin {
                        TextField("URL (https://...)", text: $url)
                            #if os(iOS)
                            .keyboardType(.URL)
                            .textInputAutocapitalization(.never)
                            #endif
                            .autocorrectionDisabled(true)
                    }

                    if category == .sshKey || category == .osPassword || category == .websiteLogin {
                        TextField("Hosts (comma-separated, optional)", text: $hostsCSV)
                            #if os(iOS)
                            .textInputAutocapitalization(.never)
                            #endif
                            .autocorrectionDisabled(true)
                    }
                }

                if category == .websiteLogin {
                    Section {
                        SecureField("Base32 TOTP Secret or otpauth:// URI", text: $totpSecret)
                            #if os(iOS)
                            .textInputAutocapitalization(.never)
                            #endif
                            .autocorrectionDisabled(true)
                    } header: {
                        Text("2FA / TOTP (Optional)")
                    } footer: {
                        Text("Codes are generated on the host and never touch the clipboard.")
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
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #endif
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
