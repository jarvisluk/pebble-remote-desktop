import PebbleDesktopKit
import SwiftUI

/// Pebble-aligned pairing & onboarding experience.
/// Serves both as the full-screen Hero onboarding gate (`isGate == true`) when no host is configured
/// and as the clean sheet (`isGate == false`) when adding another computer.
struct PairingOnboardingView: View {
    @EnvironmentObject var client: RemoteClient
    @Environment(\.dismiss) private var dismiss
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var isGate: Bool = true
    var startScan: Bool = false
    var onConnected: (() -> Void)? = nil

    @State private var scanning: Bool = false
    @State private var manualOpen: Bool = false
    @State private var manualAdvOpen: Bool = false
    @State private var lanShowAll: Bool = false

    @State private var addressDraft: String = ""
    @State private var labelDraft: String = ""
    @State private var tokenDraft: String = ""
    @State private var errorMessage: String = ""
    @State private var infoHint: String = ""
    @State private var isSubmitting: Bool = false
    @State private var pairingFromScan: Bool = false
    @State private var pairingTask: Task<Void, Never>? = nil
    @State private var hostPendingDelete: SavedHost? = nil

    private var uniqueLANPeers: [FastLANDiscoveredPeer] {
        deduplicatedLANPeers(client.lanBrowser.peers)
    }

    private var showHero: Bool {
        !manualOpen
    }

    var body: some View {
        ZStack {
            if showHero {
                heroContainer
                    .transition(
                        reduceMotion
                            ? .opacity
                            : .asymmetric(
                                insertion: .move(edge: .leading).combined(with: .opacity),
                                removal: .move(edge: .leading).combined(with: .opacity)
                            )
                    )
            } else {
                manualFormContainer
                    .transition(
                        reduceMotion
                            ? .opacity
                            : .asymmetric(
                                insertion: .move(edge: .trailing).combined(with: .opacity),
                                removal: .move(edge: .trailing).combined(with: .opacity)
                            )
                    )
            }
        }
        .animation(reduceMotion ? nil : .spring(response: 0.34, dampingFraction: 0.88), value: showHero)
        .onAppear {
            if startScan || ProcessInfo.processInfo.arguments.contains("--start-scan") {
                scanning = true
            }
            client.lanBrowser.start()
            platformPrewarmQRScanner()
        }
        .onDisappear {
            client.lanBrowser.stop()
            pairingTask?.cancel()
            pairingTask = nil
        }
        .alert(
            "Remove Saved Host?",
            isPresented: Binding(
                get: { hostPendingDelete != nil },
                set: { if !$0 { hostPendingDelete = nil } }
            ),
            presenting: hostPendingDelete
        ) { host in
            Button("Cancel", role: .cancel) {
                hostPendingDelete = nil
            }
            Button("Remove", role: .destructive) {
                client.removeSavedHost(host)
                hostPendingDelete = nil
            }
        } message: { host in
            Text("Remove \"\(host.displayName)\" (\(host.url)) from saved hosts?")
        }
    }

    // MARK: - Hero Onboarding Container

    @ViewBuilder
    private var heroContainer: some View {
        if isGate {
            freshHeroContent
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(PebbleTheme.bgPrimary.ignoresSafeArea())
        } else {
            NavigationStack {
                freshHeroContent
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(PebbleTheme.bgPrimary.ignoresSafeArea())
                    .navigationTitle("Add Computer")
                    .pebbleNavTitleDisplayMode(.inline)
                    .toolbar {
                        ToolbarItem(placement: .cancellationAction) {
                            Button("Close") {
                                cancelPairing()
                                dismiss()
                            }
                        }
                    }
            }
        }
    }

    /// Two-zone layout:
    /// 1) Flexible upper stage that swaps smoothly between Hero + Nearby Card and Inline QR Scanner.
    /// 2) Bottom-anchored action dock whose Y position NEVER shifts when toggling "Scan QR Code"
    ///    on tall aspect-ratio devices (such as iPhone Air).
    private var freshHeroContent: some View {
        VStack(spacing: 0) {
            ZStack {
                if scanning && !isSubmitting {
                    PebbleInlineQRScannerBox(
                        onCode: { handleScannedCode($0) },
                        onMessage: { errorMessage = $0 }
                    )
                    .frame(maxWidth: 512, maxHeight: .infinity)
                    .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
                    .overlay(
                        RoundedRectangle(cornerRadius: 16, style: .continuous)
                            .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                    )
                    .padding(.horizontal, 16)
                    .padding(.top, 12)
                    .padding(.bottom, 16)
                    .transition(reduceMotion ? .opacity : .opacity.combined(with: .scale(scale: 0.97)))
                } else {
                    GeometryReader { upperGeo in
                        ScrollView {
                            VStack(spacing: 0) {
                                Spacer(minLength: isGate ? 24 : 12)

                                VStack(spacing: 14) {
                                    PebbleMascotView(
                                        size: 96,
                                        mood: isSubmitting ? .connected : (!errorMessage.isEmpty ? .error : .idle)
                                    )
                                    .frame(width: 96, height: 96)

                                    Text("Pebble Remote Desktop")
                                        .font(PebbleTheme.heroFont(.bold))
                                        .foregroundStyle(PebbleTheme.textPrimary)
                                        .multilineTextAlignment(.center)

                                    Text("Control your computers and autofill vault secrets seamlessly over your local network or Pebble Mesh.")
                                        .font(.subheadline)
                                        .foregroundStyle(.secondary)
                                        .multilineTextAlignment(.center)
                                        .fixedSize(horizontal: false, vertical: true)
                                }

                                Spacer(minLength: 20)

                                if isSubmitting {
                                    pairingStatusCard
                                        .padding(.bottom, 16)
                                } else if !uniqueLANPeers.isEmpty {
                                    lanNearbyHeroCard
                                        .padding(.bottom, 16)
                                }
                            }
                            .padding(.horizontal, 24)
                            .frame(maxWidth: 420)
                            .frame(maxWidth: .infinity, minHeight: upperGeo.size.height)
                        }
                    }
                    .transition(reduceMotion ? .opacity : .opacity.combined(with: .scale(scale: 0.97)))
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)

            // Pinned bottom action dock — stays fixed in place across Hero & QR Scanner states.
            if !isSubmitting {
                VStack(spacing: 10) {
                    Button {
                        errorMessage = ""
                        infoHint = ""
                        withAnimation(reduceMotion ? nil : .spring(response: 0.30, dampingFraction: 0.88)) {
                            scanning.toggle()
                        }
                    } label: {
                        HStack(spacing: 8) {
                            Image(systemName: scanning ? "chevron.up" : "qrcode.viewfinder")
                                .font(AppFont.font(.body, weight: .semibold))
                            Text(scanning ? "Hide Scanner" : "Scan QR Code")
                                .font(.body.weight(.semibold))
                        }
                        .foregroundStyle(PebbleTheme.onAccent)
                        .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.borderedProminent)
                    .buttonBorderShape(.roundedRectangle(radius: 14))
                    .controlSize(.large)
                    .tint(PebbleTheme.accent)

                    Button {
                        errorMessage = ""
                        infoHint = ""
                        scanning = false
                        withAnimation(reduceMotion ? nil : .spring(response: 0.34, dampingFraction: 0.88)) {
                            manualOpen = true
                        }
                    } label: {
                        Text("Manual Setup")
                            .font(.body.weight(.medium))
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.bordered)
                    .buttonBorderShape(.roundedRectangle(radius: 14))
                    .controlSize(.large)

                    if !errorMessage.isEmpty {
                        Text(errorMessage)
                            .font(.footnote)
                            .foregroundStyle(PebbleTheme.danger)
                            .multilineTextAlignment(.center)
                            .padding(.top, 4)
                    } else if !infoHint.isEmpty {
                        Text(infoHint)
                            .font(.footnote)
                            .foregroundStyle(PebbleTheme.accent)
                            .multilineTextAlignment(.center)
                            .padding(.top, 4)
                    }
                }
                .padding(.horizontal, 24)
                .padding(.bottom, 24)
                .frame(maxWidth: 420)
                .frame(maxWidth: .infinity)
            }
        }
    }

    // MARK: - Nearby on Local Network Card

    private var lanNearbyHeroCard: some View {
        let peers = uniqueLANPeers
        let visiblePeers = lanShowAll ? peers : Array(peers.prefix(3))

        return VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 6) {
                Image(systemName: "wifi")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(PebbleTheme.accent)
                Text("Nearby on Local Network")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(.secondary)
                Spacer()
            }

            ForEach(visiblePeers) { peer in
                HStack(spacing: 10) {
                    Text(peer.displayName)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .lineLimit(1)
                    Spacer(minLength: 8)
                    Button("Connect") {
                        connectDiscoveredPeer(peer)
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                    .tint(PebbleTheme.accent)
                    .disabled(isSubmitting)
                }
                .padding(.vertical, 2)
            }

            if peers.count > 3 {
                Button(lanShowAll ? "Show Less" : "Show All (\(peers.count))") {
                    withAnimation(reduceMotion ? nil : .easeOut(duration: 0.18)) {
                        lanShowAll.toggle()
                    }
                }
                .buttonStyle(.borderless)
                .font(.caption.weight(.semibold))
                .foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, alignment: .center)
                .padding(.top, 2)
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
    }

    private var pairingStatusCard: some View {
        VStack(spacing: 12) {
            ProgressView()
                .controlSize(.regular)
            if let sas = client.pendingPairingSASCode, !sas.isEmpty {
                Text("Confirm on Computer")
                    .font(.headline)
                    .foregroundStyle(PebbleTheme.textPrimary)
                Text(formatPendingSASCode(sas))
                    .font(.system(size: 30, weight: .bold, design: .monospaced))
                    .tracking(4)
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .padding(.horizontal, 18)
                    .padding(.vertical, 10)
                    .background(PebbleTheme.surfaceElevated, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                    .overlay(
                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                            .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                    )
                Text("Match this code and approve with Touch ID or password on your computer.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
            } else {
                Text(pairingFromScan ? "Pairing with Computer…" : "Connecting…")
                    .font(.headline)
                    .foregroundStyle(PebbleTheme.textPrimary)
                Text(
                    pairingFromScan
                        ? "Exchanging mesh credentials and establishing a secure session."
                        : "Connecting to your remote desktop device."
                )
                .font(.footnote)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
            }
            Button("Cancel") {
                cancelPairing()
            }
            .buttonStyle(.bordered)
            .controlSize(.small)
            .padding(.top, 2)
        }
        .padding(18)
        .frame(maxWidth: .infinity)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 18, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
    }

    private func formatPendingSASCode(_ raw: String) -> String {
        let digits = raw.filter { !$0.isWhitespace }
        guard digits.count == 6 else { return digits }
        let idx = digits.index(digits.startIndex, offsetBy: 3)
        return "\(digits[..<idx]) \(digits[idx...])"
    }

    // MARK: - Manual Setup Native Form

    private var manualFormContainer: some View {
        NavigationStack {
            Form {
                if client.isUnauthorized {
                    Section {
                        VStack(alignment: .leading, spacing: 8) {
                            Label("Session Expired or Unauthorized", systemImage: "exclamationmark.shield.fill")
                                .font(.subheadline.weight(.semibold))
                                .foregroundStyle(PebbleTheme.warning)
                            Text("Your saved host requires a fresh pairing token. Scan the QR code on your computer to reconnect.")
                                .font(.footnote)
                                .foregroundStyle(.secondary)
                            Button {
                                errorMessage = ""
                                withAnimation(reduceMotion ? nil : .spring(response: 0.32, dampingFraction: 0.86)) {
                                    scanning = true
                                }
                            } label: {
                                Label("Scan QR to Re-Pair", systemImage: "qrcode.viewfinder")
                            }
                            .buttonStyle(.borderedProminent)
                            .controlSize(.small)
                            .tint(PebbleTheme.accent)
                        }
                        .padding(.vertical, 4)
                    }
                }

                if isSubmitting {
                    Section {
                        pairingStatusCard
                            .listRowInsets(EdgeInsets())
                            .listRowBackground(Color.clear)
                    }
                }

                if !uniqueLANPeers.isEmpty {
                    Section("Nearby on Local Network") {
                        ForEach(uniqueLANPeers) { peer in
                            HStack(spacing: 10) {
                                Text(peer.displayName)
                                    .font(.body.weight(.medium))
                                    .foregroundStyle(.primary)
                                    .lineLimit(1)
                                Spacer()
                                Button("Connect") {
                                    connectDiscoveredPeer(peer)
                                }
                                .buttonStyle(.borderedProminent)
                                .controlSize(.small)
                                .tint(PebbleTheme.accent)
                                .disabled(isSubmitting)
                            }
                        }
                    }
                }

                Section {
                    Button {
                        errorMessage = ""
                        withAnimation(reduceMotion ? nil : .spring(response: 0.32, dampingFraction: 0.86)) {
                            scanning.toggle()
                        }
                    } label: {
                        Label(scanning ? "Hide Scanner" : "Scan QR Code", systemImage: "qrcode.viewfinder")
                    }
                    .disabled(isSubmitting)

                    if scanning && !isSubmitting {
                        PebbleInlineQRScannerBox(
                            onCode: { handleScannedCode($0) },
                            onMessage: { errorMessage = $0 }
                        )
                        .frame(height: 300)
                        .listRowInsets(EdgeInsets())
                    }
                } header: {
                    Text("QR Pairing")
                } footer: {
                    Text("Scan the Pebble Mesh QR code displayed on your computer.")
                }

                Section {
                    TextField(
                        "Host Address or Pairing Link",
                        text: $addressDraft,
                        prompt: Text("http://192.168.x.x:7890 or pebble://pair?..."),
                        axis: .vertical
                    )
                    .font(AppFont.mono(.body))
                    .pebbleURLInputSemantics()
                    .lineLimit(2...5)

                    Button {
                        pastePairingLink()
                    } label: {
                        Label("Paste Link", systemImage: "doc.on.clipboard")
                    }

                    DisclosureGroup("More Options", isExpanded: $manualAdvOpen) {
                        TextField("Display Name (optional)", text: $labelDraft)
                            .autocorrectionDisabled(true)

                        SecureField("Session Token (optional)", text: $tokenDraft)
                            .pebbleNoAutocap()
                    }
                } header: {
                    Text("Manual Setup")
                } footer: {
                    if !infoHint.isEmpty {
                        Text(infoHint)
                            .foregroundStyle(PebbleTheme.accent)
                    } else if ParsedPairingURI.isValid(addressDraft) {
                        Text("Pebble pairing link detected. Tap Connect to join automatically.")
                            .foregroundStyle(PebbleTheme.accent)
                    } else {
                        Text("Enter a host URL on your LAN/Tailscale network or paste a pebble://pair link.")
                    }
                }

                if !errorMessage.isEmpty {
                    Section {
                        Label(errorMessage, systemImage: "exclamationmark.triangle.fill")
                            .font(.footnote)
                            .foregroundStyle(PebbleTheme.danger)
                    }
                }

                if !client.savedHosts.isEmpty {
                    Section("Saved Hosts") {
                        ForEach(client.savedHosts) { host in
                            let isSelected = host.url.lowercased() == client.hostURLString.lowercased()
                            Button {
                                connectDirect(url: host.url, name: host.name)
                            } label: {
                                HStack(spacing: 10) {
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(host.displayName)
                                            .font(.body.weight(isSelected ? .semibold : .regular))
                                            .foregroundStyle(.primary)
                                        Text(host.url)
                                            .font(.caption.monospaced())
                                            .foregroundStyle(.secondary)
                                            .lineLimit(1)
                                            .truncationMode(.middle)
                                    }
                                    Spacer()
                                    if isSelected {
                                        Image(systemName: "checkmark")
                                            .font(.footnote.weight(.bold))
                                            .foregroundStyle(PebbleTheme.accent)
                                    }
                                }
                            }
                            .swipeActions(edge: .trailing, allowsFullSwipe: false) {
                                Button(role: .destructive) {
                                    hostPendingDelete = host
                                } label: {
                                    Label("Remove", systemImage: "trash")
                                }
                            }
                        }
                    }
                }
            }
            .formStyle(.grouped)
            .navigationTitle("Manual Setup")
            .pebbleNavTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Back") {
                        scanning = false
                        withAnimation(reduceMotion ? nil : .spring(response: 0.34, dampingFraction: 0.88)) {
                            manualOpen = false
                        }
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Connect") {
                        submitManual()
                    }
                    .fontWeight(.semibold)
                    .disabled(isSubmitting || addressDraft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
        }
    }

    // MARK: - Actions

    private func handleScannedCode(_ raw: String) {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard ParsedPairingURI.isValid(trimmed) else {
            errorMessage = "Not a valid Pebble pairing QR code."
            return
        }
        platformHapticNotification(.success)
        errorMessage = ""
        infoHint = ""
        withAnimation(reduceMotion ? nil : .easeOut(duration: 0.2)) {
            scanning = false
        }
        joinPairingURI(trimmed, fromScan: true)
    }

    private func pastePairingLink() {
        errorMessage = ""
        let raw = platformReadClipboardString()
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .replacingOccurrences(of: "[\\r\\n]+", with: "", options: .regularExpression)
        guard !raw.isEmpty else {
            infoHint = "Clipboard is empty."
            return
        }
        infoHint = ""
        addressDraft = raw
    }

    private func submitManual() {
        let trimmed = addressDraft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            errorMessage = "Enter a host address or paste a pairing link."
            return
        }
        errorMessage = ""
        infoHint = ""

        if ParsedPairingURI.isValid(trimmed) {
            joinPairingURI(trimmed, fromScan: false)
        } else {
            let cleanLabel = labelDraft.trimmingCharacters(in: .whitespacesAndNewlines)
            let cleanToken = tokenDraft.trimmingCharacters(in: .whitespacesAndNewlines)
            connectDirect(
                url: trimmed,
                name: cleanLabel.isEmpty ? nil : cleanLabel,
                token: cleanToken.isEmpty ? nil : cleanToken
            )
        }
    }

    private func joinPairingURI(_ uri: String, fromScan: Bool) {
        pairingTask?.cancel()
        pairingFromScan = fromScan
        isSubmitting = true
        errorMessage = ""

        pairingTask = Task {
            do {
                _ = try await client.joinViaPairingURI(uri)
                guard !Task.isCancelled else { return }
                platformHapticNotification(.success)
                isSubmitting = false
                pairingFromScan = false
                pairingTask = nil
                if !isGate {
                    dismiss()
                }
                onConnected?()
            } catch {
                guard !Task.isCancelled else { return }
                platformHapticNotification(.error)
                isSubmitting = false
                pairingFromScan = false
                pairingTask = nil
                errorMessage = error.localizedDescription
            }
        }
    }

    private func connectDiscoveredPeer(_ peer: FastLANDiscoveredPeer) {
        client.connectToDiscoveredPeer(peer)
        if !isGate {
            dismiss()
        }
        onConnected?()
    }

    private func connectDirect(url: String, name: String? = nil, token: String? = nil) {
        let trimmed = url.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        client.setHostURL(trimmed, displayName: name, token: token)
        client.connect()
        if !isGate {
            dismiss()
        }
        onConnected?()
    }

    private func cancelPairing() {
        pairingTask?.cancel()
        pairingTask = nil
        withAnimation(reduceMotion ? nil : .easeOut(duration: 0.18)) {
            isSubmitting = false
            pairingFromScan = false
        }
        errorMessage = ""
    }
}
