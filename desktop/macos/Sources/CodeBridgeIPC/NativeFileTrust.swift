import Foundation

public struct NativeFileTrustGrant: Codable, Equatable, Sendable {
    public var grant_id: String
    public var caller_class: String
    public var principal_id: String
    public var principal_label: String
    public var roots: [String]
    public var actions: [String]
    public var broad: Bool
    public var created_at: String
    public var revoked_at: String?
    public var revoke_reason: String?

    private static let zeroTime = "0001-01-01T00:00:00Z"
    public var live: Bool { revoked_at == nil || revoked_at == Self.zeroTime }

    public func validate() throws {
        let allowed = Set(["read", "list", "write", "edit"])
        guard grant_id.hasPrefix("nfg_"), ["remote_ai", "local_mcp"].contains(caller_class),
              !principal_id.isEmpty, principal_id.utf8.count <= 512,
              (1...64).contains(roots.count), roots.allSatisfy({ $0.hasPrefix("/") && $0.utf8.count <= 4096 }),
              !actions.isEmpty, Set(actions).isSubset(of: allowed),
              ApprovalDisplay.date(created_at) != nil,
              revoked_at.map({ $0 == Self.zeroTime || ApprovalDisplay.date($0) != nil }) ?? true else {
            throw ApprovalManagementError.invalid("Invalid Native Files trust record")
        }
    }
}

public struct NativeFileTrustStatus: Codable, Equatable, Sendable {
    public var principal_id: String?
    public var principal_label: String?
    public var grants: [NativeFileTrustGrant]
    public func validate() throws { try grants.forEach { try $0.validate() } }
}

/// Signed owner controls. Identity is selected from authenticated daemon
/// configuration; the App supplies only caller class and scope.
public struct NativeFileTrustClient {
    public var socketPath: String
    public init(socketPath: String = HostIPCPaths.socketPath) { self.socketPath = socketPath }

    public func status(callerClass: String = "remote_ai", principalID: String? = nil) throws -> NativeFileTrustStatus {
        var args: [String: JSONValue] = ["caller_class": .string(callerClass)]
        if let principalID, !principalID.isEmpty { args["principal_id"] = .string(principalID) }
        let result: NativeFileTrustStatus = try command("native_files_trust_status", args: args)
        try result.validate(); return result
    }

    public func grant(callerClass: String = "remote_ai", principalID: String? = nil, roots: [String], actions: [String], confirmBroad: Bool) throws -> NativeFileTrustGrant {
        var args: [String: JSONValue] = [
            "caller_class": .string(callerClass), "roots": .array(roots.map { .string($0) }),
            "actions": .array(actions.map { .string($0) }), "confirm_broad": .bool(confirmBroad)]
        if let principalID, !principalID.isEmpty { args["principal_id"] = .string(principalID) }
        let result: NativeFileTrustGrant = try command("native_files_trust_grant", args: args)
        try result.validate(); return result
    }

    public func revoke(grantID: String) throws -> NativeFileTrustGrant {
        let result: NativeFileTrustGrant = try command("native_files_trust_revoke", args: ["grant_id": .string(grantID)])
        try result.validate(); return result
    }

    private func command<T: Decodable>(_ name: String, args: [String: JSONValue]) throws -> T {
        let client = HostIPCClient(configuration: .init(socketPath: socketPath, role: HostIPCRole.app,
                                                       capabilities: ["host", "runtime"], timeout: 30))
        defer { client.close() }
        _ = try client.connect()
        let response = try client.runtimeCommand(name, args: .object(args))
        guard response["command"]?.stringValue == name, response["ok"]?.boolValue == true,
              let detail = response["detail"] else {
            throw ApprovalManagementError.invalid("Signed owner trust command was not confirmed")
        }
        return try detail.decoded(as: T.self)
    }
}
