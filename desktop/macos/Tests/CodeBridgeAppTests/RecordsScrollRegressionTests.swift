import AppKit
import CodeBridgeIPC
import SwiftUI
import XCTest
@testable import CodeBridgeApp

final class RecordsScrollRegressionTests: XCTestCase {
    private static func makeRealisticCalls(counts: [Int]) -> ([RuntimeToolCallSummary], String) {
        var calls: [RuntimeToolCallSummary] = []
        var nextID = 13670
        var ts: TimeInterval = 1_797_918_396
        let iso = ISO8601DateFormatter()
        for (tIdx, count) in counts.enumerated() {
            ts += 120 // > 45s gap between turns
            let isChatGPT = [1, 2, 5, 6, 11, 19, 21, 22].contains(tIdx)
            for s in 0..<count {
                ts += 5
                let id = nextID
                nextID += 1
                calls.append(RuntimeToolCallSummary(
                    id: id,
                    call_id: "call-\(id)",
                    at: iso.string(from: Date(timeIntervalSince1970: ts)),
                    caller_class: "remote_ai",
                    principal_id: isChatGPT ? "tunnel:chatgpt" : "hub:embedded:gemini",
                    client_name: isChatGPT ? "openai-mcp 1.0.0" : "Gemini Web 0.1.0",
                    tool_name: s == count - 1 ? "grep" : "read",
                    target_summary: "/Users/tangxingpeng/IdeaProjects/me/LumenCortex/bench/evidence/file-\(id).json",
                    status: id == 13681 ? "error" : "ok",
                    error_category: id == 13681 ? "tool_error" : nil,
                    duration_ms: 42,
                    args_preview: "{\"path\":\"file.go\"}",
                    result_preview: id == 13681 ? "error: not found" : "ok",
                    args_bytes: 200,
                    result_bytes: 4000,
                    est_args_tokens: 50,
                    est_result_tokens: 1000
                ))
            }
        }
        let serverTime = iso.string(from: Date(timeIntervalSince1970: ts + 9))
        return (Array(calls.reversed()), serverTime)
    }

    private static func findAllScrollViews(in view: NSView) -> [NSScrollView] {
        var result: [NSScrollView] = []
        if let sv = view as? NSScrollView {
            result.append(sv)
        }
        for sub in view.subviews {
            result.append(contentsOf: findAllScrollViews(in: sub))
        }
        return result
    }

    private static func collectLeafLayerYBounds(_ layer: CALayer, offsetY: CGFloat = 0, out: inout [(CGFloat, CGFloat)]) {
        if let subs = layer.sublayers {
            for sub in subs {
                let f = sub.frame
                if f.width > 10 && f.height > 2 && f.height < 60 {
                    out.append((offsetY + f.minY, offsetY + f.maxY))
                }
                collectLeafLayerYBounds(sub, offsetY: offsetY + f.minY, out: &out)
            }
        }
    }

    func testGroupIntoTurnsKeepsTurnIDStableWhenNewCallAppendsToActiveTurn() {
        let iso = ISO8601DateFormatter()
        let base = Date(timeIntervalSince1970: 1_797_950_000)
        let c1 = RuntimeToolCallSummary(
            id: 100,
            call_id: "call-100",
            at: iso.string(from: base),
            caller_class: "remote_ai",
            principal_id: "hub:embedded:gemini",
            client_name: "Gemini Web 0.1.0",
            tool_name: "read",
            status: "ok",
            duration_ms: 10
        )
        let c2 = RuntimeToolCallSummary(
            id: 101,
            call_id: "call-101",
            at: iso.string(from: base.addingTimeInterval(5)),
            caller_class: "remote_ai",
            principal_id: "hub:embedded:gemini",
            client_name: "Gemini Web 0.1.0",
            tool_name: "grep",
            status: "ok",
            duration_ms: 15
        )
        let turnsBefore = RecordsViewModel.groupIntoTurns([c1], chronological: true)
        let turnsAfter = RecordsViewModel.groupIntoTurns([c1, c2], chronological: true)
        XCTAssertEqual(turnsBefore.count, 1)
        XCTAssertEqual(turnsAfter.count, 1)
        XCTAssertEqual(turnsBefore[0].id, turnsAfter[0].id, "Appending a step to an active turn should preserve its identity")
        XCTAssertNotEqual(turnsBefore[0], turnsAfter[0], "Equatable must still detect newly appended calls")
    }

    @MainActor
    func testTranscriptScrollToBottomHasNoBlankGapAfterExpandCollapseAndFilterSwitch() {
        let app = NSApplication.shared
        app.setActivationPolicy(.prohibited)

        let counts = [1, 1, 1, 4, 6, 1, 1, 2, 7, 5, 3, 1, 7, 3, 1, 8, 2, 4, 3, 1, 6, 1, 1, 11, 6, 6, 7]
        let (pageCalls, serverTime) = Self.makeRealisticCalls(counts: counts)

        let vm = RecordsViewModel(
            fetchToolCalls: { _, _ in
                RuntimeToolCallsPage(
                    server_time: serverTime,
                    calls: pageCalls,
                    stats: RuntimeToolCallStats(
                        total_count: 5003,
                        ok_count: 4950,
                        error_count: 53,
                        approval_count: 0,
                        denied_count: 0,
                        avg_duration_ms: 417,
                        distinct_tools: ["read", "grep"],
                        total_tokens: 13_860_000
                    ),
                    has_more: true,
                    next_cursor: pageCalls.last?.id ?? 0,
                    latest_id: pageCalls.first?.id ?? 0
                )
            },
            fetchToolCallDetail: { callID in
                RuntimeToolCallDetailResponse(
                    server_time: serverTime,
                    call: RuntimeToolCallDetail(
                        id: 13769,
                        call_id: callID,
                        at: serverTime,
                        caller_class: "remote_ai",
                        client_name: "Gemini Web 0.1.0",
                        tool_name: "grep",
                        target_summary: "target",
                        status: "ok",
                        error_category: nil,
                        duration_ms: 42,
                        args_preview: "{}",
                        result_preview: "ok",
                        args_json: "{}",
                        args_truncated: false,
                        result_summary: String(repeating: "line of output text\n", count: 40),
                        result_truncated: false,
                        error_message: nil
                    )
                )
            }
        )
        vm.refreshToolCalls(preserveSelection: false)
        RunLoop.main.run(until: Date().addingTimeInterval(0.2))

        let hosting = NSHostingView(rootView: RecordsRootView(viewModel: vm, includeMessagingSection: false))
        let win = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 1000, height: 680),
            styleMask: [.titled, .resizable],
            backing: .buffered,
            defer: false
        )
        win.contentView = hosting
        win.orderBack(nil)
        defer {
            win.contentView = nil
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        }

        func pump(_ sec: TimeInterval) {
            RunLoop.main.run(until: Date().addingTimeInterval(sec))
            win.layoutIfNeeded()
        }

        func transcriptSV() -> NSScrollView? {
            Self.findAllScrollViews(in: hosting).max(by: { $0.frame.width < $1.frame.width })
        }

        func assertAtBottomWithoutBlankVoid(_ label: String, file: StaticString = #filePath, line: UInt = #line) {
            guard let sv = transcriptSV(), let doc = sv.documentView else {
                XCTFail("[\(label)] transcript NSScrollView missing", file: file, line: line)
                return
            }
            let docH = doc.frame.height
            let clipY = sv.contentView.bounds.origin.y
            let clipH = sv.contentView.bounds.height
            let maxY = max(0, docH - clipH)
            XCTAssertGreaterThan(docH, clipH, "[\(label)] expected scrollable document", file: file, line: line)
            XCTAssertLessThanOrEqual(abs(maxY - clipY), 24, "[\(label)] expected viewport at bottom (clipY=\(clipY), maxY=\(maxY))", file: file, line: line)
            if let layer = doc.layer {
                var frames: [(CGFloat, CGFloat)] = []
                Self.collectLeafLayerYBounds(layer, out: &frames)
                let maxAllY = frames.map(\.1).max() ?? 0
                let gapAtEnd = docH - maxAllY
                let visible = frames.filter { $0.1 >= clipY && $0.0 <= clipY + clipH }
                let maxVisY = visible.map { $0.1 - clipY }.max() ?? 0
                let blankInVP = clipH - maxVisY
                XCTAssertLessThanOrEqual(gapAtEnd, 80, "[\(label)] phantom empty void at bottom of document (docH=\(docH), maxAllY=\(maxAllY))", file: file, line: line)
                XCTAssertLessThanOrEqual(blankInVP, 80, "[\(label)] blank empty space in bottom of viewport (blankInVP=\(blankInVP))", file: file, line: line)
            }
        }

        // 1. Initial load lands cleanly at the bottom with exact document height
        pump(0.4)
        assertAtBottomWithoutBlankVoid("initial-appear")
        let baselineDocH = transcriptSV()?.documentView?.frame.height ?? 0

        // 2. Scrolling to top and back to bottom keeps document height stable (no LazyVStack drift)
        if let sv = transcriptSV(), let doc = sv.documentView {
            sv.contentView.scroll(to: NSPoint(x: 0, y: 0))
            sv.reflectScrolledClipView(sv.contentView)
            pump(0.2)
            XCTAssertEqual(doc.frame.height, baselineDocH, accuracy: 2, "Document height must not drift when scrolling to top")

            let maxY = max(0, doc.frame.height - sv.contentView.bounds.height)
            sv.contentView.scroll(to: NSPoint(x: 0, y: maxY))
            sv.reflectScrolledClipView(sv.contentView)
            pump(0.2)
            XCTAssertEqual(doc.frame.height, baselineDocH, accuracy: 2, "Document height must not drift when scrolling back to bottom")
            assertAtBottomWithoutBlankVoid("top-then-bottom")
        }

        // 3. Expanding 2 calls in the last turn, scrolling to bottom, then collapsing all
        //    must return to baselineDocH with ZERO phantom blank void at the bottom
        vm.toggleCallExpanded("call-13769")
        vm.toggleCallExpanded("call-13768")
        pump(0.35)
        if let sv = transcriptSV(), let doc = sv.documentView {
            let maxY = max(0, doc.frame.height - sv.contentView.bounds.height)
            sv.contentView.scroll(to: NSPoint(x: 0, y: maxY))
            sv.reflectScrolledClipView(sv.contentView)
            pump(0.25)
        }
        vm.collapseAll()
        pump(0.35)
        if let sv = transcriptSV(), let doc = sv.documentView {
            let maxY = max(0, doc.frame.height - sv.contentView.bounds.height)
            sv.contentView.scroll(to: NSPoint(x: 0, y: maxY))
            sv.reflectScrolledClipView(sv.contentView)
            pump(0.25)
            XCTAssertEqual(doc.frame.height, baselineDocH, accuracy: 2, "Document height must return to baseline after collapseAll")
        }
        assertAtBottomWithoutBlankVoid("after-expand-collapse")

        // 4. Switching Connected App filters (ChatGPT -> All Apps) scrolls cleanly to bottom with exact height
        vm.applyConnectedAppFilter("chatgpt")
        pump(0.3)
        assertAtBottomWithoutBlankVoid("filter-chatgpt")

        vm.selectSidebarAllApps()
        pump(0.3)
        if let docH = transcriptSV()?.documentView?.frame.height {
            XCTAssertEqual(docH, baselineDocH, accuracy: 2, "Returning to All Apps must restore exact baseline height")
        }
        assertAtBottomWithoutBlankVoid("filter-back-all")
    }

    @MainActor
    func testExpandCollapseAtBottomWithoutVisitingTopHasNoBlankVoid() {
        let app = NSApplication.shared
        app.setActivationPolicy(.prohibited)

        let counts = [1, 1, 1, 4, 6, 1, 1, 2, 7, 5, 3, 1, 7, 3, 1, 8, 2, 4, 3, 1, 6, 1, 1, 11, 6, 6, 7]
        let (pageCalls, serverTime) = Self.makeRealisticCalls(counts: counts)

        let vm = RecordsViewModel(
            fetchToolCalls: { _, _ in
                RuntimeToolCallsPage(
                    server_time: serverTime,
                    calls: pageCalls,
                    stats: RuntimeToolCallStats(total_count: 5003, ok_count: 4950, error_count: 53),
                    has_more: true,
                    next_cursor: pageCalls.last?.id ?? 0,
                    latest_id: pageCalls.first?.id ?? 0
                )
            },
            fetchToolCallDetail: { callID in
                RuntimeToolCallDetailResponse(
                    server_time: serverTime,
                    call: RuntimeToolCallDetail(
                        id: 13769,
                        call_id: callID,
                        at: serverTime,
                        caller_class: "remote_ai",
                        client_name: "Gemini Web 0.1.0",
                        tool_name: "grep",
                        target_summary: "target",
                        status: "ok",
                        error_category: nil,
                        duration_ms: 42,
                        args_preview: "{}",
                        result_preview: "ok",
                        args_json: "{}",
                        args_truncated: false,
                        result_summary: String(repeating: "line of output text\n", count: 40),
                        result_truncated: false,
                        error_message: nil
                    )
                )
            }
        )
        vm.refreshToolCalls(preserveSelection: false)
        RunLoop.main.run(until: Date().addingTimeInterval(0.2))

        let hosting = NSHostingView(rootView: RecordsRootView(viewModel: vm, includeMessagingSection: false))
        let win = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 1000, height: 680),
            styleMask: [.titled, .resizable],
            backing: .buffered,
            defer: false
        )
        win.contentView = hosting
        win.orderBack(nil)
        win.layoutIfNeeded()
        defer {
            win.contentView = nil
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        }

        func pump(_ sec: TimeInterval) {
            RunLoop.main.run(until: Date().addingTimeInterval(sec))
            win.layoutIfNeeded()
        }
        func transcriptSV() -> NSScrollView? {
            Self.findAllScrollViews(in: hosting).max(by: { $0.frame.width < $1.frame.width })
        }

        pump(0.35)
        guard let sv = transcriptSV(), let doc = sv.documentView else {
            XCTFail("Missing transcript NSScrollView")
            return
        }
        let baselineDocH = doc.frame.height
        XCTAssertLessThanOrEqual(abs((baselineDocH - sv.contentView.bounds.height) - sv.contentView.bounds.origin.y), 2)

        // Directly expand 2 bottom rows WITHOUT ever scrolling up first, then scroll bottom, then collapseAll
        vm.toggleCallExpanded("call-13769")
        vm.toggleCallExpanded("call-13768")
        pump(0.35)
        let expandedMaxY = max(0, doc.frame.height - sv.contentView.bounds.height)
        sv.contentView.scroll(to: NSPoint(x: 0, y: expandedMaxY))
        sv.reflectScrolledClipView(sv.contentView)
        pump(0.2)

        vm.collapseAll()
        pump(0.35)
        let collapsedMaxY = max(0, doc.frame.height - sv.contentView.bounds.height)
        sv.contentView.scroll(to: NSPoint(x: 0, y: collapsedMaxY))
        sv.reflectScrolledClipView(sv.contentView)
        pump(0.2)

        XCTAssertEqual(doc.frame.height, baselineDocH, accuracy: 2, "Collapsing bottom rows without visiting top must NOT inflate docH")
        if let layer = doc.layer {
            var frames: [(CGFloat, CGFloat)] = []
            Self.collectLeafLayerYBounds(layer, out: &frames)
            let maxAllY = frames.map(\.1).max() ?? 0
            let clipY = sv.contentView.bounds.origin.y
            let clipH = sv.contentView.bounds.height
            let visible = frames.filter { $0.1 >= clipY && $0.0 <= clipY + clipH }
            let maxVisY = visible.map { $0.1 - clipY }.max() ?? 0
            XCTAssertLessThanOrEqual(doc.frame.height - maxAllY, 60, "No phantom blank void at document end")
            XCTAssertLessThanOrEqual(clipH - maxVisY, 60, "No blank space in bottom of viewport")
        }
    }
}
