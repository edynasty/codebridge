import Foundation

public struct NativeComputerGrantRecord: Codable, Equatable, Sendable {
    public var grant_id: String
    public var caller_class: String
    public var principal_id: String
    public var principal_label: String
    public var can_observe: Bool
    public var can_input: Bool
    public var displays: [String]
    public var app_selectors: [String]
    public var created_at: String
    public var revoked_at: String?
    public var revoke_reason: String?

    private static let zeroTime = "0001-01-01T00:00:00Z"

    public var live: Bool {
        revoked_at == nil || revoked_at == Self.zeroTime || revoked_at?.isEmpty == true
    }

    public func validate() throws {
        guard grant_id.hasPrefix("ncg_"),
              principal_id.utf8.count <= 512,
              can_observe,
              !displays.isEmpty,
              !app_selectors.isEmpty,
              revoked_at.map({ $0.isEmpty || $0 == Self.zeroTime || ApprovalDisplay.date($0) != nil }) ?? true else {
            throw ApprovalManagementError.invalid("Invalid desktop-access status")
        }
    }
}

public struct NativeComputerTrustStatus: Codable, Equatable, Sendable {
    public var principal_id: String?
    public var principal_label: String?
    public var generation: UInt64
    public var grants: [NativeComputerGrantRecord]

    public var liveGrant: NativeComputerGrantRecord? {
        grants.first { $0.live }
    }

    public func validate() throws {
        guard generation < UInt64.max, grants.count <= 200 else {
            throw ApprovalManagementError.invalid("Invalid desktop-access status")
        }
        try grants.forEach { try $0.validate() }
    }
}

public struct NativeComputerTrustClient {
    public var socketPath: String
    public init(socketPath: String = HostIPCPaths.socketPath) { self.socketPath = socketPath }

    public func status(callerClass: String = "remote_ai", principalID: String? = nil) throws -> NativeComputerTrustStatus {
        var args: [String: JSONValue] = ["caller_class": .string(callerClass)]
        if let principalID, !principalID.isEmpty { args["principal_id"] = .string(principalID) }
        return try command("native_computer_trust_status", args: args)
    }

    public func grant(input: Bool, displays: [String] = ["*"], appSelectors: [String] = ["*"], callerClass: String = "remote_ai", principalID: String? = nil) throws -> NativeComputerGrantRecord {
        var args: [String: JSONValue] = [
            "caller_class": .string(callerClass), "can_input": .bool(input),
            "displays": .array(displays.map(JSONValue.string)),
            "app_selectors": .array(appSelectors.map(JSONValue.string)),
            "confirm_desktop_access": .bool(true), "confirm_input_control": .bool(input),
        ]
        if let principalID, !principalID.isEmpty { args["principal_id"] = .string(principalID) }
        return try command("native_computer_trust_grant", args: args)
    }

    public func revoke(grantID: String) throws -> NativeComputerGrantRecord {
        try command("native_computer_trust_revoke", args: ["grant_id": .string(grantID)])
    }

    private func command<T: Decodable>(_ name: String, args: [String: JSONValue]) throws -> T {
        let client = HostIPCClient(configuration: .init(socketPath: socketPath, role: HostIPCRole.app,
                                                       capabilities: ["host", "runtime"], timeout: 30))
        defer { client.close() }
        _ = try client.connect()
        let response = try client.runtimeCommand(name, args: .object(args))
        guard response["command"]?.stringValue == name, response["ok"]?.boolValue == true,
              let detail = response["detail"] else {
            throw ApprovalManagementError.invalid("Signed owner desktop command was not confirmed")
        }
        let result = try detail.decoded(as: T.self)
        if let status = result as? NativeComputerTrustStatus { try status.validate() }
        return result
    }
}
