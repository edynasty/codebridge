import AppKit
import CodeBridgeIPC
import SwiftUI

// MARK: - Projects Workspace Pane

struct DesktopProjectsPane: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @FocusState private var searchFocused: Bool

    var body: some View {
        HSplitView {
            projectListColumn
                .frame(minWidth: 248, idealWidth: 288, maxWidth: 360)
            projectDetailColumn
                .frame(minWidth: 440, maxWidth: .infinity, maxHeight: .infinity)
        }
        .onChange(of: viewModel.searchFocusToken) { _ in
            searchFocused = true
        }
        .sheet(isPresented: $viewModel.showAddProjectSheet) {
            AddProjectSheet(viewModel: viewModel)
        }
    }

    private var projectListColumn: some View {
        VStack(spacing: 0) {
            HStack(spacing: CBSpacing.md) {
                Text(L10n.text("projects.window.title", fallback: "My Projects"))
                    .font(.system(size: 13, weight: .semibold))
                if viewModel.hasMultipleProjectHosts {
                HStack(spacing: CBSpacing.sm) {
                    Image(systemName: "server.rack")
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                    Picker(
                        L10n.text("desktop.projects.host_filter", fallback: "Host"),
                        selection: Binding(
                            get: { viewModel.selectedProjectHostFilter },
                            set: { viewModel.selectProjectHostFilter($0) }
                        )
                    ) {
                        Text(L10n.text("records.filter.all_hosts", fallback: "All Hosts"))
                            .tag("*")
                        Divider()
                        ForEach(viewModel.hubManagedHosts, id: \.host_id) { host in
                            let label = host.name.isEmpty ? (host.reported_name ?? host.host_id) : host.name
                            let suffix = host.is_local
                                ? " · " + L10n.text("hub.host.local_badge", fallback: "This Mac")
                                : (host.online ? "" : " · " + L10n.text("hub.host.offline_tag", fallback: "Offline"))
                            Text(label + suffix)
                                .tag(host.host_id)
                        }
                    }
                    .labelsHidden()
                    .pickerStyle(.menu)
                    .controlSize(.small)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .padding(.horizontal, CBSpacing.lg)
                .padding(.bottom, CBSpacing.sm)
            }

            if !viewModel.projects.isEmpty {
                    Text("\(viewModel.projects.count)")
                        .font(.system(size: 11, weight: .semibold, design: .rounded).monospacedDigit())
                        .foregroundStyle(.secondary)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 1.5)
                        .background(Capsule().fill(Color.primary.opacity(0.07)))
                }
                Spacer()
                Button {
                    viewModel.promptAndAddProject()
                } label: {
                    Label(L10n.text("projects.add", fallback: "Add Project…"), systemImage: "plus")
                        .labelStyle(.iconOnly)
                        .frame(width: 16, height: 16)
                }
                .cbIconGlassButton()
                .controlSize(.small)
                .help(L10n.text("projects.add", fallback: "Add Project…"))
                .accessibilityLabel(L10n.text("projects.add", fallback: "Add Project…"))
            }
            .padding(.horizontal, CBSpacing.lg + 2)
            .padding(.vertical, 10)

            if viewModel.hasMultipleProjectHosts {
                HStack(spacing: CBSpacing.sm) {
                    Image(systemName: "server.rack")
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                    Picker(
                        L10n.text("desktop.projects.host_filter", fallback: "Host"),
                        selection: Binding(
                            get: { viewModel.selectedProjectHostFilter },
                            set: { viewModel.selectProjectHostFilter($0) }
                        )
                    ) {
                        Text(L10n.text("records.filter.all_hosts", fallback: "All Hosts"))
                            .tag("*")
                        Divider()
                        ForEach(viewModel.hubManagedHosts, id: \.host_id) { host in
                            let label = host.name.isEmpty ? (host.reported_name ?? host.host_id) : host.name
                            let suffix = host.is_local
                                ? " · " + L10n.text("hub.host.local_badge", fallback: "This Mac")
                                : (host.online ? "" : " · " + L10n.text("hub.host.offline_tag", fallback: "Offline"))
                            Text(label + suffix)
                                .tag(host.host_id)
                        }
                    }
                    .labelsHidden()
                    .pickerStyle(.menu)
                    .controlSize(.small)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .padding(.horizontal, CBSpacing.lg)
                .padding(.bottom, CBSpacing.sm)
            }

            if !viewModel.projects.isEmpty {
                HStack(spacing: CBSpacing.sm) {
                    Image(systemName: "magnifyingglass")
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                    TextField(
                        L10n.text("desktop.projects.search_placeholder", fallback: "Filter projects…"),
                        text: $viewModel.projectsSearchQuery
                    )
                    .textFieldStyle(.plain)
                    .font(.system(size: 12))
                    .focused($searchFocused)
                    .onExitCommand {
                        if !viewModel.projectsSearchQuery.isEmpty {
                            viewModel.projectsSearchQuery = ""
                        } else {
                            searchFocused = false
                        }
                    }
                    if !viewModel.projectsSearchQuery.isEmpty {
                        Button {
                            viewModel.projectsSearchQuery = ""
                        } label: {
                            Image(systemName: "xmark.circle.fill")
                                .font(.system(size: 11))
                                .foregroundStyle(.secondary)
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(L10n.text("common.clear", fallback: "Clear"))
                    }
                }
                .padding(.horizontal, CBSpacing.md + 2)
                .padding(.vertical, 6)
                .cbGlassSurface(in: Capsule(), interactive: true)
                .padding(.horizontal, CBSpacing.lg)
                .padding(.bottom, CBSpacing.md + 2)
            }

            Divider().opacity(0.6)

            if viewModel.projects.isEmpty {
                let filteredHost = viewModel.selectedProjectHostFilter
                let isRemoteFilter = filteredHost != "*" && !viewModel.isHostLocal(filteredHost)
                let remoteInfo = viewModel.hostDisplayInfo(for: filteredHost)
                VStack(spacing: CBSpacing.lg) {
                    Spacer()
                    CBIconBadge(
                        systemName: isRemoteFilter && !remoteInfo.online ? "wifi.slash" : "folder.badge.plus",
                        tint: isRemoteFilter && !remoteInfo.online ? CBColor.warning : CBColor.info,
                        size: 42,
                        symbolSize: 19
                    )
                    Text(
                        isRemoteFilter && !remoteInfo.online
                            ? L10n.format("desktop.projects.host_offline_empty", fallback: "%@ is offline. Reconnect it to view or manage its projects.", remoteInfo.label)
                            : L10n.text("projects.empty", fallback: "No projects registered. Add a folder to begin.")
                    )
                    .font(.system(size: 12.5))
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, CBSpacing.xxxl)
                    if !(isRemoteFilter && !remoteInfo.online) {
                        Button(
                            isRemoteFilter
                                ? L10n.format("desktop.projects.add_on_host", fallback: "Add Project on %@…", remoteInfo.label)
                                : L10n.text("projects.add", fallback: "Add Project…")
                        ) {
                            viewModel.promptAndAddProject()
                        }
                        .cbPrimaryButton()
                        .controlSize(.small)
                    }
                    Spacer()
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                let avail = viewModel.filteredAvailableProjects
                let unavail = viewModel.filteredUnavailableProjects
                ScrollView {
                    if avail.isEmpty && unavail.isEmpty {
                        VStack(spacing: CBSpacing.md) {
                            Text(L10n.text("desktop.projects.no_matches", fallback: "No projects match your filter."))
                                .font(.system(size: 12))
                                .foregroundStyle(.secondary)
                            Button(L10n.text("records.filter.reset", fallback: "Reset")) {
                                viewModel.projectsSearchQuery = ""
                            }
                            .cbSecondaryButton()
                            .controlSize(.small)
                        }
                        .padding(.vertical, 28)
                        .frame(maxWidth: .infinity)
                    } else {
                        LazyVStack(alignment: .leading, spacing: CBSpacing.xs) {
                            ForEach(avail, id: \.stableKey) { project in
                                let isLocal = viewModel.isLocalProject(project)
                                let hostInfo = viewModel.hostDisplayInfo(for: project.host_id)
                                ProjectSidebarRow(
                                    project: project,
                                    isAvailable: true,
                                    isSelected: viewModel.selectedProject?.stableKey == project.stableKey,
                                    isLocal: isLocal,
                                    hostBadgeText: (viewModel.hasMultipleProjectHosts || !isLocal) ? hostInfo.label : nil,
                                    onSelect: { viewModel.selectProject(project) },
                                    onRename: { viewModel.promptAndRenameProject(project) },
                                    onReveal: {
                                        if let p = project.roots.first?.path {
                                            viewModel.revealInFinder(p)
                                        }
                                    },
                                    onCopyPath: {
                                        if let p = project.roots.first?.path {
                                            viewModel.copyPathToPasteboard(p)
                                        }
                                    },
                                    onRemove: { viewModel.confirmAndArchiveProject(project) }
                                )
                            }

                            if !unavail.isEmpty {
                                if !avail.isEmpty {
                                    Divider()
                                        .opacity(0.6)
                                        .padding(.vertical, CBSpacing.sm)
                                }
                                HStack(spacing: CBSpacing.sm) {
                                    Image(systemName: "folder.badge.questionmark")
                                        .font(.system(size: 11, weight: .medium))
                                        .foregroundStyle(.secondary)
                                    Text(L10n.format(
                                        "desktop.projects.unavailable_section",
                                        fallback: "Path Unavailable (%d)",
                                        unavail.count
                                    ))
                                    .font(.system(size: 11, weight: .semibold))
                                    .foregroundStyle(.secondary)
                                    .lineLimit(1)
                                    Spacer(minLength: CBSpacing.xs)
                                    Button(role: .destructive) {
                                        viewModel.confirmAndCleanUnavailableProjects()
                                    } label: {
                                        Text(L10n.text("desktop.projects.clean_unavailable", fallback: "Clean All"))
                                            .font(.system(size: 11, weight: .medium))
                                    }
                                    .buttonStyle(.borderless)
                                    .disabled(viewModel.projectsLoading)
                                    .help(L10n.text("desktop.projects.clean_unavailable_help", fallback: "Remove all projects whose folders no longer exist"))
                                }
                                .padding(.horizontal, CBSpacing.sm)
                                .padding(.vertical, CBSpacing.xs)

                                ForEach(unavail, id: \.stableKey) { project in
                                    let isLocal = viewModel.isLocalProject(project)
                                    let hostInfo = viewModel.hostDisplayInfo(for: project.host_id)
                                    ProjectSidebarRow(
                                        project: project,
                                        isAvailable: false,
                                        isSelected: viewModel.selectedProject?.stableKey == project.stableKey,
                                        isLocal: isLocal,
                                        hostBadgeText: (viewModel.hasMultipleProjectHosts || !isLocal) ? hostInfo.label : nil,
                                        onSelect: { viewModel.selectProject(project) },
                                        onRename: { viewModel.promptAndRenameProject(project) },
                                        onReveal: {
                                            if let p = project.roots.first?.path {
                                                viewModel.revealInFinder(p)
                                            }
                                        },
                                        onCopyPath: {
                                            if let p = project.roots.first?.path {
                                                viewModel.copyPathToPasteboard(p)
                                            }
                                        },
                                        onRemove: { viewModel.confirmAndArchiveProject(project) }
                                    )
                                }
                            }
                        }
                        .padding(CBSpacing.md + 2)
                    }
                }
                .cbScrollEdgeSoft()
            }
        }
        .background(CBPaneUnderlay())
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
                    let isAvailable = DesktopWorkspaceViewModel.isProjectAvailable(project)
                    let isLocal = viewModel.isLocalProject(project)
                    let hostInfo = viewModel.hostDisplayInfo(for: project.host_id)
                    CBAdaptiveSplitRow(minLeadingWidth: 240, spacing: CBSpacing.lg, verticalSpacing: CBSpacing.md, verticalAlignment: .center) {
                        HStack(alignment: .center, spacing: CBSpacing.lg + 2) {
                            CBIconBadge(
                                systemName: isAvailable ? "folder.fill" : "folder.badge.questionmark",
                                tint: isAvailable ? CBColor.info : CBColor.neutral,
                                size: 38,
                                symbolSize: 17
                            )
                            VStack(alignment: .leading, spacing: CBSpacing.xs) {
                                HStack(spacing: CBSpacing.md) {
                                    Text(project.name)
                                        .font(.system(size: 20, weight: .semibold))
                                        .foregroundStyle(isAvailable ? .primary : .secondary)
                                    if viewModel.hasMultipleProjectHosts || !isLocal {
                                        CBStatusBadge(
                                            text: isLocal ? L10n.text("hub.host.local_badge", fallback: "This Mac") : hostInfo.label,
                                            tint: isLocal ? CBColor.info : (hostInfo.online ? CBColor.positive : CBColor.warning),
                                            showDot: !isLocal,
                                            compact: true
                                        )
                                    }
                                    if !isAvailable {
                                        CBStatusBadge(
                                            text: L10n.text("desktop.projects.path_unavailable", fallback: "Path Unavailable"),
                                            tint: CBColor.neutral,
                                            showDot: false,
                                            compact: true
                                        )
                                    }
                                }
                                CBCopyableChip(value: project.project_id)
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)

                        HStack(spacing: CBSpacing.md) {
                            Button(L10n.text("projects.rename", fallback: "Rename…")) {
                                viewModel.promptAndRenameProject(project)
                            }
                            .cbSecondaryButton()
                            .controlSize(.small)
                            .fixedSize(horizontal: true, vertical: false)

                            Button(L10n.text("projects.archive", fallback: "Remove Registration…"), role: .destructive) {
                                viewModel.confirmAndArchiveProject(project)
                            }
                            .cbDestructiveButton()
                            .controlSize(.small)
                            .fixedSize(horizontal: true, vertical: false)
                            .disabled(viewModel.projectsLoading)
                        }
                    }

                    if !isAvailable {
                        HStack(spacing: 12) {
                            Image(systemName: "folder.badge.questionmark")
                                .font(.system(size: 16, weight: .medium))
                                .foregroundStyle(.secondary)
                            VStack(alignment: .leading, spacing: 3) {
                                Text(L10n.text(
                                    "desktop.projects.unavailable_banner_title",
                                    fallback: "Folder no longer exists on disk"
                                ))
                                .font(.system(size: 12.5, weight: .semibold))
                                .foregroundStyle(.secondary)
                                Text(L10n.text(
                                    "desktop.projects.unavailable_banner_hint",
                                    fallback: "This path appears to be a deleted snapshot or temporary directory. Removing the registration keeps your project list clean without deleting any files."
                                ))
                                .font(.system(size: 11.5))
                                .foregroundStyle(.secondary)
                            }
                            Spacer(minLength: 8)
                            Button(role: .destructive) {
                                viewModel.confirmAndArchiveProject(project)
                            } label: {
                                Label(
                                    L10n.text("desktop.projects.remove_stale", fallback: "Remove Project"),
                                    systemImage: "trash"
                                )
                                .font(.system(size: 11.5, weight: .medium))
                            }
                            .cbSecondaryButton()
                            .controlSize(.small)
                            .fixedSize(horizontal: true, vertical: false)
                            .disabled(viewModel.projectsLoading)
                        }
                        .padding(.horizontal, 14)
                        .padding(.vertical, 12)
                        .background(
                            RoundedRectangle(cornerRadius: 10, style: .continuous)
                                .fill(Color.primary.opacity(0.04))
                        )
                        .overlay(
                            RoundedRectangle(cornerRadius: 10, style: .continuous)
                                .strokeBorder(Color.primary.opacity(0.10), lineWidth: 0.75)
                        )
                    }

                    CBCard(
                        title: L10n.text("desktop.projects.roots_title", fallback: "Registered Folders"),
                        icon: "folder",
                        iconTint: isAvailable ? CBColor.info : CBColor.neutral
                    ) {
                        VStack(spacing: 0) {
                            ForEach(Array(project.roots.enumerated()), id: \.offset) { index, root in
                                if index > 0 { Divider().opacity(0.55) }
                                HStack(spacing: 10) {
                                    Image(systemName: root.available ? "checkmark.circle.fill" : "folder.badge.questionmark")
                                        .font(.system(size: 13))
                                        .foregroundStyle(root.available ? CBColor.positive : CBColor.neutral)
                                    Text(root.path)
                                        .font(.system(size: 12, design: .monospaced))
                                        .foregroundStyle(root.available ? .primary : .secondary)
                                        .strikethrough(!root.available, color: .secondary.opacity(0.6))
                                        .textSelection(.enabled)
                                        .lineLimit(1)
                                        .truncationMode(.middle)
                                    if !root.available {
                                        CBStatusBadge(
                                            text: L10n.text("desktop.projects.missing_tag", fallback: "Missing"),
                                            tint: CBColor.neutral,
                                            showDot: false,
                                            compact: true
                                        )
                                    }
                                    Spacer(minLength: 8)
                                    if isLocal {
                                        Button {
                                            viewModel.revealInFinder(root.path)
                                        } label: {
                                            Label(L10n.text("desktop.projects.reveal", fallback: "Reveal"), systemImage: "arrow.up.forward.square")
                                                .font(.system(size: 11.5))
                                                .lineLimit(1)
                                        }
                                        .cbSecondaryButton()
                                        .controlSize(.small)
                                        .fixedSize(horizontal: true, vertical: false)
                                        .disabled(!root.available)
                                    } else {
                                        Button {
                                            viewModel.copyPathToPasteboard(root.path)
                                        } label: {
                                            Label(L10n.text("desktop.projects.copy_path", fallback: "Copy Path"), systemImage: "doc.on.doc")
                                                .font(.system(size: 11.5))
                                                .lineLimit(1)
                                        }
                                        .cbSecondaryButton()
                                        .controlSize(.small)
                                        .fixedSize(horizontal: true, vertical: false)
                                    }
                                }
                                .padding(.vertical, 7)
                            }
                        }
                    }

                    CBCard(
                        title: L10n.text("sessions.heading", fallback: "Sessions"),
                        icon: "rectangle.stack",
                        iconTint: CBColor.purple
                    ) {
                        Button {
                            viewModel.promptAndOpenSession(for: project)
                        } label: {
                            Label(L10n.text("sessions.new", fallback: "New Session…"), systemImage: "plus")
                                .font(.system(size: 11.5))
                        }
                        .cbSecondaryButton()
                        .controlSize(.small)
                        .fixedSize(horizontal: true, vertical: false)
                    } content: {
                        if viewModel.projectSessions.isEmpty {
                            Text(L10n.text("desktop.projects.no_sessions", fallback: "No sessions recorded for this project yet."))
                                .font(.system(size: 12.5))
                                .foregroundStyle(.secondary)
                                .padding(.vertical, 6)
                        } else {
                            VStack(spacing: 0) {
                                ForEach(Array(viewModel.projectSessions.enumerated()), id: \.element.session_id) { idx, session in
                                    if idx > 0 { Divider().opacity(0.55) }
                                    HStack(spacing: 10) {
                                        VStack(alignment: .leading, spacing: 2) {
                                            Text(session.title.isEmpty ? L10n.text("sessions.untitled", fallback: "Untitled Session") : session.title)
                                                .font(.system(size: 12.5, weight: .medium))
                                            Text("\(session.caller_class == "remote_ai" ? L10n.text("records.caller.remote", fallback: "Remote MCP") : L10n.text("sessions.owner.local", fallback: "This Mac")) · \(session.session_id)")
                                                .font(.system(size: 11, design: .monospaced))
                                                .foregroundStyle(.secondary)
                                        }
                                        Spacer()
                                        CBStatusBadge(
                                            text: session.status == "open"
                                                ? L10n.text("common.active", fallback: "Active")
                                                : L10n.text("common.archived", fallback: "Archived"),
                                            tint: session.status == "open" ? CBColor.positive : CBColor.neutral,
                                            compact: true
                                        )
                                        if session.status == "open" {
                                            Button(L10n.text("sessions.archive", fallback: "Archive Session…")) {
                                                viewModel.archiveProjectSession(session)
                                            }
                                            .cbSecondaryButton()
                                            .controlSize(.small)
                                            .fixedSize(horizontal: true, vertical: false)
                                        }
                                    }
                                    .padding(.vertical, 8)
                                }
                            }
                        }
                    }
                } else {
                    VStack(spacing: 12) {
                        CBIconBadge(systemName: "folder", tint: CBColor.neutral, size: 40, symbolSize: 18)
                        Text(L10n.text("desktop.projects.select_prompt", fallback: "Select a registered project or add a local folder."))
                            .font(.system(size: 13))
                            .foregroundStyle(.secondary)
                    }
                    .frame(maxWidth: .infinity, minHeight: 280)
                }
            }
            .padding(.horizontal, 28)
            .padding(.vertical, 24)
            .frame(maxWidth: 880, alignment: .leading)
        }
        .cbScrollEdgeSoft()
    }
}

private struct AddProjectSheet: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel
    @Environment(\.dismiss) private var dismiss

    private var selectedHost: EmbeddedHubPeerHost? {
        viewModel.hubManagedHosts.first { $0.host_id == viewModel.addProjectTargetHostID }
    }

    private var isTargetLocal: Bool {
        viewModel.isHostLocal(viewModel.addProjectTargetHostID)
    }

    private var isTargetWindows: Bool {
        let os = (selectedHost?.os ?? "").lowercased()
        return os.contains("windows") || os == "win32"
    }

    var body: some View {
        VStack(alignment: .leading, spacing: CBSpacing.xl) {
            VStack(alignment: .leading, spacing: CBSpacing.xs) {
                Text(L10n.text("desktop.projects.add_sheet.title", fallback: "Register Project Folder"))
                    .font(.system(size: 17, weight: .semibold))
                Text(L10n.text("desktop.projects.add_sheet.subtitle", fallback: "Choose which Hub host owns the folder and enter or select its directory path."))
                    .font(.system(size: 12))
                    .foregroundStyle(.secondary)
            }

            if let err = viewModel.addProjectSheetError, !err.isEmpty {
                InlineStatusBanner(text: err, isError: true) {
                    viewModel.addProjectSheetError = nil
                }
            }

            VStack(alignment: .leading, spacing: CBSpacing.lg) {
                VStack(alignment: .leading, spacing: CBSpacing.xs) {
                    Text(L10n.text("desktop.projects.add_sheet.host_label", fallback: "Target Host"))
                        .font(.system(size: 12, weight: .medium))
                        .foregroundStyle(.secondary)
                    Picker(
                        L10n.text("desktop.projects.add_sheet.host_label", fallback: "Target Host"),
                        selection: $viewModel.addProjectTargetHostID
                    ) {
                        ForEach(viewModel.hubManagedHosts, id: \.host_id) { host in
                            let label = host.name.isEmpty ? (host.reported_name ?? host.host_id) : host.name
                            let suffix = host.is_local
                                ? " · " + L10n.text("hub.host.local_badge", fallback: "This Mac")
                                : (host.online ? "" : " · " + L10n.text("hub.host.offline_tag", fallback: "Offline"))
                            Text(label + suffix).tag(host.host_id)
                        }
                    }
                    .labelsHidden()
                    .pickerStyle(.menu)
                }

                VStack(alignment: .leading, spacing: CBSpacing.xs) {
                    Text(L10n.text("desktop.projects.add_sheet.path_label", fallback: "Folder Path"))
                        .font(.system(size: 12, weight: .medium))
                        .foregroundStyle(.secondary)
                    HStack(spacing: CBSpacing.sm) {
                        TextField(
                            isTargetWindows ? "C:\\Users\\you\\Projects\\my-app" : "/data/projects/my-app",
                            text: $viewModel.addProjectPath
                        )
                        .textFieldStyle(.roundedBorder)
                        .font(.system(size: 12.5, design: .monospaced))
                        if isTargetLocal {
                            Button(L10n.text("desktop.projects.add_sheet.choose_folder", fallback: "Choose…")) {
                                viewModel.pickLocalFolderForAddProjectSheet()
                            }
                            .cbSecondaryButton()
                            .controlSize(.small)
                        } else {
                            Button(L10n.text("desktop.projects.add_sheet.browse_remote", fallback: "Browse…")) {
                                viewModel.openRemoteDirBrowser()
                            }
                            .cbSecondaryButton()
                            .controlSize(.small)
                            .disabled(selectedHost?.online == false)
                        }
                    }
                    if !isTargetLocal {
                        Text(L10n.text("desktop.projects.add_sheet.remote_hint", fallback: "Path must exist on the remote host and lie inside its authorized Native Files roots."))
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                    }
                }

                VStack(alignment: .leading, spacing: CBSpacing.xs) {
                    Text(L10n.text("projects.add.prompt", fallback: "Project name"))
                        .font(.system(size: 12, weight: .medium))
                        .foregroundStyle(.secondary)
                    TextField(
                        L10n.text("desktop.projects.add_sheet.name_placeholder", fallback: "Optional (defaults to folder name)"),
                        text: $viewModel.addProjectName
                    )
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12.5))
                }

                Toggle(
                    L10n.text("desktop.projects.add_sheet.writable", fallback: "Allow write operations"),
                    isOn: $viewModel.addProjectWritable
                )
                .font(.system(size: 12.5))
            }

            HStack {
                Spacer()
                Button(L10n.text("common.cancel", fallback: "Cancel")) {
                    dismiss()
                }
                .cbSecondaryButton()
                .keyboardShortcut(.cancelAction)
                .disabled(viewModel.addProjectSubmitting)

                Button {
                    viewModel.submitAddProjectSheet()
                } label: {
                    HStack(spacing: CBSpacing.xs) {
                        if viewModel.addProjectSubmitting {
                            ProgressView().controlSize(.small)
                        }
                        Text(L10n.text("desktop.projects.add_sheet.submit", fallback: "Register Project"))
                    }
                }
                .cbPrimaryButton()
                .keyboardShortcut(.defaultAction)
                .disabled(viewModel.addProjectSubmitting)
            }
        }
        .padding(24)
        .frame(width: 470)
        .sheet(isPresented: $viewModel.showRemoteDirBrowser) {
            RemoteDirectoryBrowserSheet(viewModel: viewModel)
        }
    }
}

private struct RemoteDirectoryBrowserSheet: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel
    @Environment(\.dismiss) private var dismiss

    private var selectedHost: EmbeddedHubPeerHost? {
        viewModel.hubManagedHosts.first { $0.host_id == viewModel.addProjectTargetHostID }
    }

    private var hostDisplayName: String {
        guard let host = selectedHost else { return viewModel.addProjectTargetHostID }
        return host.name.isEmpty ? (host.reported_name ?? host.host_id) : host.name
    }

    private var filteredEntries: [DirectoryBrowseEntry] {
        let q = viewModel.remoteDirBrowserSearch.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !q.isEmpty else { return viewModel.remoteDirBrowserEntries }
        return viewModel.remoteDirBrowserEntries.filter { $0.name.lowercased().contains(q) }
    }

    private var breadcrumbs: [(label: String, path: String)] {
        let raw = viewModel.remoteDirBrowserPath.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !raw.isEmpty else { return [] }
        if raw.contains("\\") {
            let parts = raw.split(separator: "\\", omittingEmptySubsequences: true).map(String.init)
            guard !parts.isEmpty else { return [] }
            var crumbs: [(String, String)] = []
            var acc = parts[0]
            if acc.hasSuffix(":") {
                crumbs.append((acc + "\\", acc + "\\"))
            } else {
                crumbs.append((acc, acc))
            }
            for part in parts.dropFirst() {
                acc = acc.hasSuffix("\\") ? (acc + part) : (acc + "\\" + part)
                crumbs.append((part, acc))
            }
            return crumbs
        }
        var crumbs: [(String, String)] = [("/", "/")]
        let parts = raw.split(separator: "/", omittingEmptySubsequences: true).map(String.init)
        var acc = ""
        for part in parts {
            acc += "/" + part
            crumbs.append((part, acc))
        }
        return crumbs
    }

    private var activeSelectionPath: String {
        let selected = (viewModel.remoteDirBrowserSelectedPath ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if !selected.isEmpty { return selected }
        return viewModel.remoteDirBrowserPath.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: CBSpacing.md) {
            HStack(alignment: .center, spacing: CBSpacing.sm) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(L10n.text("desktop.projects.dir_browser.title", fallback: "Browse Remote Folders"))
                        .font(.system(size: 16, weight: .semibold))
                    Text(L10n.text("desktop.projects.dir_browser.subtitle", fallback: "Double-click a folder to open it, or select one and confirm."))
                        .font(.system(size: 11.5))
                        .foregroundStyle(.secondary)
                }
                Spacer()
                HStack(spacing: 5) {
                    Circle()
                        .fill(selectedHost?.online == true ? Color.green : Color.orange)
                        .frame(width: 7, height: 7)
                    Text(hostDisplayName)
                        .font(.system(size: 11.5, weight: .medium))
                        .lineLimit(1)
                    if let os = selectedHost?.os, !os.isEmpty {
                        Text(os)
                            .font(.system(size: 10.5))
                            .foregroundStyle(.secondary)
                    }
                }
                .padding(.horizontal, 9)
                .padding(.vertical, 4)
                .background(Color.secondary.opacity(0.12), in: Capsule())
            }

            if !viewModel.remoteDirBrowserRoots.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(viewModel.remoteDirBrowserRoots) { root in
                            let isCurrent = viewModel.remoteDirBrowserPath == root.path
                            Button {
                                viewModel.loadRemoteDirectories(path: root.path)
                            } label: {
                                HStack(spacing: 4) {
                                    Image(systemName: root.kind == "home" ? "house" : (root.kind == "grant" ? "lock.open" : "internaldrive"))
                                        .font(.system(size: 10.5))
                                    Text(root.label)
                                        .font(.system(size: 11.5, weight: .medium))
                                }
                                .padding(.horizontal, 9)
                                .padding(.vertical, 4)
                                .background(
                                    isCurrent ? Color.accentColor.opacity(0.18) : Color.secondary.opacity(0.10),
                                    in: Capsule()
                                )
                                .foregroundStyle(isCurrent ? Color.accentColor : Color.primary)
                            }
                            .buttonStyle(.plain)
                            .help(root.path)
                        }
                    }
                }
            }

            HStack(spacing: CBSpacing.xs) {
                Button {
                    if let parent = viewModel.remoteDirBrowserParent {
                        viewModel.loadRemoteDirectories(path: parent)
                    }
                } label: {
                    Image(systemName: "arrow.up")
                        .font(.system(size: 12, weight: .medium))
                }
                .cbSecondaryButton()
                .controlSize(.small)
                .disabled(viewModel.remoteDirBrowserParent == nil || viewModel.remoteDirBrowserLoading)
                .help(L10n.text("desktop.projects.dir_browser.parent", fallback: "Parent Folder"))

                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 2) {
                        ForEach(Array(breadcrumbs.enumerated()), id: \.offset) { idx, crumb in
                            if idx > 0 {
                                Image(systemName: "chevron.right")
                                    .font(.system(size: 9, weight: .semibold))
                                    .foregroundStyle(.tertiary)
                            }
                            Button(crumb.label) {
                                viewModel.loadRemoteDirectories(path: crumb.path)
                            }
                            .buttonStyle(.plain)
                            .font(.system(size: 11.5, weight: idx == breadcrumbs.count - 1 ? .semibold : .regular, design: .monospaced))
                            .foregroundStyle(idx == breadcrumbs.count - 1 ? Color.primary : Color.secondary)
                            .padding(.horizontal, 4)
                            .padding(.vertical, 2)
                        }
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 6)
                .padding(.vertical, 4)
                .background(Color.secondary.opacity(0.08), in: RoundedRectangle(cornerRadius: 6, style: .continuous))

                Button {
                    viewModel.loadRemoteDirectories(path: viewModel.remoteDirBrowserPath.isEmpty ? nil : viewModel.remoteDirBrowserPath)
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 11.5))
                }
                .cbSecondaryButton()
                .controlSize(.small)
                .disabled(viewModel.remoteDirBrowserLoading)
                .help(L10n.text("desktop.projects.dir_browser.refresh", fallback: "Refresh"))
            }

            HStack(spacing: CBSpacing.sm) {
                TextField(
                    L10n.text("desktop.projects.dir_browser.filter", fallback: "Filter folders…"),
                    text: $viewModel.remoteDirBrowserSearch
                )
                .textFieldStyle(.roundedBorder)
                .controlSize(.small)

                Toggle(
                    L10n.text("desktop.projects.dir_browser.show_hidden", fallback: "Show hidden"),
                    isOn: $viewModel.remoteDirBrowserShowHidden
                )
                .font(.system(size: 11.5))
                .toggleStyle(.checkbox)
                .onChange(of: viewModel.remoteDirBrowserShowHidden) { _ in
                    viewModel.loadRemoteDirectories(path: viewModel.remoteDirBrowserPath.isEmpty ? nil : viewModel.remoteDirBrowserPath)
                }
            }

            if let err = viewModel.remoteDirBrowserError, !err.isEmpty {
                HStack(spacing: CBSpacing.sm) {
                    InlineStatusBanner(text: err, isError: true) {
                        viewModel.remoteDirBrowserError = nil
                    }
                    Button(L10n.text("desktop.projects.dir_browser.retry", fallback: "Retry")) {
                        viewModel.loadRemoteDirectories(path: viewModel.remoteDirBrowserPath.isEmpty ? nil : viewModel.remoteDirBrowserPath)
                    }
                    .cbSecondaryButton()
                    .controlSize(.small)
                }
            }

            Group {
                if viewModel.remoteDirBrowserLoading && viewModel.remoteDirBrowserEntries.isEmpty {
                    VStack(spacing: 8) {
                        ProgressView().controlSize(.regular)
                        Text(L10n.text("desktop.projects.dir_browser.loading", fallback: "Loading folders…"))
                            .font(.system(size: 12))
                            .foregroundStyle(.secondary)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if filteredEntries.isEmpty {
                    VStack(spacing: 6) {
                        Image(systemName: "folder")
                            .font(.system(size: 24))
                            .foregroundStyle(.tertiary)
                        Text(L10n.text("desktop.projects.dir_browser.empty", fallback: "No subfolders in this directory."))
                            .font(.system(size: 12))
                            .foregroundStyle(.secondary)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    ScrollView {
                        LazyVStack(spacing: 2) {
                            ForEach(filteredEntries) { entry in
                                let isSelected = viewModel.remoteDirBrowserSelectedPath == entry.path
                                HStack(spacing: 8) {
                                    Image(systemName: isSelected ? "folder.fill" : "folder")
                                        .font(.system(size: 13))
                                        .foregroundStyle(isSelected ? Color.accentColor : Color.secondary)
                                    Text(entry.name)
                                        .font(.system(size: 12.5))
                                        .lineLimit(1)
                                    Spacer()
                                    Image(systemName: "chevron.right")
                                        .font(.system(size: 10, weight: .semibold))
                                        .foregroundStyle(.tertiary)
                                        .opacity(isSelected ? 0.9 : 0.35)
                                }
                                .padding(.horizontal, 10)
                                .padding(.vertical, 6)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .background(
                                    isSelected ? Color.accentColor.opacity(0.16) : Color.clear,
                                    in: RoundedRectangle(cornerRadius: 6, style: .continuous)
                                )
                                .contentShape(Rectangle())
                                .onTapGesture(count: 2) {
                                    viewModel.loadRemoteDirectories(path: entry.path)
                                }
                                .onTapGesture(count: 1) {
                                    viewModel.remoteDirBrowserSelectedPath = entry.path
                                }
                            }
                        }
                        .padding(6)
                    }
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Color.secondary.opacity(0.05), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 8, style: .continuous)
                    .stroke(Color.secondary.opacity(0.18), lineWidth: 1)
            )

            if viewModel.remoteDirBrowserTruncated {
                Text(L10n.text("desktop.projects.dir_browser.truncated", fallback: "Showing first 300 folders. Use a deeper root or filter to narrow results."))
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
            }

            HStack(spacing: CBSpacing.sm) {
                Text(activeSelectionPath.isEmpty ? "—" : activeSelectionPath)
                    .font(.system(size: 11.5, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .truncationMode(.head)
                    .frame(maxWidth: .infinity, alignment: .leading)

                Button(L10n.text("common.cancel", fallback: "Cancel")) {
                    dismiss()
                }
                .cbSecondaryButton()
                .keyboardShortcut(.cancelAction)

                Button(L10n.text("desktop.projects.dir_browser.use_folder", fallback: "Use This Folder")) {
                    viewModel.selectRemoteDirectory(activeSelectionPath)
                }
                .cbPrimaryButton()
                .keyboardShortcut(.defaultAction)
                .disabled(activeSelectionPath.isEmpty)
            }
        }
        .padding(20)
        .frame(width: 560, height: 480)
    }
}

private struct ProjectSidebarRow: View {
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast
    let project: ProjectRecord
    let isAvailable: Bool
    let isSelected: Bool
    let isLocal: Bool
    let hostBadgeText: String?
    let onSelect: () -> Void
    let onRename: () -> Void
    let onReveal: () -> Void
    let onCopyPath: () -> Void
    let onRemove: () -> Void
    @State private var isHovered = false

    var body: some View {
        HStack(spacing: CBSpacing.sm) {
            Button(action: onSelect) {
                HStack(spacing: CBSpacing.md + 2) {
                    CBIconBadge(
                        systemName: isAvailable ? "folder.fill" : "folder.badge.questionmark",
                        tint: isAvailable ? CBColor.info : CBColor.neutral,
                        size: 26,
                        symbolSize: 12,
                        style: isSelected ? .solid : .tinted
                    )
                    .opacity(isAvailable ? 1.0 : 0.72)

                    VStack(alignment: .leading, spacing: CBSpacing.xxs) {
                        HStack(spacing: CBSpacing.xs) {
                            Text(project.name)
                                .font(.system(size: 12.5, weight: isSelected ? .semibold : .medium))
                                .foregroundStyle(isAvailable ? .primary : .secondary)
                                .lineLimit(1)
                            if let hostBadgeText, !hostBadgeText.isEmpty {
                                Text(hostBadgeText)
                                    .font(.system(size: 9.5, weight: .semibold))
                                    .foregroundStyle(isLocal ? Color.secondary : CBColor.info)
                                    .padding(.horizontal, 5)
                                    .padding(.vertical, 1)
                                    .background(
                                        Capsule().fill(isLocal ? Color.primary.opacity(0.06) : CBColor.info.opacity(0.14))
                                    )
                                    .lineLimit(1)
                            }
                        }

                        if isAvailable {
                            if let root = project.roots.first?.path {
                                Text(abbreviateHomePath(root))
                                    .font(.system(size: 11, design: .monospaced))
                                    .foregroundStyle(.secondary)
                                    .lineLimit(1)
                                    .truncationMode(.middle)
                            }
                        } else {
                            if let root = project.roots.first?.path {
                                Text(abbreviateHomePath(root))
                                    .font(.system(size: 10.5, design: .monospaced))
                                    .foregroundStyle(.tertiary)
                                    .strikethrough(true, color: .secondary.opacity(0.45))
                                    .lineLimit(1)
                                    .truncationMode(.middle)
                            }
                            Text(L10n.text("desktop.projects.unavailable_delete_hint", fallback: "Folder missing · Recommend removing"))
                                .font(.system(size: 10.5, weight: .medium))
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                        }
                    }
                    Spacer(minLength: CBSpacing.xxs)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if !isAvailable || isHovered {
                Button(role: .destructive, action: onRemove) {
                    Image(systemName: "trash")
                        .font(.system(size: 11))
                        .foregroundStyle(!isAvailable ? CBColor.danger.opacity(isHovered ? 0.95 : 0.72) : .secondary)
                        .frame(width: 24, height: 24)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(L10n.text("projects.archive", fallback: "Remove Registration…"))
                .help(L10n.text("projects.archive", fallback: "Remove Registration…"))
            }
        }
        .padding(.horizontal, CBSpacing.md + 2)
        .padding(.vertical, CBSpacing.sm + 1)
        .background(
            RoundedRectangle(cornerRadius: 11, style: .continuous)
                .fill(
                    isSelected
                        ? Color.accentColor.opacity(colorScheme == .dark ? 0.22 : 0.14)
                        : (isHovered
                            ? CBColor.hoverFill
                            : (isAvailable ? Color.clear : Color.primary.opacity(0.025)))
                )
        )
        .overlay(
            RoundedRectangle(cornerRadius: 11, style: .continuous)
                .strokeBorder(
                    isSelected ? Color.accentColor.opacity(contrast == .increased ? 0.78 : 0.36) : Color.clear,
                    lineWidth: 0.75
                )
        )
        .opacity(isAvailable ? 1.0 : (isSelected || isHovered ? 0.95 : 0.78))
        .cbHover($isHovered)
        .contextMenu {
            Button(action: onRename) {
                Label(L10n.text("projects.rename", fallback: "Rename…"), systemImage: "pencil")
            }
            if isLocal {
                if isAvailable {
                    Button(action: onReveal) {
                        Label(L10n.text("desktop.projects.reveal", fallback: "Reveal"), systemImage: "arrow.up.forward.square")
                    }
                }
            } else {
                Button(action: onCopyPath) {
                    Label(L10n.text("desktop.projects.copy_path", fallback: "Copy Path"), systemImage: "doc.on.doc")
                }
            }
            Button {
                let pb = NSPasteboard.general
                pb.clearContents()
                pb.setString(project.project_id, forType: .string)
            } label: {
                Label(L10n.text("desktop.projects.copy_id", fallback: "Copy Project ID"), systemImage: "doc.on.doc")
            }
            Divider()
            Button(role: .destructive, action: onRemove) {
                Label(L10n.text("projects.archive", fallback: "Remove Registration…"), systemImage: "trash")
            }
        }
    }
}

// MARK: - Permissions Workspace Pane (Fast Native Card Layout)

struct DesktopPermissionsPane: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: CBSpacing.xxl) {
                CBPaneHeader(
                    title: L10n.text("desktop.nav.permissions", fallback: "Permissions"),
                    subtitle: L10n.text(
                        "desktop.permissions.subtitle",
                        fallback: "Explicit, revocable authorization per AI endpoint. macOS privacy permissions stay strictly isolated inside CodeBridge.app."
                    )
                )

                if let banner = viewModel.permissionsBanner {
                    InlineStatusBanner(text: banner, isError: viewModel.permissionsBannerIsError) {
                        viewModel.permissionsBanner = nil
                    }
                }

                // 1. Unified Scope Selector & Shared Remote AI Posture Card
                unifiedScopeAndRemoteCard

                // 2. macOS Privacy (TCC) Responsive Strip
                tccPrivacyStrip

                // 3. Files & Shell Responsive 2-Column Capability Grid
                CBAdaptiveColumns(minColumnWidth: 340, spacing: CBSpacing.xl, maxColumns: 2) {
                    filesCapabilityCard
                    shellCapabilityCard
                }

                // 4. Desktop Access & Active Control Sessions
                desktopCapabilityCard

                // 5. Browser Grants & Pending Approvals Bar
                approvalsAndBrowserCard
            }
            .modifier(CBAdaptiveCanvasModifier(maxWidth: 1360, horizontalPadding: CBSpacing.page, verticalPadding: CBSpacing.xxl + 2))
        }
        .cbScrollEdgeSoft()
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
    }

    private var unifiedScopeAndRemoteCard: some View {
        let hasFiles = viewModel.sharedRemoteFilesGrant != nil
        let hasShell = viewModel.sharedRemoteShellGrant != nil
        let hasDesktop = viewModel.sharedRemoteComputerGrant != nil
        let allReady = hasFiles && hasShell && hasDesktop
        let isSharedSelected = viewModel.selectedPrincipal?.principal_id == DesktopWorkspaceViewModel.sharedAllRemotePrincipalID

        return CBCard(
            title: L10n.text("desktop.perm.principal_section", fallback: "Authorized Endpoint"),
            subtitle: L10n.text(
                "desktop.perm.principal_footer",
                fallback: "Files, Shell, and Desktop authorizations are isolated per endpoint (Tunnel, Universal Hub, Embedded HTTP, or Local MCP)."
            ),
            icon: allReady ? "checkmark.shield.fill" : "person.badge.key",
            iconTint: allReady ? CBColor.positive : CBColor.purple,
            padding: CBSpacing.xl
        ) {
            CBStatusBadge(
                text: isSharedSelected
                    ? L10n.text("desktop.perm.scope_shared_badge", fallback: "Shared Remote Policy")
                    : (allReady
                        ? L10n.text("desktop.perm.remote_all.ready", fallback: "All Remote Ready")
                        : L10n.text("desktop.perm.scope_override_badge", fallback: "Endpoint Override")),
                tint: allReady ? CBColor.positive : (isSharedSelected ? CBColor.info : CBColor.purple),
                compact: true
            )
        } content: {
            VStack(alignment: .leading, spacing: CBSpacing.lg) {
                if !viewModel.principals.isEmpty {
                    CBAdaptiveSplitRow(minLeadingWidth: 220, spacing: CBSpacing.lg, verticalSpacing: CBSpacing.md, verticalAlignment: .center) {
                        CBGlassPicker(
                            selection: Binding(
                                get: { viewModel.selectedPrincipal?.principal_id ?? "" },
                                set: { viewModel.selectPrincipal($0) }
                            ),
                            options: viewModel.principals.map { principal in
                                CBGlassPickerOption(
                                    id: principal.principal_id,
                                    title: principalPickerLabel(principal)
                                )
                            },
                            icon: "person.badge.key",
                            placeholder: L10n.text("desktop.perm.principal", fallback: "Endpoint"),
                            fillWidth: true
                        )
                        .frame(maxWidth: 380, alignment: .leading)

                        if let selected = viewModel.selectedPrincipal {
                            CBCopyableChip(
                                L10n.text("desktop.perm.principal_id", fallback: "ID"),
                                value: selected.principal_id
                            )
                        }
                    }
                }

                Divider().opacity(0.55)

                CBAdaptiveSplitRow(minLeadingWidth: 240, spacing: CBSpacing.lg, verticalSpacing: CBSpacing.md, verticalAlignment: .center) {
                    CBWrapLayout(spacing: CBSpacing.md, lineSpacing: CBSpacing.sm) {
                        sharedCapabilityPill(
                            icon: "folder",
                            label: L10n.text("files.title", fallback: "Files Access"),
                            active: hasFiles
                        )
                        sharedCapabilityPill(
                            icon: "terminal",
                            label: L10n.text("shell.title", fallback: "Shell Access"),
                            active: hasShell
                        )
                        sharedCapabilityPill(
                            icon: "display",
                            label: L10n.text("desktop.window.title", fallback: "Desktop Access"),
                            active: hasDesktop
                        )
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)

                    CBGlassContainer(spacing: CBSpacing.md) {
                        HStack(spacing: CBSpacing.md) {
                            if !isSharedSelected {
                                Button(L10n.text("desktop.perm.remote_all.manage", fallback: "Manage Shared")) {
                                    viewModel.selectSharedAllRemotePrincipal()
                                }
                                .cbSecondaryButton()
                                .controlSize(.small)
                            }
                            if !allReady {
                                Button {
                                    viewModel.confirmAndGrantAllRemoteFullAccess()
                                } label: {
                                    Label(
                                        L10n.text("desktop.perm.remote_all.grant_all", fallback: "Authorize All Remote (Files + Shell + Desktop)"),
                                        systemImage: "bolt.shield.fill"
                                    )
                                }
                                .cbPrimaryButton()
                                .controlSize(.small)
                                .disabled(viewModel.permissionsLoading)
                            }
                        }
                    }
                }
            }
        }
    }

    private func sharedCapabilityPill(icon: String, label: String, active: Bool) -> some View {
        HStack(spacing: 5) {
            Image(systemName: active ? "checkmark.circle.fill" : icon)
                .font(.system(size: 11.5))
                .foregroundStyle(active ? CBColor.positive : .secondary)
            Text(label)
                .font(.system(size: 11.5, weight: .medium))
                .foregroundStyle(active ? .primary : .secondary)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 4.5)
        .background(
            Capsule()
                .fill(active ? CBColor.positive.opacity(0.14) : CBColor.surfaceRecessed)
        )
        .overlay(
            Capsule()
                .strokeBorder(active ? CBColor.positive.opacity(0.32) : CBColor.hairline, lineWidth: 0.7)
        )
    }

    private var tccPrivacyStrip: some View {
        VStack(alignment: .leading, spacing: CBSpacing.md + 2) {
            CBAdaptiveSplitRow(minLeadingWidth: 200, spacing: CBSpacing.md, verticalSpacing: CBSpacing.xs, verticalAlignment: .center) {
                Text(L10n.text("desktop.permissions.tcc_section", fallback: "macOS Privacy & Security (TCC)"))
                    .font(.system(size: 12.5, weight: .semibold))
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Text(L10n.text("desktop.permissions.tcc_hint", fallback: "Belongs to CodeBridge.app only — never codebridged"))
                    .font(.system(size: 11.5))
                    .foregroundStyle(.tertiary)
            }

            CBAdaptiveColumns(minColumnWidth: 200, spacing: CBSpacing.lg, maxColumns: 3) {
                tccTile(
                    icon: "rectangle.dashed.badge.record",
                    title: L10n.text("desktop.tcc.screen", fallback: "Screen Recording"),
                    granted: viewModel.privacy.screenRecording,
                    anchor: "Privacy_ScreenCapture"
                )
                tccTile(
                    icon: "figure.stand",
                    title: L10n.text("desktop.tcc.accessibility", fallback: "Accessibility"),
                    granted: viewModel.privacy.accessibility,
                    anchor: "Privacy_Accessibility"
                )
                tccTile(
                    icon: "keyboard",
                    title: L10n.text("desktop.tcc.input", fallback: "Input Monitoring"),
                    granted: viewModel.privacy.inputMonitoring,
                    anchor: "Privacy_ListenEvent"
                )
            }
        }
    }

    private func tccTile(icon: String, title: String, granted: Bool, anchor: String) -> some View {
        let tint = granted ? CBColor.positive : CBColor.warning
        return CBInteractiveTile(accentTint: tint, isActive: granted) {
            viewModel.openSystemPrivacyPane(anchor)
        } content: {
            VStack(alignment: .leading, spacing: 10) {
                HStack {
                    CBIconBadge(systemName: icon, tint: tint, size: 26, symbolSize: 12)
                    Spacer()
                    CBStatusBadge(
                        text: granted
                            ? L10n.text("common.granted", fallback: "Granted")
                            : L10n.text("common.not_granted", fallback: "Not granted"),
                        tint: granted ? CBColor.positive : CBColor.neutral,
                        compact: true
                    )
                }
                Text(title)
                    .font(.system(size: 12.5, weight: .semibold))
                    .foregroundStyle(.primary)
                HStack(spacing: 4) {
                    Text(L10n.text("desktop.tcc.open_settings", fallback: "System Settings"))
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                    Spacer()
                    Image(systemName: "arrow.up.right")
                        .font(.system(size: 9.5, weight: .semibold))
                        .foregroundStyle(.tertiary)
                }
            }
        }
    }

    private var filesCapabilityCard: some View {
        CBCard(
            title: L10n.text("files.title", fallback: "Files Access"),
            subtitle: L10n.text(
                "desktop.perm.files_footer",
                fallback: "Native file reads, searches, and edits are bound to your authenticated endpoint."
            ),
            icon: "folder.badge.gearshape",
            iconTint: CBColor.info,
            fillHeight: true
        ) {
            if let live = viewModel.effectiveFilesGrant {
                CBStatusBadge(
                    text: viewModel.isFilesCoveredBySharedRemote
                        ? L10n.text("desktop.perm.covered_by_remote_all", fallback: "Covered by All Remote")
                        : (live.broad
                            ? L10n.text("desktop.perm.broad", fallback: "Broad Access")
                            : L10n.text("desktop.perm.enabled", fallback: "Enabled")),
                    tint: CBColor.positive,
                    compact: true
                )
            } else {
                CBStatusBadge(
                    text: L10n.text("desktop.perm.off", fallback: "Off"),
                    tint: CBColor.neutral,
                    compact: true
                )
            }
        } content: {
            VStack(alignment: .leading, spacing: 12) {
                if let live = viewModel.effectiveFilesGrant {
                    if viewModel.isFilesCoveredBySharedRemote {
                        sharedCoverageBanner
                    }
                    VStack(alignment: .leading, spacing: 8) {
                        HStack(spacing: 6) {
                            Text(L10n.text("desktop.perm.actions", fallback: "Allowed Actions"))
                                .font(.system(size: 11.5))
                                .foregroundStyle(.secondary)
                            Spacer()
                            HStack(spacing: 4) {
                                ForEach(live.actions, id: \.self) { act in
                                    Text(act)
                                        .font(.system(size: 10.5, weight: .medium, design: .monospaced))
                                        .padding(.horizontal, 6)
                                        .padding(.vertical, 2)
                                        .background(RoundedRectangle(cornerRadius: 4).fill(CBColor.info.opacity(0.12)))
                                        .foregroundStyle(CBColor.info)
                                }
                            }
                        }

                        Divider().opacity(0.55)

                        VStack(alignment: .leading, spacing: 4) {
                            Text(L10n.text("desktop.perm.scope", fallback: "Scope"))
                                .font(.system(size: 11.5))
                                .foregroundStyle(.secondary)
                            if live.broad {
                                Text(L10n.text("files.scope.all", fallback: "All filesystem paths reachable by the daemon's macOS user"))
                                    .font(.system(size: 11.5))
                                    .foregroundStyle(CBColor.warning)
                            } else {
                                ForEach(live.roots.prefix(5), id: \.self) { root in
                                    Text(abbreviateHomePath(root))
                                        .font(.system(size: 11, design: .monospaced))
                                        .foregroundStyle(.primary)
                                        .lineLimit(1)
                                        .truncationMode(.middle)
                                }
                                if live.roots.count > 5 {
                                    Text("+\(live.roots.count - 5) more")
                                        .font(.system(size: 10.5))
                                        .foregroundStyle(.secondary)
                                }
                            }
                        }
                    }
                    .padding(10)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(CBColor.surfaceRecessed))
                }

                Spacer(minLength: 0)

                HStack {
                    Spacer()
                    if viewModel.liveFilesGrant != nil {
                        Button(L10n.text("files.revoke", fallback: "Revoke Files Access"), role: .destructive) {
                            viewModel.confirmAndRevokeFilesAccess()
                        }
                        .cbDestructiveButton()
                        .disabled(viewModel.permissionsLoading)
                    } else {
                        Button(L10n.text("desktop.perm.grant_files", fallback: "Grant Folder Access…")) {
                            viewModel.promptAndGrantFilesAccess()
                        }
                        .cbPrimaryButton()
                        .disabled(viewModel.permissionsLoading)
                    }
                }
            }
        }
    }

    private var shellCapabilityCard: some View {
        CBCard(
            title: L10n.text("shell.title", fallback: "Shell Access"),
            subtitle: L10n.text(
                "desktop.perm.shell_footer",
                fallback: "Runs non-interactive commands as your macOS user. Revocation stops active commands immediately."
            ),
            icon: "terminal",
            iconTint: CBColor.warning,
            fillHeight: true
        ) {
            CBStatusBadge(
                text: viewModel.isShellCoveredBySharedRemote
                    ? L10n.text("desktop.perm.covered_by_remote_all", fallback: "Covered by All Remote")
                    : (viewModel.effectiveShellGrant != nil
                        ? L10n.text("desktop.perm.enabled", fallback: "Enabled")
                        : L10n.text("desktop.perm.off", fallback: "Off")),
                tint: viewModel.effectiveShellGrant != nil ? CBColor.positive : CBColor.neutral,
                compact: true
            )
        } content: {
            VStack(alignment: .leading, spacing: 12) {
                if let live = viewModel.effectiveShellGrant {
                    if viewModel.isShellCoveredBySharedRemote {
                        sharedCoverageBanner
                    }
                    HStack {
                        Text(L10n.text("desktop.perm.grant_id", fallback: "Grant ID"))
                            .font(.system(size: 11.5))
                            .foregroundStyle(.secondary)
                        Spacer()
                        CBCopyableChip(value: live.grant_id)
                    }
                    .padding(10)
                    .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(CBColor.surfaceRecessed))
                }

                Spacer(minLength: 0)

                HStack {
                    Spacer()
                    if viewModel.liveShellGrant != nil {
                        Button(L10n.text("shell.revoke.active", fallback: "Revoke and Stop Active Commands"), role: .destructive) {
                            viewModel.confirmAndRevokeShellAccess()
                        }
                        .cbDestructiveButton()
                        .disabled(viewModel.permissionsLoading)
                    } else {
                        Button(L10n.text("shell.enable", fallback: "Allow Full User Shell")) {
                            viewModel.confirmAndGrantShellAccess()
                        }
                        .cbPrimaryButton()
                        .disabled(viewModel.permissionsLoading)
                    }
                }
            }
        }
    }

    private var desktopCapabilityCard: some View {
        CBCard(
            title: L10n.text("desktop.window.title", fallback: "Desktop Access"),
            subtitle: L10n.text(
                "desktop.perm.desktop_footer",
                fallback: "macOS Privacy permissions belong strictly to CodeBridge.app (never codebridged). Physical keyboard or mouse input immediately preempts agent control."
            ),
            icon: "display",
            iconTint: CBColor.teal
        ) {
            if let grant = viewModel.effectiveComputerGrant {
                CBStatusBadge(
                    text: viewModel.isComputerCoveredBySharedRemote
                        ? L10n.text("desktop.perm.covered_by_remote_all", fallback: "Covered by All Remote")
                        : (grant.can_input
                            ? L10n.text("desktop.perm.control", fallback: "Viewing & Control")
                            : L10n.text("desktop.perm.observe", fallback: "Screen Viewing")),
                    tint: CBColor.positive,
                    compact: true
                )
            } else {
                CBStatusBadge(
                    text: L10n.text("desktop.perm.off", fallback: "Off"),
                    tint: CBColor.neutral,
                    compact: true
                )
            }
        } content: {
            VStack(alignment: .leading, spacing: 12) {
                if let grant = viewModel.effectiveComputerGrant {
                    if viewModel.isComputerCoveredBySharedRemote {
                        sharedCoverageBanner
                    }
                    HStack(spacing: 12) {
                        Text(L10n.text("desktop.perm.grant_id", fallback: "Grant ID"))
                            .font(.system(size: 11.5))
                            .foregroundStyle(.secondary)
                        CBCopyableChip(value: grant.grant_id)
                        Spacer()
                        if !grant.app_selectors.isEmpty && grant.app_selectors != ["*"] {
                            Text(grant.app_selectors.joined(separator: ", "))
                                .font(.system(size: 11, design: .monospaced))
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                                .truncationMode(.tail)
                        }
                    }
                    .padding(10)
                    .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(CBColor.surfaceRecessed))
                }

                if !viewModel.computerSessionSnapshots.isEmpty {
                    VStack(spacing: 6) {
                        ForEach(viewModel.computerSessionSnapshots, id: \.id) { entry in
                            HStack(spacing: 10) {
                                Circle()
                                    .fill(entry.snapshot.human_hold ? CBColor.warning : CBColor.positive)
                                    .frame(width: 7, height: 7)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(entry.id)
                                        .font(.system(size: 11.5, design: .monospaced))
                                    Text(entry.snapshot.human_hold
                                        ? L10n.text("desktop.control.human", fallback: "You have control")
                                        : (entry.snapshot.controller == .agent
                                            ? L10n.text("desktop.control.agent", fallback: "Agent has control")
                                            : L10n.text("desktop.control.none", fallback: "No input controller")))
                                        .font(.system(size: 11))
                                        .foregroundStyle(.secondary)
                                }
                                Spacer()
                                if entry.snapshot.human_hold {
                                    Button(L10n.text("desktop.resume", fallback: "Resume Agent After Fresh View")) {
                                        viewModel.resumeComputerSession(entry.id)
                                    }
                                    .cbSecondaryButton()
                                    .controlSize(.small)
                                }
                            }
                            .padding(.horizontal, 11)
                            .padding(.vertical, 8)
                            .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(CBColor.surfaceRecessed))
                        }
                    }
                }

                CBGlassContainer(spacing: 8) {
                    HStack(spacing: 8) {
                        if !viewModel.computerSessionSnapshots.isEmpty {
                            Button(L10n.text("desktop.stop", fallback: "Stop Agent Control"), role: .destructive) {
                                viewModel.emergencyStopComputer()
                            }
                            .cbDestructiveButton()
                        }
                        Spacer()
                        if viewModel.liveComputerGrant != nil {
                            Button(L10n.text("desktop.revoke", fallback: "Revoke Desktop Access"), role: .destructive) {
                                viewModel.revokeComputerAccess()
                            }
                            .cbDestructiveButton()
                            .disabled(viewModel.permissionsLoading)
                        } else {
                            Button(L10n.text("desktop.allow.observe", fallback: "Allow Screen Viewing")) {
                                viewModel.confirmAndGrantComputerAccess(input: false)
                            }
                            .cbSecondaryButton()
                            .disabled(viewModel.permissionsLoading)

                            Button(L10n.text("desktop.allow.control", fallback: "Allow Viewing & Control")) {
                                viewModel.confirmAndGrantComputerAccess(input: true)
                            }
                            .cbPrimaryButton()
                            .disabled(viewModel.permissionsLoading)
                        }
                    }
                }
            }
        }
    }

    private var approvalsAndBrowserCard: some View {
        CBCard(
            title: L10n.text("desktop.perm.approvals_section", fallback: "Browser & Approvals"),
            icon: "globe",
            iconTint: CBColor.info,
            padding: 15
        ) {
            CBStatusBadge(
                text: L10n.text("desktop.overview.pending_approvals", fallback: "Pending Approvals") + ": \(viewModel.overview.approvalsPending)",
                tint: viewModel.overview.approvalsPending > 0 ? CBColor.warning : CBColor.neutral,
                showDot: viewModel.overview.approvalsPending > 0,
                compact: true
            )
        } content: {
            HStack(spacing: 10) {
                Button {
                    viewModel.onOpenBrowseGrants?()
                } label: {
                    Label(L10n.text("records.action.browse_grants", fallback: "Manage Browser Grants…"), systemImage: "safari")
                }
                .cbSecondaryButton()

                Button {
                    viewModel.onOpenCompletionInbox?()
                } label: {
                    Label(L10n.text("desktop.perm.completed_inbox", fallback: "Completed Tasks Inbox…"), systemImage: "tray.full")
                }
                .cbSecondaryButton()

                Spacer()
            }
        }
    }

    private var sharedCoverageBanner: some View {
        HStack(spacing: 8) {
            Image(systemName: "checkmark.shield.fill")
                .font(.system(size: 11.5))
                .foregroundStyle(CBColor.positive)
            Text(L10n.text(
                "desktop.perm.covered_banner",
                fallback: "Inherited from shared \"All Remote AI Endpoints (remote:all)\" grant."
            ))
            .font(.system(size: 11))
            .foregroundStyle(.secondary)
            Spacer(minLength: 4)
            Button(L10n.text("desktop.perm.remote_all.manage", fallback: "Manage Shared")) {
                viewModel.selectSharedAllRemotePrincipal()
            }
            .buttonStyle(.plain)
            .font(.system(size: 11, weight: .semibold))
            .foregroundStyle(Color.accentColor)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(CBColor.positive.opacity(0.09)))
    }

    private func principalPickerLabel(_ principal: PrincipalInfo) -> String {
        let kindTag: String
        switch principal.kind {
        case "remote_all":
            kindTag = L10n.text("desktop.principal.kind.remote_all", fallback: "All Remote (Shared)")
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
}

// MARK: - Connections & Channels Pane (Segmented Control-Center Layout)

struct DesktopConnectionsPane: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel
    @State private var showAddAccountForm = false
    @State private var showAdvancedServerOptions = false
    @State private var showOAuthCredentialsForm = false

    private var channelTabs: [CBTabItem<ConnectionsChannelTab>] {
        let embeddedRunning = viewModel.embeddedHubStatus?.running == true
        let allApps = viewModel.unifiedConnectedApps
        let liveApps = allApps.filter { $0.state == .live }.count
        let hubConnected = viewModel.hubLinkStatus?.connected == true
        let hubConfigured = viewModel.hubLinkStatus?.configured == true
        let tunnelRunning = (viewModel.tunnelStatus?.state ?? viewModel.overview.tunnelState) == "running"

        return [
            CBTabItem(
                id: .embeddedHTTP,
                title: L10n.text("desktop.connections.tab.http", fallback: "HTTP MCP"),
                icon: "server.rack",
                statusColor: embeddedRunning ? CBColor.positive : nil
            ),
            CBTabItem(
                id: .connectedApps,
                title: L10n.text("desktop.connections.tab.connected_apps", fallback: "Connected Apps"),
                icon: "app.connected.to.app.below.fill",
                statusColor: liveApps > 0 ? CBColor.positive : (!allApps.isEmpty ? CBColor.info : nil),
                badgeCount: allApps.count
            ),
            CBTabItem(
                id: .remoteHub,
                title: L10n.text("desktop.connections.tab.hub", fallback: "Remote Hub"),
                icon: "point.3.connected.trianglepath.dotted",
                statusColor: hubConnected ? CBColor.positive : (hubConfigured ? CBColor.warning : nil)
            ),
            CBTabItem(
                id: .openaiTunnel,
                title: L10n.text("desktop.connections.tab.tunnel", fallback: "OpenAI Tunnel"),
                icon: "bolt.shield",
                statusColor: tunnelRunning ? CBColor.positive : nil
            ),
            CBTabItem(
                id: .localService,
                title: L10n.text("desktop.connections.tab.local", fallback: "Stdio & Service"),
                icon: "terminal",
                statusColor: viewModel.overview.connected ? CBColor.positive : CBColor.warning
            ),
            CBTabItem(
                id: .pluginsSkills,
                title: L10n.text("desktop.connections.tab.plugins_skills", fallback: "Plugins & Skills"),
                icon: "shippingbox"
            ),
        ]
    }

    private var shouldPollEmbeddedClients: Bool {
        (viewModel.selectedConnectionsTab == .embeddedHTTP || viewModel.selectedConnectionsTab == .connectedApps)
            && (viewModel.embeddedHubStatus?.running == true || viewModel.cfTunnelStatus?.enabled == true)
    }

    var body: some View {
        VStack(spacing: 0) {
            // Sticky Header + Segmented Channel Switcher (full-width band with centered readable column)
            CBAdaptiveCanvas(maxWidth: 1360, horizontalPadding: 28, verticalPadding: 0) {
                VStack(alignment: .leading, spacing: 14) {
                    CBPaneHeader(
                        title: L10n.text("desktop.nav.connections", fallback: "Connections"),
                        subtitle: L10n.text(
                            "desktop.connections.subtitle",
                            fallback: "Configure how Muse, Gemini, ChatGPT, Claude, Cursor, or peer machines connect to this Mac."
                        )
                    ) {
                        let activeChannels = [
                            viewModel.embeddedHubStatus?.running == true,
                            viewModel.hubLinkStatus?.connected == true,
                            (viewModel.tunnelStatus?.state ?? viewModel.overview.tunnelState) == "running",
                        ].filter { $0 }.count
                        CBStatusBadge(
                            text: activeChannels > 0
                                ? L10n.format("desktop.overview.active_channels", fallback: "%d active channel(s)", activeChannels)
                                : L10n.text("desktop.status.local_ready", fallback: "Local MCP Ready"),
                            tint: activeChannels > 0 ? CBColor.positive : CBColor.neutral
                        )
                    }

                    CBSegmentedTabBar(items: channelTabs, selection: $viewModel.selectedConnectionsTab)
                }
                .padding(.top, 20)
                .padding(.bottom, 14)
            }

            Divider().opacity(0.6)

            // Active Channel Detail Scroll Canvas — ScrollView spans full width so scrollbar hugs right edge
            ScrollView {
                CBAdaptiveCanvas(maxWidth: 1360, horizontalPadding: 28, verticalPadding: 20) {
                    VStack(alignment: .leading, spacing: 18) {
                        switch viewModel.selectedConnectionsTab {
                        case .embeddedHTTP:
                            embeddedHTTPTabContent
                        case .connectedApps:
                            connectedAppsTabContent
                        case .remoteHub:
                            remoteHubTabContent
                        case .openaiTunnel:
                            openaiTunnelTabContent
                        case .localService:
                            localServiceTabContent
                        case .pluginsSkills:
                            pluginsSkillsTabContent
                        }
                    }
                }
            }
            .cbScrollEdgeSoft()
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .task(id: shouldPollEmbeddedClients) {
            guard shouldPollEmbeddedClients else { return }
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 5_000_000_000)
                if Task.isCancelled { break }
                await MainActor.run {
                    viewModel.refreshEmbeddedHub(silent: true)
                    viewModel.refreshCloudflareTunnel(silent: true)
                }
            }
        }
    }

    // MARK: Tab 1 — Built-in HTTP MCP Server

    @ViewBuilder
    private var embeddedHTTPTabContent: some View {
        if let err = viewModel.embeddedHubError {
            InlineStatusBanner(text: err, isError: true) {
                viewModel.embeddedHubError = nil
            }
        }
        if let fb = viewModel.embeddedFeedback {
            InlineStatusBanner(text: fb, isError: viewModel.embeddedFeedbackIsError) {
                viewModel.embeddedFeedback = nil
            }
        }

        // Card 1: Status, Endpoints & Live Connected Apps
        let running = viewModel.embeddedHubStatus?.running ?? false
        CBCard(
            title: L10n.text("desktop.hub.embedded.heading", fallback: "Embedded HTTP MCP Server"),
            subtitle: L10n.text(
                "desktop.hub.embedded.footer",
                fallback: "Authenticated Streamable HTTP (/mcp) & Legacy SSE (/sse) server inside codebridged for Muse, Gemini, Claude, Cursor, and Antigravity."
            ),
            icon: "server.rack",
            iconTint: CBColor.info
        ) {
            HStack(spacing: 8) {
                CBStatusBadge(
                    text: running
                        ? L10n.text("desktop.hub.embedded.running", fallback: "Running")
                        : L10n.text("desktop.hub.embedded.stopped", fallback: "Stopped"),
                    tint: running ? CBColor.positive : CBColor.neutral
                )
                Button {
                    viewModel.refreshEmbeddedHub(silent: false)
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 11.5))
                }
                .cbIconGlassButton()
                .controlSize(.small)
                .disabled(viewModel.embeddedHubLoading || viewModel.embeddedHubApplying)
                .accessibilityLabel(L10n.text("common.refresh", fallback: "Refresh"))
                .help(L10n.text("common.refresh", fallback: "Refresh"))
            }
        } content: {
            if let status = viewModel.embeddedHubStatus, status.running {
                VStack(alignment: .leading, spacing: 14) {
                    // Endpoint chips (wrap smoothly on narrower windows)
                    HStack(alignment: .top, spacing: 8) {
                        CBWrapLayout(spacing: 8, lineSpacing: 6) {
                            CBCopyableChip(L10n.text("desktop.hub.embedded.mcp_endpoint", fallback: "MCP"), value: viewModel.embeddedMCPURL)
                            CBCopyableChip(L10n.text("desktop.hub.embedded.sse_endpoint", fallback: "SSE"), value: viewModel.embeddedSSEURL)
                            if let pid = status.principal_id, !pid.isEmpty {
                                CBCopyableChip(L10n.text("desktop.perm.principal_id", fallback: "ID"), value: pid)
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        if let healthURL = viewModel.embeddedHealthzURL {
                            Button {
                                viewModel.openURLInBrowser(healthURL)
                            } label: {
                                Label(
                                    L10n.text("desktop.cf.open_page", fallback: "Open"),
                                    systemImage: "arrow.up.forward.square"
                                )
                                .font(.system(size: 11))
                            }
                            .cbSecondaryButton()
                            .controlSize(.small)
                            .help(healthURL.absoluteString)
                        }
                    }

                    Divider().opacity(0.55)

                    HStack(spacing: 10) {
                        let allApps = viewModel.unifiedConnectedApps
                        let liveApps = allApps.filter { $0.state == .live }.count
                        Image(systemName: "app.connected.to.app.below.fill")
                            .font(.system(size: 12.5))
                            .foregroundStyle(liveApps > 0 ? CBColor.positive : (!allApps.isEmpty ? CBColor.info : .secondary))
                        Text(L10n.text("desktop.hub.embedded.connected_apps", fallback: "Connected Apps"))
                            .font(.system(size: 12.5, weight: .semibold))
                        CBStatusBadge(
                            text: liveApps > 0
                                ? L10n.format("desktop.hub.embedded.connected_count", fallback: "%d live", liveApps)
                                : (!allApps.isEmpty
                                    ? L10n.format("desktop.hub.embedded.paired_count", fallback: "%d paired", allApps.count)
                                    : L10n.text("desktop.hub.embedded.connected_none", fallback: "No connected apps")),
                            tint: liveApps > 0 ? CBColor.positive : (!allApps.isEmpty ? CBColor.info : CBColor.neutral),
                            compact: true
                        )
                        Spacer()
                        Button {
                            withAnimation(.easeOut(duration: 0.14)) {
                                viewModel.selectedConnectionsTab = .connectedApps
                            }
                        } label: {
                            Label(
                                L10n.text("desktop.hub.embedded.view_connected_apps", fallback: "Open Connected Apps"),
                                systemImage: "arrow.right.circle"
                            )
                            .font(.system(size: 11.5))
                        }
                        .cbSecondaryButton()
                        .controlSize(.small)
                    }
                }
            } else {
                Text(L10n.text(
                    "desktop.connections.embedded_stopped_hint",
                    fallback: "Disabled by default so no local HTTP listener is exposed until you enable it below."
                ))
                .font(.system(size: 12))
                .foregroundStyle(.secondary)
            }
        }

        if running && !viewModel.isEmbeddedHubFilesAuthorized {
            HStack(spacing: 10) {
                Image(systemName: "exclamationmark.shield.fill")
                    .font(.system(size: 14))
                    .foregroundStyle(CBColor.warning)
                VStack(alignment: .leading, spacing: 2) {
                    Text(L10n.text(
                        "desktop.hub.embedded.need_files_grant_title",
                        fallback: "Files access not yet authorized for HTTP MCP (Gemini / Muse)"
                    ))
                    .font(.system(size: 12, weight: .semibold))
                    Text(L10n.text(
                        "desktop.hub.embedded.need_files_grant_detail",
                        fallback: "Authorize \"All Remote AI Endpoints (remote:all)\" once so Gemini / Muse won't receive native_files_grant_required."
                    ))
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                }
                Spacer(minLength: 8)
                Button(L10n.text("desktop.hub.embedded.grant_remote_all_btn", fallback: "Authorize Now")) {
                    viewModel.confirmAndGrantAllRemoteFullAccess()
                }
                .cbPrimaryButton()
                .controlSize(.small)
            }
            .padding(12)
            .background(
                RoundedRectangle(cornerRadius: 10, style: .continuous)
                    .fill(CBColor.warning.opacity(0.10))
            )
            .overlay(
                RoundedRectangle(cornerRadius: 10, style: .continuous)
                    .strokeBorder(CBColor.warning.opacity(0.28), lineWidth: 0.75)
            )
        }

        // Card 2: Server Configuration (Primary fields visible; advanced options in disclosure)
        let advancedSummary: String = {
            var parts: [String] = []
            if viewModel.embeddedAcceptPeersInput {
                parts.append(L10n.text("desktop.connections.adv.peer_hub", fallback: "Peer Hub"))
            }
            if viewModel.embeddedAllowComputerInput {
                parts.append(L10n.text("desktop.window.title", fallback: "Desktop"))
            }
            return parts.isEmpty ? L10n.text("desktop.connections.adv.default", fallback: "Default") : parts.joined(separator: " · ")
        }()
        CBCard(
            title: L10n.text("desktop.connections.config_title", fallback: "Server Configuration"),
            icon: "slider.horizontal.3",
            iconTint: CBColor.info
        ) {
            if viewModel.embeddedFormDirty {
                CBUnsavedDotBadge()
            }
        } content: {
            VStack(spacing: 0) {
                CBFormRow(L10n.text("desktop.hub.embedded.enable", fallback: "Enable Embedded HTTP MCP Server")) {
                    Toggle("", isOn: Binding(
                        get: { viewModel.embeddedEnabledInput },
                        set: {
                            viewModel.embeddedEnabledInput = $0
                            viewModel.embeddedFormDirty = true
                        }
                    ))
                    .labelsHidden()
                    .toggleStyle(.switch)
                }

                CBFormRow(L10n.text("desktop.hub.embedded.listen", fallback: "Listen Address")) {
                    TextField(
                        text: Binding(
                            get: { viewModel.embeddedListenInput },
                            set: {
                                viewModel.embeddedListenInput = $0
                                viewModel.embeddedFormDirty = true
                            }
                        ),
                        prompt: Text(verbatim: "127.0.0.1:8090")
                    ) { EmptyView() }
                    .labelsHidden()
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12, design: .monospaced))
                    .frame(width: 240)
                }

                CBFormRow(L10n.text("desktop.hub.embedded.public_url", fallback: "Public URL (Optional)")) {
                    TextField(
                        text: Binding(
                            get: { viewModel.embeddedPublicURLInput },
                            set: {
                                viewModel.embeddedPublicURLInput = $0
                                viewModel.embeddedFormDirty = true
                            }
                        ),
                        prompt: Text(verbatim: "https://mcp.example.com")
                    ) { EmptyView() }
                    .labelsHidden()
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12, design: .monospaced))
                    .frame(width: 280)
                }

                CBFormRow(
                    L10n.text("desktop.hub.embedded.stateless", fallback: "Stateless HTTP Mode (Recommended for Gemini Web)"),
                    subtitle: L10n.text(
                        "desktop.hub.embedded.stateless_hint",
                        fallback: "Eliminates 404 session-expiration reconnects across daemon restarts or cloud agent edge switches."
                    ),
                    showDivider: false
                ) {
                    Toggle("", isOn: Binding(
                        get: { viewModel.embeddedStatelessInput },
                        set: {
                            viewModel.embeddedStatelessInput = $0
                            viewModel.embeddedFormDirty = true
                        }
                    ))
                    .labelsHidden()
                    .toggleStyle(.switch)
                }

                CBDisclosureSection(
                    L10n.text("desktop.connections.advanced_server_options", fallback: "Advanced Server Options"),
                    summaryBadge: advancedSummary,
                    isExpanded: $showAdvancedServerOptions
                ) {
                    VStack(spacing: 0) {
                        CBFormRow(L10n.text("desktop.hub.embedded.accept_peers", fallback: "Accept Peer PCs over /hub/v1/connect (Embedded Hub)")) {
                            Toggle("", isOn: Binding(
                                get: { viewModel.embeddedAcceptPeersInput },
                                set: {
                                    viewModel.embeddedAcceptPeersInput = $0
                                    viewModel.embeddedFormDirty = true
                                }
                            ))
                            .labelsHidden()
                            .toggleStyle(.switch)
                        }

                        CBFormRow(
                            L10n.text("desktop.hub.embedded.allow_computer", fallback: "Allow Desktop tools when authorized"),
                            showDivider: false
                        ) {
                            Toggle("", isOn: Binding(
                                get: { viewModel.embeddedAllowComputerInput },
                                set: {
                                    viewModel.embeddedAllowComputerInput = $0
                                    viewModel.embeddedFormDirty = true
                                }
                            ))
                            .labelsHidden()
                            .toggleStyle(.switch)
                        }
                    }
                }
                .padding(.top, CBSpacing.md)

                Divider().opacity(0.6).padding(.vertical, CBSpacing.md)

                HStack {
                    Spacer()
                    Button {
                        viewModel.applyEmbeddedHubConfiguration()
                    } label: {
                        if viewModel.embeddedHubApplying {
                            ProgressView().controlSize(.small)
                        } else {
                            Text(L10n.text("tunnel.apply", fallback: "Apply"))
                        }
                    }
                    .cbPrimaryButton()
                    .disabled(viewModel.embeddedHubApplying)
                }
            }
        }

        if let emb = viewModel.embeddedHubStatus, emb.running, emb.accept_peers {
            CBCard(
                title: L10n.text("desktop.hub.manage.title", fallback: "Hub Management"),
                subtitle: L10n.format(
                    "desktop.hub.manage.connections_link_subtitle",
                    fallback: "%d online host(s). Manage host names, remarks, pairing codes, and host logs in Hub Management.",
                    viewModel.hubOnlineHostCount
                ),
                icon: "point.3.connected.trianglepath.dotted",
                iconTint: CBColor.purple
            ) {
                Button(L10n.text("desktop.hub.manage.open_hub", fallback: "Open Hub Management")) {
                    viewModel.selectSection(.hub)
                }
                .cbSecondaryButton()
                .controlSize(.small)
            } content: {
                EmptyView()
            }
        }

        // Card 3: Cloudflare Tunnel (Public HTTPS)
        CloudflareTunnelCardView(viewModel: viewModel)

        // Card 4: Built-in OAuth 2.1 Authorization Server (Gemini / ChatGPT Web)
        oauthAuthorizationCard

        // Card 5: Client Setup & Bearer Token
        CBCard(
            title: L10n.text("desktop.connections.client_setup_title", fallback: "Bearer Token & Client Config"),
            icon: "key.horizontal",
            iconTint: CBColor.purple
        ) {
            VStack(alignment: .leading, spacing: 12) {
                CBFormRow(
                    L10n.text("desktop.hub.embedded.token_scope", fallback: "Token Scope"),
                    subtitle: embeddedTokenScopeSubtitle,
                    showDivider: false
                ) {
                    HStack(spacing: 10) {
                        CBGlassPicker(
                            selection: Binding(
                                get: { viewModel.embeddedTokenScopeInput },
                                set: { viewModel.setEmbeddedTokenScope($0) }
                            ),
                            options: [
                                CBGlassPickerOption(
                                    id: "local_mcp",
                                    title: L10n.text("desktop.hub.embedded.scope_local", fallback: "Local Machine (local_mcp)")
                                ),
                                CBGlassPickerOption(
                                    id: "remote_ai",
                                    title: L10n.text("desktop.hub.embedded.scope_remote", fallback: "Remote / Multi-PC (remote_ai)")
                                ),
                            ],
                            icon: "key.horizontal",
                            fillWidth: true
                        )
                        .frame(width: 240)

                        Button(L10n.text("desktop.hub.embedded.rotate_token", fallback: "Rotate Bearer Token")) {
                            viewModel.rotateEmbeddedLocalToken()
                        }
                        .cbSecondaryButton()
                        .disabled(viewModel.embeddedHubApplying)
                    }
                }

                if let token = viewModel.latestEmbeddedToken, !token.isEmpty {
                    HStack(spacing: 10) {
                        Image(systemName: "key.fill")
                            .foregroundStyle(CBColor.warning)
                        Text(L10n.text("desktop.hub.embedded.one_time_token", fallback: "Bearer Token (Shown Once)"))
                            .font(.system(size: 11.5, weight: .semibold))
                        Spacer(minLength: 8)
                        CBCopyableChip(value: token, maxWidth: 300)
                        Button {
                            viewModel.dismissLatestEmbeddedToken()
                        } label: {
                            Label(
                                L10n.text("desktop.credentials.confirm_hide", fallback: "I've Saved It"),
                                systemImage: "checkmark.circle.fill"
                            )
                            .font(.system(size: 11, weight: .medium))
                        }
                        .cbSecondaryButton()
                        .controlSize(.small)
                    }
                    .padding(10)
                    .background(
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .fill(CBColor.warning.opacity(0.09))
                    )
                    .overlay(
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .strokeBorder(CBColor.warning.opacity(0.28), lineWidth: 0.75)
                    )
                }

                CBCodeSnippetBox(
                    title: "mcpServers · HTTP / SSE JSON",
                    code: viewModel.embeddedHTTPConfigJSON,
                    copied: viewModel.copiedEmbeddedHTTPConfig,
                    copyLabel: L10n.text("desktop.hub.embedded.copy_json", fallback: "Copy HTTP MCP JSON"),
                    copiedLabel: L10n.text("desktop.copied", fallback: "Copied"),
                    onCopy: { viewModel.copyEmbeddedHTTPConfigToClipboard() }
                )

                Divider().opacity(0.55)

                CBAdaptiveSplitRow(minLeadingWidth: 200, spacing: 10, verticalSpacing: 8, verticalAlignment: .center) {
                    HStack(spacing: 8) {
                        Image(systemName: "shippingbox.fill")
                            .font(.system(size: 13))
                            .foregroundStyle(CBColor.info)
                        Text(L10n.text(
                            "desktop.export.quick_bar_hint",
                            fallback: "Need Gemini / Muse Skills ZIP or ChatGPT / Codex Plugin archives?"
                        ))
                        .font(.system(size: 11.5))
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    exportQuickBarButtons
                }
            }
        }
    }

    // MARK: Tab 2 — Multi-PC Remote MCP Hub

    @ViewBuilder
    private var remoteHubTabContent: some View {
        if let err = viewModel.hubLinkError {
            InlineStatusBanner(text: err, isError: true) {
                viewModel.hubLinkError = nil
            }
        }
        if let fb = viewModel.hubFeedback {
            InlineStatusBanner(text: fb, isError: viewModel.hubFeedbackIsError) {
                viewModel.hubFeedback = nil
            }
        }

        let state = viewModel.hubLinkStatus?.state ?? "not_configured"
        let connected = viewModel.hubLinkStatus?.connected ?? false

        CBCard(
            title: L10n.text("desktop.hub.link.heading", fallback: "Universal Remote MCP Hub (Multi-PC)"),
            subtitle: L10n.text(
                "desktop.hub.link.footer",
                fallback: "Connects this Mac over an outbound WebSocket to a Split codebridge-hub or another PC's Embedded Hub."
            ),
            icon: "point.3.connected.trianglepath.dotted",
            iconTint: CBColor.purple
        ) {
            HStack(spacing: 8) {
                CBStatusBadge(
                    text: localizedHubLinkState(state),
                    tint: connected ? CBColor.positive : (viewModel.hubLinkStatus?.configured == true ? CBColor.warning : CBColor.neutral)
                )
                if viewModel.hubLinkStatus?.configured == true {
                    Button {
                        viewModel.reconnectChannels(targets: ["hub_link"], reason: "manual")
                    } label: {
                        if viewModel.isReconnectingTarget("hub_link") {
                            ProgressView().controlSize(.small)
                        } else {
                            Label(
                                L10n.text("desktop.reconnect.button", fallback: "Reconnect"),
                                systemImage: "arrow.triangle.2.circlepath"
                            )
                            .font(.system(size: 11.5))
                        }
                    }
                    .cbSecondaryButton()
                    .controlSize(.small)
                    .disabled(viewModel.hubLinkApplying || viewModel.isReconnectingTarget("hub_link"))
                }
                Button {
                    viewModel.refreshHubLink(silent: false)
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 11.5))
                }
                .cbIconGlassButton()
                .controlSize(.small)
                .disabled(viewModel.hubLinkLoading || viewModel.hubLinkApplying)
                .accessibilityLabel(L10n.text("common.refresh", fallback: "Refresh"))
                .help(L10n.text("common.refresh", fallback: "Refresh"))
            }
        } content: {
            if let status = viewModel.hubLinkStatus, status.configured {
                VStack(alignment: .leading, spacing: 10) {
                    CBWrapLayout(spacing: 8, lineSpacing: 6) {
                        if let hubID = status.hub_id, !hubID.isEmpty {
                            CBCopyableChip(L10n.text("desktop.hub.link.hub_id", fallback: "Hub"), value: hubID)
                        }
                        if let hostID = status.host_id, !hostID.isEmpty {
                            CBCopyableChip(L10n.text("desktop.hub.link.host_id", fallback: "Host"), value: hostID)
                        }
                        if let pid = status.principal_id, !pid.isEmpty {
                            CBCopyableChip(L10n.text("desktop.perm.principal_id", fallback: "ID"), value: pid)
                        }
                    }

                    if let lastErr = status.last_error, !lastErr.isEmpty, !status.connected {
                        CBBanner(message: lastErr, tint: CBColor.warning, icon: "exclamationmark.triangle.fill")
                    }
                }
            } else {
                Text(L10n.text(
                    "desktop.connections.hub_empty_hint",
                    fallback: "Not paired with a remote Hub yet. Enter a Hub URL and one-time enrollment code below to link this Mac."
                ))
                .font(.system(size: 12))
                .foregroundStyle(.secondary)
            }
        }

        CBCard(
            title: L10n.text("desktop.connections.hub_pair_title", fallback: "Pair with Remote Hub"),
            icon: "link",
            iconTint: CBColor.purple
        ) {
            if viewModel.hubFormDirty || !viewModel.hubEnrollmentCodeInput.isEmpty {
                CBUnsavedDotBadge()
            }
        } content: {
            VStack(spacing: 0) {
                CBFormRow(L10n.text("desktop.hub.link.url", fallback: "Hub URL")) {
                    TextField(
                        text: Binding(
                            get: { viewModel.hubURLInput },
                            set: {
                                viewModel.hubURLInput = $0
                                viewModel.hubFormDirty = true
                            }
                        ),
                        prompt: Text(verbatim: "https://mcp.example.com")
                    ) { EmptyView() }
                    .labelsHidden()
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12, design: .monospaced))
                    .frame(width: 300)
                }

                CBFormRow(L10n.text("desktop.hub.link.enrollment_code", fallback: "Enrollment Code")) {
                    SecureField(
                        text: $viewModel.hubEnrollmentCodeInput,
                        prompt: Text(L10n.text("desktop.hub.link.enrollment_placeholder", fallback: "cbenroll_…"))
                    ) { EmptyView() }
                    .labelsHidden()
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12, design: .monospaced))
                    .frame(width: 300)
                }

                CBFormRow(L10n.text("desktop.hub.link.host_name", fallback: "Host Name (Optional)")) {
                    TextField(
                        text: Binding(
                            get: { viewModel.hubHostNameInput },
                            set: {
                                viewModel.hubHostNameInput = $0
                                viewModel.hubFormDirty = true
                            }
                        ),
                        prompt: Text(verbatim: "MacBook Pro")
                    ) { EmptyView() }
                    .labelsHidden()
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12))
                    .frame(width: 240)
                }

                CBFormRow(
                    L10n.text("desktop.hub.link.allow_computer", fallback: "Allow Desktop tools over Hub when authorized"),
                    showDivider: false
                ) {
                    Toggle("", isOn: Binding(
                        get: { viewModel.hubAllowComputerInput },
                        set: {
                            viewModel.hubAllowComputerInput = $0
                            viewModel.hubFormDirty = true
                        }
                    ))
                    .labelsHidden()
                    .toggleStyle(.switch)
                }

                Divider().opacity(0.6).padding(.vertical, 8)

                HStack {
                    if viewModel.hubLinkStatus?.configured == true {
                        Button(L10n.text("desktop.hub.link.disconnect", fallback: "Disconnect"), role: .destructive) {
                            viewModel.disconnectUniversalHub()
                        }
                        .cbDestructiveButton()
                        .disabled(viewModel.hubLinkApplying)
                    }
                    Spacer()
                    Button {
                        viewModel.pairUniversalHub()
                    } label: {
                        if viewModel.hubLinkApplying {
                            ProgressView().controlSize(.small)
                        } else {
                            Text(L10n.text("desktop.hub.link.pair", fallback: "Pair & Connect"))
                        }
                    }
                    .cbPrimaryButton()
                    .disabled(viewModel.hubLinkApplying)
                }
            }
        }
    }

    // MARK: Tab 3 — OpenAI Secure MCP Tunnel

    @ViewBuilder
    private var openaiTunnelTabContent: some View {
        if let err = viewModel.tunnelError {
            InlineStatusBanner(text: err, isError: true) {
                viewModel.tunnelError = nil
            }
        }
        if let fb = viewModel.tunnelFeedback {
            InlineStatusBanner(text: fb, isError: viewModel.tunnelFeedbackIsError) {
                viewModel.tunnelFeedback = nil
            }
        }

        let state = viewModel.tunnelStatus?.state ?? viewModel.overview.tunnelState

        CBCard(
            title: L10n.text("tunnel.heading", fallback: "Secure MCP Tunnel"),
            subtitle: L10n.text(
                "tunnel.note",
                fallback: "The key is written to a 0600 file and sent to the daemon as a path only. Runs, desktop sessions and the daemon keep running."
            ),
            icon: "bolt.shield",
            iconTint: CBColor.teal
        ) {
            HStack(spacing: 8) {
                CBStatusBadge(
                    text: localizedTunnelState(state),
                    tint: state == "running" ? CBColor.positive : (viewModel.overview.tunnelConfigured ? CBColor.warning : CBColor.neutral)
                )
                if viewModel.overview.tunnelConfigured || viewModel.tunnelStatus?.configured == true {
                    Button {
                        viewModel.reconnectChannels(targets: ["tunnel"], reason: "manual")
                    } label: {
                        if viewModel.isReconnectingTarget("tunnel") {
                            ProgressView().controlSize(.small)
                        } else {
                            Label(
                                L10n.text("desktop.reconnect.button", fallback: "Reconnect"),
                                systemImage: "arrow.triangle.2.circlepath"
                            )
                            .font(.system(size: 11.5))
                        }
                    }
                    .cbSecondaryButton()
                    .controlSize(.small)
                    .disabled(viewModel.tunnelApplying || viewModel.isReconnectingTarget("tunnel"))
                }
                Button {
                    viewModel.refreshTunnel(silent: false)
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 11.5))
                }
                .cbIconGlassButton()
                .controlSize(.small)
                .disabled(viewModel.tunnelLoading || viewModel.tunnelApplying)
                .accessibilityLabel(L10n.text("common.refresh", fallback: "Refresh"))
                .help(L10n.text("common.refresh", fallback: "Refresh"))
            }
        } content: {
            VStack(alignment: .leading, spacing: 10) {
                if let lastErr = viewModel.tunnelStatus?.last_error,
                   !lastErr.isEmpty,
                   viewModel.tunnelStatus?.state != "running" {
                    CBBanner(message: lastErr, tint: CBColor.warning, icon: "exclamationmark.triangle.fill")
                }
                if let status = viewModel.tunnelStatus, (status.pid ?? 0) > 0 || !(status.binary ?? "").isEmpty || !(status.api_key_file ?? "").isEmpty {
                    VStack(spacing: 4) {
                        if let pid = status.pid, pid > 0 {
                            CBKeyValueRow("PID") {
                                Text(verbatim: "\(pid) · restarts: \(status.restarts) · source: \(status.source)")
                                    .font(.system(size: 11.5, design: .monospaced))
                                    .foregroundStyle(.secondary)
                            }
                        }
                        if let bin = status.binary, !bin.isEmpty {
                            CBKeyValueRow(L10n.text("desktop.connections.tunnel_bin", fallback: "Tunnel Binary")) {
                                CBCopyableChip(value: abbreviateHomePath(bin))
                            }
                        }
                        if let keyFile = status.api_key_file, !keyFile.isEmpty {
                            CBKeyValueRow(L10n.text("desktop.connections.key_file", fallback: "Key File (0600)")) {
                                CBCopyableChip(value: abbreviateHomePath(keyFile))
                            }
                        }
                    }
                } else {
                    Text(L10n.text("desktop.overview.channel_tunnel_hint", fallback: "Direct ChatGPT cloud bridge"))
                        .font(.system(size: 12))
                        .foregroundStyle(.secondary)
                }
            }
        }

        CBCard(
            title: L10n.text("desktop.connections.tunnel_credentials_title", fallback: "Tunnel Credentials"),
            icon: "key",
            iconTint: CBColor.teal
        ) {
            if viewModel.tunnelIDDirty || !viewModel.tunnelKeyInput.isEmpty {
                CBUnsavedDotBadge()
            }
        } content: {
            VStack(spacing: 0) {
                CBFormRow(L10n.text("tunnel.field.id", fallback: "Tunnel ID")) {
                    TextField(
                        L10n.text("tunnel.field.id.placeholder", fallback: "tunnel_…"),
                        text: Binding(
                            get: { viewModel.tunnelIDInput },
                            set: {
                                viewModel.tunnelIDInput = $0
                                viewModel.tunnelIDDirty = true
                            }
                        )
                    )
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12, design: .monospaced))
                    .frame(width: 300)
                }

                CBFormRow(
                    L10n.text("tunnel.field.key", fallback: "Runtime key"),
                    showDivider: false
                ) {
                    SecureField(
                        L10n.text("tunnel.field.key.placeholder", fallback: "Paste to replace the stored key"),
                        text: $viewModel.tunnelKeyInput
                    )
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12, design: .monospaced))
                    .frame(width: 300)
                }

                Divider().opacity(0.6).padding(.vertical, 8)

                HStack {
                    Spacer()
                    Button {
                        viewModel.applyTunnelConfiguration()
                    } label: {
                        if viewModel.tunnelApplying {
                            ProgressView().controlSize(.small)
                        } else {
                            Text(L10n.text("tunnel.apply", fallback: "Apply"))
                        }
                    }
                    .cbPrimaryButton()
                    .disabled(viewModel.tunnelApplying)
                }
            }
        }

        // Quick link to generate ChatGPT Plugin package bound to this OpenAI Tunnel / App
        CBCard(
            title: L10n.text("desktop.export.chatgpt_unified.title", fallback: "ChatGPT / Codex Plugin Generator"),
            subtitle: L10n.text(
                "desktop.export.tunnel_shortcut_subtitle",
                fallback: "Package CodeBridge V2 Skills and App binding (.app.json) into a ready-to-upload ChatGPT / Codex plugin archive."
            ),
            icon: "puzzlepiece.extension",
            iconTint: CBColor.purple
        ) {
            CBWrapLayout(spacing: 10, lineSpacing: 8) {
                Button {
                    viewModel.selectedConnectionsTab = .pluginsSkills
                } label: {
                    Label(
                        L10n.text("desktop.export.open_generator_btn", fallback: "Open Plugin & Skills Export"),
                        systemImage: "shippingbox"
                    )
                }
                .cbPrimaryButton()

                Button {
                    viewModel.exportClientPackageWithSavePanel(kind: .chatgptUnified)
                } label: {
                    if viewModel.pluginExportBusyKind == .chatgptUnified {
                        ProgressView().controlSize(.small)
                    } else {
                        Label(
                            L10n.text("desktop.export.unified.quick_btn", fallback: "Generate Unified Plugin"),
                            systemImage: "arrow.down.doc"
                        )
                    }
                }
                .cbSecondaryButton()
                .disabled(viewModel.pluginExportBusyKind != nil || !viewModel.overview.connected)
            }
        }
    }

    // MARK: Tab 4 — Local MCP Stdio & Background Service

    @ViewBuilder
    private var localServiceTabContent: some View {
        CBCard(
            title: L10n.text("desktop.overview.local_mcp_title", fallback: "Local MCP Stdio Bridge"),
            subtitle: L10n.text(
                "desktop.connections.local_mcp_footer",
                fallback: "Paste this configuration into Muse, Gemini, Claude Desktop, Cursor, Codex, or Antigravity to connect directly over the local Unix socket."
            ),
            icon: "terminal",
            iconTint: CBColor.info
        ) {
            VStack(alignment: .leading, spacing: 12) {
                VStack(spacing: 4) {
                    CBKeyValueRow(L10n.text("desktop.connections.daemon_bin", fallback: "Daemon Binary")) {
                        CBCopyableChip(value: abbreviateHomePath(viewModel.daemonBinaryPath))
                    }
                    CBKeyValueRow(L10n.text("desktop.connections.mcp_socket", fallback: "MCP Unix Socket")) {
                        CBCopyableChip(value: abbreviateHomePath(viewModel.mcpSocketPath))
                    }
                }

                Divider().opacity(0.55)

                CBFormRow(
                    L10n.text("desktop.connections.allow_computer", fallback: "Include -allow-computer in stdio config"),
                    showDivider: false
                ) {
                    Toggle("", isOn: Binding(
                        get: { viewModel.preferences.mcpAllowComputer },
                        set: { viewModel.preferences.mcpAllowComputer = $0 }
                    ))
                    .labelsHidden()
                    .toggleStyle(.switch)
                }

                CBCodeSnippetBox(
                    title: "mcpServers · Stdio JSON",
                    code: viewModel.mcpConfigJSON,
                    copied: viewModel.copiedMCPConfig,
                    copyLabel: L10n.text("desktop.connections.copy_json", fallback: "Copy MCP JSON"),
                    copiedLabel: L10n.text("desktop.copied", fallback: "Copied"),
                    onCopy: { viewModel.copyMCPConfigToClipboard() }
                )
            }
        }

        CBCard(
            title: L10n.text("desktop.connections.service_title", fallback: "Background Service"),
            icon: "gearshape.2",
            iconTint: viewModel.overview.connected ? CBColor.positive : CBColor.warning
        ) {
            CBStatusBadge(
                text: viewModel.overview.connected
                    ? L10n.text("desktop.status.daemon_running", fallback: "Service Running")
                    : L10n.text("desktop.status.daemon_offline", fallback: "Service Offline"),
                tint: viewModel.overview.connected ? CBColor.positive : CBColor.warning
            )
        } content: {
            VStack(alignment: .leading, spacing: 12) {
                CBKeyValueRow(L10n.text("desktop.connections.launchagent", fallback: "LaunchAgent")) {
                    CBCopyableChip(value: abbreviateHomePath(viewModel.launchAgentPlistPath))
                }

                if let pid = viewModel.overview.launchAgentPID {
                    CBKeyValueRow("PID") {
                        Text("\(pid)")
                            .font(.system(size: 12, design: .monospaced))
                            .foregroundStyle(.secondary)
                    }
                }

                if let msg = viewModel.serviceActionMessage {
                    InlineStatusBanner(text: msg, isError: viewModel.serviceActionIsError) {
                        viewModel.serviceActionMessage = nil
                    }
                }

                Divider().opacity(0.55)

                ViewThatFits(in: .horizontal) {
                    HStack(spacing: 10) {
                        Button {
                            viewModel.revealInFinder(HostIPCPaths.applicationSupportDirectory + "/logs")
                        } label: {
                            Label(L10n.text("desktop.connections.open_logs", fallback: "Open Logs Folder"), systemImage: "folder")
                        }
                        .cbSecondaryButton()
                        .fixedSize(horizontal: true, vertical: false)

                        Spacer(minLength: 8)

                        Button(L10n.text("desktop.connections.uninstall_service", fallback: "Uninstall"), role: .destructive) {
                            viewModel.uninstallBackgroundService()
                        }
                        .cbDestructiveButton()
                        .disabled(viewModel.serviceActionBusy)
                        .fixedSize(horizontal: true, vertical: false)

                        Button {
                            viewModel.installOrUpdateBackgroundService()
                        } label: {
                            if viewModel.serviceActionBusy {
                                ProgressView().controlSize(.small)
                            } else {
                                Text(L10n.text("menu.daemon_update", fallback: "Background Service: Install / Update…"))
                            }
                        }
                        .cbPrimaryButton()
                        .disabled(viewModel.serviceActionBusy)
                        .fixedSize(horizontal: true, vertical: false)
                    }

                    CBWrapLayout(spacing: 8, lineSpacing: 8) {
                        Button {
                            viewModel.revealInFinder(HostIPCPaths.applicationSupportDirectory + "/logs")
                        } label: {
                            Label(L10n.text("desktop.connections.open_logs", fallback: "Open Logs Folder"), systemImage: "folder")
                        }
                        .cbSecondaryButton()

                        Button(L10n.text("desktop.connections.uninstall_service", fallback: "Uninstall"), role: .destructive) {
                            viewModel.uninstallBackgroundService()
                        }
                        .cbDestructiveButton()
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
                        .cbPrimaryButton()
                        .disabled(viewModel.serviceActionBusy)
                    }
                }
            }
        }
    }

    // MARK: Tab 5 — Plugins & Skills Export (Gemini / Muse / ChatGPT / Codex)

    @ViewBuilder
    private var pluginsSkillsTabContent: some View {
        if let fb = viewModel.pluginExportFeedback {
            InlineStatusBanner(text: fb, isError: viewModel.pluginExportFeedbackIsError) {
                viewModel.pluginExportFeedback = nil
            }
        }

        if let exported = viewModel.lastExportedPackage {
            CBCard(
                title: L10n.text("desktop.export.last_result_title", fallback: "Latest Exported Archive"),
                icon: "checkmark.seal.fill",
                iconTint: CBColor.positive
            ) {
                HStack(spacing: 8) {
                    Button {
                        viewModel.revealInFinder(
                            exported.output_path,
                            selectFolderItself: exported.kind == ClientPackageExportKind.geminiSkillsDir.rawValue
                                || exported.kind == ClientPackageExportKind.geminiChromeExtDir.rawValue
                        )
                    } label: {
                        Label(L10n.text("desktop.projects.reveal", fallback: "Reveal"), systemImage: "folder")
                    }
                    .cbSecondaryButton()
                    .controlSize(.small)

                    Button {
                        withAnimation(.easeOut(duration: 0.16)) {
                            viewModel.lastExportedPackage = nil
                        }
                    } label: {
                        Image(systemName: "xmark")
                            .font(.system(size: 11, weight: .medium))
                            .foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                    .help(L10n.text("desktop.onboarding.dismiss", fallback: "Hide"))
                }
            } content: {
                VStack(alignment: .leading, spacing: 6) {
                    CBKeyValueRow(L10n.text("desktop.export.field.file", fallback: "File")) {
                        CBCopyableChip(value: abbreviateHomePath(exported.output_path), maxWidth: 420)
                    }
                    if let mcp = exported.mcp_url, !mcp.isEmpty {
                        CBKeyValueRow(L10n.text("desktop.export.field.mcp_url", fallback: "MCP Endpoint")) {
                            CBCopyableChip(value: mcp, maxWidth: 420)
                        }
                    }
                    if let appID = exported.app_id, !appID.isEmpty {
                        CBKeyValueRow(L10n.text("desktop.export.field.app_id", fallback: "App ID")) {
                            CBCopyableChip(value: appID, maxWidth: 420)
                        }
                    }
                    CBKeyValueRow("SHA-256") {
                        CBCopyableChip(value: exported.sha256, maxWidth: 420)
                    }
                }
            }
        }

        // Card 0: Gemini Web Auto-Allow Chrome Extension (MV3 Guardian)
        let installedExtVersion = viewModel.chromeExtensionInstalledVersion
        CBCard(
            title: L10n.text("desktop.export.chrome_ext.title", fallback: "Gemini Web Auto-Allow Chrome Extension"),
            subtitle: L10n.text(
                "desktop.export.chrome_ext.subtitle",
                fallback: "Automatically clicks CodeBridge MCP approval prompts on gemini.google.com (\"Always allow\" first, smart fallback to \"Allow once\") with tool blacklist, pause, and live toast."
            ),
            icon: "checkmark.shield.fill",
            iconTint: CBColor.positive
        ) {
            CBStatusBadge(
                text: installedExtVersion.map {
                    L10n.format("desktop.export.chrome_ext.badge_installed", fallback: "Deployed v%@", $0)
                } ?? L10n.text("desktop.export.chrome_ext.badge_not_installed", fallback: "Not Deployed"),
                tint: installedExtVersion != nil ? CBColor.positive : .secondary
            )
        } content: {
            VStack(alignment: .leading, spacing: 10) {
                CBKeyValueRow(L10n.text("desktop.export.chrome_ext.install_dir", fallback: "Install Folder")) {
                    CBCopyableChip(
                        value: abbreviateHomePath(viewModel.chromeExtensionInstallPath),
                        copyValue: viewModel.chromeExtensionInstallPath,
                        maxWidth: 420
                    )
                }

                CBWrapLayout(spacing: 8, lineSpacing: 6) {
                    Button {
                        viewModel.deployGeminiChromeExtensionLocally(revealOnSuccess: installedExtVersion == nil)
                    } label: {
                        if viewModel.pluginExportBusyKind == .geminiChromeExtDir {
                            ProgressView().controlSize(.small)
                        } else {
                            Label(
                                installedExtVersion != nil
                                    ? L10n.text("desktop.export.chrome_ext.update_btn", fallback: "Update Locally")
                                    : L10n.text("desktop.export.chrome_ext.deploy_btn", fallback: "Deploy Locally"),
                                systemImage: installedExtVersion != nil ? "arrow.triangle.2.circlepath" : "arrow.down.circle.fill"
                            )
                        }
                    }
                    .cbPrimaryButton()
                    .disabled(viewModel.pluginExportBusyKind != nil || !viewModel.overview.connected)

                    Button {
                        viewModel.exportClientPackageWithSavePanel(kind: .geminiChromeExt)
                    } label: {
                        if viewModel.pluginExportBusyKind == .geminiChromeExt {
                            ProgressView().controlSize(.small)
                        } else {
                            Label(
                                L10n.text("desktop.export.chrome_ext.export_zip_btn", fallback: "Export ZIP"),
                                systemImage: "arrow.down.doc"
                            )
                        }
                    }
                    .cbSecondaryButton()
                    .disabled(viewModel.pluginExportBusyKind != nil || !viewModel.overview.connected)

                    Button {
                        viewModel.copyChromeExtensionsURL()
                    } label: {
                        Label(
                            L10n.text("desktop.export.chrome_ext.copy_url_btn", fallback: "Copy chrome://extensions/"),
                            systemImage: "doc.on.doc"
                        )
                    }
                    .cbSecondaryButton()

                    if installedExtVersion != nil {
                        Button {
                            viewModel.revealInFinder(viewModel.chromeExtensionInstallPath, selectFolderItself: true)
                        } label: {
                            Label(
                                L10n.text("desktop.projects.reveal", fallback: "Reveal"),
                                systemImage: "folder"
                            )
                        }
                        .cbSecondaryButton()
                    }
                }

                Text(L10n.text(
                    "desktop.export.chrome_ext.steps",
                    fallback: "First install: click \"Deploy Locally\" (the folder path is copied automatically), open chrome://extensions/ in Chrome → turn on Developer mode → click \"Load unpacked\" → press ⌘⇧G and paste. Future upgrades only need \"Update Locally\" + clicking Reload in Chrome (your Extension ID and settings stay intact)."
                ))
                .font(.system(size: 11.5))
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            }
        }

        // Card 1: Gemini Web / Muse / Antigravity Standalone Skill Folder & ZIP
        CBCard(
            title: L10n.text("desktop.export.gemini.title", fallback: "Gemini / Muse Skill Package"),
            subtitle: L10n.text(
                "desktop.export.gemini.subtitle",
                fallback: "Standard Agent Skill layout (root SKILL.md + references/codebridge-*.md, pure Markdown with zero PNG or OpenAI manifests). Drag the exported codebridge folder directly into Gemini Web → Customize → Skills → Upload Skill."
            ),
            icon: "sparkles",
            iconTint: CBColor.info
        ) {
            CBWrapLayout(spacing: 8, lineSpacing: 6) {
                Button {
                    viewModel.exportClientPackageWithSavePanel(kind: .geminiSkillsDir)
                } label: {
                    if viewModel.pluginExportBusyKind == .geminiSkillsDir {
                        ProgressView().controlSize(.small)
                    } else {
                        Label(
                            L10n.text("desktop.export.gemini.export_dir_btn", fallback: "Export Skill Folder (Gemini Web)"),
                            systemImage: "folder.badge.plus"
                        )
                    }
                }
                .cbPrimaryButton()
                .disabled(viewModel.pluginExportBusyKind != nil || !viewModel.overview.connected)

                Button {
                    viewModel.exportClientPackageWithSavePanel(kind: .geminiSkills)
                } label: {
                    if viewModel.pluginExportBusyKind == .geminiSkills {
                        ProgressView().controlSize(.small)
                    } else {
                        Label(
                            L10n.text("desktop.export.gemini.download_btn", fallback: "Download ZIP (Muse / CLI)"),
                            systemImage: "arrow.down.doc"
                        )
                    }
                }
                .cbSecondaryButton()
                .disabled(viewModel.pluginExportBusyKind != nil || !viewModel.overview.connected)
            }
        } content: {
            VStack(alignment: .leading, spacing: 10) {
                if let resolved = viewModel.resolvedExportMCPURL {
                    CBKeyValueRow(L10n.text("desktop.export.detected_endpoint", fallback: "Active HTTPS Endpoint")) {
                        CBCopyableChip(value: resolved, maxWidth: 420)
                    }
                }
                Text(L10n.text(
                    "desktop.export.gemini.skills_list",
                    fallback: "Outputs codebridge/SKILL.md (kebab-case \"codebridge\" master skill), README.md, and 7 reference guides under references/ (setup, projects, code, agent, browser, desktop, messaging) — 100% .md files accepted by Gemini Web."
                ))
                .font(.system(size: 11.5))
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            }
        }

        // Card 2: ChatGPT / Codex Plugin Generator
        CBCard(
            title: L10n.text("desktop.export.chatgpt.title", fallback: "ChatGPT / Codex Plugin Generator"),
            subtitle: L10n.text(
                "desktop.export.chatgpt.subtitle",
                fallback: "Generate installable ChatGPT & Codex plugin packages directly from the bundled V2 source without running CLI commands."
            ),
            icon: "puzzlepiece.extension.fill",
            iconTint: CBColor.purple
        ) {
            VStack(alignment: .leading, spacing: 0) {
                CBFormRow(L10n.text("desktop.export.field.app_id", fallback: "ChatGPT App ID")) {
                    TextField(
                        "asdk_app_… / plugin_asdk_app_…",
                        text: $viewModel.pluginExportAppIDInput
                    )
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12, design: .monospaced))
                    .frame(width: 340)
                }

                CBFormRow(L10n.text("desktop.export.field.mcp_url_optional", fallback: "MCP HTTPS Endpoint (Full ZIP)")) {
                    TextField(
                        viewModel.activeCloudflareMCPURL ?? "https://cb.example.com/mcp",
                        text: $viewModel.pluginExportMCPURLInput
                    )
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12, design: .monospaced))
                    .frame(width: 340)
                }

                CBFormRow(L10n.text("desktop.export.field.plugin_name", fallback: "Plugin Name (Optional)")) {
                    TextField(
                        L10n.text("desktop.export.field.plugin_name_placeholder", fallback: "Default: codebridge-unified"),
                        text: $viewModel.pluginExportPluginNameInput
                    )
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12, design: .monospaced))
                    .frame(width: 260)
                }

                CBFormRow(L10n.text("desktop.export.field.version", fallback: "Version (Optional)")) {
                    TextField(
                        L10n.text("desktop.export.field.version_placeholder", fallback: "Default: 1.0.23"),
                        text: $viewModel.pluginExportVersionInput
                    )
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12, design: .monospaced))
                    .frame(width: 160)
                }

                CBFormRow(
                    L10n.text("desktop.export.field.unified_format", fallback: "Unified Archive Format"),
                    showDivider: false
                ) {
                    Picker("", selection: $viewModel.pluginExportFormatUnifiedZip) {
                        Text(".tar.gz").tag(false)
                        Text(".zip").tag(true)
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    .frame(width: 160)
                }

                Divider().opacity(0.6).padding(.vertical, 10)

                Text(L10n.text(
                    "desktop.export.chatgpt.mode_hint",
                    fallback: "Unified Plugin binds to your existing ChatGPT MCP App (.app.json only, recommended for OpenAI Tunnel). Full V2 Plugin ZIP also embeds mcp.json / .mcp.json pointing to the HTTPS endpoint above."
                ))
                .font(.system(size: 11.5))
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.bottom, 12)

                CBGlassContainer(spacing: 10) {
                    CBWrapLayout(spacing: 10, lineSpacing: 8) {
                        Button {
                            viewModel.exportClientPackageWithSavePanel(kind: .chatgptUnified)
                        } label: {
                            if viewModel.pluginExportBusyKind == .chatgptUnified {
                                ProgressView().controlSize(.small)
                            } else {
                                Label(
                                    L10n.text("desktop.export.unified.btn", fallback: "Generate Unified Plugin"),
                                    systemImage: "shippingbox.fill"
                                )
                            }
                        }
                        .cbPrimaryButton()
                        .disabled(viewModel.pluginExportBusyKind != nil || !viewModel.overview.connected)

                        Button {
                            viewModel.exportClientPackageWithSavePanel(kind: .chatgptPlugin)
                        } label: {
                            if viewModel.pluginExportBusyKind == .chatgptPlugin {
                                ProgressView().controlSize(.small)
                            } else {
                                Label(
                                    L10n.text("desktop.export.full_plugin.btn", fallback: "Generate Full V2 Plugin (.zip)"),
                                    systemImage: "doc.zipper"
                                )
                            }
                        }
                        .cbSecondaryButton()
                        .disabled(viewModel.pluginExportBusyKind != nil || !viewModel.overview.connected)
                    }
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

    private var embeddedTokenScopeSubtitle: String {
        let cfEnabled = viewModel.cfTunnelStatus?.enabled == true
        let remoteCount = viewModel.embeddedHubStatus?.remote_token_count ?? 0
        let hasRemote = viewModel.embeddedHubStatus?.has_remote_token == true || remoteCount > 0
        if hasRemote {
            if cfEnabled && viewModel.embeddedTokenScopeInput == "local_mcp" {
                return L10n.text(
                    "desktop.hub.embedded.token_scope_hint_local_with_cf",
                    fallback: "Only affects the next rotated token; local_mcp only works on local 127.0.0.1 (your existing remote_ai token remains active)."
                )
            }
            return L10n.format(
                "desktop.hub.embedded.token_scope_hint_remote_active",
                fallback: "Only affects the next rotated token (%d active remote_ai token(s) already saved across restarts).",
                max(remoteCount, 1)
            )
        }
        if cfEnabled && viewModel.embeddedTokenScopeInput == "local_mcp" {
            return L10n.text(
                "desktop.hub.embedded.token_scope_hint_local_cf_warn",
                fallback: "Only affects the next rotated token; local_mcp is blocked over Cloudflare — choose remote_ai for Muse / Gemini."
            )
        }
        return L10n.text(
            "desktop.hub.embedded.token_scope_hint_default",
            fallback: "Only affects the next rotated token; previously generated tokens stay active across restarts."
        )
    }

    private var oauthAuthorizationCard: some View {
        let status = viewModel.embeddedHubStatus
        let oauthActive = status?.oauth_enabled == true
        let hasPassword = status?.oauth_has_password == true
        let issuer = viewModel.effectiveOAuthIssuerURL
        let clients = status?.oauth_clients ?? []

        return CBCard(
            title: L10n.text("desktop.oauth.heading", fallback: "OAuth 2.1 Authorization (Gemini / ChatGPT Web)"),
            subtitle: L10n.text(
                "desktop.oauth.subtitle",
                fallback: "Built-in OAuth 2.1 server (PKCE S256 + RFC 7591 DCR + Static Client ID & Secret) for web AI connectors like Google Gemini and ChatGPT."
            ),
            icon: "person.badge.key.fill",
            iconTint: CBColor.info
        ) {
            HStack(spacing: 8) {
                if let discoveryURL = viewModel.oauthDiscoveryURL, oauthActive {
                    Button {
                        viewModel.openURLInBrowser(discoveryURL)
                    } label: {
                        Label(
                            L10n.text("desktop.oauth.open_metadata", fallback: "Metadata"),
                            systemImage: "arrow.up.forward.square"
                        )
                        .font(.system(size: 11))
                    }
                    .cbSecondaryButton()
                    .controlSize(.small)
                    .help(discoveryURL.absoluteString)
                }
                CBStatusBadge(
                    text: oauthActive
                        ? L10n.text("desktop.perm.enabled", fallback: "Enabled")
                        : L10n.text("desktop.perm.off", fallback: "Off"),
                    tint: oauthActive ? CBColor.positive : CBColor.neutral
                )
            }
        } content: {
            VStack(alignment: .leading, spacing: 12) {
                if let fb = viewModel.oauthFeedback {
                    InlineStatusBanner(text: fb, isError: viewModel.oauthFeedbackIsError) {
                        viewModel.oauthFeedback = nil
                    }
                }

                if oauthActive {
                    if let issuer {
                        CBWrapLayout(spacing: 8, lineSpacing: 6) {
                            CBCopyableChip(
                                L10n.text("desktop.oauth.issuer_chip", fallback: "Issuer"),
                                value: issuer,
                                maxWidth: 360
                            )
                            CBCopyableChip(
                                L10n.text("desktop.hub.embedded.mcp_endpoint", fallback: "MCP"),
                                value: "\(issuer)/mcp",
                                maxWidth: 380
                            )
                        }
                    } else {
                        CBBanner(
                            message: L10n.text(
                                "desktop.oauth.need_https_banner",
                                fallback: "OAuth 2.1 needs a public HTTPS URL. Start Cloudflare Tunnel above or fill in Public URL (https://...) in Server Configuration."
                            ),
                            tint: CBColor.warning,
                            icon: "exclamationmark.triangle.fill"
                        )
                    }
                }

                VStack(spacing: 0) {
                    CBFormRow(
                        L10n.text("desktop.oauth.enable", fallback: "Enable OAuth 2.1 (compatible with Bearer tokens)"),
                        showDivider: viewModel.embeddedOAuthEnabledInput
                    ) {
                        Toggle("", isOn: Binding(
                            get: { viewModel.embeddedOAuthEnabledInput },
                            set: {
                                viewModel.embeddedOAuthEnabledInput = $0
                                viewModel.embeddedFormDirty = true
                            }
                        ))
                        .labelsHidden()
                        .toggleStyle(.switch)
                    }

                    if viewModel.embeddedOAuthEnabledInput {
                        if hasPassword && oauthActive {
                            CBDisclosureSection(
                                L10n.text("desktop.oauth.login_credentials", fallback: "Login Credentials"),
                                summaryBadge: L10n.text("desktop.oauth.configured_badge", fallback: "Configured"),
                                isExpanded: Binding(
                                    get: { showOAuthCredentialsForm || !viewModel.embeddedOAuthPasswordInput.isEmpty },
                                    set: { showOAuthCredentialsForm = $0 }
                                )
                            ) {
                                oauthCredentialsRows(hasPassword: hasPassword)
                            }
                            .padding(.top, CBSpacing.md)
                        } else {
                            oauthCredentialsRows(hasPassword: hasPassword)
                        }
                    }

                    Divider().opacity(0.6).padding(.vertical, 8)

                    HStack {
                        Spacer()
                        Button {
                            viewModel.applyEmbeddedHubConfiguration(fromOAuthCard: true)
                        } label: {
                            if viewModel.embeddedHubApplying {
                                ProgressView().controlSize(.small)
                            } else {
                                Text(L10n.text("desktop.oauth.save_settings", fallback: "Save OAuth Settings"))
                            }
                        }
                        .cbPrimaryButton()
                        .disabled(viewModel.embeddedHubApplying)
                    }
                }

                if oauthActive {
                    Divider().opacity(0.6)

                    VStack(alignment: .leading, spacing: 10) {
                        Text(L10n.text("desktop.oauth.clients_heading", fallback: "OAuth Clients (Client ID & Secret)"))
                            .font(.system(size: 12.5, weight: .semibold))
                        Text(L10n.text(
                            "desktop.oauth.clients_hint",
                            fallback: "Dynamic Client Registration (DCR) works automatically if you leave Client ID / Secret blank. To use static credentials (e.g. Gemini Web), copy its Redirect URI, paste below, and generate a Client ID & Secret."
                        ))
                        .font(.system(size: 11.5))
                        .foregroundStyle(.secondary)

                        oauthStaticClientCreateForm

                        if let cid = viewModel.latestOAuthClientID, let secret = viewModel.latestOAuthClientSecret {
                            oauthOneTimeCredentialsBanner(clientID: cid, clientSecret: secret)
                        }

                        if !clients.isEmpty {
                            let names = clients.prefix(4).map(\.name).joined(separator: ", ")
                            let suffix = clients.count > 4 ? " +\(clients.count - 4)" : ""
                            HStack(spacing: 10) {
                                Image(systemName: "app.connected.to.app.below.fill")
                                    .font(.system(size: 12.5))
                                    .foregroundStyle(CBColor.info)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(L10n.format(
                                        "desktop.oauth.managed_in_connected_apps",
                                        fallback: "%d OAuth app(s) registered (%@)",
                                        clients.count,
                                        names + suffix
                                    ))
                                    .font(.system(size: 12, weight: .medium))
                                    .lineLimit(1)
                                    Text(L10n.text(
                                        "desktop.oauth.managed_in_connected_apps_hint",
                                        fallback: "View live status, copy Client IDs, or revoke access in the Connected Apps tab."
                                    ))
                                    .font(.system(size: 11))
                                    .foregroundStyle(.secondary)
                                }
                                Spacer(minLength: 8)
                                Button {
                                    withAnimation(.easeOut(duration: 0.14)) {
                                        viewModel.selectedConnectionsTab = .connectedApps
                                    }
                                } label: {
                                    Label(
                                        L10n.text("desktop.hub.embedded.view_connected_apps", fallback: "Open Connected Apps"),
                                        systemImage: "arrow.right.circle"
                                    )
                                    .font(.system(size: 11.5))
                                }
                                .cbSecondaryButton()
                                .controlSize(.small)
                            }
                            .padding(.horizontal, 11)
                            .padding(.vertical, 9)
                            .background(
                                RoundedRectangle(cornerRadius: 8, style: .continuous)
                                    .fill(CBColor.surfaceRecessed)
                            )
                        }
                    }
                }
            }
        }
    }

    private var oauthStaticClientCreateForm: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 8) {
                oauthClientNameField.frame(width: 120)
                oauthClientNoteField.frame(width: 165)
                oauthRedirectURIField.frame(minWidth: 220)
                oauthGenerateClientButton.fixedSize(horizontal: true, vertical: false)
            }

            VStack(alignment: .leading, spacing: 8) {
                HStack(spacing: 8) {
                    oauthClientNameField
                    oauthClientNoteField
                }
                HStack(spacing: 8) {
                    oauthRedirectURIField
                    oauthGenerateClientButton.fixedSize(horizontal: true, vertical: false)
                }
            }
        }
    }

    private var oauthClientNameField: some View {
        TextField(
            text: $viewModel.oauthClientNameInput,
            prompt: Text(verbatim: "Gemini Web")
        ) { EmptyView() }
        .labelsHidden()
        .textFieldStyle(.roundedBorder)
        .font(.system(size: 12))
    }

    private var oauthClientNoteField: some View {
        TextField(
            text: $viewModel.oauthClientNoteInput,
            prompt: Text(L10n.text("desktop.oauth.note_placeholder", fallback: "Account note (optional, e.g. Work)"))
        ) { EmptyView() }
        .labelsHidden()
        .textFieldStyle(.roundedBorder)
        .font(.system(size: 12))
    }

    private var oauthRedirectURIField: some View {
        TextField(
            text: $viewModel.oauthRedirectURIInput,
            prompt: Text(L10n.text("desktop.oauth.redirect_placeholder", fallback: "Paste Redirect URI from Gemini (https://…)"))
        ) { EmptyView() }
        .labelsHidden()
        .textFieldStyle(.roundedBorder)
        .font(.system(size: 12, design: .monospaced))
    }

    private var oauthGenerateClientButton: some View {
        Button {
            viewModel.createOAuthStaticClient()
        } label: {
            if viewModel.oauthBusy {
                ProgressView().controlSize(.small)
            } else {
                Text(L10n.text("desktop.oauth.generate_client", fallback: "Generate Client"))
            }
        }
        .cbSecondaryButton()
        .disabled(viewModel.oauthBusy)
    }

    private var exportQuickBarButtons: some View {
        HStack(spacing: 8) {
            Button {
                viewModel.exportClientPackageWithSavePanel(kind: .geminiSkillsDir)
            } label: {
                if viewModel.pluginExportBusyKind == .geminiSkillsDir {
                    ProgressView().controlSize(.small)
                } else {
                    Label(
                        L10n.text("desktop.export.gemini.export_dir_short_btn", fallback: "Export Gemini Skill Folder"),
                        systemImage: "folder.badge.plus"
                    )
                }
            }
            .cbSecondaryButton()
            .controlSize(.small)
            .disabled(viewModel.pluginExportBusyKind != nil || !viewModel.overview.connected)

            Button {
                viewModel.selectedConnectionsTab = .pluginsSkills
            } label: {
                Label(
                    L10n.text("desktop.export.open_tab_btn", fallback: "Plugins & Skills…"),
                    systemImage: "chevron.right"
                )
            }
            .cbSecondaryButton()
            .controlSize(.small)
        }
    }

    private func oauthOneTimeCredentialsBanner(clientID: String, clientSecret: String) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                Image(systemName: "key.fill")
                    .foregroundStyle(CBColor.warning)
                Text(L10n.text("desktop.oauth.one_time_credentials", fallback: "Client Credentials (Secret Shown Once)"))
                    .font(.system(size: 11.5, weight: .semibold))
                Spacer(minLength: 8)
                Button {
                    viewModel.dismissLatestOAuthClientCredentials()
                } label: {
                    Label(
                        L10n.text("desktop.credentials.confirm_hide", fallback: "I've Saved It"),
                        systemImage: "checkmark.circle.fill"
                    )
                    .font(.system(size: 11, weight: .medium))
                }
                .cbPrimaryButton()
                .controlSize(.small)
            }
            CBWrapLayout(spacing: 8, lineSpacing: 6) {
                CBCopyableChip(
                    L10n.text("desktop.oauth.client_id", fallback: "Client ID"),
                    value: clientID,
                    maxWidth: 260
                )
                CBCopyableChip(
                    L10n.text("desktop.oauth.client_secret", fallback: "Client Secret"),
                    value: clientSecret,
                    maxWidth: 300
                )
            }
        }
        .padding(10)
        .background(
            RoundedRectangle(cornerRadius: 8, style: .continuous)
                .fill(CBColor.warning.opacity(0.09))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 8, style: .continuous)
                .strokeBorder(CBColor.warning.opacity(0.28), lineWidth: 0.75)
        )
    }

    // MARK: Tab 2 — Connected Apps (Unified Deduplicated Live + OAuth + Tunnel View)

    @ViewBuilder
    private var connectedAppsTabContent: some View {
        let running = viewModel.embeddedHubStatus?.running == true
        let oauthActive = running && viewModel.embeddedHubStatus?.oauth_enabled == true
        let apps = viewModel.unifiedConnectedApps
        let liveCount = apps.filter { $0.state == .live }.count

        if let fb = viewModel.oauthFeedback {
            InlineStatusBanner(text: fb, isError: viewModel.oauthFeedbackIsError) {
                viewModel.oauthFeedback = nil
            }
        }

        CBCard(
            title: L10n.text("desktop.hub.embedded.connected_apps", fallback: "Connected Apps"),
            subtitle: L10n.text(
                "desktop.hub.embedded.connected_subtitle",
                fallback: "All AI apps connected or paired with this Mac (live HTTP/SSE sessions, authorized OAuth 2.1 apps like Muse & Gemini Web, and active OpenAI Tunnel). Add account notes to distinguish multiple accounts."
            ),
            icon: "app.connected.to.app.below.fill",
            iconTint: liveCount > 0 ? CBColor.positive : CBColor.info
        ) {
            HStack(spacing: 8) {
                CBStatusBadge(
                    text: liveCount > 0
                        ? L10n.format("desktop.hub.embedded.connected_count", fallback: "%d live", liveCount)
                        : (!apps.isEmpty
                            ? L10n.format("desktop.hub.embedded.paired_count", fallback: "%d paired", apps.count)
                            : (!running
                                ? L10n.text("desktop.hub.embedded.stopped", fallback: "Stopped")
                                : L10n.text("desktop.hub.embedded.connected_none", fallback: "No connected apps"))),
                    tint: liveCount > 0 ? CBColor.positive : (!apps.isEmpty ? CBColor.info : CBColor.neutral),
                    compact: true
                )
                Button {
                    if oauthActive {
                        withAnimation(.easeOut(duration: 0.16)) {
                            showAddAccountForm.toggle()
                        }
                    } else {
                        withAnimation(.easeOut(duration: 0.14)) {
                            viewModel.selectedConnectionsTab = .embeddedHTTP
                        }
                    }
                } label: {
                    Label(
                        L10n.text("desktop.connected_apps.add_account", fallback: "Add Account"),
                        systemImage: showAddAccountForm ? "chevron.up" : "plus"
                    )
                    .font(.system(size: 11.5, weight: .medium))
                }
                .cbSecondaryButton()
                .controlSize(.small)
                .help(L10n.text("desktop.connected_apps.add_account_help", fallback: "Connect another account (e.g. a second Gemini Web or Muse account)"))

                Button {
                    viewModel.refreshEmbeddedHub()
                    viewModel.refreshOverview()
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 11.5))
                }
                .cbIconGlassButton()
                .controlSize(.small)
                .disabled(viewModel.embeddedHubLoading)
                .accessibilityLabel(L10n.text("common.refresh", fallback: "Refresh"))
                .help(L10n.text("common.refresh", fallback: "Refresh"))
            }
        } content: {
            VStack(alignment: .leading, spacing: 10) {
                if oauthActive && (showAddAccountForm || viewModel.latestOAuthClientID != nil) {
                    VStack(alignment: .leading, spacing: 8) {
                        HStack(spacing: 6) {
                            Image(systemName: "person.badge.plus")
                                .font(.system(size: 12, weight: .semibold))
                                .foregroundStyle(CBColor.info)
                            Text(L10n.text("desktop.connected_apps.add_account_title", fallback: "Connect Another Account (Multi-Account OAuth)"))
                                .font(.system(size: 12, weight: .semibold))
                            Spacer()
                            if showAddAccountForm {
                                Button {
                                    withAnimation(.easeOut(duration: 0.14)) {
                                        showAddAccountForm = false
                                    }
                                } label: {
                                    Image(systemName: "xmark")
                                        .font(.system(size: 10, weight: .semibold))
                                        .foregroundStyle(.secondary)
                                }
                                .buttonStyle(.plain)
                            }
                        }
                        Text(L10n.text(
                            "desktop.connected_apps.add_account_desc",
                            fallback: "Generate a separate Client ID & Secret with an account note for static OAuth apps (e.g. multiple Gemini Web accounts). DCR apps like Muse register a new client automatically when connected from another account — then click Note to label it."
                        ))
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)

                        oauthStaticClientCreateForm

                        if let cid = viewModel.latestOAuthClientID, let secret = viewModel.latestOAuthClientSecret {
                            oauthOneTimeCredentialsBanner(clientID: cid, clientSecret: secret)
                        }
                    }
                    .padding(11)
                    .background(
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .fill(CBColor.surfaceRecessed)
                    )
                    .overlay(
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .strokeBorder(CBColor.info.opacity(0.22), lineWidth: 0.75)
                    )
                }

                if !running {
                    HStack(spacing: 10) {
                        Image(systemName: "server.rack")
                            .font(.system(size: 14))
                            .foregroundStyle(.secondary)
                        Text(L10n.text(
                            "desktop.connections.embedded_stopped_hint",
                            fallback: "Disabled by default so no local HTTP listener is exposed until you enable it below."
                        ))
                        .font(.system(size: 12))
                        .foregroundStyle(.secondary)
                        Spacer(minLength: 8)
                        Button(L10n.text("desktop.hub.embedded.enable_http_btn", fallback: "Configure HTTP MCP")) {
                            withAnimation(.easeOut(duration: 0.14)) {
                                viewModel.selectedConnectionsTab = .embeddedHTTP
                            }
                        }
                        .cbPrimaryButton()
                        .controlSize(.small)
                    }
                    .padding(12)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(CBColor.surfaceRecessed))
                }

                if apps.isEmpty && running {
                    HStack(spacing: 9) {
                        Image(systemName: "sparkle.magnifyingglass")
                            .font(.system(size: 13))
                            .foregroundStyle(.tertiary)
                        Text(L10n.text(
                            "desktop.hub.embedded.connected_empty_hint",
                            fallback: "Apps that connect over /mcp, /sse, or OAuth 2.1 (Muse, Gemini, ChatGPT, Claude, Cursor, etc.) will appear here automatically."
                        ))
                        .font(.system(size: 11.5))
                        .foregroundStyle(.secondary)
                    }
                    .padding(12)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(CBColor.surfaceRecessed))
                } else if !apps.isEmpty {
                    VStack(spacing: 8) {
                        ForEach(apps) { app in
                            UnifiedConnectedAppRow(
                                app: app,
                                actionDisabled: viewModel.oauthBusy,
                                onEditNote: {
                                    viewModel.promptAndEditConnectedAppNote(app)
                                },
                                onViewLogs: {
                                    viewModel.openActivityFilteredByApp(viewModel.filterKey(for: app))
                                },
                                onRevokeOAuth: { clientID in
                                    viewModel.deleteOAuthClient(clientID)
                                },
                                onOpenTunnel: {
                                    withAnimation(.easeOut(duration: 0.14)) {
                                        viewModel.selectedConnectionsTab = .openaiTunnel
                                    }
                                }
                            )
                        }
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func oauthCredentialsRows(hasPassword: Bool) -> some View {
        CBFormRow(
            L10n.text("desktop.oauth.username", fallback: "Login Username"),
            subtitle: L10n.text("desktop.oauth.username_hint", fallback: "Entered on the browser authorization page when connecting Gemini or ChatGPT.")
        ) {
            TextField(
                text: Binding(
                    get: { viewModel.embeddedOAuthUsernameInput },
                    set: {
                        viewModel.embeddedOAuthUsernameInput = $0
                        viewModel.embeddedFormDirty = true
                    }
                ),
                prompt: Text(verbatim: "admin")
            ) { EmptyView() }
            .labelsHidden()
            .textFieldStyle(.roundedBorder)
            .font(.system(size: 12, design: .monospaced))
            .frame(width: 240)
        }

        CBFormRow(
            L10n.text("desktop.oauth.password", fallback: "Login Password"),
            subtitle: hasPassword
                ? L10n.text("desktop.oauth.password_saved_hint", fallback: "Password bcrypt hash is saved in local 0600 file. Leave blank to keep it, or enter a new password to change.")
                : L10n.text("desktop.oauth.password_empty_hint", fallback: "Only the bcrypt hash is persisted locally (0600); never stored in plaintext."),
            showDivider: false
        ) {
            SecureField(
                text: $viewModel.embeddedOAuthPasswordInput,
                prompt: Text(
                    hasPassword
                        ? L10n.text("desktop.oauth.password_placeholder_saved", fallback: "Saved (type to change)")
                        : L10n.text("desktop.oauth.password_placeholder", fallback: "At least 4 characters")
                )
            ) { EmptyView() }
            .labelsHidden()
            .textFieldStyle(.roundedBorder)
            .font(.system(size: 12, design: .monospaced))
            .frame(width: 240)
        }
    }

}

private struct UnifiedConnectedAppRow: View {
    @Environment(\.colorSchemeContrast) private var contrast
    let app: UnifiedConnectedApp
    let actionDisabled: Bool
    let onEditNote: () -> Void
    let onViewLogs: () -> Void
    let onRevokeOAuth: (String) -> Void
    let onOpenTunnel: () -> Void
    @State private var isHovered = false

    var body: some View {
        CBAdaptiveSplitRow(minLeadingWidth: 260, spacing: CBSpacing.md + 2, verticalSpacing: CBSpacing.md, verticalAlignment: .center) {
            appInfoBlock
                .frame(maxWidth: .infinity, alignment: .leading)
            appActionButtons
        }
        .padding(.horizontal, CBSpacing.lg)
        .padding(.vertical, 10)
        .background(
            RoundedRectangle(cornerRadius: CBRadius.md, style: .continuous)
                .fill(isHovered ? CBColor.hoverFill : CBColor.surfaceRecessed)
        )
        .overlay(
            RoundedRectangle(cornerRadius: CBRadius.md, style: .continuous)
                .strokeBorder(
                    isHovered ? CBColor.strongBorder(contrast: contrast) : CBColor.hairline(contrast: contrast),
                    lineWidth: contrast == .increased ? 1 : 0.65
                )
        )
        .cbHover($isHovered)
        .contextMenu {
            Button(action: onEditNote) {
                Label(
                    app.accountNote?.isEmpty == false
                        ? L10n.text("desktop.connected_apps.note.edit_help", fallback: "Edit Account Note…")
                        : L10n.text("desktop.connected_apps.note.add_btn", fallback: "Add Note"),
                    systemImage: "tag"
                )
            }
            Button(action: onViewLogs) {
                Label(L10n.text("desktop.hub.embedded.view_logs_btn", fallback: "Logs"), systemImage: "text.alignleft")
            }
            if let oauth = app.oauthClient {
                Button {
                    let pb = NSPasteboard.general
                    pb.clearContents()
                    pb.setString(oauth.client_id, forType: .string)
                } label: {
                    Label(L10n.text("desktop.oauth.copy_client_id", fallback: "Copy Client ID"), systemImage: "doc.on.doc")
                }
                Divider()
                Button(role: .destructive) {
                    onRevokeOAuth(oauth.client_id)
                } label: {
                    Label(L10n.text("desktop.oauth.revoke", fallback: "Revoke"), systemImage: "trash")
                }
            }
        }
    }

    private var appInfoBlock: some View {
        HStack(alignment: .top, spacing: CBSpacing.md + 2) {
            CBIconBadge(
                systemName: app.appearance.symbolName,
                tint: app.appearance.tintColor,
                size: 30,
                symbolSize: 13
            )

            VStack(alignment: .leading, spacing: CBSpacing.xs + 1) {
                // Row 1: Identity + account note + version + primary state badge
                CBWrapLayout(spacing: CBSpacing.sm, lineSpacing: CBSpacing.xs) {
                    Text(app.displayName)
                        .font(.system(size: 13, weight: .semibold))
                        .lineLimit(1)

                    if let note = app.accountNote, !note.isEmpty {
                        Button(action: onEditNote) {
                            HStack(spacing: 3.5) {
                                Image(systemName: "tag.fill")
                                    .font(.system(size: 9, weight: .semibold))
                                Text(note)
                                    .font(.system(size: 11, weight: .semibold))
                                    .lineLimit(1)
                            }
                            .foregroundStyle(app.appearance.tintColor)
                            .padding(.horizontal, 7)
                            .padding(.vertical, 2)
                            .background(
                                Capsule(style: .continuous)
                                    .fill(app.appearance.tintColor.opacity(0.14))
                            )
                        }
                        .buttonStyle(.plain)
                        .disabled(actionDisabled)
                        .help(L10n.text("desktop.connected_apps.note.edit_help", fallback: "Edit account note"))
                    }

                    if let ver = app.liveClient?.client_version, !ver.isEmpty {
                        Text("v\(ver)")
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }

                    CBStatusBadge(
                        text: stateBadgeTitle,
                        tint: stateBadgeTint,
                        compact: true
                    )
                }

                // Row 2: Transport / Auth metadata + activity stats + copyable ID
                CBWrapLayout(spacing: CBSpacing.sm + 2, lineSpacing: CBSpacing.xs) {
                    if app.isOpenAITunnel {
                        Text(L10n.text("desktop.connections.tab.tunnel", fallback: "OpenAI Tunnel"))
                            .font(.system(size: 11, weight: .medium))
                            .foregroundStyle(CBColor.positive)
                        Text("·")
                            .foregroundStyle(.tertiary)
                        Text(L10n.text("desktop.overview.channel_tunnel_hint", fallback: "Direct ChatGPT cloud bridge"))
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                    } else {
                        if let live = app.liveClient {
                            Text(live.transport == "sse" ? "SSE" : "HTTP")
                                .font(.system(size: 11, weight: .medium, design: .monospaced))
                                .foregroundStyle(live.transport == "sse" ? CBColor.warning : CBColor.info)
                        }
                        if let oauth = app.oauthClient {
                            Text(oauth.kind == "static"
                                ? L10n.text("desktop.oauth.kind_static", fallback: "Static")
                                : "DCR")
                                .font(.system(size: 11, weight: .medium))
                                .foregroundStyle(oauth.kind == "static" ? CBColor.info : CBColor.purple)
                        } else if let live = app.liveClient, !live.auth_kind.isEmpty {
                            Text(live.auth_kind == "oauth" ? "OAuth" : "Token")
                                .font(.system(size: 11, weight: .medium))
                                .foregroundStyle(live.auth_kind == "oauth" ? CBColor.purple : .secondary)
                        }
                        if let live = app.liveClient {
                            if live.session_count > 1 {
                                Text(L10n.format("desktop.hub.embedded.sessions_count", fallback: "%d sessions", live.session_count))
                                    .font(.system(size: 11).monospacedDigit())
                                    .foregroundStyle(.secondary)
                            }
                            Text(L10n.format("desktop.hub.embedded.requests_count", fallback: "%d reqs", live.request_count))
                                .font(.system(size: 11).monospacedDigit())
                                .foregroundStyle(.secondary)
                            if let activeText = lastActiveDisplay(live.last_active_at) {
                                Text("· \(activeText)")
                                    .font(.system(size: 11))
                                    .foregroundStyle(.secondary)
                            }
                        } else if let firstURI = app.oauthClient?.redirect_uris.first, !firstURI.isEmpty {
                            Text(firstURI)
                                .font(.system(size: 11, design: .monospaced))
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                                .truncationMode(.middle)
                        }
                        if let oauth = app.oauthClient {
                            CBCopyableChip(value: oauth.client_id, maxWidth: 185)
                        }
                    }
                }
            }
        }
    }

    private var appActionButtons: some View {
        HStack(spacing: 6) {
            Button(action: onEditNote) {
                Label(
                    app.accountNote?.isEmpty == false
                        ? L10n.text("desktop.connected_apps.note.edit_btn", fallback: "Note")
                        : L10n.text("desktop.connected_apps.note.add_btn", fallback: "Add Note"),
                    systemImage: "tag"
                )
                .font(.system(size: 11))
            }
            .cbSecondaryButton()
            .controlSize(.small)
            .disabled(actionDisabled)
            .help(L10n.text("desktop.connected_apps.note.edit_help", fallback: "Edit account note"))

            Button {
                onViewLogs()
            } label: {
                Label(
                    L10n.text("desktop.hub.embedded.view_logs_btn", fallback: "Logs"),
                    systemImage: "text.alignleft"
                )
                .font(.system(size: 11))
            }
            .cbSecondaryButton()
            .controlSize(.small)

            if let oauth = app.oauthClient {
                Button(L10n.text("desktop.oauth.revoke", fallback: "Revoke"), role: .destructive) {
                    onRevokeOAuth(oauth.client_id)
                }
                .cbDestructiveButton()
                .controlSize(.small)
                .disabled(actionDisabled)
            } else if app.isOpenAITunnel {
                Button(L10n.text("desktop.hub.embedded.open_tunnel_btn", fallback: "Manage")) {
                    onOpenTunnel()
                }
                .cbSecondaryButton()
                .controlSize(.small)
            } else if let live = app.liveClient {
                Text(live.session_id)
                    .font(.system(size: 10.5, design: .monospaced))
                    .foregroundStyle(.tertiary)
                    .textSelection(.enabled)
            }
        }
    }

    private var stateBadgeTitle: String {
        switch app.state {
        case .live:
            return L10n.text("desktop.hub.embedded.state_live", fallback: "Live")
        case .authorized:
            return L10n.text("desktop.hub.embedded.state_standby", fallback: "Connected · Standby")
        case .registered:
            return L10n.text("desktop.hub.embedded.state_registered", fallback: "Registered · Pending Auth")
        }
    }

    private var stateBadgeTint: Color {
        switch app.state {
        case .live:
            return CBColor.positive
        case .authorized:
            return CBColor.info
        case .registered:
            return CBColor.neutral
        }
    }

    private func lastActiveDisplay(_ raw: String?) -> String? {
        guard let raw, let date = ApprovalDisplay.date(raw) else {
            return nil
        }
        let now = Date()
        if max(0, now.timeIntervalSince(date)) < 5 {
            return L10n.text("desktop.hub.embedded.last_active_just_now", fallback: "just now")
        }
        let rel = L10n.relativeTime(from: date, relativeTo: now)
        return L10n.format("desktop.hub.embedded.last_active_ago", fallback: "active %@", rel)
    }
}

func abbreviateHomePath(_ path: String) -> String {
    let home = HostIPCPaths.homeDirectory
    if path == home { return "~" }
    if path.hasPrefix(home + "/") {
        return "~/" + path.dropFirst(home.count + 1)
    }
    return path
}
