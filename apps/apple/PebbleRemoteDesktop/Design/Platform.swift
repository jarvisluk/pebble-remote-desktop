import AVFoundation
#if os(iOS)
import StoreKit
#endif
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

var platformIsMacOS: Bool {
    #if os(macOS)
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

/// Whether segmented scope pickers belong in the unified navigation toolbar (macOS) rather than inline above the list (iOS).
var platformUsesUnifiedScopeToolbar: Bool {
    #if os(macOS)
    return true
    #else
    return false
    #endif
}

/// Platform-native subtle background for split panes without harsh pure-black bands on macOS.
var platformPaneBackground: Color {
    #if os(macOS)
    return Color(nsColor: .windowBackgroundColor)
    #else
    return PebbleTheme.bgPrimary
    #endif
}

/// Platform-native master-detail split container (`HSplitView` on macOS, flexible `HStack` elsewhere).
struct PebbleMasterDetailContainer<Master: View, Detail: View>: View {
    let masterMinWidth: CGFloat
    let masterIdealWidth: CGFloat
    let masterMaxWidth: CGFloat
    @ViewBuilder let master: () -> Master
    @ViewBuilder let detail: () -> Detail

    init(
        masterMinWidth: CGFloat = 270,
        masterIdealWidth: CGFloat = 310,
        masterMaxWidth: CGFloat = 380,
        @ViewBuilder master: @escaping () -> Master,
        @ViewBuilder detail: @escaping () -> Detail
    ) {
        self.masterMinWidth = masterMinWidth
        self.masterIdealWidth = masterIdealWidth
        self.masterMaxWidth = masterMaxWidth
        self.master = master
        self.detail = detail
    }

    var body: some View {
        #if os(macOS)
        HSplitView {
            master()
                .frame(minWidth: masterMinWidth, idealWidth: masterIdealWidth, maxWidth: masterMaxWidth)
                .frame(maxHeight: .infinity)
            detail()
                .frame(minWidth: 360, maxWidth: .infinity, maxHeight: .infinity)
        }
        #else
        HStack(spacing: 0) {
            master()
                .frame(minWidth: masterMinWidth, idealWidth: masterIdealWidth, maxWidth: masterMaxWidth)
                .frame(maxHeight: .infinity)
            Divider()
            detail()
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        #endif
    }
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
func platformUsesNativeOwnerAuthBridge() -> Bool {
    #if os(macOS)
    return MacDaemonManager.shared.hasActiveOwnerAuthBridge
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

var platformSplitViewTopClearance: CGFloat {
    #if os(iOS)
    return 22
    #else
    return 0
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
    return .regular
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
    func pebbleUppercaseCodeTextInput() -> some View {
        #if os(iOS)
        self
            .textInputAutocapitalization(.characters)
            .autocorrectionDisabled(true)
        #else
        self.autocorrectionDisabled(true)
        #endif
    }

    @ViewBuilder
    func pebbleModalSheetFrame(minWidth: CGFloat = 440, idealWidth: CGFloat = 460, minHeight: CGFloat = 420) -> some View {
        #if os(macOS)
        self.frame(minWidth: minWidth, idealWidth: idealWidth, minHeight: minHeight)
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
    func pebbleRemoteDesktopWindowToolbar(
        isConnected: Bool,
        isViewOnly: Bool,
        onSpaceLeft: @escaping () -> Void,
        onMissionControl: @escaping () -> Void,
        onSpaceRight: @escaping () -> Void
    ) -> some View {
        #if os(macOS)
        let disabled = !isConnected || isViewOnly
        let spaceLeftLabel = PebbleI18n.t("desktop_space_left", fallback: "Previous Space")
        let missionControlLabel = PebbleI18n.t("desktop_mission_control", fallback: "Mission Control")
        let spaceRightLabel = PebbleI18n.t("desktop_space_right", fallback: "Next Space")
        self.toolbar {
            ToolbarItem(placement: .principal) {
                ControlGroup {
                    Button(action: onSpaceLeft) {
                        Image(systemName: "chevron.left")
                    }
                    .accessibilityLabel(spaceLeftLabel)
                    .help("\(spaceLeftLabel) (\(DesktopRemoteSystemShortcut.spaceLeftDisplay))")
                    .keyboardShortcut(.leftArrow, modifiers: [.control, .option, .command])
                    .disabled(disabled)

                    Button(action: onMissionControl) {
                        Image(systemName: "rectangle.3.group")
                    }
                    .accessibilityLabel(missionControlLabel)
                    .help("\(missionControlLabel) (\(DesktopRemoteSystemShortcut.missionControlDisplay))")
                    .keyboardShortcut(.upArrow, modifiers: [.control, .option, .command])
                    .disabled(disabled)

                    Button(action: onSpaceRight) {
                        Image(systemName: "chevron.right")
                    }
                    .accessibilityLabel(spaceRightLabel)
                    .help("\(spaceRightLabel) (\(DesktopRemoteSystemShortcut.spaceRightDisplay))")
                    .keyboardShortcut(.rightArrow, modifiers: [.control, .option, .command])
                    .disabled(disabled)
                }
            }
        }
        #else
        self
        #endif
    }

    @ViewBuilder
    func pebbleMacHideSessionToolbar() -> some View {
        #if os(macOS)
        // Never apply `.toolbar(.hidden, for: .windowToolbar)` to SwiftUI `Window` / `WindowGroup` scenes:
        // on macOS 15+ (and macOS 26/27), SwiftUI hides `NSTitlebarContainerView` and fades `NSTitlebarView`
        // to alpha 0, making the standard close/minimize/zoom traffic-light buttons invisible and unclickable.
        // Removing `.title` and `.sidebarToggle` keeps the titlebar clean while AppKit hides any leftover
        // `NSToolbar` via `DesktopWindowSizing.applyWindowedRemoteDesktopChrome(to:)` without hiding traffic lights.
        if #available(macOS 15.0, *) {
            self
                .toolbar(removing: .title)
                .toolbar(removing: .sidebarToggle)
        } else {
            self
                .toolbar(removing: .sidebarToggle)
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
    func pebbleRemoteDesktopWindowLauncher(
        requestHostKey: Binding<String?>,
        onFallbackOpen: @escaping () -> Void
    ) -> some View {
        #if os(macOS)
        self.modifier(PebbleMacDesktopWindowLauncherModifier(requestHostKey: requestHostKey))
        #else
        self.onChange(of: requestHostKey.wrappedValue) { _, next in
            if next != nil {
                requestHostKey.wrappedValue = nil
                onFallbackOpen()
            }
        }
        #endif
    }

    @ViewBuilder
    func pebbleDesktopStageSafeArea(isFullScreen: Bool) -> some View {
        #if os(macOS)
        if DesktopWindowSizing.shouldIgnoreSafeArea(isFullScreen: isFullScreen) {
            self.ignoresSafeArea()
        } else {
            self
        }
        #else
        self.ignoresSafeArea()
        #endif
    }

    @ViewBuilder
    func pebbleDesktopWindowFit(
        hostKey: String = "local",
        videoWidth: Int,
        videoHeight: Int,
        onFullScreenChanged: ((Bool) -> Void)? = nil
    ) -> some View {
        #if os(macOS)
        self.background(
            PebbleMacDesktopWindowFitBridge(
                hostKey: hostKey,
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

struct PlatformMacMenuBarLoginSettingsSection: View {
    var body: some View {
        #if os(macOS)
        MacHostMenuBarLoginSectionView()
        #else
        EmptyView()
        #endif
    }
}

struct PlatformMacDaemonControls: View {
    var body: some View {
        #if os(macOS)
        MacHostDaemonControlsView()
        #else
        EmptyView()
        #endif
    }
}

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

#endif

// MARK: - Remote Desktop Standalone Window Sizing & Persistence (1:1 Default + Manual Resize Memory)

enum DesktopWindowSizing {
    static let defaultMaxFraction: CGFloat = 0.92
    static let defaultMinShortSide: CGFloat = 320
    static let minAspectRatio: CGFloat = 0.25
    static let maxAspectRatio: CGFloat = 6.0
    static let fallbackSize = CGSize(width: 1280, height: 720)

    static func normalizeHostKey(_ rawKey: String) -> String {
        let trimmed = rawKey.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return trimmed.isEmpty ? "local" : trimmed
    }

    static func defaultsKey(prefix: String, hostKey: String) -> String {
        "\(prefix).\(normalizeHostKey(hostKey))"
    }

    static func validAspectRatio(videoWidth: Int, videoHeight: Int) -> CGFloat? {
        guard videoWidth > 0, videoHeight > 0 else { return nil }
        let ratio = CGFloat(videoWidth) / CGFloat(videoHeight)
        guard ratio.isFinite, ratio >= minAspectRatio, ratio <= maxAspectRatio else { return nil }
        return ratio
    }

    static func maxBounds(for visibleFrame: CGRect, maxFraction: CGFloat = defaultMaxFraction) -> CGSize {
        let fraction = min(max(maxFraction, 0.25), 1.0)
        let maxW = max(320, floor(max(visibleFrame.width, 320) * fraction))
        let maxH = max(240, floor(max(visibleFrame.height, 240) * fraction))
        return CGSize(width: maxW, height: maxH)
    }

    static func aspectClampedMinSize(
        videoWidth: Int,
        videoHeight: Int,
        visibleFrame: CGRect,
        maxFraction: CGFloat = defaultMaxFraction,
        minShortSide: CGFloat = defaultMinShortSide
    ) -> CGSize {
        let bounds = maxBounds(for: visibleFrame, maxFraction: maxFraction)
        guard let aspect = validAspectRatio(videoWidth: videoWidth, videoHeight: videoHeight) else {
            return CGSize(width: min(420, bounds.width), height: min(280, bounds.height))
        }
        if aspect >= 1.0 {
            let minH = min(minShortSide, bounds.height)
            let minW = min(round(minH * aspect), bounds.width)
            return CGSize(width: minW, height: minH)
        } else {
            let minW = min(minShortSide, bounds.width)
            let minH = min(round(minW / aspect), bounds.height)
            return CGSize(width: minW, height: minH)
        }
    }

    /// Computes the initial 1:1 logical proportion of the remote desktop frame,
    /// proportionally clamped to fit inside `visibleFrame * maxFraction` without clipping.
    static func initialOneToOneSize(
        videoWidth: Int,
        videoHeight: Int,
        visibleFrame: CGRect,
        maxFraction: CGFloat = defaultMaxFraction,
        minShortSide: CGFloat = defaultMinShortSide
    ) -> CGSize {
        let bounds = maxBounds(for: visibleFrame, maxFraction: maxFraction)
        guard let aspect = validAspectRatio(videoWidth: videoWidth, videoHeight: videoHeight) else {
            return clampedSavedSize(fallbackSize, visibleFrame: visibleFrame, maxFraction: maxFraction, minShortSide: minShortSide)
        }
        let minSize = aspectClampedMinSize(
            videoWidth: videoWidth,
            videoHeight: videoHeight,
            visibleFrame: visibleFrame,
            maxFraction: maxFraction,
            minShortSide: minShortSide
        )
        var targetW = CGFloat(videoWidth)
        var targetH = CGFloat(videoHeight)
        if targetW > bounds.width {
            let scale = bounds.width / targetW
            targetW = bounds.width
            targetH = targetH * scale
        }
        if targetH > bounds.height {
            let scale = bounds.height / targetH
            targetH = bounds.height
            targetW = targetW * scale
        }
        let clampedW = min(bounds.width, max(minSize.width, round(targetW)))
        let clampedH = min(bounds.height, max(minSize.height, round(clampedW / aspect)))
        return CGSize(width: clampedW, height: clampedH)
    }

    /// Clamps a manually resized saved window size so it always fits inside the current screen's visibleFrame.
    static func clampedSavedSize(
        _ saved: CGSize,
        visibleFrame: CGRect,
        maxFraction: CGFloat = defaultMaxFraction,
        minShortSide: CGFloat = defaultMinShortSide
    ) -> CGSize {
        let bounds = maxBounds(for: visibleFrame, maxFraction: maxFraction)
        var targetW = saved.width
        var targetH = saved.height
        guard targetW.isFinite, targetH.isFinite, targetW > 0, targetH > 0 else {
            return clampedSavedSize(fallbackSize, visibleFrame: visibleFrame, maxFraction: maxFraction, minShortSide: minShortSide)
        }
        let aspect = targetW / targetH
        if targetW > bounds.width {
            targetW = bounds.width
            targetH = targetW / aspect
        }
        if targetH > bounds.height {
            targetH = bounds.height
            targetW = targetH * aspect
        }
        let minW = min(minShortSide, bounds.width)
        let minH = min(min(240, minShortSide), bounds.height)
        return CGSize(
            width: min(bounds.width, max(minW, round(targetW))),
            height: min(bounds.height, max(minH, round(targetH)))
        )
    }

    /// Saved manual resize always takes precedence over the default 1:1 size.
    static func resolveWindowSize(
        savedSize: CGSize?,
        videoWidth: Int,
        videoHeight: Int,
        visibleFrame: CGRect,
        maxFraction: CGFloat = defaultMaxFraction,
        minShortSide: CGFloat = defaultMinShortSide
    ) -> CGSize {
        if let savedSize, savedSize.width.isFinite, savedSize.height.isFinite, savedSize.width > 0, savedSize.height > 0 {
            return clampedSavedSize(savedSize, visibleFrame: visibleFrame, maxFraction: maxFraction, minShortSide: minShortSide)
        }
        return initialOneToOneSize(
            videoWidth: videoWidth,
            videoHeight: videoHeight,
            visibleFrame: visibleFrame,
            maxFraction: maxFraction,
            minShortSide: minShortSide
        )
    }

    static func centeredFrame(size: CGSize, around referenceCenter: CGPoint, visibleFrame: CGRect) -> CGRect {
        let clampedW = min(size.width, max(1, visibleFrame.width))
        let clampedH = min(size.height, max(1, visibleFrame.height))
        var originX = round(referenceCenter.x - clampedW / 2.0)
        var originY = round(referenceCenter.y - clampedH / 2.0)
        originX = min(max(originX, visibleFrame.minX), max(visibleFrame.minX, visibleFrame.maxX - clampedW))
        originY = min(max(originY, visibleFrame.minY), max(visibleFrame.minY, visibleFrame.maxY - clampedH))
        return CGRect(x: originX, y: originY, width: clampedW, height: clampedH)
    }

    static func targetVisibleFrame(
        for frame: CGRect,
        availableVisibleFrames: [CGRect],
        fallbackVisibleFrame: CGRect
    ) -> CGRect {
        let validScreens = availableVisibleFrames.filter {
            $0.origin.x.isFinite && $0.origin.y.isFinite && $0.width.isFinite && $0.height.isFinite
                && $0.width > 0 && $0.height > 0
        }
        var bestScreen: CGRect?
        var bestArea: CGFloat = 0
        for screen in validScreens {
            let overlap = frame.intersection(screen)
            if !overlap.isNull && overlap.width > 0 && overlap.height > 0 {
                let area = overlap.width * overlap.height
                if area > bestArea {
                    bestArea = area
                    bestScreen = screen
                }
            }
        }
        if let bestScreen {
            return bestScreen
        }
        if fallbackVisibleFrame.origin.x.isFinite && fallbackVisibleFrame.origin.y.isFinite
            && fallbackVisibleFrame.width.isFinite && fallbackVisibleFrame.height.isFinite
            && fallbackVisibleFrame.width > 0 && fallbackVisibleFrame.height > 0 {
            return fallbackVisibleFrame
        }
        return validScreens.first ?? CGRect(x: 0, y: 0, width: 1440, height: 900)
    }

    static func clampedFrame(
        origin: CGPoint,
        size: CGSize,
        availableVisibleFrames: [CGRect],
        fallbackVisibleFrame: CGRect
    ) -> CGRect {
        let candidate = CGRect(origin: origin, size: size)
        let visible = targetVisibleFrame(
            for: candidate,
            availableVisibleFrames: availableVisibleFrames,
            fallbackVisibleFrame: fallbackVisibleFrame
        )
        let clampedW = min(max(1, round(size.width)), max(1, visible.width))
        let clampedH = min(max(1, round(size.height)), max(1, visible.height))
        let originX = min(max(round(origin.x), visible.minX), max(visible.minX, visible.maxX - clampedW))
        let originY = min(max(round(origin.y), visible.minY), max(visible.minY, visible.maxY - clampedH))
        return CGRect(x: originX, y: originY, width: clampedW, height: clampedH)
    }

    /// Computes the outer frame size needed to display `contentSize` cleanly below a window's titlebar.
    static func frameSize(forContentSize contentSize: CGSize, titlebarHeight: CGFloat) -> CGSize {
        let inset = titlebarHeight.isFinite ? max(0, titlebarHeight) : 0
        return CGSize(width: contentSize.width, height: contentSize.height + inset)
    }

    /// Computes the remote content size from an outer frame size by subtracting the titlebar height.
    static func contentSize(forFrameSize frameSize: CGSize, titlebarHeight: CGFloat) -> CGSize {
        let inset = titlebarHeight.isFinite ? max(0, titlebarHeight) : 0
        return CGSize(width: frameSize.width, height: max(1, frameSize.height - inset))
    }

    /// Windowed mode must respect the titlebar safe area so the remote menu bar is never clipped or blurred.
    static func shouldIgnoreSafeArea(isFullScreen: Bool) -> Bool {
        isFullScreen
    }

    #if os(macOS)
    private final class WeakWindowBox {
        weak var window: NSWindow?
        init(_ window: NSWindow) { self.window = window }
    }

    @MainActor
    private static weak var registeredMainWindowBox: NSWindow?

    @MainActor
    private static var registeredWindows: [String: WeakWindowBox] = [:]

    @MainActor
    private static var closingWindowIDs: Set<ObjectIdentifier> = []

    @MainActor
    static var registeredMainWindow: NSWindow? {
        registeredMainWindowBox
    }

    @MainActor
    static func registerMainWindow(_ window: NSWindow) {
        registeredMainWindowBox = window
        unregisterRemoteDesktopWindow(window)
    }

    @MainActor
    static func isRegisteredRemoteDesktopWindow(_ window: NSWindow) -> Bool {
        registeredWindows.values.contains { $0.window === window }
    }

    @MainActor
    static func isClosingRemoteDesktopWindow(_ window: NSWindow) -> Bool {
        closingWindowIDs.contains(ObjectIdentifier(window))
    }

    /// Clears aspect-ratio locking safely on macOS AppKit windows.
    /// Never assign `window.contentAspectRatio = .zero`: AppKit leaves `resizeIncrements` at `(0, 0)`,
    /// which causes `_NSExitFullScreenTransitionController` to compute a NaN frame and throw
    /// `NSInternalInconsistencyException` (`NSWindow.m:1086`) when exiting full screen.
    @MainActor
    static func clearContentAspectRatio(on window: NSWindow) {
        window.contentResizeIncrements = NSSize(width: 1, height: 1)
    }

    /// Applies a 1:1 content aspect ratio lock when positive dimensions are given, or cleanly unlocks resizing.
    @MainActor
    static func applyContentAspectRatio(videoWidth: Int, videoHeight: Int, unlocked: Bool, to window: NSWindow) {
        if !unlocked, videoWidth > 0, videoHeight > 0 {
            window.contentAspectRatio = NSSize(width: CGFloat(videoWidth), height: CGFloat(videoHeight))
        } else {
            clearContentAspectRatio(on: window)
        }
    }

    /// Configures a windowed (non-fullscreen) remote-desktop `NSWindow` so the titlebar stays opaque
    /// and strictly above `contentView`, text title is hidden, the native toolbar stays visible in
    /// compact unified style when session controls are present (hiding empty toolbars), and the standard
    /// macOS close/minimize/zoom traffic-light buttons remain visible and interactive.
    @MainActor
    static func applyWindowedRemoteDesktopChrome(to window: NSWindow, keepToolbarVisible: Bool = false) {
        guard !window.styleMask.contains(.fullScreen) else { return }
        let requiredControls: NSWindow.StyleMask = [.titled, .closable, .miniaturizable, .resizable]
        if !window.styleMask.isSuperset(of: requiredControls) {
            window.styleMask.formUnion(requiredControls)
        }
        if let toolbar = window.toolbar {
            let shouldShowToolbar = keepToolbarVisible || !toolbar.items.isEmpty
            if toolbar.isVisible != shouldShowToolbar {
                toolbar.isVisible = shouldShowToolbar
            }
            if shouldShowToolbar && window.toolbarStyle != .unifiedCompact {
                window.toolbarStyle = .unifiedCompact
            }
        }
        if window.titleVisibility != .hidden {
            window.titleVisibility = .hidden
        }
        // Keep the macOS titlebar opaque and strictly above contentView in windowed mode
        // so traffic lights never overlap or blur the remote desktop menu bar.
        if window.titlebarAppearsTransparent {
            window.titlebarAppearsTransparent = false
        }
        if window.styleMask.contains(.fullSizeContentView) {
            window.styleMask.remove(.fullSizeContentView)
        }
        for buttonType in [NSWindow.ButtonType.closeButton, .miniaturizeButton, .zoomButton] {
            if let button = window.standardWindowButton(buttonType) {
                if button.isHidden {
                    button.isHidden = false
                }
                if button.alphaValue < 1.0 {
                    button.alphaValue = 1.0
                }
            }
        }
    }

    @MainActor
    static func registerRemoteDesktopWindow(_ window: NSWindow, forHost hostKey: String) {
        guard window !== registeredMainWindowBox else { return }
        let key = normalizeHostKey(hostKey)
        closingWindowIDs.remove(ObjectIdentifier(window))
        registeredWindows[key] = WeakWindowBox(window)
    }

    @MainActor
    static func unregisterRemoteDesktopWindow(_ window: NSWindow) {
        closingWindowIDs.remove(ObjectIdentifier(window))
        registeredWindows = registeredWindows.filter { $0.value.window != nil && $0.value.window !== window }
    }

    @MainActor
    static func resolveRemoteDesktopWindow(forHost hostKey: String) -> NSWindow? {
        let key = normalizeHostKey(hostKey)
        if let exact = registeredWindows[key]?.window, exact !== registeredMainWindowBox {
            return exact
        }
        if let keyWin = NSApp?.keyWindow,
           keyWin !== registeredMainWindowBox,
           isRegisteredRemoteDesktopWindow(keyWin) {
            return keyWin
        }
        let liveRegistered = registeredWindows.values.compactMap(\.window).filter { $0 !== registeredMainWindowBox }
        if liveRegistered.count == 1 {
            return liveRegistered[0]
        }
        return nil
    }

    /// Safely dismisses a standalone remote-desktop window across windowed, sheet-attached
    /// (e.g. `.confirmationDialog`), and native macOS Full Screen states:
    /// 1. Ends any attached modal sheets so AppKit does not silently drop close or fullscreen exit.
    /// 2. Exits native Full Screen first so AppKit tears down the Full Screen Space cleanly.
    /// 3. Invokes SwiftUI `dismiss()` and falls back to AppKit `NSWindow.close()` if the window
    ///    remains open, guaranteeing no stranded black "Session Paused" window.
    /// 4. Invokes `onComplete` so the caller can activate/restore the main Computers window.
    @MainActor
    static func dismissRemoteDesktopWindowSafely(
        hostKey: String,
        dismiss: @escaping @MainActor () -> Void,
        onComplete: (@MainActor () -> Void)? = nil
    ) {
        guard let window = resolveRemoteDesktopWindow(forHost: hostKey) else {
            dismiss()
            onComplete?()
            return
        }
        let windowID = ObjectIdentifier(window)
        guard !closingWindowIDs.contains(windowID) else {
            return
        }
        closingWindowIDs.insert(windowID)

        let closeAndComplete: @MainActor () -> Void = {
            for sheet in window.sheets {
                window.endSheet(sheet)
            }
            if let attached = window.attachedSheet {
                window.endSheet(attached)
            }
            dismiss()
            if window.isVisible || window.isMiniaturized {
                window.close()
            }
            unregisterRemoteDesktopWindow(window)
            onComplete?()
        }

        let proceedAfterSheets: @MainActor () -> Void = {
            guard window.styleMask.contains(.fullScreen) else {
                closeAndComplete()
                return
            }
            clearContentAspectRatio(on: window)
            var didFinish = false
            var observer: NSObjectProtocol?
            let finish: @MainActor () -> Void = {
                guard !didFinish else { return }
                didFinish = true
                if let observer {
                    NotificationCenter.default.removeObserver(observer)
                }
                observer = nil
                DispatchQueue.main.async {
                    closeAndComplete()
                }
            }
            observer = NotificationCenter.default.addObserver(
                forName: NSWindow.didExitFullScreenNotification,
                object: window,
                queue: .main
            ) { _ in
                MainActor.assumeIsolated {
                    finish()
                }
            }
            DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) {
                finish()
            }
            window.toggleFullScreen(nil)
        }

        if window.attachedSheet != nil || !window.sheets.isEmpty {
            for sheet in window.sheets {
                window.endSheet(sheet)
            }
            if let attached = window.attachedSheet {
                window.endSheet(attached)
            }
            DispatchQueue.main.async {
                proceedAfterSheets()
            }
        } else {
            proceedAfterSheets()
        }
    }
    #endif
}

final class DesktopWindowSizeStore {
    private let defaults: UserDefaults
    private let keyPrefix: String

    init(defaults: UserDefaults = .standard, keyPrefix: String) {
        self.defaults = defaults
        self.keyPrefix = keyPrefix
    }

    func savedSize(forHost hostKey: String) -> CGSize? {
        let key = DesktopWindowSizing.defaultsKey(prefix: keyPrefix, hostKey: hostKey)
        guard let dict = defaults.dictionary(forKey: key),
              let w = dict["width"] as? Double,
              let h = dict["height"] as? Double,
              w.isFinite, h.isFinite, w > 0, h > 0 else {
            return nil
        }
        return CGSize(width: w, height: h)
    }

    func saveSize(_ size: CGSize, forHost hostKey: String) {
        guard size.width.isFinite, size.height.isFinite, size.width > 0, size.height > 0 else { return }
        let key = DesktopWindowSizing.defaultsKey(prefix: keyPrefix, hostKey: hostKey)
        defaults.set(["width": Double(round(size.width)), "height": Double(round(size.height))], forKey: key)
    }

    func clearSize(forHost hostKey: String) {
        let key = DesktopWindowSizing.defaultsKey(prefix: keyPrefix, hostKey: hostKey)
        defaults.removeObject(forKey: key)
    }

    func savedOrigin(forHost hostKey: String) -> CGPoint? {
        let key = DesktopWindowSizing.defaultsKey(prefix: "\(keyPrefix).origin", hostKey: hostKey)
        guard let dict = defaults.dictionary(forKey: key),
              let x = dict["x"] as? Double,
              let y = dict["y"] as? Double,
              x.isFinite, y.isFinite else {
            return nil
        }
        return CGPoint(x: x, y: y)
    }

    func saveOrigin(_ origin: CGPoint, forHost hostKey: String) {
        guard origin.x.isFinite, origin.y.isFinite else { return }
        let key = DesktopWindowSizing.defaultsKey(prefix: "\(keyPrefix).origin", hostKey: hostKey)
        defaults.set(["x": Double(round(origin.x)), "y": Double(round(origin.y))], forKey: key)
    }

    func clearOrigin(forHost hostKey: String) {
        let key = DesktopWindowSizing.defaultsKey(prefix: "\(keyPrefix).origin", hostKey: hostKey)
        defaults.removeObject(forKey: key)
    }
}

// MARK: - Remote Desktop Stage Presentation Policy (Intentional Exit vs Passive Pause)

enum DesktopStageBodyMode: Equatable, Sendable {
    case activeStage
    case pausedOrInterrupted
    case exiting
}

enum DesktopStagePresentationPolicy {
    static func resolveBodyMode(isStageActive: Bool, isExitingSession: Bool) -> DesktopStageBodyMode {
        if isExitingSession {
            return .exiting
        }
        return isStageActive ? .activeStage : .pausedOrInterrupted
    }
}

// MARK: - Main Window Frame Sizing & Persistence (Close-to-Menu-Bar + Restart Safe)

enum MainWindowFrameSizing {
    static let defaultSize = CGSize(width: 1120, height: 740)
    static let minSize = CGSize(width: 760, height: 540)
    static let minValidPersistedSize = CGSize(width: 480, height: 320)

    static func isValidFrame(_ frame: CGRect) -> Bool {
        frame.origin.x.isFinite
            && frame.origin.y.isFinite
            && frame.width.isFinite
            && frame.height.isFinite
            && frame.width >= minValidPersistedSize.width
            && frame.height >= minValidPersistedSize.height
    }

    static func clampedFrame(
        _ frame: CGRect,
        availableVisibleFrames: [CGRect],
        fallbackVisibleFrame: CGRect
    ) -> CGRect {
        let visible = DesktopWindowSizing.targetVisibleFrame(
            for: frame,
            availableVisibleFrames: availableVisibleFrames,
            fallbackVisibleFrame: fallbackVisibleFrame
        )
        let effectiveMinW = min(minSize.width, max(1, visible.width))
        let effectiveMinH = min(minSize.height, max(1, visible.height))
        let clampedW = min(visible.width, max(effectiveMinW, round(frame.width)))
        let clampedH = min(visible.height, max(effectiveMinH, round(frame.height)))
        let originX = min(max(round(frame.origin.x), visible.minX), max(visible.minX, visible.maxX - clampedW))
        let originY = min(max(round(frame.origin.y), visible.minY), max(visible.minY, visible.maxY - clampedH))
        return CGRect(x: originX, y: originY, width: clampedW, height: clampedH)
    }

    static func defaultCenteredFrame(in visibleFrame: CGRect) -> CGRect {
        let safeVisible = DesktopWindowSizing.targetVisibleFrame(
            for: visibleFrame,
            availableVisibleFrames: [visibleFrame],
            fallbackVisibleFrame: CGRect(x: 0, y: 0, width: 1440, height: 900)
        )
        let effectiveMinW = min(minSize.width, max(1, safeVisible.width))
        let effectiveMinH = min(minSize.height, max(1, safeVisible.height))
        let width = min(safeVisible.width, max(effectiveMinW, defaultSize.width))
        let height = min(safeVisible.height, max(effectiveMinH, defaultSize.height))
        let originX = round(safeVisible.minX + (safeVisible.width - width) / 2.0)
        let originY = round(safeVisible.minY + (safeVisible.height - height) / 2.0)
        return CGRect(x: originX, y: originY, width: width, height: height)
    }

    static func resolveFrame(
        savedFrame: CGRect?,
        availableVisibleFrames: [CGRect],
        fallbackVisibleFrame: CGRect
    ) -> CGRect {
        if let savedFrame, isValidFrame(savedFrame) {
            return clampedFrame(
                savedFrame,
                availableVisibleFrames: availableVisibleFrames,
                fallbackVisibleFrame: fallbackVisibleFrame
            )
        }
        return defaultCenteredFrame(in: fallbackVisibleFrame)
    }
}

final class MainWindowFrameStore {
    private let defaults: UserDefaults
    private let key: String

    init(defaults: UserDefaults = .standard, key: String = "pebble.remoteDesktop.mac.mainWindowFrame") {
        self.defaults = defaults
        self.key = key
    }

    func savedFrame() -> CGRect? {
        guard let dict = defaults.dictionary(forKey: key),
              let x = dict["x"] as? Double,
              let y = dict["y"] as? Double,
              let w = dict["width"] as? Double,
              let h = dict["height"] as? Double else {
            return nil
        }
        let rect = CGRect(x: x, y: y, width: w, height: h)
        return MainWindowFrameSizing.isValidFrame(rect) ? rect : nil
    }

    func saveFrame(_ frame: CGRect) {
        guard MainWindowFrameSizing.isValidFrame(frame) else { return }
        defaults.set(
            [
                "x": Double(round(frame.origin.x)),
                "y": Double(round(frame.origin.y)),
                "width": Double(round(frame.width)),
                "height": Double(round(frame.height))
            ],
            forKey: key
        )
    }

    func clear() {
        defaults.removeObject(forKey: key)
    }
}

#if os(macOS)
private final class PebbleMacDesktopWindowFitView: NSView {
    private static let sizeStore = DesktopWindowSizeStore(keyPrefix: "pebble.remoteDesktop.windowSize")

    private weak var managedWindow: NSWindow?
    private var currentHostKey: String = "local"
    private var lastAppliedSignature: String?
    private var currentResolution: (Int, Int) = (0, 0)
    private var willEnterFullScreenObserver: NSObjectProtocol?
    private var enterFullScreenObserver: NSObjectProtocol?
    private var willExitFullScreenObserver: NSObjectProtocol?
    private var exitFullScreenObserver: NSObjectProtocol?
    private var endLiveResizeObserver: NSObjectProtocol?
    private var didMoveObserver: NSObjectProtocol?
    private var willCloseObserver: NSObjectProtocol?
    private var isTransitioningFullScreen = false
    private var isApplyingProgrammaticResize = false
    private var hasUserResizedInSession = false
    private var hasUserMovedInSession = false
    private var didDetach = false
    var onFullScreenChanged: ((Bool) -> Void)?

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        if let window {
            attach(to: window)
            applyChromeAndSize(hostKey: currentHostKey, videoWidth: currentResolution.0, videoHeight: currentResolution.1, force: true)
        } else {
            detachWindowIfNeeded()
        }
    }

    deinit {
        removeObservers()
    }

    func update(hostKey: String, videoWidth: Int, videoHeight: Int) {
        let normalizedHost = DesktopWindowSizing.normalizeHostKey(hostKey)
        let hostChanged = currentHostKey != normalizedHost
        let resolutionChanged = currentResolution.0 != videoWidth || currentResolution.1 != videoHeight
        if hostChanged {
            currentHostKey = normalizedHost
            hasUserResizedInSession = false
            hasUserMovedInSession = false
            lastAppliedSignature = nil
        }
        currentResolution = (videoWidth, videoHeight)
        guard let window else { return }
        let needsAttach = managedWindow !== window
        if needsAttach {
            attach(to: window)
        } else if hostChanged {
            DesktopWindowSizing.registerRemoteDesktopWindow(window, forHost: currentHostKey)
        }
        guard needsAttach || hostChanged || resolutionChanged else { return }
        applyChromeAndSize(hostKey: currentHostKey, videoWidth: videoWidth, videoHeight: videoHeight, force: needsAttach || hostChanged)
    }

    private func attach(to window: NSWindow) {
        guard managedWindow !== window else { return }
        detachWindowIfNeeded()
        removeObservers()
        didDetach = false
        isTransitioningFullScreen = false
        isApplyingProgrammaticResize = false
        managedWindow = window
        DesktopWindowSizing.registerRemoteDesktopWindow(window, forHost: currentHostKey)

        willEnterFullScreenObserver = NotificationCenter.default.addObserver(
            forName: NSWindow.willEnterFullScreenNotification,
            object: window,
            queue: .main
        ) { [weak self] _ in
            guard let self, let win = self.managedWindow else { return }
            self.isTransitioningFullScreen = true
            DesktopWindowSizing.clearContentAspectRatio(on: win)
            win.contentMinSize = NSSize(width: 420, height: 280)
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
            self.lastAppliedSignature = nil
            self.onFullScreenChanged?(false)
            // Defer chrome & frame restoration to the next runloop tick so AppKit completes
            // _NSExitFullScreenTransitionController teardown before any styleMask or setFrame change.
            DispatchQueue.main.async { [weak self, weak win] in
                guard let self, let win, self.managedWindow === win, !self.didDetach else { return }
                guard !DesktopWindowSizing.isClosingRemoteDesktopWindow(win) else { return }
                guard !self.isTransitioningFullScreen, !win.styleMask.contains(.fullScreen) else { return }
                self.applyImmersiveChrome(to: win)
                self.applyResolvedSize(
                    to: win,
                    hostKey: self.currentHostKey,
                    videoWidth: self.currentResolution.0,
                    videoHeight: self.currentResolution.1,
                    animate: false,
                    force: true
                )
            }
        }

        endLiveResizeObserver = NotificationCenter.default.addObserver(
            forName: NSWindow.didEndLiveResizeNotification,
            object: window,
            queue: .main
        ) { [weak self] _ in
            guard let self, let win = self.managedWindow else { return }
            guard !self.isApplyingProgrammaticResize,
                  !self.isTransitioningFullScreen,
                  !win.styleMask.contains(.fullScreen),
                  !win.isMiniaturized else { return }
            self.hasUserResizedInSession = true
            let titlebarHeight = max(0, win.frame.height - win.contentLayoutRect.height)
            let contentSize = DesktopWindowSizing.contentSize(forFrameSize: win.frame.size, titlebarHeight: titlebarHeight)
            Self.sizeStore.saveSize(contentSize, forHost: self.currentHostKey)
            Self.sizeStore.saveOrigin(win.frame.origin, forHost: self.currentHostKey)
        }

        didMoveObserver = NotificationCenter.default.addObserver(
            forName: NSWindow.didMoveNotification,
            object: window,
            queue: .main
        ) { [weak self] _ in
            guard let self, let win = self.managedWindow else { return }
            guard !self.isApplyingProgrammaticResize,
                  !self.isTransitioningFullScreen,
                  !win.styleMask.contains(.fullScreen),
                  !win.isMiniaturized else { return }
            self.hasUserMovedInSession = true
            Self.sizeStore.saveOrigin(win.frame.origin, forHost: self.currentHostKey)
        }

        willCloseObserver = NotificationCenter.default.addObserver(
            forName: NSWindow.willCloseNotification,
            object: window,
            queue: .main
        ) { [weak self] _ in
            guard let self, let win = self.managedWindow else { return }
            guard !self.isTransitioningFullScreen,
                  !win.styleMask.contains(.fullScreen),
                  !win.isMiniaturized else { return }
            Self.sizeStore.saveOrigin(win.frame.origin, forHost: self.currentHostKey)
            if self.hasUserResizedInSession {
                let titlebarHeight = max(0, win.frame.height - win.contentLayoutRect.height)
                let contentSize = DesktopWindowSizing.contentSize(forFrameSize: win.frame.size, titlebarHeight: titlebarHeight)
                Self.sizeStore.saveSize(contentSize, forHost: self.currentHostKey)
            }
        }

        let initialFullScreen = window.styleMask.contains(.fullScreen)
        DispatchQueue.main.async { [weak self] in
            self?.onFullScreenChanged?(initialFullScreen)
        }
    }

    private func removeObservers() {
        for observer in [
            willEnterFullScreenObserver,
            enterFullScreenObserver,
            willExitFullScreenObserver,
            exitFullScreenObserver,
            endLiveResizeObserver,
            didMoveObserver,
            willCloseObserver
        ] {
            if let observer {
                NotificationCenter.default.removeObserver(observer)
            }
        }
        willEnterFullScreenObserver = nil
        enterFullScreenObserver = nil
        willExitFullScreenObserver = nil
        exitFullScreenObserver = nil
        endLiveResizeObserver = nil
        didMoveObserver = nil
        willCloseObserver = nil
    }

    private func applyChromeAndSize(hostKey: String, videoWidth: Int, videoHeight: Int, force: Bool) {
        guard let window = managedWindow, !isTransitioningFullScreen, !window.styleMask.contains(.fullScreen) else { return }
        DispatchQueue.main.async { [weak self, weak window] in
            guard let self, let window, self.managedWindow === window, !self.didDetach else { return }
            guard !self.isTransitioningFullScreen, !window.styleMask.contains(.fullScreen) else { return }
            self.applyImmersiveChrome(to: window)
            self.applyResolvedSize(
                to: window,
                hostKey: hostKey,
                videoWidth: videoWidth,
                videoHeight: videoHeight,
                animate: !force,
                force: force
            )
        }
    }

    private func applyImmersiveChrome(to window: NSWindow) {
        guard !isTransitioningFullScreen, !window.styleMask.contains(.fullScreen) else { return }
        DesktopWindowSizing.applyWindowedRemoteDesktopChrome(to: window, keepToolbarVisible: true)
    }

    private func applyResolvedSize(
        to window: NSWindow,
        hostKey: String,
        videoWidth: Int,
        videoHeight: Int,
        animate: Bool,
        force: Bool
    ) {
        guard !isTransitioningFullScreen, !window.styleMask.contains(.fullScreen) else { return }
        let saved = Self.sizeStore.savedSize(forHost: hostKey)
        let signature = "\(hostKey):\(videoWidth)x\(videoHeight):\(saved != nil ? "saved" : "auto")"
        if !force && lastAppliedSignature == signature {
            return
        }
        lastAppliedSignature = signature

        let availableVisibleFrames = NSScreen.screens.map(\.visibleFrame)
        let fallbackVisible = window.screen?.visibleFrame
            ?? NSScreen.main?.visibleFrame
            ?? availableVisibleFrames.first
            ?? NSRect(x: 0, y: 0, width: 1440, height: 900)
        let savedOrigin = Self.sizeStore.savedOrigin(forHost: hostKey)
        let screenVisible: CGRect
        if let savedOrigin, !hasUserMovedInSession || force {
            let probeSize = saved ?? DesktopWindowSizing.fallbackSize
            screenVisible = DesktopWindowSizing.targetVisibleFrame(
                for: CGRect(origin: savedOrigin, size: probeSize),
                availableVisibleFrames: availableVisibleFrames,
                fallbackVisibleFrame: fallbackVisible
            )
        } else {
            screenVisible = fallbackVisible
        }
        let titlebarHeight = max(0, window.frame.height - window.contentLayoutRect.height)
        let contentVisible = CGRect(
            x: screenVisible.minX,
            y: screenVisible.minY,
            width: screenVisible.width,
            height: max(240, screenVisible.height - titlebarHeight)
        )

        let minSize = DesktopWindowSizing.aspectClampedMinSize(
            videoWidth: videoWidth,
            videoHeight: videoHeight,
            visibleFrame: contentVisible
        )
        window.contentMinSize = NSSize(width: minSize.width, height: minSize.height)

        // Allow free manual resizing when user already customized the window; keep 1:1 aspect ratio lock otherwise.
        DesktopWindowSizing.applyContentAspectRatio(
            videoWidth: videoWidth,
            videoHeight: videoHeight,
            unlocked: saved != nil || hasUserResizedInSession,
            to: window
        )

        // Never override an active session's manual resize on late video resolution updates.
        if hasUserResizedInSession && !force {
            return
        }

        let targetContentSize = DesktopWindowSizing.resolveWindowSize(
            savedSize: saved,
            videoWidth: videoWidth,
            videoHeight: videoHeight,
            visibleFrame: contentVisible
        )
        let targetFrameSize = DesktopWindowSizing.frameSize(forContentSize: targetContentSize, titlebarHeight: titlebarHeight)
        let currentFrame = window.frame
        let newFrame: CGRect
        if let savedOrigin, !hasUserMovedInSession || force {
            newFrame = DesktopWindowSizing.clampedFrame(
                origin: savedOrigin,
                size: targetFrameSize,
                availableVisibleFrames: availableVisibleFrames,
                fallbackVisibleFrame: screenVisible
            )
        } else {
            newFrame = DesktopWindowSizing.centeredFrame(
                size: targetFrameSize,
                around: CGPoint(x: currentFrame.midX, y: currentFrame.midY),
                visibleFrame: screenVisible
            )
        }
        let frameChanged = abs(newFrame.origin.x - currentFrame.origin.x) > 1.0
            || abs(newFrame.origin.y - currentFrame.origin.y) > 1.0
            || abs(newFrame.width - currentFrame.width) > 1.0
            || abs(newFrame.height - currentFrame.height) > 1.0
        if frameChanged {
            isApplyingProgrammaticResize = true
            window.setFrame(newFrame, display: true, animate: animate)
            DispatchQueue.main.async { [weak self] in
                self?.isApplyingProgrammaticResize = false
            }
        }
    }

    func detachWindowIfNeeded() {
        guard !didDetach else { return }
        didDetach = true
        isTransitioningFullScreen = false
        isApplyingProgrammaticResize = false
        removeObservers()
        if let managedWindow {
            DesktopWindowSizing.unregisterRemoteDesktopWindow(managedWindow)
        }
        managedWindow = nil
        lastAppliedSignature = nil
    }
}

private struct PebbleMacDesktopWindowLauncherModifier: ViewModifier {
    @Environment(\.openWindow) private var openWindow
    @Binding var requestHostKey: String?

    func body(content: Content) -> some View {
        content
            .onChange(of: requestHostKey) { _, next in
                guard let next else { return }
                requestHostKey = nil
                openWindow(id: "remote-desktop", value: DesktopWindowSizing.normalizeHostKey(next))
            }
    }
}

private struct PebbleMacDesktopWindowFitBridge: NSViewRepresentable {
    let hostKey: String
    let videoWidth: Int
    let videoHeight: Int
    let onFullScreenChanged: ((Bool) -> Void)?

    func makeNSView(context: Context) -> PebbleMacDesktopWindowFitView {
        let view = PebbleMacDesktopWindowFitView()
        view.onFullScreenChanged = onFullScreenChanged
        view.update(hostKey: hostKey, videoWidth: videoWidth, videoHeight: videoHeight)
        return view
    }

    func updateNSView(_ nsView: PebbleMacDesktopWindowFitView, context: Context) {
        nsView.onFullScreenChanged = onFullScreenChanged
        nsView.update(hostKey: hostKey, videoWidth: videoWidth, videoHeight: videoHeight)
    }

    static func dismantleNSView(_ nsView: PebbleMacDesktopWindowFitView, coordinator: ()) {
        nsView.detachWindowIfNeeded()
    }
}
#endif

// MARK: - Cross-Platform Client Distribution & Update Helpers

let platformAppStoreURL = ClientUpdatePolicy.appStoreURL
let platformITunesLookupURL = ClientUpdatePolicy.iTunesLookupURL
let platformTestFlightURL = ClientUpdatePolicy.testFlightURL
let platformReleasesURL = ClientUpdatePolicy.releasesURL
let platformAppCastURL = URL(string: "https://github.com/jarvisluk/pebble-remote-desktop/releases/latest/download/appcast.xml")!
let platformUpdateManifestURL = URL(string: "https://raw.githubusercontent.com/jarvisluk/pebble-remote-desktop/update-manifest/update.json")!
let platformGitHubLatestReleaseURL = URL(string: "https://api.github.com/repos/jarvisluk/pebble-remote-desktop/releases/latest")!

#if os(iOS)
private final class PlatformIOSDistributionCache: @unchecked Sendable {
    static let shared = PlatformIOSDistributionCache()
    private let lock = NSLock()
    private var resolved: PlatformClientDistribution?
    private var inFlightTask: Task<PlatformClientDistribution, Never>?

    private static func currentSignals(
        appTransactionEnvironment: PlatformAppTransactionEnvironment? = nil,
        appTransactionFailed: Bool = false
    ) -> IOSDistributionSignals {
        let isDebug: Bool = {
            #if DEBUG
            return true
            #else
            return false
            #endif
        }()
        let isSimulator: Bool = {
            #if targetEnvironment(simulator)
            return true
            #else
            return false
            #endif
        }()
        let hasProvision = Bundle.main.path(forResource: "embedded", ofType: "mobileprovision") != nil
        let receiptURL = Bundle.main.appStoreReceiptURL
        let receiptName = receiptURL?.lastPathComponent
        let receiptExists = receiptURL.map { FileManager.default.fileExists(atPath: $0.path) } ?? false
        return IOSDistributionSignals(
            isDebugBuild: isDebug,
            isSimulator: isSimulator,
            hasEmbeddedMobileProvision: hasProvision,
            receiptLastPathComponent: receiptName,
            receiptFileExists: receiptExists,
            appTransactionEnvironment: appTransactionEnvironment,
            appTransactionFailed: appTransactionFailed
        )
    }

    func currentSync() -> PlatformClientDistribution {
        if let cached = lock.withLock({ resolved }) {
            return cached
        }
        return ClientUpdatePolicy.resolveIOSDistribution(signals: Self.currentSignals())
    }

    private func cachedOrInFlightTask() -> (cached: PlatformClientDistribution?, task: Task<PlatformClientDistribution, Never>?) {
        lock.withLock {
            if let cached = resolved {
                return (cached, nil)
            }
            if let existing = inFlightTask {
                return (nil, existing)
            }
            let task = Task<PlatformClientDistribution, Never> {
                let baseSignals = Self.currentSignals()
                if baseSignals.isDebugBuild || baseSignals.isSimulator || baseSignals.hasEmbeddedMobileProvision {
                    return ClientUpdatePolicy.resolveIOSDistribution(signals: baseSignals)
                }
                var txEnv: PlatformAppTransactionEnvironment? = nil
                var txFailed = false
                do {
                    let verification = try await AppTransaction.shared
                    let tx: AppTransaction
                    switch verification {
                    case .verified(let signed):
                        tx = signed
                    case .unverified(let signed, _):
                        tx = signed
                    }
                    if tx.environment == .production {
                        txEnv = .production
                    } else if tx.environment == .sandbox {
                        txEnv = .sandbox
                    } else if tx.environment == .xcode {
                        txEnv = .xcode
                    } else {
                        txEnv = .unknown
                    }
                } catch {
                    txFailed = true
                }
                let finalSignals = Self.currentSignals(
                    appTransactionEnvironment: txEnv,
                    appTransactionFailed: txFailed
                )
                return ClientUpdatePolicy.resolveIOSDistribution(signals: finalSignals)
            }
            inFlightTask = task
            return (nil, task)
        }
    }

    private func storeResolved(_ value: PlatformClientDistribution) {
        lock.withLock {
            resolved = value
            inFlightTask = nil
        }
    }

    func resolveAsync() async -> PlatformClientDistribution {
        let state = cachedOrInFlightTask()
        if let cached = state.cached {
            return cached
        }
        guard let task = state.task else {
            return currentSync()
        }
        let value = await task.value
        storeResolved(value)
        return value
    }
}
#endif

var platformClientDistribution: PlatformClientDistribution {
    #if os(iOS)
    return PlatformIOSDistributionCache.shared.currentSync()
    #else
    return .macOSDirect
    #endif
}

func platformResolveClientDistribution() async -> PlatformClientDistribution {
    #if os(iOS)
    return await PlatformIOSDistributionCache.shared.resolveAsync()
    #else
    return .macOSDirect
    #endif
}

func platformClientUpdateAction(
    for distribution: PlatformClientDistribution = platformClientDistribution,
    infoHTMLURL: String? = nil
) -> ClientUpdateAction? {
    ClientUpdatePolicy.updateAction(for: distribution, infoHTMLURL: infoHTMLURL)
}

var platformClientUpdateURL: URL {
    platformClientUpdateAction()?.url ?? platformReleasesURL
}

var platformClientUpdateButtonKey: String {
    platformClientUpdateAction()?.buttonTitleKey ?? "clientUpdateDownloadBtn"
}

var platformClientDistributionLabelKey: String {
    ClientUpdatePolicy.distributionLabelKey(for: platformClientDistribution)
}

/// Strictly false on iOS/iPadOS per App Store Review Guideline 2.5.2 (no in-app executable download).
var platformSupportsInAppClientBinaryUpdate: Bool {
    #if os(macOS)
    return true
    #else
    return false
    #endif
}

/// Canonical alias matching cross-platform update capability naming (strictly false on iOS/iPadOS).
var platformSupportsInAppSelfUpdate: Bool {
    platformSupportsInAppClientBinaryUpdate
}

var platformClientShortVersion: String {
    let raw = (Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String)?
        .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
    return raw.isEmpty ? "0.1.0" : raw
}

func isAllowedPlatformExternalURL(_ url: URL) -> Bool {
    ClientUpdatePolicy.isAllowedExternalURL(url)
}

@MainActor
func openPlatformExternalURL(_ url: URL) {
    guard isAllowedPlatformExternalURL(url) else { return }
    #if canImport(UIKit)
    UIApplication.shared.open(url)
    #elseif canImport(AppKit)
    NSWorkspace.shared.open(url)
    #endif
}

func isSemVerNewer(_ candidate: String, than current: String) -> Bool {
    ClientUpdatePolicy.isSemVerNewer(candidate, than: current)
}

func isClientBelowMinimumVersion(current: String, minimum: String) -> Bool {
    ClientUpdatePolicy.isClientBelowMinimumVersion(current: current, minimum: minimum)
}

// MARK: - Cross-Platform Window Visibility & Background Memory Policy

struct PebbleVisibilitySnapshot: Equatable, Sendable {
    let isMainWindowOpen: Bool
    let isMainContentVisible: Bool
    let isAnimationsActive: Bool
    let isThumbnailsActive: Bool
}

enum PebbleVisibilityPolicy {
    static func resolve(
        isWindowlessSession: Bool,
        hasVisibleWindow: Bool,
        isMiniaturized: Bool,
        isOccluded: Bool,
        isAppHidden: Bool,
        isAppActive: Bool,
        isScreenLocked: Bool = false,
        isSystemOrScreenAsleep: Bool = false
    ) -> PebbleVisibilitySnapshot {
        let open = !isWindowlessSession && hasVisibleWindow
        let awakeAndUnlocked = !isScreenLocked && !isSystemOrScreenAsleep
        let visible = open && !isMiniaturized && !isOccluded && !isAppHidden && awakeAndUnlocked
        let animate = visible && isAppActive
        return PebbleVisibilitySnapshot(
            isMainWindowOpen: open,
            isMainContentVisible: visible,
            isAnimationsActive: animate,
            isThumbnailsActive: animate
        )
    }
}

private struct PebbleAnimationsActiveKey: EnvironmentKey {
    static let defaultValue: Bool = true
}

private struct PebbleMainContentVisibleKey: EnvironmentKey {
    static let defaultValue: Bool = true
}

private struct PebbleThumbnailsActiveKey: EnvironmentKey {
    static let defaultValue: Bool = true
}

extension EnvironmentValues {
    /// False when the app/window is inactive, occluded, minimized, or closed to the menu bar
    /// so `TimelineView` animations drop to 0 FPS and release GPU/CoreAnimation surfaces.
    var pebbleAnimationsActive: Bool {
        get { self[PebbleAnimationsActiveKey.self] }
        set { self[PebbleAnimationsActiveKey.self] = newValue }
    }

    /// False when the main window is hidden, closed, minimized, or fully occluded so background
    /// thumbnail/peer polling and decoded bitmap caches pause and release memory.
    var pebbleMainContentVisible: Bool {
        get { self[PebbleMainContentVisibleKey.self] }
        set { self[PebbleMainContentVisibleKey.self] = newValue }
    }

    /// True only when the main window is visible, focused, unlocked, and awake so thumbnail
    /// polling stops immediately on window blur, hide, minimize, occlusion, lock, or display sleep.
    var pebbleThumbnailsActive: Bool {
        get { self[PebbleThumbnailsActiveKey.self] }
        set { self[PebbleThumbnailsActiveKey.self] = newValue }
    }
}
