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
            target: "reviewer",
            sender: "codebridge_app",
            status: "dispatched",
            summary: "Please inspect",
            delivered_count: 1,
            created_ms: 1000,
            created_at: "2026-12-15T02:00:00Z"
        )
        let sub = DotSubscriptionRecord(
            id: "sub_1",
            arguments: ["channel": .string("ops"), "target": .string("planner")],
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
        XCTAssertEqual(vm.availableTargets, ["planner", "reviewer"])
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
                    target: req.target,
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
        vm.draftTarget = "reviewer"
        vm.draftText = "Run quick review"
        XCTAssertTrue(vm.canSend)
        vm.send()
        wait(for: [successExp], timeout: 3.0)

        XCTAssertEqual(sentRequests.count, 1)
        XCTAssertEqual(sentRequests[0].text, "Run quick review")
        XCTAssertEqual(sentRequests[0].channel, "code")
        XCTAssertEqual(sentRequests[0].target, "reviewer")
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
            task_id: "task_alpha", target: "coder", summary: "A"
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
        XCTAssertEqual(vm.draftTarget, "coder")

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

        XCTAssertEqual(L10n.text("dot.title", fallback: "", language: "zh-Hans"), "消息通道")
        XCTAssertEqual(L10n.text("dot.title", fallback: "", language: "en"), "Messages")
        XCTAssertEqual(L10n.text("menu.dot_messages", fallback: "", language: "zh-Hans"), "消息通道…")
        XCTAssertEqual(ToolCategory.classify("message_dispatch"), .agent)
        XCTAssertEqual(ToolCategory.classify("message_post"), .agent)
        XCTAssertEqual(ToolCategory.classify("message_get"), .agent)
    }

    @MainActor
    func testEditingMainMenuInstallsStandardShortcutsEvenIfEmptyMenuExists() throws {
        let app = NSApplication.shared
        app.mainMenu = NSMenu() // Simulate empty mainMenu without Edit items
        MenuBarController.installEditingMenuIfNeeded()

        let mainMenu = try XCTUnwrap(app.mainMenu)
        let allItems = mainMenu.items.flatMap { $0.submenu?.items ?? [] }
        XCTAssertTrue(allItems.contains(where: { $0.action == #selector(NSText.paste(_:)) && $0.keyEquivalent == "v" }))
        XCTAssertTrue(allItems.contains(where: { $0.action == #selector(NSText.copy(_:)) && $0.keyEquivalent == "c" }))
        XCTAssertTrue(allItems.contains(where: { $0.action == #selector(NSText.cut(_:)) && $0.keyEquivalent == "x" }))
        XCTAssertTrue(allItems.contains(where: { $0.action == #selector(NSText.selectAll(_:)) && $0.keyEquivalent == "a" }))
        XCTAssertTrue(allItems.contains(where: { $0.action == Selector(("undo:")) && $0.keyEquivalent == "z" }))
    }

    func testChannelNormalizationAndPersistenceLifecycle() throws {
        let suiteName = "test.codebridge.channels.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }

        XCTAssertEqual(DotMessagesViewModel.normalizeChannelName("  ##My Repo  "), "My-Repo")
        XCTAssertEqual(DotMessagesViewModel.normalizeChannelName("前端-验收"), "前端-验收")
        XCTAssertNil(DotMessagesViewModel.normalizeChannelName("   "))
        XCTAssertNil(DotMessagesViewModel.normalizeChannelName("###"))
        XCTAssertNil(DotMessagesViewModel.normalizeChannelName("bad\u{0007}name"))
        XCTAssertNil(DotMessagesViewModel.normalizeChannelName(String(repeating: "a", count: 65)))

        let vm = DotMessagesViewModel(
            fetchMessages: { _, _, _, _, _ in DotMessagesResponse() },
            fetchSubscriptions: { _ in DotSubscriptionsResponse() },
            sendMessage: { _ in DotSendResult(message_id: "unused") },
            deleteSubscription: { id in DotSubscriptionDeleteResult(subscription_id: id, deleted: true) },
            worker: DispatchQueue(label: "test.dot.vm.channels.1"),
            userDefaults: defaults
        )

        XCTAssertFalse(vm.canDeleteChannel("default"))
        let created = vm.createChannel(" #frontend review ")
        XCTAssertEqual(created, "frontend-review")
        XCTAssertEqual(vm.availableChannels, ["default", "frontend-review"])
        XCTAssertEqual(vm.selectedChannelFilter, "frontend-review")
        XCTAssertEqual(vm.draftChannel, "frontend-review")
        XCTAssertTrue(vm.canDeleteChannel("frontend-review"))

        // Persists across ViewModel instances using same UserDefaults
        let vmReloaded = DotMessagesViewModel(
            fetchMessages: { _, _, _, _, _ in DotMessagesResponse() },
            fetchSubscriptions: { _ in DotSubscriptionsResponse() },
            sendMessage: { _ in DotSendResult(message_id: "unused") },
            deleteSubscription: { id in DotSubscriptionDeleteResult(subscription_id: id, deleted: true) },
            worker: DispatchQueue(label: "test.dot.vm.channels.2"),
            userDefaults: defaults
        )
        XCTAssertEqual(vmReloaded.availableChannels, ["default", "frontend-review"])

        // Deleting currently selected channel resets filter & draft back to all/default
        vm.deleteChannel("frontend-review")
        XCTAssertEqual(vm.availableChannels, ["default"])
        XCTAssertEqual(vm.selectedChannelFilter, "")
        XCTAssertEqual(vm.draftChannel, "default")
    }

    func testPerChannelUnreadAndHiddenChannelReappearanceOnInbound() throws {
        let suiteName = "test.codebridge.unread.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }

        let m1 = DotMessageRecord(
            seq: 1, message_id: "m1", direction: "inbound", channel: "ops",
            task_id: "t1", sender: "remote", status: "completed", summary: "Alert"
        )
        let exp = expectation(description: "loaded")
        var didFulfillInitialLoad = false
        let vm = DotMessagesViewModel(
            fetchMessages: { _, _, _, _, _ in DotMessagesResponse(messages: [m1], latest_seq: 1) },
            fetchSubscriptions: { _ in
                if !didFulfillInitialLoad {
                    didFulfillInitialLoad = true
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { exp.fulfill() }
                }
                return DotSubscriptionsResponse()
            },
            sendMessage: { _ in DotSendResult(message_id: "unused") },
            deleteSubscription: { id in DotSubscriptionDeleteResult(subscription_id: id, deleted: true) },
            worker: DispatchQueue(label: "test.dot.vm.unread"),
            userDefaults: defaults
        )
        vm.refresh()
        wait(for: [exp], timeout: 3.0)

        XCTAssertEqual(vm.availableChannels, ["default", "ops"])
        XCTAssertEqual(vm.messageCount(for: "ops"), 1)

        // Removing a historical channel hides it from the sidebar list while preserving messages
        vm.deleteChannel("ops")
        XCTAssertEqual(vm.availableChannels, ["default"])
        XCTAssertEqual(vm.messages.count, 1)

        // Viewing #default while an inbound notification arrives on #ops unhides #ops and tracks per-channel unread
        vm.setPaneVisible(true)
        vm.selectChannel("default")
        let payloadData = Data(#"{"seq":2,"message_id":"m2","channel":"ops","task_id":"t2"}"#.utf8)
        let payload = try JSONDecoder().decode(DotMessageNotifyPayload.self, from: payloadData)
        vm.handleIncomingNotification(payload)

        XCTAssertEqual(vm.availableChannels, ["default", "ops"])
        XCTAssertEqual(vm.unreadCount(for: "ops"), 1)
        XCTAssertEqual(vm.unreadCount(for: "default"), 0)
        XCTAssertEqual(vm.unreadInboundCount, 1)

        // Selecting #ops clears its unread badge and syncs draftChannel
        vm.selectChannel("ops")
        XCTAssertEqual(vm.unreadCount(for: "ops"), 0)
        XCTAssertEqual(vm.unreadInboundCount, 0)
        XCTAssertEqual(vm.draftChannel, "ops")
    }

    func testRecordsViewModelCreateAndSelectMessageChannel() throws {
        let suiteName = "test.codebridge.records.channel.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }

        let dotVM = DotMessagesViewModel(
            fetchMessages: { _, _, _, _, _ in DotMessagesResponse() },
            fetchSubscriptions: { _ in DotSubscriptionsResponse() },
            sendMessage: { _ in DotSendResult(message_id: "unused") },
            deleteSubscription: { id in DotSubscriptionDeleteResult(subscription_id: id, deleted: true) },
            worker: DispatchQueue(label: "test.dot.vm.records.ch"),
            userDefaults: defaults
        )
        let recordsVM = RecordsViewModel(
            fetchToolCalls: { _, _ in throw RuntimeReadError.failed("unused") },
            fetchToolCallDetail: { _ in throw RuntimeReadError.failed("unused") },
            fetchRuns: { _, _ in throw RuntimeReadError.failed("unused") },
            fetchRunInspect: { _, _ in throw RuntimeReadError.failed("unused") },
            dotViewModel: dotVM,
            worker: DispatchQueue(label: "test.records.vm.ch")
        )

        XCTAssertEqual(recordsVM.createMessageChannel("ci-alerts"), "ci-alerts")
        XCTAssertEqual(recordsVM.sidebarSelection, .dotMessages)
        XCTAssertEqual(recordsVM.dotViewModel.selectedChannelFilter, "ci-alerts")
        XCTAssertEqual(recordsVM.dotViewModel.draftChannel, "ci-alerts")

        recordsVM.selectMessageChannel("")
        XCTAssertEqual(recordsVM.sidebarSelection, .dotMessages)
        XCTAssertEqual(recordsVM.dotViewModel.selectedChannelFilter, "")
    }
}
