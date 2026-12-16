import AppKit
@testable import CodeBridgeApp
import CodeBridgeIPC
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
            loadTunnelStatus: { DaemonClient.TunnelOutcome(status: nil, error: nil) }
        )
        let controller = DesktopMainWindowController(viewModel: vm)
        XCTAssertNotNil(controller.window)
        XCTAssertEqual(controller.window?.title, "CodeBridge")
        vm.selectSection(.permissions)
        XCTAssertEqual(vm.selectedSection, .permissions)
        vm.selectSection(.connections)
        XCTAssertEqual(vm.selectedSection, .connections)
        controller.close()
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
}
