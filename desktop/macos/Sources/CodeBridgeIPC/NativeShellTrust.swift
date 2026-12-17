import Foundation

public struct NativeShellTrustGrant: Codable, Equatable, Sendable {
    public var grant_id: String
    public var caller_class: String
    public var principal_id: String
    public var principal_label: String
    public var scope: String
    public var roots: [String]?
    public var allow_network: Bool?
    public var created_at: String
    public var revoked_at: String?
    public var revoke_reason: String?

    private static let zeroTime = "0001-01-01T00:00:00Z"
    public var live: Bool { revoked_at == nil || revoked_at == Self.zeroTime }

    public func validate() throws {
        let scopeValid = scope == "macos_user_identity" || (scope == "project" && !(roots ?? []).isEmpty)
        guard grant_id.hasPrefix("nsg_"), ["remote_ai", "local_mcp"].contains(caller_class),
              !principal_id.isEmpty, principal_id.utf8.count <= 512, scopeValid,
              ApprovalDisplay.date(created_at) != nil,
              revoked_at.map({ $0 == Self.zeroTime || ApprovalDisplay.date($0) != nil }) ?? true else {
            throw ApprovalManagementError.invalid("Invalid native shell trust record")
        }
    }
}

public struct NativeShellTrustStatus: Codable, Equatable, Sendable {
    public var principal_id: String?
    public var principal_label: String?
    public var scope: String
    public var grants: [NativeShellTrustGrant]

    public func validate() throws {
        guard scope == "macos_user_identity" else {
            throw ApprovalManagementError.invalid("Invalid native shell scope")
        }
        try grants.forEach { try $0.validate() }
    }
}

/// Signed-owner controls for broad native shell authority. The App never sends
/// a command and the model cannot call these Host IPC methods.
public struct NativeShellTrustClient {
    public var socketPath: String
    public init(socketPath: String = HostIPCPaths.socketPath) { self.socketPath = socketPath }

    public func status(callerClass: String = "remote_ai", principalID: String? = nil) throws -> NativeShellTrustStatus {
        var args: [String: JSONValue] = ["caller_class": .string(callerClass)]
        if let principalID, !principalID.isEmpty { args["principal_id"] = .string(principalID) }
        let result: NativeShellTrustStatus = try command("native_shell_trust_status", args: args)
        try result.validate()
        return result
    }

    public func grant(callerClass: String = "remote_ai", principalID: String? = nil, confirmFullUserShell: Bool) throws -> NativeShellTrustGrant {
        var args: [String: JSONValue] = [
            "caller_class": .string(callerClass),
            "confirm_full_user_shell": .bool(confirmFullUserShell),
        ]
        if let principalID, !principalID.isEmpty { args["principal_id"] = .string(principalID) }
        let result: NativeShellTrustGrant = try command("native_shell_trust_grant", args: args)
        try result.validate()
        return result
    }

    public func revoke(grantID: String) throws -> NativeShellTrustGrant {
        let result: NativeShellTrustGrant = try command("native_shell_trust_revoke", args: ["grant_id": .string(grantID)])
        try result.validate()
        return result
    }

    private func command<T: Decodable>(_ name: String, args: [String: JSONValue]) throws -> T {
        let client = HostIPCClient(configuration: .init(socketPath: socketPath, role: HostIPCRole.app,
                                                       capabilities: ["host", "runtime"], timeout: 30))
        defer { client.close() }
        _ = try client.connect()
        let response = try client.runtimeCommand(name, args: .object(args))
        guard response["command"]?.stringValue == name, response["ok"]?.boolValue == true,
              let detail = response["detail"] else {
            throw ApprovalManagementError.invalid("Signed owner shell command was not confirmed")
        }
        return try detail.decoded(as: T.self)
    }
}
