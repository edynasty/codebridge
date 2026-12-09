import Foundation

/// Operator tunnel wire shapes, frozen by schema/hostipc/v1/tunnel.json.
///
/// Both shapes carry non-secret references only: the control-plane tunnel identifier and the path
/// of a 0600 file holding the API key. The key value is never a Host IPC field — the app writes it
/// to `HostIPCPaths.tunnelAPIKeyPath` itself.
public struct TunnelStatusResult: Codable, Equatable, Sendable {
    public var configured: Bool
    public var supervised: Bool
    public var state: String
    public var pid: Int?
    public var restarts: Int
    public var last_error: String?
    public var tunnel_id: String?
    public var api_key_file: String?
    public var binary: String?
    /// "override" when the durable app-authored target is in effect, "launchd" when the
    /// LaunchAgent environment is, "none" when neither sets a tunnel identifier.
    public var source: String

    public init(
        configured: Bool,
        supervised: Bool,
        state: String,
        pid: Int? = nil,
        restarts: Int = 0,
        lastError: String? = nil,
        tunnelID: String? = nil,
        apiKeyFile: String? = nil,
        binary: String? = nil,
        source: String
    ) {
        self.configured = configured
        self.supervised = supervised
        self.state = state
        self.pid = pid
        self.restarts = restarts
        self.last_error = lastError
        self.tunnel_id = tunnelID
        self.api_key_file = apiKeyFile
        self.binary = binary
        self.source = source
    }
}

public struct TunnelConfigureParams: Codable, Equatable, Sendable {
    public var tunnel_id: String
    public var api_key_file: String

    public init(tunnelID: String, apiKeyFile: String) {
        self.tunnel_id = tunnelID
        self.api_key_file = apiKeyFile
    }
}
