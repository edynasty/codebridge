import AppKit
import CodeBridgeIPC
import Darwin
import SwiftUI
import XCTest
@testable import CodeBridgeApp

/// Reproducible macOS performance & physical-memory benchmark for CodeBridge
/// Session Logs (`RecordsRootView` / `DesktopWorkspaceView`), modeled on
/// `footprint` (`task_vm_info.phys_footprint`), progressive scale ladder
/// (100 -> 500 -> 1,000 calls), and main-thread commit stall measurements.
///
/// Run with:
///   CODEBRIDGE_RUN_PERF_BENCH=1 swift test --filter RecordsPerformanceBenchmarkTests
final class RecordsPerformanceBenchmarkTests: XCTestCase {
    private struct MemorySample {
        let physMB: Double
        let peakMB: Double
        let residentMB: Double
    }

    private static func measureMemory() -> MemorySample {
        var info = task_vm_info_data_t()
        var count = mach_msg_type_number_t(MemoryLayout<task_vm_info_data_t>.size / MemoryLayout<natural_t>.size)
        let kr = withUnsafeMutablePointer(to: &info) { ptr in
            ptr.withMemoryRebound(to: integer_t.self, capacity: Int(count)) { intPtr in
                task_info(mach_task_self_, task_flavor_t(TASK_VM_INFO), intPtr, &count)
            }
        }
        guard kr == KERN_SUCCESS else {
            return MemorySample(physMB: -1, peakMB: -1, residentMB: -1)
        }
        let mb = 1024.0 * 1024.0
        return MemorySample(
            physMB: Double(info.phys_footprint) / mb,
            peakMB: Double(info.ledger_phys_footprint_peak) / mb,
            residentMB: Double(info.resident_size) / mb
        )
    }

    private static func makeRealisticCalls(totalCalls: Int) -> ([RuntimeToolCallSummary], String) {
        var calls: [RuntimeToolCallSummary] = []
        calls.reserveCapacity(totalCalls)
        var ts: TimeInterval = 1_797_800_000
        let iso = ISO8601DateFormatter()
        let clients: [(String, String, String)] = [
            ("Gemini Web · tangxingpeng0225@gmail.com 1.0.0", "hub:embedded:gemini", "tangxingpengdemacbook-pro-local"),
            ("openai-mcp 1.0.0", "tunnel:chatgpt", "tangxingpengdemacbook-pro-local"),
            ("muse-custom-connector 1", "hub:embedded:muse", "192-168-0-105"),
            ("Gemini Web · tangxingpeng0225@gmail.com 0.1.0", "hub:embedded:gemini", "192-168-0-108"),
            ("Gemini Web 1.0.0", "hub:embedded:gemini", "192-168-0-107"),
        ]
        let tools = ["read_batch", "batch_search", "quick_outline", "apply_edits", "run_checks", "bash", "project_list"]
        let workspaces = ["codebridge", "LumenCortex", "njphzh-workpackage-app", "openviking"]

        var turnRemaining = 1
        var curClientIdx = 0
        var curWsIdx = 0
        for i in 0..<totalCalls {
            if turnRemaining <= 0 {
                ts += (i % 19 == 0) ? 720 : 90 // session gap or turn gap (~2.6 calls/turn, matching real runtime.db)
                turnRemaining = [1, 1, 2, 3, 4, 6][i % 6]
                curClientIdx = (curClientIdx + 1) % clients.count
                curWsIdx = (curWsIdx + 1) % workspaces.count
            } else {
                ts += 4
            }
            turnRemaining -= 1
            let id = 10_000 + i
            let (clientName, principalID, hostID) = clients[curClientIdx]
            let ws = workspaces[curWsIdx]
            let tool = tools[i % tools.count]
            let isErr = (i % 37 == 0)
            calls.append(RuntimeToolCallSummary(
                id: id,
                call_id: "call_\(String(format: "%08x", id))",
                at: iso.string(from: Date(timeIntervalSince1970: ts)),
                caller_class: "remote_ai",
                principal_id: principalID,
                host_id: hostID,
                client_name: clientName,
                tool_name: tool,
                target_summary: "/Users/tangxingpeng/IdeaProjects/me/\(ws)/internal/daemon/fasttools_\(i % 12).go",
                status: isErr ? "error" : "ok",
                error_category: isErr ? "tool_error" : nil,
                duration_ms: 15 + (i % 400),
                args_preview: "{\"project_id\":\"prj_demo\",\"items\":[{\"path\":\"internal/daemon/fasttools_\(i % 12).go\"}]}",
                result_preview: isErr ? "error: file not found in workspace" : "ok: read 142 lines from fasttools.go",
                args_bytes: 240,
                result_bytes: 4200,
                est_args_tokens: 64,
                est_result_tokens: 1120
            ))
        }
        let serverTime = iso.string(from: Date(timeIntervalSince1970: ts + 5))
        return (Array(calls.reversed()), serverTime)
    }

    private static func makeSeeds() -> ([ConnectedAppFilterSeed], [HostFilterSeed]) {
        let appSeeds = [
            ConnectedAppFilterSeed(
                id: "oauth:gemini-main",
                displayName: "Gemini Web",
                accountNote: "tangxingpeng0225@gmail.com",
                appearance: RecordsViewModel.resolveCallerDisplay(callerClass: "remote_ai", clientName: "Gemini Web 1.0.0", principalID: nil),
                isLive: true,
                isStandby: false,
                oauthClientID: "gemini-main"
            ),
            ConnectedAppFilterSeed(
                id: "oauth:gemini-alt",
                displayName: "Gemini Web",
                accountNote: "work@example.com",
                appearance: RecordsViewModel.resolveCallerDisplay(callerClass: "remote_ai", clientName: "Gemini Web 1.0.0", principalID: nil),
                isLive: false,
                isStandby: true,
                oauthClientID: "gemini-alt"
            ),
            ConnectedAppFilterSeed(
                id: "tunnel:chatgpt",
                displayName: "ChatGPT",
                accountNote: nil,
                appearance: RecordsViewModel.resolveCallerDisplay(callerClass: "remote_ai", clientName: "openai-mcp 1.0.0", principalID: "tunnel:chatgpt"),
                isLive: true,
                isStandby: false,
                oauthClientID: nil
            ),
            ConnectedAppFilterSeed(
                id: "oauth:muse",
                displayName: "Muse",
                accountNote: nil,
                appearance: RecordsViewModel.resolveCallerDisplay(callerClass: "remote_ai", clientName: "muse-custom-connector 1", principalID: nil),
                isLive: true,
                isStandby: false,
                oauthClientID: "muse"
            ),
        ]
        let hostSeeds = [
            HostFilterSeed(hostID: "tangxingpengdemacbook-pro-local", displayName: "MacBook Pro", note: "Local", isLocal: true, online: true, os: "darwin", arch: "arm64"),
            HostFilterSeed(hostID: "192-168-0-105", displayName: "Linux Dev", note: "105", isLocal: false, online: true, os: "linux", arch: "amd64"),
            HostFilterSeed(hostID: "192-168-0-107", displayName: "ARM Hub", note: "107", isLocal: false, online: true, os: "linux", arch: "arm64"),
            HostFilterSeed(hostID: "192-168-0-108", displayName: "Win Box", note: "108", isLocal: false, online: false, os: "windows", arch: "amd64"),
        ]
        return (appSeeds, hostSeeds)
    }

    private static func findLargestScrollView(in view: NSView) -> NSScrollView? {
        var best: NSScrollView?
        func walk(_ v: NSView) {
            if let sv = v as? NSScrollView {
                if best == nil || sv.frame.width * sv.frame.height > (best!.frame.width * best!.frame.height) {
                    best = sv
                }
            }
            for sub in v.subviews { walk(sub) }
        }
        walk(view)
        return best
    }

    private static func measureMainThreadCommitMS(window: NSWindow, drainSec: TimeInterval = 0.05, _ action: () -> Void) -> Double {
        let t0 = CFAbsoluteTimeGetCurrent()
        action()
        window.layoutIfNeeded()
        window.displayIfNeeded()
        let syncMS = (CFAbsoluteTimeGetCurrent() - t0) * 1000.0
        if drainSec > 0 {
            RunLoop.main.run(until: Date().addingTimeInterval(drainSec))
            window.layoutIfNeeded()
            window.displayIfNeeded()
        }
        return syncMS
    }

    @MainActor
    func testProgressiveScaleBenchmark() throws {
        guard ProcessInfo.processInfo.environment["CODEBRIDGE_RUN_PERF_BENCH"] == "1" else {
            throw XCTSkip("Set CODEBRIDGE_RUN_PERF_BENCH=1 to run performance benchmark")
        }

        let app = NSApplication.shared
        app.setActivationPolicy(.prohibited)

        let (all1000, serverTime) = Self.makeRealisticCalls(totalCalls: 1000)
        let (appSeeds, hostSeeds) = Self.makeSeeds()
        let stats = RuntimeToolCallStats(
            total_count: 5007,
            ok_count: 4870,
            error_count: 137,
            approval_count: 0,
            denied_count: 0,
            avg_duration_ms: 190,
            distinct_tools: ["read_batch", "batch_search", "quick_outline", "apply_edits", "run_checks", "bash", "project_list"],
            distinct_principals: ["hub:embedded:gemini", "tunnel:chatgpt", "hub:embedded:muse"],
            distinct_hosts: ["tangxingpengdemacbook-pro-local", "192-168-0-105", "192-168-0-107", "192-168-0-108"],
            distinct_clients: [
                "Gemini Web · tangxingpeng0225@gmail.com 1.0.0",
                "Gemini Web · tangxingpeng0225@gmail.com 0.1.0",
                "Gemini Web 1.0.0",
                "openai-mcp 1.0.0",
                "muse-custom-connector 1",
            ],
            total_tokens: 13_860_000
        )

        var results: [[String: Any]] = []
        let baseMem = Self.measureMemory()
        print(String(format: "[BENCH] process_start phys=%.1f MB peak=%.1f MB", baseMem.physMB, baseMem.peakMB))
        fflush(stdout)

        let scales: [Int] = (ProcessInfo.processInfo.environment["CODEBRIDGE_PERF_SCALES"] ?? "100,300,500")
            .split(separator: ",")
            .compactMap { Int($0.trimmingCharacters(in: .whitespaces)) }

        // Phase 1: Pure ViewModel CPU + UI benchmark across progressive scales
        for scale in scales {
            let slice = Array(all1000.prefix(scale))
            let vm = RecordsViewModel(
                fetchToolCalls: { _, _ in
                    RuntimeToolCallsPage(
                        server_time: serverTime,
                        calls: slice,
                        stats: stats,
                        has_more: scale < 1000,
                        next_cursor: slice.last?.id ?? 0,
                        latest_id: slice.first?.id ?? 0
                    )
                },
                fetchToolCallDetail: { callID in
                    RuntimeToolCallDetailResponse(
                        server_time: serverTime,
                        call: RuntimeToolCallDetail(
                            id: 10_000,
                            call_id: callID,
                            at: serverTime,
                            caller_class: "remote_ai",
                            client_name: "Gemini Web · tangxingpeng0225@gmail.com 1.0.0",
                            tool_name: "read_batch",
                            target_summary: "fasttools.go",
                            status: "ok",
                            duration_ms: 42,
                            args_preview: "{}",
                            result_preview: "ok",
                            args_json: String(repeating: "{\"path\":\"internal/daemon/fasttools.go\"}\n", count: 80),
                            args_truncated: false,
                            result_summary: String(repeating: "+ func resolveProjectPath(id string) string // sample diff line\n", count: 200),
                            result_truncated: false
                        )
                    )
                }
            )
            vm.connectedAppSeeds = appSeeds
            vm.hostSeeds = hostSeeds

            let tGroup = CFAbsoluteTimeGetCurrent()
            let sessions = RecordsViewModel.groupIntoSessions(slice)
            let groupSessMS = (CFAbsoluteTimeGetCurrent() - tGroup) * 1000.0

            let tTurns = CFAbsoluteTimeGetCurrent()
            let turns = RecordsViewModel.groupIntoTurns(slice, chronological: true)
            let groupTurnsMS = (CFAbsoluteTimeGetCurrent() - tTurns) * 1000.0

            // Load calls into VM
            vm.refreshToolCalls(preserveSelection: false)
            RunLoop.main.run(until: Date().addingTimeInterval(0.15))

            let tFilterApp = CFAbsoluteTimeGetCurrent()
            vm.applyConnectedAppFilter("oauth:gemini-main")
            let filterAppVMMS = (CFAbsoluteTimeGetCurrent() - tFilterApp) * 1000.0

            let tSidebarEval = CFAbsoluteTimeGetCurrent()
            let _ = vm.availableHostFilters
            let _ = vm.connectedAppFilterOptions
            let _ = vm.otherAppFilterOptions
            let _ = vm.filteredSessions
            let _ = vm.filteredCallsCount
            let sidebarEvalMS = (CFAbsoluteTimeGetCurrent() - tSidebarEval) * 1000.0

            vm.selectSidebarAllApps()

            // Mount real SwiftUI window (Overview -> switch to Activity Logs)
            let memBeforeMount = Self.measureMemory()
            var clickLogsSyncMS = 0.0
            var clickLogsTotalMS = 0.0
            var filterClickSyncMS = 0.0
            var allAppsClickSyncMS = 0.0
            var expandSyncMS = 0.0
            var collapseSyncMS = 0.0
            var scrollMaxStepMS = 0.0
            var memAfterMount = memBeforeMount
            var memAfterFilter = memBeforeMount
            var memAfterExpand = memBeforeMount
            var memAfterScroll = memBeforeMount

            autoreleasepool {
                let win = NSWindow(
                    contentRect: NSRect(x: 0, y: 0, width: 1200, height: 760),
                    styleMask: [.titled, .resizable, .closable],
                    backing: .buffered,
                    defer: false
                )
                win.isReleasedWhenClosed = false
                win.contentView = NSHostingView(rootView: EmptyView())
                win.orderBack(nil)
                win.layoutIfNeeded()

                // Measure mounting RecordsRootView (simulating clicking "Logs" in sidebar)
                let tClickLogsStart = CFAbsoluteTimeGetCurrent()
                var recordsHosting: NSHostingView<RecordsRootView>? = NSHostingView(
                    rootView: RecordsRootView(viewModel: vm, includeMessagingSection: false)
                )
                win.contentView = recordsHosting
                win.layoutIfNeeded()
                win.displayIfNeeded()
                clickLogsSyncMS = (CFAbsoluteTimeGetCurrent() - tClickLogsStart) * 1000.0
                RunLoop.main.run(until: Date().addingTimeInterval(0.35))
                win.layoutIfNeeded()
                win.displayIfNeeded()
                clickLogsTotalMS = (CFAbsoluteTimeGetCurrent() - tClickLogsStart) * 1000.0 - 350.0
                memAfterMount = Self.measureMemory()

                if ProcessInfo.processInfo.environment["CODEBRIDGE_DUMP_FOOTPRINT"] == "1" {
                    let proc = Process()
                    proc.executableURL = URL(fileURLWithPath: "/usr/bin/footprint")
                    proc.arguments = ["-p", "\(getpid())"]
                    try? proc.run()
                    proc.waitUntilExit()
                }

                // Measure clicking Connected App filter inside mounted RecordsRootView
                filterClickSyncMS = Self.measureMainThreadCommitMS(window: win, drainSec: 0.1) {
                    vm.applyConnectedAppFilter("oauth:gemini-main")
                }
                memAfterFilter = Self.measureMemory()

                // Measure switching back to All Apps
                allAppsClickSyncMS = Self.measureMainThreadCommitMS(window: win, drainSec: 0.1) {
                    vm.selectSidebarAllApps()
                }

                // Measure expanding 1 row then collapsing
                let targetCallID = slice.first?.call_id ?? ""
                expandSyncMS = Self.measureMainThreadCommitMS(window: win, drainSec: 0.15) {
                    vm.toggleCallExpanded(targetCallID)
                }
                memAfterExpand = Self.measureMemory()

                collapseSyncMS = Self.measureMainThreadCommitMS(window: win, drainSec: 0.1) {
                    vm.collapseAll()
                }

                // Measure programmatic scroll sweep (10 steps)
                if let host = recordsHosting, let sv = Self.findLargestScrollView(in: host), let doc = sv.documentView {
                    let maxY = max(0, doc.frame.height - sv.contentView.bounds.height)
                    for step in 0..<10 {
                        let y = maxY * CGFloat(step) / 9.0
                        let st = Self.measureMainThreadCommitMS(window: win, drainSec: 0.01) {
                            sv.contentView.scroll(to: NSPoint(x: 0, y: y))
                            sv.reflectScrolledClipView(sv.contentView)
                        }
                        scrollMaxStepMS = max(scrollMaxStepMS, st)
                    }
                }
                memAfterScroll = Self.measureMemory()

                // Unmount view (simulate leaving Logs tab / closing window)
                win.contentView = nil
                recordsHosting = nil
                win.close()
            }
            RunLoop.main.run(until: Date().addingTimeInterval(0.25))
            let memAfterUnmount = Self.measureMemory()
            if ProcessInfo.processInfo.environment["CODEBRIDGE_DUMP_FOOTPRINT"] == "1" {
                print("--- FOOTPRINT AFTER UNMOUNT ---")
                fflush(stdout)
                let proc = Process()
                proc.executableURL = URL(fileURLWithPath: "/usr/bin/footprint")
                proc.arguments = ["-p", "\(getpid())"]
                try? proc.run()
                proc.waitUntilExit()
            }

            let entry: [String: Any] = [
                "scale": scale,
                "sessions": sessions.count,
                "turns": turns.count,
                "vm_group_sessions_ms": (groupSessMS * 10).rounded() / 10,
                "vm_group_turns_ms": (groupTurnsMS * 10).rounded() / 10,
                "vm_filter_app_ms": (filterAppVMMS * 10).rounded() / 10,
                "vm_sidebar_eval_ms": (sidebarEvalMS * 10).rounded() / 10,
                "ui_click_logs_sync_ms": (clickLogsSyncMS * 10).rounded() / 10,
                "ui_click_logs_total_ms": (clickLogsTotalMS * 10).rounded() / 10,
                "ui_filter_app_sync_ms": (filterClickSyncMS * 10).rounded() / 10,
                "ui_all_apps_sync_ms": (allAppsClickSyncMS * 10).rounded() / 10,
                "ui_expand_1row_sync_ms": (expandSyncMS * 10).rounded() / 10,
                "ui_collapse_sync_ms": (collapseSyncMS * 10).rounded() / 10,
                "ui_scroll_max_step_ms": (scrollMaxStepMS * 10).rounded() / 10,
                "mem_before_mb": (memBeforeMount.physMB * 10).rounded() / 10,
                "mem_mounted_mb": (memAfterMount.physMB * 10).rounded() / 10,
                "mem_delta_mount_mb": ((memAfterMount.physMB - memBeforeMount.physMB) * 10).rounded() / 10,
                "mem_after_filter_mb": (memAfterFilter.physMB * 10).rounded() / 10,
                "mem_after_expand_mb": (memAfterExpand.physMB * 10).rounded() / 10,
                "mem_after_scroll_mb": (memAfterScroll.physMB * 10).rounded() / 10,
                "mem_after_unmount_mb": (memAfterUnmount.physMB * 10).rounded() / 10,
                "mem_peak_mb": (memAfterScroll.peakMB * 10).rounded() / 10,
            ]
            results.append(entry)
            print(String(
                format: "[BENCH scale=%4d turns=%3d] vmFilter=%.1fms vmSidebar=%.1fms | clickLogs=%.1fms (tot=%.1fms) filterClick=%.1fms allApps=%.1fms expand=%.1fms scrollMax=%.1fms | RAM: %.1f -> %.1f MB (Δ+%.1f MB) scroll=%.1f MB unmount=%.1f MB peak=%.1f MB",
                scale, turns.count, filterAppVMMS, sidebarEvalMS,
                clickLogsSyncMS, clickLogsTotalMS, filterClickSyncMS, allAppsClickSyncMS, expandSyncMS, scrollMaxStepMS,
                memBeforeMount.physMB, memAfterMount.physMB, memAfterMount.physMB - memBeforeMount.physMB,
                memAfterScroll.physMB, memAfterUnmount.physMB, memAfterScroll.peakMB
            ))
            fflush(stdout)
        }

        if let outPath = ProcessInfo.processInfo.environment["CODEBRIDGE_PERF_BENCH_OUT"], !outPath.isEmpty {
            let data = try JSONSerialization.data(withJSONObject: results, options: [.prettyPrinted, .sortedKeys])
            try data.write(to: URL(fileURLWithPath: outPath))
        }
    }

    @MainActor
    func testSidebarMenuSwitchingBenchmark() throws {
        guard ProcessInfo.processInfo.environment["CODEBRIDGE_RUN_PERF_BENCH"] == "1" else {
            throw XCTSkip("Set CODEBRIDGE_RUN_PERF_BENCH=1 to run performance benchmark")
        }

        let app = NSApplication.shared
        app.setActivationPolicy(.prohibited)

        let (all100, serverTime) = Self.makeRealisticCalls(totalCalls: 100)
        let stats = RuntimeToolCallStats(
            total_count: 5007,
            ok_count: 4870,
            error_count: 137,
            approval_count: 0,
            denied_count: 0,
            avg_duration_ms: 190,
            distinct_tools: ["read_batch", "batch_search", "quick_outline", "apply_edits", "run_checks", "bash", "project_list"],
            distinct_principals: ["hub:embedded:gemini", "tunnel:chatgpt", "hub:embedded:muse"],
            distinct_hosts: ["macbook-pro", "arm-free-1", "linux-dev", "win-box"],
            distinct_clients: [
                "Gemini Web · tangxingpeng0225@gmail.com 1.0.0",
                "openai-mcp 1.0.0",
                "muse-custom-connector 1",
            ],
            total_tokens: 13_860_000
        )

        let messages: [DotMessageRecord] = (0..<40).map { i in
            DotMessageRecord(
                seq: i + 1,
                message_id: "msg_\(i + 1)",
                direction: i % 2 == 0 ? "inbound" : "outbound",
                channel: ["code", "ops", "general"][i % 3],
                task_id: "task_\(i / 4 + 1)",
                target: "planner",
                sender: i % 2 == 0 ? "dot:reviewer" : "codebridge_app",
                status: "completed",
                summary: "Task update #\(i + 1): inspected internal/daemon/fasttools.go and verified all checks passed.",
                created_ms: Int64(1_797_800_000_000 + i * 15_000),
                created_at: serverTime
            )
        }
        let dotVM = DotMessagesViewModel(
            fetchMessages: { _, _, _, _, _ in
                DotMessagesResponse(messages: messages, latest_seq: messages.count)
            },
            fetchSubscriptions: { _ in
                DotSubscriptionsResponse(subscriptions: [
                    DotSubscriptionRecord(id: "sub_1", arguments: ["channel": .string("code"), "target": .string("reviewer")], callback_url: "https://cb.edynasty.asia/hook", expired: false),
                    DotSubscriptionRecord(id: "sub_2", arguments: ["channel": .string("ops"), "target": .string("planner")], callback_url: "https://cb.edynasty.asia/hook", expired: false),
                ])
            }
        )
        let recordsVM = RecordsViewModel(
            fetchToolCalls: { _, _ in
                RuntimeToolCallsPage(
                    server_time: serverTime,
                    calls: all100,
                    stats: stats,
                    has_more: true,
                    next_cursor: all100.last?.id ?? 0,
                    latest_id: all100.first?.id ?? 0
                )
            },
            dotViewModel: dotVM
        )

        let localHost = EmbeddedHubPeerHost(
            hostID: "macbook-pro",
            name: "MacBook Pro",
            reportedName: "MacBook-Pro.local",
            note: "Local",
            os: "darwin",
            arch: "arm64",
            online: true,
            isLocal: true,
            isDefault: true,
            toolCount: 28
        )
        let peers = [
            EmbeddedHubPeerHost(hostID: "arm-free-1", name: "OCI ARM", reportedName: "arm-free-1", note: "Hub", os: "linux", arch: "arm64", online: true, isLocal: false, toolCount: 22),
            EmbeddedHubPeerHost(hostID: "linux-dev", name: "Linux Dev", reportedName: "linux-dev", note: "105", os: "linux", arch: "amd64", online: true, isLocal: false, toolCount: 19),
            EmbeddedHubPeerHost(hostID: "win-box", name: "Win Box", reportedName: "win-box", note: "108", os: "windows", arch: "amd64", online: false, isLocal: false, toolCount: 14),
        ]
        let embeddedStatus = EmbeddedHubStatusResult(
            enabled: true,
            running: true,
            listenAddr: "127.0.0.1:8090",
            effectiveAddr: "127.0.0.1:8090",
            publicURL: "https://cb.edynasty.asia",
            authMode: "oauth",
            acceptPeers: true,
            stateless: true,
            allowComputer: true,
            localHubID: "emb_demo",
            principalID: "hub:emb_demo",
            hostID: "macbook-pro",
            activeSessions: 4,
            connectedClients: [
                ConnectedMCPClient(sessionID: "s1", sessionCount: 2, clientName: "Gemini Web", clientVersion: "1.0.0", scopeChannel: "remote_ai", authKind: "oauth", oauthClientID: "oauth_gemini_1", lastActiveAt: serverTime, requestCount: 120),
                ConnectedMCPClient(sessionID: "s2", sessionCount: 1, clientName: "Muse", clientVersion: "1.0", scopeChannel: "remote_ai", authKind: "oauth", oauthClientID: "oauth_muse_1", lastActiveAt: serverTime, requestCount: 34),
            ],
            localHost: localHost,
            peers: peers,
            hasLocalToken: true,
            localTokenID: "tok_local",
            hasRemoteToken: true,
            remoteTokenCount: 1,
            activeTokenCount: 2,
            oauthEnabled: true,
            oauthIssuer: "https://cb.edynasty.asia",
            oauthUsername: "owner",
            oauthHasPassword: true,
            oauthClients: [
                OAuthPublicClient(clientID: "oauth_gemini_1", name: "Gemini Web", note: "main@gmail.com", kind: "dcr", authorized: true, createdAt: serverTime),
                OAuthPublicClient(clientID: "oauth_gemini_2", name: "Gemini Web", note: "work@gmail.com", kind: "dcr", authorized: true, createdAt: serverTime),
                OAuthPublicClient(clientID: "oauth_muse_1", name: "Muse", note: "iPad", kind: "dcr", authorized: true, createdAt: serverTime),
            ],
            source: "config"
        )
        let projects: [ProjectRecord] = (0..<8).map { i in
            ProjectRecord(
                project_id: "prj_\(String(format: "%06d", i + 1))",
                name: ["codebridge", "LumenCortex", "njphzh-workpackage-app", "openviking", "paseo", "gateway-api", "docs-site", "infra-tools"][i],
                status: "active",
                roots: [ProjectRootRecord(path: "/Users/tangxingpeng/IdeaProjects/me/proj_\(i + 1)", writable: true, available: true)],
                updated_at: serverTime,
                host_id: i < 5 ? "macbook-pro" : "arm-free-1"
            )
        }
        let sessions: [ProjectSessionRecord] = (0..<4).map { i in
            ProjectSessionRecord(
                session_id: "sess_\(i + 1)",
                project_id: "prj_000001",
                title: "Session #\(i + 1)",
                caller_class: "remote_ai",
                status: "active",
                updated_at: serverTime,
                host_id: "macbook-pro"
            )
        }
        let filesJSON = Data(#"{"grants":[{"grant_id":"nfg_1","caller_class":"remote_ai","principal_id":"remote:all","principal_label":"All Remote AI Endpoints","roots":["/"],"actions":["read","list","write","edit"],"broad":true,"created_at":"2026-12-20T00:00:00Z"}]}"#.utf8)
        let shellJSON = Data(#"{"scope":"macos_user_identity","grants":[{"grant_id":"nsg_1","caller_class":"remote_ai","principal_id":"remote:all","principal_label":"All Remote AI Endpoints","scope":"macos_user_identity","created_at":"2026-12-20T00:00:00Z"}]}"#.utf8)
        let computerJSON = Data(#"{"generation":1,"grants":[{"grant_id":"ncg_1","caller_class":"remote_ai","principal_id":"remote:all","principal_label":"All Remote AI Endpoints","can_observe":true,"can_input":true,"displays":["all"],"app_selectors":["*"],"created_at":"2026-12-20T00:00:00Z"}]}"#.utf8)
        let principalsJSON = Data(#"[{"caller_class":"remote_ai","principal_id":"remote:all","label":"All Remote AI Endpoints","kind":"shared","active":true},{"caller_class":"remote_ai","principal_id":"hub:emb_demo","label":"Embedded Hub","kind":"hub","active":true}]"#.utf8)
        let decodedFiles = try JSONDecoder().decode(NativeFileTrustStatus.self, from: filesJSON)
        let decodedShell = try JSONDecoder().decode(NativeShellTrustStatus.self, from: shellJSON)
        let decodedComputer = try JSONDecoder().decode(NativeComputerTrustStatus.self, from: computerJSON)
        let decodedPrincipals = try JSONDecoder().decode([PrincipalInfo].self, from: principalsJSON)

        let suiteName = "com.codebridge.perf.switch.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let prefs = DesktopPreferences(defaults: defaults)
        prefs.onboardingDismissed = true

        let vm = DesktopWorkspaceViewModel(
            recordsViewModel: recordsVM,
            preferences: prefs,
            loadOverview: {
                DaemonOverviewSnapshot(
                    connected: true,
                    storeWired: true,
                    schemaVersion: 14,
                    daemonTCCSafe: true,
                    tunnelState: "running",
                    tunnelConfigured: true,
                    daemonBinaryInstalled: true,
                    updatedAt: Date()
                )
            },
            loadPrincipalsAction: { decodedPrincipals },
            loadFilesStatusForPrincipal: { _, _ in decodedFiles },
            loadShellStatusForPrincipal: { _, _ in decodedShell },
            loadComputerStatusForPrincipal: { _, _ in decodedComputer },
            loadProjectsForHostAction: { _ in projects },
            loadProjectSessionsForHostAction: { _, _ in sessions },
            loadTunnelStatus: { DaemonClient.TunnelOutcome(status: nil, error: nil) },
            loadHubStatus: {
                DaemonClient.HubLinkOutcome(
                    status: HubLinkStatusResult(
                        configured: true,
                        connected: true,
                        state: "connected",
                        hubURL: "wss://cb.edynasty.asia/hub/v1/connect",
                        hubID: "emb_demo",
                        principalID: "hub:emb_demo",
                        hostID: "macbook-pro",
                        hostName: "MacBook Pro"
                    ),
                    error: nil
                )
            },
            loadEmbeddedHubStatus: { DaemonClient.EmbeddedHubOutcome(status: embeddedStatus, error: nil) },
            loadCloudflareTunnelStatus: {
                DaemonClient.CloudflareTunnelOutcome(
                    status: CloudflareTunnelStatusResult(
                        enabled: true,
                        mode: "named",
                        state: "running",
                        binary_found: true,
                        public_url: "https://cb.edynasty.asia",
                        effective_url: "https://cb.edynasty.asia"
                    ),
                    error: nil
                )
            }
        )
        // Track how many backend refreshes get fired across menu switches.
        var ipcRefreshCount = 0
        vm.observePrivacyOverride = {
            ipcRefreshCount += 1
            return MacOSPrivacyPosture(screenRecording: true, accessibility: true, inputMonitoring: true)
        }

        let win = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 1280, height: 800),
            styleMask: [.titled, .resizable, .closable],
            backing: .buffered,
            defer: false
        )
        win.isReleasedWhenClosed = false
        win.contentView = NSHostingView(rootView: DesktopWorkspaceView(viewModel: vm))
        win.orderBack(nil)
        win.layoutIfNeeded()
        win.displayIfNeeded()
        vm.windowDidAppear()
        RunLoop.main.run(until: Date().addingTimeInterval(0.35))
        win.layoutIfNeeded()
        win.displayIfNeeded()

        let rounds = Int(ProcessInfo.processInfo.environment["CODEBRIDGE_SWITCH_ROUNDS"] ?? "6") ?? 6
        let order: [DesktopSection] = [.overview, .activity, .messages, .projects, .hub, .permissions, .connections]

        let memR0 = Self.measureMemory()
        print(String(format: "[SWITCH R0 initial] phys=%.1f MB peak=%.1f MB", memR0.physMB, memR0.peakMB))
        fflush(stdout)

        var samplerProc: Process?
        let sampleOut = ProcessInfo.processInfo.environment["CODEBRIDGE_SAMPLE_OUT"] ?? ""

        var perSectionSync: [DesktopSection: [Double]] = [:]
        var roundFootprints: [Double] = [memR0.physMB]
        var roundPeaks: [Double] = [memR0.peakMB]

        for round in 1...rounds {
            if round == 3 && !sampleOut.isEmpty && samplerProc == nil {
                let p = Process()
                p.executableURL = URL(fileURLWithPath: "/usr/bin/sample")
                p.arguments = ["\(getpid())", "4", "1", "-file", sampleOut]
                try? p.run()
                samplerProc = p
            }
            var lineParts: [String] = []
            for section in order {
                let (syncMS, totalMS) = autoreleasepool { () -> (Double, Double) in
                    let t0 = CFAbsoluteTimeGetCurrent()
                    vm.selectSection(section)
                    win.layoutIfNeeded()
                    win.displayIfNeeded()
                    let syncMS = (CFAbsoluteTimeGetCurrent() - t0) * 1000.0
                    RunLoop.main.run(until: Date().addingTimeInterval(0.06))
                    win.layoutIfNeeded()
                    win.displayIfNeeded()
                    let totalMS = (CFAbsoluteTimeGetCurrent() - t0) * 1000.0 - 60.0
                    return (syncMS, totalMS)
                }
                perSectionSync[section, default: []].append(syncMS)
                if round == 1 {
                    let sm = Self.measureMemory()
                    print(String(format: "  [R1 after %-11s] sync=%5.1fms phys=%5.1f MB peak=%5.1f MB", (section.rawValue as NSString).utf8String!, syncMS, sm.physMB, sm.peakMB))
                    fflush(stdout)
                    if ProcessInfo.processInfo.environment["CODEBRIDGE_DUMP_R1_SECTIONS"] == "1" {
                        let fp = Process()
                        fp.executableURL = URL(fileURLWithPath: "/usr/bin/footprint")
                        fp.arguments = ["-p", "\(getpid())"]
                        let pipe = Pipe()
                        fp.standardOutput = pipe
                        try? fp.run()
                        let data = pipe.fileHandleForReading.readDataToEndOfFile()
                        fp.waitUntilExit()
                        if let text = String(data: data, encoding: .utf8) {
                            let top = text.split(separator: "\n").filter {
                                $0.contains("Footprint:") || $0.contains("Malloc Small") || $0.contains("CoreAnimation") || $0.contains("Untagged") || $0.contains("CG ") || $0.contains("IO")
                            }.prefix(6)
                            for l in top { print("    FP[\(section.rawValue)]: \(l)") }
                            fflush(stdout)
                        }
                        if section == .activity || section == .messages {
                            let dir = "/Users/tangxingpeng/.gemini/antigravity-cli/brain/0016eb1a-6344-4f6a-9808-761dc2ae10cb/scratch"
                            let hp = Process()
                            hp.executableURL = URL(fileURLWithPath: "/usr/bin/heap")
                            hp.arguments = ["-s", "\(getpid())"]
                            let p = "\(dir)/r1_heap_\(section.rawValue).txt"
                            let out = FileManager.default.createFile(atPath: p, contents: nil) ? FileHandle(forWritingAtPath: p) : nil
                            hp.standardOutput = out
                            try? hp.run()
                            hp.waitUntilExit()
                            try? out?.close()
                        }
                    }
                }
                lineParts.append(String(format: "%@=%.1f(%.1f)", section.rawValue, syncMS, max(syncMS, totalMS)))
            }
            autoreleasepool {
                RunLoop.main.run(until: Date().addingTimeInterval(0.15))
            }
            let m = Self.measureMemory()
            roundFootprints.append(m.physMB)
            roundPeaks.append(m.peakMB)
            print(String(format: "[SWITCH R%d] %@ | phys=%.1f MB (ΔR0=%+.1f MB) peak=%.1f MB", round, lineParts.joined(separator: " "), m.physMB, m.physMB - memR0.physMB, m.peakMB))
            fflush(stdout)
            if ProcessInfo.processInfo.environment["CODEBRIDGE_DUMP_SWITCH_MEM"] == "1" && (round == 1 || round == rounds) {
                let tag = "R\(round)"
                let dir = "/Users/tangxingpeng/.gemini/antigravity-cli/brain/0016eb1a-6344-4f6a-9808-761dc2ae10cb/scratch"
                let fp = Process()
                fp.executableURL = URL(fileURLWithPath: "/usr/bin/footprint")
                fp.arguments = ["-p", "\(getpid())"]
                let fpOut = FileManager.default.createFile(atPath: "\(dir)/switch_fp_\(tag).txt", contents: nil) ? FileHandle(forWritingAtPath: "\(dir)/switch_fp_\(tag).txt") : nil
                fp.standardOutput = fpOut
                try? fp.run()
                fp.waitUntilExit()
                try? fpOut?.close()

                let hp = Process()
                hp.executableURL = URL(fileURLWithPath: "/usr/bin/heap")
                hp.arguments = ["-s", "\(getpid())"]
                let hpOut = FileManager.default.createFile(atPath: "\(dir)/switch_heap_\(tag).txt", contents: nil) ? FileHandle(forWritingAtPath: "\(dir)/switch_heap_\(tag).txt") : nil
                hp.standardOutput = hpOut
                try? hp.run()
                hp.waitUntilExit()
                try? hpOut?.close()
            }
        }

        samplerProc?.waitUntilExit()

        print("[SWITCH SUMMARY warm R2..R\(rounds) avg/max sync ms | privacyChecks=\(ipcRefreshCount)]")
        for section in order {
            let vals = perSectionSync[section] ?? []
            let cold = vals.first ?? 0
            let warm = Array(vals.dropFirst())
            let avg = warm.isEmpty ? cold : warm.reduce(0, +) / Double(warm.count)
            let mx = warm.max() ?? cold
            print(String(format: "  %-12s cold=%6.1f ms  warm_avg=%6.1f ms  warm_max=%6.1f ms", (section.rawValue as NSString).utf8String!, cold, avg, mx))
        }
        let growthR1toLast = (roundFootprints.last ?? 0) - (roundFootprints.count > 1 ? roundFootprints[1] : memR0.physMB)
        let growthR2toLast = (roundFootprints.last ?? 0) - (roundFootprints.count > 2 ? roundFootprints[2] : memR0.physMB)
        print(String(format: "  MEM curve: R0=%.1f -> R1=%.1f -> R2=%.1f -> R%d=%.1f MB (R1->R%d=%+.1f MB, R2->R%d=%+.1f MB, peak=%.1f MB)",
                     roundFootprints[0],
                     roundFootprints.count > 1 ? roundFootprints[1] : 0,
                     roundFootprints.count > 2 ? roundFootprints[2] : 0,
                     rounds,
                     roundFootprints.last ?? 0,
                     rounds, growthR1toLast,
                     rounds, growthR2toLast,
                     roundPeaks.last ?? 0))
        fflush(stdout)

        // Phase 2: Realistic 3-tab hot working-set switching (Overview <-> Activity <-> Connections)
        let hotOrder: [DesktopSection] = [.overview, .activity, .connections]
        // Warm the 3-tab working set once
        for s in hotOrder {
            autoreleasepool {
                vm.selectSection(s)
                win.layoutIfNeeded()
                win.displayIfNeeded()
                RunLoop.main.run(until: Date().addingTimeInterval(0.04))
            }
        }
        var hotSync: [DesktopSection: [Double]] = [:]
        for _ in 1...5 {
            for s in hotOrder {
                let syncMS = autoreleasepool { () -> Double in
                    let t0 = CFAbsoluteTimeGetCurrent()
                    vm.selectSection(s)
                    win.layoutIfNeeded()
                    win.displayIfNeeded()
                    let dt = (CFAbsoluteTimeGetCurrent() - t0) * 1000.0
                    RunLoop.main.run(until: Date().addingTimeInterval(0.04))
                    return dt
                }
                hotSync[s, default: []].append(syncMS)
            }
        }
        let hotMem = Self.measureMemory()
        print(String(format: "[HOT 3-TAB] phys=%.1f MB peak=%.1f MB", hotMem.physMB, hotMem.peakMB))
        for s in hotOrder {
            let vals = hotSync[s] ?? []
            let avg = vals.reduce(0, +) / Double(max(1, vals.count))
            let mx = vals.max() ?? 0
            print(String(format: "  hot %-12s avg=%5.1f ms  max=%5.1f ms", (s.rawValue as NSString).utf8String!, avg, mx))
        }

        // Phase 3: Idle trim + Window close memory reclamation
        autoreleasepool {
            NotificationCenter.default.post(name: Notification.Name("CodeBridge.DesktopSectionDeck.TrimInactive"), object: nil)
            RunLoop.main.run(until: Date().addingTimeInterval(0.20))
        }
        let afterTrimMem = Self.measureMemory()
        print(String(format: "[AFTER IDLE TRIM] phys=%.1f MB (reclaimed=%.1f MB) peak=%.1f MB", afterTrimMem.physMB, hotMem.physMB - afterTrimMem.physMB, afterTrimMem.peakMB))

        vm.windowDidClose()
        autoreleasepool {
            win.contentView = nil
            win.close()
            _ = malloc_zone_pressure_relief(nil, 0)
            RunLoop.main.run(until: Date().addingTimeInterval(0.20))
        }
        let afterCloseMem = Self.measureMemory()
        print(String(format: "[AFTER WINDOW CLOSE] phys=%.1f MB (reclaimed_total=%.1f MB) peak=%.1f MB", afterCloseMem.physMB, hotMem.physMB - afterCloseMem.physMB, afterCloseMem.peakMB))
        fflush(stdout)
    }
}
