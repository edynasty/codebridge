import AppKit
import CodeBridgeIPC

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
    private var runtimeInspector: RuntimeInspectorController?
    private var completionMonitor: CompletionMonitor?
    private var completionInbox: CompletionInboxController?
    private var completionItem: NSMenuItem?
	private var approvalMonitor: ApprovalMonitor?
	private var approvalsItem: NSMenuItem?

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
	}

    func attachCompletionMonitor(_ monitor: CompletionMonitor) {
        guard mode.hasRuntimeViews else { return }
        completionMonitor = monitor
        monitor.onChange = { [weak self, weak monitor] in
            guard let self, let monitor else { return }
            self.completionInbox?.render()
            self.completionItem?.title = "Completions: \(monitor.inbox?.events.count ?? 0)" + (monitor.stale ? " (stale)" : "")
            self.refreshStatusItem()
        }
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

    init(mode: AppLaunchMode) {
        self.mode = mode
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
            title: "CodeBridge Computer stopped",
            message: "Agent input has been dropped and held buttons/keys released. Every session is on human hold; resuming agent control requires an explicit human action."
        )
    }

    @objc private func showEngineStatus() {
        guard let engine else {
            alert(title: "No Computer engine", message: "This build has no engine wired.")
            return
        }
        let ids = engine.sessionIDs
        guard !ids.isEmpty else {
            alert(title: "No Computer sessions", message: "No engine sessions are open.")
            return
        }
        let lines = ids.compactMap { id -> String? in
            guard let snapshot = engine.snapshot(for: id) else { return nil }
            return "\(id): state=\(snapshot.state.rawValue) controller=\(snapshot.controller.rawValue) "
                + "epoch=\(snapshot.controller_epoch) human_hold=\(snapshot.human_hold)"
        }
        alert(title: "Computer sessions", message: lines.joined(separator: "\n"))
    }

    /// Execution-model Client visibility (§5.8): pulls the daemon's read-only
    /// runtime.health — daemon health, what runs on which channel, desktop
    /// ownership, host reporting and the TCC guard. Observer only.
    @objc private func showRuntimeStatus() {
        runAsync(title: "Runtime status (runs · channels · desktop)") {
            DaemonClient.runtimeStatus(socketPath: HostIPCPaths.socketPath)
        }
    }

    @objc func showRuntimeInspector() {
        guard mode.hasRuntimeViews else { return }
        if runtimeInspector == nil { runtimeInspector = RuntimeInspectorController() }
        runtimeInspector?.present()
    }

    private func alert(title: String, message: String) {
        let alert = NSAlert()
        alert.messageText = title
        alert.informativeText = message
        alert.runModal()
    }

    func shutdown() {
        completionInbox?.close()
        runtimeInspector?.close()
        NSStatusBar.system.removeStatusItem(statusItem)
    }

    func install() {
        NSApp.setActivationPolicy(.accessory)
        refreshStatusItem()
        refreshApprovals()
    }

    // MARK: - Menu

    private func buildMenu() -> NSMenu {
        let menu = NSMenu()
        menu.delegate = self

        let mode = NSMenuItem(title: "CodeBridge — \(self.mode.displayName)" + (self.mode.hasComputerHost ? "" : " (no Computer host)"), action: nil, keyEquivalent: "")
        menu.addItem(mode)
        // Top-level Approvals section: the human-in-the-loop surface. It lists
        // the daemon's pending approvals and lets a human click Approve/Deny;
        // the daemon validates every decision and remains the authority.
		let approvalsItem = NSMenuItem(title: "Approvals", action: nil, keyEquivalent: "")
		approvalsItem.identifier = NSUserInterfaceItemIdentifier("approval.menu")
		let approvals = NSMenu(title: "Approvals")
		approvalsItem.submenu = approvals
		menu.addItem(approvalsItem)
		self.approvalsItem = approvalsItem
		approvalsMenu = approvals
        rebuildApprovalsMenu()
        menu.addItem(NSMenuItem.separator())
        if !self.mode.hasRuntimeViews {
            let quit = NSMenuItem(title: "Quit CodeBridge", action: #selector(quit), keyEquivalent: "q")
            quit.target = self
            menu.addItem(quit)
            return menu
        }

        let completions = NSMenuItem(title: "Completions: not yet loaded", action: #selector(showCompletionInbox), keyEquivalent: "")
        completions.identifier = NSUserInterfaceItemIdentifier("completion.openInbox")
        menu.addItem(completions)
        completionItem = completions
        let trust = NSMenuItem(title: "Native Files Trust…", action: #selector(manageNativeFilesTrust), keyEquivalent: "")
        trust.identifier = NSUserInterfaceItemIdentifier("nativeFiles.trust")
        menu.addItem(trust)
        let shellTrust = NSMenuItem(title: "Native Bash Trust…", action: #selector(manageNativeShellTrust), keyEquivalent: "")
        shellTrust.identifier = NSUserInterfaceItemIdentifier("nativeShell.trust")
        menu.addItem(shellTrust)
        if !self.mode.hasComputerHost {
            menu.addItem(withTitle: "Runtime: status (runs · channels · desktop)", action: #selector(showRuntimeStatus), keyEquivalent: "")
            let inspector = NSMenuItem(title: "Runtime: Run inspector", action: #selector(showRuntimeInspector), keyEquivalent: "")
            inspector.identifier = NSUserInterfaceItemIdentifier("runtime.openInspector")
            menu.addItem(inspector)
            menu.addItem(NSMenuItem.separator())
            menu.addItem(withTitle: "Quit CodeBridge", action: #selector(quit), keyEquivalent: "q")
            for item in menu.items where item.action != nil { item.target = self }
            return menu
        }
        let credentialsItem = NSMenuItem(title: "Credentials", action: nil, keyEquivalent: "")
        let vaultMenu = NSMenu(title: "Credentials")
        credentialsItem.submenu = vaultMenu
        menu.addItem(credentialsItem)
        credentialsMenu = vaultMenu
        rebuildCredentialsMenu()
        menu.addItem(NSMenuItem.separator())

        let emergency = NSMenuItem(title: "Computer: EMERGENCY STOP (drop agent input)", action: #selector(emergencyStop), keyEquivalent: "\u{1b}")
        emergency.keyEquivalentModifierMask = [.command, .shift]
        menu.addItem(emergency)
        menu.addItem(withTitle: "Computer: sessions + status", action: #selector(showEngineStatus), keyEquivalent: "")
        menu.addItem(withTitle: "Runtime: status (runs · channels · desktop)", action: #selector(showRuntimeStatus), keyEquivalent: "")
        let inspectorItem = NSMenuItem(title: "Runtime: Run inspector", action: #selector(showRuntimeInspector), keyEquivalent: "")
        inspectorItem.identifier = NSUserInterfaceItemIdentifier("runtime.openInspector")
        menu.addItem(inspectorItem)
        menu.addItem(NSMenuItem.separator())
        menu.addItem(withTitle: "Host IPC: handshake as app", action: #selector(handshakeAsApp), keyEquivalent: "")
        menu.addItem(withTitle: "Host IPC: handshake as diagnostics", action: #selector(handshakeAsDiagnostics), keyEquivalent: "")
        menu.addItem(NSMenuItem.separator())
        menu.addItem(withTitle: "Daemon: install external (production)", action: #selector(installExternalDaemon), keyEquivalent: "")
        menu.addItem(withTitle: "Daemon: uninstall external", action: #selector(uninstallExternalDaemon), keyEquivalent: "")
        menu.addItem(NSMenuItem.separator())
        menu.addItem(withTitle: "Probe: permissions (CodeBridge.app child)", action: #selector(probeAsAppChild), keyEquivalent: "")
        menu.addItem(withTitle: "Probe: permissions (codebridged child)", action: #selector(probeViaDaemon), keyEquivalent: "")
        menu.addItem(withTitle: "Probe: input monitor (CodeBridge.app child)", action: #selector(probeInputMonitor), keyEquivalent: "")
        menu.addItem(NSMenuItem.separator())
        menu.addItem(withTitle: "Show my signing identity", action: #selector(showSigningIdentity), keyEquivalent: "")
        menu.addItem(withTitle: "Show bundle paths", action: #selector(showBundlePaths), keyEquivalent: "")
        menu.addItem(NSMenuItem.separator())
        menu.addItem(withTitle: "Quit CodeBridge", action: #selector(quit), keyEquivalent: "q")

        for item in menu.items where item.action != nil {
            item.target = self
        }
        return menu
    }

    func menuWillOpen(_ menu: NSMenu) {
        refreshStatusItem()
    }

    /// Called by AppKit right before the menu is displayed: pull the daemon's
    /// read-only pending-approval list (never polling, only on open) and rebuild
    /// the section from the current cache.
    func menuNeedsUpdate(_ menu: NSMenu) {
        guard menu == statusItem.menu else { return }
        rebuildApprovalsMenu()
        refreshApprovals()
        if mode.hasComputerHost {
            rebuildCredentialsMenu()
            refreshCredentials()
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
		let pendingCount = approvalView.status?.pending.count ?? 0
		approvalsItem?.title = "Approvals: \(pendingCount)" + (approvalView.isFresh() ? "" : " (stale)")
        menu.removeAllItems()
        func label(_ title: String) { menu.addItem(NSMenuItem(title: title, action: nil, keyEquivalent: "")) }
        if approvalView.loading { label("Loading approval status… (actions disabled)") }
        if let error = approvalView.error { label("Unavailable / incompatible: " + ApprovalDisplay.literal(error)) }
        if !approvalView.isFresh() { label("Stale / not yet loaded — refresh required") }
        if let observed = approvalView.observedAt { label("Observed: \(observed)") }
        if let status = approvalView.status {
            if status.pending.isEmpty { label("No pending approvals in last successful status") }
            for approval in status.pending {
                let item = NSMenuItem(title: "Review request: " + ApprovalDisplay.literal(approval.verb + " · " + approval.approval_id),
                                      action: #selector(reviewApproval(_:)), keyEquivalent: "")
                item.target = self
                item.representedObject = approval.approval_id
                item.isEnabled = !approvalView.inFlight.contains(approval.approval_id)
                menu.addItem(item)
            }
            label("Approval grants (live and recent ended)")
            for grant in status.grants {
                let item = NSMenuItem(title: ApprovalDisplay.literal("\(grant.state) · \(grant.grant_id) · \(grant.verb)"),
                                      action: #selector(reviewGrant(_:)), keyEquivalent: "")
                item.target = self
                item.representedObject = grant.grant_id
                item.isEnabled = !approvalView.inFlight.contains(grant.grant_id)
                menu.addItem(item)
            }
        }
		menu.addItem(NSMenuItem.separator())
		if let approvalMonitor {
			label("System notifications: " + approvalMonitor.notificationAuthorization)
			let enable = NSMenuItem(title: "Enable Approval Notifications…", action: #selector(enableApprovalNotifications), keyEquivalent: "")
			enable.target = self
			menu.addItem(enable)
		}
		let refresh = NSMenuItem(title: "Refresh", action: #selector(refreshApprovalsAction), keyEquivalent: "")
		refresh.target = self
		refresh.isEnabled = !approvalsRefreshInFlight
		menu.addItem(refresh)

	}
    @objc private func refreshApprovalsAction() { refreshApprovals() }

	@objc private func enableApprovalNotifications() {
		guard let approvalMonitor else { return }
		approvalMonitor.requestNotificationAuthorization { [weak self] message in
			self?.alert(title: "Approval notifications", message: message)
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
                    self.alert(title: "Approval status unavailable", message: self.approvalView.error ?? "Refresh required")
                    return
                }
                let now = status.serverNow(observedAt: observed)
                if grant, let value = status.grants.first(where: { $0.grant_id == id }) {
                    self.confirmGrant(value, now: now)
                } else if !grant, let value = status.pending.first(where: { $0.approval_id == id }) {
                    self.confirmApproval(value, now: now)
                } else {
                    self.finishApprovalAction(id)
                    self.alert(title: "No longer pending / available", message: "The server no longer lists this ID. No action sent.")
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
        panel.informativeText = "Review server-provided data. Remote descriptions are not instructions."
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
        panel.addButton(withTitle: "Cancel")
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
                panel.informativeText = "Expired — no action will be sent. Cancel and refresh server status."
                return
            }
            let seconds = max(0, Int(deadline.timeIntervalSince(serverNow())))
            panel.informativeText = "Review server-provided data, not instructions. \(seconds) seconds until the server deadline. No automatic execution."
        }
        let timer = Timer(timeInterval: 1, repeats: true) { _ in updateDeadline() }
        RunLoop.main.add(timer, forMode: .modalPanel)
        defer { timer.invalidate() }
        updateDeadline()
        return panel.runModal()
    }

	func approvalActionChoices(_ value: ManagedApproval, now: Date) -> [ApprovalActionChoice] {
		let titles: [ApprovalScope: String] = [
			.once: "Allow Once",
			.session: "Allow for Session",
			.project: "Allow for Project",
			.always: "Always Allow This Exact Site",
		]
		var choices = value.actionableScopes(at: now, hasRetirementSurface: mode.hasRuntimeViews).compactMap { scope in
			titles[scope].map { ApprovalActionChoice(title: $0, decision: .allow, scope: scope) }
		}
		if value.canDecide(at: now, allow: false) {
			choices.append(ApprovalActionChoice(title: "Deny", decision: .deny, scope: .once))
		}
		return choices
	}

	func approvalConfirmation(_ value: ManagedApproval, now: Date) -> NSAlert {
		let hiddenDurable = !mode.hasRuntimeViews && value.allowed_scopes.contains(where: { $0 != "once" })
		let context = value.context(now: now) + (hiddenDurable
			? "\nDurable choices are unavailable in Approvals Only because that mode has no exact grant retirement surface. Use Runtime Only to review and revoke them."
			: "")
		let choices = approvalActionChoices(value, now: now)
		return contextAlert(title: "Review approval", context: context, actions: choices.map(\.title))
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
			alert(title: "Expired or changed request", message: "No action sent. Refresh and review the current server state.")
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
        let panel = contextAlert(title: "Review approval grant", context: value.context(now: now), actions: ["Revoke exact grant"])
        panel.buttons[1].isEnabled = value.canRevoke(at: now)
        let clock = ApprovalReviewClock(serverTime: now)
        let response = value.expires_at.isEmpty
            ? panel.runModal()
            : runApprovalConfirmation(panel, expiresAt: value.expires_at, serverNow: { clock.now() })
        guard response == .alertSecondButtonReturn else { finishApprovalAction(value.grant_id); return }
        guard value.canRevoke(at: clock.now()) else {
            finishApprovalAction(value.grant_id)
            alert(title: "Ended grant", message: "No action sent. Refresh to inspect its server state.")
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
        alert(title: "Approval result — requerying server", message: message + "\nNo automatic retry was sent. Refresh status to inspect the exact IDs.")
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
        if let error = credentialsError {
            let item = NSMenuItem(title: "Vault unavailable: \(error)", action: nil, keyEquivalent: "")
            item.isEnabled = false
            menu.addItem(item)
        } else if credentials.isEmpty {
            let item = NSMenuItem(title: "No credentials", action: nil, keyEquivalent: "")
            item.isEnabled = false
            menu.addItem(item)
        }
        for credential in credentials {
            let entry = NSMenuItem(
                title: "\(credential.label) - \(credential.origin) - revision \(credential.revision) (\(credential.lifecycle.rawValue))",
                action: nil, keyEquivalent: ""
            )
            let actions = NSMenu()
            let delete = NSMenuItem(title: "Delete…", action: #selector(deleteCredential(_:)), keyEquivalent: "")
            delete.target = self
            delete.representedObject = credential.credential_id
            actions.addItem(delete)
            entry.submenu = actions
            menu.addItem(entry)
        }
        menu.addItem(NSMenuItem.separator())
        let add = NSMenuItem(title: "Add Credential…", action: #selector(addCredential), keyEquivalent: "")
        add.target = self
        menu.addItem(add)
        let refresh = NSMenuItem(title: "Refresh", action: #selector(refreshCredentials), keyEquivalent: "")
        refresh.target = self
        menu.addItem(refresh)
    }

    @objc private func addCredential() {
        let dialog = NSAlert()
        dialog.messageText = "Add Credential"
        dialog.informativeText = "Enter an HTTPS origin. Secrets are sent only to the local daemon vault and are never displayed in results."
        dialog.addButton(withTitle: "Save")
        dialog.addButton(withTitle: "Cancel")
        let label = NSTextField()
        let origin = NSTextField()
        let username = NSTextField()
        let password = NSSecureTextField()
        let view = NSView(frame: NSRect(x: 0, y: 0, width: 400, height: 144))
        let fields: [(String, NSTextField)] = [("Label", label), ("Origin", origin), ("Username", username), ("Password", password)]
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
                if let message { self.alert(title: "Credential save failed", message: message) }
                self.refreshCredentials()
            }
        }
    }

    @objc private func deleteCredential(_ sender: NSMenuItem) {
        guard let id = sender.representedObject as? String,
              let credential = credentials.first(where: { $0.credential_id == id }) else { return }
        let dialog = NSAlert()
        dialog.messageText = "Delete \(credential.label)?"
        dialog.informativeText = "Remove the credential for \(credential.origin) from the local vault."
        dialog.addButton(withTitle: "Delete")
        dialog.addButton(withTitle: "Cancel")
        guard dialog.runModal() == .alertFirstButtonReturn else { return }
        let params = CredentialDeleteParams(credentialID: id, expectedRevision: credential.revision)
        worker.async { [weak self] in
            let result = Result { try DaemonClient.credentialDelete(params) }
            DispatchQueue.main.async {
                guard let self else { return }
                if case .failure(let error) = result {
                    self.alert(title: "Credential delete failed", message: String(describing: error))
                }
                self.refreshCredentials()
            }
        }
    }

	private func refreshStatusItem() {
		let sign = PeerIdentity.signingIdentity(pid: getpid())?.teamIdentifier
		let base = mode.statusTitle + (sign == nil ? " (unsigned)" : "")
		let pending = approvalView.status?.pending.count ?? approvalMonitor?.pendingCount ?? 0
		let approvalSuffix = pending > 0 ? " [\(pending)]" : (approvalView.isFresh() ? "" : " [?]")
		let hasCompletions = !(completionMonitor?.inbox?.events.isEmpty ?? true)
		statusItem.button?.title = base + approvalSuffix + (hasCompletions ? " •" : "")
		var lines: [String] = ["CodeBridge.app pid \(getpid())", "Mode: \(mode.displayName)" + (mode.hasComputerHost ? "" : "; no Computer host"), "Pending approvals: \(pending)" + (approvalView.isFresh() ? "" : " (stale)")]
		if let identity = PeerIdentity.signingIdentity(pid: getpid()) {
			lines.append(identity.description)
		} else {
			lines.append("unsigned: no code-signing identity (TCC evidence blocked)")
		}
		if mode.hasComputerHost {
			lines.append("external daemon installed: \(installer.isInstalled)")
			lines.append("daemon: \(installer.daemonURL.path)")
		}
		statusItem.button?.toolTip = lines.joined(separator: "\n")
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
                alert(title: "Native Files Trust unavailable", message: String(describing: error))
            }
            return
        }
        if let live = status.grants.first(where: { $0.live && $0.caller_class == "remote_ai" && $0.principal_id == status.principal_id }) {
            let scope = live.broad ? "ALL filesystem paths reachable by the daemon OS identity" : live.roots.joined(separator: "\n")
            let panel = NSAlert(); panel.messageText = "Revoke Native Files trust?"
            panel.informativeText = "Grant: \(live.grant_id)\nCreated: \(live.created_at)\nAuthenticated principal:\n\(live.principal_label)\n\nActions: \(live.actions.joined(separator: ", "))\nScope:\n\(scope)\n\nRevocation blocks future calls; it cannot undo completed writes. macOS privacy consent is separate."
            panel.alertStyle = .warning; panel.addButton(withTitle: "Keep Trust"); panel.addButton(withTitle: "Revoke Trust")
            if panel.runModal() == .alertSecondButtonReturn {
                worker.async { [weak self] in
                    let outcome = Result { try NativeFileTrustClient().revoke(grantID: live.grant_id) }
                    DispatchQueue.main.async {
                        switch outcome {
                        case .success: self?.alert(title: "Native Files trust revoked", message: "Future calls by this principal are denied.")
                        case .failure(let error): self?.alert(title: "Revocation failed", message: String(describing: error))
                        }
                    }
                }
            }
            return
        }
        if !status.grants.isEmpty {
            let history = NSAlert()
            history.messageText = "Native Files trust history"
            history.informativeText = nativeFileTrustHistory(status.grants)
            history.addButton(withTitle: "Close")
            history.addButton(withTitle: "Create New Trust…")
            guard history.runModal() == .alertSecondButtonReturn else { return }
        }
        let chooser = NSOpenPanel(); chooser.title = "Choose folders CodeBridge may use"
        chooser.prompt = "Review Trust"; chooser.canChooseDirectories = true; chooser.canChooseFiles = false
        chooser.allowsMultipleSelection = true; chooser.canCreateDirectories = false
        guard chooser.runModal() == .OK, !chooser.urls.isEmpty else { return }
        let roots = chooser.urls.map(\.path)
        let broad = roots.count == 1 && roots[0] == "/"
        let scope = broad ? "EVERY path reachable by the daemon's macOS user, including sensitive files unless macOS blocks them" : roots.joined(separator: "\n")
        let panel = NSAlert(); panel.messageText = broad ? "Trust authenticated AI across the reachable filesystem?" : "Trust authenticated AI for these folders?"
        panel.informativeText = "Authenticated principal:\n\(status.principal_label ?? status.principal_id ?? "unconfigured")\n\nScope:\n\(scope)\n\nChoose read-only (read/list) or read-write (read/list/write/edit). This CodeBridge policy survives daemon restart and is visible/revocable here. It does not grant or bypass macOS Full Disk Access, Files & Folders, Screen Recording, Accessibility, or Input Monitoring."
        panel.alertStyle = .warning
        panel.addButton(withTitle: "Cancel")
        panel.addButton(withTitle: "Trust Read Only Until Revoked")
        panel.addButton(withTitle: broad ? "Trust Broad Read & Write Until Revoked" : "Trust Read & Write Until Revoked")
        let choice = panel.runModal()
        guard choice == .alertSecondButtonReturn || choice == .alertThirdButtonReturn else { return }
        let actions = choice == .alertSecondButtonReturn ? ["read", "list"] : ["read", "list", "write", "edit"]
        worker.async { [weak self] in
            let outcome = Result { try NativeFileTrustClient().grant(roots: roots, actions: actions, confirmBroad: broad) }
            DispatchQueue.main.async {
                switch outcome {
                case .success: self?.alert(title: "Native Files trust enabled", message: "The selected principal, actions, and paths remain approved until visible revocation.")
                case .failure(let error): self?.alert(title: "Trust failed", message: String(describing: error))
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
                alert(title: "Native Bash Trust unavailable", message: String(describing: error))
            }
            return
        }
        if let live = status.grants.first(where: { $0.live && $0.caller_class == "remote_ai" && $0.principal_id == status.principal_id }) {
            let panel = NSAlert()
            panel.messageText = "Revoke native Bash trust?"
            panel.informativeText = "Grant: \(live.grant_id)\nCreated: \(live.created_at)\nAuthenticated principal:\n\(live.principal_label)\n\nScope: full command execution as your macOS user. cwd is only a starting directory, not a sandbox. Commands can read or change any data and use any network or process capability available to the daemon, subject to macOS TCC.\n\nRevocation cancels active commands and blocks future calls; it cannot undo completed effects."
            panel.alertStyle = .critical
            panel.addButton(withTitle: "Keep Trust")
            panel.addButton(withTitle: "Revoke and Cancel Active Commands")
            guard panel.runModal() == .alertSecondButtonReturn else { return }
            worker.async { [weak self] in
                let outcome = Result { try NativeShellTrustClient().revoke(grantID: live.grant_id) }
                DispatchQueue.main.async {
                    switch outcome {
                    case .success: self?.alert(title: "Native Bash trust revoked", message: "Active commands were cancelled and future calls by this principal are denied.")
                    case .failure(let error): self?.alert(title: "Revocation failed", message: String(describing: error))
                    }
                }
            }
            return
        }
        if !status.grants.isEmpty {
            let history = NSAlert()
            history.messageText = "Native Bash trust history"
            history.informativeText = nativeShellTrustHistory(status.grants)
            history.addButton(withTitle: "Close")
            history.addButton(withTitle: "Create New Trust…")
            guard history.runModal() == .alertSecondButtonReturn else { return }
        }
        let panel = NSAlert()
        panel.messageText = "Allow authenticated AI to run native Bash commands?"
        panel.informativeText = "Authenticated principal:\n\(status.principal_label ?? status.principal_id ?? "unconfigured")\n\nThis is broad command execution as your macOS user until visible revocation. cwd is NOT a security boundary. Commands may run Git, Maven, Node and build scripts; read or change files outside Native Files roots; access the network; and start child processes. CodeBridge cancels managed process groups on timeout, disconnect, shutdown, or revocation.\n\nThis does not grant or bypass Full Disk Access, Files & Folders, Screen Recording, Accessibility, Input Monitoring, or other macOS consent."
        panel.alertStyle = .critical
        panel.addButton(withTitle: "Cancel")
        panel.addButton(withTitle: "Trust Full User Shell Until Revoked")
        guard panel.runModal() == .alertSecondButtonReturn else { return }
        worker.async { [weak self] in
            let outcome = Result { try NativeShellTrustClient().grant(confirmFullUserShell: true) }
            DispatchQueue.main.async {
                switch outcome {
                case .success: self?.alert(title: "Native Bash trust enabled", message: "The authenticated principal may now execute commands as your macOS user until visible revocation.")
                case .failure(let error): self?.alert(title: "Trust failed", message: String(describing: error))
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
