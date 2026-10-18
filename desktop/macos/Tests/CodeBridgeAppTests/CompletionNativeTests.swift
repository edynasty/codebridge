import AppKit
import XCTest
import CodeBridgeIPC
@testable import CodeBridgeApp

private func completionPage(store: String = "store-A", head: Int, next: Int? = nil,
                            positions: [Int] = [], run: String? = nil) throws -> CompletionPage {
    let rows: [[String: Any]] = positions.map { position in
        let id = run ?? "run-\(position)"
        return ["notification_id": "run:\(id):\(position)", "pos": position, "run_id": id,
                "session_id": "session-full", "project_id": "project-full", "status": "completed", "at": "2026-10-16T00:00:00Z"]
    }
    let object: [String: Any] = ["runtime_view_version": 1, "store_id": store,
        "server_time": "2026-10-16T00:00:00Z", "head_pos": head, "next_pos": next ?? head,
        "has_more": (next ?? head) < head, "events": rows]
    return try JSONDecoder().decode(CompletionPage.self, from: JSONSerialization.data(withJSONObject: object))
}

private final class SyntheticCompletionFeed: CompletionFeed {
    let lock = NSLock()
    var head = 0
    var store = "store-A"
    var fail = false
    var wake: (() -> Void)?
    var disconnect: (() -> Void)?
    var beforeRead: (() -> Void)?
    var onClose: (() -> Void)?
    func set(head: Int, store: String = "store-A", fail: Bool = false) {
        lock.lock(); self.head = head; self.store = store; self.fail = fail; lock.unlock()
    }
    func connect(wake: @escaping () -> Void, disconnected: @escaping () -> Void) throws {
        lock.lock(); self.wake = wake; disconnect = disconnected; lock.unlock()
    }
    func read(storeID: String?, after: Int?) throws -> CompletionPage {
        beforeRead?()
        lock.lock(); let head = self.head, store = self.store, fail = self.fail; lock.unlock()
        if fail { throw RuntimeReadError.failed("synthetic disconnected") }
        let positions = after.map { cursor in cursor < head ? Array((cursor + 1)...head) : [] } ?? []
        return try completionPage(store: store, head: head, positions: positions)
    }
    func close() { onClose?() }
}

private final class SyntheticCompletionPresenter: CompletionPresenting {
    var events: [CompletionEvent] = []
    var beforeSubmit: (() -> Void)?
    func submit(_ event: CompletionEvent, failed: @escaping (String) -> Void) {
        beforeSubmit?(); events.append(event)
    }
}

final class CompletionNativeTests: XCTestCase {
    @MainActor
    private func eventually(_ predicate: () -> Bool, file: StaticString = #filePath, line: UInt = #line) async throws {
        for _ in 0..<200 {
            if predicate() { return }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        XCTFail("Completion state transition did not settle", file: file, line: line)
    }

    @MainActor
    func testRuntimeOnlyDelegateStartsReadonlyMonitorAndClosesItsOwnViewsAndFeed() async throws {
        _ = NSApplication.shared
        let feed = SyntheticCompletionFeed(), presenter = SyntheticCompletionPresenter()
        let monitor = CompletionMonitor(socketPath: "/isolated/runtime-only", feed: feed, presenter: presenter,
                                        load: { nil }, save: { _ in })
        let closed = expectation(description: "Restricted completion feed closed")
        feed.onClose = { closed.fulfill() }
        var creations = 0
        var menu: MenuBarController?
        let delegate = RestrictedAppDelegate(mode: .runtimeOnly, makeCompletionMonitor: {
            creations += 1
            return monitor
        }, installMenu: { menu = $0 }) // No production approval IPC during lifecycle tests.
        var terminated = false
        defer {
            if !terminated {
                delegate.applicationWillTerminate(Notification(name: NSApplication.willTerminateNotification))
            }
        }
        XCTAssertEqual(creations, 0)
        let note = Notification(name: NSApplication.didFinishLaunchingNotification)
        delegate.applicationDidFinishLaunching(note)
        XCTAssertEqual(creations, 1)
        try await eventually { !monitor.stale }
        feed.set(head: 1)
        monitor.refresh()
        try await eventually { monitor.inbox?.events.count == 1 }
        XCTAssertEqual(presenter.events.count, 1)
        let controller = try XCTUnwrap(menu)
        let item = try XCTUnwrap(controller.statusItem.menu?.items.first { $0.identifier?.rawValue == "completion.openInbox" })
        XCTAssertTrue(NSApp.sendAction(try XCTUnwrap(item.action), to: item.target, from: item))
        let inbox = try XCTUnwrap(NSApp.windows.first { $0.title == L10n.text("completion.window.title", fallback: "Completed Tasks") && $0.isVisible })
        XCTAssertEqual(controller.statusItem.button?.title, "CB •")
        XCTAssertTrue(controller.statusItem.menu?.items.contains { $0.title == L10n.format("menu.completions.count", fallback: "Completed Tasks: %d", 1) } == true)
        delegate.applicationWillTerminate(Notification(name: NSApplication.willTerminateNotification))
        terminated = true
        XCTAssertFalse(inbox.isVisible)
        await fulfillment(of: [closed], timeout: 2)
        feed.set(head: 2)
        monitor.refresh()
        XCTAssertEqual(monitor.inbox?.events.count, 1)
        XCTAssertEqual(presenter.events.count, 1)
    }

    @MainActor
    func testApprovalsOnlyDelegateNeverConstructsCompletionMonitor() throws {
        _ = NSApplication.shared
        var constructions = 0
        var menu: MenuBarController?
        let delegate = RestrictedAppDelegate(mode: .approvalsOnly, makeCompletionMonitor: {
            constructions += 1
            return CompletionMonitor(socketPath: "/unused/isolated/socket")
        }, installMenu: { menu = $0 })
        delegate.applicationDidFinishLaunching(Notification(name: NSApplication.didFinishLaunchingNotification))
        XCTAssertEqual(constructions, 0)
        let controller = try XCTUnwrap(menu)
        let identifiers = controller.statusItem.menu?.items.compactMap { $0.identifier?.rawValue } ?? []
        XCTAssertFalse(identifiers.contains("completion.openInbox"))
        XCTAssertFalse(identifiers.contains("developmentAccess.open"))
        XCTAssertTrue(controller.statusItem.menu?.items.contains { $0.identifier?.rawValue == "approval.menu" } == true)
        delegate.applicationWillTerminate(Notification(name: NSApplication.willTerminateNotification))
        XCTAssertEqual(constructions, 0)
    }

    func testStrictPageIdentityBoundsAndMetadata() throws {
        let baseline = try completionPage(head: 5)
        try baseline.validate(storeID: nil, after: nil)
        XCTAssertThrowsError(try baseline.validate(storeID: "different", after: 0))
        XCTAssertThrowsError(try completionPage(head: 3).validate(storeID: "store-A", after: 5))
        XCTAssertThrowsError(try completionPage(head: 3, next: 2, positions: [3]).validate(storeID: "store-A", after: 0))
        XCTAssertThrowsError(try completionPage(head: 3, positions: [2, 1]).validate(storeID: "store-A", after: 0))
        XCTAssertThrowsError(try completionPage(head: 3, positions: [1, 2], run: "same").validate(storeID: "store-A", after: 0))
        var value = try JSONValue.from(baseline)
        if case .object(var object) = value { object["task"] = .string("must never retain"); value = .object(object) }
        XCTAssertThrowsError(try CompletionReadClient.decode(value, storeID: nil, after: nil))
    }

    func testBoundedInboxRunUniquenessAndAtomicRoundTrip() throws {
        var inbox = try CompletionInbox(socketPath: "/isolated/socket", baseline: completionPage(head: 0))
        let first = try completionPage(head: 105, positions: Array(1...105))
        XCTAssertEqual(try inbox.apply(first).count, 105)
        XCTAssertEqual(inbox.events.count, 100)
        XCTAssertEqual(inbox.events.first?.pos, 6)
        XCTAssertEqual(try inbox.apply(completionPage(head: 105)).count, 0)
        XCTAssertEqual(try inbox.apply(completionPage(head: 106, positions: [106], run: "run-105")).count, 0)
        XCTAssertEqual(inbox.cursor, 106)
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: directory) }
        let file = CompletionInboxFile(url: directory.appendingPathComponent("inbox.json"))
        try file.save(inbox)
        XCTAssertEqual(try file.load(socket: "/isolated/socket"), inbox)
        XCTAssertThrowsError(try file.load(socket: "/different/socket"))
    }

    @MainActor
    func testRealNativeControlsReplayPersistenceOrderingAndRestrictedMenu() async throws {
        _ = NSApplication.shared
        let feed = SyntheticCompletionFeed(), presenter = SyntheticCompletionPresenter()
        let baseline = try CompletionInbox(socketPath: "/isolated/socket", baseline: completionPage(head: 0))
        let lock = NSLock()
        var durable = baseline
        let monitor = CompletionMonitor(socketPath: "/isolated/socket", feed: feed, presenter: presenter,
            load: { lock.lock(); defer { lock.unlock() }; return durable },
            save: { value in lock.lock(); durable = value; lock.unlock() })
        presenter.beforeSubmit = { lock.lock(); defer { lock.unlock() }; XCTAssertGreaterThan(durable.cursor, 0) }
        let controller = CompletionInboxController(monitor: monitor)
        let menu = MenuBarController(mode: .normal)
        menu.attachCompletionMonitor(monitor)
        let oldChange = monitor.onChange
        monitor.onChange = { oldChange?(); controller.render() }
        defer { monitor.stop(); controller.close(); menu.shutdown() }
        monitor.start()
        try await eventually { !monitor.stale }
        feed.set(head: 2)
        controller.refreshButton.performClick(nil)
        try await eventually { controller.table.numberOfRows == 2 }
        controller.table.selectRowIndexes(IndexSet(integer: 0), byExtendingSelection: false)
        XCTAssertTrue(controller.detailLabel.stringValue.contains("completed"))
        XCTAssertTrue(controller.detailLabel.stringValue.contains("run-2"))
        XCTAssertTrue(controller.detailLabel.stringValue.contains("session-full"))
        XCTAssertTrue(controller.detailLabel.stringValue.contains("project-full"))
        XCTAssertTrue(controller.detailLabel.toolTip?.contains("UTC") == true)
        XCTAssertEqual(presenter.events.count, 2)
        XCTAssertTrue(menu.statusItem.button?.title.contains("•") == true)
        let restricted = MenuBarController(mode: .approvalsOnly)
        defer { restricted.shutdown() }
        restricted.attachCompletionMonitor(monitor)
        XCTAssertFalse(restricted.statusItem.menu!.items.contains { $0.identifier?.rawValue == "completion.openInbox" })
        controller.refreshButton.performClick(nil)
        try await eventually { monitor.inbox?.cursor == 2 && !monitor.stale }
        XCTAssertEqual(presenter.events.count, 2)
    }

    @MainActor
    func testFailedRetentionDoesNotAdvanceOrSubmitAndRetryRecoversStoreReset() async throws {
        let feed = SyntheticCompletionFeed(), presenter = SyntheticCompletionPresenter()
        let initial = try CompletionInbox(socketPath: "/isolated/socket", baseline: completionPage(head: 0))
        let lock = NSLock()
        var refuse = true
        let monitor = CompletionMonitor(socketPath: "/isolated/socket", feed: feed, presenter: presenter,
            load: { initial }, save: { _ in
                lock.lock(); let refuse = refuse; lock.unlock()
                if refuse { throw RuntimeReadError.failed("synthetic disk full") }
            })
        defer { monitor.stop() }
        feed.set(head: 1); monitor.start()
        try await eventually { monitor.error?.contains("disk full") == true }
        XCTAssertEqual(monitor.inbox?.cursor, 0)
        XCTAssertTrue(presenter.events.isEmpty)
        lock.lock(); refuse = false; lock.unlock()
        monitor.refresh()
        try await eventually { monitor.inbox?.cursor == 1 }
        XCTAssertEqual(presenter.events.count, 1)
        feed.set(head: 1, fail: true); monitor.refresh()
        try await eventually { monitor.stale && monitor.error != nil }
        XCTAssertEqual(monitor.inbox?.events.count, 1)
        feed.set(head: 20, store: "store-B"); monitor.refresh()
        try await eventually { monitor.inbox?.storeID == "store-B" }
        XCTAssertEqual(monitor.inbox?.events.count, 0)
        XCTAssertEqual(monitor.inbox?.cursor, 20)
        XCTAssertEqual(presenter.events.count, 1)
    }

    @MainActor
    func testOfflineStartupStillShowsRetainedMetadataWithoutResubmitting() async throws {
        let feed = SyntheticCompletionFeed(), presenter = SyntheticCompletionPresenter()
        var retained = try CompletionInbox(socketPath: "/isolated/socket", baseline: completionPage(head: 0))
        _ = try retained.apply(completionPage(head: 1, positions: [1]))
        let snapshot = retained
        feed.set(head: 1, fail: true)
        let monitor = CompletionMonitor(socketPath: "/isolated/socket", feed: feed, presenter: presenter,
                                        load: { snapshot }, save: { _ in })
        defer { monitor.stop() }
        monitor.start()
        try await eventually { monitor.error != nil }
        XCTAssertTrue(monitor.stale)
        XCTAssertEqual(monitor.inbox?.events.count, 1)
        XCTAssertTrue(presenter.events.isEmpty)
        feed.set(head: 1); monitor.refresh()
        try await eventually { !monitor.stale }
        XCTAssertTrue(presenter.events.isEmpty)
    }

    func testFilteredOnlyPageAdvancesCursorWithoutInventingCompletion() throws {
        var inbox = try CompletionInbox(socketPath: "/isolated/socket", baseline: completionPage(head: 0))
        XCTAssertTrue(try inbox.apply(completionPage(head: 20, next: 10)).isEmpty)
        XCTAssertEqual(inbox.cursor, 10)
        XCTAssertTrue(inbox.events.isEmpty)
        XCTAssertEqual(try inbox.apply(completionPage(head: 20, positions: [20])).count, 1)
        XCTAssertEqual(inbox.cursor, 20)
    }

    @MainActor
    func testFirstBootstrapSkipsHistoryThenWakeReplaysOnlyNewCompletion() async throws {
        let feed = SyntheticCompletionFeed(), presenter = SyntheticCompletionPresenter()
        feed.set(head: 50)
        let monitor = CompletionMonitor(socketPath: "/isolated/socket", feed: feed, presenter: presenter,
                                        load: { nil }, save: { _ in })
        defer { monitor.stop() }
        monitor.start()
        try await eventually { monitor.inbox?.cursor == 50 }
        XCTAssertTrue(monitor.inbox!.events.isEmpty)
        XCTAssertTrue(presenter.events.isEmpty)
        feed.set(head: 51)
        feed.wake?(); feed.wake?(); feed.wake?()
        try await eventually { monitor.inbox?.cursor == 51 }
        XCTAssertEqual(monitor.inbox?.events.map(\.run_id), ["run-51"])
        XCTAssertEqual(presenter.events.count, 1)
    }

    @MainActor
    func testStoppedGenerationIgnoresBlockedCompletionAndQueuedWake() async throws {
        let feed = SyntheticCompletionFeed(), presenter = SyntheticCompletionPresenter()
        let gate = DispatchSemaphore(value: 0)
        let entered = expectation(description: "blocked read")
        feed.beforeRead = { entered.fulfill(); gate.wait() }
        let monitor = CompletionMonitor(socketPath: "/isolated/socket", feed: feed, presenter: presenter,
                                        load: { nil }, save: { _ in })
        monitor.start()
        await fulfillment(of: [entered], timeout: 2)
        monitor.stop(); feed.beforeRead = nil; gate.signal()
        feed.wake?()
        try await Task.sleep(nanoseconds: 50_000_000)
        XCTAssertNil(monitor.inbox)
        XCTAssertTrue(presenter.events.isEmpty)
    }
}
