import Foundation

public enum RuntimeReadError: Error, CustomStringConvertible {
    case incompatible(String)
    case failed(String)
    public var description: String {
        switch self {
        case .incompatible(let message): return "Incompatible Runtime inspector response: \(message)"
        case .failed(let message): return message
        }
    }
}

public struct RuntimeRun: Codable, Equatable, Sendable {
    public var run_id: String
    public var session_id: String
    public var project_id: String
    public var provider: String
    public var model: String
    public var autonomy: String
    public var status: String
    public var created_at: String
    public var last_seq: Int
    public var task: String?
    public var output: String?
    public var output_bytes: Int?
    public var output_truncated: Bool?
    public var task_truncated: Bool?
    public var error_category: String?
    public var provider_session_id: String?
    public var started_at: String?
    public var finished_at: String?
    public var deadline: String?
    public var thinking: String?
    public var role: String?
}

public struct RuntimeEvent: Codable, Equatable, Sendable {
    public var seq: Int
    public var kind: String
    public var at: String
    public var channel: String
    public var payload: String
    public var payload_truncated: Bool?
}

public struct RuntimeRawRecord: Codable, Equatable, Sendable {
    public var seq: Int
    public var available: Bool
    public var text: String
    public var truncated: Bool
}

public struct RuntimeArtifact: Codable, Equatable, Sendable {
    public var artifact_id: String
    public var kind: String
    public var mime_type: String
    public var size_bytes: Int
    public var digest: String
}

public struct RuntimeComputerSession: Codable, Equatable, Sendable {
    public var computer_session_id: String
    public var run_id: String
    public var state: String
    public var controller_kind: String
    public var human_hold: Bool
}

public struct RuntimeRunsPage: Codable, Equatable, Sendable {
    public var runtime_view_version: Int
    public var server_time: String
    public var runs: [RuntimeRun]
    public var has_more: Bool
    public var next_cursor: String

    public func validate() throws {
        try validateRuntimeVersion(runtime_view_version, server_time)
        for run in runs { try RuntimeDelegateBounds.text([run.role ?? ""], maximum: 128) }
        guard Set(runs.map(\.run_id)).count == runs.count,
              runs.allSatisfy({ !$0.run_id.isEmpty && $0.last_seq >= 0 }),
              has_more ? (!runs.isEmpty && next_cursor == runs.last?.run_id) : next_cursor.isEmpty else {
            throw RuntimeReadError.incompatible("invalid Run IDs or list cursor")
        }
    }
}

public struct RuntimeInspectPage: Codable, Equatable, Sendable {
    public var runtime_view_version: Int
    public var server_time: String
    public var run: RuntimeRun
    public var events: [RuntimeEvent]
    public var raw: [RuntimeRawRecord]
    public var artifacts: [RuntimeArtifact]
    public var computer_sessions: [RuntimeComputerSession]
    public var artifacts_truncated: Bool
    public var computer_sessions_truncated: Bool
    public var next_seq: Int
    public var has_more: Bool
    public var delegated_authority: RuntimeDelegatedAuthority?

    public func validate(runID: String, after: Int) throws {
        try validateRuntimeVersion(runtime_view_version, server_time)
        try RuntimeDelegateBounds.text([run.role ?? ""], maximum: 128)
        try delegated_authority?.validate()
        guard run.run_id == runID, !runID.isEmpty, next_seq >= after,
              run.last_seq >= 0,
              run.task != nil, run.output != nil, run.output_bytes.map({ $0 >= 0 }) == true,
              run.output_truncated != nil,
              events.allSatisfy({ $0.seq > after && $0.seq <= next_seq }),
              events.map(\.seq) == events.map(\.seq).sorted(),
              Set(events.map(\.seq)).count == events.count,
              raw.allSatisfy({ record in events.contains(where: { $0.seq == record.seq }) }),
              Set(raw.map(\.seq)).count == raw.count,
              computer_sessions.allSatisfy({ $0.run_id == runID }),
              !has_more || next_seq > after else {
            throw RuntimeReadError.incompatible("wrong Run, missing detail, or invalid event cursor/ownership")
        }
    }
}

private func validateRuntimeVersion(_ version: Int, _ time: String) throws {
    guard version == 1, ApprovalDisplay.date(time) != nil else {
        throw RuntimeReadError.incompatible("requires runtime_view_version 1 and a valid server_time")
    }
}

/// Read-only signed-app transport. This surface cannot name an execution command.
public struct RuntimeReadClient {
    public var socketPath: String
    public init(socketPath: String = HostIPCPaths.socketPath) { self.socketPath = socketPath }

    public func runs(sessionID: String?, before: String?, limit: Int = 50) throws -> RuntimeRunsPage {
        var args: [String: JSONValue] = ["limit": .int(limit)]
        if let sessionID, !sessionID.isEmpty { args["session_id"] = .string(sessionID) }
        if let before, !before.isEmpty { args["before_run_id"] = .string(before) }
        let page: RuntimeRunsPage = try read("runs_list", args: args)
        try page.validate()
        return page
    }

    public func inspect(runID: String, after: Int = 0, limit: Int = 50) throws -> RuntimeInspectPage {
        let page: RuntimeInspectPage = try read("run_inspect", args: [
            "run_id": .string(runID), "after_seq": .int(after), "limit": .int(limit)
        ])
        try page.validate(runID: runID, after: after)
        return page
    }

    public func history(runID: String, cursor: String? = nil, limit: Int = 20) throws -> RuntimeHistoryPage {
        guard !runID.isEmpty, (1...50).contains(limit), (cursor?.utf8.count ?? 0) <= 8192 else {
            throw RuntimeReadError.incompatible("invalid native history request")
        }
        var args: [String: JSONValue] = ["run_id": .string(runID), "limit": .int(limit)]
        if let cursor, !cursor.isEmpty { args["cursor"] = .string(cursor) }
        let page: RuntimeHistoryPage = try read("run_history", args: args)
        try page.validate(runID: runID, cursor: cursor)
        return page
    }

    private func read<T: Decodable>(_ command: String, args: [String: JSONValue]) throws -> T {
        let client = HostIPCClient(configuration: .init(socketPath: socketPath, role: HostIPCRole.app,
                                                       capabilities: ["host", "runtime"], timeout: 5))
        defer { client.close() }
        _ = try client.connect()
        let result = try client.runtimeCommand(command, args: .object(args))
        guard result["ok"]?.boolValue == true, let detail = result["detail"] else {
            throw RuntimeReadError.failed("Runtime read refused or unsupported: \(result)")
        }
        do { return try detail.decoded(as: T.self) }
        catch { throw RuntimeReadError.incompatible(String(describing: error)) }
    }
}

/// Each request carries its selection generation and cursor. Old completions are inert.
public struct RuntimeReadTicket: Equatable, Sendable {
    public let generation: UUID
    public let runID: String?
    public let cursor: String?
    public let after: Int
    public let append: Bool
}

public struct RuntimeInspectorState {
    public static let maximumRows = 500
    public static let maximumTextBytes = 2 * 1024 * 1024
    public private(set) var runs: [RuntimeRun] = []
    public private(set) var listLoaded = false
    public private(set) var listLoading = false
    public private(set) var listStale = true
    public private(set) var listError: String?
    public private(set) var listServerTime: String?
    public private(set) var nextCursor: String?
    public private(set) var listLimitReached = false
    public private(set) var listRequiresRefresh = false
    public private(set) var listRevision = 0
    public private(set) var selectedRunID: String?
    public private(set) var detail: RuntimeInspectPage?
    public private(set) var detailLoading = false
    public private(set) var detailStale = true
    public private(set) var detailError: String?
    public private(set) var detailLimitReached = false
    public private(set) var detailRequiresRefresh = false
    public private(set) var detailRevision = 0
    public private(set) var controlInFlight: RuntimeDelegateControlTicket?
    public private(set) var controlMessage: String?
    private var listGeneration = UUID()
    private var detailGeneration = UUID()
    public init() {}

    public var canAppendList: Bool {
        !listLoading && nextCursor != nil && !listLimitReached && !listRequiresRefresh
    }
    public var canAppendDetail: Bool {
        !detailLoading && detail?.has_more == true && !detailLimitReached && !detailRequiresRefresh
    }

    /// Explicit stale/error gates; each control additionally reads and compares live server metadata.
    public func controlTarget(_ action: RuntimeDelegateAction) -> RuntimeDelegateControlTicket? {
        guard controlInFlight == nil, !detailLoading, !detailStale, detailError == nil,
              !detailRequiresRefresh, !detailLimitReached,
              let page = detail, page.run.run_id == selectedRunID, page.run.role == "browser_executor",
              let authority = page.delegated_authority, authority.isKnown,
              !authority.affected_runs_truncated, (try? authority.validate()) != nil else { return nil }
        if action == .cancel && !["queued", "running"].contains(page.run.status) { return nil }
        if action == .revoke && !authority.canRevoke(run: page.run) { return nil }
        return RuntimeDelegateControlTicket(id: UUID(), generation: detailGeneration, action: action,
                                            run: page.run, authority: authority)
    }

    public mutating func beginControl(_ ticket: RuntimeDelegateControlTicket) -> Bool {
        guard let current = controlTarget(ticket.action), current.generation == ticket.generation,
              current.run == ticket.run, current.authority == ticket.authority else { return false }
        controlInFlight = ticket; controlMessage = "Run \(ticket.run.run_id): \(ticket.action.rawValue) requested; waiting for server acknowledgement and cleanup."
        return true
    }

    public func isCurrentControl(_ ticket: RuntimeDelegateControlTicket) -> Bool {
        controlInFlight?.id == ticket.id && ticket.generation == detailGeneration && selectedRunID == ticket.run.run_id
    }

    public mutating func prepareControl(_ ticket: RuntimeDelegateControlTicket, page: RuntimeInspectPage) throws -> RuntimeDelegateControlTicket {
        guard isCurrentControl(ticket) else { throw RuntimeReadError.failed("Selection changed; no control submitted.") }
        try page.validate(runID: ticket.run.run_id, after: 0)
        guard let authority = page.delegated_authority, authority.isKnown, !authority.affected_runs_truncated,
              RuntimeDelegateControlTicket.sameBinding(ticket.run, page.run),
              ticket.authority.sameBinding(as: authority),
              ticket.action != .cancel || ["queued", "running"].contains(page.run.status),
              ticket.action != .revoke || authority.canRevoke(run: page.run),
              ticket.action != .revoke || authority.grantIsCurrent(serverTime: page.server_time) else {
            throw RuntimeReadError.failed("Delegated binding, authority or scope changed / unavailable. Refresh and review again; no control submitted.")
        }
        let fresh = RuntimeDelegateControlTicket(id: ticket.id, generation: ticket.generation, action: ticket.action,
                                                run: page.run, authority: authority)
        controlInFlight = fresh
        return fresh
    }

    public mutating func finishControl(_ ticket: RuntimeDelegateControlTicket, result: Result<String, Error>) {
        guard let active = controlInFlight, active.id == ticket.id else { return }
        controlInFlight = nil
        switch result {
        case .success(let message): controlMessage = "Run \(ticket.run.run_id): " + message
        case .failure(let error): controlMessage = "Run \(ticket.run.run_id): control failed / outcome unknown: \(error). No automatic retry."
        }
        // A read started before acknowledgement cannot prove post-command state.
        // Revocation can affect any Run pinned to the original grant, not only the
        // selected target. An outstanding read has not disclosed its grant yet;
        // fence it conservatively rather than accepting an unknown old snapshot.
        let selectedSharesGrant = (ticket.authority.grant?.id).map { grantID in
            detail?.delegated_authority?.grant?.id == grantID
        } ?? false
        let selectedInFanout = selectedRunID.map {
            ticket.authority.affected_run_ids.contains($0) || active.authority.affected_run_ids.contains($0)
        } ?? false
        if selectedRunID == ticket.run.run_id
            || (ticket.action == .revoke && (selectedSharesGrant || selectedInFanout || detailLoading)) {
            detailGeneration = UUID()
            detailLoading = false
            detailStale = true
            detailRequiresRefresh = true
        }
    }

    public mutating func resetList() {
        listGeneration = UUID()
        runs = []; listLoaded = false; listLoading = false; listStale = true
        listError = nil; nextCursor = nil; listServerTime = nil
        listLimitReached = false; listRequiresRefresh = false; listRevision += 1
        select(nil)
    }

    public mutating func beginList(append: Bool = false) -> RuntimeReadTicket? {
        guard !listLoading, !append || canAppendList else { return nil }
        listGeneration = UUID(); listLoading = true; listError = nil
        if !append { listStale = true; listRequiresRefresh = true }
        return RuntimeReadTicket(generation: listGeneration, runID: nil,
                                 cursor: append ? nextCursor : nil, after: 0, append: append)
    }

    public mutating func receiveList(_ result: Result<RuntimeRunsPage, Error>, ticket: RuntimeReadTicket) {
        guard ticket.generation == listGeneration, listLoading else { return }
        listLoading = false
        do {
            let page = try result.get()
            try page.validate()
            guard !ticket.append || !page.has_more || page.next_cursor != ticket.cursor else {
                throw RuntimeReadError.incompatible("Run pagination did not advance")
            }
            var candidate: [RuntimeRun]
            if ticket.append {
                var ids = Set(runs.map(\.run_id))
                candidate = runs + page.runs.filter { ids.insert($0.run_id).inserted }
            } else { candidate = page.runs }
            let bytes = candidate.reduce(0) { $0 + $1.retainedTextBytes }
            guard candidate.count <= Self.maximumRows, bytes <= Self.maximumTextBytes else {
                listLimitReached = true
                throw RuntimeReadError.failed("Local display limit (500 Runs / 2 MiB text) reached. Additional page was not retained; cursor unchanged. Refresh or filter by Session to restart.")
            }
            runs = candidate; listRevision += 1
            nextCursor = page.has_more ? page.next_cursor : nil
            listLimitReached = candidate.count == Self.maximumRows || bytes == Self.maximumTextBytes
            listRequiresRefresh = false
            listLoaded = true; listStale = false; listError = nil; listServerTime = page.server_time
        } catch { listError = String(describing: error); listStale = true }
    }

    public mutating func select(_ runID: String?) {
        detailGeneration = UUID(); selectedRunID = runID; detail = nil
        detailLoading = false; detailStale = true; detailError = nil
        detailLimitReached = false; detailRequiresRefresh = false; detailRevision += 1
    }

    public mutating func beginDetail(append: Bool = false) -> RuntimeReadTicket? {
        guard let runID = selectedRunID, !detailLoading, !append || canAppendDetail else { return nil }
        detailGeneration = UUID(); detailLoading = true; detailError = nil
        if !append { detailStale = true; detailRequiresRefresh = true }
        return RuntimeReadTicket(generation: detailGeneration, runID: runID, cursor: nil,
                                 after: append ? (detail?.next_seq ?? 0) : 0, append: append)
    }

    public mutating func receiveDetail(_ result: Result<RuntimeInspectPage, Error>, ticket: RuntimeReadTicket) {
        guard ticket.generation == detailGeneration, ticket.runID == selectedRunID, detailLoading else { return }
        detailLoading = false
        do {
            var page = try result.get()
            try page.validate(runID: selectedRunID ?? "", after: ticket.after)
            if ticket.append, let old = detail {
                let eventIDs = Set(old.events.map(\.seq)), rawIDs = Set(old.raw.map(\.seq))
                page.events = old.events + page.events.filter { !eventIDs.contains($0.seq) }
                page.raw = old.raw + page.raw.filter { !rawIDs.contains($0.seq) }
            }
            let bytes = page.retainedTextBytes
            guard page.events.count <= Self.maximumRows, page.raw.count <= Self.maximumRows,
                  page.artifacts.count <= Self.maximumRows, page.computer_sessions.count <= Self.maximumRows,
                  bytes <= Self.maximumTextBytes else {
                detailLimitReached = true
                throw RuntimeReadError.failed("Local display limit (500 rows per collection / 2 MiB text) reached. Additional page was not retained; cursor unchanged. Refresh selected Run to restart.")
            }
            detail = page; detailRevision += 1
            detailLimitReached = page.events.count == Self.maximumRows || page.raw.count == Self.maximumRows
                || bytes == Self.maximumTextBytes
            detailRequiresRefresh = false; detailStale = false; detailError = nil
        } catch { detailError = String(describing: error); detailStale = true }
    }
}

private extension RuntimeRun {
    var retainedTextBytes: Int {
        var count = run_id.utf8.count + session_id.utf8.count + project_id.utf8.count
        count += provider.utf8.count + model.utf8.count + autonomy.utf8.count + status.utf8.count + created_at.utf8.count
        count += (task?.utf8.count ?? 0) + (output?.utf8.count ?? 0) + (error_category?.utf8.count ?? 0)
        count += (provider_session_id?.utf8.count ?? 0) + (started_at?.utf8.count ?? 0) + (finished_at?.utf8.count ?? 0)
        return count + (deadline?.utf8.count ?? 0) + (thinking?.utf8.count ?? 0) + (role?.utf8.count ?? 0)
    }
}

private extension RuntimeInspectPage {
    var retainedTextBytes: Int {
        var count = run.retainedTextBytes + server_time.utf8.count
        count += delegated_authority?.retainedTextBytes ?? 0
        for event in events { count += event.kind.utf8.count + event.at.utf8.count + event.channel.utf8.count + event.payload.utf8.count }
        for record in raw { count += record.text.utf8.count }
        for artifact in artifacts {
            count += artifact.artifact_id.utf8.count + artifact.kind.utf8.count + artifact.mime_type.utf8.count + artifact.digest.utf8.count
        }
        for session in computer_sessions {
            count += session.computer_session_id.utf8.count + session.run_id.utf8.count + session.state.utf8.count + session.controller_kind.utf8.count
        }
        return count
    }
}
