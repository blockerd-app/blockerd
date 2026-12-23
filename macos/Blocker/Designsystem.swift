import AppKit
import SwiftUI

// MARK: - Themes (SpeedPulse-inspired palettes)

enum BlockerTheme: String, CaseIterable, Identifiable {
    case aurora, sunset, neon, graphite

    var id: String { rawValue }
    var name: String { rawValue.capitalized }

    var background: [Color] {
        switch self {
        case .aurora:   return [Color(hex: 0x0B1026), Color(hex: 0x131B3F)]
        case .sunset:   return [Color(hex: 0x1F0B1E), Color(hex: 0x3A1030)]
        case .neon:     return [Color(hex: 0x05070D), Color(hex: 0x0A1020)]
        case .graphite: return [Color(hex: 0x101114), Color(hex: 0x1C1E23)]
        }
    }

    var primaryColors: [Color] {
        switch self {
        case .aurora:   return [Color(hex: 0x38BDF8), Color(hex: 0x34D399)]
        case .sunset:   return [Color(hex: 0xFBBF24), Color(hex: 0xFB7185)]
        case .neon:     return [Color(hex: 0x00F5D4), Color(hex: 0x00BBF9)]
        case .graphite: return [Color(hex: 0x9CA3AF), Color(hex: 0xF3F4F6)]
        }
    }

    var secondaryColors: [Color] {
        switch self {
        case .aurora:   return [Color(hex: 0xA78BFA), Color(hex: 0xF472B6)]
        case .sunset:   return [Color(hex: 0xF472B6), Color(hex: 0x8B5CF6)]
        case .neon:     return [Color(hex: 0xF15BB5), Color(hex: 0x9B5DE5)]
        case .graphite: return [Color(hex: 0x6B7280), Color(hex: 0xD1D5DB)]
        }
    }

    var accent: Color { primaryColors.last ?? Theme.teal }
    var accentStart: Color { primaryColors.first ?? Theme.blue }
    var secondaryAccent: Color { secondaryColors.first ?? Theme.violet }

    /// CSS injected into the embedded Dashboard WKWebView so it shares the native glass theme.
    var webThemeCSS: String {
        let solidBg: String
        let accentHex: String
        let accentBg: String
        let allowHex: String
        let allowHover: String
        let allowBg: String
        let allowBorder: String
        let blockHex: String
        let blockHover: String
        let blockBg: String
        let blockBorder: String

        switch self {
        case .aurora:
            solidBg = "#131B3F"
            accentHex = "#38BDF8"
            accentBg = "rgba(56, 189, 248, 0.16)"
            allowHex = "#34D399"
            allowHover = "#6EE7B7"
            allowBg = "rgba(52, 211, 153, 0.16)"
            allowBorder = "rgba(52, 211, 153, 0.34)"
            blockHex = "#FB7185"
            blockHover = "#FDA4AF"
            blockBg = "rgba(251, 113, 133, 0.16)"
            blockBorder = "rgba(251, 113, 133, 0.34)"
        case .sunset:
            solidBg = "#3A1030"
            accentHex = "#FBBF24"
            accentBg = "rgba(251, 191, 36, 0.16)"
            allowHex = "#34D399"
            allowHover = "#6EE7B7"
            allowBg = "rgba(52, 211, 153, 0.16)"
            allowBorder = "rgba(52, 211, 153, 0.34)"
            blockHex = "#FB7185"
            blockHover = "#F472B6"
            blockBg = "rgba(251, 113, 133, 0.18)"
            blockBorder = "rgba(251, 113, 133, 0.36)"
        case .neon:
            solidBg = "#0A1020"
            accentHex = "#00BBF9"
            accentBg = "rgba(0, 187, 249, 0.16)"
            allowHex = "#00F5D4"
            allowHover = "#5EFCE8"
            allowBg = "rgba(0, 245, 212, 0.15)"
            allowBorder = "rgba(0, 245, 212, 0.34)"
            blockHex = "#F15BB5"
            blockHover = "#F78ACA"
            blockBg = "rgba(241, 91, 181, 0.16)"
            blockBorder = "rgba(241, 91, 181, 0.34)"
        case .graphite:
            solidBg = "#1C1E23"
            accentHex = "#D1D5DB"
            accentBg = "rgba(209, 213, 219, 0.14)"
            allowHex = "#34D399"
            allowHover = "#6EE7B7"
            allowBg = "rgba(52, 211, 153, 0.15)"
            allowBorder = "rgba(52, 211, 153, 0.32)"
            blockHex = "#FB7185"
            blockHover = "#FDA4AF"
            blockBg = "rgba(251, 113, 133, 0.15)"
            blockBorder = "rgba(251, 113, 133, 0.32)"
        }

        return """
        :root, [data-theme="dark"], [data-theme="light"] {
          --bg: transparent !important;
          --panel: rgba(255, 255, 255, 0.07) !important;
          --panel-card: rgba(255, 255, 255, 0.055) !important;
          --panel-hover: rgba(255, 255, 255, 0.11) !important;
          --ink: #ffffff !important;
          --ink-secondary: rgba(255, 255, 255, 0.78) !important;
          --muted: rgba(255, 255, 255, 0.52) !important;
          --line: rgba(255, 255, 255, 0.11) !important;
          --line-subtle: rgba(255, 255, 255, 0.06) !important;
          --accent: \(accentHex) !important;
          --accent-bg: \(accentBg) !important;
          --allow: \(allowHex) !important;
          --allow-hover: \(allowHover) !important;
          --allow-bg: \(allowBg) !important;
          --allow-border: \(allowBorder) !important;
          --block: \(blockHex) !important;
          --block-hover: \(blockHover) !important;
          --block-bg: \(blockBg) !important;
          --block-border: \(blockBorder) !important;
          --warning: #FBBF24 !important;
          --warning-bg: rgba(251, 191, 36, 0.16) !important;
          --shadow-xs: none !important;
          --shadow-sm: none !important;
          --shadow-md: 0 8px 24px rgba(0, 0, 0, 0.22) !important;
          --shadow-lg: 0 16px 36px rgba(0, 0, 0, 0.32) !important;
          color-scheme: dark !important;
        }
        html, body {
          background: transparent !important;
          background-color: transparent !important;
        }
        .shell {
          max-width: none !important;
          padding: 0 2px 32px !important;
        }
        .app-header, .main-nav, .panel, .kpi-card {
          backdrop-filter: blur(12px);
          -webkit-backdrop-filter: blur(12px);
        }
        .brand-logo {
          color: #ffffff !important;
        }
        .btn-primary, .btn-resume, .btn-danger, .page-num-btn.current,
        .btn-quick-action.block:hover, .btn-quick-action.allow:hover {
          color: #0b1026 !important;
        }
        .switch-thumb {
          background: #ffffff !important;
        }
        .chart-tooltip, .modal-container, .scope-popover, select option {
          background: \(solidBg) !important;
        }
        .main-nav {
          flex-wrap: nowrap !important;
          gap: clamp(2px, 0.35vw, 5px) !important;
          overflow-x: hidden !important;
        }
        .nav-tab {
          flex: 1 1 auto !important;
          min-width: 0 !important;
          max-width: 220px !important;
          padding: 7px clamp(5px, 0.7vw, 11px) !important;
          gap: clamp(3px, 0.45vw, 6px) !important;
          font-size: clamp(10.5px, 0.95vw, 13px) !important;
          overflow: hidden !important;
        }
        .nav-tab span {
          overflow: hidden !important;
          text-overflow: ellipsis !important;
        }
        .nav-tab-icon {
          flex-shrink: 0 !important;
          width: clamp(13px, 1.15vw, 15px) !important;
          height: clamp(13px, 1.15vw, 15px) !important;
        }
        .nav-pro-tag {
          display: none !important;
        }
        .table-toolbar {
          background: rgba(255, 255, 255, 0.04) !important;
          border-bottom: 1px solid rgba(255, 255, 255, 0.11) !important;
          padding: 12px 16px !important;
        }
        .table-responsive {
          background: transparent !important;
          border: 1px solid rgba(255, 255, 255, 0.11) !important;
          border-top: none !important;
          border-radius: 0 0 12px 12px !important;
        }
        .modern-table {
          background: transparent !important;
          border: none !important;
          box-shadow: none !important;
        }
        .modern-table th {
          padding: 10px 14px !important;
          white-space: nowrap !important;
        }
        .modern-table td {
          padding: 10px 14px !important;
          vertical-align: middle !important;
        }
        .modern-table tbody tr:last-child td {
          border-bottom: none !important;
        }
        .cell-domain code {
          background: transparent !important;
          border: none !important;
          padding: 0 !important;
          font-size: 12.5px !important;
        }
        .cell-client .client-pill, .qtype-badge, .btn-icon-table, .num, .status-forwarded {
          white-space: nowrap !important;
        }
        .status-forwarded {
          flex-wrap: nowrap !important;
        }
        .upstream-label {
          max-width: 165px !important;
          color: rgba(255, 255, 255, 0.52) !important;
        }
        .btn-icon-table {
          border-radius: 999px !important;
          padding: 4px 10px !important;
        }
        ::-webkit-scrollbar { width: 6px; height: 6px; }
        ::-webkit-scrollbar-track { background: transparent; }
        ::-webkit-scrollbar-thumb { background: rgba(255, 255, 255, 0.18); border-radius: 999px; }
        ::-webkit-scrollbar-thumb:hover { background: \(accentHex); }
        """
    }
}

private struct BlockerThemeKey: EnvironmentKey {
    static let defaultValue: BlockerTheme = .aurora
}

extension EnvironmentValues {
    var blockerTheme: BlockerTheme {
        get { self[BlockerThemeKey.self] }
        set { self[BlockerThemeKey.self] = newValue }
    }
}

enum Theme {
    static let teal = Color(hex: 0x34D399)
    static let blue = Color(hex: 0x38BDF8)
    static let coral = Color(hex: 0xFB7185)
    static let amber = Color(hex: 0xFBBF24)
    static let violet = Color(hex: 0xA78BFA)

    static let bgTop = Color(hex: 0x0B1026)
    static let bgBottom = Color(hex: 0x131B3F)

    static let cardRadius: CGFloat = 16
    static let controlRadius: CGFloat = 10
}

extension Color {
    init(hex: UInt32, opacity: Double = 1) {
        self.init(.sRGB,
                  red: Double((hex >> 16) & 0xFF) / 255,
                  green: Double((hex >> 8) & 0xFF) / 255,
                  blue: Double(hex & 0xFF) / 255,
                  opacity: opacity)
    }
}

// MARK: - Window + Animated Ambient Background

/// Gently drifting luminous orbs over a deep theme gradient (SpeedPulse look).
struct AnimatedBackground: View {
    var theme: BlockerTheme = .aurora

    var body: some View {
        TimelineView(.animation(minimumInterval: 1.0 / 24.0)) { timeline in
            let t = timeline.date.timeIntervalSinceReferenceDate
            ZStack {
                LinearGradient(colors: theme.background, startPoint: .top, endPoint: .bottom)
                Circle()
                    .fill((theme.primaryColors.first ?? Theme.blue).opacity(0.28))
                    .frame(width: 440)
                    .blur(radius: 110)
                    .offset(x: sin(t / 6) * 160, y: cos(t / 7) * 200 - 120)
                Circle()
                    .fill((theme.secondaryColors.last ?? Theme.violet).opacity(0.24))
                    .frame(width: 400)
                    .blur(radius: 110)
                    .offset(x: cos(t / 8) * 180, y: sin(t / 5) * 220 + 160)
            }
            .drawingGroup()
        }
        .allowsHitTesting(false)
        .ignoresSafeArea()
    }
}

/// Alias kept for any callers referencing AppBackground.
struct AppBackground: View {
    @Environment(\.blockerTheme) private var theme
    var body: some View {
        AnimatedBackground(theme: theme)
    }
}

/// Makes the title bar fully transparent so the background runs seamlessly behind the traffic lights.
struct WindowStyler: NSViewRepresentable {
    func makeNSView(context _: Context) -> NSView {
        let v = NSView()
        DispatchQueue.main.async {
            guard let w = v.window else { return }
            w.titlebarAppearsTransparent = true
            w.titleVisibility = .hidden
            w.toolbar = nil
            w.styleMask.insert(.fullSizeContentView)
            w.isMovableByWindowBackground = true
            w.titlebarSeparatorStyle = .none
        }
        return v
    }

    func updateNSView(_: NSView, context _: Context) {}
}

/// Vertical divider that fades out at both ends and glows in the middle.
struct ShinyEdge: View {
    let tint: Color

    var body: some View {
        ZStack(alignment: .trailing) {
            LinearGradient(stops: [
                .init(color: .clear, location: 0.0),
                .init(color: tint.opacity(0.05), location: 0.25),
                .init(color: tint.opacity(0.16), location: 0.5),
                .init(color: tint.opacity(0.05), location: 0.75),
                .init(color: .clear, location: 1.0),
            ], startPoint: .top, endPoint: .bottom)
                .frame(width: 8)
                .blur(radius: 6)

            LinearGradient(stops: [
                .init(color: .clear, location: 0.0),
                .init(color: .white.opacity(0.04), location: 0.2),
                .init(color: .white.opacity(0.20), location: 0.5),
                .init(color: .white.opacity(0.04), location: 0.8),
                .init(color: .clear, location: 1.0),
            ], startPoint: .top, endPoint: .bottom)
                .frame(width: 1)
        }
        .allowsHitTesting(false)
    }
}

// MARK: - Glass Surface (SpeedPulse translucent card style)

struct GlassSurface: ViewModifier {
    var radius: CGFloat = Theme.cardRadius
    var stroke: [Color]?
    var concentric: Bool = false

    @ViewBuilder
    func body(content: Content) -> some View {
        let strokeStyle: AnyShapeStyle = stroke.map {
            AnyShapeStyle(LinearGradient(colors: $0, startPoint: .topLeading, endPoint: .bottomTrailing))
        } ?? AnyShapeStyle(Color.white.opacity(0.10))
        let lineWidth: CGFloat = stroke == nil ? 1 : 1.5

        if concentric, #available(macOS 26.0, *) {
            let shape = ConcentricRectangle(corners: .concentric(minimum: .fixed(radius)), isUniform: true)
            content
                .background(.white.opacity(0.07), in: shape)
                .overlay {
                    shape
                        .stroke(strokeStyle, lineWidth: lineWidth)
                        .allowsHitTesting(false)
                }
        } else {
            let shape = RoundedRectangle(cornerRadius: radius, style: .continuous)
            content
                .background(.white.opacity(0.07), in: shape)
                .overlay {
                    shape
                        .strokeBorder(strokeStyle, lineWidth: lineWidth)
                        .allowsHitTesting(false)
                }
        }
    }
}

extension View {
    func glassCard(radius: CGFloat = Theme.cardRadius, stroke: [Color]? = nil, concentric: Bool = false) -> some View {
        modifier(GlassSurface(radius: radius, stroke: stroke, concentric: concentric))
    }

    func glassSurface(radius: CGFloat = Theme.cardRadius, tint: Color? = nil, concentric: Bool = false) -> some View {
        let stroke = tint.map { [$0.opacity(0.65), $0.opacity(0.25)] }
        return modifier(GlassSurface(radius: radius, stroke: stroke, concentric: concentric))
    }

    /// Clips and optionally frames a view using macOS 26+ concentric window corners when available.
    @ViewBuilder
    func concentricClip(minimumRadius: CGFloat = 10, borderOpacity: Double = 0.10) -> some View {
        if #available(macOS 26.0, *) {
            let shape = ConcentricRectangle(corners: .concentric(minimum: .fixed(minimumRadius)), isUniform: true)
            self
                .clipShape(shape)
                .overlay {
                    if borderOpacity > 0 {
                        shape
                            .stroke(Color.white.opacity(borderOpacity), lineWidth: 1)
                            .allowsHitTesting(false)
                    }
                }
        } else {
            let shape = RoundedRectangle(cornerRadius: minimumRadius, style: .continuous)
            self
                .clipShape(shape)
                .overlay {
                    if borderOpacity > 0 {
                        shape
                            .strokeBorder(Color.white.opacity(borderOpacity), lineWidth: 1)
                            .allowsHitTesting(false)
                    }
                }
        }
    }

    /// Hides the system focus ring where the OS supports it (macOS 14+).
    @ViewBuilder func noFocusRing() -> some View {
        if #available(macOS 14.0, *) {
            focusEffectDisabled()
        } else {
            self
        }
    }
}

// MARK: - Responsive ScrollView & Flow Layout

/// Modern thin, translucent floating overlay scrollbar that never draws an opaque track
/// and stays sleek even when an external mouse forces legacy scrollers on macOS.
private final class ThinTranslucentScroller: NSScroller {
    var tintColor: NSColor = .white
    private var isHovered = false
    private var tracking: NSTrackingArea?

    override class var isCompatibleWithOverlayScrollers: Bool { true }

    override class func scrollerWidth(for _: NSControl.ControlSize, scrollerStyle _: NSScroller.Style) -> CGFloat {
        10
    }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let tracking { removeTrackingArea(tracking) }
        let area = NSTrackingArea(
            rect: bounds,
            options: [.mouseEnteredAndExited, .activeInKeyWindow, .inVisibleRect],
            owner: self,
            userInfo: nil
        )
        addTrackingArea(area)
        tracking = area
    }

    override func mouseEntered(with event: NSEvent) {
        super.mouseEntered(with: event)
        isHovered = true
        needsDisplay = true
    }

    override func mouseExited(with event: NSEvent) {
        super.mouseExited(with: event)
        isHovered = false
        needsDisplay = true
    }

    override func drawKnobSlot(in _: NSRect, highlight _: Bool) {
        // Completely transparent track — no opaque gutter.
    }

    override func drawKnob() {
        let knob = rect(for: .knob)
        guard knob.height > 4, knob.width > 2 else { return }

        let targetWidth: CGFloat = isHovered ? 6.0 : 4.5
        let rightMargin: CGFloat = 2.0
        let pillRect = NSRect(
            x: knob.maxX - targetWidth - rightMargin,
            y: knob.minY + 3,
            width: targetWidth,
            height: max(18, knob.height - 6)
        )

        let radius = pillRect.width / 2
        let path = NSBezierPath(roundedRect: pillRect, xRadius: radius, yRadius: radius)

        // Blend subtle theme accent into translucent frosted white glass
        let base = NSColor.white.blended(withFraction: 0.25, of: tintColor) ?? NSColor.white
        base.withAlphaComponent(isHovered ? 0.52 : 0.28).setFill()
        path.fill()

        NSColor.white.withAlphaComponent(isHovered ? 0.30 : 0.16).setStroke()
        path.lineWidth = 0.5
        path.stroke()
    }
}

/// Zero-hit-test helper embedded inside `SleekScrollView` to attach `ThinTranslucentScroller`
/// to SwiftUI's native `NSScrollView` without wrapping or interfering with layout/focus.
private struct ThinScrollerConfigurator: NSViewRepresentable {
    var tint: Color

    func makeNSView(context: Context) -> ProbeView {
        let v = ProbeView()
        v.tint = NSColor(tint)
        return v
    }

    func updateNSView(_ nsView: ProbeView, context _: Context) {
        nsView.tint = NSColor(tint)
        nsView.configureIfNeeded()
    }

    final class ProbeView: NSView {
        var tint: NSColor = .white
        private var styleObserver: NSObjectProtocol?

        override func hitTest(_: NSPoint) -> NSView? { nil }

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            installObserverIfNeeded()
            DispatchQueue.main.async { [weak self] in self?.configureIfNeeded() }
        }

        override func viewDidMoveToSuperview() {
            super.viewDidMoveToSuperview()
            DispatchQueue.main.async { [weak self] in self?.configureIfNeeded() }
        }

        deinit {
            if let styleObserver {
                NotificationCenter.default.removeObserver(styleObserver)
            }
        }

        private func installObserverIfNeeded() {
            guard styleObserver == nil else { return }
            styleObserver = NotificationCenter.default.addObserver(
                forName: NSScroller.preferredScrollerStyleDidChangeNotification,
                object: nil,
                queue: .main
            ) { [weak self] _ in
                self?.configureIfNeeded()
            }
        }

        func configureIfNeeded() {
            guard let sv = enclosingScrollView else { return }
            if sv.scrollerStyle != .overlay {
                sv.scrollerStyle = .overlay
            }
            sv.autohidesScrollers = true
            sv.drawsBackground = false

            if let existing = sv.verticalScroller as? ThinTranslucentScroller {
                existing.tintColor = tint
                existing.needsDisplay = true
            } else {
                let scroller = ThinTranslucentScroller()
                scroller.tintColor = tint
                sv.verticalScroller = scroller
            }
        }
    }
}

/// Clean, full-width responsive ScrollView with a thin translucent floating scrollbar
/// that never interferes with hit-testing, text-field focus, or dynamic window resizing.
struct SleekScrollView<Content: View>: View {
    var tint: Color = .white
    var leadingPadding: CGFloat = 20
    var trailingPadding: CGFloat = 14
    @ViewBuilder var content: () -> Content

    var body: some View {
        ScrollView {
            content()
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.top, 4)
                .padding(.bottom, 20)
                .padding(.leading, leadingPadding)
                .padding(.trailing, trailingPadding)
                .background(ThinScrollerConfigurator(tint: tint))
        }
        .scrollIndicators(.automatic)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}

/// Wrapping horizontal layout for pill buttons and chips so rows adapt to any window width.
struct FlowLayout: Layout {
    var spacing: CGFloat = 8
    var rowSpacing: CGFloat = 8

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache _: inout ()) -> CGSize {
        let maxWidth = proposal.width ?? .infinity
        var x: CGFloat = 0
        var y: CGFloat = 0
        var rowHeight: CGFloat = 0
        var usedWidth: CGFloat = 0

        for sub in subviews {
            let size = sub.sizeThatFits(.unspecified)
            if x > 0, x + size.width > maxWidth {
                x = 0
                y += rowHeight + rowSpacing
                rowHeight = 0
            }
            x += size.width + spacing
            usedWidth = max(usedWidth, x - spacing)
            rowHeight = max(rowHeight, size.height)
        }
        return CGSize(width: proposal.width ?? usedWidth, height: y + rowHeight)
    }

    func placeSubviews(in bounds: CGRect, proposal _: ProposedViewSize, subviews: Subviews, cache _: inout ()) {
        var x = bounds.minX
        var y = bounds.minY
        var rowHeight: CGFloat = 0

        for sub in subviews {
            let size = sub.sizeThatFits(.unspecified)
            if x > bounds.minX, x + size.width > bounds.maxX {
                x = bounds.minX
                y += rowHeight + rowSpacing
                rowHeight = 0
            }
            sub.place(at: CGPoint(x: x, y: y), proposal: ProposedViewSize(size))
            x += size.width + spacing
            rowHeight = max(rowHeight, size.height)
        }
    }
}

// MARK: - Cards & Indicators

struct PulsingDot: View {
    let active: Bool
    var color: Color = Theme.teal
    @State private var dim = false

    var body: some View {
        Circle()
            .fill(active ? color : Color.white.opacity(0.35))
            .frame(width: 7, height: 7)
            .shadow(color: active ? color.opacity(0.8) : .clear, radius: 4)
            .opacity(active && dim ? 0.35 : 1)
            .animation(active ? .easeInOut(duration: 1.0).repeatForever(autoreverses: true) : .default, value: dim)
            .onAppear { dim = true }
    }
}

struct ModernCard<Content: View>: View {
    let title: String
    let systemImage: String?
    let badgeColor: Color
    var strokeColors: [Color]?
    var fillHeight: Bool
    let content: Content

    init(title: String,
         systemImage: String? = nil,
         badgeColor: Color = Theme.teal,
         strokeColors: [Color]? = nil,
         fillHeight: Bool = false,
         @ViewBuilder content: () -> Content)
    {
        self.title = title
        self.systemImage = systemImage
        self.badgeColor = badgeColor
        self.strokeColors = strokeColors
        self.fillHeight = fillHeight
        self.content = content()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 10) {
                if let systemImage {
                    Image(systemName: systemImage)
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(badgeColor)
                        .frame(width: 28, height: 28)
                        .background(badgeColor.opacity(0.15),
                                    in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                }
                Text(title)
                    .font(.system(size: 15, weight: .semibold, design: .rounded))
                    .foregroundStyle(.white)
                Spacer(minLength: 0)
            }
            content
        }
        .padding(18)
        .frame(maxWidth: .infinity, maxHeight: fillHeight ? .infinity : nil, alignment: .topLeading)
        .glassCard(stroke: strokeColors)
    }
}

// MARK: - Buttons

struct PressableStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .contentShape(Rectangle())
            .scaleEffect(configuration.isPressed ? 0.96 : 1)
            .animation(.spring(response: 0.25, dampingFraction: 0.7), value: configuration.isPressed)
    }
}

enum ModernButtonSize {
    case small, regular, large

    var fontSize: CGFloat {
        switch self {
        case .small: return 12
        case .regular: return 13
        case .large: return 15
        }
    }

    var fontWeight: Font.Weight { .semibold }

    var horizontalPadding: CGFloat {
        switch self {
        case .small: return 13
        case .regular: return 16
        case .large: return 22
        }
    }

    var verticalPadding: CGFloat {
        switch self {
        case .small: return 6
        case .regular: return 8
        case .large: return 11
        }
    }

    var cornerRadius: CGFloat {
        switch self {
        case .small: return 9
        case .regular: return 11
        case .large: return 13
        }
    }

    var font: Font { .system(size: fontSize, weight: fontWeight) }
    var horizontal: CGFloat { horizontalPadding }
    var vertical: CGFloat { verticalPadding }
}

/// Filled luminous gradient pill/rounded button.
struct ModernPrimaryButtonStyle: ButtonStyle {
    var color: Color = Theme.teal
    var size: ModernButtonSize = .regular

    func makeBody(configuration: Configuration) -> some View {
        PrimaryButtonBody(configuration: configuration, color: color, size: size)
    }

    private struct PrimaryButtonBody: View {
        let configuration: ButtonStyle.Configuration
        let color: Color
        let size: ModernButtonSize
        @State private var hover = false
        @Environment(\.isEnabled) private var enabled

        var body: some View {
            let shape = Capsule()
            configuration.label
                .font(size.font)
                .foregroundStyle(Color.white)
                .padding(.horizontal, size.horizontal)
                .padding(.vertical, size.vertical)
                .background(
                    LinearGradient(colors: [color.opacity(hover ? 1.0 : 0.92), color.opacity(0.72)],
                                   startPoint: .topLeading, endPoint: .bottomTrailing),
                    in: shape
                )
                .overlay(shape.strokeBorder(Color.white.opacity(0.26), lineWidth: 1))
                .shadow(color: color.opacity(hover ? 0.50 : 0.28), radius: hover ? 12 : 7, y: 3)
                .scaleEffect(configuration.isPressed ? 0.96 : 1)
                .opacity(enabled ? 1 : 0.45)
                .onHover { hover = $0 }
                .animation(.easeOut(duration: 0.15), value: hover)
                .animation(.spring(response: 0.25, dampingFraction: 0.7), value: configuration.isPressed)
        }
    }
}

/// Translucent SpeedPulse-style capsule button.
struct ModernSecondaryButtonStyle: ButtonStyle {
    var size: ModernButtonSize = .regular
    var tint: Color = .white

    func makeBody(configuration: Configuration) -> some View {
        SecondaryButtonBody(configuration: configuration, size: size, tint: tint)
    }

    private struct SecondaryButtonBody: View {
        let configuration: ButtonStyle.Configuration
        let size: ModernButtonSize
        let tint: Color
        @State private var hover = false
        @Environment(\.isEnabled) private var enabled

        var body: some View {
            let shape = Capsule()
            configuration.label
                .font(size.font)
                .foregroundStyle(tint == .white ? Color.white.opacity(0.9) : tint)
                .padding(.horizontal, size.horizontal)
                .padding(.vertical, size.vertical)
                .background(Color.white.opacity(hover ? 0.16 : 0.10), in: shape)
                .overlay(shape.strokeBorder(Color.white.opacity(hover ? 0.22 : 0.12), lineWidth: 1))
                .scaleEffect(configuration.isPressed ? 0.96 : 1)
                .opacity(enabled ? 1 : 0.45)
                .onHover { hover = $0 }
                .animation(.easeOut(duration: 0.15), value: hover)
                .animation(.spring(response: 0.25, dampingFraction: 0.7), value: configuration.isPressed)
        }
    }
}

/// Capsule chip for quick-pause and filter controls.
struct ModernPillButtonStyle: ButtonStyle {
    var selected = false
    var color: Color = Theme.teal

    func makeBody(configuration: Configuration) -> some View {
        PillButtonBody(configuration: configuration, selected: selected, color: color)
    }

    private struct PillButtonBody: View {
        let configuration: ButtonStyle.Configuration
        let selected: Bool
        let color: Color
        @State private var hover = false

        var body: some View {
            configuration.label
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(selected ? Color.white : Color.white.opacity(hover ? 0.92 : 0.65))
                .padding(.horizontal, 13)
                .padding(.vertical, 6)
                .background(selected ? color.opacity(0.28) : Color.white.opacity(hover ? 0.12 : 0.07),
                            in: Capsule())
                .overlay(Capsule().strokeBorder(selected ? color.opacity(0.8) : Color.white.opacity(0.10),
                                                lineWidth: 1))
                .scaleEffect(configuration.isPressed ? 0.96 : 1)
                .onHover { hover = $0 }
                .animation(.easeOut(duration: 0.12), value: hover)
                .animation(.easeOut(duration: 0.12), value: selected)
        }
    }
}

// MARK: - Inputs

struct GlassTextField: View {
    let title: String
    @Binding var text: String
    var systemImage: String?
    var isSecure = false
    @FocusState private var focused: Bool
    @Environment(\.blockerTheme) private var theme

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: Theme.controlRadius, style: .continuous)
        HStack(spacing: 8) {
            if let systemImage {
                Image(systemName: systemImage)
                    .font(.system(size: 13))
                    .foregroundStyle(focused ? theme.accent : Color.white.opacity(0.45))
                    .frame(width: 16)
            }
            if isSecure {
                SecureField(title, text: $text)
                    .textFieldStyle(.plain)
                    .focused($focused)
                    .noFocusRing()
            } else {
                TextField(title, text: $text)
                    .textFieldStyle(.plain)
                    .focused($focused)
                    .noFocusRing()
            }
            if !text.isEmpty, !isSecure {
                Button {
                    text = ""
                } label: {
                    Image(systemName: "xmark.circle.fill").foregroundStyle(.white.opacity(0.45))
                }
                .buttonStyle(.plain)
            }
        }
        .font(.system(size: 13))
        .foregroundStyle(.white)
        .padding(.horizontal, 12)
        .padding(.vertical, 9)
        .background(Color.black.opacity(0.22), in: shape)
        .overlay(shape.strokeBorder(focused ? theme.accent.opacity(0.85) : Color.white.opacity(0.12),
                                    lineWidth: focused ? 1.5 : 1))
        .shadow(color: focused ? theme.accent.opacity(0.25) : .clear, radius: 7)
        .animation(.easeOut(duration: 0.15), value: focused)
    }
}

// MARK: - Toggles

struct ModernSwitchStyle: ToggleStyle {
    var color: Color = Theme.teal
    @Environment(\.isEnabled) private var enabled

    func makeBody(configuration: Configuration) -> some View {
        HStack {
            configuration.label
            Spacer(minLength: 12)
            Button {
                if enabled {
                    configuration.isOn.toggle()
                }
            } label: {
                ZStack(alignment: configuration.isOn ? .trailing : .leading) {
                    Capsule()
                        .fill(configuration.isOn
                            ? LinearGradient(colors: [color, color.opacity(0.72)], startPoint: .top, endPoint: .bottom)
                            : LinearGradient(colors: [Color.white.opacity(0.16), Color.white.opacity(0.08)],
                                             startPoint: .top, endPoint: .bottom))
                        .overlay(Capsule().strokeBorder(Color.white.opacity(0.18), lineWidth: 1))
                        .shadow(color: configuration.isOn ? color.opacity(0.45) : .clear, radius: 6)
                    Circle()
                        .fill(Color.white)
                        .shadow(color: .black.opacity(0.3), radius: 2, y: 1)
                        .padding(3)
                }
                .frame(width: 44, height: 26)
                .contentShape(Capsule())
                .animation(.spring(response: 0.25, dampingFraction: 0.8), value: configuration.isOn)
            }
            .buttonStyle(.plain)
            .disabled(!enabled)
        }
        .opacity(enabled ? 1 : 0.45)
    }
}

struct ModernCheckboxStyle: ToggleStyle {
    var color: Color = Theme.teal
    @Environment(\.isEnabled) private var enabled

    func makeBody(configuration: Configuration) -> some View {
        Button {
            if enabled {
                configuration.isOn.toggle()
            }
        } label: {
            HStack(alignment: .top, spacing: 10) {
                let box = RoundedRectangle(cornerRadius: 6, style: .continuous)
                ZStack {
                    box.fill(configuration.isOn ? color : Color.white.opacity(0.08))
                    box.strokeBorder(configuration.isOn ? color : Color.white.opacity(0.25), lineWidth: 1)
                    if configuration.isOn {
                        Image(systemName: "checkmark")
                            .font(.system(size: 11, weight: .bold))
                            .foregroundStyle(Color.white)
                    }
                }
                .frame(width: 20, height: 20)
                .shadow(color: configuration.isOn ? color.opacity(0.4) : .clear, radius: 5)
                .animation(.easeOut(duration: 0.12), value: configuration.isOn)

                configuration.label
                Spacer(minLength: 0)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!enabled)
        .opacity(enabled ? 1 : 0.45)
    }
}

// MARK: - Badges

struct StatusBadge: View {
    let text: String
    var color: Color = Theme.teal
    var showsDot = true

    var body: some View {
        HStack(spacing: 6) {
            if showsDot {
                Circle().fill(color).frame(width: 6, height: 6)
                    .shadow(color: color.opacity(0.8), radius: 3)
            }
            Text(text.uppercased())
                .font(.system(size: 10, weight: .bold))
                .tracking(0.6)
        }
        .foregroundStyle(color)
        .padding(.horizontal, 10)
        .padding(.vertical, 4)
        .background(color.opacity(0.16), in: Capsule())
        .overlay(Capsule().strokeBorder(color.opacity(0.35), lineWidth: 1))
    }
}

// MARK: - Sidebar Row (SpeedPulse minimalist translucent pill)

struct SidebarRow: View {
    let title: String
    let systemImage: String
    var badge: Int?
    let selected: Bool
    @State private var hover = false

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 12, style: .continuous)
        HStack(spacing: 12) {
            Image(systemName: systemImage)
                .font(.system(size: 14, weight: .medium))
                .frame(width: 22)
            Text(title)
                .font(.system(size: 14, weight: .medium))
            Spacer(minLength: 4)
            if let badge, badge > 0 {
                Text("\(badge)")
                    .font(.system(size: 10.5, weight: .semibold))
                    .foregroundStyle(selected ? .white : .white.opacity(0.6))
                    .padding(.horizontal, 7)
                    .padding(.vertical, 2)
                    .background(.white.opacity(selected ? 0.18 : 0.10), in: Capsule())
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .background {
            if selected {
                shape.fill(.white.opacity(0.13))
            } else if hover {
                shape.fill(.white.opacity(0.06))
            }
        }
        .foregroundStyle(selected ? .white : .white.opacity(hover ? 0.85 : 0.60))
        .contentShape(shape)
        .onHover { hover = $0 }
        .animation(.smooth(duration: 0.2), value: hover)
        .animation(.smooth(duration: 0.25), value: selected)
    }
}

// MARK: - Theme Card (SpeedPulse-style preview swatch)

/// Lays children out in equal-width columns that always fill the row. The column
/// count is the largest one that fits `minItemWidth` and divides the item count,
/// so 4 items become 4 or 2 columns, never 3 + 1.
struct EvenGrid: Layout {
    var minItemWidth: CGFloat = 120
    var spacing: CGFloat = 12

    private func columns(width: CGFloat, count: Int) -> Int {
        guard count > 0 else { return 1 }
        let fit = max(1, min(count, Int((width + spacing) / (minItemWidth + spacing))))
        return (1...fit).reversed().first { count % $0 == 0 } ?? 1
    }

    private func metrics(_ subviews: Subviews, width: CGFloat) -> (cols: Int, cell: CGFloat, rowHeight: CGFloat) {
        let cols = columns(width: width, count: subviews.count)
        let cell = max((width - spacing * CGFloat(cols - 1)) / CGFloat(cols), 0)
        let rowHeight = subviews.map { $0.sizeThatFits(.init(width: cell, height: nil)).height }.max() ?? 0
        return (cols, cell, rowHeight)
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? (minItemWidth * CGFloat(subviews.count) + spacing * CGFloat(max(subviews.count - 1, 0)))
        let m = metrics(subviews, width: width)
        let rows = (subviews.count + m.cols - 1) / max(m.cols, 1)
        return CGSize(width: width, height: CGFloat(rows) * m.rowHeight + CGFloat(max(rows - 1, 0)) * spacing)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let m = metrics(subviews, width: bounds.width)
        for (i, sub) in subviews.enumerated() {
            let col = i % m.cols, row = i / m.cols
            sub.place(at: CGPoint(x: bounds.minX + CGFloat(col) * (m.cell + spacing),
                                  y: bounds.minY + CGFloat(row) * (m.rowHeight + spacing)),
                      anchor: .topLeading,
                      proposal: .init(width: m.cell, height: m.rowHeight))
        }
    }
}

struct ThemePreviewCard: View {
    let theme: BlockerTheme
    let selected: Bool
    @State private var hover = false

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 12, style: .continuous)
        VStack(alignment: .leading, spacing: 10) {
            ZStack {
                LinearGradient(colors: theme.background, startPoint: .top, endPoint: .bottom)
                Circle()
                    .fill((theme.primaryColors.first ?? Theme.blue).opacity(0.55))
                    .frame(width: 64)
                    .blur(radius: 18)
                    .offset(x: -28, y: -8)
                Circle()
                    .fill((theme.secondaryColors.last ?? Theme.violet).opacity(0.55))
                    .frame(width: 64)
                    .blur(radius: 18)
                    .offset(x: 28, y: 10)
                Image(systemName: "shield.lefthalf.filled")
                    .font(.system(size: 26, weight: .semibold))
                    .foregroundStyle(LinearGradient(colors: theme.primaryColors, startPoint: .topLeading, endPoint: .bottomTrailing))
            }
            .frame(maxWidth: .infinity)
            .frame(height: 76)
            .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
            .allowsHitTesting(false)

            HStack {
                Text(theme.name)
                    .font(.system(size: 13, weight: .semibold, design: .rounded))
                    .foregroundStyle(.white)
                    .lineLimit(1)
                Spacer(minLength: 4)
                if selected {
                    Image(systemName: "checkmark.circle.fill")
                        .font(.system(size: 14))
                        .foregroundStyle(LinearGradient(colors: theme.primaryColors, startPoint: .topLeading, endPoint: .bottomTrailing))
                        .transition(.scale.combined(with: .opacity))
                }
            }
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(hover && !selected ? Color.white.opacity(0.05) : Color.clear, in: shape)
        .glassCard(radius: 12, stroke: selected ? theme.primaryColors : nil)
        .contentShape(shape)
        .onHover { hover = $0 }
        .animation(.easeOut(duration: 0.14), value: hover)
    }
}
