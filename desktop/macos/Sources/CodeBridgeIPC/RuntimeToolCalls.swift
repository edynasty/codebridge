import Foundation

public struct RuntimeToolCallSummary: Codable, Equatable, Identifiable, Sendable {
    public var id: Int
    public var call_id: String
    public var at: String
    public var caller_class: String
    public var principal_id: String?
    public var host_id: String?
    public var client_name: String?
    public var tool_name: String
    public var target_summary: String?
    public var status: String
    public var error_category: String?
    public var duration_ms: Int
    public var args_preview: String?
    public var result_preview: String?
    public var args_bytes: Int
    public var result_bytes: Int
    public var est_args_tokens: Int
    public var est_result_tokens: Int

    public var est_total_tokens: Int {
        est_args_tokens + est_result_tokens
    }

    public init(
        id: Int,
        call_id: String,
        at: String,
        caller_class: String,
        principal_id: String? = nil,
        host_id: String? = nil,
        client_name: String? = nil,
        tool_name: String,
        target_summary: String? = nil,
        status: String,
        error_category: String? = nil,
        duration_ms: Int,
        args_preview: String? = nil,
        result_preview: String? = nil,
        args_bytes: Int = 0,
        result_bytes: Int = 0,
        est_args_tokens: Int = 0,
        est_result_tokens: Int = 0
    ) {
        self.id = id
        self.call_id = call_id
        self.at = at
        self.caller_class = caller_class
        self.principal_id = principal_id
        self.host_id = host_id
        self.client_name = client_name
        self.tool_name = tool_name
        self.target_summary = target_summary
        self.status = status
        self.error_category = error_category
        self.duration_ms = duration_ms
        self.args_preview = args_preview
        self.result_preview = result_preview
        self.args_bytes = args_bytes
        self.result_bytes = result_bytes
        self.est_args_tokens = est_args_tokens
        self.est_result_tokens = est_result_tokens
    }

    private enum CodingKeys: String, CodingKey {
        case id, call_id, at, caller_class, principal_id, host_id, client_name, tool_name, target_summary
        case status, error_category, duration_ms, args_preview, result_preview
        case args_bytes, result_bytes, est_args_tokens, est_result_tokens
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(Int.self, forKey: .id)
        call_id = try c.decode(String.self, forKey: .call_id)
        at = try c.decode(String.self, forKey: .at)
        caller_class = try c.decode(String.self, forKey: .caller_class)
        principal_id = try c.decodeIfPresent(String.self, forKey: .principal_id)
        host_id = try c.decodeIfPresent(String.self, forKey: .host_id)
        client_name = try c.decodeIfPresent(String.self, forKey: .client_name)
        tool_name = try c.decode(String.self, forKey: .tool_name)
        target_summary = try c.decodeIfPresent(String.self, forKey: .target_summary)
        status = try c.decode(String.self, forKey: .status)
        error_category = try c.decodeIfPresent(String.self, forKey: .error_category)
        duration_ms = try c.decode(Int.self, forKey: .duration_ms)
        args_preview = try c.decodeIfPresent(String.self, forKey: .args_preview)
        result_preview = try c.decodeIfPresent(String.self, forKey: .result_preview)
        args_bytes = try c.decodeIfPresent(Int.self, forKey: .args_bytes) ?? 0
        result_bytes = try c.decodeIfPresent(Int.self, forKey: .result_bytes) ?? 0
        est_args_tokens = try c.decodeIfPresent(Int.self, forKey: .est_args_tokens) ?? 0
        est_result_tokens = try c.decodeIfPresent(Int.self, forKey: .est_result_tokens) ?? 0
    }
}

public struct RuntimeToolCallDetail: Codable, Equatable, Identifiable, Sendable {
    public var id: Int
    public var call_id: String
    public var at: String
    public var caller_class: String
    public var principal_id: String?
    public var host_id: String?
    public var client_name: String?
    public var tool_name: String
    public var target_summary: String?
    public var status: String
    public var error_category: String?
    public var duration_ms: Int
    public var args_preview: String?
    public var result_preview: String?
    public var args_json: String
    public var args_truncated: Bool
    public var result_summary: String
    public var result_truncated: Bool
    public var error_message: String?
    public var args_bytes: Int
    public var result_bytes: Int
    public var est_args_tokens: Int
    public var est_result_tokens: Int

    public var est_total_tokens: Int {
        est_args_tokens + est_result_tokens
    }

    public init(
        id: Int,
        call_id: String,
        at: String,
        caller_class: String,
        principal_id: String? = nil,
        host_id: String? = nil,
        client_name: String? = nil,
        tool_name: String,
        target_summary: String? = nil,
        status: String,
        error_category: String? = nil,
        duration_ms: Int,
        args_preview: String? = nil,
        result_preview: String? = nil,
        args_json: String,
        args_truncated: Bool = false,
        result_summary: String,
        result_truncated: Bool = false,
        error_message: String? = nil,
        args_bytes: Int = 0,
        result_bytes: Int = 0,
        est_args_tokens: Int = 0,
        est_result_tokens: Int = 0
    ) {
        self.id = id
        self.call_id = call_id
        self.at = at
        self.caller_class = caller_class
        self.principal_id = principal_id
        self.host_id = host_id
        self.client_name = client_name
        self.tool_name = tool_name
        self.target_summary = target_summary
        self.status = status
        self.error_category = error_category
        self.duration_ms = duration_ms
        self.args_preview = args_preview
        self.result_preview = result_preview
        self.args_json = args_json
        self.args_truncated = args_truncated
        self.result_summary = result_summary
        self.result_truncated = result_truncated
        self.error_message = error_message
        self.args_bytes = args_bytes
        self.result_bytes = result_bytes
        self.est_args_tokens = est_args_tokens
        self.est_result_tokens = est_result_tokens
    }

    private enum CodingKeys: String, CodingKey {
        case id, call_id, at, caller_class, principal_id, host_id, client_name, tool_name, target_summary
        case status, error_category, duration_ms, args_preview, result_preview
        case args_json, args_truncated, result_summary, result_truncated, error_message
        case args_bytes, result_bytes, est_args_tokens, est_result_tokens
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(Int.self, forKey: .id)
        call_id = try c.decode(String.self, forKey: .call_id)
        at = try c.decode(String.self, forKey: .at)
        caller_class = try c.decode(String.self, forKey: .caller_class)
        principal_id = try c.decodeIfPresent(String.self, forKey: .principal_id)
        host_id = try c.decodeIfPresent(String.self, forKey: .host_id)
        client_name = try c.decodeIfPresent(String.self, forKey: .client_name)
        tool_name = try c.decode(String.self, forKey: .tool_name)
        target_summary = try c.decodeIfPresent(String.self, forKey: .target_summary)
        status = try c.decode(String.self, forKey: .status)
        error_category = try c.decodeIfPresent(String.self, forKey: .error_category)
        duration_ms = try c.decode(Int.self, forKey: .duration_ms)
        args_preview = try c.decodeIfPresent(String.self, forKey: .args_preview)
        result_preview = try c.decodeIfPresent(String.self, forKey: .result_preview)
        args_json = try c.decode(String.self, forKey: .args_json)
        args_truncated = try c.decodeIfPresent(Bool.self, forKey: .args_truncated) ?? false
        result_summary = try c.decode(String.self, forKey: .result_summary)
        result_truncated = try c.decodeIfPresent(Bool.self, forKey: .result_truncated) ?? false
        error_message = try c.decodeIfPresent(String.self, forKey: .error_message)
        args_bytes = try c.decodeIfPresent(Int.self, forKey: .args_bytes) ?? 0
        result_bytes = try c.decodeIfPresent(Int.self, forKey: .result_bytes) ?? 0
        est_args_tokens = try c.decodeIfPresent(Int.self, forKey: .est_args_tokens) ?? 0
        est_result_tokens = try c.decodeIfPresent(Int.self, forKey: .est_result_tokens) ?? 0
    }
}

public struct RuntimeToolTokenBreakdown: Codable, Equatable, Identifiable, Sendable {
    public var id: String { tool_name }
    public var tool_name: String
    public var call_count: Int
    public var args_tokens: Int
    public var result_tokens: Int
    public var total_tokens: Int
    public var avg_duration_ms: Int
    public var error_count: Int

    public init(
        tool_name: String,
        call_count: Int = 0,
        args_tokens: Int = 0,
        result_tokens: Int = 0,
        total_tokens: Int = 0,
        avg_duration_ms: Int = 0,
        error_count: Int = 0
    ) {
        self.tool_name = tool_name
        self.call_count = call_count
        self.args_tokens = args_tokens
        self.result_tokens = result_tokens
        self.total_tokens = total_tokens
        self.avg_duration_ms = avg_duration_ms
        self.error_count = error_count
    }

    private enum CodingKeys: String, CodingKey {
        case tool_name, call_count, args_tokens, result_tokens, total_tokens, avg_duration_ms, error_count
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        tool_name = try c.decode(String.self, forKey: .tool_name)
        call_count = try c.decodeIfPresent(Int.self, forKey: .call_count) ?? 0
        args_tokens = try c.decodeIfPresent(Int.self, forKey: .args_tokens) ?? 0
        result_tokens = try c.decodeIfPresent(Int.self, forKey: .result_tokens) ?? 0
        total_tokens = try c.decodeIfPresent(Int.self, forKey: .total_tokens) ?? (args_tokens + result_tokens)
        avg_duration_ms = try c.decodeIfPresent(Int.self, forKey: .avg_duration_ms) ?? 0
        error_count = try c.decodeIfPresent(Int.self, forKey: .error_count) ?? 0
    }
}

public struct RuntimeToolCallTrendPoint: Codable, Equatable, Identifiable, Sendable {
    public var id: String { call_id }
    public var call_id: String
    public var tool_name: String
    public var at: String
    public var args_tokens: Int
    public var result_tokens: Int
    public var total_tokens: Int
    public var duration_ms: Int
    public var status: String

    public init(
        call_id: String,
        tool_name: String,
        at: String,
        args_tokens: Int = 0,
        result_tokens: Int = 0,
        total_tokens: Int = 0,
        duration_ms: Int = 0,
        status: String = "ok"
    ) {
        self.call_id = call_id
        self.tool_name = tool_name
        self.at = at
        self.args_tokens = args_tokens
        self.result_tokens = result_tokens
        self.total_tokens = total_tokens
        self.duration_ms = duration_ms
        self.status = status
    }

    private enum CodingKeys: String, CodingKey {
        case call_id, tool_name, at, args_tokens, result_tokens, total_tokens, duration_ms, status
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        call_id = try c.decode(String.self, forKey: .call_id)
        tool_name = try c.decode(String.self, forKey: .tool_name)
        at = try c.decode(String.self, forKey: .at)
        args_tokens = try c.decodeIfPresent(Int.self, forKey: .args_tokens) ?? 0
        result_tokens = try c.decodeIfPresent(Int.self, forKey: .result_tokens) ?? 0
        total_tokens = try c.decodeIfPresent(Int.self, forKey: .total_tokens) ?? (args_tokens + result_tokens)
        duration_ms = try c.decodeIfPresent(Int.self, forKey: .duration_ms) ?? 0
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? "ok"
    }
}

public struct RuntimeToolCallStats: Codable, Equatable, Sendable {
    public var total_count: Int
    public var ok_count: Int
    public var error_count: Int
    public var approval_count: Int
    public var denied_count: Int
    public var avg_duration_ms: Int
    public var distinct_tools: [String]
    public var distinct_principals: [String]
    public var distinct_hosts: [String]
    public var distinct_clients: [String]
    public var total_args_bytes: Int
    public var total_result_bytes: Int
    public var total_args_tokens: Int
    public var total_result_tokens: Int
    public var total_tokens: Int
    public var avg_tokens_per_call: Int
    public var peak_call_tokens: Int
    public var last_call_tokens: Int
    public var truncated_result_count: Int
    public var tool_breakdown: [RuntimeToolTokenBreakdown]
    public var recent_series: [RuntimeToolCallTrendPoint]

    public init(
        total_count: Int = 0,
        ok_count: Int = 0,
        error_count: Int = 0,
        approval_count: Int = 0,
        denied_count: Int = 0,
        avg_duration_ms: Int = 0,
        distinct_tools: [String] = [],
        distinct_principals: [String] = [],
        distinct_hosts: [String] = [],
        distinct_clients: [String] = [],
        total_args_bytes: Int = 0,
        total_result_bytes: Int = 0,
        total_args_tokens: Int = 0,
        total_result_tokens: Int = 0,
        total_tokens: Int = 0,
        avg_tokens_per_call: Int = 0,
        peak_call_tokens: Int = 0,
        last_call_tokens: Int = 0,
        truncated_result_count: Int = 0,
        tool_breakdown: [RuntimeToolTokenBreakdown] = [],
        recent_series: [RuntimeToolCallTrendPoint] = []
    ) {
        self.total_count = total_count
        self.ok_count = ok_count
        self.error_count = error_count
        self.approval_count = approval_count
        self.denied_count = denied_count
        self.avg_duration_ms = avg_duration_ms
        self.distinct_tools = distinct_tools
        self.distinct_principals = distinct_principals
        self.distinct_hosts = distinct_hosts
        self.distinct_clients = distinct_clients
        self.total_args_bytes = total_args_bytes
        self.total_result_bytes = total_result_bytes
        self.total_args_tokens = total_args_tokens
        self.total_result_tokens = total_result_tokens
        self.total_tokens = total_tokens
        self.avg_tokens_per_call = avg_tokens_per_call
        self.peak_call_tokens = peak_call_tokens
        self.last_call_tokens = last_call_tokens
        self.truncated_result_count = truncated_result_count
        self.tool_breakdown = tool_breakdown
        self.recent_series = recent_series
    }

    private enum CodingKeys: String, CodingKey {
        case total_count, ok_count, error_count, approval_count, denied_count, avg_duration_ms, distinct_tools, distinct_principals, distinct_hosts, distinct_clients
        case total_args_bytes, total_result_bytes, total_args_tokens, total_result_tokens, total_tokens
        case avg_tokens_per_call, peak_call_tokens, last_call_tokens, truncated_result_count
        case tool_breakdown, recent_series
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        total_count = try c.decodeIfPresent(Int.self, forKey: .total_count) ?? 0
        ok_count = try c.decodeIfPresent(Int.self, forKey: .ok_count) ?? 0
        error_count = try c.decodeIfPresent(Int.self, forKey: .error_count) ?? 0
        approval_count = try c.decodeIfPresent(Int.self, forKey: .approval_count) ?? 0
        denied_count = try c.decodeIfPresent(Int.self, forKey: .denied_count) ?? 0
        avg_duration_ms = try c.decodeIfPresent(Int.self, forKey: .avg_duration_ms) ?? 0
        distinct_tools = try c.decodeIfPresent([String].self, forKey: .distinct_tools) ?? []
        distinct_principals = try c.decodeIfPresent([String].self, forKey: .distinct_principals) ?? []
        distinct_hosts = try c.decodeIfPresent([String].self, forKey: .distinct_hosts) ?? []
        distinct_clients = try c.decodeIfPresent([String].self, forKey: .distinct_clients) ?? []
        total_args_bytes = try c.decodeIfPresent(Int.self, forKey: .total_args_bytes) ?? 0
        total_result_bytes = try c.decodeIfPresent(Int.self, forKey: .total_result_bytes) ?? 0
        total_args_tokens = try c.decodeIfPresent(Int.self, forKey: .total_args_tokens) ?? 0
        total_result_tokens = try c.decodeIfPresent(Int.self, forKey: .total_result_tokens) ?? 0
        total_tokens = try c.decodeIfPresent(Int.self, forKey: .total_tokens) ?? (total_args_tokens + total_result_tokens)
        avg_tokens_per_call = try c.decodeIfPresent(Int.self, forKey: .avg_tokens_per_call) ?? 0
        peak_call_tokens = try c.decodeIfPresent(Int.self, forKey: .peak_call_tokens) ?? 0
        last_call_tokens = try c.decodeIfPresent(Int.self, forKey: .last_call_tokens) ?? 0
        truncated_result_count = try c.decodeIfPresent(Int.self, forKey: .truncated_result_count) ?? 0
        tool_breakdown = try c.decodeIfPresent([RuntimeToolTokenBreakdown].self, forKey: .tool_breakdown) ?? []
        recent_series = try c.decodeIfPresent([RuntimeToolCallTrendPoint].self, forKey: .recent_series) ?? []
    }
}

public struct RuntimeToolCallsPage: Codable, Equatable, Sendable {
    public var runtime_view_version: Int
    public var server_time: String
    public var calls: [RuntimeToolCallSummary]
    public var stats: RuntimeToolCallStats
    public var has_more: Bool
    public var next_cursor: Int
    public var latest_id: Int
    public var unchanged: Bool

    public init(
        runtime_view_version: Int = 1,
        server_time: String,
        calls: [RuntimeToolCallSummary],
        stats: RuntimeToolCallStats = RuntimeToolCallStats(),
        has_more: Bool = false,
        next_cursor: Int = 0,
        latest_id: Int? = nil,
        unchanged: Bool = false
    ) {
        self.runtime_view_version = runtime_view_version
        self.server_time = server_time
        self.calls = calls
        self.stats = stats
        self.has_more = has_more
        self.next_cursor = next_cursor
        self.latest_id = latest_id ?? calls.first?.id ?? 0
        self.unchanged = unchanged
    }

    enum CodingKeys: String, CodingKey {
        case runtime_view_version, server_time, calls, stats, has_more, next_cursor, latest_id, unchanged
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        runtime_view_version = try c.decode(Int.self, forKey: .runtime_view_version)
        server_time = try c.decode(String.self, forKey: .server_time)
        calls = try c.decodeIfPresent([RuntimeToolCallSummary].self, forKey: .calls) ?? []
        stats = try c.decodeIfPresent(RuntimeToolCallStats.self, forKey: .stats) ?? RuntimeToolCallStats()
        has_more = try c.decodeIfPresent(Bool.self, forKey: .has_more) ?? false
        next_cursor = try c.decodeIfPresent(Int.self, forKey: .next_cursor) ?? 0
        latest_id = try c.decodeIfPresent(Int.self, forKey: .latest_id) ?? calls.first?.id ?? 0
        unchanged = try c.decodeIfPresent(Bool.self, forKey: .unchanged) ?? false
    }

    public func validate() throws {
        guard runtime_view_version == 1, ApprovalDisplay.date(server_time) != nil else {
            throw RuntimeReadError.incompatible("requires runtime_view_version 1 and a valid server_time")
        }
        guard Set(calls.map(\.call_id)).count == calls.count,
              calls.allSatisfy({ !$0.call_id.isEmpty && !$0.tool_name.isEmpty && $0.duration_ms >= 0 }) else {
            throw RuntimeReadError.incompatible("invalid tool call summary rows")
        }
        if has_more {
            guard let lastID = calls.last?.id, next_cursor == lastID else {
                throw RuntimeReadError.incompatible("invalid tool calls pagination cursor")
            }
        } else if next_cursor != 0 {
            throw RuntimeReadError.incompatible("unexpected tool calls cursor when has_more is false")
        }
    }
}

public struct RuntimeToolCallDetailResponse: Codable, Equatable, Sendable {
    public var runtime_view_version: Int
    public var server_time: String
    public var call: RuntimeToolCallDetail

    public init(runtime_view_version: Int = 1, server_time: String, call: RuntimeToolCallDetail) {
        self.runtime_view_version = runtime_view_version
        self.server_time = server_time
        self.call = call
    }

    public func validate(callID: String) throws {
        guard runtime_view_version == 1, ApprovalDisplay.date(server_time) != nil else {
            throw RuntimeReadError.incompatible("requires runtime_view_version 1 and a valid server_time")
        }
        guard call.call_id == callID, !callID.isEmpty, !call.tool_name.isEmpty, call.duration_ms >= 0 else {
            throw RuntimeReadError.incompatible("tool call detail does not match requested call_id")
        }
    }
}

public struct RuntimeToolCallsDeleteResponse: Codable, Equatable, Sendable {
    public var runtime_view_version: Int
    public var server_time: String
    public var deleted_count: Int
    public var remaining_count: Int

    public init(
        runtime_view_version: Int = 1,
        server_time: String = "",
        deleted_count: Int = 0,
        remaining_count: Int = 0
    ) {
        self.runtime_view_version = runtime_view_version
        self.server_time = server_time
        self.deleted_count = deleted_count
        self.remaining_count = remaining_count
    }

    private enum CodingKeys: String, CodingKey {
        case runtime_view_version, server_time, deleted_count, remaining_count
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        runtime_view_version = try c.decodeIfPresent(Int.self, forKey: .runtime_view_version) ?? 1
        server_time = try c.decodeIfPresent(String.self, forKey: .server_time) ?? ""
        deleted_count = try c.decodeIfPresent(Int.self, forKey: .deleted_count) ?? 0
        remaining_count = try c.decodeIfPresent(Int.self, forKey: .remaining_count) ?? 0
    }
}

public struct RuntimeRunsDeleteResponse: Codable, Equatable, Sendable {
    public var runtime_view_version: Int
    public var server_time: String
    public var deleted_count: Int
    public var skipped_active_count: Int
    public var remaining_count: Int

    public init(
        runtime_view_version: Int = 1,
        server_time: String = "",
        deleted_count: Int = 0,
        skipped_active_count: Int = 0,
        remaining_count: Int = 0
    ) {
        self.runtime_view_version = runtime_view_version
        self.server_time = server_time
        self.deleted_count = deleted_count
        self.skipped_active_count = skipped_active_count
        self.remaining_count = remaining_count
    }

    private enum CodingKeys: String, CodingKey {
        case runtime_view_version, server_time, deleted_count, skipped_active_count, remaining_count
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        runtime_view_version = try c.decodeIfPresent(Int.self, forKey: .runtime_view_version) ?? 1
        server_time = try c.decodeIfPresent(String.self, forKey: .server_time) ?? ""
        deleted_count = try c.decodeIfPresent(Int.self, forKey: .deleted_count) ?? 0
        skipped_active_count = try c.decodeIfPresent(Int.self, forKey: .skipped_active_count) ?? 0
        remaining_count = try c.decodeIfPresent(Int.self, forKey: .remaining_count) ?? 0
    }
}

public struct RuntimeToolCallsFilter: Equatable, Sendable {
    public var toolName: String?
    public var status: String?
    public var callerClass: String?
    public var principalID: String?
    public var hostID: String?
    public var clientName: String?
    public var query: String?
    public var skipStats: Bool
    public var ifChangedAfterID: Int?

    public init(
        toolName: String? = nil,
        status: String? = nil,
        callerClass: String? = nil,
        principalID: String? = nil,
        hostID: String? = nil,
        clientName: String? = nil,
        query: String? = nil,
        skipStats: Bool = false,
        ifChangedAfterID: Int? = nil
    ) {
        self.toolName = toolName
        self.status = status
        self.callerClass = callerClass
        self.principalID = principalID
        self.hostID = hostID
        self.clientName = clientName
        self.query = query
        self.skipStats = skipStats
        self.ifChangedAfterID = ifChangedAfterID
    }
}

public extension RuntimeReadClient {
    func toolCalls(filter: RuntimeToolCallsFilter = RuntimeToolCallsFilter(), beforeID: Int? = nil, limit: Int = 50) throws -> RuntimeToolCallsPage {
        var baseArgs: [String: JSONValue] = ["limit": .int(limit)]
        if let toolName = filter.toolName, !toolName.isEmpty { baseArgs["tool_name"] = .string(toolName) }
        if let status = filter.status, !status.isEmpty { baseArgs["status"] = .string(status) }
        if let caller = filter.callerClass, !caller.isEmpty { baseArgs["caller_class"] = .string(caller) }
        if let principal = filter.principalID, !principal.isEmpty { baseArgs["principal_id"] = .string(principal) }
        if let query = filter.query, !query.isEmpty { baseArgs["query"] = .string(query) }
        if let beforeID, beforeID > 0 { baseArgs["before_id"] = .int(beforeID) }

        var args = baseArgs
        var hasOptionalHints = false
        if let clientName = filter.clientName, !clientName.isEmpty {
            args["client_name"] = .string(clientName)
            hasOptionalHints = true
        }
        if let hostID = filter.hostID, !hostID.isEmpty {
            args["host_id"] = .string(hostID)
            hasOptionalHints = true
        }
        if filter.skipStats {
            args["skip_stats"] = .bool(true)
            hasOptionalHints = true
        }
        if let afterID = filter.ifChangedAfterID, afterID > 0 {
            args["if_changed_after_id"] = .int(afterID)
            hasOptionalHints = true
        }

        let page: RuntimeToolCallsPage
        do {
            page = try readToolCommand("tool_calls_list", args: args)
        } catch {
            // Backward compatibility: older codebridged daemons reject unknown fields.
            guard hasOptionalHints else { throw error }
            page = try readToolCommand("tool_calls_list", args: baseArgs)
        }
        try page.validate()
        return page
    }

    func toolCallDetail(callID: String) throws -> RuntimeToolCallDetailResponse {
        guard !callID.isEmpty else {
            throw RuntimeReadError.incompatible("call_id is required")
        }
        let detail: RuntimeToolCallDetailResponse = try readToolCommand("tool_call_detail", args: ["call_id": .string(callID)])
        try detail.validate(callID: callID)
        return detail
    }

    func deleteToolCalls(
        callIDs: [String] = [],
        beforeID: Int? = nil,
        callerClass: String? = nil,
        principalID: String? = nil,
        clientName: String? = nil,
        deleteAll: Bool = false
    ) throws -> RuntimeToolCallsDeleteResponse {
        var args: [String: JSONValue] = [:]
        if !callIDs.isEmpty {
            args["call_ids"] = .array(callIDs.map { .string($0) })
        }
        if let beforeID, beforeID > 0 {
            args["before_id"] = .int(beforeID)
        }
        if let callerClass, !callerClass.isEmpty {
            args["caller_class"] = .string(callerClass)
        }
        if let principalID, !principalID.isEmpty {
            args["principal_id"] = .string(principalID)
        }
        if let clientName, !clientName.isEmpty {
            args["client_name"] = .string(clientName)
        }
        if deleteAll {
            args["delete_all"] = .bool(true)
        }
        return try readToolCommand("tool_calls_delete", args: args)
    }

    func deleteRuns(
        runIDs: [String] = [],
        sessionID: String? = nil,
        deleteAll: Bool = false
    ) throws -> RuntimeRunsDeleteResponse {
        var args: [String: JSONValue] = [:]
        if !runIDs.isEmpty {
            args["run_ids"] = .array(runIDs.map { .string($0) })
        }
        if let sessionID, !sessionID.isEmpty {
            args["session_id"] = .string(sessionID)
        }
        if deleteAll {
            args["delete_all"] = .bool(true)
        }
        return try readToolCommand("runs_delete", args: args)
    }

    private func readToolCommand<T: Decodable>(_ command: String, args: [String: JSONValue]) throws -> T {
        let client = HostIPCClient(configuration: .init(
            socketPath: socketPath,
            role: HostIPCRole.app,
            capabilities: ["host", "runtime"],
            timeout: 5
        ))
        defer { client.close() }
        _ = try client.connect()
        let result = try client.runtimeCommand(command, args: .object(args))
        guard result["ok"]?.boolValue == true, let detail = result["detail"] else {
            throw RuntimeReadError.failed("Runtime tool call read refused or unsupported: \(result)")
        }
        do { return try detail.decoded(as: T.self) }
        catch { throw RuntimeReadError.incompatible(String(describing: error)) }
    }
}
