import AppKit
import CodeBridgeIPC
import Darwin
import Foundation
import Network

/// Pure, deterministic state machine deciding when a macOS network path change
/// (Wi-Fi switch, interface change, DHCP IP change, offline→online) or system
/// wake should trigger a remote-channel reconnect.
final class NetworkReconnectCoordinator {
    struct PathSnapshot: Equatable {
        let satisfied: Bool
        let fingerprint: String
    }

    enum Action: Equatable {
        case none
        case offlineChanged(Bool)
        case scheduleReconnect(reason: String, delay: TimeInterval)
    }

    private let debounce: TimeInterval
    private let cooldown: TimeInterval

    private var initialized = false
    private var settledFingerprint: String?
    private var offline = false
    private var lastTriggerAt: Date?

    init(debounce: TimeInterval = 2.0, cooldown: TimeInterval = 10.0) {
        self.debounce = debounce
        self.cooldown = cooldown
    }

    func observe(_ snapshot: PathSnapshot, now: Date = Date()) -> Action {
        if !initialized {
            initialized = true
            offline = !snapshot.satisfied
            settledFingerprint = snapshot.satisfied ? snapshot.fingerprint : nil
            return snapshot.satisfied ? .none : .offlineChanged(true)
        }

        if !snapshot.satisfied {
            let changed = !offline
            offline = true
            settledFingerprint = nil
            return changed ? .offlineChanged(true) : .none
        }

        let recoveredFromOffline = offline
        offline = false

        let changedPath = settledFingerprint != snapshot.fingerprint
        guard recoveredFromOffline || changedPath else {
            return .none
        }

        settledFingerprint = snapshot.fingerprint
        if let last = lastTriggerAt, now.timeIntervalSince(last) < cooldown {
            return recoveredFromOffline ? .offlineChanged(false) : .none
        }
        return .scheduleReconnect(reason: "network_change", delay: debounce)
    }

    func observeWake(now: Date = Date()) -> Action {
        guard !offline else { return .none }
        if let last = lastTriggerAt, now.timeIntervalSince(last) < cooldown {
            return .none
        }
        return .scheduleReconnect(reason: "wake", delay: debounce)
    }

    func markReconnectDispatched(now: Date = Date()) {
        lastTriggerAt = now
    }
}

/// Native macOS network & wake monitor using `NWPathMonitor` +
/// `NSWorkspace.didWakeNotification`. Automatically triggers `hub.reconnect`
/// after Wi-Fi switches or sleep/wake so stale Cloudflare/OpenAI/Hub sockets
/// recover within seconds.
final class NetworkReconnectMonitor {
    typealias ReconnectInvoker = (_ reason: String) -> DaemonClient.HubReconnectOutcome

    private let queue = DispatchQueue(label: "com.codebridge.app.netwatch", qos: .utility)
    private let coordinator: NetworkReconnectCoordinator
    private let reconnectInvoker: ReconnectInvoker

    private var pathMonitor: NWPathMonitor?
    private var wakeObserver: NSObjectProtocol?
    private var pendingWork: DispatchWorkItem?
    private var started = false

    var onOfflineChanged: ((Bool) -> Void)?
    var onReconnectCompleted: ((DaemonClient.HubReconnectOutcome, String) -> Void)?

    init(
        debounce: TimeInterval = 2.0,
        cooldown: TimeInterval = 10.0,
        reconnectInvoker: @escaping ReconnectInvoker = { reason in
            DaemonClient.hubReconnect(targets: ["all"], reason: reason)
        }
    ) {
        self.coordinator = NetworkReconnectCoordinator(debounce: debounce, cooldown: cooldown)
        self.reconnectInvoker = reconnectInvoker
    }

    func start() {
        queue.async { [weak self] in
            guard let self, !self.started else { return }
            self.started = true

            let monitor = NWPathMonitor()
            monitor.pathUpdateHandler = { [weak self] path in
                guard let self else { return }
                let snapshot = Self.snapshot(from: path)
                self.handleAction(self.coordinator.observe(snapshot), isOffline: !snapshot.satisfied)
            }
            monitor.start(queue: self.queue)
            self.pathMonitor = monitor

            DispatchQueue.main.async { [weak self] in
                guard let self else { return }
                self.wakeObserver = NSWorkspace.shared.notificationCenter.addObserver(
                    forName: NSWorkspace.didWakeNotification,
                    object: nil,
                    queue: nil
                ) { [weak self] _ in
                    self?.queue.async { [weak self] in
                        guard let self else { return }
                        self.handleAction(self.coordinator.observeWake(), isOffline: false)
                    }
                }
            }
        }
    }

    func stop() {
        queue.async { [weak self] in
            guard let self else { return }
            self.started = false
            self.pendingWork?.cancel()
            self.pendingWork = nil
            self.pathMonitor?.cancel()
            self.pathMonitor = nil
            DispatchQueue.main.async { [weak self] in
                if let observer = self?.wakeObserver {
                    NSWorkspace.shared.notificationCenter.removeObserver(observer)
                    self?.wakeObserver = nil
                }
            }
        }
    }

    private func handleAction(_ action: NetworkReconnectCoordinator.Action, isOffline: Bool) {
        switch action {
        case .none:
            break
        case .offlineChanged(let offline):
            if offline {
                pendingWork?.cancel()
                pendingWork = nil
            }
            DispatchQueue.main.async { [weak self] in
                self?.onOfflineChanged?(offline)
            }
        case .scheduleReconnect(let reason, let delay):
            DispatchQueue.main.async { [weak self] in
                self?.onOfflineChanged?(isOffline)
            }
            pendingWork?.cancel()
            let work = DispatchWorkItem { [weak self] in
                guard let self, self.started else { return }
                self.coordinator.markReconnectDispatched()
                let outcome = self.reconnectInvoker(reason)
                DispatchQueue.main.async { [weak self] in
                    self?.onReconnectCompleted?(outcome, reason)
                }
            }
            pendingWork = work
            queue.asyncAfter(deadline: .now() + delay, execute: work)
        }
    }

    /// Combines NWPath interface metadata with active non-loopback IP addresses
    /// so switching Wi-Fi SSIDs, VPNs, or DHCP leases produces a distinct fingerprint.
    private static func snapshot(from path: NWPath) -> NetworkReconnectCoordinator.PathSnapshot {
        let satisfied = path.status == .satisfied
        guard satisfied else {
            return .init(satisfied: false, fingerprint: "")
        }
        let ifaceSummary = path.availableInterfaces
            .map { "\($0.name):\(interfaceTypeName($0.type))" }
            .sorted()
            .joined(separator: ",")
        let ipSummary = activeNonLoopbackAddresses()
        let gatewaySummary = path.gateways.map { $0.debugDescription }.sorted().joined(separator: ",")
        let fp = "\(ifaceSummary)|\(ipSummary)|\(gatewaySummary)"
        return .init(satisfied: true, fingerprint: fp)
    }

    private static func interfaceTypeName(_ type: NWInterface.InterfaceType) -> String {
        switch type {
        case .wifi: return "wifi"
        case .wiredEthernet: return "ethernet"
        case .cellular: return "cellular"
        case .loopback: return "loopback"
        case .other: return "other"
        @unknown default: return "unknown"
        }
    }

    private static func activeNonLoopbackAddresses() -> String {
        var addrs: UnsafeMutablePointer<ifaddrs>?
        guard getifaddrs(&addrs) == 0, let first = addrs else { return "" }
        defer { freeifaddrs(first) }

        var items: [String] = []
        var cursor: UnsafeMutablePointer<ifaddrs>? = first
        while let current = cursor {
            defer { cursor = current.pointee.ifa_next }
            let flags = Int32(current.pointee.ifa_flags)
            let isUp = (flags & IFF_UP) != 0
            let isLoopback = (flags & IFF_LOOPBACK) != 0
            guard isUp, !isLoopback, let sa = current.pointee.ifa_addr else { continue }
            let family = Int32(sa.pointee.sa_family)
            guard family == AF_INET || family == AF_INET6 else { continue }
            var host = [CChar](repeating: 0, count: Int(NI_MAXHOST))
            let saLen = socklen_t(sa.pointee.sa_len)
            if getnameinfo(sa, saLen, &host, socklen_t(host.count), nil, 0, NI_NUMERICHOST) == 0 {
                let ip = String(cString: host)
                if ip.hasPrefix("fe80:") || ip.hasPrefix("169.254.") || ip == "127.0.0.1" || ip == "::1" {
                    continue
                }
                let name = String(cString: current.pointee.ifa_name)
                items.append("\(name)=\(ip)")
            }
        }
        return items.sorted().joined(separator: ";")
    }
}
