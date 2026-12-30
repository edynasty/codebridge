import Foundation
import OSLog

/// Full-duplex Host IPC session over one connection.
///
/// Phase 1 requirement: the app must simultaneously
///  * issue app -> daemon requests (computer.state reports) and await their
///    ACKs, and
///  * serve daemon -> app requests (computer.open_session / observe / act /
///    control / close_session) on the same connection,
/// while an idle-read EOF watch notices the daemon disappearing.
///
/// The previous single-queue model dropped inbound frames that did not match
/// the pending request id, which would silently discard daemon-initiated
/// operation requests. This session owns ONE reader thread that demultiplexes
/// every inbound frame:
///
///  * response  -> delivered to the matching pending app->daemon call;
///  * request   -> dispatched to the registered server handler; the response
///                 is written under the write lock, optionally followed by one
///                 binary attachment frame the handler staged;
///  * notification -> delivered to the notification sink;
///  * attachment    -> kept for the last observer (defensive; the app side
///                 does not expect attachments from the daemon).
///
/// Authority note: a served request handler runs on the reader's dispatch
/// queue (serialized). Engine handlers are synchronous and bounded; the
/// injector serializes input on its own queue and act waits for it, so a slow
/// act cannot block computer.state ACKs being READ — but responses are
/// written in order under the write lock. If an engine handler must block for
/// longer than the daemon's request timeout it returns an error instead.
public final class HostIPCSession {
    private static let diagnostics = Logger(subsystem: "com.codebridge.app", category: "host-ipc")
    /// One served daemon -> app method.
    public typealias RequestHandler = (_ params: JSONValue?) throws -> (result: JSONValue, attachment: (meta: AttachmentMeta, payload: Data)?)

    public struct Configuration {
        public var socketPath: String
        public var role: String
        public var appVersion: String
        public var bundleIdentifier: String
        public var capabilities: [String]
        public var expectedDaemon: ExpectedPeerSignature?
        public var allowUnverifiedPeer: Bool
        public var allowUnsignedDevBundle: Bool
        public var timeout: TimeInterval
        /// Optional daemon -> app notification sink. Invoked on the session's
        /// reader thread for every inbound notification (e.g. `notify.post`);
        /// nil (the default) ignores them. A notification is never an authority
        /// source — the sink must only refresh the app's read-only view.
        public var onNotification: ((JSONRPCNotification) -> Void)?

        public init(
            socketPath: String = HostIPCPaths.socketPath,
            role: String = HostIPCRole.app,
            appVersion: String = HostIPCClient.defaultAppVersion,
            bundleIdentifier: String = HostIPCClient.defaultBundleIdentifier,
            capabilities: [String] = [HostIPCCapability.computerState, HostIPCCapabilityName.computer, HostIPCCapability.credentials],
            expectedDaemon: ExpectedPeerSignature? = HostIPCPaths.expectedDaemonSignature(),
            allowUnverifiedPeer: Bool = HostIPCPaths.allowsUnverifiedPeer,
            allowUnsignedDevBundle: Bool = HostIPCPaths.isUnsignedDevBundle(),
            timeout: TimeInterval = 5,
            onNotification: ((JSONRPCNotification) -> Void)? = nil
        ) {
            self.socketPath = socketPath
            self.role = role
            self.appVersion = appVersion
            self.bundleIdentifier = bundleIdentifier
            self.capabilities = capabilities
            self.expectedDaemon = expectedDaemon
            self.allowUnverifiedPeer = allowUnverifiedPeer
            self.allowUnsignedDevBundle = allowUnsignedDevBundle
            self.timeout = timeout
            self.onNotification = onNotification
        }
    }

    /// Everything the caller needs after the handshake.
    public struct Established {
        public let hello: HostHelloResult
        public let negotiated: ProtocolVersion
        public let grantedCapabilities: [String]
        public let arbiterInstance: String
    }

    public private(set) var established: Established?
    public private(set) var peerVerification: SignatureVerification?

    private let configuration: Configuration
    private let queue = DispatchQueue(label: "com.codebridge.ipc.session")
    private let readerThread = Thread()
    private var connection: UnixSocketConnection?
    private var decoder = FrameDecoder()

    // Write lock: every outbound frame goes through writeLocked.
    private let writeLock = NSLock()
    // Pending app -> daemon calls keyed by request id.
    private var pending: [Int: CheckedContinuation<JSONRPCResponse, Error>] = [:]
    private var pendingLock = NSLock()
    private var nextRequestID = 1
    private var handlers: [String: RequestHandler] = [:]
    private var handlersLock = NSLock()
    private var onDisconnect: (() -> Void)?
    private var closed = false
    private let closeLock = NSLock()

    public init(configuration: Configuration) {
        self.configuration = configuration
    }

    deinit {
        // Tear down without scheduling work that references self: enqueuing a
        // block that strongly captures self during deinit is illegal (the object
        // is deallocated with a non-zero retain count). The disconnect hook has
        // no observer left here, so it is not fired.
        closeLock.lock()
        closed = true
        closeLock.unlock()
        connection?.close()
        connection = nil
        failAllPending(HostIPCError.notConnected)
    }

    // MARK: - Lifecycle

    /// Connects, verifies the peer, handshakes and starts the reader thread.
    /// `arbiterInstance` is minted by the caller (fresh per connection).
    @discardableResult
    public func connect(arbiterInstance: String) throws -> Established {
        shutdown()
        closeLock.lock()
        closed = false
        closeLock.unlock()

        let connection: UnixSocketConnection
        do {
            connection = try UnixSocketConnection.connect(path: configuration.socketPath, timeout: configuration.timeout)
        } catch let error as UnixSocketError {
            throw HostIPCError.transport(error.description)
        }
        self.connection = connection
        self.decoder = FrameDecoder()

        guard let credentials = connection.peerCredentials else {
            shutdown()
            throw HostIPCError.transport("peer credentials unavailable")
        }
        guard credentials.uid == getuid() else {
            shutdown()
            throw HostIPCError.peerUIDMismatch(expected: getuid(), actual: credentials.uid)
        }

        let decision = PeerTrustPolicy.decide(
            role: configuration.role,
            expectedDaemon: configuration.expectedDaemon,
            allowUnverifiedPeer: configuration.allowUnverifiedPeer,
            allowUnsignedDevBundle: configuration.allowUnsignedDevBundle
        )
        switch decision {
        case .refuse(let reason):
            peerVerification = .unverifiable(
                reason: reason,
                actual: PeerIdentity.inspect(fileDescriptor: connection.fileDescriptor)
            )
            shutdown()
            throw HostIPCError.unverifiedPeer(reason)
        case .allowUnsignedDevAppPeer(let reason):
            let external = PeerIdentity.verifyExternalUnsignedDaemon(fileDescriptor: connection.fileDescriptor)
            let actual = PeerIdentity.inspect(fileDescriptor: connection.fileDescriptor)
            guard external.ok else {
                let detail = external.reason ?? reason
                peerVerification = .unverifiable(reason: detail, actual: actual)
                shutdown()
                throw HostIPCError.unverifiedPeer(detail)
            }
            peerVerification = .unverifiable(reason: reason, actual: actual)
        case .allowUnverifiedDiagnosticsPeer(let reason):
            peerVerification = .unverifiable(
                reason: reason,
                actual: PeerIdentity.inspect(fileDescriptor: connection.fileDescriptor)
            )
        case .requireVerifiedPeer(let expected):
            let verification = PeerIdentity.verify(fileDescriptor: connection.fileDescriptor, expected: expected)
            peerVerification = verification
            guard verification.isVerified else {
                shutdown()
                throw HostIPCError.unverifiedPeer(verification.summary)
            }
            if expected.signingIdentifier == "com.codebridge.daemon" {
                guard let path = verification.verifiedIdentity?.executablePath else {
                    shutdown()
                    throw HostIPCError.unverifiedPeer(
                        "daemon peer executable path is unknown; the external-install topology cannot be verified"
                    )
                }
                guard DaemonLocationPolicy.isExternal(URL(fileURLWithPath: path)) else {
                    shutdown()
                    throw HostIPCError.unverifiedPeer(
                        "daemon peer is not a physically external binary (inside an .app bundle or unresolvable): \(path)"
                    )
                }
            }
        }

        // Handshake: synchronous call is fine; the reader has not started.
        let params = HostHelloParams(
            protocol: .current,
            appVersion: configuration.appVersion,
            role: configuration.role,
            capabilities: configuration.capabilities,
            bundleIdentifier: configuration.bundleIdentifier,
            pid: getpid()
        )
        let helloValue: JSONValue
        do {
            helloValue = try callSync(method: HostIPCMethod.hello, params: try JSONValue.from(params))
        } catch {
            shutdown()
            throw error
        }
        let hello: HostHelloResult
        do {
            hello = try helloValue.decoded(as: HostHelloResult.self)
        } catch {
            shutdown()
            throw HostIPCError.malformedResponse("host.hello result: \(error)")
        }
        guard hello.accepted else {
            shutdown()
            throw HostIPCError.handshakeRejected(hello.reason ?? "daemon did not accept the handshake")
        }
        var negotiated: ProtocolVersion
        switch ProtocolRules.negotiate(client: ProtocolVersion.current, daemon: hello.protocol) {
        case .accepted(let value):
            negotiated = value
        case .rejectedMajorMismatch, .rejectedMinorUnsupported:
            shutdown()
            throw HostIPCError.protocolRejected(
                hello.reason ?? "client \(ProtocolVersion.current) vs daemon \(hello.protocol)"
            )
        }
        let granted = hello.capabilities ?? []
        // computer.state requires minor >= 1 (contract 1.1).
        if granted.contains(HostIPCCapability.computerState) && negotiated.minor < 1 {
            negotiated = ProtocolVersion(major: negotiated.major, minor: 0)
        }
        let state = Established(
            hello: hello,
            negotiated: negotiated,
            grantedCapabilities: granted,
            arbiterInstance: arbiterInstance
        )
        established = state

        // Reader thread: demultiplexes every inbound frame from now on.
        let thread = Thread { [weak self] in
            self?.readLoop()
        }
        thread.name = "com.codebridge.ipc.session.reader"
        thread.start()
        return state
    }

    /// Registers (or replaces) the handler for one daemon -> app method.
    public func serve(_ method: String, handler: @escaping RequestHandler) {
        handlersLock.lock()
        handlers[method] = handler
        handlersLock.unlock()
    }

    public func onPeerDisconnect(_ handler: (() -> Void)?) {
        queue.async { [self] in
            self.onDisconnect = handler
        }
    }

    public func shutdown() {
        closeLock.lock()
        if closed {
            closeLock.unlock()
            return
        }
        closed = true
        closeLock.unlock()
        let conn = connection
        connection = nil
        conn?.close()
        failAllPending(HostIPCError.notConnected)
        queue.async { [self] in
            let hook = self.onDisconnect
            self.onDisconnect = nil
            hook?()
        }
    }

    public var isConnected: Bool {
        connection?.isOpen ?? false
    }

    // MARK: - App -> daemon requests

    /// Issues one app -> daemon request and awaits its response.
    public func call(_ method: String, params: JSONValue?, timeout: TimeInterval? = nil) async throws -> JSONValue {
        let id = queue.sync { () -> Int in
            let value = nextRequestID
            nextRequestID += 1
            return value
        }
        let request = JSONRPCRequest(id: id, method: method, params: params)
        let payload = try JSONEncoder().encode(request)
        try writeLocked(FrameCodec.encode(payload, kind: .json))

        let response: JSONRPCResponse = try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<JSONRPCResponse, Error>) in
            pendingLock.lock()
            pending[id] = continuation
            pendingLock.unlock()
        }
        if let error = response.error {
            throw HostIPCError.rpc(
                code: error.code,
                name: error.effectiveErrorName,
                message: error.message
            )
        }
        guard let result = response.result else {
            throw HostIPCError.malformedResponse("response without result for \(method)")
        }
        return result
    }

    /// Synchronous variant used before the reader thread starts (handshake).
    private func callSync(method: String, params: JSONValue?) throws -> JSONValue {
        let id = queue.sync { () -> Int in
            let value = nextRequestID
            nextRequestID += 1
            return value
        }
        let request = JSONRPCRequest(id: id, method: method, params: params)
        let payload = try JSONEncoder().encode(request)
        try writeLocked(FrameCodec.encode(payload, kind: .json))

        let deadline = Date().addingTimeInterval(configuration.timeout)
        while true {
            let remaining = deadline.timeIntervalSinceNow
            if remaining <= 0 {
                throw HostIPCError.timedOut(method: method)
            }
            let chunk: Data
            do {
                chunk = try connection!.readSome(timeout: min(remaining, 2))
            } catch let error as UnixSocketError {
                switch error {
                case .timedOut: continue
                case .closed: throw HostIPCError.transport("closed by daemon")
                default: throw HostIPCError.transport(error.description)
                }
            }
            guard !chunk.isEmpty else { continue }
            decoder.append(chunk)
            while let frame = try decoder.nextFrame() {
                guard frame.kind == .json else {
                    throw HostIPCError.unexpectedBinaryFrame
                }
                guard let response = try? JSONDecoder().decode(JSONRPCResponse.self, from: frame.payload),
                      response.idKey == String(id) else { continue }
                if let error = response.error {
                    throw HostIPCError.rpc(
                        code: error.code,
                        name: error.effectiveErrorName,
                        message: error.message
                    )
                }
                guard let result = response.result else {
                    throw HostIPCError.malformedResponse("response without result for \(method)")
                }
                return result
            }
        }
    }

    /// Acknowledged computer.state report over this session. Validates the
    /// params locally and checks the ACK echoes this report's identity.
    public func computerState(_ params: ComputerStateParams) async throws -> ComputerStateResult {
        if case .invalid(let reason) = params.validation() {
            throw HostIPCError.invalidParams(reason)
        }
        let value = try await call(HostIPCMethod.computerState, params: try JSONValue.from(params))
        let result: ComputerStateResult
        do {
            result = try value.decoded(as: ComputerStateResult.self)
        } catch {
            throw HostIPCError.malformedResponse("computer.state result: \(error)")
        }
        guard result.acknowledges(params) else {
            throw HostIPCError.malformedResponse(
                "computer.state ack mismatch (arbiter \(result.arbiter_instance), sequence \(result.sequence))"
            )
        }
        return result
    }

    // MARK: - Reader

    private func readLoop() {
        guard let connection else { return }
        while true {
            closeLock.lock()
            let stopped = closed
            closeLock.unlock()
            if stopped { return }
            let chunk: Data
            do {
                chunk = try connection.readSome(timeout: 0.5)
            } catch let error as UnixSocketError {
                switch error {
                case .timedOut:
                    continue
                case .closed:
                    shutdown()
                    return
                default:
                    shutdown()
                    return
                }
            } catch {
                shutdown()
                return
            }
            guard !chunk.isEmpty else { continue }
            decoder.append(chunk)
            do {
                while let frame = try decoder.nextFrame() {
                    try handleFrame(frame)
                }
            } catch {
                shutdown()
                return
            }
        }
    }

    private func handleFrame(_ frame: Frame) throws {
        guard frame.kind == .json else {
            // The daemon sends no attachments to the app in Phase 1; ignore
            // rather than fail (control messages are what matter here).
            return
        }
        guard let value = try? JSONValue.decode(from: frame.payload) else { return }
        // A response has an id and (result or error); a request has method+id;
        // a notification has method only.
        let rawID = value.objectValue?["id"]
        let method = value.objectValue?["method"]?.stringValue
        switch (rawID, method) {
        case (.some(let requestID), .some(let methodName)):
            // daemon -> app request: ids are strings ("d-N") or numbers.
            _ = methodName
            try serveRequest(id: requestID, value: value)
        case (.some(let responseID), .none):
            // response to our own app -> daemon call
            if let key = responseID.idKey, let n = Int(key) {
                deliverResponse(id: n, payload: frame.payload)
            }
        case (.none, .some(let methodName)):
            // notification from the daemon (e.g. notify.post): never an
            // authority source. Deliver only the frozen daemon_to_app
            // notification methods to the optional sink; an unknown method is
            // ignored (unknown fails closed).
            guard HostIPCNotificationMethod.known.contains(methodName) else { return }
            guard let notification = try? JSONDecoder().decode(JSONRPCNotification.self, from: frame.payload) else {
                return
            }
            configuration.onNotification?(notification)
        default:
            break
        }
    }

    // MARK: - Testing

    /// Feeds one inbound JSON frame exactly as the reader thread does, so the test
    /// target can exercise frame classification and the notification sink without a
    /// live socket. Internal only; production code never calls it.
    func handleInboundJSONForTesting(_ payload: Data) throws {
        try handleFrame(Frame(kind: .json, payload: payload))
    }

    private func serveRequest(id: JSONValue, value: JSONValue) throws {
        guard let method = value.objectValue?["method"]?.stringValue else { return }
        handlersLock.lock()
        let handler = handlers[method]
        handlersLock.unlock()
        func respond(_ response: JSONRPCResponse) {
            do {
                let data = try JSONEncoder().encode(response)
                try writeLocked(FrameCodec.encode(data, kind: .json))
            } catch {
                Self.diagnostics.error("response write failed: \(error.localizedDescription, privacy: .private)")
                FileHandle.standardError.write(Data("CodeBridge session: respond failed: \(error)\n".utf8))
            }
        }
        guard let handler else {
            respond(JSONRPCResponse(
                id: id, error: JSONRPCError(code: -32601, message: "unsupported: no handler for \(method)")
            ))
            return
        }
        do {
            let (result, attachment) = try handler(value.objectValue?["params"])
            respond(JSONRPCResponse(id: id, result: result))
            if let attachment {
                let frame = try FrameCodec.encodeAttachment(meta: attachment.meta, payload: attachment.payload)
                try writeLocked(frame)
            }
        } catch let error as ComputerEngineError {
            Self.diagnostics.error("\(method, privacy: .public) engine error \(error.reason, privacy: .public): \(error.detail, privacy: .public)")
            FileHandle.standardError.write(Data("CodeBridge session: \(method) engine error \(error.reason): \(error.detail)\n".utf8))
            let data = JSONValue.object([
                "reason": JSONValue.string(error.reason),
                "detail": JSONValue.string(error.detail),
            ])
            respond(JSONRPCResponse(
                id: id, error: JSONRPCError(code: error.code, message: error.reason, data: data)
            ))
        } catch {
            Self.diagnostics.error("\(method, privacy: .public) failed: \(error.localizedDescription, privacy: .public)")
            FileHandle.standardError.write(Data("CodeBridge session: \(method) error \(error)\n".utf8))
            respond(JSONRPCResponse(
                id: id,
                error: JSONRPCError(code: -32603, message: "engine error: \(error.localizedDescription)")
            ))
        }
    }

    private func deliverResponse(id: Int, payload: Data) {
        guard let response = try? JSONDecoder().decode(JSONRPCResponse.self, from: payload), response.idKey == String(id) else {
            return
        }
        pendingLock.lock()
        let continuation = pending.removeValue(forKey: id)
        pendingLock.unlock()
        continuation?.resume(returning: response)
    }

    private func failAllPending(_ error: Error) {
        pendingLock.lock()
        let all = pending
        pending = [:]
        pendingLock.unlock()
        for continuation in all.values {
            continuation.resume(throwing: error)
        }
    }

    private func writeLocked(_ frame: Data) throws {
        writeLock.lock()
        defer { writeLock.unlock() }
        guard let connection, connection.isOpen else {
            throw HostIPCError.notConnected
        }
        try connection.writeAll(frame)
    }
}

extension JSONValue {
    /// Canonical id correlation key for Int or String ids.
    var idKey: String? {
        switch self {
        case .int(let n): return String(n)
        case .string(let value): return value
        default: return nil
        }
    }
}
