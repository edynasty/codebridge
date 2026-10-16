import Foundation

public struct RuntimeHistoryEntry: Codable, Equatable, Sendable {
    public var sequence: Int
    public var index: Int
    public var kind: String
    public var role: String
    public var at: String
    public var tool_name: String
    public var tool_call_id: String
    public var status: String
    public var text: String
    public var truncated: Bool

    private enum CodingKeys: String, CodingKey, CaseIterable {
        case sequence, index, kind, role, at, tool_name, tool_call_id, status, text, truncated
    }
    public init(from decoder: Decoder) throws {
        try requireHistoryKeys(decoder, expected: Set(CodingKeys.allCases.map(\.rawValue)))
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sequence = try c.decode(Int.self, forKey: .sequence)
        index = try c.decode(Int.self, forKey: .index)
        kind = try c.decode(String.self, forKey: .kind)
        role = try c.decode(String.self, forKey: .role)
        at = try c.decode(String.self, forKey: .at)
        tool_name = try c.decode(String.self, forKey: .tool_name)
        tool_call_id = try c.decode(String.self, forKey: .tool_call_id)
        status = try c.decode(String.self, forKey: .status)
        text = try c.decode(String.self, forKey: .text)
        truncated = try c.decode(Bool.self, forKey: .truncated)
    }
}

/// A supported, sanitized provider-session projection, never a complete per-Run transcript.
public struct RuntimeHistoryPage: Codable, Equatable, Sendable {
    public var runtime_view_version: Int
    public var run_id: String
    public var session_id: String
    public var project_id: String
    public var provider_session_id: String
    public var provider: String
    public var server_time: String
    public var status: String
    public var reason: String
    public var scope: String
    public var coverage: String
    public var source_eof: Bool
    public var next_cursor: String
    public var entries: [RuntimeHistoryEntry]
    public var truncated: Bool

    private enum CodingKeys: String, CodingKey, CaseIterable {
        case runtime_view_version, run_id, session_id, project_id, provider_session_id, provider, server_time
        case status, reason, scope, coverage, source_eof, next_cursor, entries, truncated
    }
    public init(from decoder: Decoder) throws {
        try requireHistoryKeys(decoder, expected: Set(CodingKeys.allCases.map(\.rawValue)))
        let c = try decoder.container(keyedBy: CodingKeys.self)
        runtime_view_version = try c.decode(Int.self, forKey: .runtime_view_version)
        run_id = try c.decode(String.self, forKey: .run_id)
        session_id = try c.decode(String.self, forKey: .session_id)
        project_id = try c.decode(String.self, forKey: .project_id)
        provider_session_id = try c.decode(String.self, forKey: .provider_session_id)
        provider = try c.decode(String.self, forKey: .provider)
        server_time = try c.decode(String.self, forKey: .server_time)
        status = try c.decode(String.self, forKey: .status)
        reason = try c.decode(String.self, forKey: .reason)
        scope = try c.decode(String.self, forKey: .scope)
        coverage = try c.decode(String.self, forKey: .coverage)
        source_eof = try c.decode(Bool.self, forKey: .source_eof)
        next_cursor = try c.decode(String.self, forKey: .next_cursor)
        entries = try c.decode([RuntimeHistoryEntry].self, forKey: .entries)
        truncated = try c.decode(Bool.self, forKey: .truncated)
    }

    public func validate(runID: String, cursor: String? = nil) throws {
        guard runtime_view_version == 1, ApprovalDisplay.date(server_time) != nil,
              !runID.isEmpty, run_id == runID,
              scope == "provider_session", coverage == "partial",
              status == "available" || status == "unavailable",
              entries.count <= 200, next_cursor.utf8.count <= 8192,
              next_cursor.isEmpty || next_cursor != cursor,
              source_eof ? next_cursor.isEmpty : (status == "unavailable" || !next_cursor.isEmpty),
              entries.allSatisfy({ row in
                  row.sequence >= 0 && row.index >= 0
                    && (row.at.isEmpty || (!row.at.hasPrefix("0001-") && ApprovalDisplay.date(row.at) != nil))
                    && [row.kind, row.role, row.at, row.tool_name, row.tool_call_id, row.status, row.text].allSatisfy { $0.utf8.count <= 8192 }
              }),
              [run_id, session_id, project_id, provider_session_id, provider, server_time, reason, scope, coverage].allSatisfy({ $0.utf8.count <= 8192 }),
              try historyEncodedByteCount(self) <= 480 * 1024 else {
            throw RuntimeReadError.incompatible("invalid native history version, identity, bounds or cursor")
        }
        for pair in zip(entries, entries.dropFirst()) {
            guard Self.precedes(pair.0, pair.1) else {
                throw RuntimeReadError.incompatible("native history positions must strictly increase")
            }
        }
        if status == "available" {
            guard !provider_session_id.isEmpty, !session_id.isEmpty, !provider.isEmpty else { throw RuntimeReadError.incompatible("missing provider-session binding") }
        } else {
            guard !reason.isEmpty, entries.isEmpty, next_cursor.isEmpty, !source_eof else {
                throw RuntimeReadError.incompatible("unavailable native history cannot claim empty completion")
            }
        }
    }

    static func precedes(_ lhs: RuntimeHistoryEntry, _ rhs: RuntimeHistoryEntry) -> Bool {
        lhs.sequence < rhs.sequence || (lhs.sequence == rhs.sequence && lhs.index < rhs.index)
    }
}

public struct RuntimeHistoryTicket: Sendable {
    public let generation: UUID
    public let run: RuntimeRun
    public let cursor: String?
    public let append: Bool
}

public struct RuntimeHistoryState {
    public private(set) var page: RuntimeHistoryPage?
    public private(set) var loading = false
    public private(set) var stale = true
    public private(set) var error: String?
    public private(set) var requiresRefresh = false
    public private(set) var limitReached = false
    public private(set) var selectedRunID: String?
    private var generation = UUID()
    public init() {}
    public var canAppend: Bool {
        !loading && !requiresRefresh && !limitReached && page?.status == "available" && page?.next_cursor.isEmpty == false
    }
    public mutating func select(_ runID: String?) {
        self = Self(); selectedRunID = runID
    }
    public mutating func begin(run: RuntimeRun, append: Bool = false) -> RuntimeHistoryTicket? {
        guard selectedRunID == run.run_id, !loading, !append || canAppend else { return nil }
        generation = UUID(); loading = true; error = nil
        if !append { stale = true; requiresRefresh = true }
        return RuntimeHistoryTicket(generation: generation, run: run, cursor: append ? page?.next_cursor : nil, append: append)
    }
    public func isCurrent(_ ticket: RuntimeHistoryTicket) -> Bool {
        generation == ticket.generation && selectedRunID == ticket.run.run_id && loading
    }
    public mutating func receive(_ result: Result<RuntimeHistoryPage, Error>, ticket: RuntimeHistoryTicket) {
        guard isCurrent(ticket) else { return }
        loading = false
        do {
            var incoming = try result.get()
            try incoming.validate(runID: ticket.run.run_id, cursor: ticket.cursor)
            guard incoming.status == "unavailable" || (incoming.session_id == ticket.run.session_id && incoming.project_id == ticket.run.project_id
                  && incoming.provider == ticket.run.provider
                  && incoming.provider_session_id == (ticket.run.provider_session_id ?? "")) else {
                throw RuntimeReadError.incompatible("native history does not match the selected Run binding")
            }
            if ticket.append, let old = page {
                guard incoming.status == "available", old.provider_session_id == incoming.provider_session_id,
                      old.session_id == incoming.session_id, old.project_id == incoming.project_id,
                      old.provider == incoming.provider else {
                    throw RuntimeReadError.incompatible("native history binding changed; replacement refresh required")
                }
                if let last = old.entries.last, let first = incoming.entries.first,
                   !RuntimeHistoryPage.precedes(last, first) {
                    throw RuntimeReadError.incompatible("native history page overlaps retained positions")
                }
                incoming.entries = old.entries + incoming.entries
                incoming.truncated = old.truncated || incoming.truncated
            }
            // A whole page is retained or rejected. Never acknowledge a cursor for dropped rows.
            guard incoming.entries.count <= 500, try historyEncodedByteCount(incoming) <= 2 * 1024 * 1024 else {
                limitReached = true
                throw RuntimeReadError.failed("Native history local limit (500 rows / 2 MiB) reached; page not retained and cursor unchanged. Refresh to restart.")
            }
            page = incoming; stale = false; requiresRefresh = false; error = nil
            limitReached = incoming.entries.count == 500
        } catch {
            self.error = String(describing: error); stale = true
            // An error may indicate source replacement, so require a fresh snapshot before append.
            requiresRefresh = true
        }
    }
}

private struct HistoryKey: CodingKey {
    let stringValue: String
    let intValue: Int? = nil
    init?(stringValue: String) { self.stringValue = stringValue }
    init?(intValue: Int) { return nil }
}

private func requireHistoryKeys(_ decoder: Decoder, expected: Set<String>) throws {
    let container = try decoder.container(keyedBy: HistoryKey.self)
    guard Set(container.allKeys.map(\.stringValue)) == expected else {
        throw RuntimeReadError.incompatible("missing or unknown native history fields")
    }
}

private func historyEncodedByteCount<T: Encodable>(_ value: T) throws -> Int {
    let encoder = JSONEncoder()
    encoder.outputFormatting = [.withoutEscapingSlashes]
    return try encoder.encode(value).count
}
