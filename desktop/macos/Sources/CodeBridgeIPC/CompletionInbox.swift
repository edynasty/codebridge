import Foundation

public struct CompletionEvent: Codable, Equatable, Sendable {
    public let notification_id: String
    public let pos: Int
    public let run_id: String
    public let session_id: String
    public let project_id: String
    public let status: String
    public let at: String

    public func validate() throws {
        let prefix = "run:\(run_id):"
        guard !run_id.isEmpty, !session_id.isEmpty, pos > 0,
              ["completed", "failed", "cancelled", "timeout", "interrupted"].contains(status),
              ApprovalDisplay.date(at) != nil, notification_id.hasPrefix(prefix),
              let seq = Int(notification_id.dropFirst(prefix.count)), seq > 0,
              notification_id == prefix + String(seq) else {
            throw RuntimeReadError.incompatible("invalid completion metadata")
        }
    }
}

public struct CompletionPage: Codable, Equatable, Sendable {
    public let runtime_view_version: Int
    public let store_id: String
    public let server_time: String
    public let head_pos: Int
    public let next_pos: Int
    public let has_more: Bool
    public let events: [CompletionEvent]

    public func validate(storeID: String?, after: Int?) throws {
        guard runtime_view_version == 1, !store_id.isEmpty, ApprovalDisplay.date(server_time) != nil,
              head_pos >= 0, next_pos >= 0, next_pos <= head_pos, events.count <= 200,
              storeID == nil || storeID == store_id,
              after == nil ? (events.isEmpty && next_pos == head_pos && !has_more) :
                (after! >= 0 && next_pos >= after! && events.allSatisfy { $0.pos > after! && $0.pos <= next_pos }),
              !has_more || (next_pos < head_pos && next_pos > (after ?? -1)),
              has_more || next_pos == head_pos,
              events.map(\.pos) == events.map(\.pos).sorted(),
              Set(events.map(\.pos)).count == events.count,
              Set(events.map(\.notification_id)).count == events.count,
              Set(events.map(\.run_id)).count == events.count else {
            throw RuntimeReadError.incompatible("completion store/cursor mismatch or malformed page")
        }
        try events.forEach { try $0.validate() }
    }
}

public struct CompletionReadClient {
    public let socketPath: String
    public init(socketPath: String = HostIPCPaths.socketPath) { self.socketPath = socketPath }

    public func read(storeID: String?, after: Int?) throws -> CompletionPage {
        let client = HostIPCClient(configuration: .init(socketPath: socketPath, role: HostIPCRole.app,
                                                       capabilities: ["host", "runtime"], timeout: 5))
        defer { client.close() }
        _ = try client.connect()
        var args: [String: JSONValue] = ["limit": .int(200)]
        if let after { args["after_pos"] = .int(after) }
        if let storeID { args["store_id"] = .string(storeID) }
        let result = try client.runtimeCommand("completion_events", args: .object(args))
        guard result["ok"]?.boolValue == true, let detail = result["detail"] else {
            throw RuntimeReadError.failed("Completion replay refused or unsupported")
        }
        return try Self.decode(detail, storeID: storeID, after: after)
    }

    public static func decode(_ detail: JSONValue, storeID: String?, after: Int?) throws -> CompletionPage {
        guard case .object(let object) = detail,
              Set(object.keys) == Set(["runtime_view_version", "store_id", "server_time", "head_pos", "next_pos", "has_more", "events"]),
              case .array(let events) = object["events"], events.allSatisfy({ value in
                  guard case .object(let row) = value else { return false }
                  return Set(row.keys) == Set(["notification_id", "pos", "run_id", "session_id", "project_id", "status", "at"])
              }) else { throw RuntimeReadError.incompatible("unexpected completion fields") }
        let page = try detail.decoded(as: CompletionPage.self)
        try page.validate(storeID: storeID, after: after)
        return page
    }
}

/// A single atomic snapshot: never persist an acknowledgement separately from its inbox.
public struct CompletionInbox: Codable, Equatable, Sendable {
    public let socketPath: String
    public private(set) var storeID: String
    public private(set) var cursor: Int
    public private(set) var events: [CompletionEvent]

    public init(socketPath: String, baseline: CompletionPage) throws {
        try baseline.validate(storeID: nil, after: nil)
        self.socketPath = socketPath; storeID = baseline.store_id
        cursor = baseline.next_pos; events = []
    }

    public func validate(socket: String) throws {
        guard socketPath == socket, !storeID.isEmpty, cursor >= 0, events.count <= 100,
              Set(events.map(\.notification_id)).count == events.count,
              Set(events.map(\.run_id)).count == events.count,
              events.allSatisfy({ $0.pos <= cursor }),
              events.map(\.pos) == events.map(\.pos).sorted() else {
            throw RuntimeReadError.incompatible("invalid retained completion inbox or socket identity")
        }
        try events.forEach { try $0.validate() }
    }

    public mutating func apply(_ page: CompletionPage) throws -> [CompletionEvent] {
        try page.validate(storeID: storeID, after: cursor)
        let fresh = page.events.filter { event in
            !events.contains { $0.notification_id == event.notification_id || $0.run_id == event.run_id }
        }
        events = Array((events + fresh).suffix(100)); cursor = page.next_pos
        return fresh
    }
}

public struct CompletionInboxFile {
    public let url: URL
    public init(url: URL) { self.url = url }
    public func load(socket: String) throws -> CompletionInbox? {
        guard FileManager.default.fileExists(atPath: url.path) else { return nil }
        let inbox = try JSONDecoder().decode(CompletionInbox.self, from: Data(contentsOf: url))
        try inbox.validate(socket: socket)
        return inbox
    }
    public func save(_ inbox: CompletionInbox) throws {
        try inbox.validate(socket: inbox.socketPath)
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        try JSONEncoder().encode(inbox).write(to: url, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
    }
}
