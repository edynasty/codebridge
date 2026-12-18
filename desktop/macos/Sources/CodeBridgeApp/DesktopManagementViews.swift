import AppKit
import CodeBridgeIPC
import SwiftUI

// MARK: - Projects Workspace Pane

struct DesktopProjectsPane: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel

    var body: some View {
        HSplitView {
            projectListColumn
                .frame(minWidth: 256, idealWidth: 296, maxWidth: 360)
            projectDetailColumn
                .frame(minWidth: 460, maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private var projectListColumn: some View {
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Text(L10n.text("projects.window.title", fallback: "My Projects"))
                    .font(.system(size: 13, weight: .semibold))
                if !viewModel.projects.isEmpty {
                    Text("\(viewModel.projects.count)")
                        .font(.system(size: 10.5, weight: .semibold, design: .rounded).monospacedDigit())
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
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
                .help(L10n.text("projects.add", fallback: "Add Project…"))
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 11)

            Divider().opacity(0.6)

            if viewModel.projects.isEmpty {
                VStack(spacing: 12) {
                    Spacer()
                    CBIconBadge(systemName: "folder.badge.plus", tint: CBColor.info, size: 42, symbolSize: 19)
                    Text(L10n.text("projects.empty", fallback: "No projects registered. Add a folder to begin."))
                        .font(.system(size: 12.5))
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                        .padding(.horizontal, 24)
                    Button(L10n.text("projects.add", fallback: "Add Project…")) {
                        viewModel.promptAndAddProject()
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                    Spacer()
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 4) {
                        ForEach(viewModel.availableProjects, id: \.project_id) { project in
                            ProjectSidebarRow(
                                project: project,
                                isAvailable: true,
                                isSelected: viewModel.selectedProject?.project_id == project.project_id,
                                onSelect: { viewModel.selectProject(project.project_id) },
                                onRemove: { viewModel.confirmAndArchiveProject(project) }
                            )
                        }

                        if !viewModel.unavailableProjects.isEmpty {
                            if !viewModel.availableProjects.isEmpty {
                                Divider()
                                    .opacity(0.6)
                                    .padding(.vertical, 6)
                            }
                            HStack(spacing: 6) {
                                Image(systemName: "folder.badge.questionmark")
                                    .font(.system(size: 10.5, weight: .medium))
                                    .foregroundStyle(.secondary)
                                Text(L10n.format(
                                    "desktop.projects.unavailable_section",
                                    fallback: "Path Unavailable (%d)",
                                    viewModel.unavailableProjects.count
                                ))
                                .font(.system(size: 11, weight: .semibold))
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                                Spacer(minLength: 4)
                                Button(role: .destructive) {
                                    viewModel.confirmAndCleanUnavailableProjects()
                                } label: {
                                    Text(L10n.text("desktop.projects.clean_unavailable", fallback: "Clean All"))
                                        .font(.system(size: 10.5, weight: .medium))
                                }
                                .buttonStyle(.borderless)
                                .disabled(viewModel.projectsLoading)
                                .help(L10n.text("desktop.projects.clean_unavailable_help", fallback: "Remove all projects whose folders no longer exist"))
                            }
                            .padding(.horizontal, 6)
                            .padding(.vertical, 4)

                            ForEach(viewModel.unavailableProjects, id: \.project_id) { project in
                                ProjectSidebarRow(
                                    project: project,
                                    isAvailable: false,
                                    isSelected: viewModel.selectedProject?.project_id == project.project_id,
                                    onSelect: { viewModel.selectProject(project.project_id) },
                                    onRemove: { viewModel.confirmAndArchiveProject(project) }
                                )
                            }
                        }
                    }
                    .padding(10)
                }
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
                    let isAvailable = DesktopWorkspaceViewModel.isProjectAvailable(project)
                    HStack(alignment: .center, spacing: 14) {
                        CBIconBadge(
                            systemName: isAvailable ? "folder.fill" : "folder.badge.questionmark",
                            tint: isAvailable ? CBColor.info : CBColor.neutral,
                            size: 38,
                            symbolSize: 17
                        )
                        VStack(alignment: .leading, spacing: 4) {
                            HStack(spacing: 8) {
                                Text(project.name)
                                    .font(.system(size: 20, weight: .semibold))
                                    .foregroundStyle(isAvailable ? .primary : .secondary)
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
                            .buttonStyle(.bordered)
                            .controlSize(.small)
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
                                    Button {
                                        viewModel.revealInFinder(root.path)
                                    } label: {
                                        Label(L10n.text("desktop.projects.reveal", fallback: "Reveal"), systemImage: "arrow.up.forward.square")
                                            .font(.system(size: 11.5))
                                    }
                                    .buttonStyle(.bordered)
                                    .controlSize(.small)
                                    .disabled(!root.available)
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
                        .buttonStyle(.bordered)
                        .controlSize(.small)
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
                                            .buttonStyle(.bordered)
                                            .controlSize(.small)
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
    }
}

private struct ProjectSidebarRow: View {
    let project: ProjectRecord
    let isAvailable: Bool
    let isSelected: Bool
    let onSelect: () -> Void
    let onRemove: () -> Void
    @State private var isHovered = false

    var body: some View {
        HStack(spacing: 6) {
            Button(action: onSelect) {
                HStack(spacing: 10) {
                    CBIconBadge(
                        systemName: isAvailable ? "folder.fill" : "folder.badge.questionmark",
                        tint: isAvailable ? CBColor.info : CBColor.neutral,
                        size: 26,
                        symbolSize: 12,
                        style: isSelected ? .solid : .tinted
                    )
                    .opacity(isAvailable ? 1.0 : 0.72)

                    VStack(alignment: .leading, spacing: 2) {
                        Text(project.name)
                            .font(.system(size: 12.5, weight: isSelected ? .semibold : .medium))
                            .foregroundStyle(isAvailable ? .primary : .secondary)
                            .lineLimit(1)

                        if isAvailable {
                            if let root = project.roots.first?.path {
                                Text(abbreviateHomePath(root))
                                    .font(.system(size: 10.5, design: .monospaced))
                                    .foregroundStyle(.secondary)
                                    .lineLimit(1)
                                    .truncationMode(.middle)
                            }
                        } else {
                            if let root = project.roots.first?.path {
                                Text(abbreviateHomePath(root))
                                    .font(.system(size: 10, design: .monospaced))
                                    .foregroundStyle(.tertiary)
                                    .strikethrough(true, color: .secondary.opacity(0.45))
                                    .lineLimit(1)
                                    .truncationMode(.middle)
                            }
                            Text(L10n.text("desktop.projects.unavailable_delete_hint", fallback: "Folder missing · Recommend removing"))
                                .font(.system(size: 10, weight: .medium))
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                        }
                    }
                    Spacer(minLength: 2)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if !isAvailable || isHovered {
                Button(role: .destructive, action: onRemove) {
                    Image(systemName: "trash")
                        .font(.system(size: 11))
                        .foregroundStyle(!isAvailable ? CBColor.danger.opacity(isHovered ? 0.95 : 0.72) : .secondary)
                        .frame(width: 22, height: 22)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(L10n.text("projects.archive", fallback: "Remove Registration…"))
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .background(
            RoundedRectangle(cornerRadius: 8, style: .continuous)
                .fill(
                    isSelected
                        ? CBColor.selectedFill
                        : (isHovered
                            ? CBColor.hoverFill
                            : (isAvailable ? Color.clear : Color.primary.opacity(0.025)))
                )
        )
        .opacity(isAvailable ? 1.0 : (isSelected || isHovered ? 0.95 : 0.78))
        .onHover { hovering in
            withAnimation(.easeOut(duration: 0.1)) {
                isHovered = hovering
            }
        }
        .contextMenu {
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
            VStack(alignment: .leading, spacing: 20) {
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

                // 0. Quick Shared Remote AI Authorization (`remote:all`)
                sharedAllRemoteQuickCard

                // 1. Target Endpoint / Principal Selector
                if !viewModel.principals.isEmpty {
                    endpointSelectorCard
                }

                // 2. macOS Privacy (TCC) 3-Column Strip
                tccPrivacyStrip

                // 3. Files & Shell 2-Column Capability Grid
                HStack(alignment: .top, spacing: 16) {
                    filesCapabilityCard
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                    shellCapabilityCard
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
                .fixedSize(horizontal: false, vertical: true)

                // 4. Desktop Access & Active Control Sessions
                desktopCapabilityCard

                // 5. Browser Grants & Pending Approvals Bar
                approvalsAndBrowserCard
            }
            .modifier(CBAdaptiveCanvasModifier(maxWidth: 1360, horizontalPadding: 28, verticalPadding: 22))
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
    }

    private var sharedAllRemoteQuickCard: some View {
        let hasFiles = viewModel.sharedRemoteFilesGrant != nil
        let hasShell = viewModel.sharedRemoteShellGrant != nil
        let hasDesktop = viewModel.sharedRemoteComputerGrant != nil
        let allReady = hasFiles && hasShell && hasDesktop
        return CBCard(
            title: L10n.text("desktop.perm.remote_all.title", fallback: "Unified Remote AI Authorization (ChatGPT / Gemini / Muse / HTTP MCP)"),
            subtitle: L10n.text(
                "desktop.perm.remote_all.subtitle",
                fallback: "Authorize once on the shared remote:all principal so Gemini, Muse, ChatGPT, and Hub endpoints all work without hitting native_files_grant_required."
            ),
            icon: "checkmark.shield.fill",
            iconTint: allReady ? CBColor.positive : CBColor.info,
            padding: 15
        ) {
            CBStatusBadge(
                text: allReady
                    ? L10n.text("desktop.perm.remote_all.ready", fallback: "All Remote Ready")
                    : L10n.text("desktop.perm.remote_all.partial", fallback: "Quick Setup"),
                tint: allReady ? CBColor.positive : CBColor.info,
                compact: true
            )
        } content: {
            HStack(spacing: 10) {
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

                Spacer(minLength: 8)

                if viewModel.selectedPrincipal?.principal_id != DesktopWorkspaceViewModel.sharedAllRemotePrincipalID {
                    Button(L10n.text("desktop.perm.remote_all.manage", fallback: "Manage Shared")) {
                        viewModel.selectSharedAllRemotePrincipal()
                    }
                    .buttonStyle(.bordered)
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
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                    .disabled(viewModel.permissionsLoading)
                }
            }
        }
    }

    private func sharedCapabilityPill(icon: String, label: String, active: Bool) -> some View {
        HStack(spacing: 5) {
            Image(systemName: active ? "checkmark.circle.fill" : icon)
                .font(.system(size: 11))
                .foregroundStyle(active ? CBColor.positive : .secondary)
            Text(label)
                .font(.system(size: 11.5, weight: .medium))
                .foregroundStyle(active ? .primary : .secondary)
        }
        .padding(.horizontal, 9)
        .padding(.vertical, 4.5)
        .background(
            RoundedRectangle(cornerRadius: 7, style: .continuous)
                .fill(active ? CBColor.positive.opacity(0.11) : CBColor.surfaceRecessed)
        )
        .overlay(
            RoundedRectangle(cornerRadius: 7, style: .continuous)
                .strokeBorder(active ? CBColor.positive.opacity(0.28) : Color.clear, lineWidth: 0.7)
        )
    }

    private var endpointSelectorCard: some View {
        CBCard(
            title: L10n.text("desktop.perm.principal_section", fallback: "Authorized Endpoint"),
            subtitle: L10n.text(
                "desktop.perm.principal_footer",
                fallback: "Files, Shell, and Desktop authorizations are isolated per endpoint (Tunnel, Universal Hub, Embedded HTTP, or Local MCP)."
            ),
            icon: "person.badge.key",
            iconTint: CBColor.purple,
            padding: 15
        ) {
            HStack(spacing: 12) {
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
                .labelsHidden()
                .frame(maxWidth: 340)

                Spacer(minLength: 8)

                if let selected = viewModel.selectedPrincipal {
                    CBCopyableChip(
                        L10n.text("desktop.perm.principal_id", fallback: "ID"),
                        value: selected.principal_id
                    )
                }
            }
        }
    }

    private var tccPrivacyStrip: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Text(L10n.text("desktop.permissions.tcc_section", fallback: "macOS Privacy & Security (TCC)"))
                    .font(.system(size: 12.5, weight: .semibold))
                    .foregroundStyle(.secondary)
                Spacer()
                Text(L10n.text("desktop.permissions.tcc_hint", fallback: "Belongs to CodeBridge.app only — never codebridged"))
                    .font(.system(size: 11))
                    .foregroundStyle(.tertiary)
            }

            HStack(spacing: 12) {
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
        return CBInteractiveTile(accentTint: tint) {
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
                    .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(CBColor.surfaceRecessed))
                }

                Spacer(minLength: 0)

                HStack {
                    Spacer()
                    if viewModel.liveFilesGrant != nil {
                        Button(L10n.text("files.revoke", fallback: "Revoke Files Access"), role: .destructive) {
                            viewModel.confirmAndRevokeFilesAccess()
                        }
                        .buttonStyle(.bordered)
                        .disabled(viewModel.permissionsLoading)
                    } else {
                        Button(L10n.text("desktop.perm.grant_files", fallback: "Grant Folder Access…")) {
                            viewModel.promptAndGrantFilesAccess()
                        }
                        .buttonStyle(.borderedProminent)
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
                    .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(CBColor.surfaceRecessed))
                }

                Spacer(minLength: 0)

                HStack {
                    Spacer()
                    if viewModel.liveShellGrant != nil {
                        Button(L10n.text("shell.revoke.active", fallback: "Revoke and Stop Active Commands"), role: .destructive) {
                            viewModel.confirmAndRevokeShellAccess()
                        }
                        .buttonStyle(.bordered)
                        .disabled(viewModel.permissionsLoading)
                    } else {
                        Button(L10n.text("shell.enable", fallback: "Allow Full User Shell")) {
                            viewModel.confirmAndGrantShellAccess()
                        }
                        .buttonStyle(.borderedProminent)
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
                    .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(CBColor.surfaceRecessed))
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
                                    .buttonStyle(.bordered)
                                    .controlSize(.small)
                                }
                            }
                            .padding(.horizontal, 11)
                            .padding(.vertical, 8)
                            .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(CBColor.surfaceRecessed))
                        }
                    }
                }

                HStack(spacing: 8) {
                    if !viewModel.computerSessionSnapshots.isEmpty {
                        Button(L10n.text("desktop.stop", fallback: "Stop Agent Control"), role: .destructive) {
                            viewModel.emergencyStopComputer()
                        }
                        .buttonStyle(.bordered)
                    }
                    Spacer()
                    if viewModel.liveComputerGrant != nil {
                        Button(L10n.text("desktop.revoke", fallback: "Revoke Desktop Access"), role: .destructive) {
                            viewModel.revokeComputerAccess()
                        }
                        .buttonStyle(.bordered)
                        .disabled(viewModel.permissionsLoading)
                    } else {
                        Button(L10n.text("desktop.allow.observe", fallback: "Allow Screen Viewing")) {
                            viewModel.confirmAndGrantComputerAccess(input: false)
                        }
                        .buttonStyle(.bordered)
                        .disabled(viewModel.permissionsLoading)

                        Button(L10n.text("desktop.allow.control", fallback: "Allow Viewing & Control")) {
                            viewModel.confirmAndGrantComputerAccess(input: true)
                        }
                        .buttonStyle(.borderedProminent)
                        .disabled(viewModel.permissionsLoading)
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
                .buttonStyle(.bordered)

                Button {
                    viewModel.onOpenCompletionInbox?()
                } label: {
                    Label(L10n.text("desktop.perm.completed_inbox", fallback: "Completed Tasks Inbox…"), systemImage: "tray.full")
                }
                .buttonStyle(.bordered)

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
                    )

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
                .buttonStyle(.bordered)
                .controlSize(.small)
                .disabled(viewModel.embeddedHubLoading || viewModel.embeddedHubApplying)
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
                            .buttonStyle(.bordered)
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
                        .buttonStyle(.bordered)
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
                .buttonStyle(.borderedProminent)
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

        // Card 2: Server Configuration
        CBCard(
            title: L10n.text("desktop.connections.config_title", fallback: "Server Configuration"),
            icon: "slider.horizontal.3",
            iconTint: CBColor.info
        ) {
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

                Divider().opacity(0.6).padding(.vertical, 8)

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
                    .buttonStyle(.borderedProminent)
                    .disabled(viewModel.embeddedHubApplying)
                }
            }
        }

        // Card 3: Cloudflare Tunnel (Public HTTPS)
        cloudflareTunnelCard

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
                        Picker("", selection: Binding(
                            get: { viewModel.embeddedTokenScopeInput },
                            set: { viewModel.setEmbeddedTokenScope($0) }
                        )) {
                            Text(L10n.text("desktop.hub.embedded.scope_local", fallback: "Local Machine (local_mcp)"))
                                .tag("local_mcp")
                            Text(L10n.text("desktop.hub.embedded.scope_remote", fallback: "Remote / Multi-PC (remote_ai)"))
                                .tag("remote_ai")
                        }
                        .labelsHidden()
                        .frame(width: 220)

                        Button(L10n.text("desktop.hub.embedded.rotate_token", fallback: "Rotate Bearer Token")) {
                            viewModel.rotateEmbeddedLocalToken()
                        }
                        .buttonStyle(.bordered)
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
                        .buttonStyle(.bordered)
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
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .disabled(viewModel.hubLinkApplying || viewModel.isReconnectingTarget("hub_link"))
                }
                Button {
                    viewModel.refreshHubLink(silent: false)
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 11.5))
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
                .disabled(viewModel.hubLinkLoading || viewModel.hubLinkApplying)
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
                        .buttonStyle(.bordered)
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
                    .buttonStyle(.borderedProminent)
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
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .disabled(viewModel.tunnelApplying || viewModel.isReconnectingTarget("tunnel"))
                }
                Button {
                    viewModel.refreshTunnel(silent: false)
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 11.5))
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
                .disabled(viewModel.tunnelLoading || viewModel.tunnelApplying)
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
                    .buttonStyle(.borderedProminent)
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
                .buttonStyle(.borderedProminent)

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
                .buttonStyle(.bordered)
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
                        .buttonStyle(.bordered)
                        .fixedSize(horizontal: true, vertical: false)

                        Spacer(minLength: 8)

                        Button(L10n.text("desktop.connections.uninstall_service", fallback: "Uninstall"), role: .destructive) {
                            viewModel.uninstallBackgroundService()
                        }
                        .buttonStyle(.bordered)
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
                        .buttonStyle(.borderedProminent)
                        .disabled(viewModel.serviceActionBusy)
                        .fixedSize(horizontal: true, vertical: false)
                    }

                    CBWrapLayout(spacing: 8, lineSpacing: 8) {
                        Button {
                            viewModel.revealInFinder(HostIPCPaths.applicationSupportDirectory + "/logs")
                        } label: {
                            Label(L10n.text("desktop.connections.open_logs", fallback: "Open Logs Folder"), systemImage: "folder")
                        }
                        .buttonStyle(.bordered)

                        Button(L10n.text("desktop.connections.uninstall_service", fallback: "Uninstall"), role: .destructive) {
                            viewModel.uninstallBackgroundService()
                        }
                        .buttonStyle(.bordered)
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
                        )
                    } label: {
                        Label(L10n.text("desktop.projects.reveal", fallback: "Reveal"), systemImage: "folder")
                    }
                    .buttonStyle(.bordered)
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
                .buttonStyle(.borderedProminent)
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
                .buttonStyle(.bordered)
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
                    .buttonStyle(.borderedProminent)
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
                    .buttonStyle(.bordered)
                    .disabled(viewModel.pluginExportBusyKind != nil || !viewModel.overview.connected)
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

    @ViewBuilder
    private var cloudflareTunnelCard: some View {
        let cfStatus = viewModel.cfTunnelStatus
        let cfState = cfStatus?.state ?? "stopped"
        let cfEnabled = cfStatus?.enabled ?? false

        CBCard(
            title: L10n.text("desktop.cf.heading", fallback: "Cloudflare Tunnel (Public HTTPS)"),
            subtitle: L10n.text(
                "desktop.cf.subtitle",
                fallback: "Expose the local HTTP MCP server over HTTPS via cloudflared without a public IP or port forwarding."
            ),
            icon: "cloud.bolt.fill",
            iconTint: CBColor.teal
        ) {
            CBWrapLayout(spacing: 8, lineSpacing: 6) {
                CBStatusBadge(
                    text: localizedCloudflareState(cfState),
                    tint: cloudflareStateTint(cfState)
                )
                Button {
                    viewModel.probeCloudflareLatency()
                } label: {
                    if viewModel.cfLatencyProbing {
                        HStack(spacing: 5) {
                            ProgressView().controlSize(.small)
                            Text(L10n.text("desktop.cf.latency.testing", fallback: "Testing…"))
                                .font(.system(size: 11.5))
                        }
                    } else {
                        Label(
                            L10n.text("desktop.cf.latency.button", fallback: "Test Latency"),
                            systemImage: "gauge.with.needle"
                        )
                        .font(.system(size: 11.5))
                    }
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
                .disabled(viewModel.cfLatencyProbing || viewModel.cfTunnelApplying || viewModel.probeableCloudflarePublicURL == nil)
                .help(L10n.text("desktop.cf.latency.help", fallback: "Measure local origin and public Cloudflare HTTPS /healthz round-trip latency (cold TLS + warm keep-alive)"))
                if cfEnabled {
                    Button {
                        viewModel.reconnectChannels(targets: ["cloudflare"], reason: "manual")
                    } label: {
                        if viewModel.isReconnectingTarget("cloudflare") {
                            ProgressView().controlSize(.small)
                        } else {
                            Label(
                                L10n.text("desktop.reconnect.button", fallback: "Reconnect"),
                                systemImage: "arrow.triangle.2.circlepath"
                            )
                            .font(.system(size: 11.5))
                        }
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .disabled(viewModel.cfTunnelApplying || viewModel.isReconnectingTarget("cloudflare"))
                    .help(L10n.text("desktop.cf.reconnect_help", fallback: "Restart cloudflared to establish a fresh tunnel after Wi-Fi switch"))
                }
                Button {
                    viewModel.openCloudflareDashboard()
                } label: {
                    Label(
                        L10n.text("desktop.cf.open_dashboard", fallback: "Cloudflare Console"),
                        systemImage: "arrow.up.forward.square"
                    )
                    .font(.system(size: 11.5))
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
                .help(L10n.text("desktop.cf.open_dashboard_help", fallback: "Open Cloudflare Zero Trust Tunnels in browser"))
                Button {
                    viewModel.refreshCloudflareTunnel(silent: false)
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 11.5))
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
                .disabled(viewModel.cfTunnelLoading || viewModel.cfTunnelApplying)
                .help(L10n.text("common.refresh", fallback: "Refresh"))
            }
        } content: {
            VStack(alignment: .leading, spacing: 12) {
                if let err = viewModel.cfTunnelError {
                    InlineStatusBanner(text: err, isError: true) {
                        viewModel.cfTunnelError = nil
                    }
                }
                if let fb = viewModel.cfFeedback {
                    InlineStatusBanner(text: fb, isError: viewModel.cfFeedbackIsError) {
                        viewModel.cfFeedback = nil
                    }
                }
                if let lastErr = cfStatus?.last_error,
                   !lastErr.isEmpty,
                   lastErr != viewModel.cfFeedback,
                   cfState != "running" {
                    CBBanner(message: lastErr, tint: CBColor.warning, icon: "exclamationmark.triangle.fill")
                }

                // Missing cloudflared binary guidance
                if let cfStatus, !cfStatus.binary_found {
                    VStack(alignment: .leading, spacing: 8) {
                        HStack(spacing: 8) {
                            Image(systemName: "arrow.down.circle.fill")
                                .font(.system(size: 13, weight: .semibold))
                                .foregroundStyle(CBColor.warning)
                            Text(L10n.text(
                                "desktop.cf.missing_binary_title",
                                fallback: "cloudflared is not installed yet"
                            ))
                            .font(.system(size: 12, weight: .semibold))
                            Spacer()
                        }
                        Text(L10n.text(
                            "desktop.cf.missing_binary_hint",
                            fallback: "Install cloudflared via Homebrew (or choose an existing binary below), then click Re-check."
                        ))
                        .font(.system(size: 11.5))
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)

                        HStack(spacing: 8) {
                            Text(verbatim: "brew install cloudflared")
                                .font(.system(size: 11.5, design: .monospaced))
                                .textSelection(.enabled)
                                .padding(.horizontal, 9)
                                .padding(.vertical, 4)
                                .background(
                                    RoundedRectangle(cornerRadius: 6, style: .continuous)
                                        .fill(CBColor.surfaceCode)
                                )
                                .overlay(
                                    RoundedRectangle(cornerRadius: 6, style: .continuous)
                                        .strokeBorder(CBColor.hairline, lineWidth: 0.75)
                                )

                            Button {
                                viewModel.copyBrewInstallCloudflared()
                            } label: {
                                Label(
                                    viewModel.copiedCFInstallCommand
                                        ? L10n.text("desktop.copied", fallback: "Copied")
                                        : L10n.text("common.copy", fallback: "Copy"),
                                    systemImage: viewModel.copiedCFInstallCommand ? "checkmark" : "doc.on.doc"
                                )
                                .font(.system(size: 11))
                            }
                            .buttonStyle(.bordered)
                            .controlSize(.small)

                            Button(L10n.text("desktop.cf.choose_binary", fallback: "Choose Binary…")) {
                                viewModel.chooseCloudflaredBinary()
                            }
                            .buttonStyle(.bordered)
                            .controlSize(.small)

                            Button(L10n.text("desktop.cf.recheck", fallback: "Re-check")) {
                                viewModel.refreshCloudflareTunnel(silent: false)
                            }
                            .buttonStyle(.bordered)
                            .controlSize(.small)
                            .disabled(viewModel.cfTunnelLoading)

                            Spacer(minLength: 0)
                        }
                    }
                    .padding(11)
                    .background(
                        RoundedRectangle(cornerRadius: 9, style: .continuous)
                            .fill(CBColor.warning.opacity(0.08))
                    )
                    .overlay(
                        RoundedRectangle(cornerRadius: 9, style: .continuous)
                            .strokeBorder(CBColor.warning.opacity(0.24), lineWidth: 0.75)
                    )
                }

                // Waiting for Embedded HTTP MCP Server
                if cfEnabled && cfState == "waiting_for_hub" {
                    CBBanner(
                        message: L10n.text(
                            "desktop.cf.waiting_hub_banner",
                            fallback: "Cloudflare Tunnel is standing by. Enable Embedded HTTP MCP Server above so cloudflared has a local target to forward."
                        ),
                        tint: CBColor.info,
                        icon: "info.circle.fill"
                    )
                }

                // Automatic reconnect in progress
                if cfEnabled && (cfState == "backoff" || cfState == "restarting" || cfState == "reconnecting") {
                    CBBanner(
                        message: L10n.text(
                            "desktop.cf.auto_reconnecting_banner",
                            fallback: "CodeBridge is automatically monitoring and reconnecting Cloudflare Tunnel (and switches to HTTP/2 automatically if QUIC UDP is blocked)."
                        ),
                        tint: CBColor.info,
                        icon: "arrow.triangle.2.circlepath.circle.fill"
                    )
                }

                // Live public HTTPS endpoint box
                if let pubURL = viewModel.activeCloudflarePublicURL,
                   let mcpURL = viewModel.activeCloudflareMCPURL {
                    VStack(alignment: .leading, spacing: 8) {
                        HStack(alignment: .top, spacing: 8) {
                            CBWrapLayout(spacing: 8, lineSpacing: 6) {
                                CBCopyableChip(L10n.text("desktop.cf.https_chip", fallback: "HTTPS"), value: pubURL, maxWidth: 340)
                                CBCopyableChip(L10n.text("desktop.hub.embedded.mcp_endpoint", fallback: "MCP"), value: mcpURL, maxWidth: 360)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                            if let checkURL = DesktopWorkspaceViewModel.healthzURL(fromBase: pubURL) {
                                Button {
                                    viewModel.openURLInBrowser(checkURL)
                                } label: {
                                    Label(
                                        L10n.text("desktop.cf.open_page", fallback: "Open"),
                                        systemImage: "safari"
                                    )
                                    .font(.system(size: 11))
                                }
                                .buttonStyle(.bordered)
                                .controlSize(.small)
                                .help(checkURL.absoluteString)
                            }
                        }

                        if let cfStatus {
                            CBWrapLayout(spacing: 10, lineSpacing: 4) {
                                if let pid = cfStatus.pid, pid > 0 {
                                    Text(verbatim: "PID \(pid)")
                                }
                                if let ready = cfStatus.ready_connections, ready > 0 {
                                    Text(L10n.format("desktop.cf.ready_conns", fallback: "%d conns", ready))
                                }
                                if let proto = cfStatus.transport_protocol, !proto.isEmpty {
                                    Text(verbatim: proto.uppercased())
                                }
                                if let locs = cfStatus.edge_locations, !locs.isEmpty {
                                    Text(verbatim: locs.joined(separator: ", "))
                                }
                                if let proxy = cfStatus.proxy_url, !proxy.isEmpty {
                                    Text(verbatim: "via \(proxy)")
                                        .lineLimit(1)
                                        .truncationMode(.middle)
                                }
                                if let target = cfStatus.target_url, !target.isEmpty {
                                    Text(verbatim: "→ \(target)")
                                }
                                if cfStatus.restarts > 0 {
                                    Text(verbatim: "restarts: \(cfStatus.restarts)")
                                }
                            }
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(.secondary)
                        }
                    }
                    .padding(11)
                    .background(
                        RoundedRectangle(cornerRadius: 9, style: .continuous)
                            .fill(CBColor.positive.opacity(0.08))
                    )
                    .overlay(
                        RoundedRectangle(cornerRadius: 9, style: .continuous)
                            .strokeBorder(CBColor.positive.opacity(0.24), lineWidth: 0.75)
                    )
                } else if cfEnabled && cfState == "running" {
                    // Named tunnel connected without an optional public_url entered yet
                    HStack(spacing: 8) {
                        Image(systemName: "checkmark.circle.fill")
                            .foregroundStyle(CBColor.positive)
                        Text(L10n.text(
                            "desktop.cf.named_running_no_url",
                            fallback: "Named Tunnel is running. Optionally fill in Public Hostname below so CodeBridge auto-fills the MCP JSON URL."
                        ))
                        .font(.system(size: 11.5))
                        .foregroundStyle(.secondary)
                        Spacer(minLength: 0)
                    }
                    .padding(10)
                    .background(
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .fill(CBColor.positive.opacity(0.08))
                    )
                }

                // Latency probe result / error panel
                if let latencyErr = viewModel.cfLatencyError {
                    InlineStatusBanner(text: latencyErr, isError: true) {
                        viewModel.cfLatencyError = nil
                    }
                }
                if let latency = viewModel.cfLatencyResult {
                    cloudflareLatencyResultBanner(latency)
                }

                // Important remote_ai Bearer token reminder when Cloudflare Tunnel is enabled
                if viewModel.shouldShowCloudflareRemoteScopeWarning {
                    HStack(spacing: 10) {
                        Image(systemName: "shield.lefthalf.filled")
                            .font(.system(size: 13, weight: .semibold))
                            .foregroundStyle(CBColor.warning)
                        Text(L10n.text(
                            "desktop.cf.remote_scope_note",
                            fallback: "Requests arriving via Cloudflare carry proxy headers, so local_mcp tokens are blocked. Generate a Remote / Multi-PC (remote_ai) Bearer token below for Muse / Gemini."
                        ))
                        .font(.system(size: 11.5))
                        .foregroundStyle(.primary)
                        .fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: 8)
                        Button(L10n.text("desktop.cf.switch_remote_scope", fallback: "Select remote_ai")) {
                            viewModel.switchEmbeddedTokenScopeToRemote()
                        }
                        .buttonStyle(.bordered)
                        .controlSize(.small)
                    }
                    .padding(10)
                    .background(
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .fill(CBColor.warning.opacity(0.08))
                    )
                    .overlay(
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .strokeBorder(CBColor.warning.opacity(0.24), lineWidth: 0.75)
                    )
                }

                // Configuration form
                VStack(spacing: 0) {
                    CBFormRow(L10n.text("desktop.cf.enable", fallback: "Enable Cloudflare Tunnel")) {
                        Toggle("", isOn: Binding(
                            get: { viewModel.cfEnabledInput },
                            set: {
                                viewModel.cfEnabledInput = $0
                                viewModel.cfFormDirty = true
                            }
                        ))
                        .labelsHidden()
                        .toggleStyle(.switch)
                    }

                    CBFormRow(
                        L10n.text("desktop.cf.mode", fallback: "Tunnel Mode"),
                        subtitle: viewModel.cfModeInput == "named"
                            ? L10n.text(
                                "desktop.cf.mode_named_hint",
                                fallback: "Fixed custom domain via Cloudflare Zero Trust Tunnel Token (stored locally in a 0600 file, injected via TUNNEL_TOKEN env only)."
                            )
                            : L10n.text(
                                "desktop.cf.mode_quick_hint",
                                fallback: "No Cloudflare account required. Generates a temporary https://*.trycloudflare.com URL automatically on start."
                            )
                    ) {
                        Picker("", selection: Binding(
                            get: { viewModel.cfModeInput },
                            set: {
                                viewModel.cfModeInput = $0
                                viewModel.cfFormDirty = true
                            }
                        )) {
                            Text(L10n.text("desktop.cf.mode.quick", fallback: "Quick Tunnel"))
                                .tag("quick")
                            Text(L10n.text("desktop.cf.mode.named", fallback: "Named Tunnel"))
                                .tag("named")
                        }
                        .labelsHidden()
                        .pickerStyle(.segmented)
                        .frame(width: 240)
                    }

                    if viewModel.cfModeInput == "named" {
                        CBFormRow(
                            L10n.text("desktop.cf.token", fallback: "Tunnel Token"),
                            subtitle: (cfStatus?.has_token == true)
                                ? L10n.text("desktop.cf.token_saved_hint", fallback: "A token is saved in the 0600 private file. Leave blank to keep it, or paste a new one to replace.")
                                : L10n.text("desktop.cf.token_empty_hint", fallback: "Copy the token from Cloudflare Zero Trust → Networks → Tunnels.")
                        ) {
                            HStack(spacing: 8) {
                                SecureField(
                                    text: $viewModel.cfTokenInput,
                                    prompt: Text(
                                        (cfStatus?.has_token == true)
                                            ? L10n.text("desktop.cf.token_placeholder_saved", fallback: "Saved (paste to replace)")
                                            : L10n.text("desktop.cf.token_placeholder", fallback: "eyJhIjoi…")
                                    )
                                ) { EmptyView() }
                                .labelsHidden()
                                .textFieldStyle(.roundedBorder)
                                .font(.system(size: 12, design: .monospaced))
                                .frame(width: 240)

                                Button {
                                    viewModel.openCloudflareDashboard()
                                } label: {
                                    Label(
                                        L10n.text("desktop.cf.open_tunnels", fallback: "Get Token"),
                                        systemImage: "arrow.up.forward.square"
                                    )
                                    .font(.system(size: 11.5))
                                }
                                .buttonStyle(.bordered)
                                .controlSize(.small)
                                .help(L10n.text("desktop.cf.open_dashboard_help", fallback: "Open Cloudflare Zero Trust Tunnels in browser"))
                            }
                        }

                        CBFormRow(
                            L10n.text("desktop.cf.public_hostname", fallback: "Public Hostname"),
                            subtitle: L10n.text(
                                "desktop.cf.public_hostname_hint",
                                fallback: "The https:// hostname configured in Cloudflare Zero Trust pointing to your local HTTP MCP server."
                            )
                        ) {
                            let hostCheckURL = DesktopWorkspaceViewModel.healthzURL(fromBase: viewModel.cfPublicURLInput)
                            HStack(spacing: 8) {
                                TextField(
                                    text: Binding(
                                        get: { viewModel.cfPublicURLInput },
                                        set: {
                                            viewModel.cfPublicURLInput = $0
                                            viewModel.cfFormDirty = true
                                        }
                                    ),
                                    prompt: Text(verbatim: "https://mcp.example.com")
                                ) { EmptyView() }
                                .labelsHidden()
                                .textFieldStyle(.roundedBorder)
                                .font(.system(size: 12, design: .monospaced))
                                .frame(width: 240)

                                Button {
                                    if let hostCheckURL {
                                        viewModel.openURLInBrowser(hostCheckURL)
                                    }
                                } label: {
                                    Label(
                                        L10n.text("desktop.cf.open_page", fallback: "Open"),
                                        systemImage: "arrow.up.forward.square"
                                    )
                                    .font(.system(size: 11.5))
                                }
                                .buttonStyle(.bordered)
                                .controlSize(.small)
                                .disabled(hostCheckURL == nil)
                                .help(hostCheckURL?.absoluteString ?? L10n.text("desktop.cf.error.public_url_https", fallback: "Public Hostname must start with https:// (e.g. https://mcp.example.com)."))
                            }
                        }

                        if viewModel.shouldShowCloudflareBICTip {
                            CBBanner(
                                message: L10n.text(
                                    "desktop.cf.bic_1010_hint",
                                    fallback: "Tip: If Muse or another headless MCP client fails with Cloudflare 403 (error code: 1010), disable \"Browser Integrity Check\" for this hostname under Cloudflare Dashboard → Rules → Configuration Rules."
                                ),
                                tint: CBColor.info,
                                icon: "info.circle.fill",
                                onDismiss: {
                                    viewModel.preferences.cfBIC1010TipDismissed = true
                                }
                            )
                            .padding(.top, 8)
                        }
                    }

                    let hasProxyInput = !viewModel.cfProxyURLInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty

                    CBFormRow(
                        L10n.text("desktop.cf.proxy_url", fallback: "Upstream Proxy (Optional, No TUN)"),
                        subtitle: L10n.text(
                            "desktop.cf.proxy_url_hint",
                            fallback: "Route cloudflared over HTTP/2 through a local HTTP or SOCKS5 proxy (e.g. Clash http://127.0.0.1:7897) without enabling TUN mode."
                        )
                    ) {
                        HStack(spacing: 8) {
                            TextField(
                                text: Binding(
                                    get: { viewModel.cfProxyURLInput },
                                    set: {
                                        viewModel.cfProxyURLInput = $0
                                        viewModel.cfFormDirty = true
                                    }
                                ),
                                prompt: Text(verbatim: "http://127.0.0.1:7897")
                            ) { EmptyView() }
                            .labelsHidden()
                            .textFieldStyle(.roundedBorder)
                            .font(.system(size: 12, design: .monospaced))
                            .frame(width: 240)

                            Button(L10n.text("desktop.cf.proxy_detect", fallback: "Detect")) {
                                viewModel.detectCloudflareProxyFromSystem()
                            }
                            .buttonStyle(.bordered)
                            .controlSize(.small)
                            .help(L10n.text("desktop.cf.proxy_detect_help", fallback: "Auto-fill from macOS System Proxy settings"))

                            if hasProxyInput {
                                Button(L10n.text("common.clear", fallback: "Clear")) {
                                    viewModel.cfProxyURLInput = ""
                                    viewModel.cfFormDirty = true
                                }
                                .buttonStyle(.bordered)
                                .controlSize(.small)
                            }
                        }
                    }

                    CBFormRow(
                        L10n.text("desktop.cf.protocol", fallback: "Transport Protocol"),
                        subtitle: hasProxyInput
                            ? L10n.text(
                                "desktop.cf.protocol_proxy_hint",
                                fallback: "HTTP/2 is automatically forced when Upstream Proxy is set."
                            )
                            : L10n.text(
                                "desktop.cf.protocol_hint",
                                fallback: "Choose HTTP/2 in direct mode if your ISP throttles UDP/QUIC."
                            )
                    ) {
                        Picker("", selection: Binding(
                            get: { hasProxyInput ? "http2" : viewModel.cfProtocolInput },
                            set: {
                                viewModel.cfProtocolInput = $0
                                viewModel.cfFormDirty = true
                            }
                        )) {
                            Text(L10n.text("desktop.cf.option.auto", fallback: "Auto")).tag("auto")
                            Text(verbatim: "HTTP/2").tag("http2")
                            Text(verbatim: "QUIC").tag("quic")
                        }
                        .labelsHidden()
                        .pickerStyle(.segmented)
                        .frame(width: 240)
                        .disabled(hasProxyInput)
                    }

                    CBFormRow(
                        L10n.text("desktop.cf.edge_ip_version", fallback: "Edge IP Version"),
                        subtitle: hasProxyInput
                            ? L10n.text(
                                "desktop.cf.edge_ip_proxy_hint",
                                fallback: "Resolved by your upstream proxy when Upstream Proxy is set."
                            )
                            : L10n.text(
                                "desktop.cf.edge_ip_hint",
                                fallback: "Choose IPv4 in direct mode if ISP IPv6 routing has high packet loss."
                            )
                    ) {
                        Picker("", selection: Binding(
                            get: { viewModel.cfEdgeIPVersionInput },
                            set: {
                                viewModel.cfEdgeIPVersionInput = $0
                                viewModel.cfFormDirty = true
                            }
                        )) {
                            Text(L10n.text("desktop.cf.option.auto", fallback: "Auto")).tag("auto")
                            Text(verbatim: "IPv4").tag("4")
                            Text(verbatim: "IPv6").tag("6")
                        }
                        .labelsHidden()
                        .pickerStyle(.segmented)
                        .frame(width: 240)
                        .disabled(hasProxyInput)
                    }

                    CBFormRow(
                        L10n.text("desktop.cf.binary_path", fallback: "cloudflared Binary (Optional)"),
                        showDivider: false
                    ) {
                        HStack(spacing: 8) {
                            TextField(
                                text: Binding(
                                    get: { viewModel.cfBinaryPathInput },
                                    set: {
                                        viewModel.cfBinaryPathInput = $0
                                        viewModel.cfFormDirty = true
                                    }
                                ),
                                prompt: Text(L10n.text("desktop.cf.binary_placeholder", fallback: "Auto-detect cloudflared"))
                            ) { EmptyView() }
                            .labelsHidden()
                            .textFieldStyle(.roundedBorder)
                            .font(.system(size: 12, design: .monospaced))
                            .frame(width: 240)

                            Button(L10n.text("projects.choose", fallback: "Choose")) {
                                viewModel.chooseCloudflaredBinary()
                            }
                            .buttonStyle(.bordered)
                            .controlSize(.small)
                        }
                    }

                    Divider().opacity(0.6).padding(.vertical, 8)

                    HStack {
                        if cfEnabled {
                            Button(L10n.text("desktop.cf.stop", fallback: "Stop Tunnel"), role: .destructive) {
                                viewModel.stopCloudflareTunnel()
                            }
                            .buttonStyle(.bordered)
                            .disabled(viewModel.cfTunnelApplying)
                        }
                        Spacer()
                        Button {
                            viewModel.applyCloudflareTunnelConfiguration()
                        } label: {
                            if viewModel.cfTunnelApplying {
                                ProgressView().controlSize(.small)
                            } else {
                                Text(L10n.text("tunnel.apply", fallback: "Apply"))
                            }
                        }
                        .buttonStyle(.borderedProminent)
                        .disabled(viewModel.cfTunnelApplying)
                    }
                }
            }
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
                    .buttonStyle(.bordered)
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
                        .buttonStyle(.borderedProminent)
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
                                .buttonStyle(.bordered)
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
        .buttonStyle(.bordered)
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
            .buttonStyle(.bordered)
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
            .buttonStyle(.bordered)
            .controlSize(.small)
        }
    }

    @ViewBuilder
    private func cloudflareLatencyResultBanner(_ latency: CloudflareLatencyProbeResult) -> some View {
        let tint = cloudflareLatencyTint(latency)
        let qualityText = cloudflareLatencyQualityLabel(latency)
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Image(systemName: latency.public_ok ? "gauge.with.needle.fill" : "exclamationmark.triangle.fill")
                    .font(.system(size: 12.5, weight: .semibold))
                    .foregroundStyle(tint)
                Text(L10n.text("desktop.cf.latency.result_title", fallback: "Latency Test Result"))
                    .font(.system(size: 12, weight: .semibold))
                CBStatusBadge(text: qualityText, tint: tint, compact: true)
                Spacer(minLength: 8)
                Button {
                    withAnimation(.easeOut(duration: 0.14)) {
                        viewModel.cfLatencyResult = nil
                    }
                } label: {
                    Image(systemName: "xmark")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(.secondary)
                }
                .buttonStyle(.plain)
                .help(L10n.text("desktop.onboarding.dismiss", fallback: "Hide"))
            }

            if latency.public_ok {
                CBWrapLayout(spacing: 8, lineSpacing: 6) {
                    if let warm = latency.public_warm_ms {
                        latencyMetricPill(
                            label: L10n.text("desktop.cf.latency.warm", fallback: "Warm RTT"),
                            value: "\(warm) ms",
                            tint: tint
                        )
                    }
                    if let cold = latency.public_cold_ms {
                        latencyMetricPill(
                            label: L10n.text("desktop.cf.latency.cold", fallback: "Cold TLS"),
                            value: "\(cold) ms",
                            tint: .secondary
                        )
                    }
                    if let localMS = latency.local_ms, latency.local_ok {
                        latencyMetricPill(
                            label: L10n.text("desktop.cf.latency.local", fallback: "Local Origin"),
                            value: "\(localMS) ms",
                            tint: CBColor.positive
                        )
                    }
                    if let pop = latency.cf_pop, !pop.isEmpty {
                        latencyMetricPill(
                            label: L10n.text("desktop.cf.latency.pop", fallback: "Edge POP"),
                            value: pop,
                            tint: CBColor.info
                        )
                    }
                    latencyMetricPill(
                        label: L10n.text("desktop.cf.latency.route", fallback: "Route"),
                        value: latency.used_proxy
                            ? L10n.text("desktop.cf.latency.route_proxy", fallback: "Proxy")
                            : L10n.text("desktop.cf.latency.route_direct", fallback: "Direct"),
                        tint: latency.used_proxy ? CBColor.teal : .secondary
                    )
                }

                CBWrapLayout(spacing: 10, lineSpacing: 4) {
                    if let samples = latency.public_samples_ms, !samples.isEmpty {
                        let sampleStr = samples.map { "\($0)ms" }.joined(separator: " / ")
                        Text(L10n.format("desktop.cf.latency.samples", fallback: "Samples: %@", sampleStr))
                    }
                    if let proto = latency.tunnel_protocol, !proto.isEmpty {
                        Text(verbatim: "Tunnel \(proto.uppercased())")
                    }
                    if let locs = latency.edge_locations, !locs.isEmpty {
                        Text(verbatim: "CF \(locs.joined(separator: ", "))")
                    }
                    if let proxy = latency.proxy_url, !proxy.isEmpty {
                        Text(verbatim: "via \(proxy)")
                    }
                    if let status = latency.public_status, status > 0 {
                        Text(verbatim: "HTTP \(status)")
                    }
                }
                .font(.system(size: 11, design: .monospaced))
                .foregroundStyle(.secondary)
            } else {
                Text(latency.public_error ?? L10n.text("desktop.cf.latency.failed", fallback: "Latency test failed."))
                    .font(.system(size: 11.5))
                    .foregroundStyle(.primary)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                if latency.local_ok, let localMS = latency.local_ms {
                    Text(L10n.format(
                        "desktop.cf.latency.local_ok_detail",
                        fallback: "Local origin /healthz responded in %d ms (HTTP %d).",
                        localMS,
                        latency.local_status ?? 200
                    ))
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(.secondary)
                } else if let localErr = latency.local_error, !localErr.isEmpty {
                    Text(L10n.format(
                        "desktop.cf.latency.local_err_detail",
                        fallback: "Local origin check failed: %@",
                        localErr
                    ))
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(.secondary)
                }
            }
        }
        .padding(11)
        .background(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .fill(tint.opacity(0.08))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .strokeBorder(tint.opacity(0.24), lineWidth: 0.75)
        )
    }

    private func latencyMetricPill(label: String, value: String, tint: Color) -> some View {
        HStack(spacing: 5) {
            Text(label)
                .font(.system(size: 10.5, weight: .medium))
                .foregroundStyle(.secondary)
            Text(value)
                .font(.system(size: 11.5, weight: .semibold, design: .monospaced).monospacedDigit())
                .foregroundStyle(tint == .secondary ? .primary : tint)
        }
        .padding(.horizontal, 8.5)
        .padding(.vertical, 4)
        .background(
            RoundedRectangle(cornerRadius: 6.5, style: .continuous)
                .fill(CBColor.surfaceElevated.opacity(0.85))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 6.5, style: .continuous)
                .strokeBorder(CBColor.hairline, lineWidth: 0.75)
        )
    }

    private func cloudflareLatencyTint(_ latency: CloudflareLatencyProbeResult) -> Color {
        guard latency.public_ok else { return CBColor.danger }
        let ms = latency.public_warm_ms ?? latency.public_cold_ms ?? 0
        if ms <= 250 { return CBColor.positive }
        if ms <= 600 { return CBColor.warning }
        return CBColor.danger
    }

    private func cloudflareLatencyQualityLabel(_ latency: CloudflareLatencyProbeResult) -> String {
        guard latency.public_ok else {
            return L10n.text("desktop.cf.latency.quality.unreachable", fallback: "Unreachable")
        }
        let ms = latency.public_warm_ms ?? latency.public_cold_ms ?? 0
        if ms <= 250 {
            return L10n.format("desktop.cf.latency.quality.fast", fallback: "%d ms · Fast", ms)
        }
        if ms <= 600 {
            return L10n.format("desktop.cf.latency.quality.moderate", fallback: "%d ms · Moderate", ms)
        }
        return L10n.format("desktop.cf.latency.quality.slow", fallback: "%d ms · Slow", ms)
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
                .buttonStyle(.borderedProminent)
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
                .buttonStyle(.bordered)
                .controlSize(.small)
                .help(L10n.text("desktop.connected_apps.add_account_help", fallback: "Connect another account (e.g. a second Gemini Web or Muse account)"))

                Button {
                    viewModel.refreshEmbeddedHub()
                    viewModel.refreshOverview()
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 11.5))
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
                .disabled(viewModel.embeddedHubLoading)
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
                        .buttonStyle(.borderedProminent)
                        .controlSize(.small)
                    }
                    .padding(12)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(CBColor.surfaceRecessed))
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
                    .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(CBColor.surfaceRecessed))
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

    private func localizedCloudflareState(_ state: String) -> String {
        switch state {
        case "running":
            return L10n.text("desktop.cf.state.running", fallback: "Live")
        case "starting":
            return L10n.text("desktop.cf.state.starting", fallback: "Starting…")
        case "restarting", "backoff", "reconnecting":
            return L10n.text("desktop.cf.state.restarting", fallback: "Auto-reconnecting…")
        case "waiting_for_hub":
            return L10n.text("desktop.cf.state.waiting_for_hub", fallback: "Waiting for HTTP MCP")
        case "binary_missing":
            return L10n.text("desktop.cf.state.binary_missing", fallback: "cloudflared Missing")
        case "failed":
            return L10n.text("desktop.cf.state.failed", fallback: "Failed")
        default:
            return L10n.text("desktop.cf.state.stopped", fallback: "Stopped")
        }
    }

    private func cloudflareStateTint(_ state: String) -> Color {
        switch state {
        case "running":
            return CBColor.positive
        case "starting", "restarting", "backoff", "reconnecting", "waiting_for_hub", "binary_missing":
            return CBColor.warning
        case "failed":
            return CBColor.danger
        default:
            return CBColor.neutral
        }
    }
}

private struct UnifiedConnectedAppRow: View {
    let app: UnifiedConnectedApp
    let actionDisabled: Bool
    let onEditNote: () -> Void
    let onViewLogs: () -> Void
    let onRevokeOAuth: (String) -> Void
    let onOpenTunnel: () -> Void

    var body: some View {
        CBAdaptiveSplitRow(minLeadingWidth: 260, spacing: 10, verticalSpacing: 8, verticalAlignment: .center) {
            appInfoBlock
                .frame(maxWidth: .infinity, alignment: .leading)
            appActionButtons
        }
        .padding(.horizontal, 11)
        .padding(.vertical, 9)
        .background(
            RoundedRectangle(cornerRadius: 8, style: .continuous)
                .fill(CBColor.surfaceRecessed)
        )
    }

    private var appInfoBlock: some View {
        HStack(alignment: .top, spacing: 10) {
            CBIconBadge(
                systemName: app.appearance.symbolName,
                tint: app.appearance.tintColor,
                size: 28,
                symbolSize: 12.5
            )

            VStack(alignment: .leading, spacing: 4) {
                CBWrapLayout(spacing: 6, lineSpacing: 4) {
                    Text(app.displayName)
                        .font(.system(size: 12.5, weight: .semibold))
                        .lineLimit(1)

                    if let note = app.accountNote, !note.isEmpty {
                        Button(action: onEditNote) {
                            HStack(spacing: 3.5) {
                                Image(systemName: "tag.fill")
                                    .font(.system(size: 8.5, weight: .semibold))
                                Text(note)
                                    .font(.system(size: 10.5, weight: .semibold))
                                    .lineLimit(1)
                            }
                            .foregroundStyle(app.appearance.tintColor)
                            .padding(.horizontal, 6.5)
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
                            .font(.system(size: 10.5, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }

                    CBStatusBadge(
                        text: stateBadgeTitle,
                        tint: stateBadgeTint,
                        compact: true
                    )

                    if app.isOpenAITunnel {
                        CBStatusBadge(
                            text: L10n.text("desktop.connections.tab.tunnel", fallback: "OpenAI Tunnel"),
                            tint: CBColor.positive,
                            showDot: false,
                            compact: true
                        )
                    } else {
                        if let live = app.liveClient {
                            CBStatusBadge(
                                text: live.transport == "sse" ? "SSE" : "HTTP",
                                tint: live.transport == "sse" ? CBColor.warning : CBColor.info,
                                showDot: false,
                                compact: true
                            )
                        }
                        if let oauth = app.oauthClient {
                            CBStatusBadge(
                                text: oauth.kind == "static"
                                    ? L10n.text("desktop.oauth.kind_static", fallback: "Static")
                                    : "DCR",
                                tint: oauth.kind == "static" ? CBColor.info : CBColor.purple,
                                showDot: false,
                                compact: true
                            )
                        } else if let live = app.liveClient, !live.auth_kind.isEmpty {
                            Text(live.auth_kind == "oauth" ? "OAuth" : "Token")
                                .font(.system(size: 10, weight: .medium))
                                .foregroundStyle(live.auth_kind == "oauth" ? CBColor.purple : .secondary)
                                .padding(.horizontal, 5)
                                .padding(.vertical, 1.5)
                                .background(
                                    Capsule(style: .continuous)
                                        .fill((live.auth_kind == "oauth" ? CBColor.purple : Color.primary).opacity(0.08))
                                )
                        }
                        if let live = app.liveClient, live.session_count > 1 {
                            Text(L10n.format("desktop.hub.embedded.sessions_count", fallback: "%d sessions", live.session_count))
                                .font(.system(size: 10, weight: .medium).monospacedDigit())
                                .foregroundStyle(.secondary)
                                .padding(.horizontal, 5)
                                .padding(.vertical, 1.5)
                                .background(Capsule(style: .continuous).fill(Color.primary.opacity(0.06)))
                        }
                    }

                    if let oauth = app.oauthClient {
                        CBCopyableChip(value: oauth.client_id, maxWidth: 185)
                    }
                }

                CBWrapLayout(spacing: 8, lineSpacing: 4) {
                    if app.isOpenAITunnel {
                        Text(L10n.text("desktop.overview.channel_tunnel_hint", fallback: "Direct ChatGPT cloud bridge"))
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                    } else if let live = app.liveClient {
                        if let label = live.token_label, !label.isEmpty {
                            Text(label)
                                .font(.system(size: 11, design: .monospaced))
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
                            .font(.system(size: 10.5, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                            .truncationMode(.middle)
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
            .buttonStyle(.bordered)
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
            .buttonStyle(.bordered)
            .controlSize(.small)

            if let oauth = app.oauthClient {
                Button(L10n.text("desktop.oauth.revoke", fallback: "Revoke"), role: .destructive) {
                    onRevokeOAuth(oauth.client_id)
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
                .disabled(actionDisabled)
            } else if app.isOpenAITunnel {
                Button(L10n.text("desktop.hub.embedded.open_tunnel_btn", fallback: "Manage")) {
                    onOpenTunnel()
                }
                .buttonStyle(.bordered)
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

private func abbreviateHomePath(_ path: String) -> String {
    let home = HostIPCPaths.homeDirectory
    if path == home { return "~" }
    if path.hasPrefix(home + "/") {
        return "~/" + path.dropFirst(home.count + 1)
    }
    return path
}
