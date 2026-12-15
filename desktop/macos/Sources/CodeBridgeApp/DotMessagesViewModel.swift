import CodeBridgeIPC
import Combine
import Foundation
import SwiftUI

enum DotSendNoticeKind: Equatable {
    case delivered
    case localOnly
    case warning
    case error
}

struct DotSendNotice: Equatable {
    let kind: DotSendNoticeKind
    let message: String
    let taskID: String?
}

final class DotComposerState: ObservableObject {
    @Published var text: String = ""
    @Published var channel: String = "default"
    @Published var target: String = ""
    @Published var taskID: String = ""
}

final class DotMessagesViewModel: ObservableObject {
    typealias FetchMessages = (_ direction: String?, _ channel: String?, _ taskID: String?, _ afterSeq: Int?, _ limit: Int) throws -> DotMessagesResponse
    typealias FetchSubscriptions = (_ includeExpired: Bool) throws -> DotSubscriptionsResponse
    typealias SendMessage = (_ request: DotSendRequest) throws -> DotSendResult
    typealias DeleteSubscription = (_ id: String) throws -> DotSubscriptionDeleteResult
    typealias ClearChannel = (_ channel: String) throws -> DotChannelClearResult

    // MARK: - Data State
    @Published private(set) var messages: [DotMessageRecord] = [] // chronological oldest -> newest
    @Published private(set) var subscriptions: [DotSubscriptionRecord] = []
    @Published private(set) var latestSeq: Int = 0
    @Published private(set) var loading: Bool = false
    @Published private(set) var sending: Bool = false
    @Published private(set) var deletingSubscriptionIDs: Set<String> = []
    @Published private(set) var clearingChannels: Set<String> = []
    @Published private(set) var loadError: String?
    @Published var sendNotice: DotSendNotice?
    @Published private(set) var unreadByChannel: [String: Int] = [:]
    @Published private(set) var customChannels: [String] = []

    // MARK: - Filters & UI State
    @Published var selectedDirectionFilter: String = "" // "", "outbound", "inbound"
    @Published var selectedChannelFilter: String = ""   // "" = all
    @Published var selectedTaskFilter: String = ""      // "" = all
    @Published var showSubscriptionsDrawer: Bool = false
    @Published var includeExpiredSubscriptions: Bool = false
    @Published var expandedPayloadMessageIDs: Set<String> = []

    // MARK: - Composer Draft (isolated so keystrokes don't redraw stream/sidebar,
    // and message/subscription polls don't trigger composer IME resets)
    let composer = DotComposerState()

    var draftText: String {
        get { composer.text }
        set { if composer.text != newValue { composer.text = newValue } }
    }

    var draftChannel: String {
        get { composer.channel }
        set { if composer.channel != newValue { composer.channel = newValue } }
    }

    var draftTarget: String {
        get { composer.target }
        set { if composer.target != newValue { composer.target = newValue } }
    }

    var draftTaskID: String {
        get { composer.taskID }
        set { if composer.taskID != newValue { composer.taskID = newValue } }
    }

    private(set) var isRefreshInFlight = false

    private let fetchMessages: FetchMessages
    private let fetchSubscriptions: FetchSubscriptions
    private let sendMessage: SendMessage
    private let deleteSubscription: DeleteSubscription
    private let clearChannel: ClearChannel
    private let worker: DispatchQueue
    private let userDefaults: UserDefaults
    private let customChannelsKey: String

    private var refreshGeneration = UUID()
    private var isPaneVisible = false

    init(
        fetchMessages: FetchMessages? = nil,
        fetchSubscriptions: FetchSubscriptions? = nil,
        sendMessage: SendMessage? = nil,
        deleteSubscription: DeleteSubscription? = nil,
        clearChannel: ClearChannel? = nil,
        worker: DispatchQueue = DispatchQueue(label: "com.codebridge.dot.ui", qos: .userInitiated),
        userDefaults: UserDefaults = .standard,
        customChannelsKey: String = "codebridge.messaging.custom_channels.v1"
    ) {
        self.fetchMessages = fetchMessages ?? { direction, channel, taskID, afterSeq, limit in
            try RuntimeReadClient().dotMessages(
                direction: direction,
                channel: channel,
                taskID: taskID,
                afterSeq: afterSeq,
                limit: limit
            )
        }
        self.fetchSubscriptions = fetchSubscriptions ?? { includeExpired in
            try RuntimeReadClient().dotSubscriptions(includeExpired: includeExpired)
        }
        self.sendMessage = sendMessage ?? { request in
            try RuntimeReadClient().dotSend(request)
        }
        self.deleteSubscription = deleteSubscription ?? { id in
            try RuntimeReadClient().dotDeleteSubscription(id: id)
        }
        self.clearChannel = clearChannel ?? { channel in
            try RuntimeReadClient().dotClearChannel(channel: channel)
        }
        self.worker = worker
        self.userDefaults = userDefaults
        self.customChannelsKey = customChannelsKey
        self.customChannels = Self.loadPersistedChannels(from: userDefaults, key: customChannelsKey)
    }

    // MARK: - Derived Properties

    var unreadInboundCount: Int {
        unreadByChannel.values.reduce(0, +)
    }

    var activeSubscriptions: [DotSubscriptionRecord] {
        subscriptions.filter { !$0.expired }
    }

    var activeSubscriptionCount: Int {
        activeSubscriptions.count
    }

    var availableChannels: [String] {
        var ordered: [String] = ["default"]
        var seen: Set<String> = ["default"]
        for ch in customChannels {
            if seen.insert(ch).inserted {
                ordered.append(ch)
            }
        }
        for sub in activeSubscriptions {
            if let raw = sub.channelFilter,
               let ch = Self.normalizeChannelName(raw),
               seen.insert(ch).inserted {
                ordered.append(ch)
            }
        }
        for msg in messages {
            let raw = msg.channel.trimmingCharacters(in: .whitespacesAndNewlines)
            guard let ch = Self.normalizeChannelName(raw) else { continue }
            if seen.insert(ch).inserted {
                ordered.append(ch)
            }
        }
        return ordered
    }

    var availableTargets: [String] {
        var ordered: [String] = []
        var seen: Set<String> = []
        for sub in activeSubscriptions {
            if let target = sub.targetFilter, seen.insert(target).inserted {
                ordered.append(target)
            }
        }
        for msg in messages {
            let target = msg.target.trimmingCharacters(in: .whitespacesAndNewlines)
            if !target.isEmpty, seen.insert(target).inserted {
                ordered.append(target)
            }
        }
        return ordered
    }

    var filteredMessages: [DotMessageRecord] {
        messages.filter { msg in
            if !selectedDirectionFilter.isEmpty && msg.direction != selectedDirectionFilter {
                return false
            }
            let ch = msg.channel.trimmingCharacters(in: .whitespacesAndNewlines)
            let resolvedChannel = ch.isEmpty ? "default" : ch
            if !selectedChannelFilter.isEmpty && resolvedChannel != selectedChannelFilter {
                return false
            }
            if !selectedTaskFilter.isEmpty && msg.task_id != selectedTaskFilter {
                return false
            }
            return true
        }
    }

    var hasActiveFilters: Bool {
        !selectedDirectionFilter.isEmpty || !selectedChannelFilter.isEmpty || !selectedTaskFilter.isEmpty
    }

    var hasActiveSecondaryFilters: Bool {
        !selectedDirectionFilter.isEmpty || !selectedTaskFilter.isEmpty
    }

    var canSend: Bool {
        !sending && !draftText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    // MARK: - Channel Management

    static func normalizeChannelName(_ raw: String) -> String? {
        var cleaned = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        while cleaned.hasPrefix("#") {
            cleaned.removeFirst()
        }
        cleaned = cleaned.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cleaned.isEmpty else { return nil }
        if cleaned.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }) {
            return nil
        }
        let parts = cleaned.components(separatedBy: .whitespacesAndNewlines).filter { !$0.isEmpty }
        cleaned = parts.joined(separator: "-")
        guard !cleaned.isEmpty, cleaned.count <= 64 else { return nil }
        return cleaned
    }

    private static func loadPersistedChannels(from defaults: UserDefaults, key: String) -> [String] {
        guard let stored = defaults.stringArray(forKey: key) else { return [] }
        var ordered: [String] = []
        var seen: Set<String> = ["default"]
        for raw in stored {
            if let name = normalizeChannelName(raw), seen.insert(name).inserted {
                ordered.append(name)
            }
        }
        return ordered
    }

    private func persistChannels() {
        userDefaults.set(customChannels, forKey: customChannelsKey)
    }

    @discardableResult
    func createChannel(_ raw: String) -> String? {
        guard let name = Self.normalizeChannelName(raw) else { return nil }
        if name != "default" && !customChannels.contains(name) {
            customChannels.append(name)
            persistChannels()
        }
        selectChannel(name)
        return name
    }

    func canDeleteChannel(_ channel: String) -> Bool {
        guard let name = Self.normalizeChannelName(channel), name != "default" else { return false }
        return !hasDedicatedSubscription(for: name)
    }

    func canClearChannel(_ channel: String) -> Bool {
        guard let name = Self.normalizeChannelName(channel) else { return false }
        return messageCount(for: name) > 0 && !clearingChannels.contains(name)
    }

    func deleteChannel(_ channel: String) {
        guard let name = Self.normalizeChannelName(channel), canDeleteChannel(name) else { return }
        guard !clearingChannels.contains(name) else { return }

        if messageCount(for: name) == 0 {
            finalizeChannelRemoval(name)
            return
        }

        clearingChannels.insert(name)
        let clearer = clearChannel
        worker.async { [weak self] in
            let result = Result { try clearer(name) }
            DispatchQueue.main.async {
                guard let self else { return }
                self.clearingChannels.remove(name)
                switch result {
                case .success:
                    self.messages.removeAll { Self.resolvedChannel($0.channel) == name }
                    self.finalizeChannelRemoval(name)
                    self.loadError = nil
                    self.refresh(silent: true)
                case .failure(let error):
                    self.loadError = String(describing: error)
                }
            }
        }
    }

    func clearChannelMessages(_ channel: String) {
        guard let name = Self.normalizeChannelName(channel), !clearingChannels.contains(name) else { return }
        clearingChannels.insert(name)
        let clearer = clearChannel
        worker.async { [weak self] in
            let result = Result { try clearer(name) }
            DispatchQueue.main.async {
                guard let self else { return }
                self.clearingChannels.remove(name)
                switch result {
                case .success:
                    self.messages.removeAll { Self.resolvedChannel($0.channel) == name }
                    self.unreadByChannel[name] = nil
                    if self.selectedChannelFilter == name {
                        self.selectedTaskFilter = ""
                    }
                    self.loadError = nil
                    self.refresh(silent: true)
                case .failure(let error):
                    self.loadError = String(describing: error)
                }
            }
        }
    }

    private func finalizeChannelRemoval(_ name: String) {
        customChannels.removeAll { $0 == name }
        persistChannels()
        unreadByChannel[name] = nil

        if selectedChannelFilter == name {
            selectedChannelFilter = ""
            selectedTaskFilter = ""
            draftChannel = "default"
        } else if draftChannel == name {
            draftChannel = selectedChannelFilter.isEmpty ? "default" : selectedChannelFilter
        }
    }

    private static func resolvedChannel(_ raw: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? "default" : trimmed
    }

    func selectChannel(_ channel: String) {
        let trimmed = channel.trimmingCharacters(in: .whitespacesAndNewlines)
        let resolved: String
        if trimmed.isEmpty {
            resolved = ""
        } else if let normalized = Self.normalizeChannelName(trimmed) {
            resolved = normalized
        } else {
            resolved = ""
        }

        if selectedChannelFilter != resolved {
            selectedTaskFilter = ""
        }
        selectedChannelFilter = resolved
        if resolved.isEmpty {
            if !unreadByChannel.isEmpty {
                unreadByChannel.removeAll()
            }
        } else {
            draftChannel = resolved
            if unreadByChannel[resolved] != nil {
                unreadByChannel[resolved] = nil
            }
        }
    }

    func messageCount(for channel: String) -> Int {
        messages.reduce(0) { count, msg in
            let ch = msg.channel.trimmingCharacters(in: .whitespacesAndNewlines)
            let resolved = ch.isEmpty ? "default" : ch
            return count + (resolved == channel ? 1 : 0)
        }
    }

    func unreadCount(for channel: String) -> Int {
        unreadByChannel[channel] ?? 0
    }

    func hasDedicatedSubscription(for channel: String) -> Bool {
        activeSubscriptions.contains { sub in
            guard let filter = sub.channelFilter, let normalized = Self.normalizeChannelName(filter) else {
                return false
            }
            return normalized == channel
        }
    }

    func activeSubscriptionCount(for channel: String) -> Int {
        activeSubscriptions.reduce(0) { count, sub in
            guard let filter = sub.channelFilter else {
                return count + 1
            }
            let normalized = Self.normalizeChannelName(filter) ?? filter
            return count + (normalized == channel ? 1 : 0)
        }
    }

    // MARK: - Lifecycle & Incoming Push

    func setPaneVisible(_ visible: Bool) {
        isPaneVisible = visible
        if visible {
            if selectedChannelFilter.isEmpty {
                if !unreadByChannel.isEmpty {
                    unreadByChannel.removeAll()
                }
            } else if unreadByChannel[selectedChannelFilter] != nil {
                unreadByChannel[selectedChannelFilter] = nil
            }
        }
    }

    func handleIncomingNotification(_ payload: DotMessageNotifyPayload) {
        let resolved = Self.normalizeChannelName(payload.channel) ?? "default"
        if !isPaneVisible || (!selectedChannelFilter.isEmpty && selectedChannelFilter != resolved) {
            unreadByChannel[resolved, default: 0] += 1
        }
        refresh(silent: true)
    }

    // MARK: - Actions

    func refresh(silent: Bool = false) {
        let generation = UUID()
        refreshGeneration = generation
        isRefreshInFlight = true
        if !silent {
            if !loading {
                loading = true
            }
            if loadError != nil {
                loadError = nil
            }
        }
        let includeExpired = includeExpiredSubscriptions
        let msgReader = fetchMessages
        let subReader = fetchSubscriptions

        worker.async { [weak self] in
            let msgResult = Result { try msgReader(nil, nil, nil, nil, 100) }
            let subResult = Result { try subReader(includeExpired) }

            DispatchQueue.main.async {
                guard let self, self.refreshGeneration == generation else { return }
                self.isRefreshInFlight = false
                if self.loading {
                    self.loading = false
                }

                var errors: [String] = []
                switch msgResult {
                case .success(let resp):
                    let sorted = resp.messages.sorted { lhs, rhs in
                        if lhs.seq != rhs.seq { return lhs.seq < rhs.seq }
                        return lhs.created_ms < rhs.created_ms
                    }
                    if self.messages != sorted {
                        self.messages = sorted
                    }
                    let nextSeq = max(resp.latest_seq, sorted.last?.seq ?? 0)
                    if self.latestSeq != nextSeq {
                        self.latestSeq = nextSeq
                    }
                case .failure(let error):
                    errors.append(String(describing: error))
                }

                switch subResult {
                case .success(let resp):
                    if self.subscriptions != resp.subscriptions {
                        self.subscriptions = resp.subscriptions
                    }
                case .failure(let error):
                    errors.append(String(describing: error))
                }

                if errors.isEmpty {
                    if self.loadError != nil {
                        self.loadError = nil
                    }
                } else if !silent || self.messages.isEmpty {
                    let joined = errors.joined(separator: "\n")
                    if self.loadError != joined {
                        self.loadError = joined
                    }
                }
            }
        }
    }

    func send() {
        let trimmedText = draftText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedText.isEmpty, !sending else { return }

        let resolvedChannel = Self.normalizeChannelName(draftChannel) ?? "default"
        draftChannel = resolvedChannel
        let taskID = draftTaskID.trimmingCharacters(in: .whitespacesAndNewlines)
        let target = draftTarget.trimmingCharacters(in: .whitespacesAndNewlines)
        let idempotencyKey = "app_\(UUID().uuidString.replacingOccurrences(of: "-", with: "").prefix(16))"

        let request = DotSendRequest(
            text: trimmedText,
            channel: resolvedChannel,
            taskID: taskID,
            target: target,
            sender: "codebridge_app",
            idempotencyKey: idempotencyKey
        )

        sending = true
        sendNotice = nil
        let sender = sendMessage

        worker.async { [weak self] in
            let result = Result { try sender(request) }
            DispatchQueue.main.async {
                guard let self else { return }
                self.sending = false
                switch result {
                case .success(let out):
                    self.draftText = ""
                    self.sendNotice = Self.notice(for: out)
                    // If user was filtering by a different direction/channel, ensure the sent message can be seen cleanly.
                    if self.selectedDirectionFilter == "inbound" {
                        self.selectedDirectionFilter = ""
                    }
                    if !self.selectedChannelFilter.isEmpty && self.selectedChannelFilter != out.channel {
                        self.selectedChannelFilter = out.channel
                    }
                    if !self.selectedTaskFilter.isEmpty && self.selectedTaskFilter != out.task_id {
                        self.selectedTaskFilter = ""
                    }
                    self.refresh(silent: true)
                case .failure(let error):
                    self.sendNotice = DotSendNotice(
                        kind: .error,
                        message: L10n.format(
                            "dot.send.error",
                            fallback: "Failed to send message: %@",
                            String(describing: error)
                        ),
                        taskID: nil
                    )
                }
            }
        }
    }

    func removeSubscription(_ id: String) {
        guard !id.isEmpty, !deletingSubscriptionIDs.contains(id) else { return }
        deletingSubscriptionIDs.insert(id)
        let deleter = deleteSubscription

        worker.async { [weak self] in
            let result = Result { try deleter(id) }
            DispatchQueue.main.async {
                guard let self else { return }
                self.deletingSubscriptionIDs.remove(id)
                switch result {
                case .success:
                    self.subscriptions.removeAll { $0.id == id }
                    self.refresh(silent: true)
                case .failure(let error):
                    self.loadError = String(describing: error)
                }
            }
        }
    }

    func replyToMessage(_ message: DotMessageRecord) {
        let ch = message.channel.trimmingCharacters(in: .whitespacesAndNewlines)
        if !ch.isEmpty {
            draftChannel = ch
        }
        if !message.task_id.isEmpty {
            draftTaskID = message.task_id
        }
        if !message.target.isEmpty {
            draftTarget = message.target
        }
    }

    func reuseTaskID(_ taskID: String) {
        draftTaskID = taskID
    }

    func toggleTaskFilter(_ taskID: String) {
        if selectedTaskFilter == taskID {
            selectedTaskFilter = ""
        } else {
            selectedTaskFilter = taskID
        }
    }

    func resetFilters() {
        selectedDirectionFilter = ""
        selectedChannelFilter = ""
        selectedTaskFilter = ""
    }

    func resetSecondaryFilters() {
        selectedDirectionFilter = ""
        selectedTaskFilter = ""
    }

    func togglePayloadExpanded(_ messageID: String) {
        if expandedPayloadMessageIDs.contains(messageID) {
            expandedPayloadMessageIDs.remove(messageID)
        } else {
            expandedPayloadMessageIDs.insert(messageID)
        }
    }

    // MARK: - Formatting & Status Helpers

    static func notice(for out: DotSendResult) -> DotSendNotice {
        if out.matched_subscriptions == 0 {
            return DotSendNotice(
                kind: .localOnly,
                message: L10n.format(
                    "dot.send.no_subs",
                    fallback: "Saved locally (task %@), but no active webhook subscription matched. Ask ChatGPT or Dot to subscribe to host.message first.",
                    out.task_id
                ),
                taskID: out.task_id
            )
        }
        if out.failed == 0 && out.delivered > 0 {
            return DotSendNotice(
                kind: .delivered,
                message: L10n.format(
                    "dot.send.delivered",
                    fallback: "Delivered to %d/%d subscription(s) · task %@",
                    out.delivered,
                    out.matched_subscriptions,
                    out.task_id
                ),
                taskID: out.task_id
            )
        }
        let firstErr = out.deliveries.first(where: { !$0.accepted && !$0.error.isEmpty })?.error ?? ""
        if out.delivered > 0 {
            return DotSendNotice(
                kind: .warning,
                message: L10n.format(
                    "dot.send.partial",
                    fallback: "Delivered %d/%d (%d failed)%@",
                    out.delivered,
                    out.matched_subscriptions,
                    out.failed,
                    firstErr.isEmpty ? "" : ": \(firstErr)"
                ),
                taskID: out.task_id
            )
        }
        return DotSendNotice(
            kind: .error,
            message: L10n.format(
                "dot.send.delivery_failed",
                fallback: "Webhook delivery failed (%d/%d)%@",
                out.failed,
                out.matched_subscriptions,
                firstErr.isEmpty ? "" : ": \(firstErr)"
            ),
            taskID: out.task_id
        )
    }

    static func senderDisplayName(_ message: DotMessageRecord) -> String {
        let raw = message.sender.trimmingCharacters(in: .whitespacesAndNewlines)
        switch raw {
        case "codebridge_app":
            return L10n.text("dot.sender.app", fallback: "CodeBridge App")
        case "local_mcp":
            return L10n.text("dot.sender.local_mcp", fallback: "Local Agent (MCP)")
        case "cli":
            return L10n.text("dot.sender.cli", fallback: "CodeBridge CLI")
        case "remote", "":
            return message.isOutbound
                ? L10n.text("dot.sender.app", fallback: "CodeBridge")
                : L10n.text("dot.sender.remote", fallback: "ChatGPT / Remote")
        default:
            return raw
        }
    }

    static func inboundStatusLabel(_ status: String) -> String {
        switch status.lowercased() {
        case "completed":
            return L10n.text("dot.status.completed", fallback: "Completed")
        case "progress":
            return L10n.text("dot.status.progress", fallback: "In Progress")
        case "failed":
            return L10n.text("dot.status.failed", fallback: "Failed")
        case "blocked":
            return L10n.text("dot.status.blocked", fallback: "Blocked")
        case "info":
            return L10n.text("dot.status.info", fallback: "Info")
        default:
            return status.isEmpty ? L10n.text("dot.status.completed", fallback: "Completed") : status
        }
    }

    static func inboundStatusColor(_ status: String) -> Color {
        switch status.lowercased() {
        case "completed":
            return Color(red: 0.16, green: 0.72, blue: 0.44)
        case "progress":
            return Color(red: 0.24, green: 0.56, blue: 0.94)
        case "failed":
            return Color(red: 0.90, green: 0.30, blue: 0.28)
        case "blocked":
            return Color(red: 0.90, green: 0.54, blue: 0.14)
        default:
            return .secondary
        }
    }
}
