import Foundation

/// Canonical Host IPC locations and Phase 0 environment switches.
///
/// Socket path (frozen with the daemon): `~/Library/Application Support/CodeBridge/run/hostipc.sock`,
/// directory mode 0700. The environment override exists for development and for the Phase 0 smoke
/// runs; nothing else in the app derives paths from the bundle identifier.
public enum HostIPCPaths {
    public static let socketPathEnvironmentKey = "CODEBRIDGE_HOSTIPC_SOCKET"
    /// Client-side only: suppresses this process's own local daemon-peer signature check.
    ///
    /// It does **not** and cannot make `codebridged` accept an unverified peer: the daemon
    /// independently requires a live, signature-verified peer for `role = app` and answers
    /// `-32010 unauthorized_peer` otherwise. The only unsigned path is `role = diagnostics`
    /// (peer-UID only, `local_mcp` class, no `local_ui`, no computer/approval methods).
    public static let allowUnverifiedDaemonPeerEnvironmentKey = "CODEBRIDGE_HOSTIPC_ALLOW_UNVERIFIED_DAEMON_PEER"
    public static let phase0DebugEnvironmentKey = "CODEBRIDGE_PHASE0_DEBUG"
    public static let phase0ProbePathEnvironmentKey = "CODEBRIDGE_PHASE0_PROBE"
    public static let expectedDaemonSigningIdentifierKey = "CODEBRIDGE_EXPECT_DAEMON_SIGNING_ID"
    public static let expectedAppSigningIdentifierKey = "CODEBRIDGE_EXPECT_APP_SIGNING_ID"
    public static let expectedTeamIdentifierKey = "CODEBRIDGE_EXPECT_TEAM_ID"
    /// Sealed Info.plist keys a **signed** bundle uses for its expected daemon peer. Environment
    /// identity overrides are deliberately ignored once the bundle is signed.
    public static let sealedDaemonSigningIdentifierInfoKey = "CodeBridgeExpectedDaemonSigningIdentifier"
    public static let sealedTeamIdentifierInfoKey = "CodeBridgeExpectedTeamIdentifier"

    public static let daemonLaunchAgentLabel = "com.codebridge.daemon"
    public static let daemonLaunchAgentPlistName = "com.codebridge.daemon.plist"
    public static let defaultProbeExecutableName = "codebridge-probe"
    public static let appExecutableName = "CodeBridge"
    public static let daemonExecutableName = "codebridged"

    public static var homeDirectory: String {
        ProcessInfo.processInfo.environment["HOME"] ?? NSHomeDirectory()
    }

    public static var applicationSupportDirectory: String {
        homeDirectory + "/Library/Application Support/CodeBridge"
    }

    /// Fixed local directory for the unpacked CodeBridge Gemini Guardian Chrome extension.
    /// Keeping a stable path lets Chrome preserve the Extension ID and user settings across upgrades.
    public static var chromeExtensionDirectory: String {
        applicationSupportDirectory + "/extensions/gemini-auto-allow"
    }

    public static var runDirectory: String {
        applicationSupportDirectory + "/run"
    }

    public static var defaultSocketPath: String {
        runDirectory + "/hostipc.sock"
    }

    public static var socketPath: String {
        ProcessInfo.processInfo.environment[socketPathEnvironmentKey] ?? defaultSocketPath
    }

    public static var logsDirectory: String {
        homeDirectory + "/Library/Logs/CodeBridge"
    }

    /// 0700 directory for app-written private files (preview ICE config, tunnel API key).
    public static var privateDirectory: String {
        applicationSupportDirectory + "/private"
    }

    /// The canonical control-plane API key file the app writes and hands to the daemon by path.
    /// The key value never crosses Host IPC: `tunnel.configure` carries this path only, and the
    /// daemon passes `--control-plane.api-key file:<path>` to tunnel-client unchanged.
    public static var tunnelAPIKeyPath: String {
        privateDirectory + "/tunnel-api-key"
    }

    /// The canonical 0600 Cloudflare Named Tunnel token file written by the app and handed to
    /// `codebridged` by path only. The token never crosses Host IPC or appears in `ps` argv.
    public static var cloudflareTokenPath: String {
        privateDirectory + "/cf-tunnel-token"
    }

    /// Explicit local opt-in that lets this client continue when it cannot verify the daemon's
    /// signature. It only affects the client's own pre-check; it cannot produce an app session on a
    /// daemon that rejects unverified peers.
    public static var allowsUnverifiedPeer: Bool {
        ProcessInfo.processInfo.environment[allowUnverifiedDaemonPeerEnvironmentKey] == "1"
    }

    public static var phase0DebugEnabled: Bool {
        ProcessInfo.processInfo.environment[phase0DebugEnvironmentKey] == "1"
    }

    /// Expected daemon peer identity for this process.
    ///
    /// Precedence is deliberately asymmetric:
    /// - a **signed** bundle (`CodeBridgeBuildKind == "signed"` and
    ///   `CodeBridgeUnsignedDevBuild == false`) trusts **only** its sealed Info.plist identity
    ///   (`CodeBridgeExpectedDaemonSigningIdentifier` / `CodeBridgeExpectedTeamIdentifier`).
    ///   Environment identity overrides exist for unsigned diagnostics/development and must never
    ///   widen a signed app's peer trust;
    /// - an unsigned build may use the `CODEBRIDGE_EXPECT_*` environment overrides (Phase 0
    ///   diagnostics), and gets no expectation otherwise.
    ///
    /// The socket path override (`CODEBRIDGE_HOSTIPC_SOCKET`) is orthogonal and still applies to
    /// signed bundles: it selects where to connect, never whom to trust.
    public static func expectedDaemonSignature() -> ExpectedPeerSignature? {
        let info = Bundle.main.infoDictionary ?? [:]
        return resolveExpectedDaemonSignature(
            signedBundle: isSignedBundle(info),
            environment: ProcessInfo.processInfo.environment,
            info: info
        )
    }

    /// Pure trust-resolution helper (parameterized so precedence is regression-testable without
    /// mutating the process environment).
    public static func resolveExpectedDaemonSignature(
        signedBundle: Bool,
        environment: [String: String],
        info: [String: Any]
    ) -> ExpectedPeerSignature? {
        let identifier: String?
        let team: String?
        if signedBundle {
            identifier = info[sealedDaemonSigningIdentifierInfoKey] as? String
            team = info[sealedTeamIdentifierInfoKey] as? String
        } else {
            identifier = environment[expectedDaemonSigningIdentifierKey]
            team = environment[expectedTeamIdentifierKey]
        }
        guard let identifier = identifier?.trimmingCharacters(in: .whitespacesAndNewlines),
              !identifier.isEmpty else { return nil }
        let resolvedTeam = team?.trimmingCharacters(in: .whitespacesAndNewlines)
        return ExpectedPeerSignature(signingIdentifier: identifier,
                                     teamIdentifier: resolvedTeam?.isEmpty == false ? resolvedTeam : nil)
    }

    public static func isSignedBundle(_ info: [String: Any] = Bundle.main.infoDictionary ?? [:]) -> Bool {
        info["CodeBridgeBuildKind"] as? String == "signed"
            && info["CodeBridgeUnsignedDevBuild"] as? Bool == false
    }

    /// True ONLY when the running app bundle explicitly declares itself an
    /// `unsigned-dev` bundle with no sealed Apple Team ID.
    /// Never controlled by environment variables, and always false for signed
    /// bundles or bare test harnesses.
    public static func isUnsignedDevBundle(_ info: [String: Any] = Bundle.main.infoDictionary ?? [:]) -> Bool {
        let buildKind = info["CodeBridgeBuildKind"] as? String
        let unsignedFlag = info["CodeBridgeUnsignedDevBuild"] as? Bool
        let sealedTeam = (info[sealedTeamIdentifierInfoKey] as? String)?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return buildKind == "unsigned-dev" && unsignedFlag == true && sealedTeam.isEmpty
    }

    public static func expectedProbePath() -> String? {
        let environment = ProcessInfo.processInfo.environment
        guard let path = environment[phase0ProbePathEnvironmentKey], !path.isEmpty else { return nil }
        return path
    }
}
