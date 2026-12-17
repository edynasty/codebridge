import XCTest
@testable import CodeBridgeIPC

final class RuntimeDotMessagesTests: XCTestCase {
    func testDecodesDotMessagesWithOptionalFieldsOmitted() throws {
        let json = #"""
        {
          "messages": [
            {
              "seq": 2,
              "message_id": "msg_inbound_2",
              "direction": "inbound",
              "channel": "code",
              "task_id": "task_abc",
              "sender": "dot:reviewer",
              "status": "completed",
              "summary": "Review finished with 0 blockers.",
              "payload": {"files": ["a.go", "b.go"], "passed": true},
              "created_ms": 1797300000000,
              "created_at": "2026-12-15T02:00:00Z"
            },
            {
              "seq": 1,
              "message_id": "msg_outbound_1",
              "direction": "outbound",
              "channel": "default",
              "summary": "Please review PR #42",
              "created_ms": 1797299990000,
              "created_at": "2026-12-15T01:59:50Z"
            }
          ],
          "latest_seq": 2
        }
        """#
        let decoded = try JSONDecoder().decode(DotMessagesResponse.self, from: Data(json.utf8))
        XCTAssertEqual(decoded.latest_seq, 2)
        XCTAssertEqual(decoded.messages.count, 2)

        let inbound = decoded.messages[0]
        XCTAssertTrue(inbound.isInbound)
        XCTAssertEqual(inbound.sender, "dot:reviewer")
        XCTAssertEqual(inbound.status, "completed")
        XCTAssertNotNil(inbound.formattedPayloadJSON)
        XCTAssertTrue(inbound.formattedPayloadJSON?.contains("\"passed\" : true") == true || inbound.formattedPayloadJSON?.contains("\"passed\": true") == true)

        let outbound = decoded.messages[1]
        XCTAssertTrue(outbound.isOutbound)
        XCTAssertEqual(outbound.task_id, "")
        XCTAssertEqual(outbound.delivered_count, 0)
        XCTAssertNil(outbound.formattedPayloadJSON)
    }

    func testDecodesSubscriptionsAndExtractsFiltersAndHostWithoutSecrets() throws {
        let json = #"""
        {
          "subscriptions": [
            {
              "id": "sub_01",
              "caller_class": "remote_ai",
              "principal_id": "tunnel:owner",
              "event_name": "host.message",
              "arguments": {"channel": "code", "target": "reviewer"},
              "callback_url": "https://chatgpt.com/backend-api/mcp/events/hook",
              "expires_at": "2026-12-16T02:00:00Z",
              "expired": false,
              "created_at": "2026-12-15T02:00:00Z",
              "updated_at": "2026-12-15T02:00:00Z",
              "last_delivery_status": 202,
              "delivery_count": 3
            }
          ]
        }
        """#
        let decoded = try JSONDecoder().decode(DotSubscriptionsResponse.self, from: Data(json.utf8))
        XCTAssertEqual(decoded.subscriptions.count, 1)
        let sub = decoded.subscriptions[0]
        XCTAssertEqual(sub.id, "sub_01")
        XCTAssertEqual(sub.channelFilter, "code")
        XCTAssertEqual(sub.targetFilter, "reviewer")
        XCTAssertEqual(sub.callbackHost, "chatgpt.com")
        XCTAssertEqual(sub.last_delivery_status, 202)
        XCTAssertEqual(sub.delivery_count, 3)
        XCTAssertFalse(sub.expired)
    }

    func testDecodesDotSendResultAndNotifyPayload() throws {
        let sendJSON = #"""
        {
          "message_id": "msg_out_9",
          "seq": 9,
          "task_id": "task_99",
          "channel": "default",
          "event_id": "evt_99",
          "matched_subscriptions": 1,
          "delivered": 1,
          "failed": 0,
          "deliveries": [
            {"subscription_id": "sub_01", "accepted": true, "status": 202, "attempts": 1}
          ]
        }
        """#
        let send = try JSONDecoder().decode(DotSendResult.self, from: Data(sendJSON.utf8))
        XCTAssertEqual(send.message_id, "msg_out_9")
        XCTAssertEqual(send.delivered, 1)
        XCTAssertEqual(send.deliveries.first?.subscription_id, "sub_01")
        XCTAssertEqual(send.deliveries.first?.accepted, true)

        let note = JSONRPCNotification(
            method: HostIPCNotificationMethod.notifyPost,
            params: .object([
                "kind": .string(HostIPCNotificationKind.hostMessageReceived),
                "title": .string("Message (reviewer) · completed"),
                "body": .string("All checks green"),
                "message_id": .string("msg_in_10"),
                "seq": .int(10),
                "channel": .string("code"),
                "task_id": .string("task_99"),
                "sender": .string("reviewer"),
                "status": .string("completed"),
                "at": .string("2026-12-15T02:05:00Z"),
            ])
        )
        let payload = try XCTUnwrap(DotMessageNotifyPayload.decode(note))
        XCTAssertEqual(payload.message_id, "msg_in_10")
        XCTAssertEqual(payload.seq, 10)
        XCTAssertEqual(payload.task_id, "task_99")
        XCTAssertEqual(payload.status, "completed")

        let unrelated = JSONRPCNotification(
            method: HostIPCNotificationMethod.notifyPost,
            params: .object(["kind": .string(HostIPCNotificationKind.run)])
        )
        XCTAssertNil(DotMessageNotifyPayload.decode(unrelated))
    }

    func testDecodeStaticWebhooksAndTestResult() throws {
        let listJSON = #"""
        {
          "webhooks": [
            {
              "id": "wh_abc123",
              "name": "My Dot Bot",
              "url": "https://dot.example.com/hook",
              "has_secret": true,
              "channel": "runs",
              "target": "planner",
              "enabled": true,
              "created_at": "2026-12-17T10:00:00Z",
              "updated_at": "2026-12-17T10:05:00Z",
              "last_status": 200,
              "last_error": "",
              "last_delivered_at": "2026-12-17T10:06:00Z"
            }
          ]
        }
        """#
        let resp = try JSONDecoder().decode(MessageWebhooksResponse.self, from: Data(listJSON.utf8))
        XCTAssertEqual(resp.webhooks.count, 1)
        let wh = try XCTUnwrap(resp.webhooks.first)
        XCTAssertEqual(wh.id, "wh_abc123")
        XCTAssertEqual(wh.name, "My Dot Bot")
        XCTAssertTrue(wh.has_secret)
        XCTAssertEqual(wh.channel, "runs")
        XCTAssertEqual(wh.target, "planner")
        XCTAssertEqual(wh.urlHost, "dot.example.com")
        XCTAssertEqual(wh.last_status, 200)

        let testJSON = #"""
        {
          "webhook_id": "wh_abc123",
          "name": "My Dot Bot",
          "accepted": true,
          "status": 204,
          "attempts": 1,
          "duration_ms": 42
        }
        """#
        let testRes = try JSONDecoder().decode(MessageWebhookTestResult.self, from: Data(testJSON.utf8))
        XCTAssertEqual(testRes.webhook_id, "wh_abc123")
        XCTAssertTrue(testRes.accepted)
        XCTAssertEqual(testRes.status, 204)
        XCTAssertEqual(testRes.duration_ms, 42)
    }
}
