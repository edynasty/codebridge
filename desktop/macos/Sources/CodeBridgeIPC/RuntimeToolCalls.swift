import Foundation

public struct RuntimeToolCallSummary: Codable, Equatable, Identifiable, Sendable {
    public var id: Int
    public var call_id: String
    public var at: String
    public var caller_class: String
    public var client_name: String?
    public var tool_name: String
    public var target_summary: String?
    public var status: String
    public var error_category: String?
    public var duration_ms: Int
    public var args_preview: String?
    public var result_preview: String?

    public init(
        id: Int,
        call_id: String,
        at: String,
        caller_class: String,
        client_name: String? = nil,
        tool_name: String,
        target_summary: String? = nil,
        status: String,
        error_category: String? = nil,
        duration_ms: Int,
        args_preview: String? = nil,
        result_preview: String? = nil
    ) {
        self.id = id
        self.call_id = call_id
        self.at = at
        self.caller_class = caller_class
        self.client_name = client_name
        self.tool_name = tool_name
        self.target_summary = target_summary
        self.status = status
        self.error_category = error_category
        self.duration_ms = duration_ms
        self.args_preview = args_preview
        self.result_preview = result_preview
    }
}

public struct RuntimeToolCallDetail: Codable, Equatable, Identifiable, Sendable {
    public var id: Int
    public var call_id: String
    public var at: String
    public var caller_class: String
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

    public init(
        id: Int,
        call_id: String,
        at: String,
        caller_class: String,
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
        error_message: String? = nil
    ) {
        self.id = id
        self.call_id = call_id
        self.at = at
        self.caller_class = caller_class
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

    public init(
        total_count: Int = 0,
        ok_count: Int = 0,
        error_count: Int = 0,
        approval_count: Int = 0,
        denied_count: Int = 0,
        avg_duration_ms: Int = 0,
        distinct_tools: [String] = []
    ) {
        self.total_count = total_count
        self.ok_count = ok_count
        self.error_count = error_count
        self.approval_count = approval_count
        self.denied_count = denied_count
        self.avg_duration_ms = avg_duration_ms
        self.distinct_tools = distinct_tools
    }
}

public struct RuntimeToolCallsPage: Codable, Equatable, Sendable {
    public var runtime_view_version: Int
    public var server_time: String
    public var calls: [RuntimeToolCallSummary]
    public var stats: RuntimeToolCallStats
    public var has_more: Bool
    public var next_cursor: Int

    public init(
        runtime_view_version: Int = 1,
        server_time: String,
        calls: [RuntimeToolCallSummary],
        stats: RuntimeToolCallStats = RuntimeToolCallStats(),
        has_more: Bool = false,
        next_cursor: Int = 0
    ) {
        self.runtime_view_version = runtime_view_version
        self.server_time = server_time
        self.calls = calls
        self.stats = stats
        self.has_more = has_more
        self.next_cursor = next_cursor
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

public struct RuntimeToolCallsFilter: Equatable, Sendable {
    public var toolName: String?
    public var status: String?
    public var callerClass: String?
    public var query: String?

    public init(toolName: String? = nil, status: String? = nil, callerClass: String? = nil, query: String? = nil) {
        self.toolName = toolName
        self.status = status
        self.callerClass = callerClass
        self.query = query
    }
}

public extension RuntimeReadClient {
    func toolCalls(filter: RuntimeToolCallsFilter = RuntimeToolCallsFilter(), beforeID: Int? = nil, limit: Int = 50) throws -> RuntimeToolCallsPage {
        var args: [String: JSONValue] = ["limit": .int(limit)]
        if let toolName = filter.toolName, !toolName.isEmpty { args["tool_name"] = .string(toolName) }
        if let status = filter.status, !status.isEmpty { args["status"] = .string(status) }
        if let caller = filter.callerClass, !caller.isEmpty { args["caller_class"] = .string(caller) }
        if let query = filter.query, !query.isEmpty { args["query"] = .string(query) }
        if let beforeID, beforeID > 0 { args["before_id"] = .int(beforeID) }
        let page: RuntimeToolCallsPage = try readToolCommand("tool_calls_list", args: args)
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
