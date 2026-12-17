import AVFoundation
import Combine
import CoreGraphics
import PebbleDesktopKit
import SwiftUI

#if canImport(AppKit)
import AppKit
#elseif canImport(UIKit)
import UIKit
#endif

// MARK: - Decoupled Hardware Desktop Canvas (Zero Telemetry Re-Render Overhead)

/// Hosts `SmoothDesktopSession.displayLayer` without `@ObservedObject var session`,
/// guaranteeing that 60fps video frames and 1 Hz HUD telemetry updates NEVER trigger
/// SwiftUI body invalidations or `updateNSView` / `updateUIView` churn.
struct SmoothHardwareDesktopView: View {
    let session: SmoothDesktopSession
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    @State private var stillImage: PebblePlatformImage?
    @State private var previewImage: PebblePlatformImage?
    @State private var hasLiveVideoFrame: Bool
    @State private var remoteAspect: CGFloat
    @State private var remoteCursorShape: DesktopCursorShape
    @State private var viewOnly: Bool
    #if canImport(UIKit)
    @State private var viewport: DesktopViewportState
    @State private var pointerMode: DesktopPointerMode
    @State private var virtualCursor: DesktopVirtualCursorState
    @State private var tapRipples: [DesktopTapRipple]
    #endif

    init(session: SmoothDesktopSession) {
        self.session = session
        self._stillImage = State(initialValue: session.stillImage)
        self._previewImage = State(initialValue: session.previewImage)
        self._hasLiveVideoFrame = State(initialValue: session.hasLiveVideoFrame)
        self._remoteAspect = State(initialValue: session.remoteAspect)
        self._remoteCursorShape = State(initialValue: session.remoteCursorShape)
        self._viewOnly = State(initialValue: session.viewOnly)
        #if canImport(UIKit)
        self._viewport = State(initialValue: session.viewport)
        self._pointerMode = State(initialValue: session.pointerMode)
        self._virtualCursor = State(initialValue: session.virtualCursor)
        self._tapRipples = State(initialValue: session.tapRipples)
        #endif
    }

    var body: some View {
        ZStack {
            Color.black

            // Instant progressive first-paint cached preview (blurred until first live frame lands)
            if let preview = previewImage, !hasLiveVideoFrame {
                platformImageView(preview)
                    .aspectRatio(contentMode: .fit)
                    .blur(radius: reduceMotion ? 0 : 8)
                    .opacity(0.88)
                    .transition(.opacity)
                    .allowsHitTesting(false)
            }

            // Live hardware-decoded AVSampleBufferDisplayLayer + native input canvas
            #if canImport(AppKit)
            SmoothMacDesktopRepresentable(
                displayLayer: session.displayLayer,
                session: session,
                stillImage: stillImage,
                remoteAspect: remoteAspect,
                remoteCursorShape: remoteCursorShape,
                viewOnly: viewOnly
            )
            .opacity(hasLiveVideoFrame || stillImage != nil ? 1 : 0)
            .animation(reduceMotion ? nil : .easeOut(duration: 0.16), value: hasLiveVideoFrame)
            #elseif canImport(UIKit)
            SmoothIOSDesktopRepresentable(
                displayLayer: session.displayLayer,
                session: session,
                stillImage: stillImage,
                remoteAspect: remoteAspect,
                viewport: viewport,
                pointerMode: pointerMode,
                viewOnly: viewOnly
            )
            .opacity(hasLiveVideoFrame || stillImage != nil ? 1 : 0)
            .animation(reduceMotion ? nil : .easeOut(duration: 0.16), value: hasLiveVideoFrame)

            // Virtual cursor + tap ripples overlay on touch devices
            touchOverlayView
            #endif
        }
        .onReceive(session.$stillImage) { img in
            if stillImage !== img { stillImage = img }
        }
        .onReceive(session.$previewImage) { img in
            if previewImage !== img { previewImage = img }
        }
        .onReceive(session.$hasLiveVideoFrame.removeDuplicates()) { ready in
            hasLiveVideoFrame = ready
        }
        .onReceive(
            Publishers.CombineLatest(session.$videoWidth, session.$videoHeight)
                .map { w, h -> CGFloat in
                    (w > 0 && h > 0) ? (CGFloat(w) / CGFloat(h)) : (16.0 / 9.0)
                }
                .removeDuplicates()
        ) { aspect in
            if abs(remoteAspect - aspect) > 0.001 {
                remoteAspect = aspect
            }
        }
        .onReceive(session.$remoteCursorShape.removeDuplicates()) { shape in
            remoteCursorShape = shape
        }
        .onReceive(session.$viewOnly.removeDuplicates()) { vo in
            viewOnly = vo
        }
        #if canImport(UIKit)
        .onReceive(session.$viewport.removeDuplicates()) { vp in
            viewport = vp
        }
        .onReceive(session.$pointerMode.removeDuplicates()) { mode in
            pointerMode = mode
        }
        .onReceive(session.$virtualCursor.removeDuplicates()) { cur in
            virtualCursor = cur
        }
        .onReceive(session.$tapRipples) { ripples in
            tapRipples = ripples
        }
        #endif
    }

    #if canImport(UIKit)
    private var touchOverlayView: some View {
        GeometryReader { geo in
            let rect = Self.fittedVideoRect(in: geo.size, aspect: remoteAspect)
            let cursorX = rect.minX + virtualCursor.normalizedPosition.x * rect.width
            let cursorY = rect.minY + virtualCursor.normalizedPosition.y * rect.height
            ZStack {
                ForEach(tapRipples) { ripple in
                    let rx = rect.minX + ripple.point.x * rect.width
                    let ry = rect.minY + ripple.point.y * rect.height
                    Circle()
                        .stroke(ripple.isRightClick ? Color.orange : Color(hex: "#7CB0E4"), lineWidth: 2)
                        .frame(width: 28, height: 28)
                        .position(x: rx, y: ry)
                        .transition(.scale.combined(with: .opacity))
                }

                if pointerMode == .trackpad && virtualCursor.isVisible && hasLiveVideoFrame {
                    Image(systemName: "cursorarrow")
                        .font(.title3.weight(.semibold))
                        .foregroundStyle(.white)
                        .shadow(color: .black.opacity(0.85), radius: 2, x: 0, y: 1)
                        .position(x: cursorX, y: cursorY)
                }
            }
            .allowsHitTesting(false)
        }
    }
    #endif

    @ViewBuilder
    private func platformImageView(_ img: PebblePlatformImage) -> some View {
        #if canImport(AppKit)
        Image(nsImage: img)
            .resizable()
        #elseif canImport(UIKit)
        Image(uiImage: img)
            .resizable()
        #endif
    }

    static func fittedVideoRect(in containerSize: CGSize, aspect: CGFloat) -> CGRect {
        guard containerSize.width > 0, containerSize.height > 0, aspect > 0 else {
            return CGRect(origin: .zero, size: containerSize)
        }
        let containerAspect = containerSize.width / containerSize.height
        if containerAspect > aspect {
            let height = containerSize.height
            let width = height * aspect
            return CGRect(x: (containerSize.width - width) / 2.0, y: 0, width: width, height: height)
        } else {
            let width = containerSize.width
            let height = width / aspect
            return CGRect(x: 0, y: (containerSize.height - height) / 2.0, width: width, height: height)
        }
    }
}

// MARK: - macOS Native Canvas (Zero-Churn NSView + Shortcuts + IME + Cursor Restore)

#if canImport(AppKit)
private struct SmoothMacDesktopRepresentable: NSViewRepresentable {
    let displayLayer: AVSampleBufferDisplayLayer
    let session: SmoothDesktopSession
    let stillImage: NSImage?
    let remoteAspect: CGFloat
    let remoteCursorShape: DesktopCursorShape
    let viewOnly: Bool

    func makeNSView(context: Context) -> SmoothSampleBufferCanvasNSView {
        let view = SmoothSampleBufferCanvasNSView(displayLayer: displayLayer, session: session)
        view.remoteAspect = remoteAspect
        view.viewOnly = viewOnly
        view.updateStillImage(stillImage)
        view.updateRemoteCursor(remoteCursorShape)
        return view
    }

    func updateNSView(_ nsView: SmoothSampleBufferCanvasNSView, context: Context) {
        if abs(nsView.remoteAspect - remoteAspect) > 0.001 {
            nsView.remoteAspect = remoteAspect
        }
        if nsView.viewOnly != viewOnly {
            nsView.viewOnly = viewOnly
        }
        nsView.updateStillImage(stillImage)
        nsView.updateRemoteCursor(remoteCursorShape)
    }
}

final class SmoothSampleBufferCanvasNSView: NSView, NSTextInputClient {
    private let displayLayer: AVSampleBufferDisplayLayer
    private weak var session: SmoothDesktopSession?
    private let stillImageView = NSImageView()
    private var trackingAreaRef: NSTrackingArea?
    private var isPointerInside: Bool = false
    private var currentCursorShape: DesktopCursorShape = .arrow
    private var activeModifierFlags: NSEvent.ModifierFlags = []
    private var markedTextStorage = NSAttributedString()
    private var scrollAccumX: CGFloat = 0
    private var scrollAccumY: CGFloat = 0
    private var windowResignObserver: NSObjectProtocol?
    private var cachedVideoRect: CGRect = .zero
    private var cachedVideoRectSize: CGSize = .zero
    private var cachedVideoRectAspect: CGFloat = 0

    private static let modifierPairs: [(NSEvent.ModifierFlags, String)] = [
        (.command, "cmd"),
        (.control, "ctrl"),
        (.option, "alt"),
        (.shift, "shift"),
    ]

    var remoteAspect: CGFloat = 16.0 / 9.0 {
        didSet {
            if abs(oldValue - remoteAspect) > 0.0001 {
                cachedVideoRectAspect = 0
            }
        }
    }
    var viewOnly: Bool = false

    override var acceptsFirstResponder: Bool { true }
    override var isFlipped: Bool { true }

    init(displayLayer: AVSampleBufferDisplayLayer, session: SmoothDesktopSession) {
        self.displayLayer = displayLayer
        self.session = session
        super.init(frame: .zero)

        wantsLayer = true
        let rootLayer = CALayer()
        rootLayer.backgroundColor = NSColor.black.cgColor
        layer = rootLayer

        displayLayer.videoGravity = .resizeAspect
        displayLayer.frame = bounds
        rootLayer.addSublayer(displayLayer)

        stillImageView.imageScaling = .scaleProportionallyUpOrDown
        stillImageView.imageAlignment = .alignCenter
        stillImageView.isHidden = true
        stillImageView.frame = bounds
        stillImageView.autoresizingMask = [.width, .height]
        addSubview(stillImageView)

        windowResignObserver = NotificationCenter.default.addObserver(
            forName: NSWindow.didResignKeyNotification,
            object: nil,
            queue: .main
        ) { [weak self] notif in
            guard let self, let win = self.window, notif.object as? NSWindow === win else { return }
            self.releaseHeldModifiers()
        }
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    deinit {
        if let obs = windowResignObserver {
            NotificationCenter.default.removeObserver(obs)
        }
        if isPointerInside {
            NSCursor.arrow.set()
        }
    }

    override func layout() {
        super.layout()
        cachedVideoRectSize = .zero
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        displayLayer.frame = bounds
        stillImageView.frame = bounds
        CATransaction.commit()
    }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let existing = trackingAreaRef {
            removeTrackingArea(existing)
        }
        let area = NSTrackingArea(
            rect: bounds,
            options: [.activeInKeyWindow, .mouseMoved, .mouseEnteredAndExited, .inVisibleRect],
            owner: self,
            userInfo: nil
        )
        addTrackingArea(area)
        trackingAreaRef = area
    }

    func updateStillImage(_ image: NSImage?) {
        // Identity guard: never mutate NSImageView on unrelated SwiftUI updates!
        guard stillImageView.image !== image else { return }
        stillImageView.image = image
        stillImageView.isHidden = (image == nil)
    }

    func updateRemoteCursor(_ shape: DesktopCursorShape) {
        guard currentCursorShape != shape else { return }
        currentCursorShape = shape
        if isPointerInside {
            Self.nsCursor(for: shape).set()
        }
    }

    // MARK: - Pointer & Scroll Events

    private func normalizedPoint(for event: NSEvent) -> (Double, Double)? {
        let pt = convert(event.locationInWindow, from: nil)
        let size = bounds.size
        let videoRect: CGRect
        if cachedVideoRectSize == size && cachedVideoRectAspect == remoteAspect {
            videoRect = cachedVideoRect
        } else {
            videoRect = SmoothHardwareDesktopView.fittedVideoRect(in: size, aspect: remoteAspect)
            cachedVideoRect = videoRect
            cachedVideoRectSize = size
            cachedVideoRectAspect = remoteAspect
        }
        guard videoRect.width > 1, videoRect.height > 1 else { return nil }
        let nx = min(max((pt.x - videoRect.minX) / videoRect.width, 0.0), 1.0)
        let ny = min(max((pt.y - videoRect.minY) / videoRect.height, 0.0), 1.0)
        return (Double(nx), Double(ny))
    }

    override func mouseEntered(with event: NSEvent) {
        isPointerInside = true
        Self.nsCursor(for: currentCursorShape).set()
    }

    override func mouseExited(with event: NSEvent) {
        isPointerInside = false
        NSCursor.arrow.set()
    }

    override func mouseMoved(with event: NSEvent) {
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event) else { return }
        session?.sendMouseMove(x: nx, y: ny)
    }

    override func mouseDown(with event: NSEvent) {
        window?.makeFirstResponder(self)
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event) else { return }
        session?.sendMouseDown(x: nx, y: ny, button: "left")
    }

    override func mouseUp(with event: NSEvent) {
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event) else { return }
        session?.sendMouseUp(x: nx, y: ny, button: "left")
    }

    override func mouseDragged(with event: NSEvent) {
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event) else { return }
        session?.sendMouseMove(x: nx, y: ny)
    }

    override func rightMouseDown(with event: NSEvent) {
        window?.makeFirstResponder(self)
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event) else { return }
        session?.sendMouseDown(x: nx, y: ny, button: "right")
    }

    override func rightMouseUp(with event: NSEvent) {
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event) else { return }
        session?.sendMouseUp(x: nx, y: ny, button: "right")
    }

    override func rightMouseDragged(with event: NSEvent) {
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event) else { return }
        session?.sendMouseMove(x: nx, y: ny)
    }

    override func otherMouseDown(with event: NSEvent) {
        window?.makeFirstResponder(self)
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event) else { return }
        session?.sendMouseDown(x: nx, y: ny, button: "middle")
    }

    override func otherMouseUp(with event: NSEvent) {
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event) else { return }
        session?.sendMouseUp(x: nx, y: ny, button: "middle")
    }

    override func scrollWheel(with event: NSEvent) {
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event) else { return }
        let scale: CGFloat = event.hasPreciseScrollingDeltas ? 1.0 : 12.0
        scrollAccumX += event.scrollingDeltaX * scale
        scrollAccumY += event.scrollingDeltaY * scale
        let dx = Int(scrollAccumX.rounded(.towardZero))
        let dy = Int(scrollAccumY.rounded(.towardZero))
        if dx != 0 || dy != 0 {
            scrollAccumX -= CGFloat(dx)
            scrollAccumY -= CGFloat(dy)
            session?.sendScroll(x: nx, y: ny, dx: dx, dy: dy)
        }
    }

    // MARK: - Keyboard, Shortcuts & IME

    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        guard !viewOnly, window?.firstResponder === self else {
            return super.performKeyEquivalent(with: event)
        }
        let mods = Self.modifierNames(from: event.modifierFlags)
        // Allow local macOS Cmd+Q / Cmd+H / Cmd+M to control the viewer app if desired;
        // forward standard editing/navigation shortcuts (Cmd+C/V/X/A/Z/W/T/R/L/F/S, Ctrl+*, etc.)
        if let key = Self.mappedKeyName(from: event) {
            if mods.contains("cmd") && (key == "q" || key == "h") {
                return super.performKeyEquivalent(with: event)
            }
            session?.sendKey(key: key, modifiers: mods)
            return true
        }
        return super.performKeyEquivalent(with: event)
    }

    override func keyDown(with event: NSEvent) {
        guard !viewOnly else { return }
        let mods = Self.modifierNames(from: event.modifierFlags)
        let hasShortcutMod = mods.contains("cmd") || mods.contains("ctrl") || mods.contains("alt")

        if !hasShortcutMod && !Self.isSpecialKeyCode(event.keyCode) {
            interpretKeyEvents([event])
            return
        }

        if let key = Self.mappedKeyName(from: event) {
            session?.sendKeyDown(key: key, modifiers: mods)
        }
    }

    override func keyUp(with event: NSEvent) {
        guard !viewOnly else { return }
        let mods = Self.modifierNames(from: event.modifierFlags)
        if let key = Self.mappedKeyName(from: event) {
            session?.sendKeyUp(key: key, modifiers: mods)
        }
    }

    override func flagsChanged(with event: NSEvent) {
        guard !viewOnly else { return }
        let nextFlags = event.modifierFlags.intersection([.command, .control, .option, .shift])
        let changed = nextFlags.symmetricDifference(activeModifierFlags)
        activeModifierFlags = nextFlags

        for (flag, name) in Self.modifierPairs where changed.contains(flag) {
            if nextFlags.contains(flag) {
                session?.sendKeyDown(key: name, modifiers: [])
            } else {
                session?.sendKeyUp(key: name, modifiers: [])
            }
        }
    }

    private func releaseHeldModifiers() {
        guard !activeModifierFlags.isEmpty else { return }
        for (flag, name) in Self.modifierPairs where activeModifierFlags.contains(flag) {
            session?.sendKeyUp(key: name, modifiers: [])
        }
        activeModifierFlags = []
    }

    // MARK: - NSTextInputClient (IME & Composed Text)

    func insertText(_ string: Any, replacementRange: NSRange) {
        markedTextStorage = NSAttributedString()
        guard !viewOnly else { return }
        let text: String
        if let s = string as? String {
            text = s
        } else if let attr = string as? NSAttributedString {
            text = attr.string
        } else {
            return
        }
        guard !text.isEmpty else { return }
        if text == "\r" || text == "\n" {
            session?.sendKey(key: "Return", modifiers: [])
        } else if text == "\t" {
            session?.sendKey(key: "Tab", modifiers: [])
        } else {
            session?.sendTypeText(text)
        }
    }

    func setMarkedText(_ string: Any, selectedRange: NSRange, replacementRange: NSRange) {
        if let s = string as? String {
            markedTextStorage = NSAttributedString(string: s)
        } else if let attr = string as? NSAttributedString {
            markedTextStorage = attr
        }
    }

    func unmarkText() {
        markedTextStorage = NSAttributedString()
    }

    func selectedRange() -> NSRange { NSRange(location: 0, length: 0) }
    func markedRange() -> NSRange {
        markedTextStorage.length > 0
            ? NSRange(location: 0, length: markedTextStorage.length)
            : NSRange(location: NSNotFound, length: 0)
    }
    func hasMarkedText() -> Bool { markedTextStorage.length > 0 }
    func attributedSubstring(forProposedRange range: NSRange, actualRange: NSRangePointer?) -> NSAttributedString? { nil }
    func validAttributesForMarkedText() -> [NSAttributedString.Key] { [] }
    func firstRect(forCharacterRange range: NSRange, actualRange: NSRangePointer?) -> NSRect {
        window?.convertToScreen(convert(bounds, to: nil)) ?? .zero
    }
    func characterIndex(for point: NSPoint) -> Int { 0 }

    override func doCommand(by selector: Selector) {
        guard !viewOnly else { return }
        switch selector {
        case #selector(insertNewline(_:)):
            session?.sendKey(key: "Return", modifiers: [])
        case #selector(deleteBackward(_:)):
            session?.sendKey(key: "BackSpace", modifiers: [])
        case #selector(deleteForward(_:)):
            session?.sendKey(key: "Delete", modifiers: [])
        case #selector(insertTab(_:)):
            session?.sendKey(key: "Tab", modifiers: [])
        case #selector(insertBacktab(_:)):
            session?.sendKey(key: "Tab", modifiers: ["shift"])
        case #selector(cancelOperation(_:)):
            session?.sendKey(key: "Escape", modifiers: [])
        case #selector(moveLeft(_:)):
            session?.sendKey(key: "Left", modifiers: [])
        case #selector(moveRight(_:)):
            session?.sendKey(key: "Right", modifiers: [])
        case #selector(moveUp(_:)):
            session?.sendKey(key: "Up", modifiers: [])
        case #selector(moveDown(_:)):
            session?.sendKey(key: "Down", modifiers: [])
        default:
            break
        }
    }

    private static func modifierNames(from flags: NSEvent.ModifierFlags) -> [String] {
        var result: [String] = []
        if flags.contains(.command) { result.append("cmd") }
        if flags.contains(.control) { result.append("ctrl") }
        if flags.contains(.option) { result.append("alt") }
        if flags.contains(.shift) { result.append("shift") }
        return result
    }

    private static func isSpecialKeyCode(_ code: UInt16) -> Bool {
        switch code {
        case 36, 48, 51, 53, 76, 115, 116, 117, 119, 121, 122, 120, 99, 118, 96, 97, 98, 100, 101, 109, 103, 111, 123, 124, 125, 126:
            return true
        default:
            return false
        }
    }

    private static func mappedKeyName(from event: NSEvent) -> String? {
        switch event.keyCode {
        case 36, 76: return "Return"
        case 48: return "Tab"
        case 49: return "space"
        case 51: return "BackSpace"
        case 53: return "Escape"
        case 115: return "Home"
        case 116: return "Page_Up"
        case 117: return "Delete"
        case 119: return "End"
        case 121: return "Page_Down"
        case 123: return "Left"
        case 124: return "Right"
        case 125: return "Down"
        case 126: return "Up"
        case 122: return "F1"
        case 120: return "F2"
        case 99: return "F3"
        case 118: return "F4"
        case 96: return "F5"
        case 97: return "F6"
        case 98: return "F7"
        case 100: return "F8"
        case 101: return "F9"
        case 109: return "F10"
        case 103: return "F11"
        case 111: return "F12"
        default:
            if let chars = event.charactersIgnoringModifiers, !chars.isEmpty {
                return chars
            }
            return nil
        }
    }

    private static func nsCursor(for shape: DesktopCursorShape) -> NSCursor {
        switch shape {
        case .iBeam: return .iBeam
        case .pointingHand: return .pointingHand
        case .crosshair: return .crosshair
        case .openHand: return .openHand
        case .closedHand: return .closedHand
        case .resizeLeftRight: return .resizeLeftRight
        case .resizeUpDown: return .resizeUpDown
        case .notAllowed: return .operationNotAllowed
        default: return .arrow
        }
    }
}
#endif

// MARK: - iOS / iPadOS Touch Hardware Canvas

#if canImport(UIKit)
private struct SmoothIOSDesktopRepresentable: UIViewRepresentable {
    let displayLayer: AVSampleBufferDisplayLayer
    let session: SmoothDesktopSession
    let stillImage: UIImage?
    let remoteAspect: CGFloat
    let viewport: DesktopViewportState
    let pointerMode: DesktopPointerMode
    let viewOnly: Bool

    func makeUIView(context: Context) -> SmoothSampleBufferCanvasUIView {
        let view = SmoothSampleBufferCanvasUIView(displayLayer: displayLayer, session: session)
        view.remoteAspect = remoteAspect
        view.pointerMode = pointerMode
        view.viewOnly = viewOnly
        view.updateStillImage(stillImage)
        view.applyViewport(viewport)
        return view
    }

    func updateUIView(_ uiView: SmoothSampleBufferCanvasUIView, context: Context) {
        if abs(uiView.remoteAspect - remoteAspect) > 0.001 {
            uiView.remoteAspect = remoteAspect
        }
        if uiView.pointerMode != pointerMode {
            uiView.pointerMode = pointerMode
        }
        if uiView.viewOnly != viewOnly {
            uiView.viewOnly = viewOnly
        }
        uiView.updateStillImage(stillImage)
        uiView.applyViewport(viewport)
    }
}

final class SmoothSampleBufferCanvasUIView: UIView, UIGestureRecognizerDelegate {
    private let displayLayer: AVSampleBufferDisplayLayer
    private weak var session: SmoothDesktopSession?
    private let containerView = UIView()
    private let stillImageView = UIImageView()

    var remoteAspect: CGFloat = 16.0 / 9.0
    var pointerMode: DesktopPointerMode = .directTouch
    var viewOnly: Bool = false

    private var currentViewport = DesktopViewportState()
    private var pinchBaseScale: CGFloat = 1.0
    private var lastPanPoint: CGPoint = .zero
    private var lastTwoFingerPoint: CGPoint = .zero

    init(displayLayer: AVSampleBufferDisplayLayer, session: SmoothDesktopSession) {
        self.displayLayer = displayLayer
        self.session = session
        super.init(frame: .zero)

        backgroundColor = .black
        clipsToBounds = true

        containerView.backgroundColor = .black
        containerView.frame = bounds
        containerView.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        addSubview(containerView)

        displayLayer.videoGravity = .resizeAspect
        displayLayer.frame = containerView.bounds
        containerView.layer.addSublayer(displayLayer)

        stillImageView.contentMode = .scaleAspectFit
        stillImageView.isHidden = true
        stillImageView.frame = containerView.bounds
        stillImageView.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        containerView.addSubview(stillImageView)

        installGestures()
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        displayLayer.frame = containerView.bounds
        CATransaction.commit()
    }

    func updateStillImage(_ image: UIImage?) {
        guard stillImageView.image !== image else { return }
        stillImageView.image = image
        stillImageView.isHidden = (image == nil)
    }

    func applyViewport(_ vp: DesktopViewportState) {
        guard vp != currentViewport else { return }
        currentViewport = vp
        containerView.transform = CGAffineTransform(translationX: vp.offset.width, y: vp.offset.height)
            .scaledBy(x: vp.scale, y: vp.scale)
    }

    private func installGestures() {
        let singleTap = UITapGestureRecognizer(target: self, action: #selector(handleSingleTap(_:)))
        let doubleTap = UITapGestureRecognizer(target: self, action: #selector(handleDoubleTap(_:)))
        doubleTap.numberOfTapsRequired = 2
        singleTap.require(toFail: doubleTap)

        let twoFingerTap = UITapGestureRecognizer(target: self, action: #selector(handleRightClickTap(_:)))
        twoFingerTap.numberOfTouchesRequired = 2

        let pan = UIPanGestureRecognizer(target: self, action: #selector(handlePan(_:)))
        pan.minimumNumberOfTouches = 1
        pan.maximumNumberOfTouches = 1

        let twoFingerPan = UIPanGestureRecognizer(target: self, action: #selector(handleTwoFingerPan(_:)))
        twoFingerPan.minimumNumberOfTouches = 2
        twoFingerPan.maximumNumberOfTouches = 2

        let pinch = UIPinchGestureRecognizer(target: self, action: #selector(handlePinch(_:)))
        pinch.delegate = self
        twoFingerPan.delegate = self

        addGestureRecognizer(singleTap)
        addGestureRecognizer(doubleTap)
        addGestureRecognizer(twoFingerTap)
        addGestureRecognizer(pan)
        addGestureRecognizer(twoFingerPan)
        addGestureRecognizer(pinch)
    }

    func gestureRecognizer(_ gestureRecognizer: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith otherGestureRecognizer: UIGestureRecognizer) -> Bool {
        true
    }

    private func normalizedPoint(in point: CGPoint) -> (Double, Double)? {
        let local = convert(point, to: containerView)
        let rect = SmoothHardwareDesktopView.fittedVideoRect(in: containerView.bounds.size, aspect: remoteAspect)
        guard rect.width > 1, rect.height > 1 else { return nil }
        let nx = min(max((local.x - rect.minX) / rect.width, 0.0), 1.0)
        let ny = min(max((local.y - rect.minY) / rect.height, 0.0), 1.0)
        return (Double(nx), Double(ny))
    }

    @objc private func handleSingleTap(_ gr: UITapGestureRecognizer) {
        guard !viewOnly, let session else { return }
        if pointerMode == .trackpad {
            let x = Double(session.virtualCursor.normalizedPosition.x)
            let y = Double(session.virtualCursor.normalizedPosition.y)
            session.sendClick(x: x, y: y, button: "left", double: false)
            session.triggerTapRipple(at: CGPoint(x: x, y: y), isRightClick: false)
        } else if let (nx, ny) = normalizedPoint(in: gr.location(in: self)) {
            session.sendClick(x: nx, y: ny, button: "left", double: false)
            session.triggerTapRipple(at: CGPoint(x: nx, y: ny), isRightClick: false)
        }
    }

    @objc private func handleDoubleTap(_ gr: UITapGestureRecognizer) {
        guard !viewOnly, let session else { return }
        if pointerMode == .trackpad {
            let x = Double(session.virtualCursor.normalizedPosition.x)
            let y = Double(session.virtualCursor.normalizedPosition.y)
            session.sendClick(x: x, y: y, button: "left", double: true)
            session.triggerTapRipple(at: CGPoint(x: x, y: y), isRightClick: false)
        } else if let (nx, ny) = normalizedPoint(in: gr.location(in: self)) {
            session.sendClick(x: nx, y: ny, button: "left", double: true)
            session.triggerTapRipple(at: CGPoint(x: nx, y: ny), isRightClick: false)
        }
    }

    @objc private func handleRightClickTap(_ gr: UITapGestureRecognizer) {
        guard !viewOnly, let session else { return }
        if pointerMode == .trackpad {
            let x = Double(session.virtualCursor.normalizedPosition.x)
            let y = Double(session.virtualCursor.normalizedPosition.y)
            session.sendClick(x: x, y: y, button: "right", double: false)
            session.triggerTapRipple(at: CGPoint(x: x, y: y), isRightClick: true)
        } else if let (nx, ny) = normalizedPoint(in: gr.location(in: self)) {
            session.sendClick(x: nx, y: ny, button: "right", double: false)
            session.triggerTapRipple(at: CGPoint(x: nx, y: ny), isRightClick: true)
        }
    }

    @objc private func handlePan(_ gr: UIPanGestureRecognizer) {
        guard !viewOnly, let session else { return }
        let pt = gr.location(in: self)
        if pointerMode == .trackpad {
            switch gr.state {
            case .began:
                lastPanPoint = pt
            case .changed:
                let dx = (pt.x - lastPanPoint.x) / max(bounds.width, 1) * 1.4
                let dy = (pt.y - lastPanPoint.y) / max(bounds.height, 1) * 1.4
                lastPanPoint = pt
                let nx = min(max(session.virtualCursor.normalizedPosition.x + dx, 0.0), 1.0)
                let ny = min(max(session.virtualCursor.normalizedPosition.y + dy, 0.0), 1.0)
                session.virtualCursor.normalizedPosition = CGPoint(x: nx, y: ny)
                session.sendMouseMove(x: Double(nx), y: Double(ny))
            default:
                break
            }
        } else if let (nx, ny) = normalizedPoint(in: pt) {
            switch gr.state {
            case .began:
                session.sendMouseDown(x: nx, y: ny, button: "left")
            case .changed:
                session.sendMouseMove(x: nx, y: ny)
            case .ended, .cancelled:
                session.sendMouseUp(x: nx, y: ny, button: "left")
            default:
                break
            }
        }
    }

    @objc private func handleTwoFingerPan(_ gr: UIPanGestureRecognizer) {
        guard !viewOnly, let session else { return }
        let pt = gr.location(in: self)
        switch gr.state {
        case .began:
            lastTwoFingerPoint = pt
        case .changed:
            let dx = Int((pt.x - lastTwoFingerPoint.x).rounded())
            let dy = Int((pt.y - lastTwoFingerPoint.y).rounded())
            lastTwoFingerPoint = pt
            if dx != 0 || dy != 0 {
                let x = pointerMode == .trackpad ? Double(session.virtualCursor.normalizedPosition.x) : (normalizedPoint(in: pt)?.0 ?? 0.5)
                let y = pointerMode == .trackpad ? Double(session.virtualCursor.normalizedPosition.y) : (normalizedPoint(in: pt)?.1 ?? 0.5)
                session.sendScroll(x: x, y: y, dx: dx, dy: dy)
            }
        default:
            break
        }
    }

    @objc private func handlePinch(_ gr: UIPinchGestureRecognizer) {
        guard let session else { return }
        switch gr.state {
        case .began:
            pinchBaseScale = currentViewport.scale
        case .changed:
            let nextScale = min(max(pinchBaseScale * gr.scale, 1.0), 4.0)
            session.applyZoom(scale: nextScale, offset: currentViewport.offset)
        default:
            break
        }
    }
}
#endif

// MARK: - Smooth Mobile Key Bar (Decoupled Keyboard & Modifier Strip)

struct SmoothMobileKeyBar: View {
    let session: SmoothDesktopSession
    var showTextInput: Bool = true

    @State private var inputText: String = ""
    @State private var stickyModifiers = DesktopStickyModifiers()

    private let quickKeys: [(label: String, key: String)] = [
        ("Esc", "Escape"),
        ("Tab", "Tab"),
        ("←", "Left"),
        ("↑", "Up"),
        ("↓", "Down"),
        ("→", "Right"),
        ("⌫", "BackSpace"),
        ("↵", "Return"),
    ]

    var body: some View {
        VStack(spacing: 8) {
            if showTextInput {
                HStack(spacing: 8) {
                    TextField("Type text to send…", text: $inputText)
                        .textFieldStyle(.plain)
                        .font(.subheadline)
                        .foregroundStyle(.white)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 8)
                        .background(Color.white.opacity(0.10), in: Capsule())
                        .onSubmit {
                            sendInputText()
                        }

                    Button("Send") {
                        sendInputText()
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                    .disabled(inputText.isEmpty)
                }
            }

            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    modifierChip("Ctrl", active: stickyModifiers.control) {
                        session.stickyModifiers.control.toggle()
                    }
                    modifierChip("Alt", active: stickyModifiers.option) {
                        session.stickyModifiers.option.toggle()
                    }
                    modifierChip("Cmd", active: stickyModifiers.command) {
                        session.stickyModifiers.command.toggle()
                    }
                    modifierChip("Shift", active: stickyModifiers.shift) {
                        session.stickyModifiers.shift.toggle()
                    }

                    Divider()
                        .frame(height: 18)
                        .background(Color.white.opacity(0.2))

                    ForEach(quickKeys, id: \.key) { item in
                        Button(item.label) {
                            session.sendKey(key: item.key)
                        }
                        .font(.caption.monospaced().weight(.semibold))
                        .foregroundStyle(.white)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 6)
                        .background(Color.white.opacity(0.12), in: Capsule())
                        .buttonStyle(.plain)
                    }
                }
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .stroke(Color.white.opacity(0.14), lineWidth: 1)
        )
        .padding(.horizontal, 12)
        .onReceive(session.$stickyModifiers) { stickyModifiers = $0 }
    }

    private func modifierChip(_ title: String, active: Bool, action: @escaping () -> Void) -> some View {
        Button(title, action: action)
            .font(.caption.weight(.semibold))
            .foregroundStyle(active ? Color.black : Color.white)
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .background(active ? Color(hex: "#7CB0E4") : Color.white.opacity(0.12), in: Capsule())
            .buttonStyle(.plain)
    }

    private func sendInputText() {
        let trimmed = inputText
        guard !trimmed.isEmpty else { return }
        session.sendTypeText(trimmed)
        inputText = ""
    }
}
