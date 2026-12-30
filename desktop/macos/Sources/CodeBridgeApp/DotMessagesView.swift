import CodeBridgeIPC
import SwiftUI

struct DotMessagesPane: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @ObservedObject var viewModel: DotMessagesViewModel
    @State private var composerFocusToken: Int = 0
    @State private var confirmClearChannel: String?
    @State private var visibleMessageLimit: Int = 25

    var body: some View {
        VStack(spacing: 0) {
            topBar
            Divider()

            if viewModel.showSubscriptionsDrawer {
                DotSubscriptionsDrawer(viewModel: viewModel)
                Divider()
            }

            if let error = viewModel.loadError {
                dotErrorBanner(error)
                    .padding(.horizontal, 20)
                    .padding(.top, 12)
            }

            messageStream

            if let notice = viewModel.sendNotice {
                DotSendNoticeBanner(
                    notice: notice,
                    composer: viewModel.composer,
                    onContinueTask: { taskID in
                        viewModel.reuseTaskID(taskID)
                        composerFocusToken += 1
                    },
                    onDismiss: {
                        viewModel.sendNotice = nil
                    }
                )
                .padding(.horizontal, 20)
                .padding(.bottom, 8)
            }

            Divider()
            DotComposerView(
                composer: viewModel.composer,
                availableChannels: viewModel.availableChannels,
                availableTargets: viewModel.availableTargets,
                sending: viewModel.sending,
                focusRequestToken: composerFocusToken,
                onSend: { viewModel.send() }
            )
        }
        .background(Color.clear)
        .onAppear {
            viewModel.setPaneVisible(true)
            viewModel.refresh(silent: !viewModel.messages.isEmpty)
        }
        .onDisappear {
            viewModel.setPaneVisible(false)
        }
        .alert(
            L10n.format("dot.channel.clear_confirm_title", fallback: "Clear messages in #%@?", confirmClearChannel ?? ""),
            isPresented: Binding(
                get: { confirmClearChannel != nil },
                set: { if !$0 { confirmClearChannel = nil } }
            ),
            presenting: confirmClearChannel
        ) { ch in
            Button(L10n.text("dot.channel.clear_confirm_button", fallback: "Clear Messages"), role: .destructive) {
                viewModel.clearChannelMessages(ch)
            }
            Button(L10n.text("common.cancel", fallback: "Cancel"), role: .cancel) {}
        } message: { ch in
            Text(
                L10n.format(
                    "dot.channel.clear_confirm_message",
                    fallback: "This permanently deletes %d message(s) in #%@ from local storage. The channel itself will remain.",
                    viewModel.messageCount(for: ch),
                    ch
                )
            )
        }
    }

    // MARK: - Top Bar

    private var topBar: some View {
        let selectedChannel = viewModel.selectedChannelFilter
        let activeCount = selectedChannel.isEmpty
            ? viewModel.totalActiveTargetsCount
            : viewModel.activeTargetCount(for: selectedChannel)
        return VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 10) {
                HStack(spacing: 8) {
                    if selectedChannel.isEmpty {
                        Text(L10n.text("dot.title", fallback: "Messages"))
                            .font(.system(size: 14, weight: .semibold))
                            .lineLimit(1)
                    } else {
                        HStack(spacing: 4) {
                            Image(systemName: "number")
                                .font(.system(size: 12.5, weight: .semibold))
                                .foregroundColor(.accentColor)
                            Text(selectedChannel)
                                .font(.system(size: 14, weight: .semibold))
                                .lineLimit(1)
                        }
                    }

                    // Live webhook & subscription status pill (toggles drawer)
                    Button {
                        CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                            viewModel.showSubscriptionsDrawer.toggle()
                        }
                    } label: {
                        HStack(spacing: 5) {
                            Circle()
                                .fill(activeCount > 0 ? CBColor.positive : CBColor.warning)
                                .frame(width: 6.5, height: 6.5)
                            Text(
                                activeCount > 0
                                    ? L10n.format("dot.targets.active_count", fallback: "%d webhook target(s)", activeCount)
                                    : L10n.text("dot.targets.configure_pill", fallback: "Webhooks & Hooks")
                            )
                            .font(.system(size: 11, weight: .medium))
                            .monospacedDigit()
                            Image(systemName: viewModel.showSubscriptionsDrawer ? "chevron.up" : "chevron.down")
                                .font(.system(size: 8.5, weight: .semibold))
                                .foregroundColor(.secondary)
                        }
                        .padding(.horizontal, 10)
                        .padding(.vertical, 4)
                        .cbGlassSurface(
                            in: Capsule(),
                            tint: viewModel.showSubscriptionsDrawer
                                ? Color.accentColor.opacity(0.22)
                                : (activeCount > 0
                                    ? CBColor.positive.opacity(0.16)
                                    : CBColor.warning.opacity(0.16)),
                            interactive: true
                        )
                        .foregroundColor(
                            viewModel.showSubscriptionsDrawer
                                ? .accentColor
                                : (activeCount > 0
                                    ? CBColor.positive
                                    : CBColor.warning)
                        )
                    }
                    .buttonStyle(.plain)
                    .help(L10n.text("dot.subs.toggle_help", fallback: "Manage static outbound HTTP Webhooks, inbound Hooks, and MCP Event subscriptions"))
                }

                Spacer(minLength: 8)

                CBGlassContainer(spacing: 6) {
                    HStack(spacing: 6) {
                        // Channel filter Liquid Glass menu
                        CBGlassMenu(active: !viewModel.selectedChannelFilter.isEmpty, compact: true) {
                            filterMenuItem(
                                L10n.text("dot.filter.all_channels", fallback: "All Channels"),
                                active: viewModel.selectedChannelFilter.isEmpty
                            ) {
                                viewModel.selectChannel("")
                            }
                            Divider()
                            ForEach(viewModel.availableChannels, id: \.self) { ch in
                                filterMenuItem("#\(ch)", active: viewModel.selectedChannelFilter == ch) {
                                    viewModel.selectChannel(ch)
                                }
                            }
                        } label: {
                            HStack(spacing: 4) {
                                Image(systemName: "number")
                                    .font(.system(size: 10.5, weight: .medium))
                                Text(
                                    viewModel.selectedChannelFilter.isEmpty
                                        ? L10n.text("dot.filter.all_channels", fallback: "All Channels")
                                        : viewModel.selectedChannelFilter
                                )
                                .font(.system(size: 11.5, weight: .medium))
                            }
                            .foregroundColor(viewModel.selectedChannelFilter.isEmpty ? .primary : .accentColor)
                        }
                        .fixedSize()

                        if !selectedChannel.isEmpty && viewModel.canClearChannel(selectedChannel) {
                            Button {
                                confirmClearChannel = selectedChannel
                            } label: {
                                Image(systemName: "trash")
                                    .font(.system(size: 11.5, weight: .medium))
                                    .foregroundColor(.secondary)
                                    .frame(width: 26, height: 26)
                                    .contentShape(Circle())
                                    .cbGlassSurface(in: Circle(), interactive: true)
                            }
                            .buttonStyle(.plain)
                            .help(L10n.format("dot.channel.clear_help", fallback: "Clear messages in #%@", selectedChannel))
                            .accessibilityLabel(L10n.format("dot.channel.clear_help", fallback: "Clear messages in #%@", selectedChannel))
                        }

                        Button {
                            viewModel.refresh()
                        } label: {
                            if viewModel.loading {
                                ProgressView()
                                    .controlSize(.small)
                                    .scaleEffect(0.7)
                                    .frame(width: 26, height: 26)
                                    .cbGlassSurface(in: Circle(), interactive: true)
                            } else {
                                Image(systemName: "arrow.clockwise")
                                    .font(.system(size: 11.5, weight: .medium))
                                    .frame(width: 26, height: 26)
                                    .contentShape(Circle())
                                    .cbGlassSurface(in: Circle(), interactive: true)
                            }
                        }
                        .buttonStyle(.plain)
                        .help(L10n.text("common.refresh", fallback: "Refresh"))
                        .accessibilityLabel(L10n.text("common.refresh", fallback: "Refresh"))
                    }
                }
            }

            // Row 2: Direction filter pills + active task filter pill + message count
            HStack(spacing: 6) {
                directionPill(
                    title: L10n.text("dot.filter.all", fallback: "All"),
                    value: ""
                )
                directionPill(
                    title: L10n.text("dot.filter.outbound", fallback: "Sent"),
                    value: "outbound"
                )
                directionPill(
                    title: L10n.text("dot.filter.inbound", fallback: "Received"),
                    value: "inbound"
                )

                if !viewModel.selectedTaskFilter.isEmpty {
                    HStack(spacing: 4) {
                        Text(viewModel.selectedTaskFilter)
                            .font(.system(size: 11, weight: .medium, design: .monospaced))
                        Button {
                            viewModel.selectedTaskFilter = ""
                        } label: {
                            Image(systemName: "xmark")
                                .font(.system(size: 8.5, weight: .bold))
                                .frame(width: 16, height: 16)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(L10n.text("common.clear", fallback: "Clear"))
                    }
                    .padding(.horizontal, 7)
                    .padding(.vertical, 2.5)
                    .background(Capsule().fill(Color.accentColor.opacity(0.14)))
                    .foregroundColor(.accentColor)
                }

                Spacer(minLength: 8)

                Text(L10n.format("dot.messages.count", fallback: "%d messages", viewModel.filteredMessages.count))
                    .font(.system(size: 11))
                    .foregroundColor(.secondary)
                    .monospacedDigit()
            }
        }
        .padding(.horizontal, 20)
        .padding(.vertical, 10)
        .background(CBHeaderBarBackground())
    }

    private func directionPill(title: String, value: String) -> some View {
        let active = viewModel.selectedDirectionFilter == value
        return Button {
            viewModel.selectedDirectionFilter = value
        } label: {
            Text(title)
                .font(.system(size: 11, weight: active ? .semibold : .medium))
                .foregroundColor(active ? .accentColor : .secondary)
                .padding(.horizontal, 10)
                .padding(.vertical, 3.5)
                .contentShape(Capsule())
                .cbGlassSurface(
                    in: Capsule(),
                    tint: active ? Color.accentColor.opacity(0.24) : nil,
                    interactive: true
                )
        }
        .buttonStyle(.plain)
    }

    private func filterMenuItem(_ title: String, active: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            if active {
                Label(title, systemImage: "checkmark")
            } else {
                Text(title)
            }
        }
    }

    // MARK: - Message Stream

    private var messageStream: some View {
        let allItems = viewModel.filteredMessages
        let hiddenCount = max(0, allItems.count - visibleMessageLimit)
        let items: ArraySlice<DotMessageRecord> = hiddenCount > 0
            ? allItems.suffix(visibleMessageLimit)
            : allItems[...]
        return Group {
            if allItems.isEmpty && !viewModel.loading {
                emptyState
            } else {
                ScrollViewReader { proxy in
                    ScrollView {
                        LazyVStack(alignment: .leading, spacing: 14) {
                            if hiddenCount > 0 {
                                HStack {
                                    Spacer()
                                    Button {
                                        visibleMessageLimit += 40
                                    } label: {
                                        Label(
                                            L10n.format("dot.messages.load_earlier", fallback: "Show earlier messages (%d hidden)", hiddenCount),
                                            systemImage: "arrow.up.circle"
                                        )
                                        .font(.system(size: 11.5, weight: .medium))
                                    }
                                    .cbSecondaryButton()
                                    .controlSize(.small)
                                    Spacer()
                                }
                                .padding(.bottom, 4)
                            }
                            ForEach(items) { message in
                                DotMessageRow(
                                    message: message,
                                    isPayloadExpanded: viewModel.expandedPayloadMessageIDs.contains(message.message_id),
                                    isTaskFiltered: !viewModel.selectedTaskFilter.isEmpty && viewModel.selectedTaskFilter == message.task_id,
                                    onTogglePayload: {
                                        viewModel.togglePayloadExpanded(message.message_id)
                                    },
                                    onReply: {
                                        viewModel.replyToMessage(message)
                                        composerFocusToken += 1
                                    },
                                    onFilterTask: {
                                        if !message.task_id.isEmpty {
                                            viewModel.toggleTaskFilter(message.task_id)
                                        }
                                    }
                                )
                            }

                            Color.clear
                                .frame(height: 1)
                                .id("dot-stream-bottom")
                        }
                        .frame(maxWidth: 920, alignment: .leading)
                        .padding(.horizontal, 24)
                        .padding(.vertical, 18)
                        .frame(maxWidth: .infinity, alignment: .center)
                    }
                    .id("dot-stream-\(viewModel.selectedChannelFilter)-\(viewModel.selectedDirectionFilter)-\(viewModel.selectedTaskFilter)")
                    .onChange(of: allItems.last?.seq) { _ in
                        scrollToBottom(proxy: proxy, animated: true)
                    }
                    .onChange(of: viewModel.selectedChannelFilter) { _ in
                        visibleMessageLimit = 25
                        scrollToBottom(proxy: proxy, animated: false)
                    }
                    .onChange(of: viewModel.selectedDirectionFilter) { _ in
                        visibleMessageLimit = 25
                        scrollToBottom(proxy: proxy, animated: false)
                    }
                    .onChange(of: viewModel.selectedTaskFilter) { _ in
                        visibleMessageLimit = 25
                        scrollToBottom(proxy: proxy, animated: false)
                    }
                    .onAppear {
                        scrollToBottom(proxy: proxy, animated: false)
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private func scrollToBottom(proxy: ScrollViewProxy, animated: Bool) {
        let jump = {
            if animated {
                CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                    proxy.scrollTo("dot-stream-bottom", anchor: .bottom)
                }
            } else {
                proxy.scrollTo("dot-stream-bottom", anchor: .bottom)
            }
        }
        jump()
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.06) {
            jump()
        }
    }

    private var emptyState: some View {
        let selectedChannel = viewModel.selectedChannelFilter
        let matchingSubs = selectedChannel.isEmpty
            ? viewModel.totalActiveTargetsCount
            : viewModel.activeTargetCount(for: selectedChannel)

        return VStack(spacing: 12) {
            Spacer()
            Image(
                systemName: viewModel.hasActiveSecondaryFilters
                    ? "line.3.horizontal.decrease.circle"
                    : (selectedChannel.isEmpty ? "paperplane" : "number.circle")
            )
            .font(.system(size: 28, weight: .light))
            .foregroundColor(.secondary.opacity(0.65))

            Text(
                viewModel.hasActiveSecondaryFilters
                    ? L10n.text("dot.empty.filtered", fallback: "No messages match the current filters")
                    : (selectedChannel.isEmpty
                        ? L10n.text("dot.empty.title", fallback: "Bidirectional Host Messages")
                        : L10n.format("dot.empty.channel_title", fallback: "No messages in #%@ yet", selectedChannel))
            )
            .font(.system(size: 13.5, weight: .semibold))
            .foregroundColor(.primary.opacity(0.88))

            if viewModel.hasActiveSecondaryFilters {
                Button(L10n.text("records.filter.reset", fallback: "Reset")) {
                    viewModel.resetSecondaryFilters()
                }
                .controlSize(.small)
            } else {
                VStack(alignment: .leading, spacing: 6) {
                    Text(
                        selectedChannel.isEmpty
                            ? (matchingSubs > 0
                                ? L10n.text(
                                    "dot.empty.ready_hint",
                                    fallback: "Webhook subscription is active. Send a message below — inbound updates from message_post (ChatGPT, Dot, or subagents) will appear here in real time."
                                )
                                : L10n.text(
                                    "dot.empty.setup_hint",
                                    fallback: "1. In ChatGPT Plugin settings, click Rescan so host.message events and message_post are discovered.\n2. Ask ChatGPT or Dot to subscribe to CodeBridge host.message events.\n3. Send messages below, or let any ChatGPT chat / Dot subagent post updates back via message_post."
                                ))
                            : (matchingSubs > 0
                                ? L10n.format(
                                    "dot.empty.channel_ready_hint",
                                    fallback: "Messages sent below default to #%@. Active subscriptions matching this channel will receive them immediately.",
                                    selectedChannel
                                )
                                : L10n.format(
                                    "dot.empty.channel_setup_hint",
                                    fallback: "Messages sent below will be tagged #%@. Ask ChatGPT or Dot to subscribe to host.message with channel \"%@\" (or all channels) to receive them automatically.",
                                    selectedChannel,
                                    selectedChannel
                                ))
                    )
                    .font(.system(size: 11.5))
                    .foregroundColor(.secondary)
                    .lineSpacing(3)
                }
                .frame(maxWidth: 460, alignment: .leading)
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .background(
                    RoundedRectangle(cornerRadius: 8, style: .continuous)
                        .fill(Color(nsColor: .controlBackgroundColor).opacity(0.65))
                        .overlay(
                            RoundedRectangle(cornerRadius: 8, style: .continuous)
                                .stroke(Color(nsColor: .separatorColor).opacity(0.45), lineWidth: 0.7)
                        )
                )
            }
            Spacer()
        }
        .padding(.horizontal, 24)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    // MARK: - Error Banner

    private func dotErrorBanner(_ message: String) -> some View {
        HStack(spacing: 8) {
            Image(systemName: "exclamationmark.triangle.fill")
                .font(.system(size: 12))
                .foregroundColor(CBColor.danger)
            Text(message)
                .font(.system(size: 11.5))
                .foregroundColor(.primary)
                .textSelection(.enabled)
            Spacer()
            Button(L10n.text("common.refresh", fallback: "Refresh")) {
                viewModel.refresh()
            }
            .cbSecondaryButton()
            .controlSize(.small)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .frame(maxWidth: 920)
        .background(
            RoundedRectangle(cornerRadius: 7, style: .continuous)
                .fill(CBColor.danger.opacity(0.10))
                .overlay(
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .stroke(CBColor.danger.opacity(0.30), lineWidth: 0.8)
                )
        )
    }
}

// MARK: - Webhooks, Hooks & Subscriptions Drawer

private struct DotSubscriptionsDrawer: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @ObservedObject var viewModel: DotMessagesViewModel

    @State private var showAddWebhookForm = false
    @State private var draftWebhookName = ""
    @State private var draftWebhookURL = ""
    @State private var draftWebhookSecret = ""
    @State private var draftWebhookChannel = ""
    @State private var draftWebhookTarget = ""

    var body: some View {
        ScrollView(.vertical, showsIndicators: true) {
            VStack(alignment: .leading, spacing: 14) {
                // Section 1: Static Outbound HTTP Webhooks (Dot / Feishu / Slack / Custom Relays)
                staticWebhooksSection

                Divider().opacity(0.5)

                // Section 2: Inbound Task-Complete / Message Hook Endpoint
                inboundHookSection

                Divider().opacity(0.5)

                // Section 3: Dynamic MCP Events Subscriptions (host.message)
                dynamicSubscriptionsSection
            }
            .padding(.horizontal, 20)
            .padding(.vertical, 12)
        }
        .frame(maxHeight: 370)
        .background(CBPaneUnderlay())
    }

    private var staticWebhooksSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Image(systemName: "arrow.up.right.circle.fill")
                    .font(.system(size: 12))
                    .foregroundColor(.accentColor)
                Text(L10n.text("dot.webhooks.section_title", fallback: "Static Outbound HTTP Webhooks (Dot / Bots)"))
                    .font(.system(size: 12, weight: .semibold))
                Spacer()
                Button {
                    CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                        showAddWebhookForm.toggle()
                    }
                } label: {
                    Label(
                        showAddWebhookForm
                            ? L10n.text("common.cancel", fallback: "Cancel")
                            : L10n.text("dot.webhooks.add_btn", fallback: "Add Webhook"),
                        systemImage: showAddWebhookForm ? "xmark" : "plus"
                    )
                    .font(.system(size: 11, weight: .medium))
                }
                .cbSecondaryButton()
                .controlSize(.small)
            }

            if let feedback = viewModel.webhookFeedback {
                HStack(spacing: 6) {
                    Image(systemName: viewModel.webhookFeedbackIsError ? "exclamationmark.triangle.fill" : "checkmark.circle.fill")
                        .font(.system(size: 11))
                        .foregroundColor(viewModel.webhookFeedbackIsError ? CBColor.danger : CBColor.positive)
                    Text(feedback)
                        .font(.system(size: 11))
                        .foregroundColor(.primary)
                        .textSelection(.enabled)
                    Spacer()
                    Button {
                        viewModel.webhookFeedback = nil
                    } label: {
                        Image(systemName: "xmark")
                            .font(.system(size: 9.5, weight: .semibold))
                            .foregroundColor(.secondary)
                            .frame(width: 24, height: 24)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(L10n.text("common.close", fallback: "Close"))
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(
                    RoundedRectangle(cornerRadius: 6, style: .continuous)
                        .fill((viewModel.webhookFeedbackIsError ? CBColor.danger : CBColor.positive).opacity(0.10))
                )
                .task(id: "\(viewModel.webhookFeedbackIsError)|\(feedback)") {
                    guard !viewModel.webhookFeedbackIsError else { return }
                    try? await Task.sleep(nanoseconds: 4_000_000_000)
                    guard !Task.isCancelled else { return }
                    CBMotion.perform(reduceMotion: reduceMotion, CBMotion.emphasis) {
                        if viewModel.webhookFeedback == feedback && !viewModel.webhookFeedbackIsError {
                            viewModel.webhookFeedback = nil
                        }
                    }
                }
            }

            if showAddWebhookForm {
                addWebhookForm
            }

            if viewModel.webhooks.isEmpty && !showAddWebhookForm {
                Text(
                    L10n.text(
                        "dot.webhooks.empty",
                        fallback: "Add any HTTPS or local/LAN HTTP Webhook URL (Dot, Feishu/Slack/Discord relay, or custom agent bridge) so CodeBridge proactively pushes completed tasks and messages to it."
                    )
                )
                .font(.system(size: 11.5))
                .foregroundColor(.secondary)
                .padding(.vertical, 2)
            } else if !viewModel.webhooks.isEmpty {
                VStack(spacing: 6) {
                    ForEach(viewModel.webhooks) { webhook in
                        staticWebhookRow(webhook)
                    }
                }
            }
        }
    }

    private var addWebhookForm: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                TextField(
                    L10n.text("dot.webhooks.name_placeholder", fallback: "Name (e.g. My Dot Bot)"),
                    text: $draftWebhookName
                )
                .textFieldStyle(.roundedBorder)
                .font(.system(size: 11.5))
                .frame(width: 170)

                TextField(
                    L10n.text("dot.webhooks.url_placeholder", fallback: "Webhook URL (https://… or http://127.0.0.1:…)"),
                    text: $draftWebhookURL
                )
                .textFieldStyle(.roundedBorder)
                .font(.system(size: 11.5, design: .monospaced))
            }

            HStack(spacing: 8) {
                SecureField(
                    L10n.text("dot.webhooks.secret_placeholder", fallback: "HMAC Secret (optional, stored 0600)"),
                    text: $draftWebhookSecret
                )
                .textFieldStyle(.roundedBorder)
                .font(.system(size: 11.5, design: .monospaced))

                TextField(
                    L10n.text("dot.webhooks.channel_placeholder", fallback: "Channel (blank = all)"),
                    text: $draftWebhookChannel
                )
                .textFieldStyle(.roundedBorder)
                .font(.system(size: 11.5))
                .frame(width: 135)

                TextField(
                    L10n.text("dot.webhooks.target_placeholder", fallback: "Target (optional)"),
                    text: $draftWebhookTarget
                )
                .textFieldStyle(.roundedBorder)
                .font(.system(size: 11.5))
                .frame(width: 120)

                Button {
                    viewModel.saveWebhook(
                        name: draftWebhookName,
                        url: draftWebhookURL,
                        secret: draftWebhookSecret.isEmpty ? nil : draftWebhookSecret,
                        channel: draftWebhookChannel,
                        target: draftWebhookTarget,
                        enabled: true
                    ) {
                        draftWebhookName = ""
                        draftWebhookURL = ""
                        draftWebhookSecret = ""
                        draftWebhookChannel = ""
                        draftWebhookTarget = ""
                        showAddWebhookForm = false
                    }
                } label: {
                    if viewModel.webhookSaving {
                        ProgressView().controlSize(.small).scaleEffect(0.75)
                    } else {
                        Text(L10n.text("dot.webhooks.save_btn", fallback: "Save"))
                            .font(.system(size: 11.5, weight: .medium))
                    }
                }
                .cbPrimaryButton()
                .controlSize(.small)
                .disabled(viewModel.webhookSaving || draftWebhookURL.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
        }
        .padding(10)
        .background(
            RoundedRectangle(cornerRadius: 7, style: .continuous)
                .fill(Color(nsColor: .controlBackgroundColor))
                .overlay(
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .stroke(Color.accentColor.opacity(0.32), lineWidth: 0.8)
                )
        )
    }

    private func staticWebhookRow(_ wh: MessageWebhookRecord) -> some View {
        let isTesting = viewModel.webhookTestingIDs.contains(wh.id)
        let isDeleting = viewModel.webhookDeletingIDs.contains(wh.id)
        return HStack(alignment: .center, spacing: 10) {
            Circle()
                .fill(wh.enabled ? CBColor.positive : Color.secondary.opacity(0.45))
                .frame(width: 7, height: 7)

            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(wh.name.isEmpty ? wh.urlHost : wh.name)
                        .font(.system(size: 12, weight: .semibold))
                        .lineLimit(1)
                    if !wh.channel.isEmpty {
                        metadataChip("#\(wh.channel)", tint: .accentColor)
                    } else {
                        metadataChip(L10n.text("dot.subs.all_channels", fallback: "all channels"), tint: .secondary)
                    }
                    if !wh.target.isEmpty {
                        metadataChip("@\(wh.target)", tint: CBColor.purple)
                    }
                    if wh.has_secret {
                        metadataChip("HMAC", tint: CBColor.positive)
                    }
                }

                HStack(spacing: 8) {
                    Text(wh.url)
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundColor(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                        .help(wh.url)
                    if wh.last_status > 0 {
                        Text("·")
                            .foregroundColor(.secondary.opacity(0.6))
                        Text("HTTP \(wh.last_status)")
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundColor(wh.last_status < 300 ? CBColor.positive : CBColor.danger)
                    }
                }
                .lineLimit(1)

                if !wh.last_error.isEmpty {
                    Text(wh.last_error)
                        .font(.system(size: 11))
                        .foregroundColor(CBColor.danger)
                        .lineLimit(1)
                }
            }

            Spacer(minLength: 8)

            Toggle("", isOn: Binding(
                get: { wh.enabled },
                set: { _ in viewModel.toggleWebhookEnabled(wh) }
            ))
            .labelsHidden()
            .toggleStyle(.switch)
            .controlSize(.mini)
            .disabled(viewModel.webhookSaving)

            Button {
                viewModel.testWebhookConnection(wh.id)
            } label: {
                if isTesting {
                    ProgressView().controlSize(.small).scaleEffect(0.65).frame(width: 14, height: 14)
                } else {
                    Text(L10n.text("dot.webhooks.test_btn", fallback: "Test"))
                        .font(.system(size: 11, weight: .medium))
                }
            }
            .cbSecondaryButton()
            .controlSize(.mini)
            .disabled(isTesting || isDeleting)

            Button {
                viewModel.removeWebhook(wh.id)
            } label: {
                if isDeleting {
                    ProgressView().controlSize(.small).scaleEffect(0.65).frame(width: 14, height: 14)
                } else {
                    Text(L10n.text("dot.subs.remove", fallback: "Remove"))
                        .font(.system(size: 11, weight: .medium))
                        .foregroundColor(CBColor.danger)
                }
            }
            .buttonStyle(.borderless)
            .disabled(isDeleting)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .background(
            RoundedRectangle(cornerRadius: 7, style: .continuous)
                .fill(Color(nsColor: .controlBackgroundColor))
                .overlay(
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .stroke(Color(nsColor: .separatorColor).opacity(0.5), lineWidth: 0.7)
                )
        )
    }

    private var inboundHookSection: some View {
        HStack(alignment: .center, spacing: 10) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Image(systemName: "bolt.horizontal.circle.fill")
                        .font(.system(size: 11.5))
                        .foregroundColor(CBColor.positive)
                    Text(L10n.text("dot.hooks.section_title", fallback: "Task Completion / Message Hook API"))
                        .font(.system(size: 11.5, weight: .semibold))
                }
                Text(viewModel.taskCompleteHookURL)
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundColor(.secondary)
                    .textSelection(.enabled)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            Spacer(minLength: 8)
            Button {
                viewModel.copyHookCurlCommand()
            } label: {
                Label(
                    viewModel.copiedHookCommand
                        ? L10n.text("desktop.copied", fallback: "Copied")
                        : L10n.text("dot.hooks.copy_curl", fallback: "Copy curl Hook"),
                    systemImage: viewModel.copiedHookCommand ? "checkmark" : "doc.on.doc"
                )
                .font(.system(size: 11, weight: .medium))
            }
            .cbSecondaryButton()
            .controlSize(.small)
        }
    }

    private var dynamicSubscriptionsSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Text(L10n.text("dot.subs.drawer_title", fallback: "MCP Events Subscriptions (host.message)"))
                    .font(.system(size: 12, weight: .semibold))
                Spacer()
                Toggle(isOn: Binding(
                    get: { viewModel.includeExpiredSubscriptions },
                    set: { next in
                        viewModel.includeExpiredSubscriptions = next
                        viewModel.refresh()
                    }
                )) {
                    Text(L10n.text("dot.subs.include_expired", fallback: "Show expired"))
                        .font(.system(size: 11))
                        .foregroundColor(.secondary)
                }
                .toggleStyle(.checkbox)
                .controlSize(.small)
            }

            if viewModel.subscriptions.isEmpty {
                Text(
                    L10n.text(
                        "dot.subs.drawer_empty",
                        fallback: "No dynamic host.message subscriptions registered yet. ChatGPT or Dot can subscribe via MCP Events, or you can configure a static HTTP Webhook above."
                    )
                )
                .font(.system(size: 11.5))
                .foregroundColor(.secondary)
                .padding(.vertical, 2)
            } else {
                VStack(spacing: 6) {
                    ForEach(viewModel.subscriptions) { sub in
                        subscriptionRow(sub)
                    }
                }
            }
        }
    }

    private func subscriptionRow(_ sub: DotSubscriptionRecord) -> some View {
        let isDeleting = viewModel.deletingSubscriptionIDs.contains(sub.id)
        return HStack(alignment: .center, spacing: 10) {
            Circle()
                .fill(sub.expired ? Color.secondary.opacity(0.5) : CBColor.positive)
                .frame(width: 7, height: 7)

            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(sub.id)
                        .font(.system(size: 12, weight: .semibold, design: .monospaced))
                        .lineLimit(1)
                    if let ch = sub.channelFilter {
                        metadataChip("#\(ch)", tint: .accentColor)
                    } else {
                        metadataChip(L10n.text("dot.subs.all_channels", fallback: "all channels"), tint: .secondary)
                    }
                    if let target = sub.targetFilter {
                        metadataChip("@\(target)", tint: CBColor.purple)
                    }
                    if sub.expired {
                        metadataChip(L10n.text("dot.subs.expired_badge", fallback: "Expired"), tint: CBColor.danger)
                    }
                }

                HStack(spacing: 8) {
                    Text(sub.callbackHost)
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundColor(.secondary)
                        .help(sub.callback_url)
                    Text("·")
                        .foregroundColor(.secondary.opacity(0.6))
                    Text(L10n.format("dot.subs.delivery_count", fallback: "%d deliveries", sub.delivery_count))
                        .font(.system(size: 11))
                        .foregroundColor(.secondary)
                        .monospacedDigit()
                    if sub.last_delivery_status > 0 {
                        Text("·")
                            .foregroundColor(.secondary.opacity(0.6))
                        Text("HTTP \(sub.last_delivery_status)")
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundColor(sub.last_delivery_status < 300 ? CBColor.positive : CBColor.danger)
                    }
                    if !sub.expires_at.isEmpty {
                        Text("·")
                            .foregroundColor(.secondary.opacity(0.6))
                        Text(L10n.format("dot.subs.expires", fallback: "Expires %@", RecordsViewModel.compactDateTime(sub.expires_at)))
                            .font(.system(size: 11))
                            .foregroundColor(.secondary)
                            .monospacedDigit()
                    }
                }
                .lineLimit(1)

                if !sub.last_delivery_error.isEmpty {
                    Text(sub.last_delivery_error)
                        .font(.system(size: 11))
                        .foregroundColor(CBColor.danger)
                        .lineLimit(1)
                }
            }

            Spacer(minLength: 8)

            Button {
                viewModel.removeSubscription(sub.id)
            } label: {
                if isDeleting {
                    ProgressView()
                        .controlSize(.small)
                        .scaleEffect(0.7)
                        .frame(width: 14, height: 14)
                } else {
                    Text(L10n.text("dot.subs.remove", fallback: "Remove"))
                        .font(.system(size: 11, weight: .medium))
                        .foregroundColor(CBColor.danger)
                }
            }
            .buttonStyle(.borderless)
            .disabled(isDeleting)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .background(
            RoundedRectangle(cornerRadius: 7, style: .continuous)
                .fill(Color(nsColor: .controlBackgroundColor))
                .overlay(
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .stroke(Color(nsColor: .separatorColor).opacity(0.5), lineWidth: 0.7)
                )
        )
    }

    private func metadataChip(_ text: String, tint: Color) -> some View {
        Text(text)
            .font(.system(size: 11, weight: .medium, design: .monospaced))
            .foregroundColor(tint)
            .padding(.horizontal, 6)
            .padding(.vertical, 1.5)
            .background(Capsule().fill(tint.opacity(0.12)))
    }
}

// MARK: - Long Message Preview Helper

enum DotMessageTextPreview {
    struct Inspection: Equatable {
        let isLong: Bool
        let preview: String
        let lineCount: Int
        let charCount: Int
    }

    static func inspect(
        _ text: String,
        maxChars: Int = 900,
        maxLines: Int = 14
    ) -> Inspection {
        let charCount = text.count
        let lines = text.split(separator: "\n", omittingEmptySubsequences: false)
        let lineCount = max(1, lines.count)
        guard charCount > maxChars || lineCount > maxLines else {
            return Inspection(isLong: false, preview: text, lineCount: lineCount, charCount: charCount)
        }

        var previewLines: [Substring] = []
        var totalChars = 0
        for line in lines.prefix(maxLines) {
            let lineLen = line.count
            let sepLen = previewLines.isEmpty ? 0 : 1
            if totalChars + sepLen + lineLen > maxChars {
                let remaining = max(0, maxChars - totalChars - sepLen)
                if remaining > 0 {
                    previewLines.append(line.prefix(remaining))
                }
                break
            }
            previewLines.append(line)
            totalChars += sepLen + lineLen
        }

        let joined = previewLines.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
        let preview = joined.isEmpty ? String(text.prefix(maxChars)) + "…" : joined + "…"
        return Inspection(isLong: true, preview: preview, lineCount: lineCount, charCount: charCount)
    }

    static func lineChunks(_ text: String, linesPerChunk: Int = 40) -> [String] {
        let step = max(1, linesPerChunk)
        let lines = text.split(separator: "\n", omittingEmptySubsequences: false)
        guard lines.count > step else { return [text] }
        var chunks: [String] = []
        chunks.reserveCapacity((lines.count + step - 1) / step)
        var start = 0
        while start < lines.count {
            let end = min(start + step, lines.count)
            chunks.append(lines[start..<end].joined(separator: "\n"))
            start = end
        }
        return chunks
    }

    static func compactCharCount(_ count: Int) -> String {
        if count >= 1_000 {
            return String(format: "%.1fK", Double(count) / 1_000.0)
        }
        return "\(count)"
    }
}

// MARK: - Single Message Row

private struct DotMessageRow: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.colorScheme) private var colorScheme
    let message: DotMessageRecord
    let isPayloadExpanded: Bool
    let isTaskFiltered: Bool
    let onTogglePayload: () -> Void
    let onReply: () -> Void
    let onFilterTask: () -> Void

    @State private var copied = false
    @State private var isSummaryExpanded = false
    @State private var hoverCopy = false
    @State private var hoverReply = false
    @State private var hoverTask = false

    var body: some View {
        let summaryInfo = DotMessageTextPreview.inspect(message.summary)

        HStack(alignment: .top, spacing: 0) {
            if message.isOutbound {
                Spacer(minLength: 72)
            }

            VStack(alignment: .leading, spacing: 7) {
                headerRow

                if !summaryInfo.isLong {
                    Text(message.summary)
                        .font(.system(size: 13))
                        .foregroundColor(.primary)
                        .lineSpacing(3.5)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                } else if !isSummaryExpanded {
                    VStack(alignment: .leading, spacing: 6) {
                        Text(summaryInfo.preview)
                            .font(.system(size: 13))
                            .foregroundColor(.primary)
                            .lineSpacing(3.5)
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)

                        Button {
                            CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                                isSummaryExpanded = true
                            }
                        } label: {
                            HStack(spacing: 4) {
                                Image(systemName: "chevron.down")
                                    .font(.system(size: 9, weight: .semibold))
                                Text(
                                    L10n.format(
                                        "dot.message.expand_full",
                                        fallback: "Show full message (%d lines · %@ chars)",
                                        summaryInfo.lineCount,
                                        DotMessageTextPreview.compactCharCount(summaryInfo.charCount)
                                    )
                                )
                                .font(.system(size: 11, weight: .medium))
                            }
                            .foregroundColor(.accentColor)
                            .padding(.horizontal, 8)
                            .padding(.vertical, 3.5)
                            .background(
                                Capsule().fill(Color.accentColor.opacity(0.11))
                            )
                        }
                        .buttonStyle(.plain)
                    }
                } else {
                    VStack(alignment: .leading, spacing: 6) {
                        // Chunked inside a bounded ScrollView so multi-hundred-line messages
                        // never exceed macOS Metal CALayer max texture height.
                        ScrollView(.vertical, showsIndicators: true) {
                            VStack(alignment: .leading, spacing: 3) {
                                ForEach(Array(DotMessageTextPreview.lineChunks(message.summary).enumerated()), id: \.offset) { _, chunk in
                                    Text(chunk)
                                        .font(.system(size: 13))
                                        .foregroundColor(.primary)
                                        .lineSpacing(3.5)
                                        .textSelection(.enabled)
                                        .frame(maxWidth: .infinity, alignment: .leading)
                                }
                            }
                            .padding(8)
                        }
                        .frame(maxHeight: 420)
                        .background(
                            RoundedRectangle(cornerRadius: 6, style: .continuous)
                                .fill(Color(nsColor: .textBackgroundColor).opacity(0.65))
                                .overlay(
                                    RoundedRectangle(cornerRadius: 6, style: .continuous)
                                        .stroke(Color(nsColor: .separatorColor).opacity(0.45), lineWidth: 0.6)
                                )
                        )

                        Button {
                            CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                                isSummaryExpanded = false
                            }
                        } label: {
                            HStack(spacing: 4) {
                                Image(systemName: "chevron.up")
                                    .font(.system(size: 9, weight: .semibold))
                                Text(L10n.text("dot.message.collapse_full", fallback: "Collapse message"))
                                    .font(.system(size: 11, weight: .medium))
                            }
                            .foregroundColor(.secondary)
                        }
                        .buttonStyle(.plain)
                    }
                }

                if let payloadJSON = message.formattedPayloadJSON {
                    payloadSection(payloadJSON)
                }

                footerRow
            }
            .padding(.horizontal, 13)
            .padding(.vertical, 10)
            .frame(maxWidth: 680, alignment: .leading)
            .background {
                let shape = RoundedRectangle(cornerRadius: 16, style: .continuous)
                Group {
                    if message.isOutbound {
                        shape.fill(Color.accentColor.opacity(colorScheme == .dark ? 0.24 : 0.14))
                    } else if reduceTransparency {
                        shape.fill(CBColor.canvas)
                    } else {
                        shape.fill(colorScheme == .dark ? Color.white.opacity(0.068) : Color.white.opacity(0.76))
                    }
                }
                .overlay(
                    shape.strokeBorder(
                        message.isOutbound
                            ? LinearGradient(
                                colors: [Color.accentColor.opacity(0.55), Color.accentColor.opacity(0.28)],
                                startPoint: .top,
                                endPoint: .bottom
                            )
                            : CBColor.topRimGradient(contrast: contrast, colorScheme: colorScheme),
                        lineWidth: contrast == .increased ? 1.2 : 0.9
                    )
                )
            }

            if message.isInbound {
                Spacer(minLength: 72)
            }
        }
    }

    private var headerRow: some View {
        HStack(spacing: 6) {
            Image(systemName: message.isOutbound ? "arrow.up.right.circle.fill" : "arrow.down.left.circle.fill")
                .font(.system(size: 12))
                .foregroundColor(message.isOutbound ? .accentColor : DotMessagesViewModel.inboundStatusColor(message.status))

            Text(DotMessagesViewModel.senderDisplayName(message))
                .font(.system(size: 11.5, weight: .semibold))
                .lineLimit(1)

            if message.isInbound {
                let statusColor = DotMessagesViewModel.inboundStatusColor(message.status)
                Text(DotMessagesViewModel.inboundStatusLabel(message.status))
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundColor(statusColor)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 1.5)
                    .background(Capsule().fill(statusColor.opacity(0.14)))
            }

            if !message.channel.isEmpty {
                Text("#\(message.channel)")
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundColor(.secondary)
                    .padding(.horizontal, 5)
                    .padding(.vertical, 1.5)
                    .background(RoundedRectangle(cornerRadius: 4, style: .continuous).fill(Color.secondary.opacity(0.11)))
            }

            if !message.target.isEmpty {
                Text("@\(message.target)")
                    .font(.system(size: 11, weight: .medium, design: .monospaced))
                    .foregroundColor(CBColor.purple)
                    .padding(.horizontal, 5)
                    .padding(.vertical, 1.5)
                    .background(RoundedRectangle(cornerRadius: 4, style: .continuous).fill(CBColor.purple.opacity(0.12)))
            }

            Spacer(minLength: 6)

            if !message.created_at.isEmpty {
                Text(RecordsViewModel.compactDateTime(message.created_at))
                    .font(.system(size: 11))
                    .foregroundColor(.secondary)
                    .monospacedDigit()
            }
            Text("#\(message.seq)")
                .font(.system(size: 11, design: .monospaced))
                .foregroundColor(.secondary.opacity(0.75))
        }
    }

    private func payloadSection(_ json: String) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            Button(action: onTogglePayload) {
                HStack(spacing: 4) {
                    Image(systemName: isPayloadExpanded ? "chevron.down" : "chevron.right")
                        .font(.system(size: 9, weight: .semibold))
                    Text(L10n.text("dot.message.payload_json", fallback: "Structured Payload (JSON)"))
                        .font(.system(size: 10.5, weight: .medium))
                }
                .foregroundColor(.secondary)
            }
            .buttonStyle(.plain)

            if isPayloadExpanded {
                ScrollView([.vertical, .horizontal], showsIndicators: true) {
                    Text(json)
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundColor(.primary.opacity(0.9))
                        .textSelection(.enabled)
                        .padding(8)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(maxHeight: 200)
                .background(
                    RoundedRectangle(cornerRadius: 6, style: .continuous)
                        .fill(Color(nsColor: .textBackgroundColor).opacity(0.85))
                        .overlay(
                            RoundedRectangle(cornerRadius: 6, style: .continuous)
                                .stroke(Color(nsColor: .separatorColor).opacity(0.5), lineWidth: 0.6)
                        )
                )
            }
        }
    }

    private var footerRow: some View {
        HStack(spacing: 8) {
            if !message.task_id.isEmpty {
                Button(action: onFilterTask) {
                    HStack(spacing: 3.5) {
                        Image(systemName: isTaskFiltered ? "line.3.horizontal.decrease.circle.fill" : "tag")
                            .font(.system(size: 10))
                        Text(message.task_id)
                            .font(.system(size: 11, design: .monospaced))
                    }
                    .foregroundColor(isTaskFiltered ? .accentColor : (hoverTask ? .primary : .secondary))
                    .padding(.horizontal, 5)
                    .padding(.vertical, 2)
                    .background(
                        RoundedRectangle(cornerRadius: CBRadius.xs, style: .continuous)
                            .fill(hoverTask ? CBColor.hoverFill : .clear)
                    )
                }
                .buttonStyle(.plain)
                .cbHover($hoverTask)
                .help(L10n.text("dot.message.filter_task_help", fallback: "Filter conversation by this task_id"))
            }

            if message.isOutbound {
                deliveryReceiptBadge
            }

            Spacer(minLength: 6)

            Button {
                RecordsViewModel.copyToPasteboard(message.summary)
                copied = true
                DispatchQueue.main.asyncAfter(deadline: .now() + 1.2) {
                    copied = false
                }
            } label: {
                HStack(spacing: 3.5) {
                    Image(systemName: copied ? "checkmark" : "doc.on.doc")
                        .font(.system(size: 10))
                    Text(copied ? L10n.text("records.copied", fallback: "Copied") : L10n.text("records.copy", fallback: "Copy"))
                        .font(.system(size: 11))
                }
                .foregroundColor(copied ? CBColor.positive : (hoverCopy ? .primary : .secondary))
                .padding(.horizontal, 6)
                .padding(.vertical, 2.5)
                .background(
                    RoundedRectangle(cornerRadius: CBRadius.xs, style: .continuous)
                        .fill(hoverCopy ? CBColor.hoverFill : .clear)
                )
            }
            .buttonStyle(.plain)
            .cbHover($hoverCopy)

            Button(action: onReply) {
                HStack(spacing: 3.5) {
                    Image(systemName: "arrowshape.turn.up.left")
                        .font(.system(size: 10))
                    Text(L10n.text("dot.message.reply", fallback: "Reply"))
                        .font(.system(size: 11, weight: .medium))
                }
                .foregroundColor(.accentColor)
                .padding(.horizontal, 6)
                .padding(.vertical, 2.5)
                .background(
                    RoundedRectangle(cornerRadius: CBRadius.xs, style: .continuous)
                        .fill(hoverReply ? Color.accentColor.opacity(0.10) : .clear)
                )
            }
            .buttonStyle(.plain)
            .cbHover($hoverReply)
            .help(L10n.text("dot.message.reply_help", fallback: "Fill channel and task_id into composer"))
        }
        .padding(.top, 2)
    }

    @ViewBuilder
    private var deliveryReceiptBadge: some View {
        let total = message.delivered_count + message.failed_count
        if total == 0 {
            HStack(spacing: 3) {
                Circle()
                    .fill(CBColor.warning)
                    .frame(width: 5.5, height: 5.5)
                Text(L10n.text("dot.delivery.local_only", fallback: "Recorded locally (no subscriber)"))
                    .font(.system(size: 11))
                    .foregroundColor(CBColor.warning)
            }
        } else if message.failed_count == 0 {
            HStack(spacing: 3) {
                Image(systemName: "checkmark.circle.fill")
                    .font(.system(size: 10.5))
                    .foregroundColor(CBColor.positive)
                Text(L10n.format("dot.delivery.ok", fallback: "Delivered %d/%d", message.delivered_count, total))
                    .font(.system(size: 11))
                    .foregroundColor(CBColor.positive)
                    .monospacedDigit()
            }
        } else {
            HStack(spacing: 3) {
                Image(systemName: "exclamationmark.triangle.fill")
                    .font(.system(size: 10.5))
                    .foregroundColor(CBColor.danger)
                Text(
                    message.delivery_error.isEmpty
                        ? L10n.format("dot.delivery.failed", fallback: "Failed %d/%d", message.failed_count, total)
                        : L10n.format("dot.delivery.failed_detail", fallback: "Failed %d/%d · %@", message.failed_count, total, message.delivery_error)
                )
                .font(.system(size: 11))
                .foregroundColor(CBColor.danger)
                .lineLimit(1)
            }
        }
    }
}

// MARK: - Isolated Composer & Send Notice

/// Isolated from `DotMessagesViewModel`'s message/subscription polling state so
/// incoming refreshes never rebuild or disturb active IME composition, and
/// keystrokes never re-render the message stream or sidebar.
private struct DotComposerView: View {
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @ObservedObject var composer: DotComposerState
    let availableChannels: [String]
    let availableTargets: [String]
    let sending: Bool
    let focusRequestToken: Int
    let onSend: () -> Void

    @State private var editorFocused: Bool = false

    private var canSend: Bool {
        !sending && !composer.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            // Routing metadata strip: Channel, @Subagent, Task ID
            CBWrapLayout(spacing: 8, lineSpacing: 6) {
                // Channel input + quick menu
                HStack(spacing: 4) {
                    Image(systemName: "number")
                        .font(.system(size: 10, weight: .medium))
                        .foregroundColor(.secondary)
                    TextField(
                        L10n.text("dot.composer.channel_placeholder", fallback: "default"),
                        text: $composer.channel
                    )
                    .textFieldStyle(.plain)
                    .font(.system(size: 11.5, design: .monospaced))
                    .frame(width: 96)

                    Menu {
                        ForEach(availableChannels, id: \.self) { ch in
                            Button("#\(ch)") {
                                composer.channel = ch
                            }
                        }
                    } label: {
                        Image(systemName: "chevron.down")
                            .font(.system(size: 8.5, weight: .semibold))
                            .foregroundColor(.secondary)
                            .frame(width: 14, height: 14)
                            .contentShape(Rectangle())
                    }
                    .menuStyle(.button)
                    .buttonStyle(.plain)
                    .menuIndicator(.hidden)
                    .fixedSize()
                }
                .padding(.horizontal, 8)
                .padding(.vertical, 4)
                .background(composerFieldBackground)
                .help(L10n.text("dot.composer.channel_help", fallback: "Channel name (matches host.message subscription channel filter)"))

                // Target input + quick menu
                HStack(spacing: 4) {
                    Text("@")
                        .font(.system(size: 11, weight: .semibold, design: .monospaced))
                        .foregroundColor(.secondary)
                    TextField(
                        L10n.text("dot.composer.subagent_placeholder", fallback: "target (optional)"),
                        text: $composer.target
                    )
                    .textFieldStyle(.plain)
                    .font(.system(size: 11.5, design: .monospaced))
                    .frame(width: 132)

                    if !availableTargets.isEmpty {
                        Menu {
                            Button(L10n.text("dot.composer.any_subagent", fallback: "Any target")) {
                                composer.target = ""
                            }
                            Divider()
                            ForEach(availableTargets, id: \.self) { target in
                                Button("@\(target)") {
                                    composer.target = target
                                }
                            }
                        } label: {
                            Image(systemName: "chevron.down")
                                .font(.system(size: 8.5, weight: .semibold))
                                .foregroundColor(.secondary)
                                .frame(width: 14, height: 14)
                                .contentShape(Rectangle())
                        }
                        .menuStyle(.button)
                        .buttonStyle(.plain)
                        .menuIndicator(.hidden)
                        .fixedSize()
                    } else if !composer.target.isEmpty {
                        Button {
                            composer.target = ""
                        } label: {
                            Image(systemName: "xmark.circle.fill")
                                .font(.system(size: 10.5))
                                .foregroundColor(.secondary)
                                .frame(width: 24, height: 24)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(L10n.text("common.clear", fallback: "Clear"))
                    }
                }
                .padding(.horizontal, 8)
                .padding(.vertical, 2)
                .background(composerFieldBackground)
                .help(L10n.text("dot.composer.subagent_help", fallback: "Optional routing target label (for example subagent, workflow, or role)"))

                // Task ID input
                HStack(spacing: 4) {
                    Image(systemName: "tag")
                        .font(.system(size: 10, weight: .medium))
                        .foregroundColor(.secondary)
                    TextField(
                        L10n.text("dot.composer.task_placeholder", fallback: "task_id (auto)"),
                        text: $composer.taskID
                    )
                    .textFieldStyle(.plain)
                    .font(.system(size: 11.5, design: .monospaced))
                    .frame(minWidth: 118, maxWidth: 180)

                    if !composer.taskID.isEmpty {
                        Button {
                            composer.taskID = ""
                        } label: {
                            Image(systemName: "xmark.circle.fill")
                                .font(.system(size: 10.5))
                                .foregroundColor(.secondary)
                                .frame(width: 24, height: 24)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(L10n.text("common.clear", fallback: "Clear"))
                    }
                }
                .padding(.horizontal, 8)
                .padding(.vertical, 2)
                .background(composerFieldBackground)
                .help(L10n.text("dot.composer.task_help", fallback: "Optional task_id to correlate replies; leave blank to generate a new one"))
            }

            // IME-safe text editor + Send button
            HStack(alignment: .bottom, spacing: 10) {
                IMESafeTextEditor(
                    text: $composer.text,
                    isFocused: $editorFocused,
                    placeholder: L10n.text("dot.composer.placeholder", fallback: "Write a message or task for ChatGPT, Dot, or a subagent… (⌘↩ to send)"),
                    fontSize: 13,
                    focusRequestToken: focusRequestToken,
                    onSubmit: onSend
                )
                .padding(.horizontal, 4)
                .padding(.vertical, 4)
                .frame(minHeight: 54, maxHeight: 128)
                .background(
                    RoundedRectangle(cornerRadius: 8, style: .continuous)
                        .fill(Color(nsColor: .textBackgroundColor))
                        .overlay(
                            RoundedRectangle(cornerRadius: 8, style: .continuous)
                                .stroke(
                                    editorFocused
                                        ? Color.accentColor.opacity(0.65)
                                        : Color(nsColor: .separatorColor).opacity(0.8),
                                    lineWidth: editorFocused ? 1.2 : 0.8
                                )
                        )
                )

                Button {
                    onSend()
                } label: {
                    HStack(spacing: 5) {
                        if sending {
                            ProgressView()
                                .controlSize(.small)
                                .scaleEffect(0.72)
                                .frame(width: 12, height: 12)
                        } else {
                            Image(systemName: "paperplane.fill")
                                .font(.system(size: 11, weight: .semibold))
                        }
                        Text(L10n.text("dot.composer.send", fallback: "Send"))
                            .font(.system(size: 12, weight: .semibold))
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 7)
                }
                .cbPrimaryButton()
                .disabled(!canSend)
                .keyboardShortcut(.return, modifiers: .command)
                .help(L10n.text("dot.composer.send_help", fallback: "Dispatch message via host.message (⌘↩)"))
            }
        }
        .frame(maxWidth: 920)
        .padding(.horizontal, 24)
        .padding(.vertical, 12)
        .frame(maxWidth: .infinity)
        .background(CBHeaderBarBackground())
    }

    private var composerFieldBackground: some View {
        Capsule()
            .fill(CBColor.surfaceRecessed)
            .overlay(
                Capsule()
                    .strokeBorder(CBColor.hairlineStrong, lineWidth: 0.75)
            )
    }
}

private struct DotSendNoticeBanner: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    let notice: DotSendNotice
    @ObservedObject var composer: DotComposerState
    let onContinueTask: (String) -> Void
    let onDismiss: () -> Void

    private var color: Color {
        switch notice.kind {
        case .delivered: return CBColor.positive
        case .localOnly, .warning: return CBColor.warning
        case .error: return CBColor.danger
        }
    }

    private var symbol: String {
        switch notice.kind {
        case .delivered: return "checkmark.circle.fill"
        case .localOnly: return "info.circle.fill"
        case .warning: return "exclamationmark.triangle.fill"
        case .error: return "xmark.octagon.fill"
        }
    }

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: symbol)
                .font(.system(size: 12))
                .foregroundColor(color)
            Text(notice.message)
                .font(.system(size: 11.5))
                .foregroundColor(.primary)
                .lineLimit(2)
                .textSelection(.enabled)
            Spacer(minLength: 6)
            if let taskID = notice.taskID, !taskID.isEmpty, composer.taskID != taskID {
                Button(L10n.text("dot.notice.continue_task", fallback: "Continue Task")) {
                    onContinueTask(taskID)
                }
                .buttonStyle(.borderless)
                .font(.system(size: 11, weight: .medium))
                .foregroundColor(.accentColor)
            }
            Button {
                onDismiss()
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 9.5, weight: .semibold))
                    .foregroundColor(.secondary)
                    .frame(width: 24, height: 24)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(L10n.text("common.close", fallback: "Close"))
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .frame(maxWidth: 920)
        .background(
            RoundedRectangle(cornerRadius: 7, style: .continuous)
                .fill(color.opacity(0.10))
                .overlay(
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .stroke(color.opacity(0.32), lineWidth: 0.8)
                )
        )
        .task(id: notice) {
            guard notice.kind == .delivered else { return }
            try? await Task.sleep(nanoseconds: 5_000_000_000)
            guard !Task.isCancelled else { return }
            CBMotion.perform(reduceMotion: reduceMotion, CBMotion.emphasis) {
                onDismiss()
            }
        }
    }
}
