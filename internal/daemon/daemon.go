package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/mcphub"
	"github.com/edynasty/codebridge/internal/webui"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Daemon is the Phase 0 codebridged authority.
type Daemon struct {
	cfg              Config
	log              *slog.Logger
	started          time.Time
	computerTCCOnce  sync.Once
	computerTCCState *ComputerTCCGuardState
	// guardAllowForTests lets unit tests bypass the passive TCC guard boundary check when
	// the test process runs in a TCC-inheriting context (e.g. a developer shell).
	// Production never sets it.
	guardAllowForTests bool
	// verifyAppPeerForTests substitutes the live signature check in tests.
	// Production never sets it; the production verifier is the real Security
	// framework requirement check.
	verifyAppPeerForTests func(pid int) error
	token                 string
	embeddedHubToken      string
	splitHubToken         string
	hubPrincipalMu        sync.RWMutex
	localHubID            string
	remoteHubID           string
	// tunnel is the live supervisor. It is replaced by an operator switch
	// (tunnel.configure) while the daemon keeps running, so every read goes
	// through tunnelMu and the accessors below.
	tunnel         *TunnelSupervisor
	tunnelMu       sync.RWMutex
	tunnelSource   string
	tunnelSwitchMu sync.Mutex
	embeddedHub    *embeddedHubRuntime
	cfTunnel       *cloudflareTunnelRuntime
	hubLink        *hubLinkRuntime
	webUIMu        sync.RWMutex
	webUI          *webui.Server
	// embeddedHubProviderHook lets Slice 3 wrap LocalProvider with a multi-host
	// peer router + /hub/v1/connect WSS listener when AcceptPeers is true.
	embeddedHubProviderHook func(cfg EmbeddedHubConfig, localHubID string, local *mcphub.LocalProvider) (mcphub.ToolProvider, func(*http.ServeMux), error)
	runCtx                  context.Context

	servers map[CallerClass]*mcp.Server
	hostSrv *hostipc.Server
	hostLn  net.Listener
	mcpSrv  *http.Server
	mcpLn   net.Listener
	// completion tailing owns no replay cursor for consumers. Cancellation and
	// joining precede Store.Close; closing Host IPC unblocks outbound hints.
	completionCancel  context.CancelFunc
	completionDone    chan struct{}
	maintenanceCancel context.CancelFunc
	maintenanceDone   chan struct{}

	// nativeFiles evaluates durable owner grants on every operation. No grant
	// is reconstructed from caller_class or cached across revocation.
	nativeFiles    *nativeFileGate
	filesControlLn *net.UnixListener
	// nativeShell owns broad, separately consented host command execution.
	// Native Files roots never imply shell authority.
	nativeShell *nativeShellGate
	// shellJobs manages backgrounded bash jobs (explicit async=true or
	// auto-backgrounded past the remote foreground threshold). Every running job
	// registers its cancel func in nativeShell.active so revocation and daemon
	// shutdown reap all background process groups before returning.
	shellJobs *shellJobManager
	// nativeComputer is separate, principal-bound desktop delegation. It does
	// not imply or request macOS TCC permission.
	nativeComputer *nativeComputerGate
	// previewBroker owns the Phase 2 WebRTC transport only; capture and the
	// arbiter stay in the signed App.
	preview *previewBroker
	// computerState owns the single computer.state reporting connection, the
	// report ordering and the fault latch; its mutex spans the durable commit.
	computerState *computerStateGate

	// browser owns the live background browser engines (lazy; durable records
	// live in the store).
	browser *browserBroker
	// runtimeWatch grants bounded UI-only journal replay; tokens never enter model output.
	runtimeWatch   runtimeWatchGate
	nativeHistory  nativeHistoryGate
	agentAdmission sync.Mutex
	delegateMu     sync.Mutex
	delegates      map[string]*browserDelegateLease
	// approvals owns the approval lifecycle: durable requests, in-memory
	// tokens and grant consumption.
	approvals *approvalService
	// mcpEvents owns MCP Events (events/list|subscribe|unsubscribe), Standard
	// Webhooks delivery, and the bidirectional Dot message ledger/waiters.
	mcpEvents *mcpEventsManager
	// secrets is the platform secret backend (design §7). Production builds
	// the macOS Keychain backend lazily from the store install id; tests
	// override via cfg.Secrets. Guarded by secretsMu.
	secrets    SecretStore
	secretsMu  sync.Mutex
	secretsErr error
	// redactor filters known-secret exact strings from every page-derived
	// output before model egress (design §7 confidentiality boundary).
	redactor *secretRedactor
	// newBrowserEngineForTests substitutes the engine constructor in tests.
	// Production never sets it.
	newBrowserEngineForTests func() browserEngine
	// verifyBrowserSigningForTests substitutes the code-signing
	// verification in tests. Production never sets it: every real launch
	// runs codesign against the designated requirement.
	verifyBrowserSigningForTests func(binary string, q qualifiedBrowserIdentity) error
	// loginResumeGateForTests, when set, runs after the durable starting
	// transition and before the headless relaunch. Production leaves it nil.
	loginResumeGateForTests func()

	// reconnectMu / lastAutoReconnectAt coalesce duplicate automatic reconnect
	// notifications (e.g., when macOS NWPathMonitor and Go netwatch both notice
	// the same Wi-Fi switch). Manual operator reconnects always run immediately.
	reconnectMu         sync.Mutex
	lastAutoReconnectAt time.Time
	// disableNetWatchForTests disables the background OS interface poller in
	// unit tests where synthetic reconnects are driven directly.
	disableNetWatchForTests bool

	errCh    chan error
	errOnce  sync.Once
	stopOnce sync.Once
}

// New builds a daemon. The caller owns the logger and Store lifetime.
func New(cfg Config, log *slog.Logger) (*Daemon, error) {
	if log == nil {
		log = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if cfg.NativeFilesOnly {
		if _, ok := cfg.Store.(NativeFileAuditStore); !ok || cfg.Agents != nil || cfg.WidgetSpike || cfg.ModelPolicy.BrowserExecutor.Enabled {
			return nil, errors.New("native files only requires durable audit and no agent/widget runtime")
		}
	}
	previewICE, err := loadPreviewICEConfig(cfg.PreviewICEConfigFile)
	if err != nil {
		return nil, fmt.Errorf("daemon: preview ICE: %w", err)
	}
	token, err := newIngressToken()
	if err != nil {
		return nil, err
	}
	embeddedHubToken, err := newIngressToken()
	if err != nil {
		return nil, err
	}
	splitHubToken, err := newIngressToken()
	if err != nil {
		return nil, err
	}
	d := &Daemon{
		cfg:              cfg,
		log:              log,
		started:          time.Now(),
		token:            token,
		embeddedHubToken: embeddedHubToken,
		splitHubToken:    splitHubToken,
		errCh:            make(chan error, 4),
		computerState:    &computerStateGate{},
		browser:          newBrowserBroker(),
		redactor:         newSecretRedactor(),
	}
	audit, _ := cfg.Store.(NativeFileAuditStore)
	trust, _ := cfg.Store.(NativeFileTrustStore)
	d.nativeFiles = newNativeFileGate(audit, trust)
	shellAudit, _ := cfg.Store.(NativeShellAuditStore)
	shellTrust, _ := cfg.Store.(NativeShellTrustStore)
	d.nativeShell = newNativeShellGate(shellAudit, shellTrust)
	d.shellJobs = newShellJobManager()
	computerTrust, _ := cfg.Store.(NativeComputerTrustStore)
	d.nativeComputer = &nativeComputerGate{trust: computerTrust}
	d.preview = newPreviewBroker(d, previewICE)
	d.nativeShell.redact = d.redactor.redact
	if configurable, ok := cfg.Agents.(interface {
		SetRedact(func(string) string) error
	}); ok {
		if err := configurable.SetRedact(d.redactor.redact); err != nil {
			return nil, fmt.Errorf("daemon: configure agent output boundary: %w", err)
		}
	}
	if configurable, ok := cfg.Agents.(interface {
		SetPrepareExecution(func(AgentRunRecord, string, *agentport.StartSpec) (func(), error)) error
	}); ok {
		if err := configurable.SetPrepareExecution(d.prepareBrowserExecution); err != nil {
			return nil, fmt.Errorf("daemon: configure browser execution: %w", err)
		}
	} else if cfg.ModelPolicy.BrowserExecutor.Enabled {
		return nil, errors.New("daemon: browser executor runtime preparation is unwired")
	}
	// A durable operator override (written by tunnel.configure) wins over the
	// LaunchAgent environment, so a tunnel switch survives every daemon
	// restart. A malformed override never blocks startup: it is reported and
	// the launchd default stays in effect.
	tunnelSource := tunnelSourceNone
	if ov, present, err := loadTunnelOverride(cfg.DataDir); err != nil {
		log.Warn("tunnel override ignored",
			"path", tunnelOverridePath(cfg.DataDir), "error", err.Error(),
			"effect", "launchd environment stays in effect")
	} else if present {
		cfg.Tunnel.ControlPlaneTunnelID = ov.TunnelID
		cfg.Tunnel.ControlPlaneAPIKeyFile = ov.APIKeyFile
		tunnelSource = tunnelSourceOverride
		if _, statErr := os.Stat(ov.APIKeyFile); statErr != nil {
			log.Warn("tunnel override key file unavailable",
				"path", ov.APIKeyFile, "error", statErr.Error())
		}
		log.Info("tunnel override applied", "tunnel_id", ov.TunnelID, "api_key_file", ov.APIKeyFile)
	}
	if tunnelSource != tunnelSourceOverride && strings.TrimSpace(cfg.Tunnel.ControlPlaneTunnelID) != "" {
		tunnelSource = tunnelSourceLaunchd
	}
	d.tunnel = NewTunnelSupervisor(cfg, token, log)
	d.tunnelSource = tunnelSource
	d.initEmbeddedHubConfig()
	d.initCloudflareTunnelConfig()
	d.initHubLinkConfig()
	d.approvals = newApprovalService(approvalStore(cfg.Store), log)
	d.approvals.notify = d.broadcastApprovalNotify
	if !cfg.NativeFilesOnly {
		if evStore, ok := cfg.Store.(mcpEventsStore); ok && evStore != nil {
			d.mcpEvents = newMCPEventsManager(evStore, log, cfg.Tunnel.ExtraArgs, d.resolvePrincipal, d.redactor.redact)
			d.mcpEvents.webhooks = newMessageWebhookStore(cfg.DataDir)
			d.mcpEvents.notify = d.broadcastDotMessageNotify
		}
	}
	// DAEMON_COMPUTER_TCC_MUST_BE_NONE: passive startup check. If the daemon
	// holds any Computer privilege (user-granted), it must fail closed and
	// report degraded security; this is recorded, never auto-reset.
	if !cfg.NativeFilesOnly {
		if state := d.computerTCCGuard(); state != nil && !state.Safe {
			log.Error("UNSAFE_DAEMON_COMPUTER_PERMISSION",
				"reason", state.Reason,
				"screen_preflight", state.Screen, "ax_trusted", state.AXTrusted,
				"listen_preflight", state.Listen,
				"action", "computer broker and agent/harness spawning disabled until the user removes the daemon Computer grants")
		}
	}
	// Fail fast at startup: a registrar that panics or a tool whose schema is
	// invalid must stop the daemon, not turn every ingress request into a
	// recovered panic (which surfaces to the client as a bare EOF).
	d.buildMCPServers()
	return d, nil
}

// Config returns the effective configuration.
func (d *Daemon) Config() Config { return d.cfg }

// Tunnel exposes the live supervisor for the CLI doctor and health surfaces.
// A tunnel.configure switch replaces it, so the pointer is read under the lock.
func (d *Daemon) Tunnel() *TunnelSupervisor {
	d.tunnelMu.RLock()
	defer d.tunnelMu.RUnlock()
	return d.tunnel
}

// tunnelHealth reports the current supervisor's health without holding the
// pointer across the call.
func (d *Daemon) tunnelHealth() TunnelHealth {
	d.tunnelMu.RLock()
	sup := d.tunnel
	d.tunnelMu.RUnlock()
	if sup == nil {
		return TunnelHealth{State: TunnelDisabled}
	}
	return sup.Health()
}

// Token returns the per-launch bearer secret. Callers must never log it.
func (d *Daemon) Token() string { return d.token }

// Run serves until ctx is cancelled or a fatal listener error occurs. It
// performs a controlled shutdown: stop accepting, close listeners, terminate
// tunnel-client with a grace period, then close the store.
func (d *Daemon) Run(ctx context.Context) error {
	if d.cfg.NativeFilesOnly {
		return d.runNativeFiles(ctx)
	}
	if err := os.MkdirAll(d.cfg.RunDir, 0o700); err != nil {
		return fmt.Errorf("daemon: create run dir: %w", err)
	}
	if err := os.Chmod(d.cfg.RunDir, 0o700); err != nil {
		return fmt.Errorf("daemon: chmod run dir: %w", err)
	}
	if err := os.MkdirAll(d.cfg.DataDir, 0o700); err != nil {
		return fmt.Errorf("daemon: create data dir: %w", err)
	}
	if err := writeTokenFile(d.cfg.Tunnel.TokenFile, d.token); err != nil {
		return err
	}
	if d.cfg.Tunnel.TokenFile != "" {
		defer func() { _ = os.Remove(d.cfg.Tunnel.TokenFile) }()
	}

	// RunManager construction has already disposed verified provider orphans
	// and terminalized interrupted Runs. Reconcile only our inode-bound callback
	// namespace before either Host IPC or MCP can accept new work.
	if err := d.recoverBrowserDelegateWorkspaces(); err != nil {
		return fmt.Errorf("daemon: recover browser callback workspaces: %w", err)
	}

	// Fail-closed browser recovery: engines do not survive daemon death (the
	// CDP pipe closes and exits Chrome), so nonterminal records are failed.
	d.recoverBrowserSessionsOnStartup()

	// Fail-closed credential recovery: resolve any interrupted create/update/
	// delete left staged by a previous daemon life and purge orphan Keychain
	// items (design §7/§11: SQLite and the Keychain are not transactional;
	// unknown items are never adopted).
	d.recoverCredentialsOnStartup()

	// Fail-closed Computer recovery: a daemon that starts must not trust the
	// projection it left behind. Mark the host unavailable and suspend every
	// nonterminal ComputerSession before any connection can be accepted.
	if err := d.recoverComputerStateOnStartup(); err != nil {
		return err
	}

	// Fail-closed approval recovery: in-memory tokens do not survive a daemon
	// restart, so every pending approval left behind is expired before any
	// connection is accepted. A stale pending must never execute later.
	if err := d.approvals.expireAllPending(); err != nil {
		return err
	}

	// Host IPC listener (CodeBridge.app side).
	appRequirement := hostipc.AppRequirement(d.cfg.AppTeamID, d.cfg.AppBundleID)
	if !d.cfg.AppSigningConfigured() && d.cfg.AppUnsignedDevConfigured() {
		appRequirement = fmt.Sprintf("unsigned-dev-same-user-bundle(%q)", d.cfg.AppBundleID)
	}
	hostSrv := hostipc.NewServer(hostipc.ServerOptions{
		SocketPath:     d.cfg.HostSocket,
		Version:        d.cfg.Version,
		Protocol:       hostipc.Protocol{Major: hostipc.ProtocolMajor, Minor: d.cfg.ProtocolMinor},
		Capabilities:   d.hostCapabilities(),
		Logger:         d.log,
		VerifyAppPeer:  d.verifyAppPeer,
		AppRequirement: appRequirement,
		HelloTimeout:   10 * time.Second,
		// A reporting connection that disappears suspends durable Computer
		// authority immediately; the hook runs after the socket is closed.
		OnDisconnect: d.handleHostDisconnect,
	})
	d.registerHostServices(hostSrv)
	hostLn, err := hostipc.ListenUnix(d.cfg.HostSocket)
	if err != nil {
		return err
	}
	d.hostSrv = hostSrv
	d.hostLn = hostLn
	if err := d.startCompletionTail(ctx); err != nil {
		d.shutdown(context.Background())
		return err
	}
	d.startStoreMaintenance(ctx)
	go func() {
		if err := hostSrv.Serve(hostLn); err != nil {
			d.reportErr(fmt.Errorf("host ipc: %w", err))
		}
	}()

	// MCP ingress (tunnel-client side).
	if err := d.startMCPIngress(); err != nil {
		d.shutdown(context.Background())
		return err
	}
	if err := d.startNativeFileControl(); err != nil {
		d.shutdown(context.Background())
		return err
	}
	if err := d.startEmbeddedHub(); err != nil {
		d.shutdown(context.Background())
		return err
	}
	if err := d.startWebUI(); err != nil {
		d.shutdown(context.Background())
		return err
	}
	tcpListeners := 0
	if st := d.EmbeddedHubStatus(); st.Running {
		tcpListeners++
	}
	if d.WebUIAddr() != "" {
		tcpListeners++
	}

	// The Run context is also what a replacement supervisor starts with; it is
	// stored under the tunnel lock because tunnel.configure can arrive at any
	// time after the Host IPC listener is serving.
	d.tunnelMu.Lock()
	d.runCtx = ctx
	current := d.tunnel
	d.tunnelMu.Unlock()
	current.Start(ctx)
	d.startCloudflareTunnel(ctx)
	d.startHubLink(ctx)
	d.startNetworkWatcher(ctx)
	d.log.Info("codebridged ready",
		"version", d.cfg.Version,
		"pid", os.Getpid(),
		"data_dir", d.cfg.DataDir,
		"run_dir", d.cfg.RunDir,
		"mcp_socket", d.cfg.MCPSocket,
		"host_socket", d.cfg.HostSocket,
		"protocol", fmt.Sprintf("%d.%d", hostipc.ProtocolMajor, d.cfg.ProtocolMinor),
		"tcp_listeners", tcpListeners,
		"store_wired", d.cfg.Store != nil,
		"app_signing_configured", appRoleConfigured(d.cfg),
		"app_unsigned_dev_mode", !d.cfg.AppSigningConfigured() && d.cfg.AppUnsignedDevConfigured(),
		"probe_enabled", d.ProbeEnabled(),
	)
	if !appRoleConfigured(d.cfg) {
		d.log.Warn("app role refused: no signing identity configured; pass -app-team-id and -app-bundle-id",
			"reason", "signing_identity_not_configured", "bypass", "none")
	} else if !d.cfg.AppSigningConfigured() && d.cfg.AppUnsignedDevConfigured() {
		d.log.Info("app role configured in unsigned-dev mode (same-user UID + bundle verification)",
			"bundle_id", d.cfg.AppBundleID)
	}

	select {
	case <-ctx.Done():
		d.log.Info("codebridged shutdown requested")
	case err := <-d.errCh:
		d.log.Error("codebridged fatal error", "error", err.Error())
		d.shutdown(context.Background())
		return err
	}
	d.shutdown(context.Background())
	return nil
}

func (d *Daemon) shutdown(parent context.Context) {
	d.stopOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), d.cfg.ShutdownGrace)
		defer cancel()
		if d.nativeShell != nil {
			d.nativeShell.stopActive(true)
		}
		d.stopNativeFileControl()
		if sup := d.Tunnel(); sup != nil {
			sup.Stop()
		}
		d.stopHubLink()
		d.stopCloudflareTunnel()
		d.stopWebUI(ctx)
		d.stopEmbeddedHub(ctx)
		d.stopMCPIngress(ctx)
		if d.cfg.Agents != nil {
			if err := d.cfg.Agents.Close(); err != nil {
				d.log.Error("agent runtime shutdown failed", "error", err.Error())
			}
		}
		// Close background browser engines before their store records turn
		// terminal; the CDP pipe also exits Chrome on daemon death.
		if !d.cfg.NativeFilesOnly {
			browserCtx, browserCancel := context.WithTimeout(context.WithoutCancel(parent), browserEngineDeadline)
			d.shutdownBrowser(browserCtx)
			browserCancel()
			// Suspend durable Computer authority before the store closes.
			d.suspendComputerStateOnShutdown()
		}
		if d.completionCancel != nil {
			d.completionCancel()
		}
		if d.maintenanceCancel != nil {
			d.maintenanceCancel()
		}
		if d.hostSrv != nil {
			_ = d.hostSrv.Close()
		}
		if d.hostLn != nil {
			_ = d.hostLn.Close()
		}
		if d.completionDone != nil {
			<-d.completionDone
		}
		if d.maintenanceDone != nil {
			<-d.maintenanceDone
		}
		if d.cfg.Store != nil {
			if err := d.cfg.Store.Close(); err != nil {
				d.log.Warn("store close failed", "error", err.Error())
			}
		}
		paths := []string{d.cfg.MCPSocket}
		if !d.cfg.NativeFilesOnly {
			paths = append(paths, d.cfg.HostSocket)
		}
		for _, path := range paths {
			if err := os.Remove(path); err == nil {
				d.log.Info("socket removed", "path", path)
			}
		}
		d.log.Info("codebridged stopped")
	})
}

// reportErr delivers the first fatal listener error to Run.
func (d *Daemon) reportErr(err error) {
	d.errOnce.Do(func() {
		select {
		case d.errCh <- err:
		default:
		}
	})
}

// hostCapabilities lists what the daemon can actually offer. computer and
// approval are deliberately absent: the frozen contract declares them, but no
// operation is implemented, so no client is told they are available.
// computer_state is advertised only when a durable Computer-state store is
// wired: it is the acknowledged reporting path, never an operation capability.
func (d *Daemon) hostCapabilities() []hostipc.Capability {
	caps := []hostipc.Capability{hostipc.CapHost, hostipc.CapNativeHostSmoke, hostipc.CapHub}
	if d.cfg.Store != nil {
		caps = append(caps, hostipc.CapRuntime)
	}
	if _, wired := d.cfg.Store.(runtimeCompletionStore); wired && !d.cfg.NativeFilesOnly {
		caps = append(caps, hostipc.CapNotify)
	}
	if computerBrokerStore(d.cfg.Store) != nil {
		// Phase 1 LOCAL engine: the daemon can issue the computer operation
		// requests. A peer that does not request the capability never gets it
		// (fail closed per feature).
		caps = append(caps, hostipc.CapComputer)
	}
	if computerStateStore(d.cfg.Store) != nil {
		caps = append(caps, hostipc.CapComputerState)
	}
	if credentialStore(d.cfg.Store) != nil {
		// Local credential vault (design §7): advertised only when the durable
		// credential store is wired; a peer that does not request it never
		// gets it.
		caps = append(caps, hostipc.CapCredentials)
	}
	return caps
}

// verifyAppPeer validates the live app process against the configured signing
// identity. A missing identity is a refusal, never a bypass.
//
// verifyAppPeerForTests lets integration tests substitute a deterministic
// verifier; production never sets it.
func (d *Daemon) verifyAppPeer(pid int) error {
	if d.verifyAppPeerForTests != nil {
		return d.verifyAppPeerForTests(pid)
	}
	return d.verifyAppPeerPlatform(pid)
}

// SocketPaths reports the two sockets the daemon owns (tests and evidence).
func (d *Daemon) SocketPaths() (mcp, host string) {
	return d.cfg.MCPSocket, d.cfg.HostSocket
}

// ErrNoRunDir reports a missing run directory.
var ErrNoRunDir = errors.New("daemon: run dir does not exist")

// EnsureRunDir creates the per-user run directory 0700.
func EnsureRunDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return ensureRunDirPermissions(dir)
}

// SocketPath returns the default socket path inside a run directory.
func SocketPath(runDir, name string) string { return filepath.Join(runDir, name) }
