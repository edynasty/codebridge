import AppKit
@testable import CodeBridgeApp
import CodeBridgeIPC
import Combine
import SwiftUI
import XCTest

final class DesktopWorkspaceTests: XCTestCase {
    func testDesiredActivationPolicyRespectsModeAndFlags() {
        XCTAssertEqual(
            DesktopPreferences.desiredActivationPolicy(mode: .normal, arguments: ["CodeBridge"], showDockIcon: true),
            .regular
        )
        XCTAssertEqual(
            DesktopPreferences.desiredActivationPolicy(mode: .normal, arguments: ["CodeBridge"], showDockIcon: false),
            .accessory
        )
        XCTAssertEqual(
            DesktopPreferences.desiredActivationPolicy(
                mode: .normal,
                arguments: ["CodeBridge", "--snapshot-tunnel-window", "/tmp/out.png"],
                showDockIcon: true
            ),
            .accessory
        )
        XCTAssertEqual(
            DesktopPreferences.desiredActivationPolicy(mode: .runtimeOnly, arguments: ["CodeBridge"], showDockIcon: true),
            .accessory
        )
        XCTAssertEqual(
            DesktopPreferences.desiredActivationPolicy(mode: .approvalsOnly, arguments: ["CodeBridge"], showDockIcon: true),
            .accessory
        )
    }

    @MainActor
    func testOnboardingAndMCPConfigGeneration() throws {
        let suiteName = "com.codebridge.tests.desktop.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            loadOverview: {
                DaemonOverviewSnapshot(
                    connected: true,
                    storeWired: true,
                    schemaVersion: 14,
                    daemonTCCSafe: true,
                    tunnelState: "running",
                    tunnelConfigured: true,
                    daemonBinaryInstalled: true
                )
            }
        )

        // Initially not all steps done -> onboarding visible
        XCTAssertTrue(vm.shouldShowOnboarding)

        // Check default mcp-stdio JSON
        let data1 = try XCTUnwrap(vm.mcpConfigJSON.data(using: .utf8))
        let json1 = try XCTUnwrap(JSONSerialization.jsonObject(with: data1) as? [String: Any])
        let servers1 = try XCTUnwrap(json1["mcpServers"] as? [String: Any])
        let cb1 = try XCTUnwrap(servers1["codebridge"] as? [String: Any])
        XCTAssertEqual(cb1["args"] as? [String], ["mcp-stdio"])

        // Toggle -allow-computer
        prefs.mcpAllowComputer = true
        let data2 = try XCTUnwrap(vm.mcpConfigJSON.data(using: .utf8))
        let json2 = try XCTUnwrap(JSONSerialization.jsonObject(with: data2) as? [String: Any])
        let servers2 = try XCTUnwrap(json2["mcpServers"] as? [String: Any])
        let cb2 = try XCTUnwrap(servers2["codebridge"] as? [String: Any])
        XCTAssertEqual(cb2["args"] as? [String], ["mcp-stdio", "-allow-computer"])

        // Dismiss onboarding hides banner
        prefs.onboardingDismissed = true
        XCTAssertFalse(vm.shouldShowOnboarding)
    }

    @MainActor
    func testMenuBarExposesDesktopEntryWithoutBreakingRestrictedModes() {
        let normal = MenuBarController(mode: .normal)
        let runtime = MenuBarController(mode: .runtimeOnly)
        let approvals = MenuBarController(mode: .approvalsOnly)

        XCTAssertNotNil(normal.statusItem.menu?.items.first(where: { $0.identifier?.rawValue == "desktop.openMain" }))
        XCTAssertNotNil(runtime.statusItem.menu?.items.first(where: { $0.identifier?.rawValue == "desktop.openMain" }))
        XCTAssertNil(approvals.statusItem.menu?.items.first(where: { $0.identifier?.rawValue == "desktop.openMain" }))
    }

    @MainActor
    func testDesktopMainWindowControllerInitializesAndSwitchesSections() throws {
        let filesJSON = Data(#"{"grants":[]}"#.utf8)
        let shellJSON = Data(#"{"scope":"macos_user_identity","grants":[]}"#.utf8)
        let computerJSON = Data(#"{"generation":1,"grants":[]}"#.utf8)
        let vm = DesktopWorkspaceViewModel(
            loadOverview: { DaemonOverviewSnapshot() },
            loadFilesStatus: { try JSONDecoder().decode(NativeFileTrustStatus.self, from: filesJSON) },
            loadShellStatus: { try JSONDecoder().decode(NativeShellTrustStatus.self, from: shellJSON) },
            loadComputerStatus: { try JSONDecoder().decode(NativeComputerTrustStatus.self, from: computerJSON) },
            loadProjectsAction: { [] },
            loadTunnelStatus: { DaemonClient.TunnelOutcome(status: nil, error: nil) },
            loadCloudflareTunnelStatus: { DaemonClient.CloudflareTunnelOutcome(status: CloudflareTunnelStatusResult(), error: nil) }
        )
        let controller = DesktopMainWindowController(viewModel: vm)
        XCTAssertNotNil(controller.window)
        XCTAssertEqual(controller.window?.title, vm.selectedSection.title)
        vm.selectSection(.permissions)
        XCTAssertEqual(vm.selectedSection, .permissions)
        vm.selectSection(.connections)
        XCTAssertEqual(vm.selectedSection, .connections)
        controller.close()
    }

    @MainActor
    func testEmbeddedHTTPConfigAndTokenRotationAndHubLink() throws {
        let suiteName = "com.codebridge.tests.hub.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        let runningEmbedded = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            effectiveAddr: "127.0.0.1:8090",
            publicURL: "https://mcp.example.com",
            authMode: "bearer",
            acceptPeers: true,
            allowComputer: true,
            localHubID: "embedded-local123",
            principalID: "hub:embedded-local123",
            hostID: "mac-main",
            activeSessions: 1,
            hasLocalToken: true,
            localTokenID: "cbtok_1",
            activeTokenCount: 1,
            source: "override"
        )
        let rotatedResult = HubTokenRotateResult(
            token: "cb_test_rotated_bearer_token",
            record: HubPublicTokenRecord(
                token_id: "cbtok_2",
                label: "macOS Desktop (Local)",
                account_id: "local",
                scope_channel: "local_mcp",
                allow_computer: true
            ),
            embedded_status: runningEmbedded
        )
        let connectedLink = HubLinkStatusResult(
            configured: true,
            connected: true,
            state: "connected",
            hubURL: "https://hub.example.com",
            hubID: "hub_prod_1",
            principalID: "hub:hub_prod_1",
            hostID: "macbook-pro",
            hostName: "MacBook Pro",
            allowComputer: false,
            source: "override"
        )
        let disconnectedLink = HubLinkStatusResult(configured: false, connected: false, state: "not_configured", source: "none")

        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            loadOverview: { DaemonOverviewSnapshot(connected: true, daemonBinaryInstalled: true) },
            loadPrincipalsAction: { [] },
            loadFilesStatus: { try JSONDecoder().decode(NativeFileTrustStatus.self, from: Data(#"{"grants":[]}"#.utf8)) },
            loadShellStatus: { try JSONDecoder().decode(NativeShellTrustStatus.self, from: Data(#"{"scope":"macos_user_identity","grants":[]}"#.utf8)) },
            loadComputerStatus: { try JSONDecoder().decode(NativeComputerTrustStatus.self, from: Data(#"{"generation":1,"grants":[]}"#.utf8)) },
            loadTunnelStatus: { DaemonClient.TunnelOutcome(status: nil, error: nil) },
            loadHubStatus: { DaemonClient.HubLinkOutcome(status: disconnectedLink, error: nil) },
            configureHubAction: { params in
                XCTAssertEqual(params.hub_url, "https://hub.example.com")
                XCTAssertEqual(params.enrollment_code, "cbenroll_secret")
                return DaemonClient.HubLinkOutcome(status: connectedLink, error: nil)
            },
            disconnectHubAction: { DaemonClient.HubLinkOutcome(status: disconnectedLink, error: nil) },
            loadEmbeddedHubStatus: { DaemonClient.EmbeddedHubOutcome(status: runningEmbedded, error: nil) },
            configureEmbeddedHubAction: { _ in DaemonClient.EmbeddedHubOutcome(status: runningEmbedded, error: nil) },
            rotateHubTokenAction: { _ in DaemonClient.HubTokenRotateOutcome(result: rotatedResult, error: nil) },
            loadCloudflareTunnelStatus: { DaemonClient.CloudflareTunnelOutcome(status: CloudflareTunnelStatusResult(), error: nil) }
        )

        let exp = expectation(description: "embedded status loaded")
        vm.refreshEmbeddedHub()
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { exp.fulfill() }
        wait(for: [exp], timeout: 2.0)

        XCTAssertEqual(vm.embeddedMCPURL, "https://mcp.example.com/mcp")
        XCTAssertEqual(vm.embeddedSSEURL, "https://mcp.example.com/sse")
        XCTAssertTrue(vm.connectionStepDone)
        XCTAssertTrue(vm.embeddedHTTPConfigJSON.contains("<PASTE_BEARER_TOKEN>"))

        let rotExp = expectation(description: "token rotated")
        vm.rotateEmbeddedLocalToken()
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { rotExp.fulfill() }
        wait(for: [rotExp], timeout: 2.0)

        XCTAssertEqual(vm.latestEmbeddedToken, "cb_test_rotated_bearer_token")
        let httpData = try XCTUnwrap(vm.embeddedHTTPConfigJSON.data(using: .utf8))
        let httpJSON = try XCTUnwrap(JSONSerialization.jsonObject(with: httpData) as? [String: Any])
        let servers = try XCTUnwrap(httpJSON["mcpServers"] as? [String: Any])
        let cbHTTP = try XCTUnwrap(servers["codebridge-http"] as? [String: Any])
        XCTAssertEqual(cbHTTP["url"] as? String, "https://mcp.example.com/mcp")
        let headers = try XCTUnwrap(cbHTTP["headers"] as? [String: Any])
        XCTAssertEqual(headers["Authorization"] as? String, "Bearer cb_test_rotated_bearer_token")

        vm.hubURLInput = "https://hub.example.com"
        vm.hubEnrollmentCodeInput = "cbenroll_secret"
        let pairExp = expectation(description: "hub paired")
        vm.pairUniversalHub()
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { pairExp.fulfill() }
        wait(for: [pairExp], timeout: 2.0)

        XCTAssertEqual(vm.hubLinkStatus?.connected, true)
        XCTAssertEqual(vm.hubLinkStatus?.principal_id, "hub:hub_prod_1")
        XCTAssertEqual(vm.hubEnrollmentCodeInput, "")

        let discExp = expectation(description: "hub disconnected")
        vm.disconnectUniversalHub()
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { discExp.fulfill() }
        wait(for: [discExp], timeout: 2.0)
        XCTAssertEqual(vm.hubLinkStatus?.configured, false)
    }

    @MainActor
    func testPerPrincipalPermissionSwitching() throws {
        final class QueryBox: @unchecked Sendable {
            private let lock = NSLock()
            private var items: [(String, String?)] = []
            func append(_ pair: (String, String?)) {
                lock.lock()
                items.append(pair)
                lock.unlock()
            }
            func snapshot() -> [(String, String?)] {
                lock.lock()
                defer { lock.unlock() }
                return items
            }
        }
        let principals = [
            PrincipalInfo(callerClass: "remote_ai", principalID: "hub:prod_1", label: "Prod Hub", kind: "hub_split", active: true),
            PrincipalInfo(callerClass: "local_mcp", principalID: "local:local_mcp", label: "Local MCP", kind: "local_mcp", active: true),
        ]
        let queryBox = QueryBox()

        let vm = DesktopWorkspaceViewModel(
            loadOverview: { DaemonOverviewSnapshot() },
            loadPrincipalsAction: { principals },
            loadFilesStatusForPrincipal: { callerClass, principalID in
                queryBox.append((callerClass, principalID))
                let pid = principalID ?? "unknown"
                let json = """
                {
                  "principal_id": "\(pid)",
                  "principal_label": "\(pid)",
                  "grants": [
                    {
                      "grant_id": "nfg_test1234",
                      "caller_class": "\(callerClass)",
                      "principal_id": "\(pid)",
                      "principal_label": "\(pid)",
                      "roots": ["/tmp"],
                      "actions": ["read"],
                      "broad": false,
                      "created_at": "2026-12-17T00:00:00Z"
                    }
                  ]
                }
                """
                return try JSONDecoder().decode(NativeFileTrustStatus.self, from: Data(json.utf8))
            },
            loadShellStatusForPrincipal: { _, principalID in
                let pid = principalID ?? "unknown"
                let json = #"{"principal_id":"\#(pid)","scope":"macos_user_identity","grants":[]}"#
                return try JSONDecoder().decode(NativeShellTrustStatus.self, from: Data(json.utf8))
            },
            loadComputerStatusForPrincipal: { callerClass, principalID in
                let pid = principalID ?? "unknown"
                let json = """
                {
                  "principal_id": "\(pid)",
                  "principal_label": "\(pid)",
                  "generation": 1,
                  "grants": [
                    {
                      "grant_id": "ncg_test1234",
                      "caller_class": "\(callerClass)",
                      "principal_id": "\(pid)",
                      "principal_label": "\(pid)",
                      "can_observe": true,
                      "can_input": true,
                      "displays": ["*"],
                      "app_selectors": ["*"],
                      "created_at": "2026-12-17T00:00:00Z",
                      "revoked_at": "0001-01-01T00:00:00Z"
                    }
                  ]
                }
                """
                return try JSONDecoder().decode(NativeComputerTrustStatus.self, from: Data(json.utf8))
            }
        )

        let exp1 = expectation(description: "initial principal loaded")
        vm.refreshPermissions()
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { exp1.fulfill() }
        wait(for: [exp1], timeout: 2.0)

        XCTAssertEqual(vm.selectedPrincipalID, "hub:prod_1")
        XCTAssertEqual(vm.liveFilesGrant?.principal_id, "hub:prod_1")
        XCTAssertEqual(vm.liveFilesGrant?.caller_class, "remote_ai")
        XCTAssertEqual(vm.liveComputerGrant?.grant_id, "ncg_test1234")
        XCTAssertEqual(vm.liveComputerGrant?.principal_id, "hub:prod_1")
        XCTAssertEqual(vm.liveComputerGrant?.caller_class, "remote_ai")

        let exp2 = expectation(description: "switched to local_mcp")
        vm.selectPrincipal("local:local_mcp")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { exp2.fulfill() }
        wait(for: [exp2], timeout: 2.0)

        XCTAssertEqual(vm.selectedPrincipalID, "local:local_mcp")
        XCTAssertEqual(vm.selectedCallerClass, "local_mcp")
        XCTAssertEqual(vm.liveFilesGrant?.principal_id, "local:local_mcp")
        XCTAssertEqual(vm.liveFilesGrant?.caller_class, "local_mcp")
        XCTAssertEqual(vm.liveComputerGrant?.grant_id, "ncg_test1234")
        XCTAssertEqual(vm.liveComputerGrant?.principal_id, "local:local_mcp")
        XCTAssertEqual(vm.liveComputerGrant?.caller_class, "local_mcp")

        let recorded = queryBox.snapshot()
        XCTAssertTrue(recorded.contains(where: { $0.0 == "remote_ai" && $0.1 == "hub:prod_1" }))
        XCTAssertTrue(recorded.contains(where: { $0.0 == "local_mcp" && $0.1 == "local:local_mcp" }))
    }

    /// Reproducible, sanitized README screenshot renderer.
    /// No-op during normal `swift test`; runs only when `CODEBRIDGE_CAPTURE_DEMO_DIR` is set.
    @MainActor
    func testCaptureReadmeDemoScreenshotsIfRequested() throws {
        guard let outputDir = ProcessInfo.processInfo.environment["CODEBRIDGE_CAPTURE_DEMO_DIR"],
              !outputDir.isEmpty else {
            return
        }

        let fm = FileManager.default
        try fm.createDirectory(atPath: outputDir, withIntermediateDirectories: true)

        let previousLang = L10n.languageOverride
        L10n.languageOverride = "en"
        defer { L10n.languageOverride = previousLang }

        let app = NSApplication.shared
        _ = app.setActivationPolicy(.regular)
        app.appearance = NSAppearance(named: .darkAqua)
        if let iconPath = ProcessInfo.processInfo.environment["CODEBRIDGE_DEMO_ICON_PATH"],
           let iconImage = NSImage(contentsOfFile: iconPath) {
            app.applicationIconImage = iconImage
        }

        let suiteName = "com.codebridge.tests.demo.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)
        prefs.onboardingDismissed = true

        let calls: [RuntimeToolCallSummary] = [
            RuntimeToolCallSummary(
                id: 1284, call_id: "call_demo_1284", at: "2026-12-16T10:24:18Z",
                caller_class: "remote_ai", client_name: "openai-mcp 1.0.0",
                tool_name: "run_checks", target_summary: "3 checks: go test ./internal/api/..., go vet, lint",
                status: "ok", duration_ms: 428,
                args_preview: #"{"cwd":"/Users/alex/Projects/acme-api","commands":[{"name":"test"},{"name":"vet"},{"name":"lint"}]}"#,
                args_bytes: 280, result_bytes: 1840, est_args_tokens: 70, est_result_tokens: 460
            ),
            RuntimeToolCallSummary(
                id: 1283, call_id: "call_demo_1283", at: "2026-12-16T10:24:11Z",
                caller_class: "remote_ai", client_name: "openai-mcp 1.0.0",
                tool_name: "apply_edits", target_summary: "3 files: internal/api/ratelimit.go, internal/api/ratelimit_test.go, go.mod",
                status: "ok", duration_ms: 19,
                args_preview: #"{"cwd":"/Users/alex/Projects/acme-api","edits":[...]}"#,
                args_bytes: 3640, result_bytes: 620, est_args_tokens: 910, est_result_tokens: 155
            ),
            RuntimeToolCallSummary(
                id: 1282, call_id: "call_demo_1282", at: "2026-12-16T10:24:02Z",
                caller_class: "remote_ai", client_name: "openai-mcp 1.0.0",
                tool_name: "read_batch", target_summary: "4 files: internal/api/ratelimit.go, middleware.go, config.go, server_test.go",
                status: "ok", duration_ms: 11,
                args_preview: #"{"cwd":"/Users/alex/Projects/acme-api","items":[...]}"#,
                args_bytes: 420, result_bytes: 14200, est_args_tokens: 105, est_result_tokens: 3550
            ),
            RuntimeToolCallSummary(
                id: 1281, call_id: "call_demo_1281", at: "2026-12-16T10:23:54Z",
                caller_class: "remote_ai", client_name: "openai-mcp 1.0.0",
                tool_name: "quick_outline", target_summary: "3 files: internal/api/middleware.go, server.go, ratelimit.go",
                status: "ok", duration_ms: 8,
                args_preview: #"{"cwd":"/Users/alex/Projects/acme-api","paths":[...],"mode":"skeleton"}"#,
                args_bytes: 210, result_bytes: 3120, est_args_tokens: 52, est_result_tokens: 780
            ),
            RuntimeToolCallSummary(
                id: 1280, call_id: "call_demo_1280", at: "2026-12-16T10:23:47Z",
                caller_class: "remote_ai", client_name: "openai-mcp 1.0.0",
                tool_name: "batch_search", target_summary: "4 queries: RateLimiter, RetryAfter, git status, git diff --stat",
                status: "ok", duration_ms: 34,
                args_preview: #"{"cwd":"/Users/alex/Projects/acme-api","queries":[...]}"#,
                args_bytes: 310, result_bytes: 4860, est_args_tokens: 78, est_result_tokens: 1215
            ),
            RuntimeToolCallSummary(
                id: 1279, call_id: "call_demo_1279", at: "2026-12-16T10:23:39Z",
                caller_class: "remote_ai", client_name: "openai-mcp 1.0.0",
                tool_name: "message_post", target_summary: "#backend · Rate-limit middleware tests passed (3/3 checks green)",
                status: "ok", duration_ms: 4,
                args_preview: #"{"channel":"backend","text":"Rate-limit middleware tests passed"}"#,
                args_bytes: 180, result_bytes: 220, est_args_tokens: 45, est_result_tokens: 55
            ),
            RuntimeToolCallSummary(
                id: 1278, call_id: "call_demo_1278", at: "2026-12-16T10:12:44Z",
                caller_class: "local_mcp", client_name: "claude-desktop 1.2.0",
                tool_name: "run_checks", target_summary: "2 checks: pnpm typecheck, pnpm test:unit",
                status: "ok", duration_ms: 612,
                args_preview: #"{"cwd":"/Users/alex/Projects/web-dashboard","commands":[...]}"#,
                args_bytes: 240, result_bytes: 2150, est_args_tokens: 60, est_result_tokens: 538
            ),
            RuntimeToolCallSummary(
                id: 1277, call_id: "call_demo_1277", at: "2026-12-16T10:12:31Z",
                caller_class: "local_mcp", client_name: "claude-desktop 1.2.0",
                tool_name: "apply_edits", target_summary: "2 files: src/components/MetricsChart.tsx, src/hooks/useStream.ts",
                status: "ok", duration_ms: 14,
                args_preview: #"{"cwd":"/Users/alex/Projects/web-dashboard","edits":[...]}"#,
                args_bytes: 2820, result_bytes: 490, est_args_tokens: 705, est_result_tokens: 122
            ),
            RuntimeToolCallSummary(
                id: 1276, call_id: "call_demo_1276", at: "2026-12-16T10:12:20Z",
                caller_class: "local_mcp", client_name: "claude-desktop 1.2.0",
                tool_name: "read_batch", target_summary: "5 files: src/components/MetricsChart.tsx, useStream.ts, theme.ts, ...",
                status: "ok", duration_ms: 9,
                args_preview: #"{"cwd":"/Users/alex/Projects/web-dashboard","items":[...]}"#,
                args_bytes: 480, result_bytes: 16400, est_args_tokens: 120, est_result_tokens: 4100
            ),
            RuntimeToolCallSummary(
                id: 1275, call_id: "call_demo_1275", at: "2026-12-16T10:12:12Z",
                caller_class: "local_mcp", client_name: "claude-desktop 1.2.0",
                tool_name: "batch_search", target_summary: "3 queries: useStream, EventSource, ResizeObserver",
                status: "ok", duration_ms: 29,
                args_preview: #"{"cwd":"/Users/alex/Projects/web-dashboard","queries":[...]}"#,
                args_bytes: 260, result_bytes: 3420, est_args_tokens: 65, est_result_tokens: 855
            ),
        ]

        let seriesSpecs: [(String, Int, Int)] = [
            ("batch_search", 1420, 42), ("quick_outline", 890, 12), ("read_batch", 3920, 14),
            ("apply_edits", 1180, 22), ("run_checks", 640, 480), ("batch_search", 1740, 38),
            ("read_batch", 4680, 16), ("apply_edits", 1520, 25), ("run_checks", 710, 520),
            ("batch_search", 920, 31), ("read_batch", 3210, 11), ("quick_outline", 760, 9),
            ("read_batch", 5140, 18), ("apply_edits", 1310, 19), ("run_checks", 598, 612),
            ("batch_search", 1293, 34), ("quick_outline", 832, 8), ("read_batch", 3655, 11),
            ("apply_edits", 1065, 19), ("run_checks", 530, 428),
        ]
        let trendSeries: [RuntimeToolCallTrendPoint] = seriesSpecs.enumerated().map { idx, item in
            RuntimeToolCallTrendPoint(
                call_id: "call_trend_\(idx)",
                tool_name: item.0,
                at: String(format: "2026-12-16T10:%02d:10Z", 5 + idx),
                args_tokens: max(40, item.1 / 6),
                result_tokens: item.1 - max(40, item.1 / 6),
                total_tokens: item.1,
                duration_ms: item.2,
                status: "ok"
            )
        }

        let stats = RuntimeToolCallStats(
            total_count: 1284,
            ok_count: 1269,
            error_count: 12,
            approval_count: 0,
            denied_count: 3,
            avg_duration_ms: 142,
            distinct_tools: ["batch_search", "quick_outline", "read_batch", "apply_edits", "run_checks", "message_post"],
            total_args_bytes: 1_940_000,
            total_result_bytes: 7_700_000,
            total_args_tokens: 485_000,
            total_result_tokens: 1_925_000,
            total_tokens: 2_410_000,
            avg_tokens_per_call: 1877,
            peak_call_tokens: 18420,
            last_call_tokens: 530,
            truncated_result_count: 4,
            tool_breakdown: [],
            recent_series: trendSeries
        )

        let dotVM = DotMessagesViewModel(
            fetchMessages: { _, _, _, _, _ in DotMessagesResponse(messages: [], latest_seq: 0) },
            fetchSubscriptions: { _ in DotSubscriptionsResponse(subscriptions: []) },
            userDefaults: defaults
        )
        let runsPageJSON = Data(#"{"runtime_view_version":1,"server_time":"2026-12-16T10:25:00Z","runs":[],"has_more":false,"next_cursor":""}"#.utf8)
        let runsPage = try JSONDecoder().decode(RuntimeRunsPage.self, from: runsPageJSON)
        let recordsVM = RecordsViewModel(
            fetchToolCalls: { _, _ in
                RuntimeToolCallsPage(
                    server_time: "2026-12-16T10:25:00Z",
                    calls: calls,
                    stats: stats,
                    has_more: true,
                    next_cursor: 1274,
                    latest_id: 1284
                )
            },
            fetchRuns: { _, _ in runsPage },
            dotViewModel: dotVM
        )
        recordsVM.autoRefreshEnabled = false

        let filesJSON = Data("""
        {
          "principal_id": "remote_ai:chatgpt",
          "principal_label": "ChatGPT",
          "grants": [
            {
              "grant_id": "nfg_demo_9a1c3f4e2b8d",
              "caller_class": "remote_ai",
              "principal_id": "remote_ai:chatgpt",
              "principal_label": "ChatGPT",
              "roots": [
                "/Users/alex/Projects/acme-api",
                "/Users/alex/Projects/web-dashboard"
              ],
              "actions": ["edit", "list", "read", "write"],
              "broad": false,
              "created_at": "2026-12-15T09:00:00Z"
            }
          ]
        }
        """.utf8)
        let shellJSON = Data("""
        {
          "principal_id": "remote_ai:chatgpt",
          "principal_label": "ChatGPT",
          "scope": "macos_user_identity",
          "grants": [
            {
              "grant_id": "nsg_demo_4b9e1f2c8d3a",
              "caller_class": "remote_ai",
              "principal_id": "remote_ai:chatgpt",
              "principal_label": "ChatGPT",
              "scope": "macos_user_identity",
              "created_at": "2026-12-15T09:05:00Z"
            }
          ]
        }
        """.utf8)
        let computerJSON = Data(#"{"principal_id":"remote_ai:chatgpt","principal_label":"ChatGPT","generation":1,"grants":[]}"#.utf8)
        let projectsJSON = Data("""
        [
          {
            "project_id": "prj_demo_acme_api",
            "name": "acme-api",
            "status": "active",
            "roots": [{"path": "/Users/alex/Projects/acme-api", "writable": true, "available": true}],
            "updated_at": "2026-12-16T10:24:00Z"
          },
          {
            "project_id": "prj_demo_web_dash",
            "name": "web-dashboard",
            "status": "active",
            "roots": [{"path": "/Users/alex/Projects/web-dashboard", "writable": true, "available": true}],
            "updated_at": "2026-12-16T10:12:00Z"
          },
          {
            "project_id": "prj_demo_codebridge",
            "name": "codebridge",
            "status": "active",
            "roots": [{"path": "/Users/alex/Projects/codebridge", "writable": true, "available": true}],
            "updated_at": "2026-12-16T09:40:00Z"
          }
        ]
        """.utf8)
        let filesStatus = try JSONDecoder().decode(NativeFileTrustStatus.self, from: filesJSON)
        let shellStatus = try JSONDecoder().decode(NativeShellTrustStatus.self, from: shellJSON)
        let computerStatus = try JSONDecoder().decode(NativeComputerTrustStatus.self, from: computerJSON)
        let projects = try JSONDecoder().decode([ProjectRecord].self, from: projectsJSON)

        let tunnelStatus = TunnelStatusResult(
            configured: true,
            supervised: true,
            state: "running",
            pid: 24108,
            restarts: 0,
            tunnelID: "tunnel_demo_8f42c91a0b3e4d7c",
            apiKeyFile: "~/Library/Application Support/CodeBridge/private/tunnel-api-key",
            binary: "~/Library/Application Support/CodeBridge/vendor/tunnel-client/tunnel-client",
            source: "override"
        )

        let sharedAllRemoteID = DesktopWorkspaceViewModel.sharedAllRemotePrincipalID
        let vm = DesktopWorkspaceViewModel(
            recordsViewModel: recordsVM,
            preferences: prefs,
            loadOverview: {
                DaemonOverviewSnapshot(
                    connected: true,
                    storeWired: true,
                    schemaVersion: 14,
                    runsActive: 0,
                    sessionsOpen: 3,
                    approvalsPending: 0,
                    computerSessionsCount: 0,
                    browserSessionsCount: 0,
                    daemonTCCSafe: true,
                    hostReporting: true,
                    hostEnvironment: "available",
                    tunnelState: "running",
                    tunnelConfigured: true,
                    tunnelRestarts: 0,
                    launchAgentPID: 24102,
                    launchAgentState: "running",
                    daemonBinaryInstalled: true,
                    updatedAt: Date()
                )
            },
            loadPrincipalsAction: {
                [
                    PrincipalInfo(
                        callerClass: "remote_ai",
                        principalID: "remote_ai:chatgpt",
                        label: "ChatGPT",
                        kind: "tunnel",
                        active: true
                    ),
                    PrincipalInfo(
                        callerClass: "remote_ai",
                        principalID: sharedAllRemoteID,
                        label: "All Remote AI",
                        kind: "shared",
                        active: true
                    ),
                ]
            },
            loadFilesStatus: { filesStatus },
            loadShellStatus: { shellStatus },
            loadComputerStatus: { computerStatus },
            loadProjectsAction: { projects },
            loadProjectSessionsAction: { _ in [] },
            loadTunnelStatus: { DaemonClient.TunnelOutcome(status: tunnelStatus, error: nil) }
        )
        vm.appVersionOverride = "v0.2.0"
        vm.daemonBinaryPathOverride = "/Users/alex/Library/Application Support/CodeBridge/bin/codebridged"
        vm.mcpSocketPathOverride = "/Users/alex/Library/Application Support/CodeBridge/run/mcp.sock"
        vm.observePrivacyOverride = {
            MacOSPrivacyPosture(screenRecording: true, accessibility: true, inputMonitoring: true)
        }

        let controller = DesktopMainWindowController(viewModel: vm)
        guard let window = controller.window else {
            XCTFail("DesktopMainWindowController failed to create window")
            return
        }
        window.appearance = NSAppearance(named: .darkAqua)
        window.setContentSize(NSSize(width: 1140, height: 810))
        window.center()

        func spinRunLoop(seconds: TimeInterval) {
            let until = Date().addingTimeInterval(seconds)
            while Date() < until {
                RunLoop.main.run(mode: .default, before: Date().addingTimeInterval(0.03))
            }
        }

        controller.present(section: .overview)
        vm.refreshTunnel()
        NSApp.activate(ignoringOtherApps: true)
        window.makeKeyAndOrderFront(nil)
        spinRunLoop(seconds: 0.9)

        let captures: [(DesktopSection, String)] = [
            (.overview, "desktop-overview.png"),
            (.activity, "desktop-activity.png"),
            (.permissions, "desktop-permissions.png"),
            (.connections, "desktop-connections.png"),
        ]

        for (section, filename) in captures {
            vm.selectSection(section)
            if section == .permissions {
                vm.refreshPermissions()
            }
            NSApp.activate(ignoringOtherApps: true)
            window.makeKeyAndOrderFront(nil)
            spinRunLoop(seconds: 0.9)
            window.displayIfNeeded()
            let wid = window.windowNumber
            let dest = (outputDir as NSString).appendingPathComponent(filename)
            let proc = Process()
            proc.executableURL = URL(fileURLWithPath: "/usr/sbin/screencapture")
            proc.arguments = ["-x", "-l", "\(wid)", dest]
            try proc.run()
            proc.waitUntilExit()
            XCTAssertEqual(proc.terminationStatus, 0, "screencapture failed for \(filename)")
            XCTAssertTrue(fm.fileExists(atPath: dest), "Missing captured file \(dest)")
        }

        controller.close()
    }

    @MainActor
    func testSilentRefreshDiffGatesWithoutSpuriousRedrawsAndChannelTabNavigation() throws {
        let suiteName = "com.codebridge.tests.diffgate.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        let embedded = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            effectiveAddr: "127.0.0.1:8090",
            authMode: "bearer",
            acceptPeers: false,
            allowComputer: false,
            localHubID: "embedded-local",
            principalID: "hub:embedded-local",
            hostID: "mac-1",
            activeSessions: 1,
            connectedClients: [
                ConnectedMCPClient(
                    sessionID: "sess-1",
                    clientName: "Muse",
                    clientVersion: "1.2.0",
                    transport: "streamable_http",
                    scopeChannel: "local_mcp",
                    tokenLabel: "macOS Desktop",
                    connectedAt: "2026-12-17T06:00:00Z",
                    lastActiveAt: "2026-12-17T06:01:00Z",
                    requestCount: 3
                ),
            ],
            hasLocalToken: true,
            activeTokenCount: 1,
            source: "config"
        )
        let snapshot = DaemonOverviewSnapshot(
            connected: true,
            storeWired: true,
            schemaVersion: 14,
            daemonTCCSafe: true,
            hostReporting: true,
            tunnelState: "not_configured",
            launchAgentPID: 4242,
            launchAgentState: "running",
            daemonBinaryInstalled: true,
            updatedAt: Date()
        )

        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            loadOverview: {
                var copy = snapshot
                copy.updatedAt = Date()
                return copy
            },
            loadEmbeddedHubStatus: {
                DaemonClient.EmbeddedHubOutcome(status: embedded, error: nil)
            },
            loadCloudflareTunnelStatus: {
                DaemonClient.CloudflareTunnelOutcome(status: CloudflareTunnelStatusResult(), error: nil)
            }
        )

        // Verify channel jump helper sets both section and sub-tab.
        vm.openConnections(tab: .remoteHub)
        XCTAssertEqual(vm.selectedSection, DesktopSection.connections)
        XCTAssertEqual(vm.selectedConnectionsTab, ConnectionsChannelTab.remoteHub)

        // Prime initial non-silent loads.
        vm.refreshOverview(silent: false)
        vm.refreshEmbeddedHub(silent: false)
        vm.refreshCloudflareTunnel(silent: false)
        let primeExp = expectation(description: "prime")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { primeExp.fulfill() }
        wait(for: [primeExp], timeout: 2.0)

        XCTAssertEqual(vm.embeddedHubStatus, embedded)
        XCTAssertTrue(vm.overview.connected)
        XCTAssertFalse(vm.overviewLoading)
        XCTAssertFalse(vm.embeddedHubLoading)
        XCTAssertFalse(vm.cfTunnelLoading)

        // Now count objectWillChange emissions during unchanged silent refreshes.
        var changeCount = 0
        let cancellable = vm.objectWillChange.sink { _ in
            changeCount += 1
        }
        defer { cancellable.cancel() }

        vm.refreshOverview(silent: true)
        vm.refreshEmbeddedHub(silent: true)
        vm.refreshCloudflareTunnel(silent: true)
        XCTAssertFalse(vm.overviewLoading)
        XCTAssertFalse(vm.embeddedHubLoading)
        XCTAssertFalse(vm.cfTunnelLoading)

        let settleExp = expectation(description: "settle silent refresh")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { settleExp.fulfill() }
        wait(for: [settleExp], timeout: 2.0)

        XCTAssertEqual(changeCount, 0, "Unchanged silent refreshes must not trigger SwiftUI redraws")
    }

    @MainActor
    func testCloudflareTunnelURLPrecedenceConfigurationAndTokenFilePermissions() throws {
        let suiteName = "com.codebridge.tests.cf.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        let runningEmbedded = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            effectiveAddr: "127.0.0.1:8090",
            authMode: "bearer",
            localHubID: "embedded-cf",
            principalID: "hub:embedded-cf",
            hostID: "mac-cf",
            source: "override"
        )
        let quickLive = CloudflareTunnelStatusResult(
            enabled: true,
            mode: "quick",
            state: "running",
            pid: 55123,
            restarts: 0,
            binary: "/opt/homebrew/bin/cloudflared",
            binary_found: true,
            target_url: "http://127.0.0.1:8090",
            detected_url: "https://cool-bridge-42.trycloudflare.com",
            effective_url: "https://cool-bridge-42.trycloudflare.com",
            source: "override"
        )
        let stoppedCF = CloudflareTunnelStatusResult(
            enabled: false,
            mode: "quick",
            state: "stopped",
            binary: "/opt/homebrew/bin/cloudflared",
            binary_found: true,
            source: "override"
        )

        final class CapturedParams: @unchecked Sendable {
            var last: CloudflareTunnelConfigureParams?
        }
        let captured = CapturedParams()

        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            loadOverview: { DaemonOverviewSnapshot(connected: true, daemonBinaryInstalled: true) },
            loadEmbeddedHubStatus: { DaemonClient.EmbeddedHubOutcome(status: runningEmbedded, error: nil) },
            loadCloudflareTunnelStatus: { DaemonClient.CloudflareTunnelOutcome(status: quickLive, error: nil) },
            configureCloudflareTunnelAction: { params in
                captured.last = params
                return DaemonClient.CloudflareTunnelOutcome(
                    status: params.enabled ? quickLive : stoppedCF,
                    error: nil
                )
            }
        )

        // Refresh Embedded Hub + Cloudflare Tunnel.
        vm.refreshEmbeddedHub(silent: false)
        vm.refreshCloudflareTunnel(silent: false)
        let loadExp = expectation(description: "cf loaded")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { loadExp.fulfill() }
        wait(for: [loadExp], timeout: 2.0)

        // Live Cloudflare URL must take precedence over local loopback address in MCP, SSE & JSON config.
        XCTAssertEqual(vm.activeCloudflarePublicURL, "https://cool-bridge-42.trycloudflare.com")
        XCTAssertEqual(vm.activeCloudflareMCPURL, "https://cool-bridge-42.trycloudflare.com/mcp")
        XCTAssertEqual(vm.embeddedMCPURL, "https://cool-bridge-42.trycloudflare.com/mcp")
        XCTAssertEqual(vm.embeddedSSEURL, "https://cool-bridge-42.trycloudflare.com/sse")
        XCTAssertEqual(vm.embeddedHealthzURL?.absoluteString, "https://cool-bridge-42.trycloudflare.com/healthz")
        XCTAssertEqual(
            DesktopWorkspaceViewModel.healthzURL(fromBase: "https://mcp.example.com/")?.absoluteString,
            "https://mcp.example.com/healthz"
        )
        XCTAssertNil(DesktopWorkspaceViewModel.healthzURL(fromBase: "javascript:alert(1)"))
        XCTAssertEqual(
            DesktopWorkspaceViewModel.cloudflareTunnelsDashboardURL.absoluteString,
            "https://one.dash.cloudflare.com/?to=/:account/networks/tunnels"
        )
        XCTAssertTrue(vm.embeddedHTTPConfigJSON.contains("https://cool-bridge-42.trycloudflare.com/mcp"))

        // When Cloudflare Tunnel is enabled and no explicit token scope preference is saved,
        // embeddedTokenScopeInput auto-defaults to remote_ai so the warning banner does not nag.
        XCTAssertEqual(vm.embeddedTokenScopeInput, "remote_ai")
        XCTAssertFalse(vm.shouldShowCloudflareRemoteScopeWarning)
        vm.setEmbeddedTokenScope("local_mcp")
        XCTAssertEqual(vm.embeddedTokenScopeInput, "local_mcp")
        XCTAssertTrue(vm.shouldShowCloudflareRemoteScopeWarning)
        vm.switchEmbeddedTokenScopeToRemote()
        XCTAssertEqual(vm.embeddedTokenScopeInput, "remote_ai")
        XCTAssertFalse(vm.shouldShowCloudflareRemoteScopeWarning)
        XCTAssertEqual(prefs.embeddedTokenScope, "remote_ai")

        // Stopping CF tunnel falls back to local HTTP URL immediately.
        let stopExp = expectation(description: "cf stopped")
        vm.stopCloudflareTunnel()
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { stopExp.fulfill() }
        wait(for: [stopExp], timeout: 2.0)

        XCTAssertEqual(captured.last?.enabled, false)
        XCTAssertNil(vm.activeCloudflarePublicURL)
        XCTAssertEqual(vm.embeddedMCPURL, "http://127.0.0.1:8090/mcp")

        // Hermetic verification that writeCloudflareTokenFile writes strict 0600 file inside 0700 directory.
        let tmpDir = FileManager.default.temporaryDirectory
            .appendingPathComponent("codebridge-cf-test-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: tmpDir) }
        let tokenPath = tmpDir.appendingPathComponent("private/cf-tunnel-token").path
        let written = try DesktopWorkspaceViewModel.writeCloudflareTokenFile("eyJ_test_secret_token", targetPath: tokenPath)
        XCTAssertEqual(written, tokenPath)
        let attrs = try FileManager.default.attributesOfItem(atPath: tokenPath)
        let mode = (attrs[.posixPermissions] as? NSNumber)?.intValue
        XCTAssertEqual(mode, 0o600)
        let dirAttrs = try FileManager.default.attributesOfItem(atPath: tmpDir.appendingPathComponent("private").path)
        let dirMode = (dirAttrs[.posixPermissions] as? NSNumber)?.intValue
        XCTAssertEqual(dirMode, 0o700)
        let contents = try String(contentsOfFile: tokenPath, encoding: .utf8)
        XCTAssertEqual(contents, "eyJ_test_secret_token\n")

        // Verify full Cloudflare install/run commands auto-extract the clean token.
        let fakeToken = "eyJhIjoiMTIzNDU2Nzg5MDEyMzQ1Njc4OTAiLCJ0IjoiYWJjZGVmIn0="
        XCTAssertEqual(
            DesktopWorkspaceViewModel.extractCloudflareTunnelToken(
                "brew install cloudflared &&\n\nsudo cloudflared service install \(fakeToken)"
            ),
            fakeToken
        )
        XCTAssertEqual(
            DesktopWorkspaceViewModel.extractCloudflareTunnelToken(
                "docker run cloudflare/cloudflared:latest tunnel --no-autoupdate run --token \(fakeToken)"
            ),
            fakeToken
        )
        XCTAssertEqual(
            DesktopWorkspaceViewModel.extractCloudflareTunnelToken(
                "cloudflared tunnel run --token=\"\(fakeToken)\""
            ),
            fakeToken
        )
        XCTAssertEqual(
            DesktopWorkspaceViewModel.extractCloudflareTunnelToken("  \(fakeToken)\n"),
            fakeToken
        )
    }

    @MainActor
    func testOAuthSettingsValidationStaticClientLifecycleAndDiscoveryURL() throws {
        let suiteName = "com.codebridge.tests.oauth.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        let issuerURL = "https://oauth-live.trycloudflare.com"
        let baseEmbedded = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            effectiveAddr: "127.0.0.1:8090",
            authMode: "bearer",
            localHubID: "emb-oauth",
            principalID: "hub:emb-oauth",
            hostID: "mac-oauth",
            oauthEnabled: false,
            oauthIssuer: nil,
            oauthUsername: "admin",
            oauthHasPassword: false,
            oauthClients: [],
            source: "override"
        )
        let quickLive = CloudflareTunnelStatusResult(
            enabled: true,
            mode: "quick",
            state: "running",
            pid: 55124,
            binary: "/opt/homebrew/bin/cloudflared",
            binary_found: true,
            target_url: "http://127.0.0.1:8090",
            detected_url: issuerURL,
            effective_url: issuerURL,
            source: "override"
        )
        let createdClient = OAuthPublicClient(
            clientID: "cb-client-gemini-test",
            name: "Gemini Web",
            kind: "static",
            redirectURIs: ["https://gemini.google.com/oauth/callback"],
            hasSecret: true
        )

        final class CapturedOAuth: @unchecked Sendable {
            var lastConfigure: EmbeddedHubConfigureParams?
            var lastCreate: HubOAuthClientCreateParams?
            var lastDeleteID: String?
        }
        let captured = CapturedOAuth()

        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            loadOverview: { DaemonOverviewSnapshot(connected: true, daemonBinaryInstalled: true) },
            loadEmbeddedHubStatus: { DaemonClient.EmbeddedHubOutcome(status: baseEmbedded, error: nil) },
            configureEmbeddedHubAction: { params in
                captured.lastConfigure = params
                let updated = EmbeddedHubStatusResult(
                    enabled: params.enabled,
                    running: params.enabled,
                    listenAddr: params.listen_addr,
                    effectiveAddr: params.listen_addr,
                    authMode: params.auth_mode,
                    localHubID: "emb-oauth",
                    principalID: "hub:emb-oauth",
                    hostID: "mac-oauth",
                    oauthEnabled: params.auth_mode == "both" || params.auth_mode == "oauth",
                    oauthIssuer: issuerURL,
                    oauthUsername: params.oauth_username ?? "admin",
                    oauthHasPassword: true,
                    oauthClients: [],
                    source: "override"
                )
                return DaemonClient.EmbeddedHubOutcome(status: updated, error: nil)
            },
            loadCloudflareTunnelStatus: { DaemonClient.CloudflareTunnelOutcome(status: quickLive, error: nil) },
            createOAuthClientAction: { params in
                captured.lastCreate = params
                let withClient = EmbeddedHubStatusResult(
                    enabled: true,
                    running: true,
                    listenAddr: "127.0.0.1:8090",
                    effectiveAddr: "127.0.0.1:8090",
                    authMode: "both",
                    localHubID: "emb-oauth",
                    principalID: "hub:emb-oauth",
                    hostID: "mac-oauth",
                    oauthEnabled: true,
                    oauthIssuer: issuerURL,
                    oauthUsername: "admin",
                    oauthHasPassword: true,
                    oauthClients: [createdClient],
                    source: "override"
                )
                return DaemonClient.HubOAuthClientCreateOutcome(
                    result: HubOAuthClientCreateResult(
                        client: createdClient,
                        clientSecret: "cbs_secret_once_123",
                        embeddedStatus: withClient
                    ),
                    error: nil
                )
            },
            deleteOAuthClientAction: { clientID in
                captured.lastDeleteID = clientID
                let emptyClients = EmbeddedHubStatusResult(
                    enabled: true,
                    running: true,
                    listenAddr: "127.0.0.1:8090",
                    effectiveAddr: "127.0.0.1:8090",
                    authMode: "both",
                    localHubID: "emb-oauth",
                    principalID: "hub:emb-oauth",
                    hostID: "mac-oauth",
                    oauthEnabled: true,
                    oauthIssuer: issuerURL,
                    oauthUsername: "admin",
                    oauthHasPassword: true,
                    oauthClients: [],
                    source: "override"
                )
                return DaemonClient.HubOAuthClientDeleteOutcome(
                    result: HubOAuthClientDeleteResult(deleted: true, embeddedStatus: emptyClients),
                    error: nil
                )
            }
        )

        vm.refreshEmbeddedHub(silent: false)
        vm.refreshCloudflareTunnel(silent: false)
        let loadExp = expectation(description: "initial oauth state loaded")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { loadExp.fulfill() }
        wait(for: [loadExp], timeout: 2.0)

        // Enabling OAuth without setting a password first must fail validation synchronously.
        vm.embeddedOAuthEnabledInput = true
        vm.embeddedOAuthPasswordInput = ""
        vm.applyEmbeddedHubConfiguration(fromOAuthCard: true)
        XCTAssertTrue(vm.oauthFeedbackIsError)
        XCTAssertNil(captured.lastConfigure)

        // Supplying a password applies auth_mode="both" and clears plaintext password field afterwards.
        vm.embeddedOAuthUsernameInput = "owner"
        vm.embeddedOAuthPasswordInput = "topsecret99"
        vm.applyEmbeddedHubConfiguration(fromOAuthCard: true)
        let saveExp = expectation(description: "oauth enabled")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { saveExp.fulfill() }
        wait(for: [saveExp], timeout: 2.0)

        XCTAssertEqual(captured.lastConfigure?.auth_mode, "both")
        XCTAssertEqual(captured.lastConfigure?.oauth_username, "owner")
        XCTAssertEqual(captured.lastConfigure?.oauth_password, "topsecret99")
        XCTAssertEqual(vm.embeddedOAuthPasswordInput, "")
        XCTAssertFalse(vm.oauthFeedbackIsError)
        XCTAssertEqual(vm.effectiveOAuthIssuerURL, issuerURL)
        XCTAssertEqual(
            vm.oauthDiscoveryURL?.absoluteString,
            "\(issuerURL)/.well-known/oauth-protected-resource/mcp"
        )

        // Empty redirect URI must fail validation before calling IPC.
        vm.oauthRedirectURIInput = "   "
        vm.createOAuthStaticClient()
        XCTAssertTrue(vm.oauthFeedbackIsError)
        XCTAssertNil(captured.lastCreate)

        // Valid redirect URI generates client ID + one-time secret and updates list.
        vm.oauthClientNameInput = "Gemini Web"
        vm.oauthRedirectURIInput = "https://gemini.google.com/oauth/callback"
        vm.createOAuthStaticClient()
        let createExp = expectation(description: "static client created")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { createExp.fulfill() }
        wait(for: [createExp], timeout: 2.0)

        XCTAssertEqual(captured.lastCreate?.name, "Gemini Web")
        XCTAssertEqual(captured.lastCreate?.redirect_uris, ["https://gemini.google.com/oauth/callback"])
        XCTAssertEqual(vm.latestOAuthClientID, "cb-client-gemini-test")
        XCTAssertEqual(vm.latestOAuthClientSecret, "cbs_secret_once_123")
        XCTAssertEqual(vm.oauthRedirectURIInput, "")
        XCTAssertEqual(vm.embeddedHubStatus?.oauth_clients.count, 1)

        // Deleting the client revokes it and clears matching one-time credentials callout.
        vm.deleteOAuthClient("cb-client-gemini-test")
        let deleteExp = expectation(description: "static client deleted")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { deleteExp.fulfill() }
        wait(for: [deleteExp], timeout: 2.0)

        XCTAssertEqual(captured.lastDeleteID, "cb-client-gemini-test")
        XCTAssertNil(vm.latestOAuthClientID)
        XCTAssertNil(vm.latestOAuthClientSecret)
        XCTAssertEqual(vm.embeddedHubStatus?.oauth_clients.count, 0)
    }

    @MainActor
    func testSharedRemoteAllPrincipalCoversRemoteEndpointsAndOneClickGrantsMissingCapabilities() throws {
        final class GrantRecorder: @unchecked Sendable {
            private let lock = NSLock()
            var filesGranted = false
            var shellGranted = false
            var computerGranted = false
            func markFiles() { lock.lock(); filesGranted = true; lock.unlock() }
            func markShell() { lock.lock(); shellGranted = true; lock.unlock() }
            func markComputer() { lock.lock(); computerGranted = true; lock.unlock() }
            func snapshot() -> (Bool, Bool, Bool) {
                lock.lock(); defer { lock.unlock() }
                return (filesGranted, shellGranted, computerGranted)
            }
        }
        let rec = GrantRecorder()
        let principals = [
            PrincipalInfo(callerClass: "remote_ai", principalID: "hub:embedded:local1", label: "Embedded HTTP MCP", kind: "hub_embedded", active: true),
            PrincipalInfo(callerClass: "remote_ai", principalID: "remote:all", label: "All Remote AI Endpoints", kind: "remote_all", active: true),
        ]

        let vm = DesktopWorkspaceViewModel(
            loadOverview: { DaemonOverviewSnapshot(connected: true) },
            loadPrincipalsAction: { principals },
            loadFilesStatusForPrincipal: { _, pid in
                let (hasF, _, _) = rec.snapshot()
                let grants = hasF
                    ? """
                      [{"grant_id":"nfg_all","caller_class":"remote_ai","principal_id":"remote:all","principal_label":"All Remote","roots":["/"],"actions":["read","list","write","edit"],"broad":true,"created_at":"2026-12-17T00:00:00Z","revoked_at":"0001-01-01T00:00:00Z"}]
                      """
                    : "[]"
                let json = #"{"principal_id":"\#(pid ?? "hub:embedded:local1")","principal_label":"Endpoint","grants":\#(grants)}"#
                return try JSONDecoder().decode(NativeFileTrustStatus.self, from: Data(json.utf8))
            },
            grantFilesForPrincipalAction: { callerClass, pid, roots, actions, broad in
                XCTAssertEqual(callerClass, "remote_ai")
                XCTAssertEqual(pid, "remote:all")
                XCTAssertEqual(roots, ["/"])
                XCTAssertTrue(broad)
                rec.markFiles()
                let json = #"{"grant_id":"nfg_all","caller_class":"remote_ai","principal_id":"remote:all","principal_label":"All Remote","roots":["/"],"actions":["read","list","write","edit"],"broad":true,"created_at":"2026-12-17T00:00:00Z","revoked_at":"0001-01-01T00:00:00Z"}"#
                return try JSONDecoder().decode(NativeFileTrustGrant.self, from: Data(json.utf8))
            },
            loadShellStatusForPrincipal: { _, pid in
                let (_, hasS, _) = rec.snapshot()
                let grants = hasS
                    ? #"[{"grant_id":"nsg_all","caller_class":"remote_ai","principal_id":"remote:all","principal_label":"All Remote","scope":"macos_user_identity","allow_network":true,"created_at":"2026-12-17T00:00:00Z","revoked_at":"0001-01-01T00:00:00Z"}]"#
                    : "[]"
                let json = #"{"principal_id":"\#(pid ?? "hub:embedded:local1")","scope":"macos_user_identity","grants":\#(grants)}"#
                return try JSONDecoder().decode(NativeShellTrustStatus.self, from: Data(json.utf8))
            },
            grantShellForPrincipalAction: { callerClass, pid in
                XCTAssertEqual(callerClass, "remote_ai")
                XCTAssertEqual(pid, "remote:all")
                rec.markShell()
                let json = #"{"grant_id":"nsg_all","caller_class":"remote_ai","principal_id":"remote:all","principal_label":"All Remote","scope":"macos_user_identity","allow_network":true,"created_at":"2026-12-17T00:00:00Z","revoked_at":"0001-01-01T00:00:00Z"}"#
                return try JSONDecoder().decode(NativeShellTrustGrant.self, from: Data(json.utf8))
            },
            loadComputerStatusForPrincipal: { _, pid in
                let (_, _, hasC) = rec.snapshot()
                let grants = hasC
                    ? #"[{"grant_id":"ncg_all","caller_class":"remote_ai","principal_id":"remote:all","principal_label":"All Remote","can_observe":true,"can_input":true,"displays":["*"],"app_selectors":["*"],"created_at":"2026-12-17T00:00:00Z","revoked_at":"0001-01-01T00:00:00Z"}]"#
                    : "[]"
                let json = #"{"principal_id":"\#(pid ?? "hub:embedded:local1")","principal_label":"Endpoint","generation":1,"grants":\#(grants)}"#
                return try JSONDecoder().decode(NativeComputerTrustStatus.self, from: Data(json.utf8))
            },
            grantComputerForPrincipalAction: { callerClass, pid, input in
                XCTAssertEqual(callerClass, "remote_ai")
                XCTAssertEqual(pid, "remote:all")
                XCTAssertTrue(input)
                rec.markComputer()
                let json = #"{"grant_id":"ncg_all","caller_class":"remote_ai","principal_id":"remote:all","principal_label":"All Remote","can_observe":true,"can_input":true,"displays":["*"],"app_selectors":["*"],"created_at":"2026-12-17T00:00:00Z","revoked_at":"0001-01-01T00:00:00Z"}"#
                return try JSONDecoder().decode(NativeComputerGrantRecord.self, from: Data(json.utf8))
            }
        )

        let initExp = expectation(description: "initial permissions loaded")
        vm.refreshPermissions()
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { initExp.fulfill() }
        wait(for: [initExp], timeout: 2.0)

        XCTAssertEqual(vm.selectedPrincipalID, "hub:embedded:local1")
        XCTAssertNil(vm.effectiveFilesGrant)
        XCTAssertFalse(vm.isEmbeddedHubFilesAuthorized)

        let grantExp = expectation(description: "remote:all granted")
        vm.grantAllRemoteFullAccessConfirmed()
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.25) { grantExp.fulfill() }
        wait(for: [grantExp], timeout: 2.0)

        XCTAssertEqual(vm.selectedPrincipalID, "remote:all")
        XCTAssertTrue(vm.sharedRemoteFullAccessReady)
        XCTAssertTrue(vm.isEmbeddedHubFilesAuthorized)

        // Switching back to specific embedded hub principal shows inherited shared coverage.
        let switchExp = expectation(description: "switched back to embedded hub")
        vm.selectPrincipal("hub:embedded:local1")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { switchExp.fulfill() }
        wait(for: [switchExp], timeout: 2.0)

        XCTAssertNil(vm.liveFilesGrant)
        XCTAssertEqual(vm.effectiveFilesGrant?.principal_id, "remote:all")
        XCTAssertTrue(vm.isFilesCoveredBySharedRemote)
        XCTAssertTrue(vm.isShellCoveredBySharedRemote)
        XCTAssertTrue(vm.isComputerCoveredBySharedRemote)
    }

    @MainActor
    func testEmbeddedTokenScopePersistenceAutoDefaultAndCloudflareWarning() throws {
        let suiteName = "com.codebridge.tests.tokenscope.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }

        let cfEnabledStatus = CloudflareTunnelStatusResult(
            enabled: true,
            mode: "named",
            state: "running",
            pid: 1234,
            binary_found: true,
            public_url: "https://cb.example.com",
            effective_url: "https://cb.example.com",
            has_token: true,
            source: "override"
        )
        let cfDisabledStatus = CloudflareTunnelStatusResult(
            enabled: false,
            mode: "quick",
            state: "stopped",
            binary_found: true,
            source: "override"
        )
        let embeddedNoRemote = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            hasLocalToken: true,
            hasRemoteToken: false,
            remoteTokenCount: 0,
            activeTokenCount: 1,
            oauthEnabled: false,
            source: "override"
        )
        let embeddedWithRemote = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            hasLocalToken: true,
            hasRemoteToken: true,
            remoteTokenCount: 1,
            activeTokenCount: 2,
            oauthEnabled: false,
            source: "override"
        )
        let embeddedWithOAuth = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            hasLocalToken: true,
            hasRemoteToken: false,
            remoteTokenCount: 0,
            activeTokenCount: 1,
            oauthEnabled: true,
            source: "override"
        )

        // 1. First launch with Cloudflare enabled & no saved preference -> auto-defaults to remote_ai.
        let prefs1 = DesktopPreferences(defaults: defaults)
        XCTAssertNil(prefs1.embeddedTokenScope)
        let vm1 = DesktopWorkspaceViewModel(
            preferences: prefs1,
            loadOverview: { DaemonOverviewSnapshot(connected: true, daemonBinaryInstalled: true) },
            loadEmbeddedHubStatus: { DaemonClient.EmbeddedHubOutcome(status: embeddedNoRemote, error: nil) },
            loadCloudflareTunnelStatus: { DaemonClient.CloudflareTunnelOutcome(status: cfEnabledStatus, error: nil) }
        )
        XCTAssertEqual(vm1.embeddedTokenScopeInput, "local_mcp")
        vm1.refreshEmbeddedHub(silent: false)
        vm1.refreshCloudflareTunnel(silent: false)
        let exp1 = expectation(description: "cf enabled auto-defaults scope")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { exp1.fulfill() }
        wait(for: [exp1], timeout: 2.0)

        XCTAssertEqual(vm1.embeddedTokenScopeInput, "remote_ai")
        XCTAssertFalse(vm1.shouldShowCloudflareRemoteScopeWarning)

        // 2. Explicit local_mcp choice persists across refreshes; warning hides when remote token or OAuth exists.
        vm1.setEmbeddedTokenScope("local_mcp")
        XCTAssertEqual(prefs1.embeddedTokenScope, "local_mcp")
        XCTAssertTrue(vm1.shouldShowCloudflareRemoteScopeWarning)

        vm1.refreshCloudflareTunnel(silent: true)
        let exp2 = expectation(description: "silent refresh keeps explicit local_mcp")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { exp2.fulfill() }
        wait(for: [exp2], timeout: 2.0)
        XCTAssertEqual(vm1.embeddedTokenScopeInput, "local_mcp")

        vm1.embeddedHubStatus = embeddedWithRemote
        XCTAssertFalse(vm1.shouldShowCloudflareRemoteScopeWarning)
        vm1.embeddedHubStatus = embeddedWithOAuth
        XCTAssertFalse(vm1.shouldShowCloudflareRemoteScopeWarning)
        vm1.embeddedHubStatus = embeddedNoRemote
        XCTAssertTrue(vm1.shouldShowCloudflareRemoteScopeWarning)

        // 3. Clicking switchEmbeddedTokenScopeToRemote persists across app relaunches.
        vm1.switchEmbeddedTokenScopeToRemote()
        XCTAssertEqual(vm1.embeddedTokenScopeInput, "remote_ai")
        XCTAssertEqual(prefs1.embeddedTokenScope, "remote_ai")

        let prefs2 = DesktopPreferences(defaults: defaults)
        XCTAssertEqual(prefs2.embeddedTokenScope, "remote_ai")
        let vm2 = DesktopWorkspaceViewModel(
            preferences: prefs2,
            loadOverview: { DaemonOverviewSnapshot(connected: true, daemonBinaryInstalled: true) },
            loadEmbeddedHubStatus: { DaemonClient.EmbeddedHubOutcome(status: embeddedNoRemote, error: nil) },
            loadCloudflareTunnelStatus: { DaemonClient.CloudflareTunnelOutcome(status: cfDisabledStatus, error: nil) }
        )
        XCTAssertEqual(vm2.embeddedTokenScopeInput, "remote_ai")

        // 4. Enabling Cloudflare Tunnel from disabled -> enabled automatically switches and persists remote_ai.
        vm2.setEmbeddedTokenScope("local_mcp")
        let vm3 = DesktopWorkspaceViewModel(
            preferences: prefs2,
            loadOverview: { DaemonOverviewSnapshot(connected: true, daemonBinaryInstalled: true) },
            loadEmbeddedHubStatus: { DaemonClient.EmbeddedHubOutcome(status: embeddedNoRemote, error: nil) },
            loadCloudflareTunnelStatus: { DaemonClient.CloudflareTunnelOutcome(status: cfDisabledStatus, error: nil) },
            configureCloudflareTunnelAction: { params in
                DaemonClient.CloudflareTunnelOutcome(status: params.enabled ? cfEnabledStatus : cfDisabledStatus, error: nil)
            }
        )
        XCTAssertEqual(vm3.embeddedTokenScopeInput, "local_mcp")
        vm3.cfEnabledInput = true
        vm3.cfModeInput = "quick"
        vm3.applyCloudflareTunnelConfiguration(overrideEnabled: true)
        let exp3 = expectation(description: "enabling cf switches scope to remote_ai")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { exp3.fulfill() }
        wait(for: [exp3], timeout: 2.0)

        XCTAssertEqual(vm3.embeddedTokenScopeInput, "remote_ai")
        XCTAssertEqual(prefs2.embeddedTokenScope, "remote_ai")
        XCTAssertFalse(vm3.shouldShowCloudflareRemoteScopeWarning)
    }

    @MainActor
    func testConnectedAppsTabDeduplicationAndCredentialDismissal() throws {
        let suiteName = "com.codebridge.tests.connectedapps.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            loadOverview: { DaemonOverviewSnapshot(connected: true, daemonBinaryInstalled: true) }
        )

        // Connected Apps is a first-class Connections sub-tab.
        vm.openConnections(tab: .connectedApps)
        XCTAssertEqual(vm.selectedSection, .connections)
        XCTAssertEqual(vm.selectedConnectionsTab, .connectedApps)

        // Duplicate sessions from the same app merge into a single row with summed counts.
        let muse1 = ConnectedMCPClient(
            sessionID: "sess_1",
            sessionCount: 1,
            clientName: "Muse",
            transport: "streamable_http",
            scopeChannel: "remote_ai",
            authKind: "oauth",
            oauthClientID: "cb-muse",
            subject: "owner",
            connectedAt: "2026-12-18T09:00:00Z",
            lastActiveAt: "2026-12-18T09:05:00Z",
            requestCount: 3
        )
        let muse2 = ConnectedMCPClient(
            sessionID: "sess_2",
            sessionCount: 1,
            clientName: "Muse",
            clientVersion: "1.2.0",
            transport: "streamable_http",
            scopeChannel: "remote_ai",
            authKind: "oauth",
            oauthClientID: "cb-muse",
            subject: "owner",
            connectedAt: "2026-12-18T09:10:00Z",
            lastActiveAt: "2026-12-18T09:15:00Z",
            requestCount: 7
        )
        let gemini = ConnectedMCPClient(
            sessionID: "sess_3",
            sessionCount: 1,
            clientName: "Gemini Web",
            transport: "streamable_http",
            scopeChannel: "remote_ai",
            authKind: "oauth",
            oauthClientID: "cb-gemini",
            subject: "owner",
            connectedAt: "2026-12-18T09:12:00Z",
            lastActiveAt: "2026-12-18T09:12:30Z",
            requestCount: 2
        )
        vm.embeddedHubStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            connectedClients: [muse1, muse2, gemini],
            source: "override"
        )

        let deduped = vm.deduplicatedConnectedClients
        XCTAssertEqual(deduped.count, 2)
        XCTAssertEqual(deduped[0].client_name, "Muse")
        XCTAssertEqual(deduped[0].session_count, 2)
        XCTAssertEqual(deduped[0].request_count, 10)
        XCTAssertEqual(deduped[0].session_id, "sess_2")
        XCTAssertEqual(deduped[0].client_version, "1.2.0")
        XCTAssertEqual(deduped[1].client_name, "Gemini Web")

        // One-time credentials confirm/hide actions clear sensitive ephemeral state cleanly.
        vm.latestOAuthClientID = "cb-client-123"
        vm.latestOAuthClientSecret = "cbs_secret_xyz"
        vm.dismissLatestOAuthClientCredentials()
        XCTAssertNil(vm.latestOAuthClientID)
        XCTAssertNil(vm.latestOAuthClientSecret)

        vm.latestEmbeddedToken = "cb_tok_secret"
        vm.dismissLatestEmbeddedToken()
        XCTAssertNil(vm.latestEmbeddedToken)
    }

    @MainActor
    func testUnifiedConnectedAppsMergesLiveOAuthAndShowsIdlePairedApps() throws {
        let suiteName = "com.codebridge.tests.unifiedapps.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            loadOverview: { DaemonOverviewSnapshot(connected: true, tunnelState: "running", daemonBinaryInstalled: true) }
        )
        vm.overview = DaemonOverviewSnapshot(connected: true, tunnelState: "running", daemonBinaryInstalled: true)

        let museOAuth = OAuthPublicClient(
            clientID: "cb-muse-oauth",
            name: "Muse",
            kind: "dcr",
            redirectURIs: ["https://agent.meta.ai/api/hatch/oauth/callback"],
            hasSecret: false,
            authorized: true,
            createdAt: "2026-12-18T08:00:00Z"
        )
        let geminiOAuth = OAuthPublicClient(
            clientID: "cb-gemini-oauth",
            name: "Gemini Web",
            kind: "static",
            redirectURIs: ["https://oauth-redirect.googleusercontent.com/r/test"],
            hasSecret: true,
            authorized: false,
            createdAt: "2026-12-18T09:00:00Z"
        )
        let museLive = ConnectedMCPClient(
            sessionID: "sess_live_muse",
            sessionCount: 2,
            clientName: "Muse",
            transport: "streamable_http",
            scopeChannel: "remote_ai",
            authKind: "oauth",
            oauthClientID: "cb-muse-oauth",
            lastActiveAt: "2026-12-18T12:00:00Z",
            requestCount: 11
        )

        // Live Muse session MUST merge with its OAuth client (never duplicated),
        // idle Gemini Web MUST remain visible as registered, and active OpenAI Tunnel shows ChatGPT.
        vm.embeddedHubStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            connectedClients: [museLive],
            oauthEnabled: true,
            oauthClients: [museOAuth, geminiOAuth],
            source: "override"
        )

        let unified = vm.unifiedConnectedApps
        XCTAssertEqual(unified.count, 3)
        let museRow = try XCTUnwrap(unified.first(where: { $0.oauthClient?.client_id == "cb-muse-oauth" }))
        XCTAssertEqual(museRow.state, .live)
        XCTAssertEqual(museRow.liveClient?.request_count, 11)
        XCTAssertEqual(museRow.oauthClient?.kind, "dcr")

        let geminiRow = try XCTUnwrap(unified.first(where: { $0.oauthClient?.client_id == "cb-gemini-oauth" }))
        XCTAssertEqual(geminiRow.state, .registered)
        XCTAssertNil(geminiRow.liveClient)

        let chatgptRow = try XCTUnwrap(unified.first(where: { $0.isOpenAITunnel }))
        XCTAssertEqual(chatgptRow.displayName, "ChatGPT")
        XCTAssertEqual(chatgptRow.state, .live)

        // Even after daemon restart (0 live HTTP sessions), authorized Muse stays visible as standby (.authorized).
        vm.embeddedHubStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            connectedClients: [],
            oauthEnabled: true,
            oauthClients: [museOAuth, geminiOAuth],
            source: "override"
        )
        let afterRestart = vm.unifiedConnectedApps
        XCTAssertEqual(afterRestart.count, 3)
        let museStandby = try XCTUnwrap(afterRestart.first(where: { $0.oauthClient?.client_id == "cb-muse-oauth" }))
        XCTAssertEqual(museStandby.state, .authorized)

        // Connected apps mirror automatically into Session Logs filter seeds, and one-click Logs jump filters Activity.
        let seedKeys = Set(vm.recordsViewModel.connectedAppSeeds.map(\.appearance.key))
        XCTAssertEqual(seedKeys, Set(["muse", "gemini_web", "chatgpt"]))
        XCTAssertEqual(
            vm.recordsViewModel.connectedAppSeeds.first(where: { $0.appearance.key == "chatgpt" })?.isLive,
            true
        )
        XCTAssertEqual(
            vm.recordsViewModel.connectedAppSeeds.first(where: { $0.appearance.key == "muse" })?.isLive,
            false
        )

        vm.openActivityFilteredByApp("muse")
        XCTAssertEqual(vm.selectedSection, .activity)
        XCTAssertEqual(vm.recordsViewModel.sidebarSelection, .allCalls)
        XCTAssertEqual(vm.recordsViewModel.selectedAppFilterKey, "muse")
    }

    @MainActor
    func testProjectsSplitAvailableAndUnavailableAndBulkCleanup() throws {
        let suiteName = "com.codebridge.tests.projects.unavailable.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        let initialProjectsJSON = Data("""
        [
          {
            "project_id": "proj_stale_1",
            "name": "tmp-snapshot-1",
            "status": "active",
            "roots": [{"path": "/tmp/gone-1", "writable": true, "available": false}],
            "updated_at": "2026-12-10T00:00:00Z"
          },
          {
            "project_id": "proj_ok_1",
            "name": "codebridge",
            "status": "active",
            "roots": [{"path": "/Users/test/codebridge", "writable": true, "available": true}],
            "updated_at": "2026-12-12T00:00:00Z"
          },
          {
            "project_id": "proj_stale_2",
            "name": "tmp-snapshot-2",
            "status": "active",
            "roots": [{"path": "/tmp/gone-2", "writable": true, "available": false}],
            "updated_at": "2026-12-11T00:00:00Z"
          }
        ]
        """.utf8)
        let initialProjects = try JSONDecoder().decode([ProjectRecord].self, from: initialProjectsJSON)

        final class ProjectStore: @unchecked Sendable {
            var list: [ProjectRecord]
            var archivedIDs: [String] = []
            init(list: [ProjectRecord]) { self.list = list }
        }
        let store = ProjectStore(list: initialProjects)
        let loadExp = expectation(description: "initial projects loaded")
        let cleanExp = expectation(description: "unavailable projects cleaned")
        final class RefreshCounter: @unchecked Sendable { var count = 0 }
        let counter = RefreshCounter()

        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            loadProjectsAction: {
                counter.count += 1
                let snap = store.list
                if counter.count == 1 {
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { loadExp.fulfill() }
                } else if snap.count == 1 {
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { cleanExp.fulfill() }
                }
                return snap
            },
            archiveProjectAction: { id in
                store.archivedIDs.append(id)
                let removed = store.list.first(where: { $0.project_id == id })!
                store.list.removeAll { $0.project_id == id }
                return removed
            }
        )

        vm.refreshProjects(silent: false)
        wait(for: [loadExp], timeout: 3.0)

        XCTAssertEqual(vm.availableProjects.map(\.project_id), ["proj_ok_1"])
        XCTAssertEqual(vm.unavailableProjects.map(\.project_id), ["proj_stale_1", "proj_stale_2"])
        // Auto-selection prefers available projects over stale ones.
        XCTAssertEqual(vm.selectedProject?.project_id, "proj_ok_1")

        vm.archiveProjects(vm.unavailableProjects.map(\.project_id))
        wait(for: [cleanExp], timeout: 3.0)

        XCTAssertEqual(store.archivedIDs, ["proj_stale_1", "proj_stale_2"])
        XCTAssertEqual(vm.projects.map(\.project_id), ["proj_ok_1"])
        XCTAssertTrue(vm.unavailableProjects.isEmpty)
    }

    @MainActor
    func testMultiAccountConnectedAppsNotesAndDistinctSessionLogsFiltering() throws {
        let suiteName = "com.codebridge.tests.multiaccount.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        final class UpdateCapture: @unchecked Sendable {
            var lastParams: HubOAuthClientUpdateParams?
        }
        let capture = UpdateCapture()
        let updateExp = expectation(description: "oauth client note updated")

        let geminiWork = OAuthPublicClient(
            clientID: "cb-client-work",
            name: "Gemini Web",
            note: "Work",
            kind: "static",
            redirectURIs: ["https://oauth-redirect.googleusercontent.com/r/work"],
            hasSecret: true,
            authorized: true,
            createdAt: "2026-12-18T08:00:00Z"
        )
        let geminiPersonal = OAuthPublicClient(
            clientID: "cb-client-personal",
            name: "Gemini Web",
            note: nil,
            kind: "static",
            redirectURIs: ["https://oauth-redirect.googleusercontent.com/r/personal"],
            hasSecret: true,
            authorized: true,
            createdAt: "2026-12-18T09:00:00Z"
        )

        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            loadOverview: { DaemonOverviewSnapshot(connected: true, tunnelState: "running", daemonBinaryInstalled: true) },
            updateOAuthClientAction: { params in
                capture.lastParams = params
                let updatedPersonal = OAuthPublicClient(
                    clientID: "cb-client-personal",
                    name: "Gemini Web",
                    note: params.note,
                    kind: "static",
                    redirectURIs: ["https://oauth-redirect.googleusercontent.com/r/personal"],
                    hasSecret: true,
                    authorized: true,
                    createdAt: "2026-12-18T09:00:00Z"
                )
                let res = HubOAuthClientUpdateResult(
                    client: updatedPersonal,
                    embeddedStatus: EmbeddedHubStatusResult(
                        enabled: true,
                        running: true,
                        listenAddr: "127.0.0.1:8090",
                        oauthEnabled: true,
                        oauthClients: [geminiWork, updatedPersonal],
                        source: "override"
                    )
                )
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { updateExp.fulfill() }
                return .init(result: res, error: nil)
            }
        )
        vm.overview = DaemonOverviewSnapshot(connected: true, tunnelState: "running", daemonBinaryInstalled: true)
        vm.embeddedHubStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            oauthEnabled: true,
            oauthClients: [geminiWork, geminiPersonal],
            source: "override"
        )

        // Both Gemini Web accounts stay distinct in unifiedConnectedApps and in Session Logs seeds.
        let unified = vm.unifiedConnectedApps
        XCTAssertEqual(unified.count, 3) // ChatGPT tunnel + 2 Gemini Web accounts
        let workApp = try XCTUnwrap(unified.first(where: { $0.oauthClient?.client_id == "cb-client-work" }))
        let personalApp = try XCTUnwrap(unified.first(where: { $0.oauthClient?.client_id == "cb-client-personal" }))
        let chatgptApp = try XCTUnwrap(unified.first(where: { $0.isOpenAITunnel }))

        XCTAssertEqual(workApp.accountNote, "Work")
        XCTAssertEqual(workApp.displayTitleWithNote, "Gemini Web · Work")
        XCTAssertNil(personalApp.accountNote)

        // Multi-account family uses unique per-account filter keys, while single-account family uses family key.
        XCTAssertEqual(vm.filterKey(for: workApp), "oauth:cb-client-work")
        XCTAssertEqual(vm.filterKey(for: personalApp), "oauth:cb-client-personal")
        XCTAssertEqual(vm.filterKey(for: chatgptApp), "chatgpt")
        XCTAssertEqual(vm.recordsViewModel.connectedAppSeeds.count, 3)

        // Editing an OAuth client's account note persists via Host IPC and updates RecordsViewModel seeds.
        vm.updateConnectedAppNote(personalApp, note: "Personal")
        wait(for: [updateExp], timeout: 3.0)
        XCTAssertEqual(capture.lastParams?.client_id, "cb-client-personal")
        XCTAssertEqual(capture.lastParams?.note, "Personal")
        XCTAssertEqual(
            vm.unifiedConnectedApps.first(where: { $0.oauthClient?.client_id == "cb-client-personal" })?.accountNote,
            "Personal"
        )
        XCTAssertEqual(
            vm.recordsViewModel.connectedAppSeeds.first(where: { $0.id == "oauth:cb-client-personal" })?.accountNote,
            "Personal"
        )

        // Editing a non-OAuth app's account note (OpenAI Tunnel) persists in DesktopPreferences.
        vm.updateConnectedAppNote(chatgptApp, note: "Team Pro")
        XCTAssertEqual(prefs.connectedAppNotes["channel:openai_tunnel"], "Team Pro")
        XCTAssertEqual(vm.unifiedConnectedApps.first(where: { $0.isOpenAITunnel })?.accountNote, "Team Pro")

        // Jumping to Logs from Work account filters specifically to Work account.
        vm.openActivityFilteredByApp(vm.filterKey(for: workApp))
        XCTAssertEqual(vm.recordsViewModel.selectedAppFilterKey, "oauth:cb-client-work")
        XCTAssertEqual(vm.recordsViewModel.activeAppFilterOption?.accountNote, "Work")
    }

    @MainActor
    func testUnifiedConnectedAppsSkipsRevokedOAuthGhostSession() throws {
        let suiteName = "com.codebridge.tests.revokedghost.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            loadOverview: { DaemonOverviewSnapshot(connected: true, tunnelState: "stopped", daemonBinaryInstalled: true) }
        )
        vm.overview = DaemonOverviewSnapshot(connected: true, tunnelState: "stopped", daemonBinaryInstalled: true)

        let newGeminiOAuth = OAuthPublicClient(
            clientID: "cb-client-new",
            name: "Gemini Web",
            kind: "static",
            redirectURIs: ["https://oauth-redirect.googleusercontent.com/r/new"],
            hasSecret: true,
            authorized: true
        )
        let staleRevokedGeminiLive = ConnectedMCPClient(
            sessionID: "sess_old",
            sessionCount: 1,
            clientName: "Gemini Web",
            clientVersion: "1.0.0",
            transport: "streamable_http",
            scopeChannel: "remote_ai",
            authKind: "oauth",
            oauthClientID: "cb-client-revoked-old",
            lastActiveAt: "2026-12-21T06:40:49Z",
            requestCount: 40
        )
        let newGeminiLive = ConnectedMCPClient(
            sessionID: "sess_new",
            sessionCount: 1,
            clientName: "Gemini Web",
            transport: "streamable_http",
            scopeChannel: "remote_ai",
            authKind: "oauth",
            oauthClientID: "cb-client-new",
            lastActiveAt: "2026-12-21T07:27:52Z",
            requestCount: 5
        )

        // Case 1: Revoked old live session + active new live session -> only 1 Gemini Web (new).
        vm.embeddedHubStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            connectedClients: [newGeminiLive, staleRevokedGeminiLive],
            oauthEnabled: true,
            oauthIssuer: "https://mcp.example.com",
            oauthClients: [newGeminiOAuth],
            source: "override"
        )
        let unifiedBoth = vm.unifiedConnectedApps
        XCTAssertEqual(unifiedBoth.count, 1)
        XCTAssertEqual(unifiedBoth[0].oauthClient?.client_id, "cb-client-new")
        XCTAssertEqual(unifiedBoth[0].state, .live)
        XCTAssertEqual(unifiedBoth[0].liveClient?.request_count, 5)

        // Case 2: Revoked old live session + brand-new registered Gemini (not live yet) ->
        // revoked session must NOT fuzzy-match onto the new client or appear as a ghost row.
        let registeredGemini = OAuthPublicClient(
            clientID: "cb-client-new",
            name: "Gemini Web",
            kind: "static",
            redirectURIs: ["https://oauth-redirect.googleusercontent.com/r/new"],
            hasSecret: true,
            authorized: false
        )
        vm.embeddedHubStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            connectedClients: [staleRevokedGeminiLive],
            oauthEnabled: true,
            oauthIssuer: "https://mcp.example.com",
            oauthClients: [registeredGemini],
            source: "override"
        )
        let unifiedRegistered = vm.unifiedConnectedApps
        XCTAssertEqual(unifiedRegistered.count, 1)
        XCTAssertEqual(unifiedRegistered[0].oauthClient?.client_id, "cb-client-new")
        XCTAssertEqual(unifiedRegistered[0].state, .registered)
        XCTAssertNil(unifiedRegistered[0].liveClient)
    }

    @MainActor
    func testCompletedSetupTipsHideAutomatically() throws {
        let suiteName = "com.codebridge.tests.tips.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            loadOverview: { DaemonOverviewSnapshot(connected: true, daemonBinaryInstalled: true) }
        )

        // 1. Cloudflare BIC 1010 tip shows before any remote client has connected.
        vm.embeddedHubStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            oauthEnabled: true,
            oauthClients: [
                OAuthPublicClient(clientID: "cb-pending", name: "Muse", kind: "dcr", authorized: false),
            ],
            source: "override"
        )
        XCTAssertTrue(vm.shouldShowCloudflareBICTip)

        // Once an OAuth client authorizes (e.g. Muse or Gemini Web), tip hides automatically.
        vm.embeddedHubStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            oauthEnabled: true,
            oauthClients: [
                OAuthPublicClient(clientID: "cb-muse", name: "Muse", kind: "dcr", authorized: true),
            ],
            source: "override"
        )
        XCTAssertFalse(vm.shouldShowCloudflareBICTip)

        // A live remote_ai Bearer client also hides the tip automatically.
        let remoteClient = ConnectedMCPClient(
            sessionID: "sess_remote_1",
            clientName: "Muse",
            transport: "streamable_http",
            scopeChannel: "remote_ai",
            authKind: "bearer",
            requestCount: 3
        )
        vm.embeddedHubStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            connectedClients: [remoteClient],
            source: "override"
        )
        XCTAssertFalse(vm.shouldShowCloudflareBICTip)

        // Resetting back to no remote clients shows tip again until explicitly dismissed.
        vm.embeddedHubStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            source: "override"
        )
        XCTAssertTrue(vm.shouldShowCloudflareBICTip)
        vm.preferences.cfBIC1010TipDismissed = true
        XCTAssertFalse(vm.shouldShowCloudflareBICTip)
        XCTAssertTrue(DesktopPreferences(defaults: defaults).cfBIC1010TipDismissed)

        // 2. Onboarding hides automatically once daemon, connection, and any live grant are done
        // even when selectedPrincipalID does not match the granted principal.
        vm.overview = DaemonOverviewSnapshot(connected: true, daemonTCCSafe: true, daemonBinaryInstalled: true)
        vm.cfTunnelStatus = CloudflareTunnelStatusResult(enabled: true, mode: "named", state: "running", binary_found: true)
        XCTAssertTrue(vm.daemonStepDone)
        XCTAssertTrue(vm.connectionStepDone)
        XCTAssertFalse(vm.workspaceStepDone)
        XCTAssertTrue(vm.shouldShowOnboarding)

        let remoteGrantJSON = Data("""
        {
          "principal_id": "remote:all",
          "principal_label": "All Remote AI Endpoints",
          "grants": [
            {
              "grant_id": "nfg_remote_all",
              "caller_class": "remote_ai",
              "principal_id": "remote:all",
              "principal_label": "All Remote AI Endpoints",
              "roots": [],
              "actions": ["read", "list", "write", "edit"],
              "broad": true,
              "created_at": "2026-12-18T10:00:00Z"
            }
          ]
        }
        """.utf8)
        vm.filesStatus = try JSONDecoder().decode(NativeFileTrustStatus.self, from: remoteGrantJSON)
        XCTAssertTrue(vm.workspaceStepDone)
        XCTAssertFalse(vm.shouldShowOnboarding)
    }

    @MainActor
    func testCloudflareProxyAndTransportConfigurationValidationAndSubmission() {
        XCTAssertEqual(
            DesktopWorkspaceViewModel.normalizeCloudflareProxyURLInput("127.0.0.1:7897"),
            "http://127.0.0.1:7897"
        )
        XCTAssertTrue(DesktopWorkspaceViewModel.isValidCloudflareProxyURL("http://127.0.0.1:7897"))
        XCTAssertTrue(DesktopWorkspaceViewModel.isValidCloudflareProxyURL("socks5://127.0.0.1:7897"))
        XCTAssertFalse(DesktopWorkspaceViewModel.isValidCloudflareProxyURL("https://127.0.0.1:7897"))
        XCTAssertFalse(DesktopWorkspaceViewModel.isValidCloudflareProxyURL("http://127.0.0.1:7897/bad"))

        final class Box: @unchecked Sendable {
            var last: CloudflareTunnelConfigureParams?
        }
        let box = Box()
        let exp = expectation(description: "cloudflare configure")

        let vm = DesktopWorkspaceViewModel(
            configureCloudflareTunnelAction: { params in
                box.last = params
                exp.fulfill()
                return DaemonClient.CloudflareTunnelOutcome(
                    status: CloudflareTunnelStatusResult(
                        enabled: true,
                        mode: params.mode,
                        state: "running",
                        binary_found: true,
                        public_url: params.public_url,
                        effective_url: params.public_url,
                        ready_connections: 4,
                        transport_protocol: "http2",
                        configured_protocol: params.transport_protocol,
                        edge_ip_version: params.edge_ip_version,
                        proxy_url: params.proxy_url,
                        edge_locations: ["NRT05", "NRT07"],
                        source: "override"
                    ),
                    error: nil
                )
            }
        )

        // Invalid proxy URL is rejected locally without calling daemon.
        vm.cfEnabledInput = true
        vm.cfModeInput = "quick"
        vm.cfProxyURLInput = "ftp://127.0.0.1:21"
        vm.applyCloudflareTunnelConfiguration()
        XCTAssertTrue(vm.cfFeedbackIsError)
        XCTAssertNil(box.last)

        // Bare host:port normalizes to http:// and passes protocol/edge_ip_version/proxy_url.
        vm.cfProxyURLInput = "127.0.0.1:7897"
        vm.cfProtocolInput = "http2"
        vm.cfEdgeIPVersionInput = "4"
        vm.applyCloudflareTunnelConfiguration()

        wait(for: [exp], timeout: 2.0)
        XCTAssertEqual(box.last?.proxy_url, "http://127.0.0.1:7897")
        XCTAssertEqual(box.last?.transport_protocol, "http2")
        XCTAssertEqual(box.last?.edge_ip_version, "4")
    }

    @MainActor
    func testCloudflareLatencyProbeLifecycleAndValidation() {
        final class Capture: @unchecked Sendable {
            var params: [CloudflareLatencyProbeParams] = []
        }
        let capture = Capture()
        let probeExp = expectation(description: "probe completes")

        let vm = DesktopWorkspaceViewModel(
            preferences: DesktopPreferences(defaults: UserDefaults(suiteName: "codebridge.test.cflatency.\(UUID().uuidString)")!),
            loadCloudflareTunnelStatus: {
                DaemonClient.CloudflareTunnelOutcome(
                    status: CloudflareTunnelStatusResult(
                        enabled: true,
                        mode: "named",
                        state: "running",
                        public_url: "https://cb.example.com",
                        effective_url: "https://cb.example.com",
                        proxy_url: "http://127.0.0.1:7897"
                    ),
                    error: nil
                )
            },
            probeCloudflareLatencyAction: { params in
                capture.params.append(params)
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) {
                    probeExp.fulfill()
                }
                return DaemonClient.CloudflareLatencyProbeOutcome(
                    result: CloudflareLatencyProbeResult(
                        ok: true,
                        checked_at: "2026-12-18T14:10:00Z",
                        local_url: "http://127.0.0.1:8090",
                        local_ok: true,
                        local_status: 200,
                        local_ms: 2,
                        public_url: params.public_url,
                        public_ok: true,
                        public_status: 200,
                        public_cold_ms: 360,
                        public_warm_ms: 140,
                        public_min_ms: 135,
                        public_max_ms: 360,
                        public_samples_ms: [360, 145, 135],
                        cf_ray: "8f1234-LAX",
                        cf_pop: "LAX",
                        tunnel_protocol: "http2",
                        edge_locations: ["LAX07"],
                        used_proxy: true,
                        proxy_url: params.proxy_url
                    ),
                    error: nil
                )
            }
        )

        vm.cfTunnelStatus = CloudflareTunnelStatusResult(
            enabled: true,
            mode: "named",
            state: "running",
            public_url: "https://cb.example.com",
            effective_url: "https://cb.example.com",
            proxy_url: "http://127.0.0.1:7897"
        )
        XCTAssertEqual(vm.probeableCloudflarePublicURL, "https://cb.example.com")

        // Invalid proxy input should fail validation locally without calling IPC.
        vm.cfProxyURLInput = "ftp://127.0.0.1:7897"
        vm.probeCloudflareLatency()
        XCTAssertTrue(capture.params.isEmpty)
        XCTAssertNotNil(vm.cfLatencyError)
        XCTAssertFalse(vm.cfLatencyProbing)

        // Valid input forwards active URL + proxy and populates result.
        vm.cfProxyURLInput = ""
        vm.probeCloudflareLatency()
        XCTAssertTrue(vm.cfLatencyProbing)
        wait(for: [probeExp], timeout: 2.0)

        let settle = expectation(description: "main queue settle")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { settle.fulfill() }
        wait(for: [settle], timeout: 2.0)

        XCTAssertFalse(vm.cfLatencyProbing)
        XCTAssertNil(vm.cfLatencyError)
        XCTAssertEqual(capture.params.count, 1)
        XCTAssertEqual(capture.params[0].public_url, "https://cb.example.com")
        XCTAssertEqual(capture.params[0].proxy_url, "http://127.0.0.1:7897")
        XCTAssertEqual(capture.params[0].samples, 3)
        XCTAssertEqual(vm.cfLatencyResult?.public_warm_ms, 140)
        XCTAssertEqual(vm.cfLatencyResult?.cf_pop, "LAX")
    }

    func testScreenCapturePrefersCompactJPEG() throws {
        let width = 128
        let height = 96
        let colorSpace = CGColorSpaceCreateDeviceRGB()
        guard let ctx = CGContext(
            data: nil,
            width: width,
            height: height,
            bitsPerComponent: 8,
            bytesPerRow: width * 4,
            space: colorSpace,
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
        ) else {
            XCTFail("failed to allocate CGContext")
            return
        }
        ctx.setFillColor(CGColor(red: 0.12, green: 0.34, blue: 0.68, alpha: 1.0))
        ctx.fill(CGRect(x: 0, y: 0, width: width, height: height))
        guard let cgImage = ctx.makeImage() else {
            XCTFail("failed to create CGImage")
            return
        }
        let encoded = try XCTUnwrap(ScreenCapture.encodeImage(cgImage))
        XCTAssertEqual(encoded.mimeType, "image/jpeg")
        XCTAssertGreaterThan(encoded.data.count, 100)
        XCTAssertLessThan(encoded.data.count, ScreenCapture.maxImageBytes)
    }

    @MainActor
    func testEmbeddedHubStatelessModeToggleForwardsToConfigureParams() {
        final class Box: @unchecked Sendable {
            var last: EmbeddedHubConfigureParams?
        }
        let box = Box()
        let exp = expectation(description: "embedded hub configure")

        let vm = DesktopWorkspaceViewModel(
            preferences: DesktopPreferences(defaults: UserDefaults(suiteName: "codebridge.test.stateless.\(UUID().uuidString)")!),
            configureEmbeddedHubAction: { params in
                box.last = params
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { exp.fulfill() }
                return DaemonClient.EmbeddedHubOutcome(
                    status: EmbeddedHubStatusResult(
                        enabled: params.enabled,
                        running: params.enabled,
                        listenAddr: params.listen_addr,
                        effectiveAddr: params.listen_addr,
                        publicURL: params.public_url,
                        authMode: params.auth_mode ?? "bearer",
                        acceptPeers: params.accept_peers,
                        stateless: params.stateless,
                        allowComputer: params.allow_computer
                    ),
                    error: nil
                )
            }
        )
        vm.embeddedEnabledInput = true
        vm.embeddedStatelessInput = true
        vm.embeddedOAuthEnabledInput = false
        vm.applyEmbeddedHubConfiguration()
        wait(for: [exp], timeout: 2.0)

        let settle = expectation(description: "main queue settle")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { settle.fulfill() }
        wait(for: [settle], timeout: 2.0)

        XCTAssertEqual(box.last?.stateless, true)
        XCTAssertEqual(vm.embeddedHubStatus?.stateless, true)
        XCTAssertTrue(vm.embeddedStatelessInput)
    }

    @MainActor
    func testAppearanceModeDefaultsToSystemAndPersists() throws {
        let suiteName = "com.codebridge.tests.appearance.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }

        let prefs1 = DesktopPreferences(defaults: defaults)
        XCTAssertEqual(prefs1.appearanceMode, .system)

        prefs1.appearanceMode = .dark
        XCTAssertEqual(defaults.string(forKey: "CodeBridge.Desktop.AppearanceMode"), DesktopAppearanceMode.dark.rawValue)

        let prefs2 = DesktopPreferences(defaults: defaults)
        XCTAssertEqual(prefs2.appearanceMode, .dark)

        prefs2.appearanceMode = .light
        XCTAssertEqual(DesktopPreferences(defaults: defaults).appearanceMode, .light)

        prefs2.appearanceMode = .system
        XCTAssertEqual(DesktopPreferences(defaults: defaults).appearanceMode, .system)
    }

    @MainActor
    func testCommandPaletteAndProjectSearchFiltering() throws {
        let p1JSON = Data(#"{"project_id":"prj_alpha","name":"Alpha Web","status":"active","roots":[{"path":"/Users/test/alpha","writable":true,"available":true}],"updated_at":"2026-01-01T00:00:00Z"}"#.utf8)
        let p2JSON = Data(#"{"project_id":"prj_beta","name":"Beta API","status":"active","roots":[{"path":"/Users/test/beta-svc","writable":true,"available":true}],"updated_at":"2026-01-01T00:00:00Z"}"#.utf8)
        let p3JSON = Data(#"{"project_id":"prj_stale","name":"Old Snapshot","status":"active","roots":[{"path":"/Users/test/deleted-snap","writable":false,"available":false}],"updated_at":"2026-01-01T00:00:00Z"}"#.utf8)
        let decoder = JSONDecoder()
        let projects = try [
            decoder.decode(ProjectRecord.self, from: p1JSON),
            decoder.decode(ProjectRecord.self, from: p2JSON),
            decoder.decode(ProjectRecord.self, from: p3JSON),
        ]

        let vm = DesktopWorkspaceViewModel(loadOverview: { DaemonOverviewSnapshot() })
        vm.projects = projects

        XCTAssertFalse(vm.showCommandPalette)
        vm.toggleCommandPalette()
        XCTAssertTrue(vm.showCommandPalette)
        vm.toggleCommandPalette()
        XCTAssertFalse(vm.showCommandPalette)

        XCTAssertEqual(vm.filteredAvailableProjects.count, 2)
        XCTAssertEqual(vm.filteredUnavailableProjects.count, 1)

        vm.projectsSearchQuery = "beta-svc"
        XCTAssertEqual(vm.filteredAvailableProjects.map(\.project_id), ["prj_beta"])
        XCTAssertTrue(vm.filteredUnavailableProjects.isEmpty)

        vm.projectsSearchQuery = "PRJ_STALE"
        XCTAssertTrue(vm.filteredAvailableProjects.isEmpty)
        XCTAssertEqual(vm.filteredUnavailableProjects.map(\.project_id), ["prj_stale"])

        vm.projectsSearchQuery = "alpha"
        XCTAssertEqual(vm.filteredAvailableProjects.map(\.project_id), ["prj_alpha"])

        vm.projectsSearchQuery = "   "
        XCTAssertEqual(vm.filteredAvailableProjects.count, 2)
        XCTAssertEqual(vm.filteredUnavailableProjects.count, 1)
    }

    @MainActor
    func testMenuBarInstallIncludesHelpAndViewShortcuts() {
        let app = NSApplication.shared
        let savedMain = app.mainMenu
        let savedHelp = app.helpMenu
        app.mainMenu = nil
        app.helpMenu = nil
        defer {
            app.mainMenu = savedMain
            app.helpMenu = savedHelp
        }

        MenuBarController.installEditingMenuIfNeeded()

        let mainMenu = app.mainMenu
        XCTAssertNotNil(mainMenu)
        XCTAssertNotNil(app.helpMenu)

        let viewItems = mainMenu?.items
            .compactMap(\.submenu)
            .first(where: { $0.items.contains(where: { $0.action == #selector(AppDelegate.openQuickCommandPalette(_:)) }) })?
            .items ?? []

        let quickJump = viewItems.first(where: { $0.action == #selector(AppDelegate.openQuickCommandPalette(_:)) })
        XCTAssertEqual(quickJump?.keyEquivalent, "k")

        let findItem = viewItems.first(where: { $0.action == #selector(AppDelegate.focusWorkspaceSearch(_:)) })
        XCTAssertEqual(findItem?.keyEquivalent, "f")

        let toggleSidebar = viewItems.first(where: { $0.action == #selector(AppDelegate.toggleWorkspaceSidebar(_:)) })
        XCTAssertEqual(toggleSidebar?.keyEquivalent, "s")
        XCTAssertEqual(toggleSidebar?.keyEquivalentModifierMask, [.command, .control])

        let helpItems = app.helpMenu?.items ?? []
        XCTAssertTrue(helpItems.contains(where: { $0.action == #selector(AppDelegate.openDataDirectory(_:)) }))
        XCTAssertTrue(helpItems.contains(where: { $0.action == #selector(AppDelegate.openLogsDirectory(_:)) }))
    }

    @MainActor
    func testActivitySectionAutoEnablesRealTimeRefreshWhenWindowVisible() throws {
        let emptyRunsPage = try JSONDecoder().decode(
            RuntimeRunsPage.self,
            from: Data(#"{"runtime_view_version":1,"server_time":"2026-12-26T00:00:00Z","runs":[],"has_more":false,"next_cursor":""}"#.utf8)
        )
        let recordsVM = RecordsViewModel(
            fetchToolCalls: { _, _ in
                RuntimeToolCallsPage(server_time: "2026-12-26T00:00:00Z", calls: [], stats: RuntimeToolCallStats())
            },
            fetchRuns: { _, _ in emptyRunsPage }
        )
        let vm = DesktopWorkspaceViewModel(
            recordsViewModel: recordsVM,
            loadOverview: { DaemonOverviewSnapshot() }
        )
        defer { vm.windowDidClose() }

        XCTAssertFalse(recordsVM.autoRefreshEnabled)

        vm.windowDidAppear()
        vm.selectSection(.activity)
        XCTAssertTrue(recordsVM.autoRefreshEnabled)

        vm.selectSection(.overview)
        XCTAssertFalse(recordsVM.autoRefreshEnabled)

        vm.selectSection(.activity)
        XCTAssertTrue(recordsVM.autoRefreshEnabled)

        vm.windowDidClose()
        XCTAssertFalse(recordsVM.autoRefreshEnabled)
    }

    @MainActor
    func testEmbeddedHubPeerEnrollAndRevokeFlow() {
        final class Capture: @unchecked Sendable {
            var lastTTL: Int?
            var lastRevokedHostID: String?
        }
        let capture = Capture()
        let peer = EmbeddedHubPeerHost(
            hostID: "arm-free-1",
            name: "OCI ARM",
            os: "linux",
            arch: "arm64",
            online: true,
            toolCount: 16
        )
        let withPeer = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            effectiveAddr: "127.0.0.1:8090",
            publicURL: "https://mcp.example.com",
            authMode: "both",
            acceptPeers: true,
            localHubID: "emb_test",
            peers: [peer],
            source: "override"
        )
        let emptyPeers = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            effectiveAddr: "127.0.0.1:8090",
            publicURL: "https://mcp.example.com",
            authMode: "both",
            acceptPeers: true,
            localHubID: "emb_test",
            peers: [],
            source: "override"
        )
        let vm = DesktopWorkspaceViewModel(
            loadOverview: { DaemonOverviewSnapshot() },
            createEmbeddedPeerEnrollmentAction: { params in
                capture.lastTTL = params.ttl_seconds
                return DaemonClient.HubEmbeddedPeerEnrollOutcome(
                    result: HubEmbeddedPeerEnrollResult(
                        enrollmentCode: "enr_once_xyz",
                        expiresAt: "2026-12-26T02:00:00Z",
                        hubID: "emb_test",
                        hubURL: "https://mcp.example.com",
                        embeddedStatus: withPeer
                    ),
                    error: nil
                )
            },
            revokeEmbeddedPeerAction: { hostID in
                capture.lastRevokedHostID = hostID
                return DaemonClient.HubEmbeddedPeerRevokeOutcome(
                    result: HubEmbeddedPeerRevokeResult(
                        revoked: true,
                        hostID: hostID,
                        embeddedStatus: emptyPeers
                    ),
                    error: nil
                )
            }
        )

        vm.createEmbeddedPeerEnrollment(ttlSeconds: 600)
        let enrollExp = expectation(description: "peer enroll completes")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { enrollExp.fulfill() }
        wait(for: [enrollExp], timeout: 2.0)

        XCTAssertEqual(capture.lastTTL, 600)
        XCTAssertEqual(vm.latestEmbeddedPeerEnrollCode, "enr_once_xyz")
        XCTAssertEqual(vm.latestEmbeddedPeerEnrollHubURL, "https://mcp.example.com")
        XCTAssertEqual(vm.embeddedHubStatus?.peers.count, 1)
        XCTAssertFalse(vm.embeddedPeerFeedbackIsError)

        vm.dismissLatestEmbeddedPeerEnrollCode()
        XCTAssertNil(vm.latestEmbeddedPeerEnrollCode)

        vm.revokeEmbeddedPeer(hostID: "arm-free-1")
        let revokeExp = expectation(description: "peer revoke completes")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { revokeExp.fulfill() }
        wait(for: [revokeExp], timeout: 2.0)

        XCTAssertEqual(capture.lastRevokedHostID, "arm-free-1")
        XCTAssertTrue(vm.embeddedHubStatus?.peers.isEmpty ?? false)
        XCTAssertFalse(vm.embeddedPeerFeedbackIsError)
    }

    @MainActor
    func testHubSidebarSectionHostMetaEditAndLogHostFilter() throws {
        XCTAssertTrue(DesktopSection.systemSections.contains(.hub))
        let shortcuts = DesktopSection.allCases.map(\.shortcutKey)
        XCTAssertEqual(Set(shortcuts).count, shortcuts.count)

        let localHost = EmbeddedHubPeerHost(
            hostID: "mac-studio",
            name: "Mac Studio",
            reportedName: "Mac-Studio.local",
            note: "Primary dev machine",
            os: "darwin",
            arch: "arm64",
            online: true,
            isLocal: true,
            isDefault: true,
            toolCount: 24
        )
        let armHost = EmbeddedHubPeerHost(
            hostID: "arm-free-1",
            name: "OCI ARM",
            reportedName: "arm-free-1",
            note: "Backend",
            os: "linux",
            arch: "arm64",
            online: true,
            isLocal: false,
            toolCount: 18
        )
        let updatedArmHost = EmbeddedHubPeerHost(
            hostID: "arm-free-1",
            name: "Oracle ARM 节点",
            reportedName: "arm-free-1",
            note: "Backend & Docker",
            os: "linux",
            arch: "arm64",
            online: true,
            isLocal: false,
            toolCount: 18
        )
        final class Capture: @unchecked Sendable {
            var updatedParams: HubEmbeddedHostUpdateParams?
            var lastFilterHostID: String?
        }
        let capture = Capture()
        let recordsVM = RecordsViewModel(
            fetchToolCalls: { filter, _ in
                capture.lastFilterHostID = filter.hostID
                return RuntimeToolCallsPage(server_time: "2026-12-26T07:00:00Z", calls: [], stats: RuntimeToolCallStats())
            }
        )
        let vm = DesktopWorkspaceViewModel(
            recordsViewModel: recordsVM,
            loadOverview: { DaemonOverviewSnapshot() },
            updateEmbeddedHostMetaAction: { params in
                capture.updatedParams = params
                return DaemonClient.HubEmbeddedHostUpdateOutcome(
                    result: HubEmbeddedHostUpdateResult(
                        hostID: params.host_id,
                        name: params.name,
                        note: params.note,
                        embeddedStatus: EmbeddedHubStatusResult(
                            enabled: true,
                            running: true,
                            acceptPeers: true,
                            localHost: localHost,
                            peers: [updatedArmHost]
                        )
                    ),
                    error: nil
                )
            }
        )
        vm.embeddedHubStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            acceptPeers: true,
            localHost: localHost,
            peers: [armHost]
        )
        XCTAssertEqual(vm.hubManagedHosts.map(\.host_id), ["mac-studio", "arm-free-1"])
        XCTAssertEqual(vm.hubOnlineHostCount, 2)
        XCTAssertEqual(recordsVM.hostSeeds.count, 2)

        let editDone = expectation(description: "host meta updated")
        vm.updateEmbeddedHostMeta(hostID: "arm-free-1", name: "Oracle ARM 节点", note: "Backend & Docker") { ok, err in
            XCTAssertTrue(ok)
            XCTAssertNil(err)
            editDone.fulfill()
        }
        wait(for: [editDone], timeout: 2.0)

        XCTAssertEqual(capture.updatedParams?.host_id, "arm-free-1")
        XCTAssertEqual(capture.updatedParams?.name, "Oracle ARM 节点")
        XCTAssertEqual(capture.updatedParams?.note, "Backend & Docker")
        XCTAssertEqual(recordsVM.hostDisplayLabel(for: "arm-free-1"), "Oracle ARM 节点")
        XCTAssertEqual(recordsVM.hostDisplayTitleWithNote(for: "arm-free-1"), "Oracle ARM 节点 · Backend & Docker")

        // Verify sessions split across different hosts and filter accurately (including legacy empty host_id -> local).
        let legacyLocalCall = RuntimeToolCallSummary(
            id: 1, call_id: "call_local_1", at: "2026-12-26T07:00:00Z",
            caller_class: "remote_ai", principal_id: "hub:embedded:emb_1", host_id: "",
            client_name: "Muse", tool_name: "read", target_summary: "/Users/alice/IdeaProjects/me/app/main.swift",
            status: "ok", duration_ms: 12
        )
        let remoteArmCall = RuntimeToolCallSummary(
            id: 2, call_id: "call_arm_1", at: "2026-12-26T07:00:10Z",
            caller_class: "remote_ai", principal_id: "hub:embedded:emb_1", host_id: "arm-free-1",
            client_name: "Muse", tool_name: "read", target_summary: "/data/projects/svc/main.go",
            status: "ok", duration_ms: 48
        )
        let grouped = RecordsViewModel.groupIntoSessions([legacyLocalCall, remoteArmCall])
        XCTAssertEqual(grouped.count, 2)
        let turns = RecordsViewModel.groupIntoTurns([legacyLocalCall, remoteArmCall], chronological: true)
        XCTAssertEqual(turns.count, 2)

        XCTAssertTrue(RecordsViewModel.extractProjectFolder(from: "/data/projects/svc/main.go") == "svc")

        vm.openActivityFilteredByHost("arm-free-1")
        XCTAssertEqual(vm.selectedSection, .activity)
        XCTAssertEqual(recordsVM.selectedHostFilter, "arm-free-1")
        XCTAssertEqual(recordsVM.currentFilter.hostID, "arm-free-1")
        let fetchDone = expectation(description: "host filtered fetch")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { fetchDone.fulfill() }
        wait(for: [fetchDone], timeout: 2.0)
        XCTAssertEqual(capture.lastFilterHostID, "arm-free-1")
        XCTAssertTrue(recordsVM.matchesActiveHostFilter("arm-free-1"))
        XCTAssertFalse(recordsVM.matchesActiveHostFilter(""))
        recordsVM.selectedHostFilter = "mac-studio"
        XCTAssertTrue(recordsVM.matchesActiveHostFilter(""))
        XCTAssertFalse(recordsVM.matchesActiveHostFilter("arm-free-1"))
    }

    @MainActor
    func testArchiveProjectFailurePreservesLocalizedErrorBanner() throws {
        let suiteName = "com.codebridge.tests.archiveerr.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        let projectJSON = Data("""
        [
          {"project_id":"prj_busy","name":"Busy Project","status":"active","roots":[{"path":"/tmp","writable":true,"available":true}],"updated_at":"2026-12-26T00:00:00Z"}
        ]
        """.utf8)
        let projectList = try JSONDecoder().decode([ProjectRecord].self, from: projectJSON)

        let refreshExp = expectation(description: "refresh after failed archive completed")
        final class Counter: @unchecked Sendable { var loads = 0 }
        let counter = Counter()
        let activeWorkError = HostIPCError.rpc(code: -32602, name: "project_has_active_work", message: "active work")

        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            loadProjectsAction: {
                counter.loads += 1
                if counter.loads == 2 {
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { refreshExp.fulfill() }
                }
                return projectList
            },
            archiveProjectAction: { _ in
                throw activeWorkError
            }
        )

        vm.refreshProjects(silent: false)
        let initialExp = expectation(description: "initial load completed")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { initialExp.fulfill() }
        wait(for: [initialExp], timeout: 2.0)

        vm.archiveProjects(["prj_busy"])
        wait(for: [refreshExp], timeout: 3.0)

        let expected = DesktopWorkspaceViewModel.formatProjectMutationError(activeWorkError)
        XCTAssertEqual(vm.projectsError, expected)
        XCTAssertFalse(expected.isEmpty)
        XCTAssertFalse(expected.contains("project_has_active_work"))
    }

    @MainActor
    func testOverviewChannelsStripFitsWithoutHorizontalOverflow() throws {
        let app = NSApplication.shared
        app.setActivationPolicy(.prohibited)

        let suiteName = "com.codebridge.tests.overviewfit.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            loadOverview: {
                DaemonOverviewSnapshot(
                    connected: true,
                    storeWired: true,
                    schemaVersion: 15,
                    daemonTCCSafe: true,
                    tunnelState: "running",
                    tunnelConfigured: true,
                    launchAgentPID: 10599,
                    daemonBinaryInstalled: true
                )
            }
        )
        vm.selectedSection = .overview
        vm.overview = DaemonOverviewSnapshot(
            connected: true,
            storeWired: true,
            schemaVersion: 15,
            daemonTCCSafe: true,
            tunnelState: "running",
            tunnelConfigured: true,
            launchAgentPID: 10599,
            daemonBinaryInstalled: true
        )
        vm.embeddedHubStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            effectiveAddr: "127.0.0.1:8090",
            publicURL: "https://mcp.example.com",
            authMode: "both",
            acceptPeers: true,
            localHubID: "emb_test",
            peers: [],
            source: "override"
        )
        vm.hubLinkStatus = HubLinkStatusResult(
            configured: false,
            connected: false,
            state: "not_configured",
            source: "none"
        )
        vm.tunnelStatus = TunnelStatusResult(
            configured: true,
            supervised: true,
            state: "running",
            pid: 10625,
            restarts: 0,
            tunnelID: "tunnel_test_fixture_001",
            source: "override"
        )

        let captureDest = ProcessInfo.processInfo.environment["CODEBRIDGE_CAPTURE_OVERVIEW_PNG"]
        let shouldCapture = (captureDest?.isEmpty == false)

        let hosting = NSHostingView(rootView: DesktopWorkspaceView(viewModel: vm))
        let win = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 940, height: 700),
            styleMask: [.titled, .closable, .resizable],
            backing: .buffered,
            defer: false
        )
        win.title = "CodeBridge Overview Check"
        win.appearance = NSAppearance(named: .darkAqua)
        win.contentView = hosting
        if shouldCapture {
            win.center()
            NSApp.activate(ignoringOtherApps: true)
            win.makeKeyAndOrderFront(nil)
        } else {
            win.orderBack(nil)
        }
        defer {
            win.contentView = nil
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        }

        RunLoop.main.run(until: Date().addingTimeInterval(shouldCapture ? 0.8 : 0.35))
        win.layoutIfNeeded()

        func allScrollViews(in view: NSView) -> [NSScrollView] {
            var found: [NSScrollView] = []
            if let sv = view as? NSScrollView {
                found.append(sv)
            }
            for child in view.subviews {
                found.append(contentsOf: allScrollViews(in: child))
            }
            return found
        }

        guard let sv = allScrollViews(in: hosting).max(by: { $0.frame.width < $1.frame.width }),
              let doc = sv.documentView else {
            XCTFail("Missing overview NSScrollView")
            return
        }
        XCTAssertLessThanOrEqual(
            doc.frame.width,
            sv.contentView.bounds.width + 1,
            "Overview document overflowed horizontally (docW=\(doc.frame.width), clipW=\(sv.contentView.bounds.width))"
        )

        if let dest = captureDest, !dest.isEmpty {
            win.displayIfNeeded()
            let proc = Process()
            proc.executableURL = URL(fileURLWithPath: "/usr/sbin/screencapture")
            proc.arguments = ["-x", "-l", "\(win.windowNumber)", dest]
            try proc.run()
            proc.waitUntilExit()
            XCTAssertEqual(proc.terminationStatus, 0, "screencapture failed for overview png")
            XCTAssertTrue(FileManager.default.fileExists(atPath: dest), "Missing captured file \(dest)")
        }
    }

    @MainActor
    func testMultiHostProjectsFilteringAndRemoteMutationRouting() throws {
        let suiteName = "com.codebridge.tests.multihostproj.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        final class Recorder: @unchecked Sendable {
            private let lock = NSLock()
            var listHosts: [String?] = []
            var added: [(String, String, Bool, String?)] = []
            var renamed: [(String, String, String?)] = []
            var archived: [(String, String?)] = []
            var sessionLoads: [(String, String?)] = []
            var sessionOpens: [(String, String, String?)] = []
            var sessionArchives: [(String, String?)] = []
            var failNextAdd = false
            func record<T>(_ body: () -> T) -> T {
                lock.lock(); defer { lock.unlock() }; return body()
            }
        }

        let rec = Recorder()
        let localProj = ProjectRecord(
            project_id: "prj_shared",
            name: "Mac App",
            status: "active",
            roots: [.init(path: "/Users/me/app", writable: true, available: true)],
            updated_at: "2026-12-26T00:00:00Z",
            host_id: "mac-local"
        )
        let remoteProj = ProjectRecord(
            project_id: "prj_shared",
            name: "ARM Service",
            status: "active",
            roots: [.init(path: "/data/projects/svc", writable: true, available: true)],
            updated_at: "2026-12-26T00:00:00Z",
            host_id: "arm-free-1"
        )
        let remoteSession = ProjectSessionRecord(
            session_id: "ses_arm_1",
            project_id: "prj_shared",
            title: "Deploy",
            caller_class: "remote_ai",
            status: "open",
            updated_at: "2026-12-26T00:00:00Z",
            host_id: "arm-free-1"
        )

        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            loadProjectsForHostAction: { hostID in
                rec.record { rec.listHosts.append(hostID) }
                if hostID == "arm-free-1" { return [remoteProj] }
                return [localProj, remoteProj]
            },
            addProjectForHostAction: { root, name, writable, hostID in
                let shouldFail = rec.record { () -> Bool in
                    rec.added.append((root, name, writable, hostID))
                    return rec.failNextAdd
                }
                if shouldFail {
                    throw HostIPCError.rpc(code: -32602, name: "native_files_grant_required", message: "grant required")
                }
                return ProjectRecord(
                    project_id: "prj_remote_new",
                    name: name,
                    status: "active",
                    roots: [.init(path: root, writable: writable, available: true)],
                    updated_at: "2026-12-26T00:00:00Z",
                    host_id: hostID
                )
            },
            renameProjectForHostAction: { id, name, hostID in
                rec.record { rec.renamed.append((id, name, hostID)) }
                return remoteProj
            },
            archiveProjectForHostAction: { id, hostID in
                rec.record { rec.archived.append((id, hostID)) }
                return remoteProj
            },
            loadProjectSessionsForHostAction: { pid, hostID in
                rec.record { rec.sessionLoads.append((pid, hostID)) }
                return hostID == "arm-free-1" ? [remoteSession] : []
            },
            openProjectSessionForHostAction: { pid, title, hostID in
                rec.record { rec.sessionOpens.append((pid, title, hostID)) }
                return remoteSession
            },
            archiveProjectSessionForHostAction: { sid, hostID in
                rec.record { rec.sessionArchives.append((sid, hostID)) }
                return remoteSession
            }
        )

        let localHost = EmbeddedHubPeerHost(
            hostID: "mac-local",
            name: "My Mac",
            reportedName: "mac-local",
            os: "darwin",
            arch: "arm64",
            daemonVersion: "0.4.4",
            online: true,
            isLocal: true,
            toolCount: 10
        )
        let armPeer = EmbeddedHubPeerHost(
            hostID: "arm-free-1",
            name: "OCI ARM",
            reportedName: "arm-free-1",
            note: "prod",
            os: "linux",
            arch: "arm64",
            daemonVersion: "0.4.4",
            online: true,
            toolCount: 10
        )
        vm.embeddedHubStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            effectiveAddr: "127.0.0.1:8090",
            publicURL: "https://mcp.example.com",
            authMode: "bearer",
            acceptPeers: true,
            localHubID: "emb_test",
            principalID: "hub:embedded:emb_test",
            hostID: "mac-local",
            localHost: localHost,
            peers: [armPeer],
            source: "override"
        )

        XCTAssertTrue(vm.hasMultipleProjectHosts)
        XCTAssertTrue(vm.isLocalProject(localProj))
        XCTAssertFalse(vm.isLocalProject(remoteProj))

        // Windows & POSIX paths accepted; relative paths rejected.
        let winProj = ProjectRecord(
            project_id: "prj_win",
            name: "WinApp",
            status: "active",
            roots: [.init(path: "C:\\Projects\\app", writable: true, available: true)],
            updated_at: "2026-12-26T00:00:00Z",
            host_id: "win-1"
        )
        XCTAssertNoThrow(try winProj.validate())
        let relProj = ProjectRecord(
            project_id: "prj_rel",
            name: "Rel",
            status: "active",
            roots: [.init(path: "relative/path", writable: true, available: true)],
            updated_at: "2026-12-26T00:00:00Z"
        )
        XCTAssertThrowsError(try relProj.validate())

        // Initial load requests "*" and selecting remote project routes sessions using remote host_id.
        vm.refreshProjects(silent: false)
        let exp1 = expectation(description: "initial multi-host load")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { exp1.fulfill() }
        wait(for: [exp1], timeout: 2.0)
        XCTAssertEqual(rec.listHosts.first ?? nil, "*")

        vm.selectProject(remoteProj)
        vm.archiveProjectSession(remoteSession)
        vm.archiveProjects([(id: remoteProj.project_id, hostID: remoteProj.host_id)])
        let exp2 = expectation(description: "remote routing")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.2) { exp2.fulfill() }
        wait(for: [exp2], timeout: 2.0)
        XCTAssertEqual(vm.selectedProject?.stableKey, "arm-free-1|prj_shared")
        XCTAssertTrue(rec.sessionLoads.contains { $0.0 == "prj_shared" && $0.1 == "arm-free-1" })
        XCTAssertTrue(rec.sessionArchives.contains { $0.0 == "ses_arm_1" && $0.1 == "arm-free-1" })
        XCTAssertTrue(rec.archived.contains { $0.0 == "prj_shared" && $0.1 == "arm-free-1" })

        // Filter switch passes hostID.
        vm.selectProjectHostFilter("arm-free-1")
        let exp3 = expectation(description: "filter switch")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { exp3.fulfill() }
        wait(for: [exp3], timeout: 2.0)
        XCTAssertEqual(rec.listHosts.last ?? nil, "arm-free-1")

        // Add Project sheet: failure keeps sheet open & preserves input; success closes sheet.
        vm.promptAndAddProject()
        XCTAssertTrue(vm.showAddProjectSheet)
        XCTAssertEqual(vm.addProjectTargetHostID, "arm-free-1")
        vm.addProjectPath = "/data/projects/new-svc"
        vm.addProjectName = "NewSvc"
        rec.record { rec.failNextAdd = true }
        vm.submitAddProjectSheet()
        let exp4 = expectation(description: "add fail")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { exp4.fulfill() }
        wait(for: [exp4], timeout: 2.0)
        XCTAssertTrue(vm.showAddProjectSheet)
        XCTAssertEqual(vm.addProjectPath, "/data/projects/new-svc")
        XCTAssertNotNil(vm.addProjectSheetError)

        rec.record { rec.failNextAdd = false }
        vm.submitAddProjectSheet()
        let exp5 = expectation(description: "add ok")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { exp5.fulfill() }
        wait(for: [exp5], timeout: 2.0)
        XCTAssertFalse(vm.showAddProjectSheet)
        XCTAssertEqual(rec.added.last?.3, "arm-free-1")
    }

    @MainActor
    func testRemoteDirectoryBrowserLoadsAndSelectsFolder() throws {
        let suiteName = "com.codebridge.tests.remotedirbrowser.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        final class BrowseRecorder: @unchecked Sendable {
            private let lock = NSLock()
            var calls: [(String?, String?, Bool)] = []
            func record(_ item: (String?, String?, Bool)) {
                lock.lock(); defer { lock.unlock() }
                calls.append(item)
            }
        }
        let rec = BrowseRecorder()

        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            browseDirectoriesAction: { path, hostID, showHidden in
                rec.record((path, hostID, showHidden))
                if path == "/data/projects" {
                    return DirectoryBrowseResult(
                        host_id: hostID,
                        path: "/data/projects",
                        parent: "/data",
                        roots: [
                            DirectoryBrowseRoot(label: "projects", path: "/data/projects", kind: "grant"),
                            DirectoryBrowseRoot(label: "ubuntu", path: "/home/ubuntu", kind: "home"),
                        ],
                        entries: [
                            DirectoryBrowseEntry(name: "alpha", path: "/data/projects/alpha"),
                            DirectoryBrowseEntry(name: "beta", path: "/data/projects/beta"),
                        ],
                        truncated: false
                    )
                }
                return DirectoryBrowseResult(
                    host_id: hostID,
                    path: "/data",
                    parent: "/",
                    roots: [
                        DirectoryBrowseRoot(label: "projects", path: "/data/projects", kind: "grant"),
                    ],
                    entries: [
                        DirectoryBrowseEntry(name: "projects", path: "/data/projects"),
                    ],
                    truncated: false
                )
            }
        )

        let armPeer = EmbeddedHubPeerHost(
            hostID: "arm-free-1",
            name: "OCI ARM",
            reportedName: "arm-free-1",
            os: "linux",
            arch: "arm64",
            daemonVersion: "0.4.4",
            online: true,
            toolCount: 10
        )
        vm.embeddedHubStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            effectiveAddr: "127.0.0.1:8090",
            publicURL: "https://mcp.example.com",
            authMode: "bearer",
            acceptPeers: true,
            localHubID: "emb_test",
            principalID: "hub:embedded:emb_test",
            hostID: "mac-local",
            peers: [armPeer],
            source: "override"
        )

        vm.addProjectTargetHostID = "arm-free-1"
        vm.addProjectPath = ""
        vm.addProjectName = ""
        vm.showAddProjectSheet = true

        vm.openRemoteDirBrowser()
        XCTAssertTrue(vm.showRemoteDirBrowser)
        let exp1 = expectation(description: "initial browse")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { exp1.fulfill() }
        wait(for: [exp1], timeout: 2.0)
        XCTAssertEqual(vm.remoteDirBrowserPath, "/data")
        XCTAssertEqual(vm.remoteDirBrowserEntries.map(\.name), ["projects"])

        vm.loadRemoteDirectories(path: "/data/projects")
        let exp2 = expectation(description: "subdir browse")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { exp2.fulfill() }
        wait(for: [exp2], timeout: 2.0)
        XCTAssertEqual(vm.remoteDirBrowserPath, "/data/projects")
        XCTAssertEqual(vm.remoteDirBrowserParent, "/data")
        XCTAssertEqual(vm.remoteDirBrowserEntries.map(\.name), ["alpha", "beta"])

        vm.selectRemoteDirectory("/data/projects/alpha")
        XCTAssertFalse(vm.showRemoteDirBrowser)
        XCTAssertEqual(vm.addProjectPath, "/data/projects/alpha")
        XCTAssertEqual(vm.addProjectName, "alpha")
        XCTAssertNil(vm.addProjectSheetError)
        XCTAssertEqual(rec.calls.first?.1, "arm-free-1")
        XCTAssertEqual(rec.calls.last?.0, "/data/projects")
    }

    @MainActor
    func testDesktopMainWindowControllerHasToolbarAndZoomsOnToolbarDoubleClick() throws {
        let app = NSApplication.shared
        app.setActivationPolicy(.prohibited)

        let suiteName = "com.codebridge.tests.maintoolbar.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        let snapshot = DaemonOverviewSnapshot(
            connected: true,
            storeWired: true,
            schemaVersion: 15,
            daemonTCCSafe: true,
            tunnelState: "running",
            tunnelConfigured: true,
            launchAgentPID: 10599,
            daemonBinaryInstalled: true
        )
        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            loadOverview: { snapshot }
        )
        vm.selectedSection = .overview
        vm.overview = snapshot
        vm.embeddedHubStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            effectiveAddr: "127.0.0.1:8090",
            publicURL: "https://mcp.example.com",
            authMode: "both",
            acceptPeers: true,
            localHubID: "emb_test",
            peers: [],
            source: "override"
        )
        vm.hubLinkStatus = HubLinkStatusResult(
            configured: false,
            connected: false,
            state: "not_configured",
            source: "none"
        )
        vm.tunnelStatus = TunnelStatusResult(
            configured: true,
            supervised: true,
            state: "running",
            pid: 10625,
            restarts: 0,
            tunnelID: "tunnel_test_fixture_001",
            source: "override"
        )

        let captureDest = ProcessInfo.processInfo.environment["CODEBRIDGE_CAPTURE_MAIN_WINDOW_PNG"]
        let scrolledCaptureDest = ProcessInfo.processInfo.environment["CODEBRIDGE_CAPTURE_SCROLLED_MAIN_PNG"]
        let shouldCapture = (captureDest?.isEmpty == false) || (scrolledCaptureDest?.isEmpty == false)

        let controller = DesktopMainWindowController(viewModel: vm)
        let window = try XCTUnwrap(controller.window)
        window.setFrameAutosaveName("")
        window.appearance = NSAppearance(named: .darkAqua)
        XCTAssertFalse(window.titlebarAppearsTransparent, "Unified toolbar must use native scroll-edge backing")
        let initialFrame = NSRect(x: 100, y: 100, width: 987, height: 640)
        window.setFrame(initialFrame, display: true)
        if shouldCapture {
            window.center()
            NSApp.activate(ignoringOtherApps: true)
            window.makeKeyAndOrderFront(nil)
        } else {
            window.orderBack(nil)
        }
        defer {
            controller.close()
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        }

        RunLoop.main.run(until: Date().addingTimeInterval(shouldCapture ? 0.8 : 0.4))
        window.layoutIfNeeded()

        let toolbar = try XCTUnwrap(window.toolbar, "Main window must attach native NSToolbar")
        XCTAssertGreaterThanOrEqual(toolbar.items.count, 4)
        XCTAssertGreaterThan(
            window.frame.height - window.contentLayoutRect.height,
            40,
            "Expected unified 52pt toolbar height"
        )

        func captureWindow(to path: String, label: String) throws {
            window.displayIfNeeded()
            let proc = Process()
            proc.executableURL = URL(fileURLWithPath: "/usr/sbin/screencapture")
            proc.arguments = ["-x", "-l", "\(window.windowNumber)", path]
            try proc.run()
            proc.waitUntilExit()
            XCTAssertEqual(proc.terminationStatus, 0, "screencapture failed for \(label)")
            XCTAssertTrue(FileManager.default.fileExists(atPath: path), "Missing captured file \(path)")
        }

        if let dest = captureDest, !dest.isEmpty {
            try captureWindow(to: dest, label: "main window png")
        }

        if let scrolledDest = scrolledCaptureDest, !scrolledDest.isEmpty {
            func findScrollViews(in view: NSView) -> [NSScrollView] {
                var result: [NSScrollView] = []
                if let sv = view as? NSScrollView {
                    result.append(sv)
                }
                for child in view.subviews {
                    result.append(contentsOf: findScrollViews(in: child))
                }
                return result
            }
            if let root = window.contentView,
               let sv = findScrollViews(in: root).max(by: { $0.frame.width < $1.frame.width }),
               let doc = sv.documentView {
                let targetY = min(420, max(0, doc.frame.height - sv.contentView.bounds.height))
                sv.contentView.scroll(to: NSPoint(x: 0, y: targetY))
                sv.reflectScrolledClipView(sv.contentView)
                RunLoop.main.run(until: Date().addingTimeInterval(0.45))
                window.layoutIfNeeded()
            }
            try captureWindow(to: scrolledDest, label: "scrolled main window png")
        }

        var nextEventNumber = 1
        func doubleClick(_ target: NSWindow, x: CGFloat, dy: CGFloat) throws {
            target.layoutIfNeeded()
            let pt = NSPoint(x: x, y: target.frame.height - dy)
            let t0 = ProcessInfo.processInfo.systemUptime
            for (clickCount, offset) in [(1, 0.0), (2, 0.05)] {
                let downNumber = nextEventNumber
                nextEventNumber += 1
                let upNumber = nextEventNumber
                nextEventNumber += 1
                let down = try XCTUnwrap(NSEvent.mouseEvent(
                    with: .leftMouseDown,
                    location: pt,
                    modifierFlags: [],
                    timestamp: t0 + offset,
                    windowNumber: target.windowNumber,
                    context: nil,
                    eventNumber: downNumber,
                    clickCount: clickCount,
                    pressure: 1
                ))
                let up = try XCTUnwrap(NSEvent.mouseEvent(
                    with: .leftMouseUp,
                    location: pt,
                    modifierFlags: [],
                    timestamp: t0 + offset + 0.02,
                    windowNumber: target.windowNumber,
                    context: nil,
                    eventNumber: upNumber,
                    clickCount: clickCount,
                    pressure: 0
                ))
                target.sendEvent(down)
                target.sendEvent(up)
            }
            RunLoop.main.run(until: Date().addingTimeInterval(0.15))
            target.layoutIfNeeded()
        }

        func emptySidebarTopBarX(in target: NSWindow, dy: CGFloat) -> CGFloat {
            target.layoutIfNeeded()
            let trafficMaxX = [NSWindow.ButtonType.closeButton, .miniaturizeButton, .zoomButton]
                .compactMap { target.standardWindowButton($0) }
                .map { $0.convert($0.bounds, to: nil).maxX }
                .max() ?? 84
            let interactiveRects: [NSRect] = (target.toolbar?.items ?? []).compactMap { item in
                guard let view = item.view else { return nil }
                return view.convert(view.bounds, to: nil).insetBy(dx: -6, dy: -4)
            }
            let y = target.frame.height - dy
            let preferredCandidates: [CGFloat] = [120] + stride(from: ceil(trafficMaxX + 12), through: 212, by: 6).map { $0 }
            for x in preferredCandidates where x > trafficMaxX + 8 && x < target.frame.width - 120 {
                let pt = NSPoint(x: x, y: y)
                if interactiveRects.contains(where: { $0.contains(pt) }) {
                    continue
                }
                if let themeFrame = target.contentView?.superview,
                   let hit = themeFrame.hitTest(pt) {
                    var cur: NSView? = hit
                    var isButtonOrHosted = false
                    while let v = cur, v !== themeFrame {
                        let name = String(describing: type(of: v))
                        if v is NSControl || name.contains("ToolbarItemHosting") || name.contains("Button") {
                            isButtonOrHosted = true
                            break
                        }
                        cur = v.superview
                    }
                    if !isButtonOrHosted {
                        return x
                    }
                }
            }
            return 120
        }

        let before = window.frame
        // 1. Detail toolbar upper area expands.
        try doubleClick(window, x: window.frame.width * 0.55, dy: 20)
        XCTAssertTrue(
            window.frame.width > before.width || window.isZoomed,
            "Double-clicking upper toolbar should expand window (before=\(before), after=\(window.frame))"
        )

        // 2. Detail toolbar lower area shrinks back cleanly.
        try doubleClick(window, x: window.frame.width * 0.55, dy: 34)
        XCTAssertLessThanOrEqual(abs(window.frame.width - before.width), 2, "Double-clicking lower toolbar should restore width (before=\(before), after=\(window.frame))")
        XCTAssertLessThanOrEqual(abs(window.frame.height - before.height), 2, "Double-clicking lower toolbar should restore height (before=\(before), after=\(window.frame))")

        // 3. Sidebar top bar expands and shrinks back cleanly.
        let sidebarX1 = emptySidebarTopBarX(in: window, dy: 20)
        try doubleClick(window, x: sidebarX1, dy: 20)
        XCTAssertTrue(
            window.frame.width > before.width || window.isZoomed,
            "Double-clicking sidebar top bar at x=\(sidebarX1) should expand window (before=\(before), after=\(window.frame), isZoomed=\(window.isZoomed))"
        )
        let sidebarX2 = emptySidebarTopBarX(in: window, dy: 20)
        try doubleClick(window, x: sidebarX2, dy: 20)
        XCTAssertLessThanOrEqual(abs(window.frame.width - before.width), 2, "Second double-click on sidebar top bar at x=\(sidebarX2) should restore width (before=\(before), after=\(window.frame))")
        XCTAssertLessThanOrEqual(abs(window.frame.height - before.height), 2, "Second double-click on sidebar top bar at x=\(sidebarX2) should restore height (before=\(before), after=\(window.frame))")

        // 4. Window restored from an already-maximized autosaved frame still shrinks on double-click.
        if let visible = (window.screen ?? NSScreen.main)?.visibleFrame {
            let maxController = DesktopMainWindowController(viewModel: vm)
            let maxWindow = try XCTUnwrap(maxController.window)
            maxWindow.setFrameAutosaveName("")
            maxWindow.setFrame(NSRect(x: visible.minX + 1, y: visible.minY, width: visible.width, height: visible.height), display: true)
            maxWindow.orderBack(nil)
            defer {
                maxController.close()
                RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            }
            RunLoop.main.run(until: Date().addingTimeInterval(0.25))
            try doubleClick(maxWindow, x: maxWindow.frame.width * 0.55, dy: 34)
            XCTAssertLessThan(
                maxWindow.frame.width,
                visible.width - 50,
                "Already-maximized restored window should shrink on toolbar double-click (visible=\(visible), after=\(maxWindow.frame))"
            )
        }
    }

    @MainActor
    func testSectionSwitchCooldownAndDerivedCachesStayCoherent() throws {
        let suiteName = "com.codebridge.tests.cooldown.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)

        final class Counter: @unchecked Sendable {
            private let lock = NSLock()
            var overviewCalls = 0
            var projectsCalls = 0
            func incOverview() { lock.lock(); overviewCalls += 1; lock.unlock() }
            func incProjects() { lock.lock(); projectsCalls += 1; lock.unlock() }
        }
        let counter = Counter()

        let localHost = EmbeddedHubPeerHost(
            hostID: "mac-local",
            name: "Mac Local",
            os: "darwin",
            arch: "arm64",
            online: true,
            isLocal: true
        )
        let vm = DesktopWorkspaceViewModel(
            preferences: prefs,
            loadOverview: {
                counter.incOverview()
                return DaemonOverviewSnapshot(connected: true, updatedAt: Date())
            },
            loadProjectsAction: {
                counter.incProjects()
                return []
            }
        )
        vm.sectionRefreshCooldown = 60.0

        // First visits refresh each section once.
        vm.selectSection(.overview)
        vm.selectSection(.projects)
        RunLoop.main.run(until: Date().addingTimeInterval(0.15))
        let afterFirstOverview = counter.overviewCalls
        let afterFirstProjects = counter.projectsCalls
        XCTAssertEqual(afterFirstOverview, 1)
        XCTAssertEqual(afterFirstProjects, 1)

        // Rapid round-trip within cooldown must NOT fire redundant IPC storms.
        vm.selectSection(.overview)
        vm.selectSection(.projects)
        vm.selectSection(.overview)
        RunLoop.main.run(until: Date().addingTimeInterval(0.15))
        XCTAssertEqual(counter.overviewCalls, afterFirstOverview)
        XCTAssertEqual(counter.projectsCalls, afterFirstProjects)

        // Explicit manual refresh bypasses cooldown immediately.
        vm.refreshActiveSection()
        RunLoop.main.run(until: Date().addingTimeInterval(0.15))
        XCTAssertEqual(counter.overviewCalls, afterFirstOverview + 1)

        // Derived host & connected-app caches stay immediately coherent across mutations.
        XCTAssertTrue(vm.hubManagedHosts.isEmpty)
        XCTAssertTrue(vm.unifiedConnectedApps.isEmpty)
        vm.embeddedHubStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            localHost: localHost,
            oauthClients: [
                OAuthPublicClient(clientID: "c1", name: "Gemini Web", kind: "dcr", authorized: true),
            ]
        )
        XCTAssertEqual(vm.hubManagedHosts.map(\.host_id), ["mac-local"])
        XCTAssertEqual(vm.unifiedConnectedApps.count, 1)
        XCTAssertNil(vm.unifiedConnectedApps.first?.accountNote)

        prefs.setConnectedAppNote("main@gmail.com", for: "oauth:c1")
        XCTAssertEqual(vm.unifiedConnectedApps.first?.accountNote, "main@gmail.com")
    }
}
