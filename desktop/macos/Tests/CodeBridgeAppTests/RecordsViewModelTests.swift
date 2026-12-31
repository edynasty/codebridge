import AppKit
import CodeBridgeIPC
import XCTest
@testable import CodeBridgeApp

final class RecordsViewModelTests: XCTestCase {
    private static func makeSummary(
        id: Int,
        callID: String,
        toolName: String,
        status: String = "ok",
        durationMS: Int = 42
    ) -> RuntimeToolCallSummary {
        RuntimeToolCallSummary(
            id: id,
            call_id: callID,
            at: "2026-12-09T12:00:00Z",
            caller_class: "remote_ai",
            client_name: "chatgpt",
            tool_name: toolName,
            target_summary: "main.go",
            status: status,
            error_category: status == "ok" ? nil : "permission_denied",
            duration_ms: durationMS,
            args_preview: "{\"path\":\"main.go\"}",
            result_preview: status == "ok" ? "1: package main" : "denied"
        )
    }

    private static func makeDetail(from s: RuntimeToolCallSummary) -> RuntimeToolCallDetail {
        RuntimeToolCallDetail(
            id: s.id,
            call_id: s.call_id,
            at: s.at,
            caller_class: s.caller_class,
            client_name: s.client_name,
            tool_name: s.tool_name,
            target_summary: s.target_summary,
            status: s.status,
            error_category: s.error_category,
            duration_ms: s.duration_ms,
            args_preview: s.args_preview,
            result_preview: s.result_preview,
            args_json: "{\n  \"path\": \"main.go\"\n}",
            args_truncated: false,
            result_summary: "1: package main",
            result_truncated: false,
            error_message: s.status == "ok" ? nil : "denied"
        )
    }

    func testToolCategoryClassificationCoversBatchAndCoreTools() {
        XCTAssertEqual(ToolCategory.classify("read"), .read)
        XCTAssertEqual(ToolCategory.classify("read_batch"), .read)
        XCTAssertEqual(ToolCategory.classify("quick_outline"), .read)
        XCTAssertEqual(ToolCategory.classify("search"), .search)
        XCTAssertEqual(ToolCategory.classify("batch_search"), .search)
        XCTAssertEqual(ToolCategory.classify("grep"), .search)
        XCTAssertEqual(ToolCategory.classify("apply_edits"), .edit)
        XCTAssertEqual(ToolCategory.classify("edit"), .edit)
        XCTAssertEqual(ToolCategory.classify("bash"), .shell)
        XCTAssertEqual(ToolCategory.classify("run_checks"), .shell)
        XCTAssertEqual(ToolCategory.classify("browser_navigate"), .browser)
        XCTAssertEqual(ToolCategory.classify("computer_screenshot"), .desktop)
        XCTAssertEqual(ToolCategory.classify("project_list"), .project)
        XCTAssertEqual(ToolCategory.classify("agent_start"), .agent)
        XCTAssertEqual(ToolCategory.classify("health_ping"), .system)
    }

    func testRefreshLoadsCallsAutoSelectsFirstAndLoadsDetail() {
        let first = Self.makeSummary(id: 20, callID: "call-20", toolName: "read_batch", status: "ok", durationMS: 18)
        let second = Self.makeSummary(id: 19, callID: "call-19", toolName: "bash", status: "denied", durationMS: 5)
        let stats = RuntimeToolCallStats(
            total_count: 2,
            ok_count: 1,
            error_count: 0,
            approval_count: 0,
            denied_count: 1,
            avg_duration_ms: 11,
            distinct_tools: ["bash", "read_batch"]
        )

        var requestedCallIDs: [String] = []
        let detailExp = expectation(description: "first detail fetched")

        let vm = RecordsViewModel(
            fetchToolCalls: { _, beforeID in
                XCTAssertNil(beforeID)
                return RuntimeToolCallsPage(
                    server_time: "2026-12-09T12:00:05Z",
                    calls: [first, second],
                    stats: stats,
                    has_more: true,
                    next_cursor: 19
                )
            },
            fetchToolCallDetail: { callID in
                requestedCallIDs.append(callID)
                detailExp.fulfill()
                return RuntimeToolCallDetailResponse(
                    server_time: "2026-12-09T12:00:05Z",
                    call: Self.makeDetail(from: first)
                )
            },
            worker: DispatchQueue(label: "test.records.vm.1")
        )

        vm.refreshToolCalls(preserveSelection: false)
        wait(for: [detailExp], timeout: 3.0)

        let drain = expectation(description: "main queue updated")
        DispatchQueue.main.async { drain.fulfill() }
        wait(for: [drain], timeout: 2.0)

        XCTAssertEqual(vm.calls.map(\.call_id), ["call-20", "call-19"])
        XCTAssertEqual(vm.stats.total_count, 2)
        XCTAssertEqual(vm.stats.denied_count, 1)
        XCTAssertTrue(vm.callsHasMore)
        XCTAssertEqual(vm.callsNextCursor, 19)
        XCTAssertEqual(vm.selectedCallID, "call-20")
        XCTAssertEqual(vm.selectedCallDetail?.call_id, "call-20")
        XCTAssertEqual(requestedCallIDs, ["call-20"])
        XCTAssertNil(vm.callsError)
    }

    func testPaginationPassesCursorAndDeduplicates() {
        let page1Item = Self.makeSummary(id: 10, callID: "call-10", toolName: "batch_search")
        let page2Item = Self.makeSummary(id: 9, callID: "call-9", toolName: "apply_edits")

        var observedCursors: [Int?] = []
        let page1Done = expectation(description: "page 1 done")
        let page2Done = expectation(description: "page 2 done")

        let vm = RecordsViewModel(
            fetchToolCalls: { _, beforeID in
                observedCursors.append(beforeID)
                if beforeID == nil {
                    defer { DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { page1Done.fulfill() } }
                    return RuntimeToolCallsPage(
                        server_time: "2026-12-09T12:00:05Z",
                        calls: [page1Item],
                        stats: RuntimeToolCallStats(total_count: 2, ok_count: 2),
                        has_more: true,
                        next_cursor: 10
                    )
                }
                defer { DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { page2Done.fulfill() } }
                return RuntimeToolCallsPage(
                    server_time: "2026-12-09T12:00:06Z",
                    calls: [page1Item, page2Item], // intentional duplicate page1Item
                    stats: RuntimeToolCallStats(total_count: 2, ok_count: 2),
                    has_more: false,
                    next_cursor: 0
                )
            },
            fetchToolCallDetail: { _ in
                RuntimeToolCallDetailResponse(
                    server_time: "2026-12-09T12:00:05Z",
                    call: Self.makeDetail(from: page1Item)
                )
            },
            worker: DispatchQueue(label: "test.records.vm.2")
        )

        vm.refreshToolCalls(preserveSelection: false)
        wait(for: [page1Done], timeout: 3.0)
        vm.loadMoreToolCalls()
        wait(for: [page2Done], timeout: 3.0)

        XCTAssertEqual(observedCursors, [nil, 10])
        XCTAssertEqual(vm.calls.map(\.call_id), ["call-10", "call-9"])
        XCTAssertFalse(vm.callsHasMore)
    }

    func testFiltersBuildRequestAndResetCleanly() {
        var lastFilter: RuntimeToolCallsFilter?
        let exp = expectation(description: "filtered load")

        let vm = RecordsViewModel(
            fetchToolCalls: { filter, _ in
                lastFilter = filter
                exp.fulfill()
                return RuntimeToolCallsPage(
                    server_time: "2026-12-09T12:00:05Z",
                    calls: [],
                    stats: RuntimeToolCallStats(),
                    has_more: false,
                    next_cursor: 0
                )
            },
            fetchToolCallDetail: { _ in
                throw NSError(domain: "test", code: 1)
            },
            worker: DispatchQueue(label: "test.records.vm.3")
        )

        vm.searchQuery = "  main.go  "
        vm.selectedToolFilter = "read_batch"
        vm.selectedStatusFilter = "error"
        vm.selectedCallerFilter = "remote_ai"
        XCTAssertTrue(vm.hasActiveCallFilters)
        vm.refreshToolCalls(preserveSelection: false)
        wait(for: [exp], timeout: 2.0)

        XCTAssertEqual(lastFilter?.query, "main.go")
        XCTAssertEqual(lastFilter?.toolName, "read_batch")
        XCTAssertEqual(lastFilter?.status, "error")
        XCTAssertEqual(lastFilter?.callerClass, "remote_ai")
    }

    func testRecordsWindowControllerInitializesWithSwiftUIHostAndLocalizations() {
        let controller = RecordsWindowController(
            viewModel: RecordsViewModel(
                fetchToolCalls: { _, _ in
                    RuntimeToolCallsPage(
                        server_time: "2026-12-09T12:00:05Z",
                        calls: [],
                        stats: RuntimeToolCallStats(),
                        has_more: false,
                        next_cursor: 0
                    )
                },
                fetchToolCallDetail: { _ in throw NSError(domain: "test", code: 1) },
                fetchRuns: { _, _ in throw NSError(domain: "test", code: 1) },
                fetchRunInspect: { _, _ in throw NSError(domain: "test", code: 1) }
            )
        )
        XCTAssertEqual(controller.window?.accessibilityIdentifier(), "records.window")
        XCTAssertNotNil(controller.window?.contentViewController)
        XCTAssertEqual(L10n.text("records.tab.tool_calls", fallback: "", language: "en"), "LLM Tool Calls")
        XCTAssertEqual(L10n.text("records.tab.tool_calls", fallback: "", language: "zh-Hans"), "LLM 调用明细")
        XCTAssertEqual(L10n.text("records.sidebar.sessions", fallback: "", language: "en"), "Agent Sessions")
        XCTAssertEqual(L10n.text("records.sidebar.sessions", fallback: "", language: "zh-Hans"), "Agent 会话")
        XCTAssertEqual(L10n.text("records.verb.run_checks", fallback: "", language: "zh-Hans"), "运行检查")
        XCTAssertEqual(L10n.text("menu.history", fallback: "", language: "zh-Hans"), "运行记录与调用明细…")
    }

    func testSessionAndTurnGroupingAndWorkspaceInference() {
        let c1 = RuntimeToolCallSummary(
            id: 1,
            call_id: "c1",
            at: "2026-12-09T12:00:00Z",
            caller_class: "remote_ai",
            client_name: "openai-mcp 1.0.0",
            tool_name: "read_batch",
            target_summary: "2 files: go.mod, runtime/approvals.go",
            status: "ok",
            error_category: nil,
            duration_ms: 5,
            args_preview: "{\"cwd\":\"/Users/alice/IdeaProjects/me/LumenCortex/LumenCortex-Core\"}",
            result_preview: "ok"
        )
        let c2 = RuntimeToolCallSummary(
            id: 2,
            call_id: "c2",
            at: "2026-12-09T12:00:15Z",
            caller_class: "remote_ai",
            client_name: "openai-mcp 1.0.0",
            tool_name: "run_checks",
            target_summary: "2 checks",
            status: "error",
            error_category: "exec_error",
            duration_ms: 410,
            args_preview: "{\"cwd\":\"/Users/alice/IdeaProjects/me/LumenCortex/LumenCortex-Core\"}",
            result_preview: "[FAIL] go test"
        )
        let c3 = RuntimeToolCallSummary(
            id: 3,
            call_id: "c3",
            at: "2026-12-09T12:02:00Z",
            caller_class: "remote_ai",
            client_name: "openai-mcp 1.0.0",
            tool_name: "apply_edits",
            target_summary: "1 files: go.mod",
            status: "ok",
            error_category: nil,
            duration_ms: 12,
            args_preview: "{\"cwd\":\"/Users/alice/IdeaProjects/me/LumenCortex/LumenCortex-Core\"}",
            result_preview: "applied"
        )
        // New session (>10 min gap) on another repo
        let c4 = RuntimeToolCallSummary(
            id: 4,
            call_id: "c4",
            at: "2026-12-09T12:25:00Z",
            caller_class: "remote_ai",
            client_name: "openai-mcp 1.0.0",
            tool_name: "read",
            target_summary: "/Users/alice/IdeaProjects/me/codebridge/README.md",
            status: "ok",
            error_category: nil,
            duration_ms: 3,
            args_preview: "{\"path\":\"/Users/alice/IdeaProjects/me/codebridge/README.md\"}",
            result_preview: "# CodeBridge"
        )

        let sessions = RecordsViewModel.groupIntoSessions([c4, c3, c2, c1])
        XCTAssertEqual(sessions.count, 2)
        // Newest session first in sidebar
        XCTAssertEqual(sessions[0].title, "codebridge")
        XCTAssertEqual(sessions[0].calls.map(\.call_id), ["c4"])
        XCTAssertEqual(sessions[1].title, "LumenCortex-Core")
        XCTAssertEqual(sessions[1].calls.map(\.call_id), ["c1", "c2", "c3"])
        XCTAssertEqual(sessions[1].errorCount, 1)
        XCTAssertEqual(sessions[1].totalDurationMS, 427)

        // Turn grouping inside LumenCortex-Core session: c1+c2 within 15s -> Turn 1; c3 after 105s -> Turn 2
        let turnsAsc = RecordsViewModel.groupIntoTurns(sessions[1].calls, chronological: true)
        XCTAssertEqual(turnsAsc.count, 2)
        XCTAssertEqual(turnsAsc[0].calls.map(\.call_id), ["c1", "c2"])
        XCTAssertEqual(turnsAsc[1].calls.map(\.call_id), ["c3"])

        let turnsDesc = RecordsViewModel.groupIntoTurns(sessions[1].calls, chronological: false)
        XCTAssertEqual(turnsDesc.count, 2)
        XCTAssertEqual(turnsDesc[0].calls.map(\.call_id), ["c3"])
        XCTAssertEqual(turnsDesc[1].calls.map(\.call_id), ["c2", "c1"])
    }

    func testToggleCallExpandedLoadsAndCachesDetail() {
        let first = Self.makeSummary(id: 1, callID: "call-1", toolName: "bash")
        let second = Self.makeSummary(id: 2, callID: "call-2", toolName: "read_batch")
        var fetchedIDs: [String] = []
        let secondLoaded = expectation(description: "call-2 detail loaded")

        let vm = RecordsViewModel(
            fetchToolCalls: { _, _ in
                RuntimeToolCallsPage(
                    server_time: "2026-12-09T12:00:05Z",
                    calls: [second, first],
                    stats: RuntimeToolCallStats(total_count: 2, ok_count: 2),
                    has_more: false,
                    next_cursor: 0
                )
            },
            fetchToolCallDetail: { callID in
                fetchedIDs.append(callID)
                if callID == "call-1" {
                    secondLoaded.fulfill()
                }
                return RuntimeToolCallDetailResponse(
                    server_time: "2026-12-09T12:00:05Z",
                    call: Self.makeDetail(from: callID == "call-1" ? first : second)
                )
            },
            worker: DispatchQueue(label: "test.records.vm.expand")
        )

        vm.toggleCallExpanded("call-1")
        wait(for: [secondLoaded], timeout: 2.0)

        let drain = expectation(description: "main queue updated")
        DispatchQueue.main.async { drain.fulfill() }
        wait(for: [drain], timeout: 2.0)

        XCTAssertTrue(vm.expandedCallIDs.contains("call-1"))
        XCTAssertEqual(vm.detailsByID["call-1"]?.call_id, "call-1")

        // Collapse and re-expand should reuse cached detail without another IPC call
        vm.toggleCallExpanded("call-1")
        XCTAssertFalse(vm.expandedCallIDs.contains("call-1"))
        vm.toggleCallExpanded("call-1")
        XCTAssertTrue(vm.expandedCallIDs.contains("call-1"))
        XCTAssertEqual(fetchedIDs, ["call-1"])
    }

    func testExtractPrimaryCommandHandlesBashRunChecksAndVerify() {
        let bash = RecordsViewModel.extractPrimaryCommand(from: #"{"command":"go test ./...","cwd":"/tmp/repo"}"#)
        XCTAssertEqual(bash.command, "go test ./...")
        XCTAssertEqual(bash.cwd, "/tmp/repo")

        let checks = RecordsViewModel.extractPrimaryCommand(
            from: #"{"cwd":"/tmp/repo","commands":[{"name":"unit","command":"go test ./..."},{"name":"vet","command":"go vet ./..."}]}"#
        )
        XCTAssertEqual(checks.command, "[unit] go test ./...\n[vet] go vet ./...")
        XCTAssertEqual(checks.cwd, "/tmp/repo")

        let edits = RecordsViewModel.extractPrimaryCommand(
            from: #"{"cwd":"/tmp/repo","verify":"swift test"}"#
        )
        XCTAssertEqual(edits.command, "verify: swift test")
        XCTAssertEqual(edits.cwd, "/tmp/repo")
    }

    func testTokenTelemetryWireBackwardCompatibilityAndFormatting() throws {
        // Legacy v12 payload omitting all new token telemetry fields must decode cleanly.
        let legacyJSON = #"""
        {
          "runtime_view_version": 1,
          "server_time": "2026-12-12T08:00:00Z",
          "calls": [
            {
              "id": 1,
              "call_id": "call_legacy",
              "at": "2026-12-12T07:59:00Z",
              "caller_class": "remote_ai",
              "tool_name": "read",
              "status": "ok",
              "duration_ms": 12
            }
          ],
          "stats": {
            "total_count": 1,
            "ok_count": 1,
            "error_count": 0,
            "approval_count": 0,
            "denied_count": 0,
            "avg_duration_ms": 12,
            "distinct_tools": ["read"]
          },
          "has_more": false,
          "next_cursor": 0
        }
        """#
        let legacy = try JSONDecoder().decode(RuntimeToolCallsPage.self, from: Data(legacyJSON.utf8))
        try legacy.validate()
        XCTAssertEqual(legacy.calls[0].est_total_tokens, 0)
        XCTAssertEqual(legacy.stats.total_tokens, 0)
        XCTAssertTrue(legacy.stats.tool_breakdown.isEmpty)
        XCTAssertTrue(legacy.stats.recent_series.isEmpty)

        // Full v13 payload with token breakdown and recent trend series.
        let v13JSON = #"""
        {
          "runtime_view_version": 1,
          "server_time": "2026-12-12T08:00:00Z",
          "calls": [
            {
              "id": 2,
              "call_id": "call_v13",
              "at": "2026-12-12T07:59:30Z",
              "caller_class": "remote_ai",
              "tool_name": "read_batch",
              "status": "ok",
              "duration_ms": 48,
              "args_bytes": 120,
              "result_bytes": 12000,
              "est_args_tokens": 36,
              "est_result_tokens": 3100
            }
          ],
          "stats": {
            "total_count": 10,
            "ok_count": 9,
            "error_count": 1,
            "approval_count": 0,
            "denied_count": 0,
            "avg_duration_ms": 150,
            "distinct_tools": ["read_batch", "bash"],
            "total_args_bytes": 2048,
            "total_result_bytes": 262144,
            "total_args_tokens": 600,
            "total_result_tokens": 64400,
            "total_tokens": 65000,
            "avg_tokens_per_call": 6500,
            "peak_call_tokens": 18200,
            "last_call_tokens": 3136,
            "truncated_result_count": 2,
            "tool_breakdown": [
              {
                "tool_name": "read_batch",
                "call_count": 6,
                "args_tokens": 400,
                "result_tokens": 50000,
                "total_tokens": 50400,
                "avg_duration_ms": 60,
                "error_count": 0
              }
            ],
            "recent_series": [
              {
                "call_id": "call_v13",
                "tool_name": "read_batch",
                "at": "2026-12-12T07:59:30Z",
                "args_tokens": 36,
                "result_tokens": 3100,
                "total_tokens": 3136,
                "duration_ms": 48,
                "status": "ok"
              }
            ]
          },
          "has_more": false,
          "next_cursor": 0
        }
        """#
        let page = try JSONDecoder().decode(RuntimeToolCallsPage.self, from: Data(v13JSON.utf8))
        try page.validate()
        XCTAssertEqual(page.calls[0].est_total_tokens, 3136)
        XCTAssertEqual(page.stats.total_tokens, 65000)
        XCTAssertEqual(page.stats.peak_call_tokens, 18200)
        XCTAssertEqual(page.stats.truncated_result_count, 2)
        XCTAssertEqual(page.stats.tool_breakdown.first?.tool_name, "read_batch")
        XCTAssertEqual(page.stats.recent_series.first?.total_tokens, 3136)

        XCTAssertEqual(TokenFormat.tokens(850), "850")
        XCTAssertEqual(TokenFormat.tokens(1_250), "1.25K")
        XCTAssertEqual(TokenFormat.tokens(65_000), "65.0K")
        XCTAssertEqual(TokenFormat.tokens(4_620_000), "4.62M")
        XCTAssertEqual(TokenFormat.bytes(512), "512 B")
        XCTAssertEqual(TokenFormat.bytes(2_048), "2.0 KB")
        XCTAssertEqual(TokenFormat.successRate(page.stats), "90.0%")
    }

    func testSessionAndTurnTokenAggregationAndTelemetryLocalizations() {
        let c1 = RuntimeToolCallSummary(
            id: 1, call_id: "c1", at: "2026-12-12T08:00:00Z",
            caller_class: "remote_ai", tool_name: "read_batch", status: "ok", duration_ms: 20,
            args_preview: "{\"cwd\":\"/Users/alice/IdeaProjects/me/codebridge\"}",
            args_bytes: 100, result_bytes: 4000, est_args_tokens: 30, est_result_tokens: 1000
        )
        let c2 = RuntimeToolCallSummary(
            id: 2, call_id: "c2", at: "2026-12-12T08:00:10Z",
            caller_class: "remote_ai", tool_name: "apply_edits", status: "ok", duration_ms: 15,
            args_preview: "{\"cwd\":\"/Users/alice/IdeaProjects/me/codebridge\"}",
            args_bytes: 200, result_bytes: 800, est_args_tokens: 70, est_result_tokens: 200
        )
        let sessions = RecordsViewModel.groupIntoSessions([c1, c2])
        XCTAssertEqual(sessions.count, 1)
        XCTAssertEqual(sessions[0].totalArgsTokens, 100)
        XCTAssertEqual(sessions[0].totalResultTokens, 1200)
        XCTAssertEqual(sessions[0].totalTokens, 1300)

        let turns = RecordsViewModel.groupIntoTurns([c1, c2], chronological: true)
        XCTAssertEqual(turns.count, 1)
        XCTAssertEqual(turns[0].totalTokens, 1300)

        XCTAssertEqual(L10n.text("telemetry.menu.header", fallback: "", language: "zh-Hans"), "MCP 负载估算")
        XCTAssertEqual(L10n.text("telemetry.menu.header", fallback: "", language: "en"), "MCP Payload")
        XCTAssertEqual(L10n.text("records.telemetry.button", fallback: "", language: "zh-Hans"), "Token 统计")
    }

    func testLivePollingSendsIfChangedAfterIDAndSkipsUnchangedRebuild() {
        let c1 = Self.makeSummary(id: 50, callID: "call-50", toolName: "read_batch", status: "ok", durationMS: 12)
        let c2 = Self.makeSummary(id: 49, callID: "call-49", toolName: "apply_edits", status: "ok", durationMS: 18)
        let stats = RuntimeToolCallStats(total_count: 2, ok_count: 2, distinct_tools: ["apply_edits", "read_batch"])

        var seenFilters: [RuntimeToolCallsFilter] = []
        let firstExp = expectation(description: "initial load")
        let idleExp = expectation(description: "idle poll")
        let moreExp = expectation(description: "load more")

        let vm = RecordsViewModel(
            fetchToolCalls: { filter, beforeID in
                seenFilters.append(filter)
                if beforeID != nil {
                    defer { moreExp.fulfill() }
                    return RuntimeToolCallsPage(
                        server_time: "2026-12-12T08:00:10Z",
                        calls: [Self.makeSummary(id: 48, callID: "call-48", toolName: "grep")],
                        stats: RuntimeToolCallStats(),
                        has_more: false,
                        next_cursor: 0,
                        latest_id: 50
                    )
                }
                if filter.ifChangedAfterID == 50 {
                    defer { idleExp.fulfill() }
                    return RuntimeToolCallsPage(
                        server_time: "2026-12-12T08:00:05Z",
                        calls: [],
                        stats: RuntimeToolCallStats(),
                        has_more: false,
                        next_cursor: 0,
                        latest_id: 50,
                        unchanged: true
                    )
                }
                defer { firstExp.fulfill() }
                return RuntimeToolCallsPage(
                    server_time: "2026-12-12T08:00:00Z",
                    calls: [c1, c2],
                    stats: stats,
                    has_more: true,
                    next_cursor: 49,
                    latest_id: 50
                )
            },
            fetchToolCallDetail: { callID in
                RuntimeToolCallDetailResponse(
                    server_time: "2026-12-12T08:00:00Z",
                    call: Self.makeDetail(from: c1)
                )
            },
            worker: DispatchQueue(label: "test.records.vm.poll")
        )

        vm.refreshToolCalls(preserveSelection: false)
        wait(for: [firstExp], timeout: 3.0)
        let drain1 = expectation(description: "drain1")
        DispatchQueue.main.async { drain1.fulfill() }
        wait(for: [drain1], timeout: 2.0)

        vm.refreshToolCalls(preserveSelection: true, onlyIfChanged: true)
        wait(for: [idleExp], timeout: 3.0)
        let drain2 = expectation(description: "drain2")
        DispatchQueue.main.async { drain2.fulfill() }
        wait(for: [drain2], timeout: 2.0)

        XCTAssertEqual(seenFilters.count, 2)
        XCTAssertNil(seenFilters[0].ifChangedAfterID)
        XCTAssertEqual(seenFilters[1].ifChangedAfterID, 50)
        XCTAssertEqual(vm.calls.map(\.call_id), ["call-50", "call-49"])
        XCTAssertEqual(vm.stats.total_count, 2)
        XCTAssertEqual(vm.callsServerTime, "2026-12-12T08:00:05Z")

        vm.loadMoreToolCalls()
        wait(for: [moreExp], timeout: 3.0)
        let drain3 = expectation(description: "drain3")
        DispatchQueue.main.async { drain3.fulfill() }
        wait(for: [drain3], timeout: 2.0)

        XCTAssertEqual(seenFilters.count, 3)
        XCTAssertTrue(seenFilters[2].skipStats)
        XCTAssertEqual(vm.calls.map(\.call_id), ["call-50", "call-49", "call-48"])
        // Existing stats must be preserved when pagination skips stats.
        XCTAssertEqual(vm.stats.total_count, 2)
    }

    func testDetailCacheEvictsOldestEntriesByLRU() {
        let items = (1...5).map { i in
            Self.makeSummary(id: i, callID: "call-\(i)", toolName: "read")
        }
        var currentExp: XCTestExpectation?
        let vm = RecordsViewModel(
            fetchToolCalls: { _, _ in
                RuntimeToolCallsPage(server_time: "2026-12-12T08:00:00Z", calls: items)
            },
            fetchToolCallDetail: { callID in
                let match = items.first(where: { $0.call_id == callID })!
                defer { currentExp?.fulfill() }
                return RuntimeToolCallDetailResponse(
                    server_time: "2026-12-12T08:00:00Z",
                    call: Self.makeDetail(from: match)
                )
            },
            worker: DispatchQueue(label: "test.records.vm.lru"),
            maxCachedDetails: 3
        )

        func loadAndDrain(_ id: String) {
            let fetched = expectation(description: "fetch \(id)")
            currentExp = fetched
            vm.selectToolCall(id)
            wait(for: [fetched], timeout: 3.0)
            currentExp = nil
            let drain = expectation(description: "drain \(id)")
            DispatchQueue.main.async { drain.fulfill() }
            wait(for: [drain], timeout: 2.0)
        }

        loadAndDrain("call-1")
        loadAndDrain("call-2")
        loadAndDrain("call-3")
        // Touch call-1 from cache so call-2 becomes LRU.
        vm.selectToolCall("call-1")
        loadAndDrain("call-4")
        loadAndDrain("call-5")

        XCTAssertEqual(vm.detailsByID.count, 3)
        XCTAssertNil(vm.detailsByID["call-2"])
        XCTAssertNil(vm.detailsByID["call-3"])
        XCTAssertNotNil(vm.detailsByID["call-1"])
        XCTAssertNotNil(vm.detailsByID["call-4"])
        XCTAssertNotNil(vm.detailsByID["call-5"])
    }

    func testCachedVisibleTurnsStatsAndDateCachingStayConsistent() {
        let c1 = Self.makeSummary(id: 1, callID: "call-1", toolName: "read", status: "ok", durationMS: 20)
        let c2 = Self.makeSummary(id: 2, callID: "call-2", toolName: "bash", status: "error", durationMS: 80)
        let loaded = expectation(description: "loaded")
        let vm = RecordsViewModel(
            fetchToolCalls: { _, _ in
                defer { loaded.fulfill() }
                return RuntimeToolCallsPage(server_time: "2026-12-17T06:00:15Z", calls: [c2, c1])
            },
            fetchToolCallDetail: { callID in
                let match = callID == "call-1" ? c1 : c2
                return RuntimeToolCallDetailResponse(server_time: "2026-12-17T06:00:15Z", call: Self.makeDetail(from: match))
            },
            worker: DispatchQueue(label: "test.records.vm.cached")
        )

        vm.refreshToolCalls(preserveSelection: false)
        wait(for: [loaded], timeout: 3.0)
        let drain = expectation(description: "drain")
        DispatchQueue.main.async { drain.fulfill() }
        wait(for: [drain], timeout: 2.0)

        XCTAssertEqual(vm.cachedVisibleStats.total, 2)
        XCTAssertEqual(vm.cachedVisibleStats.okCount, 1)
        XCTAssertEqual(vm.cachedVisibleStats.issueCount, 1)
        XCTAssertEqual(vm.cachedVisibleStats.avgDurationMS, 50)
        XCTAssertEqual(vm.cachedVisibleTurns.first?.calls.map { $0.call_id }, ["call-1", "call-2"])

        vm.chronologicalOrder = false
        XCTAssertEqual(vm.cachedVisibleTurns.first?.calls.map { $0.call_id }, ["call-2", "call-1"])

        // Verify cached date parsing and relative time formatting return stable values.
        let d1 = ApprovalDisplay.date("2026-12-17T06:00:00Z")
        let d2 = ApprovalDisplay.date("2026-12-17T06:00:00Z")
        XCTAssertNotNil(d1)
        XCTAssertEqual(d1, d2)
        XCTAssertFalse(L10n.relativeTime(from: "2026-12-17T06:00:00Z").isEmpty)
    }

    func testResolveCallerDisplayDistinguishesMuseGeminiChatGPTAndLegacyHub() {
        let muse = RecordsViewModel.resolveCallerDisplay(callerClass: "remote_ai", clientName: "Muse (meta-agent) 1.0", principalID: "hub:embedded:abc")
        XCTAssertEqual(muse.key, "muse")
        XCTAssertEqual(muse.label, "Muse")

        let museHatch = RecordsViewModel.resolveCallerDisplay(callerClass: "remote_ai", clientName: "hatch 1.0", principalID: "hub:embedded:abc")
        XCTAssertEqual(museHatch.key, "muse")
        XCTAssertEqual(museHatch.label, "Muse")

        let museMetaAI = RecordsViewModel.resolveCallerDisplay(callerClass: "remote_ai", clientName: "meta-ai-mcp 1.0", principalID: "hub:embedded:abc")
        XCTAssertEqual(museMetaAI.key, "muse")
        XCTAssertEqual(museMetaAI.label, "Muse")

        let geminiWeb = RecordsViewModel.resolveCallerDisplay(callerClass: "remote_ai", clientName: "Gemini Web", principalID: "hub:embedded:abc")
        XCTAssertEqual(geminiWeb.key, "gemini_web")
        XCTAssertEqual(geminiWeb.label, "Gemini Web")

        // Regression: "client" contains substring "cli" and must NEVER misclassify Gemini Web as Gemini CLI.
        let geminiWebWithClientSuffix = RecordsViewModel.resolveCallerDisplay(
            callerClass: "remote_ai",
            clientName: "Gemini Web (google-mcp-client) 1.0",
            principalID: "hub:embedded:abc"
        )
        XCTAssertEqual(geminiWebWithClientSuffix.key, "gemini_web")
        XCTAssertEqual(geminiWebWithClientSuffix.label, "Gemini Web")

        let geminiGenericClient = RecordsViewModel.resolveCallerDisplay(
            callerClass: "remote_ai",
            clientName: "google-gemini-client 1.0",
            principalID: "hub:embedded:abc"
        )
        XCTAssertEqual(geminiGenericClient.key, "gemini")
        XCTAssertEqual(geminiGenericClient.label, "Gemini")

        let geminiCLI = RecordsViewModel.resolveCallerDisplay(callerClass: "remote_ai", clientName: "gemini-cli 0.4.2", principalID: "hub:embedded:abc")
        XCTAssertEqual(geminiCLI.key, "gemini_cli")
        XCTAssertEqual(geminiCLI.label, "Gemini CLI")

        let geminiCLICompact = RecordsViewModel.resolveCallerDisplay(callerClass: "remote_ai", clientName: "GeminiCLI/0.5", principalID: "hub:embedded:abc")
        XCTAssertEqual(geminiCLICompact.key, "gemini_cli")
        XCTAssertEqual(geminiCLICompact.label, "Gemini CLI")

        let chatgpt = RecordsViewModel.resolveCallerDisplay(callerClass: "remote_ai", clientName: "openai-mcp 1.0.0", principalID: "tunnel:tok_1")
        XCTAssertEqual(chatgpt.key, "chatgpt")
        XCTAssertEqual(chatgpt.label, "ChatGPT")

        let codex = RecordsViewModel.resolveCallerDisplay(callerClass: "remote_ai", clientName: "openai-mcp (Codex) 1.0", principalID: "tunnel:tok_1")
        XCTAssertEqual(codex.key, "codex")
        XCTAssertEqual(codex.label, "Codex")

        // Legacy calls recorded before caller forwarding arrived as codebridge-embedded-hub;
        // must NOT mislabel them as ChatGPT.
        let legacyEmbedded = RecordsViewModel.resolveCallerDisplay(
            callerClass: "remote_ai",
            clientName: "codebridge-embedded-hub 0.2.0",
            principalID: "hub:embedded:abc"
        )
        XCTAssertEqual(legacyEmbedded.key, "http_mcp")
        XCTAssertNotEqual(legacyEmbedded.label, "ChatGPT")
    }

    func testSessionAndTurnGroupingSplitsDifferentMCPClients() {
        let museCall = RuntimeToolCallSummary(
            id: 1,
            call_id: "call-muse",
            at: "2026-12-18T10:00:00Z",
            caller_class: "remote_ai",
            principal_id: "hub:embedded:emb_1",
            client_name: "Muse 1.0",
            tool_name: "read",
            target_summary: "README.md",
            status: "ok",
            duration_ms: 10
        )
        let geminiCall = RuntimeToolCallSummary(
            id: 2,
            call_id: "call-gemini",
            at: "2026-12-18T10:00:05Z",
            caller_class: "remote_ai",
            principal_id: "hub:embedded:emb_1",
            client_name: "Gemini Web",
            tool_name: "read",
            target_summary: "README.md",
            status: "ok",
            duration_ms: 12
        )
        let chatgptCall = RuntimeToolCallSummary(
            id: 3,
            call_id: "call-chatgpt",
            at: "2026-12-18T10:00:08Z",
            caller_class: "remote_ai",
            principal_id: "tunnel:t1",
            client_name: "openai-mcp 1.0",
            tool_name: "read",
            target_summary: "README.md",
            status: "ok",
            duration_ms: 14
        )

        let sessions = RecordsViewModel.groupIntoSessions([chatgptCall, geminiCall, museCall])
        XCTAssertEqual(sessions.count, 3)
        XCTAssertEqual(Set(sessions.map(\.callerDisplay.label)), Set(["Muse", "Gemini Web", "ChatGPT"]))

        let turns = RecordsViewModel.groupIntoTurns([museCall, geminiCall, chatgptCall], chronological: true)
        XCTAssertEqual(turns.count, 3)
        XCTAssertEqual(turns.map(\.callerDisplay.label), ["Muse", "Gemini Web", "ChatGPT"])
    }

    func testDeleteSingleCallDeleteSessionAndClearAllUpdateState() {
        let c1 = RuntimeToolCallSummary(
            id: 1,
            call_id: "call-1",
            at: "2026-12-18T11:00:00Z",
            caller_class: "remote_ai",
            principal_id: "hub:embedded:emb_1",
            client_name: "Muse",
            tool_name: "read",
            status: "ok",
            duration_ms: 10
        )
        let c2 = RuntimeToolCallSummary(
            id: 2,
            call_id: "call-2",
            at: "2026-12-18T11:00:05Z",
            caller_class: "remote_ai",
            principal_id: "hub:embedded:emb_1",
            client_name: "Muse",
            tool_name: "ls",
            status: "ok",
            duration_ms: 12
        )
        let c3 = RuntimeToolCallSummary(
            id: 3,
            call_id: "call-3",
            at: "2026-12-18T11:00:10Z",
            caller_class: "remote_ai",
            principal_id: "hub:embedded:emb_1",
            client_name: "Gemini Web",
            tool_name: "read",
            status: "ok",
            duration_ms: 15
        )

        final class DeleteRecorder: @unchecked Sendable {
            var remaining: [RuntimeToolCallSummary]
            var calls: [([String], Bool)] = []
            init(_ initial: [RuntimeToolCallSummary]) { self.remaining = initial }
        }
        let recorder = DeleteRecorder([c3, c2, c1])

        let initialLoad = expectation(description: "initial load")
        var didInitialLoad = false

        let vm = RecordsViewModel(
            fetchToolCalls: { _, _ in
                if !didInitialLoad {
                    didInitialLoad = true
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { initialLoad.fulfill() }
                }
                return RuntimeToolCallsPage(
                    server_time: "2026-12-18T11:01:00Z",
                    calls: recorder.remaining,
                    stats: RuntimeToolCallStats(
                        total_count: recorder.remaining.count,
                        ok_count: recorder.remaining.count,
                        distinct_tools: Array(Set(recorder.remaining.map(\.tool_name))).sorted(),
                        distinct_clients: Array(Set(recorder.remaining.compactMap(\.client_name))).sorted()
                    )
                )
            },
            fetchToolCallDetail: { callID in
                let match = recorder.remaining.first(where: { $0.call_id == callID }) ?? c1
                return RuntimeToolCallDetailResponse(
                    server_time: "2026-12-18T11:01:00Z",
                    call: Self.makeDetail(from: match)
                )
            },
            deleteToolCalls: { callIDs, deleteAll in
                recorder.calls.append((callIDs, deleteAll))
                let before = recorder.remaining.count
                if deleteAll {
                    recorder.remaining.removeAll()
                } else if !callIDs.isEmpty {
                    let set = Set(callIDs)
                    recorder.remaining.removeAll { set.contains($0.call_id) }
                }
                return RuntimeToolCallsDeleteResponse(
                    server_time: "2026-12-18T11:01:01Z",
                    deleted_count: before - recorder.remaining.count
                )
            },
            worker: DispatchQueue(label: "test.records.vm.delete")
        )

        vm.refreshToolCalls(preserveSelection: false)
        wait(for: [initialLoad], timeout: 3.0)
        XCTAssertEqual(vm.calls.count, 3)

        // Delete a single entry.
        vm.deleteToolCall("call-1")
        let expSingle = expectation(description: "single deleted")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { expSingle.fulfill() }
        wait(for: [expSingle], timeout: 2.0)
        XCTAssertEqual(vm.calls.map(\.call_id), ["call-3", "call-2"])
        XCTAssertEqual(recorder.calls.first?.0, ["call-1"])
        XCTAssertEqual(recorder.calls.first?.1, false)

        // Delete an entire session (Muse session with call-2).
        let museSession = try! XCTUnwrap(vm.sessions.first(where: { $0.callerDisplay.key == "muse" }))
        vm.deleteSessionLogs(museSession)
        let expSession = expectation(description: "session deleted")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { expSession.fulfill() }
        wait(for: [expSession], timeout: 2.0)
        XCTAssertEqual(vm.calls.map(\.call_id), ["call-3"])

        // Clear all remaining logs.
        vm.clearAllToolCalls()
        let expAll = expectation(description: "all cleared")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { expAll.fulfill() }
        wait(for: [expAll], timeout: 2.0)
        XCTAssertTrue(vm.calls.isEmpty)
        XCTAssertTrue(vm.sessions.isEmpty)
        XCTAssertEqual(recorder.calls.last?.1, true)
    }

    func testAppIconFilterFiltersSessionsTranscriptAndBackfillsOlderPageApps() {
        let museCall = RuntimeToolCallSummary(
            id: 10,
            call_id: "call-muse-1",
            at: "2026-12-18T12:00:00Z",
            caller_class: "remote_ai",
            principal_id: "hub:embedded:emb_1",
            client_name: "Muse 1.0",
            tool_name: "read",
            status: "ok",
            duration_ms: 15
        )
        let geminiCall = RuntimeToolCallSummary(
            id: 11,
            call_id: "call-gemini-1",
            at: "2026-12-18T12:00:10Z",
            caller_class: "remote_ai",
            principal_id: "hub:embedded:emb_1",
            client_name: "Gemini Web",
            tool_name: "ls",
            status: "ok",
            duration_ms: 25
        )
        let olderClaudeCall = RuntimeToolCallSummary(
            id: 2,
            call_id: "call-claude-old",
            at: "2026-12-18T08:00:00Z",
            caller_class: "remote_ai",
            principal_id: "hub:embedded:emb_1",
            client_name: "Claude Desktop",
            tool_name: "bash",
            status: "ok",
            duration_ms: 40
        )

        final class FetchCapture: @unchecked Sendable {
            var filters: [RuntimeToolCallsFilter] = []
        }
        let capture = FetchCapture()
        let initialExp = expectation(description: "initial page loaded")
        var didInitial = false
        var backfillExp: XCTestExpectation?

        let vm = RecordsViewModel(
            fetchToolCalls: { filter, _ in
                capture.filters.append(filter)
                let rows: [RuntimeToolCallSummary]
                if filter.clientName == "Claude Desktop" {
                    rows = [olderClaudeCall]
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { backfillExp?.fulfill() }
                } else {
                    rows = [geminiCall, museCall]
                    if !didInitial {
                        didInitial = true
                        DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { initialExp.fulfill() }
                    }
                }
                return RuntimeToolCallsPage(
                    server_time: "2026-12-18T12:01:00Z",
                    calls: rows,
                    stats: RuntimeToolCallStats(
                        total_count: 3,
                        ok_count: 3,
                        distinct_tools: ["bash", "ls", "read"],
                        distinct_clients: ["Claude Desktop", "Gemini Web", "Muse 1.0"]
                    )
                )
            },
            fetchToolCallDetail: { _ in
                RuntimeToolCallDetailResponse(
                    server_time: "2026-12-18T12:01:00Z",
                    call: Self.makeDetail(from: museCall)
                )
            },
            worker: DispatchQueue(label: "test.records.vm.appfilter")
        )

        vm.refreshToolCalls(preserveSelection: false)
        wait(for: [initialExp], timeout: 3.0)

        // All 3 apps appear in availableAppFilters (Muse & Gemini from page 1 + Claude from distinct_clients).
        XCTAssertEqual(Set(vm.availableAppFilters.map(\.info.key)), Set(["muse", "gemini_web", "claude"]))
        XCTAssertEqual(vm.filteredSessions.count, 2)
        XCTAssertEqual(vm.cachedVisibleStats.total, 2)

        // Select Gemini session, then filter by Muse icon -> switches to .allCalls & shows only Muse.
        let geminiSession = try! XCTUnwrap(vm.sessions.first(where: { $0.callerDisplay.key == "gemini_web" }))
        vm.selectSidebar(.session(geminiSession.id))
        vm.selectAppFilter("muse")
        XCTAssertEqual(vm.selectedAppFilterKey, "muse")
        XCTAssertEqual(vm.sidebarSelection, .allCalls)
        XCTAssertEqual(vm.filteredSessions.count, 1)
        XCTAssertEqual(vm.filteredSessions.first?.callerDisplay.key, "muse")
        XCTAssertEqual(vm.filteredCallsCount, 1)
        XCTAssertEqual(vm.visibleTurns.flatMap(\.calls).map(\.call_id), ["call-muse-1"])
        XCTAssertEqual(vm.cachedVisibleStats.total, 1)
        XCTAssertTrue(vm.hasActiveCallFilters)

        // Clicking active Muse icon again clears the filter back to all.
        vm.selectAppFilter("muse")
        XCTAssertEqual(vm.selectedAppFilterKey, "")
        XCTAssertEqual(vm.filteredSessions.count, 2)
        XCTAssertEqual(vm.cachedVisibleStats.total, 2)

        // Clicking an app with 0 calls on page 1 (Claude Desktop) fetches from backend automatically.
        backfillExp = expectation(description: "claude backfill fetched")
        vm.selectAppFilter("claude")
        wait(for: [backfillExp!], timeout: 3.0)
        XCTAssertEqual(capture.filters.last?.clientName, "Claude Desktop")
        XCTAssertEqual(vm.visibleTurns.flatMap(\.calls).map(\.call_id), ["call-claude-old"])
    }

    func testConnectedAppSeedsPinConnectedAppsFirstAndExcludeInternalProbes() {
        let chatgptCall = RuntimeToolCallSummary(
            id: 20,
            call_id: "call-chatgpt-1",
            at: "2026-12-18T13:20:00Z",
            caller_class: "remote_ai",
            principal_id: "tunnel:openai",
            client_name: "openai-mcp 1.0.0",
            tool_name: "read_batch",
            status: "ok",
            duration_ms: 12
        )
        let legacyHTTPCall = RuntimeToolCallSummary(
            id: 21,
            call_id: "call-http-legacy-1",
            at: "2026-12-18T12:50:00Z",
            caller_class: "remote_ai",
            principal_id: "hub:embedded:emb_1",
            client_name: "codebridge-embedded-hub 0.2.0-71f4dfb",
            tool_name: "batch_search",
            status: "ok",
            duration_ms: 18
        )

        final class FetchCount: @unchecked Sendable { var count = 0 }
        let fetchCount = FetchCount()
        let initialExp = expectation(description: "initial calls loaded")

        let vm = RecordsViewModel(
            fetchToolCalls: { _, _ in
                fetchCount.count += 1
                if fetchCount.count == 1 {
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { initialExp.fulfill() }
                }
                return RuntimeToolCallsPage(
                    server_time: "2026-12-18T13:21:00Z",
                    calls: [chatgptCall, legacyHTTPCall],
                    stats: RuntimeToolCallStats(
                        total_count: 2,
                        ok_count: 2,
                        distinct_tools: ["batch_search", "read_batch"],
                        distinct_clients: [
                            "openai-mcp 1.0.0",
                            "codebridge-embedded-hub 0.2.0-71f4dfb",
                            "codebridged-probe 0.1.0-phase0",
                            "openai-mcp (Codex) 1.0.0",
                        ]
                    )
                )
            },
            fetchToolCallDetail: { _ in
                RuntimeToolCallDetailResponse(
                    server_time: "2026-12-18T13:21:00Z",
                    call: Self.makeDetail(from: chatgptCall)
                )
            },
            worker: DispatchQueue(label: "test.records.vm.connectedseeds")
        )

        vm.connectedAppSeeds = [
            ConnectedAppFilterSeed(
                appearance: RecordsViewModel.resolveCallerDisplay(callerClass: "remote_ai", clientName: "ChatGPT", principalID: "tunnel:openai"),
                isLive: true
            ),
            ConnectedAppFilterSeed(
                appearance: RecordsViewModel.resolveCallerDisplay(callerClass: "remote_ai", clientName: "Muse", principalID: ""),
                isLive: false
            ),
            ConnectedAppFilterSeed(
                appearance: RecordsViewModel.resolveCallerDisplay(callerClass: "remote_ai", clientName: "Gemini Web", principalID: ""),
                isLive: false
            ),
        ]

        vm.refreshToolCalls(preserveSelection: false)
        wait(for: [initialExp], timeout: 3.0)

        let filters = vm.availableAppFilters
        let keys = filters.map(\.info.key)
        // Connected apps (ChatGPT, Gemini Web, Muse) are pinned first; internal probe is excluded.
        XCTAssertEqual(keys.prefix(3), ["chatgpt", "gemini_web", "muse"])
        XCTAssertTrue(filters.prefix(3).allSatisfy(\.isConnectedApp))
        XCTAssertTrue(filters[0].isLiveApp)
        XCTAssertFalse(filters[1].isLiveApp)
        XCTAssertTrue(keys.contains("http_mcp"))
        XCTAssertTrue(keys.contains("codex"))
        XCTAssertFalse(keys.contains(where: { $0.contains("probe") }))
        XCTAssertTrue(vm.hasHistoricalHTTPMCPCalls)

        // Filtering by a connected app with 0 recorded calls shows clean app empty state without extra fetch.
        vm.selectAppFilter("muse")
        XCTAssertEqual(vm.activeAppFilterOption?.info.key, "muse")
        XCTAssertEqual(vm.activeAppFilterOption?.isConnectedApp, true)
        XCTAssertFalse(vm.hasNonAppCallFilters)
        XCTAssertTrue(vm.visibleTurns.isEmpty)
        XCTAssertEqual(fetchCount.count, 1)

        // Direct jump helper clears stale manual client filter and stays selected across repeat calls.
        vm.selectedClientFilter = "openai-mcp (Codex) 1.0.0"
        vm.applyConnectedAppFilter("gemini_web")
        XCTAssertEqual(vm.selectedAppFilterKey, "gemini_web")
        XCTAssertEqual(vm.selectedClientFilter, "")
        vm.applyConnectedAppFilter("gemini_web")
        XCTAssertEqual(vm.selectedAppFilterKey, "gemini_web")
    }

    func testMultiAccountAppFilteringDistinguishesNotesAndSeparatesSessions() {
        let workCall = RuntimeToolCallSummary(
            id: 30,
            call_id: "call-gemini-work",
            at: "2026-12-18T14:00:00Z",
            caller_class: "remote_ai",
            principal_id: "hub:embedded:emb_1",
            client_name: "Gemini Web · Work 2.0",
            tool_name: "read",
            status: "ok",
            duration_ms: 14
        )
        let personalCall = RuntimeToolCallSummary(
            id: 31,
            call_id: "call-gemini-personal",
            at: "2026-12-18T14:00:10Z",
            caller_class: "remote_ai",
            principal_id: "hub:embedded:emb_1",
            client_name: "Gemini Web · Personal",
            tool_name: "grep",
            status: "ok",
            duration_ms: 19
        )
        let unlabeledCall = RuntimeToolCallSummary(
            id: 32,
            call_id: "call-gemini-plain",
            at: "2026-12-18T14:00:20Z",
            caller_class: "remote_ai",
            principal_id: "hub:embedded:emb_1",
            client_name: "Gemini Web 2.0",
            tool_name: "ls",
            status: "ok",
            duration_ms: 10
        )

        let exp = expectation(description: "multi-account calls loaded")
        let vm = RecordsViewModel(
            fetchToolCalls: { _, _ in
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { exp.fulfill() }
                return RuntimeToolCallsPage(
                    server_time: "2026-12-18T14:01:00Z",
                    calls: [workCall, personalCall, unlabeledCall],
                    stats: RuntimeToolCallStats(
                        total_count: 3,
                        ok_count: 3,
                        distinct_tools: ["grep", "ls", "read"],
                        distinct_clients: ["Gemini Web · Work 2.0", "Gemini Web · Personal", "Gemini Web 2.0"]
                    )
                )
            },
            fetchToolCallDetail: { _ in
                RuntimeToolCallDetailResponse(server_time: "2026-12-18T14:01:00Z", call: Self.makeDetail(from: workCall))
            },
            worker: DispatchQueue(label: "test.records.vm.multiaccount")
        )

        let geminiAppearance = RecordsViewModel.resolveCallerDisplay(callerClass: "remote_ai", clientName: "Gemini Web", principalID: "")
        vm.connectedAppSeeds = [
            ConnectedAppFilterSeed(id: "oauth:cb-work", displayName: "Gemini Web", accountNote: "Work", appearance: geminiAppearance, isLive: true, oauthClientID: "cb-work"),
            ConnectedAppFilterSeed(id: "oauth:cb-personal", displayName: "Gemini Web", accountNote: "Personal", appearance: geminiAppearance, isLive: false, isStandby: true, oauthClientID: "cb-personal"),
            ConnectedAppFilterSeed(id: "oauth:cb-default", displayName: "Gemini Web", accountNote: nil, appearance: geminiAppearance, isLive: false, isStandby: true, oauthClientID: "cb-default"),
        ]

        vm.refreshToolCalls(preserveSelection: false)
        wait(for: [exp], timeout: 3.0)

        // Account note extraction strips trailing version token.
        XCTAssertEqual(RecordsViewModel.extractClientAccountNote("Gemini Web · Work 2.0"), "Work")
        XCTAssertEqual(RecordsViewModel.extractClientAccountNote("Gemini Web · Personal"), "Personal")
        XCTAssertNil(RecordsViewModel.extractClientAccountNote("Gemini Web 2.0"))

        // Sessions split by distinct account notes even within the same minute.
        XCTAssertEqual(vm.sessions.count, 3)

        let connected = vm.connectedAppFilterOptions
        XCTAssertEqual(connected.count, 3)
        XCTAssertEqual(connected.first(where: { $0.id == "oauth:cb-work" })?.count, 1)
        XCTAssertEqual(connected.first(where: { $0.id == "oauth:cb-personal" })?.count, 1)
        XCTAssertEqual(connected.first(where: { $0.id == "oauth:cb-default" })?.count, 1)

        // Filtering by Work account shows only Work call; Personal shows only Personal; Default shows unlabeled call.
        vm.applyConnectedAppFilter("oauth:cb-work")
        XCTAssertEqual(vm.visibleTurns.flatMap(\.calls).map(\.call_id), ["call-gemini-work"])
        XCTAssertEqual(vm.filteredSessions.count, 1)

        vm.applyConnectedAppFilter("oauth:cb-personal")
        XCTAssertEqual(vm.visibleTurns.flatMap(\.calls).map(\.call_id), ["call-gemini-personal"])

        vm.applyConnectedAppFilter("oauth:cb-default")
        XCTAssertEqual(vm.visibleTurns.flatMap(\.calls).map(\.call_id), ["call-gemini-plain"])

        // Switching back to All Apps restores all 3 calls.
        vm.selectSidebarAllApps()
        XCTAssertEqual(vm.selectedAppFilterKey, "")
        XCTAssertEqual(vm.visibleTurns.flatMap(\.calls).count, 3)
    }

    private static func makeRunFixture(id: String, provider: String, model: String, status: String, createdAt: String) throws -> RuntimeRun {
        let json = """
        {
          "run_id": "\(id)",
          "session_id": "sess_1",
          "project_id": "proj_1",
          "provider": "\(provider)",
          "model": "\(model)",
          "autonomy": "supervised",
          "status": "\(status)",
          "created_at": "\(createdAt)",
          "last_seq": 1
        }
        """
        return try JSONDecoder().decode(RuntimeRun.self, from: Data(json.utf8))
    }

    private static func makeRunsPageFixture(runs: [RuntimeRun]) throws -> RuntimeRunsPage {
        let runsData = try JSONEncoder().encode(runs)
        let runsJSON = String(data: runsData, encoding: .utf8) ?? "[]"
        let pageJSON = """
        {
          "runtime_view_version": 1,
          "server_time": "2026-12-18T14:06:00Z",
          "runs": \(runsJSON),
          "has_more": false,
          "next_cursor": ""
        }
        """
        return try JSONDecoder().decode(RuntimeRunsPage.self, from: Data(pageJSON.utf8))
    }

    private static func makeInspectPageFixture(run: RuntimeRun) throws -> RuntimeInspectPage {
        let runData = try JSONEncoder().encode(run)
        let runJSON = String(data: runData, encoding: .utf8) ?? "{}"
        let pageJSON = """
        {
          "runtime_view_version": 1,
          "server_time": "2026-12-18T14:06:00Z",
          "run": \(runJSON),
          "events": [],
          "raw": [],
          "artifacts": [],
          "computer_sessions": [],
          "artifacts_truncated": false,
          "computer_sessions_truncated": false,
          "next_seq": 1,
          "has_more": false
        }
        """
        return try JSONDecoder().decode(RuntimeInspectPage.self, from: Data(pageJSON.utf8))
    }

    func testDeleteSingleRunClearAllRunsAndActiveRunProtection() throws {
        final class RunStore: @unchecked Sendable {
            var runs: [RuntimeRun]
            var deleteRequests: [(ids: [String], deleteAll: Bool)] = []
            init(runs: [RuntimeRun]) { self.runs = runs }
        }

        let store = RunStore(runs: [
            try Self.makeRunFixture(id: "run_active", provider: "claude", model: "sonnet", status: "running", createdAt: "2026-12-18T14:05:00Z"),
            try Self.makeRunFixture(id: "run_done_1", provider: "codex", model: "gpt-5", status: "completed", createdAt: "2026-12-18T14:02:00Z"),
            try Self.makeRunFixture(id: "run_failed_1", provider: "gemini", model: "pro", status: "failed", createdAt: "2026-12-18T14:00:00Z"),
        ])
        let loadExp = expectation(description: "runs loaded")
        let delOneExp = expectation(description: "single run deleted")
        let clearAllExp = expectation(description: "clear all runs completed")
        final class Counter: @unchecked Sendable { var loads = 0 }
        let counter = Counter()

        let vm = RecordsViewModel(
            fetchToolCalls: { _, _ in RuntimeToolCallsPage(server_time: "2026-12-18T14:06:00Z", calls: []) },
            fetchToolCallDetail: { _ in fatalError("unused") },
            fetchRuns: { _, _ in
                counter.loads += 1
                if counter.loads == 1 {
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { loadExp.fulfill() }
                }
                return try Self.makeRunsPageFixture(runs: store.runs)
            },
            fetchRunInspect: { runID, _ in
                let run = store.runs.first(where: { $0.run_id == runID }) ?? store.runs[0]
                return try Self.makeInspectPageFixture(run: run)
            },
            deleteRuns: { ids, deleteAll in
                store.deleteRequests.append((ids, deleteAll))
                if deleteAll {
                    let removed = store.runs.filter { !RecordsViewModel.isRunActive($0.status) }.map(\.run_id)
                    store.runs.removeAll { !RecordsViewModel.isRunActive($0.status) }
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.08) { clearAllExp.fulfill() }
                    return RuntimeRunsDeleteResponse(
                        server_time: "2026-12-18T14:06:00Z",
                        deleted_count: removed.count,
                        skipped_active_count: store.runs.count,
                        remaining_count: store.runs.count
                    )
                } else {
                    store.runs.removeAll { ids.contains($0.run_id) }
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.08) { delOneExp.fulfill() }
                    return RuntimeRunsDeleteResponse(
                        server_time: "2026-12-18T14:06:00Z",
                        deleted_count: ids.count,
                        skipped_active_count: 0,
                        remaining_count: store.runs.count
                    )
                }
            },
            worker: DispatchQueue(label: "test.records.vm.runsdelete")
        )

        vm.refreshRuns(preserveSelection: false)
        wait(for: [loadExp], timeout: 3.0)

        XCTAssertEqual(vm.runs.count, 3)
        XCTAssertEqual(vm.deletableRunsCount, 2)

        // Attempting to delete an active running job is blocked client-side without calling IPC.
        vm.deleteRun("run_active")
        XCTAssertNotNil(vm.runsError)
        XCTAssertTrue(store.deleteRequests.isEmpty)

        // Deleting a finished run succeeds and updates selection cleanly.
        vm.selectSidebar(.run("run_done_1"))
        vm.deleteRun("run_done_1")
        wait(for: [delOneExp], timeout: 3.0)
        XCTAssertEqual(store.deleteRequests.count, 1)
        XCTAssertEqual(store.deleteRequests[0].ids, ["run_done_1"])
        XCTAssertEqual(vm.runs.map { $0.run_id }, ["run_active", "run_failed_1"])

        // Clear all finished runs deletes remaining finished runs while keeping active run.
        vm.clearAllRuns()
        wait(for: [clearAllExp], timeout: 3.0)
        XCTAssertEqual(store.deleteRequests.count, 2)
        XCTAssertTrue(store.deleteRequests[1].deleteAll)
        XCTAssertEqual(vm.runs.map { $0.run_id }, ["run_active"])
        XCTAssertEqual(vm.deletableRunsCount, 0)
    }

    func testTrimMemoryForInactivePaneAndClosedWindowBoundsCallsAndDetails() {
        let items = (1...150).reversed().map { i in
            Self.makeSummary(id: i, callID: "call-\(i)", toolName: "read")
        }
        let loaded = expectation(description: "calls loaded")
        let vm = RecordsViewModel(
            fetchToolCalls: { _, _ in
                defer { DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { loaded.fulfill() } }
                return RuntimeToolCallsPage(
                    server_time: "2026-12-30T08:00:00Z",
                    calls: items,
                    stats: RuntimeToolCallStats(total_count: 150, ok_count: 150),
                    has_more: false,
                    next_cursor: 0,
                    latest_id: 150
                )
            },
            fetchToolCallDetail: { callID in
                let match = items.first(where: { $0.call_id == callID }) ?? items[0]
                return RuntimeToolCallDetailResponse(
                    server_time: "2026-12-30T08:00:00Z",
                    call: Self.makeDetail(from: match)
                )
            },
            worker: DispatchQueue(label: "test.records.vm.trim")
        )

        vm.refreshToolCalls(preserveSelection: false)
        wait(for: [loaded], timeout: 3.0)
        XCTAssertEqual(vm.calls.count, 150)

        vm.toggleCallExpanded("call-150")
        vm.toggleCallExpanded("call-1")
        RunLoop.main.run(until: Date().addingTimeInterval(0.1))

        // Leaving Logs trims deep pagination back to newest 100 and keeps hasMore/cursor intact.
        vm.trimMemoryForInactivePane(maxRetainedCalls: 100)
        XCTAssertEqual(vm.calls.count, 100)
        XCTAssertTrue(vm.callsHasMore)
        XCTAssertEqual(vm.callsNextCursor, 51)
        XCTAssertTrue(vm.expandedCallIDs.contains("call-150"))
        XCTAssertFalse(vm.expandedCallIDs.contains("call-1"))
        XCTAssertEqual(vm.cachedVisibleStats.total, 100)

        // Closing the window drops expanded drawers and detail payload cache cleanly.
        vm.trimMemoryForClosedWindow(maxRetainedCalls: 100)
        XCTAssertTrue(vm.expandedCallIDs.isEmpty)
        XCTAssertTrue(vm.detailsByID.isEmpty)
        XCTAssertNil(vm.selectedCallDetail)
        XCTAssertEqual(vm.calls.count, 100)
    }
}
