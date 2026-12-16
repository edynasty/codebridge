import AppKit
import CodeBridgeIPC
import SwiftUI

/// Root view of the formal Apple-style CodeBridge macOS desktop application.
struct DesktopWorkspaceView: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel
    @State private var columnVisibility: NavigationSplitViewVisibility = .all

    var body: some View {
        NavigationSplitView(columnVisibility: $columnVisibility) {
            DesktopSidebarView(viewModel: viewModel)
                .navigationSplitViewColumnWidth(min: 204, ideal: 224, max: 268)
        } detail: {
            detailContent
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Color(nsColor: .windowBackgroundColor))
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
                            .tint(.red)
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

    private var appVersionText: String {
        if let override = viewModel.appVersionOverride, !override.isEmpty {
            return override
        }
        let short = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0.1.0"
        let build = Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String
        if let build, !build.isEmpty, build != short {
            return "v\(short) (\(build))"
        }
        return "v\(short)"
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                if let icon = NSApp?.applicationIconImage {
                    Image(nsImage: icon)
                        .resizable()
                        .interpolation(.high)
                        .frame(width: 30, height: 30)
                } else {
                    Image(systemName: "point.3.connected.trianglepath.dotted")
                        .font(.system(size: 18, weight: .semibold))
                        .foregroundStyle(Color.accentColor)
                        .frame(width: 30, height: 30)
                }

                VStack(alignment: .leading, spacing: 1) {
                    Text("CodeBridge")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(.primary)
                        .lineLimit(1)
                    Text(appVersionText)
                        .font(.system(size: 10.5))
                        .foregroundStyle(.secondary)
                        .monospacedDigit()
                        .lineLimit(1)
                }
                Spacer(minLength: 4)
            }
            .padding(.horizontal, 14)
            .padding(.top, 10)
            .padding(.bottom, 8)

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

            Divider()

            // Live daemon posture footer
            HStack(spacing: 8) {
                Circle()
                    .fill(statusDotColor)
                    .frame(width: 7, height: 7)
                VStack(alignment: .leading, spacing: 1) {
                    Text(statusHeadline)
                        .font(.system(size: 11.5, weight: .medium))
                        .foregroundStyle(.primary)
                        .lineLimit(1)
                    Text(statusSubline)
                        .font(.system(size: 10))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
                Spacer(minLength: 4)
                Button {
                    viewModel.onOpenSettings?()
                } label: {
                    Image(systemName: "gearshape")
                        .font(.system(size: 12))
                        .foregroundStyle(.secondary)
                }
                .buttonStyle(.plain)
                .help(L10n.text("desktop.settings.title", fallback: "Settings"))
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
        }
    }

    @ViewBuilder
    private func sidebarRow(for section: DesktopSection) -> some View {
        HStack(spacing: 8) {
            Label(section.title, systemImage: section.symbolName)
                .font(.system(size: 13))
            Spacer(minLength: 4)
            if let badge = badgeCount(for: section), badge > 0 {
                Text("\(badge)")
                    .font(.system(size: 10.5, weight: .semibold, design: .rounded))
                    .foregroundStyle(.white)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 1.5)
                    .background(Capsule().fill(section == .permissions ? Color.orange : Color.accentColor))
                    .monospacedDigit()
            }
        }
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
            if viewModel.overview.daemonTCCSafe == false { return .red }
            return Color(red: 0.16, green: 0.74, blue: 0.44)
        }
        return viewModel.overviewLoading ? .orange : Color.secondary.opacity(0.55)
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
            VStack(alignment: .leading, spacing: 22) {
                headerBanner

                if viewModel.shouldShowOnboarding {
                    onboardingSection
                }

                if let msg = viewModel.serviceActionMessage {
                    InlineStatusBanner(text: msg, isError: viewModel.serviceActionIsError) {
                        viewModel.serviceActionMessage = nil
                    }
                }

                HStack(alignment: .top, spacing: 16) {
                    hostServiceSection
                        .frame(maxWidth: .infinity)
                    authorizationsSummarySection
                        .frame(maxWidth: .infinity)
                }

                localMCPQuickStrip

                telemetrySummarySection
            }
            .padding(.horizontal, 28)
            .padding(.vertical, 24)
            .frame(maxWidth: 1080, alignment: .leading)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }

    private var headerBanner: some View {
        HStack(alignment: .center, spacing: 16) {
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 10) {
                    Text(L10n.text("desktop.overview.heading", fallback: "CodeBridge on This Mac"))
                        .font(.system(size: 22, weight: .semibold))
                        .foregroundStyle(.primary)

                    StatusPill(
                        title: viewModel.overview.connected
                            ? L10n.text("menu.connection.connected", fallback: "Connected")
                            : L10n.text("menu.connection.disconnected", fallback: "Not connected"),
                        tint: viewModel.overview.connected ? Color(red: 0.16, green: 0.72, blue: 0.44) : .orange
                    )
                }

                Text(overviewSubtitle)
                    .font(.system(size: 13))
                    .foregroundStyle(.secondary)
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
                Button {
                    viewModel.selectSection(.activity)
                } label: {
                    Label(L10n.text("desktop.overview.open_activity", fallback: "Open Activity"), systemImage: "waveform.path.ecg")
                }
                .buttonStyle(.bordered)
            }
        }
    }

    private var overviewSubtitle: String {
        if !viewModel.overview.connected {
            return L10n.text(
                "desktop.overview.subtitle_offline",
                fallback: "Install or start the background daemon to bridge local MCP clients and ChatGPT."
            )
        }
        let pid = viewModel.overview.launchAgentPID.map { "PID \($0)" } ?? "LaunchAgent"
        let tunnel = viewModel.overview.tunnelState == "running"
            ? L10n.text("desktop.status.tunnel_live", fallback: "Tunnel Connected")
            : L10n.text("desktop.status.local_ready", fallback: "Local MCP Ready")
        return "\(pid) · Schema v\(viewModel.overview.schemaVersion) · \(tunnel)"
    }

    private var onboardingSection: some View {
        DesktopSurfaceGroup(
            title: L10n.text("desktop.onboarding.title", fallback: "Get Started"),
            trailing: {
                Button(L10n.text("desktop.onboarding.dismiss", fallback: "Hide")) {
                    viewModel.preferences.onboardingDismissed = true
                }
                .buttonStyle(.plain)
                .font(.system(size: 12))
                .foregroundStyle(.secondary)
            }
        ) {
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

                Divider().padding(.leading, 36)

                onboardingRow(
                    done: viewModel.connectionStepDone,
                    title: L10n.text("desktop.onboarding.step2.title", fallback: "Connect a local MCP client or ChatGPT Tunnel"),
                    detail: L10n.text("desktop.onboarding.step2.detail", fallback: "Copy the mcp-stdio JSON for Claude / Cursor / Codex, or configure your OpenAI Secure MCP Tunnel."),
                    actionTitle: L10n.text("desktop.onboarding.step2.action", fallback: "Configure"),
                    disabled: false
                ) {
                    viewModel.selectSection(.connections)
                }

                Divider().padding(.leading, 36)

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
                .foregroundStyle(done ? Color(red: 0.16, green: 0.72, blue: 0.44) : Color.secondary.opacity(0.6))
                .frame(width: 20)

            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(.system(size: 13, weight: .medium))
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
        .padding(.vertical, 10)
    }

    private var hostServiceSection: some View {
        DesktopSurfaceGroup(
            title: L10n.text("desktop.overview.service_section", fallback: "Host & Runtime"),
            trailing: {
                Button(L10n.text("desktop.overview.manage", fallback: "Manage")) {
                    viewModel.selectSection(.connections)
                }
                .buttonStyle(.plain)
                .font(.system(size: 12))
                .foregroundStyle(Color.accentColor)
            }
        ) {
            VStack(spacing: 0) {
                KeyValueRow(
                    label: L10n.text("desktop.overview.daemon_label", fallback: "Background Daemon"),
                    value: viewModel.overview.connected
                        ? L10n.text("desktop.status.daemon_running", fallback: "Service Running")
                        : L10n.text("desktop.status.daemon_offline", fallback: "Service Offline"),
                    tint: viewModel.overview.connected ? Color(red: 0.16, green: 0.72, blue: 0.44) : .orange
                )
                Divider()
                KeyValueRow(
                    label: L10n.text("desktop.overview.tcc_guard", fallback: "Daemon TCC Guard"),
                    value: viewModel.overview.daemonTCCSafe == true
                        ? L10n.text("desktop.overview.tcc_safe", fallback: "Isolated (Safe)")
                        : (viewModel.overview.daemonTCCSafe == false
                            ? L10n.text("desktop.overview.tcc_conflict", fallback: "Conflict Detected")
                            : "—"),
                    tint: viewModel.overview.daemonTCCSafe == true ? Color(red: 0.16, green: 0.72, blue: 0.44) : (viewModel.overview.daemonTCCSafe == false ? .red : .secondary)
                )
                Divider()
                KeyValueRow(
                    label: L10n.text("desktop.overview.tunnel_label", fallback: "Secure MCP Tunnel"),
                    value: localizedTunnelState(viewModel.overview.tunnelState),
                    tint: viewModel.overview.tunnelState == "running" ? Color(red: 0.16, green: 0.72, blue: 0.44) : .secondary
                )
                Divider()
                KeyValueRow(
                    label: L10n.text("desktop.overview.projects_label", fallback: "Registered Projects"),
                    value: "\(viewModel.projects.count)",
                    tint: .primary
                )
            }
        }
    }

    private var authorizationsSummarySection: some View {
        DesktopSurfaceGroup(
            title: L10n.text("desktop.overview.permissions_section", fallback: "Local Authorizations"),
            trailing: {
                Button(L10n.text("desktop.overview.configure", fallback: "Configure")) {
                    viewModel.selectSection(.permissions)
                }
                .buttonStyle(.plain)
                .font(.system(size: 12))
                .foregroundStyle(Color.accentColor)
            }
        ) {
            VStack(spacing: 0) {
                KeyValueRow(
                    label: L10n.text("files.title", fallback: "Files Access"),
                    value: viewModel.liveFilesGrant != nil
                        ? (viewModel.liveFilesGrant?.broad == true
                            ? L10n.text("desktop.perm.broad", fallback: "Broad Access")
                            : L10n.format("desktop.perm.folders_count", fallback: "%d folder(s)", viewModel.liveFilesGrant?.roots.count ?? 0))
                        : L10n.text("desktop.perm.off", fallback: "Off"),
                    tint: viewModel.liveFilesGrant != nil ? Color(red: 0.16, green: 0.72, blue: 0.44) : .secondary
                )
                Divider()
                KeyValueRow(
                    label: L10n.text("shell.title", fallback: "Shell Access"),
                    value: viewModel.liveShellGrant != nil
                        ? L10n.text("desktop.perm.enabled", fallback: "Enabled")
                        : L10n.text("desktop.perm.off", fallback: "Off"),
                    tint: viewModel.liveShellGrant != nil ? Color(red: 0.16, green: 0.72, blue: 0.44) : .secondary
                )
                Divider()
                KeyValueRow(
                    label: L10n.text("desktop.window.title", fallback: "Desktop Access"),
                    value: viewModel.liveComputerGrant.map {
                        $0.can_input
                            ? L10n.text("desktop.perm.control", fallback: "Viewing & Control")
                            : L10n.text("desktop.perm.observe", fallback: "Screen Viewing")
                    } ?? L10n.text("desktop.perm.off", fallback: "Off"),
                    tint: viewModel.liveComputerGrant != nil ? Color(red: 0.16, green: 0.72, blue: 0.44) : .secondary
                )
                Divider()
                KeyValueRow(
                    label: L10n.text("desktop.overview.pending_approvals", fallback: "Pending Approvals"),
                    value: "\(viewModel.overview.approvalsPending)",
                    tint: viewModel.overview.approvalsPending > 0 ? .orange : .secondary
                )
            }
        }
    }

    private var localMCPQuickStrip: some View {
        DesktopSurfaceGroup(
            title: L10n.text("desktop.overview.local_mcp_title", fallback: "Local MCP Stdio Bridge"),
            trailing: {
                Button {
                    viewModel.copyMCPConfigToClipboard()
                } label: {
                    Label(
                        viewModel.copiedMCPConfig
                            ? L10n.text("desktop.copied", fallback: "Copied")
                            : L10n.text("desktop.connections.copy_json", fallback: "Copy MCP JSON"),
                        systemImage: viewModel.copiedMCPConfig ? "checkmark" : "doc.on.doc"
                    )
                    .font(.system(size: 12))
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
            }
        ) {
            HStack(spacing: 12) {
                Image(systemName: "terminal")
                    .font(.system(size: 14))
                    .foregroundStyle(.secondary)
                Text("\(viewModel.daemonBinaryPath) mcp-stdio")
                    .font(.system(size: 12, design: .monospaced))
                    .foregroundStyle(.primary)
                    .textSelection(.enabled)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Spacer(minLength: 4)
            }
            .padding(.vertical, 4)
        }
    }

    private var telemetrySummarySection: some View {
        let stats = viewModel.recordsViewModel.stats
        return DesktopSurfaceGroup(
            title: L10n.text("desktop.overview.telemetry_title", fallback: "Recent MCP Activity"),
            trailing: {
                Button(L10n.text("desktop.overview.view_logs", fallback: "View All Logs")) {
                    viewModel.selectSection(.activity)
                }
                .buttonStyle(.plain)
                .font(.system(size: 12))
                .foregroundStyle(Color.accentColor)
            }
        ) {
            VStack(alignment: .leading, spacing: 14) {
                HStack(spacing: 24) {
                    compactMetric(
                        label: L10n.text("records.kpi.total", fallback: "Total Calls"),
                        value: "\(stats.total_count)"
                    )
                    compactMetric(
                        label: L10n.text("desktop.overview.success_rate", fallback: "Success Rate"),
                        value: TokenFormat.successRate(stats)
                    )
                    compactMetric(
                        label: L10n.text("desktop.overview.est_tokens", fallback: "Est. Tokens"),
                        value: stats.total_tokens > 0 ? "~\(TokenFormat.tokens(stats.total_tokens))" : "—"
                    )
                    compactMetric(
                        label: L10n.text("records.kpi.latency", fallback: "Avg Latency"),
                        value: stats.total_count > 0 ? RecordsViewModel.formatDuration(stats.avg_duration_ms) : "—"
                    )
                    Spacer(minLength: 0)
                }

                TelemetryTrendChartView(
                    series: stats.recent_series,
                    chartHeight: 84,
                    showHeader: true,
                    showLatestFooter: true
                )
            }
            .padding(.vertical, 4)
        }
    }

    private func compactMetric(label: String, value: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label)
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
            Text(value)
                .font(.system(size: 16, weight: .semibold))
                .foregroundStyle(.primary)
                .monospacedDigit()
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
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline) {
                Text(title)
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(.primary)
                Spacer(minLength: 8)
                trailing()
            }

            content()
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .background(
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .fill(Color(nsColor: .controlBackgroundColor))
                )
                .overlay(
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .stroke(Color.primary.opacity(0.08), lineWidth: 1)
                )
        }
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
        HStack(spacing: 5) {
            Circle()
                .fill(tint)
                .frame(width: 6, height: 6)
            Text(title)
                .font(.system(size: 11.5, weight: .medium))
                .foregroundStyle(tint)
        }
        .padding(.horizontal, 9)
        .padding(.vertical, 3.5)
        .background(
            Capsule()
                .fill(tint.opacity(0.12))
        )
    }
}

struct InlineStatusBanner: View {
    let text: String
    let isError: Bool
    let onDismiss: () -> Void

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: isError ? "exclamationmark.triangle.fill" : "checkmark.circle.fill")
                .foregroundStyle(isError ? Color.red : Color(red: 0.16, green: 0.72, blue: 0.44))
            Text(text)
                .font(.system(size: 12.5))
                .foregroundStyle(.primary)
                .textSelection(.enabled)
            Spacer(minLength: 8)
            Button {
                onDismiss()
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
            RoundedRectangle(cornerRadius: 8, style: .continuous)
                .fill((isError ? Color.red : Color(red: 0.16, green: 0.72, blue: 0.44)).opacity(0.10))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 8, style: .continuous)
                .stroke((isError ? Color.red : Color(red: 0.16, green: 0.72, blue: 0.44)).opacity(0.24), lineWidth: 1)
        )
    }
}

func localizedTunnelState(_ raw: String) -> String {
    switch raw {
    case "running":
        return L10n.text("tunnel.state.running", fallback: "Running")
    case "starting":
        return L10n.text("tunnel.state.starting", fallback: "Starting")
    case "backing_off":
        return L10n.text("tunnel.state.backing_off", fallback: "Retrying")
    case "disabled":
        return L10n.text("tunnel.state.disabled", fallback: "Disabled")
    case "not_configured":
        return L10n.text("tunnel.state.not_configured", fallback: "Not configured")
    default:
        return raw.isEmpty ? "—" : raw
    }
}
