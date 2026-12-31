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
        let geminiDirDone = expectation(description: "gemini dir export completed")
        let pluginDone = expectation(description: "plugin export completed")

        let vm = DesktopWorkspaceViewModel(
            exportPackageAction: { params in
                captured.params.append(params)
                let res = HubExportPackageResult(
                    kind: params.kind,
                    outputPath: params.output_path,
                    sizeBytes: 331_000,
                    sha256: String(repeating: "a", count: 64),
                    fileCount: 9,
                    skills: ["codebridge-agent", "codebridge-browser", "codebridge-code", "codebridge-desktop", "codebridge-messaging", "codebridge-projects", "codebridge-setup"],
                    version: params.version ?? "1.0.25",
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
        XCTAssertEqual(vm.suggestedExportFilename(for: .geminiSkills), "codebridge-gemini-skills-1.0.25.zip")
        XCTAssertEqual(vm.suggestedExportFilename(for: .geminiSkillsDir), "codebridge")
        XCTAssertEqual(DesktopWorkspaceViewModel.resolvedGeminiSkillFolderPath(selectedDir: "/tmp/Downloads"), "/tmp/Downloads/codebridge")
        XCTAssertEqual(DesktopWorkspaceViewModel.resolvedGeminiSkillFolderPath(selectedDir: "/tmp/Downloads/"), "/tmp/Downloads/codebridge")
        XCTAssertEqual(DesktopWorkspaceViewModel.resolvedGeminiSkillFolderPath(selectedDir: "/tmp/Downloads/codebridge"), "/tmp/Downloads/codebridge")
        XCTAssertEqual(DesktopWorkspaceViewModel.resolvedGeminiSkillFolderPath(selectedDir: "/tmp/Downloads/codebridge/"), "/tmp/Downloads/codebridge")
        XCTAssertEqual(vm.suggestedExportFilename(for: .chatgptUnified), "codebridge-unified-1.0.25.tar.gz")
        vm.pluginExportFormatUnifiedZip = true
        XCTAssertEqual(vm.suggestedExportFilename(for: .chatgptUnified), "codebridge-unified-1.0.25.zip")

        // 1. Export Gemini Skills ZIP (does not send app_id).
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

        // 1b. Export Gemini Skill folder directly (does not send app_id or plugin_name).
        vm.pluginExportAppIDInput = "asdk_app_should_not_leak"
        vm.pluginExportPluginNameInput = "ignored-plugin"
        vm.exportClientPackage(kind: .geminiSkillsDir, outputPath: "/tmp/Downloads/codebridge")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) {
            geminiDirDone.fulfill()
        }
        wait(for: [geminiDirDone], timeout: 2.0)

        XCTAssertEqual(captured.params.count, 2)
        XCTAssertEqual(captured.params[1].kind, "gemini_skills_dir")
        XCTAssertEqual(captured.params[1].output_path, "/tmp/Downloads/codebridge")
        XCTAssertEqual(captured.params[1].mcp_url, "https://cb.edynasty.asia/mcp")
        XCTAssertNil(captured.params[1].app_id)
        XCTAssertNil(captured.params[1].plugin_name)
        XCTAssertEqual(vm.lastExportedPackage?.output_path, "/tmp/Downloads/codebridge")
        XCTAssertFalse(vm.pluginExportFeedbackIsError)
        XCTAssertTrue(vm.pluginExportFeedback?.contains("codebridge") == true)

        // 2. Export Full ChatGPT Plugin with custom URL input normalized to /mcp.
        vm.pluginExportMCPURLInput = "cb.custom.test"
        vm.pluginExportAppIDInput = "asdk_app_custom123"
        vm.pluginExportPluginNameInput = ""
        vm.exportClientPackage(kind: .chatgptPlugin, outputPath: "/tmp/plugin.zip")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) {
            pluginDone.fulfill()
        }
        wait(for: [pluginDone], timeout: 2.0)

        XCTAssertEqual(captured.params.count, 3)
        XCTAssertEqual(captured.params[2].kind, "chatgpt_plugin")
        XCTAssertEqual(captured.params[2].mcp_url, "https://cb.custom.test/mcp")
        XCTAssertEqual(captured.params[2].app_id, "asdk_app_custom123")
        XCTAssertEqual(vm.lastExportedPackage?.output_path, "/tmp/plugin.zip")
        XCTAssertFalse(vm.pluginExportFeedbackIsError)

        // 3. Full plugin fails validation cleanly when no HTTPS URL is available.
        vm.cfTunnelStatus = nil
        vm.embeddedHubStatus = nil
        vm.pluginExportMCPURLInput = ""
        vm.exportClientPackage(kind: .chatgptPlugin, outputPath: "/tmp/missing-url.zip")
        XCTAssertTrue(vm.pluginExportFeedbackIsError)
        XCTAssertEqual(captured.params.count, 3)
    }

    @MainActor
    func testDeployAndExportGeminiChromeExtensionViewModelFlow() throws {
        let tempRoot = FileManager.default.temporaryDirectory
            .appendingPathComponent("cb-chrome-ext-test-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: tempRoot, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: tempRoot) }

        final class Captured: @unchecked Sendable {
            var params: [HubExportPackageParams] = []
        }
        let captured = Captured()
        let deployDone = expectation(description: "chrome ext local deploy completed")
        let zipDone = expectation(description: "chrome ext zip export completed")

        let vm = DesktopWorkspaceViewModel(
            exportPackageAction: { params in
                captured.params.append(params)
                if params.kind == ClientPackageExportKind.geminiChromeExtDir.rawValue {
                    let dirURL = URL(fileURLWithPath: params.output_path, isDirectory: true)
                    try? FileManager.default.createDirectory(at: dirURL, withIntermediateDirectories: true)
                    let manifest = #"{"manifest_version":3,"name":"CodeBridge Gemini Guardian","version":"0.1.0"}"#
                    try? manifest.data(using: .utf8)?.write(to: dirURL.appendingPathComponent("manifest.json"))
                }
                let res = HubExportPackageResult(
                    kind: params.kind,
                    outputPath: params.output_path,
                    sizeBytes: 32_000,
                    sha256: String(repeating: "b", count: 64),
                    fileCount: 12,
                    skills: [],
                    version: "0.1.0",
                    appID: nil,
                    mcpURL: nil
                )
                return DaemonClient.HubExportPackageOutcome(result: res, error: nil)
            }
        )
        let installDir = tempRoot.appendingPathComponent("extensions/gemini-auto-allow", isDirectory: true).path
        vm.chromeExtensionInstallPathOverride = installDir
        vm.refreshChromeExtensionInstallStatus()
        XCTAssertNil(vm.chromeExtensionInstalledVersion)
        XCTAssertEqual(vm.suggestedExportFilename(for: .geminiChromeExt), "codebridge-gemini-guardian-0.1.0.zip")
        XCTAssertEqual(vm.suggestedExportFilename(for: .geminiChromeExtDir), "gemini-auto-allow")

        vm.deployGeminiChromeExtensionLocally(revealOnSuccess: false)
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) {
            deployDone.fulfill()
        }
        wait(for: [deployDone], timeout: 2.0)

        XCTAssertEqual(captured.params.count, 1)
        XCTAssertEqual(captured.params[0].kind, "gemini_chrome_ext_dir")
        XCTAssertEqual(captured.params[0].output_path, installDir)
        XCTAssertNil(captured.params[0].mcp_url)
        XCTAssertNil(captured.params[0].app_id)
        XCTAssertEqual(vm.chromeExtensionInstalledVersion, "0.1.0")
        XCTAssertFalse(vm.pluginExportFeedbackIsError)

        vm.exportClientPackage(kind: .geminiChromeExt, outputPath: tempRoot.appendingPathComponent("ext.zip").path, revealOnSuccess: false)
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) {
            zipDone.fulfill()
        }
        wait(for: [zipDone], timeout: 2.0)

        XCTAssertEqual(captured.params.count, 2)
        XCTAssertEqual(captured.params[1].kind, "gemini_chrome_ext")
        XCTAssertNil(captured.params[1].mcp_url)
        XCTAssertFalse(vm.pluginExportFeedbackIsError)
    }
}
