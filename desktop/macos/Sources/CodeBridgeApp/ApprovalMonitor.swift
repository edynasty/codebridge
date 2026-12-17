import AppKit
import Foundation
import CodeBridgeIPC
import UserNotifications

enum NotificationAuthState: Equatable {
    case unknown
    case notDetermined
    case authorized
    case denied
    case unavailable
}

protocol ApprovalFeed: AnyObject {
    func connect(wake: @escaping (String?) -> Void, disconnected: @escaping () -> Void) throws
    func read() throws -> ApprovalManagementStatus
    func close()
}

/// A dedicated signed-App connection. It has no Computer capability and never
/// sends approval decisions; notify.post only wakes an authoritative status read.
final class HostApprovalFeed: ApprovalFeed {
    private let socketPath: String
    private var session: HostIPCSession?

    init(socketPath: String) { self.socketPath = socketPath }

    func connect(wake: @escaping (String?) -> Void, disconnected: @escaping () -> Void) throws {
        if session?.isConnected == true { return }
        close()
        let session = HostIPCSession(configuration: .init(
            socketPath: socketPath,
            role: HostIPCRole.app,
            capabilities: ["host", "runtime", "notify"],
            onNotification: { note in
                guard let post = NotifyPostParams.decode(note), post.kind == HostIPCNotificationKind.approval else { return }
                wake(post.approval_id)
            }
        ))
        _ = try session.connect(arbiterInstance: UUID().uuidString)
        session.onPeerDisconnect(disconnected)
        self.session = session
    }

    func read() throws -> ApprovalManagementStatus {
        try DaemonClient.approvalStatus(socketPath: socketPath)
    }

    func close() {
        session?.onPeerDisconnect(nil)
        session?.shutdown()
        session = nil
    }
}

protocol ApprovalNotificationPresenting: AnyObject {
    var authorizationDescription: String { get }
    var authorizationState: NotificationAuthState { get }
    func activate(open: @escaping (String) -> Void)
    func setRouteHandlers(onCompletion: @escaping (String) -> Void, onMessage: @escaping (String) -> Void)
    func refreshAuthorizationState(completion: ((NotificationAuthState, String) -> Void)?)
    func submit(approvalID: String, failed: @escaping (String) -> Void)
    func requestAuthorization(completion: @escaping (Result<Bool, Error>) -> Void)
    func sendTestNotification(completion: @escaping (Result<Void, Error>) -> Void)
}

extension ApprovalNotificationPresenting {
    var authorizationState: NotificationAuthState { .unavailable }
    func setRouteHandlers(onCompletion: @escaping (String) -> Void, onMessage: @escaping (String) -> Void) {}
    func refreshAuthorizationState(completion: ((NotificationAuthState, String) -> Void)?) {
        completion?(authorizationState, authorizationDescription)
    }
    func sendTestNotification(completion: @escaping (Result<Void, Error>) -> Void) {
        completion(.failure(NSError(
            domain: "com.codebridge.notifications",
            code: 1,
            userInfo: [NSLocalizedDescriptionKey: L10n.text("notifications.unavailable", fallback: "System notifications are unavailable in this process.")]
        )))
    }
}

/// Notification content deliberately excludes selector, Session, summary and
/// every token. Clicking only asks the menu to re-read and review the exact ID.
/// Also acts as the single `UNUserNotificationCenterDelegate` for the app,
/// routing task completion and message notification clicks to the appropriate window.
final class SystemApprovalNotificationPresenter: NSObject, ApprovalNotificationPresenting, UNUserNotificationCenterDelegate {
    private let center: UNUserNotificationCenter
    private var open: ((String) -> Void)?
    private var onOpenCompletion: ((String) -> Void)?
    private var onOpenMessage: ((String) -> Void)?
    private(set) var authorizationDescription = L10n.text("notifications.state.unchecked", fallback: "Not checked")
    private(set) var authorizationState: NotificationAuthState = .unknown

    init(center: UNUserNotificationCenter = .current()) {
        self.center = center
        super.init()
    }

    func activate(open: @escaping (String) -> Void) {
        self.open = open
        center.delegate = self
        refreshAuthorizationState(completion: nil)
    }

    func setRouteHandlers(onCompletion: @escaping (String) -> Void, onMessage: @escaping (String) -> Void) {
        self.onOpenCompletion = onCompletion
        self.onOpenMessage = onMessage
    }

    func refreshAuthorizationState(completion: ((NotificationAuthState, String) -> Void)?) {
        center.getNotificationSettings { [weak self] settings in
            let state: NotificationAuthState
            let text: String
            switch settings.authorizationStatus {
            case .authorized, .provisional, .ephemeral:
                state = .authorized
                text = L10n.text("notifications.state.enabled", fallback: "Enabled")
            case .denied:
                state = .denied
                text = L10n.text("notifications.state.denied", fallback: "Denied in System Settings")
            case .notDetermined:
                state = .notDetermined
                text = L10n.text("notifications.state.disabled", fallback: "Not enabled")
            @unknown default:
                state = .unknown
                text = L10n.text("notifications.state.unknown", fallback: "Unknown")
            }
            DispatchQueue.main.async {
                self?.authorizationState = state
                self?.authorizationDescription = text
                completion?(state, text)
            }
        }
    }

    func submit(approvalID: String, failed: @escaping (String) -> Void) {
        center.getNotificationSettings { [weak self] settings in
            guard settings.authorizationStatus == .authorized || settings.authorizationStatus == .provisional else {
                self?.refreshAuthorizationState(completion: nil)
                return
            }
            let content = UNMutableNotificationContent()
            content.title = L10n.text("notification.approval.title", fallback: "Approval needed")
            content.body = L10n.text("notification.approval.body", fallback: "Open CodeBridge to review the request.")
            if DesktopPreferences.shared.notifySound {
                content.sound = .default
            }
            content.userInfo = ["kind": "approval", "approval_id": approvalID]
            self?.center.add(UNNotificationRequest(identifier: "codebridge.approval.\(approvalID)", content: content, trigger: nil)) { error in
                if let error { failed(L10n.format("notifications.approval.failed", fallback: "Approval notification failed: %@", error.localizedDescription)) }
            }
        }
    }

    func requestAuthorization(completion: @escaping (Result<Bool, Error>) -> Void) {
        center.requestAuthorization(options: [.alert, .sound, .badge]) { [weak self] granted, error in
            self?.refreshAuthorizationState(completion: nil)
            if let error { completion(.failure(error)) } else { completion(.success(granted)) }
        }
    }

    func sendTestNotification(completion: @escaping (Result<Void, Error>) -> Void) {
        let postTest = { [weak self] in
            guard let self else { return }
            let content = UNMutableNotificationContent()
            content.title = L10n.text("notifications.test.title", fallback: "CodeBridge Notifications Ready")
            content.body = L10n.text("notifications.test.body", fallback: "Task completion, approval, and message alerts will appear here.")
            if DesktopPreferences.shared.notifySound {
                content.sound = .default
            }
            content.userInfo = ["kind": "dot_message", "message_id": "test"]
            let req = UNNotificationRequest(identifier: "codebridge.test.\(UUID().uuidString)", content: content, trigger: nil)
            self.center.add(req) { error in
                DispatchQueue.main.async {
                    if let error {
                        completion(.failure(error))
                    } else {
                        completion(.success(()))
                    }
                }
            }
        }
        center.getNotificationSettings { [weak self] settings in
            switch settings.authorizationStatus {
            case .authorized, .provisional, .ephemeral:
                postTest()
            case .notDetermined:
                self?.requestAuthorization { result in
                    switch result {
                    case .success(true):
                        postTest()
                    case .success(false):
                        DispatchQueue.main.async {
                            completion(.failure(NSError(
                                domain: "com.codebridge.notifications",
                                code: 2,
                                userInfo: [NSLocalizedDescriptionKey: L10n.text("notifications.test.not_granted", fallback: "Notification permission was not granted. Enable CodeBridge in macOS System Settings → Notifications.")]
                            )))
                        }
                    case .failure(let err):
                        DispatchQueue.main.async { completion(.failure(err)) }
                    }
                }
            case .denied:
                self?.refreshAuthorizationState(completion: nil)
                DispatchQueue.main.async {
                    completion(.failure(NSError(
                        domain: "com.codebridge.notifications",
                        code: 3,
                        userInfo: [NSLocalizedDescriptionKey: L10n.text("notifications.test.denied", fallback: "Notifications are blocked for CodeBridge in macOS System Settings → Notifications.")]
                    )))
                }
            @unknown default:
                postTest()
            }
        }
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
                                withCompletionHandler completionHandler: @escaping () -> Void) {
        defer { completionHandler() }
        let userInfo = response.notification.request.content.userInfo
        if let approvalID = userInfo["approval_id"] as? String,
           approvalID.hasPrefix("apr_"), approvalID.utf8.count <= 64 {
            DispatchQueue.main.async { [weak self] in
                NSApp?.activate(ignoringOtherApps: true)
                self?.open?(approvalID)
            }
            return
        }
        if let kind = userInfo["kind"] as? String {
            switch kind {
            case "run":
                let runID = (userInfo["run_id"] as? String) ?? ""
                DispatchQueue.main.async { [weak self] in
                    NSApp?.activate(ignoringOtherApps: true)
                    self?.onOpenCompletion?(runID)
                }
            case "dot_message":
                let messageID = (userInfo["message_id"] as? String) ?? ""
                DispatchQueue.main.async { [weak self] in
                    NSApp?.activate(ignoringOtherApps: true)
                    self?.onOpenMessage?(messageID)
                }
            default:
                break
            }
        }
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter,
                                willPresent notification: UNNotification,
                                withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void) {
        if DesktopPreferences.shared.notifySound {
            completionHandler([.banner, .sound, .list])
        } else {
            completionHandler([.banner, .list])
        }
    }
}

/// Notification-less fallback for processes without a real app bundle (the
/// xctest runner): authoritative status reads and the menu counter keep
/// working; only the banner is absent.
final class UnavailableApprovalNotificationPresenter: ApprovalNotificationPresenting {
    var authorizationDescription = L10n.text("common.unavailable", fallback: "Unavailable")
    func activate(open: @escaping (String) -> Void) {}
    func submit(approvalID: String, failed: @escaping (String) -> Void) {
        failed(L10n.text("notifications.unavailable", fallback: "Approval notifications are unavailable in this process."))
    }
    func requestAuthorization(completion: @escaping (Result<Bool, Error>) -> Void) {
        completion(.success(false))
    }
}

/// Main-thread state with one serialized transport worker. Notifications are
/// hints; every count, deadline and click is derived from approval_status.
final class ApprovalMonitor {
    private let feed: ApprovalFeed
    private let presenter: ApprovalNotificationPresenting
    private let worker = DispatchQueue(label: "com.codebridge.approval.monitor")
    private var generation = UUID()
    private var timer: Timer?
    private var running = false
    private var busy = false
    private var again = false
    private var requestedReviewID: String?
    private var announced: Set<String> = []

    private(set) var status: ApprovalManagementStatus?
    private(set) var observedAt: Date?
    private(set) var error: String?
    private(set) var stale = true
    var onChange: (() -> Void)?
    var onReview: ((String) -> Void)?
    var onOpenCompletion: ((String) -> Void)?
    var onOpenMessage: ((String) -> Void)?

    init(socketPath: String = HostIPCPaths.socketPath,
         feed: ApprovalFeed? = nil,
         presenter: ApprovalNotificationPresenting? = nil) {
        self.feed = feed ?? HostApprovalFeed(socketPath: socketPath)
        self.presenter = presenter ?? Self.defaultPresenter()
    }

    /// UNUserNotificationCenter needs a real .app bundle proxy; the xctest
    /// runner's main bundle (Developer/usr/bin) is not one and `.current()`
    /// raises there. A non-app process degrades to the notification-less
    /// presenter; authoritative status reads and the menu counter continue.
    private static func defaultPresenter() -> ApprovalNotificationPresenting {
        Bundle.main.bundleURL.pathExtension == "app" ? SystemApprovalNotificationPresenter() : UnavailableApprovalNotificationPresenter()
    }

    var pendingCount: Int { status?.pending.count ?? 0 }
    var notificationAuthorization: String { presenter.authorizationDescription }
    var notificationAuthState: NotificationAuthState { presenter.authorizationState }

    func start() {
        guard !running else { return }
        running = true
        generation = UUID()
        presenter.setRouteHandlers(
            onCompletion: { [weak self] runID in self?.onOpenCompletion?(runID) },
            onMessage: { [weak self] messageID in self?.onOpenMessage?(messageID) }
        )
        presenter.activate { [weak self] approvalID in self?.open(approvalID) }
        timer = Timer.scheduledTimer(withTimeInterval: 10, repeats: true) { [weak self] _ in self?.refresh() }
        refresh()
    }

    func refreshNotificationAuthorizationState(completion: ((NotificationAuthState, String) -> Void)? = nil) {
        presenter.refreshAuthorizationState { [weak self] state, text in
            completion?(state, text)
            self?.onChange?()
        }
    }

    func sendTestNotification(completion: @escaping (Result<Void, Error>) -> Void) {
        presenter.sendTestNotification { [weak self] result in
            self?.refreshNotificationAuthorizationState(completion: nil)
            completion(result)
        }
    }

    func stop() {
        running = false
        generation = UUID()
        busy = false
        again = false
        timer?.invalidate()
        timer = nil
        worker.async { [feed] in feed.close() }
    }

    func requestNotificationAuthorization(completion: @escaping (String) -> Void) {
        presenter.requestAuthorization { result in
            DispatchQueue.main.async {
                switch result {
                case .success(true): completion(L10n.text("notifications.enabled", fallback: "Approval notifications enabled."))
                case .success(false): completion(L10n.text("notifications.disabled", fallback: "Approval notifications remain disabled. Pending counts still update in the menu bar."))
                case .failure(let error): completion(L10n.format("notifications.request_failed", fallback: "Approval notification request failed: %@. Pending counts still update in the menu bar.", error.localizedDescription))
                }
                self.onChange?()
            }
        }
    }

    func refresh() {
        guard running else { return }
        guard !busy else { again = true; return }
        busy = true
        let token = generation
        let wake: (String?) -> Void = { [weak self] _ in
            DispatchQueue.main.async {
                guard let self, self.running, self.generation == token else { return }
                self.refresh()
            }
        }
        let disconnected: () -> Void = { [weak self] in
            DispatchQueue.main.async {
                guard let self, self.running, self.generation == token else { return }
                self.stale = true
                self.error = L10n.text("approval.connection_lost", fallback: "Approval connection lost; retrying")
                self.onChange?()
            }
        }
        worker.async { [self] in
            let result = Result { () throws -> ApprovalManagementStatus in
                try feed.connect(wake: wake, disconnected: disconnected)
                let value = try feed.read()
                try value.validate()
                return value
            }
            DispatchQueue.main.async { [weak self] in
                guard let self, self.running, self.generation == token else { return }
                self.busy = false
                switch result {
                case .success(let value):
                    let live = Set(value.pending.map(\.approval_id))
                    let fresh = live.subtracting(self.announced)
                    self.announced = live
                    self.status = value
                    self.observedAt = Date()
                    self.stale = false
                    self.error = nil
                    if let requested = self.requestedReviewID {
                        self.requestedReviewID = nil
                        if value.pending.contains(where: { $0.approval_id == requested }) {
                            self.onReview?(requested)
                        }
                    }
                    for approvalID in fresh.sorted() {
                        self.presenter.submit(approvalID: approvalID) { [weak self] message in
                            DispatchQueue.main.async {
                                self?.error = message
                                self?.onChange?()
                            }
                        }
                    }
                case .failure(let failure):
                    self.stale = true
                    self.error = String(describing: failure)
                }
                self.onChange?()
                if self.again { self.again = false; self.refresh() }
            }
        }
    }

    private func open(_ approvalID: String) {
        requestedReviewID = approvalID
        refresh()
    }
}
