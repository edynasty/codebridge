import Foundation

public enum TrustedExecutionMode: String, Codable, CaseIterable, Sendable {
    case interactive
    case trustedUnattended = "trusted_unattended"
    case restrictedUnattended = "restricted_unattended"
}

public struct TrustedExecutionPolicy: Codable, Equatable, Sendable {
    public var policy_id: String
    public var caller_class: String
    public var principal_id: String
    public var principal_label: String
    public var mode: TrustedExecutionMode
    public var project_ids: [String]
    public var file_access: String
    public var shell_enabled: Bool
    public var shell_network: Bool
    public var agent_enabled: Bool
    public var agent_providers: [String]
    public var agent_models: [String]
    public var agent_autonomy: String
    public var agent_max_timeout_seconds: Int
    public var agent_max_concurrent: Int
    public var browser_enabled: Bool
    public var browser_ephemeral: Bool
    public var browser_sites: [String]
    public var browser_profile_ids: [String]
    public var computer_observe: Bool
    public var computer_input: Bool
    public var expires_at: String?
    public var revision: Int64
    public var created_at: String
    public var updated_at: String
    public var revoked_at: String?
    public var revoke_reason: String?
}

public struct TrustedExecutionStatus: Codable, Equatable, Sendable {
    public var state: String
    public var principal_id: String?
    public var principal_label: String?
    public var policy: TrustedExecutionPolicy?
    public var files: NativeFileTrustGrant?
    public var shell: NativeShellTrustGrant?
    public var computer: NativeComputerGrantRecord?

    public func validate() throws {
        guard ["disabled", "interactive", "trusted_unattended", "restricted_unattended"].contains(state),
              let principalID = principal_id, !principalID.isEmpty, principalID.utf8.count <= 512 else {
            throw ApprovalManagementError.invalid("Invalid trusted execution status")
        }
        if state == "disabled" {
            guard policy == nil else { throw ApprovalManagementError.invalid("Disabled trusted execution contains a policy") }
            return
        }
        guard let policy, policy.principal_id == principalID, policy.caller_class == "remote_ai",
              policy.mode.rawValue == state, !policy.policy_id.isEmpty else {
            throw ApprovalManagementError.invalid("Trusted execution policy identity mismatch")
        }
        if let files {
            try files.validate()
            guard files.principal_id == principalID, files.caller_class == policy.caller_class else {
                throw ApprovalManagementError.invalid("Trusted execution Files grant identity mismatch")
            }
        }
        if let shell {
            try shell.validate()
            guard shell.principal_id == principalID, shell.caller_class == policy.caller_class else {
                throw ApprovalManagementError.invalid("Trusted execution Shell grant identity mismatch")
            }
        }
        if let computer {
            guard computer.grant_id.hasPrefix("ncg_"), computer.principal_id == principalID, computer.can_observe,
                  !computer.displays.isEmpty, !computer.app_selectors.isEmpty else {
                throw ApprovalManagementError.invalid("Invalid trusted execution Computer grant")
            }
        }
    }
}

public struct TrustedExecutionConfiguration: Equatable, Sendable {
    public var mode: TrustedExecutionMode
    public var projectIDs: [String]
    public var fileAccess: String
    public var shellEnabled: Bool
    public var shellNetwork: Bool
    public var agentEnabled: Bool
    public var agentProviders: [String]
    public var agentModels: [String]
    public var agentAutonomy: String
    public var agentMaxTimeoutSeconds: Int
    public var agentMaxConcurrent: Int
    public var browserEnabled: Bool
    public var browserEphemeral: Bool
    public var browserSites: [String]
    public var browserProfileIDs: [String]
    public var expiresAt: Date?

    public init(mode: TrustedExecutionMode, projectIDs: [String], fileAccess: String,
                shellEnabled: Bool = false, shellNetwork: Bool = false,
                agentEnabled: Bool = true, agentProviders: [String] = ["codex"], agentModels: [String] = [],
                agentAutonomy: String = "workspace-write", agentMaxTimeoutSeconds: Int = 3600, agentMaxConcurrent: Int = 1,
                browserEnabled: Bool = false, browserEphemeral: Bool = false, browserSites: [String] = [], browserProfileIDs: [String] = [],
                expiresAt: Date? = nil) {
        self.mode = mode; self.projectIDs = projectIDs; self.fileAccess = fileAccess
        self.shellEnabled = shellEnabled; self.shellNetwork = shellNetwork
        self.agentEnabled = agentEnabled; self.agentProviders = agentProviders; self.agentModels = agentModels
        self.agentAutonomy = agentAutonomy; self.agentMaxTimeoutSeconds = agentMaxTimeoutSeconds; self.agentMaxConcurrent = agentMaxConcurrent
        self.browserEnabled = browserEnabled; self.browserEphemeral = browserEphemeral; self.browserSites = browserSites; self.browserProfileIDs = browserProfileIDs
        self.expiresAt = expiresAt
    }
}

public struct TrustedExecutionClient {
    public var socketPath: String
    public init(socketPath: String = HostIPCPaths.socketPath) { self.socketPath = socketPath }

    public func status() throws -> TrustedExecutionStatus {
        try command("trusted_execution_status", args: ["caller_class": .string("remote_ai")])
    }

    public func apply(_ config: TrustedExecutionConfiguration) throws -> TrustedExecutionStatus {
        var args: [String: JSONValue] = [
            "caller_class": .string("remote_ai"), "mode": .string(config.mode.rawValue),
            "project_ids": .array(config.projectIDs.map(JSONValue.string)), "file_access": .string(config.fileAccess),
            "shell_enabled": .bool(config.shellEnabled), "shell_network": .bool(config.shellNetwork),
            "agent_enabled": .bool(config.agentEnabled), "agent_providers": .array(config.agentProviders.map(JSONValue.string)),
            "agent_models": .array(config.agentModels.map(JSONValue.string)), "agent_autonomy": .string(config.agentAutonomy),
            "agent_max_timeout_seconds": .int(config.agentMaxTimeoutSeconds), "agent_max_concurrent": .int(config.agentMaxConcurrent),
            "browser_enabled": .bool(config.browserEnabled), "browser_ephemeral": .bool(config.browserEphemeral),
            "browser_sites": .array(config.browserSites.map(JSONValue.string)), "browser_profile_ids": .array(config.browserProfileIDs.map(JSONValue.string)),
            "confirm_trusted_execution": .bool(true),
        ]
        if let expiry = config.expiresAt { args["expires_at"] = .string(ISO8601DateFormatter().string(from: expiry)) }
        return try command("trusted_execution_apply", args: args)
    }

    public func revoke() throws -> TrustedExecutionStatus {
        try command("trusted_execution_revoke", args: ["caller_class": .string("remote_ai")])
    }

    private func command(_ name: String, args: [String: JSONValue]) throws -> TrustedExecutionStatus {
        let client = HostIPCClient(configuration: .init(socketPath: socketPath, role: HostIPCRole.app,
                                                       capabilities: ["host", "runtime"], timeout: 30))
        defer { client.close() }
        _ = try client.connect()
        let response = try client.runtimeCommand(name, args: .object(args))
        guard response["command"]?.stringValue == name, response["ok"]?.boolValue == true,
              let detail = response["detail"] else {
            throw ApprovalManagementError.invalid("Signed owner trusted execution command was not confirmed")
        }
        let result = try detail.decoded(as: TrustedExecutionStatus.self)
        try result.validate()
        return result
    }
}
