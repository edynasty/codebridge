import AppKit
import CodeBridgeIPC
import SwiftUI

struct ApprovalActionChoice {
	let title: String
	let decision: ApprovalDecision
	let scope: ApprovalScope
}

/// Shared menu surface; restricted modes never expose Computer or host management.
final class MenuBarController: NSObject, NSMenuDelegate {
    let statusItem: NSStatusItem
    private var installer: DaemonInstaller { DaemonInstaller.shared }
    private let mode: AppLaunchMode
    private let worker = DispatchQueue(label: "com.codebridge.app.worker", qos: .userInitiated)
    private weak var engine: ComputerEngine?
    private weak var desktopWindow: DesktopMainWindowController?
    private var recordsWindow: RecordsWindowController?
    private var projectManager: ProjectManagementWindowController?
    private var desktopAccess: DesktopAccessWindowController?
    private var tunnelWindow: TunnelWindowController?
    private var completionMonitor: CompletionMonitor?
    private var completionInbox: CompletionInboxController?
    private var completionItem: NSMenuItem?
    private var dotMessageMonitor: DotMessageMonitor?
    private var dotMessagesItem: NSMenuItem?
    private var unreadDotMessages: Int = 0
	private var approvalMonitor: ApprovalMonitor?
	private var approvalsItem: NSMenuItem?
	private var connectionItem: NSMenuItem?
    private var reconnectChannelsItem: NSMenuItem?
	private var connected: Bool?
    private var remoteChannelDegraded = false
    private var networkOffline = false
    private var reconnectingChannels = false
    private var degradedFollowupWork: DispatchWorkItem?
    private let checkConnection: (() throws -> Void)?
    private let checkRemoteDegraded: (() -> Bool)?
    private let reconnectChannelsAction: () -> DaemonClient.HubReconnectOutcome
    private let fetchToolStats: () throws -> RuntimeToolCallStats
	private var connectionLoading = false
    private let tokenStatsModel = MenuBarTokenStatsModel()
    private var tokenStatsHostingView: NSHostingView<MenuBarTokenStatsView>?
    private var tokenStatsItem: NSMenuItem?
    private var tokenStatsRefreshInFlight = false
    private var lastTokenStatsRefreshAt: Date?

	func attachApprovalMonitor(_ monitor: ApprovalMonitor) {
		approvalMonitor = monitor
		monitor.onChange = { [weak self, weak monitor] in
			guard let self, let monitor else { return }
			if !monitor.stale, let status = monitor.status {
				self.approvalView.receive(.success(status), at: monitor.observedAt ?? Date())
			} else if let error = monitor.error {
				self.approvalView.receive(.failure(ApprovalManagementError.invalid(error)))
			} else {
				self.approvalView.invalidate()
			}
			self.rebuildApprovalsMenu()
			self.refreshStatusItem()
		}
		monitor.onReview = { [weak self] approvalID in self?.review(id: approvalID, grant: false) }
		monitor.onOpenCompletion = { [weak self] _ in self?.showCompletionInbox() }
		monitor.onOpenMessage = { [weak self] _ in self?.showDotMessages() }
	}

    func attachCompletionMonitor(_ monitor: CompletionMonitor) {
        guard mode.hasRuntimeViews else { return }
        completionMonitor = monitor
        monitor.onChange = { [weak self, weak monitor] in
            guard let self, let monitor else { return }
            self.completionInbox?.render()
			self.completionItem?.title = L10n.format("menu.completions.count", fallback: "Completed Tasks: %d", monitor.inbox?.events.count ?? 0)
            self.refreshStatusItem()
        }
    }

    func attachDesktopWindow(_ controller: DesktopMainWindowController) {
        desktopWindow = controller
    }

    func triggerApprovalNotificationsSetup() {
        enableApprovalNotifications()
    }

    func attachDotMessageMonitor(_ monitor: DotMessageMonitor) {
        guard mode.hasRuntimeViews else { return }
        dotMessageMonitor = monitor
        monitor.onMessageReceived = { [weak self] payload in
            guard let self else { return }
            let viewingDesktopMessages: Bool = MainActor.assumeIsolated {
                self.desktopWindow?.window?.isVisible == true
                    && self.desktopWindow?.viewModel.selectedSection == .messages
            }
            let viewingDot = viewingDesktopMessages
                || (self.recordsWindow?.window?.isVisible == true
                    && self.recordsWindow?.viewModel.sidebarSelection == .dotMessages)
            if !viewingDot {
                self.unreadDotMessages += 1
                self.updateDotMessagesMenuTitle()
                self.refreshStatusItem()
            }
            MainActor.assumeIsolated {
                self.desktopWindow?.viewModel.recordsViewModel.dotViewModel.handleIncomingNotification(payload)
            }
            self.recordsWindow?.viewModel.dotViewModel.handleIncomingNotification(payload)
        }
    }

    private func updateDotMessagesMenuTitle() {
        if unreadDotMessages > 0 {
            dotMessagesItem?.title = L10n.format(
                "menu.dot_messages.unread",
                fallback: "Messages (%d new)…",
                unreadDotMessages
            )
        } else {
            dotMessagesItem?.title = L10n.text("menu.dot_messages", fallback: "Messages…")
        }
    }

    @objc func openMainDesktopWindow() {
        guard mode.hasRuntimeViews else { return }
        if let desktopWindow {
            MainActor.assumeIsolated { desktopWindow.present(section: nil) }
            return
        }
        openRuntimeInspector(expandTelemetry: false)
    }

    @objc func showDotMessages() {
        guard mode.hasRuntimeViews else { return }
        unreadDotMessages = 0
        updateDotMessagesMenuTitle()
        refreshStatusItem()
        if let desktopWindow {
            MainActor.assumeIsolated { desktopWindow.present(section: .messages) }
            return
        }
        if recordsWindow == nil { recordsWindow = RecordsWindowController() }
        recordsWindow?.present(selectDotMessages: true)
    }

    @objc func showCompletionInbox() {
        guard mode.hasRuntimeViews, let monitor = completionMonitor else { return }
        if completionInbox == nil { completionInbox = CompletionInboxController(monitor: monitor) }
        completionInbox?.present()
    }

    var approvalView = ApprovalViewState()
    private var approvalsMenu: NSMenu?
    private var credentials: [CredentialMetadata] = []
    private var approvalsRefreshInFlight = false
    private weak var credentialsMenu: NSMenu?
    private var credentialsRefreshInFlight = false
    private var credentialsError: String?

    /// The engine is optional so diagnostics builds without a Computer engine
    /// still get the menu (emergency stop simply reports no session).
    convenience init(engine: ComputerEngine? = nil) {
        self.init(mode: .normal)
        self.engine = engine
    }

    convenience init(mode: AppLaunchMode, engine: ComputerEngine) {
        self.init(mode: mode)
        self.engine = engine
    }

    init(
        mode: AppLaunchMode,
        checkConnection: (() throws -> Void)? = nil,
        checkRemoteDegraded: (() -> Bool)? = nil,
        reconnectChannelsAction: @escaping () -> DaemonClient.HubReconnectOutcome = {
            DaemonClient.hubReconnect(targets: ["all"], reason: "manual")
        },
        fetchToolStats: @escaping () throws -> RuntimeToolCallStats = {
            try RuntimeReadClient(socketPath: HostIPCPaths.socketPath).toolCalls(limit: 1).stats
        }
    ) {
        self.mode = mode
        self.checkConnection = checkConnection
        self.checkRemoteDegraded = checkRemoteDegraded
        self.reconnectChannelsAction = reconnectChannelsAction
        self.fetchToolStats = fetchToolStats
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        super.init()
        statusItem.button?.title = mode.statusTitle
        statusItem.button?.setAccessibilityIdentifier("codebridge.status")
        statusItem.menu = buildMenu()
    }

    /// Human-originated emergency stop: agent input is dropped immediately,
    /// held input released and every session goes to human hold. Resume is a
    /// separate explicit human action (never automatic).
    @objc private func emergencyStop() {
        engine?.emergencyStop()
        alert(
            title: L10n.text("computer.stopped.title", fallback: "CodeBridge Computer stopped"),
            message: L10n.text("computer.stopped.detail", fallback: "Agent input was dropped and held buttons and keys were released. Every session is on human hold; resuming agent control requires an explicit human action.")
        )
    }



    /// 隧道更换界面：读取 daemon 的实时监管状态，并通过 tunnel.configure 切换控制面隧道。
    /// 只有 tunnel-client 子进程被替换，daemon 与运行中的任务不受影响。
    /// `--snapshot-tunnel-window` 的界面验收入口：渲染窗口视图树。
    @discardableResult
    func renderTunnelSnapshot(to path: String) -> Bool {
        tunnelWindow?.renderSnapshot(to: path) ?? false
    }

    func showStandaloneTunnelWindowForSnapshot() {
        if tunnelWindow == nil { tunnelWindow = TunnelWindowController() }
        tunnelWindow?.present()
    }

    @objc func showTunnelSettings() {
        if let desktopWindow {
            MainActor.assumeIsolated { desktopWindow.present(section: .connections) }
            return
        }
        if tunnelWindow == nil { tunnelWindow = TunnelWindowController() }
        tunnelWindow?.present()
    }

    @objc func checkForAppUpdates() {
        if let desktopWindow {
            MainActor.assumeIsolated {
                desktopWindow.presentSettings(tab: .about, autoCheckUpdates: true)
            }
            return
        }
        if let url = URL(string: "\(ReleaseUpdater.defaultRepoURLString)/releases/latest") {
            NSWorkspace.shared.open(url)
        }
    }

    @objc func showDesktopAccess() {
        guard mode.hasComputerHost, let engine else { return }
        if let desktopWindow {
            MainActor.assumeIsolated { desktopWindow.present(section: .permissions) }
            return
        }
        if desktopAccess == nil { desktopAccess = DesktopAccessWindowController(engine: engine) }
        desktopAccess?.present()
    }
    /// Execution-model Client visibility (§5.8): pulls the daemon's read-only
    /// runtime.health — daemon health, what runs on which channel, desktop
    /// ownership, host reporting and the TCC guard. Observer only.
    @objc private func showRuntimeStatus() {
        runAsync(title: L10n.text("diagnostics.connection.title", fallback: "Connection Details")) {
            DaemonClient.runtimeStatus(socketPath: HostIPCPaths.socketPath)
        }
    }

    @objc func showRuntimeInspector() {
        openRuntimeInspector(expandTelemetry: false)
    }

    func openRuntimeInspector(expandTelemetry: Bool) {
        guard mode.hasRuntimeViews else { return }
        if let desktopWindow {
            MainActor.assumeIsolated {
                desktopWindow.present(section: .activity, expandTelemetry: expandTelemetry)
            }
            return
        }
        if recordsWindow == nil { recordsWindow = RecordsWindowController() }
        recordsWindow?.present(expandTelemetry: expandTelemetry)
    }

    @objc func showProjectManager() {
        guard mode.hasRuntimeViews else { return }
        if let desktopWindow {
            MainActor.assumeIsolated { desktopWindow.present(section: .projects) }
            return
        }
        if projectManager == nil { projectManager = ProjectManagementWindowController() }
        projectManager?.present()
    }

    private func alert(title: String, message: String) {
        let alert = NSAlert()
        alert.messageText = title
        alert.informativeText = message
        alert.runModal()
    }

    func shutdown() {
        degradedFollowupWork?.cancel()
        degradedFollowupWork = nil
        desktopAccess?.close()
        projectManager?.close()
        completionInbox?.close()
        recordsWindow?.close()
        NSStatusBar.system.removeStatusItem(statusItem)
    }

    func install() {
        NSApp.setActivationPolicy(DesktopPreferences.desiredActivationPolicy(mode: mode))
        Self.installEditingMenuIfNeeded()
        refreshStatusItem()
        refreshApprovals()
		refreshConnection()
        refreshTokenStats()
    }

    /// 安装完整的 macOS 顶栏应用菜单（CodeBridge / File / Edit / View / Window），
    /// 同时确保即使切换到菜单栏模式（`.accessory`），所有输入框仍原生支持 ⌘V / ⌘C / ⌘X / ⌘A / ⌘Z。
    static func installEditingMenuIfNeeded() {
        let app = NSApplication.shared
        if let existing = app.mainMenu, menuContainsAction(existing, action: #selector(NSText.paste(_:))) {
            return
        }
        let mainMenu = NSMenu()

        // 1. Application Menu (CodeBridge)
        let appItem = NSMenuItem()
        let appMenu = NSMenu(title: "CodeBridge")
        appMenu.addItem(withTitle: L10n.text("menu.app.about", fallback: "About CodeBridge"),
                        action: #selector(NSApplication.orderFrontStandardAboutPanel(_:)), keyEquivalent: "")
        appMenu.addItem(withTitle: L10n.text("menu.app.check_updates", fallback: "Check for Updates…"),
                        action: #selector(AppDelegate.checkForUpdates(_:)), keyEquivalent: "")
        appMenu.addItem(NSMenuItem.separator())
        appMenu.addItem(withTitle: L10n.text("menu.app.settings", fallback: "Settings…"),
                        action: #selector(AppDelegate.showDesktopSettings(_:)), keyEquivalent: ",")
        appMenu.addItem(NSMenuItem.separator())
        appMenu.addItem(withTitle: L10n.text("menu.app.hide", fallback: "Hide CodeBridge"),
                        action: #selector(NSApplication.hide(_:)), keyEquivalent: "h")
        let hideOthers = appMenu.addItem(withTitle: L10n.text("menu.app.hide_others", fallback: "Hide Others"),
                                         action: #selector(NSApplication.hideOtherApplications(_:)), keyEquivalent: "h")
        hideOthers.keyEquivalentModifierMask = [.command, .option]
        appMenu.addItem(withTitle: L10n.text("menu.app.show_all", fallback: "Show All"),
                        action: #selector(NSApplication.unhideAllApplications(_:)), keyEquivalent: "")
        appMenu.addItem(NSMenuItem.separator())
        appMenu.addItem(withTitle: L10n.text("menu.quit", fallback: "Quit CodeBridge"),
                        action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        appItem.submenu = appMenu
        mainMenu.addItem(appItem)

        // 2. File Menu
        let fileItem = NSMenuItem()
        let fileMenu = NSMenu(title: L10n.text("menu.file", fallback: "File"))
        fileMenu.addItem(withTitle: L10n.text("menu.open_main", fallback: "Open CodeBridge…"),
                         action: #selector(AppDelegate.showMainDesktopWindow(_:)), keyEquivalent: "0")
        fileMenu.addItem(NSMenuItem.separator())
        fileMenu.addItem(withTitle: L10n.text("menu.window.close", fallback: "Close Window"),
                         action: #selector(NSWindow.performClose(_:)), keyEquivalent: "w")
        fileItem.submenu = fileMenu
        mainMenu.addItem(fileItem)

        // 3. Edit Menu
        let editItem = NSMenuItem()
        let edit = NSMenu(title: L10n.text("menu.edit", fallback: "Edit"))
        edit.addItem(withTitle: L10n.text("menu.edit.undo", fallback: "Undo"),
                     action: Selector(("undo:")), keyEquivalent: "z")
        let redo = edit.addItem(withTitle: L10n.text("menu.edit.redo", fallback: "Redo"),
                                action: Selector(("redo:")), keyEquivalent: "z")
        redo.keyEquivalentModifierMask = [.command, .shift]
        edit.addItem(NSMenuItem.separator())
        edit.addItem(withTitle: L10n.text("menu.edit.cut", fallback: "Cut"),
                     action: #selector(NSText.cut(_:)), keyEquivalent: "x")
        edit.addItem(withTitle: L10n.text("menu.edit.copy", fallback: "Copy"),
                     action: #selector(NSText.copy(_:)), keyEquivalent: "c")
        edit.addItem(withTitle: L10n.text("menu.edit.paste", fallback: "Paste"),
                     action: #selector(NSText.paste(_:)), keyEquivalent: "v")
        let pastePlain = edit.addItem(withTitle: L10n.text("menu.edit.paste_plain", fallback: "Paste and Match Style"),
                                      action: #selector(NSTextView.pasteAsPlainText(_:)), keyEquivalent: "v")
        pastePlain.keyEquivalentModifierMask = [.command, .option, .shift]
        edit.addItem(withTitle: L10n.text("menu.edit.select_all", fallback: "Select All"),
                     action: #selector(NSText.selectAll(_:)), keyEquivalent: "a")
        editItem.submenu = edit
        mainMenu.addItem(editItem)

        // 4. View Menu (Quick Jump, Find, Refresh, Toggle Sidebar, Cmd+1 .. Cmd+6)
        let viewItem = NSMenuItem()
        let viewMenu = NSMenu(title: L10n.text("menu.view", fallback: "View"))
        viewMenu.addItem(withTitle: L10n.text("menu.view.quick_jump", fallback: "Quick Jump…"),
                         action: #selector(AppDelegate.openQuickCommandPalette(_:)), keyEquivalent: "k")
        viewMenu.addItem(withTitle: L10n.text("menu.view.find", fallback: "Find…"),
                         action: #selector(AppDelegate.focusWorkspaceSearch(_:)), keyEquivalent: "f")
        viewMenu.addItem(withTitle: L10n.text("common.refresh", fallback: "Refresh"),
                         action: #selector(AppDelegate.refreshActiveWorkspace(_:)), keyEquivalent: "r")
        viewMenu.addItem(NSMenuItem.separator())
        let toggleSidebar = viewMenu.addItem(
            withTitle: L10n.text("menu.view.toggle_sidebar", fallback: "Toggle Sidebar"),
            action: #selector(AppDelegate.toggleWorkspaceSidebar(_:)),
            keyEquivalent: "s"
        )
        toggleSidebar.keyEquivalentModifierMask = [.command, .control]
        viewMenu.addItem(NSMenuItem.separator())
        for section in DesktopSection.allCases {
            let item = viewMenu.addItem(
                withTitle: section.title,
                action: #selector(AppDelegate.selectDesktopSectionFromMenu(_:)),
                keyEquivalent: section.shortcutKey
            )
            item.representedObject = section.rawValue
        }
        viewItem.submenu = viewMenu
        mainMenu.addItem(viewItem)

        // 5. Window Menu
        let windowItem = NSMenuItem()
        let windowMenu = NSMenu(title: L10n.text("menu.window", fallback: "Window"))
        windowMenu.addItem(withTitle: L10n.text("menu.window.minimize", fallback: "Minimize"),
                           action: #selector(NSWindow.performMiniaturize(_:)), keyEquivalent: "m")
        windowMenu.addItem(withTitle: L10n.text("menu.window.zoom", fallback: "Zoom"),
                           action: #selector(NSWindow.performZoom(_:)), keyEquivalent: "")
        windowMenu.addItem(NSMenuItem.separator())
        windowMenu.addItem(withTitle: L10n.text("menu.open_main", fallback: "Open CodeBridge…"),
                           action: #selector(AppDelegate.showMainDesktopWindow(_:)), keyEquivalent: "")
        windowItem.submenu = windowMenu
        mainMenu.addItem(windowItem)

        // 6. Help Menu (macOS HIG Rule 1.1)
        let helpItem = NSMenuItem()
        let helpMenu = NSMenu(title: L10n.text("menu.help", fallback: "Help"))
        helpMenu.addItem(withTitle: L10n.text("menu.help.open_data_dir", fallback: "Open Data Directory"),
                         action: #selector(AppDelegate.openDataDirectory(_:)), keyEquivalent: "")
        helpMenu.addItem(withTitle: L10n.text("menu.help.open_logs_dir", fallback: "Open Logs Folder"),
                         action: #selector(AppDelegate.openLogsDirectory(_:)), keyEquivalent: "")
        helpItem.submenu = helpMenu
        mainMenu.addItem(helpItem)

        app.mainMenu = mainMenu
        app.windowsMenu = windowMenu
        app.helpMenu = helpMenu
    }

    private static func menuContainsAction(_ menu: NSMenu, action: Selector) -> Bool {
        for item in menu.items {
            if item.action == action { return true }
            if let sub = item.submenu, menuContainsAction(sub, action: action) {
                return true
            }
        }
        return false
    }

    // MARK: - Menu

    private func buildMenu() -> NSMenu {
        let menu = NSMenu(); menu.delegate = self
        let connection = NSMenuItem(title: L10n.text("menu.connection.connecting", fallback: "Connecting…"), action: nil, keyEquivalent: "")
        connection.identifier = NSUserInterfaceItemIdentifier("connection.status"); connection.isEnabled = false
        menu.addItem(connection); connectionItem = connection
        if mode.hasRuntimeViews {
            let openMain = NSMenuItem(title: L10n.text("menu.open_main", fallback: "Open CodeBridge…"), action: #selector(openMainDesktopWindow), keyEquivalent: "")
            openMain.identifier = NSUserInterfaceItemIdentifier("desktop.openMain")
            openMain.target = self
            menu.addItem(openMain)
            let reconnect = NSMenuItem(
                title: L10n.text("menu.channels.reconnect", fallback: "Reconnect Channels"),
                action: #selector(reconnectRemoteChannels),
                keyEquivalent: ""
            )
            reconnect.identifier = NSUserInterfaceItemIdentifier("channels.reconnect")
            reconnect.target = self
            menu.addItem(reconnect)
            reconnectChannelsItem = reconnect
            menu.addItem(NSMenuItem.separator())
        }
        if mode.hasRuntimeViews {
            let statsItem = NSMenuItem()
            statsItem.identifier = NSUserInterfaceItemIdentifier("runtime.tokenStats")
            let card = MenuBarTokenStatsView(model: tokenStatsModel) { [weak self] in
                guard let self else { return }
                self.statusItem.menu?.cancelTracking()
                DispatchQueue.main.async { [weak self] in
                    self?.openRuntimeInspector(expandTelemetry: true)
                }
            }
            let hosting = NSHostingView(rootView: card)
            let fit = hosting.fittingSize
            hosting.frame = NSRect(x: 0, y: 0, width: 296, height: max(fit.height, 260))
            statsItem.view = hosting
            menu.addItem(statsItem)
            menu.addItem(NSMenuItem.separator())
            tokenStatsHostingView = hosting
            tokenStatsItem = statsItem
        }
        // Native Shell grants already provide durable, principal-bound
        // permission for remote Bash. Expose that directly in the main menu.
        if mode.hasRuntimeViews {
            let shell = NSMenuItem(title: L10n.text("menu.shell_permission", fallback: "Shell Access…"), action: #selector(manageNativeShellTrust), keyEquivalent: "")
            shell.identifier = NSUserInterfaceItemIdentifier("nativeShell.trust")
            shell.target = self
            menu.addItem(shell)
        }

        if mode.hasRuntimeViews {
            let projects = NSMenuItem(title: L10n.text("menu.projects", fallback: "My Projects…"), action: #selector(showProjectManager), keyEquivalent: "")
            projects.identifier = NSUserInterfaceItemIdentifier("projects.open"); projects.target = self; menu.addItem(projects)
        }
        if mode.hasComputerHost {
            let desktop = NSMenuItem(title: L10n.text("menu.desktop_access", fallback: "Desktop Access…"), action: #selector(showDesktopAccess), keyEquivalent: "")
            desktop.identifier = NSUserInterfaceItemIdentifier("desktopAccess.open"); desktop.target = self; menu.addItem(desktop)
        }
        let approvalsItem = NSMenuItem(title: L10n.text("menu.approvals.none", fallback: "No Pending Approvals"), action: nil, keyEquivalent: "")
        approvalsItem.identifier = NSUserInterfaceItemIdentifier("approval.menu")
        let approvals = NSMenu(title: approvalsItem.title); approvalsItem.submenu = approvals; menu.addItem(approvalsItem)
        self.approvalsItem = approvalsItem; approvalsMenu = approvals; rebuildApprovalsMenu()
        if mode.hasRuntimeViews {
            let dotMessages = NSMenuItem(title: L10n.text("menu.dot_messages", fallback: "Messages…"), action: #selector(showDotMessages), keyEquivalent: "")
            dotMessages.identifier = NSUserInterfaceItemIdentifier("dotMessages.open"); dotMessages.target = self
            menu.addItem(dotMessages); dotMessagesItem = dotMessages
            let completions = NSMenuItem(title: L10n.format("menu.completions.count", fallback: "Completed Tasks: %d", 0), action: #selector(showCompletionInbox), keyEquivalent: "")
            completions.identifier = NSUserInterfaceItemIdentifier("completion.openInbox"); completions.target = self
            menu.addItem(completions); completionItem = completions
            let history = NSMenuItem(title: L10n.text("menu.history", fallback: "Run History…"), action: #selector(showRuntimeInspector), keyEquivalent: "")
            history.identifier = NSUserInterfaceItemIdentifier("runtime.openInspector"); history.target = self; menu.addItem(history)
        }

        menu.addItem(NSMenuItem.separator())
        let settings = NSMenuItem(title: L10n.text("menu.settings_diagnostics", fallback: "Settings & Diagnostics"), action: nil, keyEquivalent: "")
        let settingsMenu = NSMenu(title: settings.title); settings.submenu = settingsMenu; menu.addItem(settings)
        if mode.hasRuntimeViews {
            let notifications = NSMenuItem(title: L10n.text("menu.notifications", fallback: "Approval Notifications…"), action: #selector(enableApprovalNotifications), keyEquivalent: "")
            notifications.target = self; settingsMenu.addItem(notifications)
            let advanced = NSMenuItem(title: L10n.text("menu.advanced_permissions", fallback: "Advanced Permissions"), action: nil, keyEquivalent: "")
            let advancedMenu = NSMenu(title: advanced.title); advanced.submenu = advancedMenu
            let files = NSMenuItem(title: L10n.text("menu.files_permission", fallback: "Files Access…"), action: #selector(manageNativeFilesTrust), keyEquivalent: "")
            files.identifier = NSUserInterfaceItemIdentifier("nativeFiles.trust")
            files.target = self
            advancedMenu.addItem(files)
            settingsMenu.addItem(advanced)
            let status = NSMenuItem(title: L10n.text("menu.runtime_status", fallback: "Connection Details…"), action: #selector(showRuntimeStatus), keyEquivalent: "")
            status.target = self; settingsMenu.addItem(status)
            let tunnel = NSMenuItem(title: L10n.text("menu.tunnel", fallback: "Tunnel / Connection Target…"), action: #selector(showTunnelSettings), keyEquivalent: "")
            tunnel.identifier = NSUserInterfaceItemIdentifier("tunnel.open"); tunnel.target = self
            settingsMenu.addItem(tunnel)
            // The daemon update path had no surface at all; installing an app
            // build could not update the LaunchAgent-managed service.
            let daemonUpdate = NSMenuItem(title: L10n.text("menu.daemon_update", fallback: "Background Service: Install / Update…"), action: #selector(installExternalDaemon), keyEquivalent: "")
            daemonUpdate.identifier = NSUserInterfaceItemIdentifier("daemon.install"); daemonUpdate.target = self
            settingsMenu.addItem(daemonUpdate)
            let checkAppUpdates = NSMenuItem(title: L10n.text("menu.app.check_updates", fallback: "Check for Updates…"), action: #selector(checkForAppUpdates), keyEquivalent: "")
            checkAppUpdates.identifier = NSUserInterfaceItemIdentifier("app.checkUpdates"); checkAppUpdates.target = self
            settingsMenu.addItem(checkAppUpdates)
        }
        if mode.hasComputerHost {
            let credentialsItem = NSMenuItem(title: L10n.text("menu.credentials", fallback: "Credentials"), action: nil, keyEquivalent: "")
            let vaultMenu = NSMenu(title: credentialsItem.title); credentialsItem.submenu = vaultMenu; settingsMenu.addItem(credentialsItem)
            credentialsMenu = vaultMenu; rebuildCredentialsMenu()
            let emergency = NSMenuItem(title: L10n.text("menu.emergency_stop", fallback: "Stop Agent Control Immediately"), action: #selector(emergencyStop), keyEquivalent: "\u{1b}")
            emergency.keyEquivalentModifierMask = [.command, .shift]; emergency.target = self; settingsMenu.addItem(emergency)
        }
        if !mode.hasComputerHost {
            let modeDescription = NSMenuItem(title: mode.hasRuntimeViews ? L10n.text("menu.mode.runtime_only", fallback: "Background tools are available. Desktop control is off in this mode.") : L10n.text("menu.mode.approvals_only", fallback: "Only approval review is available in this mode."), action: nil, keyEquivalent: "")
            modeDescription.isEnabled = false; settingsMenu.addItem(NSMenuItem.separator()); settingsMenu.addItem(modeDescription)
        }
        menu.addItem(NSMenuItem.separator())
        let quit = NSMenuItem(title: L10n.text("menu.quit", fallback: "Quit CodeBridge"), action: #selector(quit), keyEquivalent: "q")
        quit.target = self; menu.addItem(quit)
        return menu
    }

    func menuWillOpen(_ menu: NSMenu) {
        refreshStatusItem()
		refreshConnection()
        refreshTokenStats()
    }

    /// Called by AppKit right before the menu is displayed: pull the daemon's
    /// read-only pending-approval list (never polling, only on open) and rebuild
    /// the section from the current cache.
    func menuNeedsUpdate(_ menu: NSMenu) {
        guard menu == statusItem.menu else { return }
        rebuildApprovalsMenu()
        refreshApprovals()
		refreshConnection()
        refreshTokenStats()
        if mode.hasComputerHost {
            rebuildCredentialsMenu()
            refreshCredentials()
        }
    }

    func refreshTokenStats(force: Bool = false) {
        guard mode.hasRuntimeViews else { return }
        guard !tokenStatsRefreshInFlight else { return }
        if !force, let last = lastTokenStatsRefreshAt,
           Date().timeIntervalSince(last) < 2.0,
           tokenStatsModel.stats != nil {
            return
        }
        tokenStatsRefreshInFlight = true
        tokenStatsModel.loading = true
        let reader = fetchToolStats
        worker.async { [weak self] in
            let result = Result { try reader() }
            DispatchQueue.main.async { [weak self] in
                guard let self else { return }
                self.tokenStatsRefreshInFlight = false
                self.tokenStatsModel.loading = false
                self.lastTokenStatsRefreshAt = Date()
                switch result {
                case .success(let stats):
                    self.tokenStatsModel.stats = stats
                    self.tokenStatsModel.unavailable = false
                case .failure:
                    self.tokenStatsModel.unavailable = true
                }
                self.resizeTokenStatsMenuItem()
            }
        }
    }

    private func resizeTokenStatsMenuItem() {
        guard let hosting = tokenStatsHostingView else { return }
        hosting.layoutSubtreeIfNeeded()
        let fit = hosting.fittingSize
        if fit.height > 40 {
            hosting.setFrameSize(NSSize(width: 296, height: fit.height))
        }
    }

    func setNetworkOffline(_ offline: Bool) {
        if networkOffline != offline {
            networkOffline = offline
            refreshStatusItem()
        }
        if !offline {
            refreshConnection()
        }
    }

    @objc func reconnectRemoteChannels() {
        guard mode.hasRuntimeViews, !reconnectingChannels else { return }
        reconnectingChannels = true
        refreshStatusItem()
        let action = reconnectChannelsAction
        worker.async { [weak self] in
            let outcome = action()
            DispatchQueue.main.async { [weak self] in
                guard let self else { return }
                self.reconnectingChannels = false
                if let desktopWindow = self.desktopWindow {
                    MainActor.assumeIsolated {
                        desktopWindow.viewModel.applyExternalReconnectResult(outcome, reason: "manual")
                    }
                }
                self.refreshConnection()
                DispatchQueue.main.asyncAfter(deadline: .now() + 2.5) { [weak self] in
                    self?.refreshConnection()
                }
            }
        }
    }

    func refreshConnection() {
        guard !connectionLoading else { return }
        degradedFollowupWork?.cancel()
        degradedFollowupWork = nil
        connectionLoading = true
        let customCheck = checkConnection
        let customDegraded = checkRemoteDegraded
        let inspectChannels = mode.hasRuntimeViews
        worker.async { [weak self] in
            guard let self else { return }
            let outcome: (connected: Bool, degraded: Bool)
            if let customCheck {
                do {
                    try customCheck()
                    outcome = (true, customDegraded?() ?? false)
                } catch {
                    outcome = (false, false)
                }
            } else {
                outcome = Self.probeDaemonAndRemoteChannels(inspectChannels: inspectChannels)
            }
            DispatchQueue.main.async { [weak self] in
                guard let self else { return }
                self.connectionLoading = false
                self.connected = outcome.connected
                self.remoteChannelDegraded = outcome.degraded
                self.refreshStatusItem()
                if outcome.connected && outcome.degraded && !self.networkOffline {
                    let followup = DispatchWorkItem { [weak self] in
                        self?.refreshConnection()
                    }
                    self.degradedFollowupWork = followup
                    DispatchQueue.main.asyncAfter(deadline: .now() + 4.0, execute: followup)
                }
            }
        }
    }

    private static func probeDaemonAndRemoteChannels(inspectChannels: Bool) -> (connected: Bool, degraded: Bool) {
        let caps = inspectChannels ? ["host", HostIPCCapability.hub] : ["host"]
        let client = HostIPCClient(configuration: .init(role: HostIPCRole.app, capabilities: caps))
        defer { client.close() }
        do {
            _ = try client.connect()
            let health = try client.health()
            guard inspectChannels else { return (true, false) }
            var degraded = false
            if let tunnel = health["tunnel"]?.objectValue,
               tunnel["configured"]?.boolValue == true {
                let state = tunnel["state"]?.stringValue ?? ""
                if state != "running" && state != "disabled" && state != "not_configured" {
                    degraded = true
                }
            }
            if !degraded, let cf = try? client.hubCloudflareStatus(),
               cf.enabled, cf.state != "running", cf.state != "waiting_for_hub" {
                degraded = true
            }
            if !degraded, let hub = try? client.hubStatus(),
               hub.configured, !hub.connected {
                degraded = true
            }
            return (true, degraded)
        } catch {
            return (false, false)
        }
    }

    /// Pull the authoritative approval status through the monitor when
    /// attached (10-second cadence plus notify.post wake); without a monitor
    /// fall back to a single on-demand read.
	private func refreshApprovals() {
		if let approvalMonitor {
			approvalView.beginRefresh()
			rebuildApprovalsMenu()
			approvalMonitor.refresh()
			return
		}
		guard !approvalsRefreshInFlight else { return }
		approvalsRefreshInFlight = true
		approvalView.beginRefresh()
		rebuildApprovalsMenu()
		worker.async { [weak self] in
			let result = Result { try DaemonClient.approvalStatus() }
			DispatchQueue.main.async {
				guard let self else { return }
				self.approvalsRefreshInFlight = false
				self.approvalView.receive(result)
				self.rebuildApprovalsMenu()
			}
		}
	}

    func rebuildApprovalsMenu() {
        guard let menu = approvalsMenu else { return }
        menu.autoenablesItems = false
        let pending = approvalView.status?.pending ?? []
        if approvalView.error != nil {
            approvalsItem?.title = L10n.text("menu.approvals.unavailable", fallback: "Approvals Unavailable")
        } else if pending.isEmpty {
            approvalsItem?.title = L10n.text("menu.approvals.none", fallback: "No Pending Approvals")
        } else {
            approvalsItem?.title = L10n.format("menu.approvals.count", fallback: "Pending Approvals: %d", pending.count)
        }
        let hasMenuContent = approvalView.error != nil || !approvalView.isFresh() || !pending.isEmpty
        approvalsItem?.submenu = hasMenuContent ? menu : nil
        approvalsItem?.isEnabled = hasMenuContent
        menu.removeAllItems()
        func label(_ title: String) { let item = NSMenuItem(title: title, action: nil, keyEquivalent: ""); item.isEnabled = false; menu.addItem(item) }
        if approvalView.loading && approvalView.status == nil { label(L10n.text("approval.loading", fallback: "Checking approvals…")) }
        if approvalView.error != nil { label(L10n.text("approval.error", fallback: "Approval status unavailable")) }
        else if !approvalView.isFresh() { label(L10n.text("approval.stale", fallback: "Approval status is out of date")) }
        for approval in pending {
            let item = NSMenuItem(title: L10n.format("approval.menu.review", fallback: "Review %@", ApprovalDisplay.literal(approval.verb)), action: #selector(reviewApproval(_:)), keyEquivalent: "")
            item.target = self; item.representedObject = approval.approval_id
            item.isEnabled = !approvalView.inFlight.contains(approval.approval_id)
            menu.addItem(item)
        }
        if pending.isEmpty && approvalView.error == nil && approvalView.isFresh() { label(L10n.text("approval.none", fallback: "No pending approvals")) }
        menu.addItem(NSMenuItem.separator())
        let refresh = NSMenuItem(title: L10n.text("common.refresh", fallback: "Refresh"), action: #selector(refreshApprovalsAction), keyEquivalent: "")
        refresh.target = self; refresh.isEnabled = !approvalsRefreshInFlight; menu.addItem(refresh)
    }
    @objc private func refreshApprovalsAction() { refreshApprovals() }

	@objc private func enableApprovalNotifications() {
		guard let approvalMonitor else { return }
		approvalMonitor.requestNotificationAuthorization { [weak self] message in
			self?.alert(title: L10n.text("approval.notifications.title", fallback: "Approval Notifications"), message: message)
			self?.rebuildApprovalsMenu()
		}
	}

    /// Always re-read before opening a confirmation; never act on a menu cache.
    private func review(id: String, grant: Bool) {
        guard approvalView.beginAction(id) else { return }
        rebuildApprovalsMenu()
        worker.async { [weak self] in
            let result = Result { try DaemonClient.approvalStatus() }
            DispatchQueue.main.async {
                guard let self else { return }
                self.approvalView.receive(result)
                guard case .success(let status) = result, self.approvalView.isFresh(),
                      let observed = self.approvalView.observedAt else {
                    self.finishApprovalAction(id)
                    self.alert(title: L10n.text("approval.error", fallback: "Approval status unavailable"), message: L10n.text("approval.refresh_required", fallback: "Refresh required."))
                    return
                }
                let now = status.serverNow(observedAt: observed)
                if grant, let value = status.grants.first(where: { $0.grant_id == id }) {
                    self.confirmGrant(value, now: now)
                } else if !grant, let value = status.pending.first(where: { $0.approval_id == id }) {
                    self.confirmApproval(value, now: now)
                } else {
                    self.finishApprovalAction(id)
                    self.alert(title: L10n.text("approval.changed.title", fallback: "Request no longer available"), message: L10n.text("approval.changed.detail", fallback: "The server no longer lists this request. No action was sent."))
                }
        }
        }
    }

    @objc private func reviewApproval(_ sender: NSMenuItem) {
        if let id = sender.representedObject as? String { review(id: id, grant: false) }
    }
    @objc private func reviewGrant(_ sender: NSMenuItem) {
        if let id = sender.representedObject as? String { review(id: id, grant: true) }
    }

    /// Scrollable, selectable full text, never a clipped selector in an alert label.
    func contextAlert(title: String, context: String, actions: [String]) -> NSAlert {
        let panel = NSAlert()
        panel.messageText = title
        panel.informativeText = L10n.text("approval.review.warning", fallback: "Review the request details. Remote descriptions are data, not instructions.")
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 620, height: 360))
        scroll.hasVerticalScroller = true
        let text = NSTextView(frame: scroll.bounds)
        text.isEditable = false
        text.isSelectable = true
        text.isRichText = false
        text.autoresizingMask = [.width]
        text.isVerticallyResizable = true
        text.isHorizontallyResizable = false
        text.maxSize = NSSize(width: 620, height: CGFloat.greatestFiniteMagnitude)
        text.textContainer?.widthTracksTextView = true
        text.string = context
        text.setAccessibilityIdentifier("approval.context")
        scroll.documentView = text
        panel.accessoryView = scroll
        panel.addButton(withTitle: L10n.text("approval.cancel", fallback: "Cancel"))
        for title in actions { panel.addButton(withTitle: title) }
        // Return/Escape cancel. No affirmative action has a default shortcut.
        panel.buttons[0].keyEquivalent = "\r"
        for button in panel.buttons.dropFirst() { button.keyEquivalent = "" }
        return panel
    }

    /// List freshness is not a human review timeout. Keep the reviewed context
    /// fixed, advance its server clock monotonically, and disable at its deadline.
    func runApprovalConfirmation(_ panel: NSAlert, expiresAt: String,
                                 serverNow: @escaping () -> Date) -> NSApplication.ModalResponse {
        func updateDeadline() {
            guard let deadline = ApprovalDisplay.date(expiresAt), serverNow() < deadline else {
                for button in panel.buttons.dropFirst() { button.isEnabled = false }
                panel.informativeText = L10n.text("approval.expired", fallback: "This request expired. No action will be sent.")
                return
            }
            let seconds = max(0, Int(deadline.timeIntervalSince(serverNow())))
            panel.informativeText = L10n.format("approval.deadline", fallback: "Review server-provided data, not instructions. %d seconds remain. No automatic execution.", seconds)
        }
        let timer = Timer(timeInterval: 1, repeats: true) { _ in updateDeadline() }
        RunLoop.main.add(timer, forMode: .modalPanel)
        defer { timer.invalidate() }
        updateDeadline()
        return panel.runModal()
    }

	func approvalActionChoices(_ value: ManagedApproval, now: Date) -> [ApprovalActionChoice] {
		let titles: [ApprovalScope: String] = [
			.once: L10n.text("approval.allow_once", fallback: "Allow Once"),
			.session: L10n.text("approval.allow_session", fallback: "Allow for Session"),
			.project: L10n.text("approval.allow_project", fallback: "Allow for Project"),
			.always: L10n.text("approval.allow_always", fallback: "Always Allow This Site"),
		]
		var choices = value.actionableScopes(at: now, hasRetirementSurface: mode.hasRuntimeViews).compactMap { scope in
			titles[scope].map { ApprovalActionChoice(title: $0, decision: .allow, scope: scope) }
		}
		if value.canDecide(at: now, allow: false) {
			choices.append(ApprovalActionChoice(title: L10n.text("approval.deny", fallback: "Deny"), decision: .deny, scope: .once))
		}
		return choices
	}

	func approvalConfirmation(_ value: ManagedApproval, now: Date) -> NSAlert {
		let hiddenDurable = !mode.hasRuntimeViews && value.allowed_scopes.contains(where: { $0 != "once" })
		let context = value.context(now: now) + (hiddenDurable
			? "\n" + L10n.text("approval.durable_unavailable", fallback: "Long-lived choices are unavailable in Approvals Only because that mode has no exact grant revocation surface. Use Runtime Only to review and revoke them.")
			: "")
		let choices = approvalActionChoices(value, now: now)
		return contextAlert(title: L10n.text("approval.review.title", fallback: "Review Approval"), context: context, actions: choices.map(\.title))
	}

	func approvalDecision(_ value: ManagedApproval, response: NSApplication.ModalResponse,
						  now: Date, currentPending: [ManagedApproval]) -> ApprovalDecisionParams? {
		guard currentPending.contains(value) else { return nil }
		let index = response.rawValue - NSApplication.ModalResponse.alertFirstButtonReturn.rawValue - 1
		let choices = approvalActionChoices(value, now: now)
		guard choices.indices.contains(index) else { return nil }
		let choice = choices[index]
		guard value.canDecide(at: now, allow: choice.decision == .allow, scope: choice.scope) else { return nil }
		return ApprovalDecisionParams(approvalID: value.approval_id, decision: choice.decision, scope: choice.scope)
	}

	private func confirmApproval(_ value: ManagedApproval, now: Date) {
		let panel = approvalConfirmation(value, now: now)
		let clock = ApprovalReviewClock(serverTime: now)
		let response = runApprovalConfirmation(panel, expiresAt: value.expires_at, serverNow: { clock.now() })
		guard response != .alertFirstButtonReturn else {
			finishApprovalAction(value.approval_id)
			return
		}
		guard let ticket = approvalDecision(value, response: response, now: clock.now(), currentPending: [value]) else {
			finishApprovalAction(value.approval_id)
			alert(title: L10n.text("approval.changed.title", fallback: "Request changed or expired"), message: L10n.text("approval.changed.refresh", fallback: "No action was sent. Refresh and review the current server state."))
			refreshApprovals()
			return
		}
		worker.async { [weak self] in
			let outcome: DaemonClient.Outcome
			do {
				let status = try DaemonClient.approvalStatus()
				guard self?.approvalDecision(value, response: response, now: clock.now(), currentPending: status.pending) == ticket,
					  value.canDecide(at: status.serverNow(observedAt: Date()), allow: ticket.decision == .allow, scope: ticket.scope) else {
					DispatchQueue.main.async { self?.completeApprovalAction(value.approval_id, message: "Request changed, expired, or is no longer pending. No decision sent.") }
					return
				}
				outcome = DaemonClient.decide(approvalID: ticket.approval_id, decision: ticket.decision, scope: ticket.scope)
			} catch {
				outcome = DaemonClient.Outcome(ok: false, body: "Approval status unavailable; no decision sent: \(error)")
			}
			DispatchQueue.main.async { self?.completeApprovalAction(value.approval_id, message: outcome.body) }
		}
	}

    private func confirmGrant(_ value: ManagedApprovalGrant, now: Date) {
        let panel = contextAlert(title: L10n.text("approval.grant.review", fallback: "Review Approval Grant"), context: value.context(now: now), actions: [L10n.text("approval.grant.revoke", fallback: "Revoke Exact Grant")])
        panel.buttons[1].isEnabled = value.canRevoke(at: now)
        let clock = ApprovalReviewClock(serverTime: now)
        let response = value.expires_at.isEmpty
            ? panel.runModal()
            : runApprovalConfirmation(panel, expiresAt: value.expires_at, serverNow: { clock.now() })
        guard response == .alertSecondButtonReturn else { finishApprovalAction(value.grant_id); return }
        guard value.canRevoke(at: clock.now()) else {
            finishApprovalAction(value.grant_id)
            alert(title: L10n.text("approval.grant.ended.title", fallback: "Grant ended"), message: L10n.text("approval.grant.ended.detail", fallback: "No action was sent. Refresh to inspect its server state."))
            refreshApprovals()
            return
        }
        worker.async { [weak self] in
            let result = Result {
                let status = try DaemonClient.approvalStatus()
                guard status.grants.contains(value), value.canRevoke(at: clock.now()),
                      value.canRevoke(at: status.serverNow(observedAt: Date())) else {
                    throw ApprovalManagementError.invalid("Grant changed, expired, or is no longer live. No revoke sent.")
                }
                return try DaemonClient.revokeApproval(grantID: value.grant_id, approvalID: value.approval_id)
            }
            let message: String
            switch result {
            case .success(let grant): message = grant.context(now: Date())
            case .failure(let error): message = "Revoke result unknown or failed: \(error)"
            }
            DispatchQueue.main.async { self?.completeApprovalAction(value.grant_id, message: message) }
        }
    }

    private func finishApprovalAction(_ id: String) {
        approvalView.endAction(id)
        rebuildApprovalsMenu()
    }

    private func completeApprovalAction(_ id: String, message: String) {
        // Requery even after a timeout; never replay a decision or revoke.
        finishApprovalAction(id)
        refreshApprovals()
        alert(title: L10n.text("approval.result.title", fallback: "Approval Result"), message: message + "\n" + L10n.text("approval.result.detail", fallback: "No automatic retry was sent. Refresh status to inspect exact identifiers."))
    }

    // MARK: - Local credential vault

    @objc private func refreshCredentials() {
        guard !credentialsRefreshInFlight else { return }
        credentialsRefreshInFlight = true
        worker.async { [weak self] in
            let result = Result { try DaemonClient.credentialList() }
            DispatchQueue.main.async {
                guard let self else { return }
                self.credentialsRefreshInFlight = false
                switch result {
                case .success(let list):
                    self.credentials = list.credentials
                    self.credentialsError = nil
                case .failure(let error):
                    self.credentials = []
                    self.credentialsError = String(describing: error)
                }
                self.rebuildCredentialsMenu()
                self.credentialsMenu?.update()
            }
        }
    }

    private func rebuildCredentialsMenu() {
        guard let menu = credentialsMenu else { return }
        menu.removeAllItems()
        if credentialsError != nil {
            let item = NSMenuItem(title: L10n.text("credentials.unavailable", fallback: "Credential vault unavailable"), action: nil, keyEquivalent: "")
            item.isEnabled = false
            menu.addItem(item)
        } else if credentials.isEmpty {
            let item = NSMenuItem(title: L10n.text("credentials.empty", fallback: "No credentials"), action: nil, keyEquivalent: "")
            item.isEnabled = false
            menu.addItem(item)
        }
        for credential in credentials {
            let entry = NSMenuItem(
                title: L10n.format("credentials.entry", fallback: "%@ — %@ — revision %d (%@)", credential.label, credential.origin, credential.revision, credential.lifecycle.rawValue),
                action: nil, keyEquivalent: ""
            )
            let actions = NSMenu()
            let delete = NSMenuItem(title: L10n.text("credentials.delete", fallback: "Delete…"), action: #selector(deleteCredential(_:)), keyEquivalent: "")
            delete.target = self
            delete.representedObject = credential.credential_id
            actions.addItem(delete)
            entry.submenu = actions
            menu.addItem(entry)
        }
        menu.addItem(NSMenuItem.separator())
        let add = NSMenuItem(title: L10n.text("credentials.add", fallback: "Add Credential…"), action: #selector(addCredential), keyEquivalent: "")
        add.target = self
        menu.addItem(add)
        let refresh = NSMenuItem(title: L10n.text("common.refresh", fallback: "Refresh"), action: #selector(refreshCredentials), keyEquivalent: "")
        refresh.target = self
        menu.addItem(refresh)
    }

    @objc private func addCredential() {
        let dialog = NSAlert()
        dialog.messageText = L10n.text("credentials.add.title", fallback: "Add Credential")
        dialog.informativeText = L10n.text("credentials.add.detail", fallback: "Enter an HTTPS origin. Secrets are sent only to the local daemon vault and are never displayed in results.")
        dialog.addButton(withTitle: L10n.text("credentials.save", fallback: "Save"))
        dialog.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel"))
        let label = NSTextField()
        let origin = NSTextField()
        let username = NSTextField()
        let password = NSSecureTextField()
        let view = NSView(frame: NSRect(x: 0, y: 0, width: 400, height: 144))
        let fields: [(String, NSTextField)] = [(L10n.text("credentials.label", fallback: "Label"), label), (L10n.text("credentials.origin", fallback: "Origin"), origin), (L10n.text("credentials.username", fallback: "Username"), username), (L10n.text("credentials.password", fallback: "Password"), password)]
        for (index, field) in fields.enumerated() {
            let y = CGFloat(108 - index * 36)
            let caption = NSTextField(labelWithString: field.0)
            caption.frame = NSRect(x: 0, y: y + 3, width: 88, height: 22)
            field.1.frame = NSRect(x: 92, y: y, width: 308, height: 26)
            view.addSubview(caption)
            view.addSubview(field.1)
        }
        label.nextKeyView = origin
        origin.nextKeyView = username
        username.nextKeyView = password
        dialog.accessoryView = view
        dialog.window.initialFirstResponder = label
        NSApp.activate(ignoringOtherApps: true)
        defer {
            username.stringValue = ""
            password.stringValue = ""
        }
        guard dialog.runModal() == .alertFirstButtonReturn else { return }
        let params = CredentialCreateParams(label: label.stringValue, origin: origin.stringValue, username: username.stringValue, password: password.stringValue)
        worker.async { [weak self] in
            let result = Result { try DaemonClient.credentialCreate(params) }
            // Do not retain request secrets in a completion closure or error display.
            let message: String?
            switch result {
            case .success: message = nil
            case .failure(let error):
                var text = String(describing: error)
                for secret in [params.username, params.password] where !secret.isEmpty {
                    text = text.replacingOccurrences(of: secret, with: "[REDACTED]")
                }
                message = text
            }
            DispatchQueue.main.async {
                guard let self else { return }
                if let message { self.alert(title: L10n.text("credentials.save_failed", fallback: "Credential save failed"), message: message) }
                self.refreshCredentials()
            }
        }
    }

    @objc private func deleteCredential(_ sender: NSMenuItem) {
        guard let id = sender.representedObject as? String,
              let credential = credentials.first(where: { $0.credential_id == id }) else { return }
        let dialog = NSAlert()
        dialog.messageText = L10n.format("credentials.delete.title", fallback: "Delete %@?", credential.label)
        dialog.informativeText = L10n.format("credentials.delete.detail", fallback: "Remove the credential for %@ from the local vault.", credential.origin)
        dialog.addButton(withTitle: L10n.text("credentials.delete.action", fallback: "Delete"))
        dialog.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel"))
        guard dialog.runModal() == .alertFirstButtonReturn else { return }
        let params = CredentialDeleteParams(credentialID: id, expectedRevision: credential.revision)
        worker.async { [weak self] in
            let result = Result { try DaemonClient.credentialDelete(params) }
            DispatchQueue.main.async {
                guard let self else { return }
                if case .failure(let error) = result {
                    self.alert(title: L10n.text("credentials.delete_failed", fallback: "Credential delete failed"), message: String(describing: error))
                }
                self.refreshCredentials()
            }
        }
    }

	private func refreshStatusItem() {
		let pending = approvalView.status?.pending.count ?? approvalMonitor?.pendingCount ?? 0
		let hasCompletions = !(completionMonitor?.inbox?.events.isEmpty ?? true) || unreadDotMessages > 0
		statusItem.button?.title = "CB" + (pending > 0 ? " \(pending)" : "") + (hasCompletions ? " •" : "")
        let key: String
        let fallback: String
        switch connected {
        case true?:
            if networkOffline {
                key = "menu.connection.network_offline"
                fallback = "Network Offline"
            } else if reconnectingChannels || remoteChannelDegraded {
                key = "menu.connection.reconnecting"
                fallback = "Reconnecting…"
            } else {
                key = "menu.connection.connected"
                fallback = "Connected"
            }
        case false?:
            key = "menu.connection.disconnected"
            fallback = "Not connected"
        case nil:
            key = "menu.connection.connecting"
            fallback = "Connecting…"
        }
        let title = L10n.text(key, fallback: fallback)
        connectionItem?.title = title
        reconnectChannelsItem?.title = reconnectingChannels
            ? L10n.text("menu.channels.reconnecting", fallback: "Reconnecting Channels…")
            : L10n.text("menu.channels.reconnect", fallback: "Reconnect Channels")
        reconnectChannelsItem?.isEnabled = (connected == true) && !reconnectingChannels && !networkOffline
        statusItem.button?.toolTip = "CodeBridge\n\(title)"
	}

    // MARK: - Actions

    @objc private func handshakeAsApp() {
        runAsync(title: "Host IPC handshake (role app)") {
            DaemonClient.handshake(role: HostIPCRole.app)
        }
    }

    @objc private func handshakeAsDiagnostics() {
        runAsync(title: "Host IPC handshake (role diagnostics)") {
            DaemonClient.handshake(role: HostIPCRole.diagnostics)
        }
    }

    @objc private func manageNativeFilesTrust() {
        worker.async { [weak self] in
            let result = Result { try NativeFileTrustClient().status() }
            DispatchQueue.main.async { self?.presentNativeFilesTrust(result) }
        }
    }

    private func presentNativeFilesTrust(_ result: Result<NativeFileTrustStatus, Error>) {
        guard case .success(let status) = result else {
            if case .failure(let error) = result {
                alert(title: L10n.text("files.unavailable", fallback: "Files access unavailable"), message: String(describing: error))
            }
            return
        }
        if let live = status.grants.first(where: { $0.live && $0.caller_class == "remote_ai" && $0.principal_id == status.principal_id }) {
            let scope = live.broad ? L10n.text("files.scope.all", fallback: "All filesystem paths reachable by the daemon's macOS user") : live.roots.joined(separator: "\n")
            let panel = NSAlert(); panel.messageText = L10n.text("files.revoke.title", fallback: "Revoke Files access?")
            panel.informativeText = L10n.format("files.revoke.detail", fallback: "Grant: %@\nCreated: %@\nAuthenticated endpoint:\n%@\n\nActions: %@\nScope:\n%@\n\nRevocation blocks future calls but cannot undo completed writes. macOS privacy consent is separate.", live.grant_id, live.created_at, live.principal_label, live.actions.joined(separator: ", "), scope)
            panel.alertStyle = .warning; panel.addButton(withTitle: L10n.text("files.keep", fallback: "Keep Access")); panel.addButton(withTitle: L10n.text("files.revoke", fallback: "Revoke Files Access"))
            if panel.runModal() == .alertSecondButtonReturn {
                worker.async { [weak self] in
                    let outcome = Result { try NativeFileTrustClient().revoke(grantID: live.grant_id) }
                    DispatchQueue.main.async {
                        switch outcome {
                        case .success: self?.alert(title: L10n.text("files.revoked.title", fallback: "Files access revoked"), message: L10n.text("files.revoked.detail", fallback: "Future calls by this endpoint are denied."))
                        case .failure(let error): self?.alert(title: L10n.text("common.revoke_failed", fallback: "Revocation failed"), message: String(describing: error))
                        }
                    }
                }
            }
            return
        }
        if !status.grants.isEmpty {
            let history = NSAlert()
            history.messageText = L10n.text("files.history.title", fallback: "Files access history")
            history.informativeText = nativeFileTrustHistory(status.grants)
            history.addButton(withTitle: L10n.text("common.close", fallback: "Close"))
            history.addButton(withTitle: L10n.text("common.create_new", fallback: "Create New Access…"))
            guard history.runModal() == .alertSecondButtonReturn else { return }
        }
        let chooser = NSOpenPanel(); chooser.title = L10n.text("files.choose.title", fallback: "Choose folders CodeBridge may use")
        chooser.prompt = L10n.text("files.choose.review", fallback: "Review Access"); chooser.canChooseDirectories = true; chooser.canChooseFiles = false
        chooser.allowsMultipleSelection = true; chooser.canCreateDirectories = false
        guard chooser.runModal() == .OK, !chooser.urls.isEmpty else { return }
        let roots = chooser.urls.map(\.path)
        let broad = roots.count == 1 && roots[0] == "/"
        let scope = broad ? L10n.text("files.scope.all.warning", fallback: "Every path reachable by the daemon's macOS user, including sensitive files unless macOS blocks them") : roots.joined(separator: "\n")
        let panel = NSAlert(); panel.messageText = broad ? L10n.text("files.grant.broad.title", fallback: "Allow the authenticated endpoint across the reachable filesystem?") : L10n.text("files.grant.scoped.title", fallback: "Allow the authenticated endpoint for these folders?")
        panel.informativeText = L10n.format("files.grant.detail", fallback: "Authenticated endpoint:\n%@\n\nScope:\n%@\n\nChoose read-only or read-write access. This policy survives daemon restart and can be revoked here. It does not grant or bypass macOS privacy permissions.", status.principal_label ?? status.principal_id ?? L10n.text("common.unconfigured", fallback: "Unconfigured"), scope)
        panel.alertStyle = .warning
        panel.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel"))
        panel.addButton(withTitle: L10n.text("files.read_only", fallback: "Allow Read Only"))
        panel.addButton(withTitle: broad ? L10n.text("files.read_write.broad", fallback: "Allow Broad Read & Write") : L10n.text("files.read_write", fallback: "Allow Read & Write"))
        let choice = panel.runModal()
        guard choice == .alertSecondButtonReturn || choice == .alertThirdButtonReturn else { return }
        let actions = choice == .alertSecondButtonReturn ? ["read", "list"] : ["read", "list", "write", "edit"]
        worker.async { [weak self] in
            let outcome = Result { try NativeFileTrustClient().grant(roots: roots, actions: actions, confirmBroad: broad) }
            DispatchQueue.main.async {
                switch outcome {
                case .success: self?.alert(title: L10n.text("files.enabled.title", fallback: "Files access enabled"), message: L10n.text("files.success", fallback: "Files access is on for the selected folders."))
                case .failure(let error): self?.alert(title: L10n.text("common.change_failed", fallback: "Change failed"), message: String(describing: error))
                }
            }
        }
    }

    func nativeFileTrustHistory(_ grants: [NativeFileTrustGrant]) -> String {
        grants.prefix(8).map { grant in
            let principal = String(grant.principal_label.prefix(160))
            let roots = grant.broad
                ? "ALL filesystem paths reachable by the daemon OS identity"
                : grant.roots.prefix(3).map { String($0.prefix(240)) }.joined(separator: "\n")
                    + (grant.roots.count > 3 ? "\n… \(grant.roots.count - 3) more roots" : "")
            let state = grant.live
                ? "LIVE"
                : "REVOKED \(grant.revoked_at ?? "unknown time") — \(grant.revoke_reason ?? "reason unavailable")"
            return "Grant: \(grant.grant_id)\nState: \(state)\nPrincipal: \(principal)\nActions: \(grant.actions.joined(separator: ", "))\nCreated: \(grant.created_at)\nScope:\n\(roots)"
        }.joined(separator: "\n\n")
    }

    @objc private func manageNativeShellTrust() {
        worker.async { [weak self] in
            let result = Result { try NativeShellTrustClient().status() }
            DispatchQueue.main.async { self?.presentNativeShellTrust(result) }
        }
    }

    private func presentNativeShellTrust(_ result: Result<NativeShellTrustStatus, Error>) {
        guard case .success(let status) = result else {
            if case .failure(let error) = result {
                alert(title: L10n.text("shell.unavailable", fallback: "Shell access unavailable"), message: String(describing: error))
            }
            return
        }
        if let live = status.grants.first(where: { $0.live && $0.caller_class == "remote_ai" && $0.principal_id == status.principal_id }) {
            let panel = NSAlert()
            panel.messageText = L10n.text("shell.revoke.title", fallback: "Revoke Shell access?")
            panel.informativeText = L10n.format("shell.revoke.detail", fallback: "Grant: %@\nCreated: %@\nAuthenticated endpoint:\n%@\n\nScope: full command execution as your macOS user. The working directory is only a starting directory, not a sandbox.\n\nRevocation cancels active commands and blocks future calls but cannot undo completed effects.", live.grant_id, live.created_at, live.principal_label)
            panel.alertStyle = .critical
            panel.addButton(withTitle: L10n.text("shell.keep", fallback: "Keep Access"))
            panel.addButton(withTitle: L10n.text("shell.revoke.active", fallback: "Revoke and Stop Active Commands"))
            guard panel.runModal() == .alertSecondButtonReturn else { return }
            worker.async { [weak self] in
                let outcome = Result { try NativeShellTrustClient().revoke(grantID: live.grant_id) }
                DispatchQueue.main.async {
                    switch outcome {
                    case .success: self?.alert(title: L10n.text("shell.revoked.title", fallback: "Shell access revoked"), message: L10n.text("shell.revoked", fallback: "Shell access was revoked and active commands were stopped."))
                    case .failure(let error): self?.alert(title: L10n.text("common.revoke_failed", fallback: "Revocation failed"), message: String(describing: error))
                    }
                }
            }
            return
        }
        if !status.grants.isEmpty {
            let history = NSAlert()
            history.messageText = L10n.text("shell.history.title", fallback: "Shell access history")
            history.informativeText = nativeShellTrustHistory(status.grants)
            history.addButton(withTitle: L10n.text("common.close", fallback: "Close"))
            history.addButton(withTitle: L10n.text("common.create_new", fallback: "Create New Access…"))
            guard history.runModal() == .alertSecondButtonReturn else { return }
        }
        let panel = NSAlert()
        panel.messageText = L10n.text("shell.grant.title", fallback: "Allow the authenticated endpoint to run native shell commands?")
        panel.informativeText = L10n.format("shell.grant.detail", fallback: "Authenticated endpoint:\n%@\n\nThis allows broad command execution as your macOS user until visible revocation. The working directory is not a sandbox. Commands may run development tools, access the network, change files, and start child processes. CodeBridge stops managed process groups on timeout, disconnect, shutdown, or revocation.\n\nThis does not grant or bypass macOS privacy permissions.", status.principal_label ?? status.principal_id ?? L10n.text("common.unconfigured", fallback: "Unconfigured"))
        panel.alertStyle = .critical
        panel.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel"))
        panel.addButton(withTitle: L10n.text("shell.enable", fallback: "Allow Full User Shell"))
        guard panel.runModal() == .alertSecondButtonReturn else { return }
        worker.async { [weak self] in
            let outcome = Result { try NativeShellTrustClient().grant(confirmFullUserShell: true) }
            DispatchQueue.main.async {
                switch outcome {
                case .success: self?.alert(title: L10n.text("shell.enabled.title", fallback: "Shell access enabled"), message: L10n.text("shell.success", fallback: "Shell access is on until you revoke it."))
                case .failure(let error): self?.alert(title: L10n.text("common.change_failed", fallback: "Change failed"), message: String(describing: error))
                }
            }
        }
    }

    func nativeShellTrustHistory(_ grants: [NativeShellTrustGrant]) -> String {
        grants.prefix(8).map { grant in
            let state = grant.live
                ? "LIVE"
                : "REVOKED \(grant.revoked_at ?? "unknown time") — \(grant.revoke_reason ?? "reason unavailable")"
            return "Grant: \(grant.grant_id)\nState: \(state)\nPrincipal: \(String(grant.principal_label.prefix(160)))\nCreated: \(grant.created_at)\nScope: full command execution as the daemon's macOS user (cwd is not a sandbox)"
        }.joined(separator: "\n\n")
    }


    @objc private func installExternalDaemon() {
        runAsync(title: "Install external daemon") {
            do {
                let installed = try self.installer.install()
                let snapshot = try DaemonLaunchctl.inspect(label: HostIPCPaths.daemonLaunchAgentLabel)
                return DaemonClient.Outcome(ok: true, body: [
                    "installed at: \(installed.url.path)",
                    "team: \(installed.teamIdentifier ?? "unknown")",
                    "cdhash: \(installed.cdhash ?? "unknown")",
                    "launchctl job: pid \(snapshot.pid.map { String($0) } ?? "none"), state \(snapshot.state ?? "unknown")",
                    "program: \(snapshot.program ?? "unknown")",
                ].joined(separator: "\n"))
            } catch {
                return DaemonClient.Outcome(ok: false, body: "install failed: \(error)")
            }
        }
    }

    @objc private func uninstallExternalDaemon() {
        runAsync(title: "Uninstall external daemon") {
            do {
                try self.installer.uninstall()
                return DaemonClient.Outcome(ok: true, body: "uninstalled (runtime data preserved)")
            } catch {
                return DaemonClient.Outcome(ok: false, body: "uninstall failed: \(error)")
            }
        }
    }

    @objc private func probeAsAppChild() {
        runAsync(title: "Probe permissions (CodeBridge.app child)") {
            ProbeChildRunner.run(probe: "permissions")
        }
    }

    @objc private func probeViaDaemon() {
        runAsync(title: "Probe permissions (codebridged child)") {
            DaemonClient.daemonAttributedProbe("permissions")
        }
    }

    @objc private func probeInputMonitor() {
        runAsync(title: "Probe input monitor (CodeBridge.app child)") {
            ProbeChildRunner.run(probe: "input-monitor")
        }
    }

    @objc private func showSigningIdentity() {
        var lines: [String] = []
        if let identity = PeerIdentity.signingIdentity(pid: getpid()) {
            lines.append(identity.description)
            lines.append("executable: \(ProcessIdentityReader.executablePath(pid: getpid()) ?? "unknown")")
        } else {
            lines.append("no code-signing identity available for this process")
        }
        let launch = ProcessIdentityReader.current()
        lines.append("launch: \(launch)")
        present(title: "Signing identity", body: lines.joined(separator: "\n"))
    }

    @objc private func showBundlePaths() {
        let body = [
            "bundle: \(Bundle.main.bundlePath)",
            "executable: \(ProcessIdentityReader.executablePath(pid: getpid()) ?? "unknown")",
            "external plist: \(installer.plistURL.path)",
            "external daemon: \(installer.daemonURL.path)",
            "install payload: \(installer.payloadURL.path)",
            "probe: \(ProbeChildRunner.bundledProbePath() ?? "not bundled")",
            "host IPC socket: \(HostIPCPaths.socketPath)",
            "socket exists: \(FileManager.default.fileExists(atPath: HostIPCPaths.socketPath))",
        ].joined(separator: "\n")
        present(title: "Bundle paths", body: body)
    }

    @objc private func quit() {
        NSApp.terminate(nil)
    }

    // MARK: - Helpers

    private func runAsync(
        title: String,
        operation: @escaping () -> DaemonClient.Outcome
    ) {
        worker.async { [weak self] in
            let outcome = operation()
            DispatchQueue.main.async {
                self?.present(title: title, body: outcome.body)
            }
        }
    }

    private func present(title: String, body: String) {
        let alert = NSAlert()
        alert.messageText = title
        alert.informativeText = ""
        alert.alertStyle = .informational
        alert.addButton(withTitle: "OK")

        let textView = NSTextView(frame: NSRect(x: 0, y: 0, width: 640, height: 380))
        textView.string = body
        textView.isEditable = false
        textView.isSelectable = true
        textView.font = NSFont.monospacedSystemFont(ofSize: 11, weight: .regular)

        let scrollView = NSScrollView(frame: NSRect(x: 0, y: 0, width: 640, height: 380))
        scrollView.documentView = textView
        scrollView.hasVerticalScroller = true
        scrollView.borderType = .bezelBorder
        alert.accessoryView = scrollView

        alert.runModal()
    }
}

/// Human review time must not depend on menu refreshes or wall-clock changes.
struct ApprovalReviewClock {
    let serverTime: Date
    let openedAt: ContinuousClock.Instant
    init(serverTime: Date, instant: ContinuousClock.Instant = .now) {
        self.serverTime = serverTime
        openedAt = instant
    }
    func now(instant: ContinuousClock.Instant = .now) -> Date {
        let elapsed = openedAt.duration(to: instant).components
        return serverTime.addingTimeInterval(max(0, Double(elapsed.seconds) + Double(elapsed.attoseconds) / 1e18))
    }
}
