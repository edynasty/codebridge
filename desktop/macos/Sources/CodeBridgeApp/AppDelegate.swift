import AppKit
import CodeBridgeIPC

final class AppDelegate: NSObject, NSApplicationDelegate {
    private var menuBarController: MenuBarController?
    private var desktopWindowController: DesktopMainWindowController?
    private let mode: AppLaunchMode
    private let engine: ComputerEngine
    private let hostStateReporter: HostStateReporter
    private let completionMonitor = CompletionMonitor()
	private let approvalMonitor = ApprovalMonitor()
    private let dotMessageMonitor = DotMessageMonitor()
    private let networkReconnectMonitor = NetworkReconnectMonitor()

    init(mode: AppLaunchMode = .normal) {
        // One engine per App process: the volatile controller authority.
        // The environment provider reads the shared passive observer's
        // current environment (available/locked/...); the engine suspends
        // sessions on unsafe transitions.
        let observer = HostEnvironmentObserver.shared
        engine = ComputerEngine(environmentProvider: {
            observer.currentEnvironment()
        })
        hostStateReporter = HostStateReporter(engine: engine)
        self.mode = mode
        super.init()
        observer.setSuspensionSink { [engine] reason in
            engine.applyEnvironmentTransition(reason)
        }
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        UnattendedPowerManager.shared.start()
        let controller = MenuBarController(mode: mode, engine: engine)
        controller.attachApprovalMonitor(approvalMonitor)
        if mode.hasComputerHost {
            DesktopPreferences.applyAppearance(DesktopPreferences.shared.appearanceMode)
            MainActor.assumeIsolated {
                let workspaceVM = DesktopWorkspaceViewModel(engine: engine)
                let mainWindow = DesktopMainWindowController(viewModel: workspaceVM)
                workspaceVM.onOpenCompletionInbox = { [weak controller] in
                    controller?.showCompletionInbox()
                }
                workspaceVM.onEnableNotifications = { [weak self, weak workspaceVM] in
                    self?.approvalMonitor.requestNotificationAuthorization { [weak workspaceVM] message in
                        MainActor.assumeIsolated {
                            workspaceVM?.refreshNotificationStatus()
                            workspaceVM?.notificationFeedback = message
                            workspaceVM?.notificationFeedbackIsError = false
                        }
                    }
                }
                workspaceVM.onRefreshNotificationStatus = { [weak self, weak workspaceVM] in
                    self?.approvalMonitor.refreshNotificationAuthorizationState { [weak workspaceVM] state, text in
                        MainActor.assumeIsolated {
                            workspaceVM?.notificationAuthState = state
                            workspaceVM?.notificationStatusText = text
                        }
                    }
                }
                workspaceVM.onSendTestNotification = { [weak self, weak workspaceVM] in
                    self?.approvalMonitor.sendTestNotification { [weak workspaceVM] result in
                        MainActor.assumeIsolated {
                            workspaceVM?.refreshNotificationStatus()
                            switch result {
                            case .success:
                                workspaceVM?.notificationFeedback = L10n.text(
                                    "notifications.test.sent",
                                    fallback: "Test notification sent. Check the top-right corner of your screen."
                                )
                                workspaceVM?.notificationFeedbackIsError = false
                            case .failure(let error):
                                workspaceVM?.notificationFeedback = error.localizedDescription
                                workspaceVM?.notificationFeedbackIsError = true
                            }
                        }
                    }
                }
                desktopWindowController = mainWindow
                controller.attachDesktopWindow(mainWindow)
            }
        }
        controller.install()
        menuBarController = controller
        controller.attachCompletionMonitor(completionMonitor)
        controller.attachDotMessageMonitor(dotMessageMonitor)
        completionMonitor.start()
        approvalMonitor.start()
        if mode.hasRuntimeViews {
            dotMessageMonitor.start()
            networkReconnectMonitor.onOfflineChanged = { [weak self] offline in
                MainActor.assumeIsolated {
                    self?.desktopWindowController?.viewModel.setNetworkOffline(offline)
                }
                self?.menuBarController?.setNetworkOffline(offline)
            }
            networkReconnectMonitor.onReconnectCompleted = { [weak self] outcome, reason in
                MainActor.assumeIsolated {
                    self?.desktopWindowController?.viewModel.applyExternalReconnectResult(outcome, reason: reason)
                }
                self?.menuBarController?.refreshConnection()
            }
            networkReconnectMonitor.start()
        }

        // Phase 1 LOCAL engine handlers live on the authenticated reporting
        // connection. The input preemption tap is created lazily only when an
        // input-capable session opens; observe-only mode never creates it.
        // No permission is requested automatically and absent grants fail closed.
        hostStateReporter.start()

        // 界面验收：打开隧道窗口，渲染成 PNG 后退出（不需要屏幕录制权限）。
        if let index = CommandLine.arguments.firstIndex(of: "--snapshot-tunnel-window"),
           index + 1 < CommandLine.arguments.count {
            let path = CommandLine.arguments[index + 1]
            DispatchQueue.main.asyncAfter(deadline: .now() + 1.2) {
                controller.showStandaloneTunnelWindowForSnapshot()
                DispatchQueue.main.asyncAfter(deadline: .now() + 1.6) {
                    let ok = controller.renderTunnelSnapshot(to: path)
                    FileHandle.standardError.write(Data("tunnel window snapshot: \(ok ? "written" : "failed") \(path)\n".utf8))
                    NSApplication.shared.terminate(nil)
                }
            }
            return
        }
        if CommandLine.arguments.contains("--phase0b-self-synthetic") {
            DispatchQueue.main.asyncAfter(deadline: .now() + 1.0) {
                Self.runSelfSyntheticInjection()
            }
            return
        }
        if CommandLine.arguments.contains("--phase0b-request-permission") {
            DispatchQueue.main.async {
                do {
                    try Phase0BAcceptance.requestComputerPermission(arguments: CommandLine.arguments)
                } catch {
                    FileHandle.standardError.write(Data("CodeBridge permission request: \(error)\n".utf8))
                    NSApplication.shared.terminate(nil)
                }
            }
            return
        }

        if mode.hasComputerHost,
           DesktopPreferences.shared.openMainWindowOnLaunch {
            MainActor.assumeIsolated {
                desktopWindowController?.present(section: .overview)
            }
        }

#if !P27_SYSTEM_QUALIFICATION
        if mode.hasComputerHost,
           ProcessInfo.processInfo.environment["CODEBRIDGE_DISABLE_DAEMON_AUTOSYNC"] != "1" {
            DispatchQueue.global(qos: .utility).async { [weak self] in
                do {
                    if let updated = try DaemonInstaller.shared.reconcileInstalledDaemonIfNeeded() {
                        FileHandle.standardError.write(Data(
                            "CodeBridge: auto-synced external daemon to bundle payload (cdhash=\(updated.cdhash ?? "unknown"))\n".utf8
                        ))
                        DispatchQueue.main.async { [weak self] in
                            MainActor.assumeIsolated {
                                self?.desktopWindowController?.viewModel.refreshOverview()
                                self?.desktopWindowController?.viewModel.refreshActiveSection()
                            }
                            self?.menuBarController?.refreshConnection()
                        }
                    }
                } catch {
                    FileHandle.standardError.write(Data(
                        "CodeBridge: background daemon sync skipped/failed: \(error)\n".utf8
                    ))
                }
            }
        }
#endif
    }

    @MainActor
    @objc func showMainDesktopWindow(_ sender: Any?) {
        desktopWindowController?.present(section: nil)
    }

    @MainActor
    @objc func showDesktopSettings(_ sender: Any?) {
        desktopWindowController?.presentSettings()
    }

    @MainActor
    @objc func checkForUpdates(_ sender: Any?) {
        desktopWindowController?.presentSettings(tab: .about, autoCheckUpdates: true)
    }

    @MainActor
    @objc func selectDesktopSectionFromMenu(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String,
              let section = DesktopSection(rawValue: raw) else { return }
        desktopWindowController?.present(section: section)
    }

    @MainActor
    @objc func openQuickCommandPalette(_ sender: Any?) {
        desktopWindowController?.present(section: nil)
        desktopWindowController?.openCommandPalette()
    }

    @MainActor
    @objc func focusWorkspaceSearch(_ sender: Any?) {
        desktopWindowController?.focusSearch()
    }

    @MainActor
    @objc func refreshActiveWorkspace(_ sender: Any?) {
        desktopWindowController?.refreshActiveSection()
    }

    @MainActor
    @objc func toggleWorkspaceSidebar(_ sender: Any?) {
        desktopWindowController?.toggleSidebar()
    }

    @MainActor
    @objc func openDataDirectory(_ sender: Any?) {
        desktopWindowController?.viewModel.revealInFinder(HostIPCPaths.applicationSupportDirectory)
    }

    @MainActor
    @objc func openLogsDirectory(_ sender: Any?) {
        desktopWindowController?.viewModel.revealInFinder(HostIPCPaths.applicationSupportDirectory + "/logs")
    }

    func applicationWillTerminate(_ notification: Notification) {
        UnattendedPowerManager.shared.stop()
        networkReconnectMonitor.stop()
        approvalMonitor.stop()
        completionMonitor.stop()
        dotMessageMonitor.stop()
        // Close reporting first; EOF suspends the daemon's durable projection.
        // The engine releases held input and drops every session.
        hostStateReporter.stop()
        engine.handleConnectionLoss()
        engine.stopMonitor()
        desktopWindowController?.close()
        menuBarController?.shutdown()
    }

    /// Real AX acceptance must run in a live App with an active NSApplication run loop: AX
    /// messaging replies are delivered through the main run loop, and the previous immediate-exit
    /// probe process could never receive them. This path keeps the App alive long enough to
    /// complete all reads, then terminates.
    private static func runAXBaselineDiagnostic() {
        let arguments = CommandLine.arguments
        let report = AXBaselineDiagnostic.run(observationSeconds: 2)
        if let index = arguments.firstIndex(of: "--output"), index + 1 < arguments.count {
            let encoder = JSONEncoder()
            encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
            if let data = try? encoder.encode(report) {
                try? data.write(to: URL(fileURLWithPath: arguments[index + 1]), options: .atomic)
                FileHandle.standardOutput.write(data)
                FileHandle.standardOutput.write(Data("\n".utf8))
            } else {
                FileHandle.standardError.write(Data("CodeBridge AX diagnostic: report encoding failed\n".utf8))
            }
        } else {
            FileHandle.standardError.write(Data("CodeBridge AX diagnostic: --output missing\n".utf8))
        }
        NSApplication.shared.terminate(nil)
    }

    /// Acceptance-only: injects marker-carrying mouseMoved round trips at the current cursor,
    /// then reports classification evidence. Never remote-callable; debug flag only.
    private static func runSelfSyntheticInjection() {
        let arguments = CommandLine.arguments
        let result = SelfSyntheticInjector.injectRoundTrips(count: 4)
        if let index = arguments.firstIndex(of: "--output"), index + 1 < arguments.count {
            let encoder = JSONEncoder()
            encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
            if let data = try? encoder.encode(result) {
                try? data.write(to: URL(fileURLWithPath: arguments[index + 1]), options: .atomic)
                FileHandle.standardOutput.write(data)
                FileHandle.standardOutput.write(Data("\n".utf8))
            }
        }
        NSApplication.shared.terminate(nil)
    }

    func applicationDidBecomeActive(_ notification: Notification) {
        guard mode.hasComputerHost else { return }
        MainActor.assumeIsolated {
            guard let vm = desktopWindowController?.viewModel else { return }
            vm.refreshNotificationStatus()
            if vm.selectedSection == .permissions {
                vm.refreshPermissions(silent: true)
            }
        }
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        if mode.hasComputerHost {
            DesktopPreferences.applyAppearance(DesktopPreferences.shared.appearanceMode)
            MainActor.assumeIsolated {
                desktopWindowController?.present(section: nil)
            }
            return true
        }
        return false
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        false
    }
}
