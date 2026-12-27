import CodeBridgeComputerSpike
import CodeBridgeIPC
import Foundation

/// Synchronous Host IPC operations used by the menu bar. All calls happen on a background queue.
enum DaemonClient {
    struct Outcome {
        var ok: Bool
        var body: String
    }

    /// Pulls the daemon's read-only runtime.health over an app-role
    /// connection and renders it for the menu bar. Observer only: the store
    /// stays the single authority (execution model §5.8).
    static func runtimeStatus(socketPath: String = HostIPCPaths.socketPath) -> Outcome {
        let configuration = HostIPCClient.Configuration(
            socketPath: socketPath,
            role: HostIPCRole.app,
            capabilities: ["host", "runtime"]
        )
        let client = HostIPCClient(configuration: configuration)
        var lines: [String] = []
        do {
            _ = try client.connect()
            let health = try client.runtimeHealth()
            lines.append("store: wired=\(health["store_wired"]?.boolValue.map { String($0) } ?? "?") "
                + "schema=\(health["schema_version"]?.intValue.map { String($0) } ?? "?")")
            lines.append("runs active: \(health["runs_active"]?.intValue.map { String($0) } ?? "0") · "
                + "sessions open: \(health["sessions_open"]?.intValue.map { String($0) } ?? "0")")

            var channelLines: [String] = []
            let computerSessions = health["computer_sessions"]?.arrayValue ?? []
            if computerSessions.isEmpty {
                channelLines.append("interactive: no computer sessions (desktop is not leased)")
            } else {
                for session in computerSessions {
                    let controller = session["controller_kind"]?.stringValue ?? "?"
                    let hold = session["human_hold"]?.boolValue ?? false
                    channelLines.append("interactive: \(session["id"]?.stringValue ?? "?") "
                        + "state=\(session["state"]?.stringValue ?? "?") "
                        + "controller=\(controller)\(hold ? " · HUMAN_HOLD" : "")")
                }
            }
            let browserSessions = health["browser_sessions"]?.arrayValue ?? []
            if browserSessions.isEmpty {
                channelLines.append("background: no browser sessions")
            } else {
                for session in browserSessions {
                    channelLines.append("background: \(session["id"]?.stringValue ?? "?") "
                        + "state=\(session["state"]?.stringValue ?? "?")")
                }
            }
            lines.append(contentsOf: channelLines)

            if let host = health["host"] {
                let reporting = host["reporting"]?.boolValue ?? false
                lines.append("host: reporting=\(reporting) environment=\(host["environment"]?.stringValue ?? "?")")
                lines.append("host permissions: screen=\(host["perm_screen_recording"]?.stringValue ?? "?") "
                    + "ax=\(host["perm_accessibility"]?.stringValue ?? "?") "
                    + "input=\(host["perm_input_monitoring"]?.stringValue ?? "?")")
            } else {
                lines.append("host: no report received (Computer posture unknown)")
            }
            if let guardState = health["computer_tcc_guard"] {
                let safe = guardState["safe"]?.boolValue ?? false
                lines.append("daemon TCC guard: \(safe ? "safe (daemon holds no Computer grants)" : "SECURITY CONFLICT: daemon holds Computer grants — Computer execution disabled")")
            }
            if let tunnel = health["tunnel"] {
                let state = tunnel["state"]?.stringValue ?? "?"
                let configured = tunnel["configured"]?.boolValue ?? false
                let restarts = tunnel["restarts"]?.intValue ?? 0
                lines.append("tunnel: state=\(state) configured=\(configured) restarts=\(restarts)")
            } else {
                lines.append("tunnel: not reported")
            }
            lines.append("approvals pending: \(health["approvals_pending"]?.intValue ?? 0)")
            client.close()
            return Outcome(ok: true, body: lines.joined(separator: "\n"))
        } catch let error as HostIPCError {
            lines.append("runtime status failed: \(error)")
            if let code = error.rpcCode {
                lines.append("error code: \(code) (\(HostIPCErrorCode.name(for: code)))")
            }
            return Outcome(ok: false, body: lines.joined(separator: "\n"))
        } catch {
            lines.append("runtime status failed: \(error)")
            return Outcome(ok: false, body: lines.joined(separator: "\n"))
        }
    }

    static func approvalStatus(socketPath: String = HostIPCPaths.socketPath) throws -> ApprovalManagementStatus {
        let client = HostIPCClient(configuration: .init(socketPath: socketPath, role: HostIPCRole.app,
                                                       capabilities: ["host", "runtime"], timeout: 3))
        defer { client.close() }
        _ = try client.connect()
        let result = try client.runtimeCommand("approval_status")
        guard result["ok"]?.boolValue == true, let detail = result["detail"] else {
            throw ApprovalManagementError.invalid("Approval status failed: \(result)")
        }
        let status = try detail.decoded(as: ApprovalManagementStatus.self)
        try status.validate()
        return status
    }

    static func revokeApproval(grantID: String, approvalID: String) throws -> ManagedApprovalGrant {
        let client = HostIPCClient(configuration: .init(role: HostIPCRole.app,
                                                       capabilities: ["host", "runtime"], timeout: 3))
        defer { client.close() }
        _ = try client.connect()
        let result = try client.runtimeCommand("approval_revoke", args: .object([
            "grant_id": .string(grantID), "approval_id": .string(approvalID)
        ]))
        guard result["ok"]?.boolValue == true, let detail = result["detail"] else {
            throw ApprovalManagementError.invalid("Approval revoke failed: \(result)")
        }
        return try detail.decoded(as: ManagedApprovalGrant.self)
    }

    /// Human-originated approval decision (`approval.decision`). Transport only: the
    /// daemon validates the decision against its store and remains the authority.
    static func decide(
        approvalID: String,
        decision: ApprovalDecision,
        scope: ApprovalScope,
        socketPath: String = HostIPCPaths.socketPath
    ) -> Outcome {
        let configuration = HostIPCClient.Configuration(
            socketPath: socketPath,
            role: HostIPCRole.app,
            capabilities: ["host", "runtime"]
        )
        let client = HostIPCClient(configuration: configuration)
        defer { client.close() }
        do {
            _ = try client.connect()
            let result = try client.approvalDecision(
                approvalID: approvalID,
                decision: decision,
                scope: scope
            )
            return Outcome(
                ok: true,
                body: "approval \(result.approval_id): \(result.decision.rawValue) "
                    + "(scope \(result.scope?.rawValue ?? "-")"
                    + (result.status.map { ", status \($0)" } ?? "") + ")"
            )
        } catch let error as HostIPCError {
            var body = "approval decision failed: \(error)"
            if let code = error.rpcCode {
                body += "\nerror code: \(code) (\(HostIPCErrorCode.name(for: code)))"
            }
            return Outcome(ok: false, body: body)
        } catch {
            return Outcome(ok: false, body: "approval decision failed: \(error)")
        }
    }

    /// Verified app-role connection; only metadata is returned to the UI.
    static func credentialList() throws -> CredentialListResult {
        let client = credentialClient()
        defer { client.close() }
        _ = try client.connect()
        return try client.credentialList()
    }

    static func credentialCreate(_ params: CredentialCreateParams) throws -> CredentialMetadataResult {
        let client = credentialClient()
        defer { client.close() }
        _ = try client.connect()
        return try client.credentialCreate(params)
    }

    static func credentialDelete(_ params: CredentialDeleteParams) throws -> CredentialMetadataResult {
        let client = credentialClient()
        defer { client.close() }
        _ = try client.connect()
        return try client.credentialDelete(params)
    }

    private static func credentialClient() -> HostIPCClient {
        HostIPCClient(configuration: HostIPCClient.Configuration(
            role: HostIPCRole.app,
            capabilities: ["local_ui", HostIPCCapability.credentials]
        ))
    }

    // MARK: - Tunnel target

    /// Result of a tunnel call: the daemon's status/refusal plus a human-readable failure reason.
    struct TunnelOutcome {
        var status: TunnelStatusResult?
        var error: String?
        var ok: Bool { error == nil }
    }

    static func tunnelStatus() -> TunnelOutcome {
        let client = tunnelClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return TunnelOutcome(status: try client.tunnelStatus(), error: nil)
        } catch {
            return TunnelOutcome(status: nil, error: describe(error))
        }
    }

    static func tunnelConfigure(tunnelID: String, apiKeyFile: String) -> TunnelOutcome {
        let client = tunnelClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            let params = TunnelConfigureParams(tunnelID: tunnelID, apiKeyFile: apiKeyFile)
            return TunnelOutcome(status: try client.tunnelConfigure(params), error: nil)
        } catch {
            return TunnelOutcome(status: nil, error: describe(error))
        }
    }

    private static func tunnelClient() -> HostIPCClient {
        HostIPCClient(configuration: HostIPCClient.Configuration(
            role: HostIPCRole.app,
            capabilities: ["host"]
        ))
    }

    // MARK: - Universal MCP Hub (Embedded HTTP + Multi-PC Remote Link)

    struct HubLinkOutcome {
        var status: HubLinkStatusResult?
        var error: String?
        var ok: Bool { error == nil }
    }

    struct EmbeddedHubOutcome {
        var status: EmbeddedHubStatusResult?
        var error: String?
        var ok: Bool { error == nil }
    }

    struct HubTokenRotateOutcome {
        var result: HubTokenRotateResult?
        var error: String?
        var ok: Bool { error == nil }
    }

    struct HubEmbeddedPeerEnrollOutcome {
        var result: HubEmbeddedPeerEnrollResult?
        var error: String?
        var ok: Bool { error == nil }
    }

    struct HubEmbeddedPeerRevokeOutcome {
        var result: HubEmbeddedPeerRevokeResult?
        var error: String?
        var ok: Bool { error == nil }
    }

    struct HubEmbeddedHostUpdateOutcome {
        var result: HubEmbeddedHostUpdateResult?
        var error: String?
        var ok: Bool { error == nil }
    }

    struct CloudflareTunnelOutcome {
        var status: CloudflareTunnelStatusResult?
        var error: String?
        var ok: Bool { error == nil }
    }

    struct CloudflareLatencyProbeOutcome {
        var result: CloudflareLatencyProbeResult?
        var error: String?
        var ok: Bool { error == nil }
    }

    struct HubOAuthClientCreateOutcome {
        var result: HubOAuthClientCreateResult?
        var error: String?
        var ok: Bool { error == nil }
    }

    struct HubOAuthClientUpdateOutcome {
        var result: HubOAuthClientUpdateResult?
        var error: String?
        var ok: Bool { error == nil }
    }

    struct HubOAuthClientDeleteOutcome {
        var result: HubOAuthClientDeleteResult?
        var error: String?
        var ok: Bool { error == nil }
    }

    struct HubReconnectOutcome {
        var result: HubReconnectResult?
        var error: String?
        var ok: Bool { error == nil }
    }

    struct HubExportPackageOutcome {
        var result: HubExportPackageResult?
        var error: String?
        var ok: Bool { error == nil }
    }

    static func hubStatus() -> HubLinkOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return HubLinkOutcome(status: try client.hubStatus(), error: nil)
        } catch {
            return HubLinkOutcome(status: nil, error: describe(error))
        }
    }

    static func hubConfigure(_ params: HubLinkConfigureParams) -> HubLinkOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return HubLinkOutcome(status: try client.hubConfigure(params), error: nil)
        } catch {
            return HubLinkOutcome(status: nil, error: describe(error))
        }
    }

    static func hubDisconnect() -> HubLinkOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return HubLinkOutcome(status: try client.hubDisconnect(), error: nil)
        } catch {
            return HubLinkOutcome(status: nil, error: describe(error))
        }
    }

    static func hubEmbeddedStatus() -> EmbeddedHubOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return EmbeddedHubOutcome(status: try client.hubEmbeddedStatus(), error: nil)
        } catch {
            return EmbeddedHubOutcome(status: nil, error: describe(error))
        }
    }

    static func hubEmbeddedConfigure(_ params: EmbeddedHubConfigureParams) -> EmbeddedHubOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return EmbeddedHubOutcome(status: try client.hubEmbeddedConfigure(params), error: nil)
        } catch {
            return EmbeddedHubOutcome(status: nil, error: describe(error))
        }
    }

    static func hubEmbeddedPeerEnroll(_ params: HubEmbeddedPeerEnrollParams = HubEmbeddedPeerEnrollParams()) -> HubEmbeddedPeerEnrollOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return HubEmbeddedPeerEnrollOutcome(result: try client.hubEmbeddedPeerEnroll(params), error: nil)
        } catch {
            return HubEmbeddedPeerEnrollOutcome(result: nil, error: describe(error))
        }
    }

    static func hubEmbeddedPeerRevoke(hostID: String) -> HubEmbeddedPeerRevokeOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return HubEmbeddedPeerRevokeOutcome(result: try client.hubEmbeddedPeerRevoke(HubEmbeddedPeerRevokeParams(hostID: hostID)), error: nil)
        } catch {
            return HubEmbeddedPeerRevokeOutcome(result: nil, error: describe(error))
        }
    }

    static func hubEmbeddedHostUpdate(_ params: HubEmbeddedHostUpdateParams) -> HubEmbeddedHostUpdateOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return HubEmbeddedHostUpdateOutcome(result: try client.hubEmbeddedHostUpdate(params), error: nil)
        } catch {
            return HubEmbeddedHostUpdateOutcome(result: nil, error: describe(error))
        }
    }

    static func hubTokenRotate(_ params: HubTokenRotateParams = HubTokenRotateParams()) -> HubTokenRotateOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return HubTokenRotateOutcome(result: try client.hubTokenRotate(params), error: nil)
        } catch {
            return HubTokenRotateOutcome(result: nil, error: describe(error))
        }
    }

    static func hubCloudflareStatus() -> CloudflareTunnelOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return CloudflareTunnelOutcome(status: try client.hubCloudflareStatus(), error: nil)
        } catch {
            return CloudflareTunnelOutcome(status: nil, error: describe(error))
        }
    }

    static func hubCloudflareConfigure(_ params: CloudflareTunnelConfigureParams) -> CloudflareTunnelOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return CloudflareTunnelOutcome(status: try client.hubCloudflareConfigure(params), error: nil)
        } catch {
            return CloudflareTunnelOutcome(status: nil, error: describe(error))
        }
    }

    static func hubCloudflareProbe(_ params: CloudflareLatencyProbeParams = CloudflareLatencyProbeParams()) -> CloudflareLatencyProbeOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return CloudflareLatencyProbeOutcome(result: try client.hubCloudflareProbe(params), error: nil)
        } catch {
            return CloudflareLatencyProbeOutcome(result: nil, error: describe(error))
        }
    }

    static func hubOAuthClientCreate(_ params: HubOAuthClientCreateParams) -> HubOAuthClientCreateOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return HubOAuthClientCreateOutcome(result: try client.hubOAuthClientCreate(params), error: nil)
        } catch {
            return HubOAuthClientCreateOutcome(result: nil, error: describe(error))
        }
    }

    static func hubOAuthClientUpdate(_ params: HubOAuthClientUpdateParams) -> HubOAuthClientUpdateOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return HubOAuthClientUpdateOutcome(result: try client.hubOAuthClientUpdate(params), error: nil)
        } catch {
            return HubOAuthClientUpdateOutcome(result: nil, error: describe(error))
        }
    }

    static func hubOAuthClientDelete(clientID: String) -> HubOAuthClientDeleteOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return HubOAuthClientDeleteOutcome(result: try client.hubOAuthClientDelete(HubOAuthClientDeleteParams(clientID: clientID)), error: nil)
        } catch {
            return HubOAuthClientDeleteOutcome(result: nil, error: describe(error))
        }
    }

    static func hubReconnect(targets: [String] = ["all"], reason: String = "manual") -> HubReconnectOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            let params = HubReconnectParams(targets: targets, reason: reason)
            return HubReconnectOutcome(result: try client.hubReconnect(params), error: nil)
        } catch {
            return HubReconnectOutcome(result: nil, error: describe(error))
        }
    }

    static func hubExportPackage(_ params: HubExportPackageParams) -> HubExportPackageOutcome {
        let client = hubClient()
        defer { client.close() }
        do {
            _ = try client.connect()
            return HubExportPackageOutcome(result: try client.hubExportPackage(params), error: nil)
        } catch {
            return HubExportPackageOutcome(result: nil, error: describe(error))
        }
    }

    private static func hubClient() -> HostIPCClient {
        HostIPCClient(configuration: HostIPCClient.Configuration(
            role: HostIPCRole.app,
            capabilities: ["host", HostIPCCapability.hub],
            timeout: 15
        ))
    }

    private static func describe(_ error: Error) -> String {
        guard let ipcError = error as? HostIPCError else { return String(describing: error) }
        var text = String(describing: ipcError)
        if let code = ipcError.rpcCode {
            text += " (\(code) \(HostIPCErrorCode.name(for: code)))"
        }
        return text
    }

    static func handshake(role: String, socketPath: String = HostIPCPaths.socketPath) -> Outcome {
        var configuration = HostIPCClient.Configuration(
            socketPath: socketPath,
            role: role,
            capabilities: role == HostIPCRole.diagnostics
                ? ["host", "native_host_smoke"]
                : ["local_ui", "computer", HostIPCCapability.credentials]
        )
        if role == HostIPCRole.diagnostics, configuration.expectedDaemon == nil {
            // Diagnostics is the documented unsigned path; it never reaches local_ui or computer verbs.
            configuration.allowUnverifiedPeer = true
        }

        var lines: [String] = [
            "role: \(configuration.role)",
            "socket: \(configuration.socketPath)",
            "expected daemon signature: "
                + (configuration.expectedDaemon.map { "\($0.signingIdentifier)/\($0.teamIdentifier ?? "-")" } ?? "not configured"),
            "client allows unverified daemon peer: \(configuration.allowUnverifiedPeer) "
                + "(client-side check only; the daemon enforces its own)",
        ]

        let client = HostIPCClient(configuration: configuration)
        do {
            let hello = try client.connect()
            if let credentials = client.peerCredentials {
                lines.append("peer: \(credentials)")
                lines.append("peer uid matches own uid: \(credentials.uid == getuid())")
            }
            lines.append("peer signature: \(client.peerVerification?.summary ?? "not checked")")
            lines.append("negotiated protocol: \(client.negotiatedProtocol.map { "\($0)" } ?? "unknown")")
            lines.append("daemon_version: \(hello.daemon_version)")
            lines.append("daemon role: \(hello.role ?? "unspecified")")
            lines.append("daemon capabilities: \((hello.capabilities ?? []).joined(separator: ","))")
            lines.append("handshake: accepted")
            client.close()
            return Outcome(ok: true, body: lines.joined(separator: "\n"))
        } catch let error as HostIPCError {
            lines.append("handshake failed: \(error)")
            if let code = error.rpcCode {
                lines.append("error code: \(code) (\(HostIPCErrorCode.name(for: code)))")
            }
            if role == HostIPCRole.app {
                lines.append(
                    "note: role=app needs a live signature-verified peer on the daemon side; without a signing "
                        + "identity use role=diagnostics for Probe Phase 0 runs"
                )
            }
            return Outcome(ok: false, body: lines.joined(separator: "\n"))
        } catch {
            lines.append("handshake failed: \(error)")
            return Outcome(ok: false, body: lines.joined(separator: "\n"))
        }
    }

    /// Runs the probe through the daemon so the probe process is a child of `codebridged`.
    static func daemonAttributedProbe(
        _ probe: String,
        socketPath: String = HostIPCPaths.socketPath,
        timeout: TimeInterval = 120
    ) -> Outcome {
        var configuration = HostIPCClient.Configuration.phase0Diagnostics(socketPath: socketPath)
        if configuration.expectedDaemon == nil {
            configuration.allowUnverifiedPeer = true
        }
        let client = HostIPCClient(configuration: configuration)
        var lines: [String] = []
        do {
            _ = try client.connect()
            lines.append("connected as \(configuration.role) (daemon-attributed child process run)")
            let result = try client.phase0Probe(probe, args: ["--json"], timeout: timeout)
            lines.append("probe exit code: \(result.exit_code), timed out: \(result.timed_out)")
            if !result.stderr.isEmpty {
                lines.append("probe stderr: \(String(result.stderr.prefix(2000)))")
            }
            if let path = ProbeReportStore.persist(result.stdout, probe: probe, attribution: "daemon-child") {
                lines.append("report saved: \(path)")
            }
            lines.append("")
            lines.append(summarize(result.stdout) ?? String(result.stdout.prefix(8000)))
            client.close()
            return Outcome(ok: result.exit_code == 0, body: lines.joined(separator: "\n"))
        } catch let error as HostIPCError {
            lines.append("probe via daemon failed: \(error)")
            if let code = error.rpcCode {
                lines.append("error code: \(code) (\(HostIPCErrorCode.name(for: code)))")
            }
            return Outcome(ok: false, body: lines.joined(separator: "\n"))
        } catch {
            lines.append("probe via daemon failed: \(error)")
            return Outcome(ok: false, body: lines.joined(separator: "\n"))
        }
    }

    static func summarize(_ json: String) -> String? {
        guard let data = json.data(using: .utf8),
              let value = try? JSONValue.decode(from: data)
        else { return nil }
        var lines: [String] = []
        if let probe = value["probe"]?.stringValue {
            lines.append("probe: \(probe)")
        }
        if let launch = value["launch"] {
            lines.append(
                "launch context: \(launch["launch_context"]?.stringValue ?? "unknown"), "
                    + "pid \(launch["pid"]?.intValue.map { String($0) } ?? "?"), "
                    + "ppid \(launch["parent_pid"]?.intValue.map { String($0) } ?? "?"), "
                    + "signed \(launch["signed"]?.boolValue.map { String($0) } ?? "?")"
            )
        }
        if let findings = value["findings"] {
            for key in ["observed", "untested", "blocked"] {
                guard let entries = findings[key]?.arrayValue else { continue }
                lines.append("\(key.uppercased()):")
                for entry in entries {
                    lines.append("  - \(entry.stringValue ?? "")")
                }
            }
        }
        return lines.isEmpty ? nil : lines.joined(separator: "\n")
    }
}

/// Stores raw probe JSON under `~/Library/Logs/CodeBridge/` so evidence keeps observed bytes.
enum ProbeReportStore {
    static func persist(_ json: String, probe: String, attribution: String) -> String? {
        let directory = URL(fileURLWithPath: HostIPCPaths.logsDirectory, isDirectory: true)
        let stamp = ProbeReportWriter.timestamp().replacingOccurrences(of: ":", with: "-")
        let url = directory.appendingPathComponent("probe-\(attribution)-\(probe)-\(stamp).json")
        do {
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
            try Data(json.utf8).write(to: url, options: .atomic)
            return url.path
        } catch {
            return nil
        }
    }
}
