import AppKit
import ApplicationServices
import CodeBridgeIPC
import Combine
import CoreGraphics
import Foundation

/// Structured read-only health snapshot pulled over Host IPC (`runtime.health` + launchctl).
struct DaemonOverviewSnapshot: Equatable {
    var connected: Bool = false
    var errorMessage: String?
    var storeWired: Bool = false
    var schemaVersion: Int = 0
    var runsActive: Int = 0
    var sessionsOpen: Int = 0
    var approvalsPending: Int = 0
    var computerSessionsCount: Int = 0
    var browserSessionsCount: Int = 0
    var daemonTCCSafe: Bool?
    var hostReporting: Bool = false
    var hostEnvironment: String = "unknown"
    var tunnelState: String = "not_configured"
    var tunnelConfigured: Bool = false
    var tunnelRestarts: Int = 0
    var launchAgentPID: Int?
    var launchAgentState: String?
    var daemonBinaryInstalled: Bool = false
    var updatedAt: Date?
}

/// Live macOS Privacy & Security (TCC) posture observed on this App process.
struct MacOSPrivacyPosture: Equatable {
    var screenRecording: Bool = false
    var accessibility: Bool = false
    var inputMonitoring: Bool = false

    static func observe() -> MacOSPrivacyPosture {
        MacOSPrivacyPosture(
            screenRecording: CGPreflightScreenCaptureAccess(),
            accessibility: AXIsProcessTrusted(),
            inputMonitoring: CGPreflightListenEventAccess()
        )
    }
}

/// Unified state and action coordinator for the native macOS CodeBridge desktop app.
///
/// Security contract:
/// - Never grants permissions automatically; every Files / Shell / Desktop grant still requires
///   explicit human confirmation and calls the existing signed Host IPC trust clients.
/// - Tunnel runtime API keys are written locally to `0600` `HostIPCPaths.tunnelAPIKeyPath` and
///   only the file path crosses Host IPC.
@MainActor
final class DesktopWorkspaceViewModel: ObservableObject {
    typealias OverviewLoader = @Sendable () -> DaemonOverviewSnapshot
    typealias FilesStatusLoader = @Sendable () throws -> NativeFileTrustStatus
    typealias FilesGrantAction = @Sendable (_ roots: [String], _ actions: [String], _ confirmBroad: Bool) throws -> NativeFileTrustGrant
    typealias FilesRevokeAction = @Sendable (_ grantID: String) throws -> NativeFileTrustGrant
    typealias ShellStatusLoader = @Sendable () throws -> NativeShellTrustStatus
    typealias ShellGrantAction = @Sendable () throws -> NativeShellTrustGrant
    typealias ShellRevokeAction = @Sendable (_ grantID: String) throws -> NativeShellTrustGrant
    typealias ComputerStatusLoader = @Sendable () throws -> NativeComputerTrustStatus
    typealias ComputerGrantAction = @Sendable (_ input: Bool) throws -> NativeComputerGrantRecord
    typealias ComputerRevokeAction = @Sendable (_ grantID: String) throws -> NativeComputerGrantRecord
    typealias ProjectsLoader = @Sendable () throws -> [ProjectRecord]
    typealias ProjectAddAction = @Sendable (_ root: String, _ name: String) throws -> ProjectRecord
    typealias ProjectRenameAction = @Sendable (_ id: String, _ name: String) throws -> ProjectRecord
    typealias ProjectArchiveAction = @Sendable (_ id: String) throws -> ProjectRecord
    typealias ProjectSessionsLoader = @Sendable (_ projectID: String) throws -> [ProjectSessionRecord]
    typealias ProjectSessionOpenAction = @Sendable (_ projectID: String, _ title: String) throws -> ProjectSessionRecord
    typealias ProjectSessionArchiveAction = @Sendable (_ sessionID: String) throws -> ProjectSessionRecord
    typealias TunnelStatusLoader = @Sendable () -> DaemonClient.TunnelOutcome
    typealias TunnelConfigureAction = @Sendable (_ tunnelID: String, _ apiKeyFile: String) -> DaemonClient.TunnelOutcome
    typealias DaemonInstallAction = @Sendable () throws -> String
    typealias DaemonUninstallAction = @Sendable () throws -> String

    // MARK: - Navigation & Shared Children

    @Published var selectedSection: DesktopSection = .overview
    let recordsViewModel: RecordsViewModel
    let preferences: DesktopPreferences
    private weak var engine: ComputerEngine?

    // MARK: - Overview & Service State

    @Published var overview = DaemonOverviewSnapshot()
    @Published var overviewLoading = false
    @Published var serviceActionBusy = false
    @Published var serviceActionMessage: String?
    @Published var serviceActionIsError = false

    // MARK: - Permissions State

    @Published var privacy = MacOSPrivacyPosture()
    @Published var filesStatus: NativeFileTrustStatus?
    @Published var shellStatus: NativeShellTrustStatus?
    @Published var computerStatus: NativeComputerTrustStatus?
    @Published var permissionsLoading = false
    @Published var permissionsBanner: String?
    @Published var permissionsBannerIsError = false
    @Published var computerSessionSnapshots: [(id: String, snapshot: ComputerStateSessionSnapshot)] = []

    // MARK: - Projects State

    @Published var projects: [ProjectRecord] = []
    @Published var selectedProjectID: String?
    @Published var projectSessions: [ProjectSessionRecord] = []
    @Published var projectsLoading = false
    @Published var projectsError: String?

    // MARK: - Connections & Tunnel State

    @Published var tunnelStatus: TunnelStatusResult?
    @Published var tunnelError: String?
    @Published var tunnelLoading = false
    @Published var tunnelApplying = false
    @Published var tunnelIDInput: String = ""
    @Published var tunnelKeyInput: String = ""
    @Published var tunnelIDDirty = false
    @Published var tunnelFeedback: String?
    @Published var tunnelFeedbackIsError = false
    @Published var copiedMCPConfig = false

    // MARK: - Optional Overrides (Testing / Demo Snapshots)

    var appVersionOverride: String?
    var daemonBinaryPathOverride: String?
    var mcpSocketPathOverride: String?
    var observePrivacyOverride: (() -> MacOSPrivacyPosture)?

    // MARK: - External Callbacks (Menu Bar / Settings / Modals)

    var onOpenSettings: (() -> Void)?
    var onOpenCompletionInbox: (() -> Void)?
    var onOpenBrowseGrants: (() -> Void)?
    var onEnableNotifications: (() -> Void)?
    var onActiveSectionChanged: ((DesktopSection) -> Void)?

    // MARK: - Injectable IO Dependencies

    private let loadOverview: OverviewLoader
    private let loadFilesStatus: FilesStatusLoader
    private let grantFilesAction: FilesGrantAction
    private let revokeFilesAction: FilesRevokeAction
    private let loadShellStatus: ShellStatusLoader
    private let grantShellAction: ShellGrantAction
    private let revokeShellAction: ShellRevokeAction
    private let loadComputerStatus: ComputerStatusLoader
    private let grantComputerAction: ComputerGrantAction
    private let revokeComputerAction: ComputerRevokeAction
    private let loadProjectsAction: ProjectsLoader
    private let addProjectAction: ProjectAddAction
    private let renameProjectAction: ProjectRenameAction
    private let archiveProjectAction: ProjectArchiveAction
    private let loadProjectSessionsAction: ProjectSessionsLoader
    private let openProjectSessionAction: ProjectSessionOpenAction
    private let archiveProjectSessionAction: ProjectSessionArchiveAction
    private let loadTunnelStatus: TunnelStatusLoader
    private let configureTunnelAction: TunnelConfigureAction
    private let installDaemonAction: DaemonInstallAction
    private let uninstallDaemonAction: DaemonUninstallAction

    private let worker = DispatchQueue(label: "com.codebridge.app.desktop.workspace", qos: .userInitiated)
    private var cancellables: Set<AnyCancellable> = []

    init(
        recordsViewModel: RecordsViewModel = RecordsViewModel(),
        preferences: DesktopPreferences = .shared,
        engine: ComputerEngine? = nil,
        loadOverview: @escaping OverviewLoader = { DesktopWorkspaceViewModel.defaultLoadOverview() },
        loadFilesStatus: @escaping FilesStatusLoader = { try NativeFileTrustClient().status() },
        grantFilesAction: @escaping FilesGrantAction = { try NativeFileTrustClient().grant(roots: $0, actions: $1, confirmBroad: $2) },
        revokeFilesAction: @escaping FilesRevokeAction = { try NativeFileTrustClient().revoke(grantID: $0) },
        loadShellStatus: @escaping ShellStatusLoader = { try NativeShellTrustClient().status() },
        grantShellAction: @escaping ShellGrantAction = { try NativeShellTrustClient().grant(confirmFullUserShell: true) },
        revokeShellAction: @escaping ShellRevokeAction = { try NativeShellTrustClient().revoke(grantID: $0) },
        loadComputerStatus: @escaping ComputerStatusLoader = { try NativeComputerTrustClient().status() },
        grantComputerAction: @escaping ComputerGrantAction = { try NativeComputerTrustClient().grant(input: $0) },
        revokeComputerAction: @escaping ComputerRevokeAction = { try NativeComputerTrustClient().revoke(grantID: $0) },
        loadProjectsAction: @escaping ProjectsLoader = { try ProjectManagementClient().projects(includeArchived: false) },
        addProjectAction: @escaping ProjectAddAction = { try ProjectManagementClient().add(root: $0, name: $1) },
        renameProjectAction: @escaping ProjectRenameAction = { try ProjectManagementClient().rename(id: $0, name: $1) },
        archiveProjectAction: @escaping ProjectArchiveAction = { try ProjectManagementClient().archiveProject(id: $0) },
        loadProjectSessionsAction: @escaping ProjectSessionsLoader = { try ProjectManagementClient().sessions(projectID: $0, includeArchived: true) },
        openProjectSessionAction: @escaping ProjectSessionOpenAction = { try ProjectManagementClient().openSession(projectID: $0, title: $1) },
        archiveProjectSessionAction: @escaping ProjectSessionArchiveAction = { try ProjectManagementClient().archiveSession(id: $0) },
        loadTunnelStatus: @escaping TunnelStatusLoader = { DaemonClient.tunnelStatus() },
        configureTunnelAction: @escaping TunnelConfigureAction = { DaemonClient.tunnelConfigure(tunnelID: $0, apiKeyFile: $1) },
        installDaemonAction: @escaping DaemonInstallAction = { try DesktopWorkspaceViewModel.defaultInstallDaemon() },
        uninstallDaemonAction: @escaping DaemonUninstallAction = { try DesktopWorkspaceViewModel.defaultUninstallDaemon() }
    ) {
        self.recordsViewModel = recordsViewModel
        self.preferences = preferences
        self.engine = engine
        self.loadOverview = loadOverview
        self.loadFilesStatus = loadFilesStatus
        self.grantFilesAction = grantFilesAction
        self.revokeFilesAction = revokeFilesAction
        self.loadShellStatus = loadShellStatus
        self.grantShellAction = grantShellAction
        self.revokeShellAction = revokeShellAction
        self.loadComputerStatus = loadComputerStatus
        self.grantComputerAction = grantComputerAction
        self.revokeComputerAction = revokeComputerAction
        self.loadProjectsAction = loadProjectsAction
        self.addProjectAction = addProjectAction
        self.renameProjectAction = renameProjectAction
        self.archiveProjectAction = archiveProjectAction
        self.loadProjectSessionsAction = loadProjectSessionsAction
        self.openProjectSessionAction = openProjectSessionAction
        self.archiveProjectSessionAction = archiveProjectSessionAction
        self.loadTunnelStatus = loadTunnelStatus
        self.configureTunnelAction = configureTunnelAction
        self.installDaemonAction = installDaemonAction
        self.uninstallDaemonAction = uninstallDaemonAction

        // Forward child ObservableObject updates so sidebar badges & MCP JSON update live.
        recordsViewModel.dotViewModel.objectWillChange
            .receive(on: DispatchQueue.main)
            .sink { [weak self] _ in
                self?.objectWillChange.send()
            }
            .store(in: &cancellables)
        recordsViewModel.$stats
            .receive(on: DispatchQueue.main)
            .sink { [weak self] _ in
                self?.objectWillChange.send()
            }
            .store(in: &cancellables)
        preferences.objectWillChange
            .receive(on: DispatchQueue.main)
            .sink { [weak self] _ in
                self?.objectWillChange.send()
            }
            .store(in: &cancellables)
    }

    // MARK: - Derived Onboarding & Status Properties

    var liveFilesGrant: NativeFileTrustGrant? {
        guard let status = filesStatus else { return nil }
        return status.grants.first { $0.live && $0.caller_class == "remote_ai" && $0.principal_id == status.principal_id }
    }

    var liveShellGrant: NativeShellTrustGrant? {
        guard let status = shellStatus else { return nil }
        return status.grants.first { $0.live && $0.caller_class == "remote_ai" && $0.principal_id == status.principal_id }
    }

    var liveComputerGrant: NativeComputerGrantRecord? {
        computerStatus?.liveGrant
    }

    var selectedProject: ProjectRecord? {
        guard let id = selectedProjectID else { return projects.first }
        return projects.first(where: { $0.project_id == id }) ?? projects.first
    }

    var hasActiveComputerSessions: Bool {
        !computerSessionSnapshots.isEmpty || overview.computerSessionsCount > 0
    }

    var daemonStepDone: Bool {
        overview.connected && overview.daemonBinaryInstalled && (overview.daemonTCCSafe ?? true)
    }

    var connectionStepDone: Bool {
        overview.tunnelState == "running" || recordsViewModel.stats.total_count > 0
    }

    var workspaceStepDone: Bool {
        liveFilesGrant != nil || liveShellGrant != nil || !projects.isEmpty
    }

    var shouldShowOnboarding: Bool {
        guard !preferences.onboardingDismissed else { return false }
        return !(daemonStepDone && connectionStepDone && workspaceStepDone)
    }

    var daemonBinaryPath: String {
        daemonBinaryPathOverride ?? DaemonInstaller.shared.daemonURL.path
    }

    var launchAgentPlistPath: String {
        DaemonInstaller.shared.plistURL.path
    }

    var mcpSocketPath: String {
        mcpSocketPathOverride ?? (HostIPCPaths.runDirectory + "/mcp.sock")
    }

    var mcpConfigJSON: String {
        let escapedBinary = daemonBinaryPath
            .replacingOccurrences(of: "\\", with: "\\\\")
            .replacingOccurrences(of: "\"", with: "\\\"")
        let args = preferences.mcpAllowComputer
            ? #"["mcp-stdio", "-allow-computer"]"#
            : #"["mcp-stdio"]"#
        return """
        {
          "mcpServers": {
            "codebridge": {
              "command": "\(escapedBinary)",
              "args": \(args)
            }
          }
        }
        """
    }

    // MARK: - Section Lifecycle

    func selectSection(_ section: DesktopSection) {
        selectedSection = section
        onActiveSectionChanged?(section)
        syncPaneVisibility()
        refresh(section: section)
    }

    func windowDidAppear() {
        syncPaneVisibility()
        refresh(section: selectedSection)
        if selectedSection != .overview {
            refreshOverview()
        }
    }

    func windowDidClose() {
        recordsViewModel.stopAutoRefresh()
        recordsViewModel.dotViewModel.setPaneVisible(false)
    }

    private func syncPaneVisibility() {
        if selectedSection == .messages {
            recordsViewModel.sidebarSelection = .dotMessages
            recordsViewModel.dotViewModel.setPaneVisible(true)
            recordsViewModel.dotViewModel.refresh(silent: !recordsViewModel.dotViewModel.messages.isEmpty)
        } else {
            recordsViewModel.dotViewModel.setPaneVisible(false)
            if selectedSection == .activity && recordsViewModel.sidebarSelection == .dotMessages {
                recordsViewModel.sidebarSelection = .allCalls
            }
        }
    }

    func refreshActiveSection() {
        refresh(section: selectedSection)
    }

    func refresh(section: DesktopSection) {
        switch section {
        case .overview:
            refreshOverview()
            refreshPermissions(silent: true)
            refreshProjects(silent: true)
            recordsViewModel.refreshToolCalls(preserveSelection: true, onlyIfChanged: !recordsViewModel.calls.isEmpty)
        case .activity:
            if recordsViewModel.sidebarSelection == .dotMessages {
                recordsViewModel.sidebarSelection = .allCalls
            }
            recordsViewModel.refreshActiveTab()
        case .messages:
            recordsViewModel.sidebarSelection = .dotMessages
            recordsViewModel.dotViewModel.refresh(silent: false)
        case .projects:
            refreshProjects(silent: false)
        case .permissions:
            refreshPermissions(silent: false)
        case .connections:
            refreshOverview()
            refreshTunnel()
        }
    }

    // MARK: - Overview & Daemon Service

    func refreshOverview() {
        guard !overviewLoading else { return }
        overviewLoading = true
        let loader = loadOverview
        worker.async { [weak self] in
            let snapshot = loader()
            DispatchQueue.main.async {
                guard let self else { return }
                self.overview = snapshot
                self.overviewLoading = false
                self.refreshComputerSessionsFromEngine()
            }
        }
    }

    func installOrUpdateBackgroundService() {
        guard !serviceActionBusy else { return }
        serviceActionBusy = true
        serviceActionMessage = nil
        serviceActionIsError = false
        let action = installDaemonAction
        worker.async { [weak self] in
            let result = Result { try action() }
            DispatchQueue.main.async {
                guard let self else { return }
                self.serviceActionBusy = false
                switch result {
                case .success(let summary):
                    self.serviceActionMessage = summary
                    self.serviceActionIsError = false
                    self.refreshOverview()
                    self.refreshTunnel()
                case .failure(let error):
                    self.serviceActionMessage = String(describing: error)
                    self.serviceActionIsError = true
                }
            }
        }
    }

    func uninstallBackgroundService() {
        guard !serviceActionBusy else { return }
        serviceActionBusy = true
        serviceActionMessage = nil
        serviceActionIsError = false
        let action = uninstallDaemonAction
        worker.async { [weak self] in
            let result = Result { try action() }
            DispatchQueue.main.async {
                guard let self else { return }
                self.serviceActionBusy = false
                switch result {
                case .success(let summary):
                    self.serviceActionMessage = summary
                    self.serviceActionIsError = false
                    self.refreshOverview()
                case .failure(let error):
                    self.serviceActionMessage = String(describing: error)
                    self.serviceActionIsError = true
                }
            }
        }
    }

    func copyMCPConfigToClipboard() {
        let pb = NSPasteboard.general
        pb.clearContents()
        pb.setString(mcpConfigJSON, forType: .string)
        copiedMCPConfig = true
        DispatchQueue.main.asyncAfter(deadline: .now() + 2.0) { [weak self] in
            self?.copiedMCPConfig = false
        }
    }

    // MARK: - Permissions

    func refreshPermissions(silent: Bool = false) {
        privacy = observePrivacyOverride?() ?? MacOSPrivacyPosture.observe()
        refreshComputerSessionsFromEngine()
        guard !permissionsLoading else { return }
        permissionsLoading = true
        if !silent {
            permissionsBanner = nil
        }
        let fLoader = loadFilesStatus
        let sLoader = loadShellStatus
        let cLoader = loadComputerStatus
        worker.async { [weak self] in
            let filesResult = Result { try fLoader() }
            let shellResult = Result { try sLoader() }
            let computerResult = Result { try cLoader() }
            DispatchQueue.main.async {
                guard let self else { return }
                self.permissionsLoading = false
                if case .success(let f) = filesResult { self.filesStatus = f }
                if case .success(let s) = shellResult { self.shellStatus = s }
                if case .success(let c) = computerResult { self.computerStatus = c }
                if !silent,
                   case .failure(let err) = filesResult,
                   case .failure = shellResult,
                   case .failure = computerResult {
                    self.permissionsBanner = String(describing: err)
                    self.permissionsBannerIsError = true
                }
            }
        }
    }

    func refreshComputerSessionsFromEngine() {
        guard let engine else {
            computerSessionSnapshots = []
            return
        }
        computerSessionSnapshots = engine.sessionIDs.compactMap { id in
            engine.snapshot(for: id).map { (id: id, snapshot: $0) }
        }
    }

    func promptAndGrantFilesAccess() {
        let chooser = NSOpenPanel()
        chooser.title = L10n.text("files.choose.title", fallback: "Choose folders CodeBridge may use")
        chooser.prompt = L10n.text("files.choose.review", fallback: "Review Access")
        chooser.canChooseDirectories = true
        chooser.canChooseFiles = false
        chooser.allowsMultipleSelection = true
        chooser.canCreateDirectories = false
        guard chooser.runModal() == .OK, !chooser.urls.isEmpty else { return }
        let roots = chooser.urls.map(\.path)
        let broad = roots.count == 1 && roots[0] == "/"
        let scope = broad
            ? L10n.text("files.scope.all.warning", fallback: "Every path reachable by the daemon's macOS user, including sensitive files unless macOS blocks them")
            : roots.joined(separator: "\n")
        let panel = NSAlert()
        panel.messageText = broad
            ? L10n.text("files.grant.broad.title", fallback: "Allow the authenticated endpoint across the reachable filesystem?")
            : L10n.text("files.grant.scoped.title", fallback: "Allow the authenticated endpoint for these folders?")
        panel.informativeText = L10n.format(
            "files.grant.detail",
            fallback: "Authenticated endpoint:\n%@\n\nScope:\n%@\n\nChoose read-only or read-write access. This policy survives daemon restart and can be revoked here. It does not grant or bypass macOS privacy permissions.",
            filesStatus?.principal_label ?? filesStatus?.principal_id ?? L10n.text("common.unconfigured", fallback: "Unconfigured"),
            scope
        )
        panel.alertStyle = .warning
        panel.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel"))
        panel.addButton(withTitle: L10n.text("files.read_only", fallback: "Allow Read Only"))
        panel.addButton(withTitle: broad
            ? L10n.text("files.read_write.broad", fallback: "Allow Broad Read & Write")
            : L10n.text("files.read_write", fallback: "Allow Read & Write"))
        let choice = panel.runModal()
        guard choice == .alertSecondButtonReturn || choice == .alertThirdButtonReturn else { return }
        let actions = choice == .alertSecondButtonReturn ? ["read", "list"] : ["read", "list", "write", "edit"]
        runPermissionMutation(
            successMessage: L10n.text("files.success", fallback: "Files access is on for the selected folders.")
        ) { [grantFilesAction] in
            _ = try grantFilesAction(roots, actions, broad)
        }
    }

    func confirmAndRevokeFilesAccess() {
        guard let live = liveFilesGrant else { return }
        let scope = live.broad
            ? L10n.text("files.scope.all", fallback: "All filesystem paths reachable by the daemon's macOS user")
            : live.roots.joined(separator: "\n")
        let panel = NSAlert()
        panel.messageText = L10n.text("files.revoke.title", fallback: "Revoke Files access?")
        panel.informativeText = L10n.format(
            "files.revoke.detail",
            fallback: "Grant: %@\nCreated: %@\nAuthenticated endpoint:\n%@\n\nActions: %@\nScope:\n%@\n\nRevocation blocks future calls but cannot undo completed writes. macOS privacy consent is separate.",
            live.grant_id, live.created_at, live.principal_label, live.actions.joined(separator: ", "), scope
        )
        panel.alertStyle = .warning
        panel.addButton(withTitle: L10n.text("files.keep", fallback: "Keep Access"))
        panel.addButton(withTitle: L10n.text("files.revoke", fallback: "Revoke Files Access"))
        guard panel.runModal() == .alertSecondButtonReturn else { return }
        let grantID = live.grant_id
        runPermissionMutation(
            successMessage: L10n.text("files.revoked.detail", fallback: "Future calls by this endpoint are denied.")
        ) { [revokeFilesAction] in
            _ = try revokeFilesAction(grantID)
        }
    }

    func confirmAndGrantShellAccess() {
        let panel = NSAlert()
        panel.messageText = L10n.text("shell.grant.title", fallback: "Allow the authenticated endpoint to run native shell commands?")
        panel.informativeText = L10n.format(
            "shell.grant.detail",
            fallback: "Authenticated endpoint:\n%@\n\nThis allows broad command execution as your macOS user until visible revocation. The working directory is not a sandbox. Commands may run development tools, access the network, change files, and start child processes. CodeBridge stops managed process groups on timeout, disconnect, shutdown, or revocation.\n\nThis does not grant or bypass macOS privacy permissions.",
            shellStatus?.principal_label ?? shellStatus?.principal_id ?? L10n.text("common.unconfigured", fallback: "Unconfigured")
        )
        panel.alertStyle = .critical
        panel.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel"))
        panel.addButton(withTitle: L10n.text("shell.enable", fallback: "Allow Full User Shell"))
        guard panel.runModal() == .alertSecondButtonReturn else { return }
        runPermissionMutation(
            successMessage: L10n.text("shell.success", fallback: "Shell access is on until you revoke it.")
        ) { [grantShellAction] in
            _ = try grantShellAction()
        }
    }

    func confirmAndRevokeShellAccess() {
        guard let live = liveShellGrant else { return }
        let panel = NSAlert()
        panel.messageText = L10n.text("shell.revoke.title", fallback: "Revoke Shell access?")
        panel.informativeText = L10n.format(
            "shell.revoke.detail",
            fallback: "Grant: %@\nCreated: %@\nAuthenticated endpoint:\n%@\n\nScope: full command execution as your macOS user. The working directory is only a starting directory, not a sandbox.\n\nRevocation cancels active commands and blocks future calls but cannot undo completed effects.",
            live.grant_id, live.created_at, live.principal_label
        )
        panel.alertStyle = .critical
        panel.addButton(withTitle: L10n.text("shell.keep", fallback: "Keep Access"))
        panel.addButton(withTitle: L10n.text("shell.revoke.active", fallback: "Revoke and Stop Active Commands"))
        guard panel.runModal() == .alertSecondButtonReturn else { return }
        let grantID = live.grant_id
        runPermissionMutation(
            successMessage: L10n.text("shell.revoked", fallback: "Shell access was revoked and active commands were stopped.")
        ) { [revokeShellAction] in
            _ = try revokeShellAction(grantID)
        }
    }

    func confirmAndGrantComputerAccess(input: Bool) {
        let alert = NSAlert()
        alert.alertStyle = input ? .critical : .warning
        alert.messageText = input
            ? L10n.text("desktop.confirm.control.title", fallback: "Allow remote viewing and control?")
            : L10n.text("desktop.confirm.observe.title", fallback: "Allow remote screen viewing?")
        alert.informativeText = input
            ? L10n.text("desktop.confirm.control.detail", fallback: "The authenticated endpoint may view all selected displays and send mouse and keyboard input until you revoke access. Physical input or the emergency stop takes control immediately. macOS privacy permissions remain separate.")
            : L10n.text("desktop.confirm.observe.detail", fallback: "The authenticated endpoint may capture selected displays until you revoke access. This does not allow keyboard or mouse input and does not bypass Screen Recording permission.")
        alert.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel"))
        alert.addButton(withTitle: L10n.text("common.allow", fallback: "Allow"))
        guard alert.runModal() == .alertSecondButtonReturn else { return }
        runPermissionMutation(
            successMessage: input
                ? L10n.text("desktop.scope.control", fallback: "Viewing and input control")
                : L10n.text("desktop.scope.observe", fallback: "Screen viewing only")
        ) { [grantComputerAction] in
            _ = try grantComputerAction(input)
        }
    }

    func revokeComputerAccess() {
        guard let grantID = liveComputerGrant?.grant_id else { return }
        runPermissionMutation(
            successMessage: L10n.text("desktop.authority.disabled", fallback: "CodeBridge desktop access is off. macOS permissions alone never authorize ChatGPT.")
        ) { [revokeComputerAction] in
            _ = try revokeComputerAction(grantID)
        }
    }

    func resumeComputerSession(_ sessionID: String) {
        do {
            _ = try engine?.humanResume(computerSessionID: sessionID)
            refreshComputerSessionsFromEngine()
        } catch {
            permissionsBanner = String(describing: error)
            permissionsBannerIsError = true
        }
    }

    func emergencyStopComputer() {
        engine?.emergencyStop()
        refreshComputerSessionsFromEngine()
        permissionsBanner = L10n.text("computer.stopped.title", fallback: "CodeBridge Computer stopped")
        permissionsBannerIsError = false
    }

    func openSystemPrivacyPane(_ anchor: String) {
        guard let url = URL(string: "x-apple.systempreferences:com.apple.preference.security?\(anchor)") else { return }
        NSWorkspace.shared.open(url)
    }

    private func runPermissionMutation(successMessage: String, operation: @escaping @Sendable () throws -> Void) {
        permissionsLoading = true
        permissionsBanner = nil
        worker.async { [weak self] in
            let result = Result { try operation() }
            DispatchQueue.main.async {
                guard let self else { return }
                self.permissionsLoading = false
                switch result {
                case .success:
                    self.permissionsBanner = successMessage
                    self.permissionsBannerIsError = false
                    self.refreshPermissions(silent: true)
                    self.refreshOverview()
                case .failure(let error):
                    self.permissionsBanner = String(describing: error)
                    self.permissionsBannerIsError = true
                }
            }
        }
    }

    // MARK: - Projects & Sessions

    func refreshProjects(silent: Bool = false, selectID: String? = nil) {
        guard !projectsLoading else { return }
        projectsLoading = true
        if !silent { projectsError = nil }
        let loader = loadProjectsAction
        worker.async { [weak self] in
            let result = Result { try loader() }
            DispatchQueue.main.async {
                guard let self else { return }
                self.projectsLoading = false
                switch result {
                case .success(let list):
                    self.projects = list
                    self.projectsError = nil
                    if let selectID, list.contains(where: { $0.project_id == selectID }) {
                        self.selectedProjectID = selectID
                    } else if let current = self.selectedProjectID, list.contains(where: { $0.project_id == current }) {
                        // preserve current selection
                    } else {
                        self.selectedProjectID = list.first?.project_id
                    }
                    self.loadSessionsForSelectedProject()
                case .failure(let error):
                    if !silent {
                        self.projectsError = String(describing: error)
                    }
                }
            }
        }
    }

    func selectProject(_ projectID: String) {
        selectedProjectID = projectID
        loadSessionsForSelectedProject()
    }

    func loadSessionsForSelectedProject() {
        guard let projectID = selectedProject?.project_id else {
            projectSessions = []
            return
        }
        let loader = loadProjectSessionsAction
        worker.async { [weak self] in
            let result = Result { try loader(projectID) }
            DispatchQueue.main.async {
                guard let self, self.selectedProject?.project_id == projectID else { return }
                if case .success(let list) = result {
                    self.projectSessions = list
                }
            }
        }
    }

    func promptAndAddProject() {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = false
        panel.canCreateDirectories = false
        panel.prompt = L10n.text("projects.choose", fallback: "Choose")
        guard panel.runModal() == .OK, let url = panel.url else { return }
        let defaultName = url.lastPathComponent.isEmpty ? "Project" : url.lastPathComponent
        guard let name = Self.promptForText(
            title: L10n.text("projects.add.prompt", fallback: "Project name"),
            initialValue: defaultName
        ), !name.isEmpty else { return }
        let root = url.path
        projectsLoading = true
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { try self.addProjectAction(root, name) }
            DispatchQueue.main.async {
                self.projectsLoading = false
                switch result {
                case .success(let created):
                    self.refreshProjects(silent: false, selectID: created.project_id)
                case .failure(let error):
                    self.projectsError = String(describing: error)
                }
            }
        }
    }

    func promptAndRenameProject(_ project: ProjectRecord) {
        guard let name = Self.promptForText(
            title: L10n.text("projects.rename.prompt", fallback: "Rename project"),
            initialValue: project.name
        ), !name.isEmpty else { return }
        let id = project.project_id
        projectsLoading = true
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { try self.renameProjectAction(id, name) }
            DispatchQueue.main.async {
                self.projectsLoading = false
                switch result {
                case .success:
                    self.refreshProjects(silent: false, selectID: id)
                case .failure(let error):
                    self.projectsError = String(describing: error)
                }
            }
        }
    }

    func confirmAndArchiveProject(_ project: ProjectRecord) {
        let alert = NSAlert()
        alert.alertStyle = .warning
        alert.messageText = L10n.format("projects.archive.title", fallback: "Remove %@ from CodeBridge?", project.name)
        alert.informativeText = L10n.text("projects.archive.detail", fallback: "Your files on disk will not be deleted. Idle sessions for this project will be archived.")
        alert.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel"))
        alert.addButton(withTitle: L10n.text("common.remove", fallback: "Remove"))
        guard alert.runModal() == .alertSecondButtonReturn else { return }
        let id = project.project_id
        projectsLoading = true
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { try self.archiveProjectAction(id) }
            DispatchQueue.main.async {
                self.projectsLoading = false
                switch result {
                case .success:
                    self.refreshProjects(silent: false)
                case .failure(let error):
                    self.projectsError = String(describing: error)
                }
            }
        }
    }

    func promptAndOpenSession(for project: ProjectRecord) {
        guard let title = Self.promptForText(
            title: L10n.text("sessions.new.prompt", fallback: "Session title"),
            initialValue: ""
        ) else { return }
        let id = project.project_id
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { try self.openProjectSessionAction(id, title) }
            DispatchQueue.main.async {
                switch result {
                case .success:
                    self.loadSessionsForSelectedProject()
                case .failure(let error):
                    self.projectsError = String(describing: error)
                }
            }
        }
    }

    func archiveProjectSession(_ session: ProjectSessionRecord) {
        let id = session.session_id
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { try self.archiveProjectSessionAction(id) }
            DispatchQueue.main.async {
                switch result {
                case .success:
                    self.loadSessionsForSelectedProject()
                case .failure(let error):
                    self.projectsError = String(describing: error)
                }
            }
        }
    }

    func revealInFinder(_ path: String) {
        NSWorkspace.shared.selectFile(nil, inFileViewerRootedAtPath: path)
    }

    // MARK: - Tunnel & Connections

    func refreshTunnel() {
        guard !tunnelLoading else { return }
        tunnelLoading = true
        let loader = loadTunnelStatus
        worker.async { [weak self] in
            let outcome = loader()
            DispatchQueue.main.async {
                guard let self else { return }
                self.tunnelLoading = false
                if let status = outcome.status {
                    self.tunnelStatus = status
                    self.tunnelError = nil
                    if !self.tunnelIDDirty {
                        self.tunnelIDInput = status.tunnel_id ?? ""
                    }
                } else {
                    self.tunnelError = outcome.error
                }
            }
        }
    }

    func applyTunnelConfiguration() {
        guard !tunnelApplying else { return }
        let trimmedID = tunnelIDInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let pastedKey = tunnelKeyInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let existingKeyFile = tunnelStatus?.api_key_file ?? ""
        guard !trimmedID.isEmpty else {
            tunnelFeedback = L10n.text("tunnel.error.id_required", fallback: "Enter the tunnel identifier.")
            tunnelFeedbackIsError = true
            return
        }
        tunnelApplying = true
        tunnelFeedback = nil
        tunnelFeedbackIsError = false
        let action = configureTunnelAction
        worker.async { [weak self] in
            do {
                let keyFile: String
                if !pastedKey.isEmpty {
                    keyFile = try Self.writeTunnelAPIKeyFile(pastedKey)
                } else if !existingKeyFile.isEmpty, FileManager.default.fileExists(atPath: existingKeyFile) {
                    keyFile = existingKeyFile
                } else {
                    throw NSError(
                        domain: "CodeBridgeTunnel",
                        code: 1,
                        userInfo: [NSLocalizedDescriptionKey: L10n.text("tunnel.error.key_required", fallback: "Paste the runtime API key: no usable key file is configured yet.")]
                    )
                }
                let outcome = action(trimmedID, keyFile)
                DispatchQueue.main.async {
                    guard let self else { return }
                    self.tunnelApplying = false
                    if let status = outcome.status {
                        self.tunnelStatus = status
                        self.tunnelKeyInput = ""
                        self.tunnelIDDirty = false
                        self.tunnelError = nil
                        self.tunnelFeedback = L10n.format(
                            "tunnel.success",
                            fallback: "Tunnel switched to %@; the tunnel is reconnecting.",
                            trimmedID
                        )
                        self.tunnelFeedbackIsError = false
                        DispatchQueue.main.asyncAfter(deadline: .now() + 2.0) { [weak self] in
                            self?.refreshTunnel()
                            self?.refreshOverview()
                        }
                    } else {
                        self.tunnelFeedback = outcome.error ?? L10n.text("tunnel.error.switch_failed", fallback: "Switch failed.")
                        self.tunnelFeedbackIsError = true
                        self.refreshTunnel()
                    }
                }
            } catch {
                DispatchQueue.main.async {
                    guard let self else { return }
                    self.tunnelApplying = false
                    self.tunnelFeedback = error.localizedDescription
                    self.tunnelFeedbackIsError = true
                }
            }
        }
    }

    // MARK: - Default Live Loaders & Helpers

    nonisolated static func defaultLoadOverview() -> DaemonOverviewSnapshot {
        var snapshot = DaemonOverviewSnapshot()
        snapshot.updatedAt = Date()
        snapshot.daemonBinaryInstalled = FileManager.default.isExecutableFile(atPath: DaemonInstaller.shared.daemonURL.path)
        if let job = try? DaemonLaunchctl.inspect(label: HostIPCPaths.daemonLaunchAgentLabel) {
            snapshot.launchAgentPID = job.pid.map { Int($0) }
            snapshot.launchAgentState = job.state
        }
        let client = HostIPCClient(configuration: .init(
            socketPath: HostIPCPaths.socketPath,
            role: HostIPCRole.app,
            capabilities: ["host", "runtime"],
            timeout: 3
        ))
        defer { client.close() }
        do {
            _ = try client.connect()
            let health = try client.runtimeHealth()
            snapshot.connected = true
            snapshot.storeWired = health["store_wired"]?.boolValue ?? false
            snapshot.schemaVersion = health["schema_version"]?.intValue ?? 0
            snapshot.runsActive = health["runs_active"]?.intValue ?? 0
            snapshot.sessionsOpen = health["sessions_open"]?.intValue ?? 0
            snapshot.approvalsPending = health["approvals_pending"]?.intValue ?? 0
            snapshot.computerSessionsCount = health["computer_sessions"]?.arrayValue?.count ?? 0
            snapshot.browserSessionsCount = health["browser_sessions"]?.arrayValue?.count ?? 0
            if let host = health["host"] {
                snapshot.hostReporting = host["reporting"]?.boolValue ?? false
                snapshot.hostEnvironment = host["environment"]?.stringValue ?? "unknown"
            }
            if let guardState = health["computer_tcc_guard"] {
                snapshot.daemonTCCSafe = guardState["safe"]?.boolValue
            }
            if let tunnel = health["tunnel"] {
                snapshot.tunnelState = tunnel["state"]?.stringValue ?? "not_configured"
                snapshot.tunnelConfigured = tunnel["configured"]?.boolValue ?? false
                snapshot.tunnelRestarts = tunnel["restarts"]?.intValue ?? 0
            }
        } catch {
            snapshot.connected = false
            snapshot.errorMessage = String(describing: error)
        }
        return snapshot
    }

    nonisolated static func defaultInstallDaemon() throws -> String {
        let installed = try DaemonInstaller.shared.install()
        let snapshot = try DaemonLaunchctl.inspect(label: HostIPCPaths.daemonLaunchAgentLabel)
        let pidText = snapshot.pid.map { "PID \($0)" } ?? "starting"
        return L10n.format(
            "desktop.service.installed_summary",
            fallback: "Background service active (%@) · Team %@",
            pidText,
            installed.teamIdentifier ?? "-"
        )
    }

    nonisolated static func defaultUninstallDaemon() throws -> String {
        try DaemonInstaller.shared.uninstall()
        return L10n.text("desktop.service.uninstalled_summary", fallback: "Background service removed (runtime data preserved).")
    }

    /// Writes the tunnel control-plane runtime key strictly to a 0600 file in the 0700 private directory.
    nonisolated static func writeTunnelAPIKeyFile(_ key: String) throws -> String {
        let fm = FileManager.default
        let directory = URL(fileURLWithPath: HostIPCPaths.privateDirectory, isDirectory: true)
        try fm.createDirectory(at: directory, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        try fm.setAttributes([.posixPermissions: 0o700], ofItemAtPath: directory.path)
        let target = URL(fileURLWithPath: HostIPCPaths.tunnelAPIKeyPath)
        let staged = directory.appendingPathComponent(".tunnel-api-key.\(UUID().uuidString)")
        guard fm.createFile(atPath: staged.path, contents: Data((key + "\n").utf8), attributes: [.posixPermissions: 0o600]) else {
            throw NSError(domain: "CodeBridgeTunnel", code: 2, userInfo: [NSLocalizedDescriptionKey: "Failed to stage API key file"])
        }
        do {
            if fm.fileExists(atPath: target.path) {
                try fm.removeItem(at: target)
            }
            try fm.moveItem(at: staged, to: target)
            try fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: target.path)
        } catch {
            try? fm.removeItem(at: staged)
            throw error
        }
        return target.path
    }

    private static func promptForText(title: String, initialValue: String) -> String? {
        let alert = NSAlert()
        alert.messageText = title
        let field = NSTextField(string: initialValue)
        field.frame = NSRect(x: 0, y: 0, width: 340, height: 24)
        alert.accessoryView = field
        alert.addButton(withTitle: L10n.text("common.save", fallback: "Save"))
        alert.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel"))
        alert.window.initialFirstResponder = field
        return alert.runModal() == .alertFirstButtonReturn
            ? field.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
            : nil
    }
}
