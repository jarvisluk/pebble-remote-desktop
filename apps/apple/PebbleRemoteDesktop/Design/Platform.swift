import AVFoundation
import SwiftUI
#if canImport(UIKit)
import UIKit
typealias PlatformImage = UIImage
typealias PlatformColor = UIColor
#elseif canImport(AppKit)
import AppKit
typealias PlatformImage = NSImage
typealias PlatformColor = NSColor
#endif

// MARK: - 6-Tier Dynamic Typography Scale (iOS/iPadOS Dynamic Type + macOS HIG Compact Scale)

enum AppFont {
    enum Role {
        case caption
        case secondary
        case body
        case cardTitle
        case title
        case hero
    }

    #if os(macOS)
    static let caption: CGFloat = 11
    static let secondary: CGFloat = 12
    static let body: CGFloat = 13
    static let cardTitle: CGFloat = 13
    static let title: CGFloat = 15
    static let hero: CGFloat = 17
    #else
    static let caption: CGFloat = 12
    static let secondary: CGFloat = 15
    static let body: CGFloat = 17
    static let cardTitle: CGFloat = 17
    static let title: CGFloat = 20
    static let hero: CGFloat = 22
    #endif

    static func pointSize(for role: Role) -> CGFloat {
        switch role {
        case .caption: return caption
        case .secondary: return secondary
        case .body: return body
        case .cardTitle: return cardTitle
        case .title: return title
        case .hero: return hero
        }
    }

    #if !os(macOS)
    static func textStyle(for role: Role) -> Font.TextStyle {
        switch role {
        case .caption: return .caption
        case .secondary: return .subheadline
        case .body: return .body
        case .cardTitle: return .headline
        case .title: return .title3
        case .hero: return .title2
        }
    }
    #endif

    static func font(_ role: Role, weight: Font.Weight? = nil, design: Font.Design? = nil) -> Font {
        #if os(macOS)
        return .system(size: pointSize(for: role), weight: weight ?? .regular, design: design ?? .default)
        #else
        return .system(textStyle(for: role), design: design, weight: weight ?? .regular)
        #endif
    }

    static func mono(_ role: Role = .secondary, weight: Font.Weight? = nil) -> Font {
        font(role, weight: weight, design: .monospaced)
    }

    static var sectionHeader: Font {
        #if os(macOS)
        return .system(size: secondary, weight: .semibold)
        #else
        return .system(.footnote, weight: .semibold)
        #endif
    }
}

// MARK: - Platform Metrics & Capabilities

var platformIsTouch: Bool {
    #if os(iOS)
    return true
    #else
    return false
    #endif
}

var platformDefaultWideLayout: Bool {
    #if os(macOS)
    return true
    #else
    return false
    #endif
}

var platformSupportsQRScanner: Bool {
    #if os(iOS)
    return true
    #else
    return false
    #endif
}

var platformHasLocalHostDaemon: Bool {
    #if os(macOS)
    return true
    #else
    return false
    #endif
}

struct LocalSiblingMeshInfo: Equatable, Sendable {
    let appName: String
    let nodeName: String
    let peerCount: Int
    let isRunning: Bool
    let peerIDShort: String?
}

@MainActor
func platformDetectLocalPebbleMesh() async -> LocalSiblingMeshInfo? {
    #if os(macOS)
    return await MacLocalPebbleDetector.detect()
    #else
    return nil
    #endif
}

func platformReadLocalHostSessionToken() -> String? {
    #if os(macOS)
    return MacDaemonManager.readLocalSessionToken()
    #else
    return nil
    #endif
}

@MainActor
func platformLinkLocalPebbleMesh() async -> (url: String?, token: String?, error: String?) {
    #if os(macOS)
    let daemon = MacDaemonManager.shared
    await daemon.enablePebbleLinkAndRestartAsync()
    var healthyAuthFailures = 0
    var didRecoverRestart = false
    for _ in 0..<40 {
        if await daemon.probeLocalHealth() {
            if let token = MacDaemonManager.readLocalSessionToken(),
               await daemon.verifyLocalSessionToken(token) {
                return (daemon.listenAddress, token, nil)
            }
            healthyAuthFailures += 1
            if healthyAuthFailures >= 3 && !didRecoverRestart {
                didRecoverRestart = true
                healthyAuthFailures = 0
                await daemon.stopAndWait(includeExternal: true)
                daemon.startIfNeeded()
                continue
            }
        }
        try? await Task.sleep(nanoseconds: 200_000_000)
    }
    return (nil, nil, daemon.lastError ?? "Local host daemon is not responding or session token is unavailable.")
    #else
    return (nil, nil, "Same-computer Pebble Mesh linking is only available on macOS.")
    #endif
}

@MainActor
func platformEnsureLocalDaemonRunning() async -> (url: String?, token: String?, error: String?) {
    #if os(macOS)
    let daemon = MacDaemonManager.shared
    daemon.startIfNeeded()
    var healthyAuthFailures = 0
    var didRecoverRestart = false
    for _ in 0..<40 {
        if await daemon.probeLocalHealth() {
            if let token = MacDaemonManager.readLocalSessionToken(),
               await daemon.verifyLocalSessionToken(token) {
                return (daemon.listenAddress, token, nil)
            }
            healthyAuthFailures += 1
            if healthyAuthFailures >= 3 && !didRecoverRestart {
                didRecoverRestart = true
                healthyAuthFailures = 0
                await daemon.stopAndWait(includeExternal: true)
                daemon.startIfNeeded()
                continue
            }
        }
        try? await Task.sleep(nanoseconds: 200_000_000)
    }
    return (nil, nil, daemon.lastError ?? "Local host daemon is not responding or session token is unavailable.")
    #else
    return (nil, nil, "Local host daemon is only available on macOS.")
    #endif
}

@MainActor
func platformResolveLocalPebbleDirectEndpoint() -> (url: URL, token: String)? {
    #if os(macOS)
    guard MacDaemonManager.shared.isLinkedToPebble else { return nil }
    return MacDaemonManager.resolveLocalPebbleDirectEndpoint()
    #else
    return nil
    #endif
}

@MainActor
func platformIsLocalDaemonStarting() -> Bool {
    #if os(macOS)
    return MacDaemonManager.shared.isStarting
    #else
    return false
    #endif
}

@MainActor
func platformReloadLocalHostDaemon() async -> (reloaded: Bool, token: String?) {
    #if os(macOS)
    let daemon = MacDaemonManager.shared
    await daemon.stopAndWait(includeExternal: true)
    daemon.startIfNeeded()
    let deadline = Date().addingTimeInterval(7.0)
    while Date() < deadline {
        if await daemon.probeLocalHealth(),
           let tok = MacDaemonManager.readLocalSessionToken(),
           !tok.isEmpty,
           await daemon.verifyLocalSessionToken(tok) {
            return (true, tok)
        }
        try? await Task.sleep(nanoseconds: 200_000_000)
    }
    return (false, nil)
    #else
    return (false, nil)
    #endif
}

var platformAppDidBecomeActiveNotification: Notification.Name {
    #if os(macOS)
    return NSApplication.didBecomeActiveNotification
    #else
    return UIApplication.didBecomeActiveNotification
    #endif
}

struct PebbleFlowLayout: Layout {
    var spacing: CGFloat = 8

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let maxW = proposal.width ?? .infinity
        var x: CGFloat = 0
        var y: CGFloat = 0
        var rowH: CGFloat = 0
        var usedW: CGFloat = 0
        for sub in subviews {
            let sz = sub.sizeThatFits(.unspecified)
            if x > 0 && x + sz.width > maxW {
                x = 0
                y += rowH + spacing
                rowH = 0
            }
            x += sz.width + spacing
            usedW = max(usedW, x - spacing)
            rowH = max(rowH, sz.height)
        }
        return CGSize(width: min(usedW, maxW), height: y + rowH)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var x = bounds.minX
        var y = bounds.minY
        var rowH: CGFloat = 0
        for sub in subviews {
            let sz = sub.sizeThatFits(.unspecified)
            if x > bounds.minX && x + sz.width > bounds.maxX {
                x = bounds.minX
                y += rowH + spacing
                rowH = 0
            }
            sub.place(at: CGPoint(x: x, y: y), proposal: ProposedViewSize(sz))
            x += sz.width + spacing
            rowH = max(rowH, sz.height)
        }
    }
}

var platformMinHitTarget: CGFloat {
    #if os(macOS)
    return 28
    #else
    return 44
    #endif
}

var platformStageControlSize: CGFloat {
    #if os(macOS)
    return 28
    #else
    return 40
    #endif
}

var platformControlSize: ControlSize {
    #if os(macOS)
    return .small
    #else
    return .regular
    #endif
}

var platformInlineProgressControlSize: ControlSize {
    #if os(macOS)
    return .mini
    #else
    return .small
    #endif
}

var platformToolbarLeadingPlacement: ToolbarItemPlacement {
    #if os(iOS)
    return .topBarLeading
    #else
    return .navigation
    #endif
}

var platformToolbarTrailingPlacement: ToolbarItemPlacement {
    #if os(iOS)
    return .topBarTrailing
    #else
    return .primaryAction
    #endif
}

var platformDeviceName: String {
    #if os(iOS)
    return UIDevice.current.name
    #elseif os(macOS)
    return Host.current().localizedName ?? ProcessInfo.processInfo.hostName
    #else
    return "Apple Device"
    #endif
}

var platformOSName: String {
    #if os(iOS)
    return UIDevice.current.userInterfaceIdiom == .pad ? "ipados" : "ios"
    #elseif os(macOS)
    return "macos"
    #else
    return "apple"
    #endif
}

func platformClientDescription(version: String, build: String) -> String {
    #if os(iOS)
    return "iOS/iPadOS \(UIDevice.current.systemVersion) (\(UIDevice.current.model)) v\(version) (\(build))"
    #elseif os(macOS)
    let osVer = ProcessInfo.processInfo.operatingSystemVersionString
    return "macOS \(osVer) v\(version) (\(build))"
    #else
    return "Apple v\(version) (\(build))"
    #endif
}

// MARK: - Image, Clipboard, Haptics, Audio & Settings Bridges

extension Image {
    init(platform img: PlatformImage) {
        #if canImport(UIKit)
        self.init(uiImage: img)
        #elseif canImport(AppKit)
        self.init(nsImage: img)
        #endif
    }
}

func decodePlatformImage(from data: Data) -> Image? {
    #if canImport(UIKit)
    guard let img = UIImage(data: data) else { return nil }
    return Image(uiImage: img)
    #elseif canImport(AppKit)
    guard let img = NSImage(data: data) else { return nil }
    return Image(nsImage: img)
    #else
    return nil
    #endif
}

func platformReadClipboardString() -> String {
    #if canImport(UIKit)
    return UIPasteboard.general.string ?? ""
    #elseif canImport(AppKit)
    return NSPasteboard.general.string(forType: .string) ?? ""
    #else
    return ""
    #endif
}

enum PlatformHapticKind {
    case success
    case error
}

@MainActor
func platformHapticNotification(_ kind: PlatformHapticKind) {
    #if canImport(UIKit)
    let generator = UINotificationFeedbackGenerator()
    switch kind {
    case .success:
        generator.notificationOccurred(.success)
    case .error:
        generator.notificationOccurred(.error)
    }
    #endif
}

@MainActor
func platformOpenAppSettings() {
    #if canImport(UIKit)
    if let url = URL(string: UIApplication.openSettingsURLString) {
        UIApplication.shared.open(url)
    }
    #elseif canImport(AppKit)
    if let url = URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_Camera") {
        NSWorkspace.shared.open(url)
    }
    #endif
}

var platformAppWillResignActiveNotification: Notification.Name {
    #if canImport(UIKit)
    return UIApplication.willResignActiveNotification
    #elseif canImport(AppKit)
    return NSApplication.willResignActiveNotification
    #else
    return Notification.Name("PebbleAppWillResignActive")
    #endif
}

var platformAppDidEnterBackgroundNotification: Notification.Name {
    #if canImport(UIKit)
    return UIApplication.didEnterBackgroundNotification
    #elseif canImport(AppKit)
    return NSApplication.didHideNotification
    #else
    return Notification.Name("PebbleAppDidEnterBackground")
    #endif
}

#if os(iOS)
private final class PebbleAudioSessionConfigurator: @unchecked Sendable {
    static let shared = PebbleAudioSessionConfigurator()
    private let queue = DispatchQueue(label: "ai.pebble.remotedesktop.audio.session", qos: .userInitiated)
    private var isConfigured = false

    func configureForPlaybackAsync() {
        queue.async { [weak self] in
            guard let self, !self.isConfigured else { return }
            do {
                let audioSession = AVAudioSession.sharedInstance()
                try audioSession.setCategory(.playback, mode: .default, options: [.mixWithOthers])
                try audioSession.setActive(true)
                self.isConfigured = true
            } catch {
                // Continue even if AVAudioSession throws on simulator.
            }
        }
    }
}
#endif

func platformConfigureAudioSessionForPlayback() {
    #if os(iOS)
    PebbleAudioSessionConfigurator.shared.configureForPlaybackAsync()
    #endif
}

// MARK: - Cross-Platform View Modifiers (Zero #if os(...) in Business Views)

enum PebbleTitleDisplayMode {
    case inline
    case large
}

extension View {
    @ViewBuilder
    func pebbleNavTitleDisplayMode(_ mode: PebbleTitleDisplayMode) -> some View {
        #if os(iOS)
        switch mode {
        case .inline:
            self.navigationBarTitleDisplayMode(.inline)
        case .large:
            self.navigationBarTitleDisplayMode(.large)
        }
        #else
        self
        #endif
    }

    @ViewBuilder
    func pebbleMacSeamlessWindowToolbar() -> some View {
        #if os(macOS)
        modifier(PebbleMacSeamlessWindowToolbarModifier())
        #else
        self
        #endif
    }

    @ViewBuilder
    func pebbleGroupedListStyle() -> some View {
        #if os(iOS)
        self.listStyle(.insetGrouped)
        #else
        self.listStyle(.inset)
        #endif
    }

    @ViewBuilder
    func pebbleURLInputSemantics() -> some View {
        #if os(iOS)
        self
            .keyboardType(.URL)
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled(true)
        #else
        self.autocorrectionDisabled(true)
        #endif
    }

    @ViewBuilder
    func pebbleNoAutocap() -> some View {
        #if os(iOS)
        self
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled(true)
        #else
        self.autocorrectionDisabled(true)
        #endif
    }

    @ViewBuilder
    func pebbleSearchable(text: Binding<String>, prompt: String) -> some View {
        #if os(iOS)
        self.searchable(
            text: text,
            placement: .navigationBarDrawer(displayMode: .automatic),
            prompt: prompt
        )
        #else
        self.searchable(text: text, prompt: prompt)
        #endif
    }

    @ViewBuilder
    func pebbleHideSystemOverlays() -> some View {
        #if os(iOS)
        self.persistentSystemOverlays(.hidden)
        #else
        self
        #endif
    }

    @ViewBuilder
    func pebbleSheetDetentsMediumLarge() -> some View {
        #if os(iOS)
        self
            .presentationDetents([.medium, .large])
            .presentationDragIndicator(.visible)
        #else
        self.frame(minWidth: 460, minHeight: 520)
        #endif
    }

    @ViewBuilder
    func pebblePresentationDragIndicatorVisible() -> some View {
        #if os(iOS)
        self.presentationDragIndicator(.visible)
        #else
        self.frame(minWidth: 480, minHeight: 540)
        #endif
    }

    @ViewBuilder
    func pebbleSessionPresentation<SessionContent: View>(
        isPresented: Binding<Bool>,
        onDismiss: (() -> Void)? = nil,
        @ViewBuilder content: @escaping () -> SessionContent
    ) -> some View {
        #if os(iOS)
        self.fullScreenCover(isPresented: isPresented, onDismiss: onDismiss) {
            content()
                .statusBarHidden(true)
        }
        #else
        Group {
            if isPresented.wrappedValue {
                content()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .pebbleMacHideSessionToolbar()
                    .transition(.opacity)
            } else {
                self
                    .frame(minWidth: 760, minHeight: 540)
            }
        }
        .onChange(of: isPresented.wrappedValue) { wasPresented, nowPresented in
            if wasPresented && !nowPresented {
                onDismiss?()
            }
        }
        #endif
    }

    @ViewBuilder
    private func pebbleMacHideSessionToolbar() -> some View {
        #if os(macOS)
        if #available(macOS 15.0, *) {
            self
                .toolbar(removing: .title)
                .toolbar(removing: .sidebarToggle)
                .toolbar(.hidden, for: .windowToolbar)
        } else {
            self
                .toolbar(removing: .sidebarToggle)
                .toolbar(.hidden, for: .windowToolbar)
        }
        #else
        self
        #endif
    }

    @ViewBuilder
    func pebbleStageBorderlessMenu() -> some View {
        #if os(macOS)
        self
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
        #else
        self
        #endif
    }

    @ViewBuilder
    func pebbleDesktopWindowFit(
        videoWidth: Int,
        videoHeight: Int,
        onFullScreenChanged: ((Bool) -> Void)? = nil
    ) -> some View {
        #if os(macOS)
        self.background(
            PebbleMacDesktopWindowFitBridge(
                videoWidth: videoWidth,
                videoHeight: videoHeight,
                onFullScreenChanged: onFullScreenChanged
            )
            .frame(width: 0, height: 0)
        )
        #else
        self
        #endif
    }

    @ViewBuilder
    func pebbleApplyAppearance(_ appearance: AppAppearance) -> some View {
        #if os(macOS)
        self
            .preferredColorScheme(appearance.colorScheme)
            .onChange(of: appearance, initial: true) { _, next in
                switch next {
                case .system:
                    NSApp?.appearance = nil
                case .light:
                    NSApp?.appearance = NSAppearance(named: .aqua)
                case .dark:
                    NSApp?.appearance = NSAppearance(named: .darkAqua)
                }
            }
        #else
        self.preferredColorScheme(appearance.colorScheme)
        #endif
    }
}

// MARK: - Platform Settings Section Bridge (macOS Local Host Daemon & Menu Bar)

struct PlatformMacHostSettingsSection: View {
    var body: some View {
        #if os(macOS)
        MacHostSettingsSectionView()
        #else
        EmptyView()
        #endif
    }
}

// MARK: - Camera QR Scanner Bridge (AVFoundation on iOS, Manual Fallback on macOS)

func platformHasScannerCameraHardware() -> Bool {
    #if os(iOS)
    return PebbleCameraWarmup.shared.hasCameraHardware()
    #else
    return false
    #endif
}

/// Pre-warms camera hardware discovery on a background queue so tapping "Scan QR Code"
/// opens instantaneously with zero main-thread hitch.
func platformPrewarmQRScanner() {
    #if os(iOS)
    PebbleCameraWarmup.shared.prewarm()
    #endif
}

#if os(iOS)
private final class PebbleCameraWarmup: @unchecked Sendable {
    static let shared = PebbleCameraWarmup()
    private let lock = NSLock()
    private let warmupQueue = DispatchQueue(label: "ai.pebble.remotedesktop.camera.warmup", qos: .userInitiated)
    private var didProbe = false
    private var cachedDevice: AVCaptureDevice?

    func prewarm() {
        warmupQueue.async { [weak self] in
            _ = self?.resolveDeviceSync()
        }
    }

    func cachedOrResolveDevice() -> AVCaptureDevice? {
        lock.lock()
        let probed = didProbe
        let dev = cachedDevice
        lock.unlock()
        if probed { return dev }
        return resolveDeviceSync()
    }

    func hasCameraHardware() -> Bool {
        lock.lock()
        let probed = didProbe
        let dev = cachedDevice
        lock.unlock()
        if probed { return dev != nil }
        return resolveDeviceSync() != nil
    }

    private func resolveDeviceSync() -> AVCaptureDevice? {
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
        let found = discovery.devices.first ?? AVCaptureDevice.default(for: .video)
        lock.lock()
        cachedDevice = found
        didProbe = true
        lock.unlock()
        return found
    }
}

private func selectPebbleScannerCamera() -> AVCaptureDevice? {
    PebbleCameraWarmup.shared.cachedOrResolveDevice()
}
#endif

struct PlatformQRCameraPreview: View {
    var torchOn: Bool
    var onHasTorch: (Bool) -> Void
    var onCode: (String) -> Void
    var onInvalidCode: (String) -> Void

    var body: some View {
        #if os(iOS)
        PebbleIOSQRCameraPreview(
            torchOn: torchOn,
            onHasTorch: onHasTorch,
            onCode: onCode,
            onInvalidCode: onInvalidCode
        )
        #else
        EmptyView()
        #endif
    }
}

#if os(iOS)
private struct PebbleIOSQRCameraPreview: UIViewRepresentable {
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

        let previewLayer = view.previewLayer
        coordinator.sessionQueue.async {
            guard !coordinator.disposed else { return }
            guard let device = selectPebbleScannerCamera() else {
                DispatchQueue.main.async {
                    coordinator.onHasTorch(false)
                }
                return
            }

            coordinator.device = device
            let hasTorch = device.hasTorch
            DispatchQueue.main.async {
                guard !coordinator.disposed else { return }
                coordinator.onHasTorch(hasTorch)
                let rotationCoordinator = AVCaptureDevice.RotationCoordinator(device: device, previewLayer: previewLayer)
                coordinator.rotationCoordinator = rotationCoordinator
                coordinator.rotationObs = rotationCoordinator.observe(
                    \.videoRotationAngleForHorizonLevelPreview,
                    options: [.initial, .new]
                ) { [weak layer = previewLayer] _, change in
                    guard let angle = change.newValue else { return }
                    DispatchQueue.main.async {
                        if let conn = layer?.connection, conn.isVideoRotationAngleSupported(angle) {
                            conn.videoRotationAngle = angle
                        }
                    }
                }
            }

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
#endif

#if os(macOS)
private final class PebbleMacSeamlessTitlebarView: NSView {
    weak var appliedWindow: NSWindow?

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        applyIfNeeded()
    }

    func applyIfNeeded() {
        guard let window, appliedWindow !== window else { return }
        appliedWindow = window
        DispatchQueue.main.async { [weak window] in
            guard let window else { return }
            if #unavailable(macOS 26.0) {
                if !window.titlebarAppearsTransparent { window.titlebarAppearsTransparent = true }
            }
            if window.titlebarSeparatorStyle != .none { window.titlebarSeparatorStyle = .none }
            if window.toolbarStyle != .unified { window.toolbarStyle = .unified }
        }
    }
}

private struct PebbleMacSeamlessTitlebarBridge: NSViewRepresentable {
    func makeNSView(context: Context) -> PebbleMacSeamlessTitlebarView { PebbleMacSeamlessTitlebarView() }
    func updateNSView(_ nsView: PebbleMacSeamlessTitlebarView, context: Context) { nsView.applyIfNeeded() }
}

private struct PebbleMacSeamlessWindowToolbarModifier: ViewModifier {
    func body(content: Content) -> some View {
        if #available(macOS 26.0, *) {
            content.background(PebbleMacSeamlessTitlebarBridge())
        } else if #available(macOS 15.0, *) {
            content
                .toolbarBackgroundVisibility(.hidden, for: .windowToolbar)
                .background(PebbleMacSeamlessTitlebarBridge())
        } else {
            content.background(PebbleMacSeamlessTitlebarBridge())
        }
    }
}

private final class PebbleMacDesktopWindowFitView: NSView {
    struct SavedWindowState {
        let frame: NSRect
        let toolbarVisible: Bool
        let titleVisibility: NSWindow.TitleVisibility
        let titlebarAppearsTransparent: Bool
        let contentAspectRatio: NSSize
        let contentMinSize: NSSize
        let hadFullSizeContentView: Bool
    }

    private weak var managedWindow: NSWindow?
    private var savedState: SavedWindowState?
    private var lastAppliedResolution: (Int, Int)?
    private var currentResolution: (Int, Int) = (0, 0)
    private var willEnterFullScreenObserver: NSObjectProtocol?
    private var enterFullScreenObserver: NSObjectProtocol?
    private var willExitFullScreenObserver: NSObjectProtocol?
    private var exitFullScreenObserver: NSObjectProtocol?
    private var isTransitioningFullScreen = false
    private var didRestore = false
    var onFullScreenChanged: ((Bool) -> Void)?

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        if let window {
            attach(to: window)
            applyChromeAndAspect(videoWidth: currentResolution.0, videoHeight: currentResolution.1)
        } else {
            restoreWindowIfNeeded()
        }
    }

    deinit {
        removeObservers()
    }

    func update(videoWidth: Int, videoHeight: Int) {
        let resolutionChanged = currentResolution.0 != videoWidth || currentResolution.1 != videoHeight
        currentResolution = (videoWidth, videoHeight)
        guard let window else { return }
        let needsAttach = managedWindow !== window
        if needsAttach {
            attach(to: window)
        }
        guard needsAttach || resolutionChanged else { return }
        applyChromeAndAspect(videoWidth: videoWidth, videoHeight: videoHeight)
    }

    private func attach(to window: NSWindow) {
        guard managedWindow !== window else { return }
        restoreWindowIfNeeded()
        removeObservers()
        didRestore = false
        isTransitioningFullScreen = false
        managedWindow = window
        savedState = SavedWindowState(
            frame: window.frame,
            toolbarVisible: window.toolbar?.isVisible ?? true,
            titleVisibility: window.titleVisibility,
            titlebarAppearsTransparent: window.titlebarAppearsTransparent,
            contentAspectRatio: window.contentAspectRatio,
            contentMinSize: window.contentMinSize,
            hadFullSizeContentView: window.styleMask.contains(.fullSizeContentView)
        )

        willEnterFullScreenObserver = NotificationCenter.default.addObserver(
            forName: NSWindow.willEnterFullScreenNotification,
            object: window,
            queue: .main
        ) { [weak self] _ in
            guard let self, let win = self.managedWindow else { return }
            self.isTransitioningFullScreen = true
            win.contentAspectRatio = .zero
            win.contentMinSize = self.savedState?.contentMinSize ?? NSSize(width: 420, height: 280)
        }

        enterFullScreenObserver = NotificationCenter.default.addObserver(
            forName: NSWindow.didEnterFullScreenNotification,
            object: window,
            queue: .main
        ) { [weak self] _ in
            guard let self, self.managedWindow != nil else { return }
            self.isTransitioningFullScreen = false
            self.onFullScreenChanged?(true)
        }

        willExitFullScreenObserver = NotificationCenter.default.addObserver(
            forName: NSWindow.willExitFullScreenNotification,
            object: window,
            queue: .main
        ) { [weak self] _ in
            guard let self, self.managedWindow != nil else { return }
            self.isTransitioningFullScreen = true
        }

        exitFullScreenObserver = NotificationCenter.default.addObserver(
            forName: NSWindow.didExitFullScreenNotification,
            object: window,
            queue: .main
        ) { [weak self] _ in
            guard let self, let win = self.managedWindow else { return }
            self.isTransitioningFullScreen = false
            self.lastAppliedResolution = nil
            self.applyImmersiveChrome(to: win)
            self.onFullScreenChanged?(false)
            self.applyAspectFit(
                to: win,
                videoWidth: self.currentResolution.0,
                videoHeight: self.currentResolution.1,
                animate: true
            )
        }

        let initialFullScreen = window.styleMask.contains(.fullScreen)
        DispatchQueue.main.async { [weak self] in
            self?.onFullScreenChanged?(initialFullScreen)
        }
    }

    private func removeObservers() {
        if let willEnterFullScreenObserver {
            NotificationCenter.default.removeObserver(willEnterFullScreenObserver)
            self.willEnterFullScreenObserver = nil
        }
        if let enterFullScreenObserver {
            NotificationCenter.default.removeObserver(enterFullScreenObserver)
            self.enterFullScreenObserver = nil
        }
        if let willExitFullScreenObserver {
            NotificationCenter.default.removeObserver(willExitFullScreenObserver)
            self.willExitFullScreenObserver = nil
        }
        if let exitFullScreenObserver {
            NotificationCenter.default.removeObserver(exitFullScreenObserver)
            self.exitFullScreenObserver = nil
        }
    }

    private func applyChromeAndAspect(videoWidth: Int, videoHeight: Int) {
        guard let window = managedWindow, !isTransitioningFullScreen, !window.styleMask.contains(.fullScreen) else { return }
        DispatchQueue.main.async { [weak self, weak window] in
            guard let self, let window, self.managedWindow === window, !self.didRestore else { return }
            guard !self.isTransitioningFullScreen, !window.styleMask.contains(.fullScreen) else { return }
            self.applyImmersiveChrome(to: window)
            self.applyAspectFit(to: window, videoWidth: videoWidth, videoHeight: videoHeight, animate: true)
        }
    }

    private func applyImmersiveChrome(to window: NSWindow) {
        guard !isTransitioningFullScreen, !window.styleMask.contains(.fullScreen) else { return }
        if window.toolbar?.isVisible == true {
            window.toolbar?.isVisible = false
        }
        if window.titleVisibility != .hidden {
            window.titleVisibility = .hidden
        }
        if !window.titlebarAppearsTransparent {
            window.titlebarAppearsTransparent = true
        }
        if !window.styleMask.contains(.fullSizeContentView) {
            window.styleMask.insert(.fullSizeContentView)
        }
    }

    private func applyAspectFit(to window: NSWindow, videoWidth: Int, videoHeight: Int, animate: Bool) {
        // Do not attempt to resize a native fullscreen Space window or mid-transition; re-apply on exit.
        guard !isTransitioningFullScreen, !window.styleMask.contains(.fullScreen) else { return }
        guard videoWidth > 0, videoHeight > 0 else { return }
        if let last = lastAppliedResolution, last.0 == videoWidth && last.1 == videoHeight {
            return
        }

        let rawAspect = CGFloat(videoWidth) / CGFloat(videoHeight)
        guard rawAspect.isFinite, rawAspect >= 0.25, rawAspect <= 6.0 else { return }

        lastAppliedResolution = (videoWidth, videoHeight)

        let screenVisible = window.screen?.visibleFrame
            ?? NSScreen.main?.visibleFrame
            ?? NSRect(x: 0, y: 0, width: 1440, height: 900)

        let maxW = max(480, floor(screenVisible.width * 0.92))
        let maxH = max(320, floor(screenVisible.height * 0.92))

        // Keep proportional minimum bounds that never conflict with the remote aspect ratio.
        let minShort: CGFloat = 320
        let minW: CGFloat
        let minH: CGFloat
        if rawAspect >= 1.0 {
            minH = min(minShort, maxH)
            minW = min(round(minH * rawAspect), maxW)
        } else {
            minW = min(minShort, maxW)
            minH = min(round(minW / rawAspect), maxH)
        }
        window.contentMinSize = NSSize(width: minW, height: minH)
        window.contentAspectRatio = NSSize(width: CGFloat(videoWidth), height: CGFloat(videoHeight))

        let currentFrame = window.frame
        var targetW = min(max(currentFrame.width, 960), maxW)
        var targetH = targetW / rawAspect

        if targetH > maxH {
            targetH = maxH
            targetW = targetH * rawAspect
        }
        if targetW > maxW {
            targetW = maxW
            targetH = targetW / rawAspect
        }

        targetW = max(minW, round(targetW))
        targetH = max(minH, round(targetW / rawAspect))

        // Re-center around the current window center and keep fully inside visibleFrame.
        var originX = round(currentFrame.midX - targetW / 2.0)
        var originY = round(currentFrame.midY - targetH / 2.0)
        originX = min(max(originX, screenVisible.minX), max(screenVisible.minX, screenVisible.maxX - targetW))
        originY = min(max(originY, screenVisible.minY), max(screenVisible.minY, screenVisible.maxY - targetH))

        let newFrame = NSRect(x: originX, y: originY, width: targetW, height: targetH)
        if abs(newFrame.width - currentFrame.width) > 1.0 || abs(newFrame.height - currentFrame.height) > 1.0 {
            window.setFrame(newFrame, display: true, animate: animate)
        }
    }

    func restoreWindowIfNeeded() {
        guard !didRestore, let window = managedWindow, let saved = savedState else { return }
        didRestore = true
        isTransitioningFullScreen = false
        removeObservers()
        managedWindow = nil
        savedState = nil
        lastAppliedResolution = nil

        let applyRestore: (NSWindow) -> Void = { win in
            win.contentAspectRatio = saved.contentAspectRatio
            win.contentMinSize = saved.contentMinSize
            win.titleVisibility = saved.titleVisibility
            win.titlebarAppearsTransparent = saved.titlebarAppearsTransparent
            if !saved.hadFullSizeContentView && win.styleMask.contains(.fullSizeContentView) {
                win.styleMask.remove(.fullSizeContentView)
            }
            win.toolbar?.isVisible = saved.toolbarVisible
            if !win.styleMask.contains(.fullScreen) {
                win.setFrame(saved.frame, display: true, animate: true)
            }
        }

        applyRestore(window)
        // SwiftUI may reattach the NavigationSplitView toolbar on the next runloop turn.
        DispatchQueue.main.async { [weak window] in
            guard let window else { return }
            window.toolbar?.isVisible = saved.toolbarVisible
            window.titleVisibility = saved.titleVisibility
        }
    }
}

private struct PebbleMacDesktopWindowFitBridge: NSViewRepresentable {
    let videoWidth: Int
    let videoHeight: Int
    let onFullScreenChanged: ((Bool) -> Void)?

    func makeNSView(context: Context) -> PebbleMacDesktopWindowFitView {
        let view = PebbleMacDesktopWindowFitView()
        view.onFullScreenChanged = onFullScreenChanged
        view.update(videoWidth: videoWidth, videoHeight: videoHeight)
        return view
    }

    func updateNSView(_ nsView: PebbleMacDesktopWindowFitView, context: Context) {
        nsView.onFullScreenChanged = onFullScreenChanged
        nsView.update(videoWidth: videoWidth, videoHeight: videoHeight)
    }

    static func dismantleNSView(_ nsView: PebbleMacDesktopWindowFitView, coordinator: ()) {
        nsView.restoreWindowIfNeeded()
    }
}
#endif
