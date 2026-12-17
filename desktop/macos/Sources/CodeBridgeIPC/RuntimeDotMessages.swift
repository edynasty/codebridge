import Foundation

public struct DotMessageRecord: Codable, Equatable, Identifiable, Sendable {
    public var id: String { message_id }
    public var seq: Int
    public var message_id: String
    public var direction: String
    public var channel: String
    public var task_id: String
    public var target: String
    public var sender: String
    public var status: String
    public var summary: String
    public var payload: [String: JSONValue]?
    public var idempotency_key: String
    public var event_id: String
    public var delivered_count: Int
    public var failed_count: Int
    public var delivery_error: String
    public var created_ms: Int64
    public var created_at: String

    public var isOutbound: Bool { direction == "outbound" }
    public var isInbound: Bool { direction == "inbound" }

    public var formattedPayloadJSON: String? {
        guard let payload, !payload.isEmpty else { return nil }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes]
        guard let data = try? encoder.encode(JSONValue.object(payload)) else { return nil }
        return String(data: data, encoding: .utf8)
    }

    public init(
        seq: Int,
        message_id: String,
        direction: String,
        channel: String = "default",
        task_id: String = "",
        target: String = "",
        sender: String = "",
        status: String = "",
        summary: String,
        payload: [String: JSONValue]? = nil,
        idempotency_key: String = "",
        event_id: String = "",
        delivered_count: Int = 0,
        failed_count: Int = 0,
        delivery_error: String = "",
        created_ms: Int64 = 0,
        created_at: String = ""
    ) {
        self.seq = seq
        self.message_id = message_id
        self.direction = direction
        self.channel = channel
        self.task_id = task_id
        self.target = target
        self.sender = sender
        self.status = status
        self.summary = summary
        self.payload = payload
        self.idempotency_key = idempotency_key
        self.event_id = event_id
        self.delivered_count = delivered_count
        self.failed_count = failed_count
        self.delivery_error = delivery_error
        self.created_ms = created_ms
        self.created_at = created_at
    }

    private enum CodingKeys: String, CodingKey {
        case seq, message_id, direction, channel, task_id, target
        case sender, status, summary, payload, idempotency_key, event_id
        case delivered_count, failed_count, delivery_error, created_ms, created_at
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        seq = try c.decodeIfPresent(Int.self, forKey: .seq) ?? 0
        message_id = try c.decode(String.self, forKey: .message_id)
        direction = try c.decodeIfPresent(String.self, forKey: .direction) ?? "outbound"
        channel = try c.decodeIfPresent(String.self, forKey: .channel) ?? "default"
        task_id = try c.decodeIfPresent(String.self, forKey: .task_id) ?? ""
        target = try c.decodeIfPresent(String.self, forKey: .target) ?? ""
        sender = try c.decodeIfPresent(String.self, forKey: .sender) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        summary = try c.decodeIfPresent(String.self, forKey: .summary) ?? ""
        payload = try c.decodeIfPresent([String: JSONValue].self, forKey: .payload)
        idempotency_key = try c.decodeIfPresent(String.self, forKey: .idempotency_key) ?? ""
        event_id = try c.decodeIfPresent(String.self, forKey: .event_id) ?? ""
        delivered_count = try c.decodeIfPresent(Int.self, forKey: .delivered_count) ?? 0
        failed_count = try c.decodeIfPresent(Int.self, forKey: .failed_count) ?? 0
        delivery_error = try c.decodeIfPresent(String.self, forKey: .delivery_error) ?? ""
        created_ms = try c.decodeIfPresent(Int64.self, forKey: .created_ms) ?? 0
        created_at = try c.decodeIfPresent(String.self, forKey: .created_at) ?? ""
    }
}

public struct DotSubscriptionRecord: Codable, Equatable, Identifiable, Sendable {
    public var id: String
    public var caller_class: String
    public var principal_id: String
    public var event_name: String
    public var arguments: [String: JSONValue]
    public var callback_url: String
    public var expires_at: String
    public var expired: Bool
    public var created_at: String
    public var updated_at: String
    public var last_delivered_at: String
    public var last_delivery_status: Int
    public var last_delivery_error: String
    public var delivery_count: Int

    public var channelFilter: String? {
        let value = arguments["channel"]?.stringValue?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return value.isEmpty ? nil : value
    }

    public var targetFilter: String? {
        let value = (arguments["target"]?.stringValue ?? arguments["target_subagent"]?.stringValue)?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return value.isEmpty ? nil : value
    }

    public var callbackHost: String {
        URL(string: callback_url)?.host ?? callback_url
    }

    public init(
        id: String,
        caller_class: String = "remote_ai",
        principal_id: String = "",
        event_name: String = "host.message",
        arguments: [String: JSONValue] = [:],
        callback_url: String = "",
        expires_at: String = "",
        expired: Bool = false,
        created_at: String = "",
        updated_at: String = "",
        last_delivered_at: String = "",
        last_delivery_status: Int = 0,
        last_delivery_error: String = "",
        delivery_count: Int = 0
    ) {
        self.id = id
        self.caller_class = caller_class
        self.principal_id = principal_id
        self.event_name = event_name
        self.arguments = arguments
        self.callback_url = callback_url
        self.expires_at = expires_at
        self.expired = expired
        self.created_at = created_at
        self.updated_at = updated_at
        self.last_delivered_at = last_delivered_at
        self.last_delivery_status = last_delivery_status
        self.last_delivery_error = last_delivery_error
        self.delivery_count = delivery_count
    }

    private enum CodingKeys: String, CodingKey {
        case id, caller_class, principal_id, event_name, arguments, callback_url
        case expires_at, expired, created_at, updated_at
        case last_delivered_at, last_delivery_status, last_delivery_error, delivery_count
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        caller_class = try c.decodeIfPresent(String.self, forKey: .caller_class) ?? ""
        principal_id = try c.decodeIfPresent(String.self, forKey: .principal_id) ?? ""
        event_name = try c.decodeIfPresent(String.self, forKey: .event_name) ?? "host.message"
        arguments = try c.decodeIfPresent([String: JSONValue].self, forKey: .arguments) ?? [:]
        callback_url = try c.decodeIfPresent(String.self, forKey: .callback_url) ?? ""
        expires_at = try c.decodeIfPresent(String.self, forKey: .expires_at) ?? ""
        expired = try c.decodeIfPresent(Bool.self, forKey: .expired) ?? false
        created_at = try c.decodeIfPresent(String.self, forKey: .created_at) ?? ""
        updated_at = try c.decodeIfPresent(String.self, forKey: .updated_at) ?? ""
        last_delivered_at = try c.decodeIfPresent(String.self, forKey: .last_delivered_at) ?? ""
        last_delivery_status = try c.decodeIfPresent(Int.self, forKey: .last_delivery_status) ?? 0
        last_delivery_error = try c.decodeIfPresent(String.self, forKey: .last_delivery_error) ?? ""
        delivery_count = try c.decodeIfPresent(Int.self, forKey: .delivery_count) ?? 0
    }
}

public struct DotDeliveryOutcome: Codable, Equatable, Identifiable, Sendable {
    public var id: String { subscription_id }
    public var subscription_id: String
    public var kind: String
    public var name: String
    public var accepted: Bool
    public var status: Int
    public var attempts: Int
    public var gone: Bool
    public var error: String

    public init(
        subscription_id: String,
        kind: String = "",
        name: String = "",
        accepted: Bool,
        status: Int = 0,
        attempts: Int = 0,
        gone: Bool = false,
        error: String = ""
    ) {
        self.subscription_id = subscription_id
        self.kind = kind
        self.name = name
        self.accepted = accepted
        self.status = status
        self.attempts = attempts
        self.gone = gone
        self.error = error
    }

    private enum CodingKeys: String, CodingKey {
        case subscription_id, kind, name, accepted, status, attempts, gone, error
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        subscription_id = try c.decode(String.self, forKey: .subscription_id)
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        accepted = try c.decodeIfPresent(Bool.self, forKey: .accepted) ?? false
        status = try c.decodeIfPresent(Int.self, forKey: .status) ?? 0
        attempts = try c.decodeIfPresent(Int.self, forKey: .attempts) ?? 0
        gone = try c.decodeIfPresent(Bool.self, forKey: .gone) ?? false
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
    }
}

public struct DotSendRequest: Equatable, Sendable {
    public var text: String
    public var channel: String
    public var taskID: String
    public var target: String
    public var sender: String
    public var metadata: [String: JSONValue]?
    public var idempotencyKey: String

    public init(
        text: String,
        channel: String = "default",
        taskID: String = "",
        target: String = "",
        sender: String = "codebridge_app",
        metadata: [String: JSONValue]? = nil,
        idempotencyKey: String = ""
    ) {
        self.text = text
        self.channel = channel
        self.taskID = taskID
        self.target = target
        self.sender = sender
        self.metadata = metadata
        self.idempotencyKey = idempotencyKey
    }
}

public struct DotSendResult: Codable, Equatable, Sendable {
    public var message_id: String
    public var seq: Int
    public var task_id: String
    public var channel: String
    public var target: String
    public var event_id: String
    public var duplicate: Bool
    public var matched_subscriptions: Int
    public var delivered: Int
    public var failed: Int
    public var deliveries: [DotDeliveryOutcome]
    public var note: String

    public init(
        message_id: String,
        seq: Int = 0,
        task_id: String = "",
        channel: String = "default",
        target: String = "",
        event_id: String = "",
        duplicate: Bool = false,
        matched_subscriptions: Int = 0,
        delivered: Int = 0,
        failed: Int = 0,
        deliveries: [DotDeliveryOutcome] = [],
        note: String = ""
    ) {
        self.message_id = message_id
        self.seq = seq
        self.task_id = task_id
        self.channel = channel
        self.target = target
        self.event_id = event_id
        self.duplicate = duplicate
        self.matched_subscriptions = matched_subscriptions
        self.delivered = delivered
        self.failed = failed
        self.deliveries = deliveries
        self.note = note
    }

    private enum CodingKeys: String, CodingKey {
        case message_id, seq, task_id, channel, target, event_id
        case duplicate, matched_subscriptions, delivered, failed, deliveries, note
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        message_id = try c.decode(String.self, forKey: .message_id)
        seq = try c.decodeIfPresent(Int.self, forKey: .seq) ?? 0
        task_id = try c.decodeIfPresent(String.self, forKey: .task_id) ?? ""
        channel = try c.decodeIfPresent(String.self, forKey: .channel) ?? "default"
        target = try c.decodeIfPresent(String.self, forKey: .target) ?? ""
        event_id = try c.decodeIfPresent(String.self, forKey: .event_id) ?? ""
        duplicate = try c.decodeIfPresent(Bool.self, forKey: .duplicate) ?? false
        matched_subscriptions = try c.decodeIfPresent(Int.self, forKey: .matched_subscriptions) ?? 0
        delivered = try c.decodeIfPresent(Int.self, forKey: .delivered) ?? 0
        failed = try c.decodeIfPresent(Int.self, forKey: .failed) ?? 0
        deliveries = try c.decodeIfPresent([DotDeliveryOutcome].self, forKey: .deliveries) ?? []
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
    }
}

public struct DotMessagesResponse: Codable, Equatable, Sendable {
    public var messages: [DotMessageRecord]
    public var latest_seq: Int

    public init(messages: [DotMessageRecord] = [], latest_seq: Int = 0) {
        self.messages = messages
        self.latest_seq = latest_seq
    }

    private enum CodingKeys: String, CodingKey {
        case messages, latest_seq
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        messages = try c.decodeIfPresent([DotMessageRecord].self, forKey: .messages) ?? []
        latest_seq = try c.decodeIfPresent(Int.self, forKey: .latest_seq) ?? 0
    }
}

public struct DotSubscriptionsResponse: Codable, Equatable, Sendable {
    public var subscriptions: [DotSubscriptionRecord]

    public init(subscriptions: [DotSubscriptionRecord] = []) {
        self.subscriptions = subscriptions
    }

    private enum CodingKeys: String, CodingKey {
        case subscriptions
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        subscriptions = try c.decodeIfPresent([DotSubscriptionRecord].self, forKey: .subscriptions) ?? []
    }
}

public struct DotSubscriptionDeleteResult: Codable, Equatable, Sendable {
    public var subscription_id: String
    public var deleted: Bool

    public init(subscription_id: String, deleted: Bool) {
        self.subscription_id = subscription_id
        self.deleted = deleted
    }
}

public struct DotChannelClearResult: Codable, Equatable, Sendable {
    public var channel: String
    public var deleted_count: Int

    public init(channel: String, deleted_count: Int = 0) {
        self.channel = channel
        self.deleted_count = deleted_count
    }

    private enum CodingKeys: String, CodingKey {
        case channel, deleted_count
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        channel = try c.decodeIfPresent(String.self, forKey: .channel) ?? ""
        deleted_count = try c.decodeIfPresent(Int.self, forKey: .deleted_count) ?? 0
    }
}

public struct DotMessageNotifyPayload: Codable, Equatable, Sendable {
    public var kind: String
    public var title: String
    public var body: String
    public var message_id: String
    public var seq: Int
    public var channel: String
    public var task_id: String
    public var sender: String
    public var status: String
    public var at: String

    private enum CodingKeys: String, CodingKey {
        case kind, title, body, message_id, seq, channel, task_id, sender, status, at
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        body = try c.decodeIfPresent(String.self, forKey: .body) ?? ""
        message_id = try c.decodeIfPresent(String.self, forKey: .message_id) ?? ""
        seq = try c.decodeIfPresent(Int.self, forKey: .seq) ?? 0
        channel = try c.decodeIfPresent(String.self, forKey: .channel) ?? "default"
        task_id = try c.decodeIfPresent(String.self, forKey: .task_id) ?? ""
        sender = try c.decodeIfPresent(String.self, forKey: .sender) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        at = try c.decodeIfPresent(String.self, forKey: .at) ?? ""
    }

    public static func decode(_ notification: JSONRPCNotification) -> DotMessageNotifyPayload? {
        guard notification.method == HostIPCNotificationMethod.notifyPost,
              let params = notification.params,
              params["kind"]?.stringValue == HostIPCNotificationKind.hostMessageReceived
        else { return nil }
        return try? params.decoded(as: DotMessageNotifyPayload.self)
    }
}

public struct MessageWebhookRecord: Codable, Equatable, Identifiable, Sendable {
    public var id: String
    public var name: String
    public var url: String
    public var has_secret: Bool
    public var channel: String
    public var target: String
    public var enabled: Bool
    public var created_at: String
    public var updated_at: String
    public var last_status: Int
    public var last_error: String
    public var last_delivered_at: String

    public var urlHost: String {
        guard let parsed = URL(string: url), let host = parsed.host, !host.isEmpty else {
            return url
        }
        if let port = parsed.port {
            return "\(host):\(port)"
        }
        return host
    }

    public init(
        id: String,
        name: String,
        url: String,
        has_secret: Bool = false,
        channel: String = "",
        target: String = "",
        enabled: Bool = true,
        created_at: String = "",
        updated_at: String = "",
        last_status: Int = 0,
        last_error: String = "",
        last_delivered_at: String = ""
    ) {
        self.id = id
        self.name = name
        self.url = url
        self.has_secret = has_secret
        self.channel = channel
        self.target = target
        self.enabled = enabled
        self.created_at = created_at
        self.updated_at = updated_at
        self.last_status = last_status
        self.last_error = last_error
        self.last_delivered_at = last_delivered_at
    }

    private enum CodingKeys: String, CodingKey {
        case id, name, url, has_secret, channel, target, enabled
        case created_at, updated_at, last_status, last_error, last_delivered_at
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        url = try c.decodeIfPresent(String.self, forKey: .url) ?? ""
        has_secret = try c.decodeIfPresent(Bool.self, forKey: .has_secret) ?? false
        channel = try c.decodeIfPresent(String.self, forKey: .channel) ?? ""
        target = try c.decodeIfPresent(String.self, forKey: .target) ?? ""
        enabled = try c.decodeIfPresent(Bool.self, forKey: .enabled) ?? true
        created_at = try c.decodeIfPresent(String.self, forKey: .created_at) ?? ""
        updated_at = try c.decodeIfPresent(String.self, forKey: .updated_at) ?? ""
        last_status = try c.decodeIfPresent(Int.self, forKey: .last_status) ?? 0
        last_error = try c.decodeIfPresent(String.self, forKey: .last_error) ?? ""
        last_delivered_at = try c.decodeIfPresent(String.self, forKey: .last_delivered_at) ?? ""
    }
}

public struct MessageWebhooksResponse: Codable, Equatable, Sendable {
    public var webhooks: [MessageWebhookRecord]

    public init(webhooks: [MessageWebhookRecord] = []) {
        self.webhooks = webhooks
    }

    private enum CodingKeys: String, CodingKey {
        case webhooks
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        webhooks = try c.decodeIfPresent([MessageWebhookRecord].self, forKey: .webhooks) ?? []
    }
}

public struct MessageWebhookUpsertRequest: Equatable, Sendable {
    public var id: String?
    public var name: String
    public var url: String
    public var secret: String?
    public var clearSecret: Bool
    public var channel: String
    public var target: String
    public var enabled: Bool?

    public init(
        id: String? = nil,
        name: String,
        url: String,
        secret: String? = nil,
        clearSecret: Bool = false,
        channel: String = "",
        target: String = "",
        enabled: Bool? = nil
    ) {
        self.id = id
        self.name = name
        self.url = url
        self.secret = secret
        self.clearSecret = clearSecret
        self.channel = channel
        self.target = target
        self.enabled = enabled
    }
}

public struct MessageWebhookDeleteResult: Codable, Equatable, Sendable {
    public var webhook_id: String
    public var deleted: Bool

    public init(webhook_id: String, deleted: Bool) {
        self.webhook_id = webhook_id
        self.deleted = deleted
    }
}

public struct MessageWebhookTestResult: Codable, Equatable, Sendable {
    public var webhook_id: String
    public var name: String
    public var accepted: Bool
    public var status: Int
    public var attempts: Int
    public var error: String
    public var duration_ms: Int64

    public init(
        webhook_id: String,
        name: String = "",
        accepted: Bool,
        status: Int = 0,
        attempts: Int = 0,
        error: String = "",
        duration_ms: Int64 = 0
    ) {
        self.webhook_id = webhook_id
        self.name = name
        self.accepted = accepted
        self.status = status
        self.attempts = attempts
        self.error = error
        self.duration_ms = duration_ms
    }

    private enum CodingKeys: String, CodingKey {
        case webhook_id, name, accepted, status, attempts, error, duration_ms
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        webhook_id = try c.decode(String.self, forKey: .webhook_id)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        accepted = try c.decodeIfPresent(Bool.self, forKey: .accepted) ?? false
        status = try c.decodeIfPresent(Int.self, forKey: .status) ?? 0
        attempts = try c.decodeIfPresent(Int.self, forKey: .attempts) ?? 0
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        duration_ms = try c.decodeIfPresent(Int64.self, forKey: .duration_ms) ?? 0
    }
}

public extension RuntimeReadClient {
    func dotMessages(
        direction: String? = nil,
        channel: String? = nil,
        taskID: String? = nil,
        afterSeq: Int? = nil,
        limit: Int = 100
    ) throws -> DotMessagesResponse {
        var args: [String: JSONValue] = ["limit": .int(max(1, min(limit, 100)))]
        if let direction, !direction.isEmpty { args["direction"] = .string(direction) }
        if let channel, !channel.isEmpty { args["channel"] = .string(channel) }
        if let taskID, !taskID.isEmpty { args["task_id"] = .string(taskID) }
        if let afterSeq, afterSeq > 0 { args["after_seq"] = .int(afterSeq) }
        return try runDotCommand("message_list", args: args, timeout: 5)
    }

    func dotSubscriptions(includeExpired: Bool = false) throws -> DotSubscriptionsResponse {
        var args: [String: JSONValue] = [:]
        if includeExpired {
            args["include_expired"] = .bool(true)
        }
        return try runDotCommand("message_subscriptions", args: args, timeout: 5)
    }

    func dotSend(_ request: DotSendRequest) throws -> DotSendResult {
        let trimmedText = request.text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedText.isEmpty else {
            throw RuntimeReadError.failed("Message text cannot be empty")
        }
        var args: [String: JSONValue] = ["text": .string(trimmedText)]
        let channel = request.channel.trimmingCharacters(in: .whitespacesAndNewlines)
        if !channel.isEmpty { args["channel"] = .string(channel) }
        let taskID = request.taskID.trimmingCharacters(in: .whitespacesAndNewlines)
        if !taskID.isEmpty { args["task_id"] = .string(taskID) }
        let target = request.target.trimmingCharacters(in: .whitespacesAndNewlines)
        if !target.isEmpty { args["target"] = .string(target) }
        let sender = request.sender.trimmingCharacters(in: .whitespacesAndNewlines)
        if !sender.isEmpty { args["sender"] = .string(sender) }
        if let metadata = request.metadata, !metadata.isEmpty {
            args["metadata"] = .object(metadata)
        }
        let idem = request.idempotencyKey.trimmingCharacters(in: .whitespacesAndNewlines)
        if !idem.isEmpty { args["idempotency_key"] = .string(idem) }
        return try runDotCommand("message_dispatch", args: args, timeout: 30)
    }

    func dotDeleteSubscription(id: String) throws -> DotSubscriptionDeleteResult {
        let trimmed = id.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            throw RuntimeReadError.failed("subscription_id is required")
        }
        return try runDotCommand("message_subscription_delete", args: ["subscription_id": .string(trimmed)], timeout: 10)
    }

    func dotClearChannel(channel: String) throws -> DotChannelClearResult {
        let trimmed = channel.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            throw RuntimeReadError.failed("channel is required")
        }
        return try runDotCommand("message_channel_clear", args: ["channel": .string(trimmed)], timeout: 10)
    }

    func dotWebhooks() throws -> MessageWebhooksResponse {
        try runDotCommand("message_webhooks_list", args: [:], timeout: 5)
    }

    func dotUpsertWebhook(_ request: MessageWebhookUpsertRequest) throws -> MessageWebhookRecord {
        let trimmedURL = request.url.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedURL.isEmpty else {
            throw RuntimeReadError.failed("Webhook URL cannot be empty")
        }
        var args: [String: JSONValue] = [
            "name": .string(request.name.trimmingCharacters(in: .whitespacesAndNewlines)),
            "url": .string(trimmedURL),
        ]
        if let id = request.id?.trimmingCharacters(in: .whitespacesAndNewlines), !id.isEmpty {
            args["id"] = .string(id)
        }
        if let secret = request.secret?.trimmingCharacters(in: .whitespacesAndNewlines), !secret.isEmpty {
            args["secret"] = .string(secret)
        }
        if request.clearSecret {
            args["clear_secret"] = .bool(true)
        }
        let channel = request.channel.trimmingCharacters(in: .whitespacesAndNewlines)
        if !channel.isEmpty {
            args["channel"] = .string(channel)
        }
        let target = request.target.trimmingCharacters(in: .whitespacesAndNewlines)
        if !target.isEmpty {
            args["target"] = .string(target)
        }
        if let enabled = request.enabled {
            args["enabled"] = .bool(enabled)
        }
        return try runDotCommand("message_webhook_upsert", args: args, timeout: 10)
    }

    func dotDeleteWebhook(id: String) throws -> MessageWebhookDeleteResult {
        let trimmed = id.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            throw RuntimeReadError.failed("webhook_id is required")
        }
        return try runDotCommand("message_webhook_delete", args: ["webhook_id": .string(trimmed)], timeout: 10)
    }

    func dotTestWebhook(id: String) throws -> MessageWebhookTestResult {
        let trimmed = id.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            throw RuntimeReadError.failed("webhook_id is required")
        }
        return try runDotCommand("message_webhook_test", args: ["webhook_id": .string(trimmed)], timeout: 20)
    }

    private func runDotCommand<T: Decodable>(
        _ command: String,
        args: [String: JSONValue],
        timeout: TimeInterval
    ) throws -> T {
        let client = HostIPCClient(configuration: .init(
            socketPath: socketPath,
            role: HostIPCRole.app,
            capabilities: ["host", "runtime"],
            timeout: timeout
        ))
        defer { client.close() }
        _ = try client.connect()
        let result = try client.runtimeCommand(command, args: .object(args))
        guard result["ok"]?.boolValue == true, let detail = result["detail"] else {
            throw RuntimeReadError.failed("Message command '\(command)' refused or unsupported: \(result)")
        }
        do {
            return try detail.decoded(as: T.self)
        } catch {
            throw RuntimeReadError.incompatible("Invalid message response for '\(command)': \(error)")
        }
    }
}
