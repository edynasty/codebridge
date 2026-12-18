import AppKit
import CodeBridgeIPC
import SwiftUI

private extension DesktopSection {
    var iconTint: Color {
        switch self {
        case .overview: return CBColor.info
        case .activity: return CBColor.teal
        case .messages: return CBColor.purple
        case .projects: return CBColor.info
        case .permissions: return CBColor.positive
        case .connections: return CBColor.warning
        }
    }
}

/// Root view of the formal Apple-style CodeBridge macOS desktop application.
struct DesktopWorkspaceView: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel
    @State private var columnVisibility: NavigationSplitViewVisibility = .all

    var body: some View {
        NavigationSplitView(columnVisibility: $columnVisibility) {
            DesktopSidebarView(viewModel: viewModel)
                .navigationSplitViewColumnWidth(min: 212, ideal: 230, max: 268)
        } detail: {
            detailContent
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(CBColor.canvas)
                .navigationTitle("CodeBridge")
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
                        }

                        Button {
                            viewModel.refreshActiveSection()
                        } label: {
                            Label(L10n.text("common.refresh", fallback: "Refresh"), systemImage: "arrow.clockwise")
                        }
                        .keyboardShortcut("r", modifiers: .command)
                        .help(L10n.text("common.refresh", fallback: "Refresh"))

                        Button {
                            viewModel.onOpenSettings?()
                        } label: {
                            Label(L10n.text("desktop.toolbar.settings", fallback: "Settings"), systemImage: "gearshape")
                        }
                        .help(L10n.text("desktop.settings.title", fallback: "Settings"))
                    }
                }
        }
        .navigationSplitViewStyle(.balanced)
        .background {
            // Native ⌘1 – ⌘6 section switching shortcuts without cluttering the UI.
            HStack(spacing: 0) {
                ForEach(DesktopSection.allCases) { section in
                    Button(section.title) {
                        viewModel.selectSection(section)
                    }
                    .keyboardShortcut(KeyEquivalent(Character(section.shortcutKey)), modifiers: .command)
                    .opacity(0)
                    .frame(width: 0, height: 0)
                    .accessibilityHidden(true)
                }
            }
        }
    }

    @ViewBuilder
    private var detailContent: some View {
        switch viewModel.selectedSection {
        case .overview:
            DesktopOverviewPane(viewModel: viewModel)
        case .activity:
            RecordsRootView(viewModel: viewModel.recordsViewModel, includeMessagingSection: false)
        case .messages:
            DesktopMessagesPane(
                recordsViewModel: viewModel.recordsViewModel,
                dotViewModel: viewModel.recordsViewModel.dotViewModel
            )
        case .projects:
            DesktopProjectsPane(viewModel: viewModel)
        case .permissions:
            DesktopPermissionsPane(viewModel: viewModel)
        case .connections:
            DesktopConnectionsPane(viewModel: viewModel)
        }
    }
}

// MARK: - Native macOS Translucent Sidebar

private struct DesktopSidebarView: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel
    @State private var footerHovered = false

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
            HStack(spacing: 10) {
                if let icon = NSApp?.applicationIconImage {
                    Image(nsImage: icon)
                        .resizable()
                        .interpolation(.high)
                        .frame(width: 30, height: 30)
                        .clipShape(RoundedRectangle(cornerRadius: 7, style: .continuous))
                } else {
                    CBIconBadge(
                        systemName: "point.3.connected.trianglepath.dotted",
                        tint: CBColor.info,
                        size: 30,
                        symbolSize: 14,
                        style: .solid
                    )
                }

                VStack(alignment: .leading, spacing: 1) {
                    Text("CodeBridge")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(.primary)
                        .lineLimit(1)
                    Text(appVersionText)
                        .font(.system(size: 10.5, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
                Spacer(minLength: 4)
            }
            .padding(.horizontal, 14)
            .padding(.top, 8)
            .padding(.bottom, 10)

            List(selection: Binding(
                get: { viewModel.selectedSection },
                set: { next in
                    viewModel.selectSection(next)
                }
            )) {
                Section(L10n.text("desktop.sidebar.workspace", fallback: "Workspace")) {
                    ForEach(DesktopSection.workspaceSections) { section in
                        sidebarRow(for: section)
                    }
                }

                Section(L10n.text("desktop.sidebar.system", fallback: "System")) {
                    ForEach(DesktopSection.systemSections) { section in
                        sidebarRow(for: section)
                    }
                }
            }
            .listStyle(.sidebar)

            Divider().opacity(0.6)

            // Clickable live daemon posture footer
            HStack(spacing: 8) {
                Button {
                    viewModel.openConnections(tab: .localService)
                } label: {
                    HStack(spacing: 9) {
                        ZStack {
                            Circle()
                                .fill(statusDotColor.opacity(0.22))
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
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .fill(footerHovered ? CBColor.hoverFill : Color.clear)
                    )
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .onHover { hovering in
                    withAnimation(.easeOut(duration: 0.12)) {
                        footerHovered = hovering
                    }
                }

                Button {
                    viewModel.onOpenSettings?()
                } label: {
                    Image(systemName: "gearshape")
                        .font(.system(size: 12.5))
                        .foregroundStyle(.secondary)
                        .frame(width: 26, height: 26)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(L10n.text("desktop.settings.title", fallback: "Settings"))
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
        }
    }

    @ViewBuilder
    private func sidebarRow(for section: DesktopSection) -> some View {
        let isSelected = viewModel.selectedSection == section
        HStack(spacing: 9) {
            CBIconBadge(
                systemName: section.symbolName,
                tint: section.iconTint,
                size: 21,
                symbolSize: 10.5,
                style: isSelected ? .solid : .tinted
            )
            Text(section.title)
                .font(.system(size: 13, weight: isSelected ? .semibold : .regular))
                .foregroundStyle(.primary)
                .lineLimit(1)
            Spacer(minLength: 4)
            if let badge = badgeCount(for: section), badge > 0 {
                Text("\(badge)")
                    .font(.system(size: 10, weight: .bold, design: .rounded).monospacedDigit())
                    .foregroundStyle(.white)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 1.5)
                    .background(Capsule().fill(section == .permissions ? CBColor.warning : Color.accentColor))
            } else if section == .connections, connectedMCPClientCount > 0 {
                HStack(spacing: 4) {
                    Circle()
                        .fill(CBColor.positive)
                        .frame(width: 5.5, height: 5.5)
                    Text("\(connectedMCPClientCount)")
                        .font(.system(size: 10.5, weight: .semibold, design: .rounded).monospacedDigit())
                        .foregroundStyle(CBColor.positive)
                }
            }
        }
        .padding(.vertical, 2)
        .tag(section)
        .accessibilityIdentifier(section.accessibilityID)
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

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 20) {
                headerBanner

                if viewModel.shouldShowNotificationBanner {
                    notificationPromptBanner
                }

                if let degraded = viewModel.degradedRemoteChannelSummary {
                    remoteChannelDegradedBanner(message: degraded)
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

                HStack(alignment: .top, spacing: 16) {
                    authorizationsSummarySection
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                    hostAndBridgeSection
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
                .fixedSize(horizontal: false, vertical: true)

                telemetrySummarySection
            }
            .padding(.horizontal, 28)
            .padding(.vertical, 22)
            .frame(maxWidth: 1120, alignment: .leading)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }

    private var headerBanner: some View {
        HStack(alignment: .center, spacing: 16) {
            VStack(alignment: .leading, spacing: 5) {
                HStack(spacing: 10) {
                    Text(L10n.text("desktop.overview.heading", fallback: "CodeBridge on This Mac"))
                        .font(.system(size: 22, weight: .semibold))
                        .foregroundStyle(.primary)

                    CBStatusBadge(
                        text: overviewStatusBadgeText,
                        tint: overviewStatusBadgeTint
                    )
                }

                Text(overviewSubtitle)
                    .font(.system(size: 12.5))
                    .foregroundStyle(.secondary)
                    .monospacedDigit()
            }

            Spacer(minLength: 12)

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
                .buttonStyle(.borderedProminent)
                .disabled(viewModel.serviceActionBusy)
            } else {
                HStack(spacing: 8) {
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
                        .buttonStyle(.bordered)
                        .disabled(viewModel.isReconnectingAnyChannel)
                        .help(L10n.text("desktop.reconnect.help", fallback: "Reconnect active tunnels and remote links without restarting CodeBridge"))
                    }

                    Button {
                        viewModel.openConnections(tab: .embeddedHTTP)
                    } label: {
                        Label(L10n.text("desktop.overview.manage_channels", fallback: "Channels"), systemImage: "network")
                    }
                    .buttonStyle(.bordered)

                    Button {
                        viewModel.selectSection(.activity)
                    } label: {
                        Label(L10n.text("desktop.overview.open_activity", fallback: "Open Activity"), systemImage: "waveform.path.ecg")
                    }
                    .buttonStyle(.borderedProminent)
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
                .buttonStyle(.borderedProminent)
                .controlSize(.small)
                .disabled(viewModel.isReconnectingAnyChannel)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 11)
        .background(
            RoundedRectangle(cornerRadius: 11, style: .continuous)
                .fill(tint.opacity(0.09))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 11, style: .continuous)
                .strokeBorder(tint.opacity(0.24), lineWidth: 0.75)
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
                .buttonStyle(.borderedProminent)
                .controlSize(.small)
            } else {
                Button(L10n.text("desktop.settings.notifications.enable_btn", fallback: "Enable Notifications")) {
                    viewModel.requestNotificationPermission()
                }
                .buttonStyle(.borderedProminent)
                .controlSize(.small)
            }
            Button {
                viewModel.preferences.notificationPromptDismissed = true
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 10.5, weight: .semibold))
                    .foregroundStyle(.secondary)
            }
            .buttonStyle(.plain)
            .help(L10n.text("desktop.onboarding.dismiss", fallback: "Hide"))
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 11)
        .background(
            RoundedRectangle(cornerRadius: 11, style: .continuous)
                .fill(tint.opacity(0.09))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 11, style: .continuous)
                .strokeBorder(tint.opacity(0.24), lineWidth: 0.75)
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

        return HStack(alignment: .top, spacing: 14) {
            // 1. Embedded HTTP MCP Server
            CBInteractiveTile(accentTint: CBColor.info) {
                viewModel.openConnections(tab: .embeddedHTTP)
            } content: {
                VStack(alignment: .leading, spacing: 10) {
                    HStack(spacing: 8) {
                        CBIconBadge(systemName: "server.rack", tint: CBColor.info, size: 28, symbolSize: 13)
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
                            .foregroundStyle(.primary)
                        Text(embeddedRunning ? viewModel.embeddedMCPURL : L10n.text("desktop.overview.channel_http_hint", fallback: "For Muse, Gemini, Cursor & Claude"))
                            .font(.system(size: 11, design: embeddedRunning ? .monospaced : .default))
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
                            .font(.system(size: 11, weight: .medium))
                            .foregroundStyle(CBColor.warning)
                            .lineLimit(1)
                        } else if embeddedRunning {
                            Label(
                                L10n.format("desktop.overview.apps_connected_short", fallback: "%d app(s) live", connectedApps),
                                systemImage: "app.connected.to.app.below.fill"
                            )
                            .font(.system(size: 11, weight: .medium))
                            .foregroundStyle(connectedApps > 0 ? CBColor.positive : .secondary)
                        } else {
                            Text(L10n.text("desktop.overview.configure", fallback: "Configure"))
                                .font(.system(size: 11, weight: .medium))
                                .foregroundStyle(Color.accentColor)
                        }
                        Spacer()
                        Image(systemName: "chevron.right")
                            .font(.system(size: 10, weight: .semibold))
                            .foregroundStyle(.tertiary)
                    }
                }
            }

            // 2. Multi-PC Remote MCP Hub
            CBInteractiveTile(accentTint: CBColor.purple) {
                viewModel.openConnections(tab: .remoteHub)
            } content: {
                VStack(alignment: .leading, spacing: 10) {
                    HStack(spacing: 8) {
                        CBIconBadge(systemName: "point.3.connected.trianglepath.dotted", tint: CBColor.purple, size: 28, symbolSize: 13)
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
                            .foregroundStyle(.primary)
                        Text(viewModel.hubLinkStatus?.hub_url ?? L10n.text("desktop.overview.channel_hub_hint", fallback: "Manage multiple Macs & servers"))
                            .font(.system(size: 11, design: viewModel.hubLinkStatus?.hub_url != nil ? .monospaced : .default))
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                    HStack {
                        Text(viewModel.hubLinkStatus?.host_name ?? L10n.text("desktop.overview.pair_hub_hint", fallback: "Pair remote Hub"))
                            .font(.system(size: 11, weight: .medium))
                            .foregroundStyle(hubConnected ? .secondary : Color.accentColor)
                            .lineLimit(1)
                        Spacer()
                        Image(systemName: "chevron.right")
                            .font(.system(size: 10, weight: .semibold))
                            .foregroundStyle(.tertiary)
                    }
                }
            }

            // 3. OpenAI Secure MCP Tunnel
            CBInteractiveTile(accentTint: CBColor.teal) {
                viewModel.openConnections(tab: .openaiTunnel)
            } content: {
                VStack(alignment: .leading, spacing: 10) {
                    HStack(spacing: 8) {
                        CBIconBadge(systemName: "bolt.shield", tint: CBColor.teal, size: 28, symbolSize: 13)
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
                            .foregroundStyle(.primary)
                        Text(viewModel.tunnelStatus?.tunnel_id ?? L10n.text("desktop.overview.channel_tunnel_hint", fallback: "Direct ChatGPT cloud bridge"))
                            .font(.system(size: 11, design: viewModel.tunnelStatus?.tunnel_id != nil ? .monospaced : .default))
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                    HStack {
                        Text(tunnelRunning
                             ? L10n.text("desktop.status.tunnel_live", fallback: "Tunnel Connected")
                             : L10n.text("desktop.overview.configure", fallback: "Configure"))
                            .font(.system(size: 11, weight: .medium))
                            .foregroundStyle(tunnelRunning ? CBColor.positive : Color.accentColor)
                        Spacer()
                        Image(systemName: "chevron.right")
                            .font(.system(size: 10, weight: .semibold))
                            .foregroundStyle(.tertiary)
                    }
                }
            }
        }
    }

    // MARK: - Onboarding Checklist

    private var onboardingSection: some View {
        CBCard(
            title: L10n.text("desktop.onboarding.title", fallback: "Get Started"),
            icon: "checklist",
            iconTint: CBColor.info
        ) {
            Button(L10n.text("desktop.onboarding.dismiss", fallback: "Hide")) {
                viewModel.preferences.onboardingDismissed = true
            }
            .buttonStyle(.plain)
            .font(.system(size: 12))
            .foregroundStyle(.secondary)
        } content: {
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
                .buttonStyle(.bordered)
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
            .buttonStyle(.plain)
            .font(.system(size: 12, weight: .medium))
            .foregroundStyle(Color.accentColor)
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
                    tint: viewModel.effectiveFilesGrant != nil ? CBColor.positive : CBColor.neutral
                )
                Divider().opacity(0.55)
                postureRow(
                    icon: "terminal",
                    label: L10n.text("shell.title", fallback: "Shell Access"),
                    value: viewModel.effectiveShellGrant != nil
                        ? L10n.text("desktop.perm.enabled", fallback: "Enabled")
                        : L10n.text("desktop.perm.off", fallback: "Off"),
                    tint: viewModel.effectiveShellGrant != nil ? CBColor.positive : CBColor.neutral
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
                    tint: viewModel.effectiveComputerGrant != nil ? CBColor.positive : CBColor.neutral
                )
                Divider().opacity(0.55)
                postureRow(
                    icon: "checkmark.seal",
                    label: L10n.text("desktop.overview.pending_approvals", fallback: "Pending Approvals"),
                    value: "\(viewModel.overview.approvalsPending)",
                    tint: viewModel.overview.approvalsPending > 0 ? CBColor.warning : CBColor.neutral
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
            .buttonStyle(.plain)
            .font(.system(size: 12, weight: .medium))
            .foregroundStyle(Color.accentColor)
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

                Divider().opacity(0.55).padding(.bottom, 10)

                HStack(spacing: 8) {
                    CBCopyableChip(value: "\(viewModel.daemonBinaryPath) mcp-stdio")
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
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .fixedSize()
                }
            }
        }
    }

    private func postureRow(icon: String, label: String, value: String, tint: Color) -> some View {
        HStack(spacing: 9) {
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
        }
        .padding(.vertical, 7.5)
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
            .buttonStyle(.plain)
            .font(.system(size: 12, weight: .medium))
            .foregroundStyle(Color.accentColor)
        } content: {
            VStack(alignment: .leading, spacing: 14) {
                HStack(spacing: 10) {
                    CBMetricCell(
                        label: L10n.text("records.kpi.total", fallback: "Total Calls"),
                        value: "\(stats.total_count)"
                    )
                    CBMetricCell(
                        label: L10n.text("desktop.overview.success_rate", fallback: "Success Rate"),
                        value: TokenFormat.successRate(stats),
                        tint: stats.total_count > 0 && (stats.error_count + stats.denied_count) == 0 ? CBColor.positive : .primary
                    )
                    CBMetricCell(
                        label: L10n.text("desktop.overview.est_tokens", fallback: "Est. Tokens"),
                        value: stats.total_tokens > 0 ? "~\(TokenFormat.tokens(stats.total_tokens))" : "—"
                    )
                    CBMetricCell(
                        label: L10n.text("records.kpi.latency", fallback: "Avg Latency"),
                        value: stats.total_count > 0 ? RecordsViewModel.formatDuration(stats.avg_duration_ms) : "—"
                    )
                }

                TelemetryTrendChartView(
                    series: stats.recent_series,
                    chartHeight: 90,
                    showHeader: true,
                    showLatestFooter: true,
                    embedded: true
                )
            }
        }
    }
}

// MARK: - Dedicated Messages Workspace Pane

struct DesktopMessagesPane: View {
    @ObservedObject var recordsViewModel: RecordsViewModel
    @ObservedObject var dotViewModel: DotMessagesViewModel

    var body: some View {
        HSplitView {
            VStack(spacing: 0) {
                ScrollView {
                    MessagingSidebarSection(viewModel: recordsViewModel, dotViewModel: dotViewModel)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 12)
                }
            }
            .frame(minWidth: 204, idealWidth: 232, maxWidth: 280)
            .background(Color(nsColor: .underPageBackgroundColor).opacity(0.45))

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
    let text: String
    let isError: Bool
    var autoDismissAfter: TimeInterval? = 4.0
    let onDismiss: () -> Void

    var body: some View {
        let tint = isError ? CBColor.danger : CBColor.positive
        HStack(spacing: 10) {
            Image(systemName: isError ? "exclamationmark.triangle.fill" : "checkmark.circle.fill")
                .foregroundStyle(tint)
            Text(text)
                .font(.system(size: 12.5))
                .foregroundStyle(.primary)
                .textSelection(.enabled)
            Spacer(minLength: 8)
            Button {
                withAnimation(.easeOut(duration: 0.16)) {
                    onDismiss()
                }
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 11, weight: .medium))
                    .foregroundStyle(.secondary)
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 9)
        .background(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .fill(tint.opacity(0.10))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .strokeBorder(tint.opacity(0.24), lineWidth: 0.75)
        )
        .task(id: "\(isError)|\(text)") {
            guard !isError, let delay = autoDismissAfter, delay > 0 else { return }
            let nanos = UInt64((delay * 1_000_000_000).rounded())
            try? await Task.sleep(nanoseconds: nanos)
            guard !Task.isCancelled else { return }
            withAnimation(.easeOut(duration: 0.2)) {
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
