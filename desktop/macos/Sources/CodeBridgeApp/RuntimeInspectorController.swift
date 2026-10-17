import AppKit
import CodeBridgeIPC

/// Native persisted-data inspector with explicit signed operator controls; no Computer host.
final class RuntimeInspectorController: NSWindowController, NSTableViewDataSource, NSTableViewDelegate {
    typealias FetchRuns = (_ sessionID: String?, _ beforeRunID: String?) throws -> RuntimeRunsPage
    typealias FetchInspect = (_ runID: String, _ afterSeq: Int) throws -> RuntimeInspectPage
    typealias FetchHistory = (_ runID: String, _ cursor: String?) throws -> RuntimeHistoryPage
    typealias FetchModelPolicy = () throws -> RuntimeModelPolicyStatus
    typealias CancelRun = (_ runID: String) throws -> RuntimeCancelResult
    typealias RevokeGrant = (_ runID: String, _ grantID: String) throws -> RuntimeDelegateRevokeResult
    typealias ConfirmRevoke = (_ ticket: RuntimeDelegateControlTicket) -> Bool

    private let fetchRuns: FetchRuns
    private let fetchInspect: FetchInspect
    private let fetchHistory: FetchHistory
    private let fetchModelPolicy: FetchModelPolicy
    private let cancelRun: CancelRun
    private let revokeGrant: RevokeGrant
    private let confirmRevoke: ConfirmRevoke?
    private(set) var modelPolicy: RuntimeModelPolicyStatus?
    private(set) var modelPolicyLoading = false
    private(set) var modelPolicyError: String?
    private(set) var historyState = RuntimeHistoryState()
    private let worker: DispatchQueue
    private(set) var state = RuntimeInspectorState()
    private var sessionID: String?
    private var rendering = false
    private var renderedListRevision = -1
    private var renderedDetailRevision = -1
    private var browseGrantsController: RuntimeBrowseGrantsController?
    private let browseGrantsAvailable: Bool
    let browseGrantsButton = NSButton(title: "Manage Browse Grants…", target: nil, action: nil)

    let sessionField = NSTextField(string: "")
    let filterButton = NSButton(title: "Apply session", target: nil, action: nil)
    let refreshRunsButton = NSButton(title: "Refresh Runs", target: nil, action: nil)
    let moreRunsButton = NSButton(title: "Load More Runs", target: nil, action: nil)
    let refreshDetailButton = NSButton(title: "Refresh Selected Run", target: nil, action: nil)
    let moreEventsButton = NSButton(title: "Load More Activity / Raw", target: nil, action: nil)
    let refreshHistoryButton = NSButton(title: "Refresh Native History", target: nil, action: nil)
    let moreHistoryButton = NSButton(title: "Load More Native History", target: nil, action: nil)
    let modelPolicyButton = NSButton(title: "Refresh Model Policy", target: nil, action: nil)
    let cancelButton = NSButton(title: "Cancel Delegated Run", target: nil, action: nil)
    let revokeButton = NSButton(title: "Revoke Original Browse Grant…", target: nil, action: nil)
    let controlStatus = NSTextField(wrappingLabelWithString: "Controls require a fresh known delegated scope. No automatic approvals.")
    let historyStatus = NSTextField(wrappingLabelWithString: "Native history not loaded. Manual refresh only.")
    let listStatus = NSTextField(wrappingLabelWithString: "Not connected — use Refresh Runs.")
    let detailStatus = NSTextField(wrappingLabelWithString: "Select a Run.")
    let table = NSTableView()
    let tabs = NSTabView(frame: NSRect(x: 0, y: 0, width: 680, height: 500))
    private(set) var tabTexts: [String: NSTextView] = [:]

    init(fetchRuns: FetchRuns? = nil, fetchInspect: FetchInspect? = nil,
         fetchHistory: FetchHistory? = nil, fetchModelPolicy: FetchModelPolicy? = nil,
         cancelRun: CancelRun? = nil, revokeGrant: RevokeGrant? = nil, confirmRevoke: ConfirmRevoke? = nil,
         worker: DispatchQueue = DispatchQueue(label: "com.codebridge.runtime.inspector", qos: .userInitiated, attributes: .concurrent)) {
        let isolated = fetchRuns != nil || fetchInspect != nil || fetchHistory != nil || fetchModelPolicy != nil
            || cancelRun != nil || revokeGrant != nil || confirmRevoke != nil
        self.browseGrantsAvailable = !isolated
        self.fetchRuns = fetchRuns ?? (isolated
            ? { _, _ in throw RuntimeReadError.failed("No Runs reader injected in isolated inspector.") }
            : { try RuntimeReadClient().runs(sessionID: $0, before: $1) })
        self.fetchInspect = fetchInspect ?? (isolated
            ? { _, _ in throw RuntimeReadError.failed("No inspect reader injected in isolated inspector.") }
            : { try RuntimeReadClient().inspect(runID: $0, after: $1) })
        self.fetchHistory = fetchHistory ?? (isolated
            ? { _, _ in throw RuntimeReadError.failed("Native history unavailable in this isolated inspector (no reader injected).") }
            : { try RuntimeReadClient().history(runID: $0, cursor: $1) })
        self.fetchModelPolicy = fetchModelPolicy ?? (isolated
            ? { throw RuntimeReadError.failed("No model policy reader injected in isolated inspector.") }
            : { try RuntimeDelegateClient().modelPolicyStatus() })
        self.cancelRun = cancelRun ?? (isolated
            ? { _ in throw RuntimeReadError.failed("No cancel action injected in isolated inspector.") }
            : { try RuntimeDelegateClient().cancel(runID: $0) })
        self.revokeGrant = revokeGrant ?? (isolated
            ? { _, _ in throw RuntimeReadError.failed("No revoke action injected in isolated inspector.") }
            : { try RuntimeDelegateClient().revoke(runID: $0, grantID: $1) })
        self.confirmRevoke = confirmRevoke
        self.worker = worker
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1120, height: 740),
                              styleMask: [.titled, .closable, .miniaturizable, .resizable],
                              backing: .buffered, defer: false)
        window.title = "CodeBridge — Runtime Inspector"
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
            "Persisted Runtime data; manual refresh only. Delegated Cancel/Revoke require explicit operator actions and live server revalidation. No execution, automatic approvals, file opening or links. Stored control/format characters are escaped.")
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
        configure(browseGrantsButton, action: #selector(manageBrowseGrants), id: "runtime.browseGrants")
        browseGrantsButton.isEnabled = browseGrantsAvailable
        root.addArrangedSubview(browseGrantsButton)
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
        configure(modelPolicyButton, action: #selector(refreshModelPolicy), id: "runtime.modelPolicy")
        configure(cancelButton, action: #selector(cancelDelegatedRun), id: "runtime.cancelDelegate")
        configure(revokeButton, action: #selector(revokeDelegatedGrant), id: "runtime.revokeDelegate")
        let controls = NSStackView(views: [modelPolicyButton, cancelButton, revokeButton])
        controls.orientation = .horizontal; controls.spacing = 8
        detailPane.addArrangedSubview(controls)
        controlStatus.setAccessibilityIdentifier("runtime.controlStatus")
        detailPane.addArrangedSubview(controlStatus)
        configure(refreshHistoryButton, action: #selector(refreshHistory), id: "runtime.refreshHistory")
        configure(moreHistoryButton, action: #selector(loadMoreHistory), id: "runtime.moreHistory")
        let historyActions = NSStackView(views: [refreshHistoryButton, moreHistoryButton])
        historyActions.orientation = .horizontal; historyActions.spacing = 8
        detailPane.addArrangedSubview(historyActions)
        historyStatus.setAccessibilityIdentifier("runtime.historyStatus")
        detailPane.addArrangedSubview(historyStatus)
        tabs.setAccessibilityIdentifier("runtime.tabs")
        for title in ["Conversation", "Activity", "Artifacts", "Computer", "Raw", "Delegated Authority"] {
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
        for view in [detailStatus, controlStatus, tabs] {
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

    @objc func manageBrowseGrants() {
        guard browseGrantsAvailable else { return }
        if browseGrantsController == nil { browseGrantsController = RuntimeBrowseGrantsController() }
        browseGrantsController?.present()
    }

    @objc func applySession() {
        let value = sessionField.stringValue
        sessionID = value.isEmpty ? nil : value
        state.resetList()
        historyState.select(nil)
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
        historyState.select(runID)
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
                if let bound = self.historyState.page, bound.status == "available", let run = self.state.detail?.run,
                   bound.run_id != run.run_id || bound.session_id != run.session_id || bound.project_id != run.project_id
                    || bound.provider != run.provider || bound.provider_session_id != (run.provider_session_id ?? "") {
                    self.historyState.select(self.state.selectedRunID)
                }
                self.render()
            }
        }
    }

    @objc func refreshHistory() { loadHistory(append: false) }
    @objc func loadMoreHistory() { loadHistory(append: true) }
    private func loadHistory(append: Bool) {
        guard let run = state.detail?.run, run.run_id == state.selectedRunID,
              !state.detailStale, let ticket = historyState.begin(run: run, append: append) else { return }
        let fetch = fetchHistory
        render()
        worker.async { [weak self] in
            let result = Result { try fetch(run.run_id, ticket.cursor) }
            DispatchQueue.main.async {
                guard let self else { return }
                guard self.historyState.isCurrent(ticket) else { return }
                if let current = self.state.detail?.run, current.run_id == ticket.run.run_id,
                   current.session_id != ticket.run.session_id || current.project_id != ticket.run.project_id
                    || current.provider != ticket.run.provider || current.provider_session_id != ticket.run.provider_session_id {
                    self.historyState.select(self.state.selectedRunID)
                    self.render()
                    return
                }
                self.historyState.receive(result, ticket: ticket)
                self.render()
            }
        }
    }

    @objc func refreshModelPolicy() {
        guard !modelPolicyLoading else { return }
        modelPolicyLoading = true; modelPolicyError = nil
        let fetch = fetchModelPolicy
        render()
        worker.async { [weak self] in
            let result = Result { let policy = try fetch(); try policy.validate(); return policy }
            DispatchQueue.main.async {
                guard let self else { return }
                self.modelPolicyLoading = false
                switch result {
                case .success(let policy): self.modelPolicy = policy
                case .failure(let error): self.modelPolicyError = String(describing: error)
                }
                self.render()
            }
        }
    }

    @objc func cancelDelegatedRun() { beginControl(.cancel) }
    @objc func revokeDelegatedGrant() { beginControl(.revoke) }

    private func beginControl(_ action: RuntimeDelegateAction) {
        guard let ticket = state.controlTarget(action), state.beginControl(ticket) else { render(); return }
        let fetch = fetchInspect
        render()
        // Read the original target, never whichever row is selected when the worker executes.
        worker.async { [weak self] in
            let result = Result { try fetch(ticket.run.run_id, 0) }
            DispatchQueue.main.async {
                guard let self else { return }
                do {
                    let fresh = try self.state.prepareControl(ticket, page: result.get())
                    if action == .revoke && !(self.confirmRevoke?(fresh) ?? self.presentRevokeConfirmation(fresh)) {
                        self.state.finishControl(fresh, result: .success("Revocation not submitted. Refresh manually before another control."))
                        self.render()
                        return
                    }
                    guard self.state.isCurrentControl(fresh) else { throw RuntimeReadError.failed("Selection changed; no control submitted.") }
                    self.submitControl(fresh)
                } catch {
                    self.state.finishControl(ticket, result: .failure(error))
                    self.render()
                }
            }
        }
    }

    private func submitControl(_ ticket: RuntimeDelegateControlTicket) {
        guard ticket.action == .revoke else { executeControl(ticket); return }
        let fetch = fetchInspect
        worker.async { [weak self] in
            let result = Result { try fetch(ticket.run.run_id, 0) }
            DispatchQueue.main.async {
                guard let self else { return }
                do {
                    // Reviewing a modal has no arbitrary local TTL. Recheck the original
                    // confirmed binding and full fanout, then Core revalidates at submission.
                    let current = try self.state.prepareControl(ticket, page: result.get())
                    guard current.authority.affected_run_ids == ticket.authority.affected_run_ids,
                          current.authority.affected_run_count == ticket.authority.affected_run_count else {
                        throw RuntimeReadError.failed("Confirmed fanout changed. Refresh and confirm again; no revoke submitted.")
                    }
                    self.executeControl(ticket)
                } catch {
                    self.state.finishControl(ticket, result: .failure(error))
                    self.render()
                }
            }
        }
    }

    private func executeControl(_ ticket: RuntimeDelegateControlTicket) {
        guard state.isCurrentControl(ticket) else { return }
        let cancel = cancelRun, revoke = revokeGrant
        render()
        worker.async { [weak self] in
            let result: Result<String, Error> = Result {
                if ticket.action == .cancel {
                    let response = try cancel(ticket.run.run_id)
                    try response.validate(runID: ticket.run.run_id)
                    return "Cancel acknowledged: \(response.status); cleanup " + (response.cleanup_complete ? "complete." : "NOT confirmed complete.") + " Refresh manually."
                }
                guard let grantID = ticket.authority.grant?.id else { throw RuntimeReadError.failed("Unknown original grant.") }
                let response = try revoke(ticket.run.run_id, grantID)
                try response.validate(grantID: grantID)
                return "Original grant \(grantID) revoked; \(response.affected_run_ids.count) affected Runs reported; cleanup "
                    + (response.cleanup_complete ? "complete." : "NOT confirmed complete.") + " Refresh manually."
            }
            DispatchQueue.main.async {
                guard let self else { return }
                self.state.finishControl(ticket, result: result)
                self.render()
            }
        }
    }

    private func presentRevokeConfirmation(_ ticket: RuntimeDelegateControlTicket) -> Bool {
        let alert = NSAlert()
        alert.messageText = "Revoke the original browse grant?"
        alert.informativeText = "Review the complete original scope and affected delegated Runs. This is not only a cancellation of the selected task."
        alert.alertStyle = .warning
        alert.addButton(withTitle: "Keep Grant")
        alert.addButton(withTitle: "Revoke Original Grant")
        let text = NSTextView(frame: NSRect(x: 0, y: 0, width: 600, height: 420))
        text.isEditable = false; text.isSelectable = true; text.isRichText = false
        text.isAutomaticLinkDetectionEnabled = false
        text.string = ticket.authority.confirmation(run: ticket.run)
        text.setAccessibilityIdentifier("runtime.revokeConfirmation.scope")
        let scroll = NSScrollView(frame: text.frame)
        scroll.hasVerticalScroller = true; scroll.documentView = text
        text.isVerticallyResizable = true; text.autoresizingMask = [.width]
        text.textContainer?.widthTracksTextView = true
        alert.accessoryView = scroll
        return alert.runModal() == .alertSecondButtonReturn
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
        refreshDetailButton.isEnabled = state.selectedRunID != nil && !state.detailLoading && state.controlInFlight == nil
        moreEventsButton.isEnabled = state.canAppendDetail && state.controlInFlight == nil
        refreshHistoryButton.isEnabled = state.detail != nil && !state.detailStale && !historyState.loading
        moreHistoryButton.isEnabled = historyState.canAppend && !state.detailStale
        modelPolicyButton.isEnabled = !modelPolicyLoading
        cancelButton.isEnabled = state.controlTarget(.cancel) != nil
        revokeButton.isEnabled = state.controlTarget(.revoke) != nil
        controlStatus.stringValue = state.controlMessage.map(literal)
            ?? "Only known, untruncated delegated scopes support controls. Cancel/Revoke reread the original Run; no automatic approval or retry."
        historyStatus.stringValue = nativeHistoryStatus()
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
        tabTexts["Conversation"]?.string = content(for: "Conversation")
        tabTexts["Delegated Authority"]?.string = delegatedAuthorityContent()
    }

    func content(for tab: String) -> String {
        guard let page = state.detail else {
            return state.detailLoading ? "Loading…" : "No successful detail loaded. Select a Run or Refresh; failures do not mean empty data."
        }
        let run = page.run
        switch tab {
        case "Conversation":
            return "Persisted request + final result only. This is NOT a full intermediate/native conversation transcript. No hidden reasoning is displayed. Native provider-session history is separated below.\n\n"
                + fields([("Run", run.run_id), ("Session", run.session_id), ("Project", run.project_id),
                          ("Provider", run.provider), ("Model", run.model), ("Role", run.role), ("Autonomy", run.autonomy),
                          ("Status", run.status), ("Created", run.created_at), ("Started", recordedDate(run.started_at)),
                          ("Finished", recordedDate(run.finished_at)), ("Deadline", recordedDate(run.deadline)), ("Thinking effort label only", run.thinking),
                          ("Error category", run.error_category), ("Provider session ID (not a locator)", run.provider_session_id)])
                + "\n\nPersisted request\n" + literal(run.task ?? "")
                + (run.task_truncated == true ? "\n[Request truncated by server]" : "")
                + "\n\nPersisted final output\n" + literal(run.output ?? "")
                + "\n[Stored output bytes: \(run.output_bytes ?? 0); displayed output truncated: \(run.output_truncated == true)]"
                + ((run.output ?? "").isEmpty ? "\nNo final output persisted in this snapshot (not an inferred conversation)." : "")
                + "\n\n──────── Native provider-session history ────────\n\n" + nativeHistoryContent()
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

    private func delegatedAuthorityContent() -> String {
        var lines = ["ModelPolicy is configuration metadata, not Browser/provider qualification or a grant. No probes or automatic approvals are performed."]
        if modelPolicyLoading { lines.append("Loading configured policy…") }
        if let error = modelPolicyError { lines.append("Policy failed / unknown; any displayed configuration is stale: " + literal(error)) }
        if let policy = modelPolicy {
            lines.append(fields([("Configured role", policy.role), ("Enabled", String(policy.enabled)),
                ("Provider", policy.provider), ("Model", policy.model), ("Thinking", policy.thinking),
                ("Task byte ceiling", String(policy.max_task_bytes)), ("Wall seconds ceiling", String(policy.max_wall_seconds)),
                ("Binding revision", policy.binding_revision), ("Runtime qualification (server metadata only)", policy.qualification)]))
        } else { lines.append("Model policy not loaded. Use Refresh Model Policy; unavailable is not disabled or qualified.") }
        guard let page = state.detail else { return lines.joined(separator: "\n\n") }
        lines.append(fields([("Role", page.run.role), ("Effective provider", page.run.provider), ("Effective model", page.run.model),
            ("Thinking", page.run.thinking), ("Termination reason", page.run.error_category)]))
        if state.detailStale { lines.append("STALE: cached authority does not enable controls. Refresh Selected Run.") }
        if let authority = page.delegated_authority {
            lines.append(fields([("Binding revision", authority.binding_revision), ("BrowserSession", authority.browser_session_id),
                ("Profile", authority.profile_id), ("Canonical site group", authority.site), ("Deadline", authority.deadline)]))
            lines.append(fields([("Authority version", String(authority.version)), ("State", authority.state), ("Reason", authority.reason),
                ("Remaining wall seconds at server snapshot (not cleanup guarantee)", String(authority.remaining_seconds))]))
            lines.append(authority.confirmation(run: page.run))
            if !authority.isKnown { lines.append("UNKNOWN authority: no controls. A read response never grants permission.") }
            if authority.affected_runs_truncated { lines.append("TRUNCATED affected Run scope: confirmation and controls blocked; refresh required.") }
        } else { lines.append("No delegated authority projection (ordinary/legacy Run or unsupported daemon). No delegated controls.") }
        return lines.joined(separator: "\n\n")
    }

    private func nativeHistoryStatus() -> String {
        var lines = ["Provider-session native history · supported partial projection, not guaranteed complete or per-Run; may span continuations."]
        if historyState.loading { lines.append("Loading native history…") }
        if historyState.stale { lines.append("Stale / not loaded. Any retained native rows are not current.") }
        if let error = historyState.error { lines.append("Native history unavailable / incompatible: " + literal(error)) }
        if historyState.requiresRefresh { lines.append("Replacement native history refresh required before append.") }
        if historyState.limitReached { lines.append("Local display limit: 500 rows / 2 MiB. Cursor only advances for retained pages; refresh to restart.") }
        if let page = historyState.page {
            lines.append("Native history server time: " + literal(page.server_time))
            if page.status == "unavailable" { lines.append("Unavailable: " + literal(page.reason) + " (not empty or complete history).") }
            else {
                lines.append("\(page.entries.count) native rows retained. " + (page.source_eof ? "Source EOF reached; this partial projection is NOT guaranteed full history. Refresh manually for updates." : "More source records remain outside loaded pages."))
                if page.truncated { lines.append("Server truncated rows/bytes; filtered or truncated source records may have been advanced past.") }
            }
        } else { lines.append("Manual Refresh Native History to read; selecting a Run never reads native history automatically.") }
        return lines.joined(separator: "\n")
    }

    private func nativeHistoryContent() -> String {
        var content = nativeHistoryStatus()
        guard let page = historyState.page else { return content }
        content += "\n\n" + fields([("Bound Run", page.run_id), ("Session", page.session_id),
            ("Project", page.project_id), ("Provider", page.provider), ("Provider session ID (not a locator)", page.provider_session_id)])
        if page.status != "available" { return content }
        if page.entries.isEmpty { content += "\nNo supported rows in loaded source records (not proof of empty full history)." }
        for row in page.entries {
            content += "\n\n────────\n\n" + fields([("Source sequence", String(row.sequence)), ("Row index", String(row.index)),
                ("Kind", row.kind), ("Role", row.role), ("At", recordedDate(row.at)), ("Tool", row.tool_name),
                ("Tool call ID", row.tool_call_id), ("Status", row.status)])
                + "\nText: " + (row.text.isEmpty ? "[Not recorded]" : literal(row.text))
                + (row.truncated ? "\n[Native row truncated by server]" : "")
        }
        return content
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

/// Exact non-Once browse retirement is independent of Run selection and role
/// enablement. A failed first admission must not require a fabricated Run pin.
final class RuntimeBrowseGrantsController: NSWindowController {
    typealias Fetch = (String?) throws -> RuntimeBrowseGrantsPage
    typealias Revoke = (RuntimeBrowseGrantStatus) throws -> RuntimeDelegateRevokeResult
    private let fetch: Fetch
    private let revoke: Revoke
    private let confirm: ((RuntimeBrowseGrantStatus) -> Bool)?
    private let worker: DispatchQueue
    private var cursor: String?
    private var generation = 0
    private(set) var page: RuntimeBrowseGrantsPage?
    private(set) var busy = false
    private(set) var stale = true
    let selection = NSPopUpButton()
    let refreshButton = NSButton(title: "Refresh Browse Grants", target: nil, action: nil)
    let nextButton = NSButton(title: "Next Page", target: nil, action: nil)
    let firstButton = NSButton(title: "First Page", target: nil, action: nil)
    let revokeButton = NSButton(title: "Revoke Exact Browse Grant…", target: nil, action: nil)
    let status = NSTextField(wrappingLabelWithString: "Not loaded. No permissions are granted here.")
    let details = NSTextView()

    init(fetch: Fetch? = nil, revoke: Revoke? = nil,
         confirm: ((RuntimeBrowseGrantStatus) -> Bool)? = nil,
         worker: DispatchQueue = DispatchQueue(label: "com.codebridge.runtime.browse-grants")) {
        let isolated = fetch != nil || revoke != nil || confirm != nil
        self.fetch = fetch ?? (isolated ? { _ in throw RuntimeReadError.failed("No isolated grant reader.") }
            : { try RuntimeDelegateClient().browseGrants(after: $0) })
        self.revoke = revoke ?? (isolated ? { _ in throw RuntimeReadError.failed("No isolated retirement action.") }
            : { try RuntimeDelegateClient().revokeBrowseGrant($0) })
        self.confirm = confirm
        self.worker = worker
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 900, height: 680),
            styleMask: [.titled, .closable, .resizable], backing: .buffered, defer: false)
        window.title = "CodeBridge — Exact Browse Grants"
        window.isReleasedWhenClosed = false
        super.init(window: window)
        let root = NSStackView()
        root.orientation = .vertical; root.alignment = .leading; root.spacing = 10
        root.translatesAutoresizingMaskIntoConstraints = false
        window.contentView?.addSubview(root)
        if let content = window.contentView {
            NSLayoutConstraint.activate([root.leadingAnchor.constraint(equalTo: content.leadingAnchor, constant: 14),
                root.trailingAnchor.constraint(equalTo: content.trailingAnchor, constant: -14),
                root.topAnchor.constraint(equalTo: content.topAnchor, constant: 14),
                root.bottomAnchor.constraint(equalTo: content.bottomAnchor, constant: -14)])
        }
        let disclosure = NSTextField(wrappingLabelWithString: "Signed same-user operator management of exact non-Once browser.browse grants only. Includes closed/archived Sessions and expired/revoked grants. Not a general permission manager. Role may remain disabled. Manual refresh; bounded pages of at most 100 candidates.")
        root.addArrangedSubview(disclosure)
        let actions = NSStackView(views: [refreshButton, firstButton, nextButton, revokeButton])
        actions.spacing = 8
        for (button, action) in [(refreshButton, #selector(refresh)), (firstButton, #selector(firstPage)),
                                 (nextButton, #selector(nextPage)), (revokeButton, #selector(retire))] {
            button.target = self; button.action = action; button.bezelStyle = .rounded
        }
        root.addArrangedSubview(actions)
        selection.target = self; selection.action = #selector(selected)
        selection.setAccessibilityIdentifier("runtime.browseGrants.selection")
        root.addArrangedSubview(selection)
        status.setAccessibilityIdentifier("runtime.browseGrants.status")
        root.addArrangedSubview(status)
        details.isEditable = false; details.isSelectable = true; details.isRichText = false
        details.isAutomaticLinkDetectionEnabled = false; details.isAutomaticDataDetectionEnabled = false
        details.font = .monospacedSystemFont(ofSize: 12, weight: .regular)
        let scroll = NSScrollView()
        scroll.hasVerticalScroller = true; scroll.documentView = details
        root.addArrangedSubview(scroll)
        for view in [disclosure, selection, status, scroll] { view.widthAnchor.constraint(equalTo: root.widthAnchor).isActive = true }
        scroll.heightAnchor.constraint(greaterThanOrEqualToConstant: 450).isActive = true
        render()
    }

    required init?(coder: NSCoder) { fatalError("Exact browse manager requires readers") }
    func present() { showWindow(nil); if page == nil && !busy { refresh() } }
    @objc func firstPage() { guard !busy else { return }; cursor = nil; refresh() }
    @objc func nextPage() { guard !busy, let page, page.has_more else { return }; cursor = page.next_after; refresh() }
    @objc func refresh() {
        guard !busy else { return }
        busy = true; stale = true; generation += 1
        let ticket = generation, cursor = cursor, fetch = fetch
        status.stringValue = "Loading; previous scope is not actionable."
        render()
        worker.async { [weak self] in
            let result = Result { let value = try fetch(cursor); try value.validate(after: cursor); return value }
            DispatchQueue.main.async {
                guard let self, self.generation == ticket else { return }
                self.busy = false
                switch result {
                case .success(let value):
                    self.page = value; self.stale = false
                    self.selection.removeAllItems()
                    self.selection.addItems(withTitles: value.grants.map { ApprovalDisplay.literal($0.target.grant_id + " — " + $0.state + " / " + $0.session_status) })
                    self.status.stringValue = "\(value.grants.count) exact grants; \(value.unsupported_count) unsupported browse authorities on this page. "
                        + (value.unsupported_count > 0 ? "STOP activation: map unsupported authority to its own authorized retirement path. " : "")
                        + (value.has_more ? "More candidates: Next Page. All pages must be reviewed." : "End of this paged snapshot; not a global readiness verdict.")
                case .failure:
                    self.page = nil; self.selection.removeAllItems()
                    self.status.stringValue = "Unknown: signed status unavailable, refused or incompatible. No retirement confirmed."
                }
                self.render()
            }
        }
    }
    @objc func selected() { render() }
    private var selectedGrant: RuntimeBrowseGrantStatus? {
        guard let page, page.grants.indices.contains(selection.indexOfSelectedItem) else { return nil }
        return page.grants[selection.indexOfSelectedItem]
    }
    private func render() {
        refreshButton.isEnabled = !busy; firstButton.isEnabled = !busy
        nextButton.isEnabled = !busy && !stale && page?.has_more == true
        selection.isEnabled = !busy && !stale
        revokeButton.isEnabled = !busy && !stale && selectedGrant.map { !$0.affected_runs_truncated } == true
        details.string = selectedGrant?.confirmation ?? "No exact authority selected. Legacy/unrelated grants are not managed by this surface."
    }
    @objc func retire() {
        guard !busy, !stale, let original = selectedGrant, !original.affected_runs_truncated else { return }
        let accepted: Bool
        if let confirm { accepted = confirm(original) }
        else {
            let alert = NSAlert(); alert.messageText = "Permanently revoke this exact browse grant?"
            alert.informativeText = original.confirmation
            alert.addButton(withTitle: "Revoke Exact Grant"); alert.addButton(withTitle: "Cancel")
            accepted = alert.runModal() == .alertFirstButtonReturn
        }
        guard accepted else { return }
        busy = true; stale = true; generation += 1
        let ticket = generation, cursor = cursor, fetch = fetch, revoke = revoke
        status.stringValue = "Revalidating exact identity and complete impact; no new dispatch is authorized."
        render()
        worker.async { [weak self] in
            let result = Result {
                let fresh = try fetch(cursor); try fresh.validate(after: cursor)
                guard let current = fresh.grants.first(where: { $0.target.grant_id == original.target.grant_id }),
                      current == original, !current.affected_runs_truncated else {
                    throw RuntimeReadError.failed("Authority or impact changed. Refresh and confirm again.")
                }
                let value = try revoke(current); try value.validate(grantID: original.target.grant_id)
                return value
            }
            DispatchQueue.main.async {
                guard let self, self.generation == ticket else { return }
                self.busy = false
                self.page = nil; self.selection.removeAllItems()
                switch result {
                case .success(let value):
                    self.status.stringValue = value.cleanup_complete ? "Exact grant durably revoked; affected delegated Runs drained. Refresh for current state."
                        : "Exact revoke recorded; cleanup UNKNOWN. Keep admission closed; refresh before any further action."
                case .failure:
                    self.status.stringValue = "Retirement UNKNOWN or stale/refused. No success assumed. Refresh and confirm scope again; never retry execution."
                }
                self.render()
            }
        }
    }
}
