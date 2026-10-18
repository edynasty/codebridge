import AppKit
import CodeBridgeIPC

struct DevelopmentAccessPresentation: Equatable {
    enum Kind: Equatable { case loading, disabled, enabled, partial, failed }
    var kind: Kind
    var title: String
    var endpoint: String
    var detail: String
    var rawDetails: String

    static func make(status: NativeDevelopmentAccessStatus?, error: String? = nil, loading: Bool = false) -> Self {
        if loading {
            return .init(kind: .loading, title: L10n.text("access.state.loading", fallback: "Checking current access…"), endpoint: "", detail: "", rawDetails: "")
        }
        if let error {
            return .init(kind: .failed, title: L10n.text("access.state.error", fallback: "Access status could not be verified"), endpoint: "", detail: L10n.text("error.try_again", fallback: "Try again. If the problem continues, open Diagnostic Details."), rawDetails: error)
        }
        guard let status else {
            return .init(kind: .failed, title: L10n.text("access.state.error", fallback: "Access status could not be verified"), endpoint: "", detail: L10n.text("error.connection", fallback: "CodeBridge could not connect to its local service."), rawDetails: "missing status")
        }
        let endpoint = L10n.format("access.endpoint", fallback: "Endpoint: %@", status.principal_label ?? status.principal_id ?? L10n.text("common.unavailable", fallback: "Unavailable"))
        let raw = [
            L10n.format("access.detail.raw_state", fallback: "Raw state: %@", status.state.rawValue),
            L10n.format("access.detail.principal", fallback: "Authenticated endpoint: %@", status.principal_id ?? "-"),
            L10n.format("access.detail.files", fallback: "Files grant: %@", status.files?.grant_id ?? "-"),
            L10n.format("access.detail.shell", fallback: "Shell grant: %@", status.shell?.grant_id ?? "-"),
        ].joined(separator: "\n")
        switch status.state {
        case .enabled:
            return .init(kind: .enabled, title: L10n.text("access.state.enabled", fallback: "Full development access is on"), endpoint: endpoint, detail: L10n.text("access.duration.detail", fallback: "Until you revoke access"), rawDetails: raw)
        case .disabled:
            return .init(kind: .disabled, title: L10n.text("access.state.disabled", fallback: "Full development access is off"), endpoint: endpoint, detail: L10n.text("access.boundary", fallback: "This does not provide root access or bypass macOS privacy controls."), rawDetails: raw)
        case .partial:
            return .init(kind: .partial, title: L10n.text("access.state.partial", fallback: "Only part of development access is on."), endpoint: endpoint, detail: L10n.text("access.state.partial", fallback: "Only part of development access is on. Enable full access to replace it consistently, or revoke it."), rawDetails: raw)
        }
    }
}

final class DevelopmentAccessWindowController: NSWindowController {
    typealias Fetch = () throws -> NativeDevelopmentAccessStatus
    typealias Change = (Bool) throws -> NativeDevelopmentAccessStatus
    typealias ConfirmRevoke = () -> Bool

    private let fetch: Fetch
    private let grant: Change
    private let revoke: () throws -> NativeDevelopmentAccessStatus
    private let confirmRevoke: ConfirmRevoke?
    private let queue = DispatchQueue(label: "com.codebridge.app.development-access", qos: .userInitiated)
    private let stateLabel = NSTextField(labelWithString: "")
    private let endpointLabel = NSTextField(wrappingLabelWithString: "")
    private let detailLabel = NSTextField(wrappingLabelWithString: "")
    let acknowledgement = NSButton(checkboxWithTitle: "", target: nil, action: nil)
    let primary = NSButton(title: "", target: nil, action: nil)
    private let refresh = NSButton(title: "", target: nil, action: nil)
    private let advanced = NSButton(title: "", target: nil, action: nil)
    private let details = NSButton(title: "", target: nil, action: nil)
    let spinner = NSProgressIndicator()
    private(set) var current: NativeDevelopmentAccessStatus?
    private(set) var presentation = DevelopmentAccessPresentation.make(status: nil, loading: true)
    private var rawDetails = ""
    var onChange: ((NativeDevelopmentAccessStatus) -> Void)?
    var onAdvanced: (() -> Void)?

    init(fetch: @escaping Fetch = { try NativeDevelopmentAccessClient().status() },
         grant: @escaping Change = { try NativeDevelopmentAccessClient().grant(confirm: $0) },
         revoke: @escaping () throws -> NativeDevelopmentAccessStatus = { try NativeDevelopmentAccessClient().revoke() },
         confirmRevoke: ConfirmRevoke? = nil) {
        self.fetch = fetch; self.grant = grant; self.revoke = revoke; self.confirmRevoke = confirmRevoke
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 680, height: 600),
                              styleMask: [.titled, .closable], backing: .buffered, defer: false)
        window.title = L10n.text("access.window.title", fallback: "Full Development Access")
        window.isReleasedWhenClosed = false
        super.init(window: window)
        build()
    }

    required init?(coder: NSCoder) { nil }

    func present() {
        showWindow(nil)
        window?.center()
        window?.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        reload()
    }

    private func build() {
        guard let window else { return }
        let root = NSStackView(); root.orientation = .vertical; root.alignment = .leading; root.spacing = 14
        root.translatesAutoresizingMaskIntoConstraints = false
        let title = NSTextField(labelWithString: L10n.text("access.window.subtitle", fallback: "One trusted decision for everyday coding work"))
        title.font = .systemFont(ofSize: 20, weight: .semibold)
        title.setAccessibilityRole(.staticText)
        root.addArrangedSubview(title)
        stateLabel.font = .systemFont(ofSize: 15, weight: .semibold); root.addArrangedSubview(stateLabel)
        endpointLabel.textColor = .secondaryLabelColor; endpointLabel.maximumNumberOfLines = 2; root.addArrangedSubview(endpointLabel)
        root.addArrangedSubview(capabilityRow(symbol: "doc.text", title: L10n.text("access.files.title", fallback: "Files"), detail: L10n.text("access.files.detail", fallback: "Read and write files available to your macOS user")))
        root.addArrangedSubview(capabilityRow(symbol: "terminal", title: L10n.text("access.shell.title", fallback: "Shell commands"), detail: L10n.text("access.shell.detail", fallback: "Run Git, Maven, Node, and build tools as your macOS user")))
        root.addArrangedSubview(capabilityRow(symbol: "clock", title: L10n.text("access.duration.title", fallback: "Duration"), detail: L10n.text("access.duration.detail", fallback: "Until you revoke access")))
        detailLabel.maximumNumberOfLines = 5; detailLabel.textColor = .secondaryLabelColor; root.addArrangedSubview(detailLabel)
        acknowledgement.title = L10n.text("access.risk_ack", fallback: "I understand that shell commands are not limited to a starting folder and may change files, use the network, and start processes.")
        acknowledgement.setAccessibilityIdentifier("developmentAccess.acknowledgement")
        acknowledgement.lineBreakMode = .byWordWrapping
        acknowledgement.cell?.wraps = true
        acknowledgement.heightAnchor.constraint(greaterThanOrEqualToConstant: 48).isActive = true
        acknowledgement.target = self; acknowledgement.action = #selector(ackChanged)
        root.addArrangedSubview(acknowledgement)
        spinner.style = .spinning; spinner.controlSize = .small; spinner.isDisplayedWhenStopped = false
        primary.target = self; primary.action = #selector(primaryAction); primary.keyEquivalent = "\r"; primary.setAccessibilityIdentifier("developmentAccess.primary")
        refresh.target = self; refresh.action = #selector(refreshAction); refresh.title = L10n.text("common.refresh", fallback: "Refresh")
        advanced.target = self; advanced.action = #selector(advancedAction); advanced.title = L10n.text("access.advanced", fallback: "Advanced Options…")
        details.target = self; details.action = #selector(showDetails); details.title = L10n.text("common.details", fallback: "Details")
        let actions = NSStackView(views: [advanced, details, spinner, refresh, primary]); actions.orientation = .horizontal; actions.spacing = 8; root.addArrangedSubview(actions)
        window.contentView = NSView()
        window.contentView?.addSubview(root)
        NSLayoutConstraint.activate([
            root.leadingAnchor.constraint(equalTo: window.contentView!.leadingAnchor, constant: 28),
            root.trailingAnchor.constraint(equalTo: window.contentView!.trailingAnchor, constant: -28),
            root.topAnchor.constraint(equalTo: window.contentView!.topAnchor, constant: 26),
            root.bottomAnchor.constraint(lessThanOrEqualTo: window.contentView!.bottomAnchor, constant: -24),
        ])
        for view in [title, stateLabel, endpointLabel, detailLabel, acknowledgement, actions] { view.widthAnchor.constraint(lessThanOrEqualToConstant: 624).isActive = true }
        render(.make(status: nil, loading: true))
    }

    private func capabilityRow(symbol: String, title: String, detail: String) -> NSView {
        let image = NSImageView(image: NSImage(systemSymbolName: symbol, accessibilityDescription: title) ?? NSImage())
        image.symbolConfiguration = .init(pointSize: 19, weight: .regular)
        let heading = NSTextField(labelWithString: title); heading.font = .systemFont(ofSize: 13, weight: .semibold)
        let body = NSTextField(wrappingLabelWithString: detail); body.textColor = .secondaryLabelColor
        let labels = NSStackView(views: [heading, body]); labels.orientation = .vertical; labels.alignment = .leading; labels.spacing = 2
        let row = NSStackView(views: [image, labels]); row.orientation = .horizontal; row.alignment = .top; row.spacing = 12
        row.setAccessibilityElement(true); row.setAccessibilityLabel(title); row.setAccessibilityValue(detail)
        return row
    }

    private func reload() {
        busy(true); render(.make(status: current, loading: true))
        queue.async { [weak self] in
            guard let self else { return }
            let result = Result { try self.fetch() }
            DispatchQueue.main.async {
                self.busy(false)
                switch result {
                case .success(let status): self.current = status; self.render(.make(status: status))
                case .failure(let error): self.render(.make(status: self.current, error: String(describing: error)))
                }
            }
        }
    }

    private func render(_ presentation: DevelopmentAccessPresentation) {
        self.presentation = presentation
        stateLabel.stringValue = presentation.title; endpointLabel.stringValue = presentation.endpoint; detailLabel.stringValue = presentation.detail; rawDetails = presentation.rawDetails
        acknowledgement.isHidden = presentation.kind != .disabled && presentation.kind != .partial
        primary.isHidden = presentation.kind == .loading || presentation.kind == .failed
        switch presentation.kind {
        case .enabled:
            primary.title = L10n.text("access.revoke", fallback: "Revoke Full Development Access"); primary.hasDestructiveAction = true; primary.isEnabled = true
        case .disabled, .partial:
            primary.title = L10n.text("access.enable", fallback: "Enable Full Development Access"); primary.hasDestructiveAction = false; primary.isEnabled = acknowledgement.state == .on
        case .loading, .failed: break
        }
        details.isEnabled = !rawDetails.isEmpty; refresh.isHidden = presentation.kind != .failed
    }

    private func busy(_ active: Bool) {
        [primary, refresh, advanced, acknowledgement].forEach { $0.isEnabled = !active }
        active ? spinner.startAnimation(nil) : spinner.stopAnimation(nil)
    }

    @objc private func ackChanged() { primary.isEnabled = acknowledgement.state == .on }
    @objc private func refreshAction() { reload() }
    @objc private func advancedAction() { onAdvanced?() }
    @objc private func showDetails() {
        let alert = NSAlert(); alert.messageText = L10n.text("diagnostics.title", fallback: "Diagnostic Details")
        let text = NSTextView(frame: NSRect(x: 0, y: 0, width: 500, height: 180)); text.isEditable = false; text.isSelectable = true; text.string = rawDetails
        let scroll = NSScrollView(frame: text.frame); scroll.hasVerticalScroller = true; scroll.documentView = text; alert.accessoryView = scroll
        alert.addButton(withTitle: L10n.text("common.close", fallback: "Close")); alert.runModal()
    }

    @objc private func primaryAction() {
        guard let current else { return }
        let enabling = current.state != .enabled
        if !enabling {
            let accepted: Bool
            if let confirmRevoke { accepted = confirmRevoke() }
            else {
                let confirmation = NSAlert(); confirmation.messageText = L10n.text("access.revoke", fallback: "Revoke Full Development Access")
                confirmation.informativeText = L10n.text("access.boundary", fallback: "This does not provide root access or bypass macOS privacy controls.")
                confirmation.alertStyle = .critical
                confirmation.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel"))
                confirmation.addButton(withTitle: L10n.text("access.revoke", fallback: "Revoke Full Development Access"))
                accepted = confirmation.runModal() == .alertSecondButtonReturn
            }
            guard accepted else { return }
        }
        busy(true)
        stateLabel.stringValue = enabling ? L10n.text("access.enabling", fallback: "Enabling access…") : L10n.text("access.revoking", fallback: "Revoking and stopping active commands…")
        queue.async { [weak self] in
            guard let self else { return }
            let result = Result { try enabling ? self.grant(true) : self.revoke() }
            DispatchQueue.main.async {
                self.busy(false)
                switch result {
                case .success(let status):
                    self.current = status; self.acknowledgement.state = .off; self.render(.make(status: status)); self.onChange?(status)
                case .failure(let error):
                    self.render(.make(status: self.current, error: String(describing: error)))
                }
            }
        }
    }
}
