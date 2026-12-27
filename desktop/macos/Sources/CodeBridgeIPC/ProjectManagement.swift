import Foundation

private func isValidAbsoluteProjectPath(_ path: String) -> Bool {
    guard !path.isEmpty, path.utf8.count <= 4096 else { return false }
    if path.hasPrefix("/") || path.hasPrefix("\\\\") { return true }
    let chars = Array(path)
    if chars.count >= 3, chars[0].isLetter, chars[1] == ":", (chars[2] == "\\" || chars[2] == "/") {
        return true
    }
    return false
}

public struct ProjectRootRecord: Codable, Equatable, Sendable {
    public var path: String
    public var writable: Bool
    public var available: Bool

    public init(path: String, writable: Bool, available: Bool) {
        self.path = path
        self.writable = writable
        self.available = available
    }
}

public struct ProjectRecord: Codable, Equatable, Sendable {
    public var project_id: String
    public var name: String
    public var status: String
    public var roots: [ProjectRootRecord]
    public var updated_at: String
    public var host_id: String?

    public var stableKey: String {
        "\(host_id ?? "")|\(project_id)"
    }

    public init(project_id: String, name: String, status: String, roots: [ProjectRootRecord], updated_at: String, host_id: String? = nil) {
        self.project_id = project_id
        self.name = name
        self.status = status
        self.roots = roots
        self.updated_at = updated_at
        self.host_id = host_id
    }

    public func validate() throws {
        guard project_id.hasPrefix("prj_"), project_id.utf8.count <= 256,
              !name.isEmpty, name.utf8.count <= 128,
              ["active", "archived"].contains(status), !roots.isEmpty, roots.count <= 8,
              roots.allSatisfy({ isValidAbsoluteProjectPath($0.path) }) else {
            throw ApprovalManagementError.invalid("Invalid Project record")
        }
    }
}

public struct ProjectSessionRecord: Codable, Equatable, Sendable {
    public var session_id: String
    public var project_id: String
    public var title: String
    public var caller_class: String
    public var status: String
    public var updated_at: String
    public var host_id: String?

    public init(session_id: String, project_id: String, title: String, caller_class: String, status: String, updated_at: String, host_id: String? = nil) {
        self.session_id = session_id
        self.project_id = project_id
        self.title = title
        self.caller_class = caller_class
        self.status = status
        self.updated_at = updated_at
        self.host_id = host_id
    }

    public func validate() throws {
        guard session_id.hasPrefix("ses_"), project_id.hasPrefix("prj_"),
              session_id.utf8.count <= 256, project_id.utf8.count <= 256,
              title.utf8.count <= 128,
              ["local_ui", "local_mcp", "remote_ai", "agent_internal"].contains(caller_class),
              ["open", "archived"].contains(status) else {
            throw ApprovalManagementError.invalid("Invalid Session record")
        }
    }
}

public struct DirectoryBrowseRoot: Codable, Equatable, Sendable, Identifiable {
    public var label: String
    public var path: String
    public var kind: String

    public var id: String { "\(kind)|\(path)" }

    public init(label: String, path: String, kind: String) {
        self.label = label
        self.path = path
        self.kind = kind
    }
}

public struct DirectoryBrowseEntry: Codable, Equatable, Sendable, Identifiable {
    public var name: String
    public var path: String

    public var id: String { path }

    public init(name: String, path: String) {
        self.name = name
        self.path = path
    }
}

public struct DirectoryBrowseResult: Codable, Equatable, Sendable {
    public var host_id: String?
    public var path: String
    public var parent: String?
    public var roots: [DirectoryBrowseRoot]
    public var entries: [DirectoryBrowseEntry]
    public var truncated: Bool

    public init(
        host_id: String? = nil,
        path: String,
        parent: String? = nil,
        roots: [DirectoryBrowseRoot] = [],
        entries: [DirectoryBrowseEntry] = [],
        truncated: Bool = false
    ) {
        self.host_id = host_id
        self.path = path
        self.parent = parent
        self.roots = roots
        self.entries = entries
        self.truncated = truncated
    }

    enum CodingKeys: String, CodingKey {
        case host_id, path, parent, roots, entries, truncated
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.host_id = try c.decodeIfPresent(String.self, forKey: .host_id)
        self.path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        self.parent = try c.decodeIfPresent(String.self, forKey: .parent)
        self.roots = try c.decodeIfPresent([DirectoryBrowseRoot].self, forKey: .roots) ?? []
        self.entries = try c.decodeIfPresent([DirectoryBrowseEntry].self, forKey: .entries) ?? []
        self.truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated) ?? false
    }
}

public struct ProjectManagementClient {
    public var socketPath: String
    public init(socketPath: String = HostIPCPaths.socketPath) { self.socketPath = socketPath }

    private static func applyingHostID(_ hostID: String?, to args: [String: JSONValue]) -> [String: JSONValue] {
        var next = args
        if let trimmed = hostID?.trimmingCharacters(in: .whitespacesAndNewlines), !trimmed.isEmpty {
            next["host_id"] = .string(trimmed)
        }
        return next
    }

    public func projects(includeArchived: Bool = true, hostID: String? = nil) throws -> [ProjectRecord] {
        let args = Self.applyingHostID(hostID, to: ["include_archived": .bool(includeArchived)])
        let detail = try command("project_list", args: args)
        let records = try detail.decoded(as: [ProjectRecord].self)
        try records.forEach { try $0.validate() }
        return records
    }

    public func add(root: String, name: String, writable: Bool = true, hostID: String? = nil) throws -> ProjectRecord {
        let args = Self.applyingHostID(hostID, to: [
            "name": .string(name),
            "roots": .array([.object(["path": .string(root), "writable": .bool(writable)])]),
        ])
        let detail = try command("project_register", args: args)
        guard let id = detail["project_id"]?.stringValue else {
            throw ApprovalManagementError.invalid("Project registration was not confirmed")
        }
        let targetHost = detail["host_id"]?.stringValue ?? hostID
        return try project(id: id, hostID: targetHost)
    }

    public func project(id: String, hostID: String? = nil) throws -> ProjectRecord {
        let args = Self.applyingHostID(hostID, to: ["project_id": .string(id)])
        let record = try command("project_get", args: args).decoded(as: ProjectRecord.self)
        try record.validate()
        return record
    }

    public func rename(id: String, name: String, hostID: String? = nil) throws -> ProjectRecord {
        let args = Self.applyingHostID(hostID, to: ["project_id": .string(id), "name": .string(name)])
        let record = try command("project_update", args: args).decoded(as: ProjectRecord.self)
        try record.validate()
        return record
    }

    public func archiveProject(id: String, hostID: String? = nil) throws -> ProjectRecord {
        let args = Self.applyingHostID(hostID, to: ["project_id": .string(id)])
        let record = try command("project_archive", args: args).decoded(as: ProjectRecord.self)
        try record.validate()
        return record
    }

    public func sessions(projectID: String, includeArchived: Bool = true, hostID: String? = nil) throws -> [ProjectSessionRecord] {
        let args = Self.applyingHostID(hostID, to: ["project_id": .string(projectID), "include_archived": .bool(includeArchived)])
        let detail = try command("session_list", args: args)
        let records = try detail.decoded(as: [ProjectSessionRecord].self)
        try records.forEach { try $0.validate() }
        return records
    }

    public func openSession(projectID: String, title: String, hostID: String? = nil) throws -> ProjectSessionRecord {
        let args = Self.applyingHostID(hostID, to: [
            "project_id": .string(projectID), "title": .string(title), "caller_class": .string("remote_ai"),
        ])
        let detail = try command("session_open", args: args)
        guard let id = detail["session_id"]?.stringValue else {
            throw ApprovalManagementError.invalid("Session creation was not confirmed")
        }
        let targetHost = detail["host_id"]?.stringValue ?? hostID
        return try sessions(projectID: projectID, includeArchived: true, hostID: targetHost).first(where: { $0.session_id == id })
            .unwrap(or: ApprovalManagementError.invalid("Created Session could not be read"))
    }

    public func archiveSession(id: String, hostID: String? = nil) throws -> ProjectSessionRecord {
        let args = Self.applyingHostID(hostID, to: ["session_id": .string(id)])
        let record = try command("session_archive", args: args).decoded(as: ProjectSessionRecord.self)
        try record.validate()
        return record
    }

    public func browseDirectories(path: String? = nil, hostID: String? = nil, showHidden: Bool = false) throws -> DirectoryBrowseResult {
        var base: [String: JSONValue] = ["show_hidden": .bool(showHidden)]
        if let trimmedPath = path?.trimmingCharacters(in: .whitespacesAndNewlines), !trimmedPath.isEmpty {
            base["path"] = .string(trimmedPath)
        }
        let args = Self.applyingHostID(hostID, to: base)
        return try command("fs_browse", args: args).decoded(as: DirectoryBrowseResult.self)
    }

    private func command(_ name: String, args: [String: JSONValue]) throws -> JSONValue {
        let client = HostIPCClient(configuration: .init(socketPath: socketPath, role: HostIPCRole.app,
                                                       capabilities: ["host", "runtime"], timeout: 30))
        defer { client.close() }
        _ = try client.connect()
        let response = try client.runtimeCommand(name, args: .object(args))
        guard response["command"]?.stringValue == name, response["ok"]?.boolValue == true,
              let detail = response["detail"] else {
            throw ApprovalManagementError.invalid("Signed owner Project command was not confirmed")
        }
        return detail
    }
}

private extension Optional {
    func unwrap(or error: Error) throws -> Wrapped {
        guard let self else { throw error }
        return self
    }
}
