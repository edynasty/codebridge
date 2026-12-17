import AppKit
import CodeBridgeIPC
import SwiftUI

// MARK: - Projects Workspace Pane

struct DesktopProjectsPane: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel

    var body: some View {
        HSplitView {
            projectListColumn
                .frame(minWidth: 260, idealWidth: 300, maxWidth: 380)
            projectDetailColumn
                .frame(minWidth: 460, maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private var projectListColumn: some View {
        VStack(spacing: 0) {
            HStack {
                Text(L10n.text("projects.window.title", fallback: "My Projects"))
                    .font(.system(size: 13, weight: .semibold))
                Spacer()
                Button {
                    viewModel.promptAndAddProject()
                } label: {
                    Label(L10n.text("projects.add", fallback: "Add Project…"), systemImage: "plus")
                        .labelStyle(.iconOnly)
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
                .help(L10n.text("projects.add", fallback: "Add Project…"))
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)

            Divider()

            if viewModel.projects.isEmpty {
                VStack(spacing: 10) {
                    Spacer()
                    Image(systemName: "folder.badge.plus")
                        .font(.system(size: 28))
                        .foregroundStyle(.secondary)
                    Text(L10n.text("projects.empty", fallback: "No projects registered. Add a folder to begin."))
                        .font(.system(size: 12.5))
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                        .padding(.horizontal, 20)
                    Button(L10n.text("projects.add", fallback: "Add Project…")) {
                        viewModel.promptAndAddProject()
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                    Spacer()
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                List(viewModel.projects, id: \.project_id, selection: Binding(
                    get: { viewModel.selectedProjectID },
                    set: { id in
                        if let id { viewModel.selectProject(id) }
                    }
                )) { project in
                    HStack(spacing: 10) {
                        Image(systemName: project.roots.allSatisfy(\.available) ? "folder.fill" : "folder.badge.questionmark")
                            .foregroundStyle(project.roots.allSatisfy(\.available) ? Color.accentColor : Color.orange)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(project.name)
                                .font(.system(size: 13, weight: .medium))
                                .lineLimit(1)
                            if let root = project.roots.first?.path {
                                Text(abbreviateHomePath(root))
                                    .font(.system(size: 11, design: .monospaced))
                                    .foregroundStyle(.secondary)
                                    .lineLimit(1)
                                    .truncationMode(.middle)
                            }
                        }
                        Spacer(minLength: 4)
                    }
                    .padding(.vertical, 3)
                    .tag(project.project_id)
                }
                .listStyle(.inset)
            }
        }
        .background(Color(nsColor: .underPageBackgroundColor).opacity(0.45))
    }

    @ViewBuilder
    private var projectDetailColumn: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 20) {
                if let err = viewModel.projectsError {
                    InlineStatusBanner(text: err, isError: true) {
                        viewModel.projectsError = nil
                    }
                }

                if let project = viewModel.selectedProject {
                    HStack(alignment: .center, spacing: 12) {
                        VStack(alignment: .leading, spacing: 3) {
                            Text(project.name)
                                .font(.system(size: 20, weight: .semibold))
                            Text(project.project_id)
                                .font(.system(size: 11, design: .monospaced))
                                .foregroundStyle(.secondary)
                                .textSelection(.enabled)
                        }
                        Spacer(minLength: 8)
                        Button(L10n.text("projects.rename", fallback: "Rename…")) {
                            viewModel.promptAndRenameProject(project)
                        }
                        .buttonStyle(.bordered)
                        .controlSize(.small)

                        Button(L10n.text("projects.archive", fallback: "Remove Registration…"), role: .destructive) {
                            viewModel.confirmAndArchiveProject(project)
                        }
                        .buttonStyle(.bordered)
                        .controlSize(.small)
                    }

                    DesktopSurfaceGroup(title: L10n.text("desktop.projects.roots_title", fallback: "Registered Folders")) {
                        VStack(spacing: 0) {
                            ForEach(Array(project.roots.enumerated()), id: \.offset) { index, root in
                                if index > 0 { Divider() }
                                HStack(spacing: 10) {
                                    Image(systemName: root.available ? "checkmark.circle.fill" : "exclamationmark.triangle.fill")
                                        .foregroundStyle(root.available ? Color(red: 0.16, green: 0.72, blue: 0.44) : Color.orange)
                                    Text(root.path)
                                        .font(.system(size: 12, design: .monospaced))
                                        .textSelection(.enabled)
                                        .lineLimit(1)
                                        .truncationMode(.middle)
                                    Spacer(minLength: 8)
                                    Button {
                                        viewModel.revealInFinder(root.path)
                                    } label: {
                                        Label(L10n.text("desktop.projects.reveal", fallback: "Reveal"), systemImage: "folder")
                                            .font(.system(size: 11.5))
                                    }
                                    .buttonStyle(.bordered)
                                    .controlSize(.small)
                                }
                                .padding(.vertical, 6)
                            }
                        }
                    }

                    DesktopSurfaceGroup(
                        title: L10n.text("sessions.heading", fallback: "Sessions"),
                        trailing: {
                            Button {
                                viewModel.promptAndOpenSession(for: project)
                            } label: {
                                Label(L10n.text("sessions.new", fallback: "New Session…"), systemImage: "plus")
                                    .font(.system(size: 12))
                            }
                            .buttonStyle(.bordered)
                            .controlSize(.small)
                        }
                    ) {
                        if viewModel.projectSessions.isEmpty {
                            Text(L10n.text("desktop.projects.no_sessions", fallback: "No sessions recorded for this project yet."))
                                .font(.system(size: 12.5))
                                .foregroundStyle(.secondary)
                                .padding(.vertical, 8)
                        } else {
                            VStack(spacing: 0) {
                                ForEach(Array(viewModel.projectSessions.enumerated()), id: \.element.session_id) { idx, session in
                                    if idx > 0 { Divider() }
                                    HStack(spacing: 10) {
                                        VStack(alignment: .leading, spacing: 2) {
                                            Text(session.title.isEmpty ? L10n.text("sessions.untitled", fallback: "Untitled Session") : session.title)
                                                .font(.system(size: 13, weight: .medium))
                                            Text("\(session.caller_class == "remote_ai" ? "ChatGPT" : L10n.text("sessions.owner.local", fallback: "This Mac")) · \(session.session_id)")
                                                .font(.system(size: 11, design: .monospaced))
                                                .foregroundStyle(.secondary)
                                        }
                                        Spacer()
                                        StatusPill(
                                            title: session.status == "open"
                                                ? L10n.text("common.active", fallback: "Active")
                                                : L10n.text("common.archived", fallback: "Archived"),
                                            tint: session.status == "open" ? Color(red: 0.16, green: 0.72, blue: 0.44) : .secondary
                                        )
                                        if session.status == "open" {
                                            Button(L10n.text("sessions.archive", fallback: "Archive Session…")) {
                                                viewModel.archiveProjectSession(session)
                                            }
                                            .buttonStyle(.bordered)
                                            .controlSize(.small)
                                        }
                                    }
                                    .padding(.vertical, 7)
                                }
                            }
                        }
                    }
                } else {
                    VStack(spacing: 10) {
                        Text(L10n.text("desktop.projects.select_prompt", fallback: "Select a registered project or add a local folder."))
                            .font(.system(size: 13))
                            .foregroundStyle(.secondary)
                    }
                    .frame(maxWidth: .infinity, minHeight: 240)
                }
            }
            .padding(24)
            .frame(maxWidth: 820, alignment: .leading)
        }
    }
}

// MARK: - Permissions Workspace Pane (Apple System Settings Style)

struct DesktopPermissionsPane: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel

    var body: some View {
        Form {
            if let banner = viewModel.permissionsBanner {
                Section {
                    InlineStatusBanner(text: banner, isError: viewModel.permissionsBannerIsError) {
                        viewModel.permissionsBanner = nil
                    }
                }
            }

            // 0. Target Endpoint / Principal Selector
            if !viewModel.principals.isEmpty {
                Section {
                    Picker(
                        L10n.text("desktop.perm.principal", fallback: "Endpoint"),
                        selection: Binding(
                            get: { viewModel.selectedPrincipal?.principal_id ?? "" },
                            set: { viewModel.selectPrincipal($0) }
                        )
                    ) {
                        ForEach(viewModel.principals) { principal in
                            Text(principalPickerLabel(principal))
                                .tag(principal.principal_id)
                        }
                    }

                    if let selected = viewModel.selectedPrincipal {
                        LabeledContent(L10n.text("desktop.perm.principal_id", fallback: "Principal ID")) {
                            Text(selected.principal_id)
                                .font(.system(size: 11.5, design: .monospaced))
                                .foregroundStyle(.secondary)
                                .textSelection(.enabled)
                        }
                    }
                } header: {
                    Text(L10n.text("desktop.perm.principal_section", fallback: "Authorized Endpoint"))
                } footer: {
                    Text(L10n.text(
                        "desktop.perm.principal_footer",
                        fallback: "Files, Shell, and Desktop authorizations are isolated per endpoint (Tunnel, Universal Hub, Embedded HTTP, or Local MCP)."
                    ))
                }
            }

            // 1. Files Access
            Section {
                LabeledContent(L10n.text("desktop.perm.status", fallback: "Status")) {
                    if let live = viewModel.liveFilesGrant {
                        StatusPill(
                            title: live.broad
                                ? L10n.text("desktop.perm.broad", fallback: "Broad Access")
                                : L10n.text("desktop.perm.enabled", fallback: "Enabled"),
                            tint: Color(red: 0.16, green: 0.72, blue: 0.44)
                        )
                    } else {
                        StatusPill(
                            title: L10n.text("desktop.perm.off", fallback: "Off"),
                            tint: .secondary
                        )
                    }
                }

                if let live = viewModel.liveFilesGrant {
                    LabeledContent(L10n.text("desktop.perm.actions", fallback: "Allowed Actions")) {
                        Text(live.actions.joined(separator: ", "))
                            .font(.system(size: 12, design: .monospaced))
                            .foregroundStyle(.secondary)
                    }
                    LabeledContent(L10n.text("desktop.perm.scope", fallback: "Scope")) {
                        VStack(alignment: .trailing, spacing: 2) {
                            if live.broad {
                                Text(L10n.text("files.scope.all", fallback: "All filesystem paths reachable by the daemon's macOS user"))
                                    .font(.system(size: 12))
                                    .foregroundStyle(.orange)
                                    .multilineTextAlignment(.trailing)
                            } else {
                                ForEach(live.roots.prefix(5), id: \.self) { root in
                                    Text(abbreviateHomePath(root))
                                        .font(.system(size: 11.5, design: .monospaced))
                                        .foregroundStyle(.secondary)
                                }
                                if live.roots.count > 5 {
                                    Text("+\(live.roots.count - 5) more")
                                        .font(.system(size: 11))
                                        .foregroundStyle(.secondary)
                                }
                            }
                        }
                    }
                }

                HStack {
                    Spacer()
                    if viewModel.liveFilesGrant != nil {
                        Button(L10n.text("files.revoke", fallback: "Revoke Files Access"), role: .destructive) {
                            viewModel.confirmAndRevokeFilesAccess()
                        }
                        .disabled(viewModel.permissionsLoading)
                    } else {
                        Button(L10n.text("desktop.perm.grant_files", fallback: "Grant Folder Access…")) {
                            viewModel.promptAndGrantFilesAccess()
                        }
                        .buttonStyle(.borderedProminent)
                        .disabled(viewModel.permissionsLoading)
                    }
                }
            } header: {
                Text(L10n.text("files.title", fallback: "Files Access"))
            } footer: {
                Text(L10n.text(
                    "desktop.perm.files_footer",
                    fallback: "Native file reads, searches, and edits are bound to your authenticated endpoint. macOS privacy consent remains separate."
                ))
            }

            // 2. Shell Access
            Section {
                LabeledContent(L10n.text("desktop.perm.status", fallback: "Status")) {
                    StatusPill(
                        title: viewModel.liveShellGrant != nil
                            ? L10n.text("desktop.perm.enabled", fallback: "Enabled")
                            : L10n.text("desktop.perm.off", fallback: "Off"),
                        tint: viewModel.liveShellGrant != nil ? Color(red: 0.16, green: 0.72, blue: 0.44) : .secondary
                    )
                }

                if let live = viewModel.liveShellGrant {
                    LabeledContent(L10n.text("desktop.perm.grant_id", fallback: "Grant ID")) {
                        Text(live.grant_id)
                            .font(.system(size: 11.5, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .textSelection(.enabled)
                    }
                }

                HStack {
                    Spacer()
                    if viewModel.liveShellGrant != nil {
                        Button(L10n.text("shell.revoke.active", fallback: "Revoke and Stop Active Commands"), role: .destructive) {
                            viewModel.confirmAndRevokeShellAccess()
                        }
                        .disabled(viewModel.permissionsLoading)
                    } else {
                        Button(L10n.text("shell.enable", fallback: "Allow Full User Shell")) {
                            viewModel.confirmAndGrantShellAccess()
                        }
                        .buttonStyle(.borderedProminent)
                        .disabled(viewModel.permissionsLoading)
                    }
                }
            } header: {
                Text(L10n.text("shell.title", fallback: "Shell Access"))
            } footer: {
                Text(L10n.text(
                    "desktop.perm.shell_footer",
                    fallback: "Runs non-interactive commands as your macOS user (working directory is not a sandbox). Revocation stops active commands immediately."
                ))
            }

            // 3. Desktop Access & macOS Privacy (TCC)
            Section {
                tccRow(
                    title: L10n.text("desktop.tcc.screen", fallback: "Screen Recording"),
                    granted: viewModel.privacy.screenRecording,
                    anchor: "Privacy_ScreenCapture"
                )
                tccRow(
                    title: L10n.text("desktop.tcc.accessibility", fallback: "Accessibility"),
                    granted: viewModel.privacy.accessibility,
                    anchor: "Privacy_Accessibility"
                )
                tccRow(
                    title: L10n.text("desktop.tcc.input", fallback: "Input Monitoring"),
                    granted: viewModel.privacy.inputMonitoring,
                    anchor: "Privacy_ListenEvent"
                )

                LabeledContent(L10n.text("desktop.perm.codebridge_grant", fallback: "CodeBridge Desktop Authorization")) {
                    if let grant = viewModel.liveComputerGrant {
                        StatusPill(
                            title: grant.can_input
                                ? L10n.text("desktop.perm.control", fallback: "Viewing & Control")
                                : L10n.text("desktop.perm.observe", fallback: "Screen Viewing"),
                            tint: Color(red: 0.16, green: 0.72, blue: 0.44)
                        )
                    } else {
                        StatusPill(title: L10n.text("desktop.perm.off", fallback: "Off"), tint: .secondary)
                    }
                }

                if !viewModel.computerSessionSnapshots.isEmpty {
                    ForEach(viewModel.computerSessionSnapshots, id: \.id) { entry in
                        HStack {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(entry.id)
                                    .font(.system(size: 12, design: .monospaced))
                                Text(entry.snapshot.human_hold
                                    ? L10n.text("desktop.control.human", fallback: "You have control")
                                    : (entry.snapshot.controller == .agent
                                        ? L10n.text("desktop.control.agent", fallback: "Agent has control")
                                        : L10n.text("desktop.control.none", fallback: "No input controller")))
                                    .font(.system(size: 11.5))
                                    .foregroundStyle(.secondary)
                            }
                            Spacer()
                            if entry.snapshot.human_hold {
                                Button(L10n.text("desktop.resume", fallback: "Resume Agent After Fresh View")) {
                                    viewModel.resumeComputerSession(entry.id)
                                }
                                .controlSize(.small)
                            }
                        }
                    }
                }

                HStack(spacing: 8) {
                    if !viewModel.computerSessionSnapshots.isEmpty {
                        Button(L10n.text("desktop.stop", fallback: "Stop Agent Control"), role: .destructive) {
                            viewModel.emergencyStopComputer()
                        }
                    }
                    Spacer()
                    if viewModel.liveComputerGrant != nil {
                        Button(L10n.text("desktop.revoke", fallback: "Revoke Desktop Access"), role: .destructive) {
                            viewModel.revokeComputerAccess()
                        }
                        .disabled(viewModel.permissionsLoading)
                    } else {
                        Button(L10n.text("desktop.allow.observe", fallback: "Allow Screen Viewing")) {
                            viewModel.confirmAndGrantComputerAccess(input: false)
                        }
                        .disabled(viewModel.permissionsLoading)
                        Button(L10n.text("desktop.allow.control", fallback: "Allow Viewing & Control")) {
                            viewModel.confirmAndGrantComputerAccess(input: true)
                        }
                        .buttonStyle(.borderedProminent)
                        .disabled(viewModel.permissionsLoading)
                    }
                }
            } header: {
                Text(L10n.text("desktop.window.title", fallback: "Desktop Access"))
            } footer: {
                Text(L10n.text(
                    "desktop.perm.desktop_footer",
                    fallback: "macOS Privacy permissions belong strictly to CodeBridge.app (never codebridged). Physical keyboard or mouse input immediately preempts agent control."
                ))
            }

            // 4. Browser & Pending Approvals
            Section(L10n.text("desktop.perm.approvals_section", fallback: "Browser & Approvals")) {
                LabeledContent(L10n.text("desktop.overview.pending_approvals", fallback: "Pending Approvals")) {
                    Text("\(viewModel.overview.approvalsPending)")
                        .monospacedDigit()
                        .foregroundStyle(viewModel.overview.approvalsPending > 0 ? .orange : .secondary)
                }
                HStack(spacing: 10) {
                    Button(L10n.text("records.action.browse_grants", fallback: "Manage Browser Grants…")) {
                        viewModel.onOpenBrowseGrants?()
                    }
                    Button(L10n.text("desktop.perm.completed_inbox", fallback: "Completed Tasks Inbox…")) {
                        viewModel.onOpenCompletionInbox?()
                    }
                    Spacer()
                }
            }
        }
        .formStyle(.grouped)
        .scrollContentBackground(.hidden)
        .background(Color(nsColor: .windowBackgroundColor))
    }

    private func principalPickerLabel(_ principal: PrincipalInfo) -> String {
        let kindTag: String
        switch principal.kind {
        case "hub_split":
            kindTag = L10n.text("desktop.principal.kind.hub_split", fallback: "Universal Hub")
        case "hub_embedded":
            kindTag = L10n.text("desktop.principal.kind.hub_embedded", fallback: "Embedded HTTP")
        case "tunnel":
            kindTag = L10n.text("desktop.principal.kind.tunnel", fallback: "OpenAI Tunnel")
        case "local_mcp":
            kindTag = L10n.text("desktop.principal.kind.local_mcp", fallback: "Local MCP")
        default:
            kindTag = principal.kind
        }
        let statusTag = principal.active ? "" : " (\(L10n.text("common.inactive", fallback: "Inactive")))"
        return "\(principal.label) · \(kindTag)\(statusTag)"
    }

    private func tccRow(title: String, granted: Bool, anchor: String) -> some View {
        LabeledContent(title) {
            HStack(spacing: 10) {
                StatusPill(
                    title: granted
                        ? L10n.text("common.granted", fallback: "Granted")
                        : L10n.text("common.not_granted", fallback: "Not granted"),
                    tint: granted ? Color(red: 0.16, green: 0.72, blue: 0.44) : .secondary
                )
                Button(L10n.text("desktop.tcc.open_settings", fallback: "System Settings")) {
                    viewModel.openSystemPrivacyPane(anchor)
                }
                .controlSize(.small)
            }
        }
    }
}

// MARK: - Connections & Tunnel Pane (Apple System Settings Style)

struct DesktopConnectionsPane: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel

    var body: some View {
        Form {
            // 1. Embedded HTTP MCP Server (Universal: Streamable HTTP + SSE)
            Section {
                if let err = viewModel.embeddedHubError {
                    InlineStatusBanner(text: err, isError: true) {
                        viewModel.embeddedHubError = nil
                    }
                }

                LabeledContent(L10n.text("desktop.perm.status", fallback: "Status")) {
                    let running = viewModel.embeddedHubStatus?.running ?? false
                    StatusPill(
                        title: running
                            ? L10n.text("desktop.hub.embedded.running", fallback: "Running")
                            : L10n.text("desktop.hub.embedded.stopped", fallback: "Stopped"),
                        tint: running ? Color(red: 0.16, green: 0.72, blue: 0.44) : .secondary
                    )
                }

                if let status = viewModel.embeddedHubStatus, status.running {
                    LabeledContent(L10n.text("desktop.hub.embedded.mcp_endpoint", fallback: "MCP Endpoint")) {
                        Text(viewModel.embeddedMCPURL)
                            .font(.system(size: 11.5, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .textSelection(.enabled)
                    }
                    LabeledContent(L10n.text("desktop.hub.embedded.sse_endpoint", fallback: "Legacy SSE")) {
                        Text(viewModel.embeddedSSEURL)
                            .font(.system(size: 11.5, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .textSelection(.enabled)
                    }
                    if let principalID = status.principal_id, !principalID.isEmpty {
                        LabeledContent(L10n.text("desktop.perm.principal_id", fallback: "Principal ID")) {
                            Text(principalID)
                                .font(.system(size: 11.5, design: .monospaced))
                                .foregroundStyle(.secondary)
                                .textSelection(.enabled)
                        }
                    }

                    LabeledContent(L10n.text("desktop.hub.embedded.connected_apps", fallback: "Connected Apps")) {
                        let count = status.connected_clients.count
                        StatusPill(
                            title: count > 0
                                ? L10n.format("desktop.hub.embedded.connected_count", fallback: "%d connected", count)
                                : L10n.text("desktop.hub.embedded.connected_none", fallback: "No active apps"),
                            tint: count > 0 ? Color(red: 0.16, green: 0.72, blue: 0.44) : .secondary
                        )
                    }

                    if status.connected_clients.isEmpty {
                        Text(L10n.text(
                            "desktop.hub.embedded.connected_empty_hint",
                            fallback: "Apps that connect over /mcp or /sse (Muse, Gemini, Claude, Cursor, etc.) will appear here automatically."
                        ))
                        .font(.system(size: 11.5))
                        .foregroundStyle(.secondary)
                    } else {
                        VStack(alignment: .leading, spacing: 6) {
                            ForEach(status.connected_clients) { client in
                                ConnectedMCPClientRow(client: client)
                            }
                        }
                    }
                }

                Toggle(
                    L10n.text("desktop.hub.embedded.enable", fallback: "Enable Embedded HTTP MCP Server"),
                    isOn: Binding(
                        get: { viewModel.embeddedEnabledInput },
                        set: {
                            viewModel.embeddedEnabledInput = $0
                            viewModel.embeddedFormDirty = true
                        }
                    )
                )

                TextField(
                    L10n.text("desktop.hub.embedded.listen", fallback: "Listen Address"),
                    text: Binding(
                        get: { viewModel.embeddedListenInput },
                        set: {
                            viewModel.embeddedListenInput = $0
                            viewModel.embeddedFormDirty = true
                        }
                    ),
                    prompt: Text("127.0.0.1:8090")
                )
                .font(.system(size: 12.5, design: .monospaced))

                TextField(
                    L10n.text("desktop.hub.embedded.public_url", fallback: "Public URL (Optional)"),
                    text: Binding(
                        get: { viewModel.embeddedPublicURLInput },
                        set: {
                            viewModel.embeddedPublicURLInput = $0
                            viewModel.embeddedFormDirty = true
                        }
                    ),
                    prompt: Text("https://mcp.example.com")
                )
                .font(.system(size: 12.5, design: .monospaced))

                Toggle(
                    L10n.text("desktop.hub.embedded.accept_peers", fallback: "Accept Peer PCs over /hub/v1/connect (Embedded Hub)"),
                    isOn: Binding(
                        get: { viewModel.embeddedAcceptPeersInput },
                        set: {
                            viewModel.embeddedAcceptPeersInput = $0
                            viewModel.embeddedFormDirty = true
                        }
                    )
                )

                Toggle(
                    L10n.text("desktop.hub.embedded.allow_computer", fallback: "Allow Desktop tools when authorized"),
                    isOn: Binding(
                        get: { viewModel.embeddedAllowComputerInput },
                        set: {
                            viewModel.embeddedAllowComputerInput = $0
                            viewModel.embeddedFormDirty = true
                        }
                    )
                )

                Picker(
                    L10n.text("desktop.hub.embedded.token_scope", fallback: "Token Scope"),
                    selection: $viewModel.embeddedTokenScopeInput
                ) {
                    Text(L10n.text("desktop.hub.embedded.scope_local", fallback: "Local Machine (local_mcp)"))
                        .tag("local_mcp")
                    Text(L10n.text("desktop.hub.embedded.scope_remote", fallback: "Remote / Multi-PC (remote_ai)"))
                        .tag("remote_ai")
                }

                if let token = viewModel.latestEmbeddedToken, !token.isEmpty {
                    LabeledContent(L10n.text("desktop.hub.embedded.one_time_token", fallback: "Bearer Token (Shown Once)")) {
                        HStack(spacing: 8) {
                            Text(token)
                                .font(.system(size: 11.5, design: .monospaced))
                                .textSelection(.enabled)
                                .lineLimit(1)
                                .truncationMode(.middle)
                            Button {
                                viewModel.copyEmbeddedTokenToClipboard()
                            } label: {
                                Label(
                                    viewModel.copiedEmbeddedToken
                                        ? L10n.text("desktop.copied", fallback: "Copied")
                                        : L10n.text("common.copy", fallback: "Copy"),
                                    systemImage: viewModel.copiedEmbeddedToken ? "checkmark" : "doc.on.doc"
                                )
                            }
                            .controlSize(.small)
                        }
                    }
                }

                VStack(alignment: .leading, spacing: 8) {
                    Text(viewModel.embeddedHTTPConfigJSON)
                        .font(.system(size: 11.5, design: .monospaced))
                        .textSelection(.enabled)
                        .padding(10)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(
                            RoundedRectangle(cornerRadius: 7, style: .continuous)
                                .fill(Color.primary.opacity(0.04))
                        )

                    HStack {
                        Button(L10n.text("desktop.hub.embedded.rotate_token", fallback: "Rotate Bearer Token")) {
                            viewModel.rotateEmbeddedLocalToken()
                        }
                        .disabled(viewModel.embeddedHubApplying)

                        Button {
                            viewModel.copyEmbeddedHTTPConfigToClipboard()
                        } label: {
                            Label(
                                viewModel.copiedEmbeddedHTTPConfig
                                    ? L10n.text("desktop.copied", fallback: "Copied")
                                    : L10n.text("desktop.hub.embedded.copy_json", fallback: "Copy HTTP MCP JSON"),
                                systemImage: viewModel.copiedEmbeddedHTTPConfig ? "checkmark" : "doc.on.doc"
                            )
                        }
                        .buttonStyle(.bordered)

                        Spacer()

                        Button(L10n.text("common.refresh", fallback: "Refresh")) {
                            viewModel.refreshEmbeddedHub(silent: false)
                        }
                        .disabled(viewModel.embeddedHubLoading || viewModel.embeddedHubApplying)

                        Button {
                            viewModel.applyEmbeddedHubConfiguration()
                        } label: {
                            if viewModel.embeddedHubApplying {
                                ProgressView().controlSize(.small)
                            } else {
                                Text(L10n.text("tunnel.apply", fallback: "Apply"))
                            }
                        }
                        .buttonStyle(.borderedProminent)
                        .disabled(viewModel.embeddedHubApplying)
                    }
                }

                if let fb = viewModel.embeddedFeedback {
                    InlineStatusBanner(text: fb, isError: viewModel.embeddedFeedbackIsError) {
                        viewModel.embeddedFeedback = nil
                    }
                }
            } header: {
                Text(L10n.text("desktop.hub.embedded.heading", fallback: "Embedded HTTP MCP Server"))
            } footer: {
                Text(L10n.text(
                    "desktop.hub.embedded.footer",
                    fallback: "Runs an authenticated Streamable HTTP (/mcp) and Legacy SSE (/sse) MCP server inside codebridged for Muse, Gemini, Claude, Cursor, and Antigravity. Disabled by default; never exposes unauthenticated listeners."
                ))
            }

            // 2. Universal Remote MCP Hub (Multi-PC Reverse Link)
            Section {
                if let err = viewModel.hubLinkError {
                    InlineStatusBanner(text: err, isError: true) {
                        viewModel.hubLinkError = nil
                    }
                }

                LabeledContent(L10n.text("desktop.perm.status", fallback: "Status")) {
                    let state = viewModel.hubLinkStatus?.state ?? "not_configured"
                    let connected = viewModel.hubLinkStatus?.connected ?? false
                    StatusPill(
                        title: localizedHubLinkState(state),
                        tint: connected ? Color(red: 0.16, green: 0.72, blue: 0.44) : .secondary
                    )
                }

                if let status = viewModel.hubLinkStatus, status.configured {
                    if let hubID = status.hub_id, !hubID.isEmpty {
                        LabeledContent(L10n.text("desktop.hub.link.hub_id", fallback: "Hub ID")) {
                            Text(hubID)
                                .font(.system(size: 11.5, design: .monospaced))
                                .foregroundStyle(.secondary)
                                .textSelection(.enabled)
                        }
                    }
                    if let hostID = status.host_id, !hostID.isEmpty {
                        LabeledContent(L10n.text("desktop.hub.link.host_id", fallback: "Host ID")) {
                            Text(hostID)
                                .font(.system(size: 11.5, design: .monospaced))
                                .foregroundStyle(.secondary)
                                .textSelection(.enabled)
                        }
                    }
                    if let principalID = status.principal_id, !principalID.isEmpty {
                        LabeledContent(L10n.text("desktop.perm.principal_id", fallback: "Principal ID")) {
                            Text(principalID)
                                .font(.system(size: 11.5, design: .monospaced))
                                .foregroundStyle(.secondary)
                                .textSelection(.enabled)
                        }
                    }
                    if let lastErr = status.last_error, !lastErr.isEmpty {
                        LabeledContent(L10n.text("desktop.hub.link.last_error", fallback: "Last Error")) {
                            Text(lastErr)
                                .font(.system(size: 11.5))
                                .foregroundStyle(.orange)
                                .multilineTextAlignment(.trailing)
                        }
                    }
                }

                TextField(
                    L10n.text("desktop.hub.link.url", fallback: "Hub URL"),
                    text: Binding(
                        get: { viewModel.hubURLInput },
                        set: {
                            viewModel.hubURLInput = $0
                            viewModel.hubFormDirty = true
                        }
                    ),
                    prompt: Text("https://mcp.example.com")
                )
                .font(.system(size: 12.5, design: .monospaced))

                SecureField(
                    L10n.text("desktop.hub.link.enrollment_code", fallback: "Enrollment Code"),
                    text: $viewModel.hubEnrollmentCodeInput,
                    prompt: Text(L10n.text("desktop.hub.link.enrollment_placeholder", fallback: "cbenroll_… (one-time code from Hub)"))
                )
                .font(.system(size: 12.5, design: .monospaced))

                TextField(
                    L10n.text("desktop.hub.link.host_name", fallback: "Host Name (Optional)"),
                    text: Binding(
                        get: { viewModel.hubHostNameInput },
                        set: {
                            viewModel.hubHostNameInput = $0
                            viewModel.hubFormDirty = true
                        }
                    ),
                    prompt: Text("MacBook Pro")
                )
                .font(.system(size: 12.5))

                Toggle(
                    L10n.text("desktop.hub.link.allow_computer", fallback: "Allow Desktop tools over Hub when authorized"),
                    isOn: Binding(
                        get: { viewModel.hubAllowComputerInput },
                        set: {
                            viewModel.hubAllowComputerInput = $0
                            viewModel.hubFormDirty = true
                        }
                    )
                )

                if let fb = viewModel.hubFeedback {
                    InlineStatusBanner(text: fb, isError: viewModel.hubFeedbackIsError) {
                        viewModel.hubFeedback = nil
                    }
                }

                HStack {
                    if viewModel.hubLinkStatus?.configured == true {
                        Button(L10n.text("desktop.hub.link.disconnect", fallback: "Disconnect"), role: .destructive) {
                            viewModel.disconnectUniversalHub()
                        }
                        .disabled(viewModel.hubLinkApplying)
                    }
                    Spacer()
                    Button(L10n.text("common.refresh", fallback: "Refresh")) {
                        viewModel.refreshHubLink(silent: false)
                    }
                    .disabled(viewModel.hubLinkLoading || viewModel.hubLinkApplying)

                    Button {
                        viewModel.pairUniversalHub()
                    } label: {
                        if viewModel.hubLinkApplying {
                            ProgressView().controlSize(.small)
                        } else {
                            Text(L10n.text("desktop.hub.link.pair", fallback: "Pair & Connect"))
                        }
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(viewModel.hubLinkApplying)
                }
            } header: {
                Text(L10n.text("desktop.hub.link.heading", fallback: "Universal Remote MCP Hub (Multi-PC)"))
            } footer: {
                Text(L10n.text(
                    "desktop.hub.link.footer",
                    fallback: "Connects this Mac over an outbound WebSocket to a Split codebridge-hub or another PC's Embedded Hub. Once connected, manage per-Hub permissions in the Permissions tab."
                ))
            }

            // 3. OpenAI Secure MCP Tunnel
            Section {
                if let err = viewModel.tunnelError {
                    InlineStatusBanner(text: err, isError: true) {
                        viewModel.tunnelError = nil
                    }
                }

                LabeledContent(L10n.text("desktop.perm.status", fallback: "Status")) {
                    let state = viewModel.tunnelStatus?.state ?? viewModel.overview.tunnelState
                    StatusPill(
                        title: localizedTunnelState(state),
                        tint: state == "running" ? Color(red: 0.16, green: 0.72, blue: 0.44) : .secondary
                    )
                }

                if let status = viewModel.tunnelStatus {
                    if let pid = status.pid, pid > 0 {
                        LabeledContent("PID") {
                            Text(verbatim: "\(pid) · restarts: \(status.restarts) · source: \(status.source)")
                                .font(.system(size: 12, design: .monospaced))
                                .foregroundStyle(.secondary)
                        }
                    }
                    if let bin = status.binary, !bin.isEmpty {
                        LabeledContent(L10n.text("desktop.connections.tunnel_bin", fallback: "Tunnel Binary")) {
                            Text(abbreviateHomePath(bin))
                                .font(.system(size: 11.5, design: .monospaced))
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                                .truncationMode(.middle)
                        }
                    }
                    if let keyFile = status.api_key_file, !keyFile.isEmpty {
                        LabeledContent(L10n.text("desktop.connections.key_file", fallback: "Key File (0600)")) {
                            Text(abbreviateHomePath(keyFile))
                                .font(.system(size: 11.5, design: .monospaced))
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                                .truncationMode(.middle)
                        }
                    }
                }

                TextField(
                    L10n.text("tunnel.field.id", fallback: "Tunnel ID"),
                    text: Binding(
                        get: { viewModel.tunnelIDInput },
                        set: {
                            viewModel.tunnelIDInput = $0
                            viewModel.tunnelIDDirty = true
                        }
                    ),
                    prompt: Text(L10n.text("tunnel.field.id.placeholder", fallback: "tunnel_…"))
                )
                .font(.system(size: 12.5, design: .monospaced))

                SecureField(
                    L10n.text("tunnel.field.key", fallback: "Runtime key"),
                    text: $viewModel.tunnelKeyInput,
                    prompt: Text(L10n.text("tunnel.field.key.placeholder", fallback: "Paste to replace the stored key"))
                )
                .font(.system(size: 12.5, design: .monospaced))

                if let fb = viewModel.tunnelFeedback {
                    InlineStatusBanner(text: fb, isError: viewModel.tunnelFeedbackIsError) {
                        viewModel.tunnelFeedback = nil
                    }
                }

                HStack {
                    Spacer()
                    Button(L10n.text("common.refresh", fallback: "Refresh")) {
                        viewModel.refreshTunnel()
                    }
                    .disabled(viewModel.tunnelLoading || viewModel.tunnelApplying)

                    Button {
                        viewModel.applyTunnelConfiguration()
                    } label: {
                        if viewModel.tunnelApplying {
                            ProgressView().controlSize(.small)
                        } else {
                            Text(L10n.text("tunnel.apply", fallback: "Apply"))
                        }
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(viewModel.tunnelApplying)
                }
            } header: {
                Text(L10n.text("tunnel.heading", fallback: "Secure MCP Tunnel"))
            } footer: {
                Text(L10n.text(
                    "tunnel.note",
                    fallback: "The key is written to a 0600 file and sent to the daemon as a path only. Runs, desktop sessions and the daemon keep running."
                ))
            }

            // 2. Local MCP Stdio Client Configuration
            Section {
                LabeledContent(L10n.text("desktop.connections.daemon_bin", fallback: "Daemon Binary")) {
                    Text(abbreviateHomePath(viewModel.daemonBinaryPath))
                        .font(.system(size: 11.5, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }

                LabeledContent(L10n.text("desktop.connections.mcp_socket", fallback: "MCP Unix Socket")) {
                    Text(abbreviateHomePath(viewModel.mcpSocketPath))
                        .font(.system(size: 11.5, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }

                Toggle(
                    L10n.text("desktop.connections.allow_computer", fallback: "Include -allow-computer in stdio config"),
                    isOn: Binding(
                        get: { viewModel.preferences.mcpAllowComputer },
                        set: { viewModel.preferences.mcpAllowComputer = $0 }
                    )
                )

                VStack(alignment: .leading, spacing: 8) {
                    Text(viewModel.mcpConfigJSON)
                        .font(.system(size: 11.5, design: .monospaced))
                        .textSelection(.enabled)
                        .padding(10)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(
                            RoundedRectangle(cornerRadius: 7, style: .continuous)
                                .fill(Color.primary.opacity(0.04))
                        )

                    HStack {
                        Spacer()
                        Button {
                            viewModel.copyMCPConfigToClipboard()
                        } label: {
                            Label(
                                viewModel.copiedMCPConfig
                                    ? L10n.text("desktop.copied", fallback: "Copied")
                                    : L10n.text("desktop.connections.copy_json", fallback: "Copy MCP JSON"),
                                systemImage: viewModel.copiedMCPConfig ? "checkmark" : "doc.on.doc"
                            )
                        }
                        .buttonStyle(.bordered)
                    }
                }
            } header: {
                Text(L10n.text("desktop.overview.local_mcp_title", fallback: "Local MCP Stdio Bridge"))
            } footer: {
                Text(L10n.text(
                    "desktop.connections.local_mcp_footer",
                    fallback: "Paste this configuration into Muse, Gemini, Claude Desktop, Cursor, Codex, or Antigravity to connect directly over the local Unix socket."
                ))
            }

            // 3. Background Service (LaunchAgent)
            Section {
                LabeledContent(L10n.text("desktop.connections.launchagent", fallback: "LaunchAgent")) {
                    Text(abbreviateHomePath(viewModel.launchAgentPlistPath))
                        .font(.system(size: 11.5, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }

                if let msg = viewModel.serviceActionMessage {
                    InlineStatusBanner(text: msg, isError: viewModel.serviceActionIsError) {
                        viewModel.serviceActionMessage = nil
                    }
                }

                HStack(spacing: 10) {
                    Button(L10n.text("desktop.connections.open_logs", fallback: "Open Logs Folder")) {
                        viewModel.revealInFinder(HostIPCPaths.applicationSupportDirectory + "/logs")
                    }
                    Spacer()
                    Button(L10n.text("desktop.connections.uninstall_service", fallback: "Uninstall"), role: .destructive) {
                        viewModel.uninstallBackgroundService()
                    }
                    .disabled(viewModel.serviceActionBusy)

                    Button {
                        viewModel.installOrUpdateBackgroundService()
                    } label: {
                        if viewModel.serviceActionBusy {
                            ProgressView().controlSize(.small)
                        } else {
                            Text(L10n.text("menu.daemon_update", fallback: "Background Service: Install / Update…"))
                        }
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(viewModel.serviceActionBusy)
                }
            } header: {
                Text(L10n.text("desktop.connections.service_title", fallback: "Background Service"))
            }
        }
        .formStyle(.grouped)
        .scrollContentBackground(.hidden)
        .background(Color(nsColor: .windowBackgroundColor))
        .task(id: viewModel.embeddedHubStatus?.running ?? false) {
            guard viewModel.embeddedHubStatus?.running == true else { return }
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 5_000_000_000)
                if Task.isCancelled { break }
                await MainActor.run {
                    viewModel.refreshEmbeddedHub(silent: true)
                }
            }
        }
    }

    private func localizedHubLinkState(_ state: String) -> String {
        switch state {
        case "connected":
            return L10n.text("desktop.hub.state.connected", fallback: "Connected")
        case "connecting", "reconnecting":
            return L10n.text("desktop.hub.state.connecting", fallback: "Connecting…")
        case "not_configured", "disabled":
            return L10n.text("desktop.hub.state.not_configured", fallback: "Not Configured")
        case "error", "failed":
            return L10n.text("desktop.hub.state.error", fallback: "Error")
        case "stopped":
            return L10n.text("desktop.hub.state.stopped", fallback: "Stopped")
        default:
            return state
        }
    }
}

private struct ConnectedMCPClientRow: View {
    let client: ConnectedMCPClient

    var body: some View {
        HStack(alignment: .center, spacing: 10) {
            Circle()
                .fill(Color(red: 0.16, green: 0.72, blue: 0.44))
                .frame(width: 7, height: 7)

            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(client.client_name)
                        .font(.system(size: 12.5, weight: .medium))
                        .lineLimit(1)
                    if let ver = client.client_version, !ver.isEmpty {
                        Text("v\(ver)")
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }
                    StatusPill(
                        title: transportBadgeTitle,
                        tint: client.transport == "sse" ? .orange : .accentColor
                    )
                    if !client.scope_channel.isEmpty {
                        Text(client.scope_channel)
                            .font(.system(size: 10.5, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .padding(.horizontal, 5)
                            .padding(.vertical, 1)
                            .background(
                                Capsule(style: .continuous)
                                    .fill(Color.primary.opacity(0.06))
                            )
                    }
                }

                HStack(spacing: 8) {
                    if let label = client.token_label, !label.isEmpty {
                        Text(label)
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(.secondary)
                    }
                    Text(L10n.format("desktop.hub.embedded.requests_count", fallback: "%d reqs", client.request_count))
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                    if let activeText = lastActiveDisplay {
                        Text("· \(activeText)")
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                    }
                }
            }

            Spacer(minLength: 4)

            Text(client.session_id)
                .font(.system(size: 10.5, design: .monospaced))
                .foregroundStyle(.tertiary)
                .textSelection(.enabled)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .background(
            RoundedRectangle(cornerRadius: 7, style: .continuous)
                .fill(Color.primary.opacity(0.035))
        )
    }

    private var transportBadgeTitle: String {
        switch client.transport {
        case "sse":
            return "SSE"
        case "streamable_http":
            return "HTTP"
        default:
            return client.transport.uppercased()
        }
    }

    private var lastActiveDisplay: String? {
        guard let raw = client.last_active_at, let date = ApprovalDisplay.date(raw) else {
            return nil
        }
        let elapsed = max(0, Date().timeIntervalSince(date))
        if elapsed < 5 {
            return L10n.text("desktop.hub.embedded.last_active_just_now", fallback: "just now")
        }
        let formatter = RelativeDateTimeFormatter()
        formatter.locale = L10n.locale()
        formatter.unitsStyle = .abbreviated
        let rel = formatter.localizedString(for: date, relativeTo: Date())
        return L10n.format("desktop.hub.embedded.last_active_ago", fallback: "active %@", rel)
    }
}

private func abbreviateHomePath(_ path: String) -> String {
    let home = HostIPCPaths.homeDirectory
    if path == home { return "~" }
    if path.hasPrefix(home + "/") {
        return "~/" + path.dropFirst(home.count + 1)
    }
    return path
}
