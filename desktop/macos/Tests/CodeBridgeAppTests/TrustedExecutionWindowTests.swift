import AppKit
import XCTest
@testable import CodeBridgeApp
@testable import CodeBridgeIPC

final class TrustedExecutionWindowTests: XCTestCase {
    private func project() -> ProjectRecord {
        ProjectRecord(project_id: "prj_window", name: "Window project", status: "active",
                      roots: [ProjectRootRecord(path: "/Users/example/window", writable: true, available: true)],
                      updated_at: "2026-10-20T00:00:00Z")
    }

    private func disabledStatus() -> TrustedExecutionStatus {
        TrustedExecutionStatus(state: "disabled", principal_id: "tunnel:owner", principal_label: "Owner endpoint",
                               policy: nil, files: nil, shell: nil, computer: nil)
    }

    @MainActor
    func testInteractiveSaveGrantsNothingAndTrustedModeRequiresProjectAndFileAccess() async throws {
        _ = NSApplication.shared
        var applied: [TrustedExecutionConfiguration] = []
        let controller = TrustedExecutionWindowController(
            fetchStatus: { self.disabledStatus() },
            fetchProjects: { [self.project()] },
            applyPolicy: { configuration in applied.append(configuration); return self.disabledStatus() },
            revokePolicy: { self.disabledStatus() })
        defer { controller.close() }
        controller.present()
        try await eventually { controller.status != nil }

        XCTAssertEqual(controller.projectTable.numberOfRows, 1)
        XCTAssertFalse(controller.revokeButton.isEnabled, "no live policy means nothing to revoke")

        // Saving Interactive is the explicit way to drop unattended authority,
        // and it must carry no Project, file, Shell, Agent, Browser or Computer scope.
        controller.applyButton.sendAction(controller.applyButton.action, to: controller.applyButton.target)
        try await eventually { applied.count == 1 }
        XCTAssertEqual(applied[0].mode, .interactive)
        XCTAssertTrue(applied[0].projectIDs.isEmpty)
        XCTAssertEqual(applied[0].fileAccess, "none")
        XCTAssertFalse(applied[0].shellEnabled)
        XCTAssertFalse(applied[0].agentEnabled)
        XCTAssertFalse(applied[0].browserEnabled)
        XCTAssertFalse(applied[0].computerObserve)

        controller.mode.selectItem(at: 1)
        controller.mode.sendAction(controller.mode.action, to: controller.mode.target)
        XCTAssertFalse(controller.applyButton.isEnabled, "trusted mode without a Project must not save")

        controller.projectTable.selectRowIndexes(IndexSet(integer: 0), byExtendingSelection: false)
        controller.projectTable.sendAction(controller.projectTable.action, to: controller.projectTable.target)
        XCTAssertFalse(controller.applyButton.isEnabled, "trusted mode without file access must not save")
        XCTAssertFalse(controller.shell.isEnabled, "Shell needs workspace write")

        controller.fileAccess.selectItem(at: 2)
        controller.fileAccess.sendAction(controller.fileAccess.action, to: controller.fileAccess.target)
        XCTAssertTrue(controller.applyButton.isEnabled, "trusted mode with a Project and workspace write must be savable")
        XCTAssertTrue(controller.shell.isEnabled, "workspace write enables the Shell ceiling")

        controller.mode.selectItem(at: 2)
        controller.mode.sendAction(controller.mode.action, to: controller.mode.target)
        XCTAssertFalse(controller.shell.isEnabled, "restricted mode never enables Shell")
        XCTAssertFalse(controller.computerInput.isEnabled, "restricted mode never enables Computer input")
    }

    @MainActor
    private func eventually(_ predicate: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(5)
        while !predicate() {
            if Date() > deadline { XCTFail("condition not reached"); return }
            try await Task.sleep(nanoseconds: 20_000_000)
        }
    }
}
