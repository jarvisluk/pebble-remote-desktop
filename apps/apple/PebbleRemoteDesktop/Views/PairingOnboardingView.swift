import PebbleDesktopKit
import SwiftUI

/// Pebble-aligned Mesh pairing & onboarding experience.
/// Serves both as the full-screen onboarding gate (`isGate == true`) when no mesh host is configured
/// and as the sheet (`isGate == false`) when pairing another computer.
/// Never bypasses Mesh pairing to enter the main workspace without an approved session.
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
    @State private var joinExpanded: Bool = false
    @State private var lanShowAll: Bool = false

    @State private var addressDraft: String = ""
    @State private var labelDraft: String = ""
    @State private var tokenDraft: String = ""
    @State private var errorMessage: String = ""
    @State private var infoHint: String = ""
    @State private var isSubmitting: Bool = false
    @State private var isStartingLocalHost: Bool = false
    @State private var isLinkingLocalPebble: Bool = false
    @State private var localPebbleMesh: LocalSiblingMeshInfo? = nil
    @State private var pairingFromScan: Bool = false
    @State private var pairingTask: Task<Void, Never>? = nil
    @State private var hostPendingDelete: SavedHost? = nil
    @State private var pendingConflictURI: ParsedPairingURI? = nil

    private var uniqueLANPeers: [FastLANDiscoveredPeer] {
        deduplicatedLANPeers(client.lanBrowser.peers)
    }

    private var useDesktopSetupCards: Bool {
        isGate && platformHasLocalHostDaemon
    }

    private var showHero: Bool {
        !manualOpen
    }

    var body: some View {
        ZStack {
            if useDesktopSetupCards {
                desktopSetupContainer
            } else if showHero {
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
        .animation(PebbleMotion.resolved(PebbleMotion.sheet, reduceMotion: reduceMotion), value: showHero)
        .onAppear {
            if platformSupportsQRScanner && (startScan || ProcessInfo.processInfo.arguments.contains("--start-scan")) {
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
        .confirmationDialog(
            "Choose Mesh Network",
            isPresented: Binding(
                get: { pendingConflictURI != nil },
                set: { if !$0 { pendingConflictURI = nil } }
            ),
            titleVisibility: .visible
        ) {
            if let parsed = pendingConflictURI {
                let targetName = parsed.hostname.isEmpty ? "Scanned Mesh" : parsed.hostname
                Button("Join \(targetName) (\(parsed.meshSize) devices)") {
                    let target = parsed
                    pendingConflictURI = nil
                    executeJoinPairingURI(target.rawURI, fromScan: pairingFromScan)
                }
                Button("Add \(targetName) to My Mesh (\(client.currentMeshSize) devices)") {
                    let target = parsed
                    pendingConflictURI = nil
                    executePullPairingURI(target, fromScan: pairingFromScan)
                }
                Button("Cancel", role: .cancel) {
                    pendingConflictURI = nil
                }
            }
        } message: {
            Text("Both devices already belong to different multi-device Mesh networks. Choose which network to keep.")
        }
    }

    // MARK: - Desktop Mesh Setup Flow (Matches Pebble MacSetupView)

    private var desktopSetupContainer: some View {
        GeometryReader { geo in
            ScrollView {
                VStack(spacing: 24) {
                    Spacer(minLength: 16)

                    VStack(spacing: 12) {
                        PebbleMascotView(
                            size: 88,
                            mood: (isSubmitting || isStartingLocalHost || isLinkingLocalPebble) ? .connected : (!errorMessage.isEmpty ? .error : .idle)
                        )
                        .frame(width: 88, height: 88)

                        Text("Pebble Remote Desktop")
                            .font(AppFont.font(.hero, weight: .bold))
                            .foregroundStyle(PebbleTheme.textPrimary)

                        Text("Join an existing Pebble Mesh on your local network, or set up this computer as a new Mesh host.")
                            .font(AppFont.font(.secondary))
                            .foregroundStyle(PebbleTheme.textSecondary)
                            .multilineTextAlignment(.center)
                    }

                    if isSubmitting || isStartingLocalHost || isLinkingLocalPebble {
                        pairingStatusCard
                    } else {
                        VStack(spacing: 12) {
                            if let sibling = localPebbleMesh {
                                desktopLocalPebbleLinkCard(sibling)
                            }
                            desktopLANDiscoveryCard
                            desktopCreateMeshCard
                            desktopJoinMeshCard
                        }
                    }

                    if !errorMessage.isEmpty {
                        HStack(spacing: 8) {
                            Image(systemName: "exclamationmark.triangle.fill")
                                .foregroundStyle(PebbleTheme.danger)
                            Text(errorMessage)
                                .font(AppFont.font(.secondary))
                                .foregroundStyle(PebbleTheme.danger)
                            Spacer(minLength: 0)
                        }
                        .padding(14)
                        .frame(maxWidth: .infinity)
                        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
                    }

                    Spacer(minLength: 16)
                }
                .frame(maxWidth: 480)
                .padding(.horizontal, 24)
                .padding(.vertical, 16)
                .frame(maxWidth: .infinity, minHeight: geo.size.height)
            }
        }
        .background(PebbleTheme.bgPrimary.ignoresSafeArea())
        .navigationTitle("")
        .task {
            localPebbleMesh = await platformDetectLocalPebbleMesh()
        }
    }

    private func desktopLocalPebbleLinkCard(_ sibling: LocalSiblingMeshInfo) -> some View {
        let busy = isSubmitting || isStartingLocalHost || isLinkingLocalPebble
        let statusLine: String = {
            var parts = [sibling.nodeName]
            if sibling.isRunning {
                if sibling.peerCount > 0 {
                    parts.append("\(sibling.peerCount) connected \(sibling.peerCount == 1 ? "peer" : "peers")")
                } else {
                    parts.append("Running on this computer")
                }
            } else {
                parts.append("Configured on this computer")
            }
            if let shortID = sibling.peerIDShort, !shortID.isEmpty {
                parts.append(shortID)
            }
            return parts.joined(separator: " · ")
        }()

        return VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 10) {
                Image(systemName: "link.circle")
                    .font(AppFont.font(.title, weight: .semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                VStack(alignment: .leading, spacing: 2) {
                    Text("Existing \(sibling.appName) Mesh Detected")
                        .font(AppFont.font(.cardTitle, weight: .semibold))
                        .foregroundStyle(PebbleTheme.textPrimary)
                    Text("This computer is already in a Pebble Mesh. Join it directly without verification code.")
                        .font(AppFont.font(.secondary))
                        .foregroundStyle(PebbleTheme.textSecondary)
                }
                Spacer()
            }

            HStack(spacing: 6) {
                Circle()
                    .fill(sibling.isRunning ? PebbleTheme.success : PebbleTheme.textMuted)
                    .frame(width: 7, height: 7)
                Text(statusLine)
                    .font(AppFont.mono(.caption))
                    .foregroundStyle(PebbleTheme.textSecondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 7)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(PebbleTheme.surfaceElevated, in: RoundedRectangle(cornerRadius: 10, style: .continuous))

            Button {
                linkLocalPebbleMesh()
            } label: {
                Text("Join This Computer's Mesh")
                    .font(AppFont.font(.body, weight: .semibold))
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .tint(PebbleTheme.accent)
            .pebbleProminentForeground(disabled: busy)
            .controlSize(platformControlSize)
            .disabled(busy)
        }
        .padding(16)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 20, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                .allowsHitTesting(false)
        )
    }

    private var desktopLANDiscoveryCard: some View {
        let peers = uniqueLANPeers
        return VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Image(systemName: "wifi")
                    .font(AppFont.font(.cardTitle, weight: .semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                Text("Nearby on Local Network")
                    .font(AppFont.font(.cardTitle, weight: .semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                Spacer()
                Button("Rescan") {
                    client.lanBrowser.rescan()
                }
                .buttonStyle(.bordered)
                .controlSize(platformControlSize)
            }

            if peers.isEmpty {
                Text("Searching for Pebble Mesh devices on your local network…")
                    .font(AppFont.font(.secondary))
                    .foregroundStyle(PebbleTheme.textSecondary)
            } else {
                VStack(spacing: 8) {
                    ForEach(peers) { peer in
                        HStack(spacing: 10) {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(peer.displayName)
                                    .font(AppFont.font(.body, weight: .semibold))
                                    .foregroundStyle(PebbleTheme.textPrimary)
                                    .lineLimit(1)
                                Text(peer.host)
                                    .font(AppFont.mono(.caption))
                                    .foregroundStyle(PebbleTheme.textMuted)
                                    .lineLimit(1)
                            }
                            Spacer()
                            Button("Join") {
                                joinDiscoveredPeer(peer)
                            }
                            .buttonStyle(.borderedProminent)
                            .tint(PebbleTheme.accent)
                            .pebbleProminentForeground(disabled: isSubmitting || isStartingLocalHost)
                            .controlSize(platformControlSize)
                            .disabled(isSubmitting || isStartingLocalHost)
                        }
                        .padding(10)
                        .background(PebbleTheme.surfaceElevated, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                    }
                }
            }
        }
        .padding(16)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
    }

    private var desktopCreateMeshCard: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 10) {
                Image(systemName: "laptopcomputer")
                    .font(AppFont.font(.title, weight: .semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                VStack(alignment: .leading, spacing: 2) {
                    Text("Create New Mesh")
                        .font(AppFont.font(.cardTitle, weight: .semibold))
                        .foregroundStyle(PebbleTheme.textPrimary)
                    Text("Start Pebble Remote Desktop on this computer so other devices can pair with it.")
                        .font(AppFont.font(.secondary))
                        .foregroundStyle(PebbleTheme.textSecondary)
                }
                Spacer()
            }

            Button {
                startLocalMeshHost()
            } label: {
                Text("Use This Computer as Host")
                    .font(AppFont.font(.body, weight: .semibold))
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .tint(PebbleTheme.accent)
            .pebbleProminentForeground(disabled: isSubmitting || isStartingLocalHost)
            .controlSize(platformControlSize)
            .disabled(isSubmitting || isStartingLocalHost)
        }
        .padding(16)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
    }

    private var desktopJoinMeshCard: some View {
        VStack(alignment: .leading, spacing: 12) {
            Button {
                PebbleMotion.withMotion(PebbleMotion.panel, reduceMotion: reduceMotion) {
                    joinExpanded.toggle()
                }
            } label: {
                HStack(spacing: 10) {
                    Image(systemName: "network")
                        .font(AppFont.font(.title, weight: .semibold))
                        .foregroundStyle(PebbleTheme.textPrimary)
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Join Existing Mesh")
                            .font(AppFont.font(.cardTitle, weight: .semibold))
                            .foregroundStyle(PebbleTheme.textPrimary)
                        Text("Paste a pebble://pair invite link or enter a local host address.")
                            .font(AppFont.font(.secondary))
                            .foregroundStyle(PebbleTheme.textSecondary)
                    }
                    Spacer()
                    Image(systemName: joinExpanded ? "chevron.up" : "chevron.down")
                        .font(AppFont.font(.caption, weight: .semibold))
                        .foregroundStyle(PebbleTheme.textMuted)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if joinExpanded {
                Rectangle()
                    .fill(PebbleTheme.borderSubtle)
                    .frame(height: 1)

                VStack(alignment: .leading, spacing: 10) {
                    HStack(spacing: 8) {
                        TextField("pebble://pair?... or http://192.168.x.x:7890", text: $addressDraft)
                            .textFieldStyle(.roundedBorder)
                            .font(AppFont.mono(.secondary))
                            .pebbleURLInputSemantics()

                        Button("Paste Link") {
                            pastePairingLink()
                        }
                        .buttonStyle(.bordered)
                        .controlSize(platformControlSize)
                    }

                    Text(
                        ParsedPairingURI.isValid(addressDraft)
                            ? "Pebble pairing link detected. Host confirmation and verification code required."
                            : "Requires a 6-digit verification code and explicit approval on the host computer."
                    )
                    .font(AppFont.font(.caption))
                    .foregroundStyle(PebbleTheme.textSecondary)

                    let canJoin = !isSubmitting && !isStartingLocalHost && !addressDraft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                    Button {
                        submitManual()
                    } label: {
                        Text("Pair & Join Mesh")
                            .font(AppFont.font(.body, weight: .semibold))
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(PebbleTheme.accent)
                    .pebbleProminentForeground(disabled: !canJoin)
                    .controlSize(platformControlSize)
                    .disabled(!canJoin)
                }
            }
        }
        .padding(16)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
    }

    // MARK: - Hero Onboarding Container (iOS / Add Computer Sheet)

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

    private var freshHeroContent: some View {
        VStack(spacing: 0) {
            ZStack {
                if platformSupportsQRScanner && scanning && !isSubmitting {
                    PebbleInlineQRScannerBox(
                        onCode: { handleScannedCode($0) },
                        onMessage: { errorMessage = $0 }
                    )
                    .frame(maxWidth: 512, maxHeight: .infinity)
                    .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
                    .overlay(
                        RoundedRectangle(cornerRadius: 16, style: .continuous)
                            .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                            .allowsHitTesting(false)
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

                                    Text("Pebble Desktop")
                                        .font(PebbleTheme.heroFont(.bold))
                                        .foregroundStyle(PebbleTheme.textPrimary)
                                        .multilineTextAlignment(.center)

                                    Text("Control your computers and autofill vault secrets seamlessly over your local network or Pebble Mesh.")
                                        .font(AppFont.font(.secondary))
                                        .foregroundStyle(PebbleTheme.textSecondary)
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

            if !isSubmitting {
                VStack(spacing: 10) {
                    if platformSupportsQRScanner {
                        Button {
                            errorMessage = ""
                            infoHint = ""
                            PebbleMotion.withMotion(PebbleMotion.panel, reduceMotion: reduceMotion) {
                                scanning.toggle()
                            }
                        } label: {
                            HStack(spacing: 8) {
                                Image(systemName: scanning ? "chevron.up" : "qrcode.viewfinder")
                                    .font(AppFont.font(.body, weight: .semibold))
                                Text(scanning ? "Hide Scanner" : "Scan QR Code")
                                    .font(AppFont.font(.body, weight: .semibold))
                            }
                            .foregroundStyle(PebbleTheme.onAccent)
                            .frame(maxWidth: .infinity)
                        }
                        .buttonStyle(.borderedProminent)
                        .buttonBorderShape(.roundedRectangle(radius: 14))
                        .controlSize(.large)
                        .tint(PebbleTheme.accent)
                    }

                    Button {
                        errorMessage = ""
                        infoHint = ""
                        scanning = false
                        PebbleMotion.withMotion(PebbleMotion.sheet, reduceMotion: reduceMotion) {
                            manualOpen = true
                        }
                    } label: {
                        Text(platformSupportsQRScanner ? "Manual Setup" : "Paste Invite Link or Address")
                            .font(AppFont.font(.body, weight: .medium))
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.bordered)
                    .buttonBorderShape(.roundedRectangle(radius: 14))
                    .controlSize(.large)

                    if !errorMessage.isEmpty {
                        Text(errorMessage)
                            .font(AppFont.font(.caption))
                            .foregroundStyle(PebbleTheme.danger)
                            .multilineTextAlignment(.center)
                            .padding(.top, 4)
                    } else if !infoHint.isEmpty {
                        Text(infoHint)
                            .font(AppFont.font(.caption))
                            .foregroundStyle(PebbleTheme.textSecondary)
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
                    .font(AppFont.font(.caption, weight: .semibold))
                    .foregroundStyle(PebbleTheme.success)
                Text("Nearby on Local Network")
                    .font(AppFont.font(.secondary, weight: .semibold))
                    .foregroundStyle(PebbleTheme.textSecondary)
                Spacer()
            }

            ForEach(visiblePeers) { peer in
                HStack(spacing: 10) {
                    Text(peer.displayName)
                        .font(AppFont.font(.body, weight: .semibold))
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .lineLimit(1)
                    Spacer(minLength: 8)
                    Button("Join") {
                        joinDiscoveredPeer(peer)
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(platformControlSize)
                    .tint(PebbleTheme.accent)
                    .foregroundStyle(PebbleTheme.onAccent)
                    .disabled(isSubmitting)
                }
                .padding(.vertical, 2)
            }

            if peers.count > 3 {
                Button(lanShowAll ? "Show Less" : "Show All (\(peers.count))") {
                    PebbleMotion.withMotion(PebbleMotion.fast, reduceMotion: reduceMotion) {
                        lanShowAll.toggle()
                    }
                }
                .buttonStyle(.borderless)
                .font(AppFont.font(.caption, weight: .semibold))
                .foregroundStyle(PebbleTheme.textSecondary)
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
                .allowsHitTesting(false)
        )
    }

    private var pairingStatusCard: some View {
        VStack(spacing: 12) {
            if let sas = client.pendingPairingSASCode, !sas.isEmpty {
                let targetHost = (client.pendingPairingHostName?.isEmpty == false)
                    ? client.pendingPairingHostName!
                    : "your computer"
                Text("Confirm on \(targetHost)")
                    .font(AppFont.font(.cardTitle, weight: .bold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                Text("Match this 6-digit verification code and approve the pairing request on \(targetHost).")
                    .font(AppFont.font(.secondary))
                    .foregroundStyle(PebbleTheme.textSecondary)
                    .multilineTextAlignment(.center)
                VStack(spacing: 4) {
                    Text("Verification Code")
                        .font(AppFont.font(.caption))
                        .foregroundStyle(PebbleTheme.textMuted)
                    Text(PebblePairingHelpers.formatSASCode(sas))
                        .font(.system(size: 30, weight: .bold, design: .monospaced))
                        .tracking(4)
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .pebbleNumericTransition()
                        .animation(PebbleMotion.resolved(PebbleMotion.fast, reduceMotion: reduceMotion), value: sas)
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, 14)
                .padding(.horizontal, 18)
                .background(PebbleTheme.surfaceElevated, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                ProgressView()
                    .controlSize(platformInlineProgressControlSize)
            } else {
                ProgressView()
                    .controlSize(platformInlineProgressControlSize)
                Text(
                    isLinkingLocalPebble
                        ? "Joining Local Pebble Mesh…"
                        : (isStartingLocalHost
                            ? "Starting Local Mesh Host…"
                            : (pairingFromScan ? "Pairing with Computer…" : "Requesting Mesh Pairing…"))
                )
                .font(AppFont.font(.cardTitle, weight: .semibold))
                .foregroundStyle(PebbleTheme.textPrimary)
                Text(
                    isLinkingLocalPebble
                        ? "Linking with this computer's existing Pebble Mesh."
                        : (isStartingLocalHost
                            ? "Initializing local Pebble Remote Desktop daemon."
                            : "Waiting for host verification code and explicit approval.")
                )
                .font(AppFont.font(.secondary))
                .foregroundStyle(PebbleTheme.textSecondary)
                .multilineTextAlignment(.center)
            }
            Button("Cancel") {
                cancelPairing()
            }
            .buttonStyle(.bordered)
            .controlSize(platformControlSize)
            .padding(.top, 2)
        }
        .padding(18)
        .frame(maxWidth: .infinity)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 18, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                .allowsHitTesting(false)
        )
    }

    // MARK: - Manual Setup Native Form

    private var manualFormContainer: some View {
        NavigationStack {
            Form {
                if client.isUnauthorized {
                    Section {
                        VStack(alignment: .leading, spacing: 8) {
                            Label("Session Expired or Unauthorized", systemImage: "exclamationmark.shield.fill")
                                .font(AppFont.font(.secondary, weight: .semibold))
                                .foregroundStyle(PebbleTheme.warning)
                            Text("Your saved host requires a fresh pairing approval. Pair again via QR code or local network.")
                                .font(AppFont.font(.caption))
                                .foregroundStyle(PebbleTheme.textSecondary)
                            if platformSupportsQRScanner {
                                Button {
                                    errorMessage = ""
                                    withAnimation(reduceMotion ? nil : .spring(response: 0.32, dampingFraction: 0.86)) {
                                        scanning = true
                                    }
                                } label: {
                                    Label("Scan QR to Re-Pair", systemImage: "qrcode.viewfinder")
                                        .foregroundStyle(PebbleTheme.onAccent)
                                }
                                .buttonStyle(.borderedProminent)
                                .controlSize(platformControlSize)
                                .tint(PebbleTheme.accent)
                            }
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
                                    .font(AppFont.font(.body, weight: .medium))
                                    .foregroundStyle(PebbleTheme.textPrimary)
                                    .lineLimit(1)
                                Spacer()
                                Button("Join") {
                                    joinDiscoveredPeer(peer)
                                }
                                .buttonStyle(.borderedProminent)
                                .controlSize(platformControlSize)
                                .tint(PebbleTheme.accent)
                                .foregroundStyle(PebbleTheme.onAccent)
                                .disabled(isSubmitting)
                            }
                        }
                    }
                }

                if platformSupportsQRScanner {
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
                }

                Section {
                    TextField(
                        "Pairing Link or Host Address",
                        text: $addressDraft,
                        prompt: Text("pebble://pair?... or http://192.168.x.x:7890"),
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
                    Text("Manual Pairing")
                } footer: {
                    if !infoHint.isEmpty {
                        Text(infoHint)
                            .foregroundStyle(PebbleTheme.textPrimary)
                    } else if ParsedPairingURI.isValid(addressDraft) {
                        Text("Pebble pairing link detected. Tap Pair to request host approval.")
                            .foregroundStyle(PebbleTheme.success)
                    } else {
                        Text("Paste a pebble://pair link or enter a local host URL to initiate 6-digit SAS Mesh pairing.")
                    }
                }

                if !errorMessage.isEmpty {
                    Section {
                        Label(errorMessage, systemImage: "exclamationmark.triangle.fill")
                            .font(AppFont.font(.caption))
                            .foregroundStyle(PebbleTheme.danger)
                    }
                }

                if !client.savedHosts.isEmpty {
                    Section("Saved Hosts") {
                        ForEach(client.savedHosts) { host in
                            let isSelected = host.url.lowercased() == client.hostURLString.lowercased()
                            Button {
                                reconnectSavedHost(host)
                            } label: {
                                HStack(spacing: 10) {
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(host.displayName)
                                            .font(AppFont.font(.body, weight: isSelected ? .semibold : .regular))
                                            .foregroundStyle(PebbleTheme.textPrimary)
                                        Text(host.url)
                                            .font(AppFont.mono(.caption))
                                            .foregroundStyle(PebbleTheme.textSecondary)
                                            .lineLimit(1)
                                            .truncationMode(.middle)
                                    }
                                    Spacer()
                                    if isSelected {
                                        Image(systemName: "checkmark")
                                            .font(AppFont.font(.caption, weight: .bold))
                                            .foregroundStyle(PebbleTheme.textPrimary)
                                    }
                                }
                            }
                            .swipeActions(edge: .trailing, allowsFullSwipe: false) {
                                Button(role: .destructive) {
                                    hostPendingDelete = host
                                } label: {
                                    Label("Remove", systemImage: "trash")
                                }
                                .tint(PebbleTheme.danger)
                            }
                        }
                    }
                }
            }
            .formStyle(.grouped)
            .navigationTitle("Manual Pairing")
            .pebbleNavTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Back") {
                        scanning = false
                        PebbleMotion.withMotion(PebbleMotion.sheet, reduceMotion: reduceMotion) {
                            manualOpen = false
                        }
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Pair") {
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
        guard ParsedPairingURI.isValid(trimmed) || ParsedMeshInviteURI.isValid(trimmed) else {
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

        if ParsedPairingURI.isValid(trimmed) || ParsedMeshInviteURI.isValid(trimmed) {
            joinPairingURI(trimmed, fromScan: false)
            return
        }

        let cleanLabel = labelDraft.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanToken = tokenDraft.trimmingCharacters(in: .whitespacesAndNewlines)

        if !cleanToken.isEmpty {
            verifyAndConnectDirect(
                url: trimmed,
                name: cleanLabel.isEmpty ? nil : cleanLabel,
                token: cleanToken
            )
        } else {
            joinLANURL(trimmed, name: cleanLabel.isEmpty ? nil : cleanLabel)
        }
    }

    private func startLocalMeshHost() {
        pairingTask?.cancel()
        isStartingLocalHost = true
        isLinkingLocalPebble = false
        isSubmitting = false
        errorMessage = ""

        pairingTask = Task {
            do {
                try await client.connectToLocalHostDaemon()
                guard !Task.isCancelled else { return }
                isStartingLocalHost = false
                pairingTask = nil
                if !isGate {
                    dismiss()
                }
                onConnected?()
            } catch {
                guard !Task.isCancelled else { return }
                isStartingLocalHost = false
                pairingTask = nil
                errorMessage = error.localizedDescription
            }
        }
    }

    private func linkLocalPebbleMesh() {
        pairingTask?.cancel()
        isLinkingLocalPebble = true
        isStartingLocalHost = false
        isSubmitting = false
        errorMessage = ""

        pairingTask = Task {
            do {
                try await client.connectToLocalLinkedPebbleMesh()
                guard !Task.isCancelled else { return }
                isLinkingLocalPebble = false
                pairingTask = nil
                if !isGate {
                    dismiss()
                }
                onConnected?()
            } catch {
                guard !Task.isCancelled else { return }
                isLinkingLocalPebble = false
                pairingTask = nil
                errorMessage = error.localizedDescription
            }
        }
    }

    private func joinPairingURI(_ uri: String, fromScan: Bool) {
        let parsed: ParsedPairingURI
        if let v1 = ParsedPairingURI.parse(uri) {
            parsed = v1
        } else if let invite = ParsedMeshInviteURI.parse(uri) {
            guard let preferredHost = MobileTunnelBridge.preferredHostURL(from: invite), !preferredHost.isEmpty else {
                errorMessage = "No reachable Pebble Mesh address was found in this invite."
                return
            }
            parsed = ParsedPairingURI(
                rawURI: uri,
                hostUrl: preferredHost,
                token: invite.enrollToken,
                peerId: invite.peerId,
                hostname: invite.name,
                inviteId: "",
                meshId: invite.meshId,
                meshSize: invite.meshSize,
                peerCount: invite.peerCount,
                pebbleLinked: invite.pebbleLinked
            )
        } else {
            errorMessage = "Not a valid Pebble pairing QR code."
            return
        }
        let targetCtx = PebblePairingNodeContext(
            peerId: parsed.peerId,
            meshId: parsed.meshId,
            meshName: parsed.hostname,
            meshSize: parsed.meshSize,
            peerCount: parsed.peerCount ?? max(0, parsed.meshSize - 1),
            pebbleLinked: parsed.pebbleLinked,
            hostUrl: parsed.hostUrl
        )
        let direction = PebblePairingPreflight.resolveDirection(
            local: client.currentPairingNodeContext(),
            target: targetCtx
        )
        switch direction {
        case .sameMesh:
            infoHint = "This device is already in your Mesh network."
        case .joinTarget:
            executeJoinPairingURI(parsed.rawURI, fromScan: fromScan)
        case .pullTarget:
            executePullPairingURI(parsed, fromScan: fromScan)
        case .choose:
            pairingFromScan = fromScan
            pendingConflictURI = parsed
        }
    }

    private func executeJoinPairingURI(_ uri: String, fromScan: Bool) {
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

    private func executePullPairingURI(_ parsed: ParsedPairingURI, fromScan: Bool) {
        pairingTask?.cancel()
        pairingFromScan = fromScan
        isSubmitting = true
        errorMessage = ""

        pairingTask = Task {
            do {
                _ = try await client.pullHostIntoCurrentMesh(parsed)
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

    private func joinDiscoveredPeer(_ peer: FastLANDiscoveredPeer) {
        pairingTask?.cancel()
        pairingFromScan = false
        isSubmitting = true
        errorMessage = ""

        pairingTask = Task {
            do {
                _ = try await client.joinDiscoveredLANPeer(peer)
                guard !Task.isCancelled else { return }
                platformHapticNotification(.success)
                isSubmitting = false
                pairingTask = nil
                if !isGate {
                    dismiss()
                }
                onConnected?()
            } catch {
                guard !Task.isCancelled else { return }
                platformHapticNotification(.error)
                isSubmitting = false
                pairingTask = nil
                errorMessage = error.localizedDescription
            }
        }
    }

    private func joinLANURL(_ rawURL: String, name: String? = nil) {
        pairingTask?.cancel()
        pairingFromScan = false
        isSubmitting = true
        errorMessage = ""

        pairingTask = Task {
            do {
                _ = try await client.joinLANHostURL(rawURL, displayName: name)
                guard !Task.isCancelled else { return }
                platformHapticNotification(.success)
                isSubmitting = false
                pairingTask = nil
                if !isGate {
                    dismiss()
                }
                onConnected?()
            } catch {
                guard !Task.isCancelled else { return }
                platformHapticNotification(.error)
                isSubmitting = false
                pairingTask = nil
                errorMessage = error.localizedDescription
            }
        }
    }

    private func verifyAndConnectDirect(url: String, name: String?, token: String) {
        pairingTask?.cancel()
        pairingFromScan = false
        isSubmitting = true
        errorMessage = ""

        pairingTask = Task {
            do {
                try await client.verifyAndConnectWithToken(url: url, displayName: name, token: token)
                guard !Task.isCancelled else { return }
                platformHapticNotification(.success)
                isSubmitting = false
                pairingTask = nil
                if !isGate {
                    dismiss()
                }
                onConnected?()
            } catch {
                guard !Task.isCancelled else { return }
                platformHapticNotification(.error)
                isSubmitting = false
                pairingTask = nil
                errorMessage = error.localizedDescription
            }
        }
    }

    private func reconnectSavedHost(_ host: SavedHost) {
        client.setHostURL(host.url, displayName: host.name)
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
            isStartingLocalHost = false
            isLinkingLocalPebble = false
            pairingFromScan = false
        }
        errorMessage = ""
    }
}
