import AVFoundation
import CoreImage
import CoreImage.CIFilterBuiltins
import SwiftUI
import UIKit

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

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 10) {
                PebbleMascotView(size: 32, mood: .connected)
                    .frame(width: 32, height: 32)

                VStack(alignment: .leading, spacing: 2) {
                    Text("扫码组网 · Mesh QR")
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
                                .controlSize(.small)
                        } else {
                            Image(systemName: "arrow.clockwise")
                                .font(.system(size: 12, weight: .semibold))
                        }
                        Text("Refresh QR")
                            .font(PebbleTheme.captionFont(.semibold))
                    }
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 7)
                    .background(PebbleTheme.surfaceElevated, in: Capsule())
                    .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
                }
                .buttonStyle(PebblePressButtonStyle())
                .disabled(isGenerating)
            }

            if let invite = client.activeInvite, !invite.uri.isEmpty {
                TimelineView(.periodic(from: .now, by: 1.0)) { timeline in
                    let remaining = invite.remainingSeconds(at: timeline.date)
                    let expired = remaining <= 0

                    VStack(spacing: 12) {
                        ZStack {
                            RoundedRectangle(cornerRadius: 18, style: .continuous)
                                .fill(Color.white)
                                .frame(width: 212, height: 212)
                                .shadow(color: .black.opacity(0.28), radius: 12, y: 4)

                            if let cgImage = PebbleQRCodeRenderer.makeCGImage(from: invite.uri) {
                                Image(decorative: cgImage, scale: 1.0)
                                    .interpolation(.none)
                                    .resizable()
                                    .scaledToFit()
                                    .frame(width: 184, height: 184)
                                    .opacity(expired ? 0.25 : 1.0)
                            } else {
                                Image(systemName: "qrcode")
                                    .font(.system(size: 64))
                                    .foregroundStyle(Color.black.opacity(0.6))
                            }

                            if expired {
                                VStack(spacing: 6) {
                                    Text("QR Expired")
                                        .font(PebbleTheme.headlineFont(.bold))
                                        .foregroundStyle(Color(hex: "#171717"))
                                    Button("Generate New") {
                                        Task { await generateInvite() }
                                    }
                                    .buttonStyle(.borderedProminent)
                                    .tint(PebbleTheme.accent)
                                    .controlSize(.small)
                                }
                                .padding(12)
                                .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                            }
                        }
                        .frame(maxWidth: .infinity)

                        VStack(spacing: 6) {
                            HStack(spacing: 8) {
                                PebbleStatusPill(
                                    expired ? "Expired" : "Expires in \(formatCountdown(remaining))",
                                    color: expired ? PebbleTheme.warning : PebbleTheme.accent,
                                    systemImage: expired ? "clock.badge.exclamationmark" : "clock"
                                )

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
                                .font(PebbleTheme.monoFont(11))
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
                                HStack(spacing: 5) {
                                    Image(systemName: copiedFeedback ? "checkmark" : "doc.on.doc")
                                        .font(.system(size: 11, weight: .semibold))
                                    Text(copiedFeedback ? "Pairing URI Copied" : "Copy Pairing URI")
                                        .font(PebbleTheme.captionFont(.semibold))
                                }
                                .foregroundStyle(copiedFeedback ? PebbleTheme.success : PebbleTheme.accent)
                                .padding(.horizontal, 12)
                                .padding(.vertical, 6)
                                .background(PebbleTheme.bgSecondary, in: Capsule())
                                .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
                            }
                            .buttonStyle(PebblePressButtonStyle())
                        }
                    }
                    .frame(maxWidth: .infinity)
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
                        .font(.system(size: 36, weight: .light))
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

// MARK: - iOS / iPadOS Native AVFoundation QR Scanner Sheet

struct PebbleQRScannerSheet: View {
    @EnvironmentObject var client: RemoteClient
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase

    var onPaired: ((MeshJoinBootstrap) -> Void)? = nil

    @State private var authStatus: AVAuthorizationStatus = AVCaptureDevice.authorizationStatus(for: .video)
    @State private var hasCameraHardware: Bool = selectPebbleScannerCamera() != nil
    @State private var hasTorch: Bool = false
    @State private var torchOn: Bool = false
    @State private var showManualPaste: Bool = false
    @State private var manualURIDraft: String = ""
    @State private var isJoining: Bool = false
    @State private var scannerError: String? = nil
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

                if isJoining {
                    joiningOverlay
                }
            }
            .navigationTitle("扫码组网")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button("Cancel") {
                        torchOn = false
                        dismiss()
                    }
                    .foregroundStyle(PebbleTheme.textSecondary)
                }

                if hasCameraHardware && authStatus == .authorized {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button(showManualPaste ? "Camera" : "Paste URI") {
                            scannerError = nil
                            torchOn = false
                            withAnimation(.easeOut(duration: 0.2)) {
                                showManualPaste.toggle()
                            }
                        }
                        .foregroundStyle(PebbleTheme.accent)
                    }
                }
            }
        }
        .preferredColorScheme(.dark)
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
        .onDisappear {
            torchOn = false
        }
    }

    // MARK: - Live Camera Viewfinder

    private var cameraScannerContent: some View {
        ZStack {
            PebbleQRCameraPreview(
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
                            .background(Color.black.opacity(0.75), in: Capsule())
                    }

                    Text("Align the Mac's Pebble Mesh QR code inside the frame")
                        .font(PebbleTheme.captionFont(.medium))
                        .foregroundStyle(Color.white.opacity(0.92))
                        .multilineTextAlignment(.center)

                    HStack(spacing: 12) {
                        if hasTorch {
                            Button {
                                torchOn.toggle()
                            } label: {
                                HStack(spacing: 6) {
                                    Image(systemName: torchOn ? "flashlight.on.fill" : "flashlight.off.fill")
                                    Text(torchOn ? "Torch On" : "Torch")
                                }
                                .font(PebbleTheme.captionFont(.semibold))
                                .foregroundStyle(torchOn ? PebbleTheme.bgPrimary : .white)
                                .padding(.horizontal, 16)
                                .padding(.vertical, 10)
                                .background(
                                    torchOn ? PebbleTheme.accent : Color.black.opacity(0.65),
                                    in: Capsule()
                                )
                                .overlay(Capsule().stroke(Color.white.opacity(0.24), lineWidth: 1))
                            }
                            .buttonStyle(PebblePressButtonStyle())
                        }

                        Button {
                            torchOn = false
                            withAnimation(.easeOut(duration: 0.2)) {
                                showManualPaste = true
                            }
                        } label: {
                            HStack(spacing: 6) {
                                Image(systemName: "doc.on.clipboard")
                                Text("Paste Pairing URI")
                            }
                            .font(PebbleTheme.captionFont(.semibold))
                            .foregroundStyle(.white)
                            .padding(.horizontal, 16)
                            .padding(.vertical, 10)
                            .background(Color.black.opacity(0.65), in: Capsule())
                            .overlay(Capsule().stroke(Color.white.opacity(0.24), lineWidth: 1))
                        }
                        .buttonStyle(PebblePressButtonStyle())
                    }
                }
                .padding(.horizontal, 20)
                .padding(.bottom, 28)
            }
        }
    }

    // MARK: - Simulator / Manual Paste Fallback

    private var manualFallbackContent: some View {
        ScrollView {
            VStack(spacing: 18) {
                VStack(spacing: 10) {
                    PebbleMascotView(size: 56, mood: isJoining ? .connected : .idle)
                        .frame(width: 56, height: 56)

                    Text(hasCameraHardware ? "Paste Pairing URI" : "Camera Unavailable in Simulator")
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
                        } else if let settingsURL = URL(string: UIApplication.openSettingsURLString) {
                            UIApplication.shared.open(settingsURL)
                        }
                    } label: {
                        HStack(spacing: 8) {
                            Image(systemName: "camera.fill")
                            Text(authStatus == .notDetermined ? "Enable Camera Access" : "Open Settings for Camera")
                                .font(PebbleTheme.bodyFont(.semibold))
                        }
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 12)
                        .background(PebbleTheme.surfaceElevated, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                        .overlay(
                            RoundedRectangle(cornerRadius: 12, style: .continuous)
                                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                        )
                    }
                    .buttonStyle(PebblePressButtonStyle())
                }

                VStack(alignment: .leading, spacing: 10) {
                    Text("PAIRING URI")
                        .font(PebbleTheme.captionFont(.semibold))
                        .foregroundStyle(PebbleTheme.textMuted)

                    TextField("pebble://pair?host=...&token=...&invite=...", text: $manualURIDraft, axis: .vertical)
                        .textFieldStyle(.plain)
                        .font(PebbleTheme.monoFont(13))
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled(true)
                        .lineLimit(3...6)
                        .padding(12)
                        .background(PebbleTheme.surfaceElevated, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                        .overlay(
                            RoundedRectangle(cornerRadius: 12, style: .continuous)
                                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                        )

                    HStack(spacing: 10) {
                        Button {
                            if let clip = UIPasteboard.general.string?.trimmingCharacters(in: .whitespacesAndNewlines),
                               !clip.isEmpty {
                                manualURIDraft = clip
                                scannerError = nil
                            } else {
                                scannerError = "Clipboard is empty"
                            }
                        } label: {
                            HStack(spacing: 6) {
                                Image(systemName: "doc.on.clipboard")
                                Text("Paste")
                                    .font(PebbleTheme.bodyFont(.medium))
                            }
                            .foregroundStyle(PebbleTheme.textPrimary)
                            .padding(.horizontal, 14)
                            .padding(.vertical, 10)
                            .background(PebbleTheme.surfaceElevated, in: Capsule())
                            .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
                        }
                        .buttonStyle(PebblePressButtonStyle())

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

    private var joiningOverlay: some View {
        ZStack {
            Color.black.opacity(0.65).ignoresSafeArea()
            VStack(spacing: 12) {
                ProgressView()
                    .controlSize(.large)
                    .tint(PebbleTheme.accent)
                Text("Pairing with Pebble Host…")
                    .font(PebbleTheme.headlineFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
            }
            .padding(24)
            .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 18, style: .continuous).stroke(PebbleTheme.borderSubtle, lineWidth: 1))
        }
    }

    private var fallbackSubtitle: String {
        if !hasCameraHardware {
            return "Paste a pebble://pair?... URI copied from your Mac to test mesh pairing directly."
        }
        if authStatus != .authorized {
            return "Grant camera access to scan QR codes, or paste a pairing URI below."
        }
        return "Paste a pebble://pair?... or pebble-remote://pair?... link from your Mac host."
    }

    private func refreshCameraState() {
        hasCameraHardware = selectPebbleScannerCamera() != nil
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
        guard ParsedPairingURI.isValid(trimmed) else {
            scannerError = "Not a Pebble pairing QR code."
            return
        }
        handledCode = true
        torchOn = false
        UINotificationFeedbackGenerator().notificationOccurred(.success)
        joinWithURI(trimmed)
    }

    private func joinWithURI(_ raw: String) {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard ParsedPairingURI.isValid(trimmed) else {
            scannerError = "Invalid pairing URI. Expected pebble://pair?..."
            handledCode = false
            return
        }
        scannerError = nil
        isJoining = true
        Task {
            do {
                let bootstrap = try await client.joinViaPairingURI(trimmed)
                UINotificationFeedbackGenerator().notificationOccurred(.success)
                isJoining = false
                onPaired?(bootstrap)
                dismiss()
            } catch {
                UINotificationFeedbackGenerator().notificationOccurred(.error)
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
    @State private var hasCameraHardware: Bool = selectPebbleScannerCamera() != nil
    @State private var hasTorch: Bool = false
    @State private var torchOn: Bool = false
    @State private var didRequestPermission: Bool = false
    @State private var handledCode: Bool = false

    var body: some View {
        ZStack {
            Color.black

            if hasCameraHardware && authStatus == .authorized {
                PebbleQRCameraPreview(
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
                                    .font(.system(size: 14, weight: .semibold))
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
                        .font(.system(size: 30, weight: .medium))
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
                        Button(authStatus == .notDetermined ? "Enable Camera" : "Open Settings") {
                            if authStatus == .notDetermined {
                                requestCameraPermission()
                            } else if let url = URL(string: UIApplication.openSettingsURLString) {
                                UIApplication.shared.open(url)
                            }
                        }
                        .buttonStyle(.borderedProminent)
                        .controlSize(.small)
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
        hasCameraHardware = selectPebbleScannerCamera() != nil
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

            // Dim outside region
            let cutout = Path(roundedRect: rect, cornerRadius: 20, style: .continuous)
            var mask = Path(CGRect(origin: .zero, size: size))
            mask.addPath(cutout)
            ctx.fill(mask, with: .color(Color.black.opacity(0.52)), style: FillStyle(eoFill: true))

            // Subtle inner frame
            ctx.stroke(cutout, with: .color(Color.white.opacity(0.22)), lineWidth: 1)

            // Pebble sage (#7aaa98) corner brackets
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

// MARK: - AVFoundation Camera Preview

func selectPebbleScannerCamera() -> AVCaptureDevice? {
    let discovery = AVCaptureDevice.DiscoverySession(
        deviceTypes: [
            .builtInTripleCamera,
            .builtInDualWideCamera,
            .builtInDualCamera,
            .builtInWideAngleCamera
        ],
        mediaType: .video,
        position: .back
    )
    return discovery.devices.first ?? AVCaptureDevice.default(for: .video)
}

struct PebbleQRCameraPreview: UIViewRepresentable {
    var torchOn: Bool
    var onHasTorch: (Bool) -> Void
    var onCode: (String) -> Void
    var onInvalidCode: (String) -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(onHasTorch: onHasTorch, onCode: onCode, onInvalidCode: onInvalidCode)
    }

    func makeUIView(context: Context) -> PreviewView {
        let view = PreviewView()
        view.backgroundColor = .black
        let coordinator = context.coordinator
        view.previewLayer.session = coordinator.session
        view.previewLayer.videoGravity = .resizeAspectFill
        coordinator.previewLayer = view.previewLayer

        if let device = selectPebbleScannerCamera() {
            coordinator.device = device
            let hasTorch = device.hasTorch
            DispatchQueue.main.async {
                coordinator.onHasTorch(hasTorch)
            }

            let rotationCoordinator = AVCaptureDevice.RotationCoordinator(device: device, previewLayer: view.previewLayer)
            coordinator.rotationCoordinator = rotationCoordinator
            coordinator.rotationObs = rotationCoordinator.observe(
                \.videoRotationAngleForHorizonLevelPreview,
                options: [.initial, .new]
            ) { [weak layer = view.previewLayer] _, change in
                guard let angle = change.newValue else { return }
                DispatchQueue.main.async {
                    if let conn = layer?.connection, conn.isVideoRotationAngleSupported(angle) {
                        conn.videoRotationAngle = angle
                    }
                }
            }

            coordinator.sessionQueue.async {
                guard !coordinator.disposed else { return }
                let session = coordinator.session
                session.beginConfiguration()
                if session.canSetSessionPreset(.high) {
                    session.sessionPreset = .high
                }
                if let input = try? AVCaptureDeviceInput(device: device), session.canAddInput(input) {
                    session.addInput(input)
                }
                let output = AVCaptureMetadataOutput()
                if session.canAddOutput(output) {
                    session.addOutput(output)
                    output.setMetadataObjectsDelegate(coordinator, queue: .main)
                    if output.availableMetadataObjectTypes.contains(.qr) {
                        output.metadataObjectTypes = [.qr]
                    }
                }
                session.commitConfiguration()

                if (try? device.lockForConfiguration()) != nil {
                    if device.isFocusModeSupported(.continuousAutoFocus) {
                        device.focusMode = .continuousAutoFocus
                    }
                    if device.isAutoFocusRangeRestrictionSupported {
                        device.autoFocusRangeRestriction = .near
                    }
                    device.unlockForConfiguration()
                }

                if !coordinator.disposed && !session.isRunning {
                    session.startRunning()
                }
            }
        } else {
            DispatchQueue.main.async {
                coordinator.onHasTorch(false)
            }
        }

        return view
    }

    func updateUIView(_ uiView: PreviewView, context: Context) {
        let coordinator = context.coordinator
        coordinator.onHasTorch = onHasTorch
        coordinator.onCode = onCode
        coordinator.onInvalidCode = onInvalidCode
        if coordinator.lastAppliedTorch != torchOn {
            coordinator.lastAppliedTorch = torchOn
            coordinator.setTorch(torchOn)
        }
    }

    static func dismantleUIView(_ uiView: PreviewView, coordinator: Coordinator) {
        coordinator.disposed = true
        coordinator.rotationObs?.invalidate()
        coordinator.rotationObs = nil
        coordinator.rotationCoordinator = nil
        let session = coordinator.session
        let device = coordinator.device
        coordinator.sessionQueue.async {
            if let device, device.hasTorch, device.torchMode != .off {
                if (try? device.lockForConfiguration()) != nil {
                    device.torchMode = .off
                    device.unlockForConfiguration()
                }
            }
            if session.isRunning {
                session.stopRunning()
            }
        }
    }

    final class PreviewView: UIView {
        override class var layerClass: AnyClass { AVCaptureVideoPreviewLayer.self }
        var previewLayer: AVCaptureVideoPreviewLayer { layer as! AVCaptureVideoPreviewLayer }
    }

    final class Coordinator: NSObject, AVCaptureMetadataOutputObjectsDelegate {
        var onHasTorch: (Bool) -> Void
        var onCode: (String) -> Void
        var onInvalidCode: (String) -> Void

        let sessionQueue = DispatchQueue(label: "ai.pebble.remotedesktop.qrscanner", qos: .userInitiated)
        let session = AVCaptureSession()
        weak var previewLayer: AVCaptureVideoPreviewLayer?
        var device: AVCaptureDevice?
        var rotationCoordinator: AVCaptureDevice.RotationCoordinator?
        var rotationObs: NSKeyValueObservation?

        var locked = false
        var disposed = false
        var lastAppliedTorch = false
        private var lastInvalidTime = Date.distantPast

        init(
            onHasTorch: @escaping (Bool) -> Void,
            onCode: @escaping (String) -> Void,
            onInvalidCode: @escaping (String) -> Void
        ) {
            self.onHasTorch = onHasTorch
            self.onCode = onCode
            self.onInvalidCode = onInvalidCode
        }

        func setTorch(_ on: Bool) {
            let device = self.device
            sessionQueue.async { [weak self] in
                guard let self, !self.disposed, let device, device.hasTorch else { return }
                guard (try? device.lockForConfiguration()) != nil else { return }
                defer { device.unlockForConfiguration() }
                if on && device.isTorchModeSupported(.on) {
                    device.torchMode = .on
                } else if device.isTorchModeSupported(.off) {
                    device.torchMode = .off
                }
            }
        }

        func metadataOutput(
            _ output: AVCaptureMetadataOutput,
            didOutput metadataObjects: [AVMetadataObject],
            from connection: AVCaptureConnection
        ) {
            guard !locked, !disposed else { return }
            guard let raw = (metadataObjects.first as? AVMetadataMachineReadableCodeObject)?.stringValue?
                .trimmingCharacters(in: .whitespacesAndNewlines),
                !raw.isEmpty else {
                return
            }

            if ParsedPairingURI.isValid(raw) {
                locked = true
                lastAppliedTorch = false
                let session = self.session
                let device = self.device
                sessionQueue.async {
                    if let device, device.hasTorch, device.torchMode != .off {
                        if (try? device.lockForConfiguration()) != nil {
                            device.torchMode = .off
                            device.unlockForConfiguration()
                        }
                    }
                    if session.isRunning {
                        session.stopRunning()
                    }
                }
                onCode(raw)
            } else {
                let now = Date()
                if now.timeIntervalSince(lastInvalidTime) >= 1.2 {
                    lastInvalidTime = now
                    onInvalidCode("Unrecognized QR code. Scan a Pebble Mesh pairing QR.")
                }
            }
        }
    }
}
