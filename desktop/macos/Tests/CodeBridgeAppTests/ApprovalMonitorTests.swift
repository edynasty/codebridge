import XCTest
import CodeBridgeIPC
@testable import CodeBridgeApp

private final class SyntheticApprovalFeed: ApprovalFeed {
    var status: ApprovalManagementStatus
    private(set) var connectCount = 0
    private var wake: ((String?) -> Void)?
    private var disconnected: (() -> Void)?

    init(status: ApprovalManagementStatus) { self.status = status }

    func connect(wake: @escaping (String?) -> Void, disconnected: @escaping () -> Void) throws {
        connectCount += 1
        self.wake = wake
        self.disconnected = disconnected
    }

    func read() throws -> ApprovalManagementStatus { status }
    func close() {}
    func post(_ approvalID: String?) { wake?(approvalID) }
    func drop() { disconnected?() }
}

private final class SyntheticApprovalPresenter: ApprovalNotificationPresenting {
    var authorizationDescription = "Synthetic"
    private var open: ((String) -> Void)?
    private(set) var submitted: [String] = []

    func activate(open: @escaping (String) -> Void) { self.open = open }
    func submit(approvalID: String, failed: @escaping (String) -> Void) { submitted.append(approvalID) }
    func requestAuthorization(completion: @escaping (Result<Bool, Error>) -> Void) { completion(.success(false)) }
    func tap(_ approvalID: String) { open?(approvalID) }
}

final class ApprovalMonitorTests: XCTestCase {
    private func status(pending: Bool) throws -> ApprovalManagementStatus {
        let pendingJSON = pending ? #"[{"approval_id":"apr_monitor","verb":"browser.browse","selector":"{\"v\":1,\"profile_id\":\"bpr_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\",\"site\":\"https://exact.test:443\"}","session_id":"ses_monitor","summary":"Synthetic request","expires_at":"2030-01-01T00:10:00Z","request_channel":"remote_human","session_caller_class":"remote_ai","allowed_scopes":["once","session","always"]}]"# : "[]"
        return try JSONDecoder().decode(ApprovalManagementStatus.self, from: Data(#"{"approval_api_version":1,"server_time":"2030-01-01T00:00:00Z","once_ttl_seconds":300,"pending":\#(pendingJSON),"grants":[]}"#.utf8))
    }

    @MainActor
    func testNotifyWakeProjectsCountOnceAndClickRereadsExactPendingID() throws {
        let feed = SyntheticApprovalFeed(status: try status(pending: true))
        let presenter = SyntheticApprovalPresenter()
        let monitor = ApprovalMonitor(feed: feed, presenter: presenter)
        defer { monitor.stop() }

        let loaded = expectation(description: "initial authoritative status")
        var loadedFulfilled = false
        monitor.onChange = {
            if !loadedFulfilled, !monitor.stale, monitor.pendingCount == 1 {
                loadedFulfilled = true
                loaded.fulfill()
            }
        }
        monitor.start()
        wait(for: [loaded], timeout: 3)
        XCTAssertEqual(monitor.pendingCount, 1)
        XCTAssertEqual(presenter.submitted, ["apr_monitor"])

        let reviewed = expectation(description: "notification click revalidated")
        monitor.onReview = { reviewedID in
            XCTAssertEqual(reviewedID, "apr_monitor")
            reviewed.fulfill()
        }
        presenter.tap("apr_monitor")
        wait(for: [reviewed], timeout: 3)
        XCTAssertEqual(presenter.submitted, ["apr_monitor"], "status refresh must not duplicate the banner")

        let cleared = expectation(description: "terminal notification clears count")
        var clearedFulfilled = false
        monitor.onChange = {
            if !clearedFulfilled, !monitor.stale, monitor.pendingCount == 0 {
                clearedFulfilled = true
                cleared.fulfill()
            }
        }
        feed.status = try status(pending: false)
        feed.post("apr_monitor")
        wait(for: [cleared], timeout: 3)
        XCTAssertEqual(monitor.pendingCount, 0)
    }

    @MainActor
    func testDisconnectIsExplicitlyStaleAndPermissionDenialKeepsMenuFallback() throws {
        let feed = SyntheticApprovalFeed(status: try status(pending: false))
        let presenter = SyntheticApprovalPresenter()
        let monitor = ApprovalMonitor(feed: feed, presenter: presenter)
        defer { monitor.stop() }

        let loaded = expectation(description: "loaded")
        monitor.onChange = { if !monitor.stale { loaded.fulfill() } }
        monitor.start()
        wait(for: [loaded], timeout: 3)

        let dropped = expectation(description: "disconnect surfaced")
        var droppedFulfilled = false
        monitor.onChange = {
            if !droppedFulfilled, monitor.stale, monitor.error?.contains("connection lost") == true {
                droppedFulfilled = true
                dropped.fulfill()
            }
        }
        feed.drop()
        wait(for: [dropped], timeout: 3)
        monitor.onChange = nil

        let denied = expectation(description: "notification denial described")
        monitor.requestNotificationAuthorization { message in
            XCTAssertTrue(message.contains("remain disabled"))
            XCTAssertTrue(message.contains("menu bar"))
            denied.fulfill()
        }
        wait(for: [denied], timeout: 3)
    }
}
