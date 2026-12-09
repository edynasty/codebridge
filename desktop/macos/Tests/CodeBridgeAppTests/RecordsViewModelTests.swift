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
}
