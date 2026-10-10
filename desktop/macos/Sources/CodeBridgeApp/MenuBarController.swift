import AppKit
import CodeBridgeIPC

/// Menu-bar UI for the Phase 0 host adapter.
///
/// Deliberately contains **no** Computer Use implementation: no capture, no `CGEvent` injection, no
/// approval flow or injector. It installs the external LaunchAgent, exercises Host IPC
/// and runs acceptance-only permission probes.
final class MenuBarController: NSObject, NSMenuDelegate {
    private let statusItem: NSStatusItem
    private let installer = DaemonInstaller.shared
    private let worker = DispatchQueue(label: "com.codebridge.app.worker", qos: .userInitiated)
    private weak var engine: ComputerEngine?

    // Approvals surface (human-in-the-loop). The list is a read-only pull of
    // runtime.health; the daemon's store stays the single authority.
    private var pendingApprovals: [PendingApproval] = []
    private weak var approvalsMenu: NSMenu?
    private var approvalsUnseen = false
    private var approvalsRefreshInFlight = false

    private var credentials: [CredentialMetadata] = []
    private weak var credentialsMenu: NSMenu?
    private var credentialsRefreshInFlight = false
    private var credentialsError: String?

    /// The engine is optional so diagnostics builds without a Computer engine
    /// still get the menu (emergency stop simply reports no session).
    convenience init(engine: ComputerEngine? = nil) {
        self.init()
        self.engine = engine
    }

    override init() {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        super.init()
        statusItem.button?.title = "CB"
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

    private func alert(title: String, message: String) {
        let alert = NSAlert()
        alert.messageText = title
        alert.informativeText = message
        alert.runModal()
    }

    func shutdown() {
        NSStatusBar.system.removeStatusItem(statusItem)
    }

    func install() {
        NSApp.setActivationPolicy(.accessory)
        refreshStatusItem()
    }

    // MARK: - Menu

    private func buildMenu() -> NSMenu {
        let menu = NSMenu()
        menu.delegate = self

        // Top-level Approvals section: the human-in-the-loop surface. It lists
        // the daemon's pending approvals and lets a human click Approve/Deny;
        // the daemon validates every decision and remains the authority.
        let approvalsItem = NSMenuItem(title: "Approvals", action: nil, keyEquivalent: "")
        let approvals = NSMenu(title: "Approvals")
        approvalsItem.submenu = approvals
        menu.addItem(approvalsItem)
        approvalsMenu = approvals
        rebuildApprovalsMenu()
        menu.addItem(NSMenuItem.separator())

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
        approvalsUnseen = false
        rebuildApprovalsMenu()
        refreshApprovals()
        rebuildCredentialsMenu()
        refreshCredentials()
    }

    /// Marks the approval view stale after a `notify.post` kind=approval
    /// notification. Never opens UI: the section refreshes on the next menu open.
    func markApprovalsUnseen() {
        approvalsUnseen = true
        refreshStatusItem()
    }

    /// Pulls pending approvals on the worker queue and updates the menu in place
    /// when it lands. A pull is already in flight → coalesce.
    private func refreshApprovals() {
        guard !approvalsRefreshInFlight else { return }
        approvalsRefreshInFlight = true
        worker.async { [weak self] in
            let list = DaemonClient.pendingApprovals()
            DispatchQueue.main.async {
                guard let self else { return }
                self.approvalsRefreshInFlight = false
                self.pendingApprovals = list
                self.rebuildApprovalsMenu()
                self.approvalsMenu?.update()
            }
        }
    }

    private func rebuildApprovalsMenu() {
        guard let approvals = approvalsMenu else { return }
        approvals.removeAllItems()
        if pendingApprovals.isEmpty {
            let empty = NSMenuItem(title: "No pending approvals", action: nil, keyEquivalent: "")
            empty.isEnabled = false
            approvals.addItem(empty)
        } else {
            for approval in pendingApprovals {
                let header = NSMenuItem(title: headerText(for: approval), action: nil, keyEquivalent: "")
                header.isEnabled = false
                approvals.addItem(header)

                let approve = NSMenuItem(
                    title: "    Approve…",
                    action: #selector(approvePendingApproval(_:)),
                    keyEquivalent: ""
                )
                approve.target = self
                approve.representedObject = approval.approvalID
                approvals.addItem(approve)

                let deny = NSMenuItem(
                    title: "    Deny",
                    action: #selector(denyPendingApproval(_:)),
                    keyEquivalent: ""
                )
                deny.target = self
                deny.representedObject = approval.approvalID
                approvals.addItem(deny)
            }
        }
        approvals.addItem(NSMenuItem.separator())
        let refresh = NSMenuItem(title: "Refresh", action: #selector(refreshApprovalsAction), keyEquivalent: "")
        refresh.target = self
        approvals.addItem(refresh)
    }

    private func headerText(for approval: PendingApproval) -> String {
        let selector = approval.selector.flatMap { $0.isEmpty ? nil : $0 } ?? "-"
        let expires = approval.expiresAt ?? "-"
        return "\(approval.shortID) · \(approval.verb) · \(selector) · expires \(expires)"
    }

    @objc private func refreshApprovalsAction() {
        approvalsUnseen = false
        refreshApprovals()
    }

    /// Human click: pick a scope, then send the allow decision. The daemon
    /// validates the scope against its policy and remains the authority.
    @objc private func approvePendingApproval(_ sender: NSMenuItem) {
        guard let approvalID = sender.representedObject as? String else { return }
        let picker = NSAlert()
        picker.messageText = "Approve \(String(approvalID.prefix(8)))"
        picker.informativeText = "Choose the grant scope. The daemon validates it and remains the authority."
        picker.addButton(withTitle: "Once")
        picker.addButton(withTitle: "Session")
        picker.addButton(withTitle: "Always")
        picker.addButton(withTitle: "Cancel")
        let scope: ApprovalScope
        switch picker.runModal() {
        case .alertFirstButtonReturn: scope = .once
        case .alertSecondButtonReturn: scope = .session
        case .alertThirdButtonReturn: scope = .always
        default: return
        }
        decide(approvalID: approvalID, decision: .allow, scope: scope)
    }

    @objc private func denyPendingApproval(_ sender: NSMenuItem) {
        guard let approvalID = sender.representedObject as? String else { return }
        decide(approvalID: approvalID, decision: .deny, scope: .once)
    }

    private func decide(approvalID: String, decision: ApprovalDecision, scope: ApprovalScope) {
        worker.async { [weak self] in
            let outcome = DaemonClient.decide(approvalID: approvalID, decision: decision, scope: scope)
            DispatchQueue.main.async {
                guard let self else { return }
                self.present(title: "Approval \(String(approvalID.prefix(8)))", body: outcome.body)
                self.refreshApprovals()
            }
        }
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
        let base = sign == nil ? "CB (unsigned)" : "CB"
        statusItem.button?.title = approvalsUnseen ? base + " •" : base
        var lines: [String] = ["CodeBridge.app pid \(getpid())"]
        if let identity = PeerIdentity.signingIdentity(pid: getpid()) {
            lines.append(identity.description)
        } else {
            lines.append("unsigned: no code-signing identity (TCC evidence blocked)")
        }
        lines.append("external daemon installed: \(installer.isInstalled)")
        lines.append("daemon: \(installer.daemonURL.path)")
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
