import CodeBridgeIPC
import SwiftUI

/// Dedicated sidebar section for managing the Embedded Multi-PC Hub:
/// pairing codes, host custom display names & remarks, online status,
/// jumping to host-filtered session logs, and revoking remote peers.
struct DesktopHubPane: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel
    @State private var editingHost: EmbeddedHubPeerHost?
    @State private var editNameInput: String = ""
    @State private var editNoteInput: String = ""
    @State private var editError: String?
    @State private var savingEdit = false
    @State private var pendingRevokeHost: EmbeddedHubPeerHost?

    private var embeddedStatus: EmbeddedHubStatusResult? {
        viewModel.embeddedHubStatus
    }

    private var hubRunning: Bool {
        embeddedStatus?.running == true
    }

    private var peerModeEnabled: Bool {
        embeddedStatus?.accept_peers == true
    }

    private var hosts: [EmbeddedHubPeerHost] {
        viewModel.hubManagedHosts
    }

    private var onlineCount: Int {
        viewModel.hubOnlineHostCount
    }

    var body: some View {
        ScrollView {
            CBAdaptiveCanvas(maxWidth: 1360, horizontalPadding: 28, verticalPadding: 20) {
                LazyVStack(alignment: .leading, spacing: 16) {
                    CBPaneHeader(
                        title: L10n.text("desktop.hub.manage.title", fallback: "Hub Management"),
                        subtitle: L10n.text(
                            "desktop.hub.manage.subtitle",
                            fallback: "Manage this Mac and paired peer hosts, customize host names and remarks, and jump directly to host-filtered session logs."
                        )
                    ) {
                        HStack(spacing: 8) {
                            CBStatusBadge(
                                text: hubRunning
                                    ? L10n.format("desktop.hub.manage.status_online", fallback: "%d online", onlineCount)
                                    : L10n.text("desktop.hub.manage.status_stopped", fallback: "Hub Stopped"),
                                tint: hubRunning ? CBColor.positive : CBColor.neutral
                            )
                            if hubRunning && peerModeEnabled {
                                Button {
                                    viewModel.createEmbeddedPeerEnrollment()
                                } label: {
                                    if viewModel.embeddedPeerBusy {
                                        ProgressView().controlSize(.small)
                                    } else {
                                        Label(
                                            L10n.text("desktop.hub.embedded.peers.generate_code", fallback: "Generate Pairing Code"),
                                            systemImage: "qrcode"
                                        )
                                        .font(.system(size: 11.5))
                                    }
                                }
                                .cbPrimaryButton()
                                .controlSize(.small)
                                .disabled(viewModel.embeddedPeerBusy)
                            }
                            Button {
                                viewModel.refresh(section: .hub)
                            } label: {
                                Image(systemName: "arrow.clockwise")
                                    .font(.system(size: 11.5))
                            }
                            .cbIconGlassButton()
                            .controlSize(.small)
                            .disabled(viewModel.embeddedHubLoading || viewModel.embeddedPeerBusy)
                            .accessibilityLabel(L10n.text("common.refresh", fallback: "Refresh"))
                            .help(L10n.text("common.refresh", fallback: "Refresh"))
                        }
                    }

                    if let err = viewModel.embeddedHubError, !err.isEmpty {
                        InlineStatusBanner(text: err, isError: true) {
                            viewModel.embeddedHubError = nil
                        }
                    }

                    if let fb = viewModel.embeddedPeerFeedback, !fb.isEmpty {
                        InlineStatusBanner(text: fb, isError: viewModel.embeddedPeerFeedbackIsError) {
                            viewModel.embeddedPeerFeedback = nil
                        }
                    }

                    if let code = viewModel.latestEmbeddedPeerEnrollCode, !code.isEmpty, let status = embeddedStatus {
                        oneTimePairingCodeBanner(code: code, status: status)
                    }

                    if !hubRunning || !peerModeEnabled {
                        hubSetupNoticeCard
                    }

                    managedHostsCard

                    outboundHubLinkSummaryCard
                }
            }
        }
        .sheet(item: $editingHost) { host in
            hostEditSheet(for: host)
        }
        .alert(
            L10n.text("desktop.hub.host.revoke.confirm_title", fallback: "Revoke Peer Host?"),
            isPresented: Binding(
                get: { pendingRevokeHost != nil },
                set: { if !$0 { pendingRevokeHost = nil } }
            ),
            presenting: pendingRevokeHost
        ) { host in
            Button(L10n.text("common.cancel", fallback: "Cancel"), role: .cancel) {
                pendingRevokeHost = nil
            }
            Button(L10n.text("desktop.hub.embedded.peers.revoke", fallback: "Revoke"), role: .destructive) {
                let targetID = host.host_id
                pendingRevokeHost = nil
                viewModel.revokeEmbeddedPeer(hostID: targetID)
            }
        } message: { host in
            Text(
                L10n.format(
                    "desktop.hub.host.revoke.confirm_message",
                    fallback: "Revoke \"%@\" (%@)? Its device credential will be deleted and its active connection will be disconnected immediately.",
                    host.name,
                    host.host_id
                )
            )
        }
    }

    private func oneTimePairingCodeBanner(code: String, status: EmbeddedHubStatusResult) -> some View {
        let resolvedURL = (viewModel.latestEmbeddedPeerEnrollHubURL?.isEmpty == false ? viewModel.latestEmbeddedPeerEnrollHubURL : nil)
            ?? status.public_url
            ?? status.effective_addr.map { "http://\($0)" }
            ?? "https://cb.example.com"
        let linuxCmd = "codebridged hub-link enroll -hub-url \(resolvedURL) -code \(code)"
        return VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 10) {
                Image(systemName: "key.fill")
                    .foregroundStyle(CBColor.warning)
                Text(L10n.text("desktop.hub.embedded.peers.one_time_code", fallback: "One-Time Pairing Code"))
                    .font(.system(size: 12, weight: .semibold))
                Spacer(minLength: 8)
                CBCopyableChip(value: code, maxWidth: 300)
                Button {
                    viewModel.dismissLatestEmbeddedPeerEnrollCode()
                } label: {
                    Label(
                        L10n.text("desktop.credentials.confirm_hide", fallback: "I've Saved It"),
                        systemImage: "checkmark.circle.fill"
                    )
                    .font(.system(size: 11, weight: .medium))
                }
                .cbSecondaryButton()
                .controlSize(.small)
            }
            if let exp = viewModel.latestEmbeddedPeerEnrollExpiresAt, !exp.isEmpty {
                Text(L10n.format("desktop.hub.embedded.peers.expires_at", fallback: "Expires: %@", exp))
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
            }
            HStack(spacing: 8) {
                Text(L10n.text("desktop.hub.embedded.peers.linux_cmd_label", fallback: "Linux / ARM CLI:"))
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                CBCopyableChip(value: linuxCmd, maxWidth: 520)
            }
        }
        .padding(12)
        .background(
            RoundedRectangle(cornerRadius: 10, style: .continuous)
                .fill(CBColor.warning.opacity(0.09))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 10, style: .continuous)
                .strokeBorder(CBColor.warning.opacity(0.28), lineWidth: 0.75)
        )
    }

    private var hubSetupNoticeCard: some View {
        CBCard(
            title: !hubRunning
                ? L10n.text("desktop.hub.manage.notice_stopped_title", fallback: "Embedded HTTP MCP Server Is Stopped")
                : L10n.text("desktop.hub.manage.notice_peers_off_title", fallback: "Multi-PC Peer Mode Is Disabled"),
            subtitle: !hubRunning
                ? L10n.text(
                    "desktop.hub.manage.notice_stopped_body",
                    fallback: "Start the built-in HTTP MCP server in Connections to host this Hub and accept remote machines."
                )
                : L10n.text(
                    "desktop.hub.manage.notice_peers_off_body",
                    fallback: "Enable Peer Hub in Connections → HTTP MCP → Advanced Server Options to mint pairing codes for Linux ARM, Windows, or other Macs."
                ),
            icon: "exclamationmark.triangle",
            iconTint: CBColor.warning
        ) {
            Button(L10n.text("desktop.hub.manage.open_connections", fallback: "Open HTTP MCP Settings")) {
                viewModel.openConnections(tab: .embeddedHTTP)
            }
            .cbSecondaryButton()
            .controlSize(.small)
        } content: {
            EmptyView()
        }
    }

    private var managedHostsCard: some View {
        CBCard(
            title: L10n.text("desktop.hub.manage.hosts_title", fallback: "Managed Hosts"),
            subtitle: L10n.text(
                "desktop.hub.manage.hosts_subtitle",
                fallback: "Custom names and remarks are saved on this Hub and survive peer reconnects."
            ),
            icon: "point.3.connected.trianglepath.dotted",
            iconTint: CBColor.purple
        ) {
            if let status = embeddedStatus, let hubID = status.local_hub_id, !hubID.isEmpty {
                CBCopyableChip("Hub", value: hubID, maxWidth: 200)
            }
        } content: {
            if hosts.isEmpty {
                Text(L10n.text(
                    "desktop.hub.embedded.peers.empty",
                    fallback: "No hosts available yet. Start the Embedded HTTP MCP server or generate a pairing code to enroll another machine."
                ))
                .font(.system(size: 12.5))
                .foregroundStyle(.secondary)
                .padding(.vertical, 6)
            } else {
                VStack(spacing: 0) {
                    ForEach(Array(hosts.enumerated()), id: \.element.id) { idx, host in
                        managedHostRow(host)
                        if idx < hosts.count - 1 {
                            Divider().opacity(0.55)
                        }
                    }
                }
            }
        }
    }

    private func managedHostRow(_ host: EmbeddedHubPeerHost) -> some View {
        let reported = (host.reported_name ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let showReportedDiff = !reported.isEmpty && reported != host.name
        let noteText = (host.note ?? "").trimmingCharacters(in: .whitespacesAndNewlines)

        return HStack(alignment: .center, spacing: 12) {
            CBIconBadge(
                systemName: host.is_local ? "laptopcomputer" : "server.rack",
                tint: host.online ? (host.is_local ? CBColor.info : CBColor.purple) : CBColor.neutral,
                size: 32,
                symbolSize: 14,
                style: .tinted
            )

            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 6) {
                    Text(host.name)
                        .font(.system(size: 13.5, weight: .semibold))
                        .foregroundStyle(.primary)
                        .lineLimit(1)
                    if host.is_local {
                        Text(L10n.text("desktop.hub.host.local_badge", fallback: "This Mac"))
                            .font(.system(size: 10, weight: .semibold))
                            .foregroundStyle(CBColor.info)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 1.5)
                            .background(Capsule().fill(CBColor.info.opacity(0.14)))
                    }
                    CBStatusBadge(
                        text: host.online
                            ? L10n.text("desktop.hub.embedded.peers.online", fallback: "Online")
                            : L10n.text("desktop.hub.embedded.peers.offline", fallback: "Offline"),
                        tint: host.online ? CBColor.positive : CBColor.neutral
                    )
                    Text(host.host_id)
                        .font(.system(size: 10.5, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }

                if showReportedDiff {
                    Text(L10n.format("desktop.hub.host.reported_name_fmt", fallback: "Reported hostname: %@", reported))
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }

                if !noteText.isEmpty {
                    HStack(spacing: 5) {
                        Image(systemName: "tag.fill")
                            .font(.system(size: 9))
                            .foregroundStyle(CBColor.purple)
                        Text(noteText)
                            .font(.system(size: 11.5))
                            .foregroundStyle(.primary.opacity(0.86))
                            .lineLimit(2)
                    }
                }

                HStack(spacing: 8) {
                    if let os = host.os, !os.isEmpty {
                        let arch = host.arch ?? ""
                        Text(arch.isEmpty ? os : "\(os)/\(arch)")
                            .font(.system(size: 10.5, design: .monospaced))
                            .foregroundStyle(.secondary)
                    }
                    if let ver = host.daemon_version, !ver.isEmpty {
                        Text("v\(ver)")
                            .font(.system(size: 10.5, design: .monospaced))
                            .foregroundStyle(.secondary)
                    }
                    Text(L10n.format("desktop.hub.embedded.peers.tools_count", fallback: "%d tools", host.tool_count))
                        .font(.system(size: 10.5))
                        .foregroundStyle(.secondary)
                    capabilityPills(host.capabilities)
                }
            }

            Spacer(minLength: 8)

            HStack(spacing: 6) {
                Button {
                    beginEditing(host)
                } label: {
                    Label(L10n.text("desktop.hub.host.edit_btn", fallback: "Edit"), systemImage: "pencil")
                        .font(.system(size: 11.5))
                }
                .cbSecondaryButton()
                .controlSize(.small)
                .disabled(viewModel.embeddedPeerBusy)

                Button {
                    viewModel.openActivityFilteredByHost(host.host_id)
                } label: {
                    Label(L10n.text("desktop.hub.embedded.view_logs_btn", fallback: "Logs"), systemImage: "waveform.path.ecg")
                        .font(.system(size: 11.5))
                }
                .cbSecondaryButton()
                .controlSize(.small)

                if !host.is_local {
                    Button(L10n.text("desktop.hub.embedded.peers.revoke", fallback: "Revoke"), role: .destructive) {
                        pendingRevokeHost = host
                    }
                    .cbDestructiveButton()
                    .controlSize(.small)
                    .disabled(viewModel.embeddedPeerBusy)
                }
            }
        }
        .padding(.vertical, 10)
    }

    @ViewBuilder
    private func capabilityPills(_ caps: EmbeddedHubPeerCapabilities) -> some View {
        let items: [(Bool, String)] = [
            (caps.files, L10n.text("desktop.hub.cap.files", fallback: "Files")),
            (caps.shell, L10n.text("desktop.hub.cap.shell", fallback: "Shell")),
            (caps.browser, L10n.text("desktop.hub.cap.browser", fallback: "Browser")),
            (caps.computer, L10n.text("desktop.hub.cap.computer", fallback: "Desktop")),
        ]
        let active = items.filter(\.0)
        if !active.isEmpty {
            HStack(spacing: 4) {
                ForEach(active, id: \.1) { _, label in
                    Text(label)
                        .font(.system(size: 9.5, weight: .medium))
                        .foregroundStyle(.secondary)
                        .padding(.horizontal, 5.5)
                        .padding(.vertical, 1.5)
                        .background(Capsule().fill(Color.primary.opacity(0.065)))
                }
            }
        }
    }

    private var outboundHubLinkSummaryCard: some View {
        let configured = viewModel.hubLinkStatus?.configured == true
        let connected = viewModel.hubLinkStatus?.connected == true
        return CBCard(
            title: L10n.text("desktop.hub.manage.outbound_title", fallback: "Outbound Remote Hub Link"),
            subtitle: configured
                ? (viewModel.hubLinkStatus?.hub_url ?? L10n.text("desktop.hub.manage.outbound_configured", fallback: "Connected to an external CodeBridge Hub."))
                : L10n.text("desktop.hub.manage.outbound_unconfigured", fallback: "This Mac is not linked outbound to an external standalone Hub."),
            icon: "arrow.up.right.circle",
            iconTint: connected ? CBColor.positive : CBColor.neutral
        ) {
            HStack(spacing: 8) {
                CBStatusBadge(
                    text: connected
                        ? L10n.text("menu.connection.connected", fallback: "Connected")
                        : (configured
                            ? L10n.text("menu.connection.connecting", fallback: "Connecting…")
                            : L10n.text("common.disabled", fallback: "Off")),
                    tint: connected ? CBColor.positive : (configured ? CBColor.warning : CBColor.neutral)
                )
                Button(L10n.text("desktop.hub.manage.configure_outbound", fallback: "Configure")) {
                    viewModel.openConnections(tab: .remoteHub)
                }
                .cbSecondaryButton()
                .controlSize(.small)
            }
        } content: {
            EmptyView()
        }
    }

    private func beginEditing(_ host: EmbeddedHubPeerHost) {
        let reported = (host.reported_name ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        editNameInput = (host.name == reported) ? "" : host.name
        editNoteInput = host.note ?? ""
        editError = nil
        savingEdit = false
        editingHost = host
    }

    private func hostEditSheet(for host: EmbeddedHubPeerHost) -> some View {
        let reported = (host.reported_name?.isEmpty == false) ? host.reported_name! : host.host_id
        return VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 8) {
                CBIconBadge(
                    systemName: host.is_local ? "laptopcomputer" : "server.rack",
                    tint: host.is_local ? CBColor.info : CBColor.purple,
                    size: 26,
                    symbolSize: 12,
                    style: .tinted
                )
                Text(L10n.text("desktop.hub.host.edit.title", fallback: "Edit Host Name & Remark"))
                    .font(.system(size: 15, weight: .semibold))
                Spacer()
            }

            if let editError, !editError.isEmpty {
                InlineStatusBanner(text: editError, isError: true) {
                    self.editError = nil
                }
            }

            VStack(alignment: .leading, spacing: 10) {
                VStack(alignment: .leading, spacing: 3) {
                    Text("Host ID")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(.secondary)
                    Text(host.host_id)
                        .font(.system(size: 12, design: .monospaced))
                        .foregroundStyle(.primary)
                }

                VStack(alignment: .leading, spacing: 3) {
                    Text(L10n.text("desktop.hub.host.edit.reported_label", fallback: "Reported Hostname"))
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(.secondary)
                    Text(reported)
                        .font(.system(size: 12))
                        .foregroundStyle(.secondary)
                }

                VStack(alignment: .leading, spacing: 4) {
                    Text(L10n.text("desktop.hub.host.edit.name_label", fallback: "Display Name"))
                        .font(.system(size: 11.5, weight: .semibold))
                    TextField(reported, text: $editNameInput)
                        .textFieldStyle(.roundedBorder)
                    Text(L10n.text("desktop.hub.host.edit.name_hint", fallback: "Leave empty to restore the reported hostname."))
                        .font(.system(size: 10.5))
                        .foregroundStyle(.secondary)
                }

                VStack(alignment: .leading, spacing: 4) {
                    Text(L10n.text("desktop.hub.host.edit.note_label", fallback: "Remark"))
                        .font(.system(size: 11.5, weight: .semibold))
                    TextField(
                        L10n.text("desktop.hub.host.edit.note_placeholder", fallback: "e.g., Oracle ARM · Backend & Docker"),
                        text: $editNoteInput
                    )
                    .textFieldStyle(.roundedBorder)
                }
            }

            HStack {
                Spacer()
                Button(L10n.text("common.cancel", fallback: "Cancel")) {
                    editingHost = nil
                }
                .cbSecondaryButton()
                .keyboardShortcut(.cancelAction)
                .disabled(savingEdit)

                Button {
                    saveHostMeta(host)
                } label: {
                    if savingEdit {
                        ProgressView().controlSize(.small)
                    } else {
                        Text(L10n.text("common.save", fallback: "Save"))
                    }
                }
                .cbPrimaryButton()
                .keyboardShortcut(.defaultAction)
                .disabled(savingEdit)
            }
            .padding(.top, 4)
        }
        .padding(20)
        .frame(width: 440)
    }

    private func saveHostMeta(_ host: EmbeddedHubPeerHost) {
        guard !savingEdit else { return }
        savingEdit = true
        editError = nil
        viewModel.updateEmbeddedHostMeta(
            hostID: host.host_id,
            name: editNameInput,
            note: editNoteInput
        ) { ok, err in
            savingEdit = false
            if ok {
                editingHost = nil
            } else {
                editError = err ?? L10n.text("desktop.hub.host.edit.failed", fallback: "Failed to save host name and remark.")
            }
        }
    }
}
