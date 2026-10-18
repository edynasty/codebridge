import Foundation

public struct ProjectRootRecord: Codable, Equatable, Sendable {
    public var path: String
    public var writable: Bool
    public var available: Bool
}

public struct ProjectRecord: Codable, Equatable, Sendable {
    public var project_id: String
    public var name: String
    public var status: String
    public var roots: [ProjectRootRecord]
    public var updated_at: String

    public func validate() throws {
        guard project_id.hasPrefix("prj_"), project_id.utf8.count <= 256,
              !name.isEmpty, name.utf8.count <= 128,
              ["active", "archived"].contains(status), !roots.isEmpty, roots.count <= 8,
              roots.allSatisfy({ $0.path.hasPrefix("/") && $0.path.utf8.count <= 4096 }) else {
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

public struct ProjectManagementClient {
    public var socketPath: String
    public init(socketPath: String = HostIPCPaths.socketPath) { self.socketPath = socketPath }

    public func projects(includeArchived: Bool = true) throws -> [ProjectRecord] {
        let detail = try command("project_list", args: ["include_archived": .bool(includeArchived)])
        let records = try detail.decoded(as: [ProjectRecord].self)
        try records.forEach { try $0.validate() }
        return records
    }

    public func add(root: String, name: String, writable: Bool = true) throws -> ProjectRecord {
        let detail = try command("project_register", args: [
            "name": .string(name),
            "roots": .array([.object(["path": .string(root), "writable": .bool(writable)])]),
        ])
        guard let id = detail["project_id"]?.stringValue else {
            throw ApprovalManagementError.invalid("Project registration was not confirmed")
        }
        return try project(id: id)
    }

    public func project(id: String) throws -> ProjectRecord {
        let record = try command("project_get", args: ["project_id": .string(id)]).decoded(as: ProjectRecord.self)
        try record.validate()
        return record
    }

    public func rename(id: String, name: String) throws -> ProjectRecord {
        let record = try command("project_update", args: ["project_id": .string(id), "name": .string(name)]).decoded(as: ProjectRecord.self)
        try record.validate()
        return record
    }

    public func archiveProject(id: String) throws -> ProjectRecord {
        let record = try command("project_archive", args: ["project_id": .string(id)]).decoded(as: ProjectRecord.self)
        try record.validate()
        return record
    }

    public func sessions(projectID: String, includeArchived: Bool = true) throws -> [ProjectSessionRecord] {
        let detail = try command("session_list", args: ["project_id": .string(projectID), "include_archived": .bool(includeArchived)])
        let records = try detail.decoded(as: [ProjectSessionRecord].self)
        try records.forEach { try $0.validate() }
        return records
    }

    public func openSession(projectID: String, title: String) throws -> ProjectSessionRecord {
        let detail = try command("session_open", args: [
            "project_id": .string(projectID), "title": .string(title), "caller_class": .string("remote_ai"),
        ])
        guard let id = detail["session_id"]?.stringValue else {
            throw ApprovalManagementError.invalid("Session creation was not confirmed")
        }
        return try sessions(projectID: projectID, includeArchived: true).first(where: { $0.session_id == id })
            .unwrap(or: ApprovalManagementError.invalid("Created Session could not be read"))
    }

    public func archiveSession(id: String) throws -> ProjectSessionRecord {
        let record = try command("session_archive", args: ["session_id": .string(id)]).decoded(as: ProjectSessionRecord.self)
        try record.validate()
        return record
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
