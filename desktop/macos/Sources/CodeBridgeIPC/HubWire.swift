import Foundation

/// Secret-free read model for this PC's Universal Remote MCP Hub link (`hub.status`).
public struct HubLinkStatusResult: Codable, Equatable, Sendable {
    public var configured: Bool
    public var connected: Bool
    public var state: String
    public var hub_url: String?
    public var hub_id: String?
    public var hub_name: String?
    public var principal_id: String?
    public var host_id: String?
    public var host_name: String?
    public var allow_computer: Bool
    public var restarts: Int
    public var last_error: String?
    public var source: String

    public init(
        configured: Bool = false,
        connected: Bool = false,
        state: String = "not_configured",
        hubURL: String? = nil,
        hubID: String? = nil,
        hubName: String? = nil,
        principalID: String? = nil,
        hostID: String? = nil,
        hostName: String? = nil,
        allowComputer: Bool = false,
        restarts: Int = 0,
        lastError: String? = nil,
        source: String = "none"
    ) {
        self.configured = configured
        self.connected = connected
        self.state = state
        self.hub_url = hubURL
        self.hub_id = hubID
        self.hub_name = hubName
        self.principal_id = principalID
        self.host_id = hostID
        self.host_name = hostName
        self.allow_computer = allowComputer
        self.restarts = restarts
        self.last_error = lastError
        self.source = source
    }
}

/// Request payload for `hub.configure`.
public struct HubLinkConfigureParams: Codable, Equatable, Sendable {
    public var hub_url: String
    public var enrollment_code: String?
    public var host_id: String?
    public var host_name: String?
    public var allow_computer: Bool?
    public var tls_ca_file: String?

    public init(
        hubURL: String,
        enrollmentCode: String? = nil,
        hostID: String? = nil,
        hostName: String? = nil,
        allowComputer: Bool? = nil,
        tlsCAFile: String? = nil
    ) {
        self.hub_url = hubURL
        self.enrollment_code = enrollmentCode
        self.host_id = hostID
        self.host_name = hostName
        self.allow_computer = allowComputer
        self.tls_ca_file = tlsCAFile
    }
}

/// Secret-free read model for the built-in Embedded HTTP MCP Hub (`hub.embedded_status`).
public struct EmbeddedHubStatusResult: Codable, Equatable, Sendable {
    public var enabled: Bool
    public var running: Bool
    public var listen_addr: String?
    public var effective_addr: String?
    public var public_url: String?
    public var auth_mode: String?
    public var accept_peers: Bool
    public var stateless: Bool
    public var allow_computer: Bool
    public var local_hub_id: String?
    public var principal_id: String?
    public var host_id: String?
    public var active_sessions: Int
    public var has_local_token: Bool
    public var local_token_id: String?
    public var active_token_count: Int
    public var source: String
    public var last_error: String?

    public init(
        enabled: Bool = false,
        running: Bool = false,
        listenAddr: String? = nil,
        effectiveAddr: String? = nil,
        publicURL: String? = nil,
        authMode: String? = "bearer",
        acceptPeers: Bool = false,
        stateless: Bool = false,
        allowComputer: Bool = false,
        localHubID: String? = nil,
        principalID: String? = nil,
        hostID: String? = nil,
        activeSessions: Int = 0,
        hasLocalToken: Bool = false,
        localTokenID: String? = nil,
        activeTokenCount: Int = 0,
        source: String = "none",
        lastError: String? = nil
    ) {
        self.enabled = enabled
        self.running = running
        self.listen_addr = listenAddr
        self.effective_addr = effectiveAddr
        self.public_url = publicURL
        self.auth_mode = authMode
        self.accept_peers = acceptPeers
        self.stateless = stateless
        self.allow_computer = allowComputer
        self.local_hub_id = localHubID
        self.principal_id = principalID
        self.host_id = hostID
        self.active_sessions = activeSessions
        self.has_local_token = hasLocalToken
        self.local_token_id = localTokenID
        self.active_token_count = activeTokenCount
        self.source = source
        self.last_error = lastError
    }
}

/// Request payload for `hub.embedded_configure`.
public struct EmbeddedHubConfigureParams: Codable, Equatable, Sendable {
    public var enabled: Bool
    public var listen_addr: String?
    public var public_url: String?
    public var auth_mode: String?
    public var accept_peers: Bool
    public var stateless: Bool
    public var behind_reverse_proxy: Bool
    public var insecure_lan: Bool
    public var allow_computer: Bool
    public var schema_profile: String?

    public init(
        enabled: Bool,
        listenAddr: String? = nil,
        publicURL: String? = nil,
        authMode: String? = "bearer",
        acceptPeers: Bool = false,
        stateless: Bool = false,
        behindReverseProxy: Bool = false,
        insecureLAN: Bool = false,
        allowComputer: Bool = false,
        schemaProfile: String? = "universal"
    ) {
        self.enabled = enabled
        self.listen_addr = listenAddr
        self.public_url = publicURL
        self.auth_mode = authMode
        self.accept_peers = acceptPeers
        self.stateless = stateless
        self.behind_reverse_proxy = behindReverseProxy
        self.insecure_lan = insecureLAN
        self.allow_computer = allowComputer
        self.schema_profile = schemaProfile
    }
}

/// Public metadata for a revocable Embedded Hub Bearer token (never contains hash/secret).
public struct HubPublicTokenRecord: Codable, Equatable, Sendable {
    public var token_id: String
    public var label: String
    public var account_id: String
    public var scope_channel: String
    public var allow_computer: Bool
    public var allowed_hosts: [String]?
    public var created_at: String?
    public var expires_at: String?
    public var revoked_at: String?

    public init(
        token_id: String,
        label: String,
        account_id: String,
        scope_channel: String,
        allow_computer: Bool = false,
        allowed_hosts: [String]? = nil,
        created_at: String? = nil,
        expires_at: String? = nil,
        revoked_at: String? = nil
    ) {
        self.token_id = token_id
        self.label = label
        self.account_id = account_id
        self.scope_channel = scope_channel
        self.allow_computer = allow_computer
        self.allowed_hosts = allowed_hosts
        self.created_at = created_at
        self.expires_at = expires_at
        self.revoked_at = revoked_at
    }
}

/// Request payload for `hub.token_rotate`.
public struct HubTokenRotateParams: Codable, Equatable, Sendable {
    public var scope_channel: String?
    public var label: String?
    public var allow_computer: Bool?
    public var allowed_hosts: [String]?

    public init(
        scopeChannel: String? = "local_mcp",
        label: String? = nil,
        allowComputer: Bool? = nil,
        allowedHosts: [String]? = nil
    ) {
        self.scope_channel = scopeChannel
        self.label = label
        self.allow_computer = allowComputer
        self.allowed_hosts = allowedHosts
    }
}

/// Response payload for `hub.token_rotate` (plaintext token returned once).
public struct HubTokenRotateResult: Codable, Equatable, Sendable {
    public var token: String
    public var record: HubPublicTokenRecord
    public var embedded_status: EmbeddedHubStatusResult

    public init(
        token: String,
        record: HubPublicTokenRecord,
        embedded_status: EmbeddedHubStatusResult
    ) {
        self.token = token
        self.record = record
        self.embedded_status = embedded_status
    }
}

/// Configured caller principal returned by `runtime.command("principals_list")`.
public struct PrincipalInfo: Codable, Equatable, Identifiable, Sendable {
    public var id: String { principal_id }
    public var caller_class: String
    public var principal_id: String
    public var label: String
    public var kind: String
    public var active: Bool

    public init(
        callerClass: String,
        principalID: String,
        label: String,
        kind: String,
        active: Bool = true
    ) {
        self.caller_class = callerClass
        self.principal_id = principalID
        self.label = label
        self.kind = kind
        self.active = active
    }
}

public struct PrincipalsListResult: Codable, Equatable, Sendable {
    public var principals: [PrincipalInfo]
}

public struct PrincipalsClient {
    public var socketPath: String
    public init(socketPath: String = HostIPCPaths.socketPath) { self.socketPath = socketPath }

    public func list() throws -> [PrincipalInfo] {
        let client = HostIPCClient(configuration: .init(
            socketPath: socketPath,
            role: HostIPCRole.app,
            capabilities: ["host", "runtime"],
            timeout: 5
        ))
        defer { client.close() }
        _ = try client.connect()
        let response = try client.runtimeCommand("principals_list", args: .object([:]))
        guard response["ok"]?.boolValue == true, let detail = response["detail"] else {
            throw ApprovalManagementError.invalid("principals_list failed")
        }
        return try detail.decoded(as: PrincipalsListResult.self).principals
    }
}
