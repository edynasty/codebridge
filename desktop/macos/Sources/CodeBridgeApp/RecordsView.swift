import CodeBridgeIPC
import SwiftUI

struct RecordsRootView: View {
    @ObservedObject var viewModel: RecordsViewModel

    var body: some View {
        VStack(spacing: 0) {
            headerBar
            Divider()
            if viewModel.activeTab == .toolCalls {
                ToolCallsTabView(viewModel: viewModel)
            } else {
                HistoricalRunsTabView(viewModel: viewModel)
            }
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .onChange(of: viewModel.activeTab) { newTab in
            if newTab == .toolCalls {
                if viewModel.calls.isEmpty && !viewModel.callsLoading {
                    viewModel.refreshToolCalls(preserveSelection: true)
                }
            } else {
                if viewModel.runs.isEmpty && !viewModel.runsLoading {
                    viewModel.refreshRuns(preserveSelection: true)
                }
            }
        }
    }

    private var headerBar: some View {
        HStack(spacing: 14) {
            HStack(spacing: 10) {
                ZStack {
                    RoundedRectangle(cornerRadius: 8, style: .continuous)
                        .fill(
                            LinearGradient(
                                colors: [
                                    Color(red: 0.30, green: 0.35, blue: 0.80),
                                    Color(red: 0.44, green: 0.32, blue: 0.85)
                                ],
                                startPoint: .topLeading,
                                endPoint: .bottomTrailing
                            )
                        )
                        .frame(width: 30, height: 30)
                    Image(systemName: "waveform.path.ecg")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundColor(.white)
                }
                VStack(alignment: .leading, spacing: 1) {
                    Text(L10n.text("records.window.title", fallback: "CodeBridge Records"))
                        .font(.system(size: 14, weight: .semibold))
                    Text(L10n.text("records.window.subtitle", fallback: "LLM tool calls & persisted runtime audit"))
                        .font(.system(size: 11))
                        .foregroundColor(.secondary)
                }
            }

            Spacer(minLength: 16)

            Picker("", selection: $viewModel.activeTab) {
                Label(
                    L10n.text("records.tab.tool_calls", fallback: "LLM Tool Calls"),
                    systemImage: "sparkles.rectangle.stack"
                )
                .tag(RecordsTab.toolCalls)

                Label(
                    L10n.text("records.tab.runs", fallback: "Agent Runs"),
                    systemImage: "clock.arrow.circlepath"
                )
                .tag(RecordsTab.runs)
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .frame(maxWidth: 320)

            Spacer(minLength: 16)

            HStack(spacing: 8) {
                Toggle(isOn: Binding(
                    get: { viewModel.autoRefreshEnabled },
                    set: { viewModel.setAutoRefresh($0) }
                )) {
                    HStack(spacing: 5) {
                        Circle()
                            .fill(viewModel.autoRefreshEnabled ? Color.green : Color.secondary.opacity(0.4))
                            .frame(width: 7, height: 7)
                        Text(L10n.text("records.auto_refresh", fallback: "Live"))
                            .font(.system(size: 12, weight: .medium))
                    }
                }
                .toggleStyle(.button)
                .controlSize(.regular)

                Button {
                    viewModel.refreshActiveTab()
                } label: {
                    HStack(spacing: 5) {
                        if (viewModel.activeTab == .toolCalls && viewModel.callsLoading)
                            || (viewModel.activeTab == .runs && viewModel.runsLoading) {
                            ProgressView()
                                .controlSize(.small)
                                .scaleEffect(0.75)
                        } else {
                            Image(systemName: "arrow.clockwise")
                                .font(.system(size: 12, weight: .medium))
                        }
                        Text(L10n.text("common.refresh", fallback: "Refresh"))
                            .font(.system(size: 12, weight: .medium))
                    }
                }
                .buttonStyle(.borderedProminent)
                .tint(Color(red: 0.30, green: 0.35, blue: 0.80))
                .keyboardShortcut("r", modifiers: .command)
            }
        }
        .padding(.horizontal, 18)
        .padding(.vertical, 12)
        .background(Color(nsColor: .controlBackgroundColor).opacity(0.55))
    }
}

// MARK: - LLM Tool Calls Tab

private struct ToolCallsTabView: View {
    @ObservedObject var viewModel: RecordsViewModel

    var body: some View {
        VStack(spacing: 0) {
            kpiStrip
            filterBar
            Divider()
            HSplitView {
                callsListColumn
                    .frame(minWidth: 340, idealWidth: 400, maxWidth: 520)
                callDetailColumn
                    .frame(minWidth: 520, maxWidth: .infinity, maxHeight: .infinity)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private var kpiStrip: some View {
        let stats = viewModel.stats
        let issues = stats.error_count + stats.denied_count + stats.approval_count
        let successPct: String = stats.total_count > 0
            ? String(format: "%.0f%%", (Double(stats.ok_count) / Double(stats.total_count)) * 100.0)
            : "—"

        return HStack(spacing: 12) {
            MetricCard(
                title: L10n.text("records.kpi.total", fallback: "Total Calls"),
                value: "\(stats.total_count)",
                subtitle: L10n.format("records.kpi.distinct_tools", fallback: "%d tools", stats.distinct_tools.count),
                symbol: "bolt.horizontal.fill",
                accent: Color(red: 0.30, green: 0.35, blue: 0.80)
            )
            MetricCard(
                title: L10n.text("records.kpi.success", fallback: "Success"),
                value: "\(stats.ok_count)",
                subtitle: successPct,
                symbol: "checkmark.seal.fill",
                accent: Color(red: 0.12, green: 0.68, blue: 0.38)
            )
            MetricCard(
                title: L10n.text("records.kpi.issues", fallback: "Errors / Blocked"),
                value: "\(issues)",
                subtitle: L10n.format(
                    "records.kpi.issues_breakdown",
                    fallback: "%d err · %d denied · %d wait",
                    stats.error_count, stats.denied_count, stats.approval_count
                ),
                symbol: "exclamationmark.triangle.fill",
                accent: issues > 0 ? Color(red: 0.88, green: 0.36, blue: 0.16) : .secondary
            )
            MetricCard(
                title: L10n.text("records.kpi.latency", fallback: "Avg Latency"),
                value: RecordsViewModel.formatDuration(stats.avg_duration_ms),
                subtitle: viewModel.callsServerTime.map { L10n.date($0) }
                    ?? L10n.text("records.kpi.waiting", fallback: "Not synced"),
                symbol: "gauge.medium",
                accent: Color(red: 0.14, green: 0.52, blue: 0.88)
            )
        }
        .padding(.horizontal, 18)
        .padding(.top, 12)
        .padding(.bottom, 8)
    }

    private var filterBar: some View {
        VStack(spacing: 8) {
            HStack(spacing: 10) {
                HStack(spacing: 6) {
                    Image(systemName: "magnifyingglass")
                        .foregroundColor(.secondary)
                        .font(.system(size: 12))
                    TextField(
                        L10n.text("records.search.placeholder", fallback: "Search tool, path, command, args, or error…"),
                        text: $viewModel.searchQuery
                    )
                    .textFieldStyle(.plain)
                    .font(.system(size: 12))
                    .onSubmit {
                        viewModel.refreshToolCalls(preserveSelection: false)
                    }
                    if !viewModel.searchQuery.isEmpty {
                        Button {
                            viewModel.searchQuery = ""
                            viewModel.refreshToolCalls(preserveSelection: false)
                        } label: {
                            Image(systemName: "xmark.circle.fill")
                                .foregroundColor(.secondary)
                                .font(.system(size: 12))
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(
                    RoundedRectangle(cornerRadius: 8, style: .continuous)
                        .fill(Color(nsColor: .textBackgroundColor))
                        .overlay(
                            RoundedRectangle(cornerRadius: 8, style: .continuous)
                                .stroke(Color(nsColor: .separatorColor), lineWidth: 1)
                        )
                )

                Picker(
                    L10n.text("records.filter.tool", fallback: "Tool"),
                    selection: $viewModel.selectedToolFilter
                ) {
                    Text(L10n.text("records.filter.all_tools", fallback: "All Tools")).tag("")
                    ForEach(viewModel.stats.distinct_tools, id: \.self) { name in
                        Text(name).tag(name)
                    }
                }
                .labelsHidden()
                .frame(width: 150)
                .onChange(of: viewModel.selectedToolFilter) { _ in
                    viewModel.refreshToolCalls(preserveSelection: false)
                }

                Picker(
                    L10n.text("records.filter.caller", fallback: "Caller"),
                    selection: $viewModel.selectedCallerFilter
                ) {
                    Text(L10n.text("records.filter.all_callers", fallback: "All Callers")).tag("")
                    Text(L10n.text("records.caller.remote", fallback: "ChatGPT / Remote")).tag("remote_ai")
                    Text(L10n.text("records.caller.local", fallback: "Local MCP")).tag("local_mcp")
                }
                .labelsHidden()
                .frame(width: 145)
                .onChange(of: viewModel.selectedCallerFilter) { _ in
                    viewModel.refreshToolCalls(preserveSelection: false)
                }

                if viewModel.hasActiveCallFilters {
                    Button(L10n.text("records.filter.reset", fallback: "Reset")) {
                        viewModel.resetCallFilters()
                    }
                    .controlSize(.small)
                }
            }

            HStack(spacing: 6) {
                statusFilterChip(
                    label: L10n.text("records.filter.all", fallback: "All"),
                    count: viewModel.stats.total_count,
                    value: "",
                    color: Color(red: 0.30, green: 0.35, blue: 0.80)
                )
                statusFilterChip(
                    label: L10n.text("records.status.ok", fallback: "Success"),
                    count: viewModel.stats.ok_count,
                    value: "ok",
                    color: RecordsViewModel.statusColor("ok")
                )
                statusFilterChip(
                    label: L10n.text("records.status.error", fallback: "Error"),
                    count: viewModel.stats.error_count,
                    value: "error",
                    color: RecordsViewModel.statusColor("error")
                )
                statusFilterChip(
                    label: L10n.text("records.status.denied", fallback: "Denied"),
                    count: viewModel.stats.denied_count,
                    value: "denied",
                    color: RecordsViewModel.statusColor("denied")
                )
                statusFilterChip(
                    label: L10n.text("records.status.approval", fallback: "Approval"),
                    count: viewModel.stats.approval_count,
                    value: "approval_required",
                    color: RecordsViewModel.statusColor("approval_required")
                )
                Spacer()
                Text(L10n.format("records.showing_count", fallback: "Showing %d", viewModel.calls.count))
                    .font(.system(size: 11))
                    .foregroundColor(.secondary)
                    .monospacedDigit()
            }
        }
        .padding(.horizontal, 18)
        .padding(.bottom, 10)
    }

    private func statusFilterChip(label: String, count: Int, value: String, color: Color) -> some View {
        let active = viewModel.selectedStatusFilter == value
        return Button {
            viewModel.selectedStatusFilter = value
            viewModel.refreshToolCalls(preserveSelection: false)
        } label: {
            HStack(spacing: 5) {
                Circle()
                    .fill(active ? Color.white : color)
                    .frame(width: 6, height: 6)
                Text(label)
                    .font(.system(size: 11, weight: active ? .semibold : .medium))
                Text("\(count)")
                    .font(.system(size: 10, weight: .semibold))
                    .monospacedDigit()
                    .padding(.horizontal, 5)
                    .padding(.vertical, 1)
                    .background(
                        Capsule()
                            .fill(active ? Color.white.opacity(0.22) : Color.secondary.opacity(0.14))
                    )
            }
            .padding(.horizontal, 9)
            .padding(.vertical, 4)
            .foregroundColor(active ? .white : .primary)
            .background(
                Capsule()
                    .fill(active ? color : Color(nsColor: .controlBackgroundColor))
                    .overlay(
                        Capsule()
                            .stroke(active ? color : Color(nsColor: .separatorColor), lineWidth: 1)
                    )
            )
        }
        .buttonStyle(.plain)
    }

    private var callsListColumn: some View {
        VStack(spacing: 0) {
            if let error = viewModel.callsError {
                inlineErrorBanner(error)
                    .padding(12)
            }

            if viewModel.calls.isEmpty && !viewModel.callsLoading {
                VStack(spacing: 10) {
                    Spacer()
                    Image(systemName: viewModel.hasActiveCallFilters ? "line.3.horizontal.decrease.circle" : "tray")
                        .font(.system(size: 32, weight: .light))
                        .foregroundColor(.secondary.opacity(0.7))
                    Text(
                        viewModel.hasActiveCallFilters
                            ? L10n.text("records.empty.filtered", fallback: "No tool calls match the current filters")
                            : L10n.text("records.empty.calls", fallback: "No LLM tool calls recorded yet")
                    )
                    .font(.system(size: 13, weight: .medium))
                    .foregroundColor(.secondary)
                    if viewModel.hasActiveCallFilters {
                        Button(L10n.text("records.filter.reset", fallback: "Reset Filters")) {
                            viewModel.resetCallFilters()
                        }
                        .controlSize(.small)
                    } else {
                        Text(L10n.text("records.empty.calls.hint", fallback: "MCP tool calls from ChatGPT or local clients will appear here with parameters, output, and latency."))
                            .font(.system(size: 11))
                            .foregroundColor(.secondary.opacity(0.85))
                            .multilineTextAlignment(.center)
                            .frame(maxWidth: 260)
                    }
                    Spacer()
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    LazyVStack(spacing: 8) {
                        ForEach(viewModel.calls) { item in
                            ToolCallRowCard(
                                item: item,
                                isSelected: viewModel.selectedCallID == item.call_id
                            )
                            .contentShape(Rectangle())
                            .onTapGesture {
                                viewModel.selectToolCall(item.call_id)
                            }
                        }

                        if viewModel.callsHasMore {
                            Button {
                                viewModel.loadMoreToolCalls()
                            } label: {
                                HStack(spacing: 6) {
                                    if viewModel.callsLoading {
                                        ProgressView().controlSize(.small)
                                    }
                                    Text(L10n.text("records.load_more", fallback: "Load More"))
                                        .font(.system(size: 12, weight: .medium))
                                }
                                .frame(maxWidth: .infinity)
                                .padding(.vertical, 6)
                            }
                            .buttonStyle(.bordered)
                            .disabled(viewModel.callsLoading)
                            .padding(.top, 4)
                        }
                    }
                    .padding(12)
                }
            }
        }
        .background(Color(nsColor: .underPageBackgroundColor).opacity(0.45))
    }

    private var callDetailColumn: some View {
        Group {
            if viewModel.callDetailLoading && viewModel.selectedCallDetail == nil {
                VStack(spacing: 10) {
                    ProgressView()
                    Text(L10n.text("common.loading", fallback: "Loading…"))
                        .font(.system(size: 12))
                        .foregroundColor(.secondary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let error = viewModel.callDetailError {
                VStack(spacing: 10) {
                    inlineErrorBanner(error)
                        .frame(maxWidth: 460)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let detail = viewModel.selectedCallDetail {
                ToolCallDetailPane(detail: detail)
            } else {
                VStack(spacing: 10) {
                    Image(systemName: "doc.text.magnifyingglass")
                        .font(.system(size: 34, weight: .light))
                        .foregroundColor(.secondary.opacity(0.65))
                    Text(L10n.text("records.select.call", fallback: "Select a tool call to inspect parameters and output"))
                        .font(.system(size: 13))
                        .foregroundColor(.secondary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .background(Color(nsColor: .windowBackgroundColor))
    }
}

private struct ToolCallRowCard: View {
    let item: RuntimeToolCallSummary
    let isSelected: Bool

    var body: some View {
        let cat = ToolCategory.classify(item.tool_name)
        let statusColor = RecordsViewModel.statusColor(item.status)

        HStack(spacing: 0) {
            RoundedRectangle(cornerRadius: 2)
                .fill(isSelected ? cat.tintColor : Color.clear)
                .frame(width: 3)
                .padding(.vertical, 6)

            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: 7) {
                    Image(systemName: cat.symbolName)
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundColor(cat.tintColor)
                        .frame(width: 22, height: 22)
                        .background(
                            RoundedRectangle(cornerRadius: 6, style: .continuous)
                                .fill(cat.tintColor.opacity(0.14))
                        )

                    Text(item.tool_name)
                        .font(.system(size: 12.5, weight: .semibold, design: .monospaced))
                        .foregroundColor(.primary)
                        .lineLimit(1)

                    Spacer(minLength: 4)

                    StatusPill(
                        label: RecordsViewModel.statusLabel(item.status),
                        color: statusColor
                    )
                }

                if let target = item.target_summary, !target.isEmpty {
                    Text(target)
                        .font(.system(size: 11.5))
                        .foregroundColor(.primary.opacity(0.86))
                        .lineLimit(2)
                } else if let preview = item.args_preview, !preview.isEmpty, preview != "{}" {
                    Text(preview)
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundColor(.secondary)
                        .lineLimit(1)
                }

                HStack(spacing: 6) {
                    Text(RecordsViewModel.callerLabel(item.caller_class))
                        .font(.system(size: 10, weight: .medium))
                        .foregroundColor(.secondary)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(Capsule().fill(Color.secondary.opacity(0.11)))

                    if let client = item.client_name, !client.isEmpty {
                        Text(client)
                            .font(.system(size: 10))
                            .foregroundColor(.secondary)
                            .lineLimit(1)
                    }

                    Spacer(minLength: 4)

                    Text(L10n.date(item.at))
                        .font(.system(size: 10))
                        .foregroundColor(.secondary)
                        .monospacedDigit()

                    Text(RecordsViewModel.formatDuration(item.duration_ms))
                        .font(.system(size: 10, weight: .semibold, design: .monospaced))
                        .foregroundColor(RecordsViewModel.latencyColor(item.duration_ms))
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(
                            Capsule()
                                .fill(RecordsViewModel.latencyColor(item.duration_ms).opacity(0.12))
                        )
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 9)
        }
        .background(
            RoundedRectangle(cornerRadius: 10, style: .continuous)
                .fill(isSelected ? cat.tintColor.opacity(0.10) : Color(nsColor: .controlBackgroundColor))
                .overlay(
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .stroke(
                            isSelected ? cat.tintColor.opacity(0.55) : Color(nsColor: .separatorColor).opacity(0.6),
                            lineWidth: isSelected ? 1.2 : 0.8
                        )
                )
        )
    }
}

private struct ToolCallDetailPane: View {
    let detail: RuntimeToolCallDetail
    @State private var copiedFull = false

    var body: some View {
        let cat = ToolCategory.classify(detail.tool_name)
        let statusColor = RecordsViewModel.statusColor(detail.status)

        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                // Header card
                VStack(alignment: .leading, spacing: 12) {
                    HStack(alignment: .center, spacing: 12) {
                        ZStack {
                            RoundedRectangle(cornerRadius: 10, style: .continuous)
                                .fill(cat.tintColor.opacity(0.15))
                                .frame(width: 40, height: 40)
                            Image(systemName: cat.symbolName)
                                .font(.system(size: 18, weight: .semibold))
                                .foregroundColor(cat.tintColor)
                        }

                        VStack(alignment: .leading, spacing: 3) {
                            HStack(spacing: 8) {
                                Text(detail.tool_name)
                                    .font(.system(size: 16, weight: .bold, design: .monospaced))
                                    .textSelection(.enabled)
                                StatusPill(
                                    label: RecordsViewModel.statusLabel(detail.status),
                                    color: statusColor
                                )
                                Text(cat.localizedLabel)
                                    .font(.system(size: 10.5, weight: .medium))
                                    .foregroundColor(cat.tintColor)
                                    .padding(.horizontal, 7)
                                    .padding(.vertical, 2)
                                    .background(Capsule().fill(cat.tintColor.opacity(0.12)))
                            }
                            if let target = detail.target_summary, !target.isEmpty {
                                Text(target)
                                    .font(.system(size: 12))
                                    .foregroundColor(.secondary)
                                    .textSelection(.enabled)
                            }
                        }

                        Spacer()

                        Button {
                            let summary = """
                            Tool: \(detail.tool_name)
                            Call ID: \(detail.call_id)
                            Status: \(detail.status) (\(RecordsViewModel.formatDuration(detail.duration_ms)))
                            Time: \(detail.at)
                            Caller: \(detail.caller_class) \(detail.client_name ?? "")

                            --- Arguments ---
                            \(detail.args_json)

                            --- Result ---
                            \(detail.result_summary)
                            """
                            RecordsViewModel.copyToPasteboard(summary)
                            copiedFull = true
                            DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { copiedFull = false }
                        } label: {
                            Label(
                                copiedFull
                                    ? L10n.text("records.copied", fallback: "Copied")
                                    : L10n.text("records.copy_all", fallback: "Copy Record"),
                                systemImage: copiedFull ? "checkmark" : "doc.on.doc"
                            )
                            .font(.system(size: 11.5, weight: .medium))
                        }
                        .controlSize(.small)
                    }

                    Divider()

                    LazyVGrid(
                        columns: [
                            GridItem(.flexible(), alignment: .leading),
                            GridItem(.flexible(), alignment: .leading),
                            GridItem(.flexible(), alignment: .leading)
                        ],
                        spacing: 10
                    ) {
                        MetadataField(
                            label: L10n.text("records.meta.call_id", fallback: "Call ID"),
                            value: detail.call_id,
                            monospaced: true
                        )
                        MetadataField(
                            label: L10n.text("records.meta.time", fallback: "Timestamp"),
                            value: L10n.date(detail.at)
                        )
                        MetadataField(
                            label: L10n.text("records.meta.latency", fallback: "Latency"),
                            value: RecordsViewModel.formatDuration(detail.duration_ms),
                            monospaced: true
                        )
                        MetadataField(
                            label: L10n.text("records.meta.caller", fallback: "Caller"),
                            value: RecordsViewModel.callerLabel(detail.caller_class)
                        )
                        MetadataField(
                            label: L10n.text("records.meta.client", fallback: "Client"),
                            value: (detail.client_name?.isEmpty == false) ? detail.client_name! : "—"
                        )
                        MetadataField(
                            label: L10n.text("records.meta.error_category", fallback: "Category"),
                            value: (detail.error_category?.isEmpty == false) ? detail.error_category! : "—",
                            monospaced: true
                        )
                    }
                }
                .padding(16)
                .background(
                    RoundedRectangle(cornerRadius: 12, style: .continuous)
                        .fill(Color(nsColor: .controlBackgroundColor))
                        .overlay(
                            RoundedRectangle(cornerRadius: 12, style: .continuous)
                                .stroke(Color(nsColor: .separatorColor).opacity(0.65), lineWidth: 1)
                        )
                )

                // Error callout if applicable
                if detail.status != "ok", let errMsg = detail.error_message, !errMsg.isEmpty {
                    HStack(alignment: .top, spacing: 10) {
                        Image(systemName: "exclamationmark.octagon.fill")
                            .foregroundColor(statusColor)
                            .font(.system(size: 15))
                            .padding(.top, 1)
                        VStack(alignment: .leading, spacing: 3) {
                            Text(detail.error_category?.isEmpty == false ? detail.error_category! : RecordsViewModel.statusLabel(detail.status))
                                .font(.system(size: 12, weight: .semibold, design: .monospaced))
                                .foregroundColor(statusColor)
                            Text(errMsg)
                                .font(.system(size: 12))
                                .foregroundColor(.primary)
                                .textSelection(.enabled)
                        }
                        Spacer(minLength: 0)
                    }
                    .padding(12)
                    .background(
                        RoundedRectangle(cornerRadius: 10, style: .continuous)
                            .fill(statusColor.opacity(0.10))
                            .overlay(
                                RoundedRectangle(cornerRadius: 10, style: .continuous)
                                    .stroke(statusColor.opacity(0.35), lineWidth: 1)
                            )
                    )
                }

                CodeSectionCard(
                    title: L10n.text("records.section.args", fallback: "Request Arguments (JSON)"),
                    symbol: "arrow.up.circle",
                    content: detail.args_json.isEmpty ? "{}" : detail.args_json,
                    truncated: detail.args_truncated,
                    accent: Color(red: 0.25, green: 0.45, blue: 0.88)
                )

                CodeSectionCard(
                    title: L10n.text("records.section.result", fallback: "Tool Result / Output"),
                    symbol: "arrow.down.circle",
                    content: detail.result_summary.isEmpty
                        ? L10n.text("records.empty.output", fallback: "(empty output)")
                        : detail.result_summary,
                    truncated: detail.result_truncated,
                    accent: Color(red: 0.12, green: 0.62, blue: 0.45)
                )
            }
            .padding(16)
        }
    }
}

// MARK: - Historical Runs Tab

private struct HistoricalRunsTabView: View {
    @ObservedObject var viewModel: RecordsViewModel
    @State private var runSubTab: Int = 0

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                HStack(spacing: 6) {
                    Image(systemName: "line.3.horizontal.decrease")
                        .foregroundColor(.secondary)
                        .font(.system(size: 12))
                    TextField(
                        L10n.text("inspector.session.placeholder", fallback: "Optional exact Session ID (empty = all runs)"),
                        text: $viewModel.runSessionFilter
                    )
                    .textFieldStyle(.plain)
                    .font(.system(size: 12))
                    .onSubmit {
                        viewModel.refreshRuns(preserveSelection: false)
                    }
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(
                    RoundedRectangle(cornerRadius: 8, style: .continuous)
                        .fill(Color(nsColor: .textBackgroundColor))
                        .overlay(
                            RoundedRectangle(cornerRadius: 8, style: .continuous)
                                .stroke(Color(nsColor: .separatorColor), lineWidth: 1)
                        )
                )
                .frame(maxWidth: 340)

                Button(L10n.text("inspector.session.apply", fallback: "Apply Session")) {
                    viewModel.refreshRuns(preserveSelection: false)
                }
                .controlSize(.regular)

                Spacer()

                Button {
                    viewModel.openBrowseGrantsHandler?()
                } label: {
                    Label(
                        L10n.text("inspector.browse.manage", fallback: "Manage Browse Grants…"),
                        systemImage: "globe.badge.chevron.backward"
                    )
                }
                .controlSize(.regular)

                Button {
                    viewModel.openClassicInspectorHandler?()
                } label: {
                    Label(
                        L10n.text("records.runs.classic_controls", fallback: "Advanced Controls…"),
                        systemImage: "slider.horizontal.3"
                    )
                }
                .controlSize(.regular)
            }
            .padding(.horizontal, 18)
            .padding(.vertical, 10)

            Divider()

            HSplitView {
                runsListColumn
                    .frame(minWidth: 320, idealWidth: 380, maxWidth: 480)
                runDetailColumn
                    .frame(minWidth: 520, maxWidth: .infinity, maxHeight: .infinity)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private var runsListColumn: some View {
        VStack(spacing: 0) {
            if let error = viewModel.runsError {
                inlineErrorBanner(error).padding(12)
            }
            if viewModel.runs.isEmpty && !viewModel.runsLoading {
                VStack(spacing: 10) {
                    Spacer()
                    Image(systemName: "clock.arrow.circlepath")
                        .font(.system(size: 32, weight: .light))
                        .foregroundColor(.secondary.opacity(0.7))
                    Text(L10n.text("history.empty", fallback: "No runs found"))
                        .font(.system(size: 13, weight: .medium))
                        .foregroundColor(.secondary)
                    Spacer()
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    LazyVStack(spacing: 8) {
                        ForEach(viewModel.runs, id: \.run_id) { run in
                            let selected = viewModel.selectedRunID == run.run_id
                            let statusColor = RecordsViewModel.statusColor(run.status)
                            VStack(alignment: .leading, spacing: 6) {
                                HStack {
                                    Text(run.provider.isEmpty ? "agent" : run.provider)
                                        .font(.system(size: 11, weight: .semibold, design: .monospaced))
                                        .foregroundColor(Color(red: 0.30, green: 0.35, blue: 0.80))
                                        .padding(.horizontal, 6)
                                        .padding(.vertical, 2)
                                        .background(Capsule().fill(Color(red: 0.30, green: 0.35, blue: 0.80).opacity(0.12)))
                                    if !run.model.isEmpty {
                                        Text(run.model)
                                            .font(.system(size: 11.5, weight: .medium))
                                            .lineLimit(1)
                                    }
                                    Spacer()
                                    StatusPill(label: RecordsViewModel.statusLabel(run.status), color: statusColor)
                                }
                                Text(run.run_id)
                                    .font(.system(size: 11, design: .monospaced))
                                    .foregroundColor(.secondary)
                                    .lineLimit(1)
                                HStack {
                                    Text(run.session_id)
                                        .font(.system(size: 10, design: .monospaced))
                                        .foregroundColor(.secondary.opacity(0.85))
                                        .lineLimit(1)
                                    Spacer()
                                    Text(L10n.date(run.created_at))
                                        .font(.system(size: 10))
                                        .foregroundColor(.secondary)
                                        .monospacedDigit()
                                }
                            }
                            .padding(11)
                            .background(
                                RoundedRectangle(cornerRadius: 10, style: .continuous)
                                    .fill(selected ? Color.accentColor.opacity(0.11) : Color(nsColor: .controlBackgroundColor))
                                    .overlay(
                                        RoundedRectangle(cornerRadius: 10, style: .continuous)
                                            .stroke(selected ? Color.accentColor.opacity(0.6) : Color(nsColor: .separatorColor).opacity(0.6), lineWidth: selected ? 1.2 : 0.8)
                                    )
                            )
                            .contentShape(Rectangle())
                            .onTapGesture {
                                viewModel.selectRun(run.run_id)
                            }
                        }

                        if viewModel.runsHasMore {
                            Button(L10n.text("inspector.runs.more", fallback: "Load More Runs")) {
                                viewModel.loadMoreRuns()
                            }
                            .buttonStyle(.bordered)
                            .disabled(viewModel.runsLoading)
                        }
                    }
                    .padding(12)
                }
            }
        }
        .background(Color(nsColor: .underPageBackgroundColor).opacity(0.45))
    }

    private var runDetailColumn: some View {
        Group {
            if viewModel.runDetailLoading && viewModel.selectedRunDetail == nil {
                ProgressView()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let error = viewModel.runDetailError {
                inlineErrorBanner(error).padding(20)
            } else if let page = viewModel.selectedRunDetail {
                ScrollView {
                    VStack(alignment: .leading, spacing: 14) {
                        VStack(alignment: .leading, spacing: 10) {
                            HStack {
                                Text(page.run.run_id)
                                    .font(.system(size: 15, weight: .bold, design: .monospaced))
                                    .textSelection(.enabled)
                                StatusPill(
                                    label: RecordsViewModel.statusLabel(page.run.status),
                                    color: RecordsViewModel.statusColor(page.run.status)
                                )
                                Spacer()
                            }
                            LazyVGrid(
                                columns: [
                                    GridItem(.flexible(), alignment: .leading),
                                    GridItem(.flexible(), alignment: .leading),
                                    GridItem(.flexible(), alignment: .leading)
                                ],
                                spacing: 10
                            ) {
                                MetadataField(label: "Provider", value: page.run.provider)
                                MetadataField(label: "Model", value: page.run.model)
                                MetadataField(label: "Autonomy", value: page.run.autonomy)
                                MetadataField(label: "Session", value: page.run.session_id, monospaced: true)
                                MetadataField(label: "Project", value: page.run.project_id, monospaced: true)
                                MetadataField(label: "Created", value: L10n.date(page.run.created_at))
                            }
                        }
                        .padding(16)
                        .background(
                            RoundedRectangle(cornerRadius: 12, style: .continuous)
                                .fill(Color(nsColor: .controlBackgroundColor))
                                .overlay(
                                    RoundedRectangle(cornerRadius: 12, style: .continuous)
                                        .stroke(Color(nsColor: .separatorColor).opacity(0.65), lineWidth: 1)
                                )
                        )

                        Picker("", selection: $runSubTab) {
                            Text(L10n.text("inspector.tab.conversation", fallback: "Summary")).tag(0)
                            Text(L10n.format("records.runs.events_tab", fallback: "Events (%d)", page.events.count)).tag(1)
                            Text(L10n.format("records.runs.artifacts_tab", fallback: "Artifacts (%d)", page.artifacts.count)).tag(2)
                        }
                        .pickerStyle(.segmented)
                        .labelsHidden()
                        .frame(maxWidth: 420)

                        if runSubTab == 0 {
                            CodeSectionCard(
                                title: L10n.text("records.runs.task", fallback: "Request / Task"),
                                symbol: "text.bubble",
                                content: page.run.task ?? "",
                                truncated: page.run.task_truncated == true,
                                accent: Color(red: 0.25, green: 0.45, blue: 0.88)
                            )
                            CodeSectionCard(
                                title: L10n.text("records.runs.output", fallback: "Final Output"),
                                symbol: "doc.plaintext",
                                content: (page.run.output?.isEmpty == false) ? page.run.output! : "(no output persisted)",
                                truncated: page.run.output_truncated == true,
                                accent: Color(red: 0.12, green: 0.62, blue: 0.45)
                            )
                        } else if runSubTab == 1 {
                            let eventsText = page.events.isEmpty
                                ? L10n.text("records.runs.no_events", fallback: "No events recorded.")
                                : page.events.map { "#\($0.seq) [\($0.kind)] \(L10n.date($0.at))\n\($0.payload)" }.joined(separator: "\n\n")
                            CodeSectionCard(
                                title: L10n.text("inspector.tab.activity", fallback: "Activity"),
                                symbol: "list.bullet.rectangle",
                                content: eventsText,
                                truncated: page.has_more,
                                accent: Color(red: 0.56, green: 0.34, blue: 0.88)
                            )
                        } else {
                            let artifactsText = page.artifacts.isEmpty
                                ? L10n.text("records.runs.no_artifacts", fallback: "No artifacts recorded.")
                                : page.artifacts.map { "\($0.artifact_id) · \($0.kind) · \($0.size_bytes) B · \($0.digest)" }.joined(separator: "\n")
                            CodeSectionCard(
                                title: L10n.text("inspector.tab.artifacts", fallback: "Artifacts"),
                                symbol: "shippingbox",
                                content: artifactsText,
                                truncated: page.artifacts_truncated,
                                accent: Color(red: 0.85, green: 0.48, blue: 0.12)
                            )
                        }
                    }
                    .padding(16)
                }
            } else {
                VStack(spacing: 10) {
                    Image(systemName: "clock.arrow.circlepath")
                        .font(.system(size: 34, weight: .light))
                        .foregroundColor(.secondary.opacity(0.65))
                    Text(L10n.text("history.select", fallback: "Select a run to view details."))
                        .font(.system(size: 13))
                        .foregroundColor(.secondary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
    }
}

// MARK: - Shared Polished UI Components

private struct MetricCard: View {
    let title: String
    let value: String
    let subtitle: String
    let symbol: String
    let accent: Color

    var body: some View {
        HStack(spacing: 11) {
            ZStack {
                RoundedRectangle(cornerRadius: 9, style: .continuous)
                    .fill(accent.opacity(0.13))
                    .frame(width: 34, height: 34)
                Image(systemName: symbol)
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundColor(accent)
            }
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(.system(size: 10.5, weight: .medium))
                    .foregroundColor(.secondary)
                    .lineLimit(1)
                Text(value)
                    .font(.system(size: 17, weight: .bold))
                    .monospacedDigit()
                    .lineLimit(1)
                Text(subtitle)
                    .font(.system(size: 10))
                    .foregroundColor(.secondary)
                    .lineLimit(1)
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity)
        .background(
            RoundedRectangle(cornerRadius: 11, style: .continuous)
                .fill(Color(nsColor: .controlBackgroundColor))
                .overlay(
                    RoundedRectangle(cornerRadius: 11, style: .continuous)
                        .stroke(Color(nsColor: .separatorColor).opacity(0.6), lineWidth: 0.8)
                )
        )
    }
}

private struct StatusPill: View {
    let label: String
    let color: Color

    var body: some View {
        HStack(spacing: 4) {
            Circle()
                .fill(color)
                .frame(width: 6, height: 6)
            Text(label)
                .font(.system(size: 10.5, weight: .semibold))
                .foregroundColor(color)
        }
        .padding(.horizontal, 7)
        .padding(.vertical, 2.5)
        .background(
            Capsule()
                .fill(color.opacity(0.13))
        )
    }
}

private struct MetadataField: View {
    let label: String
    let value: String
    var monospaced: Bool = false

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label)
                .font(.system(size: 10, weight: .medium))
                .foregroundColor(.secondary)
            Text(value.isEmpty ? "—" : value)
                .font(monospaced ? .system(size: 11.5, design: .monospaced) : .system(size: 11.5))
                .foregroundColor(.primary)
                .lineLimit(1)
                .textSelection(.enabled)
        }
    }
}

private struct CodeSectionCard: View {
    let title: String
    let symbol: String
    let content: String
    let truncated: Bool
    let accent: Color

    @State private var expanded: Bool = true
    @State private var wrapLines: Bool = true
    @State private var copied: Bool = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 8) {
                Button {
                    withAnimation(.easeInOut(duration: 0.15)) {
                        expanded.toggle()
                    }
                } label: {
                    HStack(spacing: 6) {
                        Image(systemName: expanded ? "chevron.down" : "chevron.right")
                            .font(.system(size: 10, weight: .semibold))
                            .foregroundColor(.secondary)
                            .frame(width: 12)
                        Image(systemName: symbol)
                            .font(.system(size: 12, weight: .semibold))
                            .foregroundColor(accent)
                        Text(title)
                            .font(.system(size: 12.5, weight: .semibold))
                            .foregroundColor(.primary)
                    }
                }
                .buttonStyle(.plain)

                if truncated {
                    Text(L10n.text("records.truncated_badge", fallback: "Truncated"))
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundColor(.orange)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(Capsule().fill(Color.orange.opacity(0.15)))
                }

                Spacer()

                Text("\(content.utf8.count) B")
                    .font(.system(size: 10, design: .monospaced))
                    .foregroundColor(.secondary)

                Button {
                    wrapLines.toggle()
                } label: {
                    Image(systemName: wrapLines ? "text.alignleft" : "arrow.left.and.right.text.vertical")
                        .font(.system(size: 11))
                        .foregroundColor(.secondary)
                }
                .buttonStyle(.borderless)
                .help(L10n.text("records.toggle_wrap", fallback: "Toggle line wrap"))

                Button {
                    RecordsViewModel.copyToPasteboard(content)
                    copied = true
                    DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { copied = false }
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: copied ? "checkmark" : "doc.on.doc")
                            .font(.system(size: 10.5))
                        Text(copied ? L10n.text("records.copied", fallback: "Copied") : L10n.text("records.copy", fallback: "Copy"))
                            .font(.system(size: 11, weight: .medium))
                    }
                }
                .controlSize(.mini)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)

            if expanded {
                Divider()
                Group {
                    if wrapLines {
                        Text(content)
                            .font(.system(size: 11.5, design: .monospaced))
                            .foregroundColor(.primary)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .textSelection(.enabled)
                            .padding(12)
                    } else {
                        ScrollView(.horizontal, showsIndicators: true) {
                            Text(content)
                                .font(.system(size: 11.5, design: .monospaced))
                                .foregroundColor(.primary)
                                .fixedSize(horizontal: true, vertical: false)
                                .textSelection(.enabled)
                                .padding(12)
                        }
                    }
                }
                .background(Color(nsColor: .textBackgroundColor))
            }
        }
        .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
        .background(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .fill(Color(nsColor: .controlBackgroundColor))
                .overlay(
                    RoundedRectangle(cornerRadius: 12, style: .continuous)
                        .stroke(Color(nsColor: .separatorColor).opacity(0.65), lineWidth: 1)
                )
        )
    }
}

private func inlineErrorBanner(_ message: String) -> some View {
    HStack(alignment: .top, spacing: 8) {
        Image(systemName: "exclamationmark.triangle.fill")
            .foregroundColor(.red)
            .font(.system(size: 13))
        Text(message)
            .font(.system(size: 11.5))
            .foregroundColor(.primary)
            .textSelection(.enabled)
        Spacer(minLength: 0)
    }
    .padding(10)
    .background(
        RoundedRectangle(cornerRadius: 8, style: .continuous)
            .fill(Color.red.opacity(0.09))
            .overlay(
                RoundedRectangle(cornerRadius: 8, style: .continuous)
                    .stroke(Color.red.opacity(0.3), lineWidth: 1)
            )
    )
}
