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
}
