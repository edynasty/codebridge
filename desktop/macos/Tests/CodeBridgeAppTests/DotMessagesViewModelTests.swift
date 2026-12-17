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

    func testDeleteChannelPurgesMessagesAndRecreateStartsClean() throws {
        let suiteName = "test.codebridge.purge.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }

        let lock = NSLock()
        var storedMessages: [DotMessageRecord] = [
            DotMessageRecord(
                seq: 1, message_id: "m1", direction: "inbound", channel: "ops",
                task_id: "t1", sender: "remote", status: "completed", summary: "Old alert"
            ),
            DotMessageRecord(
                seq: 2, message_id: "m2", direction: "outbound", channel: "default",
                task_id: "t2", sender: "codebridge_app", status: "dispatched", summary: "Keep default"
            ),
        ]
        var clearedChannels: [String] = []
        let loadExp = expectation(description: "initial load")
        let deleteExp = expectation(description: "channel purged")
        let clearDefaultExp = expectation(description: "default cleared")
        var didLoad = false

        let vm = DotMessagesViewModel(
            fetchMessages: { _, _, _, _, _ in
                lock.lock()
                let snapshot = storedMessages
                lock.unlock()
                return DotMessagesResponse(messages: snapshot, latest_seq: snapshot.last?.seq ?? 0)
            },
            fetchSubscriptions: { _ in
                if !didLoad {
                    didLoad = true
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { loadExp.fulfill() }
                }
                return DotSubscriptionsResponse()
            },
            sendMessage: { _ in DotSendResult(message_id: "unused") },
            deleteSubscription: { id in DotSubscriptionDeleteResult(subscription_id: id, deleted: true) },
            clearChannel: { ch in
                lock.lock()
                clearedChannels.append(ch)
                let before = storedMessages.count
                storedMessages.removeAll { ($0.channel.isEmpty ? "default" : $0.channel) == ch }
                let removed = before - storedMessages.count
                lock.unlock()
                if ch == "ops" {
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { deleteExp.fulfill() }
                } else if ch == "default" {
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { clearDefaultExp.fulfill() }
                }
                return DotChannelClearResult(channel: ch, deleted_count: removed)
            },
            worker: DispatchQueue(label: "test.dot.vm.purge"),
            userDefaults: defaults
        )

        vm.refresh()
        wait(for: [loadExp], timeout: 3.0)
        XCTAssertEqual(vm.availableChannels, ["default", "ops"])
        XCTAssertEqual(vm.messageCount(for: "ops"), 1)
        XCTAssertEqual(vm.messageCount(for: "default"), 1)

        // Delete #ops -> purges backend messages and removes channel
        vm.selectChannel("ops")
        vm.deleteChannel("ops")
        wait(for: [deleteExp], timeout: 3.0)

        XCTAssertEqual(clearedChannels, ["ops"])
        XCTAssertEqual(vm.availableChannels, ["default"])
        XCTAssertEqual(vm.messageCount(for: "ops"), 0)
        XCTAssertEqual(vm.messageCount(for: "default"), 1)
        XCTAssertEqual(vm.selectedChannelFilter, "")

        // Recreating #ops starts completely clean with 0 historical messages
        XCTAssertEqual(vm.createChannel("ops"), "ops")
        XCTAssertEqual(vm.filteredMessages.count, 0)

        // Per-channel unread tracks inbound message on another channel
        vm.setPaneVisible(true)
        vm.selectChannel("default")
        let payloadData = Data(#"{"seq":3,"message_id":"m3","channel":"ops","task_id":"t3"}"#.utf8)
        let payload = try JSONDecoder().decode(DotMessageNotifyPayload.self, from: payloadData)
        vm.handleIncomingNotification(payload)
        XCTAssertEqual(vm.unreadCount(for: "ops"), 1)
        XCTAssertEqual(vm.unreadCount(for: "default"), 0)
        XCTAssertEqual(vm.unreadInboundCount, 1)

        vm.selectChannel("ops")
        XCTAssertEqual(vm.unreadCount(for: "ops"), 0)
        XCTAssertEqual(vm.draftChannel, "ops")

        // Clearing #default empties messages while keeping #default present
        XCTAssertTrue(vm.canClearChannel("default"))
        vm.clearChannelMessages("default")
        wait(for: [clearDefaultExp], timeout: 3.0)
        XCTAssertEqual(vm.messageCount(for: "default"), 0)
        XCTAssertTrue(vm.availableChannels.contains("default"))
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

    func testSilentRefreshEmitsNoObjectWillChangeWhenDataUnchangedAndComposerIsIsolated() {
        let msg = DotMessageRecord(
            seq: 1,
            message_id: "msg_steady_1",
            direction: "outbound",
            channel: "cognitive",
            task_id: "task_1",
            sender: "codebridge_app",
            status: "dispatched",
            summary: "Steady message",
            delivered_count: 1,
            created_ms: 1000
        )
        let sub = DotSubscriptionRecord(id: "sub_steady_1", callback_url: "https://chatgpt.com/hook", expired: false)

        var fetchCount = 0
        let firstLoad = expectation(description: "first load")
        let silentLoad = expectation(description: "silent load")

        let vm = DotMessagesViewModel(
            fetchMessages: { _, _, _, _, _ in
                DotMessagesResponse(messages: [msg], latest_seq: 1)
            },
            fetchSubscriptions: { _ in
                fetchCount += 1
                let count = fetchCount
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) {
                    if count == 1 {
                        firstLoad.fulfill()
                    } else if count == 2 {
                        silentLoad.fulfill()
                    }
                }
                return DotSubscriptionsResponse(subscriptions: [sub])
            },
            sendMessage: { _ in DotSendResult(message_id: "unused") },
            deleteSubscription: { id in DotSubscriptionDeleteResult(subscription_id: id, deleted: true) },
            worker: DispatchQueue(label: "test.dot.vm.silent.diff")
        )

        vm.refresh()
        wait(for: [firstLoad], timeout: 3.0)

        var vmChanges = 0
        let vmSub = vm.objectWillChange.sink { vmChanges += 1 }
        defer { vmSub.cancel() }

        var composerChanges = 0
        let composerSub = vm.composer.objectWillChange.sink { composerChanges += 1 }
        defer { composerSub.cancel() }

        // Typing into the composer updates DotComposerState without redrawing DotMessagesViewModel.
        vm.draftText = "你好世界"
        XCTAssertEqual(composerChanges, 1)
        XCTAssertEqual(vmChanges, 0)

        // Idle silent refresh with identical messages & subscriptions emits zero objectWillChange events.
        vm.refresh(silent: true)
        wait(for: [silentLoad], timeout: 3.0)
        XCTAssertEqual(vmChanges, 0)
        XCTAssertEqual(vm.draftText, "你好世界")
    }

    func testAutoRefreshSkipsTickWhileIMEComposingAndResumesAfterCommit() {
        var dotFetchCount = 0
        var callsFetchCount = 0
        var composing = true

        let dotResumed = expectation(description: "dot poll resumed after IME commit")
        let callsResumed = expectation(description: "calls poll resumed after IME commit")

        let dotVM = DotMessagesViewModel(
            fetchMessages: { _, _, _, _, _ in
                dotFetchCount += 1
                if dotFetchCount == 1 {
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { dotResumed.fulfill() }
                }
                return DotMessagesResponse()
            },
            fetchSubscriptions: { _ in DotSubscriptionsResponse() },
            sendMessage: { _ in DotSendResult(message_id: "unused") },
            deleteSubscription: { id in DotSubscriptionDeleteResult(subscription_id: id, deleted: true) },
            worker: DispatchQueue(label: "test.dot.vm.ime.skip")
        )
        let recordsVM = RecordsViewModel(
            fetchToolCalls: { _, _ in
                callsFetchCount += 1
                if callsFetchCount == 1 {
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { callsResumed.fulfill() }
                }
                return RuntimeToolCallsPage(server_time: "2026-12-15T08:00:00Z", calls: [])
            },
            fetchToolCallDetail: { _ in throw RuntimeReadError.failed("unused") },
            fetchRuns: { _, _ in throw RuntimeReadError.failed("unused") },
            fetchRunInspect: { _, _ in throw RuntimeReadError.failed("unused") },
            dotViewModel: dotVM,
            isTextInputComposing: { composing },
            worker: DispatchQueue(label: "test.records.vm.ime.skip")
        )

        // While IME marked text is active, auto-refresh ticks must be skipped on both Messages and Activity panes.
        recordsVM.sidebarSelection = .dotMessages
        recordsVM.performAutoRefreshTick()
        recordsVM.sidebarSelection = .allCalls
        recordsVM.performAutoRefreshTick()
        XCTAssertEqual(dotFetchCount, 0)
        XCTAssertEqual(callsFetchCount, 0)

        // Once IME composition commits, auto-refresh ticks resume immediately.
        composing = false
        recordsVM.sidebarSelection = .dotMessages
        recordsVM.performAutoRefreshTick()
        wait(for: [dotResumed], timeout: 3.0)
        XCTAssertEqual(dotFetchCount, 1)

        recordsVM.sidebarSelection = .allCalls
        recordsVM.performAutoRefreshTick()
        wait(for: [callsResumed], timeout: 3.0)
        XCTAssertEqual(callsFetchCount, 1)
    }

    @MainActor
    func testIMESafeTextEditorPreservesActiveMarkedTextOnSync() {
        _ = NSApplication.shared
        let textView = IMESafeTextEditor.makeConfiguredTextView(fontSize: 12.5)

        // Simulate active Chinese Pinyin IME composition ("nihao" marked, uncommitted).
        textView.setMarkedText(
            "nihao",
            selectedRange: NSRange(location: 5, length: 0),
            replacementRange: NSRange(location: NSNotFound, length: 0)
        )
        XCTAssertTrue(textView.hasMarkedText())
        XCTAssertEqual(textView.string, "nihao")

        // Parent SwiftUI re-render syncing old binding ("") must NOT clear or disturb marked text.
        IMESafeTextEditor.syncTextIfSafe(textView: textView, expected: "")
        XCTAssertTrue(textView.hasMarkedText())
        XCTAssertEqual(textView.string, "nihao")

        // After IME commits/unmarks, programmatic clear (e.g. after Send) updates the view cleanly.
        textView.unmarkText()
        XCTAssertFalse(textView.hasMarkedText())
        IMESafeTextEditor.syncTextIfSafe(textView: textView, expected: "")
        XCTAssertEqual(textView.string, "")
    }

    func testDotMessageTextPreviewCollapsesAndChunksLongMessages() {
        let short = DotMessageTextPreview.inspect("Short update on #core.")
        XCTAssertFalse(short.isLong)
        XCTAssertEqual(short.preview, "Short update on #core.")
        XCTAssertEqual(short.lineCount, 1)

        let hugeLines = (1...580).map { "line \($0): verification artifact digest and note" }.joined(separator: "\n")
        let inspected = DotMessageTextPreview.inspect(hugeLines)
        XCTAssertTrue(inspected.isLong)
        XCTAssertEqual(inspected.lineCount, 580)
        XCTAssertEqual(inspected.charCount, hugeLines.count)
        XCTAssertTrue(inspected.preview.hasSuffix("…"))
        XCTAssertLessThanOrEqual(inspected.preview.count, 902)

        let chunks = DotMessageTextPreview.lineChunks(hugeLines, linesPerChunk: 40)
        XCTAssertEqual(chunks.count, 15)
        XCTAssertEqual(chunks.joined(separator: "\n"), hugeLines)
        XCTAssertEqual(DotMessageTextPreview.compactCharCount(14_237), "14.2K")
        XCTAssertEqual(DotMessageTextPreview.compactCharCount(420), "420")
    }

    func testStaticWebhooksCRUDAndActiveTargetCounting() {
        var stored: [MessageWebhookRecord] = []
        let lock = NSLock()

        let vm = DotMessagesViewModel(
            fetchMessages: { _, _, _, _, _ in DotMessagesResponse() },
            fetchSubscriptions: { _ in DotSubscriptionsResponse() },
            sendMessage: { _ in DotSendResult(message_id: "unused") },
            deleteSubscription: { id in DotSubscriptionDeleteResult(subscription_id: id, deleted: true) },
            fetchWebhooks: {
                lock.lock(); defer { lock.unlock() }
                return MessageWebhooksResponse(webhooks: stored)
            },
            upsertWebhook: { req in
                lock.lock(); defer { lock.unlock() }
                let rec = MessageWebhookRecord(
                    id: req.id ?? "wh_new_1",
                    name: req.name.isEmpty ? "Dot Hook" : req.name,
                    url: req.url,
                    has_secret: !(req.secret ?? "").isEmpty,
                    channel: req.channel,
                    target: req.target,
                    enabled: req.enabled ?? true
                )
                if let idx = stored.firstIndex(where: { $0.id == rec.id }) {
                    stored[idx] = rec
                } else {
                    stored.append(rec)
                }
                return rec
            },
            deleteWebhook: { id in
                lock.lock(); defer { lock.unlock() }
                stored.removeAll { $0.id == id }
                return MessageWebhookDeleteResult(webhook_id: id, deleted: true)
            },
            testWebhook: { id in
                MessageWebhookTestResult(webhook_id: id, name: "My Dot", accepted: true, status: 200, attempts: 1, duration_ms: 18)
            },
            worker: DispatchQueue(label: "test.dot.vm.webhooks")
        )

        let savedExp = expectation(description: "webhook saved")
        vm.saveWebhook(name: "My Dot", url: "https://dot.example.com/hook", secret: "sec123", channel: "runs", enabled: true) {
            savedExp.fulfill()
        }
        wait(for: [savedExp], timeout: 2.0)

        XCTAssertEqual(vm.webhooks.count, 1)
        XCTAssertEqual(vm.totalActiveTargetsCount, 1)
        XCTAssertEqual(vm.activeTargetCount(for: "runs"), 1)
        XCTAssertEqual(vm.activeTargetCount(for: "other"), 0)
        XCTAssertFalse(vm.webhookFeedbackIsError)

        let testedExp = expectation(description: "webhook tested")
        vm.testWebhookConnection("wh_new_1")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { testedExp.fulfill() }
        wait(for: [testedExp], timeout: 2.0)
        XCTAssertFalse(vm.webhookFeedbackIsError)
        XCTAssertTrue(vm.webhookFeedback?.contains("200") == true)

        let deletedExp = expectation(description: "webhook deleted")
        vm.removeWebhook("wh_new_1")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { deletedExp.fulfill() }
        wait(for: [deletedExp], timeout: 2.0)
        XCTAssertTrue(vm.webhooks.isEmpty)
        XCTAssertEqual(vm.totalActiveTargetsCount, 0)
    }
}
