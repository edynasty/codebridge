import AppKit
import CodeBridgeIPC
import CryptoKit
import Foundation
import Security

/// SemVer parser and comparator shared by the macOS direct-release updater.
/// Mirrors `internal/updater/version.go` so macOS, Windows, and Linux agree on
/// version ordering (including local `0.5.3-c212ea1` git-SHA builds).
enum ReleaseVersion {
    struct Parsed: Equatable {
        let major: Int
        let minor: Int
        let patch: Int
        let preRelease: String
        let valid: Bool
    }

    static func normalize(_ raw: String) -> String {
        var s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        if s.hasPrefix("v") || s.hasPrefix("V") {
            s.removeFirst()
        }
        return s.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    static func parse(_ raw: String) -> Parsed {
        var s = normalize(raw)
        if s.isEmpty || s.caseInsensitiveCompare("dev") == .orderedSame {
            return Parsed(major: 0, minor: 0, patch: 0, preRelease: "", valid: false)
        }
        if let plus = s.firstIndex(of: "+") {
            s = String(s[..<plus])
        }
        var pre = ""
        if let dash = s.firstIndex(of: "-") {
            pre = String(s[s.index(after: dash)...]).trimmingCharacters(in: .whitespacesAndNewlines)
            s = String(s[..<dash])
        }
        let parts = s.split(separator: ".", omittingEmptySubsequences: false)
        guard parts.count == 2 || parts.count == 3,
              let major = Int(parts[0]), major >= 0,
              let minor = Int(parts[1]), minor >= 0 else {
            return Parsed(major: 0, minor: 0, patch: 0, preRelease: "", valid: false)
        }
        let patch: Int
        if parts.count == 3 {
            guard let p = Int(parts[2]), p >= 0 else {
                return Parsed(major: 0, minor: 0, patch: 0, preRelease: "", valid: false)
            }
            patch = p
        } else {
            patch = 0
        }
        if isGitCommitSuffix(pre) {
            pre = ""
        }
        return Parsed(major: major, minor: minor, patch: patch, preRelease: pre, valid: true)
    }

    private static func isGitCommitSuffix(_ s: String) -> Bool {
        guard s.count >= 7 && s.count <= 40 else { return false }
        return s.utf8.allSatisfy { b in
            (b >= 48 && b <= 57) || (b >= 65 && b <= 70) || (b >= 97 && b <= 102)
        }
    }

    /// Returns -1 if current < latest, 0 if equal, +1 if current > latest.
    static func compare(_ current: String, _ latest: String) -> Int {
        let a = parse(current)
        let b = parse(latest)
        if !a.valid && !b.valid { return 0 }
        if !a.valid { return -1 }
        if !b.valid { return 1 }
        if a.major != b.major { return a.major < b.major ? -1 : 1 }
        if a.minor != b.minor { return a.minor < b.minor ? -1 : 1 }
        if a.patch != b.patch { return a.patch < b.patch ? -1 : 1 }
        if a.preRelease == b.preRelease { return 0 }
        if a.preRelease.isEmpty { return 1 }
        if b.preRelease.isEmpty { return -1 }
        return comparePreRelease(a.preRelease, b.preRelease)
    }

    static func isNewer(current: String, latest: String) -> Bool {
        compare(current, latest) < 0
    }

    private static func comparePreRelease(_ a: String, _ b: String) -> Int {
        let pa = a.split(separator: ".")
        let pb = b.split(separator: ".")
        let count = min(pa.count, pb.count)
        for i in 0..<count {
            if pa[i] == pb[i] { continue }
            let ai = Int(pa[i])
            let bi = Int(pb[i])
            switch (ai, bi) {
            case let (x?, y?):
                return x < y ? -1 : 1
            case (_?, nil):
                return -1
            case (nil, _?):
                return 1
            case (nil, nil):
                let cmp = pa[i].lowercased().compare(pb[i].lowercased())
                if cmp == .orderedAscending { return -1 }
                if cmp == .orderedDescending { return 1 }
            }
        }
        if pa.count == pb.count { return 0 }
        return pa.count < pb.count ? -1 : 1
    }
}

struct ReleaseAssetInfo: Equatable, Sendable {
    let name: String
    let downloadURL: URL
    let sha256: String?
    let isSignedBundle: Bool
}

struct LocalSigningIdentity: Equatable, Sendable {
    let sha1: String
    let commonName: String
    let teamID: String
}

enum ReleaseInstallMode: Equatable, Sendable {
    /// Full 1-click download, SHA-256 verification, atomic `.app` swap, and relaunch.
    case directAppSwap
    /// Running app is genuinely Apple-signed (e.g. free Apple Development cert) and
    /// the release ships an `unsigned-dev` package, AND this Mac's Keychain holds a
    /// valid signing identity with the exact same Team ID. Download verified `.zip`,
    /// patch Info.plist, sign nested-first locally, strictly verify, swap, and relaunch
    /// while preserving macOS TCC grants and signed Host IPC.
    case directResignAndSwap
    /// Running app is genuinely Apple-signed while the release only ships an
    /// `unsigned-dev` bundle and no matching local certificate is available in Keychain.
    /// Never silently downgrade a signed app; download verified DMG to ~/Downloads + show
    /// signed rebuild command.
    case signedMismatchDownloadOnly
    /// Running from a non-writable location (e.g. read-only DMG or swift run);
    /// download verified package to ~/Downloads and reveal in Finder.
    case downloadToDownloadsOnly
    /// Release contains no matching macOS asset for this architecture.
    case noMatchingAsset

    var supportsDirectUpdate: Bool {
        self == .directAppSwap || self == .directResignAndSwap
    }
}

struct ReleaseCheckResult: Equatable, Sendable {
    let currentVersion: String
    let latestTag: String
    let latestVersion: String
    let updateAvailable: Bool
    let aheadOfLatest: Bool
    let releaseURL: URL
    let publishedAt: String?
    let releaseTitle: String?
    let releaseNotes: String?
    let asset: ReleaseAssetInfo?
    let installMode: ReleaseInstallMode
    let resignIdentity: LocalSigningIdentity?
    let checkedAt: Date
}

enum ReleaseUpdatePhase: Equatable, Sendable {
    case idle
    case checking
    case upToDate(ReleaseCheckResult)
    case available(ReleaseCheckResult)
    case downloading(result: ReleaseCheckResult, bytesDownloaded: Int64, totalBytes: Int64)
    case verifying(ReleaseCheckResult)
    case resigning(ReleaseCheckResult)
    case installing(ReleaseCheckResult)
    case restarting(ReleaseCheckResult)
    case downloadedToFinder(result: ReleaseCheckResult, fileURL: URL)
    case failed(message: String, lastResult: ReleaseCheckResult?)

    var isBusy: Bool {
        switch self {
        case .checking, .downloading, .verifying, .resigning, .installing, .restarting:
            return true
        default:
            return false
        }
    }

    var latestResult: ReleaseCheckResult? {
        switch self {
        case .upToDate(let r), .available(let r), .verifying(let r), .resigning(let r), .installing(let r), .restarting(let r):
            return r
        case .downloading(let r, _, _):
            return r
        case .downloadedToFinder(let r, _):
            return r
        case .failed(_, let r):
            return r
        case .idle, .checking:
            return nil
        }
    }
}

enum ReleaseUpdaterError: LocalizedError {
    case invalidRepoURL(String)
    case blockedRedirect(String)
    case tagNotFound(String)
    case httpStatus(Int, String)
    case noMatchingAsset(String)
    case checksumMismatch(file: String, expected: String, actual: String)
    case downloadTooLarge
    case extractionFailed(String)
    case signatureInvalid(String)
    case installFailed(String)

    var errorDescription: String? {
        switch self {
        case .invalidRepoURL(let u):
            return "Invalid release repository URL: \(u)"
        case .blockedRedirect(let host):
            return "Blocked untrusted download redirect host: \(host)"
        case .tagNotFound(let detail):
            return "Could not resolve latest release tag: \(detail)"
        case .httpStatus(let code, let ctx):
            return "\(ctx) failed (HTTP \(code))"
        case .noMatchingAsset(let tag):
            return "Release \(tag) does not include a macOS package for this architecture."
        case .checksumMismatch(let file, let expected, let actual):
            return "SHA-256 verification failed for \(file) (expected \(expected.prefix(12))…, got \(actual.prefix(12))…)."
        case .downloadTooLarge:
            return "Downloaded release archive exceeded the safety size limit."
        case .extractionFailed(let msg):
            return "Failed to unpack release archive: \(msg)"
        case .signatureInvalid(let msg):
            return "Downloaded macOS app signature verification failed: \(msg)"
        case .installFailed(let msg):
            return "Failed to install update: \(msg)"
        }
    }
}

private final class NoRedirectSessionDelegate: NSObject, URLSessionTaskDelegate {
    func urlSession(
        _ session: URLSession,
        task: URLSessionTask,
        willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest,
        completionHandler: @escaping (URLRequest?) -> Void
    ) {
        completionHandler(nil)
    }
}

private final class SafeRedirectSessionDelegate: NSObject, URLSessionTaskDelegate {
    let baseURL: URL
    init(baseURL: URL) { self.baseURL = baseURL }

    func urlSession(
        _ session: URLSession,
        task: URLSessionTask,
        willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest,
        completionHandler: @escaping (URLRequest?) -> Void
    ) {
        guard let target = request.url, ReleaseUpdater.isAllowedURL(target, baseURL: baseURL) else {
            completionHandler(nil)
            return
        }
        completionHandler(request)
    }
}

/// Checks and installs CodeBridge updates directly from GitHub Releases without
/// ever calling `api.github.com` (zero GitHub API rate-limit usage).
final class ReleaseUpdater {
    static let defaultRepoURLString = "https://github.com/edynasty/codebridge"
    static let envRepoURLKey = "CODEBRIDGE_RELEASE_REPO_URL"
    static let maxDownloadBytes: Int64 = 512 * 1024 * 1024

    let repoURLString: String
    let currentVersion: String
    let arch: String
    let isCurrentAppSigned: Bool
    let currentAppTeamID: String?
    let currentAppBundleURL: URL
    let sessionConfiguration: URLSessionConfiguration
    let downloadsDirectory: URL
    let signingIdentityResolver: (@Sendable (String) -> LocalSigningIdentity?)

    init(
        repoURLString: String? = nil,
        currentVersion: String? = nil,
        arch: String? = nil,
        isCurrentAppSigned: Bool? = nil,
        currentAppTeamID: String? = nil,
        currentAppBundleURL: URL = Bundle.main.bundleURL,
        sessionConfiguration: URLSessionConfiguration = .ephemeral,
        downloadsDirectory: URL? = nil,
        signingIdentityResolver: (@Sendable (String) -> LocalSigningIdentity?)? = nil
    ) {
        let envRepo = ProcessInfo.processInfo.environment[Self.envRepoURLKey]?.trimmingCharacters(in: .whitespacesAndNewlines)
        let resolvedRepo = repoURLString ?? ((envRepo?.isEmpty == false) ? envRepo! : Self.defaultRepoURLString)
        self.repoURLString = resolvedRepo.hasSuffix("/") ? String(resolvedRepo.dropLast()) : resolvedRepo
        self.currentVersion = currentVersion
            ?? (Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String)
            ?? "0.1.0"
        if let arch {
            self.arch = arch
        } else {
            #if arch(arm64)
            self.arch = "arm64"
            #else
            self.arch = "amd64"
            #endif
        }

        let info = Bundle.main.infoDictionary ?? [:]
        if let isCurrentAppSigned {
            self.isCurrentAppSigned = isCurrentAppSigned
            if isCurrentAppSigned {
                self.currentAppTeamID = currentAppTeamID?.trimmingCharacters(in: .whitespacesAndNewlines).nilIfEmpty
            } else {
                self.currentAppTeamID = nil
            }
        } else if HostIPCPaths.isUnsignedDevBundle(info) {
            // Linker ad-hoc signatures on Apple Silicon are NOT genuine Apple Team signatures.
            self.isCurrentAppSigned = false
            self.currentAppTeamID = nil
        } else if HostIPCPaths.isSignedBundle(info) {
            self.isCurrentAppSigned = true
            let sealedTeam = (info[HostIPCPaths.sealedTeamIdentifierInfoKey] as? String)?
                .trimmingCharacters(in: .whitespacesAndNewlines).nilIfEmpty
            let liveTeam = PeerIdentity.signingIdentity(pid: getpid()).flatMap { id in
                id.isAdHoc ? nil : id.teamIdentifier?.trimmingCharacters(in: .whitespacesAndNewlines).nilIfEmpty
            }
            self.currentAppTeamID = currentAppTeamID?.trimmingCharacters(in: .whitespacesAndNewlines).nilIfEmpty
                ?? sealedTeam
                ?? liveTeam
        } else if let live = PeerIdentity.signingIdentity(pid: getpid()),
                  !live.isAdHoc,
                  let liveTeam = live.teamIdentifier?.trimmingCharacters(in: .whitespacesAndNewlines).nilIfEmpty {
            self.isCurrentAppSigned = true
            self.currentAppTeamID = currentAppTeamID?.trimmingCharacters(in: .whitespacesAndNewlines).nilIfEmpty ?? liveTeam
        } else {
            self.isCurrentAppSigned = false
            self.currentAppTeamID = nil
        }

        self.currentAppBundleURL = currentAppBundleURL
        self.sessionConfiguration = sessionConfiguration
        self.downloadsDirectory = downloadsDirectory
            ?? FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask).first
            ?? FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Downloads", isDirectory: true)
        self.signingIdentityResolver = signingIdentityResolver ?? { teamID in
            Self.findMatchingLocalSigningIdentity(forTeamID: teamID)
        }
    }

    // MARK: - URL & Parsing Helpers

    static func isLoopbackHTTP(_ url: URL) -> Bool {
        guard url.scheme?.lowercased() == "http", let host = url.host?.lowercased() else {
            return false
        }
        return host == "localhost" || host == "127.0.0.1" || host == "::1" || host == "[::1]"
    }

    static func isAllowedURL(_ target: URL, baseURL: URL) -> Bool {
        guard let host = target.host?.lowercased(), !host.isEmpty else { return false }
        let scheme = target.scheme?.lowercased() ?? ""
        if scheme != "https" {
            guard isLoopbackHTTP(baseURL), isLoopbackHTTP(target),
                  baseURL.host?.lowercased() == host,
                  baseURL.port == target.port else {
                return false
            }
        }
        let baseHost = baseURL.host?.lowercased() ?? ""
        if host == baseHost { return true }
        if host == "github.com" || host.hasSuffix(".github.com") { return true }
        if host == "githubusercontent.com" || host.hasSuffix(".githubusercontent.com") { return true }
        return false
    }

    static func extractTag(fromLocation location: String, baseURL: URL) -> String? {
        guard let resolved = URL(string: location, relativeTo: baseURL)?.absoluteURL else {
            return nil
        }
        return extractTag(fromPath: resolved.path)
    }

    static func extractTag(fromPath path: String) -> String? {
        let marker = "/releases/tag/"
        guard let range = path.range(of: marker) else { return nil }
        var rest = String(path[range.upperBound...])
        if let slash = rest.firstIndex(of: "/") {
            rest = String(rest[..<slash])
        }
        let decoded = (rest.removingPercentEncoding ?? rest).trimmingCharacters(in: .whitespacesAndNewlines)
        guard isValidTag(decoded) else { return nil }
        return decoded
    }

    static func isValidTag(_ tag: String) -> Bool {
        guard !tag.isEmpty, tag.count <= 64 else { return false }
        let regex = #"^[vV]?\d+\.\d+\.\d+(?:[-.+][0-9A-Za-z._-]+)?$"#
        return tag.range(of: regex, options: .regularExpression) != nil
    }

    static func parseSHA256Sums(_ text: String) -> [String: String] {
        var result: [String: String] = [:]
        for rawLine in text.split(whereSeparator: \.isNewline) {
            let line = rawLine.trimmingCharacters(in: .whitespacesAndNewlines)
            if line.isEmpty || line.hasPrefix("#") { continue }
            let fields = line.split(whereSeparator: \.isWhitespace)
            guard fields.count >= 2 else { continue }
            let sum = String(fields[0]).lowercased()
            guard sum.count == 64, sum.utf8.allSatisfy({ ($0 >= 48 && $0 <= 57) || ($0 >= 97 && $0 <= 102) }) else {
                continue
            }
            var name = String(fields[1])
            if name.hasPrefix("*") { name.removeFirst() }
            if name.hasPrefix("./") { name.removeFirst(2) }
            if name.isEmpty || name == "." || name == ".." || name.contains("/") || name.contains("\\") {
                continue
            }
            result[name] = sum
        }
        return result
    }

    static func selectMacAsset(
        repoURL: URL,
        tag: String,
        arch: String,
        isCurrentAppSigned: Bool,
        isBundleWritableApp: Bool,
        sums: [String: String],
        hasMatchingLocalSigningIdentity: Bool = false
    ) -> (asset: ReleaseAssetInfo?, mode: ReleaseInstallMode) {
        let encodedTag = tag.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? tag
        func makeAsset(_ name: String, signed: Bool) -> ReleaseAssetInfo? {
            guard let hash = sums[name] else { return nil }
            let encodedName = name.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? name
            guard let url = URL(string: "\(repoURL.absoluteString)/releases/download/\(encodedTag)/\(encodedName)") else {
                return nil
            }
            return ReleaseAssetInfo(name: name, downloadURL: url, sha256: hash, isSignedBundle: signed)
        }

        // 1. Prefer Developer ID signed DMG whenever published.
        let signedDMG = "CodeBridge_\(tag)_darwin_\(arch).dmg"
        if let asset = makeAsset(signedDMG, signed: true) {
            return (asset, isBundleWritableApp ? .directAppSwap : .downloadToDownloadsOnly)
        }

        // 2. Unsigned-dev release assets:
        //    - If the current app is signed AND the local Keychain has a valid signing identity
        //      matching the running app's exact Team ID (Option A), prefer .zip and auto-resign
        //      before atomic swap (preserving macOS TCC & signed Host IPC).
        //    - If the current app is signed with NO matching local cert, never downgrade silently;
        //      offer verified DMG download + signed rebuild command.
        //    - If the current app is ALSO unsigned-dev and writable, prefer .zip for fast 1-click swap.
        let unsignedZip = "CodeBridge_\(tag)_darwin_\(arch)_unsigned-dev.zip"
        let unsignedDMG = "CodeBridge_\(tag)_darwin_\(arch)_unsigned-dev.dmg"

        if isCurrentAppSigned {
            if isBundleWritableApp && hasMatchingLocalSigningIdentity,
               let asset = makeAsset(unsignedZip, signed: false) ?? makeAsset(unsignedDMG, signed: false) {
                return (asset, .directResignAndSwap)
            }
            if let asset = makeAsset(unsignedDMG, signed: false) ?? makeAsset(unsignedZip, signed: false) {
                return (asset, .signedMismatchDownloadOnly)
            }
        } else {
            if let asset = makeAsset(unsignedZip, signed: false) ?? makeAsset(unsignedDMG, signed: false) {
                return (asset, isBundleWritableApp ? .directAppSwap : .downloadToDownloadsOnly)
            }
        }
        return (nil, .noMatchingAsset)
    }

    // MARK: - Local Keychain Matching Signing Identity (Read-only, No Keychain Prompt)

    static func parseCodeSigningIdentities(_ output: String) -> [(sha1: String, commonName: String)] {
        var devIDs: [(String, String)] = []
        var appleDevs: [(String, String)] = []
        let pattern = #"^\s*\d+\)\s+([A-Fa-f0-9]{40})\s+"([^"]+)"(?:\s+\([^)]+\))?\s*$"#
        guard let regex = try? NSRegularExpression(pattern: pattern) else { return [] }
        for rawLine in output.split(whereSeparator: \.isNewline) {
            let line = String(rawLine)
            let range = NSRange(line.startIndex..<line.endIndex, in: line)
            guard let match = regex.firstMatch(in: line, range: range),
                  let shaRange = Range(match.range(at: 1), in: line),
                  let nameRange = Range(match.range(at: 2), in: line) else {
                continue
            }
            let sha1 = String(line[shaRange]).uppercased()
            let name = String(line[nameRange])
            if name.hasPrefix("Developer ID Application:") {
                devIDs.append((sha1, name))
            } else if name.hasPrefix("Apple Development:") {
                appleDevs.append((sha1, name))
            }
        }
        return devIDs + appleDevs
    }

    static func findMatchingLocalSigningIdentity(forTeamID expectedTeamID: String) -> LocalSigningIdentity? {
        let team = expectedTeamID.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !team.isEmpty else { return nil }
        guard let res = try? runProcess("/usr/bin/security", ["find-identity", "-v", "-p", "codesigning"]),
              res.exitCode == 0 else {
            return nil
        }
        let candidates = parseCodeSigningIdentities(res.stdout)
        guard !candidates.isEmpty else { return nil }

        let certTeamBySHA1 = keychainCertificateTeamsBySHA1()
        for candidate in candidates {
            if certTeamBySHA1[candidate.sha1] == team {
                return LocalSigningIdentity(sha1: candidate.sha1, commonName: candidate.commonName, teamID: team)
            }
        }
        return nil
    }

    private static func keychainCertificateTeamsBySHA1() -> [String: String] {
        let query: [CFString: Any] = [
            kSecClass: kSecClassCertificate,
            kSecReturnRef: true,
            kSecMatchLimit: kSecMatchLimitAll,
        ]
        var result: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &result) == errSecSuccess,
              let certs = result as? [SecCertificate] else {
            return [:]
        }
        var map: [String: String] = [:]
        let subjectKey = kSecOIDX509V1SubjectName as String
        let ouKey = kSecOIDOrganizationalUnitName as String
        let labelKey = kSecPropertyKeyLabel as String
        let valueKey = kSecPropertyKeyValue as String
        for cert in certs {
            let der = SecCertificateCopyData(cert) as Data
            let sha1 = Insecure.SHA1.hash(data: der).map { String(format: "%02X", $0) }.joined()
            guard let values = SecCertificateCopyValues(cert, [kSecOIDX509V1SubjectName] as CFArray, nil) as? [String: Any],
                  let subject = values[subjectKey] as? [String: Any],
                  let entries = subject[valueKey] as? [[String: Any]] else {
                continue
            }
            for entry in entries {
                if (entry[labelKey] as? String) == ouKey,
                   let ou = (entry[valueKey] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines),
                   !ou.isEmpty {
                    map[sha1] = ou
                    break
                }
            }
        }
        return map
    }

    static func parseAtomEntry(xmlData: Data, tag: String) -> (title: String?, publishedAt: String?, notes: String?)? {
        let parser = AtomReleaseParser(targetTag: tag)
        return parser.parse(data: xmlData)
    }

    private func isBundleWritableApp() -> Bool {
        guard currentAppBundleURL.pathExtension.lowercased() == "app" else {
            return false
        }
        let parentDir = currentAppBundleURL.deletingLastPathComponent()
        return FileManager.default.isWritableFile(atPath: parentDir.path)
            && FileManager.default.isWritableFile(atPath: currentAppBundleURL.path)
    }

    // MARK: - Direct Release Check (No GitHub API)

    func checkLatestRelease() async throws -> ReleaseCheckResult {
        guard let baseURL = URL(string: repoURLString), baseURL.host != nil else {
            throw ReleaseUpdaterError.invalidRepoURL(repoURLString)
        }
        guard baseURL.scheme?.lowercased() == "https" || Self.isLoopbackHTTP(baseURL) else {
            throw ReleaseUpdaterError.invalidRepoURL(repoURLString)
        }

        let tag = try await resolveLatestTag(baseURL: baseURL)
        let sums = try await fetchSHA256Sums(baseURL: baseURL, tag: tag)
        let writable = isBundleWritableApp()
        let matchedSigningIdentity: LocalSigningIdentity?
        if isCurrentAppSigned, writable, let teamID = currentAppTeamID, !teamID.isEmpty {
            matchedSigningIdentity = signingIdentityResolver(teamID)
        } else {
            matchedSigningIdentity = nil
        }
        let (asset, mode) = Self.selectMacAsset(
            repoURL: baseURL,
            tag: tag,
            arch: arch,
            isCurrentAppSigned: isCurrentAppSigned,
            isBundleWritableApp: writable,
            sums: sums,
            hasMatchingLocalSigningIdentity: matchedSigningIdentity != nil
        )

        let encodedTag = tag.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? tag
        let releaseURL = URL(string: "\(baseURL.absoluteString)/releases/tag/\(encodedTag)") ?? baseURL
        let cmp = ReleaseVersion.compare(currentVersion, tag)

        let atomMeta = await fetchAtomMetadata(baseURL: baseURL, tag: tag)
        return ReleaseCheckResult(
            currentVersion: currentVersion,
            latestTag: tag,
            latestVersion: ReleaseVersion.normalize(tag),
            updateAvailable: cmp < 0,
            aheadOfLatest: cmp > 0,
            releaseURL: releaseURL,
            publishedAt: atomMeta?.publishedAt,
            releaseTitle: atomMeta?.title,
            releaseNotes: atomMeta?.notes,
            asset: asset,
            installMode: mode,
            resignIdentity: mode == .directResignAndSwap ? matchedSigningIdentity : nil,
            checkedAt: Date()
        )
    }

    private func makeSession(delegate: URLSessionTaskDelegate?, timeout: TimeInterval) -> URLSession {
        let cfg = (sessionConfiguration.copy() as? URLSessionConfiguration) ?? .ephemeral
        cfg.timeoutIntervalForRequest = timeout
        cfg.requestCachePolicy = .reloadIgnoringLocalCacheData
        return URLSession(configuration: cfg, delegate: delegate, delegateQueue: nil)
    }

    private func resolveLatestTag(baseURL: URL) async throws -> String {
        guard let latestURL = URL(string: "\(baseURL.absoluteString)/releases/latest") else {
            throw ReleaseUpdaterError.invalidRepoURL(repoURLString)
        }
        let noRedirectDelegate = NoRedirectSessionDelegate()
        let session = makeSession(delegate: noRedirectDelegate, timeout: 15)
        defer { session.finishTasksAndInvalidate() }

        for method in ["HEAD", "GET"] {
            var req = URLRequest(url: latestURL)
            req.httpMethod = method
            req.setValue("CodeBridge-Updater/1.0", forHTTPHeaderField: "User-Agent")
            let (data, response) = try await session.data(for: req)
            guard let http = response as? HTTPURLResponse else {
                throw ReleaseUpdaterError.tagNotFound("non-HTTP response")
            }
            if (300..<400).contains(http.statusCode) {
                let location = http.value(forHTTPHeaderField: "Location") ?? ""
                if let tag = Self.extractTag(fromLocation: location, baseURL: baseURL) {
                    return tag
                }
                if !location.isEmpty,
                   let nextURL = URL(string: location, relativeTo: baseURL)?.absoluteURL,
                   Self.isAllowedURL(nextURL, baseURL: baseURL) {
                    if let followed = try? await resolveTagFollowing(baseURL: baseURL, targetURL: nextURL) {
                        return followed
                    }
                }
                throw ReleaseUpdaterError.tagNotFound("unexpected redirect location \(location)")
            }
            if method == "HEAD", [403, 405, 501].contains(http.statusCode) {
                continue
            }
            if http.statusCode == 200 {
                if let finalURL = http.url, let tag = Self.extractTag(fromPath: finalURL.path) {
                    return tag
                }
                if let html = String(data: data.prefix(256 * 1024), encoding: .utf8),
                   let match = html.range(of: #"/releases/tag/([^"'?#<\s]+)"#, options: .regularExpression) {
                    let snippet = String(html[match])
                    if let tag = Self.extractTag(fromPath: snippet) {
                        return tag
                    }
                }
                throw ReleaseUpdaterError.tagNotFound("no release tag present")
            }
            throw ReleaseUpdaterError.httpStatus(http.statusCode, "Check latest release")
        }
        throw ReleaseUpdaterError.tagNotFound("exhausted request methods")
    }

    private func resolveTagFollowing(baseURL: URL, targetURL: URL) async throws -> String {
        let safeDelegate = SafeRedirectSessionDelegate(baseURL: baseURL)
        let session = makeSession(delegate: safeDelegate, timeout: 15)
        defer { session.finishTasksAndInvalidate() }
        var req = URLRequest(url: targetURL)
        req.httpMethod = "HEAD"
        req.setValue("CodeBridge-Updater/1.0", forHTTPHeaderField: "User-Agent")
        let (_, response) = try await session.data(for: req)
        if let finalURL = response.url, let tag = Self.extractTag(fromPath: finalURL.path) {
            return tag
        }
        throw ReleaseUpdaterError.tagNotFound("redirect chain did not end at /releases/tag/")
    }

    private func fetchSHA256Sums(baseURL: URL, tag: String) async throws -> [String: String] {
        let encodedTag = tag.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? tag
        guard let sumsURL = URL(string: "\(baseURL.absoluteString)/releases/download/\(encodedTag)/SHA256SUMS") else {
            throw ReleaseUpdaterError.invalidRepoURL(repoURLString)
        }
        let safeDelegate = SafeRedirectSessionDelegate(baseURL: baseURL)
        let session = makeSession(delegate: safeDelegate, timeout: 15)
        defer { session.finishTasksAndInvalidate() }

        var req = URLRequest(url: sumsURL)
        req.setValue("CodeBridge-Updater/1.0", forHTTPHeaderField: "User-Agent")
        let (data, response) = try await session.data(for: req)
        guard let http = response as? HTTPURLResponse else {
            throw ReleaseUpdaterError.httpStatus(0, "Fetch SHA256SUMS")
        }
        if http.statusCode == 404 {
            return [:]
        }
        guard http.statusCode == 200 else {
            throw ReleaseUpdaterError.httpStatus(http.statusCode, "Fetch SHA256SUMS")
        }
        let text = String(data: data.prefix(512 * 1024), encoding: .utf8) ?? ""
        return Self.parseSHA256Sums(text)
    }

    private func fetchAtomMetadata(baseURL: URL, tag: String) async -> (title: String?, publishedAt: String?, notes: String?)? {
        guard let atomURL = URL(string: "\(baseURL.absoluteString)/releases.atom") else { return nil }
        let safeDelegate = SafeRedirectSessionDelegate(baseURL: baseURL)
        let session = makeSession(delegate: safeDelegate, timeout: 5)
        defer { session.finishTasksAndInvalidate() }
        var req = URLRequest(url: atomURL)
        req.setValue("CodeBridge-Updater/1.0", forHTTPHeaderField: "User-Agent")
        guard let (data, response) = try? await session.data(for: req),
              let http = response as? HTTPURLResponse,
              http.statusCode == 200 else {
            return nil
        }
        return Self.parseAtomEntry(xmlData: data.prefix(512 * 1024), tag: tag)
    }

    // MARK: - Verified Download (Streaming + Incremental SHA-256)

    func downloadAndVerify(
        asset: ReleaseAssetInfo,
        destinationDirectory: URL,
        onProgress: @escaping @Sendable (Int64, Int64) -> Void
    ) async throws -> URL {
        guard let baseURL = URL(string: repoURLString) else {
            throw ReleaseUpdaterError.invalidRepoURL(repoURLString)
        }
        guard Self.isAllowedURL(asset.downloadURL, baseURL: baseURL) else {
            throw ReleaseUpdaterError.blockedRedirect(asset.downloadURL.host ?? "")
        }
        try FileManager.default.createDirectory(at: destinationDirectory, withIntermediateDirectories: true)

        let safeDelegate = SafeRedirectSessionDelegate(baseURL: baseURL)
        let session = makeSession(delegate: safeDelegate, timeout: 60)
        defer { session.finishTasksAndInvalidate() }

        var req = URLRequest(url: asset.downloadURL)
        req.setValue("CodeBridge-Updater/1.0", forHTTPHeaderField: "User-Agent")
        let (bytes, response) = try await session.bytes(for: req)
        guard let http = response as? HTTPURLResponse else {
            throw ReleaseUpdaterError.httpStatus(0, "Download \(asset.name)")
        }
        if let finalURL = http.url, !Self.isAllowedURL(finalURL, baseURL: baseURL) {
            throw ReleaseUpdaterError.blockedRedirect(finalURL.host ?? "")
        }
        guard http.statusCode == 200 else {
            throw ReleaseUpdaterError.httpStatus(http.statusCode, "Download \(asset.name)")
        }

        let safeFileName = URL(fileURLWithPath: asset.name).lastPathComponent
        let destURL = destinationDirectory.appendingPathComponent(safeFileName)
        let partURL = destinationDirectory.appendingPathComponent(".\(safeFileName).part-\(UUID().uuidString)")
        FileManager.default.createFile(atPath: partURL.path, contents: nil, attributes: [.posixPermissions: 0o600])
        let handle = try FileHandle(forWritingTo: partURL)
        var completed = false
        defer {
            try? handle.close()
            if !completed {
                try? FileManager.default.removeItem(at: partURL)
            }
        }

        let totalExpected = http.expectedContentLength > 0 ? http.expectedContentLength : 0
        var downloaded: Int64 = 0
        var hasher = SHA256()
        var chunk = Data()
        chunk.reserveCapacity(64 * 1024)
        var lastReport = Date.distantPast

        for try await byte in bytes {
            try Task.checkCancellation()
            chunk.append(byte)
            if chunk.count >= 64 * 1024 {
                downloaded += Int64(chunk.count)
                if downloaded > Self.maxDownloadBytes {
                    throw ReleaseUpdaterError.downloadTooLarge
                }
                hasher.update(data: chunk)
                try handle.write(contentsOf: chunk)
                chunk.removeAll(keepingCapacity: true)
                let now = Date()
                if now.timeIntervalSince(lastReport) >= 0.12 {
                    lastReport = now
                    onProgress(downloaded, totalExpected)
                }
            }
        }
        if !chunk.isEmpty {
            downloaded += Int64(chunk.count)
            if downloaded > Self.maxDownloadBytes {
                throw ReleaseUpdaterError.downloadTooLarge
            }
            hasher.update(data: chunk)
            try handle.write(contentsOf: chunk)
            chunk.removeAll()
        }
        onProgress(downloaded, totalExpected > 0 ? totalExpected : downloaded)
        try handle.synchronize()
        try handle.close()

        let actualHash = hasher.finalize().map { String(format: "%02x", $0) }.joined()
        if let expected = asset.sha256?.lowercased(), !expected.isEmpty, actualHash != expected {
            throw ReleaseUpdaterError.checksumMismatch(file: safeFileName, expected: expected, actual: actualHash)
        }

        if FileManager.default.fileExists(atPath: destURL.path) {
            try FileManager.default.removeItem(at: destURL)
        }
        try FileManager.default.moveItem(at: partURL, to: destURL)
        completed = true
        return destURL
    }

    // MARK: - Atomic macOS .app Replacement

    /// Unpacks a verified `.dmg` or `.zip`, validates code signatures (or locally
    /// re-signs nested-first with the matched Apple Team certificate when upgrading
    /// a signed app from an `unsigned-dev` archive), strips quarantine attributes,
    /// stages next to the current `.app`, and schedules an atomic swap + relaunch.
    func stageAndScheduleAppSwap(
        verifiedArchiveURL: URL,
        expectSignedBundle: Bool,
        resignIdentity: LocalSigningIdentity? = nil,
        onResigning: (@Sendable () -> Void)? = nil
    ) throws {
        let fm = FileManager.default
        let targetApp = currentAppBundleURL.standardizedFileURL
        guard targetApp.pathExtension.lowercased() == "app" else {
            throw ReleaseUpdaterError.installFailed("Current process is not running from a .app bundle.")
        }
        let parentDir = targetApp.deletingLastPathComponent()
        let workDir = fm.temporaryDirectory.appendingPathComponent("codebridge-update-\(UUID().uuidString)", isDirectory: true)
        try fm.createDirectory(at: workDir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: workDir) }

        let extractedApp: URL
        var mountedVolume: URL?
        defer {
            if let mount = mountedVolume {
                _ = try? Self.runProcess("/usr/bin/hdiutil", ["detach", "-force", mount.path])
            }
        }

        let ext = verifiedArchiveURL.pathExtension.lowercased()
        if ext == "dmg" {
            let mountPoint = try mountDMG(verifiedArchiveURL)
            mountedVolume = mountPoint
            let candidate = mountPoint.appendingPathComponent("CodeBridge.app")
            guard fm.fileExists(atPath: candidate.path) else {
                throw ReleaseUpdaterError.extractionFailed("CodeBridge.app not found inside DMG.")
            }
            extractedApp = candidate
        } else if ext == "zip" {
            let extractRoot = workDir.appendingPathComponent("unzipped", isDirectory: true)
            try fm.createDirectory(at: extractRoot, withIntermediateDirectories: true)
            let res = try Self.runProcess("/usr/bin/ditto", ["-x", "-k", verifiedArchiveURL.path, extractRoot.path])
            guard res.exitCode == 0 else {
                throw ReleaseUpdaterError.extractionFailed(res.stderr.isEmpty ? "ditto exit \(res.exitCode)" : res.stderr)
            }
            let direct = extractRoot.appendingPathComponent("CodeBridge.app")
            if fm.fileExists(atPath: direct.path) {
                extractedApp = direct
            } else if let found = findAppBundle(under: extractRoot) {
                extractedApp = found
            } else {
                throw ReleaseUpdaterError.extractionFailed("CodeBridge.app not found inside ZIP archive.")
            }
        } else {
            throw ReleaseUpdaterError.extractionFailed("Unsupported macOS archive format: .\(ext)")
        }

        if expectSignedBundle && resignIdentity == nil {
            let verify = try Self.runProcess("/usr/bin/codesign", ["--verify", "--deep", "--strict", extractedApp.path])
            guard verify.exitCode == 0 else {
                throw ReleaseUpdaterError.signatureInvalid(verify.stderr.isEmpty ? "codesign exit \(verify.exitCode)" : verify.stderr)
            }
        }

        let pid = ProcessInfo.processInfo.processIdentifier
        let stagedApp = parentDir.appendingPathComponent(".CodeBridge.app.update-staging.\(pid)")
        let rollbackApp = parentDir.appendingPathComponent(".CodeBridge.app.update-rollback.\(pid)")
        try? fm.removeItem(at: stagedApp)
        try? fm.removeItem(at: rollbackApp)

        let copyRes = try Self.runProcess("/usr/bin/ditto", [extractedApp.path, stagedApp.path])
        guard copyRes.exitCode == 0 else {
            try? fm.removeItem(at: stagedApp)
            throw ReleaseUpdaterError.installFailed(copyRes.stderr.isEmpty ? "ditto staging failed" : copyRes.stderr)
        }

        do {
            if let resignIdentity {
                // Strip all detritus/quarantine xattrs before resigning so codesign never fails.
                _ = try? Self.runProcess("/usr/bin/xattr", ["-cr", stagedApp.path])
                onResigning?()
                try Self.resignStagedBundle(at: stagedApp, identity: resignIdentity)
            } else if expectSignedBundle {
                _ = try? Self.runProcess("/usr/bin/xattr", ["-dr", "com.apple.quarantine", stagedApp.path])
                let verifyStaged = try Self.runProcess("/usr/bin/codesign", ["--verify", "--deep", "--strict", stagedApp.path])
                guard verifyStaged.exitCode == 0 else {
                    throw ReleaseUpdaterError.signatureInvalid(verifyStaged.stderr)
                }
            } else {
                // Unsigned-dev direct swap: verify bundle layout & strip quarantine so relaunch never re-triggers Gatekeeper.
                try Self.validateUnsignedStagedBundle(at: stagedApp)
                _ = try? Self.runProcess("/usr/bin/xattr", ["-dr", "com.apple.quarantine", stagedApp.path])
            }
        } catch {
            try? fm.removeItem(at: stagedApp)
            throw error
        }

        // Detached atomic swap helper with strict positional argv (no string interpolation).
        let swapScript = #"""
set -eu
OLD_PID="$1"
STAGED_APP="$2"
TARGET_APP="$3"
ROLLBACK_APP="$4"
LSREG="/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"

i=0
while [ "$i" -lt 60 ]; do
  if ! kill -0 "$OLD_PID" 2>/dev/null; then
    break
  fi
  sleep 0.25
  i=$((i + 1))
done

rm -rf "$ROLLBACK_APP"
if [ -d "$TARGET_APP" ]; then
  mv "$TARGET_APP" "$ROLLBACK_APP"
fi

if mv "$STAGED_APP" "$TARGET_APP"; then
  /usr/bin/xattr -dr com.apple.quarantine "$TARGET_APP" >/dev/null 2>&1 || true
  if [ -x "$LSREG" ]; then
    "$LSREG" -u "$STAGED_APP" >/dev/null 2>&1 || true
    "$LSREG" -u "$ROLLBACK_APP" >/dev/null 2>&1 || true
    "$LSREG" -f "$TARGET_APP" >/dev/null 2>&1 || true
  fi
  rm -rf "$ROLLBACK_APP"
  /usr/bin/open -n "$TARGET_APP" >/dev/null 2>&1 || true
else
  if [ -d "$ROLLBACK_APP" ]; then
    mv "$ROLLBACK_APP" "$TARGET_APP" || true
  fi
  rm -rf "$STAGED_APP"
  exit 1
fi
"""#

        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: "/bin/sh")
        proc.arguments = ["-c", swapScript, "codebridge-updater", "\(pid)", stagedApp.path, targetApp.path, rollbackApp.path]
        proc.standardInput = nil
        proc.standardOutput = FileHandle.nullDevice
        proc.standardError = FileHandle.nullDevice
        try proc.run()
    }

    /// Converts a verified `unsigned-dev` bundle into a genuinely Apple-signed bundle
    /// matching `identity.teamID` (mirroring `desktop/macos/Building/build-app.sh`).
    static func resignStagedBundle(at appURL: URL, identity: LocalSigningIdentity) throws {
        let fm = FileManager.default
        let infoPlistURL = appURL.appendingPathComponent("Contents/Info.plist")
        guard fm.fileExists(atPath: infoPlistURL.path) else {
            throw ReleaseUpdaterError.installFailed("Staged bundle is missing Contents/Info.plist.")
        }

        let unsignedMarker = appURL.appendingPathComponent("Contents/Resources/UNSIGNED-DEV-BUILD.txt")
        if fm.fileExists(atPath: unsignedMarker.path) {
            try fm.removeItem(at: unsignedMarker)
        }

        // Seal signed metadata into Info.plist while preserving CFBundleShortVersionString/CFBundleVersion.
        let plistData = try Data(contentsOf: infoPlistURL)
        guard var plist = try PropertyListSerialization.propertyList(from: plistData, options: [], format: nil) as? [String: Any] else {
            throw ReleaseUpdaterError.installFailed("Could not parse staged Info.plist.")
        }
        plist["CodeBridgeBuildKind"] = "signed"
        plist["CodeBridgeUnsignedDevBuild"] = false
        plist[HostIPCPaths.sealedDaemonSigningIdentifierInfoKey] = "com.codebridge.daemon"
        plist[HostIPCPaths.sealedTeamIdentifierInfoKey] = identity.teamID
        let updatedData = try PropertyListSerialization.data(fromPropertyList: plist, format: .xml, options: 0)
        try updatedData.write(to: infoPlistURL, options: .atomic)

        let lint = try runProcess("/usr/bin/plutil", ["-lint", infoPlistURL.path])
        guard lint.exitCode == 0 else {
            throw ReleaseUpdaterError.installFailed("Patched Info.plist failed plutil -lint: \(lint.stderr)")
        }

        // Nested-first codesign (matching desktop/macos/Building/build-app.sh).
        let probeURL = appURL.appendingPathComponent("Contents/MacOS/\(HostIPCPaths.defaultProbeExecutableName)")
        if fm.fileExists(atPath: probeURL.path) {
            try signAndVerifyBinary(
                at: probeURL,
                identifier: "com.codebridge.probe",
                identity: identity,
                deep: false
            )
        }
        let daemonURL = appURL.appendingPathComponent("Contents/Resources/DaemonPayload/\(HostIPCPaths.daemonExecutableName)")
        if fm.fileExists(atPath: daemonURL.path) {
            try signAndVerifyBinary(
                at: daemonURL,
                identifier: "com.codebridge.daemon",
                identity: identity,
                deep: false
            )
        }
        try signAndVerifyBinary(
            at: appURL,
            identifier: "com.codebridge.app",
            identity: identity,
            deep: true
        )
    }

    private static func signAndVerifyBinary(
        at url: URL,
        identifier: String,
        identity: LocalSigningIdentity,
        deep: Bool
    ) throws {
        let signRes = try runProcess("/usr/bin/codesign", [
            "--force", "--options", "runtime", "--timestamp",
            "--sign", identity.sha1,
            "--identifier", identifier,
            url.path,
        ])
        guard signRes.exitCode == 0 else {
            let detail = signRes.stderr.trimmingCharacters(in: .whitespacesAndNewlines)
            throw ReleaseUpdaterError.signatureInvalid("codesign \(identifier) failed: \(detail.isEmpty ? "exit \(signRes.exitCode)" : detail)")
        }

        let requirement = "=anchor apple generic and identifier \"\(identifier)\" and certificate leaf[subject.OU] = \"\(identity.teamID)\""
        var verifyArgs = ["--verify"]
        if deep { verifyArgs.append("--deep") }
        verifyArgs.append(contentsOf: ["--strict", "--test-requirement", requirement, url.path])
        let verifyRes = try runProcess("/usr/bin/codesign", verifyArgs)
        guard verifyRes.exitCode == 0 else {
            let detail = verifyRes.stderr.trimmingCharacters(in: .whitespacesAndNewlines)
            throw ReleaseUpdaterError.signatureInvalid("codesign verify \(identifier) failed: \(detail.isEmpty ? "exit \(verifyRes.exitCode)" : detail)")
        }
    }

    private static func validateUnsignedStagedBundle(at appURL: URL) throws {
        let fm = FileManager.default
        let executableURL = appURL.appendingPathComponent("Contents/MacOS/\(HostIPCPaths.appExecutableName)")
        guard fm.isExecutableFile(atPath: executableURL.path) else {
            throw ReleaseUpdaterError.installFailed("Staged unsigned bundle is missing executable \(HostIPCPaths.appExecutableName).")
        }
        let infoPlistURL = appURL.appendingPathComponent("Contents/Info.plist")
        let lint = try runProcess("/usr/bin/plutil", ["-lint", infoPlistURL.path])
        guard lint.exitCode == 0 else {
            throw ReleaseUpdaterError.installFailed("Staged Info.plist failed plutil -lint: \(lint.stderr)")
        }
        let data = try Data(contentsOf: infoPlistURL)
        guard let plist = try PropertyListSerialization.propertyList(from: data, options: [], format: nil) as? [String: Any],
              (plist["CFBundleIdentifier"] as? String) == "com.codebridge.app" else {
            throw ReleaseUpdaterError.installFailed("Staged bundle CFBundleIdentifier is not com.codebridge.app.")
        }
    }

    private func mountDMG(_ dmgURL: URL) throws -> URL {
        let res = try Self.runProcess("/usr/bin/hdiutil", ["attach", "-nobrowse", "-readonly", "-plist", dmgURL.path])
        guard res.exitCode == 0 else {
            throw ReleaseUpdaterError.extractionFailed(res.stderr.isEmpty ? "hdiutil exit \(res.exitCode)" : res.stderr)
        }
        guard let plistData = res.stdout.data(using: .utf8),
              let root = try? PropertyListSerialization.propertyList(from: plistData, format: nil) as? [String: Any],
              let entities = root["system-entities"] as? [[String: Any]] else {
            throw ReleaseUpdaterError.extractionFailed("Could not parse hdiutil mount plist.")
        }
        for entity in entities {
            if let mountPoint = entity["mount-point"] as? String, !mountPoint.isEmpty {
                return URL(fileURLWithPath: mountPoint, isDirectory: true)
            }
        }
        throw ReleaseUpdaterError.extractionFailed("DMG mounted without a mount-point.")
    }

    private func findAppBundle(under root: URL) -> URL? {
        guard let items = try? FileManager.default.contentsOfDirectory(
            at: root,
            includingPropertiesForKeys: nil,
            options: [.skipsHiddenFiles]
        ) else {
            return nil
        }
        for item in items {
            if item.lastPathComponent == "CodeBridge.app" {
                return item
            }
            if let nested = try? FileManager.default.contentsOfDirectory(at: item, includingPropertiesForKeys: nil, options: [.skipsHiddenFiles]),
               let app = nested.first(where: { $0.lastPathComponent == "CodeBridge.app" }) {
                return app
            }
        }
        return nil
    }

    private static func runProcess(_ executable: String, _ args: [String]) throws -> (exitCode: Int32, stdout: String, stderr: String) {
        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: executable)
        proc.arguments = args
        let outPipe = Pipe()
        let errPipe = Pipe()
        proc.standardOutput = outPipe
        proc.standardError = errPipe
        try proc.run()
        let outData = outPipe.fileHandleForReading.readDataToEndOfFile()
        let errData = errPipe.fileHandleForReading.readDataToEndOfFile()
        proc.waitUntilExit()
        return (
            proc.terminationStatus,
            String(data: outData, encoding: .utf8) ?? "",
            String(data: errData, encoding: .utf8) ?? ""
        )
    }
}

// MARK: - Minimal Atom XML Parser (Zero external deps)

private final class AtomReleaseParser: NSObject, XMLParserDelegate {
    private let targetTag: String
    private var inEntry = false
    private var currentElement = ""
    private var entryID = ""
    private var entryTitle = ""
    private var entryUpdated = ""
    private var entryContent = ""
    private var entryMatched = false
    private var result: (title: String?, publishedAt: String?, notes: String?)?

    init(targetTag: String) {
        self.targetTag = targetTag
    }

    func parse(data: Data) -> (title: String?, publishedAt: String?, notes: String?)? {
        let parser = XMLParser(data: data)
        parser.delegate = self
        _ = parser.parse()
        return result
    }

    func parser(
        _ parser: XMLParser,
        didStartElement elementName: String,
        namespaceURI: String?,
        qualifiedName qName: String?,
        attributes attributeDict: [String: String]
    ) {
        currentElement = elementName
        if elementName == "entry" {
            inEntry = true
            entryID = ""
            entryTitle = ""
            entryUpdated = ""
            entryContent = ""
            entryMatched = false
        } else if inEntry && elementName == "link", let href = attributeDict["href"] {
            if href.hasSuffix("/releases/tag/\(targetTag)") {
                entryMatched = true
            }
        }
    }

    func parser(_ parser: XMLParser, foundCharacters string: String) {
        guard inEntry else { return }
        switch currentElement {
        case "id": entryID += string
        case "title": entryTitle += string
        case "updated": entryUpdated += string
        case "content": entryContent += string
        default: break
        }
    }

    func parser(
        _ parser: XMLParser,
        didEndElement elementName: String,
        namespaceURI: String?,
        qualifiedName qName: String?
    ) {
        if elementName == "entry" && inEntry {
            if entryMatched || entryID.trimmingCharacters(in: .whitespacesAndNewlines).hasSuffix("/\(targetTag)") {
                let cleaned = Self.stripHTML(entryContent)
                let bounded = cleaned.count > 500 ? String(cleaned.prefix(500)) + "…" : cleaned
                result = (
                    title: entryTitle.trimmingCharacters(in: .whitespacesAndNewlines).nilIfEmpty,
                    publishedAt: entryUpdated.trimmingCharacters(in: .whitespacesAndNewlines).nilIfEmpty,
                    notes: bounded.nilIfEmpty
                )
                parser.abortParsing()
            }
            inEntry = false
        }
        currentElement = ""
    }

    private static func stripHTML(_ raw: String) -> String {
        let stripped = raw.replacingOccurrences(of: #"<[^>]+>"#, with: " ", options: .regularExpression)
        let decoded = stripped
            .replacingOccurrences(of: "&amp;", with: "&")
            .replacingOccurrences(of: "&lt;", with: "<")
            .replacingOccurrences(of: "&gt;", with: ">")
            .replacingOccurrences(of: "&quot;", with: "\"")
            .replacingOccurrences(of: "&#39;", with: "'")
        return decoded.split(whereSeparator: \.isWhitespace).joined(separator: " ")
    }
}

private extension String {
    var nilIfEmpty: String? {
        isEmpty ? nil : self
    }
}
