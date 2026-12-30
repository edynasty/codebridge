import XCTest
@testable import CodeBridgeApp

/// The installer must not drop operator configuration when it rewrites the
/// LaunchAgent: an app update used to erase hand-added tunnel environment
/// variables, proxy arguments and provider binaries.
final class LaunchAgentMergeTests: XCTestCase {
    private let generated = [
        "/Applications/CodeBridge.app/Contents/MacOS/../bin/codebridged", "run",
        "-data-dir", "/Users/me/Library/Application Support/CodeBridge",
        "-run-dir", "/Users/me/Library/Application Support/CodeBridge/run",
        "-log", "/Users/me/Library/Application Support/CodeBridge/logs/daemon.log",
    ]

    func testPreservesOperatorArgumentsAndDropsOwnedOnes() {
        let existing = [
            "/old/bin/codebridged", "run",
            "-data-dir", "/old/data",
            "-run-dir", "/old/run",
            "-runtime-db", "/old/runtime.db",
            "-mcp-socket", "/old/mcp.sock",
            "-tunnel-token-file", "/old/token",
            "-tunnel=true",
            "-tunnel-extra-arg=--control-plane.http-proxy=http://127.0.0.1:7897",
            "-agent-codex-binary", "/old/vendor/codex/bin/codex",
            "-log", "/old/daemon.log",
        ]
        let merged = LaunchAgentMerge.arguments(generated: generated, existing: existing)

        XCTAssertEqual(Array(merged.prefix(generated.count)), generated)
        let tail = Array(merged.dropFirst(generated.count))
        XCTAssertEqual(tail, [
            "-tunnel-extra-arg=--control-plane.http-proxy=http://127.0.0.1:7897",
            "-agent-codex-binary", "/old/vendor/codex/bin/codex",
        ])
        // Owned flags appear once, with the generated value only.
        XCTAssertEqual(merged.filter { $0 == "-data-dir" }.count, 1)
        XCTAssertFalse(merged.contains("/old/data"))
        XCTAssertFalse(merged.contains("-tunnel=true"))
    }

    func testPreservesOperatorEnvironmentAndReplacesOwnedKeys() {
        let merged = LaunchAgentMerge.environment(
            generated: ["CODEBRIDGE_APP_TEAM_ID": "HXAV5ALQQG", "CODEBRIDGE_APP_BUNDLE_ID": "com.codebridge.app"],
            existing: [
                "CODEBRIDGE_APP_TEAM_ID": "STALE",
                "CODEBRIDGE_TUNNEL_BINARY": "/opt/tunnel-client",
                "CODEBRIDGE_TUNNEL_CONTROL_PLANE_TUNNEL_ID": "tunnel_abc",
                "CODEBRIDGE_TUNNEL_CONTROL_PLANE_API_KEY_FILE": "/private/api-key",
                "CODEBRIDGE_TUNNEL_TOKEN_FILE": "/run/tunnel-token",
                "TUNNEL_CLIENT_CONFIG": "/private/tunnel-client.yaml",
            ])
        XCTAssertEqual(merged["CODEBRIDGE_APP_TEAM_ID"], "HXAV5ALQQG")
        XCTAssertEqual(merged["CODEBRIDGE_TUNNEL_CONTROL_PLANE_TUNNEL_ID"], "tunnel_abc")
        XCTAssertEqual(merged["CODEBRIDGE_TUNNEL_CONTROL_PLANE_API_KEY_FILE"], "/private/api-key")
        XCTAssertEqual(merged["CODEBRIDGE_TUNNEL_BINARY"], "/opt/tunnel-client")
        XCTAssertEqual(merged["TUNNEL_CLIENT_CONFIG"], "/private/tunnel-client.yaml")
    }

    func testFirstInstallHasNothingToMerge() {
        XCTAssertEqual(LaunchAgentMerge.arguments(generated: generated, existing: []), generated)
        XCTAssertEqual(LaunchAgentMerge.environment(generated: ["A": "1"], existing: [:]), ["A": "1"])
        // A plist without a `run` argument (foreign content) never leaks into ours.
        XCTAssertEqual(LaunchAgentMerge.arguments(generated: generated, existing: ["/bin/sh", "-c", "echo"]), generated)
    }

    func testSwitchingBetweenSignedAndUnsignedPurgesStaleAuthKeys() {
        // Signed install must purge any stale CODEBRIDGE_ALLOW_UNSIGNED_APP while preserving operator tunnel vars.
        let toSigned = LaunchAgentMerge.environment(
            generated: ["CODEBRIDGE_APP_TEAM_ID": "HXAV5ALQQG", "CODEBRIDGE_APP_BUNDLE_ID": "com.codebridge.app"],
            existing: [
                "CODEBRIDGE_ALLOW_UNSIGNED_APP": "1",
                "CODEBRIDGE_TUNNEL_BINARY": "/opt/tunnel-client",
            ]
        )
        XCTAssertEqual(toSigned["CODEBRIDGE_APP_TEAM_ID"], "HXAV5ALQQG")
        XCTAssertNil(toSigned["CODEBRIDGE_ALLOW_UNSIGNED_APP"])
        XCTAssertEqual(toSigned["CODEBRIDGE_TUNNEL_BINARY"], "/opt/tunnel-client")

        // Unsigned-dev install must purge any stale CODEBRIDGE_APP_TEAM_ID while preserving operator tunnel vars.
        let toUnsigned = LaunchAgentMerge.environment(
            generated: ["CODEBRIDGE_ALLOW_UNSIGNED_APP": "1", "CODEBRIDGE_APP_BUNDLE_ID": "com.codebridge.app"],
            existing: [
                "CODEBRIDGE_APP_TEAM_ID": "HXAV5ALQQG",
                "CODEBRIDGE_TUNNEL_BINARY": "/opt/tunnel-client",
            ]
        )
        XCTAssertEqual(toUnsigned["CODEBRIDGE_ALLOW_UNSIGNED_APP"], "1")
        XCTAssertNil(toUnsigned["CODEBRIDGE_APP_TEAM_ID"])
        XCTAssertEqual(toUnsigned["CODEBRIDGE_TUNNEL_BINARY"], "/opt/tunnel-client")
    }
}
