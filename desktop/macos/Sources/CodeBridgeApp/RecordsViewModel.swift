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

enum RecordsSidebarSelection: Hashable {
    case dotMessages
    case allCalls
    case session(String)
    case run(String)
}

struct CallerDisplayInfo: Equatable {
    let key: String
    let label: String
    let symbolName: String
    let tintColor: Color
}

struct ConnectedAppFilterSeed: Equatable {
    let id: String
    let displayName: String
    let accountNote: String?
    let appearance: CallerDisplayInfo
    let isLive: Bool
    let isStandby: Bool
    let oauthClientID: String?

    init(
        id: String? = nil,
        displayName: String? = nil,
        accountNote: String? = nil,
        appearance: CallerDisplayInfo,
        isLive: Bool,
        isStandby: Bool = false,
        oauthClientID: String? = nil
    ) {
        self.id = (id?.isEmpty == false) ? id! : appearance.key
        self.displayName = (displayName?.isEmpty == false) ? displayName! : appearance.label
        let trimmedNote = accountNote?.trimmingCharacters(in: .whitespacesAndNewlines)
        self.accountNote = (trimmedNote?.isEmpty == false) ? trimmedNote : nil
        self.appearance = appearance
        self.isLive = isLive
        self.isStandby = isStandby
        self.oauthClientID = oauthClientID
    }
}

struct AppFilterOption: Identifiable, Equatable {
    let id: String
    let info: CallerDisplayInfo
    let displayName: String
    let accountNote: String?
    let count: Int
    let matchingRawClients: [String]
    let isConnectedApp: Bool
    let isLiveApp: Bool
    let isStandbyApp: Bool
    let connectedAppID: String?
    let isMultiAccountFamily: Bool

    var displayTitleWithNote: String {
        guard let note = accountNote, !note.isEmpty else { return displayName }
        return "\(displayName) · \(note)"
    }
}

struct HostFilterSeed: Equatable, Sendable {
    let hostID: String
    let displayName: String
    let note: String?
    let isLocal: Bool
    let online: Bool
    let os: String?
    let arch: String?

    init(
        hostID: String,
        displayName: String,
        note: String? = nil,
        isLocal: Bool = false,
        online: Bool = true,
        os: String? = nil,
        arch: String? = nil
    ) {
        self.hostID = hostID
        self.displayName = displayName
        let trimmed = note?.trimmingCharacters(in: .whitespacesAndNewlines)
        self.note = (trimmed?.isEmpty == false) ? trimmed : nil
        self.isLocal = isLocal
        self.online = online
        self.os = os
        self.arch = arch
    }
}

struct HostFilterOption: Identifiable, Equatable, Sendable {
    var id: String { hostID }
    let hostID: String
    let displayName: String
    let note: String?
    let isLocal: Bool
    let online: Bool
    let os: String?
    let arch: String?
    let count: Int

    var displayTitleWithNote: String {
        guard let note, !note.isEmpty else { return displayName }
        return "\(displayName) · \(note)"
    }
}

struct AgentSessionGroup: Identifiable, Equatable {
    let id: String
    let title: String
    let workspace: String?
    let callerClass: String
    let principalID: String?
    let hostID: String?
    let clientName: String?
    let startedAt: String
    let endedAt: String
    let calls: [RuntimeToolCallSummary] // chronological oldest -> newest
    let errorCount: Int
    let totalDurationMS: Int
    let totalArgsTokens: Int
    let totalResultTokens: Int
    let callerDisplay: CallerDisplayInfo

    var totalTokens: Int {
        totalArgsTokens + totalResultTokens
    }
}

struct AgentTurnGroup: Identifiable, Equatable {
    let id: String
    let startedAt: String
    let endedAt: String
    let callerClass: String
    let principalID: String?
    let hostID: String?
    let clientName: String?
    let workspace: String?
    let calls: [RuntimeToolCallSummary]
    let totalDurationMS: Int
    let errorCount: Int
    let totalArgsTokens: Int
    let totalResultTokens: Int
    let callerDisplay: CallerDisplayInfo

    var totalTokens: Int {
        totalArgsTokens + totalResultTokens
    }
}

struct VisibleTranscriptStats: Equatable {
    var total: Int = 0
    var okCount: Int = 0
    var issueCount: Int = 0
    var avgDurationMS: Int = 0
    var totalTokens: Int = 0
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
        case "search", "find", "grep", "batch_search":
            return .search
        case "write", "edit", "apply_edits":
            return .edit
        case "bash", "run_checks", "shell_wait":
            return .shell
        case _ where toolName.hasPrefix("browser_"):
            return .browser
        case _ where toolName.hasPrefix("computer_") || toolName.hasPrefix("preview_"):
            return .desktop
        case _ where toolName.hasPrefix("project_") || toolName.hasPrefix("session_"):
            return .project
        case _ where toolName.hasPrefix("agent_") || toolName.hasPrefix("message_") || toolName.hasPrefix("dot_") || toolName == "runs_list" || toolName == "events_wait":
            return .agent
        default:
            return .system
        }
    }

    var symbolName: String {
        switch self {
        case .read: return "doc.text"
        case .search: return "magnifyingglass"
        case .edit: return "pencil"
        case .shell: return "terminal"
        case .browser: return "globe"
        case .desktop: return "display"
        case .project: return "folder"
        case .agent: return "cpu"
        case .system: return "bolt.horizontal"
        }
    }

    var tintColor: Color {
        switch self {
        case .read: return CBColor.info
        case .search: return CBColor.teal
        case .edit: return CBColor.purple
        case .shell: return CBColor.warning
        case .browser: return CBColor.indigo
        case .desktop: return CBColor.pink
        case .project: return CBColor.positive
        case .agent: return CBColor.warning
        case .system: return CBColor.neutral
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

    static func actionVerb(for toolName: String) -> String {
        switch toolName {
        case "read":
            return L10n.text("records.verb.read", fallback: "Read")
        case "read_batch":
            return L10n.text("records.verb.read_batch", fallback: "Read batch")
        case "quick_outline":
            return L10n.text("records.verb.quick_outline", fallback: "Outlined")
        case "ls":
            return L10n.text("records.verb.ls", fallback: "Listed")
        case "search", "find", "grep", "batch_search":
            return L10n.text("records.verb.search", fallback: "Searched")
        case "edit", "apply_edits":
            return L10n.text("records.verb.edit", fallback: "Edited")
        case "write":
            return L10n.text("records.verb.write", fallback: "Wrote")
        case "bash":
            return L10n.text("records.verb.bash", fallback: "Ran command")
        case "run_checks":
            return L10n.text("records.verb.run_checks", fallback: "Ran checks")
        case "shell_wait":
            return L10n.text("records.verb.shell_wait", fallback: "Awaited shell job")
        case "health", "ping":
            return L10n.text("records.verb.health", fallback: "Checked host")
        case "message_dispatch", "dot_send":
            return L10n.text("records.verb.message_dispatch", fallback: "Dispatched message")
        case "message_post", "dot_reply":
            return L10n.text("records.verb.message_post", fallback: "Posted message")
        case "message_list", "message_get", "dot_inbox", "dot_message_get":
            return L10n.text("records.verb.message_list", fallback: "Read messages")
        case "message_wait", "dot_wait":
            return L10n.text("records.verb.message_wait", fallback: "Awaited message")
        case "message_subscriptions", "dot_subscriptions":
            return L10n.text("records.verb.message_subscriptions", fallback: "Listed subscriptions")
        default:
            return classify(toolName).localizedLabel
        }
    }
}

final class RecordsViewModel: ObservableObject {
    typealias FetchToolCalls = (_ filter: RuntimeToolCallsFilter, _ beforeID: Int?) throws -> RuntimeToolCallsPage
    typealias FetchToolCallDetail = (_ callID: String) throws -> RuntimeToolCallDetailResponse
    typealias DeleteToolCalls = (_ callIDs: [String], _ deleteAll: Bool) throws -> RuntimeToolCallsDeleteResponse
    typealias FetchRuns = (_ sessionID: String?, _ beforeRunID: String?) throws -> RuntimeRunsPage
    typealias FetchRunInspect = (_ runID: String, _ afterSeq: Int) throws -> RuntimeInspectPage
    typealias DeleteRuns = (_ runIDs: [String], _ deleteAll: Bool) throws -> RuntimeRunsDeleteResponse

    @Published var activeTab: RecordsTab = .toolCalls
    @Published var sidebarSelection: RecordsSidebarSelection = .allCalls {
        didSet {
            if oldValue != sidebarSelection && !isBatchUpdating {
                recomputeVisibleTranscript()
            }
        }
    }
    @Published var chronologicalOrder: Bool = true {
        didSet {
            if oldValue != chronologicalOrder && !isBatchUpdating {
                recomputeVisibleTranscript()
            }
        }
    }
    @Published var showTelemetryPanel: Bool = false
    @Published var searchFocusToken: Int = 0

    // MARK: - Tool Calls State
    @Published var searchQuery: String = ""
    @Published var selectedToolFilter: String = ""
    @Published var selectedStatusFilter: String = ""
    @Published var selectedCallerFilter: String = ""
    @Published var selectedPrincipalFilter: String = ""
    @Published var selectedHostFilter: String = "" {
        didSet {
            if oldValue != selectedHostFilter && !isBatchUpdating {
                recomputeFilterCaches()
                recomputeVisibleTranscript()
            }
        }
    }
    @Published var selectedClientFilter: String = ""
    @Published var selectedAppFilterKey: String = "" {
        didSet {
            if oldValue != selectedAppFilterKey && !isBatchUpdating {
                recomputeFilterCaches()
                recomputeVisibleTranscript()
            }
        }
    }
    @Published var hostSeeds: [HostFilterSeed] = [] {
        didSet {
            if oldValue != hostSeeds && !isBatchUpdating {
                recomputeFilterCaches()
                if !selectedHostFilter.isEmpty {
                    recomputeVisibleTranscript()
                }
            }
        }
    }
    @Published var connectedAppSeeds: [ConnectedAppFilterSeed] = [] {
        didSet {
            if oldValue != connectedAppSeeds && !isBatchUpdating {
                recomputeFilterCaches()
                if !selectedAppFilterKey.isEmpty {
                    recomputeVisibleTranscript()
                }
            }
        }
    }
    @Published var autoRefreshEnabled: Bool = false

    @Published private(set) var calls: [RuntimeToolCallSummary] = []
    @Published private(set) var sessions: [AgentSessionGroup] = []
    @Published private(set) var cachedVisibleTurns: [AgentTurnGroup] = []
    @Published private(set) var cachedVisibleStats = VisibleTranscriptStats()
    private(set) var cachedVisibleTranscriptCalls: [RuntimeToolCallSummary] = []
    private var cachedAvailableHostFilters: [HostFilterOption] = []
    private var cachedHostDisplayByLowerID: [String: (label: String, titleWithNote: String)] = [:]
    private var cachedLocalHostSeedID: String?
    private var cachedLocalHostSeedIDLower: String?
    private var cachedAvailableAppFilters: [AppFilterOption] = []
    private var cachedConnectedAppFilterOptions: [AppFilterOption] = []
    private var cachedOtherAppFilterOptions: [AppFilterOption] = []
    private var cachedActiveAppFilterOption: AppFilterOption?
    private var cachedHasHistoricalHTTPMCPCalls = false
    private var cachedSiblingNotesMap: [String: Set<String>] = [:]
    private var cachedFilteredSessions: [AgentSessionGroup] = []
    private var cachedFilteredCallsCount = 0
    private var isBatchUpdating = false
    @Published private(set) var stats = RuntimeToolCallStats()
    @Published private(set) var callsLoading = false
    @Published private(set) var deletingCalls = false
    @Published private(set) var callsError: String?
    private(set) var callsServerTime: String?
    @Published private(set) var callsHasMore = false
    @Published private(set) var callsNextCursor: Int = 0

    // Inline multi-expand + cached detail map for Agent Transcript mode
    @Published var expandedCallIDs: Set<String> = []
    @Published private(set) var detailsByID: [String: RuntimeToolCallDetail] = [:]
    @Published private(set) var loadingDetailIDs: Set<String> = []
    @Published private(set) var detailErrorsByID: [String: String] = [:]

    // Retained compatibility properties
    @Published var selectedCallID: String?
    @Published private(set) var selectedCallDetail: RuntimeToolCallDetail?
    @Published private(set) var callDetailLoading = false
    @Published private(set) var callDetailError: String?

    // MARK: - Historical Runs State
    @Published var runSessionFilter: String = ""
    @Published private(set) var runs: [RuntimeRun] = []
    @Published private(set) var runsLoading = false
    @Published private(set) var deletingRuns = false
    @Published private(set) var runsError: String?
    private(set) var runsServerTime: String?
    @Published private(set) var runsHasMore = false
    @Published private(set) var runsNextCursor: String?

    @Published var selectedRunID: String?
    @Published private(set) var selectedRunDetail: RuntimeInspectPage?
    @Published private(set) var runDetailLoading = false
    @Published private(set) var runDetailError: String?

    let dotViewModel: DotMessagesViewModel

    private let fetchToolCalls: FetchToolCalls
    private let fetchToolCallDetail: FetchToolCallDetail
    private let deleteToolCallsAction: DeleteToolCalls
    private let fetchRuns: FetchRuns
    private let fetchRunInspect: FetchRunInspect
    private let deleteRunsAction: DeleteRuns
    private let isTextInputComposing: () -> Bool
    private let worker: DispatchQueue
    private let maxCachedDetails: Int

    private var callsGeneration = UUID()
    private var callDetailGeneration = UUID()
    private var runsGeneration = UUID()
    private var runDetailGeneration = UUID()
    private(set) var callsRefreshInFlight = false
    private var runsRefreshInFlight = false
    private var autoRefreshTimer: Timer?
    private var lastObservedLatestID: Int = 0
    private var lastLoadedFilter: RuntimeToolCallsFilter?
    private var appFilterBackedByClientFilter: String?
    private var detailCacheOrder: [String] = []

    var openBrowseGrantsHandler: (() -> Void)?
    var openClassicInspectorHandler: (() -> Void)?
    var onEditConnectedAppNote: ((String) -> Void)?

    static func isKeyWindowComposingMarkedText() -> Bool {
        guard let responder = NSApp?.keyWindow?.firstResponder as? NSTextInputClient else {
            return false
        }
        return responder.hasMarkedText()
    }

    init(
        fetchToolCalls: FetchToolCalls? = nil,
        fetchToolCallDetail: FetchToolCallDetail? = nil,
        deleteToolCalls: DeleteToolCalls? = nil,
        fetchRuns: FetchRuns? = nil,
        fetchRunInspect: FetchRunInspect? = nil,
        deleteRuns: DeleteRuns? = nil,
        dotViewModel: DotMessagesViewModel = DotMessagesViewModel(),
        isTextInputComposing: @escaping () -> Bool = RecordsViewModel.isKeyWindowComposingMarkedText,
        worker: DispatchQueue = DispatchQueue(label: "com.codebridge.records.ui", qos: .userInitiated, attributes: .concurrent),
        maxCachedDetails: Int = 25
    ) {
        self.dotViewModel = dotViewModel
        self.fetchToolCalls = fetchToolCalls ?? { filter, beforeID in
            try RuntimeReadClient().toolCalls(filter: filter, beforeID: beforeID, limit: 100)
        }
        self.fetchToolCallDetail = fetchToolCallDetail ?? { callID in
            try RuntimeReadClient().toolCallDetail(callID: callID)
        }
        self.deleteToolCallsAction = deleteToolCalls ?? { callIDs, deleteAll in
            try RuntimeReadClient().deleteToolCalls(callIDs: callIDs, deleteAll: deleteAll)
        }
        self.fetchRuns = fetchRuns ?? { sessionID, beforeRunID in
            try RuntimeReadClient().runs(sessionID: sessionID, before: beforeRunID, limit: 50)
        }
        self.fetchRunInspect = fetchRunInspect ?? { runID, afterSeq in
            try RuntimeReadClient().inspect(runID: runID, after: afterSeq, limit: 50)
        }
        self.deleteRunsAction = deleteRuns ?? { runIDs, deleteAll in
            try RuntimeReadClient().deleteRuns(runIDs: runIDs, deleteAll: deleteAll)
        }
        self.isTextInputComposing = isTextInputComposing
        self.worker = worker
        self.maxCachedDetails = max(1, maxCachedDetails)
    }

    deinit {
        autoRefreshTimer?.invalidate()
    }

    var hasActiveCallFilters: Bool {
        !searchQuery.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            || !selectedToolFilter.isEmpty
            || !selectedStatusFilter.isEmpty
            || !selectedCallerFilter.isEmpty
            || !selectedPrincipalFilter.isEmpty
            || !selectedHostFilter.isEmpty
            || !selectedClientFilter.isEmpty
            || !selectedAppFilterKey.isEmpty
    }

    var hasNonAppCallFilters: Bool {
        !searchQuery.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            || !selectedToolFilter.isEmpty
            || !selectedStatusFilter.isEmpty
            || !selectedCallerFilter.isEmpty
            || !selectedPrincipalFilter.isEmpty
            || !selectedHostFilter.isEmpty
            || (!selectedClientFilter.isEmpty && selectedClientFilter != appFilterBackedByClientFilter)
    }

    private var localHostSeedID: String? {
        cachedLocalHostSeedID
    }

    func normalizedHostID(_ raw: String?) -> String {
        let trimmed = (raw ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty {
            return cachedLocalHostSeedID ?? ""
        }
        return trimmed
    }

    func matchesActiveHostFilter(_ rawHostID: String?) -> Bool {
        let target = selectedHostFilter.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !target.isEmpty else { return true }
        let trimmed = (rawHostID ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.caseInsensitiveCompare(target) == .orderedSame {
            return true
        }
        if trimmed.isEmpty, let localID = cachedLocalHostSeedID, localID.caseInsensitiveCompare(target) == .orderedSame {
            return true
        }
        return false
    }

    var availableHostFilters: [HostFilterOption] {
        cachedAvailableHostFilters
    }

    func hostDisplayLabel(for rawHostID: String?) -> String? {
        let norm = normalizedHostID(rawHostID)
        guard !norm.isEmpty else { return nil }
        if let entry = cachedHostDisplayByLowerID[norm.lowercased()] {
            return entry.label
        }
        return norm
    }

    func hostDisplayTitleWithNote(for rawHostID: String?) -> String? {
        let norm = normalizedHostID(rawHostID)
        guard !norm.isEmpty else { return nil }
        if let entry = cachedHostDisplayByLowerID[norm.lowercased()] {
            return entry.titleWithNote
        }
        return norm
    }

    func isLocalHost(_ rawHostID: String?) -> Bool {
        let trimmed = (rawHostID ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty { return true }
        if let localLower = cachedLocalHostSeedIDLower {
            return trimmed.lowercased() == localLower
        }
        return false
    }

    private func recomputeFilterCaches() {
        // 1. Host lookup tables + counts in a single O(seeds + calls) pass.
        cachedLocalHostSeedID = hostSeeds.first(where: \.isLocal)?.hostID
        cachedLocalHostSeedIDLower = cachedLocalHostSeedID?.lowercased()

        var displayMap: [String: (label: String, titleWithNote: String)] = [:]
        displayMap.reserveCapacity(hostSeeds.count)
        var hostByID: [String: HostFilterSeed] = [:]
        hostByID.reserveCapacity(hostSeeds.count + stats.distinct_hosts.count + 2)
        var hostCounts: [String: Int] = [:]

        for seed in hostSeeds {
            let key = seed.hostID.lowercased()
            hostByID[key] = seed
            let titleWithNote: String
            if let note = seed.note, !note.isEmpty {
                titleWithNote = "\(seed.displayName) · \(note)"
            } else {
                titleWithNote = seed.displayName
            }
            displayMap[key] = (seed.displayName, titleWithNote)
        }
        cachedHostDisplayByLowerID = displayMap

        for hid in stats.distinct_hosts {
            let trimmed = hid.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !trimmed.isEmpty else { continue }
            let key = trimmed.lowercased()
            if hostByID[key] == nil {
                hostByID[key] = HostFilterSeed(hostID: trimmed, displayName: trimmed, isLocal: false, online: false)
            }
        }
        for call in calls {
            let norm = normalizedHostID(call.host_id)
            guard !norm.isEmpty else { continue }
            let key = norm.lowercased()
            if hostByID[key] == nil {
                hostByID[key] = HostFilterSeed(hostID: norm, displayName: norm, isLocal: false, online: false)
            }
            hostCounts[key, default: 0] += 1
        }
        if !selectedHostFilter.isEmpty {
            let key = selectedHostFilter.lowercased()
            if hostByID[key] == nil {
                hostByID[key] = HostFilterSeed(hostID: selectedHostFilter, displayName: selectedHostFilter, isLocal: false, online: false)
            }
        }
        cachedAvailableHostFilters = hostByID.values.map { seed in
            HostFilterOption(
                hostID: seed.hostID,
                displayName: seed.displayName,
                note: seed.note,
                isLocal: seed.isLocal,
                online: seed.online,
                os: seed.os,
                arch: seed.arch,
                count: hostCounts[seed.hostID.lowercased()] ?? 0
            )
        }.sorted { lhs, rhs in
            if lhs.isLocal != rhs.isLocal { return lhs.isLocal && !rhs.isLocal }
            if lhs.online != rhs.online { return lhs.online && !rhs.online }
            if lhs.count != rhs.count { return lhs.count > rhs.count }
            return lhs.displayName.localizedCaseInsensitiveCompare(rhs.displayName) == .orderedAscending
        }

        // 2. App filters in a single O(seeds + calls + distinct_clients) pass (was O(seeds * calls^2)).
        var familyCounts: [String: Int] = [:]
        var siblingNotes: [String: Set<String>] = [:]
        var connectedFamilyKeys = Set<String>()
        for seed in connectedAppSeeds {
            let fKey = seed.appearance.key
            familyCounts[fKey, default: 0] += 1
            connectedFamilyKeys.insert(fKey)
            if let note = seed.accountNote?.lowercased(), !note.isEmpty {
                siblingNotes[fKey, default: []].insert(note)
            }
        }
        cachedSiblingNotesMap = siblingNotes

        struct SeedAccumulator {
            let stub: AppFilterOption
            let sibs: Set<String>
            var matchCount: Int = 0
            var rawClients: Set<String> = []
        }

        var accumulators: [SeedAccumulator] = []
        accumulators.reserveCapacity(connectedAppSeeds.count)
        var indicesByFamily: [String: [Int]] = [:]
        var usedConnectedIDs = Set<String>()
        for seed in connectedAppSeeds {
            let fKey = seed.appearance.key
            let isMulti = (familyCounts[fKey] ?? 0) > 1
            let optionID = isMulti ? seed.id : fKey
            if usedConnectedIDs.contains(optionID) { continue }
            usedConnectedIDs.insert(optionID)
            let stub = AppFilterOption(
                id: optionID,
                info: seed.appearance,
                displayName: seed.displayName,
                accountNote: seed.accountNote,
                count: 0,
                matchingRawClients: [],
                isConnectedApp: true,
                isLiveApp: seed.isLive,
                isStandbyApp: seed.isStandby,
                connectedAppID: seed.id,
                isMultiAccountFamily: isMulti
            )
            let idx = accumulators.count
            accumulators.append(SeedAccumulator(stub: stub, sibs: siblingNotes[fKey] ?? []))
            indicesByFamily[fKey, default: []].append(idx)
        }

        var otherInfoByKey: [String: CallerDisplayInfo] = [:]
        var otherCountByKey: [String: Int] = [:]
        var otherRawClientsByKey: [String: Set<String>] = [:]

        for call in calls {
            let rawTrimmed = (call.client_name ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            if !rawTrimmed.isEmpty && Self.isInternalProbeClientName(rawTrimmed) {
                continue
            }
            let info = Self.resolveCallerDisplay(
                callerClass: call.caller_class,
                clientName: call.client_name,
                principalID: call.principal_id
            )
            if let familyIndices = indicesByFamily[info.key] {
                for idx in familyIndices {
                    if Self.clientMatchesOptionResolved(
                        info: info,
                        rawTrimmed: rawTrimmed,
                        option: accumulators[idx].stub,
                        siblingNotes: accumulators[idx].sibs
                    ) {
                        accumulators[idx].matchCount += 1
                        if !rawTrimmed.isEmpty {
                            accumulators[idx].rawClients.insert(rawTrimmed)
                        }
                    }
                }
            } else if !connectedFamilyKeys.contains(info.key) {
                if otherInfoByKey[info.key] == nil {
                    otherInfoByKey[info.key] = info
                }
                otherCountByKey[info.key, default: 0] += 1
                if !rawTrimmed.isEmpty {
                    otherRawClientsByKey[info.key, default: []].insert(rawTrimmed)
                }
            }
        }

        for raw in stats.distinct_clients {
            let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !trimmed.isEmpty else { continue }
            let lower = trimmed.lowercased()
            if lower.hasPrefix("codebridge-embedded-hub")
                || lower.hasPrefix("codebridged-hub-link")
                || Self.isInternalProbeClientName(trimmed) {
                continue
            }
            let info = Self.resolveCallerDisplay(
                callerClass: "remote_ai",
                clientName: trimmed,
                principalID: nil
            )
            if let familyIndices = indicesByFamily[info.key] {
                for idx in familyIndices {
                    if Self.clientMatchesOptionResolved(
                        info: info,
                        rawTrimmed: trimmed,
                        option: accumulators[idx].stub,
                        siblingNotes: accumulators[idx].sibs
                    ) {
                        accumulators[idx].rawClients.insert(trimmed)
                    }
                }
            } else if !connectedFamilyKeys.contains(info.key) {
                if otherInfoByKey[info.key] == nil {
                    otherInfoByKey[info.key] = info
                }
                otherRawClientsByKey[info.key, default: []].insert(trimmed)
            }
        }

        let connectedOptions = accumulators.map { acc in
            AppFilterOption(
                id: acc.stub.id,
                info: acc.stub.info,
                displayName: acc.stub.displayName,
                accountNote: acc.stub.accountNote,
                count: acc.matchCount,
                matchingRawClients: acc.rawClients.sorted(),
                isConnectedApp: true,
                isLiveApp: acc.stub.isLiveApp,
                isStandbyApp: acc.stub.isStandbyApp,
                connectedAppID: acc.stub.connectedAppID,
                isMultiAccountFamily: acc.stub.isMultiAccountFamily
            )
        }
        let otherOptions = otherInfoByKey.values.map { info in
            AppFilterOption(
                id: info.key,
                info: info,
                displayName: info.label,
                accountNote: nil,
                count: otherCountByKey[info.key] ?? 0,
                matchingRawClients: Array(otherRawClientsByKey[info.key] ?? []).sorted(),
                isConnectedApp: false,
                isLiveApp: false,
                isStandbyApp: false,
                connectedAppID: nil,
                isMultiAccountFamily: false
            )
        }

        let allAppFilters = (connectedOptions + otherOptions).sorted { lhs, rhs in
            if lhs.isConnectedApp != rhs.isConnectedApp {
                return lhs.isConnectedApp && !rhs.isConnectedApp
            }
            if lhs.count != rhs.count { return lhs.count > rhs.count }
            if lhs.isLiveApp != rhs.isLiveApp {
                return lhs.isLiveApp && !rhs.isLiveApp
            }
            let labelOrder = lhs.displayName.localizedCaseInsensitiveCompare(rhs.displayName)
            if labelOrder != .orderedSame { return labelOrder == .orderedAscending }
            return (lhs.accountNote ?? "").localizedCaseInsensitiveCompare(rhs.accountNote ?? "") == .orderedAscending
        }
        cachedAvailableAppFilters = allAppFilters
        cachedConnectedAppFilterOptions = allAppFilters.filter(\.isConnectedApp)
        cachedOtherAppFilterOptions = allAppFilters.filter { !$0.isConnectedApp }
        cachedHasHistoricalHTTPMCPCalls = allAppFilters.contains(where: { $0.info.key == "http_mcp" && $0.count > 0 })

        if selectedAppFilterKey.isEmpty {
            cachedActiveAppFilterOption = nil
        } else {
            cachedActiveAppFilterOption = allAppFilters.first(where: { $0.id == selectedAppFilterKey })
                ?? allAppFilters.first(where: { $0.connectedAppID == selectedAppFilterKey })
                ?? allAppFilters.first(where: { $0.info.key == selectedAppFilterKey })
        }

        // 3. Precompute filteredSessions and filteredCallsCount in O(sessions + calls).
        let activeAppOpt = cachedActiveAppFilterOption
        let activeSibs: Set<String> = activeAppOpt.flatMap { siblingNotes[$0.info.key] } ?? []
        let hasHostFilter = !selectedHostFilter.isEmpty
        let hasAppFilter = !selectedAppFilterKey.isEmpty

        if !hasHostFilter && !hasAppFilter {
            cachedFilteredSessions = sessions
        } else {
            cachedFilteredSessions = sessions.filter { session in
                if hasHostFilter && !matchesActiveHostFilter(session.hostID) {
                    return false
                }
                if hasAppFilter && !matchesAppFilter(
                    callerClass: session.callerClass,
                    clientName: session.clientName,
                    principalID: session.principalID,
                    preResolvedInfo: session.callerDisplay,
                    option: activeAppOpt,
                    siblingNotes: activeSibs
                ) {
                    return false
                }
                return true
            }
        }

        if !hasAppFilter {
            cachedFilteredCallsCount = calls.count
        } else {
            var count = 0
            for call in calls {
                if matchesAppFilter(
                    callerClass: call.caller_class,
                    clientName: call.client_name,
                    principalID: call.principal_id,
                    preResolvedInfo: nil,
                    option: activeAppOpt,
                    siblingNotes: activeSibs
                ) {
                    count += 1
                }
            }
            cachedFilteredCallsCount = count
        }
    }

    func applyHostFilter(_ hostID: String) {
        let trimmed = hostID.trimmingCharacters(in: .whitespacesAndNewlines)
        dotViewModel.setPaneVisible(false)
        activeTab = .toolCalls
        selectedHostFilter = trimmed
        if !trimmed.isEmpty, case .session(let sid) = sidebarSelection {
            if let current = sessions.first(where: { $0.id == sid }),
               !matchesActiveHostFilter(current.hostID) {
                sidebarSelection = .allCalls
            }
        } else {
            sidebarSelection = .allCalls
        }
        refreshToolCalls(preserveSelection: false)
    }

    private static func isInternalProbeClientName(_ raw: String) -> Bool {
        let lower = raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return lower.hasPrefix("codebridged-probe") || lower.hasPrefix("codebridge-probe")
    }

    /// Extracts an optional account note appended with `" · "` (e.g. `"Gemini Web · Work 2.0"` -> `"Work"`).
    static func extractClientAccountNote(_ rawClientName: String?) -> String? {
        guard let raw = rawClientName?.trimmingCharacters(in: .whitespacesAndNewlines), !raw.isEmpty else {
            return nil
        }
        guard let range = raw.range(of: " · ") else { return nil }
        let suffix = String(raw[range.upperBound...]).trimmingCharacters(in: .whitespacesAndNewlines)
        guard !suffix.isEmpty else { return nil }
        let cleaned = shortClientBadgeName(suffix).trimmingCharacters(in: .whitespacesAndNewlines)
        return cleaned.isEmpty ? nil : cleaned
    }

    private func siblingNotesByFamily() -> [String: Set<String>] {
        var map: [String: Set<String>] = [:]
        for seed in connectedAppSeeds {
            if let note = seed.accountNote?.lowercased(), !note.isEmpty {
                map[seed.appearance.key, default: []].insert(note)
            }
        }
        return map
    }

    private static func clientMatchesOption(
        callerClass: String,
        clientName: String?,
        principalID: String?,
        option: AppFilterOption,
        siblingNotes: Set<String>
    ) -> Bool {
        let info = resolveCallerDisplay(
            callerClass: callerClass,
            clientName: clientName,
            principalID: principalID
        )
        let rawTrimmed = (clientName ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        return clientMatchesOptionResolved(
            info: info,
            rawTrimmed: rawTrimmed,
            option: option,
            siblingNotes: siblingNotes
        )
    }

    private static func clientMatchesOptionResolved(
        info: CallerDisplayInfo,
        rawTrimmed: String,
        option: AppFilterOption,
        siblingNotes: Set<String>
    ) -> Bool {
        guard info.key == option.info.key else { return false }
        guard option.isMultiAccountFamily else { return true }

        let rawLower = rawTrimmed.lowercased()
        let extracted = extractClientAccountNote(rawTrimmed)?.lowercased()

        if let targetNote = option.accountNote?.lowercased(), !targetNote.isEmpty {
            if extracted == targetNote { return true }
            if rawLower.contains("· \(targetNote)")
                || rawLower.contains("(\(targetNote))")
                || rawLower == "\(option.displayName.lowercased()) \(targetNote)" {
                return true
            }
            return false
        }

        // Unlabeled sibling account in a multi-account family matches calls that don't carry any sibling's note.
        if let extracted, siblingNotes.contains(extracted) {
            return false
        }
        for sib in siblingNotes {
            if rawLower.contains("· \(sib)") || rawLower.contains("(\(sib))") {
                return false
            }
        }
        return true
    }

    /// Distinct MCP apps & accounts observed across currently connected/paired apps,
    /// loaded calls, and server-wide `distinct_clients`.
    /// Cached in O(N) whenever inputs change so SwiftUI body evaluation stays O(1).
    var availableAppFilters: [AppFilterOption] {
        cachedAvailableAppFilters
    }

    var connectedAppFilterOptions: [AppFilterOption] {
        cachedConnectedAppFilterOptions
    }

    var otherAppFilterOptions: [AppFilterOption] {
        cachedOtherAppFilterOptions
    }

    var activeAppFilterOption: AppFilterOption? {
        cachedActiveAppFilterOption
    }

    var hasHistoricalHTTPMCPCalls: Bool {
        cachedHasHistoricalHTTPMCPCalls
    }

    var activeAppFilterInfo: CallerDisplayInfo? {
        cachedActiveAppFilterOption?.info
    }

    private func matchesAppFilter(
        callerClass: String,
        clientName: String?,
        principalID: String?,
        preResolvedInfo: CallerDisplayInfo?,
        option: AppFilterOption?,
        siblingNotes: Set<String>
    ) -> Bool {
        guard !selectedAppFilterKey.isEmpty else { return true }
        let info = preResolvedInfo ?? Self.resolveCallerDisplay(
            callerClass: callerClass,
            clientName: clientName,
            principalID: principalID
        )
        if let option {
            let rawTrimmed = (clientName ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            return Self.clientMatchesOptionResolved(
                info: info,
                rawTrimmed: rawTrimmed,
                option: option,
                siblingNotes: siblingNotes
            )
        }
        return info.key == selectedAppFilterKey
    }

    private func matchesActiveAppFilter(callerClass: String, clientName: String?, principalID: String?) -> Bool {
        guard !selectedAppFilterKey.isEmpty else { return true }
        let option = cachedActiveAppFilterOption
        let sibs = option.flatMap { cachedSiblingNotesMap[$0.info.key] } ?? []
        return matchesAppFilter(
            callerClass: callerClass,
            clientName: clientName,
            principalID: principalID,
            preResolvedInfo: nil,
            option: option,
            siblingNotes: sibs
        )
    }

    /// Sessions matching the active app/account and host filters (cached in O(1) on read).
    var filteredSessions: [AgentSessionGroup] {
        cachedFilteredSessions
    }

    /// Loaded calls matching the active app/account filter (cached in O(1) on read).
    var filteredCallsCount: Int {
        cachedFilteredCallsCount
    }

    func selectAppFilter(_ key: String) {
        let resolvedKey: String
        if key.isEmpty {
            resolvedKey = ""
        } else if let match = availableAppFilters.first(where: { $0.id == key || $0.connectedAppID == key || $0.info.key == key }) {
            resolvedKey = match.id
        } else {
            resolvedKey = key
        }
        let next = (!resolvedKey.isEmpty && resolvedKey == selectedAppFilterKey) ? "" : resolvedKey
        selectedAppFilterKey = next

        if !next.isEmpty, case .session(let sid) = sidebarSelection {
            if let current = sessions.first(where: { $0.id == sid }),
               !matchesActiveAppFilter(
                callerClass: current.callerClass,
                clientName: current.clientName,
                principalID: current.principalID
               ) {
                sidebarSelection = .allCalls
            }
        }

        if !next.isEmpty {
            let option = activeAppFilterOption
            if let option, option.count == 0, option.matchingRawClients.count == 1 {
                let rawClient = option.matchingRawClients[0]
                if selectedClientFilter != rawClient {
                    selectedClientFilter = rawClient
                    appFilterBackedByClientFilter = rawClient
                    refreshToolCalls(preserveSelection: false)
                }
                return
            }
        }

        if let prev = appFilterBackedByClientFilter {
            appFilterBackedByClientFilter = nil
            if selectedClientFilter == prev {
                selectedClientFilter = ""
                refreshToolCalls(preserveSelection: false)
            }
        }
    }

    /// Selects a specific connected app/account without toggling it off if already selected,
    /// switches back to the live activity stream, and clears any conflicting manual dropdown client filter.
    func applyConnectedAppFilter(_ key: String) {
        dotViewModel.setPaneVisible(false)
        sidebarSelection = .allCalls
        activeTab = .toolCalls
        if !selectedClientFilter.isEmpty && selectedClientFilter != appFilterBackedByClientFilter {
            selectedClientFilter = ""
        }
        let targetID = availableAppFilters.first(where: { $0.id == key || $0.connectedAppID == key || $0.info.key == key })?.id ?? key
        if selectedAppFilterKey != targetID {
            selectAppFilter(targetID)
        }
    }

    /// Switches the left sidebar back to the unfiltered All Activity stream across all connected apps.
    func selectSidebarAllApps() {
        dotViewModel.setPaneVisible(false)
        sidebarSelection = .allCalls
        activeTab = .toolCalls
        if !selectedAppFilterKey.isEmpty {
            selectAppFilter("")
        }
    }

    var currentFilter: RuntimeToolCallsFilter {
        let trimmed = searchQuery.trimmingCharacters(in: .whitespacesAndNewlines)
        return RuntimeToolCallsFilter(
            toolName: selectedToolFilter.isEmpty ? nil : selectedToolFilter,
            status: selectedStatusFilter.isEmpty ? nil : selectedStatusFilter,
            callerClass: selectedCallerFilter.isEmpty ? nil : selectedCallerFilter,
            principalID: selectedPrincipalFilter.isEmpty ? nil : selectedPrincipalFilter,
            hostID: selectedHostFilter.isEmpty ? nil : selectedHostFilter,
            clientName: selectedClientFilter.isEmpty ? nil : selectedClientFilter,
            query: trimmed.isEmpty ? nil : trimmed
        )
    }

    var activeSession: AgentSessionGroup? {
        guard case .session(let sid) = sidebarSelection else { return nil }
        return sessions.first(where: { $0.id == sid })
    }

    /// Calls visible in the active transcript pane (either all loaded calls or the selected session).
    var visibleTranscriptCalls: [RuntimeToolCallSummary] {
        cachedVisibleTranscriptCalls
    }

    /// Turn-grouped stream for the active transcript pane (precomputed off the hot render path).
    var visibleTurns: [AgentTurnGroup] {
        cachedVisibleTurns
    }

    private func recomputeVisibleTranscript() {
        let activeAppOpt = cachedActiveAppFilterOption
        let activeSibs: Set<String> = activeAppOpt.flatMap { cachedSiblingNotesMap[$0.info.key] } ?? []
        let hasHostFilter = !selectedHostFilter.isEmpty
        let hasAppFilter = !selectedAppFilterKey.isEmpty

        let base: [RuntimeToolCallSummary]
        if let session = activeSession,
           (!hasHostFilter || matchesActiveHostFilter(session.hostID)),
           (!hasAppFilter
            || matchesAppFilter(
                callerClass: session.callerClass,
                clientName: session.clientName,
                principalID: session.principalID,
                preResolvedInfo: session.callerDisplay,
                option: activeAppOpt,
                siblingNotes: activeSibs
            )) {
            base = session.calls
        } else {
            let matching: [RuntimeToolCallSummary]
            if !hasHostFilter && !hasAppFilter {
                matching = calls
            } else {
                matching = calls.filter { call in
                    if hasHostFilter && !matchesActiveHostFilter(call.host_id) {
                        return false
                    }
                    if hasAppFilter && !matchesAppFilter(
                        callerClass: call.caller_class,
                        clientName: call.client_name,
                        principalID: call.principal_id,
                        preResolvedInfo: nil,
                        option: activeAppOpt,
                        siblingNotes: activeSibs
                    ) {
                        return false
                    }
                    return true
                }
            }
            base = matching.sorted { lhs, rhs in
                if lhs.id != rhs.id { return lhs.id < rhs.id }
                return lhs.at < rhs.at
            }
        }
        let ordered = chronologicalOrder ? base : Array(base.reversed())
        let turns = Self.groupIntoTurns(ordered, chronological: chronologicalOrder)
        let total = ordered.count
        var okCount = 0
        var issueCount = 0
        var durationSum = 0
        var tokenSum = 0
        for call in ordered {
            if call.status == "ok" {
                okCount += 1
            } else {
                issueCount += 1
            }
            durationSum += call.duration_ms
            tokenSum += call.est_total_tokens
        }
        let nextStats = VisibleTranscriptStats(
            total: total,
            okCount: okCount,
            issueCount: issueCount,
            avgDurationMS: total > 0 ? durationSum / total : 0,
            totalTokens: tokenSum
        )
        cachedVisibleTranscriptCalls = ordered
        if cachedVisibleTurns != turns {
            cachedVisibleTurns = turns
        }
        if cachedVisibleStats != nextStats {
            cachedVisibleStats = nextStats
        }
    }

    func selectSidebar(_ selection: RecordsSidebarSelection) {
        sidebarSelection = selection
        switch selection {
        case .dotMessages:
            dotViewModel.setPaneVisible(true)
            dotViewModel.refresh()
        case .allCalls, .session:
            dotViewModel.setPaneVisible(false)
            activeTab = .toolCalls
        case .run(let runID):
            dotViewModel.setPaneVisible(false)
            activeTab = .runs
            selectRun(runID)
        }
    }

    func selectMessageChannel(_ channel: String) {
        let alreadyInMessages = sidebarSelection == .dotMessages
        dotViewModel.selectChannel(channel)
        if alreadyInMessages {
            dotViewModel.setPaneVisible(true)
        } else {
            selectSidebar(.dotMessages)
        }
    }

    @discardableResult
    func createMessageChannel(_ rawName: String) -> String? {
        guard let created = dotViewModel.createChannel(rawName) else { return nil }
        if sidebarSelection == .dotMessages {
            dotViewModel.setPaneVisible(true)
        } else {
            selectSidebar(.dotMessages)
        }
        return created
    }

    func setAutoRefresh(_ enabled: Bool) {
        autoRefreshEnabled = enabled
        autoRefreshTimer?.invalidate()
        autoRefreshTimer = nil
        guard enabled else { return }
        autoRefreshTimer = Timer.scheduledTimer(withTimeInterval: 2.5, repeats: true) { [weak self] _ in
            self?.performAutoRefreshTick()
        }
    }

    func performAutoRefreshTick() {
        // Never interrupt active IME marked-text composition in any text input.
        guard !isTextInputComposing() else { return }
        if sidebarSelection == .dotMessages {
            if !dotViewModel.loading && !dotViewModel.isRefreshInFlight {
                dotViewModel.refresh(silent: true)
            }
        } else if activeTab == .toolCalls {
            if !callsLoading && !callsRefreshInFlight {
                refreshToolCalls(preserveSelection: true, onlyIfChanged: true)
            }
        } else {
            if !runsLoading && !runsRefreshInFlight {
                refreshRuns(preserveSelection: true, silent: true)
            }
        }
    }

    func stopAutoRefresh() {
        autoRefreshTimer?.invalidate()
        autoRefreshTimer = nil
        autoRefreshEnabled = false
    }

    /// Releases excess scrollback pages and collapsed detail payloads when the
    /// user switches away from Session Logs so re-entering Logs stays instant
    /// and resident memory stays bounded.
    func trimMemoryForInactivePane(maxRetainedCalls: Int = 100) {
        let limit = max(1, maxRetainedCalls)
        if detailsByID.count > 12 {
            let keepIDs = expandedCallIDs.union(selectedCallID.map { [$0] } ?? [])
            for key in Array(detailsByID.keys) where !keepIDs.contains(key) {
                detailsByID.removeValue(forKey: key)
            }
            detailCacheOrder.removeAll { detailsByID[$0] == nil }
        }
        guard calls.count > limit else { return }
        isBatchUpdating = true
        calls = Array(calls.prefix(limit))
        callsHasMore = true
        callsNextCursor = calls.last?.id ?? 0
        sessions = Self.groupIntoSessions(calls)
        if case .session(let sid) = sidebarSelection,
           !sessions.contains(where: { $0.id == sid }) {
            sidebarSelection = .allCalls
        }
        let activeIDs = Set(calls.map(\.call_id))
        expandedCallIDs = expandedCallIDs.intersection(activeIDs)
        for key in Array(detailsByID.keys) where !activeIDs.contains(key) && key != selectedCallID {
            detailsByID.removeValue(forKey: key)
        }
        detailCacheOrder.removeAll { detailsByID[$0] == nil }
        isBatchUpdating = false
        recomputeFilterCaches()
        recomputeVisibleTranscript()
    }

    /// Releases expanded drawers, cached detail payloads, and deep pagination
    /// buffers when the main desktop window closes to the menu bar.
    func trimMemoryForClosedWindow(maxRetainedCalls: Int = 100) {
        expandedCallIDs.removeAll()
        detailsByID.removeAll()
        detailErrorsByID.removeAll()
        detailCacheOrder.removeAll()
        selectedCallDetail = nil
        trimMemoryForInactivePane(maxRetainedCalls: maxRetainedCalls)
    }

    func resetCallFilters() {
        searchQuery = ""
        selectedToolFilter = ""
        selectedStatusFilter = ""
        selectedCallerFilter = ""
        selectedPrincipalFilter = ""
        selectedHostFilter = ""
        selectedClientFilter = ""
        selectedAppFilterKey = ""
        appFilterBackedByClientFilter = nil
        refreshToolCalls(preserveSelection: true)
    }

    func deleteToolCall(_ callID: String) {
        let trimmed = callID.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, !deletingCalls else { return }
        performDeleteToolCalls(callIDs: [trimmed], deleteAll: false, deletedSessionID: nil)
    }

    func deleteSessionLogs(_ session: AgentSessionGroup) {
        guard !deletingCalls else { return }
        let ids = session.calls.map(\.call_id).filter { !$0.isEmpty }
        guard !ids.isEmpty else { return }
        performDeleteToolCalls(callIDs: ids, deleteAll: false, deletedSessionID: session.id)
    }

    func clearAllToolCalls() {
        guard !deletingCalls else { return }
        performDeleteToolCalls(callIDs: [], deleteAll: true, deletedSessionID: nil)
    }

    private func performDeleteToolCalls(callIDs: [String], deleteAll: Bool, deletedSessionID: String?) {
        deletingCalls = true
        callsError = nil
        let action = deleteToolCallsAction
        worker.async { [weak self] in
            let result = Result { () -> Int in
                if deleteAll {
                    let resp = try action([], true)
                    return resp.deleted_count
                }
                var totalDeleted = 0
                let chunkSize = 400
                var start = 0
                while start < callIDs.count {
                    let end = min(start + chunkSize, callIDs.count)
                    let chunk = Array(callIDs[start..<end])
                    let resp = try action(chunk, false)
                    totalDeleted += resp.deleted_count
                    start = end
                }
                return totalDeleted
            }
            DispatchQueue.main.async {
                guard let self else { return }
                self.deletingCalls = false
                switch result {
                case .success:
                    self.isBatchUpdating = true
                    if deleteAll {
                        self.calls = []
                        self.sessions = []
                        self.detailsByID.removeAll()
                        self.detailErrorsByID.removeAll()
                        self.detailCacheOrder.removeAll()
                        self.expandedCallIDs.removeAll()
                        self.selectedCallID = nil
                        self.selectedCallDetail = nil
                        self.stats = RuntimeToolCallStats()
                        self.callsHasMore = false
                        self.callsNextCursor = 0
                        if case .session = self.sidebarSelection {
                            self.sidebarSelection = .allCalls
                        }
                    } else {
                        let removed = Set(callIDs)
                        self.calls.removeAll { removed.contains($0.call_id) }
                        for id in removed {
                            self.detailsByID.removeValue(forKey: id)
                            self.detailErrorsByID.removeValue(forKey: id)
                            self.expandedCallIDs.remove(id)
                        }
                        self.detailCacheOrder.removeAll { removed.contains($0) }
                        if let sel = self.selectedCallID, removed.contains(sel) {
                            self.selectedCallID = self.calls.first?.call_id
                            self.selectedCallDetail = self.selectedCallID.flatMap { self.detailsByID[$0] }
                        }
                        self.sessions = Self.groupIntoSessions(self.calls)
                        if let deletedSessionID,
                           self.sidebarSelection == .session(deletedSessionID)
                           || !self.sessions.contains(where: { .session($0.id) == self.sidebarSelection }) {
                            if case .session = self.sidebarSelection {
                                self.sidebarSelection = .allCalls
                            }
                        }
                    }
                    self.lastObservedLatestID = 0
                    self.isBatchUpdating = false
                    self.recomputeFilterCaches()
                    self.recomputeVisibleTranscript()
                    self.refreshToolCalls(preserveSelection: true, onlyIfChanged: false)
                case .failure(let error):
                    self.callsError = String(describing: error)
                }
            }
        }
    }

    static func principalLabel(_ principalID: String) -> String {
        if principalID.hasPrefix("hub:embedded:") {
            return "Embedded Hub (\(principalID.dropFirst("hub:embedded:".count)))"
        }
        if principalID.hasPrefix("hub:") {
            return "MCP Hub (\(principalID.dropFirst("hub:".count)))"
        }
        if principalID.hasPrefix("tunnel:") {
            return "Tunnel (\(principalID.dropFirst("tunnel:".count)))"
        }
        if principalID.hasSuffix(":local_mcp") {
            return L10n.text("records.caller.local", fallback: "Local MCP")
        }
        return principalID
    }

    func refreshActiveTab(onlyIfChanged: Bool = false) {
        if sidebarSelection == .dotMessages {
            dotViewModel.refresh(silent: onlyIfChanged && !dotViewModel.messages.isEmpty)
            if calls.isEmpty && !callsLoading {
                refreshToolCalls(preserveSelection: true)
            }
            return
        }
        refreshToolCalls(preserveSelection: true, onlyIfChanged: onlyIfChanged)
        if dotViewModel.messages.isEmpty && dotViewModel.subscriptions.isEmpty && !dotViewModel.loading {
            dotViewModel.refresh(silent: true)
        }
        if runs.isEmpty && !runsLoading {
            refreshRuns(preserveSelection: true)
        } else if activeTab == .runs {
            refreshRuns(preserveSelection: true)
        }
    }

    func refreshToolCalls(preserveSelection: Bool = true, onlyIfChanged: Bool = false) {
        loadToolCalls(append: false, preserveSelection: preserveSelection, onlyIfChanged: onlyIfChanged)
    }

    func loadMoreToolCalls() {
        guard callsHasMore, callsNextCursor > 0, !callsLoading else { return }
        loadToolCalls(append: true, preserveSelection: true, onlyIfChanged: false)
    }

    private func touchDetailCache(_ callID: String) {
        if let idx = detailCacheOrder.firstIndex(of: callID) {
            detailCacheOrder.remove(at: idx)
        }
        detailCacheOrder.append(callID)
    }

    private func storeDetailInCache(_ detail: RuntimeToolCallDetail) {
        let id = detail.call_id
        detailsByID[id] = detail
        detailErrorsByID[id] = nil
        touchDetailCache(id)
        guard detailsByID.count > maxCachedDetails else { return }
        var idx = 0
        while detailsByID.count > maxCachedDetails && idx < detailCacheOrder.count {
            let candidate = detailCacheOrder[idx]
            if candidate == selectedCallID || expandedCallIDs.contains(candidate) {
                idx += 1
                continue
            }
            detailCacheOrder.remove(at: idx)
            detailsByID.removeValue(forKey: candidate)
        }
    }

    private func storeDetailError(_ callID: String, message: String) {
        detailErrorsByID[callID] = message
        if detailErrorsByID.count > maxCachedDetails {
            let active = Set(calls.map(\.call_id))
            for key in Array(detailErrorsByID.keys) where key != callID && !active.contains(key) {
                detailErrorsByID.removeValue(forKey: key)
                if detailErrorsByID.count <= maxCachedDetails { break }
            }
        }
    }

    func toggleCallExpanded(_ callID: String) {
        if expandedCallIDs.contains(callID) {
            expandedCallIDs.remove(callID)
        } else {
            expandedCallIDs.insert(callID)
            selectedCallID = callID
            ensureDetailLoaded(callID)
        }
    }

    func ensureDetailLoaded(_ callID: String, force: Bool = false) {
        guard !callID.isEmpty else { return }
        if !force, let cached = detailsByID[callID] {
            touchDetailCache(callID)
            if selectedCallID == callID {
                selectedCallDetail = cached
                callDetailError = nil
                callDetailLoading = false
            }
            return
        }
        if loadingDetailIDs.contains(callID) { return }
        loadingDetailIDs.insert(callID)
        detailErrorsByID[callID] = nil
        if selectedCallID == callID {
            callDetailLoading = true
            callDetailError = nil
        }

        let reader = fetchToolCallDetail
        worker.async { [weak self] in
            let result = Result { try reader(callID) }
            DispatchQueue.main.async {
                guard let self else { return }
                self.loadingDetailIDs.remove(callID)
                switch result {
                case .success(let response):
                    self.storeDetailInCache(response.call)
                    if self.selectedCallID == callID {
                        self.selectedCallDetail = response.call
                        self.callDetailError = nil
                        self.callDetailLoading = false
                    }
                case .failure(let error):
                    let message = String(describing: error)
                    self.storeDetailError(callID, message: message)
                    if self.selectedCallID == callID {
                        self.selectedCallDetail = nil
                        self.callDetailError = message
                        self.callDetailLoading = false
                    }
                }
            }
        }
    }

    func expandAllVisible() {
        let targets = Array(visibleTranscriptCalls.prefix(25))
        for item in targets {
            expandedCallIDs.insert(item.call_id)
            ensureDetailLoaded(item.call_id)
        }
    }

    func collapseAll() {
        expandedCallIDs.removeAll()
    }

    private func loadToolCalls(append: Bool, preserveSelection: Bool, onlyIfChanged: Bool = false) {
        let generation = UUID()
        callsGeneration = generation
        let silent = onlyIfChanged && !append && !calls.isEmpty
        callsRefreshInFlight = true
        if !silent {
            if !callsLoading {
                callsLoading = true
            }
            if !append && callsError != nil {
                callsError = nil
            }
        }
        let baseFilter = currentFilter
        var requestFilter = baseFilter
        if append {
            requestFilter.skipStats = true
        } else if onlyIfChanged,
                  lastObservedLatestID > 0,
                  lastLoadedFilter == baseFilter,
                  !calls.isEmpty {
            requestFilter.ifChangedAfterID = lastObservedLatestID
        }
        let cursor: Int? = append ? callsNextCursor : nil
        let reader = fetchToolCalls

        worker.async { [weak self] in
            let result = Result { try reader(requestFilter, cursor) }
            DispatchQueue.main.async {
                guard let self, self.callsGeneration == generation else { return }
                self.callsRefreshInFlight = false
                if self.callsLoading {
                    self.callsLoading = false
                }
                switch result {
                case .success(let page):
                    if page.unchanged {
                        if !self.isTextInputComposing() {
                            if self.callsServerTime != page.server_time {
                                self.callsServerTime = page.server_time
                            }
                            if self.callsError != nil {
                                self.callsError = nil
                            }
                        }
                        if page.latest_id > 0 {
                            self.lastObservedLatestID = page.latest_id
                        }
                        return
                    }
                    if !append,
                       self.calls == page.calls,
                       self.stats == page.stats,
                       self.callsHasMore == page.has_more,
                       self.callsNextCursor == page.next_cursor,
                       self.callsError == nil {
                        self.lastLoadedFilter = baseFilter
                        self.lastObservedLatestID = max(page.latest_id, page.calls.first?.id ?? 0)
                        if !self.isTextInputComposing(), self.callsServerTime != page.server_time {
                            self.callsServerTime = page.server_time
                        }
                        return
                    }
                    self.isBatchUpdating = true
                    if !append {
                        if self.stats != page.stats {
                            self.stats = page.stats
                        }
                        self.lastLoadedFilter = baseFilter
                        self.lastObservedLatestID = max(page.latest_id, page.calls.first?.id ?? 0)
                    } else {
                        if page.stats.total_count > 0, self.stats != page.stats {
                            self.stats = page.stats
                        }
                        if page.latest_id > self.lastObservedLatestID {
                            self.lastObservedLatestID = page.latest_id
                        }
                    }
                    self.callsServerTime = page.server_time
                    self.callsHasMore = page.has_more
                    self.callsNextCursor = page.next_cursor
                    if self.callsError != nil {
                        self.callsError = nil
                    }
                    if append {
                        var seen = Set(self.calls.map(\.call_id))
                        let extra = page.calls.filter { seen.insert($0.call_id).inserted }
                        self.calls.append(contentsOf: extra)
                    } else {
                        self.calls = page.calls
                    }
                    self.sessions = Self.groupIntoSessions(self.calls)

                    // If currently selected session disappeared after filtering, return to allCalls.
                    if case .session(let sid) = self.sidebarSelection,
                       !self.sessions.contains(where: { $0.id == sid }) {
                        self.sidebarSelection = .allCalls
                    }
                    self.isBatchUpdating = false
                    self.recomputeFilterCaches()
                    self.recomputeVisibleTranscript()

                    // Keep single-selection compatibility and auto-expand the first error or latest step on fresh load.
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
        if let cached = detailsByID[callID] {
            touchDetailCache(callID)
            selectedCallDetail = cached
            callDetailLoading = false
            return
        }
        let generation = UUID()
        callDetailGeneration = generation
        callDetailLoading = true
        loadingDetailIDs.insert(callID)
        let reader = fetchToolCallDetail

        worker.async { [weak self] in
            let result = Result { try reader(callID) }
            DispatchQueue.main.async {
                guard let self else { return }
                self.loadingDetailIDs.remove(callID)
                if case .success(let response) = result {
                    self.storeDetailInCache(response.call)
                }
                guard self.callDetailGeneration == generation, self.selectedCallID == callID else { return }
                self.callDetailLoading = false
                switch result {
                case .success(let response):
                    self.selectedCallDetail = response.call
                    self.callDetailError = nil
                case .failure(let error):
                    let message = String(describing: error)
                    self.storeDetailError(callID, message: message)
                    self.selectedCallDetail = nil
                    self.callDetailError = message
                }
            }
        }
    }

    // MARK: - Runs Loading

    func refreshRuns(preserveSelection: Bool = true, silent: Bool = false) {
        loadRuns(append: false, preserveSelection: preserveSelection, silent: silent)
    }

    func loadMoreRuns() {
        guard runsHasMore, let cursor = runsNextCursor, !cursor.isEmpty, !runsLoading else { return }
        loadRuns(append: true, preserveSelection: true, silent: false)
    }

    private func loadRuns(append: Bool, preserveSelection: Bool, silent: Bool = false) {
        let generation = UUID()
        runsGeneration = generation
        let isSilent = silent && !append && !runs.isEmpty
        runsRefreshInFlight = true
        if !isSilent {
            if !runsLoading {
                runsLoading = true
            }
            if !append && runsError != nil {
                runsError = nil
            }
        }
        let trimmed = runSessionFilter.trimmingCharacters(in: .whitespacesAndNewlines)
        let sessionFilter: String? = trimmed.isEmpty ? nil : trimmed
        let cursor: String? = append ? runsNextCursor : nil
        let reader = fetchRuns

        worker.async { [weak self] in
            let result = Result { try reader(sessionFilter, cursor) }
            DispatchQueue.main.async {
                guard let self, self.runsGeneration == generation else { return }
                self.runsRefreshInFlight = false
                if self.runsLoading {
                    self.runsLoading = false
                }
                switch result {
                case .success(let page):
                    let nextCursor = page.has_more ? page.next_cursor : nil
                    if isSilent,
                       self.runs == page.runs,
                       self.runsHasMore == page.has_more,
                       self.runsNextCursor == nextCursor,
                       self.runsError == nil {
                        if !self.isTextInputComposing(), self.runsServerTime != page.server_time {
                            self.runsServerTime = page.server_time
                        }
                        return
                    }
                    self.runsServerTime = page.server_time
                    self.runsHasMore = page.has_more
                    self.runsNextCursor = nextCursor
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

    static func isRunActive(_ status: String) -> Bool {
        let lower = status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return lower == "queued" || lower == "running"
    }

    var deletableRunsCount: Int {
        runs.filter { !Self.isRunActive($0.status) }.count
    }

    func deleteRun(_ runID: String) {
        let trimmed = runID.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, !deletingRuns else { return }
        if let run = runs.first(where: { $0.run_id == trimmed }), Self.isRunActive(run.status) {
            runsError = L10n.text("records.runs.delete_active_blocked", fallback: "Active runs cannot be deleted while queued or running.")
            return
        }
        performDeleteRuns(runIDs: [trimmed], deleteAll: false)
    }

    func clearAllRuns() {
        guard !deletingRuns, deletableRunsCount > 0 else { return }
        performDeleteRuns(runIDs: [], deleteAll: true)
    }

    private func performDeleteRuns(runIDs: [String], deleteAll: Bool) {
        deletingRuns = true
        runsError = nil
        let action = deleteRunsAction
        worker.async { [weak self] in
            let result = Result { try action(runIDs, deleteAll) }
            DispatchQueue.main.async {
                guard let self else { return }
                self.deletingRuns = false
                switch result {
                case .success:
                    if deleteAll {
                        self.runs.removeAll { !Self.isRunActive($0.status) }
                    } else {
                        let removed = Set(runIDs)
                        self.runs.removeAll { removed.contains($0.run_id) }
                    }
                    if let current = self.selectedRunID,
                       !self.runs.contains(where: { $0.run_id == current }) {
                        if let next = self.runs.first {
                            if case .run = self.sidebarSelection {
                                self.selectSidebar(.run(next.run_id))
                            } else {
                                self.selectRun(next.run_id)
                            }
                        } else {
                            self.selectedRunID = nil
                            self.selectedRunDetail = nil
                            self.runDetailError = nil
                            if case .run = self.sidebarSelection {
                                self.sidebarSelection = .allCalls
                                self.activeTab = .toolCalls
                            }
                        }
                    }
                    self.refreshRuns(preserveSelection: true, silent: true)
                case .failure(let error):
                    self.runsError = String(describing: error)
                }
            }
        }
    }

    // MARK: - Session & Turn Grouping

    static func groupIntoSessions(_ calls: [RuntimeToolCallSummary], sessionGapSeconds: TimeInterval = 600) -> [AgentSessionGroup] {
        guard !calls.isEmpty else { return [] }
        let ordered = calls.sorted { lhs, rhs in
            if lhs.id != rhs.id { return lhs.id < rhs.id }
            return lhs.at < rhs.at
        }

        var buckets: [[RuntimeToolCallSummary]] = []
        var current: [RuntimeToolCallSummary] = []
        var currentDate: Date?
        var currentWorkspace: String?
        var prevCallerClass = ""
        var prevCallerKey = ""
        var prevNote = ""
        var prevHost = ""

        for call in ordered {
            let callDate = ApprovalDisplay.date(call.at)
            let callWorkspace = inferWorkspaceName(from: call)
            let nextCallerKey = resolveCallerDisplay(
                callerClass: call.caller_class,
                clientName: call.client_name,
                principalID: call.principal_id
            ).key
            let nextNote = extractClientAccountNote(call.client_name)?.lowercased() ?? ""
            let nextHost = (call.host_id ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()

            var startNew = false
            if !current.isEmpty {
                if prevCallerClass != call.caller_class || prevCallerKey != nextCallerKey || prevNote != nextNote || prevHost != nextHost {
                    startNew = true
                } else if let prevDate = currentDate, let nowDate = callDate {
                    let gap = nowDate.timeIntervalSince(prevDate)
                    if gap > sessionGapSeconds {
                        startNew = true
                    } else if gap > 120,
                              let prevWS = currentWorkspace,
                              let nextWS = callWorkspace,
                              prevWS != nextWS {
                        startNew = true
                    }
                }
            }
            if startNew && !current.isEmpty {
                buckets.append(current)
                current = []
                currentWorkspace = nil
            }
            current.append(call)
            currentDate = callDate ?? currentDate
            if let ws = callWorkspace {
                currentWorkspace = ws
            }
            prevCallerClass = call.caller_class
            prevCallerKey = nextCallerKey
            prevNote = nextNote
            prevHost = nextHost
        }
        if !current.isEmpty {
            buckets.append(current)
        }

        // Convert to groups, newest session first for sidebar display.
        return buckets.reversed().compactMap { groupCalls in
            guard let first = groupCalls.first, let last = groupCalls.last else { return nil }
            let ws = mostFrequentWorkspace(in: groupCalls)
            let client = groupCalls.compactMap(\.client_name).first(where: { !$0.isEmpty })
            let principal = groupCalls.compactMap(\.principal_id).first(where: { !$0.isEmpty })
            let callerDisplay = resolveCallerDisplay(
                callerClass: first.caller_class,
                clientName: client,
                principalID: principal
            )
            let errors = groupCalls.filter { $0.status != "ok" }.count
            let totalMS = groupCalls.reduce(0) { $0 + $1.duration_ms }
            let argsTok = groupCalls.reduce(0) { $0 + $1.est_args_tokens }
            let resultTok = groupCalls.reduce(0) { $0 + $1.est_result_tokens }
            let title: String
            if let ws, !ws.isEmpty {
                title = ws
            } else {
                title = callerDisplay.label
            }
            return AgentSessionGroup(
                id: "sess-\(first.id)-\(first.call_id)",
                title: title,
                workspace: ws,
                callerClass: first.caller_class,
                principalID: principal,
                hostID: groupCalls.compactMap(\.host_id).first(where: { !$0.isEmpty }),
                clientName: client,
                startedAt: first.at,
                endedAt: last.at,
                calls: groupCalls,
                errorCount: errors,
                totalDurationMS: totalMS,
                totalArgsTokens: argsTok,
                totalResultTokens: resultTok,
                callerDisplay: callerDisplay
            )
        }
    }

    static func groupIntoTurns(
        _ calls: [RuntimeToolCallSummary],
        chronological: Bool,
        turnGapSeconds: TimeInterval = 45
    ) -> [AgentTurnGroup] {
        guard !calls.isEmpty else { return [] }
        let asc = calls.sorted { lhs, rhs in
            if lhs.id != rhs.id { return lhs.id < rhs.id }
            return lhs.at < rhs.at
        }

        var buckets: [[RuntimeToolCallSummary]] = []
        var current: [RuntimeToolCallSummary] = []
        var lastDate: Date?
        var prevCallerClass = ""
        var prevCallerKey = ""
        var prevHost = ""

        for call in asc {
            let date = ApprovalDisplay.date(call.at)
            let nextCallerKey = resolveCallerDisplay(
                callerClass: call.caller_class,
                clientName: call.client_name,
                principalID: call.principal_id
            ).key
            let nextHost = (call.host_id ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()

            var startNew = false
            if !current.isEmpty {
                if prevCallerClass != call.caller_class || prevCallerKey != nextCallerKey || prevHost != nextHost {
                    startNew = true
                } else if let prevDate = lastDate, let curDate = date, curDate.timeIntervalSince(prevDate) > turnGapSeconds {
                    startNew = true
                }
            }
            if startNew && !current.isEmpty {
                buckets.append(current)
                current = []
            }
            current.append(call)
            lastDate = date ?? lastDate
            prevCallerClass = call.caller_class
            prevCallerKey = nextCallerKey
            prevHost = nextHost
        }
        if !current.isEmpty {
            buckets.append(current)
        }

        let orderedBuckets = chronological ? buckets : Array(buckets.reversed())
        return orderedBuckets.compactMap { bucket in
            guard let first = bucket.first, let last = bucket.last else { return nil }
            let orderedCalls = chronological ? bucket : Array(bucket.reversed())
            let client = bucket.compactMap(\.client_name).first(where: { !$0.isEmpty })
            let principal = bucket.compactMap(\.principal_id).first(where: { !$0.isEmpty })
            let callerDisplay = resolveCallerDisplay(
                callerClass: first.caller_class,
                clientName: client,
                principalID: principal
            )
            return AgentTurnGroup(
                id: "turn-\(first.id)",
                startedAt: first.at,
                endedAt: last.at,
                callerClass: first.caller_class,
                principalID: principal,
                hostID: bucket.compactMap(\.host_id).first(where: { !$0.isEmpty }),
                clientName: client,
                workspace: mostFrequentWorkspace(in: bucket),
                calls: orderedCalls,
                totalDurationMS: bucket.reduce(0) { $0 + $1.duration_ms },
                errorCount: bucket.filter { $0.status != "ok" }.count,
                totalArgsTokens: bucket.reduce(0) { $0 + $1.est_args_tokens },
                totalResultTokens: bucket.reduce(0) { $0 + $1.est_result_tokens },
                callerDisplay: callerDisplay
            )
        }
    }

    static func inferWorkspaceName(from call: RuntimeToolCallSummary) -> String? {
        if let args = call.args_preview, let ws = extractProjectFolder(from: args) {
            return ws
        }
        if let target = call.target_summary, let ws = extractProjectFolder(from: target) {
            return ws
        }
        return nil
    }

    private static func mostFrequentWorkspace(in calls: [RuntimeToolCallSummary]) -> String? {
        var counts: [String: Int] = [:]
        for c in calls {
            if let ws = inferWorkspaceName(from: c) {
                counts[ws, default: 0] += 1
            }
        }
        return counts.max(by: { $0.value < $1.value })?.key
    }

    /// Extracts a clean repository/workspace name from an absolute path like
    /// `/Users/alice/IdeaProjects/me/LumenCortex/LumenCortex-Core/go.mod`.
    static func extractProjectFolder(from text: String) -> String? {
        guard let slashRange = text.range(of: "/Users/")
            ?? text.range(of: "/Volumes/")
            ?? text.range(of: "/workspace/")
            ?? text.range(of: "/data/")
            ?? text.range(of: "/home/") else {
            return nil
        }
        let tail = text[slashRange.lowerBound...]
        var pathChars: [Character] = []
        for ch in tail {
            if ch == "\"" || ch == "'" || ch == "\n" || ch == "\r" || ch == "," || ch == "}" || ch == "]" || ch == " " {
                break
            }
            pathChars.append(ch)
        }
        let rawPath = String(pathChars)
        let comps = rawPath.split(separator: "/").map(String.init)
        guard comps.count >= 3 else { return nil }

        // Prefer directory immediately after common workspace roots (IdeaProjects/me, Projects, repos, src, code).
        let containerNames: Set<String> = ["IdeaProjects", "Projects", "projects", "repos", "Repositories", "Developer", "workspace", "code", "Code", "work", "src"]
        for i in 0..<(comps.count - 1) {
            if containerNames.contains(comps[i]) {
                // Skip single-owner namespace like `me` or `github` if followed by a deeper project dir.
                var candidateIdx = i + 1
                if candidateIdx + 1 < comps.count,
                   ["me", "work", "personal", "org", "github"].contains(comps[candidateIdx].lowercased()) {
                    candidateIdx += 1
                }
                // If there is a monorepo parent + subrepo (e.g. LumenCortex/LumenCortex-Core/go.mod),
                // prefer the last non-file directory component up to 2 levels deep.
                if candidateIdx + 1 < comps.count {
                    let nextComp = comps[candidateIdx + 1]
                    if !nextComp.contains(".") && !["cmd", "internal", "pkg", "src", "app", "lib", "test", "tests", "docs", "desktop", "deploy", "schema", "tools", "runtime"].contains(nextComp.lowercased()) {
                        return nextComp
                    }
                }
                let candidate = comps[candidateIdx]
                if !candidate.contains(".") {
                    return candidate
                }
            }
        }
        // Fallback: last directory segment (skip filename with extension).
        if let last = comps.last, last.contains("."), comps.count >= 2 {
            return comps[comps.count - 2]
        }
        return comps.last
    }

    static func extractPrimaryCommand(from argsJSON: String) -> (command: String?, cwd: String?) {
        guard let data = argsJSON.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            return (nil, nil)
        }
        let cwd = (obj["cwd"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines)
        if let cmd = (obj["command"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines), !cmd.isEmpty {
            return (cmd, cwd)
        }
        if let cmds = obj["commands"] as? [[String: Any]], !cmds.isEmpty {
            let joined = cmds.compactMap { entry -> String? in
                let name = (entry["name"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines)
                let cmd = (entry["command"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines)
                if let name, !name.isEmpty, let cmd, !cmd.isEmpty {
                    return "[\(name)] \(cmd)"
                }
                return cmd ?? name
            }.joined(separator: "\n")
            if !joined.isEmpty { return (joined, cwd) }
        }
        if let verify = (obj["verify"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines), !verify.isEmpty {
            return ("verify: \(verify)", cwd)
        }
        return (nil, cwd)
    }

    // MARK: - Formatting Helpers

    private static let timeFormatterLock = NSLock()
    private static let hmsFormatter: DateFormatter = {
        let f = DateFormatter()
        f.timeZone = .autoupdatingCurrent
        f.dateFormat = "HH:mm:ss"
        return f
    }()
    private static let mdhmFormatter: DateFormatter = {
        let f = DateFormatter()
        f.timeZone = .autoupdatingCurrent
        f.dateFormat = "MM-dd HH:mm"
        return f
    }()
    private static let hmFormatter: DateFormatter = {
        let f = DateFormatter()
        f.timeZone = .autoupdatingCurrent
        f.dateFormat = "HH:mm"
        return f
    }()

    static func shortTime(_ raw: String) -> String {
        guard let date = ApprovalDisplay.date(raw) else { return "" }
        timeFormatterLock.lock()
        defer { timeFormatterLock.unlock() }
        return hmsFormatter.string(from: date)
    }

    static func compactDateTime(_ raw: String) -> String {
        guard let date = ApprovalDisplay.date(raw) else { return L10n.date(raw) }
        timeFormatterLock.lock()
        defer { timeFormatterLock.unlock() }
        return mdhmFormatter.string(from: date)
    }

    static func shortTimeRange(start: String, end: String) -> String {
        guard let d1 = ApprovalDisplay.date(start) else { return L10n.date(start) }
        timeFormatterLock.lock()
        let s1 = hmFormatter.string(from: d1)
        let s2 = ApprovalDisplay.date(end).map { hmFormatter.string(from: $0) }
        timeFormatterLock.unlock()
        if let s2, s1 != s2 {
            return "\(s1) – \(s2)"
        }
        return s1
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
            return CBColor.positive
        case "error", "failed":
            return CBColor.danger
        case "denied", "cancelled":
            return CBColor.warning
        case "approval_required":
            return CBColor.amber
        case "running", "queued":
            return CBColor.info
        default:
            return .secondary
        }
    }

    static func callerLabel(_ callerClass: String) -> String {
        switch callerClass {
        case "remote_ai":
            return L10n.text("records.caller.remote", fallback: "Remote MCP")
        case "local_mcp":
            return L10n.text("records.caller.local", fallback: "Local MCP")
        default:
            return callerClass
        }
    }

    /// Resolves the actual MCP calling application (Muse, Gemini, ChatGPT, Codex,
    /// Claude, Cursor, Antigravity, HTTP MCP, Local MCP, etc.) from persisted
    /// `client_name`, `principal_id`, and `caller_class` so remote HTTP MCP calls
    /// are never mislabeled as ChatGPT.
    static func resolveCallerDisplay(
        callerClass: String,
        clientName: String?,
        principalID: String?
    ) -> CallerDisplayInfo {
        let raw = (clientName ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let lower = raw.lowercased()
        let pid = (principalID ?? "").trimmingCharacters(in: .whitespacesAndNewlines)

        if lower.contains("muse")
            || lower.contains("meta-ai")
            || lower.contains("meta ai")
            || lower.contains("meta.ai")
            || hasWordToken(lower, token: "hatch") {
            return CallerDisplayInfo(
                key: "muse",
                label: "Muse",
                symbolName: "wand.and.stars",
                tintColor: CBColor.purple
            )
        }
        if lower.contains("gemini") {
            let key: String
            let label: String
            if hasWordToken(lower, token: "web") || lower.contains("geminiweb") {
                key = "gemini_web"
                label = "Gemini Web"
            } else if hasWordToken(lower, token: "cli") || lower.contains("geminicli") {
                key = "gemini_cli"
                label = "Gemini CLI"
            } else {
                key = "gemini"
                label = "Gemini"
            }
            return CallerDisplayInfo(
                key: key,
                label: label,
                symbolName: "sparkle",
                tintColor: CBColor.info
            )
        }
        if lower.contains("codex") {
            return CallerDisplayInfo(
                key: "codex",
                label: "Codex",
                symbolName: "chevron.left.forwardslash.chevron.right",
                tintColor: CBColor.teal
            )
        }
        if lower.contains("openai-mcp") || lower.contains("chatgpt") {
            return CallerDisplayInfo(
                key: "chatgpt",
                label: "ChatGPT",
                symbolName: "bubble.left.and.text.bubble.right.fill",
                tintColor: CBColor.positive
            )
        }
        if lower.contains("claude") {
            return CallerDisplayInfo(
                key: "claude",
                label: "Claude",
                symbolName: "sparkles",
                tintColor: CBColor.warning
            )
        }
        if lower.contains("cursor") {
            return CallerDisplayInfo(
                key: "cursor",
                label: "Cursor",
                symbolName: "cursorarrow.rays",
                tintColor: CBColor.indigo
            )
        }
        if lower.contains("antigravity") {
            return CallerDisplayInfo(
                key: "antigravity",
                label: "Antigravity",
                symbolName: "atom",
                tintColor: CBColor.indigo
            )
        }

        let isLegacyProxy = raw.isEmpty
            || lower.hasPrefix("codebridge-embedded-hub")
            || lower.hasPrefix("codebridged-hub-link")
            || lower == "mcp client"

        if isLegacyProxy {
            if pid.hasPrefix("tunnel:") {
                return CallerDisplayInfo(
                    key: "chatgpt",
                    label: "ChatGPT",
                    symbolName: "bubble.left.and.text.bubble.right.fill",
                    tintColor: CBColor.positive
                )
            }
            if pid.hasPrefix("hub:embedded:") {
                return CallerDisplayInfo(
                    key: "http_mcp",
                    label: L10n.text("records.caller.http_mcp", fallback: "HTTP MCP"),
                    symbolName: "server.rack",
                    tintColor: CBColor.info
                )
            }
            if pid.hasPrefix("hub:") {
                return CallerDisplayInfo(
                    key: "remote_hub",
                    label: L10n.text("records.caller.remote_hub", fallback: "Remote Hub"),
                    symbolName: "point.3.connected.trianglepath.dotted",
                    tintColor: CBColor.purple
                )
            }
            if callerClass == "local_mcp" {
                return CallerDisplayInfo(
                    key: "local_mcp",
                    label: L10n.text("records.caller.local", fallback: "Local MCP"),
                    symbolName: "terminal",
                    tintColor: Color.secondary
                )
            }
            return CallerDisplayInfo(
                key: "remote_ai",
                label: callerLabel(callerClass),
                symbolName: "network",
                tintColor: Color.accentColor
            )
        }

        // Non-empty explicit custom client name: strip trailing version token for badge compactness.
        let cleanLabel = shortClientBadgeName(raw)
        return CallerDisplayInfo(
            key: "client:\(cleanLabel.lowercased())",
            label: cleanLabel,
            symbolName: callerClass == "local_mcp" ? "terminal" : "app.connected.to.app.below.fill",
            tintColor: callerClass == "local_mcp" ? Color.secondary : CBColor.info
        )
    }

    private static func hasWordToken(_ lower: String, token: String) -> Bool {
        guard !token.isEmpty else { return false }
        let scalars = lower.unicodeScalars
        var i = scalars.startIndex
        let end = scalars.endIndex
        while i < end {
            while i < end && !isWordScalar(scalars[i]) {
                i = scalars.index(after: i)
            }
            let start = i
            while i < end && isWordScalar(scalars[i]) {
                i = scalars.index(after: i)
            }
            if start < i && String(scalars[start..<i]) == token {
                return true
            }
        }
        return false
    }

    private static func isWordScalar(_ s: UnicodeScalar) -> Bool {
        let v = s.value
        if v < 128 {
            return (v >= 48 && v <= 57) || (v >= 65 && v <= 90) || (v >= 97 && v <= 122)
        }
        return s.properties.isAlphabetic || s.properties.numericType != nil
    }

    static func shortClientBadgeName(_ raw: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return "" }
        let parts = trimmed.split(separator: " ")
        if parts.count >= 2,
           let last = parts.last,
           last.first?.isNumber == true {
            return parts.dropLast().joined(separator: " ")
        }
        return trimmed
    }

    static func clientFilterLabel(_ rawClientName: String) -> String {
        let info = resolveCallerDisplay(callerClass: "remote_ai", clientName: rawClientName, principalID: nil)
        let trimmed = rawClientName.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.lowercased() == info.label.lowercased() || trimmed.isEmpty {
            return info.label
        }
        return "\(info.label) (\(trimmed))"
    }

    static func latencyColor(_ ms: Int) -> Color {
        if ms < 250 { return Color.secondary }
        if ms < 2000 { return CBColor.warning }
        return CBColor.danger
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
