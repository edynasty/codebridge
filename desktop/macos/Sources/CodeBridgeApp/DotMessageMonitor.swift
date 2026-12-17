import CodeBridgeIPC
import Foundation
import UserNotifications

/// Lightweight background listener for inbound `host.message.received` pushes
/// over Host IPC. Keeps the menu bar badge fresh and posts native macOS
/// notifications (when already authorized) even while the Records window is closed.
final class DotMessageMonitor {
    private let socketPath: String
    private let worker = DispatchQueue(label: "com.codebridge.dot.monitor", qos: .utility)
    private var session: HostIPCSession?
    private var reconnectTimer: Timer?
    private var running = false
    private var generation = UUID()

    var onMessageReceived: ((DotMessageNotifyPayload) -> Void)?

    init(socketPath: String = HostIPCPaths.socketPath) {
        self.socketPath = socketPath
    }

    func start() {
        guard !running else { return }
        running = true
        generation = UUID()
        connectAsync()
        reconnectTimer = Timer.scheduledTimer(withTimeInterval: 15, repeats: true) { [weak self] _ in
            self?.ensureConnected()
        }
    }

    func stop() {
        running = false
        generation = UUID()
        reconnectTimer?.invalidate()
        reconnectTimer = nil
        worker.async { [weak self] in
            self?.closeSession()
        }
    }

    private func ensureConnected() {
        guard running else { return }
        let token = generation
        worker.async { [weak self] in
            guard let self else { return }
            if self.session?.isConnected == true { return }
            self.openSession(token: token)
        }
    }

    private func connectAsync() {
        let token = generation
        worker.async { [weak self] in
            self?.openSession(token: token)
        }
    }

    private func openSession(token: UUID) {
        closeSession()
        let next = HostIPCSession(configuration: .init(
            socketPath: socketPath,
            role: HostIPCRole.app,
            capabilities: ["host", "runtime", "notify"],
            onNotification: { [weak self] note in
                guard let payload = DotMessageNotifyPayload.decode(note) else { return }
                self?.postBannerIfAuthorized(payload)
                DispatchQueue.main.async {
                    guard let self, self.running, self.generation == token else { return }
                    self.onMessageReceived?(payload)
                }
            }
        ))
        do {
            _ = try next.connect(arbiterInstance: "dot-monitor-\(UUID().uuidString)")
            next.onPeerDisconnect { [weak self] in
                self?.worker.async {
                    self?.closeSession()
                }
            }
            self.session = next
        } catch {
            // Daemon may still be starting; reconnectTimer retries cleanly.
            next.shutdown()
        }
    }

    private func closeSession() {
        session?.onPeerDisconnect(nil)
        session?.shutdown()
        session = nil
    }

    private func postBannerIfAuthorized(_ payload: DotMessageNotifyPayload) {
        guard Bundle.main.bundleURL.pathExtension == "app" else { return }
        let isTaskAlert = payload.channel == "runs"
            || ["completed", "failed", "blocked"].contains(payload.status.lowercased())
        let enabled = isTaskAlert
            ? (DesktopPreferences.shared.notifyTaskCompletions || DesktopPreferences.shared.notifyMessages)
            : DesktopPreferences.shared.notifyMessages
        guard enabled else { return }
        let center = UNUserNotificationCenter.current()
        center.getNotificationSettings { settings in
            guard settings.authorizationStatus == .authorized || settings.authorizationStatus == .provisional else {
                return
            }
            let content = UNMutableNotificationContent()
            content.title = payload.title.isEmpty
                ? L10n.text("dot.notification.title", fallback: "New Message Received")
                : payload.title
            content.body = payload.body.isEmpty
                ? L10n.text("dot.notification.body", fallback: "Open CodeBridge Messages to view details.")
                : payload.body
            if DesktopPreferences.shared.notifySound {
                content.sound = .default
            }
            content.userInfo = [
                "kind": "dot_message",
                "message_id": payload.message_id,
                "channel": payload.channel,
                "task_id": payload.task_id,
            ]
            let requestID = payload.message_id.isEmpty ? "dot-\(UUID().uuidString)" : "dot-\(payload.message_id)"
            center.add(UNNotificationRequest(identifier: requestID, content: content, trigger: nil), withCompletionHandler: nil)
        }
    }
}
