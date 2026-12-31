import SwiftUI
import WebKit

// MARK: - Additional Button Styles

struct ModernTonalButtonStyle: ButtonStyle {
    @Environment(\.isEnabled) private var isEnabled: Bool
    var color: Color = .accentColor
    var size: ModernButtonSize = .regular
    var cornerRadius: CGFloat? = nil

    private var effectiveRadius: CGFloat {
        cornerRadius ?? size.cornerRadius
    }

    func makeBody(configuration: Configuration) -> some View {
        ButtonBody(configuration: configuration, color: color, size: size, effectiveRadius: effectiveRadius, isEnabled: isEnabled)
    }

    private struct ButtonBody: View {
        let configuration: Configuration
        let color: Color
        let size: ModernButtonSize
        let effectiveRadius: CGFloat
        let isEnabled: Bool
        @State private var isHovered: Bool = false

        var body: some View {
            configuration.label
                .font(.system(size: size.fontSize, weight: size.fontWeight))
                .foregroundStyle(color)
                .padding(.horizontal, size.horizontalPadding)
                .padding(.vertical, size.verticalPadding)
                .background(
                    RoundedRectangle(cornerRadius: effectiveRadius, style: .continuous)
                        .fill(color.opacity(configuration.isPressed ? 0.24 : (isHovered ? 0.18 : 0.10)))
                )
                .overlay(
                    RoundedRectangle(cornerRadius: effectiveRadius, style: .continuous)
                        .stroke(color.opacity(configuration.isPressed ? 0.4 : (isHovered ? 0.28 : 0.16)), lineWidth: 1)
                )
                .scaleEffect(configuration.isPressed && isEnabled ? 0.97 : (isHovered && isEnabled ? 1.01 : 1.0))
                .opacity(isEnabled ? 1.0 : 0.45)
                .onHover { isHovered = $0 }
                .animation(.spring(response: 0.22, dampingFraction: 0.7), value: configuration.isPressed)
                .animation(.easeInOut(duration: 0.15), value: isHovered)
        }
    }
}

struct ModernOutlinedButtonStyle: ButtonStyle {
    @Environment(\.isEnabled) private var isEnabled: Bool
    var color: Color = .primary
    var size: ModernButtonSize = .regular
    var cornerRadius: CGFloat? = nil

    private var effectiveRadius: CGFloat {
        cornerRadius ?? size.cornerRadius
    }

    func makeBody(configuration: Configuration) -> some View {
        ButtonBody(configuration: configuration, color: color, size: size, effectiveRadius: effectiveRadius, isEnabled: isEnabled)
    }

    private struct ButtonBody: View {
        let configuration: Configuration
        let color: Color
        let size: ModernButtonSize
        let effectiveRadius: CGFloat
        let isEnabled: Bool
        @State private var isHovered: Bool = false

        var body: some View {
            configuration.label
                .font(.system(size: size.fontSize, weight: size.fontWeight))
                .foregroundStyle(color)
                .padding(.horizontal, size.horizontalPadding)
                .padding(.vertical, size.verticalPadding)
                .background(
                    RoundedRectangle(cornerRadius: effectiveRadius, style: .continuous)
                        .fill(color.opacity(configuration.isPressed ? 0.14 : (isHovered ? 0.08 : 0.03)))
                )
                .overlay(
                    RoundedRectangle(cornerRadius: effectiveRadius, style: .continuous)
                        .stroke(color.opacity(configuration.isPressed ? 0.4 : (isHovered ? 0.25 : 0.15)), lineWidth: 1)
                )
                .scaleEffect(configuration.isPressed && isEnabled ? 0.97 : (isHovered && isEnabled ? 1.01 : 1.0))
                .opacity(isEnabled ? 1.0 : 0.45)
                .onHover { isHovered = $0 }
                .animation(.spring(response: 0.22, dampingFraction: 0.7), value: configuration.isPressed)
                .animation(.easeInOut(duration: 0.15), value: isHovered)
        }
    }
}

struct ModernChipButtonStyle: ButtonStyle {
    @Environment(\.isEnabled) private var isEnabled: Bool
    var isSelected: Bool = false
    var activeColor: Color = .accentColor

    func makeBody(configuration: Configuration) -> some View {
        ButtonBody(configuration: configuration, isSelected: isSelected, activeColor: activeColor, isEnabled: isEnabled)
    }

    private struct ButtonBody: View {
        let configuration: Configuration
        let isSelected: Bool
        let activeColor: Color
        let isEnabled: Bool
        @State private var isHovered: Bool = false

        var body: some View {
            configuration.label
                .font(.system(size: 11, weight: isSelected ? .bold : .medium))
                .foregroundStyle(isSelected ? Color.white : Color.primary.opacity(isHovered ? 1.0 : 0.8))
                .padding(.horizontal, 11)
                .padding(.vertical, 5.5)
                .background(
                    Capsule()
                        .fill(
                            isSelected
                                ? LinearGradient(
                                    colors: [activeColor, activeColor.opacity(0.88)],
                                    startPoint: .topLeading,
                                    endPoint: .bottomTrailing
                                )
                                : LinearGradient(
                                    colors: [
                                        Color.primary.opacity(isHovered ? 0.10 : 0.05),
                                        Color.primary.opacity(isHovered ? 0.08 : 0.03),
                                    ],
                                    startPoint: .top,
                                    endPoint: .bottom
                                )
                        )
                        .shadow(
                            color: isSelected && isEnabled ? activeColor.opacity(isHovered ? 0.4 : 0.25) : .clear,
                            radius: isSelected ? (isHovered ? 4 : 2.5) : 0,
                            y: isSelected ? 1.5 : 0
                        )
                )
                .overlay(
                    Capsule()
                        .stroke(
                            isSelected
                                ? Color.white.opacity(0.25)
                                : Color.primary.opacity(isHovered ? 0.22 : 0.10),
                            lineWidth: 1
                        )
                )
                .scaleEffect(configuration.isPressed && isEnabled ? 0.94 : (isHovered && isEnabled ? 1.02 : 1.0))
                .opacity(isEnabled ? 1.0 : 0.45)
                .onHover { isHovered = $0 }
                .animation(.spring(response: 0.2, dampingFraction: 0.65), value: configuration.isPressed)
                .animation(.easeInOut(duration: 0.15), value: isHovered)
        }
    }
}

struct ModernIconButtonStyle: ButtonStyle {
    @Environment(\.isEnabled) private var isEnabled: Bool
    var color: Color = .secondary
    var hoverTint: Color? = nil
    var size: CGFloat = 26

    func makeBody(configuration: Configuration) -> some View {
        ButtonBody(configuration: configuration, color: color, hoverTint: hoverTint, size: size, isEnabled: isEnabled)
    }

    private struct ButtonBody: View {
        let configuration: Configuration
        let color: Color
        let hoverTint: Color?
        let size: CGFloat
        let isEnabled: Bool
        @State private var isHovered: Bool = false

        var body: some View {
            let activeTint = (isHovered || configuration.isPressed) ? (hoverTint ?? color) : color
            configuration.label
                .font(.system(size: size * 0.46, weight: .semibold))
                .foregroundStyle(activeTint)
                .frame(width: size, height: size)
                .background(
                    Circle()
                        .fill(
                            configuration.isPressed
                                ? activeTint.opacity(0.22)
                                : (isHovered ? activeTint.opacity(0.12) : Color.primary.opacity(0.04))
                        )
                )
                .overlay(
                    Circle()
                        .stroke(
                            isHovered ? activeTint.opacity(0.3) : Color.primary.opacity(0.08),
                            lineWidth: 0.75
                        )
                )
                .scaleEffect(configuration.isPressed && isEnabled ? 0.88 : (isHovered && isEnabled ? 1.05 : 1.0))
                .opacity(isEnabled ? 1.0 : 0.35)
                .onHover { isHovered = $0 }
                .animation(.spring(response: 0.2, dampingFraction: 0.65), value: configuration.isPressed)
                .animation(.easeInOut(duration: 0.15), value: isHovered)
        }
    }
}

// MARK: - Main Application Window

struct MainView: View {
    @EnvironmentObject var m: AppModel
    @AppStorage("blockerTheme") private var themeRaw = BlockerTheme.aurora.rawValue

    private var theme: BlockerTheme { BlockerTheme(rawValue: themeRaw) ?? .aurora }

    var body: some View {
        ZStack {
            AnimatedBackground(theme: theme)

            // One soft shade that fades well past the sidebar's edge, so there is no visible seam.
            HStack(spacing: 0) {
                LinearGradient(stops: [
                    .init(color: .black.opacity(0.38), location: 0.0),
                    .init(color: .black.opacity(0.20), location: 0.45),
                    .init(color: .black.opacity(0.06), location: 0.8),
                    .init(color: .black.opacity(0.0), location: 1.0),
                ], startPoint: .leading, endPoint: .trailing)
                    .frame(width: 420)
                Spacer(minLength: 0)
            }
            .ignoresSafeArea()
            .allowsHitTesting(false)

            HStack(spacing: 0) {
                SidebarView(theme: theme)
                    .frame(width: 224)

                DetailContentView()
                    .id(m.selectedSection)
                    .transition(.opacity)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
            }
            .ignoresSafeArea(edges: .top)
        }
        .environment(\.blockerTheme, theme)
        .preferredColorScheme(.dark)
        .frame(minWidth: 920, minHeight: 660)
        .background(WindowStyler())
        .alert("pf already redirects port 53", isPresented: Binding(
            get: { m.pfConflict != nil },
            set: {
                if !$0 {
                    m.pfConflict = nil
                }
            }
        )) {
            if m.pfConflict?.editable == true {
                Button("Update rules") { m.confirmPF() }
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text(m.pfConflictText)
        }
    }
}

struct SettingsWindowContainer: View {
    @EnvironmentObject var m: AppModel
    @AppStorage("blockerTheme") private var themeRaw = BlockerTheme.aurora.rawValue

    private var theme: BlockerTheme { BlockerTheme(rawValue: themeRaw) ?? .aurora }

    var body: some View {
        ZStack {
            AnimatedBackground(theme: theme)
            SettingsView()
                .environmentObject(m)
        }
        .environment(\.blockerTheme, theme)
        .frame(minWidth: 640, idealWidth: 780, minHeight: 600, idealHeight: 720)
        .preferredColorScheme(.dark)
    }
}

// MARK: - Sidebar

struct SidebarView: View {
    @EnvironmentObject var m: AppModel
    let theme: BlockerTheme

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            // App Branding Header (clears macOS traffic lights cleanly)
            HStack(spacing: 10) {
                Image(systemName: m.healthy ? "shield.lefthalf.filled" : "shield.slash.fill")
                    .font(.system(size: 28, weight: .semibold))
                    .foregroundStyle(LinearGradient(
                        colors: m.healthy ? theme.primaryColors : [Theme.amber, Theme.coral],
                        startPoint: .topLeading,
                        endPoint: .bottomTrailing
                    ))
                    .shadow(color: (m.healthy ? theme.accent : Theme.amber).opacity(0.45), radius: 8)

                VStack(alignment: .leading, spacing: 2) {
                    Text("BlockerD")
                        .font(.system(size: 18, weight: .bold, design: .rounded))
                        .foregroundStyle(.white)
                    HStack(spacing: 5) {
                        PulsingDot(active: m.healthy, color: statusColor)
                        Text(statusLabel)
                            .font(.system(size: 11, weight: .medium))
                            .foregroundStyle(.white.opacity(0.55))
                    }
                }
            }
            .padding(.top, 42)
            .padding(.bottom, 24)
            .padding(.leading, 6)

            // Navigation Items
            ForEach(NavigationSection.allCases) { section in
                Button {
                    withAnimation(.smooth(duration: 0.25)) {
                        m.selectedSection = section
                    }
                } label: {
                    SidebarRow(
                        title: section.rawValue,
                        systemImage: section.icon,
                        badge: badgeCount(for: section),
                        selected: m.selectedSection == section
                    )
                }
                .buttonStyle(.plain)
            }

            Spacer()

            // Active Server Glass Card in Footer
            if let server = m.server {
                VStack(alignment: .leading, spacing: 6) {
                    HStack(spacing: 6) {
                        Image(systemName: "server.rack")
                            .font(.system(size: 10.5, weight: .semibold))
                            .foregroundStyle(LinearGradient(colors: theme.primaryColors, startPoint: .top, endPoint: .bottom))
                        Text("Active Server")
                            .font(.system(size: 10.5, weight: .semibold))
                            .foregroundStyle(.white.opacity(0.55))
                        Spacer()
                        PulsingDot(active: m.link == .ready, color: m.link == .ready ? theme.accent : Theme.amber)
                    }

                    Text(server.name)
                        .font(.system(size: 13, weight: .semibold, design: .rounded))
                        .foregroundStyle(.white)
                        .lineLimit(1)

                    Text(server.api)
                        .font(.system(size: 10.5, design: .monospaced))
                        .foregroundStyle(.white.opacity(0.5))
                        .lineLimit(1)

                    if let info = m.info {
                        Text("DNS Port \(String(info.dns_port))")
                            .font(.system(size: 10, weight: .medium))
                            .foregroundStyle(theme.accent.opacity(0.9))
                            .padding(.top, 1)
                    }
                }
                .padding(12)
                .glassCard(radius: 10, concentric: true)
                .padding(.bottom, 14)
            } else {
                Text("DNS Ad & Tracker Blocker")
                    .font(.caption2)
                    .foregroundStyle(.white.opacity(0.35))
                    .padding(.leading, 8)
                    .padding(.bottom, 16)
            }
        }
        .foregroundStyle(.white)
        .padding(.horizontal, 14)
        .frame(maxHeight: .infinity)
        .overlay(alignment: .trailing) {
            ShinyEdge(tint: theme.primaryColors.first ?? Theme.blue)
        }
    }

    private func badgeCount(for section: NavigationSection) -> Int? {
        switch section {
        case .rules:
            return m.rules.isEmpty ? nil : m.rules.count
        case .servers:
            return m.known.isEmpty ? nil : m.known.count
        default:
            return nil
        }
    }

    private var statusColor: Color {
        switch m.link {
        case .ready:
            return (m.dnsOn && m.blocking?.enabled == true) ? theme.accent : Theme.amber
        case .connecting, .pending:
            return Theme.amber
        case .none, .unreachable, .denied:
            return Theme.coral
        }
    }

    private var statusLabel: String {
        switch m.link {
        case .ready:
            if !m.dnsOn { return "Not Routing DNS" }
            return m.blocking?.enabled == true ? "Protected" : "Paused"
        case .connecting:
            return "Connecting…"
        case .pending:
            return "Pending Approval"
        case .none:
            return "No Server"
        case .unreachable:
            return "Unreachable"
        case .denied:
            return "Access Denied"
        }
    }
}

// MARK: - Detail Content Router

struct DetailContentView: View {
    @EnvironmentObject var m: AppModel

    var body: some View {
        Group {
            switch m.selectedSection {
            case .protection:
                ProtectionView()
            case .dashboard:
                DashboardView()
            case .rules:
                RulesView()
            case .servers:
                ServersView()
            case .settings:
                SettingsView()
            }
        }
        .foregroundStyle(.white)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
    }
}

// MARK: - Protection & Controls View

struct ProtectionView: View {
    @EnvironmentObject var m: AppModel
    @Environment(\.blockerTheme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            VStack(alignment: .leading, spacing: 4) {
                Text("Protection")
                    .font(.system(size: 30, weight: .bold, design: .rounded))
                Text(heroCaption)
                    .font(.callout)
                    .foregroundStyle(.white.opacity(0.55))
            }
            .padding(.leading, 20)
            .padding(.trailing, 14)

            SleekScrollView(tint: theme.accent) {
                VStack(spacing: 18) {
                    // Banner notification
                    if let b = m.banner {
                        HStack(spacing: 10) {
                            Image(systemName: "exclamationmark.triangle.fill")
                                .foregroundStyle(Theme.amber)
                            Text(b)
                                .font(.system(size: 13, weight: .medium))
                                .foregroundStyle(Theme.coral)
                            Spacer()
                        }
                        .padding(12)
                        .glassCard(radius: 14, stroke: [Theme.coral.opacity(0.6), Theme.amber.opacity(0.35)])
                    }

                    // Release update banner
                    if m.showUpdateBanner, let latest = m.latestAppVersion {
                        VStack(alignment: .leading, spacing: 8) {
                            HStack(spacing: 12) {
                                Image(systemName: "arrow.up.circle.fill")
                                    .font(.system(size: 20, weight: .semibold))
                                    .foregroundStyle(theme.accent)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text("BlockerD v\(latest) is available")
                                        .font(.system(size: 13.5, weight: .semibold))
                                        .foregroundStyle(.white)
                                    if let status = m.updateStatusMessage, m.isUpdatingApp {
                                        Text(status)
                                            .font(.system(size: 11.5))
                                            .foregroundStyle(theme.accent)
                                    } else if let err = m.updateError {
                                        Text(err)
                                            .font(.system(size: 11.5))
                                            .foregroundStyle(Theme.coral)
                                    } else {
                                        Text("You are running v\(m.bundledAppVersion). Install directly in-app (SHA-256 verified) or via Homebrew.")
                                            .font(.system(size: 11.5))
                                            .foregroundStyle(.white.opacity(0.65))
                                    }
                                }
                                Spacer()
                                if !m.isUpdatingApp {
                                    Button(m.copiedBrewUpgrade ? "Copied!" : "Copy brew") {
                                        m.copyBrewUpgradeCommand()
                                    }
                                    .buttonStyle(ModernSecondaryButtonStyle(size: .small))
                                    if m.canSelfUpdate {
                                        Button("Install & Relaunch") {
                                            Task { await m.installUpdateNow() }
                                        }
                                        .buttonStyle(ModernPrimaryButtonStyle(color: theme.accent, size: .small))
                                    } else {
                                        Button("Download") {
                                            m.openUpdateDownload()
                                        }
                                        .buttonStyle(ModernPrimaryButtonStyle(color: theme.accent, size: .small))
                                    }
                                    Button {
                                        m.dismissUpdate()
                                    } label: {
                                        Image(systemName: "xmark")
                                    }
                                    .buttonStyle(ModernIconButtonStyle(color: .white.opacity(0.6), size: 24))
                                    .help("Dismiss until next release")
                                }
                            }
                            if m.isUpdatingApp {
                                if let progress = m.updateProgress {
                                    ProgressView(value: progress)
                                        .progressViewStyle(.linear)
                                        .tint(theme.accent)
                                } else {
                                    ProgressView()
                                        .progressViewStyle(.linear)
                                        .tint(theme.accent)
                                }
                            }
                        }
                        .padding(12)
                        .glassCard(radius: 14, stroke: [theme.accent.opacity(0.55), theme.accent.opacity(0.25)])
                    }

                    // HERO: startup setup card, or the normal status card
                    if m.needsLocalSetup {
                        LocalConnectCard(m: m)
                    } else {
                        VStack(spacing: 16) {
                            HStack(alignment: .center, spacing: 20) {
                                // Glowing shield emblem
                                ZStack {
                                    Circle()
                                        .fill(heroColor.opacity(0.14))
                                        .frame(width: 78, height: 78)
                                        .blur(radius: 4)
                                    Circle()
                                        .fill(heroColor.opacity(0.18))
                                        .frame(width: 62, height: 62)
                                    Image(systemName: heroIcon)
                                        .font(.system(size: 30, weight: .bold))
                                        .foregroundStyle(LinearGradient(
                                            colors: m.healthy ? theme.primaryColors : [heroColor, heroColor.opacity(0.75)],
                                            startPoint: .topLeading,
                                            endPoint: .bottomTrailing
                                        ))
                                }

                                VStack(alignment: .leading, spacing: 4) {
                                    HStack(spacing: 8) {
                                        Text(heroTitle)
                                            .font(.system(size: 22, weight: .bold, design: .rounded))
                                            .foregroundStyle(.white)
                                        StatusBadge(text: heroBadge, color: heroColor)
                                    }

                                    Text(heroCaption)
                                        .font(.system(size: 13.5))
                                        .foregroundStyle(.white.opacity(0.6))

                                    if let server = m.server {
                                        HStack(spacing: 6) {
                                            Image(systemName: "network")
                                                .font(.system(size: 11))
                                            Text("\(server.name) • \(server.api)")
                                                .font(.system(size: 11, weight: .medium))
                                        }
                                        .foregroundStyle(.white.opacity(0.4))
                                        .padding(.top, 2)
                                    }
                                }

                                Spacer()

                                // Master protection toggle
                                Toggle("", isOn: Binding(
                                    get: { m.blocking?.enabled ?? false },
                                    set: { m.setBlocking($0) }
                                ))
                                .labelsHidden()
                                .toggleStyle(ModernSwitchStyle(color: heroColor))
                                .fixedSize()
                                .disabled(m.link != .ready)
                                .padding(.trailing, 8)
                            }

                            // Quick pause presets
                            VStack(alignment: .leading, spacing: 8) {
                                HStack {
                                    Text("Quick Pause Options")
                                        .font(.system(size: 12, weight: .semibold))
                                        .foregroundStyle(.white.opacity(0.55))
                                    Spacer()
                                    if m.blocking?.enabled == false {
                                        Button(action: { m.setBlocking(true) }) {
                                            Label("Resume Now", systemImage: "play.fill")
                                        }
                                        .buttonStyle(ModernPrimaryButtonStyle(color: theme.accent, size: .small))
                                    }
                                }

                                FlowLayout(spacing: 8, rowSpacing: 8) {
                                    ForEach(pauseQuickOptions, id: \.1) { opt in
                                        let isSelected = m.pauseSeconds == opt.1 && m.blocking?.enabled == false
                                        Button(opt.0) {
                                            m.pauseSeconds = opt.1
                                            m.pause(opt.1)
                                        }
                                        .buttonStyle(ModernPillButtonStyle(selected: isSelected, color: heroColor))
                                        .disabled(m.link != .ready)
                                    }
                                }
                            }
                            .padding(.top, 4)
                        }
                        .padding(20)
                        .glassCard(radius: 20, stroke: m.healthy ? theme.primaryColors : [heroColor.opacity(0.65), heroColor.opacity(0.25)])
                    }

                    // SYSTEM DNS ROUTING
                    ModernCard(title: m.isLocalServer ? "System DNS Routing" : "macOS System DNS Routing",
                               systemImage: "globe.badge.chevron.backward",
                               badgeColor: theme.accentStart)
                    {
                        VStack(alignment: .leading, spacing: 14) {
                            HStack(alignment: .center) {
                                VStack(alignment: .leading, spacing: 3) {
                                    Text("Send this Mac's DNS Queries through BlockerD")
                                        .font(.system(size: 14, weight: .semibold))
                                    Text(dnsCaption)
                                        .font(.system(size: 12))
                                        .foregroundStyle(.white.opacity(0.55))
                                }
                                Spacer()
                                Toggle("", isOn: Binding(
                                    get: { m.dnsOn },
                                    set: { m.setDNS($0) }
                                ))
                                .labelsHidden()
                                .toggleStyle(ModernSwitchStyle(color: theme.accent))
                                .fixedSize()
                                .disabled(!m.canToggleDNS)
                            }

                            if m.isLocalServer {
                                if m.localState == .notRunning {
                                    HStack(spacing: 12) {
                                        Image(systemName: "exclamationmark.triangle.fill")
                                            .foregroundStyle(Theme.amber)
                                        Text("The local BlockerD service isn't running.")
                                            .font(.system(size: 12))
                                            .foregroundStyle(.white.opacity(0.65))
                                        Spacer()
                                        Button("Start local service") { m.installHelper() }
                                            .buttonStyle(ModernPrimaryButtonStyle(color: theme.accentStart, size: .small))
                                    }
                                    .padding(10)
                                    .background(RoundedRectangle(cornerRadius: 12, style: .continuous)
                                        .fill(Theme.amber.opacity(0.10)))
                                } else if m.daemonVersionMismatch {
                                    HStack(spacing: 12) {
                                        Image(systemName: "arrow.triangle.2.circlepath.circle.fill")
                                            .foregroundStyle(Theme.amber)
                                        Text("Background service is still running v\(m.localDaemonVersion ?? "old") (app is v\(m.bundledAppVersion)).")
                                            .font(.system(size: 12))
                                            .foregroundStyle(.white.opacity(0.75))
                                        Spacer()
                                        Button("Restart & Upgrade") { m.installHelper(forceUpgrade: true) }
                                            .buttonStyle(ModernPrimaryButtonStyle(color: Theme.amber, size: .small))
                                    }
                                    .padding(10)
                                    .background(RoundedRectangle(cornerRadius: 12, style: .continuous)
                                        .fill(Theme.amber.opacity(0.10)))
                                }
                            } else if !m.usingLocalDaemonForward {
                                Divider().overlay(.white.opacity(0.08))

                                HStack {
                                    Text("Routing Mode:")
                                        .font(.system(size: 12, weight: .medium))
                                    Spacer()
                                    Picker("", selection: $m.dnsMethod) {
                                        Text("Automatic (PF on local, Relay on network)").tag("auto")
                                        Text("Forwarder (127.0.0.1:53)").tag("relay")
                                        Text("Packet Filter (pf redirect)").tag("pf")
                                    }
                                    .pickerStyle(.menu)
                                    .frame(maxWidth: 300)
                                    .disabled(m.helper == nil)
                                    .onChange(of: m.dnsMethod) {
                                        if m.dnsOn {
                                            m.setDNS(true)
                                        }
                                    }
                                }

                                if m.helper == nil {
                                    HStack(spacing: 12) {
                                        Image(systemName: "info.circle.fill")
                                            .foregroundStyle(theme.accentStart)
                                        Text(m.helperNote)
                                            .font(.system(size: 12))
                                            .foregroundStyle(.white.opacity(0.65))
                                        Spacer()
                                        Button("Start Local Service") { m.installHelper() }
                                            .buttonStyle(ModernPrimaryButtonStyle(color: theme.accentStart, size: .small))
                                    }
                                    .padding(10)
                                    .background(RoundedRectangle(cornerRadius: 12, style: .continuous)
                                        .fill(theme.accentStart.opacity(0.10)))
                                }
                            }
                        }
                    }

                    // QUICK STATS
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 14) {
                            activeServerStatCard.frame(minWidth: 180)
                            dnsResolutionStatCard.frame(minWidth: 180)
                            clientRulesStatCard.frame(minWidth: 180)
                        }
                        VStack(spacing: 12) {
                            activeServerStatCard
                            dnsResolutionStatCard
                            clientRulesStatCard
                        }
                    }

                    // LIVE SHIELD ACTIVITY (2-column equal-height overview + recently blocked)
                    if m.link == .ready {
                        ViewThatFits(in: .horizontal) {
                            HStack(alignment: .top, spacing: 14) {
                                shieldSummaryCard(fillHeight: true).frame(minWidth: 280, maxWidth: .infinity)
                                recentBlockedCard(fillHeight: true).frame(minWidth: 300, maxWidth: .infinity)
                            }
                            .fixedSize(horizontal: false, vertical: true)
                            VStack(spacing: 12) {
                                shieldSummaryCard(fillHeight: false)
                                recentBlockedCard(fillHeight: false)
                            }
                        }
                    }
                }
            }
        }
        .padding(.top, 16)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }

    private func shieldSummaryCard(fillHeight: Bool) -> some View {
        ModernCard(title: "Protection Activity",
                   systemImage: "waveform.path.ecg",
                   badgeColor: theme.accent,
                   fillHeight: fillHeight)
        {
            VStack(alignment: .leading, spacing: 14) {
                if let s = m.summary {
                    let cachePct = s.total > 0 ? (Double(s.cached) / Double(s.total)) * 100.0 : 0.0
                    let blockRatio = min(1.0, max(0.0, s.percent_blocked / 100.0))
                    let cacheRatio = min(1.0, max(0.0, cachePct / 100.0))

                    HStack(spacing: 10) {
                        miniMetric(label: "Queries", value: Self.formatCount(s.total))
                        miniMetric(label: "Blocked", value: Self.formatCount(s.blocked), tint: Theme.coral)
                        miniMetric(label: "Active Rules", value: Self.formatCount(s.blocklist_size), tint: theme.accent)
                        miniMetric(label: "Cache Hit", value: String(format: "%.0f%%", cachePct), tint: theme.accentStart)
                    }

                    VStack(alignment: .leading, spacing: 10) {
                        ratioBar(title: "Block Rate",
                                 caption: String(format: "%.1f%% blocked", s.percent_blocked),
                                 ratio: blockRatio,
                                 colors: [Theme.coral, Theme.amber])
                        ratioBar(title: "Cache Efficiency",
                                 caption: String(format: "%.1f%% instant local", cachePct),
                                 ratio: cacheRatio,
                                 colors: theme.primaryColors)
                    }
                } else {
                    HStack(spacing: 12) {
                        miniMetric(label: "Blocked on This Mac", value: Self.formatCount(m.recentBlockedTotal), tint: Theme.coral)
                        miniMetric(label: "Custom Rules", value: "\(m.rules.count)", tint: theme.accent)
                    }
                    Text("Connected in client mode. Your Mac's queries and custom rules are scoped automatically.")
                        .font(.system(size: 12))
                        .foregroundStyle(.white.opacity(0.55))
                }

                if fillHeight {
                    Spacer(minLength: 4)
                }

                Divider().overlay(.white.opacity(0.08))

                HStack(spacing: 10) {
                    Button {
                        m.selectedSection = .dashboard
                    } label: {
                        Label("Open Dashboard", systemImage: "chart.bar.xaxis")
                    }
                    .buttonStyle(ModernSecondaryButtonStyle(size: .small, tint: theme.accentStart))

                    if m.summary != nil {
                        Button {
                            m.flushCache()
                        } label: {
                            Label(m.flushNotice ?? "Flush Cache", systemImage: m.flushNotice != nil ? "checkmark" : "arrow.clockwise")
                        }
                        .buttonStyle(ModernSecondaryButtonStyle(size: .small, tint: theme.accent))
                    }
                    Spacer()
                }
            }
            .frame(maxHeight: fillHeight ? .infinity : nil, alignment: .top)
        }
    }

    private func ratioBar(title: String, caption: String, ratio: Double, colors: [Color]) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            HStack {
                Text(title)
                    .font(.system(size: 11, weight: .medium))
                    .foregroundStyle(.white.opacity(0.6))
                Spacer()
                Text(caption)
                    .font(.system(size: 11, weight: .semibold, design: .monospaced))
                    .foregroundStyle(.white.opacity(0.85))
            }
            GeometryReader { geo in
                ZStack(alignment: .leading) {
                    Capsule().fill(.white.opacity(0.08))
                    Capsule()
                        .fill(LinearGradient(colors: colors, startPoint: .leading, endPoint: .trailing))
                        .frame(width: max(6, geo.size.width * ratio))
                }
            }
            .frame(height: 6)
        }
    }

    private func recentBlockedCard(fillHeight: Bool) -> some View {
        ModernCard(title: "Recently Blocked",
                   systemImage: "hand.raised.fill",
                   badgeColor: Theme.coral,
                   fillHeight: fillHeight)
        {
            VStack(alignment: .leading, spacing: 8) {
                if m.recentBlocked.isEmpty {
                    HStack(spacing: 10) {
                        Image(systemName: "checkmark.shield.fill")
                            .font(.system(size: 18))
                            .foregroundStyle(theme.accent)
                        VStack(alignment: .leading, spacing: 2) {
                            Text("All quiet so far")
                                .font(.system(size: 13, weight: .semibold))
                            Text("Blocked ads, trackers, and threats will appear here with 1-click Allow.")
                                .font(.system(size: 11.5))
                                .foregroundStyle(.white.opacity(0.55))
                        }
                    }
                    .padding(.vertical, 12)
                } else {
                    ForEach(m.recentBlocked.prefix(5)) { q in
                        let alreadyAllowed = m.rules.contains { $0.kind == "allow" && $0.domain.caseInsensitiveCompare(q.domain) == .orderedSame }
                        HStack(spacing: 10) {
                            Circle()
                                .fill(Theme.coral.opacity(0.85))
                                .frame(width: 6, height: 6)
                            VStack(alignment: .leading, spacing: 1) {
                                Text(q.domain)
                                    .font(.system(size: 12, weight: .medium, design: .monospaced))
                                    .lineLimit(1)
                                    .truncationMode(.middle)
                                Text("\(q.qtype) • \(Self.relativeTime(q.time))")
                                    .font(.system(size: 10.5))
                                    .foregroundStyle(.white.opacity(0.48))
                            }
                            Spacer(minLength: 8)
                            if alreadyAllowed {
                                Text("Allowed")
                                    .font(.system(size: 10.5, weight: .semibold))
                                    .foregroundStyle(theme.accent)
                                    .padding(.horizontal, 8)
                                    .padding(.vertical, 4)
                                    .background(Capsule().fill(theme.accent.opacity(0.14)))
                            } else {
                                Button("Allow") {
                                    m.addRule(q.domain, kind: "allow")
                                }
                                .buttonStyle(ModernSecondaryButtonStyle(size: .small, tint: theme.accent))
                            }
                        }
                        .padding(.vertical, 3)
                    }
                }
                if fillHeight {
                    Spacer(minLength: 0)
                }
            }
            .frame(maxHeight: fillHeight ? .infinity : nil, alignment: .top)
        }
    }

    private func miniMetric(label: String, value: String, tint: Color = .white) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(value)
                .font(.system(size: 16, weight: .bold, design: .rounded))
                .foregroundStyle(tint)
                .lineLimit(1)
                .minimumScaleFactor(0.75)
            Text(label)
                .font(.system(size: 10.5, weight: .medium))
                .foregroundStyle(.white.opacity(0.55))
                .lineLimit(1)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(.white.opacity(0.04)))
    }

    private static func formatCount(_ n: Int) -> String {
        if n >= 1_000_000 { return String(format: "%.1fM", Double(n) / 1_000_000) }
        if n >= 10_000 { return String(format: "%.1fk", Double(n) / 1_000) }
        return NumberFormatter.localizedString(from: NSNumber(value: n), number: .decimal)
    }

    private static let isoWithFrac: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f
    }()
    private static let isoPlain = ISO8601DateFormatter()

    private static func relativeTime(_ raw: String) -> String {
        guard let d = isoWithFrac.date(from: raw) ?? isoPlain.date(from: raw) else { return "recent" }
        let s = max(0, Int(Date().timeIntervalSince(d)))
        if s < 5 { return "just now" }
        if s < 60 { return "\(s)s ago" }
        if s < 3600 { return "\(s / 60)m ago" }
        if s < 86400 { return "\(s / 3600)h ago" }
        return "\(s / 86400)d ago"
    }

    private var activeServerStatCard: some View {
        StatCard(
            title: "Active Server",
            value: m.server?.name ?? "None",
            subtext: m.server?.api ?? "Not connected",
            systemImage: "server.rack",
            colors: theme.secondaryColors
        )
    }

    private var dnsResolutionStatCard: some View {
        StatCard(
            title: "DNS Resolution",
            value: dnsValue,
            subtext: m.dnsOn ? "Filtering system DNS" : "DNS routing off",
            systemImage: "shield.lefthalf.filled",
            colors: m.dnsOn ? theme.primaryColors : [.white.opacity(0.55), .white.opacity(0.35)]
        )
    }

    private var clientRulesStatCard: some View {
        StatCard(
            title: "Client Rules",
            value: "\(m.rules.count)",
            subtext: "\(m.blockRulesCount) blocked • \(m.allowRulesCount) allowed",
            systemImage: "checklist",
            colors: theme.primaryColors
        )
    }

    /// Connected to the server's API, but this Mac's DNS isn't actually routed through it.
    private var notRouting: Bool {
        m.link == .ready && !m.dnsOn
    }

    private var heroCaption: String {
        guard notRouting else { return m.blockingCaption }
        if !m.isLocalServer, m.localNet == nil, m.helper == nil {
            return "Connected to \(m.server?.name ?? "Blocker") API only. Start the local service below to route this Mac's DNS."
        }
        return "Connected to \(m.server?.name ?? "Blocker") API, but this Mac isn't routing DNS to it."
    }

    private var dnsValue: String {
        if m.isLocalServer {
            if let n = m.localNet, n.pf_active, (n.remote_dns ?? "").isEmpty {
                return "53 → \(n.pf_port)"
            }
            return "Not routing"
        }
        if m.dnsOn {
            return m.usingLocalDaemonForward ? "53 → Remote" : "Port \(m.info?.dns_port ?? 53)"
        }
        return "Not routing"
    }

    private var heroColor: Color {
        if notRouting {
            return Theme.amber
        }
        guard m.link == .ready else { return .gray }
        return m.blocking?.enabled == true ? Theme.teal : Theme.amber
    }

    private var heroIcon: String {
        if notRouting {
            return "exclamationmark.shield.fill"
        }
        guard m.link == .ready else { return "shield.slash" }
        return m.blocking?.enabled == true ? "checkmark.shield.fill" : "pause.shield.fill"
    }

    private var heroTitle: String {
        guard m.link == .ready else { return m.linkText }
        if notRouting {
            return "Not routing DNS"
        }
        return m.blocking?.enabled == true ? "Protected" : "Paused"
    }

    private var heroBadge: String {
        if notRouting {
            return "NOT ROUTING"
        }
        guard m.link == .ready else { return "OFFLINE" }
        return m.blocking?.enabled == true ? "FILTERING ON" : "PAUSED"
    }

    private var pauseQuickOptions: [(String, Int)] {
        [("5s", 5), ("30s", 30), ("1m", 60), ("5m", 300), ("15m", 900), ("30m", 1800), ("Until Resume", 0)]
    }

    private var dnsCaption: String {
        // Local server: no relay, so the state comes from blockerd's pf/sysdns status
        if m.isLocalServer {
            guard m.link == .ready else { return "Waiting for the Blocker service…" }
            guard let n = m.localNet else { return "Blocker service is running, but network status is unavailable." }
            return n.pf_active && (n.remote_dns ?? "").isEmpty
                ? "On via pf: port 53 queries are intercepted and sent to port \(n.pf_port)"
                : "Off: this Mac uses its default network DNS"
        }

        // Remote server via local blockerd's built-in pf remote forwarding
        if let n = m.localNet {
            if m.isForwardingToCurrentRemote {
                let target = n.remote_dns ?? m.currentRemoteDNSAddr ?? "remote server"
                return "On via local pf: forwarding port 53 to \(target) (falls back locally if unreachable)"
            }
            if n.pf_active {
                if let other = n.remote_dns, !other.isEmpty {
                    return "Local pf is forwarding to \(other). Toggle on to route to \(m.server?.name ?? "this server")."
                }
                return "Local pf is filtering locally. Toggle on to forward DNS to \(m.server?.name ?? "this server")."
            }
            return "Off: this Mac uses its default network DNS"
        }

        // Remote server fallback: legacy standalone relay helper
        guard let h = m.helper else { return "Start the local Blocker service to route this Mac's DNS." }
        if !h.error.isEmpty {
            return h.error
        }
        if h.enabled {
            let how = h.mode == "pf" ? "pf rule" : "forwarder"
            return h.using_fallback ? "On (\(how)), but server unreachable: using fallback DNS" : "On via \(how): \(h.remote)"
        }
        return "Off: this Mac uses its default network DNS"
    }
}

// MARK: - Web Dashboard View

struct DashboardView: View {
    @EnvironmentObject var m: AppModel
    @Environment(\.blockerTheme) private var theme
    @State private var webViewID = UUID()

    var body: some View {
        VStack(spacing: 14) {
            HStack(spacing: 12) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Dashboard")
                        .font(.system(size: 30, weight: .bold, design: .rounded))
                    if let s = m.server {
                        Text("\(s.name) • \(s.api)")
                            .font(.callout)
                            .foregroundStyle(.white.opacity(0.55))
                    }
                }

                Spacer()

                Button(action: { webViewID = UUID() }) {
                    Label("Reload", systemImage: "arrow.clockwise")
                }
                .buttonStyle(ModernSecondaryButtonStyle(size: .small, tint: theme.accent))

                Button(action: { m.openAdminPortal() }) {
                    Label("Open in Browser", systemImage: "arrow.up.right.square")
                }
                .buttonStyle(ModernPrimaryButtonStyle(color: theme.accentStart, size: .small))
                .disabled(m.server == nil)
            }

            if let s = m.server, m.link == .ready, let u = URL(string: s.api) {
                let tok = Keychain.get(s.id)
                WebView(url: u, token: tok, theme: theme)
                    .id(webViewID)
                    .concentricClip(minimumRadius: 10, borderOpacity: 0)
            } else {
                VStack(spacing: 14) {
                    Image(systemName: "network.slash")
                        .font(.system(size: 44))
                        .foregroundStyle(LinearGradient(colors: theme.primaryColors, startPoint: .top, endPoint: .bottom))
                    Text("Connect to a Blocker Server to view its Live Dashboard")
                        .font(.headline)
                        .foregroundStyle(.white.opacity(0.75))
                    Button("Go to Servers & Network") {
                        m.selectedSection = .servers
                    }
                    .buttonStyle(ModernPrimaryButtonStyle(color: theme.accent, size: .regular))
                }
                .padding(32)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .glassCard(radius: 12, concentric: true)
            }
        }
        .padding(.leading, 20)
        .padding(.trailing, 14)
        .padding(.top, 16)
        .padding(.bottom, 14)
    }
}

// MARK: - Rules View

struct RulesView: View {
    @EnvironmentObject var m: AppModel
    @Environment(\.blockerTheme) private var theme
    @State private var newDomain = ""
    @State private var newKind = "deny"

    var body: some View {
        VStack(spacing: 16) {
            // Header Bar
            HStack(alignment: .center) {
                VStack(alignment: .leading, spacing: 4) {
                    Text("Domain Rules")
                        .font(.system(size: 30, weight: .bold, design: .rounded))
                    Text("Client-specific whitelist and blacklist rules applied to this Mac.")
                        .font(.callout)
                        .foregroundStyle(.white.opacity(0.55))
                }
                Spacer()
                HStack(spacing: 8) {
                    StatusBadge(text: "\(m.blockRulesCount) Blocked", color: Theme.coral, showsDot: false)
                    StatusBadge(text: "\(m.allowRulesCount) Allowed", color: theme.accent, showsDot: false)
                }
            }
            .padding(.leading, 20)
            .padding(.trailing, 14)

            // Add Rule & Filter Glass Card
            VStack(spacing: 12) {
                HStack(spacing: 10) {
                    GlassTextField(title: "example.com, *.domain.com or /regex/", text: $newDomain, systemImage: "globe")

                    Picker("", selection: $newKind) {
                        Text("Block").tag("deny")
                        Text("Allow").tag("allow")
                    }
                    .labelsHidden()
                    .pickerStyle(.segmented)
                    .frame(width: 136)

                    Button(action: {
                        m.addRule(newDomain, kind: newKind)
                        newDomain = ""
                    }) {
                        Label(newKind == "deny" ? "Block" : "Allow",
                              systemImage: newKind == "deny" ? "shield.slash.fill" : "checkmark.shield.fill")
                    }
                    .buttonStyle(ModernPrimaryButtonStyle(color: newKind == "deny" ? Theme.coral : theme.accent, size: .regular))
                    .disabled(newDomain.trimmingCharacters(in: .whitespaces).isEmpty || m.link != .ready)
                }

                HStack(spacing: 12) {
                    GlassTextField(title: "Search domain rules…", text: $m.rulesSearch, systemImage: "magnifyingglass")

                    HStack(spacing: 6) {
                        Button("All (\(m.rules.count))") {
                            m.rulesFilterKind = "all"
                        }
                        .buttonStyle(ModernPillButtonStyle(selected: m.rulesFilterKind == "all", color: theme.accentStart))

                        Button("Block (\(m.blockRulesCount))") {
                            m.rulesFilterKind = "deny"
                        }
                        .buttonStyle(ModernPillButtonStyle(selected: m.rulesFilterKind == "deny", color: Theme.coral))

                        Button("Allow (\(m.allowRulesCount))") {
                            m.rulesFilterKind = "allow"
                        }
                        .buttonStyle(ModernPillButtonStyle(selected: m.rulesFilterKind == "allow", color: theme.accent))
                    }
                }
            }
            .padding(16)
            .glassCard()
            .padding(.leading, 20)
            .padding(.trailing, 14)

            // Rules Glass List
            if m.filteredRules.isEmpty {
                VStack(spacing: 12) {
                    Image(systemName: "checklist")
                        .font(.system(size: 40))
                        .foregroundStyle(LinearGradient(colors: theme.primaryColors, startPoint: .top, endPoint: .bottom))
                    Text(m.rulesSearch.isEmpty ? "No custom rules configured yet" : "No rules match \"\(m.rulesSearch)\"")
                        .font(.headline)
                    if m.rulesSearch.isEmpty {
                        Text("Add a domain above to block or allow it on this Mac.")
                            .font(.callout)
                            .foregroundStyle(.white.opacity(0.5))
                    }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .glassCard()
                .padding(.leading, 20)
                .padding(.trailing, 14)
                .padding(.bottom, 16)
            } else {
                SleekScrollView(tint: theme.accent) {
                    LazyVStack(spacing: 0) {
                        ForEach(m.filteredRules) { r in
                            RuleGlassRow(rule: r) {
                                m.removeRule(r.id)
                            }
                            if r.id != m.filteredRules.last?.id {
                                Rectangle()
                                    .fill(Color.white.opacity(0.08))
                                    .frame(height: 1)
                                    .padding(.horizontal, 14)
                            }
                        }
                    }
                    .padding(.vertical, 4)
                    .glassCard()
                }
            }
        }
        .padding(.top, 16)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}

private struct RuleGlassRow: View {
    let rule: RuleItem
    let onDelete: () -> Void
    @State private var hover = false

    var body: some View {
        let color = rule.kind == "allow" ? Theme.teal : Theme.coral
        HStack(spacing: 12) {
            Circle()
                .fill(color)
                .frame(width: 8, height: 8)
                .shadow(color: color.opacity(0.75), radius: 4)

            Text(rule.domain)
                .font(.system(size: 13, weight: .medium, design: .monospaced))
                .foregroundStyle(.primary)

            Spacer()

            StatusBadge(text: rule.kind == "allow" ? "ALLOW" : "BLOCK", color: color, showsDot: false)

            Text(rule.global ? "Global" : "This Mac")
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
                .frame(width: 65, alignment: .trailing)

            if !rule.global {
                Button(action: onDelete) {
                    Image(systemName: "trash")
                }
                .buttonStyle(ModernIconButtonStyle(color: .secondary, hoverTint: Theme.coral, size: 26))
                .help("Remove Rule")
                .padding(.leading, 4)
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .background(hover ? Color.white.opacity(0.05) : Color.clear)
        .onHover { hover = $0 }
        .animation(.easeOut(duration: 0.12), value: hover)
    }
}

// MARK: - Servers & Network Discovery View

struct ServersView: View {
    @EnvironmentObject var m: AppModel
    @Environment(\.blockerTheme) private var theme
    @State private var manualHost = ""
    @State private var manualPort = "8553"
    @State private var manualToken = ""
    @State private var isConnecting = false
    @State private var statusMsg: String?
    @State private var statusIsError = false

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            VStack(alignment: .leading, spacing: 4) {
                Text("Network & Servers")
                    .font(.system(size: 30, weight: .bold, design: .rounded))
                Text("Discover local Blocker instances or connect to a custom IP.")
                    .font(.callout)
                    .foregroundStyle(.white.opacity(0.55))
            }
            .padding(.leading, 20)
            .padding(.trailing, 14)

            SleekScrollView(tint: theme.accent) {
                VStack(spacing: 18) {
                    // 1. BONJOUR NETWORK DISCOVERY CARD
                    ModernCard(title: "Discovered Network Services", systemImage: "antenna.radiowaves.left.and.right", badgeColor: theme.secondaryAccent) {
                    VStack(alignment: .leading, spacing: 12) {
                        HStack {
                            Text("Bonjour Browse (_blocker._tcp)")
                                .font(.system(size: 13, weight: .medium))
                                .foregroundStyle(.secondary)
                            Spacer()
                            Button(action: { m.scanNetwork() }) {
                                if m.isScanning {
                                    HStack(spacing: 6) {
                                        ProgressView().controlSize(.small)
                                        Text("Scanning…")
                                    }
                                } else {
                                    Label("Scan Network", systemImage: "arrow.clockwise")
                                }
                            }
                            .buttonStyle(ModernTonalButtonStyle(color: .indigo, size: .small))
                            .disabled(m.isScanning)
                        }

                        if m.discoveredServers.isEmpty {
                            HStack(spacing: 14) {
                                Image(systemName: "wifi.exclamationmark")
                                    .font(.title2)
                                    .foregroundStyle(.secondary)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(m.isScanning ? "Scanning your local network for Blocker servers…" : "No network servers discovered yet")
                                        .font(.system(size: 13, weight: .semibold))
                                    Text("Servers started with -advertise announce themselves automatically via Bonjour.")
                                        .font(.system(size: 11))
                                        .foregroundStyle(.secondary)
                                }
                            }
                            .padding(.vertical, 10)
                        } else {
                            VStack(spacing: 8) {
                                ForEach(m.discoveredServers, id: \.api) { s in
                                    let isSelected = m.server?.api == s.api
                                    HStack {
                                        VStack(alignment: .leading, spacing: 2) {
                                            HStack(spacing: 6) {
                                                Text(s.name)
                                                    .font(.system(size: 14, weight: .bold))
                                                if isSelected {
                                                    Text("CONNECTED")
                                                        .font(.system(size: 9, weight: .heavy))
                                                        .padding(.horizontal, 6)
                                                        .padding(.vertical, 2)
                                                        .background(Capsule().fill(Color.green.opacity(0.2)))
                                                        .foregroundStyle(.green)
                                                }
                                            }
                                            Text(s.api)
                                                .font(.system(size: 11, design: .monospaced))
                                                .foregroundStyle(.secondary)
                                        }

                                        Spacer()

                                        if !isSelected {
                                            Button(action: { m.useDiscoveredServer(s) }) {
                                                Label("Use This Service", systemImage: "link")
                                            }
                                            .buttonStyle(ModernPrimaryButtonStyle(color: .indigo, size: .small))
                                        } else {
                                            HStack(spacing: 4) {
                                                Image(systemName: "checkmark.circle.fill")
                                                    .foregroundStyle(.green)
                                                    .font(.system(size: 15))
                                                Text("Active")
                                                    .font(.system(size: 12, weight: .bold))
                                                    .foregroundStyle(.green)
                                            }
                                            .padding(.trailing, 4)
                                        }
                                    }
                                    .padding(10)
                                    .background(
                                        RoundedRectangle(cornerRadius: 10)
                                            .fill(isSelected ? Color.green.opacity(0.06) : Color.primary.opacity(0.03))
                                    )
                                }
                            }
                        }
                    }
                }

                // 2. MANUAL IP CONFIGURATION CARD
                ModernCard(title: "Connect Manually by IP", systemImage: "server.rack", badgeColor: .orange) {
                    VStack(alignment: .leading, spacing: 12) {
                        Text("Connect directly to any Blocker DNS instance by specifying its IP address or hostname:")
                            .font(.system(size: 12))
                            .foregroundStyle(.secondary)

                        ViewThatFits(in: .horizontal) {
                            HStack(spacing: 12) {
                                hostField.frame(minWidth: 220)
                                portField.frame(width: 96)
                                tokenField.frame(minWidth: 180)
                            }
                            VStack(spacing: 10) {
                                HStack(spacing: 12) {
                                    hostField
                                    portField.frame(width: 96)
                                }
                                tokenField
                            }
                        }

                        HStack {
                            if let msg = statusMsg {
                                HStack(spacing: 6) {
                                    Image(systemName: statusIsError ? "exclamationmark.circle.fill" : "checkmark.circle.fill")
                                    Text(msg)
                                        .font(.system(size: 12, weight: .medium))
                                }
                                .foregroundStyle(statusIsError ? Color.red : Color.green)
                            }

                            Spacer()

                            Button(action: {
                                isConnecting = true
                                Task {
                                    let ok = await m.addManualServer(host: manualHost, port: manualPort, token: manualToken)
                                    isConnecting = false
                                    if ok {
                                        statusMsg = "Connected to \(manualHost)!"
                                        statusIsError = false
                                        manualHost = ""
                                        manualToken = ""
                                    } else {
                                        statusMsg = m.banner ?? "Connection failed"
                                        statusIsError = true
                                    }
                                }
                            }) {
                                if isConnecting {
                                    HStack(spacing: 6) {
                                        ProgressView().controlSize(.small)
                                        Text("Connecting…")
                                    }
                                } else {
                                    Label("Connect & Set as Active", systemImage: "link.circle.fill")
                                }
                            }
                            .buttonStyle(ModernPrimaryButtonStyle(color: .orange, size: .regular))
                            .disabled(manualHost.trimmingCharacters(in: .whitespaces).isEmpty || isConnecting)
                        }
                    }
                }

                // 3. SAVED / KNOWN SERVERS
                ModernCard(title: "Configured Server List", systemImage: "list.bullet.rectangle", badgeColor: Theme.blue) {
                    VStack(alignment: .leading, spacing: 8) {
                        if m.known.isEmpty {
                            Text("No configured servers yet.").font(.caption).foregroundStyle(.secondary)
                        } else {
                            ForEach(m.known) { s in
                                let isSelected = m.selectedID == s.id
                                HStack {
                                    VStack(alignment: .leading, spacing: 2) {
                                        HStack(spacing: 6) {
                                            Text(s.name)
                                                .font(.system(size: 13, weight: .semibold))
                                            if isSelected {
                                                StatusBadge(text: "ACTIVE", color: Theme.teal, showsDot: false)
                                            }
                                        }
                                        Text(s.api)
                                            .font(.system(size: 11, design: .monospaced))
                                            .foregroundStyle(.secondary)
                                    }

                                    Spacer()

                                    if !isSelected {
                                        Button("Select") { m.select(s.id) }
                                            .buttonStyle(ModernSecondaryButtonStyle(size: .small, tint: Theme.teal))
                                    }

                                    Button(action: { m.forget(s.id) }) {
                                        Image(systemName: "trash")
                                    }
                                    .buttonStyle(ModernIconButtonStyle(color: .secondary, hoverTint: Theme.coral, size: 26))
                                    .disabled(isSelected && m.known.count == 1)
                                    .help("Forget Server")
                                }
                                .padding(.vertical, 4)
                                if s.id != m.known.last?.id {
                                    Rectangle()
                                        .fill(Color.white.opacity(0.08))
                                        .frame(height: 1)
                                }
                            }
                        }
                    }
                }
                }
            }
        }
        .padding(.top, 16)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }

    private var hostField: some View {
        VStack(alignment: .leading, spacing: 5) {
            Text("Server IP or Hostname")
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(.white.opacity(0.6))
            GlassTextField(title: "192.168.1.100 or blocker.local", text: $manualHost, systemImage: "network")
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var portField: some View {
        VStack(alignment: .leading, spacing: 5) {
            Text("Port")
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(.white.opacity(0.6))
            GlassTextField(title: "8553", text: $manualPort)
        }
    }

    private var tokenField: some View {
        VStack(alignment: .leading, spacing: 5) {
            Text("Admin Token (Optional)")
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(.white.opacity(0.6))
            GlassTextField(title: "Leave empty if none", text: $manualToken, systemImage: "key", isSecure: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

// MARK: - Settings View

struct SettingsView: View {
    @EnvironmentObject var m: AppModel
    @Environment(\.blockerTheme) private var theme
    @AppStorage("blockerTheme") private var themeRaw = BlockerTheme.aurora.rawValue
    @State private var wantPF = false
    @State private var applying = false
    @State private var confirmStop = false
    @State private var confirmRestore = false
    @State private var showUninstallSheet = false
    @State private var purgeDataOnUninstall = true
    @State private var resettingSystem = false
    @State private var uninstalling = false

    // MARK: Derived state

    private var netChanged: Bool {
        guard let n = m.localNet else { return false }
        return wantPF != n.pf_active
    }

    private func syncFromDaemon() {
        guard let n = m.localNet, !applying else { return }
        wantPF = n.pf_active
    }

    private var serviceRunning: Bool {
        m.link == .ready
    }

    private var dotColor: Color {
        guard serviceRunning else { return .red }
        return m.localNet == nil ? .orange : .green
    }

    private var serviceDescription: String {
        guard serviceRunning else { return "Not running. Start it to use Blocker on this Mac." }
        guard let n = m.localNet else { return "Running, but its network status could not be read." }
        let pf = n.pf_active ? "pf redirect 53 → \(n.pf_port)" : "pf redirect off"
        return "Running (\(pf), system DNS unchanged)"
    }

    private var relayDescription: String {
        if m.usingLocalDaemonForward {
            if m.isForwardingToCurrentRemote {
                let target = m.localNet?.remote_dns ?? m.currentRemoteDNSAddr ?? "remote server"
                return "Forwarding port 53 via local pf → \(target)"
            }
            return "Local Blocker service is running, not currently forwarding to \(m.server?.name ?? "this server")."
        }
        if let h = m.helper {
            return "Relay \(h.enabled ? "on" : "off") (mode: \(h.mode), listening: \(h.listening ? "yes" : "no"))"
        }
        return "Local Blocker service is not running."
    }

    private var appVersion: String {
        let v = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "1.0.0"
        return "Version \(v)"
    }

    // MARK: Body

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            header
                .padding(.leading, 20)
                .padding(.trailing, 14)

            SleekScrollView(tint: theme.accent) {
                VStack(spacing: 18) {
                    appearanceCard

                    if m.isLocalServer {
                        localServiceCard
                        networkRoutingCard
                    } else {
                        relayCard
                    }

                    troubleshootingCard
                    portDiscoveryCard
                    aboutCard
                }
            }
        }
        .padding(.top, 16)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .confirmationDialog("Stop the local Blocker service?",
                            isPresented: $confirmStop,
                            titleVisibility: .visible)
        {
            Button("Revert DNS and stop", role: .destructive) {
                Task { await m.stopLocalService() }
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("This removes the pf redirect, restores your DNS settings and stops the service. You can start it again at any time.")
        }
        .confirmationDialog("Restore macOS System Defaults?",
                            isPresented: $confirmRestore,
                            titleVisibility: .visible)
        {
            Button("Restore System Defaults", role: .destructive) {
                resettingSystem = true
                Task {
                    _ = await m.restoreSystemDefaults()
                    resettingSystem = false
                }
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("This stops and unregisters BlockerD's background daemons, flushes all PF anchors, restores /etc/pf.conf to stock macOS defaults, and resets all network services to automatic DNS. BlockerD.app stays installed so you can enable it again anytime via Start service.")
        }
        .sheet(isPresented: $showUninstallSheet) {
            uninstallSheet
        }
    }

    // MARK: Sections

    private var header: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text("Settings")
                .font(.system(size: 30, weight: .bold, design: .rounded))
            Text("Configure appearance, background services, ports, and resolver behavior.")
                .font(.callout)
                .foregroundStyle(.white.opacity(0.55))
        }
    }

    private var appearanceCard: some View {
        ModernCard(title: "Appearance", systemImage: "paintpalette.fill", badgeColor: theme.secondaryAccent) {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 12) {
                    ForEach(BlockerTheme.allCases) { t in
                        themeOptionButton(for: t)
                            .frame(minWidth: 140)
                    }
                }
                LazyVGrid(columns: [GridItem(.flexible(), spacing: 12), GridItem(.flexible(), spacing: 12)], spacing: 12) {
                    ForEach(BlockerTheme.allCases) { t in
                        themeOptionButton(for: t)
                    }
                }
            }
        }
    }

    private func themeOptionButton(for t: BlockerTheme) -> some View {
        Button {
            withAnimation(.smooth(duration: 0.4)) { themeRaw = t.rawValue }
        } label: {
            ThemePreviewCard(theme: t, selected: t.rawValue == themeRaw)
        }
        .buttonStyle(PressableStyle())
    }

    /// Start / stop the daemon registered through SMAppService.
    private var localServiceCard: some View {
        ModernCard(title: "Local Blocker Service", systemImage: "lock.shield", badgeColor: .green) {
            VStack(alignment: .leading, spacing: 12) {
                HStack(alignment: .top) {
                    VStack(alignment: .leading, spacing: 3) {
                        Text("Service status")
                            .font(.system(size: 13, weight: .medium))
                        Text(serviceDescription)
                            .font(.system(size: 12))
                            .foregroundStyle(.secondary)
                        // Shows why /api/pfstatus failed (needs `@Published var netError: String?` in AppModel)
                        if serviceRunning, m.localNet == nil, let e = m.netError {
                            Text(e)
                                .font(.system(size: 10, design: .monospaced))
                                .foregroundStyle(.red)
                                .textSelection(.enabled)
                        }
                    }
                    Spacer()
                    Circle()
                        .fill(dotColor)
                        .frame(width: 10, height: 10)
                        .shadow(color: dotColor.opacity(0.7), radius: 4)
                        .padding(.top, 4)
                }

                Divider()

                HStack {
                    Text("Runs as root to manage the pf redirect and system DNS. Stopping it reverts both first.")
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                    Spacer()
                    if serviceRunning {
                        Button("Stop service…") { confirmStop = true }
                            .buttonStyle(ModernSecondaryButtonStyle(size: .small, tint: .red))
                    } else {
                        Button("Start service") { m.installHelper() }
                            .buttonStyle(ModernPrimaryButtonStyle(color: .green, size: .small))
                    }
                }
            }
        }
    }

    /// pf redirect + system DNS, with an explicit way back.
    private var networkRoutingCard: some View {
        ModernCard(title: "Network Routing", systemImage: "arrow.triangle.branch", badgeColor: .blue) {
            VStack(alignment: .leading, spacing: 12) {
                Toggle(isOn: $wantPF) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Intercept DNS with pf")
                            .font(.system(size: 13, weight: .medium))
                        // String(...) avoids locale grouping ("5,300") that Text applies to Int
                        Text("Sends every port-53 query from this Mac to Blocker (port \(String(m.localNet?.pf_port ?? 5300))). System DNS settings are not changed.")
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                    }
                }
                .toggleStyle(ModernCheckboxStyle())

                Divider()

                HStack(spacing: 10) {
                    Text(m.localNet == nil ? "Status unavailable." : m.helperNote)
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                    Spacer()

                    Button("Revert all") {
                        applying = true
                        Task {
                            await m.revertLocalNetwork()
                            applying = false
                            syncFromDaemon()
                        }
                    }
                    .buttonStyle(ModernSecondaryButtonStyle(size: .small))
                    .disabled(applying || m.localNet == nil || !(m.localNet?.pf_active ?? false))

                    Button(applying ? "Applying…" : "Apply") {
                        applying = true
                        Task {
                            await m.setNetwork(pf: wantPF, sysdns: false)
                            applying = false
                            syncFromDaemon()
                        }
                    }
                    .buttonStyle(ModernPrimaryButtonStyle(color: .blue, size: .small))
                    .disabled(!netChanged || applying || m.localNet == nil)
                }
            }
        }
        .onAppear { syncFromDaemon() }
        .onChange(of: m.localNet?.pf_active) { syncFromDaemon() }
    }

    /// Remote server selected: local blockerd (or legacy relay) forwards this Mac's DNS to it.
    private var relayCard: some View {
        ModernCard(title: m.usingLocalDaemonForward ? "Remote DNS Forwarding" : "Relay (remote server)",
                   systemImage: "arrow.left.arrow.right",
                   badgeColor: .purple)
        {
            VStack(alignment: .leading, spacing: 12) {
                HStack(alignment: .top) {
                    VStack(alignment: .leading, spacing: 3) {
                        Text(m.usingLocalDaemonForward ? "Forwarding status" : "Relay status")
                            .font(.system(size: 13, weight: .medium))
                        Text(relayDescription)
                            .font(.system(size: 12))
                            .foregroundStyle(.secondary)
                    }
                    Spacer()
                    Circle()
                        .fill(m.dnsOn ? Color.green : Color.orange)
                        .frame(width: 10, height: 10)
                        .padding(.top, 4)
                }

                Divider()

                HStack {
                    if m.usingLocalDaemonForward {
                        Text("Local pf intercepts port 53 and forwards queries straight to \(m.server?.name ?? "the selected server"), falling back automatically if it becomes unreachable.")
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                        Spacer()
                        if m.dnsOn {
                            Button("Disable forwarding") { m.setDNS(false) }
                                .buttonStyle(ModernSecondaryButtonStyle(size: .small, tint: .red))
                        } else {
                            Button("Forward to \(m.server?.name ?? "server")") { m.setDNS(true) }
                                .buttonStyle(ModernPrimaryButtonStyle(color: .purple, size: .small))
                        }
                    } else {
                        Text(m.helper == nil
                            ? m.helperNote
                            : "The relay listens on 127.0.0.1:53 and forwards to the selected server, using fallback resolvers if it is unreachable.")
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                        Spacer()
                        if let h = m.helper {
                            if h.enabled {
                                Button("Disable relay and restore DNS") { m.setDNS(false) }
                                    .buttonStyle(ModernSecondaryButtonStyle(size: .small, tint: .red))
                            } else {
                                Button("Enable relay") { m.setDNS(true) }
                                    .buttonStyle(ModernPrimaryButtonStyle(color: .purple, size: .small))
                            }
                        } else {
                            Button("Start Local Service") { m.installHelper() }
                                .buttonStyle(ModernPrimaryButtonStyle(color: .purple, size: .small))
                        }
                    }
                }
            }
        }
    }

    private var troubleshootingCard: some View {
        ModernCard(title: "System Reset & Uninstall", systemImage: "arrow.counterclockwise.circle", badgeColor: .orange) {
            VStack(alignment: .leading, spacing: 14) {
                HStack(alignment: .top, spacing: 12) {
                    VStack(alignment: .leading, spacing: 3) {
                        Text("Restore System Defaults (Reversible)")
                            .font(.system(size: 13, weight: .semibold))
                        Text("Reverts all root-level changes: unregisters LaunchDaemons, flushes all PF anchors, restores stock /etc/pf.conf, and resets network DNS to automatic. Keeps Blocker installed so you can re-enable it from this app at any time.")
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                    }
                    Spacer()
                    Button(resettingSystem ? "Restoring…" : "Restore Defaults") {
                        confirmRestore = true
                    }
                    .buttonStyle(ModernSecondaryButtonStyle(size: .small, tint: .orange))
                    .disabled(resettingSystem || uninstalling)
                }

                Divider()

                HStack(alignment: .top, spacing: 12) {
                    VStack(alignment: .leading, spacing: 3) {
                        Text("Uninstall Blocker Completely")
                            .font(.system(size: 13, weight: .semibold))
                        Text("Reverts every root-level configuration above and removes /Applications/BlockerD.app, installed files, logs, and package receipts. Reinstall manually later if needed.")
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                    }
                    Spacer()
                    Button("Uninstall…") {
                        showUninstallSheet = true
                    }
                    .buttonStyle(ModernSecondaryButtonStyle(size: .small, tint: .red))
                    .disabled(resettingSystem || uninstalling)
                }
            }
        }
    }

    private var uninstallSheet: some View {
        VStack(alignment: .leading, spacing: 16) {
            HStack(spacing: 10) {
                Image(systemName: "trash.circle.fill")
                    .font(.system(size: 26))
                    .foregroundStyle(.red)
                VStack(alignment: .leading, spacing: 2) {
                    Text("Uninstall Blocker")
                        .font(.system(size: 17, weight: .bold))
                    Text("Requires administrator password to revert root-level installation.")
                        .font(.system(size: 12))
                        .foregroundStyle(.secondary)
                }
            }

            VStack(alignment: .leading, spacing: 6) {
                Text("This will:")
                    .font(.system(size: 12, weight: .semibold))
                Label("Stop and unregister all Blocker LaunchDaemons", systemImage: "checkmark.circle")
                Label("Flush all PF rules and restore stock /etc/pf.conf", systemImage: "checkmark.circle")
                Label("Reset all network interfaces to automatic DNS & flush cache", systemImage: "checkmark.circle")
                Label("Remove /Applications/BlockerD.app, /usr/local/share/blockerd, logs & pkg receipts", systemImage: "checkmark.circle")
            }
            .font(.system(size: 12))
            .foregroundStyle(.secondary)

            Toggle(isOn: $purgeDataOnUninstall) {
                Text("Also delete saved rules, categories, config & database (/Library/Application Support/BlockerD)")
                    .font(.system(size: 12))
            }
            .toggleStyle(ModernCheckboxStyle())

            Divider()

            HStack {
                Spacer()
                Button("Cancel") {
                    showUninstallSheet = false
                }
                .buttonStyle(ModernSecondaryButtonStyle(size: .regular))
                .disabled(uninstalling)

                Button(uninstalling ? "Uninstalling…" : "Uninstall & Quit") {
                    uninstalling = true
                    Task {
                        let ok = await m.uninstallBlocker(purgeData: purgeDataOnUninstall)
                        if !ok {
                            uninstalling = false
                            showUninstallSheet = false
                        }
                    }
                }
                .buttonStyle(ModernPrimaryButtonStyle(color: .red, size: .regular))
                .disabled(uninstalling)
            }
        }
        .padding(22)
        .frame(width: 470)
    }

    private var portDiscoveryCard: some View {
        ModernCard(title: "Local Port Discovery", systemImage: "dot.radiowaves.left.and.right", badgeColor: .purple) {
            VStack(alignment: .leading, spacing: 10) {
                Text("Ports to check on localhost for containerized or local Blocker servers:")
                    .font(.system(size: 12))
                    .foregroundStyle(.secondary)

                HStack(spacing: 10) {
                    GlassTextField(title: "e.g. 8553, 8082, 5300", text: $m.probePorts, systemImage: "number")
                    Button("Probe Now") { m.scanNetwork() }
                        .buttonStyle(ModernSecondaryButtonStyle(size: .regular, tint: Theme.violet))
                }
            }
        }
    }

    private var aboutCard: some View {
        ModernCard(title: "About BlockerD", systemImage: "info.circle", badgeColor: .blue) {
            VStack(alignment: .leading, spacing: 10) {
                HStack {
                    Text("BlockerD for macOS")
                        .font(.system(size: 14, weight: .bold))
                    Spacer()
                    Text(appVersion)
                        .font(.system(size: 12))
                        .foregroundStyle(.secondary)
                }
                Text("High-performance network-wide ad and tracker blocker with embedded DNS proxy and live web analytics.")
                    .font(.system(size: 12))
                    .foregroundStyle(.secondary)
                Text("Includes MIT-licensed community blocklists from StevenBlack/hosts and The Block List Project.")
                    .font(.system(size: 11))
                    .foregroundStyle(.tertiary)

                Divider()
                    .opacity(0.25)

                HStack(alignment: .center) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Check for updates automatically (daily)")
                            .font(.system(size: 12.5, weight: .semibold))
                        Text("Checks downloads.blockerd.app once per day for new releases. No telemetry is sent.")
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                    }
                    Spacer()
                    Toggle("", isOn: $m.checkForUpdates)
                        .labelsHidden()
                        .toggleStyle(ModernSwitchStyle(color: theme.accent))
                        .fixedSize()
                }

                HStack(spacing: 8) {
                    if m.isUpdatingApp, let status = m.updateStatusMessage {
                        Text(status)
                            .font(.system(size: 11.5, weight: .medium))
                            .foregroundStyle(theme.accent)
                    } else if m.updateAvailable, let latest = m.latestAppVersion {
                        StatusBadge(text: "v\(latest) available", color: theme.accent)
                    } else if let err = m.updateError {
                        Text("Last check failed: \(err)")
                            .font(.system(size: 11))
                            .foregroundStyle(Theme.coral)
                    } else if let checked = m.updateCheckedAt {
                        Text("Up to date · Checked \(checked.formatted(date: .abbreviated, time: .shortened))")
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                    } else {
                        Text("Not checked yet")
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                    }
                    Spacer()
                    if m.updateAvailable, !m.isUpdatingApp {
                        Button(m.copiedBrewUpgrade ? "Copied!" : "Copy brew") {
                            m.copyBrewUpgradeCommand()
                        }
                        .buttonStyle(ModernSecondaryButtonStyle(size: .small))
                        if m.canSelfUpdate {
                            Button("Install & Relaunch") {
                                Task { await m.installUpdateNow() }
                            }
                            .buttonStyle(ModernPrimaryButtonStyle(color: theme.accent, size: .small))
                        } else {
                            Button("Download") {
                                m.openUpdateDownload()
                            }
                            .buttonStyle(ModernPrimaryButtonStyle(color: theme.accent, size: .small))
                        }
                    }
                    if !m.isUpdatingApp {
                        Button(m.isCheckingUpdate ? "Checking…" : "Check Now") {
                            Task { await m.checkForUpdatesNow(force: true) }
                        }
                        .buttonStyle(ModernSecondaryButtonStyle(size: .small))
                        .disabled(m.isCheckingUpdate)
                    }
                }
                if m.isUpdatingApp {
                    if let progress = m.updateProgress {
                        ProgressView(value: progress)
                            .progressViewStyle(.linear)
                            .tint(theme.accent)
                    } else {
                        ProgressView()
                            .progressViewStyle(.linear)
                            .tint(theme.accent)
                    }
                } else if let err = m.updateError, m.updateAvailable {
                    Text(err)
                        .font(.system(size: 11))
                        .foregroundStyle(Theme.coral)
                }
            }
        }
    }
}

// MARK: - Reusable UI Components

struct LocalConnectCard: View {
    @ObservedObject var m: AppModel
    @State private var wantPF = true
    @State private var busy = false

    var body: some View {
        switch m.localState {
        case .needsSetup:
            ModernCard(title: "Local Blocker found", systemImage: "shield.lefthalf.filled", badgeColor: Theme.teal) {
                VStack(alignment: .leading, spacing: 12) {
                    Text("Blocker is running on this Mac, but DNS isn't routed through it yet.")
                        .font(.system(size: 12)).foregroundStyle(.secondary)
                    Toggle(isOn: $wantPF) { Text("Intercept DNS with pf (system DNS settings stay unchanged)") }
                        .toggleStyle(ModernCheckboxStyle())
                    HStack {
                        Button("Not now") { m.setupDismissed = true }
                            .buttonStyle(ModernSecondaryButtonStyle(size: .small))
                        Spacer()
                        Button(busy ? "Connecting…" : "Connect") {
                            busy = true
                            Task { await m.connectLocal(pf: wantPF); busy = false }
                        }
                        .buttonStyle(ModernPrimaryButtonStyle(color: Theme.teal, size: .regular))
                        .disabled(busy || !wantPF)
                    }
                }
            }
        case .notRunning:
            ModernCard(title: "Local Blocker is not running", systemImage: "exclamationmark.triangle.fill", badgeColor: Theme.amber) {
                VStack(alignment: .leading, spacing: 12) {
                    Text("Start the service on this Mac, or connect to a Blocker server on your network.")
                        .font(.system(size: 12)).foregroundStyle(.secondary)
                    HStack {
                        Button("Add a server") { m.selectedSection = .servers }
                            .buttonStyle(ModernSecondaryButtonStyle(size: .small))
                        Spacer()
                        Button("Start local service") { m.installHelper() }
                            .buttonStyle(ModernPrimaryButtonStyle(color: Theme.teal, size: .regular))
                    }
                }
            }
        case .checking, .active:
            EmptyView()
        }
    }
}

struct StatCard: View {
    let title: String
    let value: String
    let subtext: String
    let systemImage: String
    let colors: [Color]

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Image(systemName: systemImage)
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(LinearGradient(colors: colors, startPoint: .top, endPoint: .bottom))
                Text(title)
                    .font(.caption)
                    .foregroundStyle(.white.opacity(0.6))
                Spacer()
            }

            Text(value)
                .font(.system(size: 20, weight: .semibold, design: .rounded))
                .foregroundStyle(.white)
                .minimumScaleFactor(0.7)
                .lineLimit(1)

            Text(subtext)
                .font(.caption2)
                .foregroundStyle(.white.opacity(0.45))
                .lineLimit(1)
        }
        .padding(15)
        .frame(maxWidth: .infinity, alignment: .leading)
        .glassCard(radius: 18)
    }
}

// MARK: - WebView Representation

struct WebView: NSViewRepresentable {
    let url: URL
    let token: String?
    let theme: BlockerTheme

    final class Coordinator {
        var appliedTheme: BlockerTheme?
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    private static func themeScript(for theme: BlockerTheme) -> String {
        let cssLiteral: String
        if let data = try? JSONEncoder().encode(theme.webThemeCSS),
           let str = String(data: data, encoding: .utf8)
        {
            cssLiteral = str
        } else {
            cssLiteral = "\"\""
        }
        return """
        (function(){
          try {
            localStorage.setItem('app-theme', 'dark');
            document.documentElement.setAttribute('data-theme', 'dark');
            var css = \(cssLiteral);
            var apply = function() {
              var el = document.getElementById('blocker-native-theme');
              if (!el) {
                el = document.createElement('style');
                el.id = 'blocker-native-theme';
                (document.head || document.documentElement).appendChild(el);
              }
              el.textContent = css;
            };
            apply();
            if (document.readyState === 'loading') {
              document.addEventListener('DOMContentLoaded', apply, { once: true });
            }
          } catch(e) {}
        })();
        """
    }

    func makeNSView(context: Context) -> WKWebView {
        let cfg = WKWebViewConfiguration()
        if let token, let data = try? JSONEncoder().encode(token), let lit = String(data: data, encoding: .utf8) {
            let js = "try{localStorage.setItem('blocker-token',\(lit))}catch(e){}"
            cfg.userContentController.addUserScript(WKUserScript(source: js, injectionTime: .atDocumentStart, forMainFrameOnly: true))
        }
        cfg.userContentController.addUserScript(WKUserScript(
            source: Self.themeScript(for: theme),
            injectionTime: .atDocumentStart,
            forMainFrameOnly: true
        ))

        let v = WKWebView(frame: .zero, configuration: cfg)
        v.setValue(false, forKey: "drawsBackground")
        v.underPageBackgroundColor = .clear
        context.coordinator.appliedTheme = theme
        v.load(URLRequest(url: url))
        return v
    }

    func updateNSView(_ v: WKWebView, context: Context) {
        guard context.coordinator.appliedTheme != theme else { return }
        context.coordinator.appliedTheme = theme
        let js = Self.themeScript(for: theme)
        v.evaluateJavaScript(js, completionHandler: nil)
    }
}

// MARK: - Menu Bar Content

struct MenuContent: View {
    @EnvironmentObject var m: AppModel
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        HStack {
            Circle()
                .fill(m.healthy ? Color.green : Color.orange)
                .frame(width: 8, height: 8)
            Text(m.headline)
                .fontWeight(.semibold)
        }

        Divider()

        Button("Open Blocker Window…") {
            openWindow(id: "main")
            NSApp.activate(ignoringOtherApps: true)
        }
        .keyboardShortcut("o", modifiers: .command)

        if m.updateAvailable, let latest = m.latestAppVersion {
            Button(m.isUpdatingApp ? "Updating to v\(latest)…" : "Install Update (v\(latest))…") {
                openWindow(id: "main")
                NSApp.activate(ignoringOtherApps: true)
                if m.canSelfUpdate {
                    Task { await m.installUpdateNow() }
                } else {
                    m.openUpdateDownload()
                }
            }
            .disabled(m.isUpdatingApp)
        }

        Divider()

        Toggle("Ad & Tracker Blocking", isOn: Binding(
            get: { m.blocking?.enabled ?? false },
            set: { m.setBlocking($0) }
        ))
        .disabled(m.link != .ready)

        Toggle("Route System DNS", isOn: Binding(
            get: { m.dnsOn },
            set: { m.setDNS($0) }
        ))
        .disabled(m.helper == nil || m.link != .ready)

        Menu("Pause Protection") {
            ForEach(m.pauses, id: \.1) { p in
                Button(p.0) { m.pause(p.1) }
            }
        }
        .disabled(m.link != .ready || m.blocking?.enabled != true)

        Divider()

        Menu("Active Server") {
            ForEach(m.known) { s in
                Toggle(s.name, isOn: Binding(
                    get: { s.id == m.selectedID },
                    set: { _ in m.select(s.id) }
                ))
            }
        }
        .disabled(m.known.isEmpty)

        Button("Open Web Dashboard in Browser…") {
            m.openAdminPortal()
        }
        .disabled(m.server == nil)

        Divider()

        Button("Quit Blocker") {
            NSApplication.shared.terminate(nil)
        }
        .keyboardShortcut("q")
    }
}
