import AppKit
import CodeBridgeIPC
import SwiftUI

// MARK: - Flattened Virtualized Transcript Row Model

enum TranscriptTableRow: Equatable {
    case topMargin
    case telemetryDrawer(stats: RuntimeToolCallStats, selectedToolFilter: String)
    case loadOlderButton(isLoading: Bool)
    case turnHeader(TurnHeaderRowModel)
    case step(StepRowModel)
    case expandedDrawer(ExpandedDrawerRowModel)
    case turnSpacer(turnID: String)
    case bottomMargin

    struct TurnHeaderRowModel: Equatable {
        let turnID: String
        let caller: CallerDisplayInfo
        let accountNote: String?
        let rawClientToShow: String?
        let hostBadgeLabel: String?
        let hostBadgeIsLocal: Bool
        let workspace: String?
        let stepCount: Int
        let totalTokens: Int
        let totalDurationMS: Int
        let startedAt: String
        let twoLineHeader: Bool
    }

    struct StepRowModel: Equatable {
        let turnID: String
        let item: RuntimeToolCallSummary
        let isFirstInTurn: Bool
        let isLastInTurn: Bool
        let isExpanded: Bool
        let showToolBadge: Bool
        let hasErrorPreview: Bool
    }

    struct ExpandedDrawerRowModel: Equatable {
        let turnID: String
        let callID: String
        let isLastInTurn: Bool
        let detail: RuntimeToolCallDetail?
        let isLoading: Bool
        let detailError: String?
    }

    static func build(
        turns: [AgentTurnGroup],
        viewModel: RecordsViewModel,
        paneWidth: CGFloat
    ) -> [TranscriptTableRow] {
        var rows: [TranscriptTableRow] = []
        let estSteps = turns.reduce(0) { $0 + $1.calls.count }
        rows.reserveCapacity(turns.count * 2 + estSteps + viewModel.expandedCallIDs.count + 4)

        if viewModel.showTelemetryPanel {
            rows.append(.telemetryDrawer(stats: viewModel.stats, selectedToolFilter: viewModel.selectedToolFilter))
        }
        rows.append(.topMargin)
        if viewModel.callsHasMore && viewModel.chronologicalOrder {
            rows.append(.loadOlderButton(isLoading: viewModel.callsLoading))
        }

        let twoLineHeader = AgentTranscriptLayout.usesTwoLineTurnHeader(paneWidth: paneWidth)
        let showToolBadge = AgentTranscriptLayout.showsToolBadge(paneWidth: paneWidth)
        let multiHosts = viewModel.availableHostFilters.count > 1
        let hasActiveSession = viewModel.activeSession != nil

        for (tIdx, turn) in turns.enumerated() {
            let caller = turn.callerDisplay
            let rawClient = (turn.clientName ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            let accountNote = RecordsViewModel.extractClientAccountNote(rawClient)
            let showRawClient = accountNote == nil
                && !rawClient.isEmpty
                && rawClient.lowercased() != caller.label.lowercased()
                && !rawClient.lowercased().hasPrefix("codebridge-embedded-hub")
                && !rawClient.lowercased().hasPrefix("codebridged-hub-link")
            let isLocalHost = viewModel.isLocalHost(turn.hostID)
            let showHostBadge = multiHosts || (turn.hostID?.isEmpty == false && !isLocalHost)
            let hostBadgeLabel = showHostBadge ? viewModel.hostDisplayLabel(for: turn.hostID) : nil
            let workspace = (!hasActiveSession && turn.workspace?.isEmpty == false) ? turn.workspace : nil

            rows.append(.turnHeader(TurnHeaderRowModel(
                turnID: turn.id,
                caller: caller,
                accountNote: accountNote,
                rawClientToShow: showRawClient ? rawClient : nil,
                hostBadgeLabel: hostBadgeLabel,
                hostBadgeIsLocal: isLocalHost,
                workspace: workspace,
                stepCount: turn.calls.count,
                totalTokens: turn.totalTokens,
                totalDurationMS: turn.totalDurationMS,
                startedAt: turn.startedAt,
                twoLineHeader: twoLineHeader
            )))

            let lastIdx = turn.calls.count - 1
            for (idx, item) in turn.calls.enumerated() {
                let isExpanded = viewModel.expandedCallIDs.contains(item.call_id)
                let isLast = (idx == lastIdx)
                let hasErrPreview = !isExpanded && item.status != "ok" && (item.result_preview?.isEmpty == false)
                rows.append(.step(StepRowModel(
                    turnID: turn.id,
                    item: item,
                    isFirstInTurn: idx == 0,
                    isLastInTurn: isLast,
                    isExpanded: isExpanded,
                    showToolBadge: showToolBadge,
                    hasErrorPreview: hasErrPreview
                )))
                if isExpanded {
                    rows.append(.expandedDrawer(ExpandedDrawerRowModel(
                        turnID: turn.id,
                        callID: item.call_id,
                        isLastInTurn: isLast,
                        detail: viewModel.detailsByID[item.call_id],
                        isLoading: viewModel.loadingDetailIDs.contains(item.call_id),
                        detailError: viewModel.detailErrorsByID[item.call_id]
                    )))
                }
            }

            if tIdx < turns.count - 1 {
                rows.append(.turnSpacer(turnID: turn.id))
            }
        }

        if viewModel.callsHasMore && !viewModel.chronologicalOrder {
            rows.append(.loadOlderButton(isLoading: viewModel.callsLoading))
        }
        rows.append(.bottomMargin)
        return rows
    }
}

// MARK: - SwiftUI Bridge for Native AppKit Virtualized Transcript Table

struct AgentTranscriptTableView: NSViewRepresentable {
    @ObservedObject var viewModel: RecordsViewModel
    let paneWidth: CGFloat
    let reduceMotion: Bool
    let reduceTransparency: Bool
    let onTriggerLoadMore: () -> Void
    let onNearLatestChanged: (Bool) -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator()
    }

    func makeNSView(context: Context) -> NSScrollView {
        let scrollView = NSScrollView()
        scrollView.hasVerticalScroller = true
        scrollView.hasHorizontalScroller = false
        scrollView.autohidesScrollers = true
        scrollView.drawsBackground = false
        scrollView.borderType = .noBorder
        scrollView.contentView.drawsBackground = false
        scrollView.contentView.postsBoundsChangedNotifications = true

        let tableView = TranscriptNSTableView()
        tableView.headerView = nil
        tableView.backgroundColor = .clear
        tableView.selectionHighlightStyle = .none
        tableView.intercellSpacing = NSSize(width: 0, height: 0)
        tableView.usesAutomaticRowHeights = false
        tableView.focusRingType = .none
        tableView.allowsColumnSelection = false
        tableView.allowsMultipleSelection = false
        tableView.allowsEmptySelection = true
        tableView.columnAutoresizingStyle = .uniformColumnAutoresizingStyle
        tableView.wantsLayer = true

        let column = NSTableColumn(identifier: NSUserInterfaceItemIdentifier("transcript"))
        column.resizingMask = .autoresizingMask
        column.minWidth = 200
        tableView.addTableColumn(column)

        let coordinator = context.coordinator
        tableView.delegate = coordinator
        tableView.dataSource = coordinator
        tableView.hoverCallback = { [weak coordinator] row in
            coordinator?.updateHoveredRow(row)
        }
        tableView.contextMenuBuilder = { [weak coordinator] row in
            coordinator?.contextMenu(forRow: row)
        }

        scrollView.documentView = tableView
        coordinator.attach(scrollView: scrollView, tableView: tableView)
        updateCoordinator(coordinator, scrollView: scrollView)
        return scrollView
    }

    func updateNSView(_ scrollView: NSScrollView, context: Context) {
        updateCoordinator(context.coordinator, scrollView: scrollView)
    }

    private func updateCoordinator(_ coordinator: Coordinator, scrollView: NSScrollView) {
        let effectiveWidth = max(360, scrollView.contentView.bounds.width > 40 ? scrollView.contentView.bounds.width : paneWidth)
        let rows = TranscriptTableRow.build(
            turns: viewModel.cachedVisibleTurns,
            viewModel: viewModel,
            paneWidth: effectiveWidth
        )
        let anchorKey = Coordinator.AnchorKey(
            sidebar: viewModel.sidebarSelection,
            appFilter: viewModel.selectedAppFilterKey,
            chronological: viewModel.chronologicalOrder
        )
        coordinator.apply(
            rows: rows,
            anchorKey: anchorKey,
            showTelemetryPanel: viewModel.showTelemetryPanel,
            newestCallID: viewModel.calls.first?.call_id,
            callCount: viewModel.calls.count,
            autoRefreshEnabled: viewModel.autoRefreshEnabled,
            chronologicalOrder: viewModel.chronologicalOrder,
            canAutoLoadOlder: { [weak viewModel] in
                guard let vm = viewModel else { return false }
                return vm.callsHasMore && vm.callsNextCursor > 0 && !vm.callsLoading && !vm.callsRefreshInFlight
            },
            reduceTransparency: reduceTransparency,
            onToggleCall: { [weak viewModel] callID in
                viewModel?.toggleCallExpanded(callID)
            },
            onRetryDetail: { [weak viewModel] callID in
                viewModel?.ensureDetailLoaded(callID, force: true)
            },
            onDeleteCall: { [weak viewModel] callID in
                viewModel?.deleteToolCall(callID)
            },
            onSelectTool: { [weak viewModel] tool in
                guard let vm = viewModel else { return }
                vm.selectedToolFilter = tool
                vm.refreshToolCalls(preserveSelection: false)
            },
            onCloseTelemetry: { [weak viewModel] in
                viewModel?.showTelemetryPanel = false
            },
            onTriggerLoadMore: onTriggerLoadMore,
            onNearLatestChanged: onNearLatestChanged
        )
    }

    // MARK: - Coordinator

    final class Coordinator: NSObject, NSTableViewDataSource, NSTableViewDelegate {
        struct AnchorKey: Equatable {
            let sidebar: RecordsSidebarSelection
            let appFilter: String
            let chronological: Bool
        }

        private weak var scrollView: NSScrollView?
        private weak var tableView: TranscriptNSTableView?

        private var rows: [TranscriptTableRow] = []
        private var lastAnchorKey: AnchorKey?
        private var lastShowTelemetry = false
        private var lastNewestCallID: String?
        private var lastCallCount = 0
        private var chronologicalOrder = true
        private var autoRefreshEnabled = false
        private var reduceTransparency = false
        private var isNearLatestEdge = true
        private var scrollToLatestPending = true
        private var pendingPrepend: (oldDocHeight: CGFloat, oldClipY: CGFloat, oldCallCount: Int)?
        private var lastAutoLoadAt: Date = .distantPast
        private var hoveredRow: Int = -1
        private var drawerHeightsByCallID: [String: CGFloat] = [:]
        private var telemetryMeasuredHeight: CGFloat = 240
        private var lastLayoutWidth: CGFloat = 0

        private var canAutoLoadOlder: (() -> Bool)?
        private var onToggleCall: ((String) -> Void)?
        private var onRetryDetail: ((String) -> Void)?
        private var onDeleteCall: ((String) -> Void)?
        private var onSelectTool: ((String) -> Void)?
        private var onCloseTelemetry: (() -> Void)?
        private var onTriggerLoadMore: (() -> Void)?
        private var onNearLatestChanged: ((Bool) -> Void)?

        deinit {
            NotificationCenter.default.removeObserver(self)
        }

        fileprivate func attach(scrollView: NSScrollView, tableView: TranscriptNSTableView) {
            self.scrollView = scrollView
            self.tableView = tableView
            let nc = NotificationCenter.default
            nc.addObserver(self, selector: #selector(handleLiveScroll(_:)), name: NSScrollView.didLiveScrollNotification, object: scrollView)
            nc.addObserver(self, selector: #selector(handleLiveScroll(_:)), name: NSScrollView.didEndLiveScrollNotification, object: scrollView)
            nc.addObserver(self, selector: #selector(handleBoundsDidChange(_:)), name: NSView.boundsDidChangeNotification, object: scrollView.contentView)
            scrollView.contentView.postsFrameChangedNotifications = true
            nc.addObserver(self, selector: #selector(handleClipFrameDidChange(_:)), name: NSView.frameDidChangeNotification, object: scrollView.contentView)
        }

        func apply(
            rows nextRows: [TranscriptTableRow],
            anchorKey: AnchorKey,
            showTelemetryPanel: Bool,
            newestCallID: String?,
            callCount: Int,
            autoRefreshEnabled: Bool,
            chronologicalOrder: Bool,
            canAutoLoadOlder: @escaping () -> Bool,
            reduceTransparency: Bool,
            onToggleCall: @escaping (String) -> Void,
            onRetryDetail: @escaping (String) -> Void,
            onDeleteCall: @escaping (String) -> Void,
            onSelectTool: @escaping (String) -> Void,
            onCloseTelemetry: @escaping () -> Void,
            onTriggerLoadMore: @escaping () -> Void,
            onNearLatestChanged: @escaping (Bool) -> Void
        ) {
            self.canAutoLoadOlder = canAutoLoadOlder
            self.onToggleCall = onToggleCall
            self.onRetryDetail = onRetryDetail
            self.onDeleteCall = onDeleteCall
            self.onSelectTool = onSelectTool
            self.onCloseTelemetry = onCloseTelemetry
            self.onTriggerLoadMore = onTriggerLoadMore
            self.onNearLatestChanged = onNearLatestChanged
            self.autoRefreshEnabled = autoRefreshEnabled
            self.chronologicalOrder = chronologicalOrder

            let anchorChanged = (lastAnchorKey != anchorKey)
            let telemetryJustOpened = (!lastShowTelemetry && showTelemetryPanel)
            let newestChanged = (lastNewestCallID != nil && newestCallID != lastNewestCallID)
            let transparencyChanged = (self.reduceTransparency != reduceTransparency)
            let rowsChanged = (self.rows != nextRows)

            self.reduceTransparency = reduceTransparency
            self.lastAnchorKey = anchorKey
            self.lastShowTelemetry = showTelemetryPanel
            self.lastNewestCallID = newestCallID
            self.lastCallCount = callCount

            guard let tv = tableView, let sv = scrollView else {
                self.rows = nextRows
                return
            }

            if anchorChanged {
                pendingPrepend = nil
                hoveredRow = -1
                drawerHeightsByCallID.removeAll()
                scrollToLatestPending = true
            }

            let isPrependUpdate = (pendingPrepend != nil && callCount > (pendingPrepend?.oldCallCount ?? Int.max))
            if rowsChanged || transparencyChanged {
                let savedClipY = sv.contentView.bounds.origin.y
                let savedDocH = tv.frame.height
                self.rows = nextRows
                syncColumnWidth()
                tv.reloadData()
                tv.layoutSubtreeIfNeeded()

                if isPrependUpdate, let anchor = pendingPrepend {
                    let newDocH = tv.frame.height
                    let delta = newDocH - anchor.oldDocHeight
                    pendingPrepend = nil
                    if delta > 1 {
                        let clipH = sv.contentView.bounds.height
                        let maxY = max(0, newDocH - clipH)
                        let targetY = min(max(0, anchor.oldClipY + delta), maxY)
                        sv.contentView.scroll(to: NSPoint(x: 0, y: targetY))
                        sv.reflectScrolledClipView(sv.contentView)
                    }
                } else if telemetryJustOpened {
                    scrollToLatestPending = false
                    sv.contentView.scroll(to: NSPoint(x: 0, y: 0))
                    sv.reflectScrolledClipView(sv.contentView)
                } else if anchorChanged || scrollToLatestPending {
                    scrollToLatestEdge()
                } else if newestChanged && autoRefreshEnabled && isNearLatestEdge {
                    scrollToLatestEdge()
                } else if savedDocH > 0 {
                    // Keep viewport clamped cleanly when rows collapse near the bottom
                    let newDocH = tv.frame.height
                    let clipH = sv.contentView.bounds.height
                    let maxY = max(0, newDocH - clipH)
                    if savedClipY > maxY {
                        sv.contentView.scroll(to: NSPoint(x: 0, y: maxY))
                        sv.reflectScrolledClipView(sv.contentView)
                    }
                }
            } else if telemetryJustOpened {
                scrollToLatestPending = false
                sv.contentView.scroll(to: NSPoint(x: 0, y: 0))
                sv.reflectScrolledClipView(sv.contentView)
            } else if anchorChanged {
                scrollToLatestEdge()
            }

            if anchorChanged {
                DispatchQueue.main.async { [weak self] in
                    guard let self, self.scrollToLatestPending else { return }
                    self.scrollToLatestEdge()
                }
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.18) { [weak self] in
                    guard let self else { return }
                    if self.scrollToLatestPending {
                        self.scrollToLatestEdge()
                    }
                    self.scrollToLatestPending = false
                }
            }
        }

        private func syncColumnWidth() {
            guard let sv = scrollView, let tv = tableView, let col = tv.tableColumns.first else { return }
            let clipW = floor(sv.contentView.bounds.width)
            guard clipW > 40 else { return }
            if abs(col.width - clipW) > 0.5 {
                col.width = clipW
                col.minWidth = clipW
                col.maxWidth = clipW
            }
            if abs(tv.frame.width - clipW) > 0.5 {
                var f = tv.frame
                f.size.width = clipW
                tv.frame = f
            }
            lastLayoutWidth = clipW
        }

        private func scrollToLatestEdge() {
            guard let sv = scrollView, let tv = tableView else { return }
            syncColumnWidth()
            let clipH = sv.contentView.bounds.height
            guard clipH > 1 else { return }
            let docH = tv.frame.height
            let targetY: CGFloat = chronologicalOrder ? max(0, docH - clipH) : 0
            sv.contentView.scroll(to: NSPoint(x: 0, y: targetY))
            sv.reflectScrolledClipView(sv.contentView)
            isNearLatestEdge = true
            onNearLatestChanged?(true)
        }

        func capturePrependAndLoadOlder() {
            guard canAutoLoadOlder?() == true else { return }
            if chronologicalOrder, let sv = scrollView, let tv = tableView {
                pendingPrepend = (
                    oldDocHeight: tv.frame.height,
                    oldClipY: sv.contentView.bounds.origin.y,
                    oldCallCount: lastCallCount
                )
            }
            lastAutoLoadAt = Date()
            onTriggerLoadMore?()
        }

        @objc private func handleClipFrameDidChange(_ notification: Notification) {
            guard let sv = scrollView else { return }
            let newW = floor(sv.contentView.bounds.width)
            if abs(newW - lastLayoutWidth) > 1 {
                syncColumnWidth()
            }
            if scrollToLatestPending {
                scrollToLatestEdge()
            }
        }

        @objc private func handleLiveScroll(_ notification: Notification) {
            evaluateScroll(isLiveNotification: true)
        }

        @objc private func handleBoundsDidChange(_ notification: Notification) {
            evaluateScroll(isLiveNotification: false)
        }

        private func evaluateScroll(isLiveNotification: Bool) {
            guard let sv = scrollView, let tv = tableView else { return }
            let docH = tv.frame.height
            let clipH = sv.contentView.bounds.height
            let clipY = sv.contentView.bounds.origin.y
            guard clipH > 1 else { return }

            let nearLatest: Bool
            if chronologicalOrder {
                nearLatest = (docH <= clipH) || ((docH - clipH - clipY) <= 120)
            } else {
                nearLatest = clipY <= 120
            }
            if isNearLatestEdge != nearLatest {
                isNearLatestEdge = nearLatest
                onNearLatestChanged?(nearLatest)
            }

            let isUserEvent: Bool
            if let eventType = NSApp.currentEvent?.type {
                switch eventType {
                case .scrollWheel, .leftMouseDown, .leftMouseDragged, .leftMouseUp, .keyDown:
                    isUserEvent = true
                default:
                    isUserEvent = false
                }
            } else {
                isUserEvent = false
            }

            guard isLiveNotification || isUserEvent else { return }
            guard !scrollToLatestPending else { return }
            guard canAutoLoadOlder?() == true else { return }
            guard Date().timeIntervalSince(lastAutoLoadAt) >= 0.45 else { return }

            let nearOlderEdge: Bool
            if chronologicalOrder {
                nearOlderEdge = docH > clipH && clipY <= 72
            } else {
                nearOlderEdge = docH > clipH && (docH - clipH - clipY) <= 72
            }
            if nearOlderEdge {
                capturePrependAndLoadOlder()
            }
        }

        func updateHoveredRow(_ nextRow: Int) {
            let clamped = (nextRow >= 0 && nextRow < rows.count) ? nextRow : -1
            guard clamped != hoveredRow else { return }
            let prev = hoveredRow
            hoveredRow = clamped
            if prev >= 0 && prev < rows.count,
               let cell = tableView?.view(atColumn: 0, row: prev, makeIfNecessary: false) as? TranscriptStepCellView {
                cell.setHovered(false)
            }
            if clamped >= 0 && clamped < rows.count,
               let cell = tableView?.view(atColumn: 0, row: clamped, makeIfNecessary: false) as? TranscriptStepCellView {
                cell.setHovered(true)
            }
        }

        func contextMenu(forRow row: Int) -> NSMenu? {
            guard row >= 0 && row < rows.count else { return nil }
            guard case .step(let model) = rows[row] else { return nil }
            let menu = NSMenu()
            let copyItem = NSMenuItem(
                title: L10n.text("records.copy_tool_name", fallback: "Copy Tool Name"),
                action: #selector(handleCopyToolName(_:)),
                keyEquivalent: ""
            )
            copyItem.representedObject = model.item.tool_name
            copyItem.target = self
            menu.addItem(copyItem)
            menu.addItem(.separator())
            let deleteItem = NSMenuItem(
                title: L10n.text("records.delete_entry.menu", fallback: "Delete Log Entry"),
                action: #selector(handleDeleteFromMenu(_:)),
                keyEquivalent: ""
            )
            deleteItem.representedObject = model.item.call_id
            deleteItem.target = self
            menu.addItem(deleteItem)
            return menu
        }

        @objc private func handleCopyToolName(_ sender: NSMenuItem) {
            if let name = sender.representedObject as? String {
                RecordsViewModel.copyToPasteboard(name)
            }
        }

        @objc private func handleDeleteFromMenu(_ sender: NSMenuItem) {
            if let callID = sender.representedObject as? String {
                onDeleteCall?(callID)
            }
        }

        private func updateMeasuredDrawerHeight(callID: String, height: CGFloat) {
            let clamped = max(68, ceil(height))
            if let prev = drawerHeightsByCallID[callID], abs(prev - clamped) <= 1.5 {
                return
            }
            drawerHeightsByCallID[callID] = clamped
            guard let tv = tableView else { return }
            if let idx = rows.firstIndex(where: {
                if case .expandedDrawer(let m) = $0 { return m.callID == callID }
                return false
            }) {
                NSAnimationContext.beginGrouping()
                NSAnimationContext.current.duration = 0
                tv.noteHeightOfRows(withIndexesChanged: IndexSet(integer: idx))
                NSAnimationContext.endGrouping()
            }
        }

        private func updateMeasuredTelemetryHeight(_ height: CGFloat) {
            let clamped = max(120, ceil(height))
            guard abs(telemetryMeasuredHeight - clamped) > 1.5 else { return }
            telemetryMeasuredHeight = clamped
            guard let tv = tableView, let first = rows.first, case .telemetryDrawer = first else { return }
            NSAnimationContext.beginGrouping()
            NSAnimationContext.current.duration = 0
            tv.noteHeightOfRows(withIndexesChanged: IndexSet(integer: 0))
            NSAnimationContext.endGrouping()
        }

        // MARK: NSTableViewDataSource & NSTableViewDelegate

        func numberOfRows(in tableView: NSTableView) -> Int {
            rows.count
        }

        func tableView(_ tableView: NSTableView, heightOfRow row: Int) -> CGFloat {
            guard row >= 0 && row < rows.count else { return 1 }
            switch rows[row] {
            case .topMargin, .bottomMargin:
                return 18
            case .turnSpacer:
                return 16
            case .loadOlderButton:
                return 42
            case .telemetryDrawer:
                return telemetryMeasuredHeight
            case .turnHeader(let model):
                let hasSecondary = (model.accountNote?.isEmpty == false)
                    || (model.rawClientToShow?.isEmpty == false)
                    || (model.hostBadgeLabel?.isEmpty == false)
                    || (model.workspace?.isEmpty == false)
                return (model.twoLineHeader && hasSecondary) ? 62 : 44
            case .step(let model):
                let base: CGFloat = model.hasErrorPreview ? 50 : 34
                let bottomCap: CGFloat = (model.isLastInTurn && !model.isExpanded) ? 10 : 0
                return base + bottomCap
            case .expandedDrawer(let model):
                let contentH: CGFloat
                if let cached = drawerHeightsByCallID[model.callID] {
                    contentH = cached
                } else if model.detail == nil {
                    contentH = 56
                } else {
                    contentH = 260
                }
                return contentH + (model.isLastInTurn ? 12 : 4)
            }
        }

        func tableView(_ tableView: NSTableView, shouldSelectRow row: Int) -> Bool {
            false
        }

        func tableView(_ tableView: NSTableView, viewFor tableColumn: NSTableColumn?, row: Int) -> NSView? {
            guard row >= 0 && row < rows.count else { return nil }
            switch rows[row] {
            case .topMargin, .bottomMargin, .turnSpacer:
                let id = NSUserInterfaceItemIdentifier("TranscriptSpacerCell")
                let cell = (tableView.makeView(withIdentifier: id, owner: self) as? NSTableCellView) ?? {
                    let v = NSTableCellView()
                    v.identifier = id
                    return v
                }()
                return cell

            case .loadOlderButton(let isLoading):
                let id = NSUserInterfaceItemIdentifier("TranscriptLoadOlderCell")
                let cell = (tableView.makeView(withIdentifier: id, owner: self) as? TranscriptLoadOlderCellView) ?? {
                    let v = TranscriptLoadOlderCellView()
                    v.identifier = id
                    return v
                }()
                cell.configure(isLoading: isLoading) { [weak self] in
                    self?.capturePrependAndLoadOlder()
                }
                return cell

            case .telemetryDrawer(let stats, let selectedToolFilter):
                let id = NSUserInterfaceItemIdentifier("TranscriptTelemetryCell")
                let cell = (tableView.makeView(withIdentifier: id, owner: self) as? TranscriptHostingCellView) ?? {
                    let v = TranscriptHostingCellView()
                    v.identifier = id
                    return v
                }()
                let view = VStack(spacing: 0) {
                    RecordsTelemetryDrawerView(
                        stats: stats,
                        selectedToolFilter: selectedToolFilter,
                        onSelectTool: { [weak self] tool in self?.onSelectTool?(tool) },
                        onClose: { [weak self] in self?.onCloseTelemetry?() }
                    )
                    Divider()
                }
                let availW = max(360, tableView.bounds.width)
                let measured = cell.setRootView(AnyView(view), width: availW, cardPosition: nil, reduceTransparency: reduceTransparency)
                if measured > 0 {
                    DispatchQueue.main.async { [weak self] in
                        self?.updateMeasuredTelemetryHeight(measured)
                    }
                }
                return cell

            case .turnHeader(let model):
                let id = NSUserInterfaceItemIdentifier("TranscriptTurnHeaderCell")
                let cell = (tableView.makeView(withIdentifier: id, owner: self) as? TranscriptTurnHeaderCellView) ?? {
                    let v = TranscriptTurnHeaderCellView()
                    v.identifier = id
                    return v
                }()
                cell.configure(model: model, reduceTransparency: reduceTransparency)
                return cell

            case .step(let model):
                let id = NSUserInterfaceItemIdentifier("TranscriptStepCell")
                let cell = (tableView.makeView(withIdentifier: id, owner: self) as? TranscriptStepCellView) ?? {
                    let v = TranscriptStepCellView()
                    v.identifier = id
                    return v
                }()
                cell.configure(
                    model: model,
                    isHovered: row == hoveredRow,
                    reduceTransparency: reduceTransparency,
                    onToggle: { [weak self] in self?.onToggleCall?(model.item.call_id) },
                    onDelete: { [weak self] in self?.onDeleteCall?(model.item.call_id) }
                )
                return cell

            case .expandedDrawer(let model):
                let id = NSUserInterfaceItemIdentifier("TranscriptExpandedDrawerCell")
                let cell = (tableView.makeView(withIdentifier: id, owner: self) as? TranscriptHostingCellView) ?? {
                    let v = TranscriptHostingCellView()
                    v.identifier = id
                    return v
                }()
                let drawer = TranscriptExpandedDrawerContainer(
                    model: model,
                    onRetryDetail: { [weak self] in self?.onRetryDetail?(model.callID) },
                    onHeightChanged: { [weak self] h in
                        DispatchQueue.main.async {
                            self?.updateMeasuredDrawerHeight(callID: model.callID, height: h)
                        }
                    }
                )
                let availW = max(320, min(tableView.bounds.width - 32, 920) - 48)
                let measured = cell.setRootView(
                    AnyView(drawer),
                    width: availW,
                    cardPosition: model.isLastInTurn ? .bottomCap : .middle,
                    reduceTransparency: reduceTransparency
                )
                if measured > 0 {
                    DispatchQueue.main.async { [weak self] in
                        self?.updateMeasuredDrawerHeight(callID: model.callID, height: measured)
                    }
                }
                return cell
            }
        }
    }
}

// MARK: - NSTableView Subclass with Single Shared Hover Tracker & Context Menu

private final class TranscriptNSTableView: NSTableView {
    var hoverCallback: ((Int) -> Void)?
    var contextMenuBuilder: ((Int) -> NSMenu?)?
    private var hoverTrackingArea: NSTrackingArea?

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let existing = hoverTrackingArea {
            removeTrackingArea(existing)
        }
        let area = NSTrackingArea(
            rect: .zero,
            options: [.inVisibleRect, .mouseMoved, .mouseEnteredAndExited, .activeInKeyWindow],
            owner: self,
            userInfo: nil
        )
        addTrackingArea(area)
        hoverTrackingArea = area
    }

    override func mouseMoved(with event: NSEvent) {
        super.mouseMoved(with: event)
        let pt = convert(event.locationInWindow, from: nil)
        hoverCallback?(row(at: pt))
    }

    override func mouseExited(with event: NSEvent) {
        super.mouseExited(with: event)
        hoverCallback?(-1)
    }

    override func menu(for event: NSEvent) -> NSMenu? {
        let pt = convert(event.locationInWindow, from: nil)
        let r = row(at: pt)
        if r >= 0, let m = contextMenuBuilder?(r) {
            return m
        }
        return super.menu(for: event)
    }
}

// MARK: - Cached SF Symbols (Avoids CoreSVG / CoreUI Allocation Per Cell Recycle)

private enum TranscriptSymbolCache {
    private struct Key: Hashable {
        let name: String
        let sizeTenths: Int
        let weightRaw: CGFloat
    }
    private static var cache: [Key: NSImage] = [:]

    static func image(_ name: String, pointSize: CGFloat, weight: NSFont.Weight = .regular) -> NSImage? {
        let key = Key(name: name, sizeTenths: Int((pointSize * 10).rounded()), weightRaw: weight.rawValue)
        if let hit = cache[key] { return hit }
        guard let base = NSImage(systemSymbolName: name, accessibilityDescription: nil) else { return nil }
        let cfg = NSImage.SymbolConfiguration(pointSize: pointSize, weight: weight)
        let configured = base.withSymbolConfiguration(cfg) ?? base
        cache[key] = configured
        return configured
    }
}

// MARK: - Lightweight GPU-Composited Card Slice (Zero Software Backing-Store Bitmaps)

private enum CardSlicePosition {
    case topCap
    case middle
    case bottomCap
}

private final class CardSliceView: NSView {
    var position: CardSlicePosition = .middle {
        didSet { if oldValue != position { updateAppearanceAndBorders() } }
    }
    var reduceTransparency: Bool = false {
        didSet { if oldValue != reduceTransparency { updateAppearanceAndBorders() } }
    }

    private let leftBorder = CALayer()
    private let rightBorder = CALayer()
    private let capBorder = CALayer()

    override init(frame frameRect: NSRect) {
        super.init(frame: frameRect)
        wantsLayer = true
        layer?.masksToBounds = true
        for b in [leftBorder, rightBorder, capBorder] {
            b.actions = ["bounds": NSNull(), "position": NSNull(), "frame": NSNull(), "backgroundColor": NSNull(), "hidden": NSNull()]
            layer?.addSublayer(b)
        }
        updateAppearanceAndBorders()
    }

    required init?(coder: NSCoder) { fatalError() }

    override var isFlipped: Bool { true }
    override var isOpaque: Bool { false }

    override func viewDidChangeEffectiveAppearance() {
        super.viewDidChangeEffectiveAppearance()
        updateAppearanceAndBorders()
    }

    private func updateAppearanceAndBorders() {
        guard let layer else { return }
        let isDark = effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
        let fillColor: NSColor = reduceTransparency
            ? .windowBackgroundColor
            : (isDark ? NSColor.white.withAlphaComponent(0.068) : NSColor.white.withAlphaComponent(0.76))
        let borderColor = (isDark ? NSColor.white.withAlphaComponent(0.14) : NSColor.black.withAlphaComponent(0.09)).cgColor

        layer.backgroundColor = fillColor.cgColor
        switch position {
        case .topCap:
            layer.cornerRadius = 14
            layer.maskedCorners = [.layerMinXMinYCorner, .layerMaxXMinYCorner]
            layer.borderWidth = 0
            capBorder.isHidden = false
        case .middle:
            layer.cornerRadius = 0
            layer.maskedCorners = []
            layer.borderWidth = 0
            capBorder.isHidden = true
        case .bottomCap:
            layer.cornerRadius = 14
            layer.maskedCorners = [.layerMinXMaxYCorner, .layerMaxXMaxYCorner]
            layer.borderWidth = 0
            capBorder.isHidden = false
        }
        leftBorder.backgroundColor = borderColor
        rightBorder.backgroundColor = borderColor
        capBorder.backgroundColor = borderColor
        layoutBorderLayers()
    }

    private func layoutBorderLayers() {
        let b = bounds
        let bw: CGFloat = 1.0
        leftBorder.frame = CGRect(x: 0, y: 0, width: bw, height: b.height)
        rightBorder.frame = CGRect(x: max(0, b.width - bw), y: 0, width: bw, height: b.height)
        switch position {
        case .topCap:
            capBorder.frame = CGRect(x: 0, y: 0, width: b.width, height: bw)
        case .bottomCap:
            capBorder.frame = CGRect(x: 0, y: max(0, b.height - bw), width: b.width, height: bw)
        case .middle:
            capBorder.frame = .zero
        }
    }

    override func layout() {
        super.layout()
        layoutBorderLayers()
    }
}

// MARK: - Centered Card Cell Base

private class CenteredCardCellView: NSTableCellView {
    let cardView = CardSliceView()

    override init(frame frameRect: NSRect) {
        super.init(frame: frameRect)
        wantsLayer = true
        addSubview(cardView)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override var isFlipped: Bool { true }

    func layoutCardFrame() -> NSRect {
        let w = bounds.width
        let cardW = max(120, min(w - 32, 920))
        let x = floor((w - cardW) / 2.0)
        let f = NSRect(x: x, y: 0, width: cardW, height: bounds.height)
        cardView.frame = f
        return f
    }

    override func layout() {
        super.layout()
        _ = layoutCardFrame()
    }
}

// MARK: - Turn Header Cell (Pure AppKit)

private final class TranscriptTurnHeaderCellView: CenteredCardCellView {
    private let avatarBG = NSView()
    private let avatarIcon = NSImageView()
    private let callerLabel = makeLabel(size: 12.5, weight: .semibold)
    private let metaLabel = makeLabel(size: 10.5, weight: .medium)
    private let statsLabel = makeLabel(size: 10.5, weight: .regular, monospacedDigits: true)
    private var twoLine = false

    override init(frame frameRect: NSRect) {
        super.init(frame: frameRect)
        cardView.position = .topCap

        avatarBG.wantsLayer = true
        avatarBG.layer?.cornerRadius = 11
        cardView.addSubview(avatarBG)

        avatarIcon.imageScaling = .scaleProportionallyDown
        avatarBG.addSubview(avatarIcon)

        callerLabel.lineBreakMode = .byTruncatingTail
        metaLabel.lineBreakMode = .byTruncatingTail
        metaLabel.textColor = .secondaryLabelColor
        statsLabel.lineBreakMode = .byClipping
        statsLabel.alignment = .right
        statsLabel.textColor = .secondaryLabelColor

        cardView.addSubview(callerLabel)
        cardView.addSubview(metaLabel)
        cardView.addSubview(statsLabel)
    }

    required init?(coder: NSCoder) { fatalError() }

    func configure(model: TranscriptTableRow.TurnHeaderRowModel, reduceTransparency: Bool) {
        cardView.reduceTransparency = reduceTransparency
        twoLine = model.twoLineHeader

        let tint = NSColor(model.caller.tintColor)
        avatarBG.layer?.backgroundColor = tint.withAlphaComponent(0.15).cgColor
        avatarIcon.image = TranscriptSymbolCache.image(model.caller.symbolName, pointSize: 10.5, weight: .semibold)
        avatarIcon.contentTintColor = tint

        callerLabel.stringValue = model.caller.label
        callerLabel.textColor = .labelColor

        var metaParts: [String] = []
        if let note = model.accountNote, !note.isEmpty {
            metaParts.append(note)
        } else if let raw = model.rawClientToShow, !raw.isEmpty {
            metaParts.append(raw)
        }
        if let host = model.hostBadgeLabel, !host.isEmpty {
            metaParts.append(host)
        }
        if let ws = model.workspace, !ws.isEmpty {
            metaParts.append(ws)
        }
        metaLabel.stringValue = metaParts.joined(separator: " · ")
        metaLabel.isHidden = metaParts.isEmpty

        var statParts: [String] = [L10n.format("records.steps_count", fallback: "%d steps", model.stepCount)]
        if model.totalTokens > 0 {
            statParts.append(TokenFormat.compactTokens(model.totalTokens))
        }
        statParts.append(RecordsViewModel.formatDuration(model.totalDurationMS))
        statParts.append(RecordsViewModel.compactDateTime(model.startedAt))
        statsLabel.stringValue = statParts.joined(separator: " · ")
        needsLayout = true
    }

    override func layout() {
        super.layout()
        let card = layoutCardFrame()
        let padX: CGFloat = 12
        let topY: CGFloat = 12

        avatarBG.frame = NSRect(x: padX, y: topY, width: 22, height: 22)
        avatarIcon.frame = NSRect(x: 4, y: 4, width: 14, height: 14)

        let statsSize = statsLabel.fittingSize
        let statsW = min(ceil(statsSize.width) + 4, card.width * 0.55)
        let statsX = max(padX + 30, card.width - padX - statsW)
        statsLabel.frame = NSRect(x: statsX, y: topY + 3, width: statsW, height: 16)

        let callerSize = callerLabel.fittingSize
        let maxCallerW = max(40, statsX - (padX + 30) - 8)
        let callerW = min(ceil(callerSize.width) + 2, maxCallerW)
        callerLabel.frame = NSRect(x: padX + 30, y: topY + 2, width: callerW, height: 18)

        if !metaLabel.isHidden {
            if twoLine {
                metaLabel.frame = NSRect(x: padX + 30, y: topY + 26, width: max(40, card.width - padX * 2 - 30), height: 16)
            } else {
                let metaX = padX + 30 + callerW + 8
                let metaW = max(0, statsX - metaX - 8)
                metaLabel.frame = NSRect(x: metaX, y: topY + 3, width: metaW, height: 16)
            }
        }
    }
}

// MARK: - Step Row Cell (Pure AppKit, Recycled, Zero SwiftUI Overhead)

private final class TranscriptStepCellView: CenteredCardCellView {
    private let topRail = NSView()
    private let bottomRail = NSView()
    private let statusIcon = NSImageView()
    private let rowHighlight = NSView()
    private let verbLabel = makeLabel(size: 12.5, weight: .semibold)
    private let targetLabel = makeLabel(size: 12, weight: .regular)
    private let errorPreviewLabel = makeLabel(size: 11, weight: .regular, monospaced: true)
    private let toolBadge = makeLabel(size: 10, weight: .regular, monospaced: true)
    private let tokensLabel = makeLabel(size: 10, weight: .regular, monospaced: true)
    private let durationLabel = makeLabel(size: 10.5, weight: .regular, monospaced: true)
    private let timeLabel = makeLabel(size: 10, weight: .regular, monospaced: true)
    private let deleteButton = NSButton()
    private let chevronIcon = NSImageView()

    private var onToggle: (() -> Void)?
    private var onDelete: (() -> Void)?
    private var isExpanded = false
    private var isHovered = false
    private var showToolBadge = true
    private var hasErrorPreview = false
    private var isFirstInTurn = false
    private var isLastInTurn = false

    override init(frame frameRect: NSRect) {
        super.init(frame: frameRect)

        topRail.wantsLayer = true
        bottomRail.wantsLayer = true
        cardView.addSubview(topRail)
        cardView.addSubview(bottomRail)

        rowHighlight.wantsLayer = true
        rowHighlight.layer?.cornerRadius = 7
        cardView.addSubview(rowHighlight)

        statusIcon.imageScaling = .scaleProportionallyDown
        cardView.addSubview(statusIcon)

        verbLabel.lineBreakMode = .byClipping
        targetLabel.lineBreakMode = .byTruncatingMiddle
        errorPreviewLabel.lineBreakMode = .byTruncatingTail

        toolBadge.wantsLayer = true
        toolBadge.layer?.cornerRadius = 4
        toolBadge.alignment = .center
        toolBadge.textColor = .secondaryLabelColor

        tokensLabel.alignment = .right
        tokensLabel.textColor = NSColor(CBColor.info).withAlphaComponent(0.9)
        durationLabel.alignment = .right
        timeLabel.alignment = .right
        timeLabel.textColor = NSColor.secondaryLabelColor.withAlphaComponent(0.75)

        deleteButton.isBordered = false
        deleteButton.bezelStyle = .regularSquare
        deleteButton.image = TranscriptSymbolCache.image("trash", pointSize: 10.5, weight: .regular)
        deleteButton.contentTintColor = .secondaryLabelColor
        deleteButton.target = self
        deleteButton.action = #selector(handleDeleteClick)
        deleteButton.isHidden = true

        chevronIcon.imageScaling = .scaleProportionallyDown
        chevronIcon.contentTintColor = NSColor.secondaryLabelColor.withAlphaComponent(0.7)

        for v in [verbLabel, targetLabel, errorPreviewLabel, toolBadge, tokensLabel, durationLabel, timeLabel, deleteButton, chevronIcon] {
            rowHighlight.addSubview(v)
        }

        let click = NSClickGestureRecognizer(target: self, action: #selector(handleRowClick(_:)))
        rowHighlight.addGestureRecognizer(click)
    }

    required init?(coder: NSCoder) { fatalError() }

    func configure(
        model: TranscriptTableRow.StepRowModel,
        isHovered: Bool,
        reduceTransparency: Bool,
        onToggle: @escaping () -> Void,
        onDelete: @escaping () -> Void
    ) {
        self.onToggle = onToggle
        self.onDelete = onDelete
        self.isExpanded = model.isExpanded
        self.isHovered = isHovered
        self.showToolBadge = model.showToolBadge
        self.hasErrorPreview = model.hasErrorPreview
        self.isFirstInTurn = model.isFirstInTurn
        self.isLastInTurn = model.isLastInTurn

        cardView.position = (model.isLastInTurn && !model.isExpanded) ? .bottomCap : .middle
        cardView.reduceTransparency = reduceTransparency

        let item = model.item
        let statusColor = NSColor(RecordsViewModel.statusColor(item.status))
        let railColor = NSColor.separatorColor.withAlphaComponent(0.45).cgColor
        topRail.layer?.backgroundColor = railColor
        bottomRail.layer?.backgroundColor = railColor
        topRail.isHidden = model.isFirstInTurn
        bottomRail.isHidden = model.isLastInTurn && !model.isExpanded

        let symName: String
        switch item.status {
        case "ok", "completed": symName = "checkmark.circle.fill"
        case "error", "failed": symName = "xmark.circle.fill"
        case "denied", "cancelled": symName = "slash.circle.fill"
        case "approval_required": symName = "exclamationmark.circle.fill"
        default: symName = "circle.fill"
        }
        statusIcon.image = TranscriptSymbolCache.image(symName, pointSize: symName == "circle.fill" ? 7 : 12, weight: .regular)
        statusIcon.contentTintColor = (item.status == "ok" || item.status == "completed")
            ? statusColor.withAlphaComponent(0.85)
            : statusColor

        verbLabel.stringValue = ToolCategory.actionVerb(for: item.tool_name)
        verbLabel.textColor = (item.status == "ok") ? .labelColor : statusColor

        let targetText: String
        if let t = item.target_summary, !t.isEmpty {
            targetText = t
        } else if let p = item.args_preview, !p.isEmpty, p != "{}" {
            targetText = p
        } else {
            targetText = ""
        }
        targetLabel.stringValue = targetText
        targetLabel.font = item.tool_name == "bash"
            ? .monospacedSystemFont(ofSize: 12, weight: .regular)
            : .systemFont(ofSize: 12, weight: .regular)
        targetLabel.textColor = NSColor.labelColor.withAlphaComponent(0.84)
        targetLabel.isHidden = targetText.isEmpty

        if model.hasErrorPreview, let preview = item.result_preview {
            errorPreviewLabel.stringValue = preview
            errorPreviewLabel.textColor = statusColor.withAlphaComponent(0.92)
            errorPreviewLabel.isHidden = false
        } else {
            errorPreviewLabel.isHidden = true
        }

        toolBadge.stringValue = " \(item.tool_name) "
        toolBadge.layer?.backgroundColor = NSColor.secondaryLabelColor.withAlphaComponent(0.10).cgColor
        toolBadge.isHidden = !model.showToolBadge

        if item.est_total_tokens > 0 {
            tokensLabel.stringValue = TokenFormat.compactTokens(item.est_total_tokens)
            tokensLabel.isHidden = false
        } else {
            tokensLabel.isHidden = true
        }

        durationLabel.stringValue = RecordsViewModel.formatDuration(item.duration_ms)
        durationLabel.textColor = NSColor(RecordsViewModel.latencyColor(item.duration_ms))

        timeLabel.stringValue = RecordsViewModel.shortTime(item.at)

        chevronIcon.image = TranscriptSymbolCache.image(
            model.isExpanded ? "chevron.down" : "chevron.right",
            pointSize: 9.5,
            weight: .semibold
        )

        updateHoverAppearance()
        needsLayout = true
    }

    func setHovered(_ hovered: Bool) {
        guard isHovered != hovered else { return }
        isHovered = hovered
        updateHoverAppearance()
    }

    private func updateHoverAppearance() {
        let isDark = effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
        if isExpanded {
            rowHighlight.layer?.backgroundColor = (isDark ? NSColor.white.withAlphaComponent(0.08) : NSColor.black.withAlphaComponent(0.045)).cgColor
        } else if isHovered {
            rowHighlight.layer?.backgroundColor = (isDark ? NSColor.white.withAlphaComponent(0.055) : NSColor.black.withAlphaComponent(0.032)).cgColor
        } else {
            rowHighlight.layer?.backgroundColor = NSColor.clear.cgColor
        }
        deleteButton.isHidden = !isHovered
    }

    @objc private func handleRowClick(_ sender: NSClickGestureRecognizer) {
        let pt = sender.location(in: rowHighlight)
        if !deleteButton.isHidden && deleteButton.frame.contains(pt) {
            return
        }
        onToggle?()
    }

    @objc private func handleDeleteClick() {
        onDelete?()
    }

    override func layout() {
        super.layout()
        let card = layoutCardFrame()
        let leftInset: CGFloat = 16
        let rightInset: CGFloat = 12
        let rowH: CGFloat = hasErrorPreview ? 46 : 30
        let iconCenterX = leftInset + 8

        topRail.frame = NSRect(x: iconCenterX - 0.5, y: 0, width: 1, height: 8)
        statusIcon.frame = NSRect(x: leftInset, y: 8, width: 16, height: 16)
        bottomRail.frame = NSRect(x: iconCenterX - 0.5, y: 24, width: 1, height: max(0, card.height - 24))

        let hlX = leftInset + 22
        let hlW = max(80, card.width - hlX - rightInset)
        rowHighlight.frame = NSRect(x: hlX, y: 1, width: hlW, height: rowH)

        // Right-to-left trailing metrics layout
        var cursorX = hlW - 8
        let midY: CGFloat = 6

        chevronIcon.frame = NSRect(x: cursorX - 14, y: midY + 1, width: 14, height: 16)
        cursorX -= 18

        deleteButton.frame = NSRect(x: cursorX - 20, y: midY - 1, width: 20, height: 20)
        cursorX -= 24

        let timeW: CGFloat = 50
        timeLabel.frame = NSRect(x: cursorX - timeW, y: midY + 2, width: timeW, height: 15)
        cursorX -= (timeW + 6)

        let durW: CGFloat = 46
        durationLabel.frame = NSRect(x: cursorX - durW, y: midY + 2, width: durW, height: 15)
        cursorX -= (durW + 6)

        if !tokensLabel.isHidden {
            let tokW: CGFloat = 54
            tokensLabel.frame = NSRect(x: cursorX - tokW, y: midY + 2, width: tokW, height: 15)
            cursorX -= (tokW + 6)
        }

        if !toolBadge.isHidden {
            let badgeW = min(130, max(36, ceil(toolBadge.fittingSize.width) + 6))
            toolBadge.frame = NSRect(x: cursorX - badgeW, y: midY + 1, width: badgeW, height: 16)
            cursorX -= (badgeW + 6)
        }

        let verbW = min(120, ceil(verbLabel.fittingSize.width) + 2)
        verbLabel.frame = NSRect(x: 8, y: midY, width: verbW, height: 18)

        let targetX = 8 + verbW + 6
        let targetW = max(0, cursorX - targetX)
        targetLabel.frame = NSRect(x: targetX, y: midY + 1, width: targetW, height: 17)

        if !errorPreviewLabel.isHidden {
            errorPreviewLabel.frame = NSRect(x: 8, y: 26, width: max(40, hlW - 16), height: 16)
        }
    }
}

// MARK: - Load Older Button Cell

private final class TranscriptLoadOlderCellView: NSTableCellView {
    private let button = NSButton()
    private let spinner = NSProgressIndicator()
    private var onTap: (() -> Void)?

    override init(frame frameRect: NSRect) {
        super.init(frame: frameRect)
        wantsLayer = true
        button.bezelStyle = .rounded
        button.controlSize = .small
        button.title = L10n.text("records.load_more_history", fallback: "Load Earlier Activity")
        button.target = self
        button.action = #selector(handleClick)
        addSubview(button)

        spinner.style = .spinning
        spinner.controlSize = .small
        spinner.isDisplayedWhenStopped = false
        addSubview(spinner)
    }

    required init?(coder: NSCoder) { fatalError() }
    override var isFlipped: Bool { true }

    func configure(isLoading: Bool, onTap: @escaping () -> Void) {
        self.onTap = onTap
        button.isEnabled = !isLoading
        if isLoading {
            spinner.startAnimation(nil)
        } else {
            spinner.stopAnimation(nil)
        }
        needsLayout = true
    }

    @objc private func handleClick() {
        onTap?()
    }

    override func layout() {
        super.layout()
        let btnSize = button.fittingSize
        let x = floor((bounds.width - btnSize.width) / 2.0)
        let y = floor((bounds.height - btnSize.height) / 2.0)
        button.frame = NSRect(x: x, y: y, width: btnSize.width, height: btnSize.height)
        spinner.frame = NSRect(x: x - 22, y: y + (btnSize.height - 16) / 2.0, width: 16, height: 16)
    }
}

// MARK: - On-Demand SwiftUI Hosting Cell (Only Used for Expanded Drawer & Telemetry)

private final class TranscriptHostingCellView: CenteredCardCellView {
    private var hostingView: NSHostingView<AnyView>?
    private var usesCardContainer = false
    private let railLine = NSView()

    override init(frame frameRect: NSRect) {
        super.init(frame: frameRect)
        railLine.wantsLayer = true
        cardView.addSubview(railLine)
    }

    required init?(coder: NSCoder) { fatalError() }

    @discardableResult
    func setRootView(
        _ view: AnyView,
        width: CGFloat,
        cardPosition: CardSlicePosition?,
        reduceTransparency: Bool
    ) -> CGFloat {
        usesCardContainer = (cardPosition != nil)
        cardView.isHidden = !usesCardContainer
        if let pos = cardPosition {
            cardView.position = pos
            cardView.reduceTransparency = reduceTransparency
            railLine.isHidden = false
            railLine.layer?.backgroundColor = NSColor.separatorColor.withAlphaComponent(0.45).cgColor
        } else {
            railLine.isHidden = true
        }

        let targetParent: NSView = usesCardContainer ? cardView : self
        if let hv = hostingView {
            if hv.superview !== targetParent {
                hv.removeFromSuperview()
                targetParent.addSubview(hv)
            }
            hv.rootView = view
        } else {
            let hv = NSHostingView(rootView: view)
            targetParent.addSubview(hv)
            hostingView = hv
        }
        guard let hv = hostingView else { return 0 }
        hv.frame = NSRect(x: 0, y: 0, width: max(200, width), height: 600)
        hv.layoutSubtreeIfNeeded()
        let fit = hv.fittingSize.height
        needsLayout = true
        return fit
    }

    override func prepareForReuse() {
        super.prepareForReuse()
        hostingView?.rootView = AnyView(EmptyView())
    }

    override func layout() {
        super.layout()
        if usesCardContainer {
            let card = layoutCardFrame()
            let leftInset: CGFloat = 16
            let iconCenterX = leftInset + 8
            railLine.frame = NSRect(x: iconCenterX - 0.5, y: 0, width: 1, height: max(0, card.height - (cardView.position == .bottomCap ? 14 : 0)))
            let hx = leftInset + 26
            let hw = max(120, card.width - hx - 12)
            let bottomPad: CGFloat = (cardView.position == .bottomCap) ? 10 : 4
            hostingView?.frame = NSRect(x: hx, y: 2, width: hw, height: max(10, card.height - bottomPad - 2))
        } else {
            hostingView?.frame = bounds
        }
    }
}

// MARK: - Expanded Drawer SwiftUI Content (Mounted Only When a Row Is Expanded)

private struct TranscriptExpandedDrawerContainer: View {
    let model: TranscriptTableRow.ExpandedDrawerRowModel
    let onRetryDetail: () -> Void
    let onHeightChanged: (CGFloat) -> Void

    @State private var showArgsJSON = false
    @State private var wrapLines = true
    @State private var copiedKind: String?

    var body: some View {
        expandedDrawerBody
            .background(
                GeometryReader { geo in
                    Color.clear
                        .onAppear { onHeightChanged(geo.size.height) }
                        .onChange(of: geo.size.height) { h in onHeightChanged(h) }
                }
            )
    }

    @ViewBuilder
    private var expandedDrawerBody: some View {
        if model.isLoading && model.detail == nil {
            HStack(spacing: 8) {
                ProgressView().controlSize(.small)
                Text(L10n.text("common.loading", fallback: "Loading…"))
                    .font(.system(size: 11.5))
                    .foregroundColor(.secondary)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 10)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(drawerSurface)
        } else if let err = model.detailError, model.detail == nil {
            HStack(spacing: 8) {
                Image(systemName: "exclamationmark.triangle.fill")
                    .foregroundColor(.red)
                    .font(.system(size: 12))
                Text(err)
                    .font(.system(size: 11.5))
                    .foregroundColor(.primary)
                Spacer()
                Button(L10n.text("common.refresh", fallback: "Retry"), action: onRetryDetail)
                    .controlSize(.mini)
            }
            .padding(10)
            .background(drawerSurface)
        } else if let detail = model.detail {
            let cmdInfo = RecordsViewModel.extractPrimaryCommand(from: detail.args_json)
            let hasOutput = !detail.result_summary.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            let showingArgs = showArgsJSON || !hasOutput

            VStack(alignment: .leading, spacing: 0) {
                if let command = cmdInfo.command, !command.isEmpty {
                    VStack(alignment: .leading, spacing: 2) {
                        HStack(alignment: .top, spacing: 6) {
                            Text("$")
                                .font(.system(size: 11.5, weight: .bold, design: .monospaced))
                                .foregroundColor(.secondary)
                            Text(command)
                                .font(.system(size: 11.5, weight: .medium, design: .monospaced))
                                .foregroundColor(.primary)
                                .textSelection(.enabled)
                        }
                        if let cwd = cmdInfo.cwd, !cwd.isEmpty {
                            Text(cwd)
                                .font(.system(size: 10, design: .monospaced))
                                .foregroundColor(.secondary.opacity(0.8))
                                .padding(.leading, 14)
                                .textSelection(.enabled)
                        }
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Color(nsColor: .controlBackgroundColor).opacity(0.6))
                    Divider()
                }

                if detail.status != "ok", let errMsg = detail.error_message, !errMsg.isEmpty {
                    let sColor = RecordsViewModel.statusColor(detail.status)
                    HStack(alignment: .top, spacing: 8) {
                        Image(systemName: "exclamationmark.octagon.fill")
                            .font(.system(size: 12))
                            .foregroundColor(sColor)
                            .padding(.top, 1)
                        VStack(alignment: .leading, spacing: 2) {
                            if let cat = detail.error_category, !cat.isEmpty {
                                Text(cat)
                                    .font(.system(size: 11, weight: .semibold, design: .monospaced))
                                    .foregroundColor(sColor)
                            }
                            Text(errMsg)
                                .font(.system(size: 11.5))
                                .foregroundColor(.primary)
                                .textSelection(.enabled)
                        }
                        Spacer(minLength: 0)
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .background(sColor.opacity(0.08))
                    Divider()
                }

                HStack(spacing: 8) {
                    if hasOutput {
                        drawerTabButton(
                            title: L10n.text("records.drawer.output", fallback: "Output"),
                            badge: detail.result_truncated ? L10n.text("records.truncated_badge", fallback: "Truncated") : nil,
                            active: !showingArgs
                        ) { showArgsJSON = false }
                    }
                    drawerTabButton(
                        title: L10n.text("records.drawer.input", fallback: "Arguments"),
                        badge: detail.args_truncated ? L10n.text("records.truncated_badge", fallback: "Truncated") : nil,
                        active: showingArgs
                    ) { showArgsJSON = true }

                    Spacer()

                    let activePayload = showingArgs
                        ? (detail.args_json.isEmpty ? "{}" : detail.args_json)
                        : detail.result_summary
                    let activeBytes = showingArgs
                        ? (detail.args_bytes > 0 ? detail.args_bytes : activePayload.utf8.count)
                        : (detail.result_bytes > 0 ? detail.result_bytes : activePayload.utf8.count)
                    let activeTokens = showingArgs ? detail.est_args_tokens : detail.est_result_tokens

                    Text(
                        activeTokens > 0
                            ? "\(TokenFormat.bytes(activeBytes)) · \(TokenFormat.compactTokens(activeTokens))"
                            : TokenFormat.bytes(activeBytes)
                    )
                    .font(.system(size: 10, design: .monospaced))
                    .foregroundColor(.secondary)
                    .monospacedDigit()

                    Button {
                        wrapLines.toggle()
                    } label: {
                        Image(systemName: wrapLines ? "text.alignleft" : "arrow.left.and.right.text.vertical")
                            .font(.system(size: 10.5))
                            .foregroundColor(.secondary)
                            .frame(width: 24, height: 24)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.borderless)
                    .help(L10n.text("records.toggle_wrap", fallback: "Toggle line wrap"))

                    Button {
                        RecordsViewModel.copyToPasteboard(activePayload)
                        copiedKind = "active"
                        DispatchQueue.main.asyncAfter(deadline: .now() + 1.4) { copiedKind = nil }
                    } label: {
                        HStack(spacing: 3) {
                            Image(systemName: copiedKind == "active" ? "checkmark" : "doc.on.doc")
                                .font(.system(size: 10))
                            Text(
                                copiedKind == "active"
                                    ? L10n.text("records.copied", fallback: "Copied")
                                    : L10n.text("records.copy", fallback: "Copy")
                            )
                            .font(.system(size: 10.5, weight: .medium))
                        }
                        .foregroundColor(.secondary)
                    }
                    .buttonStyle(.borderless)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
                .background(Color(nsColor: .controlBackgroundColor).opacity(0.35))

                Divider()

                let contentText = showingArgs
                    ? (detail.args_json.isEmpty ? "{}" : detail.args_json)
                    : detail.result_summary

                TranscriptCodeBlock(
                    text: contentText,
                    wrapLines: wrapLines,
                    highlightDiffAndStatus: !showingArgs
                )

                Divider()

                HStack(spacing: 8) {
                    Text(detail.call_id)
                        .font(.system(size: 10, design: .monospaced))
                        .foregroundColor(.secondary)
                        .textSelection(.enabled)
                    Text("·").foregroundColor(.secondary.opacity(0.6))
                    Text(L10n.date(detail.at))
                        .font(.system(size: 10))
                        .foregroundColor(.secondary)
                    if let client = detail.client_name, !client.isEmpty {
                        Text("·").foregroundColor(.secondary.opacity(0.6))
                        Text(client)
                            .font(.system(size: 10, design: .monospaced))
                            .foregroundColor(.secondary)
                            .lineLimit(1)
                    }
                    if detail.est_total_tokens > 0 {
                        Text("·").foregroundColor(.secondary.opacity(0.6))
                        Text(
                            L10n.format(
                                "records.drawer.payload_breakdown",
                                fallback: "In %@ (~%@) · Out %@ (~%@)",
                                TokenFormat.bytes(detail.args_bytes),
                                TokenFormat.tokens(detail.est_args_tokens),
                                TokenFormat.bytes(detail.result_bytes),
                                TokenFormat.tokens(detail.est_result_tokens)
                            )
                        )
                        .font(.system(size: 10, design: .monospaced))
                        .foregroundColor(.secondary)
                        .lineLimit(1)
                    }
                    Spacer()
                    Button {
                        let full = """
                        Tool: \(detail.tool_name)
                        Call ID: \(detail.call_id)
                        Status: \(detail.status) (\(RecordsViewModel.formatDuration(detail.duration_ms)))
                        Time: \(detail.at)
                        Caller: \(detail.caller_class) \(detail.principal_id.map { "[\($0)]" } ?? "") \(detail.client_name ?? "")
                        MCP Payload (est.): args \(TokenFormat.bytes(detail.args_bytes)) (~\(detail.est_args_tokens) tok), result \(TokenFormat.bytes(detail.result_bytes)) (~\(detail.est_result_tokens) tok)

                        --- Arguments ---
                        \(detail.args_json)

                        --- Output ---
                        \(detail.result_summary)
                        """
                        RecordsViewModel.copyToPasteboard(full)
                        copiedKind = "full"
                        DispatchQueue.main.asyncAfter(deadline: .now() + 1.4) { copiedKind = nil }
                    } label: {
                        Text(
                            copiedKind == "full"
                                ? L10n.text("records.copied", fallback: "Copied")
                                : L10n.text("records.copy_all", fallback: "Copy Record")
                        )
                        .font(.system(size: 10, weight: .medium))
                        .foregroundColor(.secondary)
                    }
                    .buttonStyle(.borderless)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 5)
                .background(Color(nsColor: .controlBackgroundColor).opacity(0.25))
            }
            .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
            .background(drawerSurface)
        }
    }

    private func drawerTabButton(title: String, badge: String?, active: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 5) {
                Text(title)
                    .font(.system(size: 11, weight: active ? .semibold : .regular))
                    .foregroundColor(active ? .primary : .secondary)
                if let badge {
                    Text(badge)
                        .font(.system(size: 9.5, weight: .medium))
                        .foregroundColor(.orange)
                }
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .background(
                RoundedRectangle(cornerRadius: 5, style: .continuous)
                    .fill(active ? Color.secondary.opacity(0.16) : Color.clear)
            )
        }
        .buttonStyle(.plain)
    }

    private var drawerSurface: some View {
        RoundedRectangle(cornerRadius: 8, style: .continuous)
            .fill(Color(nsColor: .textBackgroundColor))
            .overlay(
                RoundedRectangle(cornerRadius: 8, style: .continuous)
                    .stroke(Color(nsColor: .separatorColor).opacity(0.65), lineWidth: 0.8)
            )
    }
}

// MARK: - Helper

private func makeLabel(
    size: CGFloat,
    weight: NSFont.Weight,
    monospaced: Bool = false,
    monospacedDigits: Bool = false
) -> NSTextField {
    let tf = NSTextField(labelWithString: "")
    tf.isEditable = false
    tf.isSelectable = false
    tf.isBordered = false
    tf.drawsBackground = false
    tf.maximumNumberOfLines = 1
    tf.usesSingleLineMode = true
    tf.cell?.truncatesLastVisibleLine = true
    if monospaced {
        tf.font = .monospacedSystemFont(ofSize: size, weight: weight)
    } else if monospacedDigits {
        tf.font = .monospacedDigitSystemFont(ofSize: size, weight: weight)
    } else {
        tf.font = .systemFont(ofSize: size, weight: weight)
    }
    return tf
}
