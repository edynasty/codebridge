import Foundation

/// Host IPC v1 approval + notification wire shapes.
///
/// Frozen with `codebridged` (schema/hostipc/v1/approval.json, notify.json).
/// These types describe bytes only; they carry no authority. A notification
/// never widens anything: the app refreshes its read-only view, and every
/// decision is a human click sent back as an `approval.decision` request that
/// the daemon validates against its own store. Unknown fields are ignored so a
/// daemon-side additive change cannot break the app.

/// Notification methods the daemon may broadcast (notify.json / methods.json).
public enum HostIPCNotificationMethod {
    public static let notifyPost = "notify.post"
    public static let approvalPresent = "approval.present"
    public static let approvalCancel = "approval.cancel"

    /// The methods the frozen table marks `daemon_to_app_notification` and that
    /// therefore reach the session's notification sink. An unknown notification
    /// method is ignored (unknown fails closed).
    public static let known: Set<String> = [notifyPost]
}

/// `notify.post` kinds (notify.json#/$defs/postParams.kind).
public enum HostIPCNotificationKind {
    public static let run = "run"
    public static let approval = "approval"
    public static let computer = "computer"
    public static let system = "system"
}

/// Frozen approval scope values (approval.json#/$defs/scope).
public enum ApprovalScope: String, Codable, CaseIterable, Sendable {
    case once
    case session
    case project
    case always
}

/// Frozen approval decision values (approval.json#/$defs/decision).
public enum ApprovalDecision: String, Codable, Sendable {
    case allow
    case deny
}

/// `approval.decision` params (app -> daemon), per approval.json#/$defs/decisionParams.
public struct ApprovalDecisionParams: Codable, Equatable, Sendable {
    public var approval_id: String
    public var decision: ApprovalDecision
    public var scope: ApprovalScope
    public var note: String?

    public init(approvalID: String, decision: ApprovalDecision, scope: ApprovalScope, note: String? = nil) {
        self.approval_id = approvalID
        self.decision = decision
        self.scope = scope
        self.note = note
    }
}

/// `approval.decision` result, per approval.json#/$defs/decisionResult. The
/// daemon marks `scope` omitempty (and adds `status`), so both decode as
/// optional and a missing one never fails the read.
public struct ApprovalDecisionResult: Codable, Equatable, Sendable {
    public var approval_id: String
    public var decision: ApprovalDecision
    public var scope: ApprovalScope?
    public var status: String?

    public init(
        approvalID: String,
        decision: ApprovalDecision,
        scope: ApprovalScope? = nil,
        status: String? = nil
    ) {
        self.approval_id = approvalID
        self.decision = decision
        self.scope = scope
        self.status = status
    }
}

/// Minimally decoded `notify.post` params (notify.json#/$defs/postParams).
///
/// Only the fields the menu needs are modelled; every field is optional so a
/// daemon that omits one (or adds one) never fails the read. `approval_id` is
/// present only for approval-related posts.
public struct NotifyPostParams: Codable, Equatable, Sendable {
    public var notification_id: String?
    public var kind: String?
    public var title: String?
    public var body: String?
    public var approval_id: String?

    public init(
        notificationID: String? = nil,
        kind: String? = nil,
        title: String? = nil,
        body: String? = nil,
        approvalID: String? = nil
    ) {
        self.notification_id = notificationID
        self.kind = kind
        self.title = title
        self.body = body
        self.approval_id = approvalID
    }

    /// Decodes a `notify.post` notification's params. Returns nil for any other
    /// method (unknown notifications are ignored) and for params that are not
    /// an object.
    public static func decode(_ notification: JSONRPCNotification) -> NotifyPostParams? {
        guard notification.method == HostIPCNotificationMethod.notifyPost,
              let params = notification.params,
              params.objectValue != nil
        else { return nil }
        return try? params.decoded(as: NotifyPostParams.self)
    }
}

/// One pending approval as reported by `runtime.health` (read-only view).
///
/// Field names follow the frozen `approval.present` params shape
/// (approval.json#/$defs/presentParams): approval_id, verb, selector,
/// requested_scope, summary, expires_at.
public struct PendingApproval: Equatable, Sendable {
    public var approvalID: String
    public var verb: String
    public var selector: String?
    public var requestedScope: ApprovalScope?
    public var summary: String?
    public var expiresAt: String?

    public init(
        approvalID: String,
        verb: String,
        selector: String? = nil,
        requestedScope: ApprovalScope? = nil,
        summary: String? = nil,
        expiresAt: String? = nil
    ) {
        self.approvalID = approvalID
        self.verb = verb
        self.selector = selector
        self.requestedScope = requestedScope
        self.summary = summary
        self.expiresAt = expiresAt
    }

    /// Lenient decode of one `runtime.health` approvals[] entry. Unknown keys are
    /// ignored; an entry without a non-empty id is not a pending approval.
    public static func decode(_ value: JSONValue) -> PendingApproval? {
        guard let approvalID = value["approval_id"]?.stringValue ?? value["id"]?.stringValue,
              !approvalID.isEmpty
        else { return nil }
        let scope = (value["requested_scope"]?.stringValue ?? value["scope"]?.stringValue)
            .flatMap(ApprovalScope.init(rawValue:))
        return PendingApproval(
            approvalID: approvalID,
            verb: value["verb"]?.stringValue ?? "unknown",
            selector: value["selector"]?.stringValue,
            requestedScope: scope,
            summary: value["summary"]?.stringValue,
            expiresAt: value["expires_at"]?.stringValue
        )
    }

    /// Short id form for the menu (first 8 characters).
    public var shortID: String {
        String(approvalID.prefix(8))
    }
}
