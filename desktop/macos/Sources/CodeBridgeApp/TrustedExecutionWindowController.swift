import AppKit
import CodeBridgeIPC

final class TrustedExecutionWindowController: NSWindowController, NSTableViewDataSource, NSTableViewDelegate {
    private let fetchStatus: () throws -> TrustedExecutionStatus
    private let fetchProjects: () throws -> [ProjectRecord]
    private let applyPolicy: (TrustedExecutionConfiguration) throws -> TrustedExecutionStatus
    private let revokePolicy: () throws -> TrustedExecutionStatus
    private let worker = DispatchQueue(label: "com.codebridge.app.trusted-execution", qos: .userInitiated)

    private(set) var status: TrustedExecutionStatus?
    private(set) var projects: [ProjectRecord] = []
    private var selectedProjects = Set<String>()
    private var loading = false

    let mode = NSPopUpButton()
    let projectTable = NSTableView()
    let fileAccess = NSPopUpButton()
    let shell = NSButton(checkboxWithTitle: "", target: nil, action: nil)
    let network = NSButton(checkboxWithTitle: "", target: nil, action: nil)
    let agent = NSButton(checkboxWithTitle: "", target: nil, action: nil)
    let provider = NSTextField(string: "codex")
    let model = NSTextField(string: "")
    let maxConcurrent = NSStepper()
    let concurrencyLabel = NSTextField(labelWithString: "1")
    let browser = NSButton(checkboxWithTitle: "", target: nil, action: nil)
    let browserSites = NSTextField(string: "")
    let namedProfiles = NSTextField(string: "")
    let computerObserve = NSButton(checkboxWithTitle: "", target: nil, action: nil)
    let computerInput = NSButton(checkboxWithTitle: "", target: nil, action: nil)
    let expiry = NSPopUpButton()
    let stateLabel = NSTextField(wrappingLabelWithString: "")
    let applyButton = NSButton(title: "", target: nil, action: nil)
    let revokeButton = NSButton(title: "", target: nil, action: nil)
    let spinner = NSProgressIndicator()
    var onChange: ((TrustedExecutionStatus) -> Void)?

    init(fetchStatus: @escaping () throws -> TrustedExecutionStatus = { try TrustedExecutionClient().status() },
         fetchProjects: @escaping () throws -> [ProjectRecord] = { try ProjectManagementClient().projects() },
         applyPolicy: @escaping (TrustedExecutionConfiguration) throws -> TrustedExecutionStatus = { try TrustedExecutionClient().apply($0) },
         revokePolicy: @escaping () throws -> TrustedExecutionStatus = { try TrustedExecutionClient().revoke() }) {
        self.fetchStatus = fetchStatus; self.fetchProjects = fetchProjects; self.applyPolicy = applyPolicy; self.revokePolicy = revokePolicy
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 780, height: 780),
                              styleMask: [.titled, .closable, .resizable], backing: .buffered, defer: false)
        window.title = L10n.text("trusted.window.title", fallback: "Trusted Execution")
        window.isReleasedWhenClosed = false
        super.init(window: window)
        build()
    }

    required init?(coder: NSCoder) { nil }

    func present() {
        showWindow(nil); window?.center(); window?.makeKeyAndOrderFront(nil); NSApp.activate(ignoringOtherApps: true)
        reload()
    }

    private func build() {
        guard let window else { return }
        let root = NSStackView(); root.orientation = .vertical; root.alignment = .leading; root.spacing = 10; root.translatesAutoresizingMaskIntoConstraints = false
        let title = NSTextField(labelWithString: L10n.text("trusted.heading", fallback: "Trusted unattended execution"))
        title.font = .systemFont(ofSize: 20, weight: .semibold)
        root.addArrangedSubview(title)
        let explanation = NSTextField(wrappingLabelWithString: L10n.text("trusted.explanation", fallback: "Authorize exact projects and capability ceilings. Explicit deny rules, credential approval, Native Computer trust, macOS privacy controls, human takeover, and emergency stop remain independent."))
        explanation.textColor = .secondaryLabelColor; explanation.maximumNumberOfLines = 4
        root.addArrangedSubview(explanation); root.addArrangedSubview(stateLabel)

        mode.addItems(withTitles: [L10n.text("trusted.mode.interactive", fallback: "Interactive"), L10n.text("trusted.mode.trusted", fallback: "Trusted Unattended"), L10n.text("trusted.mode.restricted", fallback: "Restricted Unattended")])
        mode.target = self; mode.action = #selector(modeChanged)
        root.addArrangedSubview(row(L10n.text("trusted.mode", fallback: "Mode"), mode))

        let projectHeading = NSTextField(labelWithString: L10n.text("trusted.projects", fallback: "Trusted projects"))
        projectHeading.font = .systemFont(ofSize: 14, weight: .semibold); root.addArrangedSubview(projectHeading)
        let column = NSTableColumn(identifier: .init("project")); column.title = L10n.text("trusted.projects.column", fallback: "Project"); column.width = 680; projectTable.addTableColumn(column)
        projectTable.headerView = NSTableHeaderView(); projectTable.delegate = self; projectTable.dataSource = self
        projectTable.allowsMultipleSelection = true; projectTable.target = self; projectTable.action = #selector(projectSelectionChanged)
        let projectScroll = NSScrollView(); projectScroll.documentView = projectTable; projectScroll.hasVerticalScroller = true; projectScroll.borderType = .bezelBorder
        projectScroll.heightAnchor.constraint(equalToConstant: 120).isActive = true; projectScroll.widthAnchor.constraint(equalToConstant: 720).isActive = true
        root.addArrangedSubview(projectScroll)

        fileAccess.addItems(withTitles: [L10n.text("trusted.file_access.none", fallback: "No file access"), L10n.text("trusted.file_access.read", fallback: "Read only"), L10n.text("trusted.file_access.write", fallback: "Workspace write")])
        fileAccess.target = self; fileAccess.action = #selector(configurationChanged)
        root.addArrangedSubview(row(L10n.text("trusted.file_access", fallback: "Project files"), fileAccess))
        shell.title = L10n.text("trusted.shell", fallback: "Allow project-scoped build and test commands")
        network.title = L10n.text("trusted.network", fallback: "Allow network access from project commands")
        agent.title = L10n.text("trusted.agent", fallback: "Allow Agent runs")
        browser.title = L10n.text("trusted.browser", fallback: "Allow managed Browser")
        computerObserve.title = L10n.text("trusted.observe", fallback: "Allow desktop observation (also requires Desktop Access and macOS Screen Recording)")
        computerInput.title = L10n.text("trusted.input", fallback: "Allow desktop input (also requires input trust and macOS permissions)")
        [shell, network, agent, browser, computerObserve, computerInput].forEach { $0.target = self; $0.action = #selector(configurationChanged); root.addArrangedSubview($0) }
        root.addArrangedSubview(row(L10n.text("trusted.provider", fallback: "Agent provider"), provider)); root.addArrangedSubview(row(L10n.text("trusted.model", fallback: "Allowed model (blank = provider default)"), model))
        maxConcurrent.minValue = 1; maxConcurrent.maxValue = 8; maxConcurrent.increment = 1; maxConcurrent.integerValue = 1
        maxConcurrent.target = self; maxConcurrent.action = #selector(concurrencyChanged)
        root.addArrangedSubview(row(L10n.text("trusted.concurrency", fallback: "Maximum concurrent Agent runs"), NSStackView(views: [maxConcurrent, concurrencyLabel])))
        browserSites.placeholderString = "https://example.com:443, https://docs.example.com:443"
        namedProfiles.placeholderString = "bpr_…"
        root.addArrangedSubview(row(L10n.text("trusted.sites", fallback: "Allowed Browser sites"), browserSites)); root.addArrangedSubview(row(L10n.text("trusted.profiles", fallback: "Allowed named profiles"), namedProfiles))

        expiry.addItems(withTitles: [L10n.text("trusted.expiry.never", fallback: "Until revoked"), L10n.text("trusted.expiry.hour", fallback: "1 hour"), L10n.text("trusted.expiry.hours8", fallback: "8 hours"), L10n.text("trusted.expiry.hours24", fallback: "24 hours")])
        root.addArrangedSubview(row(L10n.text("trusted.expiry", fallback: "Expires"), expiry))
        spinner.style = .spinning; spinner.controlSize = .small; spinner.isDisplayedWhenStopped = false
        applyButton.title = L10n.text("trusted.apply", fallback: "Save Trusted Execution")
        revokeButton.title = L10n.text("trusted.revoke", fallback: "Emergency Revoke")
        applyButton.target = self; applyButton.action = #selector(applyAction); applyButton.keyEquivalent = "\r"
        revokeButton.target = self; revokeButton.action = #selector(revokeAction); revokeButton.hasDestructiveAction = true
        let buttons = NSStackView(views: [spinner, revokeButton, applyButton]); buttons.orientation = .horizontal; buttons.spacing = 8
        root.addArrangedSubview(buttons)

        window.contentView = NSView(); window.contentView?.addSubview(root)
        NSLayoutConstraint.activate([
            root.leadingAnchor.constraint(equalTo: window.contentView!.leadingAnchor, constant: 28),
            root.trailingAnchor.constraint(equalTo: window.contentView!.trailingAnchor, constant: -28),
            root.topAnchor.constraint(equalTo: window.contentView!.topAnchor, constant: 24),
            root.bottomAnchor.constraint(lessThanOrEqualTo: window.contentView!.bottomAnchor, constant: -24),
            explanation.widthAnchor.constraint(equalToConstant: 720), stateLabel.widthAnchor.constraint(equalToConstant: 720),
        ])
        updateControls()
    }

    private func row(_ title: String, _ control: NSView) -> NSView {
        let label = NSTextField(labelWithString: title); label.alignment = .right; label.widthAnchor.constraint(equalToConstant: 210).isActive = true
        control.widthAnchor.constraint(greaterThanOrEqualToConstant: 420).isActive = true
        let row = NSStackView(views: [label, control]); row.orientation = .horizontal; row.alignment = .centerY; row.spacing = 12
        return row
    }

    func numberOfRows(in tableView: NSTableView) -> Int { projects.count }
    func tableView(_ tableView: NSTableView, viewFor tableColumn: NSTableColumn?, row: Int) -> NSView? {
        let project = projects[row]
        let path = project.roots.first?.path ?? "Unavailable"
        return NSTextField(labelWithString: "\(project.name) — \(path)")
    }

    @objc private func projectSelectionChanged() {
        selectedProjects = Set(projectTable.selectedRowIndexes.compactMap { projects.indices.contains($0) ? projects[$0].project_id : nil })
        updateControls()
    }
    @objc private func modeChanged() {
        if selectedMode == .restrictedUnattended { fileAccess.selectItem(at: 1); shell.state = .off; network.state = .off; computerInput.state = .off }
        if selectedMode == .interactive { fileAccess.selectItem(at: 0); shell.state = .off; network.state = .off; agent.state = .off; browser.state = .off; computerObserve.state = .off; computerInput.state = .off }
        updateControls()
    }
    @objc private func configurationChanged() { updateControls() }
    @objc private func concurrencyChanged() { concurrencyLabel.stringValue = "\(maxConcurrent.integerValue)" }

    private var selectedMode: TrustedExecutionMode {
        switch mode.indexOfSelectedItem { case 1: return .trustedUnattended; case 2: return .restrictedUnattended; default: return .interactive }
    }
    private var selectedFileAccess: String { ["none", "read_only", "workspace_write"][max(0, fileAccess.indexOfSelectedItem)] }
    private func csv(_ field: NSTextField) -> [String] { field.stringValue.split(separator: ",").map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty } }
    private func expiryDate() -> Date? {
        let hours = [0, 1, 8, 24][max(0, expiry.indexOfSelectedItem)]
        return hours == 0 ? nil : Date().addingTimeInterval(TimeInterval(hours * 3600))
    }

    private func updateControls() {
        let unattended = selectedMode != .interactive
        let restricted = selectedMode == .restrictedUnattended
        projectTable.isEnabled = unattended && !loading; fileAccess.isEnabled = unattended && !loading
        shell.isEnabled = unattended && !restricted && selectedFileAccess == "workspace_write" && !loading
        network.isEnabled = shell.state == .on && shell.isEnabled
        agent.isEnabled = unattended && !loading; provider.isEnabled = agent.state == .on && agent.isEnabled; model.isEnabled = provider.isEnabled; maxConcurrent.isEnabled = provider.isEnabled
        browser.isEnabled = unattended && !loading; browserSites.isEnabled = browser.state == .on && browser.isEnabled; namedProfiles.isEnabled = browserSites.isEnabled
        computerObserve.isEnabled = unattended && !loading; computerInput.isEnabled = computerObserve.state == .on && !restricted && !loading
        applyButton.isEnabled = !loading && (selectedMode == .interactive || (!selectedProjects.isEmpty && selectedFileAccess != "none"))
        revokeButton.isEnabled = !loading && status?.policy != nil
        mode.isEnabled = !loading; expiry.isEnabled = unattended && !loading
    }

    private func setBusy(_ busy: Bool) { loading = busy; busy ? spinner.startAnimation(nil) : spinner.stopAnimation(nil); updateControls() }

    private func reload() {
        setBusy(true); stateLabel.stringValue = L10n.text("trusted.loading", fallback: "Loading trusted execution state…")
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { (try self.fetchStatus(), try self.fetchProjects()) }
            DispatchQueue.main.async {
                self.setBusy(false)
                switch result {
                case .success(let (status, projects)):
                    self.status = status; self.projects = projects; self.projectTable.reloadData(); self.load(status)
                case .failure(let error): self.stateLabel.stringValue = L10n.format("trusted.unavailable", fallback: "Trusted execution is unavailable: %@", String(describing: error))
                }
            }
        }
    }

    private func load(_ status: TrustedExecutionStatus) {
        stateLabel.stringValue = status.policy.map { L10n.format("trusted.active", fallback: "Active: %@, revision %lld, principal %@", $0.mode.rawValue, $0.revision, $0.principal_label) } ?? L10n.text("trusted.inactive", fallback: "Interactive approvals only; no unattended policy is active.")
        guard let policy = status.policy else { mode.selectItem(at: 0); selectedProjects = []; projectTable.deselectAll(nil); updateControls(); return }
        mode.selectItem(at: policy.mode == .trustedUnattended ? 1 : policy.mode == .restrictedUnattended ? 2 : 0)
        selectedProjects = Set(policy.project_ids)
        projectTable.selectRowIndexes(IndexSet(projects.enumerated().compactMap { selectedProjects.contains($0.element.project_id) ? $0.offset : nil }), byExtendingSelection: false)
        fileAccess.selectItem(at: policy.file_access == "workspace_write" ? 2 : policy.file_access == "read_only" ? 1 : 0)
        shell.state = policy.shell_enabled ? .on : .off; network.state = policy.shell_network ? .on : .off
        agent.state = policy.agent_enabled ? .on : .off; provider.stringValue = policy.agent_providers.joined(separator: ", "); model.stringValue = policy.agent_models.joined(separator: ", ")
        maxConcurrent.integerValue = policy.agent_max_concurrent; concurrencyLabel.stringValue = "\(policy.agent_max_concurrent)"
        browser.state = policy.browser_enabled ? .on : .off; browserSites.stringValue = policy.browser_sites.joined(separator: ", "); namedProfiles.stringValue = policy.browser_profile_ids.joined(separator: ", ")
        computerObserve.state = policy.computer_observe ? .on : .off; computerInput.state = policy.computer_input ? .on : .off
        updateControls()
    }

    @objc private func applyAction() {
        let selected = selectedMode
        let configuration = TrustedExecutionConfiguration(
            mode: selected, projectIDs: selected == .interactive ? [] : Array(selectedProjects).sorted(), fileAccess: selected == .interactive ? "none" : selectedFileAccess,
            shellEnabled: selected == .trustedUnattended && shell.state == .on, shellNetwork: selected == .trustedUnattended && shell.state == .on && network.state == .on,
            agentEnabled: selected != .interactive && agent.state == .on, agentProviders: csv(provider), agentModels: csv(model),
            agentAutonomy: selected == .trustedUnattended && selectedFileAccess == "workspace_write" ? "workspace-write" : "read-only",
            agentMaxTimeoutSeconds: 3600, agentMaxConcurrent: maxConcurrent.integerValue,
            browserEnabled: selected != .interactive && browser.state == .on, browserEphemeral: selected != .interactive && browser.state == .on,
            browserSites: csv(browserSites), browserProfileIDs: csv(namedProfiles),
            computerObserve: selected != .interactive && computerObserve.state == .on,
            computerInput: selected == .trustedUnattended && computerInput.state == .on, expiresAt: expiryDate())
        mutate { try self.applyPolicy(configuration) }
    }

    @objc private func revokeAction() {
        let alert = NSAlert(); alert.alertStyle = .critical; alert.messageText = L10n.text("trusted.revoke.title", fallback: "Emergency revoke trusted execution?")
        alert.informativeText = L10n.text("trusted.revoke.detail", fallback: "This stops active project shell commands, removes project file/shell authority, revokes desktop trust used by this mode, and closes active desktop sessions. Running Agent and Browser work retains its existing explicit lifecycle; cancel it separately if still active.")
        alert.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel")); alert.addButton(withTitle: L10n.text("trusted.revoke.confirm", fallback: "Revoke Now"))
        guard alert.runModal() == .alertSecondButtonReturn else { return }
        mutate { try self.revokePolicy() }
    }

    private func mutate(_ operation: @escaping () throws -> TrustedExecutionStatus) {
        setBusy(true)
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { try operation() }
            DispatchQueue.main.async {
                self.setBusy(false)
                switch result {
                case .success(let status): self.status = status; self.load(status); self.onChange?(status)
                case .failure(let error): self.stateLabel.stringValue = L10n.format("trusted.failed", fallback: "Change failed without widening authority: %@", String(describing: error))
                }
            }
        }
    }
}
