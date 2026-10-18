import Foundation

public enum NativeDevelopmentAccessState: String, Codable, Sendable {
    case disabled
    case enabled
    case partial
}

public struct NativeDevelopmentAccessStatus: Codable, Equatable, Sendable {
    public var state: NativeDevelopmentAccessState
    public var principal_id: String?
    public var principal_label: String?
    public var files: NativeFileTrustGrant?
    public var shell: NativeShellTrustGrant?

    public func validate() throws {
        guard let principalID = principal_id, !principalID.isEmpty, principalID.utf8.count <= 512 else {
            throw ApprovalManagementError.invalid("Invalid development access principal")
        }
        try files?.validate()
        try shell?.validate()
        switch state {
        case .disabled:
            guard files == nil, shell == nil else { throw ApprovalManagementError.invalid("Disabled development access contains live grants") }
        case .enabled:
            guard let files, let shell,
                  files.live, shell.live, files.broad,
                  files.roots == ["/"], Set(files.actions) == Set(["read", "list", "write", "edit"]),
                  files.caller_class == "remote_ai", shell.caller_class == "remote_ai",
                  files.principal_id == principalID, shell.principal_id == principalID else {
                throw ApprovalManagementError.invalid("Full development access is incomplete")
            }
        case .partial:
            guard files != nil || shell != nil else { throw ApprovalManagementError.invalid("Partial development access is empty") }
        }
    }
}

/// Atomic signed-owner control for the default broad development delegation.
/// Advanced file-only and shell-only clients remain separate.
public struct NativeDevelopmentAccessClient {
    public var socketPath: String
    public init(socketPath: String = HostIPCPaths.socketPath) { self.socketPath = socketPath }

    public func status() throws -> NativeDevelopmentAccessStatus {
        try command("native_development_access_status", args: ["caller_class": .string("remote_ai")])
    }

    public func grant(confirm: Bool) throws -> NativeDevelopmentAccessStatus {
        try command("native_development_access_grant", args: [
            "caller_class": .string("remote_ai"),
            "confirm_full_development_access": .bool(confirm),
        ])
    }

    public func revoke() throws -> NativeDevelopmentAccessStatus {
        try command("native_development_access_revoke", args: ["caller_class": .string("remote_ai")])
    }

    private func command(_ name: String, args: [String: JSONValue]) throws -> NativeDevelopmentAccessStatus {
        let client = HostIPCClient(configuration: .init(socketPath: socketPath, role: HostIPCRole.app,
                                                       capabilities: ["host", "runtime"], timeout: 30))
        defer { client.close() }
        _ = try client.connect()
        let response = try client.runtimeCommand(name, args: .object(args))
        guard response["command"]?.stringValue == name, response["ok"]?.boolValue == true,
              let detail = response["detail"] else {
            throw ApprovalManagementError.invalid("Signed owner development access command was not confirmed")
        }
        let result = try detail.decoded(as: NativeDevelopmentAccessStatus.self)
        try result.validate()
        return result
    }
}
