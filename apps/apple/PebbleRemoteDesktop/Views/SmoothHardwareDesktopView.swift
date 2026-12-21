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
    @State private var viewport: DesktopViewportState
    #if canImport(UIKit)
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
        self._viewport = State(initialValue: session.viewport)
        #if canImport(UIKit)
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
                viewport: viewport,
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
            Publishers.CombineLatest4(
                session.$videoWidth,
                session.$videoHeight,
                session.$displays,
                session.$activeDisplayId
            )
            .map { w, h, displays, activeDisplayId -> CGFloat in
                if w > 0 && h > 0 {
                    return CGFloat(w) / CGFloat(h)
                }
                if let active = displays.first(where: { $0.id == activeDisplayId }) ?? displays.first,
                   active.width > 0, active.height > 0 {
                    return CGFloat(active.width) / CGFloat(active.height)
                }
                return 16.0 / 9.0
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
        .onReceive(session.$viewport.removeDuplicates()) { vp in
            viewport = vp
        }
        #if canImport(UIKit)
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
            let cursorPos = DesktopLetterboxCoordinateMapper.normalizedToViewport(
                normalizedPoint: virtualCursor.normalizedPosition,
                containerSize: geo.size,
                remoteAspect: remoteAspect,
                viewport: viewport
            )
            ZStack {
                ForEach(tapRipples) { ripple in
                    let ripplePos = DesktopLetterboxCoordinateMapper.normalizedToViewport(
                        normalizedPoint: ripple.point,
                        containerSize: geo.size,
                        remoteAspect: remoteAspect,
                        viewport: viewport
                    )
                    Circle()
                        .stroke(ripple.isRightClick ? Color.orange : Color(hex: "#7CB0E4"), lineWidth: 2)
                        .frame(width: 28, height: 28)
                        .position(x: ripplePos.x, y: ripplePos.y)
                        .transition(.scale.combined(with: .opacity))
                }

                if pointerMode == .trackpad && virtualCursor.isVisible && hasLiveVideoFrame {
                    Image(systemName: "cursorarrow")
                        .font(.title3.weight(.semibold))
                        .foregroundStyle(.white)
                        .shadow(color: .black.opacity(0.85), radius: 2, x: 0, y: 1)
                        .position(x: cursorPos.x, y: cursorPos.y)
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
        DesktopLetterboxCoordinateMapper.fittedVideoRect(in: containerSize, aspect: aspect)
    }
}

// MARK: - macOS Native Canvas (Zero-Churn NSView + Shortcuts + IME + Cursor Restore)

#if canImport(AppKit)
private struct SmoothMacDesktopRepresentable: NSViewRepresentable {
    let displayLayer: AVSampleBufferDisplayLayer
    let session: SmoothDesktopSession
    let stillImage: NSImage?
    let remoteAspect: CGFloat
    let viewport: DesktopViewportState
    let remoteCursorShape: DesktopCursorShape
    let viewOnly: Bool

    func makeNSView(context: Context) -> SmoothSampleBufferCanvasNSView {
        let view = SmoothSampleBufferCanvasNSView(displayLayer: displayLayer, session: session)
        view.remoteAspect = remoteAspect
        view.viewOnly = viewOnly
        view.applyViewport(viewport)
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
        nsView.applyViewport(viewport)
        nsView.updateStillImage(stillImage)
        nsView.updateRemoteCursor(remoteCursorShape)
    }
}

final class SmoothSampleBufferCanvasNSView: NSView, NSTextInputClient {
    private let displayLayer: AVSampleBufferDisplayLayer
    private weak var session: SmoothDesktopSession?
    private let stillImageView = NSImageView()
    private var trackingAreaRef: NSTrackingArea?
    private let cursorController = DesktopSafeCursorController()
    private var activeModifierFlags: NSEvent.ModifierFlags = []
    private var markedTextStorage = NSAttributedString()
    private var scrollAccumulator = DesktopMacScrollAccumulator()
    private var moveCoalescer = DesktopAdaptiveMoveCoalescer(hoverInterval: 0.016, dragInterval: 0.008)
    private var moveFlushWorkItem: DispatchWorkItem?
    private var heldButtonsMask: Int = 0
    private var handledKeyEquivalentCodes: Set<UInt16> = []
    private var currentViewport = DesktopViewportState()
    private var windowResignObserver: NSObjectProtocol?
    private var windowBecomeKeyObserver: NSObjectProtocol?
    private var windowChangeScreenObserver: NSObjectProtocol?
    private var windowEnterFullScreenObserver: NSObjectProtocol?
    private var windowExitFullScreenObserver: NSObjectProtocol?
    private var appBecomeActiveObserver: NSObjectProtocol?

    private static let modifierPairs: [(NSEvent.ModifierFlags, String)] = [
        (.command, "Meta"),
        (.control, "Control"),
        (.option, "Alt"),
        (.shift, "Shift"),
    ]

    var remoteAspect: CGFloat = 16.0 / 9.0
    var viewOnly: Bool = false {
        didSet {
            guard oldValue != viewOnly else { return }
            cursorController.isInputActive = !viewOnly
            window?.invalidateCursorRects(for: self)
            if viewOnly {
                releaseHeldModifiers()
                cancelPendingMoveFlush()
                moveCoalescer.reset()
                heldButtonsMask = 0
                handledKeyEquivalentCodes.removeAll()
                scrollAccumulator.reset()
                session?.sendReleaseAll()
            }
        }
    }

    override var acceptsFirstResponder: Bool { true }
    override var isFlipped: Bool { true }
    override var mouseDownCanMoveWindow: Bool { false }

    override func acceptsFirstMouse(for event: NSEvent?) -> Bool {
        !viewOnly
    }

    static func shouldBypassPressAndHoldOnRepeat(
        isARepeat: Bool,
        hasMarkedText: Bool,
        hasShortcutMod: Bool,
        isSpecialKey: Bool,
        characters: String?
    ) -> Bool {
        guard isARepeat, !hasMarkedText, !hasShortcutMod, !isSpecialKey,
              let chars = characters, !chars.isEmpty else {
            return false
        }
        return true
    }

    init(displayLayer: AVSampleBufferDisplayLayer, session: SmoothDesktopSession) {
        self.displayLayer = displayLayer
        self.session = session
        super.init(frame: .zero)

        wantsLayer = true
        let rootLayer = CALayer()
        rootLayer.isGeometryFlipped = true
        rootLayer.backgroundColor = NSColor.black.cgColor
        rootLayer.masksToBounds = true
        layer = rootLayer

        displayLayer.videoGravity = .resizeAspect
        displayLayer.frame = bounds
        rootLayer.addSublayer(displayLayer)

        stillImageView.imageScaling = .scaleProportionallyUpOrDown
        stillImageView.imageAlignment = .alignCenter
        stillImageView.isHidden = true
        stillImageView.frame = bounds
        addSubview(stillImageView)

        appBecomeActiveObserver = NotificationCenter.default.addObserver(
            forName: NSApplication.didBecomeActiveNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            self?.syncGeometryAndTracking()
        }
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    deinit {
        for obs in [
            windowResignObserver,
            windowBecomeKeyObserver,
            windowChangeScreenObserver,
            windowEnterFullScreenObserver,
            windowExitFullScreenObserver,
            appBecomeActiveObserver,
        ] {
            if let obs {
                NotificationCenter.default.removeObserver(obs)
            }
        }
        moveFlushWorkItem?.cancel()
    }

    private func removeWindowObservers() {
        for obs in [
            windowResignObserver,
            windowBecomeKeyObserver,
            windowChangeScreenObserver,
            windowEnterFullScreenObserver,
            windowExitFullScreenObserver,
        ] {
            if let obs {
                NotificationCenter.default.removeObserver(obs)
            }
        }
        windowResignObserver = nil
        windowBecomeKeyObserver = nil
        windowChangeScreenObserver = nil
        windowEnterFullScreenObserver = nil
        windowExitFullScreenObserver = nil
    }

    private func resetInputStateOnResign() {
        releaseHeldModifiers()
        cancelPendingMoveFlush()
        moveCoalescer.reset()
        heldButtonsMask = 0
        handledKeyEquivalentCodes.removeAll()
        scrollAccumulator.reset()
        cursorController.mouseExited()
        session?.sendReleaseAll()
    }

    private func syncGeometryAndTracking() {
        if let scale = window?.backingScaleFactor ?? NSScreen.main?.backingScaleFactor {
            displayLayer.contentsScale = scale
        }
        layoutContentForViewport()
        updateTrackingAreas()
        window?.invalidateCursorRects(for: self)
    }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        removeWindowObservers()
        if newWindow == nil {
            resetInputStateOnResign()
        }
        super.viewWillMove(toWindow: newWindow)
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        if let win = window {
            windowResignObserver = NotificationCenter.default.addObserver(
                forName: NSWindow.didResignKeyNotification,
                object: win,
                queue: .main
            ) { [weak self] _ in
                self?.resetInputStateOnResign()
            }
            windowBecomeKeyObserver = NotificationCenter.default.addObserver(
                forName: NSWindow.didBecomeKeyNotification,
                object: win,
                queue: .main
            ) { [weak self] _ in
                self?.syncGeometryAndTracking()
            }
            windowChangeScreenObserver = NotificationCenter.default.addObserver(
                forName: NSWindow.didChangeScreenNotification,
                object: win,
                queue: .main
            ) { [weak self] _ in
                self?.syncGeometryAndTracking()
            }
            windowEnterFullScreenObserver = NotificationCenter.default.addObserver(
                forName: NSWindow.didEnterFullScreenNotification,
                object: win,
                queue: .main
            ) { [weak self] _ in
                self?.syncGeometryAndTracking()
            }
            windowExitFullScreenObserver = NotificationCenter.default.addObserver(
                forName: NSWindow.didExitFullScreenNotification,
                object: win,
                queue: .main
            ) { [weak self] _ in
                self?.syncGeometryAndTracking()
            }
        }
        syncGeometryAndTracking()
    }

    override func viewDidChangeBackingProperties() {
        super.viewDidChangeBackingProperties()
        syncGeometryAndTracking()
    }

    override func layout() {
        super.layout()
        layoutContentForViewport()
    }

    func applyViewport(_ vp: DesktopViewportState) {
        guard vp != currentViewport else { return }
        currentViewport = vp
        layoutContentForViewport()
    }

    private func layoutContentForViewport() {
        let w = bounds.width * currentViewport.scale
        let h = bounds.height * currentViewport.scale
        let x = (bounds.width - w) / 2.0 + currentViewport.offset.width
        let y = (bounds.height - h) / 2.0 + currentViewport.offset.height
        let contentFrame = CGRect(x: x, y: y, width: w, height: h)

        CATransaction.begin()
        CATransaction.setDisableActions(true)
        displayLayer.frame = contentFrame
        stillImageView.frame = contentFrame
        CATransaction.commit()
    }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let existing = trackingAreaRef {
            removeTrackingArea(existing)
        }
        let area = NSTrackingArea(
            rect: bounds,
            options: [.activeInKeyWindow, .mouseMoved, .mouseEnteredAndExited, .cursorUpdate, .inVisibleRect],
            owner: self,
            userInfo: nil
        )
        addTrackingArea(area)
        trackingAreaRef = area
    }

    override func resetCursorRects() {
        super.resetCursorRects()
        cursorController.resetCursorRects(in: self)
    }

    override func cursorUpdate(with event: NSEvent) {
        cursorController.cursorUpdate(with: event)
    }

    func updateStillImage(_ image: NSImage?) {
        // Identity guard: never mutate NSImageView on unrelated SwiftUI updates!
        guard stillImageView.image !== image else { return }
        stillImageView.image = image
        stillImageView.isHidden = (image == nil)
    }

    func updateRemoteCursor(_ shape: DesktopCursorShape) {
        guard cursorController.currentShape != shape else { return }
        cursorController.updateShape(shape)
        window?.invalidateCursorRects(for: self)
    }

    // MARK: - Pointer, Scroll & Zoom Events

    private func normalizedPoint(for event: NSEvent, clamp: Bool) -> (Double, Double)? {
        let pt = convert(event.locationInWindow, from: nil)
        guard let norm = DesktopLetterboxCoordinateMapper.viewportToNormalized(
            point: pt,
            containerSize: bounds.size,
            remoteAspect: remoteAspect,
            viewport: currentViewport,
            clamp: clamp
        ) else {
            return nil
        }
        return (Double(norm.x), Double(norm.y))
    }

    private func sendCoalescedMove(x: Double, y: Double, buttons: Int) {
        let now = ProcessInfo.processInfo.systemUptime
        let payload: [String: Any] = ["type": "mouse_move", "x": x, "y": y, "buttons": buttons]
        if let immediate = moveCoalescer.enqueue(payload, now: now) {
            cancelPendingMoveFlush()
            emitMovePayload(immediate)
        } else {
            scheduleMoveFlush(now: now)
        }
    }

    private func scheduleMoveFlush(now: TimeInterval) {
        guard moveFlushWorkItem == nil else { return }
        let delay = moveCoalescer.nextFlushDelay(now: now)
        let item = DispatchWorkItem { [weak self] in
            guard let self else { return }
            self.moveFlushWorkItem = nil
            let flushNow = ProcessInfo.processInfo.systemUptime
            if let pending = self.moveCoalescer.flush(now: flushNow) {
                self.emitMovePayload(pending)
            }
        }
        moveFlushWorkItem = item
        DispatchQueue.main.asyncAfter(deadline: .now() + delay, execute: item)
    }

    private func cancelPendingMoveFlush() {
        moveFlushWorkItem?.cancel()
        moveFlushWorkItem = nil
    }

    private func emitMovePayload(_ payload: [String: Any]) {
        guard !viewOnly,
              let x = payload["x"] as? Double,
              let y = payload["y"] as? Double else { return }
        let buttons = (payload["buttons"] as? Int) ?? 0
        session?.sendMouseMove(x: x, y: y, buttons: buttons > 0 ? buttons : nil, buttonsSet: buttons > 0)
    }

    private func flushMoveBeforeMouseUp(x: Double, y: Double, remainingButtons: Int) {
        cancelPendingMoveFlush()
        let now = ProcessInfo.processInfo.systemUptime
        if let finalPt = moveCoalescer.flushIfMoved(to: CGPoint(x: x, y: y), now: now) {
            session?.sendMouseMove(x: Double(finalPt.x), y: Double(finalPt.y), buttons: remainingButtons, buttonsSet: true)
        }
    }

    override func mouseEntered(with event: NSEvent) {
        cursorController.mouseEntered()
    }

    override func mouseExited(with event: NSEvent) {
        cursorController.mouseExited()
        scrollAccumulator.reset()
    }

    override func mouseMoved(with event: NSEvent) {
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event, clamp: false) else { return }
        sendCoalescedMove(x: nx, y: ny, buttons: heldButtonsMask)
    }

    override func mouseDown(with event: NSEvent) {
        window?.makeFirstResponder(self)
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event, clamp: false) else { return }
        heldButtonsMask |= DesktopPointerButtonMask.left
        cancelPendingMoveFlush()
        moveCoalescer.recordSent(
            buttons: heldButtonsMask,
            point: CGPoint(x: nx, y: ny),
            now: ProcessInfo.processInfo.systemUptime
        )
        session?.sendMouseDown(x: nx, y: ny, button: "left")
    }

    override func mouseUp(with event: NSEvent) {
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event, clamp: true) else { return }
        let preReleaseMask = heldButtonsMask
        heldButtonsMask &= ~DesktopPointerButtonMask.left
        flushMoveBeforeMouseUp(x: nx, y: ny, remainingButtons: preReleaseMask)
        session?.sendMouseUp(x: nx, y: ny, button: "left")
    }

    override func mouseDragged(with event: NSEvent) {
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event, clamp: true) else { return }
        sendCoalescedMove(x: nx, y: ny, buttons: heldButtonsMask | DesktopPointerButtonMask.left)
    }

    override func rightMouseDown(with event: NSEvent) {
        window?.makeFirstResponder(self)
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event, clamp: false) else { return }
        heldButtonsMask |= DesktopPointerButtonMask.right
        cancelPendingMoveFlush()
        moveCoalescer.recordSent(
            buttons: heldButtonsMask,
            point: CGPoint(x: nx, y: ny),
            now: ProcessInfo.processInfo.systemUptime
        )
        session?.sendMouseDown(x: nx, y: ny, button: "right")
    }

    override func rightMouseUp(with event: NSEvent) {
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event, clamp: true) else { return }
        let preReleaseMask = heldButtonsMask
        heldButtonsMask &= ~DesktopPointerButtonMask.right
        flushMoveBeforeMouseUp(x: nx, y: ny, remainingButtons: preReleaseMask)
        session?.sendMouseUp(x: nx, y: ny, button: "right")
    }

    override func rightMouseDragged(with event: NSEvent) {
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event, clamp: true) else { return }
        sendCoalescedMove(x: nx, y: ny, buttons: heldButtonsMask | DesktopPointerButtonMask.right)
    }

    override func otherMouseDown(with event: NSEvent) {
        window?.makeFirstResponder(self)
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event, clamp: false) else { return }
        let btn = DesktopMacButtonMapper.buttonName(for: event.buttonNumber)
        heldButtonsMask |= DesktopPointerButtonMask.bit(for: btn)
        cancelPendingMoveFlush()
        moveCoalescer.recordSent(
            buttons: heldButtonsMask,
            point: CGPoint(x: nx, y: ny),
            now: ProcessInfo.processInfo.systemUptime
        )
        session?.sendMouseDown(x: nx, y: ny, button: btn)
    }

    override func otherMouseUp(with event: NSEvent) {
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event, clamp: true) else { return }
        let btn = DesktopMacButtonMapper.buttonName(for: event.buttonNumber)
        let preReleaseMask = heldButtonsMask
        heldButtonsMask &= ~DesktopPointerButtonMask.bit(for: btn)
        flushMoveBeforeMouseUp(x: nx, y: ny, remainingButtons: preReleaseMask)
        session?.sendMouseUp(x: nx, y: ny, button: btn)
    }

    override func otherMouseDragged(with event: NSEvent) {
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event, clamp: true) else { return }
        let btn = DesktopMacButtonMapper.buttonName(for: event.buttonNumber)
        sendCoalescedMove(x: nx, y: ny, buttons: heldButtonsMask | DesktopPointerButtonMask.bit(for: btn))
    }

    override func scrollWheel(with event: NSEvent) {
        guard !viewOnly, let (nx, ny) = normalizedPoint(for: event, clamp: true) else { return }
        if let delta = scrollAccumulator.accumulate(
            deltaX: Double(event.scrollingDeltaX),
            deltaY: Double(event.scrollingDeltaY),
            hasPreciseScrollingDeltas: event.hasPreciseScrollingDeltas
        ) {
            session?.sendScroll(x: nx, y: ny, dx: delta.dx, dy: delta.dy)
        }
    }

    override func magnify(with event: NSEvent) {
        guard let session else { return }
        let anchor = convert(event.locationInWindow, from: nil)
        let factor = max(0.5, 1.0 + event.magnification)
        var next = DesktopAnchoredZoomHelper.zoomedByFactor(
            state: currentViewport,
            factor: factor,
            anchor: anchor,
            containerSize: bounds.size,
            remoteAspect: remoteAspect
        )
        if (event.phase == .ended || event.phase == .cancelled) && next.scale < 1.05 {
            next.reset()
        }
        applyViewport(next)
        session.viewport = next
    }

    // MARK: - Keyboard, Shortcuts & IME

    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        guard !viewOnly, window?.firstResponder === self else {
            return super.performKeyEquivalent(with: event)
        }
        let mods = Self.modifierNames(from: event.modifierFlags)
        // Allow local macOS Cmd+Q / Cmd+H to control the viewer app;
        // forward standard editing/navigation shortcuts (Cmd+C/V/X/A/Z/W/T/R/L/F/S, Ctrl+*, etc.)
        if let key = DesktopMacKeyCodeMapper.keyName(
            for: event.keyCode,
            characters: event.characters,
            charactersIgnoringModifiers: event.charactersIgnoringModifiers
        ) {
            let lowerKey = key.lowercased()
            if mods.contains("Meta") && (lowerKey == "q" || lowerKey == "h") {
                return super.performKeyEquivalent(with: event)
            }
            handledKeyEquivalentCodes.insert(event.keyCode)
            session?.sendKey(key: key, modifiers: mods)
            return true
        }
        return super.performKeyEquivalent(with: event)
    }

    override func keyDown(with event: NSEvent) {
        guard !viewOnly else { return }
        if hasMarkedText() {
            interpretKeyEvents([event])
            return
        }
        let mods = Self.modifierNames(from: event.modifierFlags)
        let hasShortcutMod = mods.contains("Meta") || mods.contains("Control") || mods.contains("Alt")
        let isSpecialKey = DesktopMacKeyCodeMapper.isSpecialKeyCode(event.keyCode)

        if Self.shouldBypassPressAndHoldOnRepeat(
            isARepeat: event.isARepeat,
            hasMarkedText: false,
            hasShortcutMod: hasShortcutMod,
            isSpecialKey: isSpecialKey,
            characters: event.characters
        ), let chars = event.characters {
            session?.sendTypeText(chars)
            return
        }

        if !hasShortcutMod && !isSpecialKey {
            interpretKeyEvents([event])
            return
        }

        if let key = DesktopMacKeyCodeMapper.keyName(
            for: event.keyCode,
            characters: event.characters,
            charactersIgnoringModifiers: event.charactersIgnoringModifiers
        ) {
            session?.sendKeyDown(key: key, modifiers: mods, isRepeat: event.isARepeat)
        }
    }

    override func keyUp(with event: NSEvent) {
        guard !viewOnly else { return }
        if handledKeyEquivalentCodes.remove(event.keyCode) != nil {
            return
        }
        let mods = Self.modifierNames(from: event.modifierFlags)
        if let key = DesktopMacKeyCodeMapper.keyName(
            for: event.keyCode,
            characters: event.characters,
            charactersIgnoringModifiers: event.charactersIgnoringModifiers
        ) {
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
            session?.sendKey(key: "Enter", modifiers: [])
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
            session?.sendKey(key: "Enter", modifiers: [])
        case #selector(deleteBackward(_:)):
            session?.sendKey(key: "Backspace", modifiers: [])
        case #selector(deleteForward(_:)):
            session?.sendKey(key: "Delete", modifiers: [])
        case #selector(insertTab(_:)):
            session?.sendKey(key: "Tab", modifiers: [])
        case #selector(insertBacktab(_:)):
            session?.sendKey(key: "Tab", modifiers: ["Shift"])
        case #selector(cancelOperation(_:)):
            session?.sendKey(key: "Escape", modifiers: [])
        case #selector(moveLeft(_:)):
            session?.sendKey(key: "ArrowLeft", modifiers: [])
        case #selector(moveRight(_:)):
            session?.sendKey(key: "ArrowRight", modifiers: [])
        case #selector(moveUp(_:)):
            session?.sendKey(key: "ArrowUp", modifiers: [])
        case #selector(moveDown(_:)):
            session?.sendKey(key: "ArrowDown", modifiers: [])
        case #selector(moveToBeginningOfLine(_:)):
            session?.sendKey(key: "Home", modifiers: [])
        case #selector(moveToEndOfLine(_:)):
            session?.sendKey(key: "End", modifiers: [])
        case #selector(pageUp(_:)):
            session?.sendKey(key: "PageUp", modifiers: [])
        case #selector(pageDown(_:)):
            session?.sendKey(key: "PageDown", modifiers: [])
        default:
            break
        }
    }

    private static func modifierNames(from flags: NSEvent.ModifierFlags) -> [String] {
        var result: [String] = []
        if flags.contains(.command) { result.append("Meta") }
        if flags.contains(.control) { result.append("Control") }
        if flags.contains(.option) { result.append("Alt") }
        if flags.contains(.shift) { result.append("Shift") }
        return result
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
    private var doubleTapTracker = DesktopDoubleTapTracker()
    private var moveCoalescer = DesktopAdaptiveMoveCoalescer(hoverInterval: 0.016, dragInterval: 0.008)
    private var moveFlushWorkItem: DispatchWorkItem?
    private var twoFingerGesture: DesktopTwoFingerGesture = .undetermined
    private var pinchBaseScale: CGFloat = 1.0
    private var lastPanPoint: CGPoint = .zero
    private var lastTrackpadMoveAt: TimeInterval = 0
    private var isViewportPanActive: Bool = false
    private var isDirectDragActive: Bool = false
    private var isTrackpadDragActive: Bool = false
    private var isLongPressDragActive: Bool = false
    private var longPressStartPoint: CGPoint = .zero
    private var longPressDidMove: Bool = false
    private var heldHardwareKeys: [String: [String]] = [:]
    private var lastDirectDragNorm: (Double, Double)?
    private var resignActiveObserver: NSObjectProtocol?

    override var canBecomeFirstResponder: Bool { true }

    init(displayLayer: AVSampleBufferDisplayLayer, session: SmoothDesktopSession) {
        self.displayLayer = displayLayer
        self.session = session
        super.init(frame: .zero)

        backgroundColor = .black
        clipsToBounds = true
        isMultipleTouchEnabled = true

        containerView.backgroundColor = .black
        // Never enable autoresizingMask on a view whose transform becomes non-identity:
        // UIKit autoresizing mutates `frame`, which divides `bounds` by `transform.scale`
        // (shrinking the desktop to 1/6 after resetting from 6.0x and drifting touch coords).
        containerView.autoresizingMask = []
        containerView.bounds = CGRect(origin: .zero, size: bounds.size)
        containerView.center = CGPoint(x: bounds.midX, y: bounds.midY)
        addSubview(containerView)

        displayLayer.videoGravity = .resizeAspect
        displayLayer.frame = containerView.bounds
        containerView.layer.addSublayer(displayLayer)

        stillImageView.contentMode = .scaleAspectFit
        stillImageView.isHidden = true
        stillImageView.autoresizingMask = []
        stillImageView.frame = containerView.bounds
        containerView.addSubview(stillImageView)

        resignActiveObserver = NotificationCenter.default.addObserver(
            forName: UIApplication.willResignActiveNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            guard let self else { return }
            self.releaseActiveInputState()
        }

        installGestures()
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    deinit {
        if let obs = resignActiveObserver {
            NotificationCenter.default.removeObserver(obs)
        }
        moveFlushWorkItem?.cancel()
    }

    private func releaseActiveInputState() {
        moveFlushWorkItem?.cancel()
        moveFlushWorkItem = nil
        moveCoalescer.reset()
        lastTrackpadMoveAt = 0
        isViewportPanActive = false
        isLongPressDragActive = false
        longPressDidMove = false
        if !heldHardwareKeys.isEmpty {
            for (key, mods) in heldHardwareKeys {
                session?.sendKeyUp(key: key, modifiers: mods)
            }
            heldHardwareKeys.removeAll()
        }
        if isDirectDragActive {
            isDirectDragActive = false
            if let last = lastDirectDragNorm {
                session?.sendMouseUp(x: last.0, y: last.1, button: "left")
            }
            lastDirectDragNorm = nil
        }
        if isTrackpadDragActive {
            isTrackpadDragActive = false
            if let session {
                session.virtualCursor.isDragging = false
                let pos = session.virtualCursor.normalizedPosition
                session.sendMouseUp(x: Double(pos.x), y: Double(pos.y), button: "left")
            }
        }
        session?.sendReleaseAll()
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        syncContainerGeometry()
    }

    private func syncContainerGeometry() {
        let targetBounds = CGRect(origin: .zero, size: bounds.size)
        let targetCenter = CGPoint(x: bounds.midX, y: bounds.midY)
        if containerView.bounds != targetBounds {
            containerView.bounds = targetBounds
        }
        if containerView.center != targetCenter {
            containerView.center = targetCenter
        }
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        displayLayer.frame = targetBounds
        CATransaction.commit()
        if stillImageView.frame != targetBounds {
            stillImageView.frame = targetBounds
        }
    }

    func updateStillImage(_ image: UIImage?) {
        guard stillImageView.image !== image else { return }
        stillImageView.image = image
        stillImageView.isHidden = (image == nil)
    }

    func applyViewport(_ vp: DesktopViewportState) {
        guard vp != currentViewport else { return }
        currentViewport = vp
        syncContainerGeometry()
        if !vp.isZoomed && vp.offset == .zero {
            containerView.transform = .identity
        } else {
            containerView.transform = CGAffineTransform(translationX: vp.offset.width, y: vp.offset.height)
                .scaledBy(x: vp.scale, y: vp.scale)
        }
    }

    private func installGestures() {
        let singleTap = UITapGestureRecognizer(target: self, action: #selector(handleSingleTap(_:)))
        singleTap.numberOfTouchesRequired = 1

        let twoFingerTap = UITapGestureRecognizer(target: self, action: #selector(handleRightClickTap(_:)))
        twoFingerTap.numberOfTouchesRequired = 2

        let pan = UIPanGestureRecognizer(target: self, action: #selector(handlePan(_:)))
        pan.minimumNumberOfTouches = 1
        pan.maximumNumberOfTouches = 1

        let longPress = UILongPressGestureRecognizer(target: self, action: #selector(handleLongPressDrag(_:)))
        longPress.minimumPressDuration = DesktopSingleFingerGesture.longPressDragDelay
        longPress.allowableMovement = 14
        longPress.delegate = self
        singleTap.require(toFail: longPress)

        let twoFingerPan = UIPanGestureRecognizer(target: self, action: #selector(handleTwoFingerPan(_:)))
        twoFingerPan.minimumNumberOfTouches = 2
        twoFingerPan.maximumNumberOfTouches = 2

        let pinch = UIPinchGestureRecognizer(target: self, action: #selector(handlePinch(_:)))
        pinch.delegate = self
        twoFingerPan.delegate = self

        let hover = UIHoverGestureRecognizer(target: self, action: #selector(handleHover(_:)))

        addGestureRecognizer(singleTap)
        addGestureRecognizer(twoFingerTap)
        addGestureRecognizer(pan)
        addGestureRecognizer(longPress)
        addGestureRecognizer(twoFingerPan)
        addGestureRecognizer(pinch)
        addGestureRecognizer(hover)
    }

    @objc private func handleHover(_ gr: UIHoverGestureRecognizer) {
        guard !viewOnly,
              !isLongPressDragActive,
              !isDirectDragActive,
              !isTrackpadDragActive,
              gr.state == .began || gr.state == .changed else { return }
        if let (nx, ny) = normalizedPoint(in: gr.location(in: self), clamp: false) {
            sendCoalescedMove(x: nx, y: ny, buttons: 0)
        }
    }

    func gestureRecognizer(_ gestureRecognizer: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith otherGestureRecognizer: UIGestureRecognizer) -> Bool {
        (gestureRecognizer is UIPinchGestureRecognizer && otherGestureRecognizer is UIPanGestureRecognizer)
            || (gestureRecognizer is UIPanGestureRecognizer && otherGestureRecognizer is UIPinchGestureRecognizer)
    }

    private func updateTrackpadCursor(from lastPt: CGPoint, to pt: CGPoint, now: TimeInterval, isDrag: Bool) {
        guard let session else { return }
        let fitRect = DesktopLetterboxCoordinateMapper.fittedVideoRect(in: bounds.size, aspect: remoteAspect)
        let denomW = Double(max(fitRect.width > 1 ? fitRect.width : bounds.width, 1))
        let denomH = Double(max(fitRect.height > 1 ? fitRect.height : bounds.height, 1))
        let dt: Double? = lastTrackpadMoveAt > 0 ? (now - lastTrackpadMoveAt) : nil
        lastTrackpadMoveAt = now
        let cur = session.virtualCursor.normalizedPosition
        let next = DesktopTrackpadCursorMath.step(
            nx: Double(cur.x),
            ny: Double(cur.y),
            dx: Double(pt.x - lastPt.x),
            dy: Double(pt.y - lastPt.y),
            contentWidth: denomW,
            contentHeight: denomH,
            viewportScale: Double(currentViewport.scale),
            dt: dt,
            sensitivity: session.trackpadSensitivity
        )
        session.virtualCursor.normalizedPosition = CGPoint(x: next.nx, y: next.ny)
        session.virtualCursor.isDragging = isDrag
        if currentViewport.isZoomed {
            let screenPt = DesktopLetterboxCoordinateMapper.normalizedToViewport(
                normalizedPoint: CGPoint(x: next.nx, y: next.ny),
                containerSize: bounds.size,
                remoteAspect: remoteAspect,
                viewport: currentViewport
            )
            let nextVp = DesktopAnchoredZoomHelper.ensuringVisible(
                state: currentViewport,
                screenPoint: screenPt,
                containerSize: bounds.size,
                remoteAspect: remoteAspect
            )
            if nextVp != currentViewport {
                applyViewport(nextVp)
                session.viewport = nextVp
            }
        }
        sendCoalescedMove(x: next.nx, y: next.ny, buttons: isDrag ? DesktopPointerButtonMask.left : 0)
    }

    @objc private func handleLongPressDrag(_ gr: UILongPressGestureRecognizer) {
        guard !viewOnly, let session else { return }
        let pt = gr.location(in: self)
        let now = ProcessInfo.processInfo.systemUptime
        switch gr.state {
        case .began:
            isLongPressDragActive = true
            longPressStartPoint = pt
            longPressDidMove = false
            lastPanPoint = pt
            lastTrackpadMoveAt = now
            pebbleTriggerDesktopHaptic(.dragStart)
        case .changed:
            if !longPressDidMove {
                let dist = hypot(pt.x - longPressStartPoint.x, pt.y - longPressStartPoint.y)
                let threshold = DesktopSingleFingerGesture.longPressMoveThreshold(pointerMode: pointerMode)
                guard dist >= threshold else { return }
                longPressDidMove = true
                if pointerMode == .trackpad {
                    isTrackpadDragActive = true
                    session.virtualCursor.isDragging = true
                    let pos = session.virtualCursor.normalizedPosition
                    moveFlushWorkItem?.cancel()
                    moveFlushWorkItem = nil
                    moveCoalescer.recordSent(buttons: DesktopPointerButtonMask.left, point: pos, now: now)
                    session.sendMouseDown(x: Double(pos.x), y: Double(pos.y), button: "left")
                } else if let (startX, startY) = normalizedPoint(in: longPressStartPoint, clamp: false) ?? normalizedPoint(in: pt, clamp: true) {
                    isDirectDragActive = true
                    lastDirectDragNorm = (startX, startY)
                    moveFlushWorkItem?.cancel()
                    moveFlushWorkItem = nil
                    moveCoalescer.recordSent(
                        buttons: DesktopPointerButtonMask.left,
                        point: CGPoint(x: startX, y: startY),
                        now: now
                    )
                    session.sendMouseDown(x: startX, y: startY, button: "left")
                }
            }
            if pointerMode == .trackpad, isTrackpadDragActive {
                updateTrackpadCursor(from: lastPanPoint, to: pt, now: now, isDrag: true)
                lastPanPoint = pt
            } else if isDirectDragActive, let (nx, ny) = normalizedPoint(in: pt, clamp: true) {
                lastDirectDragNorm = (nx, ny)
                sendCoalescedMove(x: nx, y: ny, buttons: DesktopPointerButtonMask.left)
            }
        case .ended:
            let didMove = longPressDidMove
            isLongPressDragActive = false
            longPressDidMove = false
            lastTrackpadMoveAt = 0
            switch DesktopSingleFingerGesture.classifyLongPressRelease(readOnly: viewOnly, didMove: didMove) {
            case .rightClick:
                pebbleTriggerDesktopHaptic(.rightClick)
                if pointerMode == .trackpad {
                    let pos = session.virtualCursor.normalizedPosition
                    session.sendClick(x: Double(pos.x), y: Double(pos.y), button: "right", double: false)
                    session.triggerTapRipple(at: pos, isRightClick: true)
                } else if let (nx, ny) = normalizedPoint(in: longPressStartPoint, clamp: false) ?? normalizedPoint(in: pt, clamp: false) {
                    session.sendClick(x: nx, y: ny, button: "right", double: false)
                    session.triggerTapRipple(at: CGPoint(x: nx, y: ny), isRightClick: true)
                }
            case .endDrag:
                finishActiveLongPressDrag(at: pt, now: now, session: session)
            case .ignore:
                break
            }
        case .cancelled, .failed:
            isLongPressDragActive = false
            longPressDidMove = false
            lastTrackpadMoveAt = 0
            finishActiveLongPressDrag(at: pt, now: now, session: session)
        default:
            break
        }
    }

    private func finishActiveLongPressDrag(at pt: CGPoint, now: TimeInterval, session: SmoothDesktopSession) {
        if isTrackpadDragActive {
            isTrackpadDragActive = false
            session.virtualCursor.isDragging = false
            moveFlushWorkItem?.cancel()
            moveFlushWorkItem = nil
            let pos = session.virtualCursor.normalizedPosition
            if let finalPt = moveCoalescer.flushIfMoved(to: pos, now: now) {
                session.sendMouseMove(
                    x: Double(finalPt.x),
                    y: Double(finalPt.y),
                    buttons: DesktopPointerButtonMask.left,
                    buttonsSet: true
                )
            }
            session.sendMouseUp(x: Double(pos.x), y: Double(pos.y), button: "left")
        } else if isDirectDragActive {
            isDirectDragActive = false
            let finalNorm = normalizedPoint(in: pt, clamp: true) ?? lastDirectDragNorm
            lastDirectDragNorm = nil
            if let (nx, ny) = finalNorm {
                moveFlushWorkItem?.cancel()
                moveFlushWorkItem = nil
                if let finalPt = moveCoalescer.flushIfMoved(to: CGPoint(x: nx, y: ny), now: now) {
                    session.sendMouseMove(
                        x: Double(finalPt.x),
                        y: Double(finalPt.y),
                        buttons: DesktopPointerButtonMask.left,
                        buttonsSet: true
                    )
                }
                session.sendMouseUp(x: nx, y: ny, button: "left")
            }
        }
    }

    private func normalizedPoint(in point: CGPoint, clamp: Bool) -> (Double, Double)? {
        guard let norm = DesktopLetterboxCoordinateMapper.viewportToNormalized(
            point: point,
            containerSize: bounds.size,
            remoteAspect: remoteAspect,
            viewport: currentViewport,
            clamp: clamp
        ) else {
            return nil
        }
        return (Double(norm.x), Double(norm.y))
    }

    private func sendCoalescedMove(x: Double, y: Double, buttons: Int) {
        let now = ProcessInfo.processInfo.systemUptime
        let payload: [String: Any] = ["type": "mouse_move", "x": x, "y": y, "buttons": buttons]
        if let immediate = moveCoalescer.enqueue(payload, now: now) {
            moveFlushWorkItem?.cancel()
            moveFlushWorkItem = nil
            emitMovePayload(immediate)
        } else if moveFlushWorkItem == nil {
            let delay = moveCoalescer.nextFlushDelay(now: now)
            let item = DispatchWorkItem { [weak self] in
                guard let self else { return }
                self.moveFlushWorkItem = nil
                let flushNow = ProcessInfo.processInfo.systemUptime
                if let pending = self.moveCoalescer.flush(now: flushNow) {
                    self.emitMovePayload(pending)
                }
            }
            moveFlushWorkItem = item
            DispatchQueue.main.asyncAfter(deadline: .now() + delay, execute: item)
        }
    }

    private func emitMovePayload(_ payload: [String: Any]) {
        guard !viewOnly,
              let x = payload["x"] as? Double,
              let y = payload["y"] as? Double else { return }
        let buttons = (payload["buttons"] as? Int) ?? 0
        session?.sendMouseMove(x: x, y: y, buttons: buttons > 0 ? buttons : nil, buttonsSet: buttons > 0)
    }

    @objc private func handleSingleTap(_ gr: UITapGestureRecognizer) {
        guard !viewOnly, let session else { return }
        if !isFirstResponder {
            becomeFirstResponder()
        }
        let loc = gr.location(in: self)
        let now = ProcessInfo.processInfo.systemUptime
        if pointerMode == .trackpad {
            let cursorKeyPt = CGPoint(
                x: session.virtualCursor.normalizedPosition.x * 1000,
                y: session.virtualCursor.normalizedPosition.y * 1000
            )
            let clicks = doubleTapTracker.registerTapCount(at: cursorKeyPt, now: now)
            let x = Double(session.virtualCursor.normalizedPosition.x)
            let y = Double(session.virtualCursor.normalizedPosition.y)
            pebbleTriggerDesktopHaptic(.tap)
            session.sendClick(x: x, y: y, button: "left", clickCount: clicks)
            session.triggerTapRipple(at: CGPoint(x: x, y: y), isRightClick: false)
        } else if let (nx, ny) = normalizedPoint(in: loc, clamp: false) {
            let contentKeyPt = CGPoint(x: nx * Double(bounds.width), y: ny * Double(bounds.height))
            let clicks = doubleTapTracker.registerTapCount(at: contentKeyPt, now: now)
            pebbleTriggerDesktopHaptic(.tap)
            session.sendClick(x: nx, y: ny, button: "left", clickCount: clicks)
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
        } else if let (nx, ny) = normalizedPoint(in: gr.location(in: self), clamp: false) {
            session.sendClick(x: nx, y: ny, button: "right", double: false)
            session.triggerTapRipple(at: CGPoint(x: nx, y: ny), isRightClick: true)
        }
    }

    @objc private func handlePan(_ gr: UIPanGestureRecognizer) {
        guard let session else { return }
        let pt = gr.location(in: self)
        let now = ProcessInfo.processInfo.systemUptime

        // Single-finger screen panning when zoomed in View-Only mode (both direct & trackpad)
        // OR in Direct Touch mode when zoomed (unless armed via tap-and-a-half / long-press drag).
        if pointerMode == .trackpad {
            if viewOnly {
                switch gr.state {
                case .began:
                    isViewportPanActive = currentViewport.isZoomed
                    lastPanPoint = pt
                case .changed:
                    guard isViewportPanActive, currentViewport.isZoomed else { return }
                    let delta = CGSize(width: pt.x - lastPanPoint.x, height: pt.y - lastPanPoint.y)
                    lastPanPoint = pt
                    let next = DesktopAnchoredZoomHelper.panned(
                        state: currentViewport,
                        by: delta,
                        containerSize: bounds.size,
                        remoteAspect: remoteAspect
                    )
                    applyViewport(next)
                    session.viewport = next
                case .ended, .cancelled, .failed:
                    isViewportPanActive = false
                default:
                    break
                }
                return
            }

            switch gr.state {
            case .began:
                lastPanPoint = pt
                lastTrackpadMoveAt = now
                let armDrag = doubleTapTracker.isWithinTapDragWindow(at: pt, now: now, ignoreDistance: true)
                if armDrag {
                    isTrackpadDragActive = true
                    pebbleTriggerDesktopHaptic(.dragStart)
                    session.virtualCursor.isDragging = true
                    let pos = session.virtualCursor.normalizedPosition
                    moveFlushWorkItem?.cancel()
                    moveFlushWorkItem = nil
                    moveCoalescer.recordSent(buttons: DesktopPointerButtonMask.left, point: pos, now: now)
                    session.sendMouseDown(x: Double(pos.x), y: Double(pos.y), button: "left")
                }
            case .changed:
                updateTrackpadCursor(from: lastPanPoint, to: pt, now: now, isDrag: isTrackpadDragActive)
                lastPanPoint = pt
            case .ended, .cancelled, .failed:
                lastTrackpadMoveAt = 0
                if isTrackpadDragActive {
                    isTrackpadDragActive = false
                    session.virtualCursor.isDragging = false
                    moveFlushWorkItem?.cancel()
                    moveFlushWorkItem = nil
                    let pos = session.virtualCursor.normalizedPosition
                    if let finalPt = moveCoalescer.flushIfMoved(to: pos, now: now) {
                        session.sendMouseMove(
                            x: Double(finalPt.x),
                            y: Double(finalPt.y),
                            buttons: DesktopPointerButtonMask.left,
                            buttonsSet: true
                        )
                    }
                    session.sendMouseUp(x: Double(pos.x), y: Double(pos.y), button: "left")
                }
            default:
                break
            }
            return
        }

        // Direct Touch mode: aligned 1:1 with Pebble (`DesktopSingleFingerGesture.classifyDirectMove`)
        switch gr.state {
        case .began:
            lastPanPoint = pt
            let contentKeyPt: CGPoint = {
                if let (nx, ny) = normalizedPoint(in: pt, clamp: true) {
                    return CGPoint(x: nx * Double(bounds.width), y: ny * Double(bounds.height))
                }
                return pt
            }()
            let armDrag = doubleTapTracker.isWithinTapDragWindow(at: contentKeyPt, now: now, ignoreDistance: false)
            switch DesktopSingleFingerGesture.classifyDirectMove(
                isZoomed: currentViewport.isZoomed,
                readOnly: viewOnly,
                longPressDragActive: isLongPressDragActive,
                armDrag: armDrag
            ) {
            case .viewportPan:
                isViewportPanActive = true
                isDirectDragActive = false
                lastDirectDragNorm = nil
            case .mouseDrag:
                isViewportPanActive = false
                guard let (nx, ny) = normalizedPoint(in: pt, clamp: false) else {
                    isDirectDragActive = false
                    lastDirectDragNorm = nil
                    return
                }
                if armDrag {
                    pebbleTriggerDesktopHaptic(.dragStart)
                }
                isDirectDragActive = true
                lastDirectDragNorm = (nx, ny)
                moveFlushWorkItem?.cancel()
                moveFlushWorkItem = nil
                moveCoalescer.recordSent(
                    buttons: DesktopPointerButtonMask.left,
                    point: CGPoint(x: nx, y: ny),
                    now: now
                )
                session.sendMouseDown(x: nx, y: ny, button: "left")
            case .ignore:
                isViewportPanActive = false
                isDirectDragActive = false
                lastDirectDragNorm = nil
            }
        case .changed:
            if isViewportPanActive {
                let delta = CGSize(width: pt.x - lastPanPoint.x, height: pt.y - lastPanPoint.y)
                lastPanPoint = pt
                let next = DesktopAnchoredZoomHelper.panned(
                    state: currentViewport,
                    by: delta,
                    containerSize: bounds.size,
                    remoteAspect: remoteAspect
                )
                applyViewport(next)
                session.viewport = next
                return
            }
            guard isDirectDragActive, let (nx, ny) = normalizedPoint(in: pt, clamp: true) else { return }
            lastDirectDragNorm = (nx, ny)
            sendCoalescedMove(x: nx, y: ny, buttons: DesktopPointerButtonMask.left)
        case .ended, .cancelled, .failed:
            isViewportPanActive = false
            guard isDirectDragActive else { return }
            isDirectDragActive = false
            let finalNorm = normalizedPoint(in: pt, clamp: true) ?? lastDirectDragNorm
            lastDirectDragNorm = nil
            if let (nx, ny) = finalNorm {
                moveFlushWorkItem?.cancel()
                moveFlushWorkItem = nil
                if let finalPt = moveCoalescer.flushIfMoved(
                    to: CGPoint(x: nx, y: ny),
                    now: now
                ) {
                    session.sendMouseMove(
                        x: Double(finalPt.x),
                        y: Double(finalPt.y),
                        buttons: DesktopPointerButtonMask.left,
                        buttonsSet: true
                    )
                }
                session.sendMouseUp(x: nx, y: ny, button: "left")
            }
        default:
            break
        }
    }

    @objc private func handleTwoFingerPan(_ gr: UIPanGestureRecognizer) {
        guard let session else { return }
        let pt = gr.location(in: self)
        let trans = gr.translation(in: self)
        gr.setTranslation(.zero, in: self)

        switch gr.state {
        case .began:
            // When two fingers drag in parallel without pinching, send remote scroll even when zoomed
            // (matching Pebble); pinch sets twoFingerGesture = .zoomPan when scale actually changes.
            if twoFingerGesture != .zoomPan {
                twoFingerGesture = .scroll
            }
        case .changed:
            if twoFingerGesture == .zoomPan && currentViewport.isZoomed {
                let next = DesktopAnchoredZoomHelper.panned(
                    state: currentViewport,
                    by: CGSize(width: trans.x, height: trans.y),
                    containerSize: bounds.size,
                    remoteAspect: remoteAspect
                )
                applyViewport(next)
                session.viewport = next
            } else if !viewOnly {
                let dx = Int(trans.x.rounded())
                let dy = Int(trans.y.rounded())
                if dx != 0 || dy != 0 {
                    let x = pointerMode == .trackpad
                        ? Double(session.virtualCursor.normalizedPosition.x)
                        : (normalizedPoint(in: pt, clamp: true)?.0 ?? 0.5)
                    let y = pointerMode == .trackpad
                        ? Double(session.virtualCursor.normalizedPosition.y)
                        : (normalizedPoint(in: pt, clamp: true)?.1 ?? 0.5)
                    session.sendScroll(x: x, y: y, dx: dx, dy: dy)
                }
            }
        case .ended, .cancelled, .failed:
            twoFingerGesture = .undetermined
        default:
            break
        }
    }

    @objc private func handlePinch(_ gr: UIPinchGestureRecognizer) {
        guard let session else { return }
        let anchor = gr.location(in: self)
        switch gr.state {
        case .began:
            pinchBaseScale = currentViewport.scale
        case .changed:
            guard DesktopTwoFingerGesture.shouldEnterZoomPan(
                currentGesture: twoFingerGesture,
                scale: gr.scale
            ) else {
                return
            }
            twoFingerGesture = .zoomPan
            let next = DesktopAnchoredZoomHelper.zoomed(
                state: currentViewport,
                toScale: pinchBaseScale * gr.scale,
                anchor: anchor,
                containerSize: bounds.size,
                remoteAspect: remoteAspect
            )
            applyViewport(next)
            session.viewport = next
        case .ended, .cancelled, .failed:
            if twoFingerGesture == .zoomPan && currentViewport.scale < 1.03 {
                var resetVp = currentViewport
                resetVp.reset()
                applyViewport(resetVp)
                session.viewport = resetVp
            }
            twoFingerGesture = .undetermined
        default:
            break
        }
    }

    // MARK: - Hardware Keyboard Forwarding (iPadOS / iOS)

    override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        guard !viewOnly, let session else {
            super.pressesBegan(presses, with: event)
            return
        }
        var handled = false
        for press in presses {
            guard let key = press.key, let mapped = Self.mapUIKey(key) else { continue }
            let isRepeat = heldHardwareKeys[mapped.key] != nil
            heldHardwareKeys[mapped.key] = mapped.modifiers
            session.sendKeyDown(key: mapped.key, modifiers: mapped.modifiers, isRepeat: isRepeat)
            handled = true
        }
        if !handled {
            super.pressesBegan(presses, with: event)
        }
    }

    override func pressesEnded(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        guard !viewOnly, let session else {
            super.pressesEnded(presses, with: event)
            return
        }
        var handled = false
        for press in presses {
            guard let key = press.key, let mapped = Self.mapUIKey(key) else { continue }
            heldHardwareKeys.removeValue(forKey: mapped.key)
            session.sendKeyUp(key: mapped.key, modifiers: mapped.modifiers)
            handled = true
        }
        if !handled {
            super.pressesEnded(presses, with: event)
        }
    }

    override func pressesCancelled(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        guard !viewOnly, let session else {
            super.pressesCancelled(presses, with: event)
            return
        }
        var handled = false
        for press in presses {
            guard let key = press.key, let mapped = Self.mapUIKey(key) else { continue }
            heldHardwareKeys.removeValue(forKey: mapped.key)
            session.sendKeyUp(key: mapped.key, modifiers: mapped.modifiers)
            handled = true
        }
        if !handled {
            super.pressesCancelled(presses, with: event)
        }
    }

    private static func mapUIKey(_ key: UIKey) -> (key: String, modifiers: [String])? {
        var mods: [String] = []
        if key.modifierFlags.contains(.command) { mods.append("Meta") }
        if key.modifierFlags.contains(.control) { mods.append("Control") }
        if key.modifierFlags.contains(.alternate) { mods.append("Alt") }
        if key.modifierFlags.contains(.shift) { mods.append("Shift") }

        switch key.keyCode {
        case .keyboardReturnOrEnter, .keypadEnter: return ("Enter", mods)
        case .keyboardEscape: return ("Escape", mods)
        case .keyboardDeleteOrBackspace: return ("Backspace", mods)
        case .keyboardDeleteForward: return ("Delete", mods)
        case .keyboardTab: return ("Tab", mods)
        case .keyboardSpacebar: return ("Space", mods)
        case .keyboardUpArrow: return ("ArrowUp", mods)
        case .keyboardDownArrow: return ("ArrowDown", mods)
        case .keyboardLeftArrow: return ("ArrowLeft", mods)
        case .keyboardRightArrow: return ("ArrowRight", mods)
        case .keyboardHome: return ("Home", mods)
        case .keyboardEnd: return ("End", mods)
        case .keyboardPageUp: return ("PageUp", mods)
        case .keyboardPageDown: return ("PageDown", mods)
        case .keyboardF1: return ("F1", mods)
        case .keyboardF2: return ("F2", mods)
        case .keyboardF3: return ("F3", mods)
        case .keyboardF4: return ("F4", mods)
        case .keyboardF5: return ("F5", mods)
        case .keyboardF6: return ("F6", mods)
        case .keyboardF7: return ("F7", mods)
        case .keyboardF8: return ("F8", mods)
        case .keyboardF9: return ("F9", mods)
        case .keyboardF10: return ("F10", mods)
        case .keyboardF11: return ("F11", mods)
        case .keyboardF12: return ("F12", mods)
        default:
            let ch = key.charactersIgnoringModifiers
            guard !ch.isEmpty else { return nil }
            return (ch, mods)
        }
    }
}
#endif

// MARK: - Smooth Mobile Key Bar (Decoupled Keyboard & Modifier Strip)

struct SmoothMobileKeyBar: View {
    let session: SmoothDesktopSession
    var showTextInput: Bool = true

    @State private var stickyModifiers = DesktopStickyModifiers()
    @State private var showFnRow: Bool = false

    private let quickKeys: [(label: String, key: String)] = [
        ("Esc", "Escape"),
        ("Tab", "Tab"),
        ("←", "ArrowLeft"),
        ("↑", "ArrowUp"),
        ("↓", "ArrowDown"),
        ("→", "ArrowRight"),
        ("Home", "Home"),
        ("End", "End"),
        ("PgUp", "PageUp"),
        ("PgDn", "PageDown"),
        ("Del", "Delete"),
        ("⌫", "Backspace"),
        ("↵", "Enter"),
    ]

    var body: some View {
        VStack(spacing: 8) {
            if showTextInput {
                PebbleDirectKeyboardBridge(
                    isActive: showTextInput,
                    onCommitText: { text in
                        sendDirectText(text)
                    },
                    onSpecialKey: { key in
                        session.sendKey(key: key)
                    }
                )
                .frame(width: 1, height: 1)
                .allowsHitTesting(false)
            }

            if showFnRow {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        Button("⌃⌥⌫") {
                            session.stickyModifiers.clear()
                            session.sendKey(key: "Delete", modifiers: ["Control", "Alt"])
                        }
                        .font(.caption.monospaced().weight(.semibold))
                        .foregroundStyle(.white)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 6)
                        .background(Color.white.opacity(0.12), in: Capsule())
                        .buttonStyle(.plain)

                        ForEach(1...12, id: \.self) { num in
                            Button("F\(num)") {
                                session.sendKey(key: "F\(num)")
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

                    modifierChip("Fn", active: showFnRow) {
                        showFnRow.toggle()
                    }

                    Button("Release") {
                        session.sendReleaseAll()
                    }
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.white)
                    .padding(.horizontal, 10)
                    .padding(.vertical, 6)
                    .background(Color.white.opacity(0.12), in: Capsule())
                    .buttonStyle(.plain)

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

    private func sendDirectText(_ text: String) {
        guard !text.isEmpty else { return }
        if !session.stickyModifiers.isEmpty,
           text.count == 1,
           let ch = text.first,
           ch.isASCII {
            if ch == " " {
                session.sendKey(key: "Space")
            } else {
                session.sendKey(key: text.lowercased())
            }
        } else {
            if !session.stickyModifiers.isEmpty {
                session.stickyModifiers.clear()
            }
            session.sendTypeText(text)
        }
    }
}
