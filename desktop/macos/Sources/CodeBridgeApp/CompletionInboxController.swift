import AppKit
import CodeBridgeIPC

/// Metadata-only native surface. No approval, execution or logged payload controls.
final class CompletionInboxController: NSWindowController, NSTableViewDataSource, NSTableViewDelegate {
    let table = NSTableView()
    let statusLabel = NSTextField(wrappingLabelWithString: "Not yet loaded")
    let detailLabel = NSTextField(wrappingLabelWithString: "Select a completion to see full identifiers.")
    let refreshButton = NSButton(title: "Refresh / reconnect", target: nil, action: nil)
    private let monitor: CompletionMonitor
    private var rows: [CompletionEvent] = []

    init(monitor: CompletionMonitor) {
        self.monitor = monitor
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 820, height: 540),
                              styleMask: [.titled, .closable, .resizable], backing: .buffered, defer: false)
        window.title = "CodeBridge — Completion inbox (read-only)"
        window.isReleasedWhenClosed = false
        super.init(window: window)
        refreshButton.target = self; refreshButton.action = #selector(refresh)
        refreshButton.setAccessibilityIdentifier("completion.refresh")
        for (id, title, width) in [("status", "Status", 110.0), ("time", "Time", 210.0), ("run", "Run ID", 420.0)] {
            let column = NSTableColumn(identifier: NSUserInterfaceItemIdentifier(id))
            column.title = title; column.width = width; table.addTableColumn(column)
        }
        table.dataSource = self; table.delegate = self
        table.setAccessibilityIdentifier("completion.table")
        let scroll = NSScrollView(); scroll.documentView = table; scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = true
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
        statusLabel.stringValue = (monitor.stale ? "Stale / retrying" : "Up to date")
            + " — \(rows.count) retained completions (maximum 100). System banners are optional."
            + (monitor.error.map { "\n\($0)" } ?? "")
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
        case "time": text = event.at
        default: text = event.run_id
        }
        return NSTextField(labelWithString: text)
    }
    func tableViewSelectionDidChange(_ notification: Notification) { updateDetail() }
    private func updateDetail() {
        guard rows.indices.contains(table.selectedRow) else {
            detailLabel.stringValue = "Select a completion to see full identifiers."; return
        }
        let event = rows[table.selectedRow]
        detailLabel.stringValue = "Run: \(event.run_id)\nSession: \(event.session_id)\nProject: \(event.project_id)\nStatus: \(event.status)\nTime: \(event.at)"
    }
}
