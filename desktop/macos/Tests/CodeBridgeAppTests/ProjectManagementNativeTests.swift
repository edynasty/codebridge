import AppKit
import XCTest
@testable import CodeBridgeApp
@testable import CodeBridgeIPC

final class ProjectManagementNativeTests: XCTestCase {
    @MainActor
    func testMenuExposesTaskOrientedProjectEntryOnlyInRuntimeModes() throws {
        _ = NSApplication.shared
        let runtime = MenuBarController(mode: .runtimeOnly)
        defer { runtime.shutdown() }
        XCTAssertNotNil(runtime.statusItem.menu?.items.first(where: { $0.identifier?.rawValue == "projects.open" }))
        let approvals = MenuBarController(mode: .approvalsOnly)
        defer { approvals.shutdown() }
        XCTAssertNil(approvals.statusItem.menu?.items.first(where: { $0.identifier?.rawValue == "projects.open" }))
    }

    @MainActor
    func testProjectWindowLoadsHumanFieldsAndCreatesOwnedSession() async throws {
        _ = NSApplication.shared
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("CodeBridgeProjectUITest", isDirectory: true)
        let project = ProjectRecord(project_id: "prj_ui", name: "CodeBridge", status: "active",
                                    roots: [.init(path: root.path, writable: true, available: true)],
                                    updated_at: "2026-10-18T00:00:00Z")
        let session = ProjectSessionRecord(session_id: "ses_ui", project_id: project.project_id, title: "ChatGPT work",
                                           caller_class: "remote_ai", status: "open", updated_at: "2026-10-18T00:00:00Z")
        let calls = ProjectUICalls()
        let controller = ProjectManagementWindowController(fetchProjects: { [project] }, addProject: { _, _ in project },
            renameProject: { _, _ in project }, archiveProject: { _ in project },
            fetchSessions: { id in XCTAssertEqual(id, project.project_id); return [] },
            openSession: { id, title in calls.add("open:\(id):\(title)"); return session },
            archiveSession: { _ in session })
        controller.textPrompt = { _, _ in "ChatGPT work" }
        defer { controller.close() }
        controller.present()
        try await eventually { controller.projects.count == 1 && !controller.loading }
        XCTAssertEqual(controller.projectTable.view(atColumn: 0, row: 0, makeIfNecessary: true).flatMap { ($0 as? NSTextField)?.stringValue }, "CodeBridge")
        XCTAssertFalse(controller.projectTable.view(atColumn: 0, row: 0, makeIfNecessary: true)?.accessibilityLabel()?.contains("prj_ui") == true)
        controller.newSessionButton.performClick(nil)
        try await eventually { calls.values == ["open:prj_ui:ChatGPT work"] && !controller.loading }
    }

    func testProjectRecordsRejectWireIdentityAndLifecycleConfusion() throws {
        let valid = ProjectRecord(project_id: "prj_valid", name: "Valid", status: "active",
                                  roots: [.init(path: "/tmp/project", writable: true, available: true)], updated_at: "2026-10-18T00:00:00Z")
        XCTAssertNoThrow(try valid.validate())
        var invalid = valid; invalid.project_id = "ses_wrong"
        XCTAssertThrowsError(try invalid.validate())
        let session = ProjectSessionRecord(session_id: "ses_valid", project_id: valid.project_id, title: "Work",
                                           caller_class: "remote_ai", status: "open", updated_at: "2026-10-18T00:00:00Z")
        XCTAssertNoThrow(try session.validate())
    }

    func testProjectLocalizationCoversEnglishAndChinesePrimaryActions() {
        XCTAssertEqual(L10n.text("menu.projects", fallback: "fallback", language: "en"), "My Projects…")
        XCTAssertEqual(L10n.text("menu.projects", fallback: "fallback", language: "zh-Hans"), "我的项目…")
        XCTAssertEqual(L10n.text("projects.archive.detail", fallback: "fallback", language: "zh-Hans"), "不会删除磁盘文件。已有会话将被归档；必须先停止正在运行的任务。")
    }

    @MainActor
    private func eventually(_ predicate: () -> Bool) async throws {
        for _ in 0..<300 {
            if predicate() { return }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        XCTFail("Project UI did not settle")
    }
}

private final class ProjectUICalls: @unchecked Sendable {
    private let lock = NSLock()
    private var storage: [String] = []
    var values: [String] { lock.lock(); defer { lock.unlock() }; return storage }
    func add(_ value: String) { lock.lock(); storage.append(value); lock.unlock() }
}
