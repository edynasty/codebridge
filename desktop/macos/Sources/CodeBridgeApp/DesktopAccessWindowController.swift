import AppKit
import ApplicationServices
import CodeBridgeIPC
import CoreGraphics

final class DesktopAccessWindowController: NSWindowController, NSTableViewDataSource, NSTableViewDelegate {
    typealias Fetch = () throws -> NativeComputerTrustStatus
    typealias Grant = (_ input: Bool) throws -> NativeComputerGrantRecord
    typealias Revoke = (_ id: String) throws -> NativeComputerGrantRecord

    private let fetch: Fetch
    private let grant: Grant
    private let revoke: Revoke
    private weak var engine: ComputerEngine?
    private let worker = DispatchQueue(label: "com.codebridge.app.desktop-access", qos: .userInitiated)
    private var status: NativeComputerTrustStatus?
    private(set) var loading = false

    let permissionLabel = NSTextField(wrappingLabelWithString: "")
    let authorityLabel = NSTextField(wrappingLabelWithString: "")
    let sessionTable = NSTableView()
    let observeButton = NSButton(title: "", target: nil, action: nil)
    let controlButton = NSButton(title: "", target: nil, action: nil)
    let revokeButton = NSButton(title: "", target: nil, action: nil)
    let settingsButton = NSButton(title: "", target: nil, action: nil)
    let resumeButton = NSButton(title: "", target: nil, action: nil)
    let stopButton = NSButton(title: "", target: nil, action: nil)
    let spinner = NSProgressIndicator()

    init(engine: ComputerEngine,
         fetch: @escaping Fetch = { try NativeComputerTrustClient().status() },
         grant: @escaping Grant = { try NativeComputerTrustClient().grant(input: $0) },
         revoke: @escaping Revoke = { try NativeComputerTrustClient().revoke(grantID: $0) }) {
        self.engine = engine; self.fetch = fetch; self.grant = grant; self.revoke = revoke
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 760, height: 570),
                              styleMask: [.titled, .closable, .resizable], backing: .buffered, defer: false)
        window.title = L10n.text("desktop.window.title", fallback: "Desktop Access")
        window.isReleasedWhenClosed = false
        super.init(window: window)
        build()
    }

    required init?(coder: NSCoder) { nil }

    func present() {
        showWindow(nil); window?.center(); window?.makeKeyAndOrderFront(nil); NSApp.activate(ignoringOtherApps: true)
        refresh()
    }

    private func build() {
        guard let content = window?.contentView else { return }
        let root = NSStackView(); root.orientation = .vertical; root.spacing = 14; root.translatesAutoresizingMaskIntoConstraints = false
        let title = NSTextField(labelWithString: L10n.text("desktop.subtitle", fallback: "Observe and control this Mac through the signed CodeBridge app"))
        title.font = .systemFont(ofSize: 20, weight: .semibold); root.addArrangedSubview(title)
        permissionLabel.textColor = .secondaryLabelColor; root.addArrangedSubview(permissionLabel)
        authorityLabel.textColor = .secondaryLabelColor; root.addArrangedSubview(authorityLabel)

        observeButton.title = L10n.text("desktop.allow.observe", fallback: "Allow Screen Viewing")
        controlButton.title = L10n.text("desktop.allow.control", fallback: "Allow Viewing & Control")
        revokeButton.title = L10n.text("desktop.revoke", fallback: "Revoke Desktop Access")
        settingsButton.title = L10n.text("desktop.settings", fallback: "Open Privacy Settings…")
        let authority = NSStackView(views: [observeButton, controlButton, revokeButton, settingsButton]); authority.orientation = .horizontal; authority.spacing = 8
        root.addArrangedSubview(authority)

        let heading = NSTextField(labelWithString: L10n.text("desktop.sessions.heading", fallback: "Current Desktop Sessions")); heading.font = .systemFont(ofSize: 15, weight: .semibold)
        root.addArrangedSubview(heading)
        for (id, label, width) in [("display", L10n.text("desktop.column.display", fallback: "Display"), 180), ("state", L10n.text("desktop.column.state", fallback: "State"), 140), ("control", L10n.text("desktop.column.control", fallback: "Control"), 200)] {
            let column = NSTableColumn(identifier: .init(id)); column.title = label; column.width = CGFloat(width); sessionTable.addTableColumn(column)
        }
        sessionTable.delegate = self; sessionTable.dataSource = self; sessionTable.headerView = NSTableHeaderView(); sessionTable.usesAlternatingRowBackgroundColors = true
        sessionTable.target = self; sessionTable.action = #selector(selectionChanged)
        let scroll = NSScrollView(); scroll.documentView = sessionTable; scroll.hasVerticalScroller = true; scroll.borderType = .bezelBorder
        scroll.heightAnchor.constraint(greaterThanOrEqualToConstant: 190).isActive = true; root.addArrangedSubview(scroll)

        resumeButton.title = L10n.text("desktop.resume", fallback: "Resume Agent After Fresh View")
        stopButton.title = L10n.text("desktop.stop", fallback: "Stop Agent Control")
        spinner.style = .spinning; spinner.controlSize = .small; spinner.isDisplayedWhenStopped = false
        let controls = NSStackView(views: [resumeButton, stopButton, spinner]); controls.orientation = .horizontal; controls.spacing = 8; root.addArrangedSubview(controls)

        observeButton.target = self; observeButton.action = #selector(allowObserve)
        controlButton.target = self; controlButton.action = #selector(allowControl)
        revokeButton.target = self; revokeButton.action = #selector(revokeAccess)
        settingsButton.target = self; settingsButton.action = #selector(openPrivacySettings)
        resumeButton.target = self; resumeButton.action = #selector(resumeAgent)
        stopButton.target = self; stopButton.action = #selector(stopAgent)
        for (button, id) in [(observeButton, "desktop.allow.observe"), (controlButton, "desktop.allow.control"), (revokeButton, "desktop.revoke"), (settingsButton, "desktop.settings"), (resumeButton, "desktop.resume"), (stopButton, "desktop.stop")] { button.setAccessibilityIdentifier(id) }

        content.addSubview(root)
        NSLayoutConstraint.activate([root.leadingAnchor.constraint(equalTo: content.leadingAnchor, constant: 24), root.trailingAnchor.constraint(equalTo: content.trailingAnchor, constant: -24), root.topAnchor.constraint(equalTo: content.topAnchor, constant: 22), root.bottomAnchor.constraint(lessThanOrEqualTo: content.bottomAnchor, constant: -22)])
        render()
    }

    private var sessionIDs: [String] { engine?.sessionIDs ?? [] }
    private var selectedID: String? { sessionIDs.indices.contains(sessionTable.selectedRow) ? sessionIDs[sessionTable.selectedRow] : nil }

    func numberOfRows(in tableView: NSTableView) -> Int { sessionIDs.count }
    func tableView(_ tableView: NSTableView, viewFor tableColumn: NSTableColumn?, row: Int) -> NSView? {
        guard sessionIDs.indices.contains(row), let column = tableColumn, let snapshot = engine?.snapshot(for: sessionIDs[row]) else { return nil }
        let text: String
        switch column.identifier.rawValue {
        case "display": text = L10n.text("desktop.display.active", fallback: "Selected display")
        case "state": text = snapshot.state.rawValue.capitalized
        default:
            if snapshot.human_hold { text = L10n.text("desktop.control.human", fallback: "You have control") }
            else if snapshot.controller == .agent { text = L10n.text("desktop.control.agent", fallback: "Agent has control") }
            else { text = L10n.text("desktop.control.none", fallback: "No input controller") }
        }
        return NSTextField(labelWithString: text)
    }

    @objc private func selectionChanged() { render() }

    private func permissionSummary() -> String {
        let screen = CGPreflightScreenCaptureAccess()
        let accessibility = AXIsProcessTrusted()
        let input = CGPreflightListenEventAccess()
        return L10n.format("desktop.permissions.summary", fallback: "macOS permissions — Screen Recording: %@ · Accessibility: %@ · Input Monitoring: %@", yesNo(screen), yesNo(accessibility), yesNo(input))
    }

    private func yesNo(_ value: Bool) -> String { value ? L10n.text("common.granted", fallback: "Granted") : L10n.text("common.not_granted", fallback: "Not granted") }

    private func render() {
        permissionLabel.stringValue = permissionSummary()
        if let grant = status?.liveGrant {
            let scope = grant.can_input ? L10n.text("desktop.scope.control", fallback: "Viewing and input control") : L10n.text("desktop.scope.observe", fallback: "Screen viewing only")
            authorityLabel.stringValue = L10n.format("desktop.authority.enabled", fallback: "CodeBridge access: %@ · Authorized endpoint: %@", scope, grant.principal_label.isEmpty ? grant.principal_id : grant.principal_label)
        } else {
            authorityLabel.stringValue = L10n.text("desktop.authority.disabled", fallback: "CodeBridge desktop access is off. macOS permissions alone never authorize ChatGPT.")
        }
        let enabled = status?.liveGrant == nil && !loading
        observeButton.isEnabled = enabled; controlButton.isEnabled = enabled; revokeButton.isEnabled = status?.liveGrant != nil && !loading
        let selected = selectedID.flatMap { engine?.snapshot(for: $0) }
        resumeButton.isEnabled = selected?.human_hold == true && !loading
        stopButton.isEnabled = !sessionIDs.isEmpty && !loading
        sessionTable.reloadData()
    }

    private func refresh() {
        busy(true)
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { try self.fetch() }
            DispatchQueue.main.async { self.busy(false); if case .success(let status) = result { self.status = status }; self.render() }
        }
    }

    private func busy(_ value: Bool) { loading = value; value ? spinner.startAnimation(nil) : spinner.stopAnimation(nil); render() }

    private func confirm(input: Bool) -> Bool {
        let alert = NSAlert(); alert.alertStyle = input ? .critical : .warning
        alert.messageText = input ? L10n.text("desktop.confirm.control.title", fallback: "Allow remote viewing and control?") : L10n.text("desktop.confirm.observe.title", fallback: "Allow remote screen viewing?")
        alert.informativeText = input ? L10n.text("desktop.confirm.control.detail", fallback: "The authenticated endpoint may view all selected displays and send mouse and keyboard input until you revoke access. Physical input or the emergency stop takes control immediately. macOS privacy permissions remain separate.") : L10n.text("desktop.confirm.observe.detail", fallback: "The authenticated endpoint may capture selected displays until you revoke access. This does not allow keyboard or mouse input and does not bypass Screen Recording permission.")
        alert.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel")); alert.addButton(withTitle: L10n.text("common.allow", fallback: "Allow"))
        return alert.runModal() == .alertSecondButtonReturn
    }

    private func mutate(_ operation: @escaping () throws -> Void) {
        busy(true); worker.async { [weak self] in
            guard let self else { return }; let result = Result { try operation() }
            DispatchQueue.main.async { self.busy(false); if case .failure(let error) = result { self.authorityLabel.stringValue = String(describing: error) }; self.refresh() }
        }
    }

    @objc private func allowObserve() { guard confirm(input: false) else { return }; mutate { _ = try self.grant(false) } }
    @objc private func allowControl() { guard confirm(input: true) else { return }; mutate { _ = try self.grant(true) } }
    @objc private func revokeAccess() { guard let id = status?.liveGrant?.grant_id else { return }; mutate { _ = try self.revoke(id) } }
    @objc private func resumeAgent() { guard let id = selectedID else { return }; do { _ = try engine?.humanResume(computerSessionID: id); render() } catch { authorityLabel.stringValue = String(describing: error) } }
    @objc private func stopAgent() { engine?.emergencyStop(); render() }
    @objc private func openPrivacySettings() {
        guard let url = URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture") else { return }
        NSWorkspace.shared.open(url)
    }
}
