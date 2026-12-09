import AppKit
import CodeBridgeIPC
import Combine
import Foundation
import SwiftUI

enum RecordsTab: String, CaseIterable, Identifiable {
    case toolCalls
    case runs

    var id: String { rawValue }
}

enum ToolCategory: String, Sendable {
    case read
    case search
    case edit
    case shell
    case browser
    case desktop
    case project
    case agent
    case system

    static func classify(_ toolName: String) -> ToolCategory {
        switch toolName {
        case "read", "read_batch", "ls", "quick_outline":
            return .read
        case "find", "grep", "batch_search":
            return .search
        case "write", "edit", "apply_edits":
            return .edit
        case "bash", "run_checks":
            return .shell
        case _ where toolName.hasPrefix("browser_"):
            return .browser
        case _ where toolName.hasPrefix("computer_") || toolName.hasPrefix("preview_"):
            return .desktop
        case _ where toolName.hasPrefix("project_") || toolName.hasPrefix("session_"):
            return .project
        case _ where toolName.hasPrefix("agent_") || toolName == "runs_list" || toolName == "events_wait":
            return .agent
        default:
            return .system
        }
    }

    var symbolName: String {
        switch self {
        case .read: return "doc.text.magnifyingglass"
        case .search: return "magnifyingglass"
        case .edit: return "pencil.and.outline"
        case .shell: return "terminal"
        case .browser: return "globe"
        case .desktop: return "display"
        case .project: return "folder"
        case .agent: return "cpu"
        case .system: return "bolt.horizontal.circle"
        }
    }

    var tintColor: Color {
        switch self {
        case .read: return Color(red: 0.16, green: 0.49, blue: 0.92)
        case .search: return Color(red: 0.06, green: 0.62, blue: 0.58)
        case .edit: return Color(red: 0.56, green: 0.34, blue: 0.88)
        case .shell: return Color(red: 0.89, green: 0.45, blue: 0.12)
        case .browser: return Color(red: 0.31, green: 0.36, blue: 0.84)
        case .desktop: return Color(red: 0.84, green: 0.25, blue: 0.53)
        case .project: return Color(red: 0.22, green: 0.58, blue: 0.42)
        case .agent: return Color(red: 0.72, green: 0.42, blue: 0.15)
        case .system: return Color.secondary
        }
    }

    var localizedLabel: String {
        switch self {
        case .read: return L10n.text("records.cat.read", fallback: "Read")
        case .search: return L10n.text("records.cat.search", fallback: "Search")
        case .edit: return L10n.text("records.cat.edit", fallback: "Edit")
        case .shell: return L10n.text("records.cat.shell", fallback: "Shell")
        case .browser: return L10n.text("records.cat.browser", fallback: "Browser")
        case .desktop: return L10n.text("records.cat.desktop", fallback: "Desktop")
        case .project: return L10n.text("records.cat.project", fallback: "Project")
        case .agent: return L10n.text("records.cat.agent", fallback: "Agent")
        case .system: return L10n.text("records.cat.system", fallback: "System")
        }
    }
}

final class RecordsViewModel: ObservableObject {
    typealias FetchToolCalls = (_ filter: RuntimeToolCallsFilter, _ beforeID: Int?) throws -> RuntimeToolCallsPage
    typealias FetchToolCallDetail = (_ callID: String) throws -> RuntimeToolCallDetailResponse
    typealias FetchRuns = (_ sessionID: String?, _ beforeRunID: String?) throws -> RuntimeRunsPage
    typealias FetchRunInspect = (_ runID: String, _ afterSeq: Int) throws -> RuntimeInspectPage

    @Published var activeTab: RecordsTab = .toolCalls

    // MARK: - Tool Calls State
    @Published var searchQuery: String = ""
    @Published var selectedToolFilter: String = ""
    @Published var selectedStatusFilter: String = ""
    @Published var selectedCallerFilter: String = ""
    @Published var autoRefreshEnabled: Bool = false

    @Published private(set) var calls: [RuntimeToolCallSummary] = []
    @Published private(set) var stats = RuntimeToolCallStats()
    @Published private(set) var callsLoading = false
    @Published private(set) var callsError: String?
    @Published private(set) var callsServerTime: String?
    @Published private(set) var callsHasMore = false
    @Published private(set) var callsNextCursor: Int = 0

    @Published var selectedCallID: String?
    @Published private(set) var selectedCallDetail: RuntimeToolCallDetail?
    @Published private(set) var callDetailLoading = false
    @Published private(set) var callDetailError: String?

    // MARK: - Historical Runs State
    @Published var runSessionFilter: String = ""
    @Published private(set) var runs: [RuntimeRun] = []
    @Published private(set) var runsLoading = false
    @Published private(set) var runsError: String?
    @Published private(set) var runsServerTime: String?
    @Published private(set) var runsHasMore = false
    @Published private(set) var runsNextCursor: String?

    @Published var selectedRunID: String?
    @Published private(set) var selectedRunDetail: RuntimeInspectPage?
    @Published private(set) var runDetailLoading = false
    @Published private(set) var runDetailError: String?

    private let fetchToolCalls: FetchToolCalls
    private let fetchToolCallDetail: FetchToolCallDetail
    private let fetchRuns: FetchRuns
    private let fetchRunInspect: FetchRunInspect
    private let worker: DispatchQueue

    private var callsGeneration = UUID()
    private var callDetailGeneration = UUID()
    private var runsGeneration = UUID()
    private var runDetailGeneration = UUID()
    private var autoRefreshTimer: Timer?

    var openBrowseGrantsHandler: (() -> Void)?
    var openClassicInspectorHandler: (() -> Void)?

    init(
        fetchToolCalls: FetchToolCalls? = nil,
        fetchToolCallDetail: FetchToolCallDetail? = nil,
        fetchRuns: FetchRuns? = nil,
        fetchRunInspect: FetchRunInspect? = nil,
        worker: DispatchQueue = DispatchQueue(label: "com.codebridge.records.ui", qos: .userInitiated, attributes: .concurrent)
    ) {
        self.fetchToolCalls = fetchToolCalls ?? { filter, beforeID in
            try RuntimeReadClient().toolCalls(filter: filter, beforeID: beforeID, limit: 60)
        }
        self.fetchToolCallDetail = fetchToolCallDetail ?? { callID in
            try RuntimeReadClient().toolCallDetail(callID: callID)
        }
        self.fetchRuns = fetchRuns ?? { sessionID, beforeRunID in
            try RuntimeReadClient().runs(sessionID: sessionID, before: beforeRunID, limit: 50)
        }
        self.fetchRunInspect = fetchRunInspect ?? { runID, afterSeq in
            try RuntimeReadClient().inspect(runID: runID, after: afterSeq, limit: 50)
        }
        self.worker = worker
    }

    deinit {
        autoRefreshTimer?.invalidate()
    }

    var hasActiveCallFilters: Bool {
        !searchQuery.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            || !selectedToolFilter.isEmpty
            || !selectedStatusFilter.isEmpty
            || !selectedCallerFilter.isEmpty
    }

    var currentFilter: RuntimeToolCallsFilter {
        let trimmed = searchQuery.trimmingCharacters(in: .whitespacesAndNewlines)
        return RuntimeToolCallsFilter(
            toolName: selectedToolFilter.isEmpty ? nil : selectedToolFilter,
            status: selectedStatusFilter.isEmpty ? nil : selectedStatusFilter,
            callerClass: selectedCallerFilter.isEmpty ? nil : selectedCallerFilter,
            query: trimmed.isEmpty ? nil : trimmed
        )
    }

    func setAutoRefresh(_ enabled: Bool) {
        autoRefreshEnabled = enabled
        autoRefreshTimer?.invalidate()
        autoRefreshTimer = nil
        guard enabled else { return }
        autoRefreshTimer = Timer.scheduledTimer(withTimeInterval: 3.0, repeats: true) { [weak self] _ in
            guard let self else { return }
            if self.activeTab == .toolCalls {
                self.refreshToolCalls(preserveSelection: true)
            } else {
                self.refreshRuns(preserveSelection: true)
            }
        }
    }

    func stopAutoRefresh() {
        autoRefreshTimer?.invalidate()
        autoRefreshTimer = nil
        autoRefreshEnabled = false
    }

    func resetCallFilters() {
        searchQuery = ""
        selectedToolFilter = ""
        selectedStatusFilter = ""
        selectedCallerFilter = ""
        refreshToolCalls(preserveSelection: true)
    }

    func refreshActiveTab() {
        if activeTab == .toolCalls {
            refreshToolCalls(preserveSelection: true)
        } else {
            refreshRuns(preserveSelection: true)
        }
    }

    func refreshToolCalls(preserveSelection: Bool = true) {
        loadToolCalls(append: false, preserveSelection: preserveSelection)
    }

    func loadMoreToolCalls() {
        guard callsHasMore, callsNextCursor > 0, !callsLoading else { return }
        loadToolCalls(append: true, preserveSelection: true)
    }

    private func loadToolCalls(append: Bool, preserveSelection: Bool) {
        let generation = UUID()
        callsGeneration = generation
        callsLoading = true
        if !append {
            callsError = nil
        }
        let filter = currentFilter
        let cursor: Int? = append ? callsNextCursor : nil
        let reader = fetchToolCalls

        worker.async { [weak self] in
            let result = Result { try reader(filter, cursor) }
            DispatchQueue.main.async {
                guard let self, self.callsGeneration == generation else { return }
                self.callsLoading = false
                switch result {
                case .success(let page):
                    self.stats = page.stats
                    self.callsServerTime = page.server_time
                    self.callsHasMore = page.has_more
                    self.callsNextCursor = page.next_cursor
                    self.callsError = nil
                    if append {
                        var seen = Set(self.calls.map(\.call_id))
                        let extra = page.calls.filter { seen.insert($0.call_id).inserted }
                        self.calls.append(contentsOf: extra)
                    } else {
                        self.calls = page.calls
                    }
                    if let current = self.selectedCallID,
                       preserveSelection,
                       self.calls.contains(where: { $0.call_id == current }) {
                        // Keep current selection.
                    } else if let first = self.calls.first {
                        self.selectToolCall(first.call_id)
                    } else {
                        self.selectedCallID = nil
                        self.selectedCallDetail = nil
                        self.callDetailError = nil
                    }
                case .failure(let error):
                    self.callsError = String(describing: error)
                }
            }
        }
    }

    func selectToolCall(_ callID: String?) {
        selectedCallID = callID
        callDetailError = nil
        guard let callID, !callID.isEmpty else {
            selectedCallDetail = nil
            callDetailLoading = false
            return
        }
        let generation = UUID()
        callDetailGeneration = generation
        callDetailLoading = true
        let reader = fetchToolCallDetail

        worker.async { [weak self] in
            let result = Result { try reader(callID) }
            DispatchQueue.main.async {
                guard let self, self.callDetailGeneration == generation, self.selectedCallID == callID else { return }
                self.callDetailLoading = false
                switch result {
                case .success(let response):
                    self.selectedCallDetail = response.call
                    self.callDetailError = nil
                case .failure(let error):
                    self.selectedCallDetail = nil
                    self.callDetailError = String(describing: error)
                }
            }
        }
    }

    // MARK: - Runs Loading

    func refreshRuns(preserveSelection: Bool = true) {
        loadRuns(append: false, preserveSelection: preserveSelection)
    }

    func loadMoreRuns() {
        guard runsHasMore, let cursor = runsNextCursor, !cursor.isEmpty, !runsLoading else { return }
        loadRuns(append: true, preserveSelection: true)
    }

    private func loadRuns(append: Bool, preserveSelection: Bool) {
        let generation = UUID()
        runsGeneration = generation
        runsLoading = true
        if !append {
            runsError = nil
        }
        let trimmed = runSessionFilter.trimmingCharacters(in: .whitespacesAndNewlines)
        let sessionFilter: String? = trimmed.isEmpty ? nil : trimmed
        let cursor: String? = append ? runsNextCursor : nil
        let reader = fetchRuns

        worker.async { [weak self] in
            let result = Result { try reader(sessionFilter, cursor) }
            DispatchQueue.main.async {
                guard let self, self.runsGeneration == generation else { return }
                self.runsLoading = false
                switch result {
                case .success(let page):
                    self.runsServerTime = page.server_time
                    self.runsHasMore = page.has_more
                    self.runsNextCursor = page.has_more ? page.next_cursor : nil
                    self.runsError = nil
                    if append {
                        var seen = Set(self.runs.map(\.run_id))
                        let extra = page.runs.filter { seen.insert($0.run_id).inserted }
                        self.runs.append(contentsOf: extra)
                    } else {
                        self.runs = page.runs
                    }
                    if let current = self.selectedRunID,
                       preserveSelection,
                       self.runs.contains(where: { $0.run_id == current }) {
                        // Keep selection.
                    } else if let first = self.runs.first {
                        self.selectRun(first.run_id)
                    } else {
                        self.selectedRunID = nil
                        self.selectedRunDetail = nil
                        self.runDetailError = nil
                    }
                case .failure(let error):
                    self.runsError = String(describing: error)
                }
            }
        }
    }

    func selectRun(_ runID: String?) {
        selectedRunID = runID
        runDetailError = nil
        guard let runID, !runID.isEmpty else {
            selectedRunDetail = nil
            runDetailLoading = false
            return
        }
        let generation = UUID()
        runDetailGeneration = generation
        runDetailLoading = true
        let reader = fetchRunInspect

        worker.async { [weak self] in
            let result = Result { try reader(runID, 0) }
            DispatchQueue.main.async {
                guard let self, self.runDetailGeneration == generation, self.selectedRunID == runID else { return }
                self.runDetailLoading = false
                switch result {
                case .success(let page):
                    self.selectedRunDetail = page
                    self.runDetailError = nil
                case .failure(let error):
                    self.selectedRunDetail = nil
                    self.runDetailError = String(describing: error)
                }
            }
        }
    }

    static func statusLabel(_ status: String) -> String {
        switch status {
        case "ok", "completed":
            return L10n.text("records.status.ok", fallback: "Success")
        case "error", "failed":
            return L10n.text("records.status.error", fallback: "Error")
        case "denied", "cancelled":
            return L10n.text("records.status.denied", fallback: "Denied")
        case "approval_required":
            return L10n.text("records.status.approval", fallback: "Approval")
        case "running", "queued":
            return L10n.text("records.status.running", fallback: "Running")
        default:
            return status
        }
    }

    static func statusColor(_ status: String) -> Color {
        switch status {
        case "ok", "completed":
            return Color(red: 0.12, green: 0.68, blue: 0.38)
        case "error", "failed":
            return Color(red: 0.88, green: 0.25, blue: 0.24)
        case "denied", "cancelled":
            return Color(red: 0.87, green: 0.48, blue: 0.10)
        case "approval_required":
            return Color(red: 0.78, green: 0.56, blue: 0.08)
        case "running", "queued":
            return Color(red: 0.16, green: 0.49, blue: 0.92)
        default:
            return .secondary
        }
    }

    static func callerLabel(_ callerClass: String) -> String {
        switch callerClass {
        case "remote_ai":
            return L10n.text("records.caller.remote", fallback: "ChatGPT / Remote")
        case "local_mcp":
            return L10n.text("records.caller.local", fallback: "Local MCP")
        default:
            return callerClass
        }
    }

    static func latencyColor(_ ms: Int) -> Color {
        if ms < 250 { return Color(red: 0.12, green: 0.65, blue: 0.36) }
        if ms < 2000 { return Color(red: 0.85, green: 0.52, blue: 0.10) }
        return Color(red: 0.88, green: 0.25, blue: 0.24)
    }

    static func formatDuration(_ ms: Int) -> String {
        if ms < 1000 { return "\(ms) ms" }
        return String(format: "%.2f s", Double(ms) / 1000.0)
    }

    static func copyToPasteboard(_ text: String) {
        let pb = NSPasteboard.general
        pb.clearContents()
        pb.setString(text, forType: .string)
    }
}
