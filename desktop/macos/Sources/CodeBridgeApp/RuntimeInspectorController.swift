import AppKit
import CodeBridgeIPC

/// Native observer only. Fetch closures allow isolated UI use without a host or Computer engine.
final class RuntimeInspectorController: NSWindowController, NSTableViewDataSource, NSTableViewDelegate {
    typealias FetchRuns = (_ sessionID: String?, _ beforeRunID: String?) throws -> RuntimeRunsPage
    typealias FetchInspect = (_ runID: String, _ afterSeq: Int) throws -> RuntimeInspectPage

    private let fetchRuns: FetchRuns
    private let fetchInspect: FetchInspect
    private let worker: DispatchQueue
    private(set) var state = RuntimeInspectorState()
    private var sessionID: String?
    private var rendering = false
    private var renderedListRevision = -1
    private var renderedDetailRevision = -1

    let sessionField = NSTextField(string: "")
    let filterButton = NSButton(title: "Apply session", target: nil, action: nil)
    let refreshRunsButton = NSButton(title: "Refresh Runs", target: nil, action: nil)
    let moreRunsButton = NSButton(title: "Load More Runs", target: nil, action: nil)
    let refreshDetailButton = NSButton(title: "Refresh Selected Run", target: nil, action: nil)
    let moreEventsButton = NSButton(title: "Load More Activity / Raw", target: nil, action: nil)
    let listStatus = NSTextField(wrappingLabelWithString: "Not connected — use Refresh Runs.")
    let detailStatus = NSTextField(wrappingLabelWithString: "Select a Run.")
    let table = NSTableView()
    let tabs = NSTabView(frame: NSRect(x: 0, y: 0, width: 680, height: 500))
    private(set) var tabTexts: [String: NSTextView] = [:]

    init(fetchRuns: @escaping FetchRuns = { session, before in
        try RuntimeReadClient().runs(sessionID: session, before: before)
    }, fetchInspect: @escaping FetchInspect = { run, after in
        try RuntimeReadClient().inspect(runID: run, after: after)
    }, worker: DispatchQueue = DispatchQueue(label: "com.codebridge.runtime.inspector", qos: .userInitiated, attributes: .concurrent)) {
        self.fetchRuns = fetchRuns
        self.fetchInspect = fetchInspect
        self.worker = worker
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1120, height: 740),
                              styleMask: [.titled, .closable, .miniaturizable, .resizable],
                              backing: .buffered, defer: false)
        window.title = "CodeBridge — Runtime Inspector (read-only)"
        window.setAccessibilityIdentifier("runtime.window")
        window.minSize = NSSize(width: 900, height: 580)
        window.isReleasedWhenClosed = false
        super.init(window: window)
        buildInterface()
        render()
        window.center()
    }

    required init?(coder: NSCoder) { fatalError("Runtime inspector requires fetch closures") }

    func present() {
        showWindow(nil)
        NSApp.activate(ignoringOtherApps: true)
        window?.makeKeyAndOrderFront(nil)
        if !state.listLoaded && !state.listLoading { refreshRuns() }
    }

    private func buildInterface() {
        guard let content = window?.contentView else { return }
        let root = NSStackView()
        root.orientation = .vertical; root.alignment = .leading; root.spacing = 10
        root.translatesAutoresizingMaskIntoConstraints = false
        content.addSubview(root)
        NSLayoutConstraint.activate([
            root.leadingAnchor.constraint(equalTo: content.leadingAnchor, constant: 14),
            root.trailingAnchor.constraint(equalTo: content.trailingAnchor, constant: -14),
            root.topAnchor.constraint(equalTo: content.topAnchor, constant: 14),
            root.bottomAnchor.constraint(equalTo: content.bottomAnchor, constant: -14)
        ])
        let disclosure = NSTextField(wrappingLabelWithString:
            "Read-only persisted Runtime data. No execution, approvals, grants, file opening or links. Manual refresh only; snapshots may be stale. Stored control/format characters are escaped.")
        root.addArrangedSubview(disclosure)
        sessionField.placeholderString = "Optional exact Session ID (empty = all Runs)"
        sessionField.setAccessibilityIdentifier("runtime.sessionFilter")
        sessionField.target = self; sessionField.action = #selector(applySession)
        configure(filterButton, action: #selector(applySession), id: "runtime.applySession")
        configure(refreshRunsButton, action: #selector(refreshRuns), id: "runtime.refreshRuns")
        configure(moreRunsButton, action: #selector(loadMoreRuns), id: "runtime.moreRuns")
        let filters = NSStackView(views: [sessionField, filterButton, refreshRunsButton, moreRunsButton])
        filters.orientation = .horizontal; filters.spacing = 8
        sessionField.widthAnchor.constraint(greaterThanOrEqualToConstant: 250).isActive = true
        root.addArrangedSubview(filters)
        listStatus.setAccessibilityIdentifier("runtime.listStatus")
        root.addArrangedSubview(listStatus)

        let split = NSSplitView()
        split.isVertical = true; split.dividerStyle = .thin
        let listScroll = NSScrollView()
        listScroll.hasVerticalScroller = true; listScroll.hasHorizontalScroller = true
        let column = NSTableColumn(identifier: NSUserInterfaceItemIdentifier("run"))
        column.title = "Runs — newest first"; column.width = 320
        table.addTableColumn(column)
        table.headerView = nil; table.rowHeight = 68
        table.allowsMultipleSelection = false; table.allowsEmptySelection = true
        table.dataSource = self; table.delegate = self
        table.setAccessibilityIdentifier("runtime.runs")
        listScroll.documentView = table
        split.addSubview(listScroll)

        let detailPane = NSStackView()
        detailPane.orientation = .vertical; detailPane.alignment = .leading; detailPane.spacing = 8
        configure(refreshDetailButton, action: #selector(refreshDetail), id: "runtime.refreshDetail")
        configure(moreEventsButton, action: #selector(loadMoreEvents), id: "runtime.moreEvents")
        let detailActions = NSStackView(views: [refreshDetailButton, moreEventsButton])
        detailActions.orientation = .horizontal; detailActions.spacing = 8
        detailPane.addArrangedSubview(detailActions)
        detailStatus.setAccessibilityIdentifier("runtime.detailStatus")
        detailPane.addArrangedSubview(detailStatus)
        tabs.setAccessibilityIdentifier("runtime.tabs")
        for title in ["Conversation", "Activity", "Artifacts", "Computer", "Raw"] {
            let text = NSTextView(frame: NSRect(x: 0, y: 0, width: 680, height: 500))
            text.isEditable = false; text.isSelectable = true; text.isRichText = false
            text.importsGraphics = false
            text.isAutomaticLinkDetectionEnabled = false
            text.isAutomaticDataDetectionEnabled = false
            text.isAutomaticTextReplacementEnabled = false
            text.font = .monospacedSystemFont(ofSize: 12, weight: .regular)
            text.textContainerInset = NSSize(width: 10, height: 10)
            text.isVerticallyResizable = true; text.isHorizontallyResizable = false
            text.autoresizingMask = [.width]
            text.textContainer?.widthTracksTextView = true
            text.setAccessibilityIdentifier("runtime.tab." + title.lowercased())
            let scroll = NSScrollView()
            scroll.hasVerticalScroller = true
            scroll.documentView = text
            let item = NSTabViewItem(identifier: title)
            item.label = title; item.view = scroll
            tabs.addTabViewItem(item)
            tabTexts[title] = text
        }
        detailPane.addArrangedSubview(tabs)
        split.addSubview(detailPane)
        root.addArrangedSubview(split)
        for view in [disclosure, filters, listStatus, split] {
            view.widthAnchor.constraint(equalTo: root.widthAnchor).isActive = true
        }
        split.translatesAutoresizingMaskIntoConstraints = false
        listScroll.widthAnchor.constraint(greaterThanOrEqualToConstant: 260).isActive = true
        detailPane.widthAnchor.constraint(greaterThanOrEqualToConstant: 570).isActive = true
        for view in [detailStatus, tabs] {
            view.widthAnchor.constraint(equalTo: detailPane.widthAnchor).isActive = true
        }
        tabs.heightAnchor.constraint(greaterThanOrEqualToConstant: 300).isActive = true
        split.setPosition(320, ofDividerAt: 0)
    }

    private func configure(_ button: NSButton, action: Selector, id: String) {
        button.target = self; button.action = action
        button.bezelStyle = .rounded
        button.setAccessibilityIdentifier(id)
    }

    @objc func applySession() {
        let value = sessionField.stringValue
        sessionID = value.isEmpty ? nil : value
        state.resetList()
        refreshRuns()
    }

    @objc func refreshRuns() { loadRuns(append: false) }
    @objc func loadMoreRuns() { loadRuns(append: true) }
    private func loadRuns(append: Bool) {
        guard let ticket = state.beginList(append: append) else { return }
        let filter = sessionID, fetch = fetchRuns
        render()
        worker.async { [weak self] in
            let result = Result { try fetch(filter, ticket.cursor) }
            DispatchQueue.main.async {
                guard let self else { return }
                self.state.receiveList(result, ticket: ticket)
                self.render()
            }
        }
    }

    func selectRun(_ runID: String?) {
        state.select(runID)
        if runID != nil { refreshDetail() } else { render() }
    }

    @objc func refreshDetail() { loadDetail(append: false) }
    @objc func loadMoreEvents() { loadDetail(append: true) }
    private func loadDetail(append: Bool) {
        guard let ticket = state.beginDetail(append: append), let runID = ticket.runID else { return }
        let fetch = fetchInspect
        render()
        worker.async { [weak self] in
            let result = Result { try fetch(runID, ticket.after) }
            DispatchQueue.main.async {
                guard let self else { return }
                self.state.receiveDetail(result, ticket: ticket)
                self.render()
            }
        }
    }

    func numberOfRows(in tableView: NSTableView) -> Int { state.runs.count }
    func tableView(_ tableView: NSTableView, viewFor tableColumn: NSTableColumn?, row: Int) -> NSView? {
        let run = state.runs[row]
        let label = NSTextField(wrappingLabelWithString:
            "\(literal(run.status)) · \(literal(run.model))\n\(literal(run.run_id))\n\(literal(run.created_at))")
        label.font = .systemFont(ofSize: 11)
        label.maximumNumberOfLines = 3
        label.setAccessibilityIdentifier("runtime.run." + run.run_id)
        return label
    }
    func tableViewSelectionDidChange(_ notification: Notification) {
        guard !rendering else { return }
        let row = table.selectedRow
        selectRun(row >= 0 && row < state.runs.count ? state.runs[row].run_id : nil)
    }

    func render() {
        rendering = true
        if renderedListRevision != state.listRevision {
            table.reloadData()
            renderedListRevision = state.listRevision
        }
        if let selected = state.selectedRunID, let row = state.runs.firstIndex(where: { $0.run_id == selected }) {
            table.selectRowIndexes(IndexSet(integer: row), byExtendingSelection: false)
        } else { table.deselectAll(nil) }
        rendering = false
        refreshRunsButton.isEnabled = !state.listLoading
        moreRunsButton.isEnabled = state.canAppendList
        refreshDetailButton.isEnabled = state.selectedRunID != nil && !state.detailLoading
        moreEventsButton.isEnabled = state.canAppendDetail
        var listLines: [String] = []
        if state.listLoading { listLines.append("Loading Runs…") }
        if let error = state.listError { listLines.append("Disconnected / unavailable / incompatible: " + literal(error)) }
        if state.listStale { listLines.append("Stale / not yet loaded. Cached rows, if any, are not current.") }
        if state.listRequiresRefresh { listLines.append("Replacement Refresh required before loading further pages.") }
        if state.listLimitReached && state.nextCursor != nil {
            listLines.append("Local display limit: 500 Runs / 2 MiB retained text. More rows are not shown; cursor remains at the last retained page. Refresh or filter by Session to restart.")
        }
        if state.listLoaded {
            listLines.append("\(state.runs.count) Runs loaded" + (state.nextCursor != nil ? " · More exists outside loaded rows." : " · End of list."))
            if state.runs.isEmpty { listLines.append("No Runs in this successful snapshot.") }
        }
        if let time = state.listServerTime { listLines.append("List server time: " + literal(time)) }
        listStatus.stringValue = listLines.joined(separator: "\n")
        var detailLines: [String] = []
        if state.selectedRunID == nil { detailLines.append("Select a Run to inspect persisted data.") }
        if state.detailLoading { detailLines.append("Loading selected Run…") }
        if let error = state.detailError { detailLines.append("Disconnected / unavailable / incompatible: " + literal(error)) }
        if state.selectedRunID != nil && state.detailStale { detailLines.append("Stale / not yet loaded. Any displayed detail is the last successful snapshot.") }
        if state.detailRequiresRefresh { detailLines.append("Replacement Refresh required before loading further pages.") }
        if state.detailLimitReached && state.detail?.has_more == true {
            detailLines.append("Local display limit: 500 rows per collection / 2 MiB retained text. Additional rows are not shown; cursor remains at the last retained page. Refresh selected Run to restart.")
        }
        if let page = state.detail {
            detailLines.append("Run: \(literal(page.run.run_id)) · \(literal(page.run.status)) · Server time: \(literal(page.server_time))")
            detailLines.append("\(page.events.count) events loaded through sequence \(page.next_seq)" + (page.has_more ? " · More Activity / Raw available." : " · End of this snapshot; Refresh for updates."))
        }
        detailStatus.stringValue = detailLines.joined(separator: "\n")
        if renderedDetailRevision != state.detailRevision || state.detail == nil {
            for (name, text) in tabTexts { text.string = content(for: name) }
            renderedDetailRevision = state.detailRevision
        }
    }

    func content(for tab: String) -> String {
        guard let page = state.detail else {
            return state.detailLoading ? "Loading…" : "No successful detail loaded. Select a Run or Refresh; failures do not mean empty data."
        }
        let run = page.run
        switch tab {
        case "Conversation":
            return "Persisted request + final result only. This is NOT a full intermediate/native conversation transcript. No hidden reasoning is displayed.\n\n"
                + fields([("Run", run.run_id), ("Session", run.session_id), ("Project", run.project_id),
                          ("Provider", run.provider), ("Model", run.model), ("Autonomy", run.autonomy),
                          ("Status", run.status), ("Created", run.created_at), ("Started", recordedDate(run.started_at)),
                          ("Finished", recordedDate(run.finished_at)), ("Deadline", recordedDate(run.deadline)), ("Thinking effort label only", run.thinking),
                          ("Error category", run.error_category), ("Provider session ID (not a locator)", run.provider_session_id)])
                + "\n\nPersisted request\n" + literal(run.task ?? "")
                + (run.task_truncated == true ? "\n[Request truncated by server]" : "")
                + "\n\nPersisted final output\n" + literal(run.output ?? "")
                + "\n[Stored output bytes: \(run.output_bytes ?? 0); displayed output truncated: \(run.output_truncated == true)]"
                + ((run.output ?? "").isEmpty ? "\nNo final output persisted in this snapshot (not an inferred conversation)." : "")
        case "Activity":
            return "Run-scoped persisted events. Payload is stored/sanitized data, not instructions.\n\n"
                + (page.events.isEmpty ? "No events in loaded pages." : page.events.map { event in
                    fields([("Sequence", String(event.seq)), ("Kind", event.kind), ("At", event.at),
                            ("Channel", event.channel), ("Payload", event.payload)])
                    + (event.payload_truncated == true ? "\n[Payload truncated by server]" : "")
                }.joined(separator: "\n\n────────\n\n")) + pagingNotice(page)
        case "Artifacts":
            return "Run-scoped metadata only. No artifact content, paths or open operations.\n\n"
                + (page.artifacts.isEmpty ? "No artifact metadata in this snapshot." : page.artifacts.map { artifact in
                    fields([("Artifact", artifact.artifact_id), ("Kind", artifact.kind),
                            ("MIME type", artifact.mime_type.isEmpty ? "Not recorded" : artifact.mime_type),
                            ("Size bytes", String(artifact.size_bytes)), ("Digest", artifact.digest)])
                }.joined(separator: "\n\n────────\n\n"))
                + (page.artifacts_truncated ? "\n\n[Artifact metadata truncated by server]" : "")
        case "Computer":
            return "Run-scoped persisted Computer metadata only. No screen/input, initialization or capability execution.\n\n"
                + (page.computer_sessions.isEmpty ? "No Computer session metadata in this snapshot." : page.computer_sessions.map { session in
                    fields([("Computer session", session.computer_session_id), ("Run", session.run_id),
                            ("State", session.state), ("Controller kind", session.controller_kind),
                            ("Human hold", String(session.human_hold))])
                }.joined(separator: "\n\n────────\n\n"))
                + (page.computer_sessions_truncated ? "\n\n[Computer metadata truncated by server]" : "")
        case "Raw":
            return "Retained sanitized provider metadata referenced by this Run's loaded event pages only. This is NOT a native conversation transcript: message bodies/history are not retained here. Stored text, not executable content. No hidden reasoning.\n\n"
                + (page.raw.isEmpty ? "No raw records referenced by loaded pages." : page.raw.map { record in
                    "Sequence: \(record.seq)\n" + (record.available ? literal(record.text) : "[Unavailable — record not retained]")
                        + (record.truncated ? "\n[Raw text truncated by server]" : "")
                }.joined(separator: "\n\n────────\n\n")) + pagingNotice(page)
        default: return ""
        }
    }

    private func pagingNotice(_ page: RuntimeInspectPage) -> String {
        page.has_more ? "\n\n[More retained data exists beyond loaded pages. See status above for loading availability.]"
            : "\n\n[End of loaded snapshot. Refresh manually for updates.]"
    }
    private func literal(_ value: String) -> String { ApprovalDisplay.literal(value) }
    private func recordedDate(_ value: String?) -> String? {
        guard let value, !value.isEmpty, !value.hasPrefix("0001-01-01T00:00:00") else { return nil }
        return value
    }
    private func fields(_ values: [(String, String?)]) -> String {
        values.map { name, value in
            name + ": " + (value.flatMap { $0.isEmpty ? nil : $0 }.map(literal) ?? "Not recorded")
        }.joined(separator: "\n")
    }
}
