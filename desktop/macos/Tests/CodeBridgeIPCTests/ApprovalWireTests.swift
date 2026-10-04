import XCTest

@testable import CodeBridgeIPC

/// Approval + notification wire shapes (frozen schema/hostipc/v1/approval.json,
/// notify.json) and the HostIPCSession notification sink.
final class NotificationSinkTests: XCTestCase {
    /// A session with a diagnostics configuration (no signing identity needed) so
    /// the frame path can be exercised without a live socket.
    private func makeSession(
        sink: @escaping (JSONRPCNotification) -> Void
    ) -> HostIPCSession {
        let configuration = HostIPCSession.Configuration(
            role: HostIPCRole.diagnostics,
            expectedDaemon: nil,
            allowUnverifiedPeer: true,
            onNotification: sink
        )
        return HostIPCSession(configuration: configuration)
    }

    func testNotifyPostReachesSink() throws {
        var received: [JSONRPCNotification] = []
        let session = makeSession { received.append($0) }

        let payload = Data(#"""
        {"jsonrpc":"2.0","method":"notify.post","params":{"notification_id":"ntf_1","kind":"approval","title":"Approval needed","body":"computer.input on com.apple.TextEdit","approval_id":"ap_1"}}
        """#.utf8)
        try session.handleInboundJSONForTesting(payload)

        XCTAssertEqual(received.count, 1)
        XCTAssertEqual(received.first?.method, HostIPCNotificationMethod.notifyPost)
        let post = try XCTUnwrap(received.first.flatMap(NotifyPostParams.decode))
        XCTAssertEqual(post.kind, HostIPCNotificationKind.approval)
        XCTAssertEqual(post.title, "Approval needed")
        XCTAssertEqual(post.approval_id, "ap_1")
        XCTAssertEqual(post.notification_id, "ntf_1")
    }

    func testUnknownNotificationMethodIsIgnored() throws {
        var received: [JSONRPCNotification] = []
        let session = makeSession { received.append($0) }

        try session.handleInboundJSONForTesting(
            Data(#"{"jsonrpc":"2.0","method":"totally.unknown","params":{}}"#.utf8)
        )

        XCTAssertTrue(received.isEmpty, "an unknown notification method must not reach the sink")
    }

    func testResponseFrameIsNotDeliveredToSink() throws {
        var received: [JSONRPCNotification] = []
        let session = makeSession { received.append($0) }

        try session.handleInboundJSONForTesting(
            Data(#"{"jsonrpc":"2.0","id":7,"result":{"ok":true}}"#.utf8)
        )

        XCTAssertTrue(received.isEmpty)
    }

    func testMalformedNotificationIsIgnored() throws {
        var received: [JSONRPCNotification] = []
        let session = makeSession { received.append($0) }

        try session.handleInboundJSONForTesting(
            Data(#"{"jsonrpc":"2.0","method":"notify.post"}"#.utf8)
        )

        // A notify.post without params still decodes (all fields optional) but is
        // delivered as-is; the consumer ignores a post with no kind.
        XCTAssertEqual(received.count, 1)
        XCTAssertNil(received.first.flatMap(NotifyPostParams.decode)?.kind)
    }
}

final class NotifyPostDecodeTests: XCTestCase {
    func testDecodesApprovalPost() {
        let notification = JSONRPCNotification(
            method: HostIPCNotificationMethod.notifyPost,
            params: .object([
                "notification_id": .string("ntf_2"),
                "kind": .string("approval"),
                "title": .string("Approval needed"),
                "body": .string("computer.input"),
                "approval_id": .string("ap_2"),
            ])
        )
        let post = NotifyPostParams.decode(notification)
        XCTAssertEqual(post?.notification_id, "ntf_2")
        XCTAssertEqual(post?.kind, "approval")
        XCTAssertEqual(post?.approval_id, "ap_2")
    }

    func testApprovalIDIsOptional() {
        let notification = JSONRPCNotification(
            method: HostIPCNotificationMethod.notifyPost,
            params: .object(["kind": .string("run"), "title": .string("Run finished")])
        )
        let post = NotifyPostParams.decode(notification)
        XCTAssertEqual(post?.kind, "run")
        XCTAssertNil(post?.approval_id)
    }

    func testUnknownMethodIsIgnored() {
        let notification = JSONRPCNotification(
            method: "some.future.notification",
            params: .object(["kind": .string("approval")])
        )
        XCTAssertNil(NotifyPostParams.decode(notification))
    }

    func testNonObjectParamsAreIgnored() {
        XCTAssertNil(NotifyPostParams.decode(JSONRPCNotification(method: "notify.post", params: .string("nope"))))
        XCTAssertNil(NotifyPostParams.decode(JSONRPCNotification(method: "notify.post", params: nil)))
    }
}

final class ApprovalDecisionWireTests: XCTestCase {
    func testDecisionParamsEncodeFrozenSchemaShape() throws {
        let params = ApprovalDecisionParams(approvalID: "ap_1", decision: .allow, scope: .session)
        let value = try JSONValue.from(params)

        XCTAssertEqual(value["approval_id"]?.stringValue, "ap_1")
        XCTAssertEqual(value["decision"]?.stringValue, "allow")
        XCTAssertEqual(value["scope"]?.stringValue, "session")
        XCTAssertNil(value["note"], "an absent note must be omitted, not encoded as null")
    }

    func testDecisionParamsCarryNoteWhenPresent() throws {
        let params = ApprovalDecisionParams(approvalID: "ap_2", decision: .deny, scope: .once, note: "denied by operator")
        let value = try JSONValue.from(params)

        XCTAssertEqual(value["decision"]?.stringValue, "deny")
        XCTAssertEqual(value["scope"]?.stringValue, "once")
        XCTAssertEqual(value["note"]?.stringValue, "denied by operator")
    }

    func testDecisionParamsDecodeFromFrozenSchemaShape() throws {
        let raw = Data(#"{"approval_id":"ap_3","decision":"allow","scope":"always","note":"ok"}"#.utf8)
        let params = try JSONValue.decode(from: raw).decoded(as: ApprovalDecisionParams.self)
        XCTAssertEqual(params.approval_id, "ap_3")
        XCTAssertEqual(params.decision, .allow)
        XCTAssertEqual(params.scope, .always)
        XCTAssertEqual(params.note, "ok")
    }

    func testDecisionResultDecodesFrozenShape() throws {
        let raw = Data(#"{"approval_id":"ap_1","decision":"allow","scope":"once","status":"approved"}"#.utf8)
        let result = try JSONValue.decode(from: raw).decoded(as: ApprovalDecisionResult.self)
        XCTAssertEqual(result.approval_id, "ap_1")
        XCTAssertEqual(result.decision, .allow)
        XCTAssertEqual(result.scope, .once)
        XCTAssertEqual(result.status, "approved")
    }

    func testDecisionResultToleratesOmittedScopeAndStatus() throws {
        // The daemon marks both omitempty; a missing one must never fail the read.
        let raw = Data(#"{"approval_id":"ap_1","decision":"deny"}"#.utf8)
        let result = try JSONValue.decode(from: raw).decoded(as: ApprovalDecisionResult.self)
        XCTAssertEqual(result.approval_id, "ap_1")
        XCTAssertEqual(result.decision, .deny)
        XCTAssertNil(result.scope)
        XCTAssertNil(result.status)
    }

    func testMethodNamesMatchFrozenTable() {
        XCTAssertEqual(HostIPCMethod.approvalDecision, "approval.decision")
        XCTAssertEqual(HostIPCMethod.notifyPost, "notify.post")
        XCTAssertEqual(HostIPCNotificationMethod.known, ["notify.post"])
    }
}

final class PendingApprovalDecodeTests: XCTestCase {
    func testDecodesRuntimeHealthSummary() throws {
        // Exact shape landed by the daemon: approval_id, verb, selector,
        // session_id, summary, expires_at.
        let raw = Data(#"""
        {"approval_id":"ap_123456789","verb":"computer.input","selector":"com.apple.TextEdit","session_id":"ses_1","summary":"type text","expires_at":"2026-10-04T00:00:00Z"}
        """#.utf8)
        let value = try JSONValue.decode(from: raw)
        let pending = try XCTUnwrap(PendingApproval.decode(value))

        XCTAssertEqual(pending.approvalID, "ap_123456789")
        XCTAssertEqual(pending.shortID, "ap_12345")
        XCTAssertEqual(pending.verb, "computer.input")
        XCTAssertEqual(pending.selector, "com.apple.TextEdit")
        XCTAssertEqual(pending.expiresAt, "2026-10-04T00:00:00Z")
    }

    func testRejectsEntriesWithoutANonEmptyID() {
        XCTAssertNil(PendingApproval.decode(.object(["verb": .string("computer.input")])))
        XCTAssertNil(PendingApproval.decode(.object(["approval_id": .string("")])))
    }

    func testDecodesMinimalEntry() throws {
        let pending = try XCTUnwrap(PendingApproval.decode(.object(["approval_id": .string("ap_1")])))
        XCTAssertEqual(pending.verb, "unknown")
        XCTAssertNil(pending.selector)
        XCTAssertNil(pending.expiresAt)
    }
}
