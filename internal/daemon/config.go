// Package daemon implements the Phase 0 codebridged authority: a foreground or
// per-user-launchd process that owns the MCP ingress (Streamable HTTP over a
// Unix socket), the Host IPC listener for CodeBridge.app, the tunnel-client
// supervision and the runtime store port.
//
// Phase 0 deliberately exposes one MCP tool pair (ping, health) and no Computer
// capability; every computer.*/approval.* Host IPC method answers unsupported.
package daemon

import (
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/mcphub"
	"github.com/edynasty/codebridge/internal/mcphub/compat"
)

// Version is the Phase 0 daemon version reported over both wires. It can be
// overridden at link time with -X main.version=...
const Version = "0.1.0-phase0"

// Env var names. Values are never logged.
const (
	EnvRunDir           = "CODEBRIDGE_RUN_DIR"
	EnvDataDir          = "CODEBRIDGE_DATA_DIR"
	EnvMCPSocket        = "CODEBRIDGE_MCP_SOCKET"
	EnvHostSocket       = "CODEBRIDGE_HOSTIPC_SOCKET"
	EnvLogFile          = "CODEBRIDGE_LOG"
	EnvAppTeamID        = "CODEBRIDGE_APP_TEAM_ID"
	EnvAppBundleID      = "CODEBRIDGE_APP_BUNDLE_ID"
	EnvAllowUnsignedApp = "CODEBRIDGE_ALLOW_UNSIGNED_APP"
	EnvTunnelBinary     = "CODEBRIDGE_TUNNEL_BINARY"
	EnvTunnelTokenEnv   = "CODEBRIDGE_TUNNEL_TOKEN_ENV"
	EnvTunnelTokenFile  = "CODEBRIDGE_TUNNEL_TOKEN_FILE"
	// EnvTunnelControlPlaneTunnelID carries the non-secret tunnel identifier;
	// EnvTunnelControlPlaneAPIKeyFile carries a path reference to the 0600 file
	// holding the control-plane API key (never the key value itself).
	EnvTunnelControlPlaneTunnelID   = "CODEBRIDGE_TUNNEL_CONTROL_PLANE_TUNNEL_ID"
	EnvTunnelControlPlaneAPIKeyFile = "CODEBRIDGE_TUNNEL_CONTROL_PLANE_API_KEY_FILE"
	EnvDisableTunnel                = "CODEBRIDGE_DISABLE_TUNNEL"
	EnvRuntimeDB                    = "CODEBRIDGE_RUNTIME_DB"
	EnvNoStore                      = "CODEBRIDGE_NO_STORE"
	EnvEnableAgentTools             = "CODEBRIDGE_ENABLE_AGENT_TOOLS"
	EnvWidgetSpike                  = "CODEBRIDGE_WIDGET_SPIKE"
	EnvPhase0Debug                  = "CODEBRIDGE_PHASE0_DEBUG"
	EnvPhase0Probe                  = "CODEBRIDGE_PHASE0_PROBE"
	EnvPreviewICEConfigFile         = "CODEBRIDGE_PREVIEW_ICE_CONFIG_FILE"
	EnvPhase0Harness                = "CODEBRIDGE_PHASE0_HARNESS"
	EnvBrowserPolicy                = "CODEBRIDGE_BROWSER_POLICY"
	EnvBrowserBinary                = "CODEBRIDGE_BROWSER_BINARY"
	EnvBrowserTeamID                = "CODEBRIDGE_BROWSER_TEAM_ID"
	EnvBrowserIdentifier            = "CODEBRIDGE_BROWSER_IDENTIFIER"
	EnvBrowserProduct               = "CODEBRIDGE_BROWSER_PRODUCT"
	EnvBrowserMinBuild              = "CODEBRIDGE_BROWSER_MIN_BUILD"
	EnvBrowserMaxBuild              = "CODEBRIDGE_BROWSER_MAX_BUILD"
	EnvBrowserProtocol              = "CODEBRIDGE_BROWSER_PROTOCOL"
	EnvBrowserOSCryptMode           = "CODEBRIDGE_BROWSER_OSCRYPT_MODE"
	// DefaultTunnelTokenEnv is the environment variable the daemon fills with
	// the per-launch tunnel bearer secret for its tunnel-client child.
	DefaultTunnelTokenEnv = "CODEBRIDGE_TUNNEL_TOKEN"

	// Embedded universal MCP HTTP hub environment variables.
	EnvMCPHTTPListen         = "CODEBRIDGE_MCP_HTTP_LISTEN"
	EnvMCPPublicURL          = "CODEBRIDGE_MCP_PUBLIC_URL"
	EnvMCPAuthMode           = "CODEBRIDGE_MCP_AUTH_MODE"
	EnvMCPHubAcceptPeers     = "CODEBRIDGE_MCP_HUB_ACCEPT_PEERS"
	EnvMCPStateless          = "CODEBRIDGE_MCP_STATELESS"
	EnvMCPBehindReverseProxy = "CODEBRIDGE_MCP_BEHIND_REVERSE_PROXY"
	EnvMCPInsecureLAN        = "CODEBRIDGE_MCP_INSECURE_LAN"
	EnvMCPAllowComputer      = "CODEBRIDGE_MCP_ALLOW_COMPUTER"
	EnvMCPSchemaProfile      = "CODEBRIDGE_MCP_SCHEMA_PROFILE"
	EnvOAuthIssuer           = "CODEBRIDGE_OAUTH_ISSUER"
	EnvOAuthJWKSURL          = "CODEBRIDGE_OAUTH_JWKS_URL"
	EnvOAuthResource         = "CODEBRIDGE_OAUTH_RESOURCE"
	EnvOAuthScope            = "CODEBRIDGE_OAUTH_SCOPE"
	EnvOAuthAccountMode      = "CODEBRIDGE_OAUTH_ACCOUNT_MODE"
	EnvOAuthAllowedSubjects  = "CODEBRIDGE_OAUTH_ALLOWED_SUBJECTS"
	EnvOAuthAccountMap       = "CODEBRIDGE_OAUTH_ACCOUNT_MAP"
	EnvASUsers               = "CODEBRIDGE_AS_USERS"
	EnvASAdminPassword       = "CODEBRIDGE_AS_ADMIN_PASSWORD"

	// Outbound split MCP Hub reverse-link environment variables.
	EnvHubURL               = "CODEBRIDGE_HUB_URL"
	EnvHubHostID            = "CODEBRIDGE_HUB_HOST_ID"
	EnvHubHostName          = "CODEBRIDGE_HUB_HOST_NAME"
	EnvHubCredFile          = "CODEBRIDGE_HUB_CRED_FILE"
	EnvHubLinkAllowComputer = "CODEBRIDGE_HUB_LINK_ALLOW_COMPUTER"
	EnvHubLinkInsecureLAN   = "CODEBRIDGE_HUB_LINK_INSECURE_LAN"

	// Optional in-process Web Management Console (disabled by default).
	EnvWebAddr        = "CODEBRIDGE_WEB_ADDR"
	EnvWebAllowRemote = "CODEBRIDGE_WEB_ALLOW_REMOTE"
	EnvWebTrustProxy  = "CODEBRIDGE_WEB_TRUST_PROXY"
)

// WebUIConfig configures the optional in-process Web Management Console.
type WebUIConfig struct {
	ListenAddr        string
	AllowRemote       bool
	TrustProxyHeaders bool
}

// Config is the daemon configuration. Zero values are not valid; start from
// DefaultConfig and override.
type Config struct {
	Version       string
	DataDir       string
	RunDir        string
	MCPSocket     string
	HostSocket    string
	LogFile       string
	ProtocolMinor int
	// NativeFilesOnly exposes only file tools and health; no Host IPC or recovery.
	NativeFilesOnly bool

	// AppTeamID/AppBundleID configure the code requirement an "app" peer must
	// satisfy. When either is empty the app role is refused (fail closed) unless
	// AllowUnsignedApp is explicitly set on macOS with an empty AppTeamID.
	AppTeamID        string
	AppBundleID      string
	AllowUnsignedApp bool

	// Tunnel configures supervision of the [OI] tunnel-client child.
	Tunnel TunnelConfig

	// EmbeddedHub configures the optional in-process universal MCP HTTP/OAuth hub.
	// Disabled by default (ListenAddr == "").
	EmbeddedHub EmbeddedHubConfig

	// HubLink configures the optional outbound reverse MCP WebSocket link to a
	// Split Hub (or another PC's Embedded-with-Peers Hub).
	HubLink HubLinkConfig

	// WebUI configures the optional in-process Web Management Console.
	// Disabled by default (ListenAddr == "").
	WebUI WebUIConfig

	// PingCommand is the fixed, non-caller-controlled command the MCP `ping`
	// tool executes to prove real native host execution.
	PingCommand []string

	// WidgetSpike registers the opt-in Phase 0 widget/approval spike tools.
	WidgetSpike bool
	// PreviewICEConfigFile is an operator-owned 0600 JSON file containing
	// WebRTC ICE servers/policy. Credentials are read into memory at startup
	// and exposed only to the Widget through tool-result _meta.
	PreviewICEConfigFile string
	// BrowserPolicy is the background browser gate (F19). Under "ask" (the
	// default) every operation needs a live Policy v2 grant (profile +
	// BrowserSite selector); "allow" is the explicit local development
	// opt-in whose wildcard covers ONLY explicitly ephemeral profiles —
	// there is no allow bypass for named profiles (design §11).
	BrowserPolicy BrowserPolicy
	// BrowserBinary is the dedicated qualified Chromium executable the
	// background engine launches. The user's installed daily Chrome is
	// never selected: empty fails closed at launch after the managed
	// bundle location is checked (design §8, commit 81623a9).
	BrowserBinary string
	// Qualified dedicated-browser identity (design §8, §13.1). Every launch
	// verifies the bundle's code-signing DR and Browser.getVersion product/
	// protocol against this range, and every profile records it at creation.
	BrowserTeamID      string
	BrowserIdentifier  string
	BrowserProduct     string
	BrowserMinBuild    string
	BrowserMaxBuild    string
	BrowserProtocol    string
	BrowserOSCryptMode string

	// Phase0Debug enables fixed harness and same-process native diagnostics.
	Phase0Debug bool
	// Phase0ProbePath is an absolute path to the standalone probe binary.
	Phase0ProbePath string
	// Phase0HarnessPath is an absolute path to a harness probe binary.
	Phase0HarnessPath string

	// SmokeTimeout bounds each fixed native-host smoke check.
	SmokeTimeout time.Duration
	// ProbeTimeout bounds a probe subprocess run.
	ProbeTimeout time.Duration
	// ShutdownGrace bounds graceful shutdown before the tunnel is killed.
	ShutdownGrace time.Duration

	// RuntimeDB is the durable runtime database path. Empty selects
	// DataDir/runtime.db.
	RuntimeDB string
	// NoStore disables opening the runtime store entirely (runtime.* then
	// answers unsupported).
	NoStore bool

	// Store is the runtime store port. cmd/codebridged opens it from RuntimeDB;
	// nil leaves runtime.* answering unsupported.
	Store Store

	// Agents is the injected Run domain port; the composition root owns provider selection.
	Agents AgentRuntime
	// EnableAgentTools gates MCP exposure of local coding-agent tools
	// (agent_start, agent_status, agent_result, agent_cancel, runs_list,
	// events_wait). Defaults to false so remote LLM clients cannot proactively
	// spawn local agents (omp/opencode/codex) over unstable long connections.
	// Historical Run inspection over Host IPC remains available.
	EnableAgentTools bool
	// AgentAutonomyCeiling bounds every MCP start independently of Policy grants.
	AgentAutonomyCeiling string
	AgentOMPBinary       string
	AgentCodexBinary     string
	AgentOpenCodeBinary  string
	// ModelPolicy is operator configuration, never a model-controlled input.
	ModelPolicy ModelPolicy

	// Secrets overrides the platform secret backend (design §7). Production
	// leaves it nil: the daemon builds the macOS Keychain backend lazily from
	// the store install id. Tests inject a deterministic in-memory backend.
	Secrets SecretStore
}

// TunnelConfig configures the tunnel-client supervision.
type TunnelConfig struct {
	Enabled bool
	// Subcommand is the tunnel-client command that owns the mcp/health flags
	// (upstream CLI shape: "tunnel-client run --mcp.server-url ...").
	Subcommand   string
	Binary       string
	ExtraArgs    []string
	TokenEnv     string
	TokenFile    string
	HealthSocket string
	// ControlPlaneTunnelID is the non-secret tunnel identifier passed to
	// tunnel-client as --control-plane.tunnel-id. Empty leaves the control
	// plane unconfigured.
	ControlPlaneTunnelID string
	// ControlPlaneAPIKeyFile is a path reference to a 0600 file holding the
	// control-plane API key. Only the path is ever rendered (as
	// --control-plane.api-key file:<path>); the daemon never reads, logs or
	// otherwise places the key value anywhere.
	ControlPlaneAPIKeyFile string
	// RestartBackoff is the initial delay between restarts; it doubles up to
	// RestartBackoffMax.
	RestartBackoff    time.Duration
	RestartBackoffMax time.Duration
	// MaxRestarts stops supervision after this many consecutive restarts.
	// Zero means unlimited (launchd owns the outer lifetime).
	MaxRestarts int
}

// DefaultConfig returns the Phase 0 defaults under the user's Application
// Support / Logs directories.
func DefaultConfig() Config {
	dataDir, runDir, logFile, pingCmd := defaultPlatformPaths()
	cfg := Config{
		Version: Version,
		DataDir: dataDir,
		RunDir:  runDir,
		LogFile: logFile,
		// Minor 1 is the Host IPC version that defines the acknowledged
		// computer.state reporting path; the daemon must negotiate it for the
		// App to be able to report.
		ProtocolMinor: hostipc.DefaultProtocolMinor,
		BrowserPolicy: BrowserPolicyAsk,
		BrowserBinary: "",
		// Qualified dedicated-browser identity defaults: Team ID defaults to empty
		// and inherits AppTeamID (the signed CodeBridge.app's Team ID) at runtime
		// unless explicitly overridden via CODEBRIDGE_BROWSER_TEAM_ID / -browser-team-id.
		// The qualified build range pins Chrome for Testing 154.0.8037.92 re-signed
		// with the operator's signing identity and real login-keychain OSCrypt.
		BrowserTeamID:      "",
		BrowserIdentifier:  "com.codebridge.chromium",
		BrowserProduct:     "Chrome",
		BrowserMinBuild:    "154.0.8037.92",
		BrowserMaxBuild:    "154.0.8037.92",
		BrowserProtocol:    "1.3",
		BrowserOSCryptMode: "login_keychain",
		PingCommand:        pingCmd,
		SmokeTimeout:       10 * time.Second,
		ProbeTimeout:       60 * time.Second,
		ShutdownGrace:      5 * time.Second,
		Tunnel: TunnelConfig{
			Enabled:           true,
			Subcommand:        "run",
			TokenEnv:          DefaultTunnelTokenEnv,
			RestartBackoff:    2 * time.Second,
			RestartBackoffMax: 60 * time.Second,
		},
	}
	cfg.RuntimeDB = filepath.Join(cfg.DataDir, "runtime.db")
	cfg.MCPSocket = filepath.Join(cfg.RunDir, "mcp.sock")
	cfg.HostSocket = filepath.Join(cfg.RunDir, "hostipc.sock")
	cfg.Tunnel.HealthSocket = filepath.Join(cfg.RunDir, "tunnel-health.sock")
	cfg.Tunnel.TokenFile = filepath.Join(cfg.RunDir, "tunnel-token")
	return cfg
}

// RegisterFlags adds the daemon flags to fs.
func (c *Config) RegisterFlags(fs *flag.FlagSet) {
	fs.StringVar(&c.DataDir, "data-dir", c.DataDir, "durable data directory (default ~/Library/Application Support/CodeBridge)")
	fs.StringVar(&c.RunDir, "run-dir", c.RunDir, "per-user runtime directory holding sockets (0700)")
	fs.StringVar(&c.MCPSocket, "mcp-socket", c.MCPSocket, "MCP Streamable HTTP Unix socket (no TCP listener is ever opened)")
	fs.StringVar(&c.HostSocket, "host-socket", c.HostSocket, "Host IPC Unix socket for CodeBridge.app")
	fs.StringVar(&c.LogFile, "log", c.LogFile, "log file path (empty logs to stderr only)")
	fs.IntVar(&c.ProtocolMinor, "protocol-minor", c.ProtocolMinor, "Host IPC protocol minor version")
	fs.StringVar((*string)(&c.BrowserPolicy), "browser-policy", string(c.BrowserPolicy), "Background browser policy gate: ask (default, fail closed) or allow (explicit local opt-in)")
	fs.StringVar(&c.AgentAutonomyCeiling, "agent-autonomy-ceiling", c.AgentAutonomyCeiling, "maximum harness autonomy: read-only, workspace-write (default), or host-full (explicit operator opt-in)")
	fs.StringVar(&c.AgentOMPBinary, "agent-omp-binary", c.AgentOMPBinary, "operator-selected OMP executable (empty uses PATH)")
	fs.StringVar(&c.AgentCodexBinary, "agent-codex-binary", c.AgentCodexBinary, "operator-selected Codex executable (empty uses PATH)")
	fs.StringVar(&c.AgentOpenCodeBinary, "agent-opencode-binary", c.AgentOpenCodeBinary, "operator-selected OpenCode executable (empty uses PATH)")
	fs.Func("agent-browser-shim", "absolute isolated codebridged binary for browser_executor callbacks (unset disables role)", func(path string) error {
		if !filepath.IsAbs(path) {
			return errors.New("browser shim must be an absolute executable path")
		}
		info, err := os.Stat(path)
		if err != nil || !isExecutableInfo(info) {
			return errors.New("browser shim executable is unavailable")
		}
		c.ModelPolicy.BrowserExecutor.ShimExecutable = path
		c.ModelPolicy.BrowserExecutor.Enabled = true
		return nil
	})
	fs.StringVar(&c.ModelPolicy.BrowserExecutor.Provider, "agent-browser-provider", c.ModelPolicy.BrowserExecutor.Provider, "explicit operator browser_executor provider binding (omp or opencode)")
	fs.StringVar(&c.ModelPolicy.BrowserExecutor.Model, "agent-browser-model", c.ModelPolicy.BrowserExecutor.Model, "explicit exact operator model selector (never a request override)")
	fs.StringVar(&c.ModelPolicy.BrowserExecutor.Thinking, "agent-browser-thinking", c.ModelPolicy.BrowserExecutor.Thinking, "explicit thinking binding (OMP: off, minimal, low, medium, high, xhigh, max; OpenCode: off)")
	fs.IntVar(&c.ModelPolicy.BrowserExecutor.MaxTaskBytes, "agent-browser-max-task-bytes", c.ModelPolicy.BrowserExecutor.effective().MaxTaskBytes, "browser task byte ceiling (1..4096)")
	fs.IntVar(&c.ModelPolicy.BrowserExecutor.MaxWallSeconds, "agent-browser-max-wall-seconds", c.ModelPolicy.BrowserExecutor.effective().MaxWallSeconds, "admission-through-execution ceiling including queue (1..120 seconds)")
	fs.StringVar(&c.BrowserBinary, "browser-binary", c.BrowserBinary, "dedicated qualified Chromium executable for the background browser (the user's installed daily Chrome is never used; empty checks the managed bundle location and otherwise fails closed)")
	fs.StringVar(&c.BrowserTeamID, "browser-team-id", c.BrowserTeamID, "Team ID of the qualified dedicated Chromium bundle's signing identity")
	fs.StringVar(&c.BrowserIdentifier, "browser-identifier", c.BrowserIdentifier, "bundle identifier of the qualified dedicated Chromium bundle")
	fs.StringVar(&c.BrowserProduct, "browser-product", c.BrowserProduct, "product name Browser.getVersion must report (e.g. Chrome)")
	fs.StringVar(&c.BrowserMinBuild, "browser-min-build", c.BrowserMinBuild, "lowest qualified build (inclusive) of the dedicated Chromium bundle")
	fs.StringVar(&c.BrowserMaxBuild, "browser-max-build", c.BrowserMaxBuild, "highest qualified build (inclusive) of the dedicated Chromium bundle")
	fs.StringVar(&c.BrowserProtocol, "browser-protocol", c.BrowserProtocol, "CDP protocol version Browser.getVersion must report")
	fs.StringVar(&c.BrowserOSCryptMode, "browser-oscrypt-mode", c.BrowserOSCryptMode, "OSCrypt key mode of the managed profiles (login_keychain | mock_keychain; mock is a documented non-production fallback)")
	fs.StringVar(&c.AppTeamID, "app-team-id", c.AppTeamID, "Apple Team ID required of an app-role peer (empty refuses the app role)")
	fs.StringVar(&c.AppBundleID, "app-bundle-id", c.AppBundleID, "bundle identifier required of an app-role peer (empty refuses the app role)")
	fs.BoolVar(&c.AllowUnsignedApp, "allow-unsigned-app", c.AllowUnsignedApp, "explicit macOS opt-in allowing an unsigned-dev CodeBridge.app peer under the same user UID when -app-team-id is empty (ignored whenever -app-team-id is configured)")
	fs.BoolVar(&c.Tunnel.Enabled, "tunnel", c.Tunnel.Enabled, "supervise tunnel-client")
	fs.StringVar(&c.Tunnel.Subcommand, "tunnel-subcommand", c.Tunnel.Subcommand, "tunnel-client subcommand that owns the mcp/health flags")
	fs.StringVar(&c.Tunnel.Binary, "tunnel-binary", c.Tunnel.Binary, "absolute path to the tunnel-client binary")
	fs.Var(&stringList{&c.Tunnel.ExtraArgs}, "tunnel-extra-arg", "extra tunnel-client argument (repeatable)")
	fs.StringVar(&c.Tunnel.TokenEnv, "tunnel-token-env", c.Tunnel.TokenEnv, "environment variable name carrying the per-launch bearer secret")
	fs.StringVar(&c.Tunnel.TokenFile, "tunnel-token-file", c.Tunnel.TokenFile, "0600 file receiving the per-launch secret for local probes (empty disables)")
	fs.StringVar(&c.Tunnel.HealthSocket, "tunnel-health-socket", c.Tunnel.HealthSocket, "tunnel-client --health.unix-socket path (never a TCP port)")
	fs.StringVar(&c.Tunnel.ControlPlaneTunnelID, "tunnel-control-plane-tunnel-id", c.Tunnel.ControlPlaneTunnelID, "non-secret control-plane tunnel identifier (--control-plane.tunnel-id)")
	fs.StringVar(&c.Tunnel.ControlPlaneAPIKeyFile, "tunnel-control-plane-api-key-file", c.Tunnel.ControlPlaneAPIKeyFile, "0600 file holding the control-plane API key; only the path is passed (--control-plane.api-key file:<path>)")
	fs.IntVar(&c.Tunnel.MaxRestarts, "tunnel-max-restarts", c.Tunnel.MaxRestarts, "stop supervising after N consecutive restarts (0 = unlimited)")
	fs.Var(&stringList{&c.PingCommand}, "ping-command", "fixed command the ping tool runs (space separated, no shell)")
	fs.StringVar(&c.RuntimeDB, "runtime-db", c.RuntimeDB, "durable runtime database path (default <data-dir>/runtime.db)")
	fs.BoolVar(&c.NoStore, "no-store", c.NoStore, "do not open the runtime store")
	fs.BoolVar(&c.EnableAgentTools, "enable-agent-tools", c.EnableAgentTools, "expose local coding-agent MCP tools (agent_start/status/result/cancel, runs_list, events_wait); disabled by default")
	fs.BoolVar(&c.WidgetSpike, "widget-spike", c.WidgetSpike, "register the opt-in Phase 0 widget/approval spike tools")
	fs.StringVar(&c.PreviewICEConfigFile, "preview-ice-config-file", c.PreviewICEConfigFile, "absolute 0600 JSON file with private preview ICE servers/policy")
	fs.BoolVar(&c.Phase0Debug, "phase0-debug", c.Phase0Debug, "enable fixed Phase 0 harness and native diagnostics")
	fs.StringVar(&c.Phase0ProbePath, "phase0-probe", c.Phase0ProbePath, "absolute path to the standalone probe binary")
	fs.StringVar(&c.Phase0HarnessPath, "phase0-harness", c.Phase0HarnessPath, "absolute path to a harness probe binary")
	fs.StringVar(&c.EmbeddedHub.ListenAddr, "mcp-http-listen", c.EmbeddedHub.ListenAddr, "optional embedded universal MCP HTTP listen address (e.g. 127.0.0.1:8090; empty disables)")
	fs.StringVar(&c.EmbeddedHub.PublicURL, "mcp-public-url", c.EmbeddedHub.PublicURL, "public https:// URL for embedded MCP OAuth metadata and reverse-proxy Host allowlist")
	fs.StringVar(&c.EmbeddedHub.AuthMode, "mcp-auth-mode", c.EmbeddedHub.AuthMode, "embedded MCP HTTP auth mode: bearer|oauth|both (default bearer)")
	fs.BoolVar(&c.EmbeddedHub.AcceptPeers, "mcp-hub-accept-peers", c.EmbeddedHub.AcceptPeers, "allow remote managed PCs to connect to this daemon's embedded MCP hub over /hub/v1/connect")
	fs.BoolVar(&c.EmbeddedHub.Stateless, "mcp-stateless", c.EmbeddedHub.Stateless, "run embedded Streamable HTTP /mcp in stateless mode (default false: stateful sessions)")
	fs.BoolVar(&c.EmbeddedHub.BehindReverseProxy, "mcp-behind-reverse-proxy", c.EmbeddedHub.BehindReverseProxy, "allow non-loopback HTTP listen when behind a TLS-terminating reverse proxy with https -mcp-public-url")
	fs.BoolVar(&c.EmbeddedHub.InsecureLAN, "mcp-insecure-lan", c.EmbeddedHub.InsecureLAN, "explicit opt-in allowing non-loopback plaintext HTTP on a private LAN for development")
	fs.BoolVar(&c.EmbeddedHub.AllowComputer, "mcp-allow-computer", c.EmbeddedHub.AllowComputer, "allow computer_* tools on embedded HTTP hub OAuth/default local tokens (still gated by local grants)")
	fs.StringVar(&c.EmbeddedHub.SchemaProfile, "mcp-schema-profile", c.EmbeddedHub.SchemaProfile, "embedded MCP HTTP tool schema profile: universal|raw (default universal)")
	fs.StringVar(&c.EmbeddedHub.OAuthIssuer, "mcp-oauth-issuer", c.EmbeddedHub.OAuthIssuer, "external OIDC/OAuth 2.1 issuer URL for embedded MCP HTTP hub")
	fs.StringVar(&c.EmbeddedHub.OAuthJWKSURL, "mcp-oauth-jwks-url", c.EmbeddedHub.OAuthJWKSURL, "external OIDC/OAuth 2.1 JWKS URL for embedded MCP HTTP hub")
	fs.StringVar(&c.EmbeddedHub.OAuthResource, "mcp-oauth-resource", c.EmbeddedHub.OAuthResource, "RFC 8707 OAuth resource/audience for embedded MCP HTTP hub")
	fs.StringVar(&c.EmbeddedHub.OAuthScope, "mcp-oauth-scope", c.EmbeddedHub.OAuthScope, "required OAuth scope for embedded MCP HTTP hub (default codebridge.mcp)")
	fs.StringVar(&c.EmbeddedHub.OAuthAccountMode, "mcp-oauth-account-mode", c.EmbeddedHub.OAuthAccountMode, "OAuth account mapping mode: single_user|multi_account")
	fs.StringVar(&c.EmbeddedHub.OAuthAllowedSubjects, "mcp-oauth-allowed-subjects", c.EmbeddedHub.OAuthAllowedSubjects, "comma-separated allowed OAuth subjects")
	fs.StringVar(&c.EmbeddedHub.OAuthAccountMap, "mcp-oauth-account-map", c.EmbeddedHub.OAuthAccountMap, "comma-separated subject=account mappings for multi_account mode")
	fs.StringVar(&c.HubLink.HubURL, "hub-url", c.HubLink.HubURL, "remote CodeBridge Split Hub URL (wss://.../hub/v1/connect or https://...)")
	fs.StringVar(&c.HubLink.HostID, "hub-host-id", c.HubLink.HostID, "stable host_id advertised to the Split Hub (defaults to normalized hostname)")
	fs.StringVar(&c.HubLink.HostName, "hub-host-name", c.HubLink.HostName, "display name advertised to the Split Hub (defaults to hostname)")
	fs.StringVar(&c.HubLink.CredFile, "hub-cred-file", c.HubLink.CredFile, "0600 JSON file holding the Split Hub device credential")
	fs.BoolVar(&c.HubLink.AllowComputer, "hub-link-allow-computer", c.HubLink.AllowComputer, "expose computer_* tools over the outbound Split Hub link (still gated by local grants)")
	fs.BoolVar(&c.HubLink.InsecureLAN, "hub-link-insecure-lan", c.HubLink.InsecureLAN, "explicit opt-in allowing ws:// plaintext hub link on a private LAN for development")
	fs.StringVar(&c.WebUI.ListenAddr, "web-addr", c.WebUI.ListenAddr, "optional in-process Web Management Console listen address (e.g. 127.0.0.1:8091, tailscale:8091, or Tailscale IP:8091; empty disables)")
	fs.BoolVar(&c.WebUI.AllowRemote, "web-allow-remote", c.WebUI.AllowRemote, "explicit opt-in allowing -web-addr to bind wildcard or public IP addresses")
	fs.BoolVar(&c.WebUI.TrustProxyHeaders, "web-trust-proxy", c.WebUI.TrustProxyHeaders, "trust X-Forwarded-Proto: https from a local TLS-terminating reverse proxy for Secure cookies")
}

// ApplyEnv overlays environment overrides onto the config.
func (c *Config) ApplyEnv() {
	setIf := func(target *string, key string) {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			*target = v
		}
	}
	setIf(&c.DataDir, EnvDataDir)
	setIf(&c.RunDir, EnvRunDir)
	setIf(&c.MCPSocket, EnvMCPSocket)
	setIf(&c.HostSocket, EnvHostSocket)
	setIf(&c.LogFile, EnvLogFile)
	setIf(&c.AppTeamID, EnvAppTeamID)
	setIf(&c.AppBundleID, EnvAppBundleID)
	if v := os.Getenv(EnvAllowUnsignedApp); v == "1" || strings.EqualFold(v, "true") {
		c.AllowUnsignedApp = true
	}
	setIf(&c.Tunnel.Binary, EnvTunnelBinary)
	setIf(&c.Tunnel.TokenEnv, EnvTunnelTokenEnv)
	setIf(&c.Tunnel.TokenFile, EnvTunnelTokenFile)
	setIf(&c.Tunnel.ControlPlaneTunnelID, EnvTunnelControlPlaneTunnelID)
	setIf(&c.Tunnel.ControlPlaneAPIKeyFile, EnvTunnelControlPlaneAPIKeyFile)
	setIf(&c.RuntimeDB, EnvRuntimeDB)
	setIf(&c.Phase0ProbePath, EnvPhase0Probe)
	setIf(&c.Phase0HarnessPath, EnvPhase0Harness)
	setIf(&c.PreviewICEConfigFile, EnvPreviewICEConfigFile)
	setIf((*string)(&c.BrowserPolicy), EnvBrowserPolicy)
	setIf(&c.BrowserBinary, EnvBrowserBinary)
	setIf(&c.BrowserTeamID, EnvBrowserTeamID)
	setIf(&c.BrowserIdentifier, EnvBrowserIdentifier)
	setIf(&c.BrowserProduct, EnvBrowserProduct)
	setIf(&c.BrowserMinBuild, EnvBrowserMinBuild)
	setIf(&c.BrowserMaxBuild, EnvBrowserMaxBuild)
	setIf(&c.BrowserProtocol, EnvBrowserProtocol)
	setIf(&c.BrowserOSCryptMode, EnvBrowserOSCryptMode)
	setIf(&c.EmbeddedHub.ListenAddr, EnvMCPHTTPListen)
	setIf(&c.EmbeddedHub.PublicURL, EnvMCPPublicURL)
	setIf(&c.EmbeddedHub.AuthMode, EnvMCPAuthMode)
	setIf(&c.EmbeddedHub.SchemaProfile, EnvMCPSchemaProfile)
	setIf(&c.EmbeddedHub.OAuthIssuer, EnvOAuthIssuer)
	setIf(&c.EmbeddedHub.OAuthJWKSURL, EnvOAuthJWKSURL)
	setIf(&c.EmbeddedHub.OAuthResource, EnvOAuthResource)
	setIf(&c.EmbeddedHub.OAuthScope, EnvOAuthScope)
	setIf(&c.EmbeddedHub.OAuthAccountMode, EnvOAuthAccountMode)
	setIf(&c.EmbeddedHub.OAuthAllowedSubjects, EnvOAuthAllowedSubjects)
	setIf(&c.EmbeddedHub.OAuthAccountMap, EnvOAuthAccountMap)
	setIf(&c.EmbeddedHub.ASUsers, EnvASUsers)
	setIf(&c.EmbeddedHub.ASAdminPassword, EnvASAdminPassword)
	if v := os.Getenv(EnvMCPHubAcceptPeers); v == "1" || strings.EqualFold(v, "true") {
		c.EmbeddedHub.AcceptPeers = true
	}
	if v := os.Getenv(EnvMCPStateless); v == "1" || strings.EqualFold(v, "true") {
		c.EmbeddedHub.Stateless = true
	}
	if v := os.Getenv(EnvMCPBehindReverseProxy); v == "1" || strings.EqualFold(v, "true") {
		c.EmbeddedHub.BehindReverseProxy = true
	}
	if v := os.Getenv(EnvMCPInsecureLAN); v == "1" || strings.EqualFold(v, "true") {
		c.EmbeddedHub.InsecureLAN = true
	}
	if v := os.Getenv(EnvMCPAllowComputer); v == "1" || strings.EqualFold(v, "true") {
		c.EmbeddedHub.AllowComputer = true
	}
	setIf(&c.HubLink.HubURL, EnvHubURL)
	setIf(&c.HubLink.HostID, EnvHubHostID)
	setIf(&c.HubLink.HostName, EnvHubHostName)
	setIf(&c.HubLink.CredFile, EnvHubCredFile)
	if v := os.Getenv(EnvHubLinkAllowComputer); v == "1" || strings.EqualFold(v, "true") {
		c.HubLink.AllowComputer = true
	}
	if v := os.Getenv(EnvHubLinkInsecureLAN); v == "1" || strings.EqualFold(v, "true") {
		c.HubLink.InsecureLAN = true
	}
	setIf(&c.WebUI.ListenAddr, EnvWebAddr)
	if v := os.Getenv(EnvWebAllowRemote); v == "1" || strings.EqualFold(v, "true") {
		c.WebUI.AllowRemote = true
	}
	if v := os.Getenv(EnvWebTrustProxy); v == "1" || strings.EqualFold(v, "true") {
		c.WebUI.TrustProxyHeaders = true
	}
	if v := os.Getenv(EnvDisableTunnel); v == "1" || strings.EqualFold(v, "true") {
		c.Tunnel.Enabled = false
	}
	if v := os.Getenv(EnvWidgetSpike); v == "1" || strings.EqualFold(v, "true") {
		c.WidgetSpike = true
	}
	if v := os.Getenv(EnvPhase0Debug); v == "1" || strings.EqualFold(v, "true") {
		c.Phase0Debug = true
	}
	if v := os.Getenv(EnvNoStore); v == "1" || strings.EqualFold(v, "true") {
		c.NoStore = true
	}
	if v := os.Getenv(EnvEnableAgentTools); v == "1" || strings.EqualFold(v, "true") {
		c.EnableAgentTools = true
	}
	if c.NoStore {
		c.Store = nil
	}
}

// DerivePaths re-derives the paths that hang off RunDir and DataDir unless the
// caller set them explicitly (through a flag or the environment). This is what
// makes "-run-dir /tmp/x -data-dir /tmp/y" meaningful instead of leaving the
// sockets and the database in the default Application Support directory.
func (c *Config) DerivePaths(explicit map[string]bool) {
	if !explicit["runtime-db"] && c.DataDir != "" {
		c.RuntimeDB = filepath.Join(c.DataDir, "runtime.db")
	}
	if c.RunDir == "" {
		return
	}
	if !explicit["mcp-socket"] {
		c.MCPSocket = filepath.Join(c.RunDir, "mcp.sock")
	}
	if !explicit["host-socket"] {
		c.HostSocket = filepath.Join(c.RunDir, "hostipc.sock")
	}
	if !explicit["tunnel-health-socket"] {
		c.Tunnel.HealthSocket = filepath.Join(c.RunDir, "tunnel-health.sock")
	}
	if !explicit["tunnel-token-file"] {
		c.Tunnel.TokenFile = filepath.Join(c.RunDir, "tunnel-token")
	}
}

// DerivedFlagEnv maps each derived setting to the environment variable that
// marks it explicit.
func DerivedFlagEnv() map[string]string {
	return map[string]string{
		"mcp-socket":           EnvMCPSocket,
		"host-socket":          EnvHostSocket,
		"tunnel-health-socket": "",
		"tunnel-token-file":    EnvTunnelTokenFile,
		"runtime-db":           EnvRuntimeDB,
	}
}

// Validate reports configuration errors that must stop startup.
func (c *Config) Validate() error {
	if c.Version == "" {
		return errors.New("daemon: version must not be empty")
	}
	if c.RunDir == "" {
		return errors.New("daemon: run dir must not be empty")
	}
	if c.MCPSocket == "" || c.HostSocket == "" {
		return errors.New("daemon: both sockets must be configured")
	}
	if c.MCPSocket == c.HostSocket {
		return errors.New("daemon: MCP and Host IPC sockets must differ")
	}
	if len(c.PingCommand) == 0 {
		return errors.New("daemon: ping command must not be empty")
	}
	if c.BrowserPolicy != BrowserPolicyAsk && c.BrowserPolicy != BrowserPolicyAllow {
		return fmt.Errorf("daemon: browser policy must be ask or allow, got %q", c.BrowserPolicy)
	}
	if p := c.ModelPolicy.BrowserExecutor.effective(); p.Enabled {
		if !filepath.IsAbs(p.ShimExecutable) {
			return errors.New("daemon: browser shim must be absolute")
		}
		info, err := os.Stat(p.ShimExecutable)
		if err != nil || !isExecutableInfo(info) {
			return errors.New("daemon: browser shim executable unavailable")
		}
		if !p.validBinding() {
			return errors.New("daemon: browser executor requires an exact OMP local/model selector with supported thinking, or an explicit OpenCode binding with thinking off")
		}
	}
	for label, v := range map[string]string{
		"browser identifier": c.BrowserIdentifier,
		"browser product":    c.BrowserProduct,
		"browser protocol":   c.BrowserProtocol,
	} {
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("daemon: %s must not be empty (the qualified dedicated-browser identity is mandatory)", label)
		}
	}
	if strings.TrimSpace(c.BrowserBinary) != "" && strings.TrimSpace(c.BrowserTeamID) == "" && strings.TrimSpace(c.AppTeamID) == "" {
		return errors.New("daemon: browser team id must not be empty when browser binary is configured (set CODEBRIDGE_BROWSER_TEAM_ID or CODEBRIDGE_APP_TEAM_ID)")
	}
	for label, v := range map[string]string{
		"browser min build": c.BrowserMinBuild,
		"browser max build": c.BrowserMaxBuild,
	} {
		if _, err := parseBuildVersion(v); err != nil {
			return fmt.Errorf("daemon: %s: %w", label, err)
		}
	}
	if cmp, err := compareBuildVersions(c.BrowserMinBuild, c.BrowserMaxBuild); err != nil || cmp > 0 {
		return fmt.Errorf("daemon: browser build range %s..%s is empty", c.BrowserMinBuild, c.BrowserMaxBuild)
	}
	switch c.BrowserOSCryptMode {
	case "login_keychain", "mock_keychain":
	default:
		return fmt.Errorf("daemon: browser oscrypt mode must be login_keychain or mock_keychain, got %q", c.BrowserOSCryptMode)
	}
	if c.AgentAutonomyCeiling != "" && autonomyRank(c.AgentAutonomyCeiling) == 0 {
		return errors.New("daemon: invalid agent autonomy ceiling")
	}
	if c.ProtocolMinor < 0 {
		return errors.New("daemon: protocol minor must not be negative")
	}
	if strings.TrimSpace(c.EmbeddedHub.ListenAddr) != "" {
		if err := mcphub.ValidateListenPolicy(
			c.EmbeddedHub.ListenAddr,
			c.EmbeddedHub.PublicURL,
			c.EmbeddedHub.BehindReverseProxy,
			c.EmbeddedHub.InsecureLAN,
			false,
		); err != nil {
			return fmt.Errorf("daemon: embedded hub: %w", err)
		}
		if _, err := mcphub.ParseAuthMode(c.EmbeddedHub.AuthMode); err != nil {
			return fmt.Errorf("daemon: embedded hub: %w", err)
		}
		if _, err := compat.ParseSchemaProfile(c.EmbeddedHub.SchemaProfile); err != nil {
			return fmt.Errorf("daemon: embedded hub: %w", err)
		}
	}
	if addr := strings.TrimSpace(c.WebUI.ListenAddr); addr != "" {
		if err := validateWebUIListenAddr(addr, c.WebUI.AllowRemote); err != nil {
			return fmt.Errorf("daemon: web ui: %w", err)
		}
	}
	if c.Tunnel.Enabled && strings.TrimSpace(c.Tunnel.Binary) == "" {
		// Enabled without a binary is a documented prerequisite gap, not a
		// startup failure: the supervisor reports "not_configured" and the rest
		// of the daemon runs. See docs/v2/evidence/phase0-tunnel.md.
		return nil
	}
	if c.Tunnel.Enabled && !filepath.IsAbs(c.Tunnel.Binary) {
		return fmt.Errorf("daemon: tunnel binary %q must be an absolute path", c.Tunnel.Binary)
	}
	return nil
}

var tailscaleCGNATNet = func() *net.IPNet {
	_, n, _ := net.ParseCIDR("100.64.0.0/10")
	return n
}()

var listInterfaceAddrs = net.InterfaceAddrs

func resolveTailscaleIPv4() (string, error) {
	addrs, err := listInterfaceAddrs()
	if err != nil {
		return "", fmt.Errorf("list network interfaces for tailscale bind: %w", err)
	}
	for _, addr := range addrs {
		var ip net.IP
		switch v := addr.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if ip == nil {
			continue
		}
		ip4 := ip.To4()
		if ip4 == nil {
			continue
		}
		if tailscaleCGNATNet != nil && tailscaleCGNATNet.Contains(ip4) {
			return ip4.String(), nil
		}
	}
	return "", errors.New("no Tailscale IPv4 address (100.64.0.0/10) found on local interfaces")
}

func resolveWebUIListenAddr(addr string) (string, error) {
	addr = strings.TrimSpace(addr)
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("invalid -web-addr %q: %w", addr, err)
	}
	if strings.EqualFold(strings.TrimSpace(host), "tailscale") {
		ip, err := resolveTailscaleIPv4()
		if err != nil {
			return "", err
		}
		return net.JoinHostPort(ip, portStr), nil
	}
	return addr, nil
}

func validateWebUIListenAddr(addr string, allowRemote bool) error {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid -web-addr %q: %w", addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 0 || port > 65535 {
		return fmt.Errorf("invalid port in -web-addr %q", addr)
	}
	h := strings.TrimSpace(host)
	if strings.EqualFold(h, "tailscale") {
		return nil
	}
	if allowRemote {
		return nil
	}
	if strings.EqualFold(h, "localhost") {
		return nil
	}
	if h == "" {
		return fmt.Errorf("refusing wildcard -web-addr %q without -web-allow-remote", addr)
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return fmt.Errorf("refusing non-IP host %q in -web-addr without -web-allow-remote", h)
	}
	if ip.IsUnspecified() {
		return fmt.Errorf("refusing unspecified -web-addr %q without -web-allow-remote", addr)
	}
	if ip.IsLoopback() || ip.IsPrivate() || (tailscaleCGNATNet != nil && tailscaleCGNATNet.Contains(ip)) {
		return nil
	}
	return fmt.Errorf("refusing public -web-addr %q without -web-allow-remote", addr)
}

// AppSigningConfigured reports whether an Apple-signed app-role peer can be verified.
func (c *Config) AppSigningConfigured() bool {
	return strings.TrimSpace(c.AppTeamID) != "" && strings.TrimSpace(c.AppBundleID) != ""
}

// AppUnsignedDevConfigured reports whether an explicitly opted-in unsigned-dev
// macOS CodeBridge.app peer is allowed. Whenever AppTeamID is set, signed mode
// ALWAYS takes precedence and this returns false.
func (c *Config) AppUnsignedDevConfigured() bool {
	return strings.TrimSpace(c.AppTeamID) == "" &&
		c.AllowUnsignedApp &&
		strings.TrimSpace(c.AppBundleID) != ""
}

// ControlPlaneKeyFileStatus reports the presence and mode posture of the
// configured control-plane API key file. It never carries the file's content:
// the doctor surface prints presence only.
type ControlPlaneKeyFileStatus struct {
	// Configured is true when a path reference is set.
	Configured bool `json:"configured"`
	// Path is the configured reference; empty when unset.
	Path string `json:"path,omitempty"`
	// Exists is true when Path is an existing file.
	Exists bool `json:"exists"`
	// Mode is the octal permission string (e.g. "0600") when the file exists.
	Mode string `json:"mode,omitempty"`
	// OK is true when the file exists, is a regular readable file with mode
	// 0600 owned by the daemon user.
	OK bool `json:"ok"`
	// Error explains the first violation in words; it never contains content.
	Error string `json:"error,omitempty"`
}

// ControlPlaneKeyFile inspects the configured control-plane API key file
// without reading its content. When a file is set it must exist as a regular
// file, be mode 0600, be owned by the current user and be readable. This is
// the doctor-time validation: the daemon reports a bad key file rather than
// refusing to start, matching the tunnel-binary prerequisite-gap convention.
func (c *Config) ControlPlaneKeyFile() ControlPlaneKeyFileStatus {
	path := strings.TrimSpace(c.Tunnel.ControlPlaneAPIKeyFile)
	status := ControlPlaneKeyFileStatus{Path: path}
	if path == "" {
		return status
	}
	status.Configured = true
	fi, err := os.Stat(path)
	if err != nil {
		status.Error = "stat: " + err.Error()
		return status
	}
	status.Exists = true
	status.Mode = fmt.Sprintf("%04o", fi.Mode().Perm())
	if fi.IsDir() {
		status.Error = "not a regular file"
		return status
	}
	if errMsg := checkPrivateKeyModeAndOwner(fi, true); errMsg != "" {
		status.Error = errMsg
		return status
	}
	f, err := os.Open(path)
	if err != nil {
		status.Error = "not readable: " + err.Error()
		return status
	}
	_ = f.Close()
	status.OK = true
	return status
}

// stringList is a repeatable string flag that also accepts a single
// space-separated value on first use (e.g. -ping-command "/usr/bin/true").
type stringList struct{ target *[]string }

func (s *stringList) String() string {
	if s.target == nil {
		return ""
	}
	return strings.Join(*s.target, " ")
}

func (s *stringList) Set(value string) error {
	if s.target == nil {
		return errors.New("daemon: string list target is nil")
	}
	if len(*s.target) == 0 {
		*s.target = splitCommand(value)
		return nil
	}
	*s.target = append(*s.target, value)
	return nil
}

// splitCommand splits a space-separated command line. Quoting is intentionally
// not supported: the daemon never runs a shell and the fixed commands need no
// arguments containing spaces.
func splitCommand(value string) []string {
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return nil
	}
	return fields
}
