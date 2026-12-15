import AppKit
import CodeBridgeIPC
import XCTest
@testable import CodeBridgeApp

final class DotMessagesViewModelTests: XCTestCase {
    func testRefreshSortsChronologicallyAndDerivesChannelsAndSubagents() {
        let m2 = DotMessageRecord(
            seq: 2,
            message_id: "msg_2",
            direction: "inbound",
            channel: "code",
            task_id: "task_1",
            sender: "dot:reviewer",
            status: "completed",
            summary: "Done",
            created_ms: 2000,
            created_at: "2026-12-15T02:01:00Z"
        )
        let m1 = DotMessageRecord(
            seq: 1,
            message_id: "msg_1",
            direction: "outbound",
            channel: "code",
            task_id: "task_1",
            target_subagent: "reviewer",
            sender: "codebridge_app",
            status: "dispatched",
            summary: "Please inspect",
            delivered_count: 1,
            created_ms: 1000,
            created_at: "2026-12-15T02:00:00Z"
        )
        let sub = DotSubscriptionRecord(
            id: "sub_1",
            arguments: ["channel": .string("ops"), "target_subagent": .string("planner")],
            callback_url: "https://chatgpt.com/hook",
            expired: false
        )

        let exp = expectation(description: "refreshed")
        let vm = DotMessagesViewModel(
            fetchMessages: { _, _, _, _, _ in
                DotMessagesResponse(messages: [m2, m1], latest_seq: 2)
            },
            fetchSubscriptions: { _ in
                defer { DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { exp.fulfill() } }
                return DotSubscriptionsResponse(subscriptions: [sub])
            },
            sendMessage: { _ in DotSendResult(message_id: "unused") },
            deleteSubscription: { id in DotSubscriptionDeleteResult(subscription_id: id, deleted: true) },
            worker: DispatchQueue(label: "test.dot.vm.refresh")
        )

        vm.refresh()
        wait(for: [exp], timeout: 3.0)

        XCTAssertEqual(vm.messages.map(\.message_id), ["msg_1", "msg_2"])
        XCTAssertEqual(vm.latestSeq, 2)
        XCTAssertEqual(vm.activeSubscriptionCount, 1)
        XCTAssertEqual(vm.availableChannels, ["default", "ops", "code"])
        XCTAssertEqual(vm.availableSubagents, ["planner", "reviewer"])
        XCTAssertNil(vm.loadError)
    }

    func testSendClearsDraftOnSuccessAndPreservesDraftOnFailure() {
        var sentRequests: [DotSendRequest] = []
        var shouldFail = false
        let successExp = expectation(description: "send success")
        let failExp = expectation(description: "send failure")

        let vm = DotMessagesViewModel(
            fetchMessages: { _, _, _, _, _ in DotMessagesResponse() },
            fetchSubscriptions: { _ in DotSubscriptionsResponse() },
            sendMessage: { req in
                sentRequests.append(req)
                if shouldFail {
                    defer { DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { failExp.fulfill() } }
                    throw RuntimeReadError.failed("daemon unreachable")
                }
                defer { DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { successExp.fulfill() } }
                return DotSendResult(
                    message_id: "msg_sent_1",
                    seq: 1,
                    task_id: "task_gen_1",
                    channel: req.channel,
                    target_subagent: req.targetSubagent,
                    event_id: "evt_1",
                    matched_subscriptions: 1,
                    delivered: 1,
                    failed: 0
                )
            },
            deleteSubscription: { id in DotSubscriptionDeleteResult(subscription_id: id, deleted: true) },
            worker: DispatchQueue(label: "test.dot.vm.send")
        )

        vm.draftChannel = "code"
        vm.draftSubagent = "reviewer"
        vm.draftText = "Run quick review"
        XCTAssertTrue(vm.canSend)
        vm.send()
        wait(for: [successExp], timeout: 3.0)

        XCTAssertEqual(sentRequests.count, 1)
        XCTAssertEqual(sentRequests[0].text, "Run quick review")
        XCTAssertEqual(sentRequests[0].channel, "code")
        XCTAssertEqual(sentRequests[0].targetSubagent, "reviewer")
        XCTAssertFalse(sentRequests[0].idempotencyKey.isEmpty)
        XCTAssertEqual(vm.draftText, "")
        XCTAssertEqual(vm.sendNotice?.kind, .delivered)
        XCTAssertEqual(vm.sendNotice?.taskID, "task_gen_1")

        shouldFail = true
        vm.draftText = "Retry message"
        vm.send()
        wait(for: [failExp], timeout: 3.0)

        XCTAssertEqual(vm.draftText, "Retry message")
        XCTAssertEqual(vm.sendNotice?.kind, .error)
    }

    func testReplyToMessagePopulatesComposerAndTaskFilterIsolatesThread() {
        let m1 = DotMessageRecord(
            seq: 1, message_id: "m1", direction: "outbound", channel: "code",
            task_id: "task_alpha", target_subagent: "coder", summary: "A"
        )
        let m2 = DotMessageRecord(
            seq: 2, message_id: "m2", direction: "inbound", channel: "code",
            task_id: "task_beta", sender: "dot", status: "completed", summary: "B"
        )
        let exp = expectation(description: "loaded")
        let vm = DotMessagesViewModel(
            fetchMessages: { _, _, _, _, _ in DotMessagesResponse(messages: [m1, m2], latest_seq: 2) },
            fetchSubscriptions: { _ in
                defer { DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { exp.fulfill() } }
                return DotSubscriptionsResponse()
            },
            sendMessage: { _ in DotSendResult(message_id: "x") },
            deleteSubscription: { id in DotSubscriptionDeleteResult(subscription_id: id, deleted: true) },
            worker: DispatchQueue(label: "test.dot.vm.filter")
        )
        vm.refresh()
        wait(for: [exp], timeout: 3.0)

        vm.replyToMessage(m1)
        XCTAssertEqual(vm.draftChannel, "code")
        XCTAssertEqual(vm.draftTaskID, "task_alpha")
        XCTAssertEqual(vm.draftSubagent, "coder")

        vm.toggleTaskFilter("task_alpha")
        XCTAssertEqual(vm.filteredMessages.map(\.message_id), ["m1"])
        vm.toggleTaskFilter("task_alpha")
        XCTAssertEqual(vm.filteredMessages.count, 2)
    }

    @MainActor
    func testDotMessagesMenuItemVisibleOnlyWithRuntimeViews() throws {
        _ = NSApplication.shared
        let normal = MenuBarController(mode: .normal)
        let runtime = MenuBarController(mode: .runtimeOnly)
        let approvals = MenuBarController(mode: .approvalsOnly)
        defer { normal.shutdown(); runtime.shutdown(); approvals.shutdown() }

        XCTAssertNotNil(normal.statusItem.menu?.items.first(where: { $0.identifier?.rawValue == "dotMessages.open" }))
        XCTAssertNotNil(runtime.statusItem.menu?.items.first(where: { $0.identifier?.rawValue == "dotMessages.open" }))
        XCTAssertNil(approvals.statusItem.menu?.items.first(where: { $0.identifier?.rawValue == "dotMessages.open" }))

        XCTAssertEqual(L10n.text("dot.title", fallback: "", language: "zh-Hans"), "Dot 消息")
        XCTAssertEqual(L10n.text("dot.title", fallback: "", language: "en"), "Dot Messages")
        XCTAssertEqual(L10n.text("menu.dot_messages", fallback: "", language: "zh-Hans"), "Dot 消息 / 发送给 Dot…")
        XCTAssertEqual(ToolCategory.classify("dot_send"), .agent)
        XCTAssertEqual(ToolCategory.classify("dot_reply"), .agent)
    }
}
