import CodeBridgeIPC
import SwiftUI

struct RecordsRootView: View {
    @ObservedObject var viewModel: RecordsViewModel
    var includeMessagingSection: Bool = true
    var bindRefreshShortcut: Bool = true
    var includeWindowBackdrop: Bool = true

    var body: some View {
        let split = HSplitView {
            RecordsSidebarView(
                viewModel: viewModel,
                includeMessagingSection: includeMessagingSection,
                bindRefreshShortcut: bindRefreshShortcut
            )
                .frame(minWidth: 204, idealWidth: 236, maxWidth: 300)

            Group {
                switch viewModel.sidebarSelection {
                case .dotMessages:
                    DotMessagesPane(viewModel: viewModel.dotViewModel)
                case .allCalls, .session:
                    AgentTranscriptPane(viewModel: viewModel)
                case .run:
                    HistoricalRunTranscriptPane(viewModel: viewModel)
                }
            }
            .frame(minWidth: 420, maxWidth: .infinity, maxHeight: .infinity)
            .clipped()
        }
        if includeWindowBackdrop {
            split.background(CBWindowBackdrop())
        } else {
            split
        }
    }
}

// MARK: - Left Sidebar (Sessions & Historical Runs)

private struct RecordsSidebarView: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @ObservedObject var viewModel: RecordsViewModel
    var includeMessagingSection: Bool = true
    var bindRefreshShortcut: Bool = true
    @State private var showTimeSessions = false
    @State private var pendingDeleteSession: AgentSessionGroup?
    @State private var pendingDeleteRun: RuntimeRun?
    @State private var confirmClearAllRuns = false

    var body: some View {
        VStack(spacing: 0) {
            sidebarHeader
            Divider()

            ScrollView {
                LazyVStack(alignment: .leading, spacing: 16) {
                    if includeMessagingSection {
                        MessagingSidebarSection(viewModel: viewModel, dotViewModel: viewModel.dotViewModel)
                    }
                    if viewModel.availableHostFilters.count > 1 || !viewModel.selectedHostFilter.isEmpty {
                        hostsSidebarSection
                    }
                    connectedAppsSidebarSection
                    sessionsSection
                    historicalRunsSection
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 12)
            }

            Divider()
            sidebarFooter
        }
        .background(CBPaneUnderlay())
        .alert(
            L10n.text("records.delete_session.confirm_title", fallback: "Delete Session Logs?"),
            isPresented: Binding(
                get: { pendingDeleteSession != nil },
                set: { if !$0 { pendingDeleteSession = nil } }
            ),
            presenting: pendingDeleteSession
        ) { session in
            Button(L10n.text("common.cancel", fallback: "Cancel"), role: .cancel) {
                pendingDeleteSession = nil
            }
            Button(L10n.text("records.delete.confirm_btn", fallback: "Delete"), role: .destructive) {
                let target = session
                pendingDeleteSession = nil
                viewModel.deleteSessionLogs(target)
            }
        } message: { session in
            Text(
                L10n.format(
                    "records.delete_session.confirm_message",
                    fallback: "Permanently delete %d tool call log(s) in \"%@\" (%@)? This cannot be undone.",
                    session.calls.count,
                    session.title,
                    session.callerDisplay.label
                )
            )
        }
        .alert(
            L10n.text("records.runs.delete_confirm_title", fallback: "Delete Agent Run?"),
            isPresented: Binding(
                get: { pendingDeleteRun != nil },
                set: { if !$0 { pendingDeleteRun = nil } }
            ),
            presenting: pendingDeleteRun
        ) { run in
            Button(L10n.text("common.cancel", fallback: "Cancel"), role: .cancel) {
                pendingDeleteRun = nil
            }
            Button(L10n.text("records.delete.confirm_btn", fallback: "Delete"), role: .destructive) {
                let runID = run.run_id
                pendingDeleteRun = nil
                viewModel.deleteRun(runID)
            }
        } message: { run in
            let runTitle = run.model.isEmpty ? (run.provider.isEmpty ? run.run_id : run.provider) : "\(run.provider) · \(run.model)"
            Text(
                L10n.format(
                    "records.runs.delete_confirm_message",
                    fallback: "Permanently delete run \"%@\" (%@) along with its events and artifacts? This cannot be undone.",
                    runTitle,
                    run.run_id
                )
            )
        }
        .alert(
            L10n.text("records.runs.clear_all_title", fallback: "Clear Finished Agent Runs?"),
            isPresented: $confirmClearAllRuns
        ) {
            Button(L10n.text("common.cancel", fallback: "Cancel"), role: .cancel) {}
            Button(L10n.text("records.delete.confirm_btn", fallback: "Delete"), role: .destructive) {
                viewModel.clearAllRuns()
            }
        } message: {
            Text(
                L10n.format(
                    "records.runs.clear_all_message",
                    fallback: "Permanently delete all %d finished agent run(s) and their events/artifacts? Active queued or running jobs will be kept.",
                    viewModel.deletableRunsCount
                )
            )
        }
    }

    private var sidebarHeader: some View {
        HStack(spacing: 6) {
            Image(systemName: "text.alignleft")
                .font(.system(size: 13, weight: .semibold))
                .foregroundColor(.primary)
            Text(L10n.text("records.sidebar.title", fallback: "Session Logs"))
                .font(.system(size: 13, weight: .semibold))
                .lineLimit(1)
                .minimumScaleFactor(0.9)

            Spacer(minLength: 4)

            SidebarRefreshButton(
                viewModel: viewModel,
                dotViewModel: viewModel.dotViewModel,
                bindRefreshShortcut: bindRefreshShortcut
            )
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 11)
    }

    private var hostsSidebarSection: some View {
        let hostOptions = viewModel.availableHostFilters
        let isAllHosts = viewModel.selectedHostFilter.isEmpty

        return VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text(L10n.text("records.sidebar.hosts", fallback: "Hosts"))
                    .font(.system(size: 10.5, weight: .semibold))
                    .foregroundColor(.secondary)
                Spacer()
                Text("\(hostOptions.count)")
                    .font(.system(size: 10, design: .monospaced))
                    .foregroundColor(.secondary)
            }
            .padding(.horizontal, 8)
            .padding(.bottom, 2)

            sidebarRow(
                selected: isAllHosts && viewModel.sidebarSelection != .dotMessages,
                action: {
                    CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                        viewModel.applyHostFilter("")
                    }
                }
            ) {
                HStack(spacing: 8) {
                    Image(systemName: "point.3.connected.trianglepath.dotted")
                        .font(.system(size: 11.5, weight: .medium))
                        .foregroundColor(isAllHosts ? .accentColor : .secondary)
                        .frame(width: 18)
                    Text(L10n.text("records.sidebar.all_hosts", fallback: "All Hosts"))
                        .font(.system(size: 12, weight: isAllHosts ? .semibold : .medium))
                        .lineLimit(1)
                    Spacer(minLength: 4)
                    Text("\(viewModel.calls.count)")
                        .font(.system(size: 10.5, design: .monospaced))
                        .foregroundColor(.secondary)
                }
            }

            ForEach(hostOptions) { host in
                let isSelected = !isAllHosts && viewModel.selectedHostFilter.caseInsensitiveCompare(host.hostID) == .orderedSame
                sidebarRow(
                    selected: isSelected,
                    action: {
                        CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                            viewModel.applyHostFilter(host.hostID)
                        }
                    }
                ) {
                    HStack(spacing: 8) {
                        ZStack(alignment: .bottomTrailing) {
                            Image(systemName: host.isLocal ? "laptopcomputer" : "server.rack")
                                .font(.system(size: 11.5, weight: isSelected ? .semibold : .medium))
                                .foregroundColor(host.isLocal ? CBColor.info : CBColor.purple)
                                .frame(width: 18, height: 18)
                            Circle()
                                .fill(host.online ? CBColor.positive : Color.secondary.opacity(0.45))
                                .frame(width: 6, height: 6)
                                .overlay(Circle().stroke(CBColor.underlay, lineWidth: 1))
                        }
                        VStack(alignment: .leading, spacing: 1) {
                            Text(host.displayName)
                                .font(.system(size: 12, weight: isSelected ? .semibold : .medium))
                                .foregroundColor(.primary)
                                .lineLimit(1)
                            if let note = host.note, !note.isEmpty {
                                Text(note)
                                    .font(.system(size: 10))
                                    .foregroundColor(.secondary)
                                    .lineLimit(1)
                            } else {
                                Text(host.hostID)
                                    .font(.system(size: 9.5, design: .monospaced))
                                    .foregroundColor(.secondary)
                                    .lineLimit(1)
                            }
                        }
                        Spacer(minLength: 4)
                        if host.count > 0 {
                            Text("\(host.count)")
                                .font(.system(size: 10.5, design: .monospaced))
                                .foregroundColor(.secondary)
                        }
                    }
                }
            }
        }
    }

    private var connectedAppsSidebarSection: some View {
        let connectedOptions = viewModel.connectedAppFilterOptions
        let otherOptions = viewModel.otherAppFilterOptions
        let activeAppID = viewModel.activeAppFilterOption?.id
        let isViewingAllApps = viewModel.sidebarSelection == .allCalls && viewModel.selectedAppFilterKey.isEmpty

        return VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text(L10n.text("records.sidebar.connected_apps", fallback: "Connected Apps"))
                    .font(.system(size: 10.5, weight: .semibold))
                    .foregroundColor(.secondary)
                Spacer()
                if viewModel.stats.total_count > 0 {
                    Text("\(viewModel.stats.total_count)")
                        .font(.system(size: 10, design: .monospaced))
                        .foregroundColor(.secondary)
                }
            }
            .padding(.horizontal, 8)
            .padding(.bottom, 2)

            // All Connected Apps combined stream
            sidebarRow(
                selected: isViewingAllApps,
                action: { viewModel.selectSidebarAllApps() }
            ) {
                HStack(spacing: 8) {
                    Image(systemName: "waveform.path")
                        .font(.system(size: 11.5, weight: .medium))
                        .foregroundColor(isViewingAllApps ? .accentColor : .secondary)
                        .frame(width: 18)
                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: 6) {
                            Text(L10n.text("records.sidebar.all_apps", fallback: "All Apps"))
                                .font(.system(size: 12, weight: isViewingAllApps ? .semibold : .medium))
                                .lineLimit(1)
                            Spacer(minLength: 4)
                            if (viewModel.stats.error_count + viewModel.stats.denied_count) > 0 {
                                Circle()
                                    .fill(RecordsViewModel.statusColor("error"))
                                    .frame(width: 6, height: 6)
                            }
                            Text("\(viewModel.calls.count)")
                                .font(.system(size: 10.5, design: .monospaced))
                                .foregroundColor(.secondary)
                        }
                        if let synced = viewModel.callsServerTime {
                            Text(RecordsViewModel.shortTime(synced))
                                .font(.system(size: 10))
                                .foregroundColor(.secondary)
                                .monospacedDigit()
                        }
                    }
                }
            }

            ForEach(connectedOptions) { option in
                let isSelected = (viewModel.sidebarSelection == .allCalls || isViewingSessionForApp(option, activeAppID: activeAppID))
                    && activeAppID == option.id
                ConnectedAppSidebarRow(
                    option: option,
                    selected: isSelected,
                    onSelect: {
                        CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                            viewModel.applyConnectedAppFilter(option.id)
                        }
                    },
                    onEditNote: (option.connectedAppID != nil && viewModel.onEditConnectedAppNote != nil)
                        ? {
                            if let appID = option.connectedAppID {
                                viewModel.onEditConnectedAppNote?(appID)
                            }
                        }
                        : nil
                )
            }

            if !otherOptions.isEmpty {
                Text(L10n.text("records.sidebar.other_sources", fallback: "Other Sources"))
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundColor(.secondary.opacity(0.85))
                    .padding(.horizontal, 8)
                    .padding(.top, 8)
                    .padding(.bottom, 1)

                ForEach(otherOptions) { option in
                    let isSelected = viewModel.sidebarSelection == .allCalls
                        && activeAppID == option.id
                    ConnectedAppSidebarRow(
                        option: option,
                        selected: isSelected,
                        onSelect: {
                            withAnimation(.easeOut(duration: 0.14)) {
                                viewModel.applyConnectedAppFilter(option.id)
                            }
                        },
                        onEditNote: nil
                    )
                }
            }
        }
    }

    private func isViewingSessionForApp(_ option: AppFilterOption, activeAppID: String?) -> Bool {
        if case .session = viewModel.sidebarSelection {
            return activeAppID == option.id
        }
        return false
    }

    private var sessionsSection: some View {
        let filtered = viewModel.filteredSessions
        return VStack(alignment: .leading, spacing: 4) {
            Button {
                CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                    showTimeSessions.toggle()
                }
            } label: {
                HStack(spacing: 5) {
                    Image(systemName: showTimeSessions ? "chevron.down" : "chevron.right")
                        .font(.system(size: 9, weight: .semibold))
                        .foregroundColor(.secondary)
                        .frame(width: 10)
                    Text(L10n.text("records.sidebar.time_sessions", fallback: "Sessions by Time"))
                        .font(.system(size: 10.5, weight: .semibold))
                        .foregroundColor(.secondary)
                    Spacer()
                    Text("\(filtered.count)")
                        .font(.system(size: 10, design: .monospaced))
                        .foregroundColor(.secondary)
                }
                .padding(.horizontal, 8)
                .padding(.vertical, 3)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if showTimeSessions {
                if filtered.isEmpty {
                    Text(L10n.text("records.filter.no_sessions_for_app", fallback: "No sessions for this app"))
                        .font(.system(size: 11))
                        .foregroundColor(.secondary.opacity(0.85))
                        .padding(.horizontal, 8)
                        .padding(.vertical, 4)
                } else {
                    let hasMultiHosts = viewModel.availableHostFilters.count > 1
                    LazyVStack(alignment: .leading, spacing: 4) {
                        ForEach(filtered) { session in
                            let isSelected = viewModel.sidebarSelection == .session(session.id)
                            let isLocal = viewModel.isLocalHost(session.hostID)
                            AgentSessionSidebarRow(
                                session: session,
                                hostLabel: (hasMultiHosts || (session.hostID?.isEmpty == false && !isLocal))
                                    ? viewModel.hostDisplayLabel(for: session.hostID)
                                    : nil,
                                hostIsLocal: isLocal,
                                selected: isSelected,
                                disabled: viewModel.deletingCalls,
                                onSelect: { viewModel.selectSidebar(.session(session.id)) },
                                onRequestDelete: { pendingDeleteSession = session }
                            )
                        }
                    }
                }
            }
        }
    }

    private var historicalRunsSection: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 8) {
                Text(L10n.text("records.tab.runs", fallback: "Agent Runs"))
                    .font(.system(size: 10.5, weight: .semibold))
                    .foregroundColor(.secondary)
                if !viewModel.runs.isEmpty {
                    Text("\(viewModel.runs.count)")
                        .font(.system(size: 10, design: .monospaced))
                        .foregroundColor(.secondary.opacity(0.85))
                }
                Spacer()
                if viewModel.deletingRuns {
                    ProgressView()
                        .controlSize(.small)
                        .scaleEffect(0.65)
                        .frame(width: 12, height: 12)
                } else if viewModel.deletableRunsCount > 0 {
                    Button {
                        confirmClearAllRuns = true
                    } label: {
                        Image(systemName: "trash")
                            .font(.system(size: 10.5))
                            .foregroundColor(.secondary)
                            .frame(width: 24, height: 24)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .help(L10n.text("records.runs.clear_all_help", fallback: "Clear all finished agent runs"))
                    .accessibilityLabel(L10n.text("records.runs.clear_all_help", fallback: "Clear all finished agent runs"))
                }
                Button {
                    viewModel.refreshRuns(preserveSelection: true)
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 10.5))
                        .foregroundColor(.secondary)
                        .frame(width: 24, height: 24)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(L10n.text("common.refresh", fallback: "Refresh"))
                .accessibilityLabel(L10n.text("common.refresh", fallback: "Refresh"))
            }
            .padding(.horizontal, 8)
            .padding(.bottom, 2)

            if let runsErr = viewModel.runsError, !runsErr.isEmpty {
                Text(runsErr)
                    .font(.system(size: 10.5))
                    .foregroundColor(RecordsViewModel.statusColor("error"))
                    .lineLimit(2)
                    .padding(.horizontal, 8)
                    .padding(.bottom, 2)
            }

            if viewModel.runs.isEmpty {
                Text(L10n.text("history.empty", fallback: "No runs found"))
                    .font(.system(size: 11))
                    .foregroundColor(.secondary.opacity(0.8))
                    .padding(.horizontal, 8)
                    .padding(.vertical, 4)
            } else {
                ForEach(viewModel.runs, id: \.run_id) { run in
                    let isSelected = viewModel.sidebarSelection == .run(run.run_id)
                    HistoricalRunSidebarRow(
                        run: run,
                        selected: isSelected,
                        deleting: viewModel.deletingRuns,
                        onSelect: { viewModel.selectSidebar(.run(run.run_id)) },
                        onRequestDelete: { pendingDeleteRun = run }
                    )
                }
                if viewModel.runsHasMore {
                    Button(L10n.text("inspector.runs.more", fallback: "Load More Runs")) {
                        viewModel.loadMoreRuns()
                    }
                    .buttonStyle(.borderless)
                    .font(.system(size: 11))
                    .foregroundColor(.accentColor)
                    .padding(.horizontal, 8)
                    .padding(.top, 2)
                }
            }
        }
    }

    private var sidebarFooter: some View {
        VStack(alignment: .leading, spacing: 2) {
            Button {
                viewModel.openBrowseGrantsHandler?()
            } label: {
                HStack(spacing: 7) {
                    Image(systemName: "globe")
                        .font(.system(size: 11))
                        .foregroundColor(.secondary)
                        .frame(width: 14)
                    Text(L10n.text("inspector.browse.manage", fallback: "Manage Browse Grants…"))
                        .font(.system(size: 11.5))
                        .foregroundColor(.secondary)
                    Spacer()
                }
                .padding(.horizontal, 8)
                .padding(.vertical, 5)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            Button {
                viewModel.openClassicInspectorHandler?()
            } label: {
                HStack(spacing: 7) {
                    Image(systemName: "slider.horizontal.3")
                        .font(.system(size: 11))
                        .foregroundColor(.secondary)
                        .frame(width: 14)
                    Text(L10n.text("records.runs.classic_controls", fallback: "Advanced Controls…"))
                        .font(.system(size: 11.5))
                        .foregroundColor(.secondary)
                    Spacer()
                }
                .padding(.horizontal, 8)
                .padding(.vertical, 5)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 8)
    }

    private func sidebarRow<Content: View>(
        selected: Bool,
        action: @escaping () -> Void,
        @ViewBuilder content: () -> Content
    ) -> some View {
        Button(action: action) {
            content()
                .padding(.horizontal, 8)
                .padding(.vertical, 7)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .fill(selected ? Color.accentColor.opacity(0.14) : Color.clear)
                )
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

private struct ConnectedAppSidebarRow: View {
    let option: AppFilterOption
    let selected: Bool
    let onSelect: () -> Void
    let onEditNote: (() -> Void)?

    @State private var isHovering = false

    var body: some View {
        HStack(alignment: .center, spacing: 6) {
            Button(action: onSelect) {
                HStack(alignment: .center, spacing: 8) {
                    ZStack(alignment: .bottomTrailing) {
                        Image(systemName: option.info.symbolName)
                            .font(.system(size: 12, weight: selected ? .semibold : .medium))
                            .foregroundColor(selected ? option.info.tintColor : option.info.tintColor.opacity(0.9))
                            .frame(width: 18, height: 18)
                        if option.isConnectedApp {
                            Circle()
                                .fill(
                                    option.isLiveApp
                                        ? CBColor.positive
                                        : (option.isStandbyApp ? CBColor.info : Color.secondary.opacity(0.5))
                                )
                                .frame(width: 6, height: 6)
                                .overlay(Circle().stroke(CBColor.underlay, lineWidth: 1))
                                .offset(x: 2, y: 1)
                        }
                    }

                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: 5) {
                            Text(option.displayName)
                                .font(.system(size: 12, weight: selected ? .semibold : .medium))
                                .foregroundColor(.primary)
                                .lineLimit(1)
                            Spacer(minLength: 4)
                            if option.count > 0 {
                                Text("\(option.count)")
                                    .font(.system(size: 10, design: .monospaced))
                                    .foregroundColor(selected ? option.info.tintColor : .secondary)
                            }
                        }

                        if let note = option.accountNote, !note.isEmpty {
                            HStack(spacing: 3.5) {
                                Image(systemName: "tag.fill")
                                    .font(.system(size: 8))
                                Text(note)
                                    .font(.system(size: 10, weight: .medium))
                                    .lineLimit(1)
                            }
                            .foregroundColor(option.info.tintColor.opacity(0.92))
                        } else if option.isConnectedApp {
                            Text(
                                option.isLiveApp
                                    ? L10n.text("desktop.hub.embedded.state_live", fallback: "Live")
                                    : (option.isStandbyApp
                                        ? L10n.text("desktop.hub.embedded.state_standby", fallback: "Connected · Standby")
                                        : L10n.text("desktop.hub.embedded.state_registered", fallback: "Registered · Pending Auth"))
                            )
                            .font(.system(size: 9.5))
                            .foregroundColor(.secondary)
                            .lineLimit(1)
                        }
                    }
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 6.5)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            RoundedRectangle(cornerRadius: 7, style: .continuous)
                .fill(
                    selected
                        ? option.info.tintColor.opacity(0.14)
                        : (isHovering ? Color.primary.opacity(0.045) : Color.clear)
                )
        )
        .overlay(
            RoundedRectangle(cornerRadius: 7, style: .continuous)
                .strokeBorder(selected ? option.info.tintColor.opacity(0.28) : Color.clear, lineWidth: 0.75)
        )
        .overlay(alignment: .trailing) {
            if let onEditNote {
                Button(action: onEditNote) {
                    Image(systemName: "tag")
                        .font(.system(size: 10))
                        .foregroundColor(.secondary)
                        .frame(width: 22, height: 22)
                        .background(Circle().fill(.thinMaterial))
                        .overlay(Circle().strokeBorder(Color.primary.opacity(0.12), lineWidth: 0.75))
                        .contentShape(Circle())
                }
                .buttonStyle(.plain)
                .padding(.trailing, 6)
                .opacity(isHovering ? 1 : 0)
                .allowsHitTesting(isHovering)
                .help(L10n.text("desktop.connected_apps.note.edit_help", fallback: "Edit account note"))
                .accessibilityLabel(L10n.text("desktop.connected_apps.note.edit_help", fallback: "Edit account note"))
            }
        }
        .cbHover($isHovering)
        .contextMenu {
            if let onEditNote {
                Button(action: onEditNote) {
                    Label(L10n.text("desktop.connected_apps.note.edit_help", fallback: "Edit Account Note…"), systemImage: "tag")
                }
            }
        }
    }
}

private struct HistoricalRunSidebarRow: View {
    let run: RuntimeRun
    let selected: Bool
    let deleting: Bool
    let onSelect: () -> Void
    let onRequestDelete: () -> Void

    @State private var isHovering = false

    var body: some View {
        let isActive = RecordsViewModel.isRunActive(run.status)
        let title = run.model.isEmpty ? (run.provider.isEmpty ? run.run_id : run.provider) : "\(run.provider) · \(run.model)"
        HStack(alignment: .center, spacing: 6) {
            Button(action: onSelect) {
                HStack(alignment: .top, spacing: 8) {
                    Circle()
                        .fill(RecordsViewModel.statusColor(run.status))
                        .frame(width: 7, height: 7)
                        .padding(.top, 4)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(title)
                            .font(.system(size: 11.5, weight: selected ? .semibold : .medium))
                            .foregroundColor(.primary)
                            .lineLimit(1)
                        Text(L10n.date(run.created_at))
                            .font(.system(size: 10))
                            .foregroundColor(.secondary)
                            .lineLimit(1)
                    }
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 6.5)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            RoundedRectangle(cornerRadius: 7, style: .continuous)
                .fill(selected ? Color.accentColor.opacity(0.14) : (isHovering ? Color.primary.opacity(0.045) : Color.clear))
        )
        .overlay(alignment: .trailing) {
            if !isActive && !deleting {
                Button(role: .destructive, action: onRequestDelete) {
                    Image(systemName: "trash")
                        .font(.system(size: 10))
                        .foregroundColor(.secondary)
                        .frame(width: 22, height: 22)
                        .background(Circle().fill(.thinMaterial))
                        .overlay(Circle().strokeBorder(Color.primary.opacity(0.12), lineWidth: 0.75))
                        .contentShape(Circle())
                }
                .buttonStyle(.plain)
                .padding(.trailing, 6)
                .opacity(isHovering ? 1 : 0)
                .allowsHitTesting(isHovering)
                .help(L10n.text("records.runs.delete_btn_help", fallback: "Delete this run"))
                .accessibilityLabel(L10n.text("records.runs.delete_btn_help", fallback: "Delete this run"))
            }
        }
        .cbHover($isHovering)
        .contextMenu {
            if !isActive {
                Button(role: .destructive, action: onRequestDelete) {
                    Label(L10n.text("records.runs.delete_menu", fallback: "Delete Run…"), systemImage: "trash")
                }
                .disabled(deleting)
            }
        }
    }
}

private struct AgentSessionSidebarRow: View {
    let session: AgentSessionGroup
    let hostLabel: String?
    let hostIsLocal: Bool
    let selected: Bool
    let disabled: Bool
    let onSelect: () -> Void
    let onRequestDelete: () -> Void

    @State private var isHovering = false

    var body: some View {
        let caller = session.callerDisplay
        HStack(alignment: .top, spacing: 6) {
            Button(action: onSelect) {
                HStack(alignment: .top, spacing: 8) {
                    Image(systemName: caller.symbolName)
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundColor(selected ? .accentColor : caller.tintColor)
                        .frame(width: 16)
                        .padding(.top, 2)

                    VStack(alignment: .leading, spacing: 3) {
                        HStack(spacing: 5) {
                            Text(session.title)
                                .font(.system(size: 12, weight: selected ? .semibold : .medium))
                                .foregroundColor(.primary)
                                .lineLimit(1)
                            if session.title.lowercased() != caller.label.lowercased() {
                                Text(caller.label)
                                    .font(.system(size: 9.5, weight: .semibold))
                                    .foregroundColor(caller.tintColor)
                                    .padding(.horizontal, 5)
                                    .padding(.vertical, 1)
                                    .background(
                                        Capsule(style: .continuous)
                                            .fill(caller.tintColor.opacity(0.14))
                                    )
                                    .lineLimit(1)
                                    .fixedSize(horizontal: true, vertical: false)
                            }
                            if let hostLabel, !hostLabel.isEmpty {
                                HStack(spacing: 3) {
                                    Image(systemName: hostIsLocal ? "laptopcomputer" : "server.rack")
                                        .font(.system(size: 8.5, weight: .semibold))
                                    Text(hostLabel)
                                        .lineLimit(1)
                                }
                                .font(.system(size: 9.5, weight: .semibold))
                                .foregroundColor(hostIsLocal ? CBColor.info : CBColor.purple)
                                .padding(.horizontal, 5)
                                .padding(.vertical, 1)
                                .background(
                                    Capsule(style: .continuous)
                                        .fill((hostIsLocal ? CBColor.info : CBColor.purple).opacity(0.14))
                                )
                                .fixedSize(horizontal: true, vertical: false)
                            }
                            Spacer(minLength: 4)
                            if session.errorCount > 0 {
                                Text("\(session.errorCount)")
                                    .font(.system(size: 9.5, weight: .semibold, design: .monospaced))
                                    .foregroundColor(RecordsViewModel.statusColor("error"))
                                    .padding(.horizontal, 5)
                                    .padding(.vertical, 1)
                                    .background(Capsule().fill(RecordsViewModel.statusColor("error").opacity(0.14)))
                            }
                        }

                        HStack(spacing: 4) {
                            Text(RecordsViewModel.shortTimeRange(start: session.startedAt, end: session.endedAt))
                                .monospacedDigit()
                            Text("·")
                            Text(L10n.format("records.steps_count", fallback: "%d steps", session.calls.count))
                            Spacer(minLength: 4)
                            HStack(spacing: 3) {
                                if session.totalTokens > 0 {
                                    Text("~\(TokenFormat.tokens(session.totalTokens))")
                                        .foregroundColor(CBColor.info)
                                    Text("·")
                                        .foregroundColor(.secondary.opacity(0.6))
                                }
                                Text(RecordsViewModel.formatDuration(session.totalDurationMS))
                            }
                            .font(.system(size: 9.5, design: .monospaced))
                            .fixedSize(horizontal: true, vertical: false)
                        }
                        .font(.system(size: 10))
                        .foregroundColor(.secondary)
                        .lineLimit(1)
                    }
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 7)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            RoundedRectangle(cornerRadius: 7, style: .continuous)
                .fill(selected ? Color.accentColor.opacity(0.14) : (isHovering ? Color.primary.opacity(0.05) : Color.clear))
        )
        .overlay(alignment: .trailing) {
            if !disabled {
                Button(role: .destructive, action: onRequestDelete) {
                    Image(systemName: "trash")
                        .font(.system(size: 10))
                        .foregroundColor(.secondary)
                        .frame(width: 22, height: 22)
                        .background(Circle().fill(.thinMaterial))
                        .overlay(Circle().strokeBorder(Color.primary.opacity(0.12), lineWidth: 0.75))
                        .contentShape(Circle())
                }
                .buttonStyle(.plain)
                .padding(.trailing, 6)
                .opacity(isHovering ? 1 : 0)
                .allowsHitTesting(isHovering)
                .help(L10n.text("records.delete_session.menu", fallback: "Delete Session Logs…"))
                .accessibilityLabel(L10n.text("records.delete_session.menu", fallback: "Delete Session Logs…"))
            }
        }
        .cbHover($isHovering)
        .contextMenu {
            Button(role: .destructive, action: onRequestDelete) {
                Label(
                    L10n.text("records.delete_session.menu", fallback: "Delete Session Logs…"),
                    systemImage: "trash"
                )
            }
            .disabled(disabled)
        }
    }
}

// MARK: - Left Sidebar Messaging & Channels

private enum PendingChannelAction: Equatable {
    case delete(channel: String, messageCount: Int)
    case clear(channel: String, messageCount: Int)

    var channel: String {
        switch self {
        case .delete(let ch, _), .clear(let ch, _):
            return ch
        }
    }

    var messageCount: Int {
        switch self {
        case .delete(_, let count), .clear(_, let count):
            return count
        }
    }
}

private struct SidebarRefreshButton: View {
    @ObservedObject var viewModel: RecordsViewModel
    @ObservedObject var dotViewModel: DotMessagesViewModel
    var bindRefreshShortcut: Bool = true

    var body: some View {
        let button = Button {
            viewModel.refreshActiveTab()
        } label: {
            if viewModel.callsLoading || viewModel.runsLoading || dotViewModel.loading {
                ProgressView()
                    .controlSize(.small)
                    .scaleEffect(0.7)
                    .frame(width: 14, height: 14)
            } else {
                Image(systemName: "arrow.clockwise")
                    .font(.system(size: 11.5, weight: .medium))
            }
        }
        .buttonStyle(.plain)
        .frame(width: 24, height: 24)
        .contentShape(Circle())
        .cbGlassSurface(in: Circle(), interactive: true)
        .help(L10n.text("common.refresh", fallback: "Refresh"))
        .accessibilityLabel(L10n.text("common.refresh", fallback: "Refresh"))

        if bindRefreshShortcut {
            button.keyboardShortcut("r", modifiers: .command)
        } else {
            button
        }
    }
}

struct MessagingSidebarSection: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @ObservedObject var viewModel: RecordsViewModel
    @ObservedObject var dotViewModel: DotMessagesViewModel
    @State private var showingNewChannelInput = false
    @State private var newChannelDraft = ""
    @State private var newChannelError: String?
    @State private var pendingAction: PendingChannelAction?
    @FocusState private var newChannelFieldFocused: Bool

    var body: some View {
        let activeSubs = dotViewModel.activeSubscriptionCount
        let isAllMessagesSelected = viewModel.sidebarSelection == .dotMessages && dotViewModel.selectedChannelFilter.isEmpty
        let totalUnread = dotViewModel.unreadInboundCount
        let totalMessages = dotViewModel.messages.count

        VStack(alignment: .leading, spacing: 4) {
            // Section header with live subscription indicator + Create Channel button
            HStack(spacing: 6) {
                Text(L10n.text("records.sidebar.dot", fallback: "Messaging"))
                    .font(.system(size: 10.5, weight: .semibold))
                    .foregroundColor(.secondary)
                Spacer(minLength: 4)
                Circle()
                    .fill(activeSubs > 0 ? CBColor.positive : Color.secondary.opacity(0.35))
                    .frame(width: 6, height: 6)
                    .help(
                        activeSubs > 0
                            ? L10n.format("dot.subs.active_short", fallback: "%d active subscription(s)", activeSubs)
                            : L10n.text("dot.subs.none_pill", fallback: "Waiting for subscription")
                    )

                Button {
                    toggleNewChannelInput()
                } label: {
                    Image(systemName: showingNewChannelInput ? "xmark" : "plus")
                        .font(.system(size: 10.5, weight: .semibold))
                        .foregroundColor(showingNewChannelInput ? .accentColor : .secondary)
                        .frame(width: 24, height: 24)
                        .background(
                            RoundedRectangle(cornerRadius: 5, style: .continuous)
                                .fill(showingNewChannelInput ? Color.accentColor.opacity(0.14) : Color.secondary.opacity(0.10))
                        )
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(L10n.text("dot.channel.new_help", fallback: "Create Channel"))
                .accessibilityLabel(L10n.text("dot.channel.new_help", fallback: "Create Channel"))
            }
            .padding(.horizontal, 8)
            .padding(.bottom, 2)

            if showingNewChannelInput {
                newChannelEditor
                    .padding(.bottom, 2)
            }

            // All Messages combined inbox
            Button {
                viewModel.selectMessageChannel("")
            } label: {
                HStack(spacing: 8) {
                    Image(systemName: "paperplane")
                        .font(.system(size: 11.5, weight: .medium))
                        .foregroundColor(isAllMessagesSelected ? .accentColor : .secondary)
                        .frame(width: 16)
                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: 6) {
                            Text(L10n.text("dot.sidebar.all_messages", fallback: "All Messages"))
                                .font(.system(size: 12, weight: isAllMessagesSelected ? .semibold : .medium))
                                .lineLimit(1)
                            Spacer(minLength: 4)
                            if totalUnread > 0 {
                                Text("\(totalUnread)")
                                    .font(.system(size: 9.5, weight: .semibold, design: .monospaced))
                                    .foregroundColor(.white)
                                    .padding(.horizontal, 5)
                                    .padding(.vertical, 1)
                                    .background(Capsule().fill(Color.accentColor))
                            } else if totalMessages > 0 {
                                Text("\(totalMessages)")
                                    .font(.system(size: 10.5, design: .monospaced))
                                    .foregroundColor(.secondary)
                            }
                        }
                        Text(
                            activeSubs > 0
                                ? L10n.format("dot.subs.active_short", fallback: "%d active subscription(s)", activeSubs)
                                : L10n.text("dot.sidebar.subtitle", fallback: "Send & receive with ChatGPT / Dot")
                        )
                        .font(.system(size: 10))
                        .foregroundColor(.secondary)
                        .lineLimit(1)
                    }
                }
                .padding(.horizontal, 8)
                .padding(.vertical, 7)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .fill(isAllMessagesSelected ? Color.accentColor.opacity(0.14) : Color.clear)
                )
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            // Individual channel list
            VStack(alignment: .leading, spacing: 2) {
                ForEach(dotViewModel.availableChannels, id: \.self) { channel in
                    let msgCount = dotViewModel.messageCount(for: channel)
                    MessagingChannelSidebarRow(
                        channel: channel,
                        isSelected: viewModel.sidebarSelection == .dotMessages && dotViewModel.selectedChannelFilter == channel,
                        messageCount: msgCount,
                        unreadCount: dotViewModel.unreadCount(for: channel),
                        hasDedicatedSubscription: dotViewModel.hasDedicatedSubscription(for: channel),
                        isClearing: dotViewModel.clearingChannels.contains(channel),
                        canClear: dotViewModel.canClearChannel(channel),
                        canDelete: dotViewModel.canDeleteChannel(channel),
                        onSelect: {
                            viewModel.selectMessageChannel(channel)
                        },
                        onCreateNew: {
                            openNewChannelInput()
                        },
                        onClearMessages: {
                            if msgCount > 0 {
                                pendingAction = .clear(channel: channel, messageCount: msgCount)
                            }
                        },
                        onDelete: {
                            if msgCount > 0 {
                                pendingAction = .delete(channel: channel, messageCount: msgCount)
                            } else {
                                dotViewModel.deleteChannel(channel)
                            }
                        }
                    )
                }
            }
            .padding(.top, 2)
        }
        .alert(
            pendingActionTitle,
            isPresented: Binding(
                get: { pendingAction != nil },
                set: { if !$0 { pendingAction = nil } }
            ),
            presenting: pendingAction
        ) { action in
            switch action {
            case .delete(let ch, _):
                Button(L10n.text("dot.channel.delete_confirm_button", fallback: "Delete Channel & Messages"), role: .destructive) {
                    dotViewModel.deleteChannel(ch)
                }
            case .clear(let ch, _):
                Button(L10n.text("dot.channel.clear_confirm_button", fallback: "Clear Messages"), role: .destructive) {
                    dotViewModel.clearChannelMessages(ch)
                }
            }
            Button(L10n.text("common.cancel", fallback: "Cancel"), role: .cancel) {}
        } message: { action in
            switch action {
            case .delete(let ch, let count):
                Text(
                    L10n.format(
                        "dot.channel.delete_confirm_message",
                        fallback: "This permanently deletes %d message(s) in #%@ from local storage and cannot be undone.",
                        count,
                        ch
                    )
                )
            case .clear(let ch, let count):
                Text(
                    L10n.format(
                        "dot.channel.clear_confirm_message",
                        fallback: "This permanently deletes %d message(s) in #%@ from local storage. The channel itself will remain.",
                        count,
                        ch
                    )
                )
            }
        }
    }

    private var pendingActionTitle: String {
        guard let action = pendingAction else { return "" }
        switch action {
        case .delete(let ch, _):
            return L10n.format("dot.channel.delete_confirm_title", fallback: "Delete #%@?", ch)
        case .clear(let ch, _):
            return L10n.format("dot.channel.clear_confirm_title", fallback: "Clear messages in #%@?", ch)
        }
    }

    private var newChannelEditor: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 5) {
                Image(systemName: "number")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundColor(.accentColor)

                TextField(
                    L10n.text("dot.channel.new_placeholder", fallback: "Channel name…"),
                    text: $newChannelDraft
                )
                .textFieldStyle(.plain)
                .font(.system(size: 11.5, design: .monospaced))
                .focused($newChannelFieldFocused)
                .onSubmit {
                    submitNewChannel()
                }
                .onExitCommand {
                    cancelNewChannel()
                }
                .onChange(of: newChannelDraft) { _ in
                    if newChannelError != nil {
                        newChannelError = nil
                    }
                }

                Button {
                    submitNewChannel()
                } label: {
                    Image(systemName: "checkmark")
                        .font(.system(size: 10.5, weight: .bold))
                        .foregroundColor(.accentColor)
                        .frame(width: 24, height: 24)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(L10n.text("dot.channel.create_confirm", fallback: "Create"))
                .accessibilityLabel(L10n.text("dot.channel.create_confirm", fallback: "Create"))
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
            .background(
                RoundedRectangle(cornerRadius: 7, style: .continuous)
                    .fill(Color(nsColor: .textBackgroundColor))
                    .overlay(
                        RoundedRectangle(cornerRadius: 7, style: .continuous)
                            .stroke(
                                newChannelError != nil
                                    ? CBColor.danger.opacity(0.75)
                                    : Color.accentColor.opacity(0.55),
                                lineWidth: 1
                            )
                    )
            )

            if let error = newChannelError {
                Text(error)
                    .font(.system(size: 10.5))
                    .foregroundColor(CBColor.danger)
                    .padding(.horizontal, 6)
            }
        }
    }

    private func toggleNewChannelInput() {
        if showingNewChannelInput {
            cancelNewChannel()
        } else {
            openNewChannelInput()
        }
    }

    private func openNewChannelInput() {
        newChannelError = nil
        CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
            showingNewChannelInput = true
        }
        DispatchQueue.main.async {
            newChannelFieldFocused = true
        }
    }

    private func cancelNewChannel() {
        newChannelDraft = ""
        newChannelError = nil
        newChannelFieldFocused = false
        CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
            showingNewChannelInput = false
        }
    }

    private func submitNewChannel() {
        guard viewModel.createMessageChannel(newChannelDraft) != nil else {
            newChannelError = L10n.text("dot.channel.invalid_name", fallback: "Enter a valid channel name (max 64 chars)")
            newChannelFieldFocused = true
            return
        }
        cancelNewChannel()
    }
}

private struct MessagingChannelSidebarRow: View {
    let channel: String
    let isSelected: Bool
    let messageCount: Int
    let unreadCount: Int
    let hasDedicatedSubscription: Bool
    let isClearing: Bool
    let canClear: Bool
    let canDelete: Bool
    let onSelect: () -> Void
    let onCreateNew: () -> Void
    let onClearMessages: () -> Void
    let onDelete: () -> Void

    @State private var isHovered = false

    var body: some View {
        HStack(spacing: 6) {
            Button(action: onSelect) {
                HStack(spacing: 6) {
                    Image(systemName: "number")
                        .font(.system(size: 10, weight: isSelected ? .semibold : .medium))
                        .foregroundColor(isSelected ? .accentColor : .secondary)
                        .frame(width: 14)

                    Text(channel)
                        .font(.system(size: 11.5, weight: isSelected ? .semibold : .regular))
                        .foregroundColor(isSelected ? .primary : .primary.opacity(0.88))
                        .lineLimit(1)

                    if hasDedicatedSubscription {
                        Circle()
                            .fill(CBColor.positive)
                            .frame(width: 5.5, height: 5.5)
                            .help(L10n.text("dot.channel.dedicated_sub_help", fallback: "Dedicated webhook subscription active for this channel"))
                    }

                    Spacer(minLength: 4)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            Group {
                if isClearing {
                    ProgressView()
                        .controlSize(.small)
                        .scaleEffect(0.62)
                } else if isHovered && canDelete {
                    Button(action: onDelete) {
                        Image(systemName: "xmark")
                            .font(.system(size: 8.5, weight: .semibold))
                            .foregroundColor(.secondary)
                            .frame(width: 16, height: 16)
                            .background(
                                Circle()
                                    .fill(Color.secondary.opacity(0.14))
                            )
                            .frame(width: 22, height: 22)
                            .contentShape(Circle())
                    }
                    .buttonStyle(.plain)
                    .help(L10n.text("dot.channel.remove", fallback: "Delete Channel"))
                    .accessibilityLabel(L10n.text("dot.channel.remove", fallback: "Delete Channel"))
                } else if unreadCount > 0 {
                    Text("\(unreadCount)")
                        .font(.system(size: 9.5, weight: .semibold, design: .monospaced))
                        .foregroundColor(.white)
                        .padding(.horizontal, 5)
                        .padding(.vertical, 1)
                        .background(Capsule().fill(Color.accentColor))
                } else if messageCount > 0 {
                    Text("\(messageCount)")
                        .font(.system(size: 10, design: .monospaced))
                        .foregroundColor(.secondary)
                }
            }
            .frame(minWidth: 22, minHeight: 22, alignment: .trailing)
        }
        .padding(.leading, 14)
        .padding(.trailing, 8)
        .padding(.vertical, 5)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            RoundedRectangle(cornerRadius: 6.5, style: .continuous)
                .fill(
                    isSelected
                        ? Color.accentColor.opacity(0.14)
                        : (isHovered ? Color.secondary.opacity(0.08) : Color.clear)
                )
        )
        .cbHover($isHovered)
        .contextMenu {
            Button(L10n.format("dot.channel.copy_name", fallback: "Copy #%@", channel)) {
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString("#\(channel)", forType: .string)
            }
            Button(L10n.text("dot.channel.new_menu", fallback: "New Channel…")) {
                onCreateNew()
            }
            if canClear || canDelete {
                Divider()
            }
            if canClear {
                Button(role: .destructive) {
                    onClearMessages()
                } label: {
                    Text(L10n.text("dot.channel.clear_menu", fallback: "Clear Messages…"))
                }
            }
            if canDelete {
                Button(role: .destructive) {
                    onDelete()
                } label: {
                    Text(L10n.text("dot.channel.remove", fallback: "Delete Channel"))
                }
            }
        }
    }
}

// MARK: - Main Agent Session Transcript Pane

private enum PendingLogClearAction: Equatable {
    case session(AgentSessionGroup)
    case all(Int)
}

enum AgentTranscriptLayout {
    static func showsToolBadge(paneWidth: CGFloat) -> Bool { paneWidth >= 600 }
    static func usesTwoLineTurnHeader(paneWidth: CGFloat) -> Bool { paneWidth < 560 }
    static func usesStackedTopSummary(paneWidth: CGFloat) -> Bool { paneWidth < 540 }
    static func showsGrandTotalInSummary(paneWidth: CGFloat) -> Bool { paneWidth >= 640 }
}

private struct AgentTranscriptPane: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @ObservedObject var viewModel: RecordsViewModel
    @State private var pendingClearAction: PendingLogClearAction?
    @State private var transcriptPaneWidth: CGFloat = 720
    @State private var isNearLatestEdge = true
    @FocusState private var searchFocused: Bool

    var body: some View {
        VStack(spacing: 0) {
            transcriptTopBar
            Divider()
            transcriptStream
        }
        .frame(minWidth: 0, maxWidth: .infinity, maxHeight: .infinity)
        .background(
            GeometryReader { geo in
                Color.clear
                    .onAppear {
                        transcriptPaneWidth = geo.size.width
                    }
                    .onChange(of: geo.size.width) { newWidth in
                        transcriptPaneWidth = newWidth
                    }
            }
        )
        .background(Color.clear)
        .onChange(of: viewModel.searchFocusToken) { _ in
            searchFocused = true
        }
        .alert(
            pendingClearTitle,
            isPresented: Binding(
                get: { pendingClearAction != nil },
                set: { if !$0 { pendingClearAction = nil } }
            ),
            presenting: pendingClearAction
        ) { action in
            Button(L10n.text("common.cancel", fallback: "Cancel"), role: .cancel) {
                pendingClearAction = nil
            }
            Button(L10n.text("records.delete.confirm_btn", fallback: "Delete"), role: .destructive) {
                let target = action
                pendingClearAction = nil
                switch target {
                case .session(let session):
                    viewModel.deleteSessionLogs(session)
                case .all:
                    viewModel.clearAllToolCalls()
                }
            }
        } message: { action in
            switch action {
            case .session(let session):
                Text(
                    L10n.format(
                        "records.delete_session.confirm_message",
                        fallback: "Permanently delete %d tool call log(s) in \"%@\" (%@)? This cannot be undone.",
                        session.calls.count,
                        session.title,
                        session.callerDisplay.label
                    )
                )
            case .all(let count):
                Text(
                    L10n.format(
                        "records.clear_all.confirm_message",
                        fallback: "Permanently delete all %d recorded MCP tool call logs? This cannot be undone.",
                        count
                    )
                )
            }
        }
    }

    private var pendingClearTitle: String {
        switch pendingClearAction {
        case .session:
            return L10n.text("records.delete_session.confirm_title", fallback: "Delete Session Logs?")
        case .all, .none:
            return L10n.text("records.clear_all.confirm_title", fallback: "Clear All Session Logs?")
        }
    }

    private var transcriptTopBar: some View {
        let summary = viewModel.cachedVisibleStats
        let okCount = summary.okCount
        let issueCount = summary.issueCount
        let avgMS = summary.avgDurationMS
        let visibleTokens = summary.totalTokens
        let showingGrandTotal = viewModel.activeSession == nil
            && !viewModel.hasActiveCallFilters
            && viewModel.stats.total_tokens > 0
            && viewModel.stats.total_count > summary.total
        let activeAppOpt = viewModel.activeAppFilterOption
        let headerTitle = viewModel.activeSession?.title
            ?? activeAppOpt?.displayName
            ?? L10n.text("records.sidebar.all_timeline", fallback: "All Activity")

        let includeGrandTotal = showingGrandTotal && AgentTranscriptLayout.showsGrandTotalInSummary(paneWidth: transcriptPaneWidth)
        let summaryText: Text = {
            var line = Text(L10n.format("records.steps_count", fallback: "%d steps", summary.total))
            line = line + Text(" · ")
            line = line + Text(L10n.format("records.summary.ok", fallback: "%d ok", okCount))
                .foregroundColor(RecordsViewModel.statusColor("ok"))
            if issueCount > 0 {
                line = line + Text(" · ")
                line = line + Text(L10n.format("records.summary.issues", fallback: "%d issues", issueCount))
                    .foregroundColor(RecordsViewModel.statusColor("error"))
            }
            if summary.total > 0 {
                line = line + Text(" · ")
                line = line + Text(L10n.format("records.summary.avg", fallback: "avg %@", RecordsViewModel.formatDuration(avgMS)))
            }
            if visibleTokens > 0 {
                line = line + Text(" · ")
                line = line + Text(TokenFormat.compactTokens(visibleTokens))
                    .foregroundColor(CBColor.info)
            }
            if includeGrandTotal {
                line = line + Text(" · ")
                line = line + Text(
                    L10n.format(
                        "records.summary.ledger_total",
                        fallback: "Total %@ (%d calls)",
                        TokenFormat.compactTokens(viewModel.stats.total_tokens),
                        viewModel.stats.total_count
                    )
                )
                .foregroundColor(.secondary.opacity(0.9))
            }
            return line
        }()
        let stackedSummary = AgentTranscriptLayout.usesStackedTopSummary(paneWidth: transcriptPaneWidth)

        return VStack(alignment: .leading, spacing: 7) {
            // Row 1: Title + quiet telemetry summary (never clips or chops individual metrics)
            HStack(spacing: 8) {
                HStack(spacing: 7) {
                    if viewModel.activeSession == nil, let activeAppOpt {
                        Image(systemName: activeAppOpt.info.symbolName)
                            .font(.system(size: 13, weight: .semibold))
                            .foregroundColor(activeAppOpt.info.tintColor)
                    }
                    Text(headerTitle)
                        .font(.system(size: 14, weight: .semibold))
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .layoutPriority(2)
                    if let activeSession = viewModel.activeSession {
                        let caller = activeSession.callerDisplay
                        HStack(spacing: 4) {
                            Image(systemName: caller.symbolName)
                                .font(.system(size: 9.5, weight: .semibold))
                            Text(caller.label)
                                .font(.system(size: 10.5, weight: .semibold))
                                .lineLimit(1)
                                .truncationMode(.tail)
                        }
                        .foregroundColor(caller.tintColor)
                        .padding(.horizontal, 6.5)
                        .padding(.vertical, 2)
                        .background(
                            Capsule(style: .continuous)
                                .fill(caller.tintColor.opacity(0.14))
                        )
                    } else if let activeAppOpt {
                        if let note = activeAppOpt.accountNote, !note.isEmpty {
                            Button {
                                if let appID = activeAppOpt.connectedAppID {
                                    viewModel.onEditConnectedAppNote?(appID)
                                }
                            } label: {
                                HStack(spacing: 3.5) {
                                    Image(systemName: "tag.fill")
                                        .font(.system(size: 8.5, weight: .semibold))
                                    Text(note)
                                        .font(.system(size: 10.5, weight: .semibold))
                                        .lineLimit(1)
                                        .truncationMode(.middle)
                                }
                                .foregroundColor(activeAppOpt.info.tintColor)
                                .padding(.horizontal, 6.5)
                                .padding(.vertical, 2)
                                .background(
                                    Capsule(style: .continuous)
                                        .fill(activeAppOpt.info.tintColor.opacity(0.14))
                                )
                            }
                            .buttonStyle(.plain)
                            .disabled(activeAppOpt.connectedAppID == nil || viewModel.onEditConnectedAppNote == nil)
                            .help(L10n.text("desktop.connected_apps.note.edit_help", fallback: "Edit account note"))
                        } else if let appID = activeAppOpt.connectedAppID, let onEdit = viewModel.onEditConnectedAppNote {
                            Button {
                                onEdit(appID)
                            } label: {
                                HStack(spacing: 3) {
                                    Image(systemName: "tag")
                                        .font(.system(size: 9))
                                    Text(L10n.text("desktop.connected_apps.note.add_btn", fallback: "Add Note"))
                                        .font(.system(size: 10, weight: .medium))
                                }
                                .foregroundColor(.secondary)
                                .padding(.horizontal, 6)
                                .padding(.vertical, 2)
                                .background(
                                    Capsule(style: .continuous)
                                        .fill(Color.primary.opacity(0.06))
                                )
                            }
                            .buttonStyle(.plain)
                            .help(L10n.text("desktop.connected_apps.note.edit_help", fallback: "Edit account note"))
                            .fixedSize(horizontal: true, vertical: false)
                        }
                    }
                }
                .frame(minWidth: 0, alignment: .leading)

                if stackedSummary {
                    Spacer(minLength: 0)
                } else {
                    Spacer(minLength: 8)
                    summaryText
                        .font(.system(size: 11).monospacedDigit())
                        .foregroundColor(.secondary)
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .layoutPriority(0)
                }
            }
            .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)

            if stackedSummary {
                summaryText
                    .font(.system(size: 11).monospacedDigit())
                    .foregroundColor(.secondary)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
            }

            // Row 2: Flexible search field + Liquid Glass action controls
            HStack(spacing: 8) {
                HStack(spacing: 6) {
                    Image(systemName: "magnifyingglass")
                        .foregroundColor(.secondary)
                        .font(.system(size: 11))
                    TextField(
                        L10n.text("records.search.compact", fallback: "Filter log…"),
                        text: $viewModel.searchQuery
                    )
                    .textFieldStyle(.plain)
                    .font(.system(size: 12))
                    .focused($searchFocused)
                    .onSubmit {
                        viewModel.refreshToolCalls(preserveSelection: false)
                    }
                    .onExitCommand {
                        if !viewModel.searchQuery.isEmpty {
                            viewModel.searchQuery = ""
                            viewModel.refreshToolCalls(preserveSelection: false)
                        } else {
                            searchFocused = false
                        }
                    }
                    if !viewModel.searchQuery.isEmpty {
                        Button {
                            viewModel.searchQuery = ""
                            viewModel.refreshToolCalls(preserveSelection: false)
                        } label: {
                            Image(systemName: "xmark.circle.fill")
                                .foregroundColor(.secondary)
                                .font(.system(size: 11.5))
                                .frame(width: 24, height: 24)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(L10n.text("common.clear", fallback: "Clear"))
                    }
                }
                .padding(.horizontal, 11)
                .padding(.vertical, 2)
                .frame(minWidth: 96, idealWidth: 200, maxWidth: .infinity, minHeight: 28)
                .cbGlassSurface(in: Capsule(), interactive: true)

                CBGlassContainer(spacing: 6) {
                    HStack(spacing: 6) {
                        // Status & Tool compact Liquid Glass filter menu
                        CBGlassMenu(active: viewModel.hasActiveCallFilters, compact: true) {
                            Menu(L10n.text("records.filter.status", fallback: "Status")) {
                                filterMenuItem(L10n.text("records.filter.all", fallback: "All"), active: viewModel.selectedStatusFilter.isEmpty) {
                                    viewModel.selectedStatusFilter = ""
                                    viewModel.refreshToolCalls(preserveSelection: false)
                                }
                                filterMenuItem(L10n.text("records.status.ok", fallback: "Success"), active: viewModel.selectedStatusFilter == "ok") {
                                    viewModel.selectedStatusFilter = "ok"
                                    viewModel.refreshToolCalls(preserveSelection: false)
                                }
                                filterMenuItem(L10n.text("records.status.error", fallback: "Error"), active: viewModel.selectedStatusFilter == "error") {
                                    viewModel.selectedStatusFilter = "error"
                                    viewModel.refreshToolCalls(preserveSelection: false)
                                }
                                filterMenuItem(L10n.text("records.status.denied", fallback: "Denied"), active: viewModel.selectedStatusFilter == "denied") {
                                    viewModel.selectedStatusFilter = "denied"
                                    viewModel.refreshToolCalls(preserveSelection: false)
                                }
                                filterMenuItem(L10n.text("records.status.approval", fallback: "Approval"), active: viewModel.selectedStatusFilter == "approval_required") {
                                    viewModel.selectedStatusFilter = "approval_required"
                                    viewModel.refreshToolCalls(preserveSelection: false)
                                }
                            }

                            if !viewModel.stats.distinct_tools.isEmpty {
                                Menu(L10n.text("records.filter.tool", fallback: "Tool")) {
                                    filterMenuItem(L10n.text("records.filter.all_tools", fallback: "All Tools"), active: viewModel.selectedToolFilter.isEmpty) {
                                        viewModel.selectedToolFilter = ""
                                        viewModel.refreshToolCalls(preserveSelection: false)
                                    }
                                    ForEach(viewModel.stats.distinct_tools, id: \.self) { tool in
                                        filterMenuItem(tool, active: viewModel.selectedToolFilter == tool) {
                                            viewModel.selectedToolFilter = tool
                                            viewModel.refreshToolCalls(preserveSelection: false)
                                        }
                                    }
                                }
                            }

                            Menu(L10n.text("records.filter.caller", fallback: "Channel")) {
                                filterMenuItem(L10n.text("records.filter.all_callers", fallback: "All Channels"), active: viewModel.selectedCallerFilter.isEmpty) {
                                    viewModel.selectedCallerFilter = ""
                                    viewModel.refreshToolCalls(preserveSelection: false)
                                }
                                filterMenuItem(L10n.text("records.caller.remote", fallback: "Remote MCP"), active: viewModel.selectedCallerFilter == "remote_ai") {
                                    viewModel.selectedCallerFilter = "remote_ai"
                                    viewModel.refreshToolCalls(preserveSelection: false)
                                }
                                filterMenuItem(L10n.text("records.caller.local", fallback: "Local MCP"), active: viewModel.selectedCallerFilter == "local_mcp") {
                                    viewModel.selectedCallerFilter = "local_mcp"
                                    viewModel.refreshToolCalls(preserveSelection: false)
                                }
                            }

                            if !viewModel.availableHostFilters.isEmpty {
                                Menu(L10n.text("records.filter.host", fallback: "Host")) {
                                    filterMenuItem(L10n.text("records.filter.all_hosts", fallback: "All Hosts"), active: viewModel.selectedHostFilter.isEmpty) {
                                        viewModel.applyHostFilter("")
                                    }
                                    ForEach(viewModel.availableHostFilters) { host in
                                        filterMenuItem(
                                            host.displayTitleWithNote,
                                            active: viewModel.selectedHostFilter.caseInsensitiveCompare(host.hostID) == .orderedSame
                                        ) {
                                            viewModel.applyHostFilter(host.hostID)
                                        }
                                    }
                                }
                            }

                            if !viewModel.stats.distinct_clients.isEmpty {
                                Menu(L10n.text("records.filter.client", fallback: "MCP Client")) {
                                    filterMenuItem(L10n.text("records.filter.all_clients", fallback: "All MCP Clients"), active: viewModel.selectedClientFilter.isEmpty) {
                                        viewModel.selectedClientFilter = ""
                                        viewModel.refreshToolCalls(preserveSelection: false)
                                    }
                                    ForEach(viewModel.stats.distinct_clients, id: \.self) { client in
                                        filterMenuItem(RecordsViewModel.clientFilterLabel(client), active: viewModel.selectedClientFilter == client) {
                                            viewModel.selectedClientFilter = client
                                            viewModel.refreshToolCalls(preserveSelection: false)
                                        }
                                    }
                                }
                            }

                            if !viewModel.stats.distinct_principals.isEmpty {
                                Menu(L10n.text("records.filter.principal", fallback: "Endpoint")) {
                                    filterMenuItem(L10n.text("records.filter.all_principals", fallback: "All Endpoints"), active: viewModel.selectedPrincipalFilter.isEmpty) {
                                        viewModel.selectedPrincipalFilter = ""
                                        viewModel.refreshToolCalls(preserveSelection: false)
                                    }
                                    ForEach(viewModel.stats.distinct_principals, id: \.self) { pid in
                                        filterMenuItem(RecordsViewModel.principalLabel(pid), active: viewModel.selectedPrincipalFilter == pid) {
                                            viewModel.selectedPrincipalFilter = pid
                                            viewModel.refreshToolCalls(preserveSelection: false)
                                        }
                                    }
                                }
                            }

                            if viewModel.hasActiveCallFilters {
                                Divider()
                                Button(L10n.text("records.filter.reset", fallback: "Reset")) {
                                    viewModel.resetCallFilters()
                                }
                            }
                        } label: {
                            HStack(spacing: 4) {
                                Image(systemName: viewModel.hasActiveCallFilters ? "line.3.horizontal.decrease.circle.fill" : "line.3.horizontal.decrease.circle")
                                    .font(.system(size: 12))
                                Text(L10n.text("records.filter.button", fallback: "Filter"))
                                    .font(.system(size: 11.5, weight: .medium))
                            }
                            .foregroundColor(viewModel.hasActiveCallFilters ? .accentColor : .primary)
                        }
                        .fixedSize()

                        // Telemetry panel toggle button
                        Button {
                            CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                                viewModel.showTelemetryPanel.toggle()
                            }
                        } label: {
                            HStack(spacing: 4) {
                                Image(systemName: viewModel.showTelemetryPanel ? "chart.xyaxis.line" : "chart.line.uptrend.xyaxis")
                                    .font(.system(size: 11.5, weight: .medium))
                                Text(L10n.text("records.telemetry.button", fallback: "Stats"))
                                    .font(.system(size: 11.5, weight: .medium))
                                    .lineLimit(1)
                            }
                            .foregroundColor(viewModel.showTelemetryPanel ? .accentColor : .primary)
                            .padding(.horizontal, 10)
                            .padding(.vertical, 4.5)
                            .frame(minHeight: 26)
                            .contentShape(Capsule())
                            .cbGlassSurface(
                                in: Capsule(),
                                tint: viewModel.showTelemetryPanel ? Color.accentColor.opacity(0.24) : nil,
                                interactive: true
                            )
                        }
                        .buttonStyle(.plain)
                        .fixedSize()
                        .help(L10n.text("records.telemetry.toggle_help", fallback: "Toggle MCP token & latency telemetry"))

                        // Chronological order toggle
                        Button {
                            CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                                viewModel.chronologicalOrder.toggle()
                            }
                        } label: {
                            Image(systemName: viewModel.chronologicalOrder ? "arrow.down.to.line" : "arrow.up.to.line")
                                .font(.system(size: 11.5, weight: .medium))
                                .foregroundColor(.secondary)
                                .frame(width: 26, height: 26)
                                .contentShape(Circle())
                                .cbGlassSurface(in: Circle(), interactive: true)
                        }
                        .buttonStyle(.plain)
                        .fixedSize()
                        .help(
                            viewModel.chronologicalOrder
                                ? L10n.text("records.order.asc", fallback: "Chronological (oldest first)")
                                : L10n.text("records.order.desc", fallback: "Newest first")
                        )
                        .accessibilityLabel(
                            viewModel.chronologicalOrder
                                ? L10n.text("records.order.asc", fallback: "Chronological (oldest first)")
                                : L10n.text("records.order.desc", fallback: "Newest first")
                        )

                        // Expand / Collapse all toggle
                        Button {
                            CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                                if viewModel.expandedCallIDs.isEmpty {
                                    viewModel.expandAllVisible()
                                } else {
                                    viewModel.collapseAll()
                                }
                            }
                        } label: {
                            Image(systemName: viewModel.expandedCallIDs.isEmpty ? "rectangle.expand.vertical" : "rectangle.compress.vertical")
                                .font(.system(size: 11.5, weight: .medium))
                                .foregroundColor(.secondary)
                                .frame(width: 26, height: 26)
                                .contentShape(Circle())
                                .cbGlassSurface(in: Circle(), interactive: true)
                        }
                        .buttonStyle(.plain)
                        .fixedSize()
                        .help(
                            viewModel.expandedCallIDs.isEmpty
                                ? L10n.text("records.expand_all", fallback: "Expand all steps")
                                : L10n.text("records.collapse_all", fallback: "Collapse all steps")
                        )
                        .accessibilityLabel(
                            viewModel.expandedCallIDs.isEmpty
                                ? L10n.text("records.expand_all", fallback: "Expand all steps")
                                : L10n.text("records.collapse_all", fallback: "Collapse all steps")
                        )

                        // Delete current session / clear all logs menu
                        let totalLogCount = max(viewModel.stats.total_count, viewModel.calls.count)
                        CBGlassMenu(showChevron: false, circular: true, compact: true) {
                            if let activeSession = viewModel.activeSession {
                                Button(role: .destructive) {
                                    pendingClearAction = .session(activeSession)
                                } label: {
                                    Label(
                                        L10n.text("records.delete_session.menu", fallback: "Delete Session Logs…"),
                                        systemImage: "trash"
                                    )
                                }
                                Divider()
                            }
                            Button(role: .destructive) {
                                pendingClearAction = .all(totalLogCount)
                            } label: {
                                Label(
                                    L10n.text("records.clear_all.menu", fallback: "Clear All Session Logs…"),
                                    systemImage: "trash.slash"
                                )
                            }
                        } label: {
                            if viewModel.deletingCalls {
                                ProgressView()
                                    .controlSize(.small)
                                    .scaleEffect(0.7)
                            } else {
                                Image(systemName: "trash")
                                    .font(.system(size: 11.5, weight: .medium))
                                    .foregroundColor(totalLogCount > 0 ? .secondary : .secondary.opacity(0.4))
                            }
                        }
                        .fixedSize()
                        .disabled(totalLogCount == 0 || viewModel.deletingCalls)
                        .help(L10n.text("records.delete_logs.help", fallback: "Delete session or clear all logs"))
                        .accessibilityLabel(L10n.text("records.delete_logs.help", fallback: "Delete session or clear all logs"))
                    }
                }
            }
            .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)

            // Active filter tags strip (only shown when non-sidebar filters are active)
            if viewModel.hasNonAppCallFilters {
                HStack(spacing: 6) {
                    if !viewModel.selectedStatusFilter.isEmpty {
                        activeFilterBadge(RecordsViewModel.statusLabel(viewModel.selectedStatusFilter)) {
                            viewModel.selectedStatusFilter = ""
                            viewModel.refreshToolCalls(preserveSelection: false)
                        }
                    }
                    if !viewModel.selectedToolFilter.isEmpty {
                        activeFilterBadge(viewModel.selectedToolFilter) {
                            viewModel.selectedToolFilter = ""
                            viewModel.refreshToolCalls(preserveSelection: false)
                        }
                    }
                    if !viewModel.selectedCallerFilter.isEmpty {
                        activeFilterBadge(RecordsViewModel.callerLabel(viewModel.selectedCallerFilter)) {
                            viewModel.selectedCallerFilter = ""
                            viewModel.refreshToolCalls(preserveSelection: false)
                        }
                    }
                    if !viewModel.selectedHostFilter.isEmpty {
                        activeFilterBadge(
                            "\(L10n.text("records.filter.host", fallback: "Host")): \(viewModel.hostDisplayLabel(for: viewModel.selectedHostFilter) ?? viewModel.selectedHostFilter)"
                        ) {
                            viewModel.applyHostFilter("")
                        }
                    }
                    if !viewModel.selectedPrincipalFilter.isEmpty {
                        activeFilterBadge(RecordsViewModel.principalLabel(viewModel.selectedPrincipalFilter)) {
                            viewModel.selectedPrincipalFilter = ""
                            viewModel.refreshToolCalls(preserveSelection: false)
                        }
                    }
                    if !viewModel.selectedClientFilter.isEmpty && viewModel.selectedAppFilterKey.isEmpty {
                        activeFilterBadge(RecordsViewModel.clientFilterLabel(viewModel.selectedClientFilter)) {
                            viewModel.selectedClientFilter = ""
                            viewModel.refreshToolCalls(preserveSelection: false)
                        }
                    }
                    Spacer()
                    Button(L10n.text("records.filter.reset", fallback: "Reset")) {
                        viewModel.resetCallFilters()
                    }
                    .buttonStyle(.plain)
                    .font(.system(size: 11))
                    .foregroundColor(.accentColor)
                }
                .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
        .background(CBHeaderBarBackground())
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

    private func activeFilterBadge(_ label: String, onRemove: @escaping () -> Void) -> some View {
        HStack(spacing: 4) {
            Text(label)
                .font(.system(size: 10.5, weight: .medium))
            Button(action: onRemove) {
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
        .background(
            Capsule()
                .fill(Color.accentColor.opacity(0.14))
        )
        .foregroundColor(.accentColor)
    }

    @ViewBuilder
    private var telemetryPanelSection: some View {
        RecordsTelemetryDrawerView(
            stats: viewModel.stats,
            selectedToolFilter: viewModel.selectedToolFilter,
            onSelectTool: { tool in
                viewModel.selectedToolFilter = tool
                viewModel.refreshToolCalls(preserveSelection: false)
            },
            onClose: {
                CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                    viewModel.showTelemetryPanel = false
                }
            }
        )
        Divider()
    }

    private var transcriptStream: some View {
        let turns = viewModel.cachedVisibleTurns
        return Group {
            if let error = viewModel.callsError {
                ScrollView {
                    VStack(spacing: 0) {
                        if viewModel.showTelemetryPanel {
                            telemetryPanelSection
                        }
                        inlineErrorBanner(error)
                            .frame(maxWidth: 720)
                            .padding(24)
                    }
                    .frame(maxWidth: .infinity)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if turns.isEmpty && !viewModel.callsLoading {
                ScrollView {
                    VStack(spacing: 0) {
                        if viewModel.showTelemetryPanel {
                            telemetryPanelSection
                        }
                        VStack(spacing: 10) {
                            if let activeOpt = viewModel.activeAppFilterOption, !viewModel.hasNonAppCallFilters {
                                Image(systemName: activeOpt.info.symbolName)
                                    .font(.system(size: 30, weight: .light))
                                    .foregroundColor(activeOpt.info.tintColor.opacity(0.85))
                                Text(
                                    L10n.format(
                                        "records.empty.for_app",
                                        fallback: "No tool calls recorded for %@ yet",
                                        activeOpt.displayTitleWithNote
                                    )
                                )
                                .font(.system(size: 13, weight: .medium))
                                .foregroundColor(.primary.opacity(0.85))
                                if activeOpt.isConnectedApp {
                                    Text(
                                        L10n.format(
                                            "records.empty.for_app_hint",
                                            fallback: "New tool calls from %@ will appear here automatically. Earlier calls recorded before the upgrade remain under HTTP MCP.",
                                            activeOpt.displayTitleWithNote
                                        )
                                    )
                                    .font(.system(size: 11.5))
                                    .foregroundColor(.secondary)
                                    .multilineTextAlignment(.center)
                                    .frame(maxWidth: 380)
                                }
                                HStack(spacing: 8) {
                                    if viewModel.hasHistoricalHTTPMCPCalls && activeOpt.info.key != "http_mcp" {
                                        Button(L10n.text("records.empty.view_legacy_http", fallback: "View Historical HTTP MCP")) {
                                            CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                                                viewModel.selectAppFilter("http_mcp")
                                            }
                                        }
                                        .cbSecondaryButton()
                                        .controlSize(.small)
                                    }
                                    Button(L10n.text("records.filter.show_all", fallback: "Show All")) {
                                        CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                                            viewModel.selectAppFilter("")
                                        }
                                    }
                                    .cbSecondaryButton()
                                    .controlSize(.small)
                                }
                            } else {
                                Image(systemName: viewModel.hasActiveCallFilters ? "line.3.horizontal.decrease.circle" : "text.bubble")
                                    .font(.system(size: 30, weight: .light))
                                    .foregroundColor(.secondary.opacity(0.65))
                                Text(
                                    viewModel.hasActiveCallFilters
                                        ? L10n.text("records.empty.filtered", fallback: "No tool calls match the current filters")
                                        : L10n.text("records.empty.calls", fallback: "No LLM tool calls recorded yet")
                                )
                                .font(.system(size: 13, weight: .medium))
                                .foregroundColor(.primary.opacity(0.8))
                                if viewModel.hasActiveCallFilters {
                                    Button(L10n.text("records.filter.reset", fallback: "Reset Filters")) {
                                        viewModel.resetCallFilters()
                                    }
                                    .controlSize(.small)
                                } else {
                                    Text(L10n.text("records.empty.calls.hint", fallback: "MCP tool calls from ChatGPT or local clients will appear here with parameters, output, and latency."))
                                        .font(.system(size: 11.5))
                                        .foregroundColor(.secondary)
                                        .multilineTextAlignment(.center)
                                        .frame(maxWidth: 340)
                                }
                            }
                        }
                        .padding(.vertical, 48)
                        .padding(.horizontal, 16)
                        .frame(maxWidth: .infinity)
                    }
                    .frame(maxWidth: .infinity)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if turns.isEmpty && viewModel.callsLoading {
                VStack(spacing: 0) {
                    if viewModel.showTelemetryPanel {
                        telemetryPanelSection
                    }
                    VStack(spacing: 10) {
                        Spacer()
                        ProgressView()
                            .controlSize(.regular)
                        Spacer()
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                AgentTranscriptTableView(
                    viewModel: viewModel,
                    paneWidth: transcriptPaneWidth,
                    reduceMotion: reduceMotion,
                    reduceTransparency: reduceTransparency,
                    onTriggerLoadMore: {
                        viewModel.loadMoreToolCalls()
                    },
                    onNearLatestChanged: { near in
                        if isNearLatestEdge != near {
                            isNearLatestEdge = near
                        }
                    }
                )
                .frame(minWidth: 0, maxWidth: .infinity, maxHeight: .infinity)
            }
        }
    }
}

// MARK: - Syntax-Tinted Transcript Output Block

struct TranscriptCodeBlock: View {
    let text: String
    let wrapLines: Bool
    let highlightDiffAndStatus: Bool

    var body: some View {
        let renderedText: Text = {
            if highlightDiffAndStatus && text.utf8.count <= 48_000, let tinted = buildTintedAttributedString(text) {
                return Text(tinted)
            }
            return Text(text)
                .font(.system(size: 11.5, design: .monospaced))
                .foregroundColor(.primary)
        }()

        Group {
            if wrapLines {
                ScrollView(.vertical, showsIndicators: true) {
                    renderedText
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .textSelection(.enabled)
                        .padding(10)
                }
                .frame(maxHeight: 380)
            } else {
                ScrollView([.vertical, .horizontal], showsIndicators: true) {
                    renderedText
                        .fixedSize(horizontal: true, vertical: false)
                        .textSelection(.enabled)
                        .padding(10)
                }
                .frame(maxHeight: 380)
            }
        }
    }

    private func buildTintedAttributedString(_ raw: String) -> AttributedString? {
        let lines = raw.split(separator: "\n", omittingEmptySubsequences: false)
        guard lines.count <= 400 else { return nil }
        var hasHighlight = false
        for line in lines {
            if line.hasPrefix("+") || line.hasPrefix("-") || line.hasPrefix("@@") || line.hasPrefix("## ")
                || line.hasPrefix("[PASS]") || line.hasPrefix("[FAIL") || line.hasPrefix("ERROR:") {
                hasHighlight = true
                break
            }
        }
        guard hasHighlight else { return nil }

        var result = AttributedString()
        let baseFont = Font.system(size: 11.5, design: .monospaced)
        let medFont = Font.system(size: 11.5, weight: .medium, design: .monospaced)
        let semiFont = Font.system(size: 11.5, weight: .semibold, design: .monospaced)

        for (idx, sub) in lines.enumerated() {
            var seg = AttributedString(idx + 1 < lines.count ? "\(sub)\n" : String(sub))
            if sub.hasPrefix("[PASS]") {
                seg.font = medFont
                seg.foregroundColor = CBColor.positive
                seg.backgroundColor = CBColor.positive.opacity(0.08)
            } else if sub.hasPrefix("[FAIL") || sub.hasPrefix("[TIMEOUT]") || sub.hasPrefix("ERROR:") {
                seg.font = medFont
                seg.foregroundColor = CBColor.danger
                seg.backgroundColor = CBColor.danger.opacity(0.10)
            } else if sub.hasPrefix("@@") {
                seg.font = medFont
                seg.foregroundColor = Color.accentColor
                seg.backgroundColor = Color.accentColor.opacity(0.07)
            } else if sub.hasPrefix("## ") {
                seg.font = semiFont
                seg.foregroundColor = .primary
            } else if sub.hasPrefix("+") && !sub.hasPrefix("+++") {
                seg.font = baseFont
                seg.foregroundColor = CBColor.positive
                seg.backgroundColor = CBColor.positive.opacity(0.09)
            } else if sub.hasPrefix("-") && !sub.hasPrefix("---") {
                seg.font = baseFont
                seg.foregroundColor = CBColor.danger
                seg.backgroundColor = CBColor.danger.opacity(0.09)
            } else {
                seg.font = baseFont
                seg.foregroundColor = .primary
            }
            result.append(seg)
        }
        return result
    }
}

// MARK: - Historical Agent Run Transcript View

private struct HistoricalRunTranscriptPane: View {
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @ObservedObject var viewModel: RecordsViewModel
    @State private var showEvents = false
    @State private var showArtifacts = false
    @State private var confirmDeleteRun = false

    var body: some View {
        Group {
            if viewModel.runDetailLoading && viewModel.selectedRunDetail == nil {
                VStack(spacing: 8) {
                    ProgressView()
                    Text(L10n.text("common.loading", fallback: "Loading…"))
                        .font(.system(size: 12))
                        .foregroundColor(.secondary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let error = viewModel.runDetailError {
                inlineErrorBanner(error)
                    .frame(maxWidth: 680)
                    .padding(24)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
            } else if let page = viewModel.selectedRunDetail {
                let isActive = RecordsViewModel.isRunActive(page.run.status)
                VStack(spacing: 0) {
                    // Slim run header
                    HStack(spacing: 10) {
                        Circle()
                            .fill(RecordsViewModel.statusColor(page.run.status))
                            .frame(width: 8, height: 8)
                        Text(page.run.model.isEmpty ? page.run.provider : "\(page.run.provider) · \(page.run.model)")
                            .font(.system(size: 13.5, weight: .semibold))
                        Text(RecordsViewModel.statusLabel(page.run.status))
                            .font(.system(size: 11, weight: .medium))
                            .foregroundColor(RecordsViewModel.statusColor(page.run.status))
                        Spacer()
                        Text("\(page.run.run_id) · \(L10n.date(page.run.created_at))")
                            .font(.system(size: 10.5, design: .monospaced))
                            .foregroundColor(.secondary)

                        Button(role: .destructive) {
                            confirmDeleteRun = true
                        } label: {
                            if viewModel.deletingRuns {
                                ProgressView()
                                    .controlSize(.small)
                                    .scaleEffect(0.7)
                                    .frame(width: 14, height: 14)
                            } else {
                                Label(
                                    L10n.text("records.runs.delete_btn", fallback: "Delete"),
                                    systemImage: "trash"
                                )
                                .font(.system(size: 11.5, weight: .medium))
                            }
                        }
                        .cbDestructiveButton()
                        .controlSize(.small)
                        .disabled(isActive || viewModel.deletingRuns)
                        .help(
                            isActive
                                ? L10n.text("records.runs.delete_active_blocked", fallback: "Active runs cannot be deleted while queued or running.")
                                : L10n.text("records.runs.delete_btn_help", fallback: "Delete this run")
                        )
                    }
                    .padding(.horizontal, 20)
                    .padding(.vertical, 12)
                    .background(CBHeaderBarBackground())
                    .alert(
                        L10n.text("records.runs.delete_confirm_title", fallback: "Delete Agent Run?"),
                        isPresented: $confirmDeleteRun
                    ) {
                        Button(L10n.text("common.cancel", fallback: "Cancel"), role: .cancel) {}
                        Button(L10n.text("records.delete.confirm_btn", fallback: "Delete"), role: .destructive) {
                            viewModel.deleteRun(page.run.run_id)
                        }
                    } message: {
                        let runTitle = page.run.model.isEmpty
                            ? (page.run.provider.isEmpty ? page.run.run_id : page.run.provider)
                            : "\(page.run.provider) · \(page.run.model)"
                        Text(
                            L10n.format(
                                "records.runs.delete_confirm_message",
                                fallback: "Permanently delete run \"%@\" (%@) along with its events and artifacts? This cannot be undone.",
                                runTitle,
                                page.run.run_id
                            )
                        )
                    }

                    Divider()

                    ScrollView {
                        VStack(alignment: .leading, spacing: 18) {
                            // User Request block
                            transcriptMessageBlock(
                                roleIcon: "person.fill",
                                roleTitle: L10n.text("records.runs.task", fallback: "Request / Task"),
                                accent: .secondary,
                                content: (page.run.task?.isEmpty == false) ? page.run.task! : "—"
                            )

                            // Assistant Final Output block
                            transcriptMessageBlock(
                                roleIcon: "sparkles",
                                roleTitle: L10n.text("records.runs.output", fallback: "Final Output"),
                                accent: .accentColor,
                                content: (page.run.output?.isEmpty == false) ? page.run.output! : L10n.text("records.empty.output", fallback: "(empty output)")
                            )

                            // Collapsible Events log
                            DisclosureGroup(
                                isExpanded: $showEvents,
                                content: {
                                    let eventsText = page.events.isEmpty
                                        ? L10n.text("records.runs.no_events", fallback: "No events recorded.")
                                        : page.events.map { "#\($0.seq) [\($0.kind)] \(L10n.date($0.at))\n\($0.payload)" }.joined(separator: "\n\n")
                                    TranscriptCodeBlock(text: eventsText, wrapLines: true, highlightDiffAndStatus: false)
                                        .background(
                                            RoundedRectangle(cornerRadius: 8, style: .continuous)
                                                .fill(Color(nsColor: .textBackgroundColor))
                                                .overlay(
                                                    RoundedRectangle(cornerRadius: 8, style: .continuous)
                                                        .stroke(Color(nsColor: .separatorColor).opacity(0.6), lineWidth: 0.8)
                                                )
                                        )
                                        .padding(.top, 6)
                                },
                                label: {
                                    Text(L10n.format("records.runs.events_tab", fallback: "Events (%d)", page.events.count))
                                        .font(.system(size: 12, weight: .semibold))
                                }
                            )

                            // Collapsible Artifacts log
                            DisclosureGroup(
                                isExpanded: $showArtifacts,
                                content: {
                                    let artifactsText = page.artifacts.isEmpty
                                        ? L10n.text("records.runs.no_artifacts", fallback: "No artifacts recorded.")
                                        : page.artifacts.map { "\($0.artifact_id) · \($0.kind) · \($0.size_bytes) B · \($0.digest)" }.joined(separator: "\n")
                                    TranscriptCodeBlock(text: artifactsText, wrapLines: true, highlightDiffAndStatus: false)
                                        .background(
                                            RoundedRectangle(cornerRadius: 8, style: .continuous)
                                                .fill(Color(nsColor: .textBackgroundColor))
                                                .overlay(
                                                    RoundedRectangle(cornerRadius: 8, style: .continuous)
                                                        .stroke(Color(nsColor: .separatorColor).opacity(0.6), lineWidth: 0.8)
                                                )
                                        )
                                        .padding(.top, 6)
                                },
                                label: {
                                    Text(L10n.format("records.runs.artifacts_tab", fallback: "Artifacts (%d)", page.artifacts.count))
                                        .font(.system(size: 12, weight: .semibold))
                                }
                            )
                        }
                        .frame(maxWidth: 920, alignment: .leading)
                        .padding(.horizontal, 24)
                        .padding(.vertical, 18)
                        .frame(maxWidth: .infinity, alignment: .center)
                    }
                }
            } else {
                VStack(spacing: 8) {
                    Image(systemName: "clock.arrow.circlepath")
                        .font(.system(size: 28, weight: .light))
                        .foregroundColor(.secondary.opacity(0.65))
                    Text(L10n.text("history.select", fallback: "Select a run to view details."))
                        .font(.system(size: 12.5))
                        .foregroundColor(.secondary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .background(Color.clear)
    }

    private func transcriptMessageBlock(roleIcon: String, roleTitle: String, accent: Color, content: String) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                ZStack {
                    Circle()
                        .fill(accent.opacity(0.14))
                        .frame(width: 22, height: 22)
                    Image(systemName: roleIcon)
                        .font(.system(size: 10.5, weight: .semibold))
                        .foregroundColor(accent)
                }
                Text(roleTitle)
                    .font(.system(size: 12.5, weight: .semibold))
            }

            Text(content)
                .font(.system(size: 12.5))
                .foregroundColor(.primary)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(12)
                .background(
                    RoundedRectangle(cornerRadius: 8, style: .continuous)
                        .fill(Color(nsColor: .textBackgroundColor))
                        .overlay(
                            RoundedRectangle(cornerRadius: 8, style: .continuous)
                                .stroke(Color(nsColor: .separatorColor).opacity(0.6), lineWidth: 0.8)
                        )
                )
        }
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
            .fill(Color.red.opacity(0.08))
            .overlay(
                RoundedRectangle(cornerRadius: 8, style: .continuous)
                    .stroke(Color.red.opacity(0.28), lineWidth: 0.8)
            )
    )
}
