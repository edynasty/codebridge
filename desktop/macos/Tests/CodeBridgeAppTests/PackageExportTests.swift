@testable import CodeBridgeApp
import CodeBridgeIPC
import XCTest

final class PackageExportTests: XCTestCase {
    @MainActor
    func testNormalizePublicURLInputCleansMultilineAndBareHost() {
        XCTAssertEqual(DesktopWorkspaceViewModel.normalizePublicURLInput(""), "")
        XCTAssertEqual(
            DesktopWorkspaceViewModel.normalizePublicURLInput("cb.edynasty.asia"),
            "https://cb.edynasty.asia"
        )
        XCTAssertEqual(
            DesktopWorkspaceViewModel.normalizePublicURLInput("cb.edynasty.asia\nhttps://cb.edynasty.asia"),
            "https://cb.edynasty.asia"
        )
        XCTAssertEqual(
            DesktopWorkspaceViewModel.normalizePublicURLInput("https://cb.edynasty.asia/mcp/"),
            "https://cb.edynasty.asia"
        )
        XCTAssertEqual(
            DesktopWorkspaceViewModel.normalizePublicURLInput("https://cb.edynasty.asia/sse"),
            "https://cb.edynasty.asia"
        )
    }

    @MainActor
    func testExportGeminiSkillsAndChatGPTPluginViewModelFlow() {
        final class Captured: @unchecked Sendable {
            var params: [HubExportPackageParams] = []
        }
        let captured = Captured()
        let geminiDone = expectation(description: "gemini export completed")
        let pluginDone = expectation(description: "plugin export completed")

        let vm = DesktopWorkspaceViewModel(
            exportPackageAction: { params in
                captured.params.append(params)
                let res = HubExportPackageResult(
                    kind: params.kind,
                    outputPath: params.output_path,
                    sizeBytes: 331_000,
                    sha256: String(repeating: "a", count: 64),
                    fileCount: 16,
                    skills: ["codebridge-agent", "codebridge-browser", "codebridge-code", "codebridge-desktop", "codebridge-messaging", "codebridge-projects", "codebridge-setup"],
                    version: params.version ?? "1.0.23",
                    appID: params.app_id,
                    mcpURL: params.mcp_url
                )
                return DaemonClient.HubExportPackageOutcome(result: res, error: nil)
            }
        )
        vm.cfTunnelStatus = CloudflareTunnelStatusResult(
            enabled: true,
            mode: "named",
            state: "running",
            binary_found: true,
            public_url: "https://cb.edynasty.asia",
            effective_url: "https://cb.edynasty.asia",
            source: "override"
        )

        XCTAssertEqual(vm.resolvedExportMCPURL, "https://cb.edynasty.asia/mcp")
        XCTAssertEqual(vm.suggestedExportFilename(for: .geminiSkills), "codebridge-gemini-skills-1.0.23.zip")
        XCTAssertEqual(vm.suggestedExportFilename(for: .chatgptUnified), "codebridge-unified-1.0.23.tar.gz")
        vm.pluginExportFormatUnifiedZip = true
        XCTAssertEqual(vm.suggestedExportFilename(for: .chatgptUnified), "codebridge-unified-1.0.23.zip")

        // 1. Export Gemini Skills (does not send app_id).
        vm.exportClientPackage(kind: .geminiSkills, outputPath: "/tmp/skills.zip")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) {
            geminiDone.fulfill()
        }
        wait(for: [geminiDone], timeout: 2.0)

        XCTAssertEqual(captured.params.count, 1)
        XCTAssertEqual(captured.params[0].kind, "gemini_skills")
        XCTAssertEqual(captured.params[0].mcp_url, "https://cb.edynasty.asia/mcp")
        XCTAssertNil(captured.params[0].app_id)
        XCTAssertEqual(vm.lastExportedPackage?.output_path, "/tmp/skills.zip")
        XCTAssertFalse(vm.pluginExportFeedbackIsError)

        // 2. Export Full ChatGPT Plugin with custom URL input normalized to /mcp.
        vm.pluginExportMCPURLInput = "cb.custom.test"
        vm.pluginExportAppIDInput = "asdk_app_custom123"
        vm.exportClientPackage(kind: .chatgptPlugin, outputPath: "/tmp/plugin.zip")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) {
            pluginDone.fulfill()
        }
        wait(for: [pluginDone], timeout: 2.0)

        XCTAssertEqual(captured.params.count, 2)
        XCTAssertEqual(captured.params[1].kind, "chatgpt_plugin")
        XCTAssertEqual(captured.params[1].mcp_url, "https://cb.custom.test/mcp")
        XCTAssertEqual(captured.params[1].app_id, "asdk_app_custom123")
        XCTAssertEqual(vm.lastExportedPackage?.output_path, "/tmp/plugin.zip")
        XCTAssertFalse(vm.pluginExportFeedbackIsError)

        // 3. Full plugin fails validation cleanly when no HTTPS URL is available.
        vm.cfTunnelStatus = nil
        vm.embeddedHubStatus = nil
        vm.pluginExportMCPURLInput = ""
        vm.exportClientPackage(kind: .chatgptPlugin, outputPath: "/tmp/missing-url.zip")
        XCTAssertTrue(vm.pluginExportFeedbackIsError)
        XCTAssertEqual(captured.params.count, 2)
    }
}
