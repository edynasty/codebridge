import Foundation

/// Allowlisted inspector metadata, never an execution authority or the private descriptor.
public struct RuntimeDelegateGrant: Codable, Equatable, Sendable {
    public var id: String
    public var verb: String
    public var selector: String
    public var scope: String
    public var session_id: String
    public var project_id: String
    public var expires_at: String

    public func validate() throws {
        try RuntimeDelegateBounds.text([id, verb, scope, session_id, project_id], maximum: 256)
        try RuntimeDelegateBounds.text([selector], maximum: 2048)
        guard !id.isEmpty, !verb.isEmpty, !selector.isEmpty,
              expires_at.utf8.count <= 64, ApprovalDisplay.date(expires_at) != nil else {
            throw RuntimeReadError.incompatible("invalid pinned grant metadata")
        }
    }
}

public struct RuntimeDelegatedAuthority: Codable, Equatable, Sendable {
    public var version: Int
    public var state: String
    public var reason: String
    public var binding_revision: String
    public var browser_session_id: String
    public var profile_id: String
    public var site: String
    public var deadline: String
    public var remaining_seconds: Int
    public var grant: RuntimeDelegateGrant?
    public var affected_run_ids: [String]
    public var affected_run_count: Int
    public var affected_runs_truncated: Bool
    public var can_revoke: Bool

    public func validate() throws {
        try RuntimeDelegateBounds.text([state, binding_revision, browser_session_id, profile_id], maximum: 256)
        try RuntimeDelegateBounds.text([reason], maximum: 1024)
        try RuntimeDelegateBounds.text([site], maximum: 2048)
        try RuntimeDelegateBounds.runIDs(affected_run_ids)
        guard version >= 0, (0...120).contains(remaining_seconds),
              affected_run_count >= affected_run_ids.count,
              affected_runs_truncated ? affected_run_count > affected_run_ids.count : affected_run_count == affected_run_ids.count,
              deadline.utf8.count <= 64, ApprovalDisplay.date(deadline) != nil else {
            throw RuntimeReadError.incompatible("invalid delegated authority bounds, deadline or fanout")
        }
        try grant?.validate()
    }

    var retainedTextBytes: Int {
        var count = state.utf8.count + reason.utf8.count + binding_revision.utf8.count
        count += browser_session_id.utf8.count + profile_id.utf8.count + site.utf8.count + deadline.utf8.count
        count += affected_run_ids.reduce(0) { $0 + $1.utf8.count }
        if let grant {
            count += grant.id.utf8.count + grant.verb.utf8.count + grant.selector.utf8.count + grant.scope.utf8.count
            count += grant.session_id.utf8.count + grant.project_id.utf8.count + grant.expires_at.utf8.count
        }
        return count
    }

    public var isKnown: Bool {
        version == 2 && ["live", "inactive"].contains(state)
            && !binding_revision.isEmpty && !browser_session_id.isEmpty && !profile_id.isEmpty && !site.isEmpty
            && !deadline.hasPrefix("0001-") && grant?.verb == "browser.browse"
            && grant.map { ["session", "project", "always"].contains($0.scope) } == true
    }

    public func canRevoke(run: RuntimeRun) -> Bool {
        guard isKnown, can_revoke, !affected_runs_truncated, let grant,
              grant.verb == "browser.browse", ["session", "project", "always"].contains(grant.scope) else { return false }
        switch grant.scope {
        case "session": return grant.session_id == run.session_id
        case "project": return !run.project_id.isEmpty && grant.project_id == run.project_id
        case "always": return true
        default: return false
        }
    }

    public func sameBinding(as other: RuntimeDelegatedAuthority) -> Bool {
        version == other.version && binding_revision == other.binding_revision
            && browser_session_id == other.browser_session_id && profile_id == other.profile_id
            && site == other.site && deadline == other.deadline && grant == other.grant
    }

    public func grantIsCurrent(serverTime: String) -> Bool {
        guard let grant, let now = ApprovalDisplay.date(serverTime), let expiry = ApprovalDisplay.date(grant.expires_at) else { return false }
        return grant.expires_at.hasPrefix("0001-") || now < expiry
    }

    public func confirmation(run: RuntimeRun) -> String {
        guard let grant else { return "Unknown grant. Refresh required." }
        let fields = [("Selected Run", run.run_id), ("Grant ID", grant.id), ("Verb", grant.verb),
            ("Canonical selector", grant.selector), ("Original scope", grant.scope),
            ("Original Session", grant.session_id.isEmpty ? "All Sessions (not Session-bound)" : grant.session_id),
            ("Original Project", grant.project_id.isEmpty ? "Not Project-bound" : grant.project_id),
            ("Grant expiry", grant.expires_at.hasPrefix("0001-") ? "No expiry" : grant.expires_at),
            ("BrowserSession", browser_session_id), ("Profile", profile_id), ("Canonical site group", site),
            ("Binding revision", binding_revision), ("Run deadline", deadline)]
        return fields.map { $0.0 + ": " + ApprovalDisplay.literal($0.1) }.joined(separator: "\n")
            + "\nEffective grant scope: " + (grant.scope == "always" ? "All Sessions and Projects, irrespective of provenance IDs."
                : grant.scope == "project" ? "All Sessions in the original Project; Session ID is provenance, not a restriction."
                : "Only the original Session.")
            + "\nAffected nonterminal delegated Runs (including queued): \(affected_run_count)\n"
            + (affected_run_ids.isEmpty ? "None in this snapshot." : affected_run_ids.map(ApprovalDisplay.literal).joined(separator: "\n"))
            + "\n\nThis revokes the original grant, not only this task. Other Sessions/Runs within the original scope may be affected; future admissions are blocked. The canonical site group may include subdomains; it is not an exact hostname or network sandbox. Already-admitted page effects cannot be undone. The server revalidates the current scope and drains callbacks; cleanup may remain unknown. No approval or automatic retry is performed."
    }
}

public struct RuntimeModelPolicyStatus: Codable, Equatable, Sendable {
    public var role: String
    public var enabled: Bool
    public var provider: String
    public var model: String
    public var thinking: String
    public var max_task_bytes: Int
    public var max_wall_seconds: Int
    public var binding_revision: String
    public var qualification: String

    public func validate() throws {
        try RuntimeDelegateBounds.text([role, provider, model, thinking, binding_revision, qualification], maximum: 256)
        guard role == "browser_executor", (0...4096).contains(max_task_bytes), (0...120).contains(max_wall_seconds),
              !enabled || (!provider.isEmpty && !model.isEmpty && !thinking.isEmpty && !binding_revision.isEmpty
                && max_task_bytes > 0 && max_wall_seconds > 0), !qualification.isEmpty else {
            throw RuntimeReadError.incompatible("invalid model policy binding or limits")
        }
    }
}

public struct RuntimeCancelResult: Codable, Equatable, Sendable {
    public var run_id: String
    public var status: String
    public var cancel_requested: Bool
    public var cleanup_complete: Bool

    public func validate(runID: String) throws {
        guard run_id == runID, !runID.isEmpty,
              ["queued", "running", "completed", "failed", "cancelled", "timeout", "interrupted"].contains(status),
              !cleanup_complete || ["completed", "failed", "cancelled", "timeout", "interrupted"].contains(status),
              cancel_requested || cleanup_complete else {
            throw RuntimeReadError.incompatible("cancel response has wrong target or uncertain status")
        }
    }
}

public struct RuntimeDelegateRevokeResult: Codable, Equatable, Sendable {
    public var grant_id: String
    public var revoked: Bool
    public var affected_run_ids: [String]
    public var cleanup_complete: Bool

    public func validate(grantID: String) throws {
        try RuntimeDelegateBounds.runIDs(affected_run_ids)
        guard grant_id == grantID, !grantID.isEmpty, revoked else {
            throw RuntimeReadError.incompatible("revoke response has wrong grant or revocation unconfirmed")
        }
    }
}

public struct RuntimeBrowseGrantTarget: Codable, Equatable, Sendable {
    public var grant_id: String
    public var session_id: String
    public var project_id: String
    public var profile_id: String
    public var site: String
    public var scope: String
    public var channel: String
    public var created_at: String
    public var expires_at: String

    public func validate() throws {
        try RuntimeDelegateBounds.text([grant_id, session_id, project_id, profile_id], maximum: 256)
        try RuntimeDelegateBounds.text([site], maximum: 512)
        guard !grant_id.isEmpty, session_id.hasPrefix("ses_"), project_id.hasPrefix("prj_"),
              profile_id.hasPrefix("bpr_"), profile_id.utf8.count == 36,
              ["session", "project", "always"].contains(scope), ["local_ui", "remote_human"].contains(channel),
              created_at.utf8.count <= 64, expires_at.utf8.count <= 64,
              ApprovalDisplay.date(created_at) != nil, ApprovalDisplay.date(expires_at) != nil,
              !created_at.hasPrefix("0001-"), !site.isEmpty else {
            throw RuntimeReadError.incompatible("unknown exact browse grant identity")
        }
    }

    var arguments: JSONValue {
        .object(["grant_id": .string(grant_id), "session_id": .string(session_id),
                 "project_id": .string(project_id), "profile_id": .string(profile_id), "site": .string(site),
                 "scope": .string(scope), "channel": .string(channel),
                 "created_at": .string(created_at), "expires_at": .string(expires_at)])
    }
}

public struct RuntimeBrowseGrantStatus: Codable, Equatable, Sendable {
    public var target: RuntimeBrowseGrantTarget
    public var session_status: String
    public var state: String
    public var revoked_at: String
    public var affected_run_ids: [String]
    public var affected_run_count: Int
    public var affected_runs_truncated: Bool

    public func validate() throws {
        try target.validate()
        try RuntimeDelegateBounds.runIDs(affected_run_ids)
        guard ["open", "closed", "archived"].contains(session_status), ["active", "expired", "revoked"].contains(state),
              revoked_at.utf8.count <= 64, ApprovalDisplay.date(revoked_at) != nil,
              affected_run_count >= affected_run_ids.count,
              affected_runs_truncated ? affected_run_count > affected_run_ids.count : affected_run_count == affected_run_ids.count else {
            throw RuntimeReadError.incompatible("unknown browse grant lifecycle or impact")
        }
    }

    public var confirmation: String {
        let t = target
        let fields = [("Grant", t.grant_id), ("Verb", "browser.browse"), ("Original Session", t.session_id),
            ("Original Project", t.project_id), ("Session lifecycle", session_status), ("Authority lifecycle", state),
            ("Profile", t.profile_id), ("Canonical site group", t.site), ("Original scope", t.scope),
            ("Channel", t.channel), ("Created", t.created_at), ("Expiry", t.expires_at), ("Revoked", revoked_at)]
        return fields.map { $0.0 + ": " + ApprovalDisplay.literal($0.1) }.joined(separator: "\n")
            + "\nEffective scope: " + (t.scope == "always" ? "All Sessions and Projects; provenance is not a restriction."
                : t.scope == "project" ? "All Sessions in this Project; Session is provenance." : "Only this Session.")
            + "\nAffected nonterminal delegated Runs (including queued): \(affected_run_count)"
            + (affected_runs_truncated ? " — TRUNCATED; cannot confirm." : "")
            + "\n" + affected_run_ids.map(ApprovalDisplay.literal).joined(separator: "\n")
            + "\n\nNo Run pin is required. Revoke permanently retires this exact grant, including after Session close or expiry. It does not revoke a replacement grant. The canonical site group may include subdomains; it is not an exact hostname or network sandbox. Already-admitted effects cannot be undone. No permission is granted and no execution is started."
    }
}

public struct RuntimeBrowseGrantsPage: Codable, Equatable, Sendable {
    public var grants: [RuntimeBrowseGrantStatus]
    public var next_after: String
    public var has_more: Bool
    public var unsupported_count: Int

    public func validate(after: String?) throws {
        guard (0...100).contains(unsupported_count), grants.count + unsupported_count <= 100,
              Set(grants.map { $0.target.grant_id }).count == grants.count,
              next_after.utf8.count <= 256, has_more ? !next_after.isEmpty && next_after != after : next_after.isEmpty else {
            throw RuntimeReadError.incompatible("invalid browse grant page bounds or cursor")
        }
        for grant in grants { try grant.validate() }
    }
}

/// Explicit signed operator controls. No caller identity, selector or approval is supplied by the UI.
public struct RuntimeDelegateClient {
    public var socketPath: String
    public init(socketPath: String = HostIPCPaths.socketPath) { self.socketPath = socketPath }

    public func modelPolicyStatus() throws -> RuntimeModelPolicyStatus {
        let status: RuntimeModelPolicyStatus = try command("model_policy_status", args: [:])
        try status.validate()
        return status
    }

    public func cancel(runID: String) throws -> RuntimeCancelResult {
        try RuntimeDelegateBounds.runIDs([runID])
        let result: RuntimeCancelResult = try command("run_cancel", args: ["run_id": .string(runID)])
        try result.validate(runID: runID)
        return result
    }

    public func revoke(runID: String, grantID: String) throws -> RuntimeDelegateRevokeResult {
        try RuntimeDelegateBounds.runIDs([runID, grantID], unique: false)
        let result: RuntimeDelegateRevokeResult = try command("browser_delegate_revoke", args: [
            "run_id": .string(runID), "grant_id": .string(grantID)
        ])
        try result.validate(grantID: grantID)
        return result
    }

    public func browseGrants(after: String? = nil) throws -> RuntimeBrowseGrantsPage {
        if let after { try RuntimeDelegateBounds.text([after], maximum: 256) }
        let page: RuntimeBrowseGrantsPage = try command("browser_grants_status", args: after.map { ["after": .string($0)] } ?? [:])
        try page.validate(after: after)
        return page
    }

    public func revokeBrowseGrant(_ status: RuntimeBrowseGrantStatus) throws -> RuntimeDelegateRevokeResult {
        try status.validate()
        guard !status.affected_runs_truncated else { throw RuntimeReadError.failed("Refresh required: impact is truncated.") }
        let result: RuntimeDelegateRevokeResult = try command("browser_grant_revoke", args: [
            "target": status.target.arguments, "affected_run_ids": .array(status.affected_run_ids.map { .string($0) })])
        try result.validate(grantID: status.target.grant_id)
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
            throw RuntimeReadError.failed("Signed operator command refused, unsupported or unconfirmed: \(name)")
        }
        do { return try detail.decoded(as: T.self) }
        catch { throw RuntimeReadError.incompatible(String(describing: error)) }
    }
}

enum RuntimeDelegateBounds {
    static func text(_ values: [String], maximum: Int) throws {
        guard values.allSatisfy({ $0.utf8.count <= maximum }) else {
            throw RuntimeReadError.incompatible("delegated metadata exceeds display bounds")
        }
    }
    static func runIDs(_ ids: [String], unique: Bool = true) throws {
        guard ids.count <= 100, ids.allSatisfy({ !$0.isEmpty && $0.utf8.count <= 256 }),
              !unique || Set(ids).count == ids.count else {
            throw RuntimeReadError.incompatible("invalid or oversized delegated Run/Grant IDs")
        }
    }
}

public enum RuntimeDelegateAction: String, Sendable { case cancel, revoke }

public struct RuntimeDelegateControlTicket: Equatable, Sendable {
    public let id: UUID
    public let generation: UUID
    public let action: RuntimeDelegateAction
    public let run: RuntimeRun
    public let authority: RuntimeDelegatedAuthority

    public static func sameBinding(_ lhs: RuntimeRun, _ rhs: RuntimeRun) -> Bool {
        lhs.run_id == rhs.run_id && lhs.session_id == rhs.session_id && lhs.project_id == rhs.project_id
            && lhs.role == rhs.role && lhs.provider == rhs.provider && lhs.model == rhs.model
            && lhs.thinking == rhs.thinking && lhs.deadline == rhs.deadline
    }
}
