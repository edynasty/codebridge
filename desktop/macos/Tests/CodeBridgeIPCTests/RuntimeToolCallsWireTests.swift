import XCTest
@testable import CodeBridgeIPC

final class RuntimeToolCallsWireTests: XCTestCase {
    func testValidToolCallsPageAndDetailDecodeAndValidate() throws {
        let listJSON = """
        {
          "runtime_view_version": 1,
          "server_time": "2026-12-09T12:00:00Z",
          "calls": [
            {
              "id": 42,
              "call_id": "call_0123456789abcdef",
              "at": "2026-12-09T11:59:58Z",
              "caller_class": "remote_ai",
              "client_name": "ChatGPT 1.0",
              "tool_name": "read_batch",
              "target_summary": "3 files: a.go, b.go, c.go",
              "status": "ok",
              "duration_ms": 18,
              "args_preview": "{\\"items\\":[...]}",
              "result_preview": "3/3 files read"
            }
          ],
          "stats": {
            "total_count": 10,
            "ok_count": 8,
            "error_count": 1,
            "approval_count": 0,
            "denied_count": 1,
            "avg_duration_ms": 24,
            "distinct_tools": ["bash", "read_batch"]
          },
          "has_more": true,
          "next_cursor": 42
        }
        """
        let page = try JSONDecoder().decode(RuntimeToolCallsPage.self, from: Data(listJSON.utf8))
        try page.validate()
        XCTAssertEqual(page.calls.count, 1)
        XCTAssertEqual(page.calls[0].tool_name, "read_batch")
        XCTAssertEqual(page.stats.total_count, 10)
        XCTAssertEqual(page.next_cursor, 42)

        let detailJSON = """
        {
          "runtime_view_version": 1,
          "server_time": "2026-12-09T12:00:01Z",
          "call": {
            "id": 42,
            "call_id": "call_0123456789abcdef",
            "at": "2026-12-09T11:59:58Z",
            "caller_class": "remote_ai",
            "client_name": "ChatGPT 1.0",
            "tool_name": "read_batch",
            "target_summary": "3 files: a.go, b.go, c.go",
            "status": "ok",
            "duration_ms": 18,
            "args_json": "{\\n  \\"items\\": []\\n}",
            "args_truncated": false,
            "result_summary": "ok",
            "result_truncated": false
          }
        }
        """
        let detail = try JSONDecoder().decode(RuntimeToolCallDetailResponse.self, from: Data(detailJSON.utf8))
        try detail.validate(callID: "call_0123456789abcdef")
        XCTAssertEqual(detail.call.args_json, "{\n  \"items\": []\n}")
    }

    func testInvalidCursorRejected() throws {
        let bad = RuntimeToolCallsPage(
            runtime_view_version: 1,
            server_time: "2026-12-09T12:00:00Z",
            calls: [],
            has_more: true,
            next_cursor: 99
        )
        XCTAssertThrowsError(try bad.validate())
    }
}
