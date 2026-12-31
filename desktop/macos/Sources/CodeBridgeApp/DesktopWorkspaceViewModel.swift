import AppKit
import ApplicationServices
import CFNetwork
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

    func isEffectivelyEqual(to other: DaemonOverviewSnapshot) -> Bool {
        connected == other.connected
            && errorMessage == other.errorMessage
            && storeWired == other.storeWired
            && schemaVersion == other.schemaVersion
            && runsActive == other.runsActive
            && sessionsOpen == other.sessionsOpen
            && approvalsPending == other.approvalsPending
            && computerSessionsCount == other.computerSessionsCount
            && browserSessionsCount == other.browserSessionsCount
            && daemonTCCSafe == other.daemonTCCSafe
            && hostReporting == other.hostReporting
            && hostEnvironment == other.hostEnvironment
            && tunnelState == other.tunnelState
            && tunnelConfigured == other.tunnelConfigured
            && tunnelRestarts == other.tunnelRestarts
            && launchAgentPID == other.launchAgentPID
            && launchAgentState == other.launchAgentState
            && daemonBinaryInstalled == other.daemonBinaryInstalled
    }
}

/// Sub-tab inside the Connections workspace pane.
enum ConnectionsChannelTab: String, CaseIterable, Identifiable {
    case embeddedHTTP
    case connectedApps
    case remoteHub
    case openaiTunnel
    case localService
    case pluginsSkills

    var id: String { rawValue }
}

/// Unified view model item for the Connections → Connected Apps tab.
/// Merges ephemeral live HTTP/SSE MCP sessions with persisted OAuth 2.1 paired
/// apps and active OpenAI Tunnel so apps like Muse & Gemini Web remain visible
/// across idle gaps and daemon restarts without duplication.
struct UnifiedConnectedApp: Identifiable, Equatable {
    enum ConnectionState: Equatable {
        case live        // Active MCP session or running OpenAI Tunnel right now
        case authorized  // OAuth 2.1 app with active grant, currently idle/standby
        case registered  // Registered static/DCR OAuth client awaiting first authorization
    }

    let id: String
    let displayName: String
    let accountNote: String?
    let appearance: CallerDisplayInfo
    let state: ConnectionState
    let liveClient: ConnectedMCPClient?
    let oauthClient: OAuthPublicClient?
    let isOpenAITunnel: Bool

    var displayTitleWithNote: String {
        guard let note = accountNote?.trimmingCharacters(in: .whitespacesAndNewlines), !note.isEmpty else {
            return displayName
        }
        return "\(displayName) · \(note)"
    }
}

/// Exportable archive / folder kinds served by `hub.export_package`.
enum ClientPackageExportKind: String, CaseIterable, Identifiable {
    case geminiSkills = "gemini_skills"
    case geminiSkillsDir = "gemini_skills_dir"
    case geminiChromeExt = "gemini_chrome_ext"
    case geminiChromeExtDir = "gemini_chrome_ext_dir"
    case chatgptUnified = "chatgpt_unified"
    case chatgptPlugin = "chatgpt_plugin"

    var id: String { rawValue }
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
    typealias PrincipalsLoader = @Sendable () throws -> [PrincipalInfo]
    typealias FilesStatusLoader = @Sendable () throws -> NativeFileTrustStatus
    typealias FilesStatusForPrincipalLoader = @Sendable (_ callerClass: String, _ principalID: String?) throws -> NativeFileTrustStatus
    typealias FilesGrantAction = @Sendable (_ roots: [String], _ actions: [String], _ confirmBroad: Bool) throws -> NativeFileTrustGrant
    typealias FilesGrantForPrincipalAction = @Sendable (_ callerClass: String, _ principalID: String?, _ roots: [String], _ actions: [String], _ confirmBroad: Bool) throws -> NativeFileTrustGrant
    typealias FilesRevokeAction = @Sendable (_ grantID: String) throws -> NativeFileTrustGrant
    typealias ShellStatusLoader = @Sendable () throws -> NativeShellTrustStatus
    typealias ShellStatusForPrincipalLoader = @Sendable (_ callerClass: String, _ principalID: String?) throws -> NativeShellTrustStatus
    typealias ShellGrantAction = @Sendable () throws -> NativeShellTrustGrant
    typealias ShellGrantForPrincipalAction = @Sendable (_ callerClass: String, _ principalID: String?) throws -> NativeShellTrustGrant
    typealias ShellRevokeAction = @Sendable (_ grantID: String) throws -> NativeShellTrustGrant
    typealias ComputerStatusLoader = @Sendable () throws -> NativeComputerTrustStatus
    typealias ComputerStatusForPrincipalLoader = @Sendable (_ callerClass: String, _ principalID: String?) throws -> NativeComputerTrustStatus
    typealias ComputerGrantAction = @Sendable (_ input: Bool) throws -> NativeComputerGrantRecord
    typealias ComputerGrantForPrincipalAction = @Sendable (_ callerClass: String, _ principalID: String?, _ input: Bool) throws -> NativeComputerGrantRecord
    typealias ComputerRevokeAction = @Sendable (_ grantID: String) throws -> NativeComputerGrantRecord
    typealias ProjectsLoader = @Sendable () throws -> [ProjectRecord]
    typealias ProjectsForHostLoader = @Sendable (_ hostID: String?) throws -> [ProjectRecord]
    typealias ProjectAddAction = @Sendable (_ root: String, _ name: String) throws -> ProjectRecord
    typealias ProjectAddForHostAction = @Sendable (_ root: String, _ name: String, _ writable: Bool, _ hostID: String?) throws -> ProjectRecord
    typealias ProjectRenameAction = @Sendable (_ id: String, _ name: String) throws -> ProjectRecord
    typealias ProjectRenameForHostAction = @Sendable (_ id: String, _ name: String, _ hostID: String?) throws -> ProjectRecord
    typealias ProjectArchiveAction = @Sendable (_ id: String) throws -> ProjectRecord
    typealias ProjectArchiveForHostAction = @Sendable (_ id: String, _ hostID: String?) throws -> ProjectRecord
    typealias ProjectSessionsLoader = @Sendable (_ projectID: String) throws -> [ProjectSessionRecord]
    typealias ProjectSessionsForHostLoader = @Sendable (_ projectID: String, _ hostID: String?) throws -> [ProjectSessionRecord]
    typealias ProjectSessionOpenAction = @Sendable (_ projectID: String, _ title: String) throws -> ProjectSessionRecord
    typealias ProjectSessionOpenForHostAction = @Sendable (_ projectID: String, _ title: String, _ hostID: String?) throws -> ProjectSessionRecord
    typealias ProjectSessionArchiveAction = @Sendable (_ sessionID: String) throws -> ProjectSessionRecord
    typealias ProjectSessionArchiveForHostAction = @Sendable (_ sessionID: String, _ hostID: String?) throws -> ProjectSessionRecord
    typealias DirectoryBrowserLoader = @Sendable (_ path: String?, _ hostID: String?, _ showHidden: Bool) throws -> DirectoryBrowseResult
    typealias TunnelStatusLoader = @Sendable () -> DaemonClient.TunnelOutcome
    typealias TunnelConfigureAction = @Sendable (_ tunnelID: String, _ apiKeyFile: String) -> DaemonClient.TunnelOutcome
    typealias HubStatusLoader = @Sendable () -> DaemonClient.HubLinkOutcome
    typealias HubConfigureAction = @Sendable (_ params: HubLinkConfigureParams) -> DaemonClient.HubLinkOutcome
    typealias HubDisconnectAction = @Sendable () -> DaemonClient.HubLinkOutcome
    typealias EmbeddedHubStatusLoader = @Sendable () -> DaemonClient.EmbeddedHubOutcome
    typealias EmbeddedHubConfigureAction = @Sendable (_ params: EmbeddedHubConfigureParams) -> DaemonClient.EmbeddedHubOutcome
    typealias HubEmbeddedPeerEnrollAction = @Sendable (_ params: HubEmbeddedPeerEnrollParams) -> DaemonClient.HubEmbeddedPeerEnrollOutcome
    typealias HubEmbeddedPeerRevokeAction = @Sendable (_ hostID: String) -> DaemonClient.HubEmbeddedPeerRevokeOutcome
    typealias HubEmbeddedHostUpdateAction = @Sendable (_ params: HubEmbeddedHostUpdateParams) -> DaemonClient.HubEmbeddedHostUpdateOutcome
    typealias HubTokenRotateAction = @Sendable (_ params: HubTokenRotateParams) -> DaemonClient.HubTokenRotateOutcome
    typealias CloudflareTunnelStatusLoader = @Sendable () -> DaemonClient.CloudflareTunnelOutcome
    typealias CloudflareTunnelConfigureAction = @Sendable (_ params: CloudflareTunnelConfigureParams) -> DaemonClient.CloudflareTunnelOutcome
    typealias CloudflareLatencyProbeAction = @Sendable (_ params: CloudflareLatencyProbeParams) -> DaemonClient.CloudflareLatencyProbeOutcome
    typealias HubOAuthClientCreateAction = @Sendable (_ params: HubOAuthClientCreateParams) -> DaemonClient.HubOAuthClientCreateOutcome
    typealias HubOAuthClientUpdateAction = @Sendable (_ params: HubOAuthClientUpdateParams) -> DaemonClient.HubOAuthClientUpdateOutcome
    typealias HubOAuthClientDeleteAction = @Sendable (_ clientID: String) -> DaemonClient.HubOAuthClientDeleteOutcome
    typealias ChannelsReconnectAction = @Sendable (_ targets: [String], _ reason: String) -> DaemonClient.HubReconnectOutcome
    typealias ExportPackageAction = @Sendable (_ params: HubExportPackageParams) -> DaemonClient.HubExportPackageOutcome
    typealias DaemonInstallAction = @Sendable () throws -> String
    typealias DaemonUninstallAction = @Sendable () throws -> String

    // MARK: - Navigation & Shared Children

    @Published var selectedSection: DesktopSection = .overview
    @Published var selectedConnectionsTab: ConnectionsChannelTab = .embeddedHTTP
    @Published var showCommandPalette: Bool = false
    @Published var sidebarToggleToken: Int = 0
    @Published var searchFocusToken: Int = 0
    @Published var projectsSearchQuery: String = ""
    let recordsViewModel: RecordsViewModel
    let preferences: DesktopPreferences
    private weak var engine: ComputerEngine?

    // MARK: - Overview & Service State

    @Published var overview = DaemonOverviewSnapshot() {
        didSet {
            if overview.tunnelState != oldValue.tunnelState {
                connectedAppsRevision &+= 1
                syncConnectedAppsToRecords()
            }
        }
    }
    @Published var overviewLoading = false
    @Published var networkOffline = false
    @Published var reconnectingTargets: Set<String> = []
    @Published var serviceActionBusy = false
    @Published var serviceActionMessage: String?
    @Published var serviceActionIsError = false

    // MARK: - macOS Notifications State

    @Published var notificationAuthState: NotificationAuthState = .unknown
    @Published var notificationStatusText: String = L10n.text("notifications.state.unchecked", fallback: "Not checked")
    @Published var notificationFeedback: String?
    @Published var notificationFeedbackIsError = false

    // MARK: - Permissions State

    @Published var principals: [PrincipalInfo] = []
    @Published var selectedPrincipalID: String = ""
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
    @Published var selectedProjectHostFilter: String = "*"
    @Published var selectedProjectKey: String?
    @Published var selectedProjectID: String?
    @Published var projectSessions: [ProjectSessionRecord] = []
    @Published var projectsLoading = false
    @Published var projectsError: String?
    @Published var showAddProjectSheet = false
    @Published var addProjectTargetHostID = ""
    @Published var addProjectPath = ""
    @Published var addProjectName = ""
    @Published var addProjectWritable = true
    @Published var addProjectSheetError: String?
    @Published var addProjectSubmitting = false
    @Published var showRemoteDirBrowser = false
    @Published var remoteDirBrowserPath = ""
    @Published var remoteDirBrowserParent: String?
    @Published var remoteDirBrowserRoots: [DirectoryBrowseRoot] = []
    @Published var remoteDirBrowserEntries: [DirectoryBrowseEntry] = []
    @Published var remoteDirBrowserTruncated = false
    @Published var remoteDirBrowserLoading = false
    @Published var remoteDirBrowserError: String?
    @Published var remoteDirBrowserShowHidden = false
    @Published var remoteDirBrowserSearch = ""
    @Published var remoteDirBrowserSelectedPath: String?

    // MARK: - Connections & Tunnel State

    @Published var tunnelStatus: TunnelStatusResult? {
        didSet {
            connectedAppsRevision &+= 1
            syncConnectedAppsToRecords()
        }
    }
    @Published var tunnelError: String?
    @Published var tunnelLoading = false
    @Published var tunnelApplying = false
    @Published var tunnelIDInput: String = ""
    @Published var tunnelKeyInput: String = ""
    @Published var tunnelIDDirty = false
    @Published var tunnelFeedback: String?
    @Published var tunnelFeedbackIsError = false
    @Published var copiedMCPConfig = false

    // MARK: - Embedded HTTP MCP Hub State

    @Published var embeddedHubStatus: EmbeddedHubStatusResult? {
        didSet {
            connectedAppsRevision &+= 1
            hostsRevision &+= 1
            syncConnectedAppsToRecords()
            syncHostsToRecords()
        }
    }
    @Published var embeddedHubError: String?
    @Published var embeddedHubLoading = false
    @Published var embeddedHubApplying = false
    @Published var embeddedEnabledInput = false
    @Published var embeddedListenInput: String = "127.0.0.1:8090"
    @Published var embeddedPublicURLInput: String = ""
    @Published var embeddedAcceptPeersInput = false
    @Published var embeddedStatelessInput = false
    @Published var embeddedAllowComputerInput = false
    @Published var embeddedTokenScopeInput: String = "local_mcp"
    @Published var embeddedFormDirty = false
    @Published var embeddedFeedback: String?
    @Published var embeddedFeedbackIsError = false
    @Published var latestEmbeddedToken: String?
    @Published var copiedEmbeddedToken = false
    @Published var copiedEmbeddedHTTPConfig = false
    @Published var latestEmbeddedPeerEnrollCode: String?
    @Published var latestEmbeddedPeerEnrollExpiresAt: String?
    @Published var latestEmbeddedPeerEnrollHubURL: String?
    @Published var embeddedPeerBusy = false
    @Published var embeddedPeerFeedback: String?
    @Published var embeddedPeerFeedbackIsError = false

    // MARK: - Embedded OAuth 2.1 State (Gemini / ChatGPT Web Connectors)

    @Published var embeddedOAuthEnabledInput = false
    @Published var embeddedOAuthUsernameInput: String = "admin"
    @Published var embeddedOAuthPasswordInput: String = ""
    @Published var oauthClientNameInput: String = "Gemini Web"
    @Published var oauthClientNoteInput: String = ""
    @Published var oauthRedirectURIInput: String = ""
    @Published var latestOAuthClientID: String?
    @Published var latestOAuthClientSecret: String?
    @Published var oauthBusy = false
    @Published var oauthFeedback: String?
    @Published var oauthFeedbackIsError = false

    // MARK: - Cloudflare Tunnel State

    @Published var cfTunnelStatus: CloudflareTunnelStatusResult?
    @Published var cfTunnelError: String?
    @Published var cfTunnelLoading = false
    @Published var cfTunnelApplying = false
    @Published var cfEnabledInput = false
    @Published var cfModeInput: String = "quick"
    @Published var cfPublicURLInput: String = ""
    @Published var cfTokenInput: String = ""
    @Published var cfBinaryPathInput: String = ""
    @Published var cfProtocolInput: String = "auto"
    @Published var cfEdgeIPVersionInput: String = "auto"
    @Published var cfProxyURLInput: String = ""
    @Published var cfFormDirty = false
    @Published var cfFeedback: String?
    @Published var cfFeedbackIsError = false
    @Published var copiedCFInstallCommand = false
    @Published var cfLatencyProbing = false
    @Published var cfLatencyResult: CloudflareLatencyProbeResult?
    @Published var cfLatencyError: String?

    // MARK: - Universal Remote MCP Hub Link State

    @Published var hubLinkStatus: HubLinkStatusResult?
    @Published var hubLinkError: String?
    @Published var hubLinkLoading = false
    @Published var hubLinkApplying = false
    @Published var hubURLInput: String = ""
    @Published var hubEnrollmentCodeInput: String = ""
    @Published var hubHostNameInput: String = ""
    @Published var hubAllowComputerInput = false
    @Published var hubFormDirty = false
    @Published var hubFeedback: String?
    @Published var hubFeedbackIsError = false

    // MARK: - Client Plugins & Skills Export State

    @Published var pluginExportAppIDInput: String = "asdk_app_6aebba6fa8c88191bcaec58a39ff7bcf"
    @Published var pluginExportMCPURLInput: String = ""
    @Published var pluginExportPluginNameInput: String = ""
    @Published var pluginExportVersionInput: String = ""
    @Published var pluginExportFormatUnifiedZip: Bool = false
    @Published var pluginExportBusyKind: ClientPackageExportKind?
    @Published var pluginExportFeedback: String?
    @Published var pluginExportFeedbackIsError = false
    @Published var lastExportedPackage: HubExportPackageResult?
    @Published var chromeExtensionInstalledVersion: String?

    // MARK: - Direct GitHub Release Updater State (No GitHub API)

    @Published var updatePhase: ReleaseUpdatePhase = .idle
    @Published var updateBannerDismissedTag: String = ""
    @Published var requestedSettingsTab: SettingsTab?
    private var updateTask: Task<Void, Never>?
    var releaseUpdaterOverride: ReleaseUpdater?

    // MARK: - Optional Overrides (Testing / Demo Snapshots)

    var appVersionOverride: String?
    var daemonBinaryPathOverride: String?
    var mcpSocketPathOverride: String?
    var chromeExtensionInstallPathOverride: String?
    var observePrivacyOverride: (() -> MacOSPrivacyPosture)?

    // MARK: - External Callbacks (Menu Bar / Settings / Modals)

    var onOpenSettings: (() -> Void)?
    var onOpenUpdateSettings: (() -> Void)?
    var onOpenCompletionInbox: (() -> Void)?
    var onOpenBrowseGrants: (() -> Void)?
    var onEnableNotifications: (() -> Void)?
    var onRefreshNotificationStatus: (() -> Void)?
    var onSendTestNotification: (() -> Void)?
    var onActiveSectionChanged: ((DesktopSection) -> Void)?

    // MARK: - Injectable IO Dependencies

    private let loadOverview: OverviewLoader
    private let loadPrincipalsAction: PrincipalsLoader
    private let loadFilesStatusForPrincipal: FilesStatusForPrincipalLoader
    private let grantFilesForPrincipalAction: FilesGrantForPrincipalAction
    private let revokeFilesAction: FilesRevokeAction
    private let loadShellStatusForPrincipal: ShellStatusForPrincipalLoader
    private let grantShellForPrincipalAction: ShellGrantForPrincipalAction
    private let revokeShellAction: ShellRevokeAction
    private let loadComputerStatusForPrincipal: ComputerStatusForPrincipalLoader
    private let grantComputerForPrincipalAction: ComputerGrantForPrincipalAction
    private let revokeComputerAction: ComputerRevokeAction
    private let loadProjectsForHostAction: ProjectsForHostLoader
    private let addProjectForHostAction: ProjectAddForHostAction
    private let renameProjectForHostAction: ProjectRenameForHostAction
    private let archiveProjectForHostAction: ProjectArchiveForHostAction
    private let loadProjectSessionsForHostAction: ProjectSessionsForHostLoader
    private let openProjectSessionForHostAction: ProjectSessionOpenForHostAction
    private let archiveProjectSessionForHostAction: ProjectSessionArchiveForHostAction
    private let browseDirectoriesAction: DirectoryBrowserLoader
    private let loadTunnelStatus: TunnelStatusLoader
    private let configureTunnelAction: TunnelConfigureAction
    private let loadHubStatus: HubStatusLoader
    private let configureHubAction: HubConfigureAction
    private let disconnectHubAction: HubDisconnectAction
    private let loadEmbeddedHubStatus: EmbeddedHubStatusLoader
    private let configureEmbeddedHubAction: EmbeddedHubConfigureAction
    private let createEmbeddedPeerEnrollmentAction: HubEmbeddedPeerEnrollAction
    private let revokeEmbeddedPeerAction: HubEmbeddedPeerRevokeAction
    private let updateEmbeddedHostMetaAction: HubEmbeddedHostUpdateAction
    private let rotateHubTokenAction: HubTokenRotateAction
    private let loadCloudflareTunnelStatus: CloudflareTunnelStatusLoader
    private let configureCloudflareTunnelAction: CloudflareTunnelConfigureAction
    private let probeCloudflareLatencyAction: CloudflareLatencyProbeAction
    private let createOAuthClientAction: HubOAuthClientCreateAction
    private let updateOAuthClientAction: HubOAuthClientUpdateAction
    private let deleteOAuthClientAction: HubOAuthClientDeleteAction
    private let reconnectChannelsAction: ChannelsReconnectAction
    private let exportPackageAction: ExportPackageAction
    private let installDaemonAction: DaemonInstallAction
    private let uninstallDaemonAction: DaemonUninstallAction

    private let worker = DispatchQueue(label: "com.codebridge.app.desktop.workspace", qos: .userInitiated, attributes: .concurrent)
    private var cancellables: Set<AnyCancellable> = []

    // Non-@Published in-flight guards prevent silent refreshes from toggling spinners or forcing redraws.
    private var overviewInFlight = false
    private var embeddedHubInFlight = false
    private var cfTunnelInFlight = false
    private var hubLinkInFlight = false
    private var tunnelInFlight = false
    private var permissionsInFlight = false
    private var projectsInFlight = false
    private var remoteDirBrowserRequestID = 0

    // Adaptive channel health polling while the main window is visible so
    // automatic Cloudflare / Tunnel / Hub reconnect transitions clear live.
    private var windowVisible = false
    private var channelStatusPollWork: DispatchWorkItem?
    private var channelStatusPollInterval: TimeInterval?
    var channelDegradedPollInterval: TimeInterval = 2.5
    var channelIdlePollInterval: TimeInterval = 15.0
    var sectionRefreshCooldown: TimeInterval = 5.0
    private var lastSectionRefreshAt: [DesktopSection: Date] = [:]

    // Revision-keyed O(1) caches for derived collections read frequently during SwiftUI body passes.
    private var connectedAppsRevision: UInt64 = 0
    private var cachedConnectedAppsRevision: UInt64 = .max
    private var cachedConnectedAppsNotes: [String: String] = [:]
    private var cachedConnectedApps: [UnifiedConnectedApp] = []
    private var hostsRevision: UInt64 = 0
    private var cachedHostsRevision: UInt64 = .max
    private var cachedManagedHosts: [EmbeddedHubPeerHost] = []

    // Tracks transient "reconnecting / starting" feedback banners so they
    // disappear immediately as soon as a subsequent status refresh confirms recovery.
    private var serviceActionClearsOnHealthy = false
    private var cfFeedbackClearsOnRunning = false
    private var tunnelFeedbackClearsOnRunning = false
    private var hubFeedbackClearsOnConnected = false

    init(
        recordsViewModel: RecordsViewModel = RecordsViewModel(),
        preferences: DesktopPreferences = .shared,
        engine: ComputerEngine? = nil,
        loadOverview: @escaping OverviewLoader = { DesktopWorkspaceViewModel.defaultLoadOverview() },
        loadPrincipalsAction: @escaping PrincipalsLoader = { try PrincipalsClient().list() },
        loadFilesStatus: FilesStatusLoader? = nil,
        loadFilesStatusForPrincipal: FilesStatusForPrincipalLoader? = nil,
        grantFilesAction: FilesGrantAction? = nil,
        grantFilesForPrincipalAction: FilesGrantForPrincipalAction? = nil,
        revokeFilesAction: @escaping FilesRevokeAction = { try NativeFileTrustClient().revoke(grantID: $0) },
        loadShellStatus: ShellStatusLoader? = nil,
        loadShellStatusForPrincipal: ShellStatusForPrincipalLoader? = nil,
        grantShellAction: ShellGrantAction? = nil,
        grantShellForPrincipalAction: ShellGrantForPrincipalAction? = nil,
        revokeShellAction: @escaping ShellRevokeAction = { try NativeShellTrustClient().revoke(grantID: $0) },
        loadComputerStatus: ComputerStatusLoader? = nil,
        loadComputerStatusForPrincipal: ComputerStatusForPrincipalLoader? = nil,
        grantComputerAction: ComputerGrantAction? = nil,
        grantComputerForPrincipalAction: ComputerGrantForPrincipalAction? = nil,
        revokeComputerAction: @escaping ComputerRevokeAction = { try NativeComputerTrustClient().revoke(grantID: $0) },
        loadProjectsAction: ProjectsLoader? = nil,
        loadProjectsForHostAction: ProjectsForHostLoader? = nil,
        addProjectAction: ProjectAddAction? = nil,
        addProjectForHostAction: ProjectAddForHostAction? = nil,
        renameProjectAction: ProjectRenameAction? = nil,
        renameProjectForHostAction: ProjectRenameForHostAction? = nil,
        archiveProjectAction: ProjectArchiveAction? = nil,
        archiveProjectForHostAction: ProjectArchiveForHostAction? = nil,
        loadProjectSessionsAction: ProjectSessionsLoader? = nil,
        loadProjectSessionsForHostAction: ProjectSessionsForHostLoader? = nil,
        openProjectSessionAction: ProjectSessionOpenAction? = nil,
        openProjectSessionForHostAction: ProjectSessionOpenForHostAction? = nil,
        archiveProjectSessionAction: ProjectSessionArchiveAction? = nil,
        archiveProjectSessionForHostAction: ProjectSessionArchiveForHostAction? = nil,
        browseDirectoriesAction: DirectoryBrowserLoader? = nil,
        loadTunnelStatus: @escaping TunnelStatusLoader = { DaemonClient.tunnelStatus() },
        configureTunnelAction: @escaping TunnelConfigureAction = { DaemonClient.tunnelConfigure(tunnelID: $0, apiKeyFile: $1) },
        loadHubStatus: @escaping HubStatusLoader = { DaemonClient.hubStatus() },
        configureHubAction: @escaping HubConfigureAction = { DaemonClient.hubConfigure($0) },
        disconnectHubAction: @escaping HubDisconnectAction = { DaemonClient.hubDisconnect() },
        loadEmbeddedHubStatus: @escaping EmbeddedHubStatusLoader = { DaemonClient.hubEmbeddedStatus() },
        configureEmbeddedHubAction: @escaping EmbeddedHubConfigureAction = { DaemonClient.hubEmbeddedConfigure($0) },
        createEmbeddedPeerEnrollmentAction: @escaping HubEmbeddedPeerEnrollAction = { DaemonClient.hubEmbeddedPeerEnroll($0) },
        revokeEmbeddedPeerAction: @escaping HubEmbeddedPeerRevokeAction = { DaemonClient.hubEmbeddedPeerRevoke(hostID: $0) },
        updateEmbeddedHostMetaAction: @escaping HubEmbeddedHostUpdateAction = { DaemonClient.hubEmbeddedHostUpdate($0) },
        rotateHubTokenAction: @escaping HubTokenRotateAction = { DaemonClient.hubTokenRotate($0) },
        loadCloudflareTunnelStatus: @escaping CloudflareTunnelStatusLoader = { DaemonClient.hubCloudflareStatus() },
        configureCloudflareTunnelAction: @escaping CloudflareTunnelConfigureAction = { DaemonClient.hubCloudflareConfigure($0) },
        probeCloudflareLatencyAction: @escaping CloudflareLatencyProbeAction = { DaemonClient.hubCloudflareProbe($0) },
        createOAuthClientAction: @escaping HubOAuthClientCreateAction = { DaemonClient.hubOAuthClientCreate($0) },
        updateOAuthClientAction: @escaping HubOAuthClientUpdateAction = { DaemonClient.hubOAuthClientUpdate($0) },
        deleteOAuthClientAction: @escaping HubOAuthClientDeleteAction = { DaemonClient.hubOAuthClientDelete(clientID: $0) },
        reconnectChannelsAction: @escaping ChannelsReconnectAction = { DaemonClient.hubReconnect(targets: $0, reason: $1) },
        exportPackageAction: @escaping ExportPackageAction = { DaemonClient.hubExportPackage($0) },
        installDaemonAction: @escaping DaemonInstallAction = { try DesktopWorkspaceViewModel.defaultInstallDaemon() },
        uninstallDaemonAction: @escaping DaemonUninstallAction = { try DesktopWorkspaceViewModel.defaultUninstallDaemon() }
    ) {
        self.recordsViewModel = recordsViewModel
        self.preferences = preferences
        if let savedScope = Self.normalizedEmbeddedTokenScope(preferences.embeddedTokenScope) {
            self.embeddedTokenScopeInput = savedScope
        }
        self.engine = engine
        self.loadOverview = loadOverview
        self.loadPrincipalsAction = loadPrincipalsAction
        if let loadFilesStatusForPrincipal {
            self.loadFilesStatusForPrincipal = loadFilesStatusForPrincipal
        } else if let loadFilesStatus {
            self.loadFilesStatusForPrincipal = { _, _ in try loadFilesStatus() }
        } else {
            self.loadFilesStatusForPrincipal = { callerClass, principalID in
                try NativeFileTrustClient().status(callerClass: callerClass, principalID: principalID)
            }
        }
        if let grantFilesForPrincipalAction {
            self.grantFilesForPrincipalAction = grantFilesForPrincipalAction
        } else if let grantFilesAction {
            self.grantFilesForPrincipalAction = { _, _, roots, actions, broad in
                try grantFilesAction(roots, actions, broad)
            }
        } else {
            self.grantFilesForPrincipalAction = { callerClass, principalID, roots, actions, broad in
                try NativeFileTrustClient().grant(callerClass: callerClass, principalID: principalID, roots: roots, actions: actions, confirmBroad: broad)
            }
        }
        self.revokeFilesAction = revokeFilesAction
        if let loadShellStatusForPrincipal {
            self.loadShellStatusForPrincipal = loadShellStatusForPrincipal
        } else if let loadShellStatus {
            self.loadShellStatusForPrincipal = { _, _ in try loadShellStatus() }
        } else {
            self.loadShellStatusForPrincipal = { callerClass, principalID in
                try NativeShellTrustClient().status(callerClass: callerClass, principalID: principalID)
            }
        }
        if let grantShellForPrincipalAction {
            self.grantShellForPrincipalAction = grantShellForPrincipalAction
        } else if let grantShellAction {
            self.grantShellForPrincipalAction = { _, _ in try grantShellAction() }
        } else {
            self.grantShellForPrincipalAction = { callerClass, principalID in
                try NativeShellTrustClient().grant(callerClass: callerClass, principalID: principalID, confirmFullUserShell: true)
            }
        }
        self.revokeShellAction = revokeShellAction
        if let loadComputerStatusForPrincipal {
            self.loadComputerStatusForPrincipal = loadComputerStatusForPrincipal
        } else if let loadComputerStatus {
            self.loadComputerStatusForPrincipal = { _, _ in try loadComputerStatus() }
        } else {
            self.loadComputerStatusForPrincipal = { callerClass, principalID in
                try NativeComputerTrustClient().status(callerClass: callerClass, principalID: principalID)
            }
        }
        if let grantComputerForPrincipalAction {
            self.grantComputerForPrincipalAction = grantComputerForPrincipalAction
        } else if let grantComputerAction {
            self.grantComputerForPrincipalAction = { _, _, input in try grantComputerAction(input) }
        } else {
            self.grantComputerForPrincipalAction = { callerClass, principalID, input in
                try NativeComputerTrustClient().grant(input: input, callerClass: callerClass, principalID: principalID)
            }
        }
        self.revokeComputerAction = revokeComputerAction
        if let loadProjectsForHostAction {
            self.loadProjectsForHostAction = loadProjectsForHostAction
        } else if let loadProjectsAction {
            self.loadProjectsForHostAction = { _ in try loadProjectsAction() }
        } else {
            self.loadProjectsForHostAction = { hostID in try ProjectManagementClient().projects(includeArchived: false, hostID: hostID) }
        }
        if let addProjectForHostAction {
            self.addProjectForHostAction = addProjectForHostAction
        } else if let addProjectAction {
            self.addProjectForHostAction = { root, name, _, _ in try addProjectAction(root, name) }
        } else {
            self.addProjectForHostAction = { root, name, writable, hostID in
                try ProjectManagementClient().add(root: root, name: name, writable: writable, hostID: hostID)
            }
        }
        if let renameProjectForHostAction {
            self.renameProjectForHostAction = renameProjectForHostAction
        } else if let renameProjectAction {
            self.renameProjectForHostAction = { id, name, _ in try renameProjectAction(id, name) }
        } else {
            self.renameProjectForHostAction = { id, name, hostID in
                try ProjectManagementClient().rename(id: id, name: name, hostID: hostID)
            }
        }
        if let archiveProjectForHostAction {
            self.archiveProjectForHostAction = archiveProjectForHostAction
        } else if let archiveProjectAction {
            self.archiveProjectForHostAction = { id, _ in try archiveProjectAction(id) }
        } else {
            self.archiveProjectForHostAction = { id, hostID in
                try ProjectManagementClient().archiveProject(id: id, hostID: hostID)
            }
        }
        if let loadProjectSessionsForHostAction {
            self.loadProjectSessionsForHostAction = loadProjectSessionsForHostAction
        } else if let loadProjectSessionsAction {
            self.loadProjectSessionsForHostAction = { id, _ in try loadProjectSessionsAction(id) }
        } else {
            self.loadProjectSessionsForHostAction = { id, hostID in
                try ProjectManagementClient().sessions(projectID: id, includeArchived: true, hostID: hostID)
            }
        }
        if let openProjectSessionForHostAction {
            self.openProjectSessionForHostAction = openProjectSessionForHostAction
        } else if let openProjectSessionAction {
            self.openProjectSessionForHostAction = { id, title, _ in try openProjectSessionAction(id, title) }
        } else {
            self.openProjectSessionForHostAction = { id, title, hostID in
                try ProjectManagementClient().openSession(projectID: id, title: title, hostID: hostID)
            }
        }
        if let archiveProjectSessionForHostAction {
            self.archiveProjectSessionForHostAction = archiveProjectSessionForHostAction
        } else if let archiveProjectSessionAction {
            self.archiveProjectSessionForHostAction = { id, _ in try archiveProjectSessionAction(id) }
        } else {
            self.archiveProjectSessionForHostAction = { id, hostID in
                try ProjectManagementClient().archiveSession(id: id, hostID: hostID)
            }
        }
        if let browseDirectoriesAction {
            self.browseDirectoriesAction = browseDirectoriesAction
        } else {
            self.browseDirectoriesAction = { path, hostID, showHidden in
                try ProjectManagementClient().browseDirectories(path: path, hostID: hostID, showHidden: showHidden)
            }
        }
        self.loadTunnelStatus = loadTunnelStatus
        self.configureTunnelAction = configureTunnelAction
        self.loadHubStatus = loadHubStatus
        self.configureHubAction = configureHubAction
        self.disconnectHubAction = disconnectHubAction
        self.loadEmbeddedHubStatus = loadEmbeddedHubStatus
        self.configureEmbeddedHubAction = configureEmbeddedHubAction
        self.createEmbeddedPeerEnrollmentAction = createEmbeddedPeerEnrollmentAction
        self.revokeEmbeddedPeerAction = revokeEmbeddedPeerAction
        self.updateEmbeddedHostMetaAction = updateEmbeddedHostMetaAction
        self.rotateHubTokenAction = rotateHubTokenAction
        self.loadCloudflareTunnelStatus = loadCloudflareTunnelStatus
        self.configureCloudflareTunnelAction = configureCloudflareTunnelAction
        self.probeCloudflareLatencyAction = probeCloudflareLatencyAction
        self.createOAuthClientAction = createOAuthClientAction
        self.updateOAuthClientAction = updateOAuthClientAction
        self.deleteOAuthClientAction = deleteOAuthClientAction
        self.reconnectChannelsAction = reconnectChannelsAction
        self.exportPackageAction = exportPackageAction
        self.installDaemonAction = installDaemonAction
        self.uninstallDaemonAction = uninstallDaemonAction

        // Forward only sidebar-relevant child state changes (avoid full-window redraw storms).
        recordsViewModel.dotViewModel.$unreadByChannel
            .map { $0.values.reduce(0, +) }
            .removeDuplicates()
            .dropFirst()
            .receive(on: DispatchQueue.main)
            .sink { [weak self] _ in
                self?.objectWillChange.send()
            }
            .store(in: &cancellables)
        recordsViewModel.$stats
            .removeDuplicates()
            .dropFirst()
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
        preferences.$connectedAppNotes
            .removeDuplicates()
            .dropFirst()
            .receive(on: DispatchQueue.main)
            .sink { [weak self] _ in
                self?.syncConnectedAppsToRecords()
            }
            .store(in: &cancellables)
        recordsViewModel.onEditConnectedAppNote = { [weak self] appID in
            self?.promptAndEditConnectedAppNote(byID: appID)
        }
        syncConnectedAppsToRecords()
        refreshChromeExtensionInstallStatusAsync()
    }

    /// Mirrors connected & paired apps (including multiple accounts with notes) into
    /// Session Logs so the left sidebar can switch directly by connected app/account.
    func syncConnectedAppsToRecords() {
        let next: [ConnectedAppFilterSeed] = unifiedConnectedApps.map { app in
            ConnectedAppFilterSeed(
                id: app.id,
                displayName: app.displayName,
                accountNote: app.accountNote,
                appearance: app.appearance,
                isLive: app.state == .live,
                isStandby: app.state == .authorized,
                oauthClientID: app.oauthClient?.client_id
            )
        }
        if recordsViewModel.connectedAppSeeds != next {
            recordsViewModel.connectedAppSeeds = next
        }
    }

    /// Filter identifier for a connected app in Session Logs.
    /// Uses the family key (e.g. `"muse"`) when a single account is connected,
    /// or the unique per-account ID (`"oauth:<client_id>"`) when multiple accounts share the same app.
    func filterKey(for app: UnifiedConnectedApp) -> String {
        let sameFamilyCount = unifiedConnectedApps.filter { $0.appearance.key == app.appearance.key }.count
        return sameFamilyCount > 1 ? app.id : app.appearance.key
    }

    var hubManagedHosts: [EmbeddedHubPeerHost] {
        if cachedHostsRevision == hostsRevision {
            return cachedManagedHosts
        }
        var list: [EmbeddedHubPeerHost] = []
        if let local = embeddedHubStatus?.local_host {
            list.append(local)
        }
        if let peers = embeddedHubStatus?.peers {
            list.append(contentsOf: peers)
        }
        let sorted = list.sorted { lhs, rhs in
            if lhs.is_local != rhs.is_local {
                return lhs.is_local && !rhs.is_local
            }
            if lhs.online != rhs.online {
                return lhs.online && !rhs.online
            }
            let cmp = lhs.name.localizedCaseInsensitiveCompare(rhs.name)
            if cmp != .orderedSame { return cmp == .orderedAscending }
            return lhs.host_id.localizedCaseInsensitiveCompare(rhs.host_id) == .orderedAscending
        }
        cachedManagedHosts = sorted
        cachedHostsRevision = hostsRevision
        return sorted
    }

    var hubOnlineHostCount: Int {
        hubManagedHosts.filter(\.online).count
    }

    func syncHostsToRecords() {
        let next = hubManagedHosts.map { host in
            HostFilterSeed(
                hostID: host.host_id,
                displayName: host.name,
                note: host.note,
                isLocal: host.is_local,
                online: host.online,
                os: host.os,
                arch: host.arch
            )
        }
        if recordsViewModel.hostSeeds != next {
            recordsViewModel.hostSeeds = next
        }
    }

    func openActivityFilteredByHost(_ hostID: String) {
        syncHostsToRecords()
        syncConnectedAppsToRecords()
        selectedSection = .activity
        recordsViewModel.applyHostFilter(hostID)
        refresh(section: .activity)
    }

    func openActivityFilteredByApp(_ appKey: String) {
        syncConnectedAppsToRecords()
        selectedSection = .activity
        recordsViewModel.applyConnectedAppFilter(appKey)
        refresh(section: .activity)
    }

    static let sharedAllRemotePrincipalID = "remote:all"

    var selectedPrincipal: PrincipalInfo? {
        if !selectedPrincipalID.isEmpty,
           let match = principals.first(where: { $0.principal_id == selectedPrincipalID }) {
            return match
        }
        return principals.first(where: { $0.caller_class == "remote_ai" && $0.active })
            ?? principals.first(where: { $0.caller_class == "remote_ai" })
            ?? principals.first
    }

    var selectedCallerClass: String {
        selectedPrincipal?.caller_class ?? "remote_ai"
    }

    var liveFilesGrant: NativeFileTrustGrant? {
        guard let status = filesStatus else { return nil }
        let targetClass = selectedCallerClass
        return status.grants.first { $0.live && $0.caller_class == targetClass && $0.principal_id == status.principal_id }
    }

    var liveShellGrant: NativeShellTrustGrant? {
        guard let status = shellStatus else { return nil }
        let targetClass = selectedCallerClass
        return status.grants.first { $0.live && $0.caller_class == targetClass && $0.principal_id == status.principal_id }
    }

    var liveComputerGrant: NativeComputerGrantRecord? {
        guard let status = computerStatus else { return nil }
        let targetClass = selectedCallerClass
        return status.grants.first {
            $0.live && $0.caller_class == targetClass && (status.principal_id == nil || $0.principal_id == status.principal_id)
        }
    }

    var sharedRemoteFilesGrant: NativeFileTrustGrant? {
        filesStatus?.grants.first {
            $0.live && $0.caller_class == "remote_ai" && $0.principal_id == Self.sharedAllRemotePrincipalID
        }
    }

    var sharedRemoteShellGrant: NativeShellTrustGrant? {
        shellStatus?.grants.first {
            $0.live && $0.caller_class == "remote_ai" && $0.principal_id == Self.sharedAllRemotePrincipalID
        }
    }

    var sharedRemoteComputerGrant: NativeComputerGrantRecord? {
        computerStatus?.grants.first {
            $0.live && $0.caller_class == "remote_ai" && $0.principal_id == Self.sharedAllRemotePrincipalID
        }
    }

    var effectiveFilesGrant: NativeFileTrustGrant? {
        liveFilesGrant ?? (selectedCallerClass == "remote_ai" ? sharedRemoteFilesGrant : nil)
    }

    var effectiveShellGrant: NativeShellTrustGrant? {
        liveShellGrant ?? (selectedCallerClass == "remote_ai" ? sharedRemoteShellGrant : nil)
    }

    var effectiveComputerGrant: NativeComputerGrantRecord? {
        liveComputerGrant ?? (selectedCallerClass == "remote_ai" ? sharedRemoteComputerGrant : nil)
    }

    var isFilesCoveredBySharedRemote: Bool {
        liveFilesGrant == nil && selectedCallerClass == "remote_ai" && sharedRemoteFilesGrant != nil
    }

    var isShellCoveredBySharedRemote: Bool {
        liveShellGrant == nil && selectedCallerClass == "remote_ai" && sharedRemoteShellGrant != nil
    }

    var isComputerCoveredBySharedRemote: Bool {
        liveComputerGrant == nil && selectedCallerClass == "remote_ai" && sharedRemoteComputerGrant != nil
    }

    var sharedRemoteFullAccessReady: Bool {
        sharedRemoteFilesGrant != nil && sharedRemoteShellGrant != nil && sharedRemoteComputerGrant != nil
    }

    var isEmbeddedHubFilesAuthorized: Bool {
        guard let grants = filesStatus?.grants else { return true }
        if grants.contains(where: { $0.live && $0.caller_class == "remote_ai" && $0.principal_id == Self.sharedAllRemotePrincipalID }) {
            return true
        }
        if let pid = embeddedHubStatus?.principal_id, !pid.isEmpty,
           grants.contains(where: { $0.live && $0.principal_id == pid }) {
            return true
        }
        return false
    }

    var shouldShowNotificationBanner: Bool {
        !preferences.notificationPromptDismissed
            && (notificationAuthState == .notDetermined || notificationAuthState == .denied)
    }

    static func isProjectAvailable(_ project: ProjectRecord) -> Bool {
        !project.roots.isEmpty && project.roots.allSatisfy(\.available)
    }

    var availableProjects: [ProjectRecord] {
        projects.filter(Self.isProjectAvailable)
    }

    var unavailableProjects: [ProjectRecord] {
        projects.filter { !Self.isProjectAvailable($0) }
    }

    var filteredAvailableProjects: [ProjectRecord] {
        filterProjectsByQuery(availableProjects)
    }

    var filteredUnavailableProjects: [ProjectRecord] {
        filterProjectsByQuery(unavailableProjects)
    }

    private func filterProjectsByQuery(_ list: [ProjectRecord]) -> [ProjectRecord] {
        let q = projectsSearchQuery.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !q.isEmpty else { return list }
        return list.filter { proj in
            if proj.name.lowercased().contains(q) { return true }
            if proj.project_id.lowercased().contains(q) { return true }
            return proj.roots.contains { $0.path.lowercased().contains(q) }
        }
    }

    var hasMultipleProjectHosts: Bool {
        hubManagedHosts.count > 1
    }

    var localHubHostID: String? {
        embeddedHubStatus?.local_host?.host_id ?? hubManagedHosts.first(where: \.is_local)?.host_id
    }

    func isHostLocal(_ hostID: String) -> Bool {
        let trimmed = hostID.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return true }
        if let localID = localHubHostID, trimmed.caseInsensitiveCompare(localID) == .orderedSame {
            return true
        }
        return hubManagedHosts.first(where: { $0.host_id.caseInsensitiveCompare(trimmed) == .orderedSame })?.is_local ?? false
    }

    func isHostOnline(_ hostID: String) -> Bool {
        let trimmed = hostID.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return true }
        if isHostLocal(trimmed) { return true }
        return hubManagedHosts.first(where: { $0.host_id.caseInsensitiveCompare(trimmed) == .orderedSame })?.online ?? false
    }

    func isLocalProject(_ project: ProjectRecord) -> Bool {
        guard let hid = project.host_id, !hid.isEmpty else { return true }
        return isHostLocal(hid)
    }

    func hostDisplayInfo(for hostID: String?) -> (label: String, isLocal: Bool, online: Bool) {
        guard let hid = hostID?.trimmingCharacters(in: .whitespacesAndNewlines), !hid.isEmpty else {
            return (L10n.text("hub.host.local_badge", fallback: "This Mac"), true, true)
        }
        if let match = hubManagedHosts.first(where: { $0.host_id.caseInsensitiveCompare(hid) == .orderedSame }) {
            let label = match.name.isEmpty ? (match.reported_name ?? match.host_id) : match.name
            return (label, match.is_local, match.online)
        }
        if isHostLocal(hid) {
            return (L10n.text("hub.host.local_badge", fallback: "This Mac"), true, true)
        }
        return (hid, false, false)
    }

    var selectedProject: ProjectRecord? {
        if let key = selectedProjectKey,
           let match = projects.first(where: { $0.stableKey == key }) {
            return match
        }
        if let id = selectedProjectID,
           let match = projects.first(where: { $0.project_id == id }) {
            return match
        }
        return availableProjects.first ?? projects.first
    }

    var hasActiveComputerSessions: Bool {
        !computerSessionSnapshots.isEmpty || overview.computerSessionsCount > 0
    }

    var daemonStepDone: Bool {
        overview.connected && overview.daemonBinaryInstalled && (overview.daemonTCCSafe ?? true)
    }

    var connectionStepDone: Bool {
        overview.tunnelState == "running"
            || hubLinkStatus?.connected == true
            || embeddedHubStatus?.running == true
            || cfTunnelStatus?.state == "running"
            || (embeddedHubStatus?.oauth_clients.contains(where: \.authorized) == true)
            || recordsViewModel.stats.total_count > 0
    }

    var workspaceStepDone: Bool {
        effectiveFilesGrant != nil
            || effectiveShellGrant != nil
            || effectiveComputerGrant != nil
            || (filesStatus?.grants.contains(where: \.live) == true)
            || (shellStatus?.grants.contains(where: \.live) == true)
            || (computerStatus?.grants.contains(where: \.live) == true)
            || !projects.isEmpty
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

    static let cloudflareTunnelsDashboardURL = URL(string: "https://one.dash.cloudflare.com/?to=/:account/networks/tunnels")!

    static func healthzURL(fromBase raw: String) -> URL? {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.hasPrefix("http://") || trimmed.hasPrefix("https://") else { return nil }
        let base = trimmed.hasSuffix("/") ? String(trimmed.dropLast()) : trimmed
        guard let url = URL(string: "\(base)/healthz"),
              let host = url.host, !host.isEmpty
        else { return nil }
        return url
    }

    var embeddedHealthzURL: URL? {
        if let cfPub = activeCloudflarePublicURL {
            return Self.healthzURL(fromBase: cfPub)
        }
        if embeddedMCPURL.hasSuffix("/mcp") {
            return Self.healthzURL(fromBase: String(embeddedMCPURL.dropLast(4)))
        }
        return Self.healthzURL(fromBase: embeddedMCPURL)
    }

    var activeCloudflarePublicURL: String? {
        guard let cf = cfTunnelStatus,
              cf.enabled,
              cf.state == "running",
              let raw = cf.effective_url?.trimmingCharacters(in: .whitespacesAndNewlines),
              !raw.isEmpty
        else { return nil }
        return raw.hasSuffix("/") ? String(raw.dropLast()) : raw
    }

    var activeCloudflareMCPURL: String? {
        guard let base = activeCloudflarePublicURL else { return nil }
        return "\(base)/mcp"
    }

    var effectiveOAuthIssuerURL: String? {
        if let iss = embeddedHubStatus?.oauth_issuer?.trimmingCharacters(in: .whitespacesAndNewlines),
           iss.hasPrefix("https://") {
            return iss.hasSuffix("/") ? String(iss.dropLast()) : iss
        }
        if let cf = activeCloudflarePublicURL {
            return cf
        }
        if let pub = embeddedHubStatus?.public_url?.trimmingCharacters(in: .whitespacesAndNewlines),
           pub.hasPrefix("https://") {
            return pub.hasSuffix("/") ? String(pub.dropLast()) : pub
        }
        return nil
    }

    var oauthDiscoveryURL: URL? {
        guard let base = effectiveOAuthIssuerURL else { return nil }
        return URL(string: "\(base)/.well-known/oauth-protected-resource/mcp")
    }

    var embeddedMCPURL: String {
        if let cfMCP = activeCloudflareMCPURL {
            return cfMCP
        }
        if let pub = embeddedHubStatus?.public_url?.trimmingCharacters(in: .whitespacesAndNewlines), !pub.isEmpty {
            return pub.hasSuffix("/") ? "\(pub)mcp" : "\(pub)/mcp"
        }
        let addr: String
        if let effective = embeddedHubStatus?.effective_addr, !effective.isEmpty {
            addr = effective
        } else if let listen = embeddedHubStatus?.listen_addr, !listen.isEmpty {
            addr = listen
        } else {
            let trimmed = embeddedListenInput.trimmingCharacters(in: .whitespacesAndNewlines)
            addr = trimmed.isEmpty ? "127.0.0.1:8090" : trimmed
        }
        if addr.hasPrefix("http://") || addr.hasPrefix("https://") {
            return addr.hasSuffix("/") ? "\(addr)mcp" : "\(addr)/mcp"
        }
        return "http://\(addr)/mcp"
    }

    var embeddedSSEURL: String {
        if embeddedMCPURL.hasSuffix("/mcp") {
            return String(embeddedMCPURL.dropLast(4)) + "/sse"
        }
        return embeddedMCPURL
    }

    /// Live MCP client apps deduplicated by logical app identity so repeated
    /// Streamable HTTP sessions from the same client (e.g. Muse / Gemini Web)
    /// always appear as a single row with summed session and request counts.
    var deduplicatedConnectedClients: [ConnectedMCPClient] {
        guard let raw = embeddedHubStatus?.connected_clients, !raw.isEmpty else {
            return []
        }
        var order: [String] = []
        var merged: [String: ConnectedMCPClient] = [:]
        for item in raw {
            let key = item.id
            if var existing = merged[key] {
                existing.session_count += max(1, item.session_count)
                existing.request_count += item.request_count
                if existing.client_version == nil || existing.client_version?.isEmpty == true {
                    existing.client_version = item.client_version
                }
                if existing.token_label == nil || existing.token_label?.isEmpty == true {
                    existing.token_label = item.token_label
                }
                if let lhs = existing.connected_at, let rhs = item.connected_at {
                    if rhs < lhs { existing.connected_at = rhs }
                } else if existing.connected_at == nil {
                    existing.connected_at = item.connected_at
                }
                let itemNewer: Bool
                if let lhs = existing.last_active_at, let rhs = item.last_active_at {
                    itemNewer = rhs >= lhs
                } else {
                    itemNewer = item.last_active_at != nil
                }
                if itemNewer {
                    existing.last_active_at = item.last_active_at
                    existing.session_id = item.session_id
                    if let ver = item.client_version, !ver.isEmpty {
                        existing.client_version = ver
                    }
                }
                merged[key] = existing
            } else {
                order.append(key)
                merged[key] = item
            }
        }
        return order.compactMap { merged[$0] }.sorted { lhs, rhs in
            let l = lhs.last_active_at ?? ""
            let r = rhs.last_active_at ?? ""
            if l != r { return l > r }
            return lhs.client_name.localizedCaseInsensitiveCompare(rhs.client_name) == .orderedAscending
        }
    }

    private static func cleanNote(_ raw: String?) -> String? {
        guard let trimmed = raw?.trimmingCharacters(in: .whitespacesAndNewlines), !trimmed.isEmpty else {
            return nil
        }
        return trimmed
    }

    private static func stripAppendedNote(_ rawName: String, note: String?) -> String {
        let trimmed = rawName.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let note, !note.isEmpty else { return trimmed }
        let suffix = " · \(note)"
        if trimmed.lowercased().hasSuffix(suffix.lowercased()) {
            let base = String(trimmed.dropLast(suffix.count)).trimmingCharacters(in: .whitespacesAndNewlines)
            if !base.isEmpty { return base }
        }
        return trimmed
    }

    /// Unified, deduplicated list of connected & authorized AI apps shown in the
    /// Connected Apps tab. Live HTTP/SSE sessions are merged with their matching
    /// OAuth 2.1 client record so an app never appears twice; multiple distinct
    /// OAuth accounts of the same app (e.g. 2 Gemini Web or 2 Muse accounts) remain
    /// separate entries distinguished by Client ID and account note.
    var unifiedConnectedApps: [UnifiedConnectedApp] {
        let currentNotes = preferences.connectedAppNotes
        if cachedConnectedAppsRevision == connectedAppsRevision && cachedConnectedAppsNotes == currentNotes {
            return cachedConnectedApps
        }
        let computed = computeUnifiedConnectedApps(notes: currentNotes)
        cachedConnectedApps = computed
        cachedConnectedAppsRevision = connectedAppsRevision
        cachedConnectedAppsNotes = currentNotes
        return computed
    }

    private func computeUnifiedConnectedApps(notes: [String: String]) -> [UnifiedConnectedApp] {
        let liveClients = deduplicatedConnectedClients
        let oauthClients = embeddedHubStatus?.oauth_clients ?? []
        var oauthByID: [String: OAuthPublicClient] = [:]
        for oc in oauthClients {
            oauthByID[oc.client_id] = oc
        }
        var matchedOAuthIDs = Set<String>()
        var liveIndexByRowID: [String: Int] = [:]
        var result: [UnifiedConnectedApp] = []

        let embeddedASActive = !(embeddedHubStatus?.oauth_issuer?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? "").isEmpty || !oauthClients.isEmpty

        for live in liveClients {
            var matchedOAuth: OAuthPublicClient?
            if let cid = live.oauth_client_id?.trimmingCharacters(in: .whitespacesAndNewlines), !cid.isEmpty {
                if let oc = oauthByID[cid] {
                    matchedOAuth = oc
                } else if embeddedASActive && !cid.lowercased().hasPrefix("https://") {
                    // Revoked static/DCR OAuth client with a stale cached session:
                    // never show as a duplicate ghost app or fuzzy-match onto another client.
                    continue
                }
            } else if live.auth_kind == "oauth" {
                let liveLower = live.client_name.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
                matchedOAuth = oauthClients.first(where: { oc in
                    !matchedOAuthIDs.contains(oc.client_id)
                        && !oc.name.isEmpty
                        && (oc.name.lowercased() == liveLower
                            || liveLower.hasPrefix(oc.name.lowercased() + " · ")
                            || liveLower.hasPrefix(oc.name.lowercased() + " (")
                            || liveLower.contains(oc.name.lowercased()))
                })
            }
            if let matchedOAuth {
                matchedOAuthIDs.insert(matchedOAuth.client_id)
            }
            let rowID = matchedOAuth.map { "oauth:\($0.client_id)" } ?? "live:\(live.id)"
            if let existingIdx = liveIndexByRowID[rowID], var existingLive = result[existingIdx].liveClient {
                existingLive.session_count += max(1, live.session_count)
                existingLive.request_count += live.request_count
                if let rhs = live.last_active_at, existingLive.last_active_at.map({ rhs > $0 }) ?? true {
                    existingLive.last_active_at = rhs
                }
                let prev = result[existingIdx]
                result[existingIdx] = UnifiedConnectedApp(
                    id: prev.id,
                    displayName: prev.displayName,
                    accountNote: prev.accountNote,
                    appearance: prev.appearance,
                    state: prev.state,
                    liveClient: existingLive,
                    oauthClient: prev.oauthClient,
                    isOpenAITunnel: prev.isOpenAITunnel
                )
                continue
            }
            let note = Self.cleanNote(matchedOAuth?.note) ?? Self.cleanNote(preferences.connectedAppNotes[rowID])
            let rawDisplay: String
            if let ocName = matchedOAuth?.name.trimmingCharacters(in: .whitespacesAndNewlines), !ocName.isEmpty {
                rawDisplay = ocName
            } else if !live.client_name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                rawDisplay = Self.stripAppendedNote(live.client_name, note: note)
            } else {
                rawDisplay = "MCP Client"
            }
            let appearance = RecordsViewModel.resolveCallerDisplay(
                callerClass: live.scope_channel,
                clientName: rawDisplay,
                principalID: ""
            )
            liveIndexByRowID[rowID] = result.count
            result.append(UnifiedConnectedApp(
                id: rowID,
                displayName: rawDisplay,
                accountNote: note,
                appearance: appearance,
                state: .live,
                liveClient: live,
                oauthClient: matchedOAuth,
                isOpenAITunnel: false
            ))
        }

        for oc in oauthClients where !matchedOAuthIDs.contains(oc.client_id) {
            let name = oc.name.trimmingCharacters(in: .whitespacesAndNewlines)
            let displayName = name.isEmpty ? "OAuth Client" : name
            let rowID = "oauth:\(oc.client_id)"
            let note = Self.cleanNote(oc.note) ?? Self.cleanNote(preferences.connectedAppNotes[rowID])
            let appearance = RecordsViewModel.resolveCallerDisplay(
                callerClass: "remote_ai",
                clientName: displayName,
                principalID: ""
            )
            result.append(UnifiedConnectedApp(
                id: rowID,
                displayName: displayName,
                accountNote: note,
                appearance: appearance,
                state: oc.authorized ? .authorized : .registered,
                liveClient: nil,
                oauthClient: oc,
                isOpenAITunnel: false
            ))
        }

        let tunnelState = tunnelStatus?.state ?? overview.tunnelState
        if tunnelState == "running" {
            let rowID = "channel:openai_tunnel"
            let appearance = RecordsViewModel.resolveCallerDisplay(
                callerClass: "remote_ai",
                clientName: "ChatGPT",
                principalID: "tunnel:openai"
            )
            result.append(UnifiedConnectedApp(
                id: rowID,
                displayName: "ChatGPT",
                accountNote: Self.cleanNote(preferences.connectedAppNotes[rowID]),
                appearance: appearance,
                state: .live,
                liveClient: nil,
                oauthClient: nil,
                isOpenAITunnel: true
            ))
        }

        func rank(_ state: UnifiedConnectedApp.ConnectionState) -> Int {
            switch state {
            case .live: return 0
            case .authorized: return 1
            case .registered: return 2
            }
        }
        return result.sorted { lhs, rhs in
            let lr = rank(lhs.state)
            let rr = rank(rhs.state)
            if lr != rr { return lr < rr }
            let lt = lhs.liveClient?.last_active_at ?? lhs.oauthClient?.created_at ?? ""
            let rt = rhs.liveClient?.last_active_at ?? rhs.oauthClient?.created_at ?? ""
            if lt != rt { return lt > rt }
            let nameOrder = lhs.displayName.localizedCaseInsensitiveCompare(rhs.displayName)
            if nameOrder != .orderedSame { return nameOrder == .orderedAscending }
            return (lhs.accountNote ?? "").localizedCaseInsensitiveCompare(rhs.accountNote ?? "") == .orderedAscending
        }
    }

    var embeddedHTTPConfigJSON: String {
        let escapedURL = embeddedMCPURL
            .replacingOccurrences(of: "\\", with: "\\\\")
            .replacingOccurrences(of: "\"", with: "\\\"")
        let rawToken = latestEmbeddedToken ?? "<PASTE_BEARER_TOKEN>"
        let escapedToken = rawToken
            .replacingOccurrences(of: "\\", with: "\\\\")
            .replacingOccurrences(of: "\"", with: "\\\"")
        return """
        {
          "mcpServers": {
            "codebridge-http": {
              "url": "\(escapedURL)",
              "headers": {
                "Authorization": "Bearer \(escapedToken)"
              }
            }
          }
        }
        """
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
        if selectedSection != section {
            selectedSection = section
        }
        onActiveSectionChanged?(section)
        syncPaneVisibility()
        refresh(section: section, force: false)
        reconcileChannelStatusPolling()
    }

    func openConnections(tab: ConnectionsChannelTab) {
        selectedConnectionsTab = tab
        selectSection(.connections)
    }

    func toggleCommandPalette() {
        showCommandPalette.toggle()
    }

    func requestSidebarToggle() {
        sidebarToggleToken += 1
    }

    func triggerFind() {
        switch selectedSection {
        case .activity:
            recordsViewModel.searchFocusToken += 1
        case .projects:
            searchFocusToken += 1
        default:
            showCommandPalette = true
        }
    }

    func windowDidAppear() {
        windowVisible = true
        syncPaneVisibility()
        refreshNotificationStatus()
        refresh(section: selectedSection, force: true)
        if selectedSection != .overview {
            refreshOverview()
        }
        reconcileChannelStatusPolling(forceReschedule: true)
    }

    func refreshNotificationStatus() {
        onRefreshNotificationStatus?()
    }

    func requestNotificationPermission() {
        onEnableNotifications?()
    }

    func sendTestNotification() {
        onSendTestNotification?()
    }

    func openSystemNotificationSettings() {
        guard let url = URL(string: "x-apple.systempreferences:com.apple.Notifications-Settings.extension") else { return }
        NSWorkspace.shared.open(url)
    }

    private func syncHookBaseURLToMessages() {
        let base: String
        if let cf = activeCloudflarePublicURL {
            base = cf
        } else if embeddedMCPURL.hasSuffix("/mcp") {
            base = String(embeddedMCPURL.dropLast(4))
        } else {
            base = embeddedMCPURL
        }
        if recordsViewModel.dotViewModel.hookBaseURL != base {
            recordsViewModel.dotViewModel.hookBaseURL = base
        }
    }

    func windowDidClose() {
        windowVisible = false
        stopChannelStatusPolling()
        recordsViewModel.stopAutoRefresh()
        recordsViewModel.dotViewModel.setPaneVisible(false)
        recordsViewModel.trimMemoryForClosedWindow()
    }

    private var desiredChannelStatusPollInterval: TimeInterval? {
        guard windowVisible else { return nil }
        if degradedRemoteChannelSummary != nil || isReconnectingAnyChannel {
            return channelDegradedPollInterval
        }
        if selectedSection == .overview || selectedSection == .connections {
            return channelIdlePollInterval
        }
        return nil
    }

    private func stopChannelStatusPolling() {
        channelStatusPollWork?.cancel()
        channelStatusPollWork = nil
        channelStatusPollInterval = nil
    }

    func reconcileChannelStatusPolling(forceReschedule: Bool = false) {
        guard let targetInterval = desiredChannelStatusPollInterval else {
            stopChannelStatusPolling()
            return
        }
        if !forceReschedule, channelStatusPollWork != nil, channelStatusPollInterval == targetInterval {
            return
        }
        channelStatusPollWork?.cancel()
        channelStatusPollInterval = targetInterval
        let work = DispatchWorkItem { [weak self] in
            guard let self, self.windowVisible else { return }
            self.channelStatusPollWork = nil
            self.channelStatusPollInterval = nil
            self.refreshCloudflareTunnel(silent: true)
            self.refreshTunnel(silent: true)
            self.refreshHubLink(silent: true)
            if self.selectedSection == .overview || self.degradedRemoteChannelSummary != nil {
                self.refreshOverview(silent: true)
            }
            self.reconcileChannelStatusPolling()
        }
        channelStatusPollWork = work
        DispatchQueue.main.asyncAfter(deadline: .now() + targetInterval, execute: work)
    }

    private func syncPaneVisibility() {
        switch selectedSection {
        case .messages:
            recordsViewModel.stopAutoRefresh()
            recordsViewModel.trimMemoryForInactivePane()
            recordsViewModel.sidebarSelection = .dotMessages
            recordsViewModel.dotViewModel.setPaneVisible(true)
            recordsViewModel.dotViewModel.refresh(silent: !recordsViewModel.dotViewModel.messages.isEmpty)
        case .activity:
            recordsViewModel.dotViewModel.setPaneVisible(false)
            if recordsViewModel.sidebarSelection == .dotMessages {
                recordsViewModel.sidebarSelection = .allCalls
            }
            if windowVisible && !recordsViewModel.autoRefreshEnabled {
                recordsViewModel.setAutoRefresh(true)
            }
        default:
            recordsViewModel.dotViewModel.setPaneVisible(false)
            recordsViewModel.stopAutoRefresh()
            recordsViewModel.trimMemoryForInactivePane()
        }
    }

    func refreshActiveSection() {
        refresh(section: selectedSection, force: true)
    }

    func refresh(section: DesktopSection, force: Bool = true) {
        let now = Date()
        if !force,
           sectionRefreshCooldown > 0,
           let last = lastSectionRefreshAt[section],
           now.timeIntervalSince(last) < sectionRefreshCooldown {
            switch section {
            case .activity:
                if recordsViewModel.sidebarSelection == .dotMessages {
                    recordsViewModel.sidebarSelection = .allCalls
                }
                syncConnectedAppsToRecords()
                syncHostsToRecords()
            case .messages:
                syncHookBaseURLToMessages()
                recordsViewModel.sidebarSelection = .dotMessages
            default:
                break
            }
            return
        }
        lastSectionRefreshAt[section] = now

        switch section {
        case .overview:
            refreshOverview(silent: overview.updatedAt != nil)
            refreshEmbeddedHub(silent: true)
            refreshCloudflareTunnel(silent: true)
            refreshHubLink(silent: true)
            refreshTunnel(silent: true)
            refreshPermissions(silent: true)
            refreshProjects(silent: true)
            recordsViewModel.refreshToolCalls(preserveSelection: true, onlyIfChanged: !recordsViewModel.calls.isEmpty)
        case .activity:
            if recordsViewModel.sidebarSelection == .dotMessages {
                recordsViewModel.sidebarSelection = .allCalls
            }
            refreshEmbeddedHub(silent: true)
            refreshTunnel(silent: true)
            syncConnectedAppsToRecords()
            syncHostsToRecords()
            recordsViewModel.refreshActiveTab(onlyIfChanged: !recordsViewModel.calls.isEmpty)
        case .messages:
            syncHookBaseURLToMessages()
            recordsViewModel.sidebarSelection = .dotMessages
            recordsViewModel.dotViewModel.refresh(silent: !recordsViewModel.dotViewModel.messages.isEmpty)
        case .projects:
            if embeddedHubStatus == nil {
                refreshEmbeddedHub(silent: true)
            }
            refreshProjects(silent: !projects.isEmpty)
        case .hub:
            refreshOverview(silent: overview.updatedAt != nil)
            refreshEmbeddedHub(silent: embeddedHubStatus != nil)
            refreshHubLink(silent: hubLinkStatus != nil)
            refreshCloudflareTunnel(silent: cfTunnelStatus != nil)
        case .permissions:
            refreshPermissions(silent: filesStatus != nil || shellStatus != nil || computerStatus != nil)
        case .connections:
            refreshOverview(silent: overview.updatedAt != nil)
            refreshEmbeddedHub(silent: embeddedHubStatus != nil)
            refreshCloudflareTunnel(silent: cfTunnelStatus != nil)
            refreshHubLink(silent: hubLinkStatus != nil)
            refreshTunnel(silent: tunnelStatus != nil)
            refreshPermissions(silent: true)
            refreshChromeExtensionInstallStatusAsync()
        }
    }

    // MARK: - Overview & Daemon Service

    func refreshOverview(silent: Bool = false) {
        guard !overviewInFlight else { return }
        overviewInFlight = true
        if !silent {
            overviewLoading = true
        }
        let loader = loadOverview
        worker.async { [weak self] in
            let snapshot = loader()
            DispatchQueue.main.async {
                guard let self else { return }
                self.overviewInFlight = false
                if self.overviewLoading {
                    self.overviewLoading = false
                }
                if !silent || !self.overview.isEffectivelyEqual(to: snapshot) {
                    self.overview = snapshot
                }
                self.clearRecoveredTransientFeedbacks()
                self.reconcileChannelStatusPolling()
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
                    self.serviceActionClearsOnHealthy = false
                    self.refreshOverview()
                    self.refreshTunnel()
                case .failure(let error):
                    self.serviceActionMessage = String(describing: error)
                    self.serviceActionIsError = true
                    self.serviceActionClearsOnHealthy = false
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
                    self.serviceActionClearsOnHealthy = false
                    self.refreshOverview()
                case .failure(let error):
                    self.serviceActionMessage = String(describing: error)
                    self.serviceActionIsError = true
                    self.serviceActionClearsOnHealthy = false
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

    func copyEmbeddedTokenToClipboard() {
        guard let token = latestEmbeddedToken, !token.isEmpty else { return }
        let pb = NSPasteboard.general
        pb.clearContents()
        pb.setString(token, forType: .string)
        copiedEmbeddedToken = true
        DispatchQueue.main.asyncAfter(deadline: .now() + 2.0) { [weak self] in
            self?.copiedEmbeddedToken = false
        }
    }

    func copyEmbeddedHTTPConfigToClipboard() {
        let pb = NSPasteboard.general
        pb.clearContents()
        pb.setString(embeddedHTTPConfigJSON, forType: .string)
        copiedEmbeddedHTTPConfig = true
        DispatchQueue.main.asyncAfter(deadline: .now() + 2.0) { [weak self] in
            self?.copiedEmbeddedHTTPConfig = false
        }
    }

    func copyBrewInstallCloudflared() {
        let pb = NSPasteboard.general
        pb.clearContents()
        pb.setString("brew install cloudflared", forType: .string)
        copiedCFInstallCommand = true
        DispatchQueue.main.asyncAfter(deadline: .now() + 2.0) { [weak self] in
            self?.copiedCFInstallCommand = false
        }
    }

    static func normalizedEmbeddedTokenScope(_ raw: String?) -> String? {
        switch raw?.trimmingCharacters(in: .whitespacesAndNewlines) {
        case "local_mcp": return "local_mcp"
        case "remote_ai": return "remote_ai"
        default: return nil
        }
    }

    /// Hides the Cloudflare 403 (1010) Browser Integrity Check setup tip once
    /// manually dismissed or once at least one remote OAuth / HTTP client has
    /// already connected or authorized successfully through the public endpoint.
    var shouldShowCloudflareBICTip: Bool {
        guard !preferences.cfBIC1010TipDismissed else { return false }
        if let embedded = embeddedHubStatus {
            if embedded.oauth_clients.contains(where: \.authorized) {
                return false
            }
            if embedded.connected_clients.contains(where: { $0.scope_channel == "remote_ai" || $0.auth_kind == "oauth" }) {
                return false
            }
        }
        return true
    }

    /// Shows the Cloudflare remote_ai warning only when Cloudflare Tunnel is enabled,
    /// the Bearer token scope picker is still on `local_mcp`, and neither an active
    /// `remote_ai` Bearer token nor OAuth 2.1 is configured on the daemon.
    var shouldShowCloudflareRemoteScopeWarning: Bool {
        guard cfTunnelStatus?.enabled == true else { return false }
        guard embeddedTokenScopeInput != "remote_ai" else { return false }
        if embeddedHubStatus?.has_remote_token == true {
            return false
        }
        if embeddedHubStatus?.oauth_enabled == true {
            return false
        }
        return true
    }

    func setEmbeddedTokenScope(_ scope: String) {
        let normalized = scope == "remote_ai" ? "remote_ai" : "local_mcp"
        if embeddedTokenScopeInput != normalized {
            embeddedTokenScopeInput = normalized
        }
        if preferences.embeddedTokenScope != normalized {
            preferences.embeddedTokenScope = normalized
        }
    }

    func switchEmbeddedTokenScopeToRemote() {
        setEmbeddedTokenScope("remote_ai")
    }

    private func syncDefaultEmbeddedTokenScopeIfNeeded(
        cfEnabled: Bool? = nil,
        hasRemoteToken: Bool? = nil
    ) {
        guard Self.normalizedEmbeddedTokenScope(preferences.embeddedTokenScope) == nil else {
            return
        }
        let needsRemote = (cfEnabled ?? (cfTunnelStatus?.enabled == true))
            || (hasRemoteToken ?? (embeddedHubStatus?.has_remote_token == true))
        if needsRemote && embeddedTokenScopeInput != "remote_ai" {
            embeddedTokenScopeInput = "remote_ai"
        }
    }

    func openCloudflareDashboard() {
        NSWorkspace.shared.open(Self.cloudflareTunnelsDashboardURL)
    }

    func openURLInBrowser(_ url: URL) {
        NSWorkspace.shared.open(url)
    }

    func chooseCloudflaredBinary() {
        let panel = NSOpenPanel()
        panel.title = L10n.text("desktop.cf.choose_binary.title", fallback: "Choose cloudflared executable")
        panel.prompt = L10n.text("projects.choose", fallback: "Choose")
        panel.canChooseFiles = true
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = false
        panel.canCreateDirectories = false
        guard panel.runModal() == .OK, let url = panel.url else { return }
        cfBinaryPathInput = url.path
        cfFormDirty = true
    }

    // MARK: - Permissions

    func selectPrincipal(_ principalID: String) {
        guard selectedPrincipalID != principalID else { return }
        selectedPrincipalID = principalID
        refreshPermissions(silent: false, reloadPrincipals: false)
    }

    func selectSharedAllRemotePrincipal() {
        selectPrincipal(Self.sharedAllRemotePrincipalID)
    }

    /// Owner-confirmed 1-click authorization for the shared `remote:all` principal
    /// covering ChatGPT, Gemini, Muse, Built-in HTTP MCP, and Universal Hub endpoints.
    func confirmAndGrantAllRemoteFullAccess() {
        let alert = NSAlert()
        alert.alertStyle = .warning
        alert.messageText = L10n.text(
            "desktop.perm.remote_all.confirm_title",
            fallback: "Authorize all remote AI endpoints (Files + Shell + Desktop)?"
        )
        alert.informativeText = L10n.text(
            "desktop.perm.remote_all.confirm_detail",
            fallback: "This creates owner-approved grants on the shared \"All Remote AI Endpoints (remote:all)\" principal so ChatGPT, Gemini, Muse, Built-in HTTP MCP, and Universal Hub can access Files (read/write), Shell, and Desktop viewing & control without hitting native_files_grant_required on each new endpoint.\n\nYou can revoke any individual capability anytime on this page. macOS Privacy (TCC) permissions remain strictly inside CodeBridge.app."
        )
        alert.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel"))
        alert.addButton(withTitle: L10n.text("desktop.perm.remote_all.confirm_btn", fallback: "Authorize All Remote Endpoints"))
        guard alert.runModal() == .alertSecondButtonReturn else { return }
        grantAllRemoteFullAccessConfirmed()
    }

    func grantAllRemoteFullAccessConfirmed() {
        let fStatusLoader = loadFilesStatusForPrincipal
        let sStatusLoader = loadShellStatusForPrincipal
        let cStatusLoader = loadComputerStatusForPrincipal
        let fGrant = grantFilesForPrincipalAction
        let sGrant = grantShellForPrincipalAction
        let cGrant = grantComputerForPrincipalAction
        let pid = Self.sharedAllRemotePrincipalID

        permissionsLoading = true
        permissionsBanner = nil
        worker.async { [weak self] in
            let result = Result { () throws -> Void in
                let fStatus = try? fStatusLoader("remote_ai", pid)
                let hasFiles = fStatus?.grants.contains(where: { $0.live && $0.caller_class == "remote_ai" && $0.principal_id == pid }) ?? false
                if !hasFiles {
                    _ = try fGrant("remote_ai", pid, ["/"], ["read", "list", "write", "edit"], true)
                }

                let sStatus = try? sStatusLoader("remote_ai", pid)
                let hasShell = sStatus?.grants.contains(where: { $0.live && $0.caller_class == "remote_ai" && $0.principal_id == pid }) ?? false
                if !hasShell {
                    _ = try sGrant("remote_ai", pid)
                }

                let cStatus = try? cStatusLoader("remote_ai", pid)
                let hasComputer = cStatus?.grants.contains(where: { $0.live && $0.caller_class == "remote_ai" && $0.principal_id == pid }) ?? false
                if !hasComputer {
                    _ = try cGrant("remote_ai", pid, true)
                }
            }
            DispatchQueue.main.async {
                guard let self else { return }
                self.permissionsLoading = false
                switch result {
                case .success:
                    self.selectedPrincipalID = pid
                    self.permissionsBanner = L10n.text(
                        "desktop.perm.remote_all.success",
                        fallback: "Authorized All Remote AI Endpoints (remote:all) for Files, Shell, and Desktop. Gemini, Muse, ChatGPT, and Hub endpoints are now ready."
                    )
                    self.permissionsBannerIsError = false
                    self.refreshPermissions(silent: true, reloadPrincipals: true)
                    self.refreshOverview()
                case .failure(let error):
                    self.permissionsBanner = String(describing: error)
                    self.permissionsBannerIsError = true
                }
            }
        }
    }

    func refreshPermissions(silent: Bool = false, reloadPrincipals: Bool = true) {
        if let override = observePrivacyOverride {
            let nextPrivacy = override()
            if privacy != nextPrivacy {
                privacy = nextPrivacy
            }
        } else {
            DispatchQueue.global(qos: .userInitiated).async { [weak self] in
                let observedPrivacy = MacOSPrivacyPosture.observe()
                DispatchQueue.main.async {
                    guard let self else { return }
                    if self.privacy != observedPrivacy {
                        self.privacy = observedPrivacy
                    }
                }
            }
        }
        refreshComputerSessionsFromEngine()
        guard !permissionsInFlight else { return }
        permissionsInFlight = true
        if !silent {
            permissionsLoading = true
            permissionsBanner = nil
        }
        let pLoader = loadPrincipalsAction
        let fLoader = loadFilesStatusForPrincipal
        let sLoader = loadShellStatusForPrincipal
        let cLoader = loadComputerStatusForPrincipal
        let existingPrincipals = principals
        let previousSelectedID = selectedPrincipalID
        worker.async { [weak self] in
            let loadedPrincipals: [PrincipalInfo]
            if reloadPrincipals {
                loadedPrincipals = (try? pLoader()) ?? existingPrincipals
            } else {
                loadedPrincipals = existingPrincipals
            }
            let targetPrincipal: PrincipalInfo?
            if !previousSelectedID.isEmpty,
               let match = loadedPrincipals.first(where: { $0.principal_id == previousSelectedID }) {
                targetPrincipal = match
            } else {
                targetPrincipal = loadedPrincipals.first(where: { $0.caller_class == "remote_ai" && $0.active })
                    ?? loadedPrincipals.first(where: { $0.caller_class == "remote_ai" })
                    ?? loadedPrincipals.first
            }
            let callerClass = targetPrincipal?.caller_class ?? "remote_ai"
            let principalID = targetPrincipal?.principal_id
            let filesResult = Result { try fLoader(callerClass, principalID) }
            let shellResult = Result { try sLoader(callerClass, principalID) }
            let computerResult = Result { try cLoader(callerClass, principalID) }
            DispatchQueue.main.async {
                guard let self else { return }
                self.permissionsInFlight = false
                if self.permissionsLoading {
                    self.permissionsLoading = false
                }
                let switchedPrincipal = (targetPrincipal?.principal_id ?? "") != previousSelectedID || !reloadPrincipals
                if !loadedPrincipals.isEmpty {
                    if self.principals != loadedPrincipals {
                        self.principals = loadedPrincipals
                    }
                    if let targetPrincipal, self.selectedPrincipalID != targetPrincipal.principal_id {
                        self.selectedPrincipalID = targetPrincipal.principal_id
                    }
                }
                switch filesResult {
                case .success(let f):
                    if self.filesStatus != f { self.filesStatus = f }
                case .failure:
                    if switchedPrincipal && self.filesStatus != nil { self.filesStatus = nil }
                }
                switch shellResult {
                case .success(let s):
                    if self.shellStatus != s { self.shellStatus = s }
                case .failure:
                    if switchedPrincipal && self.shellStatus != nil { self.shellStatus = nil }
                }
                switch computerResult {
                case .success(let c):
                    if self.computerStatus != c { self.computerStatus = c }
                case .failure:
                    if switchedPrincipal && self.computerStatus != nil { self.computerStatus = nil }
                }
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
            if !computerSessionSnapshots.isEmpty {
                computerSessionSnapshots = []
            }
            return
        }
        let next = engine.sessionIDs.compactMap { id in
            engine.snapshot(for: id).map { (id: id, snapshot: $0) }
        }
        if next.count != computerSessionSnapshots.count
            || zip(next, computerSessionSnapshots).contains(where: { $0.id != $1.id || $0.snapshot.state != $1.snapshot.state }) {
            computerSessionSnapshots = next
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
        let targetClass = selectedCallerClass
        let targetPrincipalID = selectedPrincipal?.principal_id
        runPermissionMutation(
            successMessage: L10n.text("files.success", fallback: "Files access is on for the selected folders.")
        ) { [grantFilesForPrincipalAction] in
            _ = try grantFilesForPrincipalAction(targetClass, targetPrincipalID, roots, actions, broad)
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
        let targetClass = selectedCallerClass
        let targetPrincipalID = selectedPrincipal?.principal_id
        runPermissionMutation(
            successMessage: L10n.text("shell.success", fallback: "Shell access is on until you revoke it.")
        ) { [grantShellForPrincipalAction] in
            _ = try grantShellForPrincipalAction(targetClass, targetPrincipalID)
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
        let targetClass = selectedCallerClass
        let targetPrincipalID = selectedPrincipal?.principal_id
        runPermissionMutation(
            successMessage: input
                ? L10n.text("desktop.scope.control", fallback: "Viewing and input control")
                : L10n.text("desktop.scope.observe", fallback: "Screen viewing only")
        ) { [grantComputerForPrincipalAction] in
            _ = try grantComputerForPrincipalAction(targetClass, targetPrincipalID, input)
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

    func selectProjectHostFilter(_ hostID: String) {
        let next = hostID.trimmingCharacters(in: .whitespacesAndNewlines)
        selectedProjectHostFilter = next.isEmpty ? "*" : next
        projectsError = nil
        refreshProjects(silent: false)
    }

    func refreshProjects(silent: Bool = false, selectID: String? = nil, selectKey: String? = nil, preserveError: Bool = false) {
        guard !projectsInFlight else { return }
        projectsInFlight = true
        if !silent {
            projectsLoading = true
            if !preserveError {
                projectsError = nil
            }
        }
        let hostFilter = selectedProjectHostFilter.trimmingCharacters(in: .whitespacesAndNewlines)
        let loader = loadProjectsForHostAction
        worker.async { [weak self] in
            let result = Result { try loader(hostFilter.isEmpty ? "*" : hostFilter) }
            DispatchQueue.main.async {
                guard let self else { return }
                self.projectsInFlight = false
                if self.projectsLoading {
                    self.projectsLoading = false
                }
                switch result {
                case .success(let list):
                    let changed = self.projects != list
                    if changed {
                        self.projects = list
                    }
                    if !preserveError && self.projectsError != nil {
                        self.projectsError = nil
                    }
                    let nextSelected: ProjectRecord?
                    if let selectKey, let match = list.first(where: { $0.stableKey == selectKey }) {
                        nextSelected = match
                    } else if let selectID, let match = list.first(where: { $0.project_id == selectID }) {
                        nextSelected = match
                    } else if let currentKey = self.selectedProjectKey, let match = list.first(where: { $0.stableKey == currentKey }) {
                        nextSelected = match
                    } else if let currentID = self.selectedProjectID, let match = list.first(where: { $0.project_id == currentID }) {
                        nextSelected = match
                    } else {
                        nextSelected = list.first(where: Self.isProjectAvailable) ?? list.first
                    }
                    let selectionChanged = self.selectedProjectKey != nextSelected?.stableKey || self.selectedProjectID != nextSelected?.project_id
                    if selectionChanged {
                        self.selectedProjectKey = nextSelected?.stableKey
                        self.selectedProjectID = nextSelected?.project_id
                    }
                    if !silent || changed || selectionChanged {
                        self.loadSessionsForSelectedProject()
                    }
                case .failure(let error):
                    if !silent {
                        self.projectsError = Self.formatProjectMutationError(error)
                    }
                }
            }
        }
    }

    func selectProject(_ project: ProjectRecord) {
        if selectedProjectKey != project.stableKey {
            projectsError = nil
        }
        selectedProjectKey = project.stableKey
        selectedProjectID = project.project_id
        loadSessionsForSelectedProject()
    }

    func selectProject(_ projectID: String) {
        if let match = projects.first(where: { $0.project_id == projectID }) {
            selectProject(match)
            return
        }
        if selectedProjectID != projectID {
            projectsError = nil
        }
        selectedProjectKey = nil
        selectedProjectID = projectID
        loadSessionsForSelectedProject()
    }

    static func formatProjectMutationError(_ error: Error) -> String {
        if let ipcError = error as? HostIPCError,
           case .rpc(_, let name, let message) = ipcError {
            switch name {
            case "project_has_active_work":
                return L10n.text(
                    "projects.error.active_work",
                    fallback: "This project still has active runs or desktop sessions. Stop them before removing the registration."
                )
            case "session_has_active_work":
                return L10n.text(
                    "sessions.error.active_work",
                    fallback: "This session still has active runs or desktop sessions. Stop them before archiving."
                )
            case "project_or_session_not_found":
                return L10n.text(
                    "projects.error.not_found",
                    fallback: "This project or session could not be found."
                )
            case "host_offline":
                return L10n.text(
                    "desktop.projects.error.host_offline",
                    fallback: "That host is currently offline. Reconnect it and try again."
                )
            case "host_not_found":
                return L10n.text(
                    "desktop.projects.error.host_not_found",
                    fallback: "That host is no longer paired with this Hub."
                )
            case "native_files_grant_required":
                return L10n.text(
                    "desktop.projects.error.grant_required",
                    fallback: "Remote host has not authorized Native Files access for this Hub yet. Grant file access on that host first."
                )
            case "native_files_scope_denied":
                return L10n.text(
                    "desktop.projects.error.scope_denied",
                    fallback: "That folder path is outside the authorized Native Files roots on the target host."
                )
            default:
                return message.isEmpty ? name : message
            }
        }
        return String(describing: error)
    }

    func loadSessionsForSelectedProject() {
        guard let project = selectedProject else {
            projectSessions = []
            return
        }
        let targetKey = project.stableKey
        let projectID = project.project_id
        let hostID = project.host_id
        let loader = loadProjectSessionsForHostAction
        worker.async { [weak self] in
            let result = Result { try loader(projectID, hostID) }
            DispatchQueue.main.async {
                guard let self, self.selectedProject?.stableKey == targetKey else { return }
                if case .success(let list) = result, self.projectSessions != list {
                    self.projectSessions = list
                }
            }
        }
    }

    func promptAndAddProject() {
        if hasMultipleProjectHosts {
            let preferredHost: String
            if selectedProjectHostFilter != "*",
               hubManagedHosts.contains(where: { $0.host_id == selectedProjectHostFilter }) {
                preferredHost = selectedProjectHostFilter
            } else {
                preferredHost = localHubHostID ?? hubManagedHosts.first?.host_id ?? ""
            }
            addProjectTargetHostID = preferredHost
            addProjectPath = ""
            addProjectName = ""
            addProjectWritable = true
            addProjectSheetError = nil
            addProjectSubmitting = false
            showAddProjectSheet = true
            return
        }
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
        projectsError = nil
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { try self.addProjectForHostAction(root, name, true, nil) }
            DispatchQueue.main.async {
                self.projectsLoading = false
                switch result {
                case .success(let created):
                    self.refreshProjects(silent: false, selectKey: created.stableKey)
                case .failure(let error):
                    self.projectsError = Self.formatProjectMutationError(error)
                }
            }
        }
    }

    func pickLocalFolderForAddProjectSheet() {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = false
        panel.canCreateDirectories = false
        panel.prompt = L10n.text("projects.choose", fallback: "Choose")
        guard panel.runModal() == .OK, let url = panel.url else { return }
        addProjectPath = url.path
        if addProjectName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            addProjectName = url.lastPathComponent
        }
        addProjectSheetError = nil
    }

    func openRemoteDirBrowser() {
        let targetHost = addProjectTargetHostID.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !targetHost.isEmpty, isHostOnline(targetHost) else {
            addProjectSheetError = L10n.text("desktop.projects.error.host_offline", fallback: "That host is currently offline. Reconnect it and try again.")
            return
        }
        remoteDirBrowserSearch = ""
        remoteDirBrowserSelectedPath = nil
        remoteDirBrowserError = nil
        showRemoteDirBrowser = true
        let initialPath = addProjectPath.trimmingCharacters(in: .whitespacesAndNewlines)
        loadRemoteDirectories(path: initialPath.isEmpty ? nil : initialPath)
    }

    func loadRemoteDirectories(path: String?) {
        let targetHost = addProjectTargetHostID.trimmingCharacters(in: .whitespacesAndNewlines)
        let hostParam: String? = targetHost.isEmpty ? nil : targetHost
        let showHidden = remoteDirBrowserShowHidden
        remoteDirBrowserRequestID += 1
        let reqID = remoteDirBrowserRequestID
        remoteDirBrowserLoading = true
        remoteDirBrowserError = nil
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { try self.browseDirectoriesAction(path, hostParam, showHidden) }
            DispatchQueue.main.async {
                guard reqID == self.remoteDirBrowserRequestID else { return }
                self.remoteDirBrowserLoading = false
                switch result {
                case .success(let output):
                    self.remoteDirBrowserPath = output.path
                    self.remoteDirBrowserParent = (output.parent?.isEmpty == false) ? output.parent : nil
                    self.remoteDirBrowserRoots = output.roots
                    self.remoteDirBrowserEntries = output.entries
                    self.remoteDirBrowserTruncated = output.truncated
                    self.remoteDirBrowserSelectedPath = output.path.isEmpty ? nil : output.path
                    self.remoteDirBrowserSearch = ""
                    self.remoteDirBrowserError = nil
                case .failure(let error):
                    self.remoteDirBrowserError = Self.formatProjectMutationError(error)
                }
            }
        }
    }

    func selectRemoteDirectory(_ path: String) {
        let trimmed = path.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        addProjectPath = trimmed
        if addProjectName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            let normalized = trimmed.replacingOccurrences(of: "\\", with: "/")
            let base = (normalized as NSString).lastPathComponent
            if !base.isEmpty && base != "/" {
                addProjectName = base
            }
        }
        addProjectSheetError = nil
        showRemoteDirBrowser = false
    }

    func submitAddProjectSheet() {
        let root = addProjectPath.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !root.isEmpty else {
            addProjectSheetError = L10n.text("desktop.projects.add_sheet.path_required", fallback: "Enter or choose a folder path.")
            return
        }
        let targetHost = addProjectTargetHostID.trimmingCharacters(in: .whitespacesAndNewlines)
        if !targetHost.isEmpty && !isHostLocal(targetHost) && !isHostOnline(targetHost) {
            addProjectSheetError = L10n.text("desktop.projects.error.host_offline", fallback: "That host is currently offline. Reconnect it and try again.")
            return
        }
        var name = addProjectName.trimmingCharacters(in: .whitespacesAndNewlines)
        if name.isEmpty {
            let normalized = root.replacingOccurrences(of: "\\", with: "/")
            name = (normalized as NSString).lastPathComponent
            if name.isEmpty || name == "/" { name = "Project" }
        }
        let writable = addProjectWritable
        let hostParam: String? = targetHost.isEmpty ? nil : targetHost
        addProjectSubmitting = true
        addProjectSheetError = nil
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { try self.addProjectForHostAction(root, name, writable, hostParam) }
            DispatchQueue.main.async {
                self.addProjectSubmitting = false
                switch result {
                case .success(let created):
                    self.showAddProjectSheet = false
                    self.refreshProjects(silent: false, selectKey: created.stableKey)
                case .failure(let error):
                    self.addProjectSheetError = Self.formatProjectMutationError(error)
                }
            }
        }
    }

    func copyPathToPasteboard(_ path: String) {
        let pb = NSPasteboard.general
        pb.clearContents()
        pb.setString(path, forType: .string)
    }

    func promptAndRenameProject(_ project: ProjectRecord) {
        guard let name = Self.promptForText(
            title: L10n.text("projects.rename.prompt", fallback: "Rename project"),
            initialValue: project.name
        ), !name.isEmpty else { return }
        let id = project.project_id
        let hostID = project.host_id
        let key = project.stableKey
        projectsLoading = true
        projectsError = nil
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { try self.renameProjectForHostAction(id, name, hostID) }
            DispatchQueue.main.async {
                self.projectsLoading = false
                switch result {
                case .success:
                    self.refreshProjects(silent: false, selectKey: key)
                case .failure(let error):
                    self.projectsError = Self.formatProjectMutationError(error)
                }
            }
        }
    }

    func confirmAndArchiveProject(_ project: ProjectRecord) {
        let isAvailable = Self.isProjectAvailable(project)
        let alert = NSAlert()
        alert.alertStyle = .warning
        alert.messageText = L10n.format("projects.archive.title", fallback: "Remove %@ from CodeBridge?", project.name)
        alert.informativeText = isAvailable
            ? L10n.text("projects.archive.detail", fallback: "Your files on disk will not be deleted. Idle sessions for this project will be archived.")
            : L10n.text("projects.archive.detail_unavailable", fallback: "This project's folder no longer exists on disk. Removing it cleans up the stale registration and archives its idle sessions.")
        alert.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel"))
        alert.addButton(withTitle: L10n.text("common.remove", fallback: "Remove"))
        guard alert.runModal() == .alertSecondButtonReturn else { return }
        archiveProjects([(id: project.project_id, hostID: project.host_id)])
    }

    func archiveProject(_ id: String) {
        let hostID = projects.first(where: { $0.project_id == id })?.host_id
        archiveProjects([(id: id, hostID: hostID)])
    }

    func confirmAndCleanUnavailableProjects() {
        let stale = unavailableProjects
        guard !stale.isEmpty else { return }
        let alert = NSAlert()
        alert.alertStyle = .warning
        alert.messageText = L10n.format(
            "projects.clean_unavailable.confirm_title",
            fallback: "Remove %d Unavailable Project(s)?",
            stale.count
        )
        let previewNames = stale.prefix(4).map(\.name).joined(separator: ", ")
        let suffix = stale.count > 4 ? " +\(stale.count - 4)" : ""
        alert.informativeText = L10n.format(
            "projects.clean_unavailable.confirm_detail",
            fallback: "Their folders no longer exist on disk (%@). No disk files will be touched; stale registrations and idle sessions will be archived.",
            previewNames + suffix
        )
        alert.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel"))
        alert.addButton(withTitle: L10n.text("projects.clean_unavailable.btn", fallback: "Remove All"))
        guard alert.runModal() == .alertSecondButtonReturn else { return }
        archiveProjects(stale.map { ($0.project_id, $0.host_id) })
    }

    func archiveProjects(_ ids: [String]) {
        let targets = ids.map { id in (id: id, hostID: projects.first(where: { $0.project_id == id })?.host_id) }
        archiveProjects(targets)
    }

    func archiveProjects(_ targets: [(id: String, hostID: String?)]) {
        var seen = Set<String>()
        let uniqueTargets = targets.filter { seen.insert("\($0.hostID ?? "")|\($0.id)").inserted }
        guard !uniqueTargets.isEmpty else { return }
        projectsLoading = true
        projectsError = nil
        let archive = archiveProjectForHostAction
        worker.async { [weak self] in
            var errors: [String] = []
            for target in uniqueTargets {
                do {
                    _ = try archive(target.id, target.hostID)
                } catch {
                    errors.append(Self.formatProjectMutationError(error))
                }
            }
            DispatchQueue.main.async {
                guard let self else { return }
                self.projectsLoading = false
                if !errors.isEmpty {
                    self.projectsError = errors.joined(separator: "\n")
                }
                self.refreshProjects(silent: false, preserveError: !errors.isEmpty)
            }
        }
    }

    func promptAndOpenSession(for project: ProjectRecord) {
        guard let title = Self.promptForText(
            title: L10n.text("sessions.new.prompt", fallback: "Session title"),
            initialValue: ""
        ) else { return }
        let id = project.project_id
        let hostID = project.host_id
        projectsError = nil
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { try self.openProjectSessionForHostAction(id, title, hostID) }
            DispatchQueue.main.async {
                switch result {
                case .success:
                    self.loadSessionsForSelectedProject()
                case .failure(let error):
                    self.projectsError = Self.formatProjectMutationError(error)
                }
            }
        }
    }

    func archiveProjectSession(_ session: ProjectSessionRecord) {
        let id = session.session_id
        let hostID = session.host_id ?? selectedProject?.host_id
        projectsError = nil
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { try self.archiveProjectSessionForHostAction(id, hostID) }
            DispatchQueue.main.async {
                switch result {
                case .success:
                    self.loadSessionsForSelectedProject()
                case .failure(let error):
                    self.projectsError = Self.formatProjectMutationError(error)
                }
            }
        }
    }

    func revealInFinder(_ path: String, selectFolderItself: Bool = false) {
        let fm = FileManager.default
        var isDir: ObjCBool = false
        if selectFolderItself || (fm.fileExists(atPath: path, isDirectory: &isDir) && !isDir.boolValue) {
            NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: path)])
        } else {
            NSWorkspace.shared.selectFile(nil, inFileViewerRootedAtPath: path)
        }
    }

    // MARK: - Client Plugins & Skills Export

    /// Normalizes a user-pasted Public URL on the client before sending to the daemon.
    static func normalizePublicURLInput(_ raw: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return "" }
        let lines = trimmed
            .components(separatedBy: .newlines)
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
        guard !lines.isEmpty else { return "" }
        var chosen = lines.first(where: { $0.hasPrefix("https://") || $0.hasPrefix("http://") }) ?? lines.last!
        if let firstToken = chosen.split(whereSeparator: { $0.isWhitespace }).first {
            chosen = String(firstToken)
        }
        if !chosen.contains("://") {
            chosen = "https://" + chosen
        }
        while chosen.hasSuffix("/") {
            chosen.removeLast()
        }
        if chosen.hasSuffix("/mcp") {
            chosen = String(chosen.dropLast(4))
        } else if chosen.hasSuffix("/sse") {
            chosen = String(chosen.dropLast(4))
        }
        while chosen.hasSuffix("/") {
            chosen.removeLast()
        }
        return chosen
    }

    /// Best currently available public HTTPS MCP endpoint (used as default when exporting packages).
    var resolvedExportMCPURL: String? {
        let custom = Self.normalizePublicURLInput(pluginExportMCPURLInput)
        if custom.hasPrefix("https://") {
            return "\(custom)/mcp"
        }
        if let cfMCP = activeCloudflareMCPURL {
            return cfMCP
        }
        if let pub = embeddedHubStatus?.public_url {
            let norm = Self.normalizePublicURLInput(pub)
            if norm.hasPrefix("https://") {
                return "\(norm)/mcp"
            }
        }
        return nil
    }

    /// Resolves the target `codebridge` skill folder inside a user-selected directory.
    /// Selecting an existing `codebridge` folder updates it in place rather than nesting `codebridge/codebridge`.
    static func resolvedGeminiSkillFolderPath(selectedDir: String) -> String {
        var cleaned = selectedDir.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cleaned.isEmpty else { return "" }
        while cleaned.count > 1 && cleaned.hasSuffix("/") {
            cleaned.removeLast()
        }
        let url = URL(fileURLWithPath: cleaned)
        if url.lastPathComponent.lowercased() == "codebridge" {
            return cleaned
        }
        return url.appendingPathComponent("codebridge").path
    }

    var chromeExtensionInstallPath: String {
        chromeExtensionInstallPathOverride ?? HostIPCPaths.chromeExtensionDirectory
    }

    private static func readChromeExtensionInstalledVersion(at installPath: String) -> String? {
        let manifestURL = URL(fileURLWithPath: installPath).appendingPathComponent("manifest.json")
        guard let data = try? Data(contentsOf: manifestURL),
              let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any]
        else {
            return nil
        }
        let version = (obj["version"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines)
        return (version?.isEmpty == false) ? version : "0.1.0"
    }

    func refreshChromeExtensionInstallStatus() {
        let resolved = Self.readChromeExtensionInstalledVersion(at: chromeExtensionInstallPath)
        if chromeExtensionInstalledVersion != resolved {
            chromeExtensionInstalledVersion = resolved
        }
    }

    func refreshChromeExtensionInstallStatusAsync() {
        let installPath = chromeExtensionInstallPath
        DispatchQueue.global(qos: .utility).async { [weak self] in
            let resolved = Self.readChromeExtensionInstalledVersion(at: installPath)
            DispatchQueue.main.async {
                guard let self else { return }
                if self.chromeExtensionInstalledVersion != resolved {
                    self.chromeExtensionInstalledVersion = resolved
                }
            }
        }
    }

    func deployGeminiChromeExtensionLocally(revealOnSuccess: Bool = true) {
        exportClientPackage(
            kind: .geminiChromeExtDir,
            outputPath: chromeExtensionInstallPath,
            revealOnSuccess: revealOnSuccess
        )
    }

    func copyChromeExtensionsURL() {
        let pb = NSPasteboard.general
        pb.clearContents()
        pb.setString("chrome://extensions/", forType: .string)
        pluginExportFeedback = L10n.text(
            "desktop.export.chrome_ext.copied_url",
            fallback: "Copied chrome://extensions/ — paste it into Chrome's address bar, enable Developer mode, and load or reload the extension folder."
        )
        pluginExportFeedbackIsError = false
    }

    func suggestedExportFilename(for kind: ClientPackageExportKind) -> String {
        let ver = pluginExportVersionInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let suffix = ver.isEmpty ? "1.0.25" : ver
        switch kind {
        case .geminiSkills:
            return "codebridge-gemini-skills-\(suffix).zip"
        case .geminiSkillsDir:
            return "codebridge"
        case .geminiChromeExt:
            let extVer = chromeExtensionInstalledVersion ?? "0.1.0"
            return "codebridge-gemini-guardian-\(extVer).zip"
        case .geminiChromeExtDir:
            return "gemini-auto-allow"
        case .chatgptUnified:
            let ext = pluginExportFormatUnifiedZip ? "zip" : "tar.gz"
            return "codebridge-unified-\(suffix).\(ext)"
        case .chatgptPlugin:
            return "codebridge-plugin-v2-\(ver.isEmpty ? "1.0.18" : ver).zip"
        }
    }

    func exportClientPackageWithSavePanel(kind: ClientPackageExportKind) {
        guard pluginExportBusyKind == nil else { return }
        if kind == .geminiChromeExtDir {
            deployGeminiChromeExtensionLocally(revealOnSuccess: true)
            return
        }
        if kind == .chatgptPlugin && resolvedExportMCPURL == nil {
            pluginExportFeedback = L10n.text(
                "desktop.export.error.mcp_url_required",
                fallback: "Enter an https://.../mcp endpoint URL (or start Cloudflare Tunnel) before generating a full ChatGPT/Codex plugin ZIP."
            )
            pluginExportFeedbackIsError = true
            return
        }

        if kind == .geminiSkillsDir {
            let panel = NSOpenPanel()
            panel.canChooseDirectories = true
            panel.canChooseFiles = false
            panel.allowsMultipleSelection = false
            panel.canCreateDirectories = true
            panel.title = L10n.text(
                "desktop.export.panel.gemini_dir_title",
                fallback: "Choose Destination Folder for Gemini Skill (codebridge/)"
            )
            panel.prompt = L10n.text("desktop.export.panel.export_folder_button", fallback: "Export Folder")
            if let downloads = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask).first {
                panel.directoryURL = downloads
            }
            guard panel.runModal() == .OK, let url = panel.url else { return }
            let targetDir = Self.resolvedGeminiSkillFolderPath(selectedDir: url.path)
            exportClientPackage(kind: kind, outputPath: targetDir, revealOnSuccess: true)
            return
        }

        let panel = NSSavePanel()
        panel.canCreateDirectories = true
        panel.isExtensionHidden = false
        panel.nameFieldStringValue = suggestedExportFilename(for: kind)
        switch kind {
        case .geminiSkills:
            panel.title = L10n.text("desktop.export.panel.gemini_title", fallback: "Save Gemini / Muse Skills ZIP")
            panel.prompt = L10n.text("desktop.export.panel.save_button", fallback: "Export")
        case .geminiSkillsDir, .geminiChromeExtDir:
            break
        case .geminiChromeExt:
            panel.title = L10n.text("desktop.export.panel.chrome_ext_title", fallback: "Save Gemini Auto-Allow Chrome Extension ZIP")
            panel.prompt = L10n.text("desktop.export.panel.save_button", fallback: "Export")
        case .chatgptUnified:
            panel.title = L10n.text("desktop.export.panel.unified_title", fallback: "Save ChatGPT Unified Plugin")
            panel.prompt = L10n.text("desktop.export.panel.save_button", fallback: "Export")
        case .chatgptPlugin:
            panel.title = L10n.text("desktop.export.panel.plugin_title", fallback: "Save ChatGPT / Codex Full Plugin ZIP")
            panel.prompt = L10n.text("desktop.export.panel.save_button", fallback: "Export")
        }
        if let downloads = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask).first {
            panel.directoryURL = downloads
        }
        guard panel.runModal() == .OK, let url = panel.url else { return }
        exportClientPackage(kind: kind, outputPath: url.path, revealOnSuccess: true)
    }

    func exportClientPackage(kind: ClientPackageExportKind, outputPath: String, revealOnSuccess: Bool = false) {
        guard pluginExportBusyKind == nil else { return }
        let trimmedOut = outputPath.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedOut.isEmpty else { return }

        let mcpURL = resolvedExportMCPURL
        if kind == .chatgptPlugin && mcpURL == nil {
            pluginExportFeedback = L10n.text(
                "desktop.export.error.mcp_url_required",
                fallback: "Enter an https://.../mcp endpoint URL (or start Cloudflare Tunnel) before generating a full ChatGPT/Codex plugin ZIP."
            )
            pluginExportFeedbackIsError = true
            return
        }

        let appIDTrimmed = pluginExportAppIDInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let nameTrimmed = pluginExportPluginNameInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let versionTrimmed = pluginExportVersionInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let isGeminiKind = (kind == .geminiSkills || kind == .geminiSkillsDir)
        let isChromeExtKind = (kind == .geminiChromeExt || kind == .geminiChromeExtDir)

        let params = HubExportPackageParams(
            kind: kind.rawValue,
            outputPath: trimmedOut,
            mcpURL: isChromeExtKind ? nil : mcpURL,
            appID: (isGeminiKind || isChromeExtKind) ? nil : (appIDTrimmed.isEmpty ? nil : appIDTrimmed),
            pluginName: (isGeminiKind || isChromeExtKind) ? nil : (nameTrimmed.isEmpty ? nil : nameTrimmed),
            version: isChromeExtKind ? nil : (versionTrimmed.isEmpty ? nil : versionTrimmed)
        )

        pluginExportBusyKind = kind
        pluginExportFeedback = nil
        pluginExportFeedbackIsError = false
        let action = exportPackageAction
        worker.async { [weak self] in
            let outcome = action(params)
            DispatchQueue.main.async {
                guard let self else { return }
                self.pluginExportBusyKind = nil
                if let res = outcome.result {
                    self.lastExportedPackage = res
                    let fileName = URL(fileURLWithPath: res.output_path).lastPathComponent
                    let sizeKB = max(1, Int((Double(res.size_bytes) / 1024.0).rounded()))
                    let isFolderExport = (kind == .geminiSkillsDir || kind == .geminiChromeExtDir)
                    if kind == .geminiChromeExtDir {
                        let pb = NSPasteboard.general
                        pb.clearContents()
                        pb.setString(res.output_path, forType: .string)
                        self.chromeExtensionInstalledVersion = res.version ?? self.chromeExtensionInstalledVersion ?? "0.1.0"
                        self.refreshChromeExtensionInstallStatus()
                        self.pluginExportFeedback = L10n.format(
                            "desktop.export.chrome_ext.success_dir",
                            fallback: "Deployed Chrome extension v%@ (%d files, %d KB) and copied the path. Open chrome://extensions/ → enable Developer mode → Load unpacked (Cmd+Shift+G to paste), or click Reload if already installed.",
                            res.version ?? "0.1.0",
                            res.file_count,
                            sizeKB
                        )
                    } else if kind == .geminiChromeExt {
                        self.pluginExportFeedback = L10n.format(
                            "desktop.export.chrome_ext.success_zip",
                            fallback: "Exported %@ (%d files, %d KB). Unzip to a permanent folder and load via chrome://extensions/ → Load unpacked.",
                            fileName,
                            res.file_count,
                            sizeKB
                        )
                    } else if kind == .geminiSkillsDir {
                        self.pluginExportFeedback = L10n.format(
                            "desktop.export.success_folder",
                            fallback: "Exported \"%@/\" folder (%d Markdown files, %d KB). Drag it directly into Gemini Web → Customize → Skills → Upload Skill.",
                            fileName,
                            res.file_count,
                            sizeKB
                        )
                    } else {
                        self.pluginExportFeedback = L10n.format(
                            "desktop.export.success",
                            fallback: "Exported %@ (%d KB, %d skills).",
                            fileName,
                            sizeKB,
                            res.skills.count
                        )
                    }
                    self.pluginExportFeedbackIsError = false
                    if revealOnSuccess {
                        self.revealInFinder(res.output_path, selectFolderItself: isFolderExport)
                    }
                } else {
                    self.pluginExportFeedback = outcome.error ?? L10n.text(
                        "desktop.export.failed",
                        fallback: "Failed to export package."
                    )
                    self.pluginExportFeedbackIsError = true
                }
            }
        }
    }

    // MARK: - Embedded HTTP MCP Hub & Universal Remote MCP Hub

    func refreshEmbeddedHub(silent: Bool = false) {
        guard !embeddedHubInFlight else { return }
        embeddedHubInFlight = true
        if !silent {
            embeddedHubLoading = true
        }
        let loader = loadEmbeddedHubStatus
        worker.async { [weak self] in
            let outcome = loader()
            DispatchQueue.main.async {
                guard let self else { return }
                self.embeddedHubInFlight = false
                if self.embeddedHubLoading {
                    self.embeddedHubLoading = false
                }
                if let status = outcome.status {
                    if self.embeddedHubStatus != status {
                        self.embeddedHubStatus = status
                    }
                    self.syncDefaultEmbeddedTokenScopeIfNeeded(hasRemoteToken: status.has_remote_token)
                    self.syncHookBaseURLToMessages()
                    if self.embeddedHubError != nil {
                        self.embeddedHubError = nil
                    }
                    if !self.embeddedFormDirty {
                        if self.embeddedEnabledInput != status.enabled {
                            self.embeddedEnabledInput = status.enabled
                        }
                        if let listen = status.listen_addr, !listen.isEmpty, self.embeddedListenInput != listen {
                            self.embeddedListenInput = listen
                        }
                        let nextPub = status.public_url ?? ""
                        if self.embeddedPublicURLInput != nextPub {
                            self.embeddedPublicURLInput = nextPub
                        }
                        if self.embeddedAcceptPeersInput != status.accept_peers {
                            self.embeddedAcceptPeersInput = status.accept_peers
                        }
                        if self.embeddedStatelessInput != status.stateless {
                            self.embeddedStatelessInput = status.stateless
                        }
                        if self.embeddedAllowComputerInput != status.allow_computer {
                            self.embeddedAllowComputerInput = status.allow_computer
                        }
                        let nextOAuthEnabled = status.oauth_enabled
                            || status.auth_mode == "oauth"
                            || status.auth_mode == "both"
                        if self.embeddedOAuthEnabledInput != nextOAuthEnabled {
                            self.embeddedOAuthEnabledInput = nextOAuthEnabled
                        }
                        let nextOAuthUser = (status.oauth_username?.trimmingCharacters(in: .whitespacesAndNewlines)).flatMap { $0.isEmpty ? nil : $0 } ?? "admin"
                        if self.embeddedOAuthUsernameInput != nextOAuthUser {
                            self.embeddedOAuthUsernameInput = nextOAuthUser
                        }
                    }
                } else if !silent {
                    self.embeddedHubError = outcome.error
                }
            }
        }
    }

    func applyEmbeddedHubConfiguration(fromOAuthCard: Bool = false) {
        guard !embeddedHubApplying else { return }
        let listen = embeddedListenInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let pubURL = Self.normalizePublicURLInput(embeddedPublicURLInput)
        if pubURL != embeddedPublicURLInput {
            embeddedPublicURLInput = pubURL
        }
        let enableServer = fromOAuthCard ? (embeddedEnabledInput || embeddedOAuthEnabledInput) : embeddedEnabledInput
        let oauthEnabled = embeddedOAuthEnabledInput
        let oauthUser = embeddedOAuthUsernameInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let oauthPass = embeddedOAuthPasswordInput

        if enableServer && oauthEnabled && oauthPass.isEmpty && embeddedHubStatus?.oauth_has_password != true {
            let msg = L10n.text(
                "desktop.oauth.error.password_required",
                fallback: "Set an OAuth login password (at least 4 characters) before enabling OAuth 2.1."
            )
            if fromOAuthCard {
                oauthFeedback = msg
                oauthFeedbackIsError = true
            } else {
                embeddedFeedback = msg
                embeddedFeedbackIsError = true
            }
            return
        }

        embeddedHubApplying = true
        if fromOAuthCard {
            oauthFeedback = nil
            oauthFeedbackIsError = false
        } else {
            embeddedFeedback = nil
            embeddedFeedbackIsError = false
        }

        let params = EmbeddedHubConfigureParams(
            enabled: enableServer,
            listenAddr: listen.isEmpty ? "127.0.0.1:8090" : listen,
            publicURL: pubURL.isEmpty ? nil : pubURL,
            authMode: oauthEnabled ? "both" : "bearer",
            acceptPeers: embeddedAcceptPeersInput,
            stateless: embeddedStatelessInput,
            behindReverseProxy: false,
            insecureLAN: false,
            allowComputer: embeddedAllowComputerInput,
            schemaProfile: "universal",
            oauthUsername: oauthUser.isEmpty ? "admin" : oauthUser,
            oauthPassword: oauthPass.isEmpty ? nil : oauthPass
        )
        let action = configureEmbeddedHubAction
        worker.async { [weak self] in
            let outcome = action(params)
            DispatchQueue.main.async {
                guard let self else { return }
                self.embeddedHubApplying = false
                if let status = outcome.status {
                    self.embeddedHubStatus = status
                    self.embeddedHubError = nil
                    self.embeddedEnabledInput = status.enabled
                    self.embeddedStatelessInput = status.stateless
                    self.embeddedOAuthPasswordInput = ""
                    self.embeddedFormDirty = false
                    if fromOAuthCard {
                        self.oauthFeedback = status.oauth_enabled
                            ? L10n.text("desktop.oauth.applied_enabled", fallback: "OAuth 2.1 Authorization Server is active (Bearer tokens remain supported).")
                            : L10n.text("desktop.oauth.applied_disabled", fallback: "OAuth 2.1 disabled (Bearer token mode only).")
                        self.oauthFeedbackIsError = false
                    } else {
                        self.embeddedFeedback = status.running
                            ? L10n.format(
                                "desktop.hub.embedded.applied_running",
                                fallback: "Embedded HTTP MCP Server is running at %@.",
                                self.embeddedMCPURL
                            )
                            : L10n.text("desktop.hub.embedded.applied_stopped", fallback: "Embedded HTTP MCP Server stopped.")
                        self.embeddedFeedbackIsError = false
                    }
                    self.refreshOverview()
                    self.refreshPermissions(silent: true)
                    self.refreshCloudflareTunnel(silent: true)
                    if self.cfTunnelStatus?.enabled == true {
                        DispatchQueue.main.asyncAfter(deadline: .now() + 1.8) { [weak self] in
                            self?.refreshCloudflareTunnel(silent: true)
                            self?.refreshEmbeddedHub(silent: true)
                        }
                    }
                } else {
                    let errMsg = outcome.error ?? L10n.text("desktop.hub.embedded.apply_failed", fallback: "Failed to update Embedded HTTP MCP Server.")
                    if fromOAuthCard {
                        self.oauthFeedback = errMsg
                        self.oauthFeedbackIsError = true
                    } else {
                        self.embeddedFeedback = errMsg
                        self.embeddedFeedbackIsError = true
                    }
                }
            }
        }
    }

    func createEmbeddedPeerEnrollment(ttlSeconds: Int = 600) {
        guard !embeddedPeerBusy else { return }
        embeddedPeerBusy = true
        embeddedPeerFeedback = nil
        embeddedPeerFeedbackIsError = false
        let action = createEmbeddedPeerEnrollmentAction
        let params = HubEmbeddedPeerEnrollParams(ttlSeconds: ttlSeconds)
        worker.async { [weak self] in
            let outcome = action(params)
            DispatchQueue.main.async {
                guard let self else { return }
                self.embeddedPeerBusy = false
                if let result = outcome.result {
                    self.embeddedHubStatus = result.embedded_status
                    self.latestEmbeddedPeerEnrollCode = result.enrollment_code
                    self.latestEmbeddedPeerEnrollExpiresAt = result.expires_at
                    self.latestEmbeddedPeerEnrollHubURL = result.hub_url
                    self.embeddedPeerFeedback = L10n.text(
                        "desktop.hub.embedded.peers.enrolled_code",
                        fallback: "Generated a one-time pairing code (valid for 10 minutes)."
                    )
                    self.embeddedPeerFeedbackIsError = false
                } else {
                    self.embeddedPeerFeedback = outcome.error ?? L10n.text(
                        "desktop.hub.embedded.peers.enroll_failed",
                        fallback: "Failed to generate pairing code."
                    )
                    self.embeddedPeerFeedbackIsError = true
                }
            }
        }
    }

    func dismissLatestEmbeddedPeerEnrollCode() {
        latestEmbeddedPeerEnrollCode = nil
        latestEmbeddedPeerEnrollExpiresAt = nil
        latestEmbeddedPeerEnrollHubURL = nil
    }

    func updateEmbeddedHostMeta(
        hostID: String,
        name: String,
        note: String,
        completion: (@MainActor (Bool, String?) -> Void)? = nil
    ) {
        let trimmedID = hostID.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedID.isEmpty, !embeddedPeerBusy else { return }
        embeddedPeerBusy = true
        embeddedPeerFeedback = nil
        embeddedPeerFeedbackIsError = false
        let action = updateEmbeddedHostMetaAction
        let params = HubEmbeddedHostUpdateParams(
            hostID: trimmedID,
            name: name.trimmingCharacters(in: .whitespacesAndNewlines),
            note: note.trimmingCharacters(in: .whitespacesAndNewlines)
        )
        worker.async { [weak self] in
            let outcome = action(params)
            DispatchQueue.main.async {
                guard let self else { return }
                self.embeddedPeerBusy = false
                if let result = outcome.result {
                    self.embeddedHubStatus = result.embedded_status
                    self.embeddedPeerFeedback = L10n.format(
                        "desktop.hub.host.edit.saved",
                        fallback: "Updated host \"%@\".",
                        result.name
                    )
                    self.embeddedPeerFeedbackIsError = false
                    completion?(true, nil)
                } else {
                    let msg = outcome.error ?? L10n.text(
                        "desktop.hub.host.edit.failed",
                        fallback: "Failed to save host name and remark."
                    )
                    self.embeddedPeerFeedback = msg
                    self.embeddedPeerFeedbackIsError = true
                    completion?(false, msg)
                }
            }
        }
    }

    func revokeEmbeddedPeer(hostID: String) {
        let trimmed = hostID.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, !embeddedPeerBusy else { return }
        embeddedPeerBusy = true
        embeddedPeerFeedback = nil
        embeddedPeerFeedbackIsError = false
        let action = revokeEmbeddedPeerAction
        worker.async { [weak self] in
            let outcome = action(trimmed)
            DispatchQueue.main.async {
                guard let self else { return }
                self.embeddedPeerBusy = false
                if let result = outcome.result {
                    self.embeddedHubStatus = result.embedded_status
                    self.embeddedPeerFeedback = L10n.format(
                        "desktop.hub.embedded.peers.revoked",
                        fallback: "Revoked peer host %@.",
                        result.host_id
                    )
                    self.embeddedPeerFeedbackIsError = false
                } else {
                    self.embeddedPeerFeedback = outcome.error ?? L10n.text(
                        "desktop.hub.embedded.peers.revoke_failed",
                        fallback: "Failed to revoke peer host."
                    )
                    self.embeddedPeerFeedbackIsError = true
                }
            }
        }
    }

    func createOAuthStaticClient() {
        guard !oauthBusy else { return }
        let rawURIs = oauthRedirectURIInput
            .components(separatedBy: CharacterSet(charactersIn: ",\n"))
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
        guard !rawURIs.isEmpty else {
            oauthFeedback = L10n.text(
                "desktop.oauth.error.redirect_required",
                fallback: "Paste the Redirect URI copied from Gemini / ChatGPT (e.g. https://...)."
            )
            oauthFeedbackIsError = true
            return
        }
        let name = oauthClientNameInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let note = oauthClientNoteInput.trimmingCharacters(in: .whitespacesAndNewlines)
        oauthBusy = true
        oauthFeedback = nil
        oauthFeedbackIsError = false
        let params = HubOAuthClientCreateParams(
            name: name.isEmpty ? "Gemini Web" : name,
            note: note.isEmpty ? nil : note,
            redirectURIs: rawURIs
        )
        let action = createOAuthClientAction
        worker.async { [weak self] in
            let outcome = action(params)
            DispatchQueue.main.async {
                guard let self else { return }
                self.oauthBusy = false
                if let result = outcome.result {
                    self.embeddedHubStatus = result.embedded_status
                    self.latestOAuthClientID = result.client.client_id
                    self.latestOAuthClientSecret = result.client_secret
                    self.oauthRedirectURIInput = ""
                    self.oauthClientNoteInput = ""
                    self.oauthFeedback = L10n.text(
                        "desktop.oauth.client_created",
                        fallback: "OAuth Client ID and Secret generated (Secret is shown once below)."
                    )
                    self.oauthFeedbackIsError = false
                } else {
                    self.oauthFeedback = outcome.error ?? L10n.text("desktop.oauth.client_create_failed", fallback: "Failed to create OAuth client.")
                    self.oauthFeedbackIsError = true
                }
            }
        }
    }

    func promptAndEditConnectedAppNote(byID appID: String) {
        guard let app = unifiedConnectedApps.first(where: { $0.id == appID }) else { return }
        promptAndEditConnectedAppNote(app)
    }

    func promptAndEditConnectedAppNote(_ app: UnifiedConnectedApp) {
        guard let edited = Self.promptForText(
            title: L10n.format("desktop.connected_apps.note.prompt_title", fallback: "Account Note for %@", app.displayName),
            informativeText: L10n.text(
                "desktop.connected_apps.note.prompt_detail",
                fallback: "Add a short label (e.g. Work, Personal, Team) to tell multiple accounts apart in Connected Apps and Session Logs. Leave empty to clear."
            ),
            placeholder: L10n.text("desktop.connected_apps.note.placeholder", fallback: "e.g. Work Account / Personal"),
            initialValue: app.accountNote ?? ""
        ) else { return }
        updateConnectedAppNote(app, note: edited)
    }

    func updateConnectedAppNote(_ app: UnifiedConnectedApp, note: String, name: String? = nil) {
        let trimmedNote = note.trimmingCharacters(in: .whitespacesAndNewlines)
        if let oauth = app.oauthClient {
            guard !oauthBusy else { return }
            oauthBusy = true
            oauthFeedback = nil
            oauthFeedbackIsError = false
            let params = HubOAuthClientUpdateParams(
                clientID: oauth.client_id,
                name: name,
                note: trimmedNote
            )
            let action = updateOAuthClientAction
            worker.async { [weak self] in
                let outcome = action(params)
                DispatchQueue.main.async {
                    guard let self else { return }
                    self.oauthBusy = false
                    if let result = outcome.result {
                        self.embeddedHubStatus = result.embedded_status
                        self.preferences.setConnectedAppNote("", for: app.id)
                        self.oauthFeedback = trimmedNote.isEmpty
                            ? L10n.text("desktop.connected_apps.note.cleared", fallback: "Account note cleared.")
                            : L10n.format("desktop.connected_apps.note.saved", fallback: "Account note updated: %@", trimmedNote)
                        self.oauthFeedbackIsError = false
                    } else {
                        self.oauthFeedback = outcome.error ?? L10n.text("desktop.connected_apps.note.save_failed", fallback: "Failed to save account note.")
                        self.oauthFeedbackIsError = true
                    }
                }
            }
        } else {
            preferences.setConnectedAppNote(trimmedNote, for: app.id)
            syncConnectedAppsToRecords()
            oauthFeedback = trimmedNote.isEmpty
                ? L10n.text("desktop.connected_apps.note.cleared", fallback: "Account note cleared.")
                : L10n.format("desktop.connected_apps.note.saved", fallback: "Account note updated: %@", trimmedNote)
            oauthFeedbackIsError = false
        }
    }

    func dismissLatestOAuthClientCredentials() {
        latestOAuthClientID = nil
        latestOAuthClientSecret = nil
    }

    func dismissLatestEmbeddedToken() {
        latestEmbeddedToken = nil
    }

    func deleteOAuthClient(_ clientID: String) {
        guard !oauthBusy else { return }
        oauthBusy = true
        oauthFeedback = nil
        oauthFeedbackIsError = false
        let action = deleteOAuthClientAction
        worker.async { [weak self] in
            let outcome = action(clientID)
            DispatchQueue.main.async {
                guard let self else { return }
                self.oauthBusy = false
                if let result = outcome.result {
                    self.embeddedHubStatus = result.embedded_status
                    if self.latestOAuthClientID == clientID {
                        self.latestOAuthClientID = nil
                        self.latestOAuthClientSecret = nil
                    }
                    self.oauthFeedback = L10n.text("desktop.oauth.client_deleted", fallback: "OAuth client revoked.")
                    self.oauthFeedbackIsError = false
                } else {
                    self.oauthFeedback = outcome.error ?? L10n.text("desktop.oauth.client_delete_failed", fallback: "Failed to revoke OAuth client.")
                    self.oauthFeedbackIsError = true
                }
            }
        }
    }

    func rotateEmbeddedLocalToken() {
        guard !embeddedHubApplying else { return }
        embeddedHubApplying = true
        embeddedFeedback = nil
        embeddedFeedbackIsError = false
        let scope = embeddedTokenScopeInput == "remote_ai" ? "remote_ai" : "local_mcp"
        if preferences.embeddedTokenScope != scope {
            preferences.embeddedTokenScope = scope
        }
        let params = HubTokenRotateParams(
            scopeChannel: scope,
            label: scope == "remote_ai" ? "macOS Desktop (Remote AI)" : "macOS Desktop (Local)",
            allowComputer: embeddedAllowComputerInput
        )
        let action = rotateHubTokenAction
        worker.async { [weak self] in
            let outcome = action(params)
            DispatchQueue.main.async {
                guard let self else { return }
                self.embeddedHubApplying = false
                if let result = outcome.result {
                    self.latestEmbeddedToken = result.token
                    self.embeddedHubStatus = result.embedded_status
                    self.embeddedHubError = nil
                    self.embeddedFeedback = L10n.text(
                        "desktop.hub.embedded.token_rotated",
                        fallback: "Generated a new Bearer token (shown once below; previous token for this channel was revoked)."
                    )
                    self.embeddedFeedbackIsError = false
                } else {
                    self.embeddedFeedback = outcome.error ?? L10n.text("desktop.hub.embedded.token_failed", fallback: "Failed to rotate Bearer token.")
                    self.embeddedFeedbackIsError = true
                }
            }
        }
    }

    // MARK: - Cloudflare Tunnel (cloudflared)

    func refreshCloudflareTunnel(silent: Bool = false) {
        guard !cfTunnelInFlight else { return }
        cfTunnelInFlight = true
        if !silent {
            cfTunnelLoading = true
        }
        let loader = loadCloudflareTunnelStatus
        worker.async { [weak self] in
            let outcome = loader()
            DispatchQueue.main.async {
                guard let self else { return }
                self.cfTunnelInFlight = false
                if self.cfTunnelLoading {
                    self.cfTunnelLoading = false
                }
                if let status = outcome.status {
                    if self.cfTunnelStatus != status {
                        self.cfTunnelStatus = status
                    }
                    self.syncDefaultEmbeddedTokenScopeIfNeeded(cfEnabled: status.enabled)
                    self.syncHookBaseURLToMessages()
                    self.clearRecoveredTransientFeedbacks()
                    self.reconcileChannelStatusPolling()
                    if self.cfTunnelError != nil {
                        self.cfTunnelError = nil
                    }
                    if !self.cfFormDirty {
                        if self.cfEnabledInput != status.enabled {
                            self.cfEnabledInput = status.enabled
                        }
                        let normalizedMode = status.mode == "named" ? "named" : "quick"
                        if self.cfModeInput != normalizedMode {
                            self.cfModeInput = normalizedMode
                        }
                        let nextPub = status.public_url ?? ""
                        if self.cfPublicURLInput != nextPub {
                            self.cfPublicURLInput = nextPub
                        }
                        let nextBin = status.binary ?? ""
                        if self.cfBinaryPathInput != nextBin {
                            self.cfBinaryPathInput = nextBin
                        }
                        let nextProto: String
                        switch (status.configured_protocol ?? "").lowercased() {
                        case "http2": nextProto = "http2"
                        case "quic": nextProto = "quic"
                        default: nextProto = "auto"
                        }
                        if self.cfProtocolInput != nextProto {
                            self.cfProtocolInput = nextProto
                        }
                        let nextEdgeIP: String
                        switch (status.edge_ip_version ?? "").lowercased() {
                        case "4", "ipv4": nextEdgeIP = "4"
                        case "6", "ipv6": nextEdgeIP = "6"
                        default: nextEdgeIP = "auto"
                        }
                        if self.cfEdgeIPVersionInput != nextEdgeIP {
                            self.cfEdgeIPVersionInput = nextEdgeIP
                        }
                        let nextProxy = status.proxy_url ?? ""
                        if self.cfProxyURLInput != nextProxy {
                            self.cfProxyURLInput = nextProxy
                        }
                    }
                } else if !silent {
                    self.cfTunnelError = outcome.error
                }
            }
        }
    }

    func applyCloudflareTunnelConfiguration(overrideEnabled: Bool? = nil) {
        guard !cfTunnelApplying else { return }
        let enabled = overrideEnabled ?? cfEnabledInput
        let mode = cfModeInput == "named" ? "named" : "quick"
        let trimmedPub = Self.normalizePublicURLInput(cfPublicURLInput)
        if trimmedPub != cfPublicURLInput {
            cfPublicURLInput = trimmedPub
        }
        let pastedToken = Self.extractCloudflareTunnelToken(cfTokenInput)
        let trimmedBin = cfBinaryPathInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let normalizedProto: String = {
            switch cfProtocolInput.lowercased() {
            case "http2": return "http2"
            case "quic": return "quic"
            default: return "auto"
            }
        }()
        let normalizedEdgeIP: String = {
            switch cfEdgeIPVersionInput.lowercased() {
            case "4", "ipv4": return "4"
            case "6", "ipv6": return "6"
            default: return "auto"
            }
        }()
        let normalizedProxy = Self.normalizeCloudflareProxyURLInput(cfProxyURLInput)
        if normalizedProxy != cfProxyURLInput {
            cfProxyURLInput = normalizedProxy
        }
        if !normalizedProxy.isEmpty && !Self.isValidCloudflareProxyURL(normalizedProxy) {
            cfFeedback = L10n.text(
                "desktop.cf.error.proxy_url_invalid",
                fallback: "Proxy URL must be http://host:port or socks5://host:port (e.g. http://127.0.0.1:7897)."
            )
            cfFeedbackIsError = true
            return
        }
        let existingTokenFile = cfTunnelStatus?.token_file ?? ""
        let alreadyHasToken = cfTunnelStatus?.has_token == true

        if !trimmedPub.isEmpty && !trimmedPub.hasPrefix("https://") {
            cfFeedback = L10n.text("desktop.cf.error.public_url_https", fallback: "Public Hostname must start with https:// (e.g. https://mcp.example.com).")
            cfFeedbackIsError = true
            return
        }
        if enabled && mode == "named" && pastedToken.isEmpty && !alreadyHasToken {
            let defaultExists = !existingTokenFile.isEmpty && FileManager.default.fileExists(atPath: existingTokenFile)
            if !defaultExists {
                cfFeedback = L10n.text("desktop.cf.error.token_required", fallback: "Paste a Cloudflare Tunnel Token from Cloudflare Zero Trust.")
                cfFeedbackIsError = true
                return
            }
        }

        let wasCFEnabled = cfTunnelStatus?.enabled == true
        cfTunnelApplying = true
        cfFeedback = nil
        cfFeedbackIsError = false
        let action = configureCloudflareTunnelAction
        worker.async { [weak self] in
            do {
                var tokenFile: String?
                if !pastedToken.isEmpty {
                    tokenFile = try Self.writeCloudflareTokenFile(pastedToken)
                } else if mode == "named" {
                    if !existingTokenFile.isEmpty {
                        tokenFile = existingTokenFile
                    } else if FileManager.default.fileExists(atPath: HostIPCPaths.cloudflareTokenPath) {
                        tokenFile = HostIPCPaths.cloudflareTokenPath
                    }
                }
                let params = CloudflareTunnelConfigureParams(
                    enabled: enabled,
                    mode: mode,
                    publicURL: trimmedPub.isEmpty ? nil : trimmedPub,
                    tokenFile: tokenFile,
                    binaryPath: trimmedBin.isEmpty ? nil : trimmedBin,
                    transportProtocol: normalizedProto,
                    edgeIPVersion: normalizedEdgeIP,
                    proxyURL: normalizedProxy.isEmpty ? nil : normalizedProxy
                )
                let outcome = action(params)
                DispatchQueue.main.async {
                    guard let self else { return }
                    self.cfTunnelApplying = false
                    if let status = outcome.status {
                        self.cfTunnelStatus = status
                        if status.enabled {
                            if !wasCFEnabled {
                                self.setEmbeddedTokenScope("remote_ai")
                            } else {
                                self.syncDefaultEmbeddedTokenScopeIfNeeded(cfEnabled: true)
                            }
                        }
                        self.cfTunnelError = nil
                        self.cfTokenInput = ""
                        self.cfEnabledInput = status.enabled
                        self.cfLatencyResult = nil
                        self.cfLatencyError = nil
                        self.cfProtocolInput = status.configured_protocol ?? normalizedProto
                        self.cfEdgeIPVersionInput = status.edge_ip_version ?? normalizedEdgeIP
                        self.cfProxyURLInput = status.proxy_url ?? ""
                        self.cfFormDirty = false
                        if !status.enabled {
                            self.cfFeedback = L10n.text("desktop.cf.applied_stopped", fallback: "Cloudflare Tunnel stopped.")
                            self.cfFeedbackClearsOnRunning = false
                        } else if status.state == "waiting_for_hub" {
                            self.cfFeedback = L10n.text(
                                "desktop.cf.applied_waiting_hub",
                                fallback: "Cloudflare Tunnel enabled — turn on Embedded HTTP MCP Server above to start exposing it."
                            )
                            self.cfFeedbackClearsOnRunning = true
                        } else if status.state == "running", let url = status.effective_url, !url.isEmpty {
                            self.cfFeedback = L10n.format(
                                "desktop.cf.applied_running",
                                fallback: "Cloudflare Tunnel is live at %@.",
                                url
                            )
                            self.cfFeedbackClearsOnRunning = false
                        } else if status.mode == "quick" {
                            self.cfFeedback = L10n.text(
                                "desktop.cf.applied_starting_quick",
                                fallback: "Cloudflare Quick Tunnel is starting — detecting trycloudflare.com URL…"
                            )
                            self.cfFeedbackClearsOnRunning = true
                        } else {
                            self.cfFeedback = L10n.text(
                                "desktop.cf.applied_starting_named",
                                fallback: "Cloudflare Named Tunnel is starting…"
                            )
                            self.cfFeedbackClearsOnRunning = true
                        }
                        self.cfFeedbackIsError = false
                        self.reconcileChannelStatusPolling()
                        if status.enabled && (status.state == "starting" || status.state == "restarting") {
                            DispatchQueue.main.asyncAfter(deadline: .now() + 2.0) { [weak self] in
                                self?.refreshCloudflareTunnel(silent: true)
                            }
                            DispatchQueue.main.asyncAfter(deadline: .now() + 4.5) { [weak self] in
                                self?.refreshCloudflareTunnel(silent: true)
                            }
                        }
                    } else {
                        self.cfFeedback = outcome.error ?? L10n.text("desktop.cf.apply_failed", fallback: "Failed to update Cloudflare Tunnel.")
                        self.cfFeedbackIsError = true
                        self.refreshCloudflareTunnel(silent: true)
                    }
                }
            } catch {
                DispatchQueue.main.async {
                    guard let self else { return }
                    self.cfTunnelApplying = false
                    self.cfFeedback = error.localizedDescription
                    self.cfFeedbackIsError = true
                }
            }
        }
    }

    func stopCloudflareTunnel() {
        cfEnabledInput = false
        cfFormDirty = true
        applyCloudflareTunnelConfiguration(overrideEnabled: false)
    }

    static func normalizeCloudflareProxyURLInput(_ raw: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return "" }
        let withScheme = trimmed.contains("://") ? trimmed : "http://" + trimmed
        return withScheme.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
    }

    static func isValidCloudflareProxyURL(_ normalized: String) -> Bool {
        if normalized.isEmpty { return true }
        if normalized.count > 512 || normalized.rangeOfCharacter(from: .whitespacesAndNewlines) != nil {
            return false
        }
        guard let comps = URLComponents(string: normalized),
              let scheme = comps.scheme?.lowercased(),
              ["http", "socks5", "socks5h"].contains(scheme),
              let host = comps.host, !host.isEmpty,
              let port = comps.port, (1...65535).contains(port)
        else {
            return false
        }
        if !comps.path.isEmpty && comps.path != "/" {
            return false
        }
        if comps.query != nil || comps.fragment != nil {
            return false
        }
        return true
    }

    static func detectSystemProxyURL() -> String? {
        guard let settings = CFNetworkCopySystemProxySettings()?.takeRetainedValue() as? [String: Any] else {
            return nil
        }
        if (settings[kCFNetworkProxiesHTTPEnable as String] as? NSNumber)?.intValue == 1,
           let host = settings[kCFNetworkProxiesHTTPProxy as String] as? String,
           !host.isEmpty,
           let port = (settings[kCFNetworkProxiesHTTPPort as String] as? NSNumber)?.intValue,
           (1...65535).contains(port) {
            return "http://\(host):\(port)"
        }
        if (settings[kCFNetworkProxiesHTTPSEnable as String] as? NSNumber)?.intValue == 1,
           let host = settings[kCFNetworkProxiesHTTPSProxy as String] as? String,
           !host.isEmpty,
           let port = (settings[kCFNetworkProxiesHTTPSPort as String] as? NSNumber)?.intValue,
           (1...65535).contains(port) {
            return "http://\(host):\(port)"
        }
        if (settings[kCFNetworkProxiesSOCKSEnable as String] as? NSNumber)?.intValue == 1,
           let host = settings[kCFNetworkProxiesSOCKSProxy as String] as? String,
           !host.isEmpty,
           let port = (settings[kCFNetworkProxiesSOCKSPort as String] as? NSNumber)?.intValue,
           (1...65535).contains(port) {
            return "socks5://\(host):\(port)"
        }
        return nil
    }

    func detectCloudflareProxyFromSystem() {
        if let detected = Self.detectSystemProxyURL() {
            cfProxyURLInput = detected
            cfFormDirty = true
            cfFeedback = L10n.format(
                "desktop.cf.proxy_detected",
                fallback: "Detected macOS system proxy %@. Click Apply to route Cloudflare Tunnel through it without TUN.",
                detected
            )
            cfFeedbackIsError = false
            cfFeedbackClearsOnRunning = false
        } else {
            cfFeedback = L10n.text(
                "desktop.cf.proxy_not_detected",
                fallback: "No active macOS system proxy found. Enter your local HTTP or SOCKS5 proxy address manually (e.g. http://127.0.0.1:7897)."
            )
            cfFeedbackIsError = false
            cfFeedbackClearsOnRunning = false
        }
    }

    /// Public HTTPS target available for latency probing (live tunnel URL first,
    /// falling back to the typed Named Tunnel Public Hostname or Embedded Public URL).
    var probeableCloudflarePublicURL: String? {
        if let active = activeCloudflarePublicURL, !active.isEmpty {
            return active
        }
        let typed = Self.normalizePublicURLInput(cfPublicURLInput)
        if typed.hasPrefix("https://") {
            return typed
        }
        if let pub = embeddedHubStatus?.public_url?.trimmingCharacters(in: .whitespacesAndNewlines),
           pub.hasPrefix("https://") {
            return pub.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        }
        return nil
    }

    func probeCloudflareLatency() {
        guard !cfLatencyProbing else { return }
        let targetURL = probeableCloudflarePublicURL
        let normalizedProxy = Self.normalizeCloudflareProxyURLInput(cfProxyURLInput)
        if !normalizedProxy.isEmpty && !Self.isValidCloudflareProxyURL(normalizedProxy) {
            cfLatencyError = L10n.text(
                "desktop.cf.error.proxy_url_invalid",
                fallback: "Proxy URL must be http://host:port or socks5://host:port (e.g. http://127.0.0.1:7897)."
            )
            cfLatencyResult = nil
            return
        }
        let effectiveProxy: String? = {
            if !normalizedProxy.isEmpty {
                return normalizedProxy
            }
            if let activeProxy = cfTunnelStatus?.proxy_url, !activeProxy.isEmpty {
                return activeProxy
            }
            return nil
        }()

        cfLatencyProbing = true
        cfLatencyError = nil
        let params = CloudflareLatencyProbeParams(
            publicURL: targetURL,
            proxyURL: effectiveProxy,
            samples: 3
        )
        let action = probeCloudflareLatencyAction
        worker.async { [weak self] in
            let outcome = action(params)
            DispatchQueue.main.async {
                guard let self else { return }
                self.cfLatencyProbing = false
                if let res = outcome.result {
                    self.cfLatencyResult = res
                    self.cfLatencyError = nil
                } else {
                    self.cfLatencyResult = nil
                    self.cfLatencyError = outcome.error ?? L10n.text(
                        "desktop.cf.latency.failed",
                        fallback: "Latency test failed."
                    )
                }
            }
        }
    }

    // MARK: - Remote Channel Health & Reconnect

    var hasAnyRemoteChannelConfigured: Bool {
        overview.tunnelConfigured
            || (tunnelStatus?.configured == true)
            || (cfTunnelStatus?.enabled == true)
            || (hubLinkStatus?.configured == true)
    }

    var isReconnectingAnyChannel: Bool {
        !reconnectingTargets.isEmpty
    }

    func isReconnectingTarget(_ target: String) -> Bool {
        reconnectingTargets.contains("all") || reconnectingTargets.contains(target)
    }

    var degradedRemoteChannelSummary: String? {
        if networkOffline {
            return L10n.text(
                "desktop.reconnect.network_offline",
                fallback: "Mac network is offline. Remote tunnels will reconnect automatically when Wi-Fi or Ethernet returns."
            )
        }
        var issues: [String] = []
        if let cf = cfTunnelStatus, cf.enabled, cf.state != "running", cf.state != "waiting_for_hub" {
            issues.append(L10n.text("desktop.reconnect.channel.cloudflare", fallback: "Cloudflare Tunnel"))
        }
        if let hub = hubLinkStatus, hub.configured, !hub.connected {
            issues.append(L10n.text("desktop.reconnect.channel.hub_link", fallback: "Multi-PC Hub"))
        }
        let tState = tunnelStatus?.state ?? overview.tunnelState
        if (overview.tunnelConfigured || tunnelStatus?.configured == true),
           tState != "running", tState != "disabled", tState != "not_configured" {
            issues.append(L10n.text("desktop.reconnect.channel.tunnel", fallback: "OpenAI Tunnel"))
        }
        guard !issues.isEmpty else { return nil }
        let sep = L10n.text("desktop.reconnect.list_sep", fallback: ", ")
        return L10n.format(
            "desktop.reconnect.degraded_summary",
            fallback: "Remote channel reconnecting automatically: %@. It usually recovers within seconds, or click Reconnect Now to retry immediately.",
            issues.joined(separator: sep)
        )
    }

    func setNetworkOffline(_ offline: Bool) {
        if networkOffline != offline {
            networkOffline = offline
        }
        if !offline {
            refreshOverview(silent: true)
            refreshCloudflareTunnel(silent: true)
            refreshHubLink(silent: true)
            refreshTunnel(silent: true)
        }
        reconcileChannelStatusPolling()
    }

    func reconnectChannels(targets: [String] = ["all"], reason: String = "manual") {
        let normalized = targets.isEmpty ? ["all"] : targets
        guard !normalized.contains(where: { reconnectingTargets.contains($0) }) else { return }
        for target in normalized {
            reconnectingTargets.insert(target)
        }
        let action = reconnectChannelsAction
        worker.async { [weak self] in
            let outcome = action(normalized, reason)
            DispatchQueue.main.async {
                guard let self else { return }
                for target in normalized {
                    self.reconnectingTargets.remove(target)
                }
                self.handleReconnectOutcome(outcome, targets: normalized, reason: reason)
            }
        }
    }

    func applyExternalReconnectResult(_ outcome: DaemonClient.HubReconnectOutcome, reason: String) {
        handleReconnectOutcome(outcome, targets: ["all"], reason: reason)
    }

    private func handleReconnectOutcome(_ outcome: DaemonClient.HubReconnectOutcome, targets: [String], reason: String) {
        let singleTarget = targets.count == 1 && targets[0] != "all" ? targets[0] : nil
        if let res = outcome.result {
            if let tunnel = res.tunnel {
                tunnelStatus = tunnel
                tunnelError = nil
                var nextOverview = overview
                nextOverview.tunnelState = tunnel.state
                nextOverview.tunnelConfigured = tunnel.configured
                overview = nextOverview
            }
            if let cf = res.cloudflare {
                cfTunnelStatus = cf
                cfTunnelError = nil
                syncHookBaseURLToMessages()
            }
            if let hub = res.hub_link {
                hubLinkStatus = hub
                hubLinkError = nil
            }
            let message = formatReconnectFeedback(res, reason: reason)
            let isErr = !res.errors.isEmpty
            switch singleTarget {
            case "cloudflare":
                cfFeedback = message
                cfFeedbackIsError = isErr
                cfFeedbackClearsOnRunning = !isErr
            case "hub_link":
                hubFeedback = message
                hubFeedbackIsError = isErr
                hubFeedbackClearsOnConnected = !isErr
            case "tunnel":
                tunnelFeedback = message
                tunnelFeedbackIsError = isErr
                tunnelFeedbackClearsOnRunning = !isErr
            default:
                if reason == "manual" || !res.reconnected.isEmpty || isErr {
                    serviceActionMessage = message
                    serviceActionIsError = isErr
                    serviceActionClearsOnHealthy = !isErr
                }
            }
            reconcileChannelStatusPolling()
            schedulePostReconnectRefreshes()
        } else {
            let errText = outcome.error ?? L10n.text("desktop.reconnect.failed", fallback: "Reconnect failed.")
            switch singleTarget {
            case "cloudflare":
                cfFeedback = errText
                cfFeedbackIsError = true
                cfFeedbackClearsOnRunning = false
            case "hub_link":
                hubFeedback = errText
                hubFeedbackIsError = true
                hubFeedbackClearsOnConnected = false
            case "tunnel":
                tunnelFeedback = errText
                tunnelFeedbackIsError = true
                tunnelFeedbackClearsOnRunning = false
            default:
                if reason == "manual" {
                    serviceActionMessage = errText
                    serviceActionIsError = true
                    serviceActionClearsOnHealthy = false
                }
            }
        }
    }

    private func clearRecoveredTransientFeedbacks() {
        if cfFeedbackClearsOnRunning && !cfFeedbackIsError {
            if let cf = cfTunnelStatus, !cf.enabled || cf.state == "running" {
                cfFeedback = nil
                cfFeedbackClearsOnRunning = false
            }
        }
        if tunnelFeedbackClearsOnRunning && !tunnelFeedbackIsError {
            if let tunnel = tunnelStatus, !tunnel.configured || tunnel.state == "running" {
                tunnelFeedback = nil
                tunnelFeedbackClearsOnRunning = false
            }
        }
        if hubFeedbackClearsOnConnected && !hubFeedbackIsError {
            if let hub = hubLinkStatus, !hub.configured || hub.connected {
                hubFeedback = nil
                hubFeedbackClearsOnConnected = false
            }
        }
        if serviceActionClearsOnHealthy && !serviceActionIsError && !isReconnectingAnyChannel && degradedRemoteChannelSummary == nil {
            serviceActionMessage = nil
            serviceActionClearsOnHealthy = false
        }
    }

    private func formatReconnectFeedback(_ result: HubReconnectResult, reason: String) -> String {
        if !result.errors.isEmpty {
            let detail = result.errors.map { "\($0.key): \($0.value)" }.sorted().joined(separator: "; ")
            return L10n.format("desktop.reconnect.partial_error", fallback: "Reconnect finished with errors: %@", detail)
        }
        if result.reconnected.isEmpty {
            return L10n.text("desktop.reconnect.none_active", fallback: "No active remote channels needed reconnecting.")
        }
        let names = result.reconnected.map { localizedChannelName($0) }
        let joined = names.joined(separator: L10n.text("desktop.reconnect.list_sep", fallback: ", "))
        if reason == "network_change" {
            return L10n.format("desktop.reconnect.auto_network", fallback: "Network switch detected — reconnecting %@…", joined)
        }
        if reason == "wake" {
            return L10n.format("desktop.reconnect.auto_wake", fallback: "Wake from sleep detected — reconnecting %@…", joined)
        }
        return L10n.format("desktop.reconnect.triggered", fallback: "Reconnecting %@…", joined)
    }

    private func localizedChannelName(_ key: String) -> String {
        switch key {
        case "cloudflare":
            return L10n.text("desktop.reconnect.channel.cloudflare", fallback: "Cloudflare Tunnel")
        case "hub_link":
            return L10n.text("desktop.reconnect.channel.hub_link", fallback: "Multi-PC Hub")
        case "tunnel":
            return L10n.text("desktop.reconnect.channel.tunnel", fallback: "OpenAI Tunnel")
        default:
            return key
        }
    }

    private func schedulePostReconnectRefreshes() {
        for delay in [2.0, 4.5, 8.0] {
            DispatchQueue.main.asyncAfter(deadline: .now() + delay) { [weak self] in
                guard let self else { return }
                self.refreshOverview(silent: true)
                self.refreshCloudflareTunnel(silent: true)
                self.refreshHubLink(silent: true)
                self.refreshTunnel(silent: true)
            }
        }
    }

    func refreshHubLink(silent: Bool = false) {
        guard !hubLinkInFlight else { return }
        hubLinkInFlight = true
        if !silent {
            hubLinkLoading = true
        }
        let loader = loadHubStatus
        worker.async { [weak self] in
            let outcome = loader()
            DispatchQueue.main.async {
                guard let self else { return }
                self.hubLinkInFlight = false
                if self.hubLinkLoading {
                    self.hubLinkLoading = false
                }
                if let status = outcome.status {
                    if self.hubLinkStatus != status {
                        self.hubLinkStatus = status
                    }
                    if self.hubLinkError != nil {
                        self.hubLinkError = nil
                    }
                    self.clearRecoveredTransientFeedbacks()
                    self.reconcileChannelStatusPolling()
                    if !self.hubFormDirty {
                        let nextURL = status.hub_url ?? ""
                        if self.hubURLInput != nextURL {
                            self.hubURLInput = nextURL
                        }
                        let nextHost = status.host_name ?? ""
                        if self.hubHostNameInput != nextHost {
                            self.hubHostNameInput = nextHost
                        }
                        if self.hubAllowComputerInput != status.allow_computer {
                            self.hubAllowComputerInput = status.allow_computer
                        }
                    }
                } else if !silent {
                    self.hubLinkError = outcome.error
                }
            }
        }
    }

    func pairUniversalHub() {
        guard !hubLinkApplying else { return }
        let trimmedURL = hubURLInput.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedURL.isEmpty else {
            hubFeedback = L10n.text("desktop.hub.link.error.url_required", fallback: "Enter the Hub URL (e.g. https://mcp.example.com or http://127.0.0.1:8090).")
            hubFeedbackIsError = true
            return
        }
        let code = hubEnrollmentCodeInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let hostName = hubHostNameInput.trimmingCharacters(in: .whitespacesAndNewlines)
        hubLinkApplying = true
        hubFeedback = nil
        hubFeedbackIsError = false
        let params = HubLinkConfigureParams(
            hubURL: trimmedURL,
            enrollmentCode: code.isEmpty ? nil : code,
            hostID: nil,
            hostName: hostName.isEmpty ? nil : hostName,
            allowComputer: hubAllowComputerInput,
            tlsCAFile: nil
        )
        let action = configureHubAction
        worker.async { [weak self] in
            let outcome = action(params)
            DispatchQueue.main.async {
                guard let self else { return }
                self.hubLinkApplying = false
                if let status = outcome.status {
                    self.hubLinkStatus = status
                    self.hubLinkError = nil
                    self.hubEnrollmentCodeInput = ""
                    self.hubFormDirty = false
                    self.hubFeedback = L10n.format(
                        "desktop.hub.link.paired",
                        fallback: "Connected to Hub %@; reverse link is active.",
                        status.hub_id ?? trimmedURL
                    )
                    self.hubFeedbackIsError = false
                    self.refreshOverview()
                    self.refreshPermissions(silent: true)
                    DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { [weak self] in
                        self?.refreshHubLink(silent: true)
                    }
                } else {
                    self.hubFeedback = outcome.error ?? L10n.text("desktop.hub.link.pair_failed", fallback: "Failed to pair with Universal MCP Hub.")
                    self.hubFeedbackIsError = true
                }
            }
        }
    }

    func disconnectUniversalHub() {
        guard !hubLinkApplying else { return }
        hubLinkApplying = true
        hubFeedback = nil
        hubFeedbackIsError = false
        let action = disconnectHubAction
        worker.async { [weak self] in
            let outcome = action()
            DispatchQueue.main.async {
                guard let self else { return }
                self.hubLinkApplying = false
                if let status = outcome.status {
                    self.hubLinkStatus = status
                    self.hubLinkError = nil
                    self.hubEnrollmentCodeInput = ""
                    self.hubFormDirty = false
                    self.hubFeedback = L10n.text("desktop.hub.link.disconnected", fallback: "Disconnected from Universal MCP Hub and removed stored host credentials.")
                    self.hubFeedbackIsError = false
                    self.refreshOverview()
                    self.refreshPermissions(silent: true)
                } else {
                    self.hubFeedback = outcome.error ?? L10n.text("desktop.hub.link.disconnect_failed", fallback: "Failed to disconnect from Universal MCP Hub.")
                    self.hubFeedbackIsError = true
                }
            }
        }
    }

    // MARK: - Tunnel & Connections

    func refreshTunnel(silent: Bool = false) {
        guard !tunnelInFlight else { return }
        tunnelInFlight = true
        if !silent {
            tunnelLoading = true
        }
        let loader = loadTunnelStatus
        worker.async { [weak self] in
            let outcome = loader()
            DispatchQueue.main.async {
                guard let self else { return }
                self.tunnelInFlight = false
                if self.tunnelLoading {
                    self.tunnelLoading = false
                }
                if let status = outcome.status {
                    if self.tunnelStatus != status {
                        self.tunnelStatus = status
                    }
                    if self.tunnelError != nil {
                        self.tunnelError = nil
                    }
                    self.clearRecoveredTransientFeedbacks()
                    self.reconcileChannelStatusPolling()
                    if !self.tunnelIDDirty {
                        let nextID = status.tunnel_id ?? ""
                        if self.tunnelIDInput != nextID {
                            self.tunnelIDInput = nextID
                        }
                    }
                } else if !silent {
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
                        self.tunnelFeedbackClearsOnRunning = true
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

    private nonisolated static let launchctlCacheLock = NSLock()
    private nonisolated(unsafe) static var cachedLaunchctlTime: Date?
    private nonisolated(unsafe) static var cachedLaunchctlPID: Int?
    private nonisolated(unsafe) static var cachedLaunchctlState: String?

    nonisolated static func invalidateLaunchctlCache() {
        launchctlCacheLock.lock()
        cachedLaunchctlTime = nil
        cachedLaunchctlPID = nil
        cachedLaunchctlState = nil
        launchctlCacheLock.unlock()
    }

    private nonisolated static func cachedInspectLaunchAgent() -> (pid: Int?, state: String?) {
        launchctlCacheLock.lock()
        if let ts = cachedLaunchctlTime, Date().timeIntervalSince(ts) < 10.0 {
            let pid = cachedLaunchctlPID
            let state = cachedLaunchctlState
            launchctlCacheLock.unlock()
            return (pid, state)
        }
        launchctlCacheLock.unlock()

        let job = try? DaemonLaunchctl.inspect(label: HostIPCPaths.daemonLaunchAgentLabel)
        let pid = job?.pid.map { Int($0) }
        let state = job?.state
        launchctlCacheLock.lock()
        cachedLaunchctlTime = Date()
        cachedLaunchctlPID = pid
        cachedLaunchctlState = state
        launchctlCacheLock.unlock()
        return (pid, state)
    }

    nonisolated static func defaultLoadOverview() -> DaemonOverviewSnapshot {
        var snapshot = DaemonOverviewSnapshot()
        snapshot.updatedAt = Date()
        snapshot.daemonBinaryInstalled = FileManager.default.isExecutableFile(atPath: DaemonInstaller.shared.daemonURL.path)
        let launchInfo = cachedInspectLaunchAgent()
        snapshot.launchAgentPID = launchInfo.pid
        snapshot.launchAgentState = launchInfo.state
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
        invalidateLaunchctlCache()
        let snapshot = try DaemonLaunchctl.inspect(label: HostIPCPaths.daemonLaunchAgentLabel)
        let pidText = snapshot.pid.map { "PID \($0)" } ?? "starting"
        if let team = installed.teamIdentifier, !team.isEmpty {
            return L10n.format(
                "desktop.service.installed_summary",
                fallback: "Background service active (%@) · Team %@",
                pidText,
                team
            )
        }
        return L10n.format(
            "desktop.service.installed_unsigned_summary",
            fallback: "Background service active (%@) · Unsigned mode",
            pidText
        )
    }

    nonisolated static func defaultUninstallDaemon() throws -> String {
        try DaemonInstaller.shared.uninstall()
        invalidateLaunchctlCache()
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

    /// Extracts a clean Cloudflare Tunnel Token from either a raw token string
    /// or a full install/run command copied from Cloudflare Zero Trust (e.g.
    /// `brew install cloudflared && sudo cloudflared service install eyJ...`
    /// or `cloudflared tunnel run --token eyJ...`).
    nonisolated static func extractCloudflareTunnelToken(_ raw: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return "" }

        let stripQuotes: (String) -> String = { token in
            token.trimmingCharacters(in: CharacterSet(charactersIn: "\"'`;"))
        }

        if trimmed.rangeOfCharacter(from: .whitespacesAndNewlines) == nil {
            return stripQuotes(trimmed)
        }

        let parts = trimmed.components(separatedBy: .whitespacesAndNewlines).filter { !$0.isEmpty }

        for i in parts.indices {
            let p = parts[i]
            if p.hasPrefix("--token=") {
                let val = stripQuotes(String(p.dropFirst("--token=".count)))
                if !val.isEmpty { return val }
            } else if p.hasPrefix("-token=") {
                let val = stripQuotes(String(p.dropFirst("-token=".count)))
                if !val.isEmpty { return val }
            } else if (p == "--token" || p == "-token"), i + 1 < parts.count {
                let val = stripQuotes(parts[i + 1])
                if !val.isEmpty { return val }
            }
        }

        if parts.count >= 3 {
            for i in 0..<(parts.count - 2) {
                if parts[i] == "service" && parts[i + 1] == "install" {
                    let val = stripQuotes(parts[i + 2])
                    if !val.isEmpty { return val }
                }
            }
        }

        for p in parts {
            let clean = stripQuotes(p)
            if clean.hasPrefix("eyJ") && clean.count >= 40 {
                return clean
            }
        }

        return stripQuotes(trimmed)
    }

    /// Writes the Cloudflare Named Tunnel token strictly to a 0600 file in a 0700 private directory.
    /// The token plaintext never crosses Host IPC; only the file path is sent to codebridged.
    nonisolated static func writeCloudflareTokenFile(
        _ token: String,
        targetPath: String = HostIPCPaths.cloudflareTokenPath
    ) throws -> String {
        let trimmed = extractCloudflareTunnelToken(token)
        guard !trimmed.isEmpty else {
            throw NSError(
                domain: "CodeBridgeCloudflare",
                code: 1,
                userInfo: [NSLocalizedDescriptionKey: L10n.text("desktop.cf.error.token_required", fallback: "Paste a Cloudflare Tunnel Token from Cloudflare Zero Trust.")]
            )
        }
        let fm = FileManager.default
        let target = URL(fileURLWithPath: targetPath)
        let directory = target.deletingLastPathComponent()
        try fm.createDirectory(at: directory, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        try fm.setAttributes([.posixPermissions: 0o700], ofItemAtPath: directory.path)
        let staged = directory.appendingPathComponent(".cf-tunnel-token.\(UUID().uuidString)")
        guard fm.createFile(atPath: staged.path, contents: Data((trimmed + "\n").utf8), attributes: [.posixPermissions: 0o600]) else {
            throw NSError(
                domain: "CodeBridgeCloudflare",
                code: 2,
                userInfo: [NSLocalizedDescriptionKey: L10n.text("desktop.cf.error.token_write", fallback: "Failed to stage Cloudflare tunnel token file.")]
            )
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

    private static func promptForText(
        title: String,
        informativeText: String? = nil,
        placeholder: String? = nil,
        initialValue: String
    ) -> String? {
        let alert = NSAlert()
        alert.messageText = title
        if let informativeText, !informativeText.isEmpty {
            alert.informativeText = informativeText
        }
        let field = NSTextField(string: initialValue)
        if let placeholder, !placeholder.isEmpty {
            field.placeholderString = placeholder
        }
        field.frame = NSRect(x: 0, y: 0, width: 340, height: 24)
        alert.accessoryView = field
        alert.addButton(withTitle: L10n.text("common.save", fallback: "Save"))
        alert.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel"))
        alert.window.initialFirstResponder = field
        return alert.runModal() == .alertFirstButtonReturn
            ? field.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
            : nil
    }

    // MARK: - Direct GitHub Release Update Actions

    private var activeReleaseUpdater: ReleaseUpdater {
        releaseUpdaterOverride ?? ReleaseUpdater()
    }

    var availableUpdateResult: ReleaseCheckResult? {
        guard let res = updatePhase.latestResult, res.updateAvailable else { return nil }
        return res
    }

    var shouldShowUpdateBanner: Bool {
        switch updatePhase {
        case .available(let res):
            return res.updateAvailable && updateBannerDismissedTag != res.latestTag
        case .downloading, .verifying, .resigning, .installing, .restarting, .downloadedToFinder:
            return true
        default:
            return false
        }
    }

    func dismissUpdateBanner() {
        if let tag = updatePhase.latestResult?.latestTag {
            updateBannerDismissedTag = tag
        } else {
            updateBannerDismissedTag = "_"
        }
    }

    func checkForUpdates() {
        if updatePhase.isBusy { return }

        updateTask?.cancel()
        updateBannerDismissedTag = ""
        updatePhase = .checking
        let updater = activeReleaseUpdater

        updateTask = Task { [weak self] in
            do {
                let res = try await updater.checkLatestRelease()
                guard !Task.isCancelled else { return }
                await MainActor.run {
                    guard let self else { return }
                    if res.updateAvailable {
                        self.updatePhase = .available(res)
                    } else {
                        self.updatePhase = .upToDate(res)
                    }
                }
            } catch {
                guard !Task.isCancelled else { return }
                await MainActor.run {
                    guard let self else { return }
                    self.updatePhase = .failed(message: error.localizedDescription, lastResult: self.updatePhase.latestResult)
                }
            }
        }
    }

    func cancelUpdateOperation() {
        updateTask?.cancel()
        updateTask = nil
        if let res = updatePhase.latestResult {
            updatePhase = res.updateAvailable ? .available(res) : .upToDate(res)
        } else {
            updatePhase = .idle
        }
    }

    func startUpdateInstallOrDownload() {
        guard !updatePhase.isBusy,
              let res = updatePhase.latestResult,
              res.updateAvailable,
              let asset = res.asset else {
            checkForUpdates()
            return
        }

        if res.installMode.supportsDirectUpdate {
            let alert = NSAlert()
            alert.alertStyle = .informational
            alert.messageText = L10n.format(
                "desktop.update.confirm_title_fmt",
                fallback: "Update CodeBridge to %@?",
                res.latestTag
            )
            if res.installMode == .directResignAndSwap, let teamID = res.resignIdentity?.teamID {
                alert.informativeText = L10n.format(
                    "desktop.update.confirm_resign_body_fmt",
                    fallback: "CodeBridge will download %@ directly from GitHub Releases, verify its SHA-256 checksum, re-sign it locally with your Apple certificate (Team %@) to preserve TCC permissions and signed IPC, replace the app bundle, and relaunch automatically.",
                    asset.name,
                    teamID
                )
            } else {
                alert.informativeText = L10n.format(
                    "desktop.update.confirm_body_fmt",
                    fallback: "CodeBridge will download %@ directly from GitHub Releases, verify its SHA-256 checksum, replace the app bundle, and relaunch automatically.",
                    asset.name
                )
            }
            alert.addButton(withTitle: L10n.text("desktop.update.update_now", fallback: "Update Now"))
            alert.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel"))
            guard alert.runModal() == .alertFirstButtonReturn else { return }
        }

        updateTask?.cancel()
        updateBannerDismissedTag = ""
        updatePhase = .downloading(result: res, bytesDownloaded: 0, totalBytes: 0)
        let updater = activeReleaseUpdater

        updateTask = Task { [weak self] in
            do {
                let targetDir: URL
                if res.installMode.supportsDirectUpdate {
                    targetDir = URL(fileURLWithPath: HostIPCPaths.applicationSupportDirectory, isDirectory: true)
                        .appendingPathComponent("updates/\(res.latestTag)", isDirectory: true)
                } else {
                    targetDir = updater.downloadsDirectory
                }

                let downloadedURL = try await updater.downloadAndVerify(
                    asset: asset,
                    destinationDirectory: targetDir,
                    onProgress: { [weak self] downloaded, total in
                        Task { @MainActor in
                            guard let self else { return }
                            if case .downloading(let cur, _, _) = self.updatePhase {
                                self.updatePhase = .downloading(result: cur, bytesDownloaded: downloaded, totalBytes: total)
                            }
                        }
                    }
                )
                try Task.checkCancellation()

                await MainActor.run {
                    self?.updatePhase = .verifying(res)
                }

                if res.installMode.supportsDirectUpdate {
                    await MainActor.run {
                        self?.updatePhase = res.installMode == .directResignAndSwap ? .resigning(res) : .installing(res)
                    }
                    try updater.stageAndScheduleAppSwap(
                        verifiedArchiveURL: downloadedURL,
                        expectSignedBundle: asset.isSignedBundle,
                        resignIdentity: res.resignIdentity,
                        onResigning: { [weak self] in
                            Task { @MainActor in
                                self?.updatePhase = .resigning(res)
                            }
                        }
                    )
                    await MainActor.run {
                        self?.updatePhase = .restarting(res)
                    }
                    try? await Task.sleep(nanoseconds: 450_000_000)
                    await MainActor.run {
                        NSApp?.terminate(nil)
                    }
                } else {
                    await MainActor.run {
                        guard let self else { return }
                        self.updatePhase = .downloadedToFinder(result: res, fileURL: downloadedURL)
                        NSWorkspace.shared.activateFileViewerSelecting([downloadedURL])
                    }
                }
            } catch is CancellationError {
                await MainActor.run {
                    self?.updatePhase = .available(res)
                }
            } catch {
                await MainActor.run {
                    self?.updatePhase = .failed(message: error.localizedDescription, lastResult: res)
                }
            }
        }
    }

    func openLatestReleasePage() {
        let url = updatePhase.latestResult?.releaseURL
            ?? URL(string: "\(ReleaseUpdater.defaultRepoURLString)/releases/latest")
        if let url {
            NSWorkspace.shared.open(url)
        }
    }

    func revealDownloadedUpdate(_ fileURL: URL) {
        NSWorkspace.shared.activateFileViewerSelecting([fileURL])
    }
}
