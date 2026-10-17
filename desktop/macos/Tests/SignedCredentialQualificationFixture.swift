// Standalone acceptance executable. Not a Package target and never linked into
// CodeBridge.app. Its only caller is p27_local_qualification_test.go over private
// stdin/stdout pipes. No Computer service, Keychain API or read-secret IPC exists.
import CodeBridgeIPC
import Darwin
import Foundation

@main
struct SignedCredentialQualificationFixture {
    private struct Refusal: Error {}
    private struct Marker: Decodable {
        let schema: String
        let run_id: String
        let nonce: String
        let backend: String
        let socket: String
        let pid: Int
        let install_id: String
        let team: String
        let credential_id: String
        let revision: Int64
        let action: String
    }
    private struct Material: Decodable {
        let username: String
        let password: String
    }
    private struct Receipt: Encodable {
        let run_id: String
        let nonce: String
        let action: String
        let credential_id: String
        let revision: Int64
        let lifecycle: String
    }

    static func main() {
        var failurePhase: Int32 = 1
        do { try run(failurePhase: &failurePhase) }
        catch {
            // Never print an Error: transport/decoder/backend errors may carry
            // request material. Even unexpected output is not a diagnostic API.
            FileHandle.standardError.write(Data("p27-fixture: refused\n".utf8))
            exit(failurePhase)
        }
    }

    private static func require(_ condition: Bool) throws {
        if !condition { throw Refusal() }
    }

    private static func checked(_ path: String, type: mode_t, privateMode: mode_t? = nil) throws {
        var info = stat()
        try require(Darwin.lstat(path, &info) == 0)
        try require(info.st_mode & S_IFMT == type && info.st_uid == getuid())
        if let mode = privateMode { try require(info.st_mode & 0o777 == mode) }
    }

    private static func run(failurePhase: inout Int32) throws {
        failurePhase = 10 // owned-root validation
        let args = CommandLine.arguments
        try require(args.count == 3 && args[1] == "--owned-root")
        let root = URL(fileURLWithPath: args[2], isDirectory: true)
        try require(root.path == args[2] && root.path.hasPrefix("/") && root.lastPathComponent.hasPrefix("cbp27-"))
        // Foundation may rewrite physical /private/tmp to the /tmp alias.
        // Match Go's physical path contract with POSIX realpath instead.
        guard let physical = Darwin.realpath(args[2], nil) else { throw Refusal() }
        defer { free(physical) }
        try require(String(cString: physical) == root.path && !root.path.contains(".app/"))
        let parent = root.deletingLastPathComponent().path
        try require(parent == "/private/tmp" || parent.hasPrefix("/private/var/folders/"))
        // Check every existing ancestor, not just resolving the leaf. Root and
        // owned files must be same-uid, private and not symlinks.
        var ancestor = root
        while ancestor.path != "/" {
            var info = stat()
            try require(Darwin.lstat(ancestor.path, &info) == 0 && info.st_mode & S_IFMT == S_IFDIR)
            ancestor.deleteLastPathComponent()
        }
        try checked(root.path, type: mode_t(S_IFDIR), privateMode: 0o700)
        failurePhase = 20 // marker and isolated DB/socket validation
        let markerURL = root.appendingPathComponent("owner.json")
        try checked(markerURL.path, type: mode_t(S_IFREG), privateMode: 0o600)
        let markerData = try Data(contentsOf: markerURL)
        try require(markerData.count < 4096)
        let marker = try JSONDecoder().decode(Marker.self, from: markerData)
        func hex(_ value: String, count: Int) -> Bool {
            value.utf8.count == count && value.utf8.allSatisfy { (48...57).contains($0) || (97...102).contains($0) }
        }
        try require(marker.schema == "codebridge.p27.memory.v1" && marker.backend == "synthetic-in-memory")
        try require(hex(marker.run_id, count: 48) && hex(marker.nonce, count: 48) && !marker.install_id.isEmpty)
        try require(marker.pid > 1 && marker.team.utf8.count == 10 && marker.team.utf8.allSatisfy { (48...57).contains($0) || (65...90).contains($0) })
        try require(["create", "update", "delete"].contains(marker.action))
        let run = root.appendingPathComponent("run", isDirectory: true)
        try checked(run.path, type: mode_t(S_IFDIR), privateMode: 0o700)
        try checked(root.appendingPathComponent("a").path, type: mode_t(S_IFDIR), privateMode: 0o700)
        try checked(root.appendingPathComponent("a/runtime.db").path, type: mode_t(S_IFREG), privateMode: 0o600)
        try require(marker.socket == run.appendingPathComponent("hostipc.sock").path)
        try checked(marker.socket, type: mode_t(S_IFSOCK))
        if marker.action == "create" {
            try require(marker.credential_id.isEmpty && marker.revision == 0)
        } else {
            try require(marker.credential_id.hasPrefix("sec_") && hex(String(marker.credential_id.dropFirst(4)), count: 32) && (1...3).contains(marker.revision))
        }
        // Material is never accepted through argv, environment, files or an
        // interactive terminal. The harness writes only fresh random hex here.
        failurePhase = 30 // synthetic private pipe validation
        try require(isatty(STDIN_FILENO) == 0)
        var input = FileHandle.standardInput.readData(ofLength: 4097)
        defer { input.resetBytes(in: 0..<input.count) }
        try require(input.count < 4097)
        // Read the remainder too: reject oversized/trailing pipe input rather
        // than accidentally interpreting only an initial JSON document.
        var remainder = FileHandle.standardInput.readDataToEndOfFile()
        defer { remainder.resetBytes(in: 0..<remainder.count) }
        try require(remainder.isEmpty)
        let material = try JSONDecoder().decode(Material.self, from: input)
        if marker.action == "delete" {
            try require(material.username.isEmpty && material.password.isEmpty)
        } else {
            try require(hex(material.username, count: 48) && hex(material.password, count: 48))
        }
        let client = HostIPCClient(configuration: .init(
            socketPath: marker.socket, role: HostIPCRole.app,
            appVersion: "p27-memory-fixture", bundleIdentifier: "com.codebridge.app",
            capabilities: ["local_ui", HostIPCCapability.credentials],
            expectedDaemon: ExpectedPeerSignature(signingIdentifier: "com.codebridge.daemon", teamIdentifier: marker.team),
            allowUnverifiedPeer: false, timeout: 5))
        defer { client.close() }
        failurePhase = 40 // real signed peer handshake
        try client.connect()
        failurePhase = 50 // target PID/version validation
        let health = try client.health()
        failurePhase = 51 // peer PID
        try require(client.peerCredentials?.pid == Int32(marker.pid))
        failurePhase = 52 // health PID
        try require(health["pid"]?.intValue == marker.pid)
        failurePhase = 53 // healthy state, including passive TCC guard
        try require(health["status"]?.stringValue == "ok")
        failurePhase = 54 // qualification version
        try require(health["daemon_version"]?.stringValue == "p27-memory-qualification-only")
        let label = "P27-" + marker.run_id
        let origin = "https://p27.example.test:443"
        failurePhase = 60 // owned metadata precondition
        let before = try client.credentialList(CredentialListParams(usableOnly: true)).credentials
        if marker.action == "create" {
            try require(before.isEmpty)
        } else {
            try require(before.count == 1)
            let owned = before[0]
            try require(owned.credential_id == marker.credential_id && owned.label == label && owned.origin == origin && owned.revision == marker.revision && owned.lifecycle == .ready)
        }
        let result: CredentialMetadata
        failurePhase = 70 // existing credential mutation
        switch marker.action {
        case "create":
            result = try client.credentialCreate(.init(label: label, origin: origin, username: material.username, password: material.password)).credential
        case "update":
            result = try client.credentialUpdate(.init(credentialID: marker.credential_id, expectedRevision: marker.revision, label: label, origin: origin, username: material.username, password: material.password)).credential
        case "delete":
            result = try client.credentialDelete(.init(credentialID: marker.credential_id, expectedRevision: marker.revision)).credential
        default: throw Refusal()
        }
        failurePhase = 80 // result and postcondition
        let expectedRevision = marker.action == "create" ? 1 : marker.revision + (marker.action == "update" ? 1 : 0)
        let expectedLifecycle: CredentialLifecycle = marker.action == "delete" ? .deleted : .ready
        try require(result.label == label && result.origin == origin && result.revision == expectedRevision && result.lifecycle == expectedLifecycle)
        try require(marker.action == "create" || result.credential_id == marker.credential_id)
        let after = try client.credentialList(CredentialListParams(usableOnly: true)).credentials
        if marker.action == "delete" { try require(after.isEmpty) }
        else { try require(after.count == 1 && after[0] == result) }
        let receipt = Receipt(run_id: marker.run_id, nonce: marker.nonce, action: marker.action,
                              credential_id: result.credential_id, revision: result.revision, lifecycle: result.lifecycle.rawValue)
        FileHandle.standardOutput.write(try JSONEncoder().encode(receipt))
        // Swift/Go String temporaries cannot promise secure erasure. No values
        // are persisted or output; process exit bounds their useful lifetime.
    }
}
