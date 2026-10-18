import AppKit
import CodeBridgeIPC

/// Metadata-only native surface. No approval, execution or logged payload controls.
final class CompletionInboxController: NSWindowController, NSTableViewDataSource, NSTableViewDelegate {
    let table = NSTableView()
    let statusLabel = NSTextField(wrappingLabelWithString: L10n.text("completion.loading", fallback: "Loading completed tasks…"))
    let detailLabel = NSTextField(wrappingLabelWithString: L10n.text("completion.select", fallback: "Select a task to view details."))
    let refreshButton = NSButton(title: L10n.text("completion.refresh", fallback: "Refresh"), target: nil, action: nil)
    private let monitor: CompletionMonitor
    private var rows: [CompletionEvent] = []

    init(monitor: CompletionMonitor) {
        self.monitor = monitor
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 820, height: 540),
                              styleMask: [.titled, .closable, .resizable], backing: .buffered, defer: false)
        window.title = L10n.text("completion.window.title", fallback: "Completed Tasks")
        window.isReleasedWhenClosed = false
        super.init(window: window)
        refreshButton.target = self; refreshButton.action = #selector(refresh)
        refreshButton.setAccessibilityIdentifier("completion.refresh")
        for (id, title, width) in [("status", L10n.text("common.details", fallback: "Details"), 140.0), ("time", L10n.text("access.duration.title", fallback: "Duration"), 210.0), ("run", L10n.text("history.window.title", fallback: "Run History"), 390.0)] {
            let column = NSTableColumn(identifier: NSUserInterfaceItemIdentifier(id))
            column.title = title; column.width = width; table.addTableColumn(column)
        }
        table.dataSource = self; table.delegate = self
        table.setAccessibilityIdentifier("completion.table")
        let scroll = NSScrollView(); scroll.documentView = table; scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = true
        detailLabel.isSelectable = true
        detailLabel.setAccessibilityIdentifier("completion.details")
        let stack = NSStackView(views: [statusLabel, refreshButton, scroll, detailLabel])
        stack.orientation = .vertical; stack.alignment = .leading; stack.spacing = 12
        stack.translatesAutoresizingMaskIntoConstraints = false
        window.contentView?.addSubview(stack)
        if let content = window.contentView {
            NSLayoutConstraint.activate([
                stack.leadingAnchor.constraint(equalTo: content.leadingAnchor, constant: 16),
                stack.trailingAnchor.constraint(equalTo: content.trailingAnchor, constant: -16),
                stack.topAnchor.constraint(equalTo: content.topAnchor, constant: 16),
                stack.bottomAnchor.constraint(equalTo: content.bottomAnchor, constant: -16),
                scroll.widthAnchor.constraint(equalTo: stack.widthAnchor),
                scroll.heightAnchor.constraint(greaterThanOrEqualToConstant: 180),
                detailLabel.widthAnchor.constraint(equalTo: stack.widthAnchor),
                statusLabel.widthAnchor.constraint(equalTo: stack.widthAnchor)
            ])
        }
        render()
    }
    required init?(coder: NSCoder) { nil }
    func present() {
        render(); showWindow(nil); NSApp.activate(ignoringOtherApps: true)
        window?.makeKeyAndOrderFront(nil)
    }
    @objc private func refresh() { monitor.refresh() }
    func render() {
        let selected = rows.indices.contains(table.selectedRow) ? rows[table.selectedRow].notification_id : nil
        rows = Array((monitor.inbox?.events ?? []).reversed())
        statusLabel.stringValue = monitor.error.map { _ in L10n.text("common.unavailable", fallback: "Unavailable") }
            ?? (rows.isEmpty ? L10n.text("completion.empty", fallback: "No completed tasks yet") : L10n.format("menu.completions.count", fallback: "Completed Tasks: %d", rows.count))
        table.reloadData()
        if let selected, let index = rows.firstIndex(where: { $0.notification_id == selected }) {
            table.selectRowIndexes(IndexSet(integer: index), byExtendingSelection: false)
        }
        updateDetail()
    }
    func numberOfRows(in tableView: NSTableView) -> Int { rows.count }
    func tableView(_ tableView: NSTableView, viewFor tableColumn: NSTableColumn?, row: Int) -> NSView? {
        guard rows.indices.contains(row) else { return nil }
        let event = rows[row]
        let text: String
        switch tableColumn?.identifier.rawValue {
        case "status": text = event.status
        case "time": text = L10n.date(event.at)
        default: text = String(event.run_id.prefix(12))
        }
        return NSTextField(labelWithString: text)
    }
    func tableViewSelectionDidChange(_ notification: Notification) { updateDetail() }
    private func updateDetail() {
        guard rows.indices.contains(table.selectedRow) else {
            detailLabel.stringValue = L10n.text("completion.select", fallback: "Select a task to view details."); return
        }
        let event = rows[table.selectedRow]
        detailLabel.stringValue = [
            L10n.format("completion.detail.status", fallback: "Status: %@", event.status),
            L10n.format("completion.detail.finished", fallback: "Finished: %@", L10n.date(event.at)),
            L10n.format("completion.detail.run", fallback: "Run: %@", event.run_id),
            L10n.format("completion.detail.session", fallback: "Session: %@", event.session_id),
            L10n.format("completion.detail.project", fallback: "Project: %@", event.project_id),
        ].joined(separator: "\n")
        detailLabel.toolTip = L10n.format("completion.detail.utc", fallback: "Server time (UTC): %@", event.at)
    }
}
