import Foundation
import CodeBridgeIPC
import UserNotifications
import CryptoKit

protocol CompletionFeed: AnyObject {
    func connect(wake: @escaping () -> Void, disconnected: @escaping () -> Void) throws
    func read(storeID: String?, after: Int?) throws -> CompletionPage
    func close()
}

/// Separate read-only signed App connection; never constructs a Computer host.
final class HostCompletionFeed: CompletionFeed {
    private let socketPath: String
    private var session: HostIPCSession?
    init(socketPath: String) { self.socketPath = socketPath }
    func connect(wake: @escaping () -> Void, disconnected: @escaping () -> Void) throws {
        if session?.isConnected == true { return }
        close()
        let session = HostIPCSession(configuration: .init(socketPath: socketPath,
            role: HostIPCRole.app, capabilities: ["host", "runtime", "notify"], onNotification: { note in
                if note.method == "notify.post", note.params?["kind"]?.stringValue == "run" { wake() }
            }))
        _ = try session.connect(arbiterInstance: UUID().uuidString)
        session.onPeerDisconnect(disconnected)
        self.session = session
    }
    func read(storeID: String?, after: Int?) throws -> CompletionPage {
        try CompletionReadClient(socketPath: socketPath).read(storeID: storeID, after: after)
    }
    func close() { session?.onPeerDisconnect(nil); session?.shutdown(); session = nil }
}

protocol CompletionPresenting {
    func submit(_ event: CompletionEvent, failed: @escaping (String) -> Void)
}

struct AuthorizedCompletionPresenter: CompletionPresenting {
    func submit(_ event: CompletionEvent, failed: @escaping (String) -> Void) {
        guard Bundle.main.bundleURL.pathExtension == "app" else { return }
        guard DesktopPreferences.shared.notifyTaskCompletions else { return }
        let center = UNUserNotificationCenter.current()
        center.getNotificationSettings { settings in
            guard settings.authorizationStatus == .authorized || settings.authorizationStatus == .provisional else { return }
            let content = UNMutableNotificationContent()
            let shortRun = String(event.run_id.prefix(12))
            switch event.status {
            case "completed":
                content.title = L10n.text("notification.completion.title.completed", fallback: "Task completed")
            case "failed":
                content.title = L10n.text("notification.completion.title.failed", fallback: "Task failed")
            case "cancelled":
                content.title = L10n.text("notification.completion.title.cancelled", fallback: "Task cancelled")
            case "timeout":
                content.title = L10n.text("notification.completion.title.timeout", fallback: "Task timed out")
            case "interrupted":
                content.title = L10n.text("notification.completion.title.interrupted", fallback: "Task interrupted")
            default:
                content.title = L10n.text("notification.completion.title", fallback: "Task finished")
            }
            content.body = L10n.format(
                "notification.completion.body_with_run",
                fallback: "Run %@ finished. Click to open CodeBridge and view the result.",
                shortRun
            )
            if DesktopPreferences.shared.notifySound {
                content.sound = .default
            }
            content.userInfo = [
                "kind": "run",
                "run_id": event.run_id,
                "notification_id": event.notification_id,
                "status": event.status,
            ]
            center.add(UNNotificationRequest(identifier: event.notification_id, content: content, trigger: nil)) { error in
                if let error { failed("System banner submission failed: \(error.localizedDescription)") }
            }
        }
    }
}

/// Public-facing state is main-thread confined. One worker serializes transport and retention.
/// A generation fences stop/restart, including delayed replies and notification hints.
final class CompletionMonitor {
    private let socketPath: String
    private let feed: CompletionFeed
    private let load: () throws -> CompletionInbox?
    private let save: (CompletionInbox) throws -> Void
    private let presenter: CompletionPresenting
    private let worker = DispatchQueue(label: "com.codebridge.completion.replay")
    private var generation = UUID()
    private var timer: Timer?
    private var running = false
    private var busy = false
    private var again = false
    private var loaded = false
    private(set) var inbox: CompletionInbox?
    private(set) var error: String?
    private(set) var stale = true
    var onChange: (() -> Void)?

    init(socketPath: String = HostIPCPaths.socketPath, fileURL: URL? = nil,
         feed: CompletionFeed? = nil, presenter: CompletionPresenting = AuthorizedCompletionPresenter(),
         load: (() throws -> CompletionInbox?)? = nil, save: ((CompletionInbox) throws -> Void)? = nil) {
        self.socketPath = socketPath
        self.feed = feed ?? HostCompletionFeed(socketPath: socketPath)
        self.presenter = presenter
        let socketKey = SHA256.hash(data: Data(socketPath.utf8)).map { String(format: "%02x", $0) }.joined()
        let file = CompletionInboxFile(url: fileURL ?? URL(fileURLWithPath: HostIPCPaths.applicationSupportDirectory)
            .appendingPathComponent("completion-inbox-\(socketKey).json"))
        self.load = load ?? { try file.load(socket: socketPath) }
        self.save = save ?? { try file.save($0) }
    }

    func start() {
        guard !running else { return }
        running = true; generation = UUID()
        timer = Timer.scheduledTimer(withTimeInterval: 10, repeats: true) { [weak self] _ in self?.refresh() }
        refresh()
    }
    func stop() {
        running = false; generation = UUID(); busy = false; again = false
        timer?.invalidate(); timer = nil
        worker.async { [feed] in feed.close() }
    }
    func refresh() {
        guard running else { return }
        guard !busy else { again = true; return }
        busy = true
        let token = generation, previous = inbox, needsLoad = !loaded
        let wake: () -> Void = { [weak self] in
            DispatchQueue.main.async {
                guard let self, self.running, self.generation == token else { return }
                self.refresh()
            }
        }
        let disconnected: () -> Void = { [weak self] in
            DispatchQueue.main.async {
                guard let self, self.running, self.generation == token else { return }
                self.stale = true; self.error = "Completion connection lost; retrying"; self.onChange?()
            }
        }
        worker.async { [self] in
            var retained = previous
            var retentionLoaded = !needsLoad
            let result = Result { () throws -> (CompletionInbox, [CompletionEvent], Bool) in
                if needsLoad {
                    retained = try load()
                    try retained?.validate(socket: socketPath)
                    retentionLoaded = true
                }
                try feed.connect(wake: wake, disconnected: disconnected)
                // Bootstrap is identity-only, never a replay of historical notifications.
                let baseline = try feed.read(storeID: nil, after: nil)
                try baseline.validate(storeID: nil, after: nil)
                if retained?.storeID != baseline.store_id {
                    let reset = try CompletionInbox(socketPath: socketPath, baseline: baseline)
                    try save(reset)
                    return (reset, [], false)
                }
                var candidate = retained!
                try candidate.validate(socket: socketPath)
                let page = try feed.read(storeID: candidate.storeID, after: candidate.cursor)
                let fresh = try candidate.apply(page)
                try save(candidate) // durable retention precedes state acknowledgement and optional banner
                return (candidate, fresh, page.has_more)
            }
            let offlineInbox = retained
            let didLoadRetention = retentionLoaded
            DispatchQueue.main.async { [weak self] in
                guard let self, self.running, self.generation == token else { return }
                self.busy = false
                switch result {
                case .success(let (snapshot, fresh, more)):
                    self.inbox = snapshot; self.loaded = true; self.stale = false; self.error = nil
                    for event in fresh {
                        self.presenter.submit(event) { [weak self] message in
                            DispatchQueue.main.async {
                                guard let self, self.running, self.generation == token else { return }
                                self.error = message; self.onChange?()
                            }
                        }
                    }
                    self.again = self.again || more
                case .failure(let failure):
                    if didLoadRetention { self.inbox = offlineInbox; self.loaded = true }
                    self.stale = true; self.error = String(describing: failure)
                }
                self.onChange?()
                if self.again { self.again = false; self.refresh() }
            }
        }
    }
}
