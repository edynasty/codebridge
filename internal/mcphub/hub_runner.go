package mcphub

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/edynasty/codebridge/internal/authserver"
	"github.com/edynasty/codebridge/internal/authstore"
	"github.com/edynasty/codebridge/internal/mcphub/compat"
	"github.com/edynasty/codebridge/internal/oauthresource"
	"golang.org/x/crypto/bcrypt"
)

const (
	hubAuthStoreFile  = "auth.json"
	hubTokensFile     = "tokens.json"
	hubIDFile         = "hub-id"
	hubAdminTokenFile = "admin-token"
	hubAdminURLFile   = "admin-url"
)

// RunCLI executes the unified Hub CLI (`codebridge-hub` and `codebridged hub`).
func RunCLI(args []string, version string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return RunCLIWithIO(ctx, args, version, os.Stdout, os.Stderr)
}

// RunCLIWithIO is the testable entrypoint for the Hub CLI.
func RunCLIWithIO(ctx context.Context, args []string, version string, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if len(args) == 0 {
		printHubUsage(stderr)
		return 2
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "serve":
		return runHubServe(ctx, rest, version, stdout, stderr)
	case "enroll":
		return runHubEnroll(ctx, rest, stdout, stderr)
	case "hosts":
		return runHubHosts(ctx, rest, stdout, stderr)
	case "tokens":
		return runHubTokens(ctx, rest, stdout, stderr)
	case "doctor":
		return runHubDoctor(ctx, rest, version, stdout, stderr)
	case "version", "-version", "--version", "-v":
		fmt.Fprintln(stdout, version)
		return 0
	case "help", "-h", "--help":
		printHubUsage(stderr)
		return 0
	default:
		fmt.Fprintf(stderr, "codebridge-hub: unknown command %q\n\n", sub)
		printHubUsage(stderr)
		return 2
	}
}

func printHubUsage(w io.Writer) {
	fmt.Fprint(w, `codebridge-hub — CodeBridge Universal Multi-PC MCP Hub

Usage:
  codebridge-hub serve [flags]                  run the standalone Split MCP Hub server
  codebridge-hub enroll create [flags]          mint a one-time enrollment code for a PC (enr_...)
  codebridge-hub hosts list [flags]             list enrolled and online managed PCs
  codebridge-hub hosts revoke -host ID [flags]  revoke a PC and disconnect its active link
  codebridge-hub hosts rotate -host ID [flags]  rotate a PC's device credential
  codebridge-hub tokens create [flags]          create a revocable AI client Bearer token (cbk_...)
  codebridge-hub tokens list [flags]            list Bearer token metadata (never secrets)
  codebridge-hub tokens revoke -id ID [flags]   revoke a Bearer token
  codebridge-hub doctor [flags]                 check Hub health, auth posture, and online hosts
  codebridge-hub version

Run "codebridge-hub <command> -h" for command flags.
`)
}

func defaultHubStateDir() string {
	if v := strings.TrimSpace(os.Getenv("CODEBRIDGE_HUB_STATE_DIR")); v != "" {
		return v
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, ".codebridge-hub")
	}
	return "codebridge-hub-data"
}

func envOrDefault(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

// ServeConfig holds all options for running a standalone Split MCP Hub.
type ServeConfig struct {
	ListenAddr           string
	AdminListenAddr      string
	AdminTokenFile       string
	StateDir             string
	HubName              string
	PublicURL            string
	AuthMode             string
	Stateless            bool
	BehindReverseProxy   bool
	InsecureLAN          bool
	TLSCertFile          string
	TLSKeyFile           string
	DefaultHostID        string
	SchemaProfile        string
	AllowComputer        bool
	AllowedHosts         string
	AllowedOrigins       string
	OAuthIssuer          string
	OAuthJWKSURL         string
	OAuthResource        string
	OAuthScope           string
	OAuthAccountMode     string
	OAuthAllowedSubjects string
	OAuthAccountMap      string
	ASUsers              string
	ASAdminPassword      string
	Version              string
	Logger               *slog.Logger
}

// RunningHub represents a started standalone Split MCP Hub instance.
type RunningHub struct {
	HubID         string
	MainAddr      string
	AdminAddr     string
	AdminToken    string
	Registry      *HostRegistry
	Tokens        *TokenStore
	Server        *Server
	mainSrv       *http.Server
	adminSrv      *http.Server
	adminURLPath  string
	srvCancel     context.CancelFunc
	doneCh        chan error
	mainListener  net.Listener
	adminListener net.Listener
}

// StartSplitHub validates configuration, opens durable stores, binds listeners,
// and starts serving the Split MCP Hub until Close is called.
func StartSplitHub(cfg ServeConfig) (*RunningHub, error) {
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	cfg.ListenAddr = strings.TrimSpace(cfg.ListenAddr)
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "127.0.0.1:8090"
	}
	cfg.StateDir = strings.TrimSpace(cfg.StateDir)
	if cfg.StateDir == "" {
		cfg.StateDir = defaultHubStateDir()
	}
	if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
		return nil, fmt.Errorf("create state dir: %w", err)
	}
	if strings.TrimSpace(cfg.HubName) == "" {
		cfg.HubName = "CodeBridge Hub"
	}
	if strings.TrimSpace(cfg.AuthMode) == "" {
		cfg.AuthMode = string(AuthModeBearer)
	}
	if strings.TrimSpace(cfg.SchemaProfile) == "" {
		cfg.SchemaProfile = string(compat.ProfileUniversal)
	}

	tlsConfigured := strings.TrimSpace(cfg.TLSCertFile) != "" || strings.TrimSpace(cfg.TLSKeyFile) != ""
	if tlsConfigured && (strings.TrimSpace(cfg.TLSCertFile) == "" || strings.TrimSpace(cfg.TLSKeyFile) == "") {
		return nil, errors.New("both -tls-cert and -tls-key must be set together")
	}
	if err := ValidateListenPolicy(cfg.ListenAddr, cfg.PublicURL, cfg.BehindReverseProxy, cfg.InsecureLAN, tlsConfigured); err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.AdminListenAddr) != "" {
		if err := ValidateAdminListenAddr(cfg.AdminListenAddr); err != nil {
			return nil, err
		}
	}

	authMode, err := ParseAuthMode(cfg.AuthMode)
	if err != nil {
		return nil, err
	}
	profile, err := compat.ParseSchemaProfile(cfg.SchemaProfile)
	if err != nil {
		return nil, err
	}
	acctMode, err := ParseAccountMode(cfg.OAuthAccountMode)
	if err != nil {
		return nil, err
	}
	acctMap, err := parseAccountMapFlag(cfg.OAuthAccountMap)
	if err != nil {
		return nil, err
	}

	asStore, err := authstore.Open(filepath.Join(cfg.StateDir, hubAuthStoreFile))
	if err != nil {
		return nil, fmt.Errorf("open auth store: %w", err)
	}
	// Split mode ALWAYS sets allowLocalMCP=false!
	tokens, err := OpenTokenStore(filepath.Join(cfg.StateDir, hubTokensFile), false)
	if err != nil {
		return nil, fmt.Errorf("open token store: %w", err)
	}

	reg, err := NewHostRegistry(RegistryConfig{
		HubName:   cfg.HubName,
		HubIDPath: filepath.Join(cfg.StateDir, hubIDFile),
		AuthStore: asStore,
		Logger:    cfg.Logger,
	})
	if err != nil {
		return nil, fmt.Errorf("init host registry: %w", err)
	}

	embeddedAS, externalVerifier, err := buildSplitOAuth(cfg.StateDir, cfg, authMode)
	if err != nil {
		_ = reg.Close()
		return nil, err
	}

	auth, err := NewAuthenticator(AuthConfig{
		Mode:               authMode,
		PublicURL:          cfg.PublicURL,
		EmbeddedMode:       false,
		Tokens:             tokens,
		EmbeddedAS:         embeddedAS,
		ExternalVerifier:   externalVerifier,
		ExternalAuthServer: cfg.OAuthIssuer,
		OAuthResource:      cfg.OAuthResource,
		RequiredScope:      cfg.OAuthScope,
		AccountMode:        acctMode,
		AllowedSubjects:    splitCommaStrings(cfg.OAuthAllowedSubjects),
		SubjectAccountMap:  acctMap,
		OAuthAllowComputer: cfg.AllowComputer,
	})
	if err != nil {
		_ = reg.Close()
		return nil, err
	}

	router := NewMultiHostRouter(RouterConfig{
		Registry:      reg,
		DefaultHostID: strings.TrimSpace(cfg.DefaultHostID),
		SchemaProfile: profile,
	})

	hubSrv, err := NewServer(ServerConfig{
		Version:        cfg.Version,
		HubID:          reg.HubID(),
		PublicURL:      cfg.PublicURL,
		AllowedHosts:   splitCommaStrings(cfg.AllowedHosts),
		AllowedOrigins: splitCommaStrings(cfg.AllowedOrigins),
		Authenticator:  auth,
		EmbeddedAS:     embeddedAS,
		Provider:       router,
		Stateless:      cfg.Stateless,
		ExtraRoutes: func(mux *http.ServeMux) {
			mux.HandleFunc("/hub/v1/connect", reg.ConnectHandler())
		},
		Logger: cfg.Logger,
	})
	if err != nil {
		_ = router.Close()
		_ = reg.Close()
		return nil, err
	}

	var mainLn net.Listener
	if tlsConfigured {
		cert, err := tls.LoadX509KeyPair(cfg.TLSCertFile, cfg.TLSKeyFile)
		if err != nil {
			_ = hubSrv.Close()
			_ = router.Close()
			_ = reg.Close()
			return nil, fmt.Errorf("load TLS keypair: %w", err)
		}
		rawLn, err := net.Listen("tcp", cfg.ListenAddr)
		if err != nil {
			_ = hubSrv.Close()
			_ = router.Close()
			_ = reg.Close()
			return nil, fmt.Errorf("listen %s: %w", cfg.ListenAddr, err)
		}
		mainLn = tls.NewListener(rawLn, &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{cert},
		})
	} else {
		rawLn, err := net.Listen("tcp", cfg.ListenAddr)
		if err != nil {
			_ = hubSrv.Close()
			_ = router.Close()
			_ = reg.Close()
			return nil, fmt.Errorf("listen %s: %w", cfg.ListenAddr, err)
		}
		mainLn = rawLn
	}

	srvCtx, srvCancel := context.WithCancel(context.Background())
	mainHTTP := &http.Server{
		Handler:           hubSrv.Handler(),
		BaseContext:       func(net.Listener) context.Context { return srvCtx },
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	var (
		adminLn      net.Listener
		adminHTTP    *http.Server
		adminTok     string
		adminURLPath string
	)
	if strings.TrimSpace(cfg.AdminListenAddr) != "" {
		tokPath := strings.TrimSpace(cfg.AdminTokenFile)
		if tokPath == "" {
			tokPath = filepath.Join(cfg.StateDir, hubAdminTokenFile)
		}
		adminTok, err = LoadOrCreateAdminToken(tokPath)
		if err != nil {
			srvCancel()
			_ = mainLn.Close()
			_ = hubSrv.Close()
			_ = router.Close()
			_ = reg.Close()
			return nil, fmt.Errorf("load/create admin token: %w", err)
		}
		adminHandler, err := NewAdminHandler(AdminConfig{
			AdminToken:      adminTok,
			HubID:           reg.HubID(),
			HubName:         reg.HubName(),
			Version:         cfg.Version,
			AuthMode:        authMode,
			PublicURL:       cfg.PublicURL,
			Stateless:       cfg.Stateless,
			SchemaProfile:   profile,
			OAuthConfigured: embeddedAS != nil || externalVerifier != nil,
			Registry:        reg,
			AuthStore:       asStore,
			Tokens:          tokens,
			Server:          hubSrv,
			Logger:          cfg.Logger,
		})
		if err != nil {
			srvCancel()
			_ = mainLn.Close()
			_ = hubSrv.Close()
			_ = router.Close()
			_ = reg.Close()
			return nil, err
		}
		adminLn, err = net.Listen("tcp", cfg.AdminListenAddr)
		if err != nil {
			srvCancel()
			_ = mainLn.Close()
			_ = hubSrv.Close()
			_ = router.Close()
			_ = reg.Close()
			return nil, fmt.Errorf("admin listen %s: %w", cfg.AdminListenAddr, err)
		}
		adminHTTP = &http.Server{
			Handler:           adminHandler,
			BaseContext:       func(net.Listener) context.Context { return srvCtx },
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
		adminURLPath = filepath.Join(cfg.StateDir, hubAdminURLFile)
		_ = os.WriteFile(adminURLPath, []byte("http://"+adminLn.Addr().String()+"\n"), 0o600)
	}

	doneCh := make(chan error, 2)
	go func() {
		err := mainHTTP.Serve(mainLn)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			doneCh <- err
			return
		}
		doneCh <- nil
	}()
	if adminHTTP != nil && adminLn != nil {
		go func() {
			err := adminHTTP.Serve(adminLn)
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				doneCh <- err
			}
		}()
	}

	rh := &RunningHub{
		HubID:         reg.HubID(),
		MainAddr:      mainLn.Addr().String(),
		AdminToken:    adminTok,
		Registry:      reg,
		Tokens:        tokens,
		Server:        hubSrv,
		mainSrv:       mainHTTP,
		adminSrv:      adminHTTP,
		adminURLPath:  adminURLPath,
		srvCancel:     srvCancel,
		doneCh:        doneCh,
		mainListener:  mainLn,
		adminListener: adminLn,
	}
	if adminLn != nil {
		rh.AdminAddr = adminLn.Addr().String()
	}
	return rh, nil
}

// Close gracefully shuts down the Split MCP Hub listeners and registries.
func (h *RunningHub) Close(ctx context.Context) error {
	if h == nil {
		return nil
	}
	if h.adminURLPath != "" {
		_ = os.Remove(h.adminURLPath)
	}
	if h.srvCancel != nil {
		h.srvCancel()
	}
	shutCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if h.adminSrv != nil {
		if err := h.adminSrv.Shutdown(shutCtx); err != nil {
			_ = h.adminSrv.Close()
		}
	}
	if h.mainSrv != nil {
		if err := h.mainSrv.Shutdown(shutCtx); err != nil {
			_ = h.mainSrv.Close()
		}
	}
	if h.Server != nil {
		_ = h.Server.Close()
	}
	if h.Registry != nil {
		_ = h.Registry.Close()
	}
	return nil
}

func runHubServe(ctx context.Context, args []string, version string, _, stderr io.Writer) int {
	fs := flag.NewFlagSet("hub serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cfg ServeConfig
	cfg.Version = version
	fs.StringVar(&cfg.ListenAddr, "listen", envOrDefault("CODEBRIDGE_HUB_LISTEN", "127.0.0.1:8090"), "main MCP/OAuth/peer-link listen address")
	fs.StringVar(&cfg.AdminListenAddr, "admin-listen", envOrDefault("CODEBRIDGE_HUB_ADMIN_LISTEN", "127.0.0.1:8091"), "loopback-only Admin API listen address (empty to disable)")
	fs.StringVar(&cfg.AdminTokenFile, "admin-token-file", envOrDefault("CODEBRIDGE_HUB_ADMIN_TOKEN_FILE", ""), "0600 file holding the Admin API token (defaults to <state-dir>/admin-token)")
	fs.StringVar(&cfg.StateDir, "state-dir", defaultHubStateDir(), "durable state directory (auth.json, tokens.json, hub-id)")
	fs.StringVar(&cfg.HubName, "hub-name", envOrDefault("CODEBRIDGE_HUB_NAME", "CodeBridge Hub"), "display name for this hub")
	fs.StringVar(&cfg.PublicURL, "public-url", envOrDefault("CODEBRIDGE_HUB_PUBLIC_URL", ""), "canonical https:// public base URL")
	fs.StringVar(&cfg.AuthMode, "auth-mode", envOrDefault("CODEBRIDGE_HUB_AUTH_MODE", "bearer"), "inbound MCP auth mode: bearer|oauth|both")
	fs.BoolVar(&cfg.Stateless, "stateless", envBool("CODEBRIDGE_HUB_STATELESS", false), "run Streamable HTTP in stateless mode")
	fs.BoolVar(&cfg.BehindReverseProxy, "behind-reverse-proxy", envBool("CODEBRIDGE_HUB_BEHIND_REVERSE_PROXY", false), "confirm TLS is terminated by a reverse proxy")
	fs.BoolVar(&cfg.InsecureLAN, "insecure-lan", envBool("CODEBRIDGE_HUB_INSECURE_LAN", false), "allow plaintext non-loopback HTTP on a trusted LAN")
	fs.StringVar(&cfg.TLSCertFile, "tls-cert", envOrDefault("CODEBRIDGE_HUB_TLS_CERT", ""), "TLS certificate file (PEM)")
	fs.StringVar(&cfg.TLSKeyFile, "tls-key", envOrDefault("CODEBRIDGE_HUB_TLS_KEY", ""), "TLS private key file (PEM)")
	fs.StringVar(&cfg.DefaultHostID, "default-host", envOrDefault("CODEBRIDGE_HUB_DEFAULT_HOST", ""), "optional default host_id when multiple PCs are online")
	fs.StringVar(&cfg.SchemaProfile, "schema-profile", envOrDefault("CODEBRIDGE_HUB_SCHEMA_PROFILE", "universal"), "tool schema profile: universal|raw")
	fs.BoolVar(&cfg.AllowComputer, "allow-computer", envBool("CODEBRIDGE_HUB_ALLOW_COMPUTER", false), "allow OAuth clients to call computer_* tools")
	fs.StringVar(&cfg.AllowedHosts, "allowed-hosts", envOrDefault("CODEBRIDGE_HUB_ALLOWED_HOSTS", ""), "extra comma-separated Host allowlist entries")
	fs.StringVar(&cfg.AllowedOrigins, "allowed-origins", envOrDefault("CODEBRIDGE_HUB_ALLOWED_ORIGINS", ""), "extra comma-separated Origin allowlist entries")
	fs.StringVar(&cfg.OAuthIssuer, "oauth-issuer", envOrDefault("CODEBRIDGE_OAUTH_ISSUER", ""), "external OAuth/OIDC issuer URL")
	fs.StringVar(&cfg.OAuthJWKSURL, "oauth-jwks-url", envOrDefault("CODEBRIDGE_OAUTH_JWKS_URL", ""), "external OAuth JWKS URL")
	fs.StringVar(&cfg.OAuthResource, "oauth-resource", envOrDefault("CODEBRIDGE_OAUTH_RESOURCE", ""), "OAuth resource/audience URI")
	fs.StringVar(&cfg.OAuthScope, "oauth-scope", envOrDefault("CODEBRIDGE_OAUTH_SCOPE", ""), "required OAuth scope")
	fs.StringVar(&cfg.OAuthAccountMode, "oauth-account-mode", envOrDefault("CODEBRIDGE_OAUTH_ACCOUNT_MODE", "single_user"), "OAuth account mode: single_user|multi_account")
	fs.StringVar(&cfg.OAuthAllowedSubjects, "oauth-allowed-subjects", envOrDefault("CODEBRIDGE_OAUTH_ALLOWED_SUBJECTS", ""), "comma-separated allowed OAuth subjects")
	fs.StringVar(&cfg.OAuthAccountMap, "oauth-account-map", envOrDefault("CODEBRIDGE_OAUTH_ACCOUNT_MAP", ""), "comma-separated subject=account mappings")
	fs.StringVar(&cfg.ASUsers, "as-users", envOrDefault("CODEBRIDGE_AS_USERS", ""), "embedded OAuth AS users (user:bcryptHash,...)")
	fs.StringVar(&cfg.ASAdminPassword, "as-admin-password", envOrDefault("CODEBRIDGE_AS_ADMIN_PASSWORD", ""), "embedded OAuth AS single admin password")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg.Logger = logger

	hub, err := StartSplitHub(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "codebridge-hub serve: %v\n", err)
		return 1
	}
	logger.Info("codebridge-hub listening",
		"hub_id", hub.HubID,
		"listen", hub.MainAddr,
		"admin_listen", hub.AdminAddr,
		"auth_mode", cfg.AuthMode,
		"state_dir", cfg.StateDir,
	)

	select {
	case <-ctx.Done():
		_ = hub.Close(context.Background())
		return 0
	case err := <-hub.doneCh:
		_ = hub.Close(context.Background())
		if err != nil {
			fmt.Fprintf(stderr, "codebridge-hub serve: %v\n", err)
			return 1
		}
		return 0
	}
}

type adminCLIOpts struct {
	stateDir       string
	adminURL       string
	adminTokenFile string
}

func registerAdminCLIFlags(fs *flag.FlagSet, opts *adminCLIOpts) {
	fs.StringVar(&opts.stateDir, "state-dir", defaultHubStateDir(), "hub state directory")
	fs.StringVar(&opts.adminURL, "admin-url", envOrDefault("CODEBRIDGE_HUB_ADMIN_URL", ""), "running hub loopback Admin API URL (auto-detected from <state-dir>/admin-url when running)")
	fs.StringVar(&opts.adminTokenFile, "admin-token-file", envOrDefault("CODEBRIDGE_HUB_ADMIN_TOKEN_FILE", ""), "0600 Admin API token file (defaults to <state-dir>/admin-token)")
}

func (o adminCLIOpts) resolveAdminEndpoint() (string, string, bool) {
	urlStr := strings.TrimRight(strings.TrimSpace(o.adminURL), "/")
	if urlStr == "" && strings.TrimSpace(o.stateDir) != "" {
		if b, err := os.ReadFile(filepath.Join(o.stateDir, hubAdminURLFile)); err == nil {
			urlStr = strings.TrimRight(strings.TrimSpace(string(b)), "/")
		}
	}
	if urlStr == "" {
		return "", "", false
	}
	tokPath := strings.TrimSpace(o.adminTokenFile)
	if tokPath == "" && strings.TrimSpace(o.stateDir) != "" {
		tokPath = filepath.Join(o.stateDir, hubAdminTokenFile)
	}
	if tokPath == "" {
		return "", "", false
	}
	b, err := os.ReadFile(tokPath)
	if err != nil {
		return "", "", false
	}
	tok := strings.TrimSpace(string(b))
	if tok == "" {
		return "", "", false
	}
	return urlStr, tok, true
}

func callAdminAPI(ctx context.Context, baseURL, token, method, path string, reqBody any) (json.RawMessage, error) {
	var body io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, baseURL+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Admin-Token", token)
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("admin API %s %s returned HTTP %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return json.RawMessage(raw), nil
}

func runHubEnroll(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "create" {
		fmt.Fprintln(stderr, "codebridge-hub enroll: expected subcommand \"create\"")
		return 2
	}
	fs := flag.NewFlagSet("hub enroll create", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts adminCLIOpts
	registerAdminCLIFlags(fs, &opts)
	account := fs.String("account", authstore.DefaultAccount, "account ID for the enrolled PC")
	ttl := fs.Duration("ttl", 10*time.Minute, "enrollment code TTL")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}

	if baseURL, tok, ok := opts.resolveAdminEndpoint(); ok {
		out, err := callAdminAPI(ctx, baseURL, tok, http.MethodPost, "/admin/v1/enrollments", map[string]any{
			"account_id":  *account,
			"ttl_seconds": int(ttl.Seconds()),
		})
		if err == nil {
			return writePrettyJSON(stdout, stderr, out)
		}
		if strings.TrimSpace(opts.adminURL) != "" {
			fmt.Fprintf(stderr, "codebridge-hub enroll create: %v\n", err)
			return 1
		}
	}

	as, err := authstore.Open(filepath.Join(opts.stateDir, hubAuthStoreFile))
	if err != nil {
		fmt.Fprintf(stderr, "codebridge-hub enroll create: %v\n", err)
		return 1
	}
	code, expiresAt, err := as.CreateEnrollment(*ttl, *account)
	if err != nil {
		fmt.Fprintf(stderr, "codebridge-hub enroll create: %v\n", err)
		return 1
	}
	hubID, _ := loadOrCreateHubID(filepath.Join(opts.stateDir, hubIDFile))
	return writePrettyJSON(stdout, stderr, map[string]any{
		"enrollment_code": code,
		"account_id":      *account,
		"expires_at":      expiresAt.UTC().Format(time.RFC3339),
		"hub_id":          hubID,
	})
}

func runHubHosts(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "codebridge-hub hosts: expected list|revoke|rotate")
		return 2
	}
	sub := args[0]
	fs := flag.NewFlagSet("hub hosts "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts adminCLIOpts
	registerAdminCLIFlags(fs, &opts)
	account := fs.String("account", "", "optional account filter (hosts list)")
	hostID := fs.String("host", "", "target host_id (hosts revoke|rotate)")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}

	switch sub {
	case "list":
		if baseURL, tok, ok := opts.resolveAdminEndpoint(); ok {
			path := "/admin/v1/hosts"
			if strings.TrimSpace(*account) != "" {
				path += "?account_id=" + strings.TrimSpace(*account)
			}
			out, err := callAdminAPI(ctx, baseURL, tok, http.MethodGet, path, nil)
			if err == nil {
				return writePrettyJSON(stdout, stderr, out)
			}
			if strings.TrimSpace(opts.adminURL) != "" {
				fmt.Fprintf(stderr, "codebridge-hub hosts list: %v\n", err)
				return 1
			}
		}
		as, err := authstore.Open(filepath.Join(opts.stateDir, hubAuthStoreFile))
		if err != nil {
			fmt.Fprintf(stderr, "codebridge-hub hosts list: %v\n", err)
			return 1
		}
		hosts := []HostInfo{}
		for _, dev := range as.ListDevices() {
			if strings.TrimSpace(*account) != "" && dev.AccountID != strings.TrimSpace(*account) {
				continue
			}
			hosts = append(hosts, HostInfo{
				HostID:    dev.ID,
				Name:      dev.Name,
				AccountID: dev.AccountID,
				Online:    false,
			})
		}
		return writePrettyJSON(stdout, stderr, map[string]any{"hosts": hosts})

	case "revoke", "rotate":
		id := strings.TrimSpace(*hostID)
		if id == "" {
			fmt.Fprintf(stderr, "codebridge-hub hosts %s: -host is required\n", sub)
			return 2
		}
		if baseURL, tok, ok := opts.resolveAdminEndpoint(); ok {
			out, err := callAdminAPI(ctx, baseURL, tok, http.MethodPost, "/admin/v1/hosts/"+id+"/"+sub, nil)
			if err == nil {
				return writePrettyJSON(stdout, stderr, out)
			}
			if strings.TrimSpace(opts.adminURL) != "" {
				fmt.Fprintf(stderr, "codebridge-hub hosts %s: %v\n", sub, err)
				return 1
			}
		}
		as, err := authstore.Open(filepath.Join(opts.stateDir, hubAuthStoreFile))
		if err != nil {
			fmt.Fprintf(stderr, "codebridge-hub hosts %s: %v\n", sub, err)
			return 1
		}
		if sub == "revoke" {
			if err := as.RevokeDevice(id); err != nil {
				fmt.Fprintf(stderr, "codebridge-hub hosts revoke: %v\n", err)
				return 1
			}
			return writePrettyJSON(stdout, stderr, map[string]any{"revoked": true, "host_id": id})
		}
		cred, err := as.RotateDevice(id)
		if err != nil {
			fmt.Fprintf(stderr, "codebridge-hub hosts rotate: %v\n", err)
			return 1
		}
		return writePrettyJSON(stdout, stderr, map[string]any{"host_id": id, "device_credential": cred})

	default:
		fmt.Fprintf(stderr, "codebridge-hub hosts: unknown subcommand %q\n", sub)
		return 2
	}
}

func runHubTokens(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "codebridge-hub tokens: expected create|list|revoke")
		return 2
	}
	sub := args[0]
	fs := flag.NewFlagSet("hub tokens "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts adminCLIOpts
	registerAdminCLIFlags(fs, &opts)
	label := fs.String("label", "ai-client", "human-readable token label (tokens create)")
	account := fs.String("account", authstore.DefaultAccount, "account ID (tokens create)")
	scope := fs.String("scope", string(ScopeChannelRemoteAI), "token scope channel: remote_ai (tokens create)")
	allowComputer := fs.Bool("allow-computer", false, "allow computer_* tools for this token (tokens create)")
	allowedHosts := fs.String("allowed-hosts", "", "optional comma-separated host_id allowlist (tokens create)")
	ttl := fs.Duration("ttl", 0, "optional token expiry TTL, e.g. 720h (tokens create)")
	tokenID := fs.String("id", "", "token_id to revoke (tokens revoke)")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}

	switch sub {
	case "create":
		hostsList := splitCommaStrings(*allowedHosts)
		if baseURL, tok, ok := opts.resolveAdminEndpoint(); ok {
			out, err := callAdminAPI(ctx, baseURL, tok, http.MethodPost, "/admin/v1/tokens", map[string]any{
				"label":          *label,
				"account_id":     *account,
				"scope_channel":  *scope,
				"allow_computer": *allowComputer,
				"allowed_hosts":  hostsList,
				"ttl_seconds":    int(ttl.Seconds()),
			})
			if err == nil {
				return writePrettyJSON(stdout, stderr, out)
			}
			if strings.TrimSpace(opts.adminURL) != "" {
				fmt.Fprintf(stderr, "codebridge-hub tokens create: %v\n", err)
				return 1
			}
		}
		store, err := OpenTokenStore(filepath.Join(opts.stateDir, hubTokensFile), false)
		if err != nil {
			fmt.Fprintf(stderr, "codebridge-hub tokens create: %v\n", err)
			return 1
		}
		var exp *time.Time
		if *ttl > 0 {
			t := time.Now().UTC().Add(*ttl)
			exp = &t
		}
		plain, rec, err := store.CreateToken(CreateTokenRequest{
			Label:         *label,
			AccountID:     *account,
			ScopeChannel:  ScopeChannel(strings.TrimSpace(*scope)),
			AllowComputer: *allowComputer,
			AllowedHosts:  hostsList,
			ExpiresAt:     exp,
		})
		if err != nil {
			fmt.Fprintf(stderr, "codebridge-hub tokens create: %v\n", err)
			return 1
		}
		return writePrettyJSON(stdout, stderr, map[string]any{"token": plain, "record": rec})

	case "list":
		if baseURL, tok, ok := opts.resolveAdminEndpoint(); ok {
			out, err := callAdminAPI(ctx, baseURL, tok, http.MethodGet, "/admin/v1/tokens", nil)
			if err == nil {
				return writePrettyJSON(stdout, stderr, out)
			}
			if strings.TrimSpace(opts.adminURL) != "" {
				fmt.Fprintf(stderr, "codebridge-hub tokens list: %v\n", err)
				return 1
			}
		}
		store, err := OpenTokenStore(filepath.Join(opts.stateDir, hubTokensFile), false)
		if err != nil {
			fmt.Fprintf(stderr, "codebridge-hub tokens list: %v\n", err)
			return 1
		}
		return writePrettyJSON(stdout, stderr, map[string]any{"tokens": store.ListTokens()})

	case "revoke":
		id := strings.TrimSpace(*tokenID)
		if id == "" {
			fmt.Fprintln(stderr, "codebridge-hub tokens revoke: -id is required")
			return 2
		}
		if baseURL, tok, ok := opts.resolveAdminEndpoint(); ok {
			out, err := callAdminAPI(ctx, baseURL, tok, http.MethodPost, "/admin/v1/tokens/"+id+"/revoke", nil)
			if err == nil {
				return writePrettyJSON(stdout, stderr, out)
			}
			if strings.TrimSpace(opts.adminURL) != "" {
				fmt.Fprintf(stderr, "codebridge-hub tokens revoke: %v\n", err)
				return 1
			}
		}
		store, err := OpenTokenStore(filepath.Join(opts.stateDir, hubTokensFile), false)
		if err != nil {
			fmt.Fprintf(stderr, "codebridge-hub tokens revoke: %v\n", err)
			return 1
		}
		if err := store.RevokeToken(id); err != nil {
			fmt.Fprintf(stderr, "codebridge-hub tokens revoke: %v\n", err)
			return 1
		}
		return writePrettyJSON(stdout, stderr, map[string]any{"revoked": true, "token_id": id})

	default:
		fmt.Fprintf(stderr, "codebridge-hub tokens: unknown subcommand %q\n", sub)
		return 2
	}
}

func runHubDoctor(ctx context.Context, args []string, version string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hub doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts adminCLIOpts
	registerAdminCLIFlags(fs, &opts)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if baseURL, tok, ok := opts.resolveAdminEndpoint(); ok {
		out, err := callAdminAPI(ctx, baseURL, tok, http.MethodGet, "/admin/v1/doctor", nil)
		if err == nil {
			return writePrettyJSON(stdout, stderr, out)
		}
		if strings.TrimSpace(opts.adminURL) != "" {
			fmt.Fprintf(stderr, "codebridge-hub doctor: %v\n", err)
			return 1
		}
	}
	as, err := authstore.Open(filepath.Join(opts.stateDir, hubAuthStoreFile))
	if err != nil {
		fmt.Fprintf(stderr, "codebridge-hub doctor: %v\n", err)
		return 1
	}
	store, err := OpenTokenStore(filepath.Join(opts.stateDir, hubTokensFile), false)
	if err != nil {
		fmt.Fprintf(stderr, "codebridge-hub doctor: %v\n", err)
		return 1
	}
	hubID := ""
	if b, err := os.ReadFile(filepath.Join(opts.stateDir, hubIDFile)); err == nil {
		hubID = strings.TrimSpace(string(b))
	}
	return writePrettyJSON(stdout, stderr, DoctorReport{
		Status:        "offline",
		HubID:         hubID,
		Version:       version,
		SchemaProfile: string(compat.ProfileUniversal),
		TotalHosts:    len(as.ListDevices()),
		ActiveTokens:  store.ActiveCount(),
	})
}

func writePrettyJSON(stdout, stderr io.Writer, v any) int {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(stderr, "encode json: %v\n", err)
		return 1
	}
	return 0
}

func buildSplitOAuth(stateDir string, cfg ServeConfig, mode AuthMode) (*authserver.Server, *oauthresource.Verifier, error) {
	if mode != AuthModeOAuth && mode != AuthModeBoth {
		return nil, nil, nil
	}
	var (
		embeddedAS *authserver.Server
		verifier   *oauthresource.Verifier
	)
	usersRaw := strings.TrimSpace(cfg.ASUsers)
	adminPW := strings.TrimSpace(cfg.ASAdminPassword)
	if adminPW != "" && usersRaw == "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(adminPW), bcrypt.DefaultCost)
		if err != nil {
			return nil, nil, fmt.Errorf("hash embedded AS password: %w", err)
		}
		usersRaw = "admin:" + string(hash)
	}
	if usersRaw != "" {
		users, err := parseASUsersFlag(usersRaw)
		if err != nil {
			return nil, nil, err
		}
		pub := strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
		if !strings.HasPrefix(pub, "https://") {
			return nil, nil, errors.New("embedded OAuth AS requires an https:// -public-url")
		}
		resource := strings.TrimRight(strings.TrimSpace(cfg.OAuthResource), "/")
		if resource == "" {
			resource = pub + "/mcp"
		}
		as, err := authserver.New(authserver.Config{
			Issuer:    pub,
			Resource:  resource,
			Users:     users,
			KeyPath:   filepath.Join(stateDir, "as-key.pem"),
			StorePath: filepath.Join(stateDir, "as-store.json"),
			Logger:    cfg.Logger,
		})
		if err != nil {
			return nil, nil, err
		}
		embeddedAS = as
	}
	if strings.TrimSpace(cfg.OAuthIssuer) != "" && strings.TrimSpace(cfg.OAuthJWKSURL) != "" {
		aud := strings.TrimSpace(cfg.OAuthResource)
		if aud == "" {
			aud = strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
		}
		v, err := oauthresource.New(oauthresource.Config{
			Issuer:          cfg.OAuthIssuer,
			Audience:        aud,
			JWKSURL:         cfg.OAuthJWKSURL,
			AllowedSubjects: splitCommaStrings(cfg.OAuthAllowedSubjects),
		})
		if err != nil {
			return nil, nil, err
		}
		verifier = v
	}
	return embeddedAS, verifier, nil
}

func parseASUsersFlag(raw string) (map[string]string, error) {
	users := map[string]string{}
	for _, pair := range strings.Split(raw, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		parts := strings.SplitN(pair, ":", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			return nil, errors.New("as-users entries must be user:bcryptHash")
		}
		users[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
	}
	if len(users) == 0 {
		return nil, errors.New("as-users is empty")
	}
	return users, nil
}

func parseAccountMapFlag(raw string) (map[string]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	out := map[string]string{}
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.SplitN(entry, "=", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			return nil, fmt.Errorf("invalid oauth-account-map entry %q (expected subject=account)", entry)
		}
		out[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
	}
	return out, nil
}

func splitCommaStrings(raw string) []string {
	var out []string
	for _, s := range strings.Split(raw, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}
