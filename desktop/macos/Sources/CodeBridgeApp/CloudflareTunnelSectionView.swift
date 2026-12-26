import CodeBridgeIPC
import SwiftUI

/// Dedicated Cloudflare Tunnel configuration, status, and latency probe card.
/// Extracted from DesktopManagementViews to isolate view invalidation and keep
/// the Connections & Tunnels surface modular.
struct CloudflareTunnelCardView: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var showNetworkTuning = false

    private var hasNonDefaultNetworkTuning: Bool {
        !viewModel.cfProxyURLInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            || viewModel.cfProtocolInput != "auto"
            || viewModel.cfEdgeIPVersionInput != "auto"
            || !viewModel.cfBinaryPathInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    private var networkTuningSummary: String {
        let hasProxy = !viewModel.cfProxyURLInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        var parts: [String] = []
        if hasProxy {
            parts.append(L10n.text("desktop.cf.latency.route_proxy", fallback: "Proxy"))
        }
        if hasProxy {
            parts.append("HTTP/2")
        } else if viewModel.cfProtocolInput != "auto" {
            parts.append(viewModel.cfProtocolInput.uppercased())
        }
        if !hasProxy && viewModel.cfEdgeIPVersionInput != "auto" {
            parts.append("IPv\(viewModel.cfEdgeIPVersionInput)")
        }
        if parts.isEmpty {
            return L10n.text("desktop.cf.option.auto", fallback: "Auto")
        }
        return parts.joined(separator: " · ")
    }

    var body: some View {
        let cfStatus = viewModel.cfTunnelStatus
        let cfState = cfStatus?.state ?? "stopped"
        let cfEnabled = cfStatus?.enabled ?? false

        CBCard(
            title: L10n.text("desktop.cf.heading", fallback: "Cloudflare Tunnel (Public HTTPS)"),
            subtitle: L10n.text(
                "desktop.cf.subtitle",
                fallback: "Expose the local HTTP MCP server over HTTPS via cloudflared without a public IP or port forwarding."
            ),
            icon: "cloud.bolt.fill",
            iconTint: CBColor.teal
        ) {
            HStack(spacing: CBSpacing.md) {
                if viewModel.cfFormDirty {
                    CBUnsavedDotBadge()
                }
                CBStatusBadge(
                    text: localizedCloudflareState(cfState),
                    tint: cloudflareStateTint(cfState)
                )
            CBGlassContainer(spacing: 8) {
                HStack(spacing: 8) {
                    Button {
                        viewModel.probeCloudflareLatency()
                    } label: {
                        if viewModel.cfLatencyProbing {
                            HStack(spacing: 5) {
                                ProgressView().controlSize(.small)
                                Text(L10n.text("desktop.cf.latency.testing", fallback: "Testing…"))
                                    .font(.system(size: 11.5))
                            }
                        } else {
                            Label(
                                L10n.text("desktop.cf.latency.button", fallback: "Test Latency"),
                                systemImage: "gauge.with.needle"
                            )
                            .font(.system(size: 11.5))
                        }
                    }
                    .cbSecondaryButton()
                    .controlSize(.small)
                    .disabled(viewModel.cfLatencyProbing || viewModel.cfTunnelApplying || viewModel.probeableCloudflarePublicURL == nil)
                    .help(L10n.text("desktop.cf.latency.help", fallback: "Measure local origin and public Cloudflare HTTPS /healthz round-trip latency (cold TLS + warm keep-alive)"))

                    CBGlassMenu(showChevron: false, circular: true, compact: true) {
                        if cfEnabled {
                            Button {
                                viewModel.reconnectChannels(targets: ["cloudflare"], reason: "manual")
                            } label: {
                                Label(
                                    L10n.text("desktop.reconnect.button", fallback: "Reconnect"),
                                    systemImage: "arrow.triangle.2.circlepath"
                                )
                            }
                            .disabled(viewModel.cfTunnelApplying || viewModel.isReconnectingTarget("cloudflare"))
                        }
                        Button {
                            viewModel.openCloudflareDashboard()
                        } label: {
                            Label(
                                L10n.text("desktop.cf.open_dashboard", fallback: "Cloudflare Console"),
                                systemImage: "arrow.up.forward.square"
                            )
                        }
                        Divider()
                        Button {
                            viewModel.refreshCloudflareTunnel(silent: false)
                        } label: {
                            Label(L10n.text("common.refresh", fallback: "Refresh"), systemImage: "arrow.clockwise")
                        }
                        .disabled(viewModel.cfTunnelLoading || viewModel.cfTunnelApplying)
                    } label: {
                        if viewModel.isReconnectingTarget("cloudflare") {
                            ProgressView().controlSize(.small)
                        } else {
                            Image(systemName: "ellipsis")
                                .font(.system(size: 12.5, weight: .semibold))
                        }
                    }
                    .accessibilityLabel(L10n.text("desktop.cf.more_actions", fallback: "More Cloudflare actions"))
                    .help(L10n.text("desktop.cf.more_actions", fallback: "More Cloudflare actions"))
                }
            }
            }
        } content: {
            VStack(alignment: .leading, spacing: 12) {
                if let err = viewModel.cfTunnelError {
                    InlineStatusBanner(text: err, isError: true) {
                        viewModel.cfTunnelError = nil
                    }
                }
                if let fb = viewModel.cfFeedback {
                    InlineStatusBanner(text: fb, isError: viewModel.cfFeedbackIsError) {
                        viewModel.cfFeedback = nil
                    }
                }
                if let lastErr = cfStatus?.last_error,
                   !lastErr.isEmpty,
                   lastErr != viewModel.cfFeedback,
                   cfState != "running" {
                    CBBanner(message: lastErr, tint: CBColor.warning, icon: "exclamationmark.triangle.fill")
                }

                // Missing cloudflared binary guidance
                if let cfStatus, !cfStatus.binary_found {
                    VStack(alignment: .leading, spacing: 8) {
                        HStack(spacing: 8) {
                            Image(systemName: "arrow.down.circle.fill")
                                .font(.system(size: 13, weight: .semibold))
                                .foregroundStyle(CBColor.warning)
                            Text(L10n.text(
                                "desktop.cf.missing_binary_title",
                                fallback: "cloudflared is not installed yet"
                            ))
                            .font(.system(size: 12, weight: .semibold))
                            Spacer()
                        }
                        Text(L10n.text(
                            "desktop.cf.missing_binary_hint",
                            fallback: "Install cloudflared via Homebrew (or choose an existing binary below), then click Re-check."
                        ))
                        .font(.system(size: 11.5))
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)

                        CBWrapLayout(spacing: 8, lineSpacing: 6) {
                            Text(verbatim: "brew install cloudflared")
                                .font(.system(size: 11.5, design: .monospaced))
                                .textSelection(.enabled)
                                .padding(.horizontal, 9)
                                .padding(.vertical, 4)
                                .background(
                                    RoundedRectangle(cornerRadius: 6, style: .continuous)
                                        .fill(CBColor.surfaceCode)
                                )
                                .overlay(
                                    RoundedRectangle(cornerRadius: 6, style: .continuous)
                                        .strokeBorder(CBColor.hairline, lineWidth: 0.75)
                                )

                            Button {
                                viewModel.copyBrewInstallCloudflared()
                            } label: {
                                Label(
                                    viewModel.copiedCFInstallCommand
                                        ? L10n.text("desktop.copied", fallback: "Copied")
                                        : L10n.text("common.copy", fallback: "Copy"),
                                    systemImage: viewModel.copiedCFInstallCommand ? "checkmark" : "doc.on.doc"
                                )
                                .font(.system(size: 11))
                            }
                            .cbSecondaryButton()
                            .controlSize(.small)

                            Button(L10n.text("desktop.cf.choose_binary", fallback: "Choose Binary…")) {
                                viewModel.chooseCloudflaredBinary()
                            }
                            .cbSecondaryButton()
                            .controlSize(.small)

                            Button(L10n.text("desktop.cf.recheck", fallback: "Re-check")) {
                                viewModel.refreshCloudflareTunnel(silent: false)
                            }
                            .cbSecondaryButton()
                            .controlSize(.small)
                            .disabled(viewModel.cfTunnelLoading)
                        }
                    }
                    .padding(11)
                    .background(
                        RoundedRectangle(cornerRadius: 9, style: .continuous)
                            .fill(CBColor.warning.opacity(0.08))
                    )
                    .overlay(
                        RoundedRectangle(cornerRadius: 9, style: .continuous)
                            .strokeBorder(CBColor.warning.opacity(0.24), lineWidth: 0.75)
                    )
                }

                // Waiting for Embedded HTTP MCP Server
                if cfEnabled && cfState == "waiting_for_hub" {
                    CBBanner(
                        message: L10n.text(
                            "desktop.cf.waiting_hub_banner",
                            fallback: "Cloudflare Tunnel is standing by. Enable Embedded HTTP MCP Server above so cloudflared has a local target to forward."
                        ),
                        tint: CBColor.info,
                        icon: "info.circle.fill"
                    )
                }

                // Automatic reconnect in progress
                if cfEnabled && (cfState == "backoff" || cfState == "restarting" || cfState == "reconnecting") {
                    CBBanner(
                        message: L10n.text(
                            "desktop.cf.auto_reconnecting_banner",
                            fallback: "CodeBridge is automatically monitoring and reconnecting Cloudflare Tunnel (and switches to HTTP/2 automatically if QUIC UDP is blocked)."
                        ),
                        tint: CBColor.info,
                        icon: "arrow.triangle.2.circlepath.circle.fill"
                    )
                }

                // Live public HTTPS endpoint box
                if let pubURL = viewModel.activeCloudflarePublicURL,
                   let mcpURL = viewModel.activeCloudflareMCPURL {
                    VStack(alignment: .leading, spacing: 8) {
                        HStack(alignment: .top, spacing: 8) {
                            CBWrapLayout(spacing: 8, lineSpacing: 6) {
                                CBCopyableChip(L10n.text("desktop.cf.https_chip", fallback: "HTTPS"), value: pubURL, maxWidth: 340)
                                CBCopyableChip(L10n.text("desktop.hub.embedded.mcp_endpoint", fallback: "MCP"), value: mcpURL, maxWidth: 360)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                            if let checkURL = DesktopWorkspaceViewModel.healthzURL(fromBase: pubURL) {
                                Button {
                                    viewModel.openURLInBrowser(checkURL)
                                } label: {
                                    Label(
                                        L10n.text("desktop.cf.open_page", fallback: "Open"),
                                        systemImage: "safari"
                                    )
                                    .font(.system(size: 11))
                                }
                                .cbSecondaryButton()
                                .controlSize(.small)
                                .help(checkURL.absoluteString)
                            }
                        }

                        if let cfStatus {
                            CBWrapLayout(spacing: 10, lineSpacing: 4) {
                                if let pid = cfStatus.pid, pid > 0 {
                                    Text(verbatim: "PID \(pid)")
                                }
                                if let ready = cfStatus.ready_connections, ready > 0 {
                                    Text(L10n.format("desktop.cf.ready_conns", fallback: "%d conns", ready))
                                }
                                if let proto = cfStatus.transport_protocol, !proto.isEmpty {
                                    Text(verbatim: proto.uppercased())
                                }
                                if let locs = cfStatus.edge_locations, !locs.isEmpty {
                                    Text(verbatim: locs.joined(separator: ", "))
                                }
                                if let proxy = cfStatus.proxy_url, !proxy.isEmpty {
                                    Text(verbatim: "via \(proxy)")
                                        .lineLimit(1)
                                        .truncationMode(.middle)
                                }
                                if let target = cfStatus.target_url, !target.isEmpty {
                                    Text(verbatim: "→ \(target)")
                                }
                                if cfStatus.restarts > 0 {
                                    Text(verbatim: "restarts: \(cfStatus.restarts)")
                                }
                            }
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(.secondary)
                        }
                    }
                    .padding(11)
                    .background(
                        RoundedRectangle(cornerRadius: 9, style: .continuous)
                            .fill(CBColor.positive.opacity(0.08))
                    )
                    .overlay(
                        RoundedRectangle(cornerRadius: 9, style: .continuous)
                            .strokeBorder(CBColor.positive.opacity(0.24), lineWidth: 0.75)
                    )
                } else if cfEnabled && cfState == "running" {
                    // Named tunnel connected without an optional public_url entered yet
                    HStack(spacing: 8) {
                        Image(systemName: "checkmark.circle.fill")
                            .foregroundStyle(CBColor.positive)
                        Text(L10n.text(
                            "desktop.cf.named_running_no_url",
                            fallback: "Named Tunnel is running. Optionally fill in Public Hostname below so CodeBridge auto-fills the MCP JSON URL."
                        ))
                        .font(.system(size: 11.5))
                        .foregroundStyle(.secondary)
                        Spacer(minLength: 0)
                    }
                    .padding(10)
                    .background(
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .fill(CBColor.positive.opacity(0.08))
                    )
                }

                // Latency probe result / error panel
                if let latencyErr = viewModel.cfLatencyError {
                    InlineStatusBanner(text: latencyErr, isError: true) {
                        viewModel.cfLatencyError = nil
                    }
                }
                if let latency = viewModel.cfLatencyResult {
                    cloudflareLatencyResultBanner(latency)
                }

                // Important remote_ai Bearer token reminder when Cloudflare Tunnel is enabled
                if viewModel.shouldShowCloudflareRemoteScopeWarning {
                    HStack(spacing: 10) {
                        Image(systemName: "shield.lefthalf.filled")
                            .font(.system(size: 13, weight: .semibold))
                            .foregroundStyle(CBColor.warning)
                        Text(L10n.text(
                            "desktop.cf.remote_scope_note",
                            fallback: "Requests arriving via Cloudflare carry proxy headers, so local_mcp tokens are blocked. Generate a Remote / Multi-PC (remote_ai) Bearer token below for Muse / Gemini."
                        ))
                        .font(.system(size: 11.5))
                        .foregroundStyle(.primary)
                        .fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: 8)
                        Button(L10n.text("desktop.cf.switch_remote_scope", fallback: "Select remote_ai")) {
                            viewModel.switchEmbeddedTokenScopeToRemote()
                        }
                        .cbSecondaryButton()
                        .controlSize(.small)
                    }
                    .padding(10)
                    .background(
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .fill(CBColor.warning.opacity(0.08))
                    )
                    .overlay(
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .strokeBorder(CBColor.warning.opacity(0.24), lineWidth: 0.75)
                    )
                }

                // Configuration form
                VStack(spacing: 0) {
                    CBFormRow(L10n.text("desktop.cf.enable", fallback: "Enable Cloudflare Tunnel")) {
                        Toggle("", isOn: Binding(
                            get: { viewModel.cfEnabledInput },
                            set: {
                                viewModel.cfEnabledInput = $0
                                viewModel.cfFormDirty = true
                            }
                        ))
                        .labelsHidden()
                        .toggleStyle(.switch)
                    }

                    CBFormRow(
                        L10n.text("desktop.cf.mode", fallback: "Tunnel Mode"),
                        subtitle: viewModel.cfModeInput == "named"
                            ? L10n.text(
                                "desktop.cf.mode_named_hint",
                                fallback: "Fixed custom domain via Cloudflare Zero Trust Tunnel Token (stored locally in a 0600 file, injected via TUNNEL_TOKEN env only)."
                            )
                            : L10n.text(
                                "desktop.cf.mode_quick_hint",
                                fallback: "No Cloudflare account required. Generates a temporary https://*.trycloudflare.com URL automatically on start."
                            )
                    ) {
                        Picker("", selection: Binding(
                            get: { viewModel.cfModeInput },
                            set: {
                                viewModel.cfModeInput = $0
                                viewModel.cfFormDirty = true
                            }
                        )) {
                            Text(L10n.text("desktop.cf.mode.quick", fallback: "Quick Tunnel"))
                                .tag("quick")
                            Text(L10n.text("desktop.cf.mode.named", fallback: "Named Tunnel"))
                                .tag("named")
                        }
                        .labelsHidden()
                        .pickerStyle(.segmented)
                        .frame(width: 240)
                    }

                    if viewModel.cfModeInput == "named" {
                        CBFormRow(
                            L10n.text("desktop.cf.token", fallback: "Tunnel Token"),
                            subtitle: (cfStatus?.has_token == true)
                                ? L10n.text("desktop.cf.token_saved_hint", fallback: "A token is saved in the 0600 private file. Leave blank to keep it, or paste a new one to replace.")
                                : L10n.text("desktop.cf.token_empty_hint", fallback: "Copy the token from Cloudflare Zero Trust → Networks → Tunnels.")
                        ) {
                            HStack(spacing: 8) {
                                SecureField(
                                    text: $viewModel.cfTokenInput,
                                    prompt: Text(
                                        (cfStatus?.has_token == true)
                                            ? L10n.text("desktop.cf.token_placeholder_saved", fallback: "Saved (paste to replace)")
                                            : L10n.text("desktop.cf.token_placeholder", fallback: "eyJhIjoi…")
                                    )
                                ) { EmptyView() }
                                .labelsHidden()
                                .textFieldStyle(.roundedBorder)
                                .font(.system(size: 12, design: .monospaced))
                                .frame(width: 240)

                                Button {
                                    viewModel.openCloudflareDashboard()
                                } label: {
                                    Label(
                                        L10n.text("desktop.cf.open_tunnels", fallback: "Get Token"),
                                        systemImage: "arrow.up.forward.square"
                                    )
                                    .font(.system(size: 11.5))
                                }
                                .cbSecondaryButton()
                                .controlSize(.small)
                                .help(L10n.text("desktop.cf.open_dashboard_help", fallback: "Open Cloudflare Zero Trust Tunnels in browser"))
                            }
                        }

                        CBFormRow(
                            L10n.text("desktop.cf.public_hostname", fallback: "Public Hostname"),
                            subtitle: L10n.text(
                                "desktop.cf.public_hostname_hint",
                                fallback: "The https:// hostname configured in Cloudflare Zero Trust pointing to your local HTTP MCP server."
                            )
                        ) {
                            let hostCheckURL = DesktopWorkspaceViewModel.healthzURL(fromBase: viewModel.cfPublicURLInput)
                            HStack(spacing: 8) {
                                TextField(
                                    text: Binding(
                                        get: { viewModel.cfPublicURLInput },
                                        set: {
                                            viewModel.cfPublicURLInput = $0
                                            viewModel.cfFormDirty = true
                                        }
                                    ),
                                    prompt: Text(verbatim: "https://mcp.example.com")
                                ) { EmptyView() }
                                .labelsHidden()
                                .textFieldStyle(.roundedBorder)
                                .font(.system(size: 12, design: .monospaced))
                                .frame(width: 240)

                                Button {
                                    if let hostCheckURL {
                                        viewModel.openURLInBrowser(hostCheckURL)
                                    }
                                } label: {
                                    Label(
                                        L10n.text("desktop.cf.open_page", fallback: "Open"),
                                        systemImage: "arrow.up.forward.square"
                                    )
                                    .font(.system(size: 11.5))
                                }
                                .cbSecondaryButton()
                                .controlSize(.small)
                                .disabled(hostCheckURL == nil)
                                .help(hostCheckURL?.absoluteString ?? L10n.text("desktop.cf.error.public_url_https", fallback: "Public Hostname must start with https:// (e.g. https://mcp.example.com)."))
                            }
                        }

                        if viewModel.shouldShowCloudflareBICTip {
                            CBBanner(
                                message: L10n.text(
                                    "desktop.cf.bic_1010_hint",
                                    fallback: "Tip: If Muse or another headless MCP client fails with Cloudflare 403 (error code: 1010), disable \"Browser Integrity Check\" for this hostname under Cloudflare Dashboard → Rules → Configuration Rules."
                                ),
                                tint: CBColor.info,
                                icon: "info.circle.fill",
                                onDismiss: {
                                    viewModel.preferences.cfBIC1010TipDismissed = true
                                }
                            )
                            .padding(.top, 8)
                        }
                    }

                    let hasProxyInput = !viewModel.cfProxyURLInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty

                    CBDisclosureSection(
                        L10n.text("desktop.cf.network_tuning", fallback: "Network & Transport Tuning"),
                        summaryBadge: networkTuningSummary,
                        isExpanded: $showNetworkTuning
                    ) {
                        VStack(spacing: 0) {
                            CBFormRow(
                                L10n.text("desktop.cf.proxy_url", fallback: "Upstream Proxy (Optional, No TUN)"),
                                subtitle: L10n.text(
                                    "desktop.cf.proxy_url_hint",
                                    fallback: "Route cloudflared over HTTP/2 through a local HTTP or SOCKS5 proxy (e.g. Clash http://127.0.0.1:7897) without enabling TUN mode."
                                )
                            ) {
                                HStack(spacing: 8) {
                                    TextField(
                                        text: Binding(
                                            get: { viewModel.cfProxyURLInput },
                                            set: {
                                                viewModel.cfProxyURLInput = $0
                                                viewModel.cfFormDirty = true
                                            }
                                        ),
                                        prompt: Text(verbatim: "http://127.0.0.1:7897")
                                    ) { EmptyView() }
                                    .labelsHidden()
                                    .textFieldStyle(.roundedBorder)
                                    .font(.system(size: 12, design: .monospaced))
                                    .frame(width: 240)

                                    Button(L10n.text("desktop.cf.proxy_detect", fallback: "Detect")) {
                                        viewModel.detectCloudflareProxyFromSystem()
                                    }
                                    .cbSecondaryButton()
                                    .controlSize(.small)
                                    .help(L10n.text("desktop.cf.proxy_detect_help", fallback: "Auto-fill from macOS System Proxy settings"))

                                    if hasProxyInput {
                                        Button(L10n.text("common.clear", fallback: "Clear")) {
                                            viewModel.cfProxyURLInput = ""
                                            viewModel.cfFormDirty = true
                                        }
                                        .cbSecondaryButton()
                                        .controlSize(.small)
                                    }
                                }
                            }

                            CBFormRow(
                                L10n.text("desktop.cf.protocol", fallback: "Transport Protocol"),
                                subtitle: hasProxyInput
                                    ? L10n.text(
                                        "desktop.cf.protocol_proxy_hint",
                                        fallback: "HTTP/2 is automatically forced when Upstream Proxy is set."
                                    )
                                    : L10n.text(
                                        "desktop.cf.protocol_hint",
                                        fallback: "Choose HTTP/2 in direct mode if your ISP throttles UDP/QUIC."
                                    )
                            ) {
                                Picker("", selection: Binding(
                                    get: { hasProxyInput ? "http2" : viewModel.cfProtocolInput },
                                    set: {
                                        viewModel.cfProtocolInput = $0
                                        viewModel.cfFormDirty = true
                                    }
                                )) {
                                    Text(L10n.text("desktop.cf.option.auto", fallback: "Auto")).tag("auto")
                                    Text(verbatim: "HTTP/2").tag("http2")
                                    Text(verbatim: "QUIC").tag("quic")
                                }
                                .labelsHidden()
                                .pickerStyle(.segmented)
                                .frame(width: 240)
                                .disabled(hasProxyInput)
                                .opacity(hasProxyInput ? 0.55 : 1)
                            }

                            CBFormRow(
                                L10n.text("desktop.cf.edge_ip_version", fallback: "Edge IP Version"),
                                subtitle: hasProxyInput
                                    ? L10n.text(
                                        "desktop.cf.edge_ip_proxy_hint",
                                        fallback: "Resolved by your upstream proxy when Upstream Proxy is set."
                                    )
                                    : L10n.text(
                                        "desktop.cf.edge_ip_hint",
                                        fallback: "Choose IPv4 in direct mode if ISP IPv6 routing has high packet loss."
                                    )
                            ) {
                                Picker("", selection: Binding(
                                    get: { viewModel.cfEdgeIPVersionInput },
                                    set: {
                                        viewModel.cfEdgeIPVersionInput = $0
                                        viewModel.cfFormDirty = true
                                    }
                                )) {
                                    Text(L10n.text("desktop.cf.option.auto", fallback: "Auto")).tag("auto")
                                    Text(verbatim: "IPv4").tag("4")
                                    Text(verbatim: "IPv6").tag("6")
                                }
                                .labelsHidden()
                                .pickerStyle(.segmented)
                                .frame(width: 240)
                                .disabled(hasProxyInput)
                                .opacity(hasProxyInput ? 0.55 : 1)
                            }

                            CBFormRow(
                                L10n.text("desktop.cf.binary_path", fallback: "cloudflared Binary (Optional)"),
                                showDivider: false
                            ) {
                                HStack(spacing: 8) {
                                    TextField(
                                        text: Binding(
                                            get: { viewModel.cfBinaryPathInput },
                                            set: {
                                                viewModel.cfBinaryPathInput = $0
                                                viewModel.cfFormDirty = true
                                            }
                                        ),
                                        prompt: Text(L10n.text("desktop.cf.binary_placeholder", fallback: "Auto-detect cloudflared"))
                                    ) { EmptyView() }
                                    .labelsHidden()
                                    .textFieldStyle(.roundedBorder)
                                    .font(.system(size: 12, design: .monospaced))
                                    .frame(width: 240)

                                    Button(L10n.text("projects.choose", fallback: "Choose")) {
                                        viewModel.chooseCloudflaredBinary()
                                    }
                                    .cbSecondaryButton()
                                    .controlSize(.small)
                                }
                            }
                        }
                    }
                    .padding(.top, CBSpacing.md)

                    Divider().opacity(0.6).padding(.vertical, 8)

                    CBGlassContainer(spacing: 10) {
                        HStack {
                            if cfEnabled {
                                Button(L10n.text("desktop.cf.stop", fallback: "Stop Tunnel"), role: .destructive) {
                                    viewModel.stopCloudflareTunnel()
                                }
                                .cbDestructiveButton()
                                .disabled(viewModel.cfTunnelApplying)
                            }
                            Spacer()
                            Button {
                                viewModel.applyCloudflareTunnelConfiguration()
                            } label: {
                                if viewModel.cfTunnelApplying {
                                    ProgressView().controlSize(.small)
                                } else {
                                    Text(L10n.text("tunnel.apply", fallback: "Apply"))
                                }
                            }
                            .cbPrimaryButton()
                            .disabled(viewModel.cfTunnelApplying)
                        }
                    }
                }
            }
        }
        .onAppear {
            if hasNonDefaultNetworkTuning || viewModel.cfTunnelError != nil || cfState == "failed" {
                showNetworkTuning = true
            }
        }
        .onChange(of: cfState) { next in
            if next == "failed" {
                showNetworkTuning = true
            }
        }
    }

    @ViewBuilder
    private func cloudflareLatencyResultBanner(_ latency: CloudflareLatencyProbeResult) -> some View {
        let tint = cloudflareLatencyTint(latency)
        let qualityText = cloudflareLatencyQualityLabel(latency)
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Image(systemName: latency.public_ok ? "gauge.with.needle.fill" : "exclamationmark.triangle.fill")
                    .font(.system(size: 12.5, weight: .semibold))
                    .foregroundStyle(tint)
                Text(L10n.text("desktop.cf.latency.result_title", fallback: "Latency Test Result"))
                    .font(.system(size: 12, weight: .semibold))
                CBStatusBadge(text: qualityText, tint: tint, compact: true)
                Spacer(minLength: 8)
                Button {
                    CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                        viewModel.cfLatencyResult = nil
                    }
                } label: {
                    Image(systemName: "xmark")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(.secondary)
                        .frame(width: 24, height: 24)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(L10n.text("common.close", fallback: "Close"))
                .help(L10n.text("desktop.onboarding.dismiss", fallback: "Hide"))
            }

            if latency.public_ok {
                CBWrapLayout(spacing: 8, lineSpacing: 6) {
                    if let warm = latency.public_warm_ms {
                        latencyMetricPill(
                            label: L10n.text("desktop.cf.latency.warm", fallback: "Warm RTT"),
                            value: "\(warm) ms",
                            tint: tint
                        )
                    }
                    if let cold = latency.public_cold_ms {
                        latencyMetricPill(
                            label: L10n.text("desktop.cf.latency.cold", fallback: "Cold TLS"),
                            value: "\(cold) ms",
                            tint: .secondary
                        )
                    }
                    if let localMS = latency.local_ms, latency.local_ok {
                        latencyMetricPill(
                            label: L10n.text("desktop.cf.latency.local", fallback: "Local Origin"),
                            value: "\(localMS) ms",
                            tint: CBColor.positive
                        )
                    }
                    if let pop = latency.cf_pop, !pop.isEmpty {
                        latencyMetricPill(
                            label: L10n.text("desktop.cf.latency.pop", fallback: "Edge POP"),
                            value: pop,
                            tint: CBColor.info
                        )
                    }
                    latencyMetricPill(
                        label: L10n.text("desktop.cf.latency.route", fallback: "Route"),
                        value: latency.used_proxy
                            ? L10n.text("desktop.cf.latency.route_proxy", fallback: "Proxy")
                            : L10n.text("desktop.cf.latency.route_direct", fallback: "Direct"),
                        tint: latency.used_proxy ? CBColor.teal : .secondary
                    )
                }

                CBWrapLayout(spacing: 10, lineSpacing: 4) {
                    if let samples = latency.public_samples_ms, !samples.isEmpty {
                        let sampleStr = samples.map { "\($0)ms" }.joined(separator: " / ")
                        Text(L10n.format("desktop.cf.latency.samples", fallback: "Samples: %@", sampleStr))
                    }
                    if let proto = latency.tunnel_protocol, !proto.isEmpty {
                        Text(verbatim: "Tunnel \(proto.uppercased())")
                    }
                    if let locs = latency.edge_locations, !locs.isEmpty {
                        Text(verbatim: "CF \(locs.joined(separator: ", "))")
                    }
                    if let proxy = latency.proxy_url, !proxy.isEmpty {
                        Text(verbatim: "via \(proxy)")
                    }
                    if let status = latency.public_status, status > 0 {
                        Text(verbatim: "HTTP \(status)")
                    }
                }
                .font(.system(size: 11, design: .monospaced))
                .foregroundStyle(.secondary)
            } else {
                Text(latency.public_error ?? L10n.text("desktop.cf.latency.failed", fallback: "Latency test failed."))
                    .font(.system(size: 11.5))
                    .foregroundStyle(.primary)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                if latency.local_ok, let localMS = latency.local_ms {
                    Text(L10n.format(
                        "desktop.cf.latency.local_ok_detail",
                        fallback: "Local origin /healthz responded in %d ms (HTTP %d).",
                        localMS,
                        latency.local_status ?? 200
                    ))
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(.secondary)
                } else if let localErr = latency.local_error, !localErr.isEmpty {
                    Text(L10n.format(
                        "desktop.cf.latency.local_err_detail",
                        fallback: "Local origin check failed: %@",
                        localErr
                    ))
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(.secondary)
                }
            }
        }
        .padding(11)
        .background(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .fill(tint.opacity(0.08))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .strokeBorder(tint.opacity(0.24), lineWidth: 0.75)
        )
    }

    private func latencyMetricPill(label: String, value: String, tint: Color) -> some View {
        HStack(spacing: 5) {
            Text(label)
                .font(.system(size: 10.5, weight: .medium))
                .foregroundStyle(.secondary)
            Text(value)
                .font(.system(size: 11.5, weight: .semibold, design: .monospaced).monospacedDigit())
                .foregroundStyle(tint == .secondary ? .primary : tint)
        }
        .padding(.horizontal, 8.5)
        .padding(.vertical, 4)
        .background(
            RoundedRectangle(cornerRadius: 6.5, style: .continuous)
                .fill(CBColor.surfaceElevated.opacity(0.85))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 6.5, style: .continuous)
                .strokeBorder(CBColor.hairline, lineWidth: 0.75)
        )
    }

    private func cloudflareLatencyTint(_ latency: CloudflareLatencyProbeResult) -> Color {
        guard latency.public_ok else { return CBColor.danger }
        let ms = latency.public_warm_ms ?? latency.public_cold_ms ?? 0
        if ms <= 250 { return CBColor.positive }
        if ms <= 600 { return CBColor.warning }
        return CBColor.danger
    }

    private func cloudflareLatencyQualityLabel(_ latency: CloudflareLatencyProbeResult) -> String {
        guard latency.public_ok else {
            return L10n.text("desktop.cf.latency.quality.unreachable", fallback: "Unreachable")
        }
        let ms = latency.public_warm_ms ?? latency.public_cold_ms ?? 0
        if ms <= 250 {
            return L10n.format("desktop.cf.latency.quality.fast", fallback: "%d ms · Fast", ms)
        }
        if ms <= 600 {
            return L10n.format("desktop.cf.latency.quality.moderate", fallback: "%d ms · Moderate", ms)
        }
        return L10n.format("desktop.cf.latency.quality.slow", fallback: "%d ms · Slow", ms)
    }

    private func localizedCloudflareState(_ state: String) -> String {
        switch state {
        case "running":
            return L10n.text("desktop.cf.state.running", fallback: "Live")
        case "starting":
            return L10n.text("desktop.cf.state.starting", fallback: "Starting…")
        case "restarting", "backoff", "reconnecting":
            return L10n.text("desktop.cf.state.restarting", fallback: "Auto-reconnecting…")
        case "waiting_for_hub":
            return L10n.text("desktop.cf.state.waiting_for_hub", fallback: "Waiting for HTTP MCP")
        case "binary_missing":
            return L10n.text("desktop.cf.state.binary_missing", fallback: "cloudflared Missing")
        case "failed":
            return L10n.text("desktop.cf.state.failed", fallback: "Failed")
        default:
            return L10n.text("desktop.cf.state.stopped", fallback: "Stopped")
        }
    }

    private func cloudflareStateTint(_ state: String) -> Color {
        switch state {
        case "running":
            return CBColor.positive
        case "starting", "restarting", "backoff", "reconnecting", "waiting_for_hub", "binary_missing":
            return CBColor.warning
        case "failed":
            return CBColor.danger
        default:
            return CBColor.neutral
        }
    }
}
