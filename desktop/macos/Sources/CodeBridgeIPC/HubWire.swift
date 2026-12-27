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

    private enum CodingKeys: String, CodingKey {
        case configured, connected, state
        case hub_url, hub_id, hub_name, principal_id, host_id, host_name
        case allow_computer, restarts, reconnect_count, last_error, source
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let configured = try c.decodeIfPresent(Bool.self, forKey: .configured) ?? false
        let rawState = try c.decodeIfPresent(String.self, forKey: .state) ?? (configured ? "connecting" : "not_configured")
        let normalizedState = (!configured && rawState == "disabled") ? "not_configured" : rawState
        self.configured = configured
        self.state = normalizedState
        self.connected = try c.decodeIfPresent(Bool.self, forKey: .connected) ?? (normalizedState == "connected")
        self.hub_url = try c.decodeIfPresent(String.self, forKey: .hub_url)
        self.hub_id = try c.decodeIfPresent(String.self, forKey: .hub_id)
        self.hub_name = try c.decodeIfPresent(String.self, forKey: .hub_name)
        self.principal_id = try c.decodeIfPresent(String.self, forKey: .principal_id)
        self.host_id = try c.decodeIfPresent(String.self, forKey: .host_id)
        self.host_name = try c.decodeIfPresent(String.self, forKey: .host_name)
        self.allow_computer = try c.decodeIfPresent(Bool.self, forKey: .allow_computer) ?? false
        self.restarts = try c.decodeIfPresent(Int.self, forKey: .restarts)
            ?? c.decodeIfPresent(Int.self, forKey: .reconnect_count)
            ?? 0
        self.last_error = try c.decodeIfPresent(String.self, forKey: .last_error)
        self.source = try c.decodeIfPresent(String.self, forKey: .source) ?? (configured ? "override" : "none")
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(configured, forKey: .configured)
        try c.encode(connected, forKey: .connected)
        try c.encode(state, forKey: .state)
        try c.encodeIfPresent(hub_url, forKey: .hub_url)
        try c.encodeIfPresent(hub_id, forKey: .hub_id)
        try c.encodeIfPresent(hub_name, forKey: .hub_name)
        try c.encodeIfPresent(principal_id, forKey: .principal_id)
        try c.encodeIfPresent(host_id, forKey: .host_id)
        try c.encodeIfPresent(host_name, forKey: .host_name)
        try c.encode(allow_computer, forKey: .allow_computer)
        try c.encode(restarts, forKey: .restarts)
        try c.encodeIfPresent(last_error, forKey: .last_error)
        try c.encode(source, forKey: .source)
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

/// Secret-free snapshot of one live MCP client app connected to the Embedded Hub.
/// Multiple concurrent sessions from the same app are aggregated with `session_count`.
public struct ConnectedMCPClient: Codable, Equatable, Identifiable, Sendable {
    public var id: String {
        "\(client_name.lowercased())|\(transport)|\(auth_kind)|\(token_id ?? "")|\(oauth_client_id ?? "")|\(subject ?? "")|\(scope_channel)|\(fixed_host_id ?? "")"
    }
    public var session_id: String
    public var session_count: Int
    public var client_name: String
    public var client_version: String?
    public var transport: String
    public var scope_channel: String
    public var auth_kind: String
    public var token_id: String?
    public var token_label: String?
    public var oauth_client_id: String?
    public var subject: String?
    public var fixed_host_id: String?
    public var connected_at: String?
    public var last_active_at: String?
    public var request_count: Int

    public init(
        sessionID: String,
        sessionCount: Int = 1,
        clientName: String,
        clientVersion: String? = nil,
        transport: String = "streamable_http",
        scopeChannel: String = "local_mcp",
        authKind: String = "bearer",
        tokenID: String? = nil,
        tokenLabel: String? = nil,
        oauthClientID: String? = nil,
        subject: String? = nil,
        fixedHostID: String? = nil,
        connectedAt: String? = nil,
        lastActiveAt: String? = nil,
        requestCount: Int = 0
    ) {
        self.session_id = sessionID
        self.session_count = max(1, sessionCount)
        self.client_name = clientName
        self.client_version = clientVersion
        self.transport = transport
        self.scope_channel = scopeChannel
        self.auth_kind = authKind
        self.token_id = tokenID
        self.token_label = tokenLabel
        self.oauth_client_id = oauthClientID
        self.subject = subject
        self.fixed_host_id = fixedHostID
        self.connected_at = connectedAt
        self.last_active_at = lastActiveAt
        self.request_count = requestCount
    }

    private enum CodingKeys: String, CodingKey {
        case session_id, session_count, client_name, client_version, transport
        case scope_channel, auth_kind, token_id, token_label, oauth_client_id
        case subject, fixed_host_id, connected_at, last_active_at, request_count
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.session_id = try c.decodeIfPresent(String.self, forKey: .session_id) ?? UUID().uuidString
        self.session_count = max(1, try c.decodeIfPresent(Int.self, forKey: .session_count) ?? 1)
        self.client_name = try c.decodeIfPresent(String.self, forKey: .client_name) ?? "mcp-client"
        self.client_version = try c.decodeIfPresent(String.self, forKey: .client_version)
        self.transport = try c.decodeIfPresent(String.self, forKey: .transport) ?? "streamable_http"
        self.scope_channel = try c.decodeIfPresent(String.self, forKey: .scope_channel) ?? ""
        self.auth_kind = try c.decodeIfPresent(String.self, forKey: .auth_kind) ?? ""
        self.token_id = try c.decodeIfPresent(String.self, forKey: .token_id)
        self.token_label = try c.decodeIfPresent(String.self, forKey: .token_label)
        self.oauth_client_id = try c.decodeIfPresent(String.self, forKey: .oauth_client_id)
        self.subject = try c.decodeIfPresent(String.self, forKey: .subject)
        self.fixed_host_id = try c.decodeIfPresent(String.self, forKey: .fixed_host_id)
        self.connected_at = try c.decodeIfPresent(String.self, forKey: .connected_at)
        self.last_active_at = try c.decodeIfPresent(String.self, forKey: .last_active_at)
        self.request_count = try c.decodeIfPresent(Int.self, forKey: .request_count) ?? 0
    }
}

/// Secret-free metadata for a registered OAuth 2.1 client (static or DCR).
public struct OAuthPublicClient: Codable, Equatable, Identifiable, Sendable {
    public var id: String { client_id }
    public var client_id: String
    public var name: String
    public var note: String?
    public var kind: String
    public var redirect_uris: [String]
    public var has_secret: Bool
    public var authorized: Bool
    public var created_at: String?

    public init(
        clientID: String,
        name: String = "OAuth Client",
        note: String? = nil,
        kind: String = "static",
        redirectURIs: [String] = [],
        hasSecret: Bool = true,
        authorized: Bool = false,
        createdAt: String? = nil
    ) {
        self.client_id = clientID
        self.name = name
        self.note = note
        self.kind = kind
        self.redirect_uris = redirectURIs
        self.has_secret = hasSecret
        self.authorized = authorized
        self.created_at = createdAt
    }

    private enum CodingKeys: String, CodingKey {
        case client_id, name, note, kind, redirect_uris, has_secret, authorized, created_at
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.client_id = try c.decode(String.self, forKey: .client_id)
        self.name = try c.decodeIfPresent(String.self, forKey: .name) ?? "OAuth Client"
        self.note = try c.decodeIfPresent(String.self, forKey: .note)
        self.kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? "static"
        self.redirect_uris = try c.decodeIfPresent([String].self, forKey: .redirect_uris) ?? []
        self.has_secret = try c.decodeIfPresent(Bool.self, forKey: .has_secret) ?? false
        self.authorized = try c.decodeIfPresent(Bool.self, forKey: .authorized) ?? false
        self.created_at = try c.decodeIfPresent(String.self, forKey: .created_at)
    }
}

/// Request payload for `hub.oauth_client_create`.
public struct HubOAuthClientCreateParams: Codable, Equatable, Sendable {
    public var name: String?
    public var note: String?
    public var redirect_uris: [String]

    public init(name: String? = nil, note: String? = nil, redirectURIs: [String]) {
        self.name = name
        self.note = note
        self.redirect_uris = redirectURIs
    }
}

/// Response payload for `hub.oauth_client_create` (client_secret shown once).
public struct HubOAuthClientCreateResult: Codable, Equatable, Sendable {
    public var client: OAuthPublicClient
    public var client_secret: String
    public var embedded_status: EmbeddedHubStatusResult

    public init(
        client: OAuthPublicClient,
        clientSecret: String,
        embeddedStatus: EmbeddedHubStatusResult
    ) {
        self.client = client
        self.client_secret = clientSecret
        self.embedded_status = embeddedStatus
    }
}

/// Request payload for `hub.oauth_client_update`.
public struct HubOAuthClientUpdateParams: Codable, Equatable, Sendable {
    public var client_id: String
    public var name: String?
    public var note: String?

    public init(clientID: String, name: String? = nil, note: String? = nil) {
        self.client_id = clientID
        self.name = name
        self.note = note
    }
}

/// Response payload for `hub.oauth_client_update`.
public struct HubOAuthClientUpdateResult: Codable, Equatable, Sendable {
    public var client: OAuthPublicClient
    public var embedded_status: EmbeddedHubStatusResult

    public init(
        client: OAuthPublicClient,
        embeddedStatus: EmbeddedHubStatusResult
    ) {
        self.client = client
        self.embedded_status = embeddedStatus
    }
}

/// Request payload for `hub.oauth_client_delete`.
public struct HubOAuthClientDeleteParams: Codable, Equatable, Sendable {
    public var client_id: String

    public init(clientID: String) {
        self.client_id = clientID
    }
}

/// Response payload for `hub.oauth_client_delete`.
public struct HubOAuthClientDeleteResult: Codable, Equatable, Sendable {
    public var deleted: Bool
    public var embedded_status: EmbeddedHubStatusResult

    public init(deleted: Bool, embeddedStatus: EmbeddedHubStatusResult) {
        self.deleted = deleted
        self.embedded_status = embeddedStatus
    }
}

/// Capability flags summarizing what a paired peer PC exposes.
public struct EmbeddedHubPeerCapabilities: Codable, Equatable, Sendable {
    public var files: Bool
    public var shell: Bool
    public var browser: Bool
    public var computer: Bool

    public init(
        files: Bool = false,
        shell: Bool = false,
        browser: Bool = false,
        computer: Bool = false
    ) {
        self.files = files
        self.shell = shell
        self.browser = browser
        self.computer = computer
    }

    private enum CodingKeys: String, CodingKey {
        case files, shell, browser, computer
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.files = try c.decodeIfPresent(Bool.self, forKey: .files) ?? false
        self.shell = try c.decodeIfPresent(Bool.self, forKey: .shell) ?? false
        self.browser = try c.decodeIfPresent(Bool.self, forKey: .browser) ?? false
        self.computer = try c.decodeIfPresent(Bool.self, forKey: .computer) ?? false
    }
}

/// Secret-free metadata for a paired peer PC connected to the Embedded Hub.
public struct EmbeddedHubPeerHost: Codable, Equatable, Identifiable, Sendable {
    public var id: String { host_id }
    public var host_id: String
    public var name: String
    public var reported_name: String?
    public var note: String?
    public var account_id: String?
    public var os: String?
    public var arch: String?
    public var daemon_version: String?
    public var online: Bool
    public var is_local: Bool
    public var is_default: Bool
    public var connected_at: String?
    public var last_seen: String?
    public var tool_count: Int
    public var capabilities: EmbeddedHubPeerCapabilities

    public init(
        hostID: String,
        name: String,
        reportedName: String? = nil,
        note: String? = nil,
        accountID: String? = nil,
        os: String? = nil,
        arch: String? = nil,
        daemonVersion: String? = nil,
        online: Bool = false,
        isLocal: Bool = false,
        isDefault: Bool = false,
        connectedAt: String? = nil,
        lastSeen: String? = nil,
        toolCount: Int = 0,
        capabilities: EmbeddedHubPeerCapabilities = .init()
    ) {
        self.host_id = hostID
        self.name = name
        self.reported_name = reportedName
        self.note = note
        self.account_id = accountID
        self.os = os
        self.arch = arch
        self.daemon_version = daemonVersion
        self.online = online
        self.is_local = isLocal
        self.is_default = isDefault
        self.connected_at = connectedAt
        self.last_seen = lastSeen
        self.tool_count = toolCount
        self.capabilities = capabilities
    }

    private enum CodingKeys: String, CodingKey {
        case host_id, name, reported_name, note, account_id, os, arch, daemon_version
        case online, is_local, is_default, connected_at, last_seen, tool_count, capabilities
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.host_id = try c.decode(String.self, forKey: .host_id)
        self.name = try c.decodeIfPresent(String.self, forKey: .name) ?? host_id
        self.reported_name = try c.decodeIfPresent(String.self, forKey: .reported_name)
        self.note = try c.decodeIfPresent(String.self, forKey: .note)
        self.account_id = try c.decodeIfPresent(String.self, forKey: .account_id)
        self.os = try c.decodeIfPresent(String.self, forKey: .os)
        self.arch = try c.decodeIfPresent(String.self, forKey: .arch)
        self.daemon_version = try c.decodeIfPresent(String.self, forKey: .daemon_version)
        self.online = try c.decodeIfPresent(Bool.self, forKey: .online) ?? false
        self.is_local = try c.decodeIfPresent(Bool.self, forKey: .is_local) ?? false
        self.is_default = try c.decodeIfPresent(Bool.self, forKey: .is_default) ?? false
        self.connected_at = try c.decodeIfPresent(String.self, forKey: .connected_at)
        self.last_seen = try c.decodeIfPresent(String.self, forKey: .last_seen)
        self.tool_count = try c.decodeIfPresent(Int.self, forKey: .tool_count) ?? 0
        do {
            self.capabilities = try c.decodeIfPresent(EmbeddedHubPeerCapabilities.self, forKey: .capabilities) ?? .init()
        } catch DecodingError.typeMismatch {
            let list = try c.decodeIfPresent([String].self, forKey: .capabilities) ?? []
            self.capabilities = EmbeddedHubPeerCapabilities(
                files: list.contains("files"),
                shell: list.contains("shell"),
                browser: list.contains("browser"),
                computer: list.contains("computer")
            )
        }
    }
}

/// Request payload for `hub.embedded_peer_enroll`.
public struct HubEmbeddedPeerEnrollParams: Codable, Equatable, Sendable {
    public var ttl_seconds: Int?
    public var account_id: String?

    public init(ttlSeconds: Int? = 600, accountID: String? = nil) {
        self.ttl_seconds = ttlSeconds
        self.account_id = accountID
    }
}

/// Response payload for `hub.embedded_peer_enroll`.
public struct HubEmbeddedPeerEnrollResult: Codable, Equatable, Sendable {
    public var enrollment_code: String
    public var expires_at: String
    public var hub_id: String
    public var hub_url: String?
    public var embedded_status: EmbeddedHubStatusResult

    public init(
        enrollmentCode: String,
        expiresAt: String,
        hubID: String,
        hubURL: String? = nil,
        embeddedStatus: EmbeddedHubStatusResult
    ) {
        self.enrollment_code = enrollmentCode
        self.expires_at = expiresAt
        self.hub_id = hubID
        self.hub_url = hubURL
        self.embedded_status = embeddedStatus
    }
}

/// Request payload for `hub.embedded_peer_revoke`.
public struct HubEmbeddedPeerRevokeParams: Codable, Equatable, Sendable {
    public var host_id: String

    public init(hostID: String) {
        self.host_id = hostID
    }
}

/// Response payload for `hub.embedded_peer_revoke`.
public struct HubEmbeddedPeerRevokeResult: Codable, Equatable, Sendable {
    public var revoked: Bool
    public var host_id: String
    public var embedded_status: EmbeddedHubStatusResult

    public init(
        revoked: Bool,
        hostID: String,
        embeddedStatus: EmbeddedHubStatusResult
    ) {
        self.revoked = revoked
        self.host_id = hostID
        self.embedded_status = embeddedStatus
    }
}

/// Request payload for `hub.embedded_host_update`.
public struct HubEmbeddedHostUpdateParams: Codable, Equatable, Sendable {
    public var host_id: String
    public var name: String
    public var note: String

    public init(hostID: String, name: String, note: String) {
        self.host_id = hostID
        self.name = name
        self.note = note
    }
}

/// Response payload for `hub.embedded_host_update`.
public struct HubEmbeddedHostUpdateResult: Codable, Equatable, Sendable {
    public var host_id: String
    public var name: String
    public var note: String
    public var embedded_status: EmbeddedHubStatusResult

    public init(
        hostID: String,
        name: String,
        note: String,
        embeddedStatus: EmbeddedHubStatusResult
    ) {
        self.host_id = hostID
        self.name = name
        self.note = note
        self.embedded_status = embeddedStatus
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
    public var connected_clients: [ConnectedMCPClient]
    public var local_host: EmbeddedHubPeerHost?
    public var peers: [EmbeddedHubPeerHost]
    public var has_local_token: Bool
    public var local_token_id: String?
    public var has_remote_token: Bool
    public var remote_token_count: Int
    public var active_token_count: Int
    public var oauth_enabled: Bool
    public var oauth_issuer: String?
    public var oauth_username: String?
    public var oauth_has_password: Bool
    public var oauth_clients: [OAuthPublicClient]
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
        connectedClients: [ConnectedMCPClient] = [],
        localHost: EmbeddedHubPeerHost? = nil,
        peers: [EmbeddedHubPeerHost] = [],
        hasLocalToken: Bool = false,
        localTokenID: String? = nil,
        hasRemoteToken: Bool = false,
        remoteTokenCount: Int = 0,
        activeTokenCount: Int = 0,
        oauthEnabled: Bool = false,
        oauthIssuer: String? = nil,
        oauthUsername: String? = nil,
        oauthHasPassword: Bool = false,
        oauthClients: [OAuthPublicClient] = [],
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
        self.connected_clients = connectedClients
        self.local_host = localHost
        self.peers = peers
        self.has_local_token = hasLocalToken
        self.local_token_id = localTokenID
        self.has_remote_token = hasRemoteToken
        self.remote_token_count = remoteTokenCount
        self.active_token_count = activeTokenCount
        self.oauth_enabled = oauthEnabled
        self.oauth_issuer = oauthIssuer
        self.oauth_username = oauthUsername
        self.oauth_has_password = oauthHasPassword
        self.oauth_clients = oauthClients
        self.source = source
        self.last_error = lastError
    }

    private enum CodingKeys: String, CodingKey {
        case enabled, running, listen_addr, effective_addr, public_url, auth_mode
        case accept_peers, stateless, allow_computer
        case local_hub_id, principal_id, host_id
        case active_sessions, connected_clients, local_host, peers, has_local_token, local_token_id, has_remote_token, remote_token_count, active_token_count
        case oauth_enabled, oauth_issuer, oauth_username, oauth_has_password, oauth_clients
        case source, last_error
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.enabled = try c.decodeIfPresent(Bool.self, forKey: .enabled) ?? false
        self.running = try c.decodeIfPresent(Bool.self, forKey: .running) ?? false
        self.listen_addr = try c.decodeIfPresent(String.self, forKey: .listen_addr)
        self.effective_addr = try c.decodeIfPresent(String.self, forKey: .effective_addr)
        self.public_url = try c.decodeIfPresent(String.self, forKey: .public_url)
        self.auth_mode = try c.decodeIfPresent(String.self, forKey: .auth_mode)
        self.accept_peers = try c.decodeIfPresent(Bool.self, forKey: .accept_peers) ?? false
        self.stateless = try c.decodeIfPresent(Bool.self, forKey: .stateless) ?? false
        self.allow_computer = try c.decodeIfPresent(Bool.self, forKey: .allow_computer) ?? false
        self.local_hub_id = try c.decodeIfPresent(String.self, forKey: .local_hub_id)
        self.principal_id = try c.decodeIfPresent(String.self, forKey: .principal_id)
        self.host_id = try c.decodeIfPresent(String.self, forKey: .host_id)
        self.active_sessions = try c.decodeIfPresent(Int.self, forKey: .active_sessions) ?? 0
        self.connected_clients = try c.decodeIfPresent([ConnectedMCPClient].self, forKey: .connected_clients) ?? []
        self.local_host = try c.decodeIfPresent(EmbeddedHubPeerHost.self, forKey: .local_host)
        self.peers = try c.decodeIfPresent([EmbeddedHubPeerHost].self, forKey: .peers) ?? []
        self.has_local_token = try c.decodeIfPresent(Bool.self, forKey: .has_local_token) ?? false
        self.local_token_id = try c.decodeIfPresent(String.self, forKey: .local_token_id)
        self.has_remote_token = try c.decodeIfPresent(Bool.self, forKey: .has_remote_token) ?? false
        self.remote_token_count = try c.decodeIfPresent(Int.self, forKey: .remote_token_count) ?? 0
        self.active_token_count = try c.decodeIfPresent(Int.self, forKey: .active_token_count) ?? 0
        self.oauth_enabled = try c.decodeIfPresent(Bool.self, forKey: .oauth_enabled) ?? false
        self.oauth_issuer = try c.decodeIfPresent(String.self, forKey: .oauth_issuer)
        self.oauth_username = try c.decodeIfPresent(String.self, forKey: .oauth_username)
        self.oauth_has_password = try c.decodeIfPresent(Bool.self, forKey: .oauth_has_password) ?? false
        self.oauth_clients = try c.decodeIfPresent([OAuthPublicClient].self, forKey: .oauth_clients) ?? []
        self.source = try c.decodeIfPresent(String.self, forKey: .source) ?? "none"
        self.last_error = try c.decodeIfPresent(String.self, forKey: .last_error)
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
    public var oauth_username: String?
    public var oauth_password: String?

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
        schemaProfile: String? = "universal",
        oauthUsername: String? = nil,
        oauthPassword: String? = nil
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
        self.oauth_username = oauthUsername
        self.oauth_password = oauthPassword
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

    private enum CodingKeys: String, CodingKey {
        case token_id, label, account_id, scope_channel, allow_computer, allowed_hosts, created_at, expires_at, revoked_at
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.token_id = try c.decode(String.self, forKey: .token_id)
        self.label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        self.account_id = try c.decodeIfPresent(String.self, forKey: .account_id) ?? ""
        self.scope_channel = try c.decodeIfPresent(String.self, forKey: .scope_channel) ?? ""
        self.allow_computer = try c.decodeIfPresent(Bool.self, forKey: .allow_computer) ?? false
        self.allowed_hosts = try c.decodeIfPresent([String].self, forKey: .allowed_hosts)
        self.created_at = try c.decodeIfPresent(String.self, forKey: .created_at)
        self.expires_at = try c.decodeIfPresent(String.self, forKey: .expires_at)
        self.revoked_at = try c.decodeIfPresent(String.self, forKey: .revoked_at)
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

/// Secret-free read model for the daemon-supervised Cloudflare Tunnel (`hub.cloudflare_status`).
public struct CloudflareTunnelStatusResult: Codable, Equatable, Sendable {
    public var enabled: Bool
    public var mode: String
    public var state: String
    public var pid: Int?
    public var restarts: Int
    public var binary: String?
    public var binary_found: Bool
    public var target_url: String?
    public var public_url: String?
    public var detected_url: String?
    public var effective_url: String?
    public var token_file: String?
    public var has_token: Bool
    public var ready_connections: Int?
    public var transport_protocol: String?
    public var configured_protocol: String?
    public var edge_ip_version: String?
    public var proxy_url: String?
    public var edge_locations: [String]?
    public var last_error: String?
    public var source: String

    public init(
        enabled: Bool = false,
        mode: String = "quick",
        state: String = "stopped",
        pid: Int? = nil,
        restarts: Int = 0,
        binary: String? = nil,
        binary_found: Bool = false,
        target_url: String? = nil,
        public_url: String? = nil,
        detected_url: String? = nil,
        effective_url: String? = nil,
        token_file: String? = nil,
        has_token: Bool = false,
        ready_connections: Int? = nil,
        transport_protocol: String? = nil,
        configured_protocol: String? = nil,
        edge_ip_version: String? = nil,
        proxy_url: String? = nil,
        edge_locations: [String]? = nil,
        last_error: String? = nil,
        source: String = "none"
    ) {
        self.enabled = enabled
        self.mode = mode
        self.state = state
        self.pid = pid
        self.restarts = restarts
        self.binary = binary
        self.binary_found = binary_found
        self.target_url = target_url
        self.public_url = public_url
        self.detected_url = detected_url
        self.effective_url = effective_url
        self.token_file = token_file
        self.has_token = has_token
        self.ready_connections = ready_connections
        self.transport_protocol = transport_protocol
        self.configured_protocol = configured_protocol
        self.edge_ip_version = edge_ip_version
        self.proxy_url = proxy_url
        self.edge_locations = edge_locations
        self.last_error = last_error
        self.source = source
    }

    private enum CodingKeys: String, CodingKey {
        case enabled, mode, state, pid, restarts, binary, binary_found
        case target_url, public_url, detected_url, effective_url
        case token_file, has_token, ready_connections
        case transport_protocol = "protocol"
        case configured_protocol, edge_ip_version, proxy_url, edge_locations
        case last_error, source
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.enabled = try c.decodeIfPresent(Bool.self, forKey: .enabled) ?? false
        self.mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? "quick"
        self.state = try c.decodeIfPresent(String.self, forKey: .state) ?? "stopped"
        self.pid = try c.decodeIfPresent(Int.self, forKey: .pid)
        self.restarts = try c.decodeIfPresent(Int.self, forKey: .restarts) ?? 0
        self.binary = try c.decodeIfPresent(String.self, forKey: .binary)
        self.binary_found = try c.decodeIfPresent(Bool.self, forKey: .binary_found) ?? false
        self.target_url = try c.decodeIfPresent(String.self, forKey: .target_url)
        self.public_url = try c.decodeIfPresent(String.self, forKey: .public_url)
        self.detected_url = try c.decodeIfPresent(String.self, forKey: .detected_url)
        self.effective_url = try c.decodeIfPresent(String.self, forKey: .effective_url)
        self.token_file = try c.decodeIfPresent(String.self, forKey: .token_file)
        self.has_token = try c.decodeIfPresent(Bool.self, forKey: .has_token) ?? false
        self.ready_connections = try c.decodeIfPresent(Int.self, forKey: .ready_connections)
        self.transport_protocol = try c.decodeIfPresent(String.self, forKey: .transport_protocol)
        self.configured_protocol = try c.decodeIfPresent(String.self, forKey: .configured_protocol)
        self.edge_ip_version = try c.decodeIfPresent(String.self, forKey: .edge_ip_version)
        self.proxy_url = try c.decodeIfPresent(String.self, forKey: .proxy_url)
        self.edge_locations = try c.decodeIfPresent([String].self, forKey: .edge_locations)
        self.last_error = try c.decodeIfPresent(String.self, forKey: .last_error)
        self.source = try c.decodeIfPresent(String.self, forKey: .source) ?? "none"
    }
}

/// Request payload for `hub.cloudflare_configure` (never carries raw token plaintext).
public struct CloudflareTunnelConfigureParams: Codable, Equatable, Sendable {
    public var enabled: Bool
    public var mode: String
    public var public_url: String?
    public var token_file: String?
    public var binary_path: String?
    public var transport_protocol: String?
    public var edge_ip_version: String?
    public var proxy_url: String?

    private enum CodingKeys: String, CodingKey {
        case enabled, mode, public_url, token_file, binary_path
        case transport_protocol = "protocol"
        case edge_ip_version, proxy_url
    }

    public init(
        enabled: Bool,
        mode: String = "quick",
        publicURL: String? = nil,
        tokenFile: String? = nil,
        binaryPath: String? = nil,
        transportProtocol: String? = nil,
        edgeIPVersion: String? = nil,
        proxyURL: String? = nil
    ) {
        self.enabled = enabled
        self.mode = mode
        self.public_url = publicURL
        self.token_file = tokenFile
        self.binary_path = binaryPath
        self.transport_protocol = transportProtocol
        self.edge_ip_version = edgeIPVersion
        self.proxy_url = proxyURL
    }
}

/// Request payload for `hub.cloudflare_probe`.
public struct CloudflareLatencyProbeParams: Codable, Equatable, Sendable {
    public var public_url: String?
    public var proxy_url: String?
    public var samples: Int?

    public init(
        publicURL: String? = nil,
        proxyURL: String? = nil,
        samples: Int? = 3
    ) {
        self.public_url = publicURL
        self.proxy_url = proxyURL
        self.samples = samples
    }
}

/// Response payload for `hub.cloudflare_probe` measuring local origin and public Cloudflare latency.
public struct CloudflareLatencyProbeResult: Codable, Equatable, Sendable {
    public var ok: Bool
    public var checked_at: String
    public var local_url: String?
    public var local_ok: Bool
    public var local_status: Int?
    public var local_ms: Int?
    public var local_error: String?
    public var public_url: String?
    public var public_ok: Bool
    public var public_status: Int?
    public var public_cold_ms: Int?
    public var public_warm_ms: Int?
    public var public_min_ms: Int?
    public var public_max_ms: Int?
    public var public_samples_ms: [Int]?
    public var public_error: String?
    public var cf_ray: String?
    public var cf_pop: String?
    public var tunnel_protocol: String?
    public var edge_locations: [String]?
    public var used_proxy: Bool
    public var proxy_url: String?

    public init(
        ok: Bool = false,
        checked_at: String = "",
        local_url: String? = nil,
        local_ok: Bool = false,
        local_status: Int? = nil,
        local_ms: Int? = nil,
        local_error: String? = nil,
        public_url: String? = nil,
        public_ok: Bool = false,
        public_status: Int? = nil,
        public_cold_ms: Int? = nil,
        public_warm_ms: Int? = nil,
        public_min_ms: Int? = nil,
        public_max_ms: Int? = nil,
        public_samples_ms: [Int]? = nil,
        public_error: String? = nil,
        cf_ray: String? = nil,
        cf_pop: String? = nil,
        tunnel_protocol: String? = nil,
        edge_locations: [String]? = nil,
        used_proxy: Bool = false,
        proxy_url: String? = nil
    ) {
        self.ok = ok
        self.checked_at = checked_at
        self.local_url = local_url
        self.local_ok = local_ok
        self.local_status = local_status
        self.local_ms = local_ms
        self.local_error = local_error
        self.public_url = public_url
        self.public_ok = public_ok
        self.public_status = public_status
        self.public_cold_ms = public_cold_ms
        self.public_warm_ms = public_warm_ms
        self.public_min_ms = public_min_ms
        self.public_max_ms = public_max_ms
        self.public_samples_ms = public_samples_ms
        self.public_error = public_error
        self.cf_ray = cf_ray
        self.cf_pop = cf_pop
        self.tunnel_protocol = tunnel_protocol
        self.edge_locations = edge_locations
        self.used_proxy = used_proxy
        self.proxy_url = proxy_url
    }

    private enum CodingKeys: String, CodingKey {
        case ok, checked_at
        case local_url, local_ok, local_status, local_ms, local_error
        case public_url, public_ok, public_status
        case public_cold_ms, public_warm_ms, public_min_ms, public_max_ms, public_samples_ms, public_error
        case cf_ray, cf_pop, tunnel_protocol, edge_locations, used_proxy, proxy_url
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.ok = try c.decodeIfPresent(Bool.self, forKey: .ok) ?? false
        self.checked_at = try c.decodeIfPresent(String.self, forKey: .checked_at) ?? ""
        self.local_url = try c.decodeIfPresent(String.self, forKey: .local_url)
        self.local_ok = try c.decodeIfPresent(Bool.self, forKey: .local_ok) ?? false
        self.local_status = try c.decodeIfPresent(Int.self, forKey: .local_status)
        self.local_ms = try c.decodeIfPresent(Int.self, forKey: .local_ms)
        self.local_error = try c.decodeIfPresent(String.self, forKey: .local_error)
        self.public_url = try c.decodeIfPresent(String.self, forKey: .public_url)
        self.public_ok = try c.decodeIfPresent(Bool.self, forKey: .public_ok) ?? false
        self.public_status = try c.decodeIfPresent(Int.self, forKey: .public_status)
        self.public_cold_ms = try c.decodeIfPresent(Int.self, forKey: .public_cold_ms)
        self.public_warm_ms = try c.decodeIfPresent(Int.self, forKey: .public_warm_ms)
        self.public_min_ms = try c.decodeIfPresent(Int.self, forKey: .public_min_ms)
        self.public_max_ms = try c.decodeIfPresent(Int.self, forKey: .public_max_ms)
        self.public_samples_ms = try c.decodeIfPresent([Int].self, forKey: .public_samples_ms)
        self.public_error = try c.decodeIfPresent(String.self, forKey: .public_error)
        self.cf_ray = try c.decodeIfPresent(String.self, forKey: .cf_ray)
        self.cf_pop = try c.decodeIfPresent(String.self, forKey: .cf_pop)
        self.tunnel_protocol = try c.decodeIfPresent(String.self, forKey: .tunnel_protocol)
        self.edge_locations = try c.decodeIfPresent([String].self, forKey: .edge_locations)
        self.used_proxy = try c.decodeIfPresent(Bool.self, forKey: .used_proxy) ?? false
        self.proxy_url = try c.decodeIfPresent(String.self, forKey: .proxy_url)
    }
}

/// Request payload for `hub.reconnect`.
public struct HubReconnectParams: Codable, Equatable, Sendable {
    public var targets: [String]?
    public var reason: String?

    public init(targets: [String]? = ["all"], reason: String? = "manual") {
        self.targets = targets
        self.reason = reason
    }
}

/// Response payload for `hub.reconnect` carrying fresh status snapshots for all remote channels.
public struct HubReconnectResult: Codable, Equatable, Sendable {
    public var reason: String
    public var reconnected: [String]
    public var skipped: [String]
    public var errors: [String: String]
    public var tunnel: TunnelStatusResult?
    public var cloudflare: CloudflareTunnelStatusResult?
    public var hub_link: HubLinkStatusResult?

    public init(
        reason: String = "manual",
        reconnected: [String] = [],
        skipped: [String] = [],
        errors: [String: String] = [:],
        tunnel: TunnelStatusResult? = nil,
        cloudflare: CloudflareTunnelStatusResult? = nil,
        hub_link: HubLinkStatusResult? = nil
    ) {
        self.reason = reason
        self.reconnected = reconnected
        self.skipped = skipped
        self.errors = errors
        self.tunnel = tunnel
        self.cloudflare = cloudflare
        self.hub_link = hub_link
    }

    private enum CodingKeys: String, CodingKey {
        case reason, reconnected, skipped, errors, tunnel, cloudflare, hub_link
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.reason = try c.decodeIfPresent(String.self, forKey: .reason) ?? "manual"
        self.reconnected = try c.decodeIfPresent([String].self, forKey: .reconnected) ?? []
        self.skipped = try c.decodeIfPresent([String].self, forKey: .skipped) ?? []
        self.errors = try c.decodeIfPresent([String: String].self, forKey: .errors) ?? [:]
        self.tunnel = try c.decodeIfPresent(TunnelStatusResult.self, forKey: .tunnel)
        self.cloudflare = try c.decodeIfPresent(CloudflareTunnelStatusResult.self, forKey: .cloudflare)
        self.hub_link = try c.decodeIfPresent(HubLinkStatusResult.self, forKey: .hub_link)
    }
}

/// Request payload for `hub.export_package` (export Gemini/Muse skills ZIP or ChatGPT/Codex plugin archive).
public struct HubExportPackageParams: Codable, Equatable, Sendable {
    public var kind: String
    public var output_path: String
    public var mcp_url: String?
    public var app_id: String?
    public var plugin_name: String?
    public var version: String?
    public var developer_name: String?
    public var developer_email: String?

    public init(
        kind: String,
        outputPath: String,
        mcpURL: String? = nil,
        appID: String? = nil,
        pluginName: String? = nil,
        version: String? = nil,
        developerName: String? = nil,
        developerEmail: String? = nil
    ) {
        self.kind = kind
        self.output_path = outputPath
        self.mcp_url = mcpURL
        self.app_id = appID
        self.plugin_name = pluginName
        self.version = version
        self.developer_name = developerName
        self.developer_email = developerEmail
    }
}

/// Response payload for `hub.export_package`.
public struct HubExportPackageResult: Codable, Equatable, Sendable {
    public var kind: String
    public var output_path: String
    public var size_bytes: Int64
    public var sha256: String
    public var file_count: Int
    public var skills: [String]
    public var version: String?
    public var app_id: String?
    public var mcp_url: String?

    public init(
        kind: String,
        outputPath: String,
        sizeBytes: Int64,
        sha256: String,
        fileCount: Int,
        skills: [String] = [],
        version: String? = nil,
        appID: String? = nil,
        mcpURL: String? = nil
    ) {
        self.kind = kind
        self.output_path = outputPath
        self.size_bytes = sizeBytes
        self.sha256 = sha256
        self.file_count = fileCount
        self.skills = skills
        self.version = version
        self.app_id = appID
        self.mcp_url = mcpURL
    }

    private enum CodingKeys: String, CodingKey {
        case kind, output_path, size_bytes, sha256, file_count, skills, version, app_id, mcp_url
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.kind = try c.decode(String.self, forKey: .kind)
        self.output_path = try c.decode(String.self, forKey: .output_path)
        self.size_bytes = try c.decode(Int64.self, forKey: .size_bytes)
        self.sha256 = try c.decode(String.self, forKey: .sha256)
        self.file_count = try c.decode(Int.self, forKey: .file_count)
        self.skills = try c.decodeIfPresent([String].self, forKey: .skills) ?? []
        self.version = try c.decodeIfPresent(String.self, forKey: .version)
        self.app_id = try c.decodeIfPresent(String.self, forKey: .app_id)
        self.mcp_url = try c.decodeIfPresent(String.self, forKey: .mcp_url)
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

    public init(principals: [PrincipalInfo] = []) {
        self.principals = principals
    }

    private enum CodingKeys: String, CodingKey {
        case principals
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.principals = try c.decodeIfPresent([PrincipalInfo].self, forKey: .principals) ?? []
    }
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
