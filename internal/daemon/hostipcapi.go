package daemon

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
)

// hostCaller describes the authenticated Host IPC caller.
type hostCaller struct {
	Role              string `json:"role"`
	Class             string `json:"class"`
	PeerUID           uint32 `json:"peer_uid"`
	PeerPID           int    `json:"peer_pid"`
	SignatureVerified bool   `json:"signature_verified"`
}

// hostSigning reports whether the daemon can verify an app peer at all. The
// requirement text is configuration, never a secret.
type hostSigning struct {
	AppRoleConfigured bool   `json:"app_role_configured"`
	TeamID            string `json:"team_id,omitempty"`
	BundleID          string `json:"bundle_id,omitempty"`
	UnsignedDevMode   bool   `json:"unsigned_dev_mode,omitempty"`
}

// hostListeners reports the only two endpoints the daemon opens.
type hostListeners struct {
	MCPSocket     string `json:"mcp_socket"`
	MCPSocketMode string `json:"mcp_socket_mode"`
	HostSocket    string `json:"host_socket"`
	TCPListeners  int    `json:"tcp_listeners"`
}

// hostHealthResult is the host.health result.
type hostHealthResult struct {
	Status        string                 `json:"status"`
	DaemonVersion string                 `json:"daemon_version"`
	Protocol      hostipc.Protocol       `json:"protocol"`
	UptimeMS      int64                  `json:"uptime_ms"`
	PID           int                    `json:"pid"`
	Caller        hostCaller             `json:"caller"`
	Store         map[string]any         `json:"store"`
	Computer      computerHealth         `json:"computer"`
	Tunnel        TunnelHealth           `json:"tunnel"`
	Listeners     hostListeners          `json:"listeners"`
	Signing       hostSigning            `json:"signing"`
	ProbeEnabled  bool                   `json:"probe_enabled"`
	ComputerTCC   *ComputerTCCGuardState `json:"computer_tcc,omitempty"`
}

// ComputerTCCGuardState reports the fail-closed Computer-TCC posture guard
// (invariant DAEMON_COMPUTER_TCC_MUST_BE_NONE).
type ComputerTCCGuardState struct {
	Safe      bool   `json:"safe"`
	Reason    string `json:"reason,omitempty"`
	Screen    bool   `json:"screen_preflight_granted"`
	AXTrusted bool   `json:"ax_trusted"`
	Listen    bool   `json:"listen_preflight_granted"`
	CheckedAt string `json:"checked_at"`
}

type nativeHostSmokeParams struct {
	Only []string `json:"only,omitempty"`
}

type nativeHostSmokeResult struct {
	Report NativeHostReport `json:"report"`
}

type phase0ProbeParams struct {
	Probe     string   `json:"probe"`
	Args      []string `json:"args,omitempty"`
	TimeoutMS int      `json:"timeout_ms,omitempty"`
}

type phase0ProbeResult struct {
	Argv     []string `json:"argv"`
	ExitCode int      `json:"exit_code"`
	Stdout   string   `json:"stdout"`
	Stderr   string   `json:"stderr"`
	TimedOut bool     `json:"timed_out"`
	Error    string   `json:"error,omitempty"`
}

type runtimeHealthResult struct {
	StoreWired    bool `json:"store_wired"`
	SchemaVersion int  `json:"schema_version,omitempty"`
	RunsActive    int  `json:"runs_active"`
	SessionsOpen  int  `json:"sessions_open"`
	// Channel-aware summaries (execution model §5.8): what is running on
	// which channel, desktop ownership and the guard posture. Read-only
	// diagnostics; never authority.
	ComputerSessions []runtimeComputerSummary `json:"computer_sessions,omitempty"`
	BrowserSessions  []runtimeBrowserSummary  `json:"browser_sessions,omitempty"`
	Host             *runtimeHostSummary      `json:"host,omitempty"`
	Guard            *ComputerTCCGuardState   `json:"computer_tcc_guard,omitempty"`
	// Tunnel is the tunnel-client supervision read model (presence only).
	Tunnel TunnelHealth `json:"tunnel"`
	// ApprovalsPending is the post-expiry count of pending approvals;
	// Approvals carries non-secret summaries for the App surface.
	ApprovalsPending int               `json:"approvals_pending"`
	Approvals        []ApprovalSummary `json:"approvals,omitempty"`
	// Remote is true when any open session was created by the remote_ai
	// caller class (a live tunnel-driven conversation).
	Remote bool `json:"remote"`
}

// runtimeComputerSummary is the Client's desktop-ownership view of one
// nonterminal ComputerSession.
type runtimeComputerSummary struct {
	ID               string `json:"id"`
	State            string `json:"state"`
	ControllerKind   string `json:"controller_kind"`
	ControllerHolder string `json:"controller_holder,omitempty"`
	ControllerEpoch  int64  `json:"controller_epoch"`
	HumanHold        bool   `json:"human_hold"`
	FreshObservation bool   `json:"fresh_observation_required"`
}

// runtimeBrowserSummary is one nonterminal background browser session.
type runtimeBrowserSummary struct {
	ID    string `json:"id"`
	State string `json:"state"`
	PID   int    `json:"pid,omitempty"`
}

// runtimeHostSummary is the durable host reporting posture.
type runtimeHostSummary struct {
	Reporting       bool   `json:"reporting"`
	Environment     string `json:"environment"`
	ScreenRecording string `json:"perm_screen_recording"`
	Accessibility   string `json:"perm_accessibility"`
	InputMonitoring string `json:"perm_input_monitoring"`
}

type runtimeEventsParams struct {
	Stream   string `json:"stream,omitempty"`
	AfterSeq int64  `json:"after_seq,omitempty"`
	AfterPos int64  `json:"after_pos,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}

type runtimeEventsResult struct {
	Events  []JournalEvent `json:"events"`
	NextPos int64          `json:"next_pos"`
}

// registerHostServices installs the Phase 0 Host IPC handlers. Methods that are
// part of the frozen contract but not implemented in Phase 0 stay unregistered
// and answer unsupported.
func (d *Daemon) registerHostServices(s *hostipc.Server) {
	registerP27Qualification(d, s)
	s.Handle(hostipc.MethodHealth, d.handleHostHealth)
	s.Handle(hostipc.MethodNativeHostSmoke, d.handleNativeHostSmoke)
	// Operator tunnel target: app-only in the frozen table; every handler
	// re-verifies the live peer signature (the tunnel is the remote
	// authentication boundary).
	s.Handle(hostipc.MethodTunnelStatus, d.handleTunnelStatus)
	s.Handle(hostipc.MethodTunnelConfigure, d.handleTunnelConfigure)
	// Universal MCP Hub control (Embedded HTTP Hub + Remote Multi-PC Hub link):
	// app-only, CapHub required, live signature re-verified in every handler.
	s.Handle(hostipc.MethodHubStatus, d.handleHubStatus)
	s.Handle(hostipc.MethodHubConfigure, d.handleHubConfigure)
	s.Handle(hostipc.MethodHubDisconnect, d.handleHubDisconnect)
	s.Handle(hostipc.MethodHubEmbeddedStatus, d.handleHubEmbeddedStatus)
	s.Handle(hostipc.MethodHubEmbeddedConfigure, d.handleHubEmbeddedConfigure)
	s.Handle(hostipc.MethodHubEmbeddedPeerEnroll, d.handleHubEmbeddedPeerEnroll)
	s.Handle(hostipc.MethodHubEmbeddedPeerRevoke, d.handleHubEmbeddedPeerRevoke)
	s.Handle(hostipc.MethodHubEmbeddedHostUpdate, d.handleHubEmbeddedHostUpdate)
	s.Handle(hostipc.MethodHubTokenRotate, d.handleHubTokenRotate)
	s.Handle(hostipc.MethodHubCloudflareStatus, d.handleHubCloudflareStatus)
	s.Handle(hostipc.MethodHubCloudflareConfigure, d.handleHubCloudflareConfigure)
	s.Handle(hostipc.MethodHubCloudflareProbe, d.handleHubCloudflareProbe)
	s.Handle(hostipc.MethodHubOAuthClientCreate, d.handleHubOAuthClientCreate)
	s.Handle(hostipc.MethodHubOAuthClientUpdate, d.handleHubOAuthClientUpdate)
	s.Handle(hostipc.MethodHubOAuthClientDelete, d.handleHubOAuthClientDelete)
	s.Handle(hostipc.MethodHubReconnect, d.handleHubReconnect)
	s.Handle(hostipc.MethodHubExportPackage, d.handleHubExportPackage)
	if d.ProbeEnabled() {
		s.Handle(hostipc.MethodPhase0Probe, d.handlePhase0Probe)
	}
	if d.cfg.Store != nil && !d.cfg.NativeFilesOnly {
		s.Handle(hostipc.MethodRuntimeHealth, d.handleRuntimeHealth)
		s.Handle(hostipc.MethodRuntimeEvents, d.handleRuntimeEvents)
		if _, ok := d.cfg.Store.(runtimeSetupStore); ok {
			s.Handle(hostipc.MethodRuntimeCommand, d.handleRuntimeCommand)
		}
	}
	if computerStateStore(d.cfg.Store) != nil {
		// computer.state is app-only in the frozen table; registering it here is
		// what makes the acknowledged reporting path live.
		s.Handle(hostipc.MethodComputerState, d.handleComputerState)
	}
	if approvalStore(d.cfg.Store) != nil {
		// approval.decision is app-only in the frozen table; registering it here
		// is what makes the local-UI approval path live.
		s.Handle(hostipc.MethodApprovalDecision, d.handleApprovalDecision)
	}
	if credentialStore(d.cfg.Store) != nil {
		// credential.* are app-only in the frozen table; registering them here
		// is what makes the local-UI vault path live. Every handler re-verifies
		// the live peer signature (design §7).
		s.Handle(hostipc.MethodCredentialCreate, d.handleCredentialCreate)
		s.Handle(hostipc.MethodCredentialUpdate, d.handleCredentialUpdate)
		s.Handle(hostipc.MethodCredentialDelete, d.handleCredentialDelete)
		s.Handle(hostipc.MethodCredentialList, d.handleCredentialList)
		s.Handle(hostipc.MethodBrowserOpenLogin, d.handleBrowserOpenLogin)
	}
}

func (d *Daemon) callerOf(c *hostipc.Conn) hostCaller {
	cred := c.Peer()
	return hostCaller{
		Role:              string(c.Role()),
		Class:             c.Class(),
		PeerUID:           cred.UID,
		PeerPID:           cred.PID,
		SignatureVerified: c.SignatureVerified(),
	}
}

func (d *Daemon) hostHealthSnapshot(caller hostCaller) hostHealthResult {
	mode := ""
	if fi, err := os.Stat(d.cfg.MCPSocket); err == nil {
		mode = fi.Mode().Perm().String()
	}
	status := "ok"
	if guard := d.ComputerTCCBoundaryCheck(); guard != nil && !guard.Safe {
		status = "degraded"
	}
	if th := d.tunnelHealth(); th.Configured && th.State == TunnelFailed {
		status = "degraded"
	}
	store := storeHealth(d.cfg.Store)
	if err, ok := store["error"]; ok && err != nil {
		status = "degraded"
	}
	computer := d.computerHealth()
	if computer.Error != "" {
		status = "degraded"
	}
	tcpListeners := 0
	if d.EmbeddedHubStatus().Running {
		tcpListeners++
	}
	if d.WebUIAddr() != "" {
		tcpListeners++
	}
	return hostHealthResult{
		Status:        status,
		DaemonVersion: d.cfg.Version,
		Protocol:      hostipc.Protocol{Major: hostipc.ProtocolMajor, Minor: d.cfg.ProtocolMinor},
		UptimeMS:      time.Since(d.started).Milliseconds(),
		PID:           os.Getpid(),
		Caller:        caller,
		Store:         store,
		Computer:      computer,
		Tunnel:        d.tunnelHealth(),
		Listeners: hostListeners{
			MCPSocket:     d.cfg.MCPSocket,
			MCPSocketMode: mode,
			HostSocket:    d.cfg.HostSocket,
			TCPListeners:  tcpListeners,
		},
		Signing: hostSigning{
			AppRoleConfigured: appRoleConfigured(d.cfg),
			TeamID:            d.cfg.AppTeamID,
			BundleID:          d.cfg.AppBundleID,
			UnsignedDevMode:   !d.cfg.AppSigningConfigured() && d.cfg.AppUnsignedDevConfigured(),
		},
		ProbeEnabled: d.ProbeEnabled(),
		ComputerTCC:  d.ComputerTCCBoundaryCheck(),
	}
}

func (d *Daemon) handleHostHealth(_ context.Context, c *hostipc.Conn, _ json.RawMessage) (any, *hostipc.Error) {
	return d.hostHealthSnapshot(d.callerOf(c)), nil
}

func (d *Daemon) handleNativeHostSmoke(ctx context.Context, _ *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	var in nativeHostSmokeParams
	if perr := hostipc.DecodeParams(params, &in); perr != nil {
		return nil, perr
	}
	report, err := d.RunNativeHostSmoke(ctx, in.Only)
	if err != nil {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params", err.Error())
	}
	return nativeHostSmokeResult{Report: report}, nil
}

func (d *Daemon) handlePhase0Probe(ctx context.Context, _ *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	var in phase0ProbeParams
	if perr := hostipc.DecodeParams(params, &in); perr != nil {
		return nil, perr
	}
	res, err := d.RunPhase0Probe(ctx, in.Probe, in.TimeoutMS)
	if err != nil {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params", err.Error())
	}
	return phase0ProbeResult{
		Argv:     res.Argv,
		ExitCode: res.ExitCode,
		Stdout:   res.Stdout,
		Stderr:   res.Stderr,
		TimedOut: res.TimedOut,
		Error:    res.Err,
	}, nil
}

func (d *Daemon) handleRuntimeHealth(_ context.Context, _ *hostipc.Conn, _ json.RawMessage) (any, *hostipc.Error) {
	if d.cfg.Store == nil {
		return nil, hostipc.NewError(hostipc.CodeUnsupported, "unsupported", "runtime store is not wired")
	}
	stats, err := d.cfg.Store.Stats()
	if err != nil {
		return nil, hostipc.NewError(hostipc.CodeInternal, "internal", err.Error())
	}
	out := runtimeHealthResult{
		StoreWired:    true,
		SchemaVersion: stats.SchemaVersion,
		RunsActive:    stats.RunsActive,
		SessionsOpen:  stats.SessionsOpen,
	}
	// Desktop ownership (interactive channel): nonterminal ComputerSessions.
	if broker := computerBrokerStore(d.cfg.Store); broker != nil {
		sessions, err := broker.ListNonTerminalComputerSessions()
		if err != nil {
			return nil, hostipc.NewError(hostipc.CodeInternal, "internal", err.Error())
		}
		for _, c := range sessions {
			out.ComputerSessions = append(out.ComputerSessions, runtimeComputerSummary{
				ID:               c.ID,
				State:            c.State,
				ControllerKind:   c.ControllerKind,
				ControllerHolder: c.ControllerHolder,
				ControllerEpoch:  c.ControllerEpoch,
				HumanHold:        c.HumanHold,
				FreshObservation: c.State != "active" || c.ControllerKind != "agent",
			})
		}
	}
	// Background channel: nonterminal browser sessions.
	if browsers := browserBrokerStore(d.cfg.Store); browsers != nil {
		sessions, err := browsers.ListBrowserSessions(true)
		if err != nil {
			return nil, hostipc.NewError(hostipc.CodeInternal, "internal", err.Error())
		}
		for _, b := range sessions {
			out.BrowserSessions = append(out.BrowserSessions, runtimeBrowserSummary{
				ID: b.ID, State: b.State, PID: b.PID,
			})
		}
	}
	// Host reporting posture (read-model, never authority).
	if state := computerStateStore(d.cfg.Store); state != nil {
		if host, err := state.ComputerHostState(); err == nil {
			out.Host = &runtimeHostSummary{
				Reporting:       host.Reporting,
				Environment:     host.Environment,
				ScreenRecording: string(host.Permissions.ScreenRecording),
				Accessibility:   string(host.Permissions.Accessibility),
				InputMonitoring: string(host.Permissions.InputMonitoring),
			}
		}
	}
	out.Guard = d.ComputerTCCBoundaryCheck()
	// Tunnel supervision and remote/approval visibility (read-only, presence
	// only — never a secret value).
	out.Tunnel = d.tunnelHealth()
	out.ApprovalsPending = d.PendingApprovals()
	out.Approvals = d.ApprovalSummaries()
	if rs := remoteSessionStore(d.cfg.Store); rs != nil {
		n, err := rs.RemoteSessionsOpen()
		if err != nil {
			return nil, hostipc.NewError(hostipc.CodeInternal, "internal", err.Error())
		}
		out.Remote = n > 0
	}
	return out, nil
}

func (d *Daemon) handleRuntimeEvents(_ context.Context, _ *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if d.cfg.Store == nil {
		return nil, hostipc.NewError(hostipc.CodeUnsupported, "unsupported", "runtime store is not wired")
	}
	var in runtimeEventsParams
	if perr := hostipc.DecodeParams(params, &in); perr != nil {
		return nil, perr
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > 500 {
		limit = 500
	}
	var (
		events []JournalEvent
		err    error
	)
	if in.Stream == "" {
		events, err = d.cfg.Store.EventsAfter(in.AfterPos, limit)
	} else {
		events, err = d.cfg.Store.EventsForStream(in.Stream, in.AfterSeq, limit)
	}
	if err != nil {
		return nil, hostipc.NewError(hostipc.CodeInternal, "internal", err.Error())
	}
	next := in.AfterPos
	for _, ev := range events {
		if ev.Pos > next {
			next = ev.Pos
		}
	}
	return runtimeEventsResult{Events: events, NextPos: next}, nil
}
