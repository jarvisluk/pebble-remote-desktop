import Combine
import SwiftUI

enum VaultSegment: String, CaseIterable, Hashable {
    case credentials = "Vault"
    case audit = "Audit"
}

private enum VaultCategoryFilter: String, CaseIterable, Identifiable {
    case all = "All"
    case website = "Website"
    case osPassword = "OS Password"
    case ssh = "SSH"
    case apiEnv = "API Env"

    var id: String { rawValue }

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

    private var filteredItems: [VaultItem] {
        client.vaultItems.filter { item in
            guard selectedCategory.matches(item) else { return false }
            let q = searchText.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            if q.isEmpty { return true }
            return item.title.lowercased().contains(q)
                || item.subtitle.lowercased().contains(q)
                || item.username.lowercased().contains(q)
                || item.url.lowercased().contains(q)
                || item.hosts.joined(separator: " ").lowercased().contains(q)
                || item.envKeys.joined(separator: " ").lowercased().contains(q)
        }
    }

    var body: some View {
        VStack(spacing: 0) {
            topControlsBar

            if let errorMessage, !errorMessage.isEmpty {
                HStack(spacing: 8) {
                    Image(systemName: "exclamationmark.triangle.fill")
                    Text(errorMessage)
                        .font(PebbleTheme.captionFont())
                    Spacer()
                }
                .foregroundStyle(PebbleTheme.danger)
                .padding(.horizontal, 16)
                .padding(.vertical, 8)
                .background(PebbleTheme.danger.opacity(0.12))
            }

            if segment == .credentials {
                credentialsBody
            } else {
                auditBody
            }
        }
        .background(PebbleTheme.bgPrimary.ignoresSafeArea())
        .sheet(isPresented: $showAddSheet) {
            AddCredentialSheetView { request in
                _ = try await client.createVaultItem(request)
            }
            #if os(macOS)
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

    // MARK: - Top Controls

    private var topControlsBar: some View {
        VStack(spacing: 10) {
            HStack(spacing: 10) {
                Picker("View", selection: $segment) {
                    ForEach(VaultSegment.allCases, id: \.self) { seg in
                        Text(seg.rawValue).tag(seg)
                    }
                }
                .pickerStyle(.segmented)
                .frame(maxWidth: 240)

                Spacer()

                Button {
                    Task {
                        await client.refreshVault()
                        await client.refreshAudit()
                    }
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(PebbleTheme.textSecondary)
                        .frame(width: 34, height: 34)
                        .background(PebbleTheme.surfaceCard, in: Circle())
                        .overlay(Circle().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
                }
                .buttonStyle(.plain)

                if segment == .credentials {
                    Button {
                        showAddSheet = true
                    } label: {
                        HStack(spacing: 5) {
                            Image(systemName: "plus")
                                .font(.system(size: 13, weight: .bold))
                            Text("Add Credential")
                                .font(PebbleTheme.captionFont(.bold))
                        }
                        .foregroundStyle(PebbleTheme.bgPrimary)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 8)
                        .background(PebbleTheme.accent, in: Capsule())
                    }
                    .buttonStyle(.plain)
                }
            }

            if segment == .credentials {
                HStack(spacing: 8) {
                    Image(systemName: "magnifyingglass")
                        .foregroundStyle(PebbleTheme.textMuted)
                    TextField("Search credentials, usernames, hosts…", text: $searchText)
                        .textFieldStyle(.plain)
                        .font(PebbleTheme.bodyFont())
                        .foregroundStyle(PebbleTheme.textPrimary)
                    if !searchText.isEmpty {
                        Button {
                            searchText = ""
                        } label: {
                            Image(systemName: "xmark.circle.fill")
                                .foregroundStyle(PebbleTheme.textMuted)
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 9)
                .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 12, style: .continuous)
                        .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                )

                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        ForEach(VaultCategoryFilter.allCases) { category in
                            let isSelected = selectedCategory == category
                            Button {
                                selectedCategory = category
                            } label: {
                                Text(category.rawValue)
                                    .font(PebbleTheme.captionFont(.semibold))
                                    .foregroundStyle(isSelected ? PebbleTheme.bgPrimary : PebbleTheme.textSecondary)
                                    .padding(.horizontal, 12)
                                    .padding(.vertical, 6)
                                    .background(
                                        isSelected ? PebbleTheme.accent : PebbleTheme.surfaceCard,
                                        in: Capsule()
                                    )
                                    .overlay(
                                        Capsule().stroke(isSelected ? Color.clear : PebbleTheme.borderSubtle, lineWidth: 1)
                                    )
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
        .background(PebbleTheme.bgSecondary)
    }

    // MARK: - Credentials List

    private var credentialsBody: some View {
        Group {
            if filteredItems.isEmpty {
                ScrollView {
                    VStack(spacing: 14) {
                        PebbleMascotView(size: 58, mood: .locked)
                        Text(client.vaultItems.isEmpty ? "Vault is Empty" : "No Matching Credentials")
                            .font(PebbleTheme.headlineFont(.bold))
                            .foregroundStyle(PebbleTheme.textPrimary)
                        Text("Secrets remain encrypted on the host and are never exposed to the client or clipboard.")
                            .font(PebbleTheme.captionFont())
                            .foregroundStyle(PebbleTheme.textSecondary)
                            .multilineTextAlignment(.center)
                            .frame(maxWidth: 320)
                        Button {
                            showAddSheet = true
                        } label: {
                            Text("+ Add Credential")
                                .font(PebbleTheme.bodyFont(.semibold))
                                .foregroundStyle(PebbleTheme.bgPrimary)
                                .padding(.horizontal, 18)
                                .padding(.vertical, 10)
                                .background(PebbleTheme.accent, in: Capsule())
                        }
                        .buttonStyle(.plain)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 72)
                    .padding(.horizontal, 24)
                }
                .refreshable {
                    await reloadVault()
                }
            } else {
                List {
                    ForEach(filteredItems) { item in
                        vaultItemRow(item)
                            .listRowBackground(Color.clear)
                            .listRowSeparator(.hidden)
                            .listRowInsets(EdgeInsets(top: 6, leading: 16, bottom: 6, trailing: 16))
                            .swipeActions(edge: .trailing, allowsFullSwipe: false) {
                                Button {
                                    itemPendingDelete = item
                                } label: {
                                    Label("Delete", systemImage: "trash")
                                }
                                .tint(PebbleTheme.danger)
                            }
                    }
                }
                .listStyle(.plain)
                .scrollContentBackground(.hidden)
                .refreshable {
                    await reloadVault()
                }
            }
        }
    }

    private func vaultItemRow(_ item: VaultItem) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 12) {
                Image(systemName: iconForItem(item))
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(PebbleTheme.accent)
                    .frame(width: 38, height: 38)
                    .background(PebbleTheme.accentSoft, in: RoundedRectangle(cornerRadius: 10, style: .continuous))

                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Text(item.title.isEmpty ? item.id : item.title)
                            .font(PebbleTheme.bodyFont(.semibold))
                            .foregroundStyle(PebbleTheme.textPrimary)
                            .lineLimit(1)

                        Text(item.subtype.isEmpty ? item.kind : item.subtype)
                            .font(PebbleTheme.monoFont(10, weight: .semibold))
                            .foregroundStyle(PebbleTheme.textSecondary)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(PebbleTheme.surfaceElevated, in: Capsule())
                    }

                    let primaryDetail = item.username.isEmpty ? item.subtitle : item.username
                    if !primaryDetail.isEmpty {
                        Text(primaryDetail)
                            .font(PebbleTheme.monoFont(12))
                            .foregroundStyle(PebbleTheme.textSecondary)
                            .lineLimit(1)
                    }

                    let secondaryDetail = !item.url.isEmpty
                        ? item.url
                        : (!item.username.isEmpty && !item.subtitle.isEmpty && item.subtitle != item.username ? item.subtitle : "")
                    if !secondaryDetail.isEmpty {
                        Text(secondaryDetail)
                            .font(PebbleTheme.captionFont())
                            .foregroundStyle(PebbleTheme.textMuted)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                }

                Spacer()

                Menu {
                    Button(role: .destructive) {
                        itemPendingDelete = item
                    } label: {
                        Label("Delete Credential", systemImage: "trash")
                    }
                } label: {
                    Image(systemName: "ellipsis")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(PebbleTheme.textMuted)
                        .frame(width: 30, height: 30)
                        .background(PebbleTheme.surfaceElevated, in: Circle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("More actions for \(item.title.isEmpty ? item.id : item.title)")
            }

            if item.hasTotp {
                totpPillRow(for: item)
            }
        }
        .padding(14)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
    }

    private func totpPillRow(for item: VaultItem) -> some View {
        HStack(spacing: 10) {
            if let totp = totpByItemID[item.id] {
                let period = max(1, totp.period)
                let progress = Double(max(0, totp.remainingSec)) / Double(period)

                ZStack {
                    Circle()
                        .stroke(PebbleTheme.borderSubtle, lineWidth: 2.5)
                    Circle()
                        .trim(from: 0, to: progress)
                        .stroke(totp.remainingSec <= 5 ? PebbleTheme.danger : PebbleTheme.accent, style: StrokeStyle(lineWidth: 2.5, lineCap: .round))
                        .rotationEffect(.degrees(-90))
                    Text("\(totp.remainingSec)")
                        .font(PebbleTheme.monoFont(9, weight: .bold))
                        .foregroundStyle(PebbleTheme.textSecondary)
                }
                .frame(width: 24, height: 24)

                Text(formattedTOTP(totp.code))
                    .font(PebbleTheme.monoFont(16, weight: .bold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .tracking(2)

                Spacer()

                Button {
                    Task { await loadTOTP(for: item.id) }
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.caption.bold())
                        .foregroundStyle(PebbleTheme.accent)
                }
                .buttonStyle(.plain)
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
                            .font(PebbleTheme.captionFont(.semibold))
                    }
                    .foregroundStyle(PebbleTheme.lilacInk)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 6)
                    .background(PebbleTheme.lilac, in: Capsule())
                }
                .buttonStyle(.plain)
                Spacer()
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .background(PebbleTheme.bgSecondary, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
    }

    // MARK: - Audit Log Segment

    private var auditBody: some View {
        Group {
            if client.auditEvents.isEmpty {
                ScrollView {
                    VStack(spacing: 12) {
                        PebbleMascotView(size: 56, mood: .idle)
                        Text("No Audit Events Yet")
                            .font(PebbleTheme.headlineFont(.bold))
                            .foregroundStyle(PebbleTheme.textPrimary)
                        Text("Every challenge issuance, fill completion, or security abort is recorded here.")
                            .font(PebbleTheme.captionFont())
                            .foregroundStyle(PebbleTheme.textSecondary)
                            .multilineTextAlignment(.center)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 72)
                    .padding(.horizontal, 24)
                }
                .refreshable {
                    await reloadVault()
                }
            } else {
                ScrollView {
                    LazyVStack(spacing: 10) {
                        ForEach(client.auditEvents) { event in
                            auditEventRow(event)
                        }
                    }
                    .padding(16)
                }
                .refreshable {
                    await reloadVault()
                }
            }
        }
    }

    private func auditEventRow(_ event: AuditEvent) -> some View {
        let isSuccess = event.outcome.lowercased() == "success" || event.outcome.lowercased() == "ok" || event.outcome.lowercased() == "allowed"
        return VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text(event.action.isEmpty ? "autofill" : event.action)
                    .font(PebbleTheme.bodyFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)

                Text(event.outcome.uppercased())
                    .font(PebbleTheme.monoFont(10, weight: .bold))
                    .foregroundStyle(isSuccess ? PebbleTheme.success : PebbleTheme.warning)
                    .padding(.horizontal, 7)
                    .padding(.vertical, 2)
                    .background((isSuccess ? PebbleTheme.success : PebbleTheme.warning).opacity(0.15), in: Capsule())

                Spacer()

                HStack(spacing: 4) {
                    Image(systemName: event.clipboardTouched ? "doc.on.clipboard.fill" : "checkmark.shield.fill")
                        .font(.caption2)
                    Text(event.clipboardTouched ? "Clipboard: Touched" : "Clipboard: Untouched")
                        .font(PebbleTheme.captionFont(.semibold))
                }
                .foregroundStyle(event.clipboardTouched ? PebbleTheme.warning : PebbleTheme.success)
                .padding(.horizontal, 8)
                .padding(.vertical, 3)
                .background(
                    (event.clipboardTouched ? PebbleTheme.warning : PebbleTheme.success).opacity(0.14),
                    in: Capsule()
                )
            }

            HStack(spacing: 12) {
                if !event.mode.isEmpty {
                    Text("Mode: \(event.mode)")
                        .font(PebbleTheme.monoFont(11))
                        .foregroundStyle(PebbleTheme.textSecondary)
                }
                if !event.itemId.isEmpty {
                    Text("Item: \(event.itemId)")
                        .font(PebbleTheme.monoFont(11))
                        .foregroundStyle(PebbleTheme.textMuted)
                        .lineLimit(1)
                }
            }

            if !event.reason.isEmpty {
                Text(event.reason)
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(PebbleTheme.textSecondary)
            }

            if !event.occurredAt.isEmpty {
                Text(event.occurredAt)
                    .font(PebbleTheme.monoFont(10))
                    .foregroundStyle(PebbleTheme.textMuted)
            }
        }
        .padding(14)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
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

    var onSave: (VaultCreateRequest) async throws -> Void

    @State private var kind: String = "login"
    @State private var subtype: String = "website"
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
                    Picker("Kind", selection: $kind) {
                        Text("Website Login").tag("login")
                        Text("OS Password").tag("os_password")
                        Text("SSH Credential").tag("ssh")
                        Text("API Env Secret").tag("env")
                    }
                    TextField("Subtype (optional)", text: $subtype)
                }

                Section("Details") {
                    TextField("Title (e.g. GitHub Personal)", text: $title)
                    TextField("Username / Email", text: $username)
                        #if os(iOS)
                        .textInputAutocapitalization(.never)
                        #endif
                        .autocorrectionDisabled(true)
                    SecureField("Password / Secret", text: $password)
                    TextField("URL (https://...)", text: $url)
                        #if os(iOS)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        #endif
                        .autocorrectionDisabled(true)
                    TextField("Hosts (comma-separated)", text: $hostsCSV)
                        #if os(iOS)
                        .textInputAutocapitalization(.never)
                        #endif
                        .autocorrectionDisabled(true)
                }

                Section("2FA / TOTP (Optional)") {
                    SecureField("Base32 TOTP Secret or otpauth:// URI", text: $totpSecret)
                        #if os(iOS)
                        .textInputAutocapitalization(.never)
                        #endif
                        .autocorrectionDisabled(true)
                }

                if let errorMessage, !errorMessage.isEmpty {
                    Section {
                        Text(errorMessage)
                            .foregroundStyle(PebbleTheme.danger)
                    }
                }
            }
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
            kind: kind,
            subtype: subtype.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? nil : subtype,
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
