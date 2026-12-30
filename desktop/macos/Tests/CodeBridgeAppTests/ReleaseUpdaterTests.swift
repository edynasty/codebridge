import CryptoKit
import Foundation
import XCTest
@testable import CodeBridgeApp

final class ReleaseUpdaterTests: XCTestCase {

    func testSemVerComparisonMatchesReleasePolicy() {
        XCTAssertEqual(ReleaseVersion.compare("0.5.2", "v0.5.3"), -1)
        XCTAssertEqual(ReleaseVersion.compare("v0.5.3", "v0.5.3"), 0)
        XCTAssertEqual(ReleaseVersion.compare("0.5.3", "v0.5.2"), 1)
        XCTAssertEqual(ReleaseVersion.compare("0.5.3-c212ea1", "v0.5.3"), 0)
        XCTAssertEqual(ReleaseVersion.compare("0.5.3-c212ea1", "v0.5.4"), -1)
        XCTAssertEqual(ReleaseVersion.compare("0.5.3-rc.1", "v0.5.3"), -1)
        XCTAssertEqual(ReleaseVersion.compare("0.1.0-phase0", "v0.5.2"), -1)
        XCTAssertEqual(ReleaseVersion.compare("dev", "v0.5.2"), -1)
        XCTAssertTrue(ReleaseVersion.isNewer(current: "0.5.2", latest: "v0.5.3"))
        XCTAssertFalse(ReleaseVersion.isNewer(current: "0.5.3", latest: "v0.5.2"))
    }

    func testExtractTagAndSHA256SumsParsing() {
        let base = URL(string: "https://github.com/edynasty/codebridge")!
        XCTAssertEqual(
            ReleaseUpdater.extractTag(fromLocation: "https://github.com/edynasty/codebridge/releases/tag/v0.5.4", baseURL: base),
            "v0.5.4"
        )
        XCTAssertEqual(
            ReleaseUpdater.extractTag(fromLocation: "/edynasty/codebridge/releases/tag/v0.6.0-rc.1", baseURL: base),
            "v0.6.0-rc.1"
        )
        XCTAssertNil(ReleaseUpdater.extractTag(fromLocation: "/edynasty/codebridge/releases", baseURL: base))

        let goodHash = String(repeating: "a", count: 64)
        let badTraversal = String(repeating: "b", count: 64)
        let rawSums = """
        # comment
        \(goodHash)  CodeBridge_v0.6.0_darwin_arm64.dmg
        \(badTraversal)  ../evil.dmg
        short  ignored.dmg
        """
        let parsed = ReleaseUpdater.parseSHA256Sums(rawSums)
        XCTAssertEqual(parsed["CodeBridge_v0.6.0_darwin_arm64.dmg"], goodHash)
        XCTAssertNil(parsed["../evil.dmg"])
        XCTAssertEqual(parsed.count, 1)
    }

    func testMacAssetSelectionRespectsCodeSigningBoundary() {
        let repo = URL(string: "https://github.com/edynasty/codebridge")!
        let h1 = String(repeating: "1", count: 64)
        let h2 = String(repeating: "2", count: 64)
        let h3 = String(repeating: "3", count: 64)

        // 1) Signed DMG published -> direct atomic swap for signed writable app.
        let signedRes = ReleaseUpdater.selectMacAsset(
            repoURL: repo,
            tag: "v0.6.0",
            arch: "arm64",
            isCurrentAppSigned: true,
            isBundleWritableApp: true,
            sums: [
                "CodeBridge_v0.6.0_darwin_arm64.dmg": h1,
                "CodeBridge_v0.6.0_darwin_arm64_unsigned-dev.dmg": h2,
            ]
        )
        XCTAssertEqual(signedRes.mode, .directAppSwap)
        XCTAssertEqual(signedRes.asset?.name, "CodeBridge_v0.6.0_darwin_arm64.dmg")
        XCTAssertEqual(signedRes.asset?.isSignedBundle, true)

        // 2) Only unsigned-dev published + current app is SIGNED without matching local cert -> never silently overwrite!
        let mismatchRes = ReleaseUpdater.selectMacAsset(
            repoURL: repo,
            tag: "v0.6.0",
            arch: "arm64",
            isCurrentAppSigned: true,
            isBundleWritableApp: true,
            sums: [
                "CodeBridge_v0.6.0_darwin_arm64_unsigned-dev.dmg": h2,
                "CodeBridge_v0.6.0_darwin_arm64_unsigned-dev.zip": h3,
            ],
            hasMatchingLocalSigningIdentity: false
        )
        XCTAssertEqual(mismatchRes.mode, .signedMismatchDownloadOnly)
        XCTAssertEqual(mismatchRes.asset?.name, "CodeBridge_v0.6.0_darwin_arm64_unsigned-dev.dmg")
        XCTAssertEqual(mismatchRes.asset?.isSignedBundle, false)
        XCTAssertFalse(mismatchRes.mode.supportsDirectUpdate)

        // 2b) Only unsigned-dev published + current app is SIGNED WITH matching local Apple cert (Option A) -> direct auto-resign via .zip!
        let resignRes = ReleaseUpdater.selectMacAsset(
            repoURL: repo,
            tag: "v0.6.0",
            arch: "arm64",
            isCurrentAppSigned: true,
            isBundleWritableApp: true,
            sums: [
                "CodeBridge_v0.6.0_darwin_arm64_unsigned-dev.dmg": h2,
                "CodeBridge_v0.6.0_darwin_arm64_unsigned-dev.zip": h3,
            ],
            hasMatchingLocalSigningIdentity: true
        )
        XCTAssertEqual(resignRes.mode, .directResignAndSwap)
        XCTAssertEqual(resignRes.asset?.name, "CodeBridge_v0.6.0_darwin_arm64_unsigned-dev.zip")
        XCTAssertTrue(resignRes.mode.supportsDirectUpdate)

        // 3) Unsigned-dev published + current app is ALSO unsigned-dev -> direct swap via .zip.
        let unsignedSwapRes = ReleaseUpdater.selectMacAsset(
            repoURL: repo,
            tag: "v0.6.0",
            arch: "arm64",
            isCurrentAppSigned: false,
            isBundleWritableApp: true,
            sums: [
                "CodeBridge_v0.6.0_darwin_arm64_unsigned-dev.dmg": h2,
                "CodeBridge_v0.6.0_darwin_arm64_unsigned-dev.zip": h3,
            ]
        )
        XCTAssertEqual(unsignedSwapRes.mode, .directAppSwap)
        XCTAssertEqual(unsignedSwapRes.asset?.name, "CodeBridge_v0.6.0_darwin_arm64_unsigned-dev.zip")
        XCTAssertTrue(unsignedSwapRes.mode.supportsDirectUpdate)
    }

    func testParseCodeSigningIdentitiesPrioritizesDeveloperIDAndAppleDevelopment() {
        let sample = """
          1) AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA "Apple Development: dev@example.com (ABC1234567)"
          2) BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB "Developer ID Application: Example Corp (TEAM999999)"
          3) CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC "Self Signed Cert"
             3 valid identities found
        """
        let parsed = ReleaseUpdater.parseCodeSigningIdentities(sample)
        XCTAssertEqual(parsed.count, 2)
        XCTAssertEqual(parsed[0].sha1, "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB")
        XCTAssertEqual(parsed[1].sha1, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
    }

    func testCheckLatestReleaseSelectsAutoResignWhenMatchingLocalIdentityExists() async throws {
        let hZip = String(repeating: "c", count: 64)
        let zipName = "CodeBridge_v0.8.0_darwin_arm64_unsigned-dev.zip"

        MockReleaseURLProtocol.reset()
        MockReleaseURLProtocol.handler = { req in
            guard let url = req.url else { throw URLError(.badURL) }
            switch url.path {
            case "/edynasty/codebridge/releases/latest":
                let resp = HTTPURLResponse(
                    url: url,
                    statusCode: 302,
                    httpVersion: "HTTP/1.1",
                    headerFields: ["Location": "https://github.com/edynasty/codebridge/releases/tag/v0.8.0"]
                )!
                return (resp, Data())
            case "/edynasty/codebridge/releases/download/v0.8.0/SHA256SUMS":
                let resp = HTTPURLResponse(url: url, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: nil)!
                return (resp, Data("\(hZip)  \(zipName)\n".utf8))
            default:
                let resp = HTTPURLResponse(url: url, statusCode: 404, httpVersion: "HTTP/1.1", headerFields: nil)!
                return (resp, Data())
            }
        }

        let cfg = URLSessionConfiguration.ephemeral
        cfg.protocolClasses = [MockReleaseURLProtocol.self]
        let tmpDir = FileManager.default.temporaryDirectory.appendingPathComponent("cb-resign-test-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: tmpDir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: tmpDir) }
        let fakeApp = tmpDir.appendingPathComponent("CodeBridge.app", isDirectory: true)
        try FileManager.default.createDirectory(at: fakeApp, withIntermediateDirectories: true)

        let expectedIdentity = LocalSigningIdentity(
            sha1: "B1DB75FAC36735E9BE6B1D0FA7A96BB60FD79649",
            commonName: "Apple Development: test@example.com (QC2AU8UDY6)",
            teamID: "HXAV5ALQQG"
        )
        let updater = ReleaseUpdater(
            repoURLString: "https://github.com/edynasty/codebridge",
            currentVersion: "0.5.4",
            arch: "arm64",
            isCurrentAppSigned: true,
            currentAppTeamID: "HXAV5ALQQG",
            currentAppBundleURL: fakeApp,
            sessionConfiguration: cfg,
            downloadsDirectory: tmpDir,
            signingIdentityResolver: { team in
                team == "HXAV5ALQQG" ? expectedIdentity : nil
            }
        )

        let check = try await updater.checkLatestRelease()
        XCTAssertEqual(check.installMode, .directResignAndSwap)
        XCTAssertEqual(check.resignIdentity, expectedIdentity)
        XCTAssertEqual(check.asset?.name, zipName)
    }

    func testCheckAndDownloadDirectlyWithoutGitHubAPI() async throws {
        let payload = Data("fake-dmg-payload-bytes-for-sha256-test".utf8)
        let goodHash = SHA256.hash(data: payload).map { String(format: "%02x", $0) }.joined()
        let assetName = "CodeBridge_v0.7.0_darwin_arm64.dmg"

        MockReleaseURLProtocol.reset()
        MockReleaseURLProtocol.handler = { req in
            guard let url = req.url else {
                throw URLError(.badURL)
            }
            XCTAssertFalse(url.host?.contains("api.github.com") == true, "Must never call GitHub API")
            switch url.path {
            case "/edynasty/codebridge/releases/latest":
                let resp = HTTPURLResponse(
                    url: url,
                    statusCode: 302,
                    httpVersion: "HTTP/1.1",
                    headerFields: ["Location": "https://github.com/edynasty/codebridge/releases/tag/v0.7.0"]
                )!
                return (resp, Data())
            case "/edynasty/codebridge/releases/download/v0.7.0/SHA256SUMS":
                let resp = HTTPURLResponse(url: url, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: nil)!
                return (resp, Data("\(goodHash)  \(assetName)\n".utf8))
            case "/edynasty/codebridge/releases/download/v0.7.0/\(assetName)":
                let resp = HTTPURLResponse(
                    url: url,
                    statusCode: 200,
                    httpVersion: "HTTP/1.1",
                    headerFields: ["Content-Length": "\(payload.count)"]
                )!
                return (resp, MockReleaseURLProtocol.serveCorrupted ? Data("tampered".utf8) : payload)
            case "/edynasty/codebridge/releases.atom":
                let atom = """
                <?xml version="1.0" encoding="UTF-8"?>
                <feed xmlns="http://www.w3.org/2005/Atom">
                  <entry>
                    <id>tag:github.com,2008:Repository/1/v0.7.0</id>
                    <updated>2026-12-30T08:00:00Z</updated>
                    <link rel="alternate" type="text/html" href="https://github.com/edynasty/codebridge/releases/tag/v0.7.0"/>
                    <title>CodeBridge v0.7.0</title>
                    <content type="html">&lt;p&gt;Direct release update support.&lt;/p&gt;</content>
                  </entry>
                </feed>
                """
                let resp = HTTPURLResponse(url: url, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: nil)!
                return (resp, Data(atom.utf8))
            default:
                let resp = HTTPURLResponse(url: url, statusCode: 404, httpVersion: "HTTP/1.1", headerFields: nil)!
                return (resp, Data())
            }
        }

        let cfg = URLSessionConfiguration.ephemeral
        cfg.protocolClasses = [MockReleaseURLProtocol.self]

        let tmpDir = FileManager.default.temporaryDirectory.appendingPathComponent("cb-rel-test-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: tmpDir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: tmpDir) }

        let fakeApp = tmpDir.appendingPathComponent("CodeBridge.app", isDirectory: true)
        try FileManager.default.createDirectory(at: fakeApp, withIntermediateDirectories: true)

        let updater = ReleaseUpdater(
            repoURLString: "https://github.com/edynasty/codebridge",
            currentVersion: "0.5.3",
            arch: "arm64",
            isCurrentAppSigned: true,
            currentAppBundleURL: fakeApp,
            sessionConfiguration: cfg,
            downloadsDirectory: tmpDir
        )

        let check = try await updater.checkLatestRelease()
        XCTAssertEqual(check.latestTag, "v0.7.0")
        XCTAssertTrue(check.updateAvailable)
        XCTAssertEqual(check.installMode, .directAppSwap)
        XCTAssertEqual(check.asset?.name, assetName)
        XCTAssertEqual(check.releaseNotes, "Direct release update support.")

        // 1) Valid SHA-256 download succeeds.
        let downloaded = try await updater.downloadAndVerify(
            asset: try XCTUnwrap(check.asset),
            destinationDirectory: tmpDir,
            onProgress: { _, _ in }
        )
        XCTAssertEqual(try Data(contentsOf: downloaded), payload)

        // 2) Tampered bytes must fail SHA-256 verification.
        MockReleaseURLProtocol.serveCorrupted = true
        do {
            _ = try await updater.downloadAndVerify(
                asset: try XCTUnwrap(check.asset),
                destinationDirectory: tmpDir.appendingPathComponent("corrupt", isDirectory: true),
                onProgress: { _, _ in }
            )
            XCTFail("Expected checksum mismatch error")
        } catch let err as ReleaseUpdaterError {
            if case .checksumMismatch = err {
                // expected
            } else {
                XCTFail("Unexpected ReleaseUpdaterError: \(err)")
            }
        }
    }
}

private final class MockReleaseURLProtocol: URLProtocol {
    static var handler: ((URLRequest) throws -> (HTTPURLResponse, Data))?
    static var serveCorrupted = false

    static func reset() {
        handler = nil
        serveCorrupted = false
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        guard let handler = Self.handler else {
            client?.urlProtocol(self, didFailWithError: URLError(.unknown))
            return
        }
        do {
            let (resp, data) = try handler(request)
            client?.urlProtocol(self, didReceive: resp, cacheStoragePolicy: .notAllowed)
            if !data.isEmpty {
                client?.urlProtocol(self, didLoad: data)
            }
            client?.urlProtocolDidFinishLoading(self)
        } catch {
            client?.urlProtocol(self, didFailWithError: error)
        }
    }

    override func stopLoading() {}
}
