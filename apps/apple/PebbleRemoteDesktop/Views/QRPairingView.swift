import AVFoundation
import CoreImage
import CoreImage.CIFilterBuiltins
import PebbleDesktopKit
import SwiftUI

// MARK: - CoreImage QR Code Generator

enum PebbleQRCodeRenderer {
    private static let context = CIContext(options: [.useSoftwareRenderer: false])

    static func makeCGImage(from string: String) -> CGImage? {
        guard !string.isEmpty, let data = string.data(using: .utf8) else { return nil }
        let filter = CIFilter.qrCodeGenerator()
        filter.setValue(data, forKey: "inputMessage")
        filter.setValue("M", forKey: "inputCorrectionLevel")
        guard let outputImage = filter.outputImage else { return nil }

        // Integer nearest-neighbor scaling produces razor-sharp QR modules with zero blur.
        let scale: CGFloat = 10
        let scaled = outputImage.transformed(by: CGAffineTransform(scaleX: scale, y: scale))
        return context.createCGImage(scaled, from: scaled.extent)
    }
}

// MARK: - Pebble QR Code Generator Card (macOS & iOS)

struct PebbleQRCodeView: View {
    @EnvironmentObject var client: RemoteClient

    var autoGenerateOnAppear: Bool = true
    @State private var isGenerating: Bool = false
    @State private var errorText: String? = nil
    @State private var copiedFeedback: Bool = false
    @State private var cachedQRImage: CGImage? = nil
    @State private var cachedQRURI: String = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 10) {
                PebbleMascotView(size: 32, mood: .connected)
                    .frame(width: 32, height: 32)

                VStack(alignment: .leading, spacing: 2) {
                    Text("Mesh QR Pairing")
                        .font(PebbleTheme.headlineFont(.bold))
                        .foregroundStyle(PebbleTheme.textPrimary)
                    Text("Use Pebble Desktop on iPhone or iPad to scan and join")
                        .font(PebbleTheme.captionFont(.regular))
                        .foregroundStyle(PebbleTheme.textMuted)
                        .lineLimit(2)
                }

                Spacer(minLength: 8)

                Button {
                    Task { await generateInvite() }
                } label: {
                    HStack(spacing: 5) {
                        if isGenerating {
                            ProgressView()
                                .controlSize(platformInlineProgressControlSize)
                        } else {
                            Image(systemName: "arrow.clockwise")
                                .font(AppFont.font(.caption, weight: .semibold))
                        }
                        Text("Refresh QR")
                            .font(AppFont.font(.caption, weight: .semibold))
                    }
                }
                .buttonStyle(.bordered)
                .buttonBorderShape(.capsule)
                .controlSize(platformControlSize)
                .frame(minHeight: platformMinHitTarget)
                .disabled(isGenerating)
            }

            if let invite = client.activeInvite, !invite.uri.isEmpty {
                VStack(spacing: 12) {
                    ZStack {
                        RoundedRectangle(cornerRadius: 18, style: .continuous)
                            .fill(Color.white)
                            .frame(width: 212, height: 212)
                            .shadow(color: .black.opacity(0.22), radius: 12, y: 4)

                        if let cgImage = (cachedQRURI == invite.uri ? cachedQRImage : nil) {
                            Image(decorative: cgImage, scale: 1.0)
                                .interpolation(.none)
                                .resizable()
                                .scaledToFit()
                                .frame(width: 184, height: 184)
                                .opacity(invite.remainingSeconds(at: Date()) <= 0 ? 0.25 : 1.0)
                        } else {
                            Image(systemName: "qrcode")
                                .font(AppFont.font(.hero))
                                .foregroundStyle(Color.black.opacity(0.6))
                        }

                        TimelineView(.periodic(from: .now, by: 1.0)) { timeline in
                            if invite.remainingSeconds(at: timeline.date) <= 0 {
                                VStack(spacing: 6) {
                                    Text("QR Expired")
                                        .font(PebbleTheme.headlineFont(.bold))
                                        .foregroundStyle(Color(hex: "#171717"))
                                    Button {
                                        Task { await generateInvite() }
                                    } label: {
                                        Text("Generate New")
                                            .foregroundStyle(PebbleTheme.onAccent)
                                    }
                                    .buttonStyle(.borderedProminent)
                                    .tint(PebbleTheme.accent)
                                    .controlSize(platformControlSize)
                                }
                                .padding(12)
                                .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                            }
                        }
                    }
                    .frame(maxWidth: .infinity)

                    VStack(spacing: 6) {
                        HStack(spacing: 8) {
                            TimelineView(.periodic(from: .now, by: 1.0)) { timeline in
                                let remaining = invite.remainingSeconds(at: timeline.date)
                                let expired = remaining <= 0
                                PebbleStatusPill(
                                    expired ? "Expired" : "Expires in \(formatCountdown(remaining))",
                                    color: expired ? PebbleTheme.warning : PebbleTheme.accent,
                                    systemImage: expired ? "clock.badge.exclamationmark" : "clock"
                                )
                            }

                            if !invite.hostname.isEmpty {
                                PebbleStatusPill(
                                    invite.hostname,
                                    color: PebbleTheme.textSecondary,
                                    systemImage: "desktopcomputer",
                                    showDot: false
                                )
                            }
                        }

                        Text(invite.hostUrl.isEmpty ? client.hostURLString : invite.hostUrl)
                            .font(AppFont.mono(.caption))
                            .foregroundStyle(PebbleTheme.textMuted)
                            .lineLimit(1)
                            .truncationMode(.middle)

                        Button {
                            copyToClipboard(invite.uri)
                            copiedFeedback = true
                            Task {
                                try? await Task.sleep(for: .seconds(1.8))
                                copiedFeedback = false
                            }
                        } label: {
                            Label(
                                copiedFeedback ? "Pairing URI Copied" : "Copy Pairing URI",
                                systemImage: copiedFeedback ? "checkmark" : "doc.on.doc"
                            )
                            .font(AppFont.font(.caption, weight: .semibold))
                        }
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.capsule)
                        .controlSize(platformControlSize)
                        .tint(copiedFeedback ? PebbleTheme.success : PebbleTheme.accent)
                        .frame(minHeight: platformMinHitTarget)
                    }
                }
                .frame(maxWidth: .infinity)
                .onChange(of: invite.uri, initial: true) { _, newURI in
                    if cachedQRURI != newURI {
                        cachedQRURI = newURI
                        cachedQRImage = PebbleQRCodeRenderer.makeCGImage(from: newURI)
                    }
                }
            } else if isGenerating {
                VStack(spacing: 10) {
                    ProgressView()
                        .tint(PebbleTheme.accent)
                    Text("Generating pairing QR code…")
                        .font(PebbleTheme.captionFont())
                        .foregroundStyle(PebbleTheme.textSecondary)
                }
                .frame(maxWidth: .infinity)
                .frame(height: 180)
            } else {
                VStack(spacing: 10) {
                    Image(systemName: "qrcode")
                        .font(AppFont.font(.hero, weight: .light))
                        .foregroundStyle(PebbleTheme.textMuted)

                    if let errorText, !errorText.isEmpty {
                        Text(errorText)
                            .font(PebbleTheme.captionFont())
                            .foregroundStyle(PebbleTheme.danger)
                            .multilineTextAlignment(.center)
                    } else {
                        Text("Create a one-time Mesh invite QR for mobile devices.")
                            .font(PebbleTheme.captionFont())
                            .foregroundStyle(PebbleTheme.textSecondary)
                            .multilineTextAlignment(.center)
                    }

                    PebblePrimaryButton("Generate Pairing QR", systemImage: "qrcode") {
                        Task { await generateInvite() }
                    }
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, 18)
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
        .task {
            if autoGenerateOnAppear && (client.activeInvite == nil || client.activeInvite?.isExpired() == true) {
                await generateInvite()
            }
        }
    }

    private func generateInvite() async {
        guard !isGenerating else { return }
        isGenerating = true
        errorText = nil
        do {
            _ = try await client.createMeshInvite()
        } catch {
            errorText = error.localizedDescription
        }
        isGenerating = false
    }

    private func formatCountdown(_ seconds: Int) -> String {
        let m = seconds / 60
        let s = seconds % 60
        return String(format: "%d:%02d", m, s)
    }

    private func copyToClipboard(_ value: String) {
        SecureClipboard.copySensitive(
            value,
            clearAfterSeconds: client.remoteSettings.clipboardClearSeconds
        )
    }
}

// MARK: - Cross-Platform QR Pairing & Manual URI Sheet

struct PebbleQRScannerSheet: View {
    @EnvironmentObject var client: RemoteClient
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase

    var onPaired: ((MeshJoinBootstrap) -> Void)? = nil

    @State private var authStatus: AVAuthorizationStatus = AVCaptureDevice.authorizationStatus(for: .video)
    @State private var hasCameraHardware: Bool = platformHasScannerCameraHardware()
    @State private var hasTorch: Bool = false
    @State private var torchOn: Bool = false
    @State private var showManualPaste: Bool = false
    @State private var manualURIDraft: String = ""
    @State private var isJoining: Bool = false
    @State private var scannerError: String? = nil
    @State private var pendingConflictURI: ParsedPairingURI? = nil
    @State private var didRequestInitialPermission: Bool = false
    @State private var handledCode: Bool = false

    private var canShowCamera: Bool {
        hasCameraHardware && authStatus == .authorized && !showManualPaste
    }

    var body: some View {
        NavigationStack {
            ZStack {
                PebbleTheme.bgPrimary.ignoresSafeArea()

                if canShowCamera {
                    cameraScannerContent
                } else {
                    manualFallbackContent
                }
            }
            .sheet(isPresented: Binding(get: { isJoining }, set: { _ in })) {
                joiningSheetContent
                    .interactiveDismissDisabled(true)
                    .presentationDetents([.medium])
                    .presentationBackground(.regularMaterial)
            }
            .navigationTitle("Pair via Mesh QR")
            .pebbleNavTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") {
                        torchOn = false
                        dismiss()
                    }
                }

                if hasCameraHardware && authStatus == .authorized {
                    ToolbarItem(placement: platformToolbarTrailingPlacement) {
                        Button(showManualPaste ? "Camera" : "Paste URI") {
                            scannerError = nil
                            torchOn = false
                            withAnimation(.easeOut(duration: 0.2)) {
                                showManualPaste.toggle()
                            }
                        }
                    }
                }
            }
        }
        .pebblePresentationDragIndicatorVisible()
        .onAppear {
            refreshCameraState()
            if hasCameraHardware && authStatus == .notDetermined && !didRequestInitialPermission {
                didRequestInitialPermission = true
                requestCameraPermission()
            }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active {
                refreshCameraState()
            }
        }
        .confirmationDialog(
            "Choose Mesh Network",
            isPresented: Binding(
                get: { pendingConflictURI != nil },
                set: { if !$0 { pendingConflictURI = nil; handledCode = false } }
            ),
            titleVisibility: .visible
        ) {
            if let parsed = pendingConflictURI {
                let targetName = parsed.hostname.isEmpty ? "Scanned Mesh" : parsed.hostname
                Button("Join \(targetName) (\(parsed.meshSize) devices)") {
                    let target = parsed
                    pendingConflictURI = nil
                    executeJoin(target)
                }
                Button("Add \(targetName) to My Mesh (\(client.currentMeshSize) devices)") {
                    let target = parsed
                    pendingConflictURI = nil
                    executePull(target)
                }
                Button("Cancel", role: .cancel) {
                    pendingConflictURI = nil
                    handledCode = false
                }
            }
        } message: {
            Text("Both devices already belong to different multi-device Mesh networks. Choose which network to keep.")
        }
        .onDisappear {
            torchOn = false
        }
    }

    // MARK: - Live Camera Viewfinder

    private var cameraScannerContent: some View {
        ZStack {
            PlatformQRCameraPreview(
                torchOn: torchOn,
                onHasTorch: { hasTorch = $0 },
                onCode: { code in
                    handleScannedCode(code)
                },
                onInvalidCode: { msg in
                    scannerError = msg
                }
            )
            .ignoresSafeArea(edges: .bottom)

            PebbleReticleOverlay()
                .allowsHitTesting(false)

            VStack {
                Spacer()

                VStack(spacing: 12) {
                    if let err = scannerError, !err.isEmpty {
                        Text(err)
                            .font(PebbleTheme.captionFont(.semibold))
                            .foregroundStyle(PebbleTheme.danger)
                            .multilineTextAlignment(.center)
                            .padding(.horizontal, 14)
                            .padding(.vertical, 8)
                            .background(PebbleTheme.stageGlass, in: Capsule())
                    }

                    Text("Align the computer's Pebble Mesh QR code inside the frame")
                        .font(PebbleTheme.captionFont(.medium))
                        .foregroundStyle(Color.white.opacity(0.92))
                        .multilineTextAlignment(.center)

                    HStack(spacing: 12) {
                        if hasTorch {
                            PebbleGlassIconButton(
                                systemImage: torchOn ? "flashlight.on.fill" : "flashlight.off.fill",
                                label: torchOn ? "Torch On" : "Torch",
                                tint: PebbleTheme.accent,
                                isActive: torchOn
                            ) {
                                torchOn.toggle()
                            }
                        }

                        PebbleGlassIconButton(
                            systemImage: "doc.on.clipboard",
                            label: "Paste Pairing URI",
                            tint: PebbleTheme.accent,
                            isActive: false
                        ) {
                            torchOn = false
                            withAnimation(.easeOut(duration: 0.2)) {
                                showManualPaste = true
                            }
                        }
                    }
                }
                .padding(.horizontal, 20)
                .padding(.bottom, 28)
            }
        }
    }

    // MARK: - Manual Paste Fallback (macOS & Simulator)

    private var manualFallbackContent: some View {
        ScrollView {
            VStack(spacing: 18) {
                VStack(spacing: 10) {
                    PebbleMascotView(size: 56, mood: isJoining ? .connected : .idle)
                        .frame(width: 56, height: 56)

                    Text(hasCameraHardware ? "Paste Pairing URI" : "Pair with Pairing URI")
                        .font(PebbleTheme.titleFont(.bold))
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .multilineTextAlignment(.center)

                    Text(fallbackSubtitle)
                        .font(PebbleTheme.bodyFont())
                        .foregroundStyle(PebbleTheme.textSecondary)
                        .multilineTextAlignment(.center)
                }
                .padding(.top, 12)

                if hasCameraHardware && authStatus != .authorized {
                    Button {
                        if authStatus == .notDetermined {
                            requestCameraPermission()
                        } else {
                            platformOpenAppSettings()
                        }
                    } label: {
                        Label(
                            authStatus == .notDetermined ? "Enable Camera Access" : "Open Settings for Camera",
                            systemImage: "camera.fill"
                        )
                        .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.bordered)
                    .controlSize(platformControlSize)
                    .frame(minHeight: platformMinHitTarget)
                }

                VStack(alignment: .leading, spacing: 10) {
                    Text("PAIRING URI")
                        .font(AppFont.sectionHeader)
                        .foregroundStyle(PebbleTheme.textMuted)

                    TextField("pebble://pair?host=...&token=...&invite=...", text: $manualURIDraft, axis: .vertical)
                        .textFieldStyle(.plain)
                        .font(AppFont.mono(.secondary))
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .pebbleURLInputSemantics()
                        .lineLimit(3...6)
                        .padding(12)
                        .background(PebbleTheme.surfaceElevated, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                        .overlay(
                            RoundedRectangle(cornerRadius: 12, style: .continuous)
                                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                        )

                    HStack(spacing: 10) {
                        Button {
                            let clip = platformReadClipboardString().trimmingCharacters(in: .whitespacesAndNewlines)
                            if !clip.isEmpty {
                                manualURIDraft = clip
                                scannerError = nil
                            } else {
                                scannerError = "Clipboard is empty"
                            }
                        } label: {
                            Label("Paste", systemImage: "doc.on.clipboard")
                        }
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.capsule)
                        .controlSize(platformControlSize)
                        .frame(minHeight: platformMinHitTarget)

                        PebblePrimaryButton(
                            "Join Mesh",
                            systemImage: "qrcode.viewfinder",
                            isLoading: isJoining,
                            isDisabled: manualURIDraft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                            fullWidth: true
                        ) {
                            joinWithURI(manualURIDraft)
                        }
                    }

                    if let err = scannerError, !err.isEmpty {
                        HStack(spacing: 6) {
                            Image(systemName: "exclamationmark.triangle.fill")
                            Text(err)
                        }
                        .font(PebbleTheme.captionFont())
                        .foregroundStyle(PebbleTheme.danger)
                        .padding(.top, 4)
                    }
                }
                .padding(16)
                .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                        .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                )
            }
            .padding(20)
        }
    }

    private var joiningSheetContent: some View {
        VStack(spacing: 14) {
            ProgressView()
                .controlSize(.large)
                .tint(PebbleTheme.accent)
            if let sas = client.pendingPairingSASCode, !sas.isEmpty {
                Text("Confirm on Computer")
                    .font(PebbleTheme.headlineFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                Text(PebblePairingHelpers.formatSASCode(sas))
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
                Text("Match this code and approve on your computer.")
                    .font(PebbleTheme.captionFont())
                    .foregroundStyle(PebbleTheme.textSecondary)
                    .multilineTextAlignment(.center)
            } else {
                Text("Pairing with Computer…")
                    .font(PebbleTheme.headlineFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
            }
        }
        .frame(maxWidth: 320, maxHeight: .infinity)
        .padding(24)
    }

    private var fallbackSubtitle: String {
        if !hasCameraHardware {
            return "Paste a pebble://pair?... URI copied from your host computer to join Pebble Mesh."
        }
        if authStatus != .authorized {
            return "Grant camera access to scan QR codes, or paste a pairing URI below."
        }
        return "Paste a pebble://pair?... or pebble-remote://pair?... link from your host computer."
    }

    private func refreshCameraState() {
        hasCameraHardware = platformHasScannerCameraHardware()
        authStatus = AVCaptureDevice.authorizationStatus(for: .video)
    }

    private func requestCameraPermission() {
        AVCaptureDevice.requestAccess(for: .video) { granted in
            DispatchQueue.main.async {
                authStatus = AVCaptureDevice.authorizationStatus(for: .video)
                if !granted {
                    scannerError = "Camera permission is required to scan QR codes."
                }
            }
        }
    }

    private func handleScannedCode(_ raw: String) {
        guard !handledCode, !isJoining else { return }
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard ParsedPairingURI.isValid(trimmed) || ParsedMeshInviteURI.isValid(trimmed) else {
            scannerError = "Not a Pebble pairing QR code."
            return
        }
        handledCode = true
        torchOn = false
        platformHapticNotification(.success)
        joinWithURI(trimmed)
    }

    private func joinWithURI(_ raw: String) {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        let parsed: ParsedPairingURI
        if let v1 = ParsedPairingURI.parse(trimmed) {
            parsed = v1
        } else if let invite = ParsedMeshInviteURI.parse(trimmed) {
            guard let preferredHost = MobileTunnelBridge.preferredHostURL(from: invite), !preferredHost.isEmpty else {
                scannerError = "No reachable Pebble Mesh address was found in this invite."
                handledCode = false
                return
            }
            parsed = ParsedPairingURI(
                rawURI: trimmed,
                hostUrl: preferredHost,
                token: invite.enrollToken,
                peerId: invite.peerId,
                hostname: invite.name,
                inviteId: "",
                meshId: invite.meshId,
                meshSize: invite.meshSize
            )
        } else {
            scannerError = "Invalid pairing URI. Expected pebble://pair?..."
            handledCode = false
            return
        }
        scannerError = nil
        let direction = resolvePairingDirection(
            localMeshID: client.currentMeshID,
            localMeshSize: client.currentMeshSize,
            targetMeshID: parsed.meshId,
            targetMeshSize: parsed.meshSize
        )
        switch direction {
        case .sameMesh:
            scannerError = "This device is already in your Mesh network."
            handledCode = false
        case .joinTarget:
            executeJoin(parsed)
        case .pullTarget:
            executePull(parsed)
        case .choose:
            pendingConflictURI = parsed
        }
    }

    private func executeJoin(_ parsed: ParsedPairingURI) {
        isJoining = true
        Task {
            do {
                let bootstrap = try await client.joinViaPairingURI(parsed.rawURI)
                platformHapticNotification(.success)
                isJoining = false
                onPaired?(bootstrap)
                dismiss()
            } catch {
                platformHapticNotification(.error)
                isJoining = false
                handledCode = false
                scannerError = error.localizedDescription
            }
        }
    }

    private func executePull(_ parsed: ParsedPairingURI) {
        isJoining = true
        Task {
            do {
                let bootstrap = try await client.pullHostIntoCurrentMesh(parsed)
                platformHapticNotification(.success)
                isJoining = false
                onPaired?(bootstrap)
                dismiss()
            } catch {
                platformHapticNotification(.error)
                isJoining = false
                handledCode = false
                scannerError = error.localizedDescription
            }
        }
    }
}

// MARK: - Inline Embeddable QR Scanner Box (Pebble ConnectView Style)

struct PebbleInlineQRScannerBox: View {
    @Environment(\.scenePhase) private var scenePhase

    var onCode: (String) -> Void
    var onMessage: (String) -> Void

    @State private var authStatus: AVAuthorizationStatus = AVCaptureDevice.authorizationStatus(for: .video)
    @State private var hasCameraHardware: Bool = platformHasScannerCameraHardware()
    @State private var hasTorch: Bool = false
    @State private var torchOn: Bool = false
    @State private var didRequestPermission: Bool = false
    @State private var handledCode: Bool = false

    var body: some View {
        ZStack {
            Color.black

            if hasCameraHardware && authStatus == .authorized {
                PlatformQRCameraPreview(
                    torchOn: torchOn,
                    onHasTorch: { hasTorch = $0 },
                    onCode: { code in
                        guard !handledCode else { return }
                        handledCode = true
                        torchOn = false
                        onCode(code)
                    },
                    onInvalidCode: { msg in
                        onMessage(msg)
                    }
                )

                PebbleReticleOverlay()
                    .allowsHitTesting(false)

                if hasTorch {
                    VStack {
                        HStack {
                            Spacer()
                            Button {
                                torchOn.toggle()
                            } label: {
                                Image(systemName: torchOn ? "flashlight.on.fill" : "flashlight.off.fill")
                                    .font(AppFont.font(.secondary, weight: .semibold))
                                    .foregroundStyle(torchOn ? PebbleTheme.onAccent : .white)
                                    .frame(width: 36, height: 36)
                                    .background(
                                        torchOn ? PebbleTheme.accent : Color.black.opacity(0.6),
                                        in: Circle()
                                    )
                            }
                            .buttonStyle(.plain)
                            .accessibilityLabel(torchOn ? "Turn Torch Off" : "Turn Torch On")
                        }
                        .padding(12)
                        Spacer()
                    }
                }
            } else {
                VStack(spacing: 12) {
                    Image(systemName: hasCameraHardware ? "camera.fill" : "qrcode.viewfinder")
                        .font(AppFont.font(.hero, weight: .medium))
                        .foregroundStyle(PebbleTheme.accent)

                    Text(hasCameraHardware ? "Camera Access Required" : "Camera Unavailable")
                        .font(.headline)
                        .foregroundStyle(.white)

                    Text(
                        hasCameraHardware
                            ? "Allow camera access to scan your computer's Pebble Mesh QR code, or use Manual Setup below."
                            : "This device has no camera available. Use Manual Setup below to paste a pairing link or enter a host address."
                    )
                    .font(.caption)
                    .foregroundStyle(Color.white.opacity(0.75))
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, 20)

                    if hasCameraHardware {
                        Button {
                            if authStatus == .notDetermined {
                                requestCameraPermission()
                            } else {
                                platformOpenAppSettings()
                            }
                        } label: {
                            Text(authStatus == .notDetermined ? "Enable Camera" : "Open Settings")
                                .foregroundStyle(PebbleTheme.onAccent)
                        }
                        .buttonStyle(.borderedProminent)
                        .controlSize(platformControlSize)
                        .tint(PebbleTheme.accent)
                    }
                }
                .padding(20)
            }
        }
        .onAppear {
            refreshCameraState()
            if hasCameraHardware && authStatus == .notDetermined && !didRequestPermission {
                didRequestPermission = true
                requestCameraPermission()
            }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active {
                refreshCameraState()
            }
        }
        .onDisappear {
            torchOn = false
        }
    }

    private func refreshCameraState() {
        hasCameraHardware = platformHasScannerCameraHardware()
        authStatus = AVCaptureDevice.authorizationStatus(for: .video)
    }

    private func requestCameraPermission() {
        AVCaptureDevice.requestAccess(for: .video) { granted in
            DispatchQueue.main.async {
                authStatus = AVCaptureDevice.authorizationStatus(for: .video)
                if !granted {
                    onMessage("Camera permission is required to scan QR codes.")
                }
            }
        }
    }
}

// MARK: - Sage Corner Reticle Overlay

struct PebbleReticleOverlay: View {
    var body: some View {
        Canvas { ctx, size in
            let side = min(max(min(size.width * 0.72, size.height * 0.44), 180), 270)
            let x = (size.width - side) / 2
            let y = max(48, (size.height - side) / 2 - 42)
            let rect = CGRect(x: x, y: y, width: side, height: side)

            let cutout = Path(roundedRect: rect, cornerRadius: 20, style: .continuous)
            var mask = Path(CGRect(origin: .zero, size: size))
            mask.addPath(cutout)
            ctx.fill(mask, with: .color(Color.black.opacity(0.52)), style: FillStyle(eoFill: true))
            ctx.stroke(cutout, with: .color(Color.white.opacity(0.22)), lineWidth: 1)

            let cornerLen: CGFloat = 28
            let radius: CGFloat = 18
            let stroke = StrokeStyle(lineWidth: 4, lineCap: .round, lineJoin: .round)
            var corners = Path()

            // Top-left
            corners.move(to: CGPoint(x: rect.minX, y: rect.minY + cornerLen))
            corners.addLine(to: CGPoint(x: rect.minX, y: rect.minY + radius))
            corners.addQuadCurve(
                to: CGPoint(x: rect.minX + radius, y: rect.minY),
                control: CGPoint(x: rect.minX, y: rect.minY)
            )
            corners.addLine(to: CGPoint(x: rect.minX + cornerLen, y: rect.minY))

            // Top-right
            corners.move(to: CGPoint(x: rect.maxX - cornerLen, y: rect.minY))
            corners.addLine(to: CGPoint(x: rect.maxX - radius, y: rect.minY))
            corners.addQuadCurve(
                to: CGPoint(x: rect.maxX, y: rect.minY + radius),
                control: CGPoint(x: rect.maxX, y: rect.minY)
            )
            corners.addLine(to: CGPoint(x: rect.maxX, y: rect.minY + cornerLen))

            // Bottom-right
            corners.move(to: CGPoint(x: rect.maxX, y: rect.maxY - cornerLen))
            corners.addLine(to: CGPoint(x: rect.maxX, y: rect.maxY - radius))
            corners.addQuadCurve(
                to: CGPoint(x: rect.maxX - radius, y: rect.maxY),
                control: CGPoint(x: rect.maxX, y: rect.maxY)
            )
            corners.addLine(to: CGPoint(x: rect.maxX - cornerLen, y: rect.maxY))

            // Bottom-left
            corners.move(to: CGPoint(x: rect.minX + cornerLen, y: rect.maxY))
            corners.addLine(to: CGPoint(x: rect.minX + radius, y: rect.maxY))
            corners.addQuadCurve(
                to: CGPoint(x: rect.minX, y: rect.maxY - radius),
                control: CGPoint(x: rect.minX, y: rect.maxY)
            )
            corners.addLine(to: CGPoint(x: rect.minX, y: rect.maxY - cornerLen))

            ctx.stroke(corners, with: .color(PebbleTheme.accent), style: stroke)
        }
    }
}
