import SwiftUI
#if os(macOS)
import AppKit
#endif

struct RemoteDesktopView: View {
    @EnvironmentObject var client: RemoteClient
    @Binding var isFullscreen: Bool
    var onOpenAutofill: () -> Void

    @State private var showKeyboardBar = false
    @State private var draftText = ""
    @State private var activeModifiers: Set<String> = []
    @State private var pointerIndicator: CGPoint? = nil
    @State private var isDragging = false

    private let quickModifiers: [(id: String, label: String)] = [
        ("meta", "⌘"),
        ("ctrl", "⌃"),
        ("alt", "⌥"),
        ("shift", "⇧")
    ]

    var body: some View {
        ZStack {
            PebbleTheme.bgPrimary.ignoresSafeArea()

            if let frame = client.currentFrame {
                stageCanvas(frame: frame)
            } else {
                emptyStageView
            }

            VStack(spacing: 0) {
                if isFullscreen {
                    fullscreenTopOverlay
                        .padding(.top, 12)
                        .padding(.horizontal, 16)
                }

                Spacer()

                if showKeyboardBar {
                    keyboardInputBar
                        .padding(.horizontal, 14)
                        .padding(.bottom, 8)
                        .transition(.move(edge: .bottom).combined(with: .opacity))
                }

                floatingControlBar
                    .padding(.horizontal, 14)
                    .padding(.bottom, 12)
            }
        }
        .animation(.spring(response: 0.28, dampingFraction: 0.86), value: showKeyboardBar)
        .animation(.easeOut(duration: 0.2), value: isFullscreen)
    }

    // MARK: - Native CGImage Stage

    private func stageCanvas(frame: CGImage) -> some View {
        GeometryReader { geo in
            let imageSize = CGSize(width: CGFloat(frame.width), height: CGFloat(frame.height))
            let frameRect = fittedFrameRect(imageSize: imageSize, in: geo.size)

            ZStack(alignment: .topLeading) {
                Color.black

                Image(decorative: frame, scale: 1.0)
                    .resizable()
                    .interpolation(.medium)
                    .aspectRatio(contentMode: .fit)
                    .frame(width: frameRect.width, height: frameRect.height)
                    .position(x: frameRect.midX, y: frameRect.midY)

                if let pt = pointerIndicator {
                    Circle()
                        .fill(PebbleTheme.accent.opacity(0.35))
                        .overlay(Circle().stroke(PebbleTheme.accent, lineWidth: 1.5))
                        .frame(width: 18, height: 18)
                        .position(pt)
                        .allowsHitTesting(false)
                }

                #if os(macOS)
                MacPointerOverlay(
                    frameRect: frameRect,
                    onMove: { nx, ny in
                        client.sendMouseMove(nx: nx, ny: ny)
                    },
                    onMouseDown: { button, nx, ny in
                        client.sendMouseDown(button: button, nx: nx, ny: ny)
                    },
                    onMouseUp: { button, nx, ny in
                        client.sendMouseUp(button: button, nx: nx, ny: ny)
                    },
                    onScroll: { dx, dy in
                        client.sendWheel(dx: dx, dy: dy)
                    }
                )
                .frame(width: geo.size.width, height: geo.size.height)
                #else
                Color.clear
                    .contentShape(Rectangle())
                    .gesture(
                        DragGesture(minimumDistance: 2)
                            .onChanged { value in
                                pointerIndicator = value.location
                                if let (nx, ny) = normalizedPoint(for: value.location, in: frameRect) {
                                    if !isDragging {
                                        isDragging = true
                                    }
                                    client.sendMouseMove(nx: nx, ny: ny)
                                }
                            }
                            .onEnded { value in
                                isDragging = false
                                pointerIndicator = nil
                                if let (nx, ny) = normalizedPoint(for: value.location, in: frameRect) {
                                    client.sendMouseMove(nx: nx, ny: ny)
                                }
                            }
                    )
                    .simultaneousGesture(
                        SpatialTapGesture(count: 2)
                            .onEnded { value in
                                flashPointer(at: value.location)
                                if let (nx, ny) = normalizedPoint(for: value.location, in: frameRect) {
                                    client.sendClick(button: "left", nx: nx, ny: ny, clickCount: 2)
                                }
                            }
                    )
                    .simultaneousGesture(
                        SpatialTapGesture(count: 1)
                            .onEnded { value in
                                flashPointer(at: value.location)
                                if let (nx, ny) = normalizedPoint(for: value.location, in: frameRect) {
                                    client.sendClick(button: "left", nx: nx, ny: ny, clickCount: 1)
                                }
                            }
                    )
                    .simultaneousGesture(
                        LongPressGesture(minimumDuration: 0.45)
                            .sequenced(before: DragGesture(minimumDistance: 0))
                            .onEnded { value in
                                if case .second(true, let drag) = value,
                                   let loc = drag?.location,
                                   let (nx, ny) = normalizedPoint(for: loc, in: frameRect) {
                                    flashPointer(at: loc)
                                    client.sendClick(button: "right", nx: nx, ny: ny, clickCount: 1)
                                }
                            }
                    )
                #endif
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .clipped()
        }
        .ignoresSafeArea(edges: isFullscreen ? .all : [])
    }

    // MARK: - Disconnected / Waiting Empty State

    private var emptyStageView: some View {
        VStack(spacing: 18) {
            PebbleMascotView(
                size: 72,
                mood: client.connectionError != nil ? .error : (client.isConnected ? .connected : .idle)
            )

            VStack(spacing: 6) {
                Text(statusHeadline)
                    .font(PebbleTheme.titleFont(.bold))
                    .foregroundStyle(PebbleTheme.textPrimary)

                Text(client.hostURLString)
                    .font(PebbleTheme.monoFont(12))
                    .foregroundStyle(PebbleTheme.textMuted)

                if let err = client.connectionError, !err.isEmpty {
                    Text(err)
                        .font(PebbleTheme.captionFont())
                        .foregroundStyle(PebbleTheme.danger)
                        .multilineTextAlignment(.center)
                        .padding(.horizontal, 28)
                        .padding(.top, 4)
                }
            }

            HStack(spacing: 12) {
                Button {
                    client.connect()
                } label: {
                    HStack(spacing: 6) {
                        Image(systemName: client.connectionError != nil ? "arrow.clockwise" : "bolt.fill")
                        Text(client.connectionError != nil ? "Retry" : (client.isConnected ? "Reconnect" : "Connect"))
                            .font(PebbleTheme.bodyFont(.semibold))
                    }
                    .foregroundStyle(PebbleTheme.bgPrimary)
                    .padding(.horizontal, 20)
                    .padding(.vertical, 10)
                    .background(PebbleTheme.accent, in: Capsule())
                }
                .buttonStyle(.plain)

                Button {
                    onOpenAutofill()
                } label: {
                    HStack(spacing: 6) {
                        Image(systemName: "lock.shield.fill")
                        Text("Smart Autofill")
                            .font(PebbleTheme.bodyFont(.semibold))
                    }
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .padding(.horizontal, 16)
                    .padding(.vertical, 10)
                    .background(PebbleTheme.surfaceElevated, in: Capsule())
                    .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
                }
                .buttonStyle(.plain)
            }
        }
        .padding(28)
        .background(PebbleTheme.surfaceCard, in: RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: PebbleTheme.cornerRadiusCard, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
        .padding(24)
    }

    private var statusHeadline: String {
        if client.connectionError != nil {
            return "Connection Interrupted"
        }
        if client.isConnected {
            return "Waiting for Desktop Frame…"
        }
        return "Ready to Stream Desktop"
    }

    // MARK: - Fullscreen Top Overlay

    private var fullscreenTopOverlay: some View {
        HStack {
            HStack(spacing: 8) {
                PebbleMascotView(size: 20, mood: client.isConnected ? .connected : .idle)
                Text(client.hostInfo?.hostname ?? "Remote Host")
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
            .background(PebbleTheme.surfaceGlass, in: Capsule())
            .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))

            Spacer()

            Button {
                isFullscreen = false
            } label: {
                Label("Exit Fullscreen", systemImage: "arrow.down.right.and.arrow.up.left")
                    .font(PebbleTheme.captionFont(.semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 6)
                    .background(PebbleTheme.surfaceGlass, in: Capsule())
                    .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
            }
            .buttonStyle(.plain)
        }
    }

    // MARK: - Soft Keyboard & Quick Keys Bar

    private var keyboardInputBar: some View {
        VStack(spacing: 8) {
            HStack(spacing: 8) {
                TextField("Type text to remote Mac…", text: $draftText)
                    .textFieldStyle(.plain)
                    .font(PebbleTheme.bodyFont())
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .background(PebbleTheme.surfaceElevated, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                    .onSubmit {
                        sendDraftText()
                    }

                Button {
                    sendDraftText()
                } label: {
                    Text("Send")
                        .font(PebbleTheme.captionFont(.semibold))
                        .foregroundStyle(PebbleTheme.bgPrimary)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 8)
                        .background(PebbleTheme.accent, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                }
                .buttonStyle(.plain)
                .disabled(draftText.isEmpty)
            }

            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    quickKeyButton(title: "Esc", key: "Escape")
                    quickKeyButton(title: "Tab", key: "Tab")
                    quickKeyButton(title: "⏎", key: "Enter")
                    quickKeyButton(title: "⌫", key: "Backspace")

                    Divider()
                        .frame(height: 18)
                        .overlay(PebbleTheme.borderSubtle)

                    ForEach(quickModifiers, id: \.id) { mod in
                        let isActive = activeModifiers.contains(mod.id)
                        Button {
                            if isActive {
                                activeModifiers.remove(mod.id)
                            } else {
                                activeModifiers.insert(mod.id)
                            }
                        } label: {
                            Text(mod.label)
                                .font(PebbleTheme.monoFont(13, weight: .semibold))
                                .foregroundStyle(isActive ? PebbleTheme.bgPrimary : PebbleTheme.textPrimary)
                                .frame(minWidth: 32, minHeight: 28)
                                .background(
                                    isActive ? PebbleTheme.accent : PebbleTheme.surfaceElevated,
                                    in: RoundedRectangle(cornerRadius: 8, style: .continuous)
                                )
                                .overlay(
                                    RoundedRectangle(cornerRadius: 8, style: .continuous)
                                        .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                                )
                        }
                        .buttonStyle(.plain)
                    }

                    quickKeyButton(title: "↑", key: "ArrowUp")
                    quickKeyButton(title: "↓", key: "ArrowDown")
                    quickKeyButton(title: "←", key: "ArrowLeft")
                    quickKeyButton(title: "→", key: "ArrowRight")
                }
            }
        }
        .padding(10)
        .background(PebbleTheme.surfaceGlass, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
        )
    }

    private func quickKeyButton(title: String, key: String) -> some View {
        Button {
            client.sendKey(key: key, modifiers: Array(activeModifiers))
            activeModifiers.removeAll()
        } label: {
            Text(title)
                .font(PebbleTheme.monoFont(12, weight: .semibold))
                .foregroundStyle(PebbleTheme.textPrimary)
                .padding(.horizontal, 10)
                .frame(minHeight: 28)
                .background(PebbleTheme.surfaceElevated, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 8, style: .continuous)
                        .stroke(PebbleTheme.borderSubtle, lineWidth: 1)
                )
        }
        .buttonStyle(.plain)
    }

    private func sendDraftText() {
        let text = draftText
        guard !text.isEmpty else { return }
        if !activeModifiers.isEmpty && text.count == 1 {
            client.sendKey(key: text.lowercased(), modifiers: Array(activeModifiers))
            activeModifiers.removeAll()
        } else {
            client.sendTypeText(text)
        }
        draftText = ""
    }

    // MARK: - Floating Glass Bottom Control Bar

    private var floatingControlBar: some View {
        HStack(spacing: 10) {
            // Pebble mascot + live status & FPS pill
            HStack(spacing: 7) {
                PebbleMascotView(
                    size: 22,
                    mood: client.isConnected ? .connected : (client.connectionError != nil ? .error : .idle)
                )
                Circle()
                    .fill(client.isConnected ? PebbleTheme.success : PebbleTheme.textMuted)
                    .frame(width: 7, height: 7)
                Text(client.isConnected ? String(format: "%.0f FPS", client.currentFPS) : "Offline")
                    .font(PebbleTheme.monoFont(11, weight: .semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .background(PebbleTheme.surfaceElevated.opacity(0.9), in: Capsule())

            Spacer(minLength: 4)

            // Soft Keyboard Toggle
            Button {
                showKeyboardBar.toggle()
            } label: {
                Image(systemName: showKeyboardBar ? "keyboard.chevron.compact.down" : "keyboard")
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundStyle(showKeyboardBar ? PebbleTheme.accent : PebbleTheme.textPrimary)
                    .frame(width: 34, height: 34)
                    .background(PebbleTheme.surfaceElevated, in: Circle())
            }
            .buttonStyle(.plain)
            .help("Toggle Keyboard Input")

            // Display Switcher
            if !client.displays.isEmpty {
                Menu {
                    ForEach(client.displays) { display in
                        Button {
                            client.selectedDisplayID = display.id
                            if client.isConnected {
                                client.connect()
                            }
                        } label: {
                            HStack {
                                Text("\(display.name) (\(display.width)×\(display.height))")
                                if client.selectedDisplayID == display.id {
                                    Image(systemName: "checkmark")
                                }
                            }
                        }
                    }
                } label: {
                    Image(systemName: "display.2")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(PebbleTheme.textPrimary)
                        .frame(width: 34, height: 34)
                        .background(PebbleTheme.surfaceElevated, in: Circle())
                }
                .menuStyle(.borderlessButton)
                .help("Switch Display")
            }

            // Fullscreen toggle
            Button {
                isFullscreen.toggle()
            } label: {
                Image(systemName: isFullscreen ? "arrow.down.right.and.arrow.up.left" : "arrow.up.left.and.arrow.down.right")
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(PebbleTheme.textPrimary)
                    .frame(width: 34, height: 34)
                    .background(PebbleTheme.surfaceElevated, in: Circle())
            }
            .buttonStyle(.plain)
            .help(isFullscreen ? "Exit Fullscreen" : "Fullscreen")

            // Prominent Smart Autofill CTA
            Button {
                onOpenAutofill()
            } label: {
                HStack(spacing: 6) {
                    Image(systemName: "lock.shield.fill")
                        .font(.system(size: 13, weight: .bold))
                    Text("Autofill")
                        .font(PebbleTheme.captionFont(.bold))
                }
                .foregroundStyle(PebbleTheme.bgPrimary)
                .padding(.horizontal, 14)
                .padding(.vertical, 8)
                .background(PebbleTheme.accent, in: Capsule())
            }
            .buttonStyle(.plain)
            #if os(macOS)
            .keyboardShortcut("l", modifiers: [.command, .shift])
            .help("Smart Autofill (⌘⇧L)")
            #endif
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .background(PebbleTheme.surfaceGlass, in: Capsule())
        .overlay(Capsule().stroke(PebbleTheme.borderSubtle, lineWidth: 1))
        .shadow(color: .black.opacity(0.45), radius: 14, y: 6)
    }

    // MARK: - Coordinate Math

    private func fittedFrameRect(imageSize: CGSize, in containerSize: CGSize) -> CGRect {
        guard imageSize.width > 0, imageSize.height > 0,
              containerSize.width > 0, containerSize.height > 0 else {
            return CGRect(origin: .zero, size: containerSize)
        }
        let scale = min(containerSize.width / imageSize.width, containerSize.height / imageSize.height)
        let width = imageSize.width * scale
        let height = imageSize.height * scale
        let originX = (containerSize.width - width) * 0.5
        let originY = (containerSize.height - height) * 0.5
        return CGRect(x: originX, y: originY, width: width, height: height)
    }

    private func normalizedPoint(for location: CGPoint, in frameRect: CGRect) -> (Double, Double)? {
        guard frameRect.width > 0, frameRect.height > 0 else { return nil }
        let nx = min(max(Double((location.x - frameRect.minX) / frameRect.width), 0.0), 1.0)
        let ny = min(max(Double((location.y - frameRect.minY) / frameRect.height), 0.0), 1.0)
        return (nx, ny)
    }

    private func flashPointer(at point: CGPoint) {
        pointerIndicator = point
        Task { @MainActor in
            try? await Task.sleep(nanoseconds: 280_000_000)
            if !isDragging {
                pointerIndicator = nil
            }
        }
    }
}

// MARK: - Native macOS Mouse & Scroll Bridge

#if os(macOS)
private final class MacPointerNSView: NSView {
    var frameRect: CGRect = .zero
    var onMove: ((Double, Double) -> Void)?
    var onMouseDown: ((String, Double, Double) -> Void)?
    var onMouseUp: ((String, Double, Double) -> Void)?
    var onScroll: ((Double, Double) -> Void)?

    private var trackingArea: NSTrackingArea?

    override var acceptsFirstResponder: Bool { true }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let existing = trackingArea {
            removeTrackingArea(existing)
        }
        let area = NSTrackingArea(
            rect: bounds,
            options: [.mouseMoved, .activeInKeyWindow, .inVisibleRect],
            owner: self,
            userInfo: nil
        )
        addTrackingArea(area)
        trackingArea = area
    }

    private func normalized(from event: NSEvent) -> (Double, Double)? {
        guard frameRect.width > 0, frameRect.height > 0 else { return nil }
        let pt = convert(event.locationInWindow, from: nil)
        // NSView has bottom-left origin; SwiftUI frameRect has top-left origin.
        let topLeftY = bounds.height - pt.y
        let nx = min(max(Double((pt.x - frameRect.minX) / frameRect.width), 0.0), 1.0)
        let ny = min(max(Double((topLeftY - frameRect.minY) / frameRect.height), 0.0), 1.0)
        return (nx, ny)
    }

    override func mouseMoved(with event: NSEvent) {
        if let (nx, ny) = normalized(from: event) {
            onMove?(nx, ny)
        }
    }

    override func mouseDragged(with event: NSEvent) {
        if let (nx, ny) = normalized(from: event) {
            onMove?(nx, ny)
        }
    }

    override func mouseDown(with event: NSEvent) {
        window?.makeFirstResponder(self)
        if let (nx, ny) = normalized(from: event) {
            onMouseDown?("left", nx, ny)
        }
    }

    override func mouseUp(with event: NSEvent) {
        if let (nx, ny) = normalized(from: event) {
            onMouseUp?("left", nx, ny)
        }
    }

    override func rightMouseDown(with event: NSEvent) {
        if let (nx, ny) = normalized(from: event) {
            onMouseDown?("right", nx, ny)
        }
    }

    override func rightMouseUp(with event: NSEvent) {
        if let (nx, ny) = normalized(from: event) {
            onMouseUp?("right", nx, ny)
        }
    }

    override func scrollWheel(with event: NSEvent) {
        onScroll?(Double(event.scrollingDeltaX), Double(event.scrollingDeltaY))
    }
}

private struct MacPointerOverlay: NSViewRepresentable {
    var frameRect: CGRect
    var onMove: (Double, Double) -> Void
    var onMouseDown: (String, Double, Double) -> Void
    var onMouseUp: (String, Double, Double) -> Void
    var onScroll: (Double, Double) -> Void

    func makeNSView(context: Context) -> MacPointerNSView {
        let view = MacPointerNSView()
        view.frameRect = frameRect
        view.onMove = onMove
        view.onMouseDown = onMouseDown
        view.onMouseUp = onMouseUp
        view.onScroll = onScroll
        return view
    }

    func updateNSView(_ nsView: MacPointerNSView, context: Context) {
        nsView.frameRect = frameRect
        nsView.onMove = onMove
        nsView.onMouseDown = onMouseDown
        nsView.onMouseUp = onMouseUp
        nsView.onScroll = onScroll
    }
}
#endif
