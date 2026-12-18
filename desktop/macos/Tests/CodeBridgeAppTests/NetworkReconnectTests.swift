@testable import CodeBridgeApp
import CodeBridgeIPC
import XCTest

final class NetworkReconnectTests: XCTestCase {
    func testCoordinatorHandlesBaselineWifiSwitchOfflineAndWake() {
        let coordinator = NetworkReconnectCoordinator(debounce: 2.0, cooldown: 10.0)
        let t0 = Date(timeIntervalSince1970: 1_700_000_000)

        // 1. Initial satisfied baseline does not trigger reconnect.
        XCTAssertEqual(
            coordinator.observe(.init(satisfied: true, fingerprint: "en0:wifi|en0=192.168.1.5"), now: t0),
            .none
        )
        XCTAssertEqual(
            coordinator.observe(.init(satisfied: true, fingerprint: "en0:wifi|en0=192.168.1.5"), now: t0.addingTimeInterval(3)),
            .none
        )

        // 2. Switching Wi-Fi schedules a debounced network_change reconnect.
        let t1 = t0.addingTimeInterval(5)
        XCTAssertEqual(
            coordinator.observe(.init(satisfied: true, fingerprint: "en0:wifi|en0=10.0.0.12"), now: t1),
            .scheduleReconnect(reason: "network_change", delay: 2.0)
        )
        coordinator.markReconnectDispatched(now: t1.addingTimeInterval(2.0))

        // 3. Cooldown suppresses rapid flapping within 10s.
        XCTAssertEqual(
            coordinator.observe(.init(satisfied: true, fingerprint: "en0:wifi|en0=10.0.0.13"), now: t1.addingTimeInterval(5.0)),
            .none
        )

        // 4. Going offline reports offlineChanged(true) and never schedules reconnect.
        let t2 = t1.addingTimeInterval(15.0)
        XCTAssertEqual(
            coordinator.observe(.init(satisfied: false, fingerprint: ""), now: t2),
            .offlineChanged(true)
        )
        XCTAssertEqual(coordinator.observeWake(now: t2.addingTimeInterval(1.0)), .none)

        // 5. Returning online schedules reconnect even if the same IP returns.
        let t3 = t2.addingTimeInterval(4.0)
        XCTAssertEqual(
            coordinator.observe(.init(satisfied: true, fingerprint: "en0:wifi|en0=10.0.0.13"), now: t3),
            .scheduleReconnect(reason: "network_change", delay: 2.0)
        )
        coordinator.markReconnectDispatched(now: t3.addingTimeInterval(2.0))

        // 6. Wake after cooldown schedules wake reconnect.
        let tWake = t3.addingTimeInterval(20.0)
        XCTAssertEqual(
            coordinator.observeWake(now: tWake),
            .scheduleReconnect(reason: "wake", delay: 2.0)
        )
    }

    @MainActor
    func testViewModelDegradedStateAndManualReconnect() {
        let reconnectCalled = expectation(description: "reconnect action called")
        let vm = DesktopWorkspaceViewModel(
            loadOverview: {
                DaemonOverviewSnapshot(connected: true, tunnelState: "restarting", tunnelConfigured: true)
            },
            reconnectChannelsAction: { targets, reason in
                XCTAssertEqual(targets, ["all"])
                XCTAssertEqual(reason, "manual")
                reconnectCalled.fulfill()
                return DaemonClient.HubReconnectOutcome(
                    result: HubReconnectResult(
                        reason: reason,
                        reconnected: ["cloudflare", "tunnel"],
                        skipped: ["hub_link"],
                        tunnel: TunnelStatusResult(configured: true, supervised: true, state: "running", pid: 4321, restarts: 0, lastError: nil, tunnelID: "tun_demo", apiKeyFile: nil, binary: nil, source: "override"),
                        cloudflare: CloudflareTunnelStatusResult(enabled: true, mode: "quick", state: "running", pid: 5432, restarts: 0, binary: "/opt/homebrew/bin/cloudflared", binary_found: true, target_url: "http://127.0.0.1:8090", public_url: nil, detected_url: "https://fresh-wifi.trycloudflare.com", effective_url: "https://fresh-wifi.trycloudflare.com", token_file: nil, has_token: false, last_error: nil, source: "override"),
                        hub_link: HubLinkStatusResult(configured: false, connected: false, state: "not_configured")
                    ),
                    error: nil
                )
            }
        )

        vm.overview = DaemonOverviewSnapshot(connected: true, tunnelState: "restarting", tunnelConfigured: true)
        vm.cfTunnelStatus = CloudflareTunnelStatusResult(
            enabled: true,
            mode: "quick",
            state: "backoff",
            binary_found: true,
            last_error: "quick tunnel expired"
        )
        XCTAssertTrue(vm.hasAnyRemoteChannelConfigured)
        XCTAssertNotNil(vm.degradedRemoteChannelSummary)

        vm.reconnectChannels(targets: ["all"], reason: "manual")
        wait(for: [reconnectCalled], timeout: 3.0)

        let updated = expectation(description: "view model updated")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) {
            XCTAssertEqual(vm.cfTunnelStatus?.state, "running")
            XCTAssertEqual(vm.cfTunnelStatus?.effective_url, "https://fresh-wifi.trycloudflare.com")
            XCTAssertEqual(vm.overview.tunnelState, "running")
            XCTAssertNil(vm.degradedRemoteChannelSummary)
            XCTAssertNotNil(vm.serviceActionMessage)
            XCTAssertFalse(vm.serviceActionIsError)
            updated.fulfill()
        }
        wait(for: [updated], timeout: 2.0)
    }

    func testMenuBarExposesReconnectItemAndReflectsRemoteDegradation() {
        let controller = MenuBarController(
            mode: .normal,
            checkConnection: {},
            checkRemoteDegraded: { true }
        )
        defer { controller.shutdown() }

        let reconnectItem = controller.statusItem.menu?.items.first {
            $0.identifier?.rawValue == "channels.reconnect"
        }
        XCTAssertNotNil(reconnectItem)

        controller.refreshConnection()
        let exp = expectation(description: "menu bar status updated")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.2) {
            let statusItem = controller.statusItem.menu?.items.first {
                $0.identifier?.rawValue == "connection.status"
            }
            XCTAssertEqual(
                statusItem?.title,
                L10n.text("menu.connection.reconnecting", fallback: "Connected · Reconnecting…")
            )
            XCTAssertEqual(reconnectItem?.isEnabled, true)
            exp.fulfill()
        }
        wait(for: [exp], timeout: 2.0)
    }

    @MainActor
    func testViewModelAutoPollsCloudflareRecoveryWhileWindowVisible() {
        final class Counter: @unchecked Sendable {
            private let lock = NSLock()
            private var value = 0
            func next() -> Int {
                lock.lock()
                defer { lock.unlock() }
                value += 1
                return value
            }
            func current() -> Int {
                lock.lock()
                defer { lock.unlock() }
                return value
            }
        }
        let counter = Counter()

        let vm = DesktopWorkspaceViewModel(
            loadOverview: {
                DaemonOverviewSnapshot(connected: true, tunnelState: "running", tunnelConfigured: true)
            },
            loadTunnelStatus: {
                DaemonClient.TunnelOutcome(
                    status: TunnelStatusResult(configured: true, supervised: true, state: "running", pid: 1001, restarts: 0, lastError: nil, tunnelID: "tun_demo", apiKeyFile: nil, binary: nil, source: "override"),
                    error: nil
                )
            },
            loadHubStatus: {
                DaemonClient.HubLinkOutcome(
                    status: HubLinkStatusResult(configured: false, connected: false, state: "not_configured"),
                    error: nil
                )
            },
            loadCloudflareTunnelStatus: {
                let count = counter.next()
                if count <= 1 {
                    return DaemonClient.CloudflareTunnelOutcome(
                        status: CloudflareTunnelStatusResult(
                            enabled: true,
                            mode: "named",
                            state: "backoff",
                            pid: 2001,
                            restarts: 1,
                            binary: "/opt/homebrew/bin/cloudflared",
                            binary_found: true,
                            target_url: "http://127.0.0.1:8090",
                            public_url: "https://cb.example.com",
                            has_token: true,
                            ready_connections: 0,
                            last_error: "cloudflare QUIC connection dropped; reconnecting",
                            source: "override"
                        ),
                        error: nil
                    )
                }
                return DaemonClient.CloudflareTunnelOutcome(
                    status: CloudflareTunnelStatusResult(
                        enabled: true,
                        mode: "named",
                        state: "running",
                        pid: 2002,
                        restarts: 1,
                        binary: "/opt/homebrew/bin/cloudflared",
                        binary_found: true,
                        target_url: "http://127.0.0.1:8090",
                        public_url: "https://cb.example.com",
                        effective_url: "https://cb.example.com",
                        has_token: true,
                        ready_connections: 4,
                        transport_protocol: "http2",
                        source: "override"
                    ),
                    error: nil
                )
            }
        )
        vm.channelDegradedPollInterval = 0.08
        vm.channelIdlePollInterval = 60.0
        vm.windowDidAppear()
        defer { vm.windowDidClose() }

        let recovered = expectation(description: "cloudflare auto-recovery polled into UI")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.45) {
            XCTAssertEqual(vm.cfTunnelStatus?.state, "running")
            XCTAssertEqual(vm.cfTunnelStatus?.ready_connections, 4)
            XCTAssertEqual(vm.cfTunnelStatus?.transport_protocol, "http2")
            XCTAssertNil(vm.degradedRemoteChannelSummary)
            recovered.fulfill()
        }
        wait(for: [recovered], timeout: 2.0)

        vm.windowDidClose()
        let countAtClose = counter.current()
        let stopped = expectation(description: "polling stops after window closes")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.2) {
            XCTAssertEqual(counter.current(), countAtClose)
            stopped.fulfill()
        }
        wait(for: [stopped], timeout: 2.0)
    }

    @MainActor
    func testReconnectFeedbackClearsAutomaticallyAfterRecoveryRefresh() {
        let vm = DesktopWorkspaceViewModel(
            loadOverview: {
                DaemonOverviewSnapshot(connected: true, tunnelState: "running", tunnelConfigured: true)
            },
            loadCloudflareTunnelStatus: {
                DaemonClient.CloudflareTunnelOutcome(
                    status: CloudflareTunnelStatusResult(
                        enabled: true,
                        mode: "named",
                        state: "running",
                        pid: 3100,
                        restarts: 1,
                        binary_found: true,
                        public_url: "https://cb.example.com",
                        effective_url: "https://cb.example.com",
                        has_token: true,
                        ready_connections: 4,
                        transport_protocol: "http2",
                        source: "override"
                    ),
                    error: nil
                )
            },
            reconnectChannelsAction: { targets, reason in
                DaemonClient.HubReconnectOutcome(
                    result: HubReconnectResult(
                        reason: reason,
                        reconnected: targets == ["cloudflare"] ? ["cloudflare"] : ["cloudflare"],
                        skipped: [],
                        cloudflare: CloudflareTunnelStatusResult(
                            enabled: true,
                            mode: "named",
                            state: "restarting",
                            pid: 3099,
                            restarts: 1,
                            binary_found: true,
                            public_url: "https://cb.example.com",
                            has_token: true,
                            source: "override"
                        )
                    ),
                    error: nil
                )
            }
        )

        // Single-target Cloudflare reconnect shows feedback immediately, then clears once running is polled.
        vm.reconnectChannels(targets: ["cloudflare"], reason: "manual")
        let afterTrigger = expectation(description: "cf reconnect feedback set")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.12) {
            XCTAssertNotNil(vm.cfFeedback)
            XCTAssertFalse(vm.cfFeedbackIsError)
            afterTrigger.fulfill()
        }
        wait(for: [afterTrigger], timeout: 2.0)

        vm.refreshCloudflareTunnel(silent: true)
        let afterCFRecovery = expectation(description: "cf reconnect feedback cleared on running")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.12) {
            XCTAssertEqual(vm.cfTunnelStatus?.state, "running")
            XCTAssertNil(vm.cfFeedback)
            afterCFRecovery.fulfill()
        }
        wait(for: [afterCFRecovery], timeout: 2.0)

        // All-channel reconnect notice clears once overview + CF confirm no degraded channels remain.
        vm.reconnectChannels(targets: ["all"], reason: "manual")
        let afterAllTrigger = expectation(description: "all reconnect feedback set")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.12) {
            XCTAssertNotNil(vm.serviceActionMessage)
            XCTAssertFalse(vm.serviceActionIsError)
            afterAllTrigger.fulfill()
        }
        wait(for: [afterAllTrigger], timeout: 2.0)

        vm.refreshCloudflareTunnel(silent: true)
        let afterAllRecovery = expectation(description: "serviceActionMessage cleared on recovery")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.12) {
            XCTAssertNil(vm.degradedRemoteChannelSummary)
            XCTAssertNil(vm.serviceActionMessage)
            afterAllRecovery.fulfill()
        }
        wait(for: [afterAllRecovery], timeout: 2.0)
    }
}
