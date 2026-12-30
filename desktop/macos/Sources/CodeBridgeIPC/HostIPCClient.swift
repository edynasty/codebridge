import Foundation

/// Host IPC method and role names (frozen with `codebridged` 2026-10-02).
public enum HostIPCMethod {
    public static let hello = "host.hello"
    public static let health = "host.health"
    public static let prepareRestart = "host.prepare_restart"
    public static let phase0Probe = "host.phase0_probe"
    public static let nativeHostSmoke = "host.native_host_smoke"
    /// App→daemon acknowledged Computer state reporting (requires capability `computer_state`
    /// and negotiated minor >= 1). Reports state only; it never commands input or grants.
    public static let computerState = "computer.state"
    /// App→daemon human approval decision (frozen `approval.decision`). The daemon validates the
    /// decision against its store; this client is transport only and never grants by itself.
    public static let approvalDecision = "approval.decision"
    /// Daemon→app one-way notification (no id) carrying user-visible posts.
    public static let notifyPost = "notify.post"
    public static let credentialCreate = "credential.create"
    public static let credentialUpdate = "credential.update"
    public static let credentialDelete = "credential.delete"
    public static let credentialList = "credential.list"
    /// App→daemon operator tunnel target (schema/hostipc/v1/tunnel.json): app role only,
    /// signature re-verified by the daemon. `status` is the read model; `configure` switches the
    /// control-plane tunnel and restarts only the tunnel-client child. Neither carries a secret:
    /// only the non-secret tunnel id and the path of the 0600 key file.
    public static let tunnelStatus = "tunnel.status"
    public static let tunnelConfigure = "tunnel.configure"
    /// App→daemon Universal MCP Hub controls (schema/hostipc/v1/hub.json): app role only,
    /// requires negotiated `hub` capability and live signature re-verification.
    public static let hubStatus = "hub.status"
    public static let hubConfigure = "hub.configure"
    public static let hubDisconnect = "hub.disconnect"
    public static let hubEmbeddedStatus = "hub.embedded_status"
    public static let hubEmbeddedConfigure = "hub.embedded_configure"
    public static let hubEmbeddedPeerEnroll = "hub.embedded_peer_enroll"
    public static let hubEmbeddedPeerRevoke = "hub.embedded_peer_revoke"
    public static let hubEmbeddedHostUpdate = "hub.embedded_host_update"
    public static let hubTokenRotate = "hub.token_rotate"
    public static let hubCloudflareStatus = "hub.cloudflare_status"
    public static let hubCloudflareConfigure = "hub.cloudflare_configure"
    public static let hubCloudflareProbe = "hub.cloudflare_probe"
    public static let hubOAuthClientCreate = "hub.oauth_client_create"
    public static let hubOAuthClientUpdate = "hub.oauth_client_update"
    public static let hubOAuthClientDelete = "hub.oauth_client_delete"
    public static let hubReconnect = "hub.reconnect"
    public static let hubExportPackage = "hub.export_package"
}

/// Capability names advertised in `host.hello` (frozen with `codebridged`).
public enum HostIPCCapability {
    /// Adds the `computer.state` App→daemon reporting method (protocol minor 1).
    public static let computerState = "computer_state"
    public static let credentials = "credentials"
    public static let hub = "hub"
}

public enum HostIPCRole {
    /// The signed CodeBridge.app. Daemon → app for the OS-capable services (`computer`,
    /// `approval.present` / `approval.cancel`, `notify.post`); app → daemon for decisions
    /// (`approval.decision`) and `host.*`. Never verified without an Apple-anchored requirement.
    public static let app = "app"
    /// Local Phase 0 tooling without a signing identity; never `local_ui` and never OS-capable
    /// services (the daemon answers `role_forbidden` for those).
    public static let diagnostics = "diagnostics"
    /// Harness subprocesses launched by the daemon; same restrictions as diagnostics, and never an
    /// OS-capable role.
    public static let harness = "harness"
}

public struct HostHelloParams: Codable, Sendable {
    public var `protocol`: ProtocolVersion
    public var app_version: String
    public var role: String
    public var capabilities: [String]
    public var bundle_id: String
    public var pid: Int32

    public init(
        protocol: ProtocolVersion,
        appVersion: String,
        role: String,
        capabilities: [String],
        bundleIdentifier: String,
        pid: Int32
    ) {
        self.`protocol` = `protocol`
        self.app_version = appVersion
        self.role = role
        self.capabilities = capabilities
        self.bundle_id = bundleIdentifier
        self.pid = pid
    }
}

public struct HostHelloResult: Codable, Sendable {
    public var accepted: Bool
    public var `protocol`: ProtocolVersion
    public var daemon_version: String
    public var capabilities: [String]?
    public var session_id: String?
    public var role: String?
    public var reason: String?
}

public struct Phase0ProbeParams: Codable, Sendable {
    public var probe: String
    public var args: [String]
    public var timeout_ms: Int

    public init(probe: String, args: [String], timeoutMilliseconds: Int) {
        self.probe = probe
        self.args = args
        self.timeout_ms = timeoutMilliseconds
    }
}

public struct Phase0ProbeResult: Codable, Sendable {
    public var exit_code: Int32
    public var stdout: String
    public var stderr: String
    public var timed_out: Bool

    /// Parses the probe's stdout as a `Phase0ProbeReport` when the probe printed one.
    public func report() -> JSONValue? {
        guard let data = stdout.data(using: .utf8) else { return nil }
        return try? JSONValue.decode(from: data)
    }
}

public struct NativeHostSmokeParams: Codable, Sendable {
    public var only: [String]?

    public init(only: [String]? = nil) {
        self.only = only
    }
}

public enum HostIPCError: Error, CustomStringConvertible, Equatable {
    case transport(String)
    case notConnected
    case peerUIDMismatch(expected: uid_t, actual: uid_t)
    case unverifiedPeer(String)
    case protocolRejected(String)
    case handshakeRejected(String)
    case rpc(code: Int, name: String, message: String)
    case timedOut(method: String)
    case malformedResponse(String)
    case unexpectedBinaryFrame
    case invalidParams(String)

    public var description: String {
        switch self {
        case .transport(let detail):
            return "transport: \(detail)"
        case .notConnected:
            return "not connected to codebridged"
        case .peerUIDMismatch(let expected, let actual):
            return "peer UID mismatch (expected \(expected), got \(actual))"
        case .unverifiedPeer(let detail):
            return "unverified peer: \(detail)"
        case .protocolRejected(let detail):
            return "protocol rejected: \(detail)"
        case .handshakeRejected(let detail):
            return "handshake rejected: \(detail)"
        case .rpc(let code, let name, let message):
            return "daemon error \(code) (\(name)): \(message)"
        case .timedOut(let method):
            return "\(method) timed out"
        case .malformedResponse(let detail):
            return "malformed response: \(detail)"
        case .unexpectedBinaryFrame:
            return "unexpected binary attachment frame in Phase 0"
        case .invalidParams(let detail):
            return "invalid params: \(detail)"
        }
    }

    public var rpcCode: Int? {
        if case .rpc(let code, _, _) = self { return code }
        return nil
    }
}

/// An inbound event observed on a persistent Host IPC connection.
public enum HostIPCInbound: Equatable, Sendable {
    /// A complete JSON frame (a response, or a daemon→app request/notification).
    case frame(JSONValue)
    /// The peer closed the connection (read EOF on the public socket path).
    case peerClosed
    /// Nothing arrived within the requested window.
    case idle
}

/// Synchronous Host IPC client (framing + JSON-RPC 2.0 `host` service).
///
/// Usage: `connect()` performs the socket connect, peer checks and `host.hello` handshake in one
/// step, exactly as the frozen contract requires.
public final class HostIPCClient {
    public struct Configuration {
        public var socketPath: String
        public var role: String
        public var appVersion: String
        public var bundleIdentifier: String
        public var capabilities: [String]
        public var expectedDaemon: ExpectedPeerSignature?
        public var allowUnverifiedPeer: Bool
        public var allowUnsignedDevBundle: Bool
        public var timeout: TimeInterval

        public init(
            socketPath: String = HostIPCPaths.socketPath,
            role: String = HostIPCRole.app,
            appVersion: String = HostIPCClient.defaultAppVersion,
            bundleIdentifier: String = HostIPCClient.defaultBundleIdentifier,
            capabilities: [String] = ["local_ui", "computer", HostIPCCapability.credentials],
            expectedDaemon: ExpectedPeerSignature? = HostIPCPaths.expectedDaemonSignature(),
            allowUnverifiedPeer: Bool = HostIPCPaths.allowsUnverifiedPeer,
            allowUnsignedDevBundle: Bool = HostIPCPaths.isUnsignedDevBundle(),
            timeout: TimeInterval = 5
        ) {
            self.socketPath = socketPath
            self.role = role
            self.appVersion = appVersion
            self.bundleIdentifier = bundleIdentifier
            self.capabilities = capabilities
            self.expectedDaemon = expectedDaemon
            self.allowUnverifiedPeer = allowUnverifiedPeer
            self.allowUnsignedDevBundle = allowUnsignedDevBundle
            self.timeout = timeout
        }

        /// Diagnostics role: no signing identity required, never `local_ui`, never OS-capable
        /// services, and no OS capability in the hello.
        public static func phase0Diagnostics(socketPath: String = HostIPCPaths.socketPath) -> Configuration {
            Configuration(
                socketPath: socketPath,
                role: HostIPCRole.diagnostics,
                capabilities: ["host", "native_host_smoke"],
                expectedDaemon: HostIPCPaths.expectedDaemonSignature(),
                allowUnverifiedPeer: HostIPCPaths.allowsUnverifiedPeer
            )
        }
    }

    public static var defaultAppVersion: String {
        (Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String) ?? "0.1.0-phase0"
    }

    public static var defaultBundleIdentifier: String {
        Bundle.main.bundleIdentifier ?? "com.codebridge.app"
    }

    public let configuration: Configuration
    public private(set) var negotiatedProtocol: ProtocolVersion?
    public private(set) var daemonVersion: String?
    public private(set) var helloResult: HostHelloResult?
    public private(set) var peerVerification: SignatureVerification?
    public private(set) var isConnected = false

    private var connection: UnixSocketConnection?
    private var decoder = FrameDecoder()
    private var nextRequestID = 1

    public init(configuration: Configuration = Configuration()) {
        self.configuration = configuration
    }

    deinit {
        close()
    }

    public var peerCredentials: PeerCredentials? {
        connection?.peerCredentials
    }

    /// Connects, checks peer UID/signature, and runs `host.hello`.
    @discardableResult
    public func connect() throws -> HostHelloResult {
        close()
        let connection: UnixSocketConnection
        do {
            connection = try UnixSocketConnection.connect(path: configuration.socketPath, timeout: configuration.timeout)
        } catch let error as UnixSocketError {
            throw HostIPCError.transport(error.description)
        }
        self.connection = connection
        self.decoder = FrameDecoder()

        guard let credentials = connection.peerCredentials else {
            close()
            throw HostIPCError.transport("peer credentials unavailable")
        }
        let ownUID = getuid()
        guard credentials.uid == ownUID else {
            close()
            throw HostIPCError.peerUIDMismatch(expected: ownUID, actual: credentials.uid)
        }

        // Peer trust policy: signed apps never skip Apple-anchored verification;
        // unsigned-dev bundles still enforce same-user UID + external codebridged path.
        let decision = PeerTrustPolicy.decide(
            role: configuration.role,
            expectedDaemon: configuration.expectedDaemon,
            allowUnverifiedPeer: configuration.allowUnverifiedPeer,
            allowUnsignedDevBundle: configuration.allowUnsignedDevBundle
        )
        switch decision {
        case .refuse(let reason):
            peerVerification = .unverifiable(
                reason: reason,
                actual: PeerIdentity.inspect(fileDescriptor: connection.fileDescriptor)
            )
            close()
            throw HostIPCError.unverifiedPeer(reason)
        case .allowUnsignedDevAppPeer(let reason):
            let external = PeerIdentity.verifyExternalUnsignedDaemon(fileDescriptor: connection.fileDescriptor)
            let actual = PeerIdentity.inspect(fileDescriptor: connection.fileDescriptor)
            guard external.ok else {
                let detail = external.reason ?? reason
                peerVerification = .unverifiable(reason: detail, actual: actual)
                close()
                throw HostIPCError.unverifiedPeer(detail)
            }
            peerVerification = .unverifiable(reason: reason, actual: actual)
        case .allowUnverifiedDiagnosticsPeer(let reason):
            peerVerification = .unverifiable(
                reason: reason,
                actual: PeerIdentity.inspect(fileDescriptor: connection.fileDescriptor)
            )
        case .requireVerifiedPeer(let expected):
            let verification = PeerIdentity.verify(fileDescriptor: connection.fileDescriptor, expected: expected)
            peerVerification = verification
            guard verification.isVerified else {
                close()
                throw HostIPCError.unverifiedPeer(verification.summary)
            }
            // 2026-10-03/04 amendment: the daemon must be the EXTERNALLY INSTALLED copy
            // (F2 topology). A verified daemon whose executable still lives inside any `.app`
            // bundle — this one or another — is the legacy bundled topology and must be refused.
            // An unknown executable path cannot prove the external topology, so it is refused too.
            if expected.signingIdentifier == "com.codebridge.daemon" {
                guard let path = verification.verifiedIdentity?.executablePath else {
                    close()
                    throw HostIPCError.unverifiedPeer(
                        "daemon peer executable path is unknown; the external-install topology cannot be verified"
                    )
                }
                guard DaemonLocationPolicy.isExternal(URL(fileURLWithPath: path)) else {
                    close()
                    throw HostIPCError.unverifiedPeer(
                        "daemon peer is not a physically external binary (inside an .app bundle or unresolvable): \(path)"
                    )
                }
            }
        }

        let params = HostHelloParams(
            protocol: .current,
            appVersion: configuration.appVersion,
            role: configuration.role,
            capabilities: configuration.capabilities,
            bundleIdentifier: configuration.bundleIdentifier,
            pid: getpid()
        )
        let resultValue: JSONValue
        do {
            resultValue = try call(method: HostIPCMethod.hello, params: try JSONValue.from(params), timeout: configuration.timeout)
        } catch {
            close()
            throw error
        }
        let result: HostHelloResult
        do {
            result = try resultValue.decoded(as: HostHelloResult.self)
        } catch {
            close()
            throw HostIPCError.malformedResponse("host.hello result: \(error)")
        }
        helloResult = result
        guard result.accepted else {
            close()
            throw HostIPCError.handshakeRejected(result.reason ?? "daemon did not accept the handshake")
        }
        switch ProtocolRules.negotiate(client: ProtocolVersion.current, daemon: result.protocol) {
        case .accepted(let negotiated):
            negotiatedProtocol = negotiated
        case .rejectedMajorMismatch, .rejectedMinorUnsupported:
            close()
            throw HostIPCError.protocolRejected(
                result.reason ?? "client \(ProtocolVersion.current) vs daemon \(result.protocol)"
            )
        }
        daemonVersion = result.daemon_version
        isConnected = true
        return result
    }

    public func health() throws -> JSONValue {
        try call(method: HostIPCMethod.health, params: nil, timeout: configuration.timeout)
    }

    /// Runtime visibility pull (execution model §5.8): runs, channel summaries
    /// (desktop ownership, background browser sessions), host reporting posture
    /// and the guard. Read-only diagnostics; never authority.
    public func runtimeHealth() throws -> JSONValue {
        try call(method: "runtime.health", params: nil, timeout: configuration.timeout)
    }

    /// Typed local-UI runtime setup command. The daemon still validates the signed app role,
    /// negotiated runtime capability, command name and arguments; this client only carries JSON.
    public func runtimeCommand(
        _ command: String,
        args: JSONValue = .object([:]),
        timeout: TimeInterval? = nil
    ) throws -> JSONValue {
        try call(
            method: "runtime.command",
            params: .object(["command": .string(command), "args": args]),
            timeout: timeout ?? configuration.timeout
        )
    }

    public func prepareRestart() throws -> JSONValue {
        try call(method: HostIPCMethod.prepareRestart, params: nil, timeout: configuration.timeout)
    }

    /// Phase 0 TCC-attribution probe: the daemon spawns the probe binary as **its own child**.
    public func phase0Probe(
        _ probe: String,
        args: [String] = ["--json"],
        timeout: TimeInterval = 60
    ) throws -> Phase0ProbeResult {
        let params = Phase0ProbeParams(probe: probe, args: args, timeoutMilliseconds: Int(timeout * 1000))
        let value = try call(
            method: HostIPCMethod.phase0Probe,
            params: try JSONValue.from(params),
            timeout: timeout + 5
        )
        do {
            return try value.decoded(as: Phase0ProbeResult.self)
        } catch {
            throw HostIPCError.malformedResponse("host.phase0_probe result: \(error)")
        }
    }

    /// Daemon-side native host smoke (fixed argv set owned by the daemon).
    public func nativeHostSmoke(only: [String]? = nil) throws -> JSONValue {
        let params = NativeHostSmokeParams(only: only)
        return try call(
            method: HostIPCMethod.nativeHostSmoke,
            params: try JSONValue.from(params),
            timeout: configuration.timeout + 15
        )
    }

    /// Acknowledged Computer state report (`computer.state`; requires protocol minor >= 1 and the
    /// negotiated `computer_state` capability). State only: it never commands input or grants.
    /// The params are validated locally before anything is sent, and the ACK must echo this
    /// report's identity.
    public func computerState(
        _ params: ComputerStateParams,
        timeout: TimeInterval? = nil
    ) throws -> ComputerStateResult {
        if case .invalid(let reason) = params.validation() {
            throw HostIPCError.invalidParams(reason)
        }
        let value = try call(
            method: HostIPCMethod.computerState,
            params: try JSONValue.from(params),
            timeout: timeout ?? configuration.timeout
        )
        let result: ComputerStateResult
        do {
            result = try value.decoded(as: ComputerStateResult.self)
        } catch {
            throw HostIPCError.malformedResponse("computer.state result: \(error)")
        }
        guard result.acknowledges(params) else {
            throw HostIPCError.malformedResponse(
                "computer.state ack mismatch (arbiter \(result.arbiter_instance), sequence \(result.sequence))"
            )
        }
        return result
    }

    /// App→daemon human approval decision (`approval.decision`, frozen schema
    /// approval.json#/$defs/decisionParams / decisionResult). The daemon validates the
    /// decision against its store and remains the sole authority; this is transport only.
    public func approvalDecision(
        approvalID: String,
        decision: ApprovalDecision,
        scope: ApprovalScope,
        note: String? = nil,
        timeout: TimeInterval? = nil
    ) throws -> ApprovalDecisionResult {
        let params = ApprovalDecisionParams(
            approvalID: approvalID,
            decision: decision,
            scope: scope,
            note: note
        )
        let value = try call(
            method: HostIPCMethod.approvalDecision,
            params: try JSONValue.from(params),
            timeout: timeout ?? configuration.timeout
        )
        do {
            return try value.decoded(as: ApprovalDecisionResult.self)
        } catch {
            throw HostIPCError.malformedResponse("approval.decision result: \(error)")
        }
    }

    /// Human-originated vault operations. Secrets are request-only and are never logged here.
    public func credentialCreate(_ params: CredentialCreateParams) throws -> CredentialMetadataResult {
        let value = try call(method: HostIPCMethod.credentialCreate, params: try JSONValue.from(params), timeout: configuration.timeout)
        return try value.decoded(as: CredentialMetadataResult.self)
    }

    public func credentialUpdate(_ params: CredentialUpdateParams) throws -> CredentialMetadataResult {
        let value = try call(method: HostIPCMethod.credentialUpdate, params: try JSONValue.from(params), timeout: configuration.timeout)
        return try value.decoded(as: CredentialMetadataResult.self)
    }

    public func credentialDelete(_ params: CredentialDeleteParams) throws -> CredentialMetadataResult {
        let value = try call(method: HostIPCMethod.credentialDelete, params: try JSONValue.from(params), timeout: configuration.timeout)
        return try value.decoded(as: CredentialMetadataResult.self)
    }

    /// Operator tunnel read model. App role only; the daemon re-verifies this process's live
    /// signature and answers `role_forbidden` / `unauthorized_peer` otherwise.
    public func tunnelStatus() throws -> TunnelStatusResult {
        let value = try call(method: HostIPCMethod.tunnelStatus, params: nil, timeout: configuration.timeout)
        return try value.decoded(as: TunnelStatusResult.self)
    }

    /// Switches the control-plane tunnel. Only the tunnel-client child is replaced: the daemon,
    /// the running Runs and this connection stay up. The key value is never sent — the app writes
    /// it to a 0600 file and passes the path.
    public func tunnelConfigure(_ params: TunnelConfigureParams) throws -> TunnelStatusResult {
        let value = try call(method: HostIPCMethod.tunnelConfigure, params: try JSONValue.from(params), timeout: configuration.timeout)
        return try value.decoded(as: TunnelStatusResult.self)
    }

    public func hubStatus() throws -> HubLinkStatusResult {
        let value = try call(method: HostIPCMethod.hubStatus, params: nil, timeout: configuration.timeout)
        return try value.decoded(as: HubLinkStatusResult.self)
    }

    public func hubConfigure(_ params: HubLinkConfigureParams) throws -> HubLinkStatusResult {
        let value = try call(method: HostIPCMethod.hubConfigure, params: try JSONValue.from(params), timeout: max(configuration.timeout, 15))
        return try value.decoded(as: HubLinkStatusResult.self)
    }

    public func hubDisconnect() throws -> HubLinkStatusResult {
        let value = try call(method: HostIPCMethod.hubDisconnect, params: nil, timeout: configuration.timeout)
        return try value.decoded(as: HubLinkStatusResult.self)
    }

    public func hubEmbeddedStatus() throws -> EmbeddedHubStatusResult {
        let value = try call(method: HostIPCMethod.hubEmbeddedStatus, params: nil, timeout: configuration.timeout)
        return try value.decoded(as: EmbeddedHubStatusResult.self)
    }

    public func hubEmbeddedConfigure(_ params: EmbeddedHubConfigureParams) throws -> EmbeddedHubStatusResult {
        let value = try call(method: HostIPCMethod.hubEmbeddedConfigure, params: try JSONValue.from(params), timeout: max(configuration.timeout, 15))
        return try value.decoded(as: EmbeddedHubStatusResult.self)
    }

    public func hubEmbeddedPeerEnroll(_ params: HubEmbeddedPeerEnrollParams = HubEmbeddedPeerEnrollParams()) throws -> HubEmbeddedPeerEnrollResult {
        let value = try call(method: HostIPCMethod.hubEmbeddedPeerEnroll, params: try JSONValue.from(params), timeout: configuration.timeout)
        return try value.decoded(as: HubEmbeddedPeerEnrollResult.self)
    }

    public func hubEmbeddedPeerRevoke(_ params: HubEmbeddedPeerRevokeParams) throws -> HubEmbeddedPeerRevokeResult {
        let value = try call(method: HostIPCMethod.hubEmbeddedPeerRevoke, params: try JSONValue.from(params), timeout: configuration.timeout)
        return try value.decoded(as: HubEmbeddedPeerRevokeResult.self)
    }

    public func hubEmbeddedHostUpdate(_ params: HubEmbeddedHostUpdateParams) throws -> HubEmbeddedHostUpdateResult {
        let value = try call(method: HostIPCMethod.hubEmbeddedHostUpdate, params: try JSONValue.from(params), timeout: configuration.timeout)
        return try value.decoded(as: HubEmbeddedHostUpdateResult.self)
    }

    public func hubTokenRotate(_ params: HubTokenRotateParams = HubTokenRotateParams()) throws -> HubTokenRotateResult {
        let value = try call(method: HostIPCMethod.hubTokenRotate, params: try JSONValue.from(params), timeout: configuration.timeout)
        return try value.decoded(as: HubTokenRotateResult.self)
    }

    public func hubCloudflareStatus() throws -> CloudflareTunnelStatusResult {
        let value = try call(method: HostIPCMethod.hubCloudflareStatus, params: .object([:]), timeout: configuration.timeout)
        return try value.decoded(as: CloudflareTunnelStatusResult.self)
    }

    public func hubCloudflareConfigure(_ params: CloudflareTunnelConfigureParams) throws -> CloudflareTunnelStatusResult {
        let value = try call(method: HostIPCMethod.hubCloudflareConfigure, params: try JSONValue.from(params), timeout: max(configuration.timeout, 15))
        return try value.decoded(as: CloudflareTunnelStatusResult.self)
    }

    public func hubCloudflareProbe(_ params: CloudflareLatencyProbeParams = CloudflareLatencyProbeParams()) throws -> CloudflareLatencyProbeResult {
        let value = try call(method: HostIPCMethod.hubCloudflareProbe, params: try JSONValue.from(params), timeout: max(configuration.timeout, 25))
        return try value.decoded(as: CloudflareLatencyProbeResult.self)
    }

    public func hubOAuthClientCreate(_ params: HubOAuthClientCreateParams) throws -> HubOAuthClientCreateResult {
        let value = try call(method: HostIPCMethod.hubOAuthClientCreate, params: try JSONValue.from(params), timeout: configuration.timeout)
        return try value.decoded(as: HubOAuthClientCreateResult.self)
    }

    public func hubOAuthClientUpdate(_ params: HubOAuthClientUpdateParams) throws -> HubOAuthClientUpdateResult {
        let value = try call(method: HostIPCMethod.hubOAuthClientUpdate, params: try JSONValue.from(params), timeout: configuration.timeout)
        return try value.decoded(as: HubOAuthClientUpdateResult.self)
    }

    public func hubOAuthClientDelete(_ params: HubOAuthClientDeleteParams) throws -> HubOAuthClientDeleteResult {
        let value = try call(method: HostIPCMethod.hubOAuthClientDelete, params: try JSONValue.from(params), timeout: configuration.timeout)
        return try value.decoded(as: HubOAuthClientDeleteResult.self)
    }

    public func hubReconnect(_ params: HubReconnectParams = HubReconnectParams()) throws -> HubReconnectResult {
        let value = try call(method: HostIPCMethod.hubReconnect, params: try JSONValue.from(params), timeout: max(configuration.timeout, 15))
        return try value.decoded(as: HubReconnectResult.self)
    }

    public func hubExportPackage(_ params: HubExportPackageParams) throws -> HubExportPackageResult {
        let value = try call(method: HostIPCMethod.hubExportPackage, params: try JSONValue.from(params), timeout: max(configuration.timeout, 20))
        return try value.decoded(as: HubExportPackageResult.self)
    }

    public func credentialList(_ params: CredentialListParams = CredentialListParams()) throws -> CredentialListResult {
        let value = try call(method: HostIPCMethod.credentialList, params: try JSONValue.from(params), timeout: configuration.timeout)
        return try value.decoded(as: CredentialListResult.self)
    }

#if P27_SYSTEM_QUALIFICATION
    /// Only compiled into fresh qualification artifacts, never the product IPC API.
    public func p27Qualify(_ input: JSONValue) throws -> JSONValue {
        try call(method: "p27.qualify", params: input, timeout: configuration.timeout)
    }
#endif

    /// Reads the next inbound JSON frame, or reports peer EOF through the public socket read path.
    /// This exists for the persistent `computer.state` reporting connection: between acknowledged
    /// updates the socket is idle and a disconnect must be noticed without polling the daemon for
    /// authority. It shares this client's connection and frame decoder, so it MUST NOT run
    /// concurrently with `call(...)` — the reporter serializes both on a single queue.
    public func receiveInbound(timeout: TimeInterval) throws -> HostIPCInbound {
        guard let connection = connection, connection.isOpen else { throw HostIPCError.notConnected }
        while let frame = try decoder.nextFrame() {
            guard frame.kind == .json else { throw HostIPCError.unexpectedBinaryFrame }
            if let value = try? JSONValue.decode(from: frame.payload) { return .frame(value) }
        }
        let deadline = Date().addingTimeInterval(timeout)
        while true {
            let remaining = deadline.timeIntervalSinceNow
            if remaining <= 0 { return .idle }
            let chunk: Data
            do {
                chunk = try connection.readSome(timeout: min(remaining, 2))
            } catch let error as UnixSocketError {
                switch error {
                case .timedOut: return .idle
                case .closed: return .peerClosed
                default: throw HostIPCError.transport(error.description)
                }
            }
            guard !chunk.isEmpty else { continue }
            decoder.append(chunk)
            while let frame = try decoder.nextFrame() {
                guard frame.kind == .json else { throw HostIPCError.unexpectedBinaryFrame }
                if let value = try? JSONValue.decode(from: frame.payload) { return .frame(value) }
            }
        }
    }

    public func close() {
        isConnected = false
        connection?.close()
        connection = nil
    }

    // MARK: - Private

    private func call(method: String, params: JSONValue?, timeout: TimeInterval) throws -> JSONValue {
        guard let connection = connection, connection.isOpen else {
            throw HostIPCError.notConnected
        }
        let identifier = nextRequestID
        nextRequestID += 1
        let request = JSONRPCRequest(id: identifier, method: method, params: params)
        let payload = try JSONEncoder().encode(request)
        do {
            try connection.writeAll(try FrameCodec.encode(payload, kind: .json))
        } catch let error as UnixSocketError {
            throw HostIPCError.transport(error.description)
        }

        let deadline = Date().addingTimeInterval(timeout)
        while true {
            let remaining = deadline.timeIntervalSinceNow
            if remaining <= 0 {
                throw HostIPCError.timedOut(method: method)
            }
            let chunk: Data
            do {
                chunk = try connection.readSome(timeout: min(remaining, 2))
            } catch let error as UnixSocketError {
                switch error {
                case .timedOut:
                    continue
                case .closed:
                    throw HostIPCError.transport("closed by daemon")
                default:
                    throw HostIPCError.transport(error.description)
                }
            }
            guard !chunk.isEmpty else { continue }
            decoder.append(chunk)
            while let frame = try decoder.nextFrame() {
                guard frame.kind == .json else {
                    throw HostIPCError.unexpectedBinaryFrame
                }
                guard let response = try? JSONDecoder().decode(JSONRPCResponse.self, from: frame.payload) else {
                    continue
                }
                guard response.idKey == String(identifier) else {
                    continue
                }
                if let error = response.error {
                    throw HostIPCError.rpc(
                        code: error.code,
                        name: error.effectiveErrorName,
                        message: error.message
                    )
                }
                guard let result = response.result else {
                    throw HostIPCError.malformedResponse("response without result for \(method)")
                }
                return result
            }
        }
    }
}
