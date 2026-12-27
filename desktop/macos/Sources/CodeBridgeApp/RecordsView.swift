import CodeBridgeIPC
import SwiftUI

struct RecordsRootView: View {
    @ObservedObject var viewModel: RecordsViewModel
    var includeMessagingSection: Bool = true
    var bindRefreshShortcut: Bool = true

    var body: some View {
        HSplitView {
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
        .background(CBWindowBackdrop())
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
                VStack(alignment: .leading, spacing: 16) {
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
                let isSelected = (viewModel.sidebarSelection == .allCalls || isViewingSessionForApp(option))
                    && viewModel.activeAppFilterOption?.id == option.id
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
                        && viewModel.activeAppFilterOption?.id == option.id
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

    private func isViewingSessionForApp(_ option: AppFilterOption) -> Bool {
        if case .session = viewModel.sidebarSelection {
            return viewModel.activeAppFilterOption?.id == option.id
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
                    ForEach(filtered) { session in
                        let isSelected = viewModel.sidebarSelection == .session(session.id)
                        AgentSessionSidebarRow(
                            session: session,
                            hostLabel: (viewModel.availableHostFilters.count > 1 || (session.hostID?.isEmpty == false && !viewModel.isLocalHost(session.hostID)))
                                ? viewModel.hostDisplayLabel(for: session.hostID)
                                : nil,
                            hostIsLocal: viewModel.isLocalHost(session.hostID),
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
    @State private var scrollToLatestPending = false
    @State private var transcriptContentHeight: CGFloat = 0
    @State private var transcriptPaneWidth: CGFloat = 720
    @State private var isNearLatestEdge = true
    @State private var scrollObserverController = TranscriptScrollController()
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
                ScrollViewReader { proxy in
                    ScrollView {
                        // Use a deterministic non-lazy VStack so macOS NSScrollView always has
                        // exact document height across expand/collapse, filter switches, and
                        // scrollTo-bottom jumps (LazyVStack height estimation drifts wildly on
                        // multi-step turns and leaves large blank voids at the bottom).
                        VStack(alignment: .leading, spacing: 0) {
                            Color.clear
                                .frame(height: 1)
                                .id("transcript-top")

                            if viewModel.showTelemetryPanel {
                                telemetryPanelSection
                            }

                            VStack(alignment: .leading, spacing: 20) {
                                if viewModel.callsHasMore && viewModel.chronologicalOrder {
                                    loadOlderButton
                                }

                                ForEach(turns) { turn in
                                    AgentTurnSection(turn: turn, viewModel: viewModel, paneWidth: transcriptPaneWidth)
                                }

                                if viewModel.callsHasMore && !viewModel.chronologicalOrder {
                                    loadOlderButton
                                }
                            }
                            .padding(.vertical, 18)
                            .frame(minWidth: 0, maxWidth: 920, alignment: .leading)
                            .padding(.horizontal, 16)
                            .frame(minWidth: 0, maxWidth: .infinity, alignment: .center)

                            Color.clear
                                .frame(height: 1)
                                .id("transcript-bottom")
                        }
                        .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
                        .background(
                            GeometryReader { geo in
                                Color.clear
                                    .onAppear {
                                        transcriptContentHeight = geo.size.height
                                    }
                                    .onChange(of: geo.size.height) { newHeight in
                                        transcriptContentHeight = newHeight
                                    }
                            }
                        )
                        .background(
                            TranscriptScrollObserver(
                                controller: scrollObserverController,
                                isChronologicalOrder: { viewModel.chronologicalOrder },
                                currentCallCount: { viewModel.calls.count },
                                canAutoLoadOlder: {
                                    !scrollToLatestPending
                                        && viewModel.callsHasMore
                                        && viewModel.callsNextCursor > 0
                                        && !viewModel.callsLoading
                                        && !viewModel.callsRefreshInFlight
                                },
                                onNearLatestChanged: { near in
                                    if isNearLatestEdge != near {
                                        isNearLatestEdge = near
                                    }
                                },
                                onAutoLoadOlder: {
                                    triggerLoadMore()
                                }
                            )
                        )
                    }
                    .onAppear {
                        scrollToLatest(proxy: proxy, animated: false)
                    }
                    .onChange(of: viewModel.showTelemetryPanel) { shown in
                        if shown {
                            DispatchQueue.main.async {
                                CBMotion.perform(reduceMotion: reduceMotion, CBMotion.emphasis) {
                                    proxy.scrollTo("transcript-top", anchor: .top)
                                }
                            }
                        }
                    }
                    .onChange(of: viewModel.sidebarSelection) { _ in
                        scrollObserverController.clearPrependAnchor()
                        scrollToLatest(proxy: proxy, animated: false)
                    }
                    .onChange(of: viewModel.selectedAppFilterKey) { _ in
                        scrollObserverController.clearPrependAnchor()
                        scrollToLatest(proxy: proxy, animated: false)
                    }
                    .onChange(of: viewModel.chronologicalOrder) { _ in
                        scrollObserverController.clearPrependAnchor()
                        scrollToLatest(proxy: proxy, animated: false)
                    }
                    .onChange(of: transcriptContentHeight) { _ in
                        if scrollToLatestPending {
                            let chronological = viewModel.chronologicalOrder
                            proxy.scrollTo(chronological ? "transcript-bottom" : "transcript-top", anchor: chronological ? .bottom : .top)
                        } else {
                            let count = viewModel.calls.count
                            scrollObserverController.applyPrependCompensationIfNeeded(currentCallCount: count)
                            DispatchQueue.main.async {
                                scrollObserverController.applyPrependCompensationIfNeeded(currentCallCount: viewModel.calls.count)
                            }
                        }
                    }
                    .onChange(of: viewModel.callsLoading) { isLoading in
                        if !isLoading {
                            DispatchQueue.main.asyncAfter(deadline: .now() + 0.6) {
                                scrollObserverController.clearPrependAnchor()
                            }
                        }
                    }
                    .onChange(of: viewModel.calls.first?.call_id) { _ in
                        if viewModel.autoRefreshEnabled && isNearLatestEdge {
                            scrollToLatest(proxy: proxy, animated: true)
                        }
                    }
                }
            }
        }
    }

    private func triggerLoadMore() {
        guard viewModel.callsHasMore, viewModel.callsNextCursor > 0, !viewModel.callsLoading else { return }
        if viewModel.chronologicalOrder {
            scrollObserverController.capturePrependAnchor(currentCallCount: viewModel.calls.count)
        }
        scrollObserverController.markAutoLoadTriggered()
        viewModel.loadMoreToolCalls()
    }

    private func scrollToLatest(proxy: ScrollViewProxy, animated: Bool) {
        let chronological = viewModel.chronologicalOrder
        let expectedFilter = viewModel.selectedAppFilterKey
        let expectedSidebar = viewModel.sidebarSelection
        let targetID = chronological ? "transcript-bottom" : "transcript-top"
        let anchor: UnitPoint = chronological ? .bottom : .top
        if !animated {
            scrollToLatestPending = true
        }
        let jump = {
            if animated {
                CBMotion.perform(reduceMotion: reduceMotion, CBMotion.emphasis) {
                    proxy.scrollTo(targetID, anchor: anchor)
                }
            } else {
                proxy.scrollTo(targetID, anchor: anchor)
            }
        }
        DispatchQueue.main.async {
            guard viewModel.chronologicalOrder == chronological else { return }
            jump()
        }
        if !animated {
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.06) {
                guard viewModel.chronologicalOrder == chronological,
                      viewModel.selectedAppFilterKey == expectedFilter,
                      viewModel.sidebarSelection == expectedSidebar else { return }
                jump()
            }
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.25) {
                guard viewModel.chronologicalOrder == chronological,
                      viewModel.selectedAppFilterKey == expectedFilter,
                      viewModel.sidebarSelection == expectedSidebar else { return }
                scrollToLatestPending = false
            }
        }
    }

    private var loadOlderButton: some View {
        HStack {
            Spacer()
            Button {
                triggerLoadMore()
            } label: {
                HStack(spacing: 6) {
                    if viewModel.callsLoading {
                        ProgressView().controlSize(.small)
                    }
                    Text(L10n.text("records.load_more_history", fallback: "Load Earlier Activity"))
                        .font(.system(size: 11.5, weight: .medium))
                }
                .frame(minHeight: 16)
                .padding(.horizontal, 12)
                .padding(.vertical, 5)
            }
            .cbSecondaryButton()
            .controlSize(.small)
            .disabled(viewModel.callsLoading)
            Spacer()
        }
    }
}

// MARK: - AppKit Scroll Observer (Auto-Load Older Logs & Prepend Compensation)

private final class TranscriptScrollController: NSObject {
    weak var scrollView: NSScrollView?
    private weak var observedDocumentView: NSView?
    private var pendingPrependAnchor: (oldDocHeight: CGFloat, oldClipY: CGFloat, oldCallCount: Int)?
    private var lastAutoLoadAt: Date = .distantPast

    var isChronologicalOrder: (() -> Bool)?
    var currentCallCount: (() -> Int)?
    var canAutoLoadOlder: (() -> Bool)?
    var onNearLatestChanged: ((Bool) -> Void)?
    var onAutoLoadOlder: (() -> Void)?

    deinit {
        NotificationCenter.default.removeObserver(self)
    }

    func attach(scrollView candidate: NSScrollView?) {
        let candidateDoc = candidate?.documentView
        guard scrollView !== candidate || observedDocumentView !== candidateDoc else { return }
        NotificationCenter.default.removeObserver(self)
        scrollView = candidate
        observedDocumentView = candidateDoc
        guard let sv = candidate else { return }
        sv.contentView.postsBoundsChangedNotifications = true
        let nc = NotificationCenter.default
        nc.addObserver(self, selector: #selector(handleLiveScroll(_:)), name: NSScrollView.didLiveScrollNotification, object: sv)
        nc.addObserver(self, selector: #selector(handleLiveScroll(_:)), name: NSScrollView.didEndLiveScrollNotification, object: sv)
        nc.addObserver(self, selector: #selector(handleBoundsDidChange(_:)), name: NSView.boundsDidChangeNotification, object: sv.contentView)
        if let doc = candidateDoc {
            doc.postsFrameChangedNotifications = true
            nc.addObserver(self, selector: #selector(handleDocumentFrameDidChange(_:)), name: NSView.frameDidChangeNotification, object: doc)
        }
    }

    func capturePrependAnchor(currentCallCount: Int) {
        guard let sv = scrollView, let doc = sv.documentView else { return }
        pendingPrependAnchor = (oldDocHeight: doc.frame.height, oldClipY: sv.contentView.bounds.origin.y, oldCallCount: currentCallCount)
    }

    func clearPrependAnchor() {
        pendingPrependAnchor = nil
    }

    func markAutoLoadTriggered() {
        lastAutoLoadAt = Date()
    }

    func applyPrependCompensationIfNeeded(currentCallCount: Int) {
        guard let anchor = pendingPrependAnchor,
              currentCallCount > anchor.oldCallCount,
              let sv = scrollView,
              let doc = sv.documentView else { return }
        let newDocH = doc.frame.height
        let delta = newDocH - anchor.oldDocHeight
        guard delta > 1 else { return }
        let clipH = sv.contentView.bounds.height
        let maxY = max(0, newDocH - clipH)
        let targetY = min(max(0, anchor.oldClipY + delta), maxY)
        pendingPrependAnchor = nil
        sv.contentView.scroll(to: NSPoint(x: 0, y: targetY))
        sv.reflectScrolledClipView(sv.contentView)
        DispatchQueue.main.async { [weak self, weak sv] in
            guard let self, let sv, self.pendingPrependAnchor == nil else { return }
            if sv.contentView.bounds.origin.y < targetY - 2 {
                let currentMaxY = max(0, (sv.documentView?.frame.height ?? targetY) - sv.contentView.bounds.height)
                let clampedY = min(targetY, currentMaxY)
                sv.contentView.scroll(to: NSPoint(x: 0, y: clampedY))
                sv.reflectScrolledClipView(sv.contentView)
            }
        }
    }

    @objc private func handleDocumentFrameDidChange(_ notification: Notification) {
        applyPrependCompensationIfNeeded(currentCallCount: currentCallCount?() ?? 0)
    }

    @objc private func handleLiveScroll(_ notification: Notification) {
        evaluateScroll(isLiveNotification: true)
    }

    @objc private func handleBoundsDidChange(_ notification: Notification) {
        evaluateScroll(isLiveNotification: false)
    }

    private func evaluateScroll(isLiveNotification: Bool) {
        guard let sv = scrollView, let doc = sv.documentView else { return }
        let docH = doc.frame.height
        let clipH = sv.contentView.bounds.height
        let clipY = sv.contentView.bounds.origin.y
        let chronological = isChronologicalOrder?() ?? true

        let nearLatest: Bool
        if chronological {
            nearLatest = (docH <= clipH) || ((docH - clipH - clipY) <= 120)
        } else {
            nearLatest = clipY <= 120
        }
        onNearLatestChanged?(nearLatest)

        let isUserEvent: Bool
        if let eventType = NSApp.currentEvent?.type {
            switch eventType {
            case .scrollWheel, .leftMouseDown, .leftMouseDragged, .leftMouseUp, .keyDown:
                isUserEvent = true
            default:
                isUserEvent = false
            }
        } else {
            isUserEvent = false
        }

        guard isLiveNotification || isUserEvent else { return }
        guard canAutoLoadOlder?() == true else { return }
        guard Date().timeIntervalSince(lastAutoLoadAt) >= 0.45 else { return }

        let nearOlderEdge: Bool
        if chronological {
            nearOlderEdge = docH > clipH && clipY <= 72
        } else {
            nearOlderEdge = docH > clipH && (docH - clipH - clipY) <= 72
        }
        if nearOlderEdge {
            onAutoLoadOlder?()
        }
    }
}

private struct TranscriptScrollObserver: NSViewRepresentable {
    let controller: TranscriptScrollController
    let isChronologicalOrder: () -> Bool
    let currentCallCount: () -> Int
    let canAutoLoadOlder: () -> Bool
    let onNearLatestChanged: (Bool) -> Void
    let onAutoLoadOlder: () -> Void

    func makeNSView(context: Context) -> NSView {
        let view = NSView(frame: .zero)
        syncController(for: view)
        return view
    }

    func updateNSView(_ nsView: NSView, context: Context) {
        syncController(for: nsView)
    }

    private func syncController(for view: NSView) {
        controller.isChronologicalOrder = isChronologicalOrder
        controller.currentCallCount = currentCallCount
        controller.canAutoLoadOlder = canAutoLoadOlder
        controller.onNearLatestChanged = onNearLatestChanged
        controller.onAutoLoadOlder = onAutoLoadOlder
        if let sv = view.enclosingScrollView {
            controller.attach(scrollView: sv)
        } else {
            DispatchQueue.main.async { [weak view, weak controller] in
                guard let view, let controller else { return }
                controller.attach(scrollView: view.enclosingScrollView)
            }
        }
    }
}

// MARK: - Agent Turn Section & Inline Tool Step Rows

private struct AgentTurnSection: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.colorScheme) private var colorScheme
    let turn: AgentTurnGroup
    @ObservedObject var viewModel: RecordsViewModel
    let paneWidth: CGFloat

    var body: some View {
        let caller = turn.callerDisplay
        let rawClient = (turn.clientName ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let accountNote = RecordsViewModel.extractClientAccountNote(rawClient)
        let showRawClient = accountNote == nil
            && !rawClient.isEmpty
            && rawClient.lowercased() != caller.label.lowercased()
            && !rawClient.lowercased().hasPrefix("codebridge-embedded-hub")
            && !rawClient.lowercased().hasPrefix("codebridged-hub-link")
        let twoLineHeader = AgentTranscriptLayout.usesTwoLineTurnHeader(paneWidth: paneWidth)
        let hasWorkspace = (turn.workspace?.isEmpty == false) && viewModel.activeSession == nil
        let showHostBadge = (viewModel.availableHostFilters.count > 1) || (turn.hostID?.isEmpty == false && !viewModel.isLocalHost(turn.hostID))
        let hostBadgeLabel = showHostBadge ? viewModel.hostDisplayLabel(for: turn.hostID) : nil
        let hostBadgeIsLocal = viewModel.isLocalHost(turn.hostID)
        let hasSecondaryMeta = (accountNote?.isEmpty == false) || showRawClient || hasWorkspace || (hostBadgeLabel?.isEmpty == false)

        let turnStats = HStack(spacing: 6) {
            Text(L10n.format("records.steps_count", fallback: "%d steps", turn.calls.count))
            if turn.totalTokens > 0 {
                Text("·")
                Text(TokenFormat.compactTokens(turn.totalTokens))
                    .font(.system(size: 10.5, design: .monospaced))
                    .foregroundColor(CBColor.info)
            }
            Text("·")
            Text(RecordsViewModel.formatDuration(turn.totalDurationMS))
                .font(.system(size: 10.5, design: .monospaced))
            Text("·")
            Text(RecordsViewModel.compactDateTime(turn.startedAt))
                .font(.system(size: 10.5, design: .monospaced))
        }
        .font(.system(size: 10.5))
        .foregroundColor(.secondary)
        .monospacedDigit()
        .lineLimit(1)
        .fixedSize(horizontal: true, vertical: false)
        .layoutPriority(1)

        let metadataBadges = Group {
            if let accountNote, !accountNote.isEmpty {
                HStack(spacing: 3.5) {
                    Image(systemName: "tag.fill")
                        .font(.system(size: 8.5, weight: .semibold))
                    Text(accountNote)
                        .font(.system(size: 10, weight: .semibold))
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                .foregroundColor(caller.tintColor)
                .padding(.horizontal, 6)
                .padding(.vertical, 1.5)
                .background(
                    Capsule(style: .continuous)
                        .fill(caller.tintColor.opacity(0.14))
                )
            } else if showRawClient {
                Text(rawClient)
                    .font(.system(size: 10.5, design: .monospaced))
                    .foregroundColor(.secondary)
                    .lineLimit(1)
                    .truncationMode(.tail)
            }

            if let hostBadgeLabel, !hostBadgeLabel.isEmpty {
                HStack(spacing: 3.5) {
                    Image(systemName: hostBadgeIsLocal ? "laptopcomputer" : "server.rack")
                        .font(.system(size: 8.5, weight: .semibold))
                    Text(hostBadgeLabel)
                        .font(.system(size: 10, weight: .semibold))
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
                .foregroundColor(hostBadgeIsLocal ? CBColor.info : CBColor.purple)
                .padding(.horizontal, 6)
                .padding(.vertical, 1.5)
                .background(
                    Capsule(style: .continuous)
                        .fill((hostBadgeIsLocal ? CBColor.info : CBColor.purple).opacity(0.14))
                )
            }

            if let ws = turn.workspace, !ws.isEmpty, viewModel.activeSession == nil {
                Text(ws)
                    .font(.system(size: 10.5, weight: .medium))
                    .foregroundColor(.secondary)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 1.5)
                    .background(
                        RoundedRectangle(cornerRadius: 4, style: .continuous)
                            .fill(Color.secondary.opacity(0.10))
                    )
            }
        }

        VStack(alignment: .leading, spacing: 0) {
            // Turn author & timestamp header (switches to 2 lines in narrow panes so pills never collapse)
            VStack(alignment: .leading, spacing: 5) {
                HStack(spacing: 8) {
                    ZStack {
                        Circle()
                            .fill(caller.tintColor.opacity(0.15))
                            .frame(width: 22, height: 22)
                        Image(systemName: caller.symbolName)
                            .font(.system(size: 10.5, weight: .semibold))
                            .foregroundColor(caller.tintColor)
                    }

                    Text(caller.label)
                        .font(.system(size: 12.5, weight: .semibold))
                        .foregroundColor(.primary)
                        .lineLimit(1)
                        .fixedSize(horizontal: true, vertical: false)

                    if !twoLineHeader {
                        metadataBadges
                        Spacer(minLength: 8)
                    } else {
                        Spacer(minLength: 6)
                    }

                    turnStats
                }

                if twoLineHeader && hasSecondaryMeta {
                    HStack(spacing: 6) {
                        metadataBadges
                        Spacer(minLength: 0)
                    }
                    .padding(.leading, 30)
                }
            }
            .padding(.bottom, 10)

            // Vertical timeline steps connected by a hairline rail
            VStack(alignment: .leading, spacing: 0) {
                ForEach(Array(turn.calls.enumerated()), id: \.element.call_id) { idx, item in
                    AgentToolStepRow(
                        item: item,
                        isFirstInTurn: idx == 0,
                        isLastInTurn: idx == turn.calls.count - 1,
                        isExpanded: viewModel.expandedCallIDs.contains(item.call_id),
                        detail: viewModel.detailsByID[item.call_id],
                        isLoadingDetail: viewModel.loadingDetailIDs.contains(item.call_id),
                        detailError: viewModel.detailErrorsByID[item.call_id],
                        paneWidth: paneWidth,
                        onToggle: {
                            CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                                viewModel.toggleCallExpanded(item.call_id)
                            }
                        },
                        onRetryDetail: {
                            viewModel.ensureDetailLoaded(item.call_id, force: true)
                        },
                        onDelete: {
                            viewModel.deleteToolCall(item.call_id)
                        }
                    )
                }
            }
            .padding(.leading, 4)
        }
        .padding(12)
        .background {
            let shape = RoundedRectangle(cornerRadius: 16, style: .continuous)
            if reduceTransparency {
                shape.fill(CBColor.canvas)
            } else {
                shape.fill(colorScheme == .dark ? Color.white.opacity(0.068) : Color.white.opacity(0.76))
            }
        }
        .overlay(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .strokeBorder(
                    CBColor.topRimGradient(contrast: contrast, colorScheme: colorScheme),
                    lineWidth: contrast == .increased ? 1.2 : 0.9
                )
        )
        .shadow(
            color: CBColor.cardShadow(contrast: contrast, colorScheme: colorScheme),
            radius: 10,
            x: 0,
            y: 3
        )
    }
}

private struct AgentToolStepRow: View {
    let item: RuntimeToolCallSummary
    let isFirstInTurn: Bool
    let isLastInTurn: Bool
    let isExpanded: Bool
    let detail: RuntimeToolCallDetail?
    let isLoadingDetail: Bool
    let detailError: String?
    let paneWidth: CGFloat
    let onToggle: () -> Void
    let onRetryDetail: () -> Void
    let onDelete: () -> Void

    @State private var isHovering = false
    @State private var isDeleteHovering = false
    @State private var showArgsJSON = false
    @State private var wrapLines = true
    @State private var copiedKind: String?

    var body: some View {
        let statusColor = RecordsViewModel.statusColor(item.status)
        let verb = ToolCategory.actionVerb(for: item.tool_name)
        let targetText = displayTarget(for: item)
        let showToolBadge = AgentTranscriptLayout.showsToolBadge(paneWidth: paneWidth)

        HStack(alignment: .top, spacing: 8) {
            // Timeline node; hairline connectors are rendered in the background so they
            // never expand row height inside the non-lazy transcript VStack.
            statusGlyph(status: item.status, color: statusColor)
                .frame(width: 16, height: 16)
                .padding(.top, 7)

            // Step row + optional expanded inline transcript drawer
            VStack(alignment: .leading, spacing: 6) {
                HStack(alignment: .center, spacing: 6) {
                    Button(action: onToggle) {
                        VStack(alignment: .leading, spacing: 3) {
                            HStack(spacing: 6) {
                                Text(verb)
                                    .font(.system(size: 12.5, weight: .semibold))
                                    .foregroundColor(item.status == "ok" ? .primary : statusColor)
                                    .fixedSize()
                                    .layoutPriority(2)

                                if !targetText.isEmpty {
                                    Text(targetText)
                                        .font(.system(size: 12, design: item.tool_name == "bash" ? .monospaced : .default))
                                        .foregroundColor(.primary.opacity(0.84))
                                        .lineLimit(1)
                                        .truncationMode(.middle)
                                        .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
                                        .layoutPriority(0)
                                } else {
                                    Spacer(minLength: 4)
                                }

                                if showToolBadge {
                                    Text(item.tool_name)
                                        .font(.system(size: 10, design: .monospaced))
                                        .foregroundColor(.secondary)
                                        .lineLimit(1)
                                        .padding(.horizontal, 5)
                                        .padding(.vertical, 1.5)
                                        .background(
                                            RoundedRectangle(cornerRadius: 4, style: .continuous)
                                                .fill(Color.secondary.opacity(0.10))
                                        )
                                        .fixedSize(horizontal: true, vertical: false)
                                }

                                if item.est_total_tokens > 0 {
                                    Text(TokenFormat.compactTokens(item.est_total_tokens))
                                        .font(.system(size: 10, design: .monospaced))
                                        .foregroundColor(CBColor.info.opacity(0.9))
                                        .monospacedDigit()
                                        .lineLimit(1)
                                        .frame(minWidth: 52, alignment: .trailing)
                                        .fixedSize(horizontal: true, vertical: false)
                                }

                                Text(RecordsViewModel.formatDuration(item.duration_ms))
                                    .font(.system(size: 10.5, design: .monospaced))
                                    .foregroundColor(RecordsViewModel.latencyColor(item.duration_ms))
                                    .monospacedDigit()
                                    .lineLimit(1)
                                    .frame(minWidth: 40, alignment: .trailing)
                                    .fixedSize(horizontal: true, vertical: false)

                                Text(RecordsViewModel.shortTime(item.at))
                                    .font(.system(size: 10, design: .monospaced))
                                    .foregroundColor(.secondary.opacity(0.75))
                                    .monospacedDigit()
                                    .lineLimit(1)
                                    .frame(minWidth: 48, alignment: .trailing)
                                    .fixedSize(horizontal: true, vertical: false)
                            }
                            .frame(minHeight: 20)

                            // Inline error preview even when collapsed so failures stand out immediately
                            if !isExpanded && item.status != "ok", let preview = item.result_preview, !preview.isEmpty {
                                Text(preview)
                                    .font(.system(size: 11, design: .monospaced))
                                    .foregroundColor(statusColor.opacity(0.92))
                                    .lineLimit(1)
                                    .truncationMode(.tail)
                            }
                        }
                        .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
                        .clipped()
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
                    .clipped()

                    // Fixed-size delete slot prevents horizontal & vertical jitter on hover
                    Button(role: .destructive, action: onDelete) {
                        Image(systemName: "trash")
                            .font(.system(size: 10.5))
                            .foregroundColor(isDeleteHovering ? CBColor.danger : .secondary)
                            .frame(width: 20, height: 20)
                            .background(
                                Circle()
                                    .fill(isDeleteHovering ? CBColor.danger.opacity(0.14) : Color.clear)
                            )
                            .contentShape(Circle())
                    }
                    .buttonStyle(.plain)
                    .fixedSize()
                    .layoutPriority(2)
                    .opacity(isHovering ? 1 : 0)
                    .allowsHitTesting(isHovering)
                    .cbHover($isDeleteHovering)
                    .help(L10n.text("records.delete_entry.menu", fallback: "Delete Log Entry"))
                    .accessibilityLabel(L10n.text("records.delete_entry.menu", fallback: "Delete Log Entry"))

                    Button(action: onToggle) {
                        Image(systemName: isExpanded ? "chevron.down" : "chevron.right")
                            .font(.system(size: 9.5, weight: .semibold))
                            .foregroundColor(.secondary.opacity(0.7))
                            .frame(width: 14, height: 20)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .fixedSize()
                    .layoutPriority(2)
                    .accessibilityHidden(true)
                }
                .padding(.horizontal, 8)
                .padding(.vertical, 5)
                .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
                .background(
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .fill(
                            isExpanded
                                ? CBColor.surface.opacity(0.75)
                                : (isHovering ? CBColor.surface.opacity(0.55) : Color.clear)
                        )
                )
                .contentShape(Rectangle())
                .cbHover($isHovering)
                .contextMenu {
                    Button {
                        RecordsViewModel.copyToPasteboard(item.tool_name)
                    } label: {
                        Label(L10n.text("records.copy_tool_name", fallback: "Copy Tool Name"), systemImage: "doc.on.doc")
                    }
                    Divider()
                    Button(role: .destructive, action: onDelete) {
                        Label(L10n.text("records.delete_entry.menu", fallback: "Delete Log Entry"), systemImage: "trash")
                    }
                }

                if isExpanded {
                    expandedDrawer
                        .padding(.leading, 4)
                        .padding(.bottom, 10)
                        .transition(.opacity)
                }
            }
            .padding(.bottom, isExpanded ? 4 : 3)
        }
        .background(alignment: .topLeading) {
            ZStack(alignment: .topLeading) {
                if !isFirstInTurn {
                    Rectangle()
                        .fill(Color(nsColor: .separatorColor).opacity(0.45))
                        .frame(width: 1, height: 6)
                        .padding(.leading, 7.5)
                }
                if !isLastInTurn || isExpanded {
                    Rectangle()
                        .fill(Color(nsColor: .separatorColor).opacity(0.45))
                        .frame(width: 1)
                        .padding(.leading, 7.5)
                        .padding(.top, 24)
                        .padding(.bottom, isLastInTurn ? 14 : 0)
                }
            }
            .allowsHitTesting(false)
        }
    }

    @ViewBuilder
    private func statusGlyph(status: String, color: Color) -> some View {
        switch status {
        case "ok", "completed":
            Image(systemName: "checkmark.circle.fill")
                .font(.system(size: 12))
                .foregroundColor(color.opacity(0.85))
        case "error", "failed":
            Image(systemName: "xmark.circle.fill")
                .font(.system(size: 12))
                .foregroundColor(color)
        case "denied", "cancelled":
            Image(systemName: "slash.circle.fill")
                .font(.system(size: 12))
                .foregroundColor(color)
        case "approval_required":
            Image(systemName: "exclamationmark.circle.fill")
                .font(.system(size: 12))
                .foregroundColor(color)
        default:
            Circle()
                .fill(color)
                .frame(width: 7, height: 7)
        }
    }

    private func displayTarget(for item: RuntimeToolCallSummary) -> String {
        if let target = item.target_summary, !target.isEmpty {
            return target
        }
        if let preview = item.args_preview, !preview.isEmpty, preview != "{}" {
            return preview
        }
        return ""
    }

    @ViewBuilder
    private var expandedDrawer: some View {
        if isLoadingDetail && detail == nil {
            HStack(spacing: 8) {
                ProgressView().controlSize(.small)
                Text(L10n.text("common.loading", fallback: "Loading…"))
                    .font(.system(size: 11.5))
                    .foregroundColor(.secondary)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 10)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(drawerSurface)
        } else if let err = detailError, detail == nil {
            HStack(spacing: 8) {
                Image(systemName: "exclamationmark.triangle.fill")
                    .foregroundColor(.red)
                    .font(.system(size: 12))
                Text(err)
                    .font(.system(size: 11.5))
                    .foregroundColor(.primary)
                Spacer()
                Button(L10n.text("common.refresh", fallback: "Retry"), action: onRetryDetail)
                    .controlSize(.mini)
            }
            .padding(10)
            .background(drawerSurface)
        } else if let detail {
            let cmdInfo = RecordsViewModel.extractPrimaryCommand(from: detail.args_json)
            let hasOutput = !detail.result_summary.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            let showingArgs = showArgsJSON || !hasOutput

            VStack(alignment: .leading, spacing: 0) {
                // Terminal command header when applicable
                if let command = cmdInfo.command, !command.isEmpty {
                    VStack(alignment: .leading, spacing: 2) {
                        HStack(alignment: .top, spacing: 6) {
                            Text("$")
                                .font(.system(size: 11.5, weight: .bold, design: .monospaced))
                                .foregroundColor(.secondary)
                            Text(command)
                                .font(.system(size: 11.5, weight: .medium, design: .monospaced))
                                .foregroundColor(.primary)
                                .textSelection(.enabled)
                        }
                        if let cwd = cmdInfo.cwd, !cwd.isEmpty {
                            Text(cwd)
                                .font(.system(size: 10, design: .monospaced))
                                .foregroundColor(.secondary.opacity(0.8))
                                .padding(.leading, 14)
                                .textSelection(.enabled)
                        }
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Color(nsColor: .controlBackgroundColor).opacity(0.6))

                    Divider()
                }

                // Inline error callout for non-OK calls
                if detail.status != "ok", let errMsg = detail.error_message, !errMsg.isEmpty {
                    let sColor = RecordsViewModel.statusColor(detail.status)
                    HStack(alignment: .top, spacing: 8) {
                        Image(systemName: "exclamationmark.octagon.fill")
                            .font(.system(size: 12))
                            .foregroundColor(sColor)
                            .padding(.top, 1)
                        VStack(alignment: .leading, spacing: 2) {
                            if let cat = detail.error_category, !cat.isEmpty {
                                Text(cat)
                                    .font(.system(size: 11, weight: .semibold, design: .monospaced))
                                    .foregroundColor(sColor)
                            }
                            Text(errMsg)
                                .font(.system(size: 11.5))
                                .foregroundColor(.primary)
                                .textSelection(.enabled)
                        }
                        Spacer(minLength: 0)
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .background(sColor.opacity(0.08))

                    Divider()
                }

                // Slim control strip inside drawer: Output vs Args JSON + Wrap + Copy
                HStack(spacing: 8) {
                    if hasOutput {
                        drawerTabButton(
                            title: L10n.text("records.drawer.output", fallback: "Output"),
                            badge: detail.result_truncated ? L10n.text("records.truncated_badge", fallback: "Truncated") : nil,
                            active: !showingArgs
                        ) {
                            showArgsJSON = false
                        }
                    }

                    drawerTabButton(
                        title: L10n.text("records.drawer.input", fallback: "Arguments"),
                        badge: detail.args_truncated ? L10n.text("records.truncated_badge", fallback: "Truncated") : nil,
                        active: showingArgs
                    ) {
                        showArgsJSON = true
                    }

                    Spacer()

                    let activePayload = showingArgs
                        ? (detail.args_json.isEmpty ? "{}" : detail.args_json)
                        : detail.result_summary
                    let activeBytes = showingArgs
                        ? (detail.args_bytes > 0 ? detail.args_bytes : activePayload.utf8.count)
                        : (detail.result_bytes > 0 ? detail.result_bytes : activePayload.utf8.count)
                    let activeTokens = showingArgs ? detail.est_args_tokens : detail.est_result_tokens

                    Text(
                        activeTokens > 0
                            ? "\(TokenFormat.bytes(activeBytes)) · \(TokenFormat.compactTokens(activeTokens))"
                            : TokenFormat.bytes(activeBytes)
                    )
                    .font(.system(size: 10, design: .monospaced))
                    .foregroundColor(.secondary)
                    .monospacedDigit()

                    Button {
                        wrapLines.toggle()
                    } label: {
                        Image(systemName: wrapLines ? "text.alignleft" : "arrow.left.and.right.text.vertical")
                            .font(.system(size: 10.5))
                            .foregroundColor(.secondary)
                            .frame(width: 24, height: 24)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.borderless)
                    .help(L10n.text("records.toggle_wrap", fallback: "Toggle line wrap"))
                    .accessibilityLabel(L10n.text("records.toggle_wrap", fallback: "Toggle line wrap"))

                    Button {
                        RecordsViewModel.copyToPasteboard(activePayload)
                        copiedKind = "active"
                        DispatchQueue.main.asyncAfter(deadline: .now() + 1.4) { copiedKind = nil }
                    } label: {
                        HStack(spacing: 3) {
                            Image(systemName: copiedKind == "active" ? "checkmark" : "doc.on.doc")
                                .font(.system(size: 10))
                            Text(
                                copiedKind == "active"
                                    ? L10n.text("records.copied", fallback: "Copied")
                                    : L10n.text("records.copy", fallback: "Copy")
                            )
                            .font(.system(size: 10.5, weight: .medium))
                        }
                        .foregroundColor(.secondary)
                    }
                    .buttonStyle(.borderless)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
                .background(Color(nsColor: .controlBackgroundColor).opacity(0.35))

                Divider()

                // Code / Diff / JSON content block
                let contentText = showingArgs
                    ? (detail.args_json.isEmpty ? "{}" : detail.args_json)
                    : detail.result_summary

                TranscriptCodeBlock(
                    text: contentText,
                    wrapLines: wrapLines,
                    highlightDiffAndStatus: !showingArgs
                )

                Divider()

                // Quiet single-line metadata footer
                HStack(spacing: 8) {
                    Text(detail.call_id)
                        .font(.system(size: 10, design: .monospaced))
                        .foregroundColor(.secondary)
                        .textSelection(.enabled)
                    Text("·")
                        .foregroundColor(.secondary.opacity(0.6))
                    Text(L10n.date(detail.at))
                        .font(.system(size: 10))
                        .foregroundColor(.secondary)
                    if let client = detail.client_name, !client.isEmpty {
                        Text("·")
                            .foregroundColor(.secondary.opacity(0.6))
                        Text(client)
                            .font(.system(size: 10, design: .monospaced))
                            .foregroundColor(.secondary)
                    }
                    if detail.est_total_tokens > 0 {
                        Text("·")
                            .foregroundColor(.secondary.opacity(0.6))
                        Text(
                            L10n.format(
                                "records.drawer.payload_breakdown",
                                fallback: "In %@ (~%@) · Out %@ (~%@)",
                                TokenFormat.bytes(detail.args_bytes),
                                TokenFormat.tokens(detail.est_args_tokens),
                                TokenFormat.bytes(detail.result_bytes),
                                TokenFormat.tokens(detail.est_result_tokens)
                            )
                        )
                        .font(.system(size: 10, design: .monospaced))
                        .foregroundColor(.secondary)
                    }
                    Spacer()
                    Button {
                        let full = """
                        Tool: \(detail.tool_name)
                        Call ID: \(detail.call_id)
                        Status: \(detail.status) (\(RecordsViewModel.formatDuration(detail.duration_ms)))
                        Time: \(detail.at)
                        Caller: \(detail.caller_class) \(detail.principal_id.map { "[\($0)]" } ?? "") \(detail.client_name ?? "")
                        MCP Payload (est.): args \(TokenFormat.bytes(detail.args_bytes)) (~\(detail.est_args_tokens) tok), result \(TokenFormat.bytes(detail.result_bytes)) (~\(detail.est_result_tokens) tok)

                        --- Arguments ---
                        \(detail.args_json)

                        --- Output ---
                        \(detail.result_summary)
                        """
                        RecordsViewModel.copyToPasteboard(full)
                        copiedKind = "full"
                        DispatchQueue.main.asyncAfter(deadline: .now() + 1.4) { copiedKind = nil }
                    } label: {
                        Text(
                            copiedKind == "full"
                                ? L10n.text("records.copied", fallback: "Copied")
                                : L10n.text("records.copy_all", fallback: "Copy Record")
                        )
                        .font(.system(size: 10, weight: .medium))
                        .foregroundColor(.secondary)
                    }
                    .buttonStyle(.borderless)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 5)
                .background(Color(nsColor: .controlBackgroundColor).opacity(0.25))
            }
            .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
            .background(drawerSurface)
        }
    }

    private func drawerTabButton(title: String, badge: String?, active: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 5) {
                Text(title)
                    .font(.system(size: 11, weight: active ? .semibold : .regular))
                    .foregroundColor(active ? .primary : .secondary)
                if let badge {
                    Text(badge)
                        .font(.system(size: 9.5, weight: .medium))
                        .foregroundColor(.orange)
                }
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .background(
                RoundedRectangle(cornerRadius: 5, style: .continuous)
                    .fill(active ? Color.secondary.opacity(0.16) : Color.clear)
            )
        }
        .buttonStyle(.plain)
    }

    private var drawerSurface: some View {
        RoundedRectangle(cornerRadius: 8, style: .continuous)
            .fill(Color(nsColor: .textBackgroundColor))
            .overlay(
                RoundedRectangle(cornerRadius: 8, style: .continuous)
                    .stroke(Color(nsColor: .separatorColor).opacity(0.65), lineWidth: 0.8)
            )
    }
}

// MARK: - Syntax-Tinted Transcript Output Block

private struct TranscriptCodeBlock: View {
    let text: String
    let wrapLines: Bool
    let highlightDiffAndStatus: Bool

    var body: some View {
        let lines = text.components(separatedBy: "\n")
        // Use fast single-Text path for very long outputs (>250 lines) to stay smooth.
        let useLineTint = highlightDiffAndStatus && lines.count <= 250 && hasHighlightableLines(lines)

        Group {
            if useLineTint {
                ScrollView(wrapLines ? .vertical : [.vertical, .horizontal], showsIndicators: true) {
                    VStack(alignment: .leading, spacing: 1) {
                        ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                            tintedLineView(line)
                        }
                    }
                    .padding(10)
                    .frame(maxWidth: wrapLines ? .infinity : nil, alignment: .leading)
                }
                .frame(maxHeight: 380)
            } else if wrapLines {
                ScrollView(.vertical, showsIndicators: true) {
                    Text(text)
                        .font(.system(size: 11.5, design: .monospaced))
                        .foregroundColor(.primary)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .textSelection(.enabled)
                        .padding(10)
                }
                .frame(maxHeight: 380)
            } else {
                ScrollView([.vertical, .horizontal], showsIndicators: true) {
                    Text(text)
                        .font(.system(size: 11.5, design: .monospaced))
                        .foregroundColor(.primary)
                        .fixedSize(horizontal: true, vertical: false)
                        .textSelection(.enabled)
                        .padding(10)
                }
                .frame(maxHeight: 380)
            }
        }
    }

    private func hasHighlightableLines(_ lines: [String]) -> Bool {
        for line in lines {
            if line.hasPrefix("+") || line.hasPrefix("-") || line.hasPrefix("@@") || line.hasPrefix("## ")
                || line.hasPrefix("[PASS]") || line.hasPrefix("[FAIL") || line.hasPrefix("ERROR:") {
                return true
            }
        }
        return false
    }

    @ViewBuilder
    private func tintedLineView(_ line: String) -> some View {
        let (fg, bg, weight) = lineStyle(line)
        Text(line.isEmpty ? " " : line)
            .font(.system(size: 11.5, weight: weight, design: .monospaced))
            .foregroundColor(fg)
            .frame(maxWidth: wrapLines ? .infinity : nil, alignment: .leading)
            .fixedSize(horizontal: !wrapLines, vertical: false)
            .padding(.horizontal, bg == .clear ? 0 : 4)
            .background(bg)
            .textSelection(.enabled)
    }

    private func lineStyle(_ line: String) -> (Color, Color, Font.Weight) {
        if line.hasPrefix("[PASS]") {
            return (CBColor.positive, CBColor.positive.opacity(0.08), .medium)
        }
        if line.hasPrefix("[FAIL") || line.hasPrefix("[TIMEOUT]") || line.hasPrefix("ERROR:") {
            return (CBColor.danger, CBColor.danger.opacity(0.10), .medium)
        }
        if line.hasPrefix("@@") {
            return (Color.accentColor, Color.accentColor.opacity(0.07), .medium)
        }
        if line.hasPrefix("## ") {
            return (.primary, Color.clear, .semibold)
        }
        if line.hasPrefix("+") && !line.hasPrefix("+++") {
            return (CBColor.positive, CBColor.positive.opacity(0.09), .regular)
        }
        if line.hasPrefix("-") && !line.hasPrefix("---") {
            return (CBColor.danger, CBColor.danger.opacity(0.09), .regular)
        }
        return (.primary, .clear, .regular)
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
