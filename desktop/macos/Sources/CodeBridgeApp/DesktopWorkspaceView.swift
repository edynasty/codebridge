import AppKit
import CodeBridgeIPC
import Darwin
import SwiftUI

private extension DesktopSection {
    var iconTint: Color {
        switch self {
        case .overview: return CBColor.info
        case .activity: return CBColor.teal
        case .messages: return CBColor.purple
        case .projects: return CBColor.info
        case .hub: return CBColor.purple
        case .permissions: return CBColor.positive
        case .connections: return CBColor.warning
        }
    }
}

/// Root view of the formal Apple-style CodeBridge macOS desktop application.
struct DesktopWorkspaceView: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var columnVisibility: NavigationSplitViewVisibility = .all

    var body: some View {
        NavigationSplitView(columnVisibility: $columnVisibility) {
            DesktopSidebarView(viewModel: viewModel)
                .navigationSplitViewColumnWidth(min: 196, ideal: 220, max: 260)
        } detail: {
            detailContent
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(CBWindowBackdrop())
                .navigationTitle(viewModel.selectedSection.title)
                .toolbar {
                    ToolbarItemGroup(placement: .primaryAction) {
                        if viewModel.hasActiveComputerSessions {
                            Button {
                                viewModel.emergencyStopComputer()
                            } label: {
                                Label(
                                    L10n.text("desktop.toolbar.emergency_stop", fallback: "Stop Control"),
                                    systemImage: "hand.raised.fill"
                                )
                            }
                            .tint(CBColor.danger)
                            .help(L10n.text("menu.emergency_stop", fallback: "Stop Agent Control Immediately"))
                            .accessibilityLabel(L10n.text("menu.emergency_stop", fallback: "Stop Agent Control Immediately"))
                        }

                        Button {
                            CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                                viewModel.toggleCommandPalette()
                            }
                        } label: {
                            Label(
                                L10n.text("desktop.toolbar.quick_jump", fallback: "Quick Jump"),
                                systemImage: "magnifyingglass"
                            )
                        }
                        .keyboardShortcut("k", modifiers: .command)
                        .help(L10n.text("desktop.toolbar.quick_jump_help", fallback: "Quick Jump & Commands (⌘K)"))
                        .accessibilityLabel(L10n.text("desktop.toolbar.quick_jump", fallback: "Quick Jump"))

                        Button {
                            viewModel.refreshActiveSection()
                        } label: {
                            Label(L10n.text("common.refresh", fallback: "Refresh"), systemImage: "arrow.clockwise")
                        }
                        .keyboardShortcut("r", modifiers: .command)
                        .help(L10n.text("common.refresh", fallback: "Refresh"))
                        .accessibilityLabel(L10n.text("common.refresh", fallback: "Refresh"))

                        Button {
                            viewModel.onOpenSettings?()
                        } label: {
                            Label(L10n.text("desktop.toolbar.settings", fallback: "Settings"), systemImage: "gearshape")
                        }
                        .help(L10n.text("desktop.settings.title", fallback: "Settings"))
                        .accessibilityLabel(L10n.text("desktop.settings.title", fallback: "Settings"))
                    }
                }
        }
        .navigationSplitViewStyle(.balanced)
        .onChange(of: viewModel.sidebarToggleToken) { _ in
            CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                columnVisibility = (columnVisibility == .detailOnly) ? .all : .detailOnly
            }
        }
        .overlay {
            if viewModel.showCommandPalette {
                CBCommandPaletteOverlay(
                    isPresented: $viewModel.showCommandPalette,
                    items: buildCommandPaletteItems()
                )
                .transition(.opacity)
            }
        }
        .background {
            DesktopKeyboardShortcutsView(
                onSelectSection: { viewModel.selectSection($0) },
                onTriggerFind: { viewModel.triggerFind() }
            )
        }
    }

    private func buildCommandPaletteItems() -> [CBCommandItem] {
        var items: [CBCommandItem] = []
        let navCategory = L10n.text("desktop.palette.cat.navigation", fallback: "Navigate")
        for section in DesktopSection.allCases {
            items.append(CBCommandItem(
                id: "nav.\(section.rawValue)",
                title: section.title,
                subtitle: nil,
                category: navCategory,
                symbolName: section.symbolName,
                tint: section.iconTint,
                shortcutHint: "⌘\(section.shortcutKey)",
                action: { viewModel.selectSection(section) }
            ))
        }

        let channelCategory = L10n.text("desktop.nav.connections", fallback: "Connections")
        let channelSpecs: [(ConnectionsChannelTab, String, String, Color)] = [
            (.embeddedHTTP, L10n.text("desktop.connections.tab.http", fallback: "HTTP MCP"), "server.rack", CBColor.info),
            (.connectedApps, L10n.text("desktop.connections.tab.connected_apps", fallback: "Connected Apps"), "app.connected.to.app.below.fill", CBColor.positive),
            (.remoteHub, L10n.text("desktop.connections.tab.hub", fallback: "Remote Hub"), "point.3.connected.trianglepath.dotted", CBColor.purple),
            (.openaiTunnel, L10n.text("desktop.connections.tab.tunnel", fallback: "OpenAI Tunnel"), "bolt.shield", CBColor.teal),
            (.localService, L10n.text("desktop.connections.tab.local", fallback: "Stdio & Service"), "terminal", CBColor.info),
            (.pluginsSkills, L10n.text("desktop.connections.tab.plugins_skills", fallback: "Plugins & Skills"), "shippingbox", CBColor.warning),
        ]
        for (tab, title, icon, tint) in channelSpecs {
            items.append(CBCommandItem(
                id: "conn.\(tab.rawValue)",
                title: title,
                subtitle: channelCategory,
                category: channelCategory,
                symbolName: icon,
                tint: tint,
                action: { viewModel.openConnections(tab: tab) }
            ))
        }
        items.append(CBCommandItem(
            id: "conn.chrome_ext",
            title: L10n.text("desktop.export.chrome_ext.title", fallback: "Gemini Web Auto-Allow Chrome Extension"),
            subtitle: L10n.text("desktop.connections.tab.plugins_skills", fallback: "Plugins & Skills"),
            category: channelCategory,
            symbolName: "checkmark.shield.fill",
            tint: CBColor.positive,
            action: { viewModel.openConnections(tab: .pluginsSkills) }
        ))

        let hostCategory = L10n.text("desktop.nav.hub", fallback: "Hub")
        for host in viewModel.hubManagedHosts.prefix(10) {
            let note = (host.note ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            items.append(CBCommandItem(
                id: "host.\(host.host_id)",
                title: host.name,
                subtitle: note.isEmpty ? host.host_id : "\(host.host_id) · \(note)",
                category: hostCategory,
                symbolName: host.is_local ? "laptopcomputer" : "server.rack",
                tint: host.is_local ? CBColor.info : CBColor.purple,
                action: { viewModel.openActivityFilteredByHost(host.host_id) }
            ))
        }

        let appCategory = L10n.text("records.sidebar.connected_apps", fallback: "Connected Apps")
        for app in viewModel.unifiedConnectedApps.prefix(10) {
            let filterKey = viewModel.filterKey(for: app)
            items.append(CBCommandItem(
                id: "app.\(app.id)",
                title: app.displayTitleWithNote,
                subtitle: L10n.text("desktop.hub.embedded.view_logs_btn", fallback: "Logs"),
                category: appCategory,
                symbolName: app.appearance.symbolName,
                tint: app.appearance.tintColor,
                action: { viewModel.openActivityFilteredByApp(filterKey) }
            ))
        }

        let projectCategory = L10n.text("desktop.nav.projects", fallback: "Projects")
        for project in viewModel.availableProjects.prefix(10) {
            items.append(CBCommandItem(
                id: "proj.\(project.project_id)",
                title: project.name,
                subtitle: project.roots.first.map { abbreviateHomePath($0.path) },
                category: projectCategory,
                symbolName: "folder.fill",
                tint: CBColor.info,
                action: {
                    viewModel.selectProject(project.project_id)
                    viewModel.selectSection(.projects)
                }
            ))
        }

        let actionCategory = L10n.text("desktop.palette.cat.actions", fallback: "Actions")
        items.append(CBCommandItem(
            id: "act.refresh",
            title: L10n.text("common.refresh", fallback: "Refresh"),
            subtitle: viewModel.selectedSection.title,
            category: actionCategory,
            symbolName: "arrow.clockwise",
            tint: CBColor.info,
            shortcutHint: "⌘R",
            action: { viewModel.refreshActiveSection() }
        ))
        if viewModel.hasAnyRemoteChannelConfigured {
            items.append(CBCommandItem(
                id: "act.reconnect",
                title: L10n.text("desktop.reconnect.button", fallback: "Reconnect"),
                subtitle: L10n.text("desktop.reconnect.help", fallback: "Reconnect active tunnels and remote links without restarting CodeBridge"),
                category: actionCategory,
                symbolName: "arrow.triangle.2.circlepath",
                tint: CBColor.teal,
                action: { viewModel.reconnectChannels(targets: ["all"], reason: "manual") }
            ))
        }
        items.append(CBCommandItem(
            id: "act.copy_mcp",
            title: L10n.text("desktop.connections.copy_json", fallback: "Copy MCP JSON"),
            subtitle: L10n.text("desktop.overview.local_mcp_title", fallback: "Local MCP Stdio Bridge"),
            category: actionCategory,
            symbolName: "doc.on.doc",
            tint: CBColor.purple,
            action: { viewModel.copyMCPConfigToClipboard() }
        ))
        items.append(CBCommandItem(
            id: "act.toggle_sidebar",
            title: L10n.text("menu.view.toggle_sidebar", fallback: "Toggle Sidebar"),
            subtitle: nil,
            category: actionCategory,
            symbolName: "sidebar.left",
            tint: CBColor.neutral,
            shortcutHint: "⌘⌃S",
            action: { viewModel.requestSidebarToggle() }
        ))
        items.append(CBCommandItem(
            id: "act.check_updates",
            title: L10n.text("desktop.update.check_btn", fallback: "Check for Updates"),
            subtitle: "GitHub Release",
            category: actionCategory,
            symbolName: "arrow.down.circle",
            tint: CBColor.positive,
            action: { viewModel.onOpenUpdateSettings?() }
        ))
        items.append(CBCommandItem(
            id: "act.settings",
            title: L10n.text("desktop.settings.title", fallback: "Settings"),
            subtitle: nil,
            category: actionCategory,
            symbolName: "gearshape",
            tint: CBColor.neutral,
            shortcutHint: "⌘,",
            action: { viewModel.onOpenSettings?() }
        ))
        return items
    }

    @ViewBuilder
    private var detailContent: some View {
        DesktopSectionDeckView(
            selectedSection: viewModel.selectedSection,
            viewModel: viewModel
        )
    }
}

/// Hidden ⌘1–⌘7 / ⌘F keyboard shortcut bridge isolated from `DesktopWorkspaceViewModel`
/// so unrelated `@Published` updates never re-diff hidden shortcut buttons.
private struct DesktopKeyboardShortcutsView: View {
    let onSelectSection: (DesktopSection) -> Void
    let onTriggerFind: () -> Void

    var body: some View {
        HStack(spacing: 0) {
            ForEach(DesktopSection.allCases) { section in
                Button(section.title) {
                    onSelectSection(section)
                }
                .keyboardShortcut(KeyEquivalent(Character(section.shortcutKey)), modifiers: .command)
                .opacity(0)
                .frame(width: 0, height: 0)
                .accessibilityHidden(true)
            }
            Button("") {
                onTriggerFind()
            }
            .keyboardShortcut("f", modifiers: .command)
            .opacity(0)
            .frame(width: 0, height: 0)
            .accessibilityHidden(true)
        }
    }
}

/// AppKit-backed lazy section deck that keeps visited sidebar panes warm during active
/// navigation (cutting warm switches from 155–301 ms down to 20–50 ms across all 7 menus)
/// and automatically releases inactive panes after 30 s of idle time (or immediately on
/// window close) so physical memory drops back to a single-pane footprint.
private final class DesktopSectionDeckContainerView: NSView {
    static let trimInactiveNotification = Notification.Name("CodeBridge.DesktopSectionDeck.TrimInactive")
    private let idleTrimDelay: TimeInterval = 30.0

    private var cachedHosts: [DesktopSection: NSHostingView<AnyView>] = [:]
    private var activeSection: DesktopSection?
    private weak var activeHost: NSHostingView<AnyView>?
    private var idleTrimWorkItem: DispatchWorkItem?

    override var isFlipped: Bool { true }

    override init(frame frameRect: NSRect) {
        super.init(frame: frameRect)
        NotificationCenter.default.addObserver(
            self,
            selector: #selector(handleTrimNotification),
            name: Self.trimInactiveNotification,
            object: nil
        )
    }

    required init?(coder: NSCoder) {
        fatalError("DesktopSectionDeckContainerView requires programmatic initialization")
    }

    deinit {
        idleTrimWorkItem?.cancel()
        NotificationCenter.default.removeObserver(self)
    }

    override func layout() {
        super.layout()
        if let activeHost, activeHost.frame != bounds {
            activeHost.frame = bounds
        }
    }

    @MainActor
    func show(section: DesktopSection, builder: (DesktopSection) -> AnyView) {
        if activeSection == section, let activeHost, activeHost.superview === self {
            if activeHost.frame != bounds {
                activeHost.frame = bounds
            }
            return
        }

        if let prev = activeHost, prev.superview === self {
            prev.removeFromSuperview()
        }

        let host: NSHostingView<AnyView>
        if let existing = cachedHosts[section] {
            host = existing
        } else {
            let created = NSHostingView(rootView: builder(section))
            created.sizingOptions = []
            created.translatesAutoresizingMaskIntoConstraints = true
            created.autoresizingMask = [.width, .height]
            cachedHosts[section] = created
            host = created
        }

        host.frame = bounds
        addSubview(host)
        activeSection = section
        activeHost = host
        scheduleIdleTrim()
    }

    private func scheduleIdleTrim() {
        idleTrimWorkItem?.cancel()
        guard cachedHosts.count > 1 else { return }
        let work = DispatchWorkItem { [weak self] in
            self?.trimInactivePanes()
        }
        idleTrimWorkItem = work
        DispatchQueue.main.asyncAfter(deadline: .now() + idleTrimDelay, execute: work)
    }

    @objc private func handleTrimNotification() {
        trimInactivePanes()
    }

    func trimInactivePanes() {
        idleTrimWorkItem?.cancel()
        idleTrimWorkItem = nil
        guard let keep = activeSection, cachedHosts.count > 1 else { return }
        for section in Array(cachedHosts.keys) where section != keep {
            if let victim = cachedHosts.removeValue(forKey: section) {
                victim.removeFromSuperview()
            }
        }
        DispatchQueue.main.async {
            _ = malloc_zone_pressure_relief(nil, 0)
        }
    }
}

private struct DesktopSectionDeckView: NSViewRepresentable {
    let selectedSection: DesktopSection
    let viewModel: DesktopWorkspaceViewModel

    func makeNSView(context: Context) -> DesktopSectionDeckContainerView {
        let container = DesktopSectionDeckContainerView(frame: .zero)
        container.show(section: selectedSection, builder: makePane)
        return container
    }

    func updateNSView(_ container: DesktopSectionDeckContainerView, context: Context) {
        container.show(section: selectedSection, builder: makePane)
    }

    @MainActor
    private func makePane(for section: DesktopSection) -> AnyView {
        switch section {
        case .overview:
            return AnyView(DesktopOverviewPane(viewModel: viewModel))
        case .activity:
            return AnyView(
                RecordsRootView(
                    viewModel: viewModel.recordsViewModel,
                    includeMessagingSection: false,
                    bindRefreshShortcut: false,
                    includeWindowBackdrop: false
                )
            )
        case .messages:
            return AnyView(
                DesktopMessagesPane(
                    recordsViewModel: viewModel.recordsViewModel,
                    dotViewModel: viewModel.recordsViewModel.dotViewModel
                )
            )
        case .projects:
            return AnyView(DesktopProjectsPane(viewModel: viewModel))
        case .hub:
            return AnyView(DesktopHubPane(viewModel: viewModel))
        case .permissions:
            return AnyView(DesktopPermissionsPane(viewModel: viewModel))
        case .connections:
            return AnyView(DesktopConnectionsPane(viewModel: viewModel))
        }
    }
}

// MARK: - Native macOS Translucent Sidebar

private struct DesktopSidebarView: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast
    @State private var footerHovered = false
    @State private var quickJumpHovered = false

    private var appVersionText: String {
        if let override = viewModel.appVersionOverride, !override.isEmpty {
            return override
        }
        let short = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0.1.0"
        let build = Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String
        if let build, !build.isEmpty, build != short {
            return "v\(short) · \(build)"
        }
        return "v\(short)"
    }

    private var connectedMCPClientCount: Int {
        viewModel.unifiedConnectedApps.count
    }

    var body: some View {
        VStack(spacing: 0) {
            // Brand header
            HStack(spacing: 10) {
                if let icon = NSApp?.applicationIconImage {
                    Image(nsImage: icon)
                        .resizable()
                        .interpolation(.high)
                        .frame(width: 30, height: 30)
                        .clipShape(RoundedRectangle(cornerRadius: 7.5, style: .continuous))
                        .shadow(color: Color.black.opacity(colorScheme == .dark ? 0.35 : 0.12), radius: 4, x: 0, y: 2)
                } else {
                    CBIconBadge(
                        systemName: "point.3.connected.trianglepath.dotted",
                        tint: CBColor.info,
                        size: 30,
                        symbolSize: 14,
                        style: .solid
                    )
                }

                VStack(alignment: .leading, spacing: 2) {
                    Text("CodeBridge")
                        .font(.system(size: 14.5, weight: .bold))
                        .foregroundStyle(.primary)
                        .lineLimit(1)
                    Button {
                        viewModel.onOpenUpdateSettings?()
                    } label: {
                        HStack(spacing: 4) {
                            Text(appVersionText)
                                .font(.system(size: 10, weight: .medium, design: .monospaced))
                                .foregroundStyle(viewModel.availableUpdateResult != nil ? CBColor.positive : .secondary)
                                .lineLimit(1)
                            if viewModel.availableUpdateResult != nil {
                                Circle()
                                    .fill(CBColor.positive)
                                    .frame(width: 5, height: 5)
                            }
                        }
                        .padding(.horizontal, 5)
                        .padding(.vertical, 1)
                        .background(Capsule().fill(Color.primary.opacity(0.065)))
                    }
                    .buttonStyle(.plain)
                    .help(
                        viewModel.availableUpdateResult.map {
                            L10n.format("desktop.update.available_title_fmt", fallback: "CodeBridge %@ is available", $0.latestTag)
                        } ?? L10n.text("desktop.update.check_btn", fallback: "Check for Updates")
                    )
                }
                Spacer(minLength: 4)
            }
            .padding(.horizontal, 14)
            .padding(.top, 10)
            .padding(.bottom, 10)

            // Visible Liquid Glass Quick Jump (⌘K) capsule
            Button {
                viewModel.toggleCommandPalette()
            } label: {
                HStack(spacing: 7) {
                    Image(systemName: "magnifyingglass")
                        .font(.system(size: 11.5, weight: .medium))
                        .foregroundStyle(.secondary)
                    Text(L10n.text("desktop.toolbar.quick_jump", fallback: "Quick Jump"))
                        .font(.system(size: 12))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                    Spacer(minLength: 4)
                    Text("⌘K")
                        .font(.system(size: 10, weight: .semibold, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .padding(.horizontal, 5.5)
                        .padding(.vertical, 1.5)
                        .background(
                            Capsule()
                                .fill(Color.primary.opacity(0.075))
                        )
                }
                .padding(.horizontal, 12)
                .frame(height: 32)
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Capsule())
                .cbGlassSurface(in: Capsule(), tint: quickJumpHovered ? Color.primary.opacity(0.06) : nil, interactive: true)
            }
            .buttonStyle(.plain)
            .cbHover($quickJumpHovered)
            .help(L10n.text("desktop.toolbar.quick_jump_help", fallback: "Quick Jump & Commands (⌘K)"))
            .accessibilityLabel(L10n.text("desktop.toolbar.quick_jump", fallback: "Quick Jump"))
            .padding(.horizontal, 12)
            .padding(.bottom, 12)

            // High-craft custom nav list
            ScrollView {
                VStack(alignment: .leading, spacing: CBSpacing.lg) {
                    sidebarSection(
                        title: L10n.text("desktop.sidebar.workspace", fallback: "Workspace"),
                        sections: DesktopSection.workspaceSections
                    )
                    sidebarSection(
                        title: L10n.text("desktop.sidebar.system", fallback: "System"),
                        sections: DesktopSection.systemSections
                    )
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 4)
            }

            // Floating Liquid Glass bottom daemon status dock
            CBGlassContainer(spacing: 6) {
                HStack(spacing: 6) {
                    Button {
                        viewModel.openConnections(tab: .localService)
                    } label: {
                        HStack(spacing: 9) {
                            ZStack {
                                Circle()
                                    .fill(statusDotColor.opacity(0.24))
                                    .frame(width: 14, height: 14)
                                Circle()
                                    .fill(statusDotColor)
                                    .frame(width: 7, height: 7)
                            }
                            VStack(alignment: .leading, spacing: 1) {
                                Text(statusHeadline)
                                    .font(.system(size: 11.5, weight: .semibold))
                                    .foregroundStyle(.primary)
                                    .lineLimit(1)
                                Text(statusSubline)
                                    .font(.system(size: 10))
                                    .foregroundStyle(.secondary)
                                    .lineLimit(1)
                            }
                            Spacer(minLength: 4)
                        }
                        .padding(.horizontal, 8)
                        .padding(.vertical, 6)
                        .background(
                            RoundedRectangle(cornerRadius: 11, style: .continuous)
                                .fill(footerHovered ? CBColor.hoverFill : Color.clear)
                        )
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .cbHover($footerHovered)
                    .accessibilityLabel("\(statusHeadline), \(statusSubline)")

                    Button {
                        viewModel.onOpenSettings?()
                    } label: {
                        Image(systemName: "gearshape")
                            .font(.system(size: 12.5))
                            .frame(width: 16, height: 16)
                    }
                    .cbIconGlassButton()
                    .controlSize(.small)
                    .help(L10n.text("desktop.settings.title", fallback: "Settings"))
                    .accessibilityLabel(L10n.text("desktop.settings.title", fallback: "Settings"))
                }
                .padding(6)
                .cbGlassSurface(
                    in: RoundedRectangle(cornerRadius: 16, style: .continuous),
                    tint: statusDotColor.opacity(0.09),
                    interactive: true
                )
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 10)
        }
        .background(reduceTransparency ? CBColor.canvas : Color.clear)
    }

    private func sidebarSection(title: String, sections: [DesktopSection]) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(title)
                .font(.system(size: 10.5, weight: .semibold))
                .foregroundStyle(.secondary)
                .textCase(.uppercase)
                .padding(.horizontal, 10)
                .padding(.bottom, 2)

            ForEach(sections) { section in
                DesktopSidebarNavRow(
                    section: section,
                    isSelected: viewModel.selectedSection == section,
                    badge: badgeCount(for: section),
                    connectedCount: section == .connections
                        ? connectedMCPClientCount
                        : (section == .hub && viewModel.embeddedHubStatus?.running == true ? viewModel.hubOnlineHostCount : 0),
                    action: { viewModel.selectSection(section) }
                )
            }
        }
    }

    private func badgeCount(for section: DesktopSection) -> Int? {
        switch section {
        case .messages:
            let count = viewModel.recordsViewModel.dotViewModel.unreadInboundCount
            return count > 0 ? count : nil
        case .permissions:
            return viewModel.overview.approvalsPending > 0 ? viewModel.overview.approvalsPending : nil
        default:
            return nil
        }
    }

    private var statusDotColor: Color {
        if viewModel.overview.connected {
            if viewModel.overview.daemonTCCSafe == false { return CBColor.danger }
            return CBColor.positive
        }
        return viewModel.overviewLoading ? CBColor.warning : CBColor.neutral.opacity(0.55)
    }

    private var statusHeadline: String {
        if viewModel.overview.connected {
            return L10n.text("desktop.status.daemon_running", fallback: "Service Running")
        }
        return viewModel.overviewLoading
            ? L10n.text("menu.connection.connecting", fallback: "Connecting…")
            : L10n.text("desktop.status.daemon_offline", fallback: "Service Offline")
    }

    private var statusSubline: String {
        if !viewModel.overview.connected {
            return L10n.text("desktop.status.install_hint", fallback: "Install in Connections")
        }
        if viewModel.embeddedHubStatus?.running == true {
            let count = connectedMCPClientCount
            if count > 0 {
                return L10n.format("desktop.overview.apps_connected_short", fallback: "%d app(s) live", count)
            }
            return L10n.text("desktop.overview.http_mcp_live", fallback: "HTTP MCP Ready")
        }
        if viewModel.overview.tunnelState == "running" {
            return L10n.text("desktop.status.tunnel_live", fallback: "Tunnel Connected")
        }
        return L10n.text("desktop.status.local_ready", fallback: "Local MCP Ready")
    }
}

// MARK: - Overview Pane

struct DesktopOverviewPane: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var onboardingExpanded = false

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: CBSpacing.xl) {
                heroCommandDeck

                if viewModel.shouldShowUpdateBanner {
                    updateAvailableBanner
                }

                if let degraded = viewModel.degradedRemoteChannelSummary {
                    remoteChannelDegradedBanner(message: degraded)
                }

                if viewModel.shouldShowNotificationBanner {
                    notificationPromptBanner
                }

                if viewModel.shouldShowOnboarding {
                    onboardingSection
                }

                if let msg = viewModel.serviceActionMessage {
                    InlineStatusBanner(text: msg, isError: viewModel.serviceActionIsError) {
                        viewModel.serviceActionMessage = nil
                    }
                }

                channelsStrip

                CBAdaptiveColumns(minColumnWidth: 320, spacing: CBSpacing.xl, maxColumns: 2) {
                    authorizationsSummarySection
                    hostAndBridgeSection
                }

                telemetrySummarySection
            }
            .modifier(CBAdaptiveCanvasModifier(maxWidth: 1360, horizontalPadding: CBSpacing.page, verticalPadding: CBSpacing.xl))
        }
        .cbScrollEdgeSoft()
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .onAppear {
            if !viewModel.daemonStepDone {
                onboardingExpanded = true
            }
        }
    }

    private var heroCommandDeck: some View {
        let stats = viewModel.recordsViewModel.stats
        return CBCard(accentGlow: overviewStatusBadgeTint, padding: CBSpacing.xl) {
            VStack(alignment: .leading, spacing: CBSpacing.lg) {
                CBAdaptiveSplitRow(
                    minLeadingWidth: 295,
                    spacing: CBSpacing.lg,
                    verticalSpacing: CBSpacing.md,
                    verticalAlignment: .center
                ) {
                    HStack(alignment: .center, spacing: CBSpacing.lg) {
                        CBIconBadge(
                            systemName: "bolt.horizontal.circle.fill",
                            tint: overviewStatusBadgeTint,
                            size: 38,
                            symbolSize: 17,
                            style: .solid
                        )

                        VStack(alignment: .leading, spacing: 4) {
                            CBWrapLayout(spacing: CBSpacing.md, lineSpacing: CBSpacing.xs) {
                                Text(L10n.text("desktop.overview.heading", fallback: "CodeBridge on This Mac"))
                                    .font(.system(size: 20, weight: .bold))
                                    .foregroundStyle(.primary)

                                CBStatusBadge(
                                    text: overviewStatusBadgeText,
                                    tint: overviewStatusBadgeTint
                                )
                            }

                            Text(overviewSubtitle)
                                .font(.system(size: 12))
                                .foregroundStyle(.secondary)
                                .monospacedDigit()
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)

                    headerBannerActions
                }

                Divider().opacity(0.5)

                CBAdaptiveColumns(minColumnWidth: 145, spacing: 10, maxColumns: 4) {
                    CBMetricCell(
                        label: L10n.text("records.kpi.total", fallback: "Total Calls"),
                        value: "\(stats.total_count)",
                        icon: "waveform.path",
                        accentTint: CBColor.info
                    )
                    CBMetricCell(
                        label: L10n.text("desktop.overview.success_rate", fallback: "Success Rate"),
                        value: TokenFormat.successRate(stats),
                        tint: stats.total_count > 0 && (stats.error_count + stats.denied_count) == 0 ? CBColor.positive : .primary,
                        icon: "checkmark.circle",
                        accentTint: stats.total_count > 0 && (stats.error_count + stats.denied_count) == 0 ? CBColor.positive : CBColor.warning
                    )
                    CBMetricCell(
                        label: L10n.text("desktop.overview.est_tokens", fallback: "Est. Tokens"),
                        value: stats.total_tokens > 0 ? "~\(TokenFormat.tokens(stats.total_tokens))" : "—",
                        icon: "sparkles",
                        accentTint: CBColor.purple
                    )
                    CBMetricCell(
                        label: L10n.text("records.kpi.latency", fallback: "Avg Latency"),
                        value: stats.total_count > 0 ? RecordsViewModel.formatDuration(stats.avg_duration_ms) : "—",
                        icon: "gauge.with.dots.needle.33percent",
                        accentTint: CBColor.teal
                    )
                }
            }
        }
    }

    @ViewBuilder
    private var headerBannerActions: some View {
        CBGlassContainer(spacing: 4) {
            if !viewModel.overview.connected || !viewModel.overview.daemonBinaryInstalled {
                Button {
                    viewModel.installOrUpdateBackgroundService()
                } label: {
                    if viewModel.serviceActionBusy {
                        ProgressView().controlSize(.small)
                    } else {
                        Label(
                            L10n.text("desktop.overview.install_service", fallback: "Install Background Service"),
                            systemImage: "arrow.down.circle"
                        )
                    }
                }
                .cbPrimaryButton()
                .controlSize(.small)
                .fixedSize(horizontal: true, vertical: false)
                .disabled(viewModel.serviceActionBusy)
            } else {
                HStack(spacing: CBSpacing.md) {
                    if viewModel.hasAnyRemoteChannelConfigured {
                        Button {
                            viewModel.reconnectChannels(targets: ["all"], reason: "manual")
                        } label: {
                            if viewModel.isReconnectingAnyChannel {
                                ProgressView().controlSize(.small)
                            } else {
                                Label(
                                    L10n.text("desktop.reconnect.button", fallback: "Reconnect"),
                                    systemImage: "arrow.triangle.2.circlepath"
                                )
                            }
                        }
                        .cbSecondaryButton()
                        .controlSize(.small)
                        .fixedSize(horizontal: true, vertical: false)
                        .disabled(viewModel.isReconnectingAnyChannel)
                        .help(L10n.text("desktop.reconnect.help", fallback: "Reconnect active tunnels and remote links without restarting CodeBridge"))
                    }

                    Button {
                        viewModel.openConnections(tab: .embeddedHTTP)
                    } label: {
                        Label(L10n.text("desktop.overview.manage_channels", fallback: "Channels"), systemImage: "network")
                    }
                    .cbSecondaryButton()
                    .controlSize(.small)
                    .fixedSize(horizontal: true, vertical: false)

                    Button {
                        viewModel.selectSection(.activity)
                    } label: {
                        Label(L10n.text("desktop.overview.open_activity", fallback: "Open Activity"), systemImage: "waveform.path.ecg")
                    }
                    .cbPrimaryButton()
                    .controlSize(.small)
                    .fixedSize(horizontal: true, vertical: false)
                }
            }
        }
    }

    private var overviewStatusBadgeText: String {
        if !viewModel.overview.connected {
            return L10n.text("menu.connection.disconnected", fallback: "Not connected")
        }
        if viewModel.networkOffline {
            return L10n.text("menu.connection.network_offline", fallback: "Network Offline")
        }
        if viewModel.degradedRemoteChannelSummary != nil {
            return L10n.text("menu.connection.reconnecting", fallback: "Reconnecting…")
        }
        return L10n.text("menu.connection.connected", fallback: "Connected")
    }

    private var overviewStatusBadgeTint: Color {
        if !viewModel.overview.connected || viewModel.networkOffline || viewModel.degradedRemoteChannelSummary != nil {
            return CBColor.warning
        }
        return CBColor.positive
    }

    private func remoteChannelDegradedBanner(message: String) -> some View {
        let tint = viewModel.networkOffline ? CBColor.danger : CBColor.warning
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        return HStack(spacing: 12) {
            CBIconBadge(
                systemName: viewModel.networkOffline ? "wifi.slash" : "arrow.triangle.2.circlepath.circle.fill",
                tint: tint,
                size: 28,
                symbolSize: 13
            )
            Text(message)
                .font(.system(size: 12.5))
                .foregroundStyle(.primary)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 8)
            if viewModel.overview.connected && !viewModel.networkOffline {
                Button {
                    viewModel.reconnectChannels(targets: ["all"], reason: "manual")
                } label: {
                    if viewModel.isReconnectingAnyChannel {
                        ProgressView().controlSize(.small)
                    } else {
                        Label(
                            L10n.text("desktop.reconnect.now", fallback: "Reconnect Now"),
                            systemImage: "arrow.triangle.2.circlepath"
                        )
                    }
                }
                .cbPrimaryButton()
                .controlSize(.small)
                .disabled(viewModel.isReconnectingAnyChannel)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 11)
        .background {
            ZStack {
                shape.fill(CBColor.surfaceElevated)
                shape.fill(tint.opacity(0.10))
            }
            .clipShape(shape)
        }
        .overlay(
            shape.strokeBorder(tint.opacity(0.26), lineWidth: 0.75)
        )
    }

    private var overviewSubtitle: String {
        if !viewModel.overview.connected {
            return L10n.text(
                "desktop.overview.subtitle_offline",
                fallback: "Install or start the background daemon to bridge local MCP clients and ChatGPT."
            )
        }
        let pid = viewModel.overview.launchAgentPID.map { "PID \($0)" } ?? "LaunchAgent"
        let activeChannels = [
            viewModel.embeddedHubStatus?.running == true,
            viewModel.hubLinkStatus?.connected == true,
            viewModel.overview.tunnelState == "running",
        ].filter { $0 }.count
        let channelText = activeChannels > 0
            ? L10n.format("desktop.overview.active_channels", fallback: "%d active channel(s)", activeChannels)
            : L10n.text("desktop.status.local_ready", fallback: "Local MCP Ready")
        return "\(pid) · Schema v\(viewModel.overview.schemaVersion) · \(channelText)"
    }

    private var notificationPromptBanner: some View {
        let denied = viewModel.notificationAuthState == .denied
        let tint = denied ? CBColor.warning : CBColor.info
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        return HStack(spacing: 12) {
            CBIconBadge(systemName: "bell.badge.fill", tint: tint, size: 28, symbolSize: 13)
            VStack(alignment: .leading, spacing: 2) {
                Text(
                    denied
                        ? L10n.text("desktop.overview.notify_denied_title", fallback: "macOS notifications are currently blocked for CodeBridge")
                        : L10n.text("desktop.overview.notify_prompt_title", fallback: "Enable macOS notifications for task completions & messages")
                )
                .font(.system(size: 12.5, weight: .semibold))
                .foregroundStyle(.primary)
                Text(
                    denied
                        ? L10n.text("desktop.overview.notify_denied_detail", fallback: "Open System Settings → Notifications and allow CodeBridge so completed runs and hooks can alert you.")
                        : L10n.text("desktop.overview.notify_prompt_detail", fallback: "Get instant macOS alerts with sound when AI tasks, webhooks, or approvals arrive.")
                )
                .font(.system(size: 11.5))
                .foregroundStyle(.secondary)
            }
            Spacer(minLength: 8)
            if denied {
                Button(L10n.text("desktop.tcc.open_settings", fallback: "System Settings")) {
                    viewModel.openSystemNotificationSettings()
                }
                .cbPrimaryButton()
                .controlSize(.small)
            } else {
                Button(L10n.text("desktop.settings.notifications.enable_btn", fallback: "Enable Notifications")) {
                    viewModel.requestNotificationPermission()
                }
                .cbPrimaryButton()
                .controlSize(.small)
            }
            Button {
                viewModel.preferences.notificationPromptDismissed = true
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 10.5, weight: .semibold))
                    .foregroundStyle(.secondary)
                    .frame(width: 24, height: 24)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(L10n.text("common.close", fallback: "Close"))
            .help(L10n.text("desktop.onboarding.dismiss", fallback: "Hide"))
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 11)
        .background {
            ZStack {
                shape.fill(CBColor.surfaceElevated)
                shape.fill(tint.opacity(0.10))
            }
            .clipShape(shape)
        }
        .overlay(
            shape.strokeBorder(tint.opacity(0.26), lineWidth: 0.75)
        )
    }

    // MARK: - 3-Column Live Channels Strip

    private var channelsStrip: some View {
        let embeddedRunning = viewModel.embeddedHubStatus?.running == true
        let cfEnabled = viewModel.cfTunnelStatus?.enabled == true
        let cfState = viewModel.cfTunnelStatus?.state ?? "stopped"
        let cfDegraded = cfEnabled && cfState != "running" && cfState != "waiting_for_hub"
        let connectedApps = viewModel.unifiedConnectedApps.count
        let hubConnected = viewModel.hubLinkStatus?.connected == true
        let hubConfigured = viewModel.hubLinkStatus?.configured == true
        let tunnelState = viewModel.tunnelStatus?.state ?? viewModel.overview.tunnelState
        let tunnelRunning = tunnelState == "running"

        return CBAdaptiveColumns(minColumnWidth: 205, spacing: CBSpacing.lg, maxColumns: 3) {
            overviewHTTPTile(embeddedRunning: embeddedRunning, cfDegraded: cfDegraded, connectedApps: connectedApps)
            overviewHubTile(hubConnected: hubConnected, hubConfigured: hubConfigured)
            overviewTunnelTile(tunnelState: tunnelState, tunnelRunning: tunnelRunning)
        }
    }

    private func overviewHTTPTile(embeddedRunning: Bool, cfDegraded: Bool, connectedApps: Int) -> some View {
        let active = embeddedRunning || cfDegraded
        return CBInteractiveTile(accentTint: cfDegraded ? CBColor.warning : CBColor.info, isActive: active) {
            viewModel.openConnections(tab: .embeddedHTTP)
        } content: {
            VStack(alignment: .leading, spacing: 10) {
                HStack(spacing: CBSpacing.md) {
                    CBIconBadge(
                        systemName: "server.rack",
                        tint: active ? (cfDegraded ? CBColor.warning : CBColor.info) : CBColor.neutral,
                        size: 28,
                        symbolSize: 13
                    )
                    Spacer()
                    CBStatusBadge(
                        text: cfDegraded
                            ? L10n.text("desktop.cf.state.restarting", fallback: "Retrying…")
                            : (embeddedRunning
                                ? L10n.text("desktop.hub.embedded.running", fallback: "Running")
                                : L10n.text("desktop.hub.embedded.stopped", fallback: "Stopped")),
                        tint: cfDegraded ? CBColor.warning : (embeddedRunning ? CBColor.positive : CBColor.neutral),
                        compact: true
                    )
                }
                VStack(alignment: .leading, spacing: 3) {
                    Text(L10n.text("desktop.overview.channel_http", fallback: "Built-in HTTP MCP"))
                        .font(.system(size: 13, weight: .semibold))
                        .foregroundStyle(active ? .primary : .secondary)
                    Text(embeddedRunning ? viewModel.embeddedMCPURL : L10n.text("desktop.overview.channel_http_hint", fallback: "For Muse, Gemini, Cursor & Claude"))
                        .font(.system(size: 11.5, design: embeddedRunning ? .monospaced : .default))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                HStack {
                    if cfDegraded {
                        Label(
                            L10n.text("desktop.overview.cf_reconnecting_short", fallback: "Cloudflare tunnel reconnecting"),
                            systemImage: "exclamationmark.triangle.fill"
                        )
                        .font(.system(size: 11.5, weight: .medium))
                        .foregroundStyle(CBColor.warning)
                        .lineLimit(1)
                    } else if embeddedRunning {
                        Label(
                            L10n.format("desktop.overview.apps_connected_short", fallback: "%d app(s) live", connectedApps),
                            systemImage: "app.connected.to.app.below.fill"
                        )
                        .font(.system(size: 11.5, weight: .medium))
                        .foregroundStyle(connectedApps > 0 ? CBColor.positive : .secondary)
                    } else {
                        Text(L10n.text("desktop.overview.configure", fallback: "Configure"))
                            .font(.system(size: 11.5, weight: .medium))
                            .foregroundStyle(Color.accentColor)
                    }
                    Spacer()
                    Image(systemName: "chevron.right")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(.tertiary)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func overviewHubTile(hubConnected: Bool, hubConfigured: Bool) -> some View {
        let active = hubConnected || hubConfigured
        return CBInteractiveTile(accentTint: CBColor.purple, isActive: hubConnected) {
            viewModel.openConnections(tab: .remoteHub)
        } content: {
            VStack(alignment: .leading, spacing: 10) {
                HStack(spacing: CBSpacing.md) {
                    CBIconBadge(
                        systemName: "point.3.connected.trianglepath.dotted",
                        tint: active ? CBColor.purple : CBColor.neutral,
                        size: 28,
                        symbolSize: 13
                    )
                    Spacer()
                    CBStatusBadge(
                        text: hubConnected
                            ? L10n.text("desktop.hub.state.connected", fallback: "Connected")
                            : (hubConfigured
                                ? L10n.text("desktop.hub.state.connecting", fallback: "Connecting…")
                                : L10n.text("desktop.hub.state.not_configured", fallback: "Not Configured")),
                        tint: hubConnected ? CBColor.positive : (hubConfigured ? CBColor.warning : CBColor.neutral),
                        compact: true
                    )
                }
                VStack(alignment: .leading, spacing: 3) {
                    Text(L10n.text("desktop.overview.channel_hub", fallback: "Multi-PC Remote Hub"))
                        .font(.system(size: 13, weight: .semibold))
                        .foregroundStyle(active ? .primary : .secondary)
                    Text(viewModel.hubLinkStatus?.hub_url ?? L10n.text("desktop.overview.channel_hub_hint", fallback: "Manage multiple Macs & servers"))
                        .font(.system(size: 11.5, design: viewModel.hubLinkStatus?.hub_url != nil ? .monospaced : .default))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                HStack {
                    Text(viewModel.hubLinkStatus?.host_name ?? L10n.text("desktop.overview.pair_hub_hint", fallback: "Pair remote Hub"))
                        .font(.system(size: 11.5, weight: .medium))
                        .foregroundStyle(hubConnected ? .secondary : Color.accentColor)
                        .lineLimit(1)
                    Spacer()
                    Image(systemName: "chevron.right")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(.tertiary)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func overviewTunnelTile(tunnelState: String, tunnelRunning: Bool) -> some View {
        let active = tunnelRunning || viewModel.overview.tunnelConfigured
        return CBInteractiveTile(accentTint: CBColor.teal, isActive: tunnelRunning) {
            viewModel.openConnections(tab: .openaiTunnel)
        } content: {
            VStack(alignment: .leading, spacing: 10) {
                HStack(spacing: CBSpacing.md) {
                    CBIconBadge(
                        systemName: "bolt.shield",
                        tint: active ? CBColor.teal : CBColor.neutral,
                        size: 28,
                        symbolSize: 13
                    )
                    Spacer()
                    CBStatusBadge(
                        text: localizedTunnelState(tunnelState),
                        tint: tunnelRunning ? CBColor.positive : (viewModel.overview.tunnelConfigured ? CBColor.warning : CBColor.neutral),
                        compact: true
                    )
                }
                VStack(alignment: .leading, spacing: 3) {
                    Text(L10n.text("desktop.overview.tunnel_label", fallback: "OpenAI Secure Tunnel"))
                        .font(.system(size: 13, weight: .semibold))
                        .foregroundStyle(active ? .primary : .secondary)
                    Text(viewModel.tunnelStatus?.tunnel_id ?? L10n.text("desktop.overview.channel_tunnel_hint", fallback: "Direct ChatGPT cloud bridge"))
                        .font(.system(size: 11.5, design: viewModel.tunnelStatus?.tunnel_id != nil ? .monospaced : .default))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                HStack {
                    Text(tunnelRunning
                         ? L10n.text("desktop.status.tunnel_live", fallback: "Tunnel Connected")
                         : L10n.text("desktop.overview.configure", fallback: "Configure"))
                        .font(.system(size: 11.5, weight: .medium))
                        .foregroundStyle(tunnelRunning ? CBColor.positive : Color.accentColor)
                    Spacer()
                    Image(systemName: "chevron.right")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(.tertiary)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    // MARK: - Onboarding Progress Strip (Compact Collapsible)

    private var onboardingDoneCount: Int {
        [viewModel.daemonStepDone, viewModel.connectionStepDone, viewModel.workspaceStepDone].filter { $0 }.count
    }

    private var onboardingSection: some View {
        let done = onboardingDoneCount
        return CBCard(
            title: L10n.text("desktop.onboarding.title", fallback: "Get Started"),
            subtitle: L10n.format("desktop.onboarding.progress", fallback: "%d of 3 steps complete", done),
            icon: "checklist",
            iconTint: CBColor.info,
            padding: CBSpacing.lg + 2
        ) {
            HStack(spacing: CBSpacing.md) {
                Button {
                    CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                        onboardingExpanded.toggle()
                    }
                } label: {
                    Label(
                        onboardingExpanded
                            ? L10n.text("desktop.onboarding.collapse", fallback: "Collapse")
                            : L10n.text("desktop.onboarding.expand", fallback: "Show Steps"),
                        systemImage: onboardingExpanded ? "chevron.up" : "chevron.down"
                    )
                    .font(.system(size: 11.5, weight: .medium))
                }
                .cbSecondaryButton()
                .controlSize(.small)

                Button(L10n.text("desktop.onboarding.dismiss", fallback: "Hide")) {
                    viewModel.preferences.onboardingDismissed = true
                }
                .buttonStyle(.plain)
                .font(.system(size: 12))
                .foregroundStyle(.secondary)
            }
        } content: {
            if onboardingExpanded {
                VStack(spacing: 0) {
                    onboardingRow(
                        done: viewModel.daemonStepDone,
                        title: L10n.text("desktop.onboarding.step1.title", fallback: "Install & verify background service"),
                        detail: L10n.text("desktop.onboarding.step1.detail", fallback: "Installs the signed codebridged LaunchAgent outside the app bundle for TCC isolation."),
                        actionTitle: viewModel.daemonStepDone
                            ? L10n.text("common.done", fallback: "Ready")
                            : L10n.text("desktop.onboarding.step1.action", fallback: "Install Service"),
                        disabled: viewModel.daemonStepDone || viewModel.serviceActionBusy
                    ) {
                        viewModel.installOrUpdateBackgroundService()
                    }

                    Divider().opacity(0.6).padding(.leading, 32)

                    onboardingRow(
                        done: viewModel.connectionStepDone,
                        title: L10n.text("desktop.onboarding.step2.title", fallback: "Connect a local MCP client or ChatGPT Tunnel"),
                        detail: L10n.text("desktop.onboarding.step2.detail", fallback: "Copy the mcp-stdio JSON for Claude / Cursor / Codex, or configure your OpenAI Secure MCP Tunnel."),
                        actionTitle: L10n.text("desktop.onboarding.step2.action", fallback: "Configure"),
                        disabled: false
                    ) {
                        viewModel.selectSection(.connections)
                    }

                    Divider().opacity(0.6).padding(.leading, 32)

                    onboardingRow(
                        done: viewModel.workspaceStepDone,
                        title: L10n.text("desktop.onboarding.step3.title", fallback: "Grant explicit workspace permissions"),
                        detail: L10n.text("desktop.onboarding.step3.detail", fallback: "Choose which folders, shell tools, or desktop screens this Mac explicitly authorizes."),
                        actionTitle: L10n.text("desktop.onboarding.step3.action", fallback: "Review Permissions"),
                        disabled: false
                    ) {
                        viewModel.selectSection(.permissions)
                    }
                }
            } else {
                GeometryReader { geo in
                    ZStack(alignment: .leading) {
                        Capsule()
                            .fill(Color.primary.opacity(0.08))
                        Capsule()
                            .fill(CBColor.info)
                            .frame(width: geo.size.width * CGFloat(done) / 3.0)
                    }
                }
                .frame(height: 5)
                .accessibilityLabel(L10n.format("desktop.onboarding.progress", fallback: "%d of 3 steps complete", done))
            }
        }
    }

    private func onboardingRow(
        done: Bool,
        title: String,
        detail: String,
        actionTitle: String,
        disabled: Bool,
        action: @escaping () -> Void
    ) -> some View {
        HStack(alignment: .center, spacing: 12) {
            Image(systemName: done ? "checkmark.circle.fill" : "circle")
                .font(.system(size: 16, weight: .medium))
                .foregroundStyle(done ? CBColor.positive : CBColor.neutral.opacity(0.55))
                .frame(width: 20)

            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(.system(size: 12.5, weight: .medium))
                    .foregroundStyle(.primary)
                Text(detail)
                    .font(.system(size: 11.5))
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }

            Spacer(minLength: 12)

            Button(actionTitle, action: action)
                .cbSecondaryButton()
                .controlSize(.small)
                .disabled(disabled)
        }
        .padding(.vertical, 9)
    }

    // MARK: - 2-Column Posture Cards

    private var authorizationsSummarySection: some View {
        CBCard(
            title: L10n.text("desktop.overview.permissions_section", fallback: "Local Authorizations"),
            icon: "lock.shield",
            iconTint: CBColor.positive,
            fillHeight: true
        ) {
            Button(L10n.text("desktop.overview.configure", fallback: "Configure")) {
                viewModel.selectSection(.permissions)
            }
            .cbSecondaryButton()
            .controlSize(.small)
            .font(.system(size: 11.5, weight: .medium))
        } content: {
            VStack(spacing: 0) {
                postureRow(
                    icon: "folder",
                    label: L10n.text("files.title", fallback: "Files Access"),
                    value: viewModel.effectiveFilesGrant != nil
                        ? (viewModel.effectiveFilesGrant?.broad == true
                            ? L10n.text("desktop.perm.broad", fallback: "Broad Access")
                            : L10n.format("desktop.perm.folders_count", fallback: "%d folder(s)", viewModel.effectiveFilesGrant?.roots.count ?? 0))
                        : L10n.text("desktop.perm.off", fallback: "Off"),
                    tint: viewModel.effectiveFilesGrant != nil ? CBColor.positive : CBColor.neutral,
                    onTap: { viewModel.selectSection(.permissions) }
                )
                Divider().opacity(0.55)
                postureRow(
                    icon: "terminal",
                    label: L10n.text("shell.title", fallback: "Shell Access"),
                    value: viewModel.effectiveShellGrant != nil
                        ? L10n.text("desktop.perm.enabled", fallback: "Enabled")
                        : L10n.text("desktop.perm.off", fallback: "Off"),
                    tint: viewModel.effectiveShellGrant != nil ? CBColor.positive : CBColor.neutral,
                    onTap: { viewModel.selectSection(.permissions) }
                )
                Divider().opacity(0.55)
                postureRow(
                    icon: "display",
                    label: L10n.text("desktop.window.title", fallback: "Desktop Access"),
                    value: viewModel.effectiveComputerGrant.map {
                        $0.can_input
                            ? L10n.text("desktop.perm.control", fallback: "Viewing & Control")
                            : L10n.text("desktop.perm.observe", fallback: "Screen Viewing")
                    } ?? L10n.text("desktop.perm.off", fallback: "Off"),
                    tint: viewModel.effectiveComputerGrant != nil ? CBColor.positive : CBColor.neutral,
                    onTap: { viewModel.selectSection(.permissions) }
                )
                Divider().opacity(0.55)
                postureRow(
                    icon: "checkmark.seal",
                    label: L10n.text("desktop.overview.pending_approvals", fallback: "Pending Approvals"),
                    value: "\(viewModel.overview.approvalsPending)",
                    tint: viewModel.overview.approvalsPending > 0 ? CBColor.warning : CBColor.neutral,
                    onTap: { viewModel.selectSection(.permissions) }
                )
                Spacer(minLength: 0)
            }
        }
    }

    private var hostAndBridgeSection: some View {
        CBCard(
            title: L10n.text("desktop.overview.service_section", fallback: "Host & Local Bridge"),
            icon: "desktopcomputer",
            iconTint: CBColor.info,
            fillHeight: true
        ) {
            Button(L10n.text("desktop.overview.manage", fallback: "Manage")) {
                viewModel.openConnections(tab: .localService)
            }
            .cbSecondaryButton()
            .controlSize(.small)
            .font(.system(size: 11.5, weight: .medium))
        } content: {
            VStack(alignment: .leading, spacing: 0) {
                postureRow(
                    icon: "bolt.circle",
                    label: L10n.text("desktop.overview.daemon_label", fallback: "Background Daemon"),
                    value: viewModel.overview.connected
                        ? L10n.text("desktop.status.daemon_running", fallback: "Service Running")
                        : L10n.text("desktop.status.daemon_offline", fallback: "Service Offline"),
                    tint: viewModel.overview.connected ? CBColor.positive : CBColor.warning
                )
                Divider().opacity(0.55)
                postureRow(
                    icon: "checkmark.shield",
                    label: L10n.text("desktop.overview.tcc_guard", fallback: "Daemon TCC Guard"),
                    value: viewModel.overview.daemonTCCSafe == true
                        ? L10n.text("desktop.overview.tcc_safe", fallback: "Isolated (Safe)")
                        : (viewModel.overview.daemonTCCSafe == false
                            ? L10n.text("desktop.overview.tcc_conflict", fallback: "Conflict Detected")
                            : "—"),
                    tint: viewModel.overview.daemonTCCSafe == true ? CBColor.positive : (viewModel.overview.daemonTCCSafe == false ? CBColor.danger : CBColor.neutral)
                )
                Divider().opacity(0.55)
                postureRow(
                    icon: "folder.badge.gearshape",
                    label: L10n.text("desktop.overview.projects_label", fallback: "Registered Projects"),
                    value: "\(viewModel.projects.count)",
                    tint: .primary
                )
                Divider().opacity(0.55)
                appUpdatePostureRow

                Divider().opacity(0.55).padding(.bottom, 10)

                HStack(spacing: 8) {
                    CBCopyableChip(value: "\(viewModel.daemonBinaryPath) mcp-stdio")
                        .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
                    Button {
                        viewModel.copyMCPConfigToClipboard()
                    } label: {
                        Label(
                            viewModel.copiedMCPConfig
                                ? L10n.text("desktop.copied", fallback: "Copied")
                                : L10n.text("desktop.connections.copy_json", fallback: "Copy JSON"),
                            systemImage: viewModel.copiedMCPConfig ? "checkmark" : "doc.on.doc"
                        )
                        .font(.system(size: 11, weight: .medium))
                    }
                    .cbSecondaryButton()
                    .controlSize(.small)
                    .fixedSize()
                }
            }
        }
    }

    private var appUpdatePostureRow: some View {
        let currentShort = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0.1.0"
        return HStack(spacing: 9) {
            Image(systemName: "arrow.down.circle")
                .font(.system(size: 12))
                .foregroundStyle(.secondary)
                .frame(width: 16)
            Text(L10n.text("desktop.update.overview_row", fallback: "App Version"))
                .font(.system(size: 12.5))
                .foregroundStyle(.secondary)
            Spacer(minLength: 8)
            if let avail = viewModel.availableUpdateResult {
                Text("v\(currentShort) → \(avail.latestTag)")
                    .font(.system(size: 12, weight: .semibold, design: .monospaced))
                    .foregroundStyle(CBColor.positive)
                    .monospacedDigit()
                Button(
                    avail.installMode == .directAppSwap
                        ? L10n.text("desktop.update.update_now", fallback: "Update Now")
                        : L10n.text("desktop.update.download_pkg", fallback: "Download Installer")
                ) {
                    viewModel.startUpdateInstallOrDownload()
                }
                .cbPrimaryButton()
                .controlSize(.mini)
                .fixedSize(horizontal: true, vertical: false)
                .disabled(viewModel.updatePhase.isBusy)
            } else {
                Text("v\(currentShort)")
                    .font(.system(size: 12, weight: .semibold, design: .monospaced))
                    .foregroundStyle(.primary)
                    .monospacedDigit()
                Button {
                    viewModel.onOpenUpdateSettings?()
                } label: {
                    if case .checking = viewModel.updatePhase {
                        ProgressView().controlSize(.mini)
                    } else {
                        Text(L10n.text("desktop.update.check_short", fallback: "Check"))
                    }
                }
                .cbSecondaryButton()
                .controlSize(.mini)
                .fixedSize(horizontal: true, vertical: false)
                .disabled(viewModel.updatePhase.isBusy)
            }
        }
        .padding(.vertical, 8)
    }

    @ViewBuilder
    private var updateAvailableBanner: some View {
        let res = viewModel.updatePhase.latestResult
        CBCard(accentGlow: CBColor.positive, padding: CBSpacing.lg) {
            VStack(alignment: .leading, spacing: CBSpacing.md) {
                CBAdaptiveSplitRow(
                    minLeadingWidth: 260,
                    spacing: CBSpacing.md,
                    verticalSpacing: CBSpacing.sm,
                    verticalAlignment: .center
                ) {
                    HStack(alignment: .center, spacing: CBSpacing.md) {
                        CBIconBadge(
                            systemName: "arrow.down.circle.fill",
                            tint: CBColor.positive,
                            size: 30,
                            symbolSize: 14,
                            style: .solid
                        )
                        VStack(alignment: .leading, spacing: 2) {
                            Text(
                                L10n.format(
                                    "desktop.update.available_title_fmt",
                                    fallback: "CodeBridge %@ is available",
                                    res?.latestTag ?? ""
                                )
                            )
                            .font(.system(size: 13.5, weight: .semibold))
                            .foregroundStyle(.primary)

                            Text(updateBannerSubtitle)
                                .font(.system(size: 11.5))
                                .foregroundStyle(.secondary)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                        .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
                    }

                    HStack(spacing: CBSpacing.sm) {
                        if let res, res.updateAvailable, res.asset != nil, !viewModel.updatePhase.isBusy {
                            Button(
                                res.installMode.supportsDirectUpdate
                                    ? L10n.format("desktop.update.update_to_fmt", fallback: "Update to %@", res.latestTag)
                                    : L10n.format("desktop.update.download_to_fmt", fallback: "Download %@", res.latestTag)
                            ) {
                                viewModel.startUpdateInstallOrDownload()
                            }
                            .cbPrimaryButton()
                            .controlSize(.small)
                            .fixedSize(horizontal: true, vertical: false)
                        } else if case .downloadedToFinder(_, let fileURL) = viewModel.updatePhase {
                            Button(L10n.text("desktop.update.show_in_finder", fallback: "Show in Finder")) {
                                viewModel.revealDownloadedUpdate(fileURL)
                            }
                            .cbPrimaryButton()
                            .controlSize(.small)
                            .fixedSize(horizontal: true, vertical: false)
                        }

                        Button(L10n.text("common.details", fallback: "Details")) {
                            viewModel.onOpenUpdateSettings?()
                        }
                        .cbSecondaryButton()
                        .controlSize(.small)
                        .fixedSize(horizontal: true, vertical: false)

                        if !viewModel.updatePhase.isBusy {
                            Button {
                                viewModel.dismissUpdateBanner()
                            } label: {
                                Image(systemName: "xmark")
                                    .font(.system(size: 10.5, weight: .semibold))
                            }
                            .buttonStyle(.plain)
                            .foregroundStyle(.secondary)
                            .accessibilityLabel(L10n.text("common.close", fallback: "Close"))
                        }
                    }
                }

                if case .downloading(_, let downloaded, let total) = viewModel.updatePhase {
                    if total > 0 {
                        ProgressView(value: Double(downloaded), total: Double(total))
                            .progressViewStyle(.linear)
                    } else {
                        ProgressView().progressViewStyle(.linear)
                    }
                } else if case .verifying = viewModel.updatePhase {
                    ProgressView().progressViewStyle(.linear)
                } else if case .resigning = viewModel.updatePhase {
                    ProgressView().progressViewStyle(.linear)
                } else if case .installing = viewModel.updatePhase {
                    ProgressView().progressViewStyle(.linear)
                }
            }
        }
    }

    private var updateBannerSubtitle: String {
        switch viewModel.updatePhase {
        case .available(let res):
            switch res.installMode {
            case .directAppSwap:
                return L10n.format("desktop.update.available_direct_fmt", fallback: "Ready to download %@ directly from GitHub Releases, verify SHA-256, and update automatically.", res.asset?.name ?? res.latestTag)
            case .directResignAndSwap:
                return L10n.format("desktop.update.available_resign_fmt", fallback: "Ready to download %@ directly from GitHub Releases, verify SHA-256, re-sign locally with your Apple certificate (Team %@), and update automatically while preserving TCC & signed IPC.", res.asset?.name ?? res.latestTag, res.resignIdentity?.teamID ?? "-")
            case .signedMismatchDownloadOnly:
                return L10n.format("desktop.update.available_signed_mismatch_fmt", fallback: "Release %@ only publishes an unsigned-dev macOS package, while this Mac runs a signed CodeBridge.app.", res.latestTag)
            case .downloadToDownloadsOnly:
                return L10n.format("desktop.update.available_download_only_fmt", fallback: "Ready to download %@ directly from GitHub Releases with SHA-256 verification into Downloads.", res.asset?.name ?? res.latestTag)
            case .noMatchingAsset:
                return L10n.format("desktop.update.no_asset_fmt", fallback: "Release %@ does not include a matching macOS package for this architecture.", res.latestTag)
            }
        case .downloading(let res, let downloaded, let total):
            let dl = ByteCountFormatter.string(fromByteCount: downloaded, countStyle: .file)
            let progressText = total > 0 ? "\(dl) / \(ByteCountFormatter.string(fromByteCount: total, countStyle: .file))" : dl
            return L10n.format("desktop.update.downloading_fmt", fallback: "Downloading %@ (%@)…", res.asset?.name ?? res.latestTag, progressText)
        case .verifying(let res):
            return L10n.format("desktop.update.verifying_fmt", fallback: "Verifying SHA-256 checksum of %@…", res.asset?.name ?? res.latestTag)
        case .resigning(let res):
            return L10n.format("desktop.update.resigning_fmt", fallback: "Re-signing %@ with local Apple certificate (Team %@)…", res.latestTag, res.resignIdentity?.teamID ?? "-")
        case .installing(let res):
            return L10n.format("desktop.update.installing_fmt", fallback: "Installing %@…", res.latestTag)
        case .restarting(let res):
            return L10n.format("desktop.update.restarting_fmt", fallback: "Update %@ installed. Relaunching CodeBridge…", res.latestTag)
        case .downloadedToFinder(_, let fileURL):
            return L10n.format("desktop.update.downloaded_fmt", fallback: "Verified package saved to %@.", fileURL.lastPathComponent)
        default:
            return L10n.text("desktop.update.direct_note", fallback: "Checks and updates directly from GitHub Releases with SHA-256 verification (no GitHub API).")
        }
    }

    @ViewBuilder
    private func postureRow(
        icon: String,
        label: String,
        value: String,
        tint: Color,
        onTap: (() -> Void)? = nil
    ) -> some View {
        let rowContent = HStack(spacing: 9) {
            Image(systemName: icon)
                .font(.system(size: 12))
                .foregroundStyle(.secondary)
                .frame(width: 16)
            Text(label)
                .font(.system(size: 12.5))
                .foregroundStyle(.secondary)
            Spacer(minLength: 8)
            Text(value)
                .font(.system(size: 12.5, weight: .semibold))
                .foregroundStyle(tint)
                .monospacedDigit()
                .lineLimit(1)
            if onTap != nil {
                Image(systemName: "chevron.right")
                    .font(.system(size: 9.5, weight: .semibold))
                    .foregroundStyle(.tertiary)
            }
        }
        .padding(.vertical, 7.5)
        .padding(.horizontal, onTap != nil ? 4 : 0)
        .contentShape(Rectangle())

        if let onTap {
            CBOverviewClickableRow(action: onTap) {
                rowContent
            }
        } else {
            rowContent
        }
    }

    // MARK: - Telemetry Card (Single Card Surface, Embedded Chart)

    private var telemetrySummarySection: some View {
        let stats = viewModel.recordsViewModel.stats
        return CBCard(
            title: L10n.text("desktop.overview.telemetry_title", fallback: "Recent MCP Activity"),
            icon: "waveform.path.ecg",
            iconTint: CBColor.teal
        ) {
            Button(L10n.text("desktop.overview.view_logs", fallback: "View All Logs")) {
                viewModel.selectSection(.activity)
            }
            .cbSecondaryButton()
            .controlSize(.small)
            .font(.system(size: 11.5, weight: .medium))
        } content: {
            TelemetryTrendChartView(
                series: stats.recent_series,
                chartHeight: 110,
                showHeader: true,
                showLatestFooter: true,
                embedded: true
            )
        }
    }
}

private struct DesktopSidebarNavRow: View {
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast
    let section: DesktopSection
    let isSelected: Bool
    let badge: Int?
    let connectedCount: Int
    let action: () -> Void
    @State private var isHovered = false

    @ViewBuilder
    var body: some View {
        let rowContent = HStack(spacing: 9) {
            CBIconBadge(
                systemName: section.symbolName,
                tint: section.iconTint,
                size: 22,
                symbolSize: 11,
                style: isSelected ? .solid : .tinted
            )
            Text(section.title)
                .font(.system(size: 13, weight: isSelected ? .semibold : .medium))
                .foregroundStyle(isSelected ? Color.primary : Color.primary.opacity(0.86))
                .lineLimit(1)
            Spacer(minLength: 4)
            if let badge, badge > 0 {
                Text("\(badge)")
                    .font(.system(size: 10, weight: .bold, design: .rounded).monospacedDigit())
                    .foregroundStyle(.white)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 1.5)
                    .background(Capsule().fill(section == .permissions ? CBColor.warning : Color.accentColor))
            } else if connectedCount > 0 {
                HStack(spacing: 4) {
                    Circle()
                        .fill(CBColor.positive)
                        .frame(width: 5.5, height: 5.5)
                    Text("\(connectedCount)")
                        .font(.system(size: 10.5, weight: .semibold, design: .rounded).monospacedDigit())
                        .foregroundStyle(CBColor.positive)
                }
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6.5)
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(Capsule())

        Button(action: action) {
            if isSelected {
                rowContent
                    .cbGlassSurface(
                        in: Capsule(),
                        tint: section.iconTint.opacity(colorScheme == .dark ? 0.36 : 0.20),
                        interactive: true
                    )
                    .overlay(
                        Capsule()
                            .strokeBorder(
                                section.iconTint.opacity(
                                    contrast == .increased ? 0.85 : (colorScheme == .dark ? 0.52 : 0.34)
                                ),
                                lineWidth: contrast == .increased ? 1.15 : 0.85
                            )
                    )
            } else {
                rowContent
                    .background {
                        if isHovered {
                            Capsule()
                                .fill(Color.primary.opacity(0.065))
                        }
                    }
            }
        }
        .buttonStyle(.plain)
        .cbHover($isHovered)
        .accessibilityIdentifier(section.accessibilityID)
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }
}

private struct CBOverviewClickableRow<Content: View>: View {
    let action: () -> Void
    let content: Content
    @State private var isHovered = false

    init(action: @escaping () -> Void, @ViewBuilder content: () -> Content) {
        self.action = action
        self.content = content()
    }

    var body: some View {
        Button(action: action) {
            content
                .background(
                    RoundedRectangle(cornerRadius: CBRadius.sm, style: .continuous)
                        .fill(isHovered ? CBColor.hoverFill : Color.clear)
                )
        }
        .buttonStyle(.plain)
        .cbHover($isHovered)
    }
}

// MARK: - Dedicated Messages Workspace Pane

struct DesktopMessagesPane: View {
    @ObservedObject var recordsViewModel: RecordsViewModel
    @ObservedObject var dotViewModel: DotMessagesViewModel
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency

    var body: some View {
        HSplitView {
            VStack(spacing: 0) {
                ScrollView {
                    MessagingSidebarSection(viewModel: recordsViewModel, dotViewModel: dotViewModel)
                        .padding(.horizontal, CBSpacing.md + 2)
                        .padding(.vertical, CBSpacing.lg)
                }
            }
            .frame(minWidth: 204, idealWidth: 232, maxWidth: 280)
            .background(CBPaneUnderlay())

            DotMessagesPane(viewModel: dotViewModel)
                .frame(minWidth: 520, maxWidth: .infinity, maxHeight: .infinity)
        }
    }
}

// MARK: - Shared Native macOS Surface Helpers

struct DesktopSurfaceGroup<Trailing: View, Content: View>: View {
    let title: String
    @ViewBuilder let trailing: () -> Trailing
    @ViewBuilder let content: () -> Content

    init(
        title: String,
        @ViewBuilder trailing: @escaping () -> Trailing = { EmptyView() },
        @ViewBuilder content: @escaping () -> Content
    ) {
        self.title = title
        self.trailing = trailing
        self.content = content
    }

    var body: some View {
        CBCard(title: title, headerTrailing: trailing, content: content)
    }
}

struct KeyValueRow: View {
    let label: String
    let value: String
    var tint: Color = .primary

    var body: some View {
        HStack(spacing: 12) {
            Text(label)
                .font(.system(size: 12.5))
                .foregroundStyle(.secondary)
            Spacer(minLength: 8)
            Text(value)
                .font(.system(size: 12.5, weight: .medium))
                .foregroundStyle(tint)
                .monospacedDigit()
                .lineLimit(1)
        }
        .padding(.vertical, 7)
    }
}

struct StatusPill: View {
    let title: String
    let tint: Color

    var body: some View {
        CBStatusBadge(text: title, tint: tint)
    }
}

struct InlineStatusBanner: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    let text: String
    let isError: Bool
    var autoDismissAfter: TimeInterval? = 4.0
    let onDismiss: () -> Void

    var body: some View {
        let tint = isError ? CBColor.danger : CBColor.positive
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        HStack(spacing: CBSpacing.md + 2) {
            Image(systemName: isError ? "exclamationmark.triangle.fill" : "checkmark.circle.fill")
                .foregroundStyle(tint)
            Text(text)
                .font(.system(size: 12.5))
                .foregroundStyle(.primary)
                .textSelection(.enabled)
            Spacer(minLength: CBSpacing.md)
            Button {
                CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                    onDismiss()
                }
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 11, weight: .medium))
                    .foregroundStyle(.secondary)
                    .frame(width: 24, height: 24)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(L10n.text("common.close", fallback: "Close"))
        }
        .padding(.horizontal, CBSpacing.lg)
        .padding(.vertical, 9)
        .background {
            ZStack {
                shape.fill(reduceTransparency ? CBColor.canvas : CBColor.surfaceElevated)
                shape.fill(tint.opacity(contrast == .increased ? 0.16 : 0.10))
            }
            .clipShape(shape)
        }
        .overlay(
            shape.strokeBorder(tint.opacity(contrast == .increased ? 0.55 : 0.26), lineWidth: contrast == .increased ? 1 : 0.75)
        )
        .task(id: "\(isError)|\(text)") {
            guard !isError, let delay = autoDismissAfter, delay > 0 else { return }
            let nanos = UInt64((delay * 1_000_000_000).rounded())
            try? await Task.sleep(nanoseconds: nanos)
            guard !Task.isCancelled else { return }
            CBMotion.perform(reduceMotion: reduceMotion, CBMotion.emphasis) {
                onDismiss()
            }
        }
    }
}

func localizedTunnelState(_ raw: String) -> String {
    let text: String
    switch raw {
    case "running":
        text = L10n.text("tunnel.state.running", fallback: "Running")
    case "starting":
        text = L10n.text("tunnel.state.starting", fallback: "Starting")
    case "restarting", "reconnecting", "backing_off", "backoff":
        text = L10n.text("tunnel.state.restarting", fallback: "Reconnecting…")
    case "failed":
        text = L10n.text("tunnel.state.failed", fallback: "Failed")
    case "stopped":
        text = L10n.text("tunnel.state.stopped", fallback: "Stopped")
    case "disabled":
        text = L10n.text("tunnel.state.disabled", fallback: "Disabled")
    case "not_configured":
        text = L10n.text("tunnel.state.not_configured", fallback: "Not configured")
    default:
        text = raw.isEmpty ? "—" : raw
    }
    guard let first = text.first, first.isASCII, first.isLowercase else { return text }
    return first.uppercased() + text.dropFirst()
}
